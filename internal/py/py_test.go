// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package py

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"math"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
	"unicode"
)

// Эталоны – от самого Python: conform/py/gen_pytestdata.py → testdata/py.

func load(t *testing.T, name string, v any) {
	t.Helper()
	b, err := os.ReadFile("../../testdata/py/" + name)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func inRanges(rs [][2]int) map[rune]bool {
	m := map[rune]bool{}
	for _, r := range rs {
		for c := r[0]; c <= r[1]; c++ {
			m[rune(c)] = true
		}
	}
	return m
}

// unicode15_1 – символы, которых нет в таблицах Go (Unicode 15.0), а в Python 3.13 (15.1) есть: расхождение версий,
// не порта.
func unicode15_1(c rune) bool {
	return c >= 0x2EBF0 && c <= 0x2EE5D || c >= 0x2FFC && c <= 0x2FFF || c == 0x31EF
}

func TestCharClasses(t *testing.T) {
	for _, tc := range []struct {
		file string
		f    func(rune) bool
	}{{"space.json", IsSpace}, {"word.json", IsWord}, {"digit.json", IsDigit}} {
		var rs [][2]int
		load(t, tc.file, &rs)
		want := inRanges(rs)
		bad := 0
		for c := rune(0); c < 0x110000; c++ {
			if c >= 0xD800 && c <= 0xDFFF || unicode15_1(c) {
				continue
			}
			if tc.f(c) != want[c] {
				if bad++; bad <= 10 {
					t.Errorf("%s: U+%04X: Go %v, Python %v", tc.file, c, tc.f(c), want[c])
				}
			}
		}
	}
}

func TestLowerChars(t *testing.T) {
	var m map[string]string
	load(t, "lower.json", &m)
	bad := 0
	for c := rune(0); c < 0x110000; c++ {
		if c >= 0xD800 && c <= 0xDFFF || unicode15_1(c) {
			continue
		}
		want, ok := m[strconv.Itoa(int(c))]
		if !ok {
			want = string(c)
		}
		if got := Lower(string(c)); got != want {
			if bad++; bad <= 10 {
				t.Errorf("Lower(U+%04X) = %q, Python %q", c, got, want)
			}
		}
	}
}

func TestStrings(t *testing.T) {
	var rows [][5]string
	load(t, "str.json", &rows)
	for _, r := range rows {
		s := r[0]
		if strings.ContainsFunc(s, unicode15_1) {
			continue
		}
		if got := ReprStr(s); got != r[1] {
			t.Errorf("ReprStr(%q) = %s, Python %s", s, got, r[1])
		}
		if got := Lower(s); got != r[3] {
			t.Errorf("Lower(%q) = %q, Python %q", s, got, r[3])
		}
		if got := Strip(s); got != r[4] {
			t.Errorf("Strip(%q) = %q, Python %q", s, got, r[4])
		}
	}
}

func TestFloatRepr(t *testing.T) {
	var rows [][3]string
	load(t, "float.json", &rows)
	for _, r := range rows {
		raw, _ := hex.DecodeString(r[0])
		f := math.Float64frombits(binary.LittleEndian.Uint64(raw))
		if got := FloatRepr(f); got != r[1] {
			t.Errorf("FloatRepr(%v) = %s, Python %s", f, got, r[1])
		}
	}
}

func TestSlice(t *testing.T) {
	s := "абвгд"
	for _, tc := range []struct {
		a, b int
		want string
	}{{0, 2, "аб"}, {1, 100, "бвгд"}, {-2, 5, "гд"}, {3, 1, ""}, {0, -1, "абвг"}, {5, 9, ""}} {
		if got := Slice(s, tc.a, tc.b); got != tc.want {
			t.Errorf("Slice(%d, %d) = %q, want %q", tc.a, tc.b, got, tc.want)
		}
	}
}

// lowerRef – прежний Lower (посимвольно через strings.Builder): образец для быстрого.
func lowerRef(s string) string {
	var b strings.Builder
	for i, r := range s {
		switch {
		case r == 0x130:
			b.WriteString("i̇")
		case r == 0x3a3:
			if finalSigma(s, i) {
				b.WriteRune(0x3c2)
			} else {
				b.WriteRune(0x3c3)
			}
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// TestLowerFast – Lower против посимвольного образца: каждый символ в окружении ASCII, кириллицы и сигмы, неверный
// UTF-8 и случайные строки.
func TestLowerFast(t *testing.T) {
	for r := rune(0); r <= unicode.MaxRune; r++ {
		for _, s := range []string{string(r), "a" + string(r) + "Б", "Я" + string(r), "AΣ" + string(r), string(r) + "Σ"} {
			if got, want := Lower(s), lowerRef(s); got != want {
				t.Fatalf("Lower(%q) = %q, образец %q", s, got, want)
			}
		}
	}
	bad := []string{"\xd0", "\xd0A", "\xd1\xff", "Я\xd0", "\x80Я", "ab\xed\xa0\x80", "\xd0\x9f\xd0"}
	rnd := rand.New(rand.NewPCG(3, 5))
	alpha := []string{"a", "Z", "п", "П", "р", "Р", "ё", "Ё", "Ѐ", "ѐ", "Σ", "σ", "İ", "ǅ", "\xd0", "\xd1", "\x9f", " ", "'", "Ꙁ", "ẞ"}
	for range 200000 {
		var b strings.Builder
		for range rnd.IntN(8) {
			b.WriteString(alpha[rnd.IntN(len(alpha))])
		}
		bad = append(bad, b.String())
	}
	for _, s := range bad {
		if got, want := Lower(s), lowerRef(s); got != want {
			t.Fatalf("Lower(%q) = %q, образец %q", s, got, want)
		}
	}
}
