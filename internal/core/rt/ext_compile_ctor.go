// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

// NoCtor – текст платформы (CheckConfig 1С 8.3.27 с /Lru, пробы cprobe42–44, 01.11): «Новый» с числом аргументов, под
// которое у типа нет конструктора.
const NoCtor = "Конструктор не найден"

// extCtorErr – нет ли у «Новый» типа key конструктора на n позиций аргументов (пустая – тоже: «Новый Цвет(, , )» –
// три, «Новый Запрос(, )» – не найден) там, где компилируется процедура (server, thin). Тип, у которого конструкторы на
// сервере и в клиенте одни (так у всех, что есть на обеих сторонах), судим и там, где место процедуры не знаем (форма
// без директивы, общий модуль без флагов); тип одной стороны – только на ней.
func extCtorErr(key string, n int, server, thin bool) bool {
	s, ok := extCtorTable[key]
	if !ok {
		return false
	}
	if s[0].ok && s[1].ok && s[0] == s[1] {
		return !s[0].allows(n)
	}
	for i, on := range [2]bool{server, thin} {
		if a := s[i]; on && a.ok && !a.allows(n) {
			return true
		}
	}
	return false
}
