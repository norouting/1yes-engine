// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
package base

import (
	"github.com/1yes-pro/engine/internal/py"
)

// ---------- табличный документ из макетов ----------
// Объекты – только в режиме примерных данных. ТабличныйДокумент – «p:mxl»: источник (макет, область макета или новый
// документ) и операции (Ops) – неизменяемая цепочка в теле: путь, который выводит, получает новое звено, общее
// начало остаётся общим. Пути разошлись – более длинная ветка. Раскладка и отрисовка – engine/core/mxl.py.

// Ops – звено цепочки операций табличного документа: Prev, Op, N – длина цепочки, H – высота документа после
// операции, W – ширина, Top – верхняя строка последней выведенной области (nil – None), Forks – сколько раз пути кода
// расходились.
type Ops struct {
	Prev  *Ops
	Op    Value
	N     int
	H, W  Value
	Top   Value
	Forks int
}

// NewOps – Ops(prev, op, h, w, top, forks).
func NewOps(prev *Ops, op Value, h, w, top Value, forks int) *Ops {
	o := &Ops{Prev: prev, Op: op, H: h, W: w, Top: top, Forks: forks}
	if prev != nil {
		o.N = prev.N + 1
	}
	return o
}

// Add – новое звено.
func (o *Ops) Add(op, h, w, top Value) *Ops { return NewOps(o, op, h, w, top, o.Forks) }

// Items – операции цепочки по порядку.
func (o *Ops) Items() []Value {
	var out []Value
	for p := o; p != nil && p.Op != nil; p = p.Prev {
		out = append(out, p.Op)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// EmptyOps – пустая цепочка.
var EmptyOps = NewOps(nil, nil, int64(0), int64(0), nil, 0)

// OpsJoin – _ops_join: слияние цепочек двух путей: одна – начало другой – более длинная; разошлись – более длинная
// (при равной – первая) с отметкой расхождения.
func OpsJoin(x, y *Ops) *Ops {
	a, b := x, y
	if x.N < y.N {
		a, b = y, x
	}
	p := a
	for p.N > b.N {
		p = p.Prev
	}
	if p == b {
		return a
	}
	return NewOps(a.Prev, a.Op, a.H, a.W, a.Top, max(a.Forks, b.Forks)+1)
}

// NV – пара (Имя, значение) свойств объекта платформы.
type NV struct {
	N string
	V Value
}

// MxlProps – свойства нового ТабличногоДокумента (_MXL_PROPS).
var MxlProps = []NV{{"АвтоМасштаб", false}, {"ОриентацияСтраницы", U}, {"ИмяПараметровПечати", ""},
	{"КлючПараметровПечати", ""}, {"ТолькоПросмотр", false}, {"Защита", false}, {"ОтображатьСетку", true},
	{"ОтображатьЗаголовки", true}, {"КоличествоЭкземпляров", int64(1)}, {"ПолеСлева", U}, {"ПолеСправа", U},
	{"ПолеСверху", U}, {"ПолеСнизу", U}, {"МасштабПечати", U}, {"ЭкземпляровНаСтранице", U},
	{"ФиксацияСверху", int64(0)}, {"ФиксацияСлева", int64(0)}, {"ОтображатьГруппировки", true}, {"Вывод", U},
	{"ИтогиСнизу", true}, {"ИтогиСправа", true}, {"ЯзыкПоУмолчанию", U}, {"Язык", U}}

// Template – макет табличного документа (mxl.Template). Ждёт mxl: тип макета реализует этот признак.
type Template interface{ IsMxlTemplate() }

// MxlDoc – _mxl_doc: новый ТабличныйДокумент: src – макет (Template), область макета (Tuple{"area", макет,
// область}) или nil (новый пустой); params – имена параметров области.
func (rt *Rt) MxlDoc(src Value, params []string) *Coll {
	c := rt.Pobj("mxl", MxlProps, false)
	d := c.B.P()
	d.Set("\x00src", H(src))
	d.Set("\x00ops", H(EmptyOps))
	ps := make([]NV, len(params))
	for i, n := range params {
		ps[i] = NV{n, nil}
	}
	d.Set("параметры", E("Параметры", rt.Pobj("mxlparams", ps, false)))
	d.Set("области", E("Области", rt.NewColl("p:mxlareas", PropsOf("\x00doc", H(c)), 0, false)))
	return c
}

// MxlArea – _mxl_area: ОбластьЯчеекТабличногоДокумента: документ и прямоугольник (Tuple r0, c0, r1, c1 с 0, колонки
// nil – строки целиком); rect nil – область не вычислена.
func (rt *Rt) MxlArea(doc, rect Value, name string) *Coll {
	return rt.NewColl("p:mxlarea", PropsOf("\x00doc", H(doc), "\x00rect", H(rect), "\x00name", H(name)), 0, false)
}

// TplOf – _tpl_of: (макет, область | nil) документа: макет целиком – область nil; область макета – её область; новый
// документ – (nil, nil).
func TplOf(doc Value, st *State) (Value, Value) {
	src := Prop(doc, "\x00src", nil, st)
	if _, ok := src.(Template); ok {
		return src, nil
	}
	if t, ok := src.(Tuple); ok && len(t) > 0 && Eq(t[0], "area") {
		return t[1], t[2]
	}
	return nil, nil
}

// CaParamText – _ca_param_text: параметр оформления для отчёта: «скрыто», «текст «<авто>»», «цвет текста ...».
func CaParamText(p string, v Value) string {
	name := Get(CaParamNames, p, p)
	b, isBool := v.(bool)
	switch {
	case p == "видимость":
		if isBool {
			if b {
				return "видимо"
			}
			return "скрыто"
		}
		return "видимость ?"
	case p == "доступность" && isBool:
		if b {
			return "доступно"
		}
		return "недоступно"
	case p == "толькопросмотр" && isBool:
		if b {
			return "только просмотр"
		}
		return "редактируется"
	case p == "отметканезаполненного" && isBool:
		if b {
			return name
		}
		return "без отметки незаполненного"
	case p == "отображать" && v == false:
		return "значение не показано"
	}
	switch x := v.(type) {
	case string:
		if x != "" {
			return name + " «" + x + "»"
		}
		return "пустой " + name
	case *DcsField:
		return name + " из «" + x.Path + "»"
	case *Opaque:
		if x.Text != "" {
			return name + " " + x.Text
		}
	}
	return name
}

// Pobj – _pobj: объект платформы: props – [(Имя, значение)], хранятся как свойства структуры.
func (rt *Rt) Pobj(kind string, props []NV, g bool) *Coll {
	d := NewProps()
	d.Grow(len(props))
	for _, p := range props {
		d.Set(rt.LowerKey(p.N), E(p.N, p.V))
	}
	return rt.NewColl("p:"+kind, d, 0, g)
}

// Readonly – _readonly: свойство key (рус., в нижнем регистре) объекта платформы вида kind – только для чтения.
func Readonly(kind, key string) bool {
	s, _ := Preadonly.Get(kind)
	return s[key]
}

// Plist – _plist: коллекция элементов «p:list:<elem>».
func (rt *Rt) Plist(elem string, items []Value, partial bool, g bool) *Coll {
	return rt.NewColl("p:list:"+elem, &List{append([]Value(nil), items...)}, Bool8(partial), g)
}

// Prop – _prop: свойство объекта платформы (структуры) в пути st; без пути – у общего или только что созданного
// объекта; не объект или нет свойства – def.
func Prop(c Value, key string, def Value, st *State) Value {
	cc, ok := c.(*Coll)
	if !ok {
		return def
	}
	if p := Bd(cc, st).P(); p != nil {
		if e, ok := p.Get(key); ok {
			return e.V
		}
	}
	return def
}

// PropC – Prop, который должен быть коллекцией (свойство-объект, созданное вместе с объектом).
func PropC(c Value, key string, st *State) *Coll {
	x, _ := Prop(c, key, U, st).(*Coll)
	return x
}

// CaItem – _ca_item: элемент условного оформления.
func (rt *Rt) CaItem(g bool) *Coll {
	return rt.Pobj("caitem", []NV{
		{"Поля", rt.Pobj("cafields", []NV{{"Элементы", rt.Plist("cafield", nil, false, g)}}, g)},
		{"Отбор", rt.Pobj("filter", []NV{{"Элементы", rt.Plist("filter", nil, false, g)}}, g)},
		{"Оформление", rt.Pobj("appearance", nil, g)}, {"Использование", true},
		{"Представление", ""}, {"ИдентификаторПользовательскойНастройки", ""},
		{"ПредставлениеПользовательскойНастройки", ""}, {"РежимОтображения", U}}, g)
}

// CaField – _ca_field: оформляемое поле.
func (rt *Rt) CaField(path string, use bool, g bool) *Coll {
	return rt.Pobj("cafield", []NV{{"Поле", &DcsField{path}}, {"Использование", use}}, g)
}

// FilterItem – _filter_item: элемент отбора; Применение у нового – Элементы (XML конфигураций его не пишет).
func (rt *Rt) FilterItem(use bool, left Value, cmp string, right Value, g bool, app string) *Coll {
	return rt.Pobj("filteritem", []NV{{"ЛевоеЗначение", left}, {"ВидСравнения", &SysVal{"видсравнения", cmp}},
		{"ПравоеЗначение", right}, {"Использование", use}, {"Представление", ""},
		{"РежимОтображения", U}, {"ИдентификаторПользовательскойНастройки", ""},
		{"ПредставлениеПользовательскойНастройки", ""},
		{"Применение", &SysVal{"типпримененияотбора", app}}}, g)
}

// FilterGroup – _filter_group: группа элементов отбора.
func (rt *Rt) FilterGroup(use bool, kind string, g bool, app string) *Coll {
	return rt.Pobj("filtergroup", []NV{{"ТипГруппы", &SysVal{"типгруппы", kind}},
		{"Элементы", rt.Plist("filter", nil, false, g)},
		{"Использование", use}, {"Представление", ""}, {"РежимОтображения", U},
		{"ИдентификаторПользовательскойНастройки", ""},
		{"ПредставлениеПользовательскойНастройки", ""},
		{"Применение", &SysVal{"типпримененияотбора", app}}}, g)
}

// ParamValue – _param_value: ЗначениеПараметраНастроекКомпоновкиДанных: вложенных значений нет.
func (rt *Rt) ParamValue(name string, value Value, use bool, g bool) *Coll {
	return rt.Pobj("param", []NV{{"Параметр", name}, {"Значение", value}, {"Использование", use},
		{"ЗначенияВложенныхПараметров", rt.Plist("param", nil, false, g)}}, g)
}

// Share – _share: объект и всё, что в нём создано вместе с ним, – общие для путей: общим телом становится тело
// пути st.
func Share(c Value, st *State) Value {
	x, ok := c.(*Coll)
	if !ok || x.G {
		return c
	}
	if st != nil {
		x.B = st.R(x)
	}
	if x.B.sd { // общее тело меняют на месте все пути – словарь свой
		x.B.ownD()
	}
	x.G = true
	switch d := x.B.D.(type) {
	case *List:
		for _, e := range d.V {
			Share(e, st)
		}
	case *Props:
		for _, e := range d.Values() {
			Share(e.V, st)
		}
	case *VMap:
		for _, e := range d.Values() {
			Share(e, st)
		}
	}
	return c
}

// VlItem – _vl_item: элемент списка значений.
func (rt *Rt) VlItem(value Value, pres Value) *Coll {
	return rt.Pobj("vlitem", []NV{{"Значение", value}, {"Представление", pres}, {"Пометка", false}}, false)
}

// ParamValueU – _param_value с использованием любого значения: у общего оформления в неизвестной ветке
// Использование – неизвестно (U).
func (rt *Rt) ParamValueU(name string, value, use Value, g bool) *Coll {
	return rt.Pobj("param", []NV{{"Параметр", name}, {"Значение", value}, {"Использование", use},
		{"ЗначенияВложенныхПараметров", rt.Plist("param", nil, false, g)}}, g)
}

// SetParamU – _set_param с использованием любого значения (Истина | U): УстановитьЗначениеПараметра общего оформления
// в неизвестной ветке.
func (rt *Rt) SetParamU(b *Body, name string, value, use Value) {
	key := py.Lower(name)
	key = Get(Aparam, key, key)
	b.P().Set(key, E(name, rt.ParamValueU(name, value, use, b.H.G)))
}

// SetParam – _set_param: ОформлениеКомпоновкиДанных.УстановитьЗначениеПараметра в тело оформления b: имя – рус. или
// англ., значение используется.
func (rt *Rt) SetParam(b *Body, name string, value Value, use bool) {
	key := py.Lower(name)
	key = Get(Aparam, key, key)
	b.P().Set(key, E(name, rt.ParamValue(name, value, use, b.H.G)))
}
