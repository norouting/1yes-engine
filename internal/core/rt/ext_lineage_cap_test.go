// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Предел размера источника значения (ext_lineage_cap.go).
package rt

import (
	"fmt"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/py"
)

// Цепочка временных таблиц: колонка каждой берёт колонку прошлой трижды (ВЫБОР), источник растёт втрое на шаг.
func TestExtLinCap(t *testing.T) {
	saved := base.Ext
	t.Cleanup(func() { base.Ext = saved })
	sel := func(text string) QQuery {
		st := dcs.Statements(text)[0]
		q := dcs.Select(st.Text, st.Strings)
		if q == nil {
			t.Fatalf("не разобран: %s", text)
		}
		return q
	}
	chain := func(steps int) (*Dict, *Dict) {
		e := &Engine{sh: NewShared()}
		plin, temps := py.NewDict[string, *Dict](), py.NewDict[string, []*Dict]()
		lin := e.LinSelect(sel(`ВЫБРАТЬ &П КАК Х, 1 КАК Н`), plin, temps)
		for i := 0; i < steps; i++ {
			temps.Set(fmt.Sprint("т", i), lin)
			lin = e.LinSelect(sel(fmt.Sprintf(`ВЫБРАТЬ ВЫБОР КОГДА Т.Х > 0 ТОГДА Т.Х ИНАЧЕ Т.Х + 1 КОНЕЦ КАК Х, Т.Н КАК Н
				ИЗ Т%d КАК Т ГДЕ Т.Х > 0 И Т.Н = 1`, i)), plin, temps)
		}
		return dictGet(lin[0], "cols").(*Dict), lin[0]
	}
	size := func(v any) int { return linTreeSize(v, map[*Dict]int{}) }

	base.Ext = true
	cols, _ := chain(5) // 3^5 – под пределом: как у порта
	if x, _ := cols.Get("х"); dictGet(x.(*Dict), "k") != "case" || size(x) > extLinMax {
		t.Fatalf("малый источник: %v", x)
	}
	cols, part := chain(14)
	x, _ := cols.Get("х")
	if dictGet(x.(*Dict), "k") != "expr" || dictGet(x.(*Dict), "over") != int64(extLinMax) {
		t.Fatalf("большой источник не свёрнут: %v", dictGet(x.(*Dict), "k"))
	}
	if n, _ := cols.Get("н"); dictGet(n.(*Dict), "k") != "const" {
		t.Fatalf("малая колонка рядом: %v", n)
	}
	if w := dictGet(part, "where"); size(w) > extLinMax || linOwn(w) {
		t.Fatalf("условие: узлов %d", size(w))
	}

	base.Ext = false
	cols, _ = chain(14)
	if x, _ := cols.Get("х"); dictGet(x.(*Dict), "k") != "case" || size(x) <= extLinMax {
		t.Fatalf("Ext=false: источник изменился: %v", dictGet(x.(*Dict), "k"))
	}
}
