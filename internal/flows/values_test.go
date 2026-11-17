// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package flows

import (
	"bytes"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Эталоны – conform/py/gen_flows_values.py → testdata/flows/values.json: Flow тестов Python (исходники, XML объектов,
// affected) и запросы к нему по порядку с FUEL и ответом Python; плюс обход – reaching и members каждой переменной на
// входе в каждый оператор.

// vtIndex – impact.Index(_Repo(), _Repo(), {}) теста Python: обе стороны – одни исходники, правки нет.
type vtIndex struct {
	files   map[string]string
	xml     *py.Dict[string, string]
	commons ValCommons
}

func (ix *vtIndex) Text(path, side string) string {
	if !strings.HasPrefix(path, "src/cf/") && !strings.HasPrefix(path, "src/cfe/") {
		path = "src/cf/" + path
	}
	return ix.files[path]
}

func (ix *vtIndex) Edited(path string) bool { return false }

func (ix *vtIndex) Meta(kind, name string) (*meta.Meta, error) {
	if kind != "Document" && kind != "DataProcessor" {
		return nil, nil
	}
	x, _ := ix.xml.Get(name)
	if x == "" {
		return nil, nil
	}
	m, err := meta.LoadMeta(x)
	if err != nil {
		return nil, err
	}
	return meta.MergeMeta(m, nil)
}

func (ix *vtIndex) Root() string { return "src/cf" }

func (ix *vtIndex) ProperName(kind, name string) (string, error) {
	for n := range ix.xml.All() {
		if py.Lower(n) == py.Lower(name) {
			return n, nil
		}
	}
	return name, nil
}

func (ix *vtIndex) DefinedType(name string) (string, bool, error) { return "", false, nil }
func (ix *vtIndex) Catalog() (*source.Catalog, error)             { return nil, nil }
func (ix *vtIndex) Commons() *ValCommons                          { return &ix.commons }

// vtExpr – выражение из дерева эталона (norm узла Python): имя, свойство, индекс, литерал.
func vtExpr(t *testing.T, v any) bsl.Expr {
	x := v.([]any)
	switch x[0] {
	case "n":
		return &bsl.N{Key: x[1].(string), Name: x[2].(string)}
	case "m":
		return &bsl.M{X: vtExpr(t, x[1]), Key: x[2].(string), Name: x[3].(string)}
	case "i":
		return &bsl.I{X: vtExpr(t, x[1]), Index: vtExpr(t, x[2])}
	case "c":
		return &bsl.C{V: x[1]}
	}
	t.Fatalf("узел %v эталона не поддержан", x[0])
	return nil
}

// vtVals – набор значений из дерева эталона (как Val.Canon): неизвестно, из параметров, объект, ссылка.
func vtVals(t *testing.T, v any) *VSet {
	var out []*Val
	for _, raw := range v.([]any) {
		x := raw.([]any)
		typ := func() Typ {
			p := x[1].([]any)
			return Typ{p[0].(string), p[1].(string)}
		}
		switch x[0] {
		case "?":
			out = append(out, ValUnknown)
		case "pv":
			out = append(out, ValPV)
		case "obj":
			nw := int8(-1)
			if b, ok := x[2].(bool); ok {
				nw = 0
				if b {
					nw = 1
				}
			}
			out = append(out, valObj(typ(), nw, x[3].(string)))
		case "ref":
			out = append(out, valRef(typ(), x[2].(string)))
		default:
			t.Fatalf("значение %v эталона не поддержано", x[0])
		}
	}
	return vsetOf(out...)
}

func vtChecks(v any) []ValChk {
	var out []ValChk
	for _, raw := range v.([]any) {
		x := raw.([]any)
		out = append(out, ValChk{Typs: wtStrs(x[0]), Sense: x[1].(bool)})
	}
	return out
}

func vtSet(s *VSet) any {
	if s == nil {
		return nil
	}
	return s.Canon()
}

func vtErr(err error) canon.Obj { return canon.O("$err", err.Error()) }

func TestValuesAsPython(t *testing.T) {
	b, err := os.ReadFile("../../testdata/flows/values.json")
	if err != nil {
		t.Fatal(err)
	}
	all, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for fi, raw := range all.([]any) {
		rec := raw.(canon.Obj)
		qs, _ := rec.Get("queries")
		n += len(qs.([]any))
		// Flow – параллельно: у values нет общего изменяемого состояния (impact зовёт его из горутин; go test -race)
		t.Run(strconv.Itoa(fi), func(t *testing.T) {
			t.Parallel()
			vtFlow(t, fi, rec)
		})
	}
	if n == 0 {
		t.Fatal("нет запросов")
	}
}

func vtFlow(t *testing.T, fi int, rec canon.Obj) {
	ix := &vtIndex{files: map[string]string{}, xml: py.NewDict[string, string]()}
	files, _ := rec.Get("files")
	for _, x := range files.([]any) {
		p := wtStrs(x)
		ix.files[p[0]] = p[1]
	}
	xml, _ := rec.Get("xml")
	for _, x := range xml.([]any) {
		p := wtStrs(x)
		ix.xml.Set(p[0], p[1])
	}
	var affected [][2]string
	aff, _ := rec.Get("affected")
	for _, x := range aff.([]any) {
		p := wtStrs(x)
		affected = append(affected, [2]string{p[0], p[1]})
	}
	f := NewValFlow(ix, affected)
	proc := func(q canon.Obj) *ValProc {
		v, _ := q.Get("fp")
		p := wtStrs(v)
		fp, err := f.Proc(p[0], p[1], p[2])
		if err != nil || fp == nil {
			t.Fatalf("Flow %d: процедура %v: %v", fi, p, err)
		}
		return fp
	}
	qs, _ := rec.Get("queries")
	args := map[int][]*VSet{}
	for qi, raw := range qs.([]any) {
		q := raw.(canon.Obj)
		op, _ := q.Get("op")
		fuel, _ := q.Get("fuel")
		f.fuelMax = int(fuel.(int64))
		num := func(k string) int {
			v, _ := q.Get(k)
			return int(v.(int64))
		}
		var got any
		switch op {
		case "reaching":
			name, _ := q.Get("name")
			parts, err := f.Reaching(proc(q), num("i"), name.(string))
			if err != nil {
				got = vtErr(err)
				break
			}
			out := []any{}
			for _, p := range parts {
				var e, ln any
				if p.Expr != nil {
					e = p.Expr.Canon()
				}
				if p.HasLine {
					ln = p.Line
				}
				out = append(out, []any{p.Kind, e, vtSet(p.Vals), ln})
			}
			got = out
		case "members":
			name, _ := q.Get("name")
			out := []any{}
			for _, m := range f.Members(proc(q), num("i"), name.(string)) {
				out = append(out, []any{m.Key, m.Name})
			}
			got = out
		case "value":
			e, _ := q.Get("expr")
			var binds []*VSet
			bi, _ := q.Get("binds")
			if bi != nil {
				binds = args[int(bi.(int64))]
			}
			v, err := f.Value(proc(q), num("i"), vtExpr(t, e), binds, bi != nil)
			if err != nil {
				got = vtErr(err)
			} else {
				got = vtSet(v)
			}
		case "args":
			fp := proc(q)
			vs, err := f.Args(fp, num("i"), f.Calls(fp)[num("call")].Call)
			if err != nil {
				got = vtErr(err)
				break
			}
			args[qi] = vs
			out := []any{}
			for _, a := range vs {
				out = append(out, vtSet(a))
			}
			got = out
		case "call_at":
			fp := proc(q)
			name, _ := q.Get("name")
			ci, call, ok := f.CallAt(fp, num("line"), name.(string))
			if ok {
				k := -1
				for j, c := range f.Calls(fp) {
					if c.Call == call {
						k = j
						break
					}
				}
				got = []any{ci, k}
			}
		case "checked":
			vals, _ := q.Get("vals")
			checks, _ := q.Get("checks")
			got = vtSet(f.Checked(vtVals(t, vals), vtChecks(checks)))
		default:
			t.Fatalf("неизвестный запрос %v", op)
		}
		want, _ := q.Get("want")
		if g, w := canon.Encode(got), canon.Encode(want); !bytes.Equal(g, w) {
			gv, _ := canon.Parse(g)
			path, ga, wa := canon.Diff(gv, want)
			t.Errorf("Flow %d, запрос %d (%s %v): %s\n  go     %s\n  python %s", fi, qi, op, q, path, ga, wa)
		}
	}
}
