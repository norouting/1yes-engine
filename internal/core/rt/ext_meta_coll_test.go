// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Коллекции метаданных без примера мастера (ext_meta_coll.go).
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
)

const extMetaCollModule = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    М = Метаданные.НайтиПоТипу(ТипЗнч(Ссылка));
    ТЧ = Метаданные.Документы.Тест.ТабличныеЧасти.Найти("товары");
    Имена = Новый Массив;
    Для Каждого Р Из ТЧ.Реквизиты Цикл
        Имена.Добавить(Р.Имя);
    КонецЦикла;
    Движения.Остатки.Записывать = Истина;
    З = Движения.Остатки.Добавить();
    З.Склад = Строка(Метаданные.Документы.Содержит(М)) + "/" + Строка(Метаданные.Справочники.Содержит(М)) + "/"
        + Строка(Метаданные.Справочники.Содержит(Метаданные.Справочники.Номенклатура)) + "/"
        + Строка(Метаданные.Документы.Содержит(Метаданные.Справочники.Номенклатура.Реквизиты.Тип));
    З.Ключ = СтрСоединить(Имена, ",") + "/" + Строка(М.ТабличныеЧасти.Найти("Нет") = Неопределено) + "/"
        + Строка(Метаданные.РегистрыНакопления.Остатки.Измерения.Найти("склад") <> Неопределено);
    З.Количество = 1;
    Движения.Записать();
КонецПроцедуры
`

// Документ при проведении проверяет свой вид по коллекции Метаданные.Документы и берёт табличную часть и её реквизиты
// из своих метаданных (как ERP: РасчетСебестоимостиПроведениеДокументов, СкладыСервер.ПолучитьТЧОбъектаМетаданных);
// у другого объекта – коллекции по его метаданным.
func TestExtMetaColl(t *testing.T) {
	args := extArgsModule(t, extMetaCollModule)
	var doc any
	for _, kv := range args {
		if kv.K == "meta" {
			doc, _ = kv.V.(canon.Obj).Get("object")
		}
	}
	for i, kv := range args {
		switch kv.K {
		case "catalog":
			cat := kv.V.(canon.Obj)
			for j := range cat {
				if cat[j].K == "objects" {
					cat[j].V = append(cat[j].V.(canon.Obj), canon.KV{K: "Document.тест", V: "Тест"},
						canon.KV{K: "Catalog.номенклатура", V: "Номенклатура"})
				}
			}
		case "asked":
			asked := kv.V.(canon.Obj)
			for j := range asked {
				if asked[j].K == "meta_of" {
					l := append([]any{}, asked[j].V.([]any)...)
					asked[j].V = append(l, []any{"Document", "Тест", canon.O("object", doc)})
				}
			}
			args[i].V = asked
		}
	}
	got, _ := extBaseRun(args, extBaseData("Товар"))
	if !strings.Contains(got, `"Склад":"«Да/Нет/Да/Нет»"`) {
		t.Errorf("Метаданные.<Вид>.Содержит – не по каталогу: %s", got)
	}
	if !strings.Contains(got, `"Ключ":"«Номенклатура,Количество,Отменено/Да/Да»"`) {
		t.Errorf("ТабличныеЧасти.Найти, Реквизиты табличной части, Измерения.Найти – не по метаданным: %s", got)
	}
}

// При построении запроса код читает режим регистра. Только подчинённый регистратору имеет Активность и Регистратор.
func TestExtMetaRegisterWriteMode(t *testing.T) {
	const module = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    М = Метаданные.РегистрыСведений["Ключи"];
    Режимы = Метаданные.СвойстваОбъектов.РежимЗаписиРегистра;
    Движения.Остатки.Записывать = Истина;
    З = Движения.Остатки.Добавить();
    Если М.РежимЗаписи = Режимы.Независимый Тогда
        З.Ключ = "Независимый";
    ИначеЕсли М.WriteMode = Metadata.ObjectProperties.RegisterWriteMode.SubordinateToRecorder Тогда
        З.Ключ = "ПодчинениеРегистратору";
    КонецЕсли;
    З.Количество = 1;
    Движения.Записать();
КонецПроцедуры
`
	args := extArgsModule(t, module)
	independent, _ := extBaseRun(args, extBaseData("Товар"))
	if !strings.Contains(independent, `"Ключ":"«Независимый»"`) {
		t.Errorf("независимый регистр: %s", independent)
	}
	raw := strings.ReplaceAll(string(canon.Encode(args)), "Independent</WriteMode>", "RecorderSubordinate</WriteMode>")
	parsed, err := canon.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	subordinate, _ := extBaseRun(parsed.(canon.Obj), extBaseData("Товар"))
	if !strings.Contains(subordinate, `"Ключ":"«ПодчинениеРегистратору»"`) {
		t.Errorf("подчинённый регистратору: %s", subordinate)
	}
	// Без Ext оба операнда первого сравнения неизвестны. Сохраняем прежний результат.
	legacy, _ := extBaseRunMode(parsed.(canon.Obj), extBaseData("Товар"), false)
	if !strings.Contains(legacy, `"Ключ":"«Независимый»"`) {
		t.Errorf("режим без Ext: %s", legacy)
	}
}

// Вид регистра накопления – по метаданным, и у набора движений (Метаданные() набора), и по коллекции: по нему ERP
// решает, есть ли у записей ВидДвижения.
func TestExtMetaAccumRegisterKind(t *testing.T) {
	const module = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    Виды = Метаданные.СвойстваОбъектов.ВидРегистраНакопления;
    Движения.Остатки.Записывать = Истина;
    З = Движения.Остатки.Добавить();
    Если Движения.Остатки.Метаданные().ВидРегистра = Виды.Остатки Тогда
        З.Ключ = "Остатки";
    ИначеЕсли Metadata.AccumulationRegisters.Остатки.RegisterType = Metadata.ObjectProperties.AccumulationRegisterType.Turnovers Тогда
        З.Ключ = "Обороты";
    КонецЕсли;
    З.Количество = 1;
    Движения.Записать();
КонецПроцедуры
`
	args := extArgsModule(t, module)
	balance, _ := extBaseRun(args, extBaseData("Товар"))
	if !strings.Contains(balance, `"Ключ":"«Остатки»"`) {
		t.Errorf("регистр остатков: %s", balance)
	}
	raw := strings.ReplaceAll(string(canon.Encode(args)), "<Name>Остатки</Name></Properties>",
		"<Name>Остатки</Name><RegisterType>Turnovers</RegisterType></Properties>")
	parsed, err := canon.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	turnovers, _ := extBaseRun(parsed.(canon.Obj), extBaseData("Товар"))
	if !strings.Contains(turnovers, `"Ключ":"«Обороты»"`) {
		t.Errorf("оборотный регистр: %s", turnovers)
	}
	legacy, _ := extBaseRunMode(parsed.(canon.Obj), extBaseData("Товар"), false)
	if strings.Contains(legacy, `"Ключ":"«Обороты»"`) {
		t.Errorf("без Ext вид регистра известен: %s", legacy)
	}
}
