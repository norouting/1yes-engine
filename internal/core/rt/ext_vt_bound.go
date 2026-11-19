// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext) Граница в параметре виртуальной таблицы регистра.
package rt

import "github.com/1yes-pro/engine/internal/core/base"

// extBoundNew – под base.Ext Новый Граница(Значение, ВидГраницы): значение и вид границы – скрытым свойством
// объекта (у порта объект пустой и неизвестный). Вида нет – «Включая», как у платформы.
func (e *Engine) extBoundNew(c *base.Coll, vals []base.Value) {
	if len(vals) == 0 {
		return
	}
	var kind base.Value = &base.SysVal{Enum: "видграницы", Name: "включая"}
	if len(vals) > 1 && vals[1] != base.Missing {
		kind = vals[1]
	}
	c.B.P().Set("\x00bound", base.H(base.Tuple{vals[0], kind}))
}

// extVtBound – под base.Ext параметр виртуальной таблицы регистра – Граница с датой: дата, которую общий расчёт
// (baseRegVtRows) понимает так же. Записи регистра – с точностью до секунды, поэтому граница – дата со сдвигом на
// секунду: остатки на дату – записи раньше неё, «Включая» – и в эту секунду (дата + 1); начало оборотов «Исключая» –
// дата + 1, конец – дата - 1; срез последних «Исключая» – дата - 1, срез первых – дата + 1. ERP 2.6: резервы по
// сомнительным долгам – остатки расчётов на Новый Граница(Дата, ВидГраницы.Включая). Момент времени, неизвестный
// вид границы – !ok (неизвестно, как у порта).
func (e *Engine) extVtBound(v base.Value, what, slot string, st *base.State) (*base.Date, bool) {
	c, ok := v.(*base.Coll)
	if !ok || c.Kind != "?" {
		return nil, false
	}
	p := st.R(c).P()
	if p == nil {
		return nil, false
	}
	en, ok := p.Get("\x00bound")
	if !ok {
		return nil, false
	}
	t := en.V.(base.Tuple)
	d, ok := t[0].(*base.Date)
	k, kok := t[1].(*base.SysVal)
	if !ok || !kok || k.Enum != "видграницы" {
		return nil, false
	}
	var incl bool
	switch k.Name {
	case "включая", "including":
		incl = true
	case "исключая", "excluding":
	default:
		return nil, false
	}
	if d.S == base.EmptyDate.S {
		return d, true
	}
	var shift int64
	switch {
	case what == "bal" && incl:
		shift = 1
	case incl:
	case slot == "start" || what == "first":
		shift = 1
	case slot == "end" || what == "last":
		shift = -1
	}
	if shift == 0 {
		return d, true
	}
	got, ok := base.DatePlus(d, shift).(*base.Date)
	return got, ok
}
