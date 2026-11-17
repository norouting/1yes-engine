// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): модуль с вызовом неизвестного имени платформа не компилирует.
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// extCompileRun – прогон открытия формы (extItemsArgs) с модулем text и экспортной процедурой глобального общего
// модуля «ГлобальнаяПроцедура» в каталоге → итог целиком.
func extCompileRun(t *testing.T, text string) string {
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
				if cat[j].K == "global" {
					cat[j].V = canon.Obj{{K: "глобальнаяпроцедура", V: "Глоб"}}
				}
			}
		}
	}
	return string(canon.Encode(startRunCase(args)))
}

func TestExtCompile(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	const open = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\nЭлементы.Вид.Видимость = Ложь;\n" +
		"КонецПроцедуры\n\n"
	cases := []struct {
		name, text string
		raise      bool // форма не открывается: модуль не компилируется
	}{
		{"нет процедуры", "&НаКлиенте\nПроцедура ТаблицаВыбор(Элемент)\nНетТакой(Элемент);\nКонецПроцедуры\n", true},
		{"функция в выражении", "&НаКлиенте\nПроцедура П()\nА = 1 + НетТакой(2);\nКонецПроцедуры\n", true},
		{"функция платформы", "&НаКлиенте\nПроцедура П()\nСообщить(СтрШаблон(\"%1\", 1));\nКонецПроцедуры\n", false},
		{"метод формы", "&НаКлиенте\nПроцедура П()\nПоказатьВыборИзСписка(Неопределено, Новый СписокЗначений);\n" +
			"КонецПроцедуры\n", false},
		{"процедура модуля", "&НаКлиенте\nПроцедура П()\nЕщё(1);\nКонецПроцедуры\n&НаКлиенте\nПроцедура Ещё(Х)\nКонецПроцедуры\n",
			false},
		{"глобальный общий модуль", "&НаКлиенте\nПроцедура П()\nГлобальнаяПроцедура();\nКонецПроцедуры\n", false},
		{"неразрывный пробел", "&НаКлиенте\nПроцедура П()\nЕщё();\n КонецПроцедуры\n&НаКлиенте\nПроцедура Ещё()\n" +
			"КонецПроцедуры\n", false},
		{"имя на строке после «Функция»", "&НаКлиенте\nПроцедура П()\nА = Ещё();\nКонецПроцедуры\n&НаКлиенте\nФункция\n\tЕщё()\n" +
			"Возврат 1;\nКонецФункции\n", false},
		{"#Если внутри", "&НаКлиенте\nПроцедура П()\n#Если ВебКлиент Тогда\nНетТакой();\n#КонецЕсли\nКонецПроцедуры\n", false},
		{"#Если вокруг", "#Если Клиент Тогда\n&НаКлиенте\nПроцедура П()\nНетТакой();\nКонецПроцедуры\n#КонецЕсли\n", false},
	}
	for _, ext := range []bool{true, false} {
		base.Ext = ext
		for _, c := range cases {
			got := extCompileRun(t, open+c.text)
			raised := strings.Contains(got, rt.NotDefined)
			hidden := strings.Contains(got, `"visible":{"Вид":false`)
			if want := c.raise && ext; raised != want || hidden == want {
				t.Errorf("Ext=%v %s: ошибка %v, Вид скрыт %v, ждали ошибку %v\n%.600s", ext, c.name, raised, hidden, want, got)
			}
		}
	}
	base.Ext = true
	got := extCompileRun(t, open+"&НаКлиенте\nПроцедура П()\nКУ_НетТакой(1);\nКонецПроцедуры\n")
	if !strings.Contains(got, rt.NotDefined+" (КУ_НетТакой)") {
		t.Errorf("имя – как в коде:\n%.600s", got)
	}
}
