// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): событие элемента или формы, которое вызывает пользователь, – нажатием
// сценария «Элемент:Событие».
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

// extEventsRun – открытие формы: у поля Вид начало выбора, у формы – оповещение; обработчики скрывают поле Вид;
// нажатия сценария press.
func extEventsRun(t *testing.T, press ...any) string {
	t.Helper()
	return extEventsRunText(t, "&НаКлиенте\nПроцедура ВидНачалоВыбора(Элемент, ДанныеВыбора, СтандартнаяОбработка)\n"+
		"СтандартнаяОбработка = Ложь;\nЭлементы.Вид.Видимость = Ложь;\nКонецПроцедуры\n\n", press...)
}

// extEventsRunText – extEventsRun с обработчиком начала выбора choice (текст процедуры ВидНачалоВыбора).
func extEventsRunText(t *testing.T, choice string, press ...any) string {
	t.Helper()
	xml := strings.NewReplacer(
		`<DataPath>Объект.Вид</DataPath>`, `<DataPath>Объект.Вид</DataPath><Events><Event name=\"StartChoice\">ВидНачалоВыбора</Event><Event name=\"Opening\">ВидОткрытие</Event></Events>`,
		`<Event name=\"OnCreateAtServer\">ПриСозданииНаСервере</Event>`, `<Event name=\"OnCreateAtServer\">ПриСозданииНаСервере</Event><Event name=\"NotificationProcessing\">ОбработкаОповещения</Event>`,
	).Replace(extItemsArgs)
	v, err := canon.Parse([]byte(xml))
	if err != nil {
		t.Fatal(err)
	}
	text := "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\nКонецПроцедуры\n\n" + choice +
		"&НаКлиенте\nПроцедура ВидОткрытие(Элемент, СтандартнаяОбработка)\nСообщить(\"открытие\");\nКонецПроцедуры\n\n" +
		"&НаКлиенте\nПроцедура ОбработкаОповещения(ИмяСобытия, Параметр, Источник)\n" +
		"Если ИмяСобытия = \"Запись\" Тогда\nЭлементы.Вид.Видимость = Ложь;\nКонецЕсли;\nКонецПроцедуры\n"
	args := v.(canon.Obj)
	for i := range args {
		if args[i].K == "modules" {
			args[i].V = []any{[]any{"конфигурация", text}}
		}
	}
	args = append(args, canon.KV{K: "press", V: press})
	return string(canon.Encode(startRunCase(args)))
}

func TestExtEvents(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	cases := []struct {
		name, press string
		hidden      bool // обработчик исполнен: Вид скрыт известно
		note        string
	}{
		{"начало выбора элемента", "Вид:StartChoice", true, ""},
		// имя события не передано (неизвестно) – ветка по нему неизвестна, обработчик исполнен
		{"оповещение формы", ":NotificationProcessing", false, ""},
		{"нет элемента", "Нет:StartChoice", false, "элемента нет на форме"},
		{"событие без обработчика", "Вид:Clearing", false, ""},
	}
	hidden := `"visible":{"Вид":false`
	for _, c := range cases {
		base.Ext = true
		got := extEventsRun(t, c.press)
		if strings.Contains(got, hidden) != c.hidden {
			t.Errorf("%s: скрыт %v, ждали %v\n%.800s", c.name, !c.hidden, c.hidden, got)
		}
		if c.note != "" && !strings.Contains(got, c.note) {
			t.Errorf("%s: нет пометки «%s»\n%.800s", c.name, c.note, got)
		}
		if !strings.Contains(got, "Событие: "+strings.TrimPrefix(strings.Replace(c.press, ":", ".", 1), ".")) {
			t.Errorf("%s: нет этапа события\n%.800s", c.name, got)
		}
		base.Ext = false
		if got := extEventsRun(t, c.press); strings.Contains(got, hidden) || strings.Contains(got, "Событие: ") {
			t.Errorf("%s: событие вызвано без Ext\n%.800s", c.name, got)
		}
	}
	// параметры события, которые решают за платформу, – в журнал после обработчика
	base.Ext = true
	if got := extEventsRun(t, "Вид:StartChoice"); !strings.Contains(got, `"of":"итог события","name":"СтандартнаяОбработка","v":"Ложь"`) {
		t.Errorf("начало выбора: нет итога СтандартнаяОбработка\n%.1500s", got)
	}
	// обработчик оставил значение платформы – итога нет: обработчик, который просто добавили, поведение не меняет
	if got := extEventsRun(t, "Вид:Opening"); strings.Contains(got, "итог события") || !strings.Contains(got, "открытие") {
		t.Errorf("открытие: СтандартнаяОбработка осталась Истина – итог не нужен\n%.1500s", got)
	}
	if got := extEventsRun(t, ":NotificationProcessing"); strings.Contains(got, "итог события") {
		t.Errorf("оповещение: у события нет Отказ и СтандартнаяОбработка\n%.1500s", got)
	}
	// оповещение формы исполнено: обработчик дошёл до ветки по имени события (видимость Вид – по условию)
	if got := extEventsRun(t, ":NotificationProcessing"); !strings.Contains(got, `"Вид"`) || !strings.Contains(got, "ОбработкаОповещения") {
		t.Errorf("оповещение: обработчик не исполнен\n%.1500s", got)
	}
}

// TestExtEventChoiceData – список выбора, который поставил обработчик начала выбора, – в журнал после обработчика
// пунктами: представление, имя формы выбора и её параметры.
func TestExtEventChoiceData(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	choice := func(params string) string {
		return "&НаКлиенте\nПроцедура ВидНачалоВыбора(Элемент, ДанныеВыбора, СтандартнаяОбработка)\n" +
			"СтандартнаяОбработка = Ложь;\nП = Новый Структура;\nП.Вставить(\"РежимВыбора\", Истина);\n" +
			"ДанныеВыбора = Новый СписокЗначений;\nС = Новый Структура;\nС.Вставить(\"ИмяФормы\", \"Справочник.А.ФормаВыбора\");\n" +
			params + "ДанныеВыбора.Добавить(С, \"Пользователи\");\nКонецПроцедуры\n\n"
	}
	want := `"of":"итог события","name":"ДанныеВыбора","v":"пунктов 1: Пользователи: ИмяФормы = \"Справочник.А.ФормаВыбора\"`
	got := extEventsRunText(t, choice("С.Вставить(\"ПараметрыФормы\", П);\n"), "Вид:StartChoice")
	if !strings.Contains(got, want+`, ПараметрыФормы (РежимВыбора = Истина)"`) {
		t.Errorf("нет пунктов списка выбора с параметрами формы\n%.2500s", got)
	}
	if got := extEventsRunText(t, choice(""), "Вид:StartChoice"); !strings.Contains(got, want+`"`) {
		t.Errorf("без параметров формы – другой пункт\n%.2500s", got)
	}
	// список не ставили (Неопределено, как передаёт платформа) – итога нет
	if got := extEventsRun(t, "Вид:StartChoice"); strings.Contains(got, "ДанныеВыбора") {
		t.Errorf("список не ставили – итог не нужен\n%.1500s", got)
	}
}
