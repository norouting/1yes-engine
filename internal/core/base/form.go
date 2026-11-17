// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
package base

import (
	"math/big"
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
)

// ---------- форма ----------

// metaTypes – meta._types; IndexError (тег без пространства имён) – исключение, как в Python.
func metaTypes(el *etree.Element) []string {
	ts, err := meta.Types(el)
	if err != nil {
		panic(err)
	}
	return ts
}

// metaQuals – meta._quals; ValueError (int() на «²») – исключение, как в Python.
func metaQuals(el *etree.Element) meta.Quals {
	q, err := meta.QualsOf(el)
	if err != nil {
		panic(err)
	}
	return q
}

// PlainKV – свойство структуры или колонка строки для другого прогона: имя и значение.
type PlainKV struct {
	Name string
	V    Value
}

// PlainArray – массив другого прогона ({"\x00array": ..., "\x00partial": ...}).
type PlainArray struct {
	Items   []Value
	Partial int8
}

// PlainStruct – структура другого прогона ({"\x00struct": [(имя, значение)], "\x00partial": ...}).
type PlainStruct struct {
	Items   []PlainKV
	Partial int8
}

// PlainCol – колонка таблицы значений другого прогона: имя, тип (nil – не ОписаниеТипов), заголовок.
type PlainCol struct {
	Name  string
	TD    *TypeDesc
	Title string
}

// PlainRows – строки таблицы или дерева другого прогона.
type PlainRows struct {
	Rows    []PlainRow
	Partial int8
}

// PlainRow – строка: колонки (ключ в нижнем регистре → имя и значение), подчинённые строки дерева (nil – нет).
type PlainRow struct {
	V    *py.Dict[string, PlainKV]
	Kids *PlainRows
}

// PlainVT – таблица или дерево значений другого прогона ({"\x00vt": {"cols", "tree", "fdt", "rows", "partial"}}).
type PlainVT struct {
	Cols      []PlainCol
	Tree, Fdt bool
	PlainRows
}

// PlainOut – _plain_out: значение для другого прогона в том же процессе (параметры и результат закрытия вложенной
// формы, временное хранилище сеанса): простые – как есть, структура и массив – по элементам, таблица и дерево
// значений – колонками и строками, как их копирует платформа; остальное – неизвестно.
func PlainOut(v Value, st *State) Value {
	switch x := v.(type) {
	case nil, bool, int64, *big.Int, TInt, float64, TFloat, string, *Ref, *SysVal, *Date, *TypeV, *Uid, *TypeDesc:
		return v
	case *Coll:
		if x.Kind == "array" || x.Kind == "farray" {
			b := Bd(x, st)
			out := &PlainArray{Partial: b.Partial}
			for _, y := range b.L().V {
				out.Items = append(out.Items, PlainOut(y, st))
			}
			return out
		}
		if x.Kind == "struct" || x.Kind == "fstruct" {
			b := Bd(x, st)
			out := &PlainStruct{Partial: b.Partial}
			for _, e := range b.P().Values() {
				if !e.Implicit {
					out.Items = append(out.Items, PlainKV{e.Name, PlainOut(e.V, st)})
				}
			}
			return out
		}
		if x.Kind == "p:vt" && Bd(x, st).P().Has("\x00rows") {
			var cols []PlainCol
			for _, c := range Bd(Prop(x, "колонки", U, st).(*Coll), st).L().V {
				n, ok := Prop(c, "имя", nil, st).(string)
				if !ok {
					continue
				}
				td, _ := Prop(c, "типзначения", nil, st).(*TypeDesc)
				title, _ := Prop(c, "заголовок", "", st).(string)
				cols = append(cols, PlainCol{n, td, title})
			}
			tree := InTree(x, st)
			var rows func(cont *Coll) PlainRows
			rows = func(cont *Coll) PlainRows {
				rb := Bd(VtRows(cont, st), st)
				out := PlainRows{Partial: rb.Partial}
				for _, r := range rb.L().V {
					d := Bd(r.(*Coll), st).P()
					row := PlainRow{V: py.NewDict[string, PlainKV]()}
					for k, e := range d.All() {
						if !strings.HasPrefix(k, "\x00") && !e.Implicit {
							row.V.Set(k, PlainKV{e.Name, PlainOut(e.V, st)})
						}
					}
					if tree != nil {
						if kids, ok := d.Get("\x00kids"); ok {
							kr := rows(kids.V.(*Coll))
							row.Kids = &kr
						}
					}
					out.Rows = append(out.Rows, row)
				}
				return out
			}
			out := &PlainVT{Cols: cols, Tree: tree != nil, Fdt: FormTree(x, st)}
			out.PlainRows = rows(x)
			return out
		}
	}
	return U
}

// Wire – _wire: значение для страницы мастера (JSON): простое – как есть, ссылка – {"ref", "t", "n"}, дата –
// {"date"}; остальное и неизвестное – {"u": true}.
func Wire(v Value) any {
	switch x := v.(type) {
	case nil, bool, int64, *big.Int, float64, string:
		return v
	case TInt:
		return x.V
	case TFloat:
		return x.V
	case *Ref:
		return canon.O("ref", x.Kind, "t", x.Type, "n", x.Name)
	case *Date:
		return canon.O("date", x.S)
	}
	return canon.O("u", true)
}

// Unwire – _unwire: значение со страницы мастера (Wire) – значение прогона.
func Unwire(x any) Value {
	o, ok := x.(canon.Obj)
	if !ok {
		return x
	}
	str := func(k string) string {
		v, _ := o.Get(k)
		switch x := v.(type) {
		case nil:
			return ""
		case bool, string:
			if x == false || x == "" {
				return ""
			}
		case canon.Obj:
			if len(x) == 0 {
				return ""
			}
		case []any:
			if len(x) == 0 {
				return ""
			}
		default:
			if IsNumber(v) && IsZero(v) {
				return ""
			}
		}
		return canon.PyStr(v)
	}
	if v, ok := o.Get("ref"); ok {
		return &Ref{Kind: canon.PyStr(v), Type: str("t"), Name: str("n")}
	}
	if v, ok := o.Get("date"); ok {
		return &Date{canon.PyStr(v)}
	}
	return U
}

// PlainIn – _plain_in: значение из другого прогона (PlainOut) – значение этого прогона.
func (rt *Rt) PlainIn(p Value) Value {
	switch x := p.(type) {
	case *PlainStruct:
		d := NewProps()
		for _, e := range x.Items {
			d.Set(py.Lower(e.Name), E(e.Name, rt.PlainIn(e.V)))
		}
		return rt.NewColl("struct", d, x.Partial, false)
	case *PlainArray:
		l := make([]Value, 0, len(x.Items))
		for _, y := range x.Items {
			l = append(l, rt.PlainIn(y))
		}
		return rt.NewColl("array", &List{l}, x.Partial, false)
	case *PlainVT:
		cols := make([]Value, 0, len(x.Cols))
		for _, c := range x.Cols {
			cols = append(cols, rt.VtCol(c.Name, c.TD, c.Title))
		}
		var vt *Coll
		if x.Tree {
			vt = rt.Vtree(cols)
		} else {
			vt = rt.Vt(cols)
		}
		if x.Fdt {
			vt.B.P().Set("\x00fdt", H(true))
		}
		var fill func(cont *Coll, part *PlainRows)
		fill = func(cont *Coll, part *PlainRows) {
			e, _ := cont.B.P().Get("\x00rows")
			lst := e.V.(*Coll)
			for _, r := range part.Rows {
				row := rt.NewColl("p:vtrow", PropsOf("\x00vt", H(cont)), 0, false)
				for k, c := range r.V.All() {
					row.B.P().Set(k, E(c.Name, rt.PlainIn(c.V)))
				}
				lst.B.L().Append(row)
				if r.Kids != nil {
					cl, _ := cont.B.P().Get("колонки")
					tr, ok := vt.B.P().Get("\x00tree")
					if !ok {
						py.Throw("KeyError", py.ReprStr("\x00tree"))
					}
					kids := rt.NewColl("p:vt", PropsOf("колонки", cl, "\x00rows", H(rt.Plist("vtrow", nil, false, false)),
						"\x00tree", tr, "\x00parent", H(row)), 0, false)
					row.B.P().Set("\x00kids", H(kids))
					fill(kids, r.Kids)
				}
			}
			lst.B.Partial = part.Partial
		}
		fill(vt, &x.PlainRows)
		return vt
	}
	return p
}

// EditorParts – части формы-редактора записей набора (editor_parts): реквизит-дерево, колонка-ссылка, таблица с
// перетаскиванием, таблица-палитра и её обработчик выбора.
type EditorParts struct {
	Tree, Ref, View, Palette, PalItem, Pick string
}

// EditorPartsOf – editor_parts: форма – редактор записей набора setObj («Вид.Объект»): реквизит-дерево, у которого
// колонка – ссылка на записи набора, таблица формы с перетаскиванием (Drag) и таблица-палитра (Selection, из неё
// начинают перетаскивание) над другим реквизитом-деревом; nil – форма не редактор набора (по Form.xml).
func EditorPartsOf(form *FormModel, setObj string) *EditorParts {
	kind, name, _ := strings.Cut(setObj, ".")
	xmlRef := ""
	if t, ok := KindByName.Get(py.Lower(kind)); ok && t != "" {
		xmlRef = py.Lower("cfg:" + t + "Ref." + name)
	}
	trees := map[string]bool{}
	for k, a := range form.Attrs.All() {
		if len(a.Types) == 1 && a.Types[0] == "v8:ValueTree" {
			trees[k] = true
		}
	}
	keys := make([]string, 0, len(trees))
	for k := range trees {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	tree, ref := "", ""
	for _, k := range keys {
		a, _ := form.Attrs.Get(k)
		col := ""
		for _, c := range a.Cols {
			if slices.ContainsFunc(c.Types, func(x string) bool { return py.Lower(x) == xmlRef }) {
				col = c.Name
				break
			}
		}
		if col != "" {
			tree, ref = k, py.Lower(col)
			break
		}
	}
	// table – путь реквизита-дерева таблицы с событием ev; "" – не такая таблица (False Python)
	table := func(it *FormItem, ev string) string {
		path := py.Lower(Get(it.XML, "DataPath", ""))
		if it.Tag == "Table" && it.Events.Has(ev) && trees[path] {
			return path
		}
		return ""
	}
	view := ""
	for k, it := range form.Items.All() {
		if table(it, "Drag") != "" {
			view = k
			break
		}
	}
	vtree := ""
	if view != "" {
		it, _ := form.Items.Get(view)
		vtree = table(it, "Drag")
	}
	pal := ""
	for k, it := range form.Items.All() {
		if p := table(it, "Selection"); p != "" && Get(it.XML, "EnableStartDrag", "") == "true" && p != tree &&
			p != vtree {
			pal = k
			break
		}
	}
	if tree == "" || view == "" || pal == "" {
		return nil
	}
	pi, _ := form.Items.Get(pal)
	pick, _ := pi.Events.Get("Selection")
	return &EditorParts{Tree: tree, Ref: ref, View: view, Palette: table(pi, "Selection"), PalItem: pal, Pick: pick}
}

// AttrType – типы и квалификаторы реквизита ({**_quals(a), "types": _types(a)} Python) – то, что правит fix
// (meta.defined_type_fixer).
type AttrType struct {
	Types []string
	meta.Quals
}

// FormCol – колонка реквизита формы: имя, типы (после fix), заголовок.
type FormCol struct {
	Name  string
	Types []string
	Title string
}

// FormAttr – реквизит формы из Form.xml (FormModel.attrs).
type FormAttr struct {
	AttrType
	Name           string
	Main, Required bool
	Title          string
	Cols           []FormCol
	// List – настройки реквизита «Динамический список» (Settings xsi:type="DynamicList"); nil – не список
	List *FormList
}

// FormList – настройки динамического списка из Form.xml: произвольный запрос, его текст, основная таблица,
// динамическое считывание, настройки списка (ListSettings – как настройки компоновки; nil – нет).
type FormList struct {
	Manual, Dynamic bool
	Query, Table    string
	Settings        *etree.Element
	// UseAlways – поля «Использовать всегда» реквизита (только Go: ext_dynlist.go – они есть в Данные строки всегда)
	UseAlways []string
}

// Choice – значение списка выбора поля из Form.xml и представление.
type Choice struct {
	V    Value
	Pres string
}

// FormItem – элемент формы (FormModel.items): вид, родитель ("" – форма), дети, Visible/Enabled/ReadOnly/Title,
// простые свойства Form.xml, список выбора (nil – нет), события, картинки.
type FormItem struct {
	Name, Tag                  string
	Parent                     string
	Kids                       []string
	Visible, Enabled, ReadOnly bool
	Title, Pages               string
	Collapsed                  bool
	// XML – простые свойства Form.xml (тег → текст): их читает и меняет код (XmlProps)
	XML *py.Dict[string, string]
	// Choices – список выбора поля: (значение, представление); nil – списка нет
	Choices []Choice
	// HasChoices – ChoiceList есть (Choices может быть пуст)
	HasChoices bool
	// Events – имя события (Selection, Drag, OnChange ...) → обработчик формы конфигурации или «вместо» расширения
	Events *py.Dict[string, string]
	// Around – «перед» и «после» расширений: событие → ([«перед»], [«после»]); только у событий, где они есть
	Around       *py.Dict[string, [2][]string]
	Pic, RowsPic string
	// связи параметров выбора и параметры выбора поля (Engine.choice_bind)
	meta.Choice
}

// EventH – обработчик события формы: вид вызова (callType расширения: Before, After, Override; "" – основной).
type EventH struct{ CallType, Handler string }

// NoName – имя, которого нет (get("name") без атрибута – None Python): ключом словаря событий такое имя тоже
// бывает. В XML символа NUL нет – с настоящим именем не спутать.
const NoName = "\x00"

// FormModel – что исполнению нужно из Form.xml: элементы (вид, родитель, дети, Visible/Enabled/ReadOnly/Title),
// реквизиты и параметры формы с типами, обработчики событий; у формы из расширения – ещё события основной формы.
type FormModel struct {
	Items *py.Dict[string, *FormItem]
	// ExtKnown – (только Go, base.Ext) имена элементов (в нижнем регистре), которые объявляет форма правки, а Form.xml
	// графа – нет: метаданные ветки прогон не применяет, обращение к ним – не «Поле объекта не обнаружено»
	ExtKnown   map[string]bool
	Roots      []string // элементы верхнего уровня формы по порядку (родитель – форма)
	Attrs      *py.Dict[string, *FormAttr]
	Params     *py.Dict[string, []string]
	Events     *py.Dict[string, []EventH]
	BaseEvents *py.Dict[string, []EventH] // nil – None
	Title      string
	CA         []CaXmlItem
	Main       string
	MainKind   string // list, object или ""
	// форма отчёта (основной реквизит – отчёт): тип формы (основная, настройка, вариант) и группа, в которой
	// платформа сама создаёт элементы пользовательских настроек (ГруппаПользовательскихНастроек)
	Report        bool
	ReportType    string
	SettingsGroup string
	// Commands – команды формы: имя → процедура действия (кнопку нажимает Engine.press): своя или «вместо»
	// расширения
	Commands *py.Dict[string, string]
	// CommandAround – «перед» и «после» расширений у действия команды: имя → ([«перед»], [«после»])
	CommandAround *py.Dict[string, [2][]string]
	// CommandPics – картинки команд (по картинке – смысл команды у кнопки: «StdPicture.MoveUp» – выше)
	CommandPics *py.Dict[string, string]
	// ExtCommandNames – (только Go, Ext) имена команд, как в описании формы: имя в нижнем регистре → имя
	// (параметр «Команда» нажатия – rt/ext_press_cmd.go)
	ExtCommandNames *py.Dict[string, string]
	// MoreCols – дополнительные колонки коллекций реквизита («Объект.ТабличнаяЧасть» – флажок отметки строки): у
	// данных формы они есть в каждой строке, как колонки табличной части; путь в нижнем регистре → колонки
	MoreCols *py.Dict[string, []FormCol]
}

// fromXML – ET.fromstring(xml.encode("utf-8")): ошибка разбора – исключение ParseError.
func fromXML(xml string) *etree.Element {
	root, err := etree.FromText(xml)
	if err != nil {
		if e, ok := err.(*py.Exc); ok {
			panic(e)
		}
		panic(&py.Exc{Type: "ParseError", Msg: err.Error()})
	}
	return root
}

// localTag – el.tag.split("}")[1]: тег без пространства имён – IndexError.
func localTag(tag string) string {
	_, l, ok := strings.Cut(tag, "}")
	if !ok {
		py.Throw("IndexError", "list index out of range")
	}
	l, _, _ = strings.Cut(l, "}")
	return l
}

// attrName – el.get("name") Python: нет атрибута – NoName.
func attrName(el *etree.Element) string {
	if v, ok := el.Get("name"); ok {
		return v
	}
	return NoName
}

func findTextStrip(el *etree.Element, path string) string {
	t, _ := el.FindText(path)
	return py.Strip(t)
}

// NewFormModel – FormModel(xml, base_xml, fix): fix – раскрытие определяемых типов (meta.defined_type_fixer;
// nil – как есть). Значения списков выбора и условного оформления – объекты прогона rt.
func (rt *Rt) NewFormModel(xml, baseXML string, fix func(*AttrType)) *FormModel {
	if fix == nil {
		fix = func(*AttrType) {}
	}
	root := fromXML(xml)
	f := &FormModel{Items: py.NewDict[string, *FormItem]()}
	if acb := root.Find(F + "AutoCommandBar"); acb != nil {
		f.add(rt, acb, "", true)
	}
	f.Roots = []string{}
	if ci := root.Find(F + "ChildItems"); ci != nil {
		for _, c := range ci.Children {
			if n, ok := c.Get("name"); ok && n != "" {
				f.Roots = append(f.Roots, py.Lower(n))
			}
			f.add(rt, c, "", true)
		}
	}
	// квалификаторы типа – формат, в котором поле показывает значение (у определяемого типа – его квалификаторы)
	f.Attrs = py.NewDict[string, *FormAttr]()
	for _, a := range root.FindAll(F + "Attributes/" + F + "Attribute") {
		name, ok := a.Get("name")
		if !ok || name == "" {
			continue
		}
		q := metaQuals(a)
		at := AttrType{Types: metaTypes(a), Quals: q}
		fix(&at)
		mainT, _ := a.FindText(F + "MainAttribute")
		fc, _ := a.FindText(F + "FillCheck")
		fa := &FormAttr{AttrType: at, Name: name, Main: mainT == "true", Required: fc == "ShowError",
			Title: meta.Content(a.Find(F + "Title")), Cols: []FormCol{}}
		for _, c := range a.FindAll(F + "Columns/" + F + "Column") {
			cn, ok := c.Get("name")
			if !ok || cn == "" {
				continue
			}
			ct := AttrType{Types: metaTypes(c)}
			fix(&ct)
			fa.Cols = append(fa.Cols, FormCol{cn, ct.Types, meta.Content(c.Find(F + "Title"))})
		}
		f.Attrs.Set(py.Lower(name), fa)
	}
	// настройки реквизита «Динамический список»: произвольный запрос, его текст, основная таблица, настройки списка
	for _, a := range root.FindAll(F + "Attributes/" + F + "Attribute") {
		name, _ := a.Get("name")
		s := a.Find(F + "Settings")
		if name == "" || s == nil {
			continue
		}
		if t, _ := s.Get(Xsi); !strings.HasSuffix(t, "DynamicList") {
			continue
		}
		mq, _ := s.FindText(F + "ManualQuery")
		qt, _ := s.FindText(F + "QueryText")
		dd, _ := s.FindText(F + "DynamicDataRead")
		fa, _ := f.Attrs.Get(py.Lower(name))
		fa.List = &FormList{Manual: mq == "true", Query: qt, Table: findTextStrip(s, F+"MainTable"),
			Dynamic: dd == "true", Settings: s.Find(F + "ListSettings")}
		for _, u := range a.FindAll(F + "UseAlways/" + F + "Field") {
			if _, f, ok := strings.Cut(py.Strip(u.Text), "."); ok { // «Список.Поле»
				fa.List.UseAlways = append(fa.List.UseAlways, f)
			}
		}
	}
	f.MoreCols = py.NewDict[string, []FormCol]()
	for _, a := range root.FindAll(F + "Attributes/" + F + "Attribute") {
		for _, x := range a.FindAll(F + "Columns/" + F + "AdditionalColumns") {
			t, _ := x.Get("table")
			k := py.Lower(t)
			cols, ok := f.MoreCols.Get(k)
			if !ok {
				cols = []FormCol{}
			}
			for _, c := range x.FindAll(F + "Column") {
				cn, ok := c.Get("name")
				if !ok || cn == "" {
					continue
				}
				ct := AttrType{Types: metaTypes(c)}
				fix(&ct)
				cols = append(cols, FormCol{cn, ct.Types, meta.Content(c.Find(F + "Title"))})
			}
			f.MoreCols.Set(k, cols)
		}
	}
	f.Params = py.NewDict[string, []string]()
	for _, p := range root.FindAll(F + "Parameters/" + F + "Parameter") {
		if name, ok := p.Get("name"); ok && name != "" {
			pt := AttrType{Types: metaTypes(p)}
			fix(&pt)
			f.Params.Set(py.Lower(name), pt.Types)
		}
	}
	f.Events = events(root)
	if baseXML != "" {
		f.BaseEvents = events(fromXML(baseXML))
	}
	f.Title = meta.Content(root.Find(F + "Title"))
	f.CA = rt.CaXml(root)
	var main *FormAttr
	for _, a := range f.Attrs.Values() {
		if a.Main {
			main = a
			break
		}
	}
	t := ""
	if main != nil {
		if len(main.Types) > 0 {
			t = main.Types[0]
		}
		f.Main = py.Lower(main.Name)
	}
	switch {
	case strings.Contains(t, "DynamicList"):
		f.MainKind = "list"
	case strings.Contains(t, "Object.") || strings.Contains(t, "RecordManager."):
		f.MainKind = "object"
	}
	f.Report = strings.HasPrefix(t, "cfg:ReportObject.")
	rft, _ := root.FindText(F + "ReportFormType")
	f.ReportType = Get(dictS("Settings", "настройка", "Variant", "вариант"), rft, "основная")
	f.SettingsGroup = py.Lower(findTextStrip(root, F+"CustomSettingsFolder"))
	f.Commands = py.NewDict[string, string]()
	f.CommandAround = py.NewDict[string, [2][]string]()
	f.CommandPics = py.NewDict[string, string]()
	cmds := root.FindAll(F + "Commands/" + F + "Command")
	for _, c := range cmds {
		n, _ := c.Get("name")
		if n == "" {
			continue
		}
		var pairs []EventH
		for _, a := range c.FindAll(F + "Action") {
			if h := py.Strip(a.Text); h != "" {
				ct, _ := a.Get("callType")
				pairs = append(pairs, EventH{ct, h})
			}
		}
		main, before, after := handlerChain(pairs)
		f.Commands.Set(py.Lower(n), main)
		if Ext {
			if f.ExtCommandNames == nil {
				f.ExtCommandNames = py.NewDict[string, string]()
			}
			f.ExtCommandNames.Set(py.Lower(n), n)
		}
		if len(before) > 0 || len(after) > 0 {
			f.CommandAround.Set(py.Lower(n), [2][]string{before, after})
		}
	}
	for _, c := range cmds {
		if n, ok := c.Get("name"); ok && n != "" {
			f.CommandPics.Set(py.Lower(n), findTextStrip(c, F+"Picture/{*}Ref"))
		}
	}
	return f
}

func (f *FormModel) add(rt *Rt, el *etree.Element, parent string, kid bool) {
	name, _ := el.Get("name")
	key := py.Lower(name)
	if key != "" {
		vis, hasVis := el.FindText(F + "Visible")
		en, hasEn := el.FindText(F + "Enabled")
		ro, _ := el.FindText(F + "ReadOnly")
		col, _ := el.FindText(F + "Collapsed")
		pages, _ := el.FindText(F + "PagesRepresentation")
		it := &FormItem{Name: name, Tag: localTag(el.Tag), Parent: parent, Kids: []string{},
			Visible: !(hasVis && vis == "false"), Enabled: !(hasEn && en == "false"), ReadOnly: ro == "true",
			Title: meta.Content(el.Find(F + "Title")), Pages: pages, Collapsed: col == "true",
			XML: py.NewDict[string, string]()}
		for _, c := range el.Children {
			if len(c.Children) == 0 && c.Text != "" && py.Strip(c.Text) != "" {
				it.XML.Set(localTag(c.Tag), py.Strip(c.Text))
			}
		}
		if el.Find(F+"ChoiceList") != nil {
			it.HasChoices = true
			it.Choices = []Choice{}
			for _, i := range el.FindAll(F + "ChoiceList/{*}Item") {
				v := rt.XmlValue(i.Find("{*}Value/{*}Value"))
				p := meta.Content(i.Find("{*}Value/{*}Presentation"))
				if p == "" {
					p = meta.Content(i.Find("{*}Presentation"))
				}
				it.Choices = append(it.Choices, Choice{v, p})
			}
		}
		it.Events, it.Around = itemEvents(el)
		it.Pic = findTextStrip(el, F+"Picture/{*}Ref")
		it.RowsPic = findTextStrip(el, F+"RowsPicture/{*}Ref")
		it.Choice = meta.ChoiceParamsOf(el)
		f.Items.Set(key, it)
		if parent != "" && kid {
			p, ok := f.Items.Get(parent)
			if !ok {
				py.Throw("KeyError", py.ReprStr(parent))
			}
			p.Kids = append(p.Kids, key)
		}
	}
	up := key
	if up == "" {
		up = parent
	}
	for _, sub := range []string{"ContextMenu", "ExtendedTooltip", "AutoCommandBar", "SearchStringAddition",
		"ViewStatusAddition", "SearchControlAddition"} {
		if s := el.Find(F + sub); s != nil {
			f.add(rt, s, up, false)
		}
	}
	if kids := el.Find(F + "ChildItems"); kids != nil {
		for _, c := range kids.Children {
			f.add(rt, c, up, true)
		}
	}
}

// handlerChain – _chain: [(callType, процедура)] одного события или действия → (основная, [«перед»], [«после»]):
// основная – «вместо» расширения, иначе своя (без callType); «перед» и «после» – в порядке расширений.
func handlerChain(pairs []EventH) (main string, before, after []string) {
	before, after = []string{}, []string{}
	for _, p := range pairs {
		if p.CallType == "Override" {
			main = p.Handler
			break
		}
	}
	if main == "" {
		for _, p := range pairs {
			if p.CallType == "" {
				main = p.Handler
				break
			}
		}
	}
	for _, p := range pairs {
		switch p.CallType {
		case "Before":
			before = append(before, p.Handler)
		case "After":
			after = append(after, p.Handler)
		}
	}
	return main, before, after
}

// itemEvents – _item_events: события элемента Form.xml → (событие → основной обработчик; событие → ([«перед»],
// [«после»])): обработчики расширений (callType) у заимствованного элемента платформа зовёт вокруг основного; around
// – только у событий, где они есть.
func itemEvents(el *etree.Element) (*py.Dict[string, string], *py.Dict[string, [2][]string]) {
	pairs := py.NewDict[string, []EventH]()
	for _, e := range el.FindAll(F + "Events/" + F + "Event") {
		if n, ok := e.Get("name"); ok && n != "" && py.Strip(e.Text) != "" {
			ct, _ := e.Get("callType")
			hs, _ := pairs.Get(n)
			pairs.Set(n, append(hs, EventH{ct, py.Strip(e.Text)}))
		}
	}
	events, around := py.NewDict[string, string](), py.NewDict[string, [2][]string]()
	for n, ps := range pairs.All() {
		main, before, after := handlerChain(ps)
		if main != "" {
			events.Set(n, main)
		}
		if len(before) > 0 || len(after) > 0 {
			around.Set(n, [2][]string{before, after})
		}
	}
	return events, around
}

// Handlers – процедуры события по порядку: расширения «перед», основной обработчик (или «вместо»), «после».
// Соглашение сборки поставщика (не механизм платформы): в поставляемой конфигурации событие формы привязано к
// Подключаемый_<Обработчик>Локализация, если такая процедура есть в модуле формы (procs – есть ли процедура по
// ключу), – она вызывает базовый обработчик и дополняет его.
func (f *FormModel) Handlers(event string, procs func(key string) bool) []string {
	ext, _ := f.Events.Get(event)
	src := ext
	if f.BaseEvents != nil {
		src, _ = f.BaseEvents.Get(event)
	}
	var main, over, before, after []string
	for _, e := range src {
		if e.CallType == "" {
			h := e.Handler
			if procs != nil && procs("подключаемый_"+py.Lower(h)+"локализация") {
				h = "Подключаемый_" + h + "Локализация"
			}
			main = append(main, h)
		}
	}
	for _, e := range ext {
		switch e.CallType {
		case "Override":
			over = append(over, e.Handler)
		case "Before":
			before = append(before, e.Handler)
		case "After":
			after = append(after, e.Handler)
		}
	}
	if len(over) > 0 {
		main = over
	}
	out := append(append(append([]string{}, before...), main...), after...)
	return out
}

// events – _events: события формы: имя (NoName – без имени) → [(вид вызова, обработчик)].
func events(root *etree.Element) *py.Dict[string, []EventH] {
	out := py.NewDict[string, []EventH]()
	for _, ev := range root.FindAll(F + "Events/" + F + "Event") {
		if ev.Text == "" {
			continue
		}
		ct, _ := ev.Get("callType")
		n := attrName(ev)
		l, _ := out.Get(n)
		out.Set(n, append(l, EventH{ct, py.Strip(ev.Text)}))
	}
	return out
}
