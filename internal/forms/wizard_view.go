// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/wizard.py (открытая вкладка, место элементов на холсте и что видно: page_tree, View)
package forms

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

// treeAt – место элемента по дереву Form.xml (page_tree): цепочка (группа страниц, страница) от корня, предки, в
// меню, таблица (пусто – не колонка).
type treeAt struct {
	chain   [][2]string
	parents []string
	menu    bool
	table   string
}

// tagMid – c.tag.split("}")[1]: тег без пространства имён (без него – IndexError, как у Python).
func tagMid(el *etree.Element) string {
	parts := strings.Split(el.Tag, "}")
	if len(parts) < 2 {
		py.Throw("IndexError", "list index out of range")
	}
	return parts[1]
}

// tagLast – el.tag.split("}")[-1].
func tagLast(el *etree.Element) string { return el.Tag[strings.LastIndexByte(el.Tag, '}')+1:] }

// nameKey – имя элемента FormSpec ключом сравнения с деревом Form.xml: None – noName.
func nameKey(v any) string {
	if v == nil {
		return noName
	}
	return pyStr(v)
}

// ElementNames – element_names: имя элемента Form.xml у узлов сборки: {id узла: имя}. Узлы поля (подпись, поле,
// подсказка), таблицы, группы и страниц – с именем своего элемента; кнопки панелей и подсветка изменений – без него.
func ElementNames(trace D) D {
	out := newD()
	for _, t := range items(or(get(trace, "nodes"), newL())) {
		p := items(idx(t, "path"))
		if len(p) == 0 {
			continue
		}
		switch pyStr(idx(t, "type")) {
		case "primaryAction", "secondaryAction", "transparent":
			continue
		}
		out.Set(pyStr(idx(t, "id")), p[len(p)-1])
	}
	return out
}

// ---------- открытая вкладка и что видно ----------

// specPages – _spec_pages: группы страниц FormSpec (видимые) – ссылки на сами элементы.
func specPages(spec D) []D {
	var out []D
	var walk func(its any)
	walk = func(its any) {
		for _, it := range items(its) {
			d, ok := it.(D)
			if !ok || d == nil {
				continue
			}
			if d.Has("pages") {
				out = append(out, d)
				for _, p := range items(idx(d, "pages")) {
					walk(get(p, "items"))
				}
			}
			for _, k := range []string{"row", "col", "items"} {
				walk(get(d, k))
			}
		}
	}
	walk(get(spec, "body"))
	walk(get(spec, "footer"))
	return out
}

// поля, которые показывают пример значения: вид формы (отчёт, обработка) или способ открытия записанного объекта
var (
	exampleKinds = []string{"Report", "DataProcessor"}
	exampleOpen  = []string{"existing", "basis", "copy"}
	stdExamples  = map[string]string{"номер": "0000-000001", "number": "0000-000001", "код": "000000001",
		"code": "000000001"}
)

// ptype – типы значения пути данных и знаков после запятой у числа (nil – None).
type ptype struct {
	ts   []string
	frac *int
}

var (
	reDefinedType = pyre.MustCompile(`cfg:DefinedType\.(\w+)`, 0)
	reDTFraction  = pyre.MustCompile(`<v8:FractionDigits>(\d+)</v8:FractionDigits>`, 0)
	reDTType      = pyre.MustCompile(`<v8:Type>([^<]+)</v8:Type>`, 0)
)

// digitsInt – int(s) у строки из цифр (s.isdigit()), иначе nil.
func digitsInt(s string) *int {
	if s == "" {
		return nil
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return nil
		}
		n = n*10 + int(r-'0')
	}
	return &n
}

// pathTypes – _path_types: путь данных поля → (типы значения, знаков после запятой у числа): реквизит формы
// (Form.xml) и реквизит объекта через основной реквизит («Объект.Организация»); определяемый тип – типы из его
// описания.
func pathTypes(xml string, m *meta.Meta, repo canvasRepoI) map[string]ptype {
	root := parseXML(xml)
	out := map[string]ptype{}
	var order []string
	main := ""
	hasMain := false
	if attrs := root.Find(F + "Attributes"); attrs != nil {
		for _, a := range attrs.Children {
			n := elName(a)
			if fx(a, "MainAttribute") == "true" {
				main, hasMain = n, true
			}
			var ts []string
			for x := range a.Iter("") {
				if strings.HasSuffix(x.Tag, "}Type") && py.Strip(x.Text) != "" {
					ts = append(ts, py.Strip(x.Text))
				}
			}
			var frac *int
			for x := range a.Iter("") {
				if strings.HasSuffix(x.Tag, "}FractionDigits") {
					frac = digitsInt(x.Text)
					break
				}
			}
			if named(n) && len(ts) > 0 {
				if _, ok := out[n]; !ok {
					order = append(order, n)
				}
				out[n] = ptype{ts, frac}
			}
		}
	}
	if hasMain && named(main) {
		for n, at := range m.Attrs.All() {
			k := main + "." + n
			if _, ok := out[k]; ok || len(at.Types) == 0 {
				continue
			}
			order = append(order, k)
			out[k] = ptype{at.Types, at.Fraction}
		}
	}
	for _, k := range order {
		out[k] = expandDefined(out[k], repo)
	}
	return out
}

// canvasRepoI – то, что мастеру нужно от конфигурации для определяемых типов (nil – repo None).
type canvasRepoI interface {
	DefinedType(name string) (string, bool, error)
}

func expandDefined(p ptype, repo canvasRepoI) ptype {
	if len(p.ts) == 0 || repo == nil {
		return p
	}
	m := reDefinedType.FullMatch(p.ts[0])
	if m == nil {
		return p
	}
	var x string
	if catchPy(func() {
		v, _, err := repo.DefinedType(m.Group(1))
		if err != nil {
			raise(err)
		}
		x = v
	}) != nil {
		return p // тип не прочитан: пример не придумывается
	}
	frac := p.frac
	if f := reDTFraction.Search(x); f != nil {
		frac = digitsInt(f.Group(1))
	}
	var ts []string
	for _, g := range reDTType.FindIter(x) {
		ts = append(ts, g.Group(1))
	}
	if len(ts) == 0 {
		ts = p.ts
	}
	return ptype{ts, frac}
}

// ApplyPages – apply_pages: открытая вкладка из ответов (page:<Группа страниц>) → текущая страница группы в FormSpec.
// Код формы заново не исполняется: пользователь переключил закладку уже открытой формы.
func ApplyPages(spec, answers D) {
	for _, g := range specPages(spec) {
		want, ok := orD(answers).Get("page:" + pyStr(get(g, "name")))
		if !ok {
			want = nil
		}
		for i, p := range items(idx(g, "pages")) {
			if pyEq(get(p, "name"), want) {
				g.Set("active", i)
				break
			}
		}
	}
}

// moreOnly – _more_only: кнопку платформа выводит только в «Еще» – на панели её не видно.
func moreOnly(el *etree.Element) bool {
	return fx(el, "OnlyInAllActions") == "true" || fx(el, "LocationInCommandBar") == "InAdditionalSubmenu"
}

var treeParts = map[string]bool{"AutoCommandBar": true, "ContextMenu": true, "ExtendedTooltip": true,
	"SearchStringAddition": true, "ViewStatusAddition": true, "SearchControlAddition": true}

// pageTree – page_tree: где элемент формы по дереву Form.xml, скрытые тоже: {имя: (цепочка страниц, предки, в меню,
// таблица)}. Цепочка – пары (группа страниц, страница) от корня; у самой страницы – цепочка её группы; предки – имена
// элементов, внутри которых он лежит; в меню – элемента на форме не видно: кнопка контекстного меню, пункт подменю и
// кнопка только в «Еще»; таблица – имя таблицы, в которой он лежит (колонка).
func pageTree(xml string) map[string]treeAt {
	out := map[string]treeAt{}
	var walk func(el *etree.Element, chain [][2]string, parents []string, menu bool, table string)
	walk = func(el *etree.Element, chain [][2]string, parents []string, menu bool, table string) {
		for _, c := range el.Children {
			tag := tagMid(c)
			if tag == "ChildItems" {
				for _, k := range c.Children {
					name, ktag := elName(k), tagMid(k)
					if named(name) {
						out[name] = treeAt{chain, parents, menu || moreOnly(k), table}
					}
					inner := chain
					if ktag == "Page" {
						inner = append(slices.Clone(chain), [2]string{elName(el), name})
					}
					ps := parents
					if named(name) {
						ps = append(slices.Clone(parents), name)
					}
					tb := table
					if ktag == "Table" {
						tb = orName(name)
					}
					walk(k, inner, ps, menu || ktag == "Popup", tb)
				}
			} else if treeParts[tag] {
				sub := menu || tag == "ContextMenu"
				cn := elName(c)
				if named(cn) {
					out[cn] = treeAt{chain, parents, sub, table}
				}
				ps := parents
				if named(cn) {
					ps = append(slices.Clone(parents), cn)
				}
				walk(c, chain, ps, sub, table)
			}
		}
	}
	walk(parseXML(xml), nil, nil, false, "")
	return out
}

// specTables – _spec_tables: {имя таблицы: число колонок} FormSpec.
func specTables(spec D) map[string]int {
	out := map[string]int{}
	var walk func(its any)
	walk = func(its any) {
		for _, it := range items(its) {
			d, ok := it.(D)
			if !ok || d == nil {
				continue
			}
			if truthy(get(d, "table")) && isL(get(d, "columns")) {
				out[pyStr(idx(d, "table"))] = len(items(idx(d, "columns")))
			}
			for _, k := range []string{"row", "col", "items"} {
				walk(get(d, k))
			}
			for _, p := range items(or(get(d, "pages"), newL())) {
				walk(get(p, "items"))
			}
		}
	}
	walk(get(spec, "body"))
	walk(get(spec, "footer"))
	return out
}

// hiddenNames – {h["name"] for h in spec.get("auto_hidden") or []}.
func hiddenNames(spec D) map[string]bool {
	out := map[string]bool{}
	for _, h := range items(or(get(spec, "auto_hidden"), newL())) {
		out[nameKey(idx(h, "name"))] = true
	}
	return out
}

// TableColumns – table_columns: колонки таблиц на холсте по именам элементов Form.xml: {колонка: [x, y, w, h, на
// неактивной вкладке]}, None – колонка не нарисована: таблица шире формы показывает первые колонки и «...». Порядок –
// из Form.xml, как колонки собирает formxml: без скрытых, группы колонок раскрыты. Число не сошлось с колонками
// FormSpec – таблицу пропускаем.
func TableColumns(xml string, spec D, its D) D {
	out := newD()
	if xml == "" {
		return out
	}
	hidden := hiddenNames(spec)
	counts := specTables(spec)
	for tab := range parseXML(xml).Iter(F + "Table") {
		tn := elName(tab)
		rec := newD() // items.get(name) or {}
		if named(tn) || tn == "" {
			rec = orD(get(its, tn))
		}
		if !truthy(get(rec, "columns")) {
			continue
		}
		var order []string
		var walk func(ci *etree.Element)
		walk = func(ci *etree.Element) {
			if ci == nil {
				return
			}
			for _, c := range ci.Children {
				if hidden[elName(c)] {
					continue
				}
				tag := tagMid(c)
				if tag == "ColumnGroup" {
					walk(c.Find(F + "ChildItems"))
				} else if fx(c, "DataPath") != "" || tag == "InputField" || tag == "LabelField" || tag == "CheckBoxField" {
					order = append(order, elName(c))
				}
			}
		}
		walk(tab.Find(F + "ChildItems"))
		cnt, ok := counts[tn]
		if !ok || len(order) != cnt {
			continue
		}
		var drawn []any
		for _, c := range items(idx(rec, "columns")) {
			if !pyEq(pyIndex(c, 0), "\u2026") {
				drawn = append(drawn, c)
			}
		}
		grid := or(get(rec, "grid"), idx(rec, "rect"))
		hid := 0
		if truthy(get(rec, "hidden")) {
			hid = 1
		}
		for i, n := range order {
			if i < len(drawn) {
				out.Set(n, newL(pyIndex(drawn[i], 1), pyIndex(grid, 1), pyIndex(drawn[i], 2), pyIndex(grid, 3), hid))
			} else {
				out.Set(n, nil)
			}
		}
	}
	return out
}

// buttonTitles – _button_titles: заголовки кнопок Form.xml {имя: текст}, как их выбирает formxml: заголовок кнопки,
// команды формы, стандартной команды; без заголовка – нет.
func buttonTitles(root *etree.Element) D {
	commands := map[string]string{}
	for c := range root.Iter(F + "Command") {
		commands[elName(c)] = meta.Content(c.Find(F + "Title"))
	}
	out := newD()
	for el := range root.Iter(F + "Button") {
		name := elName(el)
		cmd := fx(el, "CommandName")
		title := meta.Content(el.Find(F + "Title"))
		if title == "" && strings.HasPrefix(cmd, "Form.Command.") {
			title = commands[lastDot(cmd)]
		}
		if title == "" && strings.Contains(cmd, "StandardCommand.") {
			title = stdCommands[lastDot(cmd)]
		}
		if named(name) && title != "" {
			out.Set(name, title)
		}
	}
	for el := range root.Iter(F + "Popup") {
		title := meta.Content(el.Find(F + "Title"))
		if named(elName(el)) && title != "" {
			out.Set(elName(el), title)
		}
	}
	return out
}

var reFormPrefix = pyre.MustCompile(`^Форма(?=[А-ЯЁ])`, 0)

// ButtonPlaces – button_places: кнопки командных панелей по именам элементов Form.xml: {кнопка: [x, y, w, h, на
// неактивной вкладке]}, None – кнопка не нарисована: не влезла в панель и ушла в «Еще». Имя – по тексту, как его
// выбирает formxml; подменю на панели – так же. Не нашлась ни на панели, ни в «Еще» – пропускаем.
func ButtonPlaces(xml string, spec D, buttons []any, tree map[string]treeAt) D {
	out := newD()
	if xml == "" {
		return out
	}
	root := parseXML(xml)
	hidden := hiddenNames(spec)
	titles := buttonTitles(root)
	used := map[int]bool{}
	var els []*etree.Element
	for el := range root.Iter(F + "Button") {
		els = append(els, el)
	}
	for el := range root.Iter(F + "Popup") {
		els = append(els, el)
	}
	for _, el := range els {
		name := elName(el)
		at, ok := tree[name]
		if !named(name) || hidden[name] || !ok || at.menu {
			continue // скрыта, в контекстном меню, подменю или «Еще» – на панели её нет
		}
		popup := el.Tag == F+"Popup"
		title := gets(titles, name)
		if title == "" {
			if popup {
				title = humanize(name)
			} else {
				title = humanize(reFormPrefix.Sub("", name, 0))
			}
		}
		var bar []int
		for i, b := range buttons {
			w := get(b, "where")
			if at.table != "" {
				if pyEq(w, at.table) {
					bar = append(bar, i)
				}
			} else if pyEq(w, "form") || pyEq(w, "body") {
				bar = append(bar, i)
			}
		}
		hit := -1
		for _, i := range bar {
			if !used[i] && (pyEq(idx(buttons[i], "text"), title) || pyEq(idx(buttons[i], "note"), title)) {
				hit = i
				break
			}
		}
		if hit >= 0 {
			used[hit] = true
			b := buttons[hit]
			rect := slices.Clone(items(idx(b, "rect")))
			hid := 0
			if truthy(get(b, "hidden")) {
				hid = 1
			}
			out.Set(name, newL(append(rect, hid)...))
			continue
		}
		for _, i := range bar {
			if !pyEq(idx(buttons[i], "text"), "Еще") {
				continue
			}
			note := pyStr(or(idx(buttons[i], "note"), ""))
			parts := strings.SplitN(note, ": ", 2)
			if slices.Contains(strings.Split(parts[len(parts)-1], ", "), title) {
				out.Set(name, nil)
				break
			}
		}
	}
	return out
}

var (
	indirectWhy = []string{"внутри скрытого", "в группе нет видимых", "на странице не осталось", "нет видимых страниц"}
	// скрыт так, что видимость из кода и оформления его не покажет (formxml.hidden_reason)
	overrideWhy = []string{"скрыт у пользователя", "выключена опция"}
	// свойство из журнала (links) → что решено у элемента (canvas.form_inputs, decided): только то, что рисует редактор
	drawnProps = map[string]string{"видимость": "visible", "заголовок": "title", "текущаястраница": "page",
		"отображениестраниц": "switch", "свернута": "collapsed", "ca:видимость": "visible", "ca:текст": "text"}
)

// WizView – что пользователь видит на форме: открытые страницы, место элементов по Form.xml и почему скрыты (View
// Python). decided – что код и оформление решили у элементов ({свойство: [элементы]}, nil – None), unknown – чью
// видимость решают неизвестные данные, answered – группы страниц, где вкладку выбрал пользователь, undrawn –
// колонки и кнопки, которых на холсте нет, foLists – списки опций элементов со значениями (nil – None).
type WizView struct {
	decided  map[string]map[string]bool
	unknown  map[string]bool
	answered map[string]bool
	undrawn  map[string]bool
	foLists  D
	tree     map[string]treeAt
	bound    map[string][]string
	tags     map[string]string
	tagOrder []string
	untitled map[string]bool
	open     map[[2]string]bool
	why      map[string]string
	groups   []D
}

func setOf(v any) map[string]bool {
	out := map[string]bool{}
	for _, x := range items(v) {
		out[nameKey(x)] = true
	}
	return out
}

// newWizView – View(xml, spec, decided, unknown, answered, undrawn, fo_lists).
func newWizView(xml string, spec D, decided any, unknown any, answered []string, undrawn []string, foLists any) *WizView {
	v := &WizView{unknown: setOf(unknown), answered: map[string]bool{}, undrawn: map[string]bool{}, foLists: asD(foLists),
		tree: map[string]treeAt{}, bound: map[string][]string{}, tags: map[string]string{},
		untitled: map[string]bool{}, open: map[[2]string]bool{}, why: map[string]string{}}
	if d, ok := decided.(D); ok && d != nil {
		v.decided = map[string]map[string]bool{}
		for k, x := range d.All() {
			v.decided[k] = setOf(x)
		}
	}
	for _, a := range answered {
		v.answered[a] = true
	}
	for _, u := range undrawn {
		v.undrawn[u] = true
	}
	if xml != "" {
		v.tree = pageTree(xml)
		// путь данных → элементы с ним (скрытые тоже): где видно значение реквизита
		for el := range parseXML(xml).Iter("") {
			name := elName(el)
			if named(name) {
				// элементы формы идут в Form.xml раньше реквизитов и команд с теми же именами
				if _, ok := v.tags[name]; !ok {
					v.tags[name] = tagLast(el)
					v.tagOrder = append(v.tagOrder, name)
				}
				if fx(el, "ShowTitle") == "false" {
					v.untitled[name] = true // заголовок на форме не показан
				}
			}
			if dp := fx(el, "DataPath"); dp != "" && named(name) {
				k := py.Strip(dp)
				v.bound[k] = append(v.bound[k], name)
			}
		}
	}
	for _, g := range specPages(spec) {
		pages := items(idx(g, "pages"))
		if len(pages) == 0 {
			continue
		}
		p := pyIndex(idx(g, "pages"), jint(getOr(g, "active", 0)))
		v.open[[2]string{nameKey(get(g, "name")), nameKey(get(p, "name"))}] = true
	}
	for _, h := range items(or(get(spec, "auto_hidden"), newL())) {
		v.why[nameKey(idx(h, "name"))] = pyStr(or(get(h, "why"), ""))
	}
	v.groups = specPages(spec)
	return v
}

// ValueFields – value_fields: поля, в которых видно значение реквизита: путь данных элемента – ровно этот, элемент не
// скрыт и на виду; поле документа, картинки, диаграммы – не в счёт. Без дерева формы – ok = false: неизвестно.
func (v *WizView) ValueFields(path string) ([]string, bool) {
	if len(v.tree) == 0 {
		return nil, false
	}
	out := []string{}
	for _, n := range v.bound[path] {
		if _, hid := v.why[n]; !hid && v.placed(n, nil) && !docFieldTags[v.tags[n]] {
			out = append(out, n)
		}
	}
	return out, true
}

func (v *WizView) at(name string) treeAt { return v.tree[name] }

func (v *WizView) onOpen(name string) bool {
	for _, c := range v.at(name).chain {
		if !v.open[c] {
			return false
		}
	}
	return true
}

// placed – элемент на виду, если его не скрыли: не из дерева формы – место неизвестно, считается на виду. names –
// элементы, которые решает сам параметр: группа, скрытая им же, не мешает.
func (v *WizView) placed(n string, names map[string]bool) bool {
	at, ok := v.tree[n]
	if !ok {
		return true
	}
	if at.menu || v.undrawn[n] || !v.onOpen(n) {
		return false // контекстное меню, подменю, «Еще», колонка за «...» или элемент другой вкладки
	}
	for _, a := range at.parents {
		if names[a] {
			continue
		}
		if w := v.why[a]; w != "" && !hasPrefixAny(w, indirectWhy...) {
			return false
		}
	}
	return true
}

// changes – параметр меняет у элемента n то, что видно: props – свойства связи из журнала ("?" – без свойства);
// openValue – значение параметра неизвестно.
func (v *WizView) changes(n string, props []any, names map[string]bool, openValue bool) bool {
	if !v.placed(n, names) {
		return false
	}
	for _, pv := range props {
		p := pyStr(pv)
		if p == "?" {
			if v.decided == nil || v.inDecided(n) || (openValue && v.unknown[n]) {
				return true
			}
			continue
		}
		key, ok := drawnProps[p]
		if !ok || (strings.HasPrefix(p, "ca:") && v.at(n).table != "") {
			continue
		}
		done := v.decided != nil && v.decided[key][n]
		why, hasWhy := v.why[n]
		if key == "visible" && hasPrefixAny(why, overrideWhy...) {
			continue // скрыт опцией или настройкой пользователя: видимость из кода его не покажет
		}
		switch {
		case key == "visible" && strings.HasPrefix(p, "ca:"):
			// оформление только скрывает: скрыло – параметр покажет, не скрыло и элемент виден – спрячет
			if (v.unknown[n] && openValue) || (!v.unknown[n] && (why == "" || strings.HasPrefix(why, "условное оформление"))) {
				return true
			}
		case key == "visible":
			// видимость не вычислена (решают и данные): переворот известного входа из её условия может её решить
			if done || v.unknown[n] {
				return true
			}
		case !hasWhy && (done || openValue) && !(key == "page" && v.answered[n]):
			return true
		}
	}
	return false
}

func (v *WizView) inDecided(n string) bool {
	for _, s := range v.decided {
		if s[n] {
			return true
		}
	}
	return false
}

// foChanges – fo_changes: опция на элементе формы меняет видимое, если её переворот меняет итог списков опций
// элемента, а элемент на виду и его не скрыло другое. Без списков – показан или скрыт одной этой опцией.
func (v *WizView) foChanges(n, option string, names map[string]bool) bool {
	if !v.placed(n, names) {
		return false
	}
	opt := py.Lower(option)
	why, hasWhy := v.why[n]
	if hasWhy && !strings.HasPrefix(why, "выключена опция: ") {
		return false
	}
	if v.foLists == nil {
		if !hasWhy {
			return true
		}
		parts := strings.SplitN(why, ": ", 2)
		if len(parts) < 2 {
			py.Throw("IndexError", "list index out of range")
		}
		xs := strings.Split(parts[1], ",")
		return len(xs) == 1 && py.Lower(py.Strip(xs[0])) == opt
	}
	lists := items(or(get(v.foLists, n), newL()))
	found := false
	for _, lst := range lists {
		for _, x := range items(lst) {
			if py.Lower(pyStr(pyIndex(x, 0))) == opt {
				found = true
			}
		}
	}
	if !found {
		return false // опция не в списках элемента (элемент её только читает в коде)
	}
	visible := func(flip bool) bool {
		for _, lst := range lists {
			any1 := false
			for _, x := range items(lst) {
				o, on := pyStr(pyIndex(x, 0)), pyIndex(x, 1)
				if !pyEq(on, flip && py.Lower(o) == opt) {
					any1 = true
					break
				}
			}
			if !any1 {
				return false
			}
		}
		return true
	}
	return visible(false) != visible(true)
}

// effects – элементы, которые параметр меняет на виду: links – {элемент: [свойства]} из журнала; loose – элементы с
// опцией option в Form.xml (их видимость опция решает всегда).
func (v *WizView) effects(links D, openValue bool, option string, loose []string) map[string]bool {
	names := map[string]bool{}
	for _, n := range links.Keys() {
		names[n] = true
	}
	for _, n := range loose {
		names[n] = true
	}
	out := map[string]bool{}
	for n, props := range links.All() {
		if v.changes(n, items(props), names, openValue) {
			out[n] = true
		}
	}
	for _, n := range loose {
		if v.foChanges(n, option, names) {
			out[n] = true
		}
	}
	return out
}

// viewTab – группа страниц с закладками и заголовок страницы-владельца.
type viewTab struct {
	g     D
	owner string
}

// tabs – группы страниц с закладками, видимые на открытой вкладке.
func (v *WizView) tabs() []viewTab {
	titles := map[string]string{}
	for _, g := range v.groups {
		for _, p := range items(idx(g, "pages")) {
			titles[nameKey(get(p, "name"))] = pyStr(or(get(p, "title"), ""))
		}
	}
	var out []viewTab
	for _, g := range v.groups {
		if truthy(get(g, "switch")) || len(items(idx(g, "pages"))) < 2 || !truthy(get(g, "name")) ||
			!v.onOpen(pyStr(idx(g, "name"))) {
			continue
		}
		chain := v.at(pyStr(idx(g, "name"))).chain
		owner := ""
		if len(chain) > 0 {
			owner = titles[chain[len(chain)-1][1]]
		}
		out = append(out, viewTab{g, owner})
	}
	return out
}
