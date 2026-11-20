// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext)
package rt

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
)

// Пустое значение из данных сценария у реквизита с типом «характеристика» (набор типов значений вида характеристик,
// cfg:Characteristic.<Вид>) – Неопределено, как у составного типа: так его уже дают записи регистров (rec_default,
// reg_default). Порт давал «неизвестно»: соединение по такому полю (аналитика расходов строки документа с реестром
// документов в пакете проведения ERP) не решалось, его временная таблица и все запросы пакета по ней становились
// неизвестными, а наборы, собранные из них циклом, – уверенно пустыми.

// extEmptyValue – пустое значение типов поля: характеристика – Неопределено, прочее – base.EmptyValue.
func extEmptyValue(types []string) base.Value {
	if base.Ext && len(types) == 1 && strings.HasPrefix(types[0], "cfg:Characteristic.") {
		return nil
	}
	return base.EmptyValue(types)
}
