// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Данные сценария «заполнено» у табличной части объекта («Объект.Товары = заполнено» перебора «при X», ответ
// мастера): у порта значение уходит в реквизит как есть – табличная часть подменяется заполненным значением, не
// таблицей, и Очистить, Добавить, Загрузить по ней ничего не делают и следа не оставляют («Если
// ЗначениеЗаполнено(Объект.Товары) Тогда ... Очистить и заполнить заново» – «без изменений»). Здесь – одна строка с
// пустыми значениями колонок: табличная часть заполнена, как у объекта, которому пользователь ввёл строку.

// extTsFilled – (base.Ext) строки табличной части из данных сценария value: «заполнено» – одна пустая строка | nil.
func extTsFilled(value any) []any {
	if !base.Ext {
		return nil
	}
	if s, ok := value.(string); ok {
		if low := py.Lower(py.Strip(s)); low == "заполнено" || low == "filled" {
			return []any{nil}
		}
	}
	return nil
}
