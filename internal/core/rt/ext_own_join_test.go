// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
)

func TestExtOwnInnerJoin(t *testing.T) {
	const source = "ИЗ Документ.Тест КАК Д ВНУТРЕННЕЕ СОЕДИНЕНИЕ Документ.Тест.Товары КАК Т ПО Д.Ссылка = Т.Ссылка"
	const headJoined = "ИЗ Документ.Тест.Товары КАК Т ВНУТРЕННЕЕ СОЕДИНЕНИЕ Документ.Тест КАК Д ПО Т.Ссылка = Д.Ссылка"
	for _, tc := range []struct {
		name, source, where string
		known               bool
	}{
		{"own", source, "Д.Ссылка = &Ссылка", true},
		{"other", source, "Д.Ссылка = &Ссылка ИЛИ Д.Проведен", false},
		{"outer", strings.Replace(source, "ВНУТРЕННЕЕ", "ЛЕВОЕ", 1), "Д.Ссылка = &Ссылка", false},
		// табличная часть первая, шапка присоединена к ней (операции себестоимости ERP 2.6)
		{"head joined", headJoined, "Д.Ссылка = &Ссылка", true},
		{"head joined, list", headJoined, "Д.Ссылка В (&Ссылка)", true},
		{"head joined, other", headJoined, "Д.Ссылка = &Ссылка ИЛИ Д.Проведен", false},
		{"head joined, outer", strings.Replace(headJoined, "ВНУТРЕННЕЕ", "ЛЕВОЕ", 1), "Д.Ссылка = &Ссылка", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := string(canon.Encode(extBaseArgs(t)))
			raw = strings.ReplaceAll(raw, "ИЗ Документ.Тест.Товары КАК Т", tc.source)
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
