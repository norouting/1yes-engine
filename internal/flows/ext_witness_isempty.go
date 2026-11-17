// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import "strings"

// Реквизит-ссылка объекта формы под «Объект.Автор.Пустая()»: перебор даёт «при Объект.Автор.Пустая() = Ложь», но у
// нового объекта ядро знает реквизит пустым, и допущение известного не перекрывает – а данными сценария такое имя не
// шло: «Объект.Реквизит» идёт данными, только если после реквизита ничего нет (бенч мутантов 38:009:
// «Объект.Ссылка.Пустая()» → «Объект.Автор.Пустая()» в обработчике изменения поля – «без изменений»). Здесь
// «Объект.А.Пустая()» со значением перебора – реквизит А данными сценария: Истина – пусто, Ложь – «заполнено». Ссылка
// – не реквизит данных: новый или записанный объект решает ext_witness_newref.go.

// extEmptyData – ключ перебора k («объект.а.пустая()», текст name) со значением v – реквизит А данными сценария.
func extEmptyData(k, name string, v any) (string, any, bool) {
	b, ok := v.(bool)
	if !ok {
		return "", nil, false
	}
	for _, p := range [][2]string{{"объект.", ".пустая()"}, {"object.", ".isempty()"}} {
		attr, ok := strings.CutPrefix(k, p[0])
		if !ok {
			continue
		}
		if attr, ok = strings.CutSuffix(attr, p[1]); !ok || attr == "" || strings.ContainsAny(attr, ".()[ ") ||
			attr == "ссылка" || attr == "ref" {
			return "", nil, false
		}
		_, rest, _ := strings.Cut(name, ".")
		disp, _, _ := strings.Cut(rest, ".")
		if b {
			return disp, "", true
		}
		return disp, "заполнено", true
	}
	return "", nil, false
}
