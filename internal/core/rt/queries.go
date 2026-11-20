// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/rt/queries.py
package rt

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// queriesState – поля раздела queries, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type queriesState struct {
	qTemps       *py.Dict[string, dcs.Cols] // q_temps: временные таблицы пакетов примера (колонки); nil – не заведён
	qLost        *Set[string]               // q_lost: временные таблицы, строки которых неизвестны (M2)
	qSt          *base.State                // q_st: состояние исполнения запроса по строкам (q_attr – данные пути)
	qAssumedRefs map[*base.Ref]bool         // q_assumed_refs: ссылки объектов «пустой базы» (по тождеству)
	qAssumed     map[Key2]*qAssumedObj      // _assumed_objs: объекты «пустой базы» по (вид, имя)
	qPredefFills map[[3]string]qPredefFill  // predef_fills: начальное заполнение предопределённых (вид, имя, элемент)
	qUniq        int                        // Go: счётчик ключей записей с неизвестным значением (не откатывается)
	qGset        *[]base.Tuple              // q_gset: группирующий набор текущей строки части (ГРУППИРУЮЩИЕ НАБОРЫ); nil – None
	qAutonum     *int64                     // q_autonum: АВТОНОМЕРЗАПИСИ() части – последний выданный номер; nil – None
	qFunnel      *qFunnel                   // q_funnel: воронка «Сформировать» (dcsCompose); nil – None
	// qCaseLog – q_case_log: нажатия аналитика – ветви ВЫБОР по строкам исполняемого запроса: узел (id – адрес
	// первого элемента кортежа) → [строк по ветвям..., ИНАЧЕ, неизвестно]; nil – None
	qCaseLog map[*base.Value][]int
	// QExtDecl – q_ext_decl: поля отбора по запросам пакета (динамический список, dynlist_rows) вместо полей
	// расширения {...}; nil – None
	QExtDecl *[][]*py.Dict[string, string]
	// QPlanRows – q_plan_rows: какие запросы последнего пакета – по известным строкам; nil – None
	QPlanRows []bool
	qTsrc     *py.Dict[string, *QSrcInfo] // q_tsrc: временные таблицы сеанса по имени → источник (provenance); nil – нет
	// qTouched – q_touched: колонки таблиц значений, которые код поставил сам после запроса: uid таблицы → колонка →
	// {"at", "line"}; nil – нет
	qTouched     map[int64]*py.Dict[string, *Dict]
	predefConsts map[Key2][]qPredefConst // _predef_consts: постоянные начального заполнения предопределённых
}

// qIsolate – доля раздела в base_isolate: изменяемые данные раздела – копии на время кода создания базы; функция
// возвращает их как было (счётчик qUniq – нет: ключи, выданные в изоляции, не повторяются).
func (e *Engine) qIsolate() func() {
	saved := e.queriesState
	if saved.qTemps != nil {
		e.qTemps = saved.qTemps.Copy()
	}
	if saved.qLost != nil {
		e.qLost = saved.qLost.Copy()
	}
	if saved.qAssumedRefs != nil {
		e.qAssumedRefs = maps.Clone(saved.qAssumedRefs)
	}
	if saved.qAssumed != nil {
		e.qAssumed = maps.Clone(saved.qAssumed)
	}
	if saved.qPredefFills != nil {
		e.qPredefFills = maps.Clone(saved.qPredefFills)
	}
	if saved.qCaseLog != nil {
		e.qCaseLog = make(map[*base.Value][]int, len(saved.qCaseLog))
		for k, v := range saved.qCaseLog {
			e.qCaseLog[k] = slices.Clone(v)
		}
	}
	if saved.qTsrc != nil {
		e.qTsrc = saved.qTsrc.Copy()
	}
	if saved.qTouched != nil {
		e.qTouched = make(map[int64]*py.Dict[string, *Dict], len(saved.qTouched))
		for k, v := range saved.qTouched {
			e.qTouched[k] = v.Copy()
		}
	}
	if saved.predefConsts != nil {
		e.predefConsts = maps.Clone(saved.predefConsts)
	}
	return func() {
		uniq := e.qUniq
		e.queriesState = saved
		e.qUniq = uniq
	}
}

// QParams – q_params: Параметры запроса: УстановитьПараметр и Параметры.Вставить → {имя в нижнем регистре: значение}.
func (e *Engine) QParams(c *base.Coll, st *base.State) *py.Dict[string, base.Value] {
	d := st.R(c).P()
	out := py.NewDict[string, base.Value]()
	for k, x := range d.All() {
		if strings.HasPrefix(k, "\x00p:") {
			out.Set(k[3:], x.V)
		}
	}
	en, _ := d.Get("параметры")
	if pc, ok := en.V.(*base.Coll); ok {
		if p := st.R(pc).P(); p != nil {
			if p.Has("\x00qparams") {
				// Запрос.Параметры (q_params_coll): в ней всё, что поставил код, и то, что он в ней поменял
				out = py.NewDict[string, base.Value]()
				for k, x := range p.All() {
					if !x.Implicit {
						out.Set(k, x.V)
					}
				}
				return out
			}
			for k, x := range p.All() {
				if !x.Implicit && !out.Has(k) {
					out.Set(k, x.V)
				}
			}
		}
	}
	return out
}

// QParamsColl – q_params_coll: Запрос.Параметры, как у платформы (MECH platform): структура параметров запроса – всё,
// что код поставил (УстановитьПараметр до и после обращения, Параметры.Вставить): обход – КлючИЗначение (ключ – имя,
// как его поставили), Свойство и Количество – по ним.
func (e *Engine) QParamsColl(c *base.Coll, st *base.State) base.Value {
	d := st.R(c).P()
	en, has := d.Get("параметры")
	if pc, ok := en.V.(*base.Coll); ok {
		if p := st.R(pc).P(); p != nil && p.Has("\x00qparams") {
			return pc
		}
	}
	e.Rt().Tok = st.Tok
	props := base.NewProps()
	for k, x := range d.All() {
		if strings.HasPrefix(k, "\x00p:") {
			name := x.Name
			if name == "" {
				name = k[3:]
			}
			props.Set(k[3:], base.E(name, x.V))
		}
	}
	pc := e.Rt().NewColl("struct", props, 0, false)
	if old, ok := en.V.(*base.Coll); has && ok && old.Kind == "?" {
		if p := st.R(old).P(); p != nil {
			for k, x := range p.All() {
				if !x.Implicit && !strings.HasPrefix(k, "\x00") {
					props.Set(k, x)
				}
			}
		}
	}
	props.Set("\x00qparams", base.Entry{Name: "", V: true, Implicit: true})
	st.W(c).P().Set("параметры", base.Entry{Name: "Параметры", V: pc, Implicit: true})
	return pc
}

// QParamsPut – q_params_put: УстановитьПараметр после обращения к Запрос.Параметры: и в её структуру (q_params_coll).
func (e *Engine) QParamsPut(c *base.Coll, name string, v base.Value, st *base.State) {
	en, _ := st.R(c).P().Get("параметры")
	if pc, ok := en.V.(*base.Coll); ok {
		if p := st.R(pc).P(); p != nil && p.Has("\x00qparams") {
			st.W(pc).P().Set(py.Lower(name), base.E(name, v))
		}
	}
}

// QExec – q_exec: Запрос в режиме примерных данных: Выполнить – результат последнего запроса пакета, ВыполнитьПакет –
// массив результатов по запросам пакета (у ПОМЕСТИТЬ – одна запись «Количество», у УНИЧТОЖИТЬ – пустой).
// nil – None (как без режима).
func (e *Engine) QExec(c *base.Coll, key string, st *base.State) base.Value {
	return e.qExec(c, key, st)
}

// QBatch – q_batch: ВыполнитьПакет без примерных записей: результатов столько, сколько запросов в тексте пакета, – это
// платформа знает без базы.
// nil – None.
func (e *Engine) QBatch(c *base.Coll, key string, st *base.State) base.Value {
	return e.qBatch(c, key, st)
}

// QByRows – q_by_rows: Выполнить и ВыполнитьПакет вне примера мастера: пакет, каждый запрос которого читает только
// известные строки, исполняется по строкам, как его исполнит платформа (q_rows_known, q_rows_exec): источники –
// таблица-параметр с известными строками (выгрузка табличной части нового объекта – без строк, ...
// nil – None.
func (e *Engine) QByRows(c *base.Coll, key string, st *base.State) base.Value {
	return e.qByRows(c, key, st)
}

// QUnwritten – q_unwritten: Выполнить запроса с отбором по ссылке незаписанного объекта формы (Ref.new) или объекта,
// впервые записанного в этом прогоне (Ref.born) → результат | None (как без правила). - Незаписанный: ссылку новый
// объект получает при записи – до неё записей регистров и таблиц базы по его ссылке нет: ...
// nil – None.
func (e *Engine) QUnwritten(c *base.Coll, st *base.State) base.Value {
	params := e.QParams(c, st)
	refs := py.NewDict[string, base.Value]()
	for k, v := range params.All() {
		if r, ok := v.(*base.Ref); ok && (r.New || r.Born) {
			refs.Set(k, v)
		}
	}
	for k, x := range st.R(c).P().All() {
		if strings.HasPrefix(k, "\x00new:") {
			refs.Set(k[5:], x.V)
		}
	}
	// «Поле В (&П)»: в массиве только ссылки незаписанных объектов – как «Поле = &П» (ERP ОбъектыРасчетовСервер.
	// ПолучитьОбъектыРасчетовПоСсылкам: объект расчетов нового заказа в ПередЗаписью ещё не создан)
	arrs := map[string]bool{}
	for k, v := range params.All() {
		a, ok := v.(*base.Coll)
		if refs.Has(k) || !ok || a.Kind != "array" {
			continue
		}
		sure, unsure := e.Iterate(a, st)
		if len(sure) > 0 && !unsure && !slices.ContainsFunc(sure, func(x base.Value) bool {
			r, ok := x.(*base.Ref)
			return !ok || !r.New
		}) {
			refs.Set(k, sure[0])
			arrs[k] = true
		}
	}
	if refs.Len() == 0 {
		return nil
	}
	e.Impure++ // ссылка, созданная прогоном: записи по ней – что записал прогон
	en, _ := st.R(c).P().Get("текст")
	text, ok := en.V.(string)
	if !ok {
		return nil
	}
	stmts := dcs.Statements(text)
	if len(stmts) == 0 || stmts[len(stmts)-1].Drop {
		return nil
	}
	last := stmts[len(stmts)-1].Text
	if qReInto.Search(dcs.Mask(last)) != nil {
		return nil
	}
	written := e.RegRows
	parts := dcs.SplitTop(last, qRxUnion)
	var recs []*py.Dict[string, base.Value]
	var sh *dcs.Shape
	for _, part := range parts {
		sh = dcs.ShapeOf(part, nil, false)
		srcs := sh.Sources
		hit := false
		cands := slices.Clone(sh.Eq)
		for _, x := range sh.In {
			if arrs[py.Lower(x[1])] {
				cands = append(cands, x)
			}
		}
		for _, ep := range cands {
			rv, ok := refs.Get(py.Lower(ep[1]))
			if !ok || rv == nil || arrs[py.Lower(ep[1])] && slices.Contains(sh.Eq, ep) {
				continue
			}
			bits := strings.Split(ep[0], ".")
			var s base.Tuple
			if len(bits) > 1 {
				s, _ = srcs.Get(py.Lower(bits[0]))
			} else if srcs.Len() == 1 {
				s = srcs.Values()[0]
			}
			if !(s != nil && s[0] == "meta") || written.Has(py.Lower(s[2].(string))) {
				continue
			}
			ref, isRef := rv.(*base.Ref)
			if !isRef {
				// параметр «\x00new:» после слияния путей – неизвестный (Python: ref.new у U – PYBUGS.md)
				py.Throw("AttributeError", "'"+base.PyTypeName(rv)+"' object has no attribute 'new'")
			}
			if base.Ext && ref.Born && e.Existing && e.extRows != nil && ref.Name != "" && ref.Name == e.extRows.own {
				// Born связывает перепроводимый документ с его данными в прогоне. В базе уже могут быть записи по ссылке.
				continue
			}
			if ref.New {
				hit = true
				break
			}
			if !strings.HasSuffix(s[1].(string), "Register") || e.RegWrites.Has(Key2{"*", "*"}) {
				continue // созданный в прогоне: правило – только для регистров, без тронутых движений
			}
			got, has := e.RegWrites.Get(Key2{s[1].(string), py.Lower(s[2].(string))})
			if has && got == nil {
				continue // записи регистра неизвестны (движения, прочитанный набор ...) – не по правилу
			}
			if got.Len() > 0 {
				var rows []*py.Dict[string, base.Value]
				ok := false
				if len(parts) == 1 {
					all := params.Copy()
					for k, v := range refs.All() {
						all.Set(k, v)
					}
					rows, ok = e.qBornRows(part, sh, got, all)
				}
				if !ok {
					continue
				}
				recs = rows
			}
			hit = true
			break
		}
		if !hit {
			return nil
		}
	}
	qt := dcs.NewQueryTypes(e.qMetaOf(), nil) // типы колонок – в примере
	got := qt.Batch(text, e.qTemps.Copy())
	cols := base.Tuple{}
	if len(got) > 0 {
		cols = qColsTuple(got[len(got)-1].Cols)
	}
	out := base.Tuple{}
	if len(recs) > 0 {
		exprs := map[string]string{}
		for _, it := range sh.Items {
			exprs[py.Lower(it[0])] = py.Lower(it[1])
		}
		alias := py.Lower(sh.Alias)
		for _, r := range recs {
			vals := base.Tuple{}
			for _, col := range cols {
				low := col.(base.Tuple)[0].(string)
				x := exprs[low]
				if x == "" {
					x = low
				}
				b := strings.Split(x, ".")
				if len(b) == 2 && b[0] == alias {
					v, ok := r.Get(b[1])
					if !ok {
						v = base.U
					}
					vals = append(vals, v)
				} else {
					vals = append(vals, base.U)
				}
			}
			out = append(out, base.Tuple{vals, nil})
		}
	}
	return e.Rt().NewColl("p:qres", base.PropsOf("\x00cols", base.H(cols), "\x00recs", base.H(out),
		"\x00totals", base.H(base.Tuple{})), 0, false)
}

// QRun – q_run: Пакет запросов в режиме примерных данных → [результат каждого запроса пакета] | None – запрос не про
// объекты примера (служебные данные программы: результат неизвестен, как без режима).
// nil – None.
func (e *Engine) QRun(text string, params *py.Dict[string, base.Value], st *base.State) []base.Value {
	return e.qRun(text, params, st)
}

// RefsReport – refs_report: Все записи примера к концу прогона – записи базы мастера ({тип ссылки: {имя:
// представление}}): сеанс формы владельца видит их, как лист (canvas._session_run → sample["whole"], q_whole).
func (e *Engine) RefsReport() *Dict {
	out := py.NewDict[string, any]()
	for _, k := range slices.Concat(e.RecInfo.Keys(), e.qRecPresKeys()) {
		d, _ := out.Get(k[0])
		if d == nil {
			d = py.NewDict[string, any]()
			out.Set(k[0], d)
		}
		d.(*Dict).SetDefault(k[1], e.qRecPres(k))
	}
	return out
}

// WholeReport – whole_report: Таблицы, прочитанные целиком (q_whole): записи примера по типу к концу прогона ({тип:
// {имя: представление}}) и сколько типов получили записи после чтения – прочитанное устарело (canvas повторяет прогон с
// ними).
func (e *Engine) WholeReport() (out *Dict, stale int) {
	out = py.NewDict[string, any]()
	for t, seen := range e.WholeReads.All() {
		names := e.wholeNames(t)
		out.Set(t, names)
		for n := range names.All() {
			if !seen.Has(n) {
				stale++
				break
			}
		}
	}
	return out, stale
}

// SetName – set_name: Наименование записи справочника, заданной мастером набором (records:), – представление элемента
// справочника в 1С; ссылка, пришедшая через данные (реквизит записи другого набора), своего представления не несёт.
// v Python – ссылка (тип, имя); "" – None.
func (e *Engine) SetName(typ, name string) string {
	var data any
	hasData := false
	if info, _ := e.RecInfo.Get(Key2{typ, name}); info != nil {
		data, hasData = info.Get("data")
		hasData = hasData && data != nil
	}
	if !hasData {
		pref, low, _ := strings.Cut(typ, ".")
		kind, ok := base.RefKind.Get(pref)
		var recs any
		if ok && kind != "" {
			if got, ok := e.RecData.Get(py.Lower(base.Get(base.RuKinds, kind, kind) + "." + low)); ok {
				recs = got
			}
		}
		for _, i := range strings.Split(strings.Split(name, "@")[0], ".") {
			lst, isList := recs.([]any)
			n, err := strconv.Atoi(i)
			if !isList || !py.IsDigitStr(i) || err != nil || n <= 0 || n > len(lst) {
				return ""
			}
			data = lst[n-1]
			recs = nil
			if d, ok := data.(*Dict); ok && d != nil {
				recs = dictGet(d, "kids")
			}
		}
	}
	d, ok := data.(*Dict)
	if !ok || d == nil {
		return ""
	}
	fields, _ := dictGet(d, "fields").(*Dict)
	if fields == nil {
		return ""
	}
	for k, x := range fields.All() {
		low := py.Lower(k)
		if xs, isStr := x.(string); isStr && (low == "наименование" || low == "description") && py.Strip(xs) != "" {
			return xs
		}
	}
	return ""
}

// QAttr – q_attr: Реквизит значения через точку в запросе: у пустой ссылки – NULL, у ссылки примера – реквизит примера
// (одна запись – одно значение, как её ни читай); у записи базы примера после создания – служебно (base – строка
// таблицы, все записи которой известны, base_attr); остальное – неизвестно.
func (e *Engine) QAttr(v base.Value, attr string, inBase bool) base.Value {
	if base.Ext && v == nil {
		// (base.Ext) реквизит Неопределено (пустое поле составного типа: ЗаказКлиента.Организация) – NULL, как у
		// платформы; порт – неизвестно, и условие ЕСТЬNULL(...) <> НЕОПРЕДЕЛЕНО делало неизвестным весь запрос
		return base.NULL
	}
	r, isRef := v.(*base.Ref)
	if isRef && r.Kind == "empty" {
		return base.NULL
	}
	if isRef && r.Kind != "enum" && e.BaseLive() && e.qNoAttr(r, attr) {
		return base.NULL // реквизита нет у объекта этого типа (поле составного типа) – NULL, как у платформы
	}
	if isRef && r.Kind == "sample" {
		var got base.Value = base.Missing
		if e.Track {
			got = e.QTsValue(r, attr, nil, nil) // табличная часть записи набора
		}
		if got != base.Missing {
			return got
		}
		return e.SampleAttr(r, py.Lower(attr), attr)
	}
	if isRef && (r.Kind == "base" || inBase && r.Kind == "predef") && e.Track {
		if got := e.BaseAttr(r, py.Lower(attr), true); got != base.Missing {
			return got
		}
	}
	if isRef && r.Kind == "predef" && e.Track {
		return e.predefAttr(r, py.Lower(attr))
	}
	if isRef && r.Kind == "filled" && !r.New && !r.Born && e.Assume {
		return e.assumedRefAttr(r, attr) // «пустая база»: объект по ссылке есть, реквизит – допущение
	}
	st := e.qSt
	if isRef && r.Born && e.Movements && st != nil && st.Obj != nil {
		if own, ok := st.Obj.Get("ссылка"); ok && own == base.Value(r) {
			// реквизит проводимого документа по его ссылке: в транзакции записи 1С читает записанное – данные прогона
			// (как строки его таблиц, mov_own_rows)
			low := base.Get(base.StdAlias, py.Lower(attr), py.Lower(attr))
			if x, ok := st.Obj.Get(low); ok {
				return x
			}
			return base.U
		}
	}
	return base.U
}

// QList – q_list: Значение параметра в «В (&П)»: элементы массива, значения списка, первая колонка таблицы значений;
// есть неизвестные элементы – ещё U.
func (e *Engine) QList(v base.Value, st *base.State) []base.Value {
	c, ok := v.(*base.Coll)
	if !ok {
		return []base.Value{v}
	}
	b := st.R(c)
	var vals []base.Value
	switch {
	case c.Kind == "array" || c.Kind == "farray":
		vals = append([]base.Value{}, b.L().V...)
	case c.Kind == "p:list:vl":
		for _, x := range b.L().V {
			vals = append(vals, base.Prop(x, "значение", base.U, st))
		}
	case c.Kind == "p:vt":
		got := e.qParamRows(v, st)
		if got == nil || len(got.Cols) == 0 {
			return []base.Value{base.U}
		}
		out := []base.Value{}
		for _, r := range got.Rows {
			out = append(out, qGet(r, got.Cols[0][0], nil))
		}
		return out
	default:
		return []base.Value{v}
	}
	if b.Partial != 0 {
		vals = append(vals, base.U)
	}
	return vals
}

// Relevant – relevant: Вызов работает с результатом примера: среди параметров (переменные и их свойства – без
// вычисления вызовов) – табличный документ, макет, область или объект примера (сам или в коллекции).
// vals не nil – evaluated=True (значения), иначе – выражения a без вычисления вызовов (peek).
func (e *Engine) Relevant(a []bsl.Expr, vals []base.Value, st *base.State) bool {
	if vals != nil {
		for _, v := range vals {
			if v != nil && e.sampleArg(v, st, 0, true) {
				return true
			}
		}
		return false
	}
	for _, x := range a {
		if v := e.peek(x, st); v != nil && e.sampleArg(v, st, 0, true) {
			return true
		}
	}
	return false
}

// Tainted – tainted: Значение – от объектов примера (ссылка из параметров открытия или обязательный реквизит, который
// заполнил пример) или коллекция с ним: запрос с таким параметром – про объекты примера.
func (e *Engine) Tainted(v base.Value, st *base.State, depth int) bool {
	switch x := v.(type) {
	case *base.Ref:
		// данные сценария; в примере мастера – и записи набора примера (структура по ссылке из данных сценария) и
		// значения, которые задали её записи (статья бюджетов в строке структуры); записи справочника, который
		// библиотека заполняет сама (ALWAYS_FILLED), – не данные примера
		if x.Kind != "sample" {
			return false
		}
		k := Key2{x.Type, x.Name}
		if e.Scenario.Has(k) {
			return true
		}
		if !e.Track {
			return false
		}
		if info, ok := e.RecInfo.Get(k); ok {
			if obj, _ := dictGet(info, "obj").(string); !base.AlwaysFilled.Has(obj) {
				return true
			}
		}
		return e.RecVals.Has(k)
	case *base.Coll:
		if depth < 3 && x.Kind != "?" {
			for _, y := range qCollVals(x, st) {
				if e.Tainted(y, st, depth+1) {
					return true
				}
			}
		}
	}
	return false
}

// RecSet – rec_set: Пример мастера: записи объекта kind.name владельца owner (ссылка примера | None) с идентичностью –
// путь «1», «1.2» (имя ссылки – путь, у владельца – «путь@объект.номер»), номер записи в наборе, родитель, владелец,
// данные записи.
// Набор – dict Python: "order" []*base.Ref, "kids" *py.Dict[string, []*base.Ref], "obj", "kind", "name", "owner",
// "suffix", "ref_type", "demand", "used" ...; тождество набора – указатель.
func (e *Engine) RecSet(kind, name string, owner base.Value) *Dict {
	return e.recSet(kind, name, owner)
}

// RecDemand – rec_demand: Пример мастера: запись набора по требованию кода (rs["demand"]) – код её ищет и не находит
// (запрос с условием по полю, Найти под строкой дерева из записей набора).
// nil – None.
func (e *Engine) RecDemand(rs *Dict, parent base.Value, fields *py.Dict[string, base.Value], why *Dict, pres base.Value) *base.Ref {
	return e.recDemand(rs, parent, fields, why, pres)
}

// DemandWhy – demand_why: Почему нужна запись по требованию: место в коде (процедура, где искали), поле = значение
// словами, запись-родитель или владелец словами.
func (e *Engine) DemandWhy(field string, value, under base.Value) *Dict {
	code := ""
	if n := len(e.Stack); n > 0 {
		if f := e.Stack[n-1]; f.Proc != nil && f.Ctx != nil {
			code = f.Ctx.Name + "." + f.Proc.Name
		}
	}
	u := ""
	if r, ok := under.(*base.Ref); ok {
		u, _ = r.Pres.(string)
	}
	return NewDict("code", code, "need", field+" = "+e.DemandTitle(value), "under", u)
}

// DemandTop – demand_top: Запись верхнего уровня, которую код искал и не нашёл (want – первые искомые значения, wanted
// – все искомые значения по полям).
func (e *Engine) DemandTop(rs *Dict, want *py.Dict[string, base.Value], wanted *py.Dict[string, []base.Value], why *Dict) []*base.Ref {
	return e.demandTop(rs, want, wanted, why)
}

// DemandTitle – demand_title: Значение словами для записи по требованию: перечисление – его представление (синоним),
// строка – как есть.
func (e *Engine) DemandTitle(v base.Value) string {
	return e.demandTitle(v)
}

// SetsReport – sets_report: Наборы записей примера, которые прочитал код (мастер: раздел записей объекта) → [{"obj":
// «Вид.Объект», "title": синоним, "hier": иерархический, "owner": представление владельца, "given": записи заданы
// мастером, "fields": [{"name", "title", "type"}] – поля записей, которые читает код, "ts": ...
func (e *Engine) SetsReport() []any {
	return e.setsReport()
}

// DemandReport – demand_report: Наборы, в которых есть записи по требованию кода (rec_demand и найденные прошлыми
// прогонами), – для следующего прогона сборки (sample["demand"], rec_set) → {«Вид.Объект»: [снимок записи –
// demand_snapshot]}.
func (e *Engine) DemandReport() *Dict {
	out := py.NewDict[string, any]()
	for _, rs := range e.RecSets.Values() {
		if e.demandFound(rs) {
			obj, _ := dictGet(rs, "obj").(string)
			if !out.Has(obj) {
				out.Set(obj, e.demandSnapshot(rs))
			}
		}
	}
	return out
}

// RecordAnswer – record_answer: Запись набора в формате ответа records: (без подчинённых): поля – заданные, что искал
// код (dem), что прочитал код (rd – чтения набора), наименование – представление записи; строки табличных частей –
// заданные и по требованию (dem_ts). dem, dem_ts – поверх (запись, которую правила форма: временное ...
// r, rd, dem, demTs nil – None.
func (e *Engine) RecordAnswer(r *base.Ref, rs *Dict, rd *Dict, dem *py.Dict[string, base.Value], demTs *Dict) *Dict {
	return e.recordAnswer(r, rs, rd, dem, demTs)
}

// RecAnswer – rec_answer: Значение поля записи → в формате ответа records: (перечисление и предопределённое – имя,
// пример – «№N», пустая ссылка – "", дата – ДД.ММ.ГГГГ).
func (e *Engine) RecAnswer(v base.Value) any {
	return e.recAnswer(v)
}

// RecDefault – rec_default: Значение поля записи набора примера, которое мастер не задал: первое из списка вариантов
// (перечисление – первое значение, ссылка – пример №1, булево – Ложь), без списка – по типу (строка – lorem ipsum,
// число, дата).
func (e *Engine) RecDefault(types []string, k int, key, title string, fact OptBool) base.Value {
	return e.recDefault(types, k, key, title, fact)
}

// RecValue – rec_value: Значение поля или колонки записи набора из данных мастера по типам: ссылка – «№N» (пример №N;
// у справочника, подчинённого объекту записи, – N-я запись у этого владельца, recOwned) или имя предопределённого
// элемента, «Вид.Имя №N» – N-я запись набора «Вид.Имя», как он задан (тип назван явно: и в составном поле, и без
// подчинения владельцу – единица измерения «шт» одна на все товары, а не своя у каждого), «Вид.Объект.Имя» –
// предопределённое значение любого типа (составной тип), остальное – как данные сценария (convert). mark – значение из
// записей примера: пример ссылки ... value – данные мастера (JSON).
func (e *Engine) RecValue(value any, types []string, key string, mark bool) base.Value {
	return e.recValue(value, types, key, mark, true)
}

// PredefTree – predef_tree: Предопределённые элементы объекта по порядку Predefined.xml – с группами и родителем:
// [{"name", "title", "folder", "parent"}]; не прочитаны – [].
func (e *Engine) PredefTree(kind, name string) []*Dict {
	return e.predefTree(kind, name)
}

// PredefFill – predef_fill: Предопределённый элемент из начального заполнения (соглашение БСП, INITIAL_FILL): процедура
// менеджера заполняет таблицу Элементы – строка на элемент, ключ – ИмяПредопределенныхДанных; 1С исполняет её при
// создании базы и записывает строки в элементы.
// nil – None.
func (e *Engine) PredefFill(kind, name, item string) *py.Dict[string, base.Value] {
	return e.predefFill(kind, name, item)
}

// QuietMark – quiet_mark: Пример мастера: начало чтений, которые мастеру не показываются (данные, которые 1С вычислила
// при создании базы: начальное заполнение) – что уже было в источниках, наборах и журнале.
func (e *Engine) QuietMark() *Quiet {
	return e.quietMark()
}

// QuietBack – quiet_back: Конец таких чтений: новые источники, наборы записей и записи журнала – убираются (значения
// остаются).
func (e *Engine) QuietBack(mark *Quiet) {
	e.quietBack(mark)
}

// PredefItems – predef_items: Предопределённые элементы объекта [(имя, наименование, типы)] (у вида характеристик –
// типы значения).
func (e *Engine) PredefItems(kind, name string) []source.Predef {
	return e.predefItems(kind, name)
}

// QTotalsTree – q_totals_tree: Записи результата с ИТОГИ ПО (spec – _q_totals_spec), как у платформы: группировки по
// порядку ПО – записи группировок с подчинёнными (группировки следующего уровня, у последнего – детальные записи в их
// порядке).
// spec – _q_totals_spec ("by", "aggs"); panic(&base.NotKnown{}) – группировки не по колонкам.
func (e *Engine) QTotalsTree(spec *Dict, cols, recs base.Tuple, order []QOrder) base.Tuple {
	return qTotalsTree(spec, cols, recs, order)
}

// Quiet – quiet_mark: что уже было в источниках, наборах и журнале до чтений, которые мастеру не показываются.
type Quiet struct {
	Src, SetReads *Set[string]
	RecSets       *Set[RecSetKey]
	LogLen        int
}

// qDirect – _q_direct: обход Прямой результата с ИТОГИ – записи группировок и детальные подряд, каждая за своей
// группировкой. nodes – ((значения, подчинённые | None), ...).
func qDirect(nodes base.Tuple) base.Tuple {
	out := base.Tuple{}
	for _, n := range nodes {
		p := n.(base.Tuple)
		out = append(out, base.Tuple{p[0], p[1]})
		if kids, ok := p[1].(base.Tuple); ok && len(kids) > 0 {
			out = append(out, qDirect(kids)...)
		}
	}
	return out
}

// регулярные выражения раздела (re.I, если не сказано иначе)
var (
	qReInto      = pyre.MustCompile(`\b(?:ПОМЕСТИТЬ|INTO)\b`, pyre.I)
	qReBornNo    = pyre.MustCompile(`\b(?:СОЕДИНЕНИЕ|JOIN|СГРУППИРОВАТЬ|GROUP\s+BY|ИТОГИ|TOTALS|ИМЕЮЩИЕ|HAVING)\b`, pyre.I)
	qReBornWhere = pyre.MustCompile(`\b(?:ГДЕ|WHERE)\b(.*?)(?=\b(?:УПОРЯДОЧИТЬ|ORDER|$))`, pyre.I|pyre.S)
	qReAnd       = pyre.MustCompile(`\b(?:И|AND)\b`, pyre.I)
	qReBornEq    = pyre.MustCompile(`\s*(\w+)\.(\w+)\s*=\s*&(\w+)\s*`, 0)
	qReOrder     = pyre.MustCompile(`\b(?:УПОРЯДОЧИТЬ|ORDER)\b`, pyre.I)
)

// qRxUnion – части объединения (dcs._split_top).
const qRxUnion = `\b(?:ОБЪЕДИНИТЬ|UNION)(?:\s+(?:ВСЕ|ALL))?\b`

// qNoMeta – lambda kind, name: None (meta_of вне режима примерных данных).
var qNoMeta = &MetaOf{Of: func(string, string) *meta.Meta { return nil }}

// qMetaOf – self.__dict__.get("meta_of") or (lambda kind, name: None).
func (e *Engine) qMetaOf() *MetaOf {
	if e.MetaOf != nil {
		return e.MetaOf
	}
	return qNoMeta
}

// qColsTuple – колонки результата запроса (\x00cols у «p:qres»): ((колонка в нижнем регистре, имя, типы | None),).
func qColsTuple(cols dcs.Cols) base.Tuple {
	out := base.Tuple{}
	for k, x := range cols.All() {
		var types base.Value
		if len(x.Types) > 0 {
			t := make(base.Tuple, len(x.Types))
			for i, s := range x.Types {
				t[i] = s
			}
			types = t
		}
		out = append(out, base.Tuple{k, x.Name, types})
	}
	return out
}

// qBornRows – q_born_rows: записи регистра, которые прогон записал (reg_writes: {набор: [{поле: значение}]}),
// отобранные запросом part: источник один (без соединений), в ГДЕ – только «Псевдоним.Поле = &П» через И со
// значениями параметров, колонки – поля регистра (выражения – неизвестны), без группировки; иначе ok false – точно не
// отобрать.
func (e *Engine) qBornRows(part string, sh *dcs.Shape, got *py.Dict[int64, []*py.Dict[string, base.Value]],
	params *py.Dict[string, base.Value]) (hits []*py.Dict[string, base.Value], ok bool) {
	m := dcs.Mask(part)
	if qReBornNo.Search(m) != nil || sh.Sources.Len() > 0 && sh.Sources.Len() != 1 {
		return nil, false
	}
	for _, it := range sh.Items {
		if strings.Contains(it[1], "(") {
			return nil, false
		}
	}
	alias := py.Lower(sh.Alias)
	where := ""
	if w := qReBornWhere.Search(m); w != nil {
		where = w.Group(1)
	}
	type cond struct {
		f string
		v base.Value
	}
	var conds []cond
	for _, x := range qReAnd.Split(where, 0) {
		q := qReBornEq.FullMatch(x)
		if q == nil || py.Lower(q.Group(1)) != alias {
			return nil, false
		}
		v, has := params.Get(py.Lower(q.Group(3)))
		if !has || v == base.U {
			return nil, false
		}
		switch v.(type) {
		case *base.Coll, *base.Sp:
			return nil, false
		}
		conds = append(conds, cond{py.Lower(q.Group(2)), v})
	}
	hits = []*py.Dict[string, base.Value]{}
	for _, rows := range got.Values() {
		for _, r := range rows {
			hit := true
			for _, c := range conds {
				y, has := r.Get(c.f)
				if !has {
					y = base.U
				}
				// ссылка объекта, созданного в прогоне, одна – равна самой себе (две «заполненные» – не известно)
				var same base.Value
				xr, xok := c.v.(*base.Ref)
				yr, yok := y.(*base.Ref)
				if xok && yok && xr.Born && yr.Born {
					same = yr.Type == xr.Type
				} else {
					same = e.Rt().Eq1C(y, c.v)
				}
				b, isB := same.(bool)
				if !isB {
					return nil, false // совпадёт ли запись – неизвестно
				}
				hit = hit && b
			}
			if hit {
				hits = append(hits, r)
			}
		}
	}
	if len(hits) > 1 && qReOrder.Search(m) != nil {
		return nil, false // порядок записей регистра не ведётся
	}
	if n, isInt := sh.Top.(int64); isInt && n != 0 && int(n) < len(hits) { // ПЕРВЫЕ N
		hits = hits[:n]
	}
	return hits, true
}
