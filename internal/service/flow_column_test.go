// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт conform/py/gen_flow_column.py (service/flow_column.json): путь колонки табличной части словами
// (engine/service/flow_lineage.py _chain, lines)
package service

import (
	"os"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/dcsfield"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/viz"
)

// flColumnTitles – titles_of: [[вид, имя, синоним, [[имя значения, синоним]]]] → Titles (nil – подписей нет).
func flColumnTitles(v any) *dcsfield.Titles {
	if v == nil {
		return nil
	}
	by := map[[2]string]*meta.Meta{}
	for _, x := range v.([]any) {
		p := x.([]any)
		m := &meta.Meta{Kind: p[0].(string), Name: p[1].(string), Synonym: p[2].(string)}
		for _, y := range p[3].([]any) {
			q := y.([]any)
			m.ValueNames = append(m.ValueNames, [2]string{q[0].(string), q[1].(string)})
		}
		by[[2]string{p[0].(string), p[1].(string)}] = m
	}
	return dcsfield.NewTitles(&dcs.MetaOf{Of: func(kind, name string) *meta.Meta { return by[[2]string{kind, name}] }})
}

// Узлы пути колонки из журнала нажатия (прогон теста ленты колонки) и свои – вложенный ВЫБОР, ЕСТЬNULL с параметром,
// сравнения, В (...), агрегаты, развилка флага, путь, которого словами не прочесть; с подписями метаданных и без.
func TestFlowColumnAsPython(t *testing.T) {
	b, err := os.ReadFile("../../testdata/service/flow_column.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	cases, _ := v.(canon.Obj).Get("cases")
	n := 0
	for _, c := range cases.([]any) {
		row := c.(canon.Obj)
		get := func(k string) any { x, _ := row.Get(k); return x }
		titles := flColumnTitles(get("metas"))
		node, obj := viz.FromJSON(get("node")), viz.FromJSON(get("obj"))
		var got any
		if err := base.CatchAny(func() {
			if get("kind") == "lines" {
				got = canon.O("ok", viz.ToObj(flowLines(node, get("title").(string), titles, obj, nil)))
				return
			}
			got = canon.O("ok", viz.ToObj(flChain(node, titles, obj, nil, get("by_rows") == true)))
		}); err != nil {
			got = canon.O("error", []any{err.PyType(), err.Error()})
		}
		n++
		g, w := canon.Encode(got), canon.Encode(get("want"))
		if string(g) == string(w) {
			continue
		}
		gp, _ := canon.Parse(g)
		wp, _ := canon.Parse(w)
		p, x, y := canon.Diff(gp, wp)
		t.Errorf("flow_column %s\n  %s\n  go: %s\n  py: %s", get("name"), p, x, y)
	}
	if n == 0 {
		t.Fatal("нет случаев")
	}
}
