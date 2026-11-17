// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// extListData – после открытия формы платформа получает строки динамических списков: ПриПолученииДанныхНаСервере
// таблицы (ИмяЭлемента, Настройки, Строки) – этап «Получение данных: Имя» на каждую таблицу с этим событием. Строки –
// соответствие с одной строкой (ключ неизвестен), её Данные – поля списка, которых может не быть (extDlGet).
// Только для отчёта об изменениях (без потока данных 1Yes.Flow) и не в сценарии «из кода».
func (e *Engine) extListData(st *base.State) *base.State {
	if !(e.Exact && e.Trace != nil) || e.Trace.Flow != nil || e.Code != nil || truthy(e.Sample) {
		return st
	}
	for _, key := range e.Form.Items.Keys() {
		it, _ := e.Form.Items.Get(key)
		if it.Tag != "Table" || !it.Events.Has("OnGetDataAtServer") {
			continue
		}
		path, _ := it.XML.Get("DataPath")
		if a, ok := e.Form.Attrs.Get(py.Lower(path)); !ok || a.List == nil {
			continue // не динамический список
		}
		hs, unk := e.ItemHandlers(key, "OnGetDataAtServer", st)
		if unk || len(hs) == 0 {
			continue
		}
		e.Action0 = e.Work()
		func() {
			_, end := e.Stage("Получение данных: "+it.Name, "форма")
			defer end()
			vals := []base.Value{it.Name, base.U, e.extListRows(path)}
			for _, h := range hs {
				if !e.startHas(h) {
					continue
				}
				_, st, _ = e.RunChain(e.FormCtx, h, vals, st, true)
			}
		}()
	}
	return st
}

// extListRows – Строки события: соответствие {неизвестный ключ: строка с Данные и Оформление}. Поля, которые есть
// всегда, – ключ (Ссылка) и «Использовать всегда» реквизита (Form.xml).
func (e *Engine) extListRows(attr string) *base.Coll {
	rt := e.Rt()
	data := rt.NewColl("p:dldata", base.NewProps(), 0, false)
	p := data.B.P()
	p.Set("\x00must:ссылка", base.H(true))
	if a, ok := e.Form.Attrs.Get(py.Lower(attr)); ok && a.List != nil {
		for _, f := range a.List.UseAlways {
			p.Set("\x00must:"+py.Lower(f), base.H(true))
		}
	}
	row := rt.NewColl("p:dlrow", base.PropsOf("данные", base.E("Данные", data), "оформление",
		base.E("Оформление", base.U)), 0, false)
	rows := rt.NewColl("map", nil, 0, false)
	rows.B.M().Set(base.U, row)
	return rows
}

// extDlGet – поле Данные строки динамического списка: поставленное кодом – его значение; иначе – неизвестно, и если
// поле не из тех, что есть всегда (extDlSure), – исключение «может быть» «Поле объекта не обнаружено (Имя)»: в Данные
// платформа кладёт только поля, которые список использует (колонку пользователь может скрыть).
func (e *Engine) extDlGet(c *base.Coll, key string, st *base.State) base.Value {
	if x, ok := st.R(c).P().Get1(key); ok {
		return x
	}
	e.extDlField(c, key, st)
	return base.U
}

// extDlField – обращение к полю key Данные (чтение или запись): нет его среди полей, которые есть всегда, – событие
// исключения «может быть».
func (e *Engine) extDlField(c *base.Coll, key string, st *base.State) {
	if e.Tries != 0 || e.extDlSure(c, key, st) {
		return
	}
	e.Trace.Raise(OptStr{V: NoItem + " (" + e.extItemName(key) + ")", Ok: true}, e.CurLine, true)
}

// extDlSure – поле есть в Данные всегда: ключ, «Использовать всегда», УстановитьОбязательноеИспользование (у любого
// списка прогона: значение реквизита-списка под exact исполнитель не ведёт) или код проверил его Свойство().
func (e *Engine) extDlSure(c *base.Coll, key string, st *base.State) bool {
	p := st.R(c).P()
	return p.Has("\x00must:"+key) || p.Has("\x00has:"+key) || e.extDlMust[key]
}

// extDlUse – Список.УстановитьОбязательноеИспользование("Поле", Истина): поле есть в Данные всегда. Аргументы –
// литералы (вычислять их второй раз нельзя); у реквизита-списка под exact значения нет, поэтому – у любого объекта.
func (e *Engine) extDlUse(a []bsl.Expr) {
	if len(a) != 2 {
		return
	}
	n, _ := a[0].(*bsl.C)
	u, _ := a[1].(*bsl.C)
	if n == nil || u == nil || u.V != true {
		return
	}
	name, _ := n.V.(string)
	if e.extDlMust == nil {
		e.extDlMust = map[string]bool{}
	}
	for _, f := range strings.Split(name, ",") {
		if f = py.Lower(py.Strip(f)); f != "" {
			e.extDlMust[f] = true
		}
	}
}

// extDlMethod – Данные.Свойство(Поле): дальше код знает, есть ли поле, → неизвестно; false – не он.
func (e *Engine) extDlMethod(c *base.Coll, key string, v []base.Value, st *base.State) (base.Value, bool) {
	if c.Kind != "p:dldata" || key != "свойство" && key != "property" {
		return nil, false
	}
	if name, _ := callsArg(v, 0, base.U).(string); name != "" {
		st.W(c).P().Set("\x00has:"+py.Lower(name), base.H(true))
	}
	return base.U, true
}
