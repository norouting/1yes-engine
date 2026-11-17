// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go) Имя объекта конфигурации, которого нет, вне менеджеров видов (check_conf_names.go).
package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
)

// Судим: константу и параметр сеанса через менеджер, объект коллекции Метаданные, функциональную опцию, роль и роли БСП
// строкой – имени нет; одно имя – одна строка. Не судим: имя есть, метод менеджера, склейку, ОбщийМодуль БСП, проверку
// литералом, тело Попытка, процедуру с проверкой подсистемы и процедуру, которую она зовёт, процедуру с Выполнить и с
// Перейти, Константы – переменная, имя, которое модуль держит строкой.
func TestModuleConfNameErrs(t *testing.T) {
	have := map[string]bool{"Constants.Валюта": true, "Roles.ПолныеПрава": true, "FunctionalOptions.ИспользоватьСклады": true,
		"CommonModules.ОбщегоНазначения": true, "SessionParameters.ТекущийПользователь": true}
	c := qConf{conf: func(dir, name string) bool { return have[dir+"."+name] }}
	lines := []string{
		"Процедура Проверка()",
		"\tА = Константы.Валюта.Получить() + Константы.ВалютаУчета.Получить(); // ошибка",
		"\tБ = ПараметрыСеанса.ТекущийПользователь;",
		"\tВ = ПараметрыСеанса.ТекущаяОрганизация; // ошибка",
		"\tЕсли ПолучитьФункциональнуюОпцию(\"ИспользоватьСклады\") Тогда КонецЕсли;",
		"\tЕсли ПолучитьФункциональнуюОпцию(\"ИспользоватьСкладь\") Тогда КонецЕсли; // ошибка",
		"\tЕсли РольДоступна(\"ПолныеПрава\") Или РольДоступна(\"Бухгалтер\") Тогда КонецЕсли; // ошибка",
		"\tЕсли Пользователи.РолиДоступны(\"ПолныеПрава, Кассир\") Тогда КонецЕсли; // ошибка",
		"\tМ = ОбщегоНазначения.ОбщийМодуль(\"ОбщегоНазначения\");",
		"\tМ = ОбщегоНазначения.ОбщийМодуль(\"ЗарплатаКадры\");",
		"\tМ = ОбщегоНазначения.ОбщийМодуль(\"Справочники.Склады\");",
		"\tР = Метаданные.Роли.Кладовщик; // ошибка",
		"\tР = Метаданные.Роли.Кладовщик;",
		"\tЕсли РольДоступна(\"Пре\" + \"фикс\") Тогда КонецЕсли;",
		"\tП = ПараметрыСеанса.Установить();",
		"\tЛ = Константы.CRM_Валюта; // ошибка",
		"\tС.Вставить(\"НеОтправлять\", Константы.НеОтправлять.Получить()); // ошибка",
		"КонецПроцедуры",
		"Процедура Проверено()",
		"\tЕсли Метаданные.Константы.Найти(\"Курс\") <> Неопределено Тогда А = Константы.Курс.Получить(); КонецЕсли;",
		"\tПопытка",
		"\t\tЕсли РольДоступна(\"Нет\") Тогда КонецЕсли;",
		"\tИсключение",
		"\tКонецПопытки;",
		"КонецПроцедуры",
		"Процедура Подсистема()",
		"\tЕсли ОбщегоНазначения.ПодсистемаСуществует(\"Зарплата\") Тогда",
		"\t\tА = Константы.ЗарплатаВид.Получить();",
		"\t\tЗаполнить();",
		"\tКонецЕсли;",
		"КонецПроцедуры",
		"Процедура Заполнить()",
		"\tА = Константы.ЗарплатаВалюта.Получить();",
		"КонецПроцедуры",
		"Процедура Динамика()",
		"\tВыполнить(\"А = 1\");",
		"\tА = Константы.Динамика.Получить();",
		"КонецПроцедуры",
		"Функция ЕстьКонстанта()",
		"\tИмя = \"Внешняя\";",
		"\tВозврат Метаданные.Константы.Найти(Имя) <> Неопределено;",
		"КонецФункции",
		"Функция Внешняя()",
		"\tВозврат Константы.Внешняя.Получить();",
		"КонецФункции",
		"Процедура Своя2()",
		"\tЕсли ЕстьМетаданные(\"ПараметрыСеанса.Пользователь\") Тогда А = ПараметрыСеанса.Пользователь; КонецЕсли;",
		"\tЕсли РольСуществует(\"Аудитор\") И РольДоступна(\"Аудитор\") Тогда КонецЕсли;",
		"КонецПроцедуры",
		"Процедура Запутанная()",
		"\t~1: Если 0 <> 1 Тогда Перейти ~2; КонецЕсли; А = Константы.Мусор.Получить();",
		"\t~2:",
		"КонецПроцедуры",
		"Процедура Своя(Константы)",
		"\tА = Константы.Курс;",
		"КонецПроцедуры",
	}
	var want []int
	for i, ln := range lines {
		if strings.Contains(ln, "// ошибка") {
			want = append(want, i+1)
		}
	}
	errs := moduleConfNameErrs(strings.Join(lines, "\n"), c)
	var got []int
	for _, e := range errs {
		got = append(got, e.line)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("строки %v, нужно %v: %v", got, want, errs)
	}
	for i, m := range []string{
		"Поле объекта не обнаружено («Константы.ВалютаУчета»): константы «ВалютаУчета» нет ни в конфигурации, ни в " +
			"расширениях",
		"Поле объекта не обнаружено («ПараметрыСеанса.ТекущаяОрганизация»): параметра сеанса «ТекущаяОрганизация» нет ни " +
			"в конфигурации, ни в расширениях",
		"Ошибка при вызове метода контекста (ПолучитьФункциональнуюОпцию): функциональной опции «ИспользоватьСкладь» нет " +
			"ни в конфигурации, ни в расширениях – «Функциональная опция не найдена»",
		"Ошибка при вызове метода контекста (РольДоступна): роли «Бухгалтер» нет ни в конфигурации, ни в расширениях – " +
			"«Неверное значение параметра (номер параметра '1')»",
		"Ошибка при вызове метода контекста (РольДоступна) (Пользователи.РолиДоступны): роли «Кассир» нет ни в " +
			"конфигурации, ни в расширениях – у полноправного пользователя не проявится",
		"Поле объекта не обнаружено («Метаданные.Роли.Кладовщик»): роли «Кладовщик» нет ни в конфигурации, ни в расширениях",
		"Поле объекта не обнаружено («Константы.CRM_Валюта»): константы «CRM_Валюта» нет ни в конфигурации, ни в " +
			"расширениях",
		"Поле объекта не обнаружено («Константы.НеОтправлять»): константы «НеОтправлять» нет ни в конфигурации, ни в " +
			"расширениях",
	} {
		if errs[i].text != m {
			t.Errorf("%q\nнужно %q", errs[i].text, m)
		}
	}
	if errs := moduleConfNameErrs(strings.Join(lines, "\n"), qConf{}); len(errs) != 0 {
		t.Errorf("без состава: %v", errs)
	}
	// запутанный код: процедуры слиты в строку, Перейти вне распознанных процедур
	mixed := "&НаСервере Процедура А() ~1: Если 0 = 1 Тогда Перейти ~2; КонецЕсли;\n" +
		"~2: Б = Константы.Мусор.Получить(); КонецПроцедуры &НаКлиенте Процедура В() КонецПроцедуры"
	if errs := moduleConfNameErrs(strings.ReplaceAll(mixed, "Перейти ~2;", ""), c); len(errs) != 1 {
		t.Errorf("без Перейти: %v", errs)
	}
	if errs := moduleConfNameErrs(mixed, c); len(errs) != 0 {
		t.Errorf("запутанный код: %v", errs)
	}
}

// TestExtConfNameScan – кеши корпусов ENGINE_CONF_NAME_SCAN (ENGINE_HOME/src/<репо>/<коммит> через запятую; только на
// сервере): все модули (с расширениями) – «НАЙДЕНО путь:строка: ошибка» moduleConfNameErrs.
func TestExtConfNameScan(t *testing.T) {
	roots := os.Getenv("ENGINE_CONF_NAME_SCAN")
	if roots == "" {
		t.Skip("ENGINE_CONF_NAME_SCAN не задан")
	}
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	for _, dir := range strings.Split(roots, ",") {
		r := source.Open("scan", filepath.Base(dir), "src/cf", dir)
		r.Absent = func(string) bool { return true }
		if _, err := r.Catalog(); err != nil {
			t.Fatal(err)
		}
		c := qConf{conf: confHas(r)}
		files := filepath.Join(dir, "files", "src")
		mods, found := 0, 0
		err := filepath.WalkDir(files, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".bsl") {
				return nil
			}
			rel, _ := filepath.Rel(files, p)
			b, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			mods++
			for _, e := range moduleConfNameErrs(strings.TrimPrefix(string(b), "\ufeff"), c) {
				found++
				fmt.Printf("НАЙДЕНО %s:%d: %s\n", filepath.ToSlash(rel), e.line, e.text)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("КОРПУС %s: модулей %d, найдено %d\n", filepath.Base(filepath.Dir(dir)), mods, found)
	}
}

// Правка убрала роль из состава конфигурации (Configuration.xml), общий модуль не трогала: его РольДоступна("Роль") –
// новая ошибка модуля вне правки; роль, которую правка оставила, – нет.
func TestDraftConfNameGone(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	const (
		conf = "src/cf/Configuration.xml"
		mod  = "src/cf/CommonModules/Права/Ext/Module.bsl"
	)
	xml := func(roles ...string) string {
		items := "\t<CommonModule>Права</CommonModule>\n"
		for _, r := range roles {
			items += "\t<Role>" + r + "</Role>\n"
		}
		return "<Configuration><Properties><Name>Конф</Name></Properties><ChildObjects>\n" + items +
			"</ChildObjects></Configuration>"
	}
	code := "Функция Можно() Экспорт\n\tВозврат РольДоступна(\"Кладовщик\") Или РольДоступна(\"Кассир\");\n" +
		"КонецФункции\n"
	open := func(x string) *source.Repo {
		dir := t.TempDir()
		files := map[string]string{"_extensions_ordered.json": `[]`,
			"_catalog.json": `{"common": {"права": "Права"}, "global": {}, "objects": {}}`,
			"files/" + conf: x, "files/" + mod: code}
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
	after := xml("Кассир")
	got, err := draftQueriesGone(open(xml("Кладовщик", "Кассир")), open(after), map[string]string{conf: after}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := mod + ":2: Ошибка при вызове метода контекста (РольДоступна): роли «Кладовщик» нет ни в конфигурации, ни " +
		"в расширениях – «Неверное значение параметра (номер параметра '1')»" + qOthersMark
	if strings.Join(got, "\n") != want {
		t.Errorf("%s\nнужно:\n%s", strings.Join(got, "\n"), want)
	}
}
