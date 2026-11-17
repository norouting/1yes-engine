// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/dcsfield.py
//
// Package dcsfield – поле схемы компоновки отчёта словами, общее для инструментов: объяснения ячейки листа СКД в
// мастере (forms, DcsExplain), карточки отчёта-основы 1Yes BI (bi) и схемы отчёта 1Yes.Flow (viz, report).
//
//   - Field(schema, path) – откуда значение поля схемы: итог ресурса, вычисляемое поле, поле набора данных, колонка
//     запроса, её выражение (текстом и словами) и таблицы конфигурации через временные таблицы и вложенные запросы
//     (core/querylin). Только по тексту схемы и запроса, как его выполнит платформа: код модуля отчёта
//     (ПриКомпоновкеРезультата) может изменить запрос перед выполнением.
//   - ValueWords(el), FilterItems(el, schema) – значения настроек варианта и элементы отбора так, как их видит
//     пользователь в форме отчёта («этот месяц», «Склад = Основной», «да»).
package dcsfield

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/querylin"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Words – WORDS: вид таблицы конфигурации словами.
var Words = map[string]string{"InformationRegister": "регистр сведений", "AccumulationRegister": "регистр накопления",
	"AccountingRegister": "регистр бухгалтерии", "CalculationRegister": "регистр расчёта", "Document": "документ",
	"Catalog": "справочник", "ChartOfCharacteristicTypes": "план видов характеристик", "ChartOfAccounts": "план счетов",
	"ChartOfCalculationTypes": "план видов расчёта", "Enum": "перечисление", "BusinessProcess": "бизнес-процесс",
	"Task": "задача", "ExchangePlan": "план обмена", "Constant": "константа"}

// Handler – HANDLER: обработчик ПриКомпоновкеРезультата в тексте модуля отчёта.
var Handler = pyre.MustCompile(`(?im)^\s*Процедура\s+(?:ПриКомпоновкеРезультата|OnComposeResult)\s*\(`, 0)

// CMP – вид сравнения отбора словами.
var CMP = map[string]string{"Equal": "=", "NotEqual": "≠", "InList": "в списке", "NotInList": "не в списке",
	"Filled": "заполнено", "NotFilled": "не заполнено", "Greater": ">", "Less": "<", "GreaterOrEqual": "≥",
	"LessOrEqual": "≤", "InHierarchy": "в группе", "InListByHierarchy": "в группе из списка",
	"NotInHierarchy": "не в группе", "NotInListByHierarchy": "не в группе из списка", "Contains": "содержит",
	"NotContains": "не содержит", "BeginsWith": "начинается с", "NotBeginsWith": "не начинается с", "Like": "подобно",
	"NotLike": "не подобно"}

// PERIODS – стандартный период и стандартная дата начала – как их называет форма отчёта.
var PERIODS = map[string]string{"Custom": "произвольный период", "Today": "сегодня", "ThisWeek": "эта неделя",
	"ThisMonth": "этот месяц", "ThisQuarter": "этот квартал", "ThisHalfYear": "это полугодие", "ThisYear": "этот год",
	"LastWeek": "прошлая неделя", "LastMonth": "прошлый месяц", "LastQuarter": "прошлый квартал",
	"LastHalfYear": "прошлое полугодие", "LastYear": "прошлый год", "Yesterday": "вчера",
	"FromBeginningOfThisMonth": "с начала месяца", "FromBeginningOfThisQuarter": "с начала квартала",
	"FromBeginningOfThisYear": "с начала года", "Last7Days": "последние 7 дней",
	"Last30Days": "последние 30 дней", "Last12Months": "последние 12 месяцев",
	"BeginningOfThisDay": "начало дня", "BeginningOfThisMonth": "начало месяца",
	"BeginningOfThisQuarter": "начало квартала", "BeginningOfThisYear": "начало года"}

var (
	reSpaces = pyre.MustCompile(`\s+`, 0)
	reSubst  = pyre.MustCompile(`\s*%\d+%`, 0)
	reRef    = pyre.MustCompile(`[^\W\d][\w]*\.[^\W\d]\w*\.[^\W\d]\w*`, 0)
	reDate   = pyre.MustCompile(`\d{4}-\d\d-\d\dT[\d:]+`, 0)
)

// Word – WORDS.get(kind, kind).
func Word(kind string) string {
	if w, ok := Words[kind]; ok {
		return w
	}
	return kind
}

// ---------- поле схемы → откуда значение ----------

// Dataset – dataset: набор данных схемы и поле набора («field»), из которого поле path; нет – nil, "".
func Dataset(s *dcs.Schema, path string) (*dcs.DataSet, string) {
	for _, ds := range s.Sets {
		for _, f := range ds.Fields {
			if f[0] != "" && py.Lower(f[0]) == py.Lower(path) {
				return ds, f[1]
			}
		}
	}
	return nil, ""
}

// Titles – Titles: подписи таблиц и полей конфигурации – синоним объекта, реквизита, измерения или ресурса; нет – имя
// словами.
type Titles struct {
	metaOf *dcs.MetaOf
	m      map[[2]string]*meta.Meta
}

// NewTitles – Titles(meta_of).
func NewTitles(metaOf *dcs.MetaOf) *Titles {
	return &Titles{metaOf: metaOf, m: map[[2]string]*meta.Meta{}}
}

// Meta – meta: метаданные таблицы (не прочитаны – nil: имена словами).
func (t *Titles) Meta(kind, name string) (m *meta.Meta) {
	k := [2]string{kind, name}
	if got, ok := t.m[k]; ok {
		return got
	}
	defer func() {
		if recover() != nil { // метаданные не прочитаны: имена словами
			m = nil
		}
		t.m[k] = m
	}()
	if t.metaOf != nil && t.metaOf.Of != nil {
		return t.metaOf.Of(kind, name)
	}
	return nil
}

// Table – table: подпись таблицы конфигурации.
func (t *Titles) Table(kind, name string) string {
	if m := t.Meta(kind, name); m != nil && m.Synonym != "" {
		return m.Synonym
	}
	return source.Humanize(name)
}

// Field – field: подпись поля таблицы конфигурации «Реквизит» → «Поле» ...
func (t *Titles) Field(kind, name string, fpath []string) string {
	if len(fpath) == 0 {
		return ""
	}
	syn := ""
	if m := t.Meta(kind, name); m != nil && m.Attrs != nil {
		if a, ok := m.Attrs.Get(fpath[0]); ok && a != nil {
			syn = a.Synonym
		}
	}
	if syn == "" {
		syn = source.Humanize(fpath[0])
	}
	var b strings.Builder
	b.WriteString("«" + syn + "»")
	for _, x := range fpath[1:] {
		b.WriteString(" → «" + source.Humanize(x) + "»")
	}
	return b.String()
}

// OneLine – one_line: пробелы – одним, длиннее limit символов – обрезано с многоточием.
func OneLine(t string, limit int) string {
	t = py.Strip(reSpaces.Sub(" ", t, 0))
	if py.Len(t) <= limit {
		return t
	}
	return py.RStrip(py.Slice(t, 0, limit-1)) + "…"
}

// Field – field: поле схемы path → {"path", "title", "total"?, "calc"?, "of"?: поля вычисляемого, "set"?,
// "column"?, "attr"?, "expr"?: выражение колонки в запросе, "words"?: оно словами, "union"?, "sources"?: [{"table",
// "kind", "name", "sub", "fields": [[путь, подпись]], "via", "where"?, "title"}], "params"?, "unknown"?: [почему не
// прочитано]} – только строки. titles nil – по meta_of схемы.
func Field(s *dcs.Schema, path string, resource bool, titles *Titles, depth int, nocalc bool) canon.Obj {
	if titles == nil {
		titles = NewTitles(s.MetaOf)
	}
	lp := py.Lower(path)
	title := ""
	if s.Fields != nil {
		if f, ok := s.Fields.Get(lp); ok && f != nil {
			title = f.Title
		}
	}
	if title == "" {
		ps := strings.Split(path, ".")
		title = source.Humanize(ps[len(ps)-1])
	}
	out := canon.O("path", path, "title", title)
	if resource && s.Totals != nil {
		if tot, _ := s.Totals.Get(lp); tot != "" {
			out = append(out, canon.KV{K: "total", V: tot})
		}
	}
	var calc *dcs.Calc
	if !nocalc && s.Calc != nil {
		calc, _ = s.Calc.Get(lp)
	}
	if calc != nil {
		out = append(out, canon.KV{K: "calc", V: OneLine(calc.Expr, 160)})
		if depth < 2 {
			of := []any{}
			if s.Fields != nil {
				for p, f := range s.Fields.All() {
					rx := pyre.Cached(`(?i)(?<![\wЁё.])`+pyre.Escape(p)+`(?![\wЁё])`, 0)
					if rx.Search(calc.Expr) == nil {
						continue
					}
					// поле набора с тем же путём, что у вычисляемого (вычисляемое его переопределяет) – само, без формулы
					if p != lp || func() bool { ds, _ := Dataset(s, path); return ds != nil }() {
						of = append(of, Field(s, f.Path, false, titles, depth+1, p == lp))
					}
				}
			}
			out = append(out, canon.KV{K: "of", V: of})
		}
		return out
	}
	ds, fld := Dataset(s, path)
	head, _, _ := strings.Cut(path, ".")
	if ds == nil && head != path {
		// поле группировки через точку («Номенклатура.Родитель») – реквизит поля набора
		if ds, fld = Dataset(s, head); ds != nil {
			fld += path[len(head):]
		}
	}
	if ds == nil {
		return append(out, canon.KV{K: "unknown", V: []any{"поле не найдено в наборах данных схемы"}})
	}
	out = append(out, canon.KV{K: "set", V: ds.Name})
	if ds.Kind != "query" {
		return append(out, canon.KV{K: "unknown", V: []any{"набор данных – не запрос (объект или объединение)"}})
	}
	parts := strings.Split(fld, ".")
	col, attr := parts[0], parts[1:]
	out = append(out, canon.KV{K: "column", V: col})
	if len(attr) > 0 {
		out = append(out, canon.KV{K: "attr", V: anys(attr)})
	}
	lin := querylin.New(ds.Query).Column(col, nil)
	type named struct {
		key   []string
		title string
	}
	var names []named
	srcs := []any{}
	for _, sr := range lin.Sources {
		stitle := titles.Table(sr.Kind, sr.Name)
		fields := []any{}
		for _, fp := range sr.Fields {
			j, t := strings.Join(fp, "."), titles.Field(sr.Kind, sr.Name, fp)
			fields = append(fields, []any{j, t})
			k := strings.Split(j, ".")
			if i := slices.IndexFunc(names, func(n named) bool { return slices.Equal(n.key, k) }); i >= 0 {
				names[i].title = t
			} else {
				names = append(names, named{k, t})
			}
		}
		var sub any
		if sr.Sub != "" {
			sub = sr.Sub
		}
		d := canon.O("table", sr.Table, "kind", sr.Kind, "name", sr.Name, "sub", sub, "fields", fields,
			"via", anys(sr.Via))
		if sr.Where != nil {
			d = append(d, canon.KV{K: "where", V: *sr.Where})
		}
		srcs = append(srcs, append(d, canon.KV{K: "title", V: stitle}))
	}
	byLen := slices.Clone(names)
	slices.SortStableFunc(byLen, func(a, b named) int { return len(b.key) - len(a.key) })
	// путь колонки «Т.Поле» – подпись поля таблицы-источника (у временной таблицы – её поля), иначе – словами
	name := func(p []string) string {
		for _, n := range byLen {
			if len(p) >= len(n.key) && slices.Equal(p[len(p)-len(n.key):], n.key) {
				return n.title
			}
		}
		return "«" + source.Humanize(p[len(p)-1]) + "»"
	}
	if len(lin.Exprs) > 0 {
		out = append(out, canon.KV{K: "expr", V: querylin.Text(lin.Exprs[0], nil)})
		w, ok := querylin.New(ds.Query).Words(col, func(t querylin.Table, p []string) string {
			return titles.Field(t.Kind, t.Name, p)
		}, nil)
		if !ok || w == "" {
			w = querylin.Words(lin.Exprs[0], name)
		}
		out = append(out, canon.KV{K: "words", V: w})
		if len(lin.Exprs) > 1 {
			out = append(out, canon.KV{K: "union", V: int64(len(lin.Exprs))})
		}
	}
	out = append(out, canon.KV{K: "sources", V: srcs})
	if len(lin.Params) > 0 {
		out = append(out, canon.KV{K: "params", V: anys(lin.Params)})
	}
	if len(lin.Unknown) > 0 {
		var u []string
		for _, x := range lin.Unknown {
			if !slices.Contains(u, x) {
				u = append(u, x)
			}
		}
		out = append(out, canon.KV{K: "unknown", V: anys(u)})
	}
	return out
}

func anys(xs []string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

// ---------- настройки варианта словами ----------

// xsi – тип xsi:type без префикса.
func xsi(el *etree.Element) string {
	v, _ := el.Get(dcs.XSI)
	if i := strings.LastIndex(v, ":"); i >= 0 {
		return v[i+1:]
	}
	return v
}

// CleanTitle – clean_title: заголовок без подстановок шаблона («Стоимость %2%» – текст дописывает модуль отчёта по
// СтрШаблон).
func CleanTitle(title string) string {
	if s := py.Strip(reSubst.Sub("", title, 0)); s != "" {
		return s
	}
	return title
}

// ValueWords – value_words: значение настройки словами: период – как в форме отчёта, ссылка – имя значения, булево –
// да/нет.
func ValueWords(el *etree.Element) string {
	if el == nil {
		return ""
	}
	if variant := dcs.Kid(el, "variant"); variant != nil {
		v := py.Strip(variant.Text)
		if v == "Custom" && (dcs.TextS(el, "startDate") != "" || dcs.TextS(el, "endDate") != "") {
			return py.Slice(dcs.TextS(el, "startDate"), 0, 10) + " – " + py.Slice(dcs.TextS(el, "endDate"), 0, 10)
		}
		if p, ok := PERIODS[v]; ok {
			return p
		}
		// остальные варианты платформы – по русскому имени («СНачалаЭтойНедели» → «с начала этой недели»)
		ru := base.Get(base.Periods, v, "")
		if ru == "" {
			ru = base.Get(base.Bdates, v, "")
		}
		if ru != "" {
			return py.Lower(source.Humanize(ru))
		}
		return source.Humanize(v)
	}
	if xsi(el) == "ValueListType" {
		var vals []string
		for i := range el.Iter("") {
			if dcs.Ln(i) == "item" {
				if k := dcs.Kid(i, "value"); k != nil {
					if v := ValueWords(k); v != "" {
						vals = append(vals, v)
					}
				}
			}
		}
		return strings.Join(vals, ", ")
	}
	text := py.Strip(el.Text)
	if text == "true" || text == "false" {
		if text == "true" {
			return "да"
		}
		return "нет"
	}
	if reRef.FullMatch(text) != nil { // Перечисление.Вид.Значение, Справочник...
		last := text[strings.LastIndex(text, ".")+1:]
		if last == "ПустаяСсылка" {
			return "пустая ссылка"
		}
		return source.Humanize(last)
	}
	if reDate.FullMatch(text) != nil {
		return py.Slice(text, 0, 10)
	}
	return text
}

// Filter – элемент отбора словами (dict Python {title, text, use, user}).
type Filter struct {
	Title, Text string
	Use, User   bool
}

// FilterItems – filter_items: элементы отбора (dcsset:filter) по порядку → out; группы – их элементы с пометкой
// группы.
func FilterItems(el *etree.Element, schema *dcs.Schema, out *[]Filter) {
	for _, it := range dcs.Kids(el, "item") {
		use := dcs.TextS(it, "use") != "false"
		user := dcs.TextS(it, "userSettingID") != ""
		if xsi(it) == "FilterItemGroup" {
			var inner []Filter
			FilterItems(it, schema, &inner)
			gt := dcs.TextS(it, "groupType")
			op := " и "
			switch gt {
			case "OrGroup":
				op = " или "
			case "NotGroup":
				op = " и не "
			}
			var on []string
			for _, f := range inner {
				if f.Use {
					on = append(on, f.Text)
				}
			}
			if len(on) > 0 {
				text := "(" + strings.Join(on, op) + ")"
				if gt == "NotGroup" {
					text = "не " + text
				}
				title := dcs.TextS(it, "presentation")
				if title == "" {
					title = text
				}
				*out = append(*out, Filter{title, text, use, user})
			}
			continue
		}
		path := dcs.TextS(it, "left")
		title := ""
		if path != "" {
			title = CleanTitle(schema.FieldTitle(path))
		}
		cmp := dcs.TextS(it, "comparisonType")
		if cmp == "" {
			cmp = "Equal"
		}
		val := ValueWords(dcs.Kid(it, "right"))
		// значения нет (пользователь задаст сам) – только поле: «Склад», а не «Склад =»
		text := title
		if val != "" || cmp == "Filled" || cmp == "NotFilled" {
			word, ok := CMP[cmp]
			if !ok {
				word = source.Humanize(cmp)
			}
			text = title + " " + word
			if val != "" {
				text += " " + val
			}
		}
		*out = append(*out, Filter{title, text, use, user})
	}
}
