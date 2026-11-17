// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт json Python (dumps, loads) для значений forms
package forms

import (
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// jopt – параметры json.dumps: ASCII – ensure_ascii, Indent – indent (<0 – None), Sort – sort_keys, Compact –
// separators=(",", ":").
type jopt struct {
	ASCII   bool
	Indent  int
	Sort    bool
	Compact bool
	Default bool // default=str: значение вне JSON – строкой str()
}

// dumps – json.dumps(v, ...) Python.
func dumps(v any, o jopt) string {
	var b strings.Builder
	writeJSON(&b, v, o, 0)
	return b.String()
}

// dumpsU – json.dumps(v, ensure_ascii=False).
func dumpsU(v any) string { return dumps(v, jopt{Indent: -1}) }

// dumpsUI – json.dumps(v, ensure_ascii=False, indent=n).
func dumpsUI(v any, n int) string { return dumps(v, jopt{Indent: n}) }

func jsonKey(k any) string {
	switch x := k.(type) {
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	case nil:
		return "null"
	case float64:
		return jsonFloat(x)
	}
	return pyStr(k)
}

func jsonFloat(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	return py.FloatRepr(f)
}

func writeJSONString(b *strings.Builder, s string, ascii bool) {
	b.WriteByte('"')
	for i := 0; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			switch c {
			case '"':
				b.WriteString(`\"`)
			case '\\':
				b.WriteString(`\\`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			case '\b':
				b.WriteString(`\b`)
			case '\f':
				b.WriteString(`\f`)
			default:
				if c < 0x20 || (ascii && c == 0x7f && false) {
					b.WriteString(`\u00`)
					b.WriteByte("0123456789abcdef"[c>>4])
					b.WriteByte("0123456789abcdef"[c&0xf])
				} else {
					b.WriteByte(c)
				}
			}
			i++
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 {
			r = 0xfffd
		}
		if ascii {
			if r >= 0x10000 {
				r -= 0x10000
				hi, lo := 0xd800|((r>>10)&0x3ff), 0xdc00|(r&0x3ff)
				b.WriteString(`\u` + hex4(int(hi)) + `\u` + hex4(int(lo)))
			} else {
				b.WriteString(`\u` + hex4(int(r)))
			}
		} else {
			b.WriteRune(r)
		}
		i += n
	}
	b.WriteByte('"')
}

func hex4(n int) string {
	s := strconv.FormatInt(int64(n), 16)
	return strings.Repeat("0", 4-len(s)) + s
}

func writeJSON(b *strings.Builder, v any, o jopt, level int) {
	itemSep, keySep := ", ", ": "
	if o.Indent >= 0 {
		itemSep = ","
	}
	if o.Compact {
		itemSep, keySep = ",", ":"
	}
	nl := func(l int) {
		if o.Indent >= 0 {
			b.WriteByte('\n')
			b.WriteString(strings.Repeat(" ", o.Indent*l))
		}
	}
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case string:
		writeJSONString(b, x, o.ASCII)
	case int:
		b.WriteString(strconv.Itoa(x))
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case *big.Int:
		b.WriteString(x.String())
	case float64:
		b.WriteString(jsonFloat(x))
	case base.TInt:
		writeJSON(b, x.V, o, level)
	case base.TFloat:
		b.WriteString(jsonFloat(x.V))
	case N:
		writeJSON(b, x.Any(), o, level)
	case D:
		if x == nil {
			b.WriteString("null")
			return
		}
		keys := x.Keys()
		if len(keys) == 0 {
			b.WriteString("{}")
			return
		}
		if o.Sort {
			keys = slices.Clone(keys)
			slices.Sort(keys)
		}
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteString(itemSep)
			}
			nl(level + 1)
			writeJSONString(b, k, o.ASCII)
			b.WriteString(keySep)
			e, _ := x.Get(k)
			writeJSON(b, e, o, level+1)
		}
		nl(level)
		b.WriteByte('}')
	case canon.Obj:
		writeJSON(b, fromCanon(x), o, level)
	case KD:
		writeKD(b, x, o, level, itemSep, keySep, nl)
	case L, []any, Tuple, []string:
		xs := items(x)
		if t, ok := x.(Tuple); ok {
			xs = t
		}
		if x, ok := x.(L); ok && x == nil {
			b.WriteString("null")
			return
		}
		if len(xs) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteByte('[')
		for i, e := range xs {
			if i > 0 {
				b.WriteString(itemSep)
			}
			nl(level + 1)
			writeJSON(b, e, o, level+1)
		}
		nl(level)
		b.WriteByte(']')
	default:
		if o.Default {
			writeJSONString(b, pyStr(v), o.ASCII)
			return
		}
		py.Throw("TypeError", "Object of type "+typeName(v)+" is not JSON serializable")
	}
}

// KD – словарь с ключами любого вида (int, None...): json пишет ключ строкой.
type KD struct {
	Keys []any
	Vals []any
}

func writeKD(b *strings.Builder, x KD, o jopt, level int, itemSep, keySep string, nl func(int)) {
	if len(x.Keys) == 0 {
		b.WriteString("{}")
		return
	}
	b.WriteByte('{')
	for i := range x.Keys {
		if i > 0 {
			b.WriteString(itemSep)
		}
		nl(level + 1)
		writeJSONString(b, jsonKey(x.Keys[i]), o.ASCII)
		b.WriteString(keySep)
		writeJSON(b, x.Vals[i], o, level+1)
	}
	nl(level)
	b.WriteByte('}')
}

// loads – json.loads(s) Python.
func loads(s string) (any, error) {
	v, err := canon.ParsePy(s)
	if err != nil {
		return nil, err
	}
	return fromCanon(v), nil
}

// mustLoads – json.loads, ошибка – исключение Python (JSONDecodeError).
func mustLoads(s string) any {
	v, err := loads(s)
	if err != nil {
		panic(err)
	}
	return v
}
