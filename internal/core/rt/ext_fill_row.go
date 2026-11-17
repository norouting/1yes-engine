// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// ЗаполнитьЗначенияСвойств в строку табличной части объекта, строк которой прогон не знает (записанный объект): строка
// цикла по ней, найденная («Строки = Объект.Цены.НайтиСтроки(Отбор); ЗаполнитьЗначенияСвойств(Строки[0], Источник,
// "Цена")»), новая. Присваивание поля такой строки («Стр.Цена = ...») пишет событие row «может быть» (TsLoops,
// ext_found_rows.go, ext_idx_row.go), а копирование свойств – нет: правка, которая заполняла не ту табличную часть или
// не те поля, была «без изменений» (бенч мутантов 51:039). Здесь – то же событие row каждой колонке табличной части,
// которую вызов копирует: из списка свойств, иначе – свойства источника, если он известен.

// extFillRow – вызов ЗаполнитьЗначенияСвойств с аргументами a (значения v).
func (e *Engine) extFillRow(a []bsl.Expr, v []base.Value, st *base.State) {
	if len(a) < 2 || len(v) < 2 || a[0] == nil || e.Trace == nil || !e.Exact || e.Meta == nil {
		return
	}
	if c, ok := v[0].(*base.Coll); ok && c.Kind == "p:vtrow" {
		return // строка известна – её поля пишет FillProps
	}
	ts := ""
	if n, ok := a[0].(*bsl.N); ok {
		ts = e.TsLoops[TsLoopKey{e.Depth, n.Key}]
	}
	if ts == "" {
		ts = e.extRowExpr(a[0], st)
	}
	tm, ok := e.Meta.TS.Get(ts)
	if ts == "" || !ok || tm == nil || tm.Cols == nil {
		return
	}
	only, skip := metaRtNames(v, 2), metaRtNames(v, 3)
	var src *py.Dict[string, base.Value] // свойства известного источника; nil – неизвестен
	if c, ok := v[1].(*base.Coll); ok {
		if p := st.R(c).P(); p != nil && st.R(c).Partial == 0 {
			src = py.NewDict[string, base.Value]()
			for k, en := range p.All() {
				if !en.Implicit {
					src.Set(k, en.V)
				}
			}
		}
	}
	for _, c := range tm.Cols.Keys() {
		k := py.Lower(c)
		if skip[k] || only != nil && !only[k] || only == nil && (src == nil || !src.Has(k)) {
			continue
		}
		val := base.Value(base.U)
		if src != nil {
			if x, ok := src.Get(k); ok {
				val = x
			}
		}
		e.Trace.Row(ts, c, val, "=", 0)
	}
}
