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
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Сценарий формы создаёт новый объект командой «Создать»: ОбработкаЗаполнения получает ДанныеЗаполнения = Неопределено.
// Ввод на основании (из другого объекта, из списка с отбором, из кода Заполнить(Основание)) у порта не исполняется –
// правка в ветке «Если ДанныеЗаполнения <> Неопределено» / «Если ТипЗнч(ДанныеЗаполнения) = ...» была «без изменений»,
// хотя это обычный путь пользователя. Здесь, когда правка – в ОбработкаЗаполнения модуля объекта сценария, тот же
// сценарий формы на новом объекте вводом на основании: ДанныеЗаполнения и Параметры.Основание – неизвестное основание.

// ExtBasisNote – пояснение места «сценарий формы, ввод на основании».
const ExtBasisNote = "«сценарий формы, ввод на основании» – тот же сценарий на новом объекте, который вводят на " +
	"основании другого: ОбработкаЗаполнения получает основание (какое – неизвестно), а не Неопределено."

// extBasis – сценарий формы «ввод на основании» (и он же – для «при X», ext_formwit.go); ok=false – не нужен (on: с
// картой), у вида объекта нет нового или правка не в ОбработкаЗаполнения его модуля объекта.
func extBasis(spec Spec, ra, rb *Runner, edited *py.Dict[string, []string], on bool) (canon.Obj, extWitBase, bool) {
	if !on {
		return nil, extWitBase{}, false
	}
	kind, name, _ := strings.Cut(pstr(get(spec, "base")), ".")
	if en, ok := source.RuTypes.Get(kind); ok {
		kind = en
	}
	if !extObjKinds[kind] || !extFillEdited(edited, kind, name) {
		return nil, extWitBase{}, false
	}
	s, label := with(spec, "existing", false, "ext_basis", true), "сценарий формы, ввод на основании"
	x := extRunPair(s, label, "basis", ra, rb, edited)
	return x, extRanBase(s, label, x), true
}

// extFillEdited – правка в ОбработкаЗаполнения модуля объекта kind.name.
func extFillEdited(edited *py.Dict[string, []string], kind, name string) bool {
	for path, ns := range edited.All() {
		parts := strings.Split(path, "/")
		n := len(parts)
		if n < 4 || parts[n-1] != "ObjectModule.bsl" || parts[n-2] != "Ext" || parts[n-3] != name ||
			impKindOfDir[parts[n-4]] != kind {
			continue
		}
		for _, p := range ns {
			if p == "обработказаполнения" || p == "fillingprocessing" {
				return true
			}
		}
	}
	return false
}

// extMake – новый объект сценария не командой «Создать»: ввод на основании с неизвестным основанием (ext_basis);
// nil – «Создать», как у порта.
func extMake(spec Spec) *rt.Dict {
	if !base.Ext || !truthy(get(spec, "ext_basis")) {
		return nil
	}
	return rt.NewDict(rt.ExtBasis, true)
}
