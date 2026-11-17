// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/dcs_report.py
package rt

import (
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// dcsReportState – поля раздела dcs_report, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type dcsReportState struct{}

// dcrPeriodRe – произвольный период данных сценария: «ДД.ММ.ГГГГ - ДД.ММ.ГГГГ».
var dcrPeriodRe = pyre.MustCompile(`\s*(\d\d)\.(\d\d)\.(\d{4})\s*[-–]\s*(\d\d)\.(\d\d)\.(\d{4})\s*`, 0)

// dcrProps – _b(obj, st).d словаря свойств для d.get Python: у списка – AttributeError, у соответствия (ключи – не
// строки свойств) – пусто.
func dcrProps(c *base.Coll, st *base.State) *base.Props {
	b := base.Bd(c, st)
	if p := b.P(); p != nil {
		return p
	}
	if b.IsList() {
		py.Throw("AttributeError", "'list' object has no attribute 'get'")
	}
	return base.NewProps()
}

// dcrGet – (d.get(key) or ("", def))[1].
func dcrGet(p *base.Props, key string, def base.Value) base.Value {
	if e, ok := p.Get(key); ok {
		return e.V
	}
	return def
}

// dcrHas – key in _b(c, st).d: у списка – среди элементов, у словаря – среди ключей.
func dcrHas(b *base.Body, key string) bool {
	switch d := b.D.(type) {
	case *base.Props:
		return d.Has(key)
	case *base.List:
		for _, x := range d.V {
			if s, ok := x.(string); ok && s == key {
				return true
			}
		}
	case *base.VMap:
		return d.Has(key)
	}
	return false
}

// dcrElems – list(b.d): элементы списка, ключи словаря.
func dcrElems(b *base.Body) []base.Value {
	switch d := b.D.(type) {
	case *base.List:
		return append([]base.Value(nil), d.V...)
	case *base.Props:
		out := make([]base.Value, 0, d.Len())
		for _, k := range d.Keys() {
			out = append(out, k)
		}
		return out
	case *base.VMap:
		return append([]base.Value(nil), d.Keys()...)
	}
	return nil
}

// dcrSetting – (d.get("\x00dcs") or ("", {}))[1] or {}: описание настройки из схемы (нет – пустое).
func dcrSetting(p *base.Props) *base.Setting {
	if s, ok := dcrGet(p, "\x00dcs", nil).(*base.Setting); ok && s != nil {
		return s
	}
	return &base.Setting{}
}

// dcrPartial – значение partial Python для результата: False, True или _MB (2).
func dcrPartial(p int8) any {
	switch p {
	case 0:
		return false
	case 1:
		return true
	}
	return int64(p)
}

// ---------- отчёт на СКД: вариант, компоновщик, пользовательские настройки ----------

// Parsed – parsed: Настройки варианта основной схемы (dcs.parse_settings) по имени варианта; None – первый вариант.
// nil – None.
func (e *Engine) Parsed(key base.Value) *base.Setting {
	if e.Schema == nil {
		return nil
	}
	var k *string
	if key != nil {
		s := canon.PyStr(key)
		k = &s
	}
	v := e.Schema.Variant(k)
	if v == nil {
		return nil
	}
	if got, ok := e.parsed[v.Name]; ok {
		s, _ := got.(*base.Setting)
		return s
	}
	s := dcs.ParseSettings(v.Settings, e.Schema)
	e.parsed[v.Name] = s
	return s
}

// SchemaObj – schema_obj: СхемаКомпоновкиДанных отчёта: варианты настроек (имя, представление, настройки) и настройки
// по умолчанию; наборы данных и параметры схемы – только при «Сформировать» (объектами по первому обращению кода).
func (e *Engine) SchemaObj() *base.Coll {
	rt := e.Rt()
	vs := []base.Value{}
	for _, v := range e.Schema.Variants {
		vs = append(vs, rt.Pobj("dcvariant", []base.NV{{N: "Имя", V: v.Name}, {N: "Представление", V: v.Title},
			{N: "Настройки", V: rt.DcSettings(e.Parsed(v.Name))}}, false))
	}
	obj := rt.Pobj("dcschema", []base.NV{{N: "ВариантыНастроек", V: rt.Plist("dcvariant", vs, false, false)},
		{N: "НастройкиПоУмолчанию", V: rt.DcSettings(e.Parsed(nil))},
		{N: "НаборыДанных", V: rt.Empty("?")}, {N: "Параметры", V: rt.Empty("?")}}, false)
	if truthy(dictGet(e.Sample, "compose")) {
		// «Сформировать» (dcs_compose): код отчёта берёт НаборыДанных схемы и правит запрос – коллекции схемы
		// объектами из макета (dcMaterialize), компоновка – по ним
		obj.B.P().Set("\x00schema", base.H(e.Schema))
	}
	return obj
}

// dcrUserList – user_list: ПользовательскиеНастройки.Элементы по настройкам → (элементы, известен ли состав):
// настройки с идентификатором, кроме недоступных, – копии, в порядке платформы (dcs.user_items); значения – из данных
// сценария. Настройка, место которой в порядке платформы не проверено, и все после неё – в списке, но их индекс
// неизвестен (скрытое "\x00noindex"). Неизвестная часть настроек – дальше состав неизвестен (список неполный).
func (e *Engine) dcrUserList(settings base.Value, st *base.State) ([]base.Value, bool) {
	out, sure, order := []base.Value{}, true, true
	add := func(obj base.Value, ok bool) {
		if !sure {
			return
		}
		c, isColl := obj.(*base.Coll)
		if !isColl || c.Kind == "?" {
			sure = false
			return
		}
		b := base.Bd(c, st)
		if dcrHas(b, "\x00extra") {
			sure = false
			return
		}
		d := dcrProps(c, st)
		uid := dcrGet(d, "идентификаторпользовательскойнастройки", "")
		vm := dcrGet(d, "режимотображения", base.U)
		if uid == "" || dcrSetting(d).Restricted {
			return // параметр с ограничением использования в схеме в настройки не попадает
		}
		_, uidStr := uid.(string)
		sv, isSys := vm.(*base.SysVal)
		if !uidStr || !isSys || d.Has("\x00inner") {
			sure = false
		} else if sv.Name != "недоступный" {
			order = order && ok
			cp := e.dcrUserCopy(c, st)
			if !order {
				cp.B.P().Set("\x00noindex", base.H(true))
			}
			out = append(out, cp)
		}
	}
	items := func(obj base.Value, key string) []base.Value {
		var lst base.Value
		if c, ok := obj.(*base.Coll); ok && base.ItemsKinds[c.Kind] {
			lst = c
		} else {
			lst = base.Prop(obj, key, base.U, st)
		}
		if c, ok := lst.(*base.Coll); ok && base.ItemsKinds[c.Kind] {
			lst = base.Prop(c, "\x00items", base.U, st)
		}
		c, ok := lst.(*base.Coll)
		if !ok || c.Kind == "?" {
			return []base.Value{base.U}
		}
		b := base.Bd(c, st)
		got := dcrElems(b)
		if b.Partial != 0 {
			got = append(got, base.U) // U – неизвестные элементы в конце
		}
		return got
	}
	var filt func(lst []base.Value, ok bool)
	filt = func(lst []base.Value, ok bool) {
		for _, x := range lst {
			add(x, ok)
			if c, isColl := x.(*base.Coll); isColl && c.Kind == "p:filtergroup" {
				filt(items(c, "элементы"), ok)
			}
		}
	}
	// отбор (и его элементы), порядок, выбор
	parts := func(x base.Value, ok bool) {
		if f := base.Prop(x, "отбор", nil, st); f != nil {
			add(f, ok)
			filt(items(f, "элементы"), ok)
		}
		for _, key := range []string{"порядок", "выбор"} {
			if c := base.Prop(x, key, nil, st); c != nil {
				add(c, ok)
				if cc, isColl := c.(*base.Coll); isColl && cc.Kind != "?" && dcrHas(base.Bd(cc, st), "\x00inner") {
					sure = false
				}
			}
		}
	}
	var structure func(coll base.Value, ok, top bool)
	structure = func(coll base.Value, ok, top bool) {
		// настройка самой коллекции: у структуры настроек – перед элементами (кадр), у вложенных коллекций место
		// не проверено
		add(coll, ok && top)
		for _, x := range items(coll, "элементы") {
			add(x, ok)
			if c, isColl := x.(*base.Coll); !isColl || c.Kind == "?" {
				continue
			}
			parts(x, ok) // как у настроек (выбор таблицы перед её строками – кадр)
			if ca := base.Prop(x, "условноеоформление", nil, st); ca != nil {
				for _, y := range append([]base.Value{ca}, items(ca, "элементы")...) {
					add(y, false)
				}
			}
			for _, y := range items(base.Prop(x, "параметрывывода", base.U, st), "элементы") {
				add(y, false)
			}
			for _, key := range []string{"строки", "колонки", "серии", "точки"} {
				if c := base.Prop(x, key, nil, st); c != nil {
					structure(c, ok && key == "строки", false) // строки таблицы – кадр
				}
			}
			if c := base.Prop(x, "структура", nil, st); c != nil {
				structure(c, ok, false)
			}
		}
	}
	if c, ok := settings.(*base.Coll); ok && c.Kind != "?" && dcrHas(base.Bd(c, st), "\x00extra") {
		return out, false
	}
	for _, x := range items(base.Prop(settings, "параметрыданных", base.U, st), "элементы") {
		add(x, true)
	}
	parts(settings, true)
	ca := base.Prop(settings, "условноеоформление", base.U, st)
	add(ca, true) // после выбора (кадр)
	for _, x := range items(ca, "элементы") {
		add(x, false)
	}
	for _, x := range items(base.Prop(settings, "параметрывывода", base.U, st), "элементы") {
		add(x, false)
	}
	structure(base.Prop(settings, "структура", base.U, st), true, true)
	return out, sure
}

// dcrUserCopy – user_copy: Элемент пользовательских настроек – копия настройки (свои свойства; вложенные коллекции
// общие) со значением из данных сценария («Настройки.<идентификатор>»).
func (e *Engine) dcrUserCopy(obj *base.Coll, st *base.State) *base.Coll {
	c := e.Rt().NewColl(obj.Kind, &base.Props{Dict: *dcrProps(obj, st).Dict.Copy()}, 0, false)
	en, ok := c.B.P().Get("идентификаторпользовательскойнастройки")
	if !ok {
		py.Throw("KeyError", py.ReprStr("идентификаторпользовательскойнастройки"))
	}
	uid := py.Lower(en.V.(string))
	if raw, ok := e.SettingData[uid]; ok {
		e.dcrApplySetting(c, raw)
	}
	return c
}

// dcrApplySetting – apply_setting: Значение пользовательской настройки из данных сценария: у параметра и элемента
// отбора – значение (пустое – настройка не используется, иначе используется), у остальных – использование
// (Истина / Ложь).
// raw – данные сценария (JSON).
func (e *Engine) dcrApplySetting(c *base.Coll, raw any) {
	d := c.B.P()
	s := dcrSetting(d)
	key := ""
	switch c.Kind {
	case "p:param":
		key = "значение"
	case "p:filteritem":
		key = "правоезначение"
	}
	if key == "" {
		if b, ok := base.AsBool(raw).(bool); ok {
			d.Set("использование", base.E("Использование", b))
		}
		return
	}
	types := []string{}
	for _, t := range s.Types {
		if t != "" {
			types = append(types, t)
		}
	}
	cmp := dcrGet(d, "видсравнения", nil)
	if raw == nil || raw == "" || raw == false {
		d.Set("использование", base.E("Использование", false))
		return
	}
	rt := e.Rt()
	var v base.Value
	sv, isSys := cmp.(*base.SysVal)
	switch {
	case isSys && base.ListCmp[sv.Name]:
		items := []base.Value{}
		for _, x := range strings.Split(canon.PyStr(raw), ";") {
			if py.Strip(x) != "" {
				items = append(items, rt.VlItem(e.Convert(py.Strip(x), types, s.Title), ""))
			}
		}
		v = rt.Plist("vl", items, false, false)
	case len(types) == 1 && types[0] == "v8:StandardPeriod":
		text := canon.PyStr(raw)
		m := dcrPeriodRe.FullMatch(text)
		low := py.Lower(py.Strip(text))
		name := ""
		for en, ru := range base.Periods.All() {
			if low == py.Lower(en) || low == py.Lower(ru) || low == py.Lower(source.Humanize(ru)) {
				name = ru
				break
			}
		}
		switch {
		case m != nil:
			v = rt.Period("Custom", &base.Date{S: m.Group(3) + m.Group(2) + m.Group(1) + "000000"},
				&base.Date{S: m.Group(6) + m.Group(5) + m.Group(4) + "235959"})
		case name != "":
			v = rt.Period(name, base.EmptyDate, base.EmptyDate)
		default:
			v = base.U
		}
	default:
		v = e.Convert(raw, types, s.Title)
	}
	n := key
	if old, ok := d.Get(key); ok {
		n = old.Name
	}
	d.Set(key, base.E(n, v))
	d.Set("использование", base.E("Использование", true))
}

// dcrSetComposer – set_composer: Настройки загружены в компоновщик: пользовательские настройки – заново по ним. В
// компоновщике отчёта настройки связаны с его схемой: доступные поля и параметры (bind_avail).
func (e *Engine) dcrSetComposer(comp *base.Coll, settings base.Value, st *base.State) {
	if got, _ := st.Obj.Get("компоновщикнастроек"); got == base.Value(comp) {
		e.dcrBindAvail(settings, st, 0)
	}
	b := st.W(comp)
	b.P().Set("настройки", base.E("Настройки", settings))
	var users base.Value
	if c, ok := settings.(*base.Coll); ok && c.Kind == "p:dcsettings" {
		items, sure := e.dcrUserList(settings, st)
		users = e.Rt().DcUsers(items, !sure)
	} else {
		users = e.Rt().Empty("?")
	}
	b.P().Set("пользовательскиенастройки", base.E("ПользовательскиеНастройки", users))
}

// dcrBindAvail – bind_avail: Настройки, загруженные в компоновщик отчёта, – с доступными полями отбора и доступными
// параметрами его схемы (у созданных кодом их не было): отбор, параметры данных и вывода, элементы структуры.
func (e *Engine) dcrBindAvail(obj base.Value, st *base.State, depth int) {
	c, ok := obj.(*base.Coll)
	if !ok || c.Kind == "?" || depth > 30 || e.Schema == nil {
		return
	}
	d := dcrProps(c, st)
	for _, key := range []string{"отбор", "параметрыданных", "параметрывывода"} {
		part, ok := dcrGet(d, key, nil).(*base.Coll)
		if !ok || part.Kind == "?" {
			continue
		}
		pk := "доступныепараметры"
		if part.Kind == "p:filter" {
			pk = "доступныеполяотбора"
		}
		en, has := dcrProps(part, st).Get(pk)
		if has && en.V == base.U {
			kind := "dcavailoutparams"
			switch part.Kind {
			case "p:filter":
				kind = "dcavailfields"
			case "p:dataparams":
				kind = "dcavailparams"
			}
			st.W(part).P().Set(pk, base.E(en.Name, e.Rt().Avail(kind, true)))
		}
	}
	for _, key := range []string{"структура", "строки", "колонки", "серии", "точки"} {
		if x, ok := dcrGet(d, key, nil).(*base.Coll); ok && base.ItemsKinds[x.Kind] {
			for _, y := range dcrElems(base.Bd(base.ItemsList(x, st), st)) {
				e.dcrBindAvail(y, st, depth+1)
			}
		}
	}
}

// dcrFire – fire: Событие формы, которое вызывает платформа, → (состояние, значение первого параметра после
// обработчиков – СтандартнаяОбработка передаётся следующему).
func (e *Engine) dcrFire(st *base.State, event string, args []base.Value) (*base.State, base.Value) {
	e.HasCancel = false
	var first base.Value
	if len(args) > 0 {
		first = args[0]
	}
	for _, h := range e.Form.Handlers(event, e.Procs.Has) {
		if !e.Procs.Has(py.Lower(h)) {
			e.Note("нет процедуры обработчика " + h)
			continue
		}
		vals := []base.Value{first}
		if len(args) > 1 {
			vals = append(vals, args[1:]...)
		}
		var out []base.Value
		_, st, out = e.RunChain(e.FormCtx, py.Lower(h), vals, st, true)
		if len(out) > 0 {
			first = out[0]
		}
	}
	return st, first
}

// LoadVariant – load_variant: Форма отчёта после ПриСозданииНаСервере: платформа загружает вариант с ключом
// КлючТекущегоВарианта (код его не выбрал – Параметры.КлючВарианта, иначе первый вариант основной схемы) в компоновщик
// отчёта: ПередЗагрузкойВариантаНаСервере(Настройки) → настройки в компоновщике → ПриЗагрузкеВариантаНаСервере →
// пользовательские настройки по варианту (сохранённых нет – первое открытие) с данными сценария →
// Перед/ПриЗагрузкеПользовательскихНастроекНаСервере(Настройки, Истина) →
// ПриОбновленииСоставаПользовательскихНастроекНаСервере(СтандартнаяОбработка): при стандартной обработке элементы
// пользовательских настроек создаёт платформа – в группе ГруппаПользовательскихНастроек формы.
func (e *Engine) LoadVariant(st *base.State) *base.State {
	key, _ := st.Mod.Get("ключтекущеговарианта")
	if key == nil || key == "" {
		p, _ := e.Params.Get("ключварианта")
		if s, ok := p.(string); ok && s != "" {
			key = s
		} else if p == nil || p == "" {
			key = nil
		} else {
			key = base.U
		}
	}
	ks, isStr := key.(string)
	if key != nil && !isStr {
		e.Note("вариант отчёта не вычислен (его ключ решают данные) – панель настроек не построена")
		return st
	}
	var kp *string
	if isStr {
		kp = &ks
	}
	v := e.Schema.Variant(kp)
	comp, _ := st.Obj.Get("компоновщикнастроек")
	if v == nil {
		shown := "None"
		if isStr {
			shown = ks
		}
		e.Note("вариант отчёта «" + shown + "» не из основной схемы (пользовательский вариант – в базе): " +
			"его настройки неизвестны")
		if c, ok := comp.(*base.Coll); ok && c.Kind == "p:composer" {
			e.dcrSetComposer(c, e.Rt().Empty("?"), st)
		}
		return st
	}
	e.Variant = NewDict("name", v.Name, "title", v.Title, "settings", v.Settings)
	st.Put(st.Mod, "ключтекущеговарианта", v.Name)
	st.Put(st.Mod, "представлениетекущеговарианта", v.Title)
	newS := e.Rt().DcSettings(e.Parsed(v.Name))
	st, _ = e.dcrFire(st, "BeforeLoadVariantAtServer", []base.Value{newS})
	comp, _ = st.Obj.Get("компоновщикнастроек")
	c, ok := comp.(*base.Coll)
	if !ok || c.Kind != "p:composer" {
		return st
	}
	loaded := e.Deep(newS, st, nil)
	e.extParamsApply(loaded, st) // сверх оракула (ext_report_params.go): параметры из панели 1Yes
	e.dcrSetComposer(c, loaded, st)
	st, _ = e.dcrFire(st, "OnLoadVariantAtServer", []base.Value{loaded})
	users := base.Prop(c, "пользовательскиенастройки", base.U, st)
	st, _ = e.dcrFire(st, "BeforeLoadUserSettingsAtServer", []base.Value{users, true})
	st, _ = e.dcrFire(st, "OnLoadUserSettingsAtServer", []base.Value{users, true})
	st, std := e.dcrFire(st, "OnUpdateUserSettingSetAtServer", []base.Value{true})
	if std == true {
		if e.Form.SettingsGroup != "" {
			e.SettingsItems(st, e.Form.SettingsGroup, nil, "стандартная обработка")
		}
	} else if std != false {
		e.Note("панель настроек отчёта: стандартная обработка ПриОбновленииСоставаПользовательскихНастроек" +
			"НаСервере не вычислена – элементы платформы не нарисованы")
	}
	return st
}

// dcrSettingText – setting_text: Текст значения пользовательской настройки в поле: период – вариантом или датами,
// список – через «; ». → строка, Булево или nil (None).
func (e *Engine) dcrSettingText(v base.Value, st *base.State) base.Value {
	c, isColl := v.(*base.Coll)
	if isColl && c.Kind == "p:period" {
		vr := base.Prop(c, "вариант", base.U, st)
		a, b := base.Prop(c, "датаначала", base.U, st), base.Prop(c, "датаокончания", base.U, st)
		sv, isSys := vr.(*base.SysVal)
		if isSys && sv.Name == "произвольныйпериод" {
			da, okA := a.(*base.Date)
			db, okB := b.(*base.Date)
			if okA && okB {
				if da.S == db.S && db.S == base.EmptyDate.S {
					return ""
				}
				return dcrFmt(e.Display(da, nil)) + " - " + dcrFmt(e.Display(db, nil))
			}
			return nil
		}
		if isSys {
			for _, ru := range base.Periods.Values() {
				if py.Lower(ru) == sv.Name {
					return source.Humanize(ru)
				}
			}
		}
		return nil
	}
	if isColl && c.Kind == "p:bdate" {
		// стандартная дата начала: произвольная – датой, остальные – вариантом («Начало этого дня», кадры)
		vr := base.Prop(c, "вариант", base.U, st)
		sv, isSys := vr.(*base.SysVal)
		if isSys && sv.Name == "произвольнаядата" {
			if d, ok := base.Prop(c, "дата", base.U, st).(*base.Date); ok {
				return e.Display(d, nil)
			}
			return nil
		}
		if isSys {
			for _, ru := range base.Bdates.Values() {
				if py.Lower(ru) == sv.Name {
					return source.Humanize(ru)
				}
			}
		}
		return nil
	}
	if isColl && c.Kind == "p:list:vl" {
		b := st.R(c)
		parts := []base.Value{}
		for _, x := range dcrElems(b) {
			parts = append(parts, e.Display(base.Prop(x, "значение", base.U, st), nil))
		}
		if b.Partial != 0 {
			return nil
		}
		strs := make([]string, len(parts))
		for i, x := range parts {
			s, ok := x.(string)
			if !ok {
				return nil
			}
			strs[i] = s
		}
		return strings.Join(strs, "; ")
	}
	x := e.Display(v, nil)
	switch x.(type) {
	case string, bool:
		return x
	}
	return nil
}

// dcrFmt – f"{x}" значения display (строка, Булево, None).
func dcrFmt(x base.Value) string {
	switch v := x.(type) {
	case string:
		return v
	case nil:
		return "None"
	case bool:
		if v {
			return "True"
		}
		return "False"
	}
	return canon.PyStr(x)
}

// dcrPart – часть пользовательской настройки, у которой платформа создаёт поле: свойство, вид поля, типы, значение.
type dcrPart struct {
	prop, view string
	types      []string
	value      base.Value
}

// SettingsItems – settings_items: СоздатьЭлементыФормыПользовательскихНастроек(Группа, Режим, КоличествоКолонок) – вид
// платформы. На каждую пользовательскую настройку отчёта в режиме (быстрый доступ – Авто и БыстрыйДоступ, все – и
// Обычный; не задан – по типу формы: у основной быстрый доступ) в группе создаются поля
// КомпоновщикНастроекПользовательскиеНастройкиЭлемент<индекс><свойство>: Использование (флажок с представлением
// настройки), у элемента отбора в режиме «все» ВидСравнения, у параметра и элемента отбора Значение (поле ввода;
// подпись – у поля значения); у элемента структуры – только флажок с подписью. Поле связано со служебным реквизитом
// (added_attrs, virtual). Сам отбор, порядок, выбор, группа отбора, оформление и настройки с неизвестным индексом не
// рисуются – в отчёте (panel).
// parent, mode – значения исполнителя (mode nil – None).
func (e *Engine) SettingsItems(st *base.State, parent, mode base.Value, how string) {
	var comp base.Value
	if e.Form.Report {
		comp, _ = st.Obj.Get("компоновщикнастроек")
	}
	var users, lst base.Value = base.U, base.U
	if c, ok := comp.(*base.Coll); ok && c.Kind == "p:composer" {
		users = base.Prop(c, "пользовательскиенастройки", base.U, st)
	}
	if c, ok := users.(*base.Coll); ok && c.Kind == "p:usersettings" {
		lst = base.Prop(c, "элементы", base.U, st)
	}
	made, skipped, settings := []any{}, []any{}, []any{}
	snapshot := NewDict()
	panel := NewDict("how", how, "made", made, "skipped", skipped, "partial", false, "unknown", false,
		"snapshot", snapshot, "group", nil, "parent", parent, "settings", settings)
	e.Panel = panel
	defer func() { panel.Set("made", made); panel.Set("skipped", skipped); panel.Set("settings", settings) }()
	if mode == nil {
		mode = "все"
		if e.Form.ReportType == "основная" {
			mode = "быстрыйдоступ"
		}
	}
	ps, parentStr := parent.(string)
	ms, modeStr := mode.(string)
	lc, lstColl := lst.(*base.Coll)
	if !parentStr || !modeStr || !lstColl || lc.Kind == "?" {
		panel.Set("unknown", true)
		why := "пользовательские настройки неизвестны"
		if !parentStr {
			why = "группа не вычислена"
		} else if !modeStr {
			why = "режим не вычислен"
		}
		e.Note("панель настроек отчёта: " + why + " – элементы платформы не нарисованы")
		return
	}
	rt := e.Rt()
	b := st.R(lc)
	panel.Set("partial", dcrPartial(b.Partial))
	for i, xv := range dcrElems(b) {
		x, ok := xv.(*base.Coll)
		if !ok || x.Kind == "?" {
			panel.Set("partial", true)
			break
		}
		d := dcrProps(x, st)
		vm := dcrGet(d, "режимотображения", base.U)
		s, _ := dcrGet(d, "\x00dcs", nil).(*base.Setting)
		var title string
		if s != nil {
			title = dcs.SettingTitle(s)
		} else {
			title = e.dcrSettingTitle(x, st)
		}
		orIdx := func() string {
			if title != "" {
				return title
			}
			return "настройка " + py.Str(int64(i))
		}
		sv, isSys := vm.(*base.SysVal)
		if !isSys {
			skipped = append(skipped, orIdx())
			continue
		}
		if sv.Name != "авто" && sv.Name != "быстрыйдоступ" && !(ms == "все" && sv.Name == "обычный") {
			continue
		}
		if d.Has("\x00noindex") { // индекс неизвестен (порядок платформы не проверен): имя элемента – по нему
			skipped = append(skipped, orIdx())
			continue
		}
		use := dcrGet(d, "использование", base.U)
		_, useBool := use.(bool)
		var useV base.Value = base.U
		if useBool {
			useV = use
		}
		parts := []dcrPart{{"Использование", "полефлажка", []string{"xs:boolean"}, useV}}
		if x.Kind == "p:param" && s != nil && s.Always {
			parts = nil // параметр с использованием «Всегда» не выключают: флажка нет, только значение
		}
		var sTypes []string
		if s != nil {
			sTypes = s.Types
		}
		switch {
		case x.Kind == "p:filteritem":
			cmp := dcrGet(d, "видсравнения", base.U)
			cname, hasName := "", false
			if c, ok := cmp.(*base.SysVal); ok {
				cname, hasName = c.Name, true
			}
			if ms == "все" { // в быстром доступе поля вида сравнения платформа не создаёт (кадры)
				var pres base.Value = base.U
				if hasName {
					if p, ok := base.CmpPres.Get(cname); ok {
						pres = p
					}
				}
				parts = append(parts, dcrPart{"ВидСравнения", "полеввода", []string{"xs:string"}, pres})
			}
			types := append([]string{}, sTypes...)
			if hasName && base.ListCmp[cname] {
				types = []string{"v8:ValueListType"}
			}
			parts = append(parts, dcrPart{"Значение", "полеввода", types, dcrGet(d, "правоезначение", base.U)})
		case x.Kind == "p:param":
			parts = append(parts, dcrPart{"Значение", "полеввода", append([]string{}, sTypes...),
				dcrGet(d, "значение", base.U)})
		case !base.StructObjKinds[x.Kind]:
			skipped = append(skipped, orIdx())
			continue
		}
		uid := dcrGet(d, "идентификаторпользовательскойнастройки", "")
		val := parts[len(parts)-1]
		useOnly := len(parts) == 1 && parts[0].prop == "Использование"
		var typ *Dict
		switch {
		case useOnly:
			typ = NewDict("kind", "bool")
		case len(val.types) == 1 && val.types[0] == "v8:ValueListType":
			typ = NewDict("kind", "str", "placeholder", "Значения через «;»")
		case len(val.types) == 1 && val.types[0] == "v8:StandardPeriod":
			typ = NewDict("kind", "str", "placeholder", "ДД.ММ.ГГГГ - ДД.ММ.ГГГГ или «Этот месяц»")
		default:
			typ = e.InputType(val.types)
		}
		var value *Dict
		if _, isColl := val.value.(*base.Coll); useOnly || !isColl {
			value = e.InputValue(val.value)
		} else {
			text := e.dcrSettingText(val.value, st)
			if !truthy(text) {
				text = "неизвестно"
			}
			value = NewDict("text", text, "v", e.dcrSettingText(val.value, st))
		}
		var useOut any
		if useBool {
			useOut = use
		}
		elements := []any{}
		for _, p := range parts {
			elements = append(elements, base.UsName+"Элемент"+py.Str(int64(i))+p.prop)
		}
		settings = append(settings, NewDict("id", uid, "index", int64(i), "title", title, "use_only", useOnly,
			"type", typ, "value", value, "use", useOut, "elements", elements))
		for _, p := range parts {
			name := base.UsName + "Элемент" + py.Str(int64(i)) + p.prop
			k := py.Lower(name)
			item := NewDict("\x00new", "field", "\x00name", name, "\x00parent", ps, "\x00before", nil,
				"\x00seq", rt.NextSeq(), "\x00del", false, "p:вид", &base.SysVal{Enum: "видполяформы", Name: p.view},
				"p:путькданным", name, "заголовок", title)
			st.Put(st.Items, k, item)
			// подпись настройки – у поля значения (так её показывает 1С), у флажка при поле значения и у вида
			// сравнения её нет; у настройки без значения (группировка) – у флажка
			if p.prop == "ВидСравнения" || (p.prop == "Использование" && len(parts) > 1) {
				item.Set("p:положениезаголовка", &base.SysVal{Enum: "положениезаголовкаэлементаформы", Name: "нет"})
			}
			types := p.types
			if c, ok := p.value.(*base.Coll); ok && c.Kind == "p:bdate" {
				types = []string{"v8:StandardBeginningDate"} // дата вариантом («Начало этого дня»): ▾ и календарь (кадры)
			}
			e.AddedAttrs.Set(k, NewDict("name", name, "types", types, "title", title, "virtual", true))
			var text base.Value
			if p.value != base.U {
				text = e.dcrSettingText(p.value, st)
			}
			var avail []base.AvailValue
			if p.prop == "Значение" && s != nil {
				avail = s.Avail
			}
			if len(avail) > 0 {
				// доступные значения схемы – список выбора поля: оно показывает представление значения из
				// списка (кадры: «Выпуску» у значения 1)
				item.Set("p:режимвыбораизсписка", true)
				if p.value != base.U {
					for _, a := range avail {
						if truthy(a.Pres) && rt.Eq1C(rt.XmlValue(a.V), p.value) == true {
							text = a.Pres
							break
						}
					}
				}
			}
			if text != nil {
				e.Shown.Set(k, text)
			}
			made = append(made, name)
			snapshot.Set(k, item.Copy())
		}
	}
	gv, _ := st.Items.Get(ps)
	g, _ := gv.(*Dict)
	// группа, куда метод положил элементы: созданная кодом – её запись (снимок восстанавливает и её)
	if g.Has("\x00new") {
		panel.Set("group", g.Copy())
	}
}

// dcrSettingTitle – setting_title: Представление настройки, созданной кодом (не из схемы): своё представление, у
// отбора – поле, у параметра – его имя.
func (e *Engine) dcrSettingTitle(x *base.Coll, st *base.State) string {
	for _, key := range []string{"представлениепользовательскойнастройки", "представление"} {
		if v, ok := base.Prop(x, key, nil, st).(string); ok && v != "" {
			return v
		}
	}
	if left, ok := base.Prop(x, "левоезначение", nil, st).(*base.DcsField); ok {
		return source.Humanize(left.Path)
	}
	if p, ok := base.Prop(x, "параметр", nil, st).(string); ok {
		return source.Humanize(p)
	}
	return ""
}

// ComposerMethod – composer_method: Методы компоновщика настроек: загрузка настроек (пользовательские – заново по ним),
// пользовательских и фиксированных настроек, получение настроек; неизвестный аргумент – настройки неизвестны.
func (e *Engine) ComposerMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	var x0 base.Value = base.U
	if len(v) > 0 {
		x0 = v[0]
	}
	if m, ok := x0.(*base.Maybe); ok {
		x0 = m.V // с Неопределено платформа выдаёт ошибку: остаётся объект
	}
	xc, isColl := x0.(*base.Coll)
	switch key {
	case "загрузитьнастройки", "loadsettings":
		var s base.Value
		if isColl && xc.Kind == "p:dcsettings" {
			s = e.Deep(x0, st, nil)
		} else {
			s = e.Rt().Empty("?")
		}
		e.dcrSetComposer(c, s, st)
		if e.Track {
			e.DcFillParams(c, st)
		}
		return nil
	case "загрузитьпользовательскиенастройки", "loadusersettings":
		var u base.Value = x0
		if !isColl || xc.Kind != "p:usersettings" {
			u = e.Rt().Empty("?")
		}
		st.W(c).P().Set("пользовательскиенастройки", base.E("ПользовательскиеНастройки", u))
		return nil
	case "загрузитьфиксированныенастройки", "loadfixedsettings":
		var u base.Value = x0
		if !isColl || xc.Kind != "p:dcsettings" {
			u = e.Rt().Empty("?")
		}
		st.W(c).P().Set("фиксированныенастройки", base.E("ФиксированныеНастройки", u))
		return nil
	case "получитьнастройки", "getsettings":
		return e.Deep(base.Prop(c, "настройки", base.U, st), st, nil)
	case "инициализировать", "initialize":
		if e.Track && isColl && xc.Kind == "p:dcsource" {
			st.W(c).P().Set("\x00source", base.H(base.Prop(xc, "\x00schema", nil, st)))
		}
		return nil
	}
	return base.U
}

// ParamsMethod – params_method: ПараметрыДанных, ПараметрыВывода: НайтиЗначениеПараметра, УстановитьЗначениеПараметра
// по имени параметра (строка или ПараметрКомпоновкиДанных); параметра нет среди известных – неизвестно.
func (e *Engine) ParamsMethod(c *base.Coll, key string, v []base.Value, st *base.State) base.Value {
	name, hasName := "", false
	if len(v) > 0 {
		name, hasName = v[0].(string)
	}
	lst, ok := base.Prop(c, "элементы", base.U, st).(*base.Coll)
	if !ok {
		return base.U
	}
	b := st.R(lst)
	var hit *base.Coll
	for _, x := range dcrElems(b) {
		xc, isColl := x.(*base.Coll)
		if !isColl {
			continue
		}
		p, isStr := base.Prop(xc, "параметр", nil, st).(string)
		if isStr && hasName && py.Lower(p) == py.Lower(name) {
			hit = xc
			break
		}
	}
	switch key {
	case "найтизначениепараметра", "findparametervalue":
		if hit != nil {
			return hit
		}
		return base.U
	case "установитьзначениепараметра", "setparametervalue":
		if hit != nil && len(v) > 1 {
			d := st.W(hit).P()
			d.Set("значение", base.E("Значение", v[1]))
			d.Set("использование", base.E("Использование", true))
		} else {
			st.W(lst).Partial = 1
		}
		return nil
	}
	return base.U
}
