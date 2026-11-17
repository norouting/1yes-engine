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
	"github.com/1yes-pro/engine/internal/py"
)

// Управляемая блокировка данных: «Новый БлокировкаДанных», «Элемент = Блокировка.Добавить("Справочник.Х")», режим,
// УстановитьЗначение, ИсточникДанных и ИспользоватьИзИсточникаДанных, «Блокировка.Заблокировать()». У порта это
// пустой объект без следа: правка, которая убрала элемент блокировки, сменила его режим или поля, была «без
// изменений». А это конкурентный доступ: параллельная запись того же пространства больше не ждёт, и остатки, номера,
// версии расходятся – ни тест в одном сеансе, ни линтер этого не видят. Здесь блокировка – чужой объект («p:fobj»:
// поля, которые поставил код, читаются обратно) с элементами, а Заблокировать() – действие журнала (ExtActionEvent) по
// элементу: «Заблокировать «Справочник.Х (Исключительный; поля: Ссылка)»». Под теми же условиями, что чужой объект
// (exact, факты о регистрах, вне примера).

const (
	extLockMark = "\x00lock"     // у блокировки: элементы – свойства «\x00lock:N»
	extLockItem = "\x00lockitem" // у элемента: пространство; поля – свойства «\x00lockfield:имя»
)

// extLockNew – «Новый БлокировкаДанных» (name – имя типа в нижнем регистре) или nil.
func (e *Engine) extLockNew(name string, st *base.State) base.Value {
	if !base.Ext || name != "блокировкаданных" && name != "datalock" || !e.Exact || !e.RecordsOn() || e.Track {
		return nil
	}
	rt := e.Rt()
	rt.Tok = st.Tok
	c := rt.NewColl("p:fobj", base.NewProps(), 0, false)
	c.B.P().Set(extLockMark, base.H(true))
	return c
}

// extLockMethod – метод key блокировки или её элемента; ok=false – не они.
func (e *Engine) extLockMethod(c *base.Coll, key string, v []base.Value, st *base.State) (base.Value, bool) {
	if c.Kind != "p:fobj" {
		return nil, false
	}
	d := st.R(c).P()
	if d.Has(extLockMark) {
		switch key {
		case "добавить", "add":
			rt := e.Rt()
			rt.Tok = st.Tok
			item := rt.NewColl("p:fobj", base.NewProps(), 0, false)
			space := "?"
			if len(v) > 0 {
				if s, ok := v[0].(string); ok {
					space = strings.TrimSpace(s)
				}
			}
			item.B.P().Set(extLockItem, base.H(space))
			st.W(c).P().Set(extLockMark+":"+strconv.Itoa(d.Len()), base.H(item))
			return item, true
		case "заблокировать", "lock":
			e.extLockTrace(c, st)
			return nil, true
		}
		return base.U, true
	}
	if d.Has(extLockItem) {
		switch key {
		case "установитьзначение", "setvalue", "использоватьизисточникаданных", "usefromdatasource":
			if len(v) > 0 {
				if s, ok := v[0].(string); ok && s != "" {
					st.W(c).P().Set(extLockField+py.Lower(s), base.E(s, key == "использоватьизисточникаданных" ||
						key == "usefromdatasource"))
				}
			}
			return nil, true
		}
		return base.U, true
	}
	return nil, false
}

// extLockField – у элемента блокировки: поле (имя → из источника данных ли).
const extLockField = "\x00lockfield:"

// extLockTrace – Заблокировать(): по элементу блокировки c – действие журнала с пространством, режимом и полями.
func (e *Engine) extLockTrace(c *base.Coll, st *base.State) {
	if e.Trace == nil {
		return
	}
	for k, en := range st.R(c).P().All() {
		item, ok := en.V.(*base.Coll)
		if !strings.HasPrefix(k, extLockMark+":") || !ok {
			continue
		}
		d := st.R(item).P()
		sp, _ := d.Get(extLockItem)
		space, _ := sp.V.(string)
		mode := "Исключительный" // режим элемента по умолчанию у платформы
		if m, ok := d.Get("режим"); ok {
			mode = extLockMode(e.Trace.Value(m.V))
			if x, ok := m.V.(*base.SysVal); ok && x.Enum == "режимблокировкиданных" && extLockModes[x.Name] != "" {
				mode = extLockModes[x.Name]
			}
		}
		var fields []string
		for fk, f := range d.All() {
			if strings.HasPrefix(fk, extLockField) {
				name := f.Name
				if f.V == true {
					name += " из источника"
				}
				fields = append(fields, name)
			}
		}
		what := space + " (" + mode
		if len(fields) > 0 {
			what += "; поля: " + strings.Join(fields, ", ")
		}
		e.Trace.event(ExtActionEvent, e.CurLine, NewDict("how", "Заблокировать", "what", what+")"), nil)
	}
}

// extLockModes – значения РежимБлокировкиДанных (имя в нижнем регистре – как в коде, движок – глобальное «sysenum»).
var extLockModes = map[string]string{"исключительный": "Исключительный", "exclusive": "Исключительный",
	"разделяемый": "Разделяемый", "shared": "Разделяемый"}

// extLockMode – режим элемента блокировки текстом: «РежимБлокировкиДанных.Разделяемый» → «Разделяемый».
func extLockMode(s string) string {
	if i := strings.LastIndexByte(s, '.'); i >= 0 {
		return s[i+1:]
	}
	return s
}
