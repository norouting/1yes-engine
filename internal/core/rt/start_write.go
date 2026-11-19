// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/rt/start.py
package rt

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// ---------- запись объекта из формы ----------

// startEmpty – не заполненное (not_filled): (синоним, поле, вид "attr" | "ts" | "col").
type startEmpty struct{ N, F, K string }

// startStage – STAGES.get(k, k).
func startStage(k string) string {
	if v, ok := Stages[k]; ok {
		return v
	}
	return k
}

// startObjPrefix – x.lower().startswith(("объект.", "object.")).
func startObjPrefix(x string) bool {
	l := py.Lower(x)
	return strings.HasPrefix(l, "объект.") || strings.HasPrefix(l, "object.")
}

// startWhat – f"{_RU_KINDS.get(kind, kind)}.{name}": объект записи для журнала этапов.
func (e *Engine) startWhat() string {
	return base.Get(base.RuKinds, e.Meta.Kind, e.Meta.Kind) + "." + startNameText(e.Meta.Name)
}

// startParam – st.r(wparams).d.get(key) у ПараметрыЗаписи → значение (got[1]) и есть ли оно.
func startParam(st *base.State, wparams base.Value, key string) (base.Value, bool) {
	c, ok := wparams.(*base.Coll)
	if !ok {
		return nil, false
	}
	p := st.R(c).P()
	if p == nil {
		return nil, false
	}
	x, ok := p.Get(key)
	return x.V, ok
}

// PostMode – post_mode: Режим проведения кнопки «Провести»: оперативное проведение запрещено (RealTimePosting) –
// «Неоперативный»; разрешено – «Оперативный», если дата документа пуста (новому платформа ставит текущую), иначе –
// неизвестно (оперативно проводится документ с сегодняшней датой).
// st nil – None.
func (e *Engine) PostMode(st *base.State) base.Value {
	if !e.Meta.RealTime {
		return &base.SysVal{Enum: "режимпроведениядокумента", Name: "неоперативный"}
	}
	var d base.Value = base.Missing
	if st != nil {
		if v, ok := st.Obj.Get("дата"); ok {
			d = v
		}
	}
	if x, ok := d.(*base.Date); ok && x.S == base.EmptyDate.S {
		return &base.SysVal{Enum: "режимпроведениядокумента", Name: "оперативный"}
	}
	return base.U
}

// WritePosting – write_posting: Режим проведения из ПараметрыЗаписи, если документ проводится (РежимЗаписи =
// Проведение); иначе None (nil).
func (e *Engine) WritePosting(st *base.State, wparams base.Value) base.Value {
	if n, _ := startName(e.WriteMode(st, wparams)); n != "проведение" {
		return nil
	}
	if v, ok := startParam(st, wparams, "режимпроведения"); ok {
		return v
	}
	return e.PostMode(st)
}

// WriteMode – write_mode: Режим записи документа для ПередЗаписью модуля объекта – из ПараметрыЗаписи; нет – «Запись».
func (e *Engine) WriteMode(st *base.State, wparams base.Value) base.Value {
	if v, ok := startParam(st, wparams, "режимзаписи"); ok {
		return v
	}
	return &base.SysVal{Enum: "режимзаписидокумента", Name: "запись"}
}

// WriteScenario – write_scenario: Кнопка «Записать» (mode="post" – «Провести») в сценарии: запись в порядке платформы до
// конца (write_object, full). Код формы может отложить запись: ПередЗаписью ставит Отказ и подключает однократный
// обработчик ожидания, который запишет сам (Записать() формы), – платформа зовёт его после действия пользователя,
// здесь – сразу после записи; итог – его записи.
// mode "" – None.
func (e *Engine) WriteScenario(st *base.State, mode string) *base.State {
	e.Writing = "true"
	if mode == "post" {
		e.Writing = "post"
	}
	defer func() { e.Writing = "" }()
	st = e.WriteObject(st, true, nil, mode)
	later := anyList(dictGet(e.WriteState, "deferred"))
	for _, x := range later {
		e.HasCancel = false
		if q, ok := x.(questionProc); ok {
			// пользователь ответил на вопрос (questionAsk): платформа зовёт процедуру оповещения с ответом
			func() {
				_, end := e.Stage("Ответ на вопрос: "+e.ValueText(q.answer, nil), "форма")
				defer end()
				e.notifyCall(q.nd, q.answer, st)
			}()
			continue
		}
		name := x.(string)
		p, ok := e.Procs.Get(name)
		if !ok {
			py.Throw("KeyError", py.ReprStr(name))
		}
		func() {
			_, end := e.Stage("Обработчик ожидания: "+p.Name, "форма")
			defer end()
			_, st, _ = e.RunChain(e.FormCtx, name, []base.Value{}, st, false)
		}()
	}
	if len(later) > 0 && truthy(dictGet(e.WriteState, "deferred")) {
		// обработчик не записал: итог – Отказ формы
		e.WriteState.Delete("deferred")
		st = e.WriteFail(st, "ПередЗаписью формы: Отказ")
	}
	return st
}

// FillNames – fill_names: Что платформа проверяет при проверке заполнения объекта (m; fo – attr_fo, nil – нет):
// реквизиты и стандартные реквизиты с проверкой «выдавать ошибку», табличные части («ТабличнаяЧасть» – без строк не
// заполнена) и их колонки («ТабличнаяЧасть.Колонка» – в каждой строке); реквизит, у которого выключены все опции его
// состава, – нет. m nil – метаданных нет ({}): ничего.
func (e *Engine) FillNames(m *meta.Meta, fo *py.Dict[string, []string]) []string {
	if m == nil {
		return nil
	}
	type stdOne struct {
		name string
		on   bool
	}
	std := map[string]stdOne{"description": {"Наименование", m.Description}, "code": {"Код", m.Code},
		"owner": {"Владелец", len(m.Owners) > 0}, "parent": {"Родитель", m.Hierarchical}}
	off := func(n string) bool {
		got, _ := fo.Get(py.Lower(n))
		if len(got) == 0 {
			return false
		}
		for _, x := range got {
			if e.FoValue(x) != false {
				return false
			}
		}
		return true
	}
	var names []string
	for n, a := range m.Attrs.All() {
		if a.Required && !off(n) {
			names = append(names, n)
		}
	}
	for _, n := range m.StdRequired {
		if s, ok := std[py.Lower(n)]; ok && s.on {
			names = append(names, s.name)
		}
	}
	for tn, tm := range m.TS.All() {
		if off(tn) {
			continue
		}
		if tm.Required {
			names = append(names, tn)
		}
		for c, a := range tm.Cols.All() {
			if a.Required && !off(tn+"."+c) {
				names = append(names, tn+"."+c)
			}
		}
	}
	return names
}

// FillCheck – fill_check: Проверка заполнения в порядке платформы: обязательные реквизиты объекта (у формы –
// «Объект.Имя») и формы, ОбработкаПроверкиЗаполненияНаСервере формы, ОбработкаПроверкиЗаполнения объекта. → (путь,
// Отказ формы, Отказ объекта, список проверяемых объекта после обработчиков (Coll), проверяемые формы, не заполненные).
// watch – словарь (nil – None): спискам проверяемых формы и объекта – снимки перед их очисткой кодом (posting_check);
// uid списка формы (watch["\x00form"]) – последним результатом.
func (e *Engine) FillCheck(st *base.State, m *Meta, watch map[int64][]ClearSnap) (*base.State, base.Value, base.Value,
	*base.Coll, []string, []startEmpty, int64) {
	names := e.FillNames(m.Meta, m.AttrFo)
	rt := e.Rt()
	var xs []base.Value
	for _, n := range names {
		xs = append(xs, "Объект."+n)
	}
	for k, a := range e.Form.Attrs.All() {
		if a.Required && k != e.Form.Main && e.Code == nil {
			xs = append(xs, a.Name)
		}
	}
	checked := rt.Arr("array", xs...)
	n0 := e.extMark() // (base.Ext) ext_fillcheck.go
	var form int64
	if watch != nil {
		form = checked.UID
		watch[checked.UID] = []ClearSnap{}
	}
	st, cancel := e.FormEvent(st, "FillCheckProcessingAtServer", []base.Value{false, checked})
	e.extChecked(st, "ПроверяемыеРеквизиты формы", checked, n0) // (base.Ext) ext_fillcheck.go
	var left []string
	for _, x := range startListItems(st.R(checked)) {
		if s, ok := x.(string); ok {
			left = append(left, s)
		}
	}
	var mine []base.Value
	for _, x := range left {
		if startObjPrefix(x) {
			_, rest, _ := strings.Cut(x, ".")
			mine = append(mine, rest)
		}
	}
	own := rt.Arr("array", mine...)
	if watch != nil {
		watch[own.UID] = []ClearSnap{}
	}
	st = e.WriteObj(st, m)
	st, cancel2 := e.ObjectEvent(st, []string{"обработкапроверкизаполнения", "fillcheckprocessing"},
		[]base.Value{false, own})
	e.extChecked(st, "ПроверяемыеРеквизиты", own, n0) // (base.Ext) ext_fillcheck.go
	empty := e.NotFilled(st, m, startListItems(st.R(own)), left)
	return st, cancel, cancel2, own, left, empty, form
}

// ObjectCheck – object_check: ПроверитьЗаполнение() объекта формы (ERP: форма без разбиения расшифровки проверяет так
// объект в ОбработкаПроверкиЗаполненияНаСервере): обязательные реквизиты, табличные части и колонки объекта и
// ОбработкаПроверкиЗаполнения модуля объекта (Отказ, ПроверяемыеРеквизиты), как у платформы; не заполненные – сообщения
// «Поле ... не заполнено». → (Истина – проверку прошёл, Ложь – нет, неизвестно; путь).
func (e *Engine) ObjectCheck(st *base.State) (base.Value, *base.State) {
	m := e.Meta
	off := func(n string) bool {
		fo, _ := m.AttrFo.Get(py.Lower(n))
		if len(fo) == 0 {
			return false
		}
		for _, x := range fo {
			if e.FoOn(x) {
				return false
			}
		}
		return true
	}
	var names []base.Value
	for n, a := range m.Attrs.All() {
		if a.Required && !off(n) {
			names = append(names, n)
		}
	}
	for tn, tm := range m.TS.All() {
		if off(tn) {
			continue
		}
		if tm.Required {
			names = append(names, tn)
		}
		for c, a := range tm.Cols.All() {
			if a.Required && !off(tn+"."+c) {
				names = append(names, tn+"."+c)
			}
		}
	}
	own := e.Rt().Arr("array", names...)
	n0 := e.extMark() // (base.Ext) ext_fillcheck.go
	e.checking++      // проверка внутри неё же – как вызов без исполнения
	var cancel base.Value
	func() {
		defer func() { e.checking-- }()
		st = e.WriteObj(st, m)
		st, cancel = e.ObjectEvent(st, []string{"обработкапроверкизаполнения", "fillcheckprocessing"},
			[]base.Value{false, own})
	}()
	e.extChecked(st, "ПроверяемыеРеквизиты", own, n0) // (base.Ext) ext_fillcheck.go
	empty := e.NotFilled(st, m, startListItems(st.R(own)), []string{})
	if e.Trace != nil {
		for _, x := range empty {
			text, fld := "Поле «"+x.N+"» не заполнено", x.F
			if x.K == "ts" {
				text = "Табличная часть «" + x.N + "» не заполнена"
			}
			if x.K == "attr" {
				fld = x.N
			}
			e.Trace.Message("проверка заполнения", text, SomeStr(fld), 0, "")
		}
	}
	if cancel == true || len(empty) > 0 {
		return false, st
	}
	if cancel == false {
		return true, st
	}
	return base.U, st
}

// NotFilled – not_filled: Не заполненные (точно) из names – реквизиты объекта, табличные части (без строк) и их
// колонки («ТабличнаяЧасть.Колонка» – в каждой известной строке) – и реквизиты формы из left → [(синоним, поле, вид)]:
// вид – "attr" (реквизит), "ts" (табличная часть без строк), "col" (колонка строки; синоним – «Колонка (строка N,
// ТабличнаяЧасть)», поле – «ТабличнаяЧасть[N-1].Колонка», как путь сообщения). Строки записанного объекта и табличной
// части, строки которой код менял, неизвестны – ни пустой, ни колонок не дают.
func (e *Engine) NotFilled(st *base.State, m *Meta, names []base.Value, left []string) []startEmpty {
	rt := e.Rt()
	tsName := map[string]string{}
	for n := range m.TS.All() {
		tsName[py.Lower(n)] = n
	}
	var empty []startEmpty
	for _, nv := range names {
		n, ok := nv.(string)
		if !ok {
			continue
		}
		head, col, _ := strings.Cut(n, ".")
		if tn, ok := tsName[py.Lower(head)]; ok {
			tm, _ := m.TS.Get(tn)
			v, ok := st.Obj.Get(py.Lower(tn))
			if !ok {
				v = base.U
			}
			rows, unsure := e.Iterate(v, st)
			tsyn := tm.Synonym
			if tsyn == "" {
				tsyn = tn
			}
			if col == "" {
				if len(rows) == 0 && !unsure {
					empty = append(empty, startEmpty{tsyn, tn, "ts"})
				}
				continue
			}
			cn := col
			for c := range tm.Cols.All() {
				if py.Lower(c) == py.Lower(col) {
					cn = c
					break
				}
			}
			for i, r := range rows {
				if rt.Filled(e.Member(r, py.Lower(cn), cn, st), st) == false {
					syn := cn
					if a, ok := tm.Cols.Get(cn); ok && a != nil && a.Synonym != "" {
						syn = a.Synonym
					}
					empty = append(empty, startEmpty{syn + " (строка " + strconv.Itoa(i+1) + ", " + tsyn + ")",
						tn + "[" + strconv.Itoa(i) + "]." + cn, "col"})
				}
			}
			continue
		}
		l := py.Lower(n)
		v, ok := st.Obj.Get(base.Get(base.StdAlias, l, l))
		if ok && rt.Filled(v, st) == false {
			syn := n
			for x, a := range m.Attrs.All() {
				if py.Lower(x) == l {
					if a.Synonym != "" {
						syn = a.Synonym
					}
					break
				}
			}
			empty = append(empty, startEmpty{syn, n, "attr"})
		}
	}
	for _, n := range left {
		if !startObjPrefix(n) && rt.Filled(dictGetV(st.Mod, py.Lower(n)), st) == false {
			empty = append(empty, startEmpty{n, n, "attr"})
		}
	}
	return empty
}

// startSnapEq – (d, partial) == (d2, partial2) снимков clear_watch: списки – поэлементно (==).
func startSnapEq(a, b ClearSnap) bool {
	if a.Partial != b.Partial || len(a.Items) != len(b.Items) {
		return false
	}
	for i := range a.Items {
		if !base.Eq(a.Items[i], b.Items[i]) {
			return false
		}
	}
	return true
}

// PostingCheck – posting_check: Проверка заполнения, как её исполнит 1С при проведении, – у «Записать» проводимого
// документа её нет (write_object): на развилке пути и копии изменяемых данных прогона (base_isolate), без журнала и
// потока данных, работа – не в бюджет сценария; от неё в прогоне не остаётся ничего, кроме итога. → {"checked",
// "form", "empty", "no_rows" (нет – ключа нет), "cancel", "sure"} | nil – обработчики не исполнились до конца.
func (e *Engine) PostingCheck(st *base.State, m *Meta) *Dict {
	back := e.BaseIsolate()
	rt := e.Rt()
	saved, w0 := rt.Tok, e.Work()
	var mark *Quiet
	if e.Track {
		mark = e.QuietMark() // пример мастера: прочитанное проверкой мастеру не показывать
	}
	work := st.Fork()
	var res *Dict
	var err base.PyErr
	func() {
		defer func() {
			rt.Tok = saved
			e.Steps -= max(0, e.Work()-w0)
			if mark != nil {
				e.QuietBack(mark)
			}
			back()
		}()
		err = base.CatchAny(func() {
			rt.Tok = work.Tok
			watch := map[int64][]ClearSnap{}
			e.ClearWatch = watch
			var cancel, cancel2 base.Value
			var own *base.Coll
			var left []string
			var form int64
			work, cancel, cancel2, own, left, _, form = e.FillCheck(work, m, watch)
			res = e.checkedOf(work, m, own, left, watch, form, cancel, cancel2)
		})
	}()
	if err != nil {
		// проверка «как при проведении» не исполнилась: итога нет (неизвестно)
		e.Note("проверка заполнения при проведении не исполнена (" + err.PyType() + ": " + err.Error() + ")")
		return nil
	}
	return res
}

// checkedOf – checked_of: Итог проверки заполнения (fill_check с watch): что проверит платформа после обработчиков –
// posting_check. form – watch["\x00form"].
func (e *Engine) checkedOf(st *base.State, m *Meta, own *base.Coll, left []string, watch map[int64][]ClearSnap,
	form int64, cancel, cancel2 base.Value) *Dict {
	// что проверено: список перед очисткой – код проверил реквизиты сам (сообщения «Поле ... не заполнено») и очистил
	// список, чтобы платформа не проверяла второй раз; не очищал – список после обработчиков
	snaps := watch[own.UID]
	body := st.R(own)
	d, partial := startListItems(body), body.Partial != 0
	if len(snaps) > 0 {
		last := snaps[len(snaps)-1]
		d, partial = last.Items, last.Partial
		diverged := false
		for _, x := range snaps {
			if !startSnapEq(x, last) {
				diverged = true
				break
			}
		}
		if diverged || len(startListItems(body)) > 0 {
			partial = true // пути разошлись: на одном очищен, на другом – нет или другой список
		}
	}
	if len(watch[form]) > 0 {
		// список формы очистил код обработчика формы: проверку он сделал сам, что в ней осталось проверить – не видно
		partial = true
	}
	var names []string
	var nv []base.Value
	for _, x := range d {
		if s, ok := x.(string); ok {
			names = append(names, s)
			nv = append(nv, s)
		}
	}
	var formLeft []string
	for _, x := range left {
		if !startObjPrefix(x) {
			formLeft = append(formLeft, x)
		}
	}
	empty := e.NotFilled(st, m, nv, formLeft)
	var emp, noRows []string
	for _, x := range empty {
		if x.K != "ts" {
			emp = append(emp, x.N)
		} else {
			noRows = append(noRows, x.N)
		}
	}
	res := NewDict("checked", journalStrs(names), "form", journalStrs(formLeft), "empty", journalStrs(emp),
		"sure", !partial && len(names) == len(d))
	if len(noRows) > 0 {
		res.Set("no_rows", journalStrs(noRows)) // табличные части без строк
	}
	c := "неизвестно"
	if cancel == true || cancel2 == true {
		c = "Истина"
	} else if cancel == false && cancel2 == false {
		c = "Ложь"
	}
	res.Set("cancel", c)
	return res
}

// WriteCheck – write_check: Проверка заполнения при записи (fill_check); не прошла – write_fail. Под exact с журналом –
// и что проверила платформа после обработчиков (checked_of): у проведения документа – write_state["posting"] (как у
// «Записать»: posting_check), у справочника и другого объекта, который проверяется при записи, – write_state["checked"].
func (e *Engine) WriteCheck(st *base.State, m *Meta) *base.State {
	var watch map[int64][]ClearSnap
	if e.Exact && e.Trace != nil {
		watch = map[int64][]ClearSnap{}
		e.ClearWatch = watch
	}
	n0 := e.extMark()
	st, cancel, cancel2, own, left, empty, form := e.FillCheck(st, m, watch)
	e.extUnfilled(empty, cancel, cancel2) // (base.Ext) ext_unfilled.go
	// (base.Ext) обработчик проверки заполнения завершился исключением: запись обрывается, проверки по списку нет
	if watch != nil && !(base.Ext && e.raised(n0)) {
		key := "checked"
		if m.Kind == "Document" && m.Posting {
			key = "posting"
		}
		e.WriteState.Set(key, e.checkedOf(st, m, own, left, watch, form, cancel, cancel2))
	}
	if cancel == true || cancel2 == true {
		return e.WriteFail(st, "проверка заполнения: Отказ")
	}
	if len(empty) > 0 {
		if e.Trace != nil {
			func() {
				_, end := e.Stage("ПроверкаЗаполнения", "платформа")
				defer end()
				for _, x := range empty {
					text, fld := "Поле «"+x.N+"» не заполнено", x.F
					if x.K == "ts" {
						text = "Табличная часть «" + x.N + "» не заполнена"
					}
					if x.K == "attr" {
						fld = x.N
					}
					e.Trace.Message("проверка заполнения", text, SomeStr(fld), 0, "")
				}
			}()
		}
		bits := make([]string, len(empty))
		for i, x := range empty {
			bits[i] = "«" + x.N + "»"
		}
		return e.WriteFail(st, "не заполнено: "+strings.Join(bits, ", "))
	}
	return st
}

// loading – loading: Идёт запись сценария «записать обменом» (write="load", flows): ОбменДанными.Загрузка = Истина.
func (e *Engine) loading() bool {
	load := e.WriteAfter == "load" || e.Code != nil && e.Code.Load
	return load && e.Writing != ""
}

// WriteObj – write_obj: Данные формы – объект для его обработчиков записи: тип объекта и ОбменДанными (Загрузка – Ложь);
// у документа под exact с фактами о регистрах – наборы Движения (posting.go).
func (e *Engine) WriteObj(st *base.State, m *Meta) *base.State {
	ref, ok := base.KindRef.Get(m.Kind)
	if !ok {
		if ref, ok = extNoRef(m.Kind); !ok { // (base.Ext) обработка и отчёт: ext_direct.go
			py.Throw("KeyError", py.ReprStr(m.Kind))
		}
	}
	st.Put(st.Obj, "\x00type", strings.ReplaceAll(ref, "ссылка", "объект")+"."+startLowerName(m.Name))
	if !st.Obj.Has("обменданными") {
		st.Put(st.Obj, "обменданными", e.Rt().Pobj("exchange", []base.NV{{N: "Загрузка", V: e.loading()}}, false))
	}
	if m.Kind == "Document" && !st.Obj.Has("движения") && e.RecordsOn() {
		st.Put(st.Obj, "движения", e.DocRecords(st))
	}
	return st
}

// WriteRest – write_rest: Запись после проверки заполнения: ПередЗаписьюНаСервере, ПередЗаписью объекта; full – и
// дальше (write_object). Запись обменом (loading) – без событий формы.
func (e *Engine) WriteRest(st *base.State, wparams base.Value, full bool) *base.State {
	form := !e.loading()
	var cancel base.Value = false
	if form {
		st, cancel = e.FormEvent(st, "BeforeWriteAtServer", []base.Value{false, &base.Sp{Kind: "obj"}, wparams})
	}
	if cancel == true {
		return e.WriteFail(st, "ПередЗаписьюНаСервере: Отказ")
	}
	// у документа ПередЗаписью(Отказ, РежимЗаписи, РежимПроведения): режимы – из ПараметрыЗаписи (при записи без
	// проведения режим проведения неизвестен)
	doc := e.Meta.Kind == "Document"
	var post base.Value
	if doc {
		post = e.WritePosting(st, wparams)
	}
	vals := []base.Value{false}
	if doc {
		var p base.Value = base.U
		mode := e.WriteMode(st, wparams)
		if post != nil {
			p = post
		}
		vals = []base.Value{false, mode, p}
	}
	st, cancel = e.ObjectEvent(st, []string{"передзаписью", "beforewrite"}, vals)
	if cancel == true {
		return e.WriteFail(st, "ПередЗаписью объекта: Отказ")
	}
	if post != nil {
		// проводимый документ платформа записывает проведённым: в ПриЗаписи, ОбработкаПроведения и после – Проведен
		// (не присваивание кода: в журнал не идёт, итог проведения – событие write)
		st.Put(st.Obj, "проведен", true)
		e.AssignSeen("obj", "проведен")
	}
	if full {
		if ref, ok := dictGetV(st.Obj, "ссылка").(*base.Ref); ok && ref.New {
			// ссылку новый объект получает при записи: в ПриЗаписи и после неё она заполнена; объект создан в этом
			// прогоне – в регистрах по ней только то, что записал сам прогон (born, q_unwritten); при проведении
			// платформа пишет ещё движения – их регистры неизвестны (movements_touched), остальные – как при записи
			n, ok := startName(e.WriteMode(st, wparams))
			born := ok && (n == "запись" || n == "write" || n == "проведение" || n == "posting")
			r := &base.Ref{Kind: "filled", Type: ref.Type, Born: born}
			st.Put(st.Obj, "ссылка", r)
			e.Params.Set("ключ", r)
		}
		if n, _ := startName(e.WriteMode(st, wparams)); e.Exact && n == "отменапроведения" {
			// отмена проведения: ОбработкаУдаленияПроведения(Отказ) до ПриЗаписи; документ не проведён, движения
			// платформа очищает (их ядро не ведёт – неизвестны)
			st, cancel = e.ObjectEvent(st, []string{"обработкаудаленияпроведения", "undoposting"}, []base.Value{false})
			if cancel == true {
				return e.WriteFail(st, "ОбработкаУдаленияПроведения: Отказ")
			}
			st.Put(st.Obj, "проведен", false)
			e.AssignSeen("obj", "проведен")
			e.MovementsTouched(nil)
		}
		st, cancel = e.ObjectEvent(st, []string{"призаписи", "onwrite"}, []base.Value{false})
		if cancel == true {
			return e.WriteFail(st, "ПриЗаписи объекта: Отказ")
		}
		if post != nil {
			// проведение: ОбработкаПроведения(Отказ, РежимПроведения); движения ядро без режима movements не ведёт – они
			// неизвестны; в режиме – наборы регистров документа, после него платформа пишет наборы (mov_finish). Вне
			// режима под exact с фактами о регистрах наборы Движения ведёт posting.go: подписки на ОбработкаПроведения
			// и запись наборов платформой
			if e.Movements {
				e.MovColl(st)
				func() {
					e.MovPosting = true
					defer func() { e.MovPosting = false }()
					st, cancel = e.ObjectEvent(st, []string{"обработкапроведения", "posting"}, []base.Value{false, post})
				}()
				if cancel != true {
					e.MovFinish(st)
				}
			} else {
				e.MovementsTouched(nil)
				if e.RecordsOn() {
					st, cancel = e.PostDocument(st, post)
				} else {
					st, cancel = e.ObjectEvent(st, []string{"обработкапроведения", "posting"}, []base.Value{false, post})
				}
			}
			if cancel == true {
				return e.WriteFail(st, "ОбработкаПроведения: Отказ")
			}
		}
		if form {
			st, cancel = e.FormEvent(st, "OnWriteAtServer", []base.Value{false, &base.Sp{Kind: "obj"}, wparams})
			if cancel == true {
				return e.WriteFail(st, "ПриЗаписиНаСервере: Отказ")
			}
			st = e.FormEventPlain(st, "AfterWriteAtServer", []base.Value{&base.Sp{Kind: "obj"}, wparams})
			st = e.FormEventPlain(st, "AfterWrite", []base.Value{wparams})
		}
	}
	e.WriteState.Set("written", true)
	if e.Trace != nil {
		e.Trace.Write(e.startWhat(), true, "", dictGet(e.WriteState, "posting"), dictGet(e.WriteState, "checked"))
	}
	return st
}

// WriteFail – write_fail.
func (e *Engine) WriteFail(st *base.State, why string) *base.State {
	if raised := dictGet(e.WriteState, "raised"); raised != nil {
		e.WriteState.Delete("raised")
		if truthy(raised) {
			why = strings.ReplaceAll(why, ": Отказ", ": исключение")
		}
	}
	e.WriteState.Set("fail", why)
	e.Note("запись не записана (" + why + ")")
	if e.Trace != nil {
		e.Trace.Write(e.startWhat(), false, why, dictGet(e.WriteState, "posting"), dictGet(e.WriteState, "checked"))
	}
	return st
}

// FormEvent – form_event: Обработчики события формы (Отказ – первый параметр) → (путь после них, Отказ: Истина / Ложь /
// неизвестно).
func (e *Engine) FormEvent(st *base.State, event string, args []base.Value) (*base.State, base.Value) {
	if e.Code != nil {
		return st, args[0] // объект пишет код (code_scenario): формы нет
	}
	cancel, saved := args[0], e.HasCancel
	e.HasCancel = false // Отказ записи не обрывает путь: его итог решает вызывающий
	defer func() { e.HasCancel = saved }()
	stg, end := e.Stage(startStage(event), "форма")
	defer end()
	for _, h := range e.Form.Handlers(event, e.Procs.Has) {
		if !e.startHas(h) {
			continue
		}
		vals := append([]base.Value{cancel}, args[1:]...)
		var out []base.Value
		_, st, out = e.RunChain(e.FormCtx, py.Lower(h), vals, st, true)
		if len(out) > 0 && out[0] != base.Missing {
			cancel = out[0]
		}
	}
	if stg != nil && cancel != false {
		stg.Set("outcome", NewDict("Отказ", e.Trace.Value(cancel)))
	}
	return st, cancel
}

// FormEventPlain – form_event_plain: Обработчики события формы без Отказа (ПослеЗаписиНаСервере, ПослеЗаписи) → путь
// после них.
func (e *Engine) FormEventPlain(st *base.State, event string, args []base.Value) *base.State {
	if e.Code != nil {
		return st
	}
	saved := e.HasCancel
	e.HasCancel = false
	defer func() { e.HasCancel = saved }()
	_, end := e.Stage(startStage(event), "форма")
	defer end()
	vals := append([]base.Value{}, args...)
	for _, h := range e.Form.Handlers(event, e.Procs.Has) {
		if e.startHas(h) {
			var out []base.Value
			_, st, out = e.RunChain(e.FormCtx, py.Lower(h), vals, st, true)
			if out != nil && len(out) == len(vals) {
				vals = append([]base.Value{}, out...)
			}
		}
	}
	return st
}

// startRefuseCut – _REFUSE_CUT: события записи объекта, путь которых с Отказ = Истина дальше записи не идёт (cutRefused);
// проверки заполнения – нет: после её Отказа платформа ещё проверяет реквизиты по списку, который обработчик менял.
var startRefuseCut = map[string]bool{"передзаписью": true, "призаписи": true, "обработкапроведения": true,
	"обработкаудаленияпроведения": true}

// startCancelArgs – [("n", "\x00отказ")] + [None] * (k - 1): параметры события, первый – Отказ.
func startCancelArgs(k int) []bsl.Expr {
	a := make([]bsl.Expr, k)
	a[0] = &bsl.N{Key: "\x00отказ", Name: "\x00отказ"}
	return a
}

// startFrameCancel – st.frames[-1].get("\x00отказ", U).
func startFrameCancel(st *base.State) base.Value {
	if x, ok := st.FrameAt(st.NFrames() - 1).Get("\x00отказ"); ok {
		return x
	}
	return base.U
}

// cutRefused – cut_refused: Обработчик записи объекта (_REFUSE_CUT) под exact: путь, на котором к выходу Отказ = Истина,
// дальше записи не идёт, как в 1С (после ПередЗаписью с отказом нет ПриЗаписи и проведения, Записать() вызывающего –
// исключение), – обрывается, как путь обработчика открытия с отказом (run_proc, handler), а не сливается с остальными:
// иначе то, что код ставит после проверки с отказом (ДополнительныеСвойства), дальше «при некоторых данных». В прогоне
// «из кода» – и когда отказ ставит вложенная процедура, которой Отказ передан по ссылке (вынесенная проверка,
// cancel_ref): иначе перенос проверки в функцию менял бы итог сравнения до и после правки. Отказали все пути – Отказ
// Истина. → оборван ли путь с отказом.
func (e *Engine) cutRefused(ctx *base.ModuleCtx, key string, st *base.State, vals []base.Value) bool {
	cancel, depth, exits, exitFo, has, cut, alias := e.Cancel, e.HandlerDepth, e.Exits, e.ExitFo, e.HasCancel, e.WriteCut,
		e.CancelAlias
	e.HasCancel, e.WriteCut, e.Exits, e.ExitFo, e.CancelAlias = true, true, NewSet[string](), NewSet[string](),
		map[int]string{}
	defer func() {
		e.Cancel, e.HandlerDepth, e.Exits, e.ExitFo, e.HasCancel, e.WriteCut, e.CancelAlias = cancel, depth, exits, exitFo,
			has, cut, alias
	}()
	e.ForeignH(ctx, key, startCancelArgs(len(vals)), st, append([]base.Value{}, vals...), 0, true)
	return e.Exits.Has("Отказ")
}

func (e *Engine) extCodePosting() bool {
	return base.Ext && e.Movements && e.Code != nil && e.Code.Op == "post"
}

// raised – raised: Под exact и в ПередЗаписью при проведении кодом исключение обработчика объекта или подписки
// (событие журнала с n0, не «может быть» и не внутри Попытка) прерывает запись (write_fail – «исключение»).
func (e *Engine) raised(n0 int) bool {
	if e.Trace == nil || !(e.Exact || e.extCodePosting()) {
		return false
	}
	found := false
	for _, ev := range e.Trace.Events[n0:] {
		if ev.Kind == "raise" && ev.Maybe == 0 && !truthy(dictGet(ev.Data, "caught")) &&
			(e.Exact || dictGet(ev.Data, "text") != nil && !truthy(dictGet(ev.Data, "assumed"))) {
			found = true
			break
		}
	}
	if !found {
		return false
	}
	if e.WriteState == nil {
		e.WriteState = NewDict("written", false, "fail", "")
	}
	e.WriteState.Set("raised", true)
	return true
}

// subscriptionsEvent – subscriptions_event: Подписки на событие объекта (Источник, затем параметры события vals) после
// обработчика модуля; порядок между подписками платформа не определяет – по имени подписки. refusable – первый
// параметр события – Отказ (у ОбработкаЗаполнения его нет): платформа зовёт подписки, пока Отказ не Истина; Отказ
// неизвестен – подписки исполняются «при некоторых данных» (на копии пути, как ветка по неизвестному условию). Этап
// журнала «<Событие>: подписка <Имя>». → (путь, Отказ).
func (e *Engine) subscriptionsEvent(st *base.State, keys []string, vals []base.Value, refusable bool) (*base.State,
	base.Value) {
	fn, _ := dictGet(e.Facts, "subscriptions").(func(string) []source.Subscription)
	var subs []source.Subscription
	for _, s := range fn(e.Meta.Kind + "Object." + startNameText(e.Meta.Name)) {
		if slices.Contains(keys, py.Lower(s.Event)) {
			subs = append(subs, s)
		}
	}
	var cancel base.Value = false
	if refusable {
		cancel = vals[0]
	}
	if len(subs) == 0 {
		return st, cancel
	}
	unsure := cancel != false
	run := st
	if unsure {
		run = st.Fork()
		e.Uncertain++
	}
	func() {
		defer func() {
			if unsure {
				e.Uncertain--
			}
		}()
		for _, s := range subs {
			if cancel == true {
				break
			}
			ctx := e.Module("common", "", s.Module)
			proc := py.Lower(s.Proc)
			if ctx == nil || !ctx.Has(proc, false) {
				e.Note("подписка " + s.Name + ": нет обработчика " + s.Module + "." + s.Proc)
				continue
			}
			if refusable {
				fr := &base.Vars{}
				fr.Set("\x00отказ", cancel)
				run.Push(fr)
			}
			func() {
				stg, end := e.Stage(startStage(keys[0])+": подписка "+s.Name, "подписка")
				defer end()
				if !refusable {
					e.Foreign(ctx, proc, make([]bsl.Expr, len(vals)+1), run,
						append([]base.Value{&base.Sp{Kind: "obj"}}, vals...), 0)
					return
				}
				a := make([]bsl.Expr, len(vals)+1)
				a[1] = &bsl.N{Key: "\x00отказ", Name: "\x00отказ"}
				e.Foreign(ctx, proc, a, run, append([]base.Value{&base.Sp{Kind: "obj"}, cancel}, vals[1:]...), 0)
				cancel = startFrameCancel(run)
				if stg != nil && cancel != false {
					stg.Set("outcome", NewDict("Отказ", e.Trace.Value(cancel)))
				}
			}()
			if refusable {
				run.Pop()
			}
		}
	}()
	if !unsure {
		return run, cancel
	}
	// не отказано до подписок – путь подписок, отказано – путь без них (Отказ – Истина)
	return e.Join(st, run), e.Rt().Jv(true, cancel)
}

// ---------- объект пишет код ----------

// startCodeOps – CODE_OPS: операция платформы, которую делает код, – подпись этапа журнала.
var startCodeOps = map[string]string{"write": "запись", "post": "проведение", "unpost": "отмена проведения",
	"mark": "пометка на удаление", "check": "проверка заполнения", "call": "вызов"}

// CodeScenario – code_scenario: Объект пишет код, а не форма (e.Code – контекст вызывающего, flows): форма не открыта,
// её события не идут; новый объект заполняется только по Заполнить() (Fill "true" – ДанныеЗаполнения Неопределено,
// "data" – неизвестны), Rest "unknown" – код заполняет его и непрозрачно: незаданное неизвестно. Код ставит
// ОбменДанными.Загрузка (Load), ДополнительныеСвойства (Props), зовёт методы модуля объекта (Calls: Отказ – Ложь,
// остальные параметры неизвестны) и делает операцию платформы (Op): "write" – Записать(), "post" –
// Записать(РежимЗаписиДокумента.Проведение), "unpost" – Записать(РежимЗаписиДокумента.ОтменаПроведения), "mark" –
// УстановитьПометкуУдаления(Истина) (проведённый документ (Posted) – с отменой проведения, как у платформы), "check" –
// ПроверитьЗаполнение() (без записи), "call" – только методы объекта, без записи. → путь после операции.
func (e *Engine) CodeScenario(st *base.State) *base.State {
	c, m, rt := e.Code, e.Meta, e.Rt()
	op := c.Op
	if op == "" {
		op = "write"
	}
	st = e.WriteObj(st, m)
	st.Put(st.Obj, "обменданными", rt.Pobj("exchange", []base.NV{{N: "Загрузка", V: c.Load}}, false))
	if c.Rest == "unknown" && !e.Existing {
		// код заполняет новый объект непрозрачно (Заполнить(Данные), ЗаполнитьЗначенияСвойств, передаёт в процедуру):
		// чего не задали данные сценария и заполнение, – неизвестно, а не пусто
		for _, n := range m.Attrs.Keys() {
			k := py.Lower(n)
			if !e.Given.Has(k) && rt.Filled(dictGetV(st.Obj, k), st) != true {
				st.Put(st.Obj, k, base.U)
			}
		}
		for _, ts := range m.TS.Keys() {
			k := py.Lower(ts)
			if sp, ok := dictGetV(st.Obj, k).(*base.Sp); ok && !e.Given.Has(k) && sp.Kind == "table" {
				st.Put(st.Obj, k, &base.Sp{Kind: "tablex", Name: ts})
			}
		}
	}
	for _, ts := range m.TS.Keys() {
		// табличная часть, которую заполнение сделало неизвестной (Заполнить(Данные) с неизвестными данными), –
		// табличная часть с неизвестными строками, а не значение неизвестного вида: индекс по ней «может упасть»
		if k := py.Lower(ts); dictGetV(st.Obj, k) == base.U {
			st.Put(st.Obj, k, &base.Sp{Kind: "tablex", Name: ts})
		}
	}
	if props, ok := dictGetV(st.Obj, "дополнительныесвойства").(*base.Coll); ok && c.Props != nil {
		for k, v := range c.Props.All() {
			st.W(props).P().Set(py.Lower(k), base.E(k, rt.PlainIn(v)))
		}
	}
	posting := m.Kind == "Document" && m.Posting
	if c.Posted && posting && e.Existing {
		st.Put(st.Obj, "проведен", true)
	}
	for _, name := range c.Calls {
		st = e.codeCall(st, name)
	}
	if op == "call" {
		return st
	}
	e.WriteState = NewDict("written", false, "fail", "")
	if op == "check" {
		return e.WriteCheck(st, m)
	}
	if op == "mark" {
		st.Put(st.Obj, "пометкаудаления", true)
		// пометка проведённого документа отменяет проведение: запись в режиме отмены проведения
		if posting && dictGetV(st.Obj, "проведен") == true {
			op = "unpost"
		}
	}
	e.Writing = "true"
	defer func() { e.Writing = "" }()
	mode := ""
	if (op == "post" || op == "unpost") && posting {
		mode = op
	}
	if base.Ext && !e.Exact && mode == "post" {
		// (base.Ext) проведение из кода вне exact (engine repost --code) 1С исполняет до конца, как «Провести» сценария:
		// вложенным вызовам – остаток бюджета вызова верхнего уровня (ForeignH), а не урезанный по уровню
		e.Writing = "post"
	}
	return e.WriteObject(st, true, nil, mode)
}

// codeCall – code_call: code_scenario: код зовёт метод модуля объекта до операции (СформироватьДвижения... перед
// Записать()) → путь.
func (e *Engine) codeCall(st *base.State, name string) *base.State {
	if base.Ext { // (base.Ext) процедура общего модуля или модуля менеджера напрямую – ext_direct.go
		if got, ok := e.extDirectCall(st, name); ok {
			return got
		}
	}
	ctx := e.Module("object", e.Meta.Kind, startModName(e.Meta.Name))
	key := py.Lower(name)
	if ctx == nil || !ctx.Has(key, false) {
		e.Note("код зовёт " + name + ": в модуле объекта нет")
		return st
	}
	p, ok := ctx.Procs.Get(key)
	if !ok {
		py.Throw("KeyError", py.ReprStr(key))
	}
	ast, err := p.AST()
	if err != nil {
		startThrow(err)
	}
	vals := make([]base.Value, len(ast.Params))
	for i, x := range ast.Params {
		if x.Key == "отказ" || x.Key == "cancel" {
			vals[i] = false
		} else {
			vals[i] = base.U
		}
	}
	_, end := e.Stage("Вызов из кода: "+p.Name, "объект")
	defer end()
	e.Foreign(ctx, key, make([]bsl.Expr, len(vals)), st, vals, 0)
	return st
}
