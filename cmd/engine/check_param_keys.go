// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Помощники ключей структуры-параметра: заголовок процедуры, аргументы вызова, вызовы
// модуля (moduleStructErrs).
package main

import (
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	// qHeadSig – заголовок процедуры: имя (1), параметры (2), Экспорт (3)
	qHeadSig = pyre.MustCompile(`^\s*(?:Асинх\s+|Async\s+)?(?:Процедура|Функция|Procedure|Function)\s+(\w+)\s*\(([^)]*)\)`+
		`\s*((?:Экспорт|Export)(?![\w]))?`, pyre.I)
	// qCallName – «Имя(» без точки перед именем (имя – группа 1)
	qCallName = pyre.MustCompile(`(?<![\w.])(\w+)\s*\(`, 0)
	// qDotCall – «.Имя(»: метод объекта или процедура через ЭтотОбъект, ЭтаФорма
	qDotCall = pyre.MustCompile(`\.\s*(\w+)\s*\(`, 0)
	// qNotifyNew – код перед литералом имени процедуры «Новый ОписаниеОповещения(»
	qNotifyNew = pyre.MustCompile(`(?:^|[^\w.])(?:Новый|New)\s+(?:ОписаниеОповещения|NotifyDescription)\s*\(\s*$`, pyre.I)
	// qThisOwner – владелец процедуры оповещения – этот модуль
	qThisOwner = words("этотобъект thisobject этаформа thisform")
	// qNotifyExtra – обращение к дополнительным параметрам описания оповещения: ключи им добавляют и так
	qNotifyExtra = pyre.MustCompile(`\.\s*(?:ДополнительныеПараметры|AdditionalParameters)(?![\w])`, pyre.I)
	// qStructEmptyArg, qStructLitArg – аргумент «Новый Структура» без ключей и «Новый Структура("..."» с ключами строкой
	qStructEmptyArg = pyre.MustCompile(`^\s*(?:Новый|New)\s+(?:Структура|Structure)\s*(?:\(\s*\))?\s*$`, pyre.I)
	qStructLitArg   = pyre.MustCompile(`^\s*(?:Новый|New)\s+(?:Структура|Structure)\s*\(\s*""`, pyre.I)
	// qIdentArg – аргумент – переменная
	qIdentArg = pyre.MustCompile(`^\s*(\w+)\s*$`, 0)
	// qAtClient – директива «&НаКлиенте»: модуль формы
	qAtClient = pyre.MustCompile(`^\s*&\s*(?:НаКлиенте|AtClient)(?![\w])`, pyre.I|pyre.M)
)

// qHead – заголовок процедуры: имя, параметры (без Знач и значения по умолчанию), Экспорт.
type qHead struct {
	name   string
	params []string
	export bool
}

// qHeadOf – заголовок процедуры, которая начинается строкой a кода code (параметры – и на следующих строках, до b).
func qHeadOf(code []string, a, b int) (qHead, bool) {
	head := code[a]
	for i := a + 1; i <= b && !strings.Contains(head, ")"); i++ {
		head += " " + code[i]
	}
	m := qHeadSig.Search(head)
	if m == nil {
		return qHead{}, false
	}
	h := qHead{name: m.Group(1), export: m.Group(3) != ""}
	if py.Strip(m.Group(2)) == "" {
		return h, true
	}
	for _, p := range strings.Split(m.Group(2), ",") {
		p, _, _ = strings.Cut(p, "=")
		f := strings.Fields(p)
		if len(f) > 1 && (py.Lower(f[0]) == "знач" || py.Lower(f[0]) == "val") {
			f = f[1:]
		}
		if len(f) != 1 {
			return qHead{}, false
		}
		h.params = append(h.params, f[0])
	}
	return h, true
}

// qTopArgs – границы аргументов в s (текст между скобками вызова): по запятым вне скобок; пустой s – ни одного.
func qTopArgs(s string) [][2]int {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out [][2]int
	depth, from := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, [2]int{from, i})
				from = i + 1
			}
		}
	}
	return append(out, [2]int{from, len(s)})
}

var (
	// qNotifyVar – «Д = Новый ОписаниеОповещения» в конце текста (переменная – группа 1)
	qNotifyVar = pyre.MustCompile(`(?:^|[^\w.])(\w+)\s*=\s*(?:Новый|New)\s+(?:ОписаниеОповещения|NotifyDescription)\s*$`,
		pyre.I)
	// qNotifyArg – «Новый ОписаниеОповещения» аргументом вызова в конце текста (группа 1)
	qNotifyArg = pyre.MustCompile(`[(,]\s*((?:Новый|New)\s+(?:ОписаниеОповещения|NotifyDescription)\s*)$`, pyre.I)
	// qSafeNotify – метод платформы, который показывает диалог или зовёт оповещение: дополнительные параметры описания
	// не трогает
	qSafeNotify = pyre.MustCompile(`^(?:Показать|Show|Начать|Begin)\w*$|^(?:ВыполнитьОбработкуОповещения|`+
		`ExecuteNotifyProcessing)$`, pyre.I)
	// qCallHead – «Объект.Метод» или «Метод» перед «(» вызова (объект – группа 1, метод – 2)
	qCallHead = pyre.MustCompile(`(?:(\w+)\s*\.\s*)?(\w+)\s*$`, 0)
)

// qNotifyStays – описание оповещения, «(» которого – на байте open текста процедуры all, уходит только в методы
// платформы, которые показывают диалог или зовут оповещение (qSafeNotify, у метода объекта – объект присвоен в
// процедуре): дополнительные параметры ему не допишет ни открытая форма (ОткрытьФорму, ОписаниеОповещенияОЗакрытии),
// ни процедура этого или другого модуля. own – процедуры модуля (имя в нижнем регистре).
func qNotifyStays(all string, open int, own map[string]bool) bool {
	safe := func(p int) bool { // p – «(» вызова, аргумент которого – описание
		m := qCallHead.Search(all[:p])
		if m == nil || qSafeNotify.Search(m.Group(2)) == nil {
			return false
		}
		if m.Group(1) == "" {
			return !own[py.Lower(m.Group(2))]
		}
		return pyre.MustCompile(`(?<![\w.])`+pyre.Escape(m.Group(1))+`\s*=(?!=)`, pyre.I).Search(all) != nil
	}
	head := all[:open]
	if m := qNotifyVar.Search(head); m != nil {
		d := pyre.Escape(m.Group(1))
		if len(pyre.MustCompile(`(?<![\w.])`+d+`\s*=(?!=)`, pyre.I).FindIter(all)) != 1 {
			return false
		}
		for _, u := range pyre.MustCompile(`(?<![\w.])`+d+`(?![\w.])(?!\s*=(?!=))`, pyre.I).FindIter(all) {
			if p := qOpenParen(all, u.Start(0)); p < 0 || !safe(p) {
				return false
			}
		}
		return true
	}
	if m := qNotifyArg.Search(head); m != nil {
		p := qOpenParen(all, m.Start(1))
		return p >= 0 && safe(p)
	}
	return false
}

// qOpenParen – «(» вызова, аргументом которого стоит байт i текста s (назад до «;»); -1 – не аргумент вызова.
func qOpenParen(s string, i int) int {
	depth := 0
	for j := i - 1; j >= 0; j-- {
		switch s[j] {
		case ')':
			depth++
		case '(':
			if depth == 0 {
				return j
			}
			depth--
		case ';':
			return -1
		}
	}
	return -1
}
