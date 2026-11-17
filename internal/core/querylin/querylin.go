// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/querylin.py
// Package querylin – родословная колонок запроса по тексту (разбор dcs.Select, без исполнения): колонка итогового
// запроса пакета → её выражение → таблицы конфигурации через временные таблицы (ПОМЕСТИТЬ), вложенные запросы и
// объединение; таблицы, из которых строки запроса, и отбор «Поле = значение»; выражение текстом и словами аналитика.
// Нужна инструментам: объяснению ячейки листа СКД (forms), схеме отчёта 1Yes.Flow (viz), сервису и rt (provenance).
package querylin

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// RU – вид метаданных → русское имя в таблице запроса.
var RU = map[string]string{"InformationRegister": "РегистрСведений", "AccumulationRegister": "РегистрНакопления",
	"AccountingRegister": "РегистрБухгалтерии", "CalculationRegister": "РегистрРасчета", "Document": "Документ",
	"Catalog": "Справочник", "ChartOfCharacteristicTypes": "ПланВидовХарактеристик", "ChartOfAccounts": "ПланСчетов",
	"ChartOfCalculationTypes": "ПланВидовРасчета", "Enum": "Перечисление", "BusinessProcess": "БизнесПроцесс",
	"Task": "Задача", "ExchangePlan": "ПланОбмена", "Constant": "Константа"}

// AGG – агрегатная функция (и по-английски) → русское имя.
var AGG = map[string]string{"сумма": "сумма", "sum": "сумма", "количество": "количество", "count": "количество",
	"максимум": "максимум", "max": "максимум", "минимум": "минимум", "min": "минимум", "среднее": "среднее",
	"avg": "среднее"}

// DEPTH – временных таблиц и вложенных запросов на пути к таблице конфигурации – не больше.
const DEPTH = 8

// ru – RU.get(k, k).
func ru(k string) string {
	if v, ok := RU[k]; ok {
		return v
	}
	return k
}

// ---------- выражение запроса текстом ----------

// pyStr – str(x) Python у части узла, которая не кортеж.
func pyStr(x base.Value) string {
	switch y := x.(type) {
	case nil:
		return "None"
	case string:
		return y
	case bool, int64, float64:
		return py.Str(y)
	}
	return "?"
}

// strs – части пути (кортеж строк) → []string.
func strs(x base.Value) []string {
	t, _ := x.(base.Tuple)
	out := make([]string, len(t))
	for i, s := range t {
		out[i], _ = s.(string)
	}
	return out
}

func node(x base.Value) (base.Tuple, bool) {
	t, ok := x.(base.Tuple)
	return t, ok && len(t) > 0
}

// Name – подпись пути («Т.Поле» → «Поле»); nil – путь как есть.
type Name func(path []string) string

// Text – text: выражение разбора dcs.Select → текст языка запросов; name – подпись пути (nil – путь через точку).
func Text(e base.Value, name Name) string {
	n, ok := e.(base.Tuple)
	if !ok {
		return pyStr(e)
	}
	if len(n) == 0 {
		return "…"
	}
	t := func(x base.Value) string { return Text(x, name) }
	k, _ := n[0].(string)
	switch k {
	case "lit":
		v := n[1]
		if vt, ok := v.(base.Tuple); ok {
			if len(vt) > 0 && vt[0] == "value" {
				s, _ := vt[1].(string)
				parts := strings.Split(s, ".")
				return "«" + source.Humanize(parts[len(parts)-1]) + "»"
			}
			if len(vt) > 0 && vt[0] == "type" {
				return pyStr(vt[1])
			}
			if len(vt) == 0 {
				py.Throw("IndexError", "tuple index out of range")
			}
			return pyStr(vt[len(vt)-1])
		}
		if s, ok := v.(string); ok {
			return `"` + s + `"`
		}
		switch v {
		case true:
			return "ИСТИНА"
		case false:
			return "ЛОЖЬ"
		}
		return pyStr(v)
	case "par":
		return "&" + pyStr(n[1])
	case "path":
		if name != nil {
			return name(strs(n[1]))
		}
		return strings.Join(strs(n[1]), ".")
	case "neg":
		return "-" + t(n[1])
	case "op", "cmp":
		return t(n[2]) + " " + sign(n[1]) + " " + t(n[3])
	case "and", "or":
		w := "И"
		if k == "or" {
			w = "ИЛИ"
		}
		return t(n[1]) + " " + w + " " + t(n[2])
	case "not":
		return "НЕ " + t(n[1])
	case "in", "inh":
		items := "…"
		if l, ok := n[2].(base.Tuple); ok {
			parts := make([]string, len(l))
			for i, x := range l {
				parts[i] = t(x)
			}
			items = strings.Join(parts, ", ")
		}
		neg, hier := "", ""
		if truthy(n[3]) {
			neg = "НЕ "
		}
		if k == "inh" {
			hier = " ИЕРАРХИИ"
		}
		return t(n[1]) + " " + neg + "В" + hier + " (" + items + ")"
	case "isnull":
		neg := ""
		if truthy(n[2]) {
			neg = "НЕ "
		}
		return t(n[1]) + " ЕСТЬ " + neg + "NULL"
	case "case":
		var whens []string
		arms, _ := n[2].(base.Tuple)
		for _, a := range arms {
			cv := a.(base.Tuple)
			whens = append(whens, "КОГДА "+t(cv[0])+" ТОГДА "+t(cv[1]))
		}
		subj, other := "", ""
		if truthy(n[1]) {
			subj = t(n[1]) + " "
		}
		if n[3] != nil {
			other = " ИНАЧЕ " + t(n[3])
		}
		return "ВЫБОР " + subj + strings.Join(whens, " ") + other + " КОНЕЦ"
	case "fn":
		args, _ := n[2].(base.Tuple)
		parts := make([]string, len(args))
		for i, a := range args {
			if u, ok := node(a); ok && u[0] == "unit" {
				parts[i] = pyStr(u[1])
			} else {
				parts[i] = t(a)
			}
		}
		return pyStr(n[1]) + "(" + strings.Join(parts, ", ") + ")"
	case "agg":
		d, arg := "", "*"
		if truthy(n[2]) {
			d = "РАЗЛИЧНЫЕ "
		}
		if n[3] != nil {
			arg = t(n[3])
		}
		return py.Upper(pyStr(n[1])) + "(" + d + arg + ")"
	case "cast":
		return "ВЫРАЗИТЬ(" + t(n[1]) + ")"
	case "attr":
		return t(n[1]) + "." + strings.Join(strs(n[2]), ".")
	case "refs":
		return t(n[1]) + " ССЫЛКА " + pyStr(n[2])
	case "between":
		return t(n[1]) + " МЕЖДУ " + t(n[2]) + " И " + t(n[3])
	case "like":
		return t(n[1]) + " ПОДОБНО " + t(n[2])
	}
	return "…"
}

// sign – знак операции: минус – «−» (U+2212).
func sign(x base.Value) string {
	s := pyStr(x)
	if s == "-" {
		return "−"
	}
	return s
}

// truthy – bool(x) Python у части узла (флаг, кортеж, строка).
func truthy(x base.Value) bool {
	switch y := x.(type) {
	case nil:
		return false
	case bool:
		return y
	case string:
		return y != ""
	case base.Tuple:
		return len(y) > 0
	case float64:
		return y != 0
	case int64:
		return y != 0
	}
	return true
}

// Words – words: выражение колонки словами аналитика: агрегат – «сумма (...)», ЕСТЬNULL(x, 0) – x, путь – подпись поля.
func Words(e base.Value, name Name) string {
	n, ok := e.(base.Tuple)
	if !ok {
		return pyStr(e)
	}
	if len(n) == 0 {
		return Text(e, name)
	}
	switch n[0] {
	case "agg":
		if a, ok := AGG[py.Lower(pyStr(n[1]))]; ok && n[3] != nil {
			inner := Words(n[3], name)
			if !strings.HasPrefix(inner, "(") {
				inner = "(" + inner + ")"
			}
			return a + " " + inner
		}
	case "fn":
		if l := py.Lower(pyStr(n[1])); l == "естьnull" || l == "isnull" {
			if args, _ := n[2].(base.Tuple); len(args) > 0 {
				return Words(args[0], name)
			}
		}
	case "op":
		return "(" + Words(n[2], name) + " " + sign(n[1]) + " " + Words(n[3], name) + ")"
	case "path":
		return name(strs(n[1]))
	}
	return Text(e, name)
}

// Walk – _walk: узлы вида kind в выражении («path» – пути полей «Т.Поле», «par» – параметры) по порядку: путь –
// []string, параметр – string.
func Walk(e base.Value, kind string) []any {
	var out []any
	walk(e, kind, &out)
	return out
}

func walk(e base.Value, kind string, out *[]any) {
	var items []base.Value
	switch x := e.(type) {
	case base.Tuple:
		if len(x) > 0 && x[0] == kind {
			if kind == "path" {
				*out = append(*out, strs(x[1]))
			} else {
				*out = append(*out, x[1])
			}
			return
		}
		items = x
	case base.QCols:
		for _, c := range x {
			items = append(items, c)
		}
	default:
		return
	}
	for _, x := range items {
		switch x.(type) {
		case base.Tuple, base.QCols:
			walk(x, kind, out)
		}
	}
}

// Paths – dict.fromkeys(_walk(e, "path", [])): пути полей без повторов, по порядку.
func Paths(e base.Value) [][]string {
	var out [][]string
	seen := map[string]bool{}
	for _, p := range Walk(e, "path") {
		ps := p.([]string)
		k := strings.Join(ps, "\x00")
		if !seen[k] {
			seen[k] = true
			out = append(out, ps)
		}
	}
	return out
}

// Params – _walk(e, "par", []): параметры по порядку (с повторами).
func Params(e base.Value) []string {
	var out []string
	for _, p := range Walk(e, "par") {
		out = append(out, pyStr(p))
	}
	return out
}

// Eq – отбор «Т.Поле = значение»: путь поля и значение словами.
type Eq struct {
	Path  []string
	Value string
}

// cmps – _cmps: условие ГДЕ → «Т.Поле = значение» верхнего уровня, связанные через И.
func cmps(e base.Value) []Eq {
	n, ok := node(e)
	if !ok {
		return nil
	}
	if n[0] == "and" {
		return append(cmps(n[1]), cmps(n[2])...)
	}
	if n[0] == "cmp" && n[1] == "=" {
		a, b := n[2], n[3]
		if bt, ok := node(b); ok && bt[0] == "path" {
			if at, ok := node(a); ok && at[0] == "lit" {
				a, b = b, a
			}
		}
		at, okA := node(a)
		bt, okB := node(b)
		if okA && at[0] == "path" && okB && bt[0] == "lit" {
			return []Eq{{strs(at[1]), Text(b, nil)}}
		}
	}
	return nil
}

// ---------- родословная колонки ----------

// Lineage – пакет запроса набора данных → колонки итогового запроса до таблиц конфигурации: временные таблицы
// (ПОМЕСТИТЬ) – по их запросам, вложенный запрос – по нему; не разобранный запрос – колонка неизвестна (Fail).
type Lineage struct {
	Temps *py.Dict[string, *base.QQuery] // временная таблица в нижнем регистре → её запрос (nil – не разобран)
	Final *base.QQuery
	Fail  string // "" – None
	Names map[string]string
	Query string
}

var reInto = pyre.MustCompile(`(?i)\b(?:ПОМЕСТИТЬ|INTO)\s+([\wЁё]+)`, 0)

// New – Lineage(query).
func New(query string) *Lineage {
	l := &Lineage{Temps: py.NewDict[string, *base.QQuery](), Names: map[string]string{}, Query: query}
	for _, st := range dcs.Statements(query) {
		if st.Drop {
			continue
		}
		sel := dcs.Select(st.Text, st.Strings)
		into := ""
		if sel != nil {
			into = sel.Into
			if into == "" {
				for _, p := range sel.Parts {
					if p.Into != "" {
						into = p.Into
						break
					}
				}
			}
		} else {
			if m := reInto.Search(st.Text); m != nil {
				into = m.Group(1)
			}
			l.Fail = "запрос не разобран"
			if f, ok := dcs.SelectFailure(st.Text, st.Strings); ok && f != "" {
				l.Fail = f
			}
		}
		if into != "" {
			l.Temps.Set(py.Lower(into), sel)
			l.Names[py.Lower(into)] = into
		} else {
			l.Final = sel
		}
	}
	return l
}

// PartCol – колонка в части объединения: часть и выражение (nil – колонки в части нет).
type PartCol struct {
	Part *base.QPart
	Expr base.Tuple
}

// Cols – _cols: колонка name во всех частях объединения – имена колонок по первой части, в остальных – по месту.
func Cols(sel *base.QQuery, name string) []PartCol {
	if sel == nil || len(sel.Parts) == 0 {
		return nil
	}
	first := sel.Parts[0].Cols
	idx := -1
	for i, col := range first {
		if col[0] != "col" {
			continue
		}
		alias, _ := col[1].(string)
		if alias == "" {
			if e, ok := node(col[2]); ok && e[0] == "path" {
				p := strs(e[1])
				alias = p[len(p)-1]
			}
		}
		if alias != "" && py.Lower(alias) == py.Lower(name) {
			idx = i
			break
		}
	}
	var out []PartCol
	for _, part := range sel.Parts {
		var col base.Tuple
		if idx >= 0 && idx < len(part.Cols) {
			col = part.Cols[idx]
		}
		// «ВЫБРАТЬ Т.*» (колонка источника под своим именем) у Python не срабатывает: «part is first» сравнивает часть
		// со списком колонок первой части – всегда ложь (PYBUGS querylin._cols); Go повторяет
		pc := PartCol{Part: part}
		if col != nil && col[0] == "col" {
			pc.Expr, _ = col[2].(base.Tuple)
		}
		out = append(out, pc)
	}
	return out
}

// Source – таблица конфигурации, из которой колонка: «Вид.Имя[.Подтаблица]», вид, имя, подтаблица ("" – None), поля
// (пути), временные таблицы и вложенные запросы на пути, условие ГДЕ её части (nil – нет).
type Source struct {
	Table, Kind, Name, Sub string
	Fields                 [][]string
	Via                    []string
	Where                  *string
}

// Column – колонка запроса: выражение первой части (nil – None), выражения всех частей, таблицы, параметры, почему
// неизвестно.
type Column struct {
	Expr    base.Tuple
	Exprs   []base.Tuple
	Sources []*Source
	Params  []string
	Unknown []string
}

// Column – column: колонка name запроса sel (nil – итогового).
func (l *Lineage) Column(name string, sel *base.QQuery) *Column {
	return l.column(name, sel, nil, 0)
}

func (l *Lineage) column(name string, sel *base.QQuery, via []string, depth int) *Column {
	if sel == nil {
		sel = l.Final
	}
	out := &Column{Exprs: []base.Tuple{}, Sources: []*Source{}, Params: []string{}, Unknown: []string{}}
	if sel == nil {
		f := l.Fail
		if f == "" {
			f = "итоговый запрос не найден"
		}
		out.Unknown = append(out.Unknown, f)
		return out
	}
	cols := Cols(sel, name)
	if !slices.ContainsFunc(cols, func(c PartCol) bool { return c.Expr != nil }) {
		out.Unknown = append(out.Unknown, "колонки «"+name+"» в запросе нет")
		return out
	}
	for _, c := range cols {
		if c.Expr == nil {
			continue
		}
		out.Exprs = append(out.Exprs, c.Expr)
		l.trace(c.Part, c.Expr, via, depth, out)
	}
	out.Expr = out.Exprs[0]
	return out
}

// Table – источник для подписи поля: вид и имя объекта метаданных.
type Table struct{ Kind, Name string }

// FieldTitle – field_title(источник, путь): подпись поля таблицы конфигурации.
type FieldTitle func(t Table, path []string) string

// Words – words: выражение колонки name словами до полей таблиц конфигурации: колонка временной таблицы или вложенного
// запроса – её выражением (у объединения – первой части), поле таблицы – fieldTitle; ok = false – None.
func (l *Lineage) Words(name string, fieldTitle FieldTitle, sel *base.QQuery) (string, bool) {
	return l.words(name, fieldTitle, sel, 0)
}

func aliases(froms []*base.QSrc) map[string]*base.QSrc {
	out := map[string]*base.QSrc{}
	for _, f := range froms {
		if f.Alias != "" {
			out[py.Lower(f.Alias)] = f
		}
	}
	return out
}

func (l *Lineage) inner(src *base.QSrc) *base.QQuery {
	if src.Kind == "temp" {
		q, _ := l.Temps.Get(src.Name)
		return q
	}
	return src.Query
}

func (l *Lineage) words(name string, fieldTitle FieldTitle, sel *base.QQuery, depth int) (string, bool) {
	if sel == nil {
		sel = l.Final
	}
	cols := Cols(sel, name)
	if len(cols) == 0 || cols[0].Expr == nil {
		return "", false
	}
	part, e := cols[0].Part, cols[0].Expr
	froms := base.QFlat(part.From)
	alias := aliases(froms)
	nm := func(path []string) string {
		var src *base.QSrc
		rest := path
		if len(path) >= 2 {
			src, rest = alias[py.Lower(path[0])], path[1:]
		} else if len(froms) == 1 {
			src = froms[0]
		}
		if src != nil && src.Kind == "meta" {
			return fieldTitle(Table{src.Meta.Kind, src.Meta.Name}, slices.Clone(rest))
		}
		if src != nil && (src.Kind == "temp" || src.Kind == "sub") && depth < DEPTH && len(rest) > 0 {
			if inner := l.inner(src); inner != nil {
				if got, ok := l.words(rest[0], fieldTitle, inner, depth+1); ok && got != "" {
					return got
				}
			}
		}
		return "«" + source.Humanize(path[len(path)-1]) + "»"
	}
	return Words(e, nm), true
}

// Row – таблица конфигурации, из которой строки запроса: вид, имя, подтаблица ("" – None), временные таблицы и
// вложенные запросы на пути, отбор «Поле = Значение» в ГДЕ её части.
type Row struct {
	Kind, Name, Sub string
	Via             []string
	Eq              []Eq
}

// Rows – rows: таблицы конфигурации, из которых строки запроса sel (nil – итогового), через временные таблицы и
// вложенные запросы.
func (l *Lineage) Rows(sel *base.QQuery) []Row {
	return l.rows(sel, nil, 0)
}

func (l *Lineage) rows(sel *base.QQuery, via []string, depth int) []Row {
	if sel == nil {
		sel = l.Final
	}
	out := []Row{}
	if sel == nil {
		return out
	}
	has := func(k, n, sub string) bool {
		return slices.ContainsFunc(out, func(r Row) bool { return r.Kind == k && r.Name == n && r.Sub == sub })
	}
	for _, part := range sel.Parts {
		froms := base.QFlat(part.From)
		alias := aliases(froms)
		eq := map[*base.QSrc][]Eq{}
		for _, c := range cmps(part.Where) {
			var src *base.QSrc
			p := c.Path
			if len(p) >= 2 {
				src, p = alias[py.Lower(p[0])], p[1:]
			} else if len(froms) == 1 {
				src = froms[0]
			}
			if src != nil && src.Kind == "meta" {
				eq[src] = append(eq[src], Eq{slices.Clone(p), c.Value})
			}
		}
		for _, f := range froms {
			switch {
			case f.Kind == "meta":
				k, n, sub := f.Meta.Kind, f.Meta.Name, f.Meta.Sub
				if !has(k, n, sub) {
					e := eq[f]
					if e == nil {
						e = []Eq{}
					}
					out = append(out, Row{k, n, sub, append([]string{}, via...), e})
				}
			case (f.Kind == "temp" || f.Kind == "sub") && depth < DEPTH:
				inner := l.inner(f)
				if inner == nil {
					continue
				}
				for _, r := range l.rows(inner, append(slices.Clone(via), nameOr(f)), depth+1) {
					if !has(r.Kind, r.Name, r.Sub) {
						out = append(out, r)
					}
				}
			}
		}
	}
	return out
}

// nameOr – f.get("name") or "вложенный запрос".
func nameOr(f *base.QSrc) string {
	if f.Name != "" {
		return f.Name
	}
	return "вложенный запрос"
}

func (l *Lineage) trace(part *base.QPart, e base.Tuple, via []string, depth int, out *Column) {
	froms := base.QFlat(part.From)
	alias := aliases(froms)
	for _, path := range Paths(e) {
		var src *base.QSrc
		rest := path
		if a, ok := alias[py.Lower(path[0])]; len(path) >= 2 && ok {
			src, rest = a, path[1:]
		} else if len(froms) == 1 {
			src = froms[0]
		}
		if src == nil {
			out.Unknown = append(out.Unknown, "источник «"+strings.Join(path, ".")+"» не найден")
			continue
		}
		switch kind := src.Kind; {
		case kind == "meta":
			k, n, sub := src.Meta.Kind, src.Meta.Name, src.Meta.Sub
			table := ru(k) + "." + n
			if sub != "" {
				table += "." + sub
			}
			var hit *Source
			for _, s := range out.Sources {
				if s.Table == table {
					hit = s
					break
				}
			}
			if hit == nil {
				hit = &Source{Table: table, Kind: k, Name: n, Sub: sub, Fields: [][]string{}, Via: append([]string{}, via...)}
				if part.Where != nil {
					w := Text(part.Where, nil)
					hit.Where = &w
				}
				out.Sources = append(out.Sources, hit)
			}
			if !slices.ContainsFunc(hit.Fields, func(f []string) bool { return slices.Equal(f, rest) }) {
				hit.Fields = append(hit.Fields, slices.Clone(rest))
			}
		case (kind == "temp" || kind == "sub") && depth < DEPTH:
			tname := src.Name
			inner := l.inner(src)
			if inner == nil {
				orig := l.Names[tname]
				if orig == "" {
					orig = tname
					if tname != "" {
						re := pyre.MustCompile(`(?i)(?<![\wЁё])`+pyre.Escape(tname)+`(?![\wЁё])`, 0)
						if m := re.Search(l.Query); m != nil {
							orig = m.Group(0)
						}
					}
				}
				nice := source.Humanize(orig)
				if _, known := l.Temps.Get(tname); kind == "temp" && !known {
					out.Unknown = append(out.Unknown, "таблицы «"+nice+"» в тексте запроса нет – её может подставить код отчёта")
				} else {
					out.Unknown = append(out.Unknown, "запрос таблицы «"+nice+"» не прочитан")
				}
				continue
			}
			got := l.column(rest[0], inner, append(slices.Clone(via), nameOr(src)), depth+1)
			for _, sr := range got.Sources {
				var have *Source
				for _, x := range out.Sources {
					if x.Table == sr.Table {
						have = x
						break
					}
				}
				if have == nil {
					out.Sources = append(out.Sources, sr)
					continue
				}
				// += [... if fp not in have["fields"]] – проверка по списку до добавления
				var add [][]string
				for _, fp := range sr.Fields {
					if !slices.ContainsFunc(have.Fields, func(f []string) bool { return slices.Equal(f, fp) }) {
						add = append(add, fp)
					}
				}
				have.Fields = append(have.Fields, add...)
				if len(have.Via) == 0 {
					have.Via = sr.Via
				}
			}
			// += [p ... if p not in out["params"]] – проверка по списку до добавления: повторы вложенного остаются
			var add []string
			for _, p := range got.Params {
				if !slices.Contains(out.Params, p) {
					add = append(add, p)
				}
			}
			out.Params = append(out.Params, add...)
			out.Unknown = append(out.Unknown, got.Unknown...)
		case kind == "param":
			out.Params = append(out.Params, src.Name)
		}
	}
	for _, p := range Params(e) {
		if !slices.Contains(out.Params, p) {
			out.Params = append(out.Params, p)
		}
	}
}
