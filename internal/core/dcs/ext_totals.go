// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Ресурсы схемы сверх оракула (только Go, base.Ext; список – conform/EXT.md): «Рассчитывать по» итогового поля.
package dcs

import (
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
)

// extTotalGroups – «Рассчитывать по» ресурсов (totalField/group) → {путь в нижнем регистре: группировки}: ресурс 1С
// считает только в группировках по этим полям, в остальных строках и в общем итоге – пусто. Ресурс, у которого есть
// итог без группировок, считается везде – его в словаре нет.
func extTotalGroups(root *etree.Element) map[string][]string {
	out := map[string][]string{}
	all := map[string]bool{}
	for _, t := range Kids(root, "totalField") {
		p := py.Lower(TextS(t, "dataPath"))
		var gs []string
		for _, g := range Kids(t, "group") {
			if s := py.Strip(g.Text); s != "" {
				gs = append(gs, s)
			}
		}
		if len(gs) == 0 {
			all[p] = true
			continue
		}
		out[p] = append(out[p], gs...)
	}
	for p := range all {
		delete(out, p)
	}
	return out
}
