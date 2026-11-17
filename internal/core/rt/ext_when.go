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

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Условие, под которым событие «при некоторых данных»: условие, которое данные прогона не решили, исполнитель проходит
// обеими ветками, и событие ветки – «может быть» в обоих прогонах. Правка, которая перевернула условие («Если А»
// → «Если Не А») или поменяла его, давала те же «да?» – «без изменений», хотя сообщение, запись или вызов теперь идут
// при других данных. Здесь событие несёт условия веток, под которыми оно идёт (ExtWhenKey): своё условие ветки и «Не
// (...)» условий веток выше по цепочке Если – ИначеЕсли – Иначе, от внешнего к внутреннему; служебная проверка
// «Если А <> Б Тогда А = Б» (guard) итог не меняет – без неё. Ранний выход («Если Не Заполнено Тогда Возврат;
// КонецЕсли;», «... Тогда Продолжить;»): ветка по неизвестному, которая всегда выходит, – путь дальше идёт при «Не
// (условие ветки)», до конца блока, где стоит Если (ветки, процедуры), – перевёрнутое условие выхода тоже видно.
// Только условия процедур правки (Facts.Watch): условия библиотеки, через которую идёт путь, у сторон одни, а их
// склейка у фактов со многими значениями (движения очередей интеграции) различала стороны без правки условий
// (ретро-скан Клиент1, 17176: 5 → 16 пунктов). Различие только в условиях – пункт, когда больше ничего не видно (flows).

// ExtWhenKey – ключ данных события: условия веток «при некоторых данных» текстом.
const ExtWhenKey = "ext_when"

const extWhenMost = 300 // символов условий у события: длиннее – внутренние, «... И » впереди

// extWhenHere – Если – в процедуре правки: её условия идут в условия событий.
func (e *Engine) extWhenHere() bool {
	_, ok := e.extWatchedTop()
	return ok
}

// extWhenBranch – условие ветки цепочки Если: «Не (...)» неизвестных условий веток выше (neg) и своё (cond, если
// неизвестно; nil – Иначе или ветка, условие которой известно).
func (e *Engine) extWhenBranch(neg []string, cond bsl.Expr) string {
	parts := make([]string, 0, len(neg)+1)
	for _, t := range neg {
		parts = append(parts, "Не ("+t+")")
	}
	if cond != nil {
		parts = append(parts, e.extCondText(cond))
	}
	return strings.Join(parts, " И ")
}

// extWhenIn – исполнить f под условием ветки when ("" – без него); условия ранних выходов в ветке – только в ней.
func (e *Engine) extWhenIn(when string, f func()) {
	if !base.Ext {
		f()
		return
	}
	ea := len(e.extAfter)
	if when != "" {
		e.extWhen = append(e.extWhen, when)
	}
	defer func() {
		if when != "" {
			e.extWhen = e.extWhen[:len(e.extWhen)-1]
		}
		e.extAfter = e.extAfter[:ea]
	}()
	f()
}

// extExits – ветка всегда выходит (Возврат, Продолжить, Прервать): дальше Если по ней не идут.
func extExits(o base.Out) bool {
	return o.N == nil && (o.R != nil || o.B != nil || o.C != nil)
}

// extAfterExit – путь дальше Если, ветки которого (условия exits) всегда выходят: «Не (условие)» каждой; на
// повторе (цикл) – без повтора.
func (e *Engine) extAfterExit(exits []string) {
	for _, w := range exits {
		if w = "Не (" + w + ")"; !slices.Contains(e.extAfter, w) {
			e.extAfter = append(e.extAfter, w)
		}
	}
}

// extWhenOf – условия пути после ранних выходов и веток, под которыми идёт исполнение; "" – нет.
func (e *Engine) extWhenOf() string {
	if len(e.extWhen) == 0 && len(e.extAfter) == 0 {
		return ""
	}
	s := strings.Join(append(slices.Clip(e.extAfter), e.extWhen...), " И ")
	if py.Len(s) <= extWhenMost {
		return s
	}
	return "... И " + py.Slice(s, py.Len(s)-extWhenMost, py.Len(s))
}

// extCondText – текст условия: как в коде, без переносов и лишних пробелов; длинное – с «...». Ветки по неизвестному
// проходят часто (циклы, библиотека) – текст условия один раз.
func (e *Engine) extCondText(x bsl.Expr) string {
	if t, ok := e.extConds[x]; ok {
		return t
	}
	t := extExprText(x)
	if py.Len(t) > 120 {
		t = py.Slice(t, 0, 117) + "..."
	}
	if e.extConds == nil {
		e.extConds = map[bsl.Expr]string{}
	}
	e.extConds[x] = t
	return t
}

func extExprText(x bsl.Expr) string {
	paren := func(y bsl.Expr) string {
		switch y.(type) {
		case *bsl.And, *bsl.Or, *bsl.Op:
			return "(" + extExprText(y) + ")"
		}
		return extExprText(y)
	}
	args := func(xs []bsl.Expr) string {
		out := make([]string, len(xs))
		for i, a := range xs {
			if a != nil {
				out[i] = extExprText(a)
			}
		}
		return strings.Join(out, ", ")
	}
	switch y := x.(type) {
	case nil:
		return ""
	case *bsl.N:
		return y.Name
	case *bsl.M:
		return extExprText(y.X) + "." + y.Name
	case *bsl.I:
		return extExprText(y.X) + "[" + extExprText(y.Index) + "]"
	case *bsl.F:
		return extExprText(y.Fn) + "(" + args(y.Args) + ")"
	case *bsl.New:
		return "Новый " + y.Type + "(" + args(y.Args) + ")"
	case *bsl.NewD:
		return "Новый(" + args(y.Args) + ")"
	case *bsl.Cond:
		return "?(" + args([]bsl.Expr{y.If, y.Then, y.Else}) + ")"
	case *bsl.And:
		return paren(y.A) + " И " + paren(y.B)
	case *bsl.Or:
		return paren(y.A) + " ИЛИ " + paren(y.B)
	case *bsl.Not:
		return "Не " + paren(y.X)
	case *bsl.Neg:
		return "-" + paren(y.X)
	case *bsl.Op:
		return paren(y.A) + " " + y.Sign + " " + paren(y.B)
	case *bsl.D:
		return "'" + y.Digits + "'"
	case *bsl.Null:
		return "NULL"
	}
	return ExprText(x, nil)
}
