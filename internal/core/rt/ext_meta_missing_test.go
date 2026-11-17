// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): обращение к объекту, значению перечисления и реквизиту, которых в конфигурации
// нет, – исключение на пути.
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// extMissingRun – прогон открытия формы extItemsArgs с модулем text; в каталоге – и перечисление Вид (значение Первое).
func extMissingRun(t *testing.T, text string) string {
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
				if cat[j].K == "objects" {
					cat[j].V = append(cat[j].V.(canon.Obj), canon.KV{K: "Enum.вид", V: "Вид"})
				}
			}
		}
	}
	a := startRunArgs(rt.NewShared(), args)
	a.EnumValues = func(name string) [][2]string {
		if name == "Вид" {
			return [][2]string{{"Первое", ""}}
		}
		return nil
	}
	var out string
	if err := base.CatchAny(func() {
		out = string(canon.Encode(startRunPlain(formcode.Run(a), base.NewDumper(nil))))
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestExtMetaMissing(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	const head = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n"
	const tail = "Элементы.Вид.Видимость = Ложь;\nКонецПроцедуры\n"
	cases := []struct {
		name, body, raise string // raise – имя в ошибке; "" – путь идёт дальше
	}{
		{"объекта нет", "А = Справочники.НетТакого.ПустаяСсылка();\n", "НетТакого"},
		{"объект есть", "А = Документы.Тест.ПустаяСсылка();\nБ = Перечисления.Вид.Первое;\n", ""},
		{"значения нет", "А = Перечисления.Вид.Второе;\n", "Второе"},
		{"внутри Попытка", "Попытка\nА = Перечисления.Вид.Второе;\nИсключение\nКонецПопытки;\n", ""},
		// имя вычислено, объект с ним есть у другого вида – ветка разбора по виду метаданных, не ошибка
		{"по имени, у другого вида", "А = РегистрыСведений[\"Тест\"];\n", ""},
		{"по имени, нет нигде", "А = РегистрыСведений[\"НетТакого\"];\n", "НетТакого"},
		{"через точку, у другого вида", "А = РегистрыСведений.Тест;\n", "Тест"},
	}
	for _, c := range cases {
		for _, ext := range []bool{true, false} {
			base.Ext = ext
			got := extMissingRun(t, head+c.body+tail)
			want := c.raise != "" && ext
			raised := strings.Contains(got, rt.NoItem)
			hidden := strings.Contains(got, `"visible":{"Вид":false`)
			if raised != want || hidden == want || want && !strings.Contains(got, rt.NoItem+" ("+c.raise+")") {
				t.Errorf("Ext=%v %s: ошибка %v, Вид скрыт %v, ждали ошибку %v\n%.600s", ext, c.name, raised, hidden, want, got)
			}
		}
	}
	// ЭтотОбъект.Имя в модуле объекта: реквизит, табличная часть, свойство платформы – есть; опечатка – исключение
	for _, c := range []struct {
		name, module string
		raise        bool
	}{
		{"реквизит объекта", "А = ЭтотОбъект.Артикул;\nБ = ЭтотОбъект.Состав;\nВ = ЭтотОбъект.Код;\n", false},
		{"реквизита нет", "А = ЭтотОбъект.Артикл;\n", true},
	} {
		for _, ext := range []bool{true, false} {
			base.Ext = ext
			got := extObjRun(t, "", c.module, "", []string{})
			if raised := strings.Contains(got, rt.NoItem+" (Артикл)"); raised != (c.raise && ext) {
				t.Errorf("Ext=%v %s: ошибка %v", ext, c.name, raised)
			}
		}
	}
}
