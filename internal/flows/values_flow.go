// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/values.py: Flow – вывод значений по исходникам ValIndex (impact): процедуры – по разбору ядра,
// результаты функций, содержимое коллекций и колонки запросов – по требованию, с памятью на прогон.
package flows

import (
	"errors"
	"math"
	"math/big"
	"reflect"
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// valSpent – запрос исчерпал valFuel вычислений (_Spent).
type valSpent struct{}

// valPyErr – исключение Python, которое вывод не ловит (IndexError пустого пакета запроса, KeyError TYPE_DIRS).
type valPyErr struct{ Type, Msg string }

func (e *valPyErr) Error() string  { return e.Type + ": " + e.Msg }
func (e *valPyErr) PyType() string { return e.Type }

func valIndexError() error { return &valPyErr{"IndexError", "list index out of range"} }

// valCtx – контекст вычисления (_Proc, аргументы): аргументы – значения параметров от вызывающего (has=false – None:
// параметры как есть, ("param", ...)); ck – ключ (путь, сторона, процедура, аргументы).
type valCtx struct {
	fp    *ValProc
	binds []*VSet // nil – аргумент пропущен (None)
	has   bool
	ck    string
	id    string // номер контекста записью num: в ключах memo вместо ck (ck – сотни байт на каждый ключ)
}

// valThr – {определение: значения} по порядку вставки (_through).
type valThr struct {
	keys []int
	vals []*VSet
}

func (t *valThr) find(d int) int {
	for i, k := range t.keys {
		if k == d {
			return i
		}
	}
	return -1
}

func (t *valThr) add(d int, v *VSet) {
	t.keys = append(t.keys, d)
	t.vals = append(t.vals, v)
}

func (t *valThr) truthy() bool {
	for _, v := range t.vals {
		if v.Len() > 0 {
			return true
		}
	}
	return false
}

func (t *valThr) eq(o *valThr) bool {
	if len(t.keys) != len(o.keys) {
		return false
	}
	for i, k := range t.keys {
		j := o.find(k)
		if j < 0 || !t.vals[i].Eq(o.vals[j]) {
			return false
		}
	}
	return true
}

// valFill – ЗаполнитьЗначенияСвойств строки коллекции: (контекст, выражение источника, определения).
type valFill struct {
	ctx *valCtx
	e   bsl.Expr
	env *venv
}

// valHeapInfo – что в коллекции (_heap): элементы, ключи, поля (структура, соответствие), колонки строк, заполнения
// строк, тексты запроса; open – коллекция уходила туда, где её могли поменять: содержимое неполное.
type valHeapInfo struct {
	elems, keys  *vacc
	fields, cols *py.Dict[string, *vacc]
	fills        []valFill
	texts        map[string]bool
	open         bool
}

func newHeapInfo() *valHeapInfo {
	return &valHeapInfo{elems: &vacc{}, keys: &vacc{}, fields: py.NewDict[string, *vacc](),
		cols: py.NewDict[string, *vacc](), texts: map[string]bool{}}
}

func heapAcc(d *py.Dict[string, *vacc], k string) *vacc {
	if a, ok := d.Get(k); ok {
		return a
	}
	a := &vacc{}
	d.Set(k, a)
	return a
}

func (h *valHeapInfo) truthy() bool {
	return h.elems.len() > 0 || h.keys.len() > 0 || h.fields.Len() > 0 || h.cols.Len() > 0 || len(h.fills) > 0 ||
		len(h.texts) > 0 || h.open
}

func accEq(a, b *vacc) bool {
	if a.len() != b.len() {
		return false
	}
	for _, v := range a.items {
		if !b.has(v) {
			return false
		}
	}
	return true
}

func accDictEq(a, b *py.Dict[string, *vacc]) bool {
	if a.Len() != b.Len() {
		return false
	}
	for k, x := range a.All() {
		y, ok := b.Get(k)
		if !ok || !accEq(x, y) {
			return false
		}
	}
	return true
}

func (h *valHeapInfo) eq(o *valHeapInfo) bool {
	if h == o {
		return true
	}
	if !accEq(h.elems, o.elems) || !accEq(h.keys, o.keys) || !accDictEq(h.fields, o.fields) ||
		!accDictEq(h.cols, o.cols) || len(h.fills) != len(o.fills) || len(h.texts) != len(o.texts) ||
		h.open != o.open {
		return false
	}
	for t := range h.texts {
		if !o.texts[t] {
			return false
		}
	}
	for i, x := range h.fills {
		y := o.fills[i]
		if x.ctx.ck != y.ctx.ck || !valExprEq(x.e, y.e) || !envEq(x.env, y.env) {
			return false
		}
	}
	return true
}

func valMemoTruthy(v any) bool {
	switch x := v.(type) {
	case *VSet:
		return x.Len() > 0
	case *valThr:
		return x.truthy()
	case []string:
		return len(x) > 0
	case *valHeapInfo:
		return x.truthy()
	}
	panic("valMemoTruthy")
}

func valMemoEq(a, b any) bool {
	switch x := a.(type) {
	case *VSet:
		return x.Eq(b.(*VSet))
	case *valThr:
		return x.eq(b.(*valThr))
	case []string:
		return slices.Equal(x, b.([]string))
	case *valHeapInfo:
		return x.eq(b.(*valHeapInfo))
	}
	panic("valMemoEq")
}

// valWiden – _widen: значение цикла зависимостей, которое всё ещё меняется: из нового – только конечное, прочее –
// «неизвестно»; коллекция – прежнее содержимое, неполное.
func valWiden(old, nw any) any {
	switch x := nw.(type) {
	case *valHeapInfo:
		base := x
		if old != nil {
			base = old.(*valHeapInfo)
		}
		c := *base
		c.open = true
		return &c
	case *valThr:
		var o *valThr
		if old != nil {
			o = old.(*valThr)
		}
		out := &valThr{}
		for i, d := range x.keys {
			var ov any
			if o != nil {
				if j := o.find(d); j >= 0 {
					ov = o.vals[j]
				}
			}
			out.add(d, valWiden(ov, x.vals[i]).(*VSet))
		}
		return out
	case *VSet:
		o := ValNONE
		if old != nil {
			o = old.(*VSet)
		}
		extra := x.Minus(o)
		keep := extra.Filter(func(v *Val) bool { return valBounded[v.Tag] })
		out := o.Union(keep)
		if keep.Len() < extra.Len() {
			out = out.Union(ValUNK)
		}
		return out
	}
	return nw
}

type valFrame struct {
	key string
	low int
}

type valFresh struct {
	got   any
	at    int
	owner string
}

type valAlloc struct {
	ctx *valCtx
	e   bsl.Expr
	env *venv
}

// valMine – frozenset имён переменных.
type valMine struct {
	has map[string]bool
	key string
}

func valMineOf(names ...string) *valMine {
	m := &valMine{has: map[string]bool{}}
	for _, n := range names {
		m.has[n] = true
	}
	m.key = valMineKey(m.has)
	return m
}

func valMineKey(has map[string]bool) string {
	ks := make([]string, 0, len(has))
	for k := range has {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return strings.Join(ks, "\x00")
}

type valPK struct {
	fp  *ValProc
	key string
}

type valEsc struct {
	i    int
	call *bsl.F
	js   []int
}

// ValFlow – Flow: вывод значений с памятью на прогон; не для параллельных вызовов.
type ValFlow struct {
	ix       ValIndex
	affected [][2]string
	procs    map[[3]string]*ValProc
	cache    map[string]any // def, stmt, ret, col, heap, thr, chk (_defs, _stmts, ...): ключ – с меткой вида
	kb       venc           // ключ stmtValue: поиск в cache – без строки ключа
	allocs   map[string]valAlloc
	building map[string]*valHeapInfo
	queries  map[string]*vqQuery
	qcols    map[valQCol]*VSet
	strs     map[valStrKey]*Val
	names    map[Typ]string
	commons  map[string]string
	forms    map[string]map[valFormKey][]string
	ctxs     map[string]*valCtx
	plans    map[valPK][]int
	movers   map[valPK]*valMine
	moversOK map[valPK]bool
	aliasesM map[valPK]*valMine
	escs     map[valPK][]valEsc
	// считаются сейчас: [ключ, нижняя граница], ключ → место в стеке
	stack    []valFrame
	open     map[string]int
	openRets int
	// цикл зависимостей: значения участников прошлого прохода, этого прохода, участники по порядку, читанные во время
	// счёта, счётчик перемен
	prov    map[string]any
	fresh   map[string]valFresh
	members []string
	cyc     map[string]bool
	changes int
	pass    int
	fuel    int
	fuelOn  bool
	fuelMax int // FUEL (тесты Python меняют его между запросами)
}

// NewValFlow – values.Flow(ix, affected): affected – (вид, Имя) объектов правки.
func NewValFlow(ix ValIndex, affected [][2]string) *ValFlow {
	return &ValFlow{ix: ix, affected: affected, procs: map[[3]string]*ValProc{}, cache: map[string]any{},
		allocs: map[string]valAlloc{}, building: map[string]*valHeapInfo{}, queries: map[string]*vqQuery{},
		qcols: map[valQCol]*VSet{}, strs: map[valStrKey]*Val{}, names: map[Typ]string{}, commons: map[string]string{},
		forms: map[string]map[valFormKey][]string{}, ctxs: map[string]*valCtx{}, plans: map[valPK][]int{},
		movers: map[valPK]*valMine{}, moversOK: map[valPK]bool{}, aliasesM: map[valPK]*valMine{},
		escs: map[valPK][]valEsc{}, open: map[string]int{}, prov: map[string]any{}, fresh: map[string]valFresh{},
		cyc: map[string]bool{}, fuelMax: valFuel}
}

func (f *ValFlow) ctxOf(fp *ValProc, binds []*VSet, has bool) *valCtx {
	b := make(venc, 0, 64).open().str(fp.Path).str(fp.Side).str(fp.Key)
	if !has {
		b = b.none()
	} else {
		b = b.open()
		for _, s := range binds {
			if s == nil {
				b = b.none()
			} else {
				b = b.raw(s.Key())
			}
		}
		b = b.end()
	}
	ck := string(b.end())
	if c, ok := f.ctxs[ck]; ok {
		return c
	}
	c := &valCtx{fp, binds, has, ck, string(venc(nil).num(len(f.ctxs)))}
	f.ctxs[ck] = c
	return c
}

// ---------- память с циклами зависимостей ----------

func (f *ValFlow) touch(at int) {
	top := &f.stack[len(f.stack)-1]
	top.low = min(top.low, at)
}

func (f *ValFlow) lowOf(at int, owner string) int {
	for !(at < len(f.stack) && f.stack[at].key == owner) {
		fr, ok := f.fresh[owner]
		if !ok {
			return 0
		}
		at, owner = fr.at, fr.owner
	}
	return at
}

func valGaveUp(key string) (any, bool) {
	switch key[0] {
	case 'd', 's', 'r', 'c':
		return ValUNK, true
	case 'h':
		h := newHeapInfo()
		h.open = true
		return h, true
	}
	return nil, false
}

// memo – _memo: значение по ключу с памятью на прогон. Цикл зависимостей (ключ читают, пока он считается) –
// проходами: читающим – значение прошлого прохода (в первом – start()), внутри прохода участник считается один раз;
// корень цикла повторяет проход, пока прочитанные так значения не перестанут меняться. С прохода valWidenFrom
// меняющееся – valWiden; не сошлось за valPasses – к значениям добавляется «неизвестно».
func (f *ValFlow) memo(key string, compute func() any, start func() any) any {
	if got, ok := f.cache[key]; ok {
		return got
	}
	if at, ok := f.open[key]; ok {
		f.touch(at)
		f.cyc[key] = true
		if p, ok := f.prov[key]; ok {
			return p
		}
		return start()
	}
	if fr, ok := f.fresh[key]; ok {
		f.touch(f.lowOf(fr.at, fr.owner))
		return fr.got
	}
	if f.fuelOn {
		f.fuel--
		if f.fuel < 0 {
			panic(valSpent{})
		}
	}
	spare, spareOn := f.fuel, f.fuelOn
	pos, changes, outer := len(f.stack), f.changes, f.pass
	f.open[key] = pos
	if key[0] == 'r' {
		f.openRets++
	}
	f.stack = append(f.stack, valFrame{key, pos})
	mark, seen := len(f.members), map[string]bool{key: true}
	got, low, stable := f.memoPasses(key, compute, pos, mark, seen, spare, spareOn, outer)
	f.memoFinally(key, outer)
	if low < pos { // участник чужого цикла: окончательное – у его корня
		top := &f.stack[len(f.stack)-1]
		top.low = min(top.low, low)
		f.fresh[key] = valFresh{got, low, f.stack[low].key}
		f.members = append(f.members, key)
		return got
	}
	for _, k := range f.members[mark:] {
		v := f.fresh[k].got
		delete(f.fresh, k)
		if s, ok := v.(*VSet); ok && !stable {
			v = s.Union(ValUNK)
		}
		f.cache[k] = v
		seen[k] = true
	}
	f.members = f.members[:mark]
	for k := range seen {
		delete(f.prov, k)
		delete(f.cyc, k)
	}
	f.changes = changes // перемены цикла – внутри него
	if s, ok := got.(*VSet); ok && !stable {
		got = s.Union(ValUNK)
	}
	f.cache[key] = got
	return got
}

func (f *ValFlow) memoFinally(key string, outer int) {
	f.stack = f.stack[:len(f.stack)-1]
	delete(f.open, key)
	if key[0] == 'r' {
		f.openRets--
	}
	f.pass = outer
}

func (f *ValFlow) memoPasses(key string, compute func() any, pos, mark int, seen map[string]bool, spare int,
	spareOn bool, outer int) (got any, low int, stable bool) {
	done := false
	defer func() {
		if done {
			return
		}
		r := recover()
		// сбой (FUEL, ошибка исходников) – недосчитанное не остаётся
		for _, k := range f.members[mark:] {
			seen[k] = true
			delete(f.fresh, k)
		}
		f.members = f.members[:mark]
		for k := range seen {
			delete(f.prov, k)
			delete(f.cyc, k)
		}
		// не уложилось и в половину FUEL – «неизвестно» на прогон: другие запросы эту работу не повторяют
		if _, ok := r.(valSpent); ok && spareOn && spare >= f.fuelMax/2 {
			if g, ok := valGaveUp(key); ok {
				f.cache[key] = g
			}
		}
		f.memoFinally(key, outer)
		panic(r)
	}()
	stable = true
	n := 0
	for ; n < valPasses; n++ {
		if n > 0 { // ещё проход: участники – заново, с прочитанными значениями прошлого
			for _, k := range f.members[mark:] {
				seen[k] = true
				delete(f.fresh, k)
			}
			f.members = f.members[:mark]
			f.stack[len(f.stack)-1].low = pos
			f.pass = n
		}
		before := f.changes
		got = compute()
		low = f.stack[len(f.stack)-1].low
		if f.cyc[key] {
			delete(f.cyc, key)
			// читали значение прошлого прохода, в первом – пустое или наполняемое (его часть)
			old, had := f.prov[key]
			var differ bool
			if had {
				differ = !valMemoEq(old, got)
			} else {
				differ = valMemoTruthy(got)
			}
			if differ {
				if f.pass >= valWidenFrom {
					got = valWiden(old, got)
				}
				if !had || !valMemoEq(old, got) {
					f.changes++
				}
			}
			f.prov[key] = got
		}
		if low < pos || f.changes == before {
			break
		}
	}
	if n == valPasses {
		stable = false
	}
	done = true
	return got, low, stable
}

// ---------- процедуры ----------

// Proc – процедура name модуля path → *ValProc | nil (нет такой, не разбирается).
func (f *ValFlow) Proc(path, side, name string) (p *ValProc, err error) {
	defer valCatch(&err)
	return f.proc(path, side, name), nil
}

func (f *ValFlow) proc(path, side, name string) *ValProc {
	k := [3]string{path, side, py.Lower(name)}
	if p, ok := f.procs[k]; ok {
		return p
	}
	f.procs[k] = nil
	text := ""
	if path != "" {
		text = f.ix.Text(path, side)
	}
	if text == "" {
		return nil
	}
	mod := bsl.ModuleOf(text, path, false)
	bp := mod.Proc(k[2])
	if bp == nil {
		return nil
	}
	p, err := newValProc(path, side, bp, mod)
	if err != nil {
		var be *bsl.Error
		if errors.As(err, &be) {
			return nil
		}
		panic(valFail{err})
	}
	f.procs[k] = p
	return p
}

// ValCall – вызов в операторе процедуры: (номер оператора, строка, вызов).
type ValCall struct {
	I, Line int
	Call    *bsl.F
}

// Calls – вызовы в операторах процедуры по порядку.
func (f *ValFlow) Calls(fp *ValProc) []ValCall {
	if !fp.callsOK {
		for i, st := range fp.Stmts {
			for _, o := range valOwn(st.S) {
				for _, c := range valCallsIn(o.e, nil) {
					fp.calls = append(fp.calls, ValCall{i, o.line, c})
				}
			}
		}
		fp.callsOK = true
	}
	return fp.calls
}

func valCalleeName(c *bsl.F) (string, bool) {
	switch x := c.Fn.(type) {
	case *bsl.N:
		return x.Key, true
	case *bsl.M:
		return x.Key, true
	}
	return "", false
}

// CallAt – вызов процедуры name в операторе, который начинается не ниже строки line (последний такой) → (номер
// оператора, вызов); ok=false – нет.
func (f *ValFlow) CallAt(fp *ValProc, line int, name string) (int, *bsl.F, bool) {
	name = py.Lower(name)
	best, bestLn := -1, 0
	var bestCall *bsl.F
	for _, c := range f.Calls(fp) {
		n, ok := valCalleeName(c.Call)
		if ok && n == name && c.Line <= line && (best < 0 || c.Line > bestLn) {
			best, bestLn, bestCall = c.I, c.Line, c.Call
		}
	}
	return best, bestCall, best >= 0
}

// ---------- значения в процедуре, с которой начали ----------

// ValReach – определение переменной: Kind – "set" (присваивание, Expr – правая часть), "each" (переменная цикла, Expr –
// коллекция), "for" (счётчик), "param", "init" (значение на входе), "?" (вывод не досчитан); Line – строка оператора
// (HasLine=false – None).
type ValReach struct {
	Kind    string
	Expr    bsl.Expr
	Vals    *VSet
	Line    int
	HasLine bool
}

// deep – запрос к выводу (_deep): FUEL вычислений на запрос, вложенный – в счёт внешнего; исчерпан – spent.
func (f *ValFlow) deep(run func()) (spent bool) {
	top := !f.fuelOn
	if top {
		f.fuelOn, f.fuel = true, f.fuelMax
		defer func() { f.fuelOn = false }()
	}
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(valSpent); !ok {
				panic(r)
			}
			spent = true
		}
	}()
	run()
	return false
}

// Reaching – определения переменной name на входе в оператор i, от ближнего.
func (f *ValFlow) Reaching(fp *ValProc, i int, name string) (out []ValReach, err error) {
	defer valCatch(&err)
	ctx, k := f.ctxOf(fp, nil, false), py.Lower(name)
	if f.deep(func() {
		got := f.through(ctx, k, name, envGet(fp.Stmts[i].Env, k))
		idx := make([]int, len(got.keys))
		for j := range idx {
			idx[j] = j
		}
		slices.SortFunc(idx, func(a, b int) int { return got.keys[b] - got.keys[a] })
		for _, j := range idx {
			d := got.keys[j]
			if d > valInit {
				s := fp.Stmts[d].S
				r := ValReach{Vals: got.vals[j], Line: s.Line(), HasLine: true}
				switch x := s.(type) {
				case *bsl.Set:
					r.Kind, r.Expr = "set", x.Value
				case *bsl.Each:
					r.Kind, r.Expr = "each", x.Coll
				case *bsl.For:
					r.Kind = "for"
				}
				out = append(out, r)
			} else {
				kind := "init"
				if slices.Contains(fp.Params, k) {
					kind = "param"
				}
				out = append(out, ValReach{Kind: kind, Vals: got.vals[j]})
			}
		}
	}) {
		out = []ValReach{{Kind: "?", Vals: ValUNK}}
	}
	return out, nil
}

// ValMember – свойство или метод: (ключ, имя).
type ValMember struct{ Key, Name string }

// Members – свойства и методы переменной name, к которым процедура обращается там, куда доходит её значение в
// операторе i (то же присваивание), по возрастанию.
func (f *ValFlow) Members(fp *ValProc, i int, name string) []ValMember {
	k := py.Lower(name)
	defs := valBases(fp.guards, envGet(fp.Stmts[i].Env, k))
	got := map[[2]string]bool{}
	for _, st := range fp.Stmts {
		if intsMeet(defs, valBases(fp.guards, envGet(st.Env, k))) {
			for _, o := range valOwn(st.S) {
				valMembersOf(o.e, k, got)
			}
		}
	}
	out := make([]ValMember, 0, len(got))
	for m := range got {
		out = append(out, ValMember{m[0], m[1]})
	}
	slices.SortFunc(out, func(a, b ValMember) int {
		if c := strings.Compare(a.Key, b.Key); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

type valUnder struct {
	d    int
	gids []int
}

// valUnderOf – _under: определения из-под проверок типа → (определение, проверки ветки) от ближнего; путей больше
// valPaths – определения без проверок.
func valUnderOf(fp *ValProc, defs []int, checks []int) []valUnder {
	if len(defs) == 1 && defs[0] >= valInit {
		return []valUnder{{defs[0], checks}}
	}
	var out []valUnder
	var walk func(defs, checks []int)
	walk = func(defs, checks []int) {
		for j := len(defs) - 1; j >= 0; j-- {
			if defs[j] >= valInit {
				out = append(out, valUnder{defs[j], checks})
			}
		}
		for _, d := range defs {
			if d < valInit && !slices.Contains(checks, d) { // по кругу цикла – уже на пути
				if len(out) > valPaths {
					return
				}
				walk(fp.guards[d].base, append(slices.Clip(checks), d))
			}
		}
	}
	walk(defs, checks)
	if len(out) <= valPaths {
		return out
	}
	bases := valBases(fp.guards, defs)
	out = out[:0]
	for j := len(bases) - 1; j >= 0; j-- {
		out = append(out, valUnder{bases[j], checks})
	}
	return out
}

func (f *ValFlow) through(ctx *valCtx, k, orig string, defs []int) *valThr {
	if len(defs) == 1 {
		x := defs[0]
		if x > valInit {
			return &valThr{[]int{x}, []*VSet{f.def(ctx, x)}}
		}
		if x == valInit {
			return &valThr{[]int{x}, []*VSet{f.init(ctx, k, orig)}}
		}
	}
	out := &valThr{}
	for _, x := range defs {
		var got *valThr
		if x >= valInit {
			got = f.through(ctx, k, orig, []int{x})
		} else {
			key := string(venc{'t'}.raw(ctx.id).str(k).num(x))
			got = f.memo(key, func() any { return f.guarded(ctx, k, orig, x) },
				func() any { return &valThr{} }).(*valThr)
		}
		for j, d := range got.keys {
			if i := out.find(d); i >= 0 {
				out.vals[i] = valCap(out.vals[i].Union(got.vals[j]))
			} else {
				out.add(d, got.vals[j])
			}
		}
	}
	return out
}

func (f *ValFlow) guarded(ctx *valCtx, k, orig string, g int) *valThr {
	chk := f.checks(ctx, []int{g})
	got := f.through(ctx, k, orig, ctx.fp.guards[g].base)
	out := &valThr{}
	for j, d := range got.keys {
		out.add(d, f.Checked(got.vals[j], chk))
	}
	return out
}

func (f *ValFlow) checks(ctx *valCtx, gids []int) []ValChk {
	var out []ValChk
	for _, g := range gids {
		gr := ctx.fp.guards[g]
		all := true
		for _, s := range gr.typ {
			if s.e != nil {
				all = false
				break
			}
		}
		if all {
			typs := make([]string, len(gr.typ))
			for i, s := range gr.typ {
				typs[i] = s.name
			}
			out = append(out, ValChk{typs, gr.sense})
			continue
		}
		key := string(venc{'k'}.raw(ctx.id).num(g))
		got := f.memo(key, func() any { return f.specTypes(ctx, gr.typ, gr.env) },
			func() any { return []string(nil) }).([]string)
		if len(got) > 0 {
			out = append(out, ValChk{got, gr.sense})
		}
	}
	return out
}

func (f *ValFlow) specTypes(ctx *valCtx, specs []valSpec, env *venv) []string {
	var names []string
	for _, x := range specs {
		vals := vsetOf(valS("type", x.name))
		if x.e != nil {
			vals = f.ev(ctx, x.e, env, -1)
		}
		if vals.Len() == 0 || vals.Any(func(v *Val) bool { return v.Tag != "type" }) {
			return []string(nil)
		}
		for _, v := range vals.Items() {
			names = append(names, v.S)
		}
	}
	seen := map[string]bool{}
	out := names[:0]
	for _, n := range names {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return slices.Clone(out)
}

// ---------- проверки типа значений ----------

func chkCmp(a, b ValChk) int {
	for i := 0; i < len(a.Typs) && i < len(b.Typs); i++ {
		if c := strings.Compare(a.Typs[i], b.Typs[i]); c != 0 {
			return c
		}
	}
	if len(a.Typs) != len(b.Typs) {
		return len(a.Typs) - len(b.Typs)
	}
	switch {
	case a.Sense == b.Sense:
		return 0
	case !a.Sense:
		return -1
	}
	return 1
}

func chkEq(a, b ValChk) bool { return chkCmp(a, b) == 0 }

// valChkSet – tuple(sorted(set(checks))).
func valChkSet(cs []ValChk) []ValChk {
	cs = slices.Clone(cs)
	slices.SortFunc(cs, chkCmp)
	return slices.CompactFunc(cs, chkEq)
}

type valTypeKey struct {
	t   Typ
	obj bool
}

// valNorm – _norm: проверки типа параметра на пути → одной нормальной формой; ok=false – путь невозможен.
func valNorm(checks []ValChk) ([]ValChk, bool) {
	cs := valChkSet(checks)
	if len(cs) == 0 {
		return cs, true
	}
	keys := map[string]valTypeKey{}
	var order []string
	for _, c := range cs {
		for _, x := range c.Typs {
			if _, ok := keys[x]; ok {
				continue
			}
			t, obj, ok := ValTypeOf(x)
			if !ok {
				return cs, true
			}
			keys[x] = valTypeKey{t, obj}
			order = append(order, x)
		}
	}
	no := map[valTypeKey]bool{}
	var yes []map[valTypeKey]bool
	for _, c := range cs {
		if !c.Sense {
			for _, x := range c.Typs {
				no[keys[x]] = true
			}
		} else {
			s := map[valTypeKey]bool{}
			for _, x := range c.Typs {
				s[keys[x]] = true
			}
			yes = append(yes, s)
		}
	}
	if len(yes) == 0 {
		names := slices.Clone(order)
		slices.Sort(names)
		return []ValChk{{names, false}}, true
	}
	var ok []valTypeKey
	for k := range yes[0] {
		in := !no[k]
		for _, s := range yes[1:] {
			in = in && s[k]
		}
		if in {
			ok = append(ok, k)
		}
	}
	if len(ok) == 0 {
		return nil, false
	}
	pick := map[string]bool{}
	for _, k := range ok {
		best := ""
		for _, x := range order {
			if keys[x] == k && (best == "" || x < best) {
				best = x
			}
		}
		pick[best] = true
	}
	names := make([]string, 0, len(pick))
	for n := range pick {
		names = append(names, n)
	}
	slices.Sort(names)
	return []ValChk{{names, true}}, true
}

// valCap – _cap: параметр с разными наборами проверок типа: больше valChecked – один, с проверками всех путей.
func valCap(vals *VSet) *VSet {
	var order []int
	by := map[int][]*Val{}
	for _, v := range vals.Items() {
		if v.Tag == "param" {
			if _, ok := by[v.N]; !ok {
				order = append(order, v.N)
			}
			by[v.N] = append(by[v.N], v)
		}
	}
	var over [][]*Val
	for _, n := range order {
		if len(by[n]) > valChecked {
			over = append(over, by[n])
		}
	}
	if len(over) == 0 {
		return vals
	}
	out := &vacc{}
	drop := map[string]bool{}
	for _, vs := range over {
		for _, v := range vs {
			drop[v.key] = true
		}
	}
	for _, v := range vals.Items() {
		if !drop[v.key] {
			out.add(v)
		}
	}
	for _, vs := range over {
		common := valChkSet(vs[0].Chk)
		for _, v := range vs[1:] {
			common = slices.DeleteFunc(common, func(c ValChk) bool {
				return !slices.ContainsFunc(v.Chk, func(d ValChk) bool { return chkEq(c, d) })
			})
		}
		out.add(valParam(vs[0].N, common))
	}
	return out.freeze()
}

// valWide – _wide: больше valWideN значений – только объекты, ссылки, параметры и «неизвестно».
func valWide(vals *VSet) *VSet {
	if vals.Len() <= valWideN {
		return vals
	}
	return valCap(vals.Filter(func(v *Val) bool {
		return v.Tag == "obj" || v.Tag == "ref" || v.Tag == "param" || v.Tag == "pv"
	}).Union(ValUNK))
}

// Checked – Flow.checked: значения после проверок типа: ТипЗнч(Х) = Тип("Т1") ИЛИ ... – объекты и ссылки только Т1,
// ... (неизвестное, параметр, любой объект вида – каждый из них), не объект среди типов – прочие значения остаются;
// <> – без Т. Параметр остаётся с проверками.
func (f *ValFlow) Checked(vals *VSet, checks []ValChk) *VSet {
	if len(checks) == 0 {
		return vals
	}
	for _, c := range checks {
		// проверки параметра – нормальной формой; путь с противоречием невозможен – параметра на нём нет
		if vals.Any(func(v *Val) bool { return v.Tag == "param" }) {
			nv := &vacc{}
			for _, v := range vals.Items() {
				if v.Tag != "param" {
					nv.add(v)
				}
			}
			for _, v := range vals.Items() {
				if v.Tag == "param" {
					if nc, ok := valNorm(append(slices.Clip(v.Chk), c)); ok {
						nv.add(valParam(v.N, nc))
					}
				}
			}
			vals = nv.freeze()
		}
		var objs []valTypeKey // (вид значения: объект ли, тип)
		other := false
		for _, x := range c.Typs {
			t, obj, ok := ValTypeOf(x)
			if !ok {
				other = true
				continue
			}
			k := valTypeKey{t, obj}
			if !slices.Contains(objs, k) {
				objs = append(objs, k)
			}
		}
		isObj := func(v *Val) bool {
			if v.Tag != "obj" && v.Tag != "ref" {
				return false
			}
			return slices.Contains(objs, valTypeKey{v.T, v.Tag == "obj"})
		}
		same := vals.Filter(isObj)
		if !c.Sense {
			vals = vals.Minus(same)
			continue
		}
		out := &vacc{}
		out.addSet(same)
		for _, o := range objs {
			kind := "ref"
			if o.obj {
				kind = "obj"
			}
			if vals.Any(func(v *Val) bool {
				return v == ValUnknown || v.key == ValUnknown.key || v.key == ValPV.key || v.Tag == "param" ||
					v.Tag == kind && (v.T == Typ{o.t.Kind, "*"} || v.T == Typ{"*", "*"})
			}) {
				how := "проверка типа"
				for _, v := range same.Items() {
					if v.T == o.t {
						how = v.How
						break
					}
				}
				if o.obj {
					out.add(valObj(o.t, -1, how))
				} else {
					out.add(valRef(o.t, how))
				}
			}
		}
		for _, v := range vals.Items() {
			if v.Tag == "param" || other && v.Tag != "obj" && v.Tag != "ref" {
				out.add(v)
			}
		}
		vals = out.freeze()
	}
	return valCap(vals)
}

// ---------- запросы снаружи ----------

// Value – значения выражения на входе в оператор i; binds – значения параметров от вызывающего (hasBinds=false –
// None: параметры как есть, ("param", ...)).
func (f *ValFlow) Value(fp *ValProc, i int, expr bsl.Expr, binds []*VSet, hasBinds bool) (out *VSet, err error) {
	defer valCatch(&err)
	ctx := f.ctxOf(fp, binds, hasBinds)
	if f.deep(func() { out = f.ev(ctx, expr, fp.Stmts[i].Env, -1) }) {
		out = ValUNK
	}
	return out, nil
}

// Args – значения аргументов вызова в операторе i (пропущенный – nil).
func (f *ValFlow) Args(fp *ValProc, i int, call *bsl.F) ([]*VSet, error) {
	out := make([]*VSet, len(call.Args))
	for j, a := range call.Args {
		if a == nil {
			continue
		}
		v, err := f.Value(fp, i, a, nil, false)
		if err != nil {
			return nil, err
		}
		out[j] = v
	}
	return out, nil
}

// ---------- вычисление ----------

func (f *ValFlow) ev(ctx *valCtx, e bsl.Expr, env *venv, d int) *VSet {
	switch x := e.(type) {
	case nil:
		return ValNONE
	case *bsl.C:
		if s, ok := x.V.(string); ok {
			return vsetOf(f.text("s", s, QIdx{}))
		}
		return ValNONE
	case *bsl.N:
		got := f.through(ctx, x.Key, x.Name, envGet(env, x.Key))
		switch len(got.vals) {
		case 0:
			return valWide(ValNONE)
		case 1:
			return valWide(got.vals[0])
		}
		acc := &vacc{}
		for _, v := range got.vals {
			acc.addSet(v)
		}
		return valWide(acc.freeze())
	case *bsl.M:
		var defs []int
		has := false
		if n, ok := x.X.(*bsl.N); ok {
			defs, has = env.Get(n.Key + "." + x.Key)
		}
		member := func(v *Val) *VSet { return f.member(v, x.Key) }
		if !has {
			return f.each(f.ev(ctx, x.X, env, -1), member)
		}
		// поле, которое процедура присвоила или проверила, – как переменная: присвоенное; на пути без присваивания и
		// вместо неизвестного – само поле (реквизит объекта – своего типа)
		out := &vacc{}
		var own *VSet
		for _, u := range valUnderOf(ctx.fp, defs, nil) {
			got := ValUNK
			if u.d > valInit {
				got = f.def(ctx, u.d)
			}
			if got.Has(ValUnknown) || got.Has(ValPV) {
				if own == nil {
					own = f.each(f.ev(ctx, x.X, env, -1), member)
				}
				got = got.Minus(ValUNK).Minus(ValPVS).Union(own)
			}
			out.addSet(f.Checked(got, f.checks(ctx, u.gids)))
		}
		return valWide(out.freeze())
	case *bsl.I:
		return f.each(f.ev(ctx, x.X, env, -1), func(v *Val) *VSet { return f.index(ctx, v, x.Index, env) })
	case *bsl.F:
		return f.call(ctx, x, env)
	case *bsl.New:
		typ, ok := valHeaps[x.Type]
		if !ok {
			return ValNONE
		}
		at := ValPlace{N: d}
		if d < 0 {
			at = ValPlace{"e", ctx.fp.placeOf(x)}
		}
		hv := valHeap(ctx.ck, at, typ, nil)
		if _, ok := f.allocs[hv.key]; !ok {
			f.allocs[hv.key] = valAlloc{ctx, x, env}
		}
		return vsetOf(hv)
	case *bsl.Cond:
		a := f.ev(ctx, x.Then, env, -1)
		return valWide(a.Union(f.ev(ctx, x.Else, env, -1)))
	case *bsl.Op:
		if x.Sign != "+" {
			return ValNONE
		}
		a, b := f.ev(ctx, x.A, env, -1), f.ev(ctx, x.B, env, -1)
		isS := func(v *Val) bool { return v.Tag == "s" }
		if !a.Any(isS) && !b.Any(isS) {
			return ValNONE
		}
		var seq []string
		seen := map[string]bool{}
		for _, s := range valTexts(a) {
			for _, t := range valTexts(b) {
				if st := s + t; !seen[st] {
					seen[st] = true
					seq = append(seq, st)
				}
			}
		}
		return f.valStrs(seq[:min(len(seq), valTextsN)])
	case *bsl.NewD:
		return ValUNK
	}
	return ValNONE
}

func (f *ValFlow) valStrs(xs []string) *VSet {
	vs := make([]*Val, len(xs))
	for i, x := range xs {
		vs[i] = f.text("s", x, QIdx{})
	}
	return vsetOf(vs...)
}

type valStrKey struct {
	tag, s string
	idx    QIdx
}

// text – значение с текстом (s, batch, q, res, sel) – одно на прогон для одного текста: текст запроса (сотни КБ) и
// его запись не копируются заново в каждом контексте и вызове.
func (f *ValFlow) text(tag, s string, idx QIdx) *Val {
	if v, ok := f.strs[valStrKey{tag, s, idx}]; ok {
		return v
	}
	var v *Val
	switch tag {
	case "q", "res", "sel":
		v = valQ(tag, s, idx)
	default:
		v = valS(tag, s)
	}
	f.strs[valStrKey{tag, v.S, idx}] = v // v.S – срез записи значения, а не строка вызывающего
	return v
}

// valTexts – _texts: варианты строки – известные строки, неизвестное – "\x00"; Неопределено – пустая.
func valTexts(vals *VSet) []string {
	var out []string
	seen := map[string]bool{}
	other := false
	for _, v := range vals.Items() {
		if v.Tag != "s" {
			other = true
			continue
		}
		if !seen[v.S] {
			seen[v.S] = true
			out = append(out, v.S)
		}
	}
	out = out[:min(len(out), valTextsN)]
	if other {
		out = append(out, "\x00")
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

func valConsts(vals *VSet) []string {
	var out []string
	for _, v := range vals.Items() {
		if v.Tag == "s" && !strings.Contains(v.S, "\x00") {
			out = append(out, v.S)
		}
	}
	return out
}

func (f *ValFlow) each(vals *VSet, fn func(*Val) *VSet) *VSet {
	out := &vacc{}
	for _, v := range vals.Items() {
		out.addSet(fn(v))
	}
	return valWide(out.freeze())
}

func (f *ValFlow) def(ctx *valCtx, d int) *VSet {
	key := string(venc{'d'}.raw(ctx.id).num(d))
	return f.memo(key, func() any {
		st := ctx.fp.Stmts[d]
		switch s := st.S.(type) {
		case *bsl.Set:
			return f.ev(ctx, s.Value, st.Env, d)
		case *bsl.Each:
			return f.items(f.ev(ctx, s.Coll, st.Env, -1))
		}
		return ValNONE
	}, func() any { return ValNONE }).(*VSet)
}

func (f *ValFlow) init(ctx *valCtx, k, orig string) *VSet {
	fp := ctx.fp
	if i := slices.Index(fp.Params, k); i >= 0 {
		if !ctx.has {
			return vsetOf(valParam(i, nil))
		}
		if i < len(ctx.binds) && ctx.binds[i] != nil {
			return ctx.binds[i]
		}
		if fp.Defaults[i] != nil {
			return f.ev(ctx, fp.Defaults[i], py.NewDict[string, []int](), -1)
		}
		return ValNONE
	}
	if fp.mvars[k] {
		return ValUNK
	}
	if fp.locals[k] {
		return ValNONE
	}
	return f.global(fp, k, orig)
}

func (f *ValFlow) global(fp *ValProc, k, orig string) *VSet {
	if kind, ok := ValManagers[k]; ok {
		return vsetOf(valS("mgrs", kind))
	}
	if k == "этотобъект" || k == "thisobject" {
		switch {
		case fp.hasOwn:
			return vsetOf(valObj(fp.own, -1, "модуль объекта"))
		case fp.form:
			return vsetOf(valS("form", fp.Path))
		}
		return ValUNK
	}
	if (k == "этаформа" || k == "thisform") && fp.form {
		return vsetOf(valS("form", fp.Path))
	}
	if fp.hasOwn {
		if got := f.member(valObj(fp.own, -1, "модуль объекта"), k); !got.Eq(ValUNK) {
			return got
		}
	}
	if fp.form {
		if got := f.formAttr(fp.Path, k, "", false); !got.Eq(ValUNK) {
			return got
		}
	}
	if !valGlobals[k] {
		if cm := f.common(orig); cm != "" {
			return vsetOf(valS("cmod", cm))
		}
	}
	return ValUNK
}

func (f *ValFlow) common(name string) string {
	key := py.Lower(name)
	if p, ok := f.commons[key]; ok {
		return p
	}
	p := valMust(ValCommonPath(f.ix, name))
	f.commons[key] = p
	return p
}

// proper – имя объекта так, как оно в конфигурации.
func (f *ValFlow) proper(t Typ) string {
	if n, ok := f.names[t]; ok {
		return n
	}
	n := valMust(f.ix.ProperName(t.Kind, t.Name))
	f.names[t] = n
	return n
}

func (f *ValFlow) side(path, side string) string {
	if side == "after" && f.ix.Edited(path) {
		return "after"
	}
	return "before"
}

func (f *ValFlow) module(t Typ, file string) string {
	d, ok := source.TypeDirs.Get(t.Kind)
	if !ok {
		panic(valFail{&valPyErr{"KeyError", py.ReprStr(t.Kind)}})
	}
	return f.ix.Root() + "/" + d + "/" + f.proper(t) + "/Ext/" + file + ".bsl"
}

// ---------- свойства, методы, элементы ----------

func (f *ValFlow) member(v *Val, fl string) *VSet {
	switch v.Tag {
	case "mgrs":
		return vsetOf(valT("mgr", Typ{v.S, fl}))
	case "obj", "ref", "fdata":
		return f.field(v, fl)
	case "moves":
		return vsetOf(valRecset)
	case "row":
		got := f.col(v.Src, fl)
		for _, r := range v.Rows { // поле, проверенное до Возврат (_narrowed)
			if r.Field == fl {
				acc := &vacc{}
				for _, a := range r.Alts {
					acc.addSet(f.Checked(got, a))
				}
				got = valWide(acc.freeze())
			}
		}
		return got
	case "sel":
		return f.qcol(v.S, v.Idx, fl)
	case "kv":
		switch fl {
		case "ключ", "key":
			return v.Set
		case "значение", "value":
			return v.Set2
		}
		return ValNONE
	case "heap":
		info := f.heap(v)
		switch v.S2 {
		case "запрос":
			if fl == "текст" || fl == "text" {
				acc := &vacc{}
				for t := range info.texts {
					acc.add(f.text("s", t, QIdx{}))
				}
				return valKnown(info, acc.freeze())
			}
			return ValNONE
		case "структура":
			if a, ok := info.fields.Get(fl); ok {
				return valKnown(info, a.freeze())
			}
			return valKnown(info, ValNONE)
		}
		return ValNONE
	case "form":
		return f.formAttr(v.S, fl, "", false)
	case "param", "pv":
		return ValPVS
	case "s", "type", "recset", "tab", "elems", "res", "batch":
		return ValNONE
	}
	return ValUNK
}

// valKnown – _known: значения из коллекции; не нашли или она уходила туда, где её могли поменять, – и «неизвестно».
func valKnown(info *valHeapInfo, got *VSet) *VSet {
	if info.open || got.Len() == 0 {
		return got.Union(ValUNK)
	}
	return got
}

func valRefsOf(ts []Typ, how string) *VSet {
	vs := make([]*Val, len(ts))
	for i, t := range ts {
		vs[i] = valRef(t, how)
	}
	return vsetOf(vs...)
}

// field – свойство объекта, ссылки, данных формы объекта: Ссылка, реквизит, табличная часть, Движения.
func (f *ValFlow) field(v *Val, fl string) *VSet {
	t := v.T
	how := "реквизит формы"
	if v.Tag == "obj" || v.Tag == "ref" {
		how = v.How
	}
	if fl == "ссылка" || fl == "ref" {
		return vsetOf(valRef(t, how))
	}
	if (fl == "движения" || fl == "registerrecords") && v.Tag != "ref" {
		return vsetOf(valT("moves", t))
	}
	if t.Name == "*" || fl == "дополнительныесвойства" || fl == "additionalproperties" || fl == "обменданными" ||
		fl == "dataexchange" {
		return ValUNK
	}
	m := valMust(f.ix.Meta(t.Kind, f.proper(t)))
	if m == nil {
		return ValUNK
	}
	for _, n := range m.TS.Keys() {
		if py.Lower(n) == fl {
			if n != "" {
				return vsetOf(valSrc("tab", valTS(t, fl)))
			}
			break
		}
	}
	got, ok := valColTypes(f.ix, t.Kind, f.proper(t), "", fl, f.affected)
	if !ok {
		return ValUNK
	}
	return valRefsOf(got, "тип ссылки")
}

// col – колонка строки таблицы-источника.
func (f *ValFlow) col(src *Val, fl string) *VSet {
	switch src.Tag {
	case "q":
		return f.qcol(src.S, src.Idx, fl)
	case "ts":
		t := src.T
		if fl == "ссылка" || fl == "ref" {
			return vsetOf(valRef(t, "тип ссылки"))
		}
		got, ok := valColTypes(f.ix, t.Kind, f.proper(t), src.S, fl, f.affected)
		if !ok {
			return ValUNK
		}
		return valRefsOf(got, "тип ссылки")
	case "fsrc":
		return f.formAttr(src.S, fl, src.S2, true)
	case "heap": // ЗаполнитьЗначенияСвойств строки из строки той же таблицы – цикл (memo)
		key := string(venc{'c'}.raw(src.key).str(fl))
		return f.memo(key, func() any {
			info := f.heap(src)
			out := &vacc{}
			if a, ok := info.cols.Get(fl); ok {
				out.addSet(a.freeze())
			}
			for j := 0; j < len(info.fills); j++ {
				x := info.fills[j]
				out.addSet(f.each(f.ev(x.ctx, x.e, x.env, -1), func(v *Val) *VSet { return f.member(v, fl) }))
			}
			return valKnown(info, out.freeze())
		}, func() any { return ValNONE }).(*VSet)
	}
	return ValUNK
}

type valQCol struct {
	text string
	idx  QIdx
	fl   string
}

func (f *ValFlow) qcol(text string, idx QIdx, fl string) *VSet {
	key := valQCol{text, idx, fl} // текст – общий с запросом, не копия
	if got, ok := f.qcols[key]; ok {
		return got
	}
	q, ok := f.queries[text]
	if !ok {
		q = newVQQuery(f, text)
		f.queries[text] = q
	}
	types, unk := q.column(idx, fl)
	got := valRefsOf(types, "поле запроса")
	if unk {
		got = got.Union(ValUNK)
	}
	f.qcols[key] = got
	return got
}

// formAttr – реквизит формы (table – колонка этой её таблицы) по Form.xml: объект – данные формы, ссылка, таблица;
// нет такого – неизвестно.
func (f *ValFlow) formAttr(path, fl, table string, hasTable bool) *VSet {
	items, ok := f.forms[path]
	if !ok {
		items = valFormItems(f.ix, path)
		f.forms[path] = items
	}
	types, ok := items[valFormKey{table, hasTable, fl}]
	if !ok {
		return ValUNK
	}
	out := &vacc{}
	for _, t := range ValRefTypes(types) {
		out.add(valRef(t, "тип ссылки"))
	}
	for _, x := range types {
		if m := valObjectT.Search(x); m != nil && (ObjNames.Has(m.Group(1)) || valDataKinds[m.Group(1)]) {
			out.add(valT("fdata", Typ{m.Group(1), py.Lower(m.Group(2))}))
		} else if valFormTable.Search(x) != nil {
			out.add(valSrc("tab", valFormSrc(path, fl)))
		} else if valRecordT.Search(x) != nil {
			out.add(valRecset)
		} else if valPlainT.Match(x) == nil && len(ValRefTypes([]string{x})) == 0 {
			out.add(ValUnknown) // тип без модели (список значений, дерево, ...): что в нём – неизвестно
		}
	}
	return out.freeze()
}

// valConstOf – значение константы-индекса: ie[1] если ie – ("c", ...), иначе None.
func valConstOf(ie bsl.Expr) any {
	if c, ok := ie.(*bsl.C); ok {
		return c.V
	}
	return nil
}

func valQIdxOf(c any) QIdx {
	switch x := c.(type) {
	case int64:
		if x <= math.MaxInt {
			return QIdx{K: QInt, N: int(x)}
		}
	case *big.Int:
		if x.IsInt64() {
			return QIdx{K: QInt, N: int(x.Int64())}
		}
		return QIdx{K: QInt, N: math.MaxInt, Big: x.String()}
	}
	return QIdx{K: QAny}
}

func (f *ValFlow) index(ctx *valCtx, v *Val, ie bsl.Expr, env *venv) *VSet {
	c := valConstOf(ie)
	cs, isStr := c.(string)
	switch v.Tag {
	case "tab":
		return vsetOf(valSrc("row", v.Src))
	case "elems":
		return v.Set
	case "batch":
		return vsetOf(f.text("res", v.S, valQIdxOf(c)))
	case "heap":
		info := f.heap(v)
		if v.S2 == "таблица" {
			return vsetOf(valSrc("row", v))
		}
		if v.S2 == "структура" && isStr {
			if a, ok := info.fields.Get(py.Lower(cs)); ok {
				return valKnown(info, a.freeze())
			}
			return valKnown(info, ValNONE)
		}
		return valKnown(info, info.elems.freeze())
	}
	if isStr && (v.Tag == "obj" || v.Tag == "ref" || v.Tag == "fdata" || v.Tag == "row" || v.Tag == "sel") {
		return f.member(v, py.Lower(cs))
	}
	switch v.Tag {
	case "mgrs": // Документы[Имя] – менеджер; имя не строкой – любого объекта вида
		name := "*"
		if isStr {
			name = py.Lower(cs)
		}
		return vsetOf(valT("mgr", Typ{v.S, name}))
	case "param", "pv":
		return ValPVS
	case "s", "type", "recset":
		return ValNONE
	}
	return ValUNK
}

// items – элементы коллекции (Для Каждого).
func (f *ValFlow) items(vals *VSet) *VSet {
	out := &vacc{}
	for _, v := range vals.Items() {
		switch v.Tag {
		case "tab":
			out.add(valSrc("row", v.Src))
		case "elems":
			out.addSet(v.Set)
		case "heap":
			info := f.heap(v)
			switch v.S2 {
			case "таблица":
				out.add(valSrc("row", v))
			case "массив":
				out.addSet(valKnown(info, info.elems.freeze()))
			case "структура", "соответствие":
				all := &vacc{}
				all.addSet(info.elems.freeze())
				for _, a := range info.fields.Values() {
					all.addSet(a.freeze())
				}
				out.add(valKV(valKnown(info, info.keys.freeze()), valKnown(info, all.freeze())))
			default:
				out.add(ValUnknown)
			}
		case "moves":
			out.add(valRecset)
		case "param", "pv":
			out.add(ValPV)
		case "s", "recset", "type":
		default:
			out.add(ValUnknown)
		}
	}
	return valWide(out.freeze())
}

// rebased – коллекция из результата функции e, которую процедура потом меняет (П = Ф(); П.Вставить(...)), – своя
// копия на месте вызова: содержимое функции и изменения этой процедуры, не смешивая с другими вызывающими.
func (f *ValFlow) rebased(ctx *valCtx, e *bsl.F, env *venv, vals *VSet) *VSet {
	ck, above := ctx.ck, &vacc{}
	for _, b := range ctx.binds {
		if b != nil {
			above.addSet(b)
		}
	}
	foreign := func(v *Val) bool { return v.Tag == "heap" && v.Ck != ck && !above.has(v) }
	if !vals.Any(foreign) {
		return vals
	}
	fp := ctx.fp
	var mine []string
	if at, ok := fp.placeAt[e]; ok {
		if got, ok := valHolder(fp.Stmts[at].S); ok && got != "" {
			mine = append(mine, got)
		}
	}
	if !f.mayChange(fp, f.aliases(fp, valMineOf(mine...)), e) {
		return vals
	}
	out := &vacc{}
	for _, v := range vals.Items() {
		if foreign(v) {
			v = valHeap(ck, ValPlace{"call", fp.placeOf(e)}, v.S2, v)
			if _, ok := f.allocs[v.key]; !ok {
				f.allocs[v.key] = valAlloc{ctx, e, env}
			}
		}
		out.add(v)
	}
	return out.freeze()
}

func (f *ValFlow) mayChange(fp *ValProc, mine *valMine, nw bsl.Expr) bool {
	return len(f.plan(fp, mine)) > 0 || len(f.escapes(fp, mine, nw)) > 0
}

// plan – операторы процедуры, которые могут поменять коллекцию из переменных mine; без вывода значений.
func (f *ValFlow) plan(fp *ValProc, mine *valMine) []int {
	k := valPK{fp, mine.key}
	if got, ok := f.plans[k]; ok {
		return got
	}
	var out []int
	if len(mine.has) > 0 {
		for i, st := range fp.Stmts {
			if valMutates(st.S, mine.has) {
				out = append(out, i)
			}
		}
	}
	f.plans[k] = out
	return out
}

// moversOf – псевдонимы параметров js процедуры p, если она может поменять пришедшую в них коллекцию; ok=false –
// только читает.
func (f *ValFlow) moversOf(p *ValProc, js []int) (*valMine, bool) {
	var b strings.Builder
	for _, j := range js {
		b.WriteString(string(venc{}.num(j)))
	}
	k := valPK{p, b.String()}
	if ok, seen := f.moversOK[k]; seen {
		return f.movers[k], ok
	}
	var names []string
	for _, j := range js {
		if j < len(p.Params) {
			names = append(names, p.Params[j])
		}
	}
	pm := f.aliases(p, valMineOf(names...))
	ok := f.mayChange(p, pm, nil)
	f.movers[k], f.moversOK[k] = pm, ok
	return pm, ok
}

func (f *ValFlow) call(ctx *valCtx, e *bsl.F, env *venv) *VSet {
	fp := ctx.fp
	switch c := e.Fn.(type) {
	case *bsl.N:
		if fp.Module.Proc(c.Key) != nil {
			return f.returns(f.proc(fp.Path, fp.Side, c.Key), ctx, e.Args, env, e)
		}
		return f.builtin(ctx, c.Key, e.Args, env)
	case *bsl.M:
		return f.each(f.ev(ctx, c.X, env, -1), func(v *Val) *VSet {
			return f.method(ctx, v, c.Key, e.Args, env, c.X, e)
		})
	}
	return ValUNK
}

// returns – результат функции p при аргументах вызова: все её Возврат (любой объект вида – неизвестно).
func (f *ValFlow) returns(p *ValProc, ctx *valCtx, args []bsl.Expr, env *venv, call *bsl.F) *VSet {
	if p == nil || f.openRets >= valFuncDepth {
		return ValUNK
	}
	binds := make([]*VSet, len(args))
	for j, a := range args {
		if a != nil {
			binds[j] = f.ev(ctx, a, env, -1)
		}
	}
	c := f.ctxOf(p, binds, true)
	got := f.memo("r"+c.id, func() any {
		out := &vacc{}
		for _, r := range p.rets {
			g := f.ev(c, r.x, r.env, -1)
			if n, ok := r.x.(*bsl.N); ok {
				g = f.narrowed(c, n.Key, g, r.env)
			}
			out.addSet(g)
		}
		// любой объект вида в результате – функция общая по типам: тип объекта у вызывающего она не задаёт
		res := &vacc{}
		for _, v := range out.freeze().Items() {
			if (v.Tag == "obj" || v.Tag == "ref") && v.T.Name == "*" {
				res.add(ValUnknown)
			} else {
				res.add(v)
			}
		}
		return valWide(res.freeze())
	}, func() any { return ValNONE }).(*VSet)
	if call != nil {
		return f.rebased(ctx, call, env, got)
	}
	return got
}

// narrowed – строка, которую возвращают из-под проверки типа её поля (Если ТипЗнч(Стр.Поле) = Т Тогда Возврат Стр) –
// с этой проверкой: ("row", источник, ((поле, (проверки пути, ...)), ...)).
func (f *ValFlow) narrowed(ctx *valCtx, v string, vals *VSet, env *venv) *VSet {
	pre := v + "."
	var refs []ValRowChk
	for key, defs := range env.All() {
		if !strings.HasPrefix(key, pre) {
			continue
		}
		var alts [][]ValChk
		for _, u := range valUnderOf(ctx.fp, defs, nil) {
			if u.d == valInit {
				alts = append(alts, f.checks(ctx, u.gids))
			} else {
				alts = append(alts, nil)
			}
		}
		all := len(alts) > 0
		for _, a := range alts {
			if len(a) == 0 {
				all = false
			}
		}
		if all { // на каждом пути – проверка, поле не присвоено
			refs = append(refs, ValRowChk{key[len(pre):], alts})
		}
	}
	if len(refs) == 0 {
		return vals
	}
	slices.SortFunc(refs, func(a, b ValRowChk) int { return strings.Compare(a.Field, b.Field) })
	out := &vacc{}
	for _, x := range vals.Items() {
		if x.Tag == "row" && !x.HasRows {
			out.add(valRow(x.Src, refs))
		} else {
			out.add(x)
		}
	}
	return out.freeze()
}

func (f *ValFlow) builtin(ctx *valCtx, name string, args []bsl.Expr, env *venv) *VSet {
	fp := ctx.fp
	arg := func(n int) *VSet {
		if n < len(args) && args[n] != nil {
			return f.ev(ctx, args[n], env, -1)
		}
		return ValNONE
	}
	fdataObj := func(got *VSet) *VSet {
		out := &vacc{}
		for _, v := range got.Items() {
			if v.Tag == "fdata" {
				out.add(valObj(v.T, -1, "реквизит формы"))
			} else {
				out.add(v)
			}
		}
		if out.len() == 0 {
			return ValUNK
		}
		return out.freeze()
	}
	switch name {
	case "реквизитформывзначение", "formattributetovalue":
		if !fp.form {
			return ValUNK
		}
		ss := &vacc{}
		for _, x := range valConsts(arg(0)) {
			ss.add(valS("s", py.Lower(x)))
		}
		got := f.each(ss.freeze(), func(v *Val) *VSet { return f.formAttr(fp.Path, v.S, "", false) })
		return fdataObj(got)
	case "данныеформывзначение", "formdatatovalue":
		var ts []valTypeOf
		for _, v := range arg(1).Items() {
			if v.Tag == "type" {
				t, obj, ok := ValTypeOf(v.S)
				ts = append(ts, valTypeOf{t, obj, ok})
			}
		}
		all := len(ts) > 0
		for _, t := range ts {
			all = all && t.ok && t.obj
		}
		if all {
			out := &vacc{}
			for _, t := range ts {
				out.add(valObj(t.t, -1, "реквизит формы"))
			}
			return out.freeze()
		}
		return fdataObj(arg(0))
	case "тип", "type":
		out := &vacc{}
		for _, x := range valConsts(arg(0)) {
			out.add(valS("type", x))
		}
		return out.freeze()
	case "стрзаменить", "strreplace":
		what := valConsts(arg(1))
		ws := what
		if len(ws) == 0 {
			ws = []string{""}
		}
		var seq []string
		seen := map[string]bool{}
		for _, s := range valTexts(arg(0)) {
			for _, w := range ws {
				for _, b := range valTexts(arg(2)) {
					r := s
					if w != "" {
						r = strings.ReplaceAll(s, w, b)
					}
					if !seen[r] {
						seen[r] = true
						seq = append(seq, r)
					}
				}
			}
		}
		return f.valStrs(seq[:min(len(seq), valTextsN)])
	case "предопределенноезначение", "predefinedvalue":
		out := &vacc{}
		for _, x := range valConsts(arg(0)) {
			segs := strings.Split(x, ".")
			t, _, ok := ValTypeOf(strings.Join(segs[:min(2, len(segs))], "."))
			if ok && ObjNames.Has(t.Kind) {
				out.add(valRef(t, "менеджер"))
			}
		}
		return out.freeze()
	}
	if valPure[name] {
		return ValNONE
	}
	return ValUNK
}

func (f *ValFlow) method(ctx *valCtx, v *Val, m string, args []bsl.Expr, env *venv, recv bsl.Expr,
	call *bsl.F) *VSet {
	switch v.Tag {
	case "param", "pv":
		return ValPVS
	case "mgr":
		t := v.T
		if t.Name == "*" {
			return ValUNK // менеджер объекта, имя которого из данных: что даст метод – неизвестно
		}
		if ObjNames.Has(t.Kind) {
			if valCreate[m] {
				return vsetOf(valObj(t, 1, "менеджер"))
			}
			if valRefs[m] || strings.HasPrefix(m, "найтипо") || strings.HasPrefix(m, "findby") {
				return vsetOf(valRef(t, "менеджер"))
			}
		} else if valRecords[m] {
			return vsetOf(valRecset)
		}
		path := f.module(t, "ManagerModule")
		if p := f.proc(path, f.side(path, ctx.fp.Side), m); p != nil {
			return f.returns(p, ctx, args, env, call)
		}
		return ValUNK
	case "ref":
		if m == "получитьобъект" || m == "getobject" {
			return vsetOf(valObj(v.T, 0, v.How))
		}
		switch m {
		case "пустая", "isempty", "следующий", "next", "метаданные", "metadata", "уникальныйидентификатор", "uuid":
			return ValNONE
		}
		return ValUNK
	case "obj":
		if m == "скопировать" || m == "copy" {
			return vsetOf(valObj(v.T, 1, v.How))
		}
		if m == "получитьссылкунового" || m == "getnewobjectref" {
			return vsetOf(valRef(v.T, v.How))
		}
		if ValObjPlatform[m] {
			return ValNONE
		}
		if v.T.Name == "*" {
			return ValUNK
		}
		path := f.module(v.T, "ObjectModule")
		if p := f.proc(path, f.side(path, ctx.fp.Side), m); p != nil {
			return f.returns(p, ctx, args, env, call)
		}
		return ValUNK
	case "cmod", "form":
		if p := f.proc(v.S, f.side(v.S, ctx.fp.Side), m); p != nil {
			return f.returns(p, ctx, args, env, call)
		}
		return ValUNK
	case "heap":
		switch v.S2 {
		case "таблица":
			return f.tabMethod(ctx, v, m, args, env)
		case "запрос":
			batch := strings.HasPrefix(m, "выполнитьпакет") || strings.HasPrefix(m, "executebatch")
			if !batch && m != "выполнить" && m != "execute" {
				return ValNONE
			}
			info := f.heap(v)
			var texts []string
			for t := range info.texts {
				texts = append(texts, t)
			}
			unk := info.open
			field := ""
			if rn, ok := recv.(*bsl.N); ok {
				for _, fl := range []string{"текст", "text"} {
					if env.Has(rn.Key + "." + fl) {
						field = fl
						break
					}
				}
			}
			if field != "" { // текст, который доходит до Выполнить, а не любой из процедуры
				got := f.ev(ctx, &bsl.M{X: recv, Key: field, Name: field}, env, -1)
				texts = texts[:0]
				for _, x := range valTexts(got) {
					if x != "" {
						texts = append(texts, x)
					}
				}
				unk = got.Has(ValUnknown)
			}
			out := &vacc{}
			for _, x := range texts {
				if batch {
					out.add(f.text("batch", x, QIdx{}))
				} else {
					out.add(f.text("res", x, QIdx{}))
				}
			}
			res := out.freeze()
			if unk || res.Len() == 0 {
				return res.Union(ValUNK)
			}
			return res
		}
		if m != "получить" && m != "get" {
			return ValNONE
		}
		info := f.heap(v)
		return valKnown(info, info.elems.freeze())
	case "tab":
		return f.tabMethod(ctx, v.Src, m, args, env)
	case "res":
		switch m {
		case "выбрать", "select":
			return vsetOf(f.text("sel", v.S, v.Idx))
		case "выгрузить", "unload":
			return vsetOf(valSrc("tab", f.text("q", v.S, v.Idx)))
		}
		return ValNONE
	case "sel":
		if m == "выбрать" || m == "select" {
			return vsetOf(v)
		}
		return ValNONE
	case "elems":
		if m == "получить" || m == "get" {
			return v.Set
		}
		return ValNONE
	case "s", "type", "recset", "moves", "kv", "batch":
		return ValNONE
	}
	return ValUNK
}

func (f *ValFlow) tabMethod(ctx *valCtx, src *Val, m string, args []bsl.Expr, env *venv) *VSet {
	switch m {
	case "найтистроки", "findrows":
		return vsetOf(valElems(vsetOf(valSrc("row", src))))
	case "найти", "find", "получить", "get", "добавить", "add", "вставить", "insert":
		return vsetOf(valSrc("row", src))
	case "скопировать", "copy", "выгрузить", "unload":
		return vsetOf(valSrc("tab", src))
	case "выгрузитьколонку", "unloadcolumn":
		var names []string
		if len(args) > 0 && args[0] != nil {
			names = valConsts(f.ev(ctx, args[0], env, -1))
		}
		ss := &vacc{}
		for _, x := range names {
			ss.add(valS("s", py.Lower(x)))
		}
		got := f.each(ss.freeze(), func(v *Val) *VSet { return f.col(src, v.S) })
		if len(names) == 0 {
			got = ValUNK
		}
		return vsetOf(valElems(got))
	}
	return ValNONE
}

// heap – что в Массиве, Структуре, Соответствии, Таблице, Запросе: аргументы конструктора и операторы процедуры, где
// получатель – он.
func (f *ValFlow) heap(hv *Val) *valHeapInfo {
	return f.memo("h"+hv.key, func() any {
		info := newHeapInfo()
		f.building[hv.key] = info
		defer delete(f.building, hv.key)
		f.fillHeap(hv, info)
		return info
	}, func() any { return f.building[hv.key] }).(*valHeapInfo) // наполняется сейчас: что уже есть
}

// aliases – переменные процедуры, в которых может оказаться коллекция, начиная с names: они и всё, во что её кладут.
func (f *ValFlow) aliases(fp *ValProc, names *valMine) *valMine {
	k := valPK{fp, names.key}
	if got, ok := f.aliasesM[k]; ok {
		return got
	}
	has := map[string]bool{}
	for n := range names.has {
		has[n] = true
	}
	grow := len(has) > 0
	for grow {
		grow = false
		for _, st := range fp.Stmts {
			v, ok := "", false
			var carries func() bool
			switch s := st.S.(type) {
			case *bsl.Set:
				v, ok = valRoot(s.Target)
				carries = func() bool { return valCarries(s.Value, has) }
			case *bsl.Each:
				v, ok = s.Var, true
				carries = func() bool { return valCarries(s.Coll, has) }
			case *bsl.Call:
				if c, m, fill := valFillCall(s); fill {
					v, ok = valRoot(m.X)
					carries = func() bool { return valCarriesArgs(c.Args, has) }
				} else if c, cp := valCopyCall(s); cp && len(c.Args) > 0 {
					v, ok = valRoot(c.Args[0])
					carries = func() bool { return valCarriesArgs(c.Args[1:], has) }
				} else {
					continue
				}
			default:
				continue
			}
			if ok && v != "" && !has[v] && carries() {
				has[v] = true
				grow = true
			}
		}
	}
	out := &valMine{has: has, key: valMineKey(has)}
	f.aliasesM[k] = out
	return out
}

// escapes – вызовы процедуры, где коллекция из переменных mine (или выражения nw) может уйти аргументом в процедуру
// конфигурации или метод; без вывода значений.
func (f *ValFlow) escapes(fp *ValProc, mine *valMine, nw bsl.Expr) []valEsc {
	k := valPK{fp, mine.key + "\x01" + valPtr(nw)}
	if got, ok := f.escs[k]; ok {
		return got
	}
	var out []valEsc
	for _, c := range f.Calls(fp) {
		switch x := c.Call.Fn.(type) {
		case *bsl.N:
			if fp.Module.Proc(x.Key) == nil {
				continue
			}
		case *bsl.M:
			if valFills[x.Key] {
				continue // Добавить/Вставить (scanHeap)
			}
		default:
			continue
		}
		var js []int
		for j, a := range c.Call.Args {
			if a != nil && (valCarries(a, mine.has) || nw != nil && valHas(a, nw)) {
				js = append(js, j)
			}
		}
		if len(js) > 0 {
			out = append(out, valEsc{c.I, c.Call, js})
		}
	}
	f.escs[k] = out
	return out
}

func valPtr(e bsl.Expr) string {
	if e == nil {
		return "-"
	}
	return string(venc{}.num(int(reflect.ValueOf(e).Pointer())))
}

// targets – процедуры конфигурации, которые может вызвать вызов оператора i, и есть ли неизвестная.
func (f *ValFlow) targets(ctx *valCtx, i int, callee bsl.Expr, env *venv) ([]*ValProc, bool) {
	fp := ctx.fp
	if n, ok := callee.(*bsl.N); ok {
		if p := f.proc(fp.Path, fp.Side, n.Key); p != nil {
			return []*ValProc{p}, false
		}
		return nil, false
	}
	m := callee.(*bsl.M)
	var out []*ValProc
	unknown := false
	for _, v := range f.stmtValue(ctx, i, m.X, env).Items() {
		k := v.Tag
		if k == "param" || k == "pv" || k == "?" || (k == "mgr" || k == "obj") && v.T.Name == "*" {
			unknown = true
			continue
		}
		path := ""
		switch k {
		case "mgr":
			path = f.module(v.T, "ManagerModule")
		case "obj":
			path = f.module(v.T, "ObjectModule")
		case "cmod", "form":
			path = v.S
		}
		if path != "" {
			if p := f.proc(path, f.side(path, fp.Side), m.Key); p != nil {
				out = append(out, p)
			}
		}
	}
	return out, unknown
}

// reaches – коллекция hv или её строка – среди значений vals или внутри коллекций из них.
func (f *ValFlow) reaches(vals *VSet, hv *Val, depth int) bool {
	for _, v := range vals.Items() {
		if v.key == hv.key || v.Tag == "row" && v.Src.key == hv.key {
			return true
		}
		if v.Tag == "heap" && depth > 0 {
			info := f.heap(v)
			if f.reaches(info.elems.freeze(), hv, depth-1) {
				return true
			}
			for _, a := range info.fields.Values() {
				if f.reaches(a.freeze(), hv, depth-1) {
					return true
				}
			}
			for _, a := range info.cols.Values() {
				if f.reaches(a.freeze(), hv, depth-1) {
					return true
				}
			}
		}
	}
	return false
}

// stmtValue – значение выражения e оператора i – один раз на процедуру и аргументы.
func (f *ValFlow) stmtValue(ctx *valCtx, i int, e bsl.Expr, env *venv) *VSet {
	// ключ – string(venc{'s'}.raw(id).num(i)) + valPtr(e): сначала в буфере (уже посчитанное – без строки ключа и
	// замыканий memo; ключ с ключом контекста – сотни байт на каждое выражение)
	k := append(f.kb[:0], 's')
	k = k.raw(ctx.id).num(i)
	if e == nil {
		k = append(k, '-')
	} else {
		k = k.num(int(reflect.ValueOf(e).Pointer()))
	}
	f.kb = k
	if got, ok := f.cache[string(k)]; ok {
		return got.(*VSet)
	}
	return f.memo(string(k), func() any { return f.ev(ctx, e, env, -1) }, func() any { return ValNONE }).(*VSet)
}

func (f *ValFlow) fillHeap(hv *Val, info *valHeapInfo) {
	al := f.allocs[hv.key]
	ctx, e, env := al.ctx, al.e, al.env
	var args []bsl.Expr
	switch x := e.(type) {
	case *bsl.New:
		args = x.Args
	case *bsl.F:
		args = x.Args
	}
	kind := hv.S2
	switch {
	case hv.Src != nil: // копия результата функции (rebased): её содержимое
		base := f.heap(hv.Src)
		info.elems.addSet(base.elems.freeze())
		info.keys.addSet(base.keys.freeze())
		for t := range base.texts {
			info.texts[t] = true
		}
		for k, a := range base.fields.All() {
			c := &vacc{}
			c.addSet(a.freeze())
			info.fields.Set(k, c)
		}
		info.open = base.open
		for k, a := range base.cols.All() {
			c := &vacc{}
			c.addSet(a.freeze())
			info.cols.Set(k, c)
		}
		info.fills = slices.Clone(base.fills)
	case kind == "структура" && len(args) > 0:
		var names []string
		if args[0] != nil {
			names = valConsts(f.ev(ctx, args[0], env, -1))
		}
		if len(names) > 0 {
			for n, key := range strings.Split(names[0], ",") {
				acc := heapAcc(info.fields, py.Lower(py.Strip(key))) // поле – до значения, как setdefault Python
				val := ValNONE
				if n+1 < len(args) && args[n+1] != nil {
					val = f.ev(ctx, args[n+1], env, -1)
				}
				acc.addSet(val)
			}
		}
	case kind == "запрос" && len(args) > 0 && args[0] != nil:
		for _, t := range valTexts(f.ev(ctx, args[0], env, -1)) {
			info.texts[t] = true
		}
	}
	fp := ctx.fp
	at, ok := hv.Place.N, hv.Place.Tag == ""
	if !ok {
		at, ok = fp.placeAt[e]
	}
	if ok {
		var mine []string
		if got, ok := valHolder(fp.Stmts[at].S); ok && got != "" {
			mine = append(mine, got)
		}
		f.scanHeap(hv, info, ctx, f.aliases(fp, valMineOf(mine...)), e, 0, map[string]bool{})
	}
	delete(info.texts, "")
}

// scanHeap – операторы процедуры ctx, которые меняют коллекцию hv: получатель – из переменных mine. Ушла аргументом в
// процедуру конфигурации – так же по ней (параметр и его псевдонимы); в неизвестную – содержимое неполное (open).
func (f *ValFlow) scanHeap(hv *Val, info *valHeapInfo, ctx *valCtx, mine *valMine, nw bsl.Expr, depth int,
	seen map[string]bool) {
	kind := hv.S2
	ev := func(a bsl.Expr, en *venv) *VSet {
		if a == nil {
			return ValNONE
		}
		return f.ev(ctx, a, en, -1)
	}
	fp := ctx.fp
	row := valSrc("row", hv)
	for _, i := range f.plan(fp, mine) {
		st := fp.Stmts[i]
		senv := st.Env
		if s, ok := st.S.(*bsl.Set); ok {
			var tx bsl.Expr
			switch t := s.Target.(type) {
			case *bsl.M:
				tx = t.X
			case *bsl.I:
				tx = t.X
			}
			recv := f.stmtValue(ctx, i, tx, senv)
			if recv.Has(hv) {
				val := ev(s.Value, senv)
				if t, ok := s.Target.(*bsl.M); ok {
					heapAcc(info.fields, t.Key).addSet(val)
					if kind == "запрос" && (t.Key == "текст" || t.Key == "text") {
						for _, x := range valTexts(val) {
							info.texts[x] = true
						}
					}
				} else {
					idx := ev(s.Target.(*bsl.I).Index, senv)
					for _, key := range valConsts(idx) {
						heapAcc(info.fields, py.Lower(key)).addSet(val)
					}
					info.keys.addSet(idx)
					info.elems.addSet(val)
				}
			}
			if t, ok := s.Target.(*bsl.M); ok && recv.Has(row) {
				heapAcc(info.cols, t.Key).addSet(ev(s.Value, senv))
			}
			continue
		}
		call := st.S.(*bsl.Call).X.(*bsl.F)
		cargs := call.Args
		if m, ok := call.Fn.(*bsl.M); ok && valFills[m.Key] && f.stmtValue(ctx, i, m.X, senv).Has(hv) {
			vals := make([]*VSet, len(cargs))
			for j, a := range cargs {
				vals[j] = ev(a, senv)
			}
			if kind == "массив" && len(vals) > 0 {
				info.elems.addSet(vals[len(vals)-1])
			} else if (kind == "структура" || kind == "соответствие") && len(vals) > 0 {
				val := ValNONE
				if len(vals) > 1 {
					val = vals[1]
				}
				for _, key := range valConsts(vals[0]) {
					heapAcc(info.fields, py.Lower(key)).addSet(val)
				}
				info.keys.addSet(vals[0])
				info.elems.addSet(val)
			}
		} else if n, ok := call.Fn.(*bsl.N); ok && valCopyProps[n.Key] && len(cargs) > 1 && cargs[1] != nil &&
			f.stmtValue(ctx, i, cargs[0], senv).Has(row) {
			info.fills = append(info.fills, valFill{ctx, cargs[1], senv})
		}
	}
	for _, esc := range f.escapes(fp, mine, nw) {
		cargs := esc.call.Args
		senv := fp.Stmts[esc.i].Env
		procs, unknown := f.targets(ctx, esc.i, esc.call.Fn, senv)
		type mover struct {
			p  *ValProc
			pm *valMine
		}
		var keep []mover
		for _, p := range procs { // только читает – не смотрим
			if pm, ok := f.moversOf(p, esc.js); ok {
				keep = append(keep, mover{p, pm})
			}
		}
		if len(keep) == 0 && !unknown {
			continue
		}
		binds := make([]*VSet, len(cargs))
		for j, a := range cargs {
			if a != nil {
				binds[j] = f.stmtValue(ctx, esc.i, a, senv)
			}
		}
		reached := false
		for _, j := range esc.js {
			if f.reaches(binds[j], hv, 2) {
				reached = true
				break
			}
		}
		if !reached {
			continue
		}
		info.open = info.open || unknown || len(keep) > 0 && depth >= valScanDepth
		if depth >= valScanDepth {
			continue
		}
		for _, mv := range keep {
			c := f.ctxOf(mv.p, binds, true)
			if !seen[c.ck] {
				seen[c.ck] = true
				f.scanHeap(hv, info, c, mv.pm, nil, depth+1, seen)
			}
		}
	}
}
