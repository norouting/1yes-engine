// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package par

import (
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Выдача – по порядку входов при любом порядке запуска и числе горутин.
func TestMapOrder(t *testing.T) {
	for _, procs := range []int{1, 3, 8} {
		for _, cost := range [][]float64{nil, {1, 5, 2, 9, 0, 3, 3, 7, 1, 4}} {
			n := 10
			var got []int
			err := Map(Pool{Procs: procs, Cost: cost}, n, func(i int) (int, int) {
				time.Sleep(time.Duration((i*7)%5) * time.Millisecond)
				return i * i, 1
			}, func(i, r int) error {
				if r != i*i {
					t.Errorf("вход %d: %d", i, r)
				}
				got = append(got, i)
				return nil
			})
			if err != nil || !slices.Equal(got, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}) {
				t.Fatalf("procs %d: %v %v", procs, got, err)
			}
		}
	}
}

// Одна горутина запускает строго по убыванию цены (равные – по номеру).
func TestMapCostOrder(t *testing.T) {
	var started []int
	cost := []float64{1, 5, 2, 9, 0, 5}
	err := Map(Pool{Procs: 1, Cost: cost}, len(cost), func(i int) (int, int) {
		started = append(started, i)
		return i, 0
	}, func(int, int) error { return nil })
	if err != nil || !slices.Equal(started, []int{3, 1, 5, 2, 0, 4}) {
		t.Fatalf("%v %v", started, err)
	}
}

// Сверх Hold запускается ближайший к выдаче вход: дешёвый ранний вход не ждёт, пока соберётся весь корпус.
func TestMapHold(t *testing.T) {
	var started []int
	cost := []float64{0, 1, 2, 3, 4, 5}
	err := Map(Pool{Procs: 1, Cost: cost, Hold: 2}, len(cost), func(i int) (int, int) {
		started = append(started, i)
		return i, 1
	}, func(int, int) error { return nil })
	// по цене – 5, 4, 3; готовых держим 3 > 2 – дальше ближайшие к выдаче: 0, 1, 2
	if err != nil || !slices.Equal(started, []int{5, 4, 3, 0, 1, 2}) {
		t.Fatalf("%v %v", started, err)
	}
}

// Ошибка выдачи останавливает запуск и возвращается.
func TestMapStop(t *testing.T) {
	var runs atomic.Int32
	stop := errors.New("стоп")
	err := Map(Pool{Procs: 2}, 1000, func(i int) (int, int) {
		runs.Add(1)
		time.Sleep(time.Millisecond)
		return i, 0
	}, func(i, _ int) error {
		if i == 3 {
			return stop
		}
		return nil
	})
	if !errors.Is(err, stop) || runs.Load() > 100 {
		t.Fatalf("%v, запусков %d", err, runs.Load())
	}
}

// Параллельно: каждый вход – ровно один раз, горутин не больше Procs.
func TestMapOnce(t *testing.T) {
	var mu sync.Mutex
	seen := map[int]int{}
	var cur, peak atomic.Int32
	cost := make([]float64, 200)
	for i := range cost {
		cost[i] = float64((i * 37) % 11)
	}
	err := Map(Pool{Procs: 4, Cost: cost, Hold: 10}, len(cost), func(i int) (int, int) {
		c := cur.Add(1)
		for p := peak.Load(); c > p && !peak.CompareAndSwap(p, c); p = peak.Load() {
		}
		mu.Lock()
		seen[i]++
		mu.Unlock()
		cur.Add(-1)
		return i, 1
	}, func(int, int) error { return nil })
	if err != nil || len(seen) != len(cost) || peak.Load() > 4 {
		t.Fatalf("%v: входов %d, горутин %d", err, len(seen), peak.Load())
	}
	for i, n := range seen {
		if n != 1 {
			t.Fatalf("вход %d – %d раз", i, n)
		}
	}
}
