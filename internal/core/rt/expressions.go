// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/rt/expressions.py
package rt

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// expressionsState – поля раздела expressions, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type expressionsState struct {
	// uidTexts – uid_texts: текст GUID нового УникальногоИдентификатора по порядку первого обращения (ToStr)
	uidTexts map[string]string
}

// exprManagerNames – _MANAGER_NAMES: Справочники, Документы ... – менеджеры объектов.
var exprManagerNames = func() map[string]bool {
	out := map[string]bool{}
	for _, k := range base.Managers.Keys() {
		for _, w := range splitNames(k) {
			out[w] = true
		}
	}
	return out
}()

// exprFoNames – имена встроенной функции ПолучитьФункциональнуюОпцию (_BUILTINS – одна функция на все имена).
var exprFoNames = map[string]bool{"получитьфункциональнуюопцию": true, "getfunctionaloption": true,
	"получитьфункциональнуюопциюинтерфейса": true, "getinterfacefunctionaloption": true,
	"получитьфункциональнуюопциюформы": true, "getformfunctionaloption": true}

// exprUUID – re.fullmatch(r"[0-9a-f-]{36}") у Строка(УникальныйИдентификатор).
var exprUUID = pyre.MustCompile(`[0-9a-f-]{36}`, 0)

// exprChars – Символы.ПС, ВК, Таб, НПП.
var exprChars = map[string]string{"пс": "\n", "lf": "\n", "вк": "\r", "cr": "\r", "таб": "\t", "tab": "\t",
	"нпп": "\u00a0", "nbsp": "\u00a0"}

// setNames – _SET_NAMES: имя в модуле набора записей → свойство набора ("" – сам набор).
var setNames = map[string]string{"этотобъект": "", "thisobject": "", "отбор": "отбор", "filter": "отбор",
	"дополнительныесвойства": "дополнительныесвойства", "additionalproperties": "дополнительныесвойства",
	"обменданными": "обменданными", "dataexchange": "обменданными", "записывать": "записывать",
	"write": "записывать"}

// OutOfRange – OUT_OF_RANGE: ошибка платформы (Engine.outOfRange).
const OutOfRange = "Индекс находится за границами диапазона"

// rowsGuard – _rows_guard: строк табличной части не меньше n (refine_rows); после слияния путей, из которых проверял
// один, – неизвестно: не защищает.
func rowsGuard(v base.Value) int64 {
	if n, ok := v.(int64); ok {
		return n
	}
	return 0
}

// Assumptions – assumptions: допущения сценария (facts["assume"]: значения перебора правки, impact) → {(вид модуля,
// тип, имя объекта или общего модуля в нижнем регистре): {ключ выражения (bsl.ExprKey): значение}} – на весь модуль:
// значение выражения о данных не зависит от того, какая процедура его вычисляет (правка выносит код в новые
// процедуры). Значение – как у данных сценария: булево, число, {"date": ГГГГММДДччммсс}, {"type": "ДокументСсылка.Имя"}
// – тип (значение ТипЗнч), «заполнено», None – пусто, «Перечисление.Вид.Значение» и предопределённое.
func Assumptions(items []Assumption) map[ModKey]map[string]base.Value {
	out := map[ModKey]map[string]base.Value{}
	for _, x := range items {
		k := ModKey{x.Module[0], x.Module[1], py.Lower(x.Module[2])}
		vals := out[k]
		if vals == nil {
			vals = map[string]base.Value{}
			out[k] = vals
		}
		for key, v := range x.Values.All() {
			vals[key] = assumedOf(v)
		}
	}
	return out
}

// assumedOf – значение допущения (assumptions): дата, тип, предопределённое, иначе _loose.
func assumedOf(v any) base.Value {
	if d, ok := v.(*Dict); ok {
		if x, ok := d.Get("date"); ok {
			s, ok := x.(string)
			if !ok {
				s = py.Str(x)
			}
			return &base.Date{S: s}
		}
		if x, ok := d.Get("type"); ok {
			s, _ := x.(string)
			return &base.TypeV{Name: base.TypeName(s)}
		}
		if x, ok := d.Get("str"); ok && base.Ext {
			s, _ := x.(string)
			return s // (base.Ext) строка, которую _loose прочтёт иначе («00037»): flows/ext_witness_const.go
		}
	}
	if s, ok := v.(string); ok && strings.Count(s, ".") == 2 {
		return base.Predefined(s)
	}
	return base.Loose(v)
}

// Eval – eval.
func (e *Engine) Eval(x bsl.Expr, st *base.State) base.Value {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	return e.eval0(x, st)
}

// eval0 – тело Eval: отдельно, чтобы defer у Eval был встроенным (при множестве return компилятор кладёт defer в
// стек кадра, а это дорого на каждом выражении).
func (e *Engine) eval0(x bsl.Expr, st *base.State) base.Value {
	switch x := x.(type) {
	case *bsl.C:
		return x.V
	case *bsl.N:
		v := e.Name(x.Key, st)
		if len(e.AssumeValues) > 0 && base.Unknown(v) {
			return e.assumedValue(x, v)
		}
		if base.Ext && len(e.AssumeValues) > 0 {
			if a, ok := e.extAssumeFormState(x, v); ok {
				return a // (base.Ext) Модифицированность формы и т. п.: ext_assume_form_state.go
			}
			v = e.assumeKnown(x, v) // (base.Ext) код знает значение: допущение сужает «одно из» (ext_assume_seen.go)
		}
		return v
	case *bsl.M:
		obj := e.Eval(x.X, st)
		if base.Ext {
			if obj == nil {
				e.extNotObject(x.X, x.Name, st) // (base.Ext) свойство Неопределено: ext_arith_undef.go
			}
			e.extPrimMember(x.X, obj, x.Name, false, st) // (base.Ext) реквизит простого типа: ext_prim_member.go
		}
		v := e.Member(obj, x.Key, x.Name, st)
		if len(e.AssumeValues) > 0 && base.Unknown(v) {
			return e.assumedValue(x, v)
		}
		if base.Ext && len(e.AssumeValues) > 0 {
			if a, ok := e.extAssumeScenRow(obj, x, st); ok {
				return a // (base.Ext) поле строки из данных сценария: ext_assume_scen_row.go
			}
			if a, ok := e.extAssumeFormState(x, v); ok {
				return a // (base.Ext) ЭтаФорма.Модифицированность и т. п.: ext_assume_form_state.go
			}
			v = e.assumeKnown(x, v) // (base.Ext) код знает значение: допущение сужает «одно из» (ext_assume_seen.go)
		}
		return v
	case *bsl.F:
		if base.Ext && len(e.AssumeValues) > 0 && e.extWriteFailed(x) {
			return false // (base.Ext) «при Записать() = Ложь» – запись не состоялась: ext_form_write.go
		}
		v := e.Call(x.Fn, x.Args, st)
		if len(e.AssumeValues) > 0 && base.Unknown(v) {
			v = e.assumedValue(x, v)
			if base.Ext {
				v = e.assumeRow(x, v, st) // (base.Ext) «Следующий() = Истина» – одна строка (ext_assume_rows.go)
			}
		} else if base.Ext && len(e.AssumeValues) > 0 {
			if a, ok := e.extAssumeOwnCall(x, v); ok {
				v = a // (base.Ext) булево допущение вызова своей функции – вместо вычисленного (ext_assume_call.go)
			} else {
				v = e.assumeKnown(x, v) // (base.Ext) код знает значение: допущение сужает «одно из» (ext_assume_seen.go)
			}
		}
		if e.Assume {
			e.EvCache[x] = v // допущение по условию (assume_truth) берёт вычисленное, не исполняет снова
		}
		return v
	case *bsl.I:
		return e.Index(e.Eval(x.X, st), e.Eval(x.Index, st), st)
	case *bsl.And:
		return e.exprAndOr(x, x.A, x.B, false, st)
	case *bsl.Or:
		return e.exprAndOr(x, x.A, x.B, true, st)
	case *bsl.Not:
		if a, ok := base.Truth(e.extCond(x.X, e.Eval(x.X, st), st)).(bool); ok {
			return !a
		}
		return base.U
	case *bsl.Op:
		a, b := e.Eval(x.A, st), e.Eval(x.B, st)
		if base.Ext && (a == nil || b == nil) {
			e.extArithUndef(x, a, b, st) // (base.Ext) Неопределено в арифметике: ext_arith_undef.go
		}
		return e.Binop(x.Sign, a, b)
	case *bsl.Neg:
		v := e.Eval(x.X, st)
		if base.Num(v) {
			return base.Neg(v)
		}
		return base.U
	case *bsl.Cond:
		d0 := len(e.DepLog)
		c := base.Truth(e.extCond(x.If, e.Eval(x.If, st), st))
		if d0 < len(e.DepLog) { // входы условия остаются в журнале выражения: значение от них зависит
			keep := append([]Dep(nil), e.DepLog[d0:]...)
			e.CondSeen(d0, c)
			e.DepLog = append(e.DepLog, keep...)
		}
		if c == base.U && e.Assume {
			c = e.AssumeCond(e.CurLine, "?()", nil, nil)
		}
		if b, ok := c.(bool); ok {
			if b {
				return e.Eval(x.Then, st)
			}
			return e.Eval(x.Else, st)
		}
		return e.Rt().Jv(e.Eval(x.Then, st), e.Eval(x.Else, st))
	case *bsl.New:
		return e.exprNew(x.Type, e.exprVals(x.Args, st), st)
	case *bsl.NewD:
		vals := e.exprVals(x.Args, st)
		if len(vals) > 0 {
			if s, ok := vals[0].(string); ok {
				return e.exprNew(py.Lower(s), vals[1:], st)
			}
		}
		return base.U
	case *bsl.D:
		return &base.Date{S: x.Digits}
	case *bsl.Null:
		return base.NULL
	}
	return base.U
}

// assumedValue – assumed_value: значение v, которого исполнитель не знает (переменная, параметр, свойство чужого
// объекта, поле выборки, вызов), – допущение сценария для этого выражения в этом модуле (Assumptions), иначе v.
// Известное допущение не перекрывает: прогон «при ...» не противоречит тому, что код вычислил сам.
func (e *Engine) assumedValue(x bsl.Expr, v base.Value) base.Value {
	if len(e.Stack) == 0 {
		return v
	}
	ctx := e.Stack[len(e.Stack)-1].Ctx
	got, ok := e.assumeOf[ctx]
	if !ok {
		name := ctx.Obj
		if name == "" {
			name = ctx.Name
		}
		got = e.AssumeValues[ModKey{ctx.Kind, ctx.Type, py.Lower(name)}]
		if e.assumeOf == nil {
			e.assumeOf = map[*base.ModuleCtx]map[string]base.Value{}
		}
		e.assumeOf[ctx] = got
	}
	if len(got) == 0 {
		return v
	}
	k := bsl.ExprKey(x)
	if a, ok := got[k]; ok {
		if e.assumeSeen != nil { // (base.Ext) допущение подставлено (ext_assume_seen.go)
			e.assumeSeen.use(AssumeAt{e.assumeMod(), k})
		}
		return a
	}
	return v
}

// exprVals – значения аргументов «Новый» (пропущенный – None).
func (e *Engine) exprVals(a []bsl.Expr, st *base.State) []base.Value {
	out := make([]base.Value, len(a))
	for i, x := range a {
		if x != nil {
			out[i] = e.Eval(x, st)
		}
	}
	return out
}

// exprAndOr – «И» (stop = Ложь) и «Или» (stop = Истина) ветки eval.
func (e *Engine) exprAndOr(x, xa, xb bsl.Expr, stop bool, st *base.State) base.Value {
	// «А И Б» при ложном Б (у «Или» – истинном), А истинно или неизвестно: итог от А не зависит – входы А уходят из
	// журнала выражения, иначе мастер считает, что их переворот меняет итог
	d0, f0 := len(e.DepLog), len(e.FoLog)
	a := base.Truth(e.extCond(xa, e.Eval(xa, st), st))
	if ab, ok := a.(bool); ok && ab == stop {
		// Б не вычисляется (как у платформы); если Б – опция и итог дала бы та же, итог от А не зависит
		if p := e.exprPeekFo(xb); p.Ok && p.V == stop {
			e.DepLog, e.FoLog = e.DepLog[:d0], e.FoLog[:f0]
		}
		e.Ops[x] = [2]base.Value{a, nil}
		return stop
	}
	d1, f1 := len(e.DepLog), len(e.FoLog)
	var b base.Value
	if a == base.U && e.MayAct(xb) {
		b = e.exprEvalUnsure(xa, xb, stop, st)
	} else {
		b = base.Truth(e.extCond(xb, e.Eval(xb, st), st))
	}
	bb, bok := b.(bool)
	if bok && bb == stop {
		e.DepLog = append(e.DepLog[:d0], e.DepLog[d1:]...)
		e.FoLog = append(e.FoLog[:f0], e.FoLog[f1:]...)
	}
	e.Ops[x] = [2]base.Value{a, b} // значения частей – уточнению по ветке условия (refine)
	if ab, ok := a.(bool); ok && ab == !stop {
		return b
	}
	if bok && bb == stop {
		return stop
	}
	return base.U
}

// MayAct – may_act: В выражении есть вызов процедуры конфигурации – своей или глобальной (имя – не функция платформы),
// общего модуля, модуля менеджера: её исполнение меняет состояние и журнал.
func (e *Engine) MayAct(x bsl.Expr) bool {
	if x == nil {
		return false
	}
	if f, ok := x.(*bsl.F); ok {
		switch c := f.Fn.(type) {
		case *bsl.N:
			if _, ok := base.Builtins[c.Key]; !ok {
				return true
			}
		case *bsl.M:
			if n, ok := c.X.(*bsl.N); ok && e.Catalog.Common.Has(n.Key) {
				return true
			}
			if m, ok := c.X.(*bsl.M); ok {
				if n, ok := m.X.(*bsl.N); ok && exprManagerNames[n.Key] {
					return true
				}
			}
		}
	}
	var buf [4]bsl.Expr
	for _, k := range exprKidsTo(buf[:0], x) {
		if e.MayAct(k) {
			return true
		}
	}
	return false
}

// exprKids – части выражения, которые обходит рекурсия по кортежу Python (элементы e[1:] – кортежи и списки).
func exprKids(x bsl.Expr) []bsl.Expr { return exprKidsTo(nil, x) }

// exprKidsTo – exprKids, дописанные к out (MayAct – в буфер на стеке: обход – на каждом условии).
func exprKidsTo(out []bsl.Expr, x bsl.Expr) []bsl.Expr {
	switch x := x.(type) {
	case *bsl.M:
		return append(out, x.X)
	case *bsl.I:
		return append(out, x.X, x.Index)
	case *bsl.F:
		return append(append(out, x.Fn), x.Args...)
	case *bsl.New:
		return append(out, x.Args...)
	case *bsl.NewD:
		return append(out, x.Args...)
	case *bsl.Cond:
		return append(out, x.If, x.Then, x.Else)
	case *bsl.And:
		return append(out, x.A, x.B)
	case *bsl.Or:
		return append(out, x.A, x.B)
	case *bsl.Not:
		return append(out, x.X)
	case *bsl.Neg:
		return append(out, x.X)
	case *bsl.Op:
		return append(out, x.A, x.B)
	}
	return out
}

// exprEvalUnsure – eval_unsure: «А И Б» (у «Или» – так же) при неизвестном А, в Б – вызов: путь, где Б не вычислялось
// (А решило итог), и путь с Б – под неизвестным условием, в каждом А уточнено; потом пути сливаются. Исключение
// платформы в Б обрывает только путь с Б.
func (e *Engine) exprEvalUnsure(xa, xb bsl.Expr, stop bool, st *base.State) base.Value {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	skip := st.Fork()
	e.Refine(xa, stop, skip)
	e.Refine(xa, !stop, st)
	e.Uncertain++
	e.UnsurePush(e.CurLine, false) // события Б – «при некоторых данных» из-за этого условия (журнал: under)
	var b base.Value
	var r *base.Raise
	func() {
		defer func() {
			e.Uncertain--
			e.UnsurePop()
		}()
		r = stmtTry(func() { b = base.Truth(e.Eval(xb, st)) })
		if r != nil {
			if e.Trace != nil && !r.Refused {
				e.Trace.Frontier("исключение платформы: " + r.What)
			}
			st.Become(skip)
		}
	}()
	if r != nil {
		return stop
	}
	st.Become(e.Join(st, skip))
	return b
}

// exprPeekFo – peek_fo: значение выражения без исполнения и журнала, если это функциональная опция без параметров
// (ПолучитьФункциональнуюОпцию("Имя"), в том числе под «Не»); иначе Ok = false.
func (e *Engine) exprPeekFo(x bsl.Expr) OptBool {
	if n, ok := x.(*bsl.Not); ok {
		v := e.exprPeekFo(n.X)
		if !v.Ok {
			return v
		}
		return OptBool{!v.V, true}
	}
	if f, ok := x.(*bsl.F); ok {
		if c, ok := f.Fn.(*bsl.N); ok && exprFoNames[c.Key] && len(f.Args) == 1 && f.Args[0] != nil {
			if k, ok := f.Args[0].(*bsl.C); ok {
				if s, ok := k.V.(string); ok {
					if b, ok := e.FoValue(s).(bool); ok {
						return OptBool{b, true}
					}
					return OptBool{}
				}
			}
		}
	}
	return OptBool{}
}

// ModuleName – module_name: Имя – не локальная переменная процедуры модуля ctx: реквизит или переменная формы, объекта,
// значение перечисления в модуле его менеджера, глобальное имя, общий модуль.
func (e *Engine) ModuleName(key string, ctx *base.ModuleCtx, st *base.State) bool {
	if ctx.Kind == "form" {
		if st.Mod.Has(key) || key == "условноеоформление" || key == "conditionalappearance" || key == "имяформы" ||
			key == "formname" {
			return true
		}
		if g, ok := e.FormNames[key]; ok && g != nil {
			return true
		}
	}
	if ctx.Kind == "object" {
		if _, ok := ctx.Var(key); ok {
			return true
		}
		if key == "этотобъект" || key == "thisobject" || st.Obj.Has(base.Get(base.StdAlias, key, key)) {
			return true
		}
	}
	if ctx.Kind == "recordset" {
		if _, ok := ctx.Var(key); ok {
			return true
		}
		if key == "этотобъект" || key == "thisobject" || RecsetProp(key, st) != base.Missing {
			return true
		}
	}
	if ctx.Kind == "manager" && ctx.Type == "Enum" && ctx.Obj != "" {
		for _, x := range e.EnumList(ctx.Obj) {
			if py.Lower(x[0]) == key {
				return true
			}
		}
	}
	if ctx.Kind == "recordset" {
		if _, ok := ctx.Var(key); ok {
			return true
		}
		if _, ok := setNames[key]; ok && st.Obj.Has("\x00set") {
			return true
		}
	}
	_, g := e.Globals[key]
	return g || e.Catalog.Common.Has(key)
}

// stmtTop – st.frames[-1].
func stmtTop(st *base.State) *base.Vars {
	if st.NFrames() == 0 {
		py.Throw("IndexError", "list index out of range")
	}
	return st.Frame()
}

// Name – name: Имя по контексту модуля: локальные → реквизиты формы (модуль формы) или переменные и реквизиты объекта
// (модуль объекта) → глобальные имена; иначе – общий модуль или неизвестное имя (Sp module).
// Крючок потока данных (flow.HOOKS): с потоком данных – обёртка Flow, иначе тело раздела.
func (e *Engine) Name(key string, st *base.State) base.Value {
	if e.Trace != nil && e.Trace.Flow != nil {
		return e.Trace.Flow.Name(key, st)
	}
	return e.name0(key, st)
}

// name0 – name без потока данных (тело метода Python).
func (e *Engine) name0(key string, st *base.State) base.Value {
	if v, ok := stmtTop(st).Get(key); ok {
		return v
	}
	ctx := e.Ctx()
	switch {
	case ctx.Kind == "form":
		if v, ok := st.Mod.Get(key); ok {
			if e.Journal != JournalOff {
				e.AttrSeen("mod", key, v)
			}
			return v
		}
		if key == "условноеоформление" || key == "conditionalappearance" {
			return e.Ca
		}
		if key == "имяформы" || key == "formname" {
			return e.FormFullName()
		}
		if g, ok := e.FormNames[key]; ok && g != nil {
			return g
		}
	case ctx.Kind == "recordset":
		// модуль набора записей регистра: ЭтотОбъект – набор, его свойства (Отбор, ДополнительныеСвойства,
		// ОбменДанными) – без «ЭтотОбъект.»: набор примера (sample_regs.recsetEvent) или набор движений под exact
		// (posting.set_event: и Записывать)
		if k, ok := ctx.Var(key); ok {
			v, _ := st.Mod.Get(k)
			return v
		}
		rs, _ := st.Obj.Get("\x00set")
		if rs != nil {
			if p, ok := setNames[key]; ok {
				if p == "" {
					return rs
				}
				got, ok := st.R(rs.(*base.Coll)).P().Get(p)
				if !ok {
					py.Throw("KeyError", py.ReprStr(p))
				}
				return got.V
			}
		} else if key == "этотобъект" || key == "thisobject" {
			if v, ok := st.Obj.Get("\x00this"); ok {
				return v
			}
			return base.U
		} else if got := RecsetProp(key, st); got != base.Missing {
			return got
		}
	case ctx.Kind == "object":
		if k, ok := ctx.Var(key); ok {
			v, _ := st.Mod.Get(k)
			return v
		}
		if key == "этотобъект" || key == "thisobject" {
			return &base.Sp{Kind: "obj"}
		}
		if key == "движения" || key == "registerrecords" {
			if mv, ok := st.Obj.Get("\x00movements"); ok {
				if c, ok := mv.(*base.Coll); ok {
					return c // проведение объекта набора примера (setobjPost)
				}
			}
			if e.Movements && e.MovOwn(ctx) {
				return e.MovColl(st) // режим движений: наборы записей регистров документа
			}
			e.MovementsTouched(ctx) // движения объекта ядро не ведёт: записи его регистров неизвестны
		}
		k := base.Get(base.StdAlias, key, key)
		if v, ok := st.Obj.Get(k); ok {
			if e.Journal != JournalOff {
				e.AttrSeen("obj", k, v)
			}
			return v
		}
	case ctx.Kind == "manager" && ctx.Type == "Enum" && ctx.Obj != "":
		// модуль менеджера перечисления: свойства менеджера – значения перечисления – без его имени
		for _, x := range e.EnumList(ctx.Obj) {
			if py.Lower(x[0]) == key {
				pres := x[1]
				if pres == "" {
					pres = source.Humanize(x[0])
				}
				return &base.Ref{Kind: "enum", Type: "перечислениессылка." + py.Lower(ctx.Obj), Name: key, Pres: pres}
			}
		}
	}
	if g, ok := e.Globals[key]; ok {
		return g
	}
	if e.Catalog.Common.Has(key) {
		return &base.Sp{Kind: "cmod", Name: key}
	}
	return &base.Sp{Kind: "module", Name: key}
}

// exprQual – dict(v.quals)[k]: последний квалификатор с ключом k.
func exprQual(td *base.TypeDesc, k string) (base.Value, bool) {
	var v base.Value
	ok := false
	for _, q := range td.Quals {
		if q.K == k {
			v, ok = q.V, true
		}
	}
	return v, ok
}

// itemName – it["name"] if it else props.get("\x00name", def).
func exprItemName(it *base.FormItem, props *Dict, def base.Value) base.Value {
	if it != nil {
		return it.Name
	}
	if v, ok := props.Get("\x00name"); ok {
		return v
	}
	return def
}

// Member – member.
// Крючок потока данных (flow.HOOKS): с потоком данных – обёртка Flow, иначе тело раздела.
func (e *Engine) Member(v base.Value, key, text string, st *base.State) base.Value {
	if e.Trace != nil && e.Trace.Flow != nil {
		return e.Trace.Flow.Member(v, key, text, st)
	}
	return e.member0(v, key, text, st)
}

// member0 – member без потока данных (тело метода Python).
func (e *Engine) member0(v base.Value, key, text string, st *base.State) base.Value {
	rt := e.Rt()
	switch x := v.(type) {
	case *base.TypeDesc:
		kind, ok := base.TdQuals.Get(key)
		if !ok {
			break
		}
		// квалификаторы описания типов: известные – из описания (Новый ОписаниеТипов, определяемый тип), иначе
		// неизвестны
		if d, ok := exprQual(x, "digits"); kind == "numq" && ok {
			f, ok := exprQual(x, "fraction")
			if !ok {
				f = int64(0)
			}
			return rt.Pobj("numq", []base.NV{{N: "Разрядность", V: d}, {N: "РазрядностьДробнойЧасти", V: f},
				{N: "ДопустимыйЗнак", V: &base.SysVal{Enum: "допустимыйзнак", Name: "любой"}}}, false)
		}
		if l, ok := exprQual(x, "length"); kind == "strq" && ok {
			return rt.Pobj("strq", []base.NV{{N: "Длина", V: l},
				{N: "ДопустимаяДлина", V: &base.SysVal{Enum: "допустимаядлина", Name: "переменная"}}}, false)
		}
		if dt, ok := exprQual(x, "datetime"); kind == "dateq" && ok {
			parts := "дата"
			if truthy(dt) {
				parts = "датавремя"
			}
			return rt.Pobj("dateq", []base.NV{{N: "ЧастиДаты", V: &base.SysVal{Enum: "частидаты", Name: parts}}}, false)
		}
		return base.U
	case *base.Item:
		return e.exprItemMember(x, key, st)
	case *base.Coll:
		return e.exprCollMember(x, key, text, st)
	case *base.KV:
		switch key {
		case "ключ", "key":
			return x.Key
		case "значение", "value":
			return x.Value
		}
		return base.U
	case *base.Ref:
		if x.Kind == "sample" && truthy(e.Sample) {
			return e.SampleAttr(x, key, text)
		}
		if (x.Kind == "predef" || x.Kind == "empty") && truthy(e.Sample) &&
			(key == "имяпредопределенныхданных" || key == "predefineddataname") {
			return e.PredefName(x)
		}
		if x.Kind == "filled" && e.Assume {
			if got, ok := e.choiceAttrs(x).Get(base.Get(base.StdAlias, key, key)); ok {
				return got // реквизит, который решил выбор (choiceBind)
			}
			if got, ok := e.extBaseAttr(x, key); ok {
				return got // (base.Ext) объект из данных базы: ext_base_rows.go
			}
		}
		return base.U
	case *base.Sp:
		return e.exprSpMember(x, key, text, st)
	}
	return base.U
}

// exprItemMember – member у элемента формы.
func (e *Engine) exprItemMember(v *base.Item, key string, st *base.State) base.Value {
	rt := e.Rt()
	if v.Key == "" {
		return base.U
	}
	e.extNoItem(v.Key, st)
	props := stmtItemProps(st, v.Key)
	if p, ok := base.FormProps.Get(key); ok && p != "" {
		if x, ok := props.Get(p); ok {
			return x
		}
		return e.InitialProp(v.Key, p, props.Has("\x00name"))
	}
	it, _ := e.Form.Items.Get(v.Key)
	switch key {
	case "имя", "name":
		return exprItemName(it, props, base.U)
	case "подчиненныеэлементы", "childitems":
		return &base.Sp{Kind: "kids", Name: v.Key}
	case "текущиеданные", "currentdata":
		if x, ok := props.Get("p:текущиеданные"); ok {
			return x // строка, по флажку которой щёлкнул аналитик (tickRows)
		}
		// таблица с табличной частью объекта: строку ввёл сценарий
		if got := e.TsCurrent(v.Key, st); got != base.Missing {
			return got
		}
		if truthy(e.Sample) {
			return e.CurrentData(v.Key, st)
		}
	case "родитель", "parent":
		par := e.ParentOf(v.Key, st)
		if s, ok := par.(string); ok {
			if s == "" {
				return &base.Sp{Kind: "form"}
			}
			return &base.Item{Key: s}
		}
		return base.U
	case "отображениесостояния":
		// отображение состояния поля (табличный документ ...): надпись поверх поля, её ставит код
		if x, ok := props.Get("p:отображениесостояния"); ok {
			return x
		}
		obj := rt.Pobj("status", []base.NV{{N: "Видимость", V: false}, {N: "Текст", V: ""}, {N: "Картинка", V: base.U},
			{N: "ДополнительныйРежимОтображения",
				V: &base.SysVal{Enum: "дополнительныйрежимотображения", Name: "неиспользовать"}}}, false)
		st.Put(st.Items, v.Key, stmtItemWith(props, "p:отображениесостояния", obj))
		return obj
	case "списоквыбора", "choicelist":
		// список выбора поля: из Form.xml (у созданного кодом – пустой); код его наполняет (choice_pres)
		lst, ok := props.Get("p:списоквыбора")
		if !ok {
			var items []base.Value
			if it != nil {
				for _, c := range it.Choices {
					items = append(items, rt.VlItem(c.V, c.Pres))
				}
			}
			lst = rt.Plist("vl", items, false, false)
			st.Put(st.Items, v.Key, stmtItemWith(props, "p:списоквыбора", lst))
		}
		if c, ok := lst.(*base.Coll); ok && e.Trace != nil {
			// журнал этапов: изменения этого списка – событие свойства элемента
			name := v.Key
			if it != nil {
				name = it.Name
			} else if s, ok := stmtGet(props, "\x00name", nil).(string); ok && s != "" {
				name = s
			}
			e.Trace.Lists[c.UID] = name
		}
		return lst
	}
	p := "p:" + base.Get(base.Eprops, key, key)
	if x, ok := props.Get(p); ok {
		return x
	}
	if props.Has("\x00name") {
		return base.Get(base.NewItemDefaults, p[2:], base.Value(base.U))
	}
	if it != nil {
		return e.XmlProp(it, p[2:])
	}
	return base.U
}

// exprTail7 – kind[7:] вида коллекции («p:list:» – 7 знаков).
func exprTail7(kind string) string {
	if len(kind) > 7 {
		return kind[7:]
	}
	return ""
}

// exprCollMember – member у коллекции и объекта платформы.
func (e *Engine) exprCollMember(v *base.Coll, key, text string, st *base.State) base.Value {
	if base.Ext && v.Kind == "p:dldata" {
		return e.extDlGet(v, key, st) // Данные строки динамического списка (ext_dynlist.go)
	}
	if base.Ext && v.Kind == "p:fobj" {
		if got := e.extForeignTs(v, key, st); got != nil { // табличная часть чужого объекта (ext_foreign_ts.go)
			return got
		}
	}
	if base.Ext && v.Kind == "p:qscol" && (key == "поля" || key == "fields") {
		return e.extQsColFields(v, st) // выражения колонки схемы запроса (ext_qs_union.go)
	}
	rt := e.Rt()
	if base.SampleKinds[v.Kind] {
		if got := e.SampleMember(v, key, text, st); got != base.Missing {
			return got
		}
	}
	if e.Track && (v.Kind == "p:vt" || v.Kind == "p:vtrow") {
		if got := e.TreeMember(v, key, st); got != base.Missing {
			return got
		}
	}
	if strings.HasPrefix(v.Kind, "p:") && !(v.Kind == "p:vtrow" || base.SampleKinds[v.Kind]) {
		key = base.Get(base.Palias, key, key)
	}
	if v.Kind == "p:exchange" && (key == "загрузка" || key == "load") && e.Exact && e.Journal != JournalOff {
		if x, ok := st.Obj.Get("обменданными"); ok && x == base.Value(v) {
			// ОбменДанными.Загрузка записываемого объекта – режим записи (обменом или нет): вход решений
			e.Seen("mode", "загрузка", "ОбменДанными.Загрузка", base.Prop(v, "загрузка", base.U, st), nil)
		}
	}
	if v.Kind == "p:period" {
		if p, ok := base.PeriodProps.Get(key); ok {
			return e.PeriodDate(v, p, st)
		}
	}
	if v.Kind == "p:recfilter" {
		return e.RecfilterItem(v, key, text, st) // Отбор.Поле набора записей (rt/sample_regs.go)
	}
	if tail := exprTail7(v.Kind); v.Kind == "p:list:vtcol" || base.DcxFind.Has(tail) {
		// Колонки.Имя, НаборыДанных.Имя, Параметры.Имя ... – элемент коллекции по имени (нет такого – у платформы
		// ошибка: неизвестно)
		prop := "имя"
		if v.Kind != "p:list:vtcol" {
			prop, _ = base.DcxFind.Get(tail)
		}
		for _, c := range stmtIterD(st.R(v)) {
			if s, ok := base.Prop(c, prop, base.U, st).(string); ok && py.Lower(s) == key {
				return c
			}
		}
		return base.U
	}
	d := st.R(v).P()
	if v.Kind == "?" && (key == "параметры" || key == "parameters") && rt.Mech.Platform && d != nil {
		if q, ok := d.Get1("\x00query"); ok && q == true {
			return e.QParamsColl(v, st) // параметры запроса, который ядро ведёт целиком
		}
	}
	if v.Kind == "p:vt" && key == "колонки" && d != nil {
		if c, ok := d.Get1(key); ok {
			cols, _ := c.(*base.Coll)
			e.VtColsSeen(cols, v)
		}
	}
	if v.Kind == "p:dcschema" && base.DcxColls[key] && e.Track && d != nil && d.Has("\x00schema") &&
		!d.Has("\x00code") {
		e.DcMaterialize(v, st)
		d = st.R(v).P()
	}
	if d != nil && v.Kind != "map" && v.Kind != "fmap" {
		if x, ok := d.Get1(key); ok {
			return x
		}
	}
	if v.Kind == "p:vtrow" { // колонку добавили после строки: значение по умолчанию
		vt, _ := stmtHidden(d, "\x00vt").(*base.Coll)
		if c := base.VtColumn(vt, key, st); c != nil {
			x := rt.Default(base.Prop(c, "типзначения", base.U, st))
			name, _ := base.Prop(c, "имя", base.U, st).(string)
			st.W(v).P().Set(key, base.E(name, x))
			return x
		}
	}
	if v.Kind == "?" {
		child := rt.Empty("?")
		st.W(v).P().Set(key, base.Entry{Name: text, V: child, Implicit: true})
		return child
	}
	if base.Ext && (v.Kind == "struct" || v.Kind == "fstruct") && d != nil {
		e.extNoKey(v, key, text, st) // (base.Ext) ключа нет в структуре – ext_struct_key.go
	}
	return base.U
}

// stmtHidden – d[key][1] служебного свойства тела (нет – KeyError, как у Python).
func stmtHidden(d *base.Props, key string) base.Value {
	v, ok := d.Get1(key)
	if !ok {
		py.Throw("KeyError", py.ReprStr(key))
	}
	return v
}

// stmtIterD – for x in b.d: элементы списка, ключи словаря.
func stmtIterD(b *base.Body) []base.Value {
	switch d := b.D.(type) {
	case *base.List:
		return d.V
	case *base.VMap:
		return d.Keys()
	case *base.Props:
		out := make([]base.Value, 0, d.Len())
		for _, k := range d.Keys() {
			out = append(out, k)
		}
		return out
	}
	return nil
}

// exprSpMember – member у особого объекта.
func (e *Engine) exprSpMember(v *base.Sp, key, text string, st *base.State) base.Value {
	switch v.Kind {
	case "items":
		e.extNamed(key, text) // (base.Ext) ext_items.go
		return &base.Item{Key: key}
	case "form":
		switch key {
		case "элементы", "items":
			return &base.Sp{Kind: "items"}
		case "параметры", "parameters":
			return &base.Sp{Kind: "params"}
		case "условноеоформление", "conditionalappearance":
			return e.Ca
		case "команды", "commands":
			return e.FormCmds(st) // команды, которые добавил код, – с заголовком (кнопка берёт его)
		case "имяформы", "formname":
			return e.FormFullName()
		}
		x, ok := st.Mod.Get(key)
		if !ok {
			x = base.U
		}
		if e.Journal != JournalOff && ok {
			e.AttrSeen("mod", key, x)
		}
		return x
	case "obj":
		if key == "движения" || key == "registerrecords" {
			if mv, ok := st.Obj.Get("\x00movements"); ok {
				if c, ok := mv.(*base.Coll); ok {
					return c // проведение объекта набора примера (setobjPost)
				}
			}
			if e.Movements {
				return e.MovColl(st) // режим движений: наборы записей регистров документа
			}
			e.MovementsTouched(nil) // движения объекта ядро не ведёт: записи его регистров неизвестны
		}
		if base.Ext {
			e.extNoAttr(key) // (base.Ext) ЭтотОбъект.Имя: реквизита нет – исключение на пути
		}
		key = base.Get(base.StdAlias, key, key)
		x, ok := st.Obj.Get(key)
		if !ok {
			x = base.U
		}
		if e.Journal != JournalOff && ok {
			e.AttrSeen("obj", key, x)
		}
		return x
	case "params":
		x, ok := st.Mod.Get(base.ParamPrefix + key)
		if !ok {
			if x, ok = e.Params.Get(key); !ok {
				x = base.U
			}
		}
		if e.Journal != JournalOff {
			e.ParamSeen(key, text, x)
		}
		return x
	case "consts":
		return &base.Sp{Kind: "const", Name: text}
	case "sess":
		// ПараметрыСеанса.Имя (session_param): что поставил код, допущение профиля конфигурации о сеансе (особенность
		// базы, не механизм платформы), УстановкаПараметровСеанса (MECH session); под exact значение – и в журнал
		if e.Exact {
			x := e.SessionParam(key, text, st)
			if e.Journal != JournalOff {
				e.Seen("session", key, text, x, nil)
			}
			return x
		}
		if e.Journal != JournalOff {
			e.Seen("session", key, text, base.U, nil)
		}
		return e.SessionParam(key, text, st)
	case "mgrs":
		if base.Ext {
			e.extNoObject(v.Name, key) // (base.Ext) объекта нет – исключение на пути
		}
		return &base.Sp{Kind: "mgr", Name: v.Name + "." + key}
	case "mgr":
		kind := "predef"
		if strings.HasPrefix(v.Name, "перечислениессылка.") {
			kind = "enum"
			if base.Ext {
				e.extNoEnumValue(v.Name, key) // (base.Ext) значения нет – исключение на пути
			}
		}
		r := &base.Ref{Kind: kind, Type: v.Name, Name: key}
		if _, ok := e.Pretty[Key2{r.Type, r.Name}]; !ok {
			e.Pretty[Key2{r.Type, r.Name}] = text
		}
		return r
	case "sysenum":
		canon, _ := base.SysenumCanon.Get(v.Name)
		name := key
		if canon.Len() > 0 {
			name = base.Get(canon, key, key)
		} else if key == "нет" || key == "none" {
			name = "нет"
		}
		if base.Ext && v.Name == "режимзаписирегистра" {
			switch key {
			case "independent":
				name = "независимый"
			case "recordersubordinate", "subordinatetorecorder":
				name = "подчинениерегистратору"
			}
		}
		if base.Ext && v.Name == "видрегистранакопления" {
			switch key {
			case "balance":
				name = "остатки"
			case "turnovers":
				name = "обороты"
			}
		}
		return &base.SysVal{Enum: v.Name, Name: name}
	case "style":
		return &base.Opaque{Kind: v.Name, Text: text}
	case "meta":
		return e.MetaMember(v.Name, key, text)
	case "chars":
		if c, ok := exprChars[key]; ok {
			return c
		}
		return base.U
	case "kids":
		return &base.Item{Key: key}
	}
	return base.U
}

// exprIntIdx – целое (int Python, в том числе bool и с источником) как номер Go; ok = false – не целое или вне int.
func exprIntIdx(v base.Value, withBool bool) (int, bool) {
	switch x := base.Plain(v).(type) {
	case bool:
		if !withBool {
			return 0, false
		}
		if x {
			return 1, true
		}
		return 0, true
	case int64:
		if x < math.MinInt || x > math.MaxInt {
			return 0, false
		}
		return int(x), true
	case *big.Int:
		return -1, true // вне int64: ни одного номера списка
	}
	return 0, false
}

// Index – index.
// Крючок потока данных (flow.HOOKS): с потоком данных – обёртка Flow, иначе тело раздела.
func (e *Engine) Index(v, idx base.Value, st *base.State) base.Value {
	if e.Trace != nil && e.Trace.Flow != nil {
		return e.Trace.Flow.Index(v, idx, st)
	}
	return e.index0(v, idx, st)
}

// index0 – index без потока данных (тело метода Python).
func (e *Engine) index0(v, idx base.Value, st *base.State) base.Value {
	if s, ok := idx.(string); ok {
		switch c := v.(type) {
		case *base.KV:
			if base.Ext {
				// сверх оракула (ext_query.go): КлючИЗначение["Ключ"] – как свойство (параметры запроса дерева
				// себестоимости ERP: УстановитьПараметр(ТекПараметр[КлючПараметра], ТекПараметр.Значение))
				return e.Member(v, py.Lower(s), s, st)
			}
		case *base.Item:
			return e.Member(v, py.Lower(s), s, st)
		case *base.Coll:
			if base.Ext && c.Kind == "p:temptables" {
				if table := e.TempmgrMethod(c, "найти", []base.Value{s}, st); table != nil {
					return table
				}
				return base.U // неизвестный результат обращения к отсутствующей таблице
			}
			if c.Kind != "map" && c.Kind != "fmap" && c.Kind != "array" && c.Kind != "farray" {
				return e.Member(v, py.Lower(s), s, st)
			}
		}
	}
	switch x := v.(type) {
	case *base.Sp:
		s, isStr := idx.(string)
		if x.Kind == "items" {
			if isStr {
				e.extNamed(py.Lower(s), s) // (base.Ext) ext_items.go
				return &base.Item{Key: py.Lower(s)}
			}
			return &base.Item{Key: ""}
		}
		switch x.Kind {
		case "obj", "form", "params", "mgrs", "mgr", "meta", "consts", "sess":
			if isStr {
				if x.Kind == "mgrs" && base.Ext { // (base.Ext) имя объекта вычислено: ext_meta_missing.go
					e.extByName = true
					defer func() { e.extByName = false }()
				}
				return e.Member(v, py.Lower(s), s, st)
			}
		}
		if (truthy(e.Sample) || base.Ext) && x.Kind == "meta" && strings.HasPrefix(x.Name, "Enum.") &&
			strings.HasSuffix(x.Name, "#ЗначениеПеречисления") && base.Num(idx) {
			// Метаданные.Перечисления.Имя.ЗначенияПеречисления[i] – значение перечисления по порядку (base.Ext – и без
			// примера, как Перечисления.Имя.Индекс)
			name, _, _ := strings.Cut(x.Name[5:], "#")
			vals := e.EnumList(name)
			i, ok := exprIntIdx(base.IntOf(idx), false)
			if len(vals) > 0 && ok && 0 <= i && i < len(vals) {
				head, _, _ := strings.Cut(x.Name, "#")
				return &base.Sp{Kind: "meta", Name: head + ".ЗначениеПеречисления." + vals[i][0]}
			}
			return base.U
		}
		if i, ok := exprIntIdx(idx, true); x.Kind == "kids" && ok {
			kids, unsure := e.KidsOf(x.Name, st)
			if 0 <= i && i < len(kids) && !unsure {
				return &base.Item{Key: kids[i]}
			}
			return base.U
		}
		if _, isBool := idx.(bool); (x.Kind == "table" || x.Kind == "tablex") && base.Num(idx) && !isBool {
			// табличная часть объекта по индексу: у нового объекта, строк которого код не менял, строк нет – ошибка
			// платформы; строки неизвестны – «может упасть» (outOfRange)
			g, _ := stmtTop(st).Get("\x00rows." + py.Lower(x.Name))
			e.outOfRange(x.Kind == "table" && !e.Written, base.Lt(idx, rowsGuard(g)))
		}
		return base.U
	case *base.Coll:
		// табличная часть объекта с известными строками; условие на число строк
		ts := x.Kind == "p:vt" && st.R(x).P().Has("\x00ts")
		var guard int64
		if ts {
			g, _ := stmtTop(st).Get("\x00rows.#" + strconv.FormatInt(x.UID, 10))
			guard = rowsGuard(g)
		}
		if x.Kind == "p:vt" {
			x = base.VtRows(x, st)
		} else if base.ItemsKinds[x.Kind] {
			x = base.ItemsList(x, st)
		}
		if i, ok := exprIntIdx(idx, false); ok && (x.Kind == "array" || x.Kind == "farray" ||
			strings.HasPrefix(x.Kind, "p:list:")) {
			b := st.R(x)
			d := b.L()
			if ts && (d == nil || i < 0 || i >= len(d.V)) {
				sure := b.Partial == 0
				if sure && d != nil {
					for _, r := range d.V {
						if base.VtMaybe(r, st) {
							sure = false
							break
						}
					}
				}
				e.outOfRange(sure, base.Lt(idx, guard))
			}
			if d == nil || i < 0 || i >= len(d.V) {
				return base.U
			}
			it := d.V[i]
			if c, ok := it.(*base.Coll); ok && x.Kind == "p:list:usersetting" && base.Bd(c, st).P().Has("\x00noindex") {
				return base.U // на этом месте может быть любая из настроек с непроверенным порядком
			}
			if b.Partial == base.MB && b.Mk.Len() > 0 && b.Mk.MinInt() <= i {
				return base.U // до этого места есть элементы «может быть»
			}
			if x.Kind == "p:list:vtrow" {
				for _, r := range d.V[:i+1] {
					if base.VtMaybe(r, st) {
						return base.U // до этого места есть строки «может быть»: какая строка на нём, неизвестно
					}
				}
			}
			return it
		}
		if (x.Kind == "map" || x.Kind == "fmap") && extMapKey(idx) { // (base.Ext) и Неопределено
			b := st.R(x)
			if got, ok := b.M().Get(idx); ok {
				return got
			}
			if base.MayHave(b, idx) {
				return base.U
			}
			return nil
		}
	}
	return base.U
}

// outOfRange – out_of_range: индекс табличной части объекта за её строками (под exact с журналом): строк точно нет –
// ошибка платформы, путь обрывается, как у 1С; строк может не быть (неизвестны) – событие исключения «может быть», путь
// идёт дальше (значение неизвестно). Внутри Попытка – ничего: обработчик исключения исполнитель не исполняет; guarded
// – условие ветки на число строк (Т.Количество() > 0, refine_rows) – ничего.
func (e *Engine) outOfRange(sure, guarded bool) {
	if !(e.Exact && e.Trace != nil) || e.Tries != 0 || guarded && !sure {
		return
	}
	if sure {
		e.Trace.Raise(OptStr{V: OutOfRange, Ok: true}, e.CurLine, false)
		panic(&base.Raise{What: OutOfRange})
	}
	e.Trace.Raise(OptStr{V: OutOfRange, Ok: true}, e.CurLine, true)
}

// Binop – binop.
func (e *Engine) Binop(op string, a, b base.Value) base.Value {
	if result, ok := e.extMovementDecimal(op, a, b); ok {
		return result
	}
	rt := e.Rt()
	_, ao := a.(*base.Opaque)
	_, bo := b.(*base.Opaque)
	if (op == "=" || op == "<>") && e.Track && ao != bo {
		other := a
		if ao {
			other = b
		}
		if k := base.Kind(other); k != "?" && k != "obj" {
			// картинка, цвет, шрифт и значение другого типа (строка, число, Неопределено ...) не равны (пример мастера)
			return op == "<>"
		}
	}
	switch op {
	case "=":
		return rt.Eq1C(a, b)
	case "<>":
		if r, ok := rt.Eq1C(a, b).(bool); ok {
			return !r
		}
		return base.U
	case "+":
		if s, ok := a.(string); ok {
			if t, ok := e.ToStr(b, nil).(string); ok {
				return s + t
			}
			return base.U
		}
		if d, ok := a.(*base.Date); ok && base.Num(b) {
			return base.DatePlus(d, b)
		}
		if base.Num(a) && base.Num(b) {
			return base.Norm(base.Add(a, b))
		}
		return base.U
	}
	if d, ok := a.(*base.Date); ok && op == "-" {
		// дата − число секунд – дата; дата − дата – число секунд между ними
		if base.Num(b) {
			return base.DatePlus(d, base.Neg(b))
		}
		if d2, ok := b.(*base.Date); ok {
			return base.DateSecs(d) - base.DateSecs(d2)
		}
		return base.U
	}
	if base.Num(a) && base.Num(b) {
		switch op {
		case "-":
			return base.Norm(base.Sub(a, b))
		case "*":
			return base.Norm(base.Mul(a, b))
		case "/", "%":
			if base.IsZero(b) {
				return base.U
			}
			if op == "/" {
				return base.Norm(base.TrueDiv(a, b))
			}
			return base.Norm(exprFmod(a, b))
		}
	}
	cmp := op == "<" || op == ">" || op == "<=" || op == ">="
	la, aAt := a.(*base.AtLeast)
	lb, bAt := b.(*base.AtLeast)
	if cmp && (aAt || bAt) {
		if aAt && base.Num(b) { // a ≥ n
			n := int64(la.N)
			switch op {
			case ">":
				return exprTrueOrU(base.Gt(n, b))
			case ">=":
				return exprTrueOrU(base.Ge(n, b))
			case "<":
				return exprFalseOrU(base.Ge(n, b))
			case "<=":
				return exprFalseOrU(base.Gt(n, b))
			}
		}
		if bAt && base.Num(a) { // b ≥ n
			n := int64(lb.N)
			switch op {
			case "<":
				return exprTrueOrU(base.Gt(n, a))
			case "<=":
				return exprTrueOrU(base.Ge(n, a))
			case ">":
				return exprFalseOrU(base.Ge(n, a))
			case ">=":
				return exprFalseOrU(base.Gt(n, a))
			}
		}
		return base.U
	}
	if cmp {
		if base.Num(a) && base.Num(b) {
			switch op {
			case "<":
				return base.Lt(a, b)
			case ">":
				return base.Gt(a, b)
			case "<=":
				return base.Le(a, b)
			}
			return base.Ge(a, b)
		}
		var x, y string
		ok := false
		if s, ok1 := a.(string); ok1 {
			if t, ok2 := b.(string); ok2 {
				x, y, ok = s, t, true
			}
		} else if d, ok1 := a.(*base.Date); ok1 {
			if d2, ok2 := b.(*base.Date); ok2 {
				x, y, ok = d.S, d2.S, true
			}
		}
		if ok {
			switch op {
			case "<":
				return x < y
			case ">":
				return x > y
			case "<=":
				return x <= y
			}
			return x >= y
		}
	}
	return base.U
}

func exprTrueOrU(c bool) base.Value {
	if c {
		return true
	}
	return base.U
}

func exprFalseOrU(c bool) base.Value {
	if c {
		return false
	}
	return base.U
}

// exprFmod – math.fmod(a, b): float, знак делимого; бесконечное делимое – ValueError, как у Python.
func exprFmod(a, b base.Value) base.Value {
	x, y := base.FloatOf(a), base.FloatOf(b)
	if math.IsInf(x, 0) && !math.IsNaN(y) {
		py.Throw("ValueError", "math domain error")
	}
	return math.Mod(x, y)
}

// ToStr – to_str: Строка(значение), если её можно знать; отбор компоновки без используемых элементов – пустая строка.
// st nil – None.
func (e *Engine) ToStr(v base.Value, st *base.State) base.Value {
	switch x := v.(type) {
	case string:
		return x
	case *base.Coll:
		if x.Kind == "p:filter" && st != nil {
			items, _ := base.Prop(x, "элементы", nil, st).(*base.Coll)
			if items != nil {
				b := st.R(items)
				if b.Partial == 0 {
					all := true
					for _, it := range stmtIterD(b) {
						c, ok := it.(*base.Coll)
						if !ok || base.Prop(c, "использование", base.U, st) != false {
							all = false
							break
						}
					}
					if all {
						return ""
					}
				}
			}
			return base.U
		}
	case nil:
		return ""
	case bool:
		if x {
			return "Да"
		}
		return "Нет"
	case *base.DcsField:
		return x.Path
	case *base.Some:
		if x.Pres != nil {
			return x.Pres
		}
	case *base.Uid:
		if exprUUID.FullMatch(x.V) != nil {
			return x.V
		}
		if strings.HasPrefix(x.V, "#") {
			// новый УникальныйИдентификатор – у платформы каждый раз свой GUID: свой текст GUID по порядку первого
			// обращения в прогоне (детерминированно, тот же у того же значения; ERP: имена колонок кросс-таблицы
			// плана по периодам – «Количество_» + Строка(Новый УникальныйИдентификатор), неизвестный давал одно имя
			// на все)
			if e.uidTexts == nil {
				e.uidTexts = map[string]string{}
			}
			t, ok := e.uidTexts[x.V]
			if !ok {
				n := len(e.uidTexts) + 1
				t = fmt.Sprintf("%08x-0000-4000-8000-%012x", n, n)
				e.uidTexts[x.V] = t
			}
			return t
		}
	case *base.Bin:
		return x.Text()
	case *base.Ref:
		if x.Kind == "empty" {
			return ""
		}
		if x.Pres != nil {
			return x.Pres
		}
		if x.Kind == "enum" {
			_, name, ok := strings.Cut(x.Type, ".")
			if !ok {
				py.Throw("IndexError", "list index out of range")
			}
			for _, n := range e.EnumList(name) {
				if py.Lower(n[0]) == x.Name {
					return n[1]
				}
			}
			return base.U
		}
		if x.Kind == "predef" && truthy(e.Sample) {
			// предопределённый элемент – его наименование из метаданных (Predefined.xml)
			pref, low, _ := strings.Cut(x.Type, ".")
			kind, ok := base.RefKind.Get(pref)
			if !ok || kind == "" {
				return base.U
			}
			for _, p := range e.PredefItems(kind, e.MetaProper(kind, low, low)) {
				if py.Lower(p.Name) == x.Name {
					if p.Description != "" {
						return p.Description
					}
					return source.Humanize(p.Name)
				}
			}
			return base.U
		}
	}
	if base.IsIntV(v) {
		if _, isBool := v.(bool); !isBool {
			n := base.Plain(v)
			if i, ok := n.(int64); ok && i > -1000 && i < 1000 {
				return strconv.FormatInt(i, 10)
			}
		}
	}
	return base.U
}

// TypeOf – type_of.
// st nil – None.
func (e *Engine) TypeOf(v base.Value, st *base.State) base.Value {
	tv := func(name string) base.Value { return &base.TypeV{Name: name} }
	if _, ok := v.(*base.AtLeast); ok {
		return tv("число")
	}
	if sp, ok := v.(*base.Sp); ok && sp.Kind == "obj" {
		if st != nil {
			if t, ok := stmtGet(&st.Obj.Dict, "\x00type", nil).(string); ok {
				return tv(t) // ЭтотОбъект записи примера в модуле её объекта (rec_written)
			}
		}
		if e.Track && e.Form.MainKind == "object" && e.Ctx().Kind != "object" {
			return tv("данныеформыструктура") // основной реквизит формы объекта (пример мастера)
		}
		if base.ObjectKinds[e.Meta.Kind] {
			// объект формы: в модуле объекта – ЭтотОбъект (ДокументОбъект.Имя), из модуля формы и общих модулей –
			// основной реквизит формы (ДанныеФормыСтруктура) или тот же объект параметром ТекущийОбъект
			ru, ok := base.RuKinds.Get(e.Meta.Kind)
			if !ok {
				py.Throw("KeyError", py.ReprStr(e.Meta.Kind))
			}
			own := py.Lower(ru) + "объект." + py.Lower(e.Meta.Name)
			if e.inObject() {
				return tv(own)
			}
			return &base.OneOf{Vals: []base.Value{tv("данныеформыструктура"), tv(own)}}
		}
	}
	c, isColl := v.(*base.Coll)
	if isColl && c.Kind == "p:recobj" && st != nil {
		t, _ := stmtHidden(st.R(c).P(), "\x00type").(string)
		return tv(t) // объект записи базы примера (СправочникОбъект.Имя)
	}
	if ts := e.OwnTs(v, st); ts != "" {
		// табличная часть объекта формы со строками из данных сценария (exact): в модуле объекта –
		// ДокументТабличнаяЧасть.Имя.ТЧ (строка – ...ТабличнаяЧастьСтрока...), из модуля формы и общих модулей – она же
		// или коллекция данных формы: какая – неизвестно, как у самого объекта
		row := c.Kind == "p:vtrow"
		ru, ok := base.RuKinds.Get(e.Meta.Kind)
		if !ok {
			py.Throw("KeyError", py.ReprStr(e.Meta.Kind))
		}
		own, form := py.Lower(ru)+"табличнаячасть", "данныеформыколлекция"
		if row {
			own, form = own+"строка", "данныеформыэлементколлекции"
		}
		own += "." + py.Lower(e.Meta.Name) + "." + py.Lower(ts)
		if e.inObject() {
			return tv(own)
		}
		return &base.OneOf{Vals: []base.Value{tv(form), tv(own)}}
	}
	switch base.Kind(v) {
	case "bool":
		return tv("булево")
	case "num":
		return tv("число")
	case "str":
		return tv("строка")
	case "Date":
		return tv("дата")
	case "undef":
		return tv("неопределено")
	case "null":
		return tv("null")
	case "TypeV":
		return tv("тип")
	}
	switch x := v.(type) {
	case *base.Ref:
		return tv(x.Type)
	case *base.SysVal:
		if x.Enum != "" {
			// значение системного перечисления – его тип: РежимЗаписи обработчика записи – РежимЗаписиДокумента,
			// ВидГруппыФормы.Страница – ВидГруппыФормы (библиотека формы: «?(ТипЗнч(Вид) = Тип("Строка"), ...)»)
			return tv(base.Get(base.SysenumFull, x.Enum, x.Enum))
		}
	case *base.Coll:
		if t, ok := base.CollTypes.Get(x.Kind); ok {
			return tv(t)
		}
		if (x.Kind == "p:vt" || x.Kind == "p:vtrow") && st != nil {
			var src base.Value = x
			if x.Kind == "p:vtrow" {
				src = stmtHidden(base.Bd(x, st).P(), "\x00vt")
			}
			tree := base.InTree(src, st)
			if tree != nil && base.FormTree(tree, st) {
				switch {
				case x.Kind == "p:vtrow":
					return tv("данныеформыэлементдерева")
				case tree == x:
					return tv("данныеформыдерево")
				}
				return tv("данныеформыколлекцияэлементовдерева")
			}
			if tree != nil {
				switch {
				case x.Kind == "p:vtrow":
					return tv("строкадеревазначений")
				case tree == x:
					return tv("деревозначений")
				}
				return tv("коллекциястрокдеревазначений")
			}
		}
		if x.Kind == "p:dcxset" {
			k, _ := base.Prop(x, "\x00setkind", "", st).(string)
			return tv(base.Get(base.DcxSetTypes, k, "наборданныхзапроссхемыкомпоновкиданных"))
		}
		if t, ok := base.PtypeNames.Get(x.Kind); ok {
			return tv(t)
		}
		if base.Ext && x.Kind == "p:formcmd" {
			return tv("командаформы") // (base.Ext) параметр «Команда» нажатия – ext_press_cmd.go
		}
	case *base.DcsField:
		return tv("полекомпоновкиданных")
	case *base.TypeDesc:
		return tv("описаниетипов")
	case *base.Sp:
		if x.Kind == "cmod" {
			return tv("общиймодуль")
		}
		if x.Kind == "meta" {
			return tv("объектметаданных") // Метаданные.Отчеты.Имя: библиотеки ветвятся «передан объект или ссылка»
		}
		if x.Kind == "form" && e.Rt().Mech.Platform {
			// ЭтаФорма / ЭтотОбъект модуля формы: управляемая форма (ФормаКлиентскогоПриложения)
			return tv("формаклиентскогоприложения")
		}
		if x.Kind == "mgr" {
			pref, low, _ := strings.Cut(x.Name, ".")
			if k, ok := base.RefKind.Get(pref); ok {
				// менеджер объекта (Документы.Имя): ДокументМенеджер.Имя
				ru, ok := base.RuKinds.Get(k)
				if !ok {
					py.Throw("KeyError", py.ReprStr(k))
				}
				return tv(py.Lower(ru) + "менеджер." + low)
			}
		}
	case *base.Uid:
		return tv("уникальныйидентификатор")
	case *base.XmlText:
		return tv("строка")
	case *base.Bin:
		return tv("двоичныеданные")
	case *base.Item:
		if it, ok := e.Form.Items.Get(x.Key); ok {
			return tv(base.Get(base.ItemTypes, it.Tag, "полеформы"))
		}
		if x.Key != "" {
			if st != nil {
				if made, ok := stmtGet(stmtItemProps(st, x.Key), "\x00new", nil).(string); ok {
					if t, ok := base.KindTypes.Get(made); ok {
						return tv(t)
					}
				}
			}
			return base.U
		}
	}
	return base.U
}

// exprCopyProps – {k: (e[0], e[1], False) for k, e in src.d.items() if not e[2]}.
func exprCopyProps(d *base.Props) *base.Props {
	out := base.NewProps()
	out.Grow(d.Len())
	for k, x := range d.All() {
		if !x.Implicit {
			out.Append(k, base.E(x.Name, x.V)) // ключи словаря – без повторов
		}
	}
	return out
}

// exprCopyMap – dict(src.d) соответствия.
func exprCopyMap(d *base.VMap) *base.VMap {
	out := base.NewVMap()
	for i, k := range d.Keys() {
		out.Set(k, d.Values()[i])
	}
	return out
}

// exprMaxList – предел Coll(kind, [None] * n): больше – MemoryError (у Python – нехватка памяти).
const exprMaxList = 1 << 27

// exprNew – new: Новый Тип(параметры).
func (e *Engine) exprNew(name string, vals []base.Value, st *base.State) base.Value {
	rt := e.Rt()
	rt.Tok = st.Tok
	if truthy(e.Sample) {
		if got := e.SampleNew(name, vals, st); got != base.Missing {
			return got
		}
	}
	if got := e.extQsNew(name); got != base.Missing {
		return got // (base.Ext) схема запроса в режиме движений: ext_qs_mov.go
	}
	first := func() base.Value {
		if len(vals) > 0 {
			return vals[0]
		}
		return nil
	}
	pad := func(n int) []base.Value {
		out := append([]base.Value(nil), vals...)
		for len(out) < n {
			out = append(out, nil)
		}
		return out
	}
	fixed := strings.HasPrefix(name, "фикс") || strings.HasPrefix(name, "fixed")
	switch name {
	case "структура", "structure", "фиксированнаяструктура", "fixedstructure":
		kind := "struct"
		if fixed {
			kind = "fstruct"
		}
		if c, ok := first().(*base.Coll); ok && (c.Kind == "struct" || c.Kind == "fstruct") {
			src := st.R(c)
			out := rt.NewColl(kind, exprCopyProps(src.P()), src.Partial, false)
			out.B.Mk, out.B.Mv = src.Mk, src.Mv
			if ac, ok := src.P().Get("\x00acol"); ok {
				out.B.P().Set("\x00acol", ac) // поля, решённые данными на допущениях (movMarkSet)
			}
			if base.Ext && e.extStructs[c] {
				e.extNewStruct(out) // (base.Ext) копия структуры кода – ext_struct_key.go
			}
			return out
		}
		c := rt.Empty(kind)
		if base.Ext {
			e.extNewStruct(c) // (base.Ext) структура кода – ext_struct_key.go
		}
		if s, ok := first().(string); ok {
			for i, k := range strings.Split(s, ",") {
				k = py.Strip(k)
				if k == "" {
					continue
				}
				var v base.Value
				if i+1 < len(vals) {
					v = vals[i+1]
				}
				c.B.P().Set(py.Lower(k), base.E(k, v))
			}
		} else if len(vals) > 0 {
			c.B.Partial = 1
		}
		return c
	case "массив", "array", "фиксированныймассив", "fixedarray":
		kind := "array"
		if fixed {
			kind = "farray"
		}
		if c, ok := first().(*base.Coll); ok && (c.Kind == "array" || c.Kind == "farray") {
			src := st.R(c)
			out := rt.NewColl(kind, &base.List{V: append([]base.Value(nil), src.L().V...)}, src.Partial, false)
			out.B.Mk = src.Mk
			return out
		}
		if f := first(); base.IsIntV(f) {
			if _, isBool := f.(bool); !isBool {
				n := 0
				switch x := base.Plain(f).(type) {
				case int64:
					if x > exprMaxList {
						py.Throw("MemoryError", "")
					}
					n = max(int(x), 0)
				case *big.Int:
					if x.Sign() > 0 {
						py.Throw("OverflowError", "cannot fit 'int' into an index-sized integer")
					}
				}
				return rt.NewColl(kind, &base.List{V: make([]base.Value, n)}, 0, false)
			}
		}
		return rt.NewColl(kind, nil, base.Bool8(len(vals) > 0), false)
	case "соответствие", "map", "фиксированноесоответствие", "fixedmap":
		kind := "map"
		if fixed {
			kind = "fmap"
		}
		if c, ok := first().(*base.Coll); ok && (c.Kind == "map" || c.Kind == "fmap") {
			src := st.R(c)
			out := rt.NewColl(kind, exprCopyMap(src.M()), src.Partial, false)
			out.B.Mk = src.Mk
			return out
		}
		return rt.Empty(kind)
	case "описаниеоповещения", "notifydescription":
		// процедура, модуль и дополнительные параметры – их зовёт ВыполнитьОбработкуОповещения (notify_run)
		v := pad(3)
		return rt.Pobj("notify", []base.NV{{N: "ИмяПроцедуры", V: v[0]}, {N: "Модуль", V: v[1]},
			{N: "ДополнительныеПараметры", V: v[2]}}, false)
	case "полекомпоновкиданных", "datacompositionfield":
		if s, ok := first().(string); ok {
			return &base.DcsField{Path: s}
		}
		return base.U
	case "таблицазначений", "valuetable":
		return rt.Vt(nil)
	case "описаниетипов", "typedescription":
		// из неизвестных частей (результат не исполненного вызова) – неизвестно, а не пустое описание: иначе
		// СодержитТип отвечает «Ложь» наверняка
		for _, v := range vals[:min(2, len(vals))] {
			if v == base.U {
				return base.U
			}
			if c, ok := v.(*base.Coll); ok && (c.Kind == "?" || st.R(c).Partial != 0) {
				return base.U
			}
		}
		return rt.Typedesc(vals, st)
	case "квалификаторычисла", "numberqualifiers":
		v := pad(3)
		var sign base.Value = &base.SysVal{Enum: "допустимыйзнак", Name: "любой"}
		if v[2] != nil {
			sign = v[2]
		}
		return rt.Pobj("numq", []base.NV{{N: "Разрядность", V: exprNumOr0(v[0])},
			{N: "РазрядностьДробнойЧасти", V: exprNumOr0(v[1])}, {N: "ДопустимыйЗнак", V: sign}}, false)
	case "квалификаторыстроки", "stringqualifiers":
		v := pad(2)
		var allowed base.Value = &base.SysVal{Enum: "допустимаядлина", Name: "переменная"}
		if v[1] != nil {
			allowed = v[1]
		}
		return rt.Pobj("strq", []base.NV{{N: "Длина", V: exprNumOr0(v[0])}, {N: "ДопустимаяДлина", V: allowed}}, false)
	case "квалификаторыдаты", "datequalifiers":
		var parts base.Value = &base.SysVal{Enum: "частидаты", Name: "датавремя"}
		if f := first(); f != nil {
			parts = f
		}
		return rt.Pobj("dateq", []base.NV{{N: "ЧастиДаты", V: parts}}, false)
	case "уникальныйидентификатор", "uuid":
		if s, ok := first().(string); ok {
			return &base.Uid{V: py.Lower(s)}
		}
		e.Impure++ // новый идентификатор – каждый раз другой
		return &base.Uid{V: "#" + strconv.FormatInt(rt.NextUID(), 10)}
	case "стандартныйпериод", "standardperiod":
		if sv, ok := first().(*base.SysVal); ok {
			variant := sv.Name
			for _, ru := range base.Periods.Values() {
				if py.Lower(ru) == sv.Name {
					variant = ru
					break
				}
			}
			return rt.Period(variant, base.EmptyDate, base.EmptyDate)
		}
		if len(vals) > 1 {
			return rt.Period("Custom", vals[0], vals[1])
		}
		return rt.Period("Custom", base.EmptyDate, base.EmptyDate)
	case "хешированиеданных", "datahashing":
		var fn base.Value = base.U
		if sv, ok := first().(*base.SysVal); ok && sv.Enum == "хешфункция" {
			fn = sv
		}
		h := rt.Pobj("hash", []base.NV{{N: "ХешФункция", V: fn}, {N: "ХешСумма", V: base.HashSum(fn, []byte{}, true)}},
			false)
		var data base.Value = base.U // данные хеширования – []byte (bytes Python) или U
		if fn != base.U {
			data = []byte{}
		}
		h.B.P().Set("\x00data", base.H(data))
		return h
	case "записьxml", "xmlwriter":
		return rt.Pobj("xmlw", nil, false)
	case "чтениеxml", "xmlreader":
		return rt.Pobj("xmlr", nil, false)
	case "настройкикомпоновкиданных", "datacompositionsettings":
		return rt.DcSettings(nil)
	case "пользовательскиенастройкикомпоновкиданных", "datacompositionusersettings":
		return rt.DcUsers(nil, false)
	case "компоновщикнастроеккомпоновкиданных", "datacompositionsettingscomposer":
		return rt.Composer(nil, nil)
	case "отборкомпоновкиданных", "datacompositionfilter":
		return rt.Pobj("filter", []base.NV{{N: "Элементы", V: rt.Plist("filter", nil, false, false)}}, false)
	case "реквизитформы", "formattribute":
		v := pad(4)
		return rt.Pobj("formattr", []base.NV{{N: "Имя", V: v[0]}, {N: "ТипЗначения", V: v[1]},
			{N: "Путь", V: exprOrEmpty(v[2])}, {N: "Заголовок", V: exprOrEmpty(v[3])}}, false)
	case "параметркомпоновкиданных", "datacompositionparameter":
		if s, ok := first().(string); ok {
			return s
		}
		return base.U
	case "списокзначений", "valuelist":
		return rt.Plist("vl", nil, false, false)
	case "цвет", "color":
		return &base.Opaque{Kind: "цвет"}
	case "шрифт", "font":
		return &base.Opaque{Kind: "шрифт"}
	}
	if e.Movements && (name == "менеджервременныхтаблиц" || name == "temptablesmanager") {
		return e.MovTempmgr() // режим движений: временные таблицы между пакетами (rt/movements.py)
	}
	if e.Track && (name == "менеджервременныхтаблиц" || name == "temptablesmanager") && e.BaseLive() {
		// база примера «живая»: Таблицы.Найти – по временным таблицам прогона (tempmgrMethod)
		mgr := e.MovTempmgr()
		mgr.B.P().Set("\x00global", base.H(true))
		return mgr
	}
	if ChoiceNew[name] {
		// связь параметра выбора (Имя, ПутьКДанным, РежимИзмененияЗначения) и параметр выбора (Имя, Значение): отбор
		// списка выбора поля (Engine.choiceBind)
		v := pad(3)
		var c *base.Coll
		if name == "связьпараметравыбора" || name == "choiceparameterlink" {
			c = rt.Pobj("choicelink", []base.NV{{N: "Имя", V: v[0]}, {N: "ПутьКДанным", V: v[1]},
				{N: "РежимИзмененияЗначения", V: v[2]}}, false)
		} else {
			c = rt.Pobj("choiceparam", []base.NV{{N: "Имя", V: v[0]}, {N: "Значение", V: v[1]}}, false)
		}
		if e.Trace != nil {
			// журнал этапов: имя параметра выбора – в событии элемента; под exact – и значение параметра
			var cst *base.State
			if e.Exact && (name == "параметрвыбора" || name == "choiceparameter") {
				cst = st
			}
			e.Trace.ChoiceNew(c, vals, cst)
		}
		return c
	}
	if lock := e.extLockNew(name, st); lock != nil { // (base.Ext) блокировка данных – ext_lock.go
		return lock
	}
	c := rt.Empty("?")
	switch {
	case name == "запрос" || name == "query": // запрос к базе: результат неизвестен, таблицы – в журнал входов
		c.B.P().Set("\x00query", base.H(true))
		if s, ok := first().(string); ok {
			c.B.P().Set("текст", base.Entry{Name: "Текст", V: s, Implicit: true})
		} else if len(vals) == 0 || vals[0] == base.Missing {
			// текст нового запроса без параметра – пустая строка, как у платформы (ERP: «Запрос.Текст = Запрос.Текст
			// + Элемент.Представление» по списку запросов – был неизвестен, пакет – тоже)
			c.B.P().Set("текст", base.Entry{Name: "Текст", V: "", Implicit: true})
		}
		if e.Movements {
			// у нового запроса менеджера временных таблиц нет – как у платформы
			c.B.P().Set("менеджервременныхтаблиц", base.Entry{Name: "МенеджерВременныхТаблиц", V: nil, Implicit: true})
		}
	case name == "сообщениепользователю" || name == "usermessage":
		// Сообщить() этого объекта – сообщение пользователю (журнал этапов, ПолучитьСообщенияПользователю)
		c.B.P().Set("\x00msg", base.H(true))
	case base.Ext && (name == "граница" || name == "boundary"):
		e.extBoundNew(c, vals) // (base.Ext) значение и вид границы: ext_vt_bound.go
	case base.Ext && (name == "моментвремени" || name == "pointintime") && len(vals) > 0:
		var ref base.Value
		if len(vals) > 1 {
			ref = vals[1]
		}
		extMomentSet(c, vals[0], ref) // (base.Ext) дата и ссылка момента: ext_vt_bound.go
	}
	return c
}

// inObject – in_object: код исполняет модуль объекта – или, под exact, то, что он вызвал (обработчики записи и
// заполнения): данные объекта – сам объект (ДокументОбъект), а не данные формы; серверная цепочка модуля объекта формы
// не видит.
func (e *Engine) inObject() bool {
	if e.Ctx().Kind == "object" {
		return true
	}
	if e.Exact {
		for _, f := range e.Stack {
			if f.Ctx.Kind == "object" {
				return true
			}
		}
	}
	return false
}

// OwnTs – own_ts: таблица (или её строка) – табличная часть объекта формы из данных сценария под exact (ts_rows): имя
// табличной части, иначе "".
func (e *Engine) OwnTs(v base.Value, st *base.State) string {
	c, ok := v.(*base.Coll)
	if !(e.Exact && st != nil && ok && (c.Kind == "p:vt" || c.Kind == "p:vtrow") && base.ObjectKinds[e.Meta.Kind]) {
		return ""
	}
	var vt base.Value = c
	if c.Kind != "p:vt" {
		got, _ := st.R(c).P().Get("\x00vt")
		vt = got.V
	}
	tc, ok := vt.(*base.Coll)
	if !ok {
		return ""
	}
	mark, ok := st.R(tc).P().Get("\x00ts")
	if !ok {
		return ""
	}
	name, _ := mark.V.(string)
	if name == "" {
		return ""
	}
	if x, _ := st.Obj.Get(py.Lower(name)); x == base.Value(tc) {
		return name
	}
	return ""
}

// exprNumOr0 – v if _num(v) else 0.
func exprNumOr0(v base.Value) base.Value {
	if base.Num(v) {
		return v
	}
	return int64(0)
}

// exprOrEmpty – v or "" (истинность Python).
func exprOrEmpty(v base.Value) base.Value {
	if !stmtTruthy(v) {
		return ""
	}
	return v
}
