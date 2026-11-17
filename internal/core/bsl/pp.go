// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/bsl.py: условие #Если (_pp_true).
package bsl

// ppFalse – символы препроцессора, ложные в контексте «сервер и тонкий клиент» (_PP_FALSE); остальные – истина.
var ppFalse = map[string]bool{
	"вебклиент": true, "webclient": true, "мобильныйклиент": true, "mobileclient": true,
	"толстыйклиентобычноеприложение": true, "thickclientordinaryapplication": true,
	"толстыйклиентуправляемоеприложение": true, "thickclientmanagedapplication": true,
	"внешнеесоединение": true, "externalconnection": true, "мобильноеприложениеклиент": true,
	"mobileappclient": true, "мобильноеприложениесервер": true, "mobileappserver": true,
	"мобильныйавтономныйсервер": true, "mobilestandaloneserver": true,
}

var ppOps = map[string]string{"и": "and", "and": "and", "или": "or", "or": "or", "не": "not", "not": "not",
	"(": "(", ")": ")"}

// ppTrue – _pp_true: слова условия → True/False, И/ИЛИ/НЕ и скобки → and/or/not, и это вычисляет eval Python.
// Синтаксическая ошибка – истина; вызов значения («Сервер()» → True()) – TypeError, как у eval.
func ppTrue(expr string) (bool, error) {
	low := lower(expr)
	var out []string
	for i := 0; i < len(low); {
		r, n := decodeAt(low, i)
		var w string
		switch {
		case r == '(' || r == ')':
			w = low[i : i+1]
			i++
		case isIdentStart(r):
			j := identEnd(low, i)
			w = low[i:j]
			i = j
		default:
			i += n
			continue
		}
		if w == "тогда" || w == "then" {
			break
		}
		if op, ok := ppOps[w]; ok {
			out = append(out, op)
		} else if ppFalse[w] {
			out = append(out, "False")
		} else {
			out = append(out, "True")
		}
	}
	if len(out) == 0 {
		return true, nil
	}
	p := &ppParser{t: out}
	e, ok := p.expr()
	if !ok || p.i != len(p.t) {
		return true, nil // SyntaxError
	}
	v, err := e.eval()
	if err != nil {
		return false, err
	}
	return truthy(v), nil
}

// значения eval: False, True, () – пустой кортеж из «( )».
const (
	ppFalseV = iota
	ppTrueV
	ppTuple
)

type ppNode struct {
	op   byte // 'v' – значение, '!' not, '&' and, '|' or, 'c' вызов
	v    int
	a, b *ppNode // вызов: a – что вызывают, b – аргумент (nil – без)
}

func truthy(v int) bool { return v == ppTrueV }

func (n *ppNode) eval() (int, error) {
	switch n.op {
	case 'v':
		return n.v, nil
	case '!':
		v, err := n.a.eval()
		if err != nil {
			return 0, err
		}
		if truthy(v) {
			return ppFalseV, nil
		}
		return ppTrueV, nil
	case '&', '|':
		v, err := n.a.eval()
		if err != nil || truthy(v) == (n.op == '|') {
			return v, err
		}
		return n.b.eval()
	}
	f, err := n.a.eval()
	if err != nil {
		return 0, err
	}
	if n.b != nil {
		if _, err := n.b.eval(); err != nil {
			return 0, err
		}
	}
	typ := "bool"
	if f == ppTuple {
		typ = "tuple"
	}
	return 0, &PyError{"TypeError", "'" + typ + "' object is not callable"}
}

// ppParser – грамматика eval Python на словах True, False, and, or, not и скобках: disjunction → conjunction →
// inversion → primary (atom и вызовы «(...)»), atom – True, False, «()» (кортеж) или «(выражение)».
type ppParser struct {
	t []string
	i int
}

func (p *ppParser) peek() string {
	if p.i < len(p.t) {
		return p.t[p.i]
	}
	return ""
}

func (p *ppParser) expr() (*ppNode, bool) {
	a, ok := p.and()
	for ok && p.peek() == "or" {
		p.i++
		var b *ppNode
		if b, ok = p.and(); ok {
			a = &ppNode{op: '|', a: a, b: b}
		}
	}
	return a, ok
}

func (p *ppParser) and() (*ppNode, bool) {
	a, ok := p.not()
	for ok && p.peek() == "and" {
		p.i++
		var b *ppNode
		if b, ok = p.not(); ok {
			a = &ppNode{op: '&', a: a, b: b}
		}
	}
	return a, ok
}

func (p *ppParser) not() (*ppNode, bool) {
	if p.peek() == "not" {
		p.i++
		a, ok := p.not()
		return &ppNode{op: '!', a: a}, ok
	}
	return p.primary()
}

func (p *ppParser) primary() (*ppNode, bool) {
	var a *ppNode
	switch p.peek() {
	case "True":
		a = &ppNode{op: 'v', v: ppTrueV}
		p.i++
	case "False":
		a = &ppNode{op: 'v', v: ppFalseV}
		p.i++
	case "(":
		p.i++
		if p.peek() == ")" {
			p.i++
			a = &ppNode{op: 'v', v: ppTuple}
			break
		}
		e, ok := p.expr()
		if !ok || p.peek() != ")" {
			return nil, false
		}
		p.i++
		a = e
	default:
		return nil, false
	}
	for p.peek() == "(" {
		p.i++
		var arg *ppNode
		if p.peek() != ")" {
			e, ok := p.expr()
			if !ok {
				return nil, false
			}
			arg = e
		}
		if p.peek() != ")" {
			return nil, false
		}
		p.i++
		a = &ppNode{op: 'c', a: a, b: arg}
	}
	return a, true
}
