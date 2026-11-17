// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package base

import (
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
)

// TestBodiesAsMap – дерево тел против словаря с копией при разделении: случайные записи в разные версии, разделения
// (копия – обоим новые правщики), сборка из словаря; ключи – подряд, вразброс и большие. Каждая версия – как свой
// словарь, прежние версии не меняются.
func TestBodiesAsMap(t *testing.T) {
	rnd := rand.New(rand.NewPCG(5, 9))
	vals := make([]*Body, 64)
	for i := range vals {
		vals[i] = &Body{Tok: int64(i)}
	}
	key := func(r int) int64 {
		switch rnd.IntN(4) {
		case 0:
			return int64(rnd.IntN(r))
		case 1:
			return int64(rnd.IntN(40))
		case 2:
			return rnd.Int64()
		}
		return int64(rnd.IntN(1 << 20))
	}
	for round := range 200 {
		r := 50 << (round % 8)
		ts := []*bodies{{}}
		ms := []map[int64]*Body{{}}
		for range 2000 {
			i := rnd.IntN(len(ts))
			switch op := rnd.IntN(10); {
			case op < 7:
				k, v := key(r), vals[rnd.IntN(len(vals))]
				ts[i].set(k, v)
				ms[i][k] = v
			case op < 9:
				c := ts[i].share()
				ts, ms = append(ts, &c), append(ms, maps.Clone(ms[i]))
			default: // из словаря (NewState)
				ts, ms = append(ts, bodiesOf(ms[i])), append(ms, maps.Clone(ms[i]))
			}
			if len(ts) > 12 {
				d := rnd.IntN(len(ts))
				ts, ms = slices.Delete(ts, d, d+1), slices.Delete(ms, d, d+1)
			}
		}
		for i, tr := range ts {
			m := ms[i]
			if int(tr.n) != len(m) {
				t.Fatalf("раунд %d версия %d: ключей %d / %d", round, i, tr.n, len(m))
			}
			prev, first := int64(0), true
			for k, v := range tr.all {
				if !first && uint64(k) <= uint64(prev) {
					t.Fatalf("раунд %d версия %d: порядок обхода %d после %d", round, i, k, prev)
				}
				prev, first = k, false
				if m[k] != v {
					t.Fatalf("раунд %d версия %d: обход %d", round, i, k)
				}
			}
			for k, v := range m {
				if tr.get(k) != v {
					t.Fatalf("раунд %d версия %d: %d", round, i, k)
				}
			}
			for range 200 {
				k := key(r)
				if tr.get(k) != m[k] {
					t.Fatalf("раунд %d версия %d: нет ключа %d", round, i, k)
				}
			}
			if !maps.Equal(tr.dict(), m) {
				t.Fatalf("раунд %d версия %d: словарь", round, i)
			}
		}
	}
}
