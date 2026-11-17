// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Обработчик изменения поля, который помнит прошлый ввод: «Если Не ПустаяСтрока(ТекИмя) И ТекИмя <> Объект.Имя Тогда
// Объект.Наименование = СтрЗаменить(Объект.Наименование, ТекИмя, Объект.Имя); ... КонецЕсли; ТекИмя = Объект.Имя» –
// реквизит формы или переменная модуля, которую обработчик читает раньше, чем присваивает. Первый ввод в поле видит её
// начальной, и ветка по прошлому вводу не исполнялась ни до, ни после правки: правка условия в ней была «без
// изменений» (бенч мутантов 08.11, набор 65:019). Здесь сценарий формы (ext_reach.go) меняет такое поле дважды – второй
// раз другим значением, как пользователь, который поправил ввод.

// extChangeAgain – второй ввод в поле: заполнено другим значением (у строки – другой текст).
const extChangeAgain = "заполнено: другое"

// extKeepsInput – обработчик h модуля формы file (до или после правки) помнит прошлый ввод (extReadsBeforeSet).
func (ix *impIx) extKeepsInput(file, h string) bool {
	for _, side := range []string{"after", "before"} {
		for _, p := range ix.procs(file, side) {
			if py.Lower(p.Name) == h && extReadsBeforeSet(p) {
				return true
			}
		}
	}
	return false
}

// extReadsBeforeSet – процедура p присваивает имя («Имя = ...»), которое текстом выше читает, не присвоив: не параметр,
// не Перем и не переменная цикла – значит, реквизит формы или переменная модуля, которая живёт между вызовами.
func extReadsBeforeSet(p *impProc) bool {
	ast, err := bsl.ParseProc(p.Text, p.Line, false)
	if err != nil {
		return false
	}
	set, read := map[string]bool{}, map[string]bool{}
	for _, x := range ast.Params {
		set[x.Key] = true
	}
	var expr func(x bsl.Expr)
	exprs := func(xs []bsl.Expr) {
		for _, x := range xs {
			expr(x)
		}
	}
	expr = func(x bsl.Expr) {
		switch x := x.(type) {
		case *bsl.N:
			if !set[x.Key] {
				read[x.Key] = true
			}
		case *bsl.M:
			expr(x.X)
		case *bsl.I:
			exprs([]bsl.Expr{x.X, x.Index})
		case *bsl.F:
			if _, name := x.Fn.(*bsl.N); !name { // имя вызова – процедура, не переменная
				expr(x.Fn)
			}
			exprs(x.Args)
		case *bsl.New:
			exprs(x.Args)
		case *bsl.NewD:
			exprs(x.Args)
		case *bsl.Cond:
			exprs([]bsl.Expr{x.If, x.Then, x.Else})
		case *bsl.And:
			exprs([]bsl.Expr{x.A, x.B})
		case *bsl.Or:
			exprs([]bsl.Expr{x.A, x.B})
		case *bsl.Not:
			expr(x.X)
		case *bsl.Neg:
			expr(x.X)
		case *bsl.Op:
			exprs([]bsl.Expr{x.A, x.B})
		}
	}
	keeps := false
	var block func(b bsl.Block)
	block = func(b bsl.Block) {
		for _, s := range b {
			switch s := s.(type) {
			case *bsl.Set:
				expr(s.Value)
				if n, ok := s.Target.(*bsl.N); ok {
					keeps = keeps || read[n.Key]
					set[n.Key] = true
				} else {
					expr(s.Target)
				}
			case *bsl.Call:
				expr(s.X)
			case *bsl.If:
				for _, br := range s.Branches {
					expr(br.Cond)
					block(br.Body)
				}
				block(s.Else)
			case *bsl.Each:
				expr(s.Coll)
				set[s.Var] = true
				block(s.Body)
			case *bsl.For:
				exprs([]bsl.Expr{s.From, s.To})
				set[s.Var] = true
				block(s.Body)
			case *bsl.While:
				expr(s.Cond)
				block(s.Body)
			case *bsl.Try:
				block(s.Body)
				block(s.Except)
			case *bsl.Ret:
				expr(s.X)
			case *bsl.Raise:
				expr(s.X)
			case *bsl.Var:
				for _, n := range s.Names {
					set[n] = true
				}
			}
		}
	}
	block(ast.Body)
	return keeps
}
