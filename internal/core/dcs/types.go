// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/dcs.py
package dcs

import (
	"strings"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// ---------- тип поля набора данных из запроса (поле без valueType в схеме) ----------
// Платформа выводит тип поля набора-запроса из запроса: тип колонки – тип поля источника (реквизит, измерение, ресурс
// объекта метаданных, колонка вложенного запроса или временной таблицы), у ВЫБОР – типы ветвей, у объединения – всех
// частей. Здесь – то же по тексту запроса и XML метаданных источников; выражение, которое не разобрано (параметр,
// арифметика, функция), делает тип колонки неизвестным.
//
// Типы – []string: nil – неизвестен (None), пустой не-nil – известно, что типов нет ([] у NULL).

// MetaOf – meta_of (meta_reader): Of(вид, имя) – метаданные объекта конфигурации или nil; ConstantTypes – атрибут
// constant_types (типы значения константы; nil – атрибута нет).
type MetaOf struct {
	Of            func(kind, name string) *meta.Meta
	ConstantTypes func(name string) []string
}

// Col – колонка результата запроса: имя (как в запросе) и типы (nil – неизвестен).
type Col struct {
	Name  string
	Types []string
}

// Cols – {колонка в нижнем регистре: колонка} по порядку запроса.
type Cols = *py.Dict[string, Col]

// QueryTypes – типы колонок запросов набора данных: MetaOf – метаданные источников; Params – {параметр в нижнем
// регистре: типы} (параметры схемы).
type QueryTypes struct {
	MetaOf *MetaOf
	Params map[string][]string
}

// NewQueryTypes – QueryTypes(meta_of, params).
func NewQueryTypes(metaOf *MetaOf, params map[string][]string) *QueryTypes {
	if params == nil {
		params = map[string][]string{}
	}
	return &QueryTypes{MetaOf: metaOf, Params: params}
}

// qsrc – источник запроса (sources): колонки вложенного запроса или временной таблицы (cols не nil) или объект
// метаданных ("meta", вид, имя, виртуальная таблица | ТЧ; sub "" – None).
type qsrc struct {
	cols            Cols
	kind, name, sub string
}

var (
	reSemicolon = pyre.MustCompile(`;`, fI)
	reMetaRef   = pyre.MustCompile(`cfg:(\w+)Ref\.(\w+)`, 0)
)

// Columns – текст запроса (пакет) → {колонка в нижнем регистре: (имя колонки, типы)} результата – последнего
// запроса пакета без ПОМЕСТИТЬ.
func (q *QueryTypes) Columns(query string) Cols {
	temps := py.NewDict[string, Cols]()
	result := py.NewDict[string, Col]()
	for _, stmt := range splitTop(Clean(query), reSemicolon) {
		if reSelect.Search(stmt) == nil {
			continue
		}
		into := reInto.Search(Mask(stmt))
		cols := q.union(stmt, temps)
		if into != nil {
			temps.Set(py.Lower(into.Group(1)), cols)
		} else {
			result = cols
		}
	}
	return result
}

// BatchStmt – запрос пакета (batch): временная таблица ("" – None), уничтожение, колонки, разбор для примерных
// записей (nil – None), текст (Clean), тексты его строк по порядку.
type BatchStmt struct {
	Into    string
	Append  bool // ДОБАВИТЬ Into – к помещённой таблице
	Drop    bool
	Cols    Cols
	Shape   *Shape
	Text    string
	Strings []string
}

// Batch – пакет по запросам (для примерных записей результата, formcode); temps – временные таблицы прошлых запросов
// менеджера временных таблиц (дополняются; nil – новый словарь).
func (q *QueryTypes) Batch(query string, temps *py.Dict[string, Cols]) []BatchStmt {
	if temps == nil {
		temps = py.NewDict[string, Cols]()
	}
	out := []BatchStmt{}
	var strs []string
	pos := 0
	for _, stmt := range splitTop(CleanStrings(query, &strs), reSemicolon) {
		k := strings.Count(stmt, `"S"`)
		own := strs[min(pos, len(strs)):min(pos+k, len(strs))] // строки этого запроса – по порядку
		pos += k
		if reSelect.Search(stmt) == nil {
			if reDrop.Search(stmt) != nil {
				out = append(out, BatchStmt{Drop: true, Cols: py.NewDict[string, Col](), Text: stmt, Strings: own})
			}
			continue
		}
		into := reInto.Search(Mask(stmt))
		var add *pyre.Match
		if into == nil {
			add = reAdd.Search(Mask(stmt))
		}
		cols := q.union(stmt, temps)
		name := ""
		if into != nil {
			name = into.Group(1)
			temps.Set(py.Lower(name), cols)
		}
		if add != nil {
			name = add.Group(1)
			if !temps.Has(py.Lower(name)) {
				temps.Set(py.Lower(name), cols) // ДОБАВИТЬ – к помещённой таблице, колонки – её
			}
		}
		out = append(out, BatchStmt{Into: name, Append: add != nil, Cols: cols, Shape: ShapeOf(stmt, own, true),
			Text: stmt, Strings: own})
	}
	return out
}

// Union – запрос с ОБЪЕДИНИТЬ: имена колонок – по первой части, типы – всех частей.
func (q *QueryTypes) Union(stmt string, temps *py.Dict[string, Cols]) Cols {
	if temps == nil {
		temps = py.NewDict[string, Cols]()
	}
	return q.union(stmt, temps)
}

func (q *QueryTypes) union(stmt string, temps *py.Dict[string, Cols]) Cols {
	out := py.NewDict[string, Col]()
	i := 0
	for _, part := range splitTop(stmt, reUnionAll) {
		if py.Strip(part) == "" {
			continue
		}
		for j, c := range q.Select(part, temps) {
			if i == 0 {
				out.Set(py.Lower(c.Name), c)
				continue
			}
			if j >= out.Len() {
				continue
			}
			key := out.Keys()[j]
			prev, _ := out.Get(key)
			var types []string
			if prev.Types != nil && c.Types != nil {
				types = uniq(append(append([]string{}, prev.Types...), c.Types...))
			}
			out.Set(key, Col{prev.Name, types})
		}
		i++
	}
	return out
}

// uniq – list(dict.fromkeys(xs)): без повторов, порядок первого появления; результат не nil.
func uniq(xs []string) []string {
	out := make([]string, 0, len(xs))
	seen := make(map[string]bool, len(xs))
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

var (
	reSelHead = pyre.MustCompile(`^\s*(?:(?:РАЗРЕШЕННЫЕ|ALLOWED|РАЗЛИЧНЫЕ|DISTINCT)\s+|(?:ПЕРВЫЕ|TOP)\s+\d+\s+)*`, fI)
	reAggCol  = pyre.MustCompile(`\w+\s*\(\s*(?:(?:РАЗЛИЧНЫЕ|DISTINCT)\s+)?([\w.]+)\s*\)`, fI)
	reSrcAs   = pyre.MustCompile(`\s*(\([^()]*\)|[\w.]+(?:\s*\([^()]*\))?)\s+(?:КАК|AS)\s+(\w+)`, fI)
	reParTail = pyre.MustCompile(`\s*\(.*$`, pyre.S)
)

// Select – одна часть запроса → [(псевдоним, типы)] по порядку колонок.
func (q *QueryTypes) Select(part string, temps *py.Dict[string, Cols]) []Col {
	m := Mask(part)
	s := reSelect.Search(m)
	if s == nil {
		return nil
	}
	f := reIntoOrFrom.Search(m[s.End(0):])
	var body string
	if f != nil {
		body = part[s.End(0) : s.End(0)+f.Start(0)]
	} else {
		body = part[s.End(0):]
	}
	body = reSelHead.Sub("", body, 0)
	srcText := ""
	if f != nil {
		if fm := reFrom.Search(m[s.End(0):]); fm != nil {
			rest := part[s.End(0)+fm.End(0):]
			srcText = rest
			if end := reKwEndFrom.Search(Mask(rest)); end != nil {
				srcText = rest[:end.Start(0)]
			}
		}
	}
	sources := q.sources(srcText, temps)
	var out []Col
	for _, item := range splitTop(body, reComma) {
		item = py.Strip(item)
		if item == "" {
			continue
		}
		if base.Ext && item == "*" && sources.Len() == 1 && len(splitTop(srcText, reJoins)) == 1 {
			// У вложенного запроса или временной таблицы уже известны имена и типы колонок.
			if cols := sources.Values()[0].cols; cols.Len() > 0 && !cols.Has("*") {
				out = append(out, cols.Values()...)
				continue
			}
		}
		expr, alias, ok := colAlias(item)
		if !ok {
			// без псевдонима: поле – по последней части пути, агрегат поля – по полю (МАКСИМУМ(Т.Поле) – «Поле»)
			src := expr
			if agg := reAggCol.FullMatch(expr); agg != nil {
				src = agg.Group(1)
			}
			alias = py.Strip(lastSplit(src, "."))
		}
		out = append(out, Col{alias, q.expr(expr, sources, temps)})
	}
	return out
}

// sources – ИЗ ... → {псевдоним в нижнем регистре: источник}: источники между запятыми и словами соединения верхнего
// уровня, «Источник КАК Псевдоним [ПО ...]».
func (q *QueryTypes) sources(text string, temps *py.Dict[string, Cols]) *py.Dict[string, qsrc] {
	out := py.NewDict[string, qsrc]()
	for _, chunk := range splitTop(text, reJoins) {
		x := reSrcAs.Match(Mask(chunk))
		if x == nil {
			continue
		}
		src := py.Strip(chunk[x.Start(1):x.End(1)])
		alias := py.Lower(x.Group(2))
		if strings.HasPrefix(src, "(") {
			inner := src[1 : len(src)-1]
			out.Set(alias, qsrc{cols: q.union(inner, temps)})
			continue
		}
		name := reParTail.Sub("", src, 0)
		if t, ok := temps.Get(py.Lower(name)); ok {
			out.Set(alias, qsrc{cols: t})
			continue
		}
		bits := strings.Split(name, ".")
		low := py.Lower(bits[0])
		kind := srcKinds[low]
		if kind == "" {
			kind = querySrcKinds[low]
		}
		if kind != "" && len(bits) >= 2 {
			sub := ""
			if len(bits) > 2 {
				sub = bits[2]
			}
			out.Set(alias, qsrc{kind: kind, name: bits[1], sub: sub})
		} else if len(bits) == 1 && constantsTable[low] {
			out.Set(alias, qsrc{kind: "Constants"})
		}
	}
	return out
}

// fnType – _FN_TYPE: функция языка запросов (нижний регистр) → тип результата.
var fnType = func() map[string]string {
	out := map[string]string{}
	for t, fs := range map[string][]string{
		"xs:string": {"ПОДСТРОКА", "SUBSTRING", "ПРЕДСТАВЛЕНИЕ", "PRESENTATION", "ПРЕДСТАВЛЕНИЕССЫЛКИ",
			"REFPRESENTATION", "СОКРЛП", "TRIMALL", "СОКРЛ", "TRIML", "СОКРП", "TRIMR", "ВРЕГ", "UPPER",
			"НРЕГ", "LOWER", "ЛЕВ", "LEFT", "ПРАВ", "RIGHT", "СТРЗАМЕНИТЬ", "STRREPLACE", "СТРОКА", "STRING"},
		"xs:decimal": {"ГОД", "YEAR", "КВАРТАЛ", "QUARTER", "МЕСЯЦ", "MONTH", "ДЕНЬГОДА", "DAYOFYEAR", "ДЕНЬ",
			"DAY", "НЕДЕЛЯ", "WEEK", "ДЕНЬНЕДЕЛИ", "WEEKDAY", "ЧАС", "HOUR", "МИНУТА", "MINUTE",
			"СЕКУНДА", "SECOND", "РАЗНОСТЬДАТ", "DATEDIFF", "ЦЕЛ", "INT", "ОКР", "ROUND",
			"ДЛИНАСТРОКИ", "STRINGLENGTH", "СТРНАЙТИ", "STRFIND"},
		"xs:dateTime": {"НАЧАЛОПЕРИОДА", "BEGINOFPERIOD", "КОНЕЦПЕРИОДА", "ENDOFPERIOD", "ДОБАВИТЬКДАТЕ",
			"DATEADD"},
	} {
		for _, f := range fs {
			out[py.Lower(f)] = t
		}
	}
	return out
}()

// kw – _kw: ключевые слова как отдельные слова – не часть пути (Т.Ссылка, Период.Конец).
func kw(words string) string { return `(?<![\w.])(?:` + words + `)(?![\w.])` }

var (
	reXNull     = pyre.MustCompile(`NULL|НЕОПРЕДЕЛЕНО|UNDEFINED`, fI)
	reXBool     = pyre.MustCompile(`ИСТИНА|ЛОЖЬ|TRUE|FALSE`, fI)
	reXParam    = pyre.MustCompile(`&\w+`, 0)
	reXPath     = pyre.MustCompile(`\w+(?:\.\w+)*`, 0)
	reXCase     = pyre.MustCompile(`(?:ВЫБОР|CASE)\b`, fI)
	reXCaseIn   = pyre.MustCompile(kw("ВЫБОР|CASE"), fI)
	reXBoolOps  = pyre.MustCompile(`<>|<=|>=|[<>=]|`+kw("И|ИЛИ|НЕ|AND|OR|NOT|В|IN|ПОДОБНО|LIKE|МЕЖДУ|BETWEEN|ЕСТЬ|IS|ССЫЛКА|REFS"), fI)
	reXPlus     = pyre.MustCompile(`(?<=[\w)\s"])\s*[-+]`, fI)
	reXFn       = pyre.MustCompile(`(\w+)\s*\((.*)\)`, fI)
	reXFnMask   = pyre.MustCompile(`\w+\s*\([^()]*\)`, 0)
	reXValue    = pyre.MustCompile(`\s*(\w+)\.(\w+)\.\w+\s*`, 0)
	reXAs       = pyre.MustCompile(kw("КАК|AS"), fI)
	reXDistinct = pyre.MustCompile(`^\s*(?:РАЗЛИЧНЫЕ|DISTINCT)\s+`, fI)
	reXCaseKw   = pyre.MustCompile(kw("ВЫБОР|CASE|КОНЕЦ|END|КОГДА|WHEN|ТОГДА|THEN|ИНАЧЕ|ELSE"), fI)
)

var castTypes = map[string]string{"строка": "xs:string", "string": "xs:string", "число": "xs:decimal",
	"number": "xs:decimal", "дата": "xs:dateTime", "date": "xs:dateTime", "булево": "xs:boolean",
	"boolean": "xs:boolean"}

// expr – типы выражения колонки или nil – не разобрано.
func (q *QueryTypes) expr(e string, sources *py.Dict[string, qsrc], temps *py.Dict[string, Cols]) []string {
	e = py.Strip(e)
	m := Mask(e)
	if strings.HasPrefix(e, "(") && strings.HasSuffix(py.RStrip(m), ")") && strings.Count(m, "(") == 1 {
		return q.expr(e[1:len(e)-1], sources, temps) // выражение в скобках
	}
	if reXNull.FullMatch(e) != nil {
		return []string{}
	}
	if reXBool.FullMatch(e) != nil {
		return []string{"xs:boolean"}
	}
	if reNum.FullMatch(e) != nil {
		return []string{"xs:decimal"}
	}
	if e == `"S"` {
		return []string{"xs:string"}
	}
	if reXParam.FullMatch(e) != nil {
		return q.Params[py.Lower(e[1:])]
	}
	if reXPath.FullMatch(e) != nil {
		if r := firstRune(e); !py.IsDigitChar(r) {
			return q.path(strings.Split(e, "."), sources)
		}
	}
	if reXCase.Match(e) != nil {
		return q.caseOf(e, m, sources, temps)
	}
	if reXCaseIn.Search(m) != nil {
		return nil // ВЫБОР внутри выражения – не разбираем
	}
	if reXBoolOps.Search(m) != nil {
		return []string{"xs:boolean"} // сравнение, логика
	}
	if ops := xOps(m); len(ops) > 0 { // арифметика: * и / – число, + и - – по операндам
		for _, o := range ops {
			if o == "*" || o == "/" {
				return []string{"xs:decimal"}
			}
		}
		allStr, allNum := true, true
		for _, a := range splitTop(e, reXPlus) {
			if py.Strip(a) == "" {
				continue
			}
			g := q.expr(a, sources, temps)
			allStr = allStr && len(g) == 1 && g[0] == "xs:string"
			allNum = allNum && len(g) == 1 && g[0] == "xs:decimal"
		}
		if allStr {
			return []string{"xs:string"}
		}
		if allNum {
			return []string{"xs:decimal"}
		}
		return nil
	}
	if strings.HasPrefix(e, "-") {
		return q.expr(e[1:], sources, temps)
	}
	fn := reXFn.FullMatch(e)
	if fn == nil || reXFnMask.FullMatch(m) == nil {
		return nil
	}
	name, args := py.Lower(fn.Group(1)), fn.Group(2)
	if t, ok := fnType[name]; ok {
		return []string{t}
	}
	switch name {
	case "значение", "value":
		x := reXValue.FullMatch(args)
		if x == nil {
			return nil
		}
		if kind := srcKinds[py.Lower(x.Group(1))]; RefKinds[kind] {
			return []string{refType(kind, x.Group(2))}
		}
		return nil
	case "датавремя", "datetime":
		return []string{"xs:dateTime"}
	case "естьnull", "isnull":
		var rs [][]string
		for _, a := range splitTop(args, reComma) {
			rs = append(rs, q.expr(a, sources, temps))
		}
		return merge(rs)
	case "выразить", "cast":
		parts := splitTop(args, reXAs)
		t := strings.Split(reParTail.Sub("", py.Strip(parts[len(parts)-1]), 0), ".")
		if kind := srcKinds[py.Lower(t[0])]; RefKinds[kind] && len(t) == 2 {
			return []string{refType(kind, t[1])}
		}
		if len(parts) > 1 {
			if x, ok := castTypes[py.Lower(t[0])]; ok {
				return []string{x}
			}
		}
		return nil
	case "количество", "count", "среднее", "avg", "сумма", "sum":
		return []string{"xs:decimal"} // СУММА – только чисел: число, даже когда тип слагаемого не выведен
	case "максимум", "max", "минимум", "min":
		return q.expr(reXDistinct.Sub("", args, 0), sources, temps)
	}
	return nil
}

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

// caseOf – case: ВЫБОР ... КОНЕЦ (m – маска e) → типы ветвей ТОГДА и ИНАЧЕ (вложенные ВЫБОР – в ветвях); после КОНЕЦ
// ещё выражение – nil.
func (q *QueryTypes) caseOf(e, m string, sources *py.Dict[string, qsrc], temps *py.Dict[string, Cols]) []string {
	depth := 0
	var marks []*pyre.Match
	done := false
	for _, x := range reXCaseKw.FindIter(m) {
		w := py.Lower(x.Group(0))
		if w == "выбор" || w == "case" {
			depth++
		} else if w == "конец" || w == "end" {
			depth--
			if depth == 0 {
				if py.Strip(m[x.End(0):]) != "" {
					return nil
				}
				marks = append(marks, x)
				done = true
				break
			}
		} else if depth == 1 {
			marks = append(marks, x)
		}
	}
	if !done {
		return nil
	}
	var rs [][]string
	for i := 0; i+1 < len(marks); i++ {
		a, b := marks[i], marks[i+1]
		if w := py.Lower(a.Group(0)); w == "тогда" || w == "then" || w == "иначе" || w == "else" {
			rs = append(rs, q.expr(sl(e, a.End(0), b.Start(0)), sources, temps))
		}
	}
	if len(rs) == 0 {
		return nil
	}
	return merge(rs)
}

// merge – типы нескольких выражений (ветви ВЫБОР, аргументы ЕСТЬNULL): неразобранное – всё неизвестно.
func merge(results [][]string) []string {
	var all []string
	for _, r := range results {
		if r == nil {
			return nil
		}
		all = append(all, r...)
	}
	return uniq(all)
}

// path – Источник.Колонка[.Реквизит...] (или Колонка... при одном источнике) → типы.
func (q *QueryTypes) path(parts []string, sources *py.Dict[string, qsrc]) []string {
	var src qsrc
	var rest []string
	if s, ok := sources.Get(py.Lower(parts[0])); ok && len(parts) > 1 {
		src, rest = s, parts[1:]
	} else if sources.Len() == 1 {
		src, rest = sources.Values()[0], parts
	} else {
		return nil
	}
	types := q.column(src, rest[0])
	for _, attr := range rest[1:] {
		if len(types) != 1 {
			return nil
		}
		types = q.AttrOf(types[0], attr)
	}
	return types
}

// column – типы колонки источника: вложенный запрос / временная таблица – по колонкам, объект метаданных – реквизит,
// измерение, ресурс (у виртуальной таблицы – с суффиксом), табличная часть, стандартные поля.
func (q *QueryTypes) column(src qsrc, col string) []string {
	key := py.Lower(col)
	if src.cols != nil {
		c, _ := src.cols.Get(key)
		return c.Types
	}
	kind, name, sub := src.kind, src.name, src.sub
	if kind == "Constant" || kind == "Constants" {
		// таблица константы – поле «Значение», таблица констант – поле на каждую константу: типы – по типу
		// константы в метаданных (meta_reader: constant_types)
		var ct func(string) []string
		if q.MetaOf != nil {
			ct = q.MetaOf.ConstantTypes
		}
		cnst := ""
		if kind == "Constant" && (key == "значение" || key == "value") {
			cnst = name
		} else if kind == "Constants" {
			cnst = col
		}
		if ct == nil || cnst == "" {
			return nil
		}
		if got := ct(cnst); len(got) > 0 {
			return append([]string{}, got...)
		}
		return nil
	}
	var m *meta.Meta
	if q.MetaOf != nil && q.MetaOf.Of != nil {
		m = q.MetaOf.Of(kind, name)
	}
	if m == nil {
		return nil
	}
	attrs := map[string]*meta.Attr{}
	for n, a := range m.Attrs.All() {
		attrs[py.Lower(n)] = a
	}
	if sub != "" {
		ls := py.Lower(sub)
		var ts *meta.TS
		for n, v := range m.TS.All() {
			if py.Lower(n) == ls {
				ts = v
				break
			}
		}
		if ts != nil {
			if key == "ссылка" || key == "ref" {
				if RefKinds[kind] {
					return []string{refType(kind, name)}
				}
				return nil
			}
			var c *meta.Attr
			for n, a := range ts.Cols.All() {
				if py.Lower(n) == key {
					c = a
					break
				}
			}
			if c != nil && len(c.Types) > 0 {
				return append([]string{}, c.Types...)
			}
			if key == "номерстроки" || key == "linenumber" {
				return []string{"xs:decimal"}
			}
			return nil
		}
	}
	if a, ok := attrs[key]; ok {
		if len(a.Types) > 0 {
			return append([]string{}, a.Types...)
		}
		return nil
	}
	if sub != "" {
		if sfx, ok := virtual[py.Lower(sub)]; ok {
			for _, suffix := range sfx {
				ls := py.Lower(suffix)
				if suffix != "" && strings.HasSuffix(key, ls) {
					if _, ok := attrs[key[:len(key)-len(ls)]]; ok {
						return []string{"xs:decimal"}
					}
				}
			}
			if strings.HasPrefix(key, "период") || strings.HasPrefix(key, "period") {
				return []string{"xs:dateTime"}
			}
		}
	}
	std := stdCols[key]
	if std == "ref" {
		if RefKinds[kind] {
			return []string{refType(kind, name)}
		}
		return nil
	}
	if std != "" {
		return []string{std}
	}
	return nil
}

// AttrOf – attr_of: реквизит объекта по типу ссылки (cfg:CatalogRef.X) → типы.
func (q *QueryTypes) AttrOf(ref, attr string) []string {
	m := reMetaRef.FullMatch(ref)
	if m == nil || !RefKinds[m.Group(1)] || m.Group(1) == "Enum" {
		return nil
	}
	return q.column(qsrc{kind: m.Group(1), name: m.Group(2)}, attr)
}

// xOps – re.findall(r'(?<=[\w)\s"])\s*([-+*/])', m) разбором: знаки арифметики после имени, «)», кавычки или пробела
// (регулярка с просмотром назад на каждой позиции – самое долгое место типов колонок).
func xOps(m string) []string {
	var out []string
	for p := 0; p < len(m); {
		_, n := utf8.DecodeRuneInString(m[p:])
		if p > 0 {
			if prev, _ := utf8.DecodeLastRuneInString(m[:p]); py.IsWord(prev) || prev == ')' || prev == '"' ||
				py.IsSpace(prev) {
				j := p
				for j < len(m) {
					r, w := utf8.DecodeRuneInString(m[j:])
					if !py.IsSpace(r) {
						break
					}
					j += w
				}
				if j < len(m) && strings.IndexByte("-+*/", m[j]) >= 0 {
					out = append(out, m[j:j+1])
					p = j + 1
					continue
				}
				if j > p {
					p = j // внутри пробелов знака нет – с конца пробелов
					continue
				}
			}
		}
		p += n
	}
	return out
}
