// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Записанный набор, загрузку которого пропустило допущение
// (ext_mov_assumed.go).
package rt_test

import (
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// Как ERP 2.6 (ПроведениеДокументов): Записывать = Истина до расчёта, Загрузить – только при заполненной таблице. Таблица
// регистра в данных базы не передана – «пустая база»: набор записан пустым, но это допущение, а не факт.
func TestExtMovAssumedWritten(t *testing.T) {
	const module = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    Движения.Остатки.Записывать = Истина;
    Запрос = Новый Запрос;
    Запрос.Текст = "ВЫБРАТЬ К.Ключ КАК Склад, 1 КАК Количество ИЗ РегистрСведений.Ключи КАК К";
    Т = Запрос.Выполнить().Выгрузить();
    Если Т.Количество() > 0 Тогда
        Движения.Остатки.Загрузить(Т);
    КонецЕсли;
    Движения.Записать();
КонецПроцедуры
`
	args := extArgsModule(t, module)
	run := func(data *rt.Dict, ext bool) canon.Obj {
		saved := base.Ext
		base.Ext = ext
		defer func() { base.Ext = saved }()
		a := startRunArgs(rt.NewShared(), args)
		a.Movements.Own = true
		a.Movements.Assume = rt.NewDict()
		a.Movements.Base = rt.NewBaseData(data)
		res := startRunPlain(formcode.Run(a), base.NewDumper(nil)).(canon.Obj)
		mv, _ := res.Get("movements")
		for _, m := range mv.([]any) {
			o := m.(canon.Obj)
			if r, _ := o.Get("register"); r == "AccumulationRegister.Остатки" {
				return o
			}
		}
		t.Fatalf("нет набора Остатки: %s", canon.Encode(mv))
		return nil
	}
	get := func(o canon.Obj, k string) any { v, _ := o.Get(k); return v }

	empty := extBaseData("Товар")
	empty.Set("tables", rt.NewDict())
	o := run(empty, true)
	if get(o, "written") != true || get(o, "maybe") != true || get(o, "assumed") == nil {
		t.Fatalf("пустая база: %s", canon.Encode(o))
	}
	if rows, _ := get(o, "rows").([]any); len(rows) != 0 {
		t.Fatalf("строки: %s", canon.Encode(o))
	}
	if o := run(empty, false); get(o, "maybe") != false || get(o, "assumed") != nil {
		t.Fatalf("Ext=false: %s", canon.Encode(o))
	}
	if o := run(extBaseData("Товар"), true); get(o, "maybe") != false || get(o, "assumed") != nil {
		t.Fatalf("таблица передана: %s", canon.Encode(o))
	}
}
