// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package bsl

import (
	"strings"

	"github.com/1yes-pro/engine/internal/py"
)

// ExtOn – включено ли поведение сверх оракула (base.Ext): base импортирует bsl, поэтому флаг читается через функцию,
// которую ставит base.
var ExtOn func() bool

// extStrJoin – строка s и соседние за ней строковые литералы: 1С склеивает «"а" "б"» (и через перевод строки,
// пустую строку и комментарий, но не через строку препроцессора; в параметре по умолчанию, Возврат, аргументах –
// CheckConfig 8.3.27, пробы cprobe45–46, 01.11), а разбор Python такую процедуру не берёт («не разобрал»). Значение –
// склейка без разделителя.
func (p *parser) extStrJoin(s string) string {
	if ExtOn == nil || !ExtOn() {
		return s
	}
	for p.peek().Kind == KStr && !p.extPPBetween(p.t[p.i-1].Line, p.peek().Line) {
		s += p.next().Text
	}
	return s
}

// extPPBetween – между строками a и b модуля в тексте процедуры есть строка препроцессора: соседние строковые литералы
// через #Если и #Область 1С не склеивает – «Неопознанный оператор» (CheckConfig 8.3.27, пробы cprobe46 и cprobe50).
// Строка продолжения литерала начинается с «|», не с «#».
func (p *parser) extPPBetween(a, b int) bool {
	if b <= a+1 {
		return false
	}
	lines := strings.Split(p.src, "\n")
	for l := a + 1; l < b; l++ {
		if i := l - p.line0; i >= 0 && i < len(lines) &&
			strings.HasPrefix(strings.TrimLeftFunc(lines[i], py.IsSpace), "#") {
			return true
		}
	}
	return false
}

// extLabel – метка «~Имя:» на месте оператора: 1С берёт её началом следующего оператора, «;» за ней не нужна
// («~М:\n~Н:», «~М: А = 1» – CheckConfig 8.3.27, проба cprobe50), а разбор Python её требует и процедуру не берёт.
func (p *parser) extLabel() bool {
	if ExtOn == nil || !ExtOn() || !p.isOp("~") {
		return false
	}
	if c := p.at(p.i + 2); c.Kind != KOp || c.Text != ":" {
		return false
	}
	p.i += 3
	return true
}

// extGoto – «Перейти ~Имя» на i: переход – только метка, за ней «;» или конец блока («Перейти ~М» без «;» перед
// меткой – «Ожидается символ ';'», CheckConfig 8.3.27, пробы cprobe46 и cprobe48); разбор Python берёт всё до «;».
func (p *parser) extGoto() bool {
	if ExtOn == nil || !ExtOn() {
		return false
	}
	if c := p.at(p.i + 1); c.Kind != KOp || c.Text != "~" {
		return false
	}
	p.i += 3
	return true
}

// extNumDot – точка в конце записи целого числа t («А = 1.;», «Если А > 0. Тогда» – так пишут типовые): 1С берёт её
// частью числа (CheckConfig 8.3.27, проба cprobe50), лексер Python отдаёт её знаком, и разбор ждёт за ней имя свойства
// – такую процедуру Python не брал. «1.А» – свойство числа, как у Python (ошибку «Неправильная константа типа Число»
// даёт проверка компиляции).
func (p *parser) extNumDot(t *Token) {
	if ExtOn == nil || !ExtOn() || !p.isOp(".") || strings.Contains(t.Text, ".") || p.at(p.i+1).Kind == KID {
		return
	}
	p.i++
}
