// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Параметр, который текст запроса использует (&Имя), а код значения ему не задал (УстановитьПараметр), – у 1С при
// Выполнить исключение «Не задано значение параметра». Правка, которая убрала или переименовала установку параметра
// (или добавила параметр в текст), падает у пользователя, а прогон шёл дальше: результат запроса без базы и так
// неизвестен. Поставленным считается имя, которое код ставил этому запросу на любом пути (слияние путей забывает
// ключ, который поставил один из них), а не проверяется запрос, которому код ставил параметр с неизвестным именем,
// запрос с Запрос.Параметры (что в неё вставили, неизвестно) и запрос, побывавший в неисполненном вызове (у него
// неизвестен и сам запрос). Текст, который слияние путей сделало неизвестным (часть текста с &Имя дописана в ветке по
// данным), – параметры текстов, которые код ставил этому запросу на любом пути: имя, которого код не ставил ни на
// одном, – исключение «при некоторых данных» (путь не обрывается: на другом пути текста с ним нет). Не в счёт
// параметр, который код сам убрал из текста (заглушка «ГДЕ &Условие», СтрЗаменить на условие в каждой ветке – БСП
// ВерсияИБ), и параметры прежних текстов, когда присваивание сделало текст неизвестным (какие из них в нём остались,
// неизвестно).

// extQParamAny – имя в extQParams: код ставил параметр, имя которого неизвестно.
const extQParamAny = "\x00?"

// extQParamSet – УстановитьПараметр запроса c: имя low (известно – isStr).
func (e *Engine) extQParamSet(c *base.Coll, isStr bool, low string) {
	if !isStr {
		low = extQParamAny
	}
	if e.extQParams == nil {
		e.extQParams = map[int64]map[string]bool{}
	}
	if e.extQParams[c.UID] == nil {
		e.extQParams[c.UID] = map[string]bool{}
	}
	e.extQParams[c.UID][low] = true
}

// extQTextSet – запросу c код поставил текст v вместо old: его параметры – к параметрам текстов запроса на любом
// пути; параметр old, которого в v нет, и все прежние, если v неизвестен, – не в счёт (extQGone).
func (e *Engine) extQTextSet(c *base.Coll, old, v base.Value) {
	if e.extQTexts == nil {
		e.extQTexts, e.extQGone = map[int64][]string{}, map[int64]map[string]bool{}
	}
	gone := e.extQGone[c.UID]
	if gone == nil {
		gone = map[string]bool{}
		e.extQGone[c.UID] = gone
	}
	s, ok := v.(string)
	if !ok {
		for _, name := range e.extQTexts[c.UID] {
			gone[py.Lower(name)] = true
		}
		return
	}
	names := ExtQueryParamNames(s)
	has := func(xs []string, name string) bool {
		return slices.ContainsFunc(xs, func(x string) bool { return py.Lower(x) == py.Lower(name) })
	}
	if o, ok := old.(string); ok {
		for _, name := range ExtQueryParamNames(o) {
			if !has(names, name) {
				gone[py.Lower(name)] = true
			}
		}
	}
	for _, name := range names {
		delete(gone, py.Lower(name))
		if !has(e.extQTexts[c.UID], name) {
			e.extQTexts[c.UID] = append(e.extQTexts[c.UID], name)
		}
	}
}

// ExtQueryParamNames – параметры текста запроса (&Имя) по порядку первого появления, как написаны; строки и
// комментарии текста не смотрятся, части построителя в фигурных скобках – тоже: Запрос их пропускает, и параметр в них
// значения не требует (проба 8.3.27, 09.11: «{ГДЕ (1 = &Б)}» без &Б выполняется).
func ExtQueryParamNames(text string) []string {
	var out []string
	seen := map[string]bool{}
	depth := 0 // глубина фигурных скобок
	for i := 0; i < len(text); {
		r, n := utf8.DecodeRuneInString(text[i:])
		switch {
		case r == '"': // строка: кавычка внутри – две кавычки
			i += n
			for i < len(text) {
				if text[i] == '"' {
					i++
					if i < len(text) && text[i] == '"' {
						i++
						continue
					}
					break
				}
				i++
			}
			continue
		case r == '/' && strings.HasPrefix(text[i:], "//"):
			for i < len(text) && text[i] != '\n' {
				i++
			}
			continue
		case r == '{':
			depth++
		case r == '}' && depth > 0:
			depth--
		case r == '&' && depth == 0:
			j := i + n
			for j < len(text) {
				r2, n2 := utf8.DecodeRuneInString(text[j:])
				if !py.IsWord(r2) {
					break
				}
				j += n2
			}
			if name := text[i+n : j]; name != "" && !seen[py.Lower(name)] {
				seen[py.Lower(name)] = true
				out = append(out, name)
			}
			i = j
			continue
		}
		i += n
	}
	return out
}

// extQueryParams – Выполнить (ВыполнитьПакет) запроса, параметру текста которого код значения не задал: исключение
// платформы, путь обрывается, как у 1С. Внутри Попытка – ничего (как extQuerySyntax).
func (e *Engine) extQueryParams(c *base.Coll, st *base.State) {
	if !(e.Exact && e.Trace != nil) || e.Trace.Flow != nil || e.Tries != 0 {
		return
	}
	text, ok := qText(c, st)
	set := e.extQParams[c.UID]
	if set[extQParamAny] || st.R(c).P().Has("параметры") {
		return
	}
	if !ok {
		for _, name := range e.extQTexts[c.UID] {
			if !set[py.Lower(name)] && !e.extQGone[c.UID][py.Lower(name)] {
				e.Trace.Raise(OptStr{V: "Не задано значение параметра \"" + name + "\"", Ok: true}, e.CurLine, true)
			}
		}
		return
	}
	for _, name := range ExtQueryParamNames(text) {
		if !set[py.Lower(name)] {
			t := OptStr{V: "Не задано значение параметра \"" + name + "\"", Ok: true}
			e.Trace.Raise(t, e.CurLine, false)
			panic(&base.Raise{What: t.V})
		}
	}
}
