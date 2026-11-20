// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go: engine repost, base.Ext) Проведение «после» правки: файлы каталога --patch поверх коммита графа; форма
// документа при открытии (--form); проведение кодом (--code).
package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/forms"
)

func TestRepostPatch(t *testing.T) {
	const mod = "Catalogs/Т/Ext/ObjectModule.bsl"
	repo := compileRepo(t, map[string]string{"files/src/cf/" + mod: "Процедура Было()\nКонецПроцедуры\n"})
	saved := forms.OpenRepo
	defer func() { forms.OpenRepo = saved; forms.SetCanvasRepo("test-repo", false, nil) }()
	forms.OpenRepo = func(string, bool) (*source.Repo, error) { return repo, nil }

	dir := t.TempDir()
	p := filepath.Join(dir, "src", "cf", filepath.FromSlash(mod))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("Процедура Стало()\nКонецПроцедуры\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := repostPatch("test-repo", dir); err != nil {
		t.Fatal(err)
	}
	got, ok, err := forms.CanvasRepo("test-repo", false).Read(mod, "")
	if err != nil || !ok || !strings.Contains(got, "Стало") {
		t.Errorf("прогон читает %q (%v, %v), ждали модуль правки", got, ok, err)
	}
	if was, _, _ := repo.Read(mod, ""); !strings.Contains(was, "Было") {
		t.Errorf("исходная конфигурация поменялась: %q", was)
	}

	stray := t.TempDir()
	if err := os.WriteFile(filepath.Join(stray, "x.bsl"), []byte("//"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := repostPatch("test-repo", stray); err == nil || !strings.Contains(err.Error(), "не от корня репо") {
		t.Errorf("файл вне src/cf: ошибка %v, ждали «не от корня репо»", err)
	}
}

const (
	repostTestNS = `xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" version="2.20"`
	repostTestLogform = `xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config"`
	repostTestForm = "files/src/cf/Documents/Д/Forms/ФормаДокумента/Ext/Form"
)

// repostTestRepo – синтетический граф name с документом Д (posting – проводится; реквизит Флаг и табличная часть
// Товары с колонкой Серия, форма ФормаДокумента: formItems – элементы, formModule – модуль) и файлами more; прогоны
// repost читают его, base.Ext включён – до конца теста.
func repostTestRepo(t *testing.T, name string, posting bool, formItems, formEvents, formModule string,
	more map[string]string) {
	t.Helper()
	post := ""
	if posting {
		post = "<Posting>Allow</Posting>"
	}
	files := map[string]string{
		"_extensions_ordered.json": `[]`,
		"_catalog.json":            `{"common": {}, "global": {}, "objects": {"Document.д": "Д"}}`,
		"files/src/cf/Documents/Д.xml": `<?xml version="1.0" encoding="UTF-8"?>` + "\n<MetaDataObject " +
			repostTestNS + `><Document><Properties><Name>Д</Name>` + post +
			`<DefaultObjectForm>Document.Д.Form.ФормаДокумента</DefaultObjectForm>` +
			`</Properties><ChildObjects><Attribute><Properties><Name>Флаг</Name><Type><v8:Type>xs:boolean</v8:Type>` +
			`</Type></Properties></Attribute><TabularSection><Properties><Name>Товары</Name></Properties>` +
			`<ChildObjects><Attribute><Properties><Name>Серия</Name><Type><v8:Type>xs:string</v8:Type></Type>` +
			`</Properties></Attribute></ChildObjects></TabularSection><Form>ФормаДокумента</Form></ChildObjects>` +
			`</Document></MetaDataObject>`,
		repostTestForm + ".xml": `<?xml version="1.0" encoding="UTF-8"?>` + "\n<Form " + repostTestLogform +
			`><Events>` + formEvents + `</Events><ChildItems>` + formItems + `</ChildItems>` +
			`<Attributes><Attribute name="Объект" id="4"><Type><v8:Type>cfg:DocumentObject.Д</v8:Type></Type>` +
			`<MainAttribute>true</MainAttribute></Attribute></Attributes></Form>`,
		repostTestForm + "/Module.bsl": formModule,
	}
	maps.Copy(files, more)
	dir := t.TempDir()
	for rel, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	repo := source.Open(name, "abc", "src/cf", dir)
	repo.Absent = func(string) bool { return true }
	// опций и синонимов у пробы нет: сервисы графа не нужны, тест не зависит от контура
	repo.Call = func(_, raw string, _ any, _ time.Duration, _ int) (int, []byte, error) {
		if strings.HasSuffix(raw, "/functional-option-values") {
			return 200, canon.PyDumps(canon.O("options", canon.Obj{}), false), nil
		}
		return 200, canon.PyDumps(canon.O("data", []any{}), false), nil
	}
	saved, savedExt := forms.OpenRepo, base.Ext
	t.Cleanup(func() { forms.OpenRepo, base.Ext = saved, savedExt; forms.SetCanvasRepo(name, false, nil) })
	forms.OpenRepo = func(string, bool) (*source.Repo, error) { return repo, nil }
	base.Ext = true
}

// Форма документа базы при открытии (--form): элементы формы, скрытые в Form.xml и кодом при создании – по данным
// документа.
func TestRepostForm(t *testing.T) {
	repostTestRepo(t, "test-form", false,
		`<InputField name="Поле1" id="1"><DataPath>Объект.Number</DataPath></InputField>`+
			`<InputField name="Скрытое" id="2"><DataPath>Объект.Флаг</DataPath><Visible>false</Visible></InputField>`+
			`<InputField name="Поле2" id="3"><DataPath>Объект.Флаг</DataPath></InputField>`,
		`<Event name="OnCreateAtServer">ПриСозданииНаСервере</Event>`,
		"&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n"+
			"\tЭлементы.Поле2.Видимость = Объект.Флаг;\nКонецПроцедуры\n", nil)

	for _, flag := range []bool{true, false} {
		rec := repostForm("test-form", repostDoc{id: "1", object: "Документ.Д", sdate: "01.01.2026",
			data: canon.O("Флаг", flag)}, nil, nil)
		got := map[string]string{}
		for _, kv := range rec {
			switch kv.K {
			case "error":
				t.Fatalf("Флаг=%v: %v", flag, kv.V)
			case "form", "hidden":
				for _, x := range kv.V.(canon.Obj) {
					got[x.K] = kv.K
				}
			case "names":
				if fmt.Sprint(kv.V) != "[Поле1 Поле2 Скрытое]" {
					t.Errorf("Флаг=%v: names %v, ждали элементы Form.xml", flag, kv.V)
				}
			}
		}
		want := map[string]string{"Поле1": "form", "Скрытое": "hidden", "Поле2": "hidden"}
		if flag {
			want["Поле2"] = "form"
		}
		for n, w := range want {
			if got[n] != w {
				t.Errorf("Флаг=%v: %s – %q, ждали %q (%v)", flag, n, got[n], w, got)
			}
		}
	}
}

// Проведение кодом (--code): форма не открывается, её ПередЗаписью и проверку заполнения платформа при записи из кода
// не зовёт – документ, который форма не проводит, код проводит, как эталон 1С (Записать(Проведение) программно).
func TestRepostCode(t *testing.T) {
	repostTestRepo(t, "test-code", true, `<InputField name="Поле1" id="1"><DataPath>Объект.Флаг</DataPath></InputField>`,
		`<Event name="BeforeWrite">ПередЗаписью</Event>`,
		"&НаКлиенте\nПроцедура ПередЗаписью(Отказ, ПараметрыЗаписи)\n\tЕсли Объект.Флаг Тогда\n\t\tОтказ = Истина;\n"+
			"\tКонецЕсли;\nКонецПроцедуры\n",
		map[string]string{"files/src/cf/Documents/Д/Ext/ObjectModule.bsl": "Процедура ОбработкаПроверкиЗаполнения(" +
			"Отказ, ПроверяемыеРеквизиты)\n\tЕсли Не Флаг Тогда\n\t\tОтказ = Истина;\n\tКонецЕсли;\nКонецПроцедуры\n\n" +
			"Процедура ОбработкаПроведения(Отказ, РежимПроведения)\nКонецПроцедуры\n"})

	for _, c := range []struct {
		flag, code bool
		written    bool
		why        string
	}{
		{false, false, false, "проверка заполнения: Отказ"},
		{true, false, false, "ПередЗаписью формы: Отказ"},
		{false, true, true, ""},
		{true, true, true, ""},
	} {
		rec := repostOne("test-code", repostDoc{id: "1", object: "Документ.Д", sdate: "01.01.2026",
			data: canon.O("Флаг", c.flag)}, nil, nil, "", c.code)
		got := map[string]any{}
		for _, kv := range rec {
			got[kv.K] = kv.V
		}
		if got["error"] != nil {
			t.Fatalf("Флаг=%v code=%v: %v", c.flag, c.code, got["error"])
		}
		if got["written"] != c.written || c.why != "" && fmt.Sprint(got["why"]) != c.why {
			t.Errorf("Флаг=%v code=%v: written %v (%v), ждали %v (%q)", c.flag, c.code, got["written"], got["why"],
				c.written, c.why)
		}
	}
}

func TestRepostCodeWithoutForm(t *testing.T) {
	const docXML = `<MetaDataObject ` + repostTestNS +
		`><Document><Properties><Name>Д</Name><Posting>Allow</Posting></Properties><ChildObjects>` +
		`<Attribute><Properties><Name>Флаг</Name><Type><v8:Type>xs:boolean</v8:Type></Type></Properties></Attribute>` +
		`</ChildObjects></Document></MetaDataObject>`
	const module = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    Если Флаг Тогда
        Отказ = Истина;
    КонецЕсли;
КонецПроцедуры
`
	for _, tc := range []struct {
		name, object, path, xml string
	}{
		{"no-default", "Документ.Д", "files/src/cf/Documents/Д.xml", docXML},
		{"message", "Документ.Д", repostTestForm + ".xml",
			`<Form ` + repostTestLogform + `><ChildItems><LabelDecoration name="Текст" id="1"/></ChildItems></Form>`},
		{"missing-xml", "Документ.Д.Форма.Другая", repostTestForm + ".xml", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := "test-code-" + tc.name
			repostTestRepo(t, name, true, "", "", "", map[string]string{
				tc.path: tc.xml,
				"files/src/cf/Documents/Д/Ext/ObjectModule.bsl": module,
			})
			for _, flag := range []bool{false, true} {
				doc := repostDoc{id: "1", object: tc.object, data: canon.O("Флаг", flag)}
				got := repostOne(name, doc, nil, nil, "", true)
				written, _ := got.Get("written")
				err, _ := got.Get("error")
				if err != nil || written != !flag {
					t.Errorf("Флаг=%v: %s", flag, canon.Encode(got))
				}
			}
			base.Ext = false
			old := repostOne(name, repostDoc{id: "1", object: tc.object}, nil, nil, "", true)
			if written, _ := old.Get("written"); written != nil {
				t.Errorf("режим без Ext: %s", canon.Encode(old))
			}
		})
	}
}

func TestRepostExistingRegisterRows(t *testing.T) {
	const module = `
Процедура ПередЗаписью(Отказ, РежимЗаписи, РежимПроведения)
	Запрос = Новый Запрос("ВЫБРАТЬ ПЕРВЫЕ 1 ИСТИНА КАК Оплачен
	|ИЗ РегистрСведений.Оплаты КАК Оплаты
	|ГДЕ Оплаты.Документ = &Документ");
	Запрос.УстановитьПараметр("Документ", Ссылка);
	Отказ = Не Запрос.Выполнить().Пустой();
КонецПроцедуры
`
	repostTestRepo(t, "test-existing-register", true, "", "", "", map[string]string{
		"_catalog.json": `{"common": {}, "global": {}, "objects": {"Document.д": "Д", "InformationRegister.оплаты": "Оплаты"}}`,
		"files/src/cf/Documents/Д/Ext/ObjectModule.bsl": module,
		"files/src/cf/InformationRegisters/Оплаты.xml": `<MetaDataObject ` + repostTestNS +
			`><InformationRegister><Properties><Name>Оплаты</Name><InformationRegisterPeriodicity>Nonperiodical</InformationRegisterPeriodicity><WriteMode>Independent</WriteMode></Properties>` +
			`<ChildObjects><Dimension><Properties><Name>Документ</Name><Type><v8:Type>cfg:DocumentRef.Д</v8:Type></Type></Properties></Dimension></ChildObjects>` +
			`</InformationRegister></MetaDataObject>`,
	})
	const table = "РегистрСведений.Оплаты"
	rows := []any{rt.NewDict("Документ", rt.NewDict("ref", "paid", "type", "Документ.Д"))}
	for _, tc := range []struct {
		name, id string
		data     *rt.Dict
		ext      bool
		written  bool
		asked    bool
	}{
		{"paid", "paid", rt.NewDict("tables", rt.NewDict(table, rows)), true, false, false},
		{"unpaid", "unpaid", rt.NewDict("tables", rt.NewDict(table, rows)), true, true, false},
		{"missing", "paid", rt.NewDict(), true, true, true},
		{"oracle", "paid", rt.NewDict("tables", rt.NewDict(table, rows)), false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base.Ext = tc.ext
			rec := repostOne("test-existing-register", repostDoc{id: tc.id, object: "Документ.Д", sdate: "01.01.2026"},
				nil, rt.NewBaseData(tc.data), "", true)
			written, _ := rec.Get("written")
			asked, _ := rec.Get("base_asked")
			err, _ := rec.Get("error")
			if err != nil || written != tc.written || strings.Contains(string(canon.Encode(asked)), table) != tc.asked {
				t.Errorf("written=%v, base_asked=%v, error=%v, ожидали written=%v, таблица запрошена=%v",
					written, asked, err, tc.written, tc.asked)
			}
		})
	}
}

func TestRepostCodeException(t *testing.T) {
	const module = `
Процедура ПередЗаписью(Отказ, РежимЗаписи, РежимПроведения)
	Если Флаг Тогда
		ПрерватьЗапись();
	ИначеЕсли Товары[0].Серия = "assumed" Тогда
		Если Не НеизвестноеЗначение() Тогда
			ПрерватьЗапись();
		КонецЕсли;
	Иначе
		Попытка
			ПрерватьЗапись();
		Исключение
			Возврат;
		КонецПопытки;
	КонецЕсли;
КонецПроцедуры

Процедура ПрерватьЗапись()
	ВызватьИсключение "Запись невозможна";
КонецПроцедуры
`
	repostTestRepo(t, "test-code-exception", true, "", "", "",
		map[string]string{"files/src/cf/Documents/Д/Ext/ObjectModule.bsl": module})
	for _, tc := range []struct {
		name      string
		ext, flag bool
		written   bool
	}{
		{"escaped", true, true, false},
		{"caught", true, false, true},
		{"assumed", true, false, true},
		{"oracle", false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base.Ext = tc.ext
			rec := repostOne("test-code-exception", repostDoc{id: "1", object: "Документ.Д", sdate: "01.01.2026",
				data: canon.O("Флаг", tc.flag, "Товары", []any{canon.O("Серия", tc.name)})}, nil, nil, "", true)
			err, _ := rec.Get("error")
			written, _ := rec.Get("written")
			why, _ := rec.Get("why")
			if err != nil || written != tc.written || !tc.written && why != "ПередЗаписью объекта: исключение" {
				t.Errorf("written=%v, why=%v, error=%v, ожидали written=%v", written, why, err, tc.written)
			}
		})
	}
}

// Причина отказа словами 1С: сообщения пользователю за прогон – в messages итога, текст один раз; запись журнала
// регистрации пользователь не видит.
func TestRepostMessages(t *testing.T) {
	const module = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
	ЗаписьЖурналаРегистрации("Замер", УровеньЖурналаРегистрации.Ошибка, , , "в журнал, не пользователю");
	Если Флаг Тогда
		Сообщение = Новый СообщениеПользователю;
		Сообщение.Текст = "Флаг не снят";
		Сообщение.Сообщить();
		Сообщить("Флаг не снят");
		Отказ = Истина;
	КонецЕсли;
КонецПроцедуры
`
	repostTestRepo(t, "test-code-messages", true, "", "", "",
		map[string]string{"files/src/cf/Documents/Д/Ext/ObjectModule.bsl": module})
	for _, flag := range []bool{true, false} {
		rec := repostOne("test-code-messages", repostDoc{id: "1", object: "Документ.Д", sdate: "01.01.2026",
			data: canon.O("Флаг", flag)}, nil, nil, "", true)
		msgs, _ := rec.Get("messages")
		want := string(canon.Encode([]any{}))
		if flag {
			want = string(canon.Encode([]any{canon.O("text", "Флаг не снят")}))
		}
		if got := string(canon.Encode(msgs)); got != want {
			t.Errorf("Флаг=%v: messages %s, ждали %s (итог %s)", flag, got, want, canon.Encode(rec))
		}
	}
}

// Коллекция в колонке табличной части перед проведением под условием (режим допущений): заполненность – по строкам
// коллекции на этом пути; у Python – filled(v) без пути и AttributeError, документ не исполнялся (PYBUGS.md).
func TestRepostCollColumn(t *testing.T) {
	repostTestRepo(t, "test-coll", true, `<InputField name="Поле1" id="1"><DataPath>Объект.Флаг</DataPath></InputField>`,
		"", "", map[string]string{"files/src/cf/Documents/Д/Ext/ObjectModule.bsl": "Процедура ПередЗаписью(Отказ, " +
			"РежимЗаписи, РежимПроведения)\n\tЕсли Флаг Тогда\n\t\tДля Каждого Стр Из Товары Цикл\n" +
			"\t\t\tСтр.Серия = Новый Массив;\n\t\tКонецЦикла;\n\tКонецЕсли;\nКонецПроцедуры\n\n" +
			"Процедура ОбработкаПроведения(Отказ, РежимПроведения)\nКонецПроцедуры\n"})
	for _, code := range []bool{false, true} {
		rec := repostOne("test-coll", repostDoc{id: "1", object: "Документ.Д", sdate: "01.01.2026",
			data: canon.O("Флаг", true, "Товары", []any{canon.O("Серия", "А")})}, nil, nil, "", code)
		got := map[string]any{}
		for _, kv := range rec {
			got[kv.K] = kv.V
		}
		if got["error"] != nil || got["written"] != true {
			t.Errorf("code=%v: written %v (%v), ошибка %v – ждали проведён", code, got["written"], got["why"],
				got["error"])
		}
	}
}

// Проведение кодом 1С исполняет до конца, как «Провести» формы: вложенный вызов (общий модуль из общего модуля) –
// с остатком бюджета вызова верхнего уровня, а не с урезанным по уровню (у записи из кода было «вне бюджета»: итог
// неизвестен, движения ERP не строились).
func TestRepostCodeBudget(t *testing.T) {
	repostTestRepo(t, "test-budget", true, `<InputField name="Поле1" id="1"><DataPath>Объект.Флаг</DataPath></InputField>`,
		"", "", map[string]string{
			"_catalog.json":                    `{"common": {"м": "М"}, "global": {}, "objects": {"Document.д": "Д"}}`,
			"files/src/cf/CommonModules/М.xml": "<Properties><Server>true</Server></Properties>",
			"files/src/cf/CommonModules/М/Ext/Module.bsl": "Функция А() Экспорт\n\tВозврат Б();\nКонецФункции\n\n" +
				"Функция Б()\n\tХ = 0;\n\tДля Н = 1 По 300 Цикл\n\t\tДля Сч = 1 По 300 Цикл\n\t\t\tХ = Сч;\n" +
				"\t\tКонецЦикла;\n\tКонецЦикла;\n\tВозврат Х > 0;\nКонецФункции\n",
			"files/src/cf/Documents/Д/Ext/ObjectModule.bsl": "Процедура ОбработкаПроведения(Отказ, РежимПроведения)\n" +
				"\tЕсли Не М.А() Тогда\n\t\tОтказ = Истина;\n\tКонецЕсли;\nКонецПроцедуры\n"})
	for _, code := range []bool{false, true} {
		rec := repostOne("test-budget", repostDoc{id: "1", object: "Документ.Д", sdate: "01.01.2026",
			data: canon.O("Флаг", true)}, nil, nil, "", code)
		got := map[string]any{}
		for _, kv := range rec {
			got[kv.K] = kv.V
		}
		if got["error"] != nil || got["written"] != true {
			t.Errorf("code=%v: written %v (%v), ошибка %v, заметки %v – ждали проведён", code, got["written"],
				got["why"], got["error"], got["notes"])
		}
	}
}

// Неопределено в реквизит одного типа («ЭтотОбъект[Имя] = Неопределено», как ОчиститьНеиспользуемыеРеквизиты ERP
// перед записью) платформа приводит к пустому значению типа: дальше в реквизите Ложь, а не Неопределено (у Python в
// данных объекта Неопределено – запрос проведения по своему документу не знал значения колонки).
func TestRepostClearedAttr(t *testing.T) {
	const module = `
Процедура ПередЗаписью(Отказ, РежимЗаписи, РежимПроведения)
	ЭтотОбъект["Флаг"] = Неопределено;
КонецПроцедуры

Процедура ОбработкаПроведения(Отказ, РежимПроведения)
	Если Флаг = Ложь Тогда
		Отказ = Истина;
	КонецЕсли;
КонецПроцедуры
`
	repostTestRepo(t, "test-cleared-attr", true, "", "", "",
		map[string]string{"files/src/cf/Documents/Д/Ext/ObjectModule.bsl": module})
	for _, tc := range []struct {
		name    string
		ext     bool
		written bool
	}{
		{"ext", true, false},
		{"oracle", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base.Ext = tc.ext
			rec := repostOne("test-cleared-attr", repostDoc{id: "1", object: "Документ.Д", sdate: "01.01.2026",
				data: canon.O("Флаг", true)}, nil, nil, "", true)
			err, _ := rec.Get("error")
			written, _ := rec.Get("written")
			if err != nil || written != tc.written {
				t.Errorf("written=%v, error=%v, ожидали written=%v: %s", written, err, tc.written, canon.Encode(rec))
			}
		})
	}
}

// ПолучитьФункциональнуюОпцию(Имя, Параметры) с данными базы (rt/ext_fo_params.go): опция в ресурсе периодического
// регистра – по записям отбора; записей нет – Ложь; первая запись позже периода и без Ext – неизвестно (запись не
// отменена).
func TestRepostFoParams(t *testing.T) {
	const module = `
Процедура ПередЗаписью(Отказ, РежимЗаписи, РежимПроведения)
	Отказ = Не ПолучитьФункциональнуюОпцию("Плательщик", Новый Структура("Документ, Период", Ссылка, '20260115'));
КонецПроцедуры
`
	repostTestRepo(t, "test-fo-params", true, "", "", "", map[string]string{
		"_catalog.json":                                 `{"common": {}, "global": {}, "objects": {"Document.д": "Д", "InformationRegister.настройки": "Настройки"}}`,
		"_functional_option_locations.json":             `{"Плательщик": "InformationRegister.Настройки.Resource.Плательщик"}`,
		"_functional_option_params.json":                `{"Документ": ["Catalog.Т", "InformationRegister.Настройки.Dimension.Документ"]}`,
		"files/src/cf/Documents/Д/Ext/ObjectModule.bsl": module,
		"files/src/cf/InformationRegisters/Настройки.xml": `<MetaDataObject ` + repostTestNS +
			`><InformationRegister><Properties><Name>Настройки</Name><InformationRegisterPeriodicity>Month</InformationRegisterPeriodicity><WriteMode>Independent</WriteMode></Properties>` +
			`<ChildObjects><Dimension><Properties><Name>Документ</Name><Type><v8:Type>cfg:DocumentRef.Д</v8:Type></Type></Properties></Dimension>` +
			`<Resource><Properties><Name>Плательщик</Name><Type><v8:Type>xs:boolean</v8:Type></Type></Properties></Resource></ChildObjects>` +
			`</InformationRegister></MetaDataObject>`,
	})
	const table = "РегистрСведений.Настройки"
	rec := func(id, period string, on bool) any {
		return rt.NewDict("Документ", rt.NewDict("ref", id, "type", "Документ.Д"), "Период", period, "Плательщик", on)
	}
	for _, tc := range []struct {
		name    string
		rows    []any
		ext     bool
		written any // nil – запись решают неизвестные данные
	}{
		{"payer", []any{rec("d", "01.07.2025 00:00:00", true), rec("x", "01.07.2025 00:00:00", false)}, true, true},
		{"not-payer", []any{rec("d", "01.07.2025 00:00:00", false)}, true, false},
		{"no-records", []any{rec("x", "01.07.2025 00:00:00", true)}, true, false},
		{"changed", []any{rec("d", "01.07.2025 00:00:00", true), rec("d", "01.12.2025 00:00:00", false)}, true, nil},
		{"later", []any{rec("d", "01.03.2026 00:00:00", true)}, true, nil},
		{"oracle", []any{rec("d", "01.07.2025 00:00:00", true)}, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base.Ext = tc.ext
			got := repostOne("test-fo-params", repostDoc{id: "d", object: "Документ.Д", sdate: "01.01.2026"}, nil,
				rt.NewBaseData(rt.NewDict("tables", rt.NewDict(table, tc.rows))), "", true)
			err, _ := got.Get("error")
			written, _ := got.Get("written")
			if err != nil || written != tc.written {
				t.Errorf("written=%v, error=%v, ожидали written=%v: %s", written, err, tc.written, canon.Encode(got))
			}
		})
	}
}
