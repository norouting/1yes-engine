// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/attrs.py (колонка табличной части: split_attr, find_column)
//
// Лента колонки табличной части 1Yes.Flow («ТЧ.Колонка»): кто ставит колонку в модулях объекта и его форм, как
// появились строки (обработкой, копированием, командой формы, вводом в поле) и кто читает колонку – запросы к таблице
// «Документ.Имя.ТЧ» и чтения колонки строки в своих модулях.
package viz

import (
	"slices"
	"sort"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/querylin"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	reAtNotify     = pyre.MustCompile(`(?i)(?:ОписаниеОповещения|NotifyDescription)\s*\(\s*"([\wЁё]+)"`, 0)
	reAtTable      = pyre.MustCompile(`<Table name="([^"]+)"[^>]*>(.*?)</Table>`, pyre.S)
	reAtFormName   = pyre.MustCompile(`(?i)ИмяФормы\s*=\s*"([^"]+)"`, 0)
	reAtIf         = pyre.MustCompile(`(?i)(Если|If)\b`, 0)
	reAtEndIf      = pyre.MustCompile(`(?i)(КонецЕсли|EndIf)\b`, 0)
	reAtElseIf     = pyre.MustCompile(`(?i)(ИначеЕсли|ElsIf|Иначе|Else)\b`, 0)
	reAtTableHead  = pyre.MustCompile(`<Table name="[^"]+" id="\d+">`, 0)
	reAtTableTag   = pyre.MustCompile(`<(/?)Table\b[^>]*?(/?)>`, 0)
	reAtOwnPath    = pyre.MustCompile(`<DataPath>(?:Объект|Object)\.([\wЁё]+)</DataPath>`, 0)
	reAtCmdName    = pyre.MustCompile(`<CommandName>Form\.Command\.([^<]+)</CommandName>`, 0)
	reAtCommand    = pyre.MustCompile(`<Command name="([^"]+)"[^>]*>(.*?)</Command>`, pyre.S)
	reAtAction     = pyre.MustCompile(`<Action>([^<]+)</Action>`, 0)
	reAtCmdTitle   = pyre.MustCompile(`<Title>.*?<v8:content>(.*?)</v8:content>`, pyre.S)
	reAtMethod     = pyre.MustCompile(`\.\s*([\wЁё]+)\s*\(`, 0)
	reAtChoice     = pyre.MustCompile(`<Event name="ChoiceProcessing">([^<]+)</Event>`, 0)
	reAtOpenForm   = pyre.MustCompile(`(?i)\b(?:ОткрытьФорму\w*|OpenForm\w*)\s*\(\s*"([^"]+)"`, 0)
	reAtInputField = pyre.MustCompile(`<InputField name="([^"]+)"[^>]*>(.*?)</InputField>`, pyre.S)
)

// SplitAttr – split_attr: «ТЧ.Колонка» – колонка табличной части → (ТЧ, Колонка); реквизит шапки – ("", имя).
func SplitAttr(attr string) (string, string) {
	ts, col, dot := strings.Cut(attr, ".")
	if dot && ts != "" && col != "" {
		return ts, col
	}
	return "", attr
}

// atRowVar – переменная строки табличной части: строка, где связана, новая ли строка (Добавить / Вставить).
type atRowVar struct {
	at    int
	fresh bool
}

// atRowVars – _row_vars: переменные строк табличной части ts в процедуре (строки a..b, с 1) → {переменная в нижнем
// регистре: где связана}: «Стр = ТЧ.Добавить()» (и с объектом впереди: «Объект.ТЧ», «ЭтотОбъект.ТЧ»), «Для Каждого
// Стр Из ТЧ», «Стр = ТЧ.НайтиПоИдентификатору(...)» / «ТЧ.Найти(...)» / «ТЧ[...]», в форме – «Стр =
// Элементы.<таблица ТЧ>.ТекущиеДанные» (elements – элементы-таблицы формы с путём «Объект.ТЧ»).
func atRowVars(lines []string, a, b int, ts string, elements []string) *py.Dict[string, atRowVar] {
	tsx := `(?:[\wЁё]+\s*\.\s*)*` + pyre.Escape(ts)
	fresh := pyre.Cached(`(?i)^\s*([\wЁё]+)\s*=\s*`+tsx+`\s*\.\s*(?:Добавить|Вставить|Add|Insert)\s*\(`, 0)
	rx := []*pyre.Regexp{
		pyre.Cached(`(?i)^\s*([\wЁё]+)\s*=\s*`+tsx+`\s*\.\s*(?:НайтиПоИдентификатору|`+
			`FindByID|Найти|Find|Получить|Get)\s*\(`, 0),
		pyre.Cached(`(?i)^\s*([\wЁё]+)\s*=\s*`+tsx+`\s*\[`, 0),
		pyre.Cached(`(?i)^\s*(?:Для\s+Каждого|For\s+Each)\s+([\wЁё]+)\s+(?:Из|In)\s+`+tsx+`\s*(?:Цикл|Do)?\s*$`, 0)}
	for _, el := range elements {
		rx = append(rx, pyre.Cached(`(?i)^\s*([\wЁё]+)\s*=\s*(?:Элементы|Items)\s*\.\s*`+pyre.Escape(el)+`\s*\.\s*`+
			`(?:ТекущиеДанные|CurrentData)\b`, 0))
	}
	out := py.NewDict[string, atRowVar]()
	if b == 0 {
		b = a
	}
	for k := a; k <= b; k++ {
		code := ""
		if k-1 < len(lines) {
			code = atCode(lines[k-1])
		}
		if m := fresh.Match(code); m != nil {
			out.SetDefault(py.Lower(m.Group(1)), atRowVar{k, true})
			continue
		}
		for _, r := range rx {
			if m := r.Match(code); m != nil {
				out.SetDefault(py.Lower(m.Group(1)), atRowVar{k, false})
			}
		}
	}
	return out
}

// procLines – lines[a:(b or a)]: строки тела процедуры (как срез Python).
func procLines(lines []string, a, b int) []string {
	if b == 0 {
		b = a
	}
	lo, hi := min(a, len(lines)), min(b, len(lines))
	if hi < lo {
		return nil
	}
	return lines[lo:hi]
}

// atCallsCb – _calls_cb: кто кого зовёт в модуле формы: как atCalls, плюс продолжение по имени строкой («Новый
// ОписаниеОповещения("Имя", ЭтотОбъект)») – команда открывает форму или вопрос, дальше идёт процедура-продолжение.
func atCallsCb(text string, procs []wProc) map[string]map[string]bool {
	out := atCalls(text, procs)
	names := map[string]string{}
	for _, p := range procs {
		names[py.Lower(p.name)] = p.name
	}
	lines := strings.Split(text, "\n")
	for _, p := range procs {
		for _, ln := range procLines(lines, p.a, p.b) {
			for _, m := range reAtNotify.FindIter(atCode(ln)) {
				if n, ok := names[py.Lower(m.Group(1))]; ok && n != p.name {
					out[p.name][n] = true
				}
			}
		}
	}
	return out
}

// atTableElements – _table_elements: элементы-таблицы формы с путём к данным «Объект.<ts>» → [имя элемента].
func atTableElements(xml, ts string) []string {
	dp := pyre.Cached(`<DataPath>(?:Объект|Object)\.`+pyre.Escape(ts)+`</DataPath>`, 0)
	var out []string
	for _, m := range reAtTable.FindIter(xml) {
		if dp.Search(m.Group(2)) != nil {
			out = append(out, m.Group(1))
		}
	}
	return out
}

// atChoiceBranches – _choice_branches: «Обработка выбора» формы → {имя формы-источника в нижнем регистре: {процедуры
// модуля, которые зовёт её ветка}}: ветки «ИсточникВыбора.ИмяФормы = "<форма>"» до следующей «ИначеЕсли» / «Иначе» /
// «КонецЕсли» того же уровня.
func atChoiceBranches(lines []string, procs []wProc, handler string) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	var p *wProc
	for i := range procs {
		if py.Lower(procs[i].name) == py.Lower(handler) {
			p = &procs[i]
			break
		}
	}
	if p == nil {
		return out
	}
	names := map[string]string{}
	for _, x := range procs {
		names[py.Lower(x.name)] = x.name
	}
	cur, depth := "", 0
	formOf := func(m *pyre.Match) string {
		if m == nil {
			return ""
		}
		return py.Lower(m.Group(1))
	}
	for _, ln := range procLines(lines, p.a, p.b) {
		code := py.Strip(atCode(ln))
		m := reAtFormName.Search(code)
		if reAtIf.Match(code) != nil {
			depth++
			if depth == 1 {
				cur = formOf(m)
			}
			continue
		}
		if reAtEndIf.Match(code) != nil {
			depth--
			if depth == 0 {
				cur = ""
			}
			continue
		}
		if depth == 1 && reAtElseIf.Match(code) != nil {
			cur = formOf(m)
			continue
		}
		if cur != "" {
			for _, c := range reAtCall.FindIter(code) {
				if n, ok := names[py.Lower(c.Group(1))]; ok {
					if out[cur] == nil {
						out[cur] = map[string]bool{}
					}
					out[cur][n] = true
				}
			}
		}
	}
	return out
}

// atTableCommands – _table_commands: команды формы, кнопки которых стоят в таблице табличной части ts (её командная
// панель, контекстное меню, подменю) → ({имя команды}, {команды в любой таблице формы}): команда этой таблицы, а не
// общая форма подбора другой табличной части.
func atTableCommands(xml, ts string) (map[string]bool, map[string]bool) {
	out, anyt := map[string]bool{}, map[string]bool{}
	for _, m := range reAtTableHead.FindIter(xml) {
		start := m.Start(0)
		depth, end := 0, -1
		for _, t := range reAtTableTag.FindIter(xml[start:]) {
			if t.Group(1) != "" {
				depth--
			} else if t.Group(2) == "" {
				depth++
			}
			if depth == 0 {
				end = start + t.End(0)
				break
			}
		}
		if end <= 0 {
			end = len(xml)
		}
		body := xml[start:end]
		own := reAtOwnPath.Search(body)
		cmds := reAtCmdName.FindAll(body)
		for _, c := range cmds {
			anyt[c] = true
		}
		if own != nil && py.Lower(own.Group(1)) == py.Lower(ts) {
			for _, c := range cmds {
				out[c] = true
			}
		}
	}
	return out, anyt
}

// atFormCommand – команда формы: имя, заголовок, обработчик.
type atFormCommand struct{ name, title, act string }

// atFormCommands – _form_commands: команды формы → [(имя, заголовок, обработчик)] по порядку Form.xml.
func atFormCommands(xml string) []atFormCommand {
	var out []atFormCommand
	for _, m := range reAtCommand.FindIter(xml) {
		act := reAtAction.Search(m.Group(2))
		if act == nil {
			continue
		}
		title := source.Humanize(m.Group(1))
		if t := reAtCmdTitle.Search(m.Group(2)); t != nil {
			title = py.Strip(t.Group(1))
		}
		out = append(out, atFormCommand{m.Group(1), title, py.Strip(act.Group(1))})
	}
	return out
}

// atColQueryHits – _col_query_hits: где запрос q читает колонку col табличной части own.ts → таблицы «Документ.Имя.ТЧ»
// (поле таблицы, и через временную таблицу и вложенный запрос – колонкой до таблиц, querylin); исключение Python –
// пусто (место без вывода).
func atColQueryHits(q string, own [2]string, ts, col string) (out []string) {
	defer func() {
		if r := recover(); r != nil {
			out = nil
		}
	}()
	low, tlow := py.Lower(col), py.Lower(ts)
	lin := querylin.New(q)
	via := enRu(own[0]) + "." + own[1] + "." + ts
	mine := func(kind, name, sub string, rest []string) bool {
		return kind == own[0] && py.Lower(name) == py.Lower(own[1]) && py.Lower(sub) == tlow && len(rest) == 1 &&
			py.Lower(rest[0]) == low
	}
	resolve := func(part *base.QPart, path []string) bool {
		froms := base.QFlat(part.From)
		alias := map[string]*base.QSrc{}
		for _, f := range froms {
			if f.Alias != "" {
				alias[py.Lower(f.Alias)] = f
			}
		}
		var src *base.QSrc
		var rest []string
		if s, ok := alias[py.Lower(path[0])]; len(path) >= 2 && ok {
			src, rest = s, path[1:]
		} else if len(froms) == 1 {
			src, rest = froms[0], path
		} else {
			return false
		}
		if src.Kind == "meta" {
			return mine(src.Meta.Kind, src.Meta.Name, src.Meta.Sub, rest)
		}
		if (src.Kind == "temp" || src.Kind == "sub") && len(rest) > 0 {
			var inner *base.QQuery
			if src.Kind == "temp" {
				inner, _ = lin.Temps.Get(src.Name)
			} else {
				inner = src.Query
			}
			if inner == nil {
				return false
			}
			for _, s := range lin.Column(rest[0], inner).Sources {
				for _, fp := range s.Fields {
					if mine(s.Kind, s.Name, s.Sub, append(slices.Clone(fp), rest[1:]...)) {
						return true
					}
				}
			}
		}
		return false
	}
	var visit func(sel *base.QQuery)
	visit = func(sel *base.QQuery) {
		if sel == nil {
			return
		}
		for _, part := range sel.Parts {
			var paths [][]string
			atPaths(part.Cols, &paths)
			atPaths(part.Where, &paths)
			atPaths(part.Group, &paths)
			atPaths(part.Having, &paths)
			for _, fr := range base.QFlat(part.From) {
				atPaths(fr.On, &paths)
				if fr.Kind == "sub" && fr.Query != nil {
					visit(fr.Query)
				}
			}
			seen := map[string]bool{}
			for _, path := range paths {
				k := strings.Join(path, "\x00")
				if seen[k] {
					continue
				}
				seen[k] = true
				if len(path) > 0 && py.Lower(path[len(path)-1]) == low && resolve(part, path) {
					out = append(out, via)
					return
				}
			}
		}
	}
	for _, st := range dcs.Statements(q) {
		if !st.Drop {
			visit(dcs.Select(st.Text, st.Strings))
		}
	}
	return out
}

// atColSetter – где ставят колонку: место, строка, how – set | load | fill.
type atColSetter struct {
	pl   wPlace
	line int
	how  string
}

// atRowAdd – процедура, которая добавляет или загружает строки табличной части: модуль, процедура.
type atRowAdd struct{ path, proc string }

// attrsColItem – читатель колонки: как attrsItem, плюс events – свои события записи, проведения (шаги ленты).
type attrsColItem struct {
	attrsItem
	events    []string
	hasEvents bool
}

// findColumn – find_column: кто ставит и кто читает колонку col табличной части ts объекта t.name (лента колонки
// 1Yes.Flow) → {"version", "attr" (с table), "cases", "readers", "notes"}. Где ставят – в модулях объекта и его форм:
// присваивание колонке строки («Стр.Колонка = ...», «НоваяСтрока.Колонка = ...» после «ТЧ.Добавить()»),
// ЗаполнитьЗначенияСвойств(строка, ...) и «ТЧ.Загрузить(...)» (колонку переносит источник), «ТЧ.ЗагрузитьКолонку(...,
// "Колонка")». Случаи – как появились строки: «Обработкой», «Скопировать», «Командой», «Ввод в поле». Кто читает –
// запросы к таблице «Документ.Имя.ТЧ» с этой колонкой (свои модули и чужие), чтения колонки строки в своих модулях.
func findColumn(repo *source.Repo, t, name, ts, col string) (D, error) {
	f := newFinder(repo)
	f.budget = atBudgetUp
	own := [2]string{t, name}
	l, err := load(repo, t, name)
	if err != nil {
		return nil, err
	}
	m := l.meta
	wantTs, wantCol := ts, col
	found := false
	for n := range m.TS.All() {
		if py.Lower(n) == py.Lower(ts) {
			ts, found = n, true
			break
		}
	}
	if !found {
		return nil, &source.SourceError{Msg: "у «" + name + "» нет табличной части «" + wantTs + "»"}
	}
	tmeta, _ := m.TS.Get(ts)
	var cmeta *meta.Attr
	if tmeta != nil && tmeta.Cols != nil {
		for n, a := range tmeta.Cols.All() {
			if py.Lower(n) == py.Lower(col) {
				col, cmeta = n, a
				break
			}
		}
	}
	if cmeta == nil {
		return nil, &source.SourceError{Msg: "в табличной части «" + ts + "» нет колонки «" + wantCol + "»"}
	}
	notes := []string{}
	syn, err := repo.Synonyms()
	if err != nil {
		return nil, err
	}
	synGet := func(t, n string) string {
		v, _ := syn.Get(source.Object{Type: t, Name: n})
		return v
	}
	dir, ok := source.TypeDirs.Get(t)
	if !ok {
		return nil, py.Raise("KeyError", "%s", py.ReprStr(t))
	}
	baseDir := repo.Root + "/" + dir + "/" + name + "/"
	forms := m.Forms
	mainForm, hasMain := m.Defaults.Get("DefaultObjectForm")
	word := pyre.Cached(`(?<![\wЁё])`+pyre.Escape(col)+`(?![\wЁё])`, pyre.I)
	setRx := func(v string) *pyre.Regexp {
		return pyre.Cached(`(?i)^\s*`+pyre.Escape(v)+`\s*\.\s*`+pyre.Escape(col)+`\s*=(?!=)`, 0)
	}
	fillRx := func(v string) *pyre.Regexp {
		return pyre.Cached(`(?i)(?:ЗаполнитьЗначенияСвойств|FillPropertyValues)\s*\(\s*`+pyre.Escape(v)+`\s*,`, 0)
	}
	readRx := func(v string) *pyre.Regexp {
		return pyre.Cached(`(?i)(?<![\wЁё])`+pyre.Escape(v)+`\s*\.\s*`+pyre.Escape(col)+`(?![\wЁё])`, 0)
	}
	loadRx := pyre.Cached(`(?i)(?:[\wЁё]+\s*\.\s*)*`+pyre.Escape(ts)+`\s*\.\s*(?:Загрузить|Load)\s*\(`, 0)
	loadcolRx := pyre.Cached(`(?i)`+pyre.Escape(ts)+`\s*\.\s*(?:ЗагрузитьКолонку|LoadColumn)\s*\(.*"`+pyre.Escape(col)+`"`, 0)
	addRx := pyre.Cached(`(?i)(?<![\wЁё])`+pyre.Escape(ts)+`\s*\.\s*(?:Добавить|Add|Вставить|Insert)\s*\(`, 0)
	formName := func(fm string) string {
		if fm == "" {
			return "None"
		}
		return fm
	}

	// свои модули: модуль объекта, менеджера и формы объекта
	type modPath struct {
		form    string
		isForm  bool
		path    string
		objKind string
	}
	mods := []modPath{{objKind: "object", path: baseDir + "Ext/ObjectModule.bsl"},
		{objKind: "manager", path: baseDir + "Ext/ManagerModule.bsl"}}
	for _, fm := range forms {
		mods = append(mods, modPath{form: fm, isForm: true, path: baseDir + "Forms/" + formName(fm) + "/Ext/Form/Module.bsl"})
	}
	paths := make([]string, len(mods))
	for i, x := range mods {
		paths[i] = x.path
	}
	f.load(paths)
	var setters []atColSetter
	var reads []atRead
	var rowadd []atRowAdd
	xmlOf := map[string]string{}
	for _, fm := range forms {
		xml, _, err := repo.Read(dir+"/"+name+"/Forms/"+formName(fm)+"/Ext/Form.xml", "")
		if err != nil {
			return nil, err
		}
		xmlOf[fm] = xml
	}
	for _, md := range mods {
		text := f.text(md.path)
		if text == "" {
			continue
		}
		lines := strings.Split(text, "\n")
		var els []string
		if md.isForm {
			els = atTableElements(xmlOf[md.form], ts)
		}
		for _, p := range wProcedures(text) {
			pl, ok := f.place(md.path, p.a)
			if !ok {
				continue
			}
			rows := atRowVars(lines, p.a, p.b, ts, els)
			b := p.b
			if b == 0 {
				b = p.a
			}
			for k := p.a; k <= b; k++ {
				if k-1 >= len(lines) {
					py.Throw("IndexError", "list index out of range")
				}
				code := atCode(lines[k-1])
				if loadRx.Search(code) != nil || loadcolRx.Search(code) != nil {
					how := "load"
					if loadcolRx.Search(code) != nil {
						how = "set"
					}
					setters = append(setters, atColSetter{pl, k, how})
					rowadd = append(rowadd, atRowAdd{md.path, p.name})
					continue
				}
				for v, rv := range rows.All() {
					if k < rv.at {
						continue
					}
					if setRx(v).Match(code) != nil {
						setters = append(setters, atColSetter{pl, k, "set"})
					} else if fillRx(v).Search(code) != nil && rv.fresh {
						// ЗаполнитьЗначенияСвойств новой строки: колонку переносит источник; в существующую строку –
						// какие колонки, не видно (не считаем)
						setters = append(setters, atColSetter{pl, k, "fill"})
						rowadd = append(rowadd, atRowAdd{md.path, p.name})
					} else if readRx(v).Search(code) != nil {
						reads = append(reads, atRead{pl: pl, line: k, how: "code", mine: true,
							snip: atSnippet(lines, []int{k})})
					}
				}
				if addRx.Search(code) != nil {
					rowadd = append(rowadd, atRowAdd{md.path, p.name})
				}
			}
		}
	}

	// запросы к табличной части: свои модули и чужие (поиск «Имя.ТЧ»)
	hits, err := wSearchAll(repo, name+"."+ts, wGlob)
	if err != nil {
		if !isSourceErr(err) {
			return nil, err
		}
		notes = append(notes, "запросы к «"+ts+"» в чужом коде не найдены: "+err.Error())
		hits = nil
	}
	hpaths := make([]string, len(hits))
	for i, h := range hits {
		hpaths[i] = pyStr(jget(h, "file_path"))
	}
	f.load(hpaths)
	type litKey struct {
		path string
		a    int
	}
	literals := map[litKey]bool{}
	for _, h := range hits {
		path, line := pyStr(jget(h, "file_path")), hitLine(h)
		lines := strings.Split(f.text(path), "\n")
		if !(0 < line && line <= len(lines)) {
			continue
		}
		la, lb, ltext, isLit := Literal(lines, line-1)
		if !isLit || literals[litKey{path, la}] {
			continue
		}
		pl, ok := f.place(path, line)
		if !ok {
			continue
		}
		var got []string
		if reAtSelect.Search(ltext) != nil {
			got = atColQueryHits(ltext, own, ts, col)
		}
		literals[litKey{path, la}] = true
		for _, g := range got[:min(len(got), 1)] {
			var at []int
			for k := la; k <= lb; k++ {
				if word.Search(lines[k]) != nil {
					at = append(at, k+1)
				}
			}
			reads = append(reads, atRead{pl: pl, line: la + 1, how: "read", via: g, mine: strings.HasPrefix(path, baseDir),
				snip: atSnippet(lines, at)})
		}
	}

	where := func(s atColSetter) D {
		text := f.text(s.pl.path)
		return newD("module", wModuleTitle(s.pl.mod), "proc", s.pl.proc, "line", int64(s.line), "how", s.how,
			"code", atLineOf(text, s.line), "snip", atSnipObj(atSnippet(strings.Split(text, "\n"), []int{s.line})))
	}

	// --- случаи: как появились строки ---
	cases := []any{}
	procsMenu := atProcessingMenu(repo, f, t, name, baseDir, synGet)
	objPath := baseDir + "Ext/ObjectModule.bsl"
	objProcs := wProcedures(f.text(objPath))
	objCalls := atCalls(f.text(objPath), objProcs)
	reach := func(calls map[string]map[string]bool, start string) map[string]bool {
		seen := map[string]bool{}
		todo := []string{start}
		for len(todo) > 0 {
			p := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			if seen[p] {
				continue
			}
			seen[p] = true
			for q := range calls[p] {
				todo = append(todo, q)
			}
		}
		return seen
	}
	var fill, copyP *wProc
	for i := range objProcs {
		if fill == nil && slices.Contains(atFill, py.Lower(objProcs[i].name)) {
			fill = &objProcs[i]
		}
		if copyP == nil && slices.Contains(atCopy, py.Lower(objProcs[i].name)) {
			copyP = &objProcs[i]
		}
	}
	byObj := map[string][]atColSetter{}
	for _, s := range setters {
		if s.pl.path == objPath {
			byObj[s.pl.proc] = append(byObj[s.pl.proc], s)
		}
	}
	wheresOf := func(procs map[string]bool) []any {
		out := []any{}
		for _, p := range sortedKeys(procs) {
			for _, s := range byObj[p] {
				out = append(out, where(s))
			}
		}
		return out
	}
	if len(procsMenu) > 0 {
		fillReach := map[string]bool{}
		if fill != nil {
			fillReach = reach(objCalls, fill.name)
		}
		cases = append(cases, newD("id", "processing", "title", "Обработкой", "kind", "processor", "menu", procsMenu,
			"where", wheresOf(fillReach)))
	}
	if t == "Document" || t == "Catalog" {
		copyReach := map[string]bool{}
		if copyP != nil {
			copyReach = reach(objCalls, copyP.name)
		}
		cases = append(cases, newD("id", "copy", "title", "Скопировать", "kind", "command", "where", wheresOf(copyReach)))
	}
	// команды основной формы, которые ставят строки (добавляют, загружают, заполняют или ставят колонку)
	menu := []any{}
	touchOf := func(path string) map[string]bool {
		out := map[string]bool{}
		for _, x := range rowadd {
			if x.path == path {
				out[x.proc] = true
			}
		}
		for _, s := range setters {
			if s.pl.path == path && (s.how == "set" || s.how == "load") {
				out[s.pl.proc] = true
			}
		}
		return out
	}
	objTouch := touchOf(objPath)
	objMethods := map[string]bool{}
	for _, p := range objProcs {
		for q := range reach(objCalls, p.name) {
			if objTouch[q] {
				objMethods[py.Lower(p.name)] = true
				break
			}
		}
	}
	lowCol := py.Lower(col)
	stem := py.Slice(lowCol, 0, max(5, py.Len(col)-3))
	passRx := pyre.Cached(`(?i)([\wЁё]+)\s*\([^;]*?(?:Объект|ЭтотОбъект|Object|ThisObject)\s*\.\s*`+pyre.Escape(ts)+
		`(?![\wЁё.])`, 0)
	directRx := pyre.Cached(`(?i)(?:Объект|ЭтотОбъект|Object|ThisObject)\s*\.\s*`+pyre.Escape(ts)+`\s*\.\s*`+
		`(?:Очистить|Clear|Добавить|Add|Загрузить|Load)\s*\(`, 0)
	mainForms := forms[:min(len(forms), 1)]
	if hasMain && slices.Contains(forms, mainForm) {
		mainForms = []string{mainForm}
	}
	for _, fm := range mainForms {
		fpath := baseDir + "Forms/" + formName(fm) + "/Ext/Form/Module.bsl"
		ftext := f.text(fpath)
		fprocs := wProcedures(ftext)
		fcalls := atCallsCb(ftext, fprocs)
		touch := touchOf(fpath)
		flines := strings.Split(ftext, "\n")
		for _, p := range fprocs {
			for _, ln := range procLines(flines, p.a, p.b) {
				code := atCode(ln)
				// метод объекта, который ставит строки (ДокументОбъект.ЗаполнитьПоСпецификации(...)), или передача
				// табличной части в процедуру, в имени которой колонка (СкладыСервер.ЗаполнитьСкладыВВыделенныхСтроках)
				hit := slices.ContainsFunc(reAtMethod.FindIter(code), func(m *pyre.Match) bool {
					return objMethods[py.Lower(m.Group(1))]
				}) || slices.ContainsFunc(passRx.FindIter(code), func(m *pyre.Match) bool {
					return strings.Contains(py.Lower(m.Group(1)), stem)
				})
				if hit {
					touch[p.name] = true
					break
				}
			}
		}
		placed, inTables := atTableCommands(xmlOf[fm], ts)
		// выбор в открытой форме подбора возвращается в «Обработку выбора» формы – в ветку «ИсточникВыбора.ИмяФормы =
		// "<форма>"»: команда, которая открывает эту форму, доходит до процедур её ветки (только для кнопок таблицы)
		picked := map[string]map[string]bool{}
		for k, v := range fcalls {
			picked[k] = map[string]bool{}
			for q := range v {
				picked[k][q] = true
			}
		}
		branch := map[string]map[string]bool{}
		if choice := reAtChoice.Search(xmlOf[fm]); choice != nil {
			branch = atChoiceBranches(flines, fprocs, py.Strip(choice.Group(1)))
		}
		for _, p := range fprocs {
			for _, ln := range procLines(flines, p.a, p.b) {
				mm := reAtOpenForm.Search(atCode(ln))
				if mm == nil {
					continue
				}
				if br, ok := branch[py.Lower(mm.Group(1))]; ok {
					if picked[p.name] == nil {
						picked[p.name] = map[string]bool{}
					}
					for q := range br {
						picked[p.name][q] = true
					}
				}
			}
		}
		direct := map[string]bool{}
		for _, p := range fprocs {
			if slices.ContainsFunc(procLines(flines, p.a, p.b), func(ln string) bool {
				return directRx.Search(atCode(ln)) != nil
			}) {
				direct[p.name] = true
			}
		}
		for _, c := range atFormCommands(xmlOf[fm]) {
			// кнопка в таблице этой табличной части и её ход ставит строки; вне таблицы – если ход сам добавляет,
			// загружает или очищает строки «Объект.ТЧ» (не общий обработчик по имени табличной части строкой)
			if !placed[c.name] && inTables[c.name] {
				continue // кнопка другой табличной части
			}
			got := map[string]bool{}
			if placed[c.name] {
				for q := range reach(picked, c.act) {
					if touch[q] {
						got[q] = true
					}
				}
			} else {
				for q := range reach(fcalls, c.act) {
					if direct[q] {
						got[q] = true
					}
				}
			}
			if len(got) == 0 {
				continue
			}
			ws := []any{}
			for _, s := range setters {
				if s.pl.path == fpath && got[s.pl.proc] && len(ws) < 6 {
					ws = append(ws, where(s))
				}
			}
			menu = append(menu, newD("id", "command:"+c.name, "title", c.title, "form", fm, "where", ws))
		}
	}
	if len(menu) > 0 {
		cases = append(cases, newD("id", "command", "title", "Командой", "kind", "command", "menu", menu, "where", []any{}))
	}
	dpCol := pyre.Cached(`<DataPath>(?:Объект|Object)\.`+pyre.Escape(ts)+`\.`+pyre.Escape(col)+`</DataPath>`, 0)
	for _, fm := range mainForms {
		for _, mm := range reAtInputField.FindIter(xmlOf[fm]) {
			if dpCol.Search(mm.Group(2)) == nil {
				continue
			}
			h := reAtOnChange.Search(mm.Group(2))
			fpath := baseDir + "Forms/" + formName(fm) + "/Ext/Form/Module.bsl"
			var hp *wProc
			if h != nil {
				for _, p := range wProcedures(f.text(fpath)) {
					if py.Lower(p.name) == py.Lower(h.Group(1)) {
						hp = &p
						break
					}
				}
			}
			ws := []any{}
			if hp != nil {
				hb := hp.b
				if hb == 0 {
					hb = hp.a
				}
				text := f.text(fpath)
				ws = append(ws, newD("module", wModuleTitle(wMod{k: "form", a: t, b: name, c: fm, n: 4}), "proc", hp.name,
					"line", int64(hp.a), "how", "handler", "code", atLineOf(text, hp.a),
					"snip", atSnipObj(atSnippet(strings.Split(text, "\n"), []int{hp.a, hb}))))
			}
			cases = append(cases, newD("id", "input", "title", "Ввод в поле", "kind", "form", "form", fm,
				"element", mm.Group(1), "where", ws))
			break
		}
	}
	notes = append(notes, "строку, которую передают в общий обработчик параметром, поиск колонки не видит")

	// --- читатели ---
	var items []*attrsColItem
	index := map[atKey]*attrsColItem{}
	onWrite := map[string]bool{}
	for _, p := range objProcs {
		if slices.Contains(atEventsOwn, py.Lower(p.name)) {
			for q := range reach(objCalls, p.name) {
				onWrite[q] = true
			}
		}
	}
	onMake := map[string]bool{}
	if fill != nil {
		for q := range reach(objCalls, fill.name) {
			onMake[q] = true
		}
	}
	if copyP != nil {
		for q := range reach(objCalls, copyP.name) {
			onMake[q] = true
		}
	}
	// свои места – первыми: события записи и проведения самого объекта – шаги ленты колонки
	sort.SliceStable(reads, func(i, j int) bool {
		oi, oj := atOwnerOf(reads[i].pl.mod), atOwnerOf(reads[j].pl.mod)
		if (oi != own) != (oj != own) {
			return oi == own
		}
		return atRankOwnerOf(oi[0]) < atRankOwnerOf(oj[0])
	})
	f.left = atBudgetUp
	for _, r := range reads[:min(len(reads), atMaxReaders)] {
		mod, path, proc := r.pl.mod, r.pl.path, r.pl.proc
		owner := atOwnerOf(mod)
		mine := owner == own
		if mine && mod.k == "object" && onMake[proc] {
			continue
		}
		k := atKey{a: owner[0], b: owner[1]}
		if mine {
			k.c, k.mine = proc, true
		}
		it, ok := index[k]
		if !ok {
			title := source.Humanize(proc)
			if !mine {
				if title = synGet(owner[0], owner[1]); title == "" {
					if title = atMetaSynonym(repo, owner[0], owner[1]); title == "" {
						title = source.Humanize(owner[1])
					}
				}
			}
			kind, ok := atKindOf[owner[0]]
			if !ok {
				kind = "object"
			}
			it = &attrsColItem{attrsItem: attrsItem{typ: owner[0], name: owner[1], title: title, kind: kind,
				own: mine && mod.k == "object" && onWrite[proc], at: []atAt{}, entries: []string{}, rank: 9}}
			index[k] = it
			items = append(items, it)
		}
		at := atAt{module: wModuleTitle(mod), proc: proc, line: r.line, how: r.how, via: r.via,
			code: atLineOf(f.text(path), r.line), snip: r.snip}
		if at.snip == nil {
			at.snip = []atLine{}
		}
		if !slices.ContainsFunc(it.at, func(x atAt) bool { return atAtEq(x, at) }) {
			it.at = append(it.at, at)
		}
		if it.own {
			continue
		}
		for _, e := range f.up(mod, path, proc, r.pl.exp, 0, nil, wMaxDepth) {
			if e.kind == "event" && e.typ == t && e.name == name {
				it.hasEvents = true
				if !slices.Contains(it.events, e.label) {
					it.events = append(it.events, e.label) // своё событие записи, проведения: шаг ленты, а не веер
				}
			}
			label := e.label
			if e.kind != "job" && e.kind != "background" && e.kind != "subscription" {
				tt := synGet(e.typ, e.name)
				if tt == "" {
					tt = source.Humanize(e.name)
				}
				label = e.label + " «" + tt + "»"
			}
			rk, ok := atRankEntry[e.kind]
			if !ok {
				rk = 9
			}
			it.rank = min(it.rank, rk)
			if e.kind == "module" || slices.Contains(it.entries, label) {
				continue
			}
			it.entries = append(it.entries, label)
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.own != b.own {
			return !a.own
		}
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		return atRankOwnerOf(a.typ) < atRankOwnerOf(b.typ)
	})
	if len(reads) > atMaxReaders {
		notes = append(notes, "мест чтения "+itoa(len(reads))+", разобраны первые "+itoa(atMaxReaders))
	}
	if f.cut {
		notes = append(notes, "подъём до точек входа ограничен по глубине и числу мест")
	}
	readers := []any{}
	for _, it := range items {
		ats := []any{}
		for _, a := range it.at {
			ats = append(ats, a.obj())
		}
		d := newD("type", it.typ, "name", it.name, "title", it.title, "kind", it.kind, "own", it.own, "at", ats,
			"entries", strs(it.entries), "rank", int64(it.rank))
		if it.hasEvents {
			d.Set("events", strs(it.events))
		}
		readers = append(readers, d)
	}
	title := cmeta.Synonym
	if title == "" {
		title = source.Humanize(col)
	}
	ttitle := ""
	if tmeta != nil {
		ttitle = tmeta.Synonym
	}
	if ttitle == "" {
		ttitle = source.Humanize(ts)
	}
	allNotes := strs(notes)
	for _, n := range f.notes[:min(len(f.notes), 3)] {
		allNotes = append(allNotes, n)
	}
	types0 := cmeta.Types
	if types0 == nil {
		types0 = []string{}
	}
	return newD("version", int64(AttrsVersion), "attr", newD("name", col, "title", title, "types", strs(types0),
		"table", ts, "table_title", ttitle), "cases", cases, "readers", readers, "notes", allNotes), nil
}
