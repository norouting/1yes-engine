// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"maps"
	"slices"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

var (
	qpExec = map[string]bool{"выполнить": true, "execute": true, "выполнитьпакет": true, "executebatch": true,
		"выполнитьпакетспромежуточнымиданными": true, "executebatchwithintermediatedata": true}
	qpSet  = map[string]bool{"установитьпараметр": true, "setparameter": true}
	qpText = map[string]bool{"текст": true, "text": true}
	qpPars = map[string]bool{"параметры": true, "parameters": true}
	qpIns  = map[string]bool{"вставить": true, "insert": true}
	qpTemp = map[string]bool{"менеджервременныхтаблиц": true, "temptablesmanager": true}
)

// qpQuery – запрос-переменная процедуры: выражения текста, имена параметров (нижний регистр), строка первого
// выполнения (0 – не выполнен), bad – уходит из процедуры или правится так, что текст или параметры неизвестны.
type qpQuery struct {
	texts []qpAt[bsl.Expr]
	set   map[string]bool
	exec  int
	bad   bool
}

// qpAt – значение и строка оператора, который его присвоил.
type qpAt[T any] struct {
	v    T
	line int
}

// QueryUnset – параметры «&Имя» текста запроса, которых процедура не ставит: 1С на Выполнить() – исключение «Не задано
// значение параметра» (проба 8.3.27, 09.11: «Parameter value not specified "Имя"», и у запроса пакета; лишний параметр,
// «&» в комментарии и в строке запроса – без ошибки). Судим запрос – переменную процедуры, которую она создала (Новый
// Запрос, Новый Запрос(Текст)) и выполнила (Выполнить, ВыполнитьПакет, ВыполнитьПакетСПромежуточнымиДанными): текст –
// строковый литерал (прямо или через переменную, которой процедура присваивает только литералы, – последний до
// текста), параметры – УстановитьПараметр("Имя", ...), Параметры.Вставить("Имя", ...), Параметры.Имя = и
// Параметры["Имя"] = в любом месте процедуры. Не судим запрос, который уходит из процедуры (аргумент, присваивание,
// возврат), с именем параметра выражением, чтением Текст и Параметры, другим методом, текстом выражением (сложение,
// СтрЗаменить, функция, параметр процедуры) и переменную текста – аргумент вызова (параметр по ссылке: вызов мог её
// переписать). Name – имя параметра как в тексте, Line – строка первого выполнения. Для проверки правки
// (cmd/engine/check_calls.go): extQueryParams ловит то же на пути, если сценарий дошёл до Выполнить.
func QueryUnset(ctx *base.ModuleCtx) []UndefCall {
	var out []UndefCall
	for _, p := range ctx.Procs.Values() {
		if p.InPP {
			continue
		}
		ast, err := bsl.ParseProc(p.Text, p.Line, p.Exec)
		if err != nil || ast == nil {
			continue
		}
		qs := map[string]*qpQuery{}
		lits := map[string][]qpAt[string]{} // переменная → литералы, которые ей присваивают
		other := map[string]bool{}          // переменной присваивают не литерал
		qpSets(ast.Body, func(st *bsl.Set) {
			n, ok := st.Target.(*bsl.N)
			if !ok {
				return
			}
			switch v := st.Value.(type) {
			case *bsl.New:
				if v.Type == "запрос" || v.Type == "query" {
					q := qs[n.Key]
					if q == nil {
						q = &qpQuery{set: map[string]bool{}}
						qs[n.Key] = q
					}
					if len(v.Args) > 0 && v.Args[0] != nil {
						q.texts = append(q.texts, qpAt[bsl.Expr]{v.Args[0], st.At})
					}
					return
				}
			case *bsl.C:
				if s, ok := v.V.(string); ok {
					lits[n.Key] = append(lits[n.Key], qpAt[string]{s, st.At})
					return
				}
			}
			other[n.Key] = true
		})
		if len(qs) == 0 {
			continue
		}
		for k, q := range qs {
			q.bad = other[k] || len(lits[k]) > 0
		}
		for _, a := range ast.Params {
			if q := qs[a.Key]; q != nil {
				q.bad = true
			}
		}
		ref := map[string]bool{} // переменная – аргумент вызова: процедура могла её переписать (параметр по ссылке)
		qpBlock(ast.Body, qs, ref)
		for _, k := range slices.Sorted(maps.Keys(qs)) {
			q := qs[k]
			if q.bad || q.exec == 0 || len(q.texts) == 0 {
				continue
			}
			var texts []string
			known := true
			for _, x := range q.texts {
				switch t := x.v.(type) {
				case *bsl.C:
					s, ok := t.V.(string)
					known = known && ok
					texts = append(texts, s)
				case *bsl.N:
					// переменную текста код переиспользует для разных запросов – литерал, присвоенный последним до текста
					last := -1
					for i, l := range lits[t.Key] {
						if l.line <= x.line && (last < 0 || l.line >= lits[t.Key][last].line) {
							last = i
						}
					}
					known = known && !other[t.Key] && !ref[t.Key] && last >= 0 && qs[t.Key] == nil
					if last >= 0 {
						texts = append(texts, lits[t.Key][last].v)
					}
				default:
					known = false
				}
			}
			if !known {
				continue
			}
			seen := map[string]bool{}
			for _, s := range texts {
				for _, name := range ExtQueryParamNames(s) {
					if key := py.Lower(name); !seen[key] && !q.set[key] {
						seen[key] = true
						out = append(out, UndefCall{Name: name, Proc: p.Name, Line: q.exec})
					}
				}
			}
		}
	}
	return out
}

// qpSets – присваивания блока b и вложенных блоков.
func qpSets(b bsl.Block, f func(*bsl.Set)) {
	for _, s := range b {
		switch t := s.(type) {
		case *bsl.Set:
			f(t)
		case *bsl.If:
			for _, br := range t.Branches {
				qpSets(br.Body, f)
			}
			qpSets(t.Else, f)
		case *bsl.Each:
			qpSets(t.Body, f)
		case *bsl.For:
			qpSets(t.Body, f)
		case *bsl.While:
			qpSets(t.Body, f)
		case *bsl.Try:
			qpSets(t.Body, f)
			qpSets(t.Except, f)
		}
	}
}

// qpBlock – обращения блока b к запросам qs: текст, параметры, выполнение; прочее обращение – bad.
func qpBlock(b bsl.Block, qs map[string]*qpQuery, ref map[string]bool) {
	for _, s := range b {
		line := s.Line()
		x := func(e bsl.Expr) { qpExpr(e, line, qs, ref) }
		switch t := s.(type) {
		case *bsl.Set:
			x(t.Value)
			switch tg := t.Target.(type) {
			case *bsl.N:
				// создание запроса и литерал переменной разобраны в qpSets
			case *bsl.M:
				if q := qpOf(tg.X, qs); q != nil && qpText[tg.Key] {
					q.texts = append(q.texts, qpAt[bsl.Expr]{t.Value, line})
				} else if q := qpParsOf(tg.X, qs); q != nil {
					q.set[tg.Key] = true
				} else {
					x(tg)
				}
			case *bsl.I:
				if q := qpParsOf(tg.X, qs); q != nil {
					if name, ok := qpName(tg.Index); ok {
						q.set[py.Lower(name)] = true
					} else {
						q.bad = true
					}
					x(tg.Index)
				} else {
					x(tg)
				}
			default:
				x(t.Target)
			}
		case *bsl.Call:
			x(t.X)
		case *bsl.If:
			for _, br := range t.Branches {
				qpExpr(br.Cond, br.At, qs, ref)
				qpBlock(br.Body, qs, ref)
			}
			qpBlock(t.Else, qs, ref)
		case *bsl.Each:
			if q := qs[py.Lower(t.Var)]; q != nil {
				q.bad = true
			}
			x(t.Coll)
			qpBlock(t.Body, qs, ref)
		case *bsl.For:
			x(t.From)
			x(t.To)
			qpBlock(t.Body, qs, ref)
		case *bsl.While:
			x(t.Cond)
			qpBlock(t.Body, qs, ref)
		case *bsl.Try:
			qpBlock(t.Body, qs, ref)
			qpBlock(t.Except, qs, ref)
		case *bsl.Ret:
			x(t.X)
		case *bsl.Raise:
			x(t.X)
		}
	}
}

// qpExpr – обращения выражения e к запросам qs (строка line); переменные – аргументы вызовов – в ref.
func qpExpr(e bsl.Expr, line int, qs map[string]*qpQuery, ref map[string]bool) {
	x := func(e bsl.Expr) { qpExpr(e, line, qs, ref) }
	switch t := e.(type) {
	case *bsl.N:
		if q := qs[t.Key]; q != nil {
			q.bad = true
		}
	case *bsl.F:
		if m, ok := t.Fn.(*bsl.M); ok {
			if q := qpOf(m.X, qs); q != nil {
				switch {
				case qpExec[m.Key]:
					if q.exec == 0 {
						q.exec = line
					}
				case qpSet[m.Key] && len(t.Args) > 0:
					qpSetName(q, t.Args[0])
				default:
					q.bad = true
				}
				for _, a := range t.Args {
					x(a)
				}
				return
			}
			if q := qpParsOf(m.X, qs); q != nil {
				if qpIns[m.Key] && len(t.Args) > 0 {
					qpSetName(q, t.Args[0])
				} else {
					q.bad = true
				}
				for _, a := range t.Args {
					x(a)
				}
				return
			}
		}
		if _, ok := t.Fn.(*bsl.N); !ok {
			x(t.Fn)
		}
		for _, a := range t.Args {
			if n, ok := a.(*bsl.N); ok {
				ref[n.Key] = true
			}
			x(a)
		}
	case *bsl.M:
		if q := qpOf(t.X, qs); q != nil {
			if !qpTemp[t.Key] { // чтение Текст, Параметры и прочего
				q.bad = true
			}
			return
		}
		x(t.X)
	case *bsl.I:
		x(t.X)
		x(t.Index)
	case *bsl.New:
		for _, a := range t.Args {
			x(a)
		}
	case *bsl.NewD:
		for _, a := range t.Args {
			x(a)
		}
	case *bsl.Cond:
		x(t.If)
		x(t.Then)
		x(t.Else)
	case *bsl.And:
		x(t.A)
		x(t.B)
	case *bsl.Or:
		x(t.A)
		x(t.B)
	case *bsl.Not:
		x(t.X)
	case *bsl.Neg:
		x(t.X)
	case *bsl.Op:
		x(t.A)
		x(t.B)
	}
}

// qpOf – запрос, если e – его переменная.
func qpOf(e bsl.Expr, qs map[string]*qpQuery) *qpQuery {
	if n, ok := e.(*bsl.N); ok {
		return qs[n.Key]
	}
	return nil
}

// qpParsOf – запрос, если e – «Запрос.Параметры».
func qpParsOf(e bsl.Expr, qs map[string]*qpQuery) *qpQuery {
	if m, ok := e.(*bsl.M); ok && qpPars[m.Key] {
		return qpOf(m.X, qs)
	}
	return nil
}

// qpSetName – параметр a поставлен: имя литералом; выражение – запрос не судим.
func qpSetName(q *qpQuery, a bsl.Expr) {
	if name, ok := qpName(a); ok {
		q.set[py.Lower(name)] = true
	} else {
		q.bad = true
	}
}

func qpName(a bsl.Expr) (string, bool) {
	if c, ok := a.(*bsl.C); ok {
		s, ok := c.V.(string)
		return s, ok
	}
	return "", false
}
