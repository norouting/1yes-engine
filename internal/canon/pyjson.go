// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package canon

import (
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
)

// Get – d.get(k) для объекта из Parse (dict Python: при повторе ключа – последнее значение).
func (o Obj) Get(k string) (any, bool) {
	for i := len(o) - 1; i >= 0; i-- {
		if o[i].K == k {
			return o[i].V, true
		}
	}
	return nil, false
}

// PyDumps – json.dumps(v, ensure_ascii=False[, sort_keys=True]) Python: разделители «, » и «: », float – repr,
// не-конечные – NaN, Infinity, -Infinity. Так engine пишет кеши на диск и считает отпечатки (sha1 от dumps).
func PyDumps(v any, sortKeys bool) []byte { return appendPy(nil, v, sortKeys) }

func appendPy(b []byte, v any, sortKeys bool) []byte {
	switch x := v.(type) {
	case float64:
		switch {
		case math.IsNaN(x):
			return append(b, "NaN"...)
		case math.IsInf(x, 1):
			return append(b, "Infinity"...)
		case math.IsInf(x, -1):
			return append(b, "-Infinity"...)
		}
		return append(b, py.FloatRepr(x)...)
	case Obj:
		if len(x) == 0 {
			return append(b, "{}"...)
		}
		if sortKeys {
			x = slices.Clone(x)
			slices.SortStableFunc(x, func(a, c KV) int { return strings.Compare(a.K, c.K) })
		}
		b = append(b, '{')
		for i, kv := range x {
			if i > 0 {
				b = append(b, ", "...)
			}
			b = appendString(b, kv.K)
			b = append(b, ": "...)
			b = appendPy(b, kv.V, sortKeys)
		}
		return append(b, '}')
	case []any:
		return appendPySlice(b, x, sortKeys)
	case []string:
		return appendPySlice(b, x, sortKeys)
	case []int:
		return appendPySlice(b, x, sortKeys)
	case []Obj:
		return appendPySlice(b, x, sortKeys)
	case Dumper:
		return appendPy(b, x.Canon(), sortKeys)
	case Set:
		panic("canon.PyDumps: set не сериализуется json Python (TypeError)")
	}
	return Append(b, v)
}

func appendPySlice[T any](b []byte, xs []T, sortKeys bool) []byte {
	b = append(b, '[')
	for i, e := range xs {
		if i > 0 {
			b = append(b, ", "...)
		}
		b = appendPy(b, e, sortKeys)
	}
	return append(b, ']')
}

// PyRepr – repr() значения JSON (из Parse): dict – {'k': v}, list – [...], str – py.ReprStr, True/False/None.
func PyRepr(v any) string { return string(appendRepr(nil, v)) }

// PyStr – str() значения: строка – как есть, остальное – repr.
func PyStr(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return PyRepr(v)
}

func appendRepr(b []byte, v any) []byte {
	switch x := v.(type) {
	case nil:
		return append(b, "None"...)
	case bool:
		if x {
			return append(b, "True"...)
		}
		return append(b, "False"...)
	case string:
		return append(b, py.ReprStr(x)...)
	case int:
		return strconv.AppendInt(b, int64(x), 10)
	case int64:
		return strconv.AppendInt(b, x, 10)
	case *big.Int:
		return x.Append(b, 10)
	case float64:
		return append(b, py.FloatRepr(x)...)
	case Obj:
		b = append(b, '{')
		for i, kv := range x {
			if i > 0 {
				b = append(b, ", "...)
			}
			b = append(b, py.ReprStr(kv.K)...)
			b = append(b, ": "...)
			b = appendRepr(b, kv.V)
		}
		return append(b, '}')
	case *py.Dict[string, any]:
		b = append(b, '{')
		i := 0
		for k, e := range x.All() {
			if i > 0 {
				b = append(b, ", "...)
			}
			i++
			b = append(b, py.ReprStr(k)...)
			b = append(b, ": "...)
			b = appendRepr(b, e)
		}
		return append(b, '}')
	case []any:
		b = append(b, '[')
		for i, e := range x {
			if i > 0 {
				b = append(b, ", "...)
			}
			b = appendRepr(b, e)
		}
		return append(b, ']')
	case []string:
		b = append(b, '[')
		for i, e := range x {
			if i > 0 {
				b = append(b, ", "...)
			}
			b = append(b, py.ReprStr(e)...)
		}
		return append(b, ']')
	case []Obj: // строки табличной части во входах witness
		b = append(b, '[')
		for i, e := range x {
			if i > 0 {
				b = append(b, ", "...)
			}
			b = appendRepr(b, e)
		}
		return append(b, ']')
	case Dumper:
		return appendRepr(b, x.Canon())
	}
	panic(fmt.Sprintf("canon.PyRepr: %T", v))
}

// PyDumpsIndent – json.dumps(v, ensure_ascii=False, indent=n): элемент списка и пара словаря – с новой строки с
// отступом n пробелов на уровень, разделители «,» и «: », пустые {} и [] – одной строкой. Словарь – Obj или
// *py.Dict[string, any] (изменяемый словарь, который правят по месту и пишут на диск).
func PyDumpsIndent(v any, n int) []byte { return appendPyIndent(nil, v, n, 0) }

func appendPyIndent(b []byte, v any, n, level int) []byte {
	nl := func(b []byte, l int) []byte {
		b = append(b, '\n')
		for range l * n {
			b = append(b, ' ')
		}
		return b
	}
	switch x := v.(type) {
	case Obj:
		if len(x) == 0 {
			return append(b, "{}"...)
		}
		b = append(b, '{')
		for i, kv := range x {
			if i > 0 {
				b = append(b, ',')
			}
			b = nl(b, level+1)
			b = appendString(b, kv.K)
			b = append(b, ": "...)
			b = appendPyIndent(b, kv.V, n, level+1)
		}
		return append(nl(b, level), '}')
	case *py.Dict[string, any]:
		if x.Len() == 0 {
			return append(b, "{}"...)
		}
		b = append(b, '{')
		i := 0
		for k, e := range x.All() {
			if i > 0 {
				b = append(b, ',')
			}
			i++
			b = nl(b, level+1)
			b = appendString(b, k)
			b = append(b, ": "...)
			b = appendPyIndent(b, e, n, level+1)
		}
		return append(nl(b, level), '}')
	case []any:
		return appendPyIndentSlice(b, x, n, level, nl)
	case []string:
		return appendPyIndentSlice(b, x, n, level, nl)
	case []int:
		return appendPyIndentSlice(b, x, n, level, nl)
	case []Obj:
		return appendPyIndentSlice(b, x, n, level, nl)
	case Dumper:
		return appendPyIndent(b, x.Canon(), n, level)
	}
	return appendPy(b, v, false)
}

func appendPyIndentSlice[T any](b []byte, xs []T, n, level int, nl func([]byte, int) []byte) []byte {
	if len(xs) == 0 {
		return append(b, "[]"...)
	}
	b = append(b, '[')
	for i, e := range xs {
		if i > 0 {
			b = append(b, ',')
		}
		b = nl(b, level+1)
		b = appendPyIndent(b, e, n, level+1)
	}
	return append(nl(b, level), ']')
}
