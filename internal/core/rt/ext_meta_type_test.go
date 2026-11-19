// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Тип поля объекта метаданных (ext_meta_type.go).
package rt_test

import (
	"strings"
	"testing"
)

// Механизм себестоимости ERP делит поля регистра на числовые и прочие по типам из метаданных: ресурс, измерение,
// стандартный реквизит Период.
func TestExtMetaType(t *testing.T) {
	const module = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    М = Метаданные.РегистрыНакопления.Остатки;
    Т = М.Ресурсы.Найти("Количество").Тип;
    Н = М.Измерения.Найти("Номенклатура").Тип;
    П = М.СтандартныеРеквизиты["Период"].Тип;
    Движения.Остатки.Записывать = Истина;
    З = Движения.Остатки.Добавить();
    З.Склад = Строка(Т.Типы().Количество() = 1 И Т.Типы()[0] = Тип("Число")) + "/"
        + Строка(Н.СодержитТип(Тип("Число"))) + "/" + Строка(П.СодержитТип(Тип("Дата")));
    З.Количество = 1;
    Движения.Записать();
КонецПроцедуры
`
	args := extArgsModule(t, module)
	got, _ := extBaseRun(args, extBaseData("Товар"))
	if !strings.Contains(got, `"Склад":"«Да/Нет/Да»"`) {
		t.Errorf("типы полей регистра – не по метаданным: %s", got)
	}
	legacy, _ := extBaseRunMode(args, extBaseData("Товар"), false)
	if strings.Contains(legacy, `"Склад":"«Да/Нет/Да»"`) {
		t.Errorf("режим без Ext: %s", legacy)
	}
}
