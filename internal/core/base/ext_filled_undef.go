// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

// (только Go, base.Ext; список – conform/EXT.md)
package base

// Заполненное значение неизвестного типа (допущение «при X = заполнено», данные сценария «заполнено») не равно
// Неопределено и Null: у 1С они не заполнены. У Python сравнение – неизвестно, и прогон «при ТекущиеДанные =
// заполнено» проходил «Если ТекущиеДанные = Неопределено Тогда Возврат» обеими ветвями – правка, которая обратила
// проверку текущей строки, была «без изменений».

// extFilledUndef – одно из a, b – заполненное значение неизвестного типа, другое – Неопределено или Null.
func extFilledUndef(a, b Value) bool {
	s, ok := a.(*Some)
	other := b
	if !ok {
		s, ok = b.(*Some)
		other = a
	}
	return ok && s.Kind == "any" && (other == nil || other == NULL)
}
