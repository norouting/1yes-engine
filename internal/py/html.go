// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт Lib/html/__init__.py (unescape) Python 3.13
package py

import (
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"
)

// invalidCharrefs – _invalid_charrefs: числовая ссылка → текст (0x80–0x9F – как Windows-1252).
var invalidCharrefs = map[int64]string{0x00: "\ufffd", 0x0d: "\r", 0x80: "€", 0x81: "\u0081", 0x82: "‚",
	0x83: "ƒ", 0x84: "„", 0x85: "\u2026", 0x86: "†", 0x87: "‡", 0x88: "ˆ", 0x89: "‰",
	0x8a: "Š", 0x8b: "‹", 0x8c: "Œ", 0x8d: "\u008d", 0x8e: "Ž", 0x8f: "\u008f", 0x90: "\u0090",
	0x91: "‘", 0x92: "’", 0x93: "“", 0x94: "”", 0x95: "•", 0x96: "–", 0x97: "\u2014",
	0x98: "˜", 0x99: "™", 0x9a: "š", 0x9b: "›", 0x9c: "œ", 0x9d: "\u009d", 0x9e: "ž",
	0x9f: "Ÿ"}

// invalidCodepoint – num in _invalid_codepoints: такая ссылка исчезает.
func invalidCodepoint(n int64) bool {
	switch {
	case n >= 0x1 && n <= 0x8, n >= 0xe && n <= 0x1f, n >= 0x7f && n <= 0x9f, n >= 0xfdd0 && n <= 0xfdef, n == 0xb:
		return true
	}
	return n >= 0xfffe && n <= 0x10ffff && n&0xfffe == 0xfffe
}

// charrefText – _replace_charref для числовой ссылки: цифры (без «;»), основание.
func charrefText(digits string, base int) string {
	if base == 10 && len(digits) > IntMaxStrDigits {
		Throw("ValueError", "Exceeds the limit (4300 digits) for integer string conversion: value has "+
			strconv.Itoa(len(digits))+" digits; use sys.set_int_max_str_digits() to increase the limit")
	}
	b, _ := new(big.Int).SetString(digits, base)
	if !b.IsInt64() || b.Int64() > 0x10ffff {
		return "\ufffd"
	}
	n := b.Int64()
	if s, ok := invalidCharrefs[n]; ok {
		return s
	}
	if n >= 0xd800 && n <= 0xdfff {
		return "\ufffd"
	}
	if invalidCodepoint(n) {
		return ""
	}
	return string(rune(n))
}

// charref – ссылка с s[i] == '&' по _charref: длина совпадения и текст замены; n = 0 – не ссылка.
func charref(s string, i int) (int, string) {
	j := i + 1
	if j < len(s) && s[j] == '#' {
		k := j + 1
		if k < len(s) && s[k] >= '0' && s[k] <= '9' {
			e := k
			for e < len(s) && s[e] >= '0' && s[e] <= '9' {
				e++
			}
			t := charrefText(s[k:e], 10)
			if e < len(s) && s[e] == ';' {
				e++
			}
			return e - i, t
		}
		if k < len(s) && (s[k] == 'x' || s[k] == 'X') {
			e := k + 1
			for e < len(s) && isHex(s[e]) {
				e++
			}
			if e > k+1 {
				t := charrefText(s[k+1:e], 16)
				if e < len(s) && s[e] == ';' {
					e++
				}
				return e - i, t
			}
		}
		return 0, ""
	}
	// [^\t\n\f <&#;]{1,32};?
	e, n := j, 0
	for e < len(s) && n < 32 {
		r, w := utf8.DecodeRuneInString(s[e:])
		if r == '\t' || r == '\n' || r == '\f' || r == ' ' || r == '<' || r == '&' || r == '#' || r == ';' {
			break
		}
		e += w
		n++
	}
	if n == 0 {
		return 0, ""
	}
	name := s[j:e]
	if e < len(s) && s[e] == ';' {
		e++
		name += ";"
	}
	if v, ok := html5[name]; ok {
		return e - i, v
	}
	// самое длинное имя-начало (по символам, не короче двух)
	cut := []int{}
	for p := range name {
		cut = append(cut, p)
	}
	for x := len(cut) - 1; x > 1; x-- {
		if v, ok := html5[name[:cut[x]]]; ok {
			return e - i, v + name[cut[x]:]
		}
	}
	return e - i, "&" + name
}

func isHex(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }

// HTMLUnescape – html.unescape(s): именованные (HTML5, с «;» и без – самое длинное известное начало) и числовые
// ссылки; недопустимые числовые – как в стандарте (замена, U+FFFD или пусто). Десятичная ссылка длиннее 4300 цифр –
// ValueError (panic, как Throw).
func HTMLUnescape(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	var b strings.Builder
	last := 0
	for i := 0; i < len(s); {
		if s[i] != '&' {
			i++
			continue
		}
		n, t := charref(s, i)
		if n == 0 {
			i++
			continue
		}
		b.WriteString(s[last:i])
		b.WriteString(t)
		i += n
		last = i
	}
	b.WriteString(s[last:])
	return b.String()
}
