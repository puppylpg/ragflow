//
//  Copyright 2026 The InfiniFlow Authors. All Rights Reserved.
//
//  Licensed under the Apache License, Version 2.0 (the "License");
//  you may not use this file except in compliance with the License.
//
//  Unless required by applicable law or agreed to in writing, software
//  distributed under the License is distributed on an "AS IS" BASIS,
//  WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
//  See the License for the specific language governing permissions and
//  limitations under the License.
//

package datasetartifact

import (
	"context"
	"fmt"
	"regexp"
	"slices"

	"ragflow/internal/common"
	"ragflow/internal/engine/types"
	"ragflow/internal/service/nav"
)

// CompiledChunkDetail exposes the stored representation, plus one page of its
// linked originals. Missing originals leave a gap in the page, not a new ID.
type CompiledChunkDetail struct {
	Chunk            map[string]any   `json:"chunk"`
	Sources          []map[string]any `json:"sources"`
	VectorDimensions []int            `json:"vector_dimensions,omitempty"`
	Total            int              `json:"total"`
	Offset           int              `json:"offset"`
	Limit            int              `json:"limit"`
}

// IDs are compiler-generated digests, optionally with a row-type prefix.
var compiledChunkID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

// Only project fields used by the inspector. Never serialize all fields from
// GetChunk: they may include vectors, model state, and unrelated metadata.
var compiledChunkFields = []string{
	"id", "kb_id", "doc_id", "docnm_kwd", "chunk_order_int", "create_time",
	"compile_kwd", "scope_kwd", "type_kwd", "available_int", "compilation_template_ids", "compilation_template_kind_kwd",
	"content_with_weight", "content_ltks", "content_sm_ltks", "source_doc_ids", "source_chunk_ids",
	"name_kwd", "entity_type_kwd", "mention_count_int", "from_entity_kwd", "to_entity_kwd",
	"slug_kwd", "title_kwd", "topic_kwd", "entity_names_kwd", "outlinks_kwd", "summary_with_weight",
	"parent_kwd", "children_kwd", "depth_int", "doc_count_int", "doc_ids_kwd", "raptor_kwd", "raptor_layer_int",
}

var originalChunkFields = []string{"id", "doc_id", "docnm_kwd", "content_with_weight", "chunk_order_int"}

func projectChunkFields(row map[string]any, fields []string) map[string]any {
	result := make(map[string]any)
	for _, key := range fields {
		if value, ok := row[key]; ok {
			result[key] = value
		}
	}
	return result
}

// Navigation records are deliberately unsearchable. They are the only
// unavailable rows exposed here, and only at their assigned scope.
func inspectableChunk(row map[string]any, datasetID string) bool {
	scope := common.FirstEngineString(row["scope_kwd"])
	doc := common.FirstEngineString(row["doc_id"])
	if doc == "" || (scope != "doc" && scope != "dataset") || (scope == "dataset") != (doc == datasetID) {
		return false
	}
	kind := common.FirstEngineString(row["compile_kwd"])
	role := common.FirstEngineString(row["type_kwd"])
	if kind == "tree" || kind == "page_index" {
		if role == nav.TypeNavDoc || role == nav.TypeNavCluster {
			return (role == nav.TypeNavDoc) == (scope == "doc")
		}
	}
	if intValue(row["available_int"]) != 1 {
		return false
	}
	switch kind {
	case "graph", "mind_map", "page_index", "tree":
		return role == "entity" || role == "relation"
	case "wiki":
		return scope == "dataset" && role == CompileKwdWikiPage
	}
	return false
}

// GetCompiledChunk binds both reads to the owning dataset. A merged payload
// can itself quote several documents, so authorize the whole group before
// exposing any of its fields or resolving a page of source pointers.
func (s *DatasetArtifactService) GetCompiledChunk(ctx context.Context, tenantID, datasetID, chunkID string, offset, limit int, canRead func([]string) (bool, error)) (*CompiledChunkDetail, error) {
	if tenantID == "" || datasetID == "" || !compiledChunkID.MatchString(chunkID) || canRead == nil {
		return nil, nil
	}
	de := s.compiledSearchEngine()
	if de == nil {
		return nil, fmt.Errorf("document engine is not initialized")
	}
	raw, err := de.GetChunk(ctx, wikiIndexName(tenantID), chunkID, []string{datasetID})
	if err != nil {
		return nil, err
	}
	row, _ := raw.(map[string]any)
	if common.FirstEngineString(row["id"]) != chunkID || common.FirstEngineString(row["kb_id"]) != datasetID || !inspectableChunk(row, datasetID) {
		return nil, nil
	}
	payload := graphLoadPayload(row)
	docs := append(graphSourceDocIDs(payload, row), toStringSlice(row["source_doc_ids"])...)
	docs = append(docs, toStringSlice(row["doc_ids_kwd"])...)
	if common.FirstEngineString(row["scope_kwd"]) == "doc" {
		docs = append(docs, common.FirstEngineString(row["doc_id"]))
	}
	docs = common.DeduplicateTrimmed(docs)
	if len(docs) == 0 {
		return nil, nil
	}
	if visible, err := canRead(docs); err != nil || !visible {
		return nil, err
	}
	ids := common.DeduplicateTrimmed(stringSliceValue(row["source_chunk_ids"], payload["source_chunk_ids"]))
	detail := &CompiledChunkDetail{
		Chunk:   projectChunkFields(row, compiledChunkFields),
		Sources: []map[string]any{},
		Total:   len(ids), Offset: max(0, offset), Limit: min(20, max(1, limit)),
	}
	for key, value := range row {
		if dim, ok := common.VectorColumnDim(key); ok && dim > 0 && value != nil {
			detail.VectorDimensions = append(detail.VectorDimensions, dim)
		}
	}
	slices.Sort(detail.VectorDimensions)
	if detail.Offset >= detail.Total {
		return detail, nil
	}
	page := ids[detail.Offset:min(detail.Total, detail.Offset+detail.Limit)]
	rows, _, err := s.searchCompiled(ctx, tenantID, datasetID, map[string]any{
		"id": page, "doc_id": docs, "available_int": 1,
		"must_not": map[string]any{"exists": "compile_kwd"},
	}, append(slices.Clone(originalChunkFields), "kb_id", "available_int", "compile_kwd", "type_kwd"), 0, len(page), nil)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]map[string]any, len(rows))
	for _, source := range rows {
		if common.FirstEngineString(source["kb_id"]) != datasetID || !slices.Contains(docs, common.FirstEngineString(source["doc_id"])) ||
			intValue(source["available_int"]) != 1 || types.IsCompilationRow(source) {
			continue
		}
		byID[common.FirstEngineString(source["id"])] = source
	}
	for _, id := range page {
		if source, ok := byID[id]; ok {
			detail.Sources = append(detail.Sources, projectChunkFields(source, originalChunkFields))
		}
	}
	return detail, nil
}
