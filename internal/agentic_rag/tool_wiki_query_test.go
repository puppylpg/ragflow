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
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"ragflow/internal/engine/types"
)

func wikiTestRow(title string) map[string]any {
	return map[string]any{
		"compile_kwd": "wiki", "type_kwd": "wiki_page", "scope_kwd": "dataset", "available_int": float64(1),
		"kb_id": "shared", "doc_id": "shared", "title_kwd": title, "slug_kwd": "entity/person/" + title,
		"content_with_weight": "# " + title + "\n\n**老管营**是[施恩](artifact/private/entity/person/施恩)的父亲。\n\n## 陈述冤情与结拜\n正文 & <source>\n## 送行\n正文",
	}
}

func TestWikiQueryPublishedPagesAndSourcePointers(t *testing.T) {
	ctx, trace := WithRetrievalTrace(WithDatasetTenants(t.Context(), map[string]string{"shared": "owner", "unbound": "other"}))
	page := wikiTestRow("老管营")
	page["source_chunk_ids"] = []any{"c1", "c1", "c2"}
	w := &wikiQueryTool{datasetIDs: []string{"shared"}, docEngine: kgSeedEngine{search: func(req *types.SearchRequest) ([]map[string]any, error) {
		if !slices.Equal(req.IndexNames, []string{"ragflow_owner"}) || !slices.Equal(req.KbIDs, []string{"shared"}) || req.Filter["available_int"] != 1 {
			t.Fatalf("unexpected authorization scope: %+v", req)
		}
		if ids, ok := req.Filter["id"].([]string); ok {
			if !slices.Equal(ids, []string{"c1", "c2"}) || req.Filter["must_not"].(map[string]any)["exists"] != "compile_kwd" || slices.Contains(req.SelectFields, "content_with_weight") {
				t.Fatalf("source lookup must only resolve original chunk pointers: %+v", req)
			}
			return []map[string]any{
				{"kb_id": "shared", "doc_id": "d29", "id": "c1", "docnm_kwd": "第二十九回"},
				{"kb_id": "shared", "doc_id": "d30", "id": "c2", "docnm_kwd": "第三十回"},
				{"kb_id": "unbound", "doc_id": "forbidden", "id": "c2"},
				{"kb_id": "shared", "doc_id": "forbidden", "id": "unrelated"},
			}, nil
		}
		if req.Filter["compile_kwd"] != "wiki" || req.Filter["type_kwd"] != "wiki_page" || req.Filter["scope_kwd"] != "dataset" || req.IncludeUnavailable {
			t.Fatalf("unexpected wiki scope: %+v", req)
		}
		filters := types.FilterClauses(req.Filter["or"])
		if len(filters) != 2 || !slices.Contains(filters[0]["title_kwd"].([]string), "老管营") {
			t.Fatalf("missing term: %+v", filters)
		}
		rows := []map[string]any{page, wikiTestRow("无关词条")}
		for key, value := range map[string]any{"scope_kwd": "doc", "type_kwd": "wiki_section", "compile_kwd": "graph", "available_int": 0, "kb_id": "unbound"} {
			invalid := maps.Clone(page)
			invalid[key] = value
			invalid["content_with_weight"] = "forbidden"
			rows = append(rows, invalid)
		}
		return rows, nil
	}}}
	result, err := w.InvokableRun(ctx, `{"query":"请介绍老管营的事迹"}`)
	if err != nil || strings.Count(result, "<page ") != 1 || strings.Count(result, "<source ") != 2 ||
		!strings.Contains(result, `doc_id="d29"`) || !strings.Contains(result, `chunk_id="c2"`) || !strings.Contains(result, "正文 &amp; &lt;source&gt;") {
		t.Fatalf("expected one page and two resolved sources: %s (%v)", result, err)
	}
	for _, needle := range []string{"forbidden", "ref=", "artifact/", "无关词条"} {
		if strings.Contains(result, needle) {
			t.Errorf("unexpected %q in %s", needle, result)
		}
	}
	steps := trace.Snapshot()
	if len(steps) != 1 || steps[0].Status != "ok" || steps[0].Scope != "wiki" || steps[0].Counts["pages"] != 1 || len(steps[0].WikiPages) != 1 || !slices.Equal(steps[0].Artifacts, []string{"wiki"}) {
		t.Fatalf("trace: %+v", steps)
	}
	got := steps[0].WikiPages[0]
	if got.Title != "老管营" || got.Slug != "entity/person/老管营" || got.Excerpt != "老管营是施恩的父亲。" ||
		got.Sources != 2 || !slices.Equal(got.Sections, []string{"陈述冤情与结拜", "送行"}) ||
		!slices.Equal(got.Documents, []string{"第二十九回", "第三十回"}) {
		t.Fatalf("page preview: %+v", got)
	}
}

func TestWikiQueryFailsClosed(t *testing.T) {
	w := &wikiQueryTool{datasetIDs: []string{"shared"}, docEngine: kgSeedEngine{search: func(*types.SearchRequest) ([]map[string]any, error) { t.Fatal("restricted lookup"); return nil, nil }}}
	ctx := WithDatasetTenants(t.Context(), map[string]string{"shared": "owner"})
	for _, ids := range [][]string{{}, {"d29"}} {
		_, _ = w.InvokableRun(withDocumentScope(ctx, ids), `{"query":"老管营"}`)
	}
	_, _ = w.InvokableRun(WithDatasetTenants(t.Context(), map[string]string{"other": "owner"}), `{"query":"老管营"}`)
	w.docEngine = kgSeedEngine{search: func(*types.SearchRequest) ([]map[string]any, error) {
		return nil, errors.New("internal connection details")
	}}
	ctx, trace := WithRetrievalTrace(ctx)
	result, _ := w.InvokableRun(ctx, `{"query":"老管营"}`)
	if !strings.Contains(result, "tool_error") || strings.Contains(result, "internal connection details") || trace.Snapshot()[0].Status != "error" {
		t.Fatalf("unsafe error: %s %+v", result, trace.Snapshot())
	}
}

func TestWikiQuerySelectionAndPreview(t *testing.T) {
	if _, err := ParseOverride(map[string]any{"tools": []string{"wiki_query", "list_chunks", "grep_chunks"}}); err != nil {
		t.Fatal(err)
	}
	ctx := WithDatasetTenants(t.Context(), map[string]string{"shared": "owner"})
	w := &wikiQueryTool{datasetIDs: []string{"shared"}, docEngine: kgSeedEngine{search: func(*types.SearchRequest) ([]map[string]any, error) {
		return []map[string]any{wikiTestRow("管营"), wikiTestRow("施恩"), wikiTestRow("武松"), wikiTestRow("老管营")}, nil
	}}}
	for _, query := range []string{"老管营", "entity/person/老管营"} {
		pages, err := w.lookup(ctx, query)
		if err != nil || len(pages) != 1 || pages[0].title != "老管营" {
			t.Fatalf("exact query %s: %+v %v", query, pages, err)
		}
	}
	pages, err := w.lookup(ctx, "施恩、武松和老管营")
	if err != nil || len(pages) != wikiMaxPages || pages[0].title != "施恩" || pages[2].title != "老管营" {
		t.Fatalf("unexpected order: %+v %v", pages, err)
	}
	sensitive := "sk-123456789abcdef"
	p := wikiPage{title: sensitive, slug: "entity/" + sensitive, body: sensitive + "\n" + strings.Repeat("## "+sensitive+"\n", 20)}
	preview := p.preview(nil)
	encoded, _ := json.Marshal(preview)
	if strings.Contains(string(encoded), sensitive) || len(preview.Sections) != 8 {
		t.Fatalf("unbounded or unredacted preview: %s", encoded)
	}
}
