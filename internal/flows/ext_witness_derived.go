// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Флаг формы, который модуль вычисляет из данных объекта («Флаг = ТипЗнч(Объект.Основание) = Тип(...)»
// при создании), а правка стоит под «Если Флаг Тогда» в обработчике поля. Сценарий «при X» на новом объекте
// (форма вне сценария – ext_reach.go) ветку не открывал: реквизиты нового пусты, ядро знает флаг ложным, допущение
// перебора «флаг = Истина» его не перекрывает – правка не исполнялась ни до, ни после (бенч мутантов 34:000). Здесь
// такой прогон – на записанном объекте: данные объекта неизвестны, флаг – тоже, и допущение его ставит. Процедуру
// правки уже исполнил сценарий записанного объекта (вариант сценария формы отчёта) – как раньше: его «при X» есть.
//
// Так же – переменная процедуры, которую вычисляет функция от объекта целиком: «Массив = Модуль.Список(Объект, Ложь);
// Если Массив.Количество() > 0 Тогда <правка>» в АвтоПодбор поля. У нового объекта список строится из пустых
// реквизитов, ядро знает его размер (0), и допущение «при Массив.Количество() = 1» ветку не открывало (бенч мутантов
// 49:038, 47:008). Допущение о самом имени или о его члене («Массив.Количество()») – прогон на записанном объекте.
//
// И имя, которое модуль вычисляет из такого имени: «Т = Объект.Респонденты.Выгрузить(...); Запрос.УстановитьПараметр(
// "Т", Т); Выборка = Запрос.Выполнить().Выбрать(); Пока Выборка.Следующий() Цикл <правка>». У нового объекта таблица
// пуста, выборка – тоже, и допущение «при Выборка.Следующий() = Истина» цикл не открывало (бенч мутантов 55:049):
// объект, методу которого передали данные объекта (параметр запроса), и имя, которому присвоили выражение с ним, – тоже
// из данных объекта.
//
// И функция модуля, которая возвращает выражение с данными объекта или с таким именем: «Функция ЕстьКанал(К)
// ДокументОбъект = РеквизитФормыВЗначение("Объект"); Возврат ДокументОбъект.ЕстьКанал(К)» – у нового объекта табличная
// часть пуста, ядро знает итог ложным, и допущение «при ЕстьКанал(...) = Истина» ветку команды не открывало (бенч
// мутантов 80:057). Значение основного реквизита формы («РеквизитФормыВЗначение("Объект")») – тоже данные объекта.

// extDerivedPasses – проходов по модулю (имя из имени, вычисленного раньше по тексту или позже).
const extDerivedPasses = 4

// extModuleDerived – простые имена, которым модуль присваивает выражение с данными объекта (extHasObjAttr) или с
// таким именем, объекты, методу которых передаёт их аргументом, и функции, которые возвращают такое выражение.
func extModuleDerived(m *bsl.Module) map[string]bool {
	out := map[string]bool{}
	has := func(e bsl.Expr) bool { return extHasObjAttr(e) || extHasName(e, out) }
	for range extDerivedPasses {
		n0 := len(out)
		extEachStmt(m, func(p *bsl.Proc, s bsl.Stmt) {
			switch x := s.(type) {
			case *bsl.Ret:
				if x.X != nil && has(x.X) {
					out[p.Key] = true
				}
			case *bsl.Set:
				if n, ok := x.Target.(*bsl.N); ok && has(x.Value) {
					out[n.Key] = true
				}
			case *bsl.Call:
				f, ok := x.X.(*bsl.F)
				if !ok {
					return
				}
				mm, ok := f.Fn.(*bsl.M)
				if !ok {
					return
				}
				r, ok := mm.X.(*bsl.N)
				if ok && slices.ContainsFunc(f.Args, func(a bsl.Expr) bool { return a != nil && has(a) }) {
					out[r.Key] = true
				}
			}
		})
		if len(out) == n0 {
			break
		}
	}
	return out
}

// extHasName – в выражении e есть простое имя из names.
func extHasName(e bsl.Expr, names map[string]bool) bool {
	found := false
	valWalk(e, func(y bsl.Expr) {
		if n, ok := y.(*bsl.N); ok && names[n.Key] {
			found = true
		}
	})
	return found
}

// extEachSet – присваивания процедур модуля m (и в ветках, циклах, попытках) по порядку.
func extEachSet(m *bsl.Module, f func(*bsl.Set)) {
	extEachStmt(m, func(_ *bsl.Proc, s bsl.Stmt) {
		if x, ok := s.(*bsl.Set); ok {
			f(x)
		}
	})
}

// extEachStmt – операторы процедур модуля m (с процедурой), кроме составных (и в ветках, циклах, попытках), по порядку.
func extEachStmt(m *bsl.Module, f func(*bsl.Proc, bsl.Stmt)) {
	var p *bsl.Proc
	var walk func(b bsl.Block)
	walk = func(b bsl.Block) {
		for _, s := range b {
			switch x := s.(type) {
			case *bsl.If:
				for _, br := range x.Branches {
					walk(br.Body)
				}
				walk(x.Else)
			case *bsl.Each:
				walk(x.Body)
			case *bsl.For:
				walk(x.Body)
			case *bsl.While:
				walk(x.Body)
			case *bsl.Try:
				walk(x.Body)
				walk(x.Except)
			default:
				f(p, s)
			}
		}
	}
	for _, p = range m.Procs {
		if ast, err := p.AST(); err == nil {
			walk(ast.Body)
		}
	}
}

// extHasObjAttr – в выражении e есть реквизит объекта («Объект.А», «Форма.Объект.А»), объект целиком – аргументом
// вызова («Функция(Объект)») или значение основного реквизита («РеквизитФормыВЗначение("Объект")»).
func extHasObjAttr(e bsl.Expr) bool {
	found := false
	valWalk(e, func(y bsl.Expr) {
		found = found || extObjAttrOf(y) != ""
		if f, ok := y.(*bsl.F); ok {
			for _, a := range f.Args {
				if n, ok := a.(*bsl.N); ok && (n.Key == "объект" || n.Key == "object") {
					found = true
				}
			}
			if n, ok := f.Fn.(*bsl.N); ok && (n.Key == "реквизитформывзначение" || n.Key == "formattributetovalue") &&
				len(f.Args) > 0 {
				if c, ok := f.Args[0].(*bsl.C); ok && slices.Contains([]string{"объект", "object"}, py.Lower(pstr(c.V))) {
					found = true
				}
			}
		}
	})
	return found
}

// extWitExisting – прогон «при X» сценария spec со значениями vals – на записанном объекте: сценарий – новый объект
// объектного вида, процедуру правки proc модуля path не исполнил ни один сценарий записанного (done), а допущение
// ставит значение имени (реквизит формы, переменная) или его члену, которое модуль вычисляет из данных объекта
// (derived).
func extWitExisting(spec Spec, vals canon.Obj, derived map[string]bool, done map[Proc]bool, path, proc string) bool {
	kind, _, _ := strings.Cut(pstr(get(spec, "base")), ".")
	if en, ok := source.RuTypes.Get(kind); ok {
		kind = en
	}
	if truthy(get(spec, "existing")) || !extObjKinds[kind] || done[Proc{path, py.Lower(proc)}] {
		return false
	}
	for _, kv := range vals {
		root := kv.K
		if i := strings.IndexAny(root, ".(["); i >= 0 {
			root = root[:i]
		}
		if derived[root] {
			return true
		}
	}
	return false
}

// extExistingRan – процедуры (имя в нижнем регистре), которые исполнили сценарии записанного объекта из bases.
func extExistingRan(bases []extWitBase) map[Proc]bool {
	out := map[Proc]bool{}
	for _, b := range bases {
		if truthy(get(b.spec, "existing")) {
			for p := range b.ran {
				out[Proc{p.Path, py.Lower(p.Name)}] = true
			}
		}
	}
	return out
}
