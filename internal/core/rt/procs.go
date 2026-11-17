// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/procs.py
package rt

import (
	"fmt"
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// procsState – поля раздела procs, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type procsState struct {
	// _may: разбор may_change – процедуры в разборе, рекурсивные попадания, ответы глубже предела
	mayProgress *Set[MayKey]
	mayHits     []MayKey
	mayDeep     int
	// _may_local: кадры разбора _changes
	mayLocal []*procMayFrame
	// _rf_busy: row_fields в разборе
	rfBusy *Set[RowKey]
	// sess_vals, sess_tried: начальные значения параметров сеанса (session_init)
	sessVals  *py.Dict[string, base.Value]
	sessTried *Set[string]
	// frameKeys – ключи кадра процедуры при прошлом вызове (значения – nil): кадр вызова с теми же ключами делит их
	// (procFrame)
	frameKeys map[*bsl.Proc]*base.Vars
	// FullDepth – full_depth: идёт действие платформы, которое 1С исполняет до конца (проведение объекта набора
	// примера): вложенным вызовам – остаток бюджета верхнего уровня (foreign)
	FullDepth int
	// spent – spent: вызовы, исчерпавшие свой бюджет в действии пользователя (spent_mark): ключ → бюджет; nil – нет
	spent map[procSpentKey]int
}

// procSpentKey – spent_key: действие пользователя, процедура, известные простые параметры.
type procSpentKey struct {
	action int
	name   string
	keys   string
}

// procMayFrame – кадр _may_local.
type procMayFrame struct {
	locals          *Set[string]
	name            string
	byval           bool
	rebind, returns bool
	depth           int
}

// procTarget – _callee: (модуль, процедура) или ("builtin", имя); nil – неизвестно.
type procTarget struct {
	Ctx     *base.ModuleCtx
	Key     string
	Builtin bool
}

// procChangeMethods – _CHANGE_METHODS: методы коллекций и объектов платформы, которые их меняют (вызов у параметра –
// изменение, may_change); остальные методы платформы значение не меняют (поиск, чтение, метаданные).
var procChangeMethods = procWords(`вставить insert удалить delete очистить clear добавить add установить set
    заполнить fill заполнитьзначения fillvalues загрузить load загрузитьколонку loadcolumn загрузитьзначения
    loadvalues свернуть groupby сортировать sort сортироватьпозначению sortbyvalue сортироватьпопредставлению
    sortbypresentation сдвинуть move установитьпараметр setparameter установитьзначение setvalue прочитать read
    записать write заполнитьпоумолчанию filldefault удалитьстроки`)

// procBuiltinChanges – _BUILTIN_CHANGES: встроенные функции, которые меняют аргумент (номер).
var procBuiltinChanges = map[string]map[int]bool{"заполнитьзначениясвойств": {0: true}, "fillpropertyvalues": {0: true},
	"значениевданныеформы": {1: true}, "valuetoformdata": {1: true}, "копироватьданныеформы": {1: true},
	"copyformdata": {1: true}}

const (
	procMayDepth = 20 // _MAY_DEPTH: глубже по вызовам – «может изменить»
	procRowDepth = 6  // _ROW_DEPTH: глубже по вызовам – «не только поля»
)

// procTableRead, procColsRead – _TABLE_READ, _COLS_READ: методы таблицы значений и коллекции колонок, которые её не
// меняют (row_fields).
var procTableRead = procWords(`количество count найти find найтистроки findrows выгрузить unload выгрузитьколонку
    unloadcolumn скопировать copy скопироватьколонки copycolumns итог total индекс indexof получить get вграница
    ubound`)
var procColsRead = procWords("найти find количество count получить get индекс indexof")

// procFreshMethods – _FRESH_METHODS: методы, которые возвращают новое значение, а не часть коллекции: результат – не
// псевдоним (may_change).
var procFreshMethods = procWords(`свойство property количество count выгрузить unload выгрузитьколонку unloadcolumn
    выгрузитьзначения unloadvalues скопировать copy скопироватьколонки copycolumns итог total индекс indexof вграница
    ubound содержиттип containstype пустой isempty получитьидентификатор getid проверитьзаполнение checkfilling
    уникальныйидентификатор uuid пустая получитьобъект getobject добавить add вставить insert`)

func procWords(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range splitNames(s) {
		out[w] = true
	}
	return out
}

// procSettled – _settled: значение известно целиком: не неизвестное, не одно из нескольких и не «может быть».
func procSettled(v base.Value) bool {
	if base.Unknown(v) {
		return false
	}
	switch v.(type) {
	case *base.OneOf, *base.Maybe, *base.MaybeLines:
		return false
	}
	return true
}

// procAST – proc.ast(): ошибка разбора – *bsl.Error (BslError); исключение Python разбора – дальше (py.Throw).
func procAST(p *bsl.Proc) (*bsl.ProcAST, *bsl.Error) {
	ast, err := p.AST()
	if err != nil {
		if pe, ok := err.(*bsl.PyError); ok {
			py.Throw(pe.Type, pe.Msg)
		}
		return nil, err.(*bsl.Error)
	}
	return ast, nil
}

// procAddOpt – x + n у бюджета (None + int – TypeError, как в Python).
func procAddOpt(x OptInt, n int) OptInt {
	if !x.Ok {
		py.Throw("TypeError", "unsupported operand type(s) for +: 'NoneType' and 'int'")
	}
	return SomeInt(x.V + n)
}

// procMinOpt – min(x, n) у бюджета (None – TypeError, как в Python).
func procMinOpt(x OptInt, n int) OptInt {
	if !x.Ok {
		py.Throw("TypeError", "'<' not supported between instances of 'int' and 'NoneType'")
	}
	return SomeInt(min(x.V, n))
}

// procPath – _path: путь выражения «А.Б[]» (переменная, свойства, элементы); ok = false – None.
func procPath(x bsl.Expr) (string, bool) {
	switch y := x.(type) {
	case *bsl.N:
		return y.Key, true
	case *bsl.M:
		if h, ok := procPath(y.X); ok {
			return h + "." + y.Key, true
		}
	case *bsl.I:
		if h, ok := procPath(y.X); ok {
			return h + "[]", true
		}
	}
	return "", false
}

// procRoot – _root: переменная, от которой идёт путь «А.Б[В]...» (свойство, элемент); ok = false – None.
func procRoot(x bsl.Expr) (string, bool) {
	for {
		switch y := x.(type) {
		case *bsl.M:
			x = y.X
			continue
		case *bsl.I:
			x = y.X
			continue
		case *bsl.N:
			return y.Key, true
		}
		return "", false
	}
}

// procNonNil – [x for x in args if x is not None].
func procNonNil(a []bsl.Expr) []bsl.Expr {
	out := []bsl.Expr{}
	for _, x := range a {
		if x != nil {
			out = append(out, x)
		}
	}
	return out
}

// procName – f"{ctx.name}.{(ctx.procs.get(key) or bsl.Proc(key, ...)).name}".
func procName(ctx *base.ModuleCtx, key string) string {
	if p, _ := ctx.Procs.Get(key); p != nil {
		return ctx.Name + "." + p.Name
	}
	return ctx.Name + "." + key
}

// ---------- row_fields ----------

// procRowScan – _RowScan: проход по телу процедуры – псевдонимы таблицы (T) и её строк (R), присвоенные поля строк.
// Любое другое употребление таблицы или строки (метод, который их меняет, передача неизвестно куда, свойство таблицы) –
// «не только поля» (ok = False).
type procRowScan struct {
	eng    *Engine
	ctx    *base.ModuleCtx
	depth  int
	T, R   *Set[string]
	fields *Set[string]
	param  string
	byval  bool
}

func (r *procRowScan) run(body bsl.Block, name string, byval bool, kind string) *Set[string] {
	if kind == "table" {
		r.T.Add(name)
	} else {
		r.R.Add(name)
	}
	r.param, r.byval = name, byval
	for range 6 {
		nt, nr := r.T.Len(), r.R.Len()
		if !r.block(body) {
			return nil
		}
		if r.T.Len() == nt && r.R.Len() == nr {
			return r.fields.Copy()
		}
	}
	return nil
}

func (r *procRowScan) role(x bsl.Expr) string {
	switch y := x.(type) {
	case *bsl.N:
		if r.T.Has(y.Key) {
			return "T"
		}
		if r.R.Has(y.Key) {
			return "R"
		}
	case *bsl.I:
		if r.role(y.X) == "T" {
			return "R"
		}
	case *bsl.F:
		if m, ok := y.Fn.(*bsl.M); ok && r.role(m.X) == "T" &&
			(m.Key == "найти" || m.Key == "find" || m.Key == "получить" || m.Key == "get") {
			return "R"
		}
	case *bsl.Cond:
		if got := r.role(y.Then); got != "" {
			return got
		}
		return r.role(y.Else)
	}
	return ""
}

// rooted – путь «Псевдоним.А.Б» / «Псевдоним[...]» → (псевдоним, первое свойство; "" – None); ok = false – None.
func (r *procRowScan) rooted(x bsl.Expr) (alias, first string, ok bool) {
	for {
		switch y := x.(type) {
		case *bsl.M:
			first, x = y.Key, y.X
			continue
		case *bsl.I:
			first = "\x00?"
			if c, ok := y.Index.(*bsl.C); ok {
				if s, ok := c.V.(string); ok {
					first = py.Lower(s)
				}
			}
			x = y.X
			continue
		case *bsl.N:
			if r.T.Has(y.Key) || r.R.Has(y.Key) {
				return y.Key, first, true
			}
		}
		return "", "", false
	}
}

func (r *procRowScan) block(b bsl.Block) bool {
	for _, s := range b {
		if s != nil && !r.stmt(s) {
			return false
		}
	}
	return true
}

func (r *procRowScan) stmt(s bsl.Stmt) bool {
	switch s := s.(type) {
	case *bsl.Set:
		if !r.expr(s.Value) {
			return false
		}
		if n, ok := s.Target.(*bsl.N); ok {
			if n.Key == r.param && !r.byval {
				return false // параметр по ссылке получил другое значение
			}
			switch r.role(s.Value) {
			case "T":
				r.T.Add(n.Key)
			case "R":
				r.R.Add(n.Key)
			}
			return true
		}
		alias, first, ok := r.rooted(s.Target)
		idx, isI := s.Target.(*bsl.I)
		if !ok {
			var base0 bsl.Expr
			switch t := s.Target.(type) {
			case *bsl.M:
				base0 = t.X
			case *bsl.I:
				base0 = t.X
			}
			return r.expr(base0) && (!isI || r.expr(idx.Index))
		}
		if r.R.Has(alias) && first != "" && first != "\x00?" {
			r.fields.Add(first) // Строка.Поле = ... (и Строка.Поле.Свойство = ...)
			return !isI || r.expr(idx.Index)
		}
		return false // свойство таблицы, строка по неизвестному имени поля
	case *bsl.Call:
		return s.X == nil || r.expr(s.X)
	case *bsl.Ret:
		return s.X == nil || r.expr(s.X)
	case *bsl.Raise:
		return s.X == nil || r.expr(s.X)
	case *bsl.If:
		for _, br := range s.Branches {
			if !(r.expr(br.Cond) && r.block(br.Body)) {
				return false
			}
		}
		return r.block(s.Else)
	case *bsl.Each:
		role := r.role(s.Coll)
		if role == "T" {
			r.R.Add(s.Var)
		} else if _, _, rooted := r.rooted(s.Coll); role != "" || (rooted && !r.cols(s.Coll)) {
			return false
		}
		return r.expr(s.Coll) && r.block(s.Body)
	case *bsl.For:
		return r.expr(s.From) && r.expr(s.To) && r.block(s.Body)
	case *bsl.While:
		return r.expr(s.Cond) && r.block(s.Body)
	case *bsl.Try:
		return r.block(s.Body) && r.block(s.Except)
	case *bsl.Var, *bsl.Brk, *bsl.Cont:
		return true
	}
	return false
}

func (r *procRowScan) cols(x bsl.Expr) bool {
	m, ok := x.(*bsl.M)
	return ok && (m.Key == "колонки" || m.Key == "columns") && r.role(m.X) == "T"
}

func (r *procRowScan) expr(x bsl.Expr) bool {
	switch y := x.(type) {
	case nil, *bsl.C, *bsl.D, *bsl.Null, *bsl.N:
		return true
	case *bsl.M:
		return r.expr(y.X)
	case *bsl.I:
		return r.expr(y.X) && r.expr(y.Index)
	case *bsl.Not:
		return r.expr(y.X)
	case *bsl.Neg:
		return r.expr(y.X)
	case *bsl.And:
		return r.expr(y.A) && r.expr(y.B)
	case *bsl.Or:
		return r.expr(y.A) && r.expr(y.B)
	case *bsl.Op:
		return r.expr(y.A) && r.expr(y.B)
	case *bsl.Cond:
		return r.expr(y.If) && r.expr(y.Then) && r.expr(y.Else)
	case *bsl.New:
		return r.newArgs(y.Args)
	case *bsl.NewD:
		return r.newArgs(y.Args)
	case *bsl.F:
		return r.call(y.Fn, y.Args)
	}
	return false
}

func (r *procRowScan) newArgs(a []bsl.Expr) bool {
	for _, x := range a {
		if x != nil && !(r.expr(x) && !r.passed(x)) {
			return false
		}
	}
	return true
}

// passed – аргумент – таблица, строка или их часть (уходит туда, где её могут изменить).
func (r *procRowScan) passed(x bsl.Expr) bool {
	if r.role(x) != "" {
		return true
	}
	_, _, ok := r.rooted(x)
	return ok
}

// allExpr – all(self.expr(x) for x in args if x is not None).
func (r *procRowScan) allExpr(args []bsl.Expr) bool {
	for _, x := range args {
		if x != nil && !r.expr(x) {
			return false
		}
	}
	return true
}

func (r *procRowScan) call(callee bsl.Expr, args []bsl.Expr) bool {
	eng := r.eng
	if m, ok := callee.(*bsl.M); ok {
		b, meth := m.X, m.Key
		role := r.role(b)
		if role == "T" {
			return procTableRead[meth] && r.allExpr(args)
		}
		if r.cols(b) {
			return procColsRead[meth] && r.allExpr(args)
		}
		if role == "R" {
			// строка: читающие методы (Свойство без второго параметра-приёмника из строки, ПолучитьИдентификатор)
			if !(meth == "свойство" || meth == "property" || meth == "получитьидентификатор" || meth == "getid") {
				return false
			}
			for _, x := range args {
				if x != nil && !(r.expr(x) && !r.passed(x)) {
					return false
				}
			}
			return true
		}
		if alias, first, ok := r.rooted(b); ok {
			if r.T.Has(alias) || first == "" || first == "\x00?" {
				return false
			}
			if procChangeMethods[meth] {
				r.fields.Add(first) // Строка.Поле.Добавить(...): меняется значение поля
			}
			return r.allExpr(args)
		}
	}
	switch c := callee.(type) {
	case *bsl.M:
		if !r.expr(c.X) {
			return false
		}
	case *bsl.I:
		if !r.expr(c.X) {
			return false
		}
	}
	anyPassed := false
	for _, x := range args {
		if x != nil && r.passed(x) {
			anyPassed = true
			break
		}
	}
	if !anyPassed {
		return r.allExpr(args)
	}
	target := eng.callee(r.ctx, callee)
	whole := false
	for _, x := range args {
		if x == nil {
			continue
		}
		if r.role(x) != "" {
			whole = true
		} else if alias, _, ok := r.rooted(x); ok && r.T.Has(alias) {
			whole = true
		}
	}
	if (target == nil || target.Builtin) && !whole {
		// значение поля строки – аргумент метода платформы или встроенной функции: читается (допущение, как у
		// may_change: свой аргумент в другой не кладут)
		return r.allExpr(args)
	}
	if target == nil {
		return false
	}
	if target.Builtin {
		changed := procBuiltinChanges[target.Key]
		for j, x := range args {
			if x == nil || !r.passed(x) || !changed[j] {
				continue
			}
			if (target.Key == "заполнитьзначениясвойств" || target.Key == "fillpropertyvalues") && j == 0 &&
				r.role(x) == "R" && len(args) > 2 && args[2] != nil {
				if c, ok := args[2].(*bsl.C); ok {
					if s, ok := c.V.(string); ok {
						for _, f := range strings.Split(s, ",") {
							if f = py.Strip(f); f != "" {
								r.fields.Add(py.Lower(f))
							}
						}
						continue
					}
				}
			}
			return false
		}
		return r.allExpr(args)
	}
	for j, x := range args {
		if x == nil || !r.passed(x) {
			continue
		}
		role := r.role(x)
		if role == "" {
			alias, first, ok := r.rooted(x)
			if ok && r.R.Has(alias) && first != "" && first != "\x00?" {
				r.fields.Add(first) // поле строки передано – его значение могут изменить
				continue
			}
			return false
		}
		kind := "row"
		if role == "T" {
			kind = "table"
		}
		sub := eng.RowFields(target.Ctx, target.Key, j, kind, r.depth+1)
		if sub == nil {
			return false
		}
		for _, f := range sub.Items() {
			r.fields.Add(f)
		}
	}
	return r.allExpr(args)
}

// ---------- может ли процедура изменить параметр ----------

// procMayChange – may_change: Может ли процедура key модуля ctx изменить свой параметр номер i: его содержимое
// (свойство, элемент, меняющий метод – и у того, что от него получено, по коду вызываемых процедур) или, если он не
// Знач, саму переменную у вызывающего. Неразобранное, неизвестное и перехваченное расширением – может.
func (e *Engine) procMayChange(ctx *base.ModuleCtx, key string, i int) bool {
	got := e.procEffects(ctx, key, i, 0)
	return got[0] || got[1]
}

// procEffects – effects: (меняет содержимое параметра, переприсваивает параметр по ссылке, возвращает его или его
// часть).
func (e *Engine) procEffects(ctx *base.ModuleCtx, key string, i, depth int) [3]bool {
	all := [3]bool{true, true, true}
	var proc *bsl.Proc
	if ctx != nil {
		proc, _ = ctx.Procs.Get(key)
	}
	if proc == nil || ctx.Chain.Has(key) {
		return all
	}
	k := MayKey{proc, i}
	if hit, ok := e.sh.MayChange[k]; ok {
		return hit
	}
	if e.mayProgress == nil {
		e.mayProgress = NewSet[MayKey]()
	}
	if e.mayProgress.Has(k) {
		e.mayHits = append(e.mayHits, k)
		return [3]bool{} // рекурсия: пока не меняет (наименьшая неподвижная точка), ответ – у начала цикла
	}
	if depth > procMayDepth {
		e.mayDeep++
		return all // глубже предела – может; от этого ответа зависящие не запоминаются
	}
	h0, d0 := len(e.mayHits), e.mayDeep
	e.mayProgress.Add(k)
	res := func() [3]bool {
		defer e.mayProgress.Discard(k)
		ast, err := procAST(proc)
		if err != nil || i >= len(ast.Params) {
			return all
		}
		return e.procChanges(ctx, proc, ast.Params[i], ast.Body, depth)
	}()
	closed := e.mayDeep == d0
	for _, x := range e.mayHits[h0:] {
		closed = closed && x == k
	}
	if closed {
		e.mayHits = e.mayHits[:h0] // циклы замкнулись здесь – ответ полный
		e.sh.MayChange[k] = res
	}
	return res
}

// procAliases – _aliases: значение выражения может быть параметром или его частью (псевдоним).
func (e *Engine) procAliases(ctx *base.ModuleCtx, x bsl.Expr, names *Set[string]) bool {
	switch y := x.(type) {
	case *bsl.N:
		return names.Has(y.Key)
	case *bsl.M:
		return e.procAliases(ctx, y.X, names) || procHolds(y.X, names)
	case *bsl.I:
		return e.procAliases(ctx, y.X, names) || procHolds(y.X, names)
	case *bsl.Cond:
		return e.procAliases(ctx, y.Then, names) || e.procAliases(ctx, y.Else, names)
	case *bsl.F:
		if m, ok := y.Fn.(*bsl.M); ok && (e.procAliases(ctx, m.X, names) || procHolds(m.X, names)) {
			return !procFreshMethods[m.Key]
		}
		target, tok := e.calleeOf(ctx, y.Fn)
		if tok && target.Builtin {
			return false
		}
		if tok { // процедура конфигурации: её результат – параметр или его часть?
			depth := 0
			if n := len(e.mayLocal); n > 0 {
				depth = e.mayLocal[n-1].depth + 1
			}
			for j, a := range y.Args {
				if a != nil && e.procAliases(ctx, a, names) && e.procEffects(target.Ctx, target.Key, j, depth)[2] {
					return true
				}
			}
			return false
		}
		for _, a := range y.Args {
			if a != nil && e.procAliases(ctx, a, names) {
				return true
			}
		}
	}
	return false
}

// procHolds – _holds: выражение – хранилище частей параметра (путь «\x00Массив» в names): его элементы и свойства –
// псевдонимы, а само оно – нет.
func procHolds(x bsl.Expr, names *Set[string]) bool {
	p, ok := procPath(x)
	return ok && names.Has("\x00"+p)
}

// KeptArgs – kept_args: номера аргументов, которые не исполненный вызов (бюджет, откат) не меняет – они остаются
// известными.
func (e *Engine) KeptArgs(ctx *base.ModuleCtx, key string, a []bsl.Expr) *Kept {
	out := &Kept{I: NewSet[int](), Ctx: ctx, Key: key}
	for i, x := range a {
		if x != nil && !e.procMayChange(ctx, key, i) {
			out.I.Add(i)
		}
	}
	return out
}

// ReboundArgs – rebound_args: под exact – номера аргументов, которые не исполненный вызов может только
// переприсвоить (параметр не Знач), не меняя содержимого: другое значение получает переменная вызывающего, а переданная
// коллекция (строка таблицы, структура) остаётся, как была (Havoc в UnknownCall).
func (e *Engine) ReboundArgs(ctx *base.ModuleCtx, key string, a []bsl.Expr) *Set[int] {
	out := NewSet[int]()
	if !e.Exact {
		return out
	}
	for i, x := range a {
		if x != nil {
			if eff := e.procEffects(ctx, key, i, 0); !eff[0] && eff[1] {
				out.Add(i)
			}
		}
	}
	return out
}

// procKeptRebound – keep=kept_args(...), rebind=rebound_args(...) у UnknownCall не исполненного вызова.
func (e *Engine) procKeptRebound(ctx *base.ModuleCtx, key string, a []bsl.Expr) *Kept {
	k := e.KeptArgs(ctx, key, a)
	k.Rebind = e.ReboundArgs(ctx, key, a)
	return k
}

// RowFields – row_fields: Что процедура key модуля ctx может изменить в переданной ей таблице значений (kind="table")
// или строке ("row"), если её не исполнили: frozenset полей строк, которые она присваивает (по тексту, с вызовами, куда
// передаёт таблицу или строку), или None – не только поля (строки, колонки, сама таблица ...
// kind "" у Python – "table"; nil – None.
func (e *Engine) RowFields(ctx *base.ModuleCtx, key string, i int, kind string, depth int) *Set[string] {
	if kind == "" {
		kind = "table"
	}
	var proc *bsl.Proc
	if ctx != nil {
		proc, _ = ctx.Procs.Get(key)
	}
	if proc == nil || ctx.Chain.Has(key) || depth > procRowDepth {
		return nil
	}
	k := RowKey{proc, i, kind}
	if hit, ok := e.sh.RowFields[k]; ok {
		return hit
	}
	if e.rfBusy == nil {
		e.rfBusy = NewSet[RowKey]()
	}
	if e.rfBusy.Has(k) {
		return nil // рекурсия – «не только поля»
	}
	e.rfBusy.Add(k)
	res := func() *Set[string] {
		defer e.rfBusy.Discard(k)
		ast, err := procAST(proc)
		if err != nil || i >= len(ast.Params) {
			return nil
		}
		scan := &procRowScan{eng: e, ctx: ctx, depth: depth, T: NewSet[string](), R: NewSet[string](),
			fields: NewSet[string]()}
		return scan.run(ast.Body, ast.Params[i].Key, ast.Params[i].ByVal, kind)
	}()
	e.sh.RowFields[k] = res
	return res
}

// procChanges – _changes: тело процедуры меняет параметр или то, что от него получено (псевдонимы и хранилища – по
// присваиваниям, циклам и вызовам, до неподвижной точки).
func (e *Engine) procChanges(ctx *base.ModuleCtx, proc *bsl.Proc, param bsl.Param, body bsl.Block, depth int) [3]bool {
	name, byval := param.Key, param.ByVal
	names := NewSet(name)
	locs, _ := proc.Locals()
	locals := NewSet(locs...)
	ast, _ := proc.AST()
	for _, p := range ast.Params {
		locals.Add(p.Key)
	}
	frame := &procMayFrame{locals: locals, name: name, byval: byval, depth: depth}
	e.mayLocal = append(e.mayLocal, frame)
	defer func() { e.mayLocal = e.mayLocal[:len(e.mayLocal)-1] }()
	for range 8 {
		n0 := names.Len()
		if e.procBlockChanges(ctx, body, name, byval, names, depth) {
			return [3]bool{true, true, true}
		}
		if names.Len() == n0 {
			return [3]bool{false, frame.rebind, frame.returns}
		}
	}
	return [3]bool{true, true, true}
}

func (e *Engine) procBlockChanges(ctx *base.ModuleCtx, block bsl.Block, name string, byval bool, names *Set[string],
	depth int) bool {
	fr := func() *procMayFrame { return e.mayLocal[len(e.mayLocal)-1] }
	for _, s := range block {
		switch s := s.(type) {
		case nil:
			continue
		case *bsl.Set:
			t, x := s.Target, s.Value
			if e.procExprChanges(ctx, t, names, depth) || e.procExprChanges(ctx, x, names, depth) {
				return true
			}
			var tb bsl.Expr
			switch tt := t.(type) {
			case *bsl.N:
				if tt.Key == name && !byval {
					fr().rebind = true // параметр по ссылке получил другое значение
				} else if e.procAliases(ctx, x, names) {
					names.Add(tt.Key)
				}
				continue
			case *bsl.M:
				tb = tt.X
			case *bsl.I:
				tb = tt.X
			}
			if e.procAliases(ctx, tb, names) {
				return true // свойство или элемент параметра (или того, что в хранилище)
			}
			if e.procAliases(ctx, x, names) {
				r, ok := procRoot(t)
				if p, pok := procPath(tb); ok && fr().locals.Has(r) && pok && p != "" {
					names.Add("\x00" + p) // часть параметра положили в локальное значение
				}
			}
		case *bsl.Call:
			if e.procExprChanges(ctx, s.X, names, depth) {
				return true
			}
		case *bsl.Raise:
			if e.procExprChanges(ctx, s.X, names, depth) {
				return true
			}
		case *bsl.Ret:
			if e.procExprChanges(ctx, s.X, names, depth) {
				return true
			}
			if e.procAliases(ctx, s.X, names) {
				fr().returns = true
			}
		case *bsl.If:
			for _, br := range s.Branches {
				if e.procExprChanges(ctx, br.Cond, names, depth) ||
					e.procBlockChanges(ctx, br.Body, name, byval, names, depth) {
					return true
				}
			}
			if e.procBlockChanges(ctx, s.Else, name, byval, names, depth) {
				return true
			}
		case *bsl.Each:
			if e.procExprChanges(ctx, s.Coll, names, depth) {
				return true
			}
			if e.procAliases(ctx, s.Coll, names) || procHolds(s.Coll, names) {
				names.Add(s.Var)
			}
			if e.procBlockChanges(ctx, s.Body, name, byval, names, depth) {
				return true
			}
		case *bsl.For:
			if e.procExprChanges(ctx, s.From, names, depth) || e.procExprChanges(ctx, s.To, names, depth) ||
				e.procBlockChanges(ctx, s.Body, name, byval, names, depth) {
				return true
			}
		case *bsl.While:
			if e.procExprChanges(ctx, s.Cond, names, depth) ||
				e.procBlockChanges(ctx, s.Body, name, byval, names, depth) {
				return true
			}
		case *bsl.Try:
			if e.procBlockChanges(ctx, s.Body, name, byval, names, depth) ||
				e.procBlockChanges(ctx, s.Except, name, byval, names, depth) {
				return true
			}
		case *bsl.Var, *bsl.Brk, *bsl.Cont:
		default:
			return true
		}
	}
	return false
}

// procExprChanges – _expr_changes: вызов в выражении может изменить параметр (или полученное от него). Допущение:
// вызванная процедура не кладёт части одного своего параметра в другой (переменную-аргумент вызывающего).
func (e *Engine) procExprChanges(ctx *base.ModuleCtx, x bsl.Expr, names *Set[string], depth int) bool {
	switch y := x.(type) {
	case *bsl.F:
		args := y.Args
		switch c := y.Fn.(type) {
		case *bsl.M:
			if e.procExprChanges(ctx, c.X, names, depth) {
				return true
			}
		case *bsl.I:
			if e.procExprChanges(ctx, c.X, names, depth) {
				return true
			}
		}
		for _, a := range args {
			if a != nil && e.procExprChanges(ctx, a, names, depth) {
				return true
			}
		}
		var passed []int
		for j, a := range args {
			if a != nil && e.procAliases(ctx, a, names) {
				passed = append(passed, j)
			}
		}
		m, isM := y.Fn.(*bsl.M)
		if isM && e.procAliases(ctx, m.X, names) {
			if procChangeMethods[m.Key] {
				return true // меняющий метод параметра или его части
			}
			for _, a := range args {
				if n, ok := a.(*bsl.N); ok {
					names.Add(n.Key) // Свойство(Ключ, Значение)
				}
			}
			return false
		}
		if len(passed) == 0 {
			return false
		}
		target, tok := e.calleeOf(ctx, y.Fn)
		r, rok := "", false
		if isM {
			r, rok = procRoot(m.X)
		}
		fr := e.mayLocal[len(e.mayLocal)-1]
		if !tok && rok && fr.locals.Has(r) {
			// метод локального значения, а не процедура модуля (Массив.Добавить(Строка)): аргументы он не меняет;
			// меняющий метод их хранит – значение становится хранилищем
			if p, ok := procPath(m.X); procChangeMethods[m.Key] && ok && p != "" {
				names.Add("\x00" + p)
			}
			return false
		}
		if !tok && rok && !procChangeMethods[m.Key] {
			if _, ok := e.Globals[r]; ok {
				return false // метод объекта платформы (Метаданные.НайтиПоПолномуИмени(Имя))
			}
		}
		if !tok {
			return true
		}
		if target.Builtin {
			// встроенная функция переменные-аргументы не связывает: меняет только свой аргумент-приёмник
			changed := procBuiltinChanges[target.Key]
			for _, j := range passed {
				if changed[j] {
					return true
				}
			}
			return false
		}
		for _, j := range passed {
			got := e.procEffects(target.Ctx, target.Key, j, depth+1)
			if got[0] {
				return true
			}
			n, isN := args[j].(*bsl.N)
			if got[1] && !isN {
				return true // переприсвоен путь внутри параметра – его свойство или элемент
			}
			if got[1] && n.Key == fr.name && !fr.byval {
				fr.rebind = true // переприсвоен сам параметр – у вызывающего
			}
		}
		return false
	case *bsl.M:
		return e.procExprChanges(ctx, y.X, names, depth)
	case *bsl.Not:
		return e.procExprChanges(ctx, y.X, names, depth)
	case *bsl.Neg:
		return e.procExprChanges(ctx, y.X, names, depth)
	case *bsl.I:
		return e.procExprChanges(ctx, y.X, names, depth) || e.procExprChanges(ctx, y.Index, names, depth)
	case *bsl.And:
		return e.procExprChanges(ctx, y.A, names, depth) || e.procExprChanges(ctx, y.B, names, depth)
	case *bsl.Or:
		return e.procExprChanges(ctx, y.A, names, depth) || e.procExprChanges(ctx, y.B, names, depth)
	case *bsl.Op:
		return e.procExprChanges(ctx, y.A, names, depth) || e.procExprChanges(ctx, y.B, names, depth)
	case *bsl.Cond:
		return e.procExprChanges(ctx, y.If, names, depth) || e.procExprChanges(ctx, y.Then, names, depth) ||
			e.procExprChanges(ctx, y.Else, names, depth)
	case *bsl.New:
		return e.procNewChanges(ctx, y.Args, names, depth)
	case *bsl.NewD:
		return e.procNewChanges(ctx, y.Args, names, depth)
	}
	return false
}

func (e *Engine) procNewChanges(ctx *base.ModuleCtx, a []bsl.Expr, names *Set[string], depth int) bool {
	for _, x := range a {
		if x != nil && e.procExprChanges(ctx, x, names, depth) {
			return true
		}
	}
	return false
}

// callee – _callee: куда ведёт вызов по тексту: (модуль, процедура), ("builtin", имя) или None – неизвестно.
func (e *Engine) callee(ctx *base.ModuleCtx, callee bsl.Expr) *procTarget {
	if t, ok := e.calleeOf(ctx, callee); ok {
		return &t
	}
	return nil
}

// calleeOf – callee значением: ok=false – None (разбор аргументов на каждом вызове – без выделения цели).
func (e *Engine) calleeOf(ctx *base.ModuleCtx, callee bsl.Expr) (procTarget, bool) {
	switch c := callee.(type) {
	case *bsl.N:
		key := c.Key
		if ctx.Has(key, false) {
			return procTarget{Ctx: ctx, Key: key}, true
		}
		_, bi := base.Builtins[key]
		if bi || base.Pure[key] || base.Noop[key] || ctx.Kind == "form" && base.FormMethods[key] {
			return procTarget{Key: key, Builtin: true}, true
		}
		if g, _ := e.Catalog.Global.Get(key); g != "" {
			if m := e.Module("common", "", g); m != nil && m.Has(key, true) {
				return procTarget{Ctx: m, Key: key}, true
			}
		}
	case *bsl.M:
		switch obj := c.X.(type) {
		case *bsl.N:
			if e.Catalog.Common.Has(obj.Key) {
				if m := e.Module("common", "", obj.Key); m != nil && m.Has(c.Key, true) {
					return procTarget{Ctx: m, Key: c.Key}, true
				}
				return procTarget{}, false
			}
		case *bsl.M:
			if n, ok := obj.X.(*bsl.N); ok {
				if t, ok := base.MetaColl.Get(n.Key); ok {
					if m := e.Module("manager", t, obj.Key); m != nil && m.Has(c.Key, true) {
						return procTarget{Ctx: m, Key: c.Key}, true
					}
					return procTarget{}, false
				}
			}
		}
	}
	return procTarget{}, false
}

// ---------- процедуры ----------

// RunChain – run_chain: Процедура модуля с перехватами расширений → (результат, состояние, значения параметров после
// вызова). ref – None (RunChainRef).
func (e *Engine) RunChain(ctx *base.ModuleCtx, key string, vals []base.Value, st *base.State, handler bool) (ret base.Value, fin *base.State, out []base.Value) {
	return e.RunChainRef(ctx, key, vals, st, handler, -1)
}

// ReuseLog – запись reuse_logs: что первый вызов функции ПовтИсп положил в журнал выражения (exact).
type ReuseLog struct {
	Dep []Dep
	Fo  []string
}

// RunChainRef – run_chain с ref: номер параметра, которому обработчик записи передал свой Отказ (cancelRef); -1 – None.
// Под exact повтор ПовтИсп кладёт в журнал выражения то же, что первый вызов (входы и метку вызова): решение по
// запомненному значению держится на тех же входах.
func (e *Engine) RunChainRef(ctx *base.ModuleCtx, key string, vals []base.Value, st *base.State, handler bool, ref int) (ret base.Value, fin *base.State, out []base.Value) {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	reuse, hasReuse := "", false
	var reuseFn func(string) bool
	if truthy(e.Sample) {
		reuseFn, _ = dictGet(e.Sample, "reuse").(func(string) bool)
	} else {
		reuseFn = e.ReuseFn
	}
	keys := make([]any, len(vals))
	known := true
	for i, v := range vals {
		keys[i] = base.ReuseKey(v)
		known = known && keys[i] != nil
	}
	rkeys, rknown := keys, known
	if !known && base.Ext && !e.Track && !truthy(e.Sample) { // (base.Ext) неизвестный аргумент ПовтИсп: ext_reuse.go
		rkeys, rknown = extReuseKeys(keys, vals)
	}
	if reuseFn != nil && ctx.Kind == "common" && ctx.Obj != "" && rknown {
		if reuseFn(ctx.Obj) {
			reuse, hasReuse = py.Lower(ctx.Obj)+"\x00"+key+"\x00"+fmt.Sprintf("%#v", rkeys), true
			if e.ReuseCache == nil {
				e.ReuseCache = py.NewDict[ReuseKey, base.Value]()
			}
			if got, ok := e.ReuseCache.Get(reuse); ok {
				if e.Exact && !truthy(e.Sample) {
					lg, ok := e.ReuseLogs[reuse]
					if !ok {
						py.Throw("KeyError", "reuse_logs")
					}
					e.DepLog = append(e.DepLog, lg.Dep...)
					e.FoLog = append(e.FoLog, lg.Fo...)
				}
				return got, st, vals
			}
			if got, ok := e.extReuseHit(reuse); ok { // (base.Ext) итог сценария отчёта: ext_reuse.go
				return got, st, vals
			}
		}
	}
	if hasReuse {
		d0, f0, w0 := len(e.DepLog), len(e.FoLog), e.extReuseWatch
		ret, st, out := e.procRunChain(ctx, key, vals, st, handler, ref)
		e.extReuseRecord(reuse, ret, d0, f0, w0)
		c, isColl := ret.(*base.Coll)
		if e.Track || ret != base.U && !(isColl && c.Kind == "?") {
			// пример мастера: и неизвестный результат – с теми же параметрами вызов его и повторит (служебный код в
			// вычисляемых полях компоновки исполнялся бы на каждую запись)
			e.ReuseCache.Set(reuse, ret)
			if e.Exact && !truthy(e.Sample) {
				if e.ReuseLogs == nil {
					e.ReuseLogs = map[ReuseKey]ReuseLog{}
				}
				e.ReuseLogs[reuse] = ReuseLog{slices.Clone(e.DepLog[min(d0, len(e.DepLog)):]),
					slices.Clone(e.FoLog[min(f0, len(e.FoLog)):])}
			}
		}
		return ret, st, out
	}
	if e.Rt().Mech.Repeat && !truthy(e.Sample) && !handler && ref < 0 && (ctx.Kind == "common" || ctx.Kind == "manager") &&
		known {
		obj := ctx.Obj
		if obj == "" {
			obj = ctx.Name
		}
		return e.procRunRepeat(ctx, key, vals, st, RepeatKey{ctx.Kind, obj, key, fmt.Sprintf("%#v", keys)})
	}
	return e.procRunChain(ctx, key, vals, st, handler, ref)
}

// procRunRepeat – run_repeat: повтор вызова: процедура общего модуля или модуля менеджера с теми же известными
// простыми параметрами, которая в первый раз ничего не изменила, – даёт то же самое без исполнения.
func (e *Engine) procRunRepeat(ctx *base.ModuleCtx, key string, vals []base.Value, st *base.State, rkey RepeatKey) (base.Value, *base.State, []base.Value) {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	rt := e.Rt()
	if got, ok := e.Repeat[rkey]; ok {
		if e.Trace != nil {
			e.Trace.NotRun(ctx, nil, key, "", e.CurLine)
		}
		e.FoLog = append(e.FoLog, got.Fo...)
		e.DepLog = append(e.DepLog, got.Dep...)
		return got.Ret, st, vals
	}
	gens := [3]int64{st.Mod.Gen, st.Obj.Gen, st.Items.Gen}
	nFo, nDep, w0 := len(e.FoLog), len(e.DepLog), rt.WM[1]
	type marksT struct {
		eff, impure, cut, over, skipped int
		truncated                       string
		events                          int
	}
	mark := func() marksT {
		n := 0
		if e.Trace != nil {
			n = len(e.Trace.Events)
		}
		return marksT{e.Eff, e.Impure, e.Cut.Len(), e.Over.Len(), len(e.Skipped), e.Truncated, n}
	}
	marks := mark()
	outer := rt.WM[0]
	rt.WM[0] = rt.LastUID
	ret, fin, out := func() (base.Value, *base.State, []base.Value) {
		defer func() { rt.WM[0] = outer }()
		return e.procRunChain(ctx, key, vals, st, false, -1)
	}()
	same := rt.WM[1] == w0 && [3]int64{fin.Mod.Gen, fin.Obj.Gen, fin.Items.Gen} == gens && base.Repeatable(ret) &&
		marks == mark()
	for i := 0; same && i < len(out) && i < len(vals); i++ {
		o, v := out[i], vals[i]
		same = base.Is(o, v) || base.SameExactType(o, v) && base.Eq(o, v)
	}
	if same {
		dep := []Dep{}
		for _, x := range e.DepLog[nDep:] {
			if x.T.In || x.T.Kind != Call {
				dep = append(dep, x)
			}
		}
		e.Repeat[rkey] = RepeatHit{ret, slices.Clone(e.FoLog[nFo:]), dep}
	}
	return ret, fin, out
}

// procRunChain – run_chain_: процедура и перехваты расширений (&Перед, &Вместо, &После, &ИзменениеИКонтроль) –
// слоями по расширениям (runLayer).
func (e *Engine) procRunChain(ctx *base.ModuleCtx, key string, vals []base.Value, st *base.State, handler bool, ref int) (base.Value, *base.State, []base.Value) {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	layers, _ := ctx.Chain.Get(key)
	main, _ := ctx.Procs.Get(key)
	if len(layers) == 0 {
		return e.procRunProc(main, vals, st, ctx, handler, ref)
	}
	// исходная – текст «изменения и контроля» последнего расширения, которое так её поменяло
	for i := len(layers) - 1; i >= 0; i-- {
		if layers[i].Change != nil {
			main = layers[i].Change
			break
		}
	}
	return e.runLayer(ctx, layers, len(layers)-1, main, vals, st, handler, ref)
}

// runLayer – run_layer: слой n перехватов процедуры (расширение по порядку применения: последнее – внешнее), как у
// платформы: его «перед», затем его «вместо» (ПродолжитьВызов в нём – слой n−1) или слой n−1, затем его «после».
// Слой −1 – исходная процедура main. ref – как у procRunProc. → (результат, состояние, значения параметров).
func (e *Engine) runLayer(ctx *base.ModuleCtx, layers []*base.Layer, n int, main *bsl.Proc, vals []base.Value, st *base.State, handler bool, ref int) (base.Value, *base.State, []base.Value) {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	if n < 0 {
		return e.procRunProc(main, vals, st, ctx, handler, ref)
	}
	layer := layers[n]
	for _, p := range layer.Before {
		_, st, vals = e.procRunProc(p, vals, st, ctx, handler, ref)
	}
	var ret base.Value
	if layer.Instead != nil {
		e.Cont = append(e.Cont, ContFrame{ctx, layers, n - 1, main})
		ret, st, vals = e.procRunProc(layer.Instead, vals, st, ctx, handler, ref)
		e.Cont = e.Cont[:len(e.Cont)-1]
	} else {
		ret, st, vals = e.runLayer(ctx, layers, n-1, main, vals, st, handler, ref)
	}
	for _, p := range layer.After {
		_, st, vals = e.procRunProc(p, vals, st, ctx, handler, ref)
	}
	return ret, st, vals
}

// procRunProc – run_proc: → (результат, состояние, значения параметров). Обработчик открытия (handler): путь, на
// котором Отказ = Истина или исключение, формы не даёт и отбрасывается; отказывают все пути – код обработчика не
// учитывается. В других процедурах путь с исключением обрывается, вызывающий продолжает остальными (оптимистично). ref
// – номер параметра, которому обработчик записи (cutRefused) передал свой Отказ (cancelRef; -1 – None): путь, где он
// Истина к выходу, обрывается, как у самого обработчика; отказали все пути – и путь вызывающего (Raise Refused).
func (e *Engine) procRunProc(proc *bsl.Proc, vals []base.Value, st *base.State, ctx *base.ModuleCtx, handler bool, ref int) (base.Value, *base.State, []base.Value) {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	if proc == nil {
		return base.U, st, vals
	}
	if e.extReuseRec && ctx != nil && e.extWatchedProc(ctx, proc) { // (base.Ext) ПовтИсп с правкой внутри: ext_reuse.go
		e.extReuseWatch++
	}
	rt := e.Rt()
	tr := e.Trace
	if e.Depth >= base.MaxDepth {
		if e.Truncated == "" {
			e.Truncated = fmt.Sprintf("вызовы глубже %d уровней не исполнены", base.MaxDepth)
		}
		if tr != nil {
			tr.NotRun(ctx, proc, "", "depth", e.CurLine)
		}
		return rt.Empty("?"), st, vals
	}
	onStack, anyUnknown := false, false
	for _, f := range e.Stack {
		onStack = onStack || f.Proc == proc
	}
	for _, v := range vals {
		anyUnknown = anyUnknown || base.Unknown(v)
	}
	if onStack && anyUnknown {
		// рекурсия по неизвестному значению: разбор его типа уходит во все ветки на каждом уровне – результат неизвестен,
		// переданное неизвестно (как у неисполненного вызова)
		for _, v := range vals {
			if c, ok := v.(*base.Coll); ok {
				e.HavocColl(c, NewSet[int64](), st)
			}
		}
		if tr != nil {
			tr.NotRun(ctx, proc, "", "recursion", e.CurLine)
		}
		out := make([]base.Value, len(vals))
		for i, v := range vals {
			switch v.(type) {
			case *base.Coll, *base.Sp:
				out[i] = v
			default:
				if v == base.Missing {
					out[i] = v
				} else {
					out[i] = base.U
				}
			}
		}
		return rt.Empty("?"), st, out
	}
	ast, perr := procAST(proc)
	if perr != nil {
		e.Note("не разобран код процедуры " + proc.Name + ": " + perr.Error())
		what := proc.Name
		if ctx != nil {
			what = ctx.Name + "." + proc.Name
		}
		e.Gap("код не разобран", what)
		if tr != nil {
			tr.NotRun(ctx, proc, "", "unparsed", e.CurLine)
		}
		return rt.Empty("?"), st, vals
	}
	params, body := ast.Params, ast.Body
	var saved *base.State
	if handler {
		saved = st.Fork()
	}
	alias := ""
	if ref >= 0 && ref < len(params) && !params[ref].ByVal {
		alias = params[ref].Key
	}
	if handler {
		e.Cancel = ""
		if len(params) > 0 && e.HasCancel {
			e.Cancel = params[0].Key
		}
		if !e.WriteCut { // обработчик записи (cutRefused): пути всей цепочки расширений – вместе
			e.Exits, e.ExitFo = NewSet[string](), NewSet[string]()
		}
		e.HandlerDepth = SomeInt(e.Depth + 1)
	}
	locs, _ := proc.Locals()
	var dflt map[string]base.Value // параметры, которые получили значение по умолчанию (вызов их не передал)
	pv := e.argVals(len(params))   // значения параметров (место – до PushOwn: кадр берёт их копией)
	for i, p := range params {
		var v base.Value = base.Missing
		if i < len(vals) {
			v = vals[i]
		}
		if v == base.Missing {
			if p.Default != nil {
				v = e.Eval(p.Default, st)
				if e.Movements {
					if dflt == nil {
						dflt = map[string]base.Value{}
					}
					dflt[p.Key] = v
				}
			} else {
				v = nil
			}
		}
		pv[i] = v
	}
	if base.Ext && !handler && tr != nil && e.extFacts != nil && len(e.extFacts.Watch) > 0 {
		e.extCallIn(ctx, proc, vals, st) // (base.Ext) аргументы вызова из процедуры правки (не события): ext_callout.go
	}
	st.PushOwn(e.procFrame(proc, params, pv, locs, ctx, st))
	e.Depth++
	if alias != "" {
		e.CancelAlias[e.Depth] = alias
	}
	nRef := e.Refusals
	e.Stack = append(e.Stack, Frame{proc, ctx})
	if e.Track {
		e.SrcPos = append(e.SrcPos, len(e.SrcLog))
	}
	if e.Movements {
		e.MovDflt = append(e.MovDflt, dflt)
	}
	line0 := e.CurLine // строка вызова: после возврата событиям вызывающего – его строка
	ci := 0
	if tr != nil {
		ci = tr.Enter(proc, ctx, line0, vals)
	}
	ea := len(e.extAfter) // (base.Ext) условия пути после раннего выхода – до конца процедуры (ext_when.go)
	e.extRuns++           // (base.Ext) исполненные процедуры – ext_called.go
	o := func() base.Out {
		defer func() {
			e.extAfter = e.extAfter[:ea]
			if alias != "" {
				delete(e.CancelAlias, e.Depth)
			}
			if base.Ext && len(e.extCur) > 0 {
				e.extCurDrop(e.Depth) // (base.Ext) ext_cur_row.go
			}
			e.Depth--
			e.Stack = e.Stack[:len(e.Stack)-1]
			if e.Track {
				e.SrcPos = e.SrcPos[:len(e.SrcPos)-1]
			}
			if e.Movements {
				e.MovDflt = e.MovDflt[:len(e.MovDflt)-1]
			}
			if handler {
				e.HandlerDepth = OptInt{}
			}
			if tr != nil {
				tr.Leave(ci)
			}
			e.CurLine = line0
		}()
		return e.Block(body, st)
	}()
	if o.N != nil {
		o.N.Ret = nil
		cut := alias
		if handler {
			cut = e.Cancel
		}
		if cut != "" {
			if c, _ := stmtTop(o.N).Get(cut); c == true {
				o.N = e.Dead("Отказ").N
			}
		}
	}
	fin := e.Join(o.N, o.R)
	if fin == nil { // все пути – исключение или отказ
		if handler && e.WriteCut {
			// обработчик записи: запись не идёт – Отказ
			out := []base.Value{true}
			if len(vals) > 1 {
				out = append(out, vals[1:]...)
			}
			return base.U, saved, out
		}
		if handler {
			why := ""
			if e.ExitFo.Len() > 0 {
				fos := slices.Clone(e.ExitFo.Items())
				slices.Sort(fos)
				why = " (условие на опции: " + strings.Join(fos, ", ") + ")"
			}
			exits := slices.Clone(e.Exits.Items())
			slices.Sort(exits)
			e.Note("форма не открывается при этих опциях и данных: " + proc.Name + " – " + strings.Join(exits, " или ") +
				why + " на всех путях; код обработчика не учтён")
			return base.U, saved, vals
		}
		if alias != "" && e.Refusals > nRef {
			panic(&base.Raise{What: proc.Name, Refused: true})
		}
		e.raisedAt = SomeInt(e.Depth) // все пути – исключение: глубина вызывающего (фоновое задание: bgRun)
		st.Pop()
		return base.U, st, vals
	}
	fr := fin.Pop()
	ret := fin.Ret
	fin.Ret = nil
	out := make([]base.Value, 0, max(len(params), len(vals)))
	for i, p := range params {
		if !p.ByVal {
			v, _ := fr.Get(p.Key)
			out = append(out, v)
		} else if i < len(vals) {
			out = append(out, vals[i])
		} else {
			out = append(out, base.Missing)
		}
	}
	if len(vals) > len(params) {
		out = append(out, vals[len(params):]...)
	}
	if base.Ext && tr != nil && e.extFacts != nil && len(e.extFacts.Watch) > 0 {
		e.extCallOut(ctx, proc, params, ret, out, fin) // (base.Ext) итог вызова процедуры правки: ext_callout.go
	}
	return ret, fin, out
}

// procFrame – кадр вызова: параметры со значениями pv, затем локальные (имя присваивается в процедуре и не свойство
// модуля: до присваивания – Неопределено; переменная модуля формы, которую процедура по директиве компиляции не видит, –
// тоже локальная). Ключи – как у прошлого вызова процедуры (обычно): кадр делит их (FrameOf), иначе – свои, и они –
// ключи следующего вызова.
func (e *Engine) procFrame(proc *bsl.Proc, params []bsl.Param, pv []base.Value, locs []string, ctx *base.ModuleCtx,
	st *base.State) *base.Vars {
	if tpl := e.frameKeys[proc]; tpl != nil && e.procSameFrame(tpl, proc, params, locs, ctx, st) {
		frame, buf := base.FrameOf(tpl)
		copy(buf, pv)
		return frame
	}
	frame := &base.Vars{}
	// места – под параметры и локальные
	frame.Reserve(len(params) + len(locs))
	for i, p := range params {
		frame.Set(p.Key, pv[i])
	}
	for _, k := range locs {
		if !frame.Has(k) && e.procLocal(k, proc, ctx, st) {
			frame.Set(k, nil)
		}
	}
	tpl := &base.Vars{}
	tpl.Grow(frame.Len())
	for _, k := range frame.Keys() {
		tpl.Append(k, nil)
	}
	if e.frameKeys == nil {
		e.frameKeys = map[*bsl.Proc]*base.Vars{}
	}
	e.frameKeys[proc] = tpl
	return frame
}

// procLocal – имя k процедуры – её локальная переменная, если его нет среди параметров (без побочных действий).
func (e *Engine) procLocal(k string, proc *bsl.Proc, ctx *base.ModuleCtx, st *base.State) bool {
	return !e.ModuleName(k, ctx, st) || e.Rt().Mech.Platform && ctx.VarHidden(k, proc)
}

// procSameFrame – ключи кадра этого вызова – ключи tpl по порядку: параметры – первые ключи (у повторов имени
// параметра – нет), локальная – следующий ключ, если procLocal, иначе её нет в кадре (она среди прежних ключей или
// procLocal ложно).
func (e *Engine) procSameFrame(tpl *base.Vars, proc *bsl.Proc, params []bsl.Param, locs []string,
	ctx *base.ModuleCtx, st *base.State) bool {
	keys := tpl.Keys()
	if len(keys) < len(params) {
		return false
	}
	for i, p := range params {
		if keys[i] != p.Key {
			return false
		}
	}
	pos := len(params)
	for _, k := range locs {
		if pos < len(keys) && keys[pos] == k {
			// ключи tpl разные: k среди прежних нет – в кадре, если она локальная
			if !e.procLocal(k, proc, ctx, st) {
				return false
			}
			pos++
			continue
		}
		if j := tpl.Index(k); j >= 0 && j < pos {
			continue // уже в кадре
		}
		if e.procLocal(k, proc, ctx, st) {
			return false
		}
	}
	return pos == len(keys)
}

// Invoke – invoke: Вызов процедуры модуля ctx.
func (e *Engine) Invoke(ctx *base.ModuleCtx, key string, a []bsl.Expr, st *base.State) base.Value {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	if base.Ext {
		e.extCodeCall(ctx) // сверх оракула: модули, которые вызывает код отчёта (ext_compose.go)
	}
	if e.Track && e.DcCalls != 0 && e.BudgetEnd.Ok && ctx.Kind == "common" && ctx.Obj != "" {
		if f, _ := dictGet(e.Sample, "reuse").(func(string) bool); f != nil && f(ctx.Obj) {
			w0, saved := e.Work(), e.DcCalls
			e.DcCalls = 0 // внутри – обычные бюджеты от её уровня
			ret := func() base.Value {
				defer func() { e.DcCalls = saved }()
				return e.Foreign(ctx, key, a, st, nil, 0)
			}()
			spent := e.Work() - w0
			if e.BudgetEnd.Ok {
				e.BudgetEnd, e.BudgetHard = SomeInt(e.BudgetEnd.V+spent), procAddOpt(e.BudgetHard, spent)
			}
			return ret
		}
	}
	if e.Track && ctx.Kind == "common" && len(a) > 0 && e.Bases.Len() > 0 && ctx.Name == base.InitialHandlers.Write[0] &&
		(key == py.Lower(base.InitialHandlers.Write[1]) || key == py.Lower(base.InitialHandlers.Write[2])) {
		var obj base.Value = base.U
		if a[0] != nil {
			obj = e.Eval(a[0], st)
		}
		if c, ok := obj.(*base.Coll); ok && c.Kind == "p:recobj" {
			e.Args(a[1:], st)
			e.RecobjMethod(c, "записать", []base.Value{}, st) // запись объекта базы примера (соглашение БСП)
			return nil
		}
	}
	if e.BudgetEnd.Ok && e.RecordsOn() && e.OwnModule(ctx) {
		return e.OwnCall(ctx, key, a, st)
	}
	if e.BudgetEnd.Ok && e.Work() > e.BudgetEnd.V {
		name := procName(ctx, key)
		e.Cut.Add(name)
		if e.PressChain {
			// цепочка формирования листа обрезана бюджетом – пробел платформы (canvas повторит формирование с остатком
			// бюджета, press_full)
			e.Gap("вызов вне бюджета", name)
		}
		if e.Trace != nil {
			e.Trace.NotRun(ctx, nil, key, "cut", e.CurLine)
		}
		return e.UnknownCall(a, st, nil, e.procKeptRebound(ctx, key, a))
	}
	if ctx.Kind != "form" && !e.BudgetEnd.Ok {
		return e.Foreign(ctx, key, a, st, nil, 0)
	}
	if e.BudgetBase.Ok && e.Depth-e.BudgetBase.V < len(base.Budgets) {
		return e.Foreign(ctx, key, a, st, nil, e.Depth-e.BudgetBase.V)
	}
	if truthy(e.Sample) && e.BudgetBase.Ok {
		// режим примерных данных: свой бюджет и глубже – служебный вызов в глубине не съедает бюджет вывода; в примере
		// мастера – доля оставшегося у вызывающего (цепочка расчёта отчёта идёт глубже уровней)
		level := len(base.Budgets) - 1
		if e.Track {
			level = len(base.Budgets)
		}
		return e.Foreign(ctx, key, a, st, nil, level)
	}
	vals := e.CallArgs(a, st)
	ret, fin, out := e.RunChainRef(ctx, key, vals, st, false, e.cancelRef(a))
	e.CopyBack(a, vals, out, fin, st)
	return ret
}

// cancelRef – cancel_ref: обработчик записи (cutRefused) в прогоне «из кода» (code): номер аргумента вызова –
// переменной Отказ на этой глубине (CancelVar), переданной как есть (по ссылке) → номер или -1 (None). Путь, где
// вложенная процедура отказала, обрывается на её выходе, а в 1С обработчик исполняется дальше: сообщения следующих
// проверок на нём не видны. Сравнению до и после правки (impact) важнее, чтобы вынесенная в процедуру проверка решалась
// так же, как на месте; журнал сценария формы перечисляет все проверки – там отказ обрывает путь только на выходе
// обработчика.
func (e *Engine) cancelRef(a []bsl.Expr) int {
	if !e.WriteCut || e.Code == nil {
		return -1
	}
	name := e.CancelVar()
	if name == "" {
		return -1
	}
	for i, x := range a {
		if n, ok := x.(*bsl.N); ok && n.Key == name {
			return i
		}
	}
	return -1
}

// Foreign – foreign: Вызов со своим бюджетом работы BUDGETS[level] (вложенный – не больше оставшегося у вызывающего) на
// копии пути.
// vals nil – None.
func (e *Engine) Foreign(ctx *base.ModuleCtx, key string, a []bsl.Expr, st *base.State, vals []base.Value, level int) base.Value {
	return e.ForeignH(ctx, key, a, st, vals, level, false)
}

// ForeignH – foreign с handler: обработчик (procRunProc).
func (e *Engine) ForeignH(ctx *base.ModuleCtx, key string, a []bsl.Expr, st *base.State, vals []base.Value, level int,
	handler bool) base.Value {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	name := procName(ctx, key)
	budget := e.Budgets[min(level, len(e.Budgets)-1)]
	if level == 0 && e.MovPosting {
		budget *= base.MoveBudgetX // режим движений: событие проведения 1С исполняет до записи наборов
	}
	if level != 0 && (e.Writing == "post" && !e.Exact || e.MovChanging) && !truthy(e.Sample) && e.BudgetEnd.Ok {
		// «Провести» сценария (write_scenario) – действие платформы, которое 1С исполняет до конца: вложенному вызову –
		// остаток бюджета вызова верхнего уровня, а не урезанный по уровню
		budget = max(budget, e.BudgetEnd.V-e.Work())
	}
	chain := false
	if truthy(e.Sample) {
		// режим примерных данных: параметры вычисляются в бюджете вызывающего (вызов в параметре – свой бюджет), по их
		// значениям – увеличенный бюджет для вызова, который работает с результатом примера
		if vals == nil {
			vals = e.CallArgs(a, st)
		}
		chain = e.Relevant(a, vals, st) || e.PressChain && level >= len(e.Budgets)
		if chain {
			budget = e.Boost
			if level >= len(e.Budgets) && e.BudgetEnd.Ok {
				// пример мастера, глубже уровней: доля оставшегося у вызывающего, но не меньше бюджета вызова второго
				// уровня; повтор формирования, которое доля обрезала (press_full), – остаток вызывающего
				rest := e.BudgetEnd.V - e.Work()
				if e.Pressing && truthy(dictGet(e.Sample, "press_full")) {
					budget = min(budget, rest)
				} else {
					budget = min(budget, max(e.Budgets[1], int(float64(rest)*base.DeepShare)))
				}
			}
		}
	}
	if level != 0 && e.FullDepth != 0 && e.BudgetEnd.Ok {
		// действие платформы, которое 1С исполняет до конца (проведение объекта набора примера, его обработчики
		// записи – sample_regs): вложенному вызову – остаток бюджета вызова верхнего уровня, а не урезанный по уровню
		budget = max(budget, e.BudgetEnd.V-e.Work())
	}
	over := -1
	if v, ok := e.Over.Get(name); ok {
		over = v
	}
	if over >= budget || e.spentHit(name, vals, budget) {
		if e.Trace != nil {
			e.Trace.NotRun(ctx, nil, key, "over", e.CurLine)
		}
		if len(procNonNil(a)) > 0 {
			return e.UnknownCall(a, st, vals, e.procKeptRebound(ctx, key, a))
		}
		return e.Rt().Empty("?")
	}
	top := chain && e.Track && e.Pressing && !e.PressChain
	if top {
		e.PressChain = true
		defer func() { e.PressChain = false }()
	}
	if level != 0 && !e.NestedFork {
		return e.procNested(ctx, key, a, st, name, budget, vals, handler)
	}
	return e.procForeignCall(ctx, key, a, st, vals, level, name, budget, handler)
}

// procForeignCall – foreign_call: вызов на копии пути со своим бюджетом; превысил вдвое – откат, результат
// неизвестен.
func (e *Engine) procForeignCall(ctx *base.ModuleCtx, key string, a []bsl.Expr, st *base.State, vals []base.Value, level int, name string, budget int, handler bool) base.Value {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	outerEnd, outerHard, outerBase := e.BudgetEnd, e.BudgetHard, e.BudgetBase
	w0 := e.Work()
	if level == 0 {
		e.BudgetEnd, e.BudgetHard, e.BudgetBase = SomeInt(w0+budget), SomeInt(w0+2*budget), SomeInt(e.Depth)
	} else {
		e.BudgetEnd, e.BudgetHard = procMinOpt(outerEnd, w0+budget), procMinOpt(outerHard, w0+2*budget)
	}
	work := st.Fork()
	m0, m1, why, visFo, m4, m5 := len(e.FoLog), len(e.Cont), e.Why.Copy(), e.VisFo.Copy(), len(e.DepLog), len(e.AffLog)
	m6 := len(e.baseRegLog)
	first := 0
	if e.Trace != nil {
		first = e.Trace.N
	}
	var ret base.Value
	hit := func() (hit bool) {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(*base.Budget); ok {
					hit = true
					return
				}
				e.BudgetEnd, e.BudgetHard, e.BudgetBase = outerEnd, outerHard, outerBase
				panic(r)
			}
		}()
		if vals == nil {
			vals = e.CallArgs(a, work)
		}
		r, fin, out := e.RunChainRef(ctx, key, vals, work, handler, e.cancelRef(a))
		e.CopyBack(a, vals, out, fin, work)
		ret = r
		return false
	}()
	if hit {
		if e.Trace != nil {
			e.Trace.Rollback(first)
		}
		e.FoLog, e.Cont = stmtCut(e.FoLog, m0), stmtCut(e.Cont, m1)
		e.DepLog, e.AffLog = stmtCut(e.DepLog, m4), stmtCut(e.AffLog, m5)
		e.Why, e.VisFo, e.RhsFo, e.RhsDep = why, visFo, []string{}, []Dep{}
		if e.Track {
			e.baseRegForget(m6) // что откаченный вызов записал в регистры базы примера – неизвестно
		}
		e.Over.Set(name, budget)
		e.Skipped = append(e.Skipped, name)
		if outerEnd.Ok { // откаченный вызов не расходует бюджет вызывающего: он ограничен сам
			outerEnd, outerHard = SomeInt(outerEnd.V+e.Work()-w0), procAddOpt(outerHard, e.Work()-w0)
		}
		e.BudgetEnd, e.BudgetHard, e.BudgetBase = outerEnd, outerHard, outerBase
		defer func() { e.BudgetEnd, e.BudgetHard, e.BudgetBase = outerEnd, outerHard, outerBase }()
		if len(procNonNil(a)) > 0 {
			return e.UnknownCall(a, st, nil, e.procKeptRebound(ctx, key, a))
		}
		return e.Rt().Empty("?")
	}
	e.BudgetEnd, e.BudgetHard, e.BudgetBase = outerEnd, outerHard, outerBase
	e.spentMark(name, vals, budget, w0, outerEnd)
	n, _ := e.Calls.Get(name)
	e.Calls.Set(name, n+1)
	st.Become(work)
	return ret
}

// spentHit – spent_hit: пример мастера: вызов name с теми же известными простыми параметрами в этом действии
// пользователя уже исчерпал такой же или больший бюджет (spentMark) – повтор исчерпал бы его так же: не исполняется,
// результат неизвестен (ERP: каждый поиск идентификатора объекта метаданных заново запускал полное обновление
// справочника БСП, не укладывавшееся в бюджет, – «Далее» 3 выходило за предел шагов действия).
func (e *Engine) spentHit(name string, vals []base.Value, budget int) bool {
	key, ok := e.spentKey(name, vals)
	if !ok {
		return false
	}
	got, has := e.spent[key]
	return has && got >= budget
}

// spentMark – spent_mark: вызов исчерпал свой бюджет (а не бюджет вызывающего) – запомнить на это действие (spentHit).
func (e *Engine) spentMark(name string, vals []base.Value, budget, w0 int, outerEnd OptInt) {
	key, ok := e.spentKey(name, vals)
	if ok && e.Work() > w0+budget && (!outerEnd.Ok || w0+budget <= outerEnd.V) {
		if e.spent == nil {
			e.spent = map[procSpentKey]int{}
		}
		e.spent[key] = budget
	}
}

// spentKey – spent_key: ключ вызова для spentHit: действие пользователя, процедура, известные простые параметры;
// ok false – None.
func (e *Engine) spentKey(name string, vals []base.Value) (procSpentKey, bool) {
	if !e.Track || vals == nil {
		return procSpentKey{}, false
	}
	keys := make([]any, len(vals))
	for i, v := range vals {
		if keys[i] = base.ReuseKey(v); keys[i] == nil {
			return procSpentKey{}, false
		}
	}
	return procSpentKey{e.Action0, name, fmt.Sprintf("%#v", keys)}, true
}

// procNested – nested: вложенный вызов другого модуля (внутри вызова из модуля формы) со своим бюджетом на том же
// пути, без копии. Превысил бюджет вдвое – исполнение формы повторяется (_Restart), этот вызов на повторе не
// исполняется.
func (e *Engine) procNested(ctx *base.ModuleCtx, key string, a []bsl.Expr, st *base.State, name string, budget int, vals []base.Value, handler bool) base.Value {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	outerEnd, outerHard := e.BudgetEnd, e.BudgetHard
	w0 := e.Work()
	e.BudgetEnd, e.BudgetHard = procMinOpt(outerEnd, w0+budget), procMinOpt(outerHard, w0+2*budget)
	ret := func() base.Value {
		defer func() {
			e.BudgetEnd, e.BudgetHard = outerEnd, outerHard
			if r := recover(); r != nil {
				if _, ok := r.(*base.Budget); ok {
					e.Over.Set(name, budget)
					panic(&base.Restart{})
				}
				panic(r)
			}
		}()
		if vals == nil {
			vals = e.CallArgs(a, st)
		}
		r, fin, out := e.RunChainRef(ctx, key, vals, st, handler, e.cancelRef(a))
		e.CopyBack(a, vals, out, fin, st)
		return r
	}()
	e.spentMark(name, vals, budget, w0, outerEnd)
	n, _ := e.Calls.Get(name)
	e.Calls.Set(name, n+1)
	return ret
}

// CallArgs – call_args: Значения аргументов вызова процедуры модуля (пропущенный – _MISSING).
// Крючок потока данных (flow.HOOKS): с потоком данных – обёртка Flow, иначе тело раздела.
func (e *Engine) CallArgs(a []bsl.Expr, st *base.State) []base.Value {
	if e.Trace != nil && e.Trace.Flow != nil {
		return e.Trace.Flow.CallArgs(a, st)
	}
	vals := e.callArgs0(a, st)
	if base.Ext && e.extFacts != nil && len(e.extFacts.Watch) > 0 {
		e.extArgX, e.extArgV = a, vals // (base.Ext) выражения аргументов – «вход вызова» (ext_callout.go)
	}
	return vals
}

// Ctx – ctx: Модуль, в котором сейчас исполняется код.
func (e *Engine) Ctx() *base.ModuleCtx {
	if n := len(e.Stack); n > 0 {
		return e.Stack[n-1].Ctx
	}
	return e.FormCtx
}

// CopyBack – copy_back: Параметры передаются по ссылке: переменная-аргумент получает значение параметра после вызова,
// свойство объекта и элемент коллекции – тоже (общий модуль ставит доступность поля: Процедура(Объект,
// Элементы.Поле.Доступность, ...); ERP подставляет таблицы в фрагменты текста отражения: ...
// Крючок потока данных (flow.HOOKS): с потоком данных – обёртка Flow, иначе тело раздела.
func (e *Engine) CopyBack(a []bsl.Expr, vals, out []base.Value, fin, st *base.State) {
	if e.Trace != nil && e.Trace.Flow != nil {
		e.Trace.Flow.CopyBack(a, vals, out, fin, st)
		return
	}
	e.copyBack0(a, vals, out, fin, st)
}

// copyBack0 – copy_back без потока данных (тело метода Python).
func (e *Engine) copyBack0(a []bsl.Expr, vals, out []base.Value, fin, st *base.State) {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	if fin != st {
		st.Become(fin)
	}
	saved := e.extCopyBack
	e.extCopyBack = base.Ext // (base.Ext) Ссылка своего объекта не меняется: ext_byref_ref.go
	defer func() { e.extCopyBack = saved }()
	for i := 0; i < len(a) && i < len(vals) && i < len(out); i++ {
		x, v0, v1 := a[i], vals[i], out[i]
		if x == nil || base.Is(v1, v0) || v1 == base.Missing {
			continue
		}
		switch y := x.(type) {
		case *bsl.N:
			e.Setvar(y.Key, v1, st)
		case *bsl.M, *bsl.I:
			// (base.Ext) свойство элемента формы – и неопределённым значением: ext_byref_items.go
			if e.Track || e.Rt().Mech.Platform || procSettled(v1) || base.Ext && extItemProp(x) {
				e.Assign(x, v1, st, 0)
			}
		}
	}
}

// Proceed – proceed: ПродолжитьВызов внутри &Вместо – следующий слой перехватов (расширение, применённое раньше), под
// ними – исходная процедура.
func (e *Engine) Proceed(a []bsl.Expr, st *base.State) base.Value {
	if len(e.Cont) == 0 {
		return e.UnknownCall(a, st, nil, nil)
	}
	c := e.Cont[len(e.Cont)-1]
	e.Cont = e.Cont[:len(e.Cont)-1]
	vals := e.CallArgs(a, st)
	ret, fin, out := e.runLayer(c.Ctx, c.Layers, c.N, c.Main, vals, st, false, e.cancelRef(a))
	e.Cont = append(e.Cont, c)
	e.CopyBack(a, vals, out, fin, st)
	return ret
}

// ---------- модули ----------

// Module – module: Модуль общий (kind="common", name) или менеджера / объекта (тип метаданных, имя) – ModuleCtx или
// None.
// t, name "" – None; nil – None.
func (e *Engine) Module(kind, t, name string) *base.ModuleCtx {
	low := e.Rt().LowerKey(name)
	key := ModKey{kind, t, low}
	if got, ok := e.Mods[key]; ok {
		return got
	}
	var ctx *base.ModuleCtx
	var proper string
	switch kind {
	case "session":
		proper = "МодульСеанса"
	case "common":
		proper, _ = e.Catalog.Common.Get(low)
	default:
		tt := t
		if tt == "" {
			tt = "None"
		}
		def := ""
		if kind == "object" || kind == "recordset" || t == "Constant" || base.Ext && kind == "service" {
			def = name // констант (и сервисов – rt/ext_direct.go) в каталоге нет
		}
		proper = base.Get(e.Catalog.Objects, tt+"."+low, def)
	}
	if proper != "" && e.Loader != nil {
		var texts []base.ModuleText
		if err := base.CatchAny(func() { texts = e.Loader(kind, t, proper) }); err != nil {
			// недоступный модуль – как неизвестный вызов
			texts = nil
			e.Note("модуль " + proper + " не прочитан: " + err.Error())
		}
		if len(texts) > 0 {
			label := proper
			if kind != "common" && kind != "session" {
				label = base.Get(base.RuKinds, t, t) + "." + proper
				switch kind {
				case "manager":
					label += ".МодульМенеджера"
				case "recordset":
					label += ".МодульНабораЗаписей"
				case "valuemanager":
					label += ".МодульМенеджераЗначения"
				default:
					label += ".МодульОбъекта"
				}
			}
			// модуль менеджера значения константы – модуль объекта: ЭтотОбъект, Значение (Engine.constWrite)
			mk := kind
			if kind == "valuemanager" {
				mk = "object"
			}
			ctx = base.NewModuleCtx(mk, label, texts, t, e.Rt().Mech.Exec)
			ctx.Obj = proper
		}
	}
	e.Mods[key] = ctx
	return ctx
}

// ---------- параметры сеанса ----------

// SessionParam – session_param: ПараметрыСеанса.Имя: что поставил код на этом пути (set_session_param); иначе допущение
// профиля о сеансе (особенность базы); иначе – как у платформы: значение, которое поставил обработчик
// УстановкаПараметровСеанса модуля сеанса при первом обращении (session_init); не поставил – неизвестно.
func (e *Engine) SessionParam(key, text string, st *base.State) base.Value {
	if v, ok := st.Mod.Get(base.Sess + key); ok {
		e.Impure++ // поставил код на этом пути
		return v
	}
	if v, ok := e.Session[key]; ok {
		return e.Rt().JsonValue(v)
	}
	// пример мастера, нажатия аналитика (press) – как у платформы: обработка исполняется до конца, а БСП держит в
	// параметрах сеанса учёт длительных операций (фоновые задания – bgRun); при открытии формы – как раньше
	if e.Rt().Mech.Session || e.Track && e.Pressing {
		return e.procSessionInit(key, text, st)
	}
	return base.U
}

// SessionFn – session_fn: Свойство сеанса, которое код читает функцией платформы (_SESSION_FNS:
// ПолучитьСкоростьКлиентскогоСоединения): допущение профиля о сеансе (session_parameters, ключ – «Имя()»), иначе
// значение сеанса тонкого клиента.
func (e *Engine) SessionFn(key string) base.Value {
	fn, ok := base.SessionFns.Get(key)
	if !ok {
		py.Throw("KeyError", py.ReprStr(key))
	}
	v := fn.Value
	if x, ok := e.Session[key+"()"]; ok {
		v = e.Rt().JsonValue(x)
	}
	if fn.Enum == "" {
		if _, ok := v.(bool); ok {
			return v
		}
		return base.U
	}
	if s, ok := v.(string); ok {
		canon, _ := base.SysenumCanon.Get(fn.Enum)
		return &base.SysVal{Enum: fn.Enum, Name: base.Get(canon, py.Lower(s), py.Lower(s))}
	}
	if _, ok := v.(*base.SysVal); ok {
		return v
	}
	return base.U
}

// ExclusiveMode – exclusive_mode: МонопольныйРежим(): что поставил код на этом пути (УстановитьМонопольныйРежим), иначе
// сеанс тонкого клиента – без монопольного режима (Ложь); пока создаётся база примера – неизвестно (обновление при
// первом запуске 1С исполняет, бывает, в монопольном режиме).
func (e *Engine) ExclusiveMode(st *base.State) base.Value {
	if v, ok := st.Mod.Get(base.Exclusive); ok {
		return v
	}
	for _, b := range e.Bases.Values() {
		if b != nil && dictGet(b, "state") == "building" {
			return base.U
		}
	}
	return false
}

// SetExclusiveMode – set_exclusive_mode: УстановитьМонопольныйРежим(Режим) – на пути исполнения (exclusive_mode).
func (e *Engine) SetExclusiveMode(v base.Value, st *base.State) {
	if _, ok := v.(bool); !ok {
		v = base.U
	}
	st.Put(st.Mod, base.Exclusive, v)
}

// SafeMode – safe_mode: БезопасныйРежим(): сеанс тонкого клиента – без безопасного режима (Ложь).
func (e *Engine) SafeMode(st *base.State) base.Value {
	var cur base.Value = false
	for i := range st.NFrames() {
		v, ok := st.FrameAt(i).Get(base.SafeMode)
		if !ok || v == false {
			continue
		}
		if cur == false || cur == base.U {
			cur = v
		}
	}
	return cur
}

// SetSafeMode – set_safe_mode: УстановитьБезопасныйРежим(Режим) – в кадре текущей процедуры (safe_mode).
func (e *Engine) SetSafeMode(v base.Value, st *base.State) {
	switch v.(type) {
	case bool, string:
	default:
		v = base.U
	}
	st.Put(stmtTop(st), base.SafeMode, v)
}

// SetSessionParam – set_session_param: ПараметрыСеанса.Имя = Значение – на пути исполнения (поверх профиля и начального
// значения).
func (e *Engine) SetSessionParam(key string, v base.Value, st *base.State) {
	if e.Rt().Mech.Session || e.Track && e.Pressing {
		st.Put(st.Mod, base.Sess+key, v)
	}
}

// procSessionInit – session_init: начальное значение параметра сеанса: при первом обращении к неустановленному
// параметру платформа вызывает УстановкаПараметровСеанса(ИменаПараметровСеанса) модуля сеанса, обработчик ставит его
// (и, бывает, соседние группой). Обработчик исполняется на копии пути как действие платформы (top_level); из неё
// берутся только параметры сеанса – одни на все пути. Один раз на параметр; не поставил – неизвестно.
func (e *Engine) procSessionInit(key, text string, st *base.State) base.Value {
	rt := e.Rt()
	if e.sessVals == nil {
		e.sessVals = py.NewDict[string, base.Value]()
	}
	if v, ok := e.sessVals.Get(key); ok {
		return v
	}
	if e.sessTried == nil {
		e.sessTried = NewSet[string]()
	}
	if e.sessTried.Has(key) {
		return base.U
	}
	e.sessTried.Add(key)
	ctx := e.Module("session", "", "")
	if ctx == nil || !ctx.Has("установкапараметровсеанса", false) {
		return base.U
	}
	name := e.MetaProper("SessionParameter", key, text)
	work := st.Fork()
	rt.Tok = work.Tok
	names := rt.Arr("array", name)
	e.TopLevel(func() {
		e.Foreign(ctx, "установкапараметровсеанса", []bsl.Expr{nil}, work, []base.Value{names}, 0)
	})
	saved := rt.Tok
	rt.Tok = rt.NextTok()
	func() {
		defer func() { rt.Tok = saved }()
		for _, k := range slices.Clone(work.Mod.Keys()) {
			x, _ := work.Mod.Get(k)
			if strings.HasPrefix(k, base.Sess) && !e.sessVals.Has(k[len(base.Sess):]) {
				if c, ok := x.(*base.Coll); ok {
					e.sessVals.Set(k[len(base.Sess):], e.Deep(c, work, nil))
				} else {
					e.sessVals.Set(k[len(base.Sess):], x)
				}
			}
		}
	}()
	if v, ok := e.sessVals.Get(key); ok {
		return v
	}
	return base.U
}

// ManagerCtx – manager_ctx: «документссылка.имя» → модуль менеджера этого объекта.
func (e *Engine) ManagerCtx(refType string) *base.ModuleCtx {
	pref, low, _ := strings.Cut(refType, ".")
	if t, _ := base.RefKind.Get(pref); t != "" {
		return e.Module("manager", t, low)
	}
	return nil
}

// ---------- слияние ----------

// Join – join.
func (e *Engine) Join(a, b *base.State) *base.State {
	if a == nil {
		return b
	}
	if b == nil || a == b {
		return a
	}
	rt := e.Rt()
	if !rt.Optimistic {
		return e.procJoinPaths(a, b)
	}
	rt.Mix.Pick, rt.Mix.Fill = false, false
	c0 := rt.Copied
	out := e.procJoinPaths(a, b)
	if rt.Mix.Pick && rt.Mix.Fill {
		// режим примерных данных: слияние взяло путь «Иначе» по разошедшимся известным значениям и заполнило его
		// неизвестное известным из первого пути – такого состояния не даёт ни один путь; слияние заново по пути «Иначе»,
		// его неизвестное остаётся неизвестным (работа – как у одного слияния)
		rt.Copied = c0
		rt.Mix.Else = true
		func() {
			defer func() { rt.Mix.Else = false }()
			out = e.procJoinPaths(a, b)
		}()
	}
	return out
}

// procJoinPaths – join_paths: слияние двух путей: свойства элементов, словари пути, тела коллекций, результат.
func (e *Engine) procJoinPaths(a, b *base.State) *base.State {
	rt := e.Rt()
	tok := rt.NextTok()
	var items *base.Vars
	if a.Items == b.Items || a.Items.Gen == b.Items.Gen {
		items = a.Items // ни один путь не менял свойства элементов после ветвления – общие (ничьи)
		items.Own = 0
	} else {
		items = e.procJoinItems(a, b, tok)
	}
	m := rt.JoinMerge(a, b, tok)
	loc, log := rt.JoinLocs(a, b, tok, m) // _join_bodies: свои тела a – без копии
	// кадры, которые ни один путь не менял после ветвления, – один и тот же словарь (копия при записи, State.put); свой
	// у a или b – через _jd: слитый путь делит его, и запись прежнего владельца должна копировать
	// (список кадров – свой, только если какой-то кадр слитого пути не тот же, что у a: иначе – общий с a, State.shf)
	// (верхний кадр – отдельно: под ним список – общий с a, если ни один кадр под верхним не сменился, – так почти всегда)
	at, bt := a.Tok, b.Tok
	n := min(a.NFrames(), b.NFrames())
	var under []*base.Vars // кадры под верхним, если какой-то из них не тот же, что у a; nil – общие с a
	var top *base.Vars
	for i := range n {
		x, y := a.FrameAt(i), b.FrameAt(i)
		f := x
		if x != y || x.Own == at || x.Own == bt {
			f = rt.Jd(x, y, nil, m, tok)
		}
		if i == n-1 {
			top = f
			break
		}
		if under == nil && f != x {
			under = make([]*base.Vars, n-1, n)
			for j := range i {
				under[j] = a.FrameAt(j)
			}
		}
		if under != nil {
			under[i] = f
		}
	}
	mod := rt.Jd(a.Mod, b.Mod, nil, m, tok)
	obj := rt.Jd(a.Obj, b.Obj, base.U, m, tok)
	ret := m(a.Ret, b.Ret)
	return rt.NewStateJoin(a, n, under, top, mod, items, obj, ret, loc, log, tok)
}

// procJoinItems – join_items: слияние свойств элементов двух путей – свои слитого пути (tok).
func (e *Engine) procJoinItems(a, b *base.State, tok int64) *base.Vars {
	rt := e.Rt()
	items := rt.NewVars(nil)
	items.Own = tok
	jp := rt.Jv
	if rt.Optimistic {
		jp = rt.JvStrict // свойства элементов – без оптимизма (_jv_strict)
	}
	keys := procUnion(a.Items.Keys(), b.Items.Keys(), a.Items.Has)
	items.Grow(len(keys))
	for _, k := range keys {
		va, _ := a.Items.Get(k)
		vb, _ := b.Items.Get(k)
		pa, _ := va.(*Dict)
		pb, _ := vb.(*Dict)
		if va == vb {
			items.Set(k, va)
			continue
		}
		if pa.Has("\x00seq") || pb.Has("\x00seq") { // создан или перенесён кодом (items_method)
			items.Set(k, e.procJoinPlaced(k, pa, pb))
			continue
		}
		props := procUnion(pa.Keys(), pb.Keys(), pa.Has)
		out := py.NewDict[string, any]()
		out.Grow(len(props))
		for _, p := range props {
			x, ok := pa.Get(p)
			if !ok {
				x = e.InitialProp(k, p, false)
			}
			y, ok := pb.Get(p)
			if !ok {
				y = e.InitialProp(k, p, false)
			}
			out.Set(p, jp(x, y))
		}
		items.Set(k, out)
	}
	return items
}

// procUnion – a.keys() | b.keys(): ключи a, затем только b (порядок set Python – conform/PYBUGS.md). Ключи b – все
// в a: сам a без копии (только для чтения: обход, словари слияния – новые).
func procUnion(a, b []string, inA func(string) bool) []string {
	n := 0
	for _, k := range b {
		if !inA(k) {
			n++
		}
	}
	if n == 0 {
		return a
	}
	out := make([]string, len(a), len(a)+n)
	copy(out, a)
	for _, k := range b {
		if !inA(k) {
			out = append(out, k)
		}
	}
	return out
}

// procJoinPlaced – join_placed: слияние свойств элемента, который код создал или перенёс: имя и порядок записи –
// известные (у двух путей одни и те же, если запись до ветвления), остальное – как у всех свойств.
func (e *Engine) procJoinPlaced(k string, pa, pb *Dict) *Dict {
	rt := e.Rt()
	made := pa.Has("\x00name") || pb.Has("\x00name")
	jp := rt.Jv
	if rt.Optimistic {
		jp = rt.JvStrict
	}
	na, nb := dictGet(pa, "\x00new"), dictGet(pb, "\x00new")
	if made && (na == nil) != (nb == nil) {
		// создан только в одном пути: есть ли он, неизвестно, а место и свойства – того пути, где создан
		one := pb
		if na != nil {
			one = pa
		}
		out := one.Copy()
		out.Set("\x00new", jp(na, nb))
		return out
	}
	out := py.NewDict[string, any]()
	for _, p := range procUnion(pa.Keys(), pb.Keys(), pa.Has) {
		x, ok := pa.Get(p)
		if !ok {
			x = e.InitialProp(k, p, made)
		}
		y, ok := pb.Get(p)
		if !ok {
			y = e.InitialProp(k, p, made)
		}
		out.Set(p, jp(x, y))
	}
	if made {
		v := dictGet(pa, "\x00name")
		if !stmtTruthy(v) {
			v = dictGet(pb, "\x00name")
		}
		out.Set("\x00name", v)
	}
	var seqs []int64
	for _, x := range []any{dictGet(pa, "\x00seq"), dictGet(pb, "\x00seq")} {
		switch s := x.(type) {
		case int64:
			seqs = append(seqs, s)
		case bool:
			if s {
				seqs = append(seqs, 1)
			} else {
				seqs = append(seqs, 0)
			}
		}
	}
	if len(seqs) > 0 {
		out.Set("\x00seq", slices.Min(seqs))
	}
	return out
}

// Merge – merge.
func (e *Engine) Merge(outs []base.Out) base.Out {
	o := base.Out{}
	for _, x := range outs {
		o.N = e.Join(o.N, x.N)
		o.R = e.Join(o.R, x.R)
		o.B = e.Join(o.B, x.B)
		o.C = e.Join(o.C, x.C)
	}
	return o
}

// InitialProp – initial_prop: Свойство элемента, пока код его не менял, – из Form.xml; у созданного кодом (made) –
// значения по умолчанию нового элемента.
func (e *Engine) InitialProp(key, p string, made bool) base.Value {
	it, _ := e.Form.Items.Get(key)
	if strings.HasPrefix(p, "\x00") || strings.HasPrefix(p, "p:") {
		switch {
		case p == "\x00new":
			return nil
		case p == "\x00del":
			return false
		case p == "\x00parent" && it != nil:
			return it.Parent
		case strings.HasPrefix(p, "\x00on:"):
			if it != nil {
				h, _ := it.Events.Get(p[4:])
				return h
			}
			return ""
		case strings.HasPrefix(p, "p:") && it != nil:
			return e.XmlProp(it, p[2:])
		case strings.HasPrefix(p, "p:") && made:
			return base.Get(base.NewItemDefaults, p[2:], base.Value(base.U))
		}
		return base.U
	}
	if it == nil {
		if made {
			return base.Get(base.NewDefaults, p, base.Value(base.U))
		}
		return base.U
	}
	switch p {
	case "текущаястраница":
		if it.Tag == "Pages" && len(it.Kids) > 0 {
			return &base.Item{Key: it.Kids[0]}
		}
		return base.U
	case "отображениестраниц":
		name := "нет"
		if it.Pages != "None" {
			name = it.Pages
			if name == "" {
				name = "авто"
			}
			name = py.Lower(name)
		}
		return &base.SysVal{Enum: "отображениестраницформы", Name: name}
	case "видимость":
		return it.Visible
	case "доступность":
		return it.Enabled
	case "толькопросмотр":
		return it.ReadOnly
	case "заголовок":
		return it.Title
	case "свернута":
		return it.Collapsed
	}
	return base.U
}

// callArgs0 – тело call_args: пропущенный аргумент – base.Missing.
func (e *Engine) callArgs0(a []bsl.Expr, st *base.State) []base.Value {
	out := e.argVals(len(a))
	for i, x := range a {
		if x != nil {
			out[i] = e.Eval(x, st)
		} else {
			out[i] = base.Missing
		}
	}
	return out
}
