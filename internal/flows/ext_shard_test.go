// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): раздача прогонов отчёта по экземплярам – строки правки помощника.
package flows

import (
	"reflect"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// Строки правки, исполненные прогонами помощника, доходят до сборщика через JSON (canon.Parse – числа int64) теми же
// и прибавляются к его своим; ответ помощника не того вида – ошибка, учёт сборщика не тронут.
func TestExtShardLines(t *testing.T) {
	a, b := rt.NewExtLines(), rt.NewExtLines()
	a.AddHits([]rt.ExtLineHit{{Key: rt.ExtWatchKey{Kind: "object", Type: "Документ", Obj: "тест", Proc: "передзаписью"},
		Lines: []int{7, 3}}, {Key: rt.ExtWatchKey{Kind: "form", Proc: "приоткрытии"}, Lines: []int{12}}})
	b.AddHits([]rt.ExtLineHit{{Key: rt.ExtWatchKey{Kind: "common", Obj: "общий", Proc: "записать"}, Lines: []int{5}}})
	worker := (&ExtShard{}).with(a, b)
	v, err := canon.Parse(canon.Encode(worker.side()))
	if err != nil {
		t.Fatal(err)
	}
	hits, err := extShardHits(v.(canon.Obj))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(hits[0], a.Hits()) || !reflect.DeepEqual(hits[1], b.Hits()) {
		t.Fatalf("строки помощника после JSON другие: %v", hits)
	}
	ca, cb := rt.NewExtLines(), rt.NewExtLines()
	ca.AddHits([]rt.ExtLineHit{{Key: rt.ExtWatchKey{Kind: "object", Type: "Документ", Obj: "тест", Proc: "передзаписью"},
		Lines: []int{1}}})
	coord := (&ExtShard{Run: func(string, int, [][2]Spec) ([]canon.Obj, []float64, []canon.Obj, error) {
		return []canon.Obj{{}}, []float64{0.5}, []canon.Obj{v.(canon.Obj)}, nil
	}}).with(ca, cb)
	if got := extShardWave(coord, "k", 1, make([][2]Spec, 1)); got.got == nil {
		t.Fatal("волна помощников не принята")
	}
	if !ca.Has(rt.ExtWatchKey{Kind: "object", Type: "Документ", Obj: "тест", Proc: "передзаписью"}, 1) ||
		!ca.Has(rt.ExtWatchKey{Kind: "object", Type: "Документ", Obj: "тест", Proc: "передзаписью"}, 7) ||
		!cb.Has(rt.ExtWatchKey{Kind: "common", Obj: "общий", Proc: "записать"}, 5) {
		t.Fatalf("строки помощника не прибавились: %v %v", ca.Hits(), cb.Hits())
	}
	bad := (&ExtShard{Run: func(string, int, [][2]Spec) ([]canon.Obj, []float64, []canon.Obj, error) {
		return []canon.Obj{{}}, []float64{0.5}, []canon.Obj{canon.O("lines", []any{[]any{[]any{"x"}}, []any{}})}, nil
	}}).with(rt.NewExtLines(), rt.NewExtLines())
	if got := extShardWave(bad, "k", 1, make([][2]Spec, 1)); got.got != nil {
		t.Fatal("ответ помощника не того вида принят")
	}
	short := (&ExtShard{Run: func(string, int, [][2]Spec) ([]canon.Obj, []float64, []canon.Obj, error) {
		return []canon.Obj{{}}, []float64{0.5}, nil, nil
	}}).with(nil, nil)
	if got := extShardWave(short, "k", 2, make([][2]Spec, 2)); got.got != nil {
		t.Fatal("итогов меньше, чем сценариев волны, – принято")
	}
}

// Ключ первой волны – её сценарии по порядку: другой порядок или сценарий – другой ключ.
func TestExtShardKey(t *testing.T) {
	a, b := canon.O("base", "Документ.А"), canon.O("base", "Документ.Б")
	k := extShardKey([][2]Spec{{a, b}, {b, b}})
	if k != extShardKey([][2]Spec{{a, b}, {b, b}}) {
		t.Fatal("ключ одной волны разный")
	}
	if k == extShardKey([][2]Spec{{b, b}, {a, b}}) || k == extShardKey([][2]Spec{{a, b}, {b, a}}) {
		t.Fatal("ключ не различает порядок и сценарий")
	}
}
