// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Мастер на данных базы клиента (только Go, base.Ext; список – conform/EXT.md): флаги тела сборки и подбора –
// base_data (данные базы клиента), request (запрос данных базы).
package service

import "github.com/1yes-pro/engine/internal/forms"

// buildOpts – base_data, request и all_options тела; без base.Ext сборка их не смотрит (forms.BuildWith – Build как
// есть), all_options – только с request (О6: все опции конфигурации в запросе).
func buildOpts(b any) forms.BuildOpts {
	return forms.BuildOpts{Base: forms.BaseDataOf(forms.FromJSON(get(b, "base_data"))), Request: truthy(get(b, "request")),
		AllOptions: get(b, "all_options") == true}
}
