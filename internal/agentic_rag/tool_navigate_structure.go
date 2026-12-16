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

package agentic_rag

// navigate_structure: drill into documents' compiled structure (the
// entity/relation outline built at compile time) and return a query-focused
// <structure_navigation> outline with chunk pointers the model can feed to
// list_chunks.
//
// The structure is drilled with a keyword-relevance beam. Claim rows are NOT
// searched here: retrieval in this package is chunk retrieval, and a chunk's
// claims are fetched by the chunk, never by querying the claim rows.
//
// Typical use: call navigate_tree first to route to a document, take its
// doc_id, then call navigate_structure with that doc_id to see where the answer
// sits inside the document.

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	"go.uber.org/zap"

	"ragflow/internal/common"
	"ragflow/internal/engine"
	enginetypes "ragflow/internal/engine/types"
	"ragflow/internal/service/nav"
)

const navigateStructureToolName = "navigate_structure"

const navigateStructureToolDescription = `Look up ONE compiled document structure per call. The default is PageIndex. Use kind=mindmap for a mind map, tree for a knowledge tree, timeline for a timeline, or graph for a knowledge graph.
Pass a query to rank documents within that product, or pass doc_id or doc_ids to read particular documents. A missing product returns an empty result without searching other products.
The returned <structure_navigation> includes a focused outline and source chunk pointers. Use list_chunks to verify the original text.`

// navigateStructureArgs is the JSON the model sends into InvokableRun.
type navigateStructureArgs struct {
	Query      string   `json:"query"`
	DocID      string   `json:"doc_id,omitempty"`
	DocIDs     []string `json:"doc_ids,omitempty"`
	Kind       string   `json:"kind,omitempty"`
	Keywords   string   `json:"keywords,omitempty"`
	DatasetIDs []string `json:"dataset_ids,omitempty"`
}

// Drill-down bounds (mirroring the harness _STRUCT_* limits).
const (
	structMaxDepth     = 3   // max TOC levels drilled
	structMaxNodes     = 10  // cap on nodes rendered in the outline
	structBranchK      = 2   // keep top-K most relevant nodes per level
	structRelevanceMin = 1   // a node must match at least this many query terms to descend
	structDescSnippet  = 180 // cap on a node's description snippet
	structMaxChunks    = 4   // cap on chunk snippets returned in the outline
)

// navQueryRouteDocs bounds the documents a query-only call investigates. The
// two-step contract (navigate_tree -> navigate_structure) is a real adoption
// barrier: a query-only call removes it, at the cost of drilling a few routed
// documents instead of one chosen by the model.
const navQueryRouteDocs = 3

// Rank only documents that carry the requested compilation kind.
var navStructureRoute = func(ctx context.Context, tenantID, kbID, query, kind string, docScope []string, limit int) ([][2]string, error) {
	return nav.NewNavServiceRouter(kind).Route(ctx, tenantID, kbID, query, docScope, limit)
}

// routeDocIDsForQuery routes the query across the bound datasets and returns the
// top doc_ids, deduped across datasets and capped at limit. docScope is pushed
// into the route so the ranking budget is spent inside the turn's documents.
func routeDocIDsForQuery(ctx context.Context, query, kind string, datasetIDs, docScope []string, limit int) ([]string, error) {
	if limit <= 0 {
		limit = navQueryRouteDocs
	}
	seen := map[string]bool{}
	var out []string
	var lastErr error
	// Each dataset routes in its own tenant index (a shared dataset lives in the
	// sharing tenant, not the conversation's).
	tenants := DatasetTenants(ctx, datasetIDs)
	for _, kbID := range datasetIDs {
		routed, err := navStructureRoute(ctx, tenants[kbID], kbID, query, kind, docScope, limit)
		if err != nil {
			lastErr = err
			common.DebugCtx(ctx, "navigate_structure: query route failed",
				zap.String("kb_id", kbID), zap.Error(err))
			continue
		}
		for _, pair := range routed {
			did := strings.TrimSpace(pair[0])
			if did == "" || seen[did] {
				continue
			}
			seen[did] = true
			out = append(out, did)
			if len(out) >= limit {
				return out, nil
			}
		}
	}
	if len(out) == 0 && lastErr != nil {
		return nil, lastErr
	}
	return out, nil
}

// structureRel is a parent->child relation of a compiled structure hierarchy.
type structureRel struct {
	from    string
	to      string
	relType string
}

// structureNode is a node of a compiled structure hierarchy during drill-down.
type structureNode struct {
	name           string
	nodeType       string
	desc           string
	sourceChunkIDs []string
}

// chunkWithText pairs a chunk id with its text for structure snippet ranking.
type chunkWithText struct {
	id   string
	text string
}

// structureRow is one compiled-structure row: the doc-store fields the structure
// reader reads.
type structureRow struct {
	DocumentName      string
	TemplateKind      string
	KnowledgeGraphKwd string
	SourceChunkIDs    []string
	Content           string
}

// structureReader reads a document's compiled structure rows. The production
// implementation reads from the doc-store; tests install a fake. Until a reader
// is installed (or the engine is available) navigate_structure reports
// EMPTY/no_structure, falling through to the text tools.
type structureReader interface {
	ReadStructure(ctx context.Context, tenantID, kbID, docID, kind string) ([]structureRow, error)
}

var structReaderInst structureReader

// setStructureReader installs the (production or test) structure reader.
func setStructureReader(r structureReader) {
	structReaderInst = r
}

func getStructureReader() structureReader {
	if structReaderInst != nil {
		return structReaderInst
	}
	return &engineStructureReader{}
}

// engineStructureReader reads compiled-structure rows directly from the
// doc-store via engine.Get(). It mirrors the harness loadStructureGraph, but is
// scoped to ONE document (the tool already knows which document to drill).
type engineStructureReader struct{}

func (engineStructureReader) ReadStructure(ctx context.Context, tenantID, kbID, docID, kind string) ([]structureRow, error) {
	de := engine.Get()
	if de == nil {
		return nil, nil
	}
	req := &enginetypes.SearchRequest{
		IndexNames:   IndexNamesFor(ctx, []string{kbID}),
		KbIDs:        []string{kbID},
		SelectFields: []string{"content_with_weight", "docnm_kwd", "source_chunk_ids", "compile_kwd", "compilation_template_kind_kwd", "type_kwd", "knowledge_graph_kwd"},
		Filter: map[string]interface{}{
			"doc_id": []string{docID}, "scope_kwd": "doc", "compile_kwd": kind,
			"knowledge_graph_kwd": []string{"graph", "entity", "relation"},
		},
		Limit:              3000,
		IncludeUnavailable: true,
	}
	res, err := de.Search(ctx, req)
	if err != nil || res == nil {
		return nil, err
	}
	rows := make([]structureRow, 0, len(res.Chunks))
	for _, row := range res.Chunks {
		kg := common.FirstEngineString(row["type_kwd"])
		if kg == "" {
			kg = common.FirstEngineString(row["knowledge_graph_kwd"])
		}
		sr := structureRow{
			DocumentName:      common.FirstEngineString(row["docnm_kwd"]),
			TemplateKind:      enginetypes.CompilationKind(row),
			KnowledgeGraphKwd: kg,
			SourceChunkIDs:    navStringList(row["source_chunk_ids"]),
			Content:           fmt.Sprint(row["content_with_weight"]),
		}
		rows = append(rows, sr)
	}
	return rows, nil
}

// navStringList coerces a doc-store column into a string slice: engines return
// []string, []interface{} or a bare string for the same field.
func navStringList(v any) []string {
	switch x := v.(type) {
	case []string:
		var out []string
		for _, s := range x {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		return out
	case []any:
		var out []string
		for _, item := range x {
			if s := strings.TrimSpace(stringFromAny(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	case string:
		if s := strings.TrimSpace(x); s != "" {
			return []string{s}
		}
	}
	return nil
}

// The storage shape identifies how to parse a row. Only its compilation kind
// identifies which tool can use it, including compact graph-shaped PageIndex rows.
func parseCompiledStructure(rows []structureRow, kind string) ([]map[string]any, []map[string]any, string) {
	var entities, relations []map[string]any
	var title string
	for _, row := range rows {
		if row.TemplateKind != kind || kind == "" {
			continue
		}
		graph, ok := decodeJSONObject(row.Content)
		if !ok {
			continue
		}
		before := len(entities) + len(relations)
		switch row.KnowledgeGraphKwd {
		case "graph":
			entities = append(entities, objectList(graph["entities"])...)
			relations = append(relations, objectList(graph["relations"])...)
		case "entity":
			if len(row.SourceChunkIDs) > 0 {
				graph["source_chunk_ids"] = row.SourceChunkIDs
			}
			entities = append(entities, graph)
		case "relation":
			relations = append(relations, graph)
		}
		// A row's graph/entity/relation shape does not identify the compiler.
		if len(entities)+len(relations) > before && title == "" {
			title = row.DocumentName
		}
	}
	return entities, relations, title
}

// structureGraphFromRaw maps what parseCompiledStructure returns onto the typed
// nodes/relations the drill-down consumes (entity -> node conversion included so
// the drill-down only ever sees structureNode).
func structureGraphFromRaw(rawEntities, rawRels []map[string]any) ([]structureNode, []structureRel) {
	var out []structureNode
	for _, e := range rawEntities {
		name, _ := e["name"].(string)
		if strings.TrimSpace(name) == "" {
			continue
		}
		typ, _ := e["type"].(string)
		desc, _ := e["description"].(string)
		out = append(out, structureNode{name: name, nodeType: typ, desc: desc, sourceChunkIDs: navStringList(e["source_chunk_ids"])})
	}
	var rels []structureRel
	for _, r := range rawRels {
		// Per-relation rows use source/target. Document graph blobs
		// carry from/to instead. Never combine two partial endpoint pairs.
		pRaw, _ := r["source"].(string)
		cRaw, _ := r["target"].(string)
		if pRaw == "" && cRaw == "" {
			pRaw, _ = r["from"].(string)
			cRaw, _ = r["to"].(string)
		}
		p := strings.TrimSpace(pRaw)
		c := strings.TrimSpace(cRaw)
		if p == "" || c == "" || p == c {
			continue
		}
		relType, _ := r["type"].(string)
		rels = append(rels, structureRel{from: p, to: c, relType: relType})
	}
	return out, rels
}

// queryTerms keeps Unicode words, including Chinese names in the outline.
func queryTerms(q string) []string {
	terms := strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_'
	})
	return slices.DeleteFunc(terms, func(s string) bool { return utf8.RuneCountInString(s) < 2 })
}

// matchingTerms keeps repeated query terms because each contributes to the
// branch score. The trace lists a term only once.
func (n structureNode) matchingTerms(terms []string) iter.Seq[string] {
	return func(yield func(string) bool) {
		text := strings.ToLower(n.name + " " + n.desc)
		for _, t := range terms {
			if strings.Contains(text, t) && !yield(t) {
				return
			}
		}
	}
}

// buildTocTree mirrors _build_toc_tree: a name->node map, the parent->children
// map, the child->parent map (single parent, last-wins) and the root names.
func buildTocTree(nodes []structureNode, rels []structureRel) (map[string]structureNode, map[string][]string, map[string]string, []string) {
	byName := map[string]structureNode{}
	for _, n := range nodes {
		if n.name != "" {
			byName[n.name] = n
		}
	}
	children := map[string][]string{}
	parents := map[string]string{}
	for _, r := range rels {
		p, c := r.from, r.to
		if p == "" || c == "" || p == c {
			continue
		}
		if _, ok := children[p]; !ok {
			children[p] = []string{}
		}
		dup := false
		for _, x := range children[p] {
			if x == c {
				dup = true
				break
			}
		}
		if !dup {
			children[p] = append(children[p], c)
		}
		parents[c] = p
	}
	var roots []string
	for n := range byName {
		if _, has := parents[n]; !has {
			roots = append(roots, n)
		}
	}
	if len(roots) == 0 {
		for n := range byName {
			if _, has := children[n]; !has {
				roots = append(roots, n)
			}
		}
	}
	if len(roots) == 0 {
		for n := range byName {
			roots = append(roots, n)
		}
	}
	return byName, children, parents, roots
}

// collectChunkIDs mirrors _collect_chunk_ids: a deduped, capped union of source
// chunk ids across a set of nodes.
func collectChunkIDs(nodes []structureNode, capN int) []string {
	if capN <= 0 {
		capN = 32
	}
	var out []string
	for _, n := range nodes {
		for _, c := range n.sourceChunkIDs {
			if c == "" || slices.Contains(out, c) {
				continue
			}
			out = append(out, c)
			if len(out) >= capN {
				return out
			}
		}
	}
	return out
}

// drillKeptNodes selects the most relevant branches at each level and
// emits their nodes in outline order with the depth of each selected node.
func drillKeptNodes(terms []string, nodes []structureNode, rels []structureRel) ([]structureNode, map[string]int) {
	byName, children, parents, roots := buildTocTree(nodes, rels)
	if len(roots) == 0 {
		return nil, nil
	}
	// A chapter title need not repeat a matching heading. Pass the best
	// descendant score up its own branch before pruning the frontier.
	scores := make(map[string]int, len(byName))
	for name, node := range byName {
		score := 0
		for range node.matchingTerms(terms) {
			score++
		}
		for cur, depth := name, 0; cur != "" && depth <= structMaxDepth; cur, depth = parents[cur], depth+1 {
			scores[cur] = max(scores[cur], score)
		}
	}
	sort.Strings(roots)
	frontier := roots
	keptNames := map[string]bool{}
	depth := 0
	for len(frontier) > 0 && depth <= structMaxDepth {
		type scored struct {
			score int
			name  string
		}
		var scoredList []scored
		for _, n := range frontier {
			if _, ok := byName[n]; ok && !keptNames[n] {
				scoredList = append(scoredList, scored{scores[n], n})
			}
		}
		if len(scoredList) == 0 {
			break
		}
		sort.SliceStable(scoredList, func(i, j int) bool { return scoredList[i].score > scoredList[j].score })
		var top []scored
		for _, s := range scoredList {
			if s.score >= structRelevanceMin {
				top = append(top, s)
				if len(top) >= structBranchK {
					break
				}
			}
		}
		if len(top) == 0 {
			break
		}
		var next []string
		for _, s := range top {
			keptNames[s.name] = true
			next = append(next, children[s.name]...)
		}
		frontier = next
		depth++
	}

	// Emit each selected branch together. A visited check also handles
	// shared children and cycles in graph-shaped structures.
	var kept []structureNode
	depthOf := map[string]int{}
	var visit func(string, int)
	visit = func(name string, depth int) {
		if !keptNames[name] || depth > structMaxDepth {
			return
		}
		if _, seen := depthOf[name]; seen {
			return
		}
		depthOf[name] = depth
		kept = append(kept, byName[name])
		for _, child := range children[name] {
			visit(child, depth+1)
		}
	}
	for _, name := range roots {
		visit(name, 0)
	}
	return kept, depthOf
}

// navTypeOr returns a node type, defaulting to "other" (a missing key reads as
// absent, not "<nil>").
func navTypeOr(t string) string {
	if t == "" {
		return "other"
	}
	return t
}

// navOutlineLine renders one "- name (type): desc [chunks: c1,c2]" line.
func navOutlineLine(node structureNode, depth int, terms []string, trace *NavigationTrace) string {
	line := strings.Repeat("  ", depth) + "- " + node.name + " (" + navTypeOr(node.nodeType) + ")"
	if node.desc != "" {
		line += ": " + snippetRunes(node.desc, structDescSnippet)
	}
	anchors := collectChunkIDs([]structureNode{node}, 8)
	if len(anchors) != 0 {
		line += " [chunks: " + strings.Join(anchors, ",") + "]"
	}
	trace.addItem(node, depth, terms, len(anchors))
	return line
}

// renderOutline mirrors _render_outline: a compact flat outline of entities then
// relations (fallback when no query terms are usable).
func renderOutline(nodes []structureNode, rels []structureRel, trace *NavigationTrace) string {
	var lines []string
	capE, capR := 40, 40
	for i, n := range nodes {
		if i >= capE || n.name == "" {
			continue
		}
		lines = append(lines, navOutlineLine(n, 0, nil, trace))
	}
	for i, r := range rels {
		if i >= capR || r.from == "" || r.to == "" {
			continue
		}
		rt := r.relType
		if rt == "" {
			rt = "related_to"
		}
		lines = append(lines, "- "+r.from+" -["+rt+"]-> "+r.to)
	}
	return strings.Join(lines, "\n")
}

// renderTocDrilldown drills a document's compiled structure toward the query: no
// usable query terms fall back to the flat outline, otherwise the tree is
// descended by keyword relevance. loader, when non-nil, fetches chunk texts so
// short snippets can be appended.
func renderTocDrilldown(query string, nodes []structureNode, rels []structureRel, loader func(ids []string) []chunkWithText, trace *NavigationTrace) string {
	terms := queryTerms(query)
	if len(terms) == 0 {
		return renderOutline(nodes, rels, trace)
	}
	kept, depthOf := drillKeptNodes(terms, nodes, rels)
	if len(kept) == 0 {
		return renderOutline(nodes, rels, trace)
	}
	var visibleTerms []string
	if trace != nil {
		trace.Mode = "focused"
		// Redact before splitting. A credential split into individual words
		// may otherwise lose the prefix that identifies it as sensitive.
		for _, term := range queryTerms(traceText(query, 180)) {
			if slices.Contains(terms, term) {
				visibleTerms = append(visibleTerms, term)
			}
		}
	}
	var lines []string
	count := len(kept)
	if count > structMaxNodes {
		count = structMaxNodes
	}
	for _, e := range kept[:count] {
		e.name = strings.TrimSpace(e.name)
		if e.name == "" {
			continue
		}
		lines = append(lines, navOutlineLine(e, depthOf[e.name], visibleTerms, trace))
	}
	if loader != nil {
		wanted := collectChunkIDs(kept, 32)
		if len(wanted) > 0 {
			chunks := loader(wanted)
			capN := len(chunks)
			if capN > structMaxChunks {
				capN = structMaxChunks
			}
			for _, c := range chunks[:capN] {
				text := strings.TrimSpace(c.text)
				if text == "" {
					continue
				}
				excerpt := snippetRunes(text, 300)
				lines = append(lines, "- [chunk "+c.id+"]: "+excerpt)
				if trace != nil {
					trace.Excerpts = append(trace.Excerpts, traceText(excerpt, 180))
				}
			}
		}
	}
	return strings.Join(lines, "\n")
}

// structureDocSegment renders one <doc> element (doc_id / entities / relations
// plus the <structure> outline).
func structureDocSegment(docID string, rank, entities, relations int, outline string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `  <doc rank="%d" doc_id="%s" entities="%d" relations="%d">`, rank, xmlEscape(docID), entities, relations)
	if outline != "" {
		b.WriteString("\n    <structure>" + xmlEscape(outline) + "</structure>")
	}
	b.WriteString("\n  </doc>")
	return b.String()
}

// navigateStructures renders the compiled structures of the given documents into
// a single <structure_navigation> with one <doc> per readable structure. A
// document without a compiled structure of the requested kind is skipped; an
// empty result (no doc carried a structure) reports no_structure.
func navigateStructures(ctx context.Context, tenantID string, query string, docIDs, datasetIDs []string, kind string, reader structureReader) string {
	if len(docIDs) == 0 {
		return navStructEmpty("no matching document for " + kind)
	}
	var segs []string
	for _, did := range docIDs {
		outline, entities, relations, ok := readStructureDocCore(ctx, tenantID, query, did, kind, datasetIDs, reader)
		if !ok {
			continue
		}
		segs = append(segs, structureDocSegment(did, len(segs)+1, entities, relations, outline))
	}
	if len(segs) == 0 {
		return navStructEmpty("no compiled structure for " + kind)
	}
	parts := append([]string{
		fmt.Sprintf(`<structure_navigation count="%d" query="%s" kind="%s">`, len(segs), xmlEscape(query), xmlEscape(kind)),
	}, segs...)
	parts = append(parts, "</structure_navigation>")
	return strings.Join(parts, "\n")
}

// readStructureDocCore reads ONE document's compiled structure of the requested
// kind and drills it toward the query. It returns the rendered outline, the
// entity/relation counts, and whether the document carried a structure at all.
func readStructureDocCore(ctx context.Context, tenantID, query, docID, kind string, datasetIDs []string, reader structureReader) (string, int, int, bool) {
	if query == "" || docID == "" {
		return "", 0, 0, false
	}

	var nodes []structureNode
	var rels []structureRel
	var title string

	for _, kbID := range datasetIDs {
		rows, err := reader.ReadStructure(ctx, tenantID, kbID, docID, kind)
		if err != nil {
			common.DebugCtx(ctx, "navigate_structure: read failed",
				zap.String("kb_id", kbID), zap.String("doc_id", docID), zap.Error(err))
			continue
		}
		if len(rows) == 0 {
			continue
		}
		entities, relations, name := parseCompiledStructure(rows, kind)
		es, rs := structureGraphFromRaw(entities, relations)
		if title == "" {
			title = name
		}
		nodes = append(nodes, es...)
		rels = append(rels, rs...)
	}
	if len(nodes) == 0 {
		return "", 0, 0, false
	}
	loader := func(ids []string) []chunkWithText { return structureNodeLoader(ctx, datasetIDs, docID, ids) }
	call := currentRetrieval(ctx)
	trace := call.beginNavigation(title, len(nodes), len(rels))
	outline := renderTocDrilldown(query, nodes, rels, loader, trace)
	if call != nil {
		call.count("docs", 1)
		call.count("entities", len(nodes))
		call.count("relations", len(rels))
		call.artifact(kind)
		call.outline(title, outline)
	}
	return outline, len(nodes), len(rels), true
}

// structureNodeLoader fetches chunk texts by id for the drill-down snippet pass.
func structureNodeLoader(ctx context.Context, datasetIDs []string, docID string, ids []string) []chunkWithText {
	de := engine.Get()
	if de == nil || len(ids) == 0 {
		return nil
	}
	req := &enginetypes.SearchRequest{
		IndexNames:   IndexNamesFor(ctx, datasetIDs),
		KbIDs:        datasetIDs,
		SelectFields: []string{"content_with_weight", "docnm_kwd", "doc_id", "id"},
		Filter:       map[string]interface{}{"id": ids, "doc_id": docID, "available_int": 1, "must_not": map[string]interface{}{"exists": "compile_kwd"}},
		Limit:        len(ids),
	}
	res, err := de.Search(ctx, req)
	if err != nil || res == nil {
		return nil
	}
	out := make([]chunkWithText, 0, len(res.Chunks))
	for _, c := range res.Chunks {
		id := common.FirstEngineString(c["id"])
		if id == "" {
			continue
		}
		out = append(out, chunkWithText{id: id, text: fmt.Sprint(c["content_with_weight"])})
	}
	return out
}

// structureScope returns the single public scope shown in retrieval traces.
// "catalog" is the API's default PageIndex lookup.
func structureScope(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "", "catalog", "page_index", "pageindex", "page-index":
		return "page_index"
	case "mindmap", "mind_map", "concept":
		return "mindmap"
	case "graph", "knowledge_graph", "kg", "entity", "ontology":
		return "graph"
	case "tree":
		return "tree"
	case "timeline":
		return "timeline"
	default:
		return ""
	}
}

func decodeJSONObject(s string) (map[string]any, bool) {
	v := firstJSONValue(s)
	m, ok := v.(map[string]any)
	return m, ok
}

// firstJSONValue finds the first JSON object in s (tolerating surrounding prose or
// code fences) and returns it decoded.
func firstJSONValue(s string) any {
	start := strings.Index(s, "{")
	if start < 0 {
		return nil
	}
	depth := 0
	inStr := false
	escaped := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if inStr {
			// Inside a string literal a backslash escapes the next byte, so a
			// `\"` must not be read as the closing quote (which would flip the
			// in-string state and corrupt the brace depth - observed with entity
			// descriptions that carry escaped quotes).
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				raw := s[start : i+1]
				var v any
				if err := json.Unmarshal([]byte(raw), &v); err == nil {
					return v
				}
				return nil
			}
		}
	}
	return nil
}

func objectList(v any) []map[string]any {
	list, _ := v.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// snippetRunes truncates s to at most n runes, appending an ellipsis when cut.
func snippetRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// navStructEmpty returns the empty <structure_navigation count="0"> XML carrying
// an optional error="..." attribute, mirroring the harness navigation contract.
func navStructEmpty(label string) string {
	attr := ""
	if label != "" {
		attr = ` error="` + xmlEscape(label) + `"`
	}
	return "<structure_navigation count=\"0\"" + attr + ">\n</structure_navigation>"
}

// NavigateStructureTool drills a document's compiled structure. It is stateless:
// the tenant and dataset scope are injected at construction from the session.
type NavigateStructureTool struct {
	tenantID   string
	datasetIDs []string
}

// NewNavigateStructureTool returns a NavigateStructureTool scoped to the given
// tenant and datasets, implementing eino's runtime.InvokableTool.
func NewNavigateStructureTool(tenantID string, datasetIDs []string) *NavigateStructureTool {
	return &NavigateStructureTool{tenantID: tenantID, datasetIDs: datasetIDs}
}

// Info returns the tool's metadata for the chat model.
func (g *NavigateStructureTool) Info(_ context.Context) (*schema.ToolInfo, error) {
	schemaJSON := `{
  "type": "object",
  "properties": {
    "query": {
      "type": "string",
      "description": "REQUIRED: the question (or topic) to focus the structure drill on. Phrase it as the subject you are investigating."
    },
    "doc_id": {
      "type": "string",
      "description": "OPTIONAL: the document to drill, taken from a navigate_tree <doc doc_id> result. Omit it to route the query yourself and drill the best-matching documents' structure directly (no navigate_tree call needed)."
    },
    "doc_ids": {
      "type": "array",
      "description": "Optional explicit document ids to drill (at most 10). When omitted, doc_id is used; when both are omitted the query is routed.",
      "items": { "type": "string" },
      "maxItems": 10
    },
    "kind": {
      "type": "string",
      "description": "Select exactly one product. Default: page_index. catalog also selects PageIndex only.",
      "enum": ["page_index","catalog","mindmap","tree","graph","timeline"]
    },
    "keywords": {
      "type": "string",
      "description": "Optional extra keywords that enrich the drill query without being required to match."
    },
    "dataset_ids": {
      "type": "array",
      "description": "Optional dataset ids to restrict to (at most 10). When omitted, the current conversation's bound datasets are used.",
      "items": { "type": "string" },
      "maxItems": 10
    }
  },
  "required": ["query"]
}`
	s := &jsonschema.Schema{}
	if err := json.Unmarshal([]byte(schemaJSON), s); err != nil {
		return nil, fmt.Errorf("navigate_structure: parse schema: %w", err)
	}
	return &schema.ToolInfo{
		Name:        navigateStructureToolName,
		Desc:        navigateStructureToolDescription,
		ParamsOneOf: schema.NewParamsOneOfByJSONSchema(s),
	}, nil
}

// InvokableRun drills the document structure and returns the XML
// <structure_navigation> document.
func (g *NavigateStructureTool) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...einotool.Option) (string, error) {
	return guardedToolRun(ctx, navigateStructureToolName, g.invokableRun, argumentsInJSON)
}

func (g *NavigateStructureTool) invokableRun(ctx context.Context, argumentsInJSON string) (string, error) {
	var args navigateStructureArgs
	if err := json.Unmarshal([]byte(argumentsInJSON), &args); err != nil {
		return "", fmt.Errorf("navigate_structure: parse arguments: %w", err)
	}
	kind := enginetypes.CanonicalCompilationKind(structureScope(args.Kind))
	if kind == "" {
		return "", fmt.Errorf("navigate_structure: unsupported compilation kind")
	}
	query := strings.TrimSpace(args.Query)
	if query == "" {
		return "", fmt.Errorf("navigate_structure: query is required and must be a non-empty string")
	}
	// Entry trace: logged BEFORE the enablement check and the backend call, so
	// the tool-usage gate can tell "never called" from "called and bailed out".
	common.InfoCtx(ctx, "agentic_rag: navigate_structure called",
		zap.String("query", query), zap.String("kind", kind),
		zap.Int("docs", len(args.DocIDs)))
	if !navToolEnabled(ctx, navigateStructureToolName) {
		// Marked unavailable for this conversation (bound datasets have no
		// compiled structure): skip the backend and return the same verdict the
		// caller falls back from.
		common.DebugCtx(ctx, "navigate_structure: marked unavailable; skipping backend (no structure)")
		return navStructEmpty("no structure"), nil
	}
	datasetIDs, err := resolveDatasetScope(g.datasetIDs, args.DatasetIDs)
	if err != nil {
		return "", fmt.Errorf("navigate_structure: %w", err)
	}
	if len(datasetIDs) == 0 {
		return navStructEmpty("no bound datasets"), nil
	}

	reader := getStructureReader()

	text := strings.TrimSpace(query + " " + strings.TrimSpace(args.Keywords))

	docIDs := args.DocIDs
	if len(docIDs) == 0 && args.DocID != "" {
		docIDs = []string{args.DocID}
	}
	if len(docIDs) > 0 {
		docIDs, err = resolveDocumentScope(ctx, docIDs)
		if err != nil {
			return "", fmt.Errorf("navigate_structure: %w", err)
		}
	}
	// An empty scope allows no documents at all, and the route reads a nil/empty
	// docScope as "the whole dataset", so answer before touching the backend.
	docScope, _ := resolveDocumentScope(ctx, nil)
	if docScope != nil && len(docScope) == 0 {
		return navStructEmpty("no documents in the conversation scope"), nil
	}
	// A doc_id is optional: with none, route the query ourselves so the tool is
	// usable in one call. The route carries the scope so the ranking budget is
	// spent inside the turn's documents.
	routedByQuery := false
	if len(docIDs) == 0 {
		docIDs, err = routeDocIDsForQuery(ctx, text, kind, datasetIDs, docScope, navQueryRouteDocs)
		if err != nil {
			return "", fmt.Errorf("navigate_structure: route failed: %w", err)
		}
		if len(docIDs) == 0 {
			return navStructEmpty("no matching document for " + kind), nil
		}
		routedByQuery = true
	}
	if len(docIDs) > 10 {
		docIDs = docIDs[:10]
	}

	out := navigateStructures(ctx, g.tenantID, text, docIDs, datasetIDs, kind, reader)
	// Per-call INFO: the tool-usage gate (kg_tool_calls) is read off the server
	// log, so a graph tool that rendered a structure without leaving a line here
	// cannot be told from one that was never called.
	common.InfoCtx(ctx, "agentic_rag: navigate_structure",
		zap.String("query", query),
		zap.Int("datasets", len(datasetIDs)),
		zap.Int("docs", len(docIDs)),
		zap.Bool("routed_by_query", routedByQuery),
		zap.Strings("names", docIDs),
		zap.Int("out_bytes", len(out)))
	return out, nil
}
