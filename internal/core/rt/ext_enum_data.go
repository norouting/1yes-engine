// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strings"

	"github.com/1yes-pro/engine/internal/py"
)

// Данные сценария у реквизита-перечисления: порт узнаёт значение только по имени или представлению («РеализацияКлиенту»),
// а «Перечисление.ХозяйственныеОперации.РеализацияКлиенту» – так значение пишут в коде и в ПредопределенноеЗначение, и
// так его передаёт агент SDD (D5: 112 раз) – читал как незнакомое представление: «заполнено неизвестным значением»,
// заметка в отчёт проверки не попадала, и каждое сравнение с перечислением в коде выходило неизвестным (ПродажиСервер.
// УстановитьДоступностьДоговора: видимость договора при известной операции – неизвестна, D5 S2). Здесь полная запись того
// же перечисления – его значение; «...ПустаяСсылка» – пустая ссылка.

// extEnumData – s – «Перечисление.Тип.Имя» («Перечисления.», «Enum.») перечисления typ: имя значения в нижнем
// регистре, empty – ПустаяСсылка; ok=false – не эта запись.
func extEnumData(s, typ string) (name string, empty, ok bool) {
	parts := strings.Split(py.Lower(py.Strip(s)), ".")
	if len(parts) != 3 || py.Strip(parts[1]) != py.Lower(typ) {
		return "", false, false
	}
	switch py.Strip(parts[0]) {
	case "перечисление", "перечисления", "enum", "enums":
	default:
		return "", false, false
	}
	name = py.Strip(parts[2])
	return name, name == "пустаяссылка" || name == "emptyref", true
}
