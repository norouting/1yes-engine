// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package py

import (
	"encoding/binary"
	"encoding/hex"
	"math"
	"math/big"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// Эталоны – conform/py/gen_pycase.py → testdata/py.

func TestUpperTitleChars(t *testing.T) {
	for _, tc := range []struct {
		file string
		f    func(string) string
	}{{"upper.json", Upper}, {"title.json", Title}} {
		var m map[string]string
		load(t, tc.file, &m)
		bad := 0
		for c := rune(0); c < 0x110000; c++ {
			if c >= 0xD800 && c <= 0xDFFF || unicode15_1(c) {
				continue
			}
			want, ok := m[strconv.Itoa(int(c))]
			if !ok {
				want = string(c)
			}
			if got := tc.f(string(c)); got != want {
				if bad++; bad <= 10 {
					t.Errorf("%s: U+%04X = %q, Python %q", tc.file, c, got, want)
				}
			}
		}
	}
}

func TestCaseStrings(t *testing.T) {
	var rows [][3]string
	load(t, "casestr.json", &rows)
	for _, r := range rows {
		if strings.ContainsFunc(r[0], unicode15_1) {
			continue
		}
		if got := Upper(r[0]); got != r[1] {
			t.Errorf("Upper(%q) = %q, Python %q", r[0], got, r[1])
		}
		if got := Title(r[0]); got != r[2] {
			t.Errorf("Title(%q) = %q, Python %q", r[0], got, r[2])
		}
	}
}

// TestUpperBytes – Upper со сдвигом байтов кириллицы – как обход строки по символам с upperFull (прежний Upper): смесь
// регистров и алфавитов, неверный UTF-8, обрезанная кириллица.
func TestUpperBytes(t *testing.T) {
	ref := func(s string) string {
		var b strings.Builder
		for _, r := range s {
			if u, ok := upperFull[r]; ok {
				b.WriteString(u)
			} else {
				b.WriteRune(unicode.ToUpper(r))
			}
		}
		return b.String()
	}
	for _, s := range []string{"", "abc", "ABC", "Привет, Мир!", "ПРИВЕТ", "ёжик Ёж ѐџ ЀЏ", "ßtraße", "aßб",
		"Ѡѡ Ґґ Әә", "\xd0", "Я\xd0", "a\xffб", "\xd1\x80\xd1", "Ǆǅǆ ΐ ﬁ", "НомерСтроки_1", "�"} {
		if got, want := Upper(s), ref(s); got != want {
			t.Errorf("Upper(%q) = %q, по символам %q", s, got, want)
		}
	}
}

func TestCased(t *testing.T) {
	var rs [][2]int
	load(t, "cased.json", &rs)
	want := inRanges(rs)
	bad := 0
	for c := rune(0); c < 0x110000; c++ {
		if c >= 0xD800 && c <= 0xDFFF || unicode15_1(c) {
			continue
		}
		if IsCased(c) != want[c] {
			if bad++; bad <= 10 {
				t.Errorf("cased.json: U+%04X: Go %v, Python %v", c, IsCased(c), want[c])
			}
		}
	}
}

// numOf – число эталона: {"i": hex} | {"f": биты} | {"b": bool}.
func numOf(t *testing.T, m map[string]any) any {
	if s, ok := m["i"].(string); ok {
		b, ok := new(big.Int).SetString(s, 0)
		if !ok {
			t.Fatalf("число %q", s)
		}
		return NormBig(b)
	}
	if s, ok := m["f"].(string); ok {
		raw, _ := hex.DecodeString(s)
		return math.Float64frombits(binary.LittleEndian.Uint64(raw))
	}
	if b, ok := m["b"].(bool); ok {
		return b
	}
	t.Fatalf("не число %v", m)
	return nil
}

// encNum – результат как в эталоне (сравнение – по этому виду).
func encNum(v any) map[string]any {
	switch x := v.(type) {
	case bool:
		return map[string]any{"b": x}
	case int64:
		return map[string]any{"i": hexInt(big.NewInt(x))}
	case *big.Int:
		return map[string]any{"i": hexInt(x)}
	case float64:
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], math.Float64bits(x))
		return map[string]any{"f": hex.EncodeToString(b[:])}
	case Complex:
		return map[string]any{"complex": true}
	case string:
		return map[string]any{"s": x}
	}
	return map[string]any{"?": v}
}

func hexInt(b *big.Int) string {
	if b.Sign() < 0 {
		return "-0x" + new(big.Int).Neg(b).Text(16)
	}
	return "0x" + b.Text(16)
}

func runNum(f func() any) (got map[string]any) {
	if err := Catch(func() { got = encNum(f()) }); err != nil {
		return map[string]any{"err": []any{err.Type, err.Msg}}
	}
	return got
}

func same(a, b map[string]any) bool { return dumpMap(a) == dumpMap(b) }

// dumpMap – вид результата для сравнения; NaN – без битов (у Python и Go они разные); текст ERANGE эталона (снят на
// macOS) – как у ОС, где идёт тест (ERange).
func dumpMap(m map[string]any) string {
	if e, ok := m["err"].([]any); ok && len(e) == 2 && e[1] == "(34, 'Result too large')" {
		m = map[string]any{"err": []any{e[0], ERange}}
	}
	var sb strings.Builder
	for _, k := range []string{"b", "i", "f", "s", "complex", "err", "?"} {
		v, ok := m[k]
		if !ok {
			continue
		}
		sb.WriteString(k + "=")
		switch x := v.(type) {
		case []any:
			for _, y := range x {
				sb.WriteString(y.(string) + "|")
			}
		case string:
			if k == "f" {
				raw, _ := hex.DecodeString(x)
				if math.IsNaN(math.Float64frombits(binary.LittleEndian.Uint64(raw))) {
					x = "nan"
				}
			}
			sb.WriteString(strconv.Quote(x))
		case bool:
			sb.WriteString(strconv.FormatBool(x))
		default:
			sb.WriteString("?")
		}
	}
	return sb.String()
}

func TestNumbers(t *testing.T) {
	var rows [][4]any
	load(t, "num.json", &rows)
	bin := map[string]func(a, b any) any{"add": Add, "sub": Sub, "mul": Mul, "truediv": TrueDiv,
		"floordiv": FloorDiv, "mod": Mod, "pow": Pow,
		"lt": func(a, b any) any { return Lt(a, b) }, "le": func(a, b any) any { return Le(a, b) },
		"eq": func(a, b any) any { return Eq(a, b) }, "gt": func(a, b any) any { return Gt(a, b) }}
	un := map[string]func(a any) any{"neg": Neg, "abs": Abs, "pos": Pos, "int": ToInt,
		"float": func(a any) any { return ToFloat(a) }, "round": RoundToInt, "floor": FloorToInt,
		"str": func(a any) any { return Str(a) }, "is_integer": func(a any) any { return IsInteger(a.(float64)) }}
	bad := 0
	for _, r := range rows {
		op := r[0].(string)
		a := numOf(t, r[1].(map[string]any))
		want := r[3].(map[string]any)
		var got map[string]any
		if f, ok := bin[op]; ok {
			b := numOf(t, r[2].(map[string]any))
			got = runNum(func() any { return f(a, b) })
		} else {
			got = runNum(func() any { return un[op](a) })
		}
		if !same(got, want) {
			if bad++; bad <= 20 {
				t.Errorf("%s(%v, %v) = %v, Python %v", op, r[1], r[2], got, want)
			}
		}
	}
}

func TestParse(t *testing.T) {
	var rows [][3]any
	load(t, "parse.json", &rows)
	for _, r := range rows {
		s := r[0].(string)
		if got := runNum(func() any { return ParseFloat(s) }); !same(got, r[1].(map[string]any)) {
			t.Errorf("ParseFloat(%q) = %v, Python %v", s, got, r[1])
		}
		if got := runNum(func() any { return IntFromStr(s) }); !same(got, r[2].(map[string]any)) {
			t.Errorf("IntFromStr(%q) = %v, Python %v", s, got, r[2])
		}
	}
}

func TestFind(t *testing.T) {
	var rows [][6]any
	load(t, "find.json", &rows)
	for _, r := range rows {
		s, sub, start := r[0].(string), r[1].(string), int(r[2].(float64))
		end := End
		if r[3] != nil {
			end = int(r[3].(float64))
		}
		if got := Find(s, sub, start, end); got != int(r[4].(float64)) {
			t.Errorf("Find(%q, %q, %d, %v) = %d, Python %v", s, sub, start, r[3], got, r[4])
		}
		if got := RFind(s, sub, start, end); got != int(r[5].(float64)) {
			t.Errorf("RFind(%q, %q, %d, %v) = %d, Python %v", s, sub, start, r[3], got, r[5])
		}
	}
}
