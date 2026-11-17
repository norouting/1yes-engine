// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/graph.py, engine/viz/document.py (значения JSON ответов графа и узлов схемы – как в Python)
//
// Package viz – схемы объекта 1Yes.Flow: слой метаданных (document: объект, его состав, поведение, связи и окружение
// – граф узлов и связей), граф метаданных продукта (graph: описания, события, права ролей), слой логики (logic, records,
// branches, condexpr: что делают события при «Записать» и «Провести» – из сводки сценария) и краткий режим (explain:
// вход модели и проверка ответа). Ответ – тот же, что у Python, байт в байт.
package viz

import (
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
)

// D – словарь узла схемы: порядок вставки, правка по месту.
type D = *py.Dict[string, any]

func newD(kv ...any) D {
	d := py.NewDict[string, any]()
	for i := 0; i < len(kv); i += 2 {
		d.Set(kv[i].(string), kv[i+1])
	}
	return d
}

func itoa(n int) string { return strconv.Itoa(n) }

func slicesClone[T any](s []T) []T { return slices.Clone(s) }

// typeName – type(v).__name__ значения JSON.
func typeName(v any) string {
	switch v.(type) {
	case nil:
		return "NoneType"
	case bool:
		return "bool"
	case int64, int, *big.Int:
		return "int"
	case float64:
		return "float"
	case string:
		return "str"
	case []any, []string:
		return "list"
	case canon.Obj, D:
		return "dict"
	}
	return "object"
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
	case []string:
		return len(x) > 0
	case canon.Obj:
		return len(x) > 0
	case D:
		return x.Len() > 0
	}
	return true
}

// jget – d.get(k): словарь JSON или узла; не словарь – AttributeError.
func jget(d any, k string) any {
	switch x := d.(type) {
	case canon.Obj:
		for _, kv := range x {
			if kv.K == k {
				return kv.V
			}
		}
		return nil
	case D:
		v, _ := x.Get(k)
		return v
	}
	py.Throw("AttributeError", "'"+typeName(d)+"' object has no attribute 'get'")
	return nil
}

// jgetOr – d.get(k, dflt).
func jgetOr(d any, k string, dflt any) any {
	switch x := d.(type) {
	case canon.Obj:
		for _, kv := range x {
			if kv.K == k {
				return kv.V
			}
		}
		return dflt
	case D:
		if v, ok := x.Get(k); ok {
			return v
		}
		return dflt
	}
	py.Throw("AttributeError", "'"+typeName(d)+"' object has no attribute 'get'")
	return nil
}

// jlist – for x in v: список – элементы, словарь – ключи, строка – символы; иное – TypeError.
func jlist(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case []string:
		out := make([]any, len(x))
		for i, s := range x {
			out[i] = s
		}
		return out
	case canon.Obj:
		out := make([]any, len(x))
		for i, kv := range x {
			out[i] = kv.K
		}
		return out
	case D:
		out := []any{}
		for _, k := range x.Keys() {
			out = append(out, k)
		}
		return out
	case string:
		out := []any{}
		for _, r := range x {
			out = append(out, string(r))
		}
		return out
	}
	py.Throw("TypeError", "'"+typeName(v)+"' object is not iterable")
	return nil
}

// orList – v or [].
func orList(v any) any {
	if !truthy(v) {
		return []any{}
	}
	return v
}

// orDict – v or {}.
func orDict(v any) any {
	if !truthy(v) {
		return canon.Obj{}
	}
	return v
}

// orEmpty – v or "".
func orEmpty(v any) any {
	if !truthy(v) {
		return ""
	}
	return v
}

// strOr – str(v or "").
func strOr(v any) string {
	if !truthy(v) {
		return ""
	}
	return pyStr(v)
}

// pyStr – str(v) значения JSON.
func pyStr(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return canon.PyStr(ToObj(v))
}

func isStr(v any, s string) bool {
	x, ok := v.(string)
	return ok && x == s
}

// pyIn – x in y: строка в строке – подстрока, в списке – элемент, в словаре – ключ; иное – TypeError.
func pyIn(x string, y any) bool {
	switch c := y.(type) {
	case string:
		return strings.Contains(c, x)
	case []any:
		for _, e := range c {
			if isStr(e, x) {
				return true
			}
		}
		return false
	case canon.Obj:
		for _, kv := range c {
			if kv.K == x {
				return true
			}
		}
		return false
	case D:
		return c.Has(x)
	case []string:
		return slices.Contains(c, x)
	}
	py.Throw("TypeError", "argument of type '"+typeName(y)+"' is not iterable")
	return false
}

// FromJSON – значение JSON (canon) → словари узлов (D) вглубь: сводка сценария и её части правятся по месту, как
// словари Python.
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

// dictKey – ключ словаря Python из значения JSON: строка – она сама, число и булево – как ключ печатает json.dumps;
// список и словарь – TypeError (unhashable). Один ключ у 1, 1.0 и True Python не повторяем: граф таких имён не отдаёт.
func dictKey(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return "null"
	case bool:
		if x {
			return "true"
		}
		return "false"
	case int64, int, *big.Int:
		return canon.PyStr(x)
	case float64:
		return py.FloatRepr(x)
	}
	py.Throw("TypeError", "unhashable type: '"+typeName(v)+"'")
	return ""
}

// isDict – isinstance(v, dict).
func isDict(v any) bool {
	switch v.(type) {
	case D, canon.Obj:
		return true
	}
	return false
}

// pyRepr – repr(v) значения JSON или узла.
func pyRepr(v any) string { return canon.PyRepr(ToObj(v)) }

// numOf – число Python (bool – 0 и 1): значение и вид (целое или float); не число – ok=false.
func numOf(v any) (i *big.Int, f float64, isF, ok bool) {
	switch x := v.(type) {
	case bool:
		if x {
			return big.NewInt(1), 0, false, true
		}
		return big.NewInt(0), 0, false, true
	case int64:
		return big.NewInt(x), 0, false, true
	case int:
		return big.NewInt(int64(x)), 0, false, true
	case *big.Int:
		return x, 0, false, true
	case float64:
		return nil, x, true, true
	}
	return nil, 0, false, false
}

// pyEq – a == b Python для значений JSON и узлов: словари – без учёта порядка ключей, 1 == 1.0 == True.
func pyEq(a, b any) bool {
	if ai, af, aF, ok := numOf(a); ok {
		bi, bf, bF, ok := numOf(b)
		if !ok {
			return false
		}
		switch {
		case !aF && !bF:
			return ai.Cmp(bi) == 0
		case aF && bF:
			return af == bf
		case aF:
			return !isNaN(af) && !math.IsInf(af, 0) && new(big.Float).SetInt(bi).Cmp(big.NewFloat(af)) == 0
		default:
			return !isNaN(bf) && !math.IsInf(bf, 0) && new(big.Float).SetInt(ai).Cmp(big.NewFloat(bf)) == 0
		}
	}
	switch x := a.(type) {
	case nil:
		return b == nil
	case string:
		y, ok := b.(string)
		return ok && x == y
	case []any, []string:
		xs, ok := listOf(b)
		ys, _ := listOf(a)
		if !ok || len(xs) != len(ys) {
			return false
		}
		for i := range xs {
			if !pyEq(ys[i], xs[i]) {
				return false
			}
		}
		return true
	case D, canon.Obj:
		if !isDict(b) {
			return false
		}
		ka, kb := dictKeys(a), dictKeys(b)
		if len(ka) != len(kb) {
			return false
		}
		for _, k := range ka {
			if !pyIn(k, b) || !pyEq(jget(a, k), jget(b, k)) {
				return false
			}
		}
		return true
	}
	return false
}

func isNaN(f float64) bool { return f != f }

func listOf(v any) ([]any, bool) {
	switch x := v.(type) {
	case []any:
		return x, true
	case []string:
		return strs(x), true
	}
	return nil, false
}

func dictKeys(v any) []string {
	switch x := v.(type) {
	case D:
		return x.Keys()
	case canon.Obj:
		out := make([]string, len(x))
		for i, kv := range x {
			out[i] = kv.K
		}
		return out
	}
	return nil
}

// inEq – x in xs (список): по ==.
func inEq(x any, xs []any) bool {
	for _, y := range xs {
		if pyEq(x, y) {
			return true
		}
	}
	return false
}

// dictItems – d.items() словаря JSON или узла (не словарь – AttributeError).
func dictItems(v any) []canon.KV {
	switch x := v.(type) {
	case D:
		out := make([]canon.KV, 0, x.Len())
		for k, e := range x.All() {
			out = append(out, canon.KV{K: k, V: e})
		}
		return out
	case canon.Obj:
		return x
	}
	py.Throw("AttributeError", "'"+typeName(v)+"' object has no attribute 'items'")
	return nil
}

// setKey – d[k] = v у словаря узла.
func setKey(d any, k string, v any) {
	x, ok := d.(D)
	if !ok {
		py.Throw("TypeError", "'"+typeName(d)+"' object does not support item assignment")
	}
	x.Set(k, v)
}

// copyD – dict(d) / {**d}: копия словаря JSON или узла (порядок ключей тот же).
func copyD(v any) D {
	switch x := v.(type) {
	case D:
		return x.Copy()
	case canon.Obj:
		d := py.NewDict[string, any]()
		for _, kv := range x {
			d.Set(kv.K, kv.V)
		}
		return d
	}
	py.Throw("TypeError", "'"+typeName(v)+"' object is not a mapping")
	return nil
}

// raised – ошибка источника или метаданных (не *py.Exc) как исключение Python: panic до границы слоя (catchAll).
type raised struct{ err error }

// throwErr – raise: ошибка Go дальше исключением (nil – ничего).
func throwErr(err error) {
	if err == nil {
		return
	}
	if e, ok := err.(*py.Exc); ok {
		panic(e)
	}
	panic(raised{err})
}

// catchAll – try: f() except Exception: исключение Python или ошибка источника → err; остальные panic идут дальше.
func catchAll(f func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			switch x := r.(type) {
			case *py.Exc:
				err = x
			case raised:
				err = x.err
			default:
				panic(r)
			}
		}
	}()
	f()
	return nil
}

// Try – try: f() except Exception: исключение Python (или ошибка источника) – ошибкой; для стенда и сервиса.
func Try(f func()) error { return catchAll(f) }
