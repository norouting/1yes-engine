// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Вызов процедуры общего модуля, модуля менеджера или модуля HTTP- и веб-сервиса напрямую – вызов сценария кода
// (Code.Calls) вида «common:Модуль.Процедура», «manager:Вид.Имя.Процедура» (вид – как в метаданных: Catalog, Document
// ...) или «service:HTTPService.Имя.Процедура» (WebService): параметры
// неизвестны, результат функции – в журнал этапов присваиваниями «результат» (поля структуры и соответствия со
// строковыми ключами или само значение). Так проверка правки исполняет процедуру, до которой не дошёл ни один
// сценарий (flows/ext_reach.go).

// ExtReturnOf – присваивание журнала этапов: результат функции, вызванной напрямую.
const ExtReturnOf = "результат"

// extNoRef – тип ссылки для типа объекта у вида без ссылки (обработка, отчёт: ОбработкаОбъект.Имя): метод модуля
// объекта обработки вызовом напрямую – сценарий кода на её объекте; ok=false – вид не такой или не base.Ext (как у
// порта: KeyError).
func extNoRef(kind string) (string, bool) {
	if !base.Ext || kind != "DataProcessor" && kind != "Report" {
		return "", false
	}
	ru, ok := base.RuKinds.Get(kind)
	return py.Lower(ru) + "ссылка", ok
}

// extDirectCall – вызов напрямую; ok=false – name не такой вызов (метод модуля объекта – как у порта).
func (e *Engine) extDirectCall(st *base.State, name string) (*base.State, bool) {
	kind, rest, found := strings.Cut(name, ":")
	if !found || kind != "common" && kind != "manager" && kind != "service" {
		return st, false
	}
	var ctx *base.ModuleCtx
	proc := ""
	if kind == "common" {
		mod, p, ok := strings.Cut(rest, ".")
		if !ok {
			return st, false
		}
		ctx, proc = e.Module("common", "", mod), p
	} else {
		parts := strings.SplitN(rest, ".", 3)
		if len(parts) != 3 {
			return st, false
		}
		ctx, proc = e.Module(kind, parts[0], parts[1]), parts[2]
	}
	key := py.Lower(proc)
	if ctx == nil || !ctx.Has(key, false) {
		e.Note("вызов напрямую " + rest + ": процедуры нет")
		return st, true
	}
	p, _ := ctx.Procs.Get(key)
	ast, err := p.AST()
	if err != nil {
		startThrow(err)
	}
	vals := make([]base.Value, len(ast.Params))
	for i := range vals {
		vals[i] = base.U
	}
	_, end := e.Stage("Вызов напрямую: "+rest, "объект")
	defer end()
	ret := e.Foreign(ctx, key, make([]bsl.Expr, len(vals)), st, vals, 0)
	if head := py.Lower(py.LStrip(p.Text)); e.Trace != nil && (strings.HasPrefix(head, "функция") ||
		strings.HasPrefix(head, "function")) {
		e.extReturn(ret, st)
	}
	return st, true
}

// extReturn – результат функции в журнал этапов: структура и соответствие со строковыми ключами – по полю, иначе –
// значение целиком.
func (e *Engine) extReturn(v base.Value, st *base.State) {
	if c, ok := v.(*base.Coll); ok && (c.Kind == "struct" || c.Kind == "fstruct") {
		if p := st.R(c).P(); p != nil {
			for _, en := range p.All() {
				e.Trace.Assign(ExtReturnOf, en.Name, en.V)
			}
			return
		}
	}
	e.Trace.Assign(ExtReturnOf, "значение", v)
}
