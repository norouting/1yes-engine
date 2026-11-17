// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
package base

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

// ---------- компоновка данных: вариант отчёта, компоновщик настроек ----------
// Объекты платформы по настройкам варианта из основной схемы отчёта (dcs.parse_settings) – то, что читает путь к
// панели пользовательских настроек формы отчёта. Чего в схеме не разобрано (элементы порядка, выбора, условного
// оформления), того и в объектах нет: коллекция неполная. У настройки из схемы – скрытое «\x00dcs»: её описание.

// Setting – настройка из dcs.parse_settings (словарь Python): параметр данных и вывода, отбор, его элемент и группа,
// порядок, выбор, условное оформление и его элемент, элемент структуры, настройка коллекции структуры, настройки
// варианта целиком. Ждёт dcs: тип переедет в internal/core/dcs, здесь останется псевдоним. Поля – ключи словаря;
// чего у вида нет – нулевое значение (s.get(...) or ... Python).
type Setting struct {
	Kind, ID, View, Pres string
	Use                  bool
	Extra                int // неразобранные пользовательские настройки (число; не 0 – есть)
	Inner                int // порядок и выбор: настройки элементов

	// параметр данных и вывода
	Name         string
	Value        *etree.Element
	Title        string
	Types        []string
	Always       bool
	Restricted   bool
	Avail        []AvailValue
	HasAvail     bool // avail не None
	Presentation string

	// отбор: элементы и группы; элемент – Left, Cmp, Right; группа – Group; оба – App
	Items []*Setting
	Group string
	Left  string
	Cmp   string
	Right *etree.Element
	App   string

	// элемент структуры и настройки варианта
	Type                          string
	Filter, Order, Selection, CA  *Setting
	Output                        []*Setting
	ItemsUS                       *Setting
	Rows, Columns, Series, Points []*Setting
	RowsUS, ColumnsUS             *Setting
	SeriesUS, PointsUS            *Setting
	Params                        []*Setting // настройки варианта: параметры данных
	Structure                     []*Setting // настройки варианта: структура
	At                            int        // элемент структуры: номер среди item, row, column родителя
	GroupItems                    []*DcItem  // элемент структуры: поля группировки
	SelItems                      []*DcItem  // выбор: элементы
}

// DcItem – элемент выбора или поле группировки варианта (_sel_items, _group_items): Type – auto, field, folder, ?;
// At – номер среди item родителя; у поля и папки выбора Path, Title, у папки Items; у поля группировки Path, Group.
type DcItem struct {
	Type        string
	Use         bool
	At          int
	Path, Title string
	Group       string
	Items       []*DcItem
}

// AvailValue – доступное значение схемы: элемент значения и представление.
type AvailValue struct {
	V    *etree.Element
	Pres Value
}

// Period – _period: СтандартныйПериод: вариант (имя XML или русское); даты – у произвольного периода, у остальных
// их считает платформа от текущей даты – неизвестны.
func (rt *Rt) Period(variant string, start, end Value) *Coll {
	ru := Get(Periods, variant, variant)
	custom := py.Lower(ru) == "произвольныйпериод"
	var s, e Value = U, U
	if custom {
		s, e = start, end
	}
	return rt.Pobj("period", []NV{{"Вариант", &SysVal{"вариантстандартногопериода", py.Lower(ru)}},
		{"ДатаНачала", s}, {"ДатаОкончания", e}}, false)
}

// Bdate – _bdate: СтандартнаяДатаНачала: дата – у произвольной, у остальных неизвестна.
func (rt *Rt) Bdate(variant string, date Value) *Coll {
	ru := Get(Bdates, variant, variant)
	var d Value = U
	if py.Lower(ru) == "произвольнаядата" {
		d = date
	}
	return rt.Pobj("bdate", []NV{{"Вариант", &SysVal{"вариантстандартнойдатыначала", py.Lower(ru)}}, {"Дата", d}}, false)
}

// Us – _us: свойства пользовательской настройки у объекта настроек и её описание из схемы (s nil – без настройки:
// идентификатор и представление пустые, у объекта из схемы режим – быстрый доступ, у созданного кодом – vm).
func Us(obj *Coll, s *Setting, vm Value) *Coll {
	d := obj.B.P()
	if s == nil {
		s = &Setting{}
	}
	view := vm
	if vm == nil {
		v := s.View
		if v == "" {
			v = "quick"
		}
		ru, ok := Views.Get(v)
		if !ok {
			py.Throw("KeyError", py.ReprStr(v))
		}
		view = &SysVal{"режимотображения", ru}
	}
	for _, p := range []NV{{"ИдентификаторПользовательскойНастройки", s.ID}, {"РежимОтображения", view},
		{"ПредставлениеПользовательскойНастройки", s.Pres}} {
		d.Set(py.Lower(p.N), E(p.N, p.V))
	}
	if s.ID != "" {
		d.Set("\x00dcs", H(s))
	}
	if s.Extra != 0 {
		d.Set("\x00extra", H(true))
	}
	return obj
}

// Td – _td: типы значения схемы (как в Form.xml) → ОписаниеТипов; пусто или тип, которого описание не знает
// (определяемый тип, характеристика), – неизвестно.
func Td(types []string) Value {
	var names []string
	for _, x := range types {
		head, rest, _ := strings.Cut(x, ".")
		_, h2, _ := strings.Cut(head, ":")
		ref, isRef := XmlRef.Get(h2)
		if n, ok := XmlTd.Get(x); ok {
			names = append(names, n)
		} else if isRef && ref != "" && rest != "" {
			names = append(names, ref+"."+py.Lower(rest))
		} else {
			return U
		}
	}
	if len(names) == 0 {
		return U
	}
	return &TypeDesc{Names: names}
}

// TdAttr – _td_attr: ОписаниеТипов реквизита метаданных (типы и квалификаторы): строка фиксированной длины – с
// длиной (её пустое значение – пробелы, Default).
func TdAttr(types []string, fixed bool, length *int) Value {
	td := Td(types)
	if t, ok := td.(*TypeDesc); ok && len(t.Names) == 1 && t.Names[0] == "строка" && fixed && length != nil && *length != 0 {
		return &TypeDesc{Names: t.Names, Quals: []Qual{{"fixed", true}, {"length", int64(*length)}}}
	}
	return td
}

// AvailValues – _avail_values: доступные значения схемы → СписокЗначений; не заданы – Неопределено.
func (rt *Rt) AvailValues(avail []AvailValue) Value {
	if len(avail) == 0 {
		return nil
	}
	items := make([]Value, 0, len(avail))
	for _, a := range avail {
		items = append(items, rt.VlItem(rt.DcValue(a.V), a.Pres))
	}
	return rt.Plist("vl", items, false, false)
}

// Avail – _avail: ДоступныеПоляОтбора / ДоступныеПараметры: у настроек из схемы – объект (НайтиПоле, НайтиПараметр –
// Engine.p_method), у созданных кодом – неизвестно.
func (rt *Rt) Avail(kind string, bound bool) Value {
	if !bound {
		return U
	}
	return rt.Pobj(kind, []NV{{"Элементы", rt.Empty("?")}}, false)
}

// DcValue – _dc_value: значение из настроек варианта; элемента нет – Неопределено.
func (rt *Rt) DcValue(el *etree.Element) Value {
	if el == nil {
		return nil
	}
	if v, ok := el.Get("{http://www.w3.org/2001/XMLSchema-instance}nil"); ok && v == "true" {
		return nil
	}
	return rt.XmlValue(el)
}

// App – _app: применение элемента отбора из схемы (Items, Hierarchy, HierarchyOnly) → значение
// ТипПримененияОтбораКомпоновкиДанных.
func App(it *Setting) string {
	a := it.App
	if a == "" {
		a = "Items"
	}
	m, _ := SysenumCanon.Get("типпримененияотбора")
	return Get(m, py.Lower(a), "элементы")
}

// DcFilter – _dc_filter: отбор варианта: элементы и группы (с пользовательскими настройками), доступные поля.
func (rt *Rt) DcFilter(f *Setting, vm Value) *Coll {
	var items func(lst []*Setting) []Value
	items = func(lst []*Setting) []Value {
		var out []Value
		for _, it := range lst {
			if it.Kind == "fgroup" {
				g := Us(rt.FilterGroup(it.Use, Get(Grp, py.Lower(it.Group), "and"), false, App(it)), it, nil)
				g.B.P().Set("представление", E("Представление", it.Presentation))
				l := PropC(g, "элементы", nil).B.L()
				l.Append(items(it.Items)...)
				out = append(out, g)
				continue
			}
			x := rt.FilterItem(it.Use, &DcsField{it.Left}, Get(Cmp, py.Lower(it.Cmp), "equal"), rt.DcValue(it.Right),
				false, App(it))
			x.B.P().Set("представление", E("Представление", it.Presentation))
			out = append(out, Us(x, it, nil))
		}
		return out
	}
	var lst []Value
	if f != nil {
		lst = items(f.Items)
	}
	obj := rt.Pobj("filter", []NV{{"Элементы", rt.Plist("filter", lst, false, false)},
		{"ДоступныеПоляОтбора", rt.Avail("dcavailfields", vm == nil)}}, false)
	return Us(obj, f, vm)
}

// DcPart – _dc_part: порядок или выбор: элементы порядка не разобраны (коллекция неполная), выбора – из варианта
// (dcs selItems: поля, папки, авто; неизвестный вид элемента – коллекция неполная); пользовательская настройка самой
// коллекции – да; настройки её элементов – скрытое «\x00inner».
func (rt *Rt) DcPart(kind string, s *Setting, vm Value) *Coll {
	var items []*DcItem
	if kind == "dcselection" && s != nil {
		items = s.SelItems
	}
	known := items != nil && selKnown(items)
	var els []Value
	if known {
		for _, x := range items {
			els = append(els, rt.dcSel(x))
		}
	}
	obj := Us(rt.Pobj(kind, []NV{{"Элементы", rt.Plist(kind+"item", els, s != nil && !known, false)}}, false), s, vm)
	if s != nil && s.Inner != 0 {
		obj.B.P().Set("\x00inner", H(true))
	}
	return obj
}

func selKnown(items []*DcItem) bool {
	for _, x := range items {
		if x.Type == "?" || (x.Type == "folder" && !selKnown(x.Items)) {
			return false
		}
	}
	return true
}

// dcSel – _dc_sel: элемент выбора варианта → ВыбранноеПолеКомпоновкиДанных, папка, авто; место в XML – скрытое
// «\x00at» (компоновка переносит Использование, которое поставил код, обратно в настройки варианта).
func (rt *Rt) dcSel(x *DcItem) *Coll {
	var o *Coll
	switch x.Type {
	case "auto":
		o = rt.Pobj("dcselauto", []NV{{"Использование", x.Use}}, false)
	case "folder":
		sub := make([]Value, 0, len(x.Items))
		for _, y := range x.Items {
			sub = append(sub, rt.dcSel(y))
		}
		o = rt.Pobj("dcselfolder", []NV{{"Поле", &DcsField{x.Path}}, {"Заголовок", x.Title}, {"Использование", x.Use},
			{"Элементы", rt.Plist("dcselectionitem", sub, false, false)}, {"Расположение", U}}, false)
	default:
		o = rt.Pobj("dcselfield", []NV{{"Поле", &DcsField{x.Path}}, {"Заголовок", x.Title}, {"Использование", x.Use},
			{"РежимОтображения", U}}, false)
	}
	o.B.P().Set("\x00at", H(int64(x.At)))
	return o
}

// dcGfield – _dc_gfield: поле группировки варианта → ПолеГруппировкиКомпоновкиДанных или авто; место в XML –
// «\x00at».
func (rt *Rt) dcGfield(g *DcItem) *Coll {
	var o *Coll
	if g.Type == "auto" {
		o = rt.Pobj("dcgroupauto", []NV{{"Использование", g.Use}}, false)
	} else {
		o = rt.Pobj("dcgroupfield", []NV{{"Поле", &DcsField{g.Path}}, {"Использование", g.Use},
			{"ТипГруппировки", &SysVal{"типгруппировкикомпоновкиданных", Get(GroupTypes, g.Group, "элементы")}},
			{"ТипДополнения", U}, {"НачалоПериода", U}, {"КонецПериода", U}}, false)
	}
	o.B.P().Set("\x00at", H(int64(g.At)))
	return o
}

// DcCa – _dc_ca: условное оформление: элементы с пользовательскими настройками; их поля, отбор, оформление не
// разобраны.
func (rt *Rt) DcCa(s *Setting, vm Value) *Coll {
	var items []Value
	if s != nil {
		for _, it := range s.Items {
			ci := rt.CaItem(false)
			for _, ps := range [][2]string{{"поля", "элементы"}, {"отбор", "элементы"}} {
				PropC(PropC(ci, ps[0], nil), ps[1], nil).B.Partial = 1
			}
			UnknownKeys(PropC(ci, "оформление", nil).B)
			ci.B.P().Set("представление", E("Представление", it.Presentation))
			items = append(items, Us(ci, it, nil))
		}
	}
	return Us(rt.Pobj("ca", []NV{{"Элементы", rt.Plist("caitem", items, false, false)}}, false), s, vm)
}

// DcParams – _dc_params: ПараметрыДанных или ПараметрыВывода: значения параметров, доступные параметры.
func (rt *Rt) DcParams(kind string, items []*Setting, bound bool) *Coll {
	ps := make([]Value, 0, len(items))
	for _, p := range items {
		ps = append(ps, Us(rt.ParamValue(p.Name, rt.DcValue(p.Value), p.Use, false), p, nil))
	}
	ak := "dcavailoutparams"
	if kind == "dataparams" {
		ak = "dcavailparams"
	}
	return rt.Pobj(kind, []NV{{"Элементы", rt.Plist("param", ps, false, false)}, {"ДоступныеПараметры", rt.Avail(ak, bound)}},
		false)
}

// DcItems – _dc_items: коллекция элементов структуры: свойства пользовательской настройки коллекции, элементы –
// «\x00items».
func (rt *Rt) DcItems(kind string, items []Value, s *Setting, vm Value) *Coll {
	if s != nil && s.ID == "" {
		s = nil
	}
	obj := Us(rt.Pobj(kind[2:], nil, false), s, vm)
	obj.B.P().Set("\x00items", H(rt.Plist("struct", items, false, false)))
	return obj
}

// DcItem – _dc_item: элемент структуры из схемы (dcs._struct) → группировка, таблица, диаграмма, вложенный объект,
// группировка таблицы или диаграммы: свои части настроек, вложенные элементы, строки и колонки, серии и точки.
func (rt *Rt) DcItem(s *Setting, vm Value) *Coll {
	kind := Get(StructKinds, s.Type, "dcgroup")
	props := []NV{{"Использование", s.Use}, {"Имя", s.Name}}
	if kind == "dcgroup" || kind == "dctgroup" || kind == "dccgroup" {
		// поля группировки: у группировки из схемы – из варианта (dcs groupItems; неизвестный вид поля – коллекция
		// неполная), у созданной кодом – что он добавит
		gi := []*DcItem{}
		if vm == nil {
			gi = s.GroupItems
		}
		known := gi != nil
		for _, g := range gi {
			known = known && g.Type != "?"
		}
		var els []Value
		if known {
			for _, g := range gi {
				els = append(els, rt.dcGfield(g))
			}
		}
		props = append(props, NV{"ПоляГруппировки", rt.Pobj("dcgroupfields",
			[]NV{{"Элементы", rt.Plist("dcgroupfield", els, !known, false)}}, false)})
	}
	common := []NV{{"Выбор", rt.DcPart("dcselection", s.Selection, vm)}, {"УсловноеОформление", rt.DcCa(s.CA, vm)},
		{"ПараметрыВывода", rt.DcParams("outparams", s.Output, vm == nil)}}
	sub := func(xs []*Setting) []Value {
		out := make([]Value, 0, len(xs))
		for _, x := range xs {
			out = append(out, rt.DcItem(x, vm))
		}
		return out
	}
	if of, ok := ItemsOf.Get(kind); ok {
		props = append(props, NV{"Отбор", rt.DcFilter(s.Filter, vm)}, NV{"Порядок", rt.DcPart("dcorder", s.Order, vm)})
		props = append(props, common...)
		props = append(props, NV{"Структура", rt.DcItems("p:"+of, sub(s.Items), s.ItemsUS, vm)})
	} else if kind == "dctable" || kind == "dcchart" {
		props = append(props, common...)
		if kind == "dctable" {
			props = append(props, NV{"Строки", rt.DcItems("p:dctitems", sub(s.Rows), s.RowsUS, vm)})
			props = append(props, NV{"Колонки", rt.DcItems("p:dctitems", sub(s.Columns), s.ColumnsUS, vm)})
		} else {
			props = append(props, NV{"Серии", rt.DcItems("p:dccitems", sub(s.Series), s.SeriesUS, vm)})
			props = append(props, NV{"Точки", rt.DcItems("p:dccitems", sub(s.Points), s.PointsUS, vm)})
		}
	} else { // вложенный объект: его настройки не разобраны
		props = append(props, NV{"Настройки", rt.Empty("?")}, NV{"ИдентификаторОбъекта", U})
	}
	o := Us(rt.Pobj(kind, props, false), s, vm)
	if s.Kind == "struct" { // из варианта (dcs structOf): место в XML; у созданного кодом его нет
		o.B.P().Set("\x00at", H(int64(s.At)))
	}
	return o
}

// DcSettings – _dc_settings: настройки варианта (dcs.parse_settings) → НастройкиКомпоновкиДанных, связанные со
// схемой; nil – новые пустые настройки, созданные кодом.
func (rt *Rt) DcSettings(parsed *Setting) *Coll {
	var vm Value
	p := parsed
	if parsed == nil {
		vm = U
		p = &Setting{}
	}
	structure := func() []Value {
		out := make([]Value, 0, len(p.Structure))
		for _, s := range p.Structure {
			out = append(out, rt.DcItem(s, vm))
		}
		return out
	}
	obj := rt.Pobj("dcsettings", []NV{
		{"ПараметрыДанных", rt.DcParams("dataparams", p.Params, vm == nil)}, {"Отбор", rt.DcFilter(p.Filter, vm)},
		{"Порядок", rt.DcPart("dcorder", p.Order, vm)}, {"Выбор", rt.DcPart("dcselection", p.Selection, vm)},
		{"УсловноеОформление", rt.DcCa(p.CA, vm)},
		{"ПараметрыВывода", rt.DcParams("outparams", p.Output, vm == nil)},
		{"Структура", rt.DcItems("p:dcitems", structure(), p.ItemsUS, vm)},
		{"ДополнительныеСвойства", rt.Empty("struct")}}, false)
	if p.Extra != 0 { // неразобранная пользовательская настройка вне частей настроек (dcs: extra)
		obj.B.P().Set("\x00extra", H(true))
	}
	return obj
}

// NewStructItem – _new_struct_item: новый элемент коллекции структуры, созданный кодом (Добавить): пустые части,
// режим неизвестен.
func (rt *Rt) NewStructItem(kind string) *Coll {
	t := ""
	for k, v := range StructKinds.All() {
		if v == kind {
			t = k
			break
		}
	}
	if t == "" {
		py.Throw("StopIteration", "")
	}
	return rt.DcItem(&Setting{Type: t, Use: true}, U)
}

// DcUsers – _dc_users: ПользовательскиеНастройкиКомпоновкиДанных.
func (rt *Rt) DcUsers(items []Value, partial bool) *Coll {
	return rt.Pobj("usersettings", []NV{{"Элементы", rt.Plist("usersetting", items, partial, false)},
		{"ДополнительныеСвойства", rt.Empty("struct")}}, false)
}

// DcxSchema – _dcx_schema: Новый СхемаКомпоновкиДанных (пример мастера): коллекции, которые наполняет код, и новые
// настройки по умолчанию; компоновка – по объектам (Engine.dc_code_schema).
func (rt *Rt) DcxSchema() *Coll {
	o := rt.Pobj("dcschema", []NV{{"ИсточникиДанных", rt.Plist("dcxsrc", nil, false, false)},
		{"НаборыДанных", rt.Plist("dcxset", nil, false, false)},
		{"СвязиНаборовДанных", rt.Plist("dcxlink", nil, false, false)},
		{"ВычисляемыеПоля", rt.Plist("dcxcalc", nil, false, false)},
		{"ПоляИтога", rt.Plist("dcxtotal", nil, false, false)}, {"Параметры", rt.Plist("dcxparam", nil, false, false)},
		{"НастройкиПоУмолчанию", rt.DcSettings(nil)}, {"ВариантыНастроек", rt.Plist("dcvariant", nil, false, false)}}, false)
	o.B.P().Set("\x00code", H(true))
	return o
}

// DcxNew – _dcx_new: элемент коллекции схемы или настроек, который добавил код (Добавить([Тип])), → объект или nil
// – вид не известен.
func (rt *Rt) DcxNew(elem, t string) *Coll {
	pl := func(e string) *Coll { return rt.Plist(e, nil, false, false) }
	unk := func() *Coll { return rt.Empty("?") }
	switch elem {
	case "dcxsrc":
		return rt.Pobj("dcxsrc", []NV{{"Имя", ""}, {"ТипИсточникаДанных", ""}, {"СтрокаСоединения", ""}}, false)
	case "dcxset":
		kind := ""
		for k, v := range DcxSetTypes.All() {
			if v == t {
				kind = k
				break
			}
		}
		if kind == "" {
			return nil
		}
		o := rt.Pobj("dcxset", []NV{{"Имя", ""}, {"ИсточникДанных", ""}, {"Поля", pl("dcxfield")}, {"Запрос", ""},
			{"ИмяОбъекта", ""}, {"АвтоЗаполнениеДоступныхПолей", true}, {"Элементы", pl("dcxset")}}, false)
		o.B.P().Set("\x00setkind", H(kind))
		return o
	case "dcxfield":
		kinds := dictS("поленабораданныхсхемыкомпоновкиданных", "field",
			"папкаполейнабораданныхсхемыкомпоновкиданных", "folder",
			"вложенныйнаборданныхсхемыкомпоновкиданных", "nested")
		fk, ok := kinds.Get(t)
		if !ok {
			return nil
		}
		o := rt.Pobj("dcxfield", []NV{{"Поле", ""}, {"ПутьКДанным", ""}, {"Заголовок", ""}, {"ТипЗначения", &TypeDesc{}},
			{"ВыраженияУпорядочивания", pl("dcxorderexpr")}, {"ВыражениеПредставления", ""},
			{"ОграничениеИспользования", unk()}, {"ОграничениеИспользованияРеквизитов", unk()},
			{"Роль", unk()}, {"Оформление", unk()}, {"ПараметрыРедактирования", unk()}}, false)
		o.B.P().Set("\x00fkind", H(fk))
		return o
	case "dcxorderexpr":
		return rt.Pobj("dcxorderexpr", []NV{{"Выражение", ""}, {"ТипУпорядочивания", U}, {"Автоупорядочивание", false}},
			false)
	case "dcxcalc":
		return rt.Pobj("dcxcalc", []NV{{"ПутьКДанным", ""}, {"Выражение", ""}, {"Заголовок", ""},
			{"ТипЗначения", &TypeDesc{}}, {"ОграничениеИспользования", unk()},
			{"ВыраженияУпорядочивания", pl("dcxorderexpr")}, {"Оформление", unk()}}, false)
	case "dcxtotal":
		return rt.Pobj("dcxtotal", []NV{{"ПутьКДанным", ""}, {"Выражение", ""}, {"Группировки", rt.Empty("array")}}, false)
	case "dcxparam":
		return rt.Pobj("dcxparam", []NV{{"Имя", ""}, {"Заголовок", ""}, {"ТипЗначения", &TypeDesc{}}, {"Значение", nil},
			{"ОграничениеИспользования", false}, {"Использование", U}, {"Выражение", ""},
			{"ВключатьВДоступныеПоля", true}, {"ДоступенСписокЗначений", false},
			{"ЗапрещатьНезаполненныеЗначения", false}, {"ДоступныеЗначения", unk()}}, false)
	case "dcxlink":
		return rt.Pobj("dcxlink", []NV{{"НаборДанныхИсточник", ""}, {"НаборДанныхПриемник", ""},
			{"ВыражениеИсточник", ""}, {"ВыражениеПриемник", ""}, {"Параметр", ""}, {"НачальноеВыражение", ""},
			{"УсловиеСвязи", ""}, {"ОбязательнаяСвязь", false}, {"СписокПараметров", false}}, false)
	case "dcgroupfield":
		if t == "автополегруппировкикомпоновкиданных" {
			return rt.Pobj("dcgroupauto", []NV{{"Использование", true}}, false)
		}
		if t == "полегруппировкикомпоновкиданных" || t == "" {
			return rt.Pobj("dcgroupfield", []NV{{"Поле", &DcsField{""}}, {"Использование", true}, {"ТипГруппировки", U},
				{"ТипДополнения", U}, {"НачалоПериода", U}, {"КонецПериода", U}}, false)
		}
		return nil
	case "dcselectionitem":
		switch t {
		case "автовыбранноеполекомпоновкиданных":
			return rt.Pobj("dcselauto", []NV{{"Использование", true}}, false)
		case "группавыбранныхполейкомпоновкиданных":
			return rt.Pobj("dcselfolder", []NV{{"Поле", &DcsField{""}}, {"Заголовок", ""}, {"Использование", true},
				{"Элементы", pl("dcselectionitem")}, {"Расположение", U}}, false)
		case "выбранноеполекомпоновкиданных":
			return rt.Pobj("dcselfield", []NV{{"Поле", &DcsField{""}}, {"Заголовок", ""}, {"Использование", true},
				{"РежимОтображения", U}}, false)
		}
		return nil
	case "dcorderitem":
		switch t {
		case "автоэлементпорядкакомпоновкиданных":
			return rt.Pobj("dcorderauto", []NV{{"Использование", true}}, false)
		case "элементпорядкакомпоновкиданных":
			return rt.Pobj("dcorderfield", []NV{{"Поле", &DcsField{""}}, {"ТипУпорядочивания", U}, {"Использование", true},
				{"РежимОтображения", U}}, false)
		}
		return nil
	}
	return nil
}

// QsSchema – _qs_schema: Новый СхемаЗапроса (пример мастера): пакет запросов известен после УстановитьТекстЗапроса.
func (rt *Rt) QsSchema() *Coll {
	return rt.Pobj("qschema", []NV{{"ПакетЗапросов", rt.Plist("qsq", nil, true, false)}}, false)
}

// QsDcs – что _qs_stmt берёт у разбора запросов (реализует dcs.Qs).
type QsDcs interface {
	// Qmask – dcs._qmask: текст запроса с замаскированными строками и комментариями.
	Qmask(text string) string
	// Select – dcs.select(statements(text)[0]) у пакета из одного запроса выбора (не уничтожения); nil – иначе или
	// разбор упал (RecursionError, re.error, IndexError, ValueError, KeyError).
	Select(text string) *QQuery
	// SelectBlock – текст блока {ВЫБРАТЬ ...} первой части (между фигурными скобками); false – блока нет.
	SelectBlock(text string) (string, bool)
	// ExtFields – dcs.ext_fields: псевдоним → выражение, порядок блока.
	ExtFields(text string) *py.Dict[string, string]
	// QsHead – dcs.qs_head: таблица для помещения (строка; "" – без ПОМЕСТИТЬ) и РАЗРЕШЕННЫЕ.
	QsHead(text string) (into Value, allowed Value)
}

var (
	qsDrop  = pyre.MustCompile(`\s*(?:УНИЧТОЖИТЬ|DROP)\b`, pyre.I)
	qsUnion = pyre.MustCompile(`\b(?:ОБЪЕДИНИТЬ|UNION)\b`, pyre.I)
)

// QsStmt – _qs_stmt: запрос пакета СхемыЗапроса: выбора – колонки, поля компоновки, операторы (части объединения):
// выбираемые поля, источники, отборы компоновки; таблица для помещения и выбор разрешённых; уничтожения – только
// текст. Добавленное кодом помечено «\x00new» – его дописывает ПолучитьТекстЗапроса.
func (rt *Rt) QsStmt(q QsDcs, text string) *Coll {
	if qsDrop.Match(q.Qmask(text)) != nil {
		o := rt.Pobj("qsdrop", nil, false)
		o.B.P().Set("\x00text", H(text))
		return o
	}
	sel := q.Select(text)
	var n int
	if sel != nil {
		n = len(sel.Parts)
	} else {
		n = 1 + len(qsUnion.FindAll(q.Qmask(text)))
	}
	var ops []Value
	for i := range n {
		var part *QPart
		if sel != nil {
			part = sel.Parts[i]
		}
		var exprs *Coll
		if part != nil {
			es := make([]Value, len(part.Cols))
			for k := range part.Cols {
				es[k] = rt.Pobj("qsexpr", []NV{{"\x00orig", int64(k)}}, false)
			}
			exprs = rt.Plist("qsexpr", es, false, false)
		} else {
			exprs = rt.Plist("qsexpr", nil, true, false)
		}
		srcs := []Value{}
		if part != nil {
			for _, x := range part.From {
				var src *Coll
				if x.Kind == "meta" && len(x.Params) == 0 && !x.Meta.Args {
					full := Get(RuKinds, x.Meta.Kind, x.Meta.Kind) + "." + x.Meta.Name
					if x.Meta.Sub != "" {
						full += "." + x.Meta.Sub
					}
					src = rt.Pobj("qstable", []NV{{"ИмяТаблицы", full}, {"Псевдоним", x.Alias},
						{"Параметры", rt.Plist("qsparam", nil, false, false)}}, false)
				} else if x.Kind == "temp" {
					src = rt.Pobj("qstemp", []NV{{"ИмяТаблицы", x.Name}, {"Псевдоним", x.Alias},
						{"ДоступныеПоля", rt.Plist("qsfield", nil, true, false)}}, false)
				}
				if src == nil {
					srcs = nil
					break
				}
				srcs = append(srcs, rt.Pobj("qssrc", []NV{{"Источник", src}}, false))
			}
		}
		op := rt.Pobj("qsop", []NV{{"ВыраженияОтбораКомпоновкиДанных", rt.Plist("qsdcw", nil, false, false)},
			{"ВыбираемыеПоля", exprs}, {"Источники", rt.Plist("qssrc", srcs, srcs == nil, false)},
			{"Отбор", rt.Plist("qsexpr", nil, true, false)}}, false)
		op.B.P().Set("\x00i", H(int64(i)))
		ops = append(ops, op)
	}
	var first *QPart
	if sel != nil {
		first = sel.Parts[0]
	}
	alias := func(c Tuple) string {
		if c[0] != "col" {
			return ""
		}
		if s, ok := c[1].(string); ok {
			return s
		}
		if e, ok := c[2].(Tuple); ok && len(e) > 0 && e[0] == "path" {
			p := e[1].(Tuple)
			return p[len(p)-1].(string)
		}
		return ""
	}
	var cs []Value
	star := first == nil
	if first != nil {
		for _, c := range first.Cols {
			cs = append(cs, rt.Pobj("qscol", []NV{{"Псевдоним", alias(c)}}, false))
			star = star || c[0] == "star"
		}
	}
	cols := rt.Plist("qscol", cs, star, false)
	var old []Value
	if blk, ok := q.SelectBlock(text); ok {
		for al, x := range q.ExtFields("{" + blk + "}").All() {
			old = append(old, rt.Pobj("qsdcf", []NV{{"Выражение", x}, {"Псевдоним", al}, {"ИспользоватьРеквизиты", false}},
				false))
		}
	}
	for _, e := range old {
		e.(*Coll).B.P().Set("\x00old", H(true))
	}
	into, allowed := q.QsHead(text)
	o := rt.Pobj("qsq", []NV{{"ПоляВыбораКомпоновкиДанных", rt.Plist("qsdcf", old, false, false)},
		{"Операторы", rt.Plist("qsop", ops, false, false)}, {"Колонки", cols}, {"ТаблицаДляПомещения", into},
		{"ВыбиратьРазрешенные", allowed}}, false)
	o.B.P().Set("\x00text", H(text))
	o.B.P().Set("\x00head", H(Tuple{into, allowed})) // как в тексте: другое ставит ПолучитьТекстЗапроса (qs_text)
	return o
}

// SchemaBase – разобранный макет схемы (dcs.Schema), который правит код; реализует *dcs.Schema.
type SchemaBase interface {
	FieldTitle(path string) string
	FieldTypes(path string) []string
	FindField(path string) *SchemaField
	// SchemaVariants – variants: варианты настроек по порядку схемы.
	SchemaVariants() []*DcVariant
	// SchemaAppearance – appearance: оформление полей {путь в нижнем регистре: {параметр: значение}}.
	SchemaAppearance() *py.Dict[string, *py.Dict[string, string]]
}

// DcVariant – вариант настроек схемы (элемент dcs.Schema.variants): имя, представление, элемент dcsset:settings.
type DcVariant struct {
	Name, Title string
	Settings    *etree.Element
}

// SchemaField – поле схемы (find_field): путь, заголовок, типы, доступные значения (nil – None).
type SchemaField struct {
	Path, Title string
	Types       []string
	Avail       []AvailValue
}

// CodeField – вычисляемое поле или поле набора схемы, которую собрал код (Engine.dc_code_schema).
type CodeField struct {
	Path, Title string
	TD          Value
}

// CodeSchema – _CodeSchema: схема компоновки, которую собрал код (Новый СхемаКомпоновкиДанных) или схема из макета,
// которую код правит (Base), в частях dcs.Schema – для компоновки в коллекцию значений: наборы, связи, параметры
// (значение – как задал код), вычисляемые поля и поля наборов (тип – ОписаниеТипов), ресурсы. Наборы, связи,
// параметры и ресурсы – как их собирает rt (dcs_values), base их не читает.
type CodeSchema struct {
	Name                string
	Sets, Links, Params Value
	Calc, Fields        *py.Dict[string, *CodeField]
	Totals              Value
	Base                SchemaBase
	VariantsV           []*DcVariant
	AppearanceV         *py.Dict[string, *py.Dict[string, string]]
}

// NewCodeSchema – _CodeSchema(name, sets, links, params, calc, fields, totals, base).
func NewCodeSchema(name string, sets, links, params Value, calc, fields *py.Dict[string, *CodeField], totals Value,
	base SchemaBase) *CodeSchema {
	s := &CodeSchema{Name: name, Sets: sets, Links: links, Params: params, Calc: calc, Fields: fields, Totals: totals,
		Base: base}
	if base != nil {
		s.VariantsV, s.AppearanceV = base.SchemaVariants(), base.SchemaAppearance()
	} else {
		s.AppearanceV = py.NewDict[string, *py.Dict[string, string]]()
	}
	return s
}

// FieldTitle – заголовок поля: своё поле, иначе – макета, иначе – из имени.
func (s *CodeSchema) FieldTitle(path string) string {
	key := py.Lower(path)
	f, _ := s.Fields.Get(key)
	if f == nil {
		f, _ = s.Calc.Get(key)
	}
	if (f == nil || f.Title == "") && s.Base != nil {
		return s.Base.FieldTitle(path)
	}
	if f != nil && f.Title != "" {
		return f.Title
	}
	return source.Humanize(path)
}

// FieldTypes – типы поля: у макета, у собранной кодом – нет.
func (s *CodeSchema) FieldTypes(path string) []string {
	if s.Base != nil {
		return s.Base.FieldTypes(path)
	}
	return []string{}
}

// FindField – поле схемы: макета, иначе своё поле набора.
func (s *CodeSchema) FindField(path string) *SchemaField {
	if s.Base != nil {
		if got := s.Base.FindField(path); got != nil {
			return got
		}
	}
	f, _ := s.Fields.Get(py.Lower(path))
	if f == nil {
		return nil
	}
	t := f.Title
	if t == "" {
		t = source.Humanize(f.Path)
	}
	return &SchemaField{Path: f.Path, Title: t, Types: []string{}}
}

// Composer – _composer: КомпоновщикНастроекКомпоновкиДанных: настройки, пользовательские и фиксированные.
func (rt *Rt) Composer(settings, users *Coll) *Coll {
	var s, u Value = settings, users
	if settings == nil {
		s = rt.DcSettings(nil)
	}
	if users == nil {
		u = rt.DcUsers(nil, false)
	}
	return rt.Pobj("composer", []NV{{"Настройки", s}, {"ПользовательскиеНастройки", u},
		{"ФиксированныеНастройки", rt.DcSettings(nil)}}, false)
}

var (
	dynlistStr   = pyre.MustCompile(`"(?:[^"]|"")*"`, 0)
	dynlistParam = pyre.MustCompile(`&([^\W\d]\w*)`, 0)
)

// Dynlist – _dynlist: реквизит формы «Динамический список» (a – реквизит с List) при создании формы: компоновщик
// настроек – настройки списка из Form.xml (отбор, порядок, оформление), фиксированные – пустые; параметры данных –
// параметры текста запроса, не используются, пока код их не задал; текст запроса, основная таблица («Документ.Имя»),
// произвольный запрос. Отбор, Порядок, УсловноеОформление и Параметры списка – те же объекты, что у настроек
// компоновщика, как у платформы. parsed – dcs.parse_settings настроек списка (nil – их нет). Строки читает
// Engine.dynlist_rows.
func (rt *Rt) Dynlist(a *FormAttr, parsed *Setting) *Coll {
	l := a.List
	if l == nil {
		l = &FormList{}
	}
	if parsed == nil {
		parsed = &Setting{Params: []*Setting{}}
	}
	have := map[string]bool{}
	for _, p := range parsed.Params {
		have[py.Lower(p.Name)] = true
	}
	q := ""
	if l.Manual {
		q = dynlistStr.Sub(`""`, qcComment.Sub(" ", l.Query, 0), 0)
	}
	for _, n := range dynlistParam.FindAll(q) {
		if k := py.Lower(n); !have[k] {
			have[k] = true
			parsed.Params = append(parsed.Params, &Setting{Name: n})
		}
	}
	comp := rt.Composer(rt.DcSettings(parsed), nil)
	st := Prop(comp, "настройки", nil, nil)
	kind, name, _ := strings.Cut(l.Table, ".")
	table := ""
	if name != "" {
		table = Get(RuKinds, kind, kind) + "." + name
	}
	text := ""
	if l.Manual {
		text = l.Query
	}
	return rt.Pobj("dynlist", []NV{{"КомпоновщикНастроек", comp}, {"Отбор", Prop(st, "отбор", nil, nil)},
		{"Порядок", Prop(st, "порядок", nil, nil)}, {"УсловноеОформление", Prop(st, "условноеоформление", nil, nil)},
		{"Параметры", Prop(st, "параметрыданных", nil, nil)}, {"ТекстЗапроса", text}, {"ОсновнаяТаблица", table},
		{"ПроизвольныйЗапрос", l.Manual}, {"ДинамическоеСчитываниеДанных", l.Dynamic}}, false)
}
