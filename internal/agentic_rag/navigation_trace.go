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

import "slices"

// NavigationTrace summarizes one document read by navigate_structure. Counts
// cover its full structure. Items follow the outline returned to the model.
type NavigationTrace struct {
	Document  string           `json:"document"`
	Mode      string           `json:"mode"`
	Nodes     int              `json:"nodes"`
	Relations int              `json:"relations"`
	Items     []NavigationItem `json:"items"`
	Excerpts  []string         `json:"excerpts,omitempty"`
}

// NavigationItem records direct matches only. An ancestor can appear in a
// focused outline because its descendant matched, even with no match of its own.
type NavigationItem struct {
	Name        string   `json:"name"`
	Parent      string   `json:"parent,omitempty"`
	Depth       int      `json:"depth"`
	Description string   `json:"description,omitempty"`
	Sources     int      `json:"sources"`
	Matched     []string `json:"matched,omitempty"`
}

func (c *retrievalCall) beginNavigation(title string, nodes, relations int) *NavigationTrace {
	if c == nil {
		return nil
	}
	c.Navigation = append(c.Navigation, NavigationTrace{
		Document: traceText(title, 96), Mode: "overview", Nodes: nodes, Relations: relations,
		Items: []NavigationItem{},
	})
	return &c.Navigation[len(c.Navigation)-1]
}

func (t *NavigationTrace) addItem(node structureNode, depth int, terms []string, sources int) {
	if t == nil || len(t.Items) >= structMaxNodes || (t.Mode == "overview" && len(t.Items) >= traceMaxResults) {
		return
	}
	item := NavigationItem{
		Name:        traceText(node.name, 96),
		Description: traceText(snippetRunes(node.desc, structDescSnippet), 160),
		Depth:       depth,
		Sources:     sources,
	}
	// Focused outlines are emitted depth-first. The last item one level up
	// is the actual parent used when shared children have several incoming edges.
	for i := len(t.Items) - 1; depth > 0 && i >= 0; i-- {
		if t.Items[i].Depth == depth-1 {
			item.Parent = t.Items[i].Name
			break
		}
	}
	for term := range node.matchingTerms(terms) {
		if word := traceText(term, 32); word != "" && !slices.Contains(item.Matched, word) {
			item.Matched = append(item.Matched, word)
			if len(item.Matched) == 6 {
				break
			}
		}
	}
	t.Items = append(t.Items, item)
}

func cloneNavigation(docs []NavigationTrace) []NavigationTrace {
	out := slices.Clone(docs)
	for i := range out {
		doc := &out[i]
		doc.Excerpts = slices.Clone(doc.Excerpts)
		doc.Items = slices.Clone(doc.Items)
		for j := range doc.Items {
			doc.Items[j].Matched = slices.Clone(doc.Items[j].Matched)
		}
	}
	return out
}
