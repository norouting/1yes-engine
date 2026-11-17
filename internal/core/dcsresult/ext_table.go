// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Лист компоновки сверх оракула (только Go, base.Ext; список – conform/EXT.md): группировка с вложенной таблицей.
package dcsresult

import (
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/py/etree"
)

// extNestedTable – группировка, внутри которой таблица (вариант ERP «Фактическая себестоимость продукции»: по
// изделию – таблица затрат с колонками показателей) → таблица и её элемент | ok = false. У порта такая таблица не
// рисуется: ветки группировки (chains) идут только по вложенным группировкам, колонок показателей нет.
func (r *Result) extNestedTable(s *dcs.Setting, el *etree.Element) (*dcs.Setting, *etree.Element, bool) {
	subs := structKids(el)
	var ts *dcs.Setting
	var tel *etree.Element
	for i, sub := range s.Items {
		if i >= len(subs) || !r.used(sub) {
			continue
		}
		if sub.Type != "StructureItemTable" || ts != nil {
			return nil, nil, false // не одна таблица или рядом другие элементы – как у порта
		}
		ts, tel = sub, subs[i]
	}
	return ts, tel, ts != nil
}

// extGroupTable – группировка с вложенной таблицей, как у 1С: на каждую запись группировки – её поля строками
// «заголовок | значение» (поля «Авто» – по папкам выбора настроек, extAutoCols: «Продукция, Характеристика, ... |
// Стол, Дуб, ...»), под ними – таблица записей этой группы со своей шапкой и общим итогом (РасположениеОбщихИтогов
// таблицы). Без записей (примерные значения) – одна группа. → граница фиксации первой таблицы.
func (r *Result) extGroupTable(s *dcs.Setting, el *etree.Element, ts *dcs.Setting, tel *etree.Element,
	reportSel []SelItem, overall string) (int, *int) {
	var outer []*level
	if ch := r.chains(s, el, "StructureItemGroup", 0, nil); len(ch) > 0 {
		outer = ch[0]
	}
	var branches [][]*level
	re := dcs.Kids(tel, "row")
	for i, x := range ts.Rows {
		if i < len(re) && r.used(x) {
			branches = r.chains(x, re[i], "TableGroup", 0, nil)
			break
		}
	}
	if branches == nil {
		branches = [][]*level{{}}
	}
	var cs [][2]any
	ce := dcs.Kids(tel, "column")
	for i, x := range ts.Columns {
		if i < len(ce) && r.used(x) {
			cs = append(cs, [2]any{x, ce[i]})
		}
	}
	sets := r.colSets(cs, r.resources(Selection(tel), Selection(el), reportSel))
	tableOverall := opGet(OutputParams(tel), "verticaloverallplacement", overall)

	edgeTop, edgeX, tables := -1, (*int)(nil), 0
	var walk func(i int, idx []int, avail []GroupField)
	walk = func(i int, idx []int, avail []GroupField) {
		if i == len(outer) {
			if tables > 0 {
				r.gap()
			}
			tables++
			r.extOuter, r.extScope = avail, idx
			top, x := r.table(branches, sets, tableOverall)
			r.extOuter, r.extScope = nil, nil
			if edgeTop < 0 {
				edgeTop, edgeX = top, x
			}
			return
		}
		lv := outer[i]
		next := append(append([]GroupField{}, avail...), lv.fields...)
		if r.Data == nil {
			r.counter[lv.depth]++
			key := r.counter[lv.depth]
			r.extGroupHead(lv, nil, key)
			walk(i+1, nil, next)
			return
		}
		for _, pt := range r.Data.split(lv.fields, idx) {
			r.extGroupHead(lv, pt.idx, 0)
			walk(i+1, pt.idx, next)
		}
	}
	walk(0, nil, nil)
	return edgeTop, edgeX
}

// extGroupHead – поля записи группировки lv строками «заголовок | значение» (записи idx; nil – примерное значение
// key). Значения полей «Вместе» – через запятую, и пустые, как у 1С.
func (r *Result) extGroupHead(lv *level, idx []int, key int64) {
	cols := r.extAutoCols(lv.fields, nil)
	if len(cols) == 0 {
		return
	}
	titleW := 120
	for _, c := range cols {
		titleW = max(titleW, TextPx(c.title, int64(10), false, "Arial")+Pad*2)
	}
	titleW = min(titleW, ColMax*2)
	label := r.Sheet.Style("size", int64(10))
	value := r.Sheet.Style("size", int64(10), "bold", true)
	for _, c := range cols {
		ts := make([]string, len(c.paths))
		for k, p := range c.paths {
			if idx != nil {
				ts[k] = r.Data.text(p, idx[0])
			} else {
				ts[k] = r.fieldText(p, key, "head"+strconv.Itoa(lv.depth)+"."+p)
			}
		}
		text := strings.Join(ts, ", ")
		row := r.Sheet.Row(RowPt.Line)
		r.Sheet.Cell(row, 0, ip(titleW), c.title, label, 1, nil)
		r.Sheet.CellFields(row, titleW, ip(titleW+max(400, TextPx(text, int64(10), true, "Arial")+Pad*2)), text,
			value, 1, c.paths, false, idx)
	}
}
