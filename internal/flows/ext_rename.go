// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"strings"
	"unicode"

	"github.com/1yes-pro/engine/internal/py"
)

// Правка, которая переименовала процедуру (опечатка в имени, «ОбработатьЗадачу» → «ВыполнитьЗадачу» вместе с
// вызовами), давала два прогона «вызов напрямую»: старой процедуры – её нет после правки, и всё, что она делала,
// «пропало», и новой – её нет до правки, и всё «появилось». Пользователь видел зеркальные списки движений и исключений
// на одну и ту же логику. Здесь процедура, которая есть только до правки, и процедура, которая есть только после, с
// похожим телом – одна процедура под новым именем: вызов напрямую – один прогон, до правки старым именем, после –
// новым, и разница – только то, что правка поменяла в теле. Параметры – те же; переименование со сменой параметров
// («ЗавершитьАктивность(Задача, Активность, Ответ)» → «ЗавершитьВстречу(Задача, Ответ)») – если в именах есть общее
// слово (extRenameWord): без него процедура с другой сигнатурой и похожим телом – скорее новая, а не прежняя.

// extRenameSame – доля общих строк тела, с которой процедуры – одна под новым именем.
const extRenameSame = 0.5

// extRenames – переименования модуля path среди процедур правки ns (имена в нижнем регистре): старое имя → новое
// (как его пишет модуль после правки).
func (ix *impIx) extRenames(path string, ns []string) map[string]string {
	edited := map[string]bool{}
	for _, n := range ns {
		edited[py.Lower(n)] = true
	}
	only := func(side, other string) []*impProc { // процедуры правки, которых нет на другой стороне
		have := map[string]bool{}
		for _, p := range ix.procs(path, other) {
			have[py.Lower(p.Name)] = true
		}
		var out []*impProc
		for _, p := range ix.procs(path, side) {
			if n := py.Lower(p.Name); edited[n] && !have[n] {
				out = append(out, p)
			}
		}
		return out
	}
	gone, came := only("before", "after"), only("after", "before")
	out := map[string]string{}
	used := map[*impProc]bool{}
	for _, g := range gone {
		var best *impProc
		top, tie := 0.0, false
		for _, c := range came {
			if used[c] || !extSameParams(g.Params, c.Params) && !extRenameWord(g.Name, c.Name) {
				continue
			}
			switch s := extBodySame(g, c); {
			case s > top:
				best, top, tie = c, s, false
			case s == top:
				tie = true
			}
		}
		if best != nil && !tie && top >= extRenameSame {
			out[py.Lower(g.Name)] = best.Name
			used[best] = true
		}
	}
	return out
}

// extProcName – имя процедуры n модуля path, как его пишет модуль на стороне side (нет – n).
func (ix *impIx) extProcName(path, side, n string) string {
	for _, p := range ix.procs(path, side) {
		if py.Lower(p.Name) == py.Lower(n) {
			return p.Name
		}
	}
	return n
}

func extSameParams(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if py.Lower(a[i]) != py.Lower(b[i]) {
			return false
		}
	}
	return true
}

// extRenameWord – в именах a и b есть общее слово («Завершить» в «ЗавершитьАктивность» и «ЗавершитьВстречу»): части
// по заглавным буквам и «_», не короче 4 букв (предлоги и союзы – не в счёт).
func extRenameWord(a, b string) bool {
	words := func(s string) map[string]bool {
		out := map[string]bool{}
		var cur []rune
		flush := func() {
			if len(cur) >= 4 {
				out[py.Lower(string(cur))] = true
			}
			cur = cur[:0]
		}
		for _, r := range s {
			switch {
			case r == '_':
				flush()
				continue
			case unicode.IsUpper(r):
				flush()
			}
			cur = append(cur, r)
		}
		flush()
		return out
	}
	wb := words(b)
	for w := range words(a) {
		if wb[w] {
			return true
		}
	}
	return false
}

// extBodySame – доля общих строк тела (без заголовка и строки конца, пустые не в счёт): 2·общих / (строк a + строк b).
func extBodySame(a, b *impProc) float64 {
	body := func(p *impProc) []string {
		text := p.Text
		if i := strings.IndexByte(text, ')'); i >= 0 {
			text = text[i+1:]
		}
		var out []string
		for _, l := range py.SplitLines(text) {
			if l = py.Strip(l); l != "" {
				out = append(out, py.Lower(l))
			}
		}
		if len(out) > 0 { // «КонецПроцедуры» / «КонецФункции»
			out = out[:len(out)-1]
		}
		if len(out) > 0 && (strings.HasPrefix(out[0], "экспорт") || strings.HasPrefix(out[0], "export")) {
			out = out[1:]
		}
		return out
	}
	la, lb := body(a), body(b)
	if len(la)+len(lb) == 0 {
		return 1
	}
	left := map[string]int{}
	for _, l := range la {
		left[l]++
	}
	common := 0
	for _, l := range lb {
		if left[l] > 0 {
			left[l]--
			common++
		}
	}
	return 2 * float64(common) / float64(len(la)+len(lb))
}
