// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import "github.com/1yes-pro/engine/internal/core/base"

// Объект без основной формы объекта: без форм вовсе (служебный справочник, документ, который создаёт и проводит только
// код) или только с формами списка и выбора – элемент платформа открывает автоматической формой без модуля, а чаще
// его пишет код. Сценарий формы для такого объекта – ValueError «нет основной формы», и проверка правки его модулей не
// исполняла ничего. Под base.Ext сценарий без формы у такого объекта – сценарий кода: записать, провести – если
// сценарий проводит (события записи – те же, что у автоматической формы).

// extNoFormOp – операция сценария кода для объекта без основной формы объекта; ok=false – не base.Ext (как у порта).
func extNoFormOp(spec Spec) (string, bool) {
	if !base.Ext {
		return "", false
	}
	if truthy(get(spec, "post")) {
		return "post", true
	}
	return "write", true
}
