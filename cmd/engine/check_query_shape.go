// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Строение текста запроса в коде: что 1С не выполнит, хотя текст разобран.
package main

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/py"
)

// Проба 1С 8.3.27 (10.11, внешнее соединение): на Запрос.Выполнить – исключение, модуль при этом компилируется:
// разное число полей в частях ОБЪЕДИНИТЬ (и во вложенном запросе, и в третьей части) – «Different numbers of fields in
// combined queries»; один псевдоним у двух полей части (с КАК и без, без учёта регистра; в любой части объединения) или
// у двух источников – «Duplicate alias»; ПОМЕСТИТЬ во временную таблицу, которую пакет уже поместил и не уничтожил, –
// «Temporary table already exists». Без ошибки: «*» в части объединения, поле без псевдонима и поле «КАК» с его
// именем («Т.А, 2 КАК А»), явный псевдоним источника, равный неявному другого («(...) КАК Валюты, Справочник.Валюты»:
// неявный – полное имя), ПОМЕСТИТЬ после УНИЧТОЖИТЬ. Без менеджера временных таблиц: таблица, которой пакет не
// помещал или помещает позже, и таблица без вида («Валюты» вместо «Справочник.Валюты», 11.11) – «Table not found»;
// УНИЧТОЖИТЬ таблицы, которой нет, и запрос из одного ПОМЕСТИТЬ (Выполнить и ВыполнитьПакет; пакет, где ПОМЕСТИТЬ не
// один или есть другие запросы, – без ошибки) – «Temporary table manager is not set». Запятая перед соединением
// («КАК Т, ВНУТРЕННЕЕ СОЕДИНЕНИЕ ...») – без ошибки (11.11).

// queryShape – что 1С не выполнит в тексте запроса q, который разобран (querySyntax пуст): первая находка; "" – нет.
// Запрос пакета, который разбор не берёт, не судим, и что он поместил – неизвестно. mgr – у запроса может быть
// менеджер временных таблиц (процедура о нём пишет): тогда таблицы, которых пакет не помещал, могут быть из других
// запросов – не судим.
func queryShape(q string, mgr bool) string {
	stmts := dcs.Statements(q)
	sels := make([]*base.QQuery, len(stmts))
	all := map[string]bool{} // что пакет помещает где угодно
	known := true            // все запросы пакета разобраны: что он помещает, известно
	for i, s := range stmts {
		if !s.Drop {
			if sels[i] = dcs.Select(s.Text, s.Strings); sels[i] == nil {
				known = false
			} else if sels[i].Into != "" {
				all[py.Lower(sels[i].Into)] = true
			}
		}
	}
	judge := known && !mgr // таблица, которой пакет не помещал, – «Table not found»
	if judge && len(stmts) == 1 && sels[0] != nil && sels[0].Into != "" {
		return "запрос из одного ПОМЕСТИТЬ «" + sels[0].Into + "» без менеджера временных таблиц"
	}
	temps := map[string]bool{} // временные таблицы, которые пакет поместил и не уничтожил
	for i, s := range stmts {
		if s.Drop {
			if f := strings.Fields(s.Text); len(f) > 0 {
				name := f[len(f)-1]
				if judge && !temps[py.Lower(name)] && !all[py.Lower(name)] {
					return "УНИЧТОЖИТЬ «" + name + "»: пакет её не помещает (и менеджера временных таблиц у запроса нет)"
				}
				delete(temps, py.Lower(name))
			}
			continue
		}
		sel := sels[i]
		if sel == nil {
			clear(temps)
			continue
		}
		if e := qShapeOf(sel); e != "" {
			return e
		}
		if judge {
			for _, t := range qTempsRead(sel) {
				switch low := py.Lower(t); {
				case temps[low]:
				case all[low]:
					return "временная таблица «" + t + "» читается раньше, чем пакет её помещает"
				default:
					return "временной таблицы «" + t + "» нет: пакет её не помещает (и менеджера временных таблиц у запроса нет)"
				}
			}
		}
		if sel.Into != "" && !sel.Append {
			low := py.Lower(sel.Into)
			if temps[low] {
				return "временная таблица «" + sel.Into + "» помещается второй раз (без УНИЧТОЖИТЬ)"
			}
			temps[low] = true
		}
	}
	return ""
}

// qJoinWords – слово соединения: «КАК Т, ВНУТРЕННЕЕ СОЕДИНЕНИЕ ...» 1С выполняет, а разбор кладёт слово таблицей
var qJoinWords = map[string]bool{"внутреннее": true, "левое": true, "правое": true, "полное": true, "inner": true,
	"left": true, "right": true, "full": true}

// qTempsRead – временные таблицы, которые читает запрос sel (источники частей, вложенных запросов и «В (ВЫБРАТЬ ...)»),
// по порядку, без повторов, как в тексте.
func qTempsRead(sel *base.QQuery) []string {
	var out []string
	seen := map[string]bool{}
	var query func(q *base.QQuery)
	var expr func(x base.Value)
	var srcs func(ss []*base.QSrc)
	srcs = func(ss []*base.QSrc) {
		for _, s := range ss {
			switch s.Kind {
			case "temp":
				if !seen[s.Name] && !qJoinWords[s.Name] {
					seen[s.Name] = true
					out = append(out, s.Name)
				}
			case "sub":
				query(s.Query)
			case "nest":
				srcs(s.From)
			}
			expr(s.On)
		}
	}
	expr = func(x base.Value) {
		switch t := x.(type) {
		case *base.QQuery:
			query(t)
		case base.Tuple:
			for _, y := range t {
				expr(y)
			}
		case base.QCols:
			expr(t.Tuple())
		}
	}
	query = func(q *base.QQuery) {
		for _, part := range q.Parts {
			srcs(part.From)
			for _, c := range part.Cols {
				expr(c)
			}
			expr(part.Where)
			expr(part.Having)
		}
	}
	query(sel)
	return out
}

// qShapeOf – разное число полей в частях объединения, повтор псевдонима поля или источника и поле вне группировки
// (qGroupErr) в запросе sel и его вложенных запросах.
func qShapeOf(sel *base.QQuery) string {
	star := slices.ContainsFunc(sel.Parts, func(part *base.QPart) bool {
		return slices.ContainsFunc(part.Cols, func(c base.Tuple) bool { return c[0] == "star" })
	})
	for _, part := range sel.Parts[min(1, len(sel.Parts)):] {
		if n := len(sel.Parts[0].Cols); !star && len(part.Cols) != n {
			return "разное число полей в частях ОБЪЕДИНИТЬ (" + strconv.Itoa(n) + " и " + strconv.Itoa(len(part.Cols)) + ")"
		}
	}
	for _, part := range sel.Parts {
		seen := map[string]bool{}
		for _, c := range part.Cols {
			if a, ok := c[1].(string); ok && c[0] == "col" {
				if low := py.Lower(a); seen[low] {
					return "псевдоним поля «" + a + "» повторяется"
				} else {
					seen[low] = true
				}
			}
			if e := qShapeIn(c); e != "" {
				return e
			}
		}
		if e := qShapeSrcs(base.QFlat(part.From)); e != "" {
			return e
		}
		var order []base.QOrder // УПОРЯДОЧИТЬ ПО объединения – по колонкам результата, не части
		if len(sel.Parts) == 1 {
			order = sel.Order
		}
		if e := qGroupErr(part, order); e != "" {
			return e
		}
		for _, x := range append([]base.Tuple{part.Where, part.Having}, part.Group...) {
			if e := qShapeIn(x); e != "" {
				return e
			}
		}
	}
	return ""
}

// qShapeSrcs – повтор явного псевдонима источников srcs части (неявный – полное имя таблицы; разбор кладёт вместо него
// последнее слово имени, поэтому псевдоним, равный ему, не судим) и вложенные запросы источников.
func qShapeSrcs(srcs []*base.QSrc) string {
	seen := map[string]bool{}
	for _, s := range srcs {
		if s.Kind == "sub" {
			if e := qShapeOf(s.Query); e != "" {
				return e
			}
		}
		if e := qShapeIn(s.On); e != "" {
			return e
		}
		def := s.Name // временная таблица, параметр
		if s.Kind == "meta" {
			def = s.Meta.Name
			if s.Meta.Sub != "" {
				def = s.Meta.Sub
			}
		}
		if s.Alias == "" || s.Kind != "sub" && s.Alias == py.Lower(def) {
			continue
		}
		if seen[s.Alias] {
			return "псевдоним источника «" + s.Alias + "» повторяется"
		}
		seen[s.Alias] = true
	}
	return ""
}

// qShapeIn – вложенные запросы выражения x («В (ВЫБРАТЬ ...)»).
func qShapeIn(x base.Value) string {
	switch t := x.(type) {
	case *base.QQuery:
		return qShapeOf(t)
	case base.Tuple:
		for _, y := range t {
			if e := qShapeIn(y); e != "" {
				return e
			}
		}
	case base.QCols:
		return qShapeIn(t.Tuple())
	}
	return ""
}
