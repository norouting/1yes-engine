// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import "github.com/1yes-pro/engine/internal/core/bsl"

// Изменённое условие ветки, тело которой действует только под своим условием: «Если ВыбранноеЗначение = Вид.Обычный
// Тогда Если Объект.Строки.Количество() > 0 Тогда <вопрос, очистка строк> КонецЕсли; КонецЕсли;». Перебор находит
// значение, при котором правка решает иначе («при ВыбранноеЗначение = Вид.Обычный»), но у нового объекта строк нет –
// ветка, в которую входит одна сторона, ничего не делает, и разницы нет (бенч мутантов 06.11, набор 25:004). Здесь у
// изменения условия ветки, тело которой – только операторы «Если», условие первого из них, если у него одна ветка без
// «Иначе», – условие пути «Условие = Истина» (wCond.ext, как ранние выходы): только допущениям «при X»; нет значений с
// ним – перебор без него. Ветки «ИначеЕсли» и «Иначе» вложенного – не так: одна из них и без условия действует, а
// первая может быть недостижима (её условие – реквизит формы, который ставит сама процедура).
//
// То же у тела – только циклов «Для Каждого Строка Из Таблица»: «Если ТекущиеДанные.Активный Тогда Для Каждого Строка
// Из ТаблицаПодписантов Цикл Строка.Активный = Ложь ...» – у только что открытой формы таблица пуста, и ветка ничего не
// делала (бенч мутантов 06.11, набор 28:010). Условие пути – «Таблица.Количество() > 0» первого цикла: строки таблицы
// формы и табличной части объекта перебор «при X» ставит данными (ext_witness_each.go).

// extBodyCond – изменениям условия got процедуры (b – после правки) – условие первого «Если» тела изменённой ветки
// или строки коллекции первого цикла.
func extBodyCond(b bsl.Block, got []*wChange) {
	for _, ch := range got {
		if ch.kind != "условие" || ch.lineB == 0 {
			continue
		}
		body, ok := extBranchAt(b, ch.lineB)
		if !ok {
			continue
		}
		var first *bsl.If
		var loop *bsl.Each
		for _, s := range body {
			x, isIf := s.(*bsl.If)
			y, isEach := s.(*bsl.Each)
			if _, isVar := s.(*bsl.Var); !isIf && !isEach && !isVar || isIf && loop != nil || isEach && first != nil {
				first, loop = nil, nil
				break
			}
			if first == nil && isIf {
				first = x
			}
			if loop == nil && isEach {
				loop = y
			}
		}
		if first != nil && len(first.Branches) == 1 && !first.HasElse { // у «ИначеЕсли», «Иначе» тело и так действует
			ch.path = wAppendCond(ch.path, wCond{first.Branches[0].Cond, true, true})
		}
		if loop != nil { // строки коллекции цикла
			n := &bsl.F{Fn: &bsl.M{X: loop.Coll, Key: "количество", Name: "Количество"}}
			ch.path = wAppendCond(ch.path, wCond{&bsl.Op{Sign: ">", A: n, B: &bsl.C{V: int64(0)}}, true, true})
		}
	}
}

// extBranchAt – тело ветки «Если» / «ИначеЕсли» со строкой условия line в блоке b и вложенных.
func extBranchAt(b bsl.Block, line int) (bsl.Block, bool) {
	for _, s := range b {
		if x, ok := s.(*bsl.If); ok {
			for _, br := range x.Branches {
				if br.At == line {
					return br.Body, true
				}
			}
		}
		for _, sub := range extSubBlocks(s) {
			if body, ok := extBranchAt(sub, line); ok {
				return body, true
			}
		}
	}
	return nil, false
}
