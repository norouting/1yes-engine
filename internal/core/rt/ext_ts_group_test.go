// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext) Свернуть у табличной части объекта: колонки вне списков очищаются, не удаляются (calls_vt.go,
// VtGroup).
package rt_test

import (
	"strings"
	"testing"
)

// Колонка вне списков – пустое значение типа (Количество – 0), НомерСтроки – по порядку; Ext=false – как у порта
// (колонки нет, значение неизвестно).
func TestExtTsGroup(t *testing.T) {
	const module = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    Товары.Свернуть("Номенклатура", "");
    Движения.Остатки.Записывать = Истина;
    Для Каждого С Из Товары Цикл
        З = Движения.Остатки.Добавить();
        З.Номенклатура = С.Номенклатура;
        З.Склад = Строка(С.Количество) + ":" + Строка(С.НомерСтроки) + ":" + Строка(С.Отменено);
        З.Количество = 1;
    КонецЦикла;
    Движения.Записать();
КонецПроцедуры
`
	args := extArgsModule(t, module)
	got, _ := extBaseRun(args, extBaseData("Товар"))
	for _, want := range []string{"«0:1:Нет»", "«0:2:Нет»"} {
		if !strings.Contains(got, want) {
			t.Fatalf("нет %s: %s", want, got)
		}
	}
	if off, _ := extBaseRunMode(args, extBaseData("Товар"), false); strings.Contains(off, "«0:1:Нет»") {
		t.Fatalf("Ext=false очистил колонку: %s", off)
	}
}
