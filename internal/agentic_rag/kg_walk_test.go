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
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"ragflow/internal/engine/types"
)

func walkEdge(from, to, kind string) map[string]any {
	data, _ := json.Marshal(map[string]any{"type": kind, "description": from + " " + kind + " " + to})
	return map[string]any{"compile_kwd": "graph", "from_entity_kwd": from, "to_entity_kwd": to, "content_with_weight": string(data)}
}

// Serve real graph shapes with a deliberately misleading PageIndex row.
// Match like the engine, including the separate incoming/outgoing reads.
func walkStore(t *testing.T, edges []map[string]any) kgSeedEngine {
	t.Helper()
	return kgSeedEngine{search: func(req *types.SearchRequest) ([]map[string]any, error) {
		f := req.Filter
		if ids, ok := f["id"].([]string); ok {
			if f["must_not"] == nil {
				t.Fatal("source text is not scoped")
			}
			return []map[string]any{{"id": ids[0], "content_with_weight": "verbatim evidence", "docnm_kwd": "Chapter 29"}}, nil
		}
		if f["compile_kwd"] != "graph" || !slices.Equal(req.KbIDs, []string{"kb"}) {
			t.Fatalf("bad graph query %+v", f)
		}
		var out []map[string]any
		if f["knowledge_graph_kwd"] == "relation" {
			for _, r := range edges {
				match := true
				for _, field := range []string{"from_entity_kwd", "to_entity_kwd"} {
					if values, ok := f[field].([]string); ok && !slices.Contains(values, r[field].(string)) {
						match = false
					}
				}
				if match {
					out = append(out, r)
				}
			}
			return out, nil
		}
		names, _ := f["name_kwd"].([]string)
		seen := map[string]bool{}
		for _, r := range edges {
			for _, field := range []string{"from_entity_kwd", "to_entity_kwd"} {
				name := r[field].(string)
				if !seen[name] && slices.Contains(names, strings.ToLower(name)) {
					seen[name] = true
					out = append(out, kgSeedRow(name, "graph"))
				}
			}
		}
		return out, nil
	}}
}

func TestKgWalkReportsActualHopsAndPaths(t *testing.T) {
	a := walkEdge("施恩", "武松", "ally")
	a["source_chunk_ids"] = []string{"source"}
	other := walkEdge("武松", "第二十三回", "include")
	other["compile_kwd"] = "page_index"
	eng := walkStore(t, []map[string]any{
		other, a, a, walkEdge("武松", "施恩", "ally"),
		walkEdge("武松", "结拜", "participates_in"), walkEdge("施恩", "结拜", "participates_in"),
		walkEdge("老管营", "结拜", "participates_in"), walkEdge("老管营", "三跳之外", "next"),
	})
	installFakeKgService(t, NewKgAdapter(eng))
	ctx, trace := WithRetrievalTrace(kgExploreContext(t))
	body, err := NewGraphExploreTool("tenant", []string{"kb"}).InvokableRun(ctx, `{"query":"武松和施恩是什么关系？"}`)
	if err != nil || !strings.Contains(body, "verbatim evidence") || strings.Contains(body, "第二十三回") || strings.Contains(body, "三跳之外") {
		t.Fatalf("answer=%s err=%v", body, err)
	}
	steps := trace.Snapshot()
	if len(steps) != 1 || steps[0].Graph == nil {
		t.Fatalf("trace %+v", steps)
	}
	s := steps[0]
	g := s.Graph
	if g.MaxHops != 2 || g.StopReason != "max_hops" || g.Truncated || len(g.Hops) != 2 || len(g.Nodes) != 4 || len(g.Edges) != 5 ||
		s.Counts["entities"] != len(g.Nodes) || s.Counts["relations"] != len(g.Edges) || !slices.Equal(s.Artifacts, []string{"graph", "original"}) {
		t.Fatalf("bad trace %s", mustJSONString(t, s))
	}
	if g.Nodes[0].Name != "武松" || g.Nodes[1].Name != "施恩" || g.Nodes[0].Match != "name" || g.Nodes[2].Name != "结拜" || g.Nodes[2].Hop != 1 || g.Nodes[3].Name != "老管营" || g.Nodes[3].Hop != 2 {
		t.Fatalf("nodes %+v", g.Nodes)
	}
	if g.Hops[0].AddedEdges != 4 || g.Hops[1].AddedEdges != 1 || !slices.Equal(g.Hops[1].Frontier, []string{"n2"}) || len(g.Paths) != 2 || !slices.Equal(g.Paths[0], []string{"n0", "n1"}) || !slices.Equal(g.Paths[1], []string{"n0", "n2", "n1"}) {
		t.Fatalf("hops %+v and paths %+v", g.Hops, g.Paths)
	}
	g.Paths[0][0] = "bad"
	g.Hops[0].Frontier[0] = "bad"
	g.Nodes[0].Name = "bad"
	if strings.Contains(mustJSONString(t, trace.Snapshot()), "bad") {
		t.Fatal("snapshot aliased")
	}
}

func TestKgWalkPrioritizesSharedNeighbourAndBoundsHubs(t *testing.T) {
	edges := []map[string]any{walkEdge("Alice", "共同项目", "joined"), walkEdge("Bob", "共同项目", "joined")}
	for i := 0; i < 70; i++ {
		edges = append(edges, walkEdge("Alice", fmt.Sprint("Other", i), "knows"))
	}
	result, err := NewKgAdapter(walkStore(t, edges)).Explore(t.Context(), KgExploreRequest{DatasetIDs: []string{"kb"}, Query: "Alice Bob"})
	if err != nil {
		t.Fatal(err)
	}
	g := result.walk
	if !g.Truncated || len(g.Paths) == 0 || len(g.Paths[0]) != 3 || len(g.Hops) != 2 || g.Hops[0].AddedNodes != kgHopNodes || g.Hops[0].CandidateNodes != 71 || g.Nodes[2].Name != "共同项目" || g.StopReason != "exhausted" {
		t.Fatalf("unexpected walk %s", mustJSONString(t, g))
	}
	ids := map[string]bool{}
	for _, n := range g.Nodes {
		ids[n.ID] = true
	}
	for _, e := range g.Edges {
		if !ids[e.From] || !ids[e.To] {
			t.Fatalf("dangling edge %+v", e)
		}
	}
}

func TestKgWalkDisconnectedDatasets(t *testing.T) {
	w := newKGWalk()
	for _, kb := range []string{"first", "second"} {
		w.add(vertexKey{kb, "a"}, KgEntity{Name: "A", match: "name"}, 0)
	}
	w.result.walk.connectSeeds()
	if len(w.result.walk.Paths) != 0 || len(w.ids) != 2 {
		t.Fatal("homonyms in different datasets connected")
	}
}

func TestKgWalkKeepsDocumentScopeForEvidence(t *testing.T) {
	edge := walkEdge("施恩", "武松", "ally")
	edge["source_chunk_ids"] = []string{"source"}
	store := walkStore(t, []map[string]any{edge})
	docs := []string{"chapter29"}
	eng := kgSeedEngine{search: func(req *types.SearchRequest) ([]map[string]any, error) {
		if scope, _ := req.Filter["doc_id"].([]string); !slices.Equal(scope, docs) {
			t.Fatalf("missing document filter: %+v", req.Filter)
		}
		return store.search(req)
	}}
	res, err := NewKgAdapter(eng).Explore(t.Context(), KgExploreRequest{Query: "武松和施恩", DatasetIDs: []string{"kb"}, DocScope: docs})
	if err != nil || len(res.Passages) != 1 {
		t.Fatalf("missing scoped passage: %v, %v", res.Passages, err)
	}
}
