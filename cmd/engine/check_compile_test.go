// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/source"
)

// Ошибки компиляции в модулях черновика, до которых сценарий не дойдёт: форма (без контекста – реквизит формы), общий
// модуль (клиентская функция на сервере), модуль объекта (лишний аргумент, повтор Перем модуля, #Вставка в основной
// конфигурации) – в разделе; то, что было до правки, – нет.
func TestDraftCompile(t *testing.T) {
	const form = "src/cf/Catalogs/Т/Forms/Ф/Ext/Form/Module.bsl"
	const cmod = "src/cf/CommonModules/М/Ext/Module.bsl"
	const obj = "src/cf/Catalogs/Т/Ext/ObjectModule.bsl"
	const old = "&НаСервереБезКонтекста\nПроцедура Старая()\n\tА = Объект.Ссылка;\nКонецПроцедуры\n"
	open := func(files map[string]string) *source.Repo { return compileRepo(t, files) }
	before := open(map[string]string{"files/" + form: old, "files/" + cmod: "Процедура П() Экспорт\nКонецПроцедуры\n",
		"files/" + obj: "Процедура Ф(А)\nКонецПроцедуры\n"})
	drafts := map[string]string{
		form: old + "\n&НаСервереБезКонтекста\nПроцедура Новая()\n\tА = Объект.Ссылка;\nКонецПроцедуры\n",
		cmod: "Процедура П() Экспорт\n\tПоказатьПредупреждение(, \"x\");\nКонецПроцедуры\n",
		obj: "Перем В;\nПерем В;\n\nПроцедура Ф(А)\nКонецПроцедуры\n\nПроцедура Г() Экспорт\n\tФ(1, 2);\nКонецПроцедуры\n" +
			"\nПроцедура Д()\n#Вставка\n\tА = 1;\n#КонецВставки\nКонецПроцедуры\n",
	}
	files := map[string]string{}
	for p, x := range drafts {
		files["files/"+p] = x
	}
	got, err := draftCompile(before, open(files), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		obj + ":2: Переменная с указанным именем уже определена (В)",
		obj + ":8 Г: Слишком много фактических параметров (Ф)",
		obj + ":12: Ожидается оператор препроцессора",
		obj + ":14: Ожидается оператор препроцессора",
		form + ":8 Новая: Переменная не определена (Объект)",
		cmod + ":2 П: Процедура или функция с указанным именем не определена (ПоказатьПредупреждение)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if s := withCompile("# Заголовок\n\n## Что правка меняет – 0\n", got); !strings.Contains(s,
		"# Заголовок\n\n## Что 1С не скомпилирует – 6\n") {
		t.Fatalf("отчёт:\n%s", s)
	}
}

// compileRepo – конфигурация из файлов кеша коммита (files/<путь от корня репо>) с формой Ф справочника Т (реквизит
// Объект) и серверным общим модулем М.
func compileRepo(t *testing.T, files map[string]string) *source.Repo {
	dir := t.TempDir()
	files["_extensions_ordered.json"] = `[]`
	files["_catalog.json"] = `{"common": {"м": "М"}, "global": {}, "objects": {"Catalog.т": "Т"}}`
	files["files/src/cf/Catalogs/Т/Forms/Ф/Ext/Form.xml"] = `<Form><Attributes><Attribute name="Объект" id="1">` +
		`</Attribute></Attributes></Form>`
	files["files/src/cf/CommonModules/М.xml"] = "<Properties><Server>true</Server></Properties>"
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
	r.Absent = func(string) bool { return true } // чего нет в каталоге – нет и в конфигурации
	return r
}

// Ошибки компиляции модулей до правки для прогонов проверки: модуль формы сценария, общий модуль, модуль объекта,
// модуль сеанса – как в разделе (draftModule.errs); модули приложения – не знаем.
func TestCompileWas(t *testing.T) {
	was := compileWas(compileRepo(t, map[string]string{
		"files/src/cf/Catalogs/Т/Forms/Ф/Ext/Form/Module.bsl": "&НаСервереБезКонтекста\nПроцедура Старая()\n" +
			"\tА = Объект.Ссылка;\nКонецПроцедуры\n",
		"files/src/cf/CommonModules/М/Ext/Module.bsl":  "Процедура П() Экспорт\n\tНетТакой();\nКонецПроцедуры\n",
		"files/src/cf/Catalogs/Т/Ext/ObjectModule.bsl": "Процедура Ф()\nКонецФункции\n",
	}))
	cases := []struct{ kind, typ, name, form, want string }{
		{"form", "Catalog", "Т", "Ф", "Старая: Переменная не определена (Объект)"},
		{"common", "", "М", "", "П: Процедура или функция с указанным именем не определена (НетТакой)"},
		{"object", "Catalog", "Т", "", "Ф: Ожидается ключевое слово 'КонецПроцедуры' ('EndProcedure')"},
		{"recordset", "Catalog", "Т", "", ""},
	}
	for _, c := range cases {
		for range 2 { // второй раз – из памяти
			errs, ok := was(c.kind, c.typ, c.name, c.form)
			var got []string
			for _, e := range errs {
				got = append(got, e.Proc+": "+e.Text)
			}
			if !ok || strings.Join(got, "\n") != c.want {
				t.Errorf("%s %s: %v %q, ждали %q", c.kind, c.name, ok, got, c.want)
			}
		}
	}
	if _, ok := was("application", "", "", ""); ok {
		t.Error("модуль приложения: ждали «не знаем»")
	}
	if errs, ok := was("session", "", "", ""); !ok || len(errs) != 0 {
		t.Errorf("модуль сеанса: %v %v, ждали пусто", ok, errs)
	}
}

// Модули команды (объекта и общей), сеанса, приложения, HTTP-сервиса, внешнего соединения черновика (cprobe61–62):
// команда по директиве – &НаКлиенте клиент, &НаСервере и без директивы сервер, &НаСервереБезКонтекста 1С не
// проверяет; сеанс, сервис, внешнее соединение – сервер, приложение – клиент; клиентское – в разделе тонкого клиента.
func TestDraftCompileMods(t *testing.T) {
	const cmd = "src/cf/Catalogs/Т/Commands/К/Ext/CommandModule.bsl"
	const ccmd = "src/cf/CommonCommands/ОК/Ext/CommandModule.bsl"
	const app = "src/cf/Ext/ManagedApplicationModule.bsl"
	const sess = "src/cf/Ext/SessionModule.bsl"
	const http = "src/cf/HTTPServices/С/Ext/Module.bsl"
	const conn = "src/cf/Ext/ExternalConnectionModule.bsl"
	const old = "&НаКлиенте\nПроцедура ОбработкаКоманды(П, ПВ)\nКонецПроцедуры\n"
	open := func(files map[string]string) *source.Repo { return compileRepo(t, files) }
	before := open(map[string]string{"files/" + cmd: old})
	drafts := map[string]string{
		cmd: "&НаКлиенте\nПроцедура ОбработкаКоманды(П, ПВ)\n\tНетТакой();\n\tА = Справочники;\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура С()\n\tА = ПараметрЗапуска;\nКонецПроцедуры\n\n" +
			"&НаСервереБезКонтекста\nПроцедура Б()\n\tНетТакой2();\nКонецПроцедуры\n",
		ccmd: "Процедура ОбработкаКоманды(П, ПВ)\n\tОткрытьФорму(\"x\");\nКонецПроцедуры\n",
		app: "Перем Г Экспорт;\n\nПроцедура ПриНачалеРаботыСистемы()\n\tА = Г;\n\tБ = НетТакой;\n\tВ = Метаданные;\n" +
			"КонецПроцедуры\n",
		sess: "Процедура УстановкаПараметровСеанса(Т)\n\tА = ЭтотОбъект;\nКонецПроцедуры\n",
		http: "Функция КореньGET(Запрос)\n\tА = ПараметрЗапуска;\n\tВозврат Новый HTTPСервисОтвет(200);\n" +
			"КонецФункции\n",
		conn: "Процедура П() Экспорт\n\tОткрытьФорму(\"x\");\nКонецПроцедуры\n",
	}
	files := map[string]string{}
	for p, x := range drafts {
		files["files/"+p] = x
	}
	after := open(files)
	got, err := draftCompile(before, after, drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		cmd + ":3 ОбработкаКоманды: Процедура или функция с указанным именем не определена (НетТакой)",
		cmd + ":9 С: Переменная не определена (ПараметрЗапуска)",
		ccmd + ":2 ОбработкаКоманды: Процедура или функция с указанным именем не определена (ОткрытьФорму)",
		conn + ":2 П: Процедура или функция с указанным именем не определена (ОткрытьФорму)",
		app + ":5 ПриНачалеРаботыСистемы: Переменная не определена (НетТакой)",
		sess + ":2 УстановкаПараметровСеанса: Переменная не определена (ЭтотОбъект)",
		http + ":2 КореньGET: Переменная не определена (ПараметрЗапуска)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	got, err = draftThin(before, drafts)
	if err != nil {
		t.Fatal(err)
	}
	want = []string{
		cmd + ":4 ОбработкаКоманды: Переменная не определена (Справочники)",
		app + ":6 ПриНачалеРаботыСистемы: Переменная не определена (Метаданные)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("тонкий клиент:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Перехваты, с которыми 1С не применит расширение: правка метода основной конфигурации, который расширение
// перехватывает &ИзменениеИКонтроль, и перехват метода, которого нет, – в файле расширения; что было до правки, – нет.
func TestDraftApply(t *testing.T) {
	const cmod = "src/cf/CommonModules/М/Ext/Module.bsl"
	const emod = "src/cfe/Р/CommonModules/М/Ext/Module.bsl"
	const main = "Процедура П() Экспорт\n\tА = 1;\nКонецПроцедуры\n\nПроцедура Г() Экспорт\nКонецПроцедуры\n"
	const ext = "&ИзменениеИКонтроль(\"П\")\nПроцедура Р_П()\n\tА = 1;\n#Вставка\n\tБ = 1;\n#КонецВставки\n" +
		"КонецПроцедуры\n\n&Перед(\"Старый\")\nПроцедура Р_С()\nКонецПроцедуры\n"
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
		files["_extensions_ordered.json"] = `["Р"]`
		files["_catalog.json"] = `{"common": {"м": "М"}, "global": {}, "objects": {}}`
		files["files/src/cf/CommonModules/М.xml"] = "<Properties><Server>true</Server></Properties>"
		files["files/src/cfe/Р/Configuration.xml"] = "<Configuration><ChildObjects><CommonModule>М</CommonModule>" +
			"</ChildObjects></Configuration>"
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
		return r
	}
	before := open(map[string]string{"files/" + cmod: main, "files/" + emod: ext})
	drafts := map[string]string{
		cmod: strings.Replace(main, "А = 1", "А = 2", 1),
		emod: ext + "\n&После(\"Нет\")\nПроцедура Р_Н()\nКонецПроцедуры\n\n&Вместо(\"Г\")\nФункция Р_Г()\n\tВозврат 1;\nКонецФункции\n",
	}
	files := map[string]string{}
	for p, x := range drafts {
		files["files/"+p] = x
	}
	files["files/"+emod] = checkExtPrep(drafts[emod]) // как кладёт проверка: #Вставка снята, вставленный код остался
	got, err := draftCompile(before, open(files), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		emod + ":2 Р_П: Текст метода \"Р_П\" не соответствует методу \"П\". – 1С не применит расширение",
		emod + ":14 Р_Н: Не найден метод \"Нет\", указанный в аннотации метода \"Р_Н\". – 1С не применит расширение",
		emod + ":18 Р_Г: Метод \"Р_Г\" является функцией, а метод расширяемой конфигурации является процедурой. – 1С не " +
			"применит расширение",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// основной метод не правили: текст &ИзменениеИКонтроль – по черновику как есть, без вставленного кода (черновики
	// SDD C1–C5 на ERP 2.6, 03.11: 1С применяет, проверка писала «не соответствует» на каждый метод со вставкой)
	drafts = map[string]string{emod: ext + "\n&После(\"Нет\")\nПроцедура Р_Н()\nКонецПроцедуры\n"}
	got, err = draftCompile(before, open(map[string]string{"files/" + cmod: main,
		"files/" + emod: checkExtPrep(drafts[emod])}), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want = want[1:2]
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("вставка:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Модули константы черновика (cprobe63): менеджер значения – свойства и методы КонстантаМенеджерЗначения (Значение,
// Записать), чужие (Наименование, ЭтоНовый) – ошибка; менеджер – Получить, Установить, а Значение – нет.
func TestDraftCompileConst(t *testing.T) {
	const vm = "src/cf/Constants/К/Ext/ValueManagerModule.bsl"
	const mm = "src/cf/Constants/К/Ext/ManagerModule.bsl"
	drafts := map[string]string{
		vm: "Процедура ПередЗаписью(Отказ)\n\tА = Значение;\n\tБ = Наименование;\n\tЗаписать();\n\tЭтоНовый();\n" +
			"\tВ = ДополнительныеСвойства;\nКонецПроцедуры\n",
		mm: "Функция Ф() Экспорт\n\tУстановить(1);\n\tВозврат Получить() + Значение;\nКонецФункции\n",
	}
	files := map[string]string{"files/src/cf/Configuration.xml": "<Configuration><ChildObjects/></Configuration>",
		"files/src/cf/Constants/К.xml": `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" ` +
			`xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xs="http://www.w3.org/2001/XMLSchema"><Constant uuid="1">` +
			`<Properties><Name>К</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Constant></MetaDataObject>`}
	before := compileRepo(t, maps.Clone(files))
	for p, x := range drafts {
		files["files/"+p] = x
	}
	got, err := draftCompile(before, compileRepo(t, files), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		mm + ":3 Ф: Переменная не определена (Значение)",
		vm + ":3 ПередЗаписью: Переменная не определена (Наименование)",
		vm + ":5 ПередЗаписью: Процедура или функция с указанным именем не определена (ЭтоНовый)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Модули менеджера критерия отбора и хранилища настроек черновика (cprobe74): свои – ПолучитьФорму, у хранилища
// и Сохранить, Загрузить; ПолучитьМакет у критерия и Удалить у хранилища – ошибка. Форма хранилища – как форма любого
// объекта (cprobe75): реквизиты из Form.xml, неизвестное имя – ошибка. Набор записей последовательности (cprobe76) –
// Отбор, Записать, а Записывать – нет; сервис интеграции и бот (cprobe77) – как сервис: клиентское – ошибка.
func TestDraftCompileManagerOnly(t *testing.T) {
	const fc = "src/cf/FilterCriteria/К/Ext/ManagerModule.bsl"
	const ss = "src/cf/SettingsStorages/Х/Ext/ManagerModule.bsl"
	const ff = "src/cf/SettingsStorages/Х/Forms/Ф/Ext/Form/Module.bsl"
	const sq = "src/cf/Sequences/П/Ext/RecordSetModule.bsl"
	const is = "src/cf/IntegrationServices/И/Ext/Module.bsl"
	const bt = "src/cf/Bots/Б/Ext/Module.bsl"
	drafts := map[string]string{
		fc: "Функция Ф() Экспорт\n\tА = ПолучитьФорму(\"Ф\");\n\tВозврат ПолучитьМакет(\"М\");\nКонецФункции\n",
		ss: "Процедура ОбработкаСохранения(КлючОбъекта, КлючНастроек, Настройки, ОписаниеНастроек, Пользователь)\n" +
			"\tА = ПолучитьФорму(\"Ф\");\n\tУдалить(КлючОбъекта, КлючНастроек, Пользователь);\nКонецПроцедуры\n",
		ff: "&НаКлиенте\nПроцедура П()\n\tНетТакого();\nКонецПроцедуры\n",
		sq: "Процедура ПередЗаписью(Отказ, Замещение)\n\tА = Отбор;\n\tБ = Записывать;\n\tЗаписать();\nКонецПроцедуры\n",
		is: "Процедура Обработать(Сообщение, Отказ)\n\tА = ПолучитьФорму(\"Ф\");\nКонецПроцедуры\n",
		bt: "Процедура П()\n\tА = НетТакой;\nКонецПроцедуры\n",
	}
	obj := func(tag, name string) string {
		return `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses"><` + tag + ` uuid="1"><Properties><Name>` + name +
			`</Name></Properties></` + tag + `></MetaDataObject>`
	}
	files := map[string]string{"files/src/cf/Configuration.xml": "<Configuration><ChildObjects/></Configuration>",
		"files/src/cf/FilterCriteria/К.xml":   obj("FilterCriterion", "К"),
		"files/src/cf/SettingsStorages/Х.xml": obj("SettingsStorage", "Х"),
		"files/src/cf/Sequences/П.xml":        obj("Sequence", "П"),
		"files/src/cf/SettingsStorages/Х/Forms/Ф/Ext/Form.xml": `<Form><Attributes><Attribute name="Список" id="1">` +
			`</Attribute></Attributes></Form>`}
	before := compileRepo(t, maps.Clone(files))
	for p, x := range drafts {
		files["files/"+p] = x
	}
	got, err := draftCompile(before, compileRepo(t, files), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		bt + ":2 П: Переменная не определена (НетТакой)",
		fc + ":3 Ф: Процедура или функция с указанным именем не определена (ПолучитьМакет)",
		is + ":2 Обработать: Процедура или функция с указанным именем не определена (ПолучитьФорму)",
		sq + ":3 ПередЗаписью: Переменная не определена (Записывать)",
		ss + ":3 ОбработкаСохранения: Процедура или функция с указанным именем не определена (Удалить)",
		ff + ":3 П: Процедура или функция с указанным именем не определена (НетТакого)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Модуль объекта расширения без XML объекта (заготовка SDD; проба 107 и черновики SDD на ERP 2.6 – 03.11): реквизит и
// табличная часть основного объекта по имени – «Переменная не определена»; стандартные реквизиты и ЭтотОбъект.Имя –
// можно; расширение с XML объекта из репо не судим, с XML из черновика (сборка заготовки SDD, 04.11) – судим, видны
// заимствованные в нём; модуль основной конфигурации видит всё.
func TestDraftCompileBorrow(t *testing.T) {
	const emod = "src/cfe/Р/Catalogs/Т/Ext/ObjectModule.bsl"
	const mod = "src/cf/Catalogs/Т/Ext/ObjectModule.bsl"
	const obj = `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Catalog uuid="1"><Properties><Name>Т</Name></Properties><ChildObjects>%s` +
		`</ChildObjects></Catalog></MetaDataObject>`
	const attr = `<Attribute uuid="2"><Properties><Name>Артикул</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties>` +
		`</Attribute>`
	const ts = `<TabularSection uuid="3"><Properties><Name>Состав</Name></Properties><ChildObjects/></TabularSection>`
	drafts := map[string]string{
		emod: "Процедура ПередЗаписью(Отказ)\n\tЕсли Артикул = \"\" Тогда\n\t\tОтказ = Состав.Количество() = 0;\n" +
			"\tКонецЕсли;\n\tА = ЭтотОбъект.Артикул + Наименование;\n\tБ = Ссылка;\nКонецПроцедуры\n",
		mod: "Процедура П()\n\tА = Артикул + Состав.Количество();\nКонецПроцедуры\n",
	}
	open := func(adopted string, ds map[string]string) *source.Repo {
		dir := t.TempDir()
		files := map[string]string{
			"_extensions_ordered.json":          `["Р"]`,
			"_catalog.json":                     `{"common": {}, "global": {}, "objects": {"Catalog.т": "Т"}}`,
			"files/src/cf/Configuration.xml":    "<Configuration><ChildObjects/></Configuration>",
			"files/src/cf/Catalogs/Т.xml":       fmt.Sprintf(obj, attr+ts),
			"files/src/cfe/Р/Configuration.xml": "<Configuration><ChildObjects><Catalog>Т</Catalog></ChildObjects></Configuration>",
		}
		if adopted != "" {
			files["files/src/cfe/Р/Catalogs/Т.xml"] = fmt.Sprintf(obj, adopted)
		}
		for p, x := range ds {
			files["files/"+p] = x
		}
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
		return r
	}
	const hint = " – реквизит или табличная часть основного объекта, не заимствованные расширением: пиши ЭтотОбъект.%[1]s " +
		"или заимствуй %[1]s в расширение"
	for _, c := range []struct {
		adopted string
		want    []string
	}{
		{"", []string{
			emod + ":2 ПередЗаписью: Переменная не определена (Артикул)" + fmt.Sprintf(hint, "Артикул"),
			emod + ":3 ПередЗаписью: Переменная не определена (Состав)" + fmt.Sprintf(hint, "Состав"),
		}},
		{ts, nil},
	} {
		ext := map[string]string{emod: drafts[emod]}
		got, err := draftCompile(open(c.adopted, nil), open(c.adopted, ext), ext)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Fatalf("заимствовано %q:\n%s\nждали:\n%s", c.adopted, strings.Join(got, "\n"), strings.Join(c.want, "\n"))
		}
		if c.adopted != "" { // тот же XML объекта – из черновика: видна только заимствованная ТЧ
			x := "src/cfe/Р/Catalogs/Т.xml"
			ext[x] = fmt.Sprintf(obj, c.adopted)
			got, err = draftCompile(open("", nil), open("", ext), ext)
			want := emod + ":2 ПередЗаписью: Переменная не определена (Артикул)" + fmt.Sprintf(hint, "Артикул")
			if err != nil || strings.Join(got, "\n") != want {
				t.Fatalf("XML из черновика: %v\n%s\nждали:\n%s", err, strings.Join(got, "\n"), want)
			}
			delete(ext, x)
		}
		main := map[string]string{mod: drafts[mod]}
		if got, err = draftCompile(open(c.adopted, nil), open(c.adopted, main), main); err != nil || len(got) != 0 {
			t.Fatalf("основная конфигурация, заимствовано %q: %v %v", c.adopted, got, err)
		}
		// черновик с BOM (checkStyle – по файлу графа) и обёрткой модуля: файл читается без BOM, черновик – тоже
		main = map[string]string{mod: "\ufeff#Если Не МобильныйАвтономныйСервер Тогда\n" + drafts[mod] + "#КонецЕсли\n"}
		if got, err = draftCompile(open(c.adopted, nil), open(c.adopted, main), main); err != nil || len(got) != 0 {
			t.Fatalf("основная конфигурация с BOM, заимствовано %q: %v %v", c.adopted, got, err)
		}
	}
	// &ИзменениеИКонтроль (проба 111): текст основного метода читает реквизит законно, вставка – нет
	baseMod := map[string]string{mod: "Процедура П()\n\tА = Артикул;\nКонецПроцедуры\n"}
	ext := map[string]string{emod: "&ИзменениеИКонтроль(\"П\")\nПроцедура Р_П()\n\tА = Артикул;\n#Вставка\n" +
		"\tБ = Состав.Количество();\n#КонецВставки\nКонецПроцедуры\n"}
	both := map[string]string{mod: baseMod[mod], emod: checkExtPrep(ext[emod])} // как кладёт проверка
	got, err := draftCompile(open("", baseMod), open("", both), ext)
	want := emod + ":5 Р_П: Переменная не определена (Состав)" + fmt.Sprintf(hint, "Состав")
	if err != nil || strings.Join(got, "\n") != want {
		t.Fatalf("&ИзменениеИКонтроль: %v\n%s\nждали:\n%s", err, strings.Join(got, "\n"), want)
	}
	// модуль под «#Если Не МобильныйАвтономныйСервер Тогда» 1С компилирует (черновик D0, 03.11) – судим
	ext = map[string]string{emod: "#Если Не МобильныйАвтономныйСервер Тогда\n" + drafts[emod] + "#КонецЕсли\n"}
	got, err = draftCompile(open("", nil), open("", ext), ext)
	want = emod + ":3 ПередЗаписью: Переменная не определена (Артикул)" + fmt.Sprintf(hint, "Артикул") + "\n" +
		emod + ":4 ПередЗаписью: Переменная не определена (Состав)" + fmt.Sprintf(hint, "Состав")
	if err != nil || strings.Join(got, "\n") != want {
		t.Fatalf("Не МобильныйАвтономныйСервер: %v\n%s\nждали:\n%s", err, strings.Join(got, "\n"), want)
	}
	// реквизит, который процедура присваивает ниже (D1: Статус): подсказка – ЭтотОбъект, не «присвой до чтения»
	// (присвоенное выше – новая переменная вместо реквизита)
	ext = map[string]string{emod: "Процедура П()\n\tЕсли Артикул = \"\" Тогда\n\t\tАртикул = \"а\";\n\tКонецЕсли;\nКонецПроцедуры\n"}
	got, err = draftCompile(open("", nil), open("", ext), ext)
	want = emod + ":2 П: Переменная не определена (Артикул)" + fmt.Sprintf(hint, "Артикул")
	if err != nil || strings.Join(got, "\n") != want {
		t.Fatalf("присвоен ниже: %v\n%s\nждали:\n%s", err, strings.Join(got, "\n"), want)
	}
}
