// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): реквизит формы из параметров открытия копированием свойств – в переборе
// данными параметра.
package flows

import (
	"slices"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// ПриСозданииНаСервере копирует параметры в реквизиты формы через структуру и прямо со списком свойств; правка – в
// сравнении реквизита. Различающий пример открывает форму с параметром.
func TestExtWitnessFillParams(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	attrs := []string{`<Attribute name="Роль" id="2"><Type><v8:Type>xs:string</v8:Type></Type></Attribute>`,
		`<Attribute name="Телефон" id="3"><Type><v8:Type>xs:string</v8:Type></Type></Attribute>`}
	for _, c := range []struct{ name, fill string }{
		{"через структуру", "\tУчастник = Новый Структура(\"Телефон, Роль\");\n" +
			"\tЗаполнитьЗначенияСвойств(Участник, Параметры);\n" +
			"\tЗаполнитьЗначенияСвойств(ЭтотОбъект, Участник, , \"Телефон\");\n"},
		{"списком свойств", "\tЗаполнитьЗначенияСвойств(ЭтотОбъект, Параметры, \"Роль\");\n"},
	} {
		mod := func(v string) map[string]string {
			return map[string]string{extFormWitPath: "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, " +
				"СтандартнаяОбработка)\n" + c.fill + "\tЕсли ЭтотОбъект.Роль = \"" + v + "\" Тогда\n" +
				"\t\tЭлементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\nКонецПроцедуры\n"}
		}
		before, after := extFormWitRepoFiles(t, mod("А"), attrs...), extFormWitRepoFiles(t, mod("Б"), attrs...)
		s := string(canon.Encode(extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы",
			map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true}}}, NewRunner(before), NewRunner(after))))
		if !strings.Contains(s, `"key":["Вид","видимость"]`) {
			t.Errorf("%s: нет изменения видимости при Роль из параметра\n%s", c.name, s)
		}
	}
	// значение перечисления: параметр, которого форма не объявляет, – значением, а не строкой
	enum := func(v string) map[string]string {
		return map[string]string{extFormWitPath: "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, " +
			"СтандартнаяОбработка)\n\tЗаполнитьЗначенияСвойств(ЭтотОбъект, Параметры, \"Вариант\");\n" +
			"\tЭлементы.Вид.Видимость = (ЭтотОбъект." + v +
			" = ПредопределенноеЗначение(\"Перечисление.Типы.Почта\"));\n" +
			"КонецПроцедуры\n", "src/cf/Enums/Типы.xml": extSetEnum, "_catalog.json": `{"common": {}, "global": {}, ` +
			`"objects": {"Document.тест": "Тест", "Enum.типы": "Типы"}}`}
	}
	typed := append(slices.Clone(attrs),
		`<Attribute name="Вариант" id="4"><Type><v8:Type>cfg:EnumRef.Типы</v8:Type></Type></Attribute>`,
		`<Attribute name="Запасной" id="5"><Type><v8:Type>cfg:EnumRef.Типы</v8:Type></Type></Attribute>`)
	before, after := extFormWitRepoFiles(t, enum("Вариант"), typed...),
		extFormWitRepoFiles(t, enum("Запасной"), typed...)
	s := string(canon.Encode(extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы",
		map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true}}}, NewRunner(before), NewRunner(after))))
	if !strings.Contains(s, `"key":["Вид","видимость"],"a":"Истина","b":"Ложь"`) {
		t.Errorf("перечисление из параметра: нет видимости Истина → Ложь\n%s", s)
	}
	// исключённое свойство – не из параметров
	m := wModule("Процедура П()\n\tУчастник = Новый Структура(\"Телефон, Роль\");\n" +
		"\tЗаполнитьЗначенияСвойств(Участник, Параметры);\n" +
		"\tЗаполнитьЗначенияСвойств(ЭтотОбъект, Участник, , \"Телефон\");\nКонецПроцедуры\n")
	got := extParamSources(m)
	if got["этотобъект.роль"] != "Параметры.Роль" || got["роль"] != "Параметры.Роль" || got["телефон"] != "" {
		t.Errorf("источники имён: %v", got)
	}
}
