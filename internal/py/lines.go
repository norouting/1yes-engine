// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package py

import "strings"

// lineBreak – байты, с которых может начаться граница строки str.splitlines(): ASCII-границы и первые байты
// UTF-8 у U+0085 (C2 85), U+2028 и U+2029 (E2 80 A8/A9). Остальные байты, и все продолжения UTF-8, границу не
// начинают – идём по байтам, не декодируя знаки (модули на кириллице – вдвое меньше работы, 08.11).
var lineBreak = [256]bool{'\n': true, '\r': true, '\v': true, '\f': true, 0x1c: true, 0x1d: true, 0x1e: true,
	0xc2: true, 0xe2: true}

// SplitLines – str.splitlines(): границы строк – \n, \r, \r\n, \v, \f, \x1c, \x1d, \x1e, \x85, U+2028, U+2029;
// пустой хвост после последней границы не даёт строки.
func SplitLines(s string) []string {
	if s == "" {
		return nil
	}
	out := make([]string, 0, strings.Count(s, "\n")+1)
	start := 0
	for i := 0; i < len(s); {
		c := s[i]
		if !lineBreak[c] {
			i++
			continue
		}
		n := 1
		switch c {
		case '\r':
			if i+1 < len(s) && s[i+1] == '\n' {
				n = 2
			}
		case 0xc2:
			n = 0
			if i+1 < len(s) && s[i+1] == 0x85 {
				n = 2
			}
		case 0xe2:
			n = 0
			if i+2 < len(s) && s[i+1] == 0x80 && (s[i+2] == 0xa8 || s[i+2] == 0xa9) {
				n = 3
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
