// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/bsl.py: дерево процедуры (кортежи Python).
package bsl

// Дерево процедуры – порт кортежей engine/core/bsl.py. Узел – указатель на структуру; Canon() отдаёт тот же кортеж,
// что Python (стенд сверяет дерево целиком). Строка (At) – номер строки модуля, как в Python.
//
// Операторы (Python): ("set", цель, выражение, строка), ("call", выражение, строка),
// ("if", [(условие, блок, строка условия)...], блок_иначе | None, строка), ("each", переменная, коллекция, блок, строка),
// ("for", переменная, от, до, блок, строка), ("while", условие, блок, строка), ("try", блок, блок_исключения, строка),
// ("ret", выражение | None, строка), ("cont", строка), ("brk", строка), ("raise", выражение | None, строка),
// ("var", [имена], строка).
// Выражения: ("c", значение), ("d", 'ГГГГММДДччммсс'), ("null",), ("n", ключ, имя), ("m", объект, ключ, имя),
// ("i", объект, индекс), ("f", вызываемое, [аргумент | None]), ("new", ключ_типа, [аргументы]), ("newd", [аргументы]),
// ("?", условие, да, нет), ("and"|"or", a, b), ("not", a), ("neg", a), ("op", знак, a, b). Ключ – имя в нижнем регистре.

import "github.com/1yes-pro/engine/internal/canon"

// Stmt – оператор.
type Stmt interface {
	canon.Dumper
	Line() int
	stmt()
}

// Expr – выражение.
type Expr interface {
	canon.Dumper
	expr()
}

// Block – блок операторов.
type Block []Stmt

func (b Block) Canon() any {
	out := make([]any, len(b))
	for i, s := range b {
		out[i] = s.Canon()
	}
	return out
}

// ---------- операторы ----------

// Set – присваивание: Цель = Значение.
type Set struct {
	Target, Value Expr
	At            int
}

// Call – оператор-вызов (выражение без присваивания).
type Call struct {
	X  Expr
	At int
}

// Branch – ветка Если/ИначеЕсли.
type Branch struct {
	Cond Expr
	Body Block
	At   int
}

// If – Если ... ИначеЕсли ... Иначе ... КонецЕсли. HasElse – есть ли «Иначе» (в Python None или блок, может быть пустым).
type If struct {
	Branches []Branch
	Else     Block
	HasElse  bool
	At       int
}

// Each – Для Каждого Var Из Coll Цикл.
type Each struct {
	Var  string
	Coll Expr
	Body Block
	At   int
}

// For – Для Var = From По To Цикл.
type For struct {
	Var      string
	From, To Expr
	Body     Block
	At       int
}

// While – Пока Cond Цикл.
type While struct {
	Cond Expr
	Body Block
	At   int
}

// Try – Попытка ... Исключение ... КонецПопытки.
type Try struct {
	Body, Except Block
	At           int
}

// Ret – Возврат [X]; X == nil – без значения.
type Ret struct {
	X  Expr
	At int
}

// Cont – Продолжить.
type Cont struct{ At int }

// Brk – Прервать.
type Brk struct{ At int }

// Raise – ВызватьИсключение [X]; X == nil – без значения.
type Raise struct {
	X  Expr
	At int
}

// Var – Перем имена (в нижнем регистре).
type Var struct {
	Names []string
	At    int
}

func (s *Set) Line() int   { return s.At }
func (s *Call) Line() int  { return s.At }
func (s *If) Line() int    { return s.At }
func (s *Each) Line() int  { return s.At }
func (s *For) Line() int   { return s.At }
func (s *While) Line() int { return s.At }
func (s *Try) Line() int   { return s.At }
func (s *Ret) Line() int   { return s.At }
func (s *Cont) Line() int  { return s.At }
func (s *Brk) Line() int   { return s.At }
func (s *Raise) Line() int { return s.At }
func (s *Var) Line() int   { return s.At }

func (*Set) stmt()   {}
func (*Call) stmt()  {}
func (*If) stmt()    {}
func (*Each) stmt()  {}
func (*For) stmt()   {}
func (*While) stmt() {}
func (*Try) stmt()   {}
func (*Ret) stmt()   {}
func (*Cont) stmt()  {}
func (*Brk) stmt()   {}
func (*Raise) stmt() {}
func (*Var) stmt()   {}

func (s *Set) Canon() any  { return []any{"set", s.Target.Canon(), s.Value.Canon(), s.At} }
func (s *Call) Canon() any { return []any{"call", s.X.Canon(), s.At} }
func (s *If) Canon() any {
	br := make([]any, len(s.Branches))
	for i, b := range s.Branches {
		br[i] = []any{b.Cond.Canon(), b.Body.Canon(), b.At}
	}
	var els any
	if s.HasElse {
		els = s.Else.Canon()
	}
	return []any{"if", br, els, s.At}
}
func (s *Each) Canon() any { return []any{"each", s.Var, s.Coll.Canon(), s.Body.Canon(), s.At} }
func (s *For) Canon() any {
	return []any{"for", s.Var, s.From.Canon(), s.To.Canon(), s.Body.Canon(), s.At}
}
func (s *While) Canon() any { return []any{"while", s.Cond.Canon(), s.Body.Canon(), s.At} }
func (s *Try) Canon() any   { return []any{"try", s.Body.Canon(), s.Except.Canon(), s.At} }
func (s *Ret) Canon() any   { return []any{"ret", optional(s.X), s.At} }
func (s *Cont) Canon() any  { return []any{"cont", s.At} }
func (s *Brk) Canon() any   { return []any{"brk", s.At} }
func (s *Raise) Canon() any { return []any{"raise", optional(s.X), s.At} }
func (s *Var) Canon() any   { return []any{"var", s.Names, s.At} }

// ---------- выражения ----------

// C – константа: nil (Неопределено), bool, string, int64, *big.Int (целое вне int64), float64 (число с точкой:
// в Python – float).
type C struct{ V any }

// D – литерал даты: 14 цифр ГГГГММДДччммсс.
type D struct{ Digits string }

// Null – NULL.
type Null struct{}

// N – имя: Key – в нижнем регистре, Name – как в тексте.
type N struct{ Key, Name string }

// M – свойство: X.Name.
type M struct {
	X         Expr
	Key, Name string
}

// I – индекс: X[Index].
type I struct{ X, Index Expr }

// F – вызов: Fn(Args); элемент Args == nil – пропущенный аргумент.
type F struct {
	Fn   Expr
	Args []Expr
}

// New – Новый Тип(Args); Type – имя типа в нижнем регистре.
type New struct {
	Type string
	Args []Expr
}

// NewD – Новый(Args): тип – первым аргументом.
type NewD struct{ Args []Expr }

// Cond – ?(Если, Тогда, Иначе).
type Cond struct{ If, Then, Else Expr }

// And – A И B.
type And struct{ A, B Expr }

// Or – A ИЛИ B.
type Or struct{ A, B Expr }

// Not – НЕ X.
type Not struct{ X Expr }

// Neg – -X.
type Neg struct{ X Expr }

// Op – бинарная операция: Sign – «=», «<>», «<», «>», «<=», «>=», «+», «-», «*», «/», «%».
type Op struct {
	Sign string
	A, B Expr
}

func (*C) expr()    {}
func (*D) expr()    {}
func (*Null) expr() {}
func (*N) expr()    {}
func (*M) expr()    {}
func (*I) expr()    {}
func (*F) expr()    {}
func (*New) expr()  {}
func (*NewD) expr() {}
func (*Cond) expr() {}
func (*And) expr()  {}
func (*Or) expr()   {}
func (*Not) expr()  {}
func (*Neg) expr()  {}
func (*Op) expr()   {}

func (e *C) Canon() any    { return []any{"c", e.V} }
func (e *D) Canon() any    { return []any{"d", e.Digits} }
func (e *Null) Canon() any { return []any{"null"} }
func (e *N) Canon() any    { return []any{"n", e.Key, e.Name} }
func (e *M) Canon() any    { return []any{"m", e.X.Canon(), e.Key, e.Name} }
func (e *I) Canon() any    { return []any{"i", e.X.Canon(), e.Index.Canon()} }
func (e *F) Canon() any    { return []any{"f", e.Fn.Canon(), args(e.Args)} }
func (e *New) Canon() any  { return []any{"new", e.Type, args(e.Args)} }
func (e *NewD) Canon() any { return []any{"newd", args(e.Args)} }
func (e *Cond) Canon() any { return []any{"?", e.If.Canon(), e.Then.Canon(), e.Else.Canon()} }
func (e *And) Canon() any  { return []any{"and", e.A.Canon(), e.B.Canon()} }
func (e *Or) Canon() any   { return []any{"or", e.A.Canon(), e.B.Canon()} }
func (e *Not) Canon() any  { return []any{"not", e.X.Canon()} }
func (e *Neg) Canon() any  { return []any{"neg", e.X.Canon()} }
func (e *Op) Canon() any   { return []any{"op", e.Sign, e.A.Canon(), e.B.Canon()} }

func optional(e Expr) any {
	if e == nil {
		return nil
	}
	return e.Canon()
}

func args(xs []Expr) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = optional(x)
	}
	return out
}

// Param – параметр процедуры: Key – имя в нижнем регистре, ByVal – Знач, Default – значение по умолчанию (nil – нет).
type Param struct {
	Key     string
	ByVal   bool
	Default Expr
}

// ProcAST – разобранная процедура: (параметры, тело) Python.
type ProcAST struct {
	Params []Param
	Body   Block
}

func (p *ProcAST) Canon() any {
	ps := make([]any, len(p.Params))
	for i, x := range p.Params {
		ps[i] = []any{x.Key, x.ByVal, optional(x.Default)}
	}
	return []any{ps, p.Body.Canon()}
}
