// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): управляемая блокировка данных – действием «Заблокировать» по элементу.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

func TestExtLock(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(mode, second string) string {
		return "Процедура ОбработкаПроведения(Отказ, Режим)\n\tБлокировка = Новый БлокировкаДанных;\n" +
			"\tЭлемент = Блокировка.Добавить(\"РегистрНакопления.Рег\");\n" +
			"\tЭлемент.Режим = РежимБлокировкиДанных." + mode + ";\n\tЭлемент.УстановитьЗначение(\"Вид\", \"Взнос\");\n" +
			second + "\tБлокировка.Заблокировать();\n\tДвижения.Рег.Записывать = Истина;\n" +
			"\tДвижение = Движения.Рег.Добавить();\n\tДвижение.Вид = \"Взнос\";\n\tДвижение.Сумма = 1;\nКонецПроцедуры\n"
	}
	const st = "\tЭлемент = Блокировка.Добавить(\"РегистрСведений.Св\");\n"
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", true, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"code", canon.O("op", "post"))
	run := func(a, b string) string {
		ra, err := Scenario(extMovesRepo(t, a), spec)
		if err != nil {
			t.Fatal(err)
		}
		rb, err := Scenario(extMovesRepo(t, b), spec)
		if err != nil {
			t.Fatal(err)
		}
		d, err := Compare(ra, rb, []string{"src/cf/Documents/Тест/Ext/ObjectModule.bsl"})
		if err != nil {
			t.Fatal(err)
		}
		return string(canon.Encode(mustGet(d, "changes")))
	}
	// убран второй элемент блокировки: его пространство больше не блокируется, первый – как был
	got := run(mod("Исключительный", st), mod("Исключительный", ""))
	if !strings.Contains(got, `Заблокировать «РегистрСведений.Св (Исключительный)»"],"a":"да","b":"нет"`) ||
		strings.Contains(got, "РегистрНакопления.Рег") {
		t.Errorf("нет убранного элемента блокировки\n%s", got)
	}
	// режим элемента сменился, поле – то же
	got = run(mod("Исключительный", ""), mod("Разделяемый", ""))
	if !strings.Contains(got, `Заблокировать «РегистрНакопления.Рег (Разделяемый; поля: Вид)»"],"a":"нет","b":"да"`) {
		t.Errorf("нет смены режима блокировки\n%s", got)
	}
	base.Ext = false
	if got = run(mod("Исключительный", st), mod("Исключительный", "")); strings.Contains(got, "Заблокировать") {
		t.Errorf("без Ext – как у порта\n%s", got)
	}
}
