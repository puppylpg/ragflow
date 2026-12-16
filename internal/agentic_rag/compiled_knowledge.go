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

	"github.com/cloudwego/eino/components/tool"
	"go.uber.org/zap"

	"ragflow/internal/common"
	"ragflow/internal/engine"
	enginetypes "ragflow/internal/engine/types"
)

// Only inject graph tools for datasets containing graph products.
// Navigation tools remain available to templates that explicitly select them.
var compiledKnowledgeToolNames = []string{
	graphExploreToolName,
	graphDocOutlineToolName,
}

// compiledKnowledgeTools builds the injected compiled-knowledge tool set scoped
// to the given tenant/datasets.
func compiledKnowledgeTools(tenantID string, datasetIDs []string) []tool.BaseTool {
	reg := toolRegistry()
	out := make([]tool.BaseTool, 0, len(compiledKnowledgeToolNames))
	for _, name := range compiledKnowledgeToolNames {
		if f, ok := reg[name]; ok {
			out = append(out, f(tenantID, datasetIDs))
		}
	}
	return out
}

// Only the graph compiler produces rows for the automatically injected tools.
func datasetsHaveKnowledgeGraph(ctx context.Context, de engine.DocEngine, datasetIDs []string) bool {
	if len(datasetIDs) == 0 {
		return false
	}
	if de == nil {
		return false
	}
	indexNames := IndexNamesFor(ctx, datasetIDs)
	res, err := de.Search(ctx, &enginetypes.SearchRequest{
		IndexNames:         indexNames,
		KbIDs:              datasetIDs,
		SelectFields:       []string{"id"},
		Filter:             map[string]interface{}{"compile_kwd": "graph"},
		Limit:              1,
		IncludeUnavailable: true,
	})
	if err != nil || res == nil {
		// A probe that fails for an infrastructure reason (engine down, index
		// missing) must not read as "this corpus was never compiled": say so,
		// and let the caller's own INFO line carry the decision.
		common.DebugCtx(ctx, "agentic_rag: compiled-knowledge probe failed",
			zap.Strings("indexes", indexNames),
			zap.Strings("datasets", datasetIDs),
			zap.Error(err))
		return false
	}
	return len(res.Chunks) > 0
}

func toolsForRun(ctx context.Context, tmpl Template, in Input, de engine.DocEngine) []tool.BaseTool {
	tools := toolsFor(ctx, tmpl, in.TenantID, in.DatasetIDs, in.Tools)
	if len(in.Tools) != 0 || tmpl.strictTools {
		common.InfoCtx(ctx, "agentic_rag: compiled-knowledge tools skipped",
			zap.Strings("datasets", in.DatasetIDs),
			zap.String("reason", "explicit tool selection"))
	} else if datasetsHaveKnowledgeGraph(ctx, de, in.DatasetIDs) {
		compiled := compiledKnowledgeTools(in.TenantID, in.DatasetIDs)
		tools = append(tools, compiled...)
		common.InfoCtx(ctx, "agentic_rag: compiled-knowledge tools injected",
			zap.Strings("datasets", in.DatasetIDs),
			zap.String("reason", "graph compilation present"),
			zap.Int("tools", len(compiled)))
	} else {
		common.InfoCtx(ctx, "agentic_rag: compiled-knowledge tools skipped",
			zap.Strings("datasets", in.DatasetIDs),
			zap.String("reason", "no graph compilation in the bound datasets"))
	}
	return tools
}

// Claim prefetch has its own probe because a graph need not contain claims.
func datasetsHaveClaims(ctx context.Context, datasetIDs []string) bool {
	if len(datasetIDs) == 0 {
		return false
	}
	de := engine.Get()
	if de == nil {
		return false
	}
	indexNames := IndexNamesFor(ctx, datasetIDs)
	res, err := de.Search(ctx, &enginetypes.SearchRequest{
		IndexNames:         indexNames,
		KbIDs:              datasetIDs,
		SelectFields:       []string{"id"},
		Filter:             map[string]interface{}{"entity_type_kwd": []string{navClaimRowType}},
		Limit:              1,
		IncludeUnavailable: true,
	})
	if err != nil || res == nil {
		common.DebugCtx(ctx, "agentic_rag: claim probe failed",
			zap.Strings("indexes", indexNames),
			zap.Strings("datasets", datasetIDs),
			zap.Error(err))
		return false
	}
	return len(res.Chunks) > 0
}

// claimRowsPresent is the claim-prefetch gate; tests replace it.
var claimRowsPresent = datasetsHaveClaims
