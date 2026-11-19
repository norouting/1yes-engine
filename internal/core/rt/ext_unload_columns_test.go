// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) ТабличнаяЧасть.ВыгрузитьКолонки (calls.go, VtMethod).
package rt_test

import (
	"strings"
	"testing"
)

// Как ПередЗаписью таможенной декларации на импорт ERP: табличная часть собирается заново в пустую таблицу с её
// колонками и загружается обратно – строки остаются известными.
func TestExtUnloadColumns(t *testing.T) {
	const module = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    Итог = Товары.ВыгрузитьКолонки();
    Пустая = Итог.Количество();
    Для Каждого С Из Товары Цикл
        ЗаполнитьЗначенияСвойств(Итог.Добавить(), С);
    КонецЦикла;
    Итог[1].Количество = 7;
    Товары.Загрузить(Итог);
    Одна = Товары.ВыгрузитьКолонки("Количество").Колонки.Количество();
    Движения.Остатки.Записывать = Истина;
    З = Движения.Остатки.Добавить();
    З.Склад = Строка(Пустая) + "/" + Строка(Товары.Количество()) + "/" + Строка(Товары[1].Количество) + "/"
        + Строка(Одна);
    З.Количество = 1;
    Движения.Записать();
КонецПроцедуры
`
	args := extArgsModule(t, module)
	got, _ := extBaseRun(args, extBaseData("Товар"))
	if !strings.Contains(got, `"Склад":"«0/2/7/1»"`) {
		t.Errorf("ВыгрузитьКолонки табличной части: %s", got)
	}
	legacy, _ := extBaseRunMode(args, extBaseData("Товар"), false)
	if strings.Contains(legacy, `"Склад":"«0/2/7/1»"`) {
		t.Errorf("режим без Ext: %s", legacy)
	}
}
