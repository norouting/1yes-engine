// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/rt/calls.py
package rt

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"math"
	"math/big"
	"sort"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// callsState – поля раздела calls, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type callsState struct {
	// bgNow – bg_now: фоновое задание примера, которое исполняется сейчас (bgRun) | nil
	bgNow base.Value
	// raisedAt – raised_at: глубина вызывающего, у которого все пути вызова оборвались исключением (bgRun)
	raisedAt OptInt
}

// callsMgrMethods – _MGR_METHODS: методы менеджера объекта (синтакс-помощник), которые в его модуле зовут без
// «Документы.Имя.»: в примере мастера – и без механизма platform (функция платформы, которой исполнитель не знает, –
// по-прежнему пробел).
var callsMgrMethods = callsSet(`пустаяссылка emptyref получитьссылку getref создатьэлемент createitem создатьгруппу
    creategroup createfolder создатьдокумент createdocument создатьузел createnode этотузел thisnode создатьсчет
    createaccount создатьвидрасчета createcalculationtype создатьнаборзаписей createrecordset создатьменеджерзаписи
    createrecordmanager выбрать select выбратьиерархически selecthierarchically найтипокоду findbycode
    найтипонаименованию findbydescription найтипореквизиту findbyattribute найтипономеру findbynumber получитьформу
    getform получитьмакет gettemplate`)

// callsStoreMethods – _STORE_METHODS: методы коллекций, которые переданные значения только кладут к себе и не меняют
// (у неизвестного объекта – тоже).
var callsStoreMethods = callsSet("вставить insert добавить add")

// callsSet – frozenset(text.split()).
func callsSet(text string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(text) {
		out[w] = true
	}
	return out
}

// callsThis – ("n", "этотобъект"): ЭтотОбъект в модуле объекта.
func callsThis() bsl.Expr { return &bsl.N{Key: "этотобъект"} }

// callsInt – isinstance(v, int) (и bool) → значение; big.Int вне int – за пределами любого списка.
func callsInt(v base.Value) (int, bool) {
	switch x := v.(type) {
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case int64:
		if x > math.MaxInt32 {
			return math.MaxInt32, true
		}
		if x < math.MinInt32 {
			return math.MinInt32, true
		}
		return int(x), true
	case *big.Int:
		if x.Sign() < 0 {
			return math.MinInt32, true
		}
		return math.MaxInt32, true
	case base.TInt:
		return callsInt(x.V)
	}
	return 0, false
}

// callsIntNB – isinstance(v, int) and not isinstance(v, bool).
func callsIntNB(v base.Value) (int, bool) {
	if _, ok := v.(bool); ok {
		return 0, false
	}
	return callsInt(v)
}

// callsIndexIs – next((i for i, e in enumerate(xs) if e is x), None): -1 – нет.
func callsIndexIs(xs []base.Value, x base.Value) int {
	for i, e := range xs {
		if base.Is(e, x) {
			return i
		}
	}
	return -1
}

// callsArg – v[i] if len(v) > i else def.
func callsArg(v []base.Value, i int, def base.Value) base.Value {
	if len(v) > i {
		return v[i]
	}
	return def
}

// callsEntry – (b.d.get(key) or ("", def))[1] тела по ключам.
func callsEntry(b *base.Body, key string, def base.Value) base.Value {
	if p := b.P(); p != nil {
		if en, ok := p.Get(key); ok {
			return en.V
		}
	}
	return def
}

// callsHas – key in b.d у тела по ключам.
func callsHas(b *base.Body, key string) bool {
	p := b.P()
	return p != nil && p.Has(key)
}

// callsList – элементы тела-списка (не список – пусто).
func callsList(b *base.Body) []base.Value {
	if l := b.L(); l != nil {
		return l.V
	}
	return nil
}

// refUUID – ref_uuid: идентификатор ссылки примера (пустой, предопределённой, записи примера) – постоянный: из типа
// и номера (одна запись – одно значение); УникальныйИдентификатор() ссылки и УНИКАЛЬНЫЙИДЕНТИФИКАТОР в запросе.
// Другая – U.
func refUUID(v base.Value) base.Value {
	r, ok := v.(*base.Ref)
	if !ok || r.Kind != "sample" && r.Kind != "predef" && r.Kind != "empty" {
		return base.U
	}
	if r.Kind == "empty" {
		return &base.Uid{V: "00000000-0000-0000-0000-000000000000"}
	}
	return &base.Uid{V: callsUUID5(r.Type + "/" + r.Kind + "/" + r.Name)}
}

// callsUUID5 – str(uuid.uuid5(uuid.NAMESPACE_URL, name)).
func callsUUID5(name string) string {
	ns, _ := hex.DecodeString("6ba7b8119dad11d180b400c04fd430c8")
	h := sha1.Sum(append(ns, []byte(name)...))
	u := h[:16]
	u[6] = u[6]&0x0f | 0x50
	u[8] = u[8]&0x3f | 0x80
	s := hex.EncodeToString(u)
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:]
}

// Call – call.
// Крючок потока данных (flow.HOOKS): с потоком данных – обёртка Flow, иначе тело раздела.
func (e *Engine) Call(callee bsl.Expr, a []bsl.Expr, st *base.State) base.Value {
	if e.Trace != nil && e.Trace.Flow != nil {
		return e.Trace.Flow.Call(callee, a, st)
	}
	return e.call0(callee, a, st)
}

// call0 – call без потока данных (тело метода Python).
func (e *Engine) call0(callee bsl.Expr, a []bsl.Expr, st *base.State) base.Value {
	switch x := callee.(type) {
	case *bsl.N:
		return e.callName(x, callee, a, st)
	case *bsl.M:
		if base.Ext && e.extSetFilter(x, a, st) { // (base.Ext) Набор.Отбор.Поле.Установить() – ext_set_filter.go
			return nil
		}
		obj := e.Eval(x.X, st)
		if base.Ext {
			if obj == nil {
				e.extNotObject(x.X, x.Name, st) // (base.Ext) метод Неопределено: ext_arith_undef.go
			}
			// (base.Ext) метод реквизита простого типа, метод коллекции у ссылочного: ext_prim_member.go
			e.extPrimMember(x.X, obj, x.Name, true, st)
			e.extOtherRefresh(x, obj) // (base.Ext) Форма.Элементы.Список.Обновить() – ext_actions.go
			if sp, ok := obj.(*base.Sp); ok && sp.Kind == "mgr" {
				e.extNoMgrMethod(sp, x, a, st) // (base.Ext) Справочники.Имя.НетМетода() – ext_mgr_method.go
			}
		}
		return e.Method(obj, x.Key, a, st)
	}
	e.Eval(callee, st)
	return e.UnknownCall(a, st, nil, nil)
}

// callName – вызов по имени: процедура модуля, метод формы и объекта без «ЭтаФорма.» / «ЭтотОбъект.», функция
// платформы, экспортная процедура глобального общего модуля.
func (e *Engine) callName(n *bsl.N, callee bsl.Expr, a []bsl.Expr, st *base.State) base.Value {
	key := n.Key
	ctx := e.Ctx()
	if ctx.Has(key, false) {
		return e.Invoke(ctx, key, a, st)
	}
	if ctx.Kind == "object" && base.NewNumber[key] { // УстановитьНовыйНомер() в модуле объекта
		e.Args(a, st)
		return e.NewNumber(key, st)
	}
	if ctx.Kind == "recordset" && callsSetMethods[key] {
		if rs, ok := st.Obj.Get("\x00set"); ok {
			// метод набора без «ЭтотОбъект.» в модуле набора записей (Выгрузить(), Количество())
			return e.Method(rs, key, a, st)
		}
	}
	if e.Exact && ctx.Kind == "manager" && callsMgrOwn[key] && ctx.Obj != "" {
		if pref := callsKindPref(ctx.Type); pref != "" {
			// метод менеджера в его модуле без «РегистрыСведений.Имя.» (СоздатьНаборЗаписей(), СоздатьДокумент())
			return e.Method(&base.Sp{Kind: "mgr", Name: pref + "." + py.Lower(ctx.Obj)}, key, a, st)
		}
	}
	if e.Exact && ctx.Kind == "object" && base.OwnMethods[key] {
		// ЭтоНовый() в модуле объекта – метод самого объекта (под exact: эталоны форм не меняются)
		return e.Method(&base.Sp{Kind: "obj"}, key, a, st)
	}
	if key == "продолжитьвызов" || key == "proceedwithcall" {
		return e.Proceed(a, st)
	}
	if truthy(e.Sample) {
		if got := e.SampleCall(ctx, key, a, st); got != base.Missing {
			return got
		}
	}
	if ctx.Kind == "form" && base.FormMethods[key] { // метод формы без «ЭтаФорма.»
		return e.FormMethod(key, e.Args(a, st), st)
	}
	if ctx.Kind == "form" && (key == "записать" || key == "write") && e.Writing != "" {
		// Записать() формы без «ЭтаФорма.» в записи сценария, которую код отложил (ответ на вопрос)
		return e.FormMethod(key, e.Args(a, st), st)
	}
	if base.Ext && ctx.Kind == "form" && (key == "записать" || key == "write") && !e.Track && e.Form != nil &&
		e.Form.MainKind == "object" {
		return e.FormMethod(key, e.Args(a, st), st) // (base.Ext) из команды или события – запись, ext_form_write.go
	}
	if key == "выполнитьобработкуоповещения" || key == "executenotifyprocessing" {
		return e.NotifyRun(a, st)
	}
	if key == "выполнить" || key == "execute" {
		return e.ExecuteCode(a, st)
	}
	if ctx.Kind == "form" && base.Idle[key] && e.Writing != "" {
		e.IdleAttach(key, e.Args(a, st)) // обработчик ожидания формы при записи сценария
		return nil
	}
	if fn, ok := base.Builtins[key]; ok && fn != nil {
		vals := e.Args(a, st)
		if base.Ext && (key == "заполнитьзначениясвойств" || key == "fillpropertyvalues") {
			e.extFillRow(a, vals, st) // (base.Ext) в строку табличной части с неизвестными строками: ext_fill_row.go
		}
		return fn(e.Base(), vals, a, st)
	}
	if base.Pure[key] || base.Noop[key] {
		if key == "сообщить" || key == "message" {
			e.Messages++
		}
		vals := e.Args(a, st)
		if (key == "показатьвопрос" || key == "showquerybox") && e.Writing != "" {
			e.questionAsk(vals, st) // запись сценария: пользователь ответит (WriteObject)
		}
		if e.Trace != nil {
			n := len(e.Trace.Events)
			e.TracePlatform(key, vals)
			if base.Ext && (key == "открытьформу" || key == "openform") && len(vals) > 1 {
				e.extOpenParams(vals[1], st) // (base.Ext) параметры открытия – ext_actions.go
			}
			if base.Ext {
				e.extDialog(n, key, a, vals, st) // (base.Ext) кнопки, таймаут, заголовок диалога – ext_actions.go
			}
		}
		e.extNotifyAfter(vals, st) // (base.Ext) продолжение диалога: ext_notify.go
		// как у платформы: путь к строке табличной части в поле сообщения; (base.Ext) и вне режима движений –
		// ext_format.go
		if (key == "формат" || key == "format") && (e.Rt().Mech.Platform || base.Ext) {
			return base.Format(vals)
		}
		if base.Pure[key] {
			return base.U
		}
		return nil
	}
	if g, _ := e.Catalog.Global.Get(key); g != "" { // экспортная процедура глобального общего модуля
		if m := e.Module("common", "", g); m != nil && m.Has(key, true) {
			return e.Invoke(m, key, a, st)
		}
	}
	mech := e.Rt().Mech
	if ctx.Kind == "object" && mech.Platform || ctx.Kind == "recordset" && !st.Obj.Has("\x00set") {
		// в модуле объекта метод самого объекта зовут без «ЭтотОбъект.» (ЭтоНовый(), ПолучитьСсылкуНового()), в модуле
		// набора записей примера – метод набора (Выгрузить(), Количество()); набора движений под exact – только методы
		// набора (callsSetMethods выше), иначе – неизвестная функция
		return e.Method(e.Eval(callsThis(), st), key, a, st)
	}
	pref := ""
	if ctx.Kind == "manager" && ctx.Obj != "" && (mech.Platform || e.Track && callsMgrMethods[key]) {
		for p, k := range base.RefKind.All() {
			if k == ctx.Type {
				pref = p
				break
			}
		}
	}
	if pref != "" {
		// в модуле менеджера его метод зовут без «Документы.Имя.» (ПустаяСсылка(), СоздатьНаборЗаписей())
		return e.Method(&base.Sp{Kind: "mgr", Name: pref + "." + py.Lower(ctx.Obj)}, key, a, st)
	}
	if base.Ext && e.Trace != nil && (key == "обновитьповторноиспользуемыезначения" || key == "refreshreusablevalues") {
		e.extAction(key, nil) // (base.Ext) сброс кеша повторно используемых значений – ext_actions.go
	}
	if callee != e.StmtCallee {
		// значение функции, которой нет ни в модулях, ни среди функций платформы, которые знает исполнитель, – пробел
		// платформы (процедура оператором значения не даёт)
		what := n.Name
		if what == "" {
			what = key
		}
		e.Gap("неизвестная функция", what)
	}
	if base.Ext && (key == "получитьформу" || key == "getform") && e.Trace != nil {
		vals := e.Args(a, st)
		e.extGetForm(vals, st) // (base.Ext) форма с параметрами – ext_actions.go
		return e.UnknownCall(a, st, vals, nil)
	}
	if base.Ext && ctx.Kind == "form" && (key == "закрыть" || key == "close") && e.Trace != nil {
		vals := e.Args(a, st)
		e.extAction(key, vals) // (base.Ext) форма закрывается кодом, значение – вызвавшему: ext_actions.go
		e.extCloseArg(vals, st)
		return e.UnknownCall(a, st, vals, nil)
	}
	return e.UnknownCall(a, st, nil, nil)
}

// callsSetMethods – _SET_METHODS: методы набора записей, которые модуль набора зовёт без «ЭтотОбъект.».
var callsSetMethods = procWords(`количество count выгрузить unload загрузить load очистить clear добавить add записать
	write прочитать read получить get найти find найтистроки findrows итог total выгрузитьколонку unloadcolumn удалить
	delete вставить insert сортировать sort свернуть groupby индекс indexof модифицированность modified
	установитьактивность setactive`)

// callsMgrOwn – _MGR_OWN: методы менеджера, которые его модуль зовёт без «Документы.Имя.» (под exact).
var callsMgrOwn = procWords(`создатьнаборзаписей createrecordset создатьменеджерзаписи createrecordmanager
	создатьдокумент createdocument создатьэлемент createitem создатьгруппу creategroup createfolder пустаяссылка emptyref`)

// callsKindPref – _KIND_PREF[тип]: вид метаданных → префикс менеджера ("" – нет).
func callsKindPref(t string) string {
	pref := ""
	for p, k := range base.RefKind.All() {
		if k == t {
			pref = p // {v: k ...}: у повторного значения – последний
		}
	}
	return pref
}

// Args – args.
func (e *Engine) Args(a []bsl.Expr, st *base.State) []base.Value {
	// Пропущенный аргумент – nil (None).
	out := e.argVals(len(a))
	for i, x := range a {
		if x != nil {
			out[i] = e.Eval(x, st)
		}
	}
	return out
}

// argSlabN – значений в куске argVals.
const argSlabN = 64

// argVals – make([]base.Value, n) для значений аргументов вызова: короткий срез – из общего куска (места ровно n:
// append – своей копией), а не своим выделением – аргументы вычисляются на каждом вызове (кусок живёт, пока жив любой
// срез из него).
func (e *Engine) argVals(n int) []base.Value {
	if n == 0 || n > argSlabN/4 {
		return make([]base.Value, n)
	}
	if len(e.argSlab) < n {
		e.argSlab = make([]base.Value, argSlabN)
	}
	out := e.argSlab[:n:n]
	e.argSlab = e.argSlab[n:]
	return out
}

// HavocFields – havoc_fields: Неисполненный вызов меняет у строк таблицы значений (или у строки) только поля fields:
// они неизвестны, строки и остальные поля – как были.
func (e *Engine) HavocFields(v *base.Coll, fields *Set[string], st *base.State) {
	if fields.Len() == 0 {
		return
	}
	var rows []base.Value
	if v.Kind == "p:vtrow" {
		rows = []base.Value{v}
	} else {
		rows = append(rows, callsList(st.R(base.VtRows(v, st)))...)
	}
	for _, x := range rows {
		r, ok := x.(*base.Coll)
		if !ok {
			continue
		}
		p := st.W(r).P()
		// поля – множество Python: новые поля строки – в порядке его обхода (conform/PYBUGS.md)
		for _, f := range fields.Items() {
			if en, ok := p.Get(f); ok {
				p.Set(f, base.Entry{Name: en.Name, V: base.U, Implicit: en.Implicit})
			} else {
				p.Set(f, base.E(f, base.U))
			}
		}
	}
}

// callsStatements – bsl.statements(code) при EXEC_OPERATOR прогона: ошибка разбора – *bsl.Error (BslError),
// исключение Python – как есть.
func (e *Engine) callsStatements(code string) (bsl.Block, *bsl.Error) {
	stmts, err := bsl.Statements(code, e.Rt().Mech.Exec)
	if err != nil {
		var pe *bsl.PyError
		if errors.As(err, &pe) {
			py.Throw(pe.Type, pe.Msg)
		}
		var be *bsl.Error
		if errors.As(err, &be) {
			return nil, be
		}
		panic(err)
	}
	return stmts, nil
}

// ExecuteCode – execute_code: Выполнить(Строка): код строкой исполняется в контексте вызывающего (его переменные
// видны) – так библиотеки зовут метод по имени (ОбщегоНазначения.ВыполнитьМетодКонфигурации, фоновое задание в
// файловой базе). Код неизвестен или не разобран – не исполняется (как раньше: на форму и данные не действует).
func (e *Engine) ExecuteCode(a []bsl.Expr, st *base.State) base.Value {
	v := e.Args(a, st)
	mech := e.Rt().Mech
	if len(v) > 0 && mech.Exec && mech.Maybe {
		if o, ok := v[0].(*base.OneOf); ok {
			codes, all := make([]string, 0, len(o.Vals)), true
			for _, x := range o.Vals {
				s, ok := x.(string)
				all = all && ok
				codes = append(codes, s)
			}
			if all {
				return e.ExecuteVariants(codes, st)
			}
		}
		if ml, ok := v[0].(*base.MaybeLines); ok {
			return e.ExecuteLines(ml.Parts, st)
		}
	}
	var stmts bsl.Block
	parsed := false
	if len(v) > 0 {
		if s, ok := v[0].(string); ok && (mech.Exec || e.Track) {
			var err *bsl.Error
			if stmts, err = e.callsStatements(s); err != nil {
				if truthy(e.Sample) {
					e.SampleNotes = append(e.SampleNotes, "Выполнить: код не разобран ("+err.Error()+")")
				} else {
					e.Note("Выполнить: код не разобран (" + err.Error() + ")")
				}
			} else {
				parsed = true
			}
		}
	}
	if !parsed {
		if e.Trace != nil {
			e.Trace.Dynamic("Выполнить", e.CurLine)
		}
		return nil
	}
	if o := e.Block(stmts, st); o.N != nil && o.N != st {
		st.Become(o.N)
	}
	return nil
}

// ExecuteVariants – execute_variants: Выполнить(Строка), где строка – одна из известных (СтрСоединить с элементами
// «может быть»): каждый вариант – ветвлением, пути сливаются; вариант, который не разобран, – как неизвестный код.
func (e *Engine) ExecuteVariants(codes []string, st *base.State) base.Value {
	var outs []*base.State
	func() {
		e.Uncertain++
		defer func() { e.Uncertain-- }()
		for _, code := range codes {
			f := st.Fork()
			stmts, err := e.callsStatements(code)
			if err != nil {
				e.Note("Выполнить: код не разобран (" + err.Error() + ")")
				if e.Trace != nil {
					e.Trace.Dynamic("Выполнить", e.CurLine)
				}
				outs = append(outs, f)
				continue
			}
			if o := e.Block(stmts, f); o.N != nil {
				outs = append(outs, o.N)
			}
		}
	}()
	var fin *base.State
	for _, o := range outs {
		fin = e.Join(fin, o)
	}
	if fin != nil && fin != st {
		st.Become(fin)
	}
	return nil
}

// ExecuteLines – execute_lines: Выполнить(MaybeLines): строки кода по порядку в контексте вызывающего, «может быть» –
// ветвлением (исполнена / нет), слитым с путём без неё. Строка не разобрана отдельно – код не исполняется (как
// неизвестный).
func (e *Engine) ExecuteLines(parts []base.LinePart, st *base.State) base.Value {
	type blk struct {
		stmts bsl.Block
		mb    bool
	}
	var blocks []blk
	for _, p := range parts {
		stmts, err := e.callsStatements(p.Text)
		if err != nil {
			e.Note("Выполнить: код не разобран по строкам (" + err.Error() + ")")
			if e.Trace != nil {
				e.Trace.Dynamic("Выполнить", e.CurLine)
			}
			return nil
		}
		blocks = append(blocks, blk{stmts, p.Maybe})
	}
	for _, b := range blocks {
		if !b.mb {
			o := e.Block(b.stmts, st)
			if o.N == nil {
				return nil // исключение – путь оборвался (как у Выполнить известного кода)
			}
			if o.N != st {
				st.Become(o.N)
			}
			continue
		}
		f := st.Fork()
		var o base.Out
		func() {
			e.Uncertain++
			defer func() { e.Uncertain-- }()
			o = e.Block(b.stmts, f)
		}()
		if fin := e.Join(st, o.N); fin != nil && fin != st {
			st.Become(fin)
		}
	}
	return nil
}

// NotifyRun – notify_run: ВыполнитьОбработкуОповещения(Оповещение, Результат): платформа сразу зовёт процедуру описания
// оповещения – модуля формы (Модуль – ЭтотОбъект) или экспортную общего модуля – с параметрами (Результат,
// ДополнительныеПараметры), как действие платформы (top_level: из библиотеки – не в её бюджет). Описание неизвестно или
// процедуры нет – вызов неизвестен.
func (e *Engine) NotifyRun(a []bsl.Expr, st *base.State) base.Value {
	v := e.Args(a, st)
	if e.notifyCall(callsArg(v, 0, base.U), callsArg(v, 1, nil), st) {
		return nil
	}
	return e.UnknownCall(a, st, v, nil)
}

// notifyProc – notify_proc: Процедура описания оповещения nd → (модуль, процедура в нижнем регистре) | nil – описание
// неизвестно или процедуры нет.
func (e *Engine) notifyProc(nd base.Value, st *base.State) (*base.ModuleCtx, string) {
	c, ok := nd.(*base.Coll)
	if !ok || c.Kind != "p:notify" {
		return nil, ""
	}
	proc, mod := base.Prop(c, "имяпроцедуры", nil, st), base.Prop(c, "модуль", nil, st)
	var ctx *base.ModuleCtx
	if base.Eq(mod, &base.Sp{Kind: "form"}) {
		ctx = e.FormCtx
	} else if sp, ok := mod.(*base.Sp); ok && sp.Kind == "cmod" {
		ctx = e.Module("common", "", sp.Name)
	}
	key := ""
	if s, ok := proc.(string); ok {
		key = py.Lower(s)
	}
	if ctx != nil && key != "" && ctx.Has(key, ctx != e.FormCtx) {
		return ctx, key
	}
	return nil, ""
}

// notifyCall – notify_call: Платформа зовёт процедуру описания оповещения nd с параметрами (Результат,
// ДополнительныеПараметры) как действие платформы (TopLevel) на пути st. → исполнена ли (процедура известна).
func (e *Engine) notifyCall(nd, result base.Value, st *base.State) bool {
	ctx, key := e.notifyProc(nd, st)
	if ctx == nil {
		return false
	}
	vals := []base.Value{result, base.Prop(nd, "дополнительныепараметры", nil, st)}
	var fin *base.State
	e.TopLevel(func() {
		saved := e.HasCancel
		e.HasCancel = false
		defer func() { e.HasCancel = saved }()
		_, fin, _ = e.RunChain(ctx, key, vals, st, false)
	})
	if fin != st {
		st.Become(fin)
	}
	return true
}

// callsQuestionFirst – _QUESTION_FIRST: ПоказатьВопрос: первая кнопка режима диалога (РежимДиалогаВопрос) – ответ
// пользователя, когда кнопки по умолчанию нет.
var callsQuestionFirst = map[string]string{"данет": "да", "данетотмена": "да", "окотмена": "ок",
	"прерватьповторитьпропустить": "прервать", "повторитьотмена": "повторить"}

// questionProc – элемент question_procs: (описание оповещения, ответ пользователя).
type questionProc struct {
	nd, answer base.Value
}

// questionAsk – question_ask: ПоказатьВопрос(Оповещение, Текст, Кнопки, Таймаут, КнопкаПоУмолчанию) при записи
// сценария: пользователь отвечает кнопкой по умолчанию (её нет – первой кнопкой: «Да», «ОК», первый элемент списка
// кнопок), платформа зовёт процедуру оповещения с ответом после его действия (WriteObject, WriteScenario). Ответ или
// процедура неизвестны – вопрос остаётся без ответа (запись, которую код формы отложил до ответа, не состоится).
func (e *Engine) questionAsk(vals []base.Value, st *base.State) {
	nd := callsArg(vals, 0, base.U)
	if ctx, _ := e.notifyProc(nd, st); ctx == nil {
		return
	}
	answer := callsArg(vals, 4, nil)
	if sv, ok := answer.(*base.SysVal); !ok || sv.Enum != "кодвозвратадиалога" {
		buttons := callsArg(vals, 2, nil)
		answer = nil
		if bv, ok := buttons.(*base.SysVal); ok && bv.Enum == "режимдиалогавопрос" {
			if first := callsQuestionFirst[bv.Name]; first != "" {
				answer = &base.SysVal{Enum: "кодвозвратадиалога", Name: first}
			}
		} else if bc, ok := buttons.(*base.Coll); ok && bc.Kind == "p:list:vl" {
			var x base.Value
			if l := st.R(bc).L(); l != nil && len(l.V) > 0 {
				x = base.Prop(l.V[0], "значение", nil, st)
			}
			if xv, ok := x.(*base.SysVal); ok && xv.Enum == "кодвозвратадиалога" {
				answer = xv
			}
		}
	}
	if answer != nil {
		e.QuestionProcs = append(e.QuestionProcs, questionProc{nd, answer})
	}
}

// IdleAttach – idle_attach: ПодключитьОбработчикОжидания(Имя, Интервал, Однократно) при записи сценария: однократный –
// в очередь, его платформа зовёт после действия пользователя (write_scenario); ОтключитьОбработчикОжидания(Имя) – из
// очереди.
func (e *Engine) IdleAttach(key string, vals []base.Value) {
	if e.IdleProcs == nil {
		e.IdleProcs = []string{}
	}
	s, ok := callsArg(vals, 0, nil).(string)
	if !ok {
		return
	}
	name := py.Lower(s)
	if key == "отключитьобработчикожидания" || key == "detachidlehandler" {
		out := []string{}
		for _, x := range e.IdleProcs {
			if x != name {
				out = append(out, x)
			}
		}
		e.IdleProcs = out
	} else if len(vals) > 2 && vals[2] == true {
		e.IdleProcs = append(e.IdleProcs, name)
	}
}

// NewNumber – new_number: УстановитьНовыйНомер() / УстановитьНовыйКод(): объект получает новый номер (код) –
// заполненный, какой именно, решает нумерация базы (префикс, последний номер).
func (e *Engine) NewNumber(key string, st *base.State) base.Value {
	name := "код"
	if key == "установитьновыйномер" || key == "setnewnumber" {
		name = "номер"
	}
	e.SetMember(&base.Sp{Kind: "obj"}, name, name, &base.Some{Kind: "str"}, st, e.CurLine)
	return nil
}

// UnknownCall – unknown_call: Вызов другого модуля: результат – объект неизвестного вида, переданное – неизвестно.
// Получивший форму может дополнить её условное оформление (уже известное в нём остаётся). vals – аргументы, уже
// вычисленные; keep – номера аргументов, которые процедура не меняет (may_change): они остаются, как были.
// vals nil – None; keep nil – () (ничего не оставлено).
func (e *Engine) UnknownCall(a []bsl.Expr, st *base.State, vals []base.Value, keep *Kept) base.Value {
	var notes []base.Value // (base.Ext) описания оповещения среди аргументов: ext_notify.go
	for i, x := range a {
		if x == nil {
			continue
		}
		var v base.Value
		if vals == nil {
			v = e.Eval(x, st)
		} else {
			v = vals[i]
		}
		if c, ok := v.(*base.Coll); ok && c.Kind == "p:notify" {
			notes = append(notes, v)
		}
		if keep != nil && keep.I.Has(i) {
			continue
		}
		if keep != nil && keep.Rebind != nil && keep.Rebind.Has(i) {
			e.Havoc(x, nil, st)
			continue
		}
		if c, ok := v.(*base.Coll); ok && e.Rt().Mech.Fields && keep != nil && keep.Ctx != nil &&
			(c.Kind == "p:vt" || c.Kind == "p:vtrow") {
			kind := "row"
			if c.Kind == "p:vt" {
				kind = "table"
			}
			if fields := e.RowFields(keep.Ctx, keep.Key, i, kind, 0); fields != nil {
				e.HavocFields(c, fields, st) // вызов меняет только эти поля строк
				continue
			}
		}
		e.Havoc(x, v, st)
		if base.Eq(v, &base.Sp{Kind: "form"}) {
			lst := base.Prop(e.appearCa(), "элементы", base.U, nil).(*base.Coll)
			st.W(lst).Partial = 1
		}
	}
	e.extNotifyAfter(notes, st)
	return e.Rt().Empty("?")
}

// callsKeepAll – keep=range(len(a)): все аргументы остаются, как были.
func callsKeepAll(n int) *Kept {
	k := &Kept{I: NewSet[int]()}
	for i := 0; i < n; i++ {
		k.I.Add(i)
	}
	return k
}

// method0 – CallsMixin.method: метод значения: коллекции, элемента формы, ссылки, описания типов, особого объекта (объект формы,
// общий модуль, метаданные, элементы, форма, параметры, константа, хранилище, табличная часть, XDTO, менеджеры).
func (e *Engine) method0(obj base.Value, key string, a []bsl.Expr, st *base.State) base.Value {
	switch o := obj.(type) {
	case *base.Coll:
		return e.CollMethod(o, key, a, st)
	case *base.Item:
		v := e.Args(a, st)
		e.extNoItem(o.Key, st)
		if (key == "получитьдействие" || key == "getaction" || key == "установитьдействие" || key == "setaction") &&
			o.Key != "" {
			return e.ItemActionMethod(o.Key, key, v, st)
		}
		if base.Ext && o.Key != "" {
			e.extItemAction(o.Key, key) // (base.Ext) Элементы.Список.Обновить() – ext_actions.go
		}
		if (key == "показать" || key == "show" || key == "скрыть" || key == "hide") && o.Key != "" {
			e.SetProp(o.Key, "свернута", key == "скрыть" || key == "hide", st, 0)
			return nil
		}
		return base.U
	case *base.Ref:
		return e.callsRefMethod(o, key, a, st)
	case *base.TypeDesc:
		return e.callsTdMethod(o, key, a, st)
	case *base.Sp:
		return e.callsSpMethod(o, key, a, st)
	}
	// объект неизвестен: переданное неизвестно, кроме значений, которые коллекция только кладёт к себе (Вставить,
	// Добавить – у любой коллекции платформы аргументы не меняют; ERP: ЧитаемыеПоля.Вставить(Действие, Поля) у
	// неизвестного кеша – иначе структура полей строки теряет состав, и ЗаполнитьЗначенияСвойств делает неизвестными
	// все колонки строки табличной части)
	var keep *Kept
	if callsStoreMethods[key] {
		keep = callsKeepAll(len(a))
	}
	return e.UnknownCall(a, st, nil, keep)
}

// callsRefMethod – методы ссылки: Метаданные(), УникальныйИдентификатор(), ПолучитьОбъект(), Пустая().
func (e *Engine) callsRefMethod(o *base.Ref, key string, a []bsl.Expr, st *base.State) base.Value {
	e.Args(a, st)
	if key == "метаданные" || key == "metadata" {
		// объект метаданных ссылки – по её типу, без базы (как у платформы)
		pref, low, _ := strings.Cut(o.Type, ".")
		if t := base.Get(base.RefKind, pref, ""); t != "" {
			return metaRtSp(t + "." + e.MetaProper(t, low, low))
		}
		return base.U
	}
	if truthy(e.Sample) && (key == "уникальныйидентификатор" || key == "uuid") &&
		(o.Kind == "sample" || o.Kind == "predef" || o.Kind == "empty") {
		return refUUID(o)
	}
	if e.Track && (key == "получитьобъект" || key == "getobject") && (o.Kind == "predef" || o.Kind == "base") {
		b, rec := e.BaseRec(o) // запись базы примера после создания – её объект
		if b == nil && rec == nil {
			return base.U
		}
		return e.BaseObject(b, rec)
	}
	if e.Track && (key == "получитьобъект" || key == "getobject") && o.Kind == "sample" &&
		e.AlwaysInfo(o) != nil && strings.HasPrefix(o.Type, "справочникссылка.") {
		info, ok := e.RecInfo.Get(Key2{o.Type, o.Name})
		if !ok {
			py.Throw("KeyError", "('"+o.Type+"', '"+o.Name+"')")
		}
		if truthy(dictGet(info, "deleted")) {
			return nil
		}
		return e.SetObject(o.Type, o, st, false) // запись набора
	}
	if key == "пустая" || key == "isempty" {
		return o.Kind == "empty"
	}
	return base.U
}

// callsTdMethod – методы ОписанияТипов: Типы(), СодержитТип(), ПривестиЗначение().
func (e *Engine) callsTdMethod(o *base.TypeDesc, key string, a []bsl.Expr, st *base.State) base.Value {
	v := e.Args(a, st)
	big := len(o.Names) > base.BigTD
	switch key {
	case "типы", "types":
		if big {
			parts, _ := e.Rt().TdParts(o.Names)
			return e.Rt().NewColl("farray", &base.List{V: parts}, 0, false) // фиксированный: список общий
		}
		out := make([]base.Value, len(o.Names))
		for i, n := range o.Names {
			out[i] = &base.TypeV{Name: n}
		}
		return e.Rt().NewColl("farray", &base.List{V: out}, 0, false)
	case "содержиттип", "containstype":
		var has func(string) bool
		if big {
			_, names := e.Rt().TdParts(o.Names)
			has = func(n string) bool { return names[n] }
		} else {
			has = func(n string) bool {
				for _, x := range o.Names {
					if x == n {
						return true
					}
				}
				return false
			}
		}
		if len(v) > 0 {
			if one, ok := v[0].(*base.OneOf); ok { // один из типов: все в описании – Истина, ни одного – Ложь
				var hits []base.Value
				for _, x := range one.Vals {
					var h base.Value = base.U
					if t, ok := x.(*base.TypeV); ok {
						h = has(t.Name)
					}
					if !callsHasValue(hits, h) {
						hits = append(hits, h)
					}
				}
				if len(hits) == 1 {
					return hits[0]
				}
				return base.U
			}
		}
		t, ok := callsArg(v, 0, nil).(*base.TypeV)
		if !ok {
			return base.U
		}
		return has(t.Name)
	case "привестизначение", "adjustvalue":
		return e.Adjust(o, callsArg(v, 0, nil), st)
	}
	return base.U
}

// callsHasValue – x in set Python значений Истина / Ложь / U.
func callsHasValue(xs []base.Value, x base.Value) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// callsSpMethod – методы особых объектов (Sp).
func (e *Engine) callsSpMethod(obj *base.Sp, key string, a []bsl.Expr, st *base.State) base.Value {
	k := obj.Kind
	switch k {
	case "obj":
		return e.callsObjMethod(key, a, st)
	case "cmod":
		m := e.Module("common", "", obj.Name)
		if m != nil && m.Has(key, true) {
			if base.Ext && e.extCmodSure(obj.Name) {
				e.extForeignArity(m, key, a, st) // (base.Ext) ОбщийМодуль.Метод(1, 2, 3) – ext_arity_foreign.go
			}
			return e.Invoke(m, key, a, st)
		}
		if base.Ext && m != nil {
			e.extNoMethod(obj.Name, key)
		}
		return e.UnknownCall(a, st, nil, nil)
	case "meta":
		return e.MetaMethod(obj, key, e.Args(a, st))
	case "items":
		return e.ItemsMethod(key, e.Args(a, st), st)
	case "form":
		if e.Procs.Has(key) {
			return e.Invoke(e.FormCtx, key, a, st)
		}
		vals := e.Args(a, st)
		if base.Ext && (key == "закрыть" || key == "close") && e.Trace != nil {
			e.extAction(key, vals) // (base.Ext) ЭтаФорма.Закрыть() – ext_actions.go
			e.extCloseArg(vals, st)
		}
		return e.FormMethod(key, vals, st)
	case "params":
		v := e.Args(a, st)
		if key == "свойство" || key == "property" {
			var res, val base.Value = base.U, base.U
			n, isStr := callsArg(v, 0, base.U).(string)
			ps := e.FormParams(st)
			if isStr {
				x, has := ps.Get(py.Lower(n))
				res, val = has, x
				if !has {
					val = nil
				}
				if e.Journal != JournalOff {
					if has {
						e.ParamSeen(py.Lower(n), n, val)
					} else {
						e.ParamSeen(py.Lower(n), n, base.U)
					}
				}
			}
			if len(a) > 1 && a[1] != nil {
				e.Assign(a[1], val, st, 0)
			}
			return res
		}
		return base.U
	case "const":
		if key == "получить" || key == "get" {
			e.Args(a, st)
			return e.Const(obj.Name)
		}
		if e.BaseLive() && (key == "установить" || key == "set") {
			// пример мастера: значение, которое код записал в константу, – в базе примера (Const его читает), с
			// обработчиками менеджера значения константы
			v := e.Args(a, st)
			e.constWrite(obj.Name, callsArg(v, 0, nil), st)
			return nil
		}
		if e.BaseLive() {
			if m := e.Module("manager", "Constant", obj.Name); m != nil && m.Has(key, true) {
				return e.Invoke(m, key, a, st) // процедура модуля менеджера константы
			}
		}
		return e.UnknownCall(a, st, nil, nil)
	case "cfgext":
		v := e.Args(a, st)
		names, ok := e.ConfigExtensions()
		if (key == "получить" || key == "get") && ok && (len(names) == 0 || len(v) < 1 || v[0] == nil) {
			// РасширенияКонфигурации.Получить(Отбор, Источник): расширения базы примера – расширения конфигурации
			// (выгрузка cfe), подключены все; нет – пустой массив (БСП: ПодключенныеРасширения – пусто)
			off := false
			if len(v) > 1 {
				if sv, ok := v[1].(*base.SysVal); ok && (sv.Name == "сеансотключенные" || sv.Name == "sessiondisabled") {
					off = true
				}
			}
			items := []base.Value{}
			if !off {
				for _, n := range names {
					items = append(items, e.Rt().Pobj("cfgext", []base.NV{{N: "Имя", V: n}}, false))
				}
			}
			return e.Rt().NewColl("array", &base.List{V: items}, 0, false)
		}
		return e.UnknownCall(a, st, v, nil)
	case "bgjobs":
		return e.bgJobsMethod(key, a, st)
	case "consts":
		if key == "создатьнабор" || key == "createset" {
			return e.constSet(e.Args(a, st), a, st)
		}
	case "store":
		v := e.Args(a, st)
		load := key == "загрузить" || key == "load"
		if e.Journal != JournalOff && load {
			var keys []string
			for _, x := range v[:min(2, len(v))] {
				s, ok := x.(string)
				if !ok {
					s = "?"
				}
				keys = append(keys, s)
			}
			e.Seen("store", py.Lower(obj.Name+":"+strings.Join(keys, "/")),
				obj.Name+".Загрузить("+strings.Join(keys, ", ")+")", base.U, nil)
		}
		if obj.Name == "ХранилищеСистемныхНастроек" && load {
			// состояние форм, которое платформа сохраняет сама (текущий вариант отчёта, настройки списков, положение
			// окон): форма открывается впервые – сохранённого нет
			return nil
		}
		if truthy(e.Sample) && (key == "сохранить" || key == "save" || key == "удалить" || key == "delete") {
			return nil // хранилище настроек: сохранение переданные значения не меняет
		}
		return e.UnknownCall(a, st, v, nil)
	case "table", "tablex":
		return e.callsTableMethod(obj, key, a, st)
	case "xdto":
		return e.callsXdtoMethod(key, a, st)
	case "kids":
		v := e.Args(a, st)
		kids, unsure := e.KidsOf(obj.Name, st)
		switch {
		case key == "количество" || key == "count":
			if unsure {
				return base.U
			}
			return int64(len(kids))
		case (key == "найти" || key == "find") && len(v) > 0 && appearIsStr(v[0]):
			low := py.Lower(v[0].(string))
			if appearIndex(kids, low) >= 0 {
				return &base.Item{Key: low}
			}
			if unsure {
				return base.U
			}
			return nil
		case key == "индекс" || key == "indexof":
			if it, ok := callsArg(v, 0, nil).(*base.Item); ok && it.Key != "" {
				if unsure {
					return base.U
				}
				return int64(appearIndex(kids, it.Key))
			}
		case (key == "получить" || key == "get") && len(v) > 0:
			return e.Index(obj, v[0], st)
		}
		return base.U
	case "mgrs":
		if key == "типвсессылки" || key == "allrefstype" || key == "типвсессылкиточекмаршрутабизнеспроцессов" ||
			key == "routepointsallrefstype" {
			// Справочники.ТипВсеСсылки() и т. п. (у бизнес-процессов – и точек маршрута): ссылочные типы всех объектов
			// вида – по каталогу конфигурации
			e.Args(a, st)
			kind := base.Get(base.RefKind, obj.Name, "")
			objs := e.Catalog.Objects
			if kind == "" || objs.Len() == 0 {
				return base.U
			}
			pref := "точкамаршрутабизнеспроцессассылка"
			if key == "типвсессылки" || key == "allrefstype" {
				pref = obj.Name
			}
			// один раз на коммит графа (каталог его помнит – Repo.catalog; сервис переходит на новый коммит без
			// перезапуска); каталог без коммита – по самому каталогу
			ck := AllRefsKey{e.Catalog.Commit, e.Catalog, objs.Len(), kind, pref}
			if ck.Commit != "" {
				ck.Catalog = nil
			}
			if _, ok := e.sh.AllRefs[ck]; !ok {
				names := []string{}
				for _, k := range objs.Keys() {
					if head, rest, _ := strings.Cut(k, "."); head == kind {
						names = append(names, pref+"."+rest)
					}
				}
				e.sh.AllRefs[ck] = &base.TypeDesc{Names: names}
			}
			return e.sh.AllRefs[ck]
		}
	case "mgr":
		return e.callsMgrMethod(obj, key, a, st)
	}
	return e.UnknownCall(a, st, nil, nil)
}

// callsObjMethod – методы объекта формы (ЭтотОбъект): ЭтоНовый, ссылка нового, новый номер, процедуры модуля объекта.
func (e *Engine) callsObjMethod(key string, a []bsl.Expr, st *base.State) base.Value {
	switch {
	case key == "этоновый" || key == "isnew":
		e.Args(a, st)
		if x, ok := appearVar(st.Obj, "\x00new"); ok { // объект записи набора в своём модуле (setobj_event)
			if b, ok := x.(bool); ok {
				return b
			}
		}
		return !e.Written
	}
	// этот объект – объект записи набора в своём модуле (setobjEvent) или объект формы
	okind, oname, own := e.Meta.Kind, e.Meta.Name, e.metaRtOwn()
	setObj, isSetObj := st.Obj.Get("\x00set")
	if isSetObj {
		t := setObj.(base.Tuple)
		okind, oname = t[0].(string), t[1].(string)
		own = okind + "." + oname
	}
	switch {
	case (key == "получитьссылкунового" || key == "getnewobjectref") && base.KindRef.Has(okind):
		// ссылка нового, заданная УстановитьСсылкуНового; не задана – пустая
		e.Args(a, st)
		x, has := appearVar(st.Obj, "\x00newref")
		name := oname
		if !isSetObj {
			name = metaRtName(e.Meta)
		}
		ref := base.Get(base.KindRef, okind, "") + "." + py.Lower(name)
		if has && x != nil {
			return x
		}
		return &base.Ref{Kind: "empty", Type: ref}
	case key == "установитьссылкунового" || key == "setnewobjectref":
		v := e.Args(a, st)
		var r base.Value = base.U
		if x, ok := callsArg(v, 0, nil).(*base.Ref); ok {
			r = x
		}
		st.Put(st.Obj, "\x00newref", r)
		return nil
	case base.NewNumber[key]:
		e.Args(a, st)
		return e.NewNumber(key, st)
	}
	m := e.Module("object", okind, oname)
	if m != nil && m.Has(key, false) {
		return e.Invoke(m, key, a, st)
	}
	if base.Ext && !isSetObj && (key == "свойство" || key == "property") {
		if r, ok := e.extObjProperty(a, st); ok { // (base.Ext) данные формы объекта: ext_obj_property.go
			return r
		}
	}
	if key == "метаданные" || key == "metadata" { // объект метаданных этого объекта
		e.Args(a, st)
		return metaRtSp(own)
	}
	if truthy(e.Sample) && (key == "получитьмакет" || key == "gettemplate") {
		v := e.Args(a, st)
		return e.MxlTemplate(okind, oname, callsArg(v, 0, base.U))
	}
	if truthy(e.Sample) && (key == "проверитьзаполнение" || key == "checkfilling") {
		e.Args(a, st)
		return true
	}
	if e.Rt().Mech.Platform && (key == "проверитьзаполнение" || key == "checkfilling") && e.checking == 0 && !isSetObj {
		e.Args(a, st)
		ok, got := e.ObjectCheck(st)
		if got != st {
			st.Become(got)
		}
		return ok
	}
	if m != nil {
		ms, ok := base.ObjMethods.Get(okind)
		if !ok {
			ms = map[string]bool{key: true}
		}
		if !ms[key] {
			panic(&base.Raise{What: key}) // метода нет ни у объекта платформы, ни в модуле объекта
		}
	}
	return e.UnknownCall(a, st, nil, nil)
}

// callsTableMethod – методы табличной части объекта формы (Объект.Товары.Добавить() ...).
func (e *Engine) callsTableMethod(obj *base.Sp, key string, a []bsl.Expr, st *base.State) base.Value {
	v := e.Args(a, st)
	if e.Trace != nil {
		e.Trace.TableOp(obj.Name, key, v) // строки табличной части объекта меняются – результат
	}
	low := py.Lower(obj.Name)
	cur, _ := appearVar(st.Obj, low)
	if e.Track && (key == "загрузить" || key == "load") && len(v) > 0 {
		if src, ok := v[0].(*base.Coll); ok && src.Kind == "p:vt" && base.Eq(cur, obj) {
			if _, partial := e.Iterate(src, st); !partial {
				// пример мастера: табличная часть объекта загружена из таблицы значений с известными строками – её
				// строки (у данных формы платформы – копия); дальше она – таблица значений табличной части (Выгрузить).
				// Колонки – свои (метаданные и дополнительные колонки формы: флажок «К заказу»), значения – из колонок
				// источника с тем же именем, остальные – пустые, как у платформы
				t, ok := e.TsUnloadForm(obj.Name, true).(*base.Coll)
				if !ok {
					t := e.Deep(src, st, nil).(*base.Coll)
					st.W(t).P().Set("\x00ts", base.H(obj.Name))
					st.Put(st.Obj, low, t)
					return nil
				}
				t.B.P().Set("\x00ts", base.H(obj.Name))
				st.Put(st.Obj, low, t)
				e.VtMethod(t, "загрузить", []base.Value{src}, st)
				return nil
			}
		}
	}
	if r, ok := e.extNewRow(obj, key, v, st); ok {
		return r
	}
	if base.RowsChange[key] { // строки добавили или загрузили: какие – неизвестно
		if base.Eq(cur, obj) {
			st.Put(st.Obj, low, &base.Sp{Kind: "tablex", Name: obj.Name})
		}
		return base.U
	}
	findRows := key == "найтистроки" || key == "findrows"
	if e.Written || obj.Kind == "tablex" { // строки записанного объекта неизвестны
		if findRows {
			return e.extFoundRows(e.Rt().NewColl("array", nil, 1, false), obj.Name) // (base.Ext) ext_found_rows.go
		}
		return base.U
	}
	if key == "выгрузить" || key == "unload" || key == "выгрузитьколонки" || key == "unloadcolumns" {
		// табличная часть нового объекта пуста – выгрузка без строк, колонки по метаданным (этапы оплаты нового «Заказа
		// поставщику» при записи: суммы аванса по пустой таблице – 0, а не «при некоторых данных»)
		return e.TsUnload(obj.Name)
	}
	switch key {
	case "количество", "count", "итог", "total":
		return int64(0)
	case "найти", "find":
		return nil
	}
	if findRows {
		return e.Rt().Empty("array")
	}
	return base.U
}

// callsXdtoMethod – сериализатор XDTO: ЗаписатьXML / ПрочитатьXML / ЗаписатьXDTO / ПрочитатьXDTO – снимок значения.
func (e *Engine) callsXdtoMethod(key string, a []bsl.Expr, st *base.State) base.Value {
	v := e.Args(a, st)
	w := callsArg(v, 0, base.U)
	wc, isColl := w.(*base.Coll)
	if (key == "записатьxml" || key == "writexml") && isColl && wc.Kind == "p:xmlw" {
		d := st.W(wc).P() // снимок значения: дальнейшие изменения значения в строку не попадают
		var x base.Value = base.U
		if len(v) > 1 && !d.Has("\x00val") {
			x = e.Deep(v[1], st, nil)
		}
		d.Set("\x00val", base.H(x))
		return nil
	}
	if (key == "прочитатьxml" || key == "readxml") && isColl && wc.Kind == "p:xmlr" {
		t := callsEntry(st.R(wc), "\x00text", base.U)
		if m, ok := t.(*base.Maybe); ok {
			t = m.V // из Неопределено сериализатор не читает – ошибка
		}
		if xt, ok := t.(*base.XmlText); ok {
			return e.Deep(xt.Value, st, nil)
		}
		return base.U
	}
	if (key == "записатьxdto" || key == "writexdto") && len(v) == 1 && w != base.U {
		// объект XDTO – снимок значения (копия схемы компоновки: ПрочитатьXDTO(ЗаписатьXDTO(Схема)))
		d := base.NewProps()
		d.Set("\x00val", base.H(e.Deep(w, st, nil)))
		return e.Rt().NewColl("p:xdtoobj", d, 0, false)
	}
	if (key == "прочитатьxdto" || key == "readxdto") && isColl && wc.Kind == "p:xdtoobj" {
		x := callsEntry(st.R(wc), "\x00val", base.U)
		if x != base.U {
			return e.Deep(x, st, nil)
		}
		return base.U
	}
	return e.UnknownCall(a, st, v, nil)
}

// callsMgrMethod – методы менеджера объекта (Справочники.Имя, Документы.Имя, регистры ...).
func (e *Engine) callsMgrMethod(obj *base.Sp, key string, a []bsl.Expr, st *base.State) base.Value {
	if key == "пустаяссылка" || key == "emptyref" {
		e.Args(a, st)
		return &base.Ref{Kind: "empty", Type: obj.Name}
	}
	if (key == "создатьнаборзаписей" || key == "createrecordset") && e.RecordsOn() {
		e.Args(a, st)
		return e.ManagerRecordSet(obj.Name, st) // rt/posting.go
	}
	if key == "получитьссылку" || key == "getref" {
		none := true
		for _, x := range a {
			if x != nil {
				none = false
			}
		}
		pref, _, _ := strings.Cut(obj.Name, ".")
		if none && base.RefKind.Has(pref) {
			if e.Track && e.BaseLive() {
				// база примера живая (история, проведение): новая ссылка, как у платформы (новый уникальный
				// идентификатор) – равна только себе, записей по ней нет, пока объект с ней не запишут
				// (УстановитьСсылкуНового – запись набора получает её, setNewRef)
				e.NewRefs++
				return &base.Ref{Kind: "sample", Type: obj.Name, Name: "*" + strconv.Itoa(e.NewRefs)}
			}
			// ПолучитьСсылку() без идентификатора – новая ссылка: записей по ней в базе нет (как у нового объекта)
			return &base.Ref{Kind: "filled", Type: obj.Name, New: true}
		}
	}
	if e.Track && strings.HasPrefix(obj.Name, "справочникссылка.") && (key == "создатьэлемент" ||
		key == "createitem" || key == "создатьгруппу" || key == "creategroup" || key == "createfolder") {
		// пример мастера: новый объект справочника – Записать() кладёт его в набор примера (set_object)
		e.Args(a, st)
		return e.SetObject(obj.Name, nil, st, key != "создатьэлемент" && key != "createitem")
	}
	if e.Track && strings.HasPrefix(obj.Name, "документссылка.") && (key == "создатьдокумент" || key == "createdocument") {
		// пример мастера: новый документ (обработка создаёт его кодом) – Заполнить() исполняет его ОбработкуЗаполнения,
		// Записать() кладёт в базу примера; что в нём стало – в Created (setobjMethod)
		e.Args(a, st)
		return e.SetObject(obj.Name, nil, st, false)
	}
	if e.Track && (key == "выбрать" || key == "select") {
		b := e.BaseBuilding(obj.Name)
		var vals []base.Value
		var keys []string
		if b != nil {
			vals = e.Args(a, st)
			keys = e.BaseSelect(b, vals, st)
		}
		if keys != nil {
			// пример мастера, база создаётся: Выбрать() менеджера – записи этой базы (других в новой базе 1С нет) с
			// отбором и порядком; ПолучитьОбъект() выборки – объект записи базы, его Записать() – в базу (q_method)
			recs, _ := dictGet(b, "recs").(*Dict)
			var rows base.Tuple
			for _, k := range keys {
				rec, _ := dictGet(recs, k).(*Dict)
				rows = append(rows, base.Tuple{base.Tuple{dictGet(rec, "ref")}, nil})
			}
			sel := e.QSelect(base.Tuple{base.Tuple{"ссылка", "Ссылка", nil}}, rows)
			sel.B.P().Set("\x00base", base.H(true))
			return sel
		}
		if b != nil {
			return e.UnknownCall(a, st, vals, nil)
		}
	}
	reg, isReg := e.RegKey(obj.Name)
	if isReg && (key == "создатьнаборзаписей" || key == "createrecordset") {
		// набор записей регистра: что код в него добавил и записал, видят запросы по ссылке объекта, созданного в
		// прогоне (recset_method, reg_writes)
		e.Args(a, st)
		e.Rt().Tok = st.Tok
		// пример мастера: отбор набора и Записать – в базу примера (rt/sample_regs.go)
		var props []base.NV
		if e.BaseLive() {
			props = e.RecsetProps(nil)
		}
		rs := e.Rt().Pobj("recset", props, false)
		rs.B.P().Set("\x00reg", base.H(reg)) // (вид, имя) регистра – Key2
		rs.B.P().Set("\x00rows", base.H(base.Tuple{}))
		return rs
	}
	isRm := key == "создатьменеджерзаписи" || key == "createrecordmanager"
	if isReg && !e.Track && isRm {
		// менеджер записи вне примера мастера неизвестен, а регистр, может быть, записан: его записи по ссылке
		// объекта, созданного в прогоне, тоже неизвестны
		e.RegWrites.Set(reg, nil)
		e.Eff++
		if e.Movements && reg[0] == "InformationRegister" {
			e.MovRmWrites.Add(reg[1]) // режим движений: кандидат в кеши (mov_cache_src)
		}
		if base.Ext && reg[0] == "InformationRegister" && e.RecordsOn() {
			e.Args(a, st)
			return e.extRecMgr(reg[1], st) // (base.Ext) поля записи – чужим объектом (ext_foreign_ts.go)
		}
	}
	if e.Track && strings.HasPrefix(obj.Name, "регистрсведений.") && isRm {
		// пример мастера: запись регистра, которую код запишет, видна следующим запросам (reg_write)
		e.Args(a, st)
		e.Rt().Tok = st.Tok
		rm := e.Rt().Pobj("recmgr", nil, false)
		_, rest, _ := strings.Cut(obj.Name, ".")
		rm.B.P().Set("\x00reg", base.H(rest))
		return rm
	}
	if truthy(e.Sample) && (key == "получитьмакет" || key == "gettemplate") {
		v := e.Args(a, st)
		pref, low, _ := strings.Cut(obj.Name, ".")
		if t := base.Get(base.RefKind, pref, ""); t != "" {
			return e.MxlTemplate(t, e.MetaProper(t, low, low), callsArg(v, 0, base.U))
		}
		return base.U
	}
	if (truthy(e.Sample) || base.Ext) && (key == "индекс" || key == "index") &&
		strings.HasPrefix(obj.Name, "перечислениессылка.") {
		// Перечисления.Имя.Индекс(Значение) – номер значения по порядку в перечислении (base.Ext – и без примера:
		// значения – из метаданных; ОбщегоНазначения.ИмяЗначенияПеречисления при проведении ERP)
		v := e.Args(a, st)
		x, ok := callsArg(v, 0, base.U).(*base.Ref)
		if !ok || x.Kind != "enum" || x.Type != obj.Name {
			return base.U
		}
		_, rest, _ := strings.Cut(obj.Name, ".")
		for i, nv := range e.EnumList(rest) {
			if py.Lower(nv[0]) == x.Name {
				return int64(i)
			}
		}
		return base.U
	}
	if m := e.ManagerCtx(obj.Name); m != nil && m.Has(key, true) {
		return e.Invoke(m, key, a, st)
	}
	return e.UnknownCall(a, st, nil, nil)
}

// callsNumRe – число строкой для ПривестиЗначение к Число.
var callsNumRe = pyre.MustCompile(`[-+]?\d+(\.\d*)?`, 0)

// Adjust – adjust: ОписаниеТипов.ПривестиЗначение(Значение): значение одного из типов описания – оно само; к одному
// простому типу (число, строка, булево) – преобразование, как у платформы (строка в число, не число – 0); Неопределено
// и то, что не преобразуется, – значение по умолчанию описания; остальное – неизвестно.
func (e *Engine) Adjust(td *base.TypeDesc, v base.Value, st *base.State) base.Value {
	if v == nil {
		return e.Rt().Default(td)
	}
	switch x := v.(type) {
	case *base.Some, *base.Maybe:
		return base.U
	case *base.Coll:
		if x.Kind == "?" {
			return base.U
		}
	}
	if v == base.U {
		return base.U
	}
	t := e.TypeOf(v, st)
	names := td.Names
	if len(names) == 0 {
		return v // пустое описание – любой тип
	}
	if tv, ok := t.(*base.TypeV); ok {
		for _, n := range names {
			if n == tv.Name {
				return v
			}
		}
	}
	if len(names) != 1 {
		return base.U
	}
	switch names[0] {
	case "число":
		if s, ok := v.(string); ok {
			s = strings.ReplaceAll(strings.ReplaceAll(py.Strip(s), " ", ""), ",", ".")
			if callsNumRe.FullMatch(s) != nil {
				return base.Norm(py.ParseFloat(s))
			}
			return int64(0)
		}
		if b, ok := v.(bool); ok {
			if b {
				return int64(1)
			}
			return int64(0)
		}
		return int64(0)
	case "строка":
		s := e.ToStr(v, nil)
		if _, ok := s.(string); ok {
			return s
		}
		return base.U
	case "булево":
		if base.Num(v) {
			return !base.IsZero(v)
		}
		return false
	}
	return e.Rt().Default(td)
}

// CollMethod – coll_method.
// Крючок потока данных (flow.HOOKS): с потоком данных – обёртка Flow, иначе тело раздела.
func (e *Engine) CollMethod(c *base.Coll, key string, a []bsl.Expr, st *base.State) base.Value {
	if e.Trace != nil && e.Trace.Flow != nil {
		return e.Trace.Flow.CollMethod(c, key, a, st)
	}
	return e.collMethod0(c, key, a, st)
}

// VtMethod – vt_method: ТаблицаЗначений: строки добавляются и ищутся по значениям колонок; неизвестное в условии поиска
// – найдено ли, неизвестно. Скопировать (с отбором строк и списком колонок), Сортировать, Свернуть,
// ЗаполнитьЗначения, ЗагрузитьКолонку – по известным значениям; не вычислить – строки неизвестны (ЗагрузитьКолонку –
// только её колонка).
func (e *Engine) VtMethod(vt *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	rows, x0 := base.VtRows(vt, st), callsArg(v, 0, base.U)
	if base.Ext {
		e.extFormTableOp(vt, key, v, st) // (base.Ext) действие со строками таблицы формы – ext_form_rows.go
	}
	if (e.Track || base.Ext && base.FormTree(vt, st)) && base.InTree(vt, st) != nil { // (base.Ext) ext_form_rows.go
		if got := e.TreeMethod(vt, key, v, st); !base.Is(got, base.Missing) {
			return got
		}
	}
	if (key == "загрузить" || key == "load") && callsHas(st.R(vt), "\x00ts") {
		// табличная часть объекта с известными строками (пример мастера, строка сценария) из таблицы значений
		// (ТЧ.Загрузить(ТЗ)) – строки заново, колонки – по именам, как у платформы, номер строки – по порядку;
		// строки источника неизвестны – неизвестны
		xv, ok := x0.(*base.Coll)
		if !ok || xv.Kind != "p:vt" {
			st.W(rows).Partial = 1
			return nil
		}
		src, unsure := e.Iterate(x0, st)
		if e.Movements && e.Assume {
			// строки – из таблицы, посчитанной на допущениях (остатки заказов в «пустой базе»): сколько их, решили
			// допущения (movTaint: Товары.Количество()); из таблицы без них – отметки нет
			var tag base.Entry
			has := false
			if p := st.R(xv).P(); p != nil {
				tag, has = p.Get("\x00assumed")
			}
			tb := st.W(vt).P()
			if has {
				tb.Set("\x00assumed", tag)
			} else if tb.Has("\x00assumed") {
				tb.Delete("\x00assumed")
			}
		}
		b := st.W(rows)
		b.D, b.Partial = &base.List{}, base.Bool8(unsure)
		for i, sr := range src {
			r := e.Rt().VtRow(vt, st)
			d := st.W(r).P()
			type kv struct {
				k  string
				en base.Entry
			}
			var items []kv
			for k, en := range d.All() {
				items = append(items, kv{k, en})
			}
			for _, it := range items {
				if strings.HasPrefix(it.k, "\x00") {
					continue
				}
				if it.k == "номерстроки" {
					d.Set(it.k, base.Entry{Name: it.en.Name, V: int64(i + 1), Implicit: it.en.Implicit})
				} else if base.VtColumn(xv, it.k, st) != nil {
					d.Set(it.k, base.Entry{Name: it.en.Name, V: e.Member(sr, it.k, it.en.Name, st), Implicit: it.en.Implicit})
				}
			}
			b.L().Append(r)
		}
		return nil
	}
	ts := callsHas(st.R(vt), "\x00ts") // табличная часть объекта с известными строками
	if ts && (key == "добавить" || key == "add" || key == "вставить" || key == "insert" || key == "очистить" ||
		key == "clear") && callsHas(st.R(vt), "\x00assumed") {
		st.W(vt).P().Delete("\x00assumed") // строки меняет код или пользователь – не только допущения
	}
	if key == "добавить" || key == "add" || key == "вставить" || key == "insert" {
		r := e.Rt().VtRow(vt, st)
		b := st.W(rows)
		l := b.L()
		if key == "добавить" || key == "add" {
			l.Append(r)
		} else if i, ok := callsIntNB(x0); ok && 0 <= i && i <= len(l.V) {
			callsInsert(l, i, r)
		} else {
			l.Append(r)
			b.Partial = 1
		}
		if ts {
			e.TsRenumber(vt, st)
		}
		return r
	}
	if ts && (key == "найтипоидентификатору" || key == "findbyid") {
		return e.TsFindId(vt, x0, st)
	}
	rb := st.R(rows)
	rd := callsList(rb)
	// rb.partial or any(...): неполнота как у Python – и MB
	unsureRows := rb.Partial
	if unsureRows == 0 {
		unsureRows = base.Bool8(callsAnyMaybe(rd, st))
	}
	switch key {
	case "количество", "count":
		n := 0
		for _, r := range rd {
			if !base.VtMaybe(r, st) {
				n++
			}
		}
		return base.Count(n, unsureRows != 0)
	case "очистить", "clear":
		b := st.W(rows)
		b.D, b.Partial = &base.List{}, 0
		return nil
	case "получить", "get":
		return e.Index(vt, x0, st)
	case "индекс", "indexof":
		i := callsIndexIs(rd, x0)
		if i >= 0 && callsAnyMaybe(rd[:i+1], st) {
			return base.U // до неё строки «может быть»
		}
		if i >= 0 {
			return int64(i)
		}
		if rb.Partial != 0 {
			return base.U
		}
		return int64(-1)
	case "удалить", "delete":
		i, ok := callsIntNB(x0)
		if !ok {
			i = callsIndexIs(rd, x0)
			ok = i >= 0
		}
		if ok && 0 <= i && i < len(rd) {
			callsPop(st.W(rows).L(), i)
		} else {
			st.W(rows).Partial = 1
		}
		if ts {
			e.TsRenumber(vt, st)
		}
		return nil
	case "сдвинуть", "move":
		// строка (или её индекс) – на k позиций, как у платформы; за границы или строки неизвестны – порядок неизвестен
		i, ok := callsIntNB(x0)
		if !ok {
			i = callsIndexIs(rd, x0)
			ok = i >= 0
		}
		k, kok := callsIntNB(callsArg(v, 1, base.U))
		if !ok || unsureRows != 0 || !kok || !(0 <= i && i < len(rd) && 0 <= i+k && i+k < len(rd)) {
			st.W(rows).Partial = 1
			return nil
		}
		l := st.W(rows).L()
		callsInsert(l, i+k, callsPop(l, i))
		return nil
	case "найти", "find", "найтистроки", "findrows":
		return e.callsVtFind(vt, rb, key, v, st)
	case "выгрузитьколонку", "unloadcolumn":
		if _, isB := x0.(bool); !isB && base.Num(x0) {
			// колонка по индексу – по порядку колонок таблицы
			idx, isInt := int64(-1), false
			switch n := base.Plain(x0).(type) {
			case int64:
				idx, isInt = n, true
			case float64:
				if n == math.Trunc(n) {
					isInt = true
					if n >= 0 && n < 1<<62 {
						idx = int64(n)
					}
				}
			case *big.Int:
				isInt = true
			}
			if isInt {
				var lst []base.Value
				if c, ok := base.Prop(vt, "колонки", nil, st).(*base.Coll); ok {
					lst = callsList(st.R(c))
				}
				if 0 <= idx && idx < int64(len(lst)) {
					x0 = lst[idx]
				} else {
					x0 = nil
				}
			}
		}
		col := ""
		if s, ok := x0.(string); ok {
			col = py.Lower(s)
		} else if _, ok := x0.(*base.Coll); ok {
			n := callsOrEmpty(base.Prop(x0, "имя", base.U, st))
			s, ok := n.(string)
			if !ok {
				py.Throw("AttributeError", "'"+base.PyTypeName(n)+"' object has no attribute 'lower'")
			}
			col = py.Lower(s)
		}
		out := []base.Value{}
		for _, r := range callsRowsCopy(rb) {
			if !base.VtMaybe(r, st) {
				out = append(out, e.Member(r, col, col, st))
			}
		}
		partial := unsureRows
		if partial == 0 {
			partial = base.Bool8(col == "")
		}
		return e.Rt().NewColl("array", &base.List{V: out}, partial, false)
	}
	if s, ok := x0.(string); ok && (key == "итог" || key == "total") {
		var vals []base.Value
		for _, r := range callsRowsCopy(rb) {
			vals = append(vals, e.Member(r, py.Lower(s), s, st))
		}
		if unsureRows != 0 {
			return base.U
		}
		for _, x := range vals {
			if !base.Num(x) {
				return base.U
			}
		}
		var sum base.Value = int64(0)
		for _, x := range vals {
			sum = e.extDecAdd(sum, x)
		}
		return base.Norm(sum)
	}
	if key == "скопировать" || key == "copy" || key == "выгрузить" || key == "unload" {
		// Выгрузить – у табличной части записи (rec_ts_table) и у таблицы значений – реквизита формы (коллекция данных
		// формы: Выгрузить(Отбор, Колонки) – таблица значений, как Скопировать; ERP: периоды кросс-таблицы плана для
		// проверки количества – ЭтотОбъект["Периоды"].Выгрузить(Новый Структура("Активная", Истина)))
		got := e.VtCopy(vt, rb, v, st)
		if e.Track && (key == "выгрузить" || key == "unload") && callsHas(st.R(vt), "\x00ts") {
			fc, isC := callsArg(v, 0, nil).(*base.Coll)
			gc, gotC := got.(*base.Coll)
			if isC && (fc.Kind == "struct" || fc.Kind == "fstruct") && gotC {
				// какие строки табличной части берёт код (Выгрузить с отбором) – в запись нажатия аналитика
				tsEn, _ := st.R(vt).P().Get("\x00ts")
				by := NewDict()
				for k, en := range st.R(fc).P().All() {
					if !strings.HasPrefix(k, "\x00") {
						by.Set(en.Name, e.ValueText(en.V, nil))
					}
				}
				e.pressLog("filters", NewDict("table", tsEn.V, "by", by,
					"rows", len(callsList(st.R(base.VtRows(gc, st)))), "of", len(callsList(rb))))
			}
		}
		return got
	}
	if key == "скопироватьколонки" || key == "copycolumns" ||
		base.Ext && (key == "выгрузитьколонки" || key == "unloadcolumns") && callsHas(st.R(vt), "\x00ts") {
		// (base.Ext) ТабличнаяЧасть.ВыгрузитьКолонки(Колонки) – пустая таблица значений с её колонками, как
		// СкопироватьКолонки у таблицы значений: у порта – неизвестно, и ERP, собрав табличную часть заново
		// (Товары.Загрузить(ИтоговаяТЧ) таможенной декларации на импорт), получала неполные строки
		var spec base.Value
		if s, ok := x0.(string); ok {
			spec = s
		}
		cols := e.VtCols(vt, spec, st)
		if cols == nil {
			return e.Rt().Vt(nil)
		}
		var out []base.Value
		for _, c := range callsList(callsColsOf(vt, st)) {
			if callsColIn(c, cols, false, st) {
				out = append(out, e.Deep(c, st, nil))
			}
		}
		return vtSrc(vt, e.Rt().Vt(out), st)
	}
	if key == "сортировать" || key == "sort" {
		e.VtSort(vt, rows, rb, x0, st)
		return nil
	}
	if key == "свернуть" || key == "groupby" {
		e.VtGroup(vt, rows, rb, v, st)
		return nil
	}
	if key == "загрузитьколонку" || key == "loadcolumn" {
		// ЗагрузитьКолонку(Массив, Колонка): значения массива по порядку строк – в одну колонку, остальные колонки
		// строк те же (ERP: ИдентификаторСтрокиВТ у выгрузки строк в пакетной обработке табличной части – иначе
		// «Отменено» строки неизвестно, и с ним «Все строки отменены» и проверки при проведении); массив или строки
		// неизвестны, размер не совпал – неизвестна только эта колонка; колонка неизвестна – как раньше
		spec := callsArg(v, 1, base.U)
		var name base.Value
		if s, ok := spec.(string); ok {
			name = s
		} else if _, ok := spec.(*base.Coll); ok {
			name = base.Prop(spec, "имя", base.U, st)
		}
		var col []string
		if s, ok := name.(string); ok && !strings.Contains(s, ",") {
			col = e.VtCols(vt, s, st)
		}
		if len(col) == 1 {
			var vals []base.Value
			if xa, ok := x0.(*base.Coll); ok && (xa.Kind == "array" || xa.Kind == "farray") {
				ab := st.R(xa)
				if ab.Partial == 0 && unsureRows == 0 && len(callsList(ab)) == len(rd) {
					vals = callsRowsCopy(ab)
					if vals == nil {
						vals = []base.Value{}
					}
				}
			}
			for i, r := range callsRowsCopy(rb) {
				var x base.Value = base.U
				if vals != nil {
					x = e.Deep(vals[i], st, nil)
				}
				e.SetPprop(callsRow(r, "kind"), col[0], py.Strip(name.(string)), x, st)
			}
			return nil
		}
	}
	if key == "заполнитьзначения" || key == "fillvalues" {
		var spec base.Value
		if s, ok := callsArg(v, 1, nil).(string); ok {
			spec = s
		}
		cols := e.VtCols(vt, spec, st)
		for _, r := range callsRowsCopy(rb) {
			if cols == nil {
				e.HavocColl(callsRow(r, "uid"), NewSet[int64](), st)
				continue
			}
			for _, c := range cols {
				e.SetPprop(callsRow(r, "kind"), c, c, x0, st)
			}
		}
		return nil
	}
	if !base.RowsChange[key] {
		// метод, который строки не меняет (Метаданные(), ВыгрузитьКолонки(), Итог без имени колонки), – результат
		// неизвестен, строки те же (ERP: ДанныеПоЧастямПути при неизвестном типе данных зовёт у табличной части
		// Метаданные() – «Отменено» строк «Товары» становилось неизвестным, и с ним «Все строки отменены»)
		return base.U
	}
	for _, r := range callsRowsCopy(rb) { // ЗагрузитьКолонку (колонка неизвестна), Загрузить ... – значения неизвестны
		e.HavocColl(callsRow(r, "uid"), NewSet[int64](), st)
	}
	return nil
}

// VtCols – vt_cols: Колонки таблицы значений: из строки «Имя1, Имя2» (которых нет – неизвестно) или все → [имя в нижнем
// регистре] | None.
// nil – None (колонки неизвестны); пустой список – не nil.
func (e *Engine) VtCols(vt *base.Coll, spec base.Value, st *base.State) []string {
	cols := callsList(callsColsOf(vt, st))
	have := []string{}
	for _, c := range cols {
		if n, ok := base.Prop(c, "имя", base.U, st).(string); ok {
			have = append(have, py.Lower(n))
		}
	}
	s, ok := spec.(string)
	if spec == nil || !ok {
		if len(have) == len(cols) {
			return have
		}
		return nil // имя колонки неизвестно – колонки неизвестны
	}
	want := []string{}
	for _, x := range strings.Split(s, ",") {
		if w := py.Strip(x); w != "" {
			want = append(want, py.Lower(w))
		}
	}
	for _, x := range want {
		if !callsStrIn(have, x) {
			return nil
		}
	}
	return want
}

// VtMatch – vt_match: Строки, у которых условия выполнены (any_col – значение хоть в одной колонке, иначе все колонки
// равны) → (строки точно, строки «может быть» – условие не решается или сама строка «может быть», есть ли неизвестные
// строки).
// partial – rb.partial как есть (и MB).
func (e *Engine) VtMatch(rb *base.Body, conds []ColCond, anyCol bool, st *base.State, first bool) (found, maybe []base.Value, partial int8) {
	for _, r := range callsRowsCopy(rb) {
		res := make([]base.Value, len(conds))
		for i, c := range conds {
			res[i] = e.Rt().Eq1C(e.Member(r, c.Col, c.Col, st), c.V)
		}
		var ok base.Value
		if anyCol {
			ok = callsAnyAll(res, true, false)
		} else {
			ok = callsAnyAll(res, false, true)
		}
		if ok == true && !base.VtMaybe(r, st) {
			found = append(found, r)
			if first && rb.Partial == 0 {
				break
			}
		} else if ok != false {
			maybe = append(maybe, r)
		}
	}
	return found, maybe, rb.Partial
}

// VtSort – vt_sort: Сортировать("Колонка1 Убыв, Колонка2"): устойчиво по известным значениям одного вида (числа, строки
// без учёта регистра, даты, булево); у неполной таблицы упорядочиваются известные строки (неизвестные – как у неполного
// списка, сверх известных). Ключ неизвестен – порядок строк не меняется (состав строк известен, порядок –
// приблизительно, как было до правила).
func (e *Engine) VtSort(vt, rows *base.Coll, rb *base.Body, spec base.Value, st *base.State) {
	type sortKey struct {
		col  string
		desc bool
	}
	s, ok := spec.(string)
	if !ok {
		return // [None]: ключ не задан
	}
	var keys []sortKey
	for _, part := range strings.Split(s, ",") {
		if py.Strip(part) == "" {
			return
		}
		w := strings.FieldsFunc(part, py.IsSpace)
		desc := false
		if len(w) > 1 {
			d := py.Lower(w[1])
			desc = d == "убыв" || d == "desc"
		}
		keys = append(keys, sortKey{py.Lower(w[0]), desc})
	}
	order := callsRowsCopy(rb)
	for ki := len(keys) - 1; ki >= 0; ki-- {
		col, desc := keys[ki].col, keys[ki].desc
		vals := make([]base.Value, len(order))
		kinds := map[string]bool{}
		kind := ""
		for i, r := range order {
			vals[i] = e.Member(r, col, col, st)
			kind = base.Kind(vals[i])
			kinds[kind] = true
		}
		if len(kinds) > 1 {
			return
		}
		if len(kinds) == 1 {
			switch kind {
			case "num", "str", "Date", "bool", "undef":
			default:
				return
			}
		}
		for _, x := range vals {
			if _, ok := x.(*base.Some); ok {
				return // заполнено неизвестным значением (Some): ключ неизвестен
			}
		}
		less := func(a, b base.Value) bool {
			switch kind {
			case "str":
				return py.Lower(a.(string)) < py.Lower(b.(string))
			case "Date":
				return a.(*base.Date).S < b.(*base.Date).S
			case "undef":
				return false
			}
			return base.Lt(a, b)
		}
		idx := make([]int, len(order))
		for i := range idx {
			idx[i] = i
		}
		sort.SliceStable(idx, func(i, j int) bool { // устойчиво; reverse – тоже устойчиво
			if desc {
				return less(vals[idx[j]], vals[idx[i]])
			}
			return less(vals[idx[i]], vals[idx[j]])
		})
		next := make([]base.Value, len(order))
		for i, j := range idx {
			next[i] = order[j]
		}
		order = next
	}
	b := st.W(rows)
	if b.Partial == base.MB && b.Mk.Len() > 0 {
		// строки «может быть» – те же строки на новых местах
		d := callsList(b)
		mb := map[base.Value]bool{}
		for _, i := range b.Mk.Values() {
			if n := base.IntIdx(i); n < len(d) {
				mb[d[n]] = true
			}
		}
		var mk []base.Value
		for i, r := range order {
			if mb[r] {
				mk = append(mk, int64(i))
			}
		}
		if len(mk) > 0 {
			b.Mk, b.Partial = base.NewKeySet(mk...), base.MB
		} else {
			b.Mk, b.Partial = nil, 0
		}
	}
	b.D = &base.List{V: order}
}

// Deep – deep: Копия значения с новыми коллекциями (Скопировать, РеквизитФормыВЗначение): вложенные – тоже копии, общие
// ссылки внутри остаются общими; общий объект (Coll.g) не копируется.
// memo nil – None (заводит сам).
func (e *Engine) Deep(v base.Value, st *base.State, memo map[int64]*base.Coll) base.Value {
	if memo == nil {
		memo = map[int64]*base.Coll{}
	}
	if kv, ok := v.(*base.KV); ok {
		return &base.KV{Key: e.Deep(kv.Key, st, memo), Value: e.Deep(kv.Value, st, memo)}
	}
	x, ok := v.(*base.Coll)
	if !ok || x.G {
		return v
	}
	if c, ok := memo[x.UID]; ok {
		return c
	}
	b := st.R(x)
	c := e.Rt().NewColl(x.Kind, nil, b.Partial, false)
	memo[x.UID] = c
	cb := c.B
	cb.SL, cb.Mk, cb.Mv = b.SL, b.Mk, b.Mv
	switch d := b.D.(type) {
	case *base.List:
		out := make([]base.Value, len(d.V))
		for i, y := range d.V {
			out[i] = e.Deep(y, st, memo)
		}
		cb.D = &base.List{V: out}
	case *base.VMap:
		m := base.NewVMap()
		for i, k := range d.Keys() {
			m.Set(k, e.Deep(d.Values()[i], st, memo))
		}
		cb.D = m
		cb.Mk = e.deepMk(b.Mk, st, memo, false)
	case *base.Props:
		p := base.NewProps()
		for k, en := range d.All() {
			p.Set(k, base.Entry{Name: en.Name, V: e.Deep(en.V, st, memo), Implicit: en.Implicit})
		}
		cb.D = p
		cb.Mk = e.deepMk(b.Mk, st, memo, true)
	}
	return c
}

// deepMk – копия ключей «может быть» тела по ключам (Deep): элементы – копии (entry – у структуры, иначе значение);
// nil – None.
func (e *Engine) deepMk(mk *base.KeySet, st *base.State, memo map[int64]*base.Coll, entry bool) *base.KeySet {
	if mk == nil {
		return nil
	}
	if !mk.IsDict() {
		py.Throw("AttributeError", "'frozenset' object has no attribute 'items'")
	}
	out := base.NewKeyDict()
	els := mk.Elems()
	for i, k := range mk.Values() {
		if entry {
			en := els[i].(base.Entry)
			out.Put(k, base.Entry{Name: en.Name, V: e.Deep(en.V, st, memo), Implicit: en.Implicit})
		} else {
			out.Put(k, e.Deep(els[i], st, memo))
		}
	}
	return out
}

// ---------- фоновые задания (пример мастера) ----------

// bgJobsMethod – bg_jobs_method: ФоновыеЗадания в примере мастера, пока аналитик нажимает команды формы (press:
// обработка исполняется до конца). Пример исполняется одним процессом, как файловая база (строка соединения – File=):
// задание исполняется сразу при Выполнить и к первой проверке уже завершено (bgRun). Найти по идентификатору,
// ПолучитьФоновыеЗадания(Отбор), ОжидатьЗавершения – по заданиям, запущенным в прогоне: других в базе примера нет. При
// открытии формы и вне примера – неизвестно, как раньше (задания открытия – вторичные данные формы).
func (e *Engine) bgJobsMethod(key string, a []bsl.Expr, st *base.State) base.Value {
	if !(e.Track && e.Pressing) {
		return e.UnknownCall(a, st, nil, nil)
	}
	v := e.Args(a, st)
	var jobs []base.Value
	if box, ok := st.Mod.Get("\x00jobs"); ok {
		if c, ok := box.(*base.Coll); ok {
			jobs = append(jobs, stmtIterD(st.R(c))...)
		}
	}
	rt := e.Rt()
	switch key {
	case "выполнить", "execute":
		return e.bgRun(v, st)
	case "найтипоуникальномуидентификатору", "findbyuuid":
		x := callsArg(v, 0, base.U)
		if _, ok := x.(*base.Uid); !ok {
			return base.U
		}
		for _, j := range jobs {
			if rt.Eq1C(base.Prop(j, "уникальныйидентификатор", nil, st), x) == true {
				return j
			}
		}
		return nil
	case "получитьфоновыезадания", "getbackgroundjobs":
		flt := callsArg(v, 0, nil)
		type cond struct {
			k string
			x base.Value
		}
		var conds []cond
		fc, isColl := flt.(*base.Coll)
		switch {
		case isColl && (fc.Kind == "struct" || fc.Kind == "fstruct"):
			conds = []cond{}
			for k, en := range st.R(fc).P().All() {
				if !en.Implicit {
					conds = append(conds, cond{k, en.V})
				}
			}
		case flt == nil:
			conds = []cond{}
		}
		if conds == nil || isColl && st.R(fc).Partial != 0 {
			return base.U
		}
		hits := []base.Value{}
		for _, j := range jobs {
			all := true
			for _, c := range conds {
				r := rt.Eq1C(base.Prop(j, c.k, nil, st), c.x)
				if r != true && r != false {
					return base.U
				}
				all = all && r == true
			}
			if all {
				hits = append(hits, j)
			}
		}
		return rt.NewColl("array", &base.List{V: hits}, 0, false)
	case "ожидатьзавершения", "waitforcompletion", "ожидатьзавершениявыполнения", "waitforexecutioncompletion":
		if c, ok := callsArg(v, 0, nil).(*base.Coll); ok && (c.Kind == "array" || c.Kind == "farray") {
			return c
		}
		return nil
	}
	return base.U
}

// bgRun – bg_run: ФоновыеЗадания.Выполнить(ИмяМетода, Параметры, Ключ, Наименование) в примере мастера: экспортный
// метод общего модуля «Модуль.Метод» исполняется сразу – на копиях параметров (задание – отдельный сеанс: параметры ему
// передаются значениями, назад не возвращаются; результат он кладёт во временное хранилище и в базу), своим бюджетом
// верхнего уровня, работа – не на счёт вызывающего. → ФоновоеЗадание: «Завершено», а если все пути метода оборвались
// исключением – «ЗавершеноАварийно» (ошибка неизвестна: исключения не моделируются). Метода нет, параметры неизвестны –
// неизвестно.
func (e *Engine) bgRun(v []base.Value, st *base.State) base.Value {
	rt := e.Rt()
	method := callsArg(v, 0, base.U)
	ms, isStr := method.(string)
	mod, proc := "", ""
	if isStr {
		mod, proc, _ = strings.Cut(ms, ".")
	}
	var ctx *base.ModuleCtx
	if mod != "" && proc != "" && !strings.Contains(proc, ".") {
		ctx = e.Module("common", "", mod)
	}
	if ctx == nil || !ctx.Has(py.Lower(proc), true) {
		return base.U
	}
	args := callsArg(v, 1, nil)
	var vals []base.Value
	if c, ok := args.(*base.Coll); ok && (c.Kind == "array" || c.Kind == "farray") && st.R(c).Partial == 0 {
		vals = []base.Value{}
		for _, x := range stmtIterD(st.R(c)) {
			if _, ok := x.(*base.Coll); ok {
				x = e.Deep(x, st, nil)
			}
			vals = append(vals, x)
		}
	} else if args == nil {
		vals = []base.Value{}
	} else {
		return base.U
	}
	strArg := func(i int) string {
		s, _ := callsArg(v, i, nil).(string)
		return s
	}
	job := e.bgJob(method, strArg(2), strArg(3), nil)
	bx, _ := st.Mod.Get("\x00jobs")
	box, ok := bx.(*base.Coll)
	if !ok {
		box = rt.Empty("array")
		st.Put(st.Mod, "\x00jobs", box)
	}
	l := st.W(box).L()
	l.V = append(l.V, job)
	depth, msgs, w0 := e.Depth, e.Messages, e.Work()
	saved := e.bgNow
	e.bgNow, e.raisedAt = job, OptInt{}
	// база примера «живая» (история, проведение): задание 1С исполняет до конца – бюджеты как у истории базы
	// (×BaseBudgetX), вызовы внутри – с остатком (FullDepth), вне бюджета вдвое – откат вызова, а не повтор исполнения
	// формы; работа – не в счёт сценария
	live := e.Track && e.BaseLive()
	budgets, fork := e.Budgets, e.NestedFork
	if live {
		nb := make([]int, len(budgets))
		for i, b := range budgets {
			nb[i] = b * base.BaseBudgetX
		}
		e.Budgets = nb
		e.FullDepth++
		e.NestedFork = true
	}
	func() {
		defer func() {
			e.bgNow = saved
			if live {
				e.Budgets, e.NestedFork = budgets, fork
				e.FullDepth--
				e.Steps -= max(0, e.Work()-w0)
			}
		}()
		e.Foreign(ctx, py.Lower(proc), make([]bsl.Expr, len(vals)), st, vals, 0)
	}()
	if e.BudgetEnd.Ok {
		spent := e.Work() - w0
		e.BudgetEnd, e.BudgetHard = SomeInt(e.BudgetEnd.V+spent), SomeInt(e.BudgetHard.V+spent)
	}
	failed := e.raisedAt.Ok && e.raisedAt.V == depth
	d := st.W(job).P()
	state := "завершено"
	if failed {
		state = "завершеноаварийно"
	}
	d.Set("состояние", base.E("Состояние", &base.SysVal{Enum: "состояниефоновогозадания", Name: state}))
	if failed {
		d.Set("информацияобошибке", base.E("ИнформацияОбОшибке", base.U))
	}
	d.Set("\x00msgs", base.H(e.Messages > msgs))
	if e.Trace != nil {
		what := "завершено"
		if failed {
			what = "все пути оборвались исключением"
		}
		e.Trace.Note("фоновое задание «" + ms + "» исполнено сразу: " + what)
	}
	return job
}

// constNames – имена констант набора КонстантыНабор (скрытое «\x00names»): указатель – тот же набор у копий тела.
type constNames struct{ names []string }

// constSet – const_set: Константы.СоздатьНабор(Имена) – КонстантыНабор: свойства – константы из строки имён через
// запятую (без имён – все константы: состав неизвестен), значения – пустые по типу константы (sample["const_types"]),
// пока набор не прочитан (Прочитать – constsetMethod). Имена неизвестны – неизвестно.
func (e *Engine) constSet(v []base.Value, a []bsl.Expr, st *base.State) base.Value {
	var names base.Value
	if len(v) > 0 {
		names = v[0]
	}
	ns, ok := names.(string)
	if !ok {
		return e.UnknownCall(a, st, v, nil)
	}
	types := e.journalConstTypes()
	var props []base.NV
	cn := &constNames{}
	for _, n := range strings.Split(ns, ",") {
		if n = py.Strip(n); n == "" {
			continue
		}
		var td []string
		if types != nil {
			td = types(n)
		}
		var x base.Value = base.U
		if len(td) > 0 {
			x = base.EmptyValue(td)
		}
		props = append(props, base.NV{N: n, V: x})
		cn.names = append(cn.names, n)
	}
	o := e.Rt().Pobj("constset", props, false)
	o.B.P().Set("\x00names", base.H(cn))
	return o
}

// constsetMethod – constset_method: КонстантыНабор: Прочитать() – значения констант набора, как
// Константы.Имя.Получить() (Const); Записать() – каждая, как Константы.Имя.Установить() (база примера – constWrite;
// вне её – неизвестно).
func (e *Engine) constsetMethod(c *base.Coll, key string, st *base.State) base.Value {
	var names []string
	if x, ok := st.R(c).P().Get1("\x00names"); ok {
		if cn, ok := x.(*constNames); ok {
			names = cn.names
		}
	}
	if key == "прочитать" || key == "read" {
		b := st.W(c).P()
		for _, n := range names {
			b.Set(py.Lower(n), base.E(n, e.Const(n)))
		}
		return nil
	}
	if (key == "записать" || key == "write") && e.BaseLive() {
		for _, n := range names {
			e.constWrite(n, base.Prop(c, py.Lower(n), base.U, st), st)
		}
		return nil
	}
	return base.U
}

// bgJob – bg_job: ФоновоеЗадание примера: активно; sched – РегламентноеЗадание, которое его запустило (история базы:
// historyJob), иначе Неопределено.
func (e *Engine) bgJob(method base.Value, key, title string, sched base.Value) *base.Coll {
	rt := e.Rt()
	uid := &base.Uid{V: "#" + strconv.FormatInt(rt.NextUID(), 10)}
	return rt.Pobj("bgjob", []base.NV{{N: "УникальныйИдентификатор", V: uid}, {N: "Ключ", V: key},
		{N: "Наименование", V: title}, {N: "ИмяМетода", V: method},
		{N: "Состояние", V: &base.SysVal{Enum: "состояниефоновогозадания", Name: "активно"}},
		{N: "ИнформацияОбОшибке", V: nil}, {N: "Начало", V: base.U}, {N: "Конец", V: base.U}, {N: "Расположение", V: ""},
		{N: "РегламентноеЗадание", V: sched}}, false)
}

// bgjobMethod – bgjob_method: методы ФоновогоЗадания примера (bgRun – уже завершено): ОжидатьЗавершенияВыполнения –
// само задание, ОжидатьЗавершения и Отменить – ничего не меняют; ПолучитьСообщенияПользователю – пусто, если задание не
// сообщало, иначе неизвестно, какие.
func (e *Engine) bgjobMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	switch key {
	case "ожидатьзавершениявыполнения", "waitforexecutioncompletion":
		return c
	case "ожидатьзавершения", "waitforcompletion", "отменить", "cancel":
		return nil
	case "получитьсообщенияпользователю", "getusermessages":
		sent := true
		if en, ok := st.R(c).P().Get("\x00msgs"); ok {
			sent = stmtTruthy(en.V)
		}
		return e.Rt().NewColl("farray", &base.List{V: []base.Value{}}, base.Bool8(sent), false)
	}
	return base.U
}
