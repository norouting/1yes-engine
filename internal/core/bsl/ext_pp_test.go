// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go; conform/EXT.md): какие процедуры между #Если проверка компиляции судит (Proc.InPP).
package bsl

import "testing"

// Обёртка, истинная и на сервере, и в тонком клиенте, – компилируется (черновик SDD D0 на ERP 2.6, 03.11: «#Если Не
// МобильныйАвтономныйСервер Тогда» – 13 ошибок CheckConfig; проба 112 – Не ВебКлиент, Не МобильныйАвтономныйСервер,
// Не (ВебКлиент Или МобильныйКлиент)); условия, ложные хоть в одном, и неизвестные – нет (Не ТонкийКлиент и Сервер И Не
// ВнешнееСоединение 1С на сервере компилирует, мы их не судим – осторожно; НЕ Сервер, ТонкийКлиент – не компилирует).
func TestModuleInPP(t *testing.T) {
	for _, c := range []struct {
		cond string
		skip bool
	}{
		{"Не МобильныйАвтономныйСервер", false},
		{"НЕ (ВебКлиент Или МобильныйКлиент)", false},
		{"Сервер Или ТолстыйКлиентОбычноеПриложение Или ВнешнееСоединение", false},
		{"Клиент Или Сервер", false},
		{"Не ТонкийКлиент", true},
		{"НЕ Сервер", true},
		{"Клиент", true},
		{"Сервер И Не ВнешнееСоединение", true},
		{"Не НеизвестныйСимвол", true},
		{"Не (МобильныйАвтономныйСервер", true},
	} {
		text := "#Если " + c.cond + " Тогда\nПроцедура П()\nКонецПроцедуры\n#КонецЕсли\n"
		if got := NewModule(text, "к", false).Procs[0].InPP; got != c.skip {
			t.Errorf("%s: InPP %v, ждали %v", c.cond, got, c.skip)
		}
	}
	nested := "#Если Не МобильныйАвтономныйСервер Тогда\n#Если Сервер Или ТолстыйКлиентОбычноеПриложение Или " +
		"ВнешнееСоединение Тогда\nПроцедура П()\nКонецПроцедуры\n#КонецЕсли\n#КонецЕсли\n"
	if NewModule(nested, "к", false).Procs[0].InPP {
		t.Error("вложенные обёртки: InPP")
	}
}
