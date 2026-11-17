// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package flows

import (
	"strconv"
	"testing"
)

// TestExtContextsCut – своё (только Go, base.Ext): контекстов сверх extContextsMax – объекты поровну (предел на объект
// снижается, малый объект – целиком), порядок тот же; в пределе – как у порта (impContexts на объект).
func TestExtContextsCut(t *testing.T) {
	counts := []int{100, 100, 75, 50, 15} // А, Б, В, Г, Д – вперемешку
	var all []*impCtx
	for i, left := 0, append([]int{}, counts...); ; i++ {
		k := i % len(left)
		if left[k] == 0 {
			if sum := left[0] + left[1] + left[2] + left[3] + left[4]; sum == 0 {
				break
			}
			continue
		}
		left[k]--
		all = append(all, &impCtx{typ: impT{"Document", strconv.Itoa(k)}, data: len(all)})
	}
	keep := extContextsCut(all)
	per := map[string]int{}
	last := -1
	for _, c := range keep {
		per[c.typ[1]]++
		if i := c.data.(int); i <= last {
			t.Fatalf("порядок нарушен: %d после %d", i, last)
		} else {
			last = i
		}
	}
	// 4q + 15 ≤ 200 → q = 46
	if len(keep) != 199 || per["0"] != 46 || per["1"] != 46 || per["2"] != 46 || per["3"] != 46 || per["4"] != 15 {
		t.Errorf("контекстов %d, по объектам %v; ждали 199: по 46 и 15", len(keep), per)
	}
	if got := extContextsCut(all[:150]); len(got) != 150 { // по 30 на объект – все
		t.Errorf("в пределе: %d из 150", len(got))
	}
}
