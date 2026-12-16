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

package agentic_rag

import (
	"context"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"ragflow/internal/common"
	"ragflow/internal/engine/types"
)

// RetrievalResult is a bounded, plain-text preview of evidence returned to the agent.
type RetrievalResult struct {
	Kind  string `json:"kind"`
	Title string `json:"title,omitempty"`
	Text  string `json:"text"`
}

// RetrievalStep describes a single corpus or web lookup, not a model decision.
type RetrievalStep struct {
	Navigation []NavigationTrace `json:"navigation,omitempty"`
	WikiPages  []WikiTracePage   `json:"wiki_pages,omitempty"`
	Graph      *RetrievalGraph   `json:"graph,omitempty"`
	Tool       string            `json:"tool"`
	Query      string            `json:"query,omitempty"`
	Scope      string            `json:"scope,omitempty"`
	Neighbors  *int              `json:"neighbors,omitempty"`
	Artifacts  []string          `json:"artifacts,omitempty"`
	Status     string            `json:"status"`
	ElapsedMS  int64             `json:"elapsed_ms"`
	Counts     map[string]int    `json:"counts,omitempty"`
	Results    []RetrievalResult `json:"results,omitempty"`
	Error      string            `json:"error,omitempty"`
}

// RetrievalTrace is scoped to one turn. Parallel tools reserve their slots on
// entry and publish complete steps on return, preserving invocation order.
type RetrievalTrace struct {
	mu    sync.Mutex
	steps []RetrievalStep
}

type traceKey struct{}
type traceCallKey struct{}

// WithRetrievalTrace enables retrieval tracing only for the caller's turn.
func WithRetrievalTrace(ctx context.Context) (context.Context, *RetrievalTrace) {
	trace := &RetrievalTrace{}
	return context.WithValue(ctx, traceKey{}, trace), trace
}

// Snapshot returns completed calls, detached from the live trace.
func (t *RetrievalTrace) Snapshot() []RetrievalStep {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	var steps []RetrievalStep
	for _, step := range t.steps {
		if step.Status == "" {
			continue
		}
		step.Graph = step.Graph.clone()
		step.Navigation = cloneNavigation(step.Navigation)
		step.WikiPages = slices.Clone(step.WikiPages)
		for i := range step.WikiPages {
			step.WikiPages[i].Sections = slices.Clone(step.WikiPages[i].Sections)
			step.WikiPages[i].Documents = slices.Clone(step.WikiPages[i].Documents)
		}
		step.Counts = maps.Clone(step.Counts)
		step.Artifacts = slices.Clone(step.Artifacts)
		step.Results = slices.Clone(step.Results)
		if step.Neighbors != nil {
			step.Neighbors = new(*step.Neighbors)
		}
		steps = append(steps, step)
	}
	return steps
}

// Only the synchronous render path of this invocation writes to the call.
// Never retain raw tool arguments, error text, rendered XML or model output.
type retrievalCall struct {
	RetrievalStep
	trace *RetrievalTrace
	index int
	start time.Time
}

const (
	traceMaxSteps        = 256
	traceMaxResults      = 5
	compiledPrefetchStep = "compiled_prefetch"
)

func startRetrieval(ctx context.Context, tool, args string) (context.Context, *retrievalCall) {
	trace, _ := ctx.Value(traceKey{}).(*RetrievalTrace)
	if trace == nil {
		return ctx, nil
	}
	switch tool {
	case grepChunksToolName, searchBm25ChunksToolName, searchSemanticChunksToolName, searchChunksToolName,
		listChunksToolName, graphExploreToolName, graphDocOutlineToolName, navigateTreeToolName,
		navigateStructureToolName, wikiQueryToolName, metadataSearchToolName, webSearchToolName, compiledPrefetchStep:
	default:
		return ctx, nil
	}
	trace.mu.Lock()
	index := len(trace.steps)
	if index >= traceMaxSteps {
		trace.mu.Unlock()
		return ctx, nil
	}
	trace.steps = append(trace.steps, RetrievalStep{})
	trace.mu.Unlock()
	call := &retrievalCall{
		RetrievalStep: RetrievalStep{Tool: tool, Counts: make(map[string]int), Status: "empty"},
		trace:         trace, index: index, start: time.Now(),
	}
	// Never copy intent, metadata values, credentials, or scope identifiers.
	var input struct {
		Query     string   `json:"query"`
		Queries   []string `json:"queries"`
		Keywords  string   `json:"keywords"`
		Kind      string   `json:"kind"`
		Raw       bool     `json:"raw"`
		Neighbors int      `json:"number_neighbors"`
	}
	if tool == compiledPrefetchStep {
		call.Query = traceText(args, 180)
	} else if json.Unmarshal([]byte(args), &input) == nil {
		switch tool {
		case searchChunksToolName, searchBm25ChunksToolName, searchSemanticChunksToolName, webSearchToolName:
			call.Query = traceText(strings.Join(input.Queries, " · "), 180)
		case navigateTreeToolName, navigateStructureToolName:
			call.Query = traceText(input.Query+" "+input.Keywords, 180)
			if tool == navigateStructureToolName {
				call.Scope = structureScope(input.Kind)
			} else {
				call.Scope = "tree"
			}
		case listChunksToolName:
			call.Scope = "auto"
			if input.Raw {
				call.Scope = "original"
			}
			call.Neighbors = new(min(max(input.Neighbors, 0), listChunksMaxNeighbors))
		case graphExploreToolName, graphDocOutlineToolName:
			call.Scope = "graph"
			call.Query = traceText(input.Query, 180)
		case wikiQueryToolName:
			call.Scope = "wiki"
			call.Query = traceText(input.Query, 180)
		case grepChunksToolName:
			call.Query = traceText(input.Query, 180)
		}
	}
	return context.WithValue(ctx, traceCallKey{}, call), call
}

func currentRetrieval(ctx context.Context) *retrievalCall {
	call, _ := ctx.Value(traceCallKey{}).(*retrievalCall)
	return call
}

func (c *retrievalCall) finish(failed bool) {
	if c == nil {
		return
	}
	c.ElapsedMS = time.Since(c.start).Milliseconds()
	if failed || c.Status == "error" {
		c.Status, c.Error = "error", "tool_failed"
		c.Results, c.Counts, c.Artifacts, c.Graph = nil, nil, nil, nil
		c.Navigation, c.WikiPages = nil, nil
	}
	c.trace.mu.Lock()
	c.trace.steps[c.index] = c.RetrievalStep
	c.trace.mu.Unlock()
}

var traceToken = regexp.MustCompile(`(?i)\b(?:sk-|ragflow-|ghp_|github_pat_)[a-z0-9_-]{12,}`)

func traceText(value string, limit int) string {
	// Avoid scanning entire large documents for a short excerpt.
	if len(value) > 4096 {
		value = strings.ToValidUTF8(value[:4096], "")
	}
	value = common.RedactAgentEventText(value)
	value = traceToken.ReplaceAllString(value, "[REDACTED]")
	return truncateRunes(strings.Join(strings.Fields(value), " "), limit)
}

func (c *retrievalCall) count(key string, n int) {
	c.Counts[key] += n
	if n > 0 {
		c.Status = "ok"
	}
}

func (c *retrievalCall) artifact(kind string) {
	switch kind {
	case "mind_map":
		kind = "mindmap"
	case "wiki", "mindmap", "tree", "page_index", "graph", "claim", "original", "catalog", "dataset_nav", "timeline":
	default:
		return
	}
	if !slices.Contains(c.Artifacts, kind) {
		c.Artifacts = append(c.Artifacts, kind)
	}
}

func (c *retrievalCall) preview(kind, title, text string) {
	if len(c.Results) >= traceMaxResults {
		return
	}
	text = traceText(text, 160)
	if text == "" {
		return
	}
	c.Results = append(c.Results, RetrievalResult{Kind: kind, Title: traceText(title, 72), Text: text})
}

var outlinePointer = regexp.MustCompile(`\[chunks?:? [^\]\n]*\]:? ?`)

func (c *retrievalCall) outline(title, text string) {
	if strings.Contains(text, "- [chunk ") {
		c.artifact("original")
	}
	if len(c.Results) < traceMaxResults {
		c.preview("outline", title, outlinePointer.ReplaceAllString(text, ""))
	}
}

func (c *retrievalCall) claims(claims []claimHit) {
	if c == nil || len(claims) == 0 {
		return
	}
	c.artifact("claim")
	c.count("claims", len(claims))
	for i, hit := range claims {
		c.artifact(hit.compileKind)
		// Leave room for the passages accompanying the claims.
		if i < 2 {
			c.preview("claim", "", hit.name)
		}
	}
}

func (c *retrievalCall) graph(entities []KgEntity, relations []KgRelation, passages []KgPassage) {
	if c == nil {
		return
	}
	c.count("entities", len(entities))
	c.count("relations", len(relations))
	if len(entities)+len(relations) == 0 {
		return
	}
	for i, e := range entities {
		c.artifact(e.compileKind)
		if i < 2 {
			c.preview("entity", e.Type, e.Name)
		}
	}
	for i, r := range relations {
		c.artifact(r.compileKind)
		if i < 2 {
			c.preview("relation", r.Type, r.From+" → "+r.To)
		}
	}
	if len(c.Artifacts) == 0 {
		c.artifact("graph")
	}
	c.count("passages", len(passages))
	if len(passages) > 0 {
		c.artifact("original")
		c.preview("original", passages[0].DocName, passages[0].Content)
	}
}

func (c *retrievalCall) product(p compiledRow) {
	if c == nil {
		return
	}
	c.count("products", 1)
	c.artifact(types.CanonicalCompilationKind(p.kind))
	if len(c.Results) < traceMaxResults {
		c.preview("product", p.kind, compileProductText(p))
	}
}
