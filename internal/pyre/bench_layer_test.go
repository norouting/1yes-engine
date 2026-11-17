// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт нет: бенчмарк pyre на парах «шаблон × текст» из слоёв стенда (conform/py/gen_pyre_bench.py →
// testdata/pyre/bench.json.gz): те же вызовы, что Python делает в слоях dcs-query, bsl и base на erp26-vendor.
// Python на тех же парах – gen_pyre_bench.py time, таблица – gen_pyre_bench.py table.
package pyre

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"testing"
)

type benchDoc struct {
	Texts    []string   `json:"texts"`
	Patterns []benchPat `json:"patterns"`
}

type benchPat struct {
	Layer  string            `json:"layer"`
	P      string            `json:"p"`
	F      string            `json:"f"`
	Calls  int               `json:"calls"`
	Sample []json.RawMessage `json:"sample"`
}

// benchCall – [вид, текст, pos, endpos, доп.]: доп. у sub – [repl или null (функция), count], у split – [maxsplit].
type benchCall struct {
	kind     string
	s        string
	pos, end int
	repl     *string
	n        int
}

var benchLayer = sync.OnceValues(func() (*benchDoc, error) {
	f, err := os.Open("../../testdata/pyre/bench.json.gz")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	var d benchDoc
	if err := json.NewDecoder(z).Decode(&d); err != nil {
		return nil, err
	}
	return &d, nil
})

func benchCalls(d *benchDoc, p *benchPat) []benchCall {
	out := make([]benchCall, len(p.Sample))
	for i, raw := range p.Sample {
		var x [5]json.RawMessage
		if err := json.Unmarshal(raw, &x); err != nil {
			panic(err)
		}
		c := &out[i]
		var ti int
		_ = json.Unmarshal(x[0], &c.kind)
		_ = json.Unmarshal(x[1], &ti)
		_ = json.Unmarshal(x[2], &c.pos)
		_ = json.Unmarshal(x[3], &c.end)
		c.s = d.Texts[ti]
		var extra []json.RawMessage
		_ = json.Unmarshal(x[4], &extra)
		switch c.kind {
		case "sub":
			_ = json.Unmarshal(extra[0], &c.repl)
			_ = json.Unmarshal(extra[1], &c.n)
		case "split":
			_ = json.Unmarshal(extra[0], &c.n)
		}
	}
	return out
}

func noRepl(*Match) string { return "" }

// replay – вызов как в Python: search/match/fullmatch с pos и endpos, finditer, findall, sub, split.
func (c *benchCall) replay(r *Regexp) int {
	switch c.kind {
	case "search":
		if r.SearchRange(c.s, c.pos, c.end) != nil {
			return 1
		}
	case "match":
		if r.MatchRange(c.s, c.pos, c.end) != nil {
			return 1
		}
	case "fullmatch":
		if r.FullMatchRange(c.s, c.pos, c.end) != nil {
			return 1
		}
	case "finditer":
		return len(r.FindIterRange(c.s, c.pos, c.end))
	case "findall":
		if r.groups > 1 {
			return len(r.FindAllGroupsRange(c.s, c.pos, c.end))
		}
		return len(r.FindAllRange(c.s, c.pos, c.end))
	case "sub":
		if c.repl == nil {
			_, n := r.SubFunc(c.s, noRepl, c.n)
			return n
		}
		_, n := r.SubN(*c.repl, c.s, c.n)
		return n
	case "split":
		return len(r.Split(c.s, c.n))
	default:
		panic("pyre: вид вызова " + c.kind)
	}
	return 0
}

// BenchmarkLayer – по шаблону набора: все вызовы выборки за итерацию; ns/call – на один вызов (как у
// gen_pyre_bench.py time), имя – <слой>/<номер шаблона в наборе>.
func BenchmarkLayer(b *testing.B) {
	d, err := benchLayer()
	if err != nil {
		b.Skip(err)
	}
	for i := range d.Patterns {
		p := &d.Patterns[i]
		r, err := Compile(p.P, flagsOfPy(p.F))
		if err != nil {
			b.Fatal(err)
		}
		calls := benchCalls(d, p)
		b.Run(fmt.Sprintf("%s/%02d", p.Layer, i), func(b *testing.B) {
			for b.Loop() {
				for j := range calls {
					calls[j].replay(r)
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*len(calls)), "ns/call")
		})
	}
}

// BenchmarkLayerSRE – то же только движком sre (без RE2).
func BenchmarkLayerSRE(b *testing.B) {
	noFast = true
	defer func() { noFast = false }()
	BenchmarkLayer(b)
}
