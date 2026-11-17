// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт CPython 3.13 Lib/re/_parser.py: разбор шаблона str в дерево (op, av) – с теми же ошибками re.error, их
// текстами и позициями (в символах шаблона), с теми же упрощениями дерева (общий префикс ветвей, ветви-символы →
// класс, распаковка (?:...)).
package pyre

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// коды операций – как _constants.OPCODES (номера те же: код компилятора сверяется с Python)
const (
	opFAILURE uint32 = iota
	opSUCCESS
	opANY
	opANY_ALL
	opASSERT
	opASSERT_NOT
	opAT
	opBRANCH
	opCATEGORY
	opCHARSET
	opBIGCHARSET
	opGROUPREF
	opGROUPREF_EXISTS
	opIN
	opINFO
	opJUMP
	opLITERAL
	opMARK
	opMAX_UNTIL
	opMIN_UNTIL
	opNOT_LITERAL
	opNEGATE
	opRANGE
	opREPEAT
	opREPEAT_ONE
	opSUBPATTERN
	opMIN_REPEAT_ONE
	opATOMIC_GROUP
	opPOSSESSIVE_REPEAT
	opPOSSESSIVE_REPEAT_ONE
	opGROUPREF_IGNORE
	opIN_IGNORE
	opLITERAL_IGNORE
	opNOT_LITERAL_IGNORE
	opGROUPREF_LOC_IGNORE
	opIN_LOC_IGNORE
	opLITERAL_LOC_IGNORE
	opNOT_LITERAL_LOC_IGNORE
	opGROUPREF_UNI_IGNORE
	opIN_UNI_IGNORE
	opLITERAL_UNI_IGNORE
	opNOT_LITERAL_UNI_IGNORE
	opRANGE_UNI_IGNORE
	opMIN_REPEAT // только в дереве разбора
	opMAX_REPEAT
)

// позиции (ATCODES)
const (
	atBEGINNING uint32 = iota
	atBEGINNING_LINE
	atBEGINNING_STRING
	atBOUNDARY
	atNON_BOUNDARY
	atEND
	atEND_LINE
	atEND_STRING
	atLOC_BOUNDARY
	atLOC_NON_BOUNDARY
	atUNI_BOUNDARY
	atUNI_NON_BOUNDARY
)

// категории (CHCODES)
const (
	chDIGIT uint32 = iota
	chNOT_DIGIT
	chSPACE
	chNOT_SPACE
	chWORD
	chNOT_WORD
	chLINEBREAK
	chNOT_LINEBREAK
	chLOC_WORD
	chLOC_NOT_WORD
	chUNI_DIGIT
	chUNI_NOT_DIGIT
	chUNI_SPACE
	chUNI_NOT_SPACE
	chUNI_WORD
	chUNI_NOT_WORD
	chUNI_LINEBREAK
	chUNI_NOT_LINEBREAK
)

// флаги sre (SRE_FLAG_*)
const (
	fIGNORECASE = 2
	fLOCALE     = 4
	fMULTILINE  = 8
	fDOTALL     = 16
	fUNICODE    = 32
	fVERBOSE    = 64
	fDEBUG      = 128
	fASCII      = 256

	typeFlags   = fASCII | fLOCALE | fUNICODE
	globalFlags = fDEBUG
)

const (
	maxRepeat = math.MaxUint32 // _sre.MAXREPEAT
	maxGroups = 1073741823     // _sre.MAXGROUPS
	maxCode   = math.MaxUint32 // MAXCODE: слово кода – 4 байта
	maxWidth  = math.MaxUint64 // MAXWIDTH (1 << 64 в Python; ширины насыщаются)
)

// Error – re.error (PatternError) Python, OverflowError и ValueError компиляции: текст – как str(исключения).
type Error struct {
	Kind    string // "error" (re.error), "OverflowError", "ValueError"
	Msg     string // сообщение без позиции
	Pattern string
	Pos     int // в символах шаблона; -1 – без позиции
	text    string
}

func (e *Error) Error() string { return e.text }

func newError(msg string, pattern []rune, pos int) *Error {
	e := &Error{Kind: "error", Msg: msg, Pos: pos, text: msg}
	if pattern != nil {
		e.Pattern = string(pattern)
	}
	if pattern != nil && pos >= 0 {
		e.text = fmt.Sprintf("%s at position %d", msg, pos)
		nl := false
		line, lastNL := 1, -1
		for i, c := range pattern {
			if c == '\n' {
				nl = true
				if i < pos {
					line++
					lastNL = i
				}
			}
		}
		if nl {
			e.text = fmt.Sprintf("%s (line %d, column %d)", e.text, line, pos-lastNL)
		}
	}
	return e
}

// node – элемент дерева (op, av).
type node struct {
	op       uint32
	arg      uint32        // LITERAL, NOT_LITERAL – символ; AT, CATEGORY – код; GROUPREF – номер группы
	lo, hi   uint32        // RANGE – границы; повторы – min, max
	set      []node        // IN
	p        *subPattern   // повтор, SUBPATTERN, ATOMIC_GROUP, ASSERT, ASSERT_NOT
	group    int           // SUBPATTERN – группа (0 – None); GROUPREF_EXISTS – условие
	add, del int           // SUBPATTERN – флаги
	dir      int           // ASSERT – 1 вперёд, -1 назад
	branches []*subPattern // BRANCH
	yes, no  *subPattern   // GROUPREF_EXISTS (no – nil)
}

// eq – равенство кортежей (op, av) Python: подшаблоны сравниваются по тождеству (у SubPattern нет __eq__).
func (a node) eq(b node) bool {
	if a.op != b.op {
		return false
	}
	switch a.op {
	case opLITERAL, opNOT_LITERAL, opAT, opCATEGORY, opGROUPREF:
		return a.arg == b.arg
	case opRANGE:
		return a.lo == b.lo && a.hi == b.hi
	case opANY, opNEGATE, opFAILURE:
		return true
	case opIN:
		if len(a.set) != len(b.set) {
			return false
		}
		for i := range a.set {
			if !a.set[i].eq(b.set[i]) {
				return false
			}
		}
		return true
	}
	return false
}

type parseState struct {
	flags            int
	groupdict        map[string]int
	groupnames       []string // порядок вставки groupdict
	groupwidths      []*[2]uint64
	lookbehindgroups int // -1 – None
	grouprefpos      map[int]int
	grouprefOrder    []int
}

func newParseState() *parseState {
	return &parseState{groupdict: map[string]int{}, groupwidths: []*[2]uint64{nil}, lookbehindgroups: -1,
		grouprefpos: map[int]int{}}
}

func (s *parseState) groups() int { return len(s.groupwidths) }

func (s *parseState) opengroup(name string, named bool) (int, string) {
	gid := s.groups()
	s.groupwidths = append(s.groupwidths, nil)
	if s.groups() > maxGroups {
		return 0, "too many groups"
	}
	if named {
		if ogid, ok := s.groupdict[name]; ok {
			return 0, fmt.Sprintf("redefinition of group name %s as group %d; was group %d", reprStr(name), gid, ogid)
		}
		s.groupdict[name] = gid
		s.groupnames = append(s.groupnames, name)
	}
	return gid, ""
}

func (s *parseState) closegroup(gid int, p *subPattern) {
	w := p.getwidth()
	s.groupwidths[gid] = &w
}

func (s *parseState) checkgroup(gid int) bool {
	return gid < s.groups() && s.groupwidths[gid] != nil
}

func (s *parseState) checklookbehindgroup(gid int, src *tokenizer) *Error {
	if s.lookbehindgroups >= 0 {
		if !s.checkgroup(gid) {
			return src.error("cannot refer to an open group", 0)
		}
		if gid >= s.lookbehindgroups {
			return src.error("cannot refer to group defined in the same lookbehind subpattern", 0)
		}
	}
	return nil
}

type subPattern struct {
	state *parseState
	data  []node
	width *[2]uint64
}

func satAdd(a, b uint64) uint64 {
	if a > maxWidth-b {
		return maxWidth
	}
	return a + b
}

func satMul(a, b uint64) uint64 {
	if a != 0 && b > maxWidth/a {
		return maxWidth
	}
	return a * b
}

// getwidth – (min, max) ширины в символах.
func (p *subPattern) getwidth() [2]uint64 {
	if p.width != nil {
		return *p.width
	}
	var lo, hi uint64
loop:
	for _, n := range p.data {
		switch n.op {
		case opBRANCH:
			i, j := uint64(maxWidth), uint64(0)
			for _, b := range n.branches {
				w := b.getwidth()
				i = min(i, w[0])
				j = max(j, w[1])
			}
			lo, hi = satAdd(lo, i), satAdd(hi, j)
		case opATOMIC_GROUP, opSUBPATTERN:
			w := n.p.getwidth()
			lo, hi = satAdd(lo, w[0]), satAdd(hi, w[1])
		case opMIN_REPEAT, opMAX_REPEAT, opPOSSESSIVE_REPEAT:
			w := n.p.getwidth()
			lo = satAdd(lo, satMul(w[0], uint64(n.lo)))
			if n.hi == maxRepeat && w[1] != 0 {
				hi = maxWidth
			} else {
				hi = satAdd(hi, satMul(w[1], uint64(n.hi)))
			}
		case opANY, opRANGE, opIN, opLITERAL, opNOT_LITERAL, opCATEGORY:
			lo, hi = satAdd(lo, 1), satAdd(hi, 1)
		case opGROUPREF:
			w := p.state.groupwidths[n.arg]
			lo, hi = satAdd(lo, w[0]), satAdd(hi, w[1])
		case opGROUPREF_EXISTS:
			w := n.yes.getwidth()
			i, j := w[0], w[1]
			if n.no != nil {
				w2 := n.no.getwidth()
				i, j = min(i, w2[0]), max(j, w2[1])
			} else {
				i = 0
			}
			lo, hi = satAdd(lo, i), satAdd(hi, j)
		case opSUCCESS:
			break loop
		}
	}
	p.width = &[2]uint64{lo, hi}
	return *p.width
}

// ---------- токенизатор ----------

type tokenizer struct {
	str   []rune
	index int
	next  []rune // nil – конец; один символ или «\» с символом
}

func newTokenizer(s []rune) (*tokenizer, *Error) {
	t := &tokenizer{str: s}
	return t, t.advance()
}

func (t *tokenizer) advance() *Error {
	i := t.index
	if i >= len(t.str) {
		t.next = nil
		return nil
	}
	n := 1
	if t.str[i] == '\\' {
		if i+1 >= len(t.str) {
			return newError("bad escape (end of pattern)", t.str, len(t.str)-1)
		}
		n = 2
	}
	t.index = i + n
	t.next = t.str[i : i+n]
	return nil
}

func (t *tokenizer) isNext(c rune) bool { return len(t.next) == 1 && t.next[0] == c }

func (t *tokenizer) match(c rune) (bool, *Error) {
	if t.isNext(c) {
		return true, t.advance()
	}
	return false, nil
}

func (t *tokenizer) get() ([]rune, *Error) {
	this := t.next
	return this, t.advance()
}

func (t *tokenizer) getwhile(n int, set string) (string, *Error) {
	var b strings.Builder
	for range n {
		if len(t.next) != 1 || !strings.ContainsRune(set, t.next[0]) {
			break
		}
		b.WriteRune(t.next[0])
		if err := t.advance(); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

func (t *tokenizer) getuntil(term rune, name string) ([]rune, *Error) {
	var res []rune
	for {
		c := t.next
		if err := t.advance(); err != nil {
			return nil, err
		}
		if c == nil {
			if len(res) == 0 {
				return nil, t.error("missing "+name, 0)
			}
			return nil, t.error(fmt.Sprintf("missing %c, unterminated name", term), len(res))
		}
		if len(c) == 1 && c[0] == term {
			if len(res) == 0 {
				return nil, t.error("missing "+name, 1)
			}
			break
		}
		res = append(res, c...)
	}
	return res, nil
}

func (t *tokenizer) tell() int { return t.index - len(t.next) }

func (t *tokenizer) seek(i int) *Error {
	t.index = i
	return t.advance()
}

func (t *tokenizer) error(msg string, offset int) *Error {
	return newError(msg, t.str, t.tell()-offset)
}

func (t *tokenizer) checkgroupname(name []rune, offset int) *Error {
	if !isIdentifier(name) {
		return t.error("bad character in group name "+reprStr(string(name)), len(name)+offset)
	}
	return nil
}

const (
	specialChars = ".\\[{()*+?^$|"
	digits       = "0123456789"
	octDigits    = "01234567"
	hexDigits    = "0123456789abcdefABCDEF"
	whitespace   = " \t\n\r\v\f"
)

func isASCIILetter(c rune) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func isTok(t []rune, c rune) bool { return len(t) == 1 && t[0] == c }

func inSet(t []rune, set string) bool { return len(t) == 1 && strings.ContainsRune(set, t[0]) }

func escapes(e []rune) (node, bool) {
	if len(e) != 2 {
		return node{}, false
	}
	switch e[1] {
	case 'a':
		return node{op: opLITERAL, arg: 7}, true
	case 'b':
		return node{op: opLITERAL, arg: 8}, true
	case 'f':
		return node{op: opLITERAL, arg: 12}, true
	case 'n':
		return node{op: opLITERAL, arg: 10}, true
	case 'r':
		return node{op: opLITERAL, arg: 13}, true
	case 't':
		return node{op: opLITERAL, arg: 9}, true
	case 'v':
		return node{op: opLITERAL, arg: 11}, true
	case '\\':
		return node{op: opLITERAL, arg: '\\'}, true
	}
	return node{}, false
}

func categories(e []rune) (node, bool) {
	if len(e) != 2 {
		return node{}, false
	}
	in := func(c uint32) node { return node{op: opIN, set: []node{{op: opCATEGORY, arg: c}}} }
	switch e[1] {
	case 'A':
		return node{op: opAT, arg: atBEGINNING_STRING}, true
	case 'b':
		return node{op: opAT, arg: atBOUNDARY}, true
	case 'B':
		return node{op: opAT, arg: atNON_BOUNDARY}, true
	case 'd':
		return in(chDIGIT), true
	case 'D':
		return in(chNOT_DIGIT), true
	case 's':
		return in(chSPACE), true
	case 'S':
		return in(chNOT_SPACE), true
	case 'w':
		return in(chWORD), true
	case 'W':
		return in(chNOT_WORD), true
	case 'Z':
		return node{op: opAT, arg: atEND_STRING}, true
	}
	return node{}, false
}

// hexEscape – \xhh, \uhhhh, \Uhhhhhhhh (общая часть _escape и _class_escape); ok=false – не этот вид.
func hexEscape(src *tokenizer, escape []rune) (node, bool, *Error) {
	var n int
	switch escape[1] {
	case 'x':
		n = 2
	case 'u':
		n = 4
	case 'U':
		n = 8
	default:
		return node{}, false, nil
	}
	h, err := src.getwhile(n, hexDigits)
	if err != nil {
		return node{}, true, err
	}
	esc := string(escape) + h
	if len(h) != n {
		return node{}, true, src.error("incomplete escape "+esc, utf8.RuneCountInString(esc))
	}
	v, _ := strconv.ParseUint(h, 16, 32)
	if v > unicode.MaxRune {
		// chr(c) – ValueError, а он даёт «bad escape» с полным экранированием
		return node{}, true, src.error("bad escape "+esc, utf8.RuneCountInString(esc))
	}
	return node{op: opLITERAL, arg: uint32(v)}, true, nil
}

func namedEscape(src *tokenizer) (node, *Error) {
	ok, err := src.match('{')
	if err != nil {
		return node{}, err
	}
	if !ok {
		return node{}, src.error("missing {", 0)
	}
	name, err := src.getuntil('}', "character name")
	if err != nil {
		return node{}, err
	}
	c, found := lookupName(string(name))
	if !found {
		return node{}, src.error("undefined character name "+reprStr(string(name)), len(name)+len(`\N{}`))
	}
	return node{op: opLITERAL, arg: uint32(c)}, nil
}

// classEscape – _class_escape: экранирование внутри [...].
func classEscape(src *tokenizer, escape []rune) (node, *Error) {
	if code, ok := escapes(escape); ok {
		return code, nil
	}
	if code, ok := categories(escape); ok && code.op == opIN {
		return code, nil
	}
	c := escape[1]
	if code, ok, err := hexEscape(src, escape); ok {
		return code, err
	}
	switch {
	case c == 'N':
		return namedEscape(src)
	case strings.ContainsRune(octDigits, c):
		o, err := src.getwhile(2, octDigits)
		if err != nil {
			return node{}, err
		}
		esc := string(escape) + o
		v, _ := strconv.ParseUint(esc[1:], 8, 32)
		if v > 0o377 {
			return node{}, src.error(fmt.Sprintf("octal escape value %s outside of range 0-0o377", esc),
				utf8.RuneCountInString(esc))
		}
		return node{op: opLITERAL, arg: uint32(v)}, nil
	case strings.ContainsRune(digits, c):
		return node{}, src.error("bad escape "+string(escape), len(escape))
	}
	if isASCIILetter(c) {
		return node{}, src.error("bad escape "+string(escape), len(escape))
	}
	return node{op: opLITERAL, arg: uint32(c)}, nil
}

// escape – _escape: экранирование вне класса.
func escapeNode(src *tokenizer, escape []rune, state *parseState) (node, *Error) {
	if code, ok := categories(escape); ok {
		return code, nil
	}
	if code, ok := escapes(escape); ok {
		return code, nil
	}
	c := escape[1]
	if code, ok, err := hexEscape(src, escape); ok {
		return code, err
	}
	switch {
	case c == 'N':
		return namedEscape(src)
	case c == '0':
		o, err := src.getwhile(2, octDigits)
		if err != nil {
			return node{}, err
		}
		v, _ := strconv.ParseUint("0"+o, 8, 32)
		return node{op: opLITERAL, arg: uint32(v)}, nil
	case strings.ContainsRune(digits, c):
		esc := string(escape)
		if inSet(src.next, digits) {
			d, err := src.get()
			if err != nil {
				return node{}, err
			}
			esc += string(d)
			if strings.ContainsRune(octDigits, rune(esc[1])) && strings.ContainsRune(octDigits, rune(esc[2])) &&
				inSet(src.next, octDigits) {
				d, err := src.get()
				if err != nil {
					return node{}, err
				}
				esc += string(d)
				v, _ := strconv.ParseUint(esc[1:], 8, 32)
				if v > 0o377 {
					return node{}, src.error(fmt.Sprintf("octal escape value %s outside of range 0-0o377", esc),
						len(esc))
				}
				return node{op: opLITERAL, arg: uint32(v)}, nil
			}
		}
		group, _ := strconv.Atoi(esc[1:])
		if group < state.groups() {
			if !state.checkgroup(group) {
				return node{}, src.error("cannot refer to an open group", len(esc))
			}
			if err := state.checklookbehindgroup(group, src); err != nil {
				return node{}, err
			}
			return node{op: opGROUPREF, arg: uint32(group)}, nil
		}
		return node{}, src.error(fmt.Sprintf("invalid group reference %d", group), len(esc)-1)
	}
	if isASCIILetter(c) {
		return node{}, src.error("bad escape "+string(escape), len(escape))
	}
	return node{op: opLITERAL, arg: uint32(c)}, nil
}

func uniq(items []node) []node {
	var out []node
	for _, it := range items {
		dup := false
		for _, o := range out {
			if o.eq(it) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, it)
		}
	}
	return out
}

// parseSub – _parse_sub: альтернатива a|b|c.
func parseSub(src *tokenizer, state *parseState, verbose bool, nested int) (*subPattern, *Error) {
	var items []*subPattern
	for {
		item, err := parse(src, state, verbose, nested+1, nested == 0 && len(items) == 0)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
		ok, err := src.match('|')
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		if nested == 0 {
			verbose = state.flags&fVERBOSE != 0
		}
	}
	if len(items) == 1 {
		return items[0], nil
	}
	sub := &subPattern{state: state}
	// общий префикс всех ветвей – вынести из ветвления
	for {
		var prefix *node
		common := true
		for _, it := range items {
			if len(it.data) == 0 {
				common = false
				break
			}
			if prefix == nil {
				prefix = &it.data[0]
			} else if !it.data[0].eq(*prefix) {
				common = false
				break
			}
		}
		if !common {
			break
		}
		pfx := *prefix
		for _, it := range items {
			it.data = it.data[1:]
		}
		sub.data = append(sub.data, pfx)
	}
	// ветви из одного символа или класса – класс
	var set []node
	ok := true
	for _, it := range items {
		if len(it.data) != 1 {
			ok = false
			break
		}
		n := it.data[0]
		if n.op == opLITERAL {
			set = append(set, n)
		} else if n.op == opIN && n.set[0].op != opNEGATE {
			set = append(set, n.set...)
		} else {
			ok = false
			break
		}
	}
	if ok {
		sub.data = append(sub.data, node{op: opIN, set: uniq(set)})
		return sub, nil
	}
	sub.data = append(sub.data, node{op: opBRANCH, branches: items})
	return sub, nil
}

// parse – _parse: последовательность.
func parse(src *tokenizer, state *parseState, verbose bool, nested int, first bool) (*subPattern, *Error) {
	sub := &subPattern{state: state}
	for {
		this := src.next
		if this == nil {
			break
		}
		if isTok(this, '|') || isTok(this, ')') {
			break
		}
		if err := src.advance(); err != nil {
			return nil, err
		}
		if verbose {
			if inSet(this, whitespace) {
				continue
			}
			if isTok(this, '#') {
				for {
					t, err := src.get()
					if err != nil {
						return nil, err
					}
					if t == nil || isTok(t, '\n') {
						break
					}
				}
				continue
			}
		}
		switch {
		case this[0] == '\\':
			code, err := escapeNode(src, this, state)
			if err != nil {
				return nil, err
			}
			sub.data = append(sub.data, code)

		case !strings.ContainsRune(specialChars, this[0]):
			sub.data = append(sub.data, node{op: opLITERAL, arg: uint32(this[0])})

		case this[0] == '[':
			here := src.tell() - 1
			var set []node
			negate, err := src.match('^')
			if err != nil {
				return nil, err
			}
			for {
				t, err := src.get()
				if err != nil {
					return nil, err
				}
				if t == nil {
					return nil, src.error("unterminated character set", src.tell()-here)
				}
				if isTok(t, ']') && len(set) > 0 {
					break
				}
				var code1 node
				if t[0] == '\\' {
					if code1, err = classEscape(src, t); err != nil {
						return nil, err
					}
				} else {
					code1 = node{op: opLITERAL, arg: uint32(t[0])}
				}
				dash, err := src.match('-')
				if err != nil {
					return nil, err
				}
				if dash {
					that, err := src.get()
					if err != nil {
						return nil, err
					}
					if that == nil {
						return nil, src.error("unterminated character set", src.tell()-here)
					}
					if isTok(that, ']') {
						if code1.op == opIN {
							code1 = code1.set[0]
						}
						set = append(set, code1, node{op: opLITERAL, arg: '-'})
						break
					}
					var code2 node
					if that[0] == '\\' {
						if code2, err = classEscape(src, that); err != nil {
							return nil, err
						}
					} else {
						code2 = node{op: opLITERAL, arg: uint32(that[0])}
					}
					msg := fmt.Sprintf("bad character range %s-%s", string(t), string(that))
					if code1.op != opLITERAL || code2.op != opLITERAL || code2.arg < code1.arg {
						return nil, src.error(msg, len(t)+1+len(that))
					}
					set = append(set, node{op: opRANGE, lo: code1.arg, hi: code2.arg})
				} else {
					if code1.op == opIN {
						code1 = code1.set[0]
					}
					set = append(set, code1)
				}
			}
			set = uniq(set)
			if len(set) == 1 && set[0].op == opLITERAL {
				if negate {
					sub.data = append(sub.data, node{op: opNOT_LITERAL, arg: set[0].arg})
				} else {
					sub.data = append(sub.data, set[0])
				}
			} else {
				if negate {
					set = append([]node{{op: opNEGATE}}, set...)
				}
				sub.data = append(sub.data, node{op: opIN, set: set})
			}

		case strings.ContainsRune("*+?{", this[0]):
			here := src.tell()
			var lo, hi uint32
			switch this[0] {
			case '?':
				lo, hi = 0, 1
			case '*':
				lo, hi = 0, maxRepeat
			case '+':
				lo, hi = 1, maxRepeat
			case '{':
				if isTok(src.next, '}') {
					sub.data = append(sub.data, node{op: opLITERAL, arg: '{'})
					continue
				}
				lo, hi = 0, maxRepeat
				var los, his string
				for inSet(src.next, digits) {
					d, err := src.get()
					if err != nil {
						return nil, err
					}
					los += string(d)
				}
				comma, err := src.match(',')
				if err != nil {
					return nil, err
				}
				if comma {
					for inSet(src.next, digits) {
						d, err := src.get()
						if err != nil {
							return nil, err
						}
						his += string(d)
					}
				} else {
					his = los
				}
				closed, err := src.match('}')
				if err != nil {
					return nil, err
				}
				if !closed {
					sub.data = append(sub.data, node{op: opLITERAL, arg: '{'})
					if err := src.seek(here); err != nil {
						return nil, err
					}
					continue
				}
				if los != "" {
					v, ok := repeatNumber(los)
					if !ok {
						return nil, &Error{Kind: "OverflowError", Msg: "the repetition number is too large",
							Pos: -1, text: "the repetition number is too large"}
					}
					lo = v
				}
				if his != "" {
					v, ok := repeatNumber(his)
					if !ok {
						return nil, &Error{Kind: "OverflowError", Msg: "the repetition number is too large",
							Pos: -1, text: "the repetition number is too large"}
					}
					hi = v
					if hi < lo {
						return nil, src.error("min repeat greater than max repeat", src.tell()-here)
					}
				}
			}
			var item *subPattern
			if len(sub.data) > 0 {
				item = &subPattern{state: state, data: []node{sub.data[len(sub.data)-1]}}
			}
			if item == nil || item.data[0].op == opAT {
				return nil, src.error("nothing to repeat", src.tell()-here+len(this))
			}
			if op := item.data[0].op; op == opMIN_REPEAT || op == opMAX_REPEAT || op == opPOSSESSIVE_REPEAT {
				return nil, src.error("multiple repeat", src.tell()-here+len(this))
			}
			if n := item.data[0]; n.op == opSUBPATTERN && n.group == 0 && n.add == 0 && n.del == 0 {
				item = n.p
			}
			rep := node{lo: lo, hi: hi, p: item}
			lazy, err := src.match('?')
			if err != nil {
				return nil, err
			}
			if lazy {
				rep.op = opMIN_REPEAT
			} else {
				poss, err := src.match('+')
				if err != nil {
					return nil, err
				}
				if poss {
					rep.op = opPOSSESSIVE_REPEAT
				} else {
					rep.op = opMAX_REPEAT
				}
			}
			sub.data[len(sub.data)-1] = rep

		case this[0] == '.':
			sub.data = append(sub.data, node{op: opANY})

		case this[0] == '(':
			start := src.tell() - 1
			capture, atomic := true, false
			var name []rune
			named := false
			addFlags, delFlags := 0, 0
			q, err := src.match('?')
			if err != nil {
				return nil, err
			}
			if q {
				char, err := src.get()
				if err != nil {
					return nil, err
				}
				if char == nil {
					return nil, src.error("unexpected end of pattern", 0)
				}
				switch {
				case isTok(char, 'P'):
					lt, err := src.match('<')
					if err != nil {
						return nil, err
					}
					eq := false
					if !lt {
						if eq, err = src.match('='); err != nil {
							return nil, err
						}
					}
					switch {
					case lt:
						if name, err = src.getuntil('>', "group name"); err != nil {
							return nil, err
						}
						if err := src.checkgroupname(name, 1); err != nil {
							return nil, err
						}
						named = true
					case eq:
						if name, err = src.getuntil(')', "group name"); err != nil {
							return nil, err
						}
						if err := src.checkgroupname(name, 1); err != nil {
							return nil, err
						}
						gid, ok := state.groupdict[string(name)]
						if !ok {
							return nil, src.error("unknown group name "+reprStr(string(name)), len(name)+1)
						}
						if !state.checkgroup(gid) {
							return nil, src.error("cannot refer to an open group", len(name)+1)
						}
						if err := state.checklookbehindgroup(gid, src); err != nil {
							return nil, err
						}
						sub.data = append(sub.data, node{op: opGROUPREF, arg: uint32(gid)})
						continue
					default:
						c2, err := src.get()
						if err != nil {
							return nil, err
						}
						if c2 == nil {
							return nil, src.error("unexpected end of pattern", 0)
						}
						return nil, src.error("unknown extension ?P"+string(c2), len(c2)+2)
					}
				case isTok(char, ':'):
					capture = false
				case isTok(char, '#'):
					for {
						if src.next == nil {
							return nil, src.error("missing ), unterminated comment", src.tell()-start)
						}
						t, err := src.get()
						if err != nil {
							return nil, err
						}
						if isTok(t, ')') {
							break
						}
					}
					continue
				case inSet(char, "=!<"):
					dir := 1
					lookbehindgroups := -2 // «не задано»: только для просмотра назад
					if isTok(char, '<') {
						if char, err = src.get(); err != nil {
							return nil, err
						}
						if char == nil {
							return nil, src.error("unexpected end of pattern", 0)
						}
						if !inSet(char, "=!") {
							return nil, src.error("unknown extension ?<"+string(char), len(char)+2)
						}
						dir = -1
						lookbehindgroups = state.lookbehindgroups
						if lookbehindgroups < 0 {
							state.lookbehindgroups = state.groups()
						}
					}
					p, err := parseSub(src, state, verbose, nested+1)
					if err != nil {
						return nil, err
					}
					if dir < 0 && lookbehindgroups < 0 {
						state.lookbehindgroups = -1
					}
					closed, err := src.match(')')
					if err != nil {
						return nil, err
					}
					if !closed {
						return nil, src.error("missing ), unterminated subpattern", src.tell()-start)
					}
					switch {
					case isTok(char, '='):
						sub.data = append(sub.data, node{op: opASSERT, dir: dir, p: p})
					case len(p.data) > 0:
						sub.data = append(sub.data, node{op: opASSERT_NOT, dir: dir, p: p})
					default:
						sub.data = append(sub.data, node{op: opFAILURE})
					}
					continue
				case isTok(char, '('):
					condname, err := src.getuntil(')', "group name")
					if err != nil {
						return nil, err
					}
					var condgroup int
					if !isASCIIDecimal(condname) {
						if err := src.checkgroupname(condname, 1); err != nil {
							return nil, err
						}
						g, ok := state.groupdict[string(condname)]
						if !ok {
							return nil, src.error("unknown group name "+reprStr(string(condname)), len(condname)+1)
						}
						condgroup = g
					} else {
						g, ok := decimalValue(condname)
						if ok && g == 0 {
							return nil, src.error("bad group number", len(condname)+1)
						}
						if !ok || g >= maxGroups {
							return nil, src.error(fmt.Sprintf("invalid group reference %s", string(condname)),
								len(condname)+1)
						}
						condgroup = g
						if _, seen := state.grouprefpos[condgroup]; !seen {
							state.grouprefpos[condgroup] = src.tell() - len(condname) - 1
							state.grouprefOrder = append(state.grouprefOrder, condgroup)
						}
					}
					if err := state.checklookbehindgroup(condgroup, src); err != nil {
						return nil, err
					}
					yes, err := parse(src, state, verbose, nested+1, false)
					if err != nil {
						return nil, err
					}
					var no *subPattern
					bar, err := src.match('|')
					if err != nil {
						return nil, err
					}
					if bar {
						if no, err = parse(src, state, verbose, nested+1, false); err != nil {
							return nil, err
						}
						if isTok(src.next, '|') {
							return nil, src.error("conditional backref with more than two branches", 0)
						}
					}
					closed, err := src.match(')')
					if err != nil {
						return nil, err
					}
					if !closed {
						return nil, src.error("missing ), unterminated subpattern", src.tell()-start)
					}
					sub.data = append(sub.data, node{op: opGROUPREF_EXISTS, group: condgroup, yes: yes, no: no})
					continue
				case isTok(char, '>'):
					capture, atomic = false, true
				case inSet(char, "iLmsxau-"):
					add, del, global, err := parseFlags(src, state, char[0])
					if err != nil {
						return nil, err
					}
					if global {
						if !first || len(sub.data) > 0 {
							return nil, src.error("global flags not at the start of the expression",
								src.tell()-start)
						}
						verbose = state.flags&fVERBOSE != 0
						continue
					}
					addFlags, delFlags = add, del
					capture = false
				default:
					return nil, src.error("unknown extension ?"+string(char), len(char)+1)
				}
			}
			group := 0
			if capture {
				g, msg := state.opengroup(string(name), named)
				if msg != "" {
					return nil, src.error(msg, len(name)+1)
				}
				group = g
			}
			subVerbose := (verbose || addFlags&fVERBOSE != 0) && delFlags&fVERBOSE == 0
			p, err := parseSub(src, state, subVerbose, nested+1)
			if err != nil {
				return nil, err
			}
			closed, err := src.match(')')
			if err != nil {
				return nil, err
			}
			if !closed {
				return nil, src.error("missing ), unterminated subpattern", src.tell()-start)
			}
			if group != 0 {
				state.closegroup(group, p)
			}
			if atomic {
				sub.data = append(sub.data, node{op: opATOMIC_GROUP, p: p})
			} else {
				sub.data = append(sub.data, node{op: opSUBPATTERN, group: group, add: addFlags, del: delFlags, p: p})
			}

		case this[0] == '^':
			sub.data = append(sub.data, node{op: opAT, arg: atBEGINNING})

		case this[0] == '$':
			sub.data = append(sub.data, node{op: opAT, arg: atEND})
		}
	}
	// распаковать незахватывающие группы без флагов
	for i := len(sub.data) - 1; i >= 0; i-- {
		n := sub.data[i]
		if n.op == opSUBPATTERN && n.group == 0 && n.add == 0 && n.del == 0 {
			rest := append([]node{}, sub.data[i+1:]...)
			sub.data = append(append(sub.data[:i], n.p.data...), rest...)
		}
	}
	return sub, nil
}

func repeatNumber(s string) (uint32, bool) {
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil || v >= maxRepeat {
		return 0, false
	}
	return uint32(v), true
}

func isASCIIDecimal(s []rune) bool {
	if len(s) == 0 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func decimalValue(s []rune) (int, bool) {
	v, err := strconv.ParseUint(string(s), 10, 64)
	if err != nil || v > math.MaxInt32 {
		return 0, false
	}
	return int(v), true
}

var flagBits = map[rune]int{'i': fIGNORECASE, 'L': fLOCALE, 'm': fMULTILINE, 's': fDOTALL, 'x': fVERBOSE,
	'a': fASCII, 'u': fUNICODE}

// parseFlags – _parse_flags: global – (?flags) без двоеточия (флаги – в state.flags).
func parseFlags(src *tokenizer, state *parseState, char rune) (add, del int, global bool, e *Error) {
	if char != '-' {
		for {
			flag := flagBits[char]
			if char == 'L' {
				return 0, 0, false, src.error("bad inline flags: cannot use 'L' flag with a str pattern", 0)
			}
			add |= flag
			if flag&typeFlags != 0 && add&typeFlags != flag {
				return 0, 0, false, src.error("bad inline flags: flags 'a', 'u' and 'L' are incompatible", 0)
			}
			t, err := src.get()
			if err != nil {
				return 0, 0, false, err
			}
			if t == nil {
				return 0, 0, false, src.error("missing -, : or )", 0)
			}
			if inSet(t, ")-:") {
				char = t[0]
				break
			}
			if !inSet(t, "iLmsxau") {
				msg := "missing -, : or )"
				if isAlpha(t) {
					msg = "unknown flag"
				}
				return 0, 0, false, src.error(msg, len(t))
			}
			char = t[0]
		}
	}
	if char == ')' {
		state.flags |= add
		return 0, 0, true, nil
	}
	if add&globalFlags != 0 {
		return 0, 0, false, src.error("bad inline flags: cannot turn on global flag", 1)
	}
	if char == '-' {
		t, err := src.get()
		if err != nil {
			return 0, 0, false, err
		}
		if t == nil {
			return 0, 0, false, src.error("missing flag", 0)
		}
		if !inSet(t, "iLmsxau") {
			msg := "missing flag"
			if isAlpha(t) {
				msg = "unknown flag"
			}
			return 0, 0, false, src.error(msg, len(t))
		}
		char = t[0]
		for {
			flag := flagBits[char]
			if flag&typeFlags != 0 {
				return 0, 0, false, src.error("bad inline flags: cannot turn off flags 'a', 'u' and 'L'", 0)
			}
			del |= flag
			t, err := src.get()
			if err != nil {
				return 0, 0, false, err
			}
			if t == nil {
				return 0, 0, false, src.error("missing :", 0)
			}
			if isTok(t, ':') {
				break
			}
			if !inSet(t, "iLmsxau") {
				msg := "missing :"
				if isAlpha(t) {
					msg = "unknown flag"
				}
				return 0, 0, false, src.error(msg, len(t))
			}
			char = t[0]
		}
	}
	if del&globalFlags != 0 {
		return 0, 0, false, src.error("bad inline flags: cannot turn off global flag", 1)
	}
	if add&del != 0 {
		return 0, 0, false, src.error("bad inline flags: flag turned on and off", 1)
	}
	return add, del, false, nil
}

// isAlpha – str.isalpha() токена (один символ или «\» с символом: «\» – не буква).
func isAlpha(t []rune) bool {
	for _, c := range t {
		if !unicode.IsLetter(c) {
			return false
		}
	}
	return len(t) > 0
}

// parsePattern – parse(): дерево и состояние (флаги, группы).
func parsePattern(pattern string, flags int) (*subPattern, *Error) {
	rs := []rune(pattern)
	src, err := newTokenizer(rs)
	if err != nil {
		return nil, err
	}
	state := newParseState()
	state.flags = flags
	p, err := parseSub(src, state, flags&fVERBOSE != 0, 0)
	if err != nil {
		return nil, err
	}
	// fix_flags для str
	if p.state.flags&fLOCALE != 0 {
		return nil, &Error{Kind: "ValueError", Msg: "cannot use LOCALE flag with a str pattern", Pos: -1,
			text: "cannot use LOCALE flag with a str pattern"}
	}
	if p.state.flags&fASCII == 0 {
		p.state.flags |= fUNICODE
	} else if p.state.flags&fUNICODE != 0 {
		return nil, &Error{Kind: "ValueError", Msg: "ASCII and UNICODE flags are incompatible", Pos: -1,
			text: "ASCII and UNICODE flags are incompatible"}
	}
	if src.next != nil {
		return nil, src.error("unbalanced parenthesis", 0)
	}
	for _, g := range p.state.grouprefOrder {
		if g >= p.state.groups() {
			return nil, newError(fmt.Sprintf("invalid group reference %d", g), rs, p.state.grouprefpos[g])
		}
	}
	return p, nil
}

// reprStr – repr(str) Python (имена групп в сообщениях об ошибках).
func reprStr(s string) string {
	q := byte('\'')
	if strings.IndexByte(s, '\'') >= 0 && strings.IndexByte(s, '"') < 0 {
		q = '"'
	}
	var b strings.Builder
	b.WriteByte(q)
	for _, r := range s {
		switch {
		case r == rune(q) || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		case r < utf8.RuneSelf:
			b.WriteRune(r)
		case !unicode.IsPrint(r) || unicode.Is(unicode.Zs, r):
			switch {
			case r <= 0xff:
				fmt.Fprintf(&b, `\x%02x`, r)
			case r <= 0xffff:
				fmt.Fprintf(&b, `\u%04x`, r)
			default:
				fmt.Fprintf(&b, `\U%08x`, r)
			}
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte(q)
	return b.String()
}
