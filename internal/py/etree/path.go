// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт xml.etree.ElementPath Python: find, findall, findtext, iter – шаги «тег», «{uri}тег», «{*}тег», «{}тег»,
// «{uri}*», «{}*», «{*}*», «*», «.», «..», «//»; путь на «/» – как «/*». Предикатов [...] нет (исполнитель их не
// использует) – такой путь паникует, как SyntaxError на константе.
package etree

import (
	"fmt"
	"iter"
	"slices"
	"strings"
	"sync"
)

// Iter – element.iter(tag): сам элемент и все потомки в порядке документа; tag "" или "*" – все.
func (e *Element) Iter(tag string) iter.Seq[*Element] {
	if tag == "*" {
		tag = ""
	}
	return func(yield func(*Element) bool) { e.walk(tag, yield) }
}

func (e *Element) walk(tag string, yield func(*Element) bool) bool {
	if (tag == "" || e.Tag == tag) && !yield(e) {
		return false
	}
	for _, c := range e.Children {
		if !c.walk(tag, yield) {
			return false
		}
	}
	return true
}

// Find – element.find(path): первый подходящий или nil.
func (e *Element) Find(path string) *Element {
	if p := childPlan(path); p != nil {
		return p.first(e, 0)
	}
	return e.findSlow(path)
}

// findSlow – отдельно от Find: состояние цикла по итератору уходит в кучу при входе в функцию, даже если до цикла
// не дошли.
func (e *Element) findSlow(path string) *Element {
	for x := range e.iterFind(path) {
		return x
	}
	return nil
}

// FindAll – element.findall(path).
func (e *Element) FindAll(path string) []*Element {
	if p := childPlan(path); p != nil {
		var out []*Element
		p.all(e, 0, &out)
		return out
	}
	return slices.Collect(e.iterFind(path))
}

// plan – путь только из шагов по детям («тег», «{*}тег», «{uri}*», «*», «.»): обход вложенными циклами в том же
// порядке, что цепочка селекторов, без разбора пути и замыканий на каждый вызов (Form.xml читается find сотни раз).
type plan struct{ steps []planStep }

type planStep struct {
	self bool              // «.»
	tag  string            // точный тег ("" – см. ok)
	ok   func(string) bool // подстановка; nil у «*» – любой
	any  bool              // «*»
}

func (s *planStep) match(t string) bool {
	switch {
	case s.any:
		return true
	case s.ok != nil:
		return s.ok(t)
	}
	return t == s.tag
}

func (p *plan) first(e *Element, i int) *Element {
	for i < len(p.steps) && p.steps[i].self {
		i++
	}
	if i == len(p.steps) {
		return e
	}
	s := &p.steps[i]
	for _, c := range e.Children {
		if s.match(c.Tag) {
			if x := p.first(c, i+1); x != nil {
				return x
			}
		}
	}
	return nil
}

func (p *plan) all(e *Element, i int, out *[]*Element) {
	for i < len(p.steps) && p.steps[i].self {
		i++
	}
	if i == len(p.steps) {
		*out = append(*out, e)
		return
	}
	s := &p.steps[i]
	for _, c := range e.Children {
		if s.match(c.Tag) {
			p.all(c, i+1, out)
		}
	}
}

func (p *plan) each(e *Element, i int, yield func(*Element) bool) bool {
	for i < len(p.steps) && p.steps[i].self {
		i++
	}
	if i == len(p.steps) {
		return yield(e)
	}
	s := &p.steps[i]
	for _, c := range e.Children {
		if s.match(c.Tag) && !p.each(c, i+1, yield) {
			return false
		}
	}
	return true
}

var (
	plansMu sync.RWMutex
	plans   = map[string]*plan{} // путь → план (nil – путь не только по детям: общий разбор)
)

// childPlan – план пути из шагов по детям или nil: разбор – те же токены и шаги, что compile.
func childPlan(path string) *plan {
	plansMu.RLock()
	p, ok := plans[path]
	plansMu.RUnlock()
	if ok {
		return p
	}
	p = makePlan(path)
	plansMu.Lock()
	plans[path] = p
	plansMu.Unlock()
	return p
}

func makePlan(path string) (p *plan) {
	defer func() {
		if recover() != nil { // неверный путь – общий разбор (compile) паникует, как раньше
			p = nil
		}
	}()
	q := path
	if strings.HasSuffix(q, "/") {
		q += "*"
	}
	toks := tokenize(q)
	if len(toks) > 0 && toks[0].op == "/" {
		return nil
	}
	p = &plan{}
	for i := 0; i < len(toks); {
		t := toks[i]
		i++
		switch t.op {
		case "":
			if isWildcard(t.tag) {
				p.steps = append(p.steps, planStep{ok: tagMatch(t.tag)})
			} else {
				p.steps = append(p.steps, planStep{tag: strings.TrimPrefix(t.tag, "{}")})
			}
		case "*":
			p.steps = append(p.steps, planStep{any: true})
		case ".":
			p.steps = append(p.steps, planStep{self: true})
		default:
			return nil
		}
		if i < len(toks) && toks[i].op == "/" {
			i++
			if i >= len(toks) {
				return nil
			}
		}
	}
	return p
}

// FindText – element.findtext(path): текст первого подходящего ("" – у него нет текста) и нашёлся ли (нет – None).
func (e *Element) FindText(path string) (string, bool) {
	x := e.Find(path)
	if x == nil {
		return "", false
	}
	return x.Text, true
}

// FindTextOr – element.findtext(path) or def: текст, а если его нет или он пуст – def.
func (e *Element) FindTextOr(path, def string) string {
	if t, _ := e.FindText(path); t != "" {
		return t
	}
	return def
}

// IterFind – element.iterfind(path).
func (e *Element) IterFind(path string) iter.Seq[*Element] {
	if p := childPlan(path); p != nil {
		return func(yield func(*Element) bool) { p.each(e, 0, yield) }
	}
	return e.iterFind(path)
}

// iterFind – цепочка селекторов (общий разбор пути).
func (e *Element) iterFind(path string) iter.Seq[*Element] {
	sel := compile(path)
	ctx := &pathCtx{root: e}
	var res iter.Seq[*Element] = func(yield func(*Element) bool) { yield(e) }
	for _, s := range sel {
		res = s(ctx, res)
	}
	return res
}

type pathCtx struct {
	root    *Element
	parents map[*Element]*Element
}

type selector func(ctx *pathCtx, in iter.Seq[*Element]) iter.Seq[*Element]

var compiled sync.Map // путь → []selector (как _cache ElementPath)

type token struct{ op, tag string }

// tokenize – xpath_tokenizer: «::», «//», «/», «..», «()», «!=», одиночные «/.*:[]()@=», тег с {uri}, пробелы.
func tokenize(path string) []token {
	var out []token
	for i := 0; i < len(path); {
		c := path[i]
		switch {
		case strings.HasPrefix(path[i:], "::") || strings.HasPrefix(path[i:], "//") ||
			strings.HasPrefix(path[i:], "..") || strings.HasPrefix(path[i:], "()") || strings.HasPrefix(path[i:], "!="):
			out = append(out, token{op: path[i : i+2]})
			i += 2
		case strings.IndexByte("/.*:[]()@=", c) >= 0:
			out = append(out, token{op: path[i : i+1]})
			i++
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			i++
		default:
			j := i
			if c == '{' {
				if k := strings.IndexByte(path[i+1:], '}'); k > 0 {
					j = i + k + 2
				}
			}
			for j < len(path) && strings.IndexByte("/[]()@!= \t\n\r\f\v", path[j]) < 0 {
				j++
			}
			if j == i {
				panic(fmt.Sprintf("etree: путь %q: неожиданный символ", path))
			}
			out = append(out, token{tag: path[i:j]})
			i = j
		}
	}
	return out
}

func compile(path string) []selector {
	if v, ok := compiled.Load(path); ok {
		return v.([]selector)
	}
	p := path
	if strings.HasSuffix(p, "/") {
		p += "*"
	}
	toks := tokenize(p)
	if len(toks) > 0 && toks[0].op == "/" {
		panic(fmt.Sprintf("etree: путь %q: абсолютный путь у элемента", path))
	}
	var sel []selector
	for i := 0; i < len(toks); {
		t := toks[i]
		i++
		switch t.op {
		case "":
			sel = append(sel, childStep(t.tag))
		case "*":
			sel = append(sel, starStep)
		case ".":
			sel = append(sel, selfStep)
		case "..":
			sel = append(sel, parentStep)
		case "//":
			if i >= len(toks) {
				panic(fmt.Sprintf("etree: путь %q: invalid path", path))
			}
			n := toks[i]
			i++
			switch {
			case n.op == "*":
				sel = append(sel, descStep("*"))
			case n.op == "":
				sel = append(sel, descStep(n.tag))
			default:
				panic(fmt.Sprintf("etree: путь %q: invalid descendant", path))
			}
		default:
			panic(fmt.Sprintf("etree: путь %q: шаг %q не поддержан", path, t.op))
		}
		if i < len(toks) && toks[i].op == "/" {
			i++
			if i >= len(toks) {
				panic(fmt.Sprintf("etree: путь %q: invalid path", path))
			}
		}
	}
	compiled.Store(path, sel)
	return sel
}

func isWildcard(tag string) bool {
	return strings.HasPrefix(tag, "{*}") || strings.HasSuffix(tag, "}*")
}

// tagMatch – _prepare_tag: подходит ли тег элемента под тег с подстановкой.
func tagMatch(tag string) func(string) bool {
	switch {
	case tag == "{*}*":
		return func(string) bool { return true }
	case tag == "{}*":
		return func(t string) bool { return t == "" || t[0] != '{' }
	case strings.HasPrefix(tag, "{*}"):
		suffix, name := tag[2:], tag[3:]
		return func(t string) bool { return t == name || strings.HasSuffix(t, suffix) }
	default: // «{uri}*»
		ns := tag[:len(tag)-1]
		return func(t string) bool { return strings.HasPrefix(t, ns) }
	}
}

func childStep(tag string) selector {
	if isWildcard(tag) {
		ok := tagMatch(tag)
		return func(_ *pathCtx, in iter.Seq[*Element]) iter.Seq[*Element] {
			return func(yield func(*Element) bool) {
				for el := range in {
					for _, c := range el.Children {
						if ok(c.Tag) && !yield(c) {
							return
						}
					}
				}
			}
		}
	}
	tag = strings.TrimPrefix(tag, "{}")
	return func(_ *pathCtx, in iter.Seq[*Element]) iter.Seq[*Element] {
		return func(yield func(*Element) bool) {
			for el := range in {
				for _, c := range el.Children {
					if c.Tag == tag && !yield(c) {
						return
					}
				}
			}
		}
	}
}

func starStep(_ *pathCtx, in iter.Seq[*Element]) iter.Seq[*Element] {
	return func(yield func(*Element) bool) {
		for el := range in {
			for _, c := range el.Children {
				if !yield(c) {
					return
				}
			}
		}
	}
}

func selfStep(_ *pathCtx, in iter.Seq[*Element]) iter.Seq[*Element] { return in }

func parentStep(ctx *pathCtx, in iter.Seq[*Element]) iter.Seq[*Element] {
	return func(yield func(*Element) bool) {
		if ctx.parents == nil {
			ctx.parents = map[*Element]*Element{}
			for p := range ctx.root.Iter("") {
				for _, c := range p.Children {
					ctx.parents[c] = p
				}
			}
		}
		seen := map[*Element]bool{}
		for el := range in {
			if p, ok := ctx.parents[el]; ok && !seen[p] {
				seen[p] = true
				if !yield(p) {
					return
				}
			}
		}
	}
}

func descStep(tag string) selector {
	if tag == "*" || isWildcard(tag) {
		ok := func(string) bool { return true }
		if tag != "*" {
			ok = tagMatch(tag)
		}
		return func(_ *pathCtx, in iter.Seq[*Element]) iter.Seq[*Element] {
			return func(yield func(*Element) bool) {
				for el := range in {
					for e := range el.Iter("") {
						if e != el && ok(e.Tag) && !yield(e) {
							return
						}
					}
				}
			}
		}
	}
	tag = strings.TrimPrefix(tag, "{}")
	return func(_ *pathCtx, in iter.Seq[*Element]) iter.Seq[*Element] {
		return func(yield func(*Element) bool) {
			for el := range in {
				for e := range el.Iter(tag) {
					if e != el && !yield(e) {
						return
					}
				}
			}
		}
	}
}
