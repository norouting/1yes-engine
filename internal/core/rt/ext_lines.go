// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"cmp"
	"slices"
	"sync"

	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Правка в ветке, до которой сценарий формы не доходит (тип записи, который открытие ставит само, а другой выбирает
// нажатием пользователя), – в процедуре, которую сценарий исполнил: нажатия формы, которые ведут к правке
// (flows/ext_reach.go), брались только для неисполненных процедур, и отчёт был «без изменений» (бенч мутантов 41:026).
// Здесь прогоны проверки отмечают строки процедур правки (Facts.Watch), которые исполнили: правка, ни одной строки
// которой прогон не исполнил, – как неисполненная.

// ExtLines – (base.Ext) исполненные строки процедур правки по прогонам одной стороны проверки (горутины – под
// замком).
type ExtLines struct {
	mu  sync.Mutex
	got map[ExtWatchKey]map[int]bool
}

// NewExtLines – пустой учёт строк.
func NewExtLines() *ExtLines { return &ExtLines{got: map[ExtWatchKey]map[int]bool{}} }

// Has – строку line процедуры k исполнил хоть один прогон.
func (s *ExtLines) Has(k ExtWatchKey, line int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.got[k][line]
}

func (s *ExtLines) add(k ExtWatchKey, line int) {
	s.mu.Lock()
	if s.got[k] == nil {
		s.got[k] = map[int]bool{}
	}
	s.got[k][line] = true
	s.mu.Unlock()
}

// extLineAt – строка процедуры правки в учёте прогона.
type extLineAt struct {
	proc *bsl.Proc
	line int
}

// extLine – оператор (условие ветки) строки line исполняется: в процедуре правки на верху стека – в учёт строк
// (Facts.Lines; каждая строка – один раз за прогон).
func (e *Engine) extLine(line int) {
	if len(e.Stack) == 0 {
		return
	}
	f := e.Stack[len(e.Stack)-1]
	if f.Proc == nil || f.Ctx == nil {
		return
	}
	at := extLineAt{f.Proc, line}
	if e.extLineSeen[at] {
		return
	}
	if e.extLineSeen == nil {
		e.extLineSeen = map[extLineAt]bool{}
	}
	e.extLineSeen[at] = true
	if k := e.extWatchKey(f.Ctx, f.Proc.Key); e.extFacts.Watch[k] {
		e.extFacts.Lines.add(k, line)
	}
}

// ExtLineHit – процедура правки и строки, которые исполнили прогоны (раздача отчёта по экземплярам:
// flows/ext_shard.go).
type ExtLineHit struct {
	Key   ExtWatchKey
	Lines []int
}

// Hits – учёт строк списком: процедуры и строки по возрастанию.
func (s *ExtLines) Hits() []ExtLineHit {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ExtLineHit, 0, len(s.got))
	for k, ls := range s.got {
		h := ExtLineHit{Key: k}
		for l := range ls {
			h.Lines = append(h.Lines, l)
		}
		slices.Sort(h.Lines)
		out = append(out, h)
	}
	slices.SortFunc(out, func(a, b ExtLineHit) int {
		return cmp.Or(cmp.Compare(a.Key.Kind, b.Key.Kind), cmp.Compare(a.Key.Type, b.Key.Type),
			cmp.Compare(a.Key.Obj, b.Key.Obj), cmp.Compare(a.Key.Proc, b.Key.Proc))
	})
	return out
}

// AddHits – строки прогонов другого экземпляра – в учёт.
func (s *ExtLines) AddHits(hs []ExtLineHit) {
	for _, h := range hs {
		for _, l := range h.Lines {
			s.add(h.Key, l)
		}
	}
}
