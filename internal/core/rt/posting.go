// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/posting.py
//
// Проведение документа и наборы записей движений под exact с фактами конфигурации (facts["register"]) вне режима
// примера: после ПриЗаписи – ОбработкаПроведения модуля объекта и подписки на неё (object_event), затем платформа
// пишет наборы Движения с Записывать = Истина (у «Записывать изменённые» – наборы, которые код менял). Набор записей –
// таблица значений с отметкой «\x00regset» (колонки – поля регистра и стандартные), свойства Записывать, Отбор,
// ДополнительныеСвойства, ОбменДанными; методы – moveSetMethod. Запись набора – с событиями набора, как у платформы:
// ПередЗаписью и ПриЗаписи модуля набора записей регистра и подписки на них (setWrite). События журнала move
// (docs/journal.md). Формы лаборатории и эталоны регрессии без exact не меняются.
package rt

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// postStdCols – _STD_COLS: стандартные поля наборов по виду регистра (поля регистров бухгалтерии и расчёта – с
// запасом: какие из них есть у конкретного регистра, решают его свойства, а лишняя колонка журналу не вредит).
var postStdCols = map[string][]string{
	"AccumulationRegister": {"Период", "Регистратор", "НомерСтроки", "Активность"},
	"AccountingRegister": {"Период", "Регистратор", "НомерСтроки", "Активность", "ВидДвижения", "Счет", "СчетДт",
		"СчетКт", "Субконто", "СубконтоДт", "СубконтоКт"},
	"CalculationRegister": {"ПериодРегистрации", "Регистратор", "НомерСтроки", "Активность", "ВидРасчета",
		"ПериодДействия", "ПериодДействияНачало", "ПериодДействияКонец", "БазовыйПериодНачало",
		"БазовыйПериодКонец", "Сторно"},
}

// RegRu – REG_RU: вид регистра → русское имя вида.
var RegRu = map[string]string{"AccumulationRegister": "РегистрНакопления", "InformationRegister": "РегистрСведений",
	"AccountingRegister": "РегистрБухгалтерии", "CalculationRegister": "РегистрРасчета"}

// postAdd – _ADD: методы добавления записи; вид движения (перечисление, значение) – у ДобавитьПриход и других.
var postAdd = map[string]*[2]string{"добавить": nil, "add": nil,
	"добавитьприход": {"виддвижениянакопления", "приход"}, "addreceipt": {"виддвижениянакопления", "приход"},
	"добавитьрасход": {"виддвижениянакопления", "расход"}, "addexpense": {"виддвижениянакопления", "расход"},
	"добавитьдебет": {"виддвижениябухгалтерии", "дебет"}, "adddebit": {"виддвижениябухгалтерии", "дебет"},
	"добавитькредит": {"виддвижениябухгалтерии", "кредит"}, "addcredit": {"виддвижениябухгалтерии", "кредит"}}

// postOps – _OPS.
var postOps = map[string]string{"очистить": "Очистить", "clear": "Очистить", "прочитать": "Прочитать", "read": "Прочитать",
	"удалить": "Удалить", "delete": "Удалить"}

// RecordEnums – RECORD_ENUMS: системные перечисления видов движения (Запись.ВидДвижения = ВидДвиженияНакопления.Приход)
// – глобальные имена формы, когда наборы записей исполняются.
var RecordEnums = map[string]*base.Sp{
	"виддвижениянакопления":  {Kind: "sysenum", Name: "виддвижениянакопления"},
	"accumulationrecordtype": {Kind: "sysenum", Name: "виддвижениянакопления"},
	"виддвижениябухгалтерии": {Kind: "sysenum", Name: "виддвижениябухгалтерии"},
	"accountingrecordtype":   {Kind: "sysenum", Name: "виддвижениябухгалтерии"},
}

// StageWrite – STAGE_WRITE.
const StageWrite = "Запись движений"

// postSetEvents – SET_EVENTS, postSubEvents – SUB_EVENTS, postSetStages – SET_STAGES.
var (
	postSetEvents = map[string][2]string{"передзаписью": {"передзаписью", "beforewrite"}, "призаписи": {"призаписи", "onwrite"}}
	postSubEvents = map[string]string{"передзаписью": "beforewrite", "призаписи": "onwrite"}
	postSetStages = map[string]string{"передзаписью": "ПередЗаписью набора", "призаписи": "ПриЗаписи набора"}
)

// postListOps – методы таблицы значений, которые набор оставляет ей (move_set_method → _MISSING).
var postListOps = procWords(`количество count получить get индекс indexof найти find найтистроки findrows выгрузитьколонку
	unloadcolumn итог total сортировать sort свернуть groupby вставить insert сдвинуть move загрузитьколонку loadcolumn`)

// postSpentKey – ключ set_spent: (обработчик, регистр).
type postSpentKey struct{ Name, Reg string }

// postingState – состояние раздела (ленивые атрибуты Python): set_busy, set_spent, own_spent.
type postingState struct {
	setBusy  map[int64]bool
	setSpent map[postSpentKey]int
	ownSpent map[string]int
}

// RecordsOn – records_on: наборы записей движений исполняются – exact с фактами о регистрах, вне примера.
func (e *Engine) RecordsOn() bool {
	return e.Exact && !truthy(e.Sample) && truthy(dictGet(e.Facts, "register"))
}

// PostDocument – post_document: после ПриЗаписи при проведении (write_rest): ОбработкаПроведения(Отказ,
// РежимПроведения = mode) модуля объекта и подписки, затем платформа пишет наборы движений (этап «Запись движений»).
// Отказ неизвестен – запись наборов «при некоторых данных». → (путь, Отказ).
func (e *Engine) PostDocument(st *base.State, mode base.Value) (*base.State, base.Value) {
	st, cancel := e.ObjectEvent(st, []string{"обработкапроведения", "posting"}, []base.Value{false, mode})
	if cancel == true {
		return st, cancel
	}
	unsure := cancel != false
	if unsure {
		e.Uncertain++
	}
	func() {
		defer func() {
			if unsure {
				e.Uncertain--
			}
		}()
		_, end := e.Stage(StageWrite, "платформа")
		defer end()
		st = e.writeRecords(st)
	}()
	return st, cancel
}

// writeRecords – write_records: платформа после ОбработкаПроведения: наборы Движения с Записывать = Истина
// («Записывать выбранные»), у «Записывать изменённые» – наборы, которые код менял; Записывать неизвестно – «может быть».
func (e *Engine) writeRecords(st *base.State) *base.State {
	regs, _ := st.Obj.Get("движения")
	rc, ok := regs.(*base.Coll)
	if !ok {
		return st
	}
	modified := e.Meta.RecordsWriting == "WriteModified"
	for _, rs := range callsList(st.R(rc)) {
		d := st.R(rs.(*base.Coll)).P()
		var w base.Value
		if modified {
			w = postEntry(d, "\x00touched")
		} else {
			w = postEntry(d, "записывать")
		}
		if w == false {
			continue
		}
		sure := w == true
		if !sure {
			e.Uncertain++
		}
		func() {
			defer func() {
				if !sure {
					e.Uncertain--
				}
			}()
			var wv any
			if e.Trace != nil {
				wv = e.Trace.Value(w)
			}
			e.setWrite(rs.(*base.Coll), st, true, "запись", "write", wv)
		}()
	}
	return st
}

// postEntry – d[key][1]: нет ключа – KeyError Python.
func postEntry(d *base.Props, key string) base.Value {
	en, ok := d.Get(key)
	if !ok {
		py.Throw("KeyError", py.ReprStr(key))
	}
	return en.V
}

// postT – d["\x00t"][1]: (вид регистра, имя).
func postT(d *base.Props) [2]string {
	t, _ := postEntry(d, "\x00t").([2]string)
	return t
}

// ---------- наборы записей ----------

// DocRecords – doc_records: Движения документа: наборы регистров его движений (RegisterRecords), пустые, отбор по
// регистратору.
func (e *Engine) DocRecords(st *base.State) *base.Coll {
	var sets []base.Value
	if e.Meta != nil && e.Meta.Meta != nil {
		for _, full := range e.Meta.RegisterRecords {
			t, name, _ := strings.Cut(full, ".")
			sets = append(sets, e.recordSet(t, name, st, false))
		}
	}
	rt := e.Rt()
	rt.Tok = st.Tok
	return rt.Plist("regrecs", sets, false, false)
}

// recordSet – record_set: набор записей регистра t.name: таблица значений с колонками полей регистра; indep –
// независимый (создан СоздатьНаборЗаписей), иначе – из Движения документа.
func (e *Engine) recordSet(t, name string, st *base.State, indep bool) *base.Coll {
	var m *meta.Meta
	if fn, ok := dictGet(e.Facts, "register").(func(kind, name string) *meta.Meta); ok {
		m = fn(t, name)
	} else if f := dictGet(e.Facts, "register"); f != nil {
		py.Throw("TypeError", "'register' object is not callable")
	}
	// m = facts["register"](t, name) or {}: нет метаданных – пустой словарь (ключей нет – None)
	type attr struct {
		name string
		a    *meta.Attr
	}
	var attrs []attr
	regType, periodicity, writeMode := "\x00", "\x00", "\x00" // "\x00" – None
	proper := name
	if m != nil {
		for n, a := range m.Attrs.All() {
			attrs = append(attrs, attr{n, a})
		}
		regType, periodicity, writeMode = m.RegisterType, m.Periodicity, m.WriteMode
		if m.Name != meta.NoName && m.Name != "" {
			proper = m.Name
		}
	}
	std := append([]string(nil), postStdCols[t]...)
	if t == "AccumulationRegister" && regType != "Turnovers" {
		std = append(std, "ВидДвижения")
	}
	if t == "InformationRegister" {
		std = nil
		if periodicity != "" && periodicity != "Nonperiodical" {
			std = append(std, "Период")
		}
		if writeMode == "RecorderSubordinate" || !indep {
			std = append(std, "Регистратор", "НомерСтроки", "Активность")
		}
	}
	if t == "AccountingRegister" {
		// {**attrs, **{n + s: a ... для измерений и ресурсов, s – Дт, Кт}}: повтор имени – на месте первого
		idx := map[string]int{}
		for i, x := range attrs {
			idx[x.name] = i
		}
		var extra []attr
		for _, x := range attrs {
			if x.a.Role != "Attribute" {
				for _, s := range []string{"Дт", "Кт"} {
					extra = append(extra, attr{x.name + s, x.a})
				}
			}
		}
		for _, x := range extra {
			if i, ok := idx[x.name]; ok {
				attrs[i].a = x.a
			} else {
				idx[x.name] = len(attrs)
				attrs = append(attrs, x)
			}
		}
	}
	rt := e.Rt()
	rt.Tok = st.Tok
	cols := make([]base.Value, 0, len(std)+len(attrs))
	for _, n := range std {
		cols = append(cols, rt.VtCol(n, nil, ""))
	}
	for _, x := range attrs {
		cols = append(cols, rt.VtCol(x.name, smpTd(x.a.Types), ""))
	}
	rs := rt.Vt(cols)
	d := rs.B.P()
	ru, ok := RegRu[t]
	if !ok {
		ru = t
	}
	d.Set("\x00regset", base.H(ru+"."+proper))
	d.Set("\x00t", base.H([2]string{t, proper}))
	d.Set("\x00name", base.H(proper))
	d.Set("\x00indep", base.H(indep))
	d.Set("\x00touched", base.H(false))
	d.Set("записывать", base.E("Записывать", false))
	d.Set("дополнительныесвойства", base.Entry{Name: "ДополнительныеСвойства", V: rt.Empty("struct"), Implicit: true})
	d.Set("отбор", base.Entry{Name: "Отбор", V: rt.Empty("?"), Implicit: true})
	d.Set("обменданными", base.Entry{Name: "ОбменДанными", V: rt.Pobj("exchange", []base.NV{{N: "Загрузка", V: false}}, false),
		Implicit: true})
	return rs
}

// postRegKinds – вид менеджера регистра → вид регистра (manager_record_set).
var postRegKinds = map[string]string{"регистрнакопления": "AccumulationRegister", "регистрсведений": "InformationRegister",
	"регистрбухгалтерии": "AccountingRegister", "регистррасчета": "CalculationRegister"}

// ManagerRecordSet – manager_record_set: РегистрыНакопления.Имя.СоздатьНаборЗаписей() – независимый набор (отбор
// ставит код). Регистра этого вида нет в конфигурации (общая функция ветвится по виду: РегистрыБухгалтерии[Имя]) –
// неизвестное значение, а не набор.
func (e *Engine) ManagerRecordSet(name string, st *base.State) base.Value {
	pref, low, _ := strings.Cut(name, ".")
	t, ok := postRegKinds[pref]
	if !ok {
		return base.U
	}
	if e.Loader != nil && base.Get(e.Catalog.Objects, t+"."+low, "") == "" {
		return base.U
	}
	rs := e.recordSet(t, e.MetaProper(t, low, low), st, true)
	e.move(rs, "СоздатьНаборЗаписей", st)
	return rs
}

// moveSetMethod – move_set_method: методы набора записей поверх таблицы значений: Добавить (ДобавитьПриход ... – с
// видом движения), Загрузить, Очистить, Прочитать, Записать; остальное – как у таблицы значений (base.Missing). Метод
// модуля набора – не исполняется, строки набора после него неизвестны.
func (e *Engine) moveSetMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	x0 := callsArg(v, 0, base.U)
	if kind, ok := postAdd[key]; ok {
		got := e.VtMethod(c, "добавить", []base.Value{}, st)
		st.W(c).P().Set("\x00touched", base.H(true))
		gc, _ := got.(*base.Coll)
		if kind != nil && st.R(gc).P().Has("виддвижения") {
			st.W(gc).P().Set("виддвижения", base.E("ВидДвижения", &base.SysVal{Enum: kind[0], Name: kind[1]}))
		}
		var k any
		if kind != nil {
			k = kind[1]
		}
		e.move(c, "Добавить", st, "row", gc.UID, "kind", k)
		return got
	}
	switch key {
	case "загрузить", "load":
		st.W(c).P().Set("\x00touched", base.H(true))
		rows := st.W(base.VtRows(c, st))
		cols := []any{}
		if xv, ok := x0.(*base.Coll); ok && xv.Kind == "p:vt" {
			var names []string
			for _, col := range callsList(st.R(base.PropC(xv, "колонки", st))) {
				if n, ok := base.Prop(col, "имя", base.U, st).(string); ok {
					names = append(names, n)
					cols = append(cols, n)
				}
			}
			src, unsure := e.Iterate(x0, st)
			out := &base.List{}
			rows.D, rows.Partial = out, base.Bool8(unsure)
			for _, sr := range src {
				r := e.Rt().VtRow(c, st)
				rd := st.W(r).P()
				for _, k := range append([]string(nil), rd.Keys()...) {
					if strings.HasPrefix(k, "\x00") {
						continue
					}
					for _, n := range names {
						if k == py.Lower(n) {
							en, _ := rd.Get(k)
							rd.Set(k, base.Entry{Name: en.Name, V: e.Member(sr, k, en.Name, st), Implicit: en.Implicit})
							break
						}
					}
				}
				out.Append(r)
			}
		} else {
			rows.D, rows.Partial = &base.List{}, 1
		}
		var src any
		if len(cols) == 0 && e.Trace != nil {
			src = e.Trace.Value(x0)
		}
		e.move(c, "Загрузить", st, "cols", cols, "rows", e.rowsCount(c, st), "src", src)
		return nil
	case "записать", "write":
		whole := base.Value(true)
		var replace any
		if len(v) > 0 {
			whole = x0
			if e.Trace != nil {
				replace = e.Trace.Value(x0)
			}
		}
		e.setWrite(c, st, whole, "Записать", "replace", replace)
		return nil
	case "выгрузить", "unload":
		return e.VtMethod(c, "скопировать", []base.Value{}, st)
	case "метаданные", "metadata":
		t := postT(st.R(c).P())
		return &base.Sp{Kind: "meta", Name: t[0] + "." + t[1]}
	case "модифицированность", "modified", "выбран", "selected", "проверитьзаполнение", "checkfilling":
		return base.U
	case "установитьактивность", "setactive", "заблокировать", "lock":
		return nil
	}
	if op, ok := postOps[key]; ok {
		if key == "прочитать" || key == "read" {
			st.W(base.VtRows(c, st)).Partial = 1 // записи из базы
		} else {
			e.VtMethod(c, key, v, st)
		}
		st.W(c).P().Set("\x00touched", base.H(true))
		e.move(c, op, st)
		return nil
	}
	if postListOps[key] {
		return base.Missing
	}
	// не метод платформы – экспортный метод модуля набора записей (ЗагрузитьСОбработкой ...): не исполняется. Нет и в
	// модуле (или модуля нет) – метод объекта, который общая подписка зовёт у Источника на ветке по неизвестному
	// условию (в 1С – исключение): набор не меняет
	t := postT(st.R(c).P())
	if e.Loader != nil && base.Get(e.Catalog.Objects, t[0]+"."+py.Lower(t[1]), "") != "" {
		mod := e.Module("recordset", t[0], t[1])
		if mod == nil || !mod.Has(key, true) {
			return base.U
		}
	}
	st.W(base.VtRows(c, st)).Partial = 1
	st.W(c).P().Set("\x00touched", base.H(true))
	e.move(c, "метод модуля набора "+key, st)
	return base.U
}

// setWrite – set_write: запись набора, как у платформы: ПередЗаписью(Отказ, Замещение) модуля набора и подписки,
// запись (событие move op), ПриЗаписи(Отказ, Замещение); whole – Замещение. Отказ – исключение, как у 1С («не
// удалось записать»): запись документа, который пишет движения, не идёт. data – пары ключ, значение события.
func (e *Engine) setWrite(rs *base.Coll, st *base.State, whole base.Value, op string, data ...any) {
	reg, _ := postEntry(st.R(rs).P(), "\x00regset").(string)
	if e.setEvent(rs, st, "передзаписью", whole) == true {
		e.Note("набор " + reg + " не записан: ПередЗаписью – Отказ")
		panic(&base.Raise{What: "записать"})
	}
	e.move(rs, op, st, append([]any{"rows", e.rowsCount(rs, st)}, data...)...)
	if e.setEvent(rs, st, "призаписи", whole) == true {
		e.Note("набор " + reg + " не записан: ПриЗаписи – Отказ")
		panic(&base.Raise{What: "записать"})
	}
}

// setEvent – set_event: обработчик события набора записей (ПередЗаписью, ПриЗаписи: Отказ, Замещение) модуля набора
// регистра и подписки на событие набора – над набором rs: в модуле ЭтотОбъект, Отбор, ДополнительныеСвойства,
// ОбменДанными и методы без «ЭтотОбъект.» – набора (expressions, calls). Путь обработчика – копия (строки, которые он
// поменял в наборе, запись не видит: ядро ведёт строки на пути вызывающего); журнал общий – что обработчик записал,
// отказ, исключение – видны. Набор, обработчик которого уже идёт, – без своих событий (запись себя из своего
// обработчика), и набор регистра, события которого инструмент не исполняет (facts["set_events"]). Обработчик –
// setHandler. → Отказ (Истина / Ложь / неизвестно).
func (e *Engine) setEvent(rs *base.Coll, st *base.State, event string, replace base.Value) base.Value {
	d := st.R(rs).P()
	t := postT(d)
	reg, _ := postEntry(d, "\x00regset").(string)
	if e.post.setBusy == nil {
		e.post.setBusy = map[int64]bool{}
	}
	if e.post.setBusy[rs.UID] {
		return false
	}
	if f := dictGet(e.Facts, "set_events"); truthy(f) {
		if fn, ok := f.(func(kind, name string) bool); ok && !fn(t[0], t[1]) {
			return false
		}
	}
	ctx := e.Module("recordset", t[0], t[1])
	key := ""
	for _, k := range postSetEvents[event] {
		if ctx != nil && ctx.Has(k, false) {
			key = k
			break
		}
	}
	var subs []source.Subscription
	if f := dictGet(e.Facts, "subscriptions"); truthy(f) {
		fn, _ := f.(func(string) []source.Subscription)
		for _, x := range fn(t[0] + "RecordSet." + t[1]) {
			if py.Lower(x.Event) == postSubEvents[event] {
				subs = append(subs, x)
			}
		}
	}
	if key == "" && len(subs) == 0 {
		return false
	}
	rt := e.Rt()
	work := st.Fork()
	work.SetFrames([]*base.Vars{rt.NewVars(nil)})
	work.Mod, work.Items = rt.NewVars(nil), rt.NewVars(nil)
	obj := rt.NewVars(nil)
	obj.Set("\x00set", rs)
	work.Obj = obj
	var cancel base.Value = false
	e.post.setBusy[rs.UID] = true
	defer delete(e.post.setBusy, rs.UID)
	func() {
		stg, end := e.Stage(postSetStages[event]+" "+reg, "набор")
		defer end()
		frameCancel := func() base.Value {
			x, ok := work.FrameAt(work.NFrames() - 1).Get("\x00отказ")
			if !ok {
				return base.U
			}
			return x
		}
		if key != "" {
			fr := &base.Vars{}
			fr.Set("\x00отказ", false)
			work.Push(fr)
			e.setHandler(ctx, key, []bsl.Expr{&bsl.N{Key: "\x00отказ"}, nil}, work, []base.Value{false, replace}, reg)
			cancel = frameCancel()
			work.Pop()
		}
		for _, x := range subs {
			if cancel == true {
				break
			}
			sub := e.Module("common", "", x.Module)
			if sub == nil || !sub.Has(py.Lower(x.Proc), false) {
				e.Note("подписка " + x.Name + ": нет обработчика " + x.Module + "." + x.Proc)
				continue
			}
			fr := &base.Vars{}
			fr.Set("\x00отказ", cancel)
			work.Push(fr)
			e.setHandler(sub, py.Lower(x.Proc), []bsl.Expr{nil, &bsl.N{Key: "\x00отказ"}, nil}, work,
				[]base.Value{rs, cancel, replace}, reg)
			cancel = frameCancel()
			work.Pop()
		}
		if stg != nil && cancel != false {
			stg.Set("outcome", NewDict("Отказ", e.Trace.Value(cancel)))
		}
	}()
	return cancel
}

// setHandler – set_handler: обработчик события набора или подписка – с бюджетом вызова нижнего уровня (BUDGETS) на
// весь прогон, на копии пути: превысил вдвое – откат, бюджет кончился – не исполняется (cut); Отказ тогда неизвестен.
// Его работа – не на счёт вызывающего, как у записи формы мастера (form_write). Бюджет – на прогон и регистр reg, а не
// на запись: служебный набор, который код пишет в цикле, иначе каждый раз получал бы новый; подписка на все регистры
// иначе исполнялась у набора или нет по тому, сколько съели наборы до него.
func (e *Engine) setHandler(ctx *base.ModuleCtx, key string, a []bsl.Expr, st *base.State, vals []base.Value, reg string) {
	budgets, w0 := e.Budgets, e.Work()
	if e.post.setSpent == nil {
		e.post.setSpent = map[postSpentKey]int{}
	}
	p, ok := ctx.Procs.Get(key)
	if !ok {
		py.Throw("KeyError", py.ReprStr(key))
	}
	name := ctx.Name + "." + p.Name
	sk := postSpentKey{name, reg}
	left := budgets[len(budgets)-1] - e.post.setSpent[sk]
	if left <= 0 {
		e.Cut.Add(name)
		if e.Trace != nil {
			e.Trace.NotRun(ctx, nil, key, "cut", e.CurLine)
		}
		e.UnknownCall(a, st, vals, e.procKeptRebound(ctx, key, a))
		return
	}
	e.Budgets = postRepeat(left, len(budgets))
	defer func() {
		e.Budgets = budgets
		took := max(0, e.Work()-w0)
		e.post.setSpent[sk] += took
		e.Steps -= took
	}()
	e.Foreign(ctx, key, a, st, vals, 0)
}

// postRepeat – (n,) * k.
func postRepeat(n, k int) []int {
	out := make([]int, k)
	for i := range out {
		out[i] = n
	}
	return out
}

// OwnModule – own_module: модуль объекта или менеджера самого объекта прогона.
func (e *Engine) OwnModule(ctx *base.ModuleCtx) bool {
	if ctx.Kind != "object" && ctx.Kind != "manager" || ctx.Type != e.Meta.Kind {
		return false
	}
	name := e.Meta.Name
	if name == meta.NoName {
		name = ""
	}
	return py.Lower(ctx.Obj) == py.Lower(name)
}

// OwnCall – own_call: процедура модуля самого объекта внутри вызова с бюджетом (библиотека проведения ERP зовёт
// МенеджерДокумента.ДанныеДокументаДляПроведения, та – свои тексты движений) – со своим бюджетом вызова второго уровня
// на прогон и процедуру, не на счёт вызывающего, как обработчик набора (setHandler). Иначе код самого объекта – то, что
// проверяют, – получал остаток бюджета библиотеки, и его съедали параметры учётной политики раньше текстов движений.
func (e *Engine) OwnCall(ctx *base.ModuleCtx, key string, a []bsl.Expr, st *base.State) base.Value {
	budgets, w0 := e.Budgets, e.Work()
	if e.post.ownSpent == nil {
		e.post.ownSpent = map[string]int{}
	}
	name := ctx.Name + "." + key
	if p, ok := ctx.Procs.Get(key); ok {
		name = ctx.Name + "." + p.Name
	}
	if len(budgets) < 2 {
		py.Throw("IndexError", "tuple index out of range")
	}
	left := budgets[1] - e.post.ownSpent[name]
	if left <= 0 {
		e.Cut.Add(name)
		if e.Trace != nil {
			e.Trace.NotRun(ctx, nil, key, "cut", e.CurLine)
		}
		return e.UnknownCall(a, st, nil, e.procKeptRebound(ctx, key, a))
	}
	e.Budgets = postRepeat(left, len(budgets))
	defer func() {
		e.Budgets = budgets
		took := max(0, e.Work()-w0)
		e.post.ownSpent[name] += took
		e.Steps -= took
	}()
	return e.Foreign(ctx, key, a, st, nil, 0)
}

// rowsCount – rows_count: строк набора – число или «неизвестно».
func (e *Engine) rowsCount(c *base.Coll, st *base.State) any {
	rows := st.R(base.VtRows(c, st))
	if rows.Partial != 0 {
		return "неизвестно"
	}
	return int64(len(callsList(rows)))
}

// move – событие журнала move: регистр набора, операция, данные (пары ключ, значение; nil – нет); независимый набор –
// indep; текст строки кода – src.
func (e *Engine) move(c *base.Coll, op string, st *base.State, data ...any) {
	if e.Trace == nil {
		return
	}
	d := st.R(c).P()
	ev := NewDict()
	ev.Grow(len(data)/2 + 5) // reg, op, данные, indep, src и under события – без роста
	ev.Set("reg", postEntry(d, "\x00regset"))
	ev.Set("op", op)
	for i := 0; i+1 < len(data); i += 2 {
		if data[i+1] != nil {
			ev.Set(data[i].(string), data[i+1])
		}
	}
	if postEntry(d, "\x00indep") == true {
		ev.Set("indep", true)
	}
	if base.Ext && (op == "Прочитать" || op == "Записать" || op == "запись") {
		if f := extFilterText(d); f != "" {
			ev.Set(ExtFilterData, f) // (base.Ext) отбор набора, который поставил код, – ext_set_filter.go
		}
	}
	if src := e.Trace.src(e.CurLine); src != nil && src != "" {
		ev.Set("src", src)
	}
	e.Trace.event("move", e.CurLine, ev, nil)
}

// ---------- перехват: методы и свойства набора ----------

// postPMethod – PostingMixin.p_method: методы набора записей и Движения.Записать(); base.Missing – дальше (CallsMixin).
func (e *Engine) postPMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	if c.Kind == "p:vt" {
		if st.R(c).P().Has("\x00regset") {
			if got := e.moveSetMethod(c, key, v, st); got != base.Missing {
				return got
			}
		}
	} else if c.Kind == "p:list:regrecs" && (key == "записать" || key == "write") {
		// Движения.Записать() – все наборы с Записывать не Ложь
		for _, rs := range callsList(st.R(c)) {
			w := postEntry(st.R(rs.(*base.Coll)).P(), "записывать")
			if w != false {
				var wv any
				if e.Trace != nil {
					wv = e.Trace.Value(w)
				}
				e.setWrite(rs.(*base.Coll), st, true, "Записать", "write", wv)
			}
		}
		return nil
	}
	return base.Missing
}

// postSetPprop – PostingMixin.set_pprop: поле записи набора (Запись.Сумма = ...) и Записывать набора – как у таблицы
// значений, и событие move; false – не набор (дальше StatementsMixin.set_pprop).
func (e *Engine) postSetPprop(obj *base.Coll, key, text string, v base.Value, st *base.State) bool {
	switch obj.Kind {
	case "p:vtrow":
		vt, _ := postEntry(st.R(obj).P(), "\x00vt").(*base.Coll)
		if vt == nil || !st.R(vt).P().Has("\x00regset") {
			return false
		}
		e.setPprop0(obj, key, text, v, st)
		if en, ok := st.R(obj).P().Get(key); ok {
			var x any
			if e.Trace != nil {
				x = e.Trace.Value(v)
			}
			e.move(vt, "поле", st, "col", en.Name, "v", x, "row", obj.UID)
		}
		return true
	case "p:vt":
		if (key == "записывать" || key == "write") && st.R(obj).P().Has("\x00regset") {
			st.W(obj).P().Set("записывать", base.E("Записывать", v))
			var x any
			if e.Trace != nil {
				x = e.Trace.Value(v)
			}
			e.move(obj, "Записывать", st, "v", x)
			return true
		}
	}
	return false
}
