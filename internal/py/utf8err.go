// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт CPython 3.13 Objects/unicodeobject.c (unicode_decode_utf8, UnicodeDecodeError.__str__),
// Objects/stringlib/codecs.h (utf8_decode)
package py

import "strings"

// UTF8Error – bytes.decode("utf-8") (errors="strict", весь вход): nil – байты верные, иначе UnicodeDecodeError с
// текстом CPython – первая ошибка: байт или байты, позиция, причина.
func UTF8Error(b []byte) error {
	for i := 0; i < len(b); {
		n, ch := utf8Seq(b, i)
		if n > 0 {
			i += n
			continue
		}
		end, reason := len(b), "unexpected end of data"
		switch ch {
		case 1:
			end, reason = i+1, "invalid start byte"
		case 2, 3, 4:
			end, reason = i+ch-1, "invalid continuation byte"
		}
		if end == i+1 {
			return Raise("UnicodeDecodeError", "'utf-8' codec can't decode byte 0x%02x in position %d: %s", b[i], i, reason)
		}
		return Raise("UnicodeDecodeError", "'utf-8' codec can't decode bytes in position %d-%d: %s", i, end-1, reason)
	}
	return nil
}

// utf8Seq – последовательность с b[i]: длина верной (n > 0) или код ошибки CPython (ch): 0 – данные кончились внутри
// последовательности, 1 – неверный первый байт, 2..4 – неверный продолжающий байт (ошибка – ch-1 байт).
func utf8Seq(b []byte, i int) (n, ch int) {
	c, rest := b[i], len(b)-i
	cont := func(j int) bool { return b[i+j] >= 0x80 && b[i+j] < 0xC0 }
	switch {
	case c < 0x80:
		return 1, 0
	case c < 0xC2: // продолжающий байт или C0, C1 – поддельные 0000-007F
		return 0, 1
	case c < 0xE0:
		if rest < 2 {
			return 0, 0
		}
		if !cont(1) {
			return 0, 2
		}
		return 2, 0
	case c < 0xF0:
		// E0 80..9F – поддельные 0000-07FF, ED A0..BF – суррогаты
		bad2 := func() bool { c2 := b[i+1]; return !cont(1) || c == 0xE0 && c2 < 0xA0 || c == 0xED && c2 >= 0xA0 }
		if rest < 3 {
			if rest >= 2 && bad2() {
				return 0, 2
			}
			return 0, 0
		}
		if bad2() {
			return 0, 2
		}
		if !cont(2) {
			return 0, 3
		}
		return 3, 0
	case c < 0xF5:
		// F0 80..8F – поддельные 0000-FFFF, F4 90..BF – больше 10FFFF
		bad2 := func() bool { c2 := b[i+1]; return !cont(1) || c == 0xF0 && c2 < 0x90 || c == 0xF4 && c2 >= 0x90 }
		if rest < 4 {
			if rest < 2 {
				return 0, 0
			}
			if bad2() {
				return 0, 2
			}
			if rest >= 3 && !cont(2) {
				return 0, 3
			}
			return 0, 0
		}
		if bad2() {
			return 0, 2
		}
		if !cont(2) {
			return 0, 3
		}
		if !cont(3) {
			return 0, 4
		}
		return 4, 0
	}
	return 0, 1
}

// DecodeReplace – bytes.decode("utf-8", errors="replace"): каждая ошибка CPython (неверный первый байт, обрыв
// последовательности, конец данных внутри неё) – один U+FFFD на её байты.
func DecodeReplace(b []byte) string {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); {
		n, ch := utf8Seq(b, i)
		if n > 0 {
			out = append(out, b[i:i+n]...)
			i += n
			continue
		}
		end := len(b)
		switch ch {
		case 1:
			end = i + 1
		case 2, 3, 4:
			end = i + ch - 1
		}
		out = append(out, "\ufffd"...)
		i = end
	}
	return string(out)
}

// ReadText – open(path, encoding="utf-8", errors="replace").read() из байтов: замена ошибок, переводы строк
// \r\n и \r – \n (universal newlines).
func ReadText(b []byte) string {
	s := DecodeReplace(b)
	if !strings.Contains(s, "\r") {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}
