// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Package canon – канонический JSON сверочного стенда: те же байты, что conform/py/conform_py/canon.py
// (json.dumps(ensure_ascii=False, separators=(",", ":")) после нормализации).
//
// Значения: nil, bool, string, int, int64, *big.Int (int Python), float64 (float Python: 1.0 – «1.0», не «1»),
// []any и срезы базовых типов (массив), Obj (объект в порядке вставки – dict Python), Set (множество: сортируется
// по каноническому JSON элемента), Dumper (свой тип сам говорит, как его писать). map не принимается: порядок ключей
// в Python – порядок вставки, его надо задать явно через Obj.
package canon

import (
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/py"
)

// KV – пара объекта.
type KV struct {
	K string
	V any
}

// Obj – объект JSON в порядке пар (dict Python).
type Obj []KV

// Set – множество Python: в выводе – массив, отсортированный по каноническому JSON элементов.
type Set []any

// Dumper – тип, который сам отдаёт своё каноническое значение.
type Dumper interface{ Canon() any }

// O – Obj из чередования ключ, значение: O("a", 1, "b", 2).
func O(kv ...any) Obj {
	if len(kv)%2 != 0 {
		panic("canon.O: нечётное число аргументов")
	}
	o := make(Obj, 0, len(kv)/2)
	for i := 0; i < len(kv); i += 2 {
		o = append(o, KV{kv[i].(string), kv[i+1]})
	}
	return o
}

// Encode – значение → канонический JSON.
func Encode(v any) []byte { return Append(nil, v) }

// Append – дописать канонический JSON значения в b.
func Append(b []byte, v any) []byte {
	switch x := v.(type) {
	case nil:
		return append(b, "null"...)
	case bool:
		if x {
			return append(b, "true"...)
		}
		return append(b, "false"...)
	case string:
		return appendString(b, x)
	case int:
		return strconv.AppendInt(b, int64(x), 10)
	case int64:
		return strconv.AppendInt(b, x, 10)
	case int32:
		return strconv.AppendInt(b, int64(x), 10)
	case *big.Int:
		return x.Append(b, 10)
	case float64:
		return appendFloat(b, x)
	case Obj:
		b = append(b, '{')
		for i, kv := range x {
			if i > 0 {
				b = append(b, ',')
			}
			b = appendString(b, kv.K)
			b = append(b, ':')
			b = Append(b, kv.V)
		}
		return append(b, '}')
	case Set:
		enc := make([][]byte, len(x))
		for i, e := range x {
			enc[i] = Encode(e)
		}
		slices.SortStableFunc(enc, func(a, c []byte) int { return compareBytes(a, c) })
		b = append(b, '[')
		for i, e := range enc {
			if i > 0 {
				b = append(b, ',')
			}
			b = append(b, e...)
		}
		return append(b, ']')
	case []any:
		return appendSlice(b, x)
	case []string:
		return appendSlice(b, x)
	case []int:
		return appendSlice(b, x)
	case []Obj:
		return appendSlice(b, x)
	case Dumper:
		return Append(b, x.Canon())
	}
	panic(fmt.Sprintf("canon: не JSON-значение %T", v))
}

// AppendList – Append(b, xs) без упаковки списка в any (ключи фактов flows: поиск – в буфере на стеке).
func AppendList(b []byte, xs []any) []byte { return appendSlice(b, xs) }

func appendSlice[T any](b []byte, xs []T) []byte {
	b = append(b, '[')
	for i, e := range xs {
		if i > 0 {
			b = append(b, ',')
		}
		b = Append(b, e)
	}
	return append(b, ']')
}

func compareBytes(a, b []byte) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return int(a[i]) - int(b[i])
		}
	}
	return len(a) - len(b)
}

func appendFloat(b []byte, f float64) []byte {
	switch {
	case math.IsNaN(f):
		return append(b, `"NaN"`...)
	case math.IsInf(f, 1):
		return append(b, `"Infinity"`...)
	case math.IsInf(f, -1):
		return append(b, `"-Infinity"`...)
	}
	return append(b, py.FloatRepr(f)...)
}

const hexDigits = "0123456789abcdef"

// appendString – строка как у json.dumps(ensure_ascii=False): экранируются только «"», «\» и символы < 0x20.
// Неверный UTF-8 – как U+FFFD (в Python строка – всегда символы).
func appendString(b []byte, s string) []byte {
	b = append(b, '"')
	start := 0
	for i := 0; i < len(s); {
		c := s[i]
		if c >= utf8.RuneSelf {
			r, n := utf8.DecodeRuneInString(s[i:])
			if r == utf8.RuneError && n == 1 {
				b = append(b, s[start:i]...)
				b = append(b, "�"...)
				i++
				start = i
				continue
			}
			i += n
			continue
		}
		if c >= 0x20 && c != '"' && c != '\\' {
			i++
			continue
		}
		b = append(b, s[start:i]...)
		switch c {
		case '"':
			b = append(b, `\"`...)
		case '\\':
			b = append(b, `\\`...)
		case '\n':
			b = append(b, `\n`...)
		case '\r':
			b = append(b, `\r`...)
		case '\t':
			b = append(b, `\t`...)
		case '\b':
			b = append(b, `\b`...)
		case '\f':
			b = append(b, `\f`...)
		default:
			b = append(b, '\\', 'u', '0', '0', hexDigits[c>>4], hexDigits[c&0xf])
		}
		i++
		start = i
	}
	b = append(b, s[start:]...)
	return append(b, '"')
}
