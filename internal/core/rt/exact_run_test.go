// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/posting.py, engine/core/rt/foreign.py, engine/core/rt/start.py: прогоны exact (conform/py/gen_rt_exact.py)
package rt_test

import (
	"bytes"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// Поведенческие тесты exact Python (наборы записей и проведение, чужой объект, объект пишет код, подписки, основание
// входов, «может быть» у ключей и строк, ТипЗнч менеджера) через formcode.Run: эталон – conform/py/gen_rt_exact.py →
// testdata/rt/exact_run.json (формат start_run.json, случай – startRunCase). Случай, который упал на заглушке rt,
// пропускается (счёт по имени заглушки).
func TestExactRunAsPython(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/rt/exact_run.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	skip := map[string]int{}
	n, ok := 0, 0
	for _, r := range v.([]any) {
		row := r.(canon.Obj)
		name, _ := row.Get("name")
		args, _ := row.Get("args")
		want, _ := row.Get("want")
		var got any
		pending := func() (p bool) {
			defer func() {
				if r := recover(); r != nil {
					x, isP := r.(rt.Pending)
					if !isP {
						panic(fmt.Sprintf("%s: %v", name, r))
					}
					skip[x.What]++
					p = true
				}
			}()
			got = startRunCase(args.(canon.Obj))
			return false
		}()
		if pending {
			continue
		}
		n++
		g, w := canon.Encode(got), canon.Encode(want)
		if bytes.Equal(g, w) {
			ok++
			continue
		}
		gp, _ := canon.Parse(g)
		wp, _ := canon.Parse(w)
		p, a, b := canon.Diff(gp, wp)
		t.Errorf("exact_run %s\n  %s\n  go: %s\n  py: %s", name, p, a, b)
	}
	var sk []string
	for k, c := range skip {
		sk = append(sk, fmt.Sprintf("%s %d", k, c))
	}
	sort.Strings(sk)
	t.Logf("exact_run: случаев %d, сверено %d, совпало %d, ждут порта: %s", len(v.([]any)), n, ok,
		strings.Join(sk, ", "))
}
