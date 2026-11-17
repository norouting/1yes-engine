// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/wizard.py (план вопросов мастера: make_plan, данные примера, переключатели видимости)
package forms

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// knownValue – _known: известно ли значение параметра: «неизвестно» – нет; «заполнено» у перечисления, булева, числа
// – нет (каким – неизвестно), у ссылки, строки, даты – да.
func knownValue(v any, kind any) bool {
	d, ok := v.(D)
	if !ok || d == nil {
		return v != nil
	}
	if pyEq(get(d, "text"), "неизвестно") {
		return false
	}
	if pyEq(get(d, "text"), "заполнено") {
		switch kind {
		case "enum", "bool", "num", "any":
			return false
		}
	}
	return true
}

// объект права (ПравоДоступа(Право, Вид.Имя)) словами: каталог выгрузки и вид после «на»
var rightKinds = map[string][2]string{
	"Справочник": {"Catalogs", "справочник"}, "Документ": {"Documents", "документ"}, "Отчет": {"Reports", "отчёт"},
	"Обработка": {"DataProcessors", "обработку"}, "РегистрСведений": {"InformationRegisters", "регистр сведений"},
	"РегистрНакопления":      {"AccumulationRegisters", "регистр накопления"},
	"РегистрБухгалтерии":     {"AccountingRegisters", "регистр бухгалтерии"},
	"РегистрРасчета":         {"CalculationRegisters", "регистр расчета"},
	"ПланВидовХарактеристик": {"ChartsOfCharacteristicTypes", "план видов характеристик"},
	"ПланСчетов":             {"ChartsOfAccounts", "план счетов"},
	"ПланВидовРасчета":       {"ChartsOfCalculationTypes", "план видов расчета"},
	"БизнесПроцесс":          {"BusinessProcesses", "бизнес-процесс"}, "Задача": {"Tasks", "задачу"},
	"ПланОбмена": {"ExchangePlans", "план обмена"}, "Перечисление": {"Enums", "перечисление"},
	"ЖурналДокументов": {"DocumentJournals", "журнал документов"}, "ОбщаяФорма": {"CommonForms", "общую форму"},
	"Константа": {"Constants", "константу"},
}

var (
	reRoleAvail   = pyre.MustCompile(`РольДоступна\((.+)\)`, 0)
	reAccessRight = pyre.MustCompile(`ПравоДоступа\(([^,]+),\s*(.+)\)`, 0)
	reSynItems    = pyre.MustCompile(`<v8:lang>([^<]*)</v8:lang>\s*<v8:content>([^<]*)</v8:content>`, 0)
)

// synonymOf – _synonym: синоним объекта метаданных из его XML (русский, иначе первый).
func synonymOf(mdXML string) string {
	if mdXML == "" {
		return ""
	}
	part := mdXML
	if _, after, ok := strings.Cut(part, "<Synonym>"); ok {
		part = after
	}
	part, _, _ = strings.Cut(part, "</Synonym>")
	its := reSynItems.FindAllGroups(part)
	for _, it := range its {
		if it[0] == "ru" {
			return it[1]
		}
	}
	if len(its) > 0 {
		return its[0][1]
	}
	return ""
}

// rightTitles – _right_titles: {имя проверки прав: подпись} – синонимами, как их видит пользователь в конфигураторе.
func rightTitles(repo *source.Repo, rights any) map[string]string {
	synonym := func(rel string) (out string) {
		catchPy(func() {
			x, _, err := repo.Read(rel, "")
			if err != nil {
				raise(err)
			}
			out = synonymOf(x)
		}, "SourceError")
		return out
	}
	one := func(r any) string {
		name := pyStr(idx(r, "name"))
		if m := reRoleAvail.FullMatch(name); m != nil {
			role := py.Strip(m.Group(1))
			s := ""
			if role != "?" {
				s = synonym("Roles/" + role + ".xml")
			}
			if s == "" {
				s = humanize(role)
			}
			return "Роль «" + s + "»"
		}
		m := reAccessRight.FullMatch(name)
		if m == nil {
			return rightLabel(name, nil)
		}
		right, what := humanize(py.Strip(m.Group(1))), py.Strip(m.Group(2))
		kind, obj, _ := strings.Cut(what, ".")
		var target string
		rk, isKind := rightKinds[kind]
		switch {
		case what == "?":
			target = "объект формы"
		case py.Lower(what) == "метаданные":
			target = "конфигурацию"
		case isKind && obj != "":
			s := synonym(rk[0] + "/" + obj + ".xml")
			if s == "" {
				s = humanize(obj)
			}
			target = rk[1] + " «" + s + "»"
		default:
			target = what
		}
		return "Право «" + right + "» на " + target
	}
	rows := items(rights)
	got, _ := source.Pmap(rows, func(r any) (string, error) { return one(r), nil })
	out := map[string]string{}
	for i, r := range rows {
		out[pyStr(idx(r, "name"))] = got[i]
	}
	return out
}

// rightLabel – _right_label: подпись проверки прав без синонимов.
func rightLabel(name string, titles map[string]string) string {
	if t, ok := titles[name]; ok {
		return t
	}
	if m := reRoleAvail.FullMatch(name); m != nil {
		return "Роль «" + humanize(py.Strip(m.Group(1))) + "»"
	}
	if m := reAccessRight.FullMatch(name); m != nil {
		what := py.Strip(m.Group(2))
		if what == "?" {
			what = "объект формы"
		}
		return "Право «" + humanize(py.Strip(m.Group(1))) + "» на " + what
	}
	if strings.HasPrefix(name, "ПривилегированныйРежим") {
		return "Привилегированный режим"
	}
	return name
}

// constTypes – _const_types: тип значения константы из её описания → тип вопроса, как у реквизита. Не прочитан или
// составной – нет.
func constTypes(repo *source.Repo, consts any) map[string]D {
	one := func(r any) D {
		var t D
		if catchPy(func() {
			ts := must(repo.ConstantTypes(pyStr(idx(r, "name"))))
			t = rt.InputType(ts)
			if pyEq(get(t, "kind"), "enum") {
				t.Set("values", enumList(EnumValuesOf(repo, pyStr(idx(t, "enum")))))
			}
		}) != nil {
			return nil // тип не прочитан: вопрос прежний
		}
		if pyEq(get(t, "kind"), "any") {
			return nil
		}
		return t
	}
	rows := items(consts)
	got, _ := source.Pmap(rows, func(r any) (D, error) { return one(r), nil })
	out := map[string]D{}
	for i, r := range rows {
		if truthy(got[i]) {
			out[pyStr(idx(r, "name"))] = got[i]
		}
	}
	return out
}

// planArgs – необязательные аргументы make_plan.
type planArgs struct {
	blockers    []D
	view        *WizView
	compared    map[cmpKey][]any
	service     map[string]bool
	choices     map[string]L
	owners      map[string]*dataOwner
	answers     D
	constTypes  map[string]D
	rightTitles map[string]string
}

var openParams = []string{"основание", "значениекопирования"}

// KnownFO – KNOWN_FO: откуда значение опции словами пользователя.
var KnownFO = map[string]string{"снимок инфобазы": "как в вашей базе", "профиль конфигурации": "как в типовой базе",
	"задана в холсте": "задано вами"}

type wizStep struct{ id, title, short, question, hint string }

// разделы панели мастера: id, title, short, заголовок раздела, зачем он
var wizSteps = []wizStep{
	{"open", "Открытие", "Открытие", "Открытие", ""},
	{"data", "Данные", "Данные", "Данные", "Реквизиты, от которых зависит, что видно на форме."},
	{"fo", "Настройки", "Опции", "Функциональные опции",
		"Что включено в конфигураторе: выключенная опция прячет свои элементы."},
	{"rights", "Пользователь", "Права", "Права пользователя", "От прав того, кто открыл форму, зависит, что на ней видно."},
}

func cmpBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case !a:
		return -1
	}
	return 1
}

func cmpNum(a, b any) int {
	x, y := num(a).V, num(b).V
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

// rankMain – _rank_main: (-impact, -reads, label).
func rankMain(a, b D) int {
	if c := cmpNum(idx(b, "impact"), idx(a, "impact")); c != 0 {
		return c
	}
	if c := cmpNum(idx(b, "reads"), idx(a, "reads")); c != 0 {
		return c
	}
	return strings.Compare(pyStr(idx(a, "label")), pyStr(idx(b, "label")))
}

// rankMore – _rank_more: (not cond, -reads, label).
func rankMore(a, b D) int {
	if c := cmpBool(!truthy(idx(a, "cond")), !truthy(idx(b, "cond"))); c != 0 {
		return c
	}
	if c := cmpNum(idx(b, "reads"), idx(a, "reads")); c != 0 {
		return c
	}
	return strings.Compare(pyStr(idx(a, "label")), pyStr(idx(b, "label")))
}

// makePlan – make_plan: параметры формы → шаги мастера (главные вопросы), «Дополнительно» (значения полей) и other –
// их мастер не спрашивает, по ним страница держит на месте уже заданные ответы. Главный – меняет видимое
// (View.effects); способ открытия объекта – всегда, открытая вкладка – у форм с закладками.
func makePlan(inp D, m *meta.Meta, fattrs D, foSyn D, titles D, places D, a planArgs) D {
	tables := map[string]bool{}
	for _, n := range m.TS.Keys() {
		tables[py.Lower(n)] = true
	}
	hidden := setOf(or(get(inp, "hidden"), newL()))
	blockFo, refusing := map[string]bool{}, map[string]bool{}
	for _, b := range a.blockers {
		for _, o := range items(idx(b, "options")) {
			blockFo[pyStr(o)] = true
		}
		refusing[pyStr(idx(b, "handler"))] = true
	}
	view := a.view

	opens := func(r D) bool {
		if !truthy(get(r, "cond")) {
			return false
		}
		for _, p := range items(or(get(r, "places"), newL())) {
			if refusing[pyStr(p)] {
				return true
			}
		}
		return false
	}
	gate := func(item, r D) D {
		if opens(r) {
			item.Set("blocks", true)
			item.Set("required", true)
		}
		return item
	}
	changed := func(r D, openValue bool, option string, loose []string) map[string]bool {
		if view == nil {
			out := setOf(or(get(r, "affects"), newL()))
			for _, n := range loose {
				out[n] = true
			}
			return out
		}
		links := asD(get(r, "props"))
		if !truthy(links) {
			links = newD()
			for _, n := range items(or(get(r, "affects"), newL())) {
				links.Set(pyStr(n), newL("?"))
			}
		}
		return view.effects(links, openValue, option, loose)
	}
	typed := func(r D, kind, name string) D {
		t := dcopy(asD(or(get(r, "type"), newD("kind", "any"))))
		var listed L
		if kind == "data" {
			listed = a.choices[pyStr(or(get(r, "path"), name))]
		}
		tk := get(t, "kind")
		if truthy(listed) && (pyEq(tk, "num") || pyEq(tk, "str")) {
			l := newL()
			for _, x := range *listed {
				v, p := pyIndex(x, 0), pyIndex(x, 1)
				if pyEq(idx(t, "kind"), "num") {
					v = numberOf(v)
				}
				l.Append(newD("value", v, "label", p))
			}
			t.Set("list", l)
		} else if (pyEq(tk, "num") || pyEq(tk, "str") || pyEq(tk, "any")) && len(a.compared[cmpKey{kind, py.Lower(name)}]) > 0 {
			t.Set("choices", newL(a.compared[cmpKey{kind, py.Lower(name)}]...))
		}
		return t
	}
	// q – вопрос; eff – элементы, которые параметр меняет на виду: подсветка и «влияет на N».
	q := func(key, label, tech string, typ any, r D, value any, known, main bool, eff map[string]bool, more ...any) D {
		affects := newL()
		for _, n := range sortedKeys(eff) {
			affects.Append(newD("name", n, "title", or(get(titles, n), humanize(n)),
				"shown", places.Has(n) && !hidden[n]))
		}
		out := newD("key", key, "label", label, "tech", tech, "type", typ, "value", value, "known", known,
			"required", main && !known, "impact", affects.Len(), "affects", affects, "cond", truthy(get(r, "cond")),
			"reads", getOr(r, "reads", 0), "set_by_code", truthy(get(r, "set_by_code")))
		for i := 0; i < len(more); i += 2 {
			out.Set(more[i].(string), more[i+1])
		}
		return out
	}

	steps := map[string][]D{}
	var moreData, other []D

	mode := orD(get(inp, "mode"))
	params := map[string]D{}
	for _, r := range items(or(get(inp, "params"), newL())) {
		params[pyStr(idx(r, "key"))] = r.(D)
	}
	if truthy(get(mode, "applicable")) {
		opts := newL(newD("value", "new", "label", "Создание нового",
			"hint", "как по кнопке «Создать»: реквизиты пустые или заполнены по умолчанию"),
			newD("value", "existing", "label", "Открытие записанного",
				"hint", "из списка: номер, дата и обязательные реквизиты заполнены"))
		if _, ok := params["основание"]; ok {
			opts.Append(newD("value", "basis", "label", "Ввод на основании",
				"hint", "создан из другого объекта командой «Создать на основании»"))
		}
		if _, ok := params["значениекопирования"]; ok {
			opts.Append(newD("value", "copy", "label", "Копирование", "hint", "создан копированием другого"))
		}
		filled := func(k string) bool {
			p, ok := params[k]
			if !ok {
				p = newD()
			}
			v := get(or(get(p, "value"), newD()), "v")
			return v != nil && !pyEq(v, "")
		}
		cur := "new"
		switch {
		case truthy(get(mode, "existing")):
			cur = "existing"
		case filled("основание"):
			cur = "basis"
		case filled("значениекопирования"):
			cur = "copy"
		}
		// способ открытия спрашивается всегда: от него зависит хотя бы заголовок формы
		r := newD("reads", getOr(mode, "reads", 0), "cond", true, "affects", get(mode, "affects"), "props", get(mode, "props"))
		steps["open"] = append(steps["open"], q("open", "Способ открытия", "", newD("kind", "choice", "options", opts),
			r, cur, false, true, changed(r, true, "", nil)))
	}

	// форма отчёта: вариант – первый вопрос; без ответа – первый вариант основной схемы
	rep := orD(get(inp, "report"))
	if truthy(get(rep, "variants")) {
		opts := newL()
		for _, v := range items(idx(rep, "variants")) {
			opts.Append(newD("value", idx(v, "name"), "label", or(idx(v, "title"), humanize(pyStr(idx(v, "name")))),
				"hint", ""))
		}
		cur := or(get(rep, "variant"), idx(pyIndex(idx(rep, "variants"), 0), "name"))
		steps["open"] = append(steps["open"], q("variant", "Вариант отчёта", "Параметры.КлючВарианта",
			newD("kind", "choice", "options", opts), newD("cond", true), cur, true, true, nil,
			"note", "От варианта – заголовок формы, панель настроек и таблица результата"))
	}
	for _, rv := range items(or(get(inp, "settings"), newL())) {
		// быстрая настройка варианта – значение в панели отчёта
		r := rv.(D)
		label := pyStr(idx(r, "title"))
		if truthy(get(r, "use_only")) {
			label += " (используется)"
		}
		moreData = append(moreData, q("setting:"+pyStr(idx(r, "id")), label,
			"Отчет.КомпоновщикНастроек.ПользовательскиеНастройки["+pyStr(idx(r, "index"))+"]", idx(r, "type"),
			newD("reads", 0), get(r, "value"), true, false, setOf(or(get(r, "elements"), newL())), "field", true))
	}

	// открытая вкладка – параметр мастера: ставится в FormSpec после сборки (apply_pages)
	if view != nil {
		for _, tb := range view.tabs() {
			g := tb.g
			cur := get(pyIndex(idx(g, "pages"), jint(getOr(g, "active", 0))), "name")
			opts := newL()
			for _, p := range items(idx(g, "pages")) {
				opts.Append(newD("value", get(p, "name"), "label", or(get(p, "title"), humanize(pyStr(or(get(p, "name"), "")))),
					"hint", ""))
			}
			label := "Открытая вкладка"
			if tb.owner != "" {
				label = "Вкладка на «" + tb.owner + "»"
			}
			steps["open"] = append(steps["open"], q("page:"+pyStr(idx(g, "name")), label, "",
				newD("kind", "tabs", "options", opts), newD("cond", true), cur, true, true, nil))
		}
	}

	for _, rv := range items(or(get(inp, "attrs"), newL())) {
		r := rv.(D)
		name := pyStr(idx(r, "name"))
		if !truthy(get(r, "form_attr")) && !m.Attrs.Has(name) && tables[py.Lower(name)] {
			continue // табличная часть: строки мастер не задаёт
		}
		var label any
		if truthy(get(r, "form_attr")) {
			label = get(fattrs, name)
		} else if at, ok := m.Attrs.Get(name); ok {
			label = at.Synonym
		}
		label = or(label, humanize(name))
		kind := get(orD(get(r, "type")), "kind")
		tech := pyStr(or(get(r, "path"), name))
		if pyEq(kind, "collection") {
			// таблица значений, дерево, список значений формы: строки кладёт код – значением не задать
			other = append(other, q("data:"+name, pyStr(label), tech, idx(r, "type"), r, get(r, "value"), true, false, nil))
			continue
		}
		known := knownValue(get(r, "value"), kind)
		eff := changed(r, truthy(get(r, "forked")) || !known, "", nil)
		main := len(eff) > 0 || opens(r)
		var fields []string
		fieldsKnown := false
		if !main && view != nil {
			fields, fieldsKnown = view.ValueFields(tech)
		}
		qeff := eff
		if !main {
			qeff = map[string]bool{}
			for _, f := range fields {
				qeff[f] = true
			}
		}
		var extra []any
		if len(fields) > 0 {
			extra = []any{"field", true}
		}
		item := gate(q("data:"+name, pyStr(label), tech, typed(r, "data", name), r, get(r, "value"), known, main,
			qeff, extra...), r)
		switch {
		case main:
			steps["data"] = append(steps["data"], item)
		case !fieldsKnown || len(fields) > 0:
			moreData = append(moreData, item)
		default:
			other = append(other, item) // значение не видно ни в одном поле на открытой вкладке – не спрашиваем
		}
	}

	for _, rv := range items(or(get(inp, "params"), newL())) {
		r := rv.(D)
		key, name := pyStr(idx(r, "key")), pyStr(idx(r, "name"))
		if truthy(get(mode, "applicable")) && slices.Contains(openParams, key) {
			continue
		}
		label := "Параметр открытия «" + humanize(name) + "»"
		if a.service[key] {
			other = append(other, q("param:"+name, label, "Параметры."+name, newD("kind", "any"), r, get(r, "value"),
				true, false, nil))
			continue
		}
		if pyEq(get(orD(get(r, "type")), "kind"), "collection") {
			// параметр – коллекция: значением её не задать – не спрашиваем
			other = append(other, q("param:"+name, label, "Параметры."+name, idx(r, "type"), r, get(r, "value"), true,
				false, nil))
			continue
		}
		eff := changed(r, truthy(get(r, "forked")), "", nil)
		main := len(eff) > 0 || opens(r)
		item := gate(q("param:"+name, label, "Параметры."+name, typed(r, "param", name), r, get(r, "value"), true, main,
			eff, "declared", truthy(get(r, "declared"))), r)
		if main {
			steps["data"] = append(steps["data"], item)
		} else {
			other = append(other, item)
		}
	}

	foRows := slices.Clone(items(or(get(inp, "fo"), newL())))
	knownRows := map[string]bool{}
	for _, r := range foRows {
		knownRows[pyStr(idx(r, "name"))] = true
	}
	for _, n := range sortedKeys(blockFo) {
		if !knownRows[n] {
			foRows = append(foRows, newD("key", py.Lower(n), "name", n, "reads", 1, "cond", true, "value", true,
				"source", "не задана"))
		}
	}
	for _, rv := range foRows {
		r := rv.(D)
		n := pyStr(idx(r, "name"))
		blocks := blockFo[n]
		eff := changed(r, truthy(get(r, "forked")), n, strsOf(or(get(r, "element_names"), newL())))
		main := len(eff) > 0 || blocks
		// без данных базы опция включена – так её считает сборка (formxml.Platform.fo_on): ответ уже выбран
		item := q("fo:"+n, pyStr(or(get(foSyn, n), humanize(n))), n, newD("kind", "bool"), r,
			truthy(getOr(r, "value", true)), true, main, eff, "source", KnownFO[pyStr(or(get(r, "source"), ""))],
			"blocks", blocks)
		if blocks {
			item.Set("required", true) // с этим значением форма не открывается – решить надо осознанно
		}
		if main {
			steps["fo"] = append(steps["fo"], item)
		} else {
			other = append(other, item)
		}
	}

	for _, rv := range items(or(get(inp, "consts"), newL())) {
		r := rv.(D)
		name := pyStr(idx(r, "name"))
		v := get(r, "value")
		eff := changed(r, v == nil || truthy(get(r, "forked")), "", nil)
		main := len(eff) > 0 || opens(r)
		var typ any = newD("kind", "const")
		if t, ok := a.constTypes[name]; ok && truthy(t) {
			typ = t
		}
		var value any
		if v != nil {
			value = newD("text", pyStr(v), "v", v)
		}
		item := gate(q("const:"+name, humanize(name), "Константы."+name, typ, r, value, v != nil, main, eff), r)
		if main {
			steps["fo"] = append(steps["fo"], item)
		} else {
			other = append(other, item)
		}
	}

	rights := items(or(get(inp, "rights"), newL()))
	if len(rights) > 0 {
		preset := pyStr(or(get(inp, "rights_preset"), ""))
		opts := newL(newD("value", "full", "label", "Полные права", "hint", "роли есть, привилегированного режима нет"),
			newD("value", "readonly", "label", "Только просмотр", "hint", "есть только права «Чтение» и «Просмотр»"),
			newD("value", "user", "label", "Пользователь с ролями",
				"hint", "права на объекты есть, роли, от которых зависит форма, – выберете ниже"))
		effs := map[string]map[string]bool{}
		for _, rv := range rights {
			r := rv.(D)
			effs[pyStr(idx(r, "key"))] = changed(r, get(r, "value") == nil || truthy(get(r, "forked")), "", nil)
		}
		// набор прав – главный вопрос, только если от проверки прав меняется видимое или зависит, откроется ли форма
		decides := false
		reads := I(0)
		all := map[string]bool{}
		for _, rv := range rights {
			r := rv.(D)
			if len(effs[pyStr(idx(r, "key"))]) > 0 || opens(r) {
				decides = true
			}
			reads = reads.Add(num(getOr(r, "reads", 0)))
		}
		for _, e := range effs {
			for n := range e {
				all[n] = true
			}
		}
		if preset == "" {
			preset = "user"
		}
		item := q("rights", "Набор прав", "", newD("kind", "choice", "options", opts),
			newD("reads", reads.Any(), "cond", true), preset, false, decides, all)
		if decides {
			steps["rights"] = append(steps["rights"], item)
		} else {
			other = append(other, item)
		}
		for _, rv := range rights {
			r := rv.(D)
			key := pyStr(idx(r, "key"))
			main := len(effs[key]) > 0 || opens(r)
			var extra []any
			if strings.HasPrefix(key, "роль:") {
				extra = []any{"covered_by", "rights"}
			}
			item := gate(q("right:"+key, rightLabel(pyStr(idx(r, "name")), a.rightTitles), pyStr(idx(r, "name")),
				newD("kind", "bool"), r, get(r, "value"), get(r, "value") != nil, main, effs[key], extra...), r)
			if main {
				steps["rights"] = append(steps["rights"], item)
			} else {
				other = append(other, item)
			}
		}
	}

	for _, s := range wizSteps {
		slices.SortStableFunc(steps[s.id], func(x, y D) int {
			kx, ky := pyStr(idx(x, "key")), pyStr(idx(y, "key"))
			for _, f := range []func(k string) bool{
				func(k string) bool { return k != "variant" }, func(k string) bool { return k != "report_result" },
				func(k string) bool { return k != "open" }, func(k string) bool { return !strings.HasPrefix(k, "page:") },
				func(k string) bool { return k != "rights" },
			} {
				if c := cmpBool(f(kx), f(ky)); c != 0 {
					return c
				}
			}
			if c := cmpBool(!truthy(get(x, "blocks")), !truthy(get(y, "blocks"))); c != 0 {
				return c
			}
			return rankMain(x, y)
		})
	}
	slices.SortStableFunc(moreData, rankMore)
	sd := orD(get(inp, "sample_data"))
	// данные примера – все значения, которые код прочитал из базы, и записи объектов – разделами по записям
	dataQs := sampleQuestions(sd, view, titles, places, hidden, fattrs, m, get(rep, "result_field"))
	recsQs := recordsQuestions(sd, rep, orD(a.answers), titles, fattrs, m, view, places, hidden)
	have := map[string]bool{}
	for _, x := range dataQs {
		have[pyStr(idx(x, "key"))] = true
	}
	steps["fo"] = slices.DeleteFunc(steps["fo"], func(x D) bool { return have[pyStr(idx(x, "key"))] })
	other = slices.DeleteFunc(other, func(x D) bool { return have[pyStr(idx(x, "key"))] })
	steps["data"] = append(steps["data"], orderData(append(slices.Clone(dataQs), recsQs...))...)
	// переключатели – только у элементов, которые данные примера не объяснили
	explained := map[string]bool{}
	for _, x := range dataQs {
		for _, af := range items(idx(x, "affects")) {
			explained[pyStr(idx(af, "name"))] = true
		}
	}
	for _, k := range []string{"links", "set_links", "der_links"} {
		for _, v := range orD(get(sd, k)).All() {
			for _, n := range items(v) {
				explained[pyStr(n)] = true
			}
		}
	}
	steps["data"] = append(steps["data"], dataToggles(inp, a.owners, orD(a.answers), view, titles, places, hidden,
		fattrs, m, explained, setOf(or(get(sd, "decided"), newD())))...)
	width := get(orD(get(inp, "width")), "default")

	stepsOut := newL()
	for _, s := range wizSteps {
		if len(steps[s.id]) == 0 {
			continue
		}
		stepsOut.Append(newD("id", s.id, "title", s.title, "short", s.short, "question", s.question, "hint", s.hint,
			"items", lOf(steps[s.id])))
	}
	moreOut := newL()
	if len(moreData) > 0 {
		moreOut.Append(newD("id", "data", "title", "Значения полей", "items", lOf(moreData)))
	}
	moreOut.Append(newD("id", "width", "title", "Ширина формы", "items", newL(newD("key", "width",
		"label", "Ширина формы на холсте, px", "tech", "", "type", newD("kind", "num"),
		"value", newD("text", pyStr(width), "v", width), "known", true, "required", false, "impact", 0,
		"affects", newL(), "cond", false, "reads", 0, "set_by_code", false))))
	fixable := false
	for _, s := range wizSteps {
		for _, it := range steps[s.id] {
			if truthy(get(it, "blocks")) && !strings.HasPrefix(pyStr(idx(it, "key")), "fo:") {
				fixable = true
			}
		}
	}
	bl := newL()
	for _, b := range a.blockers {
		labels := newL()
		for _, o := range items(idx(b, "options")) {
			labels.Append(or(get(foSyn, pyStr(o)), humanize(pyStr(o))))
		}
		bl.Append(with(b, "labels", labels, "fixable", truthy(idx(b, "options")) || fixable))
	}
	return newD("steps", stepsOut, "more", moreOut, "other", lOf(other),
		// кеш, который 1С считает сама по данным (записи регистров, которые код записал): только для чтения
		"derived", newL(items(or(get(sd, "derived"), newL()))...),
		// отказ, который не снять ни одним параметром (исключение без условий), – служебная форма: 1С её не откроет
		"blockers", bl)
}

// recordsQuestions – _records_questions: записи объекта, которые код читает запросом, – вопрос
// «records:<Вид.Объект>»: дерево записей с полями, которые читает код, и строками табличных частей.
func recordsQuestions(sd, rep, answers, titles D, fattrs D, m *meta.Meta, view *WizView, places D,
	hidden map[string]bool) []D {
	var out []D
	links := orD(get(sd, "links"))
	setLinks := orD(get(sd, "set_links"))
	field := get(rep, "result_field")
	for _, sv := range items(or(get(sd, "sets"), newL())) {
		s := sv.(D)
		obj := pyStr(idx(s, "obj"))
		linked := newD()
		extend := func(own D) {
			for n, props := range own.All() {
				l := setdefaultL(linked, n)
				for _, p := range items(props) {
					l.Append(p)
				}
			}
		}
		for _, f := range items(or(get(s, "fields"), newL())) {
			extend(orD(get(links, obj+"."+pyStr(idx(f, "name")))))
		}
		var parts []D
		for _, xv := range items(or(get(sd, "settings"), newL())) {
			x := xv.(D)
			if !pyEq(idx(x, "obj"), idx(s, "obj")) {
				continue
			}
			own := orD(get(setLinks, pyStr(idx(x, "key"))))
			extend(own)
			aff := affectsOf(own, view, titles, places, hidden)
			if aff.Len() > 0 {
				p := newD()
				for _, k := range []string{"key", "path", "rec", "ts", "col", "key_a", "vcol", "type"} {
					p.Set(k, idx(x, k))
				}
				p.Set("label", idx(x, "title"))
				p.Set("value", idx(x, "cur"))
				p.Set("absent", idx(x, "absent"))
				p.Set("affects", aff)
				parts = append(parts, p)
			}
		}
		// части – по порядку записей в дереве: первая открывает набор в широкой панели
		slices.SortStableFunc(parts, func(a, b D) int {
			ka, kb := pathKey(idx(a, "path")), pathKey(idx(b, "path"))
			switch {
			case tupleIntLess(ka, kb):
				return -1
			case tupleIntLess(kb, ka):
				return 1
			}
			return 0
		})
		affects := affectsOf(linked, view, titles, places, hidden)
		if truthy(field) && !slices.ContainsFunc(*affects, func(a any) bool { return pyEq(idx(a, "name"), field) }) {
			affects.Append(newD("name", field, "title", or(get(titles, pyStr(field)), "Результат"), "shown", true))
		}
		var group D
		switch {
		case truthy(get(s, "of")):
			group = groupOf(pyStr(idx(s, "of")), fattrs, m, pyStr(or(get(s, "owner"), "")))
		case truthy(get(s, "owner_id")):
			label := idx(s, "title")
			if truthy(get(s, "owner")) {
				label = "«" + pyStr(idx(s, "owner")) + "»"
			}
			group = newD("key", idx(s, "owner_id"), "label", label, "hint", "")
		default:
			group = newD("key", "set:"+obj, "label", idx(s, "title"), "hint", "")
		}
		key := "records:" + obj
		value := idx(s, "records")
		if v := get(answers, key); isL(v) {
			value = v
		}
		set := newD()
		for _, k := range []string{"hier", "fields", "ts"} {
			set.Set(k, idx(s, k))
		}
		item := newD("key", key, "label", idx(s, "title"), "tech", idx(s, "obj"),
			"type", newD("kind", "records", "set", set), "value", value, "known", true, "required", false,
			"impact", affects.Len(), "affects", affects, "cond", true, "reads", 0, "set_by_code", false, "group", group)
		if len(parts) > 0 {
			item.Set("parts", lOf(parts))
		}
		// записи по требованию кода: почему они нужны
		if truthy(get(s, "demand")) {
			item.Set("why", newL(items(or(get(s, "why"), newL()))...))
		}
		// набор правят в форме владельца (как в 1С): токен открытия формы – canvas.records_open
		if eds := orD(get(sd, "editors")); eds.Has(obj) {
			item.Set("editor", idx(eds, obj))
		}
		if truthy(field) {
			item.Set("note", "Записи, по которым 1С строит отчёт: добавьте, удалите, поменяйте – лист перестроится.")
		} else {
			item.Set("note", "Записи, которые 1С находит для формы: добавьте, удалите, поменяйте.")
		}
		out = append(out, item)
	}
	return out
}

// groupOf – _group_of: раздел данных: параметр открытия или реквизит, иначе объект (подпись – label).
func groupOf(key string, fattrs D, m *meta.Meta, label string) D {
	kind, name, _ := strings.Cut(key, ":")
	switch kind {
	case "param":
		return newD("key", py.Lower(key), "label", humanize(name), "hint", "параметр открытия")
	case "data":
		l := get(fattrs, name)
		if !truthy(l) {
			if at, ok := m.Attrs.Get(name); ok {
				l = at.Synonym
			}
		}
		return newD("key", py.Lower(key), "label", or(l, humanize(name)), "hint", "реквизит")
	}
	if label == "" {
		label = humanize(name[strings.LastIndexByte(name, '.')+1:])
	}
	return newD("key", py.Lower(key), "label", label, "hint", "")
}

// разделы данных, которые не запись базы: настройки (константы), служебные настройки – последними
func settingsGroup() D {
	return newD("key", "const", "label", "Настройки", "hint", "", "kind", "const")
}
func sessionGroup() D {
	return newD("key", "session", "label", "Служебные настройки", "hint", "", "kind", "session")
}

var kindPrefix = pyre.MustCompile(`^(Группа|Декорация|Картинка|Надпись|Кнопка|Страница|Поле|Флажок)(?=[А-ЯЁA-Z])`, 0)

// affectsOf – _affects: элементы на виду, у которых переворот значения поменял видимость, заголовок, страницу,
// свёрнутость (заголовок – только у показанного элемента) → [{"name", "title", "shown"}].
func affectsOf(linked D, view *WizView, titles, places D, hidden map[string]bool) L {
	names := map[string]bool{}
	for _, n := range linked.Keys() {
		names[n] = true
	}
	eff := map[string]bool{}
	for n, props := range linked.All() {
		if view == nil {
			eff[n] = true
			continue
		}
		_, hid := view.why[n]
		if view.placed(n, names) && (has(props, "visible") || !hid) {
			eff[n] = true
		}
	}
	out := newL()
	for _, n := range sortedKeys(eff) {
		title := get(titles, n)
		if !truthy(title) {
			t := kindPrefix.Sub("", n, 0)
			if t == "" {
				t = n
			}
			title = humanize(t)
		}
		out.Append(newD("name", n, "title", title, "shown", places.Has(n) && !hidden[n]))
	}
	return out
}

// sampleQuestions – _sample_questions: данные примера – все значения, которые код прочитал из базы, вопрос на
// значение в разделе своей записи. Ответ – sample:<источник>#<запись>, у константы – const:<Имя>.
func sampleQuestions(sd D, view *WizView, titles, places D, hidden map[string]bool, fattrs D, m *meta.Meta,
	result any) []D {
	var out []D
	links := orD(get(sd, "links"))
	for i, sv := range items(or(get(sd, "values"), newL())) {
		s := sv.(D)
		affects := affectsOf(orD(get(links, pyStr(idx(s, "key")))), view, titles, places, hidden)
		if affects.Len() == 0 && truthy(get(s, "press")) && truthy(result) {
			affects = newL(newD("name", result, "title", or(get(titles, pyStr(result)), "Результат"), "shown", true))
		}
		rec := orD(get(s, "record"))
		var group D
		switch {
		case pyEq(get(rec, "kind"), "const"):
			if truthy(get(s, "session")) && affects.Len() == 0 {
				group = sessionGroup()
			} else {
				group = settingsGroup()
			}
		case pyEq(get(rec, "kind"), "ref") && truthy(get(s, "via")):
			// запись данных сценария (параметр открытия, реквизит) – свой раздел
			group = newD("key", py.Lower(pyStr(idx(s, "via"))), "label", get(rec, "label"),
				"hint", or(get(rec, "hint"), ""), "kind", "ref")
		default:
			// остальное – разделом объекта (справочник, регистр), записи – внутри
			group = newD("key", "obj:"+pyStr(or(get(rec, "obj"), idx(s, "tech"))), "label", or(get(rec, "obj_label"), ""),
				"hint", "", "kind", or(get(rec, "kind"), ""))
		}
		t := idx(s, "type")
		if pyEq(get(rec, "kind"), "const") && pyEq(get(t, "kind"), "any") {
			t = newD("kind", "const")
		}
		item := newD("key", idx(s, "answer"), "label", idx(s, "label"), "tech", idx(s, "tech"),
			"path", or(get(s, "path"), ""), "type", t, "value", idx(s, "value"), "known", true, "required", false,
			"impact", affects.Len(), "affects", affects, "cond", true, "reads", getOr(s, "reads", 0),
			"set_by_code", false, "group", group, "cand", truthy(get(s, "cand")), "order", i)
		if !pyEq(get(rec, "kind"), "const") {
			r := newD()
			for _, k := range []string{"id", "label", "short"} {
				r.Set(k, or(get(rec, k), ""))
			}
			item.Set("record", r)
		}
		if truthy(get(s, "ts")) {
			item.Set("ts", idx(s, "ts"))
		}
		if truthy(get(s, "example")) {
			item.Set("example_value", idx(s, "example"))
		}
		if truthy(get(s, "derived")) {
			item.Set("derived", true)
		}
		out = append(out, item)
	}
	return out
}

// orderData – _order_data: вопросы данных по разделам: раздел с проверенным влиянием – выше, затем записи листа,
// значения, прочитанные перед решением на форме, остальное – по порядку чтения; настройки и служебные – последними.
func orderData(qs []D) []D {
	qRank := func(a, b D) int {
		if c := cmpNum(idx(b, "impact"), idx(a, "impact")); c != 0 {
			return c
		}
		if c := cmpBool(!truthy(get(a, "cand")), !truthy(get(b, "cand"))); c != 0 {
			return c
		}
		return cmpNum(getOr(a, "order", 1<<20), getOr(b, "order", 1<<20))
	}
	tail := func(g []D) int {
		switch k := get(orD(get(g[0], "group")), "key"); {
		case pyEq(k, "const"):
			return 1
		case pyEq(k, "session"):
			return 2
		}
		return 0
	}
	var keys []string
	groups := map[string][]D{}
	for _, q := range qs {
		k := keyOf(getOr(orD(get(q, "group")), "key", ""))
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], q)
	}
	order := make([][]D, len(keys))
	for i, k := range keys {
		order[i] = groups[k]
	}
	best := func(g []D) D {
		b := g[0]
		for _, q := range g[1:] {
			if qRank(q, b) < 0 {
				b = q
			}
		}
		return b
	}
	slices.SortStableFunc(order, func(a, b []D) int {
		if c := tail(a) - tail(b); c != 0 {
			return c
		}
		return qRank(best(a), best(b))
	})
	var out []D
	for _, g := range order {
		g = slices.Clone(g)
		slices.SortStableFunc(g, qRank)
		out = append(out, g...)
	}
	return out
}

// kindWordsEl – KIND_WORDS: вид элемента формы – подпись у переключателя видимости, когда у элемента нет заголовка.
var kindWordsEl = map[string]string{"UsualGroup": "группа", "Page": "страница", "Pages": "группа страниц",
	"LabelDecoration": "надпись", "PictureDecoration": "картинка", "InputField": "поле", "LabelField": "поле",
	"CheckBoxField": "флажок", "RadioButtonField": "переключатель", "Button": "кнопка", "Table": "таблица",
	"ButtonGroup": "кнопки", "Popup": "подменю", "PictureField": "картинка", "SpreadSheetDocumentField": "табличный документ",
	"HTMLDocumentField": "поле HTML"}

// поля, в которых значение не пишут руками: документ, картинка, диаграмма – в «Значения полей» не предлагаются
var docFieldTags = map[string]bool{"SpreadSheetDocumentField": true, "HTMLDocumentField": true, "TextDocumentField": true,
	"FormattedDocumentField": true, "GraphicalSchemaField": true, "ChartField": true, "GanttChartField": true,
	"DendrogramField": true, "PlannerField": true, "PictureField": true}

// elementLabel – _element_label: подпись элемента, как его видит пользователь: заголовок, без него – имя без приставки
// вида. Группа, заголовок которой форма не показывает, – по первому подписанному элементу внутри.
func elementLabel(n string, titles D, view *WizView) string {
	title := get(titles, n)
	if view != nil && view.untitled[n] {
		for _, c := range view.tagOrder {
			tc := get(titles, c)
			if c != n && slices.Contains(view.at(c).parents, n) && truthy(tc) && !pyEq(tc, humanize(c)) {
				title = py.Strip(strings.TrimRight(py.Strip(pyStr(tc)), ":"))
				break
			}
		}
	}
	if pyEq(title, humanize(n)) {
		title = nil // заголовка нет – подпись по имени элемента
	}
	if truthy(title) {
		return pyStr(title)
	}
	t := kindPrefix.Sub("", n, 0)
	if t == "" {
		t = n
	}
	return humanize(t)
}

// elementsOf – _elements: {имя: {title, kind, path?}} – шапка элемента в мастере (щелчок по элементу формы). Python
// обходит множество имён (порядок set), Go – по возрастанию имён (PYBUGS).
func elementsOf(view *WizView, titles D, names map[string]bool, paths D) D {
	out := newD()
	for _, n := range sortedKeys(names) {
		label := py.Strip(strings.TrimRight(py.Strip(reSpaces.Sub(" ", elementLabel(n, titles, view), 0)), ":"))
		e := newD("title", label, "kind", kindWordsEl[view.tags[n]])
		if p := get(paths, n); truthy(p) {
			e.Set("path", p)
		}
		out.Set(n, e)
	}
	return out
}

var reObjPath = pyre.MustCompile(`(?:Объект|Object)\.[\wЁё]+`, 0)

// attrPaths – _attr_paths: поля формы, привязанные к реквизиту главного объекта: {имя элемента: «Объект.Имя»}.
func attrPaths(xml string) D {
	out := newD()
	if xml == "" {
		return out
	}
	for n, b := range Bindings(xml).All() {
		if p := pyStr(or(get(b, "path"), "")); n != "" && reObjPath.FullMatch(p) != nil {
			out.Set(n, idx(b, "path"))
		}
	}
	return out
}

// dataToggles – _data_toggles: переключатели «показан / скрыт» у элементов на виду, видимость которых решают данные
// базы, а данные примера не объяснили; group – параметр или реквизит, который код передаёт в решающий вызов, via –
// сам вызов.
func dataToggles(inp D, owners map[string]*dataOwner, answers D, view *WizView, titles, places D, hidden map[string]bool,
	fattrs D, m *meta.Meta, explained, bySample map[string]bool) []D {
	var decided []string
	for _, nv := range items(or(get(inp, "data_decided"), newL())) {
		n := pyStr(nv)
		if (view == nil || view.placed(n, nil)) && !explained[n] {
			decided = append(decided, n)
		}
	}
	names := map[string]bool{}
	for _, n := range decided {
		names[n] = true // в скрытой группе, на другой вкладке, в меню – переключать нечего
	}
	var out []D
	for _, n := range decided {
		own := owners[n]
		var group D
		if own != nil && own.owner != nil {
			group = groupOf(own.owner[0]+":"+own.owner[1], fattrs, m, "")
		} else {
			group = newD("key", "", "label", "", "hint", "") // решающий вызов не найден – общий раздел
		}
		shown := places.Has(n) && !hidden[n]
		var value any = shown
		if v, ok := answers.Get("vis:" + n); ok {
			value = truthy(v)
		}
		// ближайший предок из тех же переключателей: пока он скрыт, этот на форме не виден
		var parents []string
		if view != nil {
			parents = view.at(n).parents
		}
		parent := ""
		for i := len(parents) - 1; i >= 0; i-- {
			if a := parents[i]; names[a] && a != n {
				parent = a
				break
			}
		}
		label := elementLabel(n, titles, view)
		kindWord := ""
		if view != nil {
			kindWord = kindWordsEl[view.tags[n]]
		}
		// причина словами: владелец – параметр или реквизит, который код передаёт в решающий вызов, и сам вызов
		why := newD()
		if l := idx(group, "label"); truthy(l) {
			why.Set("by", l)
		}
		via := ""
		if own != nil {
			for k, v := range orD(own.words).All() {
				if truthy(v) {
					why.Set(k, v)
				}
			}
			via = own.call
		}
		item := newD("key", "vis:"+n, "label", label, "kind", kindWord, "parent", parent, "tech", n,
			"type", newD("kind", "bool"), "value", value, "known", true, "required", false, "impact", 1,
			"affects", newL(newD("name", n, "title", label, "shown", shown)), "cond", false, "reads", 0,
			"set_by_code", false, "group", group, "why", why, "via", via)
		if bySample[n] {
			item.Set("sample", true)
		}
		out = append(out, item)
	}
	// под владельцем – в порядке формы; общий блок – последним
	slices.SortStableFunc(out, func(a, b D) int {
		ka, kb := pyEq(idx(idx(a, "group"), "key"), ""), pyEq(idx(idx(b, "group"), "key"), "")
		if c := cmpBool(ka, kb); c != 0 {
			return c
		}
		return strings.Compare(pyStr(idx(idx(a, "group"), "label")), pyStr(idx(idx(b, "group"), "label")))
	})
	return out
}
