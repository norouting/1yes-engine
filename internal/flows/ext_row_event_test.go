// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): событие строки таблицы с табличной частью объекта – на записанном объекте,
// «при ТекущиеДанные = заполнено» решает проверку на Неопределено.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtRowEvent(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// перед удалением строки обработчик удаляет связанные строки; правка обращает проверку текущей строки
	mod := func(cond string) map[string]string {
		return map[string]string{"src/cf/Documents/Тест.xml": extTsDoc, extFormWitPath: "&НаСервере\n" +
			"Процедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\nКонецПроцедуры\n\n&НаКлиенте\n" +
			"Процедура СекцииПередУдалением(Элемент, Отказ)\n\tТекущиеДанные = Элементы.Секции.ТекущиеДанные;\n" +
			"\tЕсли " + cond + " Тогда\n\t\tВозврат;\n\tКонецЕсли;\n" +
			"\tСтроки = Объект.Секции.НайтиСтроки(Новый Структура(\"Имя\", ТекущиеДанные.Имя));\n" +
			"\tДля Каждого С Из Строки Цикл\n\t\tОбъект.Секции.Удалить(С);\n\tКонецЦикла;\nКонецПроцедуры\n"}
	}
	const table = `<Table name="Секции" id="6"><DataPath>Объект.Секции</DataPath><Events>` +
		`<Event name="BeforeDeleteRow">СекцииПередУдалением</Event></Events></Table>`
	before := extFormWitRepoFiles(t, mod("ТекущиеДанные = Неопределено"), table)
	after := extFormWitRepoFiles(t, mod("Не (ТекущиеДанные = Неопределено)"), table)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"секциипередудалением"})
	ra, rb := NewRunner(before), NewRunner(after)
	out, bases := extReach(before, after, edited, map[Proc]bool{}, ra, rb, "Документ.Тест", "ФормаДокумента")
	if len(out) != 1 || !strings.HasSuffix(pstr(mustGet(out[0], "label")), "(записанный)") {
		t.Fatalf("событие строки – не на записанном объекте\n%s", canon.Encode(out))
	}
	hit := false
	for _, w := range extFormWitness(before, after, edited, bases, ra, rb) {
		label, changes := pstr(mustGet(w, "label")), string(canon.Encode(mustGet(w, "changes")))
		t.Logf("%s\n%s", label, changes)
		hit = hit || strings.Contains(label, "ТекущиеДанные = заполнено") && strings.Contains(changes, "Секции")
	}
	if !hit {
		t.Errorf("нет «при ТекущиеДанные = заполнено» с удалением строк")
	}
}
