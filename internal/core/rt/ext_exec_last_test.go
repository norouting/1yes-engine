// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Выполнить() пакета с УНИЧТОЖИТЬ в конце (ext_exec_last.go).
package rt_test

import (
	"strings"
	"testing"
)

// Как КлючиАналитикиУчетаПартий.ТекстЗапросаВтТаблицаАналитикУчетаПартий ERP 2.6: результат Выполнить() – последний
// ВЫБРАТЬ, а не УНИЧТОЖИТЬ после него.
func TestExtExecLast(t *testing.T) {
	const module = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    Запрос = Новый Запрос;
    Запрос.МенеджерВременныхТаблиц = Новый МенеджерВременныхТаблиц;
    Запрос.Текст = "ВЫБРАТЬ 1 КАК Н ПОМЕСТИТЬ ВТ
    |;
    |ВЫБРАТЬ ВТ.Н + 1 КАК Н ИЗ ВТ КАК ВТ
    |;
    |УНИЧТОЖИТЬ ВТ";
    Т = Запрос.Выполнить().Выгрузить();
    Н = 0;
    Для Каждого С Из Т Цикл
        Н = С.Н;
    КонецЦикла;
    Движения.Остатки.Записывать = Истина;
    З = Движения.Остатки.Добавить();
    З.Склад = Строка(Т.Количество()) + "/" + Строка(Н);
    З.Количество = 1;
    Движения.Записать();
КонецПроцедуры
`
	args := extArgsModule(t, module)
	got, _ := extBaseRun(args, extBaseData("Товар"))
	if !strings.Contains(got, `"Склад":"«1/2»"`) {
		t.Errorf("результат Выполнить() – последний ВЫБРАТЬ: %s", got)
	}
	legacy, _ := extBaseRunMode(args, extBaseData("Товар"), false)
	if !strings.Contains(legacy, `"Склад":"«0/0»"`) {
		t.Errorf("режим без Ext – результат УНИЧТОЖИТЬ: %s", legacy)
	}
}
