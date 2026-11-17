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
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Ветка модуля формы для нового объекта («Если Объект.Ссылка.Пустая() Тогда», «Если Параметры.Ключ.Пустая()») в
// процедуре, которую исполнил только сценарий записанного объекта (вызов напрямую, отложенные действия при открытии):
// перебор ставит «Объект.Ссылка.Пустая() = Истина», но ядро знает ссылку записанного непустой, допущение её не
// перекрывает – правка в ветке не исполнялась ни до, ни после (бенч мутантов 35:036). Здесь такой прогон – на новом
// объекте; так же – «ЭтоНовый()» модуля объекта в сценарии кода (ext_witness_new.go), зеркально – флаг из данных
// объекта на записанном (ext_witness_derived.go).

// extNewRefTests – проверки «объект новый», как их пишет код (нижний регистр, без пробелов), → значение у нового
// объекта.
var extNewRefTests = map[string]bool{"объект.ссылка.пустая()": true, "параметры.ключ.пустая()": true,
	"значениезаполнено(объект.ссылка)": false, "значениезаполнено(параметры.ключ)": false,
	"object.ref.isempty()": true, "parameters.key.isempty()": true, "valueisfilled(object.ref)": false,
	"valueisfilled(parameters.key)": false}

// extWitNewRef – прогон «при X» сценария spec записанного объекта объектного вида – на новом: допущение vals (имена –
// names) ставит проверке «объект новый» значение нового объекта.
func extWitNewRef(spec Spec, vals, names canon.Obj) bool {
	kind, _, _ := strings.Cut(pstr(get(spec, "base")), ".")
	if en, ok := source.RuTypes.Get(kind); ok {
		kind = en
	}
	if !truthy(get(spec, "existing")) || !extObjKinds[kind] {
		return false
	}
	return extWantsNew(vals, names)
}

// extWantsNew – допущение vals (имена – names) ставит проверке «объект новый» значение нового объекта. Такой прогон не
// уходит и на записанный объект ради имени, которое модуль вычисляет из данных объекта (ext_witness_derived.go): у
// записанного ссылка известна, допущение её не перекрывает, и ветка нового объекта закрыта («(записанный) при
// Объект.Ссылка.Пустая() = Истина, ТекОтчество = пусто» – бенч мутантов 09.11, набор 77:035).
func extWantsNew(vals, names canon.Obj) bool {
	for _, kv := range vals {
		n, _ := names.Get(kv.K)
		for _, k := range []string{kv.K, pstr(n)} {
			want, ok := extNewRefTests[strings.ReplaceAll(py.Lower(k), " ", "")]
			if v, isBool := kv.V.(bool); ok && isBool && v == want {
				return true
			}
		}
	}
	return false
}

// Зеркально – ветка записанного объекта («Если Не Объект.Ссылка.Пустая() Тогда» в обработчике поля) в процедуре,
// которую исполнил только сценарий нового объекта: перебор ставит «Объект.Ссылка.Пустая() = Ложь», ядро знает ссылку
// нового пустой – правка в ветке не исполнялась (бенч мутантов 07.11, набор 32:001: проверка присоединённых файлов
// перед завершением этапа). Такой прогон – на записанном объекте, если процедуру не исполнил сценарий записанного (его
// «при X» и так есть).

// extWitOldRef – прогон «при X» сценария spec нового объекта объектного вида – на записанном: допущение vals (имена –
// names) ставит проверке «объект новый» значение записанного, а процедуру proc модуля path не исполнил ни один
// сценарий записанного объекта (done).
func extWitOldRef(spec Spec, vals, names canon.Obj, done map[Proc]bool, path, proc string) bool {
	kind, _, _ := strings.Cut(pstr(get(spec, "base")), ".")
	if en, ok := source.RuTypes.Get(kind); ok {
		kind = en
	}
	if truthy(get(spec, "existing")) || !extObjKinds[kind] || done[Proc{path, py.Lower(proc)}] {
		return false
	}
	for _, kv := range vals {
		n, _ := names.Get(kv.K)
		for _, k := range []string{kv.K, pstr(n)} {
			want, ok := extNewRefTests[strings.ReplaceAll(py.Lower(k), " ", "")]
			if v, isBool := kv.V.(bool); ok && isBool && v != want {
				return true
			}
		}
	}
	return false
}

// extNewRefLabel – метка прогона на новом объекте: «(записанный)» и «записанный объект» базы – «(новый)» и «новый
// объект», иначе – пометкой в конце.
func extNewRefLabel(label string) string {
	for _, r := range [][2]string{{"(записанный)", "(новый)"}, {"записанный объект", "новый объект"}} {
		if strings.Contains(label, r[0]) {
			return strings.Replace(label, r[0], r[1], 1)
		}
	}
	return label + " (новый)"
}
