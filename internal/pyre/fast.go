// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт CPython 3.13 Modules/_sre/sre_lib.h (SRE(search)) – быстрый путь поиска на regexp stdlib (RE2).
//
// RE2 здесь – отбор позиций: дерево разбора переводится в синтаксис regexp (каждый символьный элемент – явным
// набором символов по таблицам и регистру Python), и RE2 линейно находит первую позицию, с которой есть
// совпадение; само совпадение с неё (конец, группы, lastindex) снимает движок sre – результат тот же, что у
// SRE(search). Перевод только точный (тот же язык): просмотра, обратных ссылок, атомарных групп, захватнических
// повторов, \b Unicode, $ не в конце и повторов больше 1000 в RE2 нет – такие шаблоны идут движком sre. Конец
// совпадения берётся у RE2 только у шаблона без групп и без повторов с пустым телом: leftmost-first regexp
// совпадает с выбором бэктрекинга.
//
// Когда RE2 не нужен (по замерам, bench_layer_test.go): у SRE(search) есть известный префикс или литерал после
// утверждений (strings.Index), шаблон начинается с якоря (^, \A, (?m)^), первый символ отсекает большую часть
// позиций (preferSRE, first.go) или совпадение есть почти с каждой позиции (lexer) – там попытка sre с позиции
// дешевле вызова RE2.
package pyre

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
	"unsafe"
)

// noFast – только движок sre (тесты сверяют оба пути).
var noFast bool

type fastRe struct {
	re       *regexp.Regexp
	simple   bool // конец – у RE2 (без групп, без пустых тел повторов, без $-хвоста)
	ctxFree  bool // нет ^, \b, \B: поиск с pos – по s[pos:end] без символа перед pos
	boundary bool // \b или \B: на пустой строке – движком sre (у sre там они не совпадают никогда)
	src      string
	preOnce  sync.Once
	pre      *regexp.Regexp // (?s:.)(?:...) – поиск с pos, когда нужен символ перед pos
}

type fastTr struct {
	b        strings.Builder
	ok       bool
	nullRep  bool
	dollar   bool
	ctx      bool
	boundary bool
}

// newFast – перевод шаблона для RE2; nil – не выразим или RE2 здесь не быстрее движка sre.
func newFast(p *subPattern, r *Regexp) *fastRe {
	pc := 1 + int(r.code[1])
	for r.code[pc] == opMARK {
		pc += 2
	}
	if r.code[2]&1 != 0 || r.lead != "" || r.lineStart ||
		r.code[pc] == opAT && (r.code[pc+1] == atBEGINNING || r.code[pc+1] == atBEGINNING_STRING) {
		return nil
	}
	t := &fastTr{ok: true}
	t.seq(p.data, p.state.flags, true)
	if !t.ok {
		return nil
	}
	first := r.first
	if first == nil {
		first = r.infoSet
	}
	if preferSRE(r.code, first) || lexer(r) {
		return nil
	}
	src := t.b.String()
	re, err := regexp.Compile(src)
	if err != nil {
		return nil
	}
	return &fastRe{re: re, src: src, simple: r.groups == 0 && !t.nullRep && !t.dollar,
		ctxFree: !t.ctx, boundary: t.boundary}
}

// lexer – совпадение есть почти с каждой позиции (лексер, \w+, [^x]): RE2 тут нечего пропускать, а попытка sre
// с позиции дешевле вызова RE2. Проба – символ из typical и за ним \x01 (не буква и не пробел, чтобы $ не помог).
func lexer(r *Regexp) bool {
	st := &state{}
	n, all := 0, 0
	for _, c := range typical {
		s := string(c) + "\x01"
		st.init(r, s, 0, len(s))
		if st.match(0, true) != 0 && st.ptr > 0 {
			n++
		}
		all++
	}
	return 2*n > all
}

func (t *fastTr) seq(data []node, flags int, final bool) {
	for i, n := range data {
		if !t.ok {
			return
		}
		t.node(n, flags, final && i == len(data)-1)
	}
}

func (t *fastTr) repeat(body *subPattern, lo, hi uint32, lazy bool, flags int) {
	if lo > 1000 || hi != maxRepeat && hi > 1000 {
		t.ok = false // в RE2 повтор не больше 1000
		return
	}
	if body.getwidth()[0] == 0 {
		t.nullRep = true
	}
	t.b.WriteString("(?:")
	t.seq(body.data, flags, false)
	t.b.WriteByte(')')
	switch {
	case lo == 0 && hi == maxRepeat:
		t.b.WriteByte('*')
	case lo == 1 && hi == maxRepeat:
		t.b.WriteByte('+')
	case lo == 0 && hi == 1:
		t.b.WriteByte('?')
	case hi == maxRepeat:
		fmt.Fprintf(&t.b, "{%d,}", lo)
	case lo == hi:
		fmt.Fprintf(&t.b, "{%d}", lo)
	default:
		fmt.Fprintf(&t.b, "{%d,%d}", lo, hi)
	}
	if lazy {
		t.b.WriteByte('?')
	}
}

func (t *fastTr) node(n node, flags int, final bool) {
	switch n.op {
	case opLITERAL, opNOT_LITERAL, opANY, opIN:
		c := &compiler{}
		if err := c.compile([]node{n}, flags); err != nil {
			t.ok = false
			return
		}
		t.b.WriteString(classSrc(setOfCode(c.code)))
	case opBRANCH:
		t.b.WriteString("(?:")
		for i, br := range n.branches {
			if i > 0 {
				t.b.WriteByte('|')
			}
			t.seq(br.data, flags, final)
		}
		t.b.WriteByte(')')
	case opSUBPATTERN:
		t.b.WriteString("(?:")
		t.seq(n.p.data, combineFlags(flags, n.add, n.del), final)
		t.b.WriteByte(')')
	case opMAX_REPEAT, opMIN_REPEAT:
		t.repeat(n.p, n.lo, n.hi, n.op == opMIN_REPEAT, flags)
	case opAT:
		at := n.arg
		if flags&fMULTILINE != 0 {
			switch at {
			case atBEGINNING:
				at = atBEGINNING_LINE
			case atEND:
				at = atEND_LINE
			}
		}
		if flags&fUNICODE != 0 {
			switch at {
			case atBOUNDARY:
				at = atUNI_BOUNDARY
			case atNON_BOUNDARY:
				at = atUNI_NON_BOUNDARY
			}
		}
		switch at {
		case atBEGINNING, atBEGINNING_STRING:
			t.b.WriteString(`\A`)
			t.ctx = true
		case atBEGINNING_LINE:
			t.b.WriteString(`(?m:^)`)
			t.ctx = true
		case atEND_LINE:
			t.b.WriteString(`(?m:$)`)
		case atEND_STRING:
			t.b.WriteString(`\z`)
		case atEND:
			// $ без MULTILINE: конец или перед последним \n – в RE2 так только в конце шаблона
			if final {
				t.b.WriteString(`(?:\n?\z)`)
				t.dollar = true
			} else {
				t.ok = false
			}
		case atBOUNDARY:
			t.b.WriteString(`\b`)
			t.ctx, t.boundary = true, true
		case atNON_BOUNDARY:
			t.b.WriteString(`\B`)
			t.ctx, t.boundary = true, true
		default: // \b \B Unicode
			t.ok = false
		}
	default:
		t.ok = false
	}
}

// ---------- наборы символов ----------

// caseDomain – символы, у которых sre_lower или sre_upper не тождественны (и буквы ASCII): только на них
// сравнение без учёта регистра отличается от простого членства в наборе.
var caseDomain = sync.OnceValue(func() []rune {
	var out []rune
	add := func(t []caseRun) {
		for _, r := range t {
			for c := r.lo; c <= r.hi; c += rune(r.step) {
				out = append(out, c)
			}
		}
	}
	add(lowerRuns)
	add(upperRuns)
	for c := 'A'; c <= 'z'; c++ {
		out = append(out, c)
	}
	// и образы: символ, в который отображается другой (lower(c) или upper(c))
	n := len(out)
	for _, c := range out[:n] {
		out = append(out, lowerU(c), upperU(c))
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return slicesCompact(out)
})

func slicesCompact(s []rune) []rune {
	if len(s) == 0 {
		return s
	}
	j := 0
	for i := 1; i < len(s); i++ {
		if s[i] != s[j] {
			j++
			s[j] = s[i]
		}
	}
	return s[:j+1]
}

// matchOne – один символьный элемент кода (как в SRE(match)).
func matchOne(code []uint32, c rune) bool {
	switch code[0] {
	case opLITERAL:
		return uint32(c) == code[1]
	case opNOT_LITERAL:
		return uint32(c) != code[1]
	case opANY:
		return c != '\n'
	case opANY_ALL:
		return true
	case opIN:
		return charset(code, 2, c)
	case opIN_IGNORE:
		return charset(code, 2, lowerA(c))
	case opIN_UNI_IGNORE:
		return charset(code, 2, lowerU(c))
	case opLITERAL_IGNORE:
		return uint32(lowerA(c)) == code[1]
	case opLITERAL_UNI_IGNORE:
		return uint32(lowerU(c)) == code[1]
	case opNOT_LITERAL_IGNORE:
		return uint32(lowerA(c)) != code[1]
	case opNOT_LITERAL_UNI_IGNORE:
		return uint32(lowerU(c)) != code[1]
	}
	panic(fmt.Sprintf("pyre: matchOne %d", code[0]))
}

// setOfCode – множество символов одного символьного элемента: членство без регистра (диапазонами) вне caseDomain
// и прямая проверка matchOne на caseDomain. Набор (IN) и элементы без регистра – из памяти процесса по коду элемента:
// шаблоны, которые собираются по имени (impact: присваивания и вызовы переменной), компилируются на каждое имя, а
// классы у них те же ([\w.], \s без регистра), и перебор caseDomain – 80% цены компиляции. Набор не меняют.
func setOfCode(code []uint32) []rng {
	var n int
	switch code[0] {
	case opIN, opIN_IGNORE, opIN_UNI_IGNORE:
		n = 1 + int(code[1])
	case opLITERAL_IGNORE, opLITERAL_UNI_IGNORE, opNOT_LITERAL_IGNORE, opNOT_LITERAL_UNI_IGNORE:
		n = 2
	default:
		return setOfCode1(code)
	}
	k := unsafe.String((*byte)(unsafe.Pointer(&code[0])), 4*n)
	if v, ok := setMemo.Load(k); ok {
		return v.([]rng)
	}
	s := setOfCode1(code)
	v, _ := setMemo.LoadOrStore(strings.Clone(k), s)
	return v.([]rng)
}

// setMemo – setOfCode: код элемента (байты слов) → набор.
var setMemo sync.Map

func setOfCode1(code []uint32) []rng {
	var raw []rng
	switch code[0] {
	case opLITERAL, opLITERAL_IGNORE, opLITERAL_UNI_IGNORE:
		raw = []rng{{rune(code[1]), rune(code[1])}}
	case opNOT_LITERAL, opNOT_LITERAL_IGNORE, opNOT_LITERAL_UNI_IGNORE:
		raw = complement([]rng{{rune(code[1]), rune(code[1])}})
	case opANY:
		raw = complement([]rng{{'\n', '\n'}})
	case opANY_ALL:
		raw = []rng{{0, utf8.MaxRune}}
	case opIN, opIN_IGNORE, opIN_UNI_IGNORE:
		raw = charsetRanges(code, 2)
	default:
		panic(fmt.Sprintf("pyre: setOfCode %d", code[0]))
	}
	switch code[0] {
	case opLITERAL, opNOT_LITERAL, opANY, opANY_ALL, opIN:
		return raw
	}
	dom := caseDomain()
	var add []rng
	for _, c := range dom {
		if matchOne(code, c) {
			add = append(add, rng{c, c})
		}
	}
	return union(subtractPoints(raw, dom), add)
}

// charsetRanges – набор SRE(charset) с позиции i диапазонами (без учёта регистра).
func charsetRanges(code []uint32, i int) []rng {
	var items []rng
	neg := false
	for {
		op := code[i]
		i++
		switch op {
		case opFAILURE:
			s := union(items, nil)
			if neg {
				return complement(s)
			}
			return s
		case opLITERAL:
			items = append(items, rng{rune(code[i]), rune(code[i])})
			i++
		case opCATEGORY:
			items = append(items, categoryRanges(code[i])...)
			i++
		case opCHARSET:
			items = append(items, bitsRanges(code[i:i+8], 0, 256)...)
			i += 8
		case opRANGE, opRANGE_UNI_IGNORE:
			items = append(items, rng{rune(code[i]), rune(code[i+1])})
			i += 2
		case opNEGATE:
			neg = !neg
		case opBIGCHARSET:
			count := int(code[i])
			i++
			idx := code[i : i+64]
			blocks := code[i+64 : i+64+count*8]
			for hi := 0; hi < 256; hi++ {
				blk := int(idx[hi/4] >> (8 * (hi % 4)) & 0xff)
				items = append(items, bitsRanges(blocks[blk*8:blk*8+8], rune(hi<<8), 256)...)
			}
			i += 64 + count*8
		default:
			panic(fmt.Sprintf("pyre: charsetRanges %d", op))
		}
	}
}

func bitsRanges(words []uint32, base rune, n int) []rng {
	var out []rng
	for b := 0; b < n; b++ {
		if words[b/32]&(1<<(b%32)) != 0 {
			c := base + rune(b)
			if k := len(out); k > 0 && out[k-1].hi == c-1 {
				out[k-1].hi = c
			} else {
				out = append(out, rng{c, c})
			}
		}
	}
	return out
}

var (
	asciiDigitR = []rng{{'0', '9'}}
	asciiSpaceR = []rng{{'\t', '\r'}, {' ', ' '}}
	asciiWordR  = []rng{{'0', '9'}, {'A', 'Z'}, {'_', '_'}, {'a', 'z'}}
	uniLineR    = []rng{{'\n', '\r'}, {0x1c, 0x1e}, {0x85, 0x85}, {0x2028, 0x2029}}
)

func categoryRanges(c uint32) []rng {
	switch c {
	case chDIGIT:
		return asciiDigitR
	case chNOT_DIGIT:
		return complement(asciiDigitR)
	case chSPACE:
		return asciiSpaceR
	case chNOT_SPACE:
		return complement(asciiSpaceR)
	case chWORD, chLOC_WORD:
		return asciiWordR
	case chNOT_WORD, chLOC_NOT_WORD:
		return complement(asciiWordR)
	case chLINEBREAK:
		return []rng{{'\n', '\n'}}
	case chNOT_LINEBREAK:
		return complement([]rng{{'\n', '\n'}})
	case chUNI_DIGIT:
		return uniDigit
	case chUNI_NOT_DIGIT:
		return complement(uniDigit)
	case chUNI_SPACE:
		return uniSpace
	case chUNI_NOT_SPACE:
		return complement(uniSpace)
	case chUNI_WORD:
		return uniWord
	case chUNI_NOT_WORD:
		return complement(uniWord)
	case chUNI_LINEBREAK:
		return uniLineR
	case chUNI_NOT_LINEBREAK:
		return complement(uniLineR)
	}
	panic(fmt.Sprintf("pyre: category %d", c))
}

// union – объединение (и нормализация) диапазонов.
func union(a, b []rng) []rng {
	all := make([]rng, 0, len(a)+len(b))
	all = append(append(all, a...), b...)
	sort.Slice(all, func(i, j int) bool { return all[i].lo < all[j].lo })
	var out []rng
	for _, r := range all {
		if k := len(out); k > 0 && r.lo <= out[k-1].hi+1 {
			if r.hi > out[k-1].hi {
				out[k-1].hi = r.hi
			}
			continue
		}
		out = append(out, r)
	}
	return out
}

func complement(a []rng) []rng {
	a = union(a, nil)
	var out []rng
	next := rune(0)
	for _, r := range a {
		if r.lo > next {
			out = append(out, rng{next, r.lo - 1})
		}
		next = r.hi + 1
	}
	if next <= utf8.MaxRune {
		out = append(out, rng{next, utf8.MaxRune})
	}
	return out
}

// subtractPoints – a без символов pts (pts отсортированы).
func subtractPoints(a []rng, pts []rune) []rng {
	var out []rng
	j := 0
	for _, r := range a {
		lo := r.lo
		for j < len(pts) && pts[j] < lo {
			j++
		}
		k := j
		for k < len(pts) && pts[k] <= r.hi {
			if pts[k] > lo {
				out = append(out, rng{lo, pts[k] - 1})
			}
			lo = pts[k] + 1
			k++
		}
		if lo <= r.hi {
			out = append(out, rng{lo, r.hi})
		}
	}
	return out
}

// classSrc – набор в синтаксисе regexp.
func classSrc(s []rng) string {
	if len(s) == 0 {
		return `[^\x00-\x{10FFFF}]`
	}
	if len(s) == 1 && s[0].lo == s[0].hi {
		return fmt.Sprintf(`\x{%x}`, s[0].lo)
	}
	var b strings.Builder
	b.WriteByte('[')
	for _, r := range s {
		if r.lo == r.hi {
			fmt.Fprintf(&b, `\x{%x}`, r.lo)
		} else {
			fmt.Fprintf(&b, `\x{%x}-\x{%x}`, r.lo, r.hi)
		}
	}
	b.WriteByte(']')
	return b.String()
}

// ---------- поиск ----------

// locate – первая позиция q >= p (до end), с которой есть совпадение; конец – у RE2 (верен при simple).
func (f *fastRe) locate(s string, p, end int) (int, int) {
	if p == 0 || f.ctxFree {
		loc := f.re.FindStringIndex(s[p:end])
		if loc == nil {
			return -1, -1
		}
		return p + loc[0], p + loc[1]
	}
	f.preOnce.Do(func() { f.pre = regexp.MustCompile(`(?s:.)(?:` + f.src + `)`) })
	_, w := utf8.DecodeLastRuneInString(s[:p])
	loc := f.pre.FindStringIndex(s[p-w : end])
	if loc == nil {
		return -1, -1
	}
	x := p - w + loc[0]
	_, w2 := utf8.DecodeRuneInString(s[x:])
	return x + w2, p - w + loc[1]
}

// search – SRE(search) с st.start: на позиции после пустого совпадения (must_advance) – движком sre, дальше –
// позиции RE2 и совпадение с них движком sre.
func (f *fastRe) search(st *state) (ok, done bool) {
	p, end := st.start, st.end
	if p > end {
		return false, true
	}
	if f.boundary && end == 0 {
		return false, false
	}
	if st.mustAdvance {
		st.ptr = p
		if st.match(0, true) != 0 {
			return true, true
		}
		st.mustAdvance = false
		if p >= end {
			return false, true
		}
		_, w := st.char(p)
		p += w
		st.lastmark, st.lastindex = -1, -1
	}
	for {
		q, e := f.locate(st.s, p, end)
		if q < 0 {
			return false, true
		}
		if f.simple {
			st.start, st.ptr = q, e
			return true, true
		}
		st.start, st.ptr = q, q
		if st.match(0, true) != 0 {
			return true, true
		}
		st.lastmark, st.lastindex = -1, -1
		if q >= end {
			return false, true
		}
		_, w := st.char(q)
		p = q + w
	}
}

// matchString – есть ли совпадение (bool(search)) – одним RE2.
func (f *fastRe) matchString(st *state) (ok, done bool) {
	if f.boundary && st.end == 0 {
		return f.search(st)
	}
	return f.re.MatchString(st.s[:st.end]), true
}

func (f *fastRe) match(st *state) (ok, done bool) { return false, false }
