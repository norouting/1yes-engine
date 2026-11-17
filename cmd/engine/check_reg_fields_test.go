// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
)

// Поля записи регистра, которого нет: набор записей и менеджер записи из метода менеджера (запись Добавить, перебор,
// «Н[i]», отбор – и ресурс в отборе), набор движений документа «Движения.Имя» (запись, переменная набора).
// Стандартные поля записи и отбора, ЗаписьИсторииДанных менеджера записи, метод – есть. Не судим: Движения присвоены, имя набора движений – два регистра
// или регистр бухгалтерии, набор присвоен дважды, регистра нет.
func TestModuleRegErrs(t *testing.T) {
	regs := map[string]map[string]string{ // вид.имя → поле → роль
		"InformationRegister.Курсы":     {"Валюта": "Dimension", "Курс": "Resource", "Источник": "Attribute"},
		"AccumulationRegister.Остатки":  {"Склад": "Dimension", "Количество": "Resource"},
		"InformationRegister.Двойной":   {"А": "Dimension"},
		"AccumulationRegister.Двойной":  {"Б": "Dimension"},
		"AccountingRegister.Бух":        {"Сумма": "Resource"},
		"InformationRegister.БезПолей":  nil,
		"AccumulationRegister.БезПолей": nil,
	}
	table := func(tag, name string) (string, bool) {
		_, ok := regs[tag+"."+name]
		return name, ok
	}
	metas := func(tag, name string) (*meta.Meta, *py.Dict[string, string]) {
		fs, ok := regs[tag+"."+name]
		if !ok || fs == nil {
			return nil, nil
		}
		md := &meta.Meta{Attrs: py.NewDict[string, *meta.Attr]()}
		for n, role := range fs {
			md.Attrs.Set(n, &meta.Attr{Role: role})
		}
		return md, nil
	}
	lines := []string{
		"Процедура А()",
		"\tН = РегистрыСведений.Курсы.СоздатьНаборЗаписей();",
		"\tЗ = Н.Добавить();",
		"\tЗ.Валюта = 1; З.Курс = 2; З.Источник = 3; З.Период = 4; З.Активность = Истина; З.номерстроки = 1;",
		"\tЗ.Кратность = З.Кратность + 1; // ошибка (одна на строку)",
		"\tДля Каждого С Из Н Цикл",
		"\t\tХ = С.Валюта + С.Сумма; // ошибка",
		"\tКонецЦикла;",
		"\tХ = Н[0].Нет; // ошибка",
		"\tН.Отбор.Валюта.Установить(1); Н.Отбор.Период.Установить(1); Н.Отбор.Сбросить();",
		"\tН.Отбор.Курс.Установить(1); // ошибка",
		"\tН.Отбор.Нет.Установить(1); // ошибка",
		"\tН.Записать();",
		"\tМ = РегистрыСведений.Курсы.СоздатьМенеджерЗаписи();",
		"\tМ.Валюта = 1; М.Прочитать(); Х = М.Регистратор; М.ЗаписьИсторииДанных.КомментарийВерсии = 1;",
		"\tЗ.ЗаписьИсторииДанных.КомментарийВерсии = 1; // ошибка (у записи набора нет)",
		"\tМ.Нет = 1; // ошибка",
		"КонецПроцедуры",
		"Процедура Б(Движения)",
		"\tДвижение = Движения.Остатки.Добавить();",
		"\tДвижение.Склад = 1; Движение.ВидДвижения = 2; Движение.Количество = 3;",
		"\tДвижение.Цена = 4; // ошибка",
		"\tДвижения.Остатки.Отбор.Регистратор.Установить(1);",
		"\tНаборОст = Движения.Остатки;",
		"\tДля Каждого Д Из НаборОст Цикл",
		"\t\tХ = Д.Нет; // ошибка",
		"\tКонецЦикла;",
		"\tЗ2 = Движения.Двойной.Добавить();",
		"\tЗ2.Нет = 1;",
		"\tЗ3 = Движения.Бух.Добавить();",
		"\tЗ3.Нет = 1;",
		"\tЗ4 = Движения.БезПолей.Добавить();",
		"\tЗ4.Нет = 1;",
		"КонецПроцедуры",
		"Процедура В()",
		"\tДвижения = Новый Структура;",
		"\tЗ = Движения.Остатки.Добавить();",
		"\tЗ.Нет = 1;",
		"\tН = РегистрыСведений.Курсы.СоздатьНаборЗаписей();",
		"\tЕсли Условие Тогда",
		"\t\tН = Другой;",
		"\tКонецЕсли;",
		"\tХ = Н[0].Нет;",
		"\tР = РегистрыСведений.Нет.СоздатьНаборЗаписей();",
		"\tХ = Р[0].Нет;",
		"КонецПроцедуры",
	}
	var got, want []int
	for i, ln := range lines {
		if strings.Contains(ln, "// ошибка") {
			want = append(want, i+1)
		}
	}
	errs := moduleObjErrs(strings.Join(lines, "\n"), qConf{table: table, metas: metas})
	for _, e := range errs {
		got = append(got, e.line)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("строки %v, нужно %v: %v", got, want, errs)
	}
	for _, m := range []string{
		"Поле объекта не обнаружено («З.Кратность»): у записи регистра сведений «Курсы» нет поля «Кратность»",
		"Поле объекта не обнаружено («Н[...].Нет»): у записи регистра сведений «Курсы» нет поля «Нет»",
		"Поле объекта не обнаружено («Н.Отбор.Курс»): «Курс» – ресурс регистра сведений «Курсы», в отборе набора записей его нет",
		"Поле объекта не обнаружено («Н.Отбор.Нет»): в отборе набора записей регистра сведений «Курсы» нет поля «Нет»",
		"Поле объекта не обнаружено («Движение.Цена»): у записи регистра накопления «Остатки» нет поля «Цена»",
	} {
		if !slices.ContainsFunc(errs, func(e qErr) bool { return e.text == m }) {
			t.Errorf("нет %q: %v", m, errs)
		}
	}
}

// without убирает поле регистра, которое убрала правка ветки, из метаданных (metas).
func TestQConfWithoutMetas(t *testing.T) {
	c := qConf{metas: func(tag, name string) (*meta.Meta, *py.Dict[string, string]) {
		md := &meta.Meta{Attrs: py.NewDict[string, *meta.Attr]()}
		md.Attrs.Set("Склад", &meta.Attr{Role: "Dimension"})
		md.Attrs.Set("Ячейка", &meta.Attr{Role: "Dimension"})
		return md, nil
	}}
	md, _ := c.without(map[string][]string{"AccumulationRegister.Остатки": {"ячейка"}}).metas("AccumulationRegister", "остатки")
	if _, ok := md.Attrs.Get("Ячейка"); ok || md.Attrs.Len() != 1 {
		t.Fatalf("поля: %v", md.Attrs.Keys())
	}
	if md, _ := c.metas("AccumulationRegister", "Остатки"); md.Attrs.Len() != 2 {
		t.Fatal("исходные метаданные изменились")
	}
}
