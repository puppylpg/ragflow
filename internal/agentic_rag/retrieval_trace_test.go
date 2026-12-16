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
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"ragflow/internal/agent/runtime"
)

func TestRetrievalTraceParallelCallsPublishInStartOrder(t *testing.T) {
	ctx, trace := WithRetrievalTrace(t.Context())
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		guardedToolRun(ctx, grepChunksToolName, func(ctx context.Context, _ string) (string, error) {
			close(started)
			<-release
			return formatLocateResultsXML(ctx, grepChunksToolName, "first", noticeHits("a")), nil
		}, `{"query":"first"}`)
	}()
	<-started
	guardedToolRun(ctx, graphExploreToolName, func(ctx context.Context, _ string) (string, error) {
		return renderKgExplore(ctx, "second", KgExploreResult{}), nil
	}, `{"query":"second"}`)
	partial := trace.Snapshot()
	close(release)
	<-done
	if len(partial) != 1 || partial[0].Query != "second" || partial[0].Status != "empty" || len(partial[0].Artifacts) != 0 {
		t.Fatalf("partial trace = %+v", partial)
	}
	steps := trace.Snapshot()
	if len(steps) != 2 || steps[0].Query != "first" || steps[0].Status != "ok" || steps[1].Query != "second" || steps[0].Counts["hits"] != 1 || len(steps[0].Results) != 1 || len(steps[0].Artifacts) != 1 {
		t.Fatalf("completed trace = %+v", steps)
	}
	steps[0].Counts["hits"] = 0
	steps[0].Artifacts[0] = "changed"
	steps[0].Results[0].Text = "changed"
	if first := trace.Snapshot()[0]; first.Counts["hits"] != 1 || first.Results[0].Text != "snip a" || first.Artifacts[0] != "original" {
		t.Errorf("mutated collector via snapshot: %+v", first)
	}
	var disabled *RetrievalTrace
	if disabled.Snapshot() != nil {
		t.Error("disabled trace returned data")
	}
}

func TestRetrievalTraceDetachesCompiledDetailsAndDiscardsFailures(t *testing.T) {
	ctx, trace := WithRetrievalTrace(t.Context())
	_, wiki := startRetrieval(ctx, wikiQueryToolName, `{"query":"老管营","intent":"private"}`)
	wiki.WikiPages = []WikiTracePage{{Sections: []string{"身份与立场"}, Documents: []string{"第二十九回"}}}
	wiki.finish(false)
	_, nav := startRetrieval(ctx, navigateStructureToolName, `{"kind":"mindmap","query":"景阳冈"}`)
	nav.Navigation = []NavigationTrace{{
		Items: []NavigationItem{{Matched: []string{"景阳冈"}}}, Excerpts: []string{"三碗不过冈"},
	}}
	nav.finish(false)
	_, failed := startRetrieval(ctx, wikiQueryToolName, "{}")
	failed.WikiPages, failed.Navigation = wiki.WikiPages, nav.Navigation
	failed.finish(true)
	steps := trace.Snapshot()
	if len(steps) != 3 || steps[0].Scope != "wiki" || steps[0].Query != "老管营" ||
		steps[2].Status != "error" || steps[2].WikiPages != nil || steps[2].Navigation != nil {
		t.Fatalf("unexpected trace: %+v", steps)
	}
	steps[0].WikiPages[0].Sections[0] = "changed"
	steps[0].WikiPages[0].Documents[0] = "changed"
	steps[1].Navigation[0].Items[0].Matched[0] = "changed"
	steps[1].Navigation[0].Excerpts[0] = "changed"
	if value := mustJSONString(t, trace.Snapshot()); strings.Contains(value, "changed") || strings.Contains(value, "private") {
		t.Fatal("compiled details contained private arguments or mutable snapshot data")
	}
}

func TestRetrievalTraceBoundedRedactedAndSeparateFromThoughts(t *testing.T) {
	ctx, trace := WithRetrievalTrace(t.Context())
	for _, name := range []string{thinkToolName, todoWriteToolName, runJavascriptToolName, "custom"} {
		guardedToolRun(ctx, name, func(context.Context, string) (string, error) { return "private data", nil }, `{"query":"private input"}`)
	}
	long := strings.Repeat("检索", 500)
	guardedToolRun(ctx, searchBm25ChunksToolName, func(ctx context.Context, _ string) (string, error) {
		hits := noticeHits("1", "2", "3", "4", "5", "6")
		hits[0].snippet = "Bearer private-token https://example.org/doc?secret=private-param " + long
		hits[1].snippet = "API_KEY=private-key sk-abcdeprivate123456789"
		hits[2].chunk.DocumentName = "ragflow-privatekey1234567890"
		return formatLocateResultsXML(ctx, searchBm25ChunksToolName, "title", hits), nil
	}, `{"queries":["title","password=private-password"],"intent":"private thought","dataset_ids":["private-scope"]}`)
	guardedToolRun(ctx, grepChunksToolName, func(context.Context, string) (string, error) {
		return "", errors.New("private backend error")
	}, `{}`)
	guardedToolRun(ctx, searchChunksToolName, func(context.Context, string) (string, error) {
		return toolErrorXML(searchChunksToolName, "error", "private transport"), nil
	}, `{}`)
	steps := trace.Snapshot()
	if len(steps) != 3 || steps[0].Counts["hits"] != 6 || len(steps[0].Results) != traceMaxResults ||
		!strings.Contains(steps[0].Query, "title") || steps[1].Status != "error" || steps[2].Status != "error" {
		t.Fatalf("unexpected trace: %+v", steps)
	}
	for _, result := range steps[0].Results {
		if !utf8.ValidString(result.Text) || utf8.RuneCountInString(result.Text) > 163 {
			t.Fatal("unbounded or malformed preview")
		}
	}
	if strings.Contains(mustJSONString(t, steps), "private") {
		t.Fatal("private content leaked into retrieval trace")
	}
}

func TestRetrievalTraceGraphOnlyIncludesServedResults(t *testing.T) {
	ctx, trace := WithRetrievalTrace(kgExploreContext(t))
	graph := KgExploreResult{
		Entities:  []KgEntity{{Name: "A", Type: "person", compileKind: "graph"}, {Name: "B", Type: "person", compileKind: "tree"}},
		Relations: []KgRelation{{From: "A", To: "B", Type: "ally"}},
		Passages:  []KgPassage{{ChunkID: "one", DocName: "one.txt", Content: "A helped B."}},
	}
	for len(graph.Entities) <= graphExploreMaxEntities {
		graph.Entities = append(graph.Entities, KgEntity{Name: "extra"})
	}
	graph.Entities[graphExploreMaxEntities].compileKind = "page_index"
	installFakeKgService(t, &fakeKgService{result: graph})
	_, err := NewGraphExploreTool("tenant", []string{"kb"}).InvokableRun(ctx, `{"query":"A B"}`)
	if err != nil {
		t.Fatal(err)
	}
	steps := trace.Snapshot()
	if len(steps) != 1 || steps[0].Counts["entities"] != graphExploreMaxEntities || steps[0].Counts["relations"] != 1 || steps[0].Counts["passages"] != 1 ||
		!slices.Equal(steps[0].Artifacts, []string{"graph", "tree", "original"}) || len(steps[0].Results) != 4 || steps[0].Results[2].Text != "A → B" || steps[0].Results[3].Title != "one.txt" {
		t.Fatalf("unexpected graph trace: %+v", steps)
	}
}

func TestRetrievalTraceStructureUsesStoredKindNotRequestOrRowShape(t *testing.T) {
	ctx, trace := WithRetrievalTrace(t.Context())
	row := graphRow()
	row.TemplateKind = "page_index"
	row.DocumentName = "Chapter 1"
	installFakeStructureReader(t, fakeStructureReader{byDoc: map[string][]structureRow{"d1": {row, {TemplateKind: "tree", KnowledgeGraphKwd: "entity", Content: "invalid"}}}})
	tool := NewNavigateStructureTool("tenant", []string{"kb"})
	if _, err := tool.InvokableRun(ctx, `{"query":"...","doc_id":"d1","kind":"catalog"}`); err != nil {
		t.Fatal(err)
	}
	steps := trace.Snapshot()
	if len(steps) != 1 || steps[0].Counts["docs"] != 1 || !slices.Equal(steps[0].Artifacts, []string{"page_index"}) ||
		len(steps[0].Results) != 1 || steps[0].Results[0].Title != "Chapter 1" || !strings.Contains(steps[0].Results[0].Text, "Alpha") {
		t.Fatalf("unexpected structure trace: %+v", steps)
	}
}

func TestRetrievalTraceIncludesPrefetchAndAttachedClaims(t *testing.T) {
	installClaimProbe(t, true)
	installAnchorSearch(t, func(context.Context, string, []string, []string, string, int) []runtime.RetrievalChunk {
		return chunkPage("c1")
	})
	installClaimLookup(t, func(context.Context, string, []string, []string, []string, int) []claimHit {
		row := claimRow("Acme opened", "doc", "evidence", "c1")
		row["compile_kwd"] = "tree"
		hit, ok := parseClaimHit(row)
		if !ok {
			t.Fatal("claim parse failed")
		}
		return []claimHit{hit}
	})
	ctx, trace := WithRetrievalTrace(kgExploreContext(t))
	prefetchCompiledEvidence(ctx, "t", []string{"kb"}, questionMessages("Acme"))
	ctx = withCompiledRun(ctx, "t", []string{"kb"})
	guardedToolRun(ctx, grepChunksToolName, func(ctx context.Context, _ string) (string, error) {
		return formatLocateResultsXML(ctx, grepChunksToolName, "Acme", noticeHits("c1")), nil
	}, `{"query":"Acme"}`)
	steps := trace.Snapshot()
	if len(steps) != 2 || steps[0].Tool != "compiled_prefetch" || steps[0].Counts["claims"] != 1 ||
		steps[1].Counts["hits"] != 1 || steps[1].Counts["claims"] != 1 || !slices.Equal(steps[1].Artifacts, []string{"claim", "tree", "original"}) ||
		len(steps[1].Results) != 2 || steps[1].Results[0].Kind != "claim" || steps[1].Results[1].Kind != "original" {
		t.Fatalf("unexpected claims trace: %+v", steps)
	}
}

func TestRetrievalTraceRequestIsDistinctFromSources(t *testing.T) {
	ctx, trace := WithRetrievalTrace(t.Context())
	_, empty := startRetrieval(ctx, navigateStructureToolName, `{"kind":"mind_map","doc_id":"unpublished"}`)
	empty.finish(false)
	_, passage := startRetrieval(ctx, listChunksToolName, `{"raw":true,"number_neighbors":2,"anchor_chunk_ids":["secret"]}`)
	passage.finish(false)
	_, structure := startRetrieval(ctx, navigateStructureToolName, `{}`)
	structure.outline("Book", "- Title [chunks: secret,secret2]\n- [chunk secret]: Text")
	structure.finish(false)
	steps := trace.Snapshot()
	if steps[0].Scope != "mindmap" || len(steps[0].Artifacts) > 0 || steps[0].Status != "empty" ||
		steps[1].Scope != "original" || steps[1].Neighbors == nil || *steps[1].Neighbors != 2 ||
		steps[2].Scope != "page_index" || !slices.Contains(steps[2].Artifacts, "original") ||
		strings.Contains(mustJSONString(t, steps), "secret") || strings.Contains(mustJSONString(t, steps), "unpublished") {
		t.Fatalf("unexpected trace: %+v", steps)
	}
}
