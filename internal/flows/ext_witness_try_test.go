// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): правка в обработчике Исключение Попытки – сценарий «при исключении в Попытке».
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtWitnessTry – серверная функция записывает в транзакции, обработчик исключения отменяет её и возвращает Ложь;
// правка убрала «Возврат Ложь» – при ошибке команда считает запись удачной.
func TestExtWitnessTry(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	mod := func(ret string) string {
		return "&НаСервере\nФункция ЗаписатьНаСервере()\n\tПопытка\n\t\tНачатьТранзакцию();\n" +
			"\t\tОбъект.Комментарий = \"тело\";\n\t\tЗафиксироватьТранзакцию();\n\tИсключение\n" +
			"\t\tОтменитьТранзакцию();\n" + ret + "\tКонецПопытки;\n\tВозврат Истина;\nКонецФункции\n\n" +
			"&НаКлиенте\nПроцедура КомандаЗаписать(Команда)\n\tЕсли ЗаписатьНаСервере() Тогда\n" +
			"\t\tОбъект.Вид = \"Записан\";\n\tИначе\n\t\tОбъект.Вид = \"Ошибка\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	extra := []string{`<Commands><Command name="КомандаЗаписать" id="5"><Action>КомандаЗаписать</Action></Command>` +
		`</Commands>`}
	before := extFormWitRepo(t, mod("\t\tВозврат Ложь;\n"), extra...)
	after := extFormWitRepo(t, mod(""), extra...)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"записатьнасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"КомандаЗаписать"})
	ran := map[Proc]bool{{extFormWitPath, "записатьнасервере"}: true}
	run := func() []any {
		return extFormWitness(before, after, edited, []extWitBase{{spec, "форма (нажать: КомандаЗаписать)", ran}},
			NewRunner(before), NewRunner(after))
	}
	base.Ext = true
	got := run()
	hit := false
	for _, x := range got {
		changes := string(canon.Encode(mustGet(x, "changes")))
		if strings.Contains(pstr(mustGet(x, "label")), "при исключении в Попытке (строка 3)") {
			hit = strings.Contains(changes, `"a":"«Ошибка»","b":"«Записан»"`)
			if strings.Contains(changes, "тело") {
				t.Errorf("исключение – в начале тела: присваивание тела исполнилось\n%s", changes)
			}
		}
	}
	if !hit {
		t.Errorf("нет прогона «при исключении в Попытке» с разницей Вид\n%s", canon.Encode(got))
	}
	base.Ext = false
	if got := run(); len(got) != 0 {
		t.Errorf("без Ext – как у порта\n%s", canon.Encode(got))
	}
}
