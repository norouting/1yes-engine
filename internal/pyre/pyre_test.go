// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package pyre

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// Эталоны – от re Python: conform/py/gen_pyre_cases.py → testdata/pyre/cases.json.

type pyCase struct {
	P     string          `json:"p"`
	F     string          `json:"f"`
	Op    string          `json:"op"`
	S     string          `json:"s"`
	Repl  string          `json:"repl"`
	Count int             `json:"count"`
	Want  json.RawMessage `json:"want"`
}

type matchWant struct {
	Spans     [][2]int `json:"spans"`
	LastIndex int      `json:"lastindex"`
	LastGroup string   `json:"lastgroup"`
}

func flagsOf(s string) Flag {
	var f Flag
	for _, c := range s {
		f |= map[rune]Flag{'I': I, 'M': M, 'S': S, 'X': X, 'A': A}[c]
	}
	return f
}

func TestAsPython(t *testing.T) {
	b, err := os.ReadFile("../../testdata/pyre/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []pyCase
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		r, err := Compile(c.P, flagsOf(c.F))
		if err != nil {
			t.Errorf("%q: %v", c.P, err)
			continue
		}
		var got any
		switch c.Op {
		case "match", "search", "fullmatch":
			m := map[string]func(string) *Match{"match": r.Match, "search": r.Search, "fullmatch": r.FullMatch}[c.Op](c.S)
			if m == nil {
				got = nil
				break
			}
			w := &matchWant{LastIndex: m.LastIndex(), LastGroup: m.LastGroup()}
			for g := 0; g <= r.Groups(); g++ {
				w.Spans = append(w.Spans, [2]int{m.Start(g), m.End(g)})
			}
			got = w
		case "findall":
			if r.Groups() > 1 {
				got = r.FindAllGroups(c.S)
			} else {
				got = r.FindAll(c.S)
			}
		case "sub":
			got = r.Sub(c.Repl, c.S, c.Count)
		case "split":
			got = r.Split(c.S, c.Count)
		}
		gotJSON, _ := json.Marshal(got)
		var a, w any
		_ = json.Unmarshal(gotJSON, &a)
		_ = json.Unmarshal(c.Want, &w)
		if !reflect.DeepEqual(a, w) {
			t.Errorf("%s %q на %q:\n  go     %s\n  python %s", c.Op, c.P, c.S, gotJSON, c.Want)
		}
	}
}
