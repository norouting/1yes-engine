// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): сценарий формы «при X» по перебору значений правки модуля формы.
package flows

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

const extFormWitPath = "src/cf/Documents/Тест/Forms/ФормаДокумента/Ext/Form/Module.bsl"

// extFormWitRepo – документ Тест с формой: поле Вид; модуль формы text, extra – в Form.xml после реквизитов
// («<Attribute » – реквизитом формы).
func extFormWitRepo(t *testing.T, text string, extra ...string) *source.Repo {
	t.Helper()
	return extFormWitRepoFiles(t, map[string]string{extFormWitPath: text}, extra...)
}

// extFormWitRepoFiles – то же с модулями mods (путь → текст).
func extFormWitRepoFiles(t *testing.T, mods map[string]string, extra ...string) *source.Repo {
	t.Helper()
	dir := t.TempDir()
	attrs, items := "", ""
	extra = slices.DeleteFunc(slices.Clone(extra), func(x string) bool {
		switch {
		case strings.HasPrefix(x, "<Attribute "):
			attrs += x
		case strings.HasPrefix(x, "<RadioButtonField "), strings.HasPrefix(x, "<Table "),
			strings.HasPrefix(x, "<InputField "):
			items += x
		default:
			return false
		}
		return true
	})
	files := map[string]string{
		"src/cf/Documents/Тест.xml": `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <Document uuid="00000000-0000-0000-0000-000000000001">
    <Properties><Name>Тест</Name><DefaultObjectForm>Document.Тест.Form.ФормаДокумента</DefaultObjectForm></Properties>
    <ChildObjects>
      <Attribute uuid="1"><Properties><Name>Вид</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>
      <Form>ФормаДокумента</Form>
    </ChildObjects>
  </Document>
</MetaDataObject>`,
		"src/cf/Documents/Тест/Forms/ФормаДокумента/Ext/Form.xml": `<?xml version="1.0" encoding="UTF-8"?>
<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config">
  <Events><Event name="OnCreateAtServer">ПриСозданииНаСервере</Event></Events>
  <ChildItems><InputField name="Вид" id="1"><DataPath>Объект.Вид</DataPath></InputField>` + items + `</ChildItems>
  <Attributes><Attribute name="Объект" id="1"><Type><v8:Type>cfg:DocumentObject.Тест</v8:Type></Type><MainAttribute>true</MainAttribute></Attribute>` + attrs + `</Attributes>
` + strings.Join(extra, "") + `</Form>`,
		"_catalog.json": `{"common": {}, "global": {}, "objects": {"Document.тест": "Тест"}}`,
	}
	maps.Copy(files, mods)
	for p, x := range files {
		c := filepath.Join(dir, "files", p)
		if p == "_catalog.json" {
			c = filepath.Join(dir, p)
		}
		if err := os.MkdirAll(filepath.Dir(c), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(c, []byte(x), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	repo := source.Open("test-repo", "abc", "src/cf", dir)
	repo.Absent = func(string) bool { return true }
	repo.Call = func(string, string, any, time.Duration, int) (int, []byte, error) { // поиск по коду – пусто
		return 200, canon.Encode(canon.O("matches", []any{}, "total", 0, "commit_sha", "abc")), nil
	}
	return repo
}

func TestExtFormWitness(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const head = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n"
	cases := []struct{ name, a, b, label string }{
		// строка правки убрана, условие пути – параметр формы
		{"оператор", "\tЕсли Параметры.Скрыть Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\n",
			"\tЕсли Параметры.Скрыть Тогда\n\t\t//Элементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\n",
			"сценарий формы при Параметры.Скрыть = Истина"},
		// значение поменялось, условие пути не в самой правке (ExtAssume)
		{"значение", "\tЕсли Параметры.Скрыть Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\n",
			"\tЕсли Параметры.Скрыть Тогда\n\t\tЭлементы.Вид.Видимость = Истина;\n\tКонецЕсли;\n",
			"сценарий формы при Параметры.Скрыть = Истина"},
		// реквизит объекта: у нового известен (Проведен – Ложь) – данными сценария
		{"реквизит", "\tЕсли Объект.Проведен Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\n",
			"\tЕсли Объект.Проведен Тогда\n\t\tЭлементы.Вид.Видимость = Истина;\n\tКонецЕсли;\n",
			"сценарий формы при Объект.Проведен = Истина"},
		// параметр формы с типом: не передан – пусто (известен), – данными сценария
		{"параметр с типом", "\tЕсли Параметры.Скрыть Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\n",
			"\tЕсли Параметры.Скрыть Тогда\n\t\tЭлементы.Вид.Видимость = Истина;\n\tКонецЕсли;\n",
			"сценарий формы при Параметры.Скрыть = Истина"},
		// строка сравнения – допущением (у порта – только булево, число, дата, тип, предопределённое)
		{"строка", "\tЕсли Параметры.Вид = \"Цены\" Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\n",
			"\tЕсли Параметры.Вид = \"Цены\" Тогда\n\t\tЭлементы.Вид.Видимость = Истина;\n\tКонецЕсли;\n",
			`сценарий формы при Параметры.Вид = "Цены"`},
		// функция модуля, которая возвращает строку, – её значением
		{"функция-константа", "\tЕсли Параметры.Вид = ИмяВида() Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\n",
			"\tЕсли Параметры.Вид = ИмяВида() Тогда\n\t\tЭлементы.Вид.Видимость = Истина;\n\tКонецЕсли;\n",
			`сценарий формы при Параметры.Вид = "Цены"`},
		// имя из параметра формы с типом (не передан – пусто, известно): реквизит формы через Свойство и
		// переменная присваиванием – данными параметра
		{"реквизит из параметра", "\tПараметры.Свойство(\"ВидЦен\", ВидФормы);\n\tЕсли ВидФормы = \"Цены\" Тогда\n" +
			"\t\tЭлементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\n",
			"\tПараметры.Свойство(\"ВидЦен\", ВидФормы);\n\tЕсли ВидФормы = \"Цены\" Тогда\n" +
				"\t\tЭлементы.Вид.Видимость = Истина;\n\tКонецЕсли;\n",
			`сценарий формы при ВидФормы = "Цены"`},
		// и из другого параметра под условием, что его передали, – данными первого
		{"реквизит из параметра и другого", "\tПараметры.Свойство(\"ВидЦен\", ВидФормы);\n" +
			"\tЕсли Параметры.Свойство(\"Другой\") Тогда\n\t\tВидФормы = Параметры.Другой;\n\tКонецЕсли;\n" +
			"\tЕсли ВидФормы = \"Цены\" Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\n",
			"\tПараметры.Свойство(\"ВидЦен\", ВидФормы);\n" +
				"\tЕсли Параметры.Свойство(\"Другой\") Тогда\n\t\tВидФормы = Параметры.Другой;\n\tКонецЕсли;\n" +
				"\tЕсли ВидФормы = \"Цены\" Тогда\n\t\tЭлементы.Вид.Видимость = Истина;\n\tКонецЕсли;\n",
			`сценарий формы при ВидФормы = "Цены"`},
		{"переменная из параметра", "\tВ = Параметры.ВидЦен;\n\tЕсли В = \"Цены\" Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n" +
			"\tКонецЕсли;\n",
			"\tВ = Параметры.ВидЦен;\n\tЕсли В = \"Цены\" Тогда\n\t\tЭлементы.Вид.Видимость = Истина;\n\tКонецЕсли;\n",
			`сценарий формы при В = "Цены"`},
		{"свойство элемента из параметра", "\tЭлементы.Вид.Подсказка = Параметры.ВидЦен;\n" +
			"\tЕсли Элементы.Вид.Подсказка = \"Цены\" Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\n",
			"\tЭлементы.Вид.Подсказка = Параметры.ВидЦен;\n" +
				"\tЕсли Элементы.Вид.Подсказка = \"Цены\" Тогда\n\t\tЭлементы.Вид.Видимость = Истина;\n\tКонецЕсли;\n",
			`сценарий формы при Элементы.Вид.Подсказка = "Цены"`},
		{"реквизит из параметра через БСП", "\tВидФормы = ОбщегоНазначенияКлиентСервер.СвойствоСтруктуры(Параметры, " +
			"\"ВидЦен\");\n\tЕсли ВидФормы = \"Цены\" Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\n",
			"\tВидФормы = ОбщегоНазначенияКлиентСервер.СвойствоСтруктуры(Параметры, \"ВидЦен\");\n" +
				"\tЕсли ВидФормы = \"Цены\" Тогда\n\t\tЭлементы.Вид.Видимость = Истина;\n\tКонецЕсли;\n",
			`сценарий формы при ВидФормы = "Цены"`},
		// реквизит формы, которому другой обработчик модуля ставит литерал (состояние формы): ядро знает его пустым с
		// открытия – данными сценария
		{"состояние формы", "\tЕсли ФлагФормы Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\n",
			"\tЕсли ФлагФормы Тогда\n\t\tЭлементы.Вид.Видимость = Истина;\n\tКонецЕсли;\n",
			"сценарий формы при ФлагФормы = Истина"},
	}
	flag := `<Attribute name="ФлагФормы" id="3"><Type><v8:Type>xs:boolean</v8:Type></Type></Attribute>`
	const setFlag = "&НаКлиенте\nПроцедура Установить(Команда)\n\tФлагФормы = Истина;\nКонецПроцедуры\n"
	typed := `<Parameters><Parameter name="Скрыть"><Type><v8:Type>xs:boolean</v8:Type></Type></Parameter></Parameters>`
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true}
	for _, c := range cases {
		var extra []string
		if c.name == "параметр с типом" {
			extra = []string{typed}
		}
		if strings.Contains(c.name, "из параметра") {
			extra = []string{`<Attribute name="ВидФормы" id="2"><Type><v8:Type>xs:string</v8:Type></Type></Attribute>`,
				`<Parameters><Parameter name="ВидЦен"><Type><v8:Type>xs:string</v8:Type></Type></Parameter></Parameters>`}
		}
		tail := ""
		if c.name == "функция-константа" {
			tail = "&НаСервере\nФункция ИмяВида()\n\tВозврат \"Цены\"; // вид\nКонецФункции\n"
		}
		if c.name == "состояние формы" {
			extra, tail = []string{flag}, setFlag
		}
		files := func(text string) map[string]string {
			m := map[string]string{extFormWitPath: text}
			if strings.HasSuffix(c.name, "через БСП") { // СвойствоСтруктуры исполняется: параметр с типом – пусто
				m["src/cf/CommonModules/ОбщегоНазначенияКлиентСервер/Ext/Module.bsl"] = extBspStructProp
				m["src/cf/CommonModules/ОбщегоНазначенияКлиентСервер.xml"] = "<Properties><Server>true</Server></Properties>"
				m["_catalog.json"] = `{"common": {"общегоназначенияклиентсервер": "ОбщегоНазначенияКлиентСервер"}, ` +
					`"global": {}, "objects": {"Document.тест": "Тест"}}`
			}
			return m
		}
		before := extFormWitRepoFiles(t, files(head+c.a+"КонецПроцедуры\n"+tail), extra...)
		after := extFormWitRepoFiles(t, files(head+c.b+"КонецПроцедуры\n"+tail), extra...)
		got := extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}}, NewRunner(before),
			NewRunner(after))
		if len(got) != 1 {
			t.Errorf("%s: сценариев «при X» %d, ждали 1\n%s", c.name, len(got), canon.Encode(got))
			continue
		}
		s := string(canon.Encode(got[0]))
		if pstr(mustGet(got[0], "label")) != c.label || len(list(mustGet(got[0], "changes"))) == 0 ||
			!strings.Contains(s, `"Вид"`) {
			t.Errorf("%s: нет видимости Вид «%s»\n%s", c.name, c.label, s)
		}
		if c.name == "оператор" {
			if got := extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", map[Proc]bool{}}},
				NewRunner(before), NewRunner(after)); len(got) != 0 {
				t.Errorf("процедуры формы не исполнены – «при X» не нужен: %s", canon.Encode(got))
			}
		}
	}
	// реквизит формы, которому модуль литерал не ставит, – значение не достижимо, данных нет
	{
		a := head + "\tЕсли ФлагФормы Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\nКонецПроцедуры\n"
		b := head + "\tЕсли ФлагФормы Тогда\n\t\tЭлементы.Вид.Видимость = Истина;\n\tКонецЕсли;\nКонецПроцедуры\n"
		before, after := extFormWitRepo(t, a, flag), extFormWitRepo(t, b, flag)
		for _, x := range extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}},
			NewRunner(before), NewRunner(after)) {
			if len(list(mustGet(x, "changes"))) > 0 {
				t.Errorf("состояние, которого модуль не ставит, – в «при X»\n%s", canon.Encode(x))
			}
		}
	}
	// обработчик команды: исполнило только нажатие (ext_reach.go) – «при X» на том же нажатии
	const cmd = "&НаКлиенте\nПроцедура СкрытьВид(Команда)\n\tЕсли Параметры.Скрыть Тогда\n\t\tЭлементы.Вид.Видимость = "
	commands := `<Commands><Command name="Скрыть" id="1"><Action>СкрытьВид</Action></Command></Commands>`
	before := extFormWitRepo(t, cmd+"Ложь;\n\tКонецЕсли;\nКонецПроцедуры\n", commands)
	after := extFormWitRepo(t, cmd+"Истина;\n\tКонецЕсли;\nКонецПроцедуры\n", commands)
	edited = py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"скрытьвид"})
	pressed := with(spec, "press", []any{"Скрыть"})
	got := extFormWitness(before, after, edited, []extWitBase{
		{spec, "сценарий формы", map[Proc]bool{}},
		{pressed, "форма Документ.Тест.ФормаДокумента (нажать: Скрыть)", map[Proc]bool{{extFormWitPath, "скрытьвид"}: true}},
	}, NewRunner(before), NewRunner(after))
	if s := string(canon.Encode(got)); len(got) != 1 || len(list(mustGet(got[0], "changes"))) == 0 ||
		!strings.Contains(s, `"label":"форма Документ.Тест.ФормаДокумента (нажать: Скрыть) при Параметры.Скрыть = Истина"`) {
		t.Errorf("нажатие: нет «при X» на нём\n%s", s)
	}
	// правку исполнил только сценарий на другом объекте (записанном) – «при X» на нём
	const vhead = head + "\tЕсли ЗначениеЗаполнено(Объект.Ссылка) Тогда\n\t\tНастроить();\n\tКонецЕсли;\n" +
		"КонецПроцедуры\n&НаСервере\nПроцедура Настроить()\n\tЕсли Параметры.Скрыть Тогда\n\t\tЭлементы.Вид.Видимость = "
	before = extFormWitRepo(t, vhead+"Ложь;\n\tКонецЕсли;\nКонецПроцедуры\n")
	after = extFormWitRepo(t, vhead+"Истина;\n\tКонецЕсли;\nКонецПроцедуры\n")
	edited = py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"настроить"})
	ra, rb := NewRunner(before), NewRunner(after)
	_, vb, ok := extVariant(spec, ra, rb, edited, true)
	if !ok || !vb.ran[Proc{extFormWitPath, "настроить"}] {
		t.Fatalf("записанный объект не исполнил правку: %v", vb.ran)
	}
	got = extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", map[Proc]bool{}}, vb}, ra, rb)
	if s := string(canon.Encode(got)); len(got) != 1 || len(list(mustGet(got[0], "changes"))) == 0 ||
		!strings.Contains(s, `"label":"сценарий формы, записанный объект при `) ||
		!strings.Contains(s, `Параметры.Скрыть = Истина"`) { // и условие места вызова: ext_witness_callpath.go
		t.Errorf("другой объект: нет «при X» на нём\n%s", s)
	}
}

func TestExtSubstCalls(t *testing.T) {
	consts := map[string]string{"имявида": `"Цены"`}
	for _, c := range [][2]string{
		{"А = ИмяВида();", `А = "Цены";`},
		{"А = ИмяВида ( );", `А = "Цены";`},
		{"А = Модуль.ИмяВида();", "А = Модуль.ИмяВида();"},
		{"Функция ИмяВида()", "Функция ИмяВида()"},
		{`А = "ИмяВида()"; // ИмяВида()`, `А = "ИмяВида()"; // ИмяВида()`},
		{"А = \"текст\n|ИмяВида()\";", "А = \"текст\n|ИмяВида()\";"},
		{"А = ИмяВида(1);", "А = ИмяВида(1);"},
		{"А = ИмяВидаДругое();", "А = ИмяВидаДругое();"},
	} {
		if got := extSubstCalls(c[0], consts); got != c[1] {
			t.Errorf("%q: %q, ждали %q", c[0], got, c[1])
		}
	}
}

// extBspStructProp – ОбщегоНазначенияКлиентСервер.СвойствоСтруктуры БСП.
const extBspStructProp = "Функция СвойствоСтруктуры(Структура, Ключ, ЗначениеПоУмолчанию = Неопределено) Экспорт\n" +
	"\tЕсли Структура.Свойство(Ключ) Тогда\n\t\tВозврат Структура[Ключ];\n\tКонецЕсли;\n" +
	"\tВозврат ЗначениеПоУмолчанию;\nКонецФункции\n"
