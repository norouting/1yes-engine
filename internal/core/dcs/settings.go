// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/dcs.py
package dcs

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
)

// ---------- настройки варианта: пользовательские настройки формы отчёта ----------

// Setting – настройка из ParseSettings (словарь Python): base.Setting. Какие поля есть у вида – см. ParseSettings.
type Setting = base.Setting

// DcItem – элемент выбора или поле группировки (base.DcItem).
type DcItem = base.DcItem

// view – _view: режим отображения настройки: quick (viewMode нет – значение по умолчанию, или QuickAccess), auto
// (Auto), normal, inaccessible. Быстрый доступ и Авто – панель формы отчёта (быстрые настройки).
func view(el *etree.Element, tag string) string {
	switch v := py.Lower(TextS(el, tag)); v {
	case "normal", "inaccessible", "auto":
		return v
	}
	return "quick"
}

// baseOf – _base: kind, id, view, pres, use.
func baseOf(el *etree.Element, kind string) *Setting {
	use, _ := Text(el, "use")
	return &Setting{Kind: kind, ID: TextS(el, "userSettingID"), View: view(el, "viewMode"),
		Pres: Local(Kid(el, "userSettingPresentation")), Use: use != "false"}
}

// collUS – _coll_us: пользовательская настройка коллекции структуры (<prefix>UserSettingID: items, rows, columns,
// series, points) – режим и представление, даже без идентификатора (свойства коллекции).
func collUS(el *etree.Element, prefix string) *Setting {
	return &Setting{Kind: "items", ID: TextS(el, prefix+"UserSettingID"), Use: true,
		Pres: Local(Kid(el, prefix+"UserSettingPresentation")), View: view(el, prefix+"ViewMode")}
}

var usTags = map[string]bool{"userSettingID": true, "itemsUserSettingID": true, "rowsUserSettingID": true,
	"columnsUserSettingID": true, "seriesUserSettingID": true, "pointsUserSettingID": true}

var ownSkip = []string{"filter", "order", "selection", "conditionalAppearance", "outputParameters"}

// usCount – _us_count: число пользовательских настроек (идентификаторов) в поддереве el без прямых потомков с
// тегами skip.
func usCount(el *etree.Element, skip ...string) int {
	n := 0
	if el == nil {
		return 0
	}
	for _, c := range el.Children {
		name := Ln(c)
		if contains(skip, name) {
			continue
		}
		if usTags[name] && py.Strip(c.Text) != "" {
			n++
		}
		n += usCount(c)
	}
	return n
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// ids – _ids: число разобранных пользовательских настроек: сама настройка и её элементы (отбор, условное оформление).
func ids(s *Setting) int {
	n := 0
	if s.ID != "" {
		n = 1
	}
	for _, i := range s.Items {
		if i.Kind == "fitem" || i.Kind == "fgroup" || i.Kind == "caitem" {
			n += ids(i)
		}
	}
	return n
}

// parts – _parts: свои части настроек (у настроек варианта и элемента структуры): отбор с элементами, порядок и
// выбор (настройка коллекции), условное оформление (элементы с пользовательскими настройками), параметры вывода.
func parts(el *etree.Element, schema *Schema, out *Setting) {
	for _, kt := range [][2]string{{"filter", "filter"}, {"order", "order"}, {"selection", "selection"},
		{"ca", "conditionalAppearance"}} {
		key, tag := kt[0], kt[1]
		x := Kid(el, tag)
		if x == nil {
			continue
		}
		c := baseOf(x, key)
		switch key {
		case "filter":
			c.Items = filterItems(x, schema)
		case "ca":
			c.Items = []*Setting{}
			for _, i := range Kids(x, "item") {
				it := baseOf(i, "caitem")
				it.Presentation = Local(Kid(i, "presentation"))
				c.Items = append(c.Items, it)
			}
		default: // у элементов порядка и выбора бывают свои пользовательские настройки – не разбираются
			for y := range x.Iter("") {
				if y != x && TextS(y, "userSettingID") != "" {
					c.Inner++
				}
			}
			if key == "selection" {
				c.SelItems = selItems(x)
			}
		}
		if key == "filter" || key == "ca" {
			c.Extra = usCount(x) - ids(c)
		}
		switch key {
		case "filter":
			out.Filter = c
		case "order":
			out.Order = c
		case "selection":
			out.Selection = c
		case "ca":
			out.CA = c
		}
	}
	op := Kid(el, "outputParameters")
	out.Output = []*Setting{}
	for _, i := range Kids(op, "item") {
		o := baseOf(i, "outparam")
		o.Name = TextS(i, "parameter")
		o.Value = Kid(i, "value")
		o.Extra = usCount(i) - b2i(TextS(i, "userSettingID") != "")
		out.Output = append(out.Output, o)
	}
}

// selItems – _sel_items: элементы выбора (дети item выбора или папки) → Type auto | field | folder | ?, Use, At –
// номер среди item, у поля и папки Path, Title, у папки Items – для объектов выбора компоновщика (formcode dcItem).
func selItems(el *etree.Element) []*base.DcItem {
	out := []*base.DcItem{}
	for i, it := range Kids(el, "item") {
		t := map[string]string{"SelectedItemAuto": "auto", "SelectedItemField": "field",
			"SelectedItemFolder": "folder"}[lastSplit(xsiType(it), ":")]
		if t == "" {
			t = "?"
		}
		use, _ := Text(it, "use")
		x := &base.DcItem{Type: t, Use: use != "false", At: i}
		if t == "field" || t == "folder" {
			x.Path, x.Title = TextS(it, "field"), Local(Kid(it, "lwsTitle"))
		}
		if t == "folder" {
			x.Items = selItems(it)
		}
		out = append(out, x)
	}
	return out
}

// groupItems – _group_items: поля группировки (groupItems) → Type auto | field | ?, Use, At, у поля Path, Group –
// Items, Hierarchy, HierarchyOnly; groupItems нет – пусто.
func groupItems(el *etree.Element) []*base.DcItem {
	out := []*base.DcItem{}
	if el == nil {
		return out
	}
	for i, it := range Kids(el, "item") {
		t := map[string]string{"GroupItemAuto": "auto", "GroupItemField": "field"}[lastSplit(xsiType(it), ":")]
		if t == "" {
			t = "?"
		}
		use, _ := Text(it, "use")
		x := &base.DcItem{Type: t, Use: use != "false", At: i}
		if t == "field" {
			x.Path, x.Group = TextS(it, "field"), TextS(it, "groupType")
			if x.Group == "" {
				x.Group = "Items"
			}
		}
		out = append(out, x)
	}
	return out
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ParseSettings – parse_settings: настройки варианта (dcsset:settings) → настройки для модели компоновщика
// (formcode): Kind "settings"; Params – параметры данных, Filter (с Items), Order, Selection, CA, Output, Structure –
// элементы структуры, ItemsUS – настройка коллекции структуры, Extra; у каждой настройки – Kind, ID (userSettingID или
// ""), View, Pres, Use. schema nil – None.
func ParseSettings(settings *etree.Element, schema *Schema) *Setting {
	out := &Setting{Kind: "settings", Params: []*Setting{}}
	dp := Kid(settings, "dataParameters")
	for _, it := range Kids(dp, "item") {
		p := baseOf(it, "param")
		name := TextS(it, "parameter")
		var sp *Param
		if schema != nil {
			sp, _ = schema.Params.Get(py.Lower(name))
		}
		p.Name = name
		p.Value = Kid(it, "value")
		if sp != nil {
			p.Title = sp.Title
			p.Types = append([]string{}, sp.Types...)
			p.Always, p.Restricted = sp.Always, sp.Restricted
			p.Avail, p.HasAvail = sp.Avail, sp.Avail != nil
		} else {
			p.Title = source.Humanize(name)
			p.Types = []string{}
		}
		p.Extra = usCount(it) - b2i(p.ID != "")
		out.Params = append(out.Params, p)
	}
	parts(settings, schema, out)
	out.Structure = []*Setting{}
	for n, i := range Kids(settings, "item") {
		out.Structure = append(out.Structure, structOf(i, schema, "", n))
	}
	out.ItemsUS = collUS(settings, "items")
	out.Extra = usCount(settings, append([]string{"item", "dataParameters"}, ownSkip...)...) - b2i(out.ItemsUS.ID != "")
	return out
}

func filterItems(el *etree.Element, schema *Schema) []*Setting {
	items := []*Setting{}
	for _, it := range Kids(el, "item") {
		if lastSplit(xsiType(it), ":") == "FilterItemGroup" {
			g := baseOf(it, "fgroup")
			g.Group = TextS(it, "groupType")
			if g.Group == "" {
				g.Group = "AndGroup"
			}
			g.Items = filterItems(it, schema)
			g.Presentation = Local(Kid(it, "presentation"))
			g.App = TextS(it, "application")
			if g.App == "" {
				g.App = "Items"
			}
			items = append(items, g)
			continue
		}
		f := baseOf(it, "fitem")
		path := ""
		if left := Kid(it, "left"); left != nil {
			path = py.Strip(left.Text)
		}
		f.Left = path
		f.Cmp = TextS(it, "comparisonType")
		if f.Cmp == "" {
			f.Cmp = "Equal"
		}
		f.Right = Kid(it, "right")
		f.Presentation = Local(Kid(it, "presentation"))
		f.App = TextS(it, "application")
		if f.App == "" {
			f.App = "Items"
		}
		if schema != nil {
			f.Title = schema.FieldTitle(path)
			f.Types = schema.FieldTypes(path)
			if ff := schema.FindField(path); ff != nil {
				f.Avail, f.HasAvail = ff.Avail, ff.Avail != nil
			}
		} else {
			f.Title = source.Humanize(path)
			f.Types = []string{}
		}
		items = append(items, f)
	}
	return items
}

// structOf – _struct: элемент структуры → Kind "struct", Type, свои части (Filter, Order, Selection, CA, Output),
// Title (параметр вывода Заголовок), Name (Имя), GroupItems (поля группировки, groupItems), At (номер среди item, row,
// column своего родителя), Items (вложенные элементы; у таблицы и диаграммы – пусто), ItemsUS (настройка коллекции
// вложенных), у таблицы Rows/Columns, у диаграммы Series/Points с *US. kind – тип группировки таблицы или диаграммы
// (TableGroup, ChartGroup): у них нет xsi:type.
func structOf(el *etree.Element, schema *Schema, kind string, at int) *Setting {
	s := baseOf(el, "struct")
	s.Type = kind
	if s.Type == "" {
		s.Type = lastSplit(xsiType(el), ":")
	}
	s.Name, s.At = TextS(el, "name"), at
	s.GroupItems = groupItems(Kid(el, "groupItems"))
	parts(el, schema, s)
	for _, o := range s.Output {
		if n := py.Lower(o.Name); (n == "title" || n == "заголовок") && o.Use && o.Value != nil {
			s.Title = Local(o.Value)
			break
		}
	}
	s.Items, s.ItemsUS = []*Setting{}, collUS(el, "items")
	// неразобранные пользовательские настройки элемента (поля группировки, настройки вложенного объекта...)
	n := 0
	for _, k := range []string{"items", "rows", "columns", "series", "points"} {
		n += b2i(TextS(el, k+"UserSettingID") != "")
	}
	s.Extra = usCount(el, append([]string{"item", "row", "column", "series", "point"}, ownSkip...)...) - b2i(s.ID != "") - n
	switch s.Type {
	case "StructureItemTable":
		s.Rows, s.RowsUS = structs(Kids(el, "row"), schema, "TableGroup"), collUS(el, "rows")
		s.Columns, s.ColumnsUS = structs(Kids(el, "column"), schema, "TableGroup"), collUS(el, "columns")
	case "StructureItemChart":
		s.Series, s.SeriesUS = structs(Kids(el, "series"), schema, "ChartGroup"), collUS(el, "series")
		s.Points, s.PointsUS = structs(Kids(el, "point"), schema, "ChartGroup"), collUS(el, "points")
	case "TableGroup", "ChartGroup":
		s.Items = structs(Kids(el, "item"), schema, s.Type)
	case "StructureItemNestedObject":
	default:
		for n, i := range Kids(el, "item") {
			if strings.HasPrefix(lastSplit(xsiType(i), ":"), "StructureItem") {
				s.Items = append(s.Items, structOf(i, schema, "", n))
			}
		}
	}
	return s
}

func structs(els []*etree.Element, schema *Schema, kind string) []*Setting {
	out := []*Setting{}
	for n, r := range els {
		out = append(out, structOf(r, schema, kind, n))
	}
	return out
}

// HasColls – у элемента структуры есть коллекции таблицы (rows, columns) или диаграммы (series, points): ключи
// словаря Python, которых у других видов нет.
func HasColls(s *Setting) (table, chart bool) {
	return s.Kind == "struct" && s.Type == "StructureItemTable", s.Kind == "struct" && s.Type == "StructureItemChart"
}

// Own – настройка своей части элемента и проверено ли её место (own_settings).
type Own struct {
	S    *Setting
	Sure bool
}

// innerSetting – {"kind": "inner", "id": "?", "view": "quick"}: настройки элементов порядка и выбора.
func innerSetting() *Setting { return &Setting{Kind: "inner", ID: "?", View: "quick"} }

// OwnSettings – own_settings: пользовательские настройки своих частей элемента структуры → [(настройка, место
// проверено)]: отбор и его элементы, порядок, выбор – как у настроек варианта (выбор сверен с кадром); условное
// оформление и его элементы, параметры вывода – место не проверено.
func OwnSettings(s *Setting) []Own {
	var out []Own
	if f := s.Filter; f != nil {
		out = append(out, Own{f, true})
		var walk func(items []*Setting)
		walk = func(items []*Setting) {
			for _, it := range items {
				out = append(out, Own{it, true})
				if it.Kind == "fgroup" {
					walk(it.Items)
				}
			}
		}
		walk(f.Items)
	}
	for _, x := range []*Setting{s.Order, s.Selection} {
		if x != nil {
			out = append(out, Own{x, true})
			if x.Inner != 0 {
				out = append(out, Own{innerSetting(), false}) // настройки элементов
			}
		}
	}
	if s.CA != nil {
		out = append(out, Own{s.CA, false})
		for _, x := range s.CA.Items {
			out = append(out, Own{x, false})
		}
	}
	for _, x := range s.Output {
		out = append(out, Own{x, false})
	}
	return out
}

// UserItem – пользовательская настройка варианта (user_items): индекс в порядке платформы (Known = false – None) и
// настройка.
type UserItem struct {
	Index int
	Known bool
	S     *Setting
}

// UserItems – user_items: пользовательские настройки варианта в порядке платформы. Индекс неизвестен у настройки,
// место которой в порядке платформы не проверено (условное оформление, параметры вывода, свои настройки элемента
// структуры, строки и колонки таблицы, серии и точки диаграммы, настройки коллекций структуры), и у всех после неё.
func UserItems(parsed *Setting) []UserItem {
	var out []UserItem
	known := true
	add := func(s *Setting, sure bool) {
		if s.Extra != 0 { // неразобранная пользовательская настройка внутри: её место неизвестно
			known = false
		}
		// параметр с ограничением использования в схеме пользователю недоступен: в настройки не попадает (кадры)
		if s.ID != "" && s.View != "inaccessible" && !s.Restricted {
			known = known && sure
			it := UserItem{Known: known, S: s}
			if known {
				it.Index = len(out)
			}
			out = append(out, it)
		}
	}
	if parsed.Extra != 0 {
		known = false
	}
	for _, p := range parsed.Params {
		add(p, true)
	}
	if f := parsed.Filter; f != nil {
		add(f, true)
		var walk func(items []*Setting)
		walk = func(items []*Setting) {
			for _, it := range items {
				add(it, true)
				if it.Kind == "fgroup" {
					walk(it.Items)
				}
			}
		}
		walk(f.Items)
	}
	for _, x := range []*Setting{parsed.Order, parsed.Selection} {
		if x != nil {
			add(x, true)
			if x.Inner != 0 {
				add(innerSetting(), false)
			}
		}
	}
	if parsed.CA != nil {
		add(parsed.CA, true) // после выбора (кадр)
		for _, s := range parsed.CA.Items {
			add(s, false)
		}
	}
	for _, o := range parsed.Output {
		add(o, false)
	}
	var structure func(items []*Setting, sure bool)
	structure = func(items []*Setting, sure bool) {
		for _, s := range items {
			add(s, sure)
			for _, o := range OwnSettings(s) {
				add(o.S, sure && o.Sure)
			}
			add(s.ItemsUS, false)
			table, chart := HasColls(s)
			if table {
				add(s.RowsUS, false)
				structure(s.Rows, sure) // строки таблицы – сверены с кадром
				add(s.ColumnsUS, false)
				structure(s.Columns, false)
			}
			if chart {
				add(s.SeriesUS, false)
				structure(s.Series, false)
				add(s.PointsUS, false)
				structure(s.Points, false)
			}
			structure(s.Items, sure)
		}
	}
	add(parsed.ItemsUS, true) // настройка коллекции структуры – перед элементами (кадр)
	structure(parsed.Structure, true)
	return out
}

// SettingTitle – setting_title: представление пользовательской настройки, как его показывает платформа: своё
// представление настройки, у отбора – представление элемента или заголовок поля, у параметра – заголовок параметра.
func SettingTitle(s *Setting) string {
	if s.Pres != "" {
		return s.Pres
	}
	switch s.Kind {
	case "fitem":
		if s.Presentation != "" {
			return s.Presentation
		}
		return s.Title
	case "param":
		return s.Title
	}
	return map[string]string{"filter": "Отбор", "order": "Сортировка", "selection": "Поля", "struct": "Группировка",
		"fgroup": "Группа"}[s.Kind]
}

// ---------- компоновка данных в коллекцию значений (режим примера мастера, formcode) ----------
// Код конфигурации выводит результат компоновки в таблицу или дерево значений (КомпоновщикМакетаКомпоновкиДанных с
// генератором для коллекции значений → ПроцессорКомпоновкиДанных → ПроцессорВыводаРезультатаКомпоновкиДанныхВКоллекцию
// Значений) и дальше работает с ним как с данными. Из схемы для этого нужны наборы данных (запрос, объект,
// объединение), связи наборов (рекурсивная связь – иерархия записей), вычисляемые поля; из настроек – выбор и структура
// (группировки с полями, детальные записи).

// selection – _selection: выбранные поля (dcsset:selection) → [путь | "auto"] по порядку; папки – их поля;
// выключенные – без них.
func selection(el *etree.Element) []string {
	out := []string{}
	for _, it := range Kids(el, "item") {
		if u, ok := Text(it, "use"); ok && u == "false" {
			continue
		}
		switch lastSplit(xsiType(it), ":") {
		case "SelectedItemAuto":
			out = append(out, "auto")
		case "SelectedItemField":
			if f := TextS(it, "field"); f != "" {
				out = append(out, f)
			}
		case "SelectedItemFolder":
			for _, x := range selection(it) {
				if x != "auto" {
					out = append(out, x)
				}
			}
		}
	}
	return out
}

// CompSettings – comp_settings: настройки (dcsset:settings) или группировка их структуры → для вывода компоновки в
// коллекцию значений: выбор [путь | "auto"], поля группировки (пусто – детальные записи), вложенные группировки, есть
// ли элементы структуры, кроме группировок (таблица, диаграмма, вложенный объект).
type CompSettings struct {
	Selection []string
	Fields    []string
	Items     []*CompSettings
	Other     bool
}

// CompSettingsOf – comp_settings(el).
func CompSettingsOf(el *etree.Element) *CompSettings {
	fields := []string{}
	for _, gi := range Kids(Kid(el, "groupItems"), "item") {
		if u, ok := Text(gi, "use"); ok && u == "false" {
			continue
		}
		if f := TextS(gi, "field"); f != "" {
			fields = append(fields, f)
		}
	}
	items, other := []*CompSettings{}, false
	for _, it := range Kids(el, "item") {
		t := lastSplit(xsiType(it), ":")
		if t == "StructureItemGroup" {
			if u, ok := Text(it, "use"); !ok || u != "false" {
				items = append(items, CompSettingsOf(it))
			}
		} else if strings.HasPrefix(t, "StructureItem") {
			other = true
		}
	}
	return &CompSettings{Selection: selection(Kid(el, "selection")), Fields: fields, Items: items, Other: other}
}
