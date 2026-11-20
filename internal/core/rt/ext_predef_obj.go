// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext)
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Ссылка из данных базы против предопределённой того же типа в запросе («СчетУчета = ЗНАЧЕНИЕ(ПланСчетов.Хозрасчетный.
// Х)»), когда предопределённого с этим именем в снимке нет (predefEqual не знает): решает сам объект ссылки – его
// «ИмяПредопределенныхДанных». Объекта в снимке нет – он уходит в Asked, и дочитывание базы (base-loop) его принесёт;
// до того исход неизвестен. Прежде снимок без плана счетов оставлял такое сравнение неизвестным навсегда: прогон
// объект не просил, и условие отбора по счёту учёта (а за ним выбор ветки кода и текст пакета проведения) не решалось.

// extPredefByObj – равенство ссылки по идентификатору и предопределённой ссылки a (порядок любой) по объекту из
// данных базы; known=false – не эта пара, неоднозначный снимок или объекта нет (тогда он в Asked).
func (e *Engine) extPredefByObj(a, c *base.Ref) (equal, known bool) {
	b := e.extRows
	if a.Kind == "filled" {
		a, c = c, a
	}
	if b == nil || a.Kind != "predef" || c.Kind != "filled" || c.Name == "" || a.Type != c.Type {
		return false, false
	}
	if _, has := b.predef[Key2{a.Type, a.Name}]; has {
		return false, false // предопределённое в снимке есть (неоднозначно – predefEqual не решил): не здесь
	}
	attrs := e.extBaseObj(c)
	if attrs == nil {
		return false, false
	}
	pre, ok1 := attrs.Get("предопределенный")
	name, ok2 := attrs.Get("имяпредопределенныхданных")
	if !ok1 || !ok2 {
		return false, false // выгрузка без имени предопределённых данных – не судим
	}
	s, _ := name.(string)
	return pre == true && py.Lower(py.Strip(s)) == a.Name, true
}
