// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package rt

import (
	"bytes"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Исполнение процедур модуля формы (statements.py, expressions.py, procs.py): эталон – conform/py/gen_rt_exec.py →
// testdata/rt/statements_exec.json. Случай, который упал на заглушке соседнего раздела, пропускается (счёт по имени
// заглушки).

// form.xml и объект – те же, что у генератора.
const (
	stmtTestForm = `<?xml version="1.0" encoding="UTF-8"?>
<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core"
      xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config">
  <ChildItems>
    <InputField name="Поле" id="1"><DataPath>Реквизит</DataPath></InputField>
  </ChildItems>
</Form>`
	stmtTestObject = `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core"
                xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <DataProcessor uuid="00000000-0000-0000-0000-000000000005">
    <Properties><Name>Тест</Name></Properties>
    <ChildObjects/>
  </DataProcessor>
</MetaDataObject>`
)

func stmtTestRows(t *testing.T, name string) []canon.Obj {
	t.Helper()
	b, err := os.ReadFile("../../../testdata/rt/" + name)
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	var rows []canon.Obj
	for _, r := range v.([]any) {
		rows = append(rows, r.(canon.Obj))
	}
	return rows
}

func stmtTestGet(o canon.Obj, k string) any { v, _ := o.Get(k); return v }

// stmtTestShared – состояние процесса, как fresh() генератора: механизмы и оптимизм.
func stmtTestShared(mech []any, optimistic bool) *Shared {
	sh := NewShared()
	for _, m := range mech {
		sh.Rt.Mech.Set(m.(string), true)
	}
	sh.Rt.Optimistic = optimistic
	return sh
}

// stmtTestEngine – engine() генератора: модуль формы, каталог и загрузчик других модулей.
func stmtTestEngine(t *testing.T, sh *Shared, module string, cat *source.Catalog, others map[string]string) *Engine {
	m, err := meta.LoadMeta(stmtTestObject)
	if err != nil {
		t.Fatal(err)
	}
	return NewEngine(Opts{Shared: sh, Modules: []base.ModuleText{{Origin: "конфигурация", Text: module}},
		Form: sh.Rt.NewFormModel(stmtTestForm, "", nil), Meta: &Meta{Meta: m}, Catalog: cat,
		Loader: func(kind, typ, name string) []base.ModuleText {
			if s, ok := others[name]; ok {
				return []base.ModuleText{{Origin: "конфигурация", Text: s}}
			}
			return []base.ModuleText{}
		}})
}

// stmtTestRoot – root() генератора: путь верхнего уровня, переменные модуля – Неопределено (по имени).
func stmtTestRoot(e *Engine) *base.State {
	rt := e.sh.Rt
	tok := rt.NextTok()
	rt.Tok = tok
	keys := append([]string(nil), e.ModVars.Keys()...)
	sort.Strings(keys)
	frame := rt.NewVars(nil)
	mod := rt.NewVars(nil)
	for _, k := range keys {
		mod.Set(k, nil)
	}
	items, obj := rt.NewVars(nil), rt.NewVars(nil)
	return rt.NewState([]*base.Vars{frame}, mod, items, obj, nil, map[int64]*base.Body{}, map[int64]*base.Body{},
		base.NewLog(nil, nil, tok), tok)
}

// stmtTestPlain – plain() генератора: словари rt и списки – по элементам, остальное – кодеком.
func stmtTestPlain(v any, x *base.Dumper) any {
	switch y := v.(type) {
	case *Dict:
		out := canon.Obj{}
		for k, e := range y.All() {
			out = append(out, canon.KV{K: k, V: stmtTestPlain(e, x)})
		}
		return out
	case []any:
		out := make([]any, len(y))
		for i, e := range y {
			out[i] = stmtTestPlain(e, x)
		}
		return out
	}
	return x.Value(v)
}

// stmtTestPending – f(); паника заглушки (Pending) – её имя.
func stmtTestPending(f func()) (what string) {
	defer func() {
		if r := recover(); r != nil {
			p, ok := r.(Pending)
			if !ok {
				panic(r)
			}
			what = p.What
		}
	}()
	f()
	return ""
}

// stmtTestCheck – сверка с эталоном (canon), расхождение – путь и обе стороны.
func stmtTestCheck(t *testing.T, name string, got, want any) bool {
	g, w := canon.Encode(got), canon.Encode(want)
	if bytes.Equal(g, w) {
		return true
	}
	gp, _ := canon.Parse(g)
	wp, _ := canon.Parse(w)
	p, a, b := canon.Diff(gp, wp)
	t.Errorf("%s\n  %s\n  go: %s\n  py: %s", name, p, a, b)
	return false
}

func stmtTestSkips(skip map[string]int) string {
	var sk []string
	for k, c := range skip {
		sk = append(sk, fmt.Sprintf("%s %d", k, c))
	}
	sort.Strings(sk)
	return strings.Join(sk, ", ")
}

func stmtTestInt(v any) int {
	switch x := v.(type) {
	case int64:
		return int(x)
	case int:
		return x
	}
	panic(fmt.Sprintf("не число: %T", v))
}

// stmtTestCatalog – каталог из JSON генератора: {"common": {...}, "global": {...}, "objects": {...}}.
func stmtTestCatalog(o canon.Obj) *source.Catalog {
	part := func(k string) *py.Dict[string, string] {
		d := py.NewDict[string, string]()
		if m, ok := stmtTestGet(o, k).(canon.Obj); ok {
			for _, kv := range m {
				d.Set(kv.K, kv.V.(string))
			}
		}
		return d
	}
	return &source.Catalog{Common: part("common"), Global: part("global"), Objects: part("objects")}
}

// stmtTestBudget – budget() генератора: учёт бюджетов прогона.
func stmtTestBudget(e *Engine) canon.Obj {
	pairs := func(d *py.Dict[string, int]) []any {
		out := []any{}
		for k, v := range d.All() {
			out = append(out, []any{k, int64(v)})
		}
		return out
	}
	skipped := []any{}
	for _, s := range e.Skipped {
		skipped = append(skipped, s)
	}
	cut := append([]string(nil), e.Cut.Items()...)
	sort.Strings(cut)
	cuts := []any{}
	for _, s := range cut {
		cuts = append(cuts, s)
	}
	return canon.O("over", pairs(e.Over), "skipped", skipped, "cut", cuts, "calls", pairs(e.Calls),
		"work", int64(e.Work()), "impure", int64(e.Impure), "eff", int64(e.Eff))
}

func stmtTestRun(t *testing.T, head canon.Obj, row canon.Obj) any {
	sh := stmtTestShared(func() []any { l, _ := stmtTestGet(row, "mech").([]any); return l }(),
		stmtTestGet(row, "optimistic") == true)
	module := stmtTestGet(head, "module").(string)
	heavy := stmtTestGet(row, "heavy") == true
	var e *Engine
	if heavy {
		e = stmtTestEngine(t, sh, module, stmtTestCatalog(stmtTestGet(head, "bcat").(canon.Obj)),
			map[string]string{"Тяжелый": stmtTestGet(head, "heavy").(string)})
	} else {
		e = stmtTestEngine(t, sh, module, nil, nil)
	}
	if o, ok := stmtTestGet(row, "over").(canon.Obj); ok {
		for _, kv := range o {
			e.Over.Set(kv.K, stmtTestInt(kv.V))
		}
	}
	if stmtTestGet(row, "nested_fork") == true {
		e.NestedFork = true
	}
	st := stmtTestRoot(e)
	var vals []base.Value
	for _, a := range stmtTestGet(row, "args").([]any) {
		vals = append(vals, sh.Rt.Undump(a))
	}
	if stmtTestGet(row, "assume") == true {
		e.Assume = true
	}
	if d, ok := row.Get("depth"); ok {
		e.Depth = stmtTestInt(d)
	}
	if k, ok := row.Get("stack"); ok {
		p, _ := e.FormCtx.Procs.Get(k.(string))
		e.Stack = append(e.Stack, Frame{Proc: p, Ctx: e.FormCtx})
	}
	if a, ok := row.Get("action0"); ok {
		e.Action0 = stmtTestInt(a)
	}
	if b, ok := row.Get("budget_hard"); ok {
		e.BudgetHard = SomeInt(stmtTestInt(b))
	}
	handler := stmtTestGet(row, "handler") == true
	var ret base.Value
	var fin *base.State
	var out []base.Value
	if err := base.CatchAny(func() {
		ret, fin, out = e.RunChain(e.FormCtx, stmtTestGet(row, "proc").(string), vals, st, handler)
	}); err != nil {
		res := canon.O("error", []any{err.PyType(), err.Error()})
		if heavy {
			res = append(res, canon.KV{K: "budget", V: stmtTestBudget(e)})
		}
		return res
	}
	x := base.NewDumper(fin)
	rv := x.Value(ret) // порядок кодека – как у генератора: результат, параметры, переменные модуля
	outs := make([]any, len(out))
	for i, v := range out {
		outs[i] = x.Value(v)
	}
	var mod any
	if fin != nil {
		keys := append([]string(nil), fin.Mod.Keys()...)
		sort.Strings(keys)
		l := []any{}
		for _, k := range keys {
			v, _ := fin.Mod.Get(k)
			l = append(l, []any{k, x.Value(v)})
		}
		mod = l
	}
	notes := make([]any, len(e.Notes))
	for i, s := range e.Notes {
		notes[i] = s
	}
	want := canon.O("ret", rv, "out", outs, "mod", mod, "notes", notes, "truncated", e.Truncated,
		"steps", int64(e.Steps), "uncertain", int64(e.Uncertain), "depth", int64(e.Depth), "same", fin == st)
	if e.Assume {
		var as []any
		if e.Assumed != nil {
			for _, d := range e.Assumed.Values() {
				as = append(as, d)
			}
		}
		if as == nil {
			as = []any{}
		}
		want = append(want, canon.KV{K: "assumed", V: stmtTestPlain(as, x)})
	}
	if handler {
		sorted := func(s *Set[string]) []any {
			l := append([]string(nil), s.Items()...)
			sort.Strings(l)
			out := make([]any, len(l))
			for i, v := range l {
				out[i] = v
			}
			return out
		}
		want = append(want, canon.KV{K: "exits", V: sorted(e.Exits)}, canon.KV{K: "exit_fo", V: sorted(e.ExitFo)})
	}
	if heavy {
		want = append(want, canon.KV{K: "budget", V: stmtTestBudget(e)})
	}
	return want
}

func TestStatementsExecAsPython(t *testing.T) {
	rows := stmtTestRows(t, "statements_exec.json")
	skip := map[string]int{}
	n, ok := 0, 0
	for _, row := range rows[1:] {
		name := stmtTestGet(row, "case").(string)
		var got any
		if p := stmtTestPending(func() { got = stmtTestRun(t, rows[0], row) }); p != "" {
			skip[p]++
			continue
		}
		n++
		if stmtTestCheck(t, "statements_exec "+name, got, stmtTestGet(row, "want")) {
			ok++
		}
	}
	t.Logf("statements_exec: сверено %d, совпало %d, ждут порта: %s", n, ok, stmtTestSkips(skip))
}

// ---------- разбор без исполнения (procs.py: may_change, effects, row_fields, kept_args) ----------

func TestProcsMayChangeAsPython(t *testing.T) {
	rows := stmtTestRows(t, "procs_maychange.json")
	// каталог и другие модули – как CATALOG и OTHERS генератора
	cat := &source.Catalog{Common: py.NewDict[string, string](), Global: py.NewDict[string, string](),
		Objects: py.NewDict[string, string]()}
	cat.Common.Set("общий", "Общий")
	cat.Common.Set("глобальный", "Глобальный")
	cat.Global.Set("глобальнаяменяет", "глобальный")
	others := map[string]string{
		"Общий": "\nПроцедура Меняет(П) Экспорт\n    П.А = 1;\nКонецПроцедуры\n\n" +
			"Процедура Читает(П) Экспорт\n    Х = П.А;\nКонецПроцедуры\n",
		"Глобальный": "\nПроцедура ГлобальнаяМеняет(П) Экспорт\n    П.Б = 2;\nКонецПроцедуры\n",
	}
	skip := map[string]int{}
	n, ok := 0, 0
	for _, row := range rows {
		name := stmtTestGet(row, "case").(string)
		mech, _ := stmtTestGet(row, "mech").([]any)
		sh := stmtTestShared(mech, false)
		e := stmtTestEngine(t, sh, "", cat, others)
		ctx := base.NewModuleCtx("common", "Модуль",
			[]base.ModuleText{{Origin: "конфигурация", Text: stmtTestGet(row, "module").(string)}}, "", sh.Rt.Mech.Exec)
		want := stmtTestGet(row, "answers").([]any)
		keys := append(append([]string(nil), ctx.Procs.Keys()...), "нетпроцедуры")
		var got []any
		ask := func(q []any, f func() any) {
			var a any
			if p := stmtTestPending(func() {
				if err := base.CatchAny(func() { a = f() }); err != nil {
					a = canon.O("error", []any{err.PyType(), err.Error()})
				}
			}); p != "" {
				skip[p]++
				a = canon.O("$pending", p)
			}
			got = append(got, []any{q, a})
		}
		bools := func(b [3]bool) any { return []any{b[0], b[1], b[2]} }
		for _, key := range keys {
			np := 1
			if proc, has := ctx.Procs.Get(key); has {
				if a, err := proc.AST(); err == nil {
					np = len(a.Params)
				}
			}
			for i := 0; i <= np; i++ {
				ask([]any{"effects", key, int64(i)}, func() any { return bools(e.procEffects(ctx, key, i, 0)) })
				ask([]any{"may", key, int64(i)}, func() any { return e.procMayChange(ctx, key, i) })
				for _, kind := range []string{"table", "row"} {
					ask([]any{"row", key, int64(i), kind}, func() any {
						r := e.RowFields(ctx, key, i, kind, 0)
						if r == nil {
							return nil
						}
						l := append([]string(nil), r.Items()...)
						sort.Strings(l)
						out := make([]any, len(l))
						for j, s := range l {
							out[j] = s
						}
						return out
					})
				}
			}
			args := make([]bsl.Expr, 0, np+1)
			for range np {
				args = append(args, &bsl.N{Key: "п", Name: "П"})
			}
			args = append(args, nil)
			ask([]any{"kept", key, int64(np + 1)}, func() any {
				k := e.KeptArgs(ctx, key, args)
				l := append([]int(nil), k.I.Items()...)
				sort.Ints(l)
				out := make([]any, len(l))
				for j, v := range l {
					out[j] = int64(v)
				}
				return out
			})
		}
		if len(got) != len(want) {
			t.Errorf("procs_maychange %s: вопросов %d, у Python %d", name, len(got), len(want))
		}
		for i := 0; i < len(got) && i < len(want); i++ {
			g := got[i].([]any)
			if a, isP := g[1].(canon.Obj); isP && len(a) == 1 && a[0].K == "$pending" {
				continue
			}
			n++
			if stmtTestCheck(t, fmt.Sprintf("procs_maychange %s %v", name, g[0]), g, want[i]) {
				ok++
			}
		}
	}
	t.Logf("procs_maychange: сверено %d, совпало %d, ждут порта: %s", n, ok, stmtTestSkips(skip))
}
