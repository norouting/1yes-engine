// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Код вне модулей конфигурации против метаданных (check_code.go).
package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
)

// codeRepo – конфигурация из справочника Т (реквизиты Цена и Описание – строка неограниченной длины, табличная часть
// Товары с колонкой Количество).
func codeRepo(t *testing.T) *source.Repo {
	const obj = `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Catalog uuid="1"><Properties><Name>Т</Name></Properties>` +
		`<ChildObjects><Attribute uuid="2"><Properties><Name>Цена</Name><Type><v8:Type>xs:decimal</v8:Type></Type>` +
		`</Properties></Attribute><Attribute uuid="5"><Properties><Name>Описание</Name><Type><v8:Type>xs:string</v8:Type>` +
		`<v8:StringQualifiers><v8:Length>0</v8:Length></v8:StringQualifiers></Type></Properties></Attribute>` +
		`<TabularSection uuid="3"><Properties><Name>Товары</Name></Properties><ChildObjects>` +
		`<Attribute uuid="4"><Properties><Name>Количество</Name><Type><v8:Type>xs:decimal</v8:Type></Type></Properties>` +
		`</Attribute></ChildObjects></TabularSection></ChildObjects></Catalog></MetaDataObject>`
	dir := t.TempDir()
	files := map[string]string{"_extensions_ordered.json": `[]`,
		"_catalog.json":                  `{"common": {}, "global": {}, "objects": {"Catalog.т": "Т"}}`,
		"files/src/cf/Configuration.xml": "<Configuration><ChildObjects>\n\t<Catalog>Т</Catalog>\n</ChildObjects></Configuration>",
		"files/src/cf/Catalogs/Т.xml":    obj}
	for rel, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := source.Open("code-repo", "abc", "src/cf", dir)
	r.Absent = func(string) bool { return true }
	return r
}

// Код шага автотеста – тело процедуры: поле без псевдонима, которого нет у таблицы (так у статьи ДДС читали
// хозяйственную операцию – она в табличной части), ловится и при менеджере временных таблиц, который код создаёт сам;
// поле с псевдонимом и таблица, которых нет, и колонка, которой нет у временной таблицы из другого текста, – как в
// отчёте; части дат, типы ВЫРАЗИТЬ, параметры и существующие поля без псевдонима – не ошибки. Номер строки – строка кода
// от 1.
func TestCodeErrs(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	code := strings.Join([]string{
		`МВТ = Новый МенеджерВременныхТаблиц;`,
		`Запрос = Новый Запрос;`,
		`Запрос.МенеджерВременныхТаблиц = МВТ;`,
		`Запрос.Текст = "ВЫБРАТЬ Т.Ссылка КАК Ссылка ПОМЕСТИТЬ ВТ ИЗ Справочник.Т КАК Т";`,
		`Запрос.Выполнить();`,
		`Запрос.Текст = "ВЫБРАТЬ ПЕРВЫЕ 1 Ссылка ИЗ Справочник.Т`,
		`|ГДЕ НЕ ПометкаУдаления И ХозяйственнаяОперация = &Операция";`,
		`Запрос.УстановитьПараметр("Операция", 1);`,
		`Выборка = Запрос.Выполнить().Выбрать();`,
		`Запрос.Текст = "ВЫБРАТЬ Цена, ВЫРАЗИТЬ(Цена КАК Число(10, 2)) КАК Ц, НАЧАЛОПЕРИОДА(&Д, МЕСЯЦ) КАК М,`,
		`|ДОБАВИТЬКДАТЕ(&Д, ДЕНЬ, 1) КАК Д2, РАЗНОСТЬДАТ(&Д, &Д, ДЕНЬ) КАК Р, ВЫРАЗИТЬ(Наименование КАК Строка(10)) КАК Н`,
		`|ИЗ Справочник.Т ГДЕ Цена > 0 И Ссылка ССЫЛКА Справочник.Т";`,
		`Запрос.УстановитьПараметр("Д", ТекущаяДатаСеанса());`,
		`Выборка = Запрос.Выполнить().Выбрать();`,
		`Запрос.Текст = "ВЫБРАТЬ Ссылка, Поле ИЗ ВТ";`,
		`Выборка = Запрос.Выполнить().Выбрать();`,
		`Запрос.Текст = "ВЫБРАТЬ Т.Вкус ИЗ Справочник.Т КАК Т ГДЕ Т.Цена В (ВЫБРАТЬ Н.Х ИЗ Справочник.Нет КАК Н)";`,
		`Выборка = Запрос.Выполнить().Выбрать();`,
	}, "\n")
	got, err := codeErrs(codeRepo(t), code, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"строка 6: Поле не найдено «ХозяйственнаяОперация»",
		"строка 15: Поле не найдено «Поле»",
		"строка 17: Поле не найдено «Т.Вкус» (Catalog.Т)",
		"строка 17: Таблица не найдена «Catalog.Нет»",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("ошибки:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Поле без псевдонима, которого нет, судим только в коде вне модулей: отчёт engine check по модулю (режим разработки
// SDD, стадия «Разработка») его не судит.
func TestModuleBareField(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	c := queryConf(codeRepo(t))
	own := "Процедура П()\n\tЗапрос = Новый Запрос(\"ВЫБРАТЬ Ссылка ИЗ Справочник.Т ГДЕ Вкус = 1\");\n" +
		"\tЗапрос.Выполнить();\nКонецПроцедуры\n"
	if errs := moduleQueryErrs(own, c); len(errs) != 0 {
		t.Errorf("модуль: %+v", errs)
	}
	c.code = true
	errs := moduleQueryErrs(own, c)
	if len(errs) != 1 || errs[0].text != "Поле не найдено «Вкус»" || errs[0].line != 2 {
		t.Errorf("код: %+v", errs)
	}
}

// Запрос, склеенный из кусков: запрос пакета, который лежит в куске целиком, судим и без псевдонима; начало и хвост
// склейки – нет. Временная таблица, помещённая одним текстом, известна запросу из другого текста (менеджер у кода
// один); помещают её ветки кода с разными колонками – известна любая из них. Обращение через менеджер к объекту, которого нет, – как в отчёте; своя переменная с именем менеджера – нет.
func TestCodePieces(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	code := strings.Join([]string{
		`МВТ = Новый МенеджерВременныхТаблиц;`,
		`Запрос = Новый Запрос;`,
		`Запрос.МенеджерВременныхТаблиц = МВТ;`,
		`Текст = "ВЫБРАТЬ Ссылка, Цена ПОМЕСТИТЬ Цены ИЗ Справочник.Т ГДЕ Цена > 0;";`,
		`Если Истина Тогда`,
		`	Текст = Текст + "ВЫБРАТЬ Ссылка, Вес ИЗ Справочник.Т;";`,
		`	Текст = Текст + "ВЫБРАТЬ Ссылка, Наименование КАК Имя ПОМЕСТИТЬ Б ИЗ Справочник.Т;";`,
		`Иначе`,
		`	Текст = Текст + "ВЫБРАТЬ Ссылка, Код ПОМЕСТИТЬ Б ИЗ Справочник.Т;";`,
		`КонецЕсли;`,
		`Текст = Текст + "ВЫБРАТЬ Т.Ссылка ИЗ Справочник.Т КАК Т ГДЕ Вкус = 1 И ";`,
		`Текст = Текст + "Т.Цена > 0 И Запах = 1";`,
		`Запрос.Текст = Текст;`,
		`Запрос.Выполнить();`,
		`Запрос.Текст = "ВЫБРАТЬ Ц.Ссылка, Ц.Цена, Ц.Скидка ИЗ Цены КАК Ц";`,
		`Выборка = Запрос.Выполнить().Выбрать();`,
		`Запрос.Текст = "ВЫБРАТЬ Б.Имя, Б.Код ИЗ Б КАК Б";`,
		`Выборка = Запрос.Выполнить().Выбрать();`,
		`Элемент = Справочники.Т.НайтиПоКоду("1");`,
		`Пусто = Справочники.Нет.ПустаяСсылка();`,
		`Документы = Новый Структура("Нет", 1);`,
		`Х = Документы.Нет;`,
	}, "\n")
	got, err := codeErrs(codeRepo(t), code, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"строка 6: Поле не найдено «Вес»",
		"строка 15: Поле не найдено «Ц.Скидка» (временная таблица Цены)",
		"строка 20: Объект не найден «Справочники.Нет»",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("ошибки:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Код шага компилируется, как модуль на сервере с реквизитом «Объект» (Vanessa исполняет его Выполнить() в модуле своей
// формы): вызов, переменная и тип, которых нет, и «Новый Тип(...).Метод» – ошибки 1С; функции платформы, свои
// переменные и «Объект» – нет. Код, который не разбирается, – одна синтаксическая ошибка на последней строке кода.
func TestCodeCompile(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	code := strings.Join([]string{
		`Д = Новый Структура("Дата", ТекущаяДатаСеанса());`,
		`А = НетТакойФункции(Д);`,
		`Б = НетТакойПеременной + 1;`,
		`В = Новый Запрос("ВЫБРАТЬ 1").Выполнить();`,
		`Г = Новый НетТакогоТипа;`,
		`К = Новый("Структура").Количество();`,
		`Если Строка(А) = "" Тогда ВызватьИсключение "Пусто"; КонецЕсли;`,
		`Объект.ЗначениеНаСервере = Д;`,
	}, "\n")
	got, err := codeErrs(codeRepo(t), code, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"строка 2: Процедура или функция с указанным именем не определена (НетТакойФункции)",
		"строка 3: Переменная не определена (НетТакойПеременной)",
		"строка 4: Неопознанный оператор",
		"строка 5: Тип не определен (НетТакогоТипа)",
		"строка 6: Неопознанный оператор",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("ошибки:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// «Ванесса» и «Контекст» – имена Vanessa на клиенте, на сервере их нет
	client := "Контекст.Вставить(\"А\", Ванесса.Объект);"
	if got, err = codeErrs(codeRepo(t), client, true); err != nil || len(got) != 0 {
		t.Errorf("клиент: %q %v", got, err)
	}
	got, err = codeErrs(codeRepo(t), client, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "\n") != "строка 1: Переменная не определена (Контекст)\nстрока 1: Переменная не определена (Ванесса)" {
		t.Errorf("сервер: %q", got)
	}
	got, err = codeErrs(codeRepo(t), "Если Истина Тогда\n\tА = 1;\n", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "строка 3: Синтаксическая ошибка: ожидается КонецЕсли, а код кончился" {
		t.Errorf("синтаксис: %q", got)
	}
}

// Строку неограниченной длины запрос кода не сравнивает и не ищет в списке В (стенд 16.11: «ГДЕ Комментарий = &Метка» –
// «Неверные параметры в операции сравнения»); ПОДОБНО и ВЫРАЗИТЬ – можно.
func TestCodeLongString(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	code := strings.Join([]string{
		`Запрос = Новый Запрос("ВЫБРАТЬ Ссылка ИЗ Справочник.Т ГДЕ Описание = &Метка");`,
		`Запрос.Текст = "ВЫБРАТЬ Т.Ссылка ИЗ Справочник.Т КАК Т ГДЕ Т.Описание В (&Метки) ИЛИ &М <> Т.Описание";`,
		`Запрос.Текст = "ВЫБРАТЬ Т.Ссылка ИЗ Справочник.Т КАК Т ГДЕ Т.Описание ПОДОБНО &Метка";`,
		`Запрос.Текст = "ВЫБРАТЬ Т.Ссылка ИЗ Справочник.Т КАК Т ГДЕ ВЫРАЗИТЬ(Т.Описание КАК Строка(100)) = &Метка";`,
	}, "\n")
	got, err := codeErrs(codeRepo(t), code, false)
	if err != nil {
		t.Fatal(err)
	}
	long := func(n int, f string) string {
		return "строка " + strconv.Itoa(n) + ": Строка неограниченной длины «" + f + "» (Catalog.Т) в сравнении: 1С такие " +
			"поля не сравнивает – ПОДОБНО или ВЫРАЗИТЬ(" + f + " КАК Строка(N))"
	}
	want := []string{long(1, "Описание"), long(2, "Т.Описание")}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("ошибки:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
