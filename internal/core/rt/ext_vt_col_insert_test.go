// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext) Колонки.Вставить(Индекс, Имя, Тип) таблицы значений (calls_coll.go).
package rt_test

import (
	"strings"
	"testing"
)

// Колонка, вставленная на место, – в коллекции колонок, как добавленная: цикл по колонкам её видит.
func TestExtVtColInsert(t *testing.T) {
	const module = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    Т = Новый ТаблицаЗначений;
    Т.Колонки.Добавить("А");
    Т.Колонки.Добавить("Б");
    Т.Колонки.Вставить(0, "Служебная", Новый ОписаниеТипов("Булево"));
    Т.Колонки.Вставить(2, "Середина");
    Имена = Новый Массив;
    Для Каждого Колонка Из Т.Колонки Цикл
        Имена.Добавить(Колонка.Имя);
    КонецЦикла;
    Движения.Остатки.Записывать = Истина;
    З = Движения.Остатки.Добавить();
    З.Ключ = СтрСоединить(Имена, ",");
    З.Количество = 1;
    Движения.Записать();
КонецПроцедуры
`
	args := extArgsModule(t, module)
	got, _ := extBaseRun(args, extBaseData("Товар"))
	if !strings.Contains(got, `"Ключ":"«Служебная,А,Середина,Б»"`) {
		t.Errorf("Колонки.Вставить: %s", got)
	}
	legacy, _ := extBaseRunMode(args, extBaseData("Товар"), false)
	if strings.Contains(legacy, "Служебная,А,Середина,Б") {
		t.Errorf("Ext=false – Вставить колонки известен: %s", legacy)
	}
}
