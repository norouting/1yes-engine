// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
)

// Табличная часть чужого объекта (foreign.go): у порта поле, которого код объекту не ставил, неизвестно, и строки,
// которые код добавил в табличную часть нового документа («НовыйДокумент.Товары.Добавить()», «НоваяСтрока.Цена =
// ...») перед Записать(), запись не показывала – правка такой строки была «без изменений». Здесь табличная часть по
// метаданным объекта – таблица значений с её колонками (у нового объекта – без строк, у полученного по ссылке – строки
// базы неизвестны), а запись (fwrite) – с колонками строк, которые поставил код: «Товары.Цена» – значения строк по
// порядку, «Товары» – сколько строк код добавил.

// extForeignTs – табличная часть key чужого объекта c по его метаданным (один раз: дальше – поле объекта); nil – не
// табличная часть.
func (e *Engine) extForeignTs(c *base.Coll, key string, st *base.State) base.Value {
	d := st.R(c).P()
	if d == nil || d.Has(key) {
		return nil
	}
	w, _ := postEntry(d, "\x00fobj").(foreignWhat)
	fn, ok := dictGet(e.Facts, "register").(func(kind, name string) *meta.Meta)
	if w.Kind == "" || !ok {
		return nil
	}
	m := fn(w.Kind, w.Proper)
	if m == nil || m.TS == nil {
		return nil
	}
	for n, ts := range m.TS.All() {
		if py.Lower(n) != key {
			continue
		}
		rt := e.Rt()
		rt.Tok = st.Tok
		var cols []base.Value
		if ts.Cols != nil {
			for cn, a := range ts.Cols.All() {
				cols = append(cols, rt.VtCol(cn, smpTd(a.Types), ""))
			}
		}
		vt := rt.Vt(cols)
		vt.B.P().Set("\x00fts", base.H(n))
		if !w.New {
			st.W(base.VtRows(vt, st)).Partial = 1 // строки базы
		}
		st.W(c).P().Set(key, base.E(n, vt))
		return vt
	}
	return nil
}

// extFtsFields – поля записи чужого объекта из его табличной части vt (поле name): «name» – сколько строк добавил код,
// «name.Колонка» – значения колонки, которые код поставил строкам (по порядку строк); false – не табличная часть.
func (e *Engine) extFtsFields(fields *Dict, name string, v base.Value, st *base.State) bool {
	vt, ok := v.(*base.Coll)
	if !ok || vt.Kind != "p:vt" || !st.R(vt).P().Has("\x00fts") {
		return false
	}
	rows := callsList(st.R(base.VtRows(vt, st)))
	if len(rows) == 0 {
		return true
	}
	n := "строк " + strconv.Itoa(len(rows))
	if st.R(base.VtRows(vt, st)).Partial != 0 {
		n = "строк базы и ещё " + strconv.Itoa(len(rows))
	}
	fields.Set(name, n)
	var order []string // колонки в порядке первой записи: ключ, имя – как написал код
	names, vals := map[string]string{}, map[string][]string{}
	for _, r := range rows {
		rc, ok := r.(*base.Coll)
		if !ok {
			continue
		}
		d := st.R(rc).P()
		for k, en := range d.All() {
			if strings.HasPrefix(k, "\x00") || !d.Has(extFtsMark+k) {
				continue // пустое значение колонки новой строки – не код
			}
			if _, seen := names[k]; !seen {
				order, names[k] = append(order, k), en.Name
			}
			vals[k] = append(vals[k], e.Trace.Value(en.V))
		}
	}
	for _, k := range order {
		fields.Set(name+"."+names[k], strings.Join(vals[k], "; "))
	}
	return true
}

// extFtsMark – метка колонки строки табличной части чужого объекта, которую поставил код.
const extFtsMark = "\x00fts:"

// extFtsSet – колонку key строки row табличной части чужого объекта поставил код (не пустое значение новой строки).
func (e *Engine) extFtsSet(row *base.Coll, key string, st *base.State) {
	en, _ := st.R(row).P().Get("\x00vt")
	if vt, _ := en.V.(*base.Coll); vt != nil && st.R(vt).P().Has("\x00fts") && st.R(row).P().Has(key) {
		st.W(row).P().Set(extFtsMark+key, base.H(true))
	}
}

// Менеджер записи регистра сведений (РегистрыСведений.Имя.СоздатьМенеджерЗаписи()) у порта вне примера мастера
// неизвестен: поля, которые код ставит записи перед Записать() (измерения, ресурсы, реквизиты), запись не показывала –
// правка такого поля была «без изменений». Здесь – чужой объект «РегистрСведений.Имя (менеджер записи)»: поля, которые
// поставил код, и Записать / Удалить – событием fwrite, как у объекта, который пишет код.

// extRecMgr – менеджер записи регистра сведений low чужим объектом.
func (e *Engine) extRecMgr(low string, st *base.State) *base.Coll {
	proper := e.MetaProper("InformationRegister", low, low)
	rt := e.Rt()
	rt.Tok = st.Tok
	c := rt.NewColl("p:fobj", base.NewProps(), 0, false)
	// не «новый»: запись регистра не объект с ссылкой – «(новый)» в отчёте ни к чему
	c.B.P().Set("\x00fobj", base.H(foreignWhat{"РегистрСведений." + proper + " (менеджер записи)", false,
		"InformationRegister", proper}))
	return c
}

// extRecMgrOf – чужой объект c – менеджер записи регистра сведений (Записать(Замещать) – не режим записи документа).
func extRecMgrOf(c *base.Coll, st *base.State) bool {
	en, _ := st.R(c).P().Get("\x00fobj")
	w, _ := en.V.(foreignWhat)
	return w.Kind == "InformationRegister"
}
