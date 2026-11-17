// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/values.py: текст запроса (_Query, _Part) – пакеты, части ОБЪЕДИНИТЬ, временные таблицы → типы
// объектов в колонках результата.
package flows

import (
	"strings"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	vqSelect = pyre.MustCompile(`(?<![\w.&])(?:ВЫБРАТЬ|SELECT)(?!\w)`, pyre.I)
	vqFrom   = pyre.MustCompile(`(?<![\w.&])(?:ИЗ|FROM)(?!\w)`, pyre.I)
	vqInto   = pyre.MustCompile(`(?<![\w.&])(?:ПОМЕСТИТЬ|INTO)\s+(\w+)`, pyre.I)
	vqWhere  = pyre.MustCompile(`(?<![\w.&])(?:ГДЕ|WHERE)(?!\w)`, pyre.I)
	vqClause = pyre.MustCompile(`(?<![\w.&])(?:ГДЕ|WHERE|СГРУППИРОВАТЬ|GROUP|ИМЕЮЩИЕ|HAVING|УПОРЯДОЧИТЬ|ORDER|ИТОГИ|TOTALS|`+
		`ДЛЯ\s+ИЗМЕНЕНИЯ|FOR\s+UPDATE|ИНДЕКСИРОВАТЬ|INDEX)(?!\w)`, pyre.I)
	vqMods    = pyre.MustCompile(`\s*(?:(?:РАЗЛИЧНЫЕ|DISTINCT|РАЗРЕШЕННЫЕ|ALLOWED|(?:ПЕРВЫЕ|TOP)\s+\d+)\s+)*`, pyre.I)
	vqAlias   = pyre.MustCompile(`\s(?:КАК|AS)\s+(\w+)\s*$`, pyre.I)
	vqAs      = pyre.MustCompile(`(?<![\w.&])(?:КАК|AS)\s+(\w+)`, pyre.I)
	vqComma   = pyre.MustCompile(`,`, 0)
	vqDotted  = pyre.MustCompile(`\s*\w+(?:\.\w+)+\s*`, 0)
	vqSrcName = pyre.MustCompile(`([\w.]+)\s*$`, 0)
	vqSemi    = pyre.MustCompile(`;`, 0)
	vqUnion   = pyre.MustCompile(`(?<![\w.&])(?:ОБЪЕДИНИТЬ|UNION)(?:\s+(?:ВСЕ|ALL))?(?!\w)`, pyre.I)
	vqRef     = pyre.MustCompile(`(?<![\w.&])(\w+)\.(\w+)(?:\.(\w+))?`, 0)
	vqCast    = pyre.MustCompile(`\s*(?:ВЫРАЗИТЬ|CAST)\s*\((.*)\s(?:КАК|AS)\s+([\w.]+)\s*(?:\([\d\s,]*\))?\s*\)\s*`,
		pyre.I|pyre.S)
	vqValue   = pyre.MustCompile(`\s*(?:ЗНАЧЕНИЕ|VALUE)\s*\(\s*(\w+)\.(\w+)\.\w+\s*\)\s*`, pyre.I)
	vqLiteral = pyre.MustCompile(`\s*(?:-?\d+(?:\.\d+)?|ИСТИНА|ЛОЖЬ|TRUE|FALSE|НЕОПРЕДЕЛЕНО|UNDEFINED|NULL|`+
		`(?:ДАТАВРЕМЯ|DATETIME)\s*\([\d\s,]*\))?\s*`, pyre.I)
	vqWhen    = pyre.MustCompile(`(?<![\w.&])(?:КОГДА|WHEN)(?!\w).*?(?<![\w.&])(?:ТОГДА|THEN)(?!\w)`, pyre.I|pyre.S)
	vqStrCmnt = pyre.MustCompile(`"[^"]*"|//[^\n]*`, 0)
)

// vqDepths – _depths: глубина скобок на каждой позиции текста (скобка – снаружи); по байтам – у байтов символа одна
// глубина, позиции совпадений pyre – байтовые.
func vqDepths(text string) []int32 {
	out, d := make([]int32, len(text)), int32(0)
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c == ')' {
			d = max(0, d-1)
		}
		out[i] = d
		if c == '(' {
			d++
		}
	}
	return out
}

func vqDepthAt(dd []int32, i int) int32 {
	if i >= len(dd) {
		panic(valFail{valIndexError()})
	}
	return dd[i]
}

// vqTop – первое совпадение rx вне скобок | nil.
func vqTop(rx *pyre.Regexp, src string, dd []int32) *pyre.Match {
	for p := 0; p <= len(src); {
		m := rx.SearchAt(src, p)
		if m == nil {
			return nil
		}
		if vqDepthAt(dd, m.Start(0)) == 0 {
			return m
		}
		if m.End(0) > m.Start(0) {
			p = m.End(0)
		} else {
			p = m.End(0) + 1
		}
	}
	return nil
}

// vqSplit – _split: части текста между совпадениями rx вне скобок.
func vqSplit(text string, rx *pyre.Regexp) []string {
	d, start := vqDepths(text), 0
	var out []string
	for _, m := range rx.FindIter(text) {
		if vqDepthAt(d, m.Start(0)) == 0 {
			out = append(out, text[start:m.Start(0)])
			start = m.End(0)
		}
	}
	return append(out, text[start:])
}

// vqSource – источник части ИЗ: ("table", вид, имя, табличная часть) | ("temp", имя) | ("nest", текст).
type vqSource struct {
	kind              string // table, temp, nest
	tkind, name, part string // table: вид, имя как в тексте, табличная часть или виртуальная таблица ("" – None)
	text              string // temp: имя в нижнем регистре; nest: текст вложенного запроса
}

// vqSources – _sources: источники части ИЗ по псевдонимам.
func vqSources(fr string) map[string]vqSource {
	d, out := vqDepths(fr), map[string]vqSource{}
	for _, m := range vqAs.FindIter(fr) {
		if vqDepthAt(d, m.Start(0)) != 0 {
			continue
		}
		j := m.Start(0)
		for j > 0 {
			r, n := utf8.DecodeLastRuneInString(fr[:j])
			if !py.IsSpace(r) {
				break
			}
			j -= n
		}
		inner, hasInner := "", false
		if j > 0 && fr[j-1] == ')' {
			k, depth := j-1, 0
			for k >= 0 {
				switch fr[k] {
				case ')':
					depth++
				case '(':
					depth--
				}
				if depth == 0 {
					break
				}
				k--
			}
			inner, hasInner, j = fr[k+1:j-1], true, max(k, 0)
		}
		var segs []string
		if w := vqSrcName.Search(fr[:j]); w != nil {
			segs = strings.Split(w.Group(1), ".")
		}
		alias := py.Lower(m.Group(1))
		kind := ""
		if len(segs) > 1 {
			kind = valSingle[py.Lower(segs[0])]
		}
		switch {
		case kind != "":
			s := vqSource{kind: "table", tkind: kind, name: segs[1]}
			if len(segs) > 2 {
				s.part = segs[2]
			}
			out[alias] = s
		case hasInner:
			out[alias] = vqSource{kind: "nest", text: inner}
		case len(segs) == 1:
			out[alias] = vqSource{kind: "temp", text: py.Lower(segs[0])}
		}
	}
	return out
}

type vqCol struct {
	names []string // имена колонки в нижнем регистре
	expr  string
}

// vqPart – _Part: запрос пакета или его часть ОБЪЕДИНИТЬ.
type vqPart struct {
	cols    []vqCol
	src     map[string]vqSource
	where   string
	into    string
	hasInto bool
}

func newVQPart(text string) *vqPart {
	p := &vqPart{src: map[string]vqSource{}}
	d := vqDepths(text)
	s := vqTop(vqSelect, text, d)
	if s == nil {
		return p
	}
	fr, into := vqTop(vqFrom, text, d), vqTop(vqInto, text, d)
	if into != nil {
		p.into, p.hasInto = py.Lower(into.Group(1)), true
	}
	end, found := len(text), false
	for _, x := range []*pyre.Match{fr, into} {
		if x != nil && x.Start(0) > s.End(0) {
			if !found || x.Start(0) < end {
				end, found = x.Start(0), true
			}
		}
	}
	lst := text[s.End(0):end]
	lst = lst[vqMods.Match(lst).End(0):]
	for _, item := range vqSplit(lst, vqComma) {
		if a := vqAlias.Search(item); a != nil {
			p.cols = append(p.cols, vqCol{[]string{py.Lower(a.Group(1))}, item[:a.Start(0)]})
		} else if vqDotted.FullMatch(item) != nil {
			segs := strings.Split(py.Strip(item), ".")
			p.cols = append(p.cols, vqCol{[]string{py.Lower(segs[len(segs)-1]), py.Lower(strings.Join(segs[1:], ""))},
				item})
		} else {
			p.cols = append(p.cols, vqCol{nil, item})
		}
	}
	if fr != nil {
		rest := text[fr.End(0):]
		rd := vqDepths(rest)
		c := vqTop(vqClause, rest, rd)
		if c != nil {
			p.src = vqSources(rest[:c.Start(0)])
		} else {
			p.src = vqSources(rest)
		}
		if w := vqTop(vqWhere, rest, rd); w != nil {
			tail := rest[w.End(0):]
			if c := vqTop(vqClause, tail, vqDepths(tail)); c != nil {
				p.where = tail[:c.Start(0)]
			} else {
				p.where = tail
			}
		}
	}
	return p
}

// vqQuery – _Query: текст запроса – пакеты (части ОБЪЕДИНИТЬ), временные таблицы.
type vqQuery struct {
	flow    *ValFlow
	batches [][]*vqPart
	temps   map[string]int
}

func newVQQuery(flow *ValFlow, text string) *vqQuery {
	t, _ := vqStrCmnt.SubFunc(text, func(m *pyre.Match) string { // строки и комментарии
		return strings.Repeat(" ", py.Len(m.Group(0)))
	}, 0)
	q := &vqQuery{flow: flow, temps: map[string]int{}}
	for _, b := range vqSplit(t, vqSemi) {
		if py.Strip(b) == "" {
			continue
		}
		var parts []*vqPart
		for _, x := range vqSplit(b, vqUnion) {
			parts = append(parts, newVQPart(x))
		}
		q.batches = append(q.batches, parts)
	}
	for i, parts := range q.batches {
		if len(parts) > 0 && parts[0].hasInto {
			if _, ok := q.temps[parts[0].into]; !ok {
				q.temps[parts[0].into] = i
			}
		}
	}
	return q
}

// column – типы колонки name результата запроса idx пакета → (типы, неизвестно ли).
func (q *vqQuery) column(idx QIdx, name string) ([]Typ, bool) {
	n := len(q.batches)
	var pick []int
	switch idx.K {
	case QNone:
		if n == 0 { // self.batches[-1] пустого пакета
			panic(valFail{valIndexError()})
		}
		pick = []int{n - 1}
	case QAny:
		for i, b := range q.batches {
			if len(b) > 0 && !b[0].hasInto {
				pick = append(pick, i)
			}
		}
	default:
		if idx.Big == "" && idx.N >= 0 && idx.N < n {
			pick = []int{idx.N}
		}
	}
	var types []Typ
	unk := len(pick) == 0
	for _, i := range pick {
		t, u := q.cols(q.batches[i], i, py.Lower(name), 0)
		types = append(types, t...)
		unk = unk || u
	}
	return valTyps(types), unk
}

func (q *vqQuery) cols(parts []*vqPart, i int, name string, depth int) ([]Typ, bool) {
	pos := -1
	if len(parts) > 0 {
		for n, c := range parts[0].cols {
			for _, x := range c.names {
				if x == name {
					pos = n
					break
				}
			}
			if pos >= 0 {
				break
			}
		}
	}
	if pos < 0 || depth > valQueryDepth {
		return nil, true
	}
	var types []Typ
	unk := false
	for _, part := range parts {
		if pos < len(part.cols) {
			t, u := q.expr(part, part.cols[pos].expr, i, depth)
			types = append(types, t...)
			unk = unk || u
		} else {
			unk = true
		}
	}
	return valTyps(types), unk
}

func (q *vqQuery) expr(part *vqPart, e string, i, depth int) ([]Typ, bool) {
	if vqLiteral.FullMatch(e) != nil {
		return nil, false
	}
	if m := vqCast.FullMatch(e); m != nil {
		if t, _, ok := ValTypeOf(m.Group(2)); ok && ObjNames.Has(t.Kind) {
			return []Typ{t}, false
		}
		return nil, false
	}
	if m := vqValue.FullMatch(e); m != nil {
		if kind := valSingle[py.Lower(m.Group(1))]; ObjNames.Has(kind) {
			return []Typ{{kind, py.Lower(m.Group(2))}}, false
		}
		return nil, false
	}
	refs := vqRef.FindIter(vqWhen.Sub(" ", e, 0))
	var types []Typ
	unk := len(refs) == 0
	for _, r := range refs {
		sub, _ := r.GroupOK(3)
		t, u := q.field(part, py.Lower(r.Group(1)), r.Group(2), sub, i, depth)
		types = append(types, t...)
		unk = unk || u
	}
	return valTyps(types), unk
}

func (q *vqQuery) field(part *vqPart, alias, field, sub string, i, depth int) ([]Typ, bool) {
	f := q.flow
	src, ok := part.src[alias]
	if !ok {
		return nil, true
	}
	unk := false
	var got []Typ
	if src.kind == "table" {
		got, ok = valColTypes(f.ix, src.tkind, f.proper(Typ{src.tkind, src.name}), src.part, field, f.affected)
	} else {
		j := i
		if src.kind == "temp" {
			var has bool
			if j, has = q.temps[src.text]; !has || j >= i {
				return nil, true
			}
		}
		var parts []*vqPart
		if src.kind == "temp" {
			parts = q.batches[j]
		} else {
			for _, x := range vqSplit(src.text, vqUnion) {
				parts = append(parts, newVQPart(x))
			}
		}
		got, unk = q.cols(parts, j, py.Lower(field), depth+1)
		ok = true
	}
	if !ok {
		return nil, true
	}
	// отбор «Т.Поле ССЫЛКА Документ.Имя» в ГДЕ – в колонке только эти объекты
	rx := pyre.Cached(`(НЕ\s+|NOT\s+)?(?<![\w.])`+alias+`\.`+field+`\s+(?:ССЫЛКА|REFS)\s+(\w+\.\w+)`, pyre.I)
	var refs []Typ
	for _, g := range rx.FindAllGroups(part.where) {
		if g[0] != "" {
			continue
		}
		if t, _, ok := ValTypeOf(g[1]); ok {
			refs = append(refs, t)
		}
	}
	if len(refs) > 0 {
		got = valTyps(refs)
	}
	if sub != "" {
		var out []Typ
		for _, t := range got {
			if t.Name == "*" {
				unk = true
				continue
			}
			x, ok := valColTypes(f.ix, t.Kind, f.proper(t), "", sub, f.affected)
			unk = unk || !ok
			out = append(out, x...)
		}
		got = valTyps(out)
	}
	return got, unk
}
