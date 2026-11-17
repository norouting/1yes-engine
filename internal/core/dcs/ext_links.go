// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Связи запросов для модели «Заполнить примером» сверх оракула (только Go, base.Ext; список – conform/EXT.md): запрос
// без списка полей – источники, соединения и условия.
package dcs

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	reExtFrom  = pyre.MustCompile(`(?i)(?<![\wЁё.])(?:ИЗ|FROM)(?![\wЁё])`, 0)
	reExtTail  = pyre.MustCompile(`(?i)(?<![\wЁё.])(?:СГРУППИРОВАТЬ|УПОРЯДОЧИТЬ|ИНДЕКСИРОВАТЬ|ИТОГИ|ОБЪЕДИНИТЬ|GROUP|ORDER|INDEX|TOTALS|UNION)(?![\wЁё])`, 0)
	reExtInto  = pyre.MustCompile(`(?i)(?<![\wЁё.])(?:ПОМЕСТИТЬ|INTO)\s+([^\W\d][\wЁё]*)`, 0)
	reExtSpace = pyre.MustCompile(`\s+`, 0)
)

// extLinkMax – символов одного запроса связи; extCondMax – условий отбора стороны правила связи.
const (
	extLinkMax = 1500
	extCondMax = 160
)

// ExtLinkText – запрос кода, который читает таблицы фактов, – для модели «Заполнить примером»: как код связывает
// записи. Без списка полей (только переименования путей «Т.Партия КАК ПартияПродукции» первой части – по ним видно,
// откуда поле временной таблицы), источники, соединения и условия первой части; ПОМЕСТИТЬ – имя временной таблицы.
func ExtLinkText(text string, sel *base.QQuery) string {
	m := Mask(text) // та же длина, внутри скобок – пробелы: ключевые слова верхнего уровня
	f := reExtFrom.Search(m)
	if f == nil {
		return ""
	}
	end := len(text)
	if t := reExtTail.Search(m[f.End(0):]); t != nil {
		end = f.End(0) + t.Start(0)
	}
	var b strings.Builder
	if into := reExtInto.Search(m[:f.Start(0)]); into != nil {
		b.WriteString("ПОМЕСТИТЬ " + into.Group(1) + " ")
	}
	var ren []string
	if sel != nil && len(sel.Parts) > 0 {
		for _, c := range sel.Parts[0].Cols {
			if len(c) < 3 || c[0] != "col" {
				continue
			}
			alias, _ := c[1].(string)
			x, _ := c[2].(base.Tuple)
			if alias == "" || len(x) < 2 || x[0] != "path" {
				continue
			}
			p, _ := x[1].(base.Tuple)
			var parts []string
			for _, y := range p {
				if s, ok := y.(string); ok {
					parts = append(parts, s)
				}
			}
			if len(parts) == 0 || py.Lower(parts[len(parts)-1]) == py.Lower(alias) {
				continue
			}
			ren = append(ren, strings.Join(parts, ".")+" КАК "+alias)
		}
	}
	if len(ren) > 0 {
		b.WriteString("ВЫБРАТЬ " + strings.Join(ren, ", ") + " ")
	}
	b.WriteString(py.Strip(reExtSpace.Sub(" ", text[f.Start(0):end], 0)))
	s := b.String()
	if py.Len(s) > extLinkMax {
		s = py.Slice(s, 0, extLinkMax) + "..."
	}
	return s
}

// ExtLinkTexts – пакет запроса → ExtLinkText каждого запроса выбора (уничтожения – нет).
func ExtLinkTexts(query string) []string {
	var out []string
	for _, st := range Statements(query) {
		if st.Drop {
			continue
		}
		if l := ExtLinkText(st.Text, Select(st.Text, st.Strings)); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// ExtQuery – запрос кода отчёта для ExtJoinRules: имя набора схемы (его строки – временная таблица с этим именем; ""
// – запрос пакета, имя – его ПОМЕСТИТЬ) и текст.
type ExtQuery struct{ Name, Text string }

// extOrig – поле временной таблицы → поле таблицы фактов, из которой его взял запрос (через цепочку временных
// таблиц), и условия отбора её записей в этом запросе.
type extOrig struct {
	table, field, cond, via string
}

// ExtJoinRules – соединения запросов кода отчёта – правилами для модели «Заполнить примером»: какие поля записей
// таблиц фактов (facts: «вид.имя» в нижнем регистре → ключ данных примера «РегистрНакопления.Имя») должны совпадать.
// Поле временной таблицы прослеживается до поля исходной записи (переименования «Т.Поле КАК Имя» и цепочки временных
// таблиц); у каждой стороны – условия отбора её записей (поле = значение, поле в (...)). Правило – если хотя бы одна
// сторона – таблица фактов прямо в этом запросе.
func ExtJoinRules(qs []ExtQuery, facts map[string]string) []string {
	type parsed struct {
		name string
		sel  *base.QQuery
	}
	var ps []parsed
	for _, q := range qs {
		for _, st := range Statements(q.Text) {
			if st.Drop {
				continue
			}
			sel := Select(st.Text, st.Strings)
			if sel == nil || len(sel.Parts) == 0 {
				continue
			}
			name := sel.Into
			if name == "" {
				name = sel.Parts[0].Into
			}
			if name == "" {
				name = q.Name
			}
			ps = append(ps, parsed{name, sel})
		}
	}
	origin := map[string]map[string]extOrig{}
	fact := func(s *base.QSrc) string {
		if s.Kind != "meta" {
			return ""
		}
		return facts[py.Lower(base.Get(base.RuKinds, s.Meta.Kind, s.Meta.Kind)+"."+s.Meta.Name)]
	}
	type sideT struct {
		o      extOrig
		direct bool
	}
	side := func(x base.Value, al map[string]*base.QSrc, conds map[string]string) (sideT, bool) {
		a, f, ok := extPathAF(x)
		if !ok {
			return sideT{}, false
		}
		s, ok := al[py.Lower(a)]
		if !ok {
			return sideT{}, false
		}
		if t := fact(s); t != "" {
			return sideT{extOrig{table: t, field: f, cond: conds[py.Lower(a)]}, true}, true
		}
		if s.Kind == "temp" {
			if o, ok := origin[py.Lower(s.Name)][py.Lower(f)]; ok {
				if o.via == "" {
					o.via = s.Name + "." + f
				}
				return sideT{o, false}, true
			}
		}
		return sideT{}, false
	}
	for range 3 { // цепочки временных таблиц – за несколько проходов
		for _, p := range ps {
			if p.name == "" {
				continue
			}
			part := p.sel.Parts[0]
			al, conds := extAliases(part), extConds(part.Where)
			m := origin[py.Lower(p.name)]
			if m == nil {
				m = map[string]extOrig{}
				origin[py.Lower(p.name)] = m
			}
			for _, c := range part.Cols {
				if len(c) < 3 || c[0] != "col" {
					continue
				}
				alias, _ := c[1].(string)
				a, f, ok := extPathAF(c[2])
				if !ok {
					continue
				}
				if alias == "" {
					alias = f
				}
				s, ok := al[py.Lower(a)]
				if !ok {
					continue
				}
				if t := fact(s); t != "" {
					m[py.Lower(alias)] = extOrig{table: t, field: f, cond: conds[py.Lower(a)]}
				} else if s.Kind == "temp" {
					if o, ok := origin[py.Lower(s.Name)][py.Lower(f)]; ok {
						m[py.Lower(alias)] = o
					}
				}
			}
		}
	}
	var out []string
	for _, p := range ps {
		for _, part := range p.sel.Parts {
			al, conds := extAliases(part), extConds(part.Where)
			var eqs []base.Tuple
			for _, s := range base.QFlat(part.From) {
				extEqs(s.On, &eqs)
			}
			extEqs(part.Where, &eqs)
			for _, e := range eqs {
				l, lok := side(e[2], al, conds)
				r, rok := side(e[3], al, conds)
				if !lok || !rok || !l.direct && !r.direct {
					continue
				}
				if !l.direct {
					l, r = r, l
				}
				if l.o.table == r.o.table && py.Lower(l.o.field) == py.Lower(r.o.field) {
					continue // та же таблица и то же поле (отбор записей по себе же) – модели ничего не говорит
				}
				rule := extOrigText(l.o) + " = " + extOrigText(r.o)
				if !slices.Contains(out, rule) {
					out = append(out, rule)
				}
			}
		}
	}
	return out
}

func extOrigText(o extOrig) string {
	s := "«" + o.table + "»"
	if c := o.cond; c != "" {
		if py.Len(c) > extCondMax {
			c = py.Slice(c, 0, extCondMax) + "..."
		}
		s += " [" + c + "]"
	}
	s += "." + o.field
	if o.via != "" {
		s += " (через " + o.via + ")"
	}
	return s
}

// extPathAF – ("path", (псевдоним, поле)) → псевдоним, поле.
func extPathAF(x base.Value) (string, string, bool) {
	t, _ := x.(base.Tuple)
	if len(t) < 2 || t[0] != "path" {
		return "", "", false
	}
	p, _ := t[1].(base.Tuple)
	if len(p) != 2 {
		return "", "", false
	}
	a, ok1 := p[0].(string)
	f, ok2 := p[1].(string)
	return a, f, ok1 && ok2
}

// extAliases – источники части запроса по псевдониму в нижнем регистре.
func extAliases(part *base.QPart) map[string]*base.QSrc {
	out := map[string]*base.QSrc{}
	for _, s := range base.QFlat(part.From) {
		if s.Alias != "" {
			out[py.Lower(s.Alias)] = s
		}
	}
	return out
}

// extEqs – равенства «путь = путь» условия (через И, без ИЛИ).
func extEqs(x base.Value, out *[]base.Tuple) {
	t, _ := x.(base.Tuple)
	if len(t) == 0 {
		return
	}
	switch t[0] {
	case "and":
		for _, y := range t[1:] {
			extEqs(y, out)
		}
	case "cmp":
		if len(t) == 4 && t[1] == "=" {
			if _, _, ok := extPathAF(t[2]); ok {
				if _, _, ok := extPathAF(t[3]); ok {
					*out = append(*out, t)
				}
			}
		}
	}
}

// extConds – условия ГДЕ по источникам: «Поле = значение», «Поле в (значения)» (через И) → псевдоним в нижнем
// регистре → текст.
func extConds(where base.Value) map[string]string {
	out := map[string]string{}
	var walk func(x base.Value)
	walk = func(x base.Value) {
		t, _ := x.(base.Tuple)
		if len(t) == 0 {
			return
		}
		add := func(a, s string) {
			if prev := out[py.Lower(a)]; prev != "" {
				s = prev + ", " + s
			}
			out[py.Lower(a)] = s
		}
		switch t[0] {
		case "and":
			for _, y := range t[1:] {
				walk(y)
			}
		case "cmp":
			if len(t) == 4 && t[1] == "=" {
				if a, f, ok := extPathAF(t[2]); ok {
					if v, ok := extLit(t[3]); ok {
						add(a, f+" = "+v)
					}
				}
				// ТИПЗНАЧЕНИЯ(Т.Поле) = ТИП(Справочник.Имя): значение поля – элемент этого справочника
				if fn, _ := t[2].(base.Tuple); len(fn) == 3 && fn[0] == "fn" && fn[1] == "типзначения" {
					if args := extArgs(fn[2]); len(args) == 1 {
						if a, f, ok := extPathAF(args[0]); ok {
							if v, ok := extTypeLit(t[3]); ok {
								add(a, f+" – "+v)
							}
						}
					}
				}
			}
		case "in":
			if len(t) >= 3 {
				if a, f, ok := extPathAF(t[1]); ok {
					if l, _ := t[2].(base.Tuple); len(l) > 0 {
						var vs []string
						for _, y := range l {
							if v, ok := extLit(y); ok {
								vs = append(vs, v)
							}
						}
						if len(vs) == len(l) {
							add(a, f+" в ("+strings.Join(vs, ", ")+")")
						}
					}
				}
			}
		}
	}
	walk(where)
	return out
}

// extLit – литерал условия ("lit", ("value", «Перечисление.Вид.Значение»)) → «Значение».
func extLit(x base.Value) (string, bool) {
	t, _ := x.(base.Tuple)
	if len(t) < 2 || t[0] != "lit" {
		return "", false
	}
	v, _ := t[1].(base.Tuple)
	if len(v) < 2 {
		return "", false
	}
	switch v[0] {
	case "value":
		s, ok := v[1].(string)
		if !ok {
			return "", false
		}
		if i := strings.LastIndexByte(s, '.'); i >= 0 {
			s = s[i+1:]
		}
		return s, true
	case "bool":
		if b, ok := v[1].(bool); ok {
			if b {
				return "Истина", true
			}
			return "Ложь", true
		}
	}
	return "", false
}

// extArgs – аргументы вызова функции в разборе запроса.
func extArgs(x base.Value) []base.Value {
	switch a := x.(type) {
	case []base.Value:
		return a
	case base.Tuple:
		return []base.Value(a)
	}
	return nil
}

// extTypeLit – ТИП(Справочник.Имя) в разборе запроса → «Справочник.Имя».
func extTypeLit(x base.Value) (string, bool) {
	t, _ := x.(base.Tuple)
	if len(t) < 2 || t[0] != "lit" {
		return "", false
	}
	v, _ := t[1].(base.Tuple)
	if len(v) < 2 || v[0] != "type" {
		return "", false
	}
	s, ok := v[1].(string)
	return s, ok
}
