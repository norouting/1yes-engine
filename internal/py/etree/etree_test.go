// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package etree

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// Эталоны – от ElementTree Python: conform/py/gen_etree.py → testdata/etree/cases.json.

type fixture struct {
	Parse []struct {
		Name string `json:"name"`
		Hex  string `json:"hex"`
		Tree any    `json:"tree"`
		Err  any    `json:"err"`
	} `json:"parse"`
	XMLs []string `json:"xmls"`
	Find []struct {
		XML      int     `json:"xml"`
		At       int     `json:"at"`
		Path     string  `json:"path"`
		Find     *int    `json:"find"`
		FindAll  []int   `json:"findall"`
		FindText *string `json:"findtext"`
	} `json:"find"`
}

func load(t *testing.T) fixture {
	t.Helper()
	b, err := os.ReadFile("../../../testdata/etree/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func opt(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// tree – [тег, [[атрибут, значение]], text, tail, [дети]] – как в генераторе.
func tree(e *Element) any {
	attrs := []any{}
	for _, a := range e.Attrib {
		attrs = append(attrs, []any{a.Name, a.Value})
	}
	kids := []any{}
	for _, c := range e.Children {
		kids = append(kids, tree(c))
	}
	return []any{e.Tag, attrs, opt(e.Text), opt(e.Tail), kids}
}

func TestParseAsPython(t *testing.T) {
	for _, c := range load(t).Parse {
		data, _ := hex.DecodeString(c.Hex)
		root, err := FromString(data)
		if c.Err != nil {
			if err == nil {
				t.Errorf("%s: Python – ошибка %q, Go – разобрал", c.Name, c.Err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: Go – ошибка %v, Python – разобрал", c.Name, err)
			continue
		}
		if got := tree(root); !reflect.DeepEqual(got, c.Tree) {
			gb, _ := json.Marshal(got)
			wb, _ := json.Marshal(c.Tree)
			t.Errorf("%s:\n go %s\n py %s", c.Name, gb, wb)
		}
	}
}

func TestFindAsPython(t *testing.T) {
	f := load(t)
	roots := make([]*Element, len(f.XMLs))
	all := make([][]*Element, len(f.XMLs))
	for i, h := range f.XMLs {
		data, _ := hex.DecodeString(h)
		r, err := FromString(data)
		if err != nil {
			t.Fatal(err)
		}
		roots[i] = r
		for e := range r.Iter("") {
			all[i] = append(all[i], e)
		}
	}
	for _, c := range f.Find {
		idx := map[*Element]int{}
		for i, e := range all[c.XML] {
			idx[e] = i
		}
		el := all[c.XML][c.At]
		var got *int
		if x := el.Find(c.Path); x != nil {
			n := idx[x]
			got = &n
		}
		if !reflect.DeepEqual(got, c.Find) {
			t.Errorf("find %q от %d: go %v, py %v", c.Path, c.At, got, c.Find)
		}
		gotAll := []int{}
		for _, x := range el.FindAll(c.Path) {
			gotAll = append(gotAll, idx[x])
		}
		if !reflect.DeepEqual(gotAll, c.FindAll) {
			t.Errorf("findall %q от %d: go %v, py %v", c.Path, c.At, gotAll, c.FindAll)
		}
		var text *string
		if s, ok := el.FindText(c.Path); ok {
			text = &s
		}
		if !reflect.DeepEqual(text, c.FindText) {
			t.Errorf("findtext %q от %d: go %v, py %v", c.Path, c.At, text, c.FindText)
		}
	}
}
