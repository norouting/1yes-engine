// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/inputs.py
//
// Параметры формы: что код при открытии прочитал (canvas.form_inputs) – для панели лаборатории и для агента.
// Параметры, заданные в лаборатории, лежат в <холст>.meta.json отдельно от спецификации холста (lab); null – убрать
// значение сценария. ApplyLab накладывает их на спецификацию для пересборки.
package forms

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
)

var (
	objPrefixes = []string{"объект.", "object.", "запись.", "record."}
	prefixRU    = [][2]string{{"parameters.", "параметры."}, {"constants.", "константы."}}
)

// DataKey – data_key: ключ данных сценария для сравнения: без «Объект.», префиксы параметров и констант – по-русски.
func DataKey(key any) string {
	k := lower(strip(pyStr(key)))
	for _, p := range objPrefixes {
		k = strings.TrimPrefix(k, p)
	}
	for _, p := range prefixRU {
		if strings.HasPrefix(k, p[0]) {
			k = p[1] + k[len(p[0]):]
		}
	}
	return k
}

// pyInt – int(v): число – отбросить дробную часть, строка – десятичное целое (ValueError).
func pyInt(v any) int {
	switch x := v.(type) {
	case string:
		s := strings.ReplaceAll(strip(x), "_", "")
		n, err := strconv.Atoi(s)
		if err != nil {
			py.Throw("ValueError", "invalid literal for int() with base 10: "+py.ReprStr(x))
		}
		return n
	case nil:
		py.Throw("TypeError", "int() argument must be a string, a bytes-like object or a real number, not 'NoneType'")
	}
	return truncInt(num(v))
}

// ApplyLab – apply_lab: спецификация холста + параметры лаборатории → спецификация для пересборки (копия).
func ApplyLab(cspec D, lab D) D {
	cs := deepcopy(cspec).(D)
	if lab == nil {
		lab = newD()
	}
	fo := dcopy(orD(get(cs, "functional_options")))
	for k, v := range orD(get(lab, "functional_options")).All() {
		if v == nil {
			fo.Delete(k)
		} else {
			fo.Set(k, truthy(v))
		}
	}
	if fo.Len() > 0 {
		cs.Set("functional_options", fo)
	} else {
		cs.Delete("functional_options")
	}
	forms := asL(idx(cs, "forms"))
	for key, ov := range orD(get(lab, "forms")).All() {
		i := pyInt(key)
		if !(0 <= i && i < forms.Len()) || has((*forms)[i], "spec") {
			continue
		}
		f := (*forms)[i].(D)
		over := ov.(D)
		if over.Has("existing") {
			if truthy(idx(over, "existing")) {
				f.Set("existing", true)
			} else {
				f.Delete("existing")
			}
		}
		if gt(over, "data") {
			data := dcopy(orD(get(f, "data")))
			for k, v := range idx(over, "data").(D).All() {
				for _, old := range data.Keys() {
					if DataKey(old) == DataKey(k) {
						data.Delete(old)
					}
				}
				if v != nil {
					data.Set(k, v)
				}
			}
			if data.Len() > 0 {
				f.Set("data", data)
			} else {
				f.Delete("data")
			}
		}
		if over.Has("rights") {
			if gt(over, "rights") {
				f.Set("rights", idx(over, "rights"))
			} else {
				f.Delete("rights")
			}
		}
		if over.Has("width") {
			if gt(over, "width") {
				f.Set("width", pyInt(idx(over, "width")))
			} else {
				f.Delete("width")
			}
		}
	}
	return cs
}

func rankLess(a, b D) bool {
	ka := []any{!gt(a, "forked"), -(pyLen(or(get(a, "affects"), newL())) + num(or(get(a, "elements"), 0)).Int()),
		!gt(a, "cond"), num(getOr(a, "reads", 0)).Neg().V, getOr(a, "name", "")}
	kb := []any{!gt(b, "forked"), -(pyLen(or(get(b, "affects"), newL())) + num(or(get(b, "elements"), 0)).Int()),
		!gt(b, "cond"), num(getOr(b, "reads", 0)).Neg().V, getOr(b, "name", "")}
	return tupleLess(ka, kb)
}

// tupleLess – сравнение кортежей Python (bool, числа, строки).
func tupleLess(a, b []any) bool {
	for i := range a {
		if i >= len(b) {
			return false
		}
		c := cmpAny(a[i], b[i])
		if c != 0 {
			return c < 0
		}
	}
	return len(a) < len(b)
}

func cmpAny(a, b any) int {
	if x, ok := numOf(a); ok {
		if y, ok := numOf(b); ok {
			switch {
			case x.V < y.V:
				return -1
			case x.V > y.V:
				return 1
			}
			return 0
		}
	}
	if x, ok := a.(string); ok {
		if y, ok := b.(string); ok {
			return strings.Compare(x, y)
		}
	}
	if pyEq(a, b) {
		return 0
	}
	py.Throw("TypeError", "'<' not supported between instances of '"+typeName(a)+"' and '"+typeName(b)+"'")
	return 0
}

// Summary – summary: одна строка – сколько параметров какого вида и сколько из них решали ветки по неизвестному.
func Summary(inp D) string {
	if !truthy(inp) {
		return "параметры не собраны"
	}
	part := func(title, key, extra string) string {
		rows := items(or(get(inp, key), newL()))
		forked := 0
		for _, r := range rows {
			if truthy(get(r, "forked")) {
				forked++
			}
		}
		s := fmt.Sprintf("%s %d", title, len(rows))
		if forked > 0 {
			s += fmt.Sprintf(" (развилок %d)", forked)
		}
		return s + extra
	}
	fo := items(or(get(inp, "fo"), newL()))
	foExtra := ""
	if len(fo) > 0 {
		n := 0
		for _, r := range fo {
			if truthy(get(r, "reads")) {
				n++
			}
		}
		foExtra = fmt.Sprintf(", из них кодом %d", n)
	}
	parts := []string{part("опций", "fo", foExtra), part("реквизитов", "attrs", ""),
		part("параметров открытия", "params", ""), part("проверок прав", "rights", ""), part("констант", "consts", ""),
		part("параметров сеанса", "session", ""), part("запросов", "queries", ""),
		part("настроек пользователя", "stores", "")}
	mode := orD(get(inp, "mode"))
	if gt(mode, "applicable") && gt(mode, "affects") {
		parts = append(parts, fmt.Sprintf("режим «новый/записанный» решает элементов: %d", pyLen(idx(mode, "affects"))))
	}
	return strings.Join(parts, "; ")
}

var inputTitles = [][2]string{{"attrs", "Реквизиты (прочитаны до присвоения кодом)"}, {"params", "Параметры открытия"},
	{"fo", "Функциональные опции"}, {"rights", "Проверки прав"}, {"consts", "Константы"},
	{"session", "Параметры сеанса"}, {"queries", "Запросы к базе"}, {"stores", "Настройки пользователя"}}

// Listing – listing: параметры формы текстом для агента, самые решающие сверху; top=0 – все.
func Listing(inp D, top int) []string {
	var lines []string
	mode := orD(get(inp, "mode"))
	if gt(mode, "applicable") {
		m := "новый"
		if gt(mode, "existing") {
			m = "записанный"
		}
		s := fmt.Sprintf("Режим: %s объект; ссылку и ключ код читал %s раз", m, pyStr(getOr(mode, "reads", 0)))
		if gt(mode, "affects") {
			s += fmt.Sprintf(", решает элементов: %d", pyLen(idx(mode, "affects")))
		}
		lines = append(lines, s)
	}
	for _, kt := range inputTitles {
		key, title := kt[0], kt[1]
		var rows []D
		for _, r := range items(or(get(inp, key), newL())) {
			rows = append(rows, r.(D))
		}
		slices.SortStableFunc(rows, func(a, b D) int {
			if rankLess(a, b) {
				return -1
			}
			if rankLess(b, a) {
				return 1
			}
			return 0
		})
		if len(rows) == 0 {
			continue
		}
		lines = append(lines, fmt.Sprintf("%s: %d", title, len(rows)))
		lim := len(rows)
		if top > 0 && top < lim {
			lim = top
		}
		for _, r := range rows[:lim] {
			val := get(r, "value")
			yes, no := "вкл", "выкл"
			if key == "rights" {
				yes, no = "да", "нет"
			}
			switch v := val.(type) {
			case D:
				val = get(v, "text")
			case string:
			default:
				switch {
				case val == true:
					val = yes
				case val == false:
					val = no
				case key == "rights" || key == "consts":
					val = "неизвестно"
				default:
					val = nil
				}
			}
			var flags []string
			if gt(r, "forked") {
				flags = append(flags, "развилка")
			}
			if gt(r, "cond") {
				flags = append(flags, "в условии")
			}
			if gt(r, "set_by_code") {
				flags = append(flags, "код тоже присваивает")
			}
			aff := items(or(get(r, "affects"), newL()))
			s := "  " + pyStr(or(get(r, "path"), idx(r, "name")))
			if val != nil {
				s += " = " + pyStr(val)
			}
			if gt(r, "source") {
				s += " [" + pyStr(idx(r, "source")) + "]"
			}
			if gt(r, "elements") {
				s += " · элементов формы " + pyStr(idx(r, "elements"))
			}
			s += " · чтений " + pyStr(getOr(r, "reads", 0))
			if len(flags) > 0 {
				s += " · " + strings.Join(flags, ", ")
			}
			if len(aff) > 0 {
				var as []string
				for _, a := range aff[:min(5, len(aff))] {
					as = append(as, sadd(a, ""))
				}
				s += " · влияет: " + strings.Join(as, ", ")
				if len(aff) > 5 {
					s += fmt.Sprintf(" и ещё %d", len(aff)-5)
				}
			}
			lines = append(lines, s)
		}
		if top > 0 && len(rows) > top {
			lines = append(lines, fmt.Sprintf("  \u2026 ещё %d (--all)", len(rows)-top))
		}
	}
	unknown := items(or(get(inp, "unknown"), newL()))
	if len(unknown) > 0 {
		var us []string
		for _, u := range unknown[:min(12, len(unknown))] {
			us = append(us, sadd(u, ""))
		}
		s := fmt.Sprintf("Видимость не вычислена: %d – ", len(unknown)) + strings.Join(us, ", ")
		if len(unknown) > 12 {
			s += fmt.Sprintf(" и ещё %d", len(unknown)-12)
		}
		lines = append(lines, s)
	}
	return lines
}
