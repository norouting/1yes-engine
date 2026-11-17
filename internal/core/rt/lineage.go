// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/movements.py
package rt

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Откуда значение: колонки запросов проведения. Источник значения (origin) – словарь: {"k": "attr", "name"} – реквизит
// шапки документа; {"k": "col", "ts", "name"} – колонка строки его табличной части; {"k": "self"} – сам документ
// (Ссылка); {"k": "const", "text"} – постоянное; {"k": "param", "name"} – параметр запроса, откуда – неизвестно; {"k":
// "base", "text"} – данные базы (другая таблица, реквизит ссылки); {"k": "code", "text"} – посчитал код проведения
// (таблица-параметр, временная таблица неизвестного пакета); {"k": "case", "cases": [{"if": условие, "then":
// источник}], "else": источник}; {"k": "calc", "op", "of": [источник]}; {"k": "agg", "fn", "of"}; {"k": "expr"} –
// выражение, которое не разобрали. Условие – то же дерево выражения запроса, где пути и параметры заменены
// источниками ({"k": "and" | "or" | "not" | "cmp" | "in" ...}).

// lineageState – поля раздела lineage, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type lineageState struct{}

// LinSelect – lin_select: Запрос пакета (dcs.select) → [часть объединения {"rows": откуда строки, "where": условие |
// None, "cols": {колонка: источник}}]. plin – источники параметров ({параметр: источник}), temps – источники временных
// таблиц ({имя: [часть]}).
func (e *Engine) LinSelect(sel QQuery, plin *py.Dict[string, *Dict], temps *py.Dict[string, []*Dict]) []*Dict {
	out := make([]*Dict, 0, len(sel.Parts))
	for _, p := range sel.Parts {
		out = append(out, e.linPart(p, plin, temps))
	}
	return out
}

// linPart – lin_part.
func (e *Engine) linPart(part QPart, plin *py.Dict[string, *Dict], temps *py.Dict[string, []*Dict]) *Dict {
	scope := py.NewDict[string, *Dict]()
	var rows any
	for j, s := range base.QFlat(part.From) {
		got := e.linSrc(s, plin, temps)
		scope.Set(py.Lower(s.Alias), got)
		if j == 0 {
			rows = dictGet(got, "rows")
		}
	}
	var one *Dict
	if scope.Len() == 1 {
		one = scope.Values()[0]
	}
	cols := NewDict()
	for _, c := range part.Cols {
		if mvKind(c) == "star" {
			for a, src := range scope.All() {
				al, _ := c[1].(string)
				if c[1] == nil || a == py.Lower(al) {
					for k, o := range dictGet(src, "cols").(*Dict).All() {
						cols.Set(k, o)
					}
				}
			}
			continue
		}
		x, _ := c[2].(base.Tuple)
		name, _ := c[1].(string)
		if name == "" && mvKind(x) == "path" {
			bits, _ := x[1].(base.Tuple)
			name, _ = bits[len(bits)-1].(string)
		}
		cols.Set(py.Lower(name), e.linExpr(x, scope, one, plin))
	}
	var where []base.Tuple
	for _, w := range linConj(part.Where) {
		if !e.linSelfFilter(w, scope, one, plin) {
			where = append(where, w)
		}
	}
	var cond any
	if len(where) > 0 {
		x := where[0]
		if len(where) > 1 {
			x = base.Tuple{"and"}
			for _, w := range where {
				x = append(x, w)
			}
		}
		cond = e.linExpr(x, scope, one, plin)
	}
	return NewDict("rows", rows, "where", cond, "cols", cols)
}

// linParts – список частей для «temp» источника (значение JSON).
func linParts(parts []*Dict) []any {
	out := make([]any, len(parts))
	for i, p := range parts {
		out[i] = p
	}
	return out
}

// linSrc – lin_src: Источник части запроса → {"rows": откуда строки, "cols": {колонка: источник} – известные
// заранее}.
func (e *Engine) linSrc(s QSrc, plin *py.Dict[string, *Dict], temps *py.Dict[string, []*Dict]) *Dict {
	switch s.Kind {
	case "temp":
		if parts, _ := temps.Get(py.Lower(s.Name)); len(parts) > 0 {
			return NewDict("rows", dictGet(parts[0], "rows"), "cols", dictGet(parts[0], "cols").(*Dict).Copy(),
				"temp", linParts(parts))
		}
		// временная таблица, откуда строки которой – неизвестно: её положил при проведении код или пакет без строк
		return NewDict("rows", NewDict("k", "code", "text", s.Name), "cols", NewDict())
	case "sub":
		parts := e.LinSelect(s.Query, plin, temps)
		return NewDict("rows", dictGet(parts[0], "rows"), "cols", dictGet(parts[0], "cols").(*Dict).Copy(),
			"temp", linParts(parts))
	case "meta":
		m := s.Meta
		own := m.Kind == e.Meta.Kind && py.Lower(m.Name) == mvLowName(e.Meta)
		if own && m.Sub != "" {
			return NewDict("rows", NewDict("k", "ts", "ts", e.linTsName(m.Sub)), "cols", NewDict(), "own", m.Sub)
		}
		if own {
			return NewDict("rows", NewDict("k", "doc"), "cols", NewDict(), "own", "")
		}
		var bits []string
		for _, x := range []string{m.Kind, m.Name, m.Sub} {
			if x != "" {
				bits = append(bits, x)
			}
		}
		return NewDict("rows", NewDict("k", "base", "text", strings.Join(bits, ".")), "cols", NewDict())
	case "param":
		// таблица-параметр: её строки собрал код проведения
		return NewDict("rows", NewDict("k", "code", "text", s.Name), "cols", NewDict())
	}
	text := s.Name
	if text == "" {
		text = s.Kind
	}
	return NewDict("rows", NewDict("k", "base", "text", text), "cols", NewDict())
}

// linTsName – lin_ts_name: имя табличной части документа, как в метаданных (нет – как написано).
func (e *Engine) linTsName(ts string) string {
	low := py.Lower(ts)
	for _, n := range e.Meta.TS.Keys() {
		if py.Lower(n) == low {
			return n
		}
	}
	return ts
}

// linField – lin_field: Колонка источника → источник значения; реквизит ссылки через точку (deref) – данные базы.
func (e *Engine) linField(src *Dict, field string, deref []any) *Dict {
	low := py.Lower(field)
	var got *Dict
	if own, ok := src.Get("own"); ok {
		switch ownTs, _ := own.(string); {
		case low == "ссылка" || low == "ref":
			got = NewDict("k", "self")
		case ownTs != "":
			name := field
			if ts, ok := e.Meta.TS.Get(e.linTsName(ownTs)); ok && ts != nil {
				for _, n := range ts.Cols.Keys() {
					if py.Lower(n) == low {
						name = n
						break
					}
				}
			}
			got = NewDict("k", "col", "ts", e.linTsName(ownTs), "name", name)
		default:
			name := field
			for _, n := range e.Meta.Attrs.Keys() {
				if py.Lower(n) == low {
					name = n
					break
				}
			}
			got = NewDict("k", "attr", "name", name)
		}
	} else {
		if o, ok := dictGet(src, "cols").(*Dict).Get(low); ok && truthy(o) {
			got = o.(*Dict)
		} else {
			rows := dictGet(src, "rows").(*Dict)
			rk := dictGet(rows, "k")
			if rk == "base" || rk == "code" {
				got = NewDict("k", rk, "text", field)
				if t := dictGet(rows, "text"); truthy(t) {
					got.Set("tab", t)
				}
			} else {
				got = NewDict("k", "expr", "text", field)
			}
		}
	}
	if len(deref) > 0 && dictGet(got, "k") == "self" && len(deref) == 1 {
		// реквизит самого документа через его ссылку (ТабЧасть.Ссылка.Дата) – реквизит шапки
		d0, _ := deref[0].(string)
		low := py.Lower(d0)
		switch low {
		case "date":
			low = "дата"
		case "number":
			low = "номер"
		case "posted":
			low = "проведен"
		}
		names := append(append([]string{}, e.Meta.Attrs.Keys()...), "Дата", "Номер", "Проведен")
		var name any = deref[0]
		for _, n := range names {
			if py.Lower(n) == low {
				name = n
				break
			}
		}
		return NewDict("k", "attr", "name", name)
	}
	if len(deref) > 0 {
		return NewDict("k", "base", "of", got, "path", deref)
	}
	return got
}

// linExprs – [lin_expr(x) for x in xs].
func (e *Engine) linExprs(xs []base.Value, scope *py.Dict[string, *Dict], one *Dict, plin *py.Dict[string, *Dict]) []any {
	out := make([]any, 0, len(xs))
	for _, x := range xs {
		t, _ := x.(base.Tuple)
		out = append(out, e.linExpr(t, scope, one, plin))
	}
	return out
}

// linExpr – lin_expr: Выражение запроса → источник значения.
func (e *Engine) linExpr(x base.Tuple, scope *py.Dict[string, *Dict], one *Dict, plin *py.Dict[string, *Dict]) *Dict {
	sub := func(i int) *Dict {
		t, _ := x[i].(base.Tuple)
		return e.linExpr(t, scope, one, plin)
	}
	k := mvKind(x)
	switch k {
	case "path":
		t, _ := x[1].(base.Tuple)
		bits := make([]any, len(t))
		strs := make([]string, len(t))
		for i, b := range t {
			bits[i] = b
			strs[i], _ = b.(string)
		}
		src, ok := scope.Get(py.Lower(strs[0]))
		if ok && src != nil && len(bits) > 1 {
			return e.linField(src, strs[1], bits[2:])
		}
		if one != nil {
			return e.linField(one, strs[0], bits[1:])
		}
		return NewDict("k", "expr", "text", strings.Join(strs, "."))
	case "par":
		name, _ := x[1].(string)
		if got, ok := plin.Get(name); ok && got != nil && got.Len() > 0 {
			return got
		}
		return NewDict("k", "param", "name", x[1])
	case "lit":
		// значение перечисления – и его перечисление: слой называет значение синонимом
		t, _ := x[1].(base.Tuple)
		out := NewDict("k", "const", "text", linLitText(t))
		if t[0] == "value" {
			if bits := strings.Split(linStr(t[1]), "."); len(bits) == 3 && bits[1] != "" &&
				(py.Lower(bits[0]) == "перечисление" || py.Lower(bits[0]) == "enum") {
				out.Set("enum", bits[1])
			}
		}
		return out
	case "case":
		var subj *Dict
		if x[1] != nil {
			subj = sub(1)
		}
		cases := []any{}
		ws, _ := x[2].(base.Tuple)
		for _, w := range ws {
			cv, _ := w.(base.Tuple)
			c, _ := cv[0].(base.Tuple)
			v, _ := cv[1].(base.Tuple)
			cond := e.linExpr(c, scope, one, plin)
			if subj != nil {
				cond = NewDict("k", "cmp", "op", "=", "of", []any{subj, cond})
			}
			cases = append(cases, NewDict("if", cond, "then", e.linExpr(v, scope, one, plin)))
		}
		var els *Dict
		if x[3] != nil {
			els = sub(3)
		} else {
			els = NewDict("k", "const", "text", "NULL")
		}
		return NewDict("k", "case", "cases", cases, "else", els)
	case "and", "or":
		return NewDict("k", k, "of", e.linExprs(x[1:], scope, one, plin))
	case "not":
		return NewDict("k", "not", "of", []any{sub(1)})
	case "cmp":
		return NewDict("k", "cmp", "op", x[1], "of", []any{sub(2), sub(3)})
	case "in":
		items, _ := x[2].(base.Tuple)
		of := append([]any{sub(1)}, e.linExprs(items, scope, one, plin)...)
		return NewDict("k", "in", "not", truthy(x[3]), "of", of)
	case "op":
		return NewDict("k", "calc", "op", x[1], "of", []any{sub(2), sub(3)})
	case "neg":
		return NewDict("k", "calc", "op", "−", "of", []any{sub(1)})
	case "fn":
		as, _ := x[2].(base.Tuple)
		args := e.linExprs(as, scope, one, plin)
		if (x[1] == "естьnull" || x[1] == "isnull") && len(args) > 0 {
			return args[0].(*Dict) // ЕСТЬNULL(поле, по умолчанию) – значение поля
		}
		return NewDict("k", "fn", "fn", x[1], "of", args)
	case "agg":
		of := []any{}
		if a, ok := x[3].(base.Tuple); ok && len(a) > 0 {
			of = append(of, e.linExpr(a, scope, one, plin))
		}
		fn, _ := x[1].(string)
		return NewDict("k", "agg", "fn", fn, "of", of)
	case "cast":
		return sub(1)
	case "attr":
		b := sub(1)
		fs, _ := x[2].(base.Tuple)
		return NewDict("k", "base", "of", b, "path", []any(fs))
	case "unit":
		return NewDict("k", "unit", "text", x[1]) // единица периода функции дат: ДЕНЬ, МЕСЯЦ
	case "isnull":
		op := "="
		if truthy(x[2]) {
			op = "<>"
		}
		return NewDict("k", "cmp", "op", op, "of", []any{sub(1), NewDict("k", "const", "text", "NULL")})
	case "refs":
		return NewDict("k", "refs", "of", []any{sub(1)}, "text", x[2]) // x ССЫЛКА Документ.Имя
	}
	return NewDict("k", "expr")
}

// linSelfFilter – lin_self_filter: Условие ГДЕ – отбор строк самого документа по его ссылке («Т.Ссылка = &Ссылка»):
// аналитику не интересно.
func (e *Engine) linSelfFilter(w base.Tuple, scope *py.Dict[string, *Dict], one *Dict, plin *py.Dict[string, *Dict]) bool {
	var a, b *Dict
	switch mvKind(w) {
	case "cmp":
		if w[1] != "=" {
			return false
		}
		x2, _ := w[2].(base.Tuple)
		x3, _ := w[3].(base.Tuple)
		a, b = e.linExpr(x2, scope, one, plin), e.linExpr(x3, scope, one, plin)
	case "in":
		items, _ := w[2].(base.Tuple)
		if len(items) != 1 {
			return false
		}
		x1, _ := w[1].(base.Tuple)
		x0, _ := items[0].(base.Tuple)
		a, b = e.linExpr(x1, scope, one, plin), e.linExpr(x0, scope, one, plin)
	default:
		return false
	}
	return dictGet(a, "k") == "self" || dictGet(b, "k") == "self"
}

// linConj – _conj: условие → его части по И.
func linConj(w base.Tuple) []base.Tuple {
	if len(w) == 0 {
		return nil
	}
	if mvKind(w) == "and" {
		var out []base.Tuple
		for _, y := range w[1:] {
			t, _ := y.(base.Tuple)
			out = append(out, linConj(t)...)
		}
		return out
	}
	return []base.Tuple{w}
}

// linLitText – _lit_text: Литерал запроса словами: ЗНАЧЕНИЕ(Перечисление.Статусы.Подтвержден) – «Подтвержден».
func linLitText(lit base.Tuple) string {
	kind, _ := lit[0].(string)
	switch kind {
	case "value":
		s, _ := lit[1].(string)
		return s[strings.LastIndex(s, ".")+1:]
	case "undef":
		return "Неопределено"
	case "null":
		return "NULL"
	case "bool":
		if truthy(lit[1]) {
			return "Истина"
		}
		return "Ложь"
	case "num":
		if f, ok := lit[1].(float64); ok && py.IsInteger(f) {
			return py.Str(py.ToInt(f))
		}
		return linStr(lit[1])
	case "str":
		s, _ := lit[1].(string)
		return "«" + s + "»"
	}
	if len(lit) > 1 {
		return linStr(lit[1])
	}
	return kind
}

// linStr – str(x) литерала: строка – она сама, число – как у Python.
func linStr(x base.Value) string {
	if s, ok := x.(string); ok {
		return s
	}
	return py.Str(x)
}
