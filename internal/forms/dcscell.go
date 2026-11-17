// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/dcscell.py (поле схемы словами – core/dcsfield)
//
// Ячейка листа отчёта на СКД в мастере (лист – по схеме и настройкам варианта, core/dcsresult) → откуда значение:
// поле схемы, итог ресурса, поле набора данных, колонка запроса и её выражение, таблицы конфигурации – через временные
// таблицы и вложенные запросы пакета (core/querylin). Только по тексту схемы и запроса, как его выполнит платформа; код
// модуля отчёта (ПриКомпоновкеРезультата) может изменить запрос перед выполнением – об этом заметка, а не догадка.
package forms

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/dcsfield"
	"github.com/1yes-pro/engine/internal/core/dcsresult"
	"github.com/1yes-pro/engine/internal/core/querylin"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

const dcsRows = 4 // ROWS: таблиц строк отчёта в кратком – не больше (остальные числом)

var dcsTotal = pyre.MustCompile(`(?i)\s*([\wЁё]+)\s*\(\s*([\wЁё.]+)\s*\)\s*`, 0)

// DcsBox – лист СКД режима ячеек (box["dcs"][поле] холста): схема, карта ячеек данных, вариант, объект отчёта
// («Вид.Имя»; "" – None).
type DcsBox struct {
	Schema  *dcs.Schema
	Cells   *py.Dict[string, dcsresult.FieldCell]
	Variant string
	Object  string
}

// поле схемы → откуда значение (field, Titles) – общее со схемой отчёта 1Yes.Flow и BI: core/dcsfield

// DcsField – field: поле схемы словами (core/dcsfield) в виде forms.
func DcsField(s *dcs.Schema, path string, resource bool, titles *dcsfield.Titles, depth int, nocalc bool) D {
	return FromJSON(dcsfield.Field(s, path, resource, titles, depth, nocalc)).(D)
}

// DcsExplain – explain: ячейка (r, c, текст) листа СКД → {"cell", "dcs": {"object", "variant", "resource", "fields",
// "rows", "handler"?}} | {"cell", "static": true} – подпись, шапка, параметры: значение не из полей. reportTexts –
// тексты модуля объекта отчёта (обработчик ПриКомпоновкеРезультата).
func DcsExplain(box *DcsBox, r, c int, txt string, reportTexts []string) D {
	head := newD("r", r, "c", c, "text", txt)
	var hit dcsresult.FieldCell
	ok := false
	if box.Cells != nil {
		hit, ok = box.Cells.Get(itoa(r) + ":" + itoa(c))
	}
	if !ok {
		return newD("cell", head, "static", true)
	}
	s := box.Schema
	titles := dcsfield.NewTitles(s.MetaOf)
	fields := newL()
	for _, p := range hit.Paths {
		fields.Append(DcsField(s, p, hit.Resource, titles, 0, false))
	}
	handler := slices.ContainsFunc(reportTexts, func(t string) bool { return dcsfield.Handler.Search(t) != nil })
	rows := newL()
	var ds *dcs.DataSet
	for _, f := range *fields {
		set, _ := get(f, "set").(string)
		if set == "" {
			continue
		}
		if i := slices.IndexFunc(s.Sets, func(x *dcs.DataSet) bool { return x.Name == set }); i >= 0 {
			ds = s.Sets[i]
			break
		}
	}
	if ds != nil && ds.Kind == "query" {
		for _, x := range querylin.New(ds.Query).Rows(nil) {
			ru, ok := querylin.RU[x.Kind]
			if !ok {
				ru = x.Kind
			}
			table := ru + "." + x.Name
			if x.Sub != "" {
				table += "." + x.Sub
			}
			row := newD("table", table, "kind", x.Kind, "name", x.Name, "title", titles.Table(x.Kind, x.Name))
			if len(x.Via) > 0 {
				row.Set("via", lOf(x.Via))
			}
			if len(x.Eq) > 0 {
				eq := newL()
				for _, e := range x.Eq {
					eq.Append(newL(titles.Field(x.Kind, x.Name, e.Path), e.Value))
				}
				row.Set("eq", eq)
			}
			rows.Append(row)
		}
	}
	if hit.Text != "" {
		head.Set("text", hit.Text)
	}
	var obj any
	if box.Object != "" {
		obj = box.Object
	}
	d := newD("object", obj, "variant", box.Variant, "resource", hit.Resource, "fields", fields, "rows", rows)
	if handler {
		d.Set("handler", "ПриКомпоновкеРезультата")
	}
	return newD("cell", head, "dcs", d)
}

// ---------- кратко: шаги для панели ----------

func dcsTotalWords(total, title string) string {
	if m := dcsTotal.FullMatch(total); m != nil {
		if a, ok := querylin.AGG[py.Lower(m.Group(1))]; ok {
			return a + " поля «" + title + "» по строкам"
		}
	}
	return "итог по формуле схемы: " + dcsfield.OneLine(total, 120)
}

func dcsFieldSteps(f any, steps *[]string, lead string) {
	title := pyStr(idx(f, "title"))
	if calc := get(f, "calc"); truthy(calc) {
		*steps = append(*steps, lead+"«"+title+"» – вычисляемое поле отчёта: "+pyStr(calc))
		for _, g := range lst(get(f, "of")) {
			dcsFieldSteps(g, steps, lead)
		}
		return
	}
	attr := ""
	for _, a := range lst(get(f, "attr")) {
		attr += " → «" + source.Humanize(pyStr(a)) + "»"
	}
	if w := get(f, "words"); truthy(w) {
		if pyEq(w, "«"+title+"»") {
			*steps = append(*steps, lead+"«"+title+"»"+attr+" – колонка запроса отчёта")
		} else {
			*steps = append(*steps, lead+"«"+title+"»"+attr+" – в запросе отчёта: "+pyStr(w))
		}
	}
	for _, sr := range lst(get(f, "sources")) {
		var ts []string
		for _, x := range lst(idx(sr, "fields")) {
			ts = append(ts, pyStr(lst(x)[1]))
		}
		sub := ""
		if s := get(sr, "sub"); truthy(s) {
			sub = " (таблица «" + source.Humanize(pyStr(s)) + "»)"
		}
		via := ""
		if truthy(get(sr, "via")) {
			via = " через временные таблицы запроса"
		}
		*steps = append(*steps, lead+strings.Join(ts, ", ")+" – "+dcsfield.Word(pyStr(idx(sr, "kind")))+" «"+
			pyStr(idx(sr, "title"))+"»"+sub+via)
	}
	for _, u := range lst(get(f, "unknown")) {
		*steps = append(*steps, lead+"«"+title+"»: откуда ещё – неизвестно ("+pyStr(u)+")")
	}
}

// DcsBrief – brief: сырой ответ DcsExplain → ответ панели ячейки {steps, depends, objs, cards} (как у модели) – по
// коду, без модели.
func DcsBrief(out D) D {
	d := idx(out, "dcs")
	fields := lst(get(d, "fields"))
	steps := []string{}
	res := truthy(get(d, "resource"))
	if res && len(fields) > 0 && truthy(get(fields[0], "total")) {
		steps = append(steps, "Число в ячейке – "+dcsTotalWords(pyStr(idx(fields[0], "total")),
			pyStr(idx(fields[0], "title"))))
	} else if !res && len(fields) > 0 {
		var ts []string
		for _, f := range fields {
			ts = append(ts, "«"+pyStr(idx(f, "title"))+"»")
		}
		steps = append(steps, "Значение группировки строк: "+strings.Join(ts, ", "))
	}
	for _, f := range fields {
		dcsFieldSteps(f, &steps, "")
	}
	if rows := lst(get(d, "rows")); len(rows) > 0 {
		var shown []string
		for _, r := range rows[:min(dcsRows, len(rows))] {
			shown = append(shown, dcsfield.Word(pyStr(idx(r, "kind")))+" «"+pyStr(idx(r, "title"))+"»")
		}
		more := ""
		if len(rows) > dcsRows {
			more = " и ещё " + itoa(len(rows)-dcsRows)
		}
		var eq []string
		for _, r := range rows {
			for _, x := range lst(get(r, "eq")) {
				p := lst(x)
				if s := pyStr(p[0]) + " = " + pyStr(p[1]); !slices.Contains(eq, s) {
					eq = append(eq, s)
				}
			}
		}
		step := "Строки отчёта – из: " + strings.Join(shown, ", ") + more
		if len(eq) > 0 {
			step += "; только где " + strings.Join(eq, ", ")
		}
		steps = append(steps, step)
	}
	if truthy(get(d, "handler")) {
		steps = append(steps, "Перед формированием код отчёта (обработчик «При компоновке результата») может изменить "+
			"этот запрос – здесь запрос из схемы отчёта")
	}
	var tables []string
	var flat func(fs []any)
	flat = func(fs []any) {
		for _, f := range fs {
			for _, sr := range lst(get(f, "sources")) {
				if t := dcsfield.Word(pyStr(idx(sr, "kind"))) + " «" + pyStr(idx(sr, "title")) + "»"; !slices.Contains(tables, t) {
					tables = append(tables, t)
				}
			}
			flat(lst(get(f, "of")))
		}
	}
	flat(fields)
	depends := ""
	if len(tables) > 0 {
		depends = "Зависит от: " + strings.Join(tables, ", ")
	}
	return newD("steps", lOf(steps), "depends", depends, "objs", newD(), "cards", newL())
}
