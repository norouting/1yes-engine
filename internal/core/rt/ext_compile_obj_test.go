// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): модуль объекта и менеджера, который платформа не компилирует: имя без объекта
// не реквизит, не свойство и не метод платформы.
package rt_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/py"
)

const extObjMeta = `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core"
                xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <Catalog uuid="00000000-0000-0000-0000-000000000004">
    <Properties><Name>Товары</Name></Properties>
    <ChildObjects>
      <Attribute uuid="2"><Properties><Name>Артикул</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>
      <TabularSection uuid="3"><Properties><Name>Состав</Name></Properties><ChildObjects/></TabularSection>
    </ChildObjects>
  </Catalog>
</MetaDataObject>`

// extObjRun – прогон формы extItemsArgs, которая заполняет новый элемент справочника Товары (ОбработкаЗаполнения модуля
// объекта – module) и зовёт экспортную процедуру Пересчитать его менеджера (manager); wrap – «#Если ... Тогда» вокруг
// процедуры модуля объекта ("" – без него); attrs – общие реквизиты каталога (nil – не читали).
func extObjRun(t *testing.T, wrap, module, manager string, attrs []string) string {
	t.Helper()
	return extObjRunWas(t, wrap, module, manager, attrs, nil)
}

// extObjRunWas – extObjRun с ошибками компиляции модулей до правки (Facts.CompileWas).
func extObjRunWas(t *testing.T, wrap, module, manager string, attrs []string,
	was func(kind, typ, name string) ([]rt.CompileErr, bool)) string {
	t.Helper()
	return extObjRunStale(t, wrap, module, manager, attrs, was, nil)
}

// extObjRunStale – extObjRunWas с объектами, чьи метаданные правка ветки меняет (Facts.Stale); общий модуль Подписки –
// экспортная Есть.
func extObjRunStale(t *testing.T, wrap, module, manager string, attrs []string,
	was func(kind, typ, name string) ([]rt.CompileErr, bool), stale map[string]bool) string {
	t.Helper()
	v, err := canon.Parse([]byte(extItemsArgs))
	if err != nil {
		t.Fatal(err)
	}
	args := v.(canon.Obj)
	for i := range args {
		switch args[i].K {
		case "modules":
			args[i].V = []any{[]any{"конфигурация", "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
				"С = Справочники.Товары.СоздатьЭлемент();\nС.Заполнить(Неопределено);\nСправочники.Товары.Пересчитать();\n" +
				"Элементы.Вид.Видимость = Ложь;\nКонецПроцедуры\n"}}
		case "catalog":
			cat := args[i].V.(canon.Obj)
			for j := range cat {
				if cat[j].K == "objects" {
					cat[j].V = append(cat[j].V.(canon.Obj), canon.KV{K: "Catalog.товары", V: "Товары"})
				}
			}
		}
	}
	m, err := meta.LoadMeta(extObjMeta)
	if err != nil {
		t.Fatal(err)
	}
	sh := rt.NewShared()
	a := startRunArgs(sh, args)
	a.Loader = func(kind, typ, n string) []base.ModuleText {
		if typ == "Catalog" && n == "Товары" {
			switch kind {
			case "object":
				text := "Процедура ОбработкаЗаполнения(ДанныеЗаполнения, ТекстЗаполнения, СтандартнаяОбработка)\n" + module +
					"КонецПроцедуры\n"
				if wrap != "" {
					text = wrap + "\n" + text + "#КонецЕсли\n"
				}
				return []base.ModuleText{{Origin: "конфигурация", Text: text}}
			case "manager":
				return []base.ModuleText{{Origin: "конфигурация", Text: "Процедура Пересчитать() Экспорт\n" + manager +
					"КонецПроцедуры\n"}}
			}
		}
		if kind == "common" && n == "Подписки" {
			return []base.ModuleText{{Origin: "конфигурация", Text: "Процедура Есть() Экспорт\nКонецПроцедуры\n"}}
		}
		return []base.ModuleText{}
	}
	if attrs != nil {
		a.Catalog.Attrs = py.NewDict[string, string]()
		for _, n := range attrs {
			a.Catalog.Attrs.Set(py.Lower(n), n)
		}
	}
	a.Facts = &rt.Facts{
		Register: func(string, string) *meta.Meta { return nil },
		Object: func(kind, n string) *meta.Meta {
			if kind == "Catalog" && n == "Товары" {
				return m
			}
			return nil
		},
		Predef:     func(string, string) []string { return []string{"Основной"} },
		CompileWas: was,
		Stale:      stale,
	}
	var out string
	if err := base.CatchAny(func() {
		out = string(canon.Encode(startRunPlain(formcode.Run(a), base.NewDumper(nil))))
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestExtCompileObj(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	attrs := []string{"ОбластьДанных"}
	cases := []struct {
		name, wrap, module, manager string
		attrs                       []string
		raise                       string // текст ошибки; "" – модули компилируются
	}{
		{"опечатка в имени", "", "А = Артикл;\n", "", attrs, rt.NotVar + " (Артикл)"},
		{"реквизит и табличная часть", "", "А = Артикул;\nБ = Состав.Количество();\n", "", attrs, ""},
		{"свойство и метод платформы", "", "А = Наименование;\nБ = ЭтоГруппа;\nЕсли ЭтоНовый() Тогда\nУстановитьНовыйКод();\n" +
			"КонецЕсли;\nВ = ДополнительныеСвойства;\n", "", attrs, ""},
		{"общий реквизит", "", "А = ОбластьДанных;\n", "", attrs, ""},
		{"общие реквизиты не читали", "", "А = Артикл;\n", "", nil, ""},
		{"нет процедуры", "", "НетТакой();\n", "", attrs, rt.NotDefined + " (НетТакой)"},
		{"менеджер: предопределённый и метод", "", "", "А = Основной;\nБ = ПустаяСсылка();\nВ = НайтиПоКоду(\"1\");\n",
			attrs, ""},
		{"менеджер: нет имени", "", "", "А = Основнй;\n", attrs, rt.NotVar + " (Основнй)"},
		{"обёртка модуля «#Если Сервер Или ...»", "#Если Сервер Или ТолстыйКлиентОбычноеПриложение Или ВнешнееСоединение " +
			"Тогда", "А = Артикл;\n", "", attrs, rt.NotVar + " (Артикл)"},
		{"#Если без сервера", "#Если ТолстыйКлиентОбычноеПриложение Тогда", "А = Артикл;\n", "", attrs, ""},
		// проба 112: «Не ВебКлиент» истинно и на сервере, и в тонком клиенте – 1С компилирует
		{"#Если с «Не»", "#Если Не ВебКлиент Тогда", "А = Артикл;\n", "", attrs, rt.NotVar + " (Артикл)"},
		{"#Если «Не ТонкийКлиент»", "#Если Не ТонкийКлиент Тогда", "А = Артикл;\n", "", attrs, ""},
		// cprobe58: имя перед точкой – как без точки (контекст формы вне формы, ЭтотОбъект в менеджере, выдуманное)
		{"Объект перед точкой", "", "А = Объект.Наименование;\n", "", attrs, rt.NotVar + " (Объект)"},
		{"Параметры перед точкой", "", "А = Параметры.Ключ;\n", "", attrs, rt.NotVar + " (Параметры)"},
		{"ЭтотОбъект в объекте", "", "А = ЭтотОбъект.Ссылка;\nБ = ЭтотОбъект;\n", "", attrs, ""},
		{"менеджер: ЭтотОбъект", "", "", "А = ЭтотОбъект.Ссылка;\n", attrs, rt.NotVar + " (ЭтотОбъект)"},
		{"неизвестное имя перед точкой", "", "А = ТабличнаяЧастьНет.Количество();\nБ = Состав.Количество();\n", "",
			attrs, rt.NotVar + " (ТабличнаяЧастьНет)"},
	}
	// исключение вызова другого модуля форму не обрывает – оно в журнале этапов
	for _, c := range cases {
		for _, ext := range []bool{true, false} {
			base.Ext = ext
			got := extObjRun(t, c.wrap, c.module, c.manager, c.attrs)
			raised := strings.Contains(got, rt.NotVar) || strings.Contains(got, rt.NotDefined)
			if want := c.raise != "" && ext; raised != want || want && !strings.Contains(got, c.raise) {
				i := strings.Index(got, `"trace"`)
				t.Errorf("Ext=%v %s: ошибка %v, ждали %q\n%.1500s", ext, c.name, raised, c.raise, got[max(i, 0):])
			}
		}
	}
}

// Ошибка компиляции, которая была в модуле и до правки (Facts.CompileWas: та же процедура и текст), путь не обрывает:
// проверка сравнивает «до» и «после», а старая ошибка исходника оборвала бы оба на одном операторе. Новая – обрывает.
func TestExtCompileWas(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	old := rt.CompileErr{Text: rt.NotVar + " (Артикл)", Proc: "ОбработкаЗаполнения", Line: 2}
	cases := []struct {
		name  string
		was   []rt.CompileErr
		ok    bool
		raise bool
	}{
		{"была до правки", []rt.CompileErr{old}, true, false},
		{"до правки модуль компилировался", nil, true, true},
		{"до правки не знаем", []rt.CompileErr{old}, false, true},
		{"до правки – другая ошибка", []rt.CompileErr{{Text: rt.NotVar + " (Артикл2)", Proc: old.Proc}}, true, true},
		{"до правки – в другой процедуре", []rt.CompileErr{{Text: old.Text, Proc: "Другая"}}, true, true},
	}
	for _, c := range cases {
		var asked []string
		was := func(kind, typ, name string) ([]rt.CompileErr, bool) {
			asked = append(asked, kind+" "+typ+" "+name)
			if kind == "object" {
				return c.was, c.ok
			}
			return nil, true
		}
		got := extObjRunWas(t, "", "А = Артикл;\n", "", []string{"ОбластьДанных"}, was)
		if raised := strings.Contains(got, old.Text); raised != c.raise {
			i := strings.Index(got, `"trace"`)
			t.Errorf("%s: ошибка %v, ждали %v\n%.1500s", c.name, raised, c.raise, got[max(i, 0):])
		}
		if !slices.Contains(asked, "object Catalog Товары") {
			t.Errorf("%s: спросили %q", c.name, asked)
		}
	}
}

const extChartMeta = `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core"
                xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <ChartOfAccounts uuid="00000000-0000-0000-0000-000000000005">
    <Properties><Name>Управленческий</Name></Properties>
    <ChildObjects>
      <Attribute uuid="2">
        <Properties><Name>Комментарий</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties>
      </Attribute>
      <AccountingFlag uuid="3">
        <Properties><Name>Валютный</Name><Type><v8:Type>xs:boolean</v8:Type></Type></Properties>
      </AccountingFlag>
      <ExtDimensionAccountingFlag uuid="4">
        <Properties><Name>Суммовой</Name><Type><v8:Type>xs:boolean</v8:Type></Type></Properties>
      </ExtDimensionAccountingFlag>
    </ChildObjects>
  </ChartOfAccounts>
</MetaDataObject>`

// Модуль объекта плана счетов (cprobe68, 68b, 68c): признак учёта – имя счёта, признак учёта субконто – нет; имена
// справочника, которых у счёта нет (ЭтоГруппа, Владелец, ПолныйКод, ПолучитьМакет ...), 1С не знает.
func TestExtCompileChartOfAccounts(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	bodies := []string{"А = Валютный;", "А = Комментарий;", "А = Вид;", "А = Забалансовый;", "А = ВидыСубконто;",
		"А = Порядок;", "А = OffBalance;", "Уровень();", "А = ПринадлежитЭлементу(Неопределено);",
		"А = ПолучитьПорядокКода();", "А = ВидСчета.Активный;",
		"Записать();", "А = Суммовой;", "А = ЭтоГруппа;", "А = Владелец;", "А = ТипЗначения;", "ПолучитьМакет(\"М\");",
		"УстановитьНовыйКод();", "А = ПолныйКод();", "А = ПолноеНаименование();",
		"УстановитьКомментарийВерсииИсторииДанных(\"\");"}
	var b strings.Builder
	for i, s := range bodies {
		b.WriteString("Процедура П" + strconv.Itoa(i+1) + "()\n\t" + s + "\nКонецПроцедуры\n\n")
	}
	scope := &rt.VarScope{Common: py.NewDict[string, string]()}
	common := py.NewDict[string, string]()
	for _, ext := range []bool{true, false} {
		base.Ext = ext
		m, err := meta.LoadMeta(extChartMeta)
		if err != nil {
			t.Fatal(err)
		}
		if ext != (len(m.Flags) == 1) {
			t.Fatalf("Ext=%v: признаки учёта %q", ext, m.Flags)
		}
		if !ext {
			continue
		}
		ctx := base.NewModuleCtx("object", "Управленческий", []base.ModuleText{{Origin: "конфигурация", Text: b.String()}},
			"ChartOfAccounts", false)
		own := rt.ObjNames(ctx, m, common, nil)
		var got []string
		for _, e := range rt.ModuleCompileErrs(ctx, rt.CompileIn{Scope: scope, Own: own, Texts: ctx.Texts}) {
			got = append(got, e.Proc)
		}
		if g := strings.Join(got, " "); g != "П13 П14 П15 П16 П17 П18 П19 П20 П21" {
			t.Errorf("ошибки в %q", g)
		}
	}
}

// Таблицы свойств и методов по CheckConfig 8.3.27 (cprobe69–70): комментарий версии истории данных без объекта 1С знает
// только у константы; ПолучитьМакет у менеджера плана видов расчёта, GetTotalsPeriod у регистра накопления – знает.
func TestExtCompileObjTables(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	scope := &rt.VarScope{Common: py.NewDict[string, string]()}
	for _, c := range []struct {
		kind, typ, body string
		bad             bool
	}{
		{"object", "Catalog", "УстановитьКомментарийВерсииИсторииДанных(\"\");", true},
		{"object", "Document", "SetDataHistoryVersionComment(\"\");", true},
		{"object", "ChartOfCharacteristicTypes", "УстановитьКомментарийВерсииИсторииДанных(\"\");", true},
		{"object", "ChartOfCalculationTypes", "УстановитьКомментарийВерсииИсторииДанных(\"\");", true},
		{"object", "ExchangePlan", "УстановитьКомментарийВерсииИсторииДанных(\"\");", true},
		{"recordset", "InformationRegister", "УстановитьКомментарийВерсииИсторииДанных(\"\");", true},
		{"object", "Task", "УстановитьКомментарийВерсииИсторииДанных(\"\");", true},            // cprobe72
		{"object", "BusinessProcess", "УстановитьКомментарийВерсииИсторииДанных(\"\");", true}, // cprobe73
		{"object", "BusinessProcess", "Старт();", false},
		{"recordset", "CalculationRegister", "А = Отбор;", false},
		{"object", "Task", "ВыполнитьЗадачу();", false},
		{"object", "Constant", "УстановитьКомментарийВерсииИсторииДанных(\"\");", false},
		{"manager", "ChartOfCalculationTypes", "А = ПолучитьМакет(\"М\");", false},
		{"manager", "ChartOfCalculationTypes", "А = ПолучитьФормуНовогоВидаРасчета();", false},
		{"manager", "ChartOfCalculationTypes", "А = GetNewCalculationTypeForm();", true},
		{"manager", "AccumulationRegister", "А = GetTotalsPeriod();", false},
		{"manager", "AccumulationRegister", "А = GetMaxTotalsPeriod();", false},
		{"manager", "AccountingRegister", "А = GetMaxTotalsPeriod();", false}, // cprobe71
		{"manager", "DocumentJournal", "А = НайтиПоКоду(\"1\");", true},
		{"manager", "SettingsStorage", "А = ПолучитьФорму(\"Ф\");", false}, // cprobe74
		{"manager", "SettingsStorage", "А = ПолучитьСписок(\"К\");", true},
		{"manager", "FilterCriterion", "А = ПолучитьФорму(\"Ф\");", false},
		{"manager", "FilterCriterion", "А = ПолучитьМакет(\"М\");", true},
		{"recordset", "Sequence", "А = Регистратор;", false}, // cprobe78
		{"recordset", "AccumulationRegister", "А = Регистратор;", true},
	} {
		text := "Процедура П()\n\t" + c.body + "\nКонецПроцедуры\n"
		ctx := base.NewModuleCtx(c.kind, "м", []base.ModuleText{{Origin: "конфигурация", Text: text}}, c.typ, false)
		errs := rt.ModuleCompileErrs(ctx, rt.CompileIn{Scope: scope, Own: py.NewDict[string, bool](), Texts: ctx.Texts})
		if bad := len(errs) > 0; bad != c.bad {
			t.Errorf("%s %s %q: ошибки %v, ждали %v", c.kind, c.typ, c.body, errs, c.bad)
		}
	}
}

// Модуль объекта, чьи метаданные правка ветки меняет (Facts.Stale): «нет в метаданных» (ЭтотОбъект.Имя, переменная) –
// без проверки, вызов несуществующей процедуры общего модуля – как раньше.
func TestExtStaleObj(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	stale := map[string]bool{"catalog.товары": true}
	for _, c := range []struct {
		name, module, raise string
	}{
		{"ЭтотОбъект.Имя", "А = ЭтотОбъект.Артикл;\n", ""},
		{"переменная", "А = Артикл;\n", ""},
		{"процедура общего модуля", "Подписки.НетТакой();\n", rt.NoMethod + " (НетТакой)"},
	} {
		got := extObjRunStale(t, "", c.module, "", []string{"ОбластьДанных"}, nil, stale)
		raised := strings.Contains(got, rt.NoItem) || strings.Contains(got, rt.NotVar) || strings.Contains(got, rt.NoMethod)
		if raised != (c.raise != "") || c.raise != "" && !strings.Contains(got, c.raise) {
			t.Errorf("%s: ошибка %v, ждали %q\n%.600s", c.name, raised, c.raise, got)
		}
	}
	if got := extObjRun(t, "", "Подписки.НетТакой();\n", "", []string{"ОбластьДанных"}); !strings.Contains(got,
		rt.NoMethod+" (НетТакой)") {
		t.Errorf("без Stale – нет ошибки:\n%.600s", got)
	}
}
