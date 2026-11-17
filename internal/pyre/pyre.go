// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт CPython 3.13 Lib/re/__init__.py и Modules/_sre/sre.c (методы Pattern и Match, findall, finditer, split, sub):
// регулярки с синтаксисом и смыслом модуля re Python (str-шаблоны).
//
// Шаблон разбирается и компилируется в код sre так же, как в Python (parse.go, compile.go), и исполняется портом
// движка sre (sre.go) – с теми же возвратами, группами, lastindex и правилом пустых совпадений 3.7+. Где шаблон
// выразим в regexp stdlib с тем же результатом, поиск идёт через RE2 (fast.go). Позиции в API – байтовые смещения
// строки Go; pos и endpos – тоже байтовые (смещение внутри символа – к следующему символу).
package pyre

import (
	"strings"
	"sync"
)

// Flag – флаги re.
type Flag int

const (
	I Flag = 1 << iota // re.IGNORECASE
	M                  // re.MULTILINE
	S                  // re.DOTALL
	X                  // re.VERBOSE
	A                  // re.ASCII
	U                  // re.UNICODE (для str ничего не меняет)
)

func (f Flag) py() int {
	var p int
	for _, x := range [...]struct {
		f Flag
		p int
	}{{I, fIGNORECASE}, {M, fMULTILINE}, {S, fDOTALL}, {X, fVERBOSE}, {A, fASCII}, {U, fUNICODE}} {
		if f&x.f != 0 {
			p |= x.p
		}
	}
	return p
}

// Regexp – скомпилированный шаблон (re.Pattern).
type Regexp struct {
	pattern string
	flags   Flag
	pyflags int // pattern.flags Python: с флагами из самого шаблона и UNICODE
	code    []uint32
	groups  int
	names   map[string]int
	byNum   []string // номер группы → имя ("" – без имени)
	pool    sync.Pool
	fast    *fastRe // nil – только движок sre
	lead    string  // литерал в начале совпадения после утверждений нулевой ширины (отбор позиций поиска)
	// lineStart – код начинается с (?m)^: поиск пробует только начала строк
	lineStart bool
	first     *runeSet   // набор первого символа (отбор позиций общего случая поиска); nil – нет
	infoSet   *runeSet   // набор первого символа из INFO (SRE_INFO_CHARSET)
	aux       []*auxInfo // подсказки движку по словам кода (first.go), длина – как у code
}

// Compile – re.compile(pattern, flags); ошибка – *Error (re.error с тем же текстом).
func Compile(pattern string, flags Flag) (*Regexp, error) {
	r, err := compile(pattern, flags)
	if err != nil {
		return nil, err
	}
	return r, nil
}

func compile(pattern string, flags Flag) (*Regexp, *Error) {
	pf := flags.py()
	p, err := parsePattern(pattern, pf)
	if err != nil {
		return nil, err
	}
	code, err := compileCode(p, pf)
	if err != nil {
		return nil, err
	}
	r := &Regexp{pattern: pattern, flags: flags, pyflags: pf | p.state.flags, code: code,
		groups: p.state.groups() - 1, names: map[string]int{}}
	r.byNum = make([]string, r.groups+1)
	for _, name := range p.state.groupnames {
		i := p.state.groupdict[name]
		r.names[name] = i
		r.byNum[i] = name
	}
	r.pool.New = func() any { return &state{} }
	r.lead, r.lineStart = leadFilter(code)
	if code[0] == opINFO && code[2]&4 != 0 && code[2]&1 == 0 {
		r.infoSet = newRuneSet(charsetRanges(code, 5))
	} else if r.lead == "" && !r.lineStart && !noHints {
		r.first = firstSet(code)
	}
	if r.aux = buildAux(code); r.aux == nil || noHints {
		r.aux = make([]*auxInfo, len(code))
	}
	r.fast = newFast(p, r)
	return r, nil
}

// MustCompile – Compile с паникой: для шаблонов-констант уровня пакета.
func MustCompile(pattern string, flags Flag) *Regexp {
	r, err := Compile(pattern, flags)
	if err != nil {
		panic(err)
	}
	return r
}

var cache sync.Map // ключ – шаблон и флаги: как кеш re для re.search(r"...", s) по месту

type cacheKey struct {
	p string
	f Flag
}

// Cached – шаблон из кеша (re.match(p, s) и т.п. по месту вызова).
func Cached(pattern string, flags Flag) *Regexp {
	k := cacheKey{pattern, flags}
	if v, ok := cache.Load(k); ok {
		return v.(*Regexp)
	}
	r := MustCompile(pattern, flags)
	v, _ := cache.LoadOrStore(k, r)
	return v.(*Regexp)
}

// Pattern – исходный шаблон.
func (r *Regexp) Pattern() string { return r.pattern }

// Flags – pattern.flags Python (re.UNICODE, флаги из шаблона).
func (r *Regexp) Flags() int { return r.pyflags }

// Groups – число групп (pattern.groups).
func (r *Regexp) Groups() int { return r.groups }

// GroupIndex – номер именованной группы (pattern.groupindex).
func (r *Regexp) GroupIndex(name string) (int, bool) {
	n, ok := r.names[name]
	return n, ok
}

// GroupNames – имена групп в порядке объявления (ключи pattern.groupindex).
func (r *Regexp) GroupNames() []string {
	var out []string
	for i, n := range r.byNum {
		if n != "" && i > 0 {
			out = append(out, n)
		}
	}
	return out
}

func (r *Regexp) state(s string, pos, endpos int) *state {
	st := r.pool.Get().(*state)
	st.init(r, s, pos, endpos)
	return st
}

func (r *Regexp) release(st *state) {
	st.s = ""
	r.pool.Put(st)
}

// ---------- Match ----------

// Match – re.Match: смещения групп – байтовые; -1 – группа не участвовала.
type Match struct {
	re          *Regexp
	s           string
	spans       []int // 2*(groups+1)
	pos, endpos int
	lastindex   int // -1 – None
}

// newMatch – pattern_new_match.
func (r *Regexp) newMatch(st *state) *Match {
	m := &Match{re: r, s: st.s, spans: make([]int, 2*(r.groups+1)), pos: st.pos, endpos: st.endpos,
		lastindex: st.lastindex}
	m.spans[0], m.spans[1] = st.start, st.ptr
	for i, j := 0, 0; i < r.groups; i, j = i+1, j+2 {
		if j+1 <= st.lastmark && st.mark[j] >= 0 && st.mark[j+1] >= 0 {
			a, b := st.mark[j], st.mark[j+1]
			if a > b {
				panic("pyre: The span of capturing group is wrong, please report a bug for the re module.")
			}
			m.spans[j+2], m.spans[j+3] = a, b
		} else {
			m.spans[j+2], m.spans[j+3] = -1, -1
		}
	}
	return m
}

func (m *Match) check(i int) {
	if i < 0 || i > m.re.groups {
		panic("pyre: no such group")
	}
}

// Group – текст группы i ("" – не участвовала; различить – GroupOK).
func (m *Match) Group(i int) string {
	s, _ := m.GroupOK(i)
	return s
}

// GroupOK – текст группы и участвовала ли она (None в Python – false).
func (m *Match) GroupOK(i int) (string, bool) {
	m.check(i)
	a, b := m.spans[2*i], m.spans[2*i+1]
	if a < 0 {
		return "", false
	}
	return m.s[a:b], true
}

// Named – текст именованной группы.
func (m *Match) Named(name string) string {
	s, _ := m.NamedOK(name)
	return s
}

// NamedOK – текст именованной группы и участвовала ли она.
func (m *Match) NamedOK(name string) (string, bool) {
	n, ok := m.re.names[name]
	if !ok {
		panic("pyre: no such group " + name)
	}
	return m.GroupOK(n)
}

// Start, End – байтовые смещения группы i (-1 – не участвовала).
func (m *Match) Start(i int) int { m.check(i); return m.spans[2*i] }
func (m *Match) End(i int) int   { m.check(i); return m.spans[2*i+1] }

// Span – (Start(i), End(i)).
func (m *Match) Span(i int) (int, int) { m.check(i); return m.spans[2*i], m.spans[2*i+1] }

// Groups – тексты групп 1..n (не участвовавшая – "").
func (m *Match) Groups() []string {
	out := make([]string, m.re.groups)
	for i := range out {
		out[i] = m.Group(i + 1)
	}
	return out
}

// LastIndex – m.lastindex: номер последней закрытой группы (0 – None).
func (m *Match) LastIndex() int { return max(m.lastindex, 0) }

// LastGroup – m.lastgroup: имя группы LastIndex ("" – без имени или None).
func (m *Match) LastGroup() string {
	if m.lastindex < 0 || m.lastindex >= len(m.re.byNum) {
		return ""
	}
	return m.re.byNum[m.lastindex]
}

// Pos, EndPos – m.pos, m.endpos (после приведения к границам строки).
func (m *Match) Pos() int    { return m.pos }
func (m *Match) EndPos() int { return m.endpos }

// String – m.string.
func (m *Match) String() string { return m.s }

// Re – m.re.
func (m *Match) Re() *Regexp { return m.re }

// Expand – m.expand(template): подстановка как в sub; ошибка шаблона – паника с *Error (как re.error).
func (m *Match) Expand(template string) string {
	t, err := m.re.Template(template)
	if err != nil {
		panic(err)
	}
	return t.Expand(m)
}

// ---------- поиск ----------

func (r *Regexp) match(s string, pos, endpos int, all bool) *Match {
	st := r.state(s, pos, endpos)
	defer r.release(st)
	st.ptr = st.start
	st.matchAll = all
	if !r.execMatch(st) {
		return nil
	}
	return r.newMatch(st)
}

func (r *Regexp) search(s string, pos, endpos int) *Match {
	st := r.state(s, pos, endpos)
	defer r.release(st)
	if !r.execSearch(st) {
		return nil
	}
	return r.newMatch(st)
}

// Match – re.match: совпадение в начале строки.
func (r *Regexp) Match(s string) *Match { return r.match(s, 0, len(s), false) }

// MatchAt – pattern.match(s, pos): совпадение с байтового смещения pos.
func (r *Regexp) MatchAt(s string, pos int) *Match { return r.match(s, pos, len(s), false) }

// MatchRange – pattern.match(s, pos, endpos).
func (r *Regexp) MatchRange(s string, pos, endpos int) *Match { return r.match(s, pos, endpos, false) }

// FullMatch – re.fullmatch.
func (r *Regexp) FullMatch(s string) *Match { return r.match(s, 0, len(s), true) }

// FullMatchRange – pattern.fullmatch(s, pos, endpos).
func (r *Regexp) FullMatchRange(s string, pos, endpos int) *Match {
	return r.match(s, pos, endpos, true)
}

// Search – re.search.
func (r *Regexp) Search(s string) *Match { return r.search(s, 0, len(s)) }

// SearchAt – pattern.search(s, pos).
func (r *Regexp) SearchAt(s string, pos int) *Match { return r.search(s, pos, len(s)) }

// SearchRange – pattern.search(s, pos, endpos): строка как будто кончается на endpos (отрицательный – 0, как в Python).
func (r *Regexp) SearchRange(s string, pos, endpos int) *Match { return r.search(s, pos, endpos) }

// MatchString – есть ли совпадение где-нибудь (bool(re.search)).
func (r *Regexp) MatchString(s string) bool {
	st := r.state(s, 0, len(s))
	defer r.release(st)
	if r.fast != nil && !noFast {
		if ok, done := r.fast.matchString(st); done {
			return ok
		}
	}
	return st.search() != 0
}

// scan – цикл findall/finditer/split/sub: limit 0 – все, отрицательный – ни одного; после пустого совпадения
// следующее не может быть пустым на том же месте (must_advance).
func (r *Regexp) scan(st *state, limit int, f func(st *state)) int {
	n := 0
	for limit == 0 || n < limit {
		if st.start > st.end {
			break
		}
		st.reset()
		st.ptr = st.start
		if !r.execSearch(st) {
			break
		}
		f(st)
		n++
		st.mustAdvance = st.ptr == st.start
		st.start = st.ptr
	}
	return n
}

// FindIter – re.finditer.
func (r *Regexp) FindIter(s string) []*Match { return r.FindIterRange(s, 0, len(s)) }

// FindIterRange – pattern.finditer(s, pos, endpos).
func (r *Regexp) FindIterRange(s string, pos, endpos int) []*Match {
	st := r.state(s, pos, endpos)
	defer r.release(st)
	var out []*Match
	r.scan(st, 0, func(st *state) { out = append(out, r.newMatch(st)) })
	return out
}

// groupText – state_getslice: текст группы i (не участвовавшая – "" и false).
func groupText(st *state, i int) (string, bool) {
	j := 2 * (i - 1)
	if j >= st.lastmark || st.mark[j] < 0 || st.mark[j+1] < 0 {
		return "", false
	}
	a, b := st.mark[j], st.mark[j+1]
	if a > b {
		panic("pyre: The span of capturing group is wrong, please report a bug for the re module.")
	}
	return st.s[a:b], true
}

// FindAll – re.findall для шаблона без групп или с одной группой: тексты совпадений (группы 1).
func (r *Regexp) FindAll(s string) []string { return r.FindAllRange(s, 0, len(s)) }

// FindAllRange – pattern.findall(s, pos, endpos) без групп или с одной группой.
func (r *Regexp) FindAllRange(s string, pos, endpos int) []string {
	if r.groups > 1 {
		panic("pyre: FindAll с несколькими группами – FindAllGroups")
	}
	st := r.state(s, pos, endpos)
	defer r.release(st)
	var out []string
	r.scan(st, 0, func(st *state) {
		if r.groups == 0 {
			out = append(out, st.s[st.start:st.ptr])
		} else {
			g, _ := groupText(st, 1)
			out = append(out, g)
		}
	})
	return out
}

// FindAllGroups – re.findall для шаблона с группами: кортежи групп (не участвовавшая – "").
func (r *Regexp) FindAllGroups(s string) [][]string { return r.FindAllGroupsRange(s, 0, len(s)) }

// FindAllGroupsRange – pattern.findall(s, pos, endpos) с группами.
func (r *Regexp) FindAllGroupsRange(s string, pos, endpos int) [][]string {
	st := r.state(s, pos, endpos)
	defer r.release(st)
	var out [][]string
	r.scan(st, 0, func(st *state) {
		row := make([]string, r.groups)
		for i := range row {
			row[i], _ = groupText(st, i+1)
		}
		out = append(out, row)
	})
	return out
}

// SubFunc – re.sub с функцией; count 0 – все, отрицательный – ни одной замены.
func (r *Regexp) SubFunc(s string, f func(*Match) string, count int) (string, int) {
	return r.subx(s, count, func(st *state, b *strings.Builder) { b.WriteString(f(r.newMatch(st))) })
}

func (r *Regexp) subx(s string, count int, put func(st *state, b *strings.Builder)) (string, int) {
	st := r.state(s, 0, len(s))
	defer r.release(st)
	var b strings.Builder
	last := 0
	n := r.scan(st, count, func(st *state) {
		b.WriteString(s[last:st.start])
		put(st, &b)
		last = st.ptr
	})
	if n == 0 {
		return s, 0
	}
	b.WriteString(s[last:st.endpos])
	return b.String(), n
}

// Sub – re.sub(pattern, repl, s, count): repl – шаблон Python (\1, \g<1>, \g<имя>, \n, \\); ошибка шаблона –
// паника с *Error (re.error, IndexError).
func (r *Regexp) Sub(repl, s string, count int) string {
	out, _ := r.SubN(repl, s, count)
	return out
}

// SubN – re.subn.
func (r *Regexp) SubN(repl, s string, count int) (string, int) {
	if strings.IndexByte(repl, '\\') < 0 {
		return r.subx(s, count, func(_ *state, b *strings.Builder) { b.WriteString(repl) })
	}
	t, err := r.Template(repl)
	if err != nil {
		panic(err)
	}
	if t.literal() {
		lit := t.lits[0]
		return r.subx(s, count, func(_ *state, b *strings.Builder) { b.WriteString(lit) })
	}
	return r.subx(s, count, func(st *state, b *strings.Builder) { t.expandState(st, b) })
}

// Split – re.split: группы шаблона – тоже в результат (не участвовавшая – ""); maxsplit 0 – все, отрицательный –
// без разбиения.
func (r *Regexp) Split(s string, maxsplit int) []string {
	out, _ := r.SplitOK(s, maxsplit)
	return out
}

// SplitOK – Split и признак для каждого куска: false – группа не участвовала (None в Python).
func (r *Regexp) SplitOK(s string, maxsplit int) ([]string, []bool) {
	st := r.state(s, 0, len(s))
	defer r.release(st)
	var out []string
	var ok []bool
	last := 0
	r.scan(st, maxsplit, func(st *state) {
		out = append(out, s[last:st.start])
		ok = append(ok, true)
		for i := 1; i <= r.groups; i++ {
			g, in := groupText(st, i)
			out = append(out, g)
			ok = append(ok, in)
		}
		last = st.ptr
	})
	return append(out, s[last:st.endpos]), append(ok, true)
}

// Escape – re.escape Python 3.7+: экранируются только спецсимволы.
func Escape(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c < 128 && strings.IndexByte("()[]{}?*+-|^$\\.&~# \t\n\r\v\f", byte(c)) >= 0 {
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	return b.String()
}

// ---------- исполнение: RE2 или движок sre ----------

// execMatch – SRE(match) с toplevel: st.start – начало, st.ptr – конец, метки групп – в st.
func (r *Regexp) execMatch(st *state) bool {
	if r.fast != nil && !noFast {
		if ok, done := r.fast.match(st); done {
			return ok
		}
	}
	return st.match(0, true) != 0
}

// execSearch – SRE(search).
func (r *Regexp) execSearch(st *state) bool {
	if r.fast != nil && !noFast {
		if ok, done := r.fast.search(st); done {
			return ok
		}
	}
	return st.search() != 0
}
