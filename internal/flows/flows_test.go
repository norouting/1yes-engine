// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package flows

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Эталоны – conform/py/gen_flows.py (поведенческие тесты Python исполняются как есть, каждая сводка записывается).

func loadFixture(t *testing.T, name string) []canon.Obj {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "flows", name))
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	var out []canon.Obj
	for _, x := range v.([]any) {
		out = append(out, x.(canon.Obj))
	}
	return out
}

// subsTree – подсистемы подставного Repo теста ({имя: {"cmd"}}) в виде кеша _subsystems.json (с "kids").
func subsTree(v any) canon.Obj {
	out := canon.Obj{}
	o, _ := v.(canon.Obj)
	for _, kv := range o {
		cmd := get(kv.V, "cmd")
		if cmd == nil {
			cmd = true
		}
		out = append(out, canon.KV{K: kv.K, V: canon.O("cmd", cmd, "kids", subsTree(get(kv.V, "kids")))})
	}
	return out
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// fixtureRepo – Repo над каталогом с тем, что сводка прочла у подставного Repo теста; поиск по коду – записанные
// ответы (query, path_glob, offset), прочие запросы – как у стенда без сети.
func fixtureRepo(t *testing.T, fx canon.Obj, search any) *source.Repo {
	t.Helper()
	dir := t.TempDir()
	rp := get(fx, "repo").(canon.Obj)
	files, _ := get(rp, "files").(canon.Obj)
	for _, kv := range files {
		if s, ok := kv.V.(string); ok {
			writeFile(t, filepath.Join(dir, "files", kv.K), []byte(s))
		}
	}
	writeFile(t, filepath.Join(dir, "_subsystems.json"), canon.PyDumps(subsTree(get(rp, "subsystems")), false))
	members, _ := get(rp, "members").(canon.Obj)
	if members == nil {
		members = canon.Obj{}
	}
	writeFile(t, filepath.Join(dir, "_subsystem_members.json"), canon.PyDumps(members, false))
	r := source.Open(gstr(get(rp, "name")), gstr(get(rp, "sha")), gstr(get(rp, "root")), dir)
	r.ExtRoot = gstr(get(rp, "ext_root"))
	r.Absent = func(string) bool { return true }
	answers := map[string]any{}
	for _, x := range list(search) {
		q := list(x)
		answers[fmt.Sprint(q[0], "\x00", q[1], "\x00", toInt(q[2]))] = q[3]
	}
	r.Call = func(method, url string, body any, _ time.Duration, _ int) (int, []byte, error) {
		if strings.HasSuffix(url, "/code-search") {
			k := fmt.Sprint(get(body, "query"), "\x00", get(body, "path_glob"), "\x00", toInt(get(body, "offset")))
			if a, ok := answers[k]; ok {
				if e := get(a, "$error"); e != nil {
					if e == "SourceError" {
						return 0, nil, &source.SourceError{Msg: gstr(get(a, "msg"))}
					}
					return 0, nil, errors.New(gstr(get(a, "msg")))
				}
				return 200, canon.PyDumps(a, false), nil
			}
		}
		return 0, nil, &source.SourceError{Msg: fmt.Sprintf("стенд без сети: %s %s %s", method, url,
			canon.PyDumps(body, false))}
	}
	return r
}

// answer – {"ok": значение} или {"error": [тип, текст]} исключения Python (panic *py.Exc).
func answer(fn func() any) (res canon.Obj) {
	defer func() {
		if p := recover(); p != nil {
			e, ok := p.(*py.Exc)
			if !ok {
				panic(p)
			}
			res = canon.O("error", []any{e.Type, e.Msg})
		}
	}()
	return canon.O("ok", fn())
}

func same(a, b any) bool { return string(canon.Encode(a)) == string(canon.Encode(b)) }

// firstDiff – первая различающаяся строка двух текстов.
func firstDiff(a, b string) string {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	for i := 0; i < max(len(x), len(y)); i++ {
		var p, q string
		if i < len(x) {
			p = x[i]
		}
		if i < len(y) {
			q = y[i]
		}
		if p != q {
			return fmt.Sprintf("строка %d:\n  go: %s\n  py: %s", i+1, p, q)
		}
	}
	return ""
}

func showDiff(got, want canon.Obj) string {
	g, _ := get(got, "ok").(string)
	w, _ := get(want, "ok").(string)
	if g != "" && w != "" {
		return firstDiff(g, w)
	}
	return fmt.Sprintf("go: %.600s\npy: %.600s", canon.PyDumps(got, false), canon.PyDumps(want, false))
}

func briefOf(t *testing.T, fx canon.Obj) *Brief {
	t.Helper()
	search := get(fx, "search")
	r := fixtureRepo(t, fx, search)
	var edited []string
	for _, x := range list(get(fx, "edited")) {
		edited = append(edited, pstr(x))
	}
	b, err := NewBrief(RunFromCanon(get(fx, "run").(canon.Obj), r), edited)
	if err != nil {
		t.Fatal(err)
	}
	b.Search = NewSearcher()
	if search != nil {
		if err := b.Cross(); err != nil {
			t.Fatal(err)
		}
	}
	return b
}

func TestBriefs(t *testing.T) {
	for i, fx := range loadFixture(t, "briefs.json") {
		t.Run(fmt.Sprintf("%d", i), func(t *testing.T) {
			b := briefOf(t, fx)
			want := get(fx, "want").(canon.Obj)
			test := get(fx, "test")
			var xr any
			if b.Xref != nil {
				xr = b.Xref.Canon()
			}
			if !same(xr, get(want, "xref")) {
				path, av, bv := canon.Diff(xr, get(want, "xref"))
				t.Errorf("%s: xref: %s: go %s, py %s", test, path, av, bv)
			}
			checks := []struct {
				k  string
				fn func() any
			}{
				{"markdown", func() any { return b.Markdown(Budget) }},
				{"markdown_small", func() any { return b.Markdown(2500) }},
				{"machine", func() any { return string(canon.PyDumps(b.Machine(), false)) }},
			}
			for _, c := range checks {
				got, w := answer(c.fn), get(want, c.k).(canon.Obj)
				if !same(got, w) {
					t.Errorf("%s: %s:\n%s", test, c.k, showDiff(got, w))
				}
			}
			// порядок фактов у Python зависит от обхода set (unknown - visible) – сверка без порядка
			got, w := answer(func() any { return FactsOf(b).Canon() }), get(want, "facts").(canon.Obj)
			if !same(unordered(got), unordered(w)) {
				t.Errorf("%s: facts:\n%s", test, showDiff(unordered(got), unordered(w)))
			}
			got, w = answer(func() any { return procsCanon(SortedProcs(Ran(b))) }), get(want, "ran").(canon.Obj)
			if !same(got, w) {
				t.Errorf("%s: ran:\n%s", test, showDiff(got, w))
			}
		})
	}
}

// unordered – ответ со списком, отсортированным по каноническому JSON элементов.
func unordered(a canon.Obj) canon.Obj {
	xs, ok := get(a, "ok").([]any)
	if !ok {
		return a
	}
	xs = slices.Clone(xs)
	slices.SortFunc(xs, func(x, y any) int { return strings.Compare(string(canon.Encode(x)), string(canon.Encode(y))) })
	return canon.O("ok", xs)
}

func procsCanon(ps []Proc) []any {
	out := []any{}
	for _, p := range ps {
		out = append(out, []any{p.Path, p.Name})
	}
	return out
}

func strDict(v any) *py.Dict[string, []string] {
	out := py.NewDict[string, []string]()
	o, _ := v.(canon.Obj)
	for _, kv := range o {
		var ns []string
		for _, x := range list(kv.V) {
			ns = append(ns, pstr(x))
		}
		out.Set(kv.K, ns)
	}
	return out
}

func dictCanon[V any](d *py.Dict[string, V]) canon.Obj {
	out := canon.Obj{}
	for k, v := range d.All() {
		var x any = v
		if ss, ok := x.([]string); ok {
			x = strs(ss)
		}
		out = append(out, canon.KV{K: k, V: x})
	}
	return out
}

func check(t *testing.T, name string, got, want canon.Obj) {
	t.Helper()
	if !same(got, want) {
		t.Errorf("%s:\n%s", name, showDiff(got, want))
	}
}

func TestDiffs(t *testing.T) {
	briefs := loadFixture(t, "briefs.json")
	for i, fx := range loadFixture(t, "diffs.json") {
		t.Run(fmt.Sprintf("%d", i), func(t *testing.T) {
			a := briefOf(t, briefs[toInt(get(fx, "a"))])
			b := briefOf(t, briefs[toInt(get(fx, "b"))])
			fa, fb := FactsOf(a), FactsOf(b)
			d := DiffFacts(fa, fb)
			test := pstr(get(fx, "test"))
			check(t, test+": diff", canon.O("ok", d), canon.O("ok", get(fx, "diff")))
			check(t, test+": unformed", canon.O("ok", Unformed(d)), canon.O("ok", get(fx, "unformed")))
			check(t, test+": posting", canon.O("ok", DiffFacts(AsPosting(fa), AsPosting(fb))),
				canon.O("ok", get(fx, "posting")))
			check(t, test+": markdown", canon.O("ok", Markdown("Сценарий", d, nil)), canon.O("ok", get(fx, "markdown")))
			touched := &Touched{Edited: strDict(get(get(fx, "touched"), "edited")), Ran: Ran(b)}
			check(t, test+": markdown_touched", canon.O("ok", Markdown("Сценарий", d, touched)),
				canon.O("ok", get(fx, "markdown_touched")))
		})
	}
}

// errAnswer – ответ функции с ошибкой: {"error": [тип, текст]} исключения Python.
func errAnswer(v any, err error) canon.Obj {
	if err != nil {
		var e *py.Exc
		if errors.As(err, &e) {
			return canon.O("error", []any{e.Type, e.Msg})
		}
		if se, ok := err.(*source.SourceError); ok {
			return canon.O("error", []any{"SourceError", se.Msg})
		}
		return canon.O("error", []any{"?", err.Error()})
	}
	return canon.O("ok", v)
}

func TestPatch(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "flows", "patch.json"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	cases := v.(canon.Obj)
	run := func(name string, fn func(c canon.Obj) canon.Obj) {
		for i, c := range list(get(cases, name)) {
			t.Run(fmt.Sprintf("%s/%d", name, i), func(t *testing.T) {
				check(t, name, fn(c.(canon.Obj)), get(c, "want").(canon.Obj))
			})
		}
	}
	arg := func(c canon.Obj, i int) any { return list(get(c, "args"))[i] }
	run("procedures", func(c canon.Obj) canon.Obj {
		return answer(func() any { return dictCanon(Procedures(pstr(arg(c, 0)))) })
	})
	run("markdown", func(c canon.Obj) canon.Obj {
		var touched *Touched
		if tc := arg(c, 2); tc != nil {
			ran := map[Proc]bool{}
			for _, x := range list(get(tc, "ran")) {
				ran[Proc{pstr(list(x)[0]), pstr(list(x)[1])}] = true
			}
			touched = &Touched{Edited: strDict(get(tc, "edited")), Ran: ran}
		}
		return answer(func() any { return Markdown(pstr(arg(c, 0)), arg(c, 1).(canon.Obj), touched) })
	})
	run("compare_maps", func(c canon.Obj) canon.Obj {
		return answer(func() any { return CompareMaps(arg(c, 0).(canon.Obj), arg(c, 1).(canon.Obj)) })
	})
	run("map_markdown", func(c canon.Obj) canon.Obj {
		return answer(func() any {
			return MapMarkdown(pstr(arg(c, 0)), arg(c, 1).(canon.Obj), pstr(arg(c, 2)), toInt(arg(c, 3)),
				toInt(arg(c, 4)), toInt(arg(c, 5)))
		})
	})
	run("first", func(c canon.Obj) canon.Obj {
		return answer(func() any { return First(arg(c, 0).(canon.Obj)) })
	})
	run("edited", func(c canon.Obj) canon.Obj {
		dir := t.TempDir()
		base := source.Open("test-repo", "abcdef1234567", pstr(get(c, "root")), dir)
		base.ExtRoot = pstr(get(c, "ext_root"))
		base.Absent = func(string) bool { return true }
		fa, fb := map[string][]byte{}, map[string][]byte{}
		side := func(m map[string][]byte, path string, x any) {
			switch y := x.(type) {
			case string:
				m[path] = []byte(y)
			case canon.Obj:
				m[path] = []byte{0xff, 0xfe} // модуль без исходного текста: UnicodeDecodeError
			default:
				m[path] = nil
			}
		}
		for _, x := range list(get(c, "texts")) {
			p := list(x)
			side(fa, pstr(p[0]), p[1])
			side(fb, pstr(p[0]), p[2])
		}
		var diffs []canon.Obj
		for _, d := range list(get(c, "diffs")) {
			diffs = append(diffs, d.(canon.Obj))
		}
		got, err := Edited(Overlay(base, fa), Overlay(base, fb), diffs)
		if err != nil {
			return errAnswer(nil, err)
		}
		return canon.O("ok", dictCanon(got))
	})
	run("read_dir", func(c canon.Obj) canon.Obj {
		dir := t.TempDir()
		for _, x := range list(get(c, "files")) {
			p := list(x)
			writeFile(t, filepath.Join(dir, filepath.FromSlash(pstr(p[0]))), []byte(pstr(p[1])))
		}
		got, err := ReadDir(dir, []string{"src/cf", "src/cfe"})
		if err != nil {
			a := errAnswer(nil, err)
			e := list(get(a, "error"))
			return canon.O("error", []any{e[0], strings.ReplaceAll(pstr(e[1]), pathStr(dir), "$DIR")})
		}
		out := canon.Obj{}
		for k, v := range got.All() {
			out = append(out, canon.KV{K: k, V: string(v)})
		}
		return canon.O("ok", out)
	})
}
