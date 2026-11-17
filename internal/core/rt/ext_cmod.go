// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// NoMethod – ошибка платформы: у объекта нет метода с таким именем (у общего модуля – экспортной процедуры).
const NoMethod = "Метод объекта не обнаружен"

// extNoMethod – вызов «ОбщийМодуль.Метод(...)» (recv – имя модуля), когда у общего модуля (текст известен, с
// расширениями) нет процедуры key или она не экспортная: исключение платформы «Метод объекта не обнаружен (Метод)»,
// путь обрывается, как у 1С (CheckConfig – только предупреждение расширенной проверки «Invalid method possible», модуль
// компилируется). Имя модуля может закрывать реквизит формы или объекта с тем же именем (данных реквизита на пути нет –
// ядро берёт общий модуль): проверяем только из общего модуля, основной формы и модуля объекта с известными именами
// его объекта. Внутри Попытка – ничего (как extNoItem). У Python такой вызов – неизвестный, путь идёт дальше.
func (e *Engine) extNoMethod(recv, key string) {
	if key == "" || !e.extCmodSure(recv) {
		return
	}
	text := OptStr{V: NoMethod + " (" + e.extItemName(key) + ")", Ok: true}
	e.Trace.Raise(text, e.CurLine, false)
	panic(&base.Raise{What: text.V})
}

// extCmodSure – вызов «recv.Метод(...)» на пути судим как вызов общего модуля recv (extNoMethod, extForeignArity):
// точный прогон вне Попытка, модуль – общий, основная форма или модуль объекта с известными именами объекта, и recv – не
// реквизит формы или объекта.
func (e *Engine) extCmodSure(recv string) bool {
	if !(e.Exact && e.Trace != nil) || e.Trace.Flow != nil || e.Tries != 0 || len(e.Stack) == 0 {
		return false
	}
	ctx := e.Stack[len(e.Stack)-1].Ctx
	switch {
	case ctx == nil:
		return false
	case ctx.Kind == "form":
		return ctx == e.FormCtx && e.Form != nil && e.Form.Attrs != nil && e.Form.ExtKnown == nil && !e.Form.Attrs.Has(recv)
	case extObjModule(ctx):
		own := e.extObjNames(ctx)
		return own != nil && !own.Has(recv)
	}
	return ctx.Kind == "common"
}

// CmodCalls – вызовы «ОбщийМодуль.Метод(...)» в процедурах модуля (имя модуля – не параметр и не переменная
// процедуры, не имя его объекта own, строка – не внутри #Если), у которых has(модуль, метод) – ложь (ключи – в нижнем
// регистре, Name – «Модуль.Метод» как в коде); для сверки на корпусах (conform/ext_compile_scan_test.go) и проверки
// правки (cmd/engine/check_calls.go): extNoMethod ловит их на пути.
func CmodCalls(ctx *base.ModuleCtx, common *py.Dict[string, string], own Names,
	has func(mod, key string) bool) []UndefCall {
	var out []UndefCall
	_, cond := extProcLines(ctx)
	for _, p := range ctx.Procs.Values() {
		if p.InPP {
			continue
		}
		ast, err := bsl.ParseProc(p.Text, p.Line, p.Exec)
		if err != nil || ast == nil {
			continue
		}
		local := map[string]bool{}
		for _, a := range ast.Params {
			local[a.Key] = true
		}
		for _, n := range bsl.Locals(ast.Body) {
			local[n] = true
		}
		extWalkBlock(ast.Body, func(x bsl.Expr, line int) {
			f, ok := x.(*bsl.F)
			if !ok {
				return
			}
			m, ok := f.Fn.(*bsl.M)
			if !ok || cond[line] {
				return
			}
			n, ok := m.X.(*bsl.N)
			if ok && !local[n.Key] && !ctx.Vars.Has(n.Key) && (own == nil || !own.Has(n.Key)) && common.Has(n.Key) &&
				!has(n.Key, m.Key) {
				out = append(out, UndefCall{Name: n.Name + "." + m.Name, Proc: p.Name, Line: line})
			}
		})
	}
	return out
}
