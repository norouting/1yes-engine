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

// Параметр процедуры правки, который места вызова передают литералом: «Прочитать(Истина)» в обработчике создания
// формы, «Прочитать()» (по умолчанию Ложь) – в обработчике изменения поля, а в теле – «Если Изм И Не Полное Тогда».
// Сценарий формы исполняет только первый вызов, перебор даёт «при Полное = Ложь», но параметр известен – его передал
// вызов, допущение его не перекрывает: ветка, где правка решает иначе, не исполнялась (бенч мутантов 30:005: «И» → «ИЛИ»
// – «без изменений»). Пользователь доходит до неё, изменив поле. Здесь, если значение перебора параметру передаёт
// литералом или значением по умолчанию вызов из обработчика изменения поля формы, сценарий «при X» сначала вводит в
// это поле «заполнено» (как ext_witness_onchange.go), затем – свои изменения.

// extCallLits – литеральные аргументы вызовов процедур модуля m: ключ процедуры → ключ параметра → вызывающая
// процедура → значения (литерал аргумента; аргумент пропущен – значение параметра по умолчанию). Параметр, который
// процедура присваивает, – не в счёт.
func extCallLits(m *bsl.Module) map[string]map[string]map[string][]any {
	params := map[string][]bsl.Param{}
	for _, p := range m.Procs {
		ast, err := p.AST()
		if err != nil {
			continue
		}
		locals, _ := p.Locals()
		ps := make([]bsl.Param, len(ast.Params))
		for i, x := range ast.Params {
			if !slices.Contains(locals, x.Key) {
				ps[i] = x
			}
		}
		params[p.Key] = ps
	}
	out := map[string]map[string]map[string][]any{}
	for _, p := range m.Procs {
		ast, err := p.AST()
		if err != nil {
			continue
		}
		extEachCall(ast.Body, func(f *bsl.F) {
			n, ok := f.Fn.(*bsl.N)
			if !ok || n.Key == p.Key {
				return
			}
			for i, x := range params[n.Key] {
				if x.Key == "" {
					continue
				}
				arg := x.Default
				if i < len(f.Args) && f.Args[i] != nil {
					arg = f.Args[i]
				}
				if arg == nil {
					continue
				}
				c := wConst(arg)
				switch c.(type) {
				case bool, int64, string:
				default:
					continue
				}
				if out[n.Key] == nil {
					out[n.Key] = map[string]map[string][]any{}
				}
				if out[n.Key][x.Key] == nil {
					out[n.Key][x.Key] = map[string][]any{}
				}
				out[n.Key][x.Key][p.Key] = append(out[n.Key][x.Key][p.Key], c)
			}
		})
	}
	return out
}

// extEachCall – вызовы f(...) в операторах блока b и вложенных блоках.
func extEachCall(b bsl.Block, fn func(*bsl.F)) {
	call := func(e bsl.Expr) {
		if f, ok := e.(*bsl.F); ok {
			fn(f)
		}
	}
	for _, s := range b {
		for _, x := range valOwn(s) {
			valWalk(x.e, call)
		}
		switch x := s.(type) {
		case *bsl.If:
			for _, br := range x.Branches {
				extEachCall(br.Body, fn)
			}
			extEachCall(x.Else, fn)
		case *bsl.Each:
			extEachCall(x.Body, fn)
		case *bsl.For:
			extEachCall(x.Body, fn)
		case *bsl.While:
			extEachCall(x.Body, fn)
		case *bsl.Try:
			extEachCall(x.Body, fn)
			extEachCall(x.Except, fn)
		}
	}
}

// extCallerChange – изменения полей перед изменениями сценария change: допущения vals дают параметру процедуры proc
// значение, которое литералом передаёт ей вызов из обработчика изменения поля (onChange; lits – extCallLits). Второе –
// параметр → поле.
func extCallerChange(vals canon.Obj, proc string, lits map[string]map[string]map[string][]any,
	onChange map[string]string, change []any) ([]any, map[string]string) {
	var out []any
	fields := map[string]string{}
	in := func(field string) bool {
		return slices.ContainsFunc(append(slices.Clone(change), out...), func(c any) bool {
			return pstr(list(c)[0]) == field
		})
	}
	for _, kv := range vals {
		callers := lits[py.Lower(proc)][kv.K]
		ps := make([]string, 0, len(callers))
		for p := range callers {
			ps = append(ps, p)
		}
		slices.Sort(ps)
		for _, p := range ps {
			field, ok := onChange[p]
			if !ok || in(field) || !slices.Contains(callers[p], kv.V) {
				continue
			}
			out = append(out, []any{field, Filled})
			fields[kv.K] = field
			break
		}
	}
	return out, fields
}
