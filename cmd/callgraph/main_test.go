// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParts(t *testing.T) {
	for _, c := range []struct{ path, kind, name, file string }{
		{"cf/CommonModules/Мод/Ext/Module.bsl", "CommonModules", "Мод", "Module.bsl"},
		{"cf/AccumulationRegisters/Рег/Ext/ManagerModule.bsl", "AccumulationRegisters", "Рег", "ManagerModule.bsl"},
		// модули расширения: общий модуль и менеджер объекта, добавленного расширением
		{"cfe/Расш/CommonModules/Мод/Ext/Module.bsl", "CommonModules", "Мод", "Module.bsl"},
		{"cfe/Расш/AccumulationRegisters/Рег/Ext/ManagerModule.bsl", "AccumulationRegisters", "Рег",
			"ManagerModule.bsl"},
		{"cf/Documents/Док/Forms/Ф/Ext/Form/Module.bsl", "", "", ""},
		{"cfe/Расш/Documents/Док/Forms/Ф/Ext/Form/Module.bsl", "", "", ""},
		{"cf/Ext/SessionModule.bsl", "", "", ""},
	} {
		if k, n, f := parts(c.path); k != c.kind || n != c.name || f != c.file {
			t.Errorf("parts(%q) = %q, %q, %q; want %q, %q, %q", c.path, k, n, f, c.kind, c.name, c.file)
		}
	}
}

func TestSplitEnds(t *testing.T) {
	for _, c := range []struct {
		in, out string
		ins     []int
	}{
		{"Процедура А()\n\tБ = 1;КонецПроцедуры\n", "Процедура А()\n\tБ = 1;\nКонецПроцедуры\n", []int{3}},
		{"Процедура А() КонецПроцедуры\r\nПроцедура Б()\r\n\tконецпроцедуры", "Процедура А() \nКонецПроцедуры\r\n" +
			"Процедура Б()\r\n\tконецпроцедуры", []int{2}},
		{"Функция Ф()\n\tВозврат 1; EndFunction\n", "Функция Ф()\n\tВозврат 1; \nEndFunction\n", []int{3}},
		// в начале строки, в строке-литерале (и её продолжении «|»), в комментарии, после точки, внутри слова – не конец
		{"\tКонецПроцедуры\n", "\tКонецПроцедуры\n", nil},
		{"А = \"КонецПроцедуры\"\"КонецФункции\";\n", "А = \"КонецПроцедуры\"\"КонецФункции\";\n", nil},
		{"А = \"текст\n|КонецПроцедуры\";\n", "А = \"текст\n|КонецПроцедуры\";\n", nil},
		{"А = 1; // КонецПроцедуры\n", "А = 1; // КонецПроцедуры\n", nil},
		{"А = Б.КонецФункции;\n", "А = Б.КонецФункции;\n", nil},
		{"А = 1;КонецПроцедурыХ\n", "А = 1;КонецПроцедурыХ\n", nil},
		// незакрытый литерал не тянется дальше строки без «|»
		{"А = \"текст\nБ = 1;КонецПроцедуры\n", "А = \"текст\nБ = 1;\nКонецПроцедуры\n", []int{3}},
		// одиночный CR – перевод строки: кончает комментарий и литерал без «|»; CRLF – как был
		{"// описание.\rФункция Ф()\r\nКонецФункции\r\n", "// описание.\nФункция Ф()\r\nКонецФункции\r\n", []int{2}},
		{"А = \"т\rБ = 1;КонецПроцедуры\n", "А = \"т\nБ = 1;\nКонецПроцедуры\n", []int{2, 3}},
		{"А = 1;\r\rБ = 2;\r", "А = 1;\n\nБ = 2;\n", []int{2, 3, 4}},
	} {
		out, ins := splitEnds(c.in)
		if out != c.out || !slices.Equal(ins, c.ins) {
			t.Errorf("splitEnds(%q) = %q, %v; want %q, %v", c.in, out, ins, c.out, c.ins)
		}
	}
	ins := []int{3, 7}
	for n, want := range map[int]int{1: 1, 2: 2, 3: 2, 4: 3, 6: 5, 7: 5, 8: 6} {
		if got := orig(ins, n); got != want {
			t.Errorf("orig(%v, %d) = %d; want %d", ins, n, got, want)
		}
	}
}

func TestCloseOpen(t *testing.T) {
	for _, c := range []struct {
		in, out string
		ins     []int
	}{
		// конец с опечаткой: перед аннотацией следующей процедуры (комментарий и пустая строка над ней – выше конца)
		{"Функция А()\nКонецФункцииы\n\n// Описание.\n&НаСервере\nФункция Б()\nКонецФункции\n",
			"Функция А()\nКонецФункцииы\n\n// Описание.\nКонецПроцедуры\n&НаСервере\nФункция Б()\nКонецФункции\n", []int{5}},
		// #Если внутри тела закрыт до заголовка; Асинх – заголовок
		{"Процедура А()\n#Если Сервер Тогда\n\tБ = 1;\n#КонецЕсли\nКонецПроцедурыы\nАсинх Процедура Б()\nКонецПроцедуры\n",
			"Процедура А()\n#Если Сервер Тогда\n\tБ = 1;\n#КонецЕсли\nКонецПроцедурыы\nКонецПроцедуры\nАсинх Процедура Б()\n" +
				"КонецПроцедуры\n", []int{6}},
		// заголовки одной процедуры в ветках #Если – как были
		{"#Если Сервер Тогда\nПроцедура А(П)\n#Иначе\nПроцедура А(П, Б)\n#КонецЕсли\n\tБ = 1;\nКонецПроцедуры\n",
			"#Если Сервер Тогда\nПроцедура А(П)\n#Иначе\nПроцедура А(П, Б)\n#КонецЕсли\n\tБ = 1;\nКонецПроцедуры\n", nil},
		// закрытые процедуры, заголовок в строке-литерале и в комментарии, слово без имени – не объявление
		{"Процедура А()\nКонецПроцедуры\nПроцедура Б()\n\tТ = \"\n\t|Процедура В()\";\n\t// Функция Г()\n\tФункция = 1;\n" +
			"КонецПроцедуры\n", "Процедура А()\nКонецПроцедуры\nПроцедура Б()\n\tТ = \"\n\t|Процедура В()\";\n" +
			"\t// Функция Г()\n\tФункция = 1;\nКонецПроцедуры\n", nil},
	} {
		out, ins := closeOpen(c.in, nil)
		if out != c.out || !slices.Equal(ins, c.ins) {
			t.Errorf("closeOpen(%q) = %q, %v; want %q, %v", c.in, out, ins, c.out, c.ins)
		}
	}
	// строки splitEnds после вставленного конца сдвигаются
	in := "Процедура А()\n\tБ = 1;\nКонецПроцедуры\nПроцедура В()\nКонецПроцедурыы\nПроцедура Г()\nКонецПроцедуры\n\tД = 1;\n" +
		"КонецПроцедуры\n"
	if _, ins := closeOpen(in, []int{3, 9}); !slices.Equal(ins, []int{3, 6, 10}) {
		t.Errorf("closeOpen: вставленные строки %v; want [3 6 10]", ins)
	}
}

// TestParseUnclosed – процедура после конца с опечаткой в графе со своими вызовами, строки – исходного модуля.
func TestParseUnclosed(t *testing.T) {
	root := t.TempDir()
	mod := "cf/CommonModules/Модуль/Ext/Module.bsl"
	p := filepath.Join(root, "src", mod)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	text := "&НаСервере\nФункция А(Клиент)\n\tВозврат Б(Клиент);\nКонецФункцииы\n\n&НаСервере\nФункция Б(Клиент)\n" +
		"\tВозврат 1;\nКонецФункции\n\nПроцедура В()\n\tБ(1);\nКонецПроцедуры\n"
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "graph.tsv")
	if err := parse(root, out, 1); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSpace(string(b)), "\n")
	for _, want := range []string{
		"P\t" + mod + "\tА\t0\t1\t2\t5",
		"P\t" + mod + "\tБ\t0\t1\t7\t9",
		"E\t" + mod + "\tа\t" + mod + "\tб\tlocal\t3",
		"P\t" + mod + "\tВ\t0\t1\t11\t13",
		"E\t" + mod + "\tв\t" + mod + "\tб\tlocal\t12",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("нет строки %q в графе:\n%s", want, strings.Join(got, "\n"))
		}
	}
}

// TestParseLoneCR – объявление после одиночного CR в строке комментария – процедура, строки – исходного модуля (по LF).
func TestParseLoneCR(t *testing.T) {
	root := t.TempDir()
	mod := "cf/CommonModules/Модуль/Ext/Module.bsl"
	p := filepath.Join(root, "src", mod)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	text := "// Описание.\rФункция Ф() Экспорт\r\n\tВозврат 1;\r\nКонецФункции\r\n\r\nПроцедура П()\r\n\tФ();\r\nКонецПроцедуры\r\n"
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "graph.tsv")
	if err := parse(root, out, 1); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSpace(string(b)), "\n")
	for _, want := range []string{
		"P\t" + mod + "\tФ\t1\t1\t1\t3",
		"P\t" + mod + "\tП\t0\t1\t5\t7",
		"E\t" + mod + "\tп\t" + mod + "\tф\tlocal\t6",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("нет строки %q в графе:\n%s", want, strings.Join(got, "\n"))
		}
	}
}

// TestParseByFunc – разбор выгрузки: процедура после «...;КонецПроцедуры» на месте, строки – исходного модуля; метод
// результата функции, которая возвращает ОбщийМодуль("Имя") (сама или через другую функцию), – рёбра byfunc.
func TestParseLabel(t *testing.T) {
	root := t.TempDir()
	mod := "cf/CommonModules/Модуль/Ext/Module.bsl"
	p := filepath.Join(root, "src", mod)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	text := "Функция Ф() Экспорт\n\tВозврат 1;\nКонецФункции\n\nПроцедура П(А)\n\tЕсли А Тогда\n\t\tПерейти ~Возврат;\n" +
		"\tКонецЕсли; ~М:;\n~Возврат: Ф();\n\tСтрока = \"\n\t|~Не метка:\";\nКонецПроцедуры\n"
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "graph.tsv")
	if err := parse(root, out, 1); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSpace(string(b)), "\n")
	for _, want := range []string{
		"P\t" + mod + "\tП\t0\t1\t5\t12",
		"E\t" + mod + "\tп\t" + mod + "\tф\tlocal\t9",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("нет строки %q в графе:\n%s", want, strings.Join(got, "\n"))
		}
	}
	if s := "Строка = \"\n\t|~Не метка:\""; !strings.Contains(dropLabels(text), s) {
		t.Errorf("метка вырезана из строки-литерала:\n%s", dropLabels(text))
	}
}

func TestParseByFunc(t *testing.T) {
	root := t.TempDir()
	write := func(path, text string) {
		p := filepath.Join(root, "src", path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range []string{"ДокументБазовый", "ДокументРасширенный"} {
		write("cf/CommonModules/"+m+"/Ext/Module.bsl", `Процедура ДобавитьКомандыПечати(КомандыПечати) Экспорт
	Команда = КомандыПечати.Добавить();
	Команда.Представление = "Приказ";
КонецПроцедуры
`)
	}
	write("cf/Documents/Прием/Ext/ManagerModule.bsl", `Функция МодульКонтракта() Экспорт
	Если Истина Тогда
		Возврат ОбщегоНазначения.ОбщийМодуль("ДокументБазовый");
	Иначе
		Возврат ОбщегоНазначения.ОбщийМодуль("ДокументРасширенный");
	КонецЕсли;
КонецФункции

Функция Модуль2() Экспорт
	Возврат МодульКонтракта();
КонецФункции

Процедура ДобавитьКомандыПечати(КомандыПечати) Экспорт
	МодульКонтракта().ДобавитьКомандыПечати(КомандыПечати);
КонецПроцедуры

Процедура Через() Экспорт
	М = Модуль2();
	М.ДобавитьКомандыПечати(Неопределено);
	А = 1;КонецПроцедуры

Процедура После()
	Через();
КонецПроцедуры
`)
	out := filepath.Join(root, "graph.tsv")
	if err := parse(root, out, 1); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSpace(string(b)), "\n")
	doc, base, ext := "cf/Documents/Прием/Ext/ManagerModule.bsl", "cf/CommonModules/ДокументБазовый/Ext/Module.bsl",
		"cf/CommonModules/ДокументРасширенный/Ext/Module.bsl"
	for _, want := range []string{
		"P\t" + doc + "\tМодульКонтракта\t1\t1\t1\t7",
		"P\t" + doc + "\tМодуль2\t1\t1\t9\t11",
		"P\t" + doc + "\tДобавитьКомандыПечати\t1\t1\t13\t15",
		"P\t" + doc + "\tЧерез\t1\t1\t17\t20",
		"P\t" + doc + "\tПосле\t0\t1\t22\t24",
		"E\t" + doc + "\tпосле\t" + doc + "\tчерез\tlocal\t23",
		"E\t" + doc + "\tдобавитькомандыпечати\t" + base + "\tдобавитькомандыпечати\tbyfunc\t14",
		"E\t" + doc + "\tдобавитькомандыпечати\t" + ext + "\tдобавитькомандыпечати\tbyfunc\t14",
		"E\t" + doc + "\tчерез\t" + base + "\tдобавитькомандыпечати\tbyfunc\t19",
		"E\t" + doc + "\tчерез\t" + ext + "\tдобавитькомандыпечати\tbyfunc\t19",
	} {
		if !slices.Contains(got, want) {
			t.Errorf("нет строки %q в графе:\n%s", want, strings.Join(got, "\n"))
		}
	}
	// рёбра byfunc – после всех модулей: индекс модулей distributor ждёт строки P и R модуля подряд
	last := slices.IndexFunc(got, func(l string) bool { return strings.Contains(l, "\tbyfunc\t") })
	if last < 0 {
		t.Fatal("нет рёбер byfunc")
	}
	for _, l := range got[last:] {
		if !strings.Contains(l, "\tbyfunc\t") {
			t.Errorf("после рёбер byfunc – строка %q", l)
		}
	}
}
