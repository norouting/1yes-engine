// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext)
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// ПередЗаписью модуля набора записей при Записать() набора движений документа. Порт его не исполнял: записи набора –
// те, что оставил код проведения. Типовые обработчики ERP так дописывают к набору записи из базы: расчётные записи
// себестоимости (РасчетСебестоимости, РасчетПартий = Истина) и отложенные записи взаиморасчётов (ОтложенноеПроведение
// = Истина) при перепроведении сохраняются ПередЗаписью из текущих движений регистратора, – без него набор выходил
// уверенно без этих записей. Обработчик – на копии пути, с бюджетом события набора (setHandler); записи, которые он
// оставил в наборе, – на пути записи. Подписки на событие набора не исполняются, как и раньше.

// extMovBeforeWrite – ПередЗаписью(Отказ, Замещение) модуля набора c (набор движений документа) перед Записать():
// replace – Замещение. Отказ – исключение «не удалось записать», как у платформы. → набор поменялся.
func (e *Engine) extMovBeforeWrite(c *base.Coll, st *base.State, replace base.Value) bool {
	if e.extMovBusy == nil {
		e.extMovBusy = map[int64]bool{}
	}
	if e.extMovBusy[c.UID] { // набор пишет себя из своего обработчика
		return false
	}
	d := st.R(c).P()
	reg := recHidden(d, "\x00reg").(Key2)
	ctx := e.Module("recordset", reg[0], e.MetaProper(reg[0], reg[1], reg[1]))
	key := ""
	for _, k := range postSetEvents["передзаписью"] {
		if ctx != nil && ctx.Has(k, false) {
			key = k
			break
		}
	}
	if key == "" {
		return false
	}
	if en, ok := d.Get("обменданными"); ok {
		if exc, ok := en.V.(*base.Coll); ok && base.Prop(exc, "загрузка", false, st) == true {
			return false
		}
	}
	if e.extRows != nil && e.extMovDoc == nil {
		// Модуль набора подменяет Obj. Запросы обработчика читают проводимый документ в той же транзакции.
		e.extMovDoc = st
		defer func() { e.extMovDoc = nil }()
	}
	full, _ := mvItem(d, "\x00mov").(string)
	rt := e.Rt()
	work := st.Fork()
	work.SetFrames([]*base.Vars{rt.NewVars(nil)})
	work.Mod, work.Items = rt.NewVars(nil), rt.NewVars(nil)
	obj := rt.NewVars(nil)
	obj.Set("\x00this", c)
	work.Obj = obj
	e.extMovBusy[c.UID] = true
	defer delete(e.extMovBusy, c.UID)
	var cancel base.Value
	func() {
		_, end := e.Stage(postSetStages["передзаписью"]+" "+full, "набор")
		defer end()
		fr := &base.Vars{}
		fr.Set("\x00отказ", false)
		work.Push(fr)
		e.setHandler(ctx, key, []bsl.Expr{&bsl.N{Key: "\x00отказ", Name: "\x00отказ"}, nil}, work,
			[]base.Value{false, replace}, full)
		var ok bool
		if cancel, ok = work.FrameAt(work.NFrames() - 1).Get("\x00отказ"); !ok {
			cancel = base.U
		}
		work.Pop()
	}()
	if cancel == true {
		e.Note("набор " + full + " не записан: ПередЗаписью – Отказ")
		panic(&base.Raise{What: "записать"})
	}
	changed := false
	wb := work.R(c)
	if wb != st.R(c) { // список записей набора (Добавить, Загрузить, Очистить)
		extTakeBody(rt, c, st, work)
		changed = true
	}
	rows, _ := recHidden(wb.P(), "\x00rows").(base.Tuple)
	for _, x := range rows {
		if r, ok := x.(*base.Coll); ok && work.R(r) != st.R(r) { // поля записи
			extTakeBody(rt, r, st, work)
			changed = true
		}
	}
	return changed
}

// extTakeBody – тело коллекции c на пути work – своё тело пути st.
func extTakeBody(rt *base.Rt, c *base.Coll, st, work *base.State) {
	*st.W(c) = *work.R(c).Clone(rt, st.Tok)
}
