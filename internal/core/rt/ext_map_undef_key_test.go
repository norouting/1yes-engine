// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Неопределено – ключ соответствия (ext_map_undef_key.go).
package rt_test

import (
	"strings"
	"testing"
)

// Как ЗакупкиСервер.ПарыОперацийРаздельнойЗакупки ERP 2.6.1: пустые элементы «Новый Массив(N)» – ключи соответствия.
func TestExtMapUndefKey(t *testing.T) {
	const module = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    Ключи = Новый Массив(1);
    Ключи.Вставить(0, "а");
    М = Новый Соответствие;
    Для Сч = 0 По 1 Цикл
        М.Вставить(Ключи[Сч], Сч + 1);
    КонецЦикла;
    М[Неопределено] = М[Неопределено] + 1;
    Н = Новый Соответствие;
    Н.Вставить(Неопределено, 1);
    Н.Удалить(Неопределено);
    Движения.Остатки.Записывать = Истина;
    З = Движения.Остатки.Добавить();
    З.Склад = Строка(М.Получить("б") = Неопределено) + "/" + Строка(М.Получить("а")) + "/" + Строка(М[Неопределено])
        + "/" + Строка(М.Количество()) + "/" + Строка(Н.Количество());
    З.Количество = 1;
    Движения.Записать();
КонецПроцедуры
`
	args := extArgsModule(t, module)
	got, _ := extBaseRun(args, extBaseData("Товар"))
	if !strings.Contains(got, `"Склад":"«Да/1/3/2/0»"`) {
		t.Errorf("Неопределено – ключ соответствия: %s", got)
	}
	legacy, _ := extBaseRunMode(args, extBaseData("Товар"), false)
	if strings.Contains(legacy, `"Склад":"«Да/1/3/2/0»"`) {
		t.Errorf("режим без Ext: %s", legacy)
	}
}
