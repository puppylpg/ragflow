//
//  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
//
//  Licensed under the Apache License, Version 2.0 (the "License");
//  you may not use this file except in compliance with the License.
//  You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
//  Unless required by applicable law or agreed to in writing, software
//  distributed under the License is distributed on an "AS IS" BASIS,
//  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//  See the License for the specific language governing permissions and
//  limitations under the License.
//

package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"ragflow/internal/dao"
	"ragflow/internal/permission"
	"ragflow/internal/service/nav"
)

// datasetNavigationToolName mirrors Python's dataset_navigation_by_tree router
// tool. It navigates the dataset nav tree and returns the doc_ids to read.
const datasetNavigationToolName = "dataset_navigation_by_tree"

const datasetNavigationToolDescription = "Find relevant document IDs by searching only compiled knowledge trees (tree)."

// datasetNavigationArgs is the JSON schema the model sends into InvokableRun.
type datasetNavigationArgs struct {
	Topic      string   `json:"topic" doc:"The topic to navigate to. Use the core subject from the original request." required:"true"`
	Keywords   string   `json:"keywords,omitempty" doc:"Optional additional keywords to disambiguate the topic."`
	DatasetIDs []string `json:"dataset_ids,omitempty" schema:"-"`
	// DocScope restricts the routed documents, mirroring Python's
	// dataset_navigation_by_tree(doc_scope: list[str] | None = None).
	DocScope []string `json:"doc_scope,omitempty" doc:"Optional doc ids to restrict the navigation to."`
	MaxDocs  int      `json:"max_docs,omitempty" schema:"-"`
}

// datasetNavigationResult is the JSON shape returned to the model.
type datasetNavigationResult struct {
	Docs     []string `json:"docs,omitempty"`
	Error    string   `json:"_ERROR,omitempty"`
	NotFound bool     `json:"not_found,omitempty"`
}

// datasetNavigationDefaultMaxDocs caps the number of doc_ids returned.
const datasetNavigationDefaultMaxDocs = 8

// DatasetNavigationByTree ranks documents using compiled tree nodes and summaries.
type DatasetNavigationByTree struct {
	defaults datasetNavigationArgs
}

// NewDatasetNavigationByTree returns a DatasetNavigationByTree implementing
// eino's tool.InvokableTool interface.
func NewDatasetNavigationByTree() *DatasetNavigationByTree {
	return NewDatasetNavigationByTreeWithDefaults(datasetNavigationArgs{})
}

// NewDatasetNavigationByTreeWithDefaults returns a DatasetNavigationByTree with
// node-level defaults.
func NewDatasetNavigationByTreeWithDefaults(defaults datasetNavigationArgs) *DatasetNavigationByTree {
	if defaults.MaxDocs <= 0 {
		defaults.MaxDocs = datasetNavigationDefaultMaxDocs
	}
	return &DatasetNavigationByTree{defaults: defaults}
}

// Info returns the tool's metadata for the chat model.
func (d *DatasetNavigationByTree) Info(_ context.Context) (*schema.ToolInfo, error) {
	return BuildToolInfo(datasetNavigationToolName, datasetNavigationToolDescription, datasetNavigationArgs{})
}

// InvokableRun executes the tool. It navigates the nav tree via the registered
// NavService (internal/service datasetnav) and returns a deduplicated doc_id
// list (max MaxDocs).
func (d *DatasetNavigationByTree) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...einotool.Option) (string, error) {
	var args datasetNavigationArgs
	if argumentsInJSON != "" {
		if err := json.Unmarshal([]byte(argumentsInJSON), &args); err != nil {
			return "", fmt.Errorf("dataset_navigation: parse arguments: %w", err)
		}
	}
	args = d.mergeDefaults(args)
	if args.Topic == "" {
		return "", fmt.Errorf("dataset_navigation: topic is required")
	}
	// Per-request max_docs may narrow the budget; it never raises it. The model's
	// argument JSON is not schema-validated, so the ceiling must be enforced here,
	// after mergeDefaults, to cover both the request value and the node default.
	maxDocs := args.MaxDocs
	if maxDocs <= 0 || maxDocs > datasetNavigationDefaultMaxDocs {
		maxDocs = datasetNavigationDefaultMaxDocs
	}

	ns := nav.GetNavService()
	if ns == nil {
		return datasetNavigationJSON(datasetNavigationResult{
			Error: "dataset navigation service not initialized (SetNavService must be called at bootstrap)",
		}), nil
	}

	tenantID := canvasTenantID(ctx)
	datasetIDs := canvasDatasetIDs(ctx, args.DatasetIDs)
	if tenantID == "" || len(datasetIDs) == 0 {
		return datasetNavigationJSON(datasetNavigationResult{
			NotFound: true,
			Error:    "dataset navigation requires a tenant and dataset context",
		}), nil
	}
	if err := CheckCanvasDependencies(ctx, dao.DB, permission.ResourceKindDataset, datasetIDs); err != nil {
		return "", err
	}

	// Route RELEVANT docs by querying the nav tree with the topic (semantic KNN).
	// The topic is the routing signal — we must not return arbitrary doc ids.
	query := strings.TrimSpace(args.Topic + " " + args.Keywords)

	// Push the document scope into retrieval and recheck returned IDs.
	docScope := compactStrings(args.DocScope)
	scopeSet := make(map[string]struct{}, len(docScope))
	for _, id := range docScope {
		scopeSet[id] = struct{}{}
	}
	inScope := func(id string) bool {
		if len(scopeSet) == 0 {
			return true
		}
		_, ok := scopeSet[id]
		return ok
	}

	seen := map[string]struct{}{}
	var docs []string
	collect := func(id string) {
		if id == "" || !inScope(id) {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		if len(docs) >= maxDocs {
			return
		}
		seen[id] = struct{}{}
		docs = append(docs, id)
	}

	// Missing tree data must stay a miss. Text and other compilers have their own tools.
	for _, datasetID := range datasetIDs {
		hits, err := ns.Search(ctx, tenantID, datasetID, query, "tree", nil, docScope, maxDocs)
		if err != nil {
			return "", fmt.Errorf("dataset navigation: %w", err)
		}
		for _, h := range hits {
			if h.Type == nav.TypeNavDoc {
				collect(h.DocID)
			}
		}
		if len(docs) >= maxDocs {
			break
		}
	}
	if len(docs) == 0 {
		return datasetNavigationJSON(datasetNavigationResult{NotFound: true}), nil
	}
	return datasetNavigationJSON(datasetNavigationResult{Docs: docs}), nil
}

func (d *DatasetNavigationByTree) mergeDefaults(args datasetNavigationArgs) datasetNavigationArgs {
	// Blank request values count as NOT SUPPLIED, and they must be compacted
	// before the default is considered: a request like {"doc_scope":[" "]} has a
	// non-zero length, so it used to suppress d.defaults.DocScope and then
	// compact away at the use site — leaving an empty scope, which inScope() and
	// ns.Search read as "unscoped". The configured restriction was therefore
	// silently disabled by a value that carries no document id, letting the tool
	// return documents the default scope excludes. Python's
	// RAGTools.scoped_doc_ids treats a falsy request scope the same way this now
	// does: fall back to the configured scope (agentic_rag.py:352-358).
	args.DocScope = compactStrings(args.DocScope)
	if len(args.DatasetIDs) == 0 && len(d.defaults.DatasetIDs) != 0 {
		args.DatasetIDs = append([]string(nil), d.defaults.DatasetIDs...)
	}
	if len(args.DocScope) == 0 && len(d.defaults.DocScope) != 0 {
		args.DocScope = compactStrings(d.defaults.DocScope)
	}
	if args.MaxDocs <= 0 {
		args.MaxDocs = d.defaults.MaxDocs
	}
	return args
}

func datasetNavigationJSON(r datasetNavigationResult) string {
	b, err := json.Marshal(r)
	if err != nil {
		return fmt.Sprintf(`{"_ERROR":"dataset_navigation: marshal result: %s"}`, err)
	}
	return string(b)
}
