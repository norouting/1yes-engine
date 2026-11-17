// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md) Объект пишет код, а не форма: f["code"] = {"op", "posted"} сборки
// формы и логики → code_scenario ядра (rt.Code). Форма не открывается, её события не идут, проверку заполнения при
// записи и проведении платформа не делает – как у Об.Записать(РежимЗаписиДокумента.Проведение) в коде (engine repost
// --code: эталон 1С перепроводит документы программно).
package forms

import "github.com/1yes-pro/engine/internal/core/rt"

// extCodeOf – f["code"] → операция кода ("write" | "post" | "unpost" | "mark" | "check" | "call", как у flows) и
// «записанный документ проведён»; нет или не словарь – nil (пишет форма).
func extCodeOf(v any) *rt.Code {
	d := asD(v)
	if d == nil {
		return nil
	}
	return &rt.Code{Op: pyStr(or(get(d, "op"), "")), Posted: truthy(get(d, "posted"))}
}
