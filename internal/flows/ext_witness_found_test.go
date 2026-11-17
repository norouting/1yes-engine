// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): строки, которые находит поиск в таблице формы, – данными сценария «при X».
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Правка в ветке «нашлись строки»: у открытой формы таблица пуста, «при Найденные.Количество() = 1» – строка с полем
// отбора (бенч многострочных мутантов 201:023).
func TestExtWitnessFoundRows(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(v string) map[string]string {
		return map[string]string{extFormWitPath: "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, " +
			"СтандартнаяОбработка)\n\tОтбор = Новый Структура(\"Активный\", Истина);\n" +
			"\tНайденные = Список.НайтиСтроки(Отбор);\n\tЕсли Найденные.Количество() = 0 Тогда\n" +
			"\t\tЭлементы.Вид.Заголовок = \"Нет\";\n\tИначе\n\t\tЭлементы.Вид.Заголовок = \"" + v + "\";\n" +
			"\tКонецЕсли;\nКонецПроцедуры\n"}
	}
	const attr = `<Attribute name="Список" id="2"><Type><v8:Type>v8:ValueTable</v8:Type></Type><Columns>` +
		`<Column name="Активный" id="1"><Type><v8:Type>xs:boolean</v8:Type></Type></Column>` +
		`<Column name="Имя" id="2"><Type><v8:Type>xs:string</v8:Type></Type></Column></Columns></Attribute>`
	const table = `<Table name="Список" id="5"><DataPath>Список</DataPath></Table>`
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true}
	before, after := extFormWitRepoFiles(t, mod("А"), attr, table), extFormWitRepoFiles(t, mod("Б"), attr, table)
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}}, NewRunner(before),
		NewRunner(after))
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "Найденные.Количество()") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"a":"А","b":"Б"`)
	}
	if !hit {
		t.Errorf("нет «при X» со строкой, которую находит поиск\n%s", canon.Encode(got))
	}
	// отбор через «Вставить» – тот же; отбор не из констант и имя, присвоенное дважды, – нет
	attrs := map[string]string{"список": "Список"}
	proc := func(body string) string { return "Процедура П()\n" + body + "КонецПроцедуры\n" }
	f := extFoundSearches(proc("\tО = Новый Структура;\n\tО.Вставить(\"Активный\", Истина);\n"+
		"\tН = Список.НайтиСтроки(О);\n"), "П", attrs)
	if x, ok := f["н"]; !ok || x.table != "Список" || string(canon.Encode(x.filter)) != `{"Активный":true}` {
		t.Errorf("отбор через Вставить: %v", f)
	}
	for _, body := range []string{"\tН = Список.НайтиСтроки(Новый Структура(\"Активный\", Флаг));\n",
		"\tН = Список.НайтиСтроки(Новый Структура(\"Активный\", Истина));\n\tН = Новый Массив;\n",
		"\tН = Прочее.НайтиСтроки(Новый Структура(\"Активный\", Истина));\n"} {
		if f := extFoundSearches(proc(body), "П", attrs); len(f) != 0 {
			t.Errorf("поиск без строк данными: %v\n%s", f, body)
		}
	}
}
