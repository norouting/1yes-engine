// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
)

// Обработчик записи формы ветвится по свойству ПараметрыЗаписи, которое передаёт команда кодом
// («Записать(Новый Структура("ЗапуститьПроверку"))»), а сценарий записывает кнопкой – платформа передаёт только режим
// записи, и допущение перебора «ПараметрыЗаписи.Свойство("Имя") = Истина» ядро не применяло: прогон «при X» был, но
// без изменений. Здесь такое допущение – ещё и данные сценария «ПараметрыЗаписи.Имя» = «заполнено»: свойство в
// структуре записи (rt/ext_write_params.go).

// extWriteParamsPassed – данные сценария формы data со свойствами ПараметрыЗаписи, которые допущения vals считают
// переданными.
func extWriteParamsPassed(data, vals canon.Obj) canon.Obj {
	for _, kv := range vals {
		if kv.V != true {
			continue
		}
		var rest string
		ok := false
		for _, p := range []string{"параметрызаписи.свойство('", "writeparameters.property('"} {
			if rest, ok = strings.CutPrefix(kv.K, p); ok {
				break
			}
		}
		name, tail, _ := strings.Cut(rest, "'")
		if !ok || name == "" || strings.ContainsAny(name, ".()[ ") || tail != ")" && !strings.HasPrefix(tail, ",") {
			continue
		}
		key := "ПараметрыЗаписи." + name
		if !slices.ContainsFunc(data, func(x canon.KV) bool { return py.Lower(x.K) == py.Lower(key) }) {
			data = append(data, canon.KV{K: key, V: "заполнено"})
		}
	}
	return data
}
