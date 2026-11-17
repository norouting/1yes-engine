// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import "github.com/1yes-pro/engine/internal/core/bsl"

// Правка в длинной цепочке веток по независимым условиям («Если Параметры.Свойство("Ипотека") ... ИначеЕсли
// Параметры.Свойство("ПолнаяСМатКапиталом") Тогда <правка>»): у пути к ней полтора десятка имён, вариантов значений
// больше wCases, и перебор берёт случайную выборку – а путь открыт лишь при одном значении каждого имени, выборка в него
// не попадает: ни одного случая, «при X» нет (бенч мутантов 63:038, ветка шестнадцатая по счёту). Здесь условие пути с
// одним именем сужает домен этого имени до значений, при которых условие такое, как требует путь: решений пути это не
// убирает (окружение с другим значением путь отбрасывает), а вариантов становится столько, что перебор снова полный.
// Так же – части условия: «Если Состояние = Создана И ЗначениеЗаполнено(Основание) И Основание.Вид = Встреча И ...
// И Направление = Исходящее Тогда ... ИначеЕсли Отдел = ОтделТМ Тогда ... Возврат;» – у пути одно условие на семь имён,
// и ни одно не сужалось: выборка в путь не попадала, убранный Возврат шёл «без изменений» (бенч мутантов 08.11, набор
// 76:017). Части «И» истинного условия, «ИЛИ» ложного и «НЕ» – с обратным значением – сужают домены по одной, как
// условия пути: окружение, где часть не такая, путь всё равно отбрасывает.

// extPruneDomains – домены doms имён keys, суженные условиями пути изменения ch с одним именем (ext – и условия ранних
// выходов, как у wDecideX); → число вариантов (больше wCases – столько и больше, 0 – путь не открыт ни при каком).
func extPruneDomains(ch *wChange, ext bool, keys []string, doms [][]any) int {
	pos := make(map[string]int, len(keys))
	for i, k := range keys {
		pos[k] = i
	}
	for _, pc := range ch.path {
		if pc.ext && !ext {
			continue
		}
		for _, c := range extPruneParts(pc.e, pc.want) {
			syms := &wSyms{expr: map[string]bsl.Expr{}}
			wScan(c.e, syms, wHints{}, true)
			if len(syms.keys) != 1 {
				continue
			}
			i, ok := pos[syms.keys[0]]
			if !ok {
				continue
			}
			one := map[string]int{syms.keys[0]: 0}
			var keep []any
			for _, v := range doms[i] {
				if t, ok := wEvTruth(c.e, wEnv{one, []any{v}}); ok && t == c.want {
					keep = append(keep, v)
				}
			}
			doms[i] = keep
		}
	}
	total := 1
	for _, d := range doms {
		if total <= wCases {
			total *= len(d)
		}
	}
	return total
}

// extPruneParts – условие e, которое на пути должно быть want, частями, каждая из которых тогда обязана иметь своё
// значение: «А И Б» = Истина – обе истинны, «А ИЛИ Б» = Ложь – обе ложны, «НЕ А» – А с обратным значением.
func extPruneParts(e bsl.Expr, want bool) []wCond {
	switch x := e.(type) {
	case *bsl.And:
		if want {
			return append(extPruneParts(x.A, true), extPruneParts(x.B, true)...)
		}
	case *bsl.Or:
		if !want {
			return append(extPruneParts(x.A, false), extPruneParts(x.B, false)...)
		}
	case *bsl.Not:
		return extPruneParts(x.X, !want)
	}
	return []wCond{{e: e, want: want}}
}
