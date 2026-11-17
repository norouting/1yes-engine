// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/flow_attr.py (лента колонки табличной части: col_rows, proc_steps_col, view_column)
//
// Лента колонки «ТЧ.Колонка» (вариант А пользователя 26.10.2026): случаи – как появились строки (viz.FindAttr –
// колонка); «Обработкой» исполняется (faProcRun), шаги – значение по строкам созданных объектов и путь колонки через
// запросы до таблиц базы; остальные случаи – место в коде.
package service

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/dcsfield"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/viz"
)

const faRowsShown = 20 // строк в значении колонки по строкам (fill.rows) – не больше

// faRowLabelCol – _row_label_col: колонка, которой называется строка табличной части («Номенклатура»): первая
// колонка-ссылка, не сама колонка ("" – нет).
func faRowLabelCol(st any, cols *py.Dict[string, *meta.Attr]) string {
	name := py.Lower(viz.PyStr(mustGet(mustGet(st, "attr"), "name")))
	if cols == nil {
		return ""
	}
	for c, x := range cols.All() {
		if py.Lower(c) == name || x == nil {
			continue
		}
		for _, t := range x.Types {
			if strings.HasPrefix(t, "cfg:") {
				return c
			}
		}
	}
	return ""
}

// faUnquote – значение словами ядра – как на карточке: строка без кавычек.
func faUnquote(v any) any {
	if s, ok := v.(string); ok && strings.HasPrefix(s, "«") && strings.HasSuffix(s, "»") && len(s) >= len("«»") {
		return s[len("«") : len(s)-len("»")]
	}
	return v
}

// faColRows – col_rows: значение колонки по строкам созданных объектов (created ядра: ts) → {cols, rows: [[документ,
// строка, значение]], more, docs, values – различные значения} | nil – строк нет.
func faColRows(repo *source.Repo, schema, st any, created []any) viz.D {
	attr := mustGet(st, "attr")
	ts, name := viz.PyStr(mustGet(attr, "table")), viz.PyStr(mustGet(attr, "name"))
	root := viz.PyStr(mustGet(schema, "root"))
	var tcols *py.Dict[string, *meta.Attr]
	faTry(func() { // метаданные не прочитаны: строка – номером
		k, n := faCut2(root)
		if m := dcs.MetaReader(repo).Of(k, n); m != nil && m.TS != nil {
			if t, ok := m.TS.Get(ts); ok && t != nil {
				tcols = t.Cols
			}
		}
	})
	label := faRowLabelCol(st, tcols)
	var obj string
	if t := faNodeTitle(schema, root); viz.Truthy(t) {
		obj = viz.PyStr(t)
	} else {
		_, on := faCut2(root)
		obj = source.Humanize(on)
	}
	var rows []any
	total, docs := int64(0), int64(0)
	for i, c := range created {
		t := viz.Get(orD(viz.Get(c, "ts")), ts)
		if !viz.Truthy(t) {
			continue
		}
		docs++
		cols := mustGet(t, "cols")
		vals := []any{}
		for _, k := range viz.Items(cols) {
			if py.Lower(viz.PyStr(k)) == py.Lower(name) {
				vals = viz.Items(viz.Get(cols, viz.PyStr(k)))
				break
			}
		}
		var labs []any
		if label != "" {
			labs = viz.Items(viz.Get(cols, label))
		}
		if len(labs) == 0 {
			labs = make([]any, len(vals))
			for k := range vals {
				labs[k] = "строка " + itoa(k+1)
			}
		}
		total += intVal(mustGet(t, "rows"))
		doc := obj
		if len(created) > 1 {
			doc = obj + " " + itoa(i+1)
		}
		for k, v := range vals {
			var lab any = "строка " + itoa(k+1)
			if k < len(labs) {
				lab = faUnquote(labs[k])
			}
			var val any = faUnquote(v)
			if viz.EmptyText(val) || faOneOf(v, "пустая дата", "пустая ссылка") {
				val = "не заполнено"
			}
			rows = append(rows, []any{doc, lab, val})
		}
	}
	if len(rows) == 0 {
		return nil
	}
	labelT := ""
	if tcols != nil && label != "" {
		if a, ok := tcols.Get(label); ok && a != nil {
			labelT = a.Synonym
		}
	}
	if labelT == "" {
		labelT = source.Humanize(label)
	}
	if labelT == "" {
		labelT = "Строка"
	}
	shown := rows[:min(len(rows), faRowsShown)]
	vs := make([]any, len(rows))
	for i, r := range rows {
		vs[i] = r.([]any)[2]
	}
	return vd("cols", []any{"Документ", labelT, mustGet(attr, "title")}, "rows", shown,
		"more", max(0, total-int64(len(shown))), "docs", docs, "values", faUniq(vs))
}

// faCodeOwner – _code_owner: место кода «Справочник.Имя.МодульМенеджера.Процедура» → « (справочник «Синоним»)»; общий
// модуль – « (общий модуль «Имя»)»; иначе пусто.
func faCodeOwner(titles *dcsfield.Titles, at any) string {
	parts := strings.Split(viz.PyStr(vOrStr(at)), ".")
	kinds := map[string][2]string{"Справочник": {"Catalog", "справочник"}, "Документ": {"Document", "документ"},
		"Обработка": {"DataProcessor", "обработка"}, "РегистрСведений": {"InformationRegister", "регистр сведений"}}
	if k, ok := kinds[parts[0]]; ok && len(parts) >= 4 {
		return " (" + k[1] + " «" + titles.Table(k[0], parts[1]) + "»)"
	}
	if len(parts) == 2 {
		return " (общий модуль «" + parts[0] + "»)"
	}
	return ""
}

// faProcStepsCol – proc_steps_col: шаги «Откуда значение» колонки табличной части в случае «Обработкой» по прогону
// faProcRun → (шаги, значение, заметки). Строки созданного объекта – created ядра (ts), путь колонки – журнал нажатия
// rows (ЗаполнитьЗначенияСвойств строки табличной части из строки запроса) до таблиц базы и параметров; колонку после
// запроса поставил код (from_code) – место кода. Шаги: обработка создаёт документы, «Обработка заполнения» созданного –
// строки в табличную часть, значение по строкам.
func faProcStepsCol(repo *source.Repo, schema, st any, item, run viz.D) ([]any, any, []any) {
	root := viz.PyStr(mustGet(schema, "root"))
	kind, oname := faCut2(root)
	target := viz.RuOf(kind) + "." + oname
	attr := mustGet(st, "attr")
	ts, name, title := viz.PyStr(mustGet(attr, "table")), viz.PyStr(mustGet(attr, "name")), viz.PyStr(mustGet(attr, "title"))
	tsT := faTitleOr(viz.Get(attr, "table_title"), source.Humanize(ts))
	if e := viz.Get(run, "error"); viz.Truthy(e) {
		return nil, nil, []any{"обработка не исполнилась: " + viz.PyStr(e)}
	}
	var created []any
	for _, c := range viz.Items(viz.Get(run, "created")) {
		if py.Lower(viz.PyStr(mustGet(c, "type"))) == py.Lower(target) {
			created = append(created, c)
		}
	}
	docT := faTitleOr(faNodeTitle(schema, root), source.Humanize(oname))
	itemTitle := viz.PyStr(mustGet(item, "title"))
	if len(created) == 0 {
		return nil, nil, []any{"обработка «" + itemTitle + "» на этих данных не создала «" + docT + "»"}
	}
	rows := faColRows(repo, schema, st, created)
	pressed := viz.Items(viz.Get(run, "pressed"))
	var p2 any
	for _, p := range pressed {
		if intVal(mustGet(p, "created")) > intVal(mustGet(p, "created_before")) {
			p2 = p
			break
		}
	}
	if !viz.Truthy(p2) && len(pressed) > 0 {
		p2 = pressed[len(pressed)-1]
	}
	// путь колонки: запись ЗаполнитьЗначенияСвойств строки табличной части объекта в его модуле (первая – с колонкой)
	low := py.Lower(name)
	var rec any
found:
	for _, p := range pressed {
		for _, r := range viz.Items(viz.Get(p, "rows")) {
			if py.Lower(viz.PyStr(mustGet(r, "object"))) != py.Lower(target) ||
				py.Lower(viz.PyStr(mustGet(r, "table"))) != py.Lower(ts) {
				continue
			}
			for _, c := range viz.Items(mustGet(r, "cols")) {
				if py.Lower(viz.PyStr(c)) == low {
					rec = r
					break found
				}
			}
		}
	}
	var node any
	if rec != nil {
		cols := mustGet(rec, "cols")
		for _, c := range viz.Items(cols) {
			if py.Lower(viz.PyStr(c)) == low {
				node = viz.Get(cols, viz.PyStr(c))
				break
			}
		}
	}
	titles := dcsfield.NewTitles(dcs.MetaReader(repo))
	pkind, pname := faCut2(viz.PyStr(mustGet(item, "object")))
	pid := "DataProcessor." + pname
	if pkind == "Отчет" {
		pid = "Report." + pname
	}
	oProc := vd("id", pid, "kind", "processor", "title", mustGet(item, "title"),
		"hint", "Обработка «"+itemTitle+"»: по кнопке «"+source.Humanize(viz.PyStr(mustGet(item, "press")))+
			"» создаёт документы «"+docT+"»")
	oDoc := vd("id", root, "kind", "document", "title", docT,
		"hint", "Документ «"+docT+"» – его создаёт обработка «"+itemTitle+"»")
	notes := []any{}
	n := int64(len(created))
	var vals []any
	if rows != nil {
		vals = viz.Items(viz.Get(rows, "values"))
	}
	shown := "неизвестно"
	if len(vals) > 0 {
		var ss []string
		for _, v := range vals[:min(3, len(vals))] {
			ss = append(ss, viz.PyStr(v))
		}
		shown = strings.Join(ss, " · ")
		if len(vals) > 3 {
			shown += " и ещё " + itoa(len(vals)-3)
		}
	}
	lines := []any{}
	lead := vd("text", "Создаёт "+faCount(n, "документ")+" «"+docT+"»", "objs", []any{oProc, oDoc})
	if rows != nil {
		sum := 0
		for _, c := range created {
			sum += len(viz.Items(viz.Get(orD(viz.Get(orD(viz.Get(orD(viz.Get(c, "ts")), ts)), "cols")), name)))
		}
		lead.Set("note", "строк «"+tsT+"»: "+itoa(sum))
	}
	lines = append(lines, lead)
	where1 := []any{}
	switch {
	case viz.Truthy(node) && viz.Truthy(viz.Get(node, "from_code")):
		// колонку строки после запроса поставил код (пересчёт количества): что дал запрос и где код
		fc := mustGet(node, "from_code")
		got, gok := faProcCode(repo, item, mustGet(fc, "at"), mustGet(fc, "line"))
		ex := viz.Get(node, "expr")
		if !viz.Truthy(ex) {
			ex = []any{"lit"}
		}
		before := []any{}
		if flHead(tup(ex)) != "lit" {
			cp := vd()
			for _, k := range viz.Items(node) {
				if ks := viz.PyStr(k); ks != "from_code" {
					cp.Set(ks, viz.Get(node, ks))
				}
			}
			before = flChain(cp, titles, oProc, nil, true)
		}
		lines = append(lines, before...)
		at := viz.PyStr(mustGet(fc, "at"))
		text := "«" + title + "» строки считает код «"
		if len(before) > 0 {
			text = "Затем «" + title + "» строки пересчитывает код «"
		}
		ln := vd("text", text+source.Humanize(faLast(at, "."))+"»"+faCodeOwner(titles, at), "objs", []any{oProc})
		if gok {
			ln.Set("code", got.text)
		}
		if len(vals) > 0 {
			ln.Set("note", "на этих данных – "+shown)
		}
		lines = append(lines, ln)
		if gok {
			where1 = []any{with(got.place, "how", "set")}
		}
	case viz.Truthy(node):
		lines = append(lines, flChain(node, titles, oProc, nil, true)...)
		if at := viz.Get(node, "at"); viz.Truthy(at) {
			ats := viz.PyStr(at)
			module := ats
			if !strings.Contains(ats, ".") {
				module = viz.PyStr(mustGet(item, "object")) + ".Форма." + viz.PyStr(mustGet(item, "form"))
			}
			line := viz.Get(node, "line")
			if !viz.Truthy(line) {
				line = int64(0)
			}
			where1 = []any{vd("module", module, "proc", faLast(ats, "."), "line", line, "how", "query")}
		}
	default:
		notes = append(notes, "откуда «"+title+"» в строках «"+tsT+"» – путь через запросы не прошли (строки собрал код)")
	}
	var pn any = int64(0) // (p2 or {}).get("n", 0)
	for _, k := range viz.Items(orD(p2)) {
		if viz.PyStr(k) == "n" {
			pn = viz.Get(p2, "n")
			break
		}
	}
	sid := root + "#proc." + viz.PyStr(pn)
	forks, lines := faProcForks(lines, sid)
	stitle := "Создаёт документ"
	if n > 1 {
		stitle = "Создаёт документы"
	}
	step := vd("id", sid, "title", stitle, "of", "обработка", "press", source.Humanize(viz.PyStr(mustGet(item, "press"))))
	if b := viz.Get(item, "background"); viz.Truthy(b) {
		step.Set("background", b)
	}
	if viz.Truthy(p2) {
		step.Set("after", vd("press", mustGet(item, "press"), "times", mustGet(p2, "n")))
	}
	step.Set("state", "on")
	step.Set("phase", "set")
	step.Set("forks", forks)
	step.Set("lines", lines)
	step.Set("where", where1)
	step.Set("fill", vd("value", shown, "how", "«"+title+"» строк «"+tsT+"», документов: "+itoa(int(n))))
	// значения по строкам – таблицей в панели (сводка шага повторяла бы «Логику»)
	if rows != nil {
		step.Set("table", vd("note", "«"+title+"» в строках «"+tsT+"» созданных документов «"+docT+"»",
			"cols", mustGet(rows, "cols"), "rows", mustGet(rows, "rows"), "more", mustGet(rows, "more")))
	}
	steps := []any{step}
	// «Обработка заполнения» созданного: строки – в табличную часть (место ЗаполнитьЗначенияСвойств)
	fillWhere := []any{}
	if rec != nil {
		if got, ok := faProcCode(repo, item, mustGet(rec, "at"), mustGet(rec, "line")); ok {
			fillWhere = []any{with(got.place, "how", "set")}
		}
	}
	flines := []any{}
	fhow := "в строках «" + tsT + "»"
	if rec != nil {
		flines = []any{vd("text", "Строки «"+tsT+"» – из того, что передала обработка: «"+title+"» – как в строке",
			"objs", []any{oDoc})}
		fhow = "как передала обработка"
	}
	fill := vd("value", shown, "how", fhow)
	if rows != nil {
		fill.Set("rows", rows)
	}
	fstep := vd("id", root+"#event.Filling", "title", "Обработка заполнения", "of", "объект", "state", "on",
		"phase", "set", "forks", []any{}, "where", fillWhere, "lines", flines, "fill", fill)
	// все значения по строкам – таблицей в панели шага (как у шага обработки)
	if rows != nil {
		fstep.Set("table", vd("note", "Строки «"+tsT+"» созданных документов «"+docT+"» – «"+title+"» в каждой строке",
			"cols", mustGet(rows, "cols"), "rows", mustGet(rows, "rows"), "more", mustGet(rows, "more")))
	}
	steps = append(steps, fstep)
	if rows == nil {
		notes = append(notes, "у созданных «"+docT+"» строк «"+tsT+"» нет")
	}
	var value any
	switch {
	case len(vals) == 1:
		value = vals[0]
	case len(vals) > 0:
		value = shown
	}
	return steps, value, notes
}

// attrViewColumn – view_column: лента колонки табличной части «ТЧ.Колонка»: случаи – как появились строки;
// «Обработкой» исполняется (шаги – faProcStepsCol), остальные случаи – место в коде; «Записать» и «Провести» – свои
// события объекта, которые читают колонку. Случай не задан или его нет – первый пункт «Обработкой», иначе первый случай.
func (s *Server) attrViewColumn(repo *source.Repo, ref, attr, kase, sdate string, records, edits any) viz.D {
	schema, err := viz.Build(repo, ref)
	throw(err)
	st := attrStatic(repo, ref, attr)
	sd := sdate
	if sd == "" {
		sd = s.sessionDate()
	}
	cases := viz.Items(mustGet(st, "cases"))
	var ids []string
	for _, c := range cases {
		ids = append(ids, viz.PyStr(mustGet(c, "id")))
		for _, x := range viz.Items(viz.Get(c, "menu")) {
			ids = append(ids, viz.PyStr(mustGet(x, "id")))
		}
	}
	if !slices.Contains(ids, kase) {
		var menu []any
		for _, c := range cases {
			if viz.PyEq(mustGet(c, "id"), "processing") {
				menu = viz.Items(viz.Get(c, "menu"))
				break
			}
		}
		switch {
		case len(menu) > 0:
			kase = viz.PyStr(mustGet(menu[0], "id"))
		case len(ids) > 0:
			kase = ids[0]
		default:
			kase = "processing"
		}
	}
	var proc any
	pnotes := []any{}
	var item viz.D
	if strings.HasPrefix(kase, "processing:") {
		item = faProcItem(st, kase)
	}
	if item != nil {
		kind, oname := faCut2(viz.PyStr(mustGet(schema, "root")))
		run := s.faProcRun(repo, item, viz.RuOf(kind)+"."+oname, sd, records, edits)
		psteps, pvalue, pn := faProcStepsCol(repo, schema, st, item, run)
		pnotes = pn
		if len(psteps) > 0 {
			proc = vd("steps", psteps, "value", pvalue)
		}
	}
	said, note := s.attrHow(repo, st, schema)
	out := viz.Ribbon(schema, st, viz.RibbonIn{Case: kase, How: said, Proc: proc})
	notes := append(append([]any{}, viz.Items(mustGet(out, "notes"))...), pnotes...)
	if note != "" {
		notes = append(notes, note)
	}
	out.Set("notes", notes)
	if viz.Truthy(edits) && item != nil {
		cur := viz.Get(out, "set")
		if cur == nil {
			cur = vd()
			out.Set("set", cur)
		}
		faD(cur).Set("edits", edits)
	}
	return out
}
