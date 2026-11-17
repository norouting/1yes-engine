// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт поведения Python для данных flows: истинность, str(), Counter, sorted – на значениях канонического вида
// (canon.Obj, []any, string, int, int64, float64, bool, nil), как их видит Python после formcode.run.
package flows

import (
	"math/big"
	"slices"
	"strconv"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
)

// truthy – bool(v) Python.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case int:
		return x != 0
	case int64:
		return x != 0
	case *big.Int:
		return x.Sign() != 0
	case float64:
		return x != 0
	case []any:
		return len(x) > 0
	case []string:
		return len(x) > 0
	case canon.Obj:
		return len(x) > 0
	case canon.Set:
		return len(x) > 0
	}
	return true
}

// pstr – str(v) Python для значения канонического вида.
func pstr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return canon.PyRepr(out)
	}
	return canon.PyStr(v)
}

// toInt – целое из значения журнала (int, int64, float64 без дробной части); иначе 0.
func toInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	case bool:
		if x {
			return 1
		}
	case *big.Int:
		return int(x.Int64())
	}
	return 0
}

// isInt – isinstance(v, int) (bool – тоже int у Python).
func isInt(v any) bool {
	switch v.(type) {
	case int, int64, *big.Int, bool:
		return true
	}
	return false
}

// get – d.get(k) у словаря канонического вида; не словарь – nil.
func get(d any, k string) any {
	o, ok := d.(canon.Obj)
	if !ok {
		return nil
	}
	v, _ := o.Get(k)
	return v
}

// gets – d.get(k) строкой: не строка – "" (вызывающий проверяет истинность или сравнивает со строкой).
func gets(d any, k string) string {
	s, _ := get(d, k).(string)
	return s
}

// list – значение как список ([]any); не список – nil.
func list(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out
	}
	return nil
}

// set – dict[k] = v у упорядоченного словаря (замена на месте или в конец).
func set(o canon.Obj, k string, v any) canon.Obj {
	for i := range o {
		if o[i].K == k {
			o[i].V = v
			return o
		}
	}
	return append(o, canon.KV{K: k, V: v})
}

// with – {**o, k: v}: копия словаря с ключом.
func with(o canon.Obj, kv ...any) canon.Obj {
	out := slices.Clone(o)
	for i := 0; i < len(kv); i += 2 {
		out = set(out, kv[i].(string), kv[i+1])
	}
	return out
}

// pnum – число Python (bool – 0 или 1, int Go – int64) для сравнения; ok=false – не число.
func pnum(v any) (any, bool) {
	switch x := v.(type) {
	case bool:
		if x {
			return int64(1), true
		}
		return int64(0), true
	case int:
		return int64(x), true
	}
	return v, py.IsNum(v)
}

// pyEq – a == b Python для значений канонического вида (1 == 1.0 == True).
func pyEq(a, b any) bool {
	x, okA := pnum(a)
	y, okB := pnum(b)
	if okA || okB {
		return okA && okB && py.Eq(x, y)
	}
	switch x := a.(type) {
	case nil:
		return b == nil
	case string:
		y, ok := b.(string)
		return ok && x == y
	case []any:
		y := list(b)
		if y == nil || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !pyEq(x[i], y[i]) {
				return false
			}
		}
		return true
	case canon.Obj:
		y, ok := b.(canon.Obj)
		if !ok || len(x) != len(y) {
			return false
		}
		for _, kv := range x {
			w, ok := y.Get(kv.K)
			if !ok || !pyEq(kv.V, w) {
				return false
			}
		}
		return true
	}
	return false
}

// counter – collections.Counter: ключи в порядке первого появления, most_common – по убыванию, равные – в этом
// порядке (сортировка Python устойчива).
type counter[K comparable] struct {
	keys []K
	n    map[K]int
}

func newCounter[K comparable]() *counter[K] { return &counter[K]{n: map[K]int{}} }

func (c *counter[K]) add(k K, d int) {
	if _, ok := c.n[k]; !ok {
		c.keys = append(c.keys, k)
	}
	c.n[k] += d
}

func (c *counter[K]) get(k K) int { return c.n[k] }

// mostCommon – most_common(): по убыванию счёта, равные – в порядке вставки.
func (c *counter[K]) mostCommon() []K {
	out := slices.Clone(c.keys)
	slices.SortStableFunc(out, func(a, b K) int { return c.n[b] - c.n[a] })
	return out
}

// sum – sum(values()).
func (c *counter[K]) sum() int {
	s := 0
	for _, k := range c.keys {
		s += c.n[k]
	}
	return s
}

// moreIdx – «, ».join(items[:n]) + « и ещё N».
func joinMore(items []string, n int) string {
	head := items
	if len(head) > n {
		head = head[:n]
	}
	out := ""
	for i, x := range head {
		if i > 0 {
			out += ", "
		}
		out += x
	}
	if len(items) > n {
		out += " и ещё " + strconv.Itoa(len(items)-n)
	}
	return out
}

// uniq – list(dict.fromkeys(xs)).
func uniq(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// head – xs[:n] без выхода за границу.
func head[T any](xs []T, n int) []T {
	if n < 0 {
		n = 0
	}
	if len(xs) > n {
		return xs[:n]
	}
	return xs
}
