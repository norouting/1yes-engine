// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package base

import (
	"bytes"
	"fmt"
	"math/big"
	"os"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Эталоны – от самого Python: conform/py/gen_base_cases.py → testdata/base. Кодек значений – как enc/dec генератора.

func loadRows(t *testing.T, name string) []canon.Obj {
	t.Helper()
	b, err := os.ReadFile("../../../testdata/base/" + name)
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

func get(o canon.Obj, k string) any { v, _ := o.Get(k); return v }

func getS(o canon.Obj, k string) string { s, _ := get(o, k).(string); return s }

func getB(o canon.Obj, k string) bool { b, _ := get(o, k).(bool); return b }

func getL(o canon.Obj, k string) []any { l, _ := get(o, k).([]any); return l }

// ---------- прогон ----------

// root – путь верхнего уровня, как root() генератора.
func root(rt *Rt) *State {
	tok := rt.NextTok()
	st := rt.NewState([]*Vars{rt.NewVars(nil)}, rt.NewVars(nil), nil, rt.NewVars(nil), nil, map[int64]*Body{},
		map[int64]*Body{}, NewLog(nil, nil, tok), tok)
	rt.Tok = tok
	return st
}

func newRt(row canon.Obj) *Rt {
	rt := NewRt()
	for _, m := range getL(row, "mech") {
		rt.Mech.Set(m.(string), true)
	}
	rt.Optimistic = getB(row, "optimistic")
	return rt
}

var crashes []string

// run – {"ok": f()} или {"error": [тип, текст]}, как run() генератора; паника Go – {"$crash": текст}.
func run(f func() any) (res canon.Obj) {
	defer func() {
		if r := recover(); r != nil {
			res = canon.O("$crash", fmt.Sprint(r))
			crashes = append(crashes, fmt.Sprintf("%v\n%s", r, debug.Stack()))
		}
	}()
	var out any
	if err := CatchAny(func() { out = f() }); err != nil {
		return canon.O("error", []any{err.PyType(), err.Error()})
	}
	return canon.O("ok", out)
}

type checker struct {
	t     *testing.T
	name  string
	n, ok int
}

func (c *checker) check(i int, row canon.Obj, got, want any) {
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
		in := canon.O()
		for _, kv := range row {
			if kv.K != "want" {
				in = append(in, kv)
			}
		}
		s := string(canon.Encode(in))
		if len(s) > 400 {
			s = s[:400] + "..."
		}
		c.t.Errorf("%s #%d %s\n  %s\n  go: %s\n  py: %s", c.name, i, s, p, a, b)
	}
}

func (c *checker) done() {
	for i, s := range crashes {
		if i < 3 {
			c.t.Logf("паника Go: %s", s)
		}
	}
	crashes = nil
	c.t.Logf("%s: %d случаев, расхождений %d", c.name, c.n, c.n-c.ok)
}

// ---------- функции платформы ----------

// stubEng – заглушка исполнителя, как Eng генератора.
type stubEng struct {
	rt                                      *Rt
	track, written, messages, journal, smpl bool
	live                                    bool
	date                                    Value
	hasDate, hasLang                        bool
	lang                                    string
	log                                     []any
}

func newStub(rt *Rt, cfg canon.Obj) *stubEng {
	e := &stubEng{rt: rt, track: getB(cfg, "track"), written: getB(cfg, "written"), messages: getB(cfg, "messages"),
		journal: getB(cfg, "journal"), smpl: getB(cfg, "sample"), live: getB(cfg, "base_live")}
	if d, ok := cfg.Get("session_date"); ok {
		e.date, e.hasDate = rt.Undump(d), true
	}
	if l, ok := cfg.Get("language"); ok {
		e.lang, e.hasLang = l.(string), true
	}
	return e
}

func (e *stubEng) Rt() *Rt { return e.rt }
func (e *stubEng) ToStr(v Value, st *State) Value {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return ""
	case bool:
		if x {
			return "Да"
		}
		return "Нет"
	case int64:
		return strconv.FormatInt(x, 10)
	case *big.Int:
		return x.String()
	}
	return U
}
func (e *stubEng) TypeOf(v Value, st *State) Value         { return Tuple{"ТипЗнч", v} }
func (e *stubEng) Right(key, text string, def Value) Value { return Tuple{"right", key, text, def} }
func (e *stubEng) FoValue(name string) Value {
	if py.Len(name)%5 == 0 {
		return U
	}
	return py.Len(name)%2 == 0
}
func (e *stubEng) BaseLive() bool    { return e.live }
func (e *stubEng) FoLog(name string) { e.log = append(e.log, []any{"fo_log", name}) }
func (e *stubEng) Journal() bool     { return e.journal }
func (e *stubEng) Seen(kind, key, name string, on Value) {
	e.log = append(e.log, []any{"seen", kind, key, name, Dump(on, nil)})
}
func (e *stubEng) Track() bool                                   { return e.track }
func (e *stubEng) Sample() bool                                  { return e.hasLang || e.smpl }
func (e *stubEng) SampleLanguage() string                        { return e.lang }
func (e *stubEng) Predef(name string) Value                      { return Tuple{"predef", name} }
func (e *stubEng) FillProps(v []Value, st *State) Value          { return Tuple{"fill", int64(len(v))} }
func (e *stubEng) FromFormAttr(v Value, st *State) Value         { return Tuple{"ffa", v} }
func (e *stubEng) Evaluate(v Value, st *State) Value             { return Tuple{"eval", v} }
func (e *stubEng) ToFormAttr(v Value, n string, st *State) Value { return Tuple{"tfa", v, n} }
func (e *stubEng) UnknownCall(a []bsl.Expr, st *State) Value     { return Tuple{"unknown_call"} }
func (e *stubEng) SessionDate() (Value, bool)                    { return e.date, e.hasDate }
func (e *stubEng) Written() bool                                 { return e.written }
func (e *stubEng) SafeMode(st *State) Value                      { return Tuple{"safe"} }
func (e *stubEng) SetSafeMode(v Value, st *State) Value          { return Tuple{"setsafe", v} }
func (e *stubEng) Messages() bool                                { return e.messages }
func (e *stubEng) ExclusiveMode(st *State) Value                 { return Tuple{"excl"} }
func (e *stubEng) SetExclusiveMode(v Value, st *State) Value     { return Tuple{"setexcl", v} }
func (e *stubEng) SessionFn(key string) Value                    { return Tuple{"sess", key} }
func (e *stubEng) Tries() int                                    { return 0 }
func (e *stubEng) QAttr(ref Value, key string, base bool) Value {
	panic("QAttr: заглушке не нужен")
}

func TestBuiltinsAsPython(t *testing.T) {
	c := &checker{t: t, name: "builtins"}
	for i, row := range loadRows(t, "builtins.json") {
		rt := newRt(row)
		st := root(rt)
		args := rt.undumpList(getL(row, "args"))
		cfg, _ := get(row, "eng").(canon.Obj)
		e := newStub(rt, cfg)
		f, ok := Builtins[getS(row, "fn")]
		res := canon.O("$missing", getS(row, "fn"))
		if ok {
			res = run(func() any { return Dump(f(e, args, nil, st), st) })
		}
		got := canon.O("want", res)
		if len(e.log) > 0 {
			got = append(got, canon.KV{K: "log", V: e.log})
		}
		want := canon.O("want", get(row, "want"))
		if l, ok := row.Get("log"); ok {
			want = append(want, canon.KV{K: "log", V: l})
		}
		c.check(i, row, got, want)
	}
	c.done()
}

// ---------- значения ----------

func strsOf(v Value) []string {
	var out []string
	for _, x := range v.(Tuple) {
		out = append(out, x.(string))
	}
	return out
}

func noneIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// strs – []string → []any (список строк для сверки с JSON).
func strs(xs []string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

func sortedKeys(m map[string]bool) []any {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	out := make([]any, len(ks))
	for i, k := range ks {
		out[i] = k
	}
	return out
}

func sortBy(xs []Value, key func(Value) QSortKey) []Value {
	out := slices.Clone(xs)
	sort.SliceStable(out, func(i, j int) bool { return key(out[i]).Less(key(out[j])) })
	return out
}

func valueOp(rt *Rt, st *State, op string, v []Value, raw []any) any {
	a := func(i int) Value { return v[i] }
	switch op {
	case "eq":
		return Eq(a(0), a(1))
	case "key":
		return KeyOf(a(0)) == KeyOf(a(1))
	case "eq1c":
		return rt.Eq1C(a(0), a(1))
	case "truth":
		return Truth(a(0))
	case "kind":
		return Kind(a(0))
	case "filled":
		return rt.Filled(a(0), st)
	case "jv":
		return rt.Jv(a(0), a(1))
	case "jv_strict":
		return rt.JvStrict(a(0), a(1))
	case "add":
		return Add(a(0), a(1))
	case "sub":
		return Sub(a(0), a(1))
	case "mul":
		return Mul(a(0), a(1))
	case "div":
		return TrueDiv(a(0), a(1))
	case "floordiv":
		return FloorDiv(a(0), a(1))
	case "mod":
		return Mod(a(0), a(1))
	case "pow":
		return Pow(a(0), a(1))
	case "neg":
		return Neg(a(0))
	case "abs":
		return Abs(a(0))
	case "lt":
		return Lt(a(0), a(1))
	case "norm":
		return Norm(a(0))
	case "src_of":
		return srcList(SrcOf(a(0)))
	case "type_name":
		return TypeName(a(0).(string))
	case "nstr":
		return Nstr(a(0).(string))
	case "query_columns":
		cols := QueryColumns(a(0))
		if cols == nil {
			return nil
		}
		return cols
	case "predefined":
		return Predefined(a(0).(string))
	case "implicit_str":
		if s, ok := ImplicitStr(a(0)); ok {
			return s
		}
		return nil
	case "as_bool":
		return AsBool(a(0))
	case "xml_canon":
		if s, ok := XmlCanon(rt, a(0), st, nil); ok {
			return s
		}
		return nil
	case "repeatable":
		return Repeatable(a(0))
	case "reuse_key":
		if k := ReuseKey(a(0)); k != nil {
			return k.(reuseKey).kind
		}
		return nil
	case "reuse_eq":
		k := ReuseKey(a(0))
		return k != nil && k == ReuseKey(a(1))
	case "q_key":
		return QKey(a(0)) == QKey(a(1))
	case "round":
		return Round(a(0), a(1))
	case "words_ru":
		return WordsRu(a(0), a(1).(string))
	case "plural":
		return Plural(a(0), strsOf(a(1)))
	case "plural_cat":
		return noneIfEmpty(PluralCat(a(0).(string), a(1), a(2).(bool), a(3).(bool)))
	case "filled_value":
		return FilledValue(strsOf(a(0)))
	case "empty_value":
		return EmptyValue(strsOf(a(0)))
	case "src_key":
		var qual [][2]string
		if len(v) > 4 {
			for _, q := range v[4].(Tuple) {
				p := q.(Tuple)
				qual = append(qual, [2]string{p[0].(string), p[1].(string)})
			}
		}
		return SrcKey(a(0).(string), a(1).(string), a(2).(string), a(3).(string), qual)
	case "src_canon":
		return SrcCanon(a(0).(string))
	case "loose":
		return Loose(raw[0])
	case "json_value":
		return rt.JsonValue(raw[0])
	case "known_key":
		return KnownKey(a(0))
	case "group_key":
		return GroupKey(a(0))
	case "unknown":
		return Unknown(a(0))
	case "q_blank":
		return QBlank(a(0))
	case "local_calls":
		return sortedKeys(LocalCalls(a(0).(string)))
	case "bound":
		return DateOf(Bound(a(0).(string), Pydt(a(1).(*Date)), a(2).(bool)))
	case "q_bound":
		return DateOf(QBound(a(0).(string), Pydt(a(1).(*Date)), a(2).(bool)))
	case "shift":
		return DateOf(Shift(a(0).(string), Pydt(a(1).(*Date)), IntIdx(a(2))))
	case "date_plus":
		return DatePlus(a(0).(*Date), a(1))
	case "date_secs":
		return DateSecs(a(0).(*Date))
	case "day_spread":
		n := 0
		if a(2) != nil {
			n = IntIdx(a(2))
		}
		lo, _ := a(0).(*Date)
		ds := DaySpread(lo, a(1), n)
		out := make([]Value, len(ds))
		for i, d := range ds {
			out[i] = d
		}
		return out
	case "period_dates":
		b, e, ok := PeriodDates(a(0).(string), a(1))
		if !ok {
			return nil
		}
		return Tuple{b, e}
	case "typedesc":
		return rt.Typedesc(v, st)
	case "default":
		return rt.Default(a(0))
	case "q_sort":
		return sortBy(v, QSortKeyOf)
	case "dc_sort":
		return sortBy(v, DcSortKey)
	case "format":
		return Format(v)
	case "td_attr":
		var length *int
		if a(2) != nil {
			n := int(a(2).(int64))
			length = &n
		}
		return TdAttr(strsOf(a(0)), a(1).(bool), length)
	}
	panic("неизвестная операция " + op)
}

func TestValuesAsPython(t *testing.T) {
	c := &checker{t: t, name: "values"}
	for i, row := range loadRows(t, "values.json") {
		rt := newRt(row)
		st := root(rt)
		raw := getL(row, "args")
		op := getS(row, "op")
		var args []Value
		if op != "json_value" && op != "loose" {
			args = rt.undumpList(raw)
		}
		got := canon.O("want", run(func() any { return Dump(valueOp(rt, st, op, args, raw), st) }))
		if _, ok := row.Get("mix"); ok {
			got = append(got, canon.KV{K: "mix", V: canon.O("pick", rt.Mix.Pick, "fill", rt.Mix.Fill, "else",
				rt.Mix.Else)})
		}
		want := canon.O("want", get(row, "want"))
		if m, ok := row.Get("mix"); ok {
			want = append(want, canon.KV{K: "mix", V: m})
		}
		c.check(i, row, got, want)
	}
	c.done()
}

// ---------- пути ----------

// joinPaths – слияние путей, как join_paths генератора (Engine.join_paths без свойств элементов).
func joinPaths(rt *Rt, a, b *State) *State {
	tok := rt.NextTok()
	m := rt.NewMerge(a, b, tok)
	lay, loc, log := rt.JoinBodies(a, b, tok, m.Top)
	frames := make([]*Vars, 0, a.NFrames())
	for i := 0; i < a.NFrames() && i < b.NFrames(); i++ {
		x, y := a.FrameAt(i), b.FrameAt(i)
		if x == y && x.Own != a.Tok && x.Own != b.Tok {
			frames = append(frames, x)
		} else {
			frames = append(frames, rt.Jd(x, y, nil, m.Top, tok))
		}
	}
	return rt.NewState(frames, rt.Jd(a.Mod, b.Mod, nil, m.Top, tok), a.Items, rt.Jd(a.Obj, b.Obj, U, m.Top, tok),
		m.Top(a.Ret, b.Ret), lay, loc, log, tok)
}

func sortedUIDs[T any](m map[int64]T) []any {
	ks := make([]int64, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	out := make([]any, len(ks))
	for i, k := range ks {
		out[i] = k
	}
	return out
}

func dumpState(st *State, names []string, colls map[string]*Coll) canon.Obj {
	x := NewDumper(st)
	vars := func(d *Vars) canon.Obj {
		kv := []any{}
		for k, v := range d.All() {
			kv = append(kv, []any{k, x.Value(v)})
		}
		return canon.O("gen", d.Gen, "own", d.Own, "d", kv)
	}
	chain := []any{}
	for l := st.Log; l != nil; l = l.Prev {
		u := slices.Clone(l.UIDs)
		slices.Sort(u)
		us := make([]any, len(u))
		for i, x := range u {
			us[i] = x
		}
		chain = append(chain, canon.O("n", int64(l.N), "tok", l.Tok, "uids", us))
	}
	frames := []any{}
	for i := range st.NFrames() {
		f := st.FrameAt(i)
		frames = append(frames, vars(f))
	}
	mod, obj := vars(st.Mod), vars(st.Obj)
	ret := x.Value(st.Ret)
	cs := []any{}
	for _, n := range names {
		cs = append(cs, []any{n, x.Value(colls[n])})
	}
	return canon.O("tok", st.Tok, "frames", frames, "mod", mod, "obj", obj, "ret", ret, "colls", cs, "log", chain,
		"lay", sortedUIDs(st.Lay()), "loc", sortedUIDs(st.Loc()))
}

func scenario(t *testing.T, row canon.Obj) canon.Obj {
	rt := newRt(row)
	states := map[string]*State{"s": root(rt)}
	colls := map[string]*Coll{}
	var names []string
	dumps := []any{}
	val := func(j any) Value {
		if s, ok := j.(string); ok {
			if c, ok := colls[s]; ok {
				return c
			}
		}
		return rt.Undump(j)
	}
	dict := func(st *State, which string) *Vars {
		switch which {
		case "frame":
			return st.Frame()
		case "mod":
			return st.Mod
		case "obj":
			return st.Obj
		}
		panic(which)
	}
	do := func(step []any) {
		op := step[0].(string)
		a := step[1:]
		s := func(i int) string { return a[i].(string) }
		switch op {
		case "new":
			var c *Coll
			if len(a) > 2 {
				c = rt.Undump(a[2]).(*Coll)
			} else {
				c = rt.NewColl(s(1), nil, 0, false)
			}
			if _, ok := colls[s(0)]; !ok {
				names = append(names, s(0))
			}
			colls[s(0)] = c
		case "fork":
			states[s(0)] = states[s(1)].Fork()
		case "run":
			rt.Tok = states[s(0)].Tok
		case "prop":
			b := states[s(0)].W(colls[s(1)])
			b.P().Set(py.Lower(s(2)), E(s(2), val(a[3])))
		case "add":
			b := states[s(0)].W(colls[s(1)])
			b.L().Append(val(a[2]))
		case "mput":
			b := states[s(0)].W(colls[s(1)])
			k := rt.Undump(a[2])
			b.M().Set(k, rt.Undump(a[3]))
		case "del":
			b := states[s(0)].W(colls[s(1)])
			b.P().Delete(py.Lower(s(2)))
		case "partial":
			b := states[s(0)].W(colls[s(1)])
			b.Partial = Bool8(a[2].(bool))
		case "put":
			st := states[s(0)]
			st.Put(dict(st, s(1)), s(2), val(a[3]))
		case "drop":
			st := states[s(0)]
			st.Drop(dict(st, s(1)), s(2))
		case "push":
			states[s(0)].Push(nil)
		case "pop":
			states[s(0)].Pop()
		case "ret":
			states[s(0)].Ret = val(a[1])
		case "join":
			states[s(0)] = joinPaths(rt, states[s(1)], states[s(2)])
		case "become":
			states[s(0)].Become(states[s(1)])
		case "epoch":
			rt.SplitEpoch(a[0].(int64), a[1].(int64), a[2].(int64))
		case "dump":
			dumps = append(dumps, dumpState(states[s(0)], names, colls))
		default:
			t.Fatalf("неизвестный шаг %q", op)
		}
	}
	res := run(func() any {
		for _, st := range getL(row, "steps") {
			do(st.([]any))
		}
		return dumps
	})
	if e, ok := res.Get("error"); ok {
		res = canon.O("error", e, "partial", dumps)
	}
	return canon.O("want", res, "copied", rt.Copied, "wm", []any{rt.WM[0], rt.WM[1]}, "mix",
		canon.O("pick", rt.Mix.Pick, "fill", rt.Mix.Fill, "else", rt.Mix.Else))
}

func TestStateAsPython(t *testing.T) {
	c := &checker{t: t, name: "state"}
	for i, row := range loadRows(t, "state.json") {
		got := scenario(t, row)
		want := canon.O("want", get(row, "want"), "copied", get(row, "copied"), "wm", get(row, "wm"), "mix",
			get(row, "mix"))
		c.check(i, canon.O("name", get(row, "name")), got, want)
	}
	c.done()
}

// ---------- ModuleCtx ----------

func TestModuleCtxAsPython(t *testing.T) {
	c := &checker{t: t, name: "module"}
	keys := []string{"приоткрытии", "насервере", "безконтекста", "общая", "бездирективы", "нетакой",
		"расш_приоткрытии", "кл", "св", "без", "кл2", "а", "б", "передзаписью", "ф", "нет", "я", "г", "ю", "ё"}
	procKeys := []string{"приоткрытии", "насервере", "безконтекста", "общая", "бездирективы", "нет"}
	for i, row := range loadRows(t, "module.json") {
		var texts []ModuleText
		for _, x := range getL(row, "texts") {
			p := x.([]any)
			texts = append(texts, ModuleText{p[0].(string), p[1].(string)})
		}
		got := run(func() any {
			ctx := NewModuleCtx(getS(row, "kind"), getS(row, "name"), texts, getS(row, "type"), false)
			pname := func(p *bsl.Proc) any {
				if p == nil {
					return nil
				}
				return []any{p.Name, p.Key, p.Origin}
			}
			procs := []any{}
			for k, p := range ctx.Procs.All() {
				procs = append(procs, []any{k, pname(p), p.Export()})
			}
			chain := []any{}
			for k, layers := range ctx.Chain.All() {
				ls := []any{}
				for _, ch := range layers {
					before, after := []any{}, []any{}
					for _, p := range ch.Before {
						before = append(before, pname(p))
					}
					for _, p := range ch.After {
						after = append(after, pname(p))
					}
					ls = append(ls, canon.O("ext", ch.Ext, "before", before, "after", after, "instead", pname(ch.Instead),
						"change", pname(ch.Change)))
				}
				chain = append(chain, []any{k, ls})
			}
			q := []any{}
			for _, k := range keys {
				var v any
				if s, ok := ctx.Var(k); ok {
					v = s
				}
				hid := []any{}
				for _, pk := range procKeys {
					p, _ := ctx.Procs.Get(pk)
					hid = append(hid, ctx.VarHidden(k, p))
				}
				q = append(q, []any{k, ctx.Has(k, false), ctx.Has(k, true), v, hid})
			}
			dirs := make([]string, 0, len(ctx.VarDirs))
			for k := range ctx.VarDirs {
				dirs = append(dirs, k)
			}
			sort.Strings(dirs)
			vd := []any{}
			for _, k := range dirs {
				vd = append(vd, []any{k, ctx.VarDirs[k]})
			}
			return canon.O("kind", ctx.Kind, "name", ctx.Name, "type", ctx.Type, "procs", procs, "chain", chain,
				"vars", sortedKeys(set(ctx.Vars.Keys()...)), "decl", strs(ctx.Vars.Keys()), "var_dirs", vd, "q", q)
		})
		c.check(i, canon.O("name", get(row, "name")), canon.O("want", got), canon.O("want", get(row, "want")))
	}
	c.done()
}
