// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package flows

import (
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
)

func TestExtWitnessBoth(t *testing.T) {
	a := "Процедура Поместить(Набор, ИмяОбъекта, Очередь)\n\tТаблица = Схема.Найти(ИмяОбъекта);\n" +
		"\tСтрока.Тип = ИмяОбъекта;\nКонецПроцедуры\n"
	b := "Процедура Поместить(Набор, ОбъектМД, ТипОбъекта, Очередь)\n\tТаблица = Схема.Найти(ТипОбъекта);\n" +
		"\tСтрока.Тип = ТипОбъекта;\nКонецПроцедуры\n"
	add := "Процедура Поместить(Набор, ИмяОбъекта, Очередь, Режим)\n\tЕсли Режим Тогда\n" +
		"\t\tСтрока.Тип = ИмяОбъекта;\n\tКонецЕсли;\nКонецПроцедуры\n"
	for _, c := range []struct {
		a, b, name string
		want       bool
	}{
		{a, b, "ТипОбъекта", false}, // переименован: значение досталось бы только «после»
		{a, b, "ИмяОбъекта", false}, // то же – только «до»
		{a, b, "Очередь", true},     // параметр обеих версий
		{a, b, "Строка.Тип", true},  // не параметр
		{a, add, "Режим", true},     // параметр только добавлен – его ветку и надо исполнить
		{a, b + "\n", "ТипОбъекта", false},
		{a, "Процедура Другая()\nКонецПроцедуры\n", "ТипОбъекта", true}, // процедуры нет – решает ядро перебора
	} {
		if got := extWitnessBoth(c.a, c.b, "поместить", canon.O("k", c.name)); got != c.want {
			t.Errorf("%s: %v, ждали %v", c.name, got, c.want)
		}
	}
	// перебор на переименованном параметре: каждое его допущение с именем одной стороны – не вход контекста
	fs, err := WitnessFindings(a, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fs {
		for _, x := range f.Assume {
			one := false
			for _, kv := range x.Names {
				r := extNameRoot(pstr(kv.V))
				one = one || r == "типобъекта" || r == "имяобъекта"
			}
			if one && extWitnessBoth(a, b, f.Proc, x.Names) {
				t.Errorf("%s:%d допущение %v взято входом", f.Proc, f.Line, x.Names)
			}
		}
	}
}
