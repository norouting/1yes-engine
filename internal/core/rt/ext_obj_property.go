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

// Объект.Свойство("Имя"[, Значение]) у данных формы объекта (Объект формы, переданный в общий модуль): у порта метода нет –
// итог неизвестен, и решение по нему ветвилось («ИспользуютсяДоговораПоОперации = Объект.Свойство("ХозяйственнаяОперация")
// И ...» в ПродажиСервер.УстановитьДоступностьДоговора – видимость договора неизвестна при известных данных, D5 S2). У
// данных формы 1С отвечает составом реквизитов: реквизит объекта – Истина и его значение; имя не реквизит – как
// раньше, неизвестно (стандартные реквизиты, табличные части и реквизиты расширений ядро в AttrNames не держит).

// extObjProperty – Свойство у объекта сценария: реквизит объекта (AttrNames) – Истина и значение во втором параметре;
// ok=false – не знаем.
func (e *Engine) extObjProperty(a []bsl.Expr, st *base.State) (base.Value, bool) {
	if len(a) == 0 || a[0] == nil {
		return nil, false
	}
	n, isStr := e.Eval(a[0], st).(string)
	if !isStr {
		return nil, false
	}
	low := py.Lower(n)
	if _, has := e.AttrNames[low]; !has {
		return nil, false
	}
	if len(a) > 1 && a[1] != nil {
		x, ok := st.Obj.Get(low)
		if !ok {
			x = base.U
		}
		e.Assign(a[1], x, st, 0)
	}
	return true, true
}
