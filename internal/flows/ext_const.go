// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Сравнение в строках правки, результат которого не зависит от данных: прогон его не покажет, если ветка не исполнилась,
// а исполнилась – не отличит «ветка не нужна» от «условие сломано». Ловим по тексту три вида: операнд сравнивается сам
// с собой (в коде и в тексте запроса), строка, приведённая к нижнему (верхнему) регистру, – с литералом, где есть
// буква другого регистра (сравнение и поиск подстроки), тип значения – со строкой.

// extConstMax – пунктов о постоянных условиях на отчёт.
const extConstMax = 10

// ExtConstNote – пояснение раздела отчёта.
const ExtConstNote = "Сравнение в строках правки, результат которого не зависит от данных: операнд сравнивается сам с " +
	"собой (в коде или в тексте запроса), строка после НРег (ВРег) – с литералом, где есть буква другого регистра, " +
	"ТипЗнч – со строкой. Ветка под таким условием исполняется всегда или никогда – скорее опечатка в правке."

var (
	extStopWords = map[string]bool{"и": true, "или": true, "не": true, "тогда": true, "если": true, "иначеесли": true,
		"пока": true, "цикл": true, "возврат": true, "по": true, "из": true, "and": true, "or": true, "not": true,
		"then": true, "if": true, "elsif": true, "while": true, "do": true, "return": true, "to": true, "in": true}
	extConstWords = map[string]bool{"неопределено": true, "undefined": true, "истина": true, "true": true,
		"ложь": true, "false": true, "null": true}
	extLowerFn  = map[string]bool{"нрег": true, "lower": true}
	extUpperFn  = map[string]bool{"врег": true, "upper": true}
	extTypeFn   = map[string]bool{"типзнч": true, "typeof": true}
	extSearchFn = map[string]bool{"стрнайти": true, "strfind": true, "найти": true, "find": true,
		"стрначинаетсяс": true, "strstartswith": true, "стрзаканчиваетсяна": true, "strendswith": true,
		"стрчисловхождений": true, "stroccurrencecount": true, "стрзаменить": true, "strreplace": true}
	// присваивание: до «=» в начале оператора – только левая часть (и «Для» цикла)
	extAssignRe = pyre.MustCompile(`^\s*(?:(?:Для|For)\s+)?[\w.\[\]"]+\s*$`, pyre.I)
	// сравнение в тексте запроса: поле (параметр) с точкой с обеих сторон
	extQuerySelfRe = pyre.MustCompile(`(?<![\w.&])(&?\w+(?:\.\w+)+)\s*(=|<>)\s*(&?\w+(?:\.\w+)+)(?![\w.(])`, 0)
)

// extMasked – строки процедуры: код без комментария, где строковый литерал – «"N"» (N – номер в lits); куски текста
// литералов по строкам (многострочный текст запроса).
type extMasked struct {
	code, strs []string
	lits       []string
}

func extMask(text string) extMasked {
	var m extMasked
	in := false
	var lit strings.Builder
	for _, l := range strings.Split(text, "\n") {
		rs := []rune(l)
		var code, str strings.Builder
		i := 0
		if in { // продолжение литерала – после «|»; иначе литерал не закрыт
			for i < len(rs) && py.IsSpace(rs[i]) {
				i++
			}
			if i < len(rs) && rs[i] == '|' {
				i++
				lit.WriteByte('\n')
			} else {
				in = false
			}
		}
		for ; i < len(rs); i++ {
			r := rs[i]
			switch {
			case in && r == '"' && i+1 < len(rs) && rs[i+1] == '"':
				lit.WriteRune('"')
				str.WriteRune('"')
				i++
			case in && r == '"':
				in = false
				m.lits[len(m.lits)-1] = lit.String()
			case in:
				lit.WriteRune(r)
				str.WriteRune(r)
			case r == '"':
				in = true
				lit.Reset()
				m.lits = append(m.lits, "")
				code.WriteString(`"` + strconv.Itoa(len(m.lits)-1) + `"`)
			case r == '/' && i+1 < len(rs) && rs[i+1] == '/':
				i = len(rs)
			default:
				code.WriteRune(r)
			}
		}
		if in {
			m.lits[len(m.lits)-1] = lit.String()
		}
		m.code = append(m.code, code.String())
		m.strs = append(m.strs, str.String())
	}
	return m
}

// extOperand – операнд сравнения от позиции from влево (dir=-1) или вправо (+1): до разделителя на глубине скобок 0
// (запятая, точка с запятой, другое сравнение, «?», незакрытая скобка, И, ИЛИ, Тогда ...).
func extOperand(rs []rune, from, dir int) string {
	depth, i := 0, from
	for ; i >= 0 && i < len(rs); i += dir {
		r := rs[i]
		open, close := r == '(' || r == '[', r == ')' || r == ']'
		if dir < 0 {
			open, close = close, open
		}
		switch {
		case open:
			depth++
			continue
		case close:
			if depth == 0 {
				return extTrim(rs, from, i, dir)
			}
			depth--
			continue
		}
		if depth > 0 {
			continue
		}
		if strings.ContainsRune(",;=<>?", r) {
			return extTrim(rs, from, i, dir)
		}
		if py.IsWord(r) && (i-dir < 0 || i-dir >= len(rs) || !py.IsWord(rs[i-dir])) { // начало слова по ходу обхода
			j := i
			for j+dir >= 0 && j+dir < len(rs) && py.IsWord(rs[j+dir]) {
				j += dir
			}
			a, b := min(i, j), max(i, j)
			if (a == 0 || rs[a-1] != '.') && (b+1 >= len(rs) || rs[b+1] != '.') && extStopWords[py.Lower(string(rs[a:b+1]))] {
				return extTrim(rs, from, i, dir)
			}
			i = j
		}
	}
	return extTrim(rs, from, i, dir)
}

func extTrim(rs []rune, from, to, dir int) string {
	a, b := from, to-dir
	if dir < 0 {
		a, b = to+1, from
	}
	if a > b {
		return ""
	}
	return py.Strip(string(rs[a : b+1]))
}

// extNorm – операнд без пробелов, в нижнем регистре.
func extNorm(s string) string {
	return py.Lower(strings.Join(strings.Fields(s), ""))
}

// extCall – операнд целиком – вызов fn(арг): имя в нижнем регистре и аргумент; иначе ok=false.
func extCall(s string) (fn, arg string, ok bool) {
	i := strings.IndexByte(s, '(')
	if i <= 0 || !strings.HasSuffix(s, ")") {
		return "", "", false
	}
	depth := 0
	for k, r := range s[i:] {
		if r == '(' {
			depth++
		} else if r == ')' {
			depth--
			if depth == 0 && i+k != len(s)-1 {
				return "", "", false // скобка закрылась раньше конца: «Ф(а) + Г(б)»
			}
		}
	}
	return py.Lower(py.Strip(s[:i])), s[i+1 : len(s)-1], true
}

// extLit – операнд – строковый литерал «"N"»: его текст.
func extLit(s string, lits []string) (string, bool) {
	if len(s) < 3 || s[0] != '"' || s[len(s)-1] != '"' {
		return "", false
	}
	n, err := strconv.Atoi(s[1 : len(s)-1])
	if err != nil || n < 0 || n >= len(lits) {
		return "", false
	}
	return lits[n], true
}

// extUnmask – код с текстом литералов на месте «"N"»: в пункте отчёта – как в правке (был «НРег(Х) = "27"» вместо
// «НРег(Х) = "ДСК"»); перенос строки литерала – пробелом.
func extUnmask(code string, lits []string) string {
	parts := strings.Split(code, `"`) // кавычки маскированного кода – только у «"N"»
	for i := 1; i < len(parts); i += 2 {
		if n, err := strconv.Atoi(parts[i]); err == nil && n >= 0 && n < len(lits) {
			parts[i] = strings.ReplaceAll(strings.ReplaceAll(lits[n], `"`, `""`), "\n", " ")
		}
	}
	return strings.Join(parts, `"`)
}

// extCaseMiss – строка после fn (НРег / ВРег) не может содержать литерал: в нём есть буква другого регистра.
func extCaseMiss(fn, lit string) bool {
	for _, r := range lit {
		if extLowerFn[fn] && unicode.IsUpper(r) || extUpperFn[fn] && unicode.IsLower(r) {
			return true
		}
	}
	return false
}

// extInner – текст после открывающей скобки вызова до парной закрывающей (нет её – до конца строки).
func extInner(s string) string {
	depth := 0
	for i, r := range s {
		switch r {
		case '(', '[':
			depth++
		case ')', ']':
			if depth == 0 {
				return s[:i]
			}
			depth--
		}
	}
	return s
}

// extArgs – аргументы вызова через запятую на глубине 0.
func extArgs(s string) []string {
	var out []string
	depth, from := 0, 0
	for i, r := range s {
		switch r {
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, py.Strip(s[from:i]))
				from = i + 1
			}
		}
	}
	return append(out, py.Strip(s[from:]))
}

// extConstLine – постоянные сравнения строки кода (без комментария, литералы – «"N"»): почему.
func extConstLine(code string, lits []string) []string {
	var out []string
	rs := []rune(code)
	stmt := 0 // начало оператора: после «;»
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if r == ';' {
			stmt = i + 1
			continue
		}
		op := ""
		switch {
		case r == '<' && i+1 < len(rs) && rs[i+1] == '>':
			op = "<>"
		case r == '=' && (i == 0 || rs[i-1] != '<' && rs[i-1] != '>') && (i+1 >= len(rs) || rs[i+1] != '>'):
			op = "="
			if extAssignRe.Search(string(rs[stmt:i])) != nil {
				continue // присваивание
			}
		default:
			continue
		}
		left := extOperand(rs, i-1, -1)
		right := extOperand(rs, i+len([]rune(op)), 1)
		i += len([]rune(op)) - 1
		res := "ложь"
		if op == "<>" {
			res = "истина"
		}
		l, rn := extNorm(left), extNorm(right)
		if l != "" && l == rn && !strings.ContainsAny(l, "(\"") && !extConstWords[l] &&
			strings.IndexFunc(l, unicode.IsLetter) >= 0 {
			out = append(out, left+" "+op+" "+right+" – операнд сравнивается сам с собой: всегда "+
				map[string]string{"=": "истина", "<>": "ложь"}[op])
			continue
		}
		for _, pair := range [][2]string{{left, right}, {right, left}} {
			fn, _, ok := extCall(pair[0])
			lit, isLit := extLit(pair[1], lits)
			if !ok || !isLit {
				continue
			}
			if extCaseMiss(fn, lit) {
				out = append(out, extUnmask(left+" "+op+" "+right, lits)+" – строка после "+
					pair[0][:strings.IndexByte(pair[0], '(')]+" не бывает равна «"+lit+"»: всегда "+res)
				break
			}
			if extTypeFn[fn] {
				out = append(out, extUnmask(left+" "+op+" "+right, lits)+
					" – тип значения сравнивается со строкой: всегда "+res)
				break
			}
		}
	}
	for _, m := range pyre.Cached(`(?<![\w.])(\w+)\s*\(`, 0).FindIter(code) { // поиск подстроки
		name := m.Group(1)
		if !extSearchFn[py.Lower(name)] {
			continue
		}
		args := extArgs(extInner(code[m.End(0):]))
		if len(args) < 2 {
			continue
		}
		fn, _, ok := extCall(args[0])
		lit, isLit := extLit(args[1], lits)
		if ok && isLit && extCaseMiss(fn, lit) {
			out = append(out, extUnmask(name+"("+args[0]+", "+args[1], lits)+" ...) – в строке после "+
				args[0][:strings.IndexByte(args[0], '(')]+" не бывает «"+lit+"»: подстрока не найдётся")
		}
	}
	return out
}

// extConstQuery – сравнение поля с самим собой в куске текста запроса.
func extConstQuery(s string) []string {
	var out []string
	for _, m := range extQuerySelfRe.FindIter(s) {
		if py.Lower(m.Group(1)) == py.Lower(m.Group(3)) {
			out = append(out, "запрос: "+m.Group(0)+" – поле сравнивается само с собой: всегда "+
				map[string]string{"=": "истина", "<>": "ложь"}[m.Group(2)])
		}
	}
	return out
}

// extConst – постоянные сравнения в строках правки (строки процедуры после правки, которых не было в ней до правки):
// [«Модуль.Процедура: почему»].
func (ix *impIx) extConst() []any {
	out := []any{}
	for path, ns := range ix.edited.All() {
		if !strings.HasSuffix(path, ".bsl") {
			continue
		}
		for _, n := range ns {
			var before, after *impProc
			for _, p := range ix.procs(path, "before") {
				if py.Lower(p.Name) == py.Lower(n) {
					before = p
				}
			}
			for _, p := range ix.procs(path, "after") {
				if py.Lower(p.Name) == py.Lower(n) {
					after = p
				}
			}
			if after == nil {
				continue
			}
			was := map[string]int{}
			if before != nil {
				for _, l := range before.Lines() {
					was[py.Strip(l)]++
				}
			}
			m := extMask(after.Text)
			for k, l := range strings.Split(after.Text, "\n") {
				if was[py.Strip(l)] > 0 {
					was[py.Strip(l)]--
					continue
				}
				for _, why := range append(extConstLine(m.code[k], m.lits), extConstQuery(m.strs[k])...) {
					if len(out) < extConstMax {
						out = append(out, ImpShort(path, nil)+"."+after.Name+": "+why)
					}
				}
			}
		}
	}
	return out
}
