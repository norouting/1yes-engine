// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт conform/py/gen_rt_start_cases.py: сверка разделов start и journal с эталонами Python.
package rt

import (
	"bytes"
	"fmt"
	"os"
	"runtime/debug"
	"slices"
	"sort"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
)

// Эталоны – от самого Python: conform/py/gen_rt_start_cases.py → testdata/rt/start.json. Случай – метод Engine на
// маленькой форме: движок заново (счётчики с 1), вызов, ответ и что стало с путём. Заглушки чужих разделов (Pending) –
// не расхождение: такие случаи считаются отдельно и оживают, когда раздел перенесён.

func startGet(o canon.Obj, k string) any { v, _ := o.Get(k); return v }

func startGetS(o canon.Obj, k string) string { s, _ := startGet(o, k).(string); return s }

// startJSON – значение JSON (canon) → значение данных: объект – *Dict, список – []any.
func startJSON(v any) any {
	switch x := v.(type) {
	case canon.Obj:
		d := NewDict()
		for _, kv := range x {
			d.Set(kv.K, startJSON(kv.V))
		}
		return d
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = startJSON(e)
		}
		return out
	}
	return v
}

// startUnarg – unarg генератора: {"$list"} – []any, {"$dict"} – *Dict, иначе – кодек base.
func startUnarg(rt *base.Rt, j any) any {
	if o, ok := j.(canon.Obj); ok {
		if l, ok := o.Get("$list"); ok {
			out := []any{}
			for _, x := range l.([]any) {
				out = append(out, startUnarg(rt, x))
			}
			return out
		}
		if l, ok := o.Get("$dict"); ok {
			d := NewDict()
			for _, p := range l.([]any) {
				kv := p.([]any)
				d.Set(kv[0].(string), startUnarg(rt, kv[1]))
			}
			return d
		}
	}
	return rt.Undump(j)
}

func startStrs(x any) []string {
	if x == nil {
		return nil
	}
	out := []string{}
	for _, s := range x.([]any) {
		out = append(out, s.(string))
	}
	return out
}

// startPlain – plain генератора: словари и списки – как есть, значения base – кодеком.
func startPlain(v any, x *base.Dumper) any {
	switch y := v.(type) {
	case *Dict:
		if y == nil {
			return nil
		}
		out := canon.Obj{}
		for k, e := range y.All() {
			out = append(out, canon.KV{K: k, V: startPlain(e, x)})
		}
		return out
	case canon.Obj: // _wire: словарь JSON
		out := canon.Obj{}
		for _, kv := range y {
			out = append(out, canon.KV{K: kv.K, V: startPlain(kv.V, x)})
		}
		return out
	case []any:
		out := make([]any, len(y))
		for i, e := range y {
			out[i] = startPlain(e, x)
		}
		return out
	case [][]any:
		out := make([]any, len(y))
		for i, e := range y {
			out[i] = startPlain(e, x)
		}
		return out
	case []*Dict:
		out := make([]any, len(y))
		for i, e := range y {
			out[i] = startPlain(e, x)
		}
		return out
	case []string:
		out := make([]any, len(y))
		for i, e := range y {
			out[i] = e
		}
		return out
	case int:
		return int64(y)
	}
	return x.Value(v)
}

// startEngine – engine генератора.
func startEngine(t *testing.T, objects, enums canon.Obj, o string, cfg canon.Obj) *Engine {
	sh := NewShared()
	for _, m := range startStrs(startGet(cfg, "mech")) {
		sh.Rt.Mech.Set(m, true)
	}
	x := startGet(objects, o).(canon.Obj)
	m, err := meta.LoadMeta(startGetS(x, "object"))
	if err != nil {
		t.Fatal(err)
	}
	form := sh.Rt.NewFormModel(startGetS(x, "form"), "", nil)
	opts := Opts{Shared: sh, Modules: []base.ModuleText{{Origin: "конфигурация", Text: startGetS(x, "module")}},
		Form: form, Meta: &Meta{Meta: m}, Existing: startGet(cfg, "existing") == true}
	opts.EnumValues = func(name string) [][2]string {
		var out [][2]string
		l, _ := enums.Get(name)
		for _, p := range anyList(l) {
			kv := p.([]any)
			out = append(out, [2]string{kv[0].(string), kv[1].(string)})
		}
		return out
	}
	if r, ok := startJSON(startGet(cfg, "rights")).(*Dict); ok {
		opts.Rights = r
	}
	if s, ok := startJSON(startGet(cfg, "sample")).(*Dict); ok {
		opts.Sample = s
	}
	if d, ok := startGet(cfg, "data").(canon.Obj); ok {
		opts.Data = startJSON(d).(*Dict)
	}
	if sd := startGetS(cfg, "session_date"); sd != "" {
		opts.SessionDate = &base.Date{S: sd}
	}
	opts.React = startJSON(startGet(cfg, "react"))
	if opts.React == nil {
		opts.React = false
	}
	return NewEngine(opts)
}

// startAttrOf – _attr генератора.
func startAttrOf(e *Engine, n any) *meta.Attr {
	s, ok := n.(string)
	if !ok {
		return nil
	}
	if s == "\x00datetime" {
		return &meta.Attr{Quals: meta.Quals{DateTime: true}}
	}
	if len(s) > 5 && s[:5] == "form:" {
		a, _ := e.Form.Attrs.Get(s[5:])
		return journalFormAttr(a)
	}
	a, _ := e.Meta.Attrs.Get(s)
	return a
}

func startCall(e *Engine, st *base.State, name string, a []any) any {
	str := func(i int) string { s, _ := a[i].(string); return s }
	val := func(i int) base.Value { return a[i] }
	types := func(i int) []string {
		if a[i] == nil {
			return nil
		}
		out := []string{}
		for _, x := range a[i].([]any) {
			out = append(out, x.(string))
		}
		return out
	}
	switch name {
	case "react_key":
		return ReactKey(a[0])
	case "filled_word":
		return startFilledWord(a[0])
	case "entered_text":
		return startEnteredText(a[0])
	case "convert":
		return e.Convert(a[0], types(1), str(2))
	case "display":
		return e.Display(val(0), startAttrOf(e, a[1]))
	case "fill_value":
		at, _ := e.Meta.Attrs.Get(str(0))
		return e.FillValue(at)
	case "param_value":
		return e.ParamValue(str(0), a[1], str(2))
	case "input_type":
		return e.InputType(types(0))
	case "input_value":
		return e.InputValue(val(0))
	case "right":
		return e.Right(str(0), str(1), val(2))
	case "user_value":
		switch mi := a[1].(type) {
		case bool:
			if mi {
				e.MovInput = "true"
			}
		case string:
			e.MovInput = Mode(mi)
		}
		return e.UserValue(types(0))
	case "react_value":
		return e.ReactValue(types(0), val(1))
	case "write_params":
		return e.WriteParams(nil, str(0), st)
	case "post_mode":
		if a[0] != nil {
			st.Put(st.Obj, "дата", a[0])
		}
		return e.PostMode(st)
	case "write_mode":
		return e.WriteMode(st, e.WriteParams(nil, "post", st))
	case "write_posting":
		return e.WritePosting(st, e.WriteParams(nil, str(0), st))
	case "ts_of":
		if n, ok := e.TsOf(str(0)); ok {
			return n
		}
		return nil
	case "text_of":
		return e.TextOf(val(0), st)
	case "demand_need":
		return e.DemandNeed(a[0].(*Dict), val(1))
	case "gaps":
		for _, r := range a[0].([]any) {
			kv := r.([]any)
			e.Gap(kv[0].(string), kv[1].(string))
		}
		return e.GapsReport()
	case "initial":
		return nil
	case "apply_data":
		for _, r := range a[0].([]any) {
			kv := r.([]any)
			e.ApplyData(st, kv[0].(string), kv[1])
		}
		return nil
	case "mark_written":
		e.MarkWritten(st)
		return nil
	case "forget_rest":
		e.Given = NewSet(startStrs(a[0])...)
		e.ForgetRest(st)
		return nil
	case "movements_touched":
		e.MovementsTouched(nil)
		return nil
	case "default_button":
		if it := e.DefaultButton(st); it != nil {
			return it.Name
		}
		return nil
	case "item_view":
		return e.ItemView(st)
	case "attr_name":
		return e.AttrName(str(0))
	case "journal":
		e.journalStart = &journalStart0{Obj: st.Obj.Dict.Copy(), Mod: st.Mod.Dict.Copy(), Params: e.Params.Copy()}
		e.Journal, e.Assigned = JournalOn, NewSet[Key2]()
		get := func(d *base.Vars, k string) base.Value {
			if v, ok := d.Get(k); ok {
				return v
			}
			return base.U
		}
		for _, r := range a[0].([]any) {
			x := r.([]any)
			s := func(i int) string { return x[i].(string) }
			switch s(0) {
			case "attr_seen":
				src := st.Obj
				if s(1) != "obj" {
					src = st.Mod
				}
				e.AttrSeen(s(1), s(2), get(src, s(2)))
			case "param_seen":
				v, ok := e.Params.Get(s(1))
				if !ok {
					v = base.U
				}
				e.ParamSeen(s(1), s(2), v)
			case "assign":
				e.AssignSeen(s(1), s(2))
			case "input_set":
				e.InputSet(s(1))
			case "right":
				e.Right(s(1), s(1), base.U)
			case "const":
				e.Const(s(1))
			case "seen":
				e.Seen(s(1), s(2), s(3), base.U, nil)
			}
		}
		deps := []any{}
		for _, d := range e.DepLog {
			deps = append(deps, []any{[]any{d.T.Kind, d.T.Key}, d.Unk})
		}
		us := e.UserSet.Items()
		sort.Strings(us)
		var as [][]any
		for _, k := range e.Assigned.Items() {
			as = append(as, []any{k[0], k[1]})
		}
		sort.Slice(as, func(i, j int) bool {
			return as[i][0].(string) < as[j][0].(string) ||
				as[i][0] == as[j][0] && as[i][1].(string) < as[j][1].(string)
		})
		asl := []any{}
		for _, x := range as {
			asl = append(asl, x)
		}
		return NewDict("inputs", e.Inputs(), "dep_log", deps, "user_set", us, "assigned", asl)
	case "not_filled":
		names := []base.Value{}
		for _, x := range a[0].([]any) {
			names = append(names, x)
		}
		out := []any{}
		for _, x := range e.NotFilled(st, e.Meta, names, startStrs(a[1])) {
			out = append(out, []any{x.N, x.F, x.K})
		}
		return out
	case "write_obj":
		e.WriteObj(st, e.Meta)
		return nil
	case "note":
		for _, x := range a[0].([]any) {
			e.Note(x.(string))
		}
		return e.Notes
	}
	panic("нет вызова " + name)
}

// startDumpState – state генератора.
func startDumpState(e *Engine, st *base.State) canon.Obj {
	x := base.NewDumper(st)
	given := e.Given.Items()
	sort.Strings(given)
	regs := []any{}
	for _, k := range e.RegWrites.Keys() {
		regs = append(regs, []any{k[0], k[1]})
	}
	return canon.O("obj", startPlain(&st.Obj.Dict, x), "mod", startPlain(&st.Mod.Dict, x),
		"params", startPlain(e.Params, x), "notes", startPlain(e.Notes, x), "shown", startPlain(e.Shown, x),
		"given", startPlain(given, x), "unused", startPlain(e.Unused, x), "written", e.Written, "reg_writes", regs,
		"eff", int64(e.Eff))
}

var startCrashes []string

// startRun – ответ случая; pending – заглушка чужого раздела (имя).
func startRun(t *testing.T, objects, enums, row canon.Obj) (res canon.Obj, pending string) {
	cfg, _ := startGet(row, "cfg").(canon.Obj)
	e := startEngine(t, objects, enums, startGetS(row, "obj"), cfg)
	var st *base.State
	defer func() {
		if r := recover(); r != nil {
			if p, ok := r.(Pending); ok {
				pending = p.What
				return
			}
			res = canon.O("$crash", fmt.Sprint(r))
			startCrashes = append(startCrashes, fmt.Sprintf("%v\n%s", r, debug.Stack()))
		}
	}()
	if v, ok := startGet(cfg, "initial").(bool); !ok || v {
		st = e.Initial()
	}
	var args []any
	for _, j := range startGet(row, "args").([]any) {
		args = append(args, startUnarg(e.Rt(), j))
	}
	var got any
	if err := base.CatchAny(func() { got = startCall(e, st, startGetS(row, "call"), args) }); err != nil {
		res = canon.O("error", []any{err.PyType(), err.Error()})
	} else {
		res = canon.O("ok", startPlain(got, base.NewDumper(st)))
	}
	if st != nil && startGet(cfg, "state") == true {
		res = append(res, canon.KV{K: "state", V: startDumpState(e, st)})
	} else if startGet(cfg, "notes") == true {
		res = append(res, canon.KV{K: "notes", V: startPlain(e.Notes, nil)})
	}
	return res, ""
}

func TestStartAsPython(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/rt/start.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	top := v.(canon.Obj)
	objects, enums := startGet(top, "objects").(canon.Obj), startGet(top, "enums").(canon.Obj)
	n, bad := 0, 0
	pend := map[string]int{}
	for i, r := range startGet(top, "cases").([]any) {
		row := r.(canon.Obj)
		got, p := startRun(t, objects, enums, row)
		n++
		if p != "" {
			pend[p+" ("+startGetS(row, "call")+")"]++
			continue
		}
		g, w := canon.Encode(got), canon.Encode(startGet(row, "want"))
		if bytes.Equal(g, w) {
			continue
		}
		bad++
		if bad <= 20 {
			gp, _ := canon.Parse(g)
			wp, _ := canon.Parse(w)
			path, a, b := canon.Diff(gp, wp)
			in := string(canon.Encode(canon.O("obj", startGet(row, "obj"), "call", startGet(row, "call"),
				"args", startGet(row, "args"), "cfg", startGet(row, "cfg"))))
			if len(in) > 400 {
				in = in[:400] + "..."
			}
			t.Errorf("start #%d %s\n  %s\n  go: %s\n  py: %s", i, in, path, a, b)
		}
	}
	for i, s := range startCrashes {
		if i < 3 {
			t.Logf("паника Go: %s", s)
		}
	}
	startCrashes = nil
	var ps []string
	np := 0
	for k, c := range pend {
		ps = append(ps, fmt.Sprintf("%s %d", k, c))
		np += c
	}
	slices.Sort(ps)
	t.Logf("start: %d случаев, расхождений %d, на заглушках чужих разделов %d %v", n, bad, np, ps)
}
