// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): процессор компоновки без разрешения внешних функций и откуда его схема.
package rt_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
)

func TestDcsInits(t *testing.T) {
	const tail = "\n\tП = Новый ПроцессорКомпоновкиДанных;\n\tП.Инициализировать(М%s);\nКонецПроцедуры\n"
	proc := func(name, schema, args string) string {
		return "Процедура " + name + "(Пар)\n\tК = Новый КомпоновщикМакетаКомпоновкиДанных;\n\tМ = К.Выполнить(" + schema +
			", Пар);" + strings.Replace(tail, "%s", args, 1)
	}
	text := "Процедура Осн(Пар)\n\tОтчет = Отчеты.Ожидаемые.Создать();\n\tК = Новый КомпоновщикМакетаКомпоновкиДанных;\n" +
		"\tМ = К.Выполнить(Отчет.СхемаКомпоновкиДанных, Пар);" + strings.Replace(tail, "%s", "", 1) +
		proc("Разрешено", `ПолучитьОбщийМакет("Общий")`, ", , , Истина") +
		proc("Запрет", `ПолучитьОбщийМакет("Общий")`, ", , , Ложь") +
		proc("Выражением", `ПолучитьОбщийМакет("Общий")`, ", , , Флаг") +
		proc("Параметр", `Пар`, "") +
		proc("Менеджер", `Отчеты.Ожидаемые.ПолучитьМакет("Доп")`, ", Расшифровка") +
		proc("Свой", `ПолучитьМакет("Свой")`, "")
	ctx := base.NewModuleCtx("object", "Объект", []base.ModuleText{{Origin: "конфигурация", Text: text}}, "", false)
	ctx.Type, ctx.Obj = "Report", "Свой"
	var got []string
	for _, d := range rt.DcsInits(ctx) {
		got = append(got, d.Proc+":"+strconv.Itoa(d.Line)+" "+d.Type+"."+d.Obj+"."+d.Name+map[bool]string{true: " main"}[d.Main])
	}
	want := "Осн:6 Report.Ожидаемые. main; Запрет:18 CommonTemplate..Общий; Менеджер:36 Report.Ожидаемые.Доп; " +
		"Свой:42 Report.Свой.Свой"
	if g := strings.Join(got, "; "); g != want {
		t.Errorf("%q\nждали %q", g, want)
	}
}
