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
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Ветка модуля объекта «Если ЭтоНовый() Тогда» (защита «Если ЭтоНовый() Или Отказ Тогда Возврат» в ПередЗаписью,
// чтение прежних значений по Ссылка только у записанного) исполняется у нового объекта, а контексты вне формы пишут
// записанный, сценарий «провести новый» с пустыми реквизитами отказывает раньше – на проверке заполнения. Перебор
// значений правки находит «ЭтоНовый() = Истина», но допущение ядру известного не перекрывает: у записанного
// ЭтоНовый() – Ложь, и правку под этой веткой (убранный Возврат – бенч мутантов 12:035) не видел ни один прогон. Здесь
// значение перебора – состоянием объекта сценария кода: Истина – новый объект, реквизиты которого заполнил
// пользователь (неизвестны, rest), Ложь – записанный.

// extNewKeys – ключи перебора «ЭтоНовый()» объекта модуля.
var extNewKeys = []string{"этоновый()", "isnew()", "этотобъект.этоновый()", "thisobject.isnew()"}

// extNewOps – операции сценария кода, которые бывают и у нового объекта.
var extNewOps = []string{"write", "post", "check", "call"}

// extNewOf – значение «ЭтоНовый()» из допущений перебора a; ok=false – перебор его не ставит.
func extNewOf(a *WitnessAssume) (bool, bool) {
	for _, kv := range a.Values {
		if b, ok := kv.V.(bool); ok && slices.Contains(extNewKeys, kv.K) {
			return b, true
		}
	}
	return false, false
}

// extInpNew – сценарий out входа контекста inp (impWith) с состоянием объекта из перебора inp["new"]: только сценарий
// кода объекта obj входа, операция которого бывает у нового объекта (не проведённый, не пометка и не отмена
// проведения).
func extInpNew(out Spec, inp canon.Obj, obj string) Spec {
	isNew, ok := get(inp, "new").(bool)
	if !base.Ext || !ok || py.Lower(pstr(mustGet(out, "base"))) != py.Lower(obj) {
		return out
	}
	code, ok := get(out, "code").(canon.Obj)
	if !ok || !slices.Contains(extNewOps, pstr(get(code, "op"))) || truthy(get(code, "posted")) ||
		truthy(get(out, "existing")) != isNew {
		return out
	}
	out = set(out, "existing", !isNew)
	if isNew && !truthy(get(code, "rest")) {
		out = set(out, "code", set(slices.Clone(code), "rest", "unknown"))
	}
	return out
}

// extNewLabel – метка контекста label, сценарий которого вход перевёл в новый объект (spec – до, got – после).
func extNewLabel(label string, spec, got Spec) string {
	if !base.Ext || truthy(get(spec, "existing")) == truthy(get(got, "existing")) {
		return label
	}
	if truthy(get(got, "existing")) {
		return strings.ReplaceAll(label, ", новый", ", записанный")
	}
	if strings.Contains(label, "прочие реквизиты неизвестны") {
		return strings.ReplaceAll(label, ", записанный", ", новый")
	}
	return strings.ReplaceAll(label, ", записанный", ", новый, прочие реквизиты неизвестны")
}

// extNewPlaces – места контекста places, которые пишут объект в состоянии сценария got (spec – сценарий контекста):
// вход перевёл сценарий в новый объект (или в записанный) – место, которое получает объект другого состояния
// (ПолучитьОбъект() у записанного), его не пишет; любой код без своего контекста – пишет. Состояние не менялось –
// places.
func extNewPlaces(places []any, spec, got Spec) []any {
	isNew := !truthy(get(got, "existing"))
	if !base.Ext || truthy(get(spec, "existing")) == !isNew {
		return places
	}
	var keep []any
	for _, s := range places {
		if truthy(get(s, "universal")) || truthy(get(s, "existing")) != isNew {
			keep = append(keep, s)
		}
	}
	return keep
}
