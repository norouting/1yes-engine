// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/condexpr.py, engine/viz/graph.py, engine/viz/branches.py (эталоны – conform/py/gen_viz.py)
package viz

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

func fixture(t *testing.T, name string) []any {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "viz", name))
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.ParsePy(string(b))
	if err != nil {
		t.Fatal(err)
	}
	return v.([]any)
}

func excOf(e *py.Exc) any {
	if e == nil {
		return nil
	}
	return []any{e.Type, e.Msg}
}

func jtext(v any) string { return string(canon.Append(nil, ToObj(v))) }

// check – ответ Go против эталона: out или exc.
func check(t *testing.T, bad *int, name string, c any, out any, e *py.Exc) {
	t.Helper()
	want, got := jget(c, "out"), out
	if w := jget(c, "exc"); w != nil || e != nil {
		want, got = w, excOf(e)
	}
	if jtext(got) != jtext(want) {
		*bad++
		if *bad <= 8 {
			t.Errorf("%s\n go %s\n py %s", name, jtext(got), jtext(want))
		}
	}
}

var testEnums = map[[2]string]string{{"СтатусыЗаказов", "Согласован"}: "Согласован клиентом", {"Е", "З"}: "Значение З"}

func TestCondexprAsPython(t *testing.T) {
	cases := fixture(t, "condexpr.json")
	fields := py.NewDict[string, D]()
	for _, p := range jget(cases[0], "fields").([]any) {
		kv := p.([]any)
		fields.Set(kv[0].(string), FromJSON(kv[1]).(D))
	}
	bad := 0
	for _, c := range cases {
		var et EnumTitle
		if jget(c, "enum") == true {
			et = func(e, n string) string { return testEnums[[2]string{e, n}] }
		}
		var out any
		e := py.Catch(func() {
			expr, n := CondParseN(jget(c, "src").(string), fields, et)
			var x any
			if expr != nil {
				x = expr
			}
			out = []any{x, int64(n), int64(CondSize(x))}
		})
		check(t, &bad, py.ReprStr(jget(c, "src").(string)), c, out, e)
	}
	if bad > 0 {
		t.Errorf("расхождений %d из %d", bad, len(cases))
	}
}

func TestGraphParseAsPython(t *testing.T) {
	cases := fixture(t, "graph.json")
	bad := 0
	for i, c := range cases {
		var out any
		var e *py.Exc
		if l, ok := jget(c, "line").(string); ok {
			e = py.Catch(func() {
				if r := ParseRightsLine(l); r != nil {
					out = r.Canon()
				}
			})
			check(t, &bad, py.ReprStr(l), c, out, e)
			continue
		}
		e = py.Catch(func() { out = ParseCard(jget(c, "tree")).Canon() })
		check(t, &bad, "дерево "+itoa(i), c, out, e)
	}
	if bad > 0 {
		t.Errorf("расхождений %d из %d", bad, len(cases))
	}
}

func intArg(v any) int { return int(v.(int64)) }

func rngArg(v any) *[2]int {
	if v == nil {
		return nil
	}
	x := v.([]any)
	return &[2]int{intArg(x[0]), intArg(x[1])}
}

func blockObj(b *Block) any {
	if b == nil {
		return nil
	}
	var other any
	if b.Other != nil {
		other = []any{int64(b.Other[0]), int64(b.Other[1])}
	}
	return canon.O("cond", []any{int64(b.Cond[0]), int64(b.Cond[1])}, "then", []any{int64(b.Then[0]), int64(b.Then[1])},
		"other", other, "chain", b.Chain)
}

var reTestWords = pyre.MustCompile(`(?i)^\s*(?:ИначеЕсли|Если|ElsIf|If)\s+|\s+(?:Тогда|Then)\s*$`, 0)

// testWords – подставные слова условия (words из gen_viz.py).
func testWords(src string, local *py.Dict[string, string]) *string {
	if strings.Contains(src, "Нечитаемо") {
		return nil
	}
	if strings.Contains(src, "Пусто") {
		return sp("")
	}
	t := reTestWords.Sub("", src, 0)
	var loc []string
	for k, v := range local.All() {
		if strings.Contains(src, k) {
			loc = append(loc, k+"="+v)
		}
	}
	if len(loc) > 0 {
		t += " [" + strings.Join(loc, ", ") + "]"
	}
	return &t
}

func TestBranchesAsPython(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "viz", "branches.json"))
	if err != nil {
		t.Fatal(err)
	}
	fx, err := canon.ParsePy(string(b))
	if err != nil {
		t.Fatal(err)
	}
	names := py.NewDict[string, Name]()
	for _, x := range jget(fx, "names").([]any) {
		n := x.([]any)
		id, _ := n[3].(string)
		names.Set(n[0].(string), Name{n[1].(string), n[2].(string), id})
	}
	cols := map[string][2]string{}
	for _, x := range jget(fx, "cols").([]any) {
		c := x.([]any)
		id, _ := c[2].(string)
		cols[c[0].(string)] = [2]string{c[1].(string), id}
	}
	types := map[string]string{}
	for _, x := range jget(fx, "types").([]any) {
		c := x.([]any)
		types[c[0].(string)] = c[1].(string)
	}
	var readers []*Reader
	var srcs [][]string
	bad := 0
	for i, x := range jget(fx, "readers").([]any) {
		var lines []string
		for _, l := range jget(x, "lines").([]any) {
			lines = append(lines, l.(string))
		}
		r := NewReader(lines, names, jget(x, "run").(string), testWords, jget(x, "form") == true, cols, types)
		if jget(x, "enum") == true {
			r.ET = func(e, n string) string { return testEnums[[2]string{e, n}] }
		}
		readers, srcs = append(readers, r), append(srcs, lines)
		code, text := Scan(lines)
		check(t, &bad, "scan "+itoa(i), canon.O("out", jget(x, "scan")), []any{strs(code), strs(text)}, nil)
	}
	cases := jget(fx, "cases").([]any)
	for n, c := range cases {
		call, as := jget(c, "call").(string), jget(c, "args").([]any)
		var r *Reader
		var lines []string
		if i := intArg(jget(c, "r")); i >= 0 {
			r, lines = readers[i], srcs[i]
		}
		var out any
		e := py.Catch(func() {
			switch call {
			case "procedures":
				list := []any{}
				for p, s := range Procedures(lines, nil).All() {
					list = append(list, []any{p, int64(s.a), int64(s.b)})
				}
				out = list
			case "if_block":
				out = blockObj(IfBlock(lines, intArg(as[0]), nil))
			case "condition_source":
				out = ConditionSource(lines, IfBlock(lines, intArg(as[0]), nil))
			case "branch":
				out = r.Branch(rngArg(as[0]), as[1] == true)
			case "ends":
				out = r.Ends(rngArg(as[0]))
			case "rest":
				out = dList(r.Rest(intArg(as[0]), intArg(as[1])))
			case "body":
				if a, b, ok := r.Body(as[0].(string)); ok {
					out = []any{int64(a), int64(b)}
				}
			case "proc_title":
				out = r.ProcTitle(as[0].(string))
			case "calls":
				var ks []string
				for k := range r.Calls(as[0].(string)) {
					ks = append(ks, k)
				}
				slices.Sort(ks)
				out = strs(ks)
			case "waits":
				out = dList(r.Waits(as[0].(string)))
			case "effects":
				out = r.Effects(intArg(as[0]), intArg(as[1]), 0, nil, 2)
			case "touched":
				out = strs(r.Touched(intArg(as[0]), intArg(as[1])))
			case "reach":
				if k := r.Reach(rngArg(as[0]), intArg(as[1])); k != 0 {
					out = int64(k)
				}
			case "line":
				k := intArg(as[0])
				var proc any
				if p := r.ProcAt(k); p != "" {
					proc = p
				}
				depth := int64(r.Depth(k))
				loc := canon.Obj{}
				for nm, l := range r.Locals(k).All() {
					loc = append(loc, canon.KV{K: nm, V: []any{l.title, l.expr}})
				}
				defs := canon.Obj{}
				for nm, d := range r.Defs(k).All() {
					defs = append(defs, canon.KV{K: nm, V: []any{d.title, d.ways}})
				}
				out = canon.O("proc", proc, "depth", depth, "locals", loc, "defs", defs)
			case "local_reads":
				var ns []string
				for _, x := range as[1].([]any) {
					ns = append(ns, x.(string))
				}
				out = strs(r.LocalReads(intArg(as[0]), ns))
			case "negate":
				var s *string
				if x, ok := as[0].(string); ok {
					s = &x
				}
				if v := Negate(s); v != nil {
					out = *v
				}
			default:
				t.Fatalf("неизвестный вызов %s", call)
			}
		})
		check(t, &bad, itoa(n)+" "+call+" "+jtext(as), c, out, e)
	}
	if bad > 0 {
		t.Errorf("расхождений %d из %d", bad, len(cases))
	}
}
