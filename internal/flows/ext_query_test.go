// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): запрос своего кода – текст и параметры, когда больше ничего не видно.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtQuery(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"прочитать"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	// open – после чтения в ПриСозданииНаСервере; правка – условие текста и параметр запроса
	mod := func(open, cond, kind string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tПрочитать();\n" + open +
			"КонецПроцедуры\n\n&НаСервере\nПроцедура Прочитать()\n\tЗапрос = Новый Запрос;\n" +
			"\tЗапрос.Текст = \"ВЫБРАТЬ Т.Ссылка ИЗ Справочник.Номенклатура КАК Т ГДЕ Т.ПометкаУдаления = ЛОЖЬ" + cond +
			"\";\n\tЗапрос.УстановитьПараметр(\"Вид\", \"" + kind + "\");\n" +
			"\tВыборка = Запрос.Выполнить().Выбрать();\nКонецПроцедуры\n"
	}
	run := func(a, b string) string {
		before, after := extFormWitRepo(t, a), extFormWitRepo(t, b)
		x := extRunPair(spec, "сценарий формы", "variant", NewRunner(before), NewRunner(after), edited)
		return string(canon.Encode(mustGet(x, "changes")))
	}
	// строки запроса прогону неизвестны: правка видна только в самом запросе
	got := run(mod("", " И Т.Вид = &Вид", "Опт"), mod("", "", "Розница"))
	for _, w := range []string{`.Прочитать · параметр вид"],"a":"«Опт»","b":"«Розница»"`,
		`.Прочитать · текст"],"a":"...ГДЕ Т.ПометкаУдаления = ЛОЖЬ И Т.Вид = &Вид",` +
			`"b":"...ГДЕ Т.ПометкаУдаления = ЛОЖЬ"`} {
		if !strings.Contains(got, w) {
			t.Errorf("нет %s\n%s", w, got)
		}
	}
	// правку видно и так (реквизит объекта) – пунктов запроса нет
	got = run(mod("\tОбъект.Вид = \"Опт\";\n", "", "Опт"), mod("\tОбъект.Вид = \"Розница\";\n", "", "Розница"))
	if !strings.Contains(got, `"Вид"`) || strings.Contains(got, extQueryOf) {
		t.Errorf("запрос рядом с видимым изменением\n%s", got)
	}
}
