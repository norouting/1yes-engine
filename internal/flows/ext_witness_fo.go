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
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Функциональная опция, которую сценарий не задал, у исполнителя включена (настройки базы заказчика неизвестны), и
// «при X» с «опция = Ложь» её не выключал: значение известно ядру, а допущение известного не перекрывает – ни вызов
// «ПолучитьФункциональнуюОпцию("Имя")» в условии, ни имя, которому модуль присваивает опцию («ИспользоватьГруппы =
// ПолучитьФункциональнуюОпцию("ИспользоватьГруппыПользователей")» при создании формы, «Если Не ИспользоватьГруппы
// Тогда ПоказатьПредупреждение(...); Возврат» в команде): ветка «опция выключена» не исполнялась ни в одном прогоне
// (бенч мутантов 14:007 – убранный Возврат после предупреждения). Здесь такое допущение – ещё и опция сценария (fo).

// extFoFuncs – функции значения опции без параметров.
var extFoFuncs = setOf("получитьфункциональнуюопцию", "getfunctionaloption",
	"получитьфункциональнуюопциюинтерфейса", "getinterfacefunctionaloption")

// extFoCall – имя опции вызова x: «ПолучитьФункциональнуюОпцию("Имя")» с одним аргументом-строкой.
func extFoCall(x bsl.Expr) (string, bool) {
	f, ok := x.(*bsl.F)
	if !ok || len(f.Args) != 1 {
		return "", false
	}
	n, ok := f.Fn.(*bsl.N)
	c, isC := f.Args[0].(*bsl.C)
	if !ok || !isC || !extFoFuncs[n.Key] {
		return "", false
	}
	s, ok := c.V.(string)
	return s, ok && s != "" && !strings.ContainsAny(s, "'\n")
}

// extModuleFos – имена (ключ), которым процедуры модуля m присваивают значение опции, → имя опции; имя, которому
// присваивают разные опции, – без опции.
func extModuleFos(m *bsl.Module) map[string]string {
	out := map[string]string{}
	var walk func(b bsl.Block)
	walk = func(b bsl.Block) {
		for _, s := range b {
			switch x := s.(type) {
			case *bsl.Set:
				n, ok := x.Target.(*bsl.N)
				fo, isFo := extFoCall(x.Value)
				if !ok || !isFo {
					break
				}
				if was, seen := out[n.Key]; seen && py.Lower(was) != py.Lower(fo) {
					fo = ""
				}
				out[n.Key] = fo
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
	return out
}

// extWitFo – опции сценария по допущениям vals «при X»: ключ – вызов опции («получитьфункциональнуюопцию('Имя')») или
// имя, которому модуль её присваивает (fos – extModuleFos), значение – булево.
func extWitFo(vals canon.Obj, fos map[string]string) canon.Obj {
	var out canon.Obj
	for _, kv := range vals {
		v, ok := kv.V.(bool)
		if !ok {
			continue
		}
		name := fos[kv.K]
		if fn, arg, ok := strings.Cut(kv.K, "('"); ok && extFoFuncs[fn] && strings.HasSuffix(arg, "')") {
			if s := strings.TrimSuffix(arg, "')"); s != "" && !strings.ContainsAny(s, "'(),") {
				name = s
			}
		}
		if name != "" {
			out = setKV(out, name, v)
		}
	}
	return out
}
