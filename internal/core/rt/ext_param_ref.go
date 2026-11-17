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
	"github.com/1yes-pro/engine/internal/py"
)

// Пустая ссылка своего типа у параметра открытия без типа («Параметры.Основание»): данные сценария «Документ.Тест.
// ПустаяСсылка» – у порта строка (у Основание – Неопределено), и «ЗначениеЗаполнено(Основание) ИЛИ ТипЗнч(Основание) =
// Тип("ДокументСсылка.Тест")» на ней не отличить от Неопределено. Перебор «при X» ставит так пусто с ТипЗнч ссылочного
// типа (flows/ext_witness_procparam.go).

// extParamRef – значение данных value параметра без типа – «Вид.Тип.ПустаяСсылка» вида ссылки: пустая ссылка (ok).
func extParamRef(value any) (base.Value, bool) {
	s, ok := value.(string)
	if !ok {
		return nil, false
	}
	parts := strings.Split(py.Strip(s), ".")
	if len(parts) != 3 || py.Lower(parts[2]) != "пустаяссылка" && py.Lower(parts[2]) != "emptyref" || parts[1] == "" {
		return nil, false
	}
	kind := base.Get(base.KindByName, py.Lower(parts[0]), "")
	ref := base.Get(base.KindRef, kind, "")
	if ref == "" {
		return nil, false
	}
	return &base.Ref{Kind: "empty", Type: ref + "." + py.Lower(parts[1])}, true
}
