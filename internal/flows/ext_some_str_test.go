// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): строка с известным непустым текстом заполнена, даже если часть её неизвестна.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Предупреждение по строкам выборки (T8): шаблон с Формат и ссылкой «заполнено» – текст неизвестен, но не пуст.
func TestExtSomeStr(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	head := "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n"
	body := "\tЗапрос = Новый Запрос(\"ВЫБРАТЬ Т.Номер КАК Номер ИЗ Документ.Тест КАК Т\");\n" +
		"\tВыборка = Запрос.Выполнить().Выбрать();\n\tМ = Новый Массив;\n" +
		"\tПока Выборка.Следующий() Цикл\n" +
		"\t\tМ.Добавить(СтрШаблон(\"Получатель %1, сумма %2\", Выборка.Контрагент, Формат(Выборка.Сумма, \"ЧДЦ=2\")));\n" +
		"\tКонецЦикла;\n\tТекст = СтрСоединить(М, Символы.ПС);\n" +
		"\tЕсли Не ПустаяСтрока(Текст) Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\n"
	before, after := extFormWitRepo(t, head+"КонецПроцедуры\n"), extFormWitRepo(t, head+body+"КонецПроцедуры\n")
	key := func(s string) string {
		x, err := bsl.Expression(s)
		if err != nil {
			t.Fatal(err)
		}
		return bsl.ExprKey(x)
	}
	vals := canon.Obj{{K: key("Выборка.Следующий()"), V: true}, {K: key("Выборка.Контрагент"), V: "заполнено"},
		{K: key("Выборка.Сумма"), V: 1000}}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"assume", []any{canon.O("module", []any{"form", "", "модуль формы"}, "values", vals)})
	for _, c := range []struct {
		ext  bool
		want string
	}{
		{true, "видимость: нет → Ложь ("},
		{false, "видимость: нет → неизвестно"}, // порт: строка с неизвестной частью неизвестна целиком
	} {
		base.Ext = c.ext
		text, _, err := Check(before, after, nil, spec, "проба", CheckOpts{Impact: true})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(text, c.want) {
			t.Errorf("Ext=%v: ждали «%s»:\n%s", c.ext, c.want, text)
		}
	}
}
