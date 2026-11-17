// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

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
