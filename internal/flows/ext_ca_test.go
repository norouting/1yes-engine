// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): условное оформление вне свойств полей – факты формы.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtCa(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	// правка – вид сравнения в отборе элемента оформления: цвет текста поля при пустом виде или при непустом
	mod := func(cmp string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tЭлемент = УсловноеОформление.Элементы.Добавить();\n" +
			"\tПоле = Элемент.Поля.Элементы.Добавить();\n\tПоле.Поле = Новый ПолеКомпоновкиДанных(\"Вид\");\n" +
			"\tОтбор = Элемент.Отбор.Элементы.Добавить(Тип(\"ЭлементОтбораКомпоновкиДанных\"));\n" +
			"\tОтбор.ЛевоеЗначение = Новый ПолеКомпоновкиДанных(\"Объект.Вид\");\n" +
			"\tОтбор.ВидСравнения = ВидСравненияКомпоновкиДанных." + cmp + ";\n\tОтбор.ПравоеЗначение = \"Опт\";\n" +
			"\tЭлемент.Оформление.УстановитьЗначениеПараметра(\"ЦветТекста\", WebЦвета.Красный);\n" +
			"КонецПроцедуры\n"
	}
	run := func() string {
		ra, rb := NewRunner(extFormWitRepo(t, mod("Равно"))), NewRunner(extFormWitRepo(t, mod("НеРавно")))
		return string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	}
	base.Ext = true
	if got := run(); !strings.Contains(got, `"(условное оформление)","цвет, шрифт, формат"],"a":"нет"`) {
		t.Errorf("нет оформления поля\n%s", got)
	}
	base.Ext = false
	if got := run(); strings.Contains(got, "условное оформление") {
		t.Errorf("без Ext – как у порта\n%s", got)
	}
}
