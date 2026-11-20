// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext) Табличная часть чужого объекта по переданной таблице (ext_base_rows.go, extBaseTsSrc).
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// Строки табличной части документа другого вида (ERP 2.6: АмортизацияОС2_4 читает ОС принятия к учёту) – из данных
// базы; таблицы нет – она в base_asked; Ext=false – как у порта (допущение «пустой базы»).
func TestExtBaseTs(t *testing.T) {
	const module = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    Запрос = Новый Запрос("ВЫБРАТЬ Т.Количество КАК Значение ИЗ Документ.Прием.ОС КАК Т");
    Итог = 0;
    Для Каждого С Из Запрос.Выполнить().Выгрузить() Цикл
        Итог = Итог + С.Значение;
    КонецЦикла;
    Движения.Остатки.Записывать = Истина;
    З = Движения.Остатки.Добавить();
    З.Склад = "ТЧ=" + Строка(Итог);
    З.Количество = Итог;
    Движения.Записать();
КонецПроцедуры
`
	args := extArgsModule(t, module)
	priem := []any{"Document", "Прием", canon.O("object", extBaseMetaHead+
		`<Document uuid="31"><Properties><Name>Прием</Name></Properties><ChildObjects>`+
		`<TabularSection uuid="32"><Properties><Name>ОС</Name></Properties><ChildObjects>`+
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
	row := func(doc string, n, q int64) any {
		return rt.NewDict("Ссылка", rt.NewDict("ref", doc, "type", "Документ.Прием"), "НомерСтроки", n, "Количество", q)
	}
	data := extBaseData("Товар")
	data.Set("tables", rt.NewDict("Документ.Прием.ОС", []any{row("doc-2", 1, 4), row("doc-3", 1, 6)}))
	got, _ := extBaseRun(args, data)
	if !strings.Contains(got, "«ТЧ=10»") {
		t.Fatalf("табличная часть из данных базы: %s", got)
	}
	if off, _ := extBaseRunMode(args, data, false); strings.Contains(off, "«ТЧ=10»") {
		t.Fatalf("Ext=false прочитал табличную часть: %s", off)
	}
	data.Set("tables", rt.NewDict())
	if _, asked := extBaseRun(args, data); !strings.Contains(asked, "Документ.Прием.ОС") {
		t.Fatalf("не запрошена табличная часть: %s", asked)
	}
}
