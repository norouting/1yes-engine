// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/canvas.py
//
// Табличный документ, который код собирает из макетов (отчёт без основной схемы СКД, форма печати), и коробка режима
// ячеек (CELLS_RUN).
package forms

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/mxl"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// CellsBox – коробка режима ячеек (canvas.CELLS_RUN): сборка мастера кладёт сюда журнал, значения и листы, по
// которым cells.build объясняет ячейки; nil – сборка не в режиме ячеек.
type CellsBox struct {
	D   D                         // "trace", "values", "sets", "press", "settings", "sheets"
	Dcs *py.Dict[string, *DcsBox] // box["dcs"]: лист СКД поля результата отчёта
	// cells.build: вопросы мастера сборки, вопрос поля на виду (plan["values"]), тип и значение вопроса, части и
	// форма владельца набора записей
	Questions      map[string]bool
	FieldQuestions D
	QMeta          D
	Parts          D
	Editors        D
	cellmap        map[[2]int]*cellMapItem // _cellmap: nil – не построена
}

// NewCellsBox – пустая коробка режима ячеек.
func NewCellsBox() *CellsBox { return &CellsBox{D: newD()} }

func (b *CellsBox) setDcs(field string, x *DcsBox) {
	if b.Dcs == nil {
		b.Dcs = py.NewDict[string, *DcsBox]()
	}
	b.Dcs.Set(field, x)
}

// orNew – x or {}: словарь, если он непустой, иначе новый пустой (правка не доходит до исходного).
func orNew(x any) D {
	if d, ok := x.(D); ok && d != nil && d.Len() > 0 {
		return d
	}
	if truthy(x) {
		return asD(x)
	}
	return newD()
}

// templateResult – _template_result: табличный документ, который код собирает из макетов: у отчёта без основной
// схемы СКД – результат после кнопки формирования; у формы, открытой с параметрами, – лист, который заполнил код
// открытия. Код формы исполняется ещё раз (sampleRun). Не вычислено – пустой лист с надписью. → строки отчёта.
func (c *cform) templateResult(t, xmlAfter string, spec D) []string {
	f, platform, repo := c.f, c.platform, c.repo
	fieldNames, fields := sheetFields(xmlAfter)
	if len(fieldNames) == 0 {
		return nil
	}
	want := get(f, "report_result")
	if want == nil && c.ref != nil {
		run := filepath.Dir(resolvePath(strOf(idx(f, "shot"))))
		if c.ref.mode == "result" || exists(filepath.Join(run, c.ref.mode+".sheet.html")) {
			want = "sample"
		}
	}
	pst := orNew(platform.State)
	var press any
	if t == "Report" {
		if get(pst, "report") == nil && platform.State != nil {
			// вопрос мастера «Результат отчёта» и у отчёта без основной схемы: поле результата – ReportResult или
			// первое поле табличного документа
			rf := resultField(xmlAfter)
			if rf == "" {
				rf = fieldNames[0]
			}
			platform.State.Set("report", newD("result_field", rf, "template", true))
		}
		if !pyEq(want, "sample") {
			return nil
		}
		if cmd := generateCommand(c.xml); cmd != "" {
			press = cmd
		}
	} else if !truthy(get(f, "params")) || pyEq(want, "none") {
		return nil
	}
	hasSample := get(f, "sample_data") != nil
	var demand, whole any
	if hasSample {
		demand, whole = demandGet(repo, f), wholeGet(repo, f)
	}
	// мастер: форма при этих данных не открывается (мастер подберёт параметры открытия и соберёт заново) – как в 1С,
	// формировать нечего: формы нет, кнопку не нажать; поле – «не сформирован»
	refused := false
	if hasSample {
		for _, n := range items(or(get(orNew(platform.State), "notes"), newL())) {
			if strings.HasPrefix(n.(string), "форма не открывается") {
				refused = true
				break
			}
		}
	}
	state, box, full := newD(), c.cells, false
	var cutFirst []string
	passes := DemandPasses
	if refused {
		passes = 0
	}
	src, _ := get(f, "sample_data").(D)
	for passes > 0 {
		passes--
		var wd D
		if w, ok := whole.(D); ok {
			wd = w
		}
		state = c.sampleRun(sampleOpts{press: press, sources: src, sets: get(f, "sample_records"), demand: demand,
			whole: wd, changes: get(f, "change"), trace: box != nil, cells: box != nil, pressFull: full})
		stale := truthy(or(get(state, "demand_stale"), get(state, "whole_stale")))
		var cut []string
		if press != nil {
			var hit any
			for _, g := range items(or(get(state, "gaps"), newL())) {
				if p := items(g); pyEq(p[0], budgetGap) {
					hit = p[1]
				}
			}
			cut = strsOf(hit)
		}
		if len(cut) > 0 && !full {
			// бюджет обрезал цепочку формирования листа (доля оставшегося глубже уровней, ядро: Engine.foreign) –
			// её работа растёт с данными; формирование заново с остатком бюджета вызывающего, как 1С: до конца
			full, cutFirst = true, cut
			passes++
		} else if !stale {
			break
		}
		if stale {
			demand = get(state, "demand")                  // код искал записи и не нашёл – прогон заново с ними (разведка + сборка)
			whole = wholeMerge(whole, get(state, "whole")) // таблица, прочитанная целиком, получила запись позже
		}
	}
	learnDemand(repo, f, state)
	learnWhole(repo, f, state)
	if box != nil {
		settings := newL()
		for _, x := range items(or(get(state, "settings"), newL())) {
			s := newD()
			for _, k := range settingOut {
				s.Set(k, get(x, k))
			}
			settings.Append(s)
		}
		// настройки записей наборов, которые прочитал код формирования (как берутся данные строки отчёта)
		box.D.Set("trace", get(state, "trace"))
		box.D.Set("values", or(get(state, "sample_values"), newL()))
		box.D.Set("sets", or(get(state, "sample_sets"), newL()))
		box.D.Set("press", press)
		box.D.Set("settings", settings)
	}
	sd := get(orNew(platform.State), "sample_data")
	if hasSample {
		learnDerived(repo, state)
	}
	sdd, sdIsD := sd.(D)
	sdIsD = sdIsD && sdd != nil
	if sdIsD && truthy(get(state, "sample_sets")) {
		// мастер: записи объектов, которые прочитал код формирования, – полнее, чем при открытии: заменяют набор того
		// же объекта
		got := py.NewDict[string, any]()
		for _, x := range items(idx(state, "sample_sets")) {
			got.Set(keyOf(idx(x, "obj")), describeSet(asD(x), repo))
		}
		sets := newL()
		for _, x := range items(or(get(sdd, "sets"), newL())) {
			k := keyOf(idx(x, "obj"))
			if v, ok := got.Get(k); ok {
				got.Delete(k)
				sets.Append(v)
			} else {
				sets.Append(x)
			}
		}
		for _, v := range got.All() {
			sets.Append(v)
		}
		sdd.Set("sets", sets)
	}
	if sdIsD {
		// значения, которые код прочитал только при формировании (лист строится по ним), и кеш, который он посчитал
		enum := enumMemo(repo)
		metaOf := dcs.MetaReader(repo)
		have := map[string]bool{}
		for _, x := range items(or(get(sdd, "values"), newL())) {
			have[keyOf(idx(x, "answer"))] = true
		}
		values := items(or(get(state, "sample_values"), newL()))
		var types []any
		for _, v := range values {
			types = append(types, get(v, "type"))
		}
		vr := variants(repo, types)
		for _, v := range values {
			d := describeValue(asD(v), repo, c.meta.Meta, metaOf, enum, vr, false)
			if k := keyOf(idx(d, "answer")); !have[k] {
				have[k] = true
				setdefaultL(sdd, "values").Append(with(d, "press", true))
			}
		}
		labels := map[string]bool{}
		for _, x := range items(or(get(sdd, "derived"), newL())) {
			labels[keyOf(idx(x, "label"))] = true
		}
		for _, x := range items(or(get(state, "derived"), newL())) {
			d := describeDerived(asD(x), metaOf, enum)
			if k := keyOf(idx(d, "label")); !labels[k] && truthy(idx(d, "fields")) {
				labels[k] = true
				setdefaultL(sdd, "derived").Append(d)
			}
		}
	}
	title := get(state, "form_title")
	if ts, ok := title.(string); ok && t != "Report" && !truthy(get(orNew(platform.State), "form_title")) && ts != "" {
		spec.Set("title", ts) // заголовок, который код открытия ставит по печатаемым объектам (пример №1)
	}
	sheets := orNew(get(state, "sheets"))
	colorMemo := map[string]string{}
	colors := mxl.Colors(func(n string) string {
		if v, ok := colorMemo[n]; ok {
			return v
		}
		var v string
		if x, ok := must2(repo.StyleColor(n)); ok {
			v = mxl.Color(x, nil)
		} else {
			v = mxl.Color(nil, nil)
		}
		colorMemo[n] = v
		return v
	})
	var found []D
	Walk(asL(or(get(spec, "body"), newL())), func(it D, _ L, _ int) {
		if pyEq(get(it, "doc"), "spreadsheet") {
			found = append(found, it)
		}
	})
	var hints []string
	built, partial := map[string]bool{}, map[string]bool{}
	if len(cutFirst) > 0 && len(found) > 0 {
		h := "формирование повторено с остатком бюджета цепочки: с долей оставшегося вне бюджета были " +
			strings.Join(cutFirst[:min(3, len(cutFirst))], ", ")
		if len(cutFirst) > 3 {
			h += " \u2026"
		}
		hints = append(hints, h)
	}
	var rep D
	if t == "Report" {
		rep, _ = get(orNew(platform.State), "report").(D)
	}
	blank := NotComputedPrint
	if t == "Report" {
		blank = NotComputed
		if pyEq(press, "Сформировать") {
			blank = strings.Replace(NotComputedPress, "%s", "Сформировать", 1)
		}
	}
	// компоновка, результат которой в этом прогоне неизвестен (ядро, dc_unknown): по нему код выводит шапку без строк
	// или параметры макета вместо данных – такой лист не досчитан; так же – запрос по строкам в памяти, который не
	// исполнился (ядро, q_unknown, M2)
	var dcWhy, qWhy []string
	for _, x := range items(or(get(state, "dc_unknown"), newL())) {
		s := strings.TrimLeft(pyStr(or(get(x, "schema"), ""))+": "+pyStr(get(x, "why")), ": ")
		if !slices.Contains(dcWhy, s) {
			dcWhy = append(dcWhy, s)
		}
	}
	for _, x := range items(or(get(state, "q_unknown"), newL())) {
		if s := x.(string); !slices.Contains(qWhy, s) {
			qWhy = append(qWhy, s)
		}
	}
	unknown := len(dcWhy)+len(qWhy) > 0
	var ut []string
	if len(dcWhy) > 0 {
		ut = append(ut, "результат компоновки неизвестен ("+py.Slice(strings.Join(dcWhy, "; "), 0, 300)+")")
	}
	if len(qWhy) > 0 {
		ut = append(ut, "результат запроса неизвестен ("+py.Slice(strings.Join(qWhy, "; "), 0, 300)+")")
	}
	unknownText := strings.Join(ut, "; ")
	for _, memo := range found {
		nm, _ := get(memo, "name").(string)
		attr, ok := fields[nm]
		if !ok || !sheets.Has(attr) {
			continue
		}
		got := items(idx(sheets, attr))
		var doc *mxl.Doc
		if len(got) > 0 {
			ops := items(got[0])
			doc = mxl.Replay(ops, int(num(got[1]).V))
		}
		name := pyStr(get(memo, "name"))
		if doc == nil || len(doc.Rows) == 0 {
			memo.Delete("sheet")
			memo.Set("status", blank)
			why := "код ничего не вывел"
			if idx(sheets, attr) == nil {
				why = "код вывел неизвестное (данные базы или вызов вне бюджета)"
			}
			hints = append(hints, "лист "+name+": "+why)
			continue
		}
		if unknown {
			// как у 1С до формирования (решение пользователя 04.10, вариант «а»), почему – у узла листа
			memo.Delete("sheet")
			memo.Set("status", blank)
			memo.Set("sheet_why", SheetUnknown)
			partial[keyOf(get(memo, "name"))] = true
			hints = append(hints, "лист "+name+": не досчитан – "+unknownText)
			continue
		}
		built[keyOf(get(memo, "name"))] = true
		marks := &mxl.Marks{}
		// фиксация, которую код поставил документу (ФиксацияСверху / ФиксацияСлева), – третьим элементом, если есть
		var fix *mxl.FixSpec
		if len(got) > 2 && got[2] != nil {
			fd := asD(got[2])
			fix = &mxl.FixSpec{Top: get(fd, "top"), Left: get(fd, "left")}
		}
		nodeX, notes := mxl.ToNode(doc, colors, marks, fix)
		node := nodeD(nodeX)
		memo.Set("sheet", node)
		vals := newL()
		for _, v := range marks.Values {
			vals.Append(Tuple{v[0], v[1]})
		}
		static := make([]string, 0, len(marks.Static))
		for s := range marks.Static {
			static = append(static, s)
		}
		slices.Sort(static)
		memo.Set("sheet_marks", newD("values", vals, "static", strs(static)))
		if box != nil {
			sh, ok := get(box.D, "sheets").(D)
			if !ok || sh == nil {
				sh = newD()
				box.D.Set("sheets", sh)
			}
			sh.Set(name, node)
		}
		memo.Delete("status")
		h := "лист " + name + " – пример данных"
		if press != nil {
			h += " (кнопка " + pyStr(press) + ")"
		} else {
			h += " (код открытия)"
		}
		h += ": строк " + itoa(seqLen(idx(node, "rows"))) + ", колонок " + itoa(seqLen(idx(node, "columns")))
		if c.sdate == nil {
			h += "; дата сеанса – сегодня"
		}
		hints = append(hints, h)
		for _, n := range notes {
			hints = append(hints, "лист "+name+": "+n)
		}
	}
	gaps := items(or(get(state, "gaps"), newL()))
	if len(gaps) > 0 && len(found) > 0 {
		// чего исполнитель ещё не умеет из того, что исполнял код листа (ядро, Engine.gap), – одной строкой
		var gs []string
		for _, g := range gaps {
			p := items(g)
			xs := strsOf(p[1])
			s := pyStr(p[0]) + " (" + itoa(len(xs)) + "): " + strings.Join(xs[:min(3, len(xs))], ", ")
			if len(xs) > 3 {
				s += " \u2026"
			}
			gs = append(gs, s)
		}
		head := "пробелы платформы у листа: "
		if press != nil {
			head = "пробелы платформы при формировании: "
		}
		hints = append(hints, head+py.Slice(strings.Join(gs, "; "), 0, 500))
	}
	if rep != nil {
		// мастер: пример результата построен, не досчитан или нет; поле результата, в которое код ничего не вывел, –
		// как у 1С до формирования, а не рамка «<табличный документ>»
		rf := keyOf(get(rep, "result_field"))
		switch {
		case built[rf]:
			rep.Set("sample", "built")
		case partial[rf]:
			rep.Set("sample", "unknown")
		default:
			rep.Set("sample", "failed")
		}
		for _, memo := range found {
			if pyEq(get(memo, "name"), get(rep, "result_field")) && !built[keyOf(get(memo, "name"))] &&
				!truthy(get(memo, "status")) {
				memo.Delete("sheet")
				memo.Set("status", blank)
				why := "пример не построен – код в поле ничего не вывел"
				if refused {
					why = "форма при этих данных не открывается – не формируется"
				}
				hints = append(hints, "лист "+pyStr(get(memo, "name"))+": "+why)
			}
		}
	}
	if len(hints) > 0 {
		spec.SetDefault("height", ResultWindowH)
	}
	// отказ открытия в прогоне примера – не отказ самой формы: мастер ищет отказ по тексту подсказок (wizard._REFUSED)
	// и убирал бы форму с холста – здесь другими словами
	var notes []string
	for _, n := range items(or(get(state, "sample_notes"), newL())) {
		notes = append(notes, pyStr(n))
	}
	for _, x := range items(or(get(state, "notes"), newL())) {
		n := x.(string)
		if strings.HasPrefix(n, "форма не открывается") || strings.HasPrefix(n, "код формы исполнен не полностью") ||
			strings.HasPrefix(n, "код формы не исполнен") {
			notes = append(notes, strings.ReplaceAll(n, "форма не открывается при этих опциях и данных",
				"прогон примера прерван: отказ в"))
		}
	}
	for _, n := range notes[:min(12, len(notes))] {
		hints = append(hints, "пример данных: "+n)
	}
	return hints
}

var (
	reSheetField = pyre.MustCompile(`<SpreadSheetDocumentField name="([^"]+)"[^>]*>(.*?)</SpreadSheetDocumentField>`,
		pyre.S)
	reDataPath    = pyre.MustCompile(`<DataPath>([^<]+)</DataPath>`, 0)
	reButtonBody  = pyre.MustCompile(`<Button name="[^"]+"[^>]*>(.*?)</Button>`, pyre.S)
	reFormCommand = pyre.MustCompile(`<CommandName>Form\.Command\.([^<]+)</CommandName>`, 0)
	reGenerate    = pyre.MustCompile(`<Command name="Сформировать"`, 0)
)

// sheetFields – _sheet_fields: поля табличного документа формы → {имя поля: реквизит в нижнем регистре} (путь к
// данным без точки); имена – по порядку формы.
func sheetFields(xml string) ([]string, map[string]string) {
	var names []string
	out := map[string]string{}
	for _, m := range reSheetField.FindIter(xml) {
		dp := reDataPath.Search(m.Group(2))
		if dp != nil && !strings.Contains(dp.Group(1), ".") {
			if _, ok := out[m.Group(1)]; !ok {
				names = append(names, m.Group(1))
			}
			out[m.Group(1)] = py.Lower(py.Strip(dp.Group(1)))
		}
	}
	return names, out
}

// generateCommand – _generate_command: команда кнопки формирования отчёта: кнопка по умолчанию с командой формы,
// иначе команда «Сформировать»; "" – нет.
func generateCommand(xml string) string {
	for _, m := range reButtonBody.FindIter(xml) {
		body := m.Group(1)
		if strings.Contains(body, "<DefaultButton>true</DefaultButton>") {
			if c := reFormCommand.Search(body); c != nil {
				return py.Strip(c.Group(1))
			}
		}
	}
	if reGenerate.Search(xml) != nil {
		return "Сформировать"
	}
	return ""
}

// treeHints – _tree_hints: строка отчёта о дереве элементов, которое поменял код при открытии.
func treeHints(tree D) []string {
	var parts []string
	for _, kw := range [][2]string{{"add", "добавил"}, {"move", "перенёс"}, {"delete", "удалил"}} {
		if truthy(get(tree, kw[0])) {
			parts = append(parts, kw[1]+" "+itoa(len(items(get(tree, kw[0])))))
		}
	}
	own := 0
	for _, a := range items(or(get(tree, "attrs"), newL())) {
		if !truthy(get(a, "virtual")) { // служебные реквизиты панели – не код
			own++
		}
	}
	if own > 0 {
		parts = append(parts, "добавил реквизитов "+itoa(own))
	}
	if truthy(get(tree, "unplaced")) {
		un := strsOf(idx(tree, "unplaced"))
		sorted := slices.Clone(un)
		slices.Sort(sorted)
		parts = append(parts, "место не вычислено у "+itoa(len(un))+" – как в Form.xml: "+
			strings.Join(sorted[:min(8, len(sorted))], ", "))
	}
	if truthy(get(tree, "skipped")) {
		parts = append(parts, "не нарисовано "+pyStr(idx(tree, "skipped"))+
			" (существование, имя, тип или родитель не вычислены)")
	}
	if truthy(get(tree, "sample_add")) {
		parts = append(parts, "по данным примера мастера нарисовано "+pyStr(idx(tree, "sample_add")))
	}
	if len(parts) == 0 {
		return nil
	}
	return []string{"код формы меняет элементы: " + strings.Join(parts, ", ")}
}

// hasSheetFields – bool(_sheet_fields(xml)).
func hasSheetFields(xml string) bool {
	names, _ := sheetFields(xml)
	return len(names) > 0
}

// seqLen – len() списка узла листа (в узле – и срезы Go: []int строк и колонок).
func seqLen(v any) int {
	switch x := v.(type) {
	case L, []any, Tuple, []string:
		return len(items(x))
	}
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Slice {
		return rv.Len()
	}
	py.Throw("TypeError", "object of type '"+typeName(v)+"' has no len()")
	return 0
}
