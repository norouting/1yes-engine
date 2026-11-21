// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/rt/statements.py
package rt

import (
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// statementsState – поля раздела statements, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type statementsState struct {
	// rhsAst – rhs_ast: нажатия аналитика – правая часть присваивания, которое исполняется (PressCell); nil – None
	rhsAst bsl.Expr
	// Done – остановка прогона по времени (ctx.Done() вызывающего): закрыт – stmt бросает Cancelled; nil – без
	// остановки
	Done <-chan struct{}
	// formPaths – _form_paths: пути к данным полей формы из Form.xml (nil – не заведено)
	formPaths map[string]bool
	// vtCols – _vt_cols: uid коллекции колонок → (колонки, таблица), последние VT_COLS (nil – не заведено)
	vtCols *py.Dict[int64, [2]*base.Coll]
}

// stmtPyLimit – предел кадров Python: formcode.run поднимает его до 20000 (docs/interpreter.md, раздел 7).
const stmtPyLimit = 20000

// stmtCellOperands – Cells.OPERANDS: операндов условия в журнале ячеек.
const stmtCellOperands = 4

// stmtEnter – вход в функцию рекурсивного цикла исполнения: k кадров Python; глубже предела – RecursionError.
func (e *Engine) stmtEnter(k int) {
	e.pyDepth += k
	if e.pyDepth > stmtPyLimit {
		e.pyDepth -= k
		py.Throw("RecursionError", "maximum recursion depth exceeded")
	}
}

// stmtLeave – выход из функции, вошедшей stmtEnter(k).
func (e *Engine) stmtLeave(k int) { e.pyDepth -= k }

// stmtTry – f(); исключение платформы (_Raise) – результат (nil – не было); прочее идёт дальше.
func stmtTry(f func()) (r *base.Raise) {
	defer func() {
		if x := recover(); x != nil {
			if rr, ok := x.(*base.Raise); ok {
				r = rr
				return
			}
			panic(x)
		}
	}()
	f()
	return nil
}

// stmtCut – del s[n:] (короче n – как есть).
func stmtCut[T any](s []T, n int) []T {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// stmtTruthy – bool(v) Python у значений исполнителя: объекты (U, коллекции, атомы) – истина.
func stmtTruthy(v base.Value) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case []byte:
		return len(x) > 0
	}
	if base.IsNumber(v) {
		return !base.IsZero(v)
	}
	return true
}

// stmtItemProps – st.items.get(key) or {}: свойства элемента в пути (*Dict; nil – нет; читать, не менять).
func stmtItemProps(st *base.State, key string) *Dict {
	v, _ := st.Items.Get(key)
	d, _ := v.(*Dict)
	return d
}

// stmtItemWith – {**props, k1: v1, ...}: новый словарь свойств (старый ключ – на своём месте, новый – в конец).
func stmtItemWith(props *Dict, kv ...any) *Dict {
	d := props.Copy()
	for i := 0; i+1 < len(kv); i += 2 {
		d.Set(kv[i].(string), kv[i+1])
	}
	return d
}

// stmtGet – d.get(k, def).
func stmtGet(d *Dict, k string, def base.Value) base.Value {
	if v, ok := d.Get(k); ok {
		return v
	}
	return def
}

// stmtStr – str(v) в f-строке Python.
func stmtStr(v base.Value) string {
	if base.IsNumber(v) {
		if _, ok := v.(bool); !ok {
			return base.NumStr(v)
		}
	}
	return canon.PyStr(v)
}

// exprTag – вид узла выражения Python (e[0]).
func exprTag(x bsl.Expr) string {
	switch x.(type) {
	case *bsl.C:
		return "c"
	case *bsl.D:
		return "d"
	case *bsl.Null:
		return "null"
	case *bsl.N:
		return "n"
	case *bsl.M:
		return "m"
	case *bsl.I:
		return "i"
	case *bsl.F:
		return "f"
	case *bsl.New:
		return "new"
	case *bsl.NewD:
		return "newd"
	case *bsl.Cond:
		return "?"
	case *bsl.And:
		return "and"
	case *bsl.Or:
		return "or"
	case *bsl.Not:
		return "not"
	case *bsl.Neg:
		return "neg"
	case *bsl.Op:
		return "op"
	}
	return ""
}

// stmtSplitCall – _split_call: условие – вызов функции («Ф(...)», «Модуль.Ф(...)») или его отрицание → (выражение
// вызова, итог вызова в ветке «истина»); иначе nil.
func stmtSplitCall(cond bsl.Expr) (bsl.Expr, bool) {
	if n, ok := cond.(*bsl.Not); ok {
		got, yes := stmtSplitCall(n.X)
		if got == nil {
			return nil, false
		}
		return got, !yes
	}
	if f, ok := cond.(*bsl.F); ok {
		switch f.Fn.(type) {
		case *bsl.N, *bsl.M:
			return cond, true
		}
	}
	return nil, false
}

// stmtRightFuncs – _RIGHT_FUNCS: права пользователя (допущение – есть).
var stmtRightFuncs = map[string]bool{"рольдоступна": true, "isinrole": true, "праводоступа": true,
	"accessright": true, "привилегированныйрежим": true, "privilegedmode": true}

// stmtPlainExpr – _plain_expr: выражение без вызовов и конструкторов: его можно вычислить ещё раз без побочных
// действий.
func stmtPlainExpr(x bsl.Expr) bool {
	switch x.(type) {
	case nil:
		return true
	case *bsl.F, *bsl.New, *bsl.NewD:
		return false
	}
	for _, k := range exprKidsTuple(x) {
		if !stmtPlainExpr(k) {
			return false
		}
	}
	return true
}

// exprKidsTuple – части-кортежи выражения (e[1:], только кортежи: списки аргументов не входят).
func exprKidsTuple(x bsl.Expr) []bsl.Expr {
	switch x := x.(type) {
	case *bsl.F:
		return []bsl.Expr{x.Fn}
	case *bsl.New, *bsl.NewD:
		return nil
	}
	return exprKids(x)
}

// stmtUnknown – _unknown раздела: U или объект неизвестного вида (результат неисполненного вызова).
func stmtUnknown(v base.Value) bool {
	if v == base.U {
		return true
	}
	c, ok := v.(*base.Coll)
	return ok && c.Kind == "?" && !c.B.P().Has("\x00cols")
}

// stmtEmptyLike – _empty_like: пустое значение того же типа, что v (допущение «данных нет»).
func stmtEmptyLike(v base.Value) base.Value {
	switch x := v.(type) {
	case bool:
		return false
	case string:
		return ""
	case *base.Date:
		return base.EmptyDate
	case *base.Ref:
		return &base.Ref{Kind: "empty", Type: x.Type}
	}
	if base.Num(v) {
		return int64(0)
	}
	return nil
}

// stmtWithMaybeKeys – _with_maybe_keys: элементы структуры для обхода: известные ключи по порядку, «может быть»-ключи
// (mv) – MaybeItem после ключа, за которым они стояли в своём пути (нет его – в конце).
func stmtWithMaybeKeys(b *base.Body) []base.Value {
	type kv struct {
		k string
		v base.Value
	}
	var out []kv
	for k, x := range b.P().All() {
		if !x.Implicit {
			out = append(out, kv{k, &base.KV{Key: x.Name, Value: x.V}})
		}
	}
	for k, m := range b.Mv.All() {
		if m.E.Implicit {
			continue
		}
		pos := len(out)
		if !m.HasAfter {
			pos = 0
		}
		for i, x := range out {
			if m.HasAfter && x.k == m.After {
				pos = i + 1
				break
			}
		}
		out = slices.Insert(out, pos, kv{k, &base.MaybeItem{V: &base.KV{Key: m.E.Name, Value: m.E.V}}})
	}
	res := make([]base.Value, len(out))
	for i, x := range out {
		res[i] = x.v
	}
	return res
}

// stmtFlip – _FLIP: 0 < Т.Количество() → Т.Количество() > 0.
var stmtFlip = map[string]string{">": "<", ">=": "<=", "<": ">", "<=": ">=", "=": "=", "<>": "<>"}

// stmtNeg – _NEG: условие в ветке «ложь».
var stmtNeg = map[string]string{"=": "<>", "<>": "=", ">": "<=", ">=": "<", "<": ">=", "<=": ">"}

// stmtRowsCount – _rows_count: выражение – Т.Количество() (число строк), Т – переменная или цепочка свойств (вычислить
// её – без вызовов).
func stmtRowsCount(x bsl.Expr) bool {
	f, ok := x.(*bsl.F)
	if !ok {
		return false
	}
	m, ok := f.Fn.(*bsl.M)
	return ok && (m.Key == "количество" || m.Key == "count") && len(f.Args) == 0 && stmtPlainChain(m.X)
}

// stmtPlainChain – _plain: переменная или цепочка свойств.
func stmtPlainChain(x bsl.Expr) bool {
	switch y := x.(type) {
	case *bsl.N:
		return true
	case *bsl.M:
		return stmtPlainChain(y.X)
	}
	return false
}

// Block – block.
func (e *Engine) Block(stmts bsl.Block, st *base.State) base.Out {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	out := base.Out{}
	for _, s := range stmts {
		if st == nil {
			break
		}
		var o base.Out
		if r := stmtTry(func() { o = e.Stmt(s, st) }); r != nil { // исключение платформы: путь обрывается
			if e.Trace != nil && !r.Refused {
				e.Trace.Frontier("исключение платформы: " + r.What)
			}
			if e.HandlerDepth.Ok && e.Depth == e.HandlerDepth.V {
				if r.Refused {
					o = e.Dead("Отказ")
				} else {
					o = e.Dead("исключение")
				}
			} else {
				o = base.Out{}
			}
		}
		if o.R != nil {
			out.R = e.Join(out.R, o.R)
		}
		if o.B != nil {
			out.B = e.Join(out.B, o.B)
		}
		if o.C != nil {
			out.C = e.Join(out.C, o.C)
		}
		st = o.N
	}
	out.N = st
	return out
}

// tryBlock – try_block: Попытка в базе примера с историей или проведением: тело по операторам, как Block; исключение
// платформы (base.Raise) в операторе тела – путь идёт в блок Исключение с состоянием на момент исключения, как у
// платформы (исключение во вложенном вызове обрывает путь там, как раньше).
func (e *Engine) tryBlock(s *bsl.Try, st *base.State) base.Out {
	out := base.Out{}
	for _, x := range s.Body {
		if st == nil {
			break
		}
		var o base.Out
		r := stmtTry(func() {
			if _, ok := x.(*bsl.Raise); ok {
				panic(&base.Raise{What: "ВызватьИсключение"}) // ВызватьИсключение в теле Попытки – тоже в обработчик
			}
			o = e.Stmt(x, st)
		})
		if r != nil {
			if e.Trace != nil {
				e.Trace.Frontier("исключение платформы: " + r.What + " – обработчик Исключение")
			}
			o = e.Block(s.Except, st)
			out.R, out.B, out.C = e.Join(out.R, o.R), e.Join(out.B, o.B), e.Join(out.C, o.C)
			out.N = o.N
			return out
		}
		if o.R != nil {
			out.R = e.Join(out.R, o.R)
		}
		if o.B != nil {
			out.B = e.Join(out.B, o.B)
		}
		if o.C != nil {
			out.C = e.Join(out.C, o.C)
		}
		st = o.N
	}
	out.N = st
	return out
}

// Work – work: Работа исполнения: шаги и объекты, скопированные при ветвлениях (детерминированно, в отличие от
// времени).
func (e *Engine) Work() int {
	d := e.sh.Rt.Copied - e.Work0
	q := d / base.CopyUnit
	if d%base.CopyUnit != 0 && d < 0 {
		q-- // целочисленное деление Python – вниз
	}
	return e.Steps + int(q)
}

// Stmt – stmt.
func (e *Engine) Stmt(s bsl.Stmt, st *base.State) base.Out {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	return e.stmt0(s, st)
}

// stmt0 – тело Stmt (отдельно – как eval0).
func (e *Engine) stmt0(s bsl.Stmt, st *base.State) base.Out {
	if e.Done != nil {
		select {
		case <-e.Done:
			panic(Cancelled{})
		default:
		}
	}
	e.Steps++
	e.CurLine = s.Line()
	e.Rt().Tok = st.Tok
	if base.Ext && e.extFacts != nil && e.extFacts.Lines != nil {
		e.extLine(e.CurLine) // (base.Ext) строки процедур правки – ext_lines.go
	}
	if base.Ext && e.Exact && e.Trace != nil && e.Trace.Flow == nil && len(e.Stack) > 0 {
		e.extCompile() // модуль, который платформа не компилирует (ext_compile.go)
	}
	if e.BudgetHard.Ok && e.Work() > e.BudgetHard.V {
		panic(&base.Budget{})
	}
	if e.Work()-e.Action0 > base.MaxSteps {
		if e.Truncated == "" && e.Trace != nil {
			e.Trace.Frontier("больше " + strconv.Itoa(base.MaxSteps) + " шагов: дальше код не исполнен")
		}
		if e.Truncated == "" {
			e.Truncated = "больше " + strconv.Itoa(base.MaxSteps) + " шагов"
		}
		return base.Out{N: st}
	}
	switch s := s.(type) {
	case *bsl.Set:
		n0, d0 := len(e.FoLog), len(e.DepLog)
		v := e.Eval(s.Value, st)
		e.RhsFo, e.RhsDep = slices.Clone(e.FoLog[n0:]), slices.Clone(e.DepLog[d0:])
		if base.Ext {
			e.extCurRow(s, v, st) // (base.Ext) текущая строка таблицы формы – ext_cur_row.go
		}
		if m, ok := s.Target.(*bsl.M); ok && v == base.U && (e.Movements || e.BaseLive()) && (m.Key == "текст" || m.Key == "text") {
			e.MovJoin = e.MovTextParts(s.Value, st) // Запрос.Текст = СтрСоединить(...) с неизвестным
		}
		_, isM := s.Target.(*bsl.M)
		rhs := isM && len(e.Pressed) > 0
		if rhs {
			e.rhsAst = s.Value // нажатия аналитика: откуда значение колонки строки (PressCell)
		}
		// режим допущений до проведения: поле строки или структуры – из данных на допущениях (MovMarkSet) или
		// присвоено под условием своей процедуры над такими данными (ERP: статус указания серий – 0, когда склад
		// серии не использует)
		// у Python track – сам список assume_log (последний операнд «and»): его истинность проверяется заново после
		// присваивания, которое могло дописать в него допущение (conform/PYBUGS.md)
		mov := e.Movements && e.Assume && !e.MovPosting
		track := mov && len(e.AssumeLog) > 0
		var keys []string
		haveKeys := false
		if _, isI := s.Target.(*bsl.I); track && (isM || isI) {
			keys, haveKeys = e.movTaint(s.Value, st, true), true
			if len(e.MovConds) > 0 {
				for _, k := range e.movResetKeys(st) {
					if !slices.Contains(keys, k) {
						keys = append(keys, k)
					}
				}
			}
		}
		e.MovObjSet = OptStr{}
		tgt := e.MovTgt
		if e.Movements && !e.MovPosting {
			// имя цели «Объект[Имя] = ...» – MovSetData
			e.MovTgt = OptInt{}
			if _, isI := s.Target.(*bsl.I); isI {
				e.MovTgt = SomeInt(len(e.DepLog))
			}
		}
		e.Assign(s.Target, v, st, s.At)
		if base.Ext {
			e.extSet(s.Target, s.Value, v, st) // (base.Ext) присвоено правкой – ext_set.go
		}
		if haveKeys {
			e.MovMarkSet(s.Target, keys, st, "")
		}
		if mov && len(e.AssumeLog) > 0 && e.MovObjSet.Ok {
			// реквизит шапки до проведения: кто присвоил и на каких допущениях (MovAttrSet)
			if !haveKeys {
				keys = append(e.movTaint(s.Value, st, true), e.movResetKeys(st)...)
			}
			e.MovAttrSet(e.MovObjSet.V, st, keys)
		}
		e.MovTgt = tgt
		e.MovJoin = nil
		if rhs {
			e.rhsAst = nil
		}
		e.FoLog, e.DepLog = stmtCut(e.FoLog, n0), stmtCut(e.DepLog, d0)
		e.RhsFo, e.RhsDep = []string{}, []Dep{}
		if e.Trace != nil && e.Trace.Cells != nil {
			e.Trace.Cells.Assign(s.At, v)
		}
		return base.Out{N: st}
	case *bsl.Call:
		d0 := len(e.DepLog)
		e.StmtCallee = nil
		if f, ok := s.X.(*bsl.F); ok {
			e.StmtCallee = f.Fn // вызов процедуры: значение не нужно (gap)
		}
		// режим допущений до проведения: Структура.Вставить(Имя, значение из данных на допущениях) (MovMarkSet)
		var put *bsl.M
		var putArgs []bsl.Expr
		if f, ok := s.X.(*bsl.F); ok {
			if m, ok := f.Fn.(*bsl.M); ok && (m.Key == "вставить" || m.Key == "insert") && len(f.Args) == 2 &&
				f.Args[0] != nil && f.Args[1] != nil && e.Movements && e.Assume && !e.MovPosting && len(e.AssumeLog) > 0 {
				put, putArgs = m, f.Args
			}
		}
		var keys []string
		if put != nil {
			keys = e.movTaint(putArgs[1], st, true)
		}
		runs := e.extRuns
		e.Eval(s.X, st)
		if base.Ext {
			e.extCalled(s.X, runs, st) // (base.Ext) вызвано правкой – ext_called.go
		}
		e.DepLog = stmtCut(e.DepLog, d0)
		if put != nil {
			e.MovMarkSet(&bsl.I{X: put.X, Index: putArgs[0]}, keys, st, "")
		}
		return base.Out{N: st}
	case *bsl.If:
		return e.If(s, st)
	case *bsl.Each:
		d0 := len(e.DepLog)
		v := e.Eval(s.Coll, st)
		if base.Ext {
			e.extEachUndef(s.Coll, v, st) // (base.Ext) обход Неопределено: ext_arith_undef.go
		}
		if sp, ok := v.(*base.Sp); ok && e.extRegRecs != nil && sp.Kind == "meta" && strings.HasPrefix(sp.Name, "#") {
			e.extMetaEach = extEachMovements(s) // (base.Ext) ext_meta_coll.go
		}
		items, partial := e.IterateLoop(v, st)
		e.extMetaEach = false
		e.DepLog = stmtCut(e.DepLog, d0)
		if len(items) == 0 && !partial && e.Movements && e.Assume && !e.MovPosting && len(e.AssumeLog) > 0 {
			e.MovSkipLoop(s.Body, s.Coll, st) // пустая коллекция на допущениях: тело не исполнится
		}
		var key *TsLoopKey
		if sp, ok := v.(*base.Sp); ok && partial && e.Exact && e.Trace != nil && (sp.Kind == "table" || sp.Kind == "tablex") &&
			st.Obj.Has(py.Lower(sp.Name)) {
			key = &TsLoopKey{e.Depth, py.Lower(s.Var)}
			e.TsLoops[*key] = sp.Name // строки неизвестны: поля строки – событие row «может быть» (assign)
			defer delete(e.TsLoops, *key)
		}
		if ts := e.extFoundOf(v); key == nil && ts != "" && partial && e.Exact && e.Trace != nil &&
			st.Obj.Has(py.Lower(ts)) {
			key = &TsLoopKey{e.Depth, py.Lower(s.Var)}
			e.TsLoops[*key] = ts // (base.Ext) найденные строки той же табличной части – ext_found_rows.go
			defer delete(e.TsLoops, *key)
		}
		var maybe []base.Value
		if partial && e.Exact {
			maybe = e.MaybeItems(v, st)
		}
		return e.Loop(s.Var, items, partial, s.Body, st, s.At, maybe)
	case *bsl.For:
		d0 := len(e.DepLog)
		a := e.Eval(s.From, st)
		b := e.Eval(s.To, st)
		e.DepLog = stmtCut(e.DepLog, d0)
		if items, ok := stmtRange(a, b); ok {
			return e.Loop(s.Var, items, false, s.Body, st, s.At, nil)
		}
		return e.Loop(s.Var, []base.Value{}, true, s.Body, st, s.At, nil)
	case *bsl.While:
		return e.stmtWhile(s, st)
	case *bsl.Try:
		if base.Ext && len(s.Except) > 0 {
			if o, ok := e.extTryExcept(s, st); ok {
				return o // (base.Ext) допущение «исключение в Попытке» – ext_try.go
			}
		}
		// исключения не моделируются: обработчик не исполняется; что внутри Попытки, знает функция платформы,
		// исключение которой по известным значениям не обрывает путь, а даёт неизвестное (_date_ctor), и под exact
		// ошибка платформы (out_of_range). База примера «живая» – исключение платформы прямо в теле Попытки ведёт в
		// обработчик (tryBlock)
		e.Tries++
		defer func() { e.Tries-- }()
		if len(s.Except) > 0 && e.Track && e.BaseLive() {
			return e.tryBlock(s, st)
		}
		return e.Block(s.Body, st)
	case *bsl.Ret:
		if s.X != nil {
			st.Ret = e.Eval(s.X, st)
			if base.Ext && e.extFacts != nil && len(e.extFacts.Watch) > 0 {
				e.extRetSrc(s.X, st.Ret) // (base.Ext) какой Возврат функции правки сработал: ext_callout.go
			}
		} else {
			st.Ret = nil
		}
		if rw := e.RetWant; rw != nil && e.Depth == rw.Depth {
			if b, ok := st.Ret.(bool); ok && b != rw.Want.(bool) {
				rw.Cut++
				return base.Out{} // разделение по возвратам (split_cond): путь с другим итогом – не этот исход
			}
			rw.Kept++
		}
		if cut := e.CancelVar(); cut != "" {
			if c, _ := stmtTop(st).Get(cut); c == true {
				return e.Dead("Отказ") // обработчик открытия отказал: этот путь формы не даёт
			}
		}
		return base.Out{R: st}
	case *bsl.Cont:
		return base.Out{C: st}
	case *bsl.Brk:
		return base.Out{B: st}
	case *bsl.Raise:
		if e.Trace != nil {
			var text OptStr
			if s.X != nil {
				if t, ok := StaticText(s.X); ok {
					text = SomeStr(t)
				}
			}
			e.Trace.Raise(text, s.At, false)
		}
		if e.HandlerDepth.Ok && e.Depth == e.HandlerDepth.V {
			return e.Dead("исключение")
		}
		return base.Out{} // путь обрывается
	case *bsl.Var:
		for _, name := range s.Names {
			st.Put(stmtTop(st), name, nil)
		}
	}
	return base.Out{N: st}
}

// stmtRange – list(range(a, b + 1)) оператора «Для», если a и b – целые (a – не Булево) и b - a < MAX_ITER.
func stmtRange(a, b base.Value) ([]base.Value, bool) {
	if !base.IsIntV(a) || !base.IsIntV(b) {
		return nil, false
	}
	if _, ok := a.(bool); ok {
		return nil, false
	}
	x, y := base.Plain(a), base.Plain(b)
	if !py.Lt(py.Sub(y, x), int64(base.MaxIter)) {
		return nil, false
	}
	out := []base.Value{}
	for v := py.ToInt(x); py.Le(v, y); v = py.Add(v, int64(1)) {
		out = append(out, v)
	}
	return out, true
}

// UnsurePush – unsure_push: Журнал этапов: исполнение пошло по ветке под неизвестным условием строки line (Trace._event
// – under); guard – служебная проверка «Если А <> Б Тогда А = Б» (guard_if): итог на обеих ветках один.
func (e *Engine) UnsurePush(line int, guard bool) {
	if e.Trace != nil {
		call := -1
		if n := len(e.Trace.Stack); n > 0 {
			call = e.Trace.Stack[n-1]
		}
		e.UnsureAt = append(e.UnsureAt, UnsureMark{Call: call, Line: line, Guard: guard})
	}
}

// UnsurePop – unsure_pop.
func (e *Engine) UnsurePop() {
	if e.Trace != nil {
		e.UnsureAt = e.UnsureAt[:len(e.UnsureAt)-1]
	}
}

// stmtBranch – ветка Если (или Иначе): исполнение тела под своими опциями и входами условия, «может быть» – под
// неизвестным (cond_fo, cond_dep, uncertain, unsure_at; finally Python). when – (base.Ext) условие ветки текстом
// (ext_when.go); nil – нет.
func (e *Engine) stmtBranch(acc *Set[string], accd *Set[Tok], unsure bool, last int, guard func() bool,
	when func() string, f func()) {
	e.CondFo = append(e.CondFo, stmtSnap(acc))
	e.CondDep = append(e.CondDep, stmtSnap(accd))
	w := ""
	if unsure {
		e.Uncertain++
		g := guard != nil && guard()
		e.UnsurePush(last, g)
		if when != nil && !g {
			w = when()
		}
	}
	defer func() {
		e.CondFo = e.CondFo[:len(e.CondFo)-1]
		e.CondDep = e.CondDep[:len(e.CondDep)-1]
		if unsure {
			e.Uncertain--
			e.UnsurePop()
		}
	}()
	e.extWhenIn(w, f)
}

// stmtSnap – set(acc) для CondFo и CondDep: пустое – nil (эти списки только читают через Items, у nil – пусто).
func stmtSnap[K comparable](s *Set[K]) *Set[K] {
	if s.Len() == 0 {
		return nil
	}
	return s.Copy()
}

// If – if_. Крючок потока данных (flow.HOOKS): с потоком данных – обёртка Flow, иначе тело раздела (stmtIf).
func (e *Engine) If(s *bsl.If, st *base.State) base.Out {
	if e.Trace != nil && e.Trace.Flow != nil {
		return e.Trace.Flow.If(s, st)
	}
	return e.stmtIf(s, st)
}

// stmtIf – if_ без потока данных (тело метода Python).
func (e *Engine) stmtIf(s *bsl.If, st *base.State) base.Out {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	rt := e.Rt()
	// исходы веток и ветки для AfterFork – на стеке (если – на каждом шаге исполнения): ветки пишут исход в o, в
	// срез он попадает после ветки
	var outsBuf [4]base.Out
	var endsBuf [4]TraceBranch
	outs, ends := outsBuf[:0], endsBuf[:0]
	cur := st
	var acc Set[string] // опции и входы условий цепочки – на стеке: условие на каждом шаге исполнения
	var accd Set[Tok]
	last := 0 // строка последнего неизвестного условия цепочки: из-за него ветка «может быть»
	assumed := false
	defer func() {
		if assumed {
			e.extAssumedBranch--
		}
	}()
	// extNeg – (base.Ext) неизвестные условия веток выше по цепочке текстом, extExit – условия веток, которые всегда
	// выходят; только в процедуре правки (ext_when.go)
	var extNeg, extExit []string
	extOn := base.Ext && e.extWhenHere()
	// журнал: дальше дошли не всеми путями (Trace.AfterFork)
	var tr *Trace
	if e.Exact {
		tr = e.Trace
	}
	a0 := 0
	if tr != nil {
		a0 = tr.After
	}
	// режим допущений до проведения: условия цепочки – тем, кто присвоит под ними (MovConds, MovColSet), и код,
	// который из-за условия над данными на допущениях не исполнится (MovSkipRows)
	track := e.Movements && e.Assume && !e.MovPosting
	var conds []*MovCond
	c0 := len(e.MovConds)
	for i, br := range s.Branches {
		cond, body, line := br.Cond, br.Body, br.At
		n0, d0 := len(e.FoLog), len(e.DepLog)
		e.CurLine = line // ИначеЕсли – своя строка; после ветки по неизвестному – снова строка условия
		if base.Ext && e.extFacts != nil && e.extFacts.Lines != nil {
			e.extLine(line) // (base.Ext) строки процедур правки – ext_lines.go
		}
		var call bsl.Expr
		callYes := false
		if rt.Mech.Maybe && e.RetWant == nil && !truthy(e.Sample) && !e.Assume {
			call, callYes = stmtSplitCall(cond)
		}
		if e.Assume {
			e.EvCache = map[bsl.Expr]base.Value{}
		}
		var pre *base.State
		if call != nil {
			pre = cur.Fork()
		}
		v := base.Truth(e.extCond(cond, e.Eval(cond, cur), cur))
		var yes, no *base.State
		split := false
		if v == base.U && call != nil {
			out0, out1, ok := e.stmtSplitCond(call, pre)
			if ok {
				split = true
				// итог решают пути вызова: ветка «истина» – от путей, где условие истинно, дальше – от остальных
				yes, no = out0, out1
				if !callYes {
					yes, no = out1, out0
				}
				if yes == nil || no == nil {
					v = no == nil
					if no == nil {
						cur = yes
					} else {
						cur = no
					}
				}
			}
		}
		if e.Trace != nil && e.Trace.Cells != nil {
			e.stmtCellCond(cond, v, cur, line)
		}
		for _, f := range e.FoLog[n0:] {
			acc.Add(f)
		}
		for _, t := range e.CondSeen(d0, v).Items() {
			accd.Add(t)
		}
		e.FoLog = stmtCut(e.FoLog, n0)
		var by []string
		if v == base.U && e.Assume {
			v = e.AssumeCond(line, "если", cond, cur)
			by = slices.Clone(e.AssumeLog[max(len(e.AssumeLog)-1, 0):])
			if !assumed && e.extCodePosting() {
				assumed = true
				e.extAssumedBranch++
			}
		}
		if vb, ok := v.(bool); ok && e.Movements && e.MovPosting {
			var rest []bsl.Block
			if !vb {
				rest = []bsl.Block{body}
			} else {
				for _, b := range s.Branches[i+1:] {
					rest = append(rest, b.Body)
				}
				if s.HasElse && len(s.Else) > 0 {
					rest = append(rest, s.Else)
				}
			}
			if e.Assume {
				e.MovShadowIf(rest, cond, by, cur)
			}
			e.MovWhenIf(s, i, vb, rest, cur, &accd)
		}
		if track {
			conds = append(conds, &MovCond{Cond: cond, Depth: cur.NFrames()}) // ключи – по запросу (movResetKeys)
			if vb, ok := v.(bool); ok {
				var skipped []bsl.Block
				if !vb {
					skipped = []bsl.Block{body}
				} else {
					for _, b := range s.Branches[i+1:] {
						skipped = append(skipped, b.Body)
					}
					skipped = append(skipped, s.Else)
					if len(body) > 0 && len(e.Stack) > 0 {
						switch body[len(body)-1].(type) {
						case *bsl.Ret, *bsl.Raise:
							skipped = append(skipped, e.movCont(e.Stack[len(e.Stack)-1].Proc, s))
						}
					}
				}
				e.MovSkipRows(skipped, cond, by, cur)
			}
		}
		if v == false {
			if e.Trace != nil && len(body) > 0 {
				e.TraceEnsured(cond, body, cur, line)
			}
			continue
		}
		unsure := v == base.U || len(outs) > 0 // ветка после ветки по неизвестному условию – тоже «может быть»
		if v == base.U {
			last = line
		}
		guard := func() bool { return v == base.U && e.Trace != nil && e.GuardIf(s, cond) }
		var when func() string
		if extOn {
			when = func() string {
				if v == base.U {
					return e.extWhenBranch(extNeg, cond)
				}
				return e.extWhenBranch(extNeg, nil)
			}
		}
		stop, ran := false, false
		var o base.Out
		e.stmtBranch(&acc, &accd, unsure, last, guard, when, func() {
			if tr != nil {
				tr.After = a0
			}
			e.MovConds = append(e.MovConds, conds...)
			defer func() { e.MovConds = e.MovConds[:c0] }()
			if v == true {
				o, ran = e.Block(body, cur), true
				cur = nil
				stop = true
				return
			}
			var then *base.State
			if split {
				then, cur = yes, no
			} else {
				then = cur.Fork()
				if v == base.U && (base.Refinable[exprTag(cond)] || e.Exact && stmtRowsCount(cond)) {
					e.Refine(cond, true, then)
					e.Refine(cond, false, cur)
				}
			}
			o, ran = e.Block(body, then), true
		})
		if extOn && unsure && ran && extExits(o) {
			extExit = append(extExit, when())
		}
		if extOn && v == base.U {
			extNeg = append(extNeg, e.extCondText(cond))
		}
		if ran {
			outs = append(outs, o)
		}
		if tr != nil && len(outs) > len(ends) {
			ends = append(ends, TraceBranch{Unsure: unsure, O: outs[len(outs)-1], End: tr.After})
		}
		if stop {
			break
		}
	}
	if cur != nil {
		if s.HasElse {
			unsure := len(outs) > 0
			var when func() string
			if extOn {
				when = func() string { return e.extWhenBranch(extNeg, nil) }
			}
			var o base.Out
			e.stmtBranch(&acc, &accd, unsure, last, nil, when, func() {
				if tr != nil {
					tr.After = a0
				}
				e.MovConds = append(e.MovConds, conds...)
				defer func() { e.MovConds = e.MovConds[:c0] }()
				o = e.Block(s.Else, cur)
			})
			if extOn && unsure && extExits(o) {
				extExit = append(extExit, when())
			}
			outs = append(outs, o)
			if tr != nil && len(outs) > len(ends) {
				ends = append(ends, TraceBranch{Unsure: unsure, O: outs[len(outs)-1], End: tr.After})
			}
		} else {
			outs = append(outs, base.Out{N: cur})
		}
	}
	out := e.Merge(outs)
	if tr != nil {
		tr.After = tr.AfterFork(a0, ends, out.N != nil)
	}
	if extOn && out.N != nil {
		e.extAfterExit(extExit)
	}
	return out
}

// AssumeCond – assume_cond: Допущение (self.assume): условие строки line, которое данные не решили, → исход: заданный
// аналитиком (assume_set по ключу «Модуль.Процедура:строка») или по пустым данным (assume_truth: неизвестное значение –
// пустое того типа, с которым его сравнивают; в условии – Ложь; «Для каждого» – ...
// cond, st nil – None.
func (e *Engine) AssumeCond(line int, kind string, cond bsl.Expr, st *base.State) base.Value {
	proc, ctx := e.stmtWhere()
	pname := "-"
	if proc != nil {
		pname = proc.Name
	}
	key := ctx.Name + "." + pname + ":" + strconv.Itoa(line)
	var v base.Value = false
	if b, ok := e.AssumeSet[key].(bool); ok {
		v = b
	} else if cond != nil {
		v = e.stmtAssumeTruth(cond, st)
	}
	e.AssumeLog = append(e.AssumeLog, key)
	a, ok := e.Assumed.Get(key)
	if !ok || a == nil {
		var text base.Value
		if proc != nil && line != 0 && proc.Text != "" {
			lines := strings.Split(proc.Text, "\n")
			pl := proc.Line
			if pl == 0 {
				pl = 1
			}
			if k := line - pl; 0 <= k && k < len(lines) {
				text = py.Slice(py.Strip(lines[k]), 0, 200)
			}
		}
		ins := []any{}
		if e.Trace != nil && len(e.Trace.Events) > 0 {
			ev := e.Trace.Events[len(e.Trace.Events)-1]
			if ev.Kind == "decision" && ev.Line == line {
				for _, x := range anyList(stmtGet(ev.Data, "in", nil)) {
					t := anyList(x)
					name := t[2]
					if !stmtTruthy(name) {
						name = t[1]
					}
					ins = append(ins, []any{t[0], name, t[3]})
				}
			}
		}
		var pn any
		if proc != nil {
			pn = proc.Name
		}
		_, set := e.AssumeSet[key]
		a = NewDict("key", key, "module", ctx.Name, "proc", pn, "line", line, "kind", kind, "src", text, "in", ins,
			"value", v, "set", set, "n", 0)
		e.Assumed.Set(key, a)
	}
	n, _ := a.Get("n")
	a.Set("n", n.(int)+1)
	if e.Trace != nil {
		e.Trace.Assume(key, kind, v, line)
	}
	return v
}

// stmtWhere – self.stack[-1] if self.stack else (None, self.form_ctx).
func (e *Engine) stmtWhere() (*bsl.Proc, *base.ModuleCtx) {
	if n := len(e.Stack); n > 0 {
		return e.Stack[n-1].Proc, e.Stack[n-1].Ctx
	}
	return nil, e.FormCtx
}

// AssumeAttr – assume_attr: Допущение «пустая база»: неизвестное значение реквизита объекта (k – имя в нижнем регистре)
// – пустое значение его типа (составной тип – как было: неизвестно).
func (e *Engine) AssumeAttr(k string, v base.Value) base.Value {
	if !stmtUnknown(v) {
		return v
	}
	name := k
	var types []string
	found := false
	if e.Meta != nil && e.Meta.Meta != nil {
		for n, a := range e.Meta.Attrs.All() {
			if py.Lower(n) == k {
				name, types, found = n, a.Types, true
				break
			}
		}
	}
	if !found {
		types = base.Get(base.StdTypes, k, nil)
	}
	ev := base.EmptyValue(types)
	if ev == base.U || ev == nil {
		return v
	}
	e.AssumeNote("Объект."+name, "значение реквизита", ev, "", false)
	return ev
}

// AssumeNote – assume_note: Допущение на значение (assume_attr, col_value, объект «пустой базы» и его реквизит –
// q_assumed_objs): ключ – «Объект.Реквизит» / «Колонка» / «Справочник.Имя[.Реквизит]»; в assumed и журнал. title – как
// назвать (иначе – по реквизиту документа); given – значение задал аналитик.
// title "" – None.
func (e *Engine) AssumeNote(key, kind string, v base.Value, title string, given bool) {
	line := e.CurLine
	proc, ctx := e.stmtWhere()
	var pn any
	pname := "-"
	if proc != nil {
		pn, pname = proc.Name, proc.Name
	}
	where := ctx.Name + "." + pname + ":" + strconv.Itoa(line)
	e.AssumeLog = append(e.AssumeLog, key)
	a, ok := e.Assumed.Get(key)
	if !ok || a == nil {
		a = NewDict("key", key, "module", ctx.Name, "proc", pn, "line", line, "kind", kind, "src", where, "in", []any{},
			"value", v, "set", given, "n", 0)
		if title != "" {
			a.Set("title", title)
		}
		e.Assumed.Set(key, a)
		if kind == "значение реквизита" || kind == "значение колонки" {
			// есть ли на форме поле с этими данными: нет – служебное значение (идентификатор строки), его пользователь
			// не видит и не вводит
			p := key
			if strings.HasPrefix(key, "Объект.") {
				_, p, _ = strings.Cut(key, ".")
			}
			a.Set("on_form", e.stmtFormPaths()["объект."+py.Lower(p)])
		}
	}
	n, _ := a.Get("n")
	a.Set("n", n.(int)+1)
	if e.Trace != nil {
		e.Trace.Assume(key, kind, v, line)
	}
}

// stmtFormPaths – form_paths: пути к данным полей формы из Form.xml (DataPath, в нижнем регистре).
func (e *Engine) stmtFormPaths() map[string]bool {
	if e.formPaths == nil {
		e.formPaths = map[string]bool{}
		for _, it := range e.Form.Items.Values() {
			p, _ := it.XML.Get("DataPath")
			if p = py.Lower(p); p != "" {
				e.formPaths[p] = true
			}
		}
	}
	return e.formPaths
}

// stmtAssumeTruth – assume_truth: условие, которое данные не решили, – по пустым данным → Истина | Ложь.
func (e *Engine) stmtAssumeTruth(x bsl.Expr, st *base.State) bool {
	val := func(x bsl.Expr) base.Value {
		var got base.Value
		if f, ok := x.(*bsl.F); ok {
			got = base.U
			if g, ok := e.EvCache[x]; ok {
				got = g
			}
			if n, ok := f.Fn.(*bsl.N); ok && stmtRightFuncs[n.Key] {
				if stmtUnknown(got) {
					return true
				}
				return got
			}
			if m, ok := f.Fn.(*bsl.M); ok && (py.Lower(m.Key) == "пустой" || py.Lower(m.Key) == "isempty") &&
				stmtUnknown(got) {
				return true // результат запроса пустой базы – пуст
			}
		} else if stmtPlainExpr(x) {
			got = e.Quiet(x, st)
		} else {
			got = base.U
		}
		if stmtUnknown(got) {
			return base.U
		}
		return got
	}
	var tr func(x bsl.Expr) bool
	tr = func(x bsl.Expr) bool {
		switch y := x.(type) {
		case *bsl.Not:
			return !tr(y.X)
		case *bsl.And:
			return tr(y.A) && tr(y.B)
		case *bsl.Or:
			return tr(y.A) || tr(y.B)
		case *bsl.Op:
			switch y.Sign {
			case "=", "<>", "<", ">", "<=", ">=":
				a, b := val(y.A), val(y.B)
				if a == base.U && b == base.U {
					return y.Sign == "=" || y.Sign == "<=" || y.Sign == ">="
				}
				if a == base.U {
					a = stmtEmptyLike(b)
				}
				if b == base.U {
					b = stmtEmptyLike(a)
				}
				got, _ := base.Truth(e.Binop(y.Sign, a, b)).(bool)
				return got
			}
		}
		got, _ := base.Truth(val(x)).(bool)
		return got
	}
	return tr(x)
}

// stmtMarks – что split_cond восстанавливает после повторов вызова.
type stmtMarks struct {
	fo, cont, dep, aff, notes, movLog, condDep, condFo, eff, impure int
	why                                                             *py.Dict[string, string]
	visFo                                                           *py.Dict[string, *Set[string]]
	rhsFo                                                           []string
	rhsDep                                                          []Dep
	regWrites                                                       *py.Dict[Key2, *py.Dict[int64, []*py.Dict[string, base.Value]]]
	over                                                            *py.Dict[string, int]
	cut                                                             *Set[string]
	truncated                                                       string
	reuse                                                           *py.Dict[ReuseKey, base.Value]
	repeat                                                          map[RepeatKey]RepeatHit
	baseRegs                                                        *py.Dict[Key2, baseRows]
}

func stmtCopyMap[K comparable, V any](m map[K]V) map[K]V {
	out := make(map[K]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func (e *Engine) stmtMark() *stmtMarks {
	return &stmtMarks{len(e.FoLog), len(e.Cont), len(e.DepLog), len(e.AffLog), len(e.Notes), len(e.MovLog),
		len(e.CondDep), len(e.CondFo), e.Eff, e.Impure, e.Why.Copy(), e.VisFo.Copy(), slices.Clone(e.RhsFo),
		slices.Clone(e.RhsDep), e.RegWrites.Copy(), e.Over.Copy(), e.Cut.Copy(), e.Truncated, e.ReuseCache.Copy(),
		stmtCopyMap(e.Repeat), e.BaseRegs.Copy()}
}

func (e *Engine) stmtRestore(m *stmtMarks) {
	e.FoLog, e.Cont, e.DepLog = stmtCut(e.FoLog, m.fo), stmtCut(e.Cont, m.cont), stmtCut(e.DepLog, m.dep)
	e.AffLog, e.Notes, e.MovLog = stmtCut(e.AffLog, m.aff), stmtCut(e.Notes, m.notes), stmtCut(e.MovLog, m.movLog)
	e.Why, e.VisFo, e.RhsFo, e.RhsDep = m.why.Copy(), m.visFo.Copy(), slices.Clone(m.rhsFo), slices.Clone(m.rhsDep)
	if e.RhsFo == nil {
		e.RhsFo = []string{}
	}
	if e.RhsDep == nil {
		e.RhsDep = []Dep{}
	}
	e.RegWrites, e.Over, e.Cut, e.Truncated = m.regWrites.Copy(), m.over.Copy(), m.cut.Copy(), m.truncated
	e.CondDep, e.CondFo = stmtCut(e.CondDep, m.condDep), stmtCut(e.CondFo, m.condFo)
	e.Eff, e.Impure = m.eff, m.impure
	e.ReuseCache, e.Repeat = m.reuse.Copy(), stmtCopyMap(m.repeat) // итог с отбором – не итог функции
	if e.Track {
		e.BaseRegs = m.baseRegs.Copy()
	}
}

// stmtSplitCond – split_cond: разделение по возвратам: условие «Если Ф(...)» («Если Не Ф(...)»), итог функции
// неизвестен – вызов ещё раз от состояния до него с отбором путей по Возврат функции: только Истина, только Ложь
// (неизвестный итог – в обоих). → (состояние после путей с Истиной, после путей с Ложью) – nil у исхода без путей;
// ok = false – не функция модуля, не вышло. Повторы – без журнала этапов и без следа в журналах исполнителя и бюджете.
func (e *Engine) stmtSplitCond(call bsl.Expr, pre *base.State) (yes, no *base.State, ok bool) {
	rt := e.Rt()
	marks := e.stmtMark()
	trace, w0 := e.Trace, e.Work()
	var out []*base.State
	e.Trace = nil
	failed := func() bool {
		defer func() {
			e.Trace = trace
			spent := e.Work() - w0 // повторы не расходуют ни бюджет вызова, ни шаги действия
			if e.BudgetEnd.Ok {
				e.BudgetEnd, e.BudgetHard = SomeInt(e.BudgetEnd.V+spent), procAddOpt(e.BudgetHard, spent)
			}
			e.Action0 += spent
		}()
		uids := []int64{rt.LastUID}
		for _, want := range []bool{true, false} {
			f := pre.Fork()
			e.RetWant = &RetWant{Depth: e.Depth + 1, Want: want}
			var n, cut int
			budget := func() (hit bool) {
				defer func() {
					n, cut = e.RetWant.Kept, e.RetWant.Cut
					e.RetWant = nil
					e.stmtRestore(marks)
					if r := recover(); r != nil {
						if _, ok := r.(*base.Budget); ok {
							hit = true
							return
						}
						panic(r)
					}
				}()
				e.Eval(call, f)
				return false
			}()
			if budget {
				return true
			}
			uids = append(uids, rt.LastUID)
			if n == 0 && cut == 0 {
				return true // не функция модуля (Возврат не исполнялся): разделять нечего
			}
			if n != 0 {
				out = append(out, f)
			} else {
				out = append(out, nil) // путей с этим итогом нет – исхода нет
			}
		}
		rt.SplitEpoch(uids[0], uids[1], uids[2])
		return false
	}()
	if failed || out[0] == nil && out[1] == nil {
		return nil, nil, false
	}
	return out[0], out[1], true
}

// Refine – refine: Уточнение по условию ветки (want – условие в ней истинно или ложно): переменная или свойство со
// значением «объект или Неопределено» (Maybe), которое условие проверяет типом (ТипЗнч(X) = Тип("...")) или сравнением
// с Неопределено, в ветке становится тем, что условие допускает.
func (e *Engine) Refine(x bsl.Expr, want bool, st *base.State) {
	rt := e.Rt()
	switch y := x.(type) {
	case *bsl.Not:
		e.Refine(y.X, !want, st)
		return
	case *bsl.And, *bsl.Or:
		_, isAnd := y.(*bsl.And)
		a, b := stmtParts(y)
		if isAnd == want {
			e.Refine(a, want, st)
			e.Refine(b, want, st)
			return
		}
		ops := e.Ops[x]
		if ob, ok := ops[1].(bool); ok && ob == !want {
			e.Refine(a, want, st)
		} else if oa, ok := ops[0].(bool); ok && oa == !want {
			e.Refine(b, want, st)
		}
		return
	case *bsl.N:
		if e.Target(x, st) == base.U && e.stmtBoolVar(y.Key) {
			e.Assign(x, want, st, 0)
		}
		return
	case *bsl.F:
		if e.Exact && stmtRowsCount(y) {
			e.RefineRows(&bsl.Op{Sign: "<>", A: y, B: &bsl.C{V: int64(0)}}, want, st) // «Если Т.Количество() Тогда»
			return
		}
		m, ok := y.Fn.(*bsl.M)
		if !ok || !rt.Mech.Maybe || (m.Key != "свойство" && m.Key != "property") || len(y.Args) < 1 ||
			y.Args[0] == nil {
			return
		}
		// «Если Не С.Свойство(Ключ) Тогда С.Вставить(Ключ, ...)» с неизвестным ключом: в ветке, где Свойство – Ложь,
		// такого ключа в структуре нет – Вставить добавит новый, а не заменит известный (calls: struct Вставить)
		if !want {
			if c, ok := e.Quiet(m.X, st).(*base.Coll); ok && c.Kind == "struct" {
				if _, isStr := e.Quiet(y.Args[0], st).(string); !isStr {
					st.W(c).P().Set(base.Absent, base.H(true))
				}
			}
		}
		// «Если С.Свойство(Ключ, Значение) Тогда»: ключ «может быть» (пути разошлись, значение известно – mv) – в ветке
		// «есть» он есть на своём месте и Значение – его значение, в ветке «нет» – его нет, Значение – Неопределено
		c, _ := e.Quiet(m.X, st).(*base.Coll)
		key := e.Quiet(y.Args[0], st)
		if k, ok := key.(string); ok && c != nil && (c.Kind == "struct" || c.Kind == "fstruct") {
			var target bsl.Expr
			if len(y.Args) > 1 {
				target = y.Args[1]
			}
			e.stmtRefineMaybeKey(c, py.Lower(k), want, target, st)
		}
		return
	case *bsl.Op:
		if e.Exact {
			e.RefineRows(y, want, st)
		}
		if y.Sign != "=" && y.Sign != "<>" {
			return
		}
		eqv := want
		if y.Sign != "=" {
			eqv = !want
		}
		for _, p := range [][2]bsl.Expr{{y.A, y.B}, {y.B, y.A}} {
			a, b := p[0], p[1]
			if f, ok := a.(*bsl.F); ok {
				if n, ok := f.Fn.(*bsl.N); ok && (n.Key == "типзнч" || n.Key == "typeof") && len(f.Args) == 1 &&
					f.Args[0] != nil {
					if t := exprTag(f.Args[0]); t == "n" || t == "m" {
						x, isMaybe := e.Target(f.Args[0], st).(*base.Maybe)
						var t base.Value
						if isMaybe {
							t = e.Quiet(b, st)
						}
						if tv, ok := t.(*base.TypeV); isMaybe && ok {
							if tv.Name == "неопределено" {
								if eqv {
									e.Assign(f.Args[0], nil, st, 0)
								} else {
									e.Assign(f.Args[0], x.V, st, 0)
								}
							} else if base.Eq(e.TypeOf(x.V, st), tv) {
								if eqv {
									e.Assign(f.Args[0], x.V, st, 0)
								} else {
									e.Assign(f.Args[0], nil, st, 0)
								}
							}
						}
						return
					}
				}
			}
			if t := exprTag(a); t == "n" || t == "m" {
				if c, ok := b.(*bsl.C); ok && c.V == nil {
					if x, ok := e.Target(a, st).(*base.Maybe); ok {
						if eqv {
							e.Assign(a, nil, st, 0)
						} else {
							e.Assign(a, x.V, st, 0)
						}
					}
					return
				}
			}
		}
	}
}

// RefineRows – refine_rows: условие на число строк табличной части объекта, строк которой не знаем (Т.Количество() >
// 0, <> 0, >= n; в ветке «ложь» – Т.Количество() = 0): в ветке строк не меньше n – индекс меньше n не за её строками
// (outOfRange).
func (e *Engine) RefineRows(x *bsl.Op, want bool, st *base.State) {
	op, a, b := x.Sign, x.A, x.B
	if !stmtRowsCount(a) {
		f, ok := stmtFlip[op]
		if !ok {
			f = ""
		}
		op, a, b = f, b, a
	}
	c, isC := b.(*bsl.C)
	if op == "" || !stmtRowsCount(a) || !isC {
		return
	}
	switch c.V.(type) {
	case int64, *big.Int, float64:
	default:
		return
	}
	if !want {
		neg, ok := stmtNeg[op]
		if !ok {
			py.Throw("KeyError", py.ReprStr(op))
		}
		op = neg
	}
	var n0 *big.Int
	switch y := c.V.(type) {
	case int64:
		n0 = big.NewInt(y)
	case *big.Int:
		n0 = new(big.Int).Set(y)
	case float64:
		if math.IsInf(y, 0) {
			py.Throw("OverflowError", "cannot convert float infinity to integer")
		}
		n0, _ = new(big.Float).SetFloat64(math.Trunc(y)).Int(nil)
	}
	n := new(big.Int)
	switch op {
	case ">":
		n.Add(n0, big.NewInt(1))
	case ">=", "=":
		n.Set(n0)
	case "<>":
		if n0.Sign() == 0 {
			n.SetInt64(1)
		}
	}
	v := e.Quiet(a.(*bsl.F).Fn.(*bsl.M).X, st)
	// табличная часть объекта модуля – по имени, коллекция строк (данные формы, объект в переменной) – по uid
	key := ""
	switch y := v.(type) {
	case *base.Sp:
		if y.Kind == "table" || y.Kind == "tablex" {
			key = py.Lower(y.Name)
		}
	case *base.Coll:
		if y.Kind == "p:vt" && st.R(y).P().Has("\x00ts") {
			key = "#" + strconv.FormatInt(y.UID, 10)
		}
	}
	if n.Sign() <= 0 || key == "" {
		return
	}
	var nv int64 = math.MaxInt64 // больше int64 строк не бывает: защищает любой индекс
	if n.IsInt64() {
		nv = n.Int64()
	}
	st.Put(stmtTop(st), "\x00rows."+key, nv)
}

// stmtParts – части «И» / «Или».
func stmtParts(x bsl.Expr) (bsl.Expr, bsl.Expr) {
	if a, ok := x.(*bsl.And); ok {
		return a.A, a.B
	}
	o := x.(*bsl.Or)
	return o.A, o.B
}

// stmtRefineMaybeKey – refine_maybe_key: уточнение по Свойство(Ключ, Значение) ключа «может быть» структуры c.
func (e *Engine) stmtRefineMaybeKey(c *base.Coll, k string, want bool, target bsl.Expr, st *base.State) {
	b := st.R(c)
	if b.P().Has(k) || !(b.Mk.Len() > 0 && b.Mk.Has(k) && b.Mv.Len() > 0 && b.Mv.Has(k)) {
		return
	}
	mv, _ := b.Mv.Get(k)
	w := st.W(c)
	if want {
		d := w.P()
		pos := d.Len()
		if !mv.HasAfter {
			pos = 0
		}
		keys := d.Keys()
		for i, x := range keys {
			if mv.HasAfter && x == mv.After {
				pos = i + 1
				break
			}
		}
		nd := base.NewProps()
		for i, x := range keys {
			if i == pos {
				nd.Set(k, mv.E)
			}
			ent, _ := d.Get(x)
			nd.Set(x, ent)
		}
		if pos >= len(keys) {
			nd.Set(k, mv.E)
		}
		w.D = nd
	}
	base.KnownKeySet(w, k)
	if target != nil {
		if want {
			e.Assign(target, mv.E.V, st, 0)
		} else {
			e.Assign(target, nil, st, 0)
		}
	}
}

// stmtBoolVar – bool_var: переменная (параметр) процедуры на вершине стека, которой процедура присваивает только
// булевы значения (Истина / Ложь, сравнение, Не, И, Или): условие по ней уточняет её значение в ветке.
func (e *Engine) stmtBoolVar(key string) bool {
	if len(e.Stack) == 0 {
		return false
	}
	proc := e.Stack[len(e.Stack)-1].Proc
	got, ok := e.BoolVars[proc]
	if !ok {
		kinds := py.NewDict[string, bool]()
		var walk func(b bsl.Block)
		walk = func(b bsl.Block) {
			for _, s := range b {
				switch s := s.(type) {
				case *bsl.Set:
					n, ok := s.Target.(*bsl.N)
					if !ok {
						continue
					}
					r := s.Value
					good := false
					switch r := r.(type) {
					case *bsl.C:
						_, good = r.V.(bool)
					case *bsl.Not, *bsl.And, *bsl.Or:
						good = true
					case *bsl.Op:
						switch r.Sign {
						case "=", "<>", "<", ">", "<=", ">=":
							good = true
						}
					}
					prev, seen := kinds.Get(n.Key)
					kinds.Set(n.Key, (!seen || prev) && good)
				case *bsl.If:
					for _, br := range s.Branches {
						walk(br.Body)
					}
					walk(s.Else)
				case *bsl.Each:
					walk(s.Body)
				case *bsl.For:
					walk(s.Body)
				case *bsl.While:
					walk(s.Body)
				case *bsl.Try:
					walk(s.Body)
					walk(s.Except)
				}
			}
		}
		if ast, err := proc.AST(); err == nil { // тело не разобрано: уточнять нечем
			walk(ast.Body)
		}
		got = NewSet[string]()
		for n, good := range kinds.All() {
			if good {
				got.Add(n)
			}
		}
		e.BoolVars[proc] = got
	}
	return got.Has(key)
}

// Target – target: Значение переменной (в кадре или реквизит формы) или её свойства по цепочке – без вычисления
// выражения и следа в журнале; другое – None (уточнять нечего).
func (e *Engine) Target(x bsl.Expr, st *base.State) base.Value {
	switch y := x.(type) {
	case *bsl.N:
		if v, ok := stmtTop(st).Get(y.Key); ok {
			return v
		}
		if e.Ctx().Kind == "form" {
			v, _ := st.Mod.Get(y.Key)
			return v
		}
	case *bsl.M:
		if c, ok := e.Target(y.X, st).(*base.Coll); ok && (c.Kind == "struct" || c.Kind == "fstruct" || c.Kind == "?") {
			if d := st.R(c).P(); d != nil {
				v, _ := d.Get1(y.Key)
				return v
			}
		}
	}
	return nil
}

// Quiet – quiet: Значение выражения без следа в журнале входов (для уточнения по условию).
func (e *Engine) Quiet(x bsl.Expr, st *base.State) base.Value {
	d0, f0, j := len(e.DepLog), len(e.FoLog), e.Journal
	e.Journal = JournalOff
	defer func() {
		e.Journal = j
		e.DepLog, e.FoLog = stmtCut(e.DepLog, d0), stmtCut(e.FoLog, f0)
	}()
	return e.Eval(x, st)
}

// CondSeen – cond_seen: Входы, прочитанные в условии (журнал с позиции d0): «в условии»; неизвестное значение в
// условии, которое не вычислилось, – «развилка». → множество входов, журнал условия очищается.
// Крючок потока данных (flow.HOOKS): с потоком данных – обёртка Flow, иначе тело раздела.
func (e *Engine) CondSeen(d0 int, v base.Value) *Set[Tok] {
	if e.Trace != nil && e.Trace.Flow != nil {
		return e.Trace.Flow.CondSeen(d0, v)
	}
	return e.condSeen0(d0, v)
}

// condSeen0 – cond_seen без потока данных (тело метода Python). Входов в условии нет и трассы нет – nil (пустое
// множество: Items, Len и Copy у nil – как у пустого), без выделения на каждое условие.
func (e *Engine) condSeen0(d0 int, v base.Value) *Set[Tok] {
	if len(e.DepLog) <= d0 && e.Trace == nil {
		return nil
	}
	var toks *Set[Tok] // входов нет – nil (пустое: Items, Len и Copy у nil – как у пустого)
	if len(e.DepLog) > d0 {
		toks = NewSet[Tok]()
	}
	inputs := e.Journal != JournalTraceOnly // заполнение нового объекта – только журнал этапов
	for _, x := range e.DepLog[d0:] {
		// введённое пользователем (input_set) в журнале входов не значится – только в условии и журнале этапов
		if inputs && !x.T.In {
			if j, _ := e.Jr.Get(Key2{x.T.Kind, x.T.Key}); j != nil && x.T.N == 0 {
				j.Set("cond", true)
				if x.Unk && v == base.U {
					j.Set("forked", true)
				}
			}
		}
		toks.Add(x.T)
	}
	e.DepLog = stmtCut(e.DepLog, d0)
	if e.Trace != nil {
		e.Trace.Cond(v, toks)
	}
	return toks
}

// stmtCellOperandsOf – cell_operands: операнды условия для журнала ячеек: имена, свойства и индексы без вызовов, метод
// объекта платформы без аргументов; у функций платформы и операций – их аргументы.
func (e *Engine) stmtCellOperandsOf(x bsl.Expr, out *[]bsl.Expr) {
	switch y := x.(type) {
	case nil:
		return
	case *bsl.And:
		e.stmtCellOperandsOf(y.A, out)
		e.stmtCellOperandsOf(y.B, out)
	case *bsl.Or:
		e.stmtCellOperandsOf(y.A, out)
		e.stmtCellOperandsOf(y.B, out)
	case *bsl.Op:
		e.stmtCellOperandsOf(y.A, out)
		e.stmtCellOperandsOf(y.B, out)
	case *bsl.Not:
		e.stmtCellOperandsOf(y.X, out)
	case *bsl.Neg:
		e.stmtCellOperandsOf(y.X, out)
	case *bsl.F:
		switch c := y.Fn.(type) {
		case *bsl.N:
			if _, ok := base.Builtins[c.Key]; ok {
				for _, a := range y.Args {
					e.stmtCellOperandsOf(a, out)
				}
			}
		case *bsl.M:
			if len(y.Args) == 0 && !e.MayAct(x) && stmtCellPlain(c.X) {
				*out = append(*out, x)
			}
		}
	case *bsl.N, *bsl.I:
		if stmtCellPlain(x) {
			*out = append(*out, x)
		}
	case *bsl.M:
		if !stmtCellPlain(x) {
			return
		}
		if m, ok := y.X.(*bsl.M); ok {
			if n, ok := m.X.(*bsl.N); ok && (n.Key == "перечисления" || n.Key == "enums") {
				return
			}
		}
		*out = append(*out, x)
	}
}

// stmtCellPlain – cell_plain: имя, свойство или индекс константой – без вызовов.
func stmtCellPlain(x bsl.Expr) bool {
	for {
		switch y := x.(type) {
		case *bsl.M:
			x = y.X
		case *bsl.I:
			if _, ok := y.Index.(*bsl.C); !ok {
				return false
			}
			x = y.X
		case *bsl.N:
			return true
		default:
			return false
		}
	}
}

// stmtCellCond – cell_cond: журнал ячеек: условие строки line вычислено – итог и значения операндов (quiet: без следа
// в журналах; операнд, который не читается без исключения, – не в журнал).
func (e *Engine) stmtCellCond(cond bsl.Expr, v base.Value, st *base.State, line int) {
	cl := e.Trace.Cells
	var ops []bsl.Expr
	e.stmtCellOperandsOf(cond, &ops)
	vals := []any{}
	seen := map[string]bool{}
	for _, x := range ops {
		t := ExprText(x, nil)
		if seen[t] {
			continue
		}
		seen[t] = true
		var got base.Value
		if err := base.CatchAny(func() { got = e.Quiet(x, st) }); err != nil {
			continue
		}
		vals = append(vals, []any{t, cl.Text(got)})
		if len(vals) >= stmtCellOperands {
			break
		}
	}
	cl.Cond(line, v, vals)
}

// stmtUnsureBlock – тело ветвлением под неизвестным (uncertain, unsure_at; finally Python).
func (e *Engine) stmtUnsureBlock(body bsl.Block, st *base.State, line int, a0 int) base.Out {
	e.Uncertain++
	e.UnsurePush(line, false)
	e.loopReach(a0)
	defer func() {
		e.Uncertain--
		e.UnsurePop()
	}()
	return e.Block(body, st)
}

// Loop – loop: Для Каждого / Для ... По: известные элементы по очереди; неизвестные – ещё один проход с неизвестным
// значением, слитый с выходом из цикла.
// Крючок потока данных (flow.HOOKS): с потоком данных – обёртка Flow, иначе тело раздела.
// name – переменная цикла (var Python).
// maybe – элементы, которые могут быть (известен ключ и значение, пути разошлись: MaybeItems), – вместо прохода с
// неизвестным по проходу на каждый, тоже слитому с пропуском; nil – None.
func (e *Engine) Loop(name string, items []base.Value, partial bool, body bsl.Block, st *base.State, line int,
	maybe []base.Value) base.Out {
	if e.Trace != nil && e.Trace.Flow != nil {
		return e.Trace.Flow.Loop(name, items, partial, body, st, line, maybe)
	}
	return e.loop0(name, items, partial, body, st, line, maybe)
}

// loop0 – loop без потока данных (тело метода Python).
func (e *Engine) loop0(name string, items []base.Value, partial bool, body bsl.Block, st *base.State, line int,
	maybe []base.Value) base.Out {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	exit, cur := base.Out{}, st
	a0 := e.loopAfter()
	if maybe != nil && len(items)+len(maybe) <= base.MaxIter {
		partial = false
	} else {
		maybe = nil
	}
	for n, x := range items {
		if cur == nil {
			break
		}
		if n >= base.MaxIter {
			partial = true
			break
		}
		if mi, ok := x.(*base.MaybeItem); ok {
			// элемент, про который неизвестно, есть ли он: тело – ветвлением, слитое с путём без него
			f := cur.Fork()
			e.Setvar(name, mi.V, f)
			o := e.stmtUnsureBlock(body, f, line, a0)
			exit.R = e.Join(exit.R, o.R)
			exit.B = e.Join(exit.B, o.B)
			cur = e.Join(cur, e.Join(o.N, o.C))
			continue
		}
		e.Setvar(name, x, cur)
		if e.Trace != nil && e.Trace.Cells != nil {
			e.Trace.Cells.Iteration(line, x)
		}
		e.loopReach(a0)
		o := e.Block(body, cur)
		exit.R = e.Join(exit.R, o.R)
		exit.B = e.Join(exit.B, o.B)
		cur = e.Join(o.N, o.C)
	}
	if partial && cur != nil && e.Assume && e.AssumeCond(line, "для каждого", nil, nil) == false {
		partial = false // допущение: других элементов в коллекции нет
	}
	rest := maybe
	if partial {
		rest = append(slices.Clone(maybe), base.U)
	}
	for _, x := range rest {
		if cur == nil {
			break
		}
		f := cur.Fork()
		e.Setvar(name, x, f)
		o := e.stmtUnsureBlock(body, f, line, a0)
		exit.R = e.Join(exit.R, o.R)
		exit.B = e.Join(exit.B, o.B)
		cur = e.Join(cur, e.Join(o.N, o.C))
	}
	exit.N, exit.B = e.Join(cur, exit.B), nil
	e.loopReach(a0)
	return exit
}

// loopAfter – a0 цикла: Trace.After до него под exact с журналом; -1 – None (не ведётся).
func (e *Engine) loopAfter() int {
	if e.Exact && e.Trace != nil {
		return e.Trace.After
	}
	return -1
}

// loopReach – loop_reach: журнал (exact): Прервать / Продолжить по неизвестному условию – «дошли не всеми путями»
// только до конца итерации: следующая итерация и выход из цикла – всеми путями, которыми дошли до цикла (a0 –
// Trace.After до него; -1 – не ведётся).
func (e *Engine) loopReach(a0 int) {
	if a0 >= 0 {
		e.Trace.After = e.Trace.After&^TraceJump | a0&TraceJump
	}
}

// stmtWhile – while_: Пока: известное условие – итерации по очереди. Условие неизвестно, итераций больше MAX_ITER или
// больше MAX_UNSURE итераций, на которых цикл мог и выйти, и продолжиться, – ещё один проход с ветвлением и выход:
// разошедшиеся значения становятся неизвестными.
func (e *Engine) stmtWhile(s *bsl.While, st *base.State) base.Out {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	exit, cur, n, unsure := base.Out{}, st, 0, 0
	a0 := e.loopAfter()
	for cur != nil {
		d0 := len(e.DepLog)
		e.CurLine = s.At // условие цикла – строка «Пока», а не последнего оператора тела
		if e.Assume {
			e.EvCache = map[bsl.Expr]base.Value{}
		}
		v := base.Truth(e.extCond(s.Cond, e.Eval(s.Cond, cur), cur))
		e.CondSeen(d0, v)
		if e.Trace != nil && e.Trace.Cells != nil {
			e.stmtCellCond(s.Cond, v, cur, s.At)
		}
		if v == base.U && e.Assume {
			v = e.AssumeCond(s.At, "пока", s.Cond, cur)
		}
		if v == false {
			if n == 0 && e.Movements && e.Assume && !e.MovPosting && len(e.AssumeLog) > 0 {
				e.MovSkipLoop(s.Body, s.Cond, cur) // тело не исполнилось из-за данных на допущениях
			}
			break
		}
		if v == base.U || n >= base.MaxIter || unsure >= base.MaxUnsure {
			e.Uncertain++
			e.UnsurePush(s.At, false)
			e.loopReach(a0)
			o := func() base.Out {
				defer func() {
					e.Uncertain--
					e.UnsurePop()
				}()
				return e.Block(s.Body, cur.Fork())
			}()
			exit.R = e.Join(exit.R, o.R)
			exit.B = e.Join(exit.B, o.B)
			cur = e.Join(cur, e.Join(o.N, o.C))
			break
		}
		e.loopReach(a0)
		o := e.Block(s.Body, cur)
		exit.R = e.Join(exit.R, o.R)
		exit.B = e.Join(exit.B, o.B)
		cur, n = e.Join(o.N, o.C), n+1
		if cur != nil && (o.B != nil || o.R != nil) {
			unsure++
		}
	}
	exit.N, exit.B = e.Join(cur, exit.B), nil
	e.loopReach(a0)
	return exit
}

// IterateLoop – iterate_loop. Крючок потока данных (flow.HOOKS): с потоком данных – обёртка Flow, иначе тело
// раздела (stmtIterateLoop).
func (e *Engine) IterateLoop(v base.Value, st *base.State) ([]base.Value, bool) {
	if e.Trace != nil && e.Trace.Flow != nil {
		return e.Trace.Flow.IterateLoop(v, st)
	}
	return e.stmtIterateLoop(v, st)
}

// stmtIterateLoop – iterate_loop без потока данных: Для Каждого: как iterate, но элементы «может быть» списка значений (_MB) и ключи
// «может быть» структуры (mk, известные значения – mv) – на своих местах (MaybeItem).
func (e *Engine) stmtIterateLoop(v base.Value, st *base.State) ([]base.Value, bool) {
	rt := e.Rt()
	if c, ok := v.(*base.Coll); ok {
		if strings.HasPrefix(c.Kind, "p:list:") || c.Kind == "array" && rt.Mech.Maybe {
			b := st.R(c)
			if b.Partial == base.MB && b.Mk.Len() > 0 {
				d := stmtIterD(b)
				out := make([]base.Value, len(d))
				for i, x := range d {
					if b.Mk.Has(int64(i)) {
						out[i] = &base.MaybeItem{V: x}
					} else {
						out[i] = x
					}
				}
				return out, false
			}
		}
		if rt.Mech.Maybe && c.Kind == "p:vt" {
			rows := st.R(base.VtRows(c, st))
			if rows.Partial == 0 || rows.Partial == base.MB {
				d := stmtIterD(rows)
				any := rows.Partial == base.MB
				for _, r := range d {
					if any {
						break
					}
					any = base.VtMaybe(r, st)
				}
				if any {
					// строки «может быть» (добавлены не во всех путях, отбор Скопировать) – на своих местах, ветвлением
					out := make([]base.Value, len(d))
					for i, r := range d {
						if base.VtMaybe(r, st) {
							out[i] = &base.MaybeItem{V: r}
						} else {
							out[i] = r
						}
					}
					return out, false
				}
			}
		}
		if rt.Mech.Maybe && (c.Kind == "struct" || c.Kind == "fstruct") {
			b := st.R(c)
			if b.Partial != 0 && b.Mk.Len() > 0 && b.Mv.Len() > 0 {
				return stmtWithMaybeKeys(b), false
			}
		}
	}
	return e.Iterate(v, st)
}

// MaybeItems – maybe_items: элементы структуры или соответствия, которые могут быть (пути разошлись: ключ есть не во
// всех, Jb), – если неполнота только в них; иначе nil (None). Только под exact (цепочки flows): без него цикл по такой
// коллекции – проход с неизвестным элементом, эталоны форм прежние.
func (e *Engine) MaybeItems(v base.Value, st *base.State) []base.Value {
	c, ok := v.(*base.Coll)
	if !ok {
		return nil
	}
	b := st.R(c)
	if b.Partial == 0 || !b.Mk.IsDict() {
		return nil
	}
	switch {
	case c.Kind == "map" || c.Kind == "fmap":
		out := make([]base.Value, 0, b.Mk.Len())
		els := b.Mk.Elems()
		for i, k := range b.Mk.Values() {
			out = append(out, &base.KV{Key: k, Value: els[i]})
		}
		return out
	case c.Kind == "struct" || c.Kind == "fstruct" || c.Kind == "?" && b.SL:
		out := make([]base.Value, 0, b.Mk.Len())
		for _, x := range b.Mk.Elems() {
			en := x.(base.Entry)
			if !en.Implicit {
				out = append(out, &base.KV{Key: en.Name, Value: en.V})
			}
		}
		return out
	}
	return nil
}

// Iterate – iterate: → (известные элементы, есть ли ещё неизвестные).
// Крючок потока данных (flow.HOOKS): с потоком данных – обёртка Flow, иначе тело раздела.
func (e *Engine) Iterate(v base.Value, st *base.State) (items []base.Value, partial bool) {
	if e.Trace != nil && e.Trace.Flow != nil {
		return e.Trace.Flow.Iterate(v, st)
	}
	return e.iterate0(v, st)
}

// iterate0 – iterate без потока данных (тело метода Python).
func (e *Engine) iterate0(v base.Value, st *base.State) (items []base.Value, partial bool) {
	switch x := v.(type) {
	case *base.Coll:
		b := st.R(x)
		switch {
		case x.Kind == "struct" || x.Kind == "fstruct" || (x.Kind == "?" && b.SL):
			out := []base.Value{}
			for _, en := range b.P().Values() {
				if !en.Implicit {
					out = append(out, &base.KV{Key: en.Name, Value: en.V})
				}
			}
			return out, b.Partial != 0
		case x.Kind == "array" || x.Kind == "farray":
			return slices.Clone(stmtIterD(b)), b.Partial != 0
		case x.Kind == "map" || x.Kind == "fmap":
			m := b.M()
			out := make([]base.Value, m.Len())
			for i, k := range m.Keys() {
				out[i] = &base.KV{Key: k, Value: m.Values()[i]}
			}
			return out, b.Partial != 0
		case strings.HasPrefix(x.Kind, "p:list:"):
			d, p := base.MbHead(b)
			return slices.Clone(d), p
		case x.Kind == "p:vt":
			rows := st.R(base.VtRows(x, st))
			d := stmtIterD(rows)
			sure := []base.Value{}
			for _, r := range d {
				if !base.VtMaybe(r, st) {
					sure = append(sure, r)
				}
			}
			return sure, rows.Partial != 0 || len(sure) != len(d)
		case base.ItemsKinds[x.Kind]:
			b := st.R(base.ItemsList(x, st))
			return slices.Clone(stmtIterD(b)), b.Partial != 0
		case x.Kind == "p:regrecs":
			return e.MovSets(x, st), false // Движения документа – его наборы записей
		case x.Kind == "p:temptables" && base.Ext:
			// сверх оракула: временные таблицы менеджера (ext_query.go)
			if out, ok := e.extTempTables(x, st); ok {
				return out, false
			}
			return []base.Value{}, true
		case x.Kind == "p:recset" && (e.Track || base.Ext && b.P().Has("\x00mov")):
			// пример мастера: записи набора записей регистра (прочитанный неизвестным – неизвестны); (base.Ext) и
			// набор движений документа – «Для Каждого Запись Из ЭтотОбъект» в его ПередЗаписью (ext_set_rows.go)
			en, ok := b.P().Get("\x00rows")
			if !ok {
				py.Throw("KeyError", py.ReprStr("\x00rows"))
			}
			rows, isTuple := en.V.(base.Tuple)
			if !isTuple || b.P().Has("\x00read") {
				return []base.Value{}, true
			}
			return slices.Clone([]base.Value(rows)), b.P().Has("\x00partial")
		}
	case *base.Sp:
		switch {
		case x.Kind == "table" || x.Kind == "tablex": // у нового объекта табличная часть пуста, у записанного – неизвестна
			return []base.Value{}, e.Written || x.Kind == "tablex"
		case x.Kind == "kids":
			kids, unsure := e.KidsOf(x.Name, st)
			out := make([]base.Value, len(kids))
			for i, k := range kids {
				out[i] = &base.Item{Key: k}
			}
			return out, unsure
		case x.Kind == "items":
			keys := slices.Clone(e.Form.Items.Keys())
			for _, k := range st.Items.Keys() {
				if !e.Form.Items.Has(k) {
					keys = append(keys, k)
				}
			}
			ex := make([]base.Value, len(keys))
			for i, k := range keys {
				ex[i] = e.Exists(k, st)
			}
			out := []base.Value{}
			unk := false
			for i, k := range keys {
				if ex[i] == true {
					out = append(out, &base.Item{Key: k})
				}
				unk = unk || ex[i] == base.U
			}
			return out, unk
		case x.Kind == "meta" && (e.Movements || e.Track) && strings.HasSuffix(x.Name, "#Движения"):
			regs := e.MovRegsOf(x.Name)
			out := make([]base.Value, len(regs))
			for i, r := range regs {
				out[i] = &base.Sp{Kind: "meta", Name: r}
			}
			return out, false
		}
		if x.Kind == "meta" {
			if truthy(e.Facts) && strings.HasPrefix(x.Name, "#Subsystem") {
				if kids := e.SubsystemKids(x.Name); kids != nil {
					return kids, false
				}
			}
			if truthy(e.Sample) && strings.Contains(x.Name, "#") && !strings.HasPrefix(x.Name, "#") {
				if items := e.MetaItems(x.Name); items != nil {
					return items, false
				}
			}
			if base.Ext && !truthy(e.Sample) && strings.Contains(x.Name, "#") && !strings.HasPrefix(x.Name, "#") {
				// (base.Ext) коллекция объекта метаданных без примера: ext_meta_coll.go
				if items := e.extMetaItems(x.Name); items != nil {
					return items, false
				}
			}
			if truthy(e.Facts) && strings.HasPrefix(x.Name, "#") && !strings.Contains(x.Name, ":") {
				// Метаданные.ПланыСчетов, Метаданные.Справочники ...: объекты конфигурации этого вида (meta_objects)
				if items := e.MetaObjects(x.Name[1:]); items != nil {
					return items, false
				}
			}
			if e.extMetaEach && !truthy(e.Sample) && strings.HasPrefix(x.Name, "#") && !strings.Contains(x.Name, ":") {
				// (base.Ext) Метаданные.Документы в цикле о движениях документа при данных базы – по каталогу
				// конфигурации: ext_meta_coll.go
				if items := e.MetaObjects(x.Name[1:]); items != nil {
					return items, false
				}
			}
		}
	}
	return []base.Value{}, true
}

// Setvar – setvar.
func (e *Engine) Setvar(key string, v base.Value, st *base.State) {
	f := stmtTop(st)
	if f.Has(key) {
		st.Put(f, key, v)
		return
	}
	ctx := e.Ctx()
	if ctx.Kind == "form" && st.Mod.Has(key) {
		if x, _ := st.Mod.Get(key); !stmtIsSp(x) {
			st.Put(st.Mod, key, v)
			e.AssignSeen("mod", key)
			if e.Trace != nil {
				e.TraceAssign("mod", key, v)
			}
		}
		return
	}
	if ctx.Kind == "object" {
		if k, ok := ctx.Var(key); ok {
			st.Put(st.Mod, k, v)
			return
		}
		k := base.Get(base.StdAlias, key, key)
		if x, ok := st.Obj.Get(k); ok {
			if !stmtIsSp(x) && !e.extByrefOwnRef(k) {
				if e.Assume {
					v = e.AssumeAttr(k, v)
				}
				st.Put(st.Obj, k, v)
				e.MovObjSet = SomeStr(k)
				e.AssignSeen("obj", k)
				if e.Trace != nil {
					e.TraceAssign("obj", k, v)
				}
			}
			return
		}
	}
	st.Put(f, key, v)
}

func stmtIsSp(v base.Value) bool { _, ok := v.(*base.Sp); return ok }

// Assign – assign.
// Крючок потока данных (flow.HOOKS): с потоком данных – обёртка Flow, иначе тело раздела.
func (e *Engine) Assign(target bsl.Expr, v base.Value, st *base.State, line int) {
	if e.Trace != nil && e.Trace.Flow != nil {
		e.Trace.Flow.Assign(target, v, st, line)
		return
	}
	e.assign0(target, v, st, line)
}

// assign0 – assign без потока данных (тело метода Python).
func (e *Engine) assign0(target bsl.Expr, v base.Value, st *base.State, line int) {
	switch t := target.(type) {
	case *bsl.N:
		e.Setvar(t.Key, v, st)
	case *bsl.M:
		obj := e.Eval(t.X, st)
		if base.Ext {
			if obj == nil {
				e.extNotObject(t.X, t.Name, st) // (base.Ext) свойство Неопределено: ext_arith_undef.go
			}
			e.extPrimMember(t.X, obj, t.Name, false, st) // (base.Ext) реквизит простого типа: ext_prim_member.go
			e.extIdxRowField(t, obj, v, st)              // (base.Ext) поле строки табличной части по индексу: ext_idx_row.go
			e.extScenRowSet(obj, t.Key, st)              // (base.Ext) поле строки из данных сценария: ext_assume_scen_row.go
		}
		if n, ok := t.X.(*bsl.N); ok && len(e.TsLoops) > 0 {
			if _, isColl := obj.(*base.Coll); !isColl {
				if ts, ok := e.TsLoops[TsLoopKey{e.Depth, py.Lower(n.Key)}]; ok {
					// поле строки табличной части объекта, строк которой не знаем (цикл по записанному объекту)
					field := t.Name
					if tm, ok := e.Meta.TS.Get(ts); ok && tm != nil && tm.Cols != nil {
						for _, c := range tm.Cols.Keys() {
							if py.Lower(c) == t.Key {
								field = c
								break
							}
						}
					}
					e.Trace.Row(ts, field, v, "=", 0)
				}
			}
		}
		if base.Ext {
			e.extCurField(t, obj, v, st) // (base.Ext) поле текущей строки напрямую – ext_cur_row.go
		}
		e.SetMember(obj, t.Key, t.Name, v, st, line)
	case *bsl.I:
		obj := e.Eval(t.X, st)
		idx := e.Eval(t.Index, st)
		byName := false
		switch o := obj.(type) {
		case *base.Item:
			byName = true
		case *base.Sp:
			byName = o.Kind == "obj" || o.Kind == "form" || o.Kind == "sess"
		}
		if s, ok := idx.(string); ok && byName {
			via := e.PropVia
			e.PropVia = ""
			if e.Trace != nil {
				e.PropVia = "по имени"
			}
			defer func() { e.PropVia = via }()
			e.SetMember(obj, py.Lower(s), s, v, st, line)
		} else if c, ok := obj.(*base.Coll); ok {
			e.stmtSetIndex(c, idx, v, st)
		}
	}
}

// SetMember – set_member.
func (e *Engine) SetMember(obj base.Value, key, text string, v base.Value, st *base.State, line int) {
	switch o := obj.(type) {
	case *base.Item:
		e.extNoItem(o.Key, st)
		p, _ := base.FormProps.Get(key)
		if p != "" && o.Key != "" {
			e.SetProp(o.Key, p, v, st, line)
		} else if o.Key != "" && (stmtItemProps(st, o.Key).Has("\x00name") || e.Form.Items.Has(o.Key)) {
			// остальные свойства – у элементов, которые создал код, и у элементов Form.xml (formxml.apply_tree: рисует
			// то, что знает Form.xml, – группировку, ширину, отображение ...)
			st.Put(st.Items, o.Key, stmtItemWith(stmtItemProps(st, o.Key), "p:"+base.Get(base.Eprops, key, key), v))
			if base.Ext {
				e.extPropTitle(base.Get(base.Eprops, key, key), text)
			}
		}
		if cp, ok := ChoiceProps[key]; ok && e.Trace != nil && o.Key != "" {
			e.TraceChoice(o.Key, cp, v, st, line)
		}
	case *base.Sp:
		switch o.Kind {
		case "obj":
			k := base.Get(base.StdAlias, key, key)
			if e.extByrefOwnRef(k) {
				return // (base.Ext) обратная запись параметра в Ссылку объекта: ext_byref_ref.go
			}
			if base.Ext {
				v = e.extAttrUndef(k, v) // (base.Ext) Неопределено в реквизит одного типа – пустое значение: ext_attr_undef.go
			}
			if e.Assume {
				v = e.AssumeAttr(k, v)
			}
			st.Put(st.Obj, k, v)
			e.MovObjSet = SomeStr(k)
			e.AssignSeen("obj", k)
			if e.Trace != nil {
				e.TraceAssign("obj", k, v)
			}
		case "form":
			if x, ok := st.Mod.Get(key); ok && !stmtIsSp(x) {
				st.Put(st.Mod, key, v)
				e.AssignSeen("mod", key)
				if e.Trace != nil {
					e.TraceAssign("mod", key, v)
				}
			}
		case "sess":
			e.SetSessionParam(key, v, st) // ПараметрыСеанса.Имя = Значение
		case "params":
			// параметр формы, который код переписал (форма печати БСП: ПараметрыПечати → «ДополнительныеПараметры»), – на
			// пути исполнения, поверх переданных
			st.Put(st.Mod, base.ParamPrefix+key, v)
		}
	case *base.Coll:
		if o.Kind == "struct" || o.Kind == "?" {
			x, had := st.R(o).P().Get(key)
			if had {
				st.W(o).P().Set(key, base.Entry{Name: x.Name, V: v, Implicit: x.Implicit})
			} else if o.Kind == "?" {
				st.W(o).P().Set(key, base.Entry{Name: text, V: v, Implicit: true})
			}
			if (had || o.Kind == "?") && e.PressLogging() {
				name := text
				if had {
					name = x.Name
				}
				e.pressLog("inserts", NewDict("uid", o.UID, "key", name, "v", e.ValueText(v, st)))
			}
			if base.Ext && o.Kind == "?" && (key == "текст" || key == "text") && st.R(o).P().Has("\x00query") {
				e.extQTextSet(o, x.V, v) // (base.Ext) параметры текста на любом пути – ext_query_params.go
			}
			if o.Kind == "?" && (key == "текст" || key == "text") && st.R(o).P().Has("\x00query") {
				// режим движений: текст запроса склеен из частей, часть неизвестна – известные части (q_by_rows)
				if e.MovJoin != nil {
					st.W(o).P().Set("\x00textparts", base.H(e.MovJoin))
				} else if st.R(o).P().Has("\x00textparts") {
					st.W(o).P().Delete("\x00textparts")
				}
			}
		} else if strings.HasPrefix(o.Kind, "p:") && st.R(o).P() != nil {
			e.SetPprop(o, key, text, v, st)
			if o.Kind == "p:vtrow" && e.Trace != nil {
				e.TraceRowField(o, key, st)
			}
		}
	}
}

// FormParams – form_params: Параметры формы на пути исполнения: переданные, поверх – переписанные кодом.
func (e *Engine) FormParams(st *base.State) *py.Dict[string, base.Value] {
	out := e.Params.Copy()
	for k, x := range st.Mod.All() {
		if strings.HasPrefix(k, base.ParamPrefix) {
			out.Set(k[len(base.ParamPrefix):], x)
		}
	}
	return out
}

// stmtSetIndex – set_index.
func (e *Engine) stmtSetIndex(c *base.Coll, idx, v base.Value, st *base.State) {
	if strings.HasPrefix(c.Kind, "p:") {
		if s, ok := idx.(string); ok && st.R(c).P() != nil {
			e.SetPprop(c, py.Lower(s), s, v, st)
			if c.Kind == "p:vtrow" && e.Trace != nil {
				e.TraceRowField(c, py.Lower(s), st)
			}
		}
		return
	}
	s, isStr := idx.(string)
	i, isInt := exprIntIdx(idx, true)
	switch {
	case (c.Kind == "struct" || c.Kind == "?") && isStr:
		k := py.Lower(s)
		if x, ok := st.R(c).P().Get(k); ok {
			st.W(c).P().Set(k, base.Entry{Name: x.Name, V: v, Implicit: x.Implicit})
		} else if c.Kind == "?" {
			st.W(c).P().Set(k, base.Entry{Name: s, V: v, Implicit: true})
		}
	case c.Kind == "array" && isInt && 0 <= i && i < len(st.R(c).L().V) &&
		!(st.R(c).Partial == base.MB && st.R(c).Mk.Len() > 0 && i >= st.R(c).Mk.MinInt()):
		st.W(c).L().V[i] = v
	case c.Kind == "map" && extMapKey(idx): // (base.Ext) и Неопределено – ext_map_undef_key.go
		st.W(c).M().Set(idx, v)
	case c.Kind == "struct" || c.Kind == "array" || c.Kind == "map" || c.Kind == "?":
		e.HavocColl(c, NewSet[int64](), st)
	}
}

// setPprop0 – StatementsMixin.set_pprop: Свойство объекта платформы; у строки таблицы значений – колонка (в том числе добавленная после
// строки).
func (e *Engine) setPprop0(obj *base.Coll, key, text string, v base.Value, st *base.State) {
	switch obj.Kind {
	case "p:mxlarea":
		e.MxlAreaSet(obj, key, v, st)
		return
	case "p:mxlparams":
		if x, ok := st.R(obj).P().Get(key); ok && !x.Implicit {
			st.W(obj).P().Set(key, base.E(x.Name, v))
		}
		return
	case "p:vtrow":
		b := st.R(obj)
		if b.P().Has(key) || base.VtColumn(stmtVtOf(b), key, st) != nil {
			x := e.ColValue(obj, key, v, st)
			st.W(obj).P().Set(key, base.E(text, x))
			if e.RowSet != nil {
				e.RowSet.Add(key) // ввод пользователя: колонку вычислил код формы (change_row)
			}
			if e.PressLogging() {
				// откуда значение колонки таблицы формы; у таблицы кода колонка – уже не из её запроса
				e.QSrcTouch(obj, key, st)
				e.PressCell(obj, key, text, v, st)
			}
			if e.Movements && !e.MovPosting {
				e.MovColSet(b.P(), key, st, v) // кто присвоил колонку до проведения
			}
		}
		return
	case "p:recmgr", "p:recrow":
		st.W(obj).P().Set(key, base.E(text, v)) // поле записи регистра (измерение, ресурс, реквизит)
		return
	case "p:vtcol":
		if key == "имя" || key == "name" {
			e.stmtVtRename(obj, v, st)
			return
		}
	}
	k := base.Get(base.Palias, key, key)
	x, ok := st.R(obj).P().Get(k)
	if ok && obj.Kind == "p:recobj" && e.PressLogging() {
		// реквизит объекта набора примера, который создал код (СоздатьДокумент): «ДокументОбъект.Статус = ...»
		d := st.R(obj).P()
		isNew := false
		if en, ok := d.Get("\x00new"); ok {
			isNew = stmtTruthy(en.V)
		}
		if isNew || d.Has("\x00made") {
			var made any
			if en, ok := d.Get("\x00made"); ok {
				made = en.V
			}
			var typ base.Value = ""
			if en, ok := d.Get("\x00set"); ok {
				typ = en.V.(base.Tuple)[1] // (вид, имя объекта, тип ссылки)
			}
			e.pressLog("sets", NewDict("type", typ, "name", x.Name, "made", made, "v", e.ValueText(v, st)))
		}
	}
	if !ok && base.QsKinds[obj.Kind] {
		// свойство схемы запроса, которого пример не знает (источники, уничтожаемая таблица ...): текст неизвестен
		st.W(obj).P().Set("\x00dirty", base.H(true))
		return
	}
	if ok && !base.Readonly(obj.Kind, k) {
		nv := v
		if obj.G && e.Uncertain != 0 {
			nv = e.Rt().Jv(x.V, v)
		}
		st.W(obj).P().Set(k, base.Entry{Name: x.Name, V: nv, Implicit: x.Implicit})
	}
}

// stmtVtOf – d["\x00vt"][1] строки таблицы значений.
func stmtVtOf(b *base.Body) *base.Coll {
	vt, _ := stmtHidden(b.P(), "\x00vt").(*base.Coll)
	return vt
}

// stmtSimple – isinstance(v, (Ref, str, int, float, bool, Date)).
func stmtSimple(v base.Value) bool {
	switch v.(type) {
	case *base.Ref, string, *base.Date:
		return true
	}
	return base.IsNumber(v)
}

// ColValue – col_value: Значение в колонку строки таблицы значений: Неопределено в колонке одного типа – пустое
// значение этого типа (пустая ссылка, "", 0, Ложь, пустая дата), как у платформы (ПривестиЗначение колонки).
func (e *Engine) ColValue(row *base.Coll, key string, v base.Value, st *base.State) base.Value {
	if v != nil && !(e.Assume && stmtUnknown(v)) {
		return v
	}
	col := base.VtColumn(stmtVtOf(st.R(row)), key, st)
	var td base.Value
	if col != nil {
		td = base.Prop(col, "типзначения", nil, st)
	}
	var got base.Value
	if t, ok := td.(*base.TypeDesc); ok && len(t.Names) == 1 {
		got = e.Rt().Default(t)
	}
	if stmtUnknown(v) {
		// допущения: неизвестное значение колонки – пустое значение её типа («пустая база»)
		if stmtSimple(got) {
			// ключ – «ТабличнаяЧасть.Колонка» у табличной части объекта (её значение задаёт аналитик), иначе имя
			vt := stmtHidden(st.R(row).P(), "\x00vt")
			var ts base.Value
			hasTs := false
			if c, ok := vt.(*base.Coll); ok {
				ts, hasTs = st.R(c).P().Get1("\x00ts")
			}
			name := stmtStr(base.Prop(col, "имя", key, st))
			if hasTs {
				name = stmtStr(ts) + "." + name
			}
			e.AssumeNote(name, "значение колонки", got, "", false)
			return got
		}
		return v
	}
	if stmtSimple(got) {
		return got
	}
	return v
}

// VtColsSeen – vt_cols_seen: Таблица, чьи колонки код взял (ТЗ.Колонки), – последние VT_COLS: так переименование
// колонки находит её таблицу.
func (e *Engine) VtColsSeen(cols, vt *base.Coll) {
	if cols == nil {
		py.Throw("AttributeError", "'NoneType' object has no attribute 'uid'")
	}
	if e.vtCols == nil {
		e.vtCols = py.NewDict[int64, [2]*base.Coll]()
	}
	e.vtCols.Delete(cols.UID)
	e.vtCols.Set(cols.UID, [2]*base.Coll{cols, vt})
	if e.vtCols.Len() > base.VtCols {
		e.vtCols.Delete(e.vtCols.Keys()[0])
	}
}

// stmtVtRename – vt_rename: Колонка.Имя = Новое: колонка таблицы значений переименована – значения строк остаются в ней
// под новым именем (её таблица – среди тех, чьи колонки код брал недавно, vt_cols_seen; не нашлась – меняется только
// имя).
func (e *Engine) stmtVtRename(col *base.Coll, name base.Value, st *base.State) {
	old := base.Prop(col, "имя", nil, st)
	st.W(col).P().Set("имя", base.E("Имя", name))
	os, ok1 := old.(string)
	ns, ok2 := name.(string)
	if !ok1 || !ok2 || py.Lower(os) == py.Lower(ns) {
		return
	}
	if e.Track {
		e.pressLog("renames", NewDict("from", old, "to", name))
	}
	reg := e.vtCols.Values()
	for i := len(reg) - 1; i >= 0; i-- {
		cols, vt := reg[i][0], reg[i][1]
		found := false
		for _, c := range stmtIterD(st.R(cols)) {
			if c == base.Value(col) {
				found = true
				break
			}
		}
		if !found {
			continue
		}
		for _, row := range stmtIterD(st.R(base.VtRows(vt, st))) {
			r, ok := row.(*base.Coll)
			if !ok || !st.R(r).P().Has(py.Lower(os)) {
				continue
			}
			w := st.W(r).P()
			x, _ := w.Get(py.Lower(os))
			w.Delete(py.Lower(os))
			w.Set(py.Lower(ns), base.Entry{Name: ns, V: x.V, Implicit: x.Implicit})
		}
		return
	}
}

// SetProp – set_prop.
func (e *Engine) SetProp(key, p string, v base.Value, st *base.State, line int) {
	n0 := len(e.AffLog)
	if _, ok := v.(*base.Item); p == "текущаястраница" && !ok {
		v = base.U
	}
	st.Put(st.Items, key, stmtItemWith(stmtItemProps(st, key), p, v))
	if _, ok := base.SrcProps.Get(p); e.Track && ok && len(e.SrcLog) > 0 {
		// решение, которое рисует редактор: кандидаты – источники, прочитанные до него в том же вызове и во вложенных
		// (src_start); проверяет их мастер переворотом
		k := SrcDecKey{key, p}
		got, _ := e.SrcDec.Get(k)
		e.SrcDec.Set(k, append(got, [2]int{e.SrcStart(), len(e.SrcLog)}))
	}
	deps := func() *Set[Tok] {
		d := NewSet[Tok]()
		for _, x := range e.RhsDep {
			d.Add(x.T)
		}
		for _, s := range e.CondDep {
			for _, t := range s.Items() {
				d.Add(t)
			}
		}
		return d
	}
	if e.Journal == JournalOn {
		for _, t := range deps().Items() {
			if !t.In { // входы по потоку – только журналу этапов
				e.AffLog = append(e.AffLog, Aff{T: t, Key: key})
			}
		}
	}
	if e.Trace != nil {
		it, _ := e.Form.Items.Get(key)
		var name string
		if it != nil {
			name = it.Name
		} else if s, ok := stmtGet(stmtItemProps(st, key), "\x00name", nil).(string); ok && s != "" {
			name = s
		} else {
			name = key
		}
		d := deps()
		n := len(e.Trace.Events)
		l := line
		if l == 0 {
			l = e.CurLine
		}
		e.Trace.Prop(name, p, v, l, d, OptStr{})
		if e.PropVia != "" && len(e.Trace.Events) > n {
			e.Trace.Events[len(e.Trace.Events)-1].Data.Set("via", e.PropVia)
		}
	}
	if p == "видимость" {
		e.Why.Set(key, e.stmtWhereLine(line))
		fos := NewSet(e.RhsFo...)
		for _, s := range e.CondFo {
			for _, f := range s.Items() {
				fos.Add(f)
			}
		}
		if fos.Len() > 0 {
			e.VisFo.Set(key, fos)
		}
	}
	if Links.Load() { // links.py: записи журнала – со свойством
		e.linksMark(n0, []string{p})
	}
}

// CancelVar – cancel_var: переменная Отказ на этой глубине: параметр обработчика (handler) или, у обработчика записи
// (cutRefused), – параметр вложенной процедуры, которой Отказ передан по ссылке; путь, где она Истина к выходу,
// обрывается. "" – None.
func (e *Engine) CancelVar() string {
	if e.HandlerDepth.Ok && e.Depth == e.HandlerDepth.V {
		return e.Cancel
	}
	return e.CancelAlias[e.Depth]
}

// Dead – dead: Путь обработчика открытия оборвался (Отказ, исключение): формы он не даёт. У обработчика записи
// (WriteCut) – записи не даёт: итог – событие записи, не «Отказ открытия».
func (e *Engine) Dead(how string) base.Out {
	if e.Trace != nil && how == "Отказ" && !e.WriteCut {
		e.Trace.Cancel(how)
	}
	e.Exits.Add(how)
	if how == "Отказ" {
		e.Refusals++
	}
	for _, fos := range e.CondFo {
		for _, f := range fos.Items() {
			e.ExitFo.Add(f)
		}
	}
	return base.Out{}
}

// stmtWhereLine – where: где код поставил свойство (процедура и строка).
func (e *Engine) stmtWhereLine(line int) string {
	if len(e.Stack) == 0 {
		return "стр. " + strconv.Itoa(line)
	}
	fr := e.Stack[len(e.Stack)-1]
	out := ""
	if strings.HasPrefix(fr.Proc.Origin, "расширение") {
		out = fr.Proc.Origin + ": "
	}
	if fr.Ctx.Kind != "form" {
		out += fr.Ctx.Name + "."
	}
	return out + fr.Proc.Name + ", стр. " + strconv.Itoa(line)
}

// Havoc – havoc: После вызова другого модуля: переданная локальная переменная или коллекция – неизвестны.
func (e *Engine) Havoc(x bsl.Expr, v base.Value, st *base.State) {
	if c, ok := v.(*base.Coll); ok {
		e.HavocColl(c, NewSet[int64](), st)
		return
	}
	n, ok := x.(*bsl.N)
	if !ok || !stmtTop(st).Has(n.Key) || e.Rt().Optimistic {
		return
	}
	switch v.(type) {
	case *base.Sp, *base.Item:
		return
	}
	st.Put(stmtTop(st), n.Key, base.U)
}

// HavocColl – havoc_coll.
func (e *Engine) HavocColl(c *base.Coll, seen *Set[int64], st *base.State) {
	e.stmtEnter(1)
	defer e.stmtLeave(1)
	if seen.Has(c.UID) || c.Kind == "fstruct" || c.Kind == "farray" || c.Kind == "fmap" {
		return
	}
	seen.Add(c.UID)
	optimistic := e.Rt().Optimistic
	if optimistic && c.Kind != "p:mxl" {
		// режим примерных данных: известное остаётся, вложенные табличные документы получают отметку
		b := st.R(c)
		var xs []base.Value
		switch d := b.D.(type) {
		case *base.List:
			xs = d.V
		case *base.VMap:
			xs = d.Values()
		case *base.Props:
			for _, en := range d.Values() {
				xs = append(xs, en.V)
			}
		}
		for _, x := range slices.Clone(xs) {
			if xc, ok := x.(*base.Coll); ok && strings.HasPrefix(xc.Kind, "p:") {
				e.HavocColl(xc, seen, st)
			}
		}
		return
	}
	b := st.W(c)
	base.UnknownKeys(b)
	d := b.P()
	if c.Kind == "p:vtrow" {
		for _, k := range slices.Clone(d.Keys()) {
			x, _ := d.Get(k)
			if !x.Implicit {
				if xc, ok := x.V.(*base.Coll); ok && optimistic {
					e.HavocColl(xc, seen, st) // пример: объект остаётся, неизвестно его содержимое
					continue
				}
				d.Set(k, base.Entry{Name: x.Name, V: base.U, Implicit: x.Implicit})
			}
		}
		return
	}
	if c.Kind == "p:mxl" {
		ops, _ := d.Get1("\x00ops")
		if o, ok := ops.(*base.Ops); ok && truthy(e.Sample) {
			// неисполненный вызов мог вывести в документ или задать параметры области: вывод – как известен (в заметке
			// – что пропущено), незаданные параметры области – неизвестны (в ячейке – примерные)
			d.Set("\x00ops", base.H(o.Add(base.Tuple{"skip", e.Place()}, o.H, o.W, o.Top)))
			pv, _ := d.Get1("параметры")
			if pc, ok := pv.(*base.Coll); ok {
				pb := st.W(pc).P()
				for _, k := range slices.Clone(pb.Keys()) {
					x, _ := pb.Get(k)
					if !x.Implicit && x.V == nil {
						pb.Set(k, base.E(x.Name, base.U))
					}
				}
			}
		} else {
			d.Set("\x00ops", base.H(base.U)) // что вывел неисполненный вызов, неизвестно
		}
	}
	if strings.HasPrefix(c.Kind, "p:") {
		// объект платформы в другом модуле: его коллекции могут пополниться, параметры – измениться; уже известные
		// элементы коллекций остаются (модули их дополняют)
		if d != nil {
			for _, x := range slices.Clone(d.Values()) {
				if xc, ok := x.V.(*base.Coll); ok && strings.HasPrefix(xc.Kind, "p:") {
					e.HavocColl(xc, seen, st)
				}
			}
		}
		return
	}
	if c.Kind == "array" || c.Kind == "map" {
		return // другой модуль массив и соответствие обычно дополняет: известные элементы остаются
	}
	for _, k := range slices.Clone(d.Keys()) {
		x, _ := d.Get(k)
		if xc, ok := x.V.(*base.Coll); ok && optimistic {
			e.HavocColl(xc, seen, st)
			continue
		}
		d.Set(k, base.Entry{Name: x.Name, V: base.U, Implicit: x.Implicit})
	}
}
