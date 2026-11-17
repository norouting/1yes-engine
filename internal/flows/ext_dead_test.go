// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package flows

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtDead – своё (только Go, base.Ext): новая процедура общего модуля, которую ничто не зовёт (ни вызова, ни имени
// строкой в модулях правки, ни в остальной конфигурации), – в «dead»; зарегистрированная строкой, вызванная другим
// модулем и прежняя – нет. Кеш коммита и поиск – без сети.
func TestExtDead(t *testing.T) {
	dir := t.TempDir()
	const path = "src/cf/CommonModules/Обн/Ext/Module.bsl"
	const before = "Процедура ПриДобавленииОбработчиков(Обработчики) Экспорт\n" +
		"\tОбработчик = Обработчики.Добавить();\n\tОбработчик.Процедура = \"Обн.ПерейтиНаВерсию_1\";\nКонецПроцедуры\n\n" +
		"Процедура ПерейтиНаВерсию_1() Экспорт\nКонецПроцедуры\n"
	after := strings.Replace(before, "КонецПроцедуры\n\n", "\tОбработчик = Обработчики.Добавить();\n"+
		"\tОбработчик.Процедура = \"Обн.Зарегистрированная\";\n\t// Обн.ВКомментарии\n\tПерейтиНаВерсию_21();\n"+
		"КонецПроцедуры\n\n", 1) +
		"\nПроцедура ПерейтиНаВерсию_1() Экспорт\n\tА = 1;\nКонецПроцедуры\n" + // прежняя, изменена
		"\n#Область ПерейтиНаВерсию_2\nПроцедура ПерейтиНаВерсию_2() Экспорт\nКонецПроцедуры\n#КонецОбласти\n" + // не зарегистрирована (в графе – позже, в этом же модуле)
		"\nПроцедура Зарегистрированная() Экспорт\nКонецПроцедуры\n" +
		"\nПроцедура ВКомментарии() Экспорт\nКонецПроцедуры\n" +
		"\nПроцедура Сама() Экспорт\n\tСама();\nКонецПроцедуры\n" +
		"\nПроцедура ВызываемаяИзвне() Экспорт\nКонецПроцедуры\n" +
		"\nПроцедура Однофамилец() Экспорт\nКонецПроцедуры\n" + // в чужом модуле – только своя процедура с тем же именем
		"\nПроцедура ПерейтиНаВерсию_21() Экспорт\nКонецПроцедуры\n"
	after = strings.Replace(after, "Процедура ПерейтиНаВерсию_1() Экспорт\nКонецПроцедуры\n", "", 1)
	cache := filepath.Join(dir, "files", path)
	if err := os.MkdirAll(filepath.Dir(cache), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cache, []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	hits := map[string][]any{ // поиск по коду графа: запрос → места
		"ПриДобавленииОбработчиков": {canon.O("file_path", "src/cf/CommonModules/Бсп/Ext/Module.bsl", "line", 5, "text", "Модуль.ПриДобавленииОбработчиков(Обработчики);")},
		"ВызываемаяИзвне":           {canon.O("file_path", "src/cf/CommonModules/Другой/Ext/Module.bsl", "line", 3, "text", "Обн.ВызываемаяИзвне();")},
		"ПерейтиНаВерсию_2":         {canon.O("file_path", path, "line", 9, "text", "Обработчик.Процедура = \"Обн.ПерейтиНаВерсию_2\";")},
		"Однофамилец": {canon.O("file_path", "src/cf/CommonModules/Другой/Ext/Module.bsl", "line", 7, "text", "\tОднофамилец();"),
			canon.O("file_path", "src/cf/CommonModules/Другой/Ext/Module.bsl", "line", 9, "text", "Функции.Однофамилец(); // Обн.Однофамилец()")},
		"Первая": {canon.O("file_path", "src/cf/CommonModules/Другой/Ext/Module.bsl", "line", 3, "text", "А = Функции2.Первая();")},
		"Вторая": {canon.O("file_path", "src/cf/CommonModules/Другой/Ext/Module.bsl", "line", 4, "text", "Функция Вторая() Экспорт")},
		// имя модуля: обычное обращение (регистрация строкой без скобки) и только текст алгоритма в строке
		"Обн": {canon.O("file_path", "src/cf/CommonModules/Бсп/Ext/Module.bsl", "line", 2, "text", "Модули.Добавить(\"Обн\");")},
		"Алгоритмы": {canon.O("file_path", "src/cf/CommonModules/Другой/Ext/Module.bsl", "line", 5,
			"text", "Текст = \"Результат = Алгоритмы.Старая(Параметры)\"; // Алгоритмы.Старая()")},
		// действие команды формы ставит код библиотеки
		"Подключаемый_Команда": {canon.O("file_path", "src/cf/CommonModules/Бсп/Ext/Module.bsl", "line", 9,
			"text", "\tКоманда.Действие = \"Подключаемый_Команда\";")},
	}
	catalog := `{"common": {"обн": "Обн", "другой": "Другой", "функции": "Функции", "функции2": "Функции2", "бсп": "Бсп"}, ` +
		`"global": {}, "objects": {}}`
	if err := os.WriteFile(filepath.Join(dir, "_catalog.json"), []byte(catalog), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := source.Open("test-repo", "abc", "src/cf", dir)
	repo.Absent = func(string) bool { return true }
	repo.Call = func(method, url string, body any, _ time.Duration, _ int) (int, []byte, error) {
		q := pstr(get(body.(canon.Obj), "query"))
		ms := hits[q]
		if ms == nil || !strings.HasSuffix(pstr(get(body.(canon.Obj), "path_glob")), ".bsl") ||
			strings.HasPrefix(pstr(get(body.(canon.Obj), "path_glob")), "cfe") {
			ms = []any{}
		}
		return 200, canon.Encode(canon.O("matches", ms, "total", len(ms), "commit_sha", "abc")), nil
	}
	// модуль пользовательских функций: прежние экспортные нигде не названы (их зовут по именам из данных) – новая без
	// вызова не находка
	const fpath = "src/cf/CommonModules/Функции/Ext/Module.bsl"
	const fbefore = "Функция Первая() Экспорт\nКонецФункции\n\nФункция Вторая() Экспорт\nКонецФункции\n\n" +
		"Функция Третья() Экспорт\nКонецФункции\n"
	fcache := filepath.Join(dir, "files", fpath)
	if err := os.MkdirAll(filepath.Dir(fcache), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fcache, []byte(fbefore), 0o644); err != nil {
		t.Fatal(err)
	}
	// модуль, который чужой код называет только текстом алгоритма в строке (Выполнить): новая без вызова не находка
	const tpath = "src/cf/CommonModules/Алгоритмы/Ext/Module.bsl"
	const tbefore = "Функция Старая(П) Экспорт\nКонецФункции\n"
	tcache := filepath.Join(dir, "files", tpath)
	if err := os.MkdirAll(filepath.Dir(tcache), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tcache, []byte(tbefore), 0o644); err != nil {
		t.Fatal(err)
	}
	// модуль формы: неэкспортная процедура без вызова и не назначенная формой – находка
	const mpath = "src/cf/Documents/Док/Forms/Форма/Ext/Form/Module.bsl"
	const mbefore = "&НаКлиенте\nПроцедура ПриОткрытии(Отказ)\nКонецПроцедуры\n"
	for p, text := range map[string]string{mpath: mbefore, "src/cf/Documents/Док/Forms/Форма/Ext/Form.xml": "<Form>" +
		"<Events><Event name=\"OnOpen\">ПриОткрытии</Event></Events><ChildItems><InputField name=\"Поле\" id=\"1\">" +
		"<Events><Event name=\"OnChange\">ПолеПриИзменении</Event></Events></InputField></ChildItems></Form>"} {
		c := filepath.Join(dir, "files", p)
		if err := os.MkdirAll(filepath.Dir(c), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(c, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mafter := "&НаКлиенте\nПроцедура ПриОткрытии(Отказ)\n\tОп = Новый ОписаниеОповещения(\"ПослеВопроса\", ЭтотОбъект);\n" +
		"КонецПроцедуры\n" +
		"\n&НаКлиенте\nПроцедура ПолеПриИзменении(Элемент)\nКонецПроцедуры\n" + // назначена в Form.xml графа
		"\n&НаКлиенте\nПроцедура НеНазначена(Элемент)\nКонецПроцедуры\n" +
		"\n&НаКлиенте\nПроцедура ПослеВопроса(Ответ, П)\nКонецПроцедуры\n" +
		"\n&НаКлиенте\nПроцедура ВФормеВетки(Команда)\nКонецПроцедуры\n" + // назначает Form.form ветки
		"\n&НаКлиенте\nПроцедура Подключаемый_Команда(Команда)\nКонецПроцедуры\n" +
		"\n&НаСервере\n&Вместо(\"Х\")\nПроцедура Перехват()\nКонецПроцедуры\n" +
		"\n&НаКлиенте\nПроцедура Экспортная() Экспорт\nКонецПроцедуры\n"
	files := py.NewDict[string, []byte]()
	files.Set(path, []byte(after))
	files.Set(mpath, []byte(mafter))
	files.Set(tpath, []byte(tbefore+"\nФункция НоваяИзДанных(П) Экспорт\nКонецФункции\n"))
	files.Set(fpath, []byte(fbefore+"\nФункция Новая() Экспорт\nКонецФункции\n"))
	b, a, diffs, _, err := Sides(repo, "", files, "черновик")
	if err != nil {
		t.Fatal(err)
	}
	edited, err := Edited(b, a, diffs)
	if err != nil {
		t.Fatal(err)
	}
	var procs []Proc
	for p, ns := range edited.All() {
		for _, n := range ns {
			procs = append(procs, Proc{p, n})
		}
	}
	var got []string
	ix := newImpIx(b, a, edited, NewSearcher())
	ix.formWords = map[string]bool{"вформеветки": true}
	for _, x := range ix.extDead(procs) {
		got = append(got, pstr(x))
	}
	slices.Sort(got)
	want := []string{"CommonModules/Обн/Module.ВКомментарии", "CommonModules/Обн/Module.Однофамилец",
		"CommonModules/Обн/Module.ПерейтиНаВерсию_2", "CommonModules/Обн/Module.Сама",
		ImpShort(mpath, nil) + ".НеНазначена"}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("dead: %q, ждали %q (правка: %v)", got, want, procs)
	}
	// без формы ветки её обработчик никто не назначает
	var bare []string
	for _, x := range newImpIx(b, a, edited, NewSearcher()).extDead(procs) {
		bare = append(bare, pstr(x))
	}
	if !slices.Contains(bare, ImpShort(mpath, nil)+".ВФормеВетки") {
		t.Errorf("без слов формы ветки: %q", bare)
	}
	for _, c := range []struct {
		s, w string
		ok   bool
	}{{"а = пер_2();", "пер_2", true}, {"а = пер_21();", "пер_2", false}, {"\"обн.пер_2\"", "пер_2", true},
		{"пер_2", "пер_2", true}, {"_пер_2", "пер_2", false}, {"х.пер_2 х", "пер_2", true}} {
		if extWord(c.s, c.w) != c.ok {
			t.Errorf("extWord(%q, %q) != %v", c.s, c.w, c.ok)
		}
	}
	commons := py.NewDict[string, string]()
	commons.Set("обн", "Обн")
	commons.Set("другой", "Другой")
	for _, c := range []struct {
		s  string
		ok bool
	}{{"обн.пр();", true}, {"обн . пр();", true}, {"модуль.пр(1);", true}, {"другой.пр();", false}, {"пр();", false},
		{"а = \"обн.пр\";", true}, {"новый описаниеоповещения(\"пр\", этаформа);", true}, {"пр2(); обн.пр", true},
		{"<methodname>commonmodule.обн.пр</methodname>", true}, {"функция пр() экспорт", false},
		{"а = \"\"\"\" + пр();", false}, {extCode("другой.пр(); // обн.пр()"), false},
		{extCode("а = \"// обн.пр\";"), true}, {"если реквизиты.пр тогда", false}, {"справочники.х.пр();", false},
		{"параметры.вставить(\"пр\", 1);", false}, {"алгоритм = \"результат = обн.пр(\";", true},
		{"алгоритм = \"результат = другой.пр(\";", false}} {
		if extCalled(c.s, "пр", "обн", commons) != c.ok {
			t.Errorf("extCalled(%q) != %v", c.s, c.ok)
		}
	}
	for _, c := range []struct {
		s  string
		ok bool
	}{{"т = \"результат = обн.ф(п)\";", true}, {"модули.добавить(\"обн\");", false}, {"обн.ф();", false},
		{"т = \"обн.ф\";", false}, {"т = \"а = обн.ф(1) + обн.г ()\";", true}} {
		if extOnlyText(c.s, "обн") != c.ok {
			t.Errorf("extOnlyText(%q) != %v", c.s, c.ok)
		}
	}
}
