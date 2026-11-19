// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Свой документ через список ссылок временной таблицы.
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
)

func TestExtOwnSubquery(t *testing.T) {
	for _, tc := range []struct {
		name, list, where string
		known             bool
	}{
		{"own", "&Ссылка", "Т.Ссылка В (ВЫБРАТЬ С.Ссылка ИЗ ВтСписокДокументов КАК С)", true},
		{"and", "&Ссылка", "Т.Количество > 0 И Т.Ссылка В (ВЫБРАТЬ С.Ссылка ИЗ ВтСписокДокументов КАК С)", true},
		{"mixed", "&Ссылка", "Т.Ссылка В (ВЫБРАТЬ С.Ссылка ИЗ ВтСписокДокументов КАК С)", false},
		{"empty", "&Ссылка", "Т.Ссылка В (ВЫБРАТЬ С.Ссылка ИЗ ВтСписокДокументов КАК С)", false},
		{"other", "НЕОПРЕДЕЛЕНО", "Т.Ссылка В (ВЫБРАТЬ С.Ссылка ИЗ ВтСписокДокументов КАК С)", false},
		{"not", "&Ссылка", "НЕ Т.Ссылка В (ВЫБРАТЬ С.Ссылка ИЗ ВтСписокДокументов КАК С)", false},
		{"or", "&Ссылка", "Т.Ссылка В (ВЫБРАТЬ С.Ссылка ИЗ ВтСписокДокументов КАК С) ИЛИ Т.Количество > 0", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := string(canon.Encode(extBaseArgs(t)))
			prefix := "ВЫБРАТЬ " + tc.list + " КАК Ссылка ПОМЕСТИТЬ ВтСписокДокументов"
			if tc.name == "mixed" {
				prefix += " ОБЪЕДИНИТЬ ВСЕ ВЫБРАТЬ НЕОПРЕДЕЛЕНО"
			}
			if tc.name == "empty" {
				prefix += " ГДЕ ЛОЖЬ"
			}
			raw = strings.ReplaceAll(raw, "ВЫБРАТЬ ЗНАЧЕНИЕ(", prefix+"; ВЫБРАТЬ ЗНАЧЕНИЕ(")
			raw = strings.ReplaceAll(raw, "Т.Ссылка = &Ссылка", tc.where)
			parsed, err := canon.Parse([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			got, _ := extBaseRun(parsed.(canon.Obj), extBaseData("Товар"))
			has := strings.Contains(got, `"Номенклатура":"Холодильник"`) && strings.Contains(got, `"Количество":"3"`)
			if has != tc.known {
				t.Fatalf("known=%v: %s", tc.known, got)
			}
			if tc.known {
				off, _ := extBaseRunMode(parsed.(canon.Obj), extBaseData("Товар"), false)
				if strings.Contains(off, `"Номенклатура":"Холодильник"`) {
					t.Fatalf("Ext=false: %s", off)
				}
			}
		})
	}
}
