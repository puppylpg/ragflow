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
	"errors"
	"slices"
	"strings"
	"testing"

	"ragflow/internal/engine"
	"ragflow/internal/engine/types"
)

func kgSeedRow(name, kind string, aliases ...string) map[string]any {
	payload, _ := json.Marshal(map[string]any{"name": name, "type": "person", "aliases": aliases})
	return map[string]any{"type_kwd": "entity", "name_kwd": strings.ToLower(name), "compile_kwd": kind, "content_with_weight": string(payload)}
}

type kgSeedEngine struct {
	engine.DocEngine
	search func(*types.SearchRequest) ([]map[string]any, error)
}

func (e kgSeedEngine) Search(_ context.Context, req *types.SearchRequest) (*types.SearchResult, error) {
	rows, err := e.search(req)
	return &types.SearchResult{Chunks: rows}, err
}

func TestKgNamedSeedsBeforeDescriptionOrVector(t *testing.T) {
	for _, text := range []string{"武松和施恩是什么关系？", "武松 施恩", "武松与施恩的关系"} {
		t.Run(text, func(t *testing.T) {
			engine := kgSeedEngine{search: func(req *types.SearchRequest) ([]map[string]any, error) {
				if !slices.Equal(req.KbIDs, []string{"kb"}) || req.Filter["compile_kwd"] != "graph" || req.Limit > kgSeedPool {
					t.Fatalf("bad scope: %+v", req)
				}
				if names, ok := req.Filter["name_kwd"].([]string); ok {
					if !slices.Contains(names, "武松") || !slices.Contains(names, "施恩") || len(names) > kgMaxNameTerms {
						t.Fatalf("missing endpoint: %v", names)
					}
					row := kgSeedRow("武松", "graph")
					if req.Filter["scope_kwd"] == "dataset" {
						row["doc_id"] = "kb"
						return []map[string]any{kgSeedRow("施恩", "graph"), row}, nil
					}
					row["doc_id"] = "chapter"
					return []map[string]any{row}, nil
				}
				for _, expr := range req.MatchExprs {
					if _, ok := expr.(*types.MatchDenseExpr); ok {
						t.Fatal("unexpected dense search when both names matched")
					}
				}
				return []map[string]any{kgSeedRow("无关描述", "graph"), kgSeedRow("武松和施恩", "page_index")}, nil
			}}
			result, err := NewKgAdapter(engine).selectSeeds(t.Context(), "kb", nil, text, "", []float64{1})
			if err != nil || len(result) != 2 || result[0].Name != "武松" || result[0].DocID != "kb" || result[1].Name != "施恩" || result[0].match != "name" || result[1].match != "name" {
				t.Fatalf("got %+v, err %v", result, err)
			}
		})
	}
}

func TestKgSeedAliasAndDocumentScope(t *testing.T) {
	engine := kgSeedEngine{search: func(req *types.SearchRequest) ([]map[string]any, error) {
		docs, ok := req.Filter["doc_id"].([]string)
		if !ok || !slices.Equal(docs, []string{"chapter"}) || req.Filter["scope_kwd"] != "doc" || req.Filter["compile_kwd"] != "graph" {
			t.Fatalf("document scope lost: %v", req.Filter)
		}
		if len(req.MatchExprs) == 0 {
			return []map[string]any{kgSeedRow("施恩", "graph")}, nil
		}
		return []map[string]any{kgSeedRow("武松", "graph", "武二郎"), kgSeedRow("旁人", "graph", "施恩")}, nil
	}}
	seeds, err := NewKgAdapter(engine).selectSeeds(t.Context(), "kb", []string{"chapter"}, "武二郎和施恩", "doc", nil)
	if err != nil || len(seeds) != 2 || seeds[0].match != "alias" || seeds[0].Name != "武松" || seeds[1].match != "name" || seeds[1].Name != "施恩" {
		t.Fatalf("got %+v, err %v", seeds, err)
	}
}

func TestKgSeedDistinctMentions(t *testing.T) {
	rows := []map[string]any{
		kgSeedRow("武大", "graph"), kgSeedRow("武大郎", "graph"),
		kgSeedRow("武松", "graph"), kgSeedRow("潘金莲", "graph"),
		kgSeedRow("Ann", "graph"), kgSeedRow("Marie Curie", "graph"),
	}
	selected := kgNamedMatches(kgNameSpans("武大郎、潘金莲、武松和武松；Joanne and MARIE CURIE"), rows)
	var names []string
	for _, e := range selected {
		names = append(names, e.Name)
	}
	if !slices.Equal(names, []string{"武大郎", "潘金莲", "武松", "Marie Curie"}) {
		t.Fatalf("unexpected mentions: %v", names)
	}
}

func TestKgSeedEventCannotSwallowEndpoints(t *testing.T) {
	rows := []map[string]any{
		{"content_with_weight": `{"name":"武松与施恩结拜","type":"event"}`, "compile_kwd": "graph"},
		kgSeedRow("施恩", "graph"), kgSeedRow("武松", "graph"),
	}
	seeds := kgNamedMatches(kgNameSpans("武松与施恩结拜是怎么回事"), rows)
	if len(seeds) != 2 || seeds[0].Name != "武松" || seeds[1].Name != "施恩" {
		t.Fatalf("expected two people, got %+v", seeds)
	}
}

func TestKgSeedFallbackAndFailure(t *testing.T) {
	wantErr := errors.New("search unavailable")
	eng := kgSeedEngine{search: func(req *types.SearchRequest) ([]map[string]any, error) {
		if len(req.MatchExprs) == 0 {
			return nil, nil
		}
		if _, ok := req.MatchExprs[0].(*types.MatchDenseExpr); ok {
			return []map[string]any{kgSeedRow("dense", "graph")}, nil
		}
		return []map[string]any{kgSeedRow("noise", "tree"), kgSeedRow("keyword", "graph")}, nil
	}}
	for _, method := range []string{"keyword", "vector"} {
		var vec []float64
		if method == "vector" {
			vec = []float64{1}
		}
		seeds, err := NewKgAdapter(eng).selectSeeds(t.Context(), "kb", nil, "unrelated question", "", vec)
		if err != nil || len(seeds) != 1 || seeds[0].match != method || seeds[0].compileKind != "graph" {
			t.Fatalf("%v: %+v, %v", method, seeds, err)
		}
	}
	eng.search = func(*types.SearchRequest) ([]map[string]any, error) { return nil, wantErr }
	if _, err := NewKgAdapter(eng).selectSeeds(t.Context(), "kb", nil, "test", "", nil); !errors.Is(err, wantErr) {
		t.Fatalf("error lost: %v", err)
	}
}
