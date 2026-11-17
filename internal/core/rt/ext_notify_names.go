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

// extNotifyThis – модуль оповещения «этот модуль»: Новый ОписаниеОповещения("Имя", ЭтотОбъект) в форме и команде.
var extNotifyThis = map[string]bool{"этотобъект": true, "thisobject": true, "этаформа": true, "thisform": true}

// NotifyCalls – процедуры, имя которых модуль передаёт строкой, а платформа вызовет потом (ответ на вопрос, закрытие
// формы, таймер), и которых нет: Новый ОписаниеОповещения("Имя", ЭтотОбъект | ЭтаФорма) в модуле формы и команды и
// ПодключитьОбработчикОжидания("Имя", ...) в модуле формы – процедуры Имя в модуле (с расширениями) нет; Новый
// ОписаниеОповещения("Имя", ОбщийМодуль) – has(модуль, имя) ложь (нет экспортной). Имя строкой компиляция не проверяет,
// исключение – когда оповещение сработает. Имя модуля – не параметр и не переменная процедуры, не имя его объекта own;
// строка внутри #Если – нет. Name – «Имя» или «Модуль.Имя» как в коде; для проверки правки (cmd/engine/check_calls.go).
func NotifyCalls(ctx *base.ModuleCtx, common *py.Dict[string, string], own Names,
	has func(mod, key string) bool) []UndefCall {
	var out []UndefCall
	form, this := ctx.Kind == "form", ctx.Kind == "form" || ctx.Kind == "command"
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
			if cond[line] {
				return
			}
			switch t := x.(type) {
			case *bsl.New:
				if t.Type != "описаниеоповещения" && t.Type != "notifydescription" || len(t.Args) < 2 {
					return
				}
				name, ok := extNotifyName(t.Args[0])
				n, isN := t.Args[1].(*bsl.N)
				if !ok || !isN {
					return
				}
				key := py.Lower(name)
				switch {
				case extNotifyThis[n.Key]:
					if this && !ctx.Has(key, false) {
						out = append(out, UndefCall{Name: name, Proc: p.Name, Line: line})
					}
				case !local[n.Key] && !ctx.Vars.Has(n.Key) && (own == nil || !own.Has(n.Key)) && common.Has(n.Key) &&
					!has(n.Key, key):
					out = append(out, UndefCall{Name: n.Name + "." + name, Proc: p.Name, Line: line})
				}
			case *bsl.F:
				if !form || len(t.Args) == 0 {
					return
				}
				switch f := t.Fn.(type) {
				case *bsl.N:
					if f.Key != "подключитьобработчикожидания" && f.Key != "attachidlehandler" {
						return
					}
				case *bsl.M:
					if n, ok := f.X.(*bsl.N); !ok || !extNotifyThis[n.Key] ||
						f.Key != "подключитьобработчикожидания" && f.Key != "attachidlehandler" {
						return
					}
				default:
					return
				}
				if name, ok := extNotifyName(t.Args[0]); ok && !ctx.Has(py.Lower(name), false) {
					out = append(out, UndefCall{Name: name, Proc: p.Name, Line: line})
				}
			}
		})
	}
	return out
}

// extNotifyName – имя процедуры строковым литералом (только буквы, цифры и «_»); выражение – не судим.
func extNotifyName(x bsl.Expr) (string, bool) {
	c, ok := x.(*bsl.C)
	if !ok {
		return "", false
	}
	s, ok := c.V.(string)
	if !ok || s == "" {
		return "", false
	}
	for _, r := range s {
		if !py.IsWord(r) {
			return "", false
		}
	}
	return s, true
}
