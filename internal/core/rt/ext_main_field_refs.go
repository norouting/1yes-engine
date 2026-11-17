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
)

// MainFieldRefs – обращения модуля формы ctx к полю основного реквизита формы объекта «Объект.Имя» (main – имя
// реквизита в нижнем регистре; чтение, присваивание, метод поля, поле параметром), которого у объекта нет: known(имя
// в нижнем регистре) ложь. Компиляция имя поля не проверяет, исключение «Поле объекта не обнаружено» – когда строка
// выполнится (то же на пути – extNoMainField). Не судим: метод самого реквизита («Объект.Свойство(...)» – метод данных
// формы; метода нет – другая ошибка), реквизит – переменная модуля, параметр или локальная переменная процедуры,
// процедура без контекста формы (реквизитов формы не видно – это скажет компиляция), обращение внутри Попытка, строки
// внутри #Если, процедуры препроцессора. Одно имя – одна строка (первая). Name – имя как в коде; для проверки правки
// (cmd/engine/check_calls.go).
func MainFieldRefs(ctx *base.ModuleCtx, main string, known func(key string) bool) []UndefCall {
	if ctx.Kind != "form" || main == "" || ctx.Vars.Has(main) {
		return nil
	}
	_, cond := extProcLines(ctx)
	var out []UndefCall
	seen := map[string]bool{}
	for _, p := range ctx.Procs.Values() {
		if p.InPP || extFormDir(p) == "noctx" {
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
		if local[main] {
			continue
		}
		tries := map[int]bool{}
		extTryLines(ast.Body, false, tries)
		called := map[*bsl.M]bool{}
		extWalkBlock(ast.Body, func(e bsl.Expr, _ int) {
			if f, ok := e.(*bsl.F); ok {
				if m, ok := f.Fn.(*bsl.M); ok {
					called[m] = true
				}
			}
		})
		extWalkBlock(ast.Body, func(e bsl.Expr, line int) {
			m, ok := e.(*bsl.M)
			if !ok || called[m] || cond[line] || tries[line] || seen[m.Key] || known(m.Key) {
				return
			}
			if n, ok := m.X.(*bsl.N); ok && n.Key == main {
				seen[m.Key] = true
				out = append(out, UndefCall{Name: m.Name, Proc: p.Name, Line: line})
			}
		})
	}
	return out
}
