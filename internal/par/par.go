// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Package par – независимые прогоны на всех ядрах одного процесса (стенд, отчёт impact): запуск по убыванию цены –
// долгие первыми, чтобы в хвосте все не ждали одного долгого, выдача результатов – строго по порядку входов, как у
// последовательного исполнения; настройки сборщика мусора для таких процессов (GC).
// Помощник Go, порта Python нет: у Python параллельность – процессами.
package par

import (
	"cmp"
	"runtime"
	"slices"
	"sync"
)

// Pool – параметры Map.
type Pool struct {
	Procs int // горутин; <= 0 – GOMAXPROCS
	// Cost – оценка цены входа (больше – дольше; единицы любые); nil – запуск по порядку входов.
	Cost []float64
	// Hold – предел байт готовых результатов, которые ждут выдачи (ждут более ранний вход); 0 – без предела. Сверх
	// предела запускается ближайший к выдаче вход, а не самый дорогой: память – не на весь корпус, если ранний вход
	// дешёвый и по цене пошёл бы последним.
	Hold int
}

// Map – run(i) для каждого i из [0, n) в p.Procs горутинах, emit(i, r) – по возрастанию i в вызывающей горутине,
// как только готовы все предыдущие. run отдаёт результат и сколько байт он держит (для Hold). Ошибка emit – больше
// ничего не запускается и не выдаётся, Map ждёт запущенные и отдаёт её. Паника в run – падение процесса: ловить
// внутри run.
func Map[T any](p Pool, n int, run func(i int) (T, int), emit func(i int, r T) error) error {
	if n == 0 {
		return nil
	}
	procs := p.Procs
	if procs <= 0 {
		procs = runtime.GOMAXPROCS(0)
	}
	s := &sched[T]{n: n, hold: p.Hold, order: Order(p.Cost), started: make([]bool, n), ready: make([]bool, n),
		res: make([]T, n), size: make([]int, n)}
	s.cond = sync.NewCond(&s.mu)
	var wg sync.WaitGroup
	for range min(procs, n) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := s.next()
				if i < 0 {
					return
				}
				r, sz := run(i)
				s.done(i, r, sz)
			}
		}()
	}
	var err error
	for i := range n {
		r, ok := s.take(i)
		if !ok {
			break
		}
		if err = emit(i, r); err != nil {
			s.stop()
			break
		}
	}
	wg.Wait()
	return err
}

// Order – порядок запуска по убыванию цены, равные – по возрастанию номера; nil – nil (по порядку).
func Order(cost []float64) []int {
	if cost == nil {
		return nil
	}
	out := make([]int, len(cost))
	for i := range out {
		out[i] = i
	}
	slices.SortStableFunc(out, func(a, b int) int { return cmp.Compare(cost[b], cost[a]) })
	return out
}

type sched[T any] struct {
	mu      sync.Mutex
	cond    *sync.Cond
	n       int
	order   []int // nil – по порядку входов
	oi      int   // следующий в order (запущенные пропускаются)
	lo      int   // самый ранний не запущенный
	started []bool
	ready   []bool
	res     []T
	size    []int
	held    int // байт готовых, но не выданных
	hold    int
	stopped bool
}

// next – вход, который запустить, или -1: по цене, а сверх Hold – ближайший к выдаче.
func (s *sched[T]) next() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return -1
	}
	for s.lo < s.n && s.started[s.lo] {
		s.lo++
	}
	if s.lo >= s.n {
		return -1
	}
	i := s.lo
	if s.order != nil && (s.hold <= 0 || s.held <= s.hold) {
		for s.started[s.order[s.oi]] {
			s.oi++
		}
		i = s.order[s.oi]
	}
	s.started[i] = true
	return i
}

func (s *sched[T]) done(i int, r T, size int) {
	s.mu.Lock()
	s.res[i], s.size[i], s.ready[i] = r, size, true
	s.held += size
	s.mu.Unlock()
	s.cond.Broadcast()
}

// take – результат входа i, когда готов (false – остановлено).
func (s *sched[T]) take(i int) (T, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for !s.ready[i] && !s.stopped {
		s.cond.Wait()
	}
	var zero T
	if !s.ready[i] {
		return zero, false
	}
	r := s.res[i]
	s.res[i] = zero
	s.held -= s.size[i]
	return r, true
}

func (s *sched[T]) stop() {
	s.mu.Lock()
	s.stopped = true
	s.mu.Unlock()
	s.cond.Broadcast()
}
