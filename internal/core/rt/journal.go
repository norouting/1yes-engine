// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/journal.py
package rt

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// journalState – поля раздела journal, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type journalState struct {
	// journalStart – self.start: данные объекта, формы и параметры на входе в обработчики (run); nil – ({}, {}, {})
	journalStart *journalStart0
	// journalConstsRaw – consts_raw: ответы о константах из данных сценария как есть (пример мастера); nil – нет
	journalConstsRaw *py.Dict[string, any]
}

// journalStart0 – self.start: (dict(st.obj), dict(st.mod), dict(self.params)).
type journalStart0 struct {
	Obj, Mod, Params *py.Dict[string, base.Value]
}

var (
	journalRefRe    = pyre.MustCompile(`(?:cfg:)?(\w+Ref)\.(.+)$`, 0)
	journalTypeRe   = pyre.MustCompile(`(?:cfg:)?(\w+)Ref\.(.+)$`, 0)
	journalTablesRe = pyre.MustCompile(
		`(?:ИЗ|FROM|СОЕДИНЕНИЕ|JOIN)\s+([^\W\d][\w]*\.[^\W\d][\w]*(?:\.[^\W\d][\w]*)?)`, pyre.I)
	journalFilledRe = pyre.MustCompile(`(?:заполнено|filled)\s*:\s*(.*)`, pyre.S|pyre.I)
	journalDateRe   = pyre.MustCompile(`(\d\d)\.(\d\d)\.(\d{4})(?:\s+(\d\d?):(\d\d)(?::(\d\d))?)?`, 0)
	journalSpaceRe  = pyre.MustCompile(`\s`, 0)
)

// journalPlain – _plain: выражение без вызовов и конструкторов – его можно вычислить ещё раз без побочных действий.
func journalPlain(x bsl.Expr) bool {
	switch e := x.(type) {
	case nil:
		return true
	case *bsl.F, *bsl.New, *bsl.NewD:
		return false
	case *bsl.M:
		return journalPlain(e.X)
	case *bsl.I:
		return journalPlain(e.X) && journalPlain(e.Index)
	case *bsl.Cond:
		return journalPlain(e.If) && journalPlain(e.Then) && journalPlain(e.Else)
	case *bsl.And:
		return journalPlain(e.A) && journalPlain(e.B)
	case *bsl.Or:
		return journalPlain(e.A) && journalPlain(e.B)
	case *bsl.Not:
		return journalPlain(e.X)
	case *bsl.Neg:
		return journalPlain(e.X)
	case *bsl.Op:
		return journalPlain(e.A) && journalPlain(e.B)
	}
	return true
}

// journalSame – равенство кортежей разбора Python (==): byKey – как у _same_key (имена – без написания в коде),
// иначе – полное (с написанием имени). Литералы – равенством Python (1 == 1.0 == True).
func journalSame(a, b bsl.Expr, byKey bool) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	same := func(x, y bsl.Expr) bool { return journalSame(x, y, byKey) }
	args := func(x, y []bsl.Expr) bool {
		if len(x) != len(y) {
			return false
		}
		for i := range x {
			if !same(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	switch x := a.(type) {
	case *bsl.C:
		y, ok := b.(*bsl.C)
		return ok && base.KeyOf(x.V) == base.KeyOf(y.V)
	case *bsl.D:
		y, ok := b.(*bsl.D)
		return ok && x.Digits == y.Digits
	case *bsl.Null:
		_, ok := b.(*bsl.Null)
		return ok
	case *bsl.N:
		y, ok := b.(*bsl.N)
		return ok && x.Key == y.Key && (byKey || x.Name == y.Name)
	case *bsl.M:
		y, ok := b.(*bsl.M)
		return ok && same(x.X, y.X) && x.Key == y.Key && (byKey || x.Name == y.Name)
	case *bsl.I:
		y, ok := b.(*bsl.I)
		return ok && same(x.X, y.X) && same(x.Index, y.Index)
	case *bsl.F:
		y, ok := b.(*bsl.F)
		return ok && same(x.Fn, y.Fn) && args(x.Args, y.Args)
	case *bsl.New:
		y, ok := b.(*bsl.New)
		return ok && x.Type == y.Type && args(x.Args, y.Args)
	case *bsl.NewD:
		y, ok := b.(*bsl.NewD)
		return ok && args(x.Args, y.Args)
	case *bsl.Cond:
		y, ok := b.(*bsl.Cond)
		return ok && same(x.If, y.If) && same(x.Then, y.Then) && same(x.Else, y.Else)
	case *bsl.And:
		y, ok := b.(*bsl.And)
		return ok && same(x.A, y.A) && same(x.B, y.B)
	case *bsl.Or:
		y, ok := b.(*bsl.Or)
		return ok && same(x.A, y.A) && same(x.B, y.B)
	case *bsl.Not:
		y, ok := b.(*bsl.Not)
		return ok && same(x.X, y.X)
	case *bsl.Neg:
		y, ok := b.(*bsl.Neg)
		return ok && same(x.X, y.X)
	case *bsl.Op:
		y, ok := b.(*bsl.Op)
		return ok && x.Sign == y.Sign && same(x.A, y.A) && same(x.B, y.B)
	}
	return false
}

// ---------- журнал входов ----------

// Seen – seen: Код прочитал вход формы (вид, ключ): сколько раз, где, в условии ли, решало ли неизвестное значение
// ветку. v – прочитанное значение: неизвестное в неизвестном условии – развилка.
// v – base.U, если не передано; info – **info Python (nil – пусто).
func (e *Engine) Seen(kind, key, name string, v base.Value, info *Dict) {
	t := Key2{kind, key}
	// реквизит, который ввёл пользователь (input_set), – не вход формы: журнал входов его не спрашивает; в
	// зависимостях решений и журнале этапов он вход, как был – решает то, что ввёл пользователь
	if e.Journal != JournalTraceOnly && !((kind == "attr" || kind == "fattr") && e.UserSet.Has(key)) {
		ent, ok := e.Jr.Get(t)
		if !ok {
			ent = NewDict("name", name, "reads", int64(0), "cond", false, "forked", false, "places", []any{})
			for k, x := range info.All() {
				ent.Set(k, x)
			}
			e.Jr.Set(t, ent)
		}
		n, _ := ent.Get("reads")
		ent.Set("reads", n.(int64)+1)
		pl, _ := ent.Get("places")
		places := pl.([]any)
		if len(places) < 3 {
			w := e.Place()
			if !slices.Contains(places, any(w)) {
				ent.Set("places", append(places, w))
			}
		}
	}
	unk := v == base.U
	switch x := v.(type) {
	case *base.Some:
		unk = true
	case *base.Ref:
		unk = x.Kind == "filled"
	case *base.Coll:
		unk = x.Kind == "?"
	}
	e.DepLog = append(e.DepLog, Dep{T: Tok{Kind: kind, Key: key}, Unk: unk})
	if e.Trace != nil {
		basis := ""
		if e.Exact {
			basis = e.InputBasis(kind, key, unk)
		}
		e.Trace.Read(kind, key, name, v, basis)
	}
}

// InputBasis – input_basis: журнал этапов (exact): на чём держится прочитанное значение входа (traceBasis). Заданное
// сценарием – его основание и когда значение известно лишь отчасти («заполнено» – какое, неизвестно).
func (e *Engine) InputBasis(kind, key string, unknown bool) string {
	if base.Ext && e.extBase[kind+":"+key] { // (base.Ext) константа, параметр сеанса из базы клиента – как сценарий
		return "снимок"
	}
	if kind == "mode" || kind == "attr" && e.Given.Has(key) || kind == "fattr" && e.GivenForm.Has(key) ||
		kind == "param" && e.Params.Has(key) || kind == "const" && journalHasConst(e.Consts, key) {
		return "сценарий"
	}
	if unknown {
		return "неизвестно"
	}
	switch kind {
	case "fo":
		switch e.FoSources[key] {
		case "infobase":
			return "снимок"
		case "profile":
			return "допущение"
		}
		return "умолчание"
	case "right":
		if _, ok := e.Rights[key]; ok || truthy(e.Rights["*"]) {
			return "допущение"
		}
		return "умолчание"
	case "session":
		return "допущение" // профиль конфигурации
	case "attr":
		// новый объект – пустые значения и значения заполнения (платформа и метаданные); у записанного реквизиты вне
		// данных неизвестны (forget_rest), а стандартные (Проведен, ПометкаУдаления ...) исполнитель считает пустыми
		if e.Existing {
			return "умолчание"
		}
		return "код"
	}
	return "код" // реквизит формы – пустой, как в платформе; параметр, которого нет в данных, – Неопределено
}

// journalHasConst – key in self.consts.
func journalHasConst(m map[string]base.Value, key string) bool {
	_, ok := m[key]
	return ok
}

// ---------- журнал этапов: точки записи ----------

// Stage – stage: Этап журнала этапов (событие формы или объекта, запись, изменение поля); журнала нет – пустой
// контекст.
// with self.stage(...) as stg: stg – запись этапа (nil – журнала нет); end – выход из with (звать и при panic: defer).
func (e *Engine) Stage(name, kind string) (stg *Dict, end func()) {
	if e.Trace != nil {
		return e.Trace.Stage(name, kind)
	}
	return nil, func() {}
}

// StageBegin – stage_begin: Этап без with (длинная последовательность run): → что передать в stage_end.
func (e *Engine) StageBegin(name, kind string) OptInt {
	if e.Trace != nil {
		return e.Trace.Begin(name, kind)
	}
	return OptInt{}
}

// StageEnd – stage_end.
func (e *Engine) StageEnd(saved OptInt) {
	if e.Trace != nil {
		e.Trace.End(saved)
	}
}

// journalNoTrace – self.trace.X при trace = None: AttributeError, как у Python (вызывающий журнал проверяет сам).
func (e *Engine) journalNoTrace(attr string) {
	if e.Trace == nil {
		py.Throw("AttributeError", "'NoneType' object has no attribute "+py.ReprStr(attr))
	}
}

// TraceAssign – trace_assign: Код присвоил реквизит объекта (where = "obj"), реквизит формы или переменную модуля формы
// ("mod").
func (e *Engine) TraceAssign(where, k string, v base.Value) {
	e.journalNoTrace("assign")
	if where == "obj" && e.extForeign > 0 { // (base.Ext) реквизит чужого объекта в его модуле (ext_foreign.go)
		return
	}
	if where == "obj" {
		e.Trace.Assign("объект", e.AttrName(k), v)
	} else if p, ok := FormProps[k]; ok {
		e.Trace.Assign("форма", p, v)
	} else if a, ok := e.Form.Attrs.Get(k); ok {
		e.Trace.Assign("форма", a.Name, v)
	} else if a, ok := e.AddedAttrs.Get(k); ok {
		name := k
		if s, ok := dictGet(a, "name").(string); ok && s != "" {
			name = s
		}
		e.Trace.Assign("форма", name, v)
	} else {
		e.Trace.Assign("переменная", k, v)
	}
}

// TraceRowField – trace_row_field: код присвоил поле строки табличной части объекта с известными строками (данные
// сценария под exact, OwnTs): событие row со значением, как его записала строка. С потоком данных поля строк пишет он
// (rt/flow.go, метка строки) – здесь без него, чтобы не дублировать.
func (e *Engine) TraceRowField(row base.Value, key string, st *base.State) {
	ts := e.OwnTs(row, st)
	if ts == "" && base.Ext {
		e.extFormRowField(row, key, st) // (base.Ext) строки таблицы формы – ext_form_rows.go
		return
	}
	if ts == "" || e.Trace.Flow != nil {
		return
	}
	var cols []string
	if tm, ok := e.Meta.TS.Get(ts); ok && tm != nil && tm.Cols != nil {
		cols = tm.Cols.Keys()
	}
	got, ok := st.R(row.(*base.Coll)).P().Get(key)
	field := key
	if ok {
		field = got.Name
	}
	for _, c := range cols {
		if py.Lower(c) == key {
			field = c
			break
		}
	}
	var v base.Value = base.U
	if ok {
		v = got.V
	}
	e.Trace.Row(ts, field, v, "=", 0)
}

// TraceEnsured – trace_ensured: «Если Элемент[Свойство] <> Значение Тогда Элемент[Свойство] = Значение» (условие может
// быть концом «...
// Крючок потока данных (flow.HOOKS): с потоком данных – обёртка Flow, иначе тело раздела.
func (e *Engine) TraceEnsured(cond bsl.Expr, body bsl.Block, st *base.State, line int) {
	if e.Trace != nil && e.Trace.Flow != nil {
		e.Trace.Flow.TraceEnsured(cond, body, st, line)
		return
	}
	e.traceEnsured0(cond, body, st, line)
}

// journalItemName – it["name"] if it else (st.items.get(key) or {}).get("\x00name") or key: имя элемента для журнала.
func (e *Engine) journalItemName(st *base.State, key string) string {
	if it, ok := e.Form.Items.Get(key); ok {
		return it.Name
	}
	if s, ok := dictGet(startProps(st, key), "\x00name").(string); ok && s != "" {
		return s
	}
	return key
}

// traceEnsured0 – trace_ensured без потока данных (тело метода Python): условие ложно, потому что свойство уже такое,
// – событие prop с how «уже»: код ставит это значение, присваивание не понадобилось (общие установщики свойств
// элементов). Исполнение не меняется: выражения – без следа (quiet).
func (e *Engine) traceEnsured0(cond bsl.Expr, body bsl.Block, st *base.State, line int) {
	c := cond
	for {
		a, ok := c.(*bsl.And)
		if !ok {
			break
		}
		c = a.B
	}
	if len(body) == 0 {
		py.Throw("IndexError", "list index out of range")
	}
	op, ok := c.(*bsl.Op)
	s0, isSet := body[0].(*bsl.Set)
	if !ok || op.Sign != "<>" || !isSet || !journalSame(s0.Target, op.A, false) || !journalSame(s0.Value, op.B, false) {
		return
	}
	var obj, name base.Value
	switch t := op.A.(type) {
	case *bsl.M:
		if !journalPlain(t) || !journalPlain(op.B) {
			return // вызовы в выражениях не исполняются второй раз
		}
		obj, name = e.Quiet(t.X, st), t.Key
	case *bsl.I:
		if !journalPlain(t) || !journalPlain(op.B) {
			return
		}
		obj, name = e.Quiet(t.X, st), e.Quiet(t.Index, st)
	default:
		return
	}
	p := ""
	if s, ok := name.(string); ok {
		p, _ = base.FormProps.Get(py.Lower(s))
	}
	it, isItem := obj.(*base.Item)
	if !isItem || it.Key == "" || p == "" || e.Quiet(c, st) != false {
		return
	}
	deps := NewSet[Tok]()
	for _, x := range e.CondDep {
		for _, t := range x.Items() {
			deps.Add(t)
		}
	}
	n := len(e.Trace.Events)
	e.Trace.Prop(e.journalItemName(st, it.Key), p, e.Quiet(op.B, st), line, deps, OptStr{})
	if len(e.Trace.Events) > n {
		ev := e.Trace.Events[len(e.Trace.Events)-1].Data
		ev.Set("how", "уже")
		if _, ok := op.A.(*bsl.I); ok {
			ev.Set("via", "по имени")
		}
	}
}

// GuardIf – guard_if: «Если [... И] А <> Б Тогда А = Б КонецЕсли» – одна ветка без Иначе, в ней только это
// присваивание, выражения без вызовов: при неизвестном сравнении итог на обеих ветках один – А равно Б (при равенстве
// присваивать нечего). Журнал этапов: это служебная проверка, а не условие результата (guard у события). Части «И»
// перед сравнением вычислились в Истину (значения частей – ops, с вычисления условия); исполнение не меняется.
func (e *Engine) GuardIf(s *bsl.If, cond bsl.Expr) bool {
	if len(s.Branches) != 1 || s.HasElse {
		return false
	}
	body := s.Branches[0].Body
	if len(body) != 1 {
		return false
	}
	set, ok := body[0].(*bsl.Set)
	if !ok {
		return false
	}
	c := cond
	for {
		a, ok := c.(*bsl.And)
		if !ok {
			break
		}
		if ops, ok := e.Ops[c]; !ok || ops[0] != true {
			return false
		}
		c = a.B
	}
	op, ok := c.(*bsl.Op)
	if !ok || op.Sign != "<>" || !(journalPlain(op.A) && journalPlain(op.B)) {
		return false
	}
	t, v, a, b := set.Target, set.Value, op.A, op.B
	return (journalSame(t, a, true) && journalSame(v, b, true) || journalSame(t, b, true) && journalSame(v, a, true)) &&
		!journalSame(t, v, true)
}

// TraceChoice – trace_choice: Код поставил, что можно выбрать в поле: параметры или связи параметров выбора,
// ограничение типа – событие свойства элемента, как видимость.
func (e *Engine) TraceChoice(key, prop string, v base.Value, st *base.State, line int) {
	deps := NewSet[Tok]()
	for _, d := range e.RhsDep {
		deps.Add(d.T)
	}
	for _, s := range e.CondDep {
		for _, t := range s.Items() {
			deps.Add(t)
		}
	}
	e.journalNoTrace("prop")
	if line == 0 {
		line = e.CurLine
	}
	e.Trace.Prop(e.journalItemName(st, key), prop, v, line, deps, SomeStr(e.Trace.ChoiceText(v, st)))
}

// TracePlatform – trace_platform: Процедура платформы без действия в исполнителе: сообщение пользователю, код строкой,
// открытие формы.
func (e *Engine) TracePlatform(key string, vals []base.Value) {
	if how, ok := Messages[key]; ok {
		// где текст: Сообщить(Текст), ПоказатьПредупреждение(Оповещение, Текст), ПоказатьВопрос(Оповещение, Текст),
		// ЗаписьЖурналаРегистрации(Событие, Уровень, Метаданные, Данные, Комментарий)
		at := map[string]int{"ПоказатьПредупреждение": 1, "ПоказатьВопрос": 1, "ЗаписьЖурналаРегистрации": 4}[how]
		var text base.Value
		if len(vals) > at {
			text = vals[at]
		}
		if how == "ЗаписьЖурналаРегистрации" && len(vals) > 0 {
			if v0, ok := vals[0].(string); ok {
				if s, ok := text.(string); ok && s != "" {
					text = v0 + ": " + s
				} else {
					text = v0
				}
			}
		}
		// оповещение: Текст – заголовок, Пояснение (третий) – под ним («Создание:» и представление документа);
		// пояснение есть, а текст его неизвестен – многоточие
		note := ""
		if how == "ПоказатьОповещениеПользователя" && len(vals) > 2 && vals[2] != nil {
			if s, ok := vals[2].(string); ok {
				note = py.Strip(s)
			} else {
				note = "…" // многоточие Python – символом, текст байт в байт
			}
		}
		e.journalNoTrace("message")
		e.Trace.Message(how, text, OptStr{}, 0, note)
	} else if how, ok := Dynamic[key]; ok {
		e.journalNoTrace("dynamic")
		e.Trace.Dynamic(how, e.CurLine)
	} else if key == "открытьформу" || key == "openform" {
		e.journalNoTrace("open_form")
		name := OptStr{}
		if len(vals) > 0 {
			if s, ok := vals[0].(string); ok {
				name = SomeStr(s)
			}
		}
		e.Trace.OpenForm(name)
	} else if base.Ext {
		e.extAction(key, vals) // (base.Ext) оповещение, выбор, открытие значения – ext_actions.go
	}
}

// Place – place.
func (e *Engine) Place() string {
	if e.InCa {
		return "условное оформление"
	}
	if len(e.Stack) == 0 {
		return "модуль формы"
	}
	f := e.Stack[len(e.Stack)-1]
	if f.Ctx.Kind == "form" {
		return f.Proc.Name
	}
	return f.Ctx.Name + "." + f.Proc.Name
}

// AttrSeen – attr_seen: Реквизит объекта (where = "obj") или формы ("mod") прочитан: вход, пока код сам его не
// присвоил; ввёл пользователь после кода (UserOver) – снова вход: решает то, что он ввёл (ERP: соглашение ставит
// операцию, пользователь выбирает другую – «Перед записью» очищает реквизиты по ней).
func (e *Engine) AttrSeen(where, k string, v base.Value) {
	if where == "obj" && e.extForeign > 0 { // (base.Ext) реквизит чужого объекта в его модуле (ext_foreign.go)
		return
	}
	if e.Assigned.Has(Key2{where, k}) && !e.UserOver.Has(Key2{where, k}) {
		return
	}
	if where == "obj" {
		if k == "ссылка" {
			e.Seen("mode", k, "Ссылка", v, nil)
			return
		}
		switch v.(type) {
		case *base.Sp, *base.Coll:
			return
		}
		name := e.AttrNames[k]
		if name == "" {
			name = base.Get(base.StdNames, k, k)
		}
		e.Seen("attr", k, name, v, nil)
		return
	}
	if a, ok := e.Form.Attrs.Get(k); ok && !a.Main {
		if _, sp := v.(*base.Sp); !sp {
			e.Seen("fattr", k, a.Name, v, nil)
		}
	}
}

// ConstAssumed – const_assumed: Допущение о константе (const): ссылочного типа – заполнена (Ref filled, составной из
// ссылок – Some), запоминается и в журнал допущений; иначе – как было (ok = false – _MISSING: неизвестно, решит
// допущение условия).
func (e *Engine) ConstAssumed(name string) (base.Value, bool) {
	var types []string
	for _, t := range e.MovConstTypes(name) {
		if t != "" {
			types = append(types, t)
		}
	}
	if len(types) == 0 {
		return nil, false
	}
	refs := make([]*pyre.Match, len(types))
	for i, t := range types {
		m := journalRefRe.Match(t)
		if m == nil || !base.XmlRef.Has(m.Group(1)) || m.Group(1) == "EnumRef" {
			return nil, false
		}
		refs[i] = m
	}
	var v base.Value = &base.Some{Kind: "any"}
	if len(types) == 1 {
		p, _ := base.XmlRef.Get(refs[0].Group(1))
		v = &base.Ref{Kind: "filled", Type: p + "." + py.Lower(refs[0].Group(2))}
	}
	e.Consts[py.Lower(name)] = v
	e.AssumeNote("Константы."+name, "значение константы", v, "", false)
	return v, true
}

// ParamSeen – param_seen: Параметр открытия прочитан; Ключ формы объекта – это режим (новый или записанный объект).
func (e *Engine) ParamSeen(key, text string, v base.Value) {
	if key == "ключ" && e.Form.MainKind == "object" {
		e.Seen("mode", key, "Параметры.Ключ", v, nil)
	} else {
		e.Seen("param", key, text, v, nil)
	}
}

// journalDataKey – key.strip().lower() без префиксов «Объект.», «Запись.» (по очереди, как removeprefix).
func journalDataKey(key string) string {
	k := py.Lower(py.Strip(key))
	for _, p := range []string{"объект.", "object.", "запись.", "record."} {
		k = strings.TrimPrefix(k, p)
	}
	return k
}

// InputSet – input_set: Пользователь ввёл значение в поле (change_field): дальше реквизит – не вход формы (журнал
// входов его чтения не спрашивает – мастер не делает из него вопрос значения при открытии); в зависимостях решений и
// журнале этапов чтения остаются – решает то, что ввёл пользователь.
func (e *Engine) InputSet(key string) {
	low := py.Lower(py.Strip(key))
	obj := false
	for _, p := range []string{"объект.", "object.", "запись.", "record."} {
		obj = obj || strings.HasPrefix(low, p)
	}
	k := journalDataKey(key)
	a := base.Get(base.StdAlias, k, k)
	e.UserSet.Add(a)
	// код присвоил его раньше – дальше значение ввёл пользователь (AttrSeen: снова вход в зависимостях), и из чего
	// код его собрал, поток данных забывает
	ws := []string{"obj", "mod"}
	if obj {
		ws = ws[:1]
	}
	for _, w := range ws {
		if e.Assigned.Has(Key2{w, a}) {
			e.UserOver.Add(Key2{w, a})
		}
	}
	if e.Trace != nil && e.Trace.Flow != nil {
		e.Trace.Flow.Forget(a)
	}
}

// AssignSeen – assign_seen.
func (e *Engine) AssignSeen(where, k string) {
	if where == "obj" && e.extForeign > 0 { // (base.Ext) реквизит чужого объекта в его модуле (ext_foreign.go)
		return
	}
	if e.Journal != JournalOff {
		e.Assigned.Add(Key2{where, k})
		e.UserOver.Discard(Key2{where, k})
		kind := "fattr"
		if where == "obj" {
			kind = "attr"
		}
		if ent, ok := e.Jr.Get(Key2{kind, k}); ok {
			ent.Set("set_by_code", true)
		}
	}
}

// Right – right: Проверка прав кодом → Истина / Ложь / U. Допущения сценария (rights): {"*": "full"} – полные права
// (роли доступны, права есть, привилегированного режима нет), {"*": "readonly"} – только чтение (ролей нет, есть только
// права Чтение и Просмотр); отдельная проверка – по ключу из журнала («роль:имя», «право:имя:объект»,
// «привилегированныйрежим»). По умолчанию права есть, роли и привилегированный режим неизвестны.
func (e *Engine) Right(key, text string, def base.Value) base.Value {
	v := e.Rights[key]
	if _, ok := v.(bool); !ok {
		kind, _, _ := strings.Cut(key, ":")
		switch e.Rights["*"] {
		case "full":
			v = kind != "привилегированныйрежим"
		case "readonly":
			parts := strings.Split(key, ":")
			if kind == "право" && len(parts) < 2 {
				py.Throw("IndexError", "list index out of range")
			}
			v = kind == "право" && base.ReadRights[parts[1]]
		default:
			v = def
		}
	}
	if e.Journal != JournalOff {
		var value any
		if b, ok := v.(bool); ok {
			value = b
		}
		e.Seen("right", key, text, v, NewDict("value", value))
	}
	return v
}

// journalConstTypes – sample["const_types"]: типы константы по имени (пример мастера); nil – нет.
func (e *Engine) journalConstTypes() func(name string) []string {
	f, _ := dictGet(e.Sample, "const_types").(func(name string) []string)
	return f
}

var (
	journalRefType  = pyre.MustCompile(`(?:cfg:)?\w+Ref\.`, 0)
	journalEnumType = pyre.MustCompile(`(?:cfg:)?EnumRef\.`, 0)
)

// journalRefTypes – all(re.match(r"(?:cfg:)?\w+Ref\.", t) and not re.match(r"(?:cfg:)?EnumRef\.", t) for t in types or
// ["-"]): все типы – ссылки, не перечисления (типов нет – нет).
func journalRefTypes(types []string) bool {
	if len(types) == 0 {
		return false
	}
	for _, t := range types {
		if journalRefType.Match(t) == nil || journalEnumType.Match(t) != nil {
			return false
		}
	}
	return true
}

// Const – const: Константы.Имя.Получить(): значение из данных сценария («Константы.Имя»), иначе неизвестно; в режиме
// допущений («пустая база», movements["const_types"]) константа ссылочного типа (не перечисление) – заполнена, какая –
// неизвестно: пустыми допущение делает данные базы, а не её настройки (база, где проводят, настроена: валюта
// управленческого учета задана) – допущение «Константы.Имя». В базе с историей – базе после первого запуска – порядок:
// записал код (история, сценарий) → данные сценария → начальное заполнение (initConsts) → как в новой базе.
func (e *Engine) Const(name string) base.Value {
	low := py.Lower(name)
	if e.Track && e.BaseLive() && e.BaseConsts != nil {
		if v, ok := e.BaseConsts.Get(low); ok {
			return v // записал код в базе примера (Константы.Имя.Установить)
		}
	}
	v, ok := e.Consts[low]
	if !ok {
		got := e.initConst(low)
		if ct := e.journalConstTypes(); got == base.U && truthy(e.Sample) && ct != nil && journalRefTypes(ct(name)) {
			// ссылку первый запуск записал, какую – неизвестно: как незаписанная ссылочная константа базы с
			// историей – запись примера (ERP: единица измерения веса – из классификатора, которого в базе нет)
			got = base.Missing
		}
		if got != base.Missing { // записал первый запуск базы (начальное заполнение)
			if e.Journal != JournalOff {
				var val any
				if got != base.U {
					val = e.ValueText(got, nil)
				}
				e.Seen("const", low, name, got, NewDict("value", val))
			}
			return got
		}
	}
	if !ok && e.extRows != nil {
		v, ok = e.extBaseConst(name) // (base.Ext) константа из данных базы: ext_base_rows.go
	}
	if !ok && e.Assume && e.MovConstTypes != nil {
		v, ok = e.ConstAssumed(name)
	}
	if e.Journal != JournalOff {
		if ok {
			e.Seen("const", low, name, v, NewDict("value", e.ValueText(v, nil)))
		} else {
			e.Seen("const", low, name, base.U, NewDict("value", nil))
		}
	}
	ct := e.journalConstTypes()
	src := base.Tuple{"Constant", name, nil, ""}
	if e.Track && ct != nil && ok {
		// пример мастера: константа, заданная ответом const:, – тоже данные базы (источник, пример – рядом)
		types := ct(name)
		var raw any = v
		if r, ok := e.journalConstsRaw.Get(low); ok {
			raw = r
		}
		e.SrcAnswers.SetDefault(py.Lower(base.Get(base.RuKinds, "Constant", "")+"."+name), raw)
		return e.SrcRead(src, types, 1, name, nil, e.SampleValue(types, 1, name, name))
	}
	if !ok && truthy(e.Sample) && ct != nil {
		// режим примерных данных: значение константы – пример по её типу (перечисление – первое значение)
		types := ct(name)
		if e.Track && e.BaseNew && journalOneType(types, "xs:decimal") {
			return int64(0) // база с историей – новая: числовая константа, которую никто не записал, – 0
		}
		if e.Track && e.BaseNew && len(types) == 1 &&
			(strings.HasPrefix(types[0], "EnumRef.") || strings.HasPrefix(types[0], "cfg:EnumRef.")) {
			// и константа-перечисление – пустая ссылка, как в новой базе 1С, а не первое значение («Методика управления
			// производством» пустая: ERP считает, что график производства ведётся – не «Без планирования»)
			return base.EmptyValue(types)
		}
		if e.Track && e.BaseNew && journalOneType(types, "xs:boolean") {
			// и булева – Ложь; хранит функциональную опцию – значение опции (опция и её константа в 1С – одно
			// значение: не задал ни профиль, ни база – включена, Engine.FoValue)
			on, _ := e.constFo(name)
			return on
		}
		x := e.SampleValue(types, 1, name, name)
		s, isStr := x.(string)
		if x != base.U && !isStr || isStr && s != name+" 1" {
			if e.Track {
				// пример мастера: константа – данные базы, источник (значение задаётся ответом const:)
				return e.SrcRead(src, types, 1, name, nil, x)
			}
			return x
		}
	} else if s, isStr := v.(string); ok && isStr && truthy(e.Sample) && ct != nil {
		// значение из данных сценария строкой – по типу константы (перечисление – по имени или синониму)
		if types := ct(name); len(types) > 0 {
			if e.Track {
				return e.AnswerValue(s, types, "Константы."+name)
			}
			return e.Convert(s, types, "Константы."+name)
		}
	}
	if !ok {
		return e.Rt().Empty("?")
	}
	return v
}

// QuerySeen – query_seen: Запрос к базе исполнен: его таблицы – в журнал (данные базы неизвестны).
func (e *Engine) QuerySeen(c *base.Coll, st *base.State) {
	var text base.Value
	if p := st.R(c).P(); p != nil {
		text, _ = p.Get1("текст")
	}
	var tables []string
	if s, ok := text.(string); ok {
		seen := map[string]bool{}
		for _, m := range journalTablesRe.FindIter(s) {
			if g := m.Group(1); !seen[g] {
				seen[g] = true
				tables = append(tables, g)
			}
		}
		slices.Sort(tables)
	}
	name := "текст неизвестен"
	if len(tables) > 0 {
		name = strings.Join(tables[:min(4, len(tables))], ", ")
		if len(tables) > 4 {
			name += " и ещё " + strconv.Itoa(len(tables)-4)
		}
	}
	e.Seen("query", py.Lower(name), name, base.U, nil)
}

// journalOneType – a["types"] == [t].
func journalOneType(types []string, t string) bool { return len(types) == 1 && types[0] == t }

// Initial – initial.
func (e *Engine) Initial() *base.State {
	rt := e.Rt()
	tok := rt.NextTok()
	rt.Tok = tok
	form, m := e.Form, e.Meta
	mod := py.NewDict[string, base.Value]()
	for k := range e.ModVars.All() {
		mod.Set(k, nil)
	}
	for key, a := range form.Attrs.All() {
		switch {
		case a.Main && form.MainKind == "object":
			mod.Set(key, &base.Sp{Kind: "obj"})
		case base.Ext && extIsDynlist(a) && !truthy(e.Sample):
			mod.Set(key, e.extDynlist(a)) // (base.Ext) динамический список – ext_dynlist_filter.go
		case a.Main:
			mod.Set(key, base.U)
		case base.Ext && journalOneType(a.Types, "v8:ValueTree"):
			mod.Set(key, extFormTree(rt, a)) // (base.Ext) пустое дерево формы – ext_form_rows.go
		default:
			mod.Set(key, rt.AttrInitial(a))
		}
	}
	if truthy(e.Sample) {
		for key, a := range form.Attrs.All() {
			switch {
			case journalOneType(a.Types, "mxl:SpreadsheetDocument"):
				mod.Set(key, rt.MxlDoc(nil, nil)) // пустой табличный документ реквизита формы
			case journalOneType(a.Types, "v8:ValueListType"):
				mod.Set(key, rt.Plist("vl", nil, false, false)) // пустой список значений реквизита формы
			case journalOneType(a.Types, "dcsset:SettingsComposer") && e.Track:
				// компоновщик настроек реквизита формы – новый, не инициализированный: код формы обработки
				// инициализирует его схемой из макета и берёт настройки (ПолучитьНастройки) для компоновки
				mod.Set(key, rt.Composer(nil, nil))
			case a.List != nil && !a.Main && e.Track:
				// динамический список реквизита формы: компоновщик с настройками списка, текст запроса, основная
				// таблица – код формы ставит отбор и параметры; строки после нажатий – dynlistRows (TablesNow)
				var parsed *base.Setting
				if a.List.Settings != nil {
					parsed = dcs.ParseSettings(a.List.Settings, nil)
				}
				mod.Set(key, rt.Dynlist(a, parsed))
			case journalOneType(a.Types, "v8:ValueTree") && e.Track:
				// дерево данных формы (ДанныеФормыДерево): пустое, колонки – из Form.xml (_form_tree)
				cols := make([]base.Value, len(a.Cols))
				for i, c := range a.Cols {
					td, _ := base.Td(c.Types).(*base.TypeDesc)
					cols[i] = rt.VtCol(c.Name, td, c.Title)
				}
				vt := rt.Vtree(cols)
				vt.B.P().Set("\x00fdt", base.H(true))
				mod.Set(key, vt)
			}
		}
	}
	mod.Set("толькопросмотр", false)
	mod.Set("заголовок", form.Title)
	if truthy(e.Sample) && e.Track || base.Ext {
		// форма только что открыта: данные не меняли; (base.Ext) и без примера – присваивание кодом идёт в журнал
		// свойством формы (ext_item_props.go)
		mod.Set("модифицированность", false)
	}
	if base.Ext {
		// (base.Ext) АвтоЗаголовок – свойство формы, а не переменная процедуры: присваивание кодом – в журнал (значение
		// из Form.xml исполнитель не читает – неизвестно; итог form_autotitle – только если код поставил)
		mod.Set("автозаголовок", base.U)
	}
	if form.Report {
		// свойства формы отчёта (расширение формы для отчёта): ключ варианта до загрузки не выбран (Неопределено –
		// выбирает платформа, load_variant); ключ назначения использования – общее свойство формы
		for _, kv := range []struct {
			k string
			v base.Value
		}{{"ключтекущеговарианта", nil}, {"представлениетекущеговарианта", ""},
			{"ключтекущихпользовательскихнастроек", nil}, {"представлениетекущихпользовательскихнастроек", ""},
			{"вариантмодифицирован", false}, {"пользовательскиенастройкимодифицированы", false},
			{"типформыотчета", &base.SysVal{Enum: "типформыотчета", Name: form.ReportType}},
			{"ключназначенияиспользования", ""}} {
			mod.Set(kv.k, kv.v)
		}
	}
	obj := py.NewDict[string, base.Value]()
	// ссылка нового объекта – пустая, пока он не записан (new: запросы по ней записей не находят, q_unwritten)
	var own base.Value = base.U
	ref, hasRef := base.KindRef.Get(m.Kind)
	if hasRef {
		own = &base.Ref{Kind: "empty", Type: ref + "." + startLowerName(m.Name), New: true}
	}
	if form.MainKind == "object" {
		// новый объект: пустые значения типов, у реквизита со значением заполнения в метаданных – оно
		for n, a := range m.Attrs.All() {
			if a.Fill != nil {
				obj.Set(py.Lower(n), e.FillValue(a))
			} else {
				obj.Set(py.Lower(n), base.EmptyValue(a.Types))
			}
		}
		for _, ts := range m.TS.Keys() {
			obj.Set(py.Lower(ts), &base.Sp{Kind: "table", Name: ts})
		}
		obj.Set("ссылка", own)
		obj.Set("пометкаудаления", false)
		obj.Set("дополнительныесвойства", rt.Empty("struct"))
		switch m.Kind {
		case "Catalog", "ChartOfCharacteristicTypes", "ChartOfAccounts", "ChartOfCalculationTypes", "ExchangePlan":
			r, ok := own.(*base.Ref)
			if !ok {
				py.Throw("AttributeError", "'_Unknown' object has no attribute 'type'")
			}
			obj.Set("код", "")
			obj.Set("наименование", "")
			obj.Set("родитель", &base.Ref{Kind: "empty", Type: r.Type})
			obj.Set("этогруппа", false)
			obj.Set("предопределенный", false)
		}
		switch m.Kind {
		case "Document", "BusinessProcess", "Task":
			obj.Set("номер", "")
			obj.Set("дата", base.EmptyDate)
		}
		if m.Kind == "Document" {
			obj.Set("проведен", false)
		}
		if e.Schema != nil {
			// отчёт с основной схемой: схема и компоновщик, инициализированный настройками по умолчанию (первый
			// вариант схемы) – до загрузки варианта формой
			obj.Set("схемакомпоновкиданных", e.SchemaObj())
			first := e.Parsed(nil)
			obj.Set("компоновщикнастроек", rt.Composer(rt.DcSettings(first), nil))
		}
	}
	e.Params = py.NewDict[string, base.Value]()
	for k, t := range form.Params.All() {
		e.Params.Set(k, base.EmptyValue(t))
	}
	switch form.MainKind {
	case "object":
		e.Params.Set("ключ", own)
		e.Params.Set("значениекопирования", nil)
		e.Params.Set("основание", nil)
		e.Params.Set("значениязаполнения", rt.Empty("fstruct"))
	case "list":
		e.Params.Set("отбор", rt.Empty("fstruct"))
		e.Params.Set("текущаястрока", nil)
		e.Params.Set("режимвыбора", false)
		e.Params.Set("множественныйвыбор", false)
	}
	if form.Report {
		// параметры формы отчёта (расширение формы для отчёта), которые форма не объявила: не переданы –
		// Неопределено
		for _, k := range []string{"вариант", "ключварианта", "представлениеварианта", "пользовательскиенастройки",
			"ключпользовательскихнастроек", "представлениепользовательскихнастроек", "фиксированныенастройки",
			"расшифровка", "источникдоступныхнастроек", "режимотображениярезультата", "отбор"} {
			e.Params.SetDefault(k, nil)
		}
		e.Params.SetDefault("сформироватьприоткрытии", false)
		if v, _ := e.Params.Get("отбор"); v == nil {
			e.Params.Set("отбор", rt.Empty("struct")) // Отбор формы отчёта – структура, не передан – пустая
		}
	}
	frames := []*base.Vars{rt.NewVars(nil)}
	modV := rt.NewVars(&base.Vars{Dict: *mod})
	objV := rt.NewVars(&base.Vars{Dict: *obj})
	return rt.NewState(frames, modV, nil, objV, nil, map[int64]*base.Body{}, map[int64]*base.Body{},
		base.NewLog(nil, []int64{}, 0), tok)
}

// FillValue – fill_value: Значение заполнения реквизита из метаданных (FillValue): ("тип XML", текст).
func (e *Engine) FillValue(a *meta.Attr) base.Value {
	t, text := a.Fill.Type, a.Fill.Text
	switch t {
	case "boolean":
		return text == "true"
	case "decimal":
		var v base.Value
		if err := py.Catch(func() { v = base.Norm(py.ParseFloat(text)) }); err != nil {
			if err.Type != "ValueError" {
				panic(err)
			}
			return base.U
		}
		return v
	case "string":
		return text
	case "DesignTimeRef":
		parts := strings.Split(text, ".")
		if len(parts) >= 4 && (parts[0] == "Enum" || parts[0] == "Перечисление") &&
			(parts[2] == "EnumValue" || parts[2] == "ЗначениеПеречисления") {
			return &base.Ref{Kind: "enum", Type: "перечислениессылка." + py.Lower(parts[1]), Name: py.Lower(parts[3])}
		}
		if l := parts[len(parts)-1]; l == "EmptyRef" || l == "ПустаяСсылка" {
			return base.EmptyValue(a.Types)
		}
	}
	return base.U
}

// journalMetaAttr – meta["attrs"].get(next((n for n in meta["attrs"] if n.lower() == k), "")): реквизит по ключу.
func (e *Engine) journalMetaAttr(k string) *meta.Attr {
	for n, a := range e.Meta.Attrs.All() {
		if py.Lower(n) == k {
			return a
		}
	}
	return nil
}

// journalDateTime – {"datetime": True}: дата документа – всегда с временем.
var journalDateTime = &meta.Attr{Quals: meta.Quals{DateTime: true}}

// journalFormAttr – реквизит формы как attr у display (квалификаторы типа).
func journalFormAttr(a *base.FormAttr) *meta.Attr { return &meta.Attr{Types: a.Types, Quals: a.Quals} }

// ApplyData – apply_data: Данные сценария: реквизит объекта или формы, «Параметры.X», «Константы.X».
// value – данные сценария (JSON).
func (e *Engine) ApplyData(st *base.State, key string, value any) {
	if base.Ext && e.extFormData(st, key, value) { // (base.Ext) строки таблицы формы – ext_form_rows.go
		return
	}
	if base.Ext && e.extWriteData(key, value) { // (base.Ext) ПараметрыЗаписи – ext_write_params.go
		return
	}
	k := journalDataKey(key)
	if strings.HasPrefix(k, "параметры.") || strings.HasPrefix(k, "parameters.") {
		_, n, _ := strings.Cut(k, ".")
		_, rest, _ := strings.Cut(key, ".")
		e.Params.Set(n, e.Scen(e.ParamValue(n, value, key), "param:"+rest))
		return
	}
	if strings.HasPrefix(k, "константы.") || strings.HasPrefix(k, "constants.") {
		_, n, _ := strings.Cut(k, ".")
		e.Consts[n] = base.Loose(value)
		if e.journalConstsRaw == nil {
			e.journalConstsRaw = py.NewDict[string, any]()
		}
		e.journalConstsRaw.Set(n, value) // пример мастера: ответ как есть
		return
	}
	if (strings.HasPrefix(k, "настройки.") || strings.HasPrefix(k, "settings.")) && e.Schema != nil {
		_, n, _ := strings.Cut(k, ".")
		e.SettingData[n] = value // пользовательская настройка отчёта (user_copy)
		return
	}
	k = base.Get(base.StdAlias, k, k)
	if e.Meta != nil && e.Meta.Meta != nil {
		for n := range e.Meta.TS.All() {
			if py.Lower(n) != k {
				continue
			}
			rows, ok := value.([]any)
			if x := extTsFilled(value); x != nil {
				rows, ok = x, true // (base.Ext) «заполнено» – одна строка, ext_ts_filled.go
			}
			if ok && st.Obj.Has(k) {
				st.Put(st.Obj, k, e.TsRows(n, rows, key))
				e.Given.Add(k)
				return
			}
			break
		}
	}
	attr := e.journalMetaAttr(k)
	if st.Obj.Has(k) {
		// ответ мастера: у ссылки «№N» – пример N, имя предопределённого – он (answer_value), иначе – convert
		types := base.Get(base.StdTypes, k, []string{})
		if attr != nil {
			types = attr.Types
		}
		st.Put(st.Obj, k, e.Scen(e.AnswerValue(value, types, key), "data:"+e.AttrName(k)))
		e.Given.Add(k)
		// дата документа – всегда с временем
		show := attr
		if show == nil && k == "дата" {
			show = journalDateTime
		}
		v, _ := st.Obj.Get(k)
		e.Shown.Set(k, e.Display(v, show))
	} else if a, ok := e.Form.Attrs.Get(k); ok && !a.Main {
		st.Put(st.Mod, k, e.Scen(e.AnswerValue(value, a.Types, key), "data:"+a.Name))
		e.GivenForm.Add(k)
		v, _ := st.Mod.Get(k)
		e.Shown.Set(k, e.Display(v, journalFormAttr(a)))
	} else {
		e.Unused = append(e.Unused, key)
	}
}

// TsRows – ts_rows: строки табличной части из данных сценария ([{колонка: значение}]) – таблица ровно с этими
// строками, как у объекта, которому пользователь их ввёл; значение – по типу колонки (Convert), колонка без значения –
// пустая, как у новой строки. Колонок, которых нет в метаданных, – в Unused.
func (e *Engine) TsRows(ts string, rows []any, key string) base.Value {
	tm, ok := e.Meta.TS.Get(ts)
	if !ok {
		py.Throw("KeyError", py.ReprStr(ts))
	}
	vt := e.TsUnload(ts).(*base.Coll)
	vt.B.P().Set("\x00ts", base.H(ts))
	body := base.VtRows(vt, nil).B.L()
	rt := e.Rt()
	for i, vals := range rows {
		got := py.NewDict[string, [2]any]()
		switch d := vals.(type) {
		case *Dict:
			for c, v := range d.All() {
				got.Set(py.Lower(c), [2]any{c, v})
			}
		default:
			if truthy(vals) {
				py.Throw("AttributeError", "'"+startTypeName(vals)+"' object has no attribute 'items'")
			}
		}
		r := rt.NewColl("p:vtrow", base.PropsOf("\x00vt", base.H(vt),
			"номерстроки", base.E("НомерСтроки", int64(i+1))), 0, false)
		if base.Ext && got.Len() == 0 {
			r.B.P().Set(extScenRow, base.H(true)) // (base.Ext) пустая строка сценария – поля по соглашению: ext_assume_scen_row.go
		}
		where := key + "[" + strconv.Itoa(i+1) + "]."
		if tm != nil && tm.Cols != nil {
			for c, x := range tm.Cols.All() {
				var types []string
				if x != nil {
					types = x.Types
				}
				var v any
				if g, ok := got.Get(py.Lower(c)); ok {
					got.Delete(py.Lower(c))
					v = g[1]
				}
				var val base.Value
				if v == nil {
					val = base.EmptyValue(types)
				} else {
					val = e.Convert(v, types, where+c)
				}
				r.B.P().Set(py.Lower(c), base.E(c, val))
			}
		}
		for _, g := range got.All() {
			e.Unused = append(e.Unused, where+g[0].(string))
		}
		body.Append(r)
	}
	return vt
}

// journalLooseEmpty – _loose(value) in (None, False, ""): == Python (0 и 0.0 – тоже False).
func journalLooseEmpty(v base.Value) bool {
	switch x := v.(type) {
	case nil:
		return true
	case bool:
		return !x
	case string:
		return x == ""
	}
	return base.Num(v) && py.IsZero(base.Plain(v))
}

// ParamValue – param_value: Параметр открытия из данных сценария: объявленный в форме – по своему типу; ссылочный
// стандартный (Основание, ЗначениеКопирования, ТекущаяСтрока) – «заполнен» или Неопределено; флажки выбора – булево.
func (e *Engine) ParamValue(n string, value any, key string) base.Value {
	switch x := value.(type) {
	case *Dict, []any:
		return e.SampleParam(value) // объект, массив, ссылка «ref:Тип.Имя» (форма печати)
	case string:
		if strings.HasPrefix(py.Lower(x), "ref:") {
			return e.SampleParam(value)
		}
	}
	var types []string
	got, _ := e.Form.Params.Get(n)
	for _, t := range got {
		if t != "" {
			types = append(types, t)
		}
	}
	if len(types) == 1 {
		return e.Convert(value, types, key)
	}
	if base.Ext && len(types) == 0 {
		if v, ok := extParamRef(value); ok {
			return v // (base.Ext) пустая ссылка своего типа у параметра без типа: ext_param_ref.go
		}
	}
	if base.RefParams[n] {
		if journalLooseEmpty(base.Loose(value)) {
			return nil
		}
		return &base.Some{Kind: "any"}
	}
	if base.BoolParams[n] {
		if b, ok := base.AsBool(value).(bool); ok {
			return b
		}
		return value
	}
	if base.Ext && len(types) == 0 {
		if v, ok := e.extParamEnum(value, key); ok {
			return v // (base.Ext) значение перечисления у параметра без типа: ext_param_enum.go
		}
	}
	return base.Loose(value)
}

// journalFixed – f"{x:,.{n}f}": фиксированная запятая с группами разрядов через «,» (x ≥ 0).
func journalFixed(x float64, n int) string {
	switch {
	case math.IsInf(x, 0):
		return "inf"
	case math.IsNaN(x):
		return "nan"
	}
	s := strconv.FormatFloat(x, 'f', n, 64)
	whole, frac, dot := strings.Cut(s, ".")
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if dot {
		b.WriteByte('.')
		b.WriteString(frac)
	}
	return b.String()
}

// journalDigits – int(s) Python (цифры Unicode – тоже).
func journalDigits(s string) int {
	n, err := py.ParseInt(s)
	if err != nil {
		panic(err)
	}
	return int(n.Int64())
}

// Display – display: Как поле показывает значение из данных сценария (формат по умолчанию для типа реквизита attr: дата
// – с временем у DateFractions=DateTime, число – с группами разрядов и знаками после запятой из квалификатора);
// неизвестно – None (поле остаётся пустым).
// attr nil – None.
func (e *Engine) Display(v base.Value, attr *meta.Attr) base.Value {
	switch x := v.(type) {
	case nil, bool:
		return v
	case *base.Date:
		if x.S == base.EmptyDate.S {
			return ""
		}
		s := x.S
		d := py.Slice(s, 6, 8) + "." + py.Slice(s, 4, 6) + "." + py.Slice(s, 0, 4)
		if attr != nil && attr.DateTime {
			return d + " " + strconv.Itoa(journalDigits(py.Slice(s, 8, 10))) + ":" + py.Slice(s, 10, 12) + ":" +
				py.Slice(s, 12, 14)
		}
		return d
	}
	if base.Num(v) && attr != nil && attr.Fraction != nil {
		p := base.Plain(v)
		s := strings.NewReplacer(",", " ", ".", ",").Replace(journalFixed(py.ToFloat(py.Abs(p)), *attr.Fraction))
		if py.Lt(p, int64(0)) {
			return "-" + s
		}
		return s
	}
	if base.Num(v) {
		return py.Str(base.Plain(v))
	}
	if s, ok := e.ToStr(v, nil).(string); ok {
		return s
	}
	return nil
}

var journalWsRe = pyre.MustCompile(`\s+`, 0)

// typedFilled – typed_filled: значение составного типа, заданное типом: имя объекта метаданных («СтатьиДоходов»),
// «Вид.Имя» («ПланВидовХарактеристик.СтатьиДоходов»), тип ссылки или синоним объекта («Статьи доходов» – так профиль
// называет тип) → заполненная ссылка этого типа (элемент неизвестен); не тип колонки – nil. Условие запроса «Поле
// ССЫЛКА ПланВидовХарактеристик.Имя» с ним выполняется, со строкой – нет.
func (e *Engine) typedFilled(value string, types []string) *base.Ref {
	want := py.Lower(journalWsRe.Sub("", value, 0))
	mo := e.MovMetaOf
	if mo == nil {
		mo = e.MetaOf
	}
	for _, t := range types {
		m := journalRefRe.Match(t)
		if m == nil || !base.XmlRef.Has(m.Group(1)) || m.Group(1) == "EnumRef" {
			continue
		}
		kind, name := strings.TrimSuffix(m.Group(1), "Ref"), m.Group(2)
		p, _ := base.XmlRef.Get(m.Group(1))
		rt := p + "." + py.Lower(name)
		ru := base.Get(base.RuKinds, kind, kind)
		if want == py.Lower(name) || want == py.Lower(ru+"."+name) || want == py.Lower(kind+"."+name) || want == rt {
			return &base.Ref{Kind: "filled", Type: rt}
		}
		var md *meta.Meta
		if mo != nil && mo.Of != nil {
			md = mo.Of(kind, name)
		}
		if md != nil && md.Synonym != "" && py.Lower(journalWsRe.Sub("", md.Synonym, 0)) == want {
			return &base.Ref{Kind: "filled", Type: rt}
		}
	}
	return nil
}

// Convert – convert: Значение из данных сценария по типу реквизита. «заполнено» – заполнено неизвестным значением;
// «заполнено: <представление>» – так же, но поле показывает представление (ссылка, составной тип).
// value – данные сценария (JSON).
func (e *Engine) Convert(value any, types []string, key string) base.Value {
	t := ""
	if len(types) == 1 {
		t = types[0]
	}
	switch x := value.(type) {
	case *base.Date, *base.Some:
		return value // значение исполнителя (ввод пользователя: дата сеанса, заполненная дата)
	case nil:
		return base.EmptyValue(types)
	case *Dict:
		if base.Ext {
			if r := e.extBaseRef(x, types); r != nil {
				return r // (base.Ext) ссылка с идентификатором 1С: ext_base_rows.go
			}
		}
	}
	if value == "" {
		return base.EmptyValue(types)
	}
	str := canon.PyStr(value)
	var pres base.Value
	if s, ok := value.(string); ok {
		if m := journalFilledRe.FullMatch(py.Strip(s)); m != nil {
			pres = m.Group(1)
		}
	}
	if low := py.Lower(py.Strip(str)); t == "" && (value == true || pres != nil || low == "заполнено" || low == "filled") {
		return &base.Some{Kind: "any", Pres: pres} // составной тип: заполнено, чем – неизвестно
	}
	if s, ok := value.(string); ok && t == "" && len(types) > 1 {
		if ref := e.typedFilled(s, types); ref != nil {
			return ref
		}
	}
	switch t {
	case "xs:boolean":
		return base.AsBool(value)
	case "xs:decimal":
		// представление числа: группы разряда – пробелом, в том числе неразрывным
		var v base.Value
		if err := py.Catch(func() {
			v = base.Norm(py.ParseFloat(strings.ReplaceAll(journalSpaceRe.Sub("", str, 0), ",", ".")))
		}); err != nil {
			if err.Type != "ValueError" {
				panic(err)
			}
			return base.U
		}
		return v
	case "xs:string":
		return str
	case "xs:dateTime":
		m := journalDateRe.FullMatch(py.Strip(str))
		if m == nil {
			return base.U
		}
		h := 0
		if g, ok := m.GroupOK(4); ok && g != "" {
			h = journalDigits(g)
		}
		or00 := func(i int) string {
			if g, ok := m.GroupOK(i); ok && g != "" {
				return g
			}
			return "00"
		}
		hh := strconv.Itoa(h)
		if len(hh) < 2 {
			hh = "0" + hh
		}
		return &base.Date{S: m.Group(3) + m.Group(2) + m.Group(1) + hh + or00(5) + or00(6)}
	}
	if m := journalRefRe.Match(t); m != nil && base.XmlRef.Has(m.Group(1)) {
		p, _ := base.XmlRef.Get(m.Group(1))
		rt := p + "." + py.Lower(m.Group(2))
		if m.Group(1) == "EnumRef" {
			vals := e.EnumList(m.Group(2))
			s := py.Lower(py.Strip(str))
			if base.Ext { // (base.Ext) «Перечисление.Тип.Имя» – значение перечисления: ext_enum_data.go
				if n, empty, ok := extEnumData(str, m.Group(2)); ok {
					if empty {
						return &base.Ref{Kind: "empty", Type: rt}
					}
					s = n
				}
			}
			for _, x := range vals {
				if s == py.Lower(x[0]) || s == py.Lower(x[1]) {
					return &base.Ref{Kind: "enum", Type: rt, Name: py.Lower(x[0]), Pres: x[1]}
				}
			}
			// непустое представление, которого нет среди значений (список выбора поля заполняет код): значение
			// заполнено, какое – неизвестно
			note := "данные сценария «" + key + "»: в перечислении " + m.Group(2) + " нет значения «" + str +
				"» – заполнено неизвестным значением"
			if len(vals) > 0 {
				names := make([]string, 0, 12)
				for _, x := range vals[:min(12, len(vals))] {
					names = append(names, x[0])
				}
				note += " (есть: " + strings.Join(names, ", ") + ")"
			}
			e.Note(note)
			if pres == nil {
				pres = str
			}
			return &base.Ref{Kind: "filled", Type: rt, Pres: pres}
		}
		if value == true {
			return &base.Ref{Kind: "filled", Type: rt}
		}
		if s, ok := value.(string); ok && e.Exact {
			if p, ok := base.Predefined(py.Strip(s)).(*base.Ref); ok && p.Type == rt {
				return p
			}
		}
		if pres != nil {
			return &base.Ref{Kind: "filled", Type: rt, Pres: pres}
		}
		if _, ok := value.(bool); ok {
			return &base.Ref{Kind: "empty", Type: rt}
		}
		return &base.Ref{Kind: "filled", Type: rt, Pres: str}
	}
	return value
}

// EnumList – enum_list.
func (e *Engine) EnumList(name string) [][2]string {
	low := py.Lower(name)
	got, ok := e.enums[low]
	if !ok {
		got = append([][2]string{}, e.EnumValues(name)...)
		e.enums[low] = got
	}
	return got
}

// journalPanelRows – list((panel.get("snapshot") or {}).values()) + [panel.get("group") or {}]: записи снимка панели
// настроек отчёта (settings_items).
func journalPanelRows(p *Dict) []*Dict {
	var out []*Dict
	switch s := dictGet(p, "snapshot").(type) {
	case *py.Dict[string, *Dict]:
		out = append(out, s.Values()...)
	case *Dict:
		for _, r := range s.Values() {
			d, _ := r.(*Dict)
			out = append(out, d)
		}
	}
	g, _ := dictGet(p, "group").(*Dict)
	return append(out, g)
}

// journalOrNil – значение для результата: nil-указатель – None.
func journalOrNil(d *Dict) any {
	if d == nil {
		return nil
	}
	return d
}

// journalStrs – список строк как список Python.
func journalStrs(xs []string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

// journalSorted – sorted(xs) строк как список Python.
func journalSorted(xs []string) []any {
	s := slices.Clone(xs)
	slices.Sort(s)
	return journalStrs(s)
}

// journalSkipped – sorted(set(self.skipped) | set(self.over)): откаченные – в этом исполнении и в прошлых.
func (e *Engine) journalSkipped() []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range append(slices.Clone(e.Skipped), e.Over.Keys()...) {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	slices.Sort(out)
	return out
}

// Result – result.
func (e *Engine) Result(st *base.State) *Dict {
	kinds := []string{"visible", "enabled", "readonly", "title", "page", "switch", "collapsed", "why", "fo", "text",
		"required", "status"}
	out := NewDict()
	for _, k := range kinds {
		out.Set(k, NewDict())
	}
	part := func(k string) *Dict { d, _ := out.Get(k); return d.(*Dict) }
	unknown := []string{}
	tree := e.Tree(st, &unknown)
	add, _ := dictGet(tree, "add").([]any)
	drawn := map[string]bool{} // добавленные кодом – только нарисованные
	for _, r := range add {
		if s, ok := dictGet(r.(*Dict), "name").(string); ok {
			drawn[s] = true
		}
	}
	// снимок метода панели настроек отчёта: свойства – как их задал метод, а не то, что стало после кода
	inSnap := map[string]bool{}
	for _, n := range anyList(dictGet(tree, "snapshot")) {
		if s, ok := n.(string); ok {
			inSnap[s] = true
		}
	}
	snap := map[string]*Dict{}
	for _, r := range journalPanelRows(e.Panel) {
		if s, ok := dictGet(r, "\x00name").(string); ok && inSnap[s] {
			snap[s] = r
		}
	}
	var extProps *Dict // (base.Ext) остальные свойства элементов, которые поставил код (ext_item_props.go)
	for key, pv := range st.Items.All() {
		props, _ := pv.(*Dict)
		it, isXML := e.Form.Items.Get(key)
		var name string
		if isXML {
			name = it.Name
		} else {
			s, ok := dictGet(props, "\x00name").(string)
			if !ok || !drawn[s] {
				if s, ok = e.extUndrawn(key, st); !ok { // (base.Ext) не нарисован – ext_item_props.go
					continue
				}
			}
			name = s
		}
		if r, ok := snap[name]; ok {
			props = r
		}
		xmlOf := func() *base.FormItem { // (base.Ext) элемент Form.xml; добавлен кодом – nil
			if isXML {
				return it
			}
			return nil
		}
		for p, v := range props.All() {
			switch p {
			case "видимость":
				if b, ok := v.(bool); ok {
					part("visible").Set(name, b)
					if w, ok := e.Why.Get(key); ok {
						part("why").Set(name, w)
					}
					if fo, _ := e.VisFo.Get(key); fo.Len() > 0 {
						part("fo").Set(name, journalSorted(fo.Items()))
					}
				} else {
					unknown = append(unknown, name)
				}
			case "доступность":
				if b, ok := v.(bool); ok {
					part("enabled").Set(name, b)
				} else if base.Ext && base.Unknown(v) {
					extProps = e.extItemProp(extProps, xmlOf(), name, "p:"+p, v) // (base.Ext) ext_item_props.go
				}
			case "толькопросмотр":
				if b, ok := v.(bool); ok {
					part("readonly").Set(name, b)
				} else if base.Ext && base.Unknown(v) {
					extProps = e.extItemProp(extProps, xmlOf(), name, "p:"+p, v)
				}
			case "заголовок":
				if s, ok := v.(string); ok {
					part("title").Set(name, s)
				} else if _, some := v.(*base.Some); base.Ext && (base.Unknown(v) || some) { // текст неизвестен
					extProps = e.extItemProp(extProps, xmlOf(), name, "p:"+p, v)
				}
			case "текущаястраница":
				if x, ok := v.(*base.Item); ok {
					if pg, ok := e.Form.Items.Get(x.Key); ok {
						part("page").Set(name, pg.Name)
					}
				} else if base.Ext && base.Unknown(v) {
					extProps = e.extItemProp(extProps, xmlOf(), name, "p:"+p, v) // страница по неизвестной ветке
				}
			case "отображениестраниц":
				if x, ok := v.(*base.SysVal); ok {
					part("switch").Set(name, x.Name == "нет" || x.Name == "none")
				}
			case "свернута":
				if b, ok := v.(bool); ok {
					part("collapsed").Set(name, b)
				} else if base.Ext && base.Unknown(v) {
					extProps = e.extItemProp(extProps, xmlOf(), name, "p:"+p, v)
				}
			case "p:отображениесостояния":
				if c, ok := v.(*base.Coll); ok {
					shown, text := base.Prop(c, "видимость", base.U, st), base.Prop(c, "текст", base.U, st)
					if s, ok := text.(string); shown == true && ok && s != "" {
						part("status").Set(name, s)
					}
				}
			default:
				if base.Ext {
					extProps = e.extItemProp(extProps, xmlOf(), name, p, v)
				}
			}
		}
	}
	if base.Ext {
		extProps = e.extListProps(extProps, st) // (base.Ext) отбор и параметры динамических списков
	}
	if extProps != nil {
		out.Set(ExtPropsPart, extProps)
	}
	for _, r := range add {
		d := r.(*Dict)
		t, had := d.Get("cmd_title")
		d.Delete("cmd_title")
		if had && truthy(t) {
			n, _ := d.Get("name")
			part("title").SetDefault(canon.PyStr(n), t) // кнопка без своего заголовка – заголовок её команды
		}
	}
	ro, _ := st.Mod.Get("толькопросмотр")
	notes := journalStrs(e.Notes)
	if e.Truncated != "" {
		notes = append(notes, "код формы исполнен не полностью: "+e.Truncated)
	}
	skipped := e.journalSkipped()
	if e.Calls.Len() > 0 || len(skipped) > 0 || e.Cut.Len() > 0 {
		mods, sum := map[string]bool{}, 0
		for n, c := range e.Calls.All() {
			if i := strings.LastIndex(n, "."); i >= 0 {
				n = n[:i]
			}
			mods[n] = true
			sum += c
		}
		s := "другие модули: исполнено вызовов " + strconv.Itoa(sum) + " в " + strconv.Itoa(len(mods)) + " модулях"
		if len(skipped) > 0 {
			s += "; не уложились в бюджет, не учтены (" + strconv.Itoa(len(skipped)) + "): " +
				strings.Join(skipped[:min(12, len(skipped))], ", ")
		}
		if e.Cut.Len() > 0 {
			cut := slices.Clone(e.Cut.Items())
			slices.Sort(cut)
			s += "; не исполнены после исчерпания бюджета (" + strconv.Itoa(len(cut)) + "): " +
				strings.Join(cut[:min(12, len(cut))], ", ")
		}
		notes = append(notes, s)
	}
	caReport := e.Appearance(st, out, &unknown)
	title, _ := st.Mod.Get("заголовок")
	auto, _ := st.Mod.Get("автозаголовок")
	var report any
	if e.Schema != nil && e.Form.Report {
		// заголовок формы отчёта код ставит из данных базы (название варианта) – не вычислен: представление
		// варианта из схемы (в базе название варианта может быть другим)
		ts, isStr := title.(string)
		fromSchema := truthy(e.Variant) && !(isStr && ts != e.Form.Title)
		if fromSchema {
			title, _ = e.Variant.Get("title")
		}
		var variant any
		if truthy(e.Variant) {
			variant, _ = e.Variant.Get("name")
		}
		variants := []any{}
		for _, v := range e.Schema.Variants {
			variants = append(variants, NewDict("name", v.Name, "title", v.Title))
		}
		var panel any
		if truthy(e.Panel) {
			pd := NewDict()
			for _, k := range []string{"how", "made", "skipped", "partial", "unknown"} {
				pd.Set(k, dictGet(e.Panel, k))
			}
			panel = pd
		}
		report = NewDict("variant", variant, "variants", variants, "title_from_schema", fromSchema,
			"settings", slices.Clone(anyList(dictGet(e.Panel, "settings"))), "panel", panel)
	}
	res := NewDict()
	for k, v := range out.All() {
		res.Set(k, v)
	}
	if truthy(dictGet(e.Sample, "default")) || truthy(dictGet(e.Sample, "item")) {
		var closed any
		if e.Closed != nil {
			closed = *e.Closed
		}
		res.Set("closed", closed)
	}
	if truthy(dictGet(e.Sample, "editor")) {
		res.Set("editor", journalOrNil(e.EditorOut))
	}
	if truthy(dictGet(e.Sample, "item")) {
		res.Set("item_view", journalOrNil(e.startItemOut))
	}
	if truthy(dictGet(e.Sample, "item")) || truthy(dictGet(e.Sample, "default")) {
		// пример мастера: записи во временное хранилище сеанса – форме, которая открыла эту (порядок множества –
		// PYBUGS.md)
		tmp := NewDict()
		for _, a := range e.TmpPut.Items() {
			tmp.Set(a, base.PlainOut(e.TempStorage("get", []base.Value{a}, st), st))
		}
		res.Set("temp_out", tmp)
	}
	un := slices.Clone(unknown)
	slices.Sort(un)
	res.Set("unknown", journalStrs(slices.Compact(un)))
	if _, ok := ro.(bool); ok {
		res.Set("form_readonly", ro)
	} else {
		res.Set("form_readonly", nil)
	}
	res.Set("notes", notes)
	res.Set("unused_data", journalStrs(e.Unused))
	if len(e.extUnfill) > 0 {
		res.Set("ext_unfilled", journalStrs(e.extUnfill)) // (base.Ext) ext_unfilled.go
	}
	res.Set("existing", e.Existing)
	res.Set("ca_report", journalStrs(caReport))
	if s, ok := title.(string); ok && s != e.Form.Title {
		res.Set("form_title", s)
	} else {
		res.Set("form_title", nil)
	}
	if _, ok := auto.(bool); ok {
		res.Set("form_autotitle", auto)
	} else {
		res.Set("form_autotitle", nil)
	}
	res.Set("tree", tree)
	res.Set("report", report)
	res.Set("shown", e.FinalShown(st))
	res.Set("inputs", e.Inputs())
	if e.Movements {
		var mo any
		if e.MovOut != nil {
			l := make([]any, len(e.MovOut))
			for i, x := range e.MovOut {
				l[i] = x
			}
			mo = l
		}
		res.Set("movements", mo)
		res.Set("movements_learn", e.MovLearn())
	}
	if e.Assume {
		l := []any{}
		for _, x := range e.Assumed.Values() {
			l = append(l, x)
		}
		res.Set("assumptions", l)
	}
	if e.extRows != nil {
		res.Set("base_asked", e.extRows.Asked()) // (base.Ext) чего нет в данных базы: ext_base_rows.go
	}
	if e.MovInput != "" {
		l := make([]any, len(e.Entered))
		for i, x := range e.Entered {
			l[i] = x
		}
		res.Set("entered", l)
		res.Set("list_choices", e.ListChoices(st))
	}
	if e.MadeOut != nil && e.MadeOut.Len() > 0 {
		res.Set("made", e.MadeOut)
	}
	if len(e.Created) > 0 {
		l := make([]any, len(e.Created))
		for i, x := range e.Created {
			l[i] = x
		}
		res.Set("created", l)
	}
	if len(e.Pressed) > 0 {
		l := make([]any, len(e.Pressed))
		for i, x := range e.Pressed {
			l[i] = x
		}
		res.Set("pressed", l)
	}
	if truthy(e.Sample) {
		res.Set("sheets", e.MxlSheets(st))
		res.Set("sample_notes", journalStrs(e.SampleNotes))
		dc := []any{}
		for _, x := range e.DcUnknown {
			dc = append(dc, NewDict("schema", x[0], "why", x[1]))
		}
		res.Set("dc_unknown", dc)
		res.Set("q_unknown", journalStrs(e.QUnknown))
		res.Set("gaps", e.GapsReport())
	}
	if e.Track {
		src, dec, sdec, ddec := e.SrcReport()
		res.Set("sources", src)
		res.Set("src_decided", dec)
		res.Set("set_decided", sdec)
		res.Set("der_decided", ddec)
		res.Set("der_reads", e.DerReport())
		l := []any{}
		for _, x := range e.Settings.Values() {
			l = append(l, x)
		}
		res.Set("settings", l)
		whole, stale := e.WholeReport()
		res.Set("whole", whole)
		res.Set("whole_stale", int64(stale))
		res.Set("sample_refs", e.RefsReport())
		res.Set("sample_sets", e.SetsReport())
		res.Set("sample_values", e.ValuesReport())
		res.Set("demand", e.DemandReport())
		res.Set("demand_new", int64(e.DemandNew))
		res.Set("demand_stale", int64(e.DemandStale))
		res.Set("derived", e.DerivedReport())
		res.Set("written", journalSorted(e.RegRows.Keys()))
		var first []string
		for _, k := range e.RegFirst.Items() {
			if e.RegRows.Has(k) {
				first = append(first, k)
			}
		}
		res.Set("read_first", journalSorted(first))
	}
	if truthy(dictGet(e.Sample, "capture")) {
		res.Set("record_form", e.RecordCapture(st))
	}
	if e.composeOut != nil {
		res.Set("compose", e.composeOut)
	}
	if e.Trace != nil {
		res.Set("trace", e.Trace.Export())
	}
	return res
}

// journalAtom – atom record_capture и pick_choices: None, bool, int, float, str, Ref, SysVal, Date.
func journalAtom(v base.Value) bool {
	switch v.(type) {
	case nil, bool, int64, float64, string, *base.Ref, *base.SysVal, *base.Date:
		return true
	}
	return base.Num(v)
}

// RecordCapture – record_capture: Запись, созданная в своей форме (rec_form): значения реквизитов объекта после
// открытия и записи формы (write_record) и списки выбора полей объекта (наполненные кодом или из Form.xml) –
// {"values": {реквизит: значение}, "choices": {реквизит: [значения]}, "written": записана ли, "fail": почему нет};
// хранилище значения – копией (тела видит любой путь другого прогона); неизвестное – не в снимке.
func (e *Engine) RecordCapture(st *base.State) *Dict {
	values := NewDict()
	for k, v := range st.Obj.All() {
		if !strings.HasPrefix(k, "\x00") && journalAtom(v) {
			values.Set(k, v)
		}
	}
	rt := e.Rt()
	saved := rt.Tok
	func() {
		defer func() { rt.Tok = saved }()
		rt.Tok = rt.NextTok()
		for k, v := range st.Obj.All() {
			c, ok := v.(*base.Coll)
			if strings.HasPrefix(k, "\x00") || !ok || c.Kind != "p:vstore" {
				continue
			}
			vs := rt.Empty("p:vstore")
			if p := st.R(c).P(); p != nil {
				if x, ok := p.Get1("\x00value"); ok {
					vs.B.P().Set("\x00value", base.H(e.Deep(x, st, nil)))
				}
			}
			values.Set(k, vs)
		}
	}()
	choices := NewDict()
	for key, it := range e.Form.Items.All() {
		path := py.Lower(base.Get(it.XML, "DataPath", ""))
		head, attr, _ := strings.Cut(path, ".")
		if head != "объект" && head != "object" || attr == "" || strings.Contains(attr, ".") {
			continue
		}
		if lst, ok := dictGet(startProps(st, key), "p:списоквыбора").(*base.Coll); ok && lst.Kind == "p:list:vl" {
			b := st.R(lst)
			vals := []any{}
			all := true
			for _, x := range startListItems(b) {
				v := base.Prop(x, "значение", base.U, st)
				vals = append(vals, v)
				all = all && journalAtom(v)
			}
			if b.Partial == 0 && all {
				choices.Set(attr, vals)
			}
		} else if len(it.Choices) > 0 {
			vals := []any{}
			for _, c := range it.Choices {
				if journalAtom(c.V) {
					vals = append(vals, c.V)
				}
			}
			choices.Set(attr, vals)
		}
	}
	ws := e.WriteState
	return NewDict("values", values, "choices", choices, "written", truthy(dictGet(ws, "written")),
		"fail", startOr(dictGet(ws, "fail"), ""))
}

// FinalShown – final_shown: Что поле показывает после открытия: значение реквизита из данных сценария, а присвоенное
// кодом – своё значение после открытия, если оно известно; неизвестное ничего не решает – остаются данные сценария (у
// сверки с эталоном это и есть показанное 1С значение).
func (e *Engine) FinalShown(st *base.State) *Dict {
	shown := NewDict()
	for k, v := range e.Shown.All() {
		if v != nil {
			shown.Set(k, v)
		}
	}
	// поставлено заполнением нового объекта (FillNew) и не задано данными сценария – значение после открытия; порядок
	// обхода filled_keys у Python – порядок множества (PYBUGS.md): Go – по возрастанию
	var filled []string
	if e.FilledKeys != nil {
		for _, k := range e.FilledKeys.Items() {
			if !shown.Has(k) {
				filled = append(filled, k)
			}
		}
	}
	slices.Sort(filled)
	for _, k := range filled {
		v, ok := st.Obj.Get(k)
		if !ok || v == base.U {
			continue
		}
		switch v.(type) {
		case *base.Sp, *base.Coll:
			continue
		}
		attr := e.journalMetaAttr(k)
		if attr == nil && k == "дата" {
			attr = journalDateTime
		}
		var text base.Value
		if s := e.ChoicePres(k, v, "obj", st); s != "" {
			text = s
		} else {
			text = e.Display(v, attr)
		}
		switch text.(type) {
		case string, bool:
			shown.Set(k, text)
		}
	}
	// порядок обхода assigned у Python – порядок множества (PYBUGS.md); от него зависит и значение реквизита,
	// присвоенного и в форме, и в объекте: Go обходит по возрастанию (где, реквизит) – последним obj, стенд у Python так же
	assigned := slices.Clone(e.Assigned.Items())
	slices.SortFunc(assigned, func(a, b Key2) int {
		if c := strings.Compare(a[0], b[0]); c != 0 {
			return c
		}
		return strings.Compare(a[1], b[1])
	})
	for _, wk := range assigned {
		where, k := wk[0], wk[1]
		var src *base.Vars
		switch where {
		case "mod":
			src = st.Mod
		case "obj":
			src = st.Obj
		default:
			continue
		}
		v, ok := src.Get(k)
		if _, sp := v.(*base.Sp); !ok || sp {
			continue
		}
		var attr *meta.Attr
		if where == "mod" {
			if a, ok := e.Form.Attrs.Get(k); ok {
				attr = journalFormAttr(a)
			} else if e.AddedAttrs.Has(k) {
				attr = &meta.Attr{} // реквизит, добавленный кодом: без квалификаторов
			}
		} else {
			attr = e.journalMetaAttr(k)
			if attr == nil && k == "дата" {
				attr = journalDateTime
			}
		}
		var text base.Value
		if s := e.ChoicePres(k, v, where, st); s != "" {
			text = s
		} else {
			text = e.Display(v, attr)
		}
		switch text.(type) {
		case string, bool:
			shown.Set(k, text)
		}
	}
	// стандартный период в реквизите формы: его даты показывают поля «Реквизит.ДатаНачала/ДатаОкончания»
	for k, v := range st.Mod.All() {
		if c, ok := v.(*base.Coll); ok && c.Kind == "p:period" {
			for _, prop := range []string{"датаначала", "датаокончания"} {
				if x, ok := e.PeriodDate(c, prop, st).(*base.Date); ok {
					shown.Set(k+"."+prop, e.Display(x, nil))
				}
			}
		}
	}
	return shown
}

// PeriodDate – period_date: ДатаНачала / ДатаОкончания стандартного периода: у произвольного – свои, у остальных
// вариантов платформа считает их от даты сеанса (неизвестна – неизвестны).
func (e *Engine) PeriodDate(v base.Value, key string, st *base.State) base.Value {
	if x := base.Prop(v, key, base.U, st); x != base.U {
		return x
	}
	sv, ok := base.Prop(v, "вариант", base.U, st).(*base.SysVal)
	if !ok {
		return base.U
	}
	var d base.Value
	if e.SessionDate != nil {
		d = e.SessionDate
	}
	a, b, ok := base.PeriodDates(sv.Name, d)
	if !ok {
		return base.U
	}
	x := a
	if key != "датаначала" {
		x = b
	}
	if x == nil {
		return nil
	}
	return x
}

// ChoicePres – choice_pres: Поле со списком выбора показывает представление значения из списка (кадры: «В любой
// форме» у значения «Любая»): список – из Form.xml или наполненный кодом; "" – списка нет, значения в нём нет или
// список неизвестен (None).
func (e *Engine) ChoicePres(k string, v base.Value, where string, st *base.State) string {
	paths := []string{k}
	if where != "mod" {
		paths = []string{"объект." + k, "object." + k}
	}
	rt := e.Rt()
	for key, it := range e.Form.Items.All() {
		if !slices.Contains(paths, py.Lower(base.Get(it.XML, "DataPath", ""))) {
			continue
		}
		var hit base.Value
		if lst, ok := dictGet(startProps(st, key), "p:списоквыбора").(*base.Coll); ok && lst.Kind == "p:list:vl" {
			for _, x := range startListItems(st.R(lst)) {
				val, pres := base.Prop(x, "значение", base.U, st), base.Prop(x, "представление", base.U, st)
				if rt.Eq1C(val, v) == true {
					hit = pres
					break
				}
			}
		} else {
			for _, c := range it.Choices {
				if rt.Eq1C(c.V, v) == true {
					hit = c.Pres
					break
				}
			}
		}
		if s, ok := hit.(string); ok && s != "" {
			return s
		}
	}
	return ""
}

// ---------- входы формы ----------

// Inputs – inputs: Журнал входов для панели лаборатории: что код прочитал после данных сценария (реквизиты – пока сам
// их не присвоил), со значением на входе в обработчики и элементами, которые получили свойство под условием с этим
// входом или из выражения с ним (прямо, не через переменные). Типы перечислений – именем (значения добавляет сборка).
func (e *Engine) Inputs() *Dict {
	aff := map[Tok]*Set[string]{}
	for _, a := range e.AffLog {
		if it, ok := e.Form.Items.Get(a.Key); ok {
			if aff[a.T] == nil {
				aff[a.T] = NewSet[string]()
			}
			aff[a.T].Add(it.Name)
		}
	}
	st0 := e.journalStart
	if st0 == nil {
		st0 = &journalStart0{}
	}
	main := "Объект"
	if a, ok := e.Form.Attrs.Get(e.Form.Main); ok {
		main = a.Name
	}
	kinds := []string{"mode", "attrs", "params", "fo", "rights", "consts", "session", "stores", "queries"}
	out := map[string][]any{}
	for kk, ent := range e.Jr.All() {
		kind, key := kk[0], kk[1]
		name, _ := ent.Get("name")
		affects := []any{}
		if s := aff[Tok{Kind: kind, Key: key}]; s != nil {
			affects = journalSorted(s.Items())
		}
		rec := NewDict("key", key, "name", name, "reads", dictGet(ent, "reads"), "cond", dictGet(ent, "cond"),
			"forked", dictGet(ent, "forked"), "places", dictGet(ent, "places"), "affects", affects)
		if truthy(dictGet(ent, "set_by_code")) {
			rec.Set("set_by_code", true)
		}
		get := func(d *py.Dict[string, base.Value], k string) base.Value {
			if v, ok := d.Get(k); ok {
				return v
			}
			return base.U
		}
		switch kind {
		case "attr":
			ns, _ := name.(string)
			a, _ := e.Meta.Attrs.Get(ns)
			types := base.Get(base.StdTypes, key, []string{})
			if a != nil {
				types = a.Types
			}
			rec.Set("path", main+"."+ns)
			rec.Set("value", e.InputValue(get(st0.Obj, key)))
			rec.Set("type", InputType(types))
			out["attrs"] = append(out["attrs"], rec)
		case "fattr":
			a, ok := e.Form.Attrs.Get(key)
			if !ok {
				py.Throw("KeyError", py.ReprStr(key))
			}
			rec.Set("path", name)
			rec.Set("value", e.InputValue(get(st0.Mod, key)))
			rec.Set("type", InputType(a.Types))
			rec.Set("form_attr", true)
			out["attrs"] = append(out["attrs"], rec)
		case "param":
			types, declared := e.Form.Params.Get(key)
			if st0.Params.Has(key) {
				rec.Set("value", e.InputValue(get(st0.Params, key)))
			} else {
				rec.Set("value", NewDict("text", "не передан"))
			}
			rec.Set("declared", declared)
			switch {
			case len(types) > 0:
				rec.Set("type", InputType(types))
			case base.BoolParams[key]:
				rec.Set("type", NewDict("kind", "bool"))
			case base.RefParams[key]:
				rec.Set("type", NewDict("kind", "filled"))
			default:
				rec.Set("type", NewDict("kind", "any"))
			}
			out["params"] = append(out["params"], rec)
		case "fo":
			out["fo"] = append(out["fo"], rec)
		case "right":
			rec.Set("value", dictGet(ent, "value"))
			out["rights"] = append(out["rights"], rec)
		case "const":
			rec.Set("value", dictGet(ent, "value"))
			out["consts"] = append(out["consts"], rec)
		default:
			to, ok := map[string]string{"mode": "mode", "session": "session", "store": "stores", "query": "queries"}[kind]
			if !ok {
				py.Throw("KeyError", py.ReprStr(kind))
			}
			out[to] = append(out[to], rec)
		}
	}
	res := NewDict()
	for _, k := range kinds {
		l := out[k]
		if l == nil {
			l = []any{}
		}
		res.Set(k, l)
	}
	_, ref := base.KindRef.Get(e.Meta.Kind)
	res.Set("object_form", e.Form.MainKind == "object" && ref)
	res.Set("existing", e.Existing)
	preset := e.Rights["*"]
	if !truthy(preset) {
		preset = ""
	}
	res.Set("rights_preset", preset)
	res.Set("calls_skipped", journalStrs(e.journalSkipped()))
	cut := slices.Clone(e.Cut.Items())
	slices.Sort(cut)
	res.Set("calls_cut", journalStrs(cut))
	if Links.Load() {
		e.linksInputs(res)
	}
	return res
}

// InputType – input_type: Тип входа для поля панели: bool, num, str, date, enum (имя перечисления), ref (вид.имя),
// collection (коллекция или документ: таблица, дерево, список значений, табличный документ – значением не задаётся,
// строки кладёт код), any.
func (e *Engine) InputType(types []string) *Dict {
	// Без экземпляра – функция InputType (её зовёт и мастер).
	return InputType(types)
}

// InputValue – input_value: Значение входа для панели: text – как показать, v – для поля ввода (enum – имя значения в
// нижнем регистре; пустая ссылка и пустая дата – "").
func (e *Engine) InputValue(v base.Value) *Dict {
	if v == base.U {
		return NewDict("text", "неизвестно")
	}
	switch x := v.(type) {
	case *base.Coll, *base.Sp:
		return NewDict("text", "неизвестно")
	case *base.Some:
		return NewDict("text", "заполнено", "v", "заполнено")
	case nil:
		return NewDict("text", "Неопределено", "v", nil)
	case bool:
		t := "Ложь"
		if x {
			t = "Истина"
		}
		return NewDict("text", t, "v", x)
	case string:
		t := "пустая строка"
		if x != "" {
			t = "«" + x + "»"
		}
		return NewDict("text", t, "v", x)
	case *base.Date:
		t := e.ValueText(x, nil)
		var w any = t
		if x.S == base.EmptyDate.S {
			w = ""
		}
		return NewDict("text", t, "v", w)
	case *base.Ref:
		switch x.Kind {
		case "empty":
			return NewDict("text", "пустая ссылка", "v", "")
		case "enum", "predef":
			t, ok := e.Pretty[Key2{x.Type, x.Name}]
			if !ok {
				t = x.Name
			}
			var w any = x.Name
			if x.Kind == "predef" {
				w = "заполнено"
			}
			return NewDict("text", t, "v", w)
		}
		var p any = "заполнено"
		if truthy(x.Pres) {
			p = x.Pres
		}
		return NewDict("text", p, "v", p)
	}
	if base.Num(v) {
		return NewDict("text", py.Str(base.Plain(v)), "v", base.Plain(v))
	}
	if u, ok := v.(*base.Uid); ok {
		// УникальныйИдентификатор: пустой (нулевой) – словом, как пустая дата; известный – строкой; новый – заполнен
		if u.V == base.ZeroUid.V {
			return NewDict("text", "пустой идентификатор", "v", "")
		}
		if py.Len(u.V) == 36 {
			return NewDict("text", u.V, "v", u.V)
		}
		return NewDict("text", "заполнено", "v", "заполнено")
	}
	return NewDict("text", "?")
}

// journalSimple – простые типы панели (input_type).
var journalSimple = map[string]string{"xs:boolean": "bool", "xs:decimal": "num", "xs:string": "str",
	"xs:dateTime": "date"}

// InputType – Engine.input_type без экземпляра: тип ввода поля по типам реквизита ({"kind": ...}).
func InputType(types []string) *Dict {
	var ts []string
	for _, t := range types {
		if t != "" {
			ts = append(ts, t)
		}
	}
	if len(ts) != 1 {
		return NewDict("kind", "any")
	}
	if k, ok := journalSimple[ts[0]]; ok {
		return NewDict("kind", k)
	}
	if of, ok := base.CollectionTypes.Get(ts[0]); ok {
		return NewDict("kind", "collection", "of", of)
	}
	if m := journalTypeRe.Match(ts[0]); m != nil {
		if m.Group(1) == "Enum" {
			return NewDict("kind", "enum", "enum", m.Group(2))
		}
		if base.XmlRef.Has(m.Group(1) + "Ref") {
			return NewDict("kind", "ref", "ref", base.Get(base.RuKinds, m.Group(1), m.Group(1))+"."+m.Group(2))
		}
	}
	return NewDict("kind", "any")
}
