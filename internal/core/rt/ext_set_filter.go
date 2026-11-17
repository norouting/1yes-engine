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
)

// Отбор набора записей регистра («Набор.Отбор.Объект.Установить(Ссылка)»): у порта Отбор – пустой объект, Установить –
// без следа, и правка, которая убрала или поменяла отбор, была «без изменений». А отбор решает, какие записи набор
// прочитает (Прочитать) и какие заменит (Записать с замещением: без отбора – весь регистр). Здесь Установить у отбора
// набора – поле и значение в свойства набора (extFilterKey), а событие move Прочитать и записи набора – с отбором
// (ExtFilterData): «Объект = <значение>», неиспользуемое поле – «(не используется)».

// extFilterKey – свойство набора: отбор, который поставил код ([][2]string: поле, значение текстом).
const extFilterKey = "\x00extfilter"

// ExtFilterData – ключ отбора в событии move.
const ExtFilterData = "filter"

// extSetFilter – вызов x(a) – «Набор.Отбор.Поле.Установить(Значение[, Использование])» у набора записей: отбор в
// свойства набора; ok=false – не он (аргументы не вычислены).
func (e *Engine) extSetFilter(x *bsl.M, a []bsl.Expr, st *base.State) bool {
	if x.Key != "установить" && x.Key != "set" || e.Trace == nil {
		return false
	}
	fld, ok := x.X.(*bsl.M)
	if !ok {
		return false
	}
	flt, ok := fld.X.(*bsl.M)
	if !ok || flt.Key != "отбор" && flt.Key != "filter" || !extPlainPath(flt.X) {
		return false
	}
	c, ok := e.Eval(flt.X, st).(*base.Coll)
	if !ok || c.Kind != "p:vt" || !st.R(c).P().Has("\x00regset") {
		return false
	}
	v := e.Args(a, st)
	text := "(не задано)"
	if len(v) > 0 {
		text = e.Trace.Value(v[0])
	}
	if len(v) > 1 && v[1] == false {
		text = "(не используется)"
	}
	var was [][2]string
	if en, ok := st.R(c).P().Get(extFilterKey); ok {
		was, _ = en.V.([][2]string)
	}
	now := make([][2]string, 0, len(was)+1)
	for _, p := range was {
		if p[0] != fld.Key {
			now = append(now, p)
		}
	}
	now = append(now, [2]string{fld.Key, fld.Name + " = " + text})
	st.W(c).P().Set(extFilterKey, base.H(now))
	return true
}

// extPlainPath – выражение – имя или цепочка свойств от имени (вычислить ещё раз – без побочных действий).
func extPlainPath(x bsl.Expr) bool {
	for {
		switch y := x.(type) {
		case *bsl.N:
			return true
		case *bsl.M:
			x = y.X
		default:
			return false
		}
	}
}

// extFilterText – отбор набора d, который поставил код, текстом («Объект = ..., Период = ...»); "" – не ставил.
func extFilterText(d *base.Props) string {
	en, ok := d.Get(extFilterKey)
	if !ok {
		return ""
	}
	ps, _ := en.V.([][2]string)
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p[1]
	}
	return strings.Join(out, ", ")
}
