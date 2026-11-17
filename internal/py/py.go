// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Package py – поведение встроенных типов Python, от которого зависит результат исполнителя: str.lower, str.isspace,
// str.strip, repr строки и числа. Порт обязан давать те же строки, что Python-исполнитель, поэтому всё, где Go ведёт
// себя иначе (strings.ToLower, unicode.IsSpace, strconv), – здесь, с проверкой против Python (testdata/py).
//
// Строки в Go – UTF-8, индексы – в байтах; в Python – в символах. Длина и срезы «в символах» (окно в 40 символов,
// столбец, len) – через Len и Slice, не len(s) и s[a:b].
package py

import (
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

// IsSpace – str.isspace() для одного символа: разделители (Zs, Zl, Zp) и управляющие пробельные (bidi WS, B, S).
func IsSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', 0x1c, 0x1d, 0x1e, 0x1f, ' ', 0x85, 0xa0, 0x1680, 0x2028, 0x2029, 0x202f,
		0x205f, 0x3000:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// IsWord – символ \w регулярки Python (str): буква, цифра любого вида (Nd, Nl, No) или «_».
func IsWord(r rune) bool {
	if r < utf8.RuneSelf {
		return r == '_' || '0' <= r && r <= '9' || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z'
	}
	return unicode.IsLetter(r) || unicode.IsNumber(r)
}

// IsDigit – \d регулярки Python (str): десятичная цифра (Nd).
func IsDigit(r rune) bool {
	if r < utf8.RuneSelf {
		return '0' <= r && r <= '9'
	}
	return unicode.Is(unicode.Nd, r)
}

// IsIdentStart – [^\W\d]: \w без цифр Nd (начало имени в BSL).
func IsIdentStart(r rune) bool { return IsWord(r) && !IsDigit(r) }

// Strip – str.strip() без аргументов.
func Strip(s string) string { return strings.TrimFunc(s, IsSpace) }

// LStrip – str.lstrip().
func LStrip(s string) string { return strings.TrimLeftFunc(s, IsSpace) }

// RStrip – str.rstrip().
func RStrip(s string) string { return strings.TrimRightFunc(s, IsSpace) }

// Len – len(str): число символов.
func Len(s string) int { return utf8.RuneCountInString(s) }

// Slice – s[a:b] Python в символах (отрицательные индексы – от конца, выход за границы – обрезка).
func Slice(s string, a, b int) string {
	n := -1
	if a < 0 || b < 0 {
		n = Len(s)
		if a < 0 {
			a = max(0, n+a)
		}
		if b < 0 {
			b = max(0, n+b)
		}
	}
	if b <= a {
		return ""
	}
	i, start, end := 0, len(s), len(s)
	for pos := range s {
		if i == a {
			start = pos
		}
		if i == b {
			end = pos
			break
		}
		i++
	}
	if start > end {
		return ""
	}
	return s[start:end]
}

// Lower – str.lower(): полное отображение Unicode, а не простое (İ → «i̇» – два символа) и конечная сигма.
func Lower(s string) string {
	// не меняется ничего – та же строка, без выделения: ключи и имена методов чаще уже в нижнем регистре; кириллица
	// (два байта D0/D1) – без декодера
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c < utf8.RuneSelf:
			if 'A' <= c && c <= 'Z' {
				return lowerFrom(s, i)
			}
			i++
			continue
		case c == 0xD0 && i+1 < len(s) && s[i+1] >= 0xB0 && s[i+1] <= 0xBF, // а..п
			c == 0xD1 && i+1 < len(s) && s[i+1] >= 0x80 && s[i+1] <= 0x9F: // р..я, ѐ..џ
			i += 2
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError || r == 0x130 || r == 0x3a3 || unicode.ToLower(r) != r {
			return lowerFrom(s, i)
		}
		i += n
	}
	return s
}

// lowerFrom – Lower, когда s[:at] не меняется: А..Я и Ѐ..Џ – сдвигом байтов, остальное – unicode.ToLower и особые
// случаи Python (İ, конечная сигма); неверный UTF-8 – U+FFFD, как у обхода строки по символам.
func lowerFrom(s string, at int) string {
	b := make([]byte, at, len(s)+8)
	copy(b, s[:at])
	for i := at; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			if 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			b = append(b, c)
			i++
			continue
		}
		if (c == 0xD0 || c == 0xD1) && i+1 < len(s) {
			switch c2 := s[i+1]; {
			case c == 0xD0 && c2 >= 0x80 && c2 <= 0x8F: // Ѐ..Џ → ѐ..џ (U+0450..)
				b = append(b, 0xD1, c2+0x10)
				i += 2
				continue
			case c == 0xD0 && c2 >= 0x90 && c2 <= 0x9F: // А..П → а..п
				b = append(b, 0xD0, c2+0x20)
				i += 2
				continue
			case c == 0xD0 && c2 >= 0xA0 && c2 <= 0xAF: // Р..Я → р..я
				b = append(b, 0xD1, c2-0x20)
				i += 2
				continue
			case c == 0xD0 && c2 >= 0xB0 && c2 <= 0xBF, c == 0xD1 && c2 >= 0x80 && c2 <= 0x9F: // а..я, ѐ..џ
				b = append(b, c, c2)
				i += 2
				continue
			}
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == 0x130:
			b = append(b, "i̇"...)
		case r == 0x3a3:
			if finalSigma(s, i) {
				b = utf8.AppendRune(b, 0x3c2)
			} else {
				b = utf8.AppendRune(b, 0x3c3)
			}
		default:
			b = utf8.AppendRune(b, unicode.ToLower(r))
		}
		i += n
	}
	return unsafe.String(unsafe.SliceData(b), len(b))
}

// finalSigma – правило Final_Sigma: перед Σ (через case-ignorable) – буква с регистром, после – нет.
func finalSigma(s string, at int) bool {
	before := false
	for j := at; j > 0; {
		r, n := utf8.DecodeLastRuneInString(s[:j])
		j -= n
		if caseIgnorable(r) {
			continue
		}
		before = cased(r)
		break
	}
	if !before {
		return false
	}
	for j := at + 2; j < len(s); {
		r, n := utf8.DecodeRuneInString(s[j:])
		j += n
		if caseIgnorable(r) {
			continue
		}
		return !cased(r)
	}
	return true
}

func cased(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r)
}

func caseIgnorable(r rune) bool {
	return unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk) ||
		r == '\'' || r == '.' || r == ':' || r == '^' || r == '`' || r == 0xb7 || r == 0x2019
}

// FloatRepr – repr(float): кратчайшая запись, «.0» у целого, экспонента при порядке < -4 или ≥ 16 (1e+16, 1e-05).
func FloatRepr(f float64) string {
	switch {
	case math.IsNaN(f):
		return "nan"
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	e := strconv.FormatFloat(f, 'e', -1, 64) // [-]d[.ddd]e±XX
	sign := ""
	if e[0] == '-' {
		sign, e = "-", e[1:]
	}
	k := strings.IndexByte(e, 'e')
	mant, exp := e[:k], e[k+1:]
	x, _ := strconv.Atoi(exp)
	if x < -4 || x >= 16 {
		return sign + e
	}
	digits := strings.Replace(mant, ".", "", 1)
	if x >= 0 {
		if len(digits) <= x+1 {
			return sign + digits + strings.Repeat("0", x+1-len(digits)) + ".0"
		}
		return sign + digits[:x+1] + "." + digits[x+1:]
	}
	return sign + "0." + strings.Repeat("0", -x-1) + digits
}

// ReprStr – repr(str): кавычки – одинарные, двойные – если внутри есть «'» и нет «"»; непечатаемое – \xNN, \uNNNN.
func ReprStr(s string) string {
	q := byte('\'')
	if strings.IndexByte(s, '\'') >= 0 && strings.IndexByte(s, '"') < 0 {
		q = '"'
	}
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte(q)
	for _, r := range s {
		switch {
		case r == rune(q) || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r < 0x20 || r == 0x7f:
			b.WriteString(`\x`)
			b.WriteString(hexN(int(r), 2))
		case r < utf8.RuneSelf:
			b.WriteRune(r)
		case !printable(r):
			switch {
			case r <= 0xff:
				b.WriteString(`\x` + hexN(int(r), 2))
			case r <= 0xffff:
				b.WriteString(`\u` + hexN(int(r), 4))
			default:
				b.WriteString(`\U` + hexN(int(r), 8))
			}
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte(q)
	return b.String()
}

// printable – str.isprintable() для символа вне ASCII: не Other (Cc, Cf, Cs, Co, Cn) и не Separator (Zs, Zl, Zp).
func printable(r rune) bool {
	return unicode.IsPrint(r) && !unicode.Is(unicode.Zs, r)
}

func hexN(v, w int) string {
	s := strconv.FormatInt(int64(v), 16)
	return strings.Repeat("0", max(0, w-len(s))) + s
}
