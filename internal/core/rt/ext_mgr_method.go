// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Метод менеджера, которого нет: «Справочники.Имя.Метод(...)» (любой менеджер, объект – именем в коде), когда у
// менеджера этого вида нет такого метода платформы (extObjSpecs {"manager", вид}), а в модуле менеджера объекта (текст
// известен, с расширениями) нет такой экспортной процедуры, – исключение платформы «Метод объекта не обнаружен
// (Метод)» после вычисления аргументов, путь обрывается. Модуль компилируется (позднее связывание): так ломается вызов
// после переименования, удаления или снятия «Экспорт» у процедуры модуля менеджера, и вызов выдуманного метода.
// Менеджер из переменной или вычисленный (Справочники[Имя], МенеджерОбъектаПоПолномуИмени) – без проверки: какой
// объект там у 1С, исполнитель может не знать. Модуля менеджера не прочитали – только методы платформы не судим.
// Внутри Попытка – ничего.

// extMgrWords – слово коллекции менеджеров (справочники, catalogs) → вид метаданных (Catalog).
var extMgrWords = sync.OnceValue(func() map[string]string {
	out := map[string]string{}
	for names := range base.Managers.All() {
		words := splitNames(names)
		if t, ok := base.MetaColl.Get(words[0]); ok {
			for _, w := range words {
				out[w] = t
			}
		}
	}
	return out
})

// MgrMethodKnown – метод key (нижний регистр) менеджера вида t (Catalog): метод платформы или экспортная процедура
// модуля менеджера m (nil – текста не знаем); ok=false – не судим (вид неизвестен или нужен модуль, а его нет).
func MgrMethodKnown(t, key string, m *base.ModuleCtx) (known, ok bool) {
	s, has := extObjSpecs[[2]string{"manager", t}]
	switch {
	case !has:
		return false, false
	case s.calls[key] || s.props[key]:
		return true, true
	case m == nil:
		return false, false
	}
	return m.Has(key, true), true
}

// extMgrStatic – вызов x – «Коллекция.Имя.Метод(...)»: объект менеджера – именем в коде.
func extMgrStatic(x *bsl.M) bool {
	m, ok := x.X.(*bsl.M)
	if !ok {
		return false
	}
	_, ok = m.X.(*bsl.N)
	return ok
}

// extNoMgrMethod – вызов x («Справочники.Имя.Метод(...)») у менеджера obj («справочникссылка.имя»): метода нет ни у
// платформы, ни в модуле менеджера объекта – аргументы a вычисляются, исключение. Объекта нет в каталоге или его
// метаданные правка ветки меняет (extStale) – без проверки: модуль менеджера ветки в прогоне, но объект новый.
func (e *Engine) extNoMgrMethod(obj *base.Sp, x *bsl.M, a []bsl.Expr, st *base.State) {
	if !e.extMissingOn(x.Key) || !extMgrStatic(x) || e.Catalog == nil || e.Catalog.Objects == nil {
		return
	}
	pref, low, _ := strings.Cut(obj.Name, ".")
	t, ok := extMgrTypes()[pref]
	if !ok || !e.Catalog.Objects.Has(t+"."+low) || e.extStale(t, low) {
		return
	}
	m := e.ManagerCtx(obj.Name)
	if known, ok := MgrMethodKnown(t, x.Key, m); ok && !known {
		e.Args(a, st) // аргументы 1С вычисляет до вызова
		e.extRaise(NoMethod + " (" + x.Name + ")")
	} else if m != nil {
		e.extForeignArity(m, x.Key, a, st) // число аргументов процедуры модуля менеджера – ext_arity_foreign.go
	}
}

// MgrCalls – вызовы «Коллекция.Имя.Метод(...)» в процедурах модуля (слово коллекции – не параметр и не переменная
// процедуры или модуля, строка – не внутри #Если), у которых has(вид, имя объекта, метод) – ложь (Name –
// «Коллекция.Имя.Метод» как в коде); для сверки на корпусах (conform/ext_mgr_scan_test.go) и проверки правки
// (cmd/engine/check_calls.go): extNoMgrMethod ловит их на пути.
func MgrCalls(ctx *base.ModuleCtx, has func(t, name, key string) bool) []UndefCall {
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
			if !ok || cond[line] {
				return
			}
			m, ok := f.Fn.(*bsl.M)
			if !ok || !extMgrStatic(m) {
				return
			}
			o := m.X.(*bsl.M)
			n := o.X.(*bsl.N)
			t, ok := extMgrWords()[n.Key]
			if ok && !local[n.Key] && !ctx.Vars.Has(n.Key) && !has(t, o.Name, m.Key) {
				out = append(out, UndefCall{Name: n.Name + "." + o.Name + "." + m.Name, Proc: p.Name, Line: line})
			}
		})
	}
	return out
}
