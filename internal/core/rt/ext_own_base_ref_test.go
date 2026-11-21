// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Ссылка из данных базы на проводимый документ – его реквизиты из
// данных прогона (ext_base_rows.go, extOwnBaseRef).
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// как ERP ищет расчётные записи документов вида (РасчетСебестоимостиПовтИсп.ЕстьРасчетныеДвиженияДокумента):
// таблица регистра соединяется с таблицей документов по ссылке из записи
const extOwnBaseRefQuery = `Запрос.Текст = "ВЫБРАТЬ ЗНАЧЕНИЕ(ВидДвиженияНакопления.Приход) КАК ВидДвижения,
    |К.Номенклатура КАК Номенклатура, Д.Склад КАК Склад, К.Ключ КАК Ключ, 1 КАК Количество
    |ИЗ РегистрСведений.Ключи КАК К
    |ВНУТРЕННЕЕ СОЕДИНЕНИЕ Документ.Тест КАК Д ПО К.Документ = Д.Ссылка";`

func TestExtOwnBaseRef(t *testing.T) {
	args := extBaseArgs(t)
	start := strings.Index(extBasePosting, `Запрос.Текст = "ВЫБРАТЬ ЗНАЧЕНИЕ`)
	end := strings.Index(extBasePosting, `|ГДЕ Т.Ссылка = &Ссылка";`) + len(`|ГДЕ Т.Ссылка = &Ссылка";`)
	code := extBasePosting[:start] + extOwnBaseRefQuery + extBasePosting[end:]
	meta, _ := args.Get("meta")
	docXML, _ := meta.(canon.Obj).Get("object")
	for _, kv := range args {
		if kv.K != "asked" {
			continue
		}
		for j, item := range kv.V.(canon.Obj) {
			switch item.K {
			case "loader":
				kv.V.(canon.Obj)[j].V = []any{[]any{"object", "Document", "Тест", []any{[]any{"конфигурация", code}}}}
			case "meta_of":
				metas := append([]any{}, extBaseMetas...)
				keys := metas[2].([]any)
				xml, _ := keys[2].(canon.Obj).Get("object")
				xml = strings.Replace(xml.(string), "<ChildObjects>",
					"<ChildObjects>"+extBaseAttr("Dimension", "Документ", "cfg:DocumentRef.Тест"), 1)
				metas[2] = []any{keys[0], keys[1], canon.O("object", xml)}
				kv.V.(canon.Obj)[j].V = append(metas, []any{"Document", "Тест", canon.O("object", docXML)})
			}
		}
	}
	data := func(doc string) *rt.Dict {
		b := extBaseData("Товар")
		row := rt.NewDict("Номенклатура", rt.NewDict("ref", "id-1", "type", "Справочник.Номенклатура"), "Ключ", "К1",
			"Документ", rt.NewDict("ref", doc, "type", "Документ.Тест"))
		b.Set("tables", rt.NewDict("РегистрСведений.Ключи", []any{row}))
		return b
	}
	// запись регистра – о самом проводимом документе: Склад – из данных прогона
	if got, _ := extBaseRun(args, data("doc-1")); !strings.Contains(got, `"Склад":"«Основной»"`) {
		t.Errorf("проводимый документ из данных базы: %s", got)
	}
	// о другом документе – как раньше: объект базы, реквизиты по допущению пустые
	if got, _ := extBaseRun(args, data("doc-2")); strings.Contains(got, `"Склад":"«Основной»"`) {
		t.Errorf("другой документ: %s", got)
	}
	if got, _ := extBaseRunMode(args, data("doc-1"), false); strings.Contains(got, `"Склад":"«Основной»"`) {
		t.Errorf("Ext=false: %s", got)
	}
}
