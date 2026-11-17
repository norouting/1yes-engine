// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"github.com/1yes-pro/engine/internal/py"
)

// «Если ПустаяСтрока(Объект.Описание) Тогда Сообщить(...); Возврат» перед правкой: у порта перебор знает только
// ЗначениеЗаполнено, а ПустаяСтрока(X) – вызов неизвестной функции, одно имя целиком; допущение «ПустаяСтрока(...) =
// Ложь» ядро не применяет – на пустом реквизите сценария оно само вычислило Истина, и сценарий «при X» до правки за
// этой проверкой не доходил (бенч мутантов 13:004: `<> 0` → `= 0` в команде формы после такой проверки). Здесь
// ПустаяСтрока(X) – как Не ЗначениеЗаполнено(X): имя перебора – X (реквизит – данными сценария), домен – «пусто» и
// «заполнено».

// extBlankFuncs – ПустаяСтрока.
var extBlankFuncs = setOf("пустаястрока", "isblankstring")

// extBlankV – ПустаяСтрока(v) у значения перебора: пустая строка и строка из пробелов, «пусто», Неопределено – Истина;
// остальное (у числа, даты и булева – их представление) – Ложь.
func extBlankV(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return py.Strip(x) == ""
	case *wOpaque:
		return x == wEmpty
	}
	return false
}
