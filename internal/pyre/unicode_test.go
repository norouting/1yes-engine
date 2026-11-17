// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт проверок таблиц sre: \w \d \s регулярки и регистр – против эталонов Python (testdata/py, тот же Python 3.13).
package pyre

import (
	"encoding/json"
	"os"
	"testing"
)

func TestClassTablesAsPython(t *testing.T) {
	for _, tc := range []struct {
		file string
		tab  []rng
	}{{"word", uniWord}, {"digit", uniDigit}, {"space", uniSpace}} {
		b, err := os.ReadFile("../../testdata/py/" + tc.file + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var want [][2]rune
		if err := json.Unmarshal(b, &want); err != nil {
			t.Fatal(err)
		}
		if len(want) != len(tc.tab) {
			t.Errorf("%s: %d диапазонов, Python %d", tc.file, len(tc.tab), len(want))
			continue
		}
		for i, r := range want {
			if tc.tab[i].lo != r[0] || tc.tab[i].hi != r[1] {
				t.Errorf("%s[%d]: %v, Python %v", tc.file, i, tc.tab[i], r)
			}
		}
	}
}

// TestCaseSpots – регистр sre на известных ловушках (sre_lower_unicode, sre_upper_unicode – первый символ полного
// отображения, а не simple-отображение Go).
func TestCaseSpots(t *testing.T) {
	for _, c := range []struct{ c, lo, up rune }{
		{'Ё', 'ё', 'Ё'}, {'ё', 'ё', 'Ё'}, {'ß', 'ß', 'S'}, {'ẞ', 'ß', 'ẞ'}, {'İ', 'i', 'İ'}, {'ı', 'ı', 'I'},
		{'ſ', 'ſ', 'S'}, {0x212a, 'k', 0x212a}, {0x2126, 'ω', 0x2126}, {'ǅ', 'ǆ', 'Ǆ'}, {'ς', 'ς', 'Σ'}, {'µ', 'µ', 'Μ'}, {'ﬅ', 'ﬅ', 'S'},
		{0x1c80, 0x1c80, 'В'}, {'ŉ', 'ŉ', 'ʼ'}, {'ΐ', 'ΐ', 'Ι'},
	} {
		if lowerU(c.c) != c.lo || upperU(c.c) != c.up {
			t.Errorf("%U: lower %U upper %U, Python %U %U", c.c, lowerU(c.c), upperU(c.c), c.lo, c.up)
		}
	}
}

func TestLookupName(t *testing.T) {
	for _, c := range []struct {
		name string
		c    rune
		ok   bool
	}{
		{"LATIN SMALL LETTER A", 'a', true}, {"latin small letter a", 'a', true}, {"CYRILLIC CAPITAL LETTER IO", 'Ё', true},
		{"NO-BREAK SPACE", 0xa0, true}, {"NBSP", 0xa0, true}, {"BYTE ORDER MARK", 0xfeff, true},
		{"HANGUL SYLLABLE GA", 0xac00, true}, {"hangul syllable gag", 0xac01, true}, {"HANGUL SYLLABLE", 0, false},
		{"CJK UNIFIED IDEOGRAPH-4E00", 0x4e00, true}, {"CJK UNIFIED IDEOGRAPH-04E00", 0, false},
		{"TANGUT IDEOGRAPH-17000", 0x17000, true}, {"CJK COMPATIBILITY IDEOGRAPH-F900", 0xf900, true},
		{"KEYCAP NUMBER SIGN", 0, false}, {"NOPE", 0, false}, {"LATIN SMALL LETTER ſ", 0, false},
	} {
		got, ok := lookupName(c.name)
		if ok != c.ok || ok && got != c.c {
			t.Errorf("lookup(%q) = %U %v, Python %U %v", c.name, got, ok, c.c, c.ok)
		}
	}
}
