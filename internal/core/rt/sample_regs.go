// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/rt/sample_regs.py
package rt

import (
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Пример мастера: регистр, в который код записал набор записей (Регистры....Имя.СоздатьНаборЗаписей(), Движения
// документа), лежит в базе примера записями, которые записал код, – как в базе 1С после этих записей. Запись набора –
// как у платформы: Записать(Замещение = Истина) заменяет записи регистра, которые отбирает Отбор набора (у движений
// документа – Регистратор), без отбора – все записи регистра; Замещение = Ложь – добавляет. Прочитать набора с отбором –
// записи базы, которые он отбирает; запросы к основной таблице такого регистра исполняются по его записям (qFromKnown,
// qSrc). Записи неизвестны (поле записи или отбор неизвестны, набор прочитан неизвестным, запись под неизвестным
// условием или в откаченном вызове) – записи регистра в базе примера неизвестны (nil), запросы к нему – как раньше.
// Регистр, в который код не писал, – как раньше (примерные записи; кеш, который код пишет сам, – пуст). Записи
// менеджера записи (reg_write) – отдельно, как раньше.

// baseRows – записи регистра базы примера: [{поле: значение}]; nil – неизвестны (None), пустой не-nil – записей нет.
type baseRows = []*py.Dict[string, base.Value]

// sampleRegsState – поля раздела sample_regs (ленивые атрибуты Python).
type sampleRegsState struct {
	// BaseNew – base_new: база с историей – новая (base_history): регистр, в который код не писал, пуст
	BaseNew bool
	// BasePosted – base_posted: код проводил объект набора примера (setobj_post) – записи регистров базы видны
	BasePosted bool
	// HistoryRun – history_run: идёт история базы примера – примерных записей запросы не берут (q_run_plan)
	HistoryRun bool
	// BaseRegs – base_regs: записи регистров базы примера: (вид, имя в нижнем регистре) → записи | nil – неизвестны
	BaseRegs *py.Dict[Key2, baseRows]
	// baseRegLog – base_reg_log: регистры по порядку записи (baseRegForget – откат вызова)
	baseRegLog []Key2
	// BaseRegWhy – base_reg_why: почему записи регистра неизвестны (первая причина); nil – нет
	BaseRegWhy *py.Dict[Key2, string]
	// BaseConsts – base_consts: константы, которые записал код в базе примера (Константы.Имя.Установить); nil – нет
	BaseConsts *py.Dict[string, base.Value]
	// NewRefs – new_refs: ссылок новых объектов примера (calls)
	NewRefs int
	// recrowFields – _recrow_fields: поля новой записи набора по регистру (recrowNew)
	recrowFields map[Key2][]base.NV
	// foStoreCache – _fo_store (foStore); nil – не прочитан
	foStoreCache *py.Dict[string, [2]string]
}

// historyMemo – памятка истории базы примера (base_history: keep, notes, shared) – общая для повторов исполнения
// формы (Shared.History; в Python – Engine.mods[_HISTORY_MEMO]).
type historyMemo struct {
	keep   historyKeep
	notes  []string
	shared historyShared
}

// historyKeep – _HISTORY_KEEP: что история базы примера оставляет сценарию: база – наборы и записи примера, записи
// регистров.
type historyKeep struct {
	RecSets    *py.Dict[RecSetKey, *Dict]
	RecInfo    *py.Dict[Key2, *Dict]
	RecPres    *py.Dict[Key2, string]
	SrcVals    *py.Dict[SrcValKey, base.Value]
	BaseRegs   *py.Dict[Key2, baseRows]
	RegRows    *py.Dict[string, []*py.Dict[string, base.Value]]
	RecVals    *Set[Key2]
	BaseNew    bool
	BaseRegWhy *py.Dict[Key2, string]
	BaseConsts *py.Dict[string, base.Value]
	NewRefs    int
}

// historyShared – _HISTORY_SHARED: данные прогона, общие у истории со сценарием (BaseIsolate их не откатывает), которые
// история меняет: памятка истории несёт их итог (historyApply) – иначе база из памятки давала бы другой сценарий, чем
// исполненная. Bases – базы примера после создания, которые история создала по ходу.
type historyShared struct {
	Pretty      map[Key2]string
	Over        *py.Dict[string, int]
	SrcAnswers  *py.Dict[string, any]
	RecData     *py.Dict[string, []any]
	Demand      *py.Dict[string, []any]
	WholeKnown  *py.Dict[string, *Dict]
	Derived     *Set[string]
	SettingData map[string]any
	Bases       *py.Dict[Key2, *Dict]
}

// FirstStart – FIRST_START (base.py): параметры работы программы, которые первый запуск базы записывает в регистр
// сам (соглашение БСП): «Регистр» → (поле имени, поле хранилища, [(имя, значение)]).
var FirstStart = []struct {
	Obj, Name, Store string
	Params           []base.NV
}{{"РегистрСведений.ПараметрыРаботыПрограммы", "ИмяПараметра", "ХранилищеПараметра",
	[]base.NV{{N: "СтандартныеПодсистемы.БазоваяФункциональность.ИдентификаторыОбъектовМетаданных", V: true}}}}

// baseVt – _BASE_VT: виртуальные таблицы регистров базы примера, которые исполнитель считает по записям (BaseRegVt).
// srRegKeys – _REG_KEYS: записи примера регистров, которые лежат в базе до истории («РегистрСведений.Имя»,
// «РегистрНакопления.Имя», historyReg): начало ключа → вид регистра.
var srRegKeys = map[string]string{"регистрсведений.": "InformationRegister", "informationregister.": "InformationRegister",
	"регистрнакопления.": "AccumulationRegister", "accumulationregister.": "AccumulationRegister"}

var baseVt = map[Key2]string{{"AccumulationRegister", "остатки"}: "bal", {"AccumulationRegister", "balance"}: "bal",
	{"AccumulationRegister", "обороты"}: "turn", {"AccumulationRegister", "turnovers"}: "turn",
	{"AccumulationRegister", "остаткииобороты"}: "balturn", {"AccumulationRegister", "balanceandturnovers"}: "balturn",
	{"InformationRegister", "срезпоследних"}: "last", {"InformationRegister", "slicelast"}: "last",
	{"InformationRegister", "срезпервых"}: "first", {"InformationRegister", "slicefirst"}: "first"}

// srUnsure – _unsure: значение неизвестно (U, «может быть», объект неизвестного вида).
func srUnsure(x base.Value) bool {
	switch v := x.(type) {
	case *base.Some, *base.Maybe:
		return true
	case *base.Coll:
		return v.Kind == "?"
	}
	return x == base.U
}

// ---------- отбор набора записей ----------

// recfilterEq – ВидСравнения.Равно.
func recfilterEq() *base.SysVal {
	return &base.SysVal{Enum: "видсравнения", Name: "равно"}
}

// RecfilterNew – recfilter_new: Отбор набора записей регистра (свойство Отбор): элементы – по полям, создаются при
// первом обращении (Отбор.Поле); fixed – {поле: (Имя, значение)} – установленные сразу (Регистратор у движений
// документа); nil – нет.
func (e *Engine) RecfilterNew(fixed *py.Dict[string, base.NV]) *base.Coll {
	rt := e.Rt()
	flt := rt.Pobj("recfilter", nil, false)
	for low, nv := range fixed.All() {
		it := rt.Pobj("recfilteritem", []base.NV{{N: "Имя", V: nv.N}, {N: "Значение", V: nv.V},
			{N: "Использование", V: true}, {N: "ВидСравнения", V: recfilterEq()}}, false)
		flt.B.P().Set(low, base.E(nv.N, it))
	}
	return flt
}

// RecfilterItem – recfilter_item: Отбор.Поле – элемент отбора по полю (новый – не используется, значение не задано).
func (e *Engine) RecfilterItem(flt *base.Coll, key, text string, st *base.State) base.Value {
	if en, ok := st.R(flt).P().Get(key); ok {
		return en.V
	}
	it := e.Rt().Pobj("recfilteritem", []base.NV{{N: "Имя", V: text}, {N: "Значение", V: nil},
		{N: "Использование", V: false}, {N: "ВидСравнения", V: recfilterEq()}}, false)
	st.W(flt).P().Set(key, base.E(text, it))
	return it
}

// RecfilterMethod – recfilter_method: методы отбора набора записей: Количество, Сбросить; элемента отбора –
// Установить(Значение, Использование).
func (e *Engine) RecfilterMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	if c.Kind == "p:recfilteritem" {
		if key == "установить" || key == "set" {
			b := st.W(c).P()
			var val base.Value
			if len(v) > 0 {
				val = v[0]
			}
			var use base.Value = true
			if len(v) > 1 {
				use = v[1]
			}
			b.Set("значение", base.E(srEntryName(b, "значение"), val))
			b.Set("использование", base.E(srEntryName(b, "использование"), use))
			return nil
		}
		return base.U
	}
	switch key {
	case "количество", "count":
		n := 0
		for k := range st.R(c).P().All() {
			if !strings.HasPrefix(k, "\x00") {
				n++
			}
		}
		return int64(n)
	case "сбросить", "reset":
		for k, en := range st.R(c).P().Copy().All() {
			if !strings.HasPrefix(k, "\x00") {
				st.W(en.V.(*base.Coll)).P().Set("использование", base.E("Использование", false))
			}
		}
		return nil
	}
	return base.U
}

// srEntryName – b.d[key][0]: имя свойства (нет – KeyError, как у Python).
func srEntryName(b *base.Props, key string) string {
	en, ok := b.Get(key)
	if !ok {
		py.Throw("KeyError", py.ReprStr(key))
	}
	return en.Name
}

// RecfilterValues – recfilter_values: Отбор набора → {поле в нижнем регистре: значение} используемых элементов | nil –
// отбор неизвестен (значение, использование или вид сравнения неизвестны; вид сравнения не «Равно»).
func (e *Engine) RecfilterValues(flt base.Value, st *base.State) *py.Dict[string, base.Value] {
	c, ok := flt.(*base.Coll)
	if !ok || c.Kind != "p:recfilter" {
		if flt == nil || flt == base.U {
			return py.NewDict[string, base.Value]()
		}
		return nil
	}
	out := py.NewDict[string, base.Value]()
	for k, en := range st.R(c).P().All() {
		if strings.HasPrefix(k, "\x00") {
			continue
		}
		use := base.Prop(en.V, "использование", base.U, st)
		if use == false {
			continue
		}
		cmp := base.Prop(en.V, "видсравнения", base.U, st)
		val := base.Prop(en.V, "значение", base.U, st)
		sv, isSys := cmp.(*base.SysVal)
		if use != true || !(isSys && sv.Name == "равно") || srUnsure(val) {
			return nil
		}
		out.Set(k, val)
	}
	return out
}

// ---------- набор записей регистра ----------

// RecsetProps – recset_props: свойства нового набора записей регистра в примере мастера: Отбор (fixed – установленные
// поля), Дополнительные свойства, ОбменДанными (Загрузка – Ложь), Модифицированность.
func (e *Engine) RecsetProps(fixed *py.Dict[string, base.NV]) []base.NV {
	rt := e.Rt()
	flt := e.RecfilterNew(fixed)
	extra := rt.Empty("struct")
	ex := rt.Pobj("exchange", []base.NV{{N: "Загрузка", V: false}}, false)
	return []base.NV{{N: "Отбор", V: flt}, {N: "ДополнительныеСвойства", V: extra}, {N: "ОбменДанными", V: ex},
		{N: "Модифицированность", V: false}}
}

// RecsetProp – recset_prop: свойство набора записей в модуле набора без «ЭтотОбъект.» (Отбор, ДополнительныеСвойства
// ...) | base.Missing.
func RecsetProp(key string, st *base.State) base.Value {
	x, _ := st.Obj.Get("\x00this")
	this, ok := x.(*base.Coll)
	if !ok || this.Kind != "p:recset" {
		return base.Missing
	}
	en, ok := st.R(this).P().Get(key)
	if ok && !strings.HasPrefix(key, "\x00") {
		return en.V
	}
	return base.Missing
}

// RecsetWrite – recset_write: Записать(Замещение) набора записей регистра в примере мастера, как у платформы:
// ПередЗаписью(Отказ, Замещение) модуля набора записей (Отказ – исключение «не удалось записать»), записи – в базу
// примера (baseRegWrite), ПриЗаписи(Отказ, Замещение); обработчики – на одном пути (ДополнительныеСвойства набора
// между ними), записи набора – как после ПередЗаписью. Загрузка (ОбменДанными) – без обработчиков.
func (e *Engine) RecsetWrite(c *base.Coll, st *base.State, recs []*py.Dict[string, base.Value], replace base.Value,
	sure bool, why string) {
	rt := e.Rt()
	d := st.R(c).P()
	reg := recHidden(d, "\x00reg").(Key2)
	ctx := e.Module("recordset", reg[0], e.MetaProper(reg[0], reg[1], reg[1]))
	var ex base.Value
	if en, ok := d.Get("обменданными"); ok {
		ex = en.V
	}
	load := false
	if exc, ok := ex.(*base.Coll); ok {
		load = base.Prop(exc, "загрузка", false, st) == true
	}
	var events []string
	if !load && ctx != nil {
		for _, k := range []string{"передзаписью", "призаписи"} {
			if ctx.Has(k, false) {
				events = append(events, k)
			}
		}
	}
	var work *base.State
	if len(events) > 0 {
		work = st.Fork()
		work.SetFrames([]*base.Vars{rt.NewVars(nil)})
		work.Mod, work.Items = rt.NewVars(nil), rt.NewVars(nil)
		obj := rt.NewVars(nil)
		obj.Set("\x00this", c)
		work.Obj = obj
	}
	if slices.Contains(events, "передзаписью") {
		if e.recsetEvent(ctx, "передзаписью", replace, work) == true {
			e.Note("набор записей не записан: ПередЗаписью – Отказ")
			panic(&base.Raise{What: "записать"})
		}
		b := work.R(c).P()
		// записи – как после ПередЗаписью: и набор строк, и поля записей (Запись.Поле = ... в цикле по ЭтотОбъект)
		rows, isTuple := recHidden(b, "\x00rows").(base.Tuple)
		recs = []*py.Dict[string, base.Value]{}
		if isTuple {
			for _, r := range rows {
				rec := py.NewDict[string, base.Value]()
				for k, en := range work.R(r.(*base.Coll)).P().All() {
					if !strings.HasPrefix(k, "\x00") {
						rec.Set(k, en.V)
					}
				}
				recs = append(recs, rec)
			}
		}
		unsure := false
		for _, rec := range recs {
			for _, x := range rec.Values() {
				if srUnsure(x) {
					unsure = true
				}
			}
		}
		sure = sure && isTuple && !b.Has("\x00read") && !unsure
		d = b
	}
	var flt base.Value
	if en, ok := d.Get("отбор"); ok {
		flt = en.V
	}
	fst := st
	if work != nil {
		fst = work
	}
	e.baseRegWrite(reg, e.RecfilterValues(flt, fst), recs, replace, sure, why)
	if slices.Contains(events, "призаписи") && e.recsetEvent(ctx, "призаписи", replace, work) == true {
		e.Note("набор записей не записан: ПриЗаписи – Отказ")
		panic(&base.Raise{What: "записать"})
	}
}

// recsetEvent – recset_event: обработчик модуля набора записей (ПередЗаписью, ПриЗаписи) на пути work → Отказ.
func (e *Engine) recsetEvent(ctx *base.ModuleCtx, key string, replace base.Value, work *base.State) base.Value {
	fr := &base.Vars{}
	fr.Set("\x00отказ", false)
	work.Push(fr)
	defer work.Pop()
	a := []bsl.Expr{&bsl.N{Key: "\x00отказ", Name: "\x00отказ"}, nil}
	e.Foreign(ctx, key, a, work, []base.Value{false, replace}, 0)
	got, ok := work.FrameAt(work.NFrames() - 1).Get("\x00отказ")
	if !ok {
		return base.U
	}
	return got
}

// RecrowNew – recrow_new: новая запись набора записей регистра reg в примере мастера, как у платформы: все поля
// регистра (стандартные, измерения, ресурсы, реквизиты – regUnloadCols) – пустыми значениями своих типов, Активность –
// Истина; values – [(Имя, значение)] поверх (Загрузить, Прочитать). Метаданных нет – только values.
func (e *Engine) RecrowNew(reg Key2, values []base.NV) *base.Coll {
	return e.recrowNew(reg, values, false)
}

func (e *Engine) recrowNew(reg Key2, values []base.NV, keepNull bool) *base.Coll {
	if e.recrowFields == nil {
		e.recrowFields = map[Key2][]base.NV{}
	}
	fields, ok := e.recrowFields[reg]
	if !ok {
		fields = []base.NV{}
		for _, c := range e.regUnloadCols(reg) {
			if c.name == "МоментВремени" {
				continue
			}
			var v base.Value = true
			if c.name != "Активность" {
				v = e.Rt().Default(c.td)
			}
			fields = append(fields, base.NV{N: c.name, V: v})
		}
		e.recrowFields[reg] = fields
	}
	row := e.Rt().Pobj("recrow", fields, false)
	p := row.B.P()
	for _, nv := range values {
		low := py.Lower(nv.N)
		cur, has := p.Get(low)
		if nv.V == base.NULL && has && !keepNull {
			continue // NULL поле записи не принимает – пустое значение типа поля
		}
		if base.Ext && nv.V == nil && has && cur.V != nil && low != "активность" {
			// (base.Ext) Неопределено поле одного типа приводит к пустому значению типа, как реквизит объекта
			// (ext_attr_undef.go): ERP 2.6.1 пишет «НЕОПРЕДЕЛЕНО КАК ОбъектРасчетов» в движения ДС кассового ордера,
			// в записи 1С – пустая ссылка; составной тип (пустого значения нет) – как раньше
			continue
		}
		name := nv.N
		if has {
			name = cur.Name
		}
		p.Set(low, base.E(name, nv.V))
	}
	return row
}

// ---------- записи регистров базы примера ----------

// baseRegWrite – base_reg_write: Записать() набора записей регистра reg ((вид, имя в нижнем регистре)) в базе
// примера: flt – отбор набора ({поле: значение} | nil – неизвестен), recs – записи [{поле: значение}], replace –
// Замещение (Истина / Ложь / неизвестно), sure – записи набора известны. Поля отбора, которых нет у записи, – из отбора
// (как у платформы: Регистратор движений).
func (e *Engine) baseRegWrite(reg Key2, flt *py.Dict[string, base.Value], recs []*py.Dict[string, base.Value],
	replace base.Value, sure bool, how string) {
	e.Eff++
	if sv, ok := replace.(*base.SysVal); ok && sv.Enum == "режимзамещения" {
		// Записать(РежимЗамещения....): замещение, добавление, удаление записей набора из регистра
		switch sv.Name {
		case "замещение", "замещать", "replace":
			replace = true
		case "добавление", "незамещать":
			replace = false
		case "удаление", "удалять", "delete":
			replace = "delete"
		default:
			replace = base.U
		}
	}
	if replace == "delete" {
		e.baseRegDelete(reg, recs, sure)
		return
	}
	rows, ok := e.BaseRegs.Get(reg) // первая запись набором – в регистр новой базы
	if !ok {
		rows = baseRows{}
	}
	why := ""
	if rows == nil {
		why = "записи были неизвестны"
	}
	if why == "" {
		_, isBool := replace.(bool)
		switch {
		case !sure:
			if how == "" {
				how = srUnknownFields(recs)
			}
			why = "записи набора неизвестны" + how
		case flt == nil:
			why = "отбор неизвестен"
		case !isBool:
			why = "замещение неизвестно"
		case e.Uncertain != 0:
			why = "запись под неизвестным условием"
		}
	}
	if why != "" {
		e.BaseRegUnknown(reg, why)
		return
	}
	if replace == true {
		keep := baseRows{}
		for _, r := range rows {
			hit, known := e.baseRegMatch(r, flt)
			if !known {
				e.BaseRegUnknown(reg, "заменит ли записи отбор – неизвестно")
				return
			}
			if !hit {
				keep = append(keep, r)
			}
		}
		rows = keep
	} else {
		rows = append(baseRows{}, rows...)
	}
	for _, rec := range recs {
		x := rec.Copy() // поля отбора у записи – из отбора (как у платформы: Регистратор движений)
		for k, v := range flt.All() {
			x.Set(k, v)
		}
		rows = append(rows, x)
	}
	e.BaseRegs.Set(reg, rows)
	e.baseRegLog = append(e.baseRegLog, reg)
}

// baseRegDelete – base_reg_delete: Записать(РежимЗамещения.Удаление): из регистра удаляются записи с теми же
// измерениями (и периодом у периодического), что у записей набора.
func (e *Engine) baseRegDelete(reg Key2, recs []*py.Dict[string, base.Value], sure bool) {
	rows, ok := e.BaseRegs.Get(reg)
	if !ok {
		rows = baseRows{}
	}
	if rows == nil || !sure || e.Uncertain != 0 {
		e.BaseRegUnknown(reg, "удаление: записи набора неизвестны")
		return
	}
	m := e.metaRtOf(reg[0], e.MetaProper(reg[0], reg[1], reg[1]))
	var keys []string
	if m != nil {
		for n, a := range m.Attrs.All() {
			if a.Role == "Dimension" {
				keys = append(keys, py.Lower(n))
			}
		}
		if m.Periodicity != "" && m.Periodicity != "Nonperiodical" {
			keys = append(keys, "период")
		}
	}
	keep := baseRows{}
	for _, r := range rows {
		gone := false
		for _, rec := range recs {
			flt := py.NewDict[string, base.Value]()
			for _, k := range keys {
				v, _ := rec.Get(k)
				flt.Set(k, v)
			}
			hit, known := e.baseRegMatch(r, flt)
			if !known {
				e.BaseRegUnknown(reg, "удаление: совпадёт ли запись – неизвестно")
				return
			}
			gone = gone || hit
		}
		if !gone {
			keep = append(keep, r)
		}
	}
	e.BaseRegs.Set(reg, keep)
	e.baseRegLog = append(e.baseRegLog, reg)
}

// BaseRegUnknown – base_reg_unknown: записи регистра в базе примера стали неизвестны; почему (первая причина) –
// BaseRegWhy.
func (e *Engine) BaseRegUnknown(reg Key2, why string) {
	e.BaseRegs.Set(reg, nil)
	e.baseRegLog = append(e.baseRegLog, reg)
	if e.BaseRegWhy == nil {
		e.BaseRegWhy = py.NewDict[Key2, string]()
	}
	e.BaseRegWhy.SetDefault(reg, why)
}

// baseRegMatch – base_reg_match: запись регистра базы примера отбирается отбором flt → (Истина / Ложь, известно ли).
func (e *Engine) baseRegMatch(row, flt *py.Dict[string, base.Value]) (hit, known bool) {
	for f, x := range flt.All() {
		v, _ := row.Get(f)
		r := e.Rt().Eq1C(v, x)
		if r != true && r != false {
			return false, false
		}
		if r == false {
			return false, true
		}
	}
	return true, true
}

// BaseRegRead – base_reg_read: Прочитать() набора записей регистра reg с отбором flt в базе примера → записи; ok
// false – неизвестны (код в регистр не писал, записи или отбор неизвестны).
func (e *Engine) BaseRegRead(reg Key2, flt *py.Dict[string, base.Value]) ([]*py.Dict[string, base.Value], bool) {
	rows := e.baseRegRows(reg)
	if rows == nil || flt == nil {
		return nil, false
	}
	out := []*py.Dict[string, base.Value]{}
	for _, r := range rows {
		hit, known := e.baseRegMatch(r, flt)
		if !known {
			return nil, false
		}
		if hit {
			out = append(out, r)
		}
	}
	return out, true
}

// baseRegRows – base_reg_rows: записи регистра reg в базе примера | nil – неизвестны (код не писал; записи
// неизвестны). В базе с историей (BaseHistory) регистр, в который код не писал, пуст – база новая.
func (e *Engine) baseRegRows(reg Key2) baseRows {
	if !e.BaseLive() {
		return nil
	}
	if rows, ok := e.BaseRegs.Get(reg); ok {
		return rows
	}
	if e.BaseNew {
		return baseRows{}
	}
	return nil
}

// BaseLive – base_live: записи регистров базы примера видны запросам и чтениям наборов: база с историей
// (BaseHistory), идёт проведение объекта набора или код его уже проводил (BasePosted). Иначе пример мастера – как
// раньше (примерные записи; кеш, который код пишет сам, – пуст): так его формы и отчёты не меняются.
func (e *Engine) BaseLive() bool {
	return e.Track && (e.BaseNew || e.FullDepth != 0 || e.BasePosted)
}

// BaseRegOf – base_reg_of: источник части запроса – основная таблица регистра, записи которого в базе примера
// известны (код их записал) → (вид, имя в нижнем регистре) | nil.
func (e *Engine) BaseRegOf(s QSrc) *Key2 {
	if !e.BaseLive() || s.Kind != "meta" {
		return nil
	}
	m := s.Meta
	if m.Sub != "" || m.Args || m.Kind != "InformationRegister" && m.Kind != "AccumulationRegister" {
		return nil
	}
	reg := Key2{m.Kind, py.Lower(e.MetaProper(m.Kind, py.Lower(m.Name), m.Name))}
	if e.baseRegRows(reg) == nil {
		return nil
	}
	return &reg
}

// BaseRegVtOf – base_reg_vt_of: источник – виртуальная таблица регистра базы примера, которую исполнитель считает по
// его записям (Остатки и Обороты регистра накопления без периодичности, СрезПоследних и СрезПервых регистра сведений)
// → (вид, имя в нижнем регистре) | nil.
func (e *Engine) BaseRegVtOf(s QSrc) *Key2 {
	if !e.BaseLive() || s.Kind != "meta" {
		return nil
	}
	m := s.Meta
	if m.Sub == "" {
		return nil
	}
	if _, ok := baseVt[Key2{m.Kind, py.Lower(m.Sub)}]; !ok {
		return nil
	}
	reg := Key2{m.Kind, py.Lower(e.MetaProper(m.Kind, py.Lower(m.Name), m.Name))}
	if e.baseRegRows(reg) == nil {
		return nil
	}
	return &reg
}

// srGroup – группа строк виртуальной таблицы (BaseRegVt): ключ – значения измерений, первая запись, суммы, период
// строки (периодичность оборотов).
type srGroup struct {
	key  []any
	row  *py.Dict[string, base.Value]
	sums *py.Dict[string, base.Value]
	per  *base.Date
}

// srPeriodStart – _period_start: начало периода unit («день», «месяц» ...), в который попадает дата d (периодичность
// оборотов).
func srPeriodStart(unit string, d *base.Date) *base.Date {
	return base.DateOf(base.Bound(unit, base.Pydt(d), false))
}

// srKey – _key: значение измерения – ключ группы (ссылки и значения – как есть, по ним и сравнивают).
func srKey(v base.Value) any {
	if v != nil && !reflect.TypeOf(v).Comparable() {
		return reflect.ValueOf(v).Pointer() // список, словарь – по тождеству (repr Python)
	}
	return base.KeyOf(v)
}

// srDimsKey – ключ группы по измерениям dims записи r.
func srDimsKey(r *py.Dict[string, base.Value], dims []string) []any {
	k := make([]any, len(dims))
	for i, d := range dims {
		v, _ := r.Get(py.Lower(d))
		k[i] = srKey(v)
	}
	return k
}

// BaseRegVt – base_reg_vt: виртуальная таблица регистра базы примера по его записям (BaseRegVtOf), как у платформы:
// Остатки(Период, Условие) – остатки ресурсов по измерениям на начало периода (приход – плюсом, расход – минусом),
// строки с нулевыми остатками не выводятся; Обороты(Начало, Конец, Периодичность, Условие) – обороты за период (у
// регистра остатков – ещё приход и расход), периодичность «Регистратор» / «Запись» – строка на регистратор и период
// записи, день, месяц ... – на начало периода; ОстаткиИОбороты(Начало, Конец, , , Условие) – начальный остаток (записи
// до начала), приход, расход, оборот и конечный остаток (периодичность – нет или «Авто»); СрезПоследних /
// СрезПервых(Период, Условие) – по измерениям последняя (первая) запись не позже (не раньше) периода, у
// непериодического – все записи. Условие – над полями записи. Другая периодичность, неизвестный параметр или условие –
// NotKnown.
func (e *Engine) BaseRegVt(s QSrc, reg Key2, params *py.Dict[string, base.Value], st *base.State) *qRows {
	return e.baseRegVtRows(s, reg, params, st, nil)
}

// baseRegVtRows – общий расчёт виртуальной таблицы по переданным строкам.
func (e *Engine) baseRegVtRows(s QSrc, reg Key2, params *py.Dict[string, base.Value], st *base.State, src *qRows) *qRows {
	kind, vt := s.Meta.Kind, py.Lower(s.Meta.Sub)
	what := baseVt[Key2{kind, vt}]
	name := e.MetaProper(kind, reg[1], reg[1])
	var m *meta.Meta
	if src != nil {
		m = e.extMetaOf(kind, name) // данные базы используют метаданные режима движений
	} else {
		m = e.metaRtOf(kind, name)
	}
	var dims, res []string
	if m != nil {
		for n, a := range m.Attrs.All() {
			switch a.Role {
			case "Dimension":
				dims = append(dims, n)
			case "Resource":
				res = append(res, n)
			}
		}
	}
	if src == nil {
		src = e.BaseRegSrc(reg)
	}
	cols, rows := src.Cols, src.Rows
	slots := map[string][]string{"bal": {"at", "cond"}, "turn": {"start", "end", "per", "cond"},
		"last": {"at", "cond"}, "first": {"at", "cond"}, "balturn": {"start", "end", "per", "method", "cond"}}[what]
	p := s.Params
	if len(p) > len(slots) {
		panic(&base.NotKnown{What: "параметры виртуальной таблицы"})
	}
	arg := map[string]base.Tuple{}
	for i, v := range p {
		t, _ := v.(base.Tuple)
		arg[slots[i]] = t
	}
	cm := map[string]bool{}
	for _, c := range cols {
		cm[c[0]] = true
	}
	scope := []base.QScope{{Alias: "\x00r", Cols: cm}}
	var tie *extVtTie // (base.Ext) момент времени в остатках: ext_vt_bound.go
	ev := func(x base.Tuple, slot string) *base.Date {
		if x == nil {
			return nil
		}
		v := e.qEval(x, py.NewDict[string, any](), nil, params, st, nil)
		if v == nil {
			return nil
		}
		d, ok := v.(*base.Date)
		if !ok && base.Ext {
			d, tie, ok = e.extVtBound(v, what, slot, st) // (base.Ext) Граница, момент времени: ext_vt_bound.go
		}
		if !ok {
			panic(&base.NotKnown{What: "параметр виртуальной таблицы неизвестен"}) // момент времени, граница ...
		}
		return d
	}
	// периодичность: нет или «Авто» – без периодов; «Регистратор» («Запись») – строка на регистратор и период
	// записи; день, месяц ... – на период записи (начало периода); у ОстаткиИОбороты – только без периодов
	pk, hasPk := "", false
	if pe := arg["per"]; pe != nil {
		pk, hasPk = "?", true
		if pe[0] == "path" {
			if parts, ok := pe[1].(base.Tuple); ok && len(parts) == 1 {
				pk = py.Lower(parts[0].(string))
			}
		}
	}
	// «Период» – весь период одной строкой, как без периодичности
	whole := !hasPk || pk == "авто" || pk == "auto" || pk == "период" || pk == "period"
	by := ""
	switch {
	case whole:
	case pk == "регистратор" || pk == "recorder" || pk == "запись" || pk == "record":
		by = "rec"
	case what == "turn":
		by = base.Get(base.PerUnits, pk, "")
	}
	if !whole && (by == "" || what == "balturn" && by == "rec") {
		panic(&base.NotKnown{What: "периодичность оборотов"})
	}
	cond := arg["cond"]
	var sel []*py.Dict[string, base.Value]
	for _, x := range rows {
		r := x.(*py.Dict[string, base.Value])
		if act, ok := r.Get("активность"); ok && !stmtTruthy(act) {
			continue
		}
		if cond != nil {
			env := py.NewDict[string, any]()
			env.Set("\x00r", r)
			v := e.qEval(cond, env, scope, params, st, nil)
			switch v.(type) {
			case *base.Some, *base.Maybe:
				panic(&base.NotKnown{What: "условие виртуальной таблицы неизвестно"})
			}
			if v == base.U {
				panic(&base.NotKnown{What: "условие виртуальной таблицы неизвестно"})
			}
			if v != true {
				continue
			}
		}
		sel = append(sel, r)
	}
	empty := func(d *base.Date) bool { return d == nil || d.S == base.EmptyDate.S }
	outCols := make([][2]string, 0, len(dims))
	for _, d := range dims {
		outCols = append(outCols, [2]string{py.Lower(d), d})
	}
	if what == "last" || what == "first" {
		at := ev(arg["at"], "at")
		if m == nil || m.Periodicity == "" || m.Periodicity == "Nonperiodical" {
			out := make([]any, len(sel))
			for i, r := range sel {
				out[i] = r
			}
			return &qRows{cols, out}
		}
		var best []*srGroup
		for _, r := range sel {
			pv, _ := r.Get("период")
			per, ok := pv.(*base.Date)
			if !ok {
				panic(&base.NotKnown{What: "период записи неизвестен"})
			}
			if !empty(at) && (what == "last" && per.S > at.S || what == "first" && per.S < at.S) {
				continue
			}
			k := srDimsKey(r, dims)
			i := slices.IndexFunc(best, func(g *srGroup) bool { return slices.Equal(g.key, k) })
			if i < 0 {
				best = append(best, &srGroup{key: k, row: r})
				continue
			}
			bp, _ := best[i].row.Get("период")
			b := bp.(*base.Date)
			if what == "last" && per.S >= b.S || what == "first" && per.S < b.S {
				best[i].row = r
			}
		}
		out := make([]any, len(best))
		for i, g := range best {
			out[i] = g.row
		}
		return &qRows{cols, out}
	}
	balance := kind == "AccumulationRegister" && (m == nil || m.RegisterType != "Turnovers")
	var at, start, end *base.Date
	var names [][2]string
	if what == "bal" {
		at = ev(arg["at"], "at")
		if tie != nil {
			extVtTieCheck(tie, sel) // (base.Ext) записи в секунду момента времени: ext_vt_bound.go
		}
		for _, n := range res {
			names = append(names, [2]string{n, "Остаток"})
		}
	} else if what == "balturn" {
		start, end = ev(arg["start"], "start"), ev(arg["end"], "end")
		for _, n := range res {
			for _, x := range []string{"НачальныйОстаток", "Приход", "Расход", "Оборот", "КонечныйОстаток"} {
				names = append(names, [2]string{n, x})
			}
		}
	} else {
		start, end = ev(arg["start"], "start"), ev(arg["end"], "end")
		for _, n := range res {
			names = append(names, [2]string{n, "Оборот"})
		}
		if balance {
			for _, n := range res {
				names = append(names, [2]string{n, "Приход"}, [2]string{n, "Расход"})
			}
		}
	}
	if by != "" {
		outCols = append(outCols, [2]string{"период", "Период"})
		if by == "rec" {
			outCols = append(outCols, [2]string{"регистратор", "Регистратор"})
		}
	}
	turns := what == "turn" || what == "balturn"
	var groups []*srGroup
	for _, r := range sel {
		pv, _ := r.Get("период")
		per, _ := pv.(*base.Date)
		early := false // ОстаткиИОбороты: запись до начала – в начальный остаток
		if what == "bal" && !empty(at) || turns && (!empty(start) || !empty(end)) || by != "" {
			if per == nil {
				panic(&base.NotKnown{What: "период записи неизвестен"})
			}
			if what == "bal" && per.S >= at.S || turns && !empty(end) && per.S > end.S {
				continue
			}
			if turns && !empty(start) && per.S < start.S {
				if what == "turn" {
					continue
				}
				early = true
			}
		}
		mv, _ := r.Get("виддвижения")
		mvName, hasName := "", false
		if sv, ok := mv.(*base.SysVal); ok {
			mvName, hasName = sv.Name, true
		}
		out := balance && (mvName == "расход" || mvName == "expense")
		if balance && !(hasName && (mvName == "приход" || mvName == "receipt" || mvName == "расход" ||
			mvName == "expense")) {
			panic(&base.NotKnown{What: "вид движения записи неизвестен"})
		}
		k := srDimsKey(r, dims)
		if by == "rec" {
			rv, _ := r.Get("регистратор")
			k = append(k, srKey(rv), per.S)
		} else if by != "" {
			k = append(k, srPeriodStart(by, per).S)
		}
		i := slices.IndexFunc(groups, func(g *srGroup) bool { return slices.Equal(g.key, k) })
		if i < 0 {
			sums := py.NewDict[string, base.Value]()
			for _, nx := range names {
				sums.Set(py.Lower(nx[0]+nx[1]), int64(0))
			}
			groups = append(groups, &srGroup{key: k, row: r, sums: sums})
			i = len(groups) - 1
		}
		g := groups[i]
		if by == "rec" {
			g.per = per
		} else if by != "" {
			g.per = srPeriodStart(by, per)
		}
		add := func(key string, q base.Value) {
			cur, _ := g.sums.Get(key)
			g.sums.Set(key, e.extDecAdd(cur, q))
		}
		for _, n := range res {
			q, _ := r.Get(py.Lower(n))
			if !stmtTruthy(q) {
				q = int64(0)
			}
			if !base.Num(q) {
				panic(&base.NotKnown{What: "ресурс записи неизвестен"})
			}
			sq := q
			if out {
				sq = base.Neg(q)
			}
			if what == "bal" {
				add(py.Lower(n+"остаток"), sq)
			} else if what == "balturn" {
				if early {
					add(py.Lower(n+"начальныйостаток"), sq)
				} else {
					add(py.Lower(n+"оборот"), sq)
					if out {
						add(py.Lower(n+"расход"), q)
					} else {
						add(py.Lower(n+"приход"), q)
					}
				}
				add(py.Lower(n+"конечныйостаток"), sq)
			} else {
				add(py.Lower(n+"оборот"), sq)
				if balance {
					if out {
						add(py.Lower(n+"расход"), q)
					} else {
						add(py.Lower(n+"приход"), q)
					}
				}
			}
		}
	}
	outRows := []any{}
	for _, g := range groups {
		zero := true
		for _, nx := range names {
			if v, _ := g.sums.Get(py.Lower(nx[0] + nx[1])); stmtTruthy(v) {
				zero = false
				break
			}
		}
		if zero {
			continue // нулевые остатки и обороты платформа не выводит
		}
		row := py.NewDict[string, base.Value]()
		for _, d := range dims {
			v, _ := g.row.Get(py.Lower(d))
			row.Set(py.Lower(d), v)
		}
		if by != "" {
			row.Set("период", g.per)
			if by == "rec" {
				rv, _ := g.row.Get("регистратор")
				row.Set("регистратор", rv)
			}
		}
		for _, nx := range names {
			v, _ := g.sums.Get(py.Lower(nx[0] + nx[1]))
			row.Set(py.Lower(nx[0]+nx[1]), v)
		}
		outRows = append(outRows, row)
	}
	for _, nx := range names {
		outCols = append(outCols, [2]string{py.Lower(nx[0] + nx[1]), nx[0] + nx[1]})
	}
	return &qRows{outCols, outRows}
}

// baseDocs – base_docs_of: метаданные объекта и его записи в базе с историей.
type baseDocs struct {
	meta *meta.Meta
	refs []*base.Ref
}

// BaseDocsOf – base_docs_of: база с историей – новая (BaseHistory): источник – таблица документа (основная или
// табличная часть), записи – только документы этого вида в базе примера (записанные кодом и заданные мастером),
// других нет; справочник, записи которого задал мастер, – они. → nil – не такой источник.
func (e *Engine) BaseDocsOf(s QSrc) *baseDocs {
	if !(e.Track && e.BaseNew) || s.Kind != "meta" {
		return nil
	}
	sm := s.Meta
	if sm.Kind != "Document" && sm.Kind != "Catalog" || sm.Args {
		return nil
	}
	m := e.metaRtOf(sm.Kind, e.MetaProper(sm.Kind, py.Lower(sm.Name), sm.Name))
	if m == nil {
		return nil
	}
	notGiven := func(obj string) bool {
		v, ok := e.RecData.Get(obj)
		return !ok || v == nil
	}
	var sets []*Dict
	if sm.Kind == "Catalog" {
		// справочник, записи которого задал мастер, – эти записи и есть таблица; подчинённый – они у каждой записи
		// владельца, если и записи владельца задал мастер (этапы спецификаций)
		if notGiven(py.Lower("Справочник." + m.Name)) {
			return nil
		}
		if len(m.Owners) == 0 {
			sets = append(sets, e.RecSet("Catalog", m.Name, nil))
		}
		for _, o := range m.Owners {
			okind, oname, _ := strings.Cut(o, ".")
			var om *meta.Meta
			if okind == "Catalog" {
				om = e.metaRtOf(okind, e.MetaProper(okind, py.Lower(oname), oname))
			}
			if om == nil || notGiven(py.Lower("Справочник."+om.Name)) {
				return nil
			}
			for _, own := range qOrder(e.RecSet("Catalog", om.Name, nil)) {
				oinfo, _ := e.RecInfo.Get(qRefKey(own))
				if !truthy(dictGet(oinfo, "deleted")) && !truthy(dictGet(oinfo, "default")) {
					sets = append(sets, e.RecSet("Catalog", m.Name, own))
				}
			}
		}
	} else {
		rs, _ := e.RecSets.Get(RecSetKey{"документссылка." + py.Lower(m.Name), ""})
		sets = append(sets, rs)
	}
	got := &baseDocs{meta: m, refs: []*base.Ref{}}
	for _, rs := range sets {
		for _, r := range qOrder(rs) {
			info, _ := e.RecInfo.Get(qRefKey(r))
			if !truthy(dictGet(info, "deleted")) && !truthy(dictGet(info, "default")) {
				got.refs = append(got.refs, r)
			}
		}
	}
	return got
}

// BaseDocsSrc – base_docs_src: строки таблицы документа в базе с историей (BaseDocsOf): основная – записи (поля – как
// при любом чтении записи), табличная часть – строки записанных документов. nil – табличной части нет.
func (e *Engine) BaseDocsSrc(s QSrc, got *baseDocs) *qRows {
	m, refs := got.meta, got.refs
	sub := s.Meta.Sub
	if sub == "" {
		var cols [][2]string
		for _, n := range base.ObjStd {
			cols = append(cols, [2]string{py.Lower(n), n})
		}
		for n := range m.Attrs.All() {
			cols = append(cols, [2]string{py.Lower(n), n})
		}
		for n := range m.TS.All() {
			cols = append(cols, [2]string{py.Lower(n), n})
		}
		rows := make([]any, len(refs))
		for i, r := range refs {
			rows[i] = base.NewObjRow(e.Base(), r, false)
		}
		return &qRows{cols, rows}
	}
	tname, tsm := qTsOf(m, py.Lower(sub))
	if tsm == nil {
		return nil
	}
	cols := tsm.Cols
	if cols == nil {
		cols = py.NewDict[string, *meta.Attr]()
	}
	out := []any{}
	for _, r := range refs {
		info, _ := e.RecInfo.Get(qRefKey(r))
		if dts, ok := dictGet(info, "dem_ts").(*Dict); ok && dts != nil {
			rows, _ := dictGet(dts, py.Lower(tname)).([]any)
			for i, row := range rows {
				out = append(out, qTsRow(r, i+1, cols, qDictRow(row)))
			}
			continue
		}
		for i, row := range qDataTs(info, py.Lower(tname)) {
			d, _ := row.(*Dict)
			if d == nil {
				d = NewDict()
			}
			full := py.NewDict[string, base.Value]()
			full.Set("ссылка", r)
			full.Set("номерстроки", int64(i+1))
			for k, v := range e.TsRowValues(d, cols, r, py.Lower(tname)+"#"+strconv.Itoa(i+1)).All() {
				full.Set(k, v)
			}
			out = append(out, full)
		}
	}
	return &qRows{qTsCols(cols), out}
}

// BaseRegKnown – base_reg_known: таблица из текста запроса («регистрсведений.имя», «регистрнакопления.имя.остатки») –
// основная или виртуальная таблица (BaseRegVt) регистра с известными записями базы примера (q_known_batch).
func (e *Engine) BaseRegKnown(name string) bool {
	pref, low, _ := strings.Cut(name, ".")
	low, vt, _ := strings.Cut(low, ".")
	kind := map[string]string{"регистрсведений": "InformationRegister", "informationregister": "InformationRegister",
		"регистрнакопления": "AccumulationRegister", "accumulationregister": "AccumulationRegister"}[pref]
	if kind == "" || low == "" || !e.BaseLive() {
		return false
	}
	if vt != "" {
		if _, ok := baseVt[Key2{kind, vt}]; !ok {
			return false
		}
	}
	return e.baseRegRows(Key2{kind, py.Lower(e.MetaProper(kind, low, low))}) != nil
}

// BaseRegSrc – base_reg_src: строки основной таблицы регистра базы примера (BaseRegOf): колонки – как у платформы
// (regUnloadCols без МоментВремени), чего запись не задала, – пустое значение типа поля; Активность – Истина,
// НомерСтроки – номер записи у регистратора.
func (e *Engine) BaseRegSrc(reg Key2) *qRows {
	var cols []mvCol
	for _, c := range e.regUnloadCols(reg) {
		if c.name != "МоментВремени" {
			cols = append(cols, c)
		}
	}
	rows := []any{}
	seen := map[any]int{}
	for _, r := range e.baseRegRows(reg) {
		row := py.NewDict[string, base.Value]()
		for _, c := range cols {
			low := py.Lower(c.name)
			if v, ok := r.Get(low); ok {
				row.Set(low, v)
			} else if low == "активность" {
				row.Set(low, true)
			} else if low == "номерстроки" {
				rv, _ := r.Get("регистратор")
				k := srID(rv)
				seen[k]++
				row.Set(low, int64(seen[k]))
			} else {
				row.Set(low, e.Rt().Default(c.td))
			}
		}
		rows = append(rows, row)
	}
	out := make([][2]string, len(cols))
	for i, c := range cols {
		out[i] = [2]string{py.Lower(c.name), c.name}
	}
	return &qRows{out, rows}
}

// srID – id(v) Python: ключ по тождеству объекта (указатель); значение без тождества – само значение.
func srID(v base.Value) any {
	if v == nil {
		return nil
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice:
		return rv.Pointer()
	}
	if reflect.TypeOf(v).Comparable() {
		return v
	}
	return nil
}

// baseRegForget – base_reg_forget: вызов, в котором код писал регистры базы примера, откачен (бюджет): их записи
// неизвестны.
func (e *Engine) baseRegForget(n0 int) {
	if n0 >= len(e.baseRegLog) {
		return
	}
	for _, reg := range slices.Clone(e.baseRegLog[n0:]) {
		e.BaseRegUnknown(reg, "вызов, который их писал, откачен (бюджет)")
	}
}

// ---------- история базы примера ----------

// BaseHistory – base_history: история базы примера: документы из записей мастера – до сценария кодом 1С, на копии
// изменяемых данных прогона (BaseIsolate), со своими бюджетами (×BaseBudgetX), как действия пользователя (Pressing:
// фоновые задания и параметры сеанса – как у платформы); работа – не в бюджет сценария. Сценарию – только база:
// наборы и записи примера, записи регистров. После документов – регламентные задания, которые назвали записи примера
// («РегламентноеЗадание.Имя»: запись – одно исполнение, historyJob), как в живой базе: задание обрабатывает то, что
// поставили в очередь документы. Производного кеша на диске (sample["memo"] Python) у Go нет: история исполняется в
// каждом прогоне (как в Python без кеша), памятка – только между повторами исполнения формы.
func (e *Engine) BaseHistory() {
	type doc struct {
		obj  string
		recs []any
	}
	type reg struct {
		kind, name string
		recs       []any
	}
	var docs, jobs []doc
	var regs []reg
	for obj, recs := range e.RecData.All() {
		if strings.HasPrefix(obj, "документ.") && len(recs) > 0 {
			docs = append(docs, doc{obj, recs})
		}
	}
	for obj, recs := range e.RecData.All() {
		if (strings.HasPrefix(obj, "регламентноезадание.") || strings.HasPrefix(obj, "scheduledjob.")) && len(recs) > 0 {
			_, name, _ := strings.Cut(obj, ".")
			jobs = append(jobs, doc{name, recs})
		}
	}
	for obj, recs := range e.RecData.All() {
		head, name, dot := strings.Cut(obj, ".")
		if kind, ok := srRegKeys[head+"."]; ok && len(recs) > 0 {
			if !dot {
				py.Throw("IndexError", "list index out of range") // obj.split(".", 1)[1]
			}
			regs = append(regs, reg{kind, name, recs})
		}
	}
	if len(docs) == 0 && len(jobs) == 0 && len(regs) == 0 && !(base.Ext && truthy(dictGet(e.Sample, "compose"))) {
		// сверх оракула: «Сформировать» на пустой базе – база с историей без записей (регистры и документы пусты,
		// примерных записей нет), как на заполненной (ext_compose.go)
		return
	}
	e.BaseNew = true
	for k, v := range e.Data.All() {
		if l := py.Lower(py.Strip(k)); strings.HasPrefix(l, "константы.") || strings.HasPrefix(l, "constants.") {
			e.ApplyData(nil, k, v) // константы базы – до истории (данные сценария)
		}
	}
	e.baseFirstStart()
	var pend []extRecorder
	for _, r := range regs {
		pend = append(pend, e.historyReg(r.name, r.recs, r.kind)...)
	}
	if memo := e.sh.History; memo != nil {
		// повтор исполнения формы (Restart): история та же – база из прошлой попытки
		e.historyApply(smpDeep(memo))
		return
	}
	rt := e.Rt()
	tok := rt.NextTok()
	work := rt.NewState([]*base.Vars{rt.NewVars(nil)}, rt.NewVars(nil), nil, rt.NewVars(nil), nil,
		map[int64]*base.Body{}, map[int64]*base.Body{}, base.NewLog(nil, []int64{}, tok), tok)
	back := e.BaseIsolate()
	saved, w0, budgets, pressing, action0 := rt.Tok, e.Work(), e.Budgets, e.Pressing, e.Action0
	fork := e.NestedFork
	type done struct {
		typ    string
		ref    base.Value
		posted bool
		fail   string
		job    string // регламентное задание (historyJob): синоним; "" – документ
	}
	var dones []done
	var keep historyKeep
	var recNotes []string
	docRefs := map[string][]base.Value{} // сверх оракула: ссылки документов истории по номеру записи (ext_history.go)
	func() {
		defer func() {
			rt.Tok, e.Budgets, e.Pressing, e.Action0 = saved, budgets, pressing, action0
			e.FullDepth--
			e.NestedFork = fork
			e.HistoryRun = false
			keep = historyKeep{e.RecSets, e.RecInfo, e.RecPres, e.SrcVals, e.BaseRegs, e.RegRows, e.RecVals, e.BaseNew,
				e.BaseRegWhy, e.BaseConsts, e.NewRefs}
			back()
			e.historyKeepSet(keep)
			e.Steps -= max(0, e.Work()-w0)
		}()
		rt.Tok = tok
		bs := make([]int, len(budgets))
		for i, x := range budgets {
			bs[i] = x * base.BaseBudgetX
		}
		e.Budgets = bs
		e.Pressing = true
		e.FullDepth++ // ввод и проведение документа 1С исполняет до конца (Foreign)
		// вызов вне бюджета вдвое – откат вызова (результат неизвестен), а не повтор всего исполнения формы
		e.NestedFork = true
		// примерных записей запросов история не берёт: запрос не по строкам – неизвестен (q_run_plan)
		e.HistoryRun = true
		for _, d := range docs {
			_, low, _ := strings.Cut(d.obj, ".")
			proper := e.MetaProper("Document", low, low)
			m := e.metaRtOf("Document", proper)
			e.RecData.Set(d.obj, []any{}) // набор документов: его записи создаст история
			e.RecSet("Document", proper, nil)
			recs := slices.Clone(d.recs)
			slices.SortStableFunc(recs, func(a, b any) int {
				return strings.Compare(srRecDate(a), srRecDate(b))
			})
			for _, it := range recs {
				itd, _ := it.(*Dict)
				if itd == nil {
					itd = NewDict()
				}
				x := e.historyDoc(proper, m, itd, work)
				dones = append(dones, done{x.typ, x.ref, x.posted, x.fail, ""})
				if base.Ext && x.fail == "" {
					extDocRef(docRefs, d.obj, d.recs, it, x.ref)
				}
			}
		}
		if len(pend) > 0 {
			recNotes = e.extRecorders(pend, docRefs)
		}
		for _, j := range jobs {
			for range j.recs {
				job, fail := e.historyJob(j.obj, work)
				dones = append(dones, done{fail: fail, job: job})
			}
		}
	}()
	notes := make([]string, 0, len(dones))
	for _, x := range dones {
		if x.job != "" {
			what := x.fail
			if what == "" {
				what = "исполнено"
			}
			notes = append(notes, "история базы: регламентное задание «"+x.job+"» – "+what)
			continue
		}
		what := x.fail
		if what == "" {
			what = "записан"
			if x.posted {
				what = "проведён"
			}
		}
		notes = append(notes, "история базы: "+x.typ+" "+e.ValueText(x.ref, nil)+" – "+what)
	}
	notes = append(notes, recNotes...)
	e.SampleNotes = append(e.SampleNotes, notes...)
	shared := historyShared{e.Pretty, e.Over, e.SrcAnswers, e.RecData, e.Demand, e.WholeKnown, e.Derived,
		e.SettingData, e.Bases}
	e.sh.History = smpDeep(&historyMemo{keep, notes, shared})
}

// historyReg – history_reg: записи регистра из данных примера («РегистрСведений.Имя» | «РегистрНакопления.Имя»:
// [{"fields": {поле: значение}}]) – в базе до истории, как в живой базе, где их ввели (график работы предприятия – его
// дни в «Календарных графиках»): значения – по типам полей регистра, как у записей мастера (RecValue: «№N» – запись N
// набора, перечисление, дата «ДД.ММ.ГГГГ»); чего запись не задала, – пустое значение типа (BaseRegSrc). Поле, которого
// нет в регистре, – в заметку. Регистр накопления – как после проведения документов, которые записали эти движения
// (регистратор не задан: данные примера отчёта – «Заполнить примером» ленты «Сформировать»); вид движения – «Приход» |
// «Расход», у регистра остатков без него – приход.
func (e *Engine) historyReg(name string, recs []any, kind string) (pend []extRecorder) {
	m := e.metaRtOf(kind, e.MetaProper(kind, name, name))
	if m == nil {
		what := "регистра сведений"
		if kind == "AccumulationRegister" {
			what = "регистра накопления"
		}
		e.SampleNotes = append(e.SampleNotes, "данные примера: "+what+" «"+name+"» нет – записи не в базе")
		return
	}
	type na struct {
		name  string
		types []string
	}
	attrs := map[string]na{}
	for n, a := range m.Attrs.All() {
		attrs[py.Lower(n)] = na{n, slices.Clone(a.Types)}
	}
	if _, ok := attrs["период"]; !ok {
		attrs["период"] = na{"Период", []string{"xs:dateTime"}}
	}
	balance := kind == "AccumulationRegister" && m.RegisterType != "Turnovers"
	var kinds base.Value
	if balance {
		kinds = e.Globals["виддвижениянакопления"]
	}
	rows := baseRows{}
	odd := map[string]bool{}
	for _, it := range recs {
		row := py.NewDict[string, base.Value]()
		itd, _ := it.(*Dict)
		fd, _ := dictGet(itd, "fields").(*Dict)
		for k, v := range fd.All() {
			if doc, n, ok := extRecorderOf(k, v); ok && base.Ext {
				// регистратор – документ данных примера: ссылку даст история (сверх оракула, ext_history.go)
				pend = append(pend, extRecorder{Key2{kind, py.Lower(m.Name)}, len(rows), "регистратор", doc, n, srStr(v),
					m.Name})
				continue
			}
			if balance && py.Lower(k) == "виддвижения" {
				out := py.Lower(py.Strip(srStr(v)))
				if out == "расход" || out == "expense" {
					row.Set("виддвижения", e.Member(kinds, "расход", "Расход", nil))
				} else {
					row.Set("виддвижения", e.Member(kinds, "приход", "Приход", nil))
				}
				continue
			}
			x, ok := attrs[py.Lower(k)]
			if !ok {
				odd[k] = true
				continue
			}
			row.Set(py.Lower(x.name), e.RecValue(v, x.types, m.Name+"."+x.name, false))
			if doc, n, ok := extDocValue(v); ok && base.Ext && e.RecData.Has(doc) {
				// сверх оракула: поле – документ данных примера (партия – документ выпуска): ссылку даст история
				pend = append(pend, extRecorder{Key2{kind, py.Lower(m.Name)}, len(rows), py.Lower(x.name), doc, n,
					srStr(v), m.Name})
			}
		}
		if balance && !row.Has("виддвижения") {
			row.Set("виддвижения", e.Member(kinds, "приход", "Приход", nil))
		}
		rows = append(rows, row)
	}
	if e.BaseRegs == nil {
		e.BaseRegs = py.NewDict[Key2, baseRows]()
	}
	e.BaseRegs.Set(Key2{kind, py.Lower(m.Name)}, rows)
	if len(odd) > 0 {
		names := slices.Sorted(maps.Keys(odd))
		e.SampleNotes = append(e.SampleNotes, "данные примера: у регистра «"+m.Name+"» нет полей "+strings.Join(names, ", "))
	}
	return pend
}

// historyJob – history_job: исполнение регламентного задания в истории базы: метод задания (sample["job"](имя) →
// MethodName «CommonModule.Модуль.Метод») – как у платформы: сеанс фонового задания, которое запустило это регламентное
// задание (ПолучитьТекущийСеансИнформационнойБазы().ПолучитьФоновоеЗадание().РегламентноеЗадание), без параметров, до
// конца – бюджеты истории; своё действие (MaxSteps). → (синоним задания, что не так | "").
func (e *Engine) historyJob(name string, work *base.State) (string, string) {
	var info *Dict
	if fn, ok := dictGet(e.Sample, "job").(func(string) *Dict); ok {
		info = fn(name)
	}
	title, _ := dictGet(info, "title").(string)
	if title == "" {
		title = name
	}
	method, _ := dictGet(info, "method").(string)
	kind, rest, _ := strings.Cut(method, ".")
	mod, proc, _ := strings.Cut(rest, ".")
	var ctx *base.ModuleCtx
	if k := py.Lower(kind); (k == "commonmodule" || k == "общиймодуль") && mod != "" && proc != "" &&
		!strings.Contains(proc, ".") {
		ctx = e.Module("common", "", mod)
	}
	if ctx == nil || !ctx.Has(py.Lower(proc), true) {
		why := " (нет в конфигурации)"
		if method != "" {
			why = " (" + method + ")"
		} else if info != nil && info.Len() > 0 {
			why = ""
		}
		return title, "не исполнено: метод задания не найден" + why
	}
	e.Action0 = e.Work()
	jname, _ := dictGet(info, "name").(string)
	rt := e.Rt()
	sched := rt.Pobj("schedjob", []base.NV{{N: "Метаданные", V: &base.Sp{Kind: "meta", Name: "ScheduledJob." + jname}},
		{N: "Наименование", V: title}, {N: "Ключ", V: ""}, {N: "Использование", V: true},
		{N: "Предопределенное", V: true}, {N: "ИмяПользователя", V: ""}}, false)
	job := e.bgJob(mod+"."+proc, "", title, sched)
	saved, depth := e.bgNow, e.Depth
	e.bgNow, e.raisedAt = job, OptInt{}
	func() {
		defer func() { e.bgNow = saved }()
		e.Foreign(ctx, py.Lower(proc), []bsl.Expr{}, work, []base.Value{}, 0)
	}()
	if e.raisedAt.Ok && e.raisedAt.V == depth {
		return title, "все пути оборвались исключением"
	}
	return title, ""
}

// historyKeepSet – self.__dict__.update(keep).
func (e *Engine) historyKeepSet(k historyKeep) {
	e.RecSets, e.RecInfo, e.RecPres, e.SrcVals, e.BaseRegs, e.RegRows = k.RecSets, k.RecInfo, k.RecPres, k.SrcVals,
		k.BaseRegs, k.RegRows
	e.RecVals, e.BaseNew, e.BaseRegWhy, e.BaseConsts, e.NewRefs = k.RecVals, k.BaseNew, k.BaseRegWhy, k.BaseConsts,
		k.NewRefs
}

// smpDeep – copy.deepcopy памятки истории: словари, списки, множества и записи пакета rt – новые (smpCopier);
// коллекции 1С – те же: их тела истории пишет только её путь (своя метка), после истории они не меняются.
func smpDeep[T any](x T) T {
	cp := &smpCopier{memo: map[smpCopyKey]reflect.Value{}}
	return cp.copy(reflect.ValueOf(&x).Elem()).Interface().(T)
}

// baseFirstStart – base_first_start: база с историей – база после первого запуска: записи регистров, которые первый
// запуск пишет сам (FirstStart, соглашение БСП), – в базе примера до истории. Версия конфигурации (Метаданные.Версия)
// неизвестна – нет: запись с другой версией БСП сочла бы устаревшей.
func (e *Engine) baseFirstStart() {
	ver := e.ConfigVersion()
	if ver == "" {
		return
	}
	rt := e.Rt()
	for _, fs := range FirstStart {
		k, n, _ := strings.Cut(fs.Obj, ".")
		kind := base.Get(base.KindByName, py.Lower(k), "")
		var m *meta.Meta
		if kind != "" {
			m = e.metaRtOf(kind, n)
		}
		if m == nil || e.BaseRegs.Has(Key2{kind, py.Lower(m.Name)}) {
			continue
		}
		rows := baseRows{}
		for _, p := range fs.Params {
			vs := rt.Empty("p:vstore")
			val := rt.NewColl("struct", base.PropsOf("версия", base.E("Версия", ver), "значение",
				base.E("Значение", p.V)), 0, false)
			vs.B.P().Set("\x00value", base.H(val))
			row := py.NewDict[string, base.Value]()
			row.Set(py.Lower(fs.Name), p.N)
			row.Set(py.Lower(fs.Store), vs)
			rows = append(rows, row)
		}
		if e.BaseRegs == nil {
			e.BaseRegs = py.NewDict[Key2, baseRows]()
		}
		e.BaseRegs.Set(Key2{kind, py.Lower(m.Name)}, rows)
	}
}

// historyApply – history_apply: база из памятки истории (BaseHistory: keep, notes, shared) – как после истории в этом
// прогоне: поля базы (historyKeep) – её; общие с историей данные прогона (historyShared: их BaseIsolate не откатывает)
// – какими их оставила история: написание значений перечислений из кода (Pretty – к уже известному), вызовы, не
// уложившиеся в бюджет (Over – больший бюджет), ответы по записям, которые история переписала, наборы мастера, базы
// после создания, созданные историей; заметки.
func (e *Engine) historyApply(got *historyMemo) {
	e.historyKeepSet(got.keep)
	sh := got.shared
	if e.Pretty != nil {
		for x, y := range sh.Pretty {
			if _, ok := e.Pretty[x]; !ok {
				e.Pretty[x] = y
			}
		}
	} else {
		e.Pretty = sh.Pretty
	}
	if e.Over != nil {
		for x, y := range sh.Over.All() {
			cur := -1
			if v, ok := e.Over.Get(x); ok {
				cur = v
			}
			e.Over.Set(x, max(cur, y))
		}
	} else {
		e.Over = sh.Over
	}
	e.SrcAnswers = srReplace(e.SrcAnswers, sh.SrcAnswers)
	e.RecData = srReplace(e.RecData, sh.RecData)
	e.Demand = srReplace(e.Demand, sh.Demand)
	e.WholeKnown = srReplace(e.WholeKnown, sh.WholeKnown)
	if e.Derived != nil && sh.Derived != nil {
		*e.Derived = *sh.Derived
	} else {
		e.Derived = sh.Derived
	}
	if e.SettingData != nil && sh.SettingData != nil {
		clear(e.SettingData)
		for k, v := range sh.SettingData {
			e.SettingData[k] = v
		}
	} else {
		e.SettingData = sh.SettingData
	}
	e.Bases = srReplace(e.Bases, sh.Bases)
	e.SampleNotes = append(e.SampleNotes, got.notes...)
}

// srReplace – cur.clear(); cur.update(v) у словаря того же вида (тот же объект), иначе – v.
func srReplace[K comparable, V any](cur, v *py.Dict[K, V]) *py.Dict[K, V] {
	if cur == nil || v == nil {
		return v
	}
	*cur = *v.Copy()
	return cur
}

// FoValue – fo_value: значение функциональной опции без параметров → Истина / Ложь / неизвестно: заданная (профиль,
// сценарий) – FoOn; в базе с историей опция, которую профиль не задал и которая хранится в константе, – значение этой
// константы, если оно в базе известно (записал код, данные сценария «Константы.Имя», начальное заполнение), как у
// платформы; иначе – FoOn:
// не задана – включена (настройки базы заказчика неизвестны – голая новая база 1С выключила бы и производство).
func (e *Engine) FoValue(name string) base.Value {
	if e.Track && e.BaseNew && !srFoSet(e.Sample).Has(py.Lower(name)) {
		loc := ""
		if x, ok := e.foStore().Get(py.Lower(name)); ok {
			loc = x[1]
		}
		if strings.HasPrefix(py.Lower(loc), "constant.") {
			_, c, _ := strings.Cut(loc, ".")
			if e.constKnown(c) {
				v := e.Const(c)
				if _, isBool := v.(bool); v == base.U || isBool {
					return v
				}
				return base.U
			}
		}
	}
	return e.FoOn(name)
}

// srFoSet – set(sample["fo_set"]): опции, которые задал профиль.
func srFoSet(sample *Dict) *Set[string] {
	out := NewSet[string]()
	switch x := dictGet(sample, "fo_set").(type) {
	case []string:
		for _, s := range x {
			out.Add(s)
		}
	case []any:
		for _, s := range x {
			if str, ok := s.(string); ok {
				out.Add(str)
			}
		}
	}
	return out
}

// constKnown – const_known: значение константы name в базе примера известно: записал код (Константы.Имя.Установить),
// задали данные сценария («Константы.Имя») или записал известным первый запуск базы с историей (начальное заполнение,
// initConsts; неизвестное им – как не записанное: опция включена).
func (e *Engine) constKnown(name string) bool {
	low := py.Lower(name)
	if _, ok := e.Consts[low]; ok {
		return true
	}
	if e.BaseLive() && e.BaseConsts.Has(low) {
		return true
	}
	got := e.initConst(low)
	return got != base.Missing && got != base.U
}

// foStore – fo_store: где хранятся функциональные опции (sample["fo_store"]: {опция: «Constant.Имя» | ресурс |
// реквизит} или функция) → {имя в нижнем регистре: (имя, где)}.
func (e *Engine) foStore() *py.Dict[string, [2]string] {
	if e.foStoreCache != nil {
		return e.foStoreCache
	}
	got := py.NewDict[string, [2]string]()
	var src *Dict
	switch x := dictGet(e.Sample, "fo_store").(type) {
	case *Dict:
		src = x
	case func() *Dict:
		src = x()
	}
	for k, v := range src.All() {
		s, _ := v.(string)
		got.Set(py.Lower(k), [2]string{k, s})
	}
	e.foStoreCache = got
	return got
}

// constFo – const_fo: константа name, значение которой в базе не известно, хранит функциональную опцию → значение
// опции (FoOn: задал профиль – его, иначе включена; опция и её константа в 1С – одно значение); ok false – не хранит.
func (e *Engine) constFo(name string) (on, ok bool) {
	want := "constant." + py.Lower(name)
	for _, x := range e.foStore().Values() {
		if py.Lower(x[1]) == want {
			return e.FoOn(x[0]), true
		}
	}
	return false, false
}

// srHistoryDoc – итог документа истории (historyDoc): {"type", "ref", "posted", "fail"}.
type srHistoryDoc struct {
	typ    string
	ref    base.Value
	posted bool
	fail   string
}

// historyDoc – history_doc: документ истории базы: новый объект (СоздатьДокумент, ОбработкаЗаполнения), поля и строки
// табличных частей записи мастера, Записать(Проведение) – проведённый (Проведен = Ложь у записи – Записать()). Запись
// as_posted (пример отчёта, viz compose_fill) – загрузкой, как данные обмена: ОбменДанными.Загрузка = Истина, без
// ОбработкиЗаполнения – платформа пишет её без обработчиков и проверки заполнения, проведённой – без
// ОбработкиПроведения (отчёту нужны строки документа; проведение ERP – минуты, проверка заполнения – поля, которых
// отчёт не читает).
func (e *Engine) historyDoc(proper string, m *meta.Meta, it *Dict, work *base.State) srHistoryDoc {
	refType := "документссылка." + py.Lower(proper)
	e.Action0 = e.Work() // ввод документа – своё действие пользователя (MaxSteps)
	c := e.SetObject(refType, nil, work, false)
	type fv struct {
		name string
		v    any
	}
	fields := py.NewDict[string, fv]()
	if fd, _ := dictGet(it, "fields").(*Dict); fd != nil {
		for k, v := range fd.All() {
			fields.Set(py.Lower(k), fv{k, v})
		}
	}
	pv, has := fields.Get("проведен")
	fields.Delete("проведен")
	post := !(has && pv.v == false) && m != nil && m.Posting
	out := srHistoryDoc{typ: "Документ." + proper, posted: post}
	e.Refusal = ""
	func() {
		defer func() {
			if r := recover(); r != nil {
				if x, ok := r.(*base.Raise); ok {
					// почему – что сказала запись (records: проверка заполнения, Отказ обработчика), иначе исключение
					out.fail = e.Refusal
					if out.fail == "" {
						out.fail = "не записан: " + x.What
					}
					e.Refusal = ""
					return
				}
				panic(r)
			}
		}()
		var ex base.Value
		if en, ok := work.R(c).P().Get("обменданными"); ok {
			ex = en.V
		}
		if exc, ok := ex.(*base.Coll); ok && truthy(dictGet(it, "as_posted")) {
			work.W(exc).P().Set("загрузка", base.E("Загрузка", true))
		} else {
			e.SetobjMethod(c, "заполнить", []base.Value{nil}, work)
		}
		attrs := py.NewDict[string, *meta.Attr]()
		anames := map[string]string{}
		if m != nil {
			for n, a := range m.Attrs.All() {
				attrs.Set(py.Lower(n), a)
				anames[py.Lower(n)] = n
			}
		}
		for low, f := range fields.All() {
			n := f.name
			var types []string
			if a, ok := attrs.Get(low); ok {
				n = anames[low]
				types = slices.Clone(a.Types)
			} else if low == "дата" {
				types = []string{"xs:dateTime"}
			} else if low == "номер" {
				types = []string{"xs:string"}
			}
			if types == nil {
				types = []string{}
			}
			work.W(c).P().Set(low, base.E(n, e.RecValue(f.v, types, proper+"."+n, false)))
		}
		tss, _ := dictGet(it, "ts").(*Dict)
		for tname, rows := range tss.All() {
			var tn string
			var tm *meta.TS
			if m != nil {
				for n, x := range m.TS.All() {
					if py.Lower(n) == py.Lower(tname) {
						tn, tm = n, x
						break
					}
				}
			}
			var vt *base.Coll
			if tn != "" {
				if en, ok := work.R(c).P().Get(py.Lower(tn)); ok {
					vt, _ = en.V.(*base.Coll)
				}
			}
			if vt == nil || vt.Kind != "p:vt" {
				continue
			}
			cols := map[string]fv{}
			if tm != nil {
				for cn, x := range tm.Cols.All() {
					cols[py.Lower(cn)] = fv{cn, x}
				}
			}
			rl, _ := rows.([]any)
			for _, row := range rl {
				r := e.VtMethod(vt, "добавить", []base.Value{}, work).(*base.Coll)
				rd, _ := row.(*Dict)
				for col, val := range rd.All() {
					cn, ctypes := col, []string{}
					if x, ok := cols[py.Lower(col)]; ok {
						cn = x.name
						if a, _ := x.v.(*meta.Attr); a != nil {
							ctypes = slices.Clone(a.Types)
						}
					}
					work.W(r).P().Set(py.Lower(cn), base.E(cn, e.RecValue(val, ctypes, proper+"."+tn+"."+cn, false)))
				}
			}
		}
		mode := "запись"
		if post {
			mode = "проведение"
		}
		e.SetobjMethod(c, "записать", []base.Value{&base.SysVal{Enum: "режимзаписидокумента", Name: mode}}, work)
	}()
	en, _ := work.R(c).P().Get("ссылка")
	out.ref = en.V
	return out
}

// srRecDate – _rec_date: дата записи документа мастера – порядок истории: «ДД.ММ.ГГГГ» или ГГГГММДД; нет – как
// задана.
func srRecDate(it any) string {
	d, _ := it.(*Dict)
	fd, _ := dictGet(d, "fields").(*Dict)
	v := dictGet(fd, "Дата")
	s := ""
	if truthy(v) {
		s = srStr(v)
	}
	if m := srReDate.FullMatch(s); m != nil {
		return m.Group(3) + m.Group(2) + m.Group(1)
	}
	return s
}

// srStr – str(x) значения из данных мастера (строка, число, булево).
func srStr(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return py.Str(v)
}

var srReDate = pyre.MustCompile(`\s*(\d{2})\.(\d{2})\.(\d{4}).*`, 0)

// srUnknownFields – _unknown_fields: поля записей, значения которых неизвестны, – для причины: « (поля: А, Б)».
func srUnknownFields(recs []*py.Dict[string, base.Value]) string {
	set := map[string]bool{}
	for _, r := range recs {
		for k, x := range r.All() {
			if srUnsure(x) {
				set[k] = true
			}
		}
	}
	if len(set) == 0 {
		return ""
	}
	names := make([]string, 0, len(set))
	for k := range set {
		names = append(names, k)
	}
	slices.Sort(names)
	return " (поля: " + strings.Join(names[:min(6, len(names))], ", ") + ")"
}
