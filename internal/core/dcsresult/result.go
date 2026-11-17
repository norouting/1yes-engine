// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/dcsresult.py
package dcsresult

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

// ---------- настройки компоновки: выбор, поля группировок, параметры вывода ----------

// SelItem – элемент выбора: auto | field (Path, Title) | folder (Title, Together, Items).
type SelItem struct {
	Kind        string
	Use         bool
	Path, Title string
	Together    bool
	Items       []SelItem
}

func xsiLast(el *etree.Element) string {
	v, _ := el.Get(dcs.XSI)
	return v[strings.LastIndexByte(v, ':')+1:]
}

func items(el *etree.Element) []SelItem {
	out := []SelItem{}
	for _, it := range dcs.Kids(el, "item") {
		use, _ := dcs.Text(it, "use")
		u := use != "false"
		switch xsiLast(it) {
		case "SelectedItemAuto":
			out = append(out, SelItem{Kind: "auto", Use: u})
		case "SelectedItemField":
			out = append(out, SelItem{Kind: "field", Path: dcs.TextS(it, "field"),
				Title: dcs.Local(dcs.Kid(it, "lwsTitle")), Use: u})
		case "SelectedItemFolder":
			out = append(out, SelItem{Kind: "folder", Title: dcs.Local(dcs.Kid(it, "lwsTitle")), Use: u,
				Together: dcs.TextS(it, "placement") == "Together", Items: items(it)})
		}
	}
	return out
}

// Selection – selection: элементы выбора элемента настроек.
func Selection(el *etree.Element) []SelItem { return items(dcs.Kid(el, "selection")) }

// GroupField – поле группировки: путь и тип (Items, Hierarchy, HierarchyOnly).
type GroupField struct{ Path, Type string }

// GroupFields – group_fields: поля группировки элемента структуры (в использовании).
func GroupFields(el *etree.Element) []GroupField {
	out := []GroupField{}
	for _, g := range dcs.Kids(dcs.Kid(el, "groupItems"), "item") {
		x, _ := g.Get(dcs.XSI)
		use, _ := dcs.Text(g, "use")
		if !strings.HasSuffix(x, "GroupItemField") || use == "false" {
			continue
		}
		t := dcs.TextS(g, "groupType")
		if t == "" {
			t = "Items"
		}
		out = append(out, GroupField{dcs.TextS(g, "field"), t})
	}
	return out
}

// OutputParams – output_params: параметры вывода элемента настроек {имя в нижнем регистре: значение} (в использовании).
func OutputParams(el *etree.Element) *py.Dict[string, string] {
	out := py.NewDict[string, string]()
	for _, it := range dcs.Kids(dcs.Kid(el, "outputParameters"), "item") {
		if use, _ := dcs.Text(it, "use"); use == "false" {
			continue
		}
		v := dcs.Kid(it, "value")
		s := ""
		if v != nil {
			s = dcs.Local(v)
		}
		out.Set(py.Lower(dcs.TextS(it, "parameter")), s)
	}
	return out
}

func opGet(o *py.Dict[string, string], k, def string) string {
	if v, ok := o.Get(k); ok {
		return v
	}
	return def
}

// ---------- вывод ----------

// Data – записи компоновки по базе («Сформировать», core/rt/dcs_compose) вместо примерных значений: Recs – записи
// {путь поля в нижнем регистре: значение}; Text(путь, значение) – текст ячейки; Key(значение) – ключ группы (равные
// значения – одна группа); Order(значение) – ключ порядка групп (как у платформы при автоупорядочивании – по полям
// группировки); Total(путь, значения) – итог ресурса по записям группы (выражение итога схемы), nil – пусто; Group(путь,
// записи) – итог, выражение которого не агрегат одного поля (по записям группы), nil – нет. Индексы записей – их номера
// в Recs: у ячейки листа – записи, из которых она (FieldCell.Recs).
type Data struct {
	Recs  []*py.Dict[string, base.Value]
	Text  func(path string, v base.Value) string
	Key   func(v base.Value) any
	Order func(v base.Value) base.QSortKey
	Total func(path string, vals []base.Value) base.Value
	Group func(path string, recs []*py.Dict[string, base.Value]) base.Value
}

func (d *Data) value(path string, j int) base.Value {
	v, _ := d.Recs[j].Get(py.Lower(path))
	return v
}

func (d *Data) text(path string, j int) string { return d.Text(path, d.value(path, j)) }

// all – индексы всех записей (range(len(recs))).
func (d *Data) all() []int {
	out := make([]int, len(d.Recs))
	for j := range out {
		out[j] = j
	}
	return out
}

type dataPart struct {
	text string
	idx  []int
}

// tupKey – кортеж ключей групп (сравнимый: вложенные пары).
type tupKey struct{ head, tail any }

// split – записи idx (nil – все) по значениям полей группировки → [(текст значения полей, [индексы])] по порядку.
func (d *Data) split(fields []GroupField, idx []int) []dataPart {
	if idx == nil {
		idx = d.all()
	}
	var keys []any
	groups := map[any][]int{}
	for _, j := range idx {
		var k any = tupKey{}
		for _, f := range fields {
			k = tupKey{k, d.Key(d.value(f.Path, j))}
		}
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], j)
	}
	out := make([]dataPart, len(keys))
	for i, k := range keys {
		g := groups[k]
		var ts []string
		for _, f := range fields {
			if t := d.text(f.Path, g[0]); t != "" {
				ts = append(ts, t)
			}
		}
		out[i] = dataPart{strings.Join(ts, ", "), g}
	}
	order := func(x dataPart) []base.QSortKey {
		ks := make([]base.QSortKey, len(fields))
		for i, f := range fields {
			ks[i] = d.Order(d.value(f.Path, x.idx[0]))
		}
		return ks
	}
	slices.SortStableFunc(out, func(a, b dataPart) int {
		ka, kb := order(a), order(b)
		for i := range ka {
			switch {
			case ka[i].Less(kb[i]):
				return -1
			case kb[i].Less(ka[i]):
				return 1
			}
		}
		return 0
	})
	return out
}

// total – итог ресурса path по записям idx: нет записей – nil; выражение не агрегат поля – по записям группы (Group).
func (d *Data) total(path string, idx []int) base.Value {
	if len(idx) == 0 {
		return nil
	}
	vals := make([]base.Value, len(idx))
	for i, j := range idx {
		vals[i] = d.value(path, j)
	}
	got := d.Total(path, vals)
	if got != nil || d.Group == nil {
		return got
	}
	recs := make([]*py.Dict[string, base.Value], len(idx))
	for i, j := range idx {
		recs[i] = d.Recs[j]
	}
	return d.Group(path, recs)
}

// within – _within: записи idx, которые есть и в наборе колонок scope (nil – все).
func within(idx, scope []int) []int {
	out := []int{}
	if scope == nil {
		return append(out, idx...)
	}
	keep := map[int]bool{}
	for _, j := range scope {
		keep[j] = true
	}
	for _, j := range idx {
		if keep[j] {
			out = append(out, j)
		}
	}
	return out
}

// numText – _num_text: итог ресурса в ячейке: нет записей (nil) – пусто, Булево – Да / Нет, число – по формату поля,
// иначе str() Python.
func numText(v base.Value, f string) string {
	switch x := v.(type) {
	case nil:
		return ""
	case bool:
		if x {
			return "Да"
		}
		return "Нет"
	case string:
		return x
	case *base.Date:
		return "Date(s=" + py.ReprStr(x.S) + ")"
	case *base.Ref:
		return "Ref(kind=" + py.ReprStr(x.Kind) + ", type=" + py.ReprStr(x.Type) + ", name=" + py.ReprStr(x.Name) +
			", pres=" + base.Repr(x.Pres) + ", new=" + base.Repr(x.New) + ", born=" + base.Repr(x.Born) + ")"
	case *base.Uid:
		return "Uid(v=" + py.ReprStr(x.V) + ")"
	case *base.SysVal:
		return "SysVal(enum=" + py.ReprStr(x.Enum) + ", name=" + py.ReprStr(x.Name) + ")"
	}
	if base.IsNumber(v) {
		if base.Ext && extZero(v, f) {
			return "" // сверх оракула: ноль без ЧН в формате – пусто, как у 1С
		}
		return FmtNumber(v, f)
	}
	return base.Repr(v)
}

// User – пользовательская настройка панели формы: использование (nil – не bool) и текст значения (nil – нет).
type User struct {
	Use  *bool
	Text *string
}

// ParamText – param_text(параметр, настройка панели) → текст значения; nil – None (строка не выводится).
type ParamText func(p *dcs.Setting, u *User) *string

type level struct {
	s      *dcs.Setting
	el     *etree.Element
	fields []GroupField
	depth  int
}

type col struct {
	title       string
	paths       []string
	group, sort bool
}

type resNode struct {
	path     string // "" – папка
	isField  bool
	title    string // у папки "" – None
	children []*resNode
}

type colSet struct {
	vals   []setVal
	res    []*resNode
	leaves [][2]string
	x0, x1 int
	idx    []int // записи набора колонок (Data; nil – все)
}

type setVal struct {
	el   *etree.Element
	text string
}

type numKey struct {
	si   int
	path string
}

type record struct {
	lv       *level
	last     bool
	idx      []int        // записи группы (Data; nil – примерные значения)
	avail    []GroupField // поля группировок, доступные строке (только Go, base.Ext: условное оформление)
	vals     map[*col]string
	children []*record
	nums     map[numKey]base.Value // nil – итога нет (пусто)
}

type output struct {
	t   string
	op  *py.Dict[string, string]
	top int
	x   *int
}

// Result – вывод результата по схеме и варианту: Users – пользовательские настройки формы (по идентификатору),
// Samples, ParamText – текст значения параметра, которого нет в панели.
type Result struct {
	Schema    *dcs.Schema
	Users     map[string]*User
	Samples   *Samples
	ParamText ParamText
	Sheet     *Sheet
	Notes     []string
	counter   map[int]int64
	fixed     map[string]string // поле → значение отбора «Равно» из быстрой настройки: во всех строках
	outputs   []output
	fix       *Fix
	Data      *Data     // настоящие записи (Сформировать), nil – примерные значения по типам
	reportSel []SelItem // выбор настроек: «Авто» детальных записей – его поля
	// сверх оракула (только Go, base.Ext; ext_result.go, ext_table.go): условное оформление «Текст» настроек варианта;
	// таблица внутри строки группировки – поля этой группировки и её записи
	extCA    []extCA
	extOuter []GroupField
	extScope []int
}

// NewResult – Result(schema, users, samples, param_text, data).
func NewResult(schema *dcs.Schema, users map[string]*User, samples *Samples, pt ParamText, data *Data) *Result {
	return &Result{Schema: schema, Users: users, Samples: samples, ParamText: pt, Sheet: NewSheet(), Notes: []string{},
		counter: map[int]int64{}, fixed: map[string]string{}, Data: data}
}

func (r *Result) isResource(path string) bool { return r.Schema.Totals.Has(py.Lower(path)) }

func (r *Result) appearance(path, key string) string {
	if a, ok := r.Schema.Appearance.Get(py.Lower(path)); ok {
		v, _ := a.Get(key)
		return v
	}
	return ""
}

func (r *Result) types(path string) []string {
	types := r.Schema.FieldTypes(path)
	if len(types) > 0 || !strings.Contains(path, ".") {
		return types
	}
	parts := strings.Split(path, ".")
	types = r.Schema.FieldTypes(parts[0])
	for _, attr := range parts[1:] {
		if len(types) != 1 {
			return []string{}
		}
		if r.Schema.Code != nil { // у _CodeSchema Python нет queries (PYBUGS.md)
			py.Throw("AttributeError", "'_CodeSchema' object has no attribute 'queries'")
		}
		if r.Schema.Queries == nil {
			return []string{}
		}
		types = r.Schema.Queries.AttrOf(types[0], attr)
		if types == nil {
			types = []string{}
		}
	}
	return types
}

// title – заголовок поля в шапке: свой у выбранного поля, из схемы, у поля через точку – синоним реквизита.
func (r *Result) title(path, own string) string {
	if own != "" {
		return Placeholder(own)
	}
	if f, ok := r.Schema.Fields.Get(py.Lower(path)); ok && f.Title != "" {
		return Placeholder(f.Title)
	}
	if i := strings.LastIndexByte(path, '.'); i >= 0 {
		head, attr := path[:i], path[i+1:]
		types := r.types(head)
		var m *pyre.Match
		if len(types) == 1 {
			m = refRe.FullMatch(types[0])
		}
		if m != nil {
			if md := r.Samples.meta(m.Group(1), m.Group(2)); md != nil && md.Attrs != nil {
				if a, ok := md.Attrs.Get(attr); ok && a != nil && a.Synonym != "" {
					return a.Synonym
				}
			}
		}
		return source.Humanize(attr)
	}
	return source.Humanize(path)
}

func (r *Result) user(id string) *User {
	if id == "" {
		return nil
	}
	return r.Users[id]
}

// used – использование настройки: пользовательская настройка формы (по идентификатору) важнее варианта.
func (r *Result) used(s *dcs.Setting) bool {
	if u := r.user(s.ID); u != nil && u.Use != nil {
		return *u.Use
	}
	return s.Use
}

// --- колонки уровней и ресурсов ---

func (r *Result) levelCols(el *etree.Element, fields []GroupField) []*col {
	var sel []SelItem
	for _, s := range Selection(el) {
		if s.Use {
			sel = append(sel, s)
		}
	}
	if len(sel) == 0 {
		sel = []SelItem{{Kind: "auto", Use: true}}
	}
	if len(fields) == 0 && slices.ContainsFunc(sel, func(s SelItem) bool { return s.Kind == "auto" }) {
		// детальные записи: «Авто» – поля выбора настроек, как у 1С (у группировки с полями «Авто» – её поля); без
		// этого колонок у списка не было, и лист выходил пустым («Арендованные ОС»: выбор – поле и три папки)
		var top []SelItem
		for _, x := range r.reportSel {
			if x.Use && x.Kind != "auto" {
				top = append(top, x)
			}
		}
		var got []SelItem
		for _, s := range sel {
			if s.Kind == "auto" {
				got = append(got, top...)
			} else {
				got = append(got, s)
			}
		}
		sel = got
	}
	explicit := map[string]bool{}
	for _, s := range sel {
		switch s.Kind {
		case "field":
			explicit[py.Lower(s.Path)] = true
		case "folder":
			for _, i := range s.Items {
				if i.Kind == "field" && i.Use {
					explicit[py.Lower(i.Path)] = true
				}
			}
		}
	}
	cols := []*col{}
	for _, s := range sel {
		switch {
		case s.Kind == "auto" && base.Ext:
			cols = append(cols, r.extAutoCols(fields, explicit)...) // сверх оракула: папки выбора настроек
		case s.Kind == "auto":
			for _, f := range fields {
				if !explicit[py.Lower(f.Path)] && !r.isResource(f.Path) {
					cols = append(cols, &col{title: r.title(f.Path, ""), paths: []string{f.Path}})
				}
			}
		case s.Kind == "field" && !r.isResource(s.Path):
			cols = append(cols, &col{title: r.title(s.Path, s.Title), paths: []string{s.Path}})
		case s.Kind == "folder":
			var its []SelItem
			for _, i := range s.Items {
				if i.Kind == "field" && i.Use && !r.isResource(i.Path) {
					its = append(its, i)
				}
			}
			if len(its) == 0 {
				continue
			}
			if s.Together {
				title := Placeholder(s.Title)
				if title == "" {
					ts := make([]string, len(its))
					for k, i := range its {
						ts[k] = r.title(i.Path, i.Title)
					}
					title = strings.Join(ts, ", ")
				}
				paths := make([]string, len(its))
				for k, i := range its {
					paths[k] = i.Path
				}
				cols = append(cols, &col{title: title, paths: paths})
			} else {
				for _, i := range its {
					cols = append(cols, &col{title: r.title(i.Path, i.Title), paths: []string{i.Path}})
				}
			}
		}
	}
	first, has := "", len(fields) > 0
	own := map[string]bool{}
	if has {
		first = py.Lower(fields[0].Path)
	}
	for _, f := range fields {
		own[py.Lower(f.Path)] = true
	}
	for _, c := range cols {
		for _, p := range c.paths {
			lp := py.Lower(p)
			if has && lp == first {
				c.group = true
			}
			if own[lp] {
				c.sort = true // «↓≡» в шапке – у полей группировки
			}
		}
	}
	return cols
}

func (r *Result) resTree(sel []SelItem) []*resNode {
	out := []*resNode{}
	for _, s := range sel {
		if !s.Use {
			continue
		}
		if s.Kind == "field" && r.isResource(s.Path) {
			out = append(out, &resNode{path: s.Path, isField: true, title: r.title(s.Path, s.Title)})
		} else if s.Kind == "folder" {
			if kids := r.resTree(s.Items); len(kids) > 0 {
				out = append(out, &resNode{title: Placeholder(s.Title), children: kids})
			}
		}
	}
	return out
}

func (r *Result) resources(sels ...[]SelItem) []*resNode {
	for _, sel := range sels {
		if t := r.resTree(sel); len(t) > 0 {
			return t
		}
	}
	return []*resNode{}
}

// --- блоки ---

func (r *Result) gap() { r.Sheet.Row(RowPt.Gap) }

func (r *Result) textRow(text string, size int64, bold bool, pt int64) int {
	if pt == 0 {
		pt = RowPt.Line
	}
	row := r.Sheet.Row(pt)
	r.Sheet.Cell(row, 0, nil, text, r.Sheet.Style("size", size, "bold", bold), 1, nil)
	return row
}

func (r *Result) params(parsed *dcs.Setting) {
	var lines []string
	for _, p := range parsed.Params {
		if !r.used(p) || p.Restricted {
			continue
		}
		text := r.ParamText(p, r.user(p.ID))
		if text == nil {
			continue
		}
		lines = append(lines, p.Title+": "+*text)
	}
	if base.Ext {
		lines = append(lines, r.extAlwaysParams(parsed)...) // сверх оракула: параметры схемы «Всегда»
	}
	if len(lines) == 0 {
		return
	}
	label, value := r.Sheet.Style("size", int64(10)), r.Sheet.Style("size", int64(10))
	first := -1
	for i, line := range lines {
		row := r.Sheet.Row(RowPt.Line)
		if first < 0 {
			first = row
		}
		if i == 0 {
			r.Sheet.Cell(row, 0, ip(ParamsLabel), "Параметры:", label, 1, nil)
		}
		r.Sheet.Cell(row, ParamsLabel, nil, line, value, 1, nil)
	}
	r.Sheet.Outline = append(r.Sheet.Outline, Group{first, first + len(lines) - 1, 1})
	r.gap()
}

func userText(u *User) string {
	if u == nil || u.Text == nil {
		return ""
	}
	return *u.Text
}

func (r *Result) fixedValues(parsed *dcs.Setting) map[string]string {
	out := map[string]string{}
	var walk func([]*dcs.Setting)
	walk = func(its []*dcs.Setting) {
		for _, it := range its {
			if it.Kind == "fgroup" {
				walk(it.Items)
				continue
			}
			if c := it.Cmp; !r.used(it) || c != "" && c != "Equal" {
				continue
			}
			if text := userText(r.user(it.ID)); text != "" && text != "неизвестно" {
				out[py.Lower(it.Left)] = text
			}
		}
	}
	if parsed.Filter != nil {
		walk(parsed.Filter.Items)
	}
	return out
}

func (r *Result) filters(parsed *dcs.Setting) {
	var lines []string
	var walk func([]*dcs.Setting)
	walk = func(its []*dcs.Setting) {
		for _, it := range its {
			if !r.used(it) {
				continue
			}
			if it.Kind == "fgroup" {
				walk(it.Items)
				continue
			}
			if val := userText(r.user(it.ID)); val != "" {
				t := it.Title
				if t == "" {
					t = source.Humanize(it.Left)
				}
				lines = append(lines, t+" Равно \""+val+"\"")
			}
		}
	}
	if parsed.Filter != nil {
		walk(parsed.Filter.Items)
	}
	if len(lines) == 0 {
		return
	}
	st := r.Sheet.Style("size", int64(10))
	for i, line := range lines {
		row := r.Sheet.Row(RowPt.Line)
		if i == 0 {
			r.Sheet.Cell(row, 0, ip(ParamsLabel), "Отбор:", st, 1, nil)
		}
		r.Sheet.Cell(row, ParamsLabel, nil, line, st, 1, nil)
	}
	r.gap()
}

// --- элемент структуры ---

func structKids(el *etree.Element) []*etree.Element {
	var out []*etree.Element
	for _, i := range dcs.Kids(el, "item") {
		if strings.HasPrefix(xsiLast(i), "StructureItem") {
			out = append(out, i)
		}
	}
	return out
}

func (r *Result) structure(parsed *dcs.Setting, settings *etree.Element) int {
	kids := dcs.Kids(settings, "item")
	reportSel := Selection(settings)
	r.reportSel = reportSel
	if base.Ext {
		r.extCA = extCAItems(settings)
	}
	topOp := OutputParams(settings)
	overall := opGet(topOp, "verticaloverallplacement", "")
	done := 0
	for i, s := range parsed.Structure {
		if i >= len(kids) {
			break
		}
		if !r.used(s) {
			continue
		}
		done += r.item(s, kids[i], reportSel, overall)
	}
	r.fix = r.fixation(topOp)
	return done
}

func (r *Result) fixation(topOp *py.Dict[string, string]) *Fix {
	if len(r.outputs) == 0 {
		return nil
	}
	o := r.outputs[0]
	var out *Fix
	for _, kp := range [][2]string{{"fixedtop", "top"}, {"fixedleft", "x"}} {
		mode, _ := o.op.Get(kp[0])
		if mode == "" {
			mode, _ = topOp.Get(kp[0])
		}
		if mode == "" {
			mode = "Auto"
		}
		if mode == "Use" || mode == "Auto" && len(r.outputs) == 1 && o.t == "StructureItemTable" {
			if out == nil {
				out = &Fix{}
			}
			if kp[1] == "top" {
				out.Top = o.top
			} else {
				out.X = o.x
			}
		}
	}
	return out
}

func (r *Result) item(s *dcs.Setting, el *etree.Element, reportSel []SelItem, overall string) int {
	t := s.Type
	op := OutputParams(el)
	if (t == "StructureItemGroup" || t == "") && len(GroupFields(el)) == 0 && len(s.Items) > 0 {
		n := 0
		subs := structKids(el)
		for i, sub := range s.Items {
			if i >= len(subs) {
				break
			}
			if r.used(sub) {
				n += r.item(sub, subs[i], reportSel, opGet(op, "verticaloverallplacement", overall))
			}
		}
		return n
	}
	if t == "StructureItemChart" {
		r.Notes = append(r.Notes, "диаграмма в структуре отчёта не нарисована")
		return 0
	}
	if t != "StructureItemGroup" && t != "StructureItemTable" {
		name := t
		if name == "" {
			name = "?"
		}
		r.Notes = append(r.Notes, "элемент структуры "+name+" не нарисован")
		return 0
	}
	raw := opGet(op, "title", "")
	if raw == "" {
		raw = opGet(op, "заголовок", "")
	}
	title := Placeholder(raw)
	if title != "" && opGet(op, "titleoutput", "Auto") != "DontOutput" {
		r.textRow(title, 16, true, RowPt.Subtitle)
		r.gap()
	} else if t0 := opGet(op, "title", ""); py.Strip(t0) != "" && title == "" {
		r.Notes = append(r.Notes, "заголовок элемента структуры ставит код: "+t0)
	}
	var edgeTop int
	var edgeX *int
	ts, tel, nested := (*dcs.Setting)(nil), (*etree.Element)(nil), false
	if base.Ext && t != "StructureItemTable" {
		ts, tel, nested = r.extNestedTable(s, el) // сверх оракула: группировка с вложенной таблицей (ext_table.go)
	}
	if nested {
		edgeTop, edgeX = r.extGroupTable(s, el, ts, tel, reportSel, overall)
	} else if t == "StructureItemTable" {
		type pair struct {
			s  *dcs.Setting
			el *etree.Element
		}
		var rows, cols []pair
		re := dcs.Kids(el, "row")
		for i, x := range s.Rows {
			if i < len(re) && r.used(x) {
				rows = append(rows, pair{x, re[i]})
			}
		}
		ce := dcs.Kids(el, "column")
		for i, x := range s.Columns {
			if i < len(ce) && r.used(x) {
				cols = append(cols, pair{x, ce[i]})
			}
		}
		var branches [][]*level
		if len(rows) > 0 {
			branches = r.chains(rows[0].s, rows[0].el, "TableGroup", 0, nil)
		} else {
			branches = [][]*level{{}}
		}
		cs := make([][2]any, len(cols))
		for i, c := range cols {
			cs[i] = [2]any{c.s, c.el}
		}
		edgeTop, edgeX = r.table(branches, r.colSets(cs, r.resources(Selection(el), reportSel)), overall)
	} else {
		branches := r.chains(s, el, "StructureItemGroup", 0, nil)
		edgeTop, edgeX = r.table(branches, []*colSet{{vals: []setVal{}, res: r.resources(Selection(el), reportSel),
			idx: nil}}, overall)
	}
	tt := t
	if tt == "" {
		tt = "StructureItemGroup"
	}
	r.outputs = append(r.outputs, output{tt, op, edgeTop, edgeX})
	r.gap()
	return 1
}

// chains – ветки группировок от элемента вниз: [[уровень]]; у группировки с несколькими вложенными – ветка на каждую;
// группировка без полей с вложенными прозрачна, но уровень оформления занимает.
func (r *Result) chains(s *dcs.Setting, el *etree.Element, kind string, depth int, prefix []*level) [][]*level {
	var subs []*etree.Element
	for _, i := range dcs.Kids(el, "item") {
		if kind == "TableGroup" || strings.HasPrefix(xsiLast(i), "StructureItem") {
			subs = append(subs, i)
		}
	}
	type pair struct {
		s  *dcs.Setting
		el *etree.Element
	}
	var nxt []pair
	for i, a := range s.Items {
		if i >= len(subs) {
			break
		}
		if r.used(a) && (a.Type == kind || a.Type == "") {
			nxt = append(nxt, pair{a, subs[i]})
		}
	}
	fields := GroupFields(el)
	here := slices.Clone(prefix)
	if len(fields) > 0 || len(nxt) == 0 {
		here = append(here, &level{s, el, fields, depth})
	}
	if len(nxt) == 0 {
		return [][]*level{here}
	}
	var out [][]*level
	for _, n := range nxt {
		out = append(out, r.chains(n.s, n.el, kind, depth+1, here)...)
	}
	return out
}

func (r *Result) colSets(cols [][2]any, fallback []*resNode) []*colSet {
	var out []*colSet
	var walk func(s *dcs.Setting, el *etree.Element, prefix []setVal, depth int, inherited []*resNode, idx []int)
	walk = func(s *dcs.Setting, el *etree.Element, prefix []setVal, depth int, inherited []*resNode, idx []int) {
		fields := GroupFields(el)
		own := r.resTree(Selection(el))
		if len(own) == 0 {
			own = inherited
		}
		type pair struct {
			s  *dcs.Setting
			el *etree.Element
		}
		var subs []pair
		ke := dcs.Kids(el, "item")
		for i, a := range s.Items {
			if i < len(ke) && r.used(a) {
				subs = append(subs, pair{a, ke[i]})
			}
		}
		// данные: значения полей группировки колонок – по записям (у каждого набора – свои записи), иначе примерные
		var parts []dataPart
		switch {
		case len(fields) == 0:
			parts = []dataPart{{"", idx}}
		case r.Data != nil:
			parts = r.Data.split(fields, idx)
		default:
			for n := int64(1); n <= SampleCols; n++ {
				parts = append(parts, dataPart{r.groupText(fields, n, "col"+strconv.Itoa(depth)), nil})
			}
		}
		for _, pt := range parts {
			head := slices.Clone(prefix)
			if len(fields) > 0 {
				head = append(head, setVal{el, pt.text})
			}
			if len(subs) > 0 {
				for _, p := range subs {
					walk(p.s, p.el, head, depth+1, own, pt.idx)
				}
			} else {
				out = append(out, &colSet{vals: head, res: own, idx: pt.idx})
			}
		}
	}
	for _, c := range cols {
		walk(c[0].(*dcs.Setting), c[1].(*etree.Element), []setVal{}, 0, fallback, nil)
	}
	if len(out) > MaxColSet {
		r.Notes = append(r.Notes, "колонок по группировкам "+strconv.Itoa(len(out))+" – нарисованы первые "+
			strconv.Itoa(MaxColSet))
		out = out[:MaxColSet]
	}
	if len(out) == 0 {
		return []*colSet{{vals: []setVal{}, res: fallback}}
	}
	return out
}

func (r *Result) fieldText(path string, n int64, key string) string {
	if v := r.fixed[py.Lower(path)]; v != "" {
		return v
	}
	return r.Samples.Value(r.types(path), n, key, r.title(path, ""))
}

func (r *Result) groupText(fields []GroupField, n int64, key string) string {
	ts := make([]string, len(fields))
	for i, f := range fields {
		ts[i] = r.fieldText(f.Path, n, key+"."+f.Path)
	}
	return strings.Join(ts, ", ")
}

func leaves(nodes []*resNode) [][2]string {
	var out [][2]string
	for _, n := range nodes {
		if n.isField {
			out = append(out, [2]string{n.path, n.title})
		} else {
			out = append(out, leaves(n.children)...)
		}
	}
	return out
}

func depthOf(nodes []*resNode) int {
	d := 0
	for _, n := range nodes {
		x := 1
		if !n.isField {
			x = 0
			if n.title != "" {
				x = 1
			}
			x += depthOf(n.children)
		}
		d = max(d, x)
	}
	return d
}

type headCell struct {
	ri, x0, x1 int
	text       string
	st, rs     int
	icon       *int
	hasIcon    bool // семиэлементный кортеж (ячейка уровня)
}

func ceilDiv(a, b int) int {
	q := a / b
	if (a%b != 0) && ((a < 0) == (b < 0)) {
		q++
	}
	return q
}

// table – шапка и строки списка или таблицы → граница для фиксации: строк до конца шапки и правый край колонок
// группировок (nil – нет колонок группировок).
func (r *Result) table(branches [][]*level, sets []*colSet, overall string) (int, *int) {
	sheet := r.Sheet
	var bs [][]*level
	for _, b := range branches {
		if len(b) > 0 {
			bs = append(bs, b)
		}
	}
	branches = bs
	var levels []*level
	for _, b := range branches {
		levels = append(levels, b...)
	}
	colsOf := map[*level][]*col{}
	for _, lv := range levels {
		colsOf[lv] = r.levelCols(lv.el, lv.fields)
	}
	slots := 0
	for _, c := range colsOf {
		slots = max(slots, len(c))
	}
	for _, st := range sets {
		st.leaves = leaves(st.res)
	}
	setRows, resRows := 0, 0
	for _, st := range sets {
		setRows = max(setRows, len(st.vals))
		resRows = max(resRows, depthOf(st.res))
	}
	headRows := max(len(levels), setRows+resRows, 1)
	fmtOf := map[string]string{}
	for _, st := range sets {
		for _, l := range st.leaves {
			fmtOf[l[0]] = r.appearance(l[0], "Format")
		}
	}

	// записи ветки: дерево значений уровней (примерные), ресурсы листьев – числа, групп – суммы
	var records func(branch []*level, i int) []*record
	records = func(branch []*level, i int) []*record {
		lv := branch[i]
		count := SampleTop
		if i == len(branch)-1 {
			count = SampleLeaf
		}
		var out []*record
		for range count {
			r.counter[lv.depth]++
			key := r.counter[lv.depth]
			rec := &record{lv: lv, last: i == len(branch)-1, vals: map[*col]string{}}
			for _, c := range colsOf[lv] {
				ts := make([]string, len(c.paths))
				for k, p := range c.paths {
					ts[k] = r.fieldText(p, key, p)
				}
				rec.vals[c] = strings.Join(ts, ", ")
			}
			if i+1 < len(branch) {
				rec.children = records(branch, i+1)
			}
			rec.nums = map[numKey]base.Value{}
			for si, st := range sets {
				for _, l := range st.leaves {
					k := numKey{si, l[0]}
					if len(rec.children) > 0 {
						sum := 0.0
						for _, ch := range rec.children {
							sum += ch.nums[k].(float64)
						}
						rec.nums[k] = sum
					} else {
						rec.nums[k] = Number(l[0]+"."+strconv.Itoa(si), key, fmtOf[l[0]])
					}
				}
			}
			out = append(out, rec)
		}
		return out
	}

	// записи компоновки: уровень с полями – группа на значение полей (по порядку), без полей – детальные записи по
	// одной; ресурсы – итог по записям группы в наборе колонок
	var recordsData func(branch []*level, i int, idx []int) []*record
	recordsData = func(branch []*level, i int, idx []int) []*record {
		lv, last := branch[i], i == len(branch)-1
		var parts []dataPart
		if len(lv.fields) > 0 {
			parts = r.Data.split(lv.fields, idx)
		} else {
			if idx == nil {
				idx = r.Data.all()
			}
			for _, j := range idx {
				parts = append(parts, dataPart{"", []int{j}})
			}
		}
		var out []*record
		for _, pt := range parts {
			sub := pt.idx
			rec := &record{lv: lv, last: last, idx: sub, vals: map[*col]string{}}
			if base.Ext {
				rec.avail = r.extAvail(branch, i)
			}
			for _, c := range colsOf[lv] {
				var ts []string
				for _, p := range c.paths {
					if t := r.Data.text(p, sub[0]); t != "" || base.Ext && len(c.paths) > 1 {
						ts = append(ts, t) // сверх оракула: поля «Вместе» – и пустые («, ,»), как у 1С
					}
				}
				rec.vals[c] = strings.Join(ts, ", ")
			}
			if !last {
				rec.children = recordsData(branch, i+1, sub)
			}
			rec.nums = map[numKey]base.Value{}
			for si, st := range sets {
				for _, l := range st.leaves {
					v := r.Data.total(l[0], within(sub, st.idx))
					if base.Ext && len(lv.fields) > 0 && !r.extCalc(l[0], lv.fields, false) {
						v = nil // сверх оракула: «Рассчитывать по» – не эта группировка
					}
					rec.nums[numKey{si, l[0]}] = v
				}
			}
			out = append(out, rec)
		}
		return out
	}
	trees := make([][]*record, len(branches))
	for i, b := range branches {
		if r.Data != nil {
			trees[i] = recordsData(b, 0, r.extScope) // extScope – только Go (base.Ext), иначе nil
		} else {
			trees[i] = records(b, 0)
		}
	}

	indent := func(lv *level, c *col) int {
		if !c.group {
			return 0
		}
		x := Indent * lv.depth
		if lv.depth != 0 {
			x++
		}
		return max(0, x-Pad)
	}

	// ширины: колонки группировок – по заголовкам и значениям (с отступом уровня), ресурсы – MinWidth поля
	widths := make([]int, slots)
	for i := range widths {
		widths[i] = ColMin
	}
	vals := map[*col][]string{}
	var gather func([]*record)
	gather = func(recs []*record) {
		for _, rec := range recs {
			for _, c := range colsOf[rec.lv] {
				vals[c] = append(vals[c], rec.vals[c])
			}
			gather(rec.children)
		}
	}
	for _, t := range trees {
		gather(t)
	}
	for _, lv := range levels {
		cols := colsOf[lv]
		for ci, c := range cols {
			if ci == len(cols)-1 && slots-ci > 1 {
				continue // последнее поле уровня тянется до конца – ширину задают другие уровни
			}
			want := 0
			for _, v := range vals[c] {
				want = max(want, TextPx(v, int64(8), false, "Arial"))
			}
			want += Pad*2 + indent(lv, c)
			titleW := 0
			for _, w := range fields(c.title) {
				titleW = max(titleW, TextPx(w, int64(10), false, "Arial"))
			}
			titleW += Pad * 2
			widths[ci] = min(ColMax, max(widths[ci], want, titleW))
		}
	}
	resW := map[string]int{}
	for _, st := range sets {
		for _, l := range st.leaves {
			path, title := l[0], l[1]
			chars := r.appearance(path, "MinWidth")
			if chars == "" {
				chars = r.appearance(path, "MaxWidth")
			}
			if chars != "" && charsRe.FullMatch(chars) != nil {
				resW[path] = truncInt(py.ParseFloat(chars) * CharPx)
			} else {
				tw := 0
				for _, w := range fields(title) {
					tw = max(tw, TextPx(w, int64(10), false, "Arial"))
				}
				resW[path] = max(84, tw+Pad*2)
			}
		}
	}
	xs := []int{0}
	for _, w := range widths {
		xs = append(xs, xs[len(xs)-1]+w)
	}
	x := xs[len(xs)-1]
	for _, st := range sets {
		st.x0 = x
		for _, l := range st.leaves {
			x += resW[l[0]]
		}
		st.x1 = x
	}

	head := sheet.Style("size", int64(10), "color", Ink, "bg", HeaderBG, "border", Border, "wrap", true)
	headR := sheet.Style("size", int64(10), "color", Ink, "bg", HeaderBG, "border", Border, "wrap", true,
		"align", "right")
	var cells []headCell
	for li, lv := range levels {
		// строка шапки на уровень, ветки – подряд; последний уровень – до низа шапки; у поля группировки – «↓≡»
		rs := 1
		if li == len(levels)-1 {
			rs = headRows - li
		}
		cols := colsOf[lv]
		for ci, c := range cols {
			x1 := xs[ci+1]
			if ci == len(cols)-1 {
				x1 = xs[slots]
			}
			var icon *int
			if c.sort {
				icon = ip(SortIcon)
			}
			cells = append(cells, headCell{li, xs[ci], x1, c.title, head, rs, icon, true})
		}
	}
	for d := 0; d < setRows; d++ {
		// значение группировки колонок – над своими наборами (у соседних с тем же значением – одно)
		si := 0
		for si < len(sets) {
			if len(sets[si].vals) <= d {
				cells = append(cells, headCell{ri: d, x0: sets[si].x0, x1: sets[si].x1, st: head, rs: 1})
				si++
				continue
			}
			sj := si
			for sj+1 < len(sets) && sameVals(sets[sj+1].vals, sets[si].vals, d+1) {
				sj++
			}
			cells = append(cells, headCell{ri: d, x0: sets[si].x0, x1: sets[sj].x1, text: sets[si].vals[d].text,
				st: head, rs: 1})
			si = sj + 1
		}
	}
	var place func(nodes []*resNode, row, x int, top bool) int
	place = func(nodes []*resNode, row, x int, top bool) int {
		for _, node := range nodes {
			switch {
			case node.isField:
				w := resW[node.path]
				st := head
				if top {
					st = headR
				}
				cells = append(cells, headCell{ri: row, x0: x, x1: x + w, text: node.title, st: st, rs: headRows - row})
				x += w
			case node.title != "":
				x0 := x
				x = place(node.children, row+1, x, false)
				cells = append(cells, headCell{ri: row, x0: x0, x1: x, text: node.title, st: head, rs: 1})
			default:
				x = place(node.children, row, x, top)
			}
		}
		return x
	}
	for _, st := range sets {
		place(st.res, setRows, st.x0, true)
	}
	first := len(sheet.Rows)
	rowsH := make([]int, headRows)
	for i := range rowsH {
		rowsH[i] = 1
	}
	for _, c := range cells {
		w := c.x1 - c.x0 - Pad*2
		if c.icon != nil && *c.icon != 0 {
			w -= 18
		}
		rowsH[c.ri] = max(rowsH[c.ri], ceilDiv(LinesIn(c.text, max(10, w), int64(10), false, "Arial"), c.rs))
	}
	for ri := 0; ri < headRows; ri++ {
		sheet.Row(RowPt.Line * int64(rowsH[ri]))
	}
	for _, c := range cells {
		x1 := c.x1
		sheet.Cell(first+c.ri, c.x0, &x1, c.text, c.st, c.rs, c.icon)
	}
	edgeTop := first + headRows
	var edgeX *int
	if slots > 0 {
		edgeX = ip(xs[slots])
	}

	// строки: группировки – фон по уровню оформления, нижний уровень ветки – без фона
	var emit func([]*record)
	emit = func(recs []*record) {
		for _, rec := range recs {
			lv, cols := rec.lv, colsOf[rec.lv]
			var bg, color any
			if !rec.last {
				bg = GroupBG[min(lv.depth, len(GroupBG)-1)]
				color = Ink
			}
			st := []any{"color", color, "bg", bg, "border", Border, "wrap", true}
			type span struct{ x0, x1, ind int }
			spans := make([]span, len(cols))
			for ci, c := range cols {
				x1 := xs[ci+1]
				if ci == len(cols)-1 {
					x1 = xs[slots]
				}
				spans[ci] = span{xs[ci], x1, indent(lv, c)}
			}
			lines := 1
			if len(cols) > 0 {
				lines = 0
				for ci, c := range cols {
					sp := spans[ci]
					lines = max(lines, LinesIn(rec.vals[c], max(10, sp.x1-sp.x0-Pad*2-sp.ind), int64(8), false, "Arial"))
				}
			}
			row := sheet.Row(RowPt.Body * int64(lines))
			for ci, c := range cols {
				sp := spans[ci]
				sheet.CellFields(row, sp.x0, ip(sp.x1), rec.vals[c],
					sheet.Style(append(slices.Clone(st), "indent", sp.ind)...), 1, c.paths, false, rec.idx)
			}
			if len(cols) == 0 && slots > 0 {
				sheet.Cell(row, 0, ip(xs[slots]), "", sheet.Style(st...), 1, nil)
			}
			for si, set := range sets {
				x := set.x0
				for _, l := range set.leaves {
					p := l[0]
					var recs []int
					if rec.idx != nil {
						recs = within(rec.idx, set.idx)
					}
					text := numText(rec.nums[numKey{si, p}], fmtOf[p])
					// сверх оракула: условное оформление «Текст» – у ресурса, который эта группировка считает (у 1С
					// ячейки несчитаемого ресурса оформление не заполняет)
					if base.Ext && rec.idx != nil && (len(rec.lv.fields) == 0 || r.extCalc(p, rec.lv.fields, false)) {
						if t, ok := r.extCAText(rec.lv.el, rec.avail, recs, p, false); ok {
							text = t
						}
					}
					sheet.CellFields(row, x, ip(x+resW[p]), text,
						sheet.Style(append(slices.Clone(st), "align", "right")...), 1, []string{p}, true, recs)
					x += resW[p]
				}
			}
			if len(rec.children) > 0 {
				start := len(sheet.Rows)
				emit(rec.children)
				sheet.Outline = append(sheet.Outline, Group{start, len(sheet.Rows) - 1, lv.depth + 1})
			}
		}
	}
	// сверх оракула (base.Ext): РасположениеОбщихИтогов = Начало – «Итого» под шапкой, как у 1С
	begin := base.Ext && py.Lower(overall) == "begin"
	if !begin {
		for _, t := range trees {
			emit(t)
		}
	}

	// «Итого» – в конце, если общие итоги не выключены (РасположениеОбщихИтогов = Нет); по первой ветке
	anyLeaves := false
	for _, st := range sets {
		anyLeaves = anyLeaves || len(st.leaves) > 0
	}
	if len(trees) > 0 && len(trees[0]) > 0 && anyLeaves && py.Lower(overall) != "none" {
		row := sheet.Row(RowPt.Line)
		x1 := sets[0].x0
		if slots > 0 {
			x1 = xs[slots]
		}
		sheet.Cell(row, 0, ip(x1), "Итого", head, 1, nil)
		for si, set := range sets {
			x := set.x0
			for _, l := range set.leaves {
				p := l[0]
				if r.Data != nil { // итог по всем записям набора (не сумма строк: максимум, среднее)
					all := r.Data.all()
					if base.Ext && r.extScope != nil {
						all = r.extScope
					}
					idx := within(all, set.idx)
					v := r.Data.total(p, idx)
					if base.Ext && !r.extCalc(p, nil, true) {
						v = nil
					}
					text := numText(v, fmtOf[p])
					if base.Ext && r.extCalc(p, nil, true) {
						if t, ok := r.extCAText(nil, r.extOuter, idx, p, true); ok {
							text = t
						}
					}
					sheet.CellFields(row, x, ip(x+resW[p]), text, headR, 1, []string{p}, true, idx)
				} else {
					sum := 0.0
					for _, rec := range trees[0] {
						sum += rec.nums[numKey{si, p}].(float64)
					}
					sheet.CellFields(row, x, ip(x+resW[p]), FmtNumber(sum, fmtOf[p]), headR, 1, []string{p}, true,
						nil)
				}
				x += resW[p]
			}
		}
	}
	if begin {
		for _, t := range trees {
			emit(t)
		}
	}
	return edgeTop, edgeX
}

var charsRe = pyre.MustCompile(`\d+(\.\d+)?`, 0)

// fields – str.split(): слова через пробельные символы.
func fields(s string) []string { return strings.FieldsFunc(s, py.IsSpace) }

func sameVals(a, b []setVal, n int) bool {
	a, b = a[:min(n, len(a))], b[:min(n, len(b))]
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ---------- текст значения параметра ----------

var (
	stdDateRe = pyre.MustCompile(`начало(этого|этой|следующего|следующей|прошлого|прошлой)(дня|недели|декады|месяца|`+
		`квартала|полугодия|года)`, 0)
	stdUnits = map[string]string{"дня": "день", "недели": "неделя", "декады": "декада", "месяца": "месяц",
		"квартала": "квартал", "полугодия": "полугодие", "года": "год"}
	periodRe = pyre.MustCompile(`(\d\d)\.(\d\d)\.(\d{4}) - (\d\d)\.(\d\d)\.(\d{4})`, 0)
)

func sp(s string) *string { return &s }

// ParamTextFn – param_text_fn: текст значения параметра данных в блоке «Параметры:»: из панели формы (текст поля),
// стандартная дата начала – датой от даты сеанса; нет в панели – значение из варианта: перечисление – синоним, булево –
// Да/Нет, стандартный период и дата начала – даты от даты сеанса. session nil – None.
func ParamTextFn(session *base.Date, enum EnumValues) ParamText {
	rt := base.NewRt()
	stdDate := func(variant string, ok bool) *base.Date {
		if session == nil || !ok || variant == "" || variant == "Custom" {
			return nil
		}
		m := stdDateRe.FullMatch(py.Lower(base.Get(base.Bdates, variant, "")))
		if m == nil {
			return nil
		}
		unit := stdUnits[m.Group(2)]
		n := -1
		switch g := m.Group(1); {
		case strings.HasPrefix(g, "эт"):
			n = 0
		case strings.HasPrefix(g, "след"):
			n = 1
		}
		return base.DateOf(base.Bound(unit, base.Shift(unit, base.Pydt(session), n), false))
	}
	show := func(d *base.Date) string {
		return py.Slice(d.S, 6, 8) + "." + py.Slice(d.S, 4, 6) + "." + py.Slice(d.S, 0, 4)
	}
	ymd := func(v string) string { return py.Slice(v, 8, 10) + "." + py.Slice(v, 5, 7) + "." + py.Slice(v, 0, 4) }
	fromXML := func(el *etree.Element) *string {
		if el == nil {
			return nil
		}
		text := py.Strip(el.Text)
		switch xsiLast(el) {
		case "boolean":
			if text == "true" {
				return sp("Да")
			}
			return sp("Нет")
		case "string", "decimal":
			return sp(text)
		case "dateTime":
			if py.Len(text) >= 10 && !strings.HasPrefix(text, "0001") {
				return sp(ymd(text))
			}
			return sp("")
		case "DesignTimeValue":
			parts := strings.Split(text, ".")
			if len(parts) == 3 && (parts[0] == "Перечисление" || parts[0] == "Enum") && enum != nil {
				for _, v := range enum(parts[1]) {
					if v[0] == parts[2] {
						if v[1] != "" {
							return sp(v[1])
						}
						break
					}
				}
				return sp(source.Humanize(parts[2]))
			}
			return nil
		case "StandardBeginningDate":
			v, ok := dcs.Text(el, "variant")
			if d := stdDate(v, ok); d != nil {
				return sp(show(d))
			}
			return nil
		case "StandardPeriod":
			variant := dcs.TextS(el, "variant")
			if variant == "Custom" {
				a, b := dcs.TextS(el, "startDate"), dcs.TextS(el, "endDate")
				if a != "" && b != "" {
					return sp(ymd(a) + " - " + ymd(b))
				}
				return nil
			}
			if session == nil {
				return nil
			}
			a, b, ok := base.PeriodDates(py.Lower(base.Get(base.Periods, variant, "")), session)
			if ok {
				return sp(show(a) + " - " + show(b))
			}
			return nil
		}
		return nil
	}
	availText := func(p *dcs.Setting, el *etree.Element) *string {
		if el == nil || len(p.Avail) == 0 {
			return nil
		}
		v := rt.XmlValue(el)
		var empty base.Value
		t := ""
		if len(p.Types) > 0 {
			t = p.Types[0]
		}
		switch t {
		case "xs:decimal":
			empty = int64(0)
		case "xs:string":
			empty = ""
		case "xs:boolean":
			empty = false
		}
		value := func(a *etree.Element) base.Value {
			if a == nil {
				py.Throw("AttributeError", "'NoneType' object has no attribute 'get'")
			}
			if n, _ := a.Get(dcs.NIL); n == "true" {
				return empty
			}
			return rt.XmlValue(a)
		}
		for _, a := range p.Avail {
			pres, _ := a.Pres.(string)
			if pres != "" && base.Eq(value(a.V), v) {
				return sp(pres)
			}
		}
		return nil
	}
	return func(p *dcs.Setting, u *User) *string {
		var text *string
		if u != nil {
			text = u.Text
		}
		el := p.Value
		// стандартный период и дата начала: поле показывает вариант («Эта неделя»), вывод – даты от даты сеанса
		if el != nil {
			if t := xsiLast(el); t == "StandardBeginningDate" || t == "StandardPeriod" {
				if got := fromXML(el); got != nil && *got != "" {
					return got
				}
			}
		}
		t0 := ""
		if len(p.Types) > 0 {
			t0 = p.Types[0]
		}
		if text != nil {
			switch *text {
			case "Истина", "True":
				if t0 == "xs:boolean" {
					return sp("Да")
				}
			case "Ложь", "False":
				if t0 == "xs:boolean" {
					return sp("Нет")
				}
			}
			if *text != "" && *text != "неизвестно" {
				return text
			}
		}
		if got := availText(p, el); got != nil && *got != "" {
			return got
		}
		return fromXML(el)
	}
}

// Build – build: результат варианта → (данные узла sheet, заметки). session – дата сеанса (nil – сегодня): у отчёта
// без параметра-периода примерные даты – неделя от неё. users nil – нет настроек панели; pt nil – текст из панели.
func Build(schema *dcs.Schema, variant *base.DcVariant, users map[string]*User, metaOf *dcs.MetaOf, enum EnumValues,
	period *[2]base.PyDT, pt ParamText, session *base.PyDT) (*Node, []string) {
	node, notes, _ := BuildFields(schema, variant, users, metaOf, enum, period, pt, session, nil)
	return node, notes
}

// BuildFields – build(..., fields={}, data): ещё карта ячеек данных (Sheet.FieldMap) для объяснения ячейки; data –
// настоящие записи компоновки вместо примерных значений («Сформировать» по базе; variant.Settings – тогда с правками кода
// отчёта), nil – примерные.
func BuildFields(schema *dcs.Schema, variant *base.DcVariant, users map[string]*User, metaOf *dcs.MetaOf,
	enum EnumValues, period *[2]base.PyDT, pt ParamText, session *base.PyDT, data *Data) (*Node, []string,
	*py.Dict[string, FieldCell]) {
	settings := variant.Settings
	parsed := dcs.ParseSettings(settings, schema)
	if pt == nil {
		pt = func(_ *dcs.Setting, u *User) *string {
			if u == nil {
				return nil
			}
			return u.Text
		}
	}
	if users == nil {
		users = map[string]*User{}
	}
	if period == nil {
		// период отчёта для примерных дат – первый параметр-период с датами (как его выведет «Параметры:»)
		for _, p := range parsed.Params {
			var u *User
			if p.ID != "" {
				u = users[p.ID]
			}
			s := ""
			if t := pt(p, u); t != nil {
				s = *t
			}
			if m := periodRe.FullMatch(s); m != nil {
				d := func(y, mo, dd int) base.PyDT {
					return base.NewPyDT(atoi(m.Group(y)), atoi(m.Group(mo)), atoi(m.Group(dd)), 0, 0, 0)
				}
				period = &[2]base.PyDT{d(3, 2, 1), d(6, 5, 4)}
				break
			}
		}
	}
	var start base.PyDT
	if session != nil {
		start = *session
	} else {
		now := time.Now()
		start = base.NewPyDT(now.Year(), int(now.Month()), now.Day(), 0, 0, 0)
	}
	sm := &Samples{Enum: enum}
	if metaOf != nil {
		sm.Meta = metaOf.Of
	}
	if period != nil {
		sm.Period = *period
	} else {
		sm.Period = [2]base.PyDT{start, start.AddDays(6)}
	}
	res := NewResult(schema, users, sm, pt, data)
	op := OutputParams(settings)
	res.gap()
	raw := opGet(op, "title", "")
	if raw == "" {
		raw = opGet(op, "заголовок", "")
	}
	if title := Placeholder(raw); title != "" && opGet(op, "titleoutput", "Auto") != "DontOutput" {
		res.textRow(title, 18, true, RowPt.Title)
		res.gap()
	}
	if opGet(op, "dataparametersoutput", "Auto") != "DontOutput" {
		res.params(parsed)
	}
	if data == nil {
		res.fixed = res.fixedValues(parsed)
	} else {
		res.fixed = map[string]string{}
	}
	if opGet(op, "filteroutput", "Auto") != "DontOutput" {
		res.filters(parsed)
	}
	if res.structure(parsed, settings) == 0 {
		res.Notes = append(res.Notes, "в структуре варианта нет выводимых элементов")
	}
	fields := res.Sheet.FieldMap()
	return res.Sheet.ToNode(res.fix), res.Notes, fields
}

// atoi – int(цифры) (в т.ч. не ASCII: \d Python).
func atoi(s string) int {
	n := parseIntPy(s)
	return int(n.Int64())
}
