// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Поле вне группировки в тексте запроса: 1С разбирает текст, а выполнить не может.
package main

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Проба 1С 8.3.27 (10.11, внешнее соединение): в части с СГРУППИРОВАТЬ ПО или с агрегатной функцией в выборке поле
// выборки, ИМЕЮЩИЕ и УПОРЯДОЧИТЬ ПО вне агрегатной функции, которого нет в группировке, – «Field is not in group» на
// Выполнить. Можно: поле группировки и выражение от него (ЕСТЬNULL(Т.Код, ""), ПРЕДСТАВЛЕНИЕ), реквизит сгруппированной
// ссылки (Т.Ссылка.Наименование при группе по Т.Ссылка), любое поле таблицы объекта при группе по её Ссылка (у
// табличной части Ссылка – владелец: поле строки – нельзя), выражение группировки целиком, константа и параметр,
// псевдоним колонки в УПОРЯДОЧИТЬ ПО, поле без псевдонима таблицы. Нельзя и равное по условию ПО поле другой таблицы
// (Б.Код при группе по Т.Код и ПО Т.Код = Б.Код), и поле, от которого сгруппировано выражение (Т.Код при группе по
// ЕСТЬNULL(Т.Код, "")).

// qGroup – группировка части: пути полей группировки (нижний регистр, с псевдонимом таблицы), выражения группировки,
// псевдонимы таблиц, сгруппированных по Ссылка (все их поля – в группе), псевдонимы таблиц части и единственный.
type qGroup struct {
	paths  [][]string
	exprs  []base.Tuple
	byRef  map[string]bool
	srcs   map[string]*base.QSrc
	single string
}

// qGroupErr – первое поле вне группировки части part (её колонки, ИМЕЮЩИЕ и order – УПОРЯДОЧИТЬ ПО запроса из одной
// части); "" – нет или часть не группируется.
func qGroupErr(part *base.QPart, order []base.QOrder) string {
	agg := false
	for _, c := range part.Cols {
		agg = agg || c[0] == "col" && qHasAgg(c[2])
	}
	if part.Group == nil && !agg {
		return ""
	}
	g := qGroup{byRef: map[string]bool{}, srcs: map[string]*base.QSrc{}}
	for _, s := range base.QFlat(part.From) {
		g.srcs[s.Alias] = s
	}
	if len(g.srcs) == 1 {
		for a := range g.srcs {
			g.single = a
		}
	}
	for _, e := range part.Group {
		if g.single == "" && qLoosePath(e, g.srcs) {
			return "" // поле группировки без таблицы при нескольких таблицах: какое – решает 1С, не судим
		}
		e = g.norm(e).(base.Tuple)
		g.exprs = append(g.exprs, e)
		if p, ok := qPathOf(e); ok {
			g.paths = append(g.paths, p)
			if s := g.srcs[p[0]]; len(p) == 2 && (p[1] == "ссылка" || p[1] == "ref") && s != nil &&
				!(s.Kind == "meta" && s.Meta.Sub != "") {
				g.byRef[p[0]] = true
			}
		}
	}
	aliases := map[string]bool{}
	for _, c := range part.Cols {
		if c[0] == "star" {
			return "" // «*» в группировке – не судим
		}
		if a, ok := c[1].(string); ok {
			aliases[py.Lower(a)] = true
		}
		if f := g.bad(c[2]); f != "" {
			return "поле «" + f + "» не в группировке и не в агрегатной функции (СГРУППИРОВАТЬ ПО)"
		}
	}
	if f := g.bad(part.Having); f != "" {
		return "поле «" + f + "» в ИМЕЮЩИЕ не в группировке и не в агрегатной функции"
	}
	for _, o := range order {
		if p, ok := qPathOf(o.E); ok && len(p) == 1 && aliases[p[0]] {
			continue
		}
		if f := g.bad(o.E); f != "" {
			return "поле «" + f + "» в УПОРЯДОЧИТЬ ПО не в группировке и не в агрегатной функции"
		}
	}
	return ""
}

// bad – первое поле выражения x (как в тексте), которого нет в группировке g; "" – всё в группе.
func (g qGroup) bad(x base.Value) string {
	t, ok := x.(base.Tuple)
	if !ok || len(t) == 0 {
		return ""
	}
	n := g.norm(t).(base.Tuple)
	for _, e := range g.exprs {
		if base.TreeEq(n, e) {
			return ""
		}
	}
	kind, named := t[0].(string)
	switch kind {
	case "agg", "lit", "par", "insub", "tsel":
		return ""
	case "path":
		p, _ := qPathOf(n)
		if len(p) < 2 || g.srcs[p[0]] == nil || g.byRef[p[0]] {
			return "" // поле без таблицы при нескольких таблицах – не судим
		}
		for _, q := range g.paths {
			if len(q) <= len(p) && strings.Join(q, ".") == strings.Join(p[:len(q)], ".") {
				return ""
			}
		}
		var names []string
		for _, s := range t[1].(base.Tuple) {
			names = append(names, s.(string))
		}
		return strings.Join(names, ".")
	}
	if named { // вид узла – первым; иначе – список (пары ВЫБОР, элементы В (...))
		t = t[1:]
	}
	for _, y := range t {
		if f := g.bad(y); f != "" {
			return f
		}
	}
	return ""
}

// norm – копия выражения x для сравнения: имена (путей, функций, значений) в нижнем регистре, кроме строк запроса; поле
// без таблицы – с единственной таблицей части.
func (g qGroup) norm(x base.Value) base.Value {
	t, ok := x.(base.Tuple)
	if !ok {
		return x
	}
	if p, ok := qPathOf(t); ok {
		if g.srcs[p[0]] == nil && g.single != "" {
			p = append([]string{g.single}, p...)
		}
		names := make(base.Tuple, len(p))
		for i, s := range p {
			names[i] = s
		}
		return base.Tuple{"path", names}
	}
	if len(t) == 2 && t[0] == "lit" {
		if inner, ok := t[1].(base.Tuple); ok && len(inner) > 0 && inner[0] == "str" {
			return t // строка запроса – с регистром
		}
	}
	out := make(base.Tuple, len(t))
	for i, y := range t {
		if s, ok := y.(string); ok {
			out[i] = py.Lower(s) // имена в 1С – без регистра: «ПУстаяСсылка», «ЕстьNull»
		} else {
			out[i] = g.norm(y)
		}
	}
	return out
}

// qPathOf – имена пути ("path", (имена...)) в нижнем регистре; ложь – не путь.
func qPathOf(x base.Value) ([]string, bool) {
	t, ok := x.(base.Tuple)
	if !ok || len(t) != 2 || t[0] != "path" {
		return nil, false
	}
	names, ok := t[1].(base.Tuple)
	if !ok || len(names) == 0 {
		return nil, false
	}
	var out []string
	for _, s := range names {
		str, ok := s.(string)
		if !ok {
			return nil, false
		}
		out = append(out, py.Lower(str))
	}
	return out, true
}

// qHasAgg – в выражении x есть агрегатная функция (не во вложенном запросе).
func qHasAgg(x base.Value) bool {
	t, ok := x.(base.Tuple)
	if !ok || len(t) == 0 {
		return false
	}
	switch t[0] {
	case "agg":
		return true
	case "insub", "tsel":
		return false
	}
	if _, named := t[0].(string); named {
		t = t[1:]
	}
	for _, y := range t {
		if qHasAgg(y) {
			return true
		}
	}
	return false
}

// qLoosePath – в выражении x есть поле без псевдонима таблицы (первое имя пути – не таблица из srcs).
func qLoosePath(x base.Value, srcs map[string]*base.QSrc) bool {
	t, ok := x.(base.Tuple)
	if !ok || len(t) == 0 {
		return false
	}
	if p, ok := qPathOf(t); ok {
		return srcs[p[0]] == nil
	}
	if t[0] == "insub" || t[0] == "tsel" {
		return false
	}
	for _, y := range t {
		if qLoosePath(y, srcs) {
			return true
		}
	}
	return false
}
