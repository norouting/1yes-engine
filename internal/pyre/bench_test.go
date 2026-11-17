// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт нет: бенчмарки pyre (RE2-путь, движок sre, regexp2 – прежний перевод) на тексте из строк корпуса erp26
// (testdata/pyre/engine.json), размноженном до десятков МБ.
package pyre

import (
	"strings"
	"sync"
	"testing"

	"github.com/dlclark/regexp2"
)

var benchText = sync.OnceValue(func() string {
	d, err := readEngine()
	if err != nil {
		panic(err)
	}
	var sb strings.Builder
	for sb.Len() < 32<<20 {
		for _, s := range d.Strings {
			sb.WriteString(s)
			sb.WriteByte('\n')
		}
	}
	return sb.String()
})

// типичные шаблоны engine: поиск по модулю, слова, просмотр, \b Unicode, литералы строк, комментарии
var benchPats = []struct {
	name, py, net string
	f             Flag
}{
	{"proc", `(?im)^[ \t]*(?:Процедура|Функция)[ \t]+([\wЁё]+)[ \t]*\(`, `(?im)^[ \t]*(?:Процедура|Функция)[ \t]+([\wЁё]+)[ \t]*\(`, 0},
	{"path", `[\wЁё]+\.[\wЁё]+\.Видимость`, `[\wЁё]+\.[\wЁё]+\.Видимость`, 0},
	{"ident", `(?<![\wЁё.])ЭтотОбъект(?![\wЁё])`, `(?<![\wЁё.])ЭтотОбъект(?![\wЁё])`, 0},
	{"word", `\bЕсли\b`, `\bЕсли\b`, 0},
	{"str", `"(?:[^"\n]|"")*"`, `"(?:[^"\n]|"")*"`, 0},
	{"comment", `//[^\n]*`, `//[^\n]*`, 0},
	{"assign", `\s*(\w+)\.Доступность\s*=\s*Истина\b`, `\s*(\w+)\.Доступность\s*=\s*Истина\b`, 0},
	{"num", `\d+(?:\.\d+)?`, `\d+(?:\.\d+)?`, 0},
}

func benchFind(b *testing.B, sre bool) {
	text := benchText()
	for _, bp := range benchPats {
		r := MustCompile(bp.py, bp.f)
		b.Run(bp.name, func(b *testing.B) {
			noFast = sre
			defer func() { noFast = false }()
			b.SetBytes(int64(len(text)))
			for b.Loop() {
				n := 0
				st := r.state(text, 0, len(text))
				r.scan(st, 0, func(*state) { n++ })
				r.release(st)
			}
		})
	}
}

// BenchmarkFindIter – все совпадения по 32 МБ (finditer без сборки Match).
func BenchmarkFindIter(b *testing.B) { benchFind(b, false) }

// BenchmarkFindIterSRE – то же только движком sre.
func BenchmarkFindIterSRE(b *testing.B) { benchFind(b, true) }

// BenchmarkFindIterRegexp2 – прежний путь: regexp2 по символам строки.
func BenchmarkFindIterRegexp2(b *testing.B) {
	text := benchText()
	runes := []rune(text)
	for _, bp := range benchPats {
		re := regexp2.MustCompile(bp.net, regexp2.None)
		b.Run(bp.name, func(b *testing.B) {
			b.SetBytes(int64(len(text)))
			for b.Loop() {
				n := 0
				m, _ := re.FindRunesMatch(runes)
				for m != nil {
					n++
					m, _ = re.FindNextMatch(m)
				}
			}
		})
	}
}

// BenchmarkSearchPos – цикл search(text, pos) по одной длинной строке (как в engine): линейный, не квадратичный.
func BenchmarkSearchPos(b *testing.B) {
	text := benchText()
	for _, bp := range benchPats[:3] {
		r := MustCompile(bp.py, bp.f)
		b.Run(bp.name, func(b *testing.B) {
			b.SetBytes(int64(len(text)))
			for b.Loop() {
				pos := 0
				for {
					m := r.SearchAt(text, pos)
					if m == nil {
						break
					}
					pos = max(m.End(0), m.Start(0)+1)
				}
			}
		})
	}
}
