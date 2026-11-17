// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт CPython 3.13 Lib/re/_parser.py (parse_template) и Modules/_sre/sre.c (_sre.template, expand_template): шаблон
// замены sub/expand – литералы и ссылки на группы, с теми же ошибками.
package pyre

import (
	"fmt"
	"strconv"
	"strings"
)

// Template – скомпилированный шаблон замены: lits[0], группа groups[0], lits[1], ...
type Template struct {
	lits   []string
	groups []int
}

func (t *Template) literal() bool { return len(t.groups) == 0 }

// Template – re._compile_template(pattern, repl); ошибка – *Error (re.error; «unknown group name» – IndexError).
func (r *Regexp) Template(repl string) (*Template, error) {
	t, err := r.parseTemplate(repl)
	if err != nil {
		return nil, err
	}
	return t, nil
}

func (r *Regexp) parseTemplate(repl string) (*Template, *Error) {
	src, err := newTokenizer([]rune(repl))
	if err != nil {
		return nil, err
	}
	t := &Template{}
	var lit strings.Builder
	addgroup := func(index int, text string, pos int) *Error {
		if index > r.groups {
			return src.error("invalid group reference "+text, pos)
		}
		t.lits = append(t.lits, lit.String())
		lit.Reset()
		t.groups = append(t.groups, index)
		return nil
	}
	for {
		this, err := src.get()
		if err != nil {
			return nil, err
		}
		if this == nil {
			break
		}
		if this[0] != '\\' {
			lit.WriteRune(this[0])
			continue
		}
		c := this[1]
		switch {
		case c == 'g':
			ok, err := src.match('<')
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, src.error("missing <", 0)
			}
			name, err := src.getuntil('>', "group name")
			if err != nil {
				return nil, err
			}
			var index int
			text := ""
			if !isASCIIDecimal(name) {
				if err := src.checkgroupname(name, 1); err != nil {
					return nil, err
				}
				i, ok := r.names[string(name)]
				if !ok {
					return nil, &Error{Kind: "IndexError", Msg: "unknown group name " + reprStr(string(name)), Pos: -1,
						text: "unknown group name " + reprStr(string(name))}
				}
				index, text = i, strconv.Itoa(i)
			} else {
				text = strings.TrimLeft(string(name), "0")
				if text == "" {
					text = "0"
				}
				if len(text) > 10 || mustAtoi(text) >= maxGroups {
					return nil, src.error("invalid group reference "+text, len(name)+1)
				}
				index = mustAtoi(text)
			}
			if err := addgroup(index, text, len(name)+1); err != nil {
				return nil, err
			}
		case c == '0':
			s := string(this[1:])
			for range 2 {
				if !inSet(src.next, octDigits) {
					break
				}
				nx, err := src.get()
				if err != nil {
					return nil, err
				}
				s += string(nx)
			}
			v, _ := strconv.ParseUint(s, 8, 32)
			lit.WriteRune(rune(v & 0xff))
		case c >= '0' && c <= '9':
			s := string(this[1:])
			isoctal := false
			if inSet(src.next, digits) {
				nx, err := src.get()
				if err != nil {
					return nil, err
				}
				s += string(nx)
				if c <= '7' && s[1] <= '7' && inSet(src.next, octDigits) {
					nx, err := src.get()
					if err != nil {
						return nil, err
					}
					s += string(nx)
					isoctal = true
					v, _ := strconv.ParseUint(s, 8, 32)
					if v > 0o377 {
						return nil, src.error(fmt.Sprintf("octal escape value \\%s outside of range 0-0o377", s), len(s)+1)
					}
					lit.WriteRune(rune(v))
				}
			}
			if !isoctal {
				text := strings.TrimLeft(s, "0")
				if text == "" {
					text = "0"
				}
				if err := addgroup(mustAtoi(s), text, len(s)); err != nil {
					return nil, err
				}
			}
		default:
			if e, ok := escapes(this); ok && e.op == opLITERAL {
				lit.WriteRune(rune(e.arg))
			} else if isASCIILetter(c) {
				return nil, src.error("bad escape "+string(this), len(this))
			} else {
				lit.WriteString(string(this))
			}
		}
	}
	t.lits = append(t.lits, lit.String())
	return t, nil
}

func mustAtoi(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		panic("pyre: " + err.Error())
	}
	return n
}

// Expand – expand_template: подстановка групп совпадения (не участвовавшая – пусто).
func (t *Template) Expand(m *Match) string {
	var b strings.Builder
	b.WriteString(t.lits[0])
	for i, g := range t.groups {
		if g > m.re.groups {
			panic("pyre: no such group")
		}
		if a := m.spans[2*g]; a >= 0 {
			b.WriteString(m.s[a:m.spans[2*g+1]])
		}
		b.WriteString(t.lits[i+1])
	}
	return b.String()
}

func (t *Template) expandState(st *state, b *strings.Builder) {
	b.WriteString(t.lits[0])
	for i, g := range t.groups {
		if g == 0 {
			b.WriteString(st.s[st.start:st.ptr])
		} else if s, ok := groupText(st, g); ok {
			b.WriteString(s)
		}
		b.WriteString(t.lits[i+1])
	}
}
