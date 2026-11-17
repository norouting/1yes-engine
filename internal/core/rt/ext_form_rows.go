// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Строки таблицы формы: реквизит формы – таблица или дерево значений (пользователь видит его строками в таблице формы,
// служебный – читает код формы дальше), но поле строки («НоваяСтрока.Поле = ...» при заполнении таблицы) у порта следа
// не оставляло – событие row есть только у табличной части объекта (OwnTs), а дерево формы вне мастера – неизвестное
// значение. Правка, которая убрала или поменяла такое присваивание, была «без изменений». Здесь дерево формы при
// создании – пустое, как у платформы (и у мастера), с методами дерева данных формы (ПолучитьЭлементы, Добавить –
// у порта только в режиме мастера; деревья, которые создаёт код, – как у порта), а поле строки такого реквизита на
// любом уровне дерева – то же событие row, таблица – «Имя (форма)».

// extFormRowsTag – приписка таблицы формы в событии row (не табличная часть объекта с тем же именем).
const extFormRowsTag = " (форма)"

// extFormRowField – поле key строки row таблицы формы: событие row со значением.
func (e *Engine) extFormRowField(row base.Value, key string, st *base.State) {
	c, ok := row.(*base.Coll)
	if !ok || e.Form == nil || e.Trace.Flow != nil {
		return
	}
	name := e.extFormTable(c, st)
	if name == "" {
		return
	}
	field, v := key, base.Value(base.U)
	if got, ok := st.R(c).P().Get(key); ok {
		field, v = got.Name, got.V
	}
	e.Trace.Row(name+extFormRowsTag, field, v, "=", 0)
}

// extFormTable – имя реквизита формы, строка row которого – строка его таблицы или дерева значений; "" – не такая.
func (e *Engine) extFormTable(row *base.Coll, st *base.State) string {
	vt, ok := st.R(row).P().Get("\x00vt")
	if !ok {
		return ""
	}
	tc, ok := vt.V.(*base.Coll)
	if !ok || tc.Kind != "p:vt" {
		return ""
	}
	return e.extFormTableOf(tc, st)
}

// Действие со строками таблицы формы (Очистить, Добавить, Загрузить, Удалить, Сортировать ...) у порта следа тоже не
// оставляло: правка, которая перестала очищать таблицу или очищает её при другом ответе пользователя, была «без
// изменений» (бенч мутантов 18:035 – «Или» → «И» в проверке ответа перед «Договоры.Очистить()»). Здесь – то же событие
// row, что у табличной части объекта.

// extFormTableOp – метод key таблицы значений vt с аргументами v: таблица – реквизит формы, метод меняет строки –
// событие row.
func (e *Engine) extFormTableOp(vt *base.Coll, key string, v []base.Value, st *base.State) {
	if _, ok := traceTableOps[key]; !ok || e.Form == nil || e.Form.Attrs == nil || e.Trace == nil ||
		e.Trace.Flow != nil {
		return
	}
	if name := e.extFormTableOf(vt, st); name != "" {
		e.Trace.TableOp(name+extFormRowsTag, key, v)
	}
}

// extFormTableOf – имя реквизита формы – таблицы или дерева значений tc (строки строки дерева – то же дерево); "" –
// не реквизит формы.
func (e *Engine) extFormTableOf(tc *base.Coll, st *base.State) string {
	if t := base.InTree(tc, st); t != nil {
		tc = t // строки строки дерева – то же дерево
	}
	for k, x := range st.Mod.All() {
		if x != base.Value(tc) {
			continue
		}
		if a, ok := e.Form.Attrs.Get(k); ok && !a.Main {
			return a.Name
		}
		return ""
	}
	return ""
}

// extFormTree – реквизит формы – дерево значений при создании формы: пустое дерево данных формы, колонки – из Form.xml
// (как у мастера).
func extFormTree(rt *base.Rt, a *base.FormAttr) *base.Coll {
	cols := make([]base.Value, len(a.Cols))
	for i, c := range a.Cols {
		td, _ := base.Td(c.Types).(*base.TypeDesc)
		cols[i] = rt.VtCol(c.Name, td, c.Title)
	}
	vt := rt.Vtree(cols)
	vt.B.P().Set("\x00fdt", base.H(true))
	return vt
}

// Строки таблицы формы данными сценария: команда, которая работает со строками таблицы формы («Если
// Договоры.Количество() > 0 Тогда ВопросАсинх(...) ... Договоры.Очистить()»), на только что открытой форме видела пустую
// таблицу, а допущение «при X» числа строк известного не перекрывает – ветка правки не исполнялась (бенч мутантов
// 18:035). Ключ данных – «ЭтаФорма.Имя»: у объекта бывает табличная часть с тем же именем, и «Имя» – она.

// extFormData – данные сценария value по ключу «ЭтаФорма.Имя» реквизиту формы Имя – таблице значений: «заполнено» – одна
// пустая строка, список строк – столько строк (колонки – пустые, как у новой строки; {колонка: значение} – с этими
// полями: строки, которые находит поиск правки, ext_witness_found.go flows). → false – не такие данные.
func (e *Engine) extFormData(st *base.State, key string, value any) bool {
	k := py.Lower(py.Strip(key))
	n, ok := strings.CutPrefix(k, "этаформа.")
	if !ok {
		n, ok = strings.CutPrefix(k, "thisform.")
	}
	if !ok || e.Form == nil || e.Form.Attrs == nil {
		return false
	}
	a, ok := e.Form.Attrs.Get(n)
	if !ok || a == nil || a.Main || !journalOneType(a.Types, "v8:ValueTable") {
		return false
	}
	rows, ok := value.([]any)
	if x := extTsFilled(value); x != nil {
		rows, ok = x, true
	}
	if !ok {
		return false
	}
	vt, ok := e.Rt().AttrInitial(a).(*base.Coll)
	if !ok {
		return false
	}
	for i, row := range rows {
		r := e.VtMethod(vt, "добавить", nil, st)
		extScenRowMark(r, st) // поля – по соглашению: ext_assume_scen_row.go
		e.extFormRowFields(r, a, row, key+"["+strconv.Itoa(i+1)+"].", st)
	}
	st.Put(st.Mod, n, vt)
	e.GivenForm.Add(n)
	return true
}

// extFormRowFields – поля строки r таблицы формы a из строки данных сценария row ({колонка: значение}): значение – по
// типу колонки (Convert), поле – как присвоенное (допущение его не перекрывает: ext_assume_scen_row.go); колонки,
// которой у таблицы нет, – в Unused (where – путь строки в данных).
func (e *Engine) extFormRowFields(r base.Value, a *base.FormAttr, row any, where string, st *base.State) {
	d, ok := row.(*Dict)
	c, isColl := r.(*base.Coll)
	if !ok || !isColl {
		return
	}
	for name, v := range d.All() {
		i := slices.IndexFunc(a.Cols, func(x base.FormCol) bool { return py.Lower(x.Name) == py.Lower(name) })
		if i < 0 {
			e.Unused = append(e.Unused, where+name)
			continue
		}
		col, p := a.Cols[i], st.W(c).P()
		p.Set(py.Lower(col.Name), base.E(col.Name, e.Convert(v, col.Types, where+col.Name)))
		p.Set(extScenRow+py.Lower(col.Name), base.H(true))
	}
}
