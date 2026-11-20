// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext) Десятичные суммы на данных базы: остатки регистра, СУММА запроса, Итог таблицы
// (ext_movement_decimal.go, extDecAdd).
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// Остаток из трёх записей ERP (резервы по сомнительным долгам) у 1С – ровно 69099.93, у float – 69099.93000000001.
func TestExtMovementDecimalSums(t *testing.T) {
	const module = `
Процедура Добавить(Метка, Значение)
    З = Движения.Остатки.Добавить();
    З.Склад = Метка;
    З.Количество = Значение;
КонецПроцедуры

Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    Движения.Остатки.Записывать = Истина;
    Запрос = Новый Запрос("ВЫБРАТЬ О.КоличествоОстаток КАК Значение ИЗ РегистрНакопления.Остатки.Остатки(&Гр, ) КАК О");
    Запрос.УстановитьПараметр("Гр", ДАТА(2025, 1, 1));
    Добавить("ОСТ", Запрос.Выполнить().Выгрузить()[0].Значение);
    Запрос = Новый Запрос("ВЫБРАТЬ СУММА(О.Количество) КАК Значение ИЗ РегистрНакопления.Остатки КАК О");
    Добавить("СУМ", Запрос.Выполнить().Выгрузить()[0].Значение);
    Запрос = Новый Запрос("ВЫБРАТЬ О.Количество КАК Количество ИЗ РегистрНакопления.Остатки КАК О");
    Добавить("ИТ", Запрос.Выполнить().Выгрузить().Итог("Количество"));
    Движения.Записать();
КонецПроцедуры
`
	args := extArgsModule(t, module)
	for i, kv := range args {
		if kv.K == "catalog" {
			args[i].V = canon.O("objects", canon.O("AccumulationRegister.остатки", "Остатки"))
		}
	}
	row := func(date string, n float64) any {
		return rt.NewDict("Период", date, "ВидДвижения", "Приход", "Активность", true, "Склад", "С1", "Ключ", "",
			"Номенклатура", rt.NewDict("ref", "id-1", "type", "Справочник.Номенклатура"), "Количество", n)
	}
	data := extBaseData("Товар")
	data.Set("tables", rt.NewDict("РегистрНакопления.Остатки", []any{row("30.11.2023", 43392.23),
		row("31.12.2023", 14262.39), row("31.01.2024", 11445.31)}))
	got, _ := extBaseRun(args, data)
	for _, label := range []string{"ОСТ", "СУМ", "ИТ"} {
		// запись Добавить() – со всеми полями регистра (Ключ – пустой), как у платформы
		if !strings.Contains(got, `"Склад":"«`+label+`»","Ключ":"«»","Количество":"69099.93"`) {
			t.Fatalf("%s – не 69099.93: %s", label, got)
		}
	}
	if strings.Contains(got, "69099.9300") {
		t.Fatalf("двоичная погрешность в сумме: %s", got)
	}
}
