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

// Текущая строка таблицы формы: обработчик колонки или команды берёт строку «ТекущиеДанные =
// Элементы.Таблица.ТекущиеДанные» и правит её поля – пользователь видит их в строке. Какая строка текущая, прогон
// обычно не знает (у порта – неизвестное значение), и присваивание её поля следа не оставляло: правка, которая поменяла
// или убрала его (или условие перед ним), была «без изменений». Здесь такая переменная до конца процедуры (или до
// другого присваивания) – как переменная цикла по табличной части с неизвестными строками (TsLoops): поле строки –
// событие row таблицы, к которой привязан элемент (табличная часть объекта или реквизит формы – «Имя (форма)»,
// ext_form_rows.go).

// extCurRow – присваивание s значения v: переменная – текущая строка таблицы формы (строка табличной части из поиска)
// или уже нет.
func (e *Engine) extCurRow(s *bsl.Set, v base.Value, st *base.State) {
	n, ok := s.Target.(*bsl.N)
	if !ok || e.Trace == nil || !e.Exact {
		return
	}
	key := TsLoopKey{e.Depth, py.Lower(n.Key)}
	if e.extCur[key] { // переменную переприсвоили
		delete(e.TsLoops, key)
		delete(e.extCur, key)
	}
	if !base.Unknown(v) {
		return
	}
	tab := ""
	if e.Ctx().Kind == "form" {
		tab = e.extCurTable(s.Value, st)
	}
	if tab == "" {
		tab = e.extRowExpr(s.Value, st) // строка табличной части из поиска – ext_found_rows.go
	}
	if _, busy := e.TsLoops[key]; tab == "" || busy {
		return
	}
	if e.extCur == nil {
		e.extCur = map[TsLoopKey]bool{}
	}
	e.TsLoops[key], e.extCur[key] = tab, true
}

// extCurTable – таблица события row для выражения x «Элементы.Таблица.ТекущиеДанные» («ЭтаФорма.Элементы...»):
// табличная часть объекта или реквизит формы (таблица или дерево значений) с припиской; "" – не такое выражение.
func (e *Engine) extCurTable(x bsl.Expr, st *base.State) string {
	m, ok := x.(*bsl.M)
	if !ok || m.Key != "текущиеданные" && m.Key != "currentdata" || e.Form == nil {
		return ""
	}
	it, ok := m.X.(*bsl.M)
	if !ok {
		return ""
	}
	switch r := it.X.(type) {
	case *bsl.N:
		if r.Key != "элементы" && r.Key != "items" {
			return ""
		}
	case *bsl.M:
		f, ok := r.X.(*bsl.N)
		if r.Key != "элементы" && r.Key != "items" || !ok || f.Key != "этаформа" && f.Key != "thisform" &&
			f.Key != "этотобъект" && f.Key != "thisobject" {
			return ""
		}
	default:
		return ""
	}
	item, ok := e.Form.Items.Get(it.Key)
	if !ok || item == nil || item.Tag != "Table" {
		return ""
	}
	path := py.Lower(startXML(item, "DataPath"))
	if head, ts, ok := strings.Cut(path, "."); ok {
		if head != "объект" && head != "object" || strings.Contains(ts, ".") || e.Meta == nil || !st.Obj.Has(ts) {
			return ""
		}
		for name := range e.Meta.TS.All() {
			if py.Lower(name) == ts {
				return name
			}
		}
		return ""
	}
	a, ok := e.Form.Attrs.Get(path)
	if !ok || a.Main || !journalOneType(a.Types, "v8:ValueTable") && !journalOneType(a.Types, "v8:ValueTree") {
		return ""
	}
	return a.Name + extFormRowsTag
}

// Поле текущей строки напрямую: «Элементы.Таблица.ТекущиеДанные.Поле = Значение» без переменной – то же событие row
// таблицы, что у переменной текущей строки (у порта присваивание неизвестному значению следа не оставляло: правка,
// которая убрала его в обработчике колонки, была «без изменений»).

// extCurField – присваивание полю t текущей строки таблицы формы напрямую; obj – значение «Элементы.Т.ТекущиеДанные»
// (строка, которую ввёл сценарий, – набор: её поле ставит SetMember).
func (e *Engine) extCurField(t *bsl.M, obj, v base.Value, st *base.State) {
	if _, isColl := obj.(*base.Coll); isColl || e.Trace == nil || !e.Exact || e.Ctx().Kind != "form" {
		return
	}
	tab := e.extCurTable(t.X, st)
	if tab == "" {
		return
	}
	field := t.Name
	if e.Meta == nil {
		e.Trace.Row(tab, field, v, "=", 0)
		return
	}
	if tm, ok := e.Meta.TS.Get(tab); ok && tm != nil && tm.Cols != nil {
		for _, c := range tm.Cols.Keys() {
			if py.Lower(c) == t.Key {
				field = c
				break
			}
		}
	}
	e.Trace.Row(tab, field, v, "=", 0)
}

// extCurDrop – выход из процедуры глубины d: её переменные текущей строки больше не действуют.
func (e *Engine) extCurDrop(d int) {
	for k := range e.extCur {
		if k.Depth == d {
			delete(e.TsLoops, k)
			delete(e.extCur, k)
		}
	}
}
