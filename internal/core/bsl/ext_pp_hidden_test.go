// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): строки, которые препроцессор исполнителя вырезает (PPHidden).
package bsl

import (
	"maps"
	"testing"
)

func TestPPHidden(t *testing.T) {
	text := "Процедура П()\n" + // 1
		"\t#Если ВебКлиент Тогда\n" + // 2
		"\t\tВозврат;\n" + // 3
		"\t#Иначе\n" + // 4
		"\t\tА = 1;\n" + // 5
		"\t#КонецЕсли\n" + // 6
		"\t#Если Сервер Тогда\n" + // 7
		"\t\tБ = 1;\n" + // 8
		"\t#Иначе\n" + // 9
		"\t\t#Если ВебКлиент Тогда\n" + // 10
		"\t\t\tВ = 1;\n" + // 11
		"\t\t#КонецЕсли\n" + // 12
		"\t#КонецЕсли\n" + // 13
		"\t#Если Не ВебКлиент Тогда\n" + // 14
		"\t\tГ = 1;\n" + // 15
		"\t#КонецЕсли\n" + // 16
		"\t#Удаление\n" + // 17
		"\tД = 1;\n" + // 18
		"\t#КонецУдаления\n" + // 19
		"КонецПроцедуры\n"
	// директивы – не код; вложенное «#Если» в ложной ветке – директивой внешней
	want := map[int]string{3: "#Если ВебКлиент Тогда", 11: "#Если Сервер Тогда ... #Иначе", 18: "#Удаление"}
	if got := PPHidden(text); !maps.Equal(got, want) {
		t.Errorf("PPHidden: %v, ждали %v", got, want)
	}
	// те же строки, что не дают токенов Tokenize
	toks, err := Tokenize(text, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range toks {
		if _, ok := want[x.Line]; ok {
			t.Errorf("строка %d вырезана, а Tokenize дал токен %q", x.Line, x.Text)
		}
	}
}
