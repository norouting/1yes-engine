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

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Реквизиты формы из параметров открытия копированием свойств: «Участник = Новый Структура("Клиент, Роль");
// ЗаполнитьЗначенияСвойств(Участник, Параметры); ЗаполнитьЗначенияСвойств(ЭтотОбъект, Участник,, "Телефон")» или
// «ЗаполнитьЗначенияСвойств(ЭтотОбъект, Параметры, "Клиент, Роль")» в ПриСозданииНаСервере. Сценарий открывает форму
// без параметров – ядро знает реквизит (копию Неопределено), допущение «при ЭтотОбъект.Роль = Заемщик» известного не
// перекрывает, и правка сравнения в процедуре настройки формы была «без изменений» (бенч мутантов 57:009). Здесь такие
// имена – в extParamSources (простое имя, «ЭтотОбъект.Имя», «ЭтаФорма.Имя»): значение «при X» – данными параметра
// формы. Копия всех параметров без списка свойств («ЗаполнитьЗначенияСвойств(ЭтотОбъект, Параметры)») – не здесь:
// имён она не называет.

// extFillParamSources – имена реквизитов формы, которые модуль m копирует из параметров формы
// ЗаполнитьЗначенияСвойств, – add(ключ имени, «Параметры.П»).
func extFillParamSources(m *bsl.Module, add func(name, p string)) {
	for _, p := range m.Procs {
		ast, err := p.AST()
		if err != nil {
			continue
		}
		keys := map[string][]string{} // структура → ключи конструктора
		from := map[string][]string{} // структура → свойства, скопированные из параметров формы
		var walk func(b bsl.Block)
		walk = func(b bsl.Block) {
			for _, s := range b {
				switch x := s.(type) {
				case *bsl.Set:
					if n, ok := x.Target.(*bsl.N); ok {
						delete(keys, n.Key)
						delete(from, n.Key)
						if nw, ok := x.Value.(*bsl.New); ok && (nw.Type == "структура" || nw.Type == "structure") &&
							len(nw.Args) > 0 {
							if c, ok := strConst(nw.Args[0]); ok {
								keys[n.Key] = extNameList(c)
							}
						}
					}
				case *bsl.Call:
					dst, src, names, skip, ok := extFillCall(x)
					if !ok {
						break
					}
					if n, isN := src.(*bsl.N); extIsForm(dst) && isN && !extIsParams(src) {
						names = extNamesIn(from[n.Key], names) // через структуру
					} else if extIsForm(dst) && !extIsParams(src) {
						break
					} else if !extIsForm(dst) {
						if n, isN := dst.(*bsl.N); isN && extIsParams(src) {
							if names == nil {
								names = keys[n.Key]
							}
							from[n.Key] = extNamesOut(names, skip)
						}
						break
					}
					for _, k := range extNamesOut(names, skip) {
						for _, pre := range []string{"", "этотобъект.", "thisobject.", "этаформа.", "thisform."} {
							add(pre+py.Lower(k), "Параметры."+k)
						}
					}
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
}

// extFillCall – оператор x – «ЗаполнитьЗначенияСвойств(Приемник, Источник[, Список[, Исключения]])» со списками
// константами: names – список (nil – не задан), skip – исключения.
func extFillCall(x *bsl.Call) (dst, src bsl.Expr, names, skip []string, ok bool) {
	f, isF := x.X.(*bsl.F)
	if !isF || len(f.Args) < 2 || len(f.Args) > 4 {
		return nil, nil, nil, nil, false
	}
	if n, isN := f.Fn.(*bsl.N); !isN || n.Key != "заполнитьзначениясвойств" && n.Key != "fillpropertyvalues" {
		return nil, nil, nil, nil, false
	}
	var lists [2][]string
	for i := 2; i < len(f.Args); i++ {
		if f.Args[i] == nil {
			continue
		}
		c, isC := strConst(f.Args[i])
		if !isC {
			return nil, nil, nil, nil, false
		}
		lists[i-2] = extNameList(c)
	}
	return f.Args[0], f.Args[1], lists[0], lists[1], true
}

// extNamesIn – имена got, которые есть в списке names (nil – все).
func extNamesIn(got, names []string) []string {
	if names == nil {
		return got
	}
	return slices.DeleteFunc(slices.Clone(got), func(k string) bool {
		return !slices.ContainsFunc(names, func(n string) bool { return py.Lower(n) == py.Lower(k) })
	})
}

// extNamesOut – имена got без исключений skip.
func extNamesOut(got, skip []string) []string {
	return slices.DeleteFunc(slices.Clone(got), func(k string) bool {
		return slices.ContainsFunc(skip, func(n string) bool { return py.Lower(n) == py.Lower(k) })
	})
}

// extNameList – имена списка свойств «А, Б» (регистр – как в коде); пустой – nil.
func extNameList(s string) []string {
	var out []string
	for _, k := range strings.Split(s, ",") {
		if k = py.Strip(k); k != "" {
			out = append(out, k)
		}
	}
	return out
}

// extIsParams – e – «Параметры» формы.
func extIsParams(e bsl.Expr) bool {
	n, ok := e.(*bsl.N)
	return ok && (n.Key == "параметры" || n.Key == "parameters")
}

// extIsForm – e – сама форма в её модуле: «ЭтотОбъект», «ЭтаФорма».
func extIsForm(e bsl.Expr) bool {
	n, ok := e.(*bsl.N)
	return ok && (n.Key == "этотобъект" || n.Key == "thisobject" || n.Key == "этаформа" || n.Key == "thisform")
}
