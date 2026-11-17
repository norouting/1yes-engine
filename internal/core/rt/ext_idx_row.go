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

// Поле строки табличной части объекта по индексу: «Объект.Товары[Выборка.НомерСтроки - 1].Цена = ...», «Товары[Индекс].
// Поле = ...». Индекс неизвестен (номер строки из запроса или параметра) или строк не знаем (записанный объект) – у
// порта строка неизвестна, и присваивание её поля – без следа: правка, которая писала поле не в ту табличную часть или
// не то поле, была «без изменений» (бенч мутантов 55:049). Здесь – событие row: поле строк этой табличной части, как у
// поля строки в цикле по строкам, которых не знаем (TsLoops).

// extIdxRowField – присваивание t полю строки табличной части объекта по индексу; obj – значение «ТЧ[Индекс]».
func (e *Engine) extIdxRowField(t *bsl.M, obj, v base.Value, st *base.State) {
	ix, ok := t.X.(*bsl.I)
	if !ok || e.Trace == nil || !e.Exact || e.Meta == nil {
		return
	}
	if c, ok := obj.(*base.Coll); ok && c.Kind == "p:vtrow" {
		return // строка известна – её поле пишет SetMember (TraceRowField)
	}
	tab := e.extObjTs(e.Quiet(ix.X, st), st)
	if tab == "" {
		return
	}
	field := t.Name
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

// extObjTs – имя табличной части объекта, которая сейчас у объекта: заготовка (Sp table, tablex) или таблица с
// отметкой «\x00ts»; "" – не она.
func (e *Engine) extObjTs(v base.Value, st *base.State) string {
	switch x := v.(type) {
	case *base.Sp:
		if (x.Kind == "table" || x.Kind == "tablex") && st.Obj.Has(py.Lower(x.Name)) {
			return x.Name
		}
	case *base.Coll:
		if x.Kind != "p:vt" {
			return ""
		}
		if p := st.R(x).P(); p != nil {
			if m, ok := p.Get("\x00ts"); ok {
				if n, _ := m.V.(string); n != "" {
					if cur, _ := st.Obj.Get(py.Lower(n)); cur == base.Value(x) {
						return n
					}
				}
			}
		}
	}
	return ""
}
