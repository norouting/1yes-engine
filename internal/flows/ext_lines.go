// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"maps"

	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// extLineHit – hit без процедур правки, которые прогоны исполнили, но ни одного изменённого оператора (условия
// ветки) которых не исполнили ни до правки (la), ни после (lb): правка в ветке, которую открытие формы не выбирает
// (тип записи ставит само, другой выбирает нажатие), – как неисполненная, до неё ведут нажатия формы (ext_reach.go,
// rt/ext_lines.go). Изменение, строк которого перебор не знает (процедура не разбирается), – исполненное.
func extLineHit(before, after *source.Repo, edited *py.Dict[string, []string], hit map[Proc]bool,
	la, lb *rt.ExtLines) map[Proc]bool {
	if la == nil || lb == nil {
		return hit
	}
	out := maps.Clone(hit)
	for path, ns := range edited.All() {
		k, ok := extWatchMod(before, path)
		if !ok {
			continue
		}
		textA, okA := extReadText(before, path)
		textB, okB := extReadText(after, path)
		if !okA || !okB {
			continue
		}
		reached := map[string]bool{} // процедура → исполнено хоть одно изменение; нет ключа – изменений нет
		for _, c := range wChanges(textA, textB, false) {
			n := py.Lower(c.name)
			k.Proc = n
			reached[n] = reached[n] || c.ch.lineA == 0 && c.ch.lineB == 0 ||
				c.ch.lineA > 0 && la.Has(k, c.ch.lineA) || c.ch.lineB > 0 && lb.Has(k, c.ch.lineB)
		}
		for _, n := range ns {
			if r, ok := reached[n]; ok && !r {
				delete(out, Proc{path, n})
			}
		}
	}
	return out
}
