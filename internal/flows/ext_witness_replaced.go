// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import "github.com/1yes-pro/engine/internal/core/bsl"

// Правка присвоила под условием не тому: «Объект.Периодический = Ложь» → «Объект.Значение = Ложь». Перебор порта
// такие изменения («иное») пропускает – значений, при которых решение изменилось бы, у них нет: присваивание другое
// при любых данных. Но ветка, в которой оно стоит, зависит от данных (поле, которое изменил пользователь, реквизит
// записанного объекта), а при неизвестном условии исполнитель проходит все ветки и сливает их – разница до и после
// правки теряется, отчёт «без изменений» (бенч мутантов 17:014, 17:033). Здесь такое изменение для «сценария формы при
// X» – как оператор, добавленный под тем же условием: перебор найдёт значения, при которых путь к нему открыт. Так же
// – метод не у тех данных («Объект.Условия.Очистить()» → «Объект.Наименование.Очистить()», бенч мутантов 18:049). Вызов
// процедуры или метода по простому имени – нет: замена равносильным вызовом другого общего модуля
// (ОбщегоНазначенияКлиентСервер → ОбщегоНазначения) – частый рефакторинг, а прогон при X показывал разницу их кода, не
// правки (шум Клиент1 17362, 05.11).

// extReplaced – присваивания под условием, которые правка (textA → textB) направила в другое место, и вызовы метода у
// других данных – изменения «оператор» на стороне после правки с тем же путём.
func extReplaced(textA, textB string) []wProcChange {
	var out []wProcChange
	for _, c := range wChanges(textA, textB, true) {
		ch := c.ch
		_, setA := ch.a.(*bsl.Set)
		_, setB := ch.b.(*bsl.Set)
		if ch.kind != "иное" || len(ch.path) == 0 || !(setA && setB || extDataCall(ch.a) && extDataCall(ch.b)) {
			continue
		}
		out = append(out, wProcChange{c.name, c.proc, &wChange{kind: "оператор", b: ch.b, path: ch.path,
			loops: ch.loops, lineB: ch.lineB, gates: ch.gates}})
	}
	return out
}

// extDataCall – оператор – вызов метода у данных: «Путь.Имя.Метод(...)», получатель – не простое имя (общий модуль,
// переменная, ЭтотОбъект).
func extDataCall(s any) bool {
	c, ok := s.(*bsl.Call)
	if !ok {
		return false
	}
	f, ok := c.X.(*bsl.F)
	if !ok {
		return false
	}
	m, ok := f.Fn.(*bsl.M)
	if !ok {
		return false
	}
	_, bare := m.X.(*bsl.N)
	return !bare
}
