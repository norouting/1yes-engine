// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package py

import (
	"strings"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

// Upper – str.upper(): полное отображение Unicode (ß → «SS», ﬁ → «FI»), а не простое unicode.ToUpper.
func Upper(s string) string {
	// не меняется ничего – та же строка, без выделения; заглавная кириллица (D0 80..AF) – без декодера
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c < utf8.RuneSelf:
			if 'a' <= c && c <= 'z' {
				return upperFrom(s, i)
			}
			i++
			continue
		case c == 0xD0 && i+1 < len(s) && s[i+1] >= 0x80 && s[i+1] <= 0xAF: // Ѐ..Џ, А..Я
			i += 2
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if _, ok := upperFull[r]; ok || r == utf8.RuneError || unicode.ToUpper(r) != r {
			return upperFrom(s, i)
		}
		i += n
	}
	return s
}

// upperFrom – Upper, когда s[:at] не меняется: a..z, а..я и ѐ..џ – сдвигом байтов (в upperFull кириллицы нет),
// остальное – upperFull или unicode.ToUpper; неверный UTF-8 – U+FFFD, как у обхода строки по символам.
func upperFrom(s string, at int) string {
	b := make([]byte, at, len(s)+8)
	copy(b, s[:at])
	for i := at; i < len(s); {
		c := s[i]
		if c < utf8.RuneSelf {
			if 'a' <= c && c <= 'z' {
				c -= 'a' - 'A'
			}
			b = append(b, c)
			i++
			continue
		}
		if (c == 0xD0 || c == 0xD1) && i+1 < len(s) {
			switch c2 := s[i+1]; {
			case c == 0xD0 && c2 >= 0x80 && c2 <= 0xAF: // Ѐ..Џ, А..Я
				b = append(b, c, c2)
				i += 2
				continue
			case c == 0xD0 && c2 >= 0xB0 && c2 <= 0xBF: // а..п → А..П
				b = append(b, 0xD0, c2-0x20)
				i += 2
				continue
			case c == 0xD1 && c2 >= 0x80 && c2 <= 0x8F: // р..я → Р..Я
				b = append(b, 0xD0, c2+0x20)
				i += 2
				continue
			case c == 0xD1 && c2 >= 0x90 && c2 <= 0x9F: // ѐ..џ → Ѐ..Џ
				b = append(b, 0xD0, c2-0x10)
				i += 2
				continue
			}
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		if u, ok := upperFull[r]; ok {
			b = append(b, u...)
		} else {
			b = utf8.AppendRune(b, unicode.ToUpper(r))
		}
		i += n
	}
	return unsafe.String(unsafe.SliceData(b), len(b))
}

// Title – str.title(): символ после символа с регистром (Cased) – строчный, остальные – заглавные (titlecase:
// «ǆ» → «ǅ»); апостроф регистра не имеет: «they're» → «They'Re».
func Title(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	prev := false
	for i, r := range s {
		switch {
		case prev && r == 0x3a3:
			if finalSigma(s, i) {
				b.WriteRune(0x3c2)
			} else {
				b.WriteRune(0x3c3)
			}
		case prev && r == 0x130:
			b.WriteString("i̇")
		case prev:
			b.WriteRune(unicode.ToLower(r))
		default:
			if t, ok := titleFull[r]; ok {
				b.WriteString(t)
			} else {
				b.WriteRune(unicode.ToTitle(r))
			}
		}
		prev = IsCased(r)
	}
	return b.String()
}

// IsCased – свойство Cased (Lowercase, Uppercase или Lt): str.islower() or isupper() or istitle() символа.
func IsCased(r rune) bool {
	return unicode.In(r, unicode.Ll, unicode.Lu, unicode.Lt, unicode.Other_Lowercase, unicode.Other_Uppercase)
}

// Find – str.find(sub, start, end) в символах; start, end – как у среза (отрицательные – от конца); -1 – нет.
func Find(s, sub string, start, end int) int {
	rs, ss := []rune(s), []rune(sub)
	a, b := adjust(start, end, len(rs))
	if b-a < len(ss) {
		return -1
	}
	for i := a; i+len(ss) <= b; i++ {
		if runesAt(rs, ss, i) {
			return i
		}
	}
	return -1
}

// RFind – str.rfind(sub, start, end) в символах.
func RFind(s, sub string, start, end int) int {
	rs, ss := []rune(s), []rune(sub)
	a, b := adjust(start, end, len(rs))
	if b-a < len(ss) {
		return -1
	}
	for i := b - len(ss); i >= a; i-- {
		if runesAt(rs, ss, i) {
			return i
		}
	}
	return -1
}

// End – конец строки для Find / RFind: str.find(sub, start) без end.
const End = int(^uint(0) >> 1)

func adjust(start, end, n int) (int, int) {
	if end > n {
		end = n
	} else if end < 0 {
		end = max(0, end+n)
	}
	if start < 0 {
		start = max(0, start+n)
	}
	return start, end
}

func runesAt(rs, ss []rune, i int) bool {
	for j, r := range ss {
		if rs[i+j] != r {
			return false
		}
	}
	return true
}

// ZFill – str.zfill(n): нули слева до n символов (после знака).
func ZFill(s string, n int) string {
	k := Len(s)
	if k >= n {
		return s
	}
	pad := strings.Repeat("0", n-k)
	if s != "" && (s[0] == '+' || s[0] == '-') {
		return s[:1] + pad + s[1:]
	}
	return pad + s
}
