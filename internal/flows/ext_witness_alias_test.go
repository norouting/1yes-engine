// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): копия реквизита объекта формы в переменной – данными сценария «при X».
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Реквизит копируют в переменную до проверки: у нового объекта он пуст и известен – допущение копии путь к правке не
// открывало; и процедура без контекста, которой форму передают параметром.
func TestExtWitnessAlias(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	body := func(src, items, v string) string {
		return "\tВ = " + src + ";\n\tЕсли ЗначениеЗаполнено(В) Тогда\n\t\t" + items + ".Вид.Видимость = " + v +
			";\n\tКонецЕсли;\n"
	}
	cases := []struct{ name, proc, a, b string }{
		{"Объект.А", "присозданиинасервере",
			"&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
				body("Объект.Вид", "Элементы", "Ложь") + "КонецПроцедуры\n",
			"&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
				body("Объект.Вид", "Элементы", "Истина") + "КонецПроцедуры\n"},
		{"Форма.Объект.А", "заполнить",
			"&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tЗаполнить(ЭтаФорма);\n" +
				"КонецПроцедуры\n&НаКлиентеНаСервереБезКонтекста\nПроцедура Заполнить(Форма)\n" +
				body("Форма.Объект.Вид", "Форма.Элементы", "Ложь") + "КонецПроцедуры\n",
			"&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tЗаполнить(ЭтаФорма);\n" +
				"КонецПроцедуры\n&НаКлиентеНаСервереБезКонтекста\nПроцедура Заполнить(Форма)\n" +
				body("Форма.Объект.Вид", "Форма.Элементы", "Истина") + "КонецПроцедуры\n"},
	}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	for _, c := range cases {
		edited := py.NewDict[string, []string]()
		edited.Set(extFormWitPath, []string{c.proc})
		ran := map[Proc]bool{{extFormWitPath, c.proc}: true}
		before, after := extFormWitRepo(t, c.a), extFormWitRepo(t, c.b)
		got := extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}}, NewRunner(before),
			NewRunner(after))
		hit := false
		for _, x := range got {
			hit = hit || strings.Contains(pstr(mustGet(x, "label")), "В = заполнено") &&
				strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
		}
		if !hit {
			t.Errorf("%s: нет видимости Вид «при В = заполнено»\n%s", c.name, canon.Encode(got))
		}
	}
}
