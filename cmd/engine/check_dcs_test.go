// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
)

// TestDraftDcs – правка убрала разрешение внешних функций у процессора компоновки, а параметр основной схемы отчёта
// зовёт общий модуль: находка на строке Инициализировать; вычисляемое поле (падает только при выводе), функция языка СКД,
// вызов внутри строки и модуль, которого нет, – нет.
func TestDraftDcs(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	const mod = "src/cf/CommonModules/Модели/Ext/Module.bsl"
	body := func(args string) string {
		return "Функция Платежи(Н) Экспорт\n\tОтчет = Отчеты.Ожидаемые.Создать();\n" +
			"\tК = Новый КомпоновщикМакетаКомпоновкиДанных;\n\tМ = К.Выполнить(Отчет.СхемаКомпоновкиДанных, Н);\n" +
			"\tП = Новый ПроцессорКомпоновкиДанных;\n\tП.Инициализировать(М" + args + ");\n\tВозврат П;\nКонецФункции\n"
	}
	schema := `<?xml version="1.0" encoding="UTF-8"?>
<DataCompositionSchema xmlns="http://v8.1c.ru/8.1/data-composition-system/schema">
	<calculatedField><dataPath>Остаток</dataPath><expression>Календари.Остаток(Сумма)</expression></calculatedField>
	<calculatedField><dataPath>Текст</dataPath><expression>"Календари.Нет(" + ВРег(Имя)</expression></calculatedField>
	<totalField><dataPath>Сумма</dataPath><expression>Сумма(Сумма)</expression></totalField>
	<parameter><name>Календарь</name><expression>Календари.Основной()</expression></parameter>
	<parameter><name>Период</name><expression>НетМодуля.Ф()</expression></parameter>
	<parameter><name>Строкой</name><expression>"Календари.Ф(" + ВРег("а")</expression></parameter>
</DataCompositionSchema>`
	openWith := func(m, schema string) *source.Repo {
		dir := t.TempDir()
		files := map[string]string{"_extensions_ordered.json": `[]`,
			"_catalog.json": `{"common": {"модели": "Модели", "календари": "Календари"}, "global": {}, ` +
				`"objects": {"Report.ожидаемые": "Ожидаемые"}}`,
			"files/src/cf/Configuration.xml": "<Configuration><ChildObjects>\n\t<CommonModule>Модели</CommonModule>\n" +
				"\t<CommonModule>Календари</CommonModule>\n\t<Report>Ожидаемые</Report>\n</ChildObjects></Configuration>",
			"files/src/cf/CommonModules/Модели.xml": `<MetaDataObject><CommonModule><Properties><Name>Модели</Name>` +
				`<Server>true</Server></Properties></CommonModule></MetaDataObject>`,
			"files/src/cf/Reports/Ожидаемые.xml": `<MetaDataObject><Report><Properties><Name>Ожидаемые</Name>` +
				`<MainDataCompositionSchema>Report.Ожидаемые.Template.Схема</MainDataCompositionSchema></Properties>` +
				`</Report></MetaDataObject>`,
			"files/src/cf/Reports/Ожидаемые/Templates/Схема/Ext/Template.xml": schema,
			"files/" + mod: m}
		for rel, text := range files {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		r := source.Open("test-repo", "abc", "src/cf", dir)
		r.Absent = func(string) bool { return true }
		localSearch(r, dir)
		return r
	}
	open := func(m string) *source.Repo { return openWith(m, schema) }
	pre := mod + ":6: Функция общего модуля в "
	post := ", Report.Ожидаемые.Схема), а Инициализировать в «Платежи» – без разрешения внешних функций (4-й параметр Истина)"
	for _, c := range []struct {
		name, args string
		want       []string
	}{
		{"без разрешения", "", []string{pre + "параметре схемы компоновки «Календарь» (Календари.Основной" + post}},
		{"Ложь", ", , , Ложь", []string{pre + "параметре схемы компоновки «Календарь» (Календари.Основной" + post}},
		{"с разрешением", ", , , Истина", nil},
		{"две процедуры", "+", []string{pre + "параметре схемы компоновки «Календарь» (Календари.Основной" + post,
			mod + ":14: Функция общего модуля в параметре схемы компоновки «Календарь» (Календари.Основной" +
				strings.Replace(post, "Платежи", "Остатки", 1)}},
	} {
		newMod := body(c.args)
		if c.args == "+" { // та же схема без разрешения в двух процедурах – строка на каждую
			newMod = body("") + strings.Replace(body(""), "Платежи", "Остатки", 1)
		}
		got, err := draftQueriesGone(open(body(", , , Истина")), open(newMod), map[string]string{mod: newMod}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s:\n%s\nнужно:\n%s", c.name, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
	}
	// правка только схемы: параметр с общим модулем добавлен, модуль вне правки компонует её без разрешения
	const tpl = "src/cf/Reports/Ожидаемые/Templates/Схема/Ext/Template.xml"
	plain := strings.Replace(schema, "<parameter><name>Календарь</name><expression>Календари.Основной()</expression>"+
		"</parameter>", "", 1)
	got, err := draftQueriesGone(openWith(body(""), plain), openWith(body(""), schema), map[string]string{tpl: schema},
		nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := pre + "параметре схемы компоновки «Календарь» (Календари.Основной" + post + qOthersMark
	if strings.Join(got, "\n") != want {
		t.Errorf("правка схемы:\n%s\nнужно:\n%s", strings.Join(got, "\n"), want)
	}
	got, err = draftQueriesGone(openWith(body(""), schema), openWith(body(""), schema), map[string]string{tpl: schema},
		nil, nil)
	if err != nil || len(got) != 0 {
		t.Errorf("схема без новых функций: %v %v", got, err)
	}
}
