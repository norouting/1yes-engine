// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): продолжение диалога – процедура описания оповещения, переданного в вызов,
// которого исполнитель не исполняет, – исполняется (прогоны flows).
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

// extNotifyRun – открытие формы с телом ПриОткрытии body (диалоги – клиентские: в серверной процедуре 1С модуль не
// компилирует) и процедурой Продолжение(Результат, Параметры), которая скрывает поле Вид; exact – прогон flows.
func extNotifyRun(t *testing.T, body, cont string, exact bool) string {
	t.Helper()
	v, err := canon.Parse([]byte(extItemsArgs))
	if err != nil {
		t.Fatal(err)
	}
	text := "&НаКлиенте\nПроцедура ПриОткрытии(Отказ)\n" + body + "КонецПроцедуры\n\n" +
		"&НаКлиенте\nПроцедура Продолжение(Результат, ДополнительныеПараметры) Экспорт\n" + cont +
		"Элементы.Вид.Видимость = Ложь;\nКонецПроцедуры\n"
	args := v.(canon.Obj)
	for i := range args {
		switch args[i].K {
		case "modules":
			args[i].V = []any{[]any{"конфигурация", text}}
		case "exact":
			args[i].V = exact
		case "xml":
			args[i].V = strings.Replace(args[i].V.(string), `<Event name="OnCreateAtServer">ПриСозданииНаСервере</Event>`,
				`<Event name="OnOpen">ПриОткрытии</Event>`, 1)
		}
	}
	return string(canon.Encode(startRunCase(args)))
}

func TestExtNotify(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	const nd = "Новый ОписаниеОповещения(\"Продолжение\", ЭтотОбъект)"
	cases := []struct{ name, body, cont string }{
		{"вопрос", "ПоказатьВопрос(" + nd + ", \"Скрыть?\", РежимДиалогаВопрос.ДаНет);\n", ""},
		{"форма с оповещением о закрытии", "ОткрытьФорму(\"ОбщаяФорма.Выбор\", , ЭтотОбъект, , , , " + nd + ");\n", ""},
		{"ввод числа (вызов, которого исполнитель не знает)", "ПоказатьВводЧисла(" + nd + ", 0, \"Сколько?\");\n", ""},
		{"оповещение в переменной", "Оповещение = " + nd + ";\nПоказатьПредупреждение(Оповещение, \"Готово\");\n", ""},
		// продолжение снова спрашивает себя – глубина ограничена, прогон завершается
		{"цепочка", "ПоказатьВопрос(" + nd + ", \"?\", РежимДиалогаВопрос.ДаНет);\n",
			"ПоказатьВопрос(" + nd + ", \"?\", РежимДиалогаВопрос.ДаНет);\n"},
	}
	hidden := `"visible":{"Вид":false`
	for _, c := range cases {
		base.Ext = true
		if got := extNotifyRun(t, c.body, c.cont, true); !strings.Contains(got, hidden) {
			t.Errorf("%s: продолжение не исполнено\n%.600s", c.name, got)
		}
		if got := extNotifyRun(t, c.body, c.cont, false); strings.Contains(got, hidden) {
			t.Errorf("%s: продолжение исполнено вне прогона flows\n%.600s", c.name, got)
		}
		base.Ext = false
		if got := extNotifyRun(t, c.body, c.cont, true); strings.Contains(got, hidden) {
			t.Errorf("%s: продолжение исполнено без Ext\n%.600s", c.name, got)
		}
	}
	// описание без процедуры в модуле – ничего не исполняется
	base.Ext = true
	if got := extNotifyRun(t, "ПоказатьВопрос(Новый ОписаниеОповещения(\"Нет\", ЭтотОбъект), \"?\");\n", "", true); strings.Contains(got, hidden) {
		t.Errorf("исполнено без процедуры\n%.600s", got)
	}
}
