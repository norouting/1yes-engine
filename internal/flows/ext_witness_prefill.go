// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Вход перебора правки в ОбработкаЗаполнения («при ВидДоговора = ...») – значение реквизита в момент правки, а
// сценарий кода с Заполнить() ставит данные только после заполнения (rt/ext_prefill.go). Такой вход (prefill) ставит
// их сценарию кода и до Заполнить(): вызывающий задаёт реквизиты раньше, чем заполняет объект.

// extFillProc – процедура – ОбработкаЗаполнения.
func extFillProc(proc string) bool {
	p := py.Lower(proc)
	return p == "обработказаполнения" || p == "fillingprocessing"
}

// extInpPrefill – сценарий out входа контекста inp (impWith) с данными и до Заполнить(): только сценарий кода объекта
// obj входа, который вызывает Заполнить().
func extInpPrefill(out Spec, inp canon.Obj, obj string) Spec {
	if !base.Ext || !truthy(get(inp, "prefill")) || py.Lower(pstr(mustGet(out, "base"))) != py.Lower(obj) {
		return out
	}
	if code, ok := get(out, "code").(canon.Obj); ok && truthy(get(code, "fill")) {
		return set(out, "code", with(code, "prefill", true))
	}
	return out
}
