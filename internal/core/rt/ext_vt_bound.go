// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext) Граница и момент времени в параметре виртуальной таблицы регистра.
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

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

// extMomentSet – под base.Ext момент времени (Дата, Ссылка): дата и ссылка – скрытым свойством неизвестного объекта
// c, как Граница; в остальном объект ведёт себя, как у порта. Дата неизвестна – ничего.
func extMomentSet(c *base.Coll, date, ref base.Value) {
	if d, ok := date.(*base.Date); ok {
		c.B.P().Set("\x00moment", base.H(base.Tuple{d, ref}))
	}
}

// extOwnMoment – под base.Ext поле МоментВремени шапки проводимого документа в запросе (row – строка шапки,
// MovOwnRows): момент его даты и ссылки. ERP 2.6 берёт его в ЗаполнитьПараметрыИнициализации и считает остатки
// регистров на момент документа («&МоментВремени»); у порта поле неизвестно, и с ним – весь пакет проведения.
// Колонкой поле не добавляется: «ВЫБРАТЬ *» его не выбирает, как у платформы.
func (e *Engine) extOwnMoment(row *py.Dict[string, base.Value]) {
	d, _ := row.Get("дата")
	r, _ := row.Get("ссылка")
	if _, ok := r.(*base.Ref); !ok || row.Has("моментвремени") {
		return
	}
	if _, ok := d.(*base.Date); !ok {
		return
	}
	c := e.Rt().Empty("?")
	extMomentSet(c, d, r)
	row.Set("моментвремени", c)
}

// extVtTie – остатки на момент времени: записи в секунду момента at (Период) по порядку документов неизвестны –
// известны только записи самого документа rec.
type extVtTie struct {
	at  string
	rec *base.Ref
}

// extHidden – скрытое свойство key неизвестного объекта v (Граница, момент времени) | ok = false.
func extHidden(v base.Value, key string, st *base.State) (base.Tuple, bool) {
	c, ok := v.(*base.Coll)
	if !ok || c.Kind != "?" {
		return nil, false
	}
	p := st.R(c).P()
	if p == nil {
		return nil, false
	}
	en, ok := p.Get(key)
	if !ok {
		return nil, false
	}
	t, ok := en.V.(base.Tuple)
	return t, ok
}

// extVtBound – под base.Ext параметр виртуальной таблицы регистра – Граница или момент времени: дата, которую общий
// расчёт (baseRegVtRows) понимает так же. Записи регистра – с точностью до секунды, поэтому граница – дата со сдвигом
// на секунду: остатки на дату – записи раньше неё, «Включая» – и в эту секунду (дата + 1); начало оборотов
// «Исключая» – дата + 1, конец – дата - 1; срез последних «Исключая» – дата - 1, срез первых – дата + 1. ERP 2.6:
// резервы по сомнительным долгам – остатки расчётов на Новый Граница(Дата, ВидГраницы.Включая).
// Момент времени (сам – «Исключая», или в Границе) – только у остатков: записи в его секунду допустимы лишь самого
// документа момента (tie – проверка extVtTieCheck); у оборотов и срезов – !ok. Неизвестный вид границы – !ok
// (неизвестно, как у порта).
func (e *Engine) extVtBound(v base.Value, what, slot string, st *base.State) (*base.Date, *extVtTie, bool) {
	incl := false
	if t, ok := extHidden(v, "\x00bound", st); ok {
		k, kok := t[1].(*base.SysVal)
		if !kok || k.Enum != "видграницы" {
			return nil, nil, false
		}
		switch k.Name {
		case "включая", "including":
			incl = true
		case "исключая", "excluding":
		default:
			return nil, nil, false
		}
		v = t[0]
	}
	var tie *extVtTie
	d, ok := v.(*base.Date)
	if !ok {
		m, mok := extHidden(v, "\x00moment", st)
		if !mok || what != "bal" {
			return nil, nil, false
		}
		d = m[0].(*base.Date)
		r, _ := m[1].(*base.Ref)
		tie = &extVtTie{at: d.S, rec: r}
	}
	if d.S == base.EmptyDate.S {
		return d, tie, true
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
		return d, tie, true
	}
	got, ok := base.DatePlus(d, shift).(*base.Date)
	return got, tie, ok
}

// extVtTieCheck – остатки на момент времени t по записям rows: запись другого регистратора в секунду момента –
// неизвестно (какой документ раньше в этой секунде, данные базы не говорят).
func extVtTieCheck(t *extVtTie, rows []*py.Dict[string, base.Value]) {
	for _, r := range rows {
		pv, _ := r.Get("период")
		if per, ok := pv.(*base.Date); !ok || per.S != t.at {
			continue
		}
		rv, _ := r.Get("регистратор")
		rec, ok := rv.(*base.Ref)
		if !ok || t.rec == nil || t.rec.Name == "" || rec.Name != t.rec.Name {
			panic(&base.NotKnown{What: "порядок записей в секунду момента времени неизвестен"})
		}
	}
}
