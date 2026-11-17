// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): вызов процедуры общего модуля, которой у него нет или она не экспортная.
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// extCmodRun – открытие формы (extItemsArgs) с модулем формы text; общий модуль Подписки – с текстом cmod, Другой –
// без текста (не прочитан).
func extCmodRun(t *testing.T, text, cmod string) string {
	t.Helper()
	v, err := canon.Parse([]byte(extItemsArgs))
	if err != nil {
		t.Fatal(err)
	}
	args := v.(canon.Obj)
	for i := range args {
		switch args[i].K {
		case "modules":
			args[i].V = []any{[]any{"конфигурация", text}}
		case "catalog":
			cat := args[i].V.(canon.Obj)
			for j := range cat {
				if cat[j].K == "common" {
					cat[j].V = canon.O("подписки", "Подписки", "другой", "Другой")
				}
			}
		case "asked":
			asked := args[i].V.(canon.Obj)
			for j := range asked {
				if asked[j].K == "loader" {
					asked[j].V = []any{[]any{"common", nil, "Подписки", []any{[]any{"конфигурация", cmod}}}}
				}
			}
		}
	}
	return string(canon.Encode(startRunCase(args)))
}

func TestExtNoMethod(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	const head = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n"
	const tail = "Элементы.Вид.Видимость = Ложь;\nКонецПроцедуры\n"
	const cmod = "Процедура Есть() Экспорт\nКонецПроцедуры\n\nПроцедура Внутренняя()\nКонецПроцедуры\n"
	cases := []struct {
		name, body string
		raise      bool
	}{
		{"нет процедуры", "Подписки.НетТакой();\n", true},
		{"не экспортная", "А = Подписки.Внутренняя();\n", true},
		{"экспортная", "Подписки.Есть();\n", false},
		{"модуль не прочитан", "Другой.Что();\n", false},
		{"в Попытка", "Попытка\nПодписки.НетТакой();\nИсключение\nКонецПопытки;\n", false},
	}
	for _, ext := range []bool{true, false} {
		base.Ext = ext
		for _, c := range cases {
			got := extCmodRun(t, head+c.body+tail, cmod)
			raised := strings.Contains(got, rt.NoMethod)
			hidden := strings.Contains(got, `"visible":{"Вид":false`)
			if w := c.raise && ext; raised != w || hidden == w {
				t.Errorf("Ext=%v %s: ошибка %v, Вид скрыт %v, ждали ошибку %v\n%.600s", ext, c.name, raised, hidden, w, got)
			}
		}
	}
	base.Ext = true
	if got := extCmodRun(t, head+"Подписки.НетТакой();\n"+tail, cmod); !strings.Contains(got, rt.NoMethod+" (НетТакой)") {
		t.Errorf("имя – как в коде:\n%.600s", got)
	}
}
