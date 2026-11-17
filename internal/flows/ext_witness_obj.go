// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Правка модуля объекта за условием на его реквизит: «Если ХранениеВБезопасномХранилище Тогда Если ЭтоНовый() Тогда
// УстановитьСсылкуНового(...)» в ПередЗаписью. Перебор «при X» давал реквизиту значение только допущением ядру, а
// допущение известного не перекрывает: реквизит записываемого объекта ядро знает из данных сценария (у нового – пусто),
// и ветка правки не исполнялась ни в одном прогоне «при X» – «без изменений» (бенч мутантов 3:054). У модуля формы
// «Объект.Реквизит» – уже данные сценария; здесь так же имя модуля объекта без точки и «ЭтотОбъект.Имя»: данные
// сценария ставят его, только если это реквизит объекта (иначе – неиспользованные данные, на прогон не влияют).

// extObjData – имя данных сценария (как в коде) для имени перебора k (текст shown) со значением данных val: имя модуля
// объекта без точки или «ЭтотОбъект.Имя». Переменную процедуры (и присвоенный ею реквизит) не отличить и не нужно:
// данные с именем не реквизита прогон не использует.
func extObjData(k, shown string, val any) (string, bool) {
	if !base.Ext || val == wMiss {
		return "", false
	}
	if root, attr, ok := strings.Cut(k, "."); ok {
		if root != "этотобъект" && root != "thisobject" {
			return "", false
		}
		k = attr
		_, shown, _ = strings.Cut(shown, ".")
	}
	if k == "" || strings.ContainsAny(k, ".()[") {
		return "", false
	}
	return shown, true
}

// extObjOwn – модуль правки mod (ключ допущений) – модуль объекта, который записывает сценарий spec (его base).
func extObjOwn(mod []any, spec canon.Obj) bool {
	if len(mod) != 3 || mod[0] != "object" {
		return false
	}
	ru, ok := impRU.Get(pstr(mod[1]))
	return ok && ru+"."+pstr(mod[2]) == pstr(get(spec, "base"))
}

// Строку («Если Вид = "Особый"») перебор порта данными не отдаёт (wData – только числа, булево, пусто/заполнено,
// перечисления и ссылки): реквизит, который сравнивают со строкой, оставался допущением, а его ядро знает – ветка не
// исполнялась. Строка в одну строку – данными как есть, кроме слов, которые данные сценария читают иначе (заполнено,
// №N – пример).

// extDataVal – значение данных сценария для значения перебора v (val – wData(v)).
func extDataVal(v, val any) any {
	s, ok := v.(string)
	if !base.Ext || val != wMiss || !ok || strings.Contains(s, "\n") {
		return val
	}
	if low := py.Lower(py.Strip(s)); low == "заполнено" || low == "filled" || strings.HasPrefix(low, "№") {
		return val
	}
	return s
}
