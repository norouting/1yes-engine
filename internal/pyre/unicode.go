// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт Modules/_sre/sre.c (Python 3.13): классы символов и регистр sre (sre_category, sre_lower_unicode,
// sre_upper_unicode, _sre.unicode_iscased) – по таблицам Python (tables.go), а не unicode Go: версии Unicode разные
// (Go 1.26 – 15.0, Python 3.13 – 15.1), и регистр sre – не simple-отображение Go (ß → «S» у sre_upper).
package pyre

type rng struct{ lo, hi rune }

type caseRun struct {
	lo, hi rune
	step   int32
	d      int32
}

func inRanges(t []rng, c rune) bool {
	lo, hi := 0, len(t)
	for lo < hi {
		m := int(uint(lo+hi) >> 1)
		if t[m].hi < c {
			lo = m + 1
		} else {
			hi = m
		}
	}
	return lo < len(t) && t[lo].lo <= c
}

// bmp – битовая карта класса на BMP (поиск по таблице – только выше).
type bmp [1 << 16 / 64]uint64

func (b *bmp) has(c rune) bool { return b[c>>6]&(1<<(c&63)) != 0 }

func bmpOf(t []rng) *bmp {
	b := new(bmp)
	for _, r := range t {
		for c := r.lo; c <= r.hi && c < 1<<16; c++ {
			b[c>>6] |= 1 << (c & 63)
		}
	}
	return b
}

var wordBMP, digitBMP, spaceBMP = *bmpOf(uniWord), *bmpOf(uniDigit), *bmpOf(uniSpace)

// isWord – SRE_UNI_IS_WORD: str.isalnum() или «_». Выше BMP – таблицей (вне быстрого пути, чтобы встраивалось).
func isWord(c rune) bool {
	if uint32(c) < 1<<16 {
		return wordBMP[c>>6]&(1<<(c&63)) != 0
	}
	return isWordHi(c)
}

// isDigit – SRE_UNI_IS_DIGIT: str.isdecimal().
func isDigit(c rune) bool {
	if uint32(c) < 1<<16 {
		return digitBMP[c>>6]&(1<<(c&63)) != 0
	}
	return isDigitHi(c)
}

// isSpace – SRE_UNI_IS_SPACE: str.isspace().
func isSpace(c rune) bool {
	if uint32(c) < 1<<16 {
		return spaceBMP[c>>6]&(1<<(c&63)) != 0
	}
	return isSpaceHi(c)
}

// выше BMP – отдельными функциями: быстрый путь встраивается
func isWordHi(c rune) bool  { return inRanges(uniWord, c) }
func isDigitHi(c rune) bool { return inRanges(uniDigit, c) }
func isSpaceHi(c rune) bool { return inRanges(uniSpace, c) }

// isWordA, isDigitA, isSpaceA – то же для re.ASCII (SRE_IS_WORD и т.д.: только ASCII).
func isWordA(c rune) bool  { return c >= 0 && c < 128 && wordBMP.has(c) }
func isDigitA(c rune) bool { return c >= '0' && c <= '9' }
func isSpaceA(c rune) bool {
	return c == ' ' || c >= '\t' && c <= '\r'
}

func caseMap(t []caseRun, c rune) rune {
	i, hi := 0, len(t)
	for i < hi {
		m := int(uint(i+hi) >> 1)
		if t[m].hi < c {
			i = m + 1
		} else {
			hi = m
		}
	}
	if i < len(t) && t[i].lo <= c && (c-t[i].lo)%t[i].step == 0 {
		return c + t[i].d
	}
	return c
}

// lowerU – sre_lower_unicode (_PyUnicode_ToLowercase: у символов с полным отображением – его первый символ).
func lowerU(c rune) rune {
	if uint32(c) < caseTabN {
		return caseTab[0][c]
	}
	return lowerHi(c)
}

// upperU – sre_upper_unicode (_PyUnicode_ToUppercase).
func upperU(c rune) rune {
	if uint32(c) < caseTabN {
		return caseTab[1][c]
	}
	return upperHi(c)
}

//go:noinline
func lowerHi(c rune) rune { return caseMap(lowerRuns, c) }

//go:noinline
func upperHi(c rune) rune { return caseMap(upperRuns, c) }

// caseTab – lowerU и upperU до U+0800 (ASCII, латиница, греческий, кириллица) готовой таблицей.
const caseTabN = 0x800

var caseTab = func() (t [2][caseTabN]rune) {
	for c := rune(0); c < caseTabN; c++ {
		t[0][c], t[1][c] = caseMap(lowerRuns, c), caseMap(upperRuns, c)
		if c < 128 {
			t[0][c], t[1][c] = lowerA(c), upperA(c)
		}
	}
	return t
}()

// iscasedU – _sre.unicode_iscased.
func iscasedU(c rune) bool { return c != lowerU(c) || c != upperU(c) }

// lowerA – sre_lower_ascii.
func lowerA(c rune) rune {
	if c >= 'A' && c <= 'Z' {
		return c + 32
	}
	return c
}

// iscasedA – _sre.ascii_iscased.
func iscasedA(c rune) bool { return c < 128 && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') }

// extraCases – re._casefix._EXTRA_CASES: нижний регистр → другие нижние с тем же верхним.
var extraCases = map[rune][]rune{
	0x0069: {0x0131}, 0x0073: {0x017f}, 0x00b5: {0x03bc}, 0x0131: {0x0069}, 0x017f: {0x0073},
	0x0345: {0x03b9, 0x1fbe}, 0x0390: {0x1fd3}, 0x03b0: {0x1fe3}, 0x03b2: {0x03d0}, 0x03b5: {0x03f5},
	0x03b8: {0x03d1}, 0x03b9: {0x0345, 0x1fbe}, 0x03ba: {0x03f0}, 0x03bc: {0x00b5}, 0x03c0: {0x03d6},
	0x03c1: {0x03f1}, 0x03c2: {0x03c3}, 0x03c3: {0x03c2}, 0x03c6: {0x03d5}, 0x03d0: {0x03b2}, 0x03d1: {0x03b8},
	0x03d5: {0x03c6}, 0x03d6: {0x03c0}, 0x03f0: {0x03ba}, 0x03f1: {0x03c1}, 0x03f5: {0x03b5}, 0x0432: {0x1c80},
	0x0434: {0x1c81}, 0x043e: {0x1c82}, 0x0441: {0x1c83}, 0x0442: {0x1c84, 0x1c85}, 0x044a: {0x1c86},
	0x0463: {0x1c87}, 0x1c80: {0x0432}, 0x1c81: {0x0434}, 0x1c82: {0x043e}, 0x1c83: {0x0441},
	0x1c84: {0x0442, 0x1c85}, 0x1c85: {0x0442, 0x1c84}, 0x1c86: {0x044a}, 0x1c87: {0x0463}, 0x1c88: {0xa64b},
	0x1e61: {0x1e9b}, 0x1e9b: {0x1e61}, 0x1fbe: {0x0345, 0x03b9}, 0x1fd3: {0x0390}, 0x1fe3: {0x03b0},
	0xa64b: {0x1c88}, 0xfb05: {0xfb06}, 0xfb06: {0xfb05},
}

// isIdentifier – str.isidentifier() (имя группы).
func isIdentifier(s []rune) bool {
	if len(s) == 0 || s[0] != '_' && !inRanges(xidStart, s[0]) {
		return false
	}
	for _, c := range s[1:] {
		if !inRanges(xidCont, c) {
			return false
		}
	}
	return true
}
