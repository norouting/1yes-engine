// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Номер и имя значения перечисления без примера мастера.
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// Как ОбщегоНазначения.ИмяЗначенияПеречисления: механизм себестоимости ERP 2.6 пишет вид операции в текст запроса
// «ЗНАЧЕНИЕ(Перечисление.ОперацииУчетаСебестоимости.<имя>)».
const extEnumIndexModule = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    Значение = Перечисления.Виды.Второе;
    ОМ = Значение.Метаданные();
    Индекс = Перечисления[ОМ.Имя].Индекс(Значение);
    Движения.Остатки.Записывать = Истина;
    З = Движения.Остатки.Добавить();
    З.Склад = ОМ.Имя + "/" + Строка(Индекс) + "/" + ОМ.ЗначенияПеречисления[Индекс].Имя;
    З.Количество = 1;
    Движения.Записать();
КонецПроцедуры
`

func TestExtEnumIndex(t *testing.T) {
	args := extArgsModule(t, extEnumIndexModule)
	for i, kv := range args {
		if kv.K == "catalog" {
			args[i].V = canon.O("objects", canon.O("AccumulationRegister.остатки", "Остатки", "Enum.виды", "Виды"))
		}
	}
	run := func(ext bool) string {
		saved := base.Ext
		base.Ext = ext
		defer func() { base.Ext = saved }()
		a := startRunArgs(rt.NewShared(), args)
		a.Movements.Own = true
		a.Movements.Assume = rt.NewDict()
		a.EnumValues = func(name string) [][2]string {
			if strings.EqualFold(name, "Виды") { // имя – как в коде или в нижнем регистре
				return [][2]string{{"Первое", ""}, {"Второе", ""}}
			}
			return nil
		}
		return string(canon.Encode(startRunPlain(formcode.Run(a), base.NewDumper(nil))))
	}
	if got := run(true); !strings.Contains(got, `"Склад":"«Виды/1/Второе»"`) {
		t.Errorf("номер и имя значения перечисления: %.2000s", got)
	}
	if got := run(false); strings.Contains(got, `"Склад":"«Виды/1/Второе»"`) {
		t.Errorf("режим без Ext: %.2000s", got)
	}
}
