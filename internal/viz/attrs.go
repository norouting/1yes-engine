// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/attrs.py
//
// Реквизит объекта – кто ставит значение и кто его читает, по коду конфигурации и расширений (поиск по тексту,
// templatize code-search; без исполнения) до точек входа (wFinder). Нужно ленте реквизита 1Yes.Flow: плашки «как
// появился объект» и «Дальше читают».
//
// Где ставят: в модулях самого объекта – присваивание, колонка запроса с этим именем, заполнение из структуры данных
// заполнения. Случаи: create, copy, basis (виды оснований из метаданных и из развилок «Обработки заполнения» по типу),
// processing (кто создаёт объект вне его модулей – до точек входа), input (поле основной формы и его «При изменении»).
// Кто читает: запросы (путь поля разбором запроса, временные таблицы и вложенные запросы – колонкой до таблиц), свои
// модули – чтение вне присваивания и путь строкой. Чтения в событиях записи самого объекта – с меткой own.
package viz

import (
	"slices"
	"sort"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/querylin"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// AttrsVersion – VERSION: формат результата поиска реквизита.
const AttrsVersion = 1

const (
	atMaxReaders  = 60  // мест чтения до подъёма – не больше (дальше – заметка)
	atBudgetUp    = 200 // поисков на подъём всех читателей – не больше
	atNarrowFiles = 300 // чужих модулей, где упомянут объект, – не больше (сначала те, где упомянут чаще)
	atSnipAround  = 3   // строк кода вокруг места чтения – во вход модели
	atSnipMax     = 16  // строк фрагмента – не больше
)

// atRankEntry – RANK_ENTRY: порядок читателей по точке входа.
var atRankEntry = map[string]int{"job": 0, "background": 1, "subscription": 2, "event": 3, "command": 4, "form": 5,
	"module": 6}

// atRankOwner – RANK_OWNER: порядок читателей по объекту, который читает.
var atRankOwner = map[string]int{"CommonModule": 0, "DataProcessor": 1, "Report": 2, "Document": 3, "Catalog": 4,
	"InformationRegister": 5, "AccumulationRegister": 5}

var atRef = map[string]string{"Document": "DocumentRef", "Catalog": "CatalogRef",
	"ChartOfCharacteristicTypes": "ChartOfCharacteristicTypesRef", "ChartOfAccounts": "ChartOfAccountsRef",
	"ChartOfCalculationTypes": "ChartOfCalculationTypesRef", "BusinessProcess": "BusinessProcessRef",
	"Task": "TaskRef", "ExchangePlan": "ExchangePlanRef"}

var atRuRef = map[string]string{"Document": "ДокументСсылка", "Catalog": "СправочникСсылка",
	"ChartOfCharacteristicTypes": "ПланВидовХарактеристикСсылка", "ChartOfAccounts": "ПланСчетовСсылка",
	"ChartOfCalculationTypes": "ПланВидовРасчетаСсылка", "BusinessProcess": "БизнесПроцессСсылка",
	"Task": "ЗадачаСсылка", "ExchangePlan": "ПланОбменаСсылка"}

var atRuRefKind = func() map[string]string {
	out := map[string]string{}
	for k, v := range atRuRef {
		out[v] = k
	}
	return out
}()

// KindGen – KIND_GEN: вид объекта в родительном падеже.
var KindGen = map[string]string{"Document": "документа", "Catalog": "справочника",
	"InformationRegister": "регистра сведений", "AccumulationRegister": "регистра накопления",
	"ChartOfCharacteristicTypes": "плана видов характеристик"}

var (
	atFill      = []string{"обработказаполнения", "fillingprocessing"}
	atCopy      = []string{"прикопировании", "oncopy"}
	atEventsOwn = []string{"передзаписью", "обработкапроверкизаполнения", "обработкапроведения", "призаписи",
		"обработкаудаленияпроведения", "передудалением"}
)

// atKindOf – KIND_OF: вид объекта читателя.
var atKindOf = map[string]string{"CommonModule": "common", "DataProcessor": "processor", "Report": "report",
	"Document": "document", "Catalog": "catalog", "InformationRegister": "register",
	"AccumulationRegister": "register", "CommonForm": "form", "CommonCommand": "command"}

var (
	reAtSelect   = pyre.MustCompile(`(?i)\b(ВЫБРАТЬ|SELECT)\b`, 0)
	reAtStrs     = pyre.MustCompile(`"([^"]*)"`, 0)
	reAtTypeOf   = pyre.MustCompile(`ТипЗнч\s*\(\s*ДанныеЗаполнения\s*(?:\.\s*([\wЁё]+))?\s*\)`, 0)
	reAtTypeRef  = pyre.MustCompile(`Тип\s*\(\s*"([\wЁё]+Ссылка\.[\wЁё]+)"\s*\)`, 0)
	reAtCallHead = pyre.MustCompile(`\s*([\wЁё]+)\s*\(`, 0)
	reAtElse     = pyre.MustCompile(`(?i)\s*(ИначеЕсли|Иначе|КонецЕсли)\b`, 0)
	reAtCall     = pyre.MustCompile(`(?<![\wЁё.])([\wЁё]+)\s*\(`, 0)
	reAtInput    = pyre.MustCompile(`<InputField name="([^"]+)"[^>]*>(.*?)</InputField>`, pyre.S)
	reAtOnChange = pyre.MustCompile(`<Event name="OnChange">([^<]+)</Event>`, 0)
	reAtObjPath  = pyre.MustCompile(`(?i)(Объект|Object)\.`, 0)
)

// ---------- строки и литералы ----------

// atCode – _code: строка без комментария (комментарий в строковом литерале не режем).
func atCode(ln string) string {
	i := strings.Index(ln, "//")
	if i < 0 || strings.Count(ln[:i], `"`)%2 == 1 {
		return ln
	}
	return ln[:i]
}

// atQuoteOpen – _quote_open: строковый литерал открыт в конце строки (число кавычек вне «""» нечётно).
func atQuoteOpen(ln string) bool {
	return strings.Count(strings.ReplaceAll(ln, `""`, ""), `"`)%2 == 1
}

// atGap – _gap: строка между строками многострочного литерала – пустая или комментарий.
func atGap(ln string) bool {
	s := py.Strip(ln)
	return s == "" || strings.HasPrefix(s, "//")
}

// Literal – literal: многострочный литерал вокруг строки i (с 0) – первая, последняя, текст; ok=false – None.
// Продолжение литерала в 1С – строки с «|» (между ними – пустые строки и комментарии).
func Literal(lines []string, i int) (a, b int, text string, ok bool) {
	cont := func(k int) bool { return strings.HasPrefix(py.LStrip(lines[k]), "|") }
	if !cont(i) {
		nxt := i + 1
		for nxt < len(lines) && atGap(lines[nxt]) {
			nxt++
		}
		if !(atQuoteOpen(atCode(lines[i])) && nxt < len(lines) && cont(nxt)) {
			return 0, 0, "", false
		}
		a = i
	} else {
		a = i
		for a > 0 && (cont(a) || atGap(lines[a])) {
			a--
		}
		if !atQuoteOpen(lines[a]) {
			return 0, 0, "", false
		}
	}
	b = a + 1
	for b < len(lines) && (atGap(lines[b]) || (cont(b) && !atQuoteOpen(py.LStrip(lines[b])[1:]))) {
		b++
	}
	if b >= len(lines) || !cont(b) {
		return 0, 0, "", false
	}
	q := strings.ReplaceAll(lines[a], `""`, "\x00")
	parts := []string{strings.ReplaceAll(q[strings.LastIndex(q, `"`)+1:], "\x00", `""`)}
	for k := a + 1; k <= b; k++ {
		if atGap(lines[k]) {
			continue
		}
		s := py.LStrip(lines[k])[1:]
		if k == b {
			s = strings.ReplaceAll(s, `""`, "\x00")
			if j := strings.Index(s, `"`); j >= 0 {
				s = s[:j]
			}
			s = strings.ReplaceAll(s, "\x00", `""`)
		}
		parts = append(parts, s)
	}
	return a, b, strings.ReplaceAll(strings.Join(parts, "\n"), `""`, `"`), true
}

// ---------- запросы ----------

// atPaths – _paths: пути полей («path») в выражении разбора и в списках, по порядку (с повторами); вложенный запрос
// («insub») – словарём Python: части, источники и их параметры, условия.
func atPaths(e any, out *[][]string) {
	switch x := e.(type) {
	case base.Tuple:
		if len(x) > 0 && x[0] == "path" {
			t, _ := x[1].(base.Tuple)
			p := make([]string, len(t))
			for i, s := range t {
				p[i], _ = s.(string)
			}
			*out = append(*out, p)
			return
		}
		for _, y := range x {
			atPaths(y, out)
		}
	case base.QCols:
		for _, y := range x {
			atPaths(y, out)
		}
	case []base.Tuple:
		for _, y := range x {
			atPaths(y, out)
		}
	case *base.QQuery:
		if x == nil {
			return
		}
		for _, p := range x.Parts {
			atPaths(p, out)
		}
		for _, o := range x.Order {
			atPaths(o.E, out)
		}
	case *base.QPart:
		atPaths(x.Cols, out)
		for _, s := range x.From {
			atPaths(s, out)
		}
		atPaths(x.Where, out)
		atPaths(x.Group, out)
		atPaths(x.Having, out)
		for _, gs := range x.GroupSets {
			atPaths(gs, out)
		}
	case *base.QSrc:
		for _, p := range x.Params {
			atPaths(p, out)
		}
		atPaths(x.Query, out)
		for _, s := range x.From {
			atPaths(s, out)
		}
		atPaths(x.On, out)
	}
}

// atMetaSynonym – _meta_synonym: синоним объекта из его метаданных ("" – None: объект не прочитан).
func atMetaSynonym(repo *source.Repo, kind, name string) (syn string) {
	defer func() {
		if recover() != nil {
			syn = ""
		}
	}()
	l, err := load(repo, kind, name)
	if err != nil {
		return ""
	}
	return l.meta.Synonym
}

// Types – типы полей таблиц конфигурации по метаданным (кеш на объект): поле – список типов «cfg:DocumentRef.Имя».
type Types struct {
	repo *source.Repo
	memo map[[2]string]*meta.Meta // nil – объекта нет или XML не прочитан
}

// NewTypes – Types(repo).
func NewTypes(repo *source.Repo) *Types {
	return &Types{repo: repo, memo: map[[2]string]*meta.Meta{}}
}

func (t *Types) meta(kind, name string) (m *meta.Meta) {
	defer func() {
		if recover() != nil {
			m = nil
		}
	}()
	l, err := load(t.repo, kind, name)
	if err != nil {
		return nil
	}
	return l.meta
}

// Words – words: поле таблицы словами – «Дата производства» документа «Этап производства» (синонимы метаданных).
func (t *Types) Words(kind, name, sub string, path []string) string {
	first := ""
	if len(path) > 0 {
		first = path[0]
	}
	t.Field(kind, name, sub, first)
	m := t.memo[[2]string{kind, name}]
	var a *meta.Attr
	if m != nil && m.Attrs != nil && len(path) > 0 {
		for n, x := range m.Attrs.All() {
			if py.Lower(n) == py.Lower(path[0]) {
				a = x
				break
			}
		}
	}
	title := ""
	if a != nil {
		title = a.Synonym
	}
	if title == "" {
		last := ""
		if len(path) > 0 {
			last = path[len(path)-1]
		}
		title = source.Humanize(last)
	}
	obj := ""
	if m != nil {
		obj = m.Synonym
	}
	if obj == "" {
		obj = source.Humanize(name)
	}
	return strings.ReplaceAll("«"+title+"» "+KindGen[kind]+" «"+obj+"»", "  ", " ")
}

// Field – field: типы поля field таблицы kind.name(.sub).
func (t *Types) Field(kind, name, sub, field string) []string {
	key := [2]string{kind, name}
	m, ok := t.memo[key]
	if !ok {
		m = t.meta(kind, name)
		t.memo[key] = m
	}
	if m == nil {
		return nil
	}
	if sub != "" && m.TS != nil {
		if ts, ok := m.TS.Get(sub); ok {
			if ts == nil || ts.Cols == nil {
				return nil
			}
			if col, _ := ts.Cols.Get(field); col != nil {
				return col.Types
			}
			return nil
		}
	}
	low := py.Lower(field)
	if m.Attrs != nil {
		for n, a := range m.Attrs.All() {
			if py.Lower(n) == low {
				return a.Types
			}
		}
	}
	return nil
}

// atHit – место запроса: how – read | ref | col, via – откуда ("" – None), words и key – у колонки (ok – есть).
type atHit struct {
	how, via, words, key string
}

// atQueryHits – query_hits: где запрос q читает реквизит own (Тип, Имя) или называет колонку его именем; ok=false –
// запрос не разобран (исключение Python – место без вывода).
func atQueryHits(q, attr string, own [2]string, types *Types) (out []atHit, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			out, ok = nil, false
		}
	}()
	low := py.Lower(attr)
	refName, has := atRef[own[0]]
	if !has {
		refName = own[0] + "Ref"
	}
	ref := "cfg:" + refName + "." + own[1]
	lin := querylin.New(q)

	ownField := func(kind, name, sub string, rest []string) string {
		if len(rest) == 1 && py.Lower(rest[0]) == low && kind == own[0] && py.Lower(name) == py.Lower(own[1]) &&
			sub == "" {
			return "read"
		}
		if len(rest) == 2 && py.Lower(rest[1]) == low && slices.Contains(types.Field(kind, name, sub, rest[0]), ref) {
			return "ref"
		}
		return ""
	}

	resolve := func(part *base.QPart, path []string) (string, string) {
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
		}
		if src == nil || len(rest) == 0 {
			return "", ""
		}
		if src.Kind == "meta" {
			k, n, sub := src.Meta.Kind, src.Meta.Name, src.Meta.Sub
			how := ownField(k, n, sub, rest)
			if how == "" {
				return "", ""
			}
			via := enRu(k) + "." + n
			if sub != "" {
				via += "." + sub
			}
			return how, via
		}
		if src.Kind == "temp" || src.Kind == "sub" {
			var inner *base.QQuery
			if src.Kind == "temp" {
				inner, _ = lin.Temps.Get(src.Name)
			} else {
				inner = src.Query
			}
			if inner == nil {
				return "", ""
			}
			col := lin.Column(rest[0], inner)
			for _, s := range col.Sources {
				for _, fp := range s.Fields {
					full := append(slices.Clone(fp), rest[1:]...)
					if how := ownField(s.Kind, s.Name, s.Sub, full); how != "" {
						return how, s.Table
					}
				}
			}
		}
		return "", ""
	}

	var visit func(sel *base.QQuery)
	visit = func(sel *base.QQuery) {
		if sel == nil {
			return
		}
		for _, part := range sel.Parts {
			for _, col := range part.Cols {
				if col[0] != "col" {
					continue
				}
				if name, _ := col[1].(string); py.Lower(name) == low {
					// чем: колонка – поле таблицы объекта, словами
					var src *querylin.Source
					for _, x := range lin.Column(name, sel).Sources {
						if len(x.Fields) > 0 {
							src = x
							break
						}
					}
					h := atHit{how: "col"}
					if src != nil {
						h.words = types.Words(src.Kind, src.Name, src.Sub, src.Fields[0])
						h.key = enRu(src.Kind) + "." + src.Name + "." + src.Fields[0][0]
					}
					out = append(out, h)
				}
			}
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
				if len(path) == 0 || py.Lower(path[len(path)-1]) != low || seen[k] {
					continue
				}
				seen[k] = true
				if how, via := resolve(part, path); how != "" {
					out = append(out, atHit{how: how, via: via})
				}
			}
		}
	}

	for _, st := range dcs.Statements(q) {
		if !st.Drop {
			visit(dcs.Select(st.Text, st.Strings))
		}
	}
	return out, true
}

// ---------- поиск ----------

// atNarrow – _narrow: имя реквизита частое – свои модули целиком, чужие – только те, где упомянут сам объект, в них –
// строки со словом.
func atNarrow(repo *source.Repo, f *wFinder, dir, name, attr string, word *pyre.Regexp, notes *[]string) []canon.Obj {
	hits, err := wSearchAll(repo, attr, "cf/"+dir+"/"+name+"/**/*.bsl")
	if err != nil {
		wThrow(err)
	}
	own := map[string]bool{}
	for _, h := range hits {
		own[pyStr(jget(h, "file_path"))] = true
	}
	seen, err := wSearchAll(repo, name, wGlob)
	if err != nil {
		if !isSourceErr(err) {
			wThrow(err)
		}
		*notes = append(*notes, "«"+attr+"» и «"+name+"» в коде встречаются слишком часто – чтения искали только в модулях объекта")
		return hits
	}
	count := map[string]int{}
	var files []string
	for _, h := range seen {
		p := pyStr(jget(h, "file_path"))
		if !own[p] {
			if _, ok := count[p]; !ok {
				files = append(files, p)
			}
			count[p]++
		}
	}
	sort.SliceStable(files, func(i, j int) bool {
		if count[files[i]] != count[files[j]] {
			return count[files[i]] > count[files[j]]
		}
		return files[i] < files[j]
	})
	if len(files) > atNarrowFiles {
		*notes = append(*notes, "модулей, где упомянут «"+name+"», "+itoa(len(files))+" – чтения искали в "+
			itoa(atNarrowFiles)+", где он чаще")
		files = files[:atNarrowFiles]
	}
	f.load(files)
	for _, p := range files {
		for i, ln := range strings.Split(f.text(p), "\n") {
			if word.Search(ln) != nil {
				hits = append(hits, canon.O("file_path", p, "line", int64(i+1), "text", ln))
			}
		}
	}
	*notes = append(*notes, "«"+attr+"» в коде встречается слишком часто – чтения искали в модулях, где упомянут «"+name+"»")
	return hits
}

// atDispatch – _dispatch: развилки «Обработки заполнения» по типу основания – процедура → «ДокументСсылка.X» (в
// порядке появления) и «ДокументСсылка.X» → ключ данных заполнения ("" – None: сама ссылка).
func atDispatch(text string, a, b int) (procs []string, out map[string][]string, keys map[string]string) {
	lines := strings.Split(text, "\n")
	out, keys = map[string][]string{}, map[string]string{}
	var pending []string
	key := ""
	if b == 0 {
		b = a
	}
	for k := a; k <= b; k++ {
		ln := atCode(lines[k-1])
		if m := reAtTypeOf.Search(ln); m != nil {
			key = m.Group(1)
		}
		if types := reAtTypeRef.FindAll(ln); len(types) > 0 {
			pending = types
			for _, tp := range types {
				if _, ok := keys[tp]; !ok {
					keys[tp] = key
				}
			}
			continue
		}
		m := reAtCallHead.Match(ln)
		if len(pending) > 0 && m != nil && !slices.Contains([]string{"если", "иначеесли", "заполнитьзначениясвойств"},
			py.Lower(m.Group(1))) {
			p := m.Group(1)
			if _, ok := out[p]; !ok {
				procs = append(procs, p)
			}
			out[p] = append(out[p], pending...)
			pending = nil
		} else if reAtElse.Match(ln) != nil {
			pending = nil
		}
	}
	return procs, out, keys
}

// atCalls – _calls: кто кого зовёт внутри модуля: процедура → вызванные процедуры модуля.
func atCalls(text string, procs []wProc) map[string]map[string]bool {
	names := map[string]string{}
	for _, p := range procs {
		names[py.Lower(p.name)] = p.name
	}
	lines := strings.Split(text, "\n")
	out := map[string]map[string]bool{}
	for _, p := range procs {
		got := map[string]bool{}
		b := p.b
		if b == 0 {
			b = p.a
		}
		for _, ln := range lines[min(p.a, len(lines)):min(max(b, p.a), len(lines))] {
			for _, m := range reAtCall.FindIter(atCode(ln)) {
				if n, ok := names[py.Lower(m.Group(1))]; ok && n != p.name {
					got[n] = true
				}
			}
		}
		out[p.name] = got
	}
	return out
}

// atFormInput – _form_input: поле основной формы с путём «Объект.<реквизит>» → форма, элемент, обработчик «При
// изменении» ("" – None); ok=false – None.
func atFormInput(repo *source.Repo, dir, name, attr string, forms []string) (form, el, handler string, ok bool) {
	dp := pyre.Cached(`<DataPath>(?:Объект|Object)\.`+pyre.Escape(attr)+`</DataPath>`, 0)
	for _, f := range forms {
		fn := f
		if fn == "" {
			fn = "None"
		}
		xml, _, err := repo.Read(dir+"/"+name+"/Forms/"+fn+"/Ext/Form.xml", "")
		if err != nil {
			wThrow(err)
		}
		for _, m := range reAtInput.FindIter(xml) {
			body := m.Group(2)
			if dp.Search(body) != nil {
				h := ""
				if hm := reAtOnChange.Search(body); hm != nil {
					h = hm.Group(1)
				}
				return f, m.Group(1), h, true
			}
		}
	}
	return "", "", "", false
}

// atLine – строка фрагмента: номер и текст.
type atLine struct {
	k int
	s string
}

// atSnippet – _snippet: фрагмент кода вокруг строк at (с 1), соседние окна сливаются, не больше atSnipMax.
func atSnippet(lines []string, at []int) []atLine {
	keep := map[int]bool{}
	for _, a := range at {
		for k := max(1, a-atSnipAround); k <= min(len(lines), a+atSnipAround); k++ {
			keep[k] = true
		}
	}
	ks := make([]int, 0, len(keep))
	for k := range keep {
		ks = append(ks, k)
	}
	sort.Ints(ks)
	out := []atLine{}
	for _, k := range ks[:min(len(ks), atSnipMax)] {
		out = append(out, atLine{k, py.RStrip(lines[k-1])})
	}
	return out
}

func atSnipObj(s []atLine) []any {
	out := make([]any, len(s))
	for i, x := range s {
		out[i] = []any{int64(x.k), x.s}
	}
	return out
}

// atLineOf – _line: строка line текста без пробелов по краям ("" – нет такой).
func atLineOf(text string, line int) string {
	lines := strings.Split(text, "\n")
	if 0 < line && line <= len(lines) {
		return py.Strip(lines[line-1])
	}
	return ""
}

// ReaderID – _reader_id: устойчивый id читателя – объект, у своего объекта – и процедура первого места.
func ReaderID(r any) string {
	out := pyStr(jget(r, "type")) + "." + pyStr(jget(r, "name"))
	at := jlist(jget(r, "at"))
	if len(at) > 0 && pyStr(jget(r, "type")) != "CommonModule" {
		mod := pyStr(jget(at[0], "module"))
		if strings.HasPrefix(mod, "Документ") || strings.HasPrefix(mod, "Справочник") {
			out += "#" + pyStr(jget(at[0], "proc"))
		}
	}
	return out
}

// atOwnerOf – owner_of: модуль → объект конфигурации, которому он принадлежит (Тип, Имя).
func atOwnerOf(mod wMod) [2]string {
	switch mod.k {
	case "common":
		return [2]string{"CommonModule", mod.a}
	case "commonform":
		return [2]string{"CommonForm", mod.a}
	case "commoncommand":
		return [2]string{"CommonCommand", mod.a}
	}
	return [2]string{mod.a, mod.b}
}

func atRankOwnerOf(t string) int {
	if n, ok := atRankOwner[t]; ok {
		return n
	}
	return 9
}

// atSetter – где ставят: место, строка, how – set | col, у колонки – words и key.
type atSetter struct {
	pl         wPlace
	line       int
	how        string
	words, key string
}

// atRead – где читают: место, строка, how – read | ref | path | code, via, свой ли модуль, путь строкой, фрагмент.
type atRead struct {
	pl       wPlace
	line     int
	how, via string
	mine     bool
	text     string
	snip     []atLine
}

// atAt – место читателя (at): ключи – module, proc, line, how, via?, text?, code, snip.
type atAt struct {
	module, proc   string
	line           int
	how, via, text string
	code           string
	snip           []atLine
}

func (a atAt) obj() D {
	d := newD("module", a.module, "proc", a.proc, "line", int64(a.line), "how", a.how)
	if a.via != "" {
		d.Set("via", a.via)
	}
	if a.text != "" {
		d.Set("text", a.text)
	}
	d.Set("code", a.code)
	d.Set("snip", atSnipObj(a.snip))
	return d
}

type attrsItem struct {
	typ, name, title, kind string
	own                    bool
	at                     []atAt
	entries                []string
	rank                   int
}

type atKey struct {
	a, b, c string
	mine    bool
}

// FindAttr – find: кто ставит и кто читает реквизит attr объекта t.name → {"version", "attr", "cases", "readers",
// "notes"}; «ТЧ.Колонка» – колонка табличной части (findColumn).
func FindAttr(repo *source.Repo, t, name, attr string) (out D, err error) {
	defer func() {
		if r := recover(); r != nil {
			switch x := r.(type) {
			case wFail:
				out, err = nil, x.err
			case raised:
				out, err = nil, x.err
			case *py.Exc:
				out, err = nil, x
			default:
				panic(r)
			}
		}
	}()
	if ts, col := SplitAttr(attr); ts != "" {
		return findColumn(repo, t, name, ts, col) // «ТЧ.Колонка» – колонка табличной части
	}
	f := newFinder(repo)
	f.budget = atBudgetUp
	own := [2]string{t, name}
	l, err := load(repo, t, name)
	if err != nil {
		return nil, err
	}
	m := l.meta
	var aMeta *meta.Attr
	for n, a := range m.Attrs.All() {
		if py.Lower(n) == py.Lower(attr) {
			aMeta = a
			break
		}
	}
	if aMeta == nil {
		return nil, &source.SourceError{Msg: "у «" + name + "» нет реквизита «" + attr + "»"}
	}
	for _, n := range m.Attrs.Keys() {
		if py.Lower(n) == py.Lower(attr) {
			attr = n
			break
		}
	}
	types := NewTypes(repo)
	notes := []string{}
	word := pyre.Cached(`(?<![\wЁё])`+pyre.Escape(attr)+`(?![\wЁё])`, pyre.I)
	dir, ok := source.TypeDirs.Get(t)
	if !ok {
		return nil, py.Raise("KeyError", "%s", py.ReprStr(t))
	}
	hits, err := wSearchAll(repo, attr, wGlob)
	if err != nil {
		if !isSourceErr(err) || !strings.Contains(err.Error(), "неполную выдачу") {
			return nil, err
		}
		hits = atNarrow(repo, f, dir, name, attr, word, &notes)
	}
	paths := make([]string, len(hits))
	for i, h := range hits {
		paths[i] = pyStr(jget(h, "file_path"))
	}
	f.load(paths)
	baseDir := repo.Root + "/" + dir + "/" + name + "/"

	var setters []atSetter
	var reads []atRead
	unresolved := 0
	type litKey struct {
		path string
		a    int
	}
	literals := map[litKey]bool{}
	setRe := pyre.Cached(`\s*(?:(?:ЭтотОбъект|Объект|ThisObject|Object)\.)?`+pyre.Escape(attr)+`\s*=(?!=)`, pyre.I)
	for _, h := range hits {
		path, line := pyStr(jget(h, "file_path")), hitLine(h)
		lines := strings.Split(f.text(path), "\n")
		if !(0 < line && line <= len(lines)) || word.Search(lines[line-1]) == nil {
			continue
		}
		pl, ok := f.place(path, line)
		if !ok {
			continue
		}
		mine := strings.HasPrefix(path, baseDir)
		if la, lb, ltext, isLit := Literal(lines, line-1); isLit {
			key := litKey{path, la}
			if !literals[key] {
				literals[key] = true
				var got []atHit
				parsed := true
				if reAtSelect.Search(ltext) != nil {
					got, parsed = atQueryHits(ltext, attr, own, types)
				}
				if !parsed {
					unresolved++
					continue
				}
				for _, g := range got {
					if g.how == "col" {
						if mine {
							setters = append(setters, atSetter{pl: pl, line: la + 1, how: "col", words: g.words, key: g.key})
						}
					} else {
						var at []int
						for k := la; k <= lb; k++ {
							if word.Search(lines[k]) != nil {
								at = append(at, k+1)
							}
						}
						reads = append(reads, atRead{pl: pl, line: la + 1, how: g.how, via: g.via, mine: mine,
							snip: atSnippet(lines, at)})
					}
				}
			}
			continue
		}
		code := atCode(lines[line-1])
		if word.Search(code) == nil {
			continue
		}
		// путь строкой в своих модулях: «"Объект.Имя"», список реквизитов «"..., Имя, ..."»
		if mine {
			hit := ""
			found := false
			for _, s := range reAtStrs.FindAll(code) {
				if word.Search(s) != nil {
					hit, found = s, true
					break
				}
			}
			if found {
				reads = append(reads, atRead{pl: pl, line: line, how: "path", mine: true, text: hit,
					snip: atSnippet(lines, []int{line})})
				continue
			}
		}
		if !mine {
			unresolved++
			continue
		}
		if setRe.Match(code) != nil {
			setters = append(setters, atSetter{pl: pl, line: line, how: "set"})
		} else {
			reads = append(reads, atRead{pl: pl, line: line, how: "code", mine: true,
				snip: atSnippet(lines, []int{line})})
		}
	}

	// --- случаи: как появился объект ---
	objPath := baseDir + "Ext/ObjectModule.bsl"
	objText := f.text(objPath)
	procs := wProcedures(objText)
	byName := map[string]wProc{}
	for _, p := range procs {
		byName[py.Lower(p.name)] = p
	}
	calls := atCalls(objText, procs)
	var fill, copyP *wProc
	for _, k := range atFill {
		if p, ok := byName[k]; ok {
			fill = &p
			break
		}
	}
	for _, k := range atCopy {
		if p, ok := byName[k]; ok {
			copyP = &p
			break
		}
	}
	var dispProcs []string
	disp, dispKeys := map[string][]string{}, map[string]string{}
	if fill != nil {
		dispProcs, disp, dispKeys = atDispatch(objText, fill.a, fill.b)
	}

	reach := func(start string) map[string]bool {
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

	where := func(s atSetter) D {
		text := f.text(s.pl.path)
		d := newD("module", wModuleTitle(s.pl.mod), "proc", s.pl.proc, "line", int64(s.line), "how", s.how,
			"code", atLineOf(text, s.line), "snip", atSnipObj(atSnippet(strings.Split(text, "\n"), []int{s.line})))
		if s.words != "" {
			d.Set("words", s.words)
		}
		if s.key != "" {
			d.Set("key", s.key)
		}
		return d
	}
	wheres := func(ss []atSetter) []any {
		out := []any{}
		for _, s := range ss {
			out = append(out, where(s))
		}
		return out
	}

	var byProcKeys []string
	byProc := map[string][]atSetter{}
	for _, s := range setters {
		if s.pl.path != objPath {
			continue
		}
		if _, ok := byProc[s.pl.proc]; !ok {
			byProcKeys = append(byProcKeys, s.pl.proc)
		}
		byProc[s.pl.proc] = append(byProc[s.pl.proc], s)
	}
	fillSet, copySet := map[string]bool{}, map[string]bool{}
	for _, p := range byProcKeys {
		if fill != nil && reach(fill.name)[p] {
			fillSet[p] = true
		}
		if copyP != nil && reach(copyP.name)[p] {
			copySet[p] = true
		}
	}
	var basisKeys []string
	basisOf := map[string]map[string]bool{} // основание → процедуры, которые ставят реквизит только в его ветке
	shared := map[string]int{}
	for _, p := range dispProcs {
		for q := range reach(p) {
			shared[q]++
		}
	}
	for _, p := range dispProcs {
		var hit []string
		for q := range reach(p) {
			if _, ok := byProc[q]; ok && shared[q] == 1 {
				hit = append(hit, q)
			}
		}
		for _, tp := range disp[p] {
			if _, ok := basisOf[tp]; !ok {
				basisKeys = append(basisKeys, tp)
				basisOf[tp] = map[string]bool{}
			}
			for _, q := range hit {
				basisOf[tp][q] = true
			}
		}
	}

	cases := []any{}
	var top []atSetter
	if fill != nil {
		for _, s := range byProc[fill.name] {
			if s.how == "set" {
				top = append(top, s)
			}
		}
	}
	cases = append(cases, newD("id", "create", "title", "Создать", "kind", "command", "where", wheres(top)))
	var copyWhere []atSetter
	for _, p := range sortedKeys(copySet) {
		copyWhere = append(copyWhere, byProc[p]...)
	}
	cases = append(cases, newD("id", "copy", "title", "Скопировать", "kind", "command", "where", wheres(copyWhere)))
	var kindKeys []string
	kinds := map[string]map[string]bool{}
	addKind := func(full string) map[string]bool {
		if _, ok := kinds[full]; !ok {
			kindKeys = append(kindKeys, full)
			kinds[full] = map[string]bool{}
		}
		return kinds[full]
	}
	for _, full := range l.extra.basedOn {
		k, n, _ := strings.Cut(full, ".")
		addKind(enRu(k) + "." + n)
	}
	for _, tp := range basisKeys {
		kind, n, _ := strings.Cut(tp, ".")
		if k, ok := atRuRefKind[kind]; ok {
			got := addKind(enRu(k) + "." + n)
			for q := range basisOf[tp] {
				got[q] = true
			}
		}
	}
	syn, err := repo.Synonyms()
	if err != nil {
		return nil, err
	}
	synGet := func(t, n string) string {
		v, _ := syn.Get(source.Object{Type: t, Name: n})
		return v
	}
	enOf := func(k string) string {
		if v, ok := source.RuTypes.Get(k); ok {
			return v
		}
		return k
	}
	titleOf := func(full string) string {
		k, n, _ := strings.Cut(full, ".")
		if v := synGet(enOf(k), n); v != "" {
			return v
		}
		return source.Humanize(n)
	}
	var ownBasis []string
	for _, full := range kindKeys {
		if len(kinds[full]) > 0 {
			ownBasis = append(ownBasis, full)
		}
	}
	sort.Strings(ownBasis)
	keyOf := func(full string) string {
		k, n, _ := strings.Cut(full, ".")
		return dispKeys[atRuRef[enOf(k)]+"."+n]
	}
	byTitle := slices.Clone(kindKeys)
	sort.SliceStable(byTitle, func(i, j int) bool { return titleOf(byTitle[i]) < titleOf(byTitle[j]) })
	menu := []any{}
	for _, full := range byTitle {
		if slices.Contains(ownBasis, full) {
			continue
		}
		d := newD("id", "basis:"+full, "title", titleOf(full))
		if k := keyOf(full); k != "" {
			d.Set("key", k)
		}
		menu = append(menu, d)
	}
	if len(menu) > 0 {
		cases = append(cases, newD("id", "basis", "title", "На основании", "kind", "document", "menu", menu,
			"where", wheres(top)))
	}
	for _, full := range ownBasis {
		d := newD("id", "basis:"+full, "title", "Из «"+titleOf(full)+"»", "kind", "document")
		if k := keyOf(full); k != "" {
			d.Set("key", k)
		}
		var ws []atSetter
		for _, p := range sortedKeys(kinds[full]) {
			ws = append(ws, byProc[p]...)
		}
		d.Set("where", wheres(ws))
		cases = append(cases, d)
	}

	procsMenu := atProcessingMenu(repo, f, t, name, baseDir, synGet)
	inBasis := map[string]bool{}
	for _, ps := range basisOf {
		for q := range ps {
			inBasis[q] = true
		}
	}
	var structW []atSetter
	for _, p := range sortedKeys(fillSet) {
		for _, s := range byProc[p] {
			if !inBasis[p] && !slices.Contains(top, s) {
				structW = append(structW, s)
			}
		}
	}
	if len(procsMenu) > 0 {
		cases = append(cases, newD("id", "processing", "title", "Обработкой", "kind", "processor", "menu", procsMenu,
			"where", wheres(structW)))
	}
	if form, el, handler, ok := atFormInput(repo, dir, name, attr, m.Forms); ok {
		fpath := baseDir + "Forms/" + form + "/Ext/Form/Module.bsl"
		var hp *wProc
		if handler != "" {
			for _, p := range wProcedures(f.text(fpath)) {
				if py.Lower(p.name) == py.Lower(handler) {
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
			ws = append(ws, newD("module", wModuleTitle(wMod{k: "form", a: t, b: name, c: form, n: 4}), "proc", hp.name,
				"line", int64(hp.a), "how", "handler", "code", atLineOf(text, hp.a),
				"snip", atSnipObj(atSnippet(strings.Split(text, "\n"), []int{hp.a, hb}))))
		}
		cases = append(cases, newD("id", "input", "title", "Ввод в поле", "kind", "form", "form", form, "element", el,
			"where", ws))
	}

	// --- читатели: по объекту, который читает (свой объект – по процедуре), точки входа – внутри пункта ---
	var items []*attrsItem
	index := map[atKey]*attrsItem{}
	onWrite := map[string]bool{}
	for _, p := range procs {
		if slices.Contains(atEventsOwn, py.Lower(p.name)) {
			for q := range reach(p.name) {
				onWrite[q] = true
			}
		}
	}
	onMake := map[string]bool{}
	if fill != nil {
		for q := range reach(fill.name) {
			onMake[q] = true
		}
	}
	if copyP != nil {
		for q := range reach(copyP.name) {
			onMake[q] = true
		}
	}
	// сначала общие модули и обработки – им бюджет подъёма нужнее
	sort.SliceStable(reads, func(i, j int) bool {
		return atRankOwnerOf(atOwnerOf(reads[i].pl.mod)[0]) < atRankOwnerOf(atOwnerOf(reads[j].pl.mod)[0])
	})
	f.left = atBudgetUp
	for _, r := range reads[:min(len(reads), atMaxReaders)] {
		mod, path, proc := r.pl.mod, r.pl.path, r.pl.proc
		owner := atOwnerOf(mod)
		mine := owner == own
		if mine && mod.k == "object" && onMake[proc] {
			continue // чтение в ходе заполнения или копирования – ход случая, а не «куда идёт дальше»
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
					title = source.Humanize(owner[1])
				}
			}
			kind, ok := atKindOf[owner[0]]
			if !ok {
				kind = "object"
			}
			it = &attrsItem{typ: owner[0], name: owner[1], title: title, kind: kind,
				own: mine && mod.k == "object" && onWrite[proc], at: []atAt{}, entries: []string{}, rank: 9}
			index[k] = it
			items = append(items, it)
		}
		at := atAt{module: wModuleTitle(mod), proc: proc, line: r.line, how: r.how, via: r.via, text: r.text,
			code: atLineOf(f.text(path), r.line), snip: r.snip}
		if at.snip == nil {
			at.snip = []atLine{}
		}
		if !slices.ContainsFunc(it.at, func(x atAt) bool { return atAtEq(x, at) }) {
			it.at = append(it.at, at)
		}
		if it.own {
			continue // события записи самого объекта – на ленте, подъём не нужен
		}
		ups := f.up(mod, path, proc, r.pl.exp, 0, nil, wMaxDepth)
		if mine && slices.ContainsFunc(ups, func(e wEntry) bool {
			return e.kind == "event" && e.typ == t && e.name == name && (e.label == "заполнение" || e.label == "копирование")
		}) {
			items = slices.DeleteFunc(items, func(x *attrsItem) bool { return x == it })
			delete(index, k)
			continue // заполнение другим модулем объекта – тоже ход случая
		}
		if r.how == "path" && reAtObjPath.Match(r.text) != nil {
			it.rank = min(it.rank, atRankEntry["event"]) // связь параметров выбора: форма читает при выборе
		}
		for _, e := range ups {
			label := e.label
			if e.kind != "job" && e.kind != "background" && e.kind != "subscription" {
				t := synGet(e.typ, e.name)
				if t == "" {
					t = source.Humanize(e.name)
				}
				label = e.label + " «" + t + "»"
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
	if unresolved > 0 {
		notes = append(notes, "ещё мест, где не прочесть, чей это реквизит (переменная, выборка): "+itoa(unresolved))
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
		readers = append(readers, newD("type", it.typ, "name", it.name, "title", it.title, "kind", it.kind,
			"own", it.own, "at", ats, "entries", strs(it.entries), "rank", int64(it.rank)))
	}
	title := aMeta.Synonym
	if title == "" {
		title = source.Humanize(attr)
	}
	allNotes := strs(notes)
	for _, n := range f.notes[:min(len(f.notes), 3)] {
		allNotes = append(allNotes, n)
	}
	types0 := aMeta.Types
	if types0 == nil {
		types0 = []string{}
	}
	return newD("version", int64(AttrsVersion), "attr", newD("name", attr, "title", title, "types", strs(types0)),
		"cases", cases, "readers", readers, "notes", allNotes), nil
}

// atProcessingMenu – _processing_menu: обработки – кто создаёт объект вне его модулей («Документы.Имя.СоздатьДокумент()»)
// – до точек входа → пункты меню случая «Обработкой» [{id: processing:<Тип.Имя>, title, label, chain – от точки входа,
// background?, at}].
func atProcessingMenu(repo *source.Repo, f *wFinder, t, name, baseDir string, synGet func(t, n string) string) []any {
	procsMenu := []any{}
	mgr, ok := wManagers[t]
	if !ok {
		return procsMenu
	}
	rx := pyre.Cached(`(?<![\wЁё.])`+mgr+`\.`+pyre.Escape(name)+`\.(?:СоздатьДокумент|СоздатьЭлемент|CreateDocument|`+
		`CreateItem)\s*\(`, pyre.I)
	seen := map[[2]string]bool{}
	for _, h := range f.search(mgr+"."+name+".Создать", wGlob) {
		fp := pyStr(jget(h, "file_path"))
		if rx.Search(strOr(jget(h, "text"))) == nil || strings.HasPrefix(fp, baseDir) {
			continue
		}
		pl, ok := f.place(fp, hitLine(h))
		if !ok {
			continue
		}
		f.left = wPerPlace
		for _, e := range f.up(pl.mod, pl.path, pl.proc, pl.exp, 0, nil, wMaxDepth) {
			k := [2]string{e.typ, e.name}
			if seen[k] {
				continue
			}
			seen[k] = true
			chain, bg := e.chain, ""
			if e.kind == "background" {
				// запуск по имени из формы самой обработки: цепочка – от команды формы через запуск
				for _, lp := range e.launchers {
					if lp.mod.k != "form" || [2]string{lp.mod.a, lp.mod.b} != k {
						continue
					}
					var up *wEntry
					for _, x := range f.up(lp.mod, lp.path, lp.proc, lp.exp, 0, nil, wMaxDepth) {
						if x.kind == "form" {
							up = &x
							break
						}
					}
					if up != nil {
						c0 := chain[0]
						chain = append(slices.Clone(up.chain), chain...)
						bg = source.Humanize(c0[strings.LastIndex(c0, ".")+1:])
						break
					}
				}
			}
			title := synGet(e.typ, e.name)
			if title == "" {
				title = atMetaSynonym(repo, e.typ, e.name)
			}
			if title == "" {
				title = source.Humanize(e.name)
			}
			d := newD("id", "processing:"+e.typ+"."+e.name, "title", title, "label", e.label, "chain", strs(chain))
			if bg != "" {
				d.Set("background", bg)
			}
			d.Set("at", wModuleTitle(pl.mod)+"."+pl.proc+":"+itoa(hitLine(h)))
			procsMenu = append(procsMenu, d)
		}
	}
	return procsMenu
}

// atAtEq – at == at: словари места по значению.
func atAtEq(a, b atAt) bool {
	return a.module == b.module && a.proc == b.proc && a.line == b.line && a.how == b.how && a.via == b.via &&
		a.text == b.text && a.code == b.code && slices.Equal(a.snip, b.snip)
}

// sortedKeys – sorted(set).
func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
