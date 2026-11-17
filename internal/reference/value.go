// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/reference/sheetcmp.py, engine/reference/shotmerge.py (значения JSON и операции над ними – как в Python)
//
// Package reference – сверка с настоящей 1С: сравнение табличных документов (наш лист против листа 1С: sheetcmp) и
// структура формы из кадра form-shot с местами элементов на кадрах (shotmerge). Входы – файлы form-shot (HTML и XLSX
// табличного документа, дерево UI Automation, структура формы JSON) и данные узла sheet (JSON) – как у Python, ответ –
// тот же байт в байт.
package reference

import (
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
)

// D – dict JSON: порядок вставки, правка по месту (pop и новая вставка – в конец).
type D = *py.Dict[string, any]

// tup – tuple Python (в выводе repr – круглые скобки, с list не равен).
type tup []any

// FromJSON – значение canon.ParsePy (json.loads) → значения слоя: объект – D, список – []any, остальное – как есть.
func FromJSON(v any) any {
	switch x := v.(type) {
	case canon.Obj:
		d := py.NewDict[string, any]()
		for _, kv := range x {
			d.Set(kv.K, FromJSON(kv.V))
		}
		return d
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = FromJSON(e)
		}
		return out
	}
	return v
}

// typeName – type(v).__name__.
func typeName(v any) string {
	switch v.(type) {
	case nil:
		return "NoneType"
	case bool:
		return "bool"
	case int64, *big.Int, int:
		return "int"
	case float64:
		return "float"
	case string:
		return "str"
	case []any:
		return "list"
	case tup:
		return "tuple"
	case D, *omap:
		return "dict"
	case *oset:
		return "set"
	}
	return "object"
}

// get – d.get(k) (dflt – если ключа нет); не словарь – AttributeError.
func get(d any, k string, dflt any) any {
	m, ok := d.(D)
	if !ok {
		py.Throw("AttributeError", "'"+typeName(d)+"' object has no attribute 'get'")
	}
	if v, ok := m.Get(k); ok {
		return v
	}
	return dflt
}

// item – d[k]: нет ключа – KeyError, не словарь – TypeError.
func item(d any, k string) any {
	m, ok := d.(D)
	if !ok {
		if d == nil {
			py.Throw("TypeError", "'NoneType' object is not subscriptable")
		}
		py.Throw("TypeError", typeName(d)+" indices must be integers or slices, not str")
	}
	v, ok := m.Get(k)
	if !ok {
		py.Throw("KeyError", py.ReprStr(k))
	}
	return v
}

// list – значение как список для обхода (for x in v): список и кортеж – элементы, строка – символы, словарь – ключи;
// None и число – TypeError.
func list(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case tup:
		return x
	case string:
		out := []any{}
		for _, r := range x {
			out = append(out, string(r))
		}
		return out
	case D:
		out := []any{}
		for _, k := range x.Keys() {
			out = append(out, k)
		}
		return out
	}
	py.Throw("TypeError", "'"+typeName(v)+"' object is not iterable")
	return nil
}

// orList – v or [] для списка.
func orList(v any) []any {
	if !truthy(v) {
		return nil
	}
	return list(v)
}

// index – xs[i] Python: отрицательный – с конца; вне – IndexError; не целое – TypeError.
func index(xs []any, i any) any {
	n, ok := intOf(i)
	if !ok {
		py.Throw("TypeError", "list indices must be integers or slices, not "+typeName(i))
	}
	if n < 0 {
		n += len(xs)
	}
	if n < 0 || n >= len(xs) {
		py.Throw("IndexError", "list index out of range")
	}
	return xs[n]
}

// intOf – целое Python (int, bool) как int Go; ok = false – не целое.
func intOf(v any) (int, bool) {
	switch x := v.(type) {
	case int64:
		return int(x), true
	case int:
		return x, true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case *big.Int:
		if x.Sign() < 0 {
			return math.MinInt32, true
		}
		return math.MaxInt32, true
	}
	return 0, false
}

// mustInt – целое для range(): не целое – TypeError.
func mustInt(v any) int {
	n, ok := intOf(v)
	if !ok {
		py.Throw("TypeError", "'"+typeName(v)+"' object cannot be interpreted as an integer")
	}
	return n
}

// truthy – bool(v).
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case int64:
		return x != 0
	case int:
		return x != 0
	case *big.Int:
		return x.Sign() != 0
	case float64:
		return x != 0
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case tup:
		return len(x) > 0
	case D:
		return x.Len() > 0
	case *omap:
		return len(x.keys) > 0
	case *oset:
		return len(x.items) > 0
	case *pyDate:
		return x.kind != "timedelta" || x.days != 0 || x.secs != 0 || x.micros != 0
	}
	return true
}

// isNum – число Python (int, float, bool).
func isNum(v any) bool {
	switch v.(type) {
	case int64, int, *big.Int, float64, bool:
		return true
	}
	return false
}

func pynum(v any) any {
	if n, ok := v.(int); ok {
		return int64(n)
	}
	return v
}

// add, sub – a + b, a - b чисел; не число – TypeError.
func add(a, b any) any {
	if !isNum(a) || !isNum(b) {
		if sa, ok := a.(string); ok {
			if sb, ok := b.(string); ok {
				return sa + sb
			}
		}
		py.Throw("TypeError", "unsupported operand type(s) for +: '"+typeName(a)+"' and '"+typeName(b)+"'")
	}
	return py.Add(pynum(a), pynum(b))
}

func sub(a, b any) any {
	if !isNum(a) || !isNum(b) {
		py.Throw("TypeError", "unsupported operand type(s) for -: '"+typeName(a)+"' and '"+typeName(b)+"'")
	}
	return py.Sub(pynum(a), pynum(b))
}

func abs(a any) any {
	if !isNum(a) {
		py.Throw("TypeError", "bad operand type for abs(): '"+typeName(a)+"'")
	}
	return py.Abs(pynum(a))
}

// cmp – сравнение Python для «<»: числа (с bool), строки, кортежи и списки (поэлементно); иначе TypeError. ok = false –
// NaN (ни меньше, ни больше).
func cmp(a, b any) (int, bool) {
	if isNum(a) && isNum(b) {
		return py.Compare(pynum(a), pynum(b))
	}
	sa, aS := a.(string)
	sb, bS := b.(string)
	if aS && bS {
		return strings.Compare(sa, sb), true
	}
	la, aT := a.(tup)
	lb, bT := b.(tup)
	if !aT || !bT {
		xa, aL := a.([]any)
		xb, bL := b.([]any)
		aT, bT, la, lb = aL, bL, xa, xb
	}
	if aT && bT {
		for i := 0; i < len(la) && i < len(lb); i++ {
			if eq(la[i], lb[i]) {
				continue
			}
			return cmp(la[i], lb[i])
		}
		return len(la) - len(lb), true
	}
	py.Throw("TypeError", "'<' not supported between instances of '"+typeName(a)+"' and '"+typeName(b)+"'")
	return 0, false
}

func less(a, b any) bool { c, ok := cmp(a, b); return ok && c < 0 }

// le – a <= b.
func le(a, b any) bool { c, ok := cmp(a, b); return ok && c <= 0 }

// eq – a == b Python для значений JSON и кортежей: True == 1 == 1.0, list != tuple, словари – по парам.
func eq(a, b any) bool {
	if isNum(a) && isNum(b) {
		return py.Eq(pynum(a), pynum(b))
	}
	switch x := a.(type) {
	case nil:
		return b == nil
	case string:
		y, ok := b.(string)
		return ok && x == y
	case []any:
		y, ok := b.([]any)
		return ok && eqList(x, y)
	case tup:
		y, ok := b.(tup)
		return ok && eqList(x, y)
	case D:
		y, ok := b.(D)
		if !ok || x.Len() != y.Len() {
			return false
		}
		for k, v := range x.All() {
			w, ok := y.Get(k)
			if !ok || !eq(v, w) {
				return false
			}
		}
		return true
	case *oset:
		y, ok := b.(*oset)
		if !ok || len(x.items) != len(y.items) {
			return false
		}
		for _, v := range x.items {
			if !y.has(v) {
				return false
			}
		}
		return true
	}
	return false
}

func eqList(a, b []any) bool { return len(a) == len(b) && eqItems(a, b) }

func eqItems(a, b []any) bool {
	for i := range a {
		if !eq(a[i], b[i]) {
			return false
		}
	}
	return true
}

// contains – x in xs (список).
func contains(xs []any, x any) bool {
	return slices.ContainsFunc(xs, func(y any) bool { return eq(y, x) })
}

// keyOf – ключ хеша Python для словаря и множества: равные значения (1, 1.0, True) – один ключ; список и словарь –
// TypeError (unhashable).
func keyOf(v any) string {
	switch x := v.(type) {
	case nil:
		return "n"
	case string:
		return "s" + x
	case bool, int64, int, *big.Int, float64:
		v = pynum(v)
		if f, ok := v.(float64); ok {
			if math.IsNaN(f) {
				return "nan"
			}
			if f == math.Trunc(f) && !math.IsInf(f, 0) {
				b, _ := new(big.Float).SetFloat64(f).Int(nil)
				return "i" + b.String()
			}
			return "f" + strconv.FormatFloat(f, 'g', -1, 64)
		}
		if b, ok := v.(bool); ok {
			if b {
				return "i1"
			}
			return "i0"
		}
		return "i" + py.Str(v)
	case tup:
		var b strings.Builder
		b.WriteString("t(")
		for _, e := range x {
			k := keyOf(e)
			b.WriteString(strconv.Itoa(len(k)))
			b.WriteByte(':')
			b.WriteString(k)
		}
		b.WriteByte(')')
		return b.String()
	}
	py.Throw("TypeError", "unhashable type: '"+typeName(v)+"'")
	return ""
}

// omap – dict Python с ключами-значениями (числа, строки, кортежи): порядок вставки.
type omap struct {
	keys, vals []any
	idx        map[string]int
}

func newOmap() *omap { return &omap{idx: map[string]int{}} }

func (m *omap) get(k any) (any, bool) {
	if i, ok := m.idx[keyOf(k)]; ok {
		return m.vals[i], true
	}
	return nil, false
}

func (m *omap) set(k, v any) {
	key := keyOf(k)
	if i, ok := m.idx[key]; ok {
		m.vals[i] = v
		return
	}
	m.idx[key] = len(m.keys)
	m.keys = append(m.keys, k)
	m.vals = append(m.vals, v)
}

// setdefault – d.setdefault(k, v).
func (m *omap) setdefault(k, v any) any {
	if old, ok := m.get(k); ok {
		return old
	}
	m.set(k, v)
	return v
}

// oset – set Python: обход – в порядке вставки (Python – по хешам; там, где порядок доходит до ответа, он
// сортируется).
type oset struct {
	items []any
	idx   map[string]bool
}

func newOset() *oset { return &oset{idx: map[string]bool{}} }

func (s *oset) add(v any) {
	k := keyOf(v)
	if !s.idx[k] {
		s.idx[k] = true
		s.items = append(s.items, v)
	}
}

func (s *oset) has(v any) bool { return s.idx[keyOf(v)] }

// sorted – sorted(xs): устойчиво, сравнение Python.
func sorted(xs []any) []any {
	out := slices.Clone(xs)
	slices.SortStableFunc(out, func(a, b any) int {
		if less(a, b) {
			return -1
		}
		if less(b, a) {
			return 1
		}
		return 0
	})
	return out
}

// maxOf – max(xs) (dflt – если пусто): первый наибольший.
func maxOf(xs []any, dflt any) any {
	if len(xs) == 0 {
		return dflt
	}
	m := xs[0]
	for _, x := range xs[1:] {
		if less(m, x) {
			m = x
		}
	}
	return m
}

// str – str(v) Python.
func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return repr(v)
}

// repr – repr(v) Python для значений JSON, кортежей, словарей и множеств слоя.
func repr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	case int64, *big.Int, float64:
		return py.Str(x)
	case int:
		return strconv.Itoa(x)
	case string:
		return py.ReprStr(x)
	case []any:
		return "[" + reprJoin(x) + "]"
	case tup:
		if len(x) == 1 {
			return "(" + repr(x[0]) + ",)"
		}
		return "(" + reprJoin(x) + ")"
	case D:
		parts := []string{}
		for k, e := range x.All() {
			parts = append(parts, py.ReprStr(k)+": "+repr(e))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case *omap:
		parts := []string{}
		for i, k := range x.keys {
			parts = append(parts, repr(k)+": "+repr(x.vals[i]))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case *oset:
		if len(x.items) == 0 {
			return "set()"
		}
		return "{" + reprJoin(x.items) + "}"
	}
	return "<object>"
}

func reprJoin(xs []any) string {
	parts := make([]string, len(xs))
	for i, e := range xs {
		parts[i] = repr(e)
	}
	return strings.Join(parts, ", ")
}

// slice – s[:n] по символам.
func slice(s string, n int) string { return py.Slice(s, 0, n) }

// strOf – значение-строка (методы str): не строка – AttributeError.
func strOf(v any, method string) string {
	s, ok := v.(string)
	if !ok {
		py.Throw("AttributeError", "'"+typeName(v)+"' object has no attribute '"+method+"'")
	}
	return s
}

// in – x in y: подстрока строки, элемент списка, ключ словаря.
func in(x, y any) bool {
	switch c := y.(type) {
	case string:
		s, ok := x.(string)
		if !ok {
			py.Throw("TypeError", "'in <string>' requires string as left operand, not "+typeName(x))
		}
		return strings.Contains(c, s)
	case []any:
		return contains(c, x)
	case tup:
		return contains(c, x)
	case D:
		s, ok := x.(string)
		return ok && c.Has(s)
	}
	py.Throw("TypeError", "argument of type '"+typeName(y)+"' is not iterable")
	return false
}
