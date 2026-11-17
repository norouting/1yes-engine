// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package py

import (
	"math/big"
	"sort"
	"strings"
	"unicode"
)

// IsDecimal – десятичная цифра (Nd): str.isdecimal() для символа; её значение – DecimalValue.
func IsDecimal(r rune) bool { return IsDigit(r) }

// DecimalValue – значение десятичной цифры (unicodedata.decimal): цифры Nd в Unicode идут подряд от 0 до 9.
func DecimalValue(r rune) int {
	if r < 0x80 {
		return int(r - '0')
	}
	z := r
	for z > 0 && unicode.Is(unicode.Nd, z-1) {
		z--
	}
	return int(r-z) % 10
}

// IsDigitChar – str.isdigit() для символа: десятичные цифры и прочие цифры (Numeric_Type=Digit: ², ①...).
func IsDigitChar(r rune) bool {
	if IsDecimal(r) {
		return true
	}
	i := sort.Search(len(digitOnly), func(i int) bool { return digitOnly[i][1] >= r })
	return i < len(digitOnly) && digitOnly[i][0] <= r
}

// IsDigitStr – str.isdigit(): строка не пуста и вся из цифр.
func IsDigitStr(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !IsDigitChar(r) {
			return false
		}
	}
	return true
}

// ParseInt – int(s) для строки: пробелы по краям (ASCII – только « \t\n\v\f\r», за пределами ASCII – str.isspace),
// знак, десятичные цифры любого письма, «_» между цифрами. Ошибка – ValueError с текстом Python.
func ParseInt(s string) (*big.Int, error) {
	t := strings.TrimFunc(s, intSpace)
	neg := false
	if t != "" && (t[0] == '+' || t[0] == '-') {
		neg = t[0] == '-'
		t = t[1:]
	}
	var b strings.Builder
	prevDigit := false
	for _, r := range t {
		switch {
		case r == '_' && prevDigit:
			prevDigit = false
		case IsDecimal(r):
			b.WriteByte(byte('0' + DecimalValue(r)))
			prevDigit = true
		default:
			return nil, intError(s)
		}
	}
	if b.Len() == 0 || !prevDigit {
		return nil, intError(s)
	}
	v, _ := new(big.Int).SetString(b.String(), 10)
	if neg {
		v.Neg(v)
	}
	return v, nil
}

func intSpace(r rune) bool {
	if r < 0x80 {
		return r == ' ' || r >= '\t' && r <= '\r'
	}
	return IsSpace(r)
}

func intError(s string) error {
	r := ReprStr(s)
	if Len(r) > 200 {
		r = Slice(r, 0, 200)
	}
	return &Exc{Type: "ValueError", Msg: "invalid literal for int() with base 10: " + r}
}
