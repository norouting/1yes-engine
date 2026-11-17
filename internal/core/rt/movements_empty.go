// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/movements.py
package rt

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// ---------- «не пишется» из-за условия запроса над строками (mov_empty) ----------

// movEmptyOf – mov_empty_of: Таблица, которую читает условие (значение части без вызовов: ЗначениеЗаполнено(Таблицы[Имя])),
// – результат запроса или его выгрузка без строк, у частей которого все строки отсекло ГДЕ (lineage cut) → [{rows,
// where}] этих частей; иначе пусто. Регистр, до которого код из-за этого не дошёл, не пишется по условию над строками.
func (e *Engine) movEmptyOf(cond bsl.Expr, st *base.State) []*Dict {
	var out []*Dict
	todo := []bsl.Expr{cond}
	for len(todo) > 0 {
		x := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if x == nil {
			continue
		}
		switch x.(type) {
		case *bsl.N, *bsl.M, *bsl.I:
			if mvPlainTarget(x) {
				out = append(out, e.movEmptyParts(x, st, out)...)
			}
		}
		switch y := x.(type) {
		case *bsl.F:
			for _, a := range y.Args {
				if a != nil {
					todo = append(todo, a)
				}
			}
			if m, ok := y.Fn.(*bsl.M); ok {
				todo = append(todo, m.X)
			}
		case *bsl.And:
			todo = append(todo, y.A, y.B)
		case *bsl.Or:
			todo = append(todo, y.A, y.B)
		case *bsl.Op:
			todo = append(todo, y.A, y.B)
		case *bsl.Not:
			todo = append(todo, y.X)
		case *bsl.Neg:
			todo = append(todo, y.X)
		case *bsl.I:
			todo = append(todo, y.X)
		case *bsl.M:
			todo = append(todo, y.X)
		}
	}
	return out
}

// movEmptyParts – части без строк таблицы x (тело цикла mov_empty_of); повтор того, что уже в out, – нет (новые части
// одной таблицы друг с другом не сверяются, как у списка Python в одном выражении).
func (e *Engine) movEmptyParts(x bsl.Expr, st *base.State, out []*Dict) []*Dict {
	var v base.Value
	if err := base.CatchAny(func() { v = e.Quiet(x, st) }); err != nil {
		v = nil
	}
	c, ok := v.(*base.Coll)
	if !ok {
		return nil
	}
	p := st.R(c).P()
	if p == nil {
		return nil
	}
	lin, ok := mvOpt(p, "\x00lin").(mvLin)
	if !ok || !slices.ContainsFunc(lin, func(q *Dict) bool { return truthy(dictGet(q, "cut")) }) {
		return nil
	}
	var sure []base.Value
	unsure := false
	if err := base.CatchAny(func() { sure, unsure = e.Iterate(c, st) }); err != nil {
		sure, unsure = []base.Value{nil}, true
	}
	if len(sure) > 0 || unsure {
		return nil
	}
	var add []*Dict
	for _, q := range lin {
		rows, where := dictGet(q, "rows"), dictGet(q, "where")
		if !truthy(dictGet(q, "cut")) || !linTruthy(where) {
			continue
		}
		if slices.ContainsFunc(out, func(o *Dict) bool {
			return mvEq(dictGet(o, "rows"), rows) && mvEq(dictGet(o, "where"), where)
		}) {
			continue
		}
		add = append(add, NewDict("rows", rows, "where", where))
	}
	return add
}

// linTruthy – bool() значения lineage: словарь и список – непустые, None – нет.
func linTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case *Dict:
		return x != nil && x.Len() > 0
	case []any:
		return len(x) > 0
	case []*Dict:
		return len(x) > 0
	}
	return truthy(v)
}

// movEmptyDoc – mov_empty_doc: Значения документа, которые читают условия частей (empty), словами: реквизит шапки –
// значение, колонка строки («ТЧ.Колонка») – значения по строкам; строки известны не все – колонки нет. Слой: что
// задать аналитику.
func (e *Engine) movEmptyDoc(parts []*Dict, st *base.State) *Dict {
	var names []string
	todo := make([]any, 0, len(parts))
	for _, p := range parts {
		todo = append(todo, dictGet(p, "where"))
	}
	for len(todo) > 0 {
		o := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		switch x := o.(type) {
		case []any:
			todo = append(todo, x...)
		case []*Dict:
			for _, y := range x {
				todo = append(todo, y)
			}
		case *Dict:
			if x == nil {
				continue
			}
			key := ""
			switch dictGet(x, "k") {
			case "attr":
				key = linStrOr(dictGet(x, "name"))
			case "col":
				key = linPyStr(dictGet(x, "ts")) + "." + linPyStr(dictGet(x, "name"))
			}
			if key != "" && !slices.Contains(names, key) {
				names = append(names, key)
			}
			for _, v := range x.Values() {
				switch v.(type) {
				case []any, []*Dict, *Dict:
					todo = append(todo, v)
				}
			}
		}
	}
	out := NewDict()
	for _, nm := range names {
		ts, col := "", nm
		if i := strings.LastIndex(nm, "."); i >= 0 {
			ts, col = nm[:i], nm[i+1:]
		}
		if ts == "" {
			out.Set(nm, e.movValue(mvVar(st.Obj, py.Lower(nm), base.U)))
			continue
		}
		saved := e.QSrcPartial
		e.QSrcPartial = false
		var got *QTable
		var partial bool
		func() {
			defer func() { e.QSrcPartial = saved }()
			got = e.MovOwnRows(&base.QSrc{Meta: base.QMeta{Sub: ts}}, st)
			partial = e.QSrcPartial
		}()
		if got != nil && !partial {
			vals := make([]any, len(got.Rows))
			for i, r := range got.Rows {
				v, ok := r.Get(py.Lower(col))
				if !ok {
					v = base.U
				}
				vals[i] = e.movValue(v)
			}
			out.Set(nm, vals)
		}
	}
	return out
}

// linStrOr – значение-строка ключа lineage; не строка (None) – "" (ложь в Python).
func linStrOr(v any) string {
	s, _ := v.(string)
	return s
}

// linPyStr – str() значения lineage в f-строке.
func linPyStr(v any) string {
	if v == nil {
		return "None"
	}
	if s, ok := v.(string); ok {
		return s
	}
	return py.Str(v)
}

// movEmptyByData – mov_empty_by_data: Пустой результат запроса sel решили данные документа: в каждой части все строки
// отсекло ГДЕ, условие читает только данные документа и постоянные (linOwn), а строки были все – строки его табличной
// части (или сам документ) через ЛЕВЫЕ соединения. Допущения, на которых посчитаны источники («пустая база»), исхода
// тогда не решали: отметки «на допущениях» нет.
func (e *Engine) movEmptyByData(sel QQuery, lin []*Dict, cuts []*qPartCut, st *base.State) bool {
	if len(lin) != len(sel.Parts) || len(cuts) != len(lin) {
		return false
	}
	for i, part := range sel.Parts {
		p, c := lin[i], cuts[i]
		if !(c != nil && c.Where && linOwn(dictGet(p, "where"))) {
			return false
		}
		if flat := base.QFlat(part.From); len(flat) > 1 && slices.ContainsFunc(flat[1:], func(x *base.QSrc) bool {
			return x.Join != "" && x.Join != "left"
		}) {
			return false
		}
		rows, _ := dictGet(p, "rows").(*Dict)
		want := -1
		switch dictGet(rows, "k") {
		case "doc":
			want = 1
		case "ts":
			want = e.movOwnCount(dictGet(rows, "ts"), st)
		}
		if want < 0 || c.First == nil || *c.First != want {
			return false
		}
	}
	return true
}

// movOwnCount – mov_own_count: Строк в табличной части ts проводимого документа; -1 – известны не все (None).
func (e *Engine) movOwnCount(ts any, st *base.State) int {
	name := ""
	if truthy(ts) {
		name = linPyStr(ts)
	}
	v := mvVar(st.Obj, py.Lower(name), base.U)
	if sp, ok := v.(*base.Sp); ok && sp.Kind == "table" {
		return 0
	}
	if c, ok := v.(*base.Coll); !ok || c.Kind != "p:vt" {
		return -1
	}
	sure, unsure := e.Iterate(v, st)
	if unsure {
		return -1
	}
	return len(sure)
}

// linOwn – _lin_own: Условие или значение lineage читает только данные проводимого документа (реквизит, колонка
// строки, сам документ) и постоянные; данные базы, таблица кода, параметр, откуда – неизвестно, неразобранное – нет.
func linOwn(o any) bool {
	d, ok := o.(*Dict)
	if !ok || d == nil {
		return false
	}
	switch dictGet(d, "k") {
	case "attr", "col", "self", "const", "unit":
		return true
	case "base", "code", "param", "expr", nil:
		return false
	}
	var kids []any
	switch of := dictGet(d, "of").(type) {
	case []any:
		kids = append(kids, of...)
	case []*Dict:
		for _, y := range of {
			kids = append(kids, y)
		}
	}
	if cases, ok := dictGet(d, "cases").([]any); ok {
		for _, c := range cases {
			cd, _ := c.(*Dict)
			kids = append(kids, dictGet(cd, "if"), dictGet(cd, "then"))
		}
	}
	if els, ok := d.Get("else"); ok && els != nil {
		if ed, isD := els.(*Dict); !isD || ed != nil {
			kids = append(kids, els)
		}
	}
	if len(kids) == 0 {
		return false
	}
	for _, y := range kids {
		if !linOwn(y) {
			return false
		}
	}
	return true
}

// movTypeVars – mov_type_vars: Переменные условия, в которых сейчас тип самого документа (ERP: «ТипДокумента =
// ТипЗнч(Документ)», дальше «ТипДокумента = Тип("ДокументОбъект.Имя")») → {имя: «ДокументОбъект.Имя»}: слой
// сворачивает такое сравнение – исход для этого документа известен. Нет – nil.
func (e *Engine) movTypeVars(cond bsl.Expr, frame *base.Vars) *Dict {
	kind := base.Get(base.RuKinds, e.Meta.Kind, "")
	if kind == "" || mvLowName(e.Meta) == "" {
		return nil
	}
	own := kind + "Объект." + e.Meta.Name
	out := NewDict()
	todo := []bsl.Expr{cond}
	for len(todo) > 0 {
		x := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		// дети – кортежи Python по порядку (аргументы вызова и Новый – список, их нет)
		switch y := x.(type) {
		case *bsl.N:
			if v, ok := mvFrameGet(frame, y.Key); ok {
				if t, ok := v.(*base.TypeV); ok && py.Lower(t.Name) == py.Lower(own) {
					out.Set(y.Name, own)
				}
			}
		case *bsl.M:
			todo = append(todo, y.X)
		case *bsl.I:
			todo = append(todo, y.X, y.Index)
		case *bsl.F:
			todo = append(todo, y.Fn)
		case *bsl.Cond:
			todo = append(todo, y.If, y.Then, y.Else)
		case *bsl.And:
			todo = append(todo, y.A, y.B)
		case *bsl.Or:
			todo = append(todo, y.A, y.B)
		case *bsl.Not:
			todo = append(todo, y.X)
		case *bsl.Neg:
			todo = append(todo, y.X)
		case *bsl.Op:
			todo = append(todo, y.A, y.B)
		}
	}
	if out.Len() == 0 {
		return nil
	}
	return out
}
