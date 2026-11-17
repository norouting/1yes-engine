// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"slices"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Параметр процедуры, значение которого приходит из места вызова: «УстановитьОтметку(Элементы.Сумма, Не
// ОтсутствуетСумма)», а в теле – «Если Условие Тогда ... Иначе <правка>». Перебор даёт «при Условие = Ложь», но в
// сценарии формы параметр известен – его вычислил вызов из реквизита формы, – и допущение его не перекрывает: ветка
// правки не исполнялась ни до, ни после правки (бенч мутантов 22:033). Перекрыть параметр по имени нельзя – допущения
// модуля стоят по ключу выражения, и одноимённое имя другой процедуры получило бы то же значение. Здесь булево значение
// параметра «при X» – значением аргумента вызова из модуля: реквизит формы (и «Не реквизит») – вводом в его поле или
// состоянием формы, как имя самого перебора (ext_witness_input.go, extFormState), реквизит объекта формы («Объект.А»)
// – данными сценария. Вызовов несколько – берётся первый, аргумент которого так задаётся.

// extArg – аргумент вызова процедуры модуля: имя реквизита (как в коде), реквизит объекта, с «Не».
type extArg struct {
	name     string
	obj, neg bool
}

// extCallArgs – аргументы вызовов процедур модуля m: ключ процедуры → ключ параметра → аргументы вызовов по порядку
// (простое имя, не параметр вызывающей процедуры, «Объект.А», «Не» перед ними). Параметр, который процедура
// присваивает, – не в счёт.
func extCallArgs(m *bsl.Module) map[string]map[string][]extArg {
	params := map[string][]string{}
	for _, p := range m.Procs {
		ast, err := p.AST()
		if err != nil {
			continue
		}
		locals, _ := p.Locals()
		ks := make([]string, len(ast.Params))
		for i, x := range ast.Params {
			if !slices.Contains(locals, x.Key) {
				ks[i] = x.Key
			}
		}
		params[p.Key] = ks
	}
	out := map[string]map[string][]extArg{}
	for _, p := range m.Procs {
		ast, err := p.AST()
		if err != nil {
			continue
		}
		own := map[string]bool{}
		for _, x := range ast.Params {
			own[x.Key] = true
		}
		call := func(e bsl.Expr) {
			f, ok := e.(*bsl.F)
			if !ok {
				return
			}
			n, ok := f.Fn.(*bsl.N)
			if !ok {
				return
			}
			ks := params[n.Key]
			for i, x := range f.Args {
				if i >= len(ks) {
					break
				}
				if a, ok := extArgOf(x, own); ok && ks[i] != "" {
					if out[n.Key] == nil {
						out[n.Key] = map[string][]extArg{}
					}
					out[n.Key][ks[i]] = append(out[n.Key][ks[i]], a)
				}
			}
		}
		var walk func(b bsl.Block)
		walk = func(b bsl.Block) {
			for _, s := range b {
				for _, x := range valOwn(s) {
					valWalk(x.e, call)
				}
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
				}
			}
		}
		walk(ast.Body)
	}
	return out
}

// extArgOf – аргумент вызова e, если это реквизит: простое имя (не из own – параметров вызывающей процедуры),
// «Объект.А», «Не» перед ними.
func extArgOf(e bsl.Expr, own map[string]bool) (extArg, bool) {
	neg := false
	if x, ok := e.(*bsl.Not); ok {
		e, neg = x.X, true
	}
	if n, ok := e.(*bsl.N); ok && !own[n.Key] {
		return extArg{name: n.Name, neg: neg}, true
	}
	if a := extObjAttrOf(e); a != "" {
		return extArg{name: a, obj: true, neg: neg}, true
	}
	return extArg{}, false
}

// extArgData – данные data и ввод change сценария формы «при X» со значениями булевых параметров процедуры proc из
// допущений vals – аргументами её вызовов (args, extCallArgs): ввод в поле реквизита (inputs), состояние формы (attrs,
// sets – extFormState) или реквизит объекта; parts – части метки для данных (ввод метит вызывающий).
func extArgData(data canon.Obj, change []any, vals canon.Obj, proc string, args map[string]map[string][]extArg,
	inputs, attrs map[string]string, sets map[string]map[string][]any) (canon.Obj, []any, []string) {
	var parts []string
	has := func(n string) bool {
		return slices.ContainsFunc(data, func(x canon.KV) bool { return py.Lower(x.K) == n }) ||
			slices.ContainsFunc(change, func(c any) bool { return py.Lower(pstr(list(c)[0])) == n })
	}
	for _, kv := range vals {
		v, ok := kv.V.(bool)
		if !ok {
			continue
		}
		for _, a := range args[py.Lower(proc)][kv.K] {
			n, x := py.Lower(a.name), v != a.neg
			if has(n) {
				break
			}
			if a.obj {
				data = append(data, canon.KV{K: a.name, V: x})
				parts = append(parts, extObjPrefix+a.name+" = "+WitnessAssumeText(x))
				break
			}
			if name, ok := inputs[n]; ok {
				change = append(change, []any{name, x})
				break
			}
			if d := extFormState(data, canon.Obj{{K: n, V: x}}, attrs, sets, proc); len(d) > len(data) {
				data = d
				parts = append(parts, attrs[n]+" = "+WitnessAssumeText(x))
				break
			}
		}
	}
	return data, change, parts
}
