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
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Эталоны журнала этапов и потока данных – от самого Python: conform/py/gen_rt_trace.py → testdata/rt/trace_*.json.
// Сценарий – прямые вызовы Trace, Cells и Flow на исполнителе без исполнения кода (поля, которые журнал читает);
// значение – кодек enc/dec генератора (base.Undump, base.Dump).

func traceRows(t *testing.T, name string) []canon.Obj {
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

func traceGet(o canon.Obj, k string) any { v, _ := o.Get(k); return v }

func traceI(x any) int {
	switch v := x.(type) {
	case int64:
		return int(v)
	case int:
		return v
	}
	panic(fmt.Sprintf("не число: %#v", x))
}

func traceS(x any) string { s, _ := x.(string); return s }

func traceL(x any) []any { l, _ := x.([]any); return l }

func traceOptS(x any) OptStr {
	if s, ok := x.(string); ok {
		return SomeStr(s)
	}
	return OptStr{}
}

// tracePlain – _plain адаптера formcode: словари и списки – как есть, значения base – кодеком.
func tracePlain(v any) any {
	x := base.NewDumper(nil)
	var walk func(v any) any
	walk = func(v any) any {
		switch y := v.(type) {
		case *Dict:
			out := canon.Obj{}
			for k, e := range y.All() {
				out = append(out, canon.KV{K: k, V: walk(e)})
			}
			return out
		case canon.Obj:
			out := canon.Obj{}
			for _, kv := range y {
				out = append(out, canon.KV{K: kv.K, V: walk(kv.V)})
			}
			return out
		case []any:
			out := make([]any, len(y))
			for i, e := range y {
				out[i] = walk(e)
			}
			return out
		case []string:
			out := make([]any, len(y))
			for i, e := range y {
				out[i] = e
			}
			return out
		}
		return x.Value(v)
	}
	return walk(v)
}

// traceDict – словарь Python из JSON сценария (исход этапа).
func traceDict(v any) any {
	o, ok := v.(canon.Obj)
	if !ok {
		return v
	}
	d := NewDict()
	for _, kv := range o {
		d.Set(kv.K, traceDict(kv.V))
	}
	return d
}

// traceCatch – f() или {"$error": [тип, текст]}; заглушка rt (Pending) – дальше: случай пропускается.
func traceCatch(f func() any) (out any) {
	var r any
	if err := base.CatchAny(func() { r = f() }); err != nil {
		return canon.O("$error", []any{err.PyType(), err.Error()})
	}
	return r
}

type traceChecker struct {
	t     *testing.T
	name  string
	n, ok int
	skip  map[string]int
}

func (c *traceChecker) check(label string, got, want any) {
	c.n++
	g, w := canon.Encode(got), canon.Encode(want)
	if bytes.Equal(g, w) {
		c.ok++
		return
	}
	if c.n-c.ok <= 15 {
		gp, _ := canon.Parse(g)
		wp, _ := canon.Parse(w)
		p, a, b := canon.Diff(gp, wp)
		c.t.Errorf("%s %s\n  %s\n  go: %s\n  py: %s", c.name, label, p, a, b)
	}
}

// traceStub – исполнитель случаев – Stub генератора (conform/py/gen_rt_trace.py): у него нет predef_name; → вернуть
// как было.
func traceStub() func() {
	saved := tracePredefName
	tracePredefName = func(*Engine, *base.Ref) string {
		py.Throw("AttributeError", "'Stub' object has no attribute 'predef_name'")
		return ""
	}
	return func() { tracePredefName = saved }
}

// pending – случай упал на заглушке rt: пропуск со счётом по имени.
func (c *traceChecker) pending(f func()) (skipped bool) {
	defer func() {
		if r := recover(); r != nil {
			p, ok := r.(Pending)
			if !ok {
				panic(r)
			}
			if c.skip == nil {
				c.skip = map[string]int{}
			}
			c.skip[p.What]++
			skipped = true
		}
	}()
	f()
	return false
}

func (c *traceChecker) done() {
	var sk []string
	for k, n := range c.skip {
		sk = append(sk, fmt.Sprintf("%s %d", k, n))
	}
	sort.Strings(sk)
	c.t.Logf("%s: %d случаев, расхождений %d, ждут порта: %s", c.name, c.n, c.n-c.ok, strings.Join(sk, ", "))
}

// ---------- тексты ----------

func TestTraceTextAsPython(t *testing.T) {
	c := &traceChecker{t: t, name: "trace_text"}
	defer traceStub()()
	for i, row := range traceRows(t, "trace_text.json") {
		kind, x := traceS(traceGet(row, "kind")), traceGet(row, "x")
		var names map[string]string
		if o, ok := traceGet(row, "names").(canon.Obj); ok {
			names = map[string]string{}
			for _, kv := range o {
				names[kv.K] = kv.V.(string)
			}
		}
		var got any
		if c.pending(func() {
			got = traceCatch(func() any {
				if kind == "value" {
					rt := base.NewRt()
					e := &Engine{Pretty: map[Key2]string{{"справочникссылка.т", "основной"}: "Основной",
						{"перечислениессылка.виды", "а"}: "А"}}
					return canon.O("ok", ValueText(e, rt.Undump(x)))
				}
				ex, err := bsl.Expression(x.(string))
				if err != nil {
					panic(err)
				}
				if kind == "static" {
					s, ok := StaticText(ex)
					if !ok {
						return canon.O("ok", nil)
					}
					return canon.O("ok", s)
				}
				return canon.O("ok", ExprText(ex, names))
			})
			if o, ok := got.(canon.Obj); ok {
				if e, ok := o.Get("$error"); ok {
					got = canon.O("error", e)
				}
			}
		}) {
			continue
		}
		c.check(fmt.Sprintf("#%d %s %v", i, kind, x), got, traceGet(row, "want"))
	}
	c.done()
}

// ---------- сценарии ----------

func traceTok(j any) Tok {
	a := j.([]any)
	switch a[0] {
	case "d":
		return Tok{Kind: a[1].(string), Key: a[2].(string)}
	case "call":
		return Tok{Kind: Call, N: int64(traceI(a[1]))}
	case "row":
		return Tok{Kind: Row, Key: a[1].(string)}
	}
	return Tok{Kind: a[1].(string), Key: a[2].(string), In: true}
}

func traceTokOut(t Tok) any {
	switch {
	case t.In:
		return []any{"in", t.Kind, t.Key}
	case t.Kind == Call:
		return []any{"call", t.N}
	case t.Kind == Row:
		return []any{"row", t.Key}
	}
	return []any{"d", t.Kind, t.Key}
}

func traceToks(j any) []Tok {
	var out []Tok
	for _, x := range traceL(j) {
		out = append(out, traceTok(x))
	}
	return out
}

func traceInts64(j any) []int64 {
	var out []int64
	for _, x := range traceL(j) {
		out = append(out, int64(traceI(x)))
	}
	return flowSetInts(out)
}

func traceKeys(j any) []Key2 {
	var out []Key2
	for _, x := range traceL(j) {
		a := x.([]any)
		out = append(out, Key2{a[0].(string), a[1].(string)})
	}
	return flowSetKeys(out)
}

func traceKeysOut(ks []Key2) []any {
	out := []any{}
	for _, k := range flowSetKeys(ks) {
		out = append(out, []any{k[0], k[1]})
	}
	return out
}

func traceIntsOut(xs []int64) []any {
	out := []any{}
	for _, x := range flowSetInts(xs) {
		out = append(out, x)
	}
	return out
}

func traceSortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func traceSortedInts[V any](m map[int]V) []int {
	ks := make([]int, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Ints(ks)
	return ks
}

func traceSortedUIDs[V any](m map[int64]V) []int64 {
	ks := make([]int64, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

// traceFlowState – flow_state генератора.
func traceFlowState(f *Flow) any {
	vars, vin, rowvar, coll, cin := []any{}, []any{}, []any{}, []any{}, []any{}
	for _, r := range traceSortedInts(f.vars) {
		for _, k := range traceSortedKeys(f.vars[r]) {
			vars = append(vars, []any{r, k, traceIntsOut(f.vars[r][k])})
		}
	}
	for _, r := range traceSortedInts(f.vin) {
		for _, k := range traceSortedKeys(f.vin[r]) {
			vin = append(vin, []any{r, k, traceKeysOut(f.vin[r][k])})
		}
	}
	for _, r := range traceSortedInts(f.rowvar) {
		for _, k := range traceSortedKeys(f.rowvar[r]) {
			rowvar = append(rowvar, []any{r, k, traceStrs(flowSetStrs(f.rowvar[r][k]))})
		}
	}
	for _, u := range traceSortedUIDs(f.coll) {
		coll = append(coll, []any{u, traceIntsOut(f.coll[u])})
	}
	for _, u := range traceSortedUIDs(f.cin) {
		for _, k := range traceSortedKeys(f.cin[u]) {
			cin = append(cin, []any{u, k, traceKeysOut(f.cin[u][k])})
		}
	}
	entry, ret, pset, wrote, outIn, ptext := []any{}, []any{}, []any{}, []any{}, []any{}, []any{}
	for _, i := range traceSortedInts(f.entry) {
		entry = append(entry, []any{i, f.entry[i]})
	}
	for _, i := range traceSortedInts(f.ret) {
		ret = append(ret, []any{i, traceIntsOut(f.ret[i])})
	}
	for _, i := range traceSortedInts(f.pset) {
		p := f.pset[i]
		pset = append(pset, []any{i, traceStrs(traceSortedKeys(p.mine)), traceStrs(p.names)})
	}
	ws := map[int]any{}
	for i, s := range f.wrote {
		ws[i] = []any{i, "names", traceStrs(traceSortedKeys(s))}
	}
	for i, s := range f.wrotePos {
		pos := []any{}
		for _, j := range traceSortedInts(s) {
			pos = append(pos, j)
		}
		ws[i] = []any{i, "pos", pos}
	}
	for _, i := range traceSortedInts(ws) {
		wrote = append(wrote, ws[i])
	}
	for _, i := range traceSortedInts(f.outIn) {
		for _, j := range traceSortedInts(f.outIn[i]) {
			outIn = append(outIn, []any{i, j, traceKeysOut(f.outIn[i][j])})
		}
	}
	for _, i := range traceSortedInts(f.ptext) {
		kv := []any{}
		for _, k := range traceSortedKeys(f.ptext[i]) {
			kv = append(kv, []any{k, f.ptext[i][k]})
		}
		ptext = append(ptext, []any{i, kv})
	}
	var rowAt any
	if f.rowAt != nil {
		rowAt = []any{f.rowAt[0], f.rowAt[1]}
	}
	return canon.O("var", vars, "vin", vin, "rowvar", rowvar, "coll", coll, "cin", cin, "entry", entry, "ret", ret,
		"pset", pset, "wrote", wrote, "out_in", outIn, "ptext", ptext, "row_at", rowAt, "last", f.last,
		"args", f.args != nil, "arg_in", f.argIn != nil, "arg_ast", f.argAst != nil)
}

func traceTpl(t flowTpl) any {
	args := []any{}
	for k, v := range t.args.All() {
		args = append(args, []any{k, v})
	}
	return []any{t.text, args}
}

// traceScript – сценарий генератора: ответы операций и журнал после них.
func traceScript(row canon.Obj) any {
	rt := base.NewRt()
	tok := rt.NextTok()
	st := rt.NewState([]*base.Vars{rt.NewVars(nil)}, rt.NewVars(nil), nil, rt.NewVars(nil), nil,
		map[int64]*base.Body{}, map[int64]*base.Body{}, base.NewLog(nil, nil, tok), tok)
	rt.Tok = tok
	var ctxs []*base.ModuleCtx
	for _, m := range traceL(traceGet(row, "modules")) {
		a := m.([]any)
		var texts []base.ModuleText
		for _, x := range traceL(a[2]) {
			p := x.([]any)
			texts = append(texts, base.ModuleText{Origin: p[0].(string), Text: p[1].(string)})
		}
		ctxs = append(ctxs, base.NewModuleCtx(a[0].(string), a[1].(string), texts, a[3].(string), false))
	}
	e := &Engine{}
	tr := NewTrace(e, traceGet(row, "flow") == true)
	if traceGet(row, "cells") == true {
		tr.Cells = NewCells(tr)
	}
	f := tr.Flow
	vars := map[string]base.Value{}
	var saved []*FlowSaved
	val := func(j any) base.Value {
		if o, ok := j.(canon.Obj); ok && len(o) == 1 && o[0].K == "var" {
			return vars[o[0].V.(string)]
		}
		return rt.Undump(j)
	}
	vals := func(j any) []base.Value {
		if j == nil {
			return nil
		}
		out := []base.Value{}
		for _, x := range traceL(j) {
			out = append(out, val(x))
		}
		return out
	}
	proc := func(j any) (*bsl.Proc, *base.ModuleCtx) {
		a := j.([]any)
		ctx := ctxs[traceI(a[0])]
		p, ok := ctx.Procs.Get(a[1].(string))
		if !ok {
			py.Throw("KeyError", py.ReprStr(a[1].(string)))
		}
		return p, ctx
	}
	exprs := func(j any) []bsl.Expr {
		out := []bsl.Expr{}
		for _, x := range traceL(j) {
			if x == nil {
				out = append(out, nil)
				continue
			}
			ex, err := bsl.Expression(x.(string))
			if err != nil {
				panic(err)
			}
			out = append(out, ex)
		}
		return out
	}
	coll := func(j any) *base.Coll { return vars[j.(string)].(*base.Coll) }
	outs := []any{}
	for _, op := range traceL(traceGet(row, "ops")) {
		o := op.([]any)
		k, a := o[0].(string), o[1:]
		r := traceCatch(func() any {
			switch k {
			case "eng":
				for _, kv := range a[0].(canon.Obj) {
					x := kv.V
					switch kv.K {
					case "cur_line":
						e.CurLine = traceI(x)
					case "steps":
						e.Steps = traceI(x)
					case "uncertain":
						e.Uncertain = traceI(x)
					case "exact":
						e.Exact = x == true
					case "tries":
						e.Tries = traceI(x)
					case "stack":
						e.Stack = nil
						for _, p := range traceL(x) {
							pr, ctx := proc(p)
							e.Stack = append(e.Stack, Frame{pr, ctx})
						}
					case "unsure_at":
						e.UnsureAt = nil
						for _, m := range traceL(x) {
							b := m.([]any)
							e.UnsureAt = append(e.UnsureAt, UnsureMark{traceI(b[0]), traceI(b[1]), b[2] == true})
						}
					case "pretty":
						e.Pretty = map[Key2]string{}
						for _, m := range traceL(x) {
							b := m.([]any)
							e.Pretty[Key2{b[0].(string), b[1].(string)}] = b[2].(string)
						}
					case "dep_log":
						e.DepLog = e.DepLog[:0]
						for _, d := range traceL(x) {
							b := d.([]any)
							e.DepLog = append(e.DepLog, Dep{traceTok(b[0]), b[1] == true})
						}
					case "cond_dep":
						e.CondDep = nil
						for _, s := range traceL(x) {
							e.CondDep = append(e.CondDep, NewSet(traceToks(s)...))
						}
					default:
						panic("нет поля " + kv.K)
					}
				}
			case "dep":
				for _, d := range traceL(a[0]) {
					b := d.([]any)
					e.DepLog = append(e.DepLog, Dep{traceTok(b[0]), b[1] == true})
				}
			case "dep_log":
				out := []any{}
				for _, d := range e.DepLog {
					out = append(out, []any{traceTokOut(d.T), d.Unk})
				}
				return out
			case "let":
				vars[a[0].(string)] = rt.Undump(a[1])
			case "let_item":
				vars[a[0].(string)] = st.R(coll(a[1])).L().V[traceI(a[2])]
			case "begin":
				s := tr.Begin(a[0].(string), a[1].(string))
				if !s.Ok {
					return nil
				}
				return s.V
			case "end":
				if a[0] == nil {
					tr.End(OptInt{})
				} else {
					tr.End(SomeInt(traceI(a[0])))
				}
			case "outcome":
				tr.Stages[traceI(a[0])].Set("outcome", traceDict(a[1]))
			case "enter":
				p, ctx := proc(a[0])
				return tr.Enter(p, ctx, traceI(a[1]), vals(a[2]))
			case "enter_args":
				p, ctx := proc(a[0])
				v, spec := vals(a[2]), a[3].(canon.Obj)
				other := v
				if s, ok := spec.Get("same"); ok && s == false {
					other = slices.Clone(v)
				}
				if rows, ok := spec.Get("rows"); ok {
					var rs [][]string
					for _, x := range traceL(rows) {
						var ts []string
						for _, s := range traceL(x) {
							ts = append(ts, s.(string))
						}
						rs = append(rs, flowSetStrs(ts))
					}
					f.args = &flowArgs{other, rs}
				}
				if ins, ok := spec.Get("ins"); ok {
					var is [][]Key2
					for _, x := range traceL(ins) {
						is = append(is, traceKeys(x))
					}
					f.argIn = &flowArgIns{other, is}
				}
				if ast, ok := spec.Get("ast"); ok {
					f.argAst = &flowArgAst{other, exprs(ast)}
				}
				return tr.Enter(p, ctx, traceI(a[1]), v)
			case "leave":
				tr.Leave(traceI(a[0]))
			case "not_run":
				var ctx *base.ModuleCtx
				if a[0] != nil {
					ctx = ctxs[traceI(a[0])]
				}
				key := a[1].(string)
				var p *bsl.Proc
				if a[4] != true {
					var ok bool
					if p, ok = ctx.Procs.Get(key); !ok {
						py.Throw("KeyError", py.ReprStr(key))
					}
				}
				tr.NotRun(ctx, p, key, a[2].(string), traceI(a[3]))
			case "rollback":
				tr.Rollback(traceI(a[0]))
			case "cond":
				tr.Cond(val(a[0]), NewSet(traceToks(a[1])...))
			case "read":
				basis := ""
				if len(a) > 4 {
					basis = a[4].(string)
				}
				tr.Read(a[0].(string), a[1].(string), a[2].(string), val(a[3]), basis)
			case "prop":
				tr.Prop(a[0].(string), a[1].(string), val(a[2]), traceI(a[3]), NewSet(traceToks(a[4])...),
					traceOptS(a[5]))
			case "choice_text":
				return tr.ChoiceText(val(a[0]), st)
			case "choice_new":
				var cst *base.State
				if len(a) > 2 && a[2] == true {
					cst = st
				}
				tr.ChoiceNew(coll(a[0]), vals(a[1]), cst)
			case "lists":
				tr.Lists[coll(a[0]).UID] = a[1].(string)
			case "choice_list":
				tr.ChoiceList(coll(a[0]).UID, a[1].(string), vals(a[2]))
			case "row":
				tr.Row(a[0].(string), a[1].(string), val(a[2]), a[3].(string), traceI(a[4]))
			case "table_op":
				tr.TableOp(a[0].(string), a[1].(string), vals(a[2]))
			case "add":
				info := NewDict()
				for _, x := range traceL(a[2]) {
					b := x.([]any)
					info.Set(b[0].(string), val(b[1]))
				}
				tr.Add(a[0].(string), a[1].(string), info)
			case "assign":
				tr.Assign(a[0].(string), a[1].(string), val(a[2]))
			case "message":
				line := 0
				if a[3] != nil {
					line = traceI(a[3])
				}
				tr.Message(a[0].(string), val(a[1]), traceOptS(a[2]), line, "")
			case "raise":
				tr.Raise(traceOptS(a[0]), traceI(a[1]), len(a) > 2 && a[2] == true)
			case "cancel":
				tr.Cancel(a[0].(string))
			case "dynamic":
				tr.Dynamic(a[0].(string), traceI(a[1]))
			case "frontier":
				tr.Frontier(a[0].(string))
			case "query":
				ps := py.NewDict[string, base.Value]()
				for _, x := range traceL(a[1]) {
					b := x.([]any)
					ps.Set(b[0].(string), val(b[1]))
				}
				tr.Query(val(a[0]), ps, traceI(a[2]))
			case "open_form":
				tr.OpenForm(traceOptS(a[0]))
			case "write":
				var checked any
				if len(a) > 4 {
					checked = a[4]
				}
				tr.Write(a[0].(string), a[1] == true, a[2].(string), a[3], checked)
			case "note":
				tr.Note(a[0].(string))
			case "assume":
				tr.Assume(a[0].(string), a[1].(string), val(a[2]), traceI(a[3]))
			case "value":
				return tr.Value(val(a[0]))
			case "export":
				return tracePlain(tr.Export())
			case "c_text":
				return tr.Cells.Text(val(a[0]))
			case "c_enter":
				tr.Cells.Enter(traceI(a[0]))
			case "c_cond":
				line := 0
				if a[0] != nil {
					line = traceI(a[0])
				}
				tr.Cells.Cond(line, val(a[1]), traceL(a[2]))
			case "c_assign", "c_iter":
				line := 0
				if a[0] != nil {
					line = traceI(a[0])
				}
				if k == "c_assign" {
					tr.Cells.Assign(line, val(a[1]))
				} else {
					tr.Cells.Iteration(line, val(a[1]))
				}
			case "c_out":
				line := 0
				if a[0] != nil {
					line = traceI(a[0])
				}
				var vs [][2]base.Value
				for _, x := range traceL(a[3]) {
					b := x.([]any)
					vs = append(vs, [2]base.Value{b[0], val(b[1])})
				}
				return tr.Cells.Out(line, a[1].(string), traceL(a[2]), vs)
			case "rhs":
				f.rhs, f.rhsIn, f.rhsDir = traceInts64(a[0]), traceKeys(a[1]), traceKeys(a[2])
			case "cond_from":
				f.condFrom, f.condIn = traceInts64(a[0]), traceKeys(a[1])
			case "msg":
				f.msgUID = nil
				if a[0] != nil {
					u := coll(a[0]).UID
					f.msgUID = &u
				}
				for _, x := range traceL(a[1]) {
					b := x.([]any)
					f.msgText[coll(b[0]).UID] = traceInts64(b[1])
				}
			case "ret":
				f.ret[traceI(a[0])] = traceInts64(a[1])
			case "sink":
				f.sinks = append(f.sinks, flowSink{traceI(a[0]), traceInts64(a[1])})
			case "wrote":
				w := map[string]bool{}
				for _, x := range traceL(a[1]) {
					w[x.(string)] = true
				}
				f.wrote[traceI(a[0])] = w
			case "vin":
				r := traceI(a[0])
				if f.vin[r] == nil {
					f.vin[r] = map[string][]Key2{}
				}
				f.vin[r][a[1].(string)] = traceKeys(a[2])
			case "var":
				f.put(traceI(a[0]), a[1].(string), traceInts64(a[2]))
			case "rowvar":
				var ts []string
				for _, s := range traceL(a[2]) {
					ts = append(ts, s.(string))
				}
				f.putRows(traceI(a[0]), a[1].(string), flowSetStrs(ts))
			case "coll":
				f.coll[coll(a[0]).UID] = traceInts64(a[1])
			case "cin":
				u := coll(a[0]).UID
				if f.cin[u] == nil {
					f.cin[u] = map[string][]Key2{}
				}
				f.cin[u][a[1].(string)] = traceKeys(a[2])
			case "ptext":
				m := map[string]string{}
				for _, x := range traceL(a[1]) {
					b := x.([]any)
					m[b[0].(string)] = b[1].(string)
				}
				f.ptext[traceI(a[0])] = m
			case "tpl":
				var spans []int
				for _, x := range traceL(a[3]) {
					spans = append(spans, traceI(x))
				}
				f.template(a[0].(string), vals(a[1]), exprs(a[2]), spans)
			case "tpls":
				out := []any{}
				for _, x := range f.tpls {
					out = append(out, traceTpl(x))
				}
				return out
			case "tpl_of":
				if x := f.templateOf(traceInts64(a[0])); x != nil {
					return traceTpl(*x)
				}
				return nil
			case "byref":
				p, _ := proc(a[0])
				br := f.byrefOf(p)
				if br == nil {
					return nil
				}
				return []any{traceStrs(traceSortedKeys(br.mine)), traceStrs(br.names)}
			case "save":
				saved = append(saved, f.Save())
			case "restore":
				f.Restore(saved[len(saved)-1])
				saved = saved[:len(saved)-1]
			case "flow_state":
				return traceFlowState(f)
			default:
				panic("нет операции " + k)
			}
			return nil
		})
		outs = append(outs, tracePlain(r))
	}
	res := traceCatch(func() any { return canon.O("ok", tracePlain(tr.Export())) })
	o := res.(canon.Obj)
	if x, ok := o.Get("$error"); ok {
		o = canon.O("error", x)
	}
	return append(o, canon.KV{K: "outs", V: outs})
}

func TestTraceScriptAsPython(t *testing.T) {
	c := &traceChecker{t: t, name: "trace_script"}
	defer traceStub()()
	for _, row := range traceRows(t, "trace_script.json") {
		var got any
		if c.pending(func() { got = traceScript(row) }) {
			continue
		}
		c.check(traceS(traceGet(row, "name")), got, traceGet(row, "want"))
	}
	c.done()
}
