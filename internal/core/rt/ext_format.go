// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

// Формат(Значение, "ЧГ=0") с известным числом или булевым – строкой, как у платформы (base.Format: числа и булево,
// ключи формата чисел, локаль ru; прочее – неизвестно), и вне режима движений (calls.go). У порта вне него результат
// Формат неизвестен: поле сообщения о строке табличной части «"Строки[" + Формат(Строка.НомерСтроки - 1, "ЧГ=0") +
// "].Имя"» – неизвестно до и после правки, и правка номера («- 1» → «- 2») не видна даже на прогоне со строками (бенч
// мутантов 06.11, набор 23:028).
