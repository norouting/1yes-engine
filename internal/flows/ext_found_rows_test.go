// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): цикл по НайтиСтроки табличной части с неизвестными строками.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtFoundRows(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	// записанный объект: строки Секции неизвестны – правка поля в цикле по найденным строкам
	form := func(v string) map[string]string {
		return map[string]string{"src/cf/Documents/Тест.xml": extTsDoc, extFormWitPath: "&НаСервере\n" +
			"Процедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tОтбор = Новый Структура(\"Имя\", \"А\");\n" +
			"\tДля Каждого Стр Из Объект.Секции.НайтиСтроки(Отбор) Цикл\n\t\tСтр.Свернута = " + v + ";\n" +
			"\tКонецЦикла;\nКонецПроцедуры\n"}
	}
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	run := func() string {
		ra := NewRunner(extFormWitRepoFiles(t, form("Истина")))
		rb := NewRunner(extFormWitRepoFiles(t, form("Ложь")))
		return string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	}
	base.Ext = true
	if got := run(); !strings.Contains(got, `"Секции"`) || !strings.Contains(got, "Свернута") {
		t.Errorf("нет поля строки в цикле по НайтиСтроки\n%s", got)
	}
	base.Ext = false
	if got := run(); strings.Contains(got, "Свернута") {
		t.Errorf("без Ext – как у порта\n%s", got)
	}
}
