// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): допущение поля строки из данных сценария – в переборе «при X».
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Правка – в ветке по полю строки в цикле по таблице формы и по табличной части объекта. Строку дают данные сценария
// (колонки пустые), и только допущение поля открывает ветку – изменение видимости и реквизита.
func TestExtAssumeScenRow(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	witness := func(before, after *source.Repo, proc string, spec canon.Obj, ran map[Proc]bool) string {
		edited := py.NewDict[string, []string]()
		edited.Set(extFormWitPath, []string{proc})
		return string(canon.Encode(extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}},
			NewRunner(before), NewRunner(after))))
	}
	// таблица формы
	mod := func(v string, set ...string) map[string]string {
		return map[string]string{extFormWitPath: "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, " +
			"СтандартнаяОбработка)\n\tДля Каждого Стр Из Список Цикл\n" + strings.Join(set, "") +
			"\t\tЕсли Стр.Имя = \"А\" Тогда\n" +
			"\t\t\tЭлементы.Вид.Видимость = " + v + ";\n\t\tКонецЕсли;\n\tКонецЦикла;\nКонецПроцедуры\n"}
	}
	const attr = `<Attribute name="Список" id="2"><Type><v8:Type>v8:ValueTable</v8:Type></Type><Columns>` +
		`<Column name="Имя" id="1"><Type><v8:Type>xs:string</v8:Type></Type></Column></Columns></Attribute>`
	const table = `<Table name="Список" id="5"><DataPath>Список</DataPath></Table>`
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true}
	s := witness(extFormWitRepoFiles(t, mod("Ложь"), attr, table), extFormWitRepoFiles(t, mod("Истина"), attr, table),
		"присозданиинасервере", spec, ran)
	if !strings.Contains(s, `Стр.Имя = \"А\"`) || !strings.Contains(s, `"key":["Вид","видимость"],"a":"Ложь","b":"Истина"`) {
		t.Errorf("таблица формы: нет «при Стр.Имя = «А»» с изменением видимости\n%s", s)
	}
	// поле присвоил код – допущение его не перекрывает
	set := "\t\tСтр.Имя = \"Б\";\n"
	s = witness(extFormWitRepoFiles(t, mod("Ложь", set), attr, table),
		extFormWitRepoFiles(t, mod("Истина", set), attr, table), "присозданиинасервере", spec, ran)
	if strings.Contains(s, `"видимость"`) {
		t.Errorf("таблица формы: допущение перекрыло поле, которое присвоил код\n%s", s)
	}
	// табличная часть объекта
	obj := func(v string) string {
		return "&НаКлиенте\nПроцедура Заполнить(Команда)\n\tЗаполнитьНаСервере();\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура ЗаполнитьНаСервере()\n\tДля Каждого Стр Из Объект.Участники Цикл\n" +
			"\t\tЕсли Стр.Пользователь = \"а\" Тогда\n\t\t\tОбъект.Вид = \"" + v + "\";\n\t\tКонецЕсли;\n" +
			"\tКонецЦикла;\nКонецПроцедуры\n"
	}
	pressed := with(spec, "press", []any{"Заполнить"})
	s = witness(extTsJoinRepo(t, obj("А")), extTsJoinRepo(t, obj("Б")), "заполнитьнасервере", pressed,
		map[Proc]bool{{extFormWitPath, "заполнить"}: true, {extFormWitPath, "заполнитьнасервере"}: true})
	if !strings.Contains(s, `Стр.Пользователь = \"а\"`) || !strings.Contains(s, `"a":"«А»","b":"«Б»"`) {
		t.Errorf("табличная часть: нет «при Стр.Пользователь = «а»» с изменением Вид\n%s", s)
	}
}
