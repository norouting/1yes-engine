// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package base

import (
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
)

// Формат даты (русская локализация): ДФ – числовые части (yyyy, yy, MM, M, dd, d, HH, H, hh, h, mm, m, ss, s) и знаки
// между ними; ДЛФ – Д («dd.MM.yyyy»), В («H:mm:ss»), ДВ (то и другое через пробел); пустая дата – ДП (нет – пустая
// строка). У Python дата в Формат – неизвестно: строковый порядок операции взаиморасчётов ERP
// («Формат(Дата, "ДФ=yyyyMMddHHmmss")» в ОперативныеВзаиморасчетыСервер.Порядок) был неизвестен, и колонки
// ПорядокОперации, ПорядокЗачетаПоДатеПлатежа шли допущением «пустая строка» (замер регресса исполнителем 16.11: 232
// поля записей). Названия месяцев и дней (MMM, dddd, ДЛФ=ДД), текст в кавычках, ДФ вместе с ДЛФ, ни того ни другого –
// неизвестно.

// extFmtDateKeys – параметры формата даты по-русски (английские – DF, DLF, DE).
var extFmtDateKeys = map[string]string{"дф": "дф", "df": "дф", "длф": "длф", "dlf": "длф", "дп": "дп", "de": "дп",
	"л": "л", "l": "л"}

// extFormatDate – Формат даты d по параметрам p (fmtParams); ok=false – неизвестно.
func extFormatDate(d *Date, p *py.Dict[string, string]) (Value, bool) {
	q := map[string]string{}
	for _, k := range p.Keys() {
		ru, ok := extFmtDateKeys[k]
		if !ok {
			return nil, false
		}
		q[ru], _ = p.Get(k)
	}
	if d.S == EmptyDate.S {
		return q["дп"], true
	}
	df, hasDF := q["дф"]
	dlf, hasDLF := q["длф"]
	switch {
	case hasDF && hasDLF:
		return nil, false
	case hasDLF:
		switch py.Lower(py.Strip(dlf)) {
		case "д":
			df = "dd.MM.yyyy"
		case "в":
			df = "H:mm:ss"
		case "дв":
			df = "dd.MM.yyyy H:mm:ss"
		default:
			return nil, false
		}
	case !hasDF:
		return nil, false // без ДФ и ДЛФ – представление даты: как у порта
	}
	if len(d.S) != 14 {
		return nil, false
	}
	n := func(a, b int) int {
		v, _ := strconv.Atoi(d.S[a:b])
		return v
	}
	year, month, day, hour, minute, sec := n(0, 4), n(4, 6), n(6, 8), n(8, 10), n(10, 12), n(12, 14)
	pad := func(v, w int) string {
		s := strconv.Itoa(v)
		for len(s) < w {
			s = "0" + s
		}
		return s
	}
	var b strings.Builder
	rs := []rune(df)
	for i := 0; i < len(rs); {
		c := rs[i]
		j := i
		for j < len(rs) && rs[j] == c {
			j++
		}
		run := j - i
		switch c {
		case 'y':
			switch run {
			case 4:
				b.WriteString(pad(year, 4))
			case 2:
				b.WriteString(pad(year%100, 2))
			default:
				return nil, false
			}
		case 'M', 'd', 'H', 'h', 'm', 's':
			if run > 2 {
				return nil, false
			}
			v := map[rune]int{'M': month, 'd': day, 'H': hour, 'm': minute, 's': sec}[c]
			if c == 'h' {
				v = hour % 12
				if v == 0 {
					v = 12
				}
			}
			b.WriteString(pad(v, run))
		default:
			if c == '\'' || c == '"' || py.IsWord(c) {
				return nil, false // текст в кавычках, другие буквы формата (MMM, dddd, q, tt ...)
			}
			b.WriteString(string(rs[i:j]))
		}
		i = j
	}
	return b.String(), true
}
