// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/bsl.py (дерево разбора в виде Python: кортежи и списки), engine/core/rt/trace.py (static_text)
//
// Объяснения мастера форм (explain, codepaths, look) обходят дерево разбора процедуры так же, как Python: по номерам
// полей кортежа и общим обходом «всё, что кортеж или список». Чтобы повторить обход 1:1 (с его особенностями: у ветки
// «Если» (условие, блок, строка) общий обход условие пропускает), дерево ядра (internal/core/bsl) переводится в вид
// Python: узел – Tuple (вид, поля...), блок, ветки «Если», аргументы, имена Перем, параметры – *List.
package forms

import (
	"math/big"
	"strings"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// astExpr – выражение разбора кортежем Python; nil – None.
func astExpr(x bsl.Expr) any {
	switch e := x.(type) {
	case nil:
		return nil
	case *bsl.C:
		switch v := e.V.(type) {
		case int64:
			return Tuple{"c", int(v)}
		case *big.Int:
			return Tuple{"c", v}
		}
		return Tuple{"c", e.V}
	case *bsl.D:
		return Tuple{"d", e.Digits}
	case *bsl.Null:
		return Tuple{"null"}
	case *bsl.N:
		return Tuple{"n", e.Key, e.Name}
	case *bsl.M:
		return Tuple{"m", astExpr(e.X), e.Key, e.Name}
	case *bsl.I:
		return Tuple{"i", astExpr(e.X), astExpr(e.Index)}
	case *bsl.F:
		return Tuple{"f", astExpr(e.Fn), astArgs(e.Args)}
	case *bsl.New:
		return Tuple{"new", e.Type, astArgs(e.Args)}
	case *bsl.NewD:
		return Tuple{"newd", astArgs(e.Args)}
	case *bsl.Cond:
		return Tuple{"?", astExpr(e.If), astExpr(e.Then), astExpr(e.Else)}
	case *bsl.And:
		return Tuple{"and", astExpr(e.A), astExpr(e.B)}
	case *bsl.Or:
		return Tuple{"or", astExpr(e.A), astExpr(e.B)}
	case *bsl.Not:
		return Tuple{"not", astExpr(e.X)}
	case *bsl.Neg:
		return Tuple{"neg", astExpr(e.X)}
	case *bsl.Op:
		return Tuple{"op", e.Sign, astExpr(e.A), astExpr(e.B)}
	}
	panic("forms: неизвестное выражение разбора")
}

func astArgs(xs []bsl.Expr) L {
	out := make(List, len(xs))
	for i, x := range xs {
		out[i] = astExpr(x)
	}
	return &out
}

// astBlock – блок операторов списком Python.
func astBlock(b bsl.Block) L {
	out := make(List, len(b))
	for i, s := range b {
		out[i] = astStmt(s)
	}
	return &out
}

func astStmt(x bsl.Stmt) Tuple {
	switch s := x.(type) {
	case *bsl.Set:
		return Tuple{"set", astExpr(s.Target), astExpr(s.Value), s.At}
	case *bsl.Call:
		return Tuple{"call", astExpr(s.X), s.At}
	case *bsl.If:
		br := make(List, len(s.Branches))
		for i, b := range s.Branches {
			br[i] = Tuple{astExpr(b.Cond), astBlock(b.Body), b.At}
		}
		var els any
		if s.HasElse {
			els = astBlock(s.Else)
		}
		return Tuple{"if", &br, els, s.At}
	case *bsl.Each:
		return Tuple{"each", s.Var, astExpr(s.Coll), astBlock(s.Body), s.At}
	case *bsl.For:
		return Tuple{"for", s.Var, astExpr(s.From), astExpr(s.To), astBlock(s.Body), s.At}
	case *bsl.While:
		return Tuple{"while", astExpr(s.Cond), astBlock(s.Body), s.At}
	case *bsl.Try:
		return Tuple{"try", astBlock(s.Body), astBlock(s.Except), s.At}
	case *bsl.Ret:
		return Tuple{"ret", astExpr(s.X), s.At}
	case *bsl.Cont:
		return Tuple{"cont", s.At}
	case *bsl.Brk:
		return Tuple{"brk", s.At}
	case *bsl.Raise:
		return Tuple{"raise", astExpr(s.X), s.At}
	case *bsl.Var:
		return Tuple{"var", lOf(s.Names), s.At}
	}
	panic("forms: неизвестный оператор разбора")
}

// ---------- модуль и процедуры ----------

// fproc – процедура модуля с разбором в виде Python (p.ast() – раз на процедуру).
type fproc struct {
	*bsl.Proc
	done   bool
	ok     bool
	params L // [(ключ, знач, выражение по умолчанию | None)]
	body   L
}

// ast – p.ast(): (параметры, тело); ok=false – BslError. Исключение Python, которое разбор не ловит, – дальше.
func (p *fproc) ast() (L, L, bool) {
	if !p.done {
		p.done = true
		a, err := p.Proc.AST()
		if err != nil {
			if pe, isPy := err.(*bsl.PyError); isPy {
				py.Throw(pe.Type, pe.Msg)
			}
			return nil, nil, false
		}
		ps := make(List, len(a.Params))
		for i, x := range a.Params {
			ps[i] = Tuple{x.Key, x.ByVal, astExpr(x.Default)}
		}
		p.params, p.body, p.ok = &ps, astBlock(a.Body), true
	}
	return p.params, p.body, p.ok
}

// annots – аннотации процедуры: [(ключ, аргумент | None)].
func (p *fproc) annotKeys() []string {
	out := make([]string, len(p.Annots))
	for i, a := range p.Annots {
		out[i] = a.Key
	}
	return out
}

// fmodule – bsl.module(text, origin): процедуры по ключу в порядке первого появления.
type fmodule struct {
	procs *py.Dict[string, *fproc]
}

func newFModule(text, origin string) *fmodule {
	m := bsl.NewModule(text, origin, false)
	out := &fmodule{procs: py.NewDict[string, *fproc]()}
	for _, p := range m.Procs {
		out.procs.Set(p.Key, &fproc{Proc: p})
	}
	return out
}

// proc – m.procs.get(key); nil – нет.
func (m *fmodule) proc(key string) *fproc {
	if m == nil {
		return nil
	}
	p, _ := m.procs.Get(key)
	return p
}

// ---------- узлы ----------

// tk – e[0] кортежа строкой ("" – не кортеж, пустой или вид не строка).
func tk(e any) string {
	if t, ok := e.(Tuple); ok && len(t) > 0 {
		s, _ := t[0].(string)
		return s
	}
	return ""
}

// tt – e[i] кортежа (e – кортеж: иначе TypeError, индекс за пределами – IndexError).
func tt(e any, i int) any {
	t, ok := e.(Tuple)
	if !ok {
		if e == nil {
			py.Throw("TypeError", "'NoneType' object is not subscriptable")
		}
		if l, isL := e.(L); isL {
			return l.At(i)
		}
		if s, isS := e.(string); isS { // строка: символ (имя переменной цикла там, где Python ждёт узел)
			rs := []rune(s)
			if i < 0 {
				i += len(rs)
			}
			if i < 0 || i >= len(rs) {
				py.Throw("IndexError", "string index out of range")
			}
			return string(rs[i])
		}
		py.Throw("TypeError", "'"+typeName(e)+"' object is not subscriptable")
	}
	if i < 0 {
		i += len(t)
	}
	if i < 0 || i >= len(t) {
		py.Throw("IndexError", "tuple index out of range")
	}
	return t[i]
}

// ts – e[i] строкой ("" – не строка).
func ts(e any, i int) string {
	s, _ := tt(e, i).(string)
	return s
}

// ti – e[i] целым (строка оператора).
func ti(e any, i int) int {
	n, _ := tt(e, i).(int)
	return n
}

// isTuple – isinstance(e, tuple).
func isTuple(e any) bool { _, ok := e.(Tuple); return ok }

// isStr – isinstance(v, str).
func isStr(v any) bool { _, ok := v.(string); return ok }

// args – аргументы вызова e[2] ("f", "new") или e[1] ("newd") списком.
func lst(v any) []any { return items(v) }

var reRuText = pyre.MustCompile(`ru\s*=\s*'((?:[^']|'')*)'`, 0)

// staticText – static_text: текст выражения без исполнения: строка – как есть, НСтр("ru = '...'") – русский текст;
// иначе ok=false.
func staticText(e any) (string, bool) {
	if !truthy(e) {
		return "", false
	}
	if tk(e) == "c" {
		s, ok := tt(e, 1).(string)
		return s, ok
	}
	if tk(e) == "f" && tk(tt(e, 1)) == "n" {
		k := ts(tt(e, 1), 1)
		as := lst(tt(e, 2))
		if (k == "нстр" || k == "nstr") && len(as) > 0 && truthy(as[0]) && tk(as[0]) == "c" {
			if s, ok := tt(as[0], 1).(string); ok {
				if m := reRuText.Search(s); m != nil {
					return strings.ReplaceAll(m.Group(1), "''", "'"), true
				}
				return s, true
			}
		}
	}
	return "", false
}
