// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Неопределено, присвоенное реквизиту объекта одного типа («Объект[Имя] = Неопределено» – так
// ОбщегоНазначенияУТКлиентСервер.ОчиститьНеиспользуемыеРеквизиты чистит скрытые реквизиты перед записью), платформа
// приводит к типу реквизита: в реквизите пустое значение (пустая ссылка, Ложь, 0, пустая строка, пустая дата). У Python
// в данных объекта остаётся Неопределено, и запрос по своему документу видел в колонке «нет значения»: условие
// «ДанныеДокумента.Флаг И ...» неизвестно, весь запрос неизвестен (ERP 2.6, принятие к учёту ОС: очищенные реквизиты
// НУ – пустой набор СтоимостьОС). Составной тип, хранилище и тип без известного пустого значения – как раньше.

// extAttrUndef – значение v, которое пишется в реквизит k (нижний регистр) объекта прогона.
func (e *Engine) extAttrUndef(k string, v base.Value) base.Value {
	if v != nil || e.Meta == nil || e.Meta.Meta == nil {
		return v
	}
	for n, a := range e.Meta.Attrs.All() {
		if py.Lower(n) == k {
			if ev := base.EmptyValue(a.Types); ev != nil && ev != base.U {
				return ev
			}
			return v
		}
	}
	return v
}
