// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Чтение строк документа-основания при проведении.
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/rt"
)

func TestExtBaseLinkedRows(t *testing.T) {
	for _, tc := range []struct {
		name      string
		where     string
		rows      any
		want, ask bool
	}{
		{"ссылка", "Т.Ссылка = &Основание", linkedRows(), true, false},
		{"временный список", "Т.Ссылка В (ВЫБРАТЬ С.Ссылка ИЗ ВтСсылки КАК С)", linkedRows(), true, false},
		{"пара полей", "(Т.Количество, Т.Ссылка) В (ВЫБРАТЬ С.Количество, С.Ссылка ИЗ ВтСсылки КАК С)", linkedRows(), true, false},
		{"часть пуста", "Т.Ссылка = &Основание", []any{}, false, false},
		{"часть не передана", "Т.Ссылка = &Основание", nil, false, true},
		{"нет обязательного отбора", "Т.Ссылка = &Основание ИЛИ Т.Количество > 0", linkedRows(), false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := linkedArgs(t, tc.where)
			b := extBaseData("Товар")
			objs, _ := b.Get("objects")
			sale := rt.NewDict()
			if tc.rows != nil {
				sale.Set("Товары", tc.rows)
			}
			objs.(*rt.Dict).Set("Документ.Реализация", rt.NewDict("sale-1", sale, "sale-2", rt.NewDict("Товары", linkedRows())))
			got, asked := extBaseRun(args, b)
			if strings.Contains(got, `"Количество":"7"`) != tc.want ||
				strings.Contains(asked, `"Документ.Реализация":["sale-1"]`) != tc.ask {
				t.Fatalf("движения %s, запрос %s", got, asked)
			}
			if tc.want {
				off, _ := extBaseRunMode(args, b, false)
				if strings.Contains(off, `"Количество":"7"`) {
					t.Fatalf("Ext=false: %s", off)
				}
			}
		})
	}
}

func linkedRows() []any {
	return []any{rt.NewDict("Номенклатура", rt.NewDict("ref", "id-1", "type", "Справочник.Номенклатура"),
		"Количество", int64(7), "НомерСтроки", int64(1))}
}

func linkedArgs(t *testing.T, where string) canon.Obj {
	t.Helper()
	args := extBaseArgs(t)
	meta, _ := args.Get("meta")
	xml, _ := meta.(canon.Obj).Get("object")
	saleXML := strings.Replace(xml.(string), "<Name>Тест</Name>", "<Name>Реализация</Name>", 1)
	testXML := strings.Replace(xml.(string), "<ChildObjects>",
		"<ChildObjects>"+extBaseAttr("Attribute", "Основание", "cfg:DocumentRef.Реализация"), 1)
	code := strings.Replace(extBasePosting, `Запрос.УстановитьПараметр("Ссылка", Ссылка);`, `Запрос.УстановитьПараметр("Основание", Основание);`, 1)
	code = strings.Replace(code, `Запрос.Текст = "ВЫБРАТЬ ЗНАЧЕНИЕ`,
		`Запрос.Текст = "ВЫБРАТЬ &Основание КАК Ссылка, 7 КАК Количество ПОМЕСТИТЬ ВтСсылки; ВЫБРАТЬ ЗНАЧЕНИЕ`, 1)
	code = strings.Replace(code, "Документ.Тест.Товары", "Документ.Реализация.Товары", 1)
	code = strings.Replace(code, "Т.Ссылка = &Ссылка", where, 1)
	for i, kv := range args {
		switch kv.K {
		case "meta":
			args[i].V = canon.O("object", testXML)
		case "data":
			fields, _ := kv.V.(canon.Obj).Get("$dict")
			basis := canon.O("$dict", []any{[]any{"ref", "sale-1"}, []any{"type", "Документ.Реализация"}})
			args[i].V = canon.O("$dict", append(fields.([]any), []any{"Основание", basis}))
		case "asked":
			for j, item := range kv.V.(canon.Obj) {
				switch item.K {
				case "loader":
					kv.V.(canon.Obj)[j].V = []any{[]any{"object", "Document", "Тест", []any{[]any{"конфигурация", code}}}}
				case "meta_of":
					metas := append([]any{}, extBaseMetas...)
					kv.V.(canon.Obj)[j].V = append(metas, []any{"Document", "Реализация", canon.O("object", saleXML)})
				}
			}
		}
	}
	return args
}
