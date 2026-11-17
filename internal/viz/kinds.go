// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/kinds.py
//
// Схемы 1Yes.Flow объектов других видов: у каждого вида своё главное, а не шаблон документа с пустыми группами:
//
//   - регистр – сразу вокруг объекта поля: измерения (у регистра сведений – ключ записи с периодом), ресурсы,
//     реквизиты; кто пишет – документы-регистраторы (движения документов в метаданных, запросом), вручную (формы
//     независимого регистра сведений), другие записи (по коду, writers.go); кто читает – отчеты; события набора
//     записей – только свои и подписки именно на этот регистр; окружение;
//   - справочник – реквизиты группами основной формы элемента («как в карточке»), табличные части, формы,
//     предопределенные; владелец, «владелец для», где используется (обратные ссылки по типу); события; окружение;
//   - перечисление – значения (до kindsValues на холсте, остальные – списком в панели), где хранится, у значения – где
//     проверяется в коде (щелчком);
//   - регламентное задание – что делает (effects.go: обход кода вниз от метода), когда работает (опции, которые код
//     связывает с заданием), где настраивают (объекты, код которых упоминает задание).
//
// Формат тот же (docs/flow.md engine): узлы, связи, группы, expand, info; у схемы – scenario вида.
package viz

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	kindsNear   = 6  // NEAR: строк ниже упоминания задания – там ищется опция его настройки
	kindsValues = 11 // VALUES: значений перечисления и предопределенных на холсте – не больше
	kindsFlat   = 12 // FLAT: реквизитов справочника без групп карточки – до стольких одной группой
	kindsV      = 2  // KINDS_V: формат групп видов: меняется – их кеш на диске сбрасывается
)

var (
	kindsPeriodicity = map[string]string{"Nonperiodical": "непериодический", "Second": "в пределах секунды",
		"Day": "в пределах дня", "Month": "в пределах месяца", "Quarter": "в пределах квартала",
		"Year": "в пределах года", "RecorderPosition": "по позиции регистратора"}
	kindsWriteMode     = map[string]string{"Independent": "независимый", "RecorderSubordinate": "подчинен регистратору"}
	kindsRegType       = map[string]string{"Balance": "остатки", "Turnovers": "обороты"}
	kindsHierarchy     = map[string]string{"HierarchyFoldersAndItems": "группы и элементы", "HierarchyOfItems": "иерархия элементов"}
	kindsSubordination = map[string]string{"ToItems": "элементам", "ToFolders": "группам", "ToFoldersAndItems": "группам и элементам"}
	kindsRoleWord      = map[string]string{"Dimension": "измерение", "Resource": "ресурс", "Attribute": "реквизит"}
)

type kindTitle struct{ k, title string }

// usedKinds – USED_KINDS: виды объектов, которые хранят ссылку (где используется): данные – первыми, затем обработки и
// отчеты; заголовок группы.
var usedKinds = []kindTitle{{"Document", "Документы"}, {"Catalog", "Справочники"},
	{"InformationRegister", "Регистры сведений"}, {"AccumulationRegister", "Регистры накопления"},
	{"AccountingRegister", "Регистры бухгалтерии"}, {"CalculationRegister", "Регистры расчета"},
	{"ChartOfCharacteristicTypes", "Планы видов характеристик"}, {"ChartOfAccounts", "Планы счетов"},
	{"ChartOfCalculationTypes", "Планы видов расчета"}, {"BusinessProcess", "Бизнес-процессы"}, {"Task", "Задачи"},
	{"ExchangePlan", "Планы обмена"}, {"Constant", "Константы"}, {"DataProcessor", "Обработки"}, {"Report", "Отчеты"}}

// usedDirs – USED_DIRS: вид → папка выгрузки; dirUsed – обратно.
var usedDirs, dirUsed = func() (map[string]string, map[string]string) {
	out := map[string]string{}
	for _, k := range usedKinds {
		if d, ok := source.TypeDirs.Get(k.k); ok {
			out[k.k] = d
		}
	}
	out["Constant"] = "Constants"
	back := map[string]string{}
	for k, v := range out {
		back[v] = k
	}
	return out, back
}()

// valueKinds – VALUE_KIND: группы реквизитов справочника по виду значения.
var valueKinds = []kindTitle{{"ref", "Ссылки на справочники"}, {"doc", "Ссылки на документы"}, {"enum", "Перечисления"},
	{"bool", "Флажки"}, {"num", "Числа"}, {"str", "Строки"}, {"date", "Даты"}, {"multi", "Составные"},
	{"other", "Прочие"}}

// kindBuilders – BUILDERS: виды со своим графом.
var kindBuilders = map[string]func(*source.Repo, string, string) (canon.Obj, error){
	"AccumulationRegister": kindRegister, "InformationRegister": kindRegister, "AccountingRegister": kindRegister,
	"CalculationRegister": kindRegister, "Catalog": kindCatalog, "Enum": kindEnum, "ScheduledJob": kindJob,
	"Report": reportBuild}

// kindProps – _props: простые свойства объекта из XML (Properties): {тег: текст}.
func kindProps(xml string) map[string]string {
	out := map[string]string{}
	root, err := etree.FromText(xml)
	if err != nil || len(root.Children) == 0 {
		return out
	}
	props := root.Children[0].Find("{*}Properties")
	if props == nil {
		return out
	}
	for _, ch := range props.Children {
		if len(ch.Children) == 0 && py.Strip(ch.Text) != "" {
			tag, ok := etree.Local(ch.Tag)
			if !ok {
				py.Throw("IndexError", "list index out of range")
			}
			out[tag] = py.Strip(ch.Text)
		}
	}
	return out
}

// kindRoot – _root: объект в центре: синоним, подпись – краткое описание графа или вид словами, описание и свойства
// – в инспекторе.
func (c *ctx) kindRoot(kind, sub string, rs []any) {
	if c.extra.explanation != "" {
		rs = append(rs, row("Пояснение", c.extra.explanation))
	}
	title := c.meta.Synonym
	if title == "" {
		title = c.syn(c.t, c.name)
	}
	s, description := c.rootDesc(sub)
	c.s.Node(c.root, kind, title, "name", c.name, "type", c.t, "root", true, "sub", s, "expand", "open",
		"info", canon.O("description", description, "rows", rs))
}

// listedItem – значение списка (_listed): id, заголовок, имя, строки инспектора, раскрывается ли запросом.
type listedItem struct {
	id, title, name string
	rows            []any
	lazy            bool
}

func (c *ctx) valueNode(parent string, it listedItem) {
	kw := []any{"name", it.name, "group", "composition", "info", canon.O("rows", it.rows)}
	if it.lazy {
		kw = append(kw, "expand", "lazy", "manual", true)
	}
	c.s.Node(it.id, "value", it.title, kw...)
	c.s.Member(parent, it.id, "", "")
}

// listed – _listed: длинный список значений: первые kindsValues – в группе на холсте, остальные – в группе «ещё N» со
// списком в панели (list); restKey – ключ cats этой группы (нет его – KeyError, как у Python).
func (c *ctx) listed(parent string, items []listedItem, restKey string) {
	n := min(len(items), kindsValues)
	for _, it := range items[:n] {
		c.valueNode(parent, it)
	}
	if rest := items[n:]; len(rest) > 0 {
		rid := c.catAs(restKey, len(rest), parent, "ещё "+itoa(len(rest)), "", "list", true)
		for _, it := range rest {
			c.valueNode(rid, it)
		}
	}
}

// getOr – m.get(k, def).
func getOr(m map[string]string, k, def string) string {
	if v, ok := m[k]; ok {
		return v
	}
	return def
}

// objectTitleOf – object_title(repo, *s.split(".", 1)): «Вид.Имя» свойства объекта → название.
func objectTitleOf(repo *source.Repo, full string) string {
	t, n, ok := strings.Cut(full, ".")
	if !ok {
		py.Throw("TypeError", "object_title() missing 1 required positional argument: 'name'")
	}
	return ObjectTitle(repo, t, n)
}

// ---------- регистр ----------

func kindRegister(repo *source.Repo, t, name string) (canon.Obj, error) {
	c, err := newCtx(repo, t, name, true)
	if err != nil {
		return nil, err
	}
	s, root, m := c.s, c.root, c.meta
	xml, _, err := repo.ObjectXML(t, name)
	if err != nil {
		return nil, err
	}
	props := kindProps(xml)
	infoReg := t == "InformationRegister"
	independent := infoReg && m.WriteMode != "RecorderSubordinate"
	periodic := infoReg && m.Periodicity != "" && m.Periodicity != "Nonperiodical"
	rs := rows(row("Вид", typeTitle(t)), row("Имя", name))
	words := []string{typeTitle(t)}
	if w := kindsRegType[m.RegisterType]; w != "" {
		rs = append(rs, row("Вид регистра", w))
		words = append(words, w)
	}
	if infoReg {
		per, wm := orStr(m.Periodicity, "Nonperiodical"), orStr(m.WriteMode, "Independent")
		rs = append(rs, row("Периодичность", mapOr(kindsPeriodicity, per)), row("Запись", mapOr(kindsWriteMode, wm)))
		words = append(words, kindsWriteMode[wm])
	}
	if v := props["ChartOfAccounts"]; v != "" {
		rs = append(rs, row("План счетов", objectTitleOf(repo, v)))
	}
	if v := props["ChartOfCalculationTypes"]; v != "" {
		rs = append(rs, row("План видов расчета", objectTitleOf(repo, v)))
	}
	var shown []string
	for _, w := range words {
		if w != "" {
			shown = append(shown, w)
		}
	}
	c.kindRoot("register", strings.Join(shown, " · "), rs)

	// поля – сразу вокруг объекта: измерения (у регистра сведений – ключ записи: период и измерения), ресурсы, реквизиты
	type field struct {
		n string
		a *meta.Attr
	}
	byRole := map[string][]field{}
	for n, a := range m.Attrs.All() {
		r := orStr(a.Role, "Attribute")
		byRole[r] = append(byRole[r], field{n, a})
	}
	var ids []fieldRef
	dims := byRole["Dimension"]
	if len(dims) > 0 || periodic {
		key, desc := "dims", "Разрезы, по которым хранятся остатки и обороты."
		if infoReg {
			key, desc = "key", "Запись уникальна по периоду и измерениям: новая запись с тем же ключом заменяет прежнюю."
		}
		count := len(dims)
		if periodic {
			count++
		}
		cid := c.cat(key, count, root, "info", canon.O("description", desc))
		if periodic {
			per := mapOr(kindsPeriodicity, m.Periodicity)
			s.Node(root+".Period", "attribute", "Период", "name", "Period", "sub", per, "group", "composition",
				"info", canon.O("rows", rows(row("Периодичность", per))))
			s.Member(cid, root+".Period", "", "")
		}
		for _, f := range dims {
			ids = append(ids, fieldRef{c.attrNode(cid, f.n, f.a, "Dimension."+f.n), f.a})
		}
	}
	for _, rk := range [][2]string{{"Resource", "resources"}, {"Attribute", "fields"}} {
		if fs := byRole[rk[0]]; len(fs) > 0 {
			cid := c.cat(rk[1], len(fs), root)
			for _, f := range fs {
				ids = append(ids, fieldRef{c.attrNode(cid, f.n, f.a, rk[0]+"."+f.n), f.a})
			}
		}
	}
	c.refEdges(ids)

	// кто пишет и кто читает
	writes := c.cat("writes", nil, root)
	if !independent {
		c.cat("registrars", nil, writes, "info", canon.O("description", "Документы, у которых регистр – в движениях: пишут "+
			"при проведении."))
	}
	if independent && len(m.Forms) > 0 {
		if _, err := c.forms(writes, "manual", ""); err != nil {
			return nil, err
		}
	}
	c.cat("writers", nil, writes, "info", canon.O("description", "Запись кодом: обработки, регламентные задания, события "+
		"других объектов – по коду конфигурации."))
	c.cat("read_by", nil, c.cat("readers", nil, root))

	// события набора записей – свои и подписки именно на этот регистр; окружение
	if _, err := c.events("recordset", false); err != nil {
		return nil, err
	}
	if len(m.Forms) > 0 && !independent {
		if _, err := c.forms(c.top("environment"), "forms", "environment"); err != nil {
			return nil, err
		}
	}
	if err := c.environment(); err != nil {
		return nil, err
	}
	return c.out("register")
}

// ---------- справочник ----------

var reObsolete = pyre.MustCompile(`(?i)\((?:не используется|удалить)`, 0)

// obsolete – _obsolete: реквизит, оставленный для совместимости: имя с «Удалить» или синоним «(не используется)»,
// «(удалить)».
func obsolete(n string, a *meta.Attr) bool {
	return strings.HasPrefix(n, "Удалить") || reObsolete.Match(a.Synonym) != nil
}

var reCardField = pyre.MustCompile(`(?:Объект|Object)\.([\wЁё]+)$`, 0)

// cardGroup – группа карточки: id группы формы, заголовок, реквизиты.
type cardGroup struct {
	id, title string
	names     []string
}

// cardGroups – card_groups: реквизиты по группам основной формы элемента, как аналитик видит карточку в 1С, в порядке
// формы. Группа – страница или группа с видимым заголовком, поля вне таких групп – «Основные»; реквизит – в
// ближайшей такой группе, где его поле «Объект.<Имя>» встречается первым. Нет формы (общая, не прочитана) – nil.
func (c *ctx) cardGroups() ([]cardGroup, error) {
	form, _ := c.meta.Defaults.Get("DefaultObjectForm")
	if form == "" || strings.HasPrefix(form, "ОбщаяФорма.") {
		return nil, nil
	}
	dir, _ := source.TypeDirs.Get(c.t)
	xml, _, err := c.repo.Read(dir+"/"+c.name+"/Forms/"+form+"/Ext/Form.xml", "")
	if err != nil {
		return nil, err
	}
	if xml == "" {
		return nil, nil
	}
	root, err := etree.FromText(xml)
	if err != nil {
		if py.TypeOf(err) == "ParseError" {
			return nil, nil
		}
		return nil, err
	}
	type grp struct{ id, title string }
	var order []grp
	place := map[string]grp{}
	title := func(el *etree.Element) string {
		t := el.Find("{*}Title")
		if t == nil {
			return ""
		}
		x := t.Find(".//{*}content")
		if x == nil || x.Text == "" {
			return ""
		}
		return py.Strip(x.Text)
	}
	var walk func(el *etree.Element, g grp)
	walk = func(el *etree.Element, g grp) {
		if el == nil {
			return
		}
		for _, ch := range el.Children {
			tag, ok := etree.Local(ch.Tag)
			if !ok {
				py.Throw("IndexError", "list index out of range")
			}
			switch {
			case tag == "Page" || tag == "UsualGroup" || tag == "Pages" || tag == "CollapsibleGroup":
				ttl := title(ch)
				nm, _ := ch.Get("name")
				behavior, _ := ch.FindText("{*}Behavior")
				shown := tag != "Pages" && ttl != "" && !strings.Contains(py.Lower(nm), "удалить") &&
					(tag == "Page" || behavior == "Collapsible" || ch.FindTextOr("{*}ShowTitle", "true") != "false")
				next := g
				if shown {
					next = grp{nm, ttl}
				}
				walk(ch.Find("{*}ChildItems"), next)
			case strings.HasSuffix(tag, "Field"):
				path, _ := ch.FindText("{*}DataPath")
				mm := reCardField.Match(path)
				if mm == nil {
					continue
				}
				n := mm.Group(1)
				if _, ok := c.meta.Attrs.Get(n); !ok {
					continue
				}
				if _, ok := place[n]; ok {
					continue
				}
				place[n] = g
				if !slices.Contains(order, g) {
					order = append(order, g)
				}
			}
		}
	}
	// поля вне разделов карточки (шапка формы) – «Основные»
	walk(root.Find("{*}ChildItems"), grp{"main", "Основные"})
	out := make([]cardGroup, 0, len(order))
	for _, g := range order {
		var names []string
		for _, n := range c.meta.Attrs.Keys() {
			if p, ok := place[n]; ok && p == g {
				names = append(names, n)
			}
		}
		out = append(out, cardGroup{g.id, g.title, names})
	}
	return out, nil
}

// valueKind – _value_kind: вид значения реквизита для групп справочника без карточки.
func valueKind(a *meta.Attr) string {
	if len(a.Types) > 1 {
		return "multi"
	}
	t0 := ""
	if len(a.Types) > 0 {
		t0 = a.Types[0]
	}
	if rt, _, ok := refOf(t0); ok {
		switch rt {
		case "Document", "BusinessProcess", "Task":
			return "doc"
		case "Enum":
			return "enum"
		}
		return "ref"
	}
	return getOr(map[string]string{"xs:boolean": "bool", "xs:decimal": "num", "xs:string": "str", "xs:dateTime": "date"},
		t0, "other")
}

// catalogAttrs – catalog_attrs: реквизиты справочника в группе parent: группами карточки (чего нет на форме – «Нет в
// карточке», оставленные для совместимости – «Не используются»); групп у формы меньше двух – до kindsFlat реквизитов
// списком, больше – по виду значения → поля для refEdges.
func (c *ctx) catalogAttrs(parent string) ([]fieldRef, error) {
	attrs := c.meta.Attrs
	groups, err := c.cardGroups()
	if err != nil {
		return nil, err
	}
	var out []fieldRef
	sub := func(key, title string, names []string, info canon.Obj) {
		gid := c.root + "#attrs." + key
		c.s.Node(gid, "category", title, "group", "composition", "count", len(names), "expand", "closed", "info", info)
		c.s.Member(parent, gid, "", "")
		for _, n := range names {
			a, _ := attrs.Get(n)
			out = append(out, fieldRef{c.attrNode(gid, n, a, ""), a})
		}
	}
	var old []string
	for n, a := range attrs.All() {
		if obsolete(n, a) {
			old = append(old, n)
		}
	}
	switch {
	case len(groups) >= 2:
		placed := map[string]bool{}
		for _, g := range groups {
			var names []string
			for _, n := range g.names {
				if !slices.Contains(old, n) {
					names = append(names, n)
				}
			}
			if len(names) == 0 {
				continue
			}
			// группа формы «Реквизиты» внутри группы схемы «Реквизиты» – «Основные» (поля вне разделов карточки)
			title := g.title
			if title == "Реквизиты" {
				title = "Основные"
			}
			sub("card."+g.id, title, names, canon.O("description", "Группа «"+g.title+
				"» основной формы элемента – как реквизиты видны в карточке 1С."))
			for _, n := range names {
				placed[n] = true
			}
		}
		var rest []string
		for _, n := range attrs.Keys() {
			if !placed[n] && !slices.Contains(old, n) {
				rest = append(rest, n)
			}
		}
		if len(rest) > 0 {
			sub("nocard", "Нет в карточке", rest, canon.O("description", "Реквизиты, которых нет на основной форме "+
				"элемента: их заполняет код, другие формы, или они служебные."))
		}
	case attrs.Len()-len(old) > kindsFlat:
		by := map[string][]string{}
		for n, a := range attrs.All() {
			if !slices.Contains(old, n) {
				k := valueKind(a)
				by[k] = append(by[k], n)
			}
		}
		for _, vk := range valueKinds {
			if len(by[vk.k]) > 0 {
				sub("kind."+vk.k, vk.title, by[vk.k], nil)
			}
		}
	default:
		for n, a := range attrs.All() {
			if !slices.Contains(old, n) {
				out = append(out, fieldRef{c.attrNode(parent, n, a, ""), a})
			}
		}
	}
	if len(old) > 0 {
		sub("old", "Не используются", old, canon.O("description", "Оставлены для совместимости: имя начинается с "+
			"«Удалить» или синоним – с «(не используется)»."))
	}
	return out, nil
}

func kindCatalog(repo *source.Repo, t, name string) (canon.Obj, error) {
	c, err := newCtx(repo, t, name, true)
	if err != nil {
		return nil, err
	}
	s, root, m := c.s, c.root, c.meta
	xml, _, err := repo.ObjectXML(t, name)
	if err != nil {
		return nil, err
	}
	props := kindProps(xml)
	predefined, err := repo.Predefined(t, name)
	if err != nil {
		return nil, err
	}
	rs := rows(row("Вид", typeTitle(t)), row("Имя", name))
	words := []string{typeTitle(t)}
	if m.Hierarchical {
		h := getOr(kindsHierarchy, props["HierarchyType"], "иерархический")
		levels := "уровней – без ограничения"
		if props["LimitLevelCount"] == "true" {
			lc, ok := props["LevelCount"]
			if !ok {
				lc = "None"
			}
			levels = "уровней – " + lc
		}
		rs = append(rs, row("Иерархия", h+", "+levels))
		words = append(words, h)
	}
	if len(m.Owners) > 0 {
		var os []string
		for _, o := range m.Owners {
			os = append(os, "«"+objectTitleOf(repo, o)+"»")
		}
		owners := strings.Join(os, ", ")
		sub := ""
		if su, ok := kindsSubordination[props["SubordinationUse"]]; ok && m.Hierarchical {
			sub = " (подчинение " + su + ")"
		}
		rs = append(rs, row("Подчинен", owners+sub))
		words = append(words, "подчинен "+owners)
	}
	if m.Code {
		v := "строка"
		if m.CodeType == "Number" {
			v = "число"
		}
		if l := props["CodeLength"]; l != "" {
			v += " (" + l + ")"
		}
		if props["Autonumbering"] == "true" {
			v += ", автоматически"
		}
		rs = append(rs, row("Код", v))
	}
	if m.Description {
		v := "есть"
		if l := props["DescriptionLength"]; l != "" {
			v = "до " + l + " знаков"
		}
		rs = append(rs, row("Наименование", v))
	}
	rs = append(rs, row("Реквизитов", itoa(m.Attrs.Len())))
	if len(predefined) > 0 {
		rs = append(rs, row("Предопределенных", itoa(len(predefined))))
	}
	c.kindRoot("catalog", strings.Join(words, " · "), rs)

	// --- состав: реквизиты группами карточки, табличные части, формы, предопределенные ---
	var fields []fieldRef
	if m.Attrs.Len() > 0 {
		if fields, err = c.catalogAttrs(c.catAs("attrs", nil, c.top("composition"), "Реквизиты", "")); err != nil {
			return nil, err
		}
	}
	colIDs := map[colKey]string{}
	if m.TS.Len() > 0 {
		colIDs = c.tables(c.cat("attrs.tables", m.TS.Len(), ""))
	}
	if _, err := c.forms("", "forms", ""); err != nil {
		return nil, err
	}
	if len(predefined) > 0 {
		pid := c.cat("predefined", len(predefined), "", "info", canon.O("description", "Элементы, которые есть в любой "+
			"базе: на них ссылается код конфигурации."))
		items := make([]listedItem, 0, len(predefined))
		for _, p := range predefined {
			items = append(items, listedItem{root + ".Predefined." + p.Name, orStr(p.Description, source.Humanize(p.Name)),
				p.Name, rows(row("Имя", p.Name)), false})
		}
		c.listed(pid, items, "predefined.rest")
	}
	c.refEdges(append(fields, c.colFields(colIDs)...))

	// --- связи: владелец, владелец для, где используется ---
	if len(m.Owners) > 0 {
		cid := c.cat("owners", len(m.Owners), "")
		for _, o := range m.Owners {
			ot, on, _ := strings.Cut(o, ".")
			s.Member(cid, objectNode(s, c.syn, ot, on, "links"), "", "")
		}
	}
	c.cat("owned", nil, "", "info", canon.O("description", "Справочники, подчиненные этому: их элементы существуют только у "+
		"своего владельца."))
	c.cat("used", nil, "", "info", canon.O("description", "Объекты, у которых реквизит, колонка табличной части, измерение "+
		"или ресурс – ссылка на этот справочник."))

	// --- поведение и окружение – как у документа ---
	if _, err := c.events("object", true); err != nil {
		return nil, err
	}
	if err := c.environment(); err != nil {
		return nil, err
	}
	return c.out("catalog")
}

// ---------- перечисление ----------

var enumOwnProcs = []string{"ОбработкаПолученияДанныхВыбора", "ОбработкаПолученияПредставления",
	"ОбработкаПолученияПолейПредставления", "ОбработкаПолученияФормы"}

func kindEnum(repo *source.Repo, t, name string) (canon.Obj, error) {
	c, err := newCtx(repo, t, name, true)
	if err != nil {
		return nil, err
	}
	root, m := c.root, c.meta
	vals := m.ValueNames
	var own []string
	texts, err := repo.ModuleTexts("manager", t, name)
	if err != nil {
		return nil, err
	}
	for _, mt := range texts {
		for _, proc := range enumOwnProcs {
			re := pyre.Cached(`(?im)^\s*(?:Процедура|Функция)\s+`+proc+`\s*\(`, 0)
			if h := source.Humanize(proc); re.Search(mt.Text) != nil && !slices.Contains(own, h) {
				own = append(own, h)
			}
		}
	}
	rs := rows(row("Вид", typeTitle(t)), row("Имя", name), row("Значений", itoa(len(vals))))
	if len(own) > 0 {
		rs = append(rs, row("Свой код", strings.Join(own, ", ")))
	}
	c.kindRoot("enum", TypeTitle[t]+" · "+Plural(len(vals), "значение", "значения", "значений"), rs)
	vid := c.cat("values", len(vals), root, "info", canon.O("description", "Значения в порядке конфигурации. Щелчок по "+
		"значению – где оно проверяется в коде."))
	items := make([]listedItem, 0, len(vals))
	for i, v := range vals {
		items = append(items, listedItem{root + ".EnumValue." + v[0], v[1], v[0],
			rows(row("Имя", v[0]), row("Порядок", itoa(i+1))), true})
	}
	c.listed(vid, items, "values.rest")
	c.cat("stored", nil, root, "info", canon.O("description", "Реквизиты, колонки, измерения и ресурсы с типом этого "+
		"перечисления."))
	if len(m.Forms) > 0 {
		if _, err := c.forms(c.top("environment"), "forms", "environment"); err != nil {
			return nil, err
		}
	}
	if err := c.environment(); err != nil {
		return nil, err
	}
	return c.out("enum")
}

// ---------- регламентное задание ----------

// digits – str.isdigit() у значения свойства XML (выгрузка пишет числа ASCII) → число.
func digits(s string) (int, bool) {
	if s == "" || strings.TrimLeft(s, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

// interval – _interval: секунды словами.
func interval(sec string) string {
	n, _ := digits(sec)
	if n >= 60 && n%60 == 0 {
		return itoa(n/60) + " мин"
	}
	return itoa(n) + " с"
}

func kindJob(repo *source.Repo, t, name string) (canon.Obj, error) {
	xml, ok, err := objectXML(repo, t, name)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, &source.SourceError{Msg: "Регламентное задание «" + name + "» не найдено в конфигурации " + repo.Name}
	}
	props := kindProps(xml)
	c, err := newCtx(repo, t, name, false)
	if err != nil {
		return nil, err
	}
	c.meta = &meta.Meta{Synonym: mdSynonym(xml)}
	use, pre := "выключено", "нет – создают в базе"
	if props["Use"] == "true" {
		use = "включено"
	}
	if props["Predefined"] == "true" {
		pre = "да"
	}
	rs := rows(row("Вид", TypeTitle[t]), row("Имя", name), row("В конфигурации", use), row("Предопределенное", pre),
		row("Расписание", "задается в базе"))
	if n, ok := digits(orStr(props["RestartCountOnFailure"], "0")); ok && n != 0 {
		rs = append(rs, row("При ошибке", "повторить "+Plural(n, "раз", "раза", "раз")+" через "+
			interval(props["RestartIntervalOnFailure"])))
	}
	if d := props["Description"]; d != "" && d != c.meta.Synonym {
		rs = append(rs, row("Наименование", d))
	}
	c.kindRoot("job", TypeTitle[t], rs)
	c.cat("does", nil, c.root, "info", canon.O("description", "Что задание пишет и создает – по коду вниз от его метода."))
	c.cat("when", nil, c.root, "info", canon.O("description", "Расписание в конфигурации не хранится – его задают в базе. "+
		"Здесь – опции, с которыми код конфигурации связывает задание."))
	c.cat("where", nil, c.root, "info", canon.O("description", "Объекты, код которых упоминает задание: включают, меняют "+
		"расписание, запускают вручную."))
	return c.out("job")
}

// ---------- группы по запросу ----------

// kindSplit – split: длинный список членов node (больше kindsValues) – на холсте первые kindsValues, остальные – в
// группе «ещё N» (list: состав списком в панели, выбранное встаёт на схему).
func kindSplit(s *Schema, node, group string) {
	var edges []D
	for _, e := range s.Edges.All() {
		if isStr(jget(e, "from"), node) && isStr(jget(e, "kind"), "in") {
			edges = append(edges, e)
		}
	}
	if len(edges) <= kindsValues {
		return
	}
	rest := edges[kindsValues:]
	rid := node + ".rest"
	s.Node(rid, "category", "ещё "+itoa(len(rest)), "group", group, "count", len(rest), "expand", "closed", "list", true)
	for _, e := range rest {
		s.Edges.Delete(pyStr(jget(e, "id")))
		label, _ := jget(e, "label").(string)
		s.Member(rid, pyStr(jget(e, "to")), label, "")
	}
	s.Member(node, rid, "", "")
}

// kindDone – done: длинный список – kindSplit, затем схема (не strict).
func kindDone(s *Schema, node string, kw ...any) canon.Obj {
	kindSplit(s, node, "links")
	return s.Out(false, kw...)
}

func infoRows(rs ...[]any) canon.Obj { return canon.O("rows", rows(rs...)) }

// kindExpand – kinds.expand: узлы группы видов «по запросу» → {nodes, edges, count, notes}; кеш – на коммит графа.
func kindExpand(repo *source.Repo, t, name, node, key string) (canon.Obj, error) {
	root := t + "." + name
	s := NewSchema(root)
	// названия – синонимы графа, чего в его индексе нет (он неполный), – из XML объекта
	syn := func(t, n string) string { return ObjectTitle(repo, t, n) }
	notes := []any{}
	setInfo := func(nid string, info any) {
		n, _ := s.Nodes.Get(nid)
		n.Set("info", info)
	}
	switch {
	case key == "registrars":
		// у документа – переход в его ленту «Провести»: вкладка документа, проведение раскрыто, регистр выделен
		r, err := reverse(repo, t, name)
		if err != nil {
			return nil, err
		}
		items := jlist(jget(r, "registrars"))
		for _, it := range items {
			nid := objectNode(s, syn, pyStr(jget(it, "type")), pyStr(jget(it, "name")), "links")
			setInfo(nid, canon.O("rows", rows(row("Пишет", "при проведении")),
				"post", canon.O("object", "Документ."+pyStr(jget(it, "name")), "focus", root)))
			s.Member(node, nid, "", "")
		}
		return kindDone(s, node, "count", len(items), "notes", notes), nil
	case key == "opened":
		// отчёт: команды отчёта в формах других объектов, код, который его открывает, разделы меню (viz.report)
		data, err := reportExpandOpened(repo, name, node, s, syn)
		if err != nil {
			return nil, err
		}
		return kindDone(s, node, "count", len(jlist(jget(data, "items"))), "notes", jlist(jget(data, "notes"))), nil
	case key == "owned":
		r, err := reverse(repo, t, name)
		if err != nil {
			return nil, err
		}
		items := jlist(jget(r, "owned"))
		for _, it := range items {
			s.Member(node, objectNode(s, syn, pyStr(jget(it, "type")), pyStr(jget(it, "name")), "links"), "", "")
		}
		return kindDone(s, node, "count", len(items), "notes", notes), nil
	case key == "used" || key == "stored":
		data, err := used(repo, t, name)
		if err != nil {
			return nil, err
		}
		total := 0
		for _, uk := range usedKinds {
			got := jlist(orList(jget(jget(data, "by"), uk.k)))
			if len(got) == 0 {
				continue
			}
			gid := root + "#" + key + "." + uk.k
			s.Node(gid, "category", uk.title, "group", "links", "count", len(got), "expand", "lazy", "manual", true)
			s.Member(node, gid, "", "")
			total += len(got)
		}
		if defined := jlist(jget(data, "defined")); len(defined) > 0 {
			var hs []string
			for _, x := range defined[:min(5, len(defined))] {
				hs = append(hs, source.Humanize(pyStr(x)))
			}
			note := "ещё через определяемые типы (" + itoa(len(defined)) + "): " + strings.Join(hs, ", ")
			if len(defined) > 5 {
				note += " \u2026"
			}
			notes = append(notes, note)
		}
		return kindDone(s, node, "count", total, "notes", notes), nil
	case strings.HasPrefix(key, "used.") || strings.HasPrefix(key, "stored."):
		_, kind, _ := strings.Cut(key, ".")
		items, err := usedOf(repo, t, name, kind)
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			nid := objectNode(s, syn, kind, pyStr(jget(it, "name")), "links")
			var fs []string
			for _, f := range jlist(jget(it, "fields")) {
				fs = append(fs, pyStr(f))
			}
			setInfo(nid, infoRows(row("Где", strings.Join(fs, ", "))))
			label := strings.Join(fs[:min(2, len(fs))], ", ")
			if len(fs) > 2 {
				label += " и ещё " + itoa(len(fs)-2)
			}
			s.Member(node, nid, label, "")
		}
		return kindDone(s, node, "count", len(items), "notes", notes), nil
	case strings.HasPrefix(key, "value."):
		_, value, _ := strings.Cut(key, ".")
		data, err := valueUses(repo, name, value)
		if err != nil {
			return nil, err
		}
		items := jlist(jget(data, "items"))
		for _, it := range items {
			nid := objectNode(s, syn, pyStr(jget(it, "type")), pyStr(jget(it, "name")), "links")
			if n, _ := s.Nodes.Get(nid); !n.Has("info") {
				n.Set("info", infoRows(row("Где", jget(it, "where"))))
			}
			cnt, _ := intOf(jget(it, "count"))
			s.Member(node, nid, Plural(int(cnt), "место", "места", "мест"), "")
		}
		return kindDone(s, node, "count", len(items), "notes", jlist(jget(data, "notes"))), nil
	case key == "does":
		data, err := repo.Cached("_viz/does_v"+itoa(Version)+"."+itoa(kindsV)+"_"+name+".json", func() (any, error) {
			return jobDoes(repo, name)
		})
		if err != nil {
			return nil, err
		}
		items := jlist(jget(data, "items"))
		for _, it := range items {
			nid := objectNode(s, syn, pyStr(jget(it, "type")), pyStr(jget(it, "name")), "links")
			setInfo(nid, jget(it, "info"))
			label, _ := jget(it, "label").(string)
			s.Member(node, nid, label, "")
		}
		return kindDone(s, node, "count", len(items), "notes", jlist(jget(data, "notes"))), nil
	case key == "when" || key == "where":
		data, err := repo.Cached("_viz/jobref_v"+itoa(Version)+"."+itoa(kindsV)+"_"+name+".json", func() (any, error) {
			return jobMentions(repo, name)
		})
		if err != nil {
			return nil, err
		}
		if key == "when" {
			options := jlist(jget(data, "options"))
			for _, o := range options {
				on := pyStr(jget(o, "name"))
				nid := "FunctionalOption." + on
				s.Node(nid, "option", pyStr(jget(o, "title")), "name", on, "group", "environment",
					"ref", canon.O("type", "FunctionalOption", "name", on), "info", infoRows(row("Где связана", jget(o, "where"))))
				s.Member(node, nid, "включает задание", "")
			}
			wn := []any{}
			if len(options) > 0 {
				wn = append(wn, "опции, с которыми код конфигурации связывает задание (настройки регламентных заданий): "+
					"задание работает, когда опция включена")
			}
			return kindDone(s, node, "count", len(options), "notes", wn), nil
		}
		places := jlist(jget(data, "places"))
		for _, it := range places {
			nid := objectNode(s, syn, pyStr(jget(it, "type")), pyStr(jget(it, "name")), "links")
			setInfo(nid, infoRows(row("Где", jget(it, "where"))))
			cnt, _ := intOf(jget(it, "count"))
			s.Member(node, nid, Plural(int(cnt), "место", "места", "мест"), "")
		}
		return kindDone(s, node, "count", len(places), "notes", jlist(jget(data, "notes"))), nil
	}
	return nil, py.Raise("ValueError", "группа «%s» не раскрывается запросом", node)
}

var reUsedPath = pyre.MustCompile(`/cf/([A-Za-z]+)/([^/]+)\.xml$`, 0)

// used – used: где хранится ссылка на объект: XML объектов, в типах которых он есть («cfg:CatalogRef.Имя») → {by:
// {вид: [имена]}, defined: [определяемые типы с ним]}; один поиск по выгрузке, кеш – на коммит.
func used(repo *source.Repo, t, name string) (any, error) {
	q := "cfg:" + t + "Ref." + name + "<"
	return repo.Cached("_viz/used_v"+itoa(Version)+"."+itoa(kindsV)+"_"+t+"."+name+".json", func() (any, error) {
		hits, err := wSearchAll(repo, q, "cf/*/*.xml")
		if err != nil {
			return nil, err
		}
		by := py.NewDict[string, []string]()
		defined := map[string]bool{}
		for _, h := range hits {
			m := reUsedPath.Search(pyStr(jget(h, "file_path")))
			if m == nil {
				continue
			}
			if m.Group(1) == "DefinedTypes" {
				defined[m.Group(2)] = true
				continue
			}
			k, ok := dirUsed[m.Group(1)]
			if !ok {
				continue
			}
			cur, _ := by.Get(k)
			if !by.Has(k) {
				by.Set(k, nil)
			}
			if !slices.Contains(cur, m.Group(2)) {
				by.Set(k, append(cur, m.Group(2)))
			}
		}
		bo := canon.Obj{}
		for k, v := range by.All() {
			v = slices.Clone(v)
			slices.Sort(v)
			bo = append(bo, canon.KV{K: k, V: strs(v)})
		}
		return canon.O("by", bo, "defined", strs(sortedSet(keysOf(defined)))), nil
	})
}

func keysOf(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// usedOf – used_of: объекты вида kind, которые хранят ссылку на объект, и в каких полях: [{name, fields}] – по XML
// каждого (параллельно), кеш – на коммит.
func usedOf(repo *source.Repo, t, name, kind string) ([]any, error) {
	want := "cfg:" + t + "Ref." + name
	got, err := repo.Cached("_viz/usedof_v"+itoa(Version)+"."+itoa(kindsV)+"_"+t+"."+name+"."+kind+".json",
		func() (any, error) {
			data, err := used(repo, t, name)
			if err != nil {
				return nil, err
			}
			var names []string
			for _, x := range jlist(orList(jget(jget(data, "by"), kind))) {
				names = append(names, pyStr(x))
			}
			fields, err := source.Pmap(names, func(n string) ([]string, error) {
				dir, ok := usedDirs[kind]
				if !ok {
					return nil, py.Raise("KeyError", "%s", py.ReprStr(kind))
				}
				xml, _, err := repo.Read(dir+"/"+n+".xml", "")
				if err != nil {
					if py.TypeOf(err) == "SourceError" {
						return []string{}, nil
					}
					return nil, err
				}
				m, err := meta.LoadMeta(xml)
				if err != nil {
					if t := py.TypeOf(err); t == "ParseError" || t == "SourceError" {
						return []string{}, nil
					}
					return nil, err
				}
				out := []string{}
				for an, a := range m.Attrs.All() {
					if !slices.Contains(a.Types, want) {
						continue
					}
					role := orStr(a.Role, "Attribute")
					title := orStr(a.Synonym, source.Humanize(an))
					if role == "Attribute" || !strings.HasSuffix(kind, "Register") {
						out = append(out, title)
					} else {
						out = append(out, kindsRoleWord[role]+" «"+title+"»")
					}
				}
				for tsn, ts := range m.TS.All() {
					for cn, a := range ts.Cols.All() {
						if slices.Contains(a.Types, want) {
							out = append(out, orStr(ts.Synonym, source.Humanize(tsn))+" · "+orStr(a.Synonym, source.Humanize(cn)))
						}
					}
				}
				if len(out) == 0 && kind == "Constant" {
					out = append(out, "значение")
				}
				return out, nil
			})
			if err != nil {
				return nil, err
			}
			out := []any{}
			for i, n := range names {
				f := fields[i]
				if len(f) == 0 {
					f = []string{"тип через определяемый тип"}
				}
				out = append(out, canon.O("name", n, "fields", strs(f)))
			}
			return out, nil
		})
	if err != nil {
		return nil, err
	}
	return jlist(got), nil
}

// kindOwner – _owner: модуль из поиска (wModuleOf) → объект-владелец (Тип, Имя) и где словами; общий модуль – ok=false.
func kindOwner(mod wMod) (string, string, string, bool) {
	switch mod.k {
	case "common", "commoncommand":
		return "", "", "", false
	case "commonform":
		return "CommonForm", mod.a, "форма", true
	}
	where := mod.k
	switch mod.k {
	case "object":
		where = "модуль объекта"
	case "manager":
		where = "модуль менеджера"
	case "recordset":
		where = "модуль набора записей"
	case "form":
		where = "форма"
		if mod.n > 3 {
			where = "форма «" + source.Humanize(mod.c) + "»"
		}
	case "command":
		where = "команда"
		if mod.n > 3 {
			where = "команда «" + source.Humanize(mod.c) + "»"
		}
	}
	return mod.a, mod.b, where, true
}

// kindPlaces – _places: совпадения поиска по коду, где есть rx → по объектам-владельцам: [{type, name, count, where}]
// (больше мест – первыми) и общие модули: {модуль: мест}.
func kindPlaces(hits []canon.Obj, rx *pyre.Regexp) ([]any, *py.Dict[string, int]) {
	type place struct {
		t, n  string
		count int
		where []string
	}
	by := py.NewDict[[2]string, *place]()
	common := py.NewDict[string, int]()
	for _, h := range hits {
		text, _ := jget(h, "text").(string)
		if rx.Search(text) == nil {
			continue
		}
		mod, ok := wModuleOf(pyStr(jget(h, "file_path")))
		if !ok {
			continue
		}
		ot, on, where, ok := kindOwner(mod)
		if !ok {
			n, _ := common.Get(mod.a)
			common.Set(mod.a, n+1)
			continue
		}
		it, ok := by.Get([2]string{ot, on})
		if !ok {
			it = &place{t: ot, n: on}
			by.Set([2]string{ot, on}, it)
		}
		it.count++
		if !slices.Contains(it.where, where) {
			it.where = append(it.where, where)
		}
	}
	items := by.Values()
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.count != b.count {
			return a.count > b.count
		}
		if a.t != b.t {
			return a.t < b.t
		}
		return a.n < b.n
	})
	out := []any{}
	for _, it := range items {
		out = append(out, canon.O("type", it.t, "name", it.n, "count", it.count, "where", strings.Join(it.where, ", ")))
	}
	return out, common
}

// commonNote – _common_note: сколько мест в общих модулях – заметкой.
func commonNote(common *py.Dict[string, int], what string) []any {
	if common.Len() == 0 {
		return []any{}
	}
	n := 0
	for _, v := range common.All() {
		n += v
	}
	names := slices.Clone(common.Keys())
	sort.SliceStable(names, func(i, j int) bool {
		a, _ := common.Get(names[i])
		b, _ := common.Get(names[j])
		return a > b
	})
	note := "ещё " + what + " в общих модулях: " + Plural(n, "место", "места", "мест") + " (" +
		strings.Join(names[:min(4, len(names))], ", ")
	if len(names) > 4 {
		note += " \u2026"
	}
	return []any{note + ")"}
}

// valueUses – value_uses: где проверяется значение перечисления в коде – по объектам-владельцам модулей, общие модули
// – заметкой.
func valueUses(repo *source.Repo, name, value string) (any, error) {
	return repo.Cached("_viz/valueuse_v"+itoa(Version)+"."+itoa(kindsV)+"_"+name+"."+value+".json", func() (any, error) {
		hits, err := wSearchAll(repo, name+"."+value, "**/*.bsl")
		if err != nil {
			return nil, err
		}
		rx := pyre.Cached(`(?i)(?:Перечисления|Перечисление|Enums|Enum)\.`+pyre.Escape(name)+`\.`+pyre.Escape(value)+
			`(?![\wЁё])`, 0)
		items, common := kindPlaces(hits, rx)
		return canon.O("items", items, "notes", commonNote(common, "проверяется")), nil
	})
}

var reJobMethod = pyre.MustCompile(`CommonModule\.([\wЁё]+)\.([\wЁё]+)$`, 0)

// jobDoes – _does: что делает задание – по коду вниз от его метода (effects.go).
func jobDoes(repo *source.Repo, name string) (any, error) {
	xml, _, err := objectXML(repo, "ScheduledJob", name)
	if err != nil {
		return nil, err
	}
	m := reJobMethod.Match(kindProps(xml)["MethodName"])
	if m == nil {
		return canon.O("items", []any{}, "notes", []any{"метод задания не задан"}), nil
	}
	return effectsOf(repo, m.Group(1), m.Group(2))
}

var (
	reJobOther  = pyre.MustCompile(`РегламентныеЗадания\.[\wЁё]+`, 0)
	reJobOption = pyre.MustCompile(`ФункциональныеОпции\.([\wЁё]+)`, 0)
)

// pyLines – lines[a:b] Python (отрицательное начало – с конца).
func pyLines(lines []string, a, b int) []string {
	n := len(lines)
	norm := func(i int) int {
		if i < 0 {
			i += n
		}
		return max(0, min(i, n))
	}
	a, b = norm(a), norm(b)
	if a >= b {
		return nil
	}
	return lines[a:b]
}

// jobMentions – job_mentions: где код упоминает задание («РегламентныеЗадания.Имя»): опции, которые код связывает с
// ним в той же настройке, и объекты, код которых его упоминает → {options: [{name, title, where}], places, notes}.
func jobMentions(repo *source.Repo, name string) (any, error) {
	hits, err := wSearchAll(repo, "РегламентныеЗадания."+name, "**/*.bsl")
	if err != nil {
		return nil, err
	}
	rx := pyre.Cached(`(?i)(?:РегламентныеЗадания|ScheduledJobs)\.`+pyre.Escape(name)+`(?![\wЁё])`, 0)
	places, common := kindPlaces(hits, rx)
	texts := map[string][]string{}
	options := map[string]string{}
	for _, h := range hits {
		text, _ := jget(h, "text").(string)
		if rx.Search(text) == nil {
			continue
		}
		path := pyStr(jget(h, "file_path"))
		lines, ok := texts[path]
		if !ok {
			x, _, err := readFound(repo, path)
			if err != nil {
				return nil, err
			}
			lines = strings.Split(x, "\n")
			texts[path] = lines
		}
		line, _ := intOf(jget(h, "line"))
		k := int(line) - 1
		// блок настройки задания – от упоминания вниз до пустой строки, следующей настройки («...Добавить(») или
		// другого задания: опция соседней настройки сюда не попадает
		var block []string
		for i, ln := range pyLines(lines, k, k+kindsNear+1) {
			if i > 0 && (py.Strip(ln) == "" || strings.Contains(ln, ".Добавить(") || reJobOther.Search(ln) != nil) {
				break
			}
			block = append(block, ln)
		}
		for _, o := range reJobOption.FindAll(strings.Join(block, "\n")) {
			if _, ok := options[o]; ok {
				continue
			}
			if mod, ok := wModuleOf(path); ok {
				options[o] = wModuleTitle(mod)
			} else {
				options[o] = path[strings.LastIndex(path, "/")+1:]
			}
		}
	}
	names := keysOfStr(options)
	slices.Sort(names)
	syns, err := source.Pmap(names, func(o string) (string, error) {
		x, _, err := repo.Read("FunctionalOptions/"+o+".xml", "")
		return mdSynonym(x), err
	})
	if err != nil {
		return nil, err
	}
	opts := []any{}
	for i, o := range names {
		opts = append(opts, canon.O("name", o, "title", orStr(syns[i], source.Humanize(o)), "where", options[o]))
	}
	return canon.O("options", opts, "places", places, "notes", commonNote(common, "упоминается")), nil
}

func keysOfStr(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
