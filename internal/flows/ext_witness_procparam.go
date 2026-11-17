// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Обработчик создания передаёт параметр формы в процедуру модуля («ЗаполнитьПоОснованию(Параметры.Основание)»), а
// правка ветвится по её параметру («Если ЗначениеЗаполнено(Основание) И ТипЗнч(Основание) = Тип(...)»). Сценарий формы
// открывает её без параметров: параметр процедуры известен (Неопределено), допущение перебора его не перекрывает, и ни
// один прогон «при Основание = ...» до другой ветки не доходил. Здесь параметр процедуры, которому вызов в модуле
// передаёт «Параметры.П», – имя из параметра формы (данные «Параметры.П», как у присваивания), а «пусто» при ТипЗнч
// ссылочного типа в том же допущении – пустая ссылка этого типа (rt/ext_param_ref.go): ЗначениеЗаполнено – ложь, тип –
// тот, что в допущении.

// extProcParamSources – параметры процедур модуля m, которым вызов в модуле передаёт параметр формы: add(параметр,
// «Параметры.П»).
func extProcParamSources(m *bsl.Module, add func(name, p string)) {
	bind := func(e bsl.Expr) {
		f, ok := e.(*bsl.F)
		if !ok {
			return
		}
		n, ok := f.Fn.(*bsl.N)
		if !ok || m.Proc(n.Key) == nil {
			return
		}
		ast, err := m.Proc(n.Key).AST()
		if err != nil {
			return
		}
		for i, a := range f.Args {
			x, ok := a.(*bsl.M)
			if i >= len(ast.Params) || !ok || x.Name == "" || !extIsParams(x.X) {
				continue
			}
			add(ast.Params[i].Key, "Параметры."+x.Name)
		}
	}
	var walk func(b bsl.Block)
	walk = func(b bsl.Block) {
		for _, s := range b {
			switch x := s.(type) {
			case *bsl.Call:
				bind(x.X)
			case *bsl.Set:
				bind(x.Value)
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
	for _, p := range m.Procs {
		if ast, err := p.AST(); err == nil {
			walk(ast.Body)
		}
	}
}

// extTypedEmpty – данные сценария формы xdata: параметр формы имени «пусто» (psrc), у которого допущения xvals ставят
// ТипЗнч ссылочного типа, – пустой ссылкой этого типа («Документ.Тест.ПустаяСсылка»).
func extTypedEmpty(xdata, xvals canon.Obj, psrc map[string]string) canon.Obj {
	if !base.Ext {
		return xdata
	}
	for _, kv := range xvals {
		inner, ok := strings.CutPrefix(kv.K, "типзнч(")
		if !ok {
			inner, ok = strings.CutPrefix(kv.K, "typeof(")
		}
		inner, closed := strings.CutSuffix(inner, ")")
		o, _ := kv.V.(canon.Obj)
		t, _ := o.Get("type")
		v, has := xvals.Get(inner)
		p, src := psrc[inner]
		ts, isS := t.(string)
		if !ok || !closed || !has || v != nil || !src || !isS {
			continue
		}
		if x, cur := extEmptyRefData(ts), getKV(xdata, p); x != "" && (cur == nil || cur == "") { // пусто – ""
			xdata = setKV(xdata, p, x)
		}
	}
	return xdata
}

// extEmptyRefData – тип «ДокументСсылка.Тест» → данные пустой ссылки «Документ.Тест.ПустаяСсылка» ("" – не ссылка).
func extEmptyRefData(t string) string {
	head, name, ok := strings.Cut(t, ".")
	if !ok || name == "" || strings.Contains(name, ".") {
		return ""
	}
	for kind, ref := range base.KindRef.All() {
		if ref == py.Lower(head) {
			if ru, ok := impRU.Get(kind); ok {
				return ru + "." + name + ".ПустаяСсылка"
			}
		}
	}
	return ""
}
