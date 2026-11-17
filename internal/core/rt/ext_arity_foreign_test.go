// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): число аргументов вызова экспортной процедуры общего модуля и модуля менеджера.
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/py"
)

func TestArityCalls(t *testing.T) {
	mod := func(kind, name, text string) *base.ModuleCtx {
		return base.NewModuleCtx(kind, name, []base.ModuleText{{Origin: "конфигурация", Text: text}}, "", false)
	}
	cm := mod("common", "Общий", "Процедура Ф(А, Б = 1) Экспорт\nКонецПроцедуры\n\nПроцедура Своя(А)\nКонецПроцедуры\n")
	mgr := mod("manager", "Catalogs/Товары", "Функция Пересчитать(А) Экспорт\n\tВозврат 1;\nКонецФункции\n")
	common := py.NewDict[string, string]()
	common.Set("общий", "Общий")
	for _, c := range []struct{ name, body, want string }{
		{"много", "Общий.Ф(1, 2, 3);", "Общий.Ф: " + rt.TooMany},
		{"мало", "Общий.Ф();", "Общий.Ф: " + rt.NotEnough},
		{"подходит", "Общий.Ф(1);\nОбщий.Ф(, 2);", ""},
		{"не экспортная", "Общий.Своя();", ""},
		{"менеджер много", "А = Справочники.Товары.Пересчитать(1, 2);", "Справочники.Товары.Пересчитать: " + rt.TooMany},
		{"менеджер мало", "А = Справочники.Товары.Пересчитать();", "Справочники.Товары.Пересчитать: " + rt.NotEnough},
		{"менеджер платформы", "А = Справочники.Товары.НайтиПоКоду(1, 2, 3, 4, 5);", ""},
		{"имя модуля – переменная", "Общий = 1;\nОбщий.Ф();", ""},
	} {
		ctx := mod("common", "Вызов", "Процедура П() Экспорт\n\t"+strings.ReplaceAll(c.body, "\n", "\n\t")+
			"\nКонецПроцедуры\n")
		var got []string
		for _, u := range rt.ArityCalls(ctx, common, nil, func(m string) *base.ModuleCtx {
			if m == "общий" {
				return cm
			}
			return nil
		}, func(typ, name string) *base.ModuleCtx {
			if typ == "Catalog" && name == "Товары" {
				return mgr
			}
			return nil
		}) {
			got = append(got, u.Name)
		}
		if g := strings.Join(got, "; "); g != c.want {
			t.Errorf("%s: %q, ждали %q", c.name, g, c.want)
		}
	}
}

// На пути: общий модуль Подписки (extCmodRun) – Есть(А, Б = 1); менеджер Товары (extObjRunStale) – Пересчитать() и
// Два(А, Б = 1).
func TestExtForeignArity(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	const head = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n"
	const tail = "Элементы.Вид.Видимость = Ложь;\nКонецПроцедуры\n"
	const cmod = "Процедура Есть(А, Б = 1) Экспорт\nКонецПроцедуры\n"
	const mgr = "КонецПроцедуры\n\nПроцедура Два(А, Б = 1) Экспорт\n"
	for _, c := range []struct {
		name, body, raise string
		manager           bool
		stale             map[string]bool
	}{
		{"общий, лишний", "Подписки.Есть(1, 2, 3);\n", rt.TooMany, false, nil},
		{"общий, не хватает", "Подписки.Есть();\n", rt.NotEnough, false, nil},
		{"общий, пустая позиция сверх", "Подписки.Есть(, , );\n", rt.TooMany, false, nil},
		{"общий, подходит", "Подписки.Есть(1);\nПодписки.Есть(, 2);\n", "", false, nil},
		{"общий, в Попытка", "Попытка\nПодписки.Есть();\nИсключение\nКонецПопытки;\n", "", false, nil},
		{"менеджер, лишний", "Справочники.Товары.Пересчитать(1);\n", rt.TooMany, true, nil},
		{"менеджер, не хватает", "Справочники.Товары.Два();\n", rt.NotEnough, true, nil},
		{"менеджер, подходит", "Справочники.Товары.Два(1, 2);\n", "", true, nil},
		{"менеджер, объект ветки", "Справочники.Товары.Два();\n", "", true, map[string]bool{"catalog.товары": true}},
	} {
		for _, ext := range []bool{true, false} {
			base.Ext = ext
			var got string
			if c.manager {
				got = extObjRunStale(t, "", c.body, mgr, []string{"ОбластьДанных"}, nil, c.stale)
			} else {
				got = extCmodRun(t, head+c.body+tail, cmod)
			}
			for _, text := range []string{rt.TooMany, rt.NotEnough} {
				want := ext && c.raise == text
				if raised := strings.Contains(got, `"`+text+`"`); raised != want {
					t.Errorf("Ext=%v %s: «%s» %v, ждали %v\n%.600s", ext, c.name, text, raised, want, got)
				}
			}
		}
	}
}
