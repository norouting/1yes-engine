// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/compose.py
//
// Схема отчёта 1Yes.Flow, лента «Сформировать» (вариант Б макета 25.10.2026, решение пользователя): как «Провести» у
// документа – формирование отчёта на данных примера слева направо, шагами – вопросами аналитика: параметры → код перед
// выводом (если он есть) → откуда строки → отбор строк → показатели → группировки → результат листом. Щелчок по ячейке
// листа – путь назад: поле → выражение → записи набора → строки таблиц базы, из которых они.
//
// Исполняет ядро (core/rt/dcs_compose: итог «compose» прогона формы отчёта по базе примера); слой читает его и код и
// схему отчёта (без исполнения). Формат – docs/flow.md engine, «Лента «Сформировать»».
package viz

import (
	"slices"
	"sort"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/dcsfield"
	"github.com/1yes-pro/engine/internal/core/querylin"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// ComposeVersion – VERSION: формат ленты: меняется – кеш слоя на диске сбрасывается.
const ComposeVersion = 2

var (
	// обработчики формы отчёта из модуля отчёта (их зовёт общая форма отчётов) и событие перед выводом – в нижнем
	// регистре
	cmpOpenProcs = []string{"присозданиинасервере", "призагрузкепользовательскихнастроекнасервере",
		"призагрузкевариантанасервере", "передзагрузкойвариантанасервере", "приоткрытии"}
	cmpCompose   = []string{"прикомпоновкерезультата", "oncomposeresult"}
	cmpRegisters = []string{"InformationRegister", "AccumulationRegister", "AccountingRegister", "CalculationRegister"}
	// строк шага не урезаем: наборы, таблицы, условия, показатели, документы – все (пользователь 27.10); вид таблицы
	// источника – в строке «Откуда строки» и в списке нужных таблиц
	cmpKindOf = map[string][2]string{"InformationRegister": {"регистр сведений", "регистра сведений"},
		"AccumulationRegister": {"регистр накопления", "регистра накопления"},
		"AccountingRegister":   {"регистр бухгалтерии", "регистра бухгалтерии"},
		"CalculationRegister":  {"регистр расчёта", "регистра расчёта"},
		"Catalog":              {"справочник", "справочника"}, "Document": {"документ", "документа"},
		"ChartOfCharacteristicTypes": {"план видов характеристик", "плана видов характеристик"},
		"ChartOfAccounts":            {"план счетов", "плана счетов"},
		"ChartOfCalculationTypes":    {"план видов расчёта", "плана видов расчёта"},
		"ExchangePlan":               {"план обмена", "плана обмена"},
		"BusinessProcess":            {"бизнес-процесс", "бизнес-процесса"},
		"Task":                       {"задача", "задачи"}}
	cmpTotalWords = map[string]string{"сумма": "сумма", "sum": "сумма", "максимум": "наибольшее", "max": "наибольшее",
		"минимум": "наименьшее", "min": "наименьшее", "количество": "количество", "count": "количество",
		"среднее": "среднее", "avg": "среднее"}
	cmpQueryKinds = map[string]string{"регистрсведений": "InformationRegister",
		"регистрнакопления": "AccumulationRegister", "справочник": "Catalog", "документ": "Document"}

	// условие словами не прочитано – в тексте остался код (выражение, путь через точку, вызов)
	reCmpRaw     = pyre.MustCompile(`(?i)\bвыбор\b|\bкогда\b|&|[a-zа-яё]\(|[a-zа-яё]\.[a-zа-яё]`, 0)
	reCmpInt     = pyre.MustCompile(`(?<![\d.,])(\d+)\.0(?![\d.])`, 0)
	reCmpDate    = pyre.MustCompile(`\d\d\.\d\d\.\d{4}`, 0)
	reCmpPeriod  = pyre.MustCompile(`(?i)период`, 0)
	reCmpIf      = pyre.MustCompile(`(?i)\s*Если\b`, 0)
	reCmpOpened  = pyre.MustCompile(`ТипЗнч\s*\(\s*[\w.]*ПараметрКоманды\s*\)\s*=\s*Тип\s*\(\s*"ДокументСсылка\.([\w]+)"`, 0)
	reCmpGetPar  = pyre.MustCompile(`([^\W\d][\wЁё]*)\s*=\s*[\w.]*ПолучитьПараметр\s*\([^;]*?"([^\W\d][\wЁё]*)"\s*\)`, 0)
	reCmpFind    = pyre.MustCompile(`([^\W\d][\wЁё]*)\s*=\s*[^;]*?НайтиПоИмени\s*\([^;]*?,\s*"([^\W\d][\wЁё]*)"\s*\)\s*\)?\s*;`, 0)
	reCmpUse     = pyre.MustCompile(`([^\W\d][\wЁё]*)\.Использование\s*=\s*([^\W\d][\wЁё]*)\.Значение`, 0)
	reCmpSwap    = pyre.MustCompile(`([^\W\d][\wЁё]*)\.([^\W\d][\wЁё]*)\s*\(\s*([^\W\d][\wЁё]*)\.Запрос\s*\)`, 0)
	reCmpStd     = pyre.MustCompile(`(?i)СтандартнаяОбработка\s*=\s*Ложь`, 0)
	reCmpProc    = pyre.MustCompile(`(?i)КомпоновщикМакета|ПроцессорКомпоновки|ПроцессорВывода`, 0)
	reCmpQuery   = pyre.MustCompile(`(?i)\.Запрос\s*=|СтрЗаменить\s*\(\s*ТекстЗапроса`, 0)
	reCmpGetParI = pyre.MustCompile(`(?i)([^\W\d][\wЁё]*)\s*=\s*[\w.]*ПолучитьПараметр\s*\([^;]*?"([^\W\d][\wЁё]*)"\s*\)`, 0)
	reCmpAgg     = pyre.MustCompile(`(?i)\b(сумма|максимум|минимум|среднее|количество|sum|max|min|avg|count)\s*\(\s*`+
		`(различные\s+|distinct\s+)?([\wЁё.]+)\s*\)`, 0)
	reCmpChoice  = pyre.MustCompile(`(?i)\bвыбор\b`, 0)
	reCmpPct     = pyre.MustCompile(`\s*%\d+%`, 0)
	reCmpParams  = pyre.MustCompile(`&([\wЁё]+)`, 0)
	reCmpTotal   = pyre.MustCompile(`\s*(\w+)\s*\(`, 0)
	reCmpRegRecs = pyre.MustCompile(`<RegisterRecords>(.*?)</RegisterRecords>`, pyre.S)
	reCmpOptSwap = pyre.MustCompile(`ПолучитьФункциональнуюОпцию\s*\(\s*"(\w+)"\s*\)\s*Тогда\s*(\w+)\s*=\s*`+
		`СтрЗаменить\s*\(\s*\2\s*,\s*"([\w.]+)"\s*,\s*"([\w.]+)"\s*\)`, pyre.I)
	cmpMoves = []struct {
		re   *pyre.Regexp
		text string
	}{{pyre.MustCompile(`(?i)\.Отбор\b|ЭлементыОтбора|ОтборКомпоновкиДанных`, 0), "Меняет отбор настроек"},
		{pyre.MustCompile(`(?i)УсловноеОформление`, 0), "Меняет условное оформление"},
		{pyre.MustCompile(`(?i)\.Выбор\.Элементы|ДобавитьВыбранноеПоле|ВыбранноеПолеКомпоновкиДанных`, 0),
			"Меняет выбранные поля"},
		{pyre.MustCompile(`(?i)\.Структура\.|ГруппировкаКомпоновкиДанных`, 0), "Меняет группировки"}}
)

// cmpBaseKind – BASE_KINDS: данные примера на карточке «На каких данных»: вид объекта базы → (kind страницы, слово к
// числу, порядок).
type cmpBaseKind struct {
	kind  string
	words *[3]string
	order int
}

var cmpBaseKinds = map[string]cmpBaseKind{
	"Документ":            {"document", &[3]string{"документ", "документа", "документов"}, 0},
	"РегистрСведений":     {"register", &[3]string{"запись", "записи", "записей"}, 1},
	"РегистрНакопления":   {"register", &[3]string{"запись", "записи", "записей"}, 1},
	"Справочник":          {"catalog", &[3]string{"элемент", "элемента", "элементов"}, 2},
	"РегламентноеЗадание": {"task", nil, 3}}

// cmpCtx – общее шагов ленты: репо, схема, названия таблиц, перечисления, итог ядра, корень.
type cmpCtx struct {
	repo   *source.Repo
	schema *dcs.Schema
	titles *dcsfield.Titles
	enum   EnumTitle
	c      D
	root   string
	lines  []string
}

// ComposeBuild – build: лента «Сформировать» отчёта name по итогу ядра compose (core: result["compose"]) →
// {"diagram", "nodes"}. fo – значения функциональных опций профиля ({имя: bool}); opened – откуда открыт
// («Документ.Имя» | "" – из меню); base – данные базы примера, на которых формируется (records ручки: объекты и
// константы; нет – база пустая).
func ComposeBuild(repo *source.Repo, name string, compose any, fo *py.Dict[string, any], opened string,
	baseRecs any) (out D, err error) {
	err = catchAll(func() { out = composeBuild(repo, name, compose, fo, opened, baseRecs) })
	return out, err
}

func composeBuild(repo *source.Repo, name string, compose any, fo *py.Dict[string, any], opened string,
	baseRecs any) D {
	xml, _, err := repo.ObjectXML("Report", name)
	throwErr(err)
	schema, err := dcs.Load(repo, "Report", name, xml)
	throwErr(err)
	titles := dcsfield.NewTitles(dcs.MetaReader(repo))
	ms, err := repo.ModuleTexts("object", "Report", name)
	throwErr(err)
	texts := make([]string, len(ms))
	for i, x := range ms {
		texts[i] = x.Text
	}
	lines := strings.Split(strings.Join(texts, "\n"), "\n")
	root := "Report." + name
	fol := map[string]bool{}
	if fo != nil {
		for k, v := range fo.All() {
			fol[py.Lower(k)] = truthy(v)
		}
	}
	c, _ := FromJSON(compose).(D)
	if c == nil {
		c = newD()
	}
	// код снял стандартную обработку и компонует сам: ядро результата не вычисляет – строки и лист неизвестны (не 0);
	// вывел результат процессором вывода (как в ERP) – это компоновка по его схеме и настройкам (by_code), строки есть
	own := false
	if !truthy(jget(c, "by_code")) {
		for _, n := range jlist(orList(jget(c, "notes"))) {
			if strings.Contains(pyStr(n), "стандартная обработка снята") {
				own = true
				break
			}
		}
	}
	if own {
		c = c.Copy()
		c.Set("funnel", nil)
		c.Set("own", true)
	}
	x := &cmpCtx{repo, schema, titles, enumTitleOf(repo), c, root, lines}
	empty := !truthy(baseRecs)
	// шаги – вопросы аналитика по порядку: что задано, что меняет код перед выводом (если он есть), откуда строки,
	// какие попадают, как считаются показатели, как сгруппированы
	raw := []D{x.params(opened), x.composeStep(fol), x.sources(empty), x.data(empty), x.measures(), x.layout()}
	steps := []any{}
	for _, s := range raw {
		if s != nil {
			steps = append(steps, cmpStep(s, root))
		}
	}
	tables := x.tables()
	fields := newD()
	pset := map[string]bool{}
	if cells, ok := jget(c, "cells").(D); ok {
		for _, cell := range cells.Values() {
			for _, p := range jlist(orList(jget(cell, "paths"))) {
				pset[py.Lower(pyStr(p))] = true
			}
		}
	}
	ps := make([]string, 0, len(pset))
	for p := range pset {
		ps = append(ps, p)
	}
	sort.Strings(ps)
	for _, p := range ps {
		path := p
		if sf, ok := schema.Fields.Get(p); ok && sf.Path != "" {
			path = sf.Path
		}
		f := dcsfield.Field(schema, path, schema.Totals.Has(p), titles, 0, false)
		fp := pyStr(jget(f, "path"))
		if !truthy(jget(f, "path")) {
			fp = p
		}
		e := newD("title", repFTitle(schema, fp), "id", root+".Field."+fp)
		for _, k := range []string{"words", "expr", "total"} {
			if v := jget(f, k); truthy(v) {
				e.Set(k, v)
			}
		}
		ts := []any{}
		for _, s := range jlist(orList(jget(f, "sources"))) {
			if t := jget(s, "table"); truthy(t) {
				ts = append(ts, cmpTableID(t))
			}
		}
		e.Set("tables", ts)
		fields.Set(p, e)
	}
	nodes := py.NewDict[string, any]()
	for _, t := range tables.Values() {
		id := pyStr(jget(t, "id"))
		kind := "document"
		if strings.Contains(id, "Register") {
			kind = "register"
		} else if strings.HasPrefix(id, "Catalog.") {
			kind = "catalog"
		}
		nodes.Set(id, newD("id", id, "kind", kind, "title", jget(t, "title")))
	}
	// узлы, которые читают строки ленты и которых нет на схеме отчёта: опции, таблицы условий (вложенные запросы)
	objNode := func(o any) {
		kind, title := jget(o, "kind"), jget(o, "title")
		if !truthy(kind) {
			kind = "register"
		}
		if !truthy(title) {
			title = jget(o, "id")
		}
		nodes.Set(pyStr(jget(o, "id")), newD("id", jget(o, "id"), "kind", kind, "title", title))
	}
	var deep func(effs []any)
	deep = func(effs []any) {
		for _, e := range effs {
			for _, o := range jlist(orList(jget(e, "objs"))) {
				objNode(o)
			}
			deep(jlist(orList(jget(e, "sub"))))
		}
	}
	for _, st := range steps {
		deep(append(slices.Clone(jlist(orList(jget(st, "lead")))), jlist(orList(jget(st, "tail")))...))
		for _, f := range jlist(orList(jget(st, "forks"))) {
			for _, o := range jlist(orList(jget(f, "objs"))) {
				objNode(o)
			}
			for _, r := range jlist(orList(jget(f, "reads"))) {
				if s := pyStr(r); strings.HasPrefix(s, "FunctionalOption.") {
					_, n, _ := strings.Cut(s, ".")
					nodes.Set(s, newD("id", s, "kind", "option", "title", source.Humanize(n)))
				}
			}
		}
	}
	end := "не сформирован"
	if truthy(jget(c, "sheet")) {
		end = "сформирован"
	} else if own {
		end = "результат выводит код отчёта"
	}
	// строк нет (база пустая или в нужных таблицах записей нет) – каких данных не хватает: таблицы, из которых строки
	var need []any
	if empty || pyEq(jget(orDict(jget(c, "funnel")), "from"), int64(0)) {
		need = x.need()
	}
	diagram := newD("start", "Сформировать", "steps", steps, "end", end, "base", x.base(baseRecs))
	if len(need) > 0 {
		diagram.Set("need", need)
	}
	if base.Ext {
		// сверх оракула (ext_compose.go): запросы кода и правила связей записей – для «Заполнить примером»
		static := extStaticQueries(repo, c, need)
		if l := extCodeLinks(c, static); len(l) > 0 {
			diagram.Set("code_links", l)
		}
		if r := extCodeRules(c, need, static); len(r) > 0 {
			diagram.Set("code_rules", r)
		}
	}
	if own {
		diagram.Set("own", true)
	}
	if truthy(jget(c, "sheet")) {
		cells := jget(c, "cells")
		if !truthy(cells) {
			cells = newD()
		}
		diagram.Set("sheet", jget(c, "sheet"))
		diagram.Set("cells", cells)
	}
	recs, srcs := jget(c, "records"), jget(c, "sources")
	if !truthy(recs) {
		recs = []any{}
	}
	if !truthy(srcs) {
		srcs = []any{}
	}
	diagram.Set("tables", tables)
	diagram.Set("fields", fields)
	diagram.Set("recs", recs)
	diagram.Set("srcs", srcs)
	diagram.Set("notes", slices.Clone(jlist(orList(jget(c, "notes")))))
	return newD("version", ComposeVersion, "run", "compose", "nodes", nodes.Values(), "diagram", diagram)
}

// cmpIntOf – isinstance(v, int): целое JSON.
func cmpIntOf(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case int:
		return int64(x), true
	}
	return 0, false
}

// ---------- шаги ----------

// params – _params: параметры: откуда открыт отчёт (из меню – отбора нет; обработчики формы отчёта из модуля –
// развилками по коду: из какого документа открыт и что тогда делает форма) и значения параметров данных, с которыми он
// формируется. На карточке – период (первое значение-интервал), иначе периодичность, иначе вариант.
func (x *cmpCtx) params(opened string) D {
	c, schema, root := x.c, x.schema, x.root
	text := "Открыт из меню – отбора нет, параметры – варианта"
	if opened != "" {
		text = "Открыт из «" + cmpDocTitle(x.titles, opened) + "»"
	}
	rows := []any{newD("t", "", "text", text)}
	code := CodeOnly(x.lines)
	type fork struct {
		result string
		yes    []any
		objs   []any
	}
	forks := py.NewDict[string, *fork]()
	for _, p := range cmpProcs(x.lines, code) {
		if !slices.Contains(cmpOpenProcs, p.name) {
			continue
		}
		for _, f := range x.forks(code, p.a, p.b, opened) {
			cur, ok := forks.Get(f.subject)
			if !ok {
				cur = &fork{f.result, []any{}, f.objs}
				forks.Set(f.subject, cur)
			}
			was := slices.Clone(cur.yes)
			for _, e := range f.yes {
				if !slices.ContainsFunc(was, func(y any) bool { return pyEq(y, e) }) {
					cur.yes = append(cur.yes, e)
				}
			}
		}
	}
	for sj, f := range forks.All() {
		rows = append(rows, cmpFork(sj, f.result, f.yes, nil, "", f.objs, nil))
	}
	var value []any
	params := jlist(orList(jget(c, "params")))
	if len(params) == 0 {
		// ядро до параметров не дошло (код снял стандартную обработку) – значения варианта, как в панели формы
		var v0 *base.DcVariant
		if vn, ok := jget(orDict(jget(c, "variant")), "name").(string); ok {
			v0 = schema.Variant(&vn)
		} else {
			v0 = schema.Variant(nil)
		}
		if v0 == nil {
			v0 = schema.Variant(nil)
		}
		vals := py.NewDict[string, string]()
		if v0 != nil {
			vals = repVariantValues(v0)
		}
		params = []any{}
		for k, p := range schema.Params.All() {
			if v, ok := vals.Get(k); ok && !p.Restricted {
				params = append(params, newD("name", p.Name, "title", p.Title, "value", v))
			}
		}
	}
	for _, p := range params {
		v := jget(p, "value")
		t := ""
		if forks.Len() > 0 {
			t = "lit"
		}
		vs := "не задано"
		if v != nil && !isStr(v, "") {
			vs = pyStr(v)
		}
		pname, ptitle := pyStr(jget(p, "name")), pyStr(jget(p, "title"))
		rows = append(rows, newD("t", t, "text", "«"+ptitle+"» – "+vs, "node", root+".Parameter."+pname))
		if truthy(v) && !isStr(v, "не задано") && (reCmpDate.Search(pyStr(v)) != nil ||
			reCmpPeriod.Search(pname+" "+ptitle) != nil) && (value == nil || value[1] != "период") {
			value = []any{strings.ReplaceAll(pyStr(v), " - ", " – "), "период"}
		} else if value == nil && truthy(v) && py.Lower(pname) == "периодичность" {
			value = []any{v, "периодичность"}
		}
	}
	vname := pyStr(orStrAny(jget(orDict(jget(c, "variant")), "name")))
	if vname == "" {
		if v := schema.Variant(nil); v != nil {
			vname = v.Name
		}
	}
	sub := ""
	if vname != "" {
		sub = "вариант «" + source.Humanize(vname) + "»"
	}
	out := newD("id", "params", "kind", "params", "lab", "НАСТРОЙКИ", "title", "Параметры", "of", "форма", "sub", sub,
		"node", root+"#form", "tree", rows)
	if value != nil {
		out.Set("value", value)
	}
	return out
}

// orStrAny – x or "" для значения JSON (None и пусто – "").
func orStrAny(v any) any {
	if !truthy(v) {
		return ""
	}
	return v
}

// composeStep – _compose: «При компоновке результата»: частые приёмы кода отчёта словами (по месту в коде, по
// порядку), итог на данных; своего кода нет – nil (шага нет).
func (x *cmpCtx) composeStep(fo map[string]bool) D {
	c, schema, root, lines := x.c, x.schema, x.root, x.lines
	code := CodeOnly(lines)
	var proc *cmpProc
	for _, p := range cmpProcs(lines, code) {
		if slices.Contains(cmpCompose, p.name) {
			proc = &p
			break
		}
	}
	if proc == nil { // своего кода перед выводом нет – 1С компонует по схеме: шага нет
		return nil
	}
	a, b := proc.a, proc.b
	_, text := Scan(lines)
	body := strings.Join(text[a-1:b], "\n") // без комментариев, со строковыми литералами
	rows := []any{}
	params := py.NewDict[string, any]()
	for _, p := range jlist(orList(jget(c, "params"))) {
		params.Set(py.Lower(pyStr(jget(p, "name"))), p)
	}
	// приём 1: Использование элемента выбора / группировки = значение параметра настроек
	ptitle := func(k string) string {
		if p, ok := schema.Params.Get(k); ok && p.Title != "" {
			return p.Title
		}
		return source.Humanize(k)
	}
	varsParam, varsField := map[string]string{}, map[string]string{}
	for _, m := range reCmpGetPar.FindIter(body) {
		varsParam[py.Lower(m.Group(1))] = m.Group(2)
	}
	for _, m := range reCmpFind.FindIter(body) {
		varsField[py.Lower(m.Group(1))] = m.Group(2)
	}
	uses := py.NewDict[string, []string]()
	for _, m := range reCmpUse.FindIter(body) {
		pv, fld := varsParam[py.Lower(m.Group(2))], varsField[py.Lower(m.Group(1))]
		if pv != "" && fld != "" {
			got, _ := uses.Get(pv)
			uses.Set(pv, append(got, fld))
		}
	}
	for pname, flds := range uses.All() {
		on := isStr(jget(orDict(func() any { v, _ := params.Get(py.Lower(pname)); return v }()), "value"), "Да")
		var fts []string
		for _, f := range flds {
			t := "«" + repFTitle(schema, f) + "»"
			if !slices.Contains(fts, t) {
				fts = append(fts, t)
			}
		}
		ftxt := strings.Join(fts, " и ")
		title := source.Humanize(pname)
		if schema.Params.Has(py.Lower(pname)) {
			title = ptitle(py.Lower(pname))
		}
		res := "нет"
		if on {
			res = "да"
		}
		rows = append(rows, cmpFork("«"+title+"»", res, []any{"Колонка и группировка " + ftxt + " выводятся"},
			[]any{"Колонка и группировка " + ftxt + " не выводятся"}, "", nil, []any{root + ".Parameter." + pname}))
	}
	// приём 2: процедура общего модуля меняет текст запроса набора (подстановка таблицы по опции)
	for _, m := range reCmpSwap.FindIter(body) {
		mod, pr := m.Group(1), m.Group(2)
		opt, old, nw, ok := cmpQuerySwap(x.repo, mod, pr)
		if !ok {
			rows = append(rows, newD("t", "", "text", "Вызывает «"+source.Humanize(pr)+"» модуля «"+mod+
				"» – может изменить запрос набора"))
			continue
		}
		// исход – по исполнению: код заменил таблицу в запросе набора – опция включена, не заменил – выключена
		changed := false
		for _, s := range jlist(orList(jget(c, "sets"))) {
			if truthy(jget(s, "changed")) {
				changed = true
				break
			}
		}
		res := "?"
		if changed {
			res = "да"
		} else if jget(c, "std") != nil {
			res = "нет"
		} else if v, ok := fo[py.Lower(opt)]; ok {
			res = map[bool]string{true: "да", false: "нет"}[v]
		}
		told, tnew := cmpTableTitle(schema, x.titles, old), cmpTableTitle(schema, x.titles, nw)
		rows = append(rows, cmpFork("Опция «"+source.Humanize(opt)+"» включена", res,
			[]any{"Запрос читает «" + tnew + "» вместо «" + told + "»"},
			[]any{"Даты и строки – из «" + told + "», как в схеме"}, "", nil, []any{"FunctionalOption." + opt}))
	}
	for _, ch := range jlist(orList(jget(c, "changed"))) {
		use := "не используется"
		if truthy(jget(ch, "use")) {
			use = "используется"
		}
		rows = append(rows, newD("t", "lit", "text", "Код поменял: "+pyStr(jget(ch, "what"))+" «"+
			source.Humanize(pyStr(orStrAny(jget(ch, "name"))))+"» – "+use))
	}
	for _, s := range jlist(orList(jget(c, "sets"))) {
		if truthy(jget(s, "changed")) {
			rows = append(rows, newD("t", "lit", "text", "Запрос набора данных код изменил – данные по новому тексту"))
			break
		}
	}
	have := map[string]bool{}
	for _, r := range rows {
		if t := jget(r, "text"); truthy(t) {
			have[pyStr(t)] = true
		}
		if f := jget(r, "fork"); truthy(f) {
			have[pyStr(jget(f, "text"))] = true
		}
		for _, y := range jlist(orList(jget(orDict(jget(r, "fork")), "yes"))) {
			if s, ok := y.(string); ok {
				have[s] = true
			}
		}
	}
	rows = append(rows, x.codeMoves(body, have)...)
	if len(rows) == 0 {
		rows = append(rows, newD("t", "", "text", "Код отчёта перед выводом – по кнопке «Показать код»"))
	}
	codeLines := []any{}
	for _, l := range lines[a-1 : b] {
		if len(codeLines) == 60 {
			break
		}
		codeLines = append(codeLines, py.RStrip(l))
	}
	state := "off"
	if truthy(jget(c, "handler")) {
		state = "on"
	}
	return newD("id", "compose", "kind", "event", "lab", "ПЕРЕД ВЫВОДОМ", "title", "При компоновке результата", "of",
		"объект", "sub", "меняет настройки и запрос", "tree", rows, "node", root+"#event.OnComposeResult", "code",
		codeLines, "state", state)
}

// writers – _writers: строка «кто пишет» – под строкой регистра-источника (sub): документы, движения которых он
// (регистраторы, по метаданным – без поиска по коду), все – строками под ней, по документу на строку; независимый
// регистр сведений – записи ставит код или пользователь; не регистр – nil.
func (x *cmpCtx) writers(tid string) D {
	k, n, _ := strings.Cut(tid, ".")
	if !slices.Contains(cmpRegisters, k) {
		return nil
	}
	var docs []any
	if catchAll(func() {
		rev, err := reverse(x.repo, k, n)
		throwErr(err)
		for _, r := range jlist(jget(rev, "registrars")) {
			if isStr(jget(r, "type"), "Document") {
				docs = append(docs, r)
			}
		}
	}) != nil { // поиск по XML не удался: строки нет (неизвестно, а не «никто»)
		return nil
	}
	if len(docs) == 0 {
		if k == "InformationRegister" {
			return newD("t", "", "text", "Записи ставит код или пользователь, не проведение документов")
		}
		return nil
	}
	type obj struct {
		d     D
		regs  int
		title string
	}
	regs := map[string]int{}
	for _, d := range docs {
		regs[pyStr(jget(d, "name"))] = cmpRecordsCount(x.repo, pyStr(jget(d, "name")))
	}
	objs := make([]obj, len(docs))
	for i, d := range docs {
		dn := pyStr(jget(d, "name"))
		t := x.titles.Table("Document", dn)
		objs[i] = obj{newD("id", "Document."+dn, "kind", "document", "title", t), regs[dn], t}
	}
	// первыми – документы, у которых движений меньше: они о таблице и говорят
	sort.SliceStable(objs, func(i, j int) bool {
		if objs[i].regs != objs[j].regs {
			return objs[i].regs < objs[j].regs
		}
		return objs[i].title < objs[j].title
	})
	if len(objs) == 1 {
		return newD("t", "", "text", "Пишет «"+objs[0].title+"»", "objs", []any{objs[0].d})
	}
	sub := make([]any, len(objs))
	for i, o := range objs {
		sub[i] = newD("t", "", "text", "«"+o.title+"»", "objs", []any{o.d})
	}
	// без «: » – страница делит строку по нему на холст и панель
	return newD("t", "", "text", "Пишут "+itoa(len(objs))+" "+cmpPlural(int64(len(objs)), "документ", "документа",
		"документов"), "sub", sub)
}

// cmpRecordsCount – _records_count: сколько регистров пишет документ name (движения – RegisterRecords в XML); XML не
// прочитан – в конец.
func cmpRecordsCount(repo *source.Repo, name string) int {
	text := ""
	if catchAll(func() {
		t, _, err := repo.ObjectXML("Document", name)
		throwErr(err)
		text = t
	}) != nil { // объект не прочитан: порядок не важен
		return 1_000_000
	}
	m := reCmpRegRecs.Search(text)
	if m == nil {
		return 1_000_000
	}
	return strings.Count(m.Group(1), "<xr:Item")
}

// cmpWhat – _what: таблица источника словами: «Название» (остатки и обороты), табличная часть – с ней; kind – и вид
// таблицы в скобках.
func cmpWhat(part any, kind bool) string {
	var how []string
	if kind {
		k, _, _ := strings.Cut(pyStr(jget(part, "id")), ".")
		if w, ok := cmpKindOf[k]; ok && w[0] != "" {
			how = append(how, w[0])
		}
	}
	if v := jget(part, "virt"); truthy(v) {
		how = append(how, pyStr(v))
	}
	out := "«" + pyStr(jget(part, "title")) + "»"
	if len(how) > 0 {
		out += " (" + strings.Join(how, ", ") + ")"
	}
	if ts := jget(part, "ts"); truthy(ts) {
		out += ", табличная часть «" + pyStr(ts) + "»"
	}
	return out
}

// sources – _sources: откуда строки: таблицы запроса набора (временные – таблицами базы, из которых их наполнили), как
// присоединены и по каким полям, у регистра – какие документы пишут его движения; наборов несколько – набор одной
// строкой, объединение, набор-объект и связи наборов – строками. На карточке – сколько таблиц и сколько строк после
// соединений на данных.
func (x *cmpCtx) sources(empty bool) D {
	c, schema := x.c, x.schema
	sets := repQuerySets(schema)
	fun := orDict(jget(c, "funnel"))
	type set struct {
		label, note string
		parts       []any
	}
	got := make([]set, len(sets))
	var ids []string
	for i, qs := range sets {
		var fr any
		if qs.note != "object" {
			for _, r := range repQueryRows(schema, qs.ds, x.titles, x.enum, nil) {
				if isStr(jget(r, "kind"), "from") {
					fr = r
					break
				}
			}
		}
		uniq := py.NewDict[string, any]()
		for _, p := range jlist(orList(jget(orDict(fr), "parts"))) {
			if truthy(jget(p, "title")) {
				uniq.Set(pyStr(jget(p, "id"))+"\x00"+pyRepr(jget(p, "ts")), p)
			}
		}
		got[i] = set{qs.label, qs.note, uniq.Values()}
		for _, p := range got[i].parts {
			if id := pyStr(jget(p, "id")); !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	rows := []any{}
	said := map[string]bool{}
	tableRows := func(parts []any) []any {
		out := []any{}
		for i, part := range parts {
			id := pyStr(jget(part, "id"))
			// «к каждой – строки «Х»» – короче, «к каждой – «Х»»
			how := strings.ReplaceAll(pyStr(orStrAny(jget(part, "how"))), "к каждой – строки", "к каждой –")
			text := "Из " + cmpWhat(part, true)
			if i > 0 {
				text = upperFirst(how) + " " + cmpWhat(part, true)
				if on := jget(part, "on"); truthy(on) {
					text += " с тем же " + pyStr(on)
				}
			}
			row := newD("t", "", "text", text, "objs", []any{cmpObj(id, x.titles)})
			// кто пишет таблицу – строкой под ней (таблица уже была выше – там)
			var w D
			if !said[id] {
				w = x.writers(id)
			}
			said[id] = true
			if w != nil {
				row.Set("sub", []any{w})
			}
			out = append(out, row)
		}
		return out
	}
	if len(sets) == 1 && got[0].note != "object" {
		if len(got[0].parts) == 0 {
			rows = append(rows, newD("t", "", "text",
				"Таблицы запроса не прочитаны – текст запроса по кнопке «Показать код»"))
		}
		rows = append(rows, tableRows(got[0].parts)...)
	} else {
		var unions []string
		for _, g := range got {
			if g.note != "" && g.note != "object" && !slices.Contains(unions, g.note) {
				unions = append(unions, g.note)
			}
		}
		if len(unions) > 0 {
			u := strings.Join(unions, ", ")
			rows = append(rows, newD("t", "", "text", upperFirst(u)+" – строки "+itoa(len(sets))+" "+
				cmpPlural(int64(len(sets)), "набора", "наборов", "наборов")+" вместе"))
		}
		// набор – строкой, его таблицы (и кто их пишет) – под ней, как у отчёта с одним набором
		for _, g := range got {
			switch {
			case g.note == "object":
				rows = append(rows, newD("t", "", "text", "«"+g.label+"» – строки даёт код отчёта (внешний набор данных)"))
			case len(g.parts) == 0:
				rows = append(rows, newD("t", "", "text", "«"+g.label+"» – таблицы запроса не прочитаны"))
			default:
				n := int64(len(g.parts))
				rows = append(rows, newD("t", "", "text", "«"+g.label+"» – "+canonInt(n)+" "+
					cmpPlural(n, "таблица", "таблицы", "таблиц"), "sub", tableRows(g.parts)))
			}
		}
	}
	// связи наборов – по паре наборов одной строкой (без «: » – страница делит строку по нему на холст и панель)
	pairs := py.NewDict[[2]string, []string]()
	for _, ln := range schema.Links {
		k := [2]string{ln.Src, ln.Dst}
		fs, _ := pairs.Get(k)
		pairs.Set(k, append(fs, source.Humanize(ln.DstExpr)))
	}
	for ab, fs := range pairs.All() {
		rows = append(rows, newD("t", "", "text", "К строкам «"+source.Humanize(ab[0])+"» – строки «"+
			source.Humanize(ab[1])+"» с тем же "+cmpJoinQ(fs)))
	}
	n := int64(len(ids))
	cnt, isCnt := cmpIntOf(jget(fun, "from"))
	how := "на этих данных"
	switch {
	case empty:
		how = "база пустая"
	case isCnt && len(sets) == 1:
		how = canonInt(cnt) + " " + cmpPlural(cnt, "строка", "строки", "строк")
	case truthy(jget(c, "own")):
		how = "строки не посчитаны"
	}
	out := newD("id", "sources", "kind", "data", "lab", "ДАННЫЕ", "title", "Откуда строки", "of", "платформа", "sub",
		"запрос схемы компоновки", "tree", rows)
	if n > 0 {
		out.Set("value", []any{canonInt(n) + " " + cmpPlural(n, "таблица", "таблицы", "таблиц"), how})
	}
	return out
}

func canonInt(n int64) string { return pyStr(n) }

// cmpInt – _int: «1.0» → «1» (число разбора – с точкой).
func cmpInt(text string) string { return reCmpInt.Sub(`\1`, text, 0) }

// cmpJoinQ – _join_q: «А», «Б» и «В» (повторы – одним).
func cmpJoinQ(items []string) string {
	var qs []string
	for _, x := range items {
		if q := "«" + x + "»"; !slices.Contains(qs, q) {
			qs = append(qs, q)
		}
	}
	if len(qs) == 1 {
		return qs[0]
	}
	return strings.Join(qs[:len(qs)-1], ", ") + " и " + qs[len(qs)-1]
}

// data – _data: отбор строк: условия ГДЕ и ИМЕЮЩИЕ запроса набора словами, у каждого – сколько строк осталось на данных
// (условия запросов временных таблиц – без счёта: воронка ядра – у итогового запроса; наборов несколько – по набору,
// все, без счёта); условия, которых словами не прочесть, – одной строкой с числом; отбор варианта – строкой. На
// карточке – сколько строк в отчёте и из скольких. empty – база примера пустая.
func (x *cmpCtx) data(empty bool) D {
	c, schema, root := x.c, x.schema, x.root
	var sets []repQSet
	for _, qs := range repQuerySets(schema) {
		if qs.note != "object" {
			sets = append(sets, qs)
		}
	}
	vals := py.NewDict[string, string]()
	for _, p := range jlist(orList(jget(c, "params"))) {
		v := ""
		if isStr(jget(p, "value"), "Да") {
			v = "да"
		} else if isStr(jget(p, "value"), "Нет") {
			v = "нет"
		}
		vals.Set(py.Lower(pyStr(jget(p, "name"))), v)
	}
	given := py.NewDict[string, string]()
	for k, v := range vals.All() {
		if v != "" {
			given.Set(k, v)
		}
	}
	one := len(sets) == 1
	fun := any(newD())
	if one {
		fun = orDict(jget(c, "funnel"))
	}
	own := truthy(jget(c, "own"))
	rows := []any{}
	raw := 0
	for _, qs := range sets {
		var mine []D
		where := jlist(orList(jget(fun, "where")))
		prev, wi := jget(fun, "from"), 0
		for _, r := range repQueryRows(schema, qs.ds, x.titles, x.enum, given) {
			if isStr(jget(r, "kind"), "from") {
				continue
			}
			objs := []any{}
			for _, o := range jlist(orList(jget(r, "objs"))) {
				objs = append(objs, cmpObj(pyStr(o), x.titles))
			}
			var n any
			switch {
			case truthy(jget(r, "group")):
				if _, ok := cmpIntOf(jget(fun, "having")); ok {
					n = jget(fun, "having")
				}
				if _, ok := cmpIntOf(jget(fun, "groups")); ok {
					prev = jget(fun, "groups")
				}
			case truthy(jget(r, "temp")):
			default:
				if wi < len(where) {
					n = where[wi]
				}
				wi++
			}
			text := pyStr(jget(r, "text"))
			ni, nInt := cmpIntOf(n)
			if reCmpRaw.Search(text) != nil {
				raw++
				if nInt {
					prev = n
				}
				continue
			}
			pi, pInt := cmpIntOf(prev)
			var cut int64
			left := ""
			if pInt && nInt {
				cut = pi - ni
				left = "осталось " + canonInt(ni) + " из " + canonInt(pi)
			}
			ids := make([]any, len(objs))
			for i, o := range objs {
				ids[i] = jget(o, "id")
			}
			switch {
			case truthy(jget(r, "temp")):
				no := pyStr(orStrAny(jget(r, "no")))
				mine = append(mine, cmpFork(upperFirst(text), "?", []any{"Строка – в отчёт"}, []any{upperFirst(no)}, "",
					objs, ids))
			case truthy(jget(r, "param")):
				// условие по булеву параметру: «да» – в отчёте только строки, где ...; «нет» – строк не отсекает
				pn := pyStr(jget(r, "param"))
				val, _ := vals.Get(py.Lower(pn))
				res := "?"
				if val == "да" || val == "нет" {
					res = val
				}
				yes := pyStr(orStrAny(jget(r, "yes")))
				title := source.Humanize(pn)
				if p, ok := schema.Params.Get(py.Lower(pn)); ok && p.Title != "" {
					title = p.Title
				}
				mine = append(mine, cmpFork("«"+title+"»", res, []any{upperFirst(yes)}, []any{"Строк не отсекает"}, left,
					objs, append([]any{root + ".Parameter." + pn}, ids...)))
			default:
				no := pyStr(orStrAny(jget(r, "no")))
				what := "Строка"
				if truthy(jget(r, "group")) {
					what = "Группа"
				}
				res := "да"
				if cut != 0 || !one || own {
					res = "?"
				}
				yes := what + " – в отчёт"
				if nInt {
					yes += ": " + canonInt(ni)
				}
				no = upperFirst(no)
				if cut != 0 {
					no += ": " + canonInt(cut)
				}
				mine = append(mine, cmpFork(cmpInt(upperFirst(text)), res, []any{yes}, []any{no}, left, objs, ids))
			}
			if nInt {
				prev = n
			}
		}
		// наборов несколько: имя набора – в самой развилке, повторы – одной
		seen := map[string]bool{}
		for _, f := range mine {
			fk := jget(f, "fork").(D)
			t := pyStr(jget(fk, "text"))
			if seen[t] {
				continue
			}
			seen[t] = true
			if !one {
				fk.Set("text", "«"+qs.label+"» – "+py.Lower(py.Slice(t, 0, 1))+py.Slice(t, 1, py.Len(t)))
			}
			rows = append(rows, f)
		}
	}
	if raw > 0 {
		rows = append(rows, newD("t", "lit", "text", "Ещё "+itoa(raw)+" "+cmpPlural(int64(raw), "условие", "условия",
			"условий")+" – выражением кодом, словами не прочесть"))
	}
	if f, ok := cmpIntOf(jget(c, "filter")); ok && f != 0 {
		rows = append(rows, newD("t", "lit", "text", "Отбор варианта убрал "+canonInt(f)+" "+cmpPlural(f, "запись",
			"записи", "записей")))
	}
	if len(rows) == 0 {
		rows = append(rows, newD("t", "", "text", "Условий нет – в отчёт все строки таблиц"))
	}
	total, ok := cmpIntOf(jget(fun, "rows"))
	if !ok {
		total = int64(len(jlist(orList(jget(c, "records")))))
	}
	got, gInt := cmpIntOf(jget(fun, "from"))
	tw := canonInt(total) + " " + cmpPlural(total, "строка", "строки", "строк")
	var value []any
	switch {
	case empty:
		value = []any{tw, "база пустая"}
	case own:
		value = []any{"строки не посчитаны", "результат готовит код"}
	case gInt && got != total:
		value = []any{tw, "из " + canonInt(got)}
	default:
		value = []any{tw, "на этих данных"}
	}
	return newD("id", "data", "kind", "data", "lab", "ОТБОР", "title", "Отбор строк", "of", "платформа", "sub",
		"условия запроса", "tree", rows, "value", value)
}

// cmpAggWords – _agg_words: выражение итога ресурса без слов ядра → «сумма «Поле»» по последнему агрегату выражения
// (ВЫБОР вокруг – «по условию»); не прочесть – "".
func cmpAggWords(schema *dcs.Schema, expr string) string {
	var last *pyre.Match
	for _, m := range reCmpAgg.FindIter(expr) {
		if m.Group(2) == "" {
			last = m
		}
	}
	if last == nil {
		return ""
	}
	word := cmpTotalWord(last.Group(1) + "(")
	if word == "" {
		word = py.Lower(last.Group(1))
	}
	out := word + " «" + repFTitle(schema, last.Group(3)) + "»"
	if reCmpChoice.Search(expr) != nil {
		out += " – по условию"
	}
	return out
}

// measures – _measures: показатели: ресурсы схемы и вычисляемые поля – выражением словами (не прочесть – агрегат
// выражения итога, у вычисляемого поля – от каких параметров зависит), строка – к полю отчёта на схеме, от таблиц, из
// которых значение; все. Нет – отчёт-список.
func (x *cmpCtx) measures() D {
	schema, root := x.schema, x.root
	rows := []any{}
	for p, t := range schema.Totals.All() {
		path := p
		if sf, ok := schema.Fields.Get(p); ok && sf.Path != "" {
			path = sf.Path
		}
		f := dcsfield.Field(schema, path, true, x.titles, 0, false)
		fp := p
		if v := jget(f, "path"); truthy(v) {
			fp = pyStr(v)
		}
		title := pyStr(jget(f, "title"))
		if title == "" {
			title = repFTitle(schema, fp)
		}
		title = reCmpPct.Sub("", title, 0)
		tw := cmpTotalWord(t)
		words := ""
		if w := pyStr(orStrAny(jget(f, "words"))); w != "" && reCmpRaw.Search(w) == nil {
			words = w
		}
		var text string
		switch {
		case words != "":
			text = "«" + title + "» = " + words
			if tw != "" && !strings.HasPrefix(words, tw) {
				text += " (" + tw + ")"
			}
		case cmpAggWords(schema, t) != "":
			text = "«" + title + "» = " + cmpAggWords(schema, t)
		default:
			text = "«" + title + "» – итог выражением кодом"
		}
		from := []any{}
		for _, s := range jlist(orList(jget(f, "sources"))) {
			if tb := jget(s, "table"); truthy(tb) {
				from = append(from, cmpTableID(tb))
			}
		}
		rows = append(rows, newD("t", "lit", "text", cmpInt(text), "node", root+".Field."+fp, "from", from))
	}
	for p, cf := range schema.Calc.All() {
		if schema.Totals.Has(p) {
			continue
		}
		f := dcsfield.Field(schema, cf.Path, false, x.titles, 0, false)
		title := pyStr(jget(f, "title"))
		if title == "" {
			title = repFTitle(schema, cf.Path)
		}
		words := ""
		if w := pyStr(orStrAny(jget(f, "words"))); w != "" && reCmpRaw.Search(w) == nil {
			words = w
		}
		pars := cmpParamsUniq(cf.Expr, schema)
		var text string
		switch {
		case words != "":
			text = "«" + title + "» = " + words + " (вычисляемое поле)"
		case len(pars) > 0:
			bare := make([]string, len(pars))
			for i, q := range pars {
				bare[i] = strings.Trim(q, "«»")
			}
			text = "«" + title + "» – вычисляемое поле, зависит от " + cmpJoinQ(bare)
		default:
			text = "«" + title + "» – вычисляемое поле, выражение кодом"
		}
		rows = append(rows, newD("t", "lit", "text", text, "node", root+".Field."+cf.Path))
	}
	n := int64(len(rows))
	if len(rows) == 0 {
		rows = append(rows, newD("t", "", "text", "Показателей нет – отчёт выводит строки списком"))
	}
	sub := "список"
	if n > 0 {
		sub = canonInt(n) + " " + cmpPlural(n, "показатель", "показателя", "показателей")
	}
	return newD("id", "measures", "kind", "data", "lab", "ПОКАЗАТЕЛИ", "title", "Показатели", "of", "платформа",
		"sub", sub, "tree", rows)
}

// cmpParamsUniq – параметры выражения вычисляемого поля по порядку без повторов (dict.fromkeys по имени) словами:
// «Заголовок».
func cmpParamsUniq(expr string, schema *dcs.Schema) []string {
	var names, out []string
	for _, m := range reCmpParams.FindIter(expr) {
		if n := m.Group(1); !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	for _, n := range names {
		t := source.Humanize(n)
		if sp, ok := schema.Params.Get(py.Lower(n)); ok && sp.Title != "" {
			t = sp.Title
		}
		out = append(out, "«"+t+"»")
	}
	return out
}

// layout – _layout: группировки: как вариант раскладывает строки – группировки строк по вложенности, колонок,
// выбранные поля, если группировок нет; у строки – поле отчёта на схеме.
func (x *cmpCtx) layout() D {
	schema, root := x.schema, x.root
	var v *base.DcVariant
	if vn, ok := jget(orDict(jget(x.c, "variant")), "name").(string); ok {
		v = schema.Variant(&vn)
	} else {
		v = schema.Variant(nil)
	}
	if v == nil {
		v = schema.Variant(nil)
	}
	if v == nil {
		return nil
	}
	axes := repVariantAxes(v.Settings)
	chain := func(paths []string) string {
		out := make([]string, len(paths))
		for i, p := range paths {
			out[i] = "«" + repFTitle(schema, p) + "»"
		}
		return strings.Join(out, " → ")
	}
	rows := []any{}
	if len(axes.rows) > 0 {
		rows = append(rows, newD("t", "", "text", "Строки по "+chain(axes.rows), "node", root+".Field."+axes.rows[0]))
	}
	if len(axes.cols) > 0 {
		rows = append(rows, newD("t", "", "text", "Колонки по "+chain(axes.cols), "node", root+".Field."+axes.cols[0]))
	}
	if len(rows) == 0 {
		var shown []string
		for _, s := range axes.shown {
			if !schema.Totals.Has(py.Lower(s)) {
				shown = append(shown, s)
			}
		}
		text := "Без группировок – записи списком"
		if len(shown) > 0 {
			text += " – " + chain(shown)
		}
		rows = append(rows, newD("t", "", "text", text))
	}
	return newD("id", "layout", "kind", "params", "lab", "ВИД", "title", "Группировки", "of", "форма", "sub",
		"вариант «"+source.Humanize(v.Name)+"»", "tree", rows)
}

// base – _base: данные базы примера (records: «Вид.Имя» → строки; константы – «Константы.Имя» → значение) → строки
// карточки «На каких данных» по порядку (документы, записи регистров, справочники, регламентные задания, константы
// одной строкой): [{"id"?, "kind", "title", "value"}]; база пустая – [].
func (x *cmpCtx) base(records any) []any {
	type item struct {
		order int
		title string
		d     D
	}
	var out []item
	consts := 0
	if truthy(records) {
		for _, key := range jlist(records) {
			rows := jget(records, pyStr(key))
			k, n, _ := strings.Cut(py.Strip(pyStr(key)), ".")
			if l := py.Lower(k); l == "константы" || l == "constants" {
				consts++
				continue
			}
			bk, ok := cmpBaseKinds[k]
			if !ok {
				bk = cmpBaseKind{"object", nil, 4}
			}
			cnt := int64(1)
			if l, ok := rows.([]any); ok {
				cnt = int64(len(l))
			}
			en, hasEn := source.RuTypes.Get(k)
			title := source.Humanize(n)
			if hasEn {
				title = x.titles.Table(en, n)
			}
			d := newD()
			if hasEn {
				d.Set("id", en+"."+n)
			}
			value := "исполняется"
			if bk.words != nil {
				value = canonInt(cnt) + " " + cmpPlural(cnt, bk.words[0], bk.words[1], bk.words[2])
			}
			d.Set("kind", bk.kind)
			d.Set("title", title)
			d.Set("value", value)
			out = append(out, item{bk.order, title, d})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].order != out[j].order {
			return out[i].order < out[j].order
		}
		return out[i].title < out[j].title
	})
	rows := []any{}
	for _, it := range out {
		rows = append(rows, it.d)
	}
	if consts > 0 {
		rows = append(rows, newD("kind", "constant", "title", "Константы", "value", itoa(consts)))
	}
	return rows
}

// need – _need: таблицы базы, из которых отчёт берёт строки (report.source_tables), – чего не хватает, когда строк
// нет: [{"id", "kind", "title", "what": вид таблицы, "fill": записи этой таблицы придумывает «Заполнить примером»}].
func (x *cmpCtx) need() []any {
	out := []any{}
	tids := repSourceTables(x.schema, x.titles, x.enum)
	var reads map[string][]any
	if base.Ext {
		code, rs := extCodeTables(x.c)
		tids, reads = repUniq(append(append(tids, extSourceTables(x.schema, x.titles)...), code...)), rs
	}
	for _, tid := range tids {
		k, _, _ := strings.Cut(tid, ".")
		o := cmpObj(tid, x.titles)
		o.Set("what", cmpKindOf[k][0])
		_, fill := cfTables[k]
		o.Set("fill", fill)
		if r := reads[tid]; len(r) > 0 {
			o.Set("reads", r) // сверх оракула: что читает код отчёта (ext_compose.go)
		}
		out = append(out, o)
	}
	return out
}

// cmpObj – _obj: id таблицы («InformationRegister.Имя») → значок объекта на строке: {id, kind, title}.
func cmpObj(oid string, titles *dcsfield.Titles) D {
	k, n, _ := strings.Cut(oid, ".")
	kind := map[string]string{"InformationRegister": "register", "AccumulationRegister": "register",
		"Catalog": "catalog", "Document": "document"}[k]
	if kind == "" {
		kind = "register"
	}
	return newD("id", oid, "kind", kind, "title", titles.Table(k, n))
}

// ---------- шаг ленты в формате шагов «Провести» (docs/flow.md, diagram.steps) ----------

// cmpStep – _step: шаг ленты (строки tree: «f» – развилка; «» – строка шага, «lit» – строка после развилок) → шаг
// диаграммы: id «Report.X#compose.<шаг>», развилки (fork: вопрос, исход – result, ходы веток yes / no – effects, итог
// на данных – note, таблицы – objs), строки до развилок – lead, после – tail; на карточке – fill. Свои поля ленты:
// kind, lab, sub, node, sheet, cells, code.
func cmpStep(s D, root string) D {
	sid := root + "#compose." + pyStr(jget(s, "id"))
	lead, forks, tail := []any{}, []any{}, []any{}
	for _, r := range jlist(orList(jget(s, "tree"))) {
		if isStr(jget(r, "t"), "f") && truthy(jget(r, "fork")) {
			fk := jget(r, "fork").(D).Copy()
			fk.Set("id", sid+"#f"+itoa(len(forks)))
			for _, b := range []string{"yes", "no"} {
				effs := []any{}
				for _, e := range jlist(orList(jget(fk, b))) {
					effs = append(effs, cmpEff(e))
				}
				fk.Set(b, newD("effects", effs, "code", []any{}, "empty", len(effs) == 0, "nodes", []any{}))
			}
			forks = append(forks, fk)
			continue
		}
		if len(forks) > 0 || isStr(jget(r, "t"), "lit") {
			tail = append(tail, cmpEff(r))
		} else {
			lead = append(lead, cmpEff(r))
		}
	}
	// на карточке – значение шага или его пояснение; does – чтобы шаг со строками без развилок не был бледным
	does := newD()
	if len(lead) > 0 || len(tail) > 0 {
		does.Set("says", len(lead)+len(tail))
	}
	state := jget(s, "state")
	if !truthy(state) {
		state = "on"
	}
	out := newD("id", sid, "title", orStrAny(jget(s, "title")), "of", orStrAny(jget(s, "of")), "state", state,
		"does", does, "forks", forks, "lead", lead, "tail", tail, "kind", jget(s, "kind"), "lab", jget(s, "lab"))
	if v := jget(s, "value"); truthy(v) {
		l := jlist(v)
		out.Set("fill", newD("value", l[0], "how", l[1]))
	} else if sub := jget(s, "sub"); truthy(sub) {
		out.Set("fill", newD("value", sub))
	}
	for _, k := range []string{"node", "code", "sub"} {
		if v := jget(s, k); truthy(v) {
			out.Set(k, v)
		}
	}
	return out
}

// cmpEff – _eff: строка ленты → ход (Effect): kind note, текст, таблицы – objs, узел – node, вложенные строки – sub.
func cmpEff(r any) D {
	if s, ok := r.(string); ok {
		return newD("kind", "note", "text", s)
	}
	kind := jget(r, "kind")
	if !truthy(kind) {
		kind = "note"
	}
	out := newD("kind", kind, "text", orStrAny(jget(r, "text")))
	for _, k := range []string{"objs", "node", "from", "note"} {
		if v := jget(r, k); truthy(v) {
			out.Set(k, v)
		}
	}
	if sub := jget(r, "sub"); truthy(sub) {
		effs := []any{}
		for _, x := range jlist(sub) {
			effs = append(effs, cmpEff(x))
		}
		out.Set("sub", effs)
	}
	return out
}

// cmpFork – _fork: развилка ленты: вопрос (subject), исход ("да" | "нет" | "?" – часть строк так, часть иначе), ходы
// веток; note, objs, nodes – пусто – нет.
func cmpFork(subject, result string, yes, no []any, note string, objs, nodes []any) D {
	if yes == nil {
		yes = []any{}
	}
	if no == nil {
		no = []any{}
	}
	f := newD("text", subject, "result", result, "yes", slices.Clone(yes), "no", slices.Clone(no))
	if note != "" {
		f.Set("note", note)
	}
	if len(objs) > 0 {
		f.Set("objs", objs)
	}
	if len(nodes) > 0 {
		f.Set("reads", nodes)
	}
	return newD("t", "f", "fork", f)
}

// ---------- код ----------

type cmpProc struct {
	name string
	a, b int
}

// cmpProcs – _procs: процедуры модуля → [(имя в нижнем регистре, строка объявления, строка конца)] по порядку.
func cmpProcs(lines, code []string) []cmpProc {
	var out []cmpProc
	for n, sp := range Procedures(lines, code).All() {
		out = append(out, cmpProc{n, sp.a, sp.b})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].a < out[j].a })
	return out
}

type cmpOpenFork struct {
	subject, result string
	yes, objs       []any
}

// forks – _forks: развилки «Если» процедуры (строки a...b) – частое условие: открыт из объекта (тип параметра команды)
// → [(вопрос, исход, ходы ветки «да» словами, значки)]; не прочесть условие – нет развилки.
func (x *cmpCtx) forks(code []string, a, b int, opened string) []cmpOpenFork {
	var out []cmpOpenFork
	rd := NewReader(x.lines, py.NewDict[string, Name](), "write", nil, false, nil, nil)
	for k := a; k <= b; {
		var blk *Block
		if reCmpIf.Match(code[k-1]) != nil {
			blk = IfBlock(x.lines, k, code)
		}
		if blk == nil {
			k++
			continue
		}
		src := ConditionSource(x.lines, blk)
		if m := reCmpOpened.Search(src); m != nil {
			doc := "Документ." + m.Group(1)
			then := blk.Then
			var yes []any
			for _, e := range jlist(orList(jget(rd.Branch(&then, false), "effects"))) {
				yes = append(yes, cmpEffText(e))
			}
			res := "нет"
			if opened == doc {
				res = "да"
			}
			t := cmpDocTitle(x.titles, doc)
			out = append(out, cmpOpenFork{"Открыт из «" + t + "»", res, yes,
				[]any{newD("id", "Document."+m.Group(1), "kind", "document", "title", t)}})
			k = blk.Then[1] + 1
			continue
		}
		k++
	}
	return out
}

// cmpEffText – _eff_text: ход ветки обработчика открытия словами: отказ – форма не открывается (а не запись).
func cmpEffText(e any) string {
	if isStr(jget(e, "kind"), "refuse") {
		return "Форма не открывается"
	}
	return upperFirst(pyStr(orStrAny(jget(e, "text"))))
}

// codeMoves – _code_moves: что делает код перед выводом – по приёмам платформы (имена конфигурации – только из самого
// кода): снимает стандартную обработку и компонует сам, меняет текст запроса набора, ставит параметры данных, отбор,
// оформление, выбранные поля, группировки. → строки шага.
func (x *cmpCtx) codeMoves(body string, have map[string]bool) []any {
	schema := x.schema
	var out []D
	if reCmpStd.Search(body) != nil {
		how := "– результат готовит код"
		if reCmpProc.Search(body) != nil {
			how = "и выводит результат сам"
		}
		out = append(out, newD("t", "", "text", "Снимает стандартную обработку: компонует по схеме отчёта "+how))
	}
	if reCmpQuery.Search(body) != nil {
		out = append(out, newD("t", "", "text", "Меняет текст запроса набора перед компоновкой"))
	}
	// параметр ставит – переменной из ПолучитьПараметр присваивают Значение или Использование (а не только читают)
	var names []string
	for _, m := range reCmpGetParI.FindIter(body) {
		re := pyre.MustCompile(`(?i)\b`+m.Group(1)+`\.(?:Значение|Использование)\s*=`, 0)
		if re.Search(body) != nil && !slices.Contains(names, m.Group(2)) {
			names = append(names, m.Group(2))
		}
	}
	// параметр уже развилкой шага (приём 1: «Использование» по его значению) – не повторять
	var said strings.Builder
	for t := range have {
		said.WriteString(t)
		said.WriteString(" ")
	}
	title := func(n string) string {
		if p, ok := schema.Params.Get(py.Lower(n)); ok && p.Title != "" {
			return p.Title
		}
		return source.Humanize(n)
	}
	var keep []string
	for _, n := range names {
		if schema.Params.Has(py.Lower(n)) && !strings.Contains(said.String(), "«"+title(n)+"»") {
			keep = append(keep, n)
		}
	}
	if len(keep) > 0 {
		ttl := make([]string, len(keep))
		for i, n := range keep {
			ttl[i] = "«" + title(n) + "»"
		}
		word := "параметры"
		if len(keep) == 1 {
			word = "параметр"
		}
		out = append(out, newD("t", "", "text", "Ставит "+word+" "+strings.Join(ttl, ", "), "node",
			x.root+".Parameter."+keep[0]))
	}
	// «Использование» поля по параметру уже развилкой (приём 1) – выбранные поля и группировки не повторять
	used := false
	for t := range have {
		if strings.Contains(t, "Колонка и группировка") {
			used = true
			break
		}
	}
	for _, mv := range cmpMoves {
		if mv.re.Search(body) != nil && !(used && (mv.text == "Меняет выбранные поля" || mv.text == "Меняет группировки")) {
			out = append(out, newD("t", "", "text", mv.text))
		}
	}
	var res []any
	for _, r := range out {
		if !have[pyStr(jget(r, "text"))] {
			res = append(res, r)
		}
	}
	return res
}

// cmpQuerySwap – _query_swap: процедура общего модуля, которая по функциональной опции заменяет таблицу в тексте
// запроса: «Если ПолучитьФункциональнуюОпцию("О") Тогда П = СтрЗаменить(П, "А", "Б")» → (опция, А, Б); нет – ok=false.
func cmpQuerySwap(repo *source.Repo, mod, proc string) (opt, old, nw string, ok bool) {
	text := ""
	if catchAll(func() {
		ms, err := repo.ModuleTexts("common", "", mod)
		throwErr(err)
		ts := make([]string, len(ms))
		for i, m := range ms {
			ts[i] = m.Text
		}
		text = strings.Join(ts, "\n")
	}) != nil { // модуль не прочитан
		return "", "", "", false
	}
	re := pyre.MustCompile(`(?:Процедура|Функция)\s+`+pyre.Escape(proc)+`\s*\((.*?)(?:КонецПроцедуры|КонецФункции)`,
		pyre.S|pyre.I)
	m := re.Search(text)
	if m == nil {
		return "", "", "", false
	}
	x := reCmpOptSwap.Search(m.Group(1))
	if x == nil {
		return "", "", "", false
	}
	return x.Group(1), x.Group(3), x.Group(4), true
}

// cmpTableTitle – _table_title: имя таблицы из текста запроса → синоним: по таблицам запросов схемы.
func cmpTableTitle(schema *dcs.Schema, titles *dcsfield.Titles, name string) string {
	re := pyre.MustCompile(`(\w+)\.`+pyre.Escape(name)+`\b`, 0)
	for _, ds := range schema.Sets {
		for _, m := range re.FindIter(ds.Query) {
			if kind, ok := cmpQueryKinds[py.Lower(m.Group(1))]; ok {
				return titles.Table(kind, name)
			}
		}
	}
	for _, kind := range []string{"InformationRegister", "AccumulationRegister"} {
		if m := titles.Meta(kind, name); m != nil && m.Synonym != "" {
			return m.Synonym
		}
	}
	return source.Humanize(name)
}

// tables – _tables: псевдонимы таблиц итогового запроса набора → {псевдоним в нижнем регистре: {"id", "title"}} – у
// строк источников записи (sources) таблица по псевдониму; временная таблица – таблица базы, из которой её наполнили.
func (x *cmpCtx) tables() D {
	out := newD()
	for _, ds := range x.schema.Sets {
		if ds.Kind != "query" {
			continue
		}
		lin := querylin.New(ds.Query)
		if lin.Final == nil {
			continue
		}
		for _, part := range lin.Final.Parts {
			for _, src := range base.QFlat(part.From) {
				f := repAsBase(lin, src)
				if f.Kind == "meta" && f.Alias != "" {
					k, n := f.Meta.Kind, f.Meta.Name
					out.Set(py.Lower(f.Alias), newD("id", k+"."+n, "title", x.titles.Table(k, n)))
				}
			}
		}
	}
	return out
}

// cmpTableID – _table_id: «РегистрСведений.Имя» → «InformationRegister.Имя» (id узла схемы).
func cmpTableID(t any) any {
	k, n, _ := strings.Cut(pyStr(t), ".")
	if n == "" {
		return t
	}
	if en, ok := source.RuTypes.Get(k); ok {
		k = en
	}
	return k + "." + n
}

// cmpDocTitle – _doc_title: «Документ.Имя» → название документа.
func cmpDocTitle(titles *dcsfield.Titles, ref string) string {
	if ref == "" {
		return ""
	}
	k, n, _ := strings.Cut(ref, ".")
	switch k {
	case "Документ":
		k = "Document"
	case "Справочник":
		k = "Catalog"
	}
	return titles.Table(k, n)
}

// cmpTotalWord – _total_word: агрегат выражения итога словами («сумма», «наибольшее»...); нет – "".
func cmpTotalWord(expr string) string {
	m := reCmpTotal.Match(expr)
	if m == nil {
		return ""
	}
	return cmpTotalWords[py.Lower(m.Group(1))]
}

// cmpPlural – _plural ленты: слово к числу n (без числа).
func cmpPlural(n int64, one, few, many string) string {
	if n < 0 {
		n = -n
	}
	if n%10 == 1 && n%100 != 11 {
		return one
	}
	if 2 <= n%10 && n%10 <= 4 && !(12 <= n%100 && n%100 <= 14) {
		return few
	}
	return many
}
