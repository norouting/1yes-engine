// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

// (только Go, base.Ext; список – conform/EXT.md)
package base

import "github.com/1yes-pro/engine/internal/py"

// Строка, в которой есть известный непустой текст, заполнена, даже если часть её неизвестна: СтрШаблон с текстом в
// шаблоне и параметром, которого ядро не знает (Формат числа или даты, ссылка «заполнено»), и СтрСоединить массива с
// такой строкой. У Python – неизвестно целиком, и «Если Не ПустаяСтрока(Текст) Тогда ПоказатьПредупреждение(...)»
// оставалось «да?» при заданных строках выборки (судья D6: T8 – предупреждение о повторной заявке).

// extTplFilled – в шаблоне СтрШаблон есть видимый текст вне подстановок.
func extTplFilled(tpl string) bool {
	return py.Strip(tplRe.Sub("", tpl, 0)) != ""
}

// extConcatFilled – массив СтрСоединить (все элементы известны поимённо) – строки, и хотя бы одна из них заполнена.
func extConcatFilled(d []Value) bool {
	filled := false
	for _, x := range d {
		switch y := x.(type) {
		case string:
			filled = filled || py.Strip(y) != ""
		case *Some:
			if y.Kind != "str" {
				return false
			}
			filled = true
		default:
			return false
		}
	}
	return filled
}
