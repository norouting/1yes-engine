// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт conform/py/gen_rt_mxlmove.py: эталоны раздела «движения» (rt/movements.py)
package rt_test

import (
	"bytes"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/py"
)

// Проведение документа в режиме движений (formcode.Run с Movements): эталон – conform/py/gen_rt_mxlmove.py →
// testdata/rt/movements_run.json (формат start_run.json: аргументы, ответы функций-аргументов, результат целиком).
// Случай, который упал на заглушке rt, пропускается (счёт по имени заглушки).
func TestMovementsAsPython(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/rt/movements_run.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	skip := map[string]int{}
	n, ok := 0, 0
	for _, r := range v.([]any) {
		row := r.(canon.Obj)
		name, _ := row.Get("name")
		args, _ := row.Get("args")
		want, _ := row.Get("want")
		var got any
		if mvPending(skip, func() { got = startRunCase(args.(canon.Obj)) }, name) {
			continue
		}
		n++
		if !mvSame(t, "movements "+name.(string), got, want) {
			continue
		}
		ok++
	}
	t.Logf("movements: сверено %d, совпало %d, ждут порта: %s", n, ok, mvSkipped(skip))
}

// mvPending – f(); заглушка rt – в счёт skip (true).
func mvPending(skip map[string]int, f func(), name any) (p bool) {
	defer func() {
		if r := recover(); r != nil {
			x, isP := r.(rt.Pending)
			if !isP {
				panic(fmt.Sprintf("%v: %v", name, r))
			}
			skip[x.What]++
			p = true
		}
	}()
	f()
	return false
}

func mvSame(t *testing.T, what string, got, want any) bool {
	g, w := canon.Encode(got), canon.Encode(want)
	if bytes.Equal(g, w) {
		return true
	}
	gp, _ := canon.Parse(g)
	wp, _ := canon.Parse(w)
	p, a, b := canon.Diff(gp, wp)
	t.Errorf("%s\n  %s\n  go: %s\n  py: %s", what, p, a, b)
	return false
}

func mvSkipped(skip map[string]int) string {
	var sk []string
	for k, c := range skip {
		sk = append(sk, fmt.Sprintf("%s %d", k, c))
	}
	sort.Strings(sk)
	return strings.Join(sk, ", ")
}

// mvOrigin – источник значения JSON (словарь, список) → *rt.Dict, []any.
func mvOrigin(v any) any {
	switch x := v.(type) {
	case canon.Obj:
		d := rt.NewDict()
		for _, kv := range x {
			d.Set(kv.K, mvOrigin(kv.V))
		}
		return d
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = mvOrigin(e)
		}
		return out
	}
	return v
}

// lineageBatch – lin_batch генератора: части каждого запроса пакета, временные таблицы – как у q_by_rows.
func lineageBatch(e *rt.Engine, text string, plin *py.Dict[string, *rt.Dict], temps *py.Dict[string, []*rt.Dict]) []any {
	tlin := temps.Copy()
	res := []any{}
	for _, s := range dcs.Statements(text) {
		var sel *base.QQuery
		if !s.Drop {
			sel = dcs.Select(s.Text, s.Strings)
		}
		if sel == nil {
			res = append(res, nil)
			continue
		}
		lin := e.LinSelect(sel, plin, tlin)
		if sel.Into != "" {
			tlin.Set(py.Lower(sel.Into), lin)
		}
		res = append(res, lin)
	}
	return res
}

// Откуда значения колонок пакета (lin_select) по разбору dcs.select: эталон – conform/py/gen_rt_mxlmove.py →
// testdata/rt/lineage.json.
func TestLineageAsPython(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/rt/lineage.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	top := v.(canon.Obj)
	object, _ := top.Get("object")
	m, err := meta.LoadMeta(object.(string))
	if err != nil {
		t.Fatal(err)
	}
	cases, _ := top.Get("cases")
	skip := map[string]int{}
	n, ok := 0, 0
	for _, r := range cases.([]any) {
		row := r.(canon.Obj)
		name, _ := row.Get("name")
		text, _ := row.Get("text")
		pj, _ := row.Get("plin")
		tj, _ := row.Get("temps")
		want, _ := row.Get("want")
		plin := py.NewDict[string, *rt.Dict]()
		for _, kv := range pj.(canon.Obj) {
			plin.Set(kv.K, mvOrigin(kv.V).(*rt.Dict))
		}
		temps := py.NewDict[string, []*rt.Dict]()
		for _, kv := range tj.(canon.Obj) {
			var parts []*rt.Dict
			for _, p := range kv.V.([]any) {
				parts = append(parts, mvOrigin(p).(*rt.Dict))
			}
			temps.Set(kv.K, parts)
		}
		e := &rt.Engine{Meta: &rt.Meta{Meta: m}}
		var got any
		if mvPending(skip, func() {
			if err := base.CatchAny(func() {
				got = canon.O("ok", startRunPlain(lineageBatch(e, text.(string), plin, temps), base.NewDumper(nil)))
			}); err != nil {
				got = canon.O("error", []any{err.PyType(), err.Error()})
			}
		}, name) {
			continue
		}
		n++
		if mvSame(t, "lineage "+name.(string), got, want) {
			ok++
		}
	}
	t.Logf("lineage: сверено %d, совпало %d, ждут порта: %s", n, ok, mvSkipped(skip))
}
