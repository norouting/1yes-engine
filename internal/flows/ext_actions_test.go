// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): действия платформы, которые видит пользователь, – в разнице.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtActions(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	// клиентский обработчик (второй Events – к ПриСозданииНаСервере помощника): Оповестить и ОткрытьФорму на сервере
	// 1С не компилирует (CtxErrors)
	const head = "&НаКлиенте\nПроцедура ПриОткрытии(Отказ)\n"
	const onOpen = `<Events><Event name="OnOpen">ПриОткрытии</Event></Events>`
	a := head + "\tОповестить(\"Запись_Тест\");\n\tОткрытьФорму(\"Документ.Тест.ФормаСписка\");\n" +
		"\tОповеститьОбИзменении(Тип(\"ДокументСсылка.Тест\"));\nКонецПроцедуры\n"
	b := head + "\t//Оповестить(\"Запись_Тест\");\n\t//ОткрытьФорму(\"Документ.Тест.ФормаСписка\");\n" +
		"\tОповеститьОбИзменении(Тип(\"ДокументСсылка.Тест\"));\nКонецПроцедуры\n"
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"приоткрытии"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	run := func(a, b string) string {
		ra, rb := NewRunner(extFormWitRepo(t, a, onOpen)), NewRunner(extFormWitRepo(t, b, onOpen))
		x := extRunPair(spec, "сценарий формы", "variant", ra, rb, edited)
		return string(canon.Encode(mustGet(x, "changes")))
	}
	base.Ext = true
	got := run(a, b)
	for _, w := range []string{`"Оповестить «Запись_Тест»"`, `"ОткрытьФорму Документ.Тест.ФормаСписка"`} {
		if !strings.Contains(got, w) {
			t.Errorf("нет действия %s\n%s", w, got)
		}
	}
	if strings.Contains(got, "ОповеститьОбИзменении") {
		t.Errorf("действие, которое правка не трогала, – в разнице\n%s", got)
	}
	// закрытие формы кодом: без «ЭтаФорма.» и через неё
	for _, c := range []string{"\tЗакрыть();\n", "\tЭтаФорма.Закрыть();\n"} {
		if got := run(head+c+"КонецПроцедуры\n", head+"КонецПроцедуры\n"); !strings.Contains(got, `"Закрыть форму"`) {
			t.Errorf("нет закрытия формы %q\n%s", c, got)
		}
	}
	// обновление списка формы: строки перечитываются из базы
	if got := run(head+"\tЭлементы.Вид.Обновить();\nКонецПроцедуры\n", head+"КонецПроцедуры\n"); !strings.Contains(got,
		`"Обновить Вид"`) {
		t.Errorf("нет обновления элемента\n%s", got)
	}
	// и у другой формы: значение формы неизвестно
	if got := run(head+"\tФорма = ВладелецФормы;\n\tФорма.Элементы.Список.Обновить();\n"+
		"КонецПроцедуры\n", head+"\tФорма = ВладелецФормы;\nКонецПроцедуры\n"); !strings.Contains(got,
		`"Обновить Список"`) {
		t.Errorf("нет обновления списка другой формы\n%s", got)
	}
	// параметры открытия формы
	open := "\tОткрытьФорму(\"Документ.Тест.ФормаСписка\", П);\nКонецПроцедуры\n"
	if got := run(head+"\tП = Новый Структура;\n\tП.Вставить(\"КлючВарианта\", \"Основной\");\n"+open,
		head+"\tП = Новый Структура;\n"+open); !strings.Contains(got, `ФормаСписка (КлючВарианта = \"Основной\")`) {
		t.Errorf("нет параметров открытия формы\n%s", got)
	}
	// вложенная структура параметров – её ключи: убранный ключ настроек виден
	nest := "\tН = Новый Структура;\n\tН.Вставить(\"Блок\", Истина);\n"
	par := "\tП = Новый Структура(\"Настройки\", Н);\n"
	if got := run(head+nest+"\tН.Вставить(\"Цвет\", 1);\n"+par+open, head+nest+par+open); !strings.Contains(got,
		`ФормаСписка (Настройки (Блок = Истина, Цвет = 1))`) {
		t.Errorf("нет ключей вложенной структуры параметров\n%s", got)
	}
	// ПолучитьФорму с параметрами (форму затем открывают Открыть())
	get := "\tФ = ПолучитьФорму(\"Документ.Тест.ФормаСписка\", П);\n\tФ.Открыть();\nКонецПроцедуры\n"
	if got := run(head+"\tП = Новый Структура;\n\tП.Вставить(\"КлючВарианта\", \"Основной\");\n"+get,
		head+"\tП = Новый Структура;\n"+get); !strings.Contains(got, `"ПолучитьФорму Документ.Тест.ФормаСписка (КлючВарианта = \"Основной\")"`) {
		t.Errorf("нет параметров ПолучитьФорму\n%s", got)
	}
	// значение, которое действие передаёт другой форме: параметр оповещения, выбранное значение
	proc := func(body string) string { return head + "\t" + body + ";\nКонецПроцедуры\n" }
	if got := run(proc(`Оповестить("Обновить", Ложь)`), proc(`Оповестить("Обновить", 1)`)); !strings.Contains(got,
		`"Оповестить «Обновить» (передаёт Ложь)"`) || !strings.Contains(got, `"Оповестить «Обновить» (передаёт 1)"`) {
		t.Errorf("нет параметра оповещения\n%s", got)
	}
	if got := run(proc(`ОповеститьОВыборе("А")`), proc(`ОповеститьОВыборе("Б")`)); !strings.Contains(got,
		`"ОповеститьОВыборе (передаёт «Б»)"`) {
		t.Errorf("нет выбранного значения\n%s", got)
	}
	if got := run(proc(`Оповестить("Обновить", Неопределено)`), proc(`Оповестить("Обновить")`)); strings.Contains(got,
		"Оповестить") {
		t.Errorf("Неопределено – не как без параметра\n%s", got)
	}
	// значение, с которым форма закрывается (его получает вызвавшая форма): структура – с полями (бенч мутантов 80:048)
	result := func(v string) string {
		return proc("Р = Новый Структура(\"Адрес\", \"А\");\n\tР.Вставить(\"Подписант\", " + v + ");\n\tЗакрыть(Р)")
	}
	if got := run(result(`"Иванов"`), result("Неопределено")); !strings.Contains(got,
		`"Закрыть форму (передаёт Структура (Адрес = «А», Подписант = «Иванов»))"`) || !strings.Contains(got,
		`"Закрыть форму (передаёт Структура (Адрес = «А», Подписант = Неопределено))"`) {
		t.Errorf("нет значения, с которым форма закрывается\n%s", got)
	}
	if got := run(proc(`ЭтаФорма.Закрыть("А")`), proc(`ЭтаФорма.Закрыть("Б")`)); !strings.Contains(got,
		`"Закрыть форму (передаёт «Б»)"`) {
		t.Errorf("нет значения ЭтаФорма.Закрыть\n%s", got)
	}
	// действия на весь сеанс (на сервере): сброс кеша повторно используемых значений, привилегированный режим
	const srv = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n"
	edited.Set(extFormWitPath, []string{"приоткрытии", "присозданиинасервере"})
	ra := NewRunner(extFormWitRepo(t, srv+"\tОбновитьПовторноИспользуемыеЗначения();\n"+
		"\tУстановитьПривилегированныйРежим(Истина);\nКонецПроцедуры\n"))
	rb := NewRunner(extFormWitRepo(t, srv+"КонецПроцедуры\n"))
	got = string(canon.Encode(mustGet(extRunPair(spec, "сценарий формы", "variant", ra, rb, edited), "changes")))
	for _, w := range []string{`"ОбновитьПовторноИспользуемыеЗначения"`,
		`"УстановитьПривилегированныйРежим «Истина»"`} {
		if !strings.Contains(got, w) {
			t.Errorf("нет действия %s\n%s", w, got)
		}
	}
	base.Ext = false
	if got := run(a, b); strings.Contains(got, "действие") {
		t.Errorf("без Ext – как у порта\n%s", got)
	}
}
