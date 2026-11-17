// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт CPython 3.13 Modules/_sre/sre_lib.h и sre.c (state_init, state_reset, pattern_new_match): исполнитель кода
// sre с возвратами – те же операции, тот же порядок попыток, то же сохранение и откат групп (LASTMARK, MARK_PUSH),
// та же защита от пустых итераций. Рекурсии нет: контексты – явный стек, как DATA_STACK у sre (глубина возвратов не
// ограничена стеком Go).
//
// Отличие от C – только представление строки: указатель – байтовое смещение в UTF-8, шаг – символ (руна). Счётчики
// повторов и ширина просмотра назад – в символах, как в Python; проверки «осталось меньше N символов» – по байтам
// (байтов не меньше символов), это лишь ранний отказ, результат тот же.
package pyre

import (
	"strings"
	"unicode/utf8"
)

// state – SRE_STATE.
type state struct {
	re          *Regexp
	s           string
	start, end  int // байты
	pos, endpos int
	ptr         int
	mark        []int // -1 – NULL
	lastmark    int
	lastindex   int
	repeat      *repeatCtx
	matchAll    bool
	mustAdvance bool

	data []int   // DATA_STACK: сохранённые метки и last_ptr
	ctxs []*mctx // стек контекстов (переиспользуется)
	nctx int     // глубина стека
	reps []*repeatCtx
}

type repeatCtx struct {
	count   int
	pattern int // индекс слова <skip> после REPEAT; -1 – у POSSESSIVE_REPEAT
	lastPtr int // -1 – NULL
	prev    *repeatCtx
}

// mctx – SRE(match_context).
type mctx struct {
	count     int
	chr       rune
	rep       *repeatCtx
	lastmark  int
	lastindex int
	pattern   int
	ptr       int
	toplevel  bool
	jump      int
}

const (
	jumpNone = iota
	jumpMaxUntil1
	jumpMaxUntil2
	jumpMaxUntil3
	jumpMinUntil1
	jumpMinUntil2
	jumpMinUntil3
	jumpRepeat
	jumpRepeatOne1
	jumpRepeatOne2
	jumpMinRepeatOne
	jumpBranch
	jumpAssert
	jumpAssertNot
	jumpPossRepeat1
	jumpPossRepeat2
	jumpAtomicGroup
)

func (st *state) init(re *Regexp, s string, pos, endpos int) {
	st.re = re
	st.s = s
	n := 2 * re.groups
	if cap(st.mark) < n {
		st.mark = make([]int, n)
	}
	st.mark = st.mark[:n]
	for i := range st.mark {
		st.mark[i] = -1
	}
	st.lastmark, st.lastindex = -1, -1
	st.repeat = nil
	st.matchAll, st.mustAdvance = false, false
	st.data = st.data[:0]
	st.nctx = 0
	pos = clampPos(s, pos)
	endpos = clampPos(s, endpos)
	st.start, st.end = pos, endpos
	st.pos, st.endpos = pos, endpos
	st.ptr = pos
}

// clampPos – граница state_init: в [0, len], смещение внутри символа – к началу следующего символа.
func clampPos(s string, p int) int {
	if p < 0 {
		return 0
	}
	if p >= len(s) {
		return len(s)
	}
	for p < len(s) && !utf8.RuneStart(s[p]) {
		p++
	}
	return p
}

func (st *state) reset() {
	st.lastmark, st.lastindex = -1, -1
	st.repeat = nil
	st.data = st.data[:0]
}

func (st *state) pushCtx() *mctx {
	if st.nctx == len(st.ctxs) {
		st.ctxs = append(st.ctxs, &mctx{})
	}
	c := st.ctxs[st.nctx]
	st.nctx++
	*c = mctx{}
	return c
}

func (st *state) newRepeat() *repeatCtx {
	if n := len(st.reps); n > 0 {
		r := st.reps[n-1]
		st.reps = st.reps[:n-1]
		return r
	}
	return &repeatCtx{}
}

func (st *state) freeRepeat(r *repeatCtx) { st.reps = append(st.reps, r) }

func (st *state) markPush(lastmark int) {
	if lastmark >= 0 {
		st.data = append(st.data, st.mark[:lastmark+1]...)
	}
}

func (st *state) markPop(lastmark int) {
	if lastmark >= 0 {
		n := len(st.data) - (lastmark + 1)
		copy(st.mark, st.data[n:])
		st.data = st.data[:n]
	}
}

func (st *state) markPopKeep(lastmark int) {
	if lastmark >= 0 {
		copy(st.mark, st.data[len(st.data)-(lastmark+1):])
	}
}

func (st *state) markPopDiscard(lastmark int) {
	if lastmark >= 0 {
		st.data = st.data[:len(st.data)-(lastmark+1)]
	}
}

// ---------- символы ----------

func (st *state) char(p int) (rune, int) {
	if c := st.s[p]; c < utf8.RuneSelf {
		return rune(c), 1
	}
	return st.charSlow(p)
}

// charSlow – символ не ASCII с p: двухбайтовый – сразу, прочие и неверный UTF-8 – как utf8.DecodeRuneInString.
func (st *state) charSlow(p int) (rune, int) {
	s := st.s
	if c := s[p]; c >= 0xc2 && c <= 0xdf && p+1 < len(s) && s[p+1]&0xc0 == 0x80 {
		return rune(c&0x1f)<<6 | rune(s[p+1]&0x3f), 2
	}
	return utf8.DecodeRuneInString(s[p:])
}

// runeCount – utf8.RuneCountInString, двухбайтовые символы (кириллица) – без декодирования.
func runeCount(s string) int {
	n := 0
	for i := 0; i < len(s); n++ {
		switch c := s[i]; {
		case c < utf8.RuneSelf:
			i++
		case c >= 0xc2 && c <= 0xdf && i+1 < len(s) && s[i+1]&0xc0 == 0x80:
			i += 2
		default:
			_, w := utf8.DecodeRuneInString(s[i:])
			i += w
		}
	}
	return n
}

func (st *state) prev(p int) int {
	if st.s[p-1] < utf8.RuneSelf {
		return p - 1
	}
	_, n := st.lastSlow(p)
	return p - n
}

func (st *state) prevChar(p int) rune {
	if c := st.s[p-1]; c < utf8.RuneSelf {
		return rune(c)
	}
	r, _ := st.lastSlow(p)
	return r
}

// lastSlow – символ не ASCII перед p: двухбайтовый – сразу, прочие – как utf8.DecodeLastRuneInString.
func (st *state) lastSlow(p int) (rune, int) {
	s := st.s
	if c := s[p-1]; p >= 2 && c&0xc0 == 0x80 {
		if b := s[p-2]; b >= 0xc2 && b <= 0xdf {
			return rune(b&0x1f)<<6 | rune(c&0x3f), 2
		}
	}
	return utf8.DecodeLastRuneInString(s[:p])
}

// at – SRE(at).
func (st *state) at(ptr int, code uint32) bool {
	s, end := st.s, st.end
	switch code {
	case atBEGINNING, atBEGINNING_STRING:
		return ptr == 0
	case atBEGINNING_LINE:
		return ptr == 0 || s[ptr-1] == '\n'
	case atEND:
		return end-ptr == 1 && s[ptr] == '\n' || ptr == end
	case atEND_LINE:
		return ptr == end || ptr < len(s) && s[ptr] == '\n'
	case atEND_STRING:
		return ptr == end
	case atUNI_BOUNDARY, atUNI_NON_BOUNDARY:
		if end == 0 {
			return false
		}
		that := ptr > 0 && isWord(st.prevChar(ptr))
		this := false
		if ptr < end {
			c, _ := st.char(ptr)
			this = isWord(c)
		}
		return this != that == (code == atUNI_BOUNDARY)
	case atBOUNDARY, atNON_BOUNDARY, atLOC_BOUNDARY, atLOC_NON_BOUNDARY:
		if end == 0 {
			return false
		}
		that := ptr > 0 && isWordA(st.prevChar(ptr))
		this := false
		if ptr < end {
			c, _ := st.char(ptr)
			this = isWordA(c)
		}
		return this != that == (code == atBOUNDARY || code == atLOC_BOUNDARY)
	}
	return false
}

// category – sre_category.
func category(code uint32, c rune) bool {
	switch code {
	case chDIGIT:
		return isDigitA(c)
	case chNOT_DIGIT:
		return !isDigitA(c)
	case chSPACE:
		return isSpaceA(c)
	case chNOT_SPACE:
		return !isSpaceA(c)
	case chWORD, chLOC_WORD:
		return isWordA(c)
	case chNOT_WORD, chLOC_NOT_WORD:
		return !isWordA(c)
	case chLINEBREAK:
		return c == '\n'
	case chNOT_LINEBREAK:
		return c != '\n'
	case chUNI_DIGIT:
		return isDigit(c)
	case chUNI_NOT_DIGIT:
		return !isDigit(c)
	case chUNI_SPACE:
		return isSpace(c)
	case chUNI_NOT_SPACE:
		return !isSpace(c)
	case chUNI_WORD:
		return isWord(c)
	case chUNI_NOT_WORD:
		return !isWord(c)
	case chUNI_LINEBREAK:
		return isLinebreak(c)
	case chUNI_NOT_LINEBREAK:
		return !isLinebreak(c)
	}
	return false
}

// isLinebreak – Py_UNICODE_ISLINEBREAK (str.splitlines); в коде из разбора не встречается.
func isLinebreak(c rune) bool {
	switch c {
	case '\n', '\v', '\f', '\r', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
		return true
	}
	return false
}

// charset – SRE(charset): символ c в наборе code[i:] (до FAILURE).
func charset(code []uint32, i int, c rune) bool {
	ok := true
	ch := uint32(c)
	for {
		op := code[i]
		i++
		switch op {
		case opFAILURE:
			return !ok
		case opLITERAL:
			if ch == code[i] {
				return ok
			}
			i++
		case opCATEGORY:
			if category(code[i], c) {
				return ok
			}
			i++
		case opCHARSET:
			if ch < 256 && code[i+int(ch/32)]&(1<<(ch&31)) != 0 {
				return ok
			}
			i += 256 / 32
		case opRANGE:
			if code[i] <= ch && ch <= code[i+1] {
				return ok
			}
			i += 2
		case opRANGE_UNI_IGNORE:
			if code[i] <= ch && ch <= code[i+1] {
				return ok
			}
			u := uint32(upperU(c))
			if code[i] <= u && u <= code[i+1] {
				return ok
			}
			i += 2
		case opNEGATE:
			ok = !ok
		case opBIGCHARSET:
			count := int(code[i])
			i++
			block := -1
			if ch < 0x10000 {
				w := code[i+int(ch>>8)/4]
				block = int(w >> (8 * ((ch >> 8) % 4)) & 0xff)
			}
			i += 256 / 4
			if block >= 0 {
				bit := uint32(block)*256 + ch&255
				if code[i+int(bit/32)]&(1<<(bit&31)) != 0 {
					return ok
				}
			}
			i += count * (256 / 32)
		default:
			return false
		}
	}
}

// count – SRE(count): сколько раз подряд (не больше maxcount) совпадает однсимвольный элемент code[pc:] с ptr;
// второй результат – смещение после них.
func (st *state) count(pc int, maxcount uint32) (int, int) {
	code := st.re.code
	s, ptr, end := st.s, st.ptr, st.end
	limit := int(maxcount)
	if maxcount == maxRepeat {
		limit = -1
	}
	n := 0
	op := code[pc]
	if a := st.re.aux[pc]; a != nil {
		// IN*: точный набор элемента
		set := a.set
		for ptr < end && n != limit {
			c, w := rune(s[ptr]), 1
			if c >= utf8.RuneSelf {
				c, w = st.charSlow(ptr)
			}
			if !set.has(c) {
				break
			}
			ptr += w
			n++
		}
		return n, ptr
	}
	switch op {
	case opIN:
		for ptr < end && n != limit {
			c, w := st.char(ptr)
			if !charset(code, pc+2, c) {
				break
			}
			ptr += w
			n++
		}
	case opANY:
		for ptr < end && n != limit && s[ptr] != '\n' {
			_, w := st.char(ptr)
			ptr += w
			n++
		}
	case opANY_ALL:
		if limit < 0 {
			n = runeCount(s[ptr:end])
			ptr = end
		} else {
			for ptr < end && n != limit {
				_, w := st.char(ptr)
				ptr += w
				n++
			}
		}
	case opLITERAL:
		chr := rune(code[pc+1])
		if chr < utf8.RuneSelf {
			for ptr < end && n != limit && s[ptr] == byte(chr) {
				ptr++
				n++
			}
		} else {
			for ptr < end && n != limit {
				c, w := st.char(ptr)
				if c != chr {
					break
				}
				ptr += w
				n++
			}
		}
	case opLITERAL_IGNORE, opLITERAL_LOC_IGNORE:
		chr := rune(code[pc+1])
		for ptr < end && n != limit {
			c, w := st.char(ptr)
			if !(lowerA(c) == chr || code[pc] == opLITERAL_LOC_IGNORE && charLocIgnore(chr, c)) {
				break
			}
			ptr += w
			n++
		}
	case opLITERAL_UNI_IGNORE:
		chr := rune(code[pc+1])
		for ptr < end && n != limit {
			c, w := st.char(ptr)
			if lowerU(c) != chr {
				break
			}
			ptr += w
			n++
		}
	case opNOT_LITERAL:
		chr := rune(code[pc+1])
		for ptr < end && n != limit {
			c, w := st.char(ptr)
			if c == chr {
				break
			}
			ptr += w
			n++
		}
	case opNOT_LITERAL_IGNORE, opNOT_LITERAL_LOC_IGNORE:
		chr := rune(code[pc+1])
		for ptr < end && n != limit {
			c, w := st.char(ptr)
			if lowerA(c) == chr {
				break
			}
			ptr += w
			n++
		}
	case opNOT_LITERAL_UNI_IGNORE:
		chr := rune(code[pc+1])
		for ptr < end && n != limit {
			c, w := st.char(ptr)
			if lowerU(c) == chr {
				break
			}
			ptr += w
			n++
		}
	default:
		// повтор однсимвольного подшаблона: по одному через match
		start := st.ptr
		for st.ptr < end && n != limit {
			save := st.ptr
			if st.match(pc, false) == 0 {
				st.ptr = save
				break
			}
			n++
		}
		p := st.ptr
		st.ptr = start
		return n, p
	}
	return n, ptr
}

// charLocIgnore – для LOCALE (в str-шаблонах не бывает).
func charLocIgnore(pattern, c rune) bool { return c == pattern || lowerA(c) == pattern }

// match – SRE(match): 1 – совпало (st.ptr – конец), 0 – нет.
func (st *state) match(pc int, toplevel bool) int {
	code := st.re.code
	aux := st.re.aux
	s := st.s
	end := st.end
	base := st.nctx
	var (
		ctx, nctx *mctx
		ret       int
		ptr       int
		jump      int
		c         rune
		w         int
		i, j      int
		p, e      int
		ok        bool
		rep       *repeatCtx
		tail      *repeatCtx
	)
	ctx = st.pushCtx()
	ctx.jump = jumpNone
	ctx.toplevel = toplevel

entrance:
	ptr = st.ptr
	if code[pc] == opINFO {
		if code[pc+3] != 0 && uint32(end-ptr) < code[pc+3] {
			goto failure
		}
		pc += int(code[pc+1]) + 1
	}

dispatch:
	switch code[pc] {
	case opMARK:
		i = int(code[pc+1])
		if i&1 != 0 {
			st.lastindex = i/2 + 1
		}
		if i > st.lastmark {
			for j = st.lastmark + 1; j < i; j++ {
				st.mark[j] = -1
			}
			st.lastmark = i
		}
		st.mark[i] = ptr
		pc += 2
		goto dispatch

	case opLITERAL:
		if ptr >= end {
			goto failure
		}
		if lit := code[pc+1]; lit < utf8.RuneSelf {
			if s[ptr] != byte(lit) {
				goto failure
			}
			ptr++
		} else {
			c, w = st.char(ptr)
			if uint32(c) != lit {
				goto failure
			}
			ptr += w
		}
		pc += 2
		goto dispatch

	case opNOT_LITERAL:
		if ptr >= end {
			goto failure
		}
		if c, w = rune(s[ptr]), 1; c >= utf8.RuneSelf {
			c, w = st.charSlow(ptr)
		}
		if uint32(c) == code[pc+1] {
			goto failure
		}
		ptr += w
		pc += 2
		goto dispatch

	case opSUCCESS:
		if ctx.toplevel && (st.matchAll && ptr != st.end || st.mustAdvance && ptr == st.start) {
			goto failure
		}
		st.ptr = ptr
		goto success

	case opAT:
		if !st.at(ptr, code[pc+1]) {
			goto failure
		}
		pc += 2
		goto dispatch

	case opCATEGORY:
		if ptr >= end {
			goto failure
		}
		if c, w = rune(s[ptr]), 1; c >= utf8.RuneSelf {
			c, w = st.charSlow(ptr)
		}
		if !category(code[pc+1], c) {
			goto failure
		}
		ptr += w
		pc += 2
		goto dispatch

	case opANY:
		if ptr >= end || s[ptr] == '\n' {
			goto failure
		}
		if w = 1; s[ptr] >= utf8.RuneSelf {
			_, w = st.charSlow(ptr)
		}
		ptr += w
		pc++
		goto dispatch

	case opANY_ALL:
		if ptr >= end {
			goto failure
		}
		if w = 1; s[ptr] >= utf8.RuneSelf {
			_, w = st.charSlow(ptr)
		}
		ptr += w
		pc++
		goto dispatch

	case opIN, opIN_IGNORE, opIN_UNI_IGNORE:
		if ptr >= end {
			goto failure
		}
		if c, w = rune(s[ptr]), 1; c >= utf8.RuneSelf {
			c, w = st.charSlow(ptr)
		}
		if a := aux[pc]; a != nil {
			// точный набор элемента (с регистром) – то же, что SRE(charset) от символа или от его lower
			if !a.set.has(c) {
				goto failure
			}
		} else if !matchOne(code[pc:], c) {
			goto failure
		}
		pc += 1 + int(code[pc+1])
		ptr += w
		goto dispatch

	case opLITERAL_IGNORE:
		if ptr >= end {
			goto failure
		}
		if c, w = rune(s[ptr]), 1; c >= utf8.RuneSelf {
			c, w = st.charSlow(ptr)
		}
		if uint32(lowerA(c)) != code[pc+1] {
			goto failure
		}
		pc += 2
		ptr += w
		goto dispatch

	case opLITERAL_UNI_IGNORE:
		if ptr >= end {
			goto failure
		}
		if c, w = rune(s[ptr]), 1; c >= utf8.RuneSelf {
			c, w = st.charSlow(ptr)
		}
		if uint32(lowerU(c)) != code[pc+1] {
			goto failure
		}
		pc += 2
		ptr += w
		goto dispatch

	case opLITERAL_LOC_IGNORE:
		if ptr >= end {
			goto failure
		}
		c, w = st.char(ptr)
		if !charLocIgnore(rune(code[pc+1]), c) {
			goto failure
		}
		pc += 2
		ptr += w
		goto dispatch

	case opNOT_LITERAL_IGNORE:
		if ptr >= end {
			goto failure
		}
		c, w = st.char(ptr)
		if uint32(lowerA(c)) == code[pc+1] {
			goto failure
		}
		pc += 2
		ptr += w
		goto dispatch

	case opNOT_LITERAL_UNI_IGNORE:
		if ptr >= end {
			goto failure
		}
		c, w = st.char(ptr)
		if uint32(lowerU(c)) == code[pc+1] {
			goto failure
		}
		pc += 2
		ptr += w
		goto dispatch

	case opNOT_LITERAL_LOC_IGNORE:
		if ptr >= end {
			goto failure
		}
		c, w = st.char(ptr)
		if charLocIgnore(rune(code[pc+1]), c) {
			goto failure
		}
		pc += 2
		ptr += w
		goto dispatch

	case opIN_LOC_IGNORE:
		if ptr >= end {
			goto failure
		}
		c, w = st.char(ptr)
		if !charset(code, pc+2, lowerA(c)) && !charset(code, pc+2, upperA(c)) {
			goto failure
		}
		pc += 1 + int(code[pc+1])
		ptr += w
		goto dispatch

	case opJUMP, opINFO:
		pc += 1 + int(code[pc+1])
		goto dispatch

	case opBRANCH:
		// <BRANCH> <0=skip> code <JUMP> ... <NULL>
		ctx.lastmark, ctx.lastindex = st.lastmark, st.lastindex
		if st.repeat != nil {
			st.markPush(ctx.lastmark)
		}
		pc++
		goto branchLoop

	case opREPEAT_ONE:
		// <REPEAT_ONE> <skip> <1=min> <2=max> item <SUCCESS> tail
		pc++
		if int(code[pc+1]) > end-ptr {
			goto failure
		}
		st.ptr = ptr
		ctx.count, ptr = st.count(pc+3, code[pc+2])
		if ctx.count < int(code[pc+1]) {
			goto failure
		}
		if code[pc+int(code[pc])] == opSUCCESS && ptr == st.end &&
			!(ctx.toplevel && st.mustAdvance && ptr == st.start) {
			st.ptr = ptr
			goto success
		}
		ctx.lastmark, ctx.lastindex = st.lastmark, st.lastindex
		if st.repeat != nil {
			st.markPush(ctx.lastmark)
		}
		if code[pc+int(code[pc])] == opLITERAL {
			ctx.chr = rune(code[pc+int(code[pc])+1])
			goto repeatOne1Loop
		}
		goto repeatOne2Loop

	case opMIN_REPEAT_ONE:
		// <MIN_REPEAT_ONE> <skip> <1=min> <2=max> item <SUCCESS> tail
		pc++
		if int(code[pc+1]) > end-ptr {
			goto failure
		}
		st.ptr = ptr
		if code[pc+1] == 0 {
			ctx.count = 0
		} else {
			ctx.count, ptr = st.count(pc+3, code[pc+1])
			if ctx.count < int(code[pc+1]) {
				goto failure
			}
		}
		if code[pc+int(code[pc])] == opSUCCESS &&
			!(ctx.toplevel && (st.matchAll && ptr != st.end || st.mustAdvance && ptr == st.start)) {
			st.ptr = ptr
			goto success
		}
		ctx.lastmark, ctx.lastindex = st.lastmark, st.lastindex
		if st.repeat != nil {
			st.markPush(ctx.lastmark)
		}
		goto minRepeatOneLoop

	case opPOSSESSIVE_REPEAT_ONE:
		pc++
		if int(code[pc+1]) > end-ptr {
			goto failure
		}
		st.ptr = ptr
		ctx.count, ptr = st.count(pc+3, code[pc+2])
		if ctx.count < int(code[pc+1]) {
			goto failure
		}
		pc += int(code[pc])
		if code[pc] == opSUCCESS && ptr == st.end && !(ctx.toplevel && st.mustAdvance && ptr == st.start) {
			st.ptr = ptr
			goto success
		}
		goto dispatch

	case opREPEAT:
		// <REPEAT> <skip> <1=min> <2=max> item <UNTIL> tail
		pc++
		rep = st.newRepeat()
		rep.count = -1
		rep.pattern = pc
		rep.prev = st.repeat
		rep.lastPtr = -1
		ctx.rep = rep
		st.repeat = rep
		st.ptr = ptr
		ctx.pattern, ctx.ptr = pc, ptr
		nctx = st.pushCtx()
		nctx.toplevel, nctx.jump = ctx.toplevel, jumpRepeat
		pc += int(code[pc])
		ctx = nctx
		goto entrance

	case opMAX_UNTIL:
		// <REPEAT> <skip> <1=min> <2=max> item <MAX_UNTIL> tail
		pc++
		ctx.rep = st.repeat
		if ctx.rep == nil {
			panic("pyre: внутренняя ошибка sre (MAX_UNTIL без REPEAT)")
		}
		st.ptr = ptr
		ctx.count = ctx.rep.count + 1
		if ctx.count < int(code[ctx.rep.pattern+1]) {
			// мало повторов
			ctx.rep.count = ctx.count
			ctx.pattern, ctx.ptr = pc, ptr
			nctx = st.pushCtx()
			nctx.toplevel, nctx.jump = ctx.toplevel, jumpMaxUntil1
			pc = ctx.rep.pattern + 3
			ctx = nctx
			goto entrance
		}
		if (ctx.count < int(code[ctx.rep.pattern+2]) || code[ctx.rep.pattern+2] == maxRepeat) &&
			st.ptr != ctx.rep.lastPtr {
			// ещё повтор, если выйдет
			ctx.rep.count = ctx.count
			ctx.lastmark, ctx.lastindex = st.lastmark, st.lastindex
			st.markPush(ctx.lastmark)
			st.data = append(st.data, ctx.rep.lastPtr) // защита от пустых итераций
			ctx.rep.lastPtr = st.ptr
			ctx.pattern, ctx.ptr = pc, ptr
			nctx = st.pushCtx()
			nctx.toplevel, nctx.jump = ctx.toplevel, jumpMaxUntil2
			pc = ctx.rep.pattern + 3
			ctx = nctx
			goto entrance
		}
		goto maxUntilTail

	case opMIN_UNTIL:
		pc++
		ctx.rep = st.repeat
		if ctx.rep == nil {
			panic("pyre: внутренняя ошибка sre (MIN_UNTIL без REPEAT)")
		}
		st.ptr = ptr
		ctx.count = ctx.rep.count + 1
		if ctx.count < int(code[ctx.rep.pattern+1]) {
			ctx.rep.count = ctx.count
			ctx.pattern, ctx.ptr = pc, ptr
			nctx = st.pushCtx()
			nctx.toplevel, nctx.jump = ctx.toplevel, jumpMinUntil1
			pc = ctx.rep.pattern + 3
			ctx = nctx
			goto entrance
		}
		// сначала хвост
		st.repeat = ctx.rep.prev
		ctx.lastmark, ctx.lastindex = st.lastmark, st.lastindex
		if st.repeat != nil {
			st.markPush(ctx.lastmark)
		}
		ctx.pattern, ctx.ptr = pc, ptr
		nctx = st.pushCtx()
		nctx.toplevel, nctx.jump = ctx.toplevel, jumpMinUntil2
		ctx = nctx
		goto entrance

	case opPOSSESSIVE_REPEAT:
		// <POSSESSIVE_REPEAT> <skip> <1=min> <2=max> pattern <SUCCESS> tail
		pc++
		st.ptr = ptr
		rep = st.newRepeat()
		rep.count = -1
		rep.pattern = -1
		rep.prev = st.repeat
		rep.lastPtr = -1
		ctx.rep = rep
		st.repeat = rep
		ctx.count = 0
		goto possRepeatMin

	case opATOMIC_GROUP:
		// <ATOMIC_GROUP> <skip> pattern <SUCCESS> tail
		pc++
		st.ptr = ptr
		ctx.pattern, ctx.ptr = pc, ptr
		nctx = st.pushCtx()
		nctx.toplevel, nctx.jump = false, jumpAtomicGroup
		pc++
		ctx = nctx
		goto entrance

	case opGROUPREF, opGROUPREF_IGNORE, opGROUPREF_UNI_IGNORE, opGROUPREF_LOC_IGNORE:
		i = int(code[pc+1]) * 2
		if i >= st.lastmark {
			goto failure
		}
		p, e = st.mark[i], st.mark[i+1]
		if p < 0 || e < 0 || e < p {
			goto failure
		}
		if code[pc] == opGROUPREF {
			if end-ptr < e-p || s[ptr:ptr+e-p] != s[p:e] {
				goto failure
			}
			ptr += e - p
		} else {
			for p < e {
				if ptr >= end {
					goto failure
				}
				c1, w1 := st.char(ptr)
				c2, w2 := st.char(p)
				if code[pc] == opGROUPREF_UNI_IGNORE {
					ok = lowerU(c1) == lowerU(c2)
				} else {
					ok = lowerA(c1) == lowerA(c2)
				}
				if !ok {
					goto failure
				}
				ptr += w1
				p += w2
			}
		}
		pc += 2
		goto dispatch

	case opGROUPREF_EXISTS:
		// <GROUPREF_EXISTS> <group> <skip> codeyes <JUMP> codeno ...
		pc++
		i = int(code[pc]) * 2
		if i >= st.lastmark {
			pc += int(code[pc+1])
			goto dispatch
		}
		p, e = st.mark[i], st.mark[i+1]
		if p < 0 || e < 0 || e < p {
			pc += int(code[pc+1])
			goto dispatch
		}
		pc += 2
		goto dispatch

	case opASSERT:
		// <ASSERT> <skip> <back> <pattern>
		pc++
		p = ptr
		for i = 0; i < int(code[pc+1]); i++ {
			if p == 0 {
				goto failure
			}
			p = st.prev(p)
		}
		st.ptr = p
		ctx.pattern, ctx.ptr = pc, ptr
		nctx = st.pushCtx()
		nctx.toplevel, nctx.jump = false, jumpAssert
		pc += 2
		ctx = nctx
		goto entrance

	case opASSERT_NOT:
		pc++
		p = ptr
		ok = true
		for i = 0; i < int(code[pc+1]); i++ {
			if p == 0 {
				ok = false
				break
			}
			p = st.prev(p)
		}
		if ok {
			st.ptr = p
			ctx.lastmark, ctx.lastindex = st.lastmark, st.lastindex
			if st.repeat != nil {
				st.markPush(ctx.lastmark)
			}
			ctx.pattern, ctx.ptr = pc, ptr
			nctx = st.pushCtx()
			nctx.toplevel, nctx.jump = false, jumpAssertNot
			pc += 2
			ctx = nctx
			goto entrance
		}
		pc += int(code[pc])
		goto dispatch

	case opFAILURE:
		goto failure

	default:
		panic("pyre: внутренняя ошибка sre (неизвестная операция)")
	}

branchLoop:
	for ; code[pc] != 0; pc += int(code[pc]) {
		if a := aux[pc]; a != nil {
			// ветвь, которая на этом символе сразу откажет, не пробуется
			if ptr >= end {
				continue
			}
			if c = rune(s[ptr]); c >= utf8.RuneSelf {
				c, _ = st.charSlow(ptr)
			}
			if !a.set.has(c) {
				continue
			}
		} else if code[pc+1] == opLITERAL {
			if ptr >= end {
				continue
			}
			c, _ = st.char(ptr)
			if uint32(c) != code[pc+2] {
				continue
			}
		}
		if code[pc+1] == opIN {
			if ptr >= end {
				continue
			}
			c, _ = st.char(ptr)
			if !charset(code, pc+3, c) {
				continue
			}
		}
		st.ptr = ptr
		ctx.pattern, ctx.ptr = pc, ptr
		nctx = st.pushCtx()
		nctx.toplevel, nctx.jump = ctx.toplevel, jumpBranch
		pc++
		ctx = nctx
		goto entrance
	}
	if st.repeat != nil {
		st.markPopDiscard(ctx.lastmark)
	}
	goto failure

jumpBranchL:
	if ret != 0 {
		if st.repeat != nil {
			st.markPopDiscard(ctx.lastmark)
		}
		goto success
	}
	if st.repeat != nil {
		st.markPopKeep(ctx.lastmark)
	}
	st.lastmark, st.lastindex = ctx.lastmark, ctx.lastindex
	pc += int(code[pc])
	goto branchLoop

repeatOne1Loop:
	// хвост начинается с литерала: пропускать позиции, где он не совпадёт
	for ctx.count >= int(code[pc+1]) {
		if ptr < end {
			c, _ = st.char(ptr)
			if c == ctx.chr {
				break
			}
		}
		ctx.count--
		if ctx.count >= int(code[pc+1]) {
			ptr = st.prev(ptr)
		}
	}
	if ctx.count < int(code[pc+1]) {
		if st.repeat != nil {
			st.markPopDiscard(ctx.lastmark)
		}
		goto failure
	}
	st.ptr = ptr
	ctx.pattern, ctx.ptr = pc, ptr
	nctx = st.pushCtx()
	nctx.toplevel, nctx.jump = ctx.toplevel, jumpRepeatOne1
	pc += int(code[pc])
	ctx = nctx
	goto entrance

jumpRepeatOne1L:
	if ret != 0 {
		if st.repeat != nil {
			st.markPopDiscard(ctx.lastmark)
		}
		goto success
	}
	if st.repeat != nil {
		st.markPopKeep(ctx.lastmark)
	}
	st.lastmark, st.lastindex = ctx.lastmark, ctx.lastindex
	ctx.count--
	if ctx.count >= int(code[pc+1]) {
		ptr = st.prev(ptr)
	}
	goto repeatOne1Loop

repeatOne2Loop:
	if a := aux[pc]; a != nil {
		// позиции, где хвост сразу откажет, – пропустить (only – хвост возможен только за всеми повторами)
		for ctx.count >= int(code[pc+1]) {
			if ptr < end {
				if c = rune(s[ptr]); c >= utf8.RuneSelf {
					c, _ = st.charSlow(ptr)
				}
				if a.set.has(c) {
					break
				}
			}
			if a.only {
				ctx.count = -1
				break
			}
			ctx.count--
			if ctx.count >= int(code[pc+1]) {
				ptr = st.prev(ptr)
			}
		}
	}
	if ctx.count >= int(code[pc+1]) {
		st.ptr = ptr
		ctx.pattern, ctx.ptr = pc, ptr
		nctx = st.pushCtx()
		nctx.toplevel, nctx.jump = ctx.toplevel, jumpRepeatOne2
		pc += int(code[pc])
		ctx = nctx
		goto entrance
	}
	if st.repeat != nil {
		st.markPopDiscard(ctx.lastmark)
	}
	goto failure

jumpRepeatOne2L:
	if ret != 0 {
		if st.repeat != nil {
			st.markPopDiscard(ctx.lastmark)
		}
		goto success
	}
	if st.repeat != nil {
		st.markPopKeep(ctx.lastmark)
	}
	st.lastmark, st.lastindex = ctx.lastmark, ctx.lastindex
	if a := aux[pc]; a != nil && a.only {
		ctx.count = -1
		goto repeatOne2Loop
	}
	ctx.count--
	if ctx.count >= int(code[pc+1]) {
		ptr = st.prev(ptr)
	}
	goto repeatOne2Loop

minRepeatOneLoop:
	if code[pc+2] == maxRepeat || ctx.count <= int(code[pc+2]) {
		if a := aux[pc]; a != nil {
			// хвост здесь сразу откажет: сразу ещё один повтор
			ok = ptr < end
			if ok {
				if c = rune(s[ptr]); c >= utf8.RuneSelf {
					c, _ = st.charSlow(ptr)
				}
				ok = a.set.has(c)
			}
			if !ok {
				goto minRepeatOneNext
			}
		}
		st.ptr = ptr
		ctx.pattern, ctx.ptr = pc, ptr
		nctx = st.pushCtx()
		nctx.toplevel, nctx.jump = ctx.toplevel, jumpMinRepeatOne
		pc += int(code[pc])
		ctx = nctx
		goto entrance
	}
	if st.repeat != nil {
		st.markPopDiscard(ctx.lastmark)
	}
	goto failure

jumpMinRepeatOneL:
	if ret != 0 {
		if st.repeat != nil {
			st.markPopDiscard(ctx.lastmark)
		}
		goto success
	}
	if st.repeat != nil {
		st.markPopKeep(ctx.lastmark)
	}
	st.lastmark, st.lastindex = ctx.lastmark, ctx.lastindex
minRepeatOneNext:
	st.ptr = ptr
	i, p = st.count(pc+3, 1)
	if i == 0 {
		if st.repeat != nil {
			st.markPopDiscard(ctx.lastmark)
		}
		goto failure
	}
	ptr = p
	ctx.count++
	goto minRepeatOneLoop

jumpRepeatL:
	st.repeat = ctx.rep.prev
	st.freeRepeat(ctx.rep)
	if ret != 0 {
		goto success
	}
	goto failure

jumpMaxUntil1L:
	if ret != 0 {
		goto success
	}
	ctx.rep.count = ctx.count - 1
	st.ptr = ptr
	goto failure

jumpMaxUntil2L:
	ctx.rep.lastPtr = st.data[len(st.data)-1]
	st.data = st.data[:len(st.data)-1]
	if ret != 0 {
		st.markPopDiscard(ctx.lastmark)
		goto success
	}
	st.markPop(ctx.lastmark)
	st.lastmark, st.lastindex = ctx.lastmark, ctx.lastindex
	ctx.rep.count = ctx.count - 1
	st.ptr = ptr

maxUntilTail:
	// больше повторов нет: хвост
	st.repeat = ctx.rep.prev
	ctx.pattern, ctx.ptr = pc, ptr
	nctx = st.pushCtx()
	nctx.toplevel, nctx.jump = ctx.toplevel, jumpMaxUntil3
	ctx = nctx
	goto entrance

jumpMaxUntil3L:
	st.repeat = ctx.rep
	if ret != 0 {
		goto success
	}
	st.ptr = ptr
	goto failure

jumpMinUntil1L:
	if ret != 0 {
		goto success
	}
	ctx.rep.count = ctx.count - 1
	st.ptr = ptr
	goto failure

jumpMinUntil2L:
	tail = st.repeat
	st.repeat = ctx.rep
	if ret != 0 {
		if tail != nil {
			st.markPopDiscard(ctx.lastmark)
		}
		goto success
	}
	if tail != nil {
		st.markPop(ctx.lastmark)
	}
	st.lastmark, st.lastindex = ctx.lastmark, ctx.lastindex
	st.ptr = ptr
	if ctx.count >= int(code[ctx.rep.pattern+2]) && code[ctx.rep.pattern+2] != maxRepeat ||
		st.ptr == ctx.rep.lastPtr {
		goto failure
	}
	ctx.rep.count = ctx.count
	st.data = append(st.data, ctx.rep.lastPtr)
	ctx.rep.lastPtr = st.ptr
	ctx.pattern, ctx.ptr = pc, ptr
	nctx = st.pushCtx()
	nctx.toplevel, nctx.jump = ctx.toplevel, jumpMinUntil3
	pc = ctx.rep.pattern + 3
	ctx = nctx
	goto entrance

jumpMinUntil3L:
	ctx.rep.lastPtr = st.data[len(st.data)-1]
	st.data = st.data[:len(st.data)-1]
	if ret != 0 {
		goto success
	}
	ctx.rep.count = ctx.count - 1
	st.ptr = ptr
	goto failure

possRepeatMin:
	if ctx.count < int(code[pc+1]) {
		ctx.pattern, ctx.ptr = pc, ptr
		nctx = st.pushCtx()
		nctx.toplevel, nctx.jump = false, jumpPossRepeat1
		pc += 3
		ctx = nctx
		goto entrance
	}
	ptr = -1
	goto possRepeatLoop

jumpPossRepeat1L:
	if ret != 0 {
		ctx.count++
		goto possRepeatMin
	}
	st.ptr = ptr
	st.repeat = ctx.rep.prev
	st.freeRepeat(ctx.rep)
	goto failure

possRepeatLoop:
	if (ctx.count < int(code[pc+2]) || code[pc+2] == maxRepeat) && st.ptr != ptr {
		ctx.lastmark, ctx.lastindex = st.lastmark, st.lastindex
		st.markPush(ctx.lastmark)
		ptr = st.ptr
		ctx.pattern, ctx.ptr = pc, ptr
		nctx = st.pushCtx()
		nctx.toplevel, nctx.jump = false, jumpPossRepeat2
		pc += 3
		ctx = nctx
		goto entrance
	}
	goto possRepeatDone

jumpPossRepeat2L:
	if ret != 0 {
		st.markPopDiscard(ctx.lastmark)
		ctx.count++
		goto possRepeatLoop
	}
	st.markPop(ctx.lastmark)
	st.lastmark, st.lastindex = ctx.lastmark, ctx.lastindex
	st.ptr = ptr

possRepeatDone:
	st.repeat = ctx.rep.prev
	st.freeRepeat(ctx.rep)
	pc += int(code[pc]) + 1
	ptr = st.ptr
	goto dispatch

jumpAtomicGroupL:
	if ret == 0 {
		st.ptr = ptr
		goto failure
	}
	pc += int(code[pc])
	ptr = st.ptr
	goto dispatch

jumpAssertL:
	if ret == 0 {
		goto failure
	}
	pc += int(code[pc])
	goto dispatch

jumpAssertNotL:
	if ret != 0 {
		if st.repeat != nil {
			st.markPopDiscard(ctx.lastmark)
		}
		goto failure
	}
	if st.repeat != nil {
		st.markPop(ctx.lastmark)
	}
	st.lastmark, st.lastindex = ctx.lastmark, ctx.lastindex
	pc += int(code[pc])
	goto dispatch

failure:
	ret = 0
	goto exit
success:
	ret = 1
exit:
	jump = ctx.jump
	st.nctx--
	if st.nctx == base {
		return ret
	}
	ctx = st.ctxs[st.nctx-1]
	pc, ptr = ctx.pattern, ctx.ptr
	switch jump {
	case jumpBranch:
		goto jumpBranchL
	case jumpRepeatOne1:
		goto jumpRepeatOne1L
	case jumpRepeatOne2:
		goto jumpRepeatOne2L
	case jumpMinRepeatOne:
		goto jumpMinRepeatOneL
	case jumpRepeat:
		goto jumpRepeatL
	case jumpMaxUntil1:
		goto jumpMaxUntil1L
	case jumpMaxUntil2:
		goto jumpMaxUntil2L
	case jumpMaxUntil3:
		goto jumpMaxUntil3L
	case jumpMinUntil1:
		goto jumpMinUntil1L
	case jumpMinUntil2:
		goto jumpMinUntil2L
	case jumpMinUntil3:
		goto jumpMinUntil3L
	case jumpPossRepeat1:
		goto jumpPossRepeat1L
	case jumpPossRepeat2:
		goto jumpPossRepeat2L
	case jumpAtomicGroup:
		goto jumpAtomicGroupL
	case jumpAssert:
		goto jumpAssertL
	case jumpAssertNot:
		goto jumpAssertNotL
	}
	panic("pyre: внутренняя ошибка sre (неизвестный возврат)")
}

func upperA(c rune) rune {
	if c >= 'a' && c <= 'z' {
		return c - 32
	}
	return c
}

// search – SRE(search): совпадение с позиции st.start и дальше; st.start – начало, st.ptr – конец.
func (st *state) search() int {
	code := st.re.code
	s := st.s
	ptr, end := st.start, st.end
	if ptr > end {
		return 0
	}
	pc := 0
	var flags uint32
	prefixLen, prefixSkip := 0, 0
	var prefix []uint32
	charsetAt := -1
	if code[0] == opINFO {
		// <INFO> <1=skip> <2=flags> <3=min> <4=max> <5=prefix info>
		flags = code[2]
		min := int(code[3])
		if min != 0 && end-ptr < min {
			return 0
		}
		if min > 1 {
			// не пробовать позиции, где до конца меньше min символов (только общий случай)
			adj := end
			for k := 1; k < min && adj > ptr; k++ {
				adj = st.prev(adj)
			}
			end = adj
			if end <= ptr {
				end = ptr
			}
		}
		if flags&1 != 0 {
			prefixLen = int(code[5])
			prefixSkip = int(code[6])
			prefix = code[7 : 7+prefixLen]
		} else if flags&4 != 0 {
			charsetAt = 5
		}
		pc = 1 + int(code[1])
	}

	if prefixLen > 0 {
		// известный префикс: все его вхождения по порядку (и перекрывающиеся)
		end = st.end
		var b strings.Builder
		skipBytes := 0
		for k, r := range prefix {
			if k == prefixSkip {
				skipBytes = b.Len()
			}
			b.WriteRune(rune(r))
		}
		lit := b.String()
		if prefixSkip >= prefixLen {
			skipBytes = len(lit)
		}
		st.mustAdvance = false
		for ptr < end {
			k := strings.Index(s[ptr:end], lit)
			if k < 0 {
				return 0
			}
			ptr += k
			st.start = ptr
			st.ptr = ptr + skipBytes
			if flags&2 != 0 {
				return 1
			}
			if st.match(pc+2*prefixSkip, false) != 0 {
				return 1
			}
			_, w := st.char(ptr)
			ptr += w
			st.lastmark, st.lastindex = -1, -1
		}
		return 0
	}

	if charsetAt >= 0 {
		end = st.end
		st.mustAdvance = false
		for {
			if ptr = st.re.infoSet.index(s, ptr, end); ptr < 0 {
				return 0
			}
			st.start, st.ptr = ptr, ptr
			if st.match(pc, false) != 0 {
				return 1
			}
			_, w := st.char(ptr)
			ptr += w
			st.lastmark, st.lastindex = -1, -1
		}
	}

	// общий случай
	st.start, st.ptr = ptr, ptr
	status := 0
	if st.candidate(ptr) {
		status = st.match(pc, true)
	}
	st.mustAdvance = false
	if status == 0 && code[pc] == opAT && (code[pc+1] == atBEGINNING || code[pc+1] == atBEGINNING_STRING) {
		st.start, st.ptr = end, end
		return 0
	}
	for status == 0 && ptr < end {
		_, w := st.char(ptr)
		ptr += w
		if ptr = st.nextCandidate(ptr); ptr < 0 || ptr > end {
			return 0
		}
		st.lastmark, st.lastindex = -1, -1
		st.start, st.ptr = ptr, ptr
		status = st.match(pc, false)
	}
	return status
}

// candidate, nextCandidate – отбор позиций общего случая SRE(search) (не меняет результат, только пропускает
// позиции, где совпадения быть не может): литерал сразу за начальными утверждениями нулевой ширины ((?<!...),
// \b, ...) – strings.Index; (?m)^ в начале – только начала строк.
func (st *state) candidate(p int) bool {
	re := st.re
	switch {
	case re.lead != "":
		return strings.HasPrefix(st.s[p:st.end], re.lead)
	case re.lineStart:
		return p == 0 || st.s[p-1] == '\n'
	case re.first != nil:
		return p < st.end && re.first.index(st.s, p, p+1) == p
	}
	return true
}

func (st *state) nextCandidate(p int) int {
	re := st.re
	switch {
	case re.lead != "":
		k := strings.Index(st.s[p:st.end], re.lead)
		if k < 0 {
			return -1
		}
		return p + k
	case re.lineStart:
		if p == 0 || st.s[p-1] == '\n' {
			return p
		}
		k := strings.IndexByte(st.s[p:st.end], '\n')
		if k < 0 {
			return -1
		}
		return p + k + 1
	case re.first != nil:
		return re.first.index(st.s, p, st.end)
	}
	return p
}

// leadFilter – литерал после начальных утверждений нулевой ширины и признак (?m)^ в начале кода (после INFO).
func leadFilter(code []uint32) (string, bool) {
	pc := 0
	if code[0] == opINFO {
		pc = 1 + int(code[1])
	}
	if code[pc] == opAT && code[pc+1] == atBEGINNING_LINE {
		return "", true
	}
	for {
		switch code[pc] {
		case opAT:
			pc += 2
			continue
		case opMARK:
			pc += 2
			continue
		case opASSERT, opASSERT_NOT:
			pc += 1 + int(code[pc+1])
			continue
		}
		break
	}
	var b strings.Builder
	for code[pc] == opLITERAL || code[pc] == opMARK {
		if code[pc] == opLITERAL {
			b.WriteRune(rune(code[pc+1]))
		}
		pc += 2
	}
	return b.String(), false
}
