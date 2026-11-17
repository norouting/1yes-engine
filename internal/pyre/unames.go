// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт CPython 3.13 Modules/unicodedata.c (_getcode, find_syllable, parse_hex_code): unicodedata.lookup для \N{...}
// в шаблоне – имена без учёта регистра ASCII, синонимы, выводимые имена слогов хангыля и «ПРЕФИКС-ХЕКС».
package pyre

import (
	"bytes"
	"compress/zlib"
	_ "embed"
	"io"
	"strconv"
	"strings"
	"sync"
)

//go:embed unames.bin
var unamesBin []byte

type nameFamily struct {
	prefix string
	ranges []rng
}

var (
	unamesOnce sync.Once
	unames     map[string]rune
)

func loadNames() {
	zr, err := zlib.NewReader(bytes.NewReader(unamesBin))
	if err != nil {
		panic("pyre: unames.bin: " + err.Error())
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		panic("pyre: unames.bin: " + err.Error())
	}
	unames = make(map[string]rune, 34000)
	for _, line := range strings.Split(string(raw), "\n") {
		hex, name, _ := strings.Cut(line, ";")
		v, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			panic("pyre: unames.bin: " + line)
		}
		unames[name] = rune(v)
	}
}

// слоги хангыля: начальные, гласные, конечные (hangul_syllables)
var (
	hangulL = []string{"G", "GG", "N", "D", "DD", "R", "M", "B", "BB", "S", "SS", "", "J", "JJ", "C", "K", "T", "P", "H"}
	hangulV = []string{"A", "AE", "YA", "YAE", "EO", "E", "YEO", "YE", "O", "WA", "WAE", "OE", "YO", "U", "WEO", "WE",
		"WI", "YU", "EU", "YI", "I"}
	hangulT = []string{"", "G", "GG", "GS", "N", "NJ", "NH", "D", "L", "LG", "LM", "LB", "LS", "LT", "LP", "LH", "M",
		"B", "BS", "S", "SS", "NG", "J", "C", "K", "T", "P", "H"}
)

// hasPrefixFold – PyOS_strnicmp(s, prefix, len(prefix)) == 0.
func hasPrefixFold(s, prefix string) bool {
	return len(s) >= len(prefix) && asciiUpper(s[:len(prefix)]) == prefix
}

func asciiUpper(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 32
		}
	}
	return string(b)
}

// findSyllable – самое длинное совпадение из таблицы (при равной длине – первое); -1 – нет.
func findSyllable(s string, table []string) (n, idx int) {
	n, idx = -1, -1
	for i, t := range table {
		if len(t) <= n {
			continue
		}
		if len(s) >= len(t) && asciiUpper(s[:len(t)]) == t {
			n, idx = len(t), i
		}
	}
	if n < 0 {
		n = 0
	}
	return n, idx
}

// parseHexCode – номер символа из «ХЕКС» выводимого имени: 4–6 цифр, без ведущего нуля; -1 – не номер.
func parseHexCode(s string) rune {
	if len(s) < 4 || len(s) > 6 || s[0] == '0' {
		return -1
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil || v > 0x10ffff {
		return -1
	}
	return rune(v)
}

// lookupName – unicodedata.lookup(name) для одного символа (последовательности имён – как «не найдено»: ord падает).
func lookupName(name string) (rune, bool) {
	const hangul = "HANGUL SYLLABLE "
	if hasPrefixFold(name, hangul) {
		rest := name[len(hangul):]
		n, l := findSyllable(rest, hangulL)
		rest = rest[n:]
		n, v := findSyllable(rest, hangulV)
		rest = rest[n:]
		n, t := findSyllable(rest, hangulT)
		rest = rest[n:]
		if l >= 0 && v >= 0 && t >= 0 && rest == "" {
			return rune(0xAC00 + (l*21+v)*28 + t), true
		}
		return 0, false
	}
	for _, f := range nameFamilies {
		if hasPrefixFold(name, f.prefix) {
			c := parseHexCode(name[len(f.prefix):])
			if c >= 0 && inRanges(f.ranges, c) {
				return c, true
			}
			return 0, false
		}
	}
	unamesOnce.Do(loadNames)
	c, ok := unames[asciiUpper(name)]
	return c, ok
}
