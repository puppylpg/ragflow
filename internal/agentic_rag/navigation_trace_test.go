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

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNavigationTraceFollowsRenderedBranchAndExcerpts(t *testing.T) {
	nodes := []structureNode{
		{name: "第二十九回"},
		{name: "老管营的劝说"},
		{name: "提议结拜", desc: "施恩拜武松为兄", sourceChunkIDs: []string{"internal-id", "internal-id"}},
		{name: "其他情节"},
	}
	rels := []structureRel{
		{from: "第二十九回", to: "老管营的劝说"},
		{from: "老管营的劝说", to: "提议结拜"},
		{from: "第二十九回", to: "其他情节"},
	}
	loader := func(ids []string) []chunkWithText {
		if !slices.Equal(ids, []string{"internal-id"}) {
			t.Fatalf("unexpected chunk lookup: %v", ids)
		}
		return []chunkWithText{{id: ids[0], text: "施恩纳头便拜了四拜。"}}
	}
	const query = "结拜 施恩 施恩"
	ctx, collector := WithRetrievalTrace(t.Context())
	_, call := startRetrieval(ctx, navigateStructureToolName, `{"query":"结拜 施恩 施恩","kind":"mindmap"}`)
	trace := call.beginNavigation("第二十九回.txt", len(nodes), len(rels))
	out := renderTocDrilldown(query, nodes, rels, loader, trace)
	call.finish(false)
	if out != renderTocDrilldown(query, nodes, rels, loader, nil) || !strings.Contains(out, "[chunk internal-id]") {
		t.Fatalf("trace changed the model's outline: %s", out)
	}
	steps := collector.Snapshot()
	if len(steps) != 1 || len(steps[0].Navigation) != 1 || strings.Contains(mustJSONString(t, steps), "internal-id") {
		t.Fatalf("unexpected trace: %+v", steps)
	}
	doc := steps[0].Navigation[0]
	if len(doc.Items) != 3 || !slices.Equal(doc.Excerpts, []string{"施恩纳头便拜了四拜。"}) {
		t.Fatalf("unexpected document: %+v", doc)
	}
	leaf := doc.Items[2]
	if leaf.Depth != 2 || leaf.Parent != "老管营的劝说" || leaf.Description != nodes[2].desc || leaf.Sources != 1 ||
		!slices.Equal(leaf.Matched, []string{"结拜", "施恩"}) {
		t.Fatalf("unexpected leaf: %+v", leaf)
	}
	doc.Items[2].Name = "changed"
	doc.Items[2].Matched[0] = "changed"
	doc.Excerpts[0] = "changed"
	steps[0].Navigation[0].Document = "changed"
	if strings.Contains(mustJSONString(t, collector.Snapshot()), "changed") {
		t.Fatal("snapshot shares navigation state with the collector")
	}
}

func TestNavigationTraceOverviewKeepsOnlyLeadingNodes(t *testing.T) {
	nodes := []structureNode{{name: "第一条"}}
	for range traceMaxResults {
		nodes = append(nodes, structureNode{name: "后续条目"})
	}
	nodes = append(nodes, structureNode{name: "末条"})
	for _, query := range []string{"...", "未命中"} {
		call := &retrievalCall{}
		trace := call.beginNavigation("章回", len(nodes), 0)
		out := renderTocDrilldown(query, nodes, nil, nil, trace)
		if trace.Mode != "overview" || trace.Nodes != len(nodes) || len(trace.Items) != traceMaxResults ||
			trace.Items[0].Name != "第一条" || len(trace.Items[0].Matched) > 0 || !strings.Contains(out, "末条") ||
			strings.Contains(mustJSONString(t, trace), "末条") {
			t.Fatalf("unexpected overview for %s: %+v", query, trace)
		}
	}
}

func TestNavigationTraceRedactsBeforeBreakingQueryIntoTerms(t *testing.T) {
	const key = "sk-private123456789012"
	text := strings.Repeat("武松", 300)
	nodes := []structureNode{{name: key + " 武松", desc: key + " " + text, sourceChunkIDs: []string{"internal-id"}}}
	call := &retrievalCall{}
	trace := call.beginNavigation(key, 1, 0)
	renderTocDrilldown(key+" 武松", nodes, nil, func([]string) []chunkWithText {
		return []chunkWithText{{id: "internal-id", text: key + " " + text}}
	}, trace)
	if len(trace.Items) != 1 || !slices.Equal(trace.Items[0].Matched, []string{"武松"}) || len(trace.Excerpts) != 1 {
		t.Fatalf("unexpected preview: %+v", trace)
	}
	if strings.Contains(mustJSONString(t, trace), "private") || utf8.RuneCountInString(trace.Excerpts[0]) > 183 ||
		utf8.RuneCountInString(trace.Items[0].Description) > 163 {
		t.Fatal("unbounded or unredacted preview")
	}
}
