// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт CPython 3.13 Lib/re/_compiler.py: дерево разбора → код sre (те же слова, что у Python: код сверяется с
// _compiler._code в testdata/pyre/engine.json), блок INFO с префиксом и набором первого символа.
package pyre

import "slices"

func combineFlags(flags, add, del int) int {
	if add&typeFlags != 0 {
		flags &^= typeFlags
	}
	return (flags | add) &^ del
}

type caseFns struct {
	iscased func(rune) bool
	tolower func(rune) rune
	fixes   map[rune][]rune // nil – ASCII
}

func caseFor(flags int) *caseFns {
	if flags&fIGNORECASE == 0 || flags&fLOCALE != 0 {
		return nil
	}
	if flags&fUNICODE != 0 {
		return &caseFns{iscasedU, lowerU, extraCases}
	}
	return &caseFns{iscasedA, lowerA, nil}
}

type compiler struct {
	code []uint32
}

func (c *compiler) emit(v ...uint32) { c.code = append(c.code, v...) }

func (c *compiler) compile(data []node, flags int) *Error {
	cf := caseFor(flags)
	for _, n := range data {
		switch n.op {
		case opLITERAL, opNOT_LITERAL:
			switch {
			case flags&fIGNORECASE == 0:
				c.emit(n.op, n.arg)
			case flags&fLOCALE != 0:
				c.emit(map[uint32]uint32{opLITERAL: opLITERAL_LOC_IGNORE, opNOT_LITERAL: opNOT_LITERAL_LOC_IGNORE}[n.op],
					n.arg)
			case !cf.iscased(rune(n.arg)):
				c.emit(n.op, n.arg)
			default:
				lo := cf.tolower(rune(n.arg))
				fx, inFixes := cf.fixes[lo]
				switch {
				case cf.fixes == nil:
					c.emit(map[uint32]uint32{opLITERAL: opLITERAL_IGNORE, opNOT_LITERAL: opNOT_LITERAL_IGNORE}[n.op],
						uint32(lo))
				case !inFixes:
					c.emit(map[uint32]uint32{opLITERAL: opLITERAL_UNI_IGNORE, opNOT_LITERAL: opNOT_LITERAL_UNI_IGNORE}[n.op],
						uint32(lo))
				default:
					c.emit(opIN_UNI_IGNORE)
					skip := len(c.code)
					c.emit(0)
					if n.op == opNOT_LITERAL {
						c.emit(opNEGATE)
					}
					c.emit(opLITERAL, uint32(lo))
					for _, k := range fx {
						c.emit(opLITERAL, uint32(k))
					}
					c.emit(opFAILURE)
					c.code[skip] = uint32(len(c.code) - skip)
				}
			}
		case opIN:
			charset, hascased := optimizeCharset(n.set, cf)
			switch {
			case flags&fIGNORECASE != 0 && flags&fLOCALE != 0:
				c.emit(opIN_LOC_IGNORE)
			case !hascased:
				c.emit(opIN)
			case cf.fixes == nil:
				c.emit(opIN_IGNORE)
			default:
				c.emit(opIN_UNI_IGNORE)
			}
			skip := len(c.code)
			c.emit(0)
			c.compileCharset(charset, flags)
			c.code[skip] = uint32(len(c.code) - skip)
		case opANY:
			if flags&fDOTALL != 0 {
				c.emit(opANY_ALL)
			} else {
				c.emit(opANY)
			}
		case opMIN_REPEAT, opMAX_REPEAT, opPOSSESSIVE_REPEAT:
			var rep, until, one uint32
			switch n.op {
			case opMIN_REPEAT:
				rep, until, one = opREPEAT, opMIN_UNTIL, opMIN_REPEAT_ONE
			case opMAX_REPEAT:
				rep, until, one = opREPEAT, opMAX_UNTIL, opREPEAT_ONE
			default:
				rep, until, one = opPOSSESSIVE_REPEAT, opSUCCESS, opPOSSESSIVE_REPEAT_ONE
			}
			if simple(n.p) {
				c.emit(one)
				skip := len(c.code)
				c.emit(0, n.lo, n.hi)
				if err := c.compile(n.p.data, flags); err != nil {
					return err
				}
				c.emit(opSUCCESS)
				c.code[skip] = uint32(len(c.code) - skip)
			} else {
				c.emit(rep)
				skip := len(c.code)
				c.emit(0, n.lo, n.hi)
				if err := c.compile(n.p.data, flags); err != nil {
					return err
				}
				c.code[skip] = uint32(len(c.code) - skip)
				c.emit(until)
			}
		case opSUBPATTERN:
			if n.group != 0 {
				c.emit(opMARK, uint32((n.group-1)*2))
			}
			if err := c.compile(n.p.data, combineFlags(flags, n.add, n.del)); err != nil {
				return err
			}
			if n.group != 0 {
				c.emit(opMARK, uint32((n.group-1)*2+1))
			}
		case opATOMIC_GROUP:
			c.emit(opATOMIC_GROUP)
			skip := len(c.code)
			c.emit(0)
			if err := c.compile(n.p.data, flags); err != nil {
				return err
			}
			c.emit(opSUCCESS)
			c.code[skip] = uint32(len(c.code) - skip)
		case opSUCCESS, opFAILURE:
			c.emit(n.op)
		case opASSERT, opASSERT_NOT:
			c.emit(n.op)
			skip := len(c.code)
			c.emit(0)
			if n.dir >= 0 {
				c.emit(0)
			} else {
				w := n.p.getwidth()
				if w[0] > maxCode {
					return &Error{Kind: "error", Msg: "looks too much behind", Pos: -1, text: "looks too much behind"}
				}
				if w[0] != w[1] {
					return &Error{Kind: "error", Msg: "look-behind requires fixed-width pattern", Pos: -1,
						text: "look-behind requires fixed-width pattern"}
				}
				c.emit(uint32(w[0]))
			}
			if err := c.compile(n.p.data, flags); err != nil {
				return err
			}
			c.emit(opSUCCESS)
			c.code[skip] = uint32(len(c.code) - skip)
		case opAT:
			av := n.arg
			if flags&fMULTILINE != 0 {
				switch av {
				case atBEGINNING:
					av = atBEGINNING_LINE
				case atEND:
					av = atEND_LINE
				}
			}
			if flags&fLOCALE != 0 {
				switch av {
				case atBOUNDARY:
					av = atLOC_BOUNDARY
				case atNON_BOUNDARY:
					av = atLOC_NON_BOUNDARY
				}
			} else if flags&fUNICODE != 0 {
				switch av {
				case atBOUNDARY:
					av = atUNI_BOUNDARY
				case atNON_BOUNDARY:
					av = atUNI_NON_BOUNDARY
				}
			}
			c.emit(opAT, av)
		case opBRANCH:
			c.emit(opBRANCH)
			var tails []int
			for _, b := range n.branches {
				skip := len(c.code)
				c.emit(0)
				if err := c.compile(b.data, flags); err != nil {
					return err
				}
				c.emit(opJUMP)
				tails = append(tails, len(c.code))
				c.emit(0)
				c.code[skip] = uint32(len(c.code) - skip)
			}
			c.emit(opFAILURE)
			for _, t := range tails {
				c.code[t] = uint32(len(c.code) - t)
			}
		case opCATEGORY:
			c.emit(opCATEGORY, categoryFor(n.arg, flags))
		case opGROUPREF:
			switch {
			case flags&fIGNORECASE == 0:
				c.emit(opGROUPREF)
			case flags&fLOCALE != 0:
				c.emit(opGROUPREF_LOC_IGNORE)
			case cf.fixes == nil:
				c.emit(opGROUPREF_IGNORE)
			default:
				c.emit(opGROUPREF_UNI_IGNORE)
			}
			c.emit(n.arg - 1)
		case opGROUPREF_EXISTS:
			c.emit(opGROUPREF_EXISTS, uint32(n.group-1))
			skipyes := len(c.code)
			c.emit(0)
			if err := c.compile(n.yes.data, flags); err != nil {
				return err
			}
			if n.no != nil {
				c.emit(opJUMP)
				skipno := len(c.code)
				c.emit(0)
				c.code[skipyes] = uint32(len(c.code) - skipyes + 1)
				if err := c.compile(n.no.data, flags); err != nil {
					return err
				}
				c.code[skipno] = uint32(len(c.code) - skipno)
			} else {
				c.code[skipyes] = uint32(len(c.code) - skipyes + 1)
			}
		}
	}
	return nil
}

func categoryFor(ch uint32, flags int) uint32 {
	switch {
	case flags&fLOCALE != 0:
		switch ch {
		case chWORD:
			return chLOC_WORD
		case chNOT_WORD:
			return chLOC_NOT_WORD
		}
		return ch
	case flags&fUNICODE != 0:
		switch ch {
		case chDIGIT, chNOT_DIGIT, chSPACE, chNOT_SPACE, chWORD, chNOT_WORD, chLINEBREAK, chNOT_LINEBREAK:
			return ch + chUNI_DIGIT
		}
	}
	return ch
}

// csItem – элемент набора после optimizeCharset: LITERAL, RANGE, RANGE_UNI_IGNORE, CATEGORY, NEGATE, CHARSET,
// BIGCHARSET (data – готовые слова).
type csItem struct {
	op     uint32
	lo, hi uint32
	data   []uint32
}

func (c *compiler) compileCharset(set []csItem, flags int) {
	for _, it := range set {
		c.emit(it.op)
		switch it.op {
		case opLITERAL:
			c.emit(it.lo)
		case opRANGE, opRANGE_UNI_IGNORE:
			c.emit(it.lo, it.hi)
		case opCHARSET, opBIGCHARSET:
			c.emit(it.data...)
		case opCATEGORY:
			c.emit(categoryFor(it.lo, flags))
		}
	}
	c.emit(opFAILURE)
}

func fromNodes(set []node) []csItem {
	out := make([]csItem, 0, len(set))
	for _, n := range set {
		switch n.op {
		case opRANGE:
			out = append(out, csItem{op: n.op, lo: n.lo, hi: n.hi})
		default:
			out = append(out, csItem{op: n.op, lo: n.arg})
		}
	}
	return out
}

// optimizeCharset – _optimize_charset: карта символов (256, при необходимости 65536), прогоны → LITERAL/RANGE,
// иначе CHARSET/BIGCHARSET; символы вне BMP – в хвост.
func optimizeCharset(set []node, cf *caseFns) ([]csItem, bool) {
	var out, tail []csItem
	charmap := make([]byte, 256)
	hascased := false
	var fixup func(rune) rune
	var iscased func(rune) bool
	var fixes map[rune][]rune
	if cf != nil {
		fixup, iscased, fixes = cf.tolower, cf.iscased, cf.fixes
	}
	set1 := func(i rune) bool {
		if int(i) >= len(charmap) {
			return false
		}
		charmap[i] = 1
		return true
	}
	for _, n := range set {
		for {
			ok := true
			switch n.op {
			case opLITERAL:
				av := rune(n.arg)
				if fixup != nil {
					av = fixup(av)
					n.arg = uint32(av) // как в Python: av уже переписан при повторе после IndexError
					if !set1(av) {
						ok = false
						break
					}
					for _, k := range fixes[av] {
						if !set1(k) {
							ok = false
							break
						}
					}
					if !ok {
						break
					}
					if !hascased && iscased(av) {
						hascased = true
					}
				} else if !set1(av) {
					ok = false
				}
			case opRANGE:
				if fixup != nil {
					for i := rune(n.lo); i <= rune(n.hi) && ok; i++ {
						f := fixup(i)
						if !set1(f) {
							ok = false
							break
						}
						for _, k := range fixes[f] {
							if !set1(k) {
								ok = false
								break
							}
						}
					}
					if ok && !hascased {
						for i := rune(n.lo); i <= rune(n.hi); i++ {
							if iscased(i) {
								hascased = true
								break
							}
						}
					}
				} else {
					for i := rune(n.lo); i <= rune(n.hi); i++ {
						if !set1(i) {
							ok = false
							break
						}
					}
				}
			case opNEGATE:
				out = append(out, csItem{op: opNEGATE})
			default:
				tail = append(tail, csItem{op: n.op, lo: n.arg})
			}
			if ok {
				break
			}
			// IndexError
			if len(charmap) == 256 {
				charmap = append(charmap, make([]byte, 0xff00)...)
				continue
			}
			op := n.op
			if fixup != nil {
				if op == opRANGE {
					if fixes != nil {
						op = opRANGE_UNI_IGNORE
					}
					hascased = true
				} else if !hascased && iscased(rune(n.arg)) {
					hascased = true
				}
			}
			if op == opLITERAL {
				tail = append(tail, csItem{op: op, lo: n.arg})
			} else {
				tail = append(tail, csItem{op: op, lo: n.lo, hi: n.hi})
			}
			break
		}
	}
	// прогоны карты
	var runs [][2]int
	q := 0
	for {
		p := indexByteFrom(charmap, 1, q)
		if p < 0 {
			break
		}
		if len(runs) >= 2 {
			runs = nil
			goto bitmap
		}
		q = indexByteFrom(charmap, 0, p)
		if q < 0 {
			runs = append(runs, [2]int{p, len(charmap)})
			break
		}
		runs = append(runs, [2]int{p, q})
	}
	for _, r := range runs {
		if r[1]-r[0] == 1 {
			out = append(out, csItem{op: opLITERAL, lo: uint32(r[0])})
		} else {
			out = append(out, csItem{op: opRANGE, lo: uint32(r[0]), hi: uint32(r[1] - 1)})
		}
	}
	out = append(out, tail...)
	if hascased || len(out) < len(set) {
		return out, hascased
	}
	return fromNodes(set), hascased
bitmap:
	if len(charmap) == 256 {
		out = append(out, csItem{op: opCHARSET, data: mkBitmap(charmap)})
		return append(out, tail...), hascased
	}
	// BIGCHARSET: блоки по 256 символов, одинаковые – один раз
	comps := map[string]uint32{}
	mapping := make([]byte, 256)
	var block uint32
	var data []byte
	for i := 0; i < 65536; i += 256 {
		chunk := string(charmap[i : i+256])
		if b, ok := comps[chunk]; ok {
			mapping[i/256] = byte(b)
		} else {
			comps[chunk] = block
			mapping[i/256] = byte(block)
			block++
			data = append(data, chunk...)
		}
	}
	words := append([]uint32{block}, bytesToCodes(mapping)...)
	words = append(words, mkBitmap(data)...)
	out = append(out, csItem{op: opBIGCHARSET, data: words})
	return append(out, tail...), hascased
}

func indexByteFrom(b []byte, c byte, from int) int {
	if from >= len(b) {
		return -1
	}
	i := slices.Index(b[from:], c)
	if i < 0 {
		return -1
	}
	return from + i
}

// mkBitmap – _mk_bitmap: биты (по байту на бит) → слова по 32, младший бит – первый символ.
func mkBitmap(bits []byte) []uint32 {
	out := make([]uint32, (len(bits)+31)/32)
	for i, b := range bits {
		if b != 0 {
			out[i/32] |= 1 << (i % 32)
		}
	}
	return out
}

// bytesToCodes – _bytes_to_codes: байты → слова (порядок байт little-endian, как memoryview.cast('I') на x86/arm).
func bytesToCodes(b []byte) []uint32 {
	out := make([]uint32, len(b)/4)
	for i := range out {
		out[i] = uint32(b[4*i]) | uint32(b[4*i+1])<<8 | uint32(b[4*i+2])<<16 | uint32(b[4*i+3])<<24
	}
	return out
}

// simple – _simple: повторяемое – ровно один символ (REPEAT_ONE).
func simple(p *subPattern) bool {
	if len(p.data) != 1 {
		return false
	}
	n := p.data[0]
	if n.op == opSUBPATTERN {
		return n.group == 0 && simple(n.p)
	}
	return n.op == opLITERAL || n.op == opNOT_LITERAL || n.op == opANY || n.op == opIN
}

func overlapTable(prefix []uint32) []uint32 {
	table := make([]uint32, len(prefix))
	for i := 1; i < len(prefix); i++ {
		idx := table[i-1]
		for {
			if prefix[i] == prefix[idx] {
				table[i] = idx + 1
				break
			}
			if idx == 0 {
				table[i] = 0
				break
			}
			idx = table[idx-1]
		}
	}
	return table
}

func iscasedFor(flags int) func(rune) bool {
	switch {
	case flags&fIGNORECASE == 0:
		return nil
	case flags&fUNICODE != 0:
		return iscasedU
	}
	return iscasedA
}

// literalPrefix – _get_literal_prefix: (префикс, prefix_skip (-1 – None), весь ли шаблон – префикс).
func literalPrefix(p *subPattern, flags int) ([]uint32, int, bool) {
	var prefix []uint32
	skip := -1
	iscased := iscasedFor(flags)
	for _, n := range p.data {
		switch n.op {
		case opLITERAL:
			if iscased != nil && iscased(rune(n.arg)) {
				return prefix, skip, false
			}
			prefix = append(prefix, n.arg)
		case opSUBPATTERN:
			flags1 := combineFlags(flags, n.add, n.del)
			if flags1&fIGNORECASE != 0 && flags1&fLOCALE != 0 {
				return prefix, skip, false
			}
			prefix1, skip1, all := literalPrefix(n.p, flags1)
			if skip < 0 {
				if n.group != 0 {
					skip = len(prefix)
				} else if skip1 >= 0 {
					skip = len(prefix) + skip1
				}
			}
			prefix = append(prefix, prefix1...)
			if !all {
				return prefix, skip, false
			}
		default:
			return prefix, skip, false
		}
	}
	return prefix, skip, true
}

// charsetPrefix – _get_charset_prefix: набор возможных первых символов (nil – None).
func charsetPrefix(p *subPattern, flags int) []node {
	var n node
	for {
		if len(p.data) == 0 {
			return nil
		}
		n = p.data[0]
		if n.op != opSUBPATTERN {
			break
		}
		flags = combineFlags(flags, n.add, n.del)
		p = n.p
		if flags&fIGNORECASE != 0 && flags&fLOCALE != 0 {
			return nil
		}
	}
	iscased := iscasedFor(flags)
	switch n.op {
	case opLITERAL:
		if iscased != nil && iscased(rune(n.arg)) {
			return nil
		}
		return []node{n}
	case opBRANCH:
		var set []node
		for _, b := range n.branches {
			if len(b.data) == 0 {
				return nil
			}
			m := b.data[0]
			if m.op == opLITERAL && !(iscased != nil && iscased(rune(m.arg))) {
				set = append(set, m)
			} else {
				return nil
			}
		}
		return set
	case opIN:
		if iscased != nil {
			for _, m := range n.set {
				switch m.op {
				case opLITERAL:
					if iscased(rune(m.arg)) {
						return nil
					}
				case opRANGE:
					if m.hi > 0xffff {
						return nil
					}
					for i := rune(m.lo); i <= rune(m.hi); i++ {
						if iscased(i) {
							return nil
						}
					}
				}
			}
		}
		return n.set
	}
	return nil
}

// compileInfo – _compile_info.
func (c *compiler) compileInfo(p *subPattern, flags int) {
	w := p.getwidth()
	lo, hi := w[0], w[1]
	if hi > maxCode {
		hi = maxCode
	}
	if lo == 0 {
		c.emit(opINFO, 4, 0, uint32(lo), uint32(hi))
		return
	}
	var prefix []uint32
	skip := 0
	all := false
	var charset []node
	if !(flags&fIGNORECASE != 0 && flags&fLOCALE != 0) {
		prefix, skip, all = literalPrefix(p, flags)
		if len(prefix) == 0 {
			charset = charsetPrefix(p, flags)
		}
	}
	c.emit(opINFO)
	skipAt := len(c.code)
	c.emit(0)
	var mask uint32
	if len(prefix) > 0 {
		mask = 1 // SRE_INFO_PREFIX
		if skip < 0 && all {
			mask |= 2 // SRE_INFO_LITERAL
		}
	} else if len(charset) > 0 {
		mask |= 4 // SRE_INFO_CHARSET
	}
	c.emit(mask)
	if lo < maxCode {
		c.emit(uint32(lo))
	} else {
		c.emit(maxCode)
		if len(prefix) > maxCode {
			prefix = prefix[:maxCode]
		}
	}
	c.emit(uint32(hi))
	if len(prefix) > 0 {
		c.emit(uint32(len(prefix)))
		if skip < 0 {
			skip = len(prefix)
		}
		c.emit(uint32(skip))
		c.emit(prefix...)
		c.emit(overlapTable(prefix)...)
	} else if len(charset) > 0 {
		cs, _ := optimizeCharset(charset, nil)
		c.compileCharset(cs, flags)
	}
	c.code[skipAt] = uint32(len(c.code) - skipAt)
}

// compileCode – _code: INFO, тело, SUCCESS.
func compileCode(p *subPattern, flags int) ([]uint32, *Error) {
	flags = p.state.flags | flags
	c := &compiler{}
	c.compileInfo(p, flags)
	if err := c.compile(p.data, flags); err != nil {
		return nil, err
	}
	c.emit(opSUCCESS)
	return c.code, nil
}
