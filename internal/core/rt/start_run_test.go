// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package rt_test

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
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Сценарии раздела start (открыть, изменить поле и строку, ввод пользователя, записать и провести, реакции полей)
// через formcode.Run, как их зовут поведенческие тесты Python: эталон – conform/py/gen_rt_start_run.py →
// testdata/rt/start_run.json (аргументы, ответы функций-аргументов и результат целиком). Случай, который упал на
// заглушке rt, пропускается (счёт по имени заглушки).

// startRunSorted – словари порядка множеств Python: сортируются с обеих сторон (как у стенда formcode, _norm).
var startRunSorted = []string{"visible", "enabled", "readonly", "title", "page", "switch", "collapsed", "why", "fo",
	"text", "required", "status", "shown"}

func startRunGet(o canon.Obj, k string) any { v, _ := o.Get(k); return v }

func startRunList(v any) []any { l, _ := v.([]any); return l }

func startRunStrs(v any) []string {
	var out []string
	for _, x := range startRunList(v) {
		out = append(out, x.(string))
	}
	return out
}

// startRunArg – arg генератора: {"$list"} – []any, {"$dict"} – словарь, иначе – кодек base.
func startRunArg(r *base.Rt, j any) any {
	if o, ok := j.(canon.Obj); ok {
		if l, ok := o.Get("$list"); ok {
			out := []any{}
			for _, x := range l.([]any) {
				out = append(out, startRunArg(r, x))
			}
			return out
		}
		if l, ok := o.Get("$dict"); ok {
			d := rt.NewDict()
			for _, p := range l.([]any) {
				kv := p.([]any)
				d.Set(kv[0].(string), startRunArg(r, kv[1]))
			}
			return d
		}
	}
	return r.Undump(j)
}

func startRunDict(r *base.Rt, j any) *rt.Dict {
	d, _ := startRunArg(r, j).(*rt.Dict)
	return d
}

func startRunTexts(v any) []base.ModuleText {
	out := []base.ModuleText{}
	for _, x := range startRunList(v) {
		p := x.([]any)
		out = append(out, base.ModuleText{Origin: p[0].(string), Text: p[1].(string)})
	}
	return out
}

func startRunStrDict(o canon.Obj) *py.Dict[string, string] {
	d := py.NewDict[string, string]()
	for _, kv := range o {
		d.Set(kv.K, kv.V.(string))
	}
	return d
}

func startRunMeta(o canon.Obj) *rt.Meta {
	m, err := meta.LoadMeta(startRunGet(o, "object").(string))
	if err != nil {
		panic(err)
	}
	res := &rt.Meta{Meta: m}
	if f, ok := startRunGet(o, "form").(string); ok {
		res.Form = f
	}
	if fo, ok := startRunGet(o, "attr_fo").(canon.Obj); ok {
		res.AttrFo = py.NewDict[string, []string]()
		for _, kv := range fo {
			res.AttrFo.Set(kv.K, startRunStrs(kv.V))
		}
	}
	return res
}

func startRunMode(v any) rt.Mode {
	switch x := v.(type) {
	case bool:
		if x {
			return "true"
		}
		return ""
	case string:
		return rt.Mode(x)
	}
	return ""
}

// startRunArgs – formcode.Args случая: функции-аргументы отвечают тем, что Python спросил в этом вызове; чего он не
// спрашивал – пустым ответом (расхождение покажет результат).
func startRunArgs(sh *rt.Shared, args canon.Obj) formcode.Args {
	get := func(k string) any { return startRunGet(args, k) }
	r := sh.Rt
	for _, kv := range get("mech").(canon.Obj) {
		r.Mech.Set(kv.K, kv.V == true)
	}
	a := formcode.Args{Shared: sh, Modules: startRunTexts(get("modules")), XML: get("xml").(string),
		Meta: startRunMeta(get("meta").(canon.Obj)), Existing: get("existing") == true,
		UnknownRest: get("unknown_rest") == true, Trace: get("trace") == true, Flow: get("flow") == true,
		Write: startRunMode(get("write")), Data: startRunDict(r, get("data")), Rights: startRunDict(r, get("rights")),
		Session: startRunDict(r, get("session")), React: startRunArg(r, get("react"))}
	if s, ok := get("base_xml").(string); ok {
		a.BaseXML = s
	}
	if d, ok := startRunArg(r, get("session_date")).(*base.Date); ok {
		a.SessionDate = d
	}
	if cat, ok := get("catalog").(canon.Obj); ok {
		cg := func(k string) canon.Obj { v, _ := cat.Get(k); o, _ := v.(canon.Obj); return o }
		a.Catalog = &source.Catalog{Common: startRunStrDict(cg("common")), Global: startRunStrDict(cg("global")),
			Objects: startRunStrDict(cg("objects"))}
	}
	if ch := get("changes"); ch != nil {
		a.Changes = []rt.Change{}
		for _, x := range ch.([]any) {
			p := x.([]any)
			a.Changes = append(a.Changes, rt.Change{Key: p[0].(string), Value: startRunArg(r, p[1])})
		}
	}
	asked := get("asked").(canon.Obj)
	ask := func(k string) []any { return startRunList(startRunGet(asked, k)) }
	has := func(k string) bool { return slices.Contains(startRunStrs(get("has")), k) }
	if has("loader") {
		mods := map[[3]string][]base.ModuleText{}
		for _, x := range ask("loader") {
			p := x.([]any)
			typ, _ := p[1].(string) // None – ""
			mods[[3]string{p[0].(string), typ, p[2].(string)}] = startRunTexts(p[3])
		}
		a.Loader = func(kind, typ, name string) []base.ModuleText {
			if got, ok := mods[[3]string{kind, typ, name}]; ok {
				return got
			}
			return []base.ModuleText{}
		}
	}
	bools := func(k string) func(string) bool {
		m := map[string]bool{}
		for _, x := range ask(k) {
			p := x.([]any)
			m[p[0].(string)] = p[1] == true
		}
		return func(n string) bool { return m[n] }
	}
	if has("fo_on") {
		a.FoOn = bools("fo_on")
	}
	if has("reuse") {
		a.Reuse = bools("reuse")
	}
	if has("enum_values") {
		m := map[string][][2]string{}
		for _, x := range ask("enum_values") {
			p := x.([]any)
			var vs [][2]string
			for _, y := range startRunList(p[1]) {
				q := y.([]any)
				vs = append(vs, [2]string{q[0].(string), q[1].(string)})
			}
			m[p[0].(string)] = vs
		}
		a.EnumValues = func(n string) [][2]string { return m[n] }
	}
	if has("predefined") {
		m := map[[2]string][]source.Predef{}
		for _, x := range ask("predefined") {
			p := x.([]any)
			var ps []source.Predef
			for _, y := range startRunList(p[2]) {
				q := y.([]any)
				ps = append(ps, source.Predef{Name: q[0].(string), Description: q[1].(string), Types: startRunStrs(q[2])})
			}
			m[[2]string{p[0].(string), p[1].(string)}] = ps
		}
		a.Predefined = func(kind, name string) []source.Predef { return m[[2]string{kind, name}] }
	}
	if mv, ok := get("movements").(canon.Obj); ok {
		m := &rt.Movements{Derived: startRunStrs(startRunGet(mv, "derived")), Input: startRunMode(startRunGet(mv, "input"))}
		if as := startRunGet(mv, "assume"); as != "$нет" {
			m.Assume = startRunDict(r, as)
		}
		if startRunGet(mv, "meta_of") == "$функция" {
			metas := map[[2]string]*meta.Meta{}
			for _, x := range ask("meta_of") {
				p := x.([]any)
				var mm *meta.Meta
				if o, ok := p[2].(canon.Obj); ok {
					mm = startRunMeta(o).Meta
				}
				metas[[2]string{p[0].(string), p[1].(string)}] = mm
			}
			m.MetaOf = &rt.MetaOf{Of: func(kind, name string) *meta.Meta { return metas[[2]string{kind, name}] }}
		}
		if startRunGet(mv, "const_types") == "$функция" {
			ct := map[string][]string{}
			for _, x := range ask("const_types") {
				p := x.([]any)
				ct[p[0].(string)] = startRunStrs(p[1])
			}
			m.ConstTypes = func(n string) []string { return ct[n] }
		}
		a.Movements = m
	}
	startRunExact(r, &a, get, ask)
	return a
}

func startRunPlain(v any, x *base.Dumper) any {
	switch y := v.(type) {
	case *rt.Dict:
		out := canon.Obj{}
		for k, e := range y.All() {
			out = append(out, canon.KV{K: k, V: startRunPlain(e, x)})
		}
		return out
	case []any:
		out := make([]any, len(y))
		for i, e := range y {
			out[i] = startRunPlain(e, x)
		}
		return out
	case []*rt.Dict:
		out := make([]any, len(y))
		for i, e := range y {
			out[i] = startRunPlain(e, x)
		}
		return out
	}
	return x.Value(v)
}

func startRunSortKeys(d canon.Obj) canon.Obj {
	s := slices.Clone(d)
	slices.SortStableFunc(s, func(a, b canon.KV) int { return strings.Compare(a.K, b.K) })
	return s
}

// startRunNorm – _norm адаптера formcode: словари порядка множеств, списки дерева (unplaced, delete, props – по имени,
// skipped_in – ключи) и свойства его элементов (tree.props[*].props, tree.add[*].props) – по порядку.
func startRunNorm(res canon.Obj) canon.Obj {
	name := func(x any) string {
		if el, ok := x.(canon.Obj); ok {
			x, _ = el.Get("name")
		}
		s, _ := x.(string)
		return s
	}
	for i, kv := range res {
		if d, ok := kv.V.(canon.Obj); ok && slices.Contains(startRunSorted, kv.K) {
			res[i].V = startRunSortKeys(d)
		}
		if kv.K != "tree" {
			continue
		}
		tree, _ := kv.V.(canon.Obj)
		for t, part := range tree {
			switch part.K {
			case "unplaced", "delete", "props":
				if list, ok := part.V.([]any); ok {
					s := slices.Clone(list)
					slices.SortStableFunc(s, func(a, b any) int { return strings.Compare(name(a), name(b)) })
					tree[t].V = s
				}
			case "skipped_in":
				if d, ok := part.V.(canon.Obj); ok {
					tree[t].V = startRunSortKeys(d)
				}
			}
			if part.K != "props" && part.K != "add" {
				continue
			}
			list, _ := tree[t].V.([]any)
			for _, x := range list {
				el, _ := x.(canon.Obj)
				for j, p := range el {
					if d, ok := p.V.(canon.Obj); ok && p.K == "props" {
						el[j].V = startRunSortKeys(d)
					}
				}
			}
		}
	}
	return res
}

func startRunCase(args canon.Obj) any {
	sh := rt.NewShared()
	a := startRunArgs(sh, args)
	var res any
	if err := base.CatchAny(func() {
		out := formcode.Run(a)
		if out == nil {
			res = canon.O("ok", nil)
			return
		}
		res = canon.O("ok", startRunNorm(startRunPlain(out, base.NewDumper(nil)).(canon.Obj)))
	}); err != nil {
		return canon.O("error", []any{err.PyType(), err.Error()})
	}
	return res
}

func TestStartRunAsPython(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/rt/start_run.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	skip := map[string]int{}
	n, ok := 0, 0
	for _, r := range v.([]any) {
		row := r.(canon.Obj)
		name, _ := row.Get("name")
		args, _ := row.Get("args")
		want, _ := row.Get("want")
		var got any
		pending := func() (p bool) {
			defer func() {
				if r := recover(); r != nil {
					x, isP := r.(rt.Pending)
					if !isP {
						panic(fmt.Sprintf("%s: %v", name, r))
					}
					skip[x.What]++
					p = true
				}
			}()
			got = startRunCase(args.(canon.Obj))
			return false
		}()
		if pending {
			continue
		}
		n++
		g, w := canon.Encode(got), canon.Encode(want)
		if bytes.Equal(g, w) {
			ok++
			continue
		}
		gp, _ := canon.Parse(g)
		wp, _ := canon.Parse(w)
		p, a, b := canon.Diff(gp, wp)
		t.Errorf("start_run %s\n  %s\n  go: %s\n  py: %s", name, p, a, b)
	}
	var sk []string
	for k, c := range skip {
		sk = append(sk, fmt.Sprintf("%s %d", k, c))
	}
	sort.Strings(sk)
	t.Logf("start_run: сверено %d, совпало %d, ждут порта: %s", n, ok, strings.Join(sk, ", "))
}

// startRunExact – аргументы exact (gen_rt_start_run.py): exact, fo_sources, press, code, facts (функции фактов
// отвечают тем, что Python спросил в этом вызове).
func startRunExact(r *base.Rt, a *formcode.Args, get func(string) any, ask func(string) []any) {
	a.Exact = get("exact") == true
	if fs, ok := get("fo_sources").(canon.Obj); ok {
		a.FoSources = map[string]string{}
		for _, kv := range fs {
			a.FoSources[kv.K] = kv.V.(string)
		}
	}
	if p := get("press"); p != nil {
		a.Press = startRunStrs(p)
	}
	if p := get("items"); p != nil { // (только Go, base.Ext) элементы форм правки
		a.ExtItems = startRunStrs(p)
	}
	if c, ok := get("code").(canon.Obj); ok {
		code := &rt.Code{Calls: startRunStrs(startRunGet(c, "calls"))}
		code.Op, _ = startRunGet(c, "op").(string)
		code.Load = startRunGet(c, "load") == true
		code.Rest, _ = startRunGet(c, "rest").(string)
		code.Posted = startRunGet(c, "posted") == true
		switch f := startRunGet(c, "fill").(type) {
		case bool:
			if f {
				code.Fill = "true"
			}
		case string:
			code.Fill = rt.Mode(f)
		}
		if p := startRunGet(c, "props"); p != nil {
			code.Props = startRunDict(r, p)
		}
		a.Code = code
	}
	f, ok := get("facts").(canon.Obj)
	if !ok {
		return
	}
	facts := &rt.Facts{}
	if l := startRunStrs(startRunGet(f, "language")); l != nil {
		facts.Language = &[2]string{l[0], l[1]}
	}
	if startRunGet(f, "subsystem") == "$функция" {
		m := map[string]*rt.Dict{}
		for _, x := range ask("subsystem") {
			p := x.([]any)
			var d *rt.Dict
			if o, ok := p[1].(canon.Obj); ok {
				d = rt.NewDict()
				for _, kv := range o {
					v := kv.V
					if kv.K == "kids" {
						v = slices.Clone(startRunList(v))
					}
					d.Set(kv.K, v)
				}
			}
			m[strings.Join(startRunStrs(p[0]), "/")] = d
		}
		facts.Subsystem = func(names []string) *rt.Dict { return m[strings.Join(names, "/")] }
	}
	if startRunGet(f, "subscriptions") == "$функция" {
		m := map[string][]source.Subscription{}
		for _, x := range ask("subscriptions") {
			p := x.([]any)
			subs := []source.Subscription{}
			for _, y := range startRunList(p[1]) {
				o := y.(canon.Obj)
				s := func(k string) string { v, _ := startRunGet(o, k).(string); return v }
				subs = append(subs, source.Subscription{Name: s("name"), Event: s("event"), Module: s("module"),
					Proc: s("proc")})
			}
			m[p[0].(string)] = subs
		}
		facts.Subscriptions = func(t string) []source.Subscription { return m[t] }
	}
	if startRunGet(f, "register") == "$функция" {
		m := map[[2]string]*meta.Meta{}
		for _, x := range ask("register") {
			p := x.([]any)
			var mm *meta.Meta
			if o, ok := p[2].(canon.Obj); ok {
				mm = startRunReg(o)
			}
			m[[2]string{p[0].(string), p[1].(string)}] = mm
		}
		facts.Register = func(kind, name string) *meta.Meta { return m[[2]string{kind, name}] }
	}
	if startRunGet(f, "set_events") == "$функция" {
		m := map[[2]string]bool{}
		for _, x := range ask("set_events") {
			p := x.([]any)
			m[[2]string{p[0].(string), p[1].(string)}] = p[2] == true
		}
		facts.SetEvents = func(kind, name string) bool { return m[[2]string{kind, name}] }
	}
	if as, ok := startRunGet(f, "assume").([]any); ok {
		facts.Assume = []rt.Assumption{}
		for _, x := range as {
			o := x.(canon.Obj)
			mod := startRunList(startRunGet(o, "module"))
			var k [3]string
			for i := range k {
				k[i], _ = mod[i].(string)
			}
			facts.Assume = append(facts.Assume, rt.Assumption{Module: k, Values: startRunDict(r, startRunGet(o, "values"))})
		}
	}
	a.Facts = facts
}

// startRunReg – метаданные регистра ответа facts["register"]: XML (load_meta) или {"$reg": ключи record_set}; нет
// periodicity – None ("\x00").
func startRunReg(o canon.Obj) *meta.Meta {
	reg, ok := startRunGet(o, "$reg").(canon.Obj)
	if !ok {
		return startRunMeta(o).Meta
	}
	s := func(k string) string {
		v, ok := reg.Get(k)
		if !ok || v == nil {
			return "\x00"
		}
		return v.(string)
	}
	m := &meta.Meta{Name: meta.NoName, Attrs: py.NewDict[string, *meta.Attr](), Periodicity: s("periodicity"),
		WriteMode: s("write_mode"), RegisterType: s("register_type")}
	if n, ok := startRunGet(reg, "name").(string); ok {
		m.Name = n
	}
	if at, ok := startRunGet(reg, "attrs").(canon.Obj); ok {
		for _, kv := range at {
			x := kv.V.(canon.Obj)
			role, _ := startRunGet(x, "role").(string)
			m.Attrs.Set(kv.K, &meta.Attr{Role: role, Types: startRunStrs(startRunGet(x, "types"))})
		}
	}
	return m
}
