// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт нет: подсказки first.go (наборы первого символа, отбор ветвей и хвостов повторов) и RE2 не меняют ответа –
// сверка с re Python на случайных строках (conform/py/gen_pyre_random.py → testdata/pyre/random.json.gz) и с движком
// без подсказок на случайных строках самого теста.
package pyre

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func readRandom(t *testing.T) *engineDoc {
	f, err := os.Open("../../testdata/pyre/random.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var d engineDoc
	if err := json.NewDecoder(z).Decode(&d); err != nil {
		t.Fatal(err)
	}
	return &d
}

// TestRandomAsPython – случайные строки × шаблоны engine против re Python: как есть, только движком sre и движком
// без подсказок.
func TestRandomAsPython(t *testing.T) {
	d := readRandom(t)
	t.Run("all", func(t *testing.T) { runEngine(t, d) })
	t.Run("sre", func(t *testing.T) {
		noFast = true
		defer func() { noFast = false }()
		runEngine(t, d)
	})
	t.Run("plain", func(t *testing.T) {
		noFast, noHints = true, true
		defer func() { noFast, noHints = false, false }()
		runEngine(t, d)
	})
}

// wordsOf – слова и числа из текста шаблона: склейки из них чаще дают совпадение, чем случайные символы.
var wordsOf = MustCompile(`[^\W\d_]{2,}|[0-9]+`, 0)

// TestHintsAsPlain – подсказки против движка без них: строки эталона и случайные (символы шаблона и края, склейки
// слов шаблона), все виды поиска с pos и endpos.
func TestHintsAsPlain(t *testing.T) {
	d := loadEngine(t)
	var strs []string
	for i, s := range d.Strings {
		// длинные строки из одного символа – экспоненциальный бэктрекинг у (a*)*b и т.п. (и в Python)
		if len(s) <= 200 && i%20 == 0 && !(len(s) > 40 && len(strings.Trim(s, s[:1])) < 3) {
			strs = append(strs, s)
		}
	}
	nrand := 60
	if testing.Short() {
		strs, nrand = strs[:min(len(strs), 30)], 20
	}
	seps := []string{" ", "", ".", "\n", "(", ")", ",", " = ", "\u00a0", ";"}
	rnd := rand.New(rand.NewPCG(5, 6))
	ops := func(r *Regexp, s string) string {
		n := len(s)
		return fmt.Sprint(spansOf(r.FindIter(s)), mflat(r.Search(s)), mflat(r.SearchAt(s, n/3)),
			mflat(r.SearchRange(s, n/4, 3*n/4)), mflat(r.Match(s)), mflat(r.FullMatch(s)), mflat(r.MatchAt(s, n/3)),
			r.MatchString(s))
	}
	fails, pats, cases := 0, 0, 0
	for i := range d.Patterns {
		p := &d.Patterns[i]
		if p.Err != "" {
			continue
		}
		r, err := compile(p.P, flagsOfPy(p.F))
		if err != nil {
			t.Fatal(err)
		}
		noHints = true
		plain, _ := compile(p.P, flagsOfPy(p.F))
		noHints = false
		pats++
		alpha := []rune(p.P + "ёЁеЕaAzZ09_ \n\t\u00a0.;()\"=ſKkß١")
		words := wordsOf.FindAll(p.P)
		subj := strs[:len(strs):len(strs)]
		for k := range nrand {
			var b strings.Builder
			if k%2 == 0 || len(words) == 0 {
				for range rnd.IntN(40) {
					b.WriteRune(alpha[rnd.IntN(len(alpha))])
				}
			} else {
				for range 1 + rnd.IntN(6) {
					w := words[rnd.IntN(len(words))]
					switch rnd.IntN(6) {
					case 0:
						w = strings.ToLower(w)
					case 1:
						w = strings.ToUpper(w)
					}
					b.WriteString(w)
					b.WriteString(seps[rnd.IntN(len(seps))])
				}
			}
			subj = append(subj, b.String())
		}
		for _, s := range subj {
			cases++
			noFast = true
			want := ops(plain, s)
			got := ops(r, s)
			noFast = false
			gotFast := ops(r, s)
			if got != want || gotFast != want {
				fails++
				if fails <= 20 {
					t.Errorf("%q (%s) на %q:\n  подсказки %s\n  RE2       %s\n  без них   %s", p.P, p.F, s, got, gotFast,
						want)
				}
			}
		}
	}
	t.Logf("шаблонов %d, строк %d, расхождений %d", pats, cases, fails)
}

// TestRuneSet – runeSet против наборов диапазонов: has на символах всех классов длины UTF-8 и index – с шагом
// state.char, в том числе по неверному UTF-8.
func TestRuneSet(t *testing.T) {
	rnd := rand.New(rand.NewPCG(7, 8))
	edge := []rune{0, 0x7f, 0x80, 0x7ff, 0x800, 0xd7ff, 0xe000, 0xfffd, 0xffff, 0x10000, utf8.MaxRune}
	randRune := func() rune {
		switch rnd.IntN(4) {
		case 0:
			return rune(rnd.IntN(0x80))
		case 1:
			return rune(0x80 + rnd.IntN(0x780))
		case 2:
			return rune(0x800 + rnd.IntN(0xf800))
		}
		return rune(rnd.IntN(utf8.MaxRune + 1))
	}
	for range 300 {
		var bounds []rune
		for range 2 * (1 + rnd.IntN(8)) {
			bounds = append(bounds, randRune())
		}
		bounds = append(bounds, edge[rnd.IntN(len(edge))], edge[rnd.IntN(len(edge))])
		slices.Sort(bounds)
		var set []rng
		for j := 0; j+1 < len(bounds); j += 2 {
			if len(set) > 0 && bounds[j] <= set[len(set)-1].hi+1 {
				set[len(set)-1].hi = max(set[len(set)-1].hi, bounds[j+1])
				continue
			}
			set = append(set, rng{bounds[j], bounds[j+1]})
		}
		rs := newRuneSet(set)
		for c := rune(-1); c < 0x900; c++ {
			if rs.has(c) != (c >= 0 && inRanges(set, c)) {
				t.Fatalf("has(%#x) в %v", c, set)
			}
		}
		for range 2000 {
			c := randRune()
			if rs.has(c) != inRanges(set, c) {
				t.Fatalf("has(%#x) в %v", c, set)
			}
		}
		for range 50 {
			var b []byte
			for range rnd.IntN(12) {
				if rnd.IntN(5) == 0 {
					b = append(b, byte(rnd.IntN(256)))
				} else {
					b = utf8.AppendRune(b, randRune())
				}
			}
			s := string(b)
			if runeCount(s) != utf8.RuneCountInString(s) {
				t.Fatalf("runeCount(%q) %d, utf8 %d", s, runeCount(s), utf8.RuneCountInString(s))
			}
			st := &state{s: s}
			for p := 0; p <= len(s); p++ {
				want := -1
				for q := p; q < len(s); {
					c, w := st.char(q)
					if inRanges(set, c) {
						want = q
						break
					}
					q += w
				}
				if got := rs.index(s, p, len(s)); got != want {
					t.Fatalf("index(%q, %d) %d, по символам %d; набор %v", s, p, got, want, set)
				}
			}
		}
	}
}

// TestInfoSetAsCharset – набор из INFO (SRE_INFO_CHARSET) как runeSet против SRE(charset) по коду.
func TestInfoSetAsCharset(t *testing.T) {
	d := loadEngine(t)
	n := 0
	for i := range d.Patterns {
		p := &d.Patterns[i]
		if p.Err != "" {
			continue
		}
		r, err := compile(p.P, flagsOfPy(p.F))
		if err != nil || r.infoSet == nil {
			continue
		}
		n++
		for c := rune(0); c < 0x3000; c++ {
			if r.infoSet.has(c) != charset(r.code, 5, c) {
				t.Fatalf("%q (%s): символ %#x – runeSet %v, SRE(charset) %v", p.P, p.F, c, r.infoSet.has(c),
					charset(r.code, 5, c))
			}
		}
		for _, c := range []rune{0xfb00, 0xff21, 0x10400, 0x1d400, 0x1e900, utf8.MaxRune} {
			if r.infoSet.has(c) != charset(r.code, 5, c) {
				t.Fatalf("%q (%s): символ %#x", p.P, p.F, c)
			}
		}
	}
	t.Logf("шаблонов с набором INFO %d", n)
}
