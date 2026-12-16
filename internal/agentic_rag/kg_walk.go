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
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
)

const (
	kgHopNodes = 16
	kgHopEdges = 30
)

// RetrievalGraph contains the bounded subgraph actually returned by a walk.
// Its IDs are local to this tool invocation and are never storage identifiers.
type RetrievalGraph struct {
	MaxHops    int         `json:"max_hops"`
	NodeLimit  int         `json:"node_limit_per_hop"`
	EdgeLimit  int         `json:"edge_limit_per_hop"`
	Strategy   string      `json:"strategy"`
	StopReason string      `json:"stop_reason"`
	Truncated  bool        `json:"truncated"`
	Nodes      []graphNode `json:"nodes"`
	Edges      []graphEdge `json:"edges"`
	Hops       []graphHop  `json:"hops"`
	Paths      [][]string  `json:"paths,omitempty"`
}

type graphNode struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
	Hop         int    `json:"hop"`
	Match       string `json:"match,omitempty"`
}

type graphEdge struct {
	From        string `json:"from"`
	To          string `json:"to"`
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
	Hop         int    `json:"hop"`
}

type graphHop struct {
	Hop            int      `json:"hop"`
	Frontier       []string `json:"frontier"`
	CandidateNodes int      `json:"candidate_nodes"`
	CandidateEdges int      `json:"candidate_edges"`
	AddedNodes     int      `json:"added_nodes"`
	AddedEdges     int      `json:"added_edges"`
}

func (g *RetrievalGraph) clone() *RetrievalGraph {
	if g == nil {
		return nil
	}
	out := *g
	out.Nodes = slices.Clone(g.Nodes)
	out.Edges = slices.Clone(g.Edges)
	out.Hops = slices.Clone(g.Hops)
	for i := range out.Hops {
		out.Hops[i].Frontier = slices.Clone(g.Hops[i].Frontier)
	}
	out.Paths = slices.Clone(g.Paths)
	for i := range out.Paths {
		out.Paths[i] = slices.Clone(g.Paths[i])
	}
	return &out
}

type vertexKey struct{ kb, name string }
type edgeKey struct {
	from, to vertexKey
	kind     string
}

type kgWalk struct {
	result KgExploreResult
	ids    map[vertexKey]string
	seen   map[edgeKey]bool
	keys   []vertexKey
	names  map[vertexKey]string
	// For grounding, keep each returned relation in its own dataset.
	edgeKBs []string
}

func newKGWalk() *kgWalk {
	return &kgWalk{
		result: KgExploreResult{walk: &RetrievalGraph{
			MaxHops: kgHops, NodeLimit: kgHopNodes, EdgeLimit: kgHopEdges, Strategy: "bidirectional_bfs",
			StopReason: "no_seed", Nodes: []graphNode{}, Edges: []graphEdge{}, Hops: []graphHop{},
		}},
		ids: make(map[vertexKey]string), names: make(map[vertexKey]string), seen: make(map[edgeKey]bool),
	}
}

func (w *kgWalk) add(k vertexKey, e KgEntity, hop int) {
	g := w.result.walk
	id := "n" + strconv.Itoa(len(g.Nodes))
	w.ids[k] = id
	w.names[k] = e.Name
	w.keys = append(w.keys, k)
	w.result.Entities = append(w.result.Entities, e)
	g.Nodes = append(g.Nodes, graphNode{ID: id, Name: traceText(e.Name, 96), Type: traceText(e.Type, 48), Description: traceText(e.Description, 200), Hop: hop, Match: e.match})
}

// Start all named endpoints together. Keep dataset IDs in the internal key
// throughout the walk: identical names in different datasets are not a bridge.
func (w *kgWalk) run(ctx context.Context, a *KgAdapter, tenant, query string, kbs, docs []string) error {
	g := w.result.walk
	scope := ""
	if len(docs) > 0 {
		scope = kgScopeDoc
	}
	tenants := DatasetTenants(ctx, kbs)
	vectors := map[string][]float64{}
	for _, kb := range kbs {
		t := cmp.Or(tenants[kb], tenant)
		if _, ok := vectors[t]; !ok {
			vectors[t] = a.seedVector(ctx, t, query)
		}
		seeds, err := a.selectSeeds(ctx, kb, docs, query, scope, vectors[t])
		if err != nil {
			return err
		}
		for _, e := range seeds {
			k := vertexKey{kb, strings.ToLower(e.Name)}
			if w.ids[k] != "" {
				continue
			}
			if len(g.Nodes) >= graphExploreMaxEntities {
				g.Truncated = true
				break
			}
			w.add(k, e, 0)
		}
	}
	if len(w.keys) == 0 {
		return nil
	}
	g.StopReason = "max_hops"
	frontier := w.keys
	for hop := 1; hop <= kgHops; hop++ {
		if len(g.Nodes) >= graphExploreMaxEntities || len(g.Edges) >= graphExploreMaxRelations {
			g.StopReason = "limit"
			g.Truncated = true
			break
		}
		h := graphHop{Hop: hop}
		byKB := map[string][]string{}
		for _, k := range frontier {
			h.Frontier = append(h.Frontier, w.ids[k])
			byKB[k.kb] = append(byKB[k.kb], w.names[k])
		}
		links := map[edgeKey]KgRelation{}
		for kb, names := range byKB {
			if err := w.incident(ctx, a, kb, docs, scope, names, links); err != nil {
				return err
			}
		}
		before := len(w.keys)
		if err := w.expand(ctx, a, docs, scope, links, &h); err != nil {
			return err
		}
		g.Hops = append(g.Hops, h)
		frontier = w.keys[before:]
		if len(frontier) == 0 {
			g.StopReason = "exhausted"
			if h.CandidateNodes > h.AddedNodes && g.Truncated {
				g.StopReason = "limit"
			}
			break
		}
	}
	g.connectSeeds()
	return nil
}

// Follow both endpoints, retaining the original direction on every edge.
// Direction + relation type + normalized endpoints identify the same edge
// even when the compiler wrote it at both document and dataset scope.
func (w *kgWalk) incident(ctx context.Context, a *KgAdapter, kb string, docs []string, scope string, names []string, links map[edgeKey]KgRelation) error {
	terms := kgEndpointTerms(names)
	filters := []map[string]any{{"from_entity_kwd": terms}, {"to_entity_kwd": terms}}
	for i := 0; i < len(filters); i++ {
		rows, err := a.kgSearchRaw(ctx, kb, docs, "relation", scope, filters[i], nil, "", kgRelLimit+1)
		if err != nil {
			return err
		}
		if len(rows) > kgRelLimit {
			w.result.walk.Truncated = true
			rows = rows[:kgRelLimit]
			// A hub's first page can miss the exact link between two seeds.
			if len(terms) > 1 && len(filters) == 2 {
				filters = append(filters, map[string]any{"from_entity_kwd": terms, "to_entity_kwd": terms})
			}
		}
		for _, row := range rows {
			r, ok := kgParseRelation(row)
			if !ok {
				continue
			}
			k := edgeKey{vertexKey{kb, strings.ToLower(r.From)}, vertexKey{kb, strings.ToLower(r.To)}, r.Type}
			if w.seen[k] {
				continue
			}
			if _, found := links[k]; !found || kgStr(row["scope_kwd"]) == kgScopeDataset {
				links[k] = r
			}
		}
	}
	return nil
}

func compareEdges(a, b edgeKey) int {
	return cmp.Or(cmp.Compare(a.from.kb, b.from.kb), cmp.Compare(a.from.name, b.from.name), cmp.Compare(a.to.name, b.to.name), cmp.Compare(a.kind, b.kind))
}

// Rank common neighbours before one-sided spokes. Interleave equal candidates
// from different frontier nodes so one popular endpoint can't consume a hop.
func (w *kgWalk) rankNeighbours(links map[edgeKey]KgRelation) ([]vertexKey, []edgeKey) {
	parents := map[vertexKey]map[vertexKey]bool{}
	var known []edgeKey
	for e := range links {
		p, n := e.from, e.to
		if w.ids[p] == "" {
			p, n = n, p
		}
		if w.ids[p] == "" {
			continue
		}
		if w.ids[n] != "" {
			known = append(known, e)
			continue
		}
		if parents[n] == nil {
			parents[n] = map[vertexKey]bool{}
		}
		parents[n][p] = true
	}
	slices.SortFunc(known, compareEdges)
	type rank struct {
		common, mentions, turn int
		owner                  string
	}
	ranks := map[vertexKey]rank{}
	nodes := make([]vertexKey, 0, len(parents))
	for n, ps := range parents {
		r := rank{common: len(ps)}
		for p := range ps {
			if r.owner == "" || w.ids[p] < r.owner {
				r.owner = w.ids[p]
			}
		}
		for i, k := range w.keys {
			if w.result.walk.Nodes[i].Hop == 0 && k.kb == n.kb && strings.Contains(n.name, k.name) {
				r.mentions++
			}
		}
		ranks[n] = r
		nodes = append(nodes, n)
	}
	order := func(a, b vertexKey) int {
		x, y := ranks[a], ranks[b]
		return cmp.Or(cmp.Compare(y.common, x.common), cmp.Compare(y.mentions, x.mentions), cmp.Compare(x.turn, y.turn), cmp.Compare(x.owner, y.owner), cmp.Compare(a.name, b.name))
	}
	slices.SortFunc(nodes, order)
	turns := map[string]int{}
	for _, n := range nodes {
		r := ranks[n]
		r.turn = turns[r.owner]
		turns[r.owner]++
		ranks[n] = r
	}
	slices.SortFunc(nodes, order)
	return nodes, known
}

func (w *kgWalk) expand(ctx context.Context, a *KgAdapter, docs []string, scope string, links map[edgeKey]KgRelation, h *graphHop) error {
	g := w.result.walk
	nodes, ordered := w.rankNeighbours(links)
	h.CandidateNodes = len(nodes)
	h.CandidateEdges = len(links)
	maxNew := min(kgHopNodes, graphExploreMaxEntities-len(g.Nodes))
	maxEdges := min(kgHopEdges, graphExploreMaxRelations-len(g.Edges))
	if len(nodes) > kgNeighbors {
		nodes = nodes[:kgNeighbors]
		g.Truncated = true
	}
	groups := map[string][]string{}
	for _, k := range nodes {
		groups[k.kb] = append(groups[k.kb], k.name)
	}
	resolved := map[vertexKey]KgEntity{}
	for kb, names := range groups {
		rows, err := a.kgSearchRaw(ctx, kb, docs, "entity", scope, map[string]any{"name_kwd": kgEndpointTerms(names)}, nil, "", kgNeighbors*4)
		if err != nil {
			return err
		}
		for _, row := range rows {
			e, ok := kgParseEntity(row)
			if !ok {
				continue
			}
			k := vertexKey{kb, strings.ToLower(e.Name)}
			if _, ok := resolved[k]; !ok || kgStr(row["scope_kwd"]) == kgScopeDataset {
				resolved[k] = e
			}
		}
	}
	for _, n := range nodes {
		e, found := resolved[n]
		if !found {
			continue
		}
		if h.AddedNodes >= maxNew || len(ordered) >= maxEdges {
			g.Truncated = true
			break
		}
		var incident []edgeKey
		for k := range links {
			if k.from == n || k.to == n {
				incident = append(incident, k)
			}
		}
		slices.SortFunc(incident, compareEdges)
		ordered = append(ordered, incident...)
		w.add(n, e, h.Hop)
		h.AddedNodes++
	}
	if len(ordered) > maxEdges {
		ordered = ordered[:maxEdges]
		g.Truncated = true
	}
	for _, k := range ordered {
		r := links[k]
		w.seen[k] = true
		g.Edges = append(g.Edges, graphEdge{From: w.ids[k.from], To: w.ids[k.to], Type: traceText(r.Type, 48), Description: traceText(r.Description, 200), Hop: h.Hop})
		w.result.Relations = append(w.result.Relations, r)
		w.edgeKBs = append(w.edgeKBs, k.from.kb)
		h.AddedEdges++
	}
	return nil
}

// connectSeeds finds shortest undirected paths in the returned graph. Also
// show shared events when the same pair already has a direct relationship.
func (g *RetrievalGraph) connectSeeds() {
	const maxPaths = 24
	adj := map[string][]string{}
	var seeds []string
	for _, n := range g.Nodes {
		if n.Hop == 0 {
			seeds = append(seeds, n.ID)
		}
	}
	for _, e := range g.Edges {
		if !slices.Contains(adj[e.From], e.To) {
			adj[e.From] = append(adj[e.From], e.To)
			adj[e.To] = append(adj[e.To], e.From)
		}
	}
	var shared [][]string
	for i, start := range seeds {
		prev := map[string]string{start: ""}
		queue := []string{start}
		for j := 0; j < len(queue); j++ {
			for _, next := range adj[queue[j]] {
				if _, ok := prev[next]; ok {
					continue
				}
				prev[next] = queue[j]
				queue = append(queue, next)
			}
		}
		for _, end := range seeds[i+1:] {
			if _, ok := prev[end]; !ok {
				continue
			}
			path := []string{}
			for v := end; v != ""; v = prev[v] {
				path = append(path, v)
			}
			slices.Reverse(path)
			g.Paths = append(g.Paths, path)
			for _, via := range adj[start] {
				if via != start && via != end && slices.Contains(adj[end], via) && !(len(path) == 3 && path[1] == via) {
					shared = append(shared, []string{start, via, end})
				}
			}
		}
	}
	g.Paths = append(g.Paths, shared...)
	if len(g.Paths) > maxPaths {
		g.Paths = g.Paths[:maxPaths]
		g.Truncated = true
	}
}

// Prefer an anchor from each connecting edge before filling the passage
// budget with other incident edges and high-degree entity descriptions.
func (w *kgWalk) evidence(ctx context.Context, a *KgAdapter, docs []string) []KgPassage {
	g := w.result.walk
	pathEdges := map[[2]string]bool{}
	for _, path := range g.Paths {
		for i := 1; i < len(path); i++ {
			pathEdges[[2]string{path[i-1], path[i]}] = true
			pathEdges[[2]string{path[i], path[i-1]}] = true
		}
	}
	var order []string
	byKB := map[string][]string{}
	add := func(kb string, ids []string) {
		for _, id := range ids {
			if id == "" || len(byKB[kb]) >= kgMaxPassages || slices.Contains(byKB[kb], id) {
				continue
			}
			if len(byKB[kb]) == 0 {
				order = append(order, kb)
			}
			byKB[kb] = append(byKB[kb], id)
		}
	}
	for i, e := range g.Edges {
		if pathEdges[[2]string{e.From, e.To}] {
			ids := w.result.Relations[i].SourceChunkIDs
			if len(ids) > 0 {
				add(w.edgeKBs[i], ids[:1])
			}
		}
	}
	for i, r := range w.result.Relations {
		add(w.edgeKBs[i], r.SourceChunkIDs)
	}
	for i, n := range w.result.Entities {
		add(w.keys[i].kb, n.SourceChunkIDs)
	}
	var out []KgPassage
	for _, kb := range order {
		if len(out) >= kgMaxPassages {
			break
		}
		out = append(out, a.loadPassages(ctx, []string{kb}, docs, byKB[kb], kgMaxPassages-len(out))...)
	}
	return out
}
