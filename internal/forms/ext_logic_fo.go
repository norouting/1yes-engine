// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Опции, которые прочитал код сценария (только Go, base.Ext; список – conform/EXT.md): для запроса данных базы отчёта –
// какие функциональные опции меняют лист (О7, 06-report-scenario.md).
package forms

// LogicRunFo – LogicRun и функциональные опции, которые прочитал код сценария (журнал входов: inputs.fo), – имена,
// как в коде, по порядку журнала, без повторов.
func LogicRunFo(repoName string, f, fo D) (D, D, D, []string) {
	s, j, res, state := logicRun(repoName, f, fo)
	var names []string
	seen := map[string]bool{}
	for _, r := range items(get(orD(get(state, "inputs")), "fo")) {
		n := pyStr(or(get(orD(r), "name"), ""))
		if n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	return s, j, res, names
}
