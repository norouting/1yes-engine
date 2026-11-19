// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Остатки регистра накопления по переданной основной таблице
// (ext_base_rows.go, extBaseSlice).
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// Остаток на дату – записи до неё (будущая не входит), расход вычитается, отбор виртуальной таблицы применяется.
func TestExtBaseBalances(t *testing.T) {
	const module = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    Запрос = Новый Запрос;
    Запрос.Текст = "ВЫБРАТЬ О.Склад КАК Склад, О.КоличествоОстаток КАК Остаток
    |ИЗ РегистрНакопления.Остатки.Остатки(ДАТАВРЕМЯ(2024, 2, 1), Склад <> ""Исключён"") КАК О";
    Т = Запрос.Выполнить().Выгрузить();
    Движения.Остатки.Записывать = Истина;
    Для Каждого С Из Т Цикл
        З = Движения.Остатки.Добавить();
        З.Склад = С.Склад + "=" + Строка(С.Остаток);
        З.Количество = С.Остаток;
    КонецЦикла;
    Движения.Записать();
КонецПроцедуры
`
	args := extArgsModule(t, module)
	for i, kv := range args {
		if kv.K == "catalog" {
			args[i].V = canon.O("objects", canon.O("AccumulationRegister.остатки", "Остатки"))
		}
	}
	row := func(date, kind, store string, n int64) any {
		return rt.NewDict("Период", date, "ВидДвижения", kind, "Активность", true, "Склад", store, "Ключ", "",
			"Номенклатура", rt.NewDict("ref", "id-1", "type", "Справочник.Номенклатура"), "Количество", n)
	}
	data := extBaseData("Товар")
	data.Set("tables", rt.NewDict("РегистрНакопления.Остатки", []any{row("15.01.2024", "Приход", "С1", 10),
		row("20.01.2024", "Расход", "С1", 3), row("01.03.2024", "Приход", "С1", 5), row("10.01.2024", "Приход", "Исключён", 7)}))
	got, _ := extBaseRun(args, data)
	if !strings.Contains(got, "«С1=7»") || strings.Contains(got, "Исключён") {
		t.Fatalf("остаток на дату: %s", got)
	}
	off, _ := extBaseRunMode(args, data, false)
	if strings.Contains(off, "«С1=7»") {
		t.Fatalf("Ext=false прочитал остатки: %s", off)
	}
	data.Set("tables", rt.NewDict())
	_, asked := extBaseRun(args, data)
	if !strings.Contains(asked, "РегистрНакопления.Остатки") {
		t.Fatalf("не запрошена основная таблица: %s", asked)
	}
}
