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
	"sort"
	"strings"
	"unicode"
)

const (
	kgNamedSeeds   = 6
	kgMaxNameTerms = 512
)

type kgNameSpan struct{ start, end int }

// kgNameSpans builds a bounded terms lookup for the lowercased name_kwd
// index. Han names need no spaces; in a language with word boundaries,
// "Ann" must not match "Joanne". No entity dictionary is loaded.
func kgNameSpans(text string) map[string]kgNameSpan {
	rs := []rune(strings.ToLower(text))
	isWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	cjk := func(r rune) bool {
		return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
	}
	var words []kgNameSpan
	for i := 0; i < len(rs); {
		if !isWord(rs[i]) {
			i++
			continue
		}
		start := i
		i++
		if !cjk(rs[start]) {
			for i < len(rs) && isWord(rs[i]) && !cjk(rs[i]) {
				i++
			}
		}
		words = append(words, kgNameSpan{start, i})
	}
	terms := make(map[string]kgNameSpan)
	// Generate short spans across the whole question first so an early
	// long phrase does not crowd out a later, separately named endpoint.
	for n := 1; n <= 8 && n <= len(words); n++ {
		for i := 0; i+n <= len(words); i++ {
			start, end := words[i].start, words[i+n-1].end
			if end-start == 1 && cjk(rs[start]) && len(words) > 1 {
				continue
			}
			name := string(rs[start:end])
			if _, exists := terms[name]; !exists {
				terms[name] = kgNameSpan{start, end}
				if len(terms) == kgMaxNameTerms {
					return terms
				}
			}
		}
	}
	return terms
}

// Prefer names to aliases, and longer names to contained abbreviations.
// Keep one record per endpoint even when several documents mention it.
func kgNamedMatches(terms map[string]kgNameSpan, rows []map[string]interface{}) []KgEntity {
	type hit struct {
		kgNameSpan
		entity KgEntity
	}
	var hits []hit
	for _, row := range rows {
		e, ok := kgParseEntity(row)
		if !ok || e.compileKind != "graph" {
			continue
		}
		if pos, ok := terms[strings.ToLower(e.Name)]; ok {
			e.match = "name"
			hits = append(hits, hit{pos, e})
			continue
		}
		for _, alias := range e.Aliases {
			if pos, ok := terms[strings.ToLower(alias)]; ok {
				e.match = "alias"
				hits = append(hits, hit{pos, e})
			}
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := hits[i], hits[j]
		if a.entity.match != b.entity.match {
			return a.entity.match == "name"
		}
		// An event label can contain both endpoints, e.g. "A met B".
		// Let the walk discover that event from the named participants.
		aEvent, bEvent := strings.EqualFold(a.entity.Type, "event"), strings.EqualFold(b.entity.Type, "event")
		if aEvent != bEvent {
			return !aEvent
		}
		if a.start != b.start {
			return a.start < b.start
		}
		if a.end != b.end {
			return a.end > b.end
		}
		return a.entity.Name < b.entity.Name
	})
	var selected []hit
next:
	for _, h := range hits {
		for _, s := range selected {
			if strings.EqualFold(h.entity.Name, s.entity.Name) || (h.start < s.end && s.start < h.end) {
				continue next
			}
		}
		selected = append(selected, h)
		if len(selected) == kgNamedSeeds {
			break
		}
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].start < selected[j].start })
	out := make([]KgEntity, 0, len(selected))
	for _, h := range selected {
		out = append(out, h.entity)
	}
	return out
}

// selectSeeds looks for merged entities first. Document payloads can also
// carry aliases, indexed as text rather than as name_kwd. A description
// match alone must never displace a named endpoint.
func (a *KgAdapter) selectSeeds(ctx context.Context, kbID string, docs []string, text, scopeKwd string, seedVec []float64) ([]KgEntity, error) {
	text = strings.TrimSpace(truncateRunes(text, 192))
	terms := kgNameSpans(text)
	names := make([]string, 0, len(terms))
	for name := range terms {
		names = append(names, name)
	}
	sort.Strings(names)
	var rows []map[string]interface{}
	if len(names) > 0 {
		scopes := []string{scopeKwd}
		if len(docs) == 0 && scopeKwd == "" {
			scopes = []string{kgScopeDataset, kgScopeDoc}
		}
		for _, scope := range scopes {
			group, err := a.kgSearchRaw(ctx, kbID, docs, "entity", scope, map[string]interface{}{"name_kwd": names}, nil, "", kgSeedPool)
			if err != nil {
				return nil, err
			}
			rows = append(rows, group...)
			if len(group) > 0 {
				matches := kgNamedMatches(terms, rows)
				var matched []string
				for _, e := range matches {
					matched = append(matched, e.Name)
				}
				if len(matches) == kgNamedSeeds || strings.EqualFold(text, strings.Join(matched, " ")) {
					return matches, nil
				}
			}
		}
	}
	// Plain words only: the lexical fallback receives natural language,
	// not a backend query expression.
	var tokens []string
	for term := range claimTokens(text) {
		tokens = append(tokens, strings.FieldsFunc(term, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })...)
	}
	sort.Strings(tokens)
	lexical := strings.Join(tokens, " ")
	var fallback []map[string]interface{}
	if lexical != "" {
		var err error
		fallback, err = a.kgSearch(ctx, kbID, docs, "entity", lexical, kgSeedPool, scopeKwd, nil, "", kgSeedPool)
		if err != nil {
			return nil, err
		}
		rows = append(rows, fallback...)
	}
	if named := kgNamedMatches(terms, rows); len(named) > 0 {
		return named, nil
	}
	method := "keyword"
	if len(seedVec) > 0 {
		dense, err := a.seedSearch(ctx, kbID, docs, text, scopeKwd, seedVec)
		if err != nil {
			return nil, err
		}
		if len(dense) > 0 {
			if named := kgNamedMatches(terms, dense); len(named) > 0 {
				return named, nil
			}
			fallback = dense
			method = "vector"
		}
	}
	var out []KgEntity
	seen := map[string]bool{}
	for _, row := range fallback {
		e, ok := kgParseEntity(row)
		key := strings.ToLower(e.Name)
		if !ok || e.compileKind != "graph" || seen[key] {
			continue
		}
		seen[key] = true
		e.match = method
		out = append(out, e)
		if len(out) >= kgSeeds {
			break
		}
	}
	return out, nil
}
