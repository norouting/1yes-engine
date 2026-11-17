// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/queries.py: ИТОГИ по строкам (q_totals_tree, _q_totals_spec)
package rt

import (
	"reflect"
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// qTotFn – _TOT_FN: агрегатные функции ИТОГИ.
var qTotFn = map[string]string{"сумма": "сумма", "sum": "сумма", "максимум": "максимум", "max": "максимум",
	"минимум": "минимум", "min": "минимум", "количество": "количество", "count": "количество", "среднее": "среднее",
	"avg": "среднее"}

var (
	qReTotBy      = pyre.MustCompile(`\b(?:ПО|BY)\b`, pyre.I)
	qReTotAgg     = pyre.MustCompile(`(\w+)\s*\(\s*(\w+)\s*\)(?:\s+(?:КАК|AS)\s+(\w+))?`, pyre.I)
	qReTotOverall = pyre.MustCompile(`ОБЩИЕ|OVERALL`, pyre.I)
	qReWord       = pyre.MustCompile(`\w+`, 0)
	qReTotPath    = pyre.MustCompile(`\w+(?:\s*\.\s*\w+)+`, 0)
)

// qTotalsSpec – _q_totals_spec: предложение ИТОГИ запроса → {"aggs": [][2]string (колонка результата, функция), "by":
// []OptStr (колонка | не Ok – ОБЩИЕ)} | nil – не по силам: агрегат не над колонкой результата или с другим именем,
// ИЕРАРХИЯ, ПЕРИОДАМИ, выражение группировки. sel – разбор запроса до ИТОГИ: группировка по полю источника («ПО
// Т.Поле») – колонка результата с этим полем (nil – None).
func qTotalsSpec(stmt string, sel *base.QQuery) *Dict {
	m := dcs.Mask(stmt)
	t := qReTotals.Search(m)
	if t == nil {
		return nil
	}
	te := t.End(0)
	p := qReTotBy.Search(m[te:])
	if p == nil {
		return nil
	}
	aggs := [][2]string{}
	for _, a := range dcs.SplitTop(stmt[te:te+p.Start(0)], ",") {
		a = py.Strip(a)
		if a == "" {
			continue
		}
		q := qReTotAgg.FullMatch(a)
		if q == nil {
			return nil
		}
		fn, ok := qTotFn[py.Lower(q.Group(1))]
		as := q.Group(3)
		if as == "" {
			as = q.Group(2)
		}
		if !ok || py.Lower(as) != py.Lower(q.Group(2)) {
			return nil
		}
		aggs = append(aggs, [2]string{py.Lower(q.Group(2)), fn})
	}
	by := []OptStr{}
	for _, b := range dcs.SplitTop(stmt[te+p.End(0):], ",") {
		b = py.Strip(b)
		switch {
		case qReTotOverall.FullMatch(b) != nil:
			by = append(by, OptStr{})
		case qReWord.FullMatch(b) != nil:
			by = append(by, OptStr{py.Lower(b), true})
		case sel != nil && qReTotPath.FullMatch(b) != nil:
			var path []string
			for _, x := range strings.Split(b, ".") {
				path = append(path, py.Lower(py.Strip(x)))
			}
			var col base.Tuple
			for _, c := range sel.Parts[0].Cols {
				if c[0] != "col" {
					continue
				}
				e, _ := c[2].(base.Tuple)
				if len(e) < 2 || e[0] != "path" {
					continue
				}
				ps, _ := e[1].(base.Tuple)
				if len(ps) != len(path) {
					continue
				}
				same := true
				for i, x := range ps {
					if py.Lower(x.(string)) != path[i] {
						same = false
						break
					}
				}
				if same {
					col = c
					break
				}
			}
			if col == nil {
				return nil
			}
			name, _ := col[1].(string)
			if name == "" {
				ps := col[2].(base.Tuple)[1].(base.Tuple)
				name = ps[len(ps)-1].(string)
			}
			by = append(by, OptStr{py.Lower(name), true})
		default:
			return nil
		}
	}
	if len(by) == 0 {
		return nil
	}
	return NewDict("aggs", aggs, "by", by)
}

// qKeyUnknown – _q_key(v)[0] == "?": неизвестное ни с чем не сливается (ключ – свой указатель).
func qKeyUnknown(k any) bool { return reflect.ValueOf(k).Kind() == reflect.Pointer }

// qTotalsTree – тело QTotalsTree (q_totals_tree).
func qTotalsTree(spec *Dict, cols, recs base.Tuple, order []QOrder) base.Tuple {
	lows := make([]string, len(cols))
	for i, c := range cols {
		lows[i] = c.(base.Tuple)[0].(string)
	}
	bys, _ := dictGet(spec, "by").([]OptStr)
	aggSpec, _ := dictGet(spec, "aggs").([][2]string)
	for _, b := range bys {
		if b.Ok && !slices.Contains(lows, b.V) {
			panic(&base.NotKnown{})
		}
	}
	for _, a := range aggSpec {
		if !slices.Contains(lows, a[0]) {
			panic(&base.NotKnown{})
		}
	}
	by := make([]int, len(bys))
	for k, b := range bys {
		by[k] = -1
		if b.Ok {
			by[k] = slices.Index(lows, b.V)
		}
	}
	type agg struct {
		i  int
		fn string
	}
	aggs := make([]agg, len(aggSpec))
	for k, a := range aggSpec {
		aggs[k] = agg{slices.Index(lows, a[0]), a[1]}
	}
	desc := map[string]bool{}
	for _, o := range order {
		if o.Desc && o.E[0] == "path" {
			p := o.E[1].(base.Tuple)
			desc[py.Lower(p[len(p)-1].(string))] = true
		}
	}
	type fix struct {
		i int
		v base.Value
	}
	node := func(rows []base.Tuple, fixed []fix) base.Tuple {
		vals := make(base.Tuple, len(cols))
		for i := range vals {
			vals[i] = base.NULL
		}
		for _, a := range aggs {
			col := make([]base.Value, len(rows))
			for j, r := range rows {
				col[j] = r[a.i]
			}
			vals[a.i] = qFold(a.fn, col, false)
		}
		for _, f := range fixed {
			vals[f.i] = f.v
		}
		return vals
	}
	var level func(rows []base.Tuple, k int, fixed []fix) base.Tuple
	level = func(rows []base.Tuple, k int, fixed []fix) base.Tuple {
		if k == len(by) {
			out := make(base.Tuple, len(rows))
			for j, r := range rows {
				out[j] = base.Tuple{slices.Clone(r), nil}
			}
			return out
		}
		i := by[k]
		if i < 0 {
			if len(rows) == 0 {
				panic(&base.NotKnown{}) // общие итоги пустого результата – не знаем, есть ли запись
			}
			return base.Tuple{base.Tuple{node(rows, fixed), level(rows, k+1, fixed)}}
		}
		type group struct {
			v    base.Value
			rows []base.Tuple
		}
		var groups []*group
		for _, r := range rows {
			v := r[i]
			switch v.(type) {
			case *base.Some, *base.Maybe:
				panic(&base.NotKnown{})
			}
			if v == base.U {
				panic(&base.NotKnown{})
			}
			kv := base.QKey(v)
			j := slices.IndexFunc(groups, func(g *group) bool {
				return base.Is(g.v, v) || !qKeyUnknown(kv) && base.QKey(g.v) == kv
			})
			if j < 0 {
				groups = append(groups, &group{v, []base.Tuple{r}})
			} else {
				groups[j].rows = append(groups[j].rows, r)
			}
		}
		if len(groups) > 1 {
			for _, g := range groups {
				if base.QSortKeyOf(g.v).Class > 4 {
					panic(&base.NotKnown{}) // порядок ссылок и прочего у платформы – не наш
				}
			}
			rev := desc[lows[i]]
			slices.SortStableFunc(groups, func(a, b *group) int {
				x, y := base.QSortKeyOf(a.v), base.QSortKeyOf(b.v)
				if rev {
					x, y = y, x
				}
				if x.Less(y) {
					return -1
				}
				if y.Less(x) {
					return 1
				}
				return 0
			})
		}
		out := make(base.Tuple, len(groups))
		for j, g := range groups {
			f := append(slices.Clone(fixed), fix{i, g.v})
			out[j] = base.Tuple{node(g.rows, f), level(g.rows, k+1, f)}
		}
		return out
	}
	rows := make([]base.Tuple, len(recs))
	for j, r := range recs {
		rows[j] = r.(base.Tuple)[0].(base.Tuple)
	}
	return level(rows, 0, nil)
}
