// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/look.py
//
// Чтение выжимки агентом (query, _lean, dump): команды elements, element, attrs, attr, options, option, tables, table,
// refs, events, event, proc, write, form, find – текст или данные без пустого и повторов.
package forms

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	// пометка строки псевдокода: «(при некоторых данных: где – если ...)», у группы – «(оба – ...)», «(все N – ...)»
	reMark = pyre.MustCompile(`\((оба – |все \d+ – )?при некоторых данных: ((?:[^()]|\([^()]*\))*)\)`, 0)
	reNorm = pyre.MustCompile(`[\s«»"'.,:()]+`, 0)
)

// collapse – _collapse: подряд одинаковые строки вывода – одной строкой «... ×N».
func collapse(text string) string {
	type row struct {
		s string
		n int
	}
	var out []row
	for _, line := range strings.Split(text, "\n") {
		if n := len(out); n > 0 && out[n-1].s == line && py.Strip(line) != "" {
			out[n-1].n++
		} else {
			out = append(out, row{line, 1})
		}
	}
	parts := make([]string, len(out))
	for i, r := range out {
		parts[i] = r.s
		if r.n != 1 {
			parts[i] = r.s + " ×" + strconv.Itoa(r.n)
		}
	}
	return strings.Join(parts, "\n")
}

// legend – _legend: повтор длинной пометки «при некоторых данных: ...» – первая с номером «[у1]», следующие – номер.
func legend(text string) string {
	counts := map[string]int{}
	for _, m := range reMark.FindIter(text) {
		counts[m.Group(2)]++
	}
	ids := map[string]string{}
	out, _ := reMark.SubFunc(text, func(m *pyre.Match) string {
		pre, x := m.Group(1), m.Group(2)
		if counts[x] < 2 || py.Len(x) < legendMin {
			return m.Group(0)
		}
		if id, ok := ids[x]; ok {
			return "(" + pre + "при некоторых данных [" + id + "])"
		}
		ids[x] = "у" + strconv.Itoa(len(ids)+1)
		return "(" + pre + "при некоторых данных [" + ids[x] + "]: " + x + ")"
	}, 0)
	return out
}

// reactHead – _react_head: что ввёл пользователь (событие реакции поля).
func reactHead(e D) string {
	f := get(e, "field")
	if !truthy(f) {
		return ""
	}
	return "\n(у записанного пользователь меняет поле «" + pyStr(get(f, "title")) + "» (" + pyStr(get(f, "data")) +
		") на " + pyStr(get(f, "value")) + " – что делает его ПриИзменении)"
}

// reactTail – _react_tail: что стало с реквизитами и элементами (changed).
func reactTail(e D) string {
	ch := or(get(e, "changed"), newD())
	var rows []string
	for _, x := range items(get(ch, "attrs")) {
		of := "Объект"
		if pyEq(get(x, "of"), "форма") {
			of = "Форма"
		}
		was := " (было " + pyStr(idx(x, "was")) + ")"
		if pyEq(idx(x, "value"), idx(x, "was")) {
			was = " (было то же)"
		}
		rows = append(rows, "  "+of+"."+pyStr(idx(x, "attr"))+" = "+pyStr(idx(x, "value"))+was+lookWhere(asD(x)))
	}
	for _, x := range items(get(ch, "elements")) {
		rows = append(rows, "  Элементы."+pyStr(idx(x, "element"))+"."+pyStr(idx(x, "prop"))+" = "+
			pyStr(idx(x, "value"))+" (было "+pyStr(idx(x, "was"))+")"+lookWhere(asD(x)))
	}
	if len(rows) == 0 {
		return ""
	}
	return "\nчто стало:\n" + strings.Join(rows, "\n")
}

// lookWhere – _where: « – место (вызов: ...) (при некоторых данных)».
func lookWhere(x D) string {
	w := ""
	if v := get(x, "where"); truthy(v) {
		w += " – " + pyStr(v)
	}
	if v := get(x, "called_from"); truthy(v) {
		w += " (вызов: " + pyStr(v) + ")"
	}
	if truthy(get(x, "maybe")) {
		w += " (при некоторых данных)"
	}
	return w
}

// lookNorm – _norm: без пробелов, кавычек и знаков, строчными.
func lookNorm(s any) string { return py.Lower(reNorm.Sub("", pyStr(or(s, "")), 0)) }

// lookFind – _find: запись по имени или заголовку; не нашлось точно – (nil, похожие имена).
func lookFind(table D, name any) (D, []string) {
	key := lookNorm(name)
	for n, r := range table.All() {
		if lookNorm(n) == key || lookNorm(get(r, "title")) == key {
			return asD(r), nil
		}
	}
	var like []string
	for n, r := range table.All() {
		if strings.Contains(lookNorm(n), key) || strings.Contains(lookNorm(get(r, "title")), key) {
			like = append(like, n)
		}
	}
	return nil, like[:min(len(like), 30)]
}

// LookQuery – query: команда чтения → текст (string) | данные без пустого и повторов (_lean). arg nil – без
// аргумента (None).
func LookQuery(look D, cmd string, arg any) any {
	r := lookQuery(look, cmd, arg)
	if s, ok := r.(string); ok {
		return s
	}
	return lean(r)
}

func filterRows(rows []any, arg any) []any {
	if !truthy(arg) {
		return rows
	}
	k := lookNorm(arg)
	var out []any
	for _, r := range rows {
		if strings.Contains(lookNorm(idx(r, "name")), k) || strings.Contains(lookNorm(idx(r, "title")), k) {
			out = append(out, r)
		}
	}
	return out
}

func head30(xs []string) L { return strs(xs[:min(len(xs), 30)]) }

func lookQuery(look D, cmd string, arg any) any {
	switch cmd {
	case "elements":
		var rows []any
		for n, r := range asD(idx(look, "elements")).All() {
			row := newD("name", n, "title", idx(r, "title"), "kind", idx(r, "kind"))
			if v := get(r, "data"); truthy(v) {
				row.Set("data", v)
			}
			if v := get(r, "after"); truthy(v) {
				row.Set("after", v)
			}
			var hs []string
			for _, k := range []string{"display", "state", "choice", "why", "content", "checks"} {
				if truthy(get(r, k)) {
					hs = append(hs, k)
				}
			}
			row.Set("has", strs(hs))
			rows = append(rows, row)
		}
		return lOf(filterRows(rows, arg))
	case "element", "attr", "option", "table":
		sec := map[string]string{"element": "elements", "attr": "attrs", "option": "options", "table": "tables"}[cmd]
		r, like := lookFind(asD(or(get(look, sec), newD())), or(arg, ""))
		if r != nil {
			return r
		}
		return newD("not_found", arg, "similar", strs(like))
	case "tables":
		var rows []any
		for n, r := range asD(or(get(look, "tables"), newD())).All() {
			var hs []string
			for _, k := range []string{"elements", "columns", "rows", "code_uses"} {
				if truthy(get(r, k)) {
					hs = append(hs, k)
				}
			}
			rows = append(rows, newD("name", n, "title", get(r, "title"), "has", strs(hs)))
		}
		return lOf(filterRows(rows, arg))
	case "refs":
		refs := asD(or(get(look, "refs"), newD()))
		got, ok := refs.Get(pyStr(or(arg, "")))
		if !ok {
			k := lookNorm(arg)
			for n, v := range refs.All() {
				if lookNorm(n) == k {
					got, ok = v, true
					break
				}
			}
		}
		if ok && got != nil {
			return got
		}
		return newD("not_found", arg)
	case "attrs", "options":
		var rows []any
		for n, r := range asD(idx(look, cmd)).All() {
			row := newD("name", n, "title", get(r, "title"))
			if v, ok := asD(r).Get("value"); ok {
				row.Set("value", v)
			}
			rows = append(rows, row)
		}
		return lOf(filterRows(rows, arg))
	case "events":
		var out []any
		for _, e := range items(idx(look, "events")) {
			x := without(asD(e), "code", "changed")
			x.Set("lines", len(items(get(e, "code"))))
			out = append(out, x)
		}
		return lOf(out)
	case "event":
		k := lookNorm(arg)
		evs := items(idx(look, "events"))
		var hits []any
		for _, e := range evs {
			if lookNorm(idx(e, "stage")) == k {
				hits = append(hits, e)
			}
		}
		if len(hits) == 0 {
			for _, e := range evs {
				if strings.Contains(lookNorm(idx(e, "stage")), k) {
					hits = append(hits, e)
				}
			}
		}
		if len(hits) == 0 {
			var names []any
			for _, e := range evs {
				names = append(names, idx(e, "stage"))
			}
			return newD("not_found", arg, "similar", lOf(names))
		}
		var parts []string
		for _, e0 := range hits {
			e := asD(e0)
			s := "# " + pyStr(idx(e, "stage")) + " (" + pyStr(idx(e, "kind")) + ")"
			if v := get(e, "outcome"); truthy(v) {
				s += " – " + pyStr(v)
			}
			if v := get(e, "as_write"); truthy(v) {
				s += "\n(" + pyStr(v) + ")"
			}
			s += reactHead(e) + "\n"
			if c := get(e, "code"); truthy(c) {
				s += strings.Join(joinStrs(c), "\n")
			} else {
				s += "(своего кода нет)"
			}
			parts = append(parts, s+reactTail(e))
		}
		return legend(collapse(strings.Join(parts, "\n\n")))
	case "proc":
		k := lookNorm(arg)
		procs := asD(idx(look, "procs"))
		var names []string
		for _, n := range procs.Keys() {
			ps := strings.Split(n, ".")
			if lookNorm(n) == k || lookNorm(ps[len(ps)-1]) == k {
				names = append(names, n)
			}
		}
		if len(names) == 0 {
			for _, n := range procs.Keys() {
				if strings.Contains(lookNorm(n), k) {
					names = append(names, n)
				}
			}
		}
		if len(names) == 0 {
			return newD("not_found", arg)
		}
		if len(names) > 5 {
			return newD("similar", head30(names))
		}
		var parts []string
		for _, n := range names {
			for _, c := range items(idx(procs, n)) {
				s := "# " + n + " – " + pyStr(idx(c, "stage")) + ", вызвана: " + pyStr(idx(c, "called_from"))
				if truthy(idx(c, "maybe")) {
					s += " (при некоторых данных)"
				}
				parts = append(parts, s+"\n"+strings.Join(joinStrs(idx(c, "code")), "\n"))
			}
		}
		return legend(collapse(strings.Join(parts, "\n\n")))
	case "write":
		return get(look, "write")
	case "form":
		return newD("scenario", idx(look, "scenario"), "form_xml_only", or(get(look, "form_xml_only"), newD()))
	case "find":
		k := lookNorm(arg)
		out := newD()
		for _, sec := range []string{"elements", "attrs", "options", "tables"} {
			var hits []string
			for n, r := range asD(or(get(look, sec), newD())).All() {
				if strings.Contains(lookNorm(n), k) || strings.Contains(lookNorm(get(r, "title")), k) {
					hits = append(hits, n)
				}
			}
			if len(hits) > 0 {
				out.Set(sec, head30(hits))
			}
		}
		var procs []string
		for _, n := range asD(idx(look, "procs")).Keys() {
			if strings.Contains(lookNorm(n), k) {
				procs = append(procs, n)
			}
		}
		if len(procs) > 0 {
			out.Set("procs", head30(procs))
		}
		seen := map[string]bool{}
		for _, e := range items(idx(look, "events")) {
			for _, line := range items(get(e, "code")) {
				if s := pyStr(line); strings.Contains(lookNorm(s), k) {
					seen[py.Strip(s)] = true
				}
			}
		}
		if texts := sortedSet(seen); len(texts) > 0 {
			out.Set("code_lines", head30(texts))
		}
		return out
	}
	py.Throw("SystemExit", "")
	return nil
}

// lean – _lean: без пустых списков, строк и словарей (null и Ложь остаются), одинаковые записи списка – один раз.
func lean(x any) any {
	switch v := x.(type) {
	case D:
		out := newD()
		for k, y := range v.All() {
			if emptyContainer(y) {
				continue
			}
			out.Set(k, lean(y))
		}
		return out
	case L:
		out := newL()
		for _, y := range items(v) {
			y = lean(y)
			if isD(y) || isL(y) {
				if slices.ContainsFunc(*out, func(z any) bool { return pyEq(z, y) }) {
					continue
				}
			}
			out.Append(y)
		}
		return out
	}
	return x
}

func emptyContainer(v any) bool {
	switch x := v.(type) {
	case string:
		return x == ""
	case L:
		return x == nil || len(*x) == 0
	case D:
		return x == nil || x.Len() == 0
	}
	return false
}

// LookDump – dump: JSON агенту – ключ верхнего уровня и запись списка строкой, внутри – без отступов.
func LookDump(r any, depth int) string {
	if d, ok := r.(D); ok && d != nil && depth < 1 {
		var parts []string
		for k, v := range d.All() {
			parts = append(parts, " "+dumpsU(k)+": "+LookDump(v, depth+1))
		}
		return "{\n" + strings.Join(parts, ",\n") + "\n}"
	}
	if l, ok := r.(L); ok && l != nil && depth < 2 {
		nested := false
		for _, x := range *l {
			if isD(x) || isL(x) {
				nested = true
				break
			}
		}
		if nested {
			var parts []string
			for _, x := range *l {
				parts = append(parts, "  "+dumpsU(x))
			}
			return "[\n" + strings.Join(parts, ",\n") + "\n" + strings.Repeat(" ", depth) + "]"
		}
	}
	return dumpsU(r)
}
