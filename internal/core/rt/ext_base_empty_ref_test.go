// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext) Пустая ссылка с типом в данных базы у поля составного типа (ext_base_rows.go, extBaseRef).
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// Договор составного типа: пустая ссылка договора – ссылка этого типа, не Неопределено; пусто без типа –
// Неопределено, как раньше.
func TestExtBaseEmptyRef(t *testing.T) {
	const module = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    Запрос = Новый Запрос("ВЫБРАТЬ Т.Договор КАК Договор, Т.Количество КАК Значение ИЗ Документ.Прием.ОС КАК Т");
    Движения.Остатки.Записывать = Истина;
    Для Каждого С Из Запрос.Выполнить().Выгрузить() Цикл
        З = Движения.Остатки.Добавить();
        З.Склад = Строка(С.Значение) + ":" + Строка(ТипЗнч(С.Договор) = Тип("СправочникСсылка.Договоры")) + ":" +
            Строка(С.Договор = Неопределено);
        З.Количество = С.Значение;
    КонецЦикла;
    Движения.Записать();
КонецПроцедуры
`
	args := extArgsModule(t, module)
	priem := []any{"Document", "Прием", canon.O("object", extBaseMetaHead+
		`<Document uuid="31"><Properties><Name>Прием</Name></Properties><ChildObjects>`+
		`<TabularSection uuid="32"><Properties><Name>ОС</Name></Properties><ChildObjects>`+
		`<Attribute uuid="33"><Properties><Name>Договор</Name><Type><v8:Type>cfg:CatalogRef.Договоры</v8:Type>`+
		`<v8:Type>cfg:CatalogRef.Номенклатура</v8:Type></Type></Properties></Attribute>`+
		extBaseAttr("Attribute", "Количество", "xs:decimal")+
		"</ChildObjects></TabularSection></ChildObjects></Document></MetaDataObject>")}
	for i, kv := range args {
		switch kv.K {
		case "catalog":
			args[i].V = canon.O("objects", canon.O("AccumulationRegister.остатки", "Остатки", "Document.прием", "Прием"))
		case "asked":
			for j, x := range kv.V.(canon.Obj) {
				if x.K == "meta_of" {
					kv.V.(canon.Obj)[j].V = append(append([]any{}, x.V.([]any)...), priem)
				}
			}
		}
	}
	row := func(doc string, contract any, q int64) any {
		return rt.NewDict("Ссылка", rt.NewDict("ref", doc, "type", "Документ.Прием"), "НомерСтроки", int64(1),
			"Договор", contract, "Количество", q)
	}
	data := extBaseData("Товар")
	data.Set("tables", rt.NewDict("Документ.Прием.ОС", []any{
		row("doc-2", rt.NewDict("type", "Справочник.Договоры", "empty", true), 4), row("doc-3", "", 6)}))
	got, _ := extBaseRun(args, data)
	for _, want := range []string{"«4:Да:Нет»", "«6:Нет:Да»"} {
		if !strings.Contains(got, want) {
			t.Fatalf("нет %s: %s", want, got)
		}
	}
}
