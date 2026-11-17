// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// ExtShard – раздача прогонов контекстов ImpactRun по экземплярам исполнителя: в тяжёлом отчёте прогоны – почти всё
// время, а ядер у экземпляра Serverless Containers – до 4. Места записи, контексты и путь к правке детерминированы:
// помощник считает их сам и прогоняет свою долю сценариев волны, сборщик берёт итоги волн у помощников и собирает
// отчёт. Волны: 1 – контексты мест, 2 – они же при входах правки (их сценарии сборщик посылает готовыми). Кроме итогов
// прогонов помощник отдаёт исполненные ими строки правки (rt.ExtLines: правка, ни одной строки которой не исполнил
// ни один прогон, – как неисполненная).
type ExtShard struct {
	// Part, Of – помощник (Of > 0): его доля – сценарии волны с номером i % Of == Part. Итог доли – Out, и отчёт
	// обрывается её ошибкой (помощник отчёт не собирает).
	Part, Of int
	// Wave, Specs – (помощник) волна и сценарии второй волны; Key – ключ первой волны сборщика: у помощника контексты
	// другие (исходники или сборка исполнителя разошлись) – ошибка
	Wave  int
	Specs [][2]Spec
	Key   string
	// Out – (помощник) итоги доли по порядку, цена прогонов и side – строки правки, исполненные прогонами экземпляра
	Out func(got []canon.Obj, cost []float64, side canon.Obj) error
	// Run – (сборщик) итоги волны specs у помощников по порядку, цена их прогонов и side каждого помощника (сценарии
	// первой волны помощник считает сам, ключ их сверяет); ошибка – волну считает сам. Min – контекстов первой волны не
	// больше – всё сам.
	Run func(key string, wave int, specs [][2]Spec) (got []canon.Obj, cost []float64, sides []canon.Obj, err error)
	Min int

	lines [2]*rt.ExtLines // строки правки сторон проверки (Check: ra, rb)
}

// with – копия с учётом строк сторон проверки.
func (sh *ExtShard) with(a, b *rt.ExtLines) *ExtShard {
	c := *sh
	c.lines = [2]*rt.ExtLines{a, b}
	return &c
}

// extShardKey – ключ первой волны: её сценарии (до и после правки) по порядку.
func extShardKey(specs [][2]Spec) string {
	xs := make([]any, len(specs))
	for i, s := range specs {
		xs[i] = []any{s[0], s[1]}
	}
	h := sha1.Sum(canon.Encode(xs))
	return hex.EncodeToString(h[:])
}

// remote – сборщик раздаёт волны отчёта с contexts контекстами.
func (sh *ExtShard) remote(contexts int) bool {
	return sh != nil && sh.Of == 0 && sh.Run != nil && contexts > sh.Min
}

// side – строки правки сторон: {"lines": [до, после]}, сторона – [[вид, тип, объект, процедура, [строки]], ...].
func (sh *ExtShard) side() canon.Obj {
	sides := []any{}
	for _, l := range sh.lines {
		hs := []any{}
		if l != nil {
			for _, h := range l.Hits() {
				ls := make([]any, len(h.Lines))
				for i, n := range h.Lines {
					ls[i] = n
				}
				hs = append(hs, []any{h.Key.Kind, h.Key.Type, h.Key.Obj, h.Key.Proc, ls})
			}
		}
		sides = append(sides, hs)
	}
	return canon.O("lines", sides)
}

// extShardHits – строки правки помощника (side) по сторонам; не разобрано – ошибка.
func extShardHits(side canon.Obj) ([2][]rt.ExtLineHit, error) {
	var hits [2][]rt.ExtLineHit
	v, _ := side.Get("lines")
	sides, ok := v.([]any)
	if !ok || len(sides) != 2 {
		return hits, fmt.Errorf("строки правки помощника: не [до, после]")
	}
	for s, x := range sides {
		hs, ok := x.([]any)
		if !ok {
			return hits, fmt.Errorf("строки правки помощника: сторона – не список")
		}
		for _, h := range hs {
			xs, ok := h.([]any)
			if !ok || len(xs) != 5 {
				return hits, fmt.Errorf("строки правки помощника: процедура – не [вид, тип, объект, процедура, строки]")
			}
			var k [4]string
			for i := range k {
				if k[i], ok = xs[i].(string); !ok {
					return hits, fmt.Errorf("строки правки помощника: ключ процедуры – не строки")
				}
			}
			ls, ok := xs[4].([]any)
			if !ok {
				return hits, fmt.Errorf("строки правки помощника: строки – не список")
			}
			hit := rt.ExtLineHit{Key: rt.ExtWatchKey{Kind: k[0], Type: k[1], Obj: k[2], Proc: k[3]}}
			for _, l := range ls {
				n, ok := l.(int64)
				if !ok {
					return hits, fmt.Errorf("строки правки помощника: номер строки – не число")
				}
				hit.Lines = append(hit.Lines, int(n))
			}
			hits[s] = append(hits[s], hit)
		}
	}
	return hits, nil
}

// extShardPart – помощник: своя доля сценариев волны (первой – specs, второй – от сборщика) → Out; ошибка – итог
// ImpactRun.
func (r *impRun) extShardPart(sh *ExtShard, key string, specs [][2]Spec, same bool, gates map[Proc][]WitnessEdit,
	reach map[string]*impReachSide) error {
	if sh.Key != key {
		return fmt.Errorf("контексты помощника не те, что у сборщика: %.12s против %.12s", key, sh.Key)
	}
	if sh.Wave == 2 {
		specs = sh.Specs
	}
	keep := make([]bool, len(specs))
	for i := range specs {
		keep[i] = i%sh.Of == sh.Part
	}
	b := r.start(specs, same, nil, keep)
	got, err := r.finish(b, gates, reach)
	if err != nil {
		return err
	}
	var out []canon.Obj
	var cost []float64
	for i, g := range got {
		if keep[i] {
			out, cost = append(out, g), append(cost, b.cost(i))
		}
	}
	return sh.Out(out, cost, sh.side())
}

// extShardGot – итоги волны у помощников по порядку сценариев и цена прогонов; got nil – не вышло.
type extShardGot struct {
	got  []canon.Obj
	cost []float64
}

// extShardWave – (сборщик) итоги волны у помощников, их строки правки – в учёт сторон; не вышло – пусто (волну
// считает сам).
func extShardWave(sh *ExtShard, key string, wave int, specs [][2]Spec) extShardGot {
	got, cost, sides, err := sh.Run(key, wave, specs)
	if err != nil || len(got) != len(specs) || len(cost) != len(specs) {
		return extShardGot{}
	}
	var hits [][2][]rt.ExtLineHit
	for _, s := range sides { // разбор – до учёта: строки помощника, которого не разобрали, не попадут наполовину
		h, err := extShardHits(s)
		if err != nil {
			return extShardGot{}
		}
		hits = append(hits, h)
	}
	for _, h := range hits {
		for s, l := range sh.lines {
			if l != nil {
				l.AddHits(h[s])
			}
		}
	}
	return extShardGot{got, cost}
}
