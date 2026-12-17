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
	"maps"
	"slices"
	"testing"

	"ragflow/internal/common"
	"ragflow/internal/engine/types"
)

type compiledChunkEngine struct {
	wikiPageBodyEngine
	search func(*types.SearchRequest) *types.SearchResult
}

func (e compiledChunkEngine) Search(_ context.Context, req *types.SearchRequest) (*types.SearchResult, error) {
	return e.search(req), nil
}

func TestCompiledChunkPagesLinkedOriginals(t *testing.T) {
	const body = `{"name":"武松","type":"person"}`
	vector := common.VectorColumnName(3)
	stored := map[string]any{
		"id": "compiled", "kb_id": "kb", "doc_id": "kb", "compile_kwd": "graph",
		"scope_kwd": "dataset", "type_kwd": "entity", "available_int": 1,
		"content_with_weight": body, "content_ltks": "武松", "source_doc_ids": []string{"d1", "d2"},
		"source_chunk_ids": []any{"a", "a", "c", "b", "d", "e", "f"},
		vector:             []float64{1, 2, 3}, "private": "omit",
	}
	lookups := 0
	store := compiledChunkEngine{
		wikiPageBodyEngine: wikiPageBodyEngine{getChunk: func(index, id string, kbIDs []string) (any, error) {
			if index != "ragflow_owner" || id != "compiled" || !slices.Equal(kbIDs, []string{"kb"}) {
				t.Fatalf("lookup escaped dataset: %q %q %v", index, id, kbIDs)
			}
			return stored, nil
		}},
		search: func(req *types.SearchRequest) *types.SearchResult {
			lookups++
			if !slices.Equal(req.IndexNames, []string{"ragflow_owner"}) || !slices.Equal(req.KbIDs, []string{"kb"}) ||
				!slices.Equal(req.Filter["id"].([]string), []string{"c", "b", "d", "e", "f"}) ||
				req.Filter["must_not"].(map[string]any)["exists"] != "compile_kwd" || req.Filter["available_int"] != 1 ||
				req.Limit != 5 || req.Offset != 0 {
				t.Fatalf("unexpected source query: %+v", req)
			}
			return &types.SearchResult{Chunks: []map[string]any{
				{"id": "b", "doc_id": "d1", "kb_id": "kb", "available_int": 1, "content_with_weight": "original", "private": "omit"},
				{"id": "c", "doc_id": "d2", "kb_id": "kb", "available_int": 1, "chunk_order_int": 0},
				{"id": "d", "doc_id": "other", "kb_id": "kb", "available_int": 1},
				{"id": "e", "doc_id": "d1", "kb_id": "kb", "available_int": 1, "compile_kwd": "tree"},
				{"id": "f", "doc_id": "d2", "kb_id": "kb", "available_int": 0},
				{"id": "outside", "doc_id": "d1", "kb_id": "kb", "available_int": 1},
				{"id": "b", "doc_id": "d1", "kb_id": "other", "available_int": 1},
			}}
		},
	}
	svc := NewWithEngine(store)
	allow := func(ids []string) (bool, error) { return slices.Equal(ids, []string{"d1", "d2"}), nil }
	detail, err := svc.GetCompiledChunk(t.Context(), "owner", "kb", "compiled", 1, 5, allow)
	if err != nil || detail == nil || detail.Total != 6 || len(detail.Sources) != 2 || detail.Chunk["content_with_weight"] != body ||
		detail.Chunk["private"] != nil || detail.Chunk[vector] != nil || !slices.Equal(detail.VectorDimensions, []int{3}) ||
		detail.Sources[0]["id"] != "c" || detail.Sources[0]["chunk_order_int"] != 0 ||
		detail.Sources[1]["content_with_weight"] != "original" || detail.Sources[1]["private"] != nil {
		t.Fatalf("detail = %+v, err = %v", detail, err)
	}
	pastEnd, err := svc.GetCompiledChunk(t.Context(), "owner", "kb", "compiled", 6, 500, allow)
	if err != nil || pastEnd == nil || pastEnd.Limit != 20 || pastEnd.Sources == nil || len(pastEnd.Sources) != 0 || lookups != 1 {
		t.Fatalf("past end = %+v, lookups = %d, err = %v", pastEnd, lookups, err)
	}
	denied, err := svc.GetCompiledChunk(t.Context(), "owner", "kb", "compiled", 0, 1, func([]string) (bool, error) { return false, nil })
	if err != nil || denied != nil || lookups != 1 {
		t.Fatalf("restricted source exposed: %+v (%v)", denied, err)
	}
}

func TestCompiledChunkRolesAndProvenance(t *testing.T) {
	base := map[string]any{"id": "cc", "kb_id": "kb", "scope_kwd": "doc", "doc_id": "d1", "compile_kwd": "page_index", "type_kwd": "entity", "available_int": 1}
	for _, tc := range []struct {
		name    string
		fields  map[string]any
		visible bool
	}{
		{"claim", nil, true},
		{"branch", map[string]any{"compile_kwd": "mind_map", "type_kwd": "relation"}, true},
		{"tree", map[string]any{"compile_kwd": "tree"}, true},
		{"nav", map[string]any{"compile_kwd": "tree", "type_kwd": "nav_doc", "available_int": 0}, true},
		{"cluster", map[string]any{"compile_kwd": "tree", "type_kwd": "nav_cluster", "available_int": 0, "scope_kwd": "dataset", "doc_id": "kb", "doc_ids_kwd": []string{"d1"}}, true},
		{"wiki", map[string]any{"compile_kwd": "wiki", "type_kwd": "wiki_page", "scope_kwd": "dataset", "doc_id": "kb", "source_doc_ids": []string{"d1"}}, true},
		{"staged", map[string]any{"compile_kwd": "wiki", "type_kwd": "wiki_page", "available_int": 0}, false},
		{"raw", map[string]any{"compile_kwd": ""}, false},
		{"hidden", map[string]any{"available_int": 0}, false},
		{"metadata", map[string]any{"type_kwd": "kg_build_meta"}, false},
		{"wrong row", map[string]any{"id": "other"}, false},
		{"wrong dataset", map[string]any{"kb_id": "other"}, false},
		{"unknown contributor", map[string]any{"scope_kwd": "dataset", "doc_id": "kb"}, false},
		{"unreadable contributor", map[string]any{"content_with_weight": `{"source_doc_ids":["private"]}`}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := maps.Clone(base)
			maps.Copy(row, tc.fields)
			svc := NewWithEngine(wikiPageBodyEngine{getChunk: func(string, string, []string) (any, error) { return row, nil }})
			got, err := svc.GetCompiledChunk(t.Context(), "tenant", "kb", "cc", 0, 5, func(ids []string) (bool, error) { return slices.Equal(ids, []string{"d1"}), nil })
			if err != nil || (got != nil) != tc.visible {
				t.Fatalf("got %+v, err %v", got, err)
			}
		})
	}
}

func TestCompiledChunkIDsDoNotReplaceGraphNames(t *testing.T) {
	node := projectEntity(map[string]any{"id": "entity-id", "content_with_weight": `{"name":"武松"}`})
	edge := projectRelation(map[string]any{"id": "edge-id", "from_entity_kwd": "武松", "to_entity_kwd": "结拜"})
	if node["compiled_chunk_id"] != "entity-id" || entityResponseID(node) != "武松" || edge["compiled_chunk_id"] != "edge-id" || edge["from"] != "武松" {
		t.Fatalf("node = %+v, edge = %+v", node, edge)
	}
}
