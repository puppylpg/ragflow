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
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"

	"ragflow/internal/agent/runtime"
	"ragflow/internal/common"
	"ragflow/internal/engine"
	"ragflow/internal/engine/types"
)

const (
	wikiQueryToolName = "wiki_query"
	wikiMaxPages      = 3
	wikiMaxSources    = 12
	wikiMaxPageRunes  = 1800
)

// WikiTracePage previews the returned page and resolved source documents.
type WikiTracePage struct {
	Title     string   `json:"title"`
	Slug      string   `json:"slug"`
	Sections  []string `json:"sections,omitempty"`
	Documents []string `json:"documents,omitempty"`
	Excerpt   string   `json:"excerpt"`
	Sources   int      `json:"sources"`
}

type wikiQueryTool struct {
	datasetIDs []string
	docEngine  engine.DocEngine
}

func newWikiQueryTool(datasetIDs []string) *wikiQueryTool {
	return &wikiQueryTool{datasetIDs: datasetIDs, docEngine: engine.Get()}
}

func (*wikiQueryTool) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name: wikiQueryToolName,
		Desc: "查知识库已发布的 Wiki 百科词条。适合了解人物生平、地点、概念和跨文档的背景。用词条名查询，返回百科正文及出处。用 list_chunks 按每份文档的 doc_id 和 chunk_id 核实原文后再引用。未找到词条时可改用原文检索。",
		ParamsOneOf: schema.NewParamsOneOfByParams(map[string]*schema.ParameterInfo{
			"query": {Type: schema.String, Required: true, Desc: "只填写要查的词条名或完整的词条 slug。"},
		}),
	}, nil
}

func (w *wikiQueryTool) InvokableRun(ctx context.Context, args string, _ ...einotool.Option) (string, error) {
	return guardedToolRun(ctx, wikiQueryToolName, w.run, args)
}

func (w *wikiQueryTool) run(ctx context.Context, args string) (string, error) {
	var input struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal([]byte(args), &input); err != nil {
		return "", fmt.Errorf("wiki_query: invalid query")
	}
	query := strings.TrimSpace(input.Query)
	if query == "" || utf8.RuneCountInString(query) > 192 {
		return "", fmt.Errorf("wiki_query: use a page title of 1 to 192 characters")
	}
	// A merged page can include source text from many documents. Filtering its
	// pointers alone cannot make the page safe for a restricted document set.
	if scope, err := resolveDocumentScope(ctx, nil); err != nil || scope != nil {
		return "<wiki><note>Wiki pages span documents. Search within the selected documents instead.</note></wiki>", nil
	}
	if w.docEngine == nil || len(w.datasetIDs) == 0 {
		return "<wiki/>", nil
	}
	pages, err := w.lookup(ctx, query)
	if err != nil {
		return "", fmt.Errorf("wiki_query: page lookup failed")
	}
	if len(pages) == 0 {
		return "<wiki><note>No matching published page. Try a different title or search the original documents.</note></wiki>", nil
	}
	var b strings.Builder
	b.WriteString("<wiki>\n")
	call := currentRetrieval(ctx)
	for _, page := range pages {
		sources, err := w.pointers(ctx, page)
		if err != nil {
			return "", fmt.Errorf("wiki_query: source lookup failed")
		}
		fmt.Fprintf(&b, `<page title="%s" slug="%s"><content>%s</content>`+"\n",
			xmlEscape(page.title), xmlEscape(page.slug), xmlEscape(page.body))
		for _, s := range sources {
			fmt.Fprintf(&b, `<source doc_id="%s" doc_name="%s" chunk_id="%s"/>`+"\n",
				xmlEscape(s.DocumentID), xmlEscape(truncateRunes(s.DocumentName, 128)), xmlEscape(s.ID))
		}
		b.WriteString("</page>\n")
		if call != nil {
			call.WikiPages = append(call.WikiPages, page.preview(sources))
		}
	}
	if call != nil {
		call.artifact("wiki")
		call.count("pages", len(pages))
	}
	b.WriteString("</wiki>")
	return b.String(), nil
}

type wikiPage struct {
	kbID, title, slug, body string
	sourceIDs               []string
}

var wikiMarkdownLink = regexp.MustCompile(`\[([^\]\n]*)\]\([^)\n]*\)`)

// Merged Wiki pages carry keyword titles and Markdown, not guaranteed text
// tokens. Match only titles (including names embedded in a question) or a full
// slug. A passing mention in an unrelated entry cannot select that entry.
func (w *wikiQueryTool) lookup(ctx context.Context, query string) ([]wikiPage, error) {
	titles := map[string]int{query: 0}
	runes := []rune(query)
	for _, span := range kgNameSpans(query) {
		titles[string(runes[span.start:span.end])] = span.start
	}
	names := slices.Sorted(maps.Keys(titles))
	var pages []wikiPage
	for _, group := range groupDatasetsByTenant(ctx, w.datasetIDs) {
		result, err := w.docEngine.Search(ctx, &types.SearchRequest{
			IndexNames: []string{corpusIndexPrefix + group.TenantID},
			KbIDs:      group.KBIDs,
			SelectFields: []string{
				"kb_id", "compile_kwd", "type_kwd", "scope_kwd", "available_int",
				"title_kwd", "slug_kwd", "content_with_weight", "source_chunk_ids",
			},
			Filter: map[string]any{
				"compile_kwd": "wiki", "type_kwd": "wiki_page", "scope_kwd": "dataset", "available_int": 1,
				"or": []map[string]any{{"title_kwd": names}, {"slug_kwd": query}},
			},
			Limit: 16,
		})
		if err != nil {
			return nil, err
		}
		if result == nil {
			continue
		}
		for _, row := range result.Chunks {
			kbID := common.FirstEngineString(row["kb_id"])
			if !slices.Contains(group.KBIDs, kbID) || kbID == "" ||
				common.FirstEngineString(row["compile_kwd"]) != "wiki" ||
				common.FirstEngineString(row["type_kwd"]) != "wiki_page" ||
				common.FirstEngineString(row["scope_kwd"]) != "dataset" ||
				runtime.IntFromMap(row, "available_int") != 1 {
				continue
			}
			title, slug := common.FirstEngineString(row["title_kwd"]), common.FirstEngineString(row["slug_kwd"])
			body := strings.TrimSpace(contentWithWeightFromRaw(row))
			if _, ok := titles[title]; (!ok && slug != query) || body == "" || title == "" || slug == "" {
				continue
			}
			body = strings.ReplaceAll(wikiMarkdownLink.ReplaceAllString(body, "$1"), "**", "")
			pages = append(pages, wikiPage{
				kbID: kbID, title: title, slug: slug, body: truncateRunes(body, wikiMaxPageRunes),
				sourceIDs: common.DeduplicateTrimmed(navStringList(row["source_chunk_ids"])),
			})
		}
	}
	exact := func(p wikiPage) bool { return p.title == query || p.slug == query }
	if slices.ContainsFunc(pages, exact) {
		pages = slices.DeleteFunc(pages, func(p wikiPage) bool { return !exact(p) })
	}
	slices.SortStableFunc(pages, func(a, b wikiPage) int {
		if pos := titles[a.title] - titles[b.title]; pos != 0 {
			return pos
		}
		return len(b.title) - len(a.title)
	})
	return pages[:min(len(pages), wikiMaxPages)], nil
}

// The merged page's doc_id is the KB ID. Resolve the real document IDs from
// visible original chunks in the same KB, without fetching or citing their text.
func (w *wikiQueryTool) pointers(ctx context.Context, page wikiPage) ([]runtime.RetrievalChunk, error) {
	ids := page.sourceIDs[:min(len(page.sourceIDs), wikiMaxSources)]
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := NewGrepAdapter(w.docEngine).fetchScoped(ctx, runtime.GrepRequest{
		DatasetIDs: []string{page.kbID}, ChunkScope: ids,
	}, []string{"id", "doc_id", "docnm_kwd", "kb_id"}, false)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(rows, func(row runtime.RetrievalChunk) bool {
		return row.DatasetID != page.kbID || row.DocumentID == "" || !slices.Contains(ids, row.ID)
	}), nil
}

func (p wikiPage) preview(sources []runtime.RetrievalChunk) WikiTracePage {
	preview := WikiTracePage{Title: traceText(p.title, 96), Slug: traceText(p.slug, 144), Sources: len(sources)}
	for _, source := range sources {
		if doc := traceText(source.DocumentName, 96); doc != "" && !slices.Contains(preview.Documents, doc) {
			preview.Documents = append(preview.Documents, doc)
		}
	}
	for line := range strings.SplitSeq(p.body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "##") {
			if h := traceText(strings.TrimLeft(line, "# "), 64); h != "" && len(preview.Sections) < 8 {
				preview.Sections = append(preview.Sections, h)
			}
		} else if line != "" && !strings.HasPrefix(line, "# ") && preview.Excerpt == "" {
			preview.Excerpt = traceText(line, 240)
		}
	}
	return preview
}
