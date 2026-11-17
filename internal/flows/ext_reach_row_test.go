// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): команда, которая берёт строку табличной части объекта, – на записанном
// объекте.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtReachObjRow(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const table = `<Table name="Секции" id="6"><DataPath>Объект.Секции</DataPath></Table>`
	const cmd = `<Commands><Command name="КомандаЗаполнить" id="7"><Action>Заполнить</Action></Command></Commands>`
	// текущая строка таблицы и строка по индексу: у нового объекта строк нет – путь обрывается до правки
	for _, row := range []string{"Элементы.Секции.ТекущиеДанные", "Объект.Секции[0]"} {
		mod := func(v string) map[string]string {
			return map[string]string{"src/cf/Documents/Тест.xml": extTsDoc, extFormWitPath: "&НаСервере\n" +
				"Процедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\nКонецПроцедуры\n\n&НаКлиенте\n" +
				"Процедура Заполнить(Команда)\n\tСтрока = " + row + ";\n\tЕсли Строка = Неопределено Тогда\n" +
				"\t\tВозврат;\n\tКонецЕсли;\n\tОбъект.Вид = \"" + v + "\";\nКонецПроцедуры\n"}
		}
		before := extFormWitRepoFiles(t, mod("А"), table, cmd)
		after := extFormWitRepoFiles(t, mod("Б"), table, cmd)
		edited := py.NewDict[string, []string]()
		edited.Set(extFormWitPath, []string{"заполнить"})
		ra, rb := NewRunner(before), NewRunner(after)
		out, _ := extReach(before, after, edited, map[Proc]bool{}, ra, rb, "Документ.Тест", "ФормаДокумента")
		if len(out) != 1 || !strings.HasSuffix(pstr(mustGet(out[0], "label")), "(записанный)") ||
			!strings.Contains(string(canon.Encode(mustGet(out[0], "changes"))), `"Вид"`) {
			t.Errorf("%s: команда со строкой табличной части – не на записанном объекте\n%s", row, canon.Encode(out))
		}
	}
	// обход строк табличной части: у нового объекта тело цикла не исполняется (бенч мутантов 66:039)
	mod := func(v string) map[string]string {
		return map[string]string{"src/cf/Documents/Тест.xml": extTsDoc, extFormWitPath: "&НаСервере\n" +
			"Процедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\nКонецПроцедуры\n\n&НаСервере\n" +
			"Процедура Заполнить(Команда)\n\tДля Каждого Стр Из Объект.Секции Цикл\n\t\tОбъект.Вид = \"" + v +
			"\";\n\tКонецЦикла;\nКонецПроцедуры\n"}
	}
	before := extFormWitRepoFiles(t, mod("А"), table, cmd)
	after := extFormWitRepoFiles(t, mod("Б"), table, cmd)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"заполнить"})
	out, _ := extReach(before, after, edited, map[Proc]bool{}, NewRunner(before), NewRunner(after), "Документ.Тест",
		"ФормаДокумента")
	if len(out) != 1 || !strings.HasSuffix(pstr(mustGet(out[0], "label")), "(записанный)") ||
		!strings.Contains(string(canon.Encode(mustGet(out[0], "changes"))), `"Вид"`) {
		t.Errorf("команда с обходом табличной части – не на записанном объекте\n%s", canon.Encode(out))
	}
	for text, want := range map[string]bool{"для каждого стр из объект.секции цикл": true,
		"для каждого стр из\n\tобъект.секции\nцикл": true, "из объект.секции[0].строки цикл": false,
		"для каждого стр из секции цикл": false} {
		if extEachObjTs(text) != want {
			t.Errorf("extEachObjTs(%q) = %v, ждали %v", text, !want, want)
		}
	}
}
