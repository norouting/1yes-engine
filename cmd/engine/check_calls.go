// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Вызовы процедур через имя модуля – «ОбщийМодуль.Метод(...)» и
// «Справочники.Имя.Метод(...)», которых нет (процедура не экспортная) или с числом аргументов не по её параметрам: в
// модулях правки и в модулях вне правки, чью процедуру правка убрала или чьи параметры поменяла.
package main

import (
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// qCallsCap – процедур, которые правка убрала или поменяла, больше – вызовы в модулях вне правки ищем только у первых
// по имени: на каждую – запрос поиска по коду.
const qCallsCap = 300

// callTargets – модули, чьи процедуры код зовёт через имя модуля, в конфигурации r: общий модуль и модуль менеджера
// (тексты с расширениями, #Вставка снята); модуля или текста нет – nil (вызов не судим).
type callTargets struct {
	r       *source.Repo
	common  *py.Dict[string, string] // имя общего модуля в нижнем регистре → Имя
	objects *py.Dict[string, string] // «Вид.имя» → Имя
	cmods   map[string]*base.ModuleCtx
	mgrs    map[string]*base.ModuleCtx
	items   map[string]bool // элементы форм, которые меняет правка ветки (её формы прогон не применяет), нижний регистр
	lits    map[string]bool // имя (нижний регистр) → есть строкой «"Имя"» в коде конфигурации
}

func newCallTargets(r *source.Repo) (*callTargets, error) {
	cat, err := r.Catalog()
	if err != nil {
		return nil, err
	}
	return &callTargets{r: r, common: cat.Common, objects: cat.Objects, cmods: map[string]*base.ModuleCtx{},
		mgrs: map[string]*base.ModuleCtx{}, lits: map[string]bool{}}, nil
}

// load – контекст модуля по текстам ms (у расширений #Вставка и #Удаление сняты, как у compileIn); текстов нет – nil.
func (c *callTargets) load(kind, name, typ string, ms []source.Module, err error) *base.ModuleCtx {
	if err != nil || len(ms) == 0 {
		return nil
	}
	texts := make([]base.ModuleText, len(ms))
	for i, x := range ms {
		t := x.Text
		if strings.HasPrefix(x.From, "расширение ") {
			t = checkExtPrep(t)
		}
		texts[i] = base.ModuleText{Origin: x.From, Text: t}
	}
	return base.NewModuleCtx(kind, name, texts, typ, false)
}

// cmod – общий модуль по имени в нижнем регистре.
func (c *callTargets) cmod(mod string) *base.ModuleCtx {
	if m, ok := c.cmods[mod]; ok {
		return m
	}
	var m *base.ModuleCtx
	if name, ok := c.common.Get(mod); ok {
		ms, err := c.r.ModuleTexts("common", "", name)
		m = c.load("common", name, "", ms, err)
	}
	c.cmods[mod] = m
	return m
}

// mgr – модуль менеджера объекта вида t с именем name (как в коде).
func (c *callTargets) mgr(t, name string) *base.ModuleCtx {
	k := t + "." + py.Lower(name)
	if m, ok := c.mgrs[k]; ok {
		return m
	}
	var m *base.ModuleCtx
	if proper, ok := c.objects.Get(k); ok {
		ms, err := c.r.ModuleTexts("manager", t, proper)
		m = c.load("manager", proper, t, ms, err)
	}
	c.mgrs[k] = m
	return m
}

// has – у общего модуля mod есть экспортная процедура key (текста нет – не судим).
func (c *callTargets) has(mod, key string) bool {
	m := c.cmod(mod)
	return m == nil || m.Has(key, true)
}

// mgrHas – метод key у менеджера объекта t.name: платформы или экспортная процедура модуля менеджера (rt.MgrMethodKnown);
// объекта нет – не судим (его судит refErrs).
func (c *callTargets) mgrHas(t, name, key string) bool {
	if !c.objects.Has(t + "." + py.Lower(name)) {
		return true
	}
	known, ok := rt.MgrMethodKnown(t, key, c.mgr(t, name))
	return !ok || known
}

// callErrs – вызовы модуля ctx через имя модуля, которых в конфигурации c нет («Метод объекта не обнаружен») или с
// числом аргументов не по параметрам процедуры («Слишком много (Недостаточно) фактических параметров»), и процедуры
// оповещения и обработчика ожидания, которых нет (имя строкой, rt.NotifyCalls). 1С такой модуль компилирует, а при
// выполнении строки (срабатывании оповещения) – исключение (проба 8.3.27, 09.11; conform/EXT.md); одно место – один
// раз.
func callErrs(ctx *base.ModuleCtx, own rt.Names, c *callTargets) []qErr {
	if ctx == nil {
		return nil
	}
	var out []qErr
	seen := map[qErr]bool{}
	add := func(e qErr) {
		if !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	for _, u := range rt.ArityCalls(ctx, c.common, own, c.cmod, c.mgr) {
		call, text, _ := strings.Cut(u.Name, ": ")
		add(qErr{u.Line, text + " «" + call + "»"})
	}
	calls := append(rt.CmodCalls(ctx, c.common, own, c.has), rt.MgrCalls(ctx, c.mgrHas)...)
	for _, u := range append(calls, rt.NotifyCalls(ctx, c.common, own, c.has)...) {
		add(qErr{u.Line, rt.NoMethod + " «" + u.Name + "»"})
	}
	return out
}

// literal – имя name есть строкой «"Имя"» в коде конфигурации вне модулей форм: элемент формы с таким именем мог
// добавить код (библиотека – Форма.Элементы.Добавить("Имя", ...)); модуль другой формы элементы этой не добавляет. Поиск
// не ответил – тоже (не судим).
func (c *callTargets) literal(name string) bool {
	key := py.Lower(name)
	if v, ok := c.lits[key]; ok {
		return v
	}
	found := true
	// ищем сразу строку в кавычках: голое имя («Группа», «Список») – десятки тысяч совпадений, сотни страниц поиска
	if ms, err := c.r.SearchAll(`"`+name+`"`, path.Base(c.r.Root)+"/**/*.bsl"); err == nil {
		found = false
		for _, x := range ms {
			if fp, _ := x.Get("file_path"); strings.HasSuffix(canon.PyStr(fp), "/Ext/Form/Module.bsl") {
				continue
			}
			line, has := x.Get("text")
			if !has || strings.Contains(py.Lower(canon.PyStr(line)), `"`+key+`"`) {
				found = true
				break
			}
		}
	}
	c.lits[key] = found
	return found
}

// codeErrs – обращения модуля через менеджеры (refErrs), вызовы через имя модуля (callErrs), параметры запросов без
// значения (paramErrs), элементы формы (itemErrs), поля основного реквизита формы объекта (fieldErrs) и параметры формы
// на клиенте (formParamErrs), которых нет, и процессор компоновки без разрешения внешних функций при функциях общих
// модулей в схеме (dcsErrs) в r с текстами черновика raw: один разбор модуля на все проверки.
func (m draftModule) codeErrs(r *source.Repo, raw map[string]string, c qConf, t *callTargets) ([]qErr, error) {
	ctx, in, _, err := m.compileIn(r, raw, nil)
	if err != nil || ctx == nil {
		return nil, err
	}
	items, err := m.itemErrs(r, ctx, t)
	if err != nil {
		return nil, err
	}
	fields, err := m.fieldErrs(r, ctx)
	if err != nil {
		return nil, err
	}
	pars, err := m.formParamErrs(r, ctx)
	if err != nil {
		return nil, err
	}
	dcs, err := dcsErrs(r, ctx)
	if err != nil {
		return nil, err
	}
	return append(append(append(append(append(refErrs(rt.ManagerRefs(ctx, in), c), callErrs(ctx, in.Own, t)...),
		paramErrs(ctx)...), items...), append(fields, pars...)...), dcs...), nil
}

// formParamErrs – обращения клиентских процедур модуля формы ctx к параметру «Параметры.Имя», которого форма m в r не
// объявляет (Form.xml с расширениями) и которого нет среди стандартных (rt.FormParamRefs): необъявленный параметр
// платформа отдаёт только ПриСозданииНаСервере, на клиенте – «Поле объекта не обнаружено», модуль компилируется.
// Обычная форма (без Form.xml) – без проверки.
func (m draftModule) formParamErrs(r *source.Repo, ctx *base.ModuleCtx) ([]qErr, error) {
	if m.kind != "form" {
		return nil, nil
	}
	x, _, ok, err := r.FormXML(m.typ, m.name, m.form)
	if err != nil || !ok {
		return nil, err
	}
	decl := map[string]bool{}
	const tag = `<Parameter name="`
	for rest := x; ; {
		i := strings.Index(rest, tag)
		if i < 0 {
			break
		}
		rest = rest[i+len(tag):]
		if n, _, ok := strings.Cut(rest, `"`); ok {
			decl[py.Lower(n)] = true
		}
	}
	var out []qErr
	for _, u := range rt.FormParamRefs(ctx, func(k string) bool { return decl[k] }) {
		out = append(out, qErr{u.Line, rt.NoItem + " («Параметры." + u.Name + "»): у формы нет параметра «" + u.Name +
			"» – необъявленный параметр есть только в ПриСозданииНаСервере, на клиенте – объявленные в форме"})
	}
	return out, nil
}

// fieldErrs – обращения модуля формы ctx к полю основного реквизита («Объект.Имя», rt.MainFieldRefs), которого у
// объекта формы m в r нет: ни реквизита, ни табличной части, ни признака учёта, ни общего реквизита (rt.ObjNames), ни
// свойства платформы (rt.ObjProps). Основной реквизит – объект того же вида и имени, что у формы (Form.xml с
// расширениями); метаданных объекта не знаем – без проверки. 1С модуль компилирует, на строке – «Поле объекта не
// обнаружено» (то же на пути – rt.extNoMainField).
func (m draftModule) fieldErrs(r *source.Repo, ctx *base.ModuleCtx) ([]qErr, error) {
	if m.kind != "form" {
		return nil, nil
	}
	x, _, ok, err := r.FormXML(m.typ, m.name, m.form)
	if err != nil || !ok {
		return nil, err
	}
	main, typ := formMainAttr(x)
	t, obj, _ := strings.Cut(strings.TrimPrefix(typ, "cfg:"), ".")
	if main == "" || t != m.typ+"Object" || py.Lower(obj) != py.Lower(m.name) {
		return nil, nil
	}
	md, err := draftMeta(r, m.typ, m.name)
	if err != nil || md == nil {
		return nil, err
	}
	cat, err := r.Catalog()
	if err != nil {
		return nil, err
	}
	names := rt.ObjNames(&base.ModuleCtx{Kind: "object", Type: m.typ, Obj: m.name}, md, cat.Attrs, nil)
	if names == nil {
		return nil, nil
	}
	props := rt.ObjProps("object", m.typ)
	var out []qErr
	for _, u := range rt.MainFieldRefs(ctx, py.Lower(main), func(k string) bool { return names.Has(k) || props[k] }) {
		out = append(out, qErr{u.Line, rt.NoItem + " (" + u.Name + ")"})
	}
	return out, nil
}

// formMainAttr – основной реквизит формы по Form.xml x: имя и первый тип («cfg:CatalogObject.Валюты»); "" – нет.
func formMainAttr(x string) (string, string) {
	const tag = `<Attribute name="`
	i := strings.Index(x, "<MainAttribute>true</MainAttribute>")
	if i < 0 {
		return "", ""
	}
	j := strings.LastIndex(x[:i], tag)
	if j < 0 {
		return "", ""
	}
	name, _, _ := strings.Cut(x[j+len(tag):], `"`)
	typ := ""
	if k := strings.Index(x[j:i], "<v8:Type>"); k >= 0 {
		typ, _, _ = strings.Cut(x[j+k+len("<v8:Type>"):i], "</v8:Type>")
	}
	return name, typ
}

// formAutoTags – элементы Form.xml, к имени которых платформа добавляет имя команды или поля (автозаполнение: кнопки и
// колонки таблицы, кнопки контекстного меню и командной панели – «СписокСоздать»,
// «ТабличныйДокументКонтекстноеМенюРасшифровать»): в Form.xml таких элементов нет, а у 1С они есть.
var formAutoTags = []string{`<Table name="`, `<ContextMenu name="`, `<AutoCommandBar name="`}

// itemErrs – обращения модуля формы ctx к элементам «Элементы.Имя», которых у формы m в r нет (rt.FormItemRefs): ни в
// Form.xml (с расширениями), ни автоимя (кнопка командной панели формы «Форма...», имя таблицы, контекстного меню или
// командной панели + команда или поле), ни среди элементов форм, которые меняет правка ветки (t.items), ни строкой в
// коде конфигурации (literal); модуль добавляет элементы с именем из данных – и не любое имя Form.xml (реквизит, его
// колонка, команда). 1С модуль компилирует, на строке – «Поле объекта не обнаружено» (то же на пути – rt.extNoItem).
func (m draftModule) itemErrs(r *source.Repo, ctx *base.ModuleCtx, t *callTargets) ([]qErr, error) {
	if m.kind != "form" {
		return nil, nil
	}
	x, _, ok, err := r.FormXML(m.typ, m.name, m.form)
	if err != nil || !ok {
		return nil, err
	}
	names, all := map[string]bool{}, map[string]bool{}
	for _, n := range formXMLNames(x) {
		names[py.Lower(n)] = true
	}
	for rest := x; ; {
		i := strings.Index(rest, ` name="`)
		if i < 0 {
			break
		}
		rest = rest[i+len(` name="`):]
		if n, _, ok := strings.Cut(rest, `"`); ok {
			all[py.Lower(n)] = true
		}
	}
	var auto []string
	for _, tag := range formAutoTags {
		for rest := x; ; {
			i := strings.Index(rest, tag)
			if i < 0 {
				break
			}
			rest = rest[i+len(tag):]
			if n, _, ok := strings.Cut(rest, `"`); ok && n != "" {
				auto = append(auto, py.Lower(n))
			}
		}
	}
	known := func(k string) bool {
		if names[k] || t.items[k] {
			return true
		}
		for _, p := range append(auto, "форма", "form") {
			if len(k) > len(p) && strings.HasPrefix(k, p) {
				return true
			}
		}
		return false
	}
	var out []qErr
	for _, u := range rt.FormItemRefs(ctx, known, func(k string) bool { return all[k] }) {
		if !t.literal(u.Name) {
			out = append(out, qErr{u.Line, rt.NoItem + " (" + u.Name + ")"})
		}
	}
	return out, nil
}

// paramErrs – параметры текста запроса, которых процедура не ставит до выполнения (rt.QueryUnset): 1С модуль
// компилирует, на Выполнить() – «Не задано значение параметра» (проба 8.3.27, 09.11).
func paramErrs(ctx *base.ModuleCtx) []qErr {
	var out []qErr
	for _, u := range rt.QueryUnset(ctx) {
		out = append(out, qErr{u.Line, "Не задано значение параметра «" + u.Name + "»"})
	}
	return out
}

// draftCallers – модули вне правки, которые зовут через имя модуля процедуру общего модуля или модуля менеджера правки,
// а правка её убрала (переименовала, сняла Экспорт) или поменяла её параметры: новые против конфигурации до правки
// ошибки вызова (callErrs) с пометкой qOthersMark. Текст модуля правка не меняла – 1С компилирует его, как раньше, а
// падает он при выполнении вызова. Модули находит поиск по коду «Модуль.Процедура» («Справочники.Имя.Процедура»);
// поиск не ответил или нашёл больше qOthersCap модулей – эту процедуру без проверки.
func draftCallers(before, after *source.Repo, drafts map[string]string, tb, ta *callTargets) []string {
	changed := map[string]bool{} // «Модуль.Процедура» (нижний регистр), которые правка убрала или поменяла
	var terms []string           // как их зовут в коде
	seen := map[string]bool{}
	for _, p := range slices.Sorted(maps.Keys(drafts)) {
		rel, ok := strings.CutPrefix(p, after.Root+"/")
		if !ok && after.ExtRoot != after.Root {
			if r, in := strings.CutPrefix(p, after.ExtRoot+"/"); in {
				_, rel, ok = strings.Cut(r, "/")
			}
		}
		m, isMod := draftModuleOf(rel)
		if !ok || !isMod || m.kind != "common" && m.kind != "manager" || seen[m.typ+"/"+m.name] {
			continue
		}
		seen[m.typ+"/"+m.name] = true
		var was, now *base.ModuleCtx
		recv := m.name
		if m.kind == "common" {
			was, now = tb.cmod(py.Lower(m.name)), ta.cmod(py.Lower(m.name))
		} else {
			if qColls[m.typ] == "" {
				continue
			}
			was, now, recv = tb.mgr(m.typ, m.name), ta.mgr(m.typ, m.name), qColls[m.typ]+"."+m.name
		}
		if was == nil {
			continue
		}
		for _, pr := range was.Procs.Values() {
			ps, ok := rt.ExportParams(was, pr.Key)
			if !ok {
				continue
			}
			qs, ok := []bsl.Param(nil), false // модуля после правки нет – процедуры тоже
			if now != nil {
				qs, ok = rt.ExportParams(now, pr.Key)
			}
			if !ok || !sameParams(ps, qs) {
				changed[py.Lower(recv+"."+pr.Name)] = true
				terms = append(terms, recv+"."+pr.Name)
			}
		}
	}
	slices.Sort(terms)
	if len(terms) > qCallsCap {
		terms = terms[:qCallsCap]
	}
	leaf := path.Base(before.Root) // поиск отдаёт пути от папки над корнем выгрузки: «cf/...»
	mods := map[string]bool{}
	for _, term := range terms {
		ms, err := before.SearchAll(term, leaf+"/**/*.bsl")
		if err != nil {
			continue
		}
		found := map[string]bool{}
		for _, x := range ms {
			fp, _ := x.Get("file_path")
			s, _ := fp.(string)
			if line, has := x.Get("text"); has && !qMentions(canon.PyStr(line), term) {
				continue
			}
			r, in := strings.CutPrefix(s, leaf+"/")
			if _, own := drafts[after.Root+"/"+r]; in && r != "" && !own {
				found[r] = true
			}
		}
		if len(found) <= qOthersCap {
			maps.Copy(mods, found)
		}
	}
	var out []string
	for _, rel := range slices.Sorted(maps.Keys(mods)) {
		m, ok := draftModuleOf(rel)
		if !ok {
			continue
		}
		ctx, in, _, err := m.compileIn(after, nil, nil)
		if err != nil || ctx == nil {
			continue
		}
		// текст модуля тот же: вызов, который ошибкой был и до правки (хоть другой), – не её
		was := map[string]bool{}
		for _, e := range callErrs(ctx, in.Own, tb) {
			was[strconv.Itoa(e.line)+" "+qCallOf(e.text)] = true
		}
		for _, e := range callErrs(ctx, in.Own, ta) {
			if call := qCallOf(e.text); !was[strconv.Itoa(e.line)+" "+call] && changed[py.Lower(call)] {
				out = append(out, after.Root+"/"+rel+":"+strconv.Itoa(e.line)+": "+e.text+qOthersMark)
			}
		}
	}
	return out
}

// qCallOf – вызов «Модуль.Метод» из текста ошибки callErrs.
func qCallOf(text string) string {
	return strings.TrimSuffix(text[strings.LastIndex(text, "«")+len("«"):], "»")
}

// sameParams – у процедуры те же число параметров и последний обязательный: вызовы, которые подходили, подходят.
func sameParams(a, b []bsl.Param) bool {
	req := func(ps []bsl.Param) int {
		n := 0
		for i, p := range ps {
			if p.Default == nil {
				n = i + 1
			}
		}
		return n
	}
	return len(a) == len(b) && req(a) == req(b)
}
