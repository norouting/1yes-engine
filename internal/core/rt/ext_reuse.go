// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md): итоги функций ПовтИсп с неизвестным аргументом и общие у прогонов
// одного отчёта.
package rt

import (
	"slices"
	"sync"

	"github.com/1yes-pro/engine/internal/core/base"
)

// ПовтИсп с неизвестным аргументом. Платформа запоминает итог по значению аргумента; порт – только при известных
// аргументах, и вызов вида «ПовтИсп.Ф(Истина, ПараметрыСеанса.П)» исполнялся заново каждый раз (проверка
// использования идентификаторов объектов метаданных БСП – десятки раз за прогон). Неизвестные значения исполнитель не
// различает: повтор с неизвестным аргументом исполнил бы те же ветки, что и первый вызов, – итог запоминается с ключом
// «неизвестно» на месте аргумента, как с известными (только известный итог).

// extReuseUnknown – ключ неизвестного аргумента ПовтИсп.
type extReuseUnknown struct{}

// extReuseKeys – ключи аргументов ПовтИсп, где неизвестное значение – extReuseUnknown; ok false – есть другой аргумент
// без ключа (коллекция, частично известное значение).
func extReuseKeys(keys []any, vals []base.Value) ([]any, bool) {
	out := slices.Clone(keys)
	for i, k := range out {
		if k != nil {
			continue
		}
		if vals[i] != base.U {
			return nil, false
		}
		out[i] = extReuseUnknown{}
	}
	return out, true
}

// ReuseShared – итоги ПовтИсп одной стороны правки на весь отчёт (engine check: сценарий и прогоны контекстов – как
// один сеанс 1С, где кеш ПовтИсп уже заполнен). Сценарий записывает итоги (NewReuseShared), ReuseJoin оставляет те, что
// одинаковы до и после правки, и с этого момента прогоны только читают: какой прогон что посчитал первым, на отчёт не
// влияет. Без общих итогов каждый прогон контекста заново исполнял одни и те же служебные функции БСП (проверка
// идентификаторов объектов метаданных – до половины времени отчёта, 09.11).
type ReuseShared struct {
	mu   sync.Mutex
	rec  map[ReuseKey]reuseHit // запись сценария; nil – после ReuseJoin
	hits map[ReuseKey]reuseHit // для чтения прогонам после ReuseJoin
}

// reuseHit – итог вызова ПовтИсп и что он положил в журнал выражения (без меток вызовов: их номера – чужого прогона).
type reuseHit struct {
	ret base.Value
	dep []Dep
	fo  []string
}

// NewReuseShared – пустые итоги в записи.
func NewReuseShared() *ReuseShared { return &ReuseShared{rec: map[ReuseKey]reuseHit{}} }

// ReuseJoin – конец записи у a (до правки) и b (после): прогонам остаются итоги, которые сценарий получил с обеих
// сторон с одним ключом и одинаковым значением. Остальное прогоны считают сами: иначе прогон контекста до правки взял бы
// готовое, а после – исполнял, и разница служебного кода ушла бы в отчёт.
func ReuseJoin(a, b *ReuseShared) {
	a.mu.Lock()
	defer a.mu.Unlock()
	b.mu.Lock()
	defer b.mu.Unlock()
	a.hits, b.hits = map[ReuseKey]reuseHit{}, map[ReuseKey]reuseHit{}
	for k, x := range a.rec {
		if y, ok := b.rec[k]; ok && (base.Is(x.ret, y.ret) || base.SameExactType(x.ret, y.ret) && base.Eq(x.ret, y.ret)) {
			a.hits[k], b.hits[k] = x, y
		}
	}
	a.rec, b.rec = nil, nil
}

// recording – сценарий ещё записывает.
func (s *ReuseShared) recording() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rec != nil
}

// extReuseHit – итог ПовтИсп k из общих итогов отчёта (и в кеш прогона, как свой первый вызов).
func (e *Engine) extReuseHit(k ReuseKey) (base.Value, bool) {
	s := e.extReuse
	if s == nil || e.extReuseRec || e.Track {
		return nil, false
	}
	s.mu.Lock()
	h, ok := s.hits[k]
	s.mu.Unlock()
	if !ok {
		return nil, false
	}
	e.ReuseCache.Set(k, h.ret)
	if e.Exact {
		if e.ReuseLogs == nil {
			e.ReuseLogs = map[ReuseKey]ReuseLog{}
		}
		e.ReuseLogs[k] = ReuseLog{h.dep, h.fo}
		e.DepLog = append(e.DepLog, h.dep...)
		e.FoLog = append(e.FoLog, h.fo...)
	}
	return h.ret, true
}

// extReuseRecord – итог ret вызова ПовтИсп k (журналы с d0, f0; процедур правки до вызова – w0) в запись сценария:
// простое известное значение, вне отбора путей по возврату (stmtSplitCond) и если вызов не исполнял процедур правки.
func (e *Engine) extReuseRecord(k ReuseKey, ret base.Value, d0, f0 int, w0 int64) {
	if !e.extReuseRec || e.Track || e.RetWant != nil || e.extReuseWatch != w0 || ret == base.U || !base.Repeatable(ret) {
		return
	}
	dep := []Dep{}
	for _, x := range e.DepLog[min(d0, len(e.DepLog)):] {
		if x.T.In || x.T.Kind != Call {
			dep = append(dep, x)
		}
	}
	h := reuseHit{ret, dep, slices.Clone(e.FoLog[min(f0, len(e.FoLog)):])}
	s := e.extReuse
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.rec[k]; !ok && s.rec != nil {
		s.rec[k] = h
	}
}
