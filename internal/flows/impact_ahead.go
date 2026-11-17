// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Прогоны контекстов наперёд к engine/flows/impact.py (run, _pairs): у Python прогоны идут после contexts, а прогоны
// входов правки – после первой волны; здесь сценарии мест, которые нашёл sites, и входов правки по контекстам первой
// волны, у которых готовы прогоны, считаются в горутинах, пока главная считает дальше (места записи, путь к правке,
// входы). Волна берёт готовый или идущий прогон того же сценария (ключ – сценарий целиком, с порядком ключей), сбой
// – тоже: прогон детерминирован, повтор дал бы то же. Ненужное волне – выбрасывается. Ответ не меняется: меняется
// только, когда считается прогон.
// Помощник Go, порта Python нет.
package flows

import (
	"slices"
	"sync"
	"sync/atomic"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
)

// impAhead – прогоны наперёд одного ImpactRun; nil – без них (одна горутина).
type impAhead struct {
	r     *impRun
	same  bool
	mu    sync.Mutex
	cond  *sync.Cond
	idle  *sync.Cond              // очередь опустела или стоп: места наперёд ждут его
	runs  map[string]*impAheadRun // "a" | "b" + canon.Encode(сценарий)
	queue []*impAheadRun          // не начатые
	seq   int
	stop  bool
	wg    sync.WaitGroup
}

const (
	aheadQueued = iota
	aheadRunning
	aheadDone
	aheadDropped // снят из очереди: считает волна или не нужен
)

type impAheadRun struct {
	key   string
	b     bool // после правки
	spec  Spec
	chain bool    // до правки, не sure: сбой или вызов процедуры правки – и прогон после того же сценария
	cost  float64 // больше – раньше, равные – по порядку
	seq   int
	state int
	done  chan struct{}
	out   *impRunOut
	err   error
}

// newImpAhead – workers горутин наперёд (главная считает своё); workers < 1 – nil.
func newImpAhead(r *impRun, same bool, workers int) *impAhead {
	if workers < 1 {
		return nil
	}
	h := &impAhead{r: r, same: same, runs: map[string]*impAheadRun{}}
	h.cond = sync.NewCond(&h.mu)
	h.idle = sync.NewCond(&h.mu)
	h.wg.Add(workers)
	for range workers {
		go h.work()
	}
	return h
}

func impAheadKey(b bool, spec Spec) string {
	if b {
		return "b" + string(canon.Encode(spec))
	}
	return "a" + string(canon.Encode(spec))
}

// add – прогон сценария наперёд, если его ещё нет ни здесь, ни в памяти прогонов.
func (h *impAhead) add(b bool, spec Spec, chain bool, cost float64) {
	if h == nil {
		return
	}
	key := impAheadKey(b, spec)
	mk := impMemoKey{h.r.after, "b:" + key[1:], h.r.filesKey}
	if !b {
		mk = impMemoKey{h.r.before, "a:" + SpecKey(spec), h.r.filesKey}
	}
	if h.r.memo.has(mk) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.stop {
		return
	}
	if e := h.runs[key]; e != nil {
		e.chain = e.chain || chain
		if e.state == aheadQueued && cost > e.cost {
			e.cost = cost
		}
		return
	}
	h.seq++
	e := &impAheadRun{key: key, b: b, spec: spec, chain: chain, cost: cost, seq: h.seq, done: make(chan struct{})}
	h.runs[key] = e
	h.queue = append(h.queue, e)
	h.cond.Signal()
}

// site – сценарии контекстов места (contexts, spec): вариант × Загрузка. Место в изменённой процедуре после правки –
// прогон после (пара), прочие – прогон до и, если правка не только тела процедур, после. Место не по форме – мимо:
// исключение даст contexts, в порядке Python.
func (h *impAhead) site(x any) {
	s, ok := x.(canon.Obj)
	if h == nil || !ok {
		return
	}
	defer func() { _ = recover() }()
	for _, v := range impVariants(s) {
		after := truthy(get(v, "in_edit")) && gets(v, "side") == "after"
		for _, load := range impLoads(v) {
			_, code := impKey(v, load)
			spec := impSpec(impNewCtx(v, code))
			if !after {
				h.add(false, spec, h.same, 0)
			}
			if after || !h.same {
				h.add(true, spec, false, 0)
			}
		}
	}
}

// shadow – места записи наперёд: файлы order (sites идёт по ним по порядку) – в горутинах с конца, у каждого файла
// свой ValFlow (память вывода горутины за весь sites – сотни МБ живой кучи), у всех – свой Index (память вывода с
// бюджетом и счётчик урезанного поиска у sites – свои: от них зависит ответ). Найденное – только в прогоны наперёд;
// ошибка или паника файла – мимо. Ищут только на простаивающих ядрах: пока в очереди есть прогоны – ждут, слот – на
// один файл (иначе дублирующий поиск отнимает ядра у прогонов: e3 при 8 горутинах и поиске на всё время sites – 90 с,
// только на простаивающих – 69 с; e03 без поиска наперёд – 14 с, с ним – 12 с). → stop: sites закончил – больше не
// искать.
func (h *impAhead) shadow(order []string, affected []impT) func() {
	if h == nil {
		return func() {}
	}
	workers := max(1, (h.r.procs-1)/2)
	halt := &atomic.Bool{}
	ix := newImpIx(h.r.before, h.r.after, h.r.edited, h.r.ix.search)
	ix.halt = halt
	ix.onSite = func(x any) {
		if !halt.Load() {
			h.site(x)
		}
	}
	aff := make([][2]string, len(affected))
	for i, t := range affected {
		aff[i] = t
	}
	var next atomic.Int64
	h.wg.Add(workers)
	for range workers {
		go func() {
			defer h.wg.Done()
			for h.waitIdle(halt) {
				n := int(next.Add(1))
				if n > len(order) {
					return
				}
				f := order[len(order)-n]
				func() {
					h.r.slots <- struct{}{}
					defer func() { <-h.r.slots }()
					defer func() { _ = recover() }()
					// свой ValFlow на файл: память вывода наперёд не копится за весь sites (у главного – своя)
					flow := NewValFlow(ix, aff)
					var out impSitesOut
					ix.fileSites(flow, f, affected, py.NewDict[impT, []string](), &out)
				}()
			}
		}()
	}
	return func() {
		halt.Store(true)
		h.mu.Lock()
		h.idle.Broadcast()
		h.mu.Unlock()
	}
}

// waitIdle – ждать, пока в очереди есть прогоны; false – больше не искать (стоп или sites закончил).
func (h *impAhead) waitIdle(halt *atomic.Bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for len(h.queue) > 0 && !h.stop && !halt.Load() {
		h.idle.Wait()
	}
	return !h.stop && !halt.Load()
}

// pair – прогоны пары сценариев волны (_pairs): до правки, после – если sure, иначе по итогу прогона до.
func (h *impAhead) pair(sa, sb Spec, cost float64) {
	sure := !h.same || !pyEq(sa, sb)
	h.add(false, sa, !sure, cost)
	if sure {
		h.add(true, sb, false, cost)
	}
}

func (h *impAhead) work() {
	defer h.wg.Done()
	for {
		h.mu.Lock()
		for len(h.queue) == 0 && !h.stop {
			h.cond.Wait()
		}
		if len(h.queue) == 0 {
			h.mu.Unlock()
			return
		}
		best := 0
		for i, e := range h.queue {
			if q := h.queue[best]; e.cost > q.cost || e.cost == q.cost && e.seq < q.seq {
				best = i
			}
		}
		e := h.queue[best]
		h.queue = slices.Delete(h.queue, best, best+1)
		if len(h.queue) == 0 {
			h.idle.Broadcast()
		}
		e.state = aheadRunning
		h.mu.Unlock()
		e.out, e.err = h.r.compute(e.b, e.spec)
		h.mu.Lock()
		e.state = aheadDone
		chain := e.chain
		h.mu.Unlock()
		close(e.done)
		if chain && e.err == nil && (e.out.err != nil || e.out.calls(h.r.watch)) {
			h.add(true, e.spec, false, e.cost)
		}
	}
}

// take – прогон наперёд того же сценария: готовый или идущий – его итог (ok); в очереди – снимается (считает волна).
func (h *impAhead) take(b bool, spec Spec) (*impRunOut, error, bool) {
	if h == nil {
		return nil, nil, false
	}
	key := impAheadKey(b, spec)
	h.mu.Lock()
	e := h.runs[key]
	if e == nil {
		h.mu.Unlock()
		return nil, nil, false
	}
	delete(h.runs, key)
	if e.state == aheadQueued {
		h.drop(e)
		h.mu.Unlock()
		return nil, nil, false
	}
	h.mu.Unlock()
	<-e.done
	return e.out, e.err, true
}

// drop – снять из очереди (под mu).
func (h *impAhead) drop(e *impAheadRun) {
	e.state = aheadDropped
	h.queue = slices.DeleteFunc(h.queue, func(x *impAheadRun) bool { return x == e })
	if len(h.queue) == 0 {
		h.idle.Broadcast()
	}
}

// retain – волна keys началась: наперёд остаются только её идущие и готовые прогоны; в очереди снимаются все – и её
// (их возьмёт волна в своём порядке), и прочие; ненужные готовые выбрасываются, идущие дорабатывают впустую.
func (h *impAhead) retain(keys map[string]bool) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for k, e := range h.runs {
		if e.state == aheadQueued || !keys[k] {
			delete(h.runs, k)
		}
	}
	for _, e := range h.queue {
		e.state = aheadDropped
	}
	h.queue = nil
	h.idle.Broadcast()
}

// close – больше ничего не начинать; ждёт идущие (исходники правки вызывающий может убрать сразу после ImpactRun).
func (h *impAhead) close() {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.stop = true
	for _, e := range h.queue {
		e.state = aheadDropped
	}
	h.queue = nil
	h.runs = map[string]*impAheadRun{}
	h.mu.Unlock()
	h.cond.Broadcast()
	h.idle.Broadcast()
	h.wg.Wait()
}
