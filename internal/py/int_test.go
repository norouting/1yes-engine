// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package py

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// Эталоны – conform/py/gen_pyint.py → testdata/py/int.json.

func TestIntAsPython(t *testing.T) {
	var f struct {
		Decimal [][2]int     `json:"decimal"`
		Digit   [][2]int     `json:"digit"`
		Int     [][3]*string `json:"int"`
	}
	load(t, "int.json", &f)
	for _, d := range f.Decimal {
		if r := rune(d[0]); unicode15_1(r) {
			continue
		} else if !IsDecimal(r) || DecimalValue(r) != d[1] {
			t.Errorf("U+%04X: isdecimal %v, цифра %d, Python %d", r, IsDecimal(r), DecimalValue(r), d[1])
		}
	}
	want := inRanges(f.Digit)
	for c := rune(0); c < 0x110000; c++ {
		if c >= 0xD800 && c <= 0xDFFF || unicode15_1(c) {
			continue
		}
		if IsDigitChar(c) != want[c] {
			t.Errorf("isdigit U+%04X: Go %v, Python %v", c, IsDigitChar(c), want[c])
		}
	}
	for _, c := range f.Int {
		v, err := ParseInt(*c[0])
		switch {
		case c[1] != nil && (err != nil || v.String() != *c[1]):
			t.Errorf("int(%q): Go %v %v, Python %s", *c[0], v, err, *c[1])
		case c[1] == nil && (err == nil || err.(*Exc).Msg != *c[2] || err.(*Exc).Type != "ValueError"):
			t.Errorf("int(%q): Go %v %v, Python ошибка %s", *c[0], v, err, *c[2])
		}
	}
}

func TestDict(t *testing.T) {
	d := NewDict[string, int]()
	d.Set("b", 1)
	d.Set("a", 2)
	d.Set("b", 3)
	if d.SetDefault("a", 9) != 2 || d.SetDefault("c", 4) != 4 {
		t.Fatal("setdefault")
	}
	d.Delete("b")
	d.Set("b", 5)
	var got []string
	for k, v := range d.All() {
		got = append(got, k+string(rune('0'+v)))
	}
	if s := got; len(s) != 3 || s[0] != "a2" || s[1] != "c4" || s[2] != "b5" {
		t.Fatal(got)
	}
	var nilD *Dict[string, int]
	if nilD.Len() != 0 || nilD.Has("x") {
		t.Fatal("nil")
	}
}

func TestSplitLines(t *testing.T) {
	// ответы – str.splitlines() Python 3.13
	for _, c := range []struct {
		s    string
		want []string
	}{
		{"a\nb\r\nc\rd\x0be\x0cf\x1cg\x1dh\x1ei\u0085j\u2028k\u2029l\n", []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"}},
		{"", nil}, {"\n", []string{""}}, {"a\n\nb", []string{"a", "", "b"}}, {"\r\n\r", []string{"", ""}},
	} {
		got := SplitLines(c.s)
		if len(got) != len(c.want) {
			t.Fatalf("%q: %q", c.s, got)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("%q: %q", c.s, got)
			}
		}
	}
	// по байтам – как с декодированием знаков (прежний разбор), и на битом UTF-8
	parts := []string{"а", "б\n", "\r", "\n", "x", "\u0085", "\u2028", "\u2029", "\xc2", "\xe2\x80", "\x85", "\xa8", "\xe2",
		"\x80", "\xff", "Ж", "€", "\u2027", "\u202a", "\xc3\x85", "\x1c", "\v"}
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		var b strings.Builder
		for range rnd.IntN(12) {
			b.WriteString(parts[rnd.IntN(len(parts))])
		}
		s := b.String()
		if got, want := SplitLines(s), splitLinesRunes(s); !slices.Equal(got, want) {
			t.Fatalf("%q: %q, ждали %q", s, got, want)
		}
	}
}

// splitLinesRunes – SplitLines с декодированием знаков (до 08.11).
func splitLinesRunes(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); {
		c := s[i]
		n := 0
		switch {
		case c == '\r':
			n = 1
			if i+1 < len(s) && s[i+1] == '\n' {
				n = 2
			}
		case c == '\n' || c == '\v' || c == '\f' || c == 0x1c || c == 0x1d || c == 0x1e:
			n = 1
		case c >= utf8.RuneSelf:
			r, w := utf8.DecodeRuneInString(s[i:])
			if r == 0x85 || r == 0x2028 || r == 0x2029 {
				n = w
			} else {
				i += w
				continue
			}
		}
		if n == 0 {
			i++
			continue
		}
		out = append(out, s[start:i])
		i += n
		start = i
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}
