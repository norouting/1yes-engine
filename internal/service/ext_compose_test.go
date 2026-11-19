// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// «Сформировать» и «Заполнить примером» сверх оракула (только Go, base.Ext; conform/EXT.md): отчёт из нескольких частей
// (ОБЪЕДИНИТЬ ВСЕ) с отбором по виду регистратора и реквизитами регистратора – как «Производительность работников
// склада» ERP, на синтетической конфигурации.
package service

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/forms"
	"github.com/1yes-pro/engine/internal/viz"
)

const extNS = `xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
	`xmlns:xr="http://v8.1c.ru/8.3/xcf/readable" xmlns:xs="http://www.w3.org/2001/XMLSchema" ` +
	`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" ` +
	`xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config" version="2.21"`

var extUID = 100

func extObj(kind, name, syn, props, children string) string {
	extUID++
	return `<?xml version="1.0" encoding="UTF-8"?>` + "\n<MetaDataObject " + extNS + `><` + kind +
		` uuid="00000000-0000-0000-0000-000000000` + strconv.Itoa(extUID) + `"><Properties><Name>` + name +
		`</Name><Synonym><v8:item><v8:lang>ru</v8:lang><v8:content>` + syn + `</v8:content></v8:item></Synonym>` +
		props + `</Properties><ChildObjects>` + children + `</ChildObjects></` + kind + `></MetaDataObject>`
}

func extAttr(tag, name, typ string) string {
	extUID++
	return `<` + tag + ` uuid="00000000-0000-0000-0000-000000000` + strconv.Itoa(extUID) + `"><Properties><Name>` +
		name + `</Name><Type><v8:Type>` + typ + `</v8:Type></Type></Properties></` + tag + `>`
}

func extRecords(regs ...string) string {
	out := "<RegisterRecords>"
	for _, r := range regs {
		out += `<xr:Item xsi:type="xr:MDObjectRef">` + r + `</xr:Item>`
	}
	return out + "</RegisterRecords>"
}

// extQuery – две части: приёмка – движения приходных документов (исполнитель – «Ответственный» документа), отбор –
// движения перемещений по другому регистру (исполнитель – «Исполнитель»).
const extQuery = `ВЫБРАТЬ
	Обороты.Регистратор.Ответственный КАК Исполнитель,
	Обороты.Товар КАК Товар,
	Обороты.КоличествоПриход КАК Количество
ИЗ
	РегистрНакопления.ТоварыНаСкладе.Обороты(, , Запись, ) КАК Обороты
ГДЕ
	Обороты.Регистратор ССЫЛКА Документ.Приход

ОБЪЕДИНИТЬ ВСЕ

ВЫБРАТЬ
	Обороты.Регистратор.Исполнитель,
	Обороты.Товар,
	Обороты.ОтобраноРасход
ИЗ
	РегистрНакопления.ТоварыКОтбору.Обороты(, , Запись, ) КАК Обороты
ГДЕ
	Обороты.Регистратор ССЫЛКА Документ.Перемещение`

func extSchema() string {
	field := func(name, typ string) string {
		return `<field xsi:type="DataSetFieldField"><dataPath>` + name + `</dataPath><field>` + name +
			`</field><valueType><v8:Type>` + typ + `</v8:Type></valueType></field>`
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<DataCompositionSchema xmlns="http://v8.1c.ru/8.1/data-composition-system/schema" xmlns:dcscom="http://v8.1c.ru/8.1/data-composition-system/common" xmlns:dcscor="http://v8.1c.ru/8.1/data-composition-system/core" xmlns:dcsset="http://v8.1c.ru/8.1/data-composition-system/settings" xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:v8ui="http://v8.1c.ru/8.1/data/ui" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:d5p1="http://v8.1c.ru/8.1/data/enterprise/current-config">` +
		`<dataSource><name>ИсточникДанных1</name><dataSourceType>Local</dataSourceType></dataSource>` +
		`<dataSet xsi:type="DataSetQuery"><name>Набор</name>` + field("Исполнитель", "d5p1:CatalogRef.Сотрудники") +
		field("Товар", "d5p1:CatalogRef.Товары") + field("Количество", "xs:decimal") +
		`<dataSource>ИсточникДанных1</dataSource><query>` + extQuery + `</query></dataSet>` +
		`<totalField><dataPath>Количество</dataPath><expression>Сумма(Количество)</expression></totalField>` +
		`<settingsVariant><dcsset:name>Основной</dcsset:name><dcsset:presentation xsi:type="xs:string">Основной</dcsset:presentation>` +
		`<dcsset:settings><dcsset:selection><dcsset:item xsi:type="dcsset:SelectedItemField"><dcsset:field>Количество</dcsset:field></dcsset:item></dcsset:selection>` +
		`<dcsset:item xsi:type="dcsset:StructureItemGroup"><dcsset:groupItems><dcsset:item xsi:type="dcsset:GroupItemField">` +
		`<dcsset:field>Исполнитель</dcsset:field><dcsset:groupType>Items</dcsset:groupType></dcsset:item></dcsset:groupItems>` +
		`<dcsset:order><dcsset:item xsi:type="dcsset:OrderItemAuto"/></dcsset:order>` +
		`<dcsset:selection><dcsset:item xsi:type="dcsset:SelectedItemAuto"/></dcsset:selection></dcsset:item>` +
		`</dcsset:settings></settingsVariant></DataCompositionSchema>`
}

const extForm = `<?xml version="1.0" encoding="UTF-8"?>
<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config">
  <Attributes>
    <Attribute name="Отчет" id="1"><Type><v8:Type>cfg:ReportObject.Выработка</v8:Type></Type><MainAttribute>true</MainAttribute></Attribute>
  </Attributes>
</Form>`

// extCodeModule – строки собирает код (как «Фактическая себестоимость продукции» ERP): запрос – во внешний набор,
// результат – процессором вывода.
const extCodeModule = `Процедура ПриКомпоновкеРезультата(ДокументРезультат, ДанныеРасшифровки, СтандартнаяОбработка)
	СтандартнаяОбработка = Ложь;
	Запрос = Новый Запрос;
	Запрос.Текст = "ВЫБРАТЬ
	|	Обороты.Регистратор.Ответственный КАК Исполнитель,
	|	Обороты.КоличествоПриход КАК Количество
	|ИЗ
	|	РегистрНакопления.ТоварыНаСкладе.Обороты(, , Запись, ) КАК Обороты
	|ГДЕ
	|	Обороты.Регистратор ССЫЛКА Документ.Приход";
	ВнешниеНаборыДанных = Новый Структура("Данные", Запрос.Выполнить().Выгрузить());
	НастройкиОтчета = КомпоновщикНастроек.ПолучитьНастройки();
	КомпоновщикМакета = Новый КомпоновщикМакетаКомпоновкиДанных;
	МакетКомпоновки = КомпоновщикМакета.Выполнить(СхемаКомпоновкиДанных, НастройкиОтчета, ДанныеРасшифровки);
	ПроцессорКомпоновки = Новый ПроцессорКомпоновкиДанных;
	ПроцессорКомпоновки.Инициализировать(МакетКомпоновки, ВнешниеНаборыДанных, ДанныеРасшифровки);
	ПроцессорВывода = Новый ПроцессорВыводаРезультатаКомпоновкиДанныхВТабличныйДокумент;
	ПроцессорВывода.УстановитьДокумент(ДокументРезультат);
	ПроцессорВывода.Вывести(ПроцессорКомпоновки);
КонецПроцедуры
`

// extBatchModule – пакет по одному запросу через СхемаЗапроса, имя таблицы запроса – ТаблицаДляПомещения +
// ТаблицаДляДобавления, временные таблицы – обходом МенеджерВременныхТаблиц.Таблицы (как расчёт себестоимости ERP:
// ВыполнитьЗапросСЗамеромДляПротокола).
const extBatchModule = `Процедура ПриКомпоновкеРезультата(ДокументРезультат, ДанныеРасшифровки, СтандартнаяОбработка)
	СтандартнаяОбработка = Ложь;
	МенеджерВТ = Новый МенеджерВременныхТаблиц;
	Запрос = Новый Запрос;
	Запрос.МенеджерВременныхТаблиц = МенеджерВТ;
	ТекстПакета = "ВЫБРАТЬ
	|	Обороты.Регистратор.Ответственный КАК Исполнитель,
	|	Обороты.КоличествоПриход КАК Количество
	|ПОМЕСТИТЬ ВТПриход
	|ИЗ
	|	РегистрНакопления.ТоварыНаСкладе.Обороты(, , Запись, ) КАК Обороты
	|ГДЕ
	|	Обороты.Регистратор ССЫЛКА Документ.Приход
	|;
	|ВЫБРАТЬ
	|	Т.Исполнитель КАК Исполнитель,
	|	Т.Количество КАК Количество
	|ИЗ
	|	ВТПриход КАК Т";
	Схема = Новый СхемаЗапроса;
	Схема.УстановитьТекстЗапроса(ТекстПакета);
	Результат = Неопределено;
	Для Каждого ЗапросПакета Из Схема.ПакетЗапросов Цикл
		Если ТипЗнч(ЗапросПакета) = Тип("ЗапросУничтоженияТаблицыСхемыЗапроса") Тогда
			Продолжить;
		КонецЕсли;
		ИмяТаблицы = "" + ЗапросПакета.ТаблицаДляПомещения + ЗапросПакета.ТаблицаДляДобавления;
		Запрос.Текст = ЗапросПакета.ПолучитьТекстЗапроса();
		Если ЗначениеЗаполнено(ИмяТаблицы) Тогда
			Запрос.Выполнить();
		Иначе
			Результат = Запрос.Выполнить();
		КонецЕсли;
	КонецЦикла;
	Нашли = Ложь;
	Для Каждого ВременнаяТаблица Из МенеджерВТ.Таблицы Цикл
		Если ВременнаяТаблица.ПолноеИмя = "ВТПриход" Тогда
			Нашли = Истина;
		КонецЕсли;
	КонецЦикла;
	Данные = Результат.Выгрузить();
	Если Не Нашли Тогда
		Данные.Очистить();
	КонецЕсли;
	ВнешниеНаборыДанных = Новый Структура("Данные", Данные);
	НастройкиОтчета = КомпоновщикНастроек.ПолучитьНастройки();
	КомпоновщикМакета = Новый КомпоновщикМакетаКомпоновкиДанных;
	МакетКомпоновки = КомпоновщикМакета.Выполнить(СхемаКомпоновкиДанных, НастройкиОтчета, ДанныеРасшифровки);
	ПроцессорКомпоновки = Новый ПроцессорКомпоновкиДанных;
	ПроцессорКомпоновки.Инициализировать(МакетКомпоновки, ВнешниеНаборыДанных, ДанныеРасшифровки);
	ПроцессорВывода = Новый ПроцессорВыводаРезультатаКомпоновкиДанныхВТабличныйДокумент;
	ПроцессорВывода.УстановитьДокумент(ДокументРезультат);
	ПроцессорВывода.Вывести(ПроцессорКомпоновки);
КонецПроцедуры
`

// extSchemaObject – схема отчёта extCodeModule: набор-объект «Данные» (строки даёт код), группировка по исполнителю.
func extSchemaObject() string {
	s := extSchema()
	i, j := strings.Index(s, `<dataSet xsi:type="DataSetQuery">`), strings.Index(s, `</dataSet>`)
	field := func(name, typ string) string {
		return `<field xsi:type="DataSetFieldField"><dataPath>` + name + `</dataPath><field>` + name +
			`</field><valueType><v8:Type>` + typ + `</v8:Type></valueType></field>`
	}
	return s[:i] + `<dataSet xsi:type="DataSetObject"><name>Данные</name>` +
		field("Исполнитель", "d5p1:CatalogRef.Сотрудники") + field("Количество", "xs:decimal") +
		`<dataSource>ИсточникДанных1</dataSource><objectName>Данные</objectName>` + s[j:]
}

// extSchemaNested – схема extSchema с вариантом «группировка по исполнителю, в ней – таблица»: колонки – «Количество»,
// строки – по товару (как «Фактическая себестоимость продукции» ERP: по изделию – таблица затрат).
func extSchemaNested() string {
	s := extSchema()
	i, j := strings.Index(s, "<dcsset:settings>"), strings.Index(s, "</dcsset:settings>")
	return s[:i] + `<dcsset:settings><dcsset:item xsi:type="dcsset:StructureItemGroup"><dcsset:groupItems>` +
		`<dcsset:item xsi:type="dcsset:GroupItemField"><dcsset:field>Исполнитель</dcsset:field><dcsset:groupType>Items</dcsset:groupType></dcsset:item>` +
		`</dcsset:groupItems><dcsset:order><dcsset:item xsi:type="dcsset:OrderItemAuto"/></dcsset:order>` +
		`<dcsset:selection><dcsset:item xsi:type="dcsset:SelectedItemAuto"/></dcsset:selection>` +
		`<dcsset:item xsi:type="dcsset:StructureItemTable"><dcsset:column><dcsset:selection>` +
		`<dcsset:item xsi:type="dcsset:SelectedItemField"><dcsset:field>Количество</dcsset:field></dcsset:item>` +
		`</dcsset:selection></dcsset:column><dcsset:row><dcsset:groupItems>` +
		`<dcsset:item xsi:type="dcsset:GroupItemField"><dcsset:field>Товар</dcsset:field><dcsset:groupType>Items</dcsset:groupType></dcsset:item>` +
		`</dcsset:groupItems><dcsset:order><dcsset:item xsi:type="dcsset:OrderItemAuto"/></dcsset:order>` +
		`<dcsset:selection><dcsset:item xsi:type="dcsset:SelectedItemAuto"/></dcsset:selection></dcsset:row>` +
		`</dcsset:item></dcsset:item>` + s[j:]
}

// extRepo – синтетическая конфигурация склада во временном каталоге (свой коммит – свои кеши ленты).
func extRepo(t *testing.T, sha string) *source.Repo {
	t.Helper()
	cfg := `<?xml version="1.0" encoding="UTF-8"?>` + "\n<MetaDataObject " + extNS +
		`><Configuration uuid="00000000-0000-0000-0000-000000000001"><Properties><Name>Склад</Name></Properties><ChildObjects>` +
		`<Catalog>Товары</Catalog><Catalog>Сотрудники</Catalog><Document>Приход</Document><Document>Перемещение</Document>` +
		`<AccumulationRegister>ТоварыНаСкладе</AccumulationRegister><AccumulationRegister>ТоварыКОтбору</AccumulationRegister>` +
		`<Report>Выработка</Report><Report>БезСхемы</Report><Report>ВыработкаКодом</Report><Report>ВыработкаПакетом</Report><Report>ВыработкаТаблицей</Report></ChildObjects></Configuration></MetaDataObject>`
	files := map[string]string{
		"Configuration.xml":       cfg,
		"Catalogs/Товары.xml":     extObj("Catalog", "Товары", "Товары", "", ""),
		"Catalogs/Сотрудники.xml": extObj("Catalog", "Сотрудники", "Сотрудники", "", ""),
		"Documents/Приход.xml": extObj("Document", "Приход", "Приход товаров",
			"<Posting>Allow</Posting>"+extRecords("AccumulationRegister.ТоварыНаСкладе"),
			extAttr("Attribute", "Ответственный", "cfg:CatalogRef.Сотрудники")),
		"Documents/Перемещение.xml": extObj("Document", "Перемещение", "Перемещение товаров",
			"<Posting>Allow</Posting>"+extRecords("AccumulationRegister.ТоварыНаСкладе", "AccumulationRegister.ТоварыКОтбору"),
			extAttr("Attribute", "Исполнитель", "cfg:CatalogRef.Сотрудники")),
		"AccumulationRegisters/ТоварыНаСкладе.xml": extObj("AccumulationRegister", "ТоварыНаСкладе", "Товары на складе",
			"<RegisterType>Balance</RegisterType>", extAttr("Dimension", "Товар", "cfg:CatalogRef.Товары")+
				extAttr("Resource", "Количество", "xs:decimal")),
		"AccumulationRegisters/ТоварыКОтбору.xml": extObj("AccumulationRegister", "ТоварыКОтбору", "Товары к отбору",
			"<RegisterType>Balance</RegisterType>", extAttr("Dimension", "Товар", "cfg:CatalogRef.Товары")+
				extAttr("Resource", "Отобрано", "xs:decimal")),
		"Reports/Выработка.xml": extObj("Report", "Выработка", "Выработка кладовщиков",
			"<DefaultForm>Report.Выработка.Form.ФормаОтчета</DefaultForm>"+
				"<MainDataCompositionSchema>Report.Выработка.Template.ОсновнаяСхемаКомпоновкиДанных</MainDataCompositionSchema>",
			"<Form>ФормаОтчета</Form><Template>ОсновнаяСхемаКомпоновкиДанных</Template>"),
		"Reports/Выработка/Forms/ФормаОтчета/Ext/Form.xml":                           extForm,
		"Reports/Выработка/Templates/ОсновнаяСхемаКомпоновкиДанных/Ext/Template.xml": extSchema(),
		"Reports/БезСхемы.xml": extObj("Report", "БезСхемы", "Отчёт без схемы", "", ""),
		"Reports/ВыработкаКодом.xml": extObj("Report", "ВыработкаКодом", "Выработка (код)",
			"<DefaultForm>Report.ВыработкаКодом.Form.ФормаОтчета</DefaultForm>"+
				"<MainDataCompositionSchema>Report.ВыработкаКодом.Template.ОсновнаяСхемаКомпоновкиДанных</MainDataCompositionSchema>",
			"<Form>ФормаОтчета</Form><Template>ОсновнаяСхемаКомпоновкиДанных</Template>"),
		"Reports/ВыработкаКодом/Forms/ФормаОтчета/Ext/Form.xml":                           strings.ReplaceAll(extForm, "Выработка", "ВыработкаКодом"),
		"Reports/ВыработкаКодом/Templates/ОсновнаяСхемаКомпоновкиДанных/Ext/Template.xml": extSchemaObject(),
		"Reports/ВыработкаКодом/Ext/ObjectModule.bsl":                                     extCodeModule,
		"Reports/ВыработкаПакетом.xml": extObj("Report", "ВыработкаПакетом", "Выработка (пакет)",
			"<DefaultForm>Report.ВыработкаПакетом.Form.ФормаОтчета</DefaultForm>"+
				"<MainDataCompositionSchema>Report.ВыработкаПакетом.Template.ОсновнаяСхемаКомпоновкиДанных</MainDataCompositionSchema>",
			"<Form>ФормаОтчета</Form><Template>ОсновнаяСхемаКомпоновкиДанных</Template>"),
		"Reports/ВыработкаПакетом/Forms/ФормаОтчета/Ext/Form.xml":                           strings.ReplaceAll(extForm, "Выработка", "ВыработкаПакетом"),
		"Reports/ВыработкаПакетом/Templates/ОсновнаяСхемаКомпоновкиДанных/Ext/Template.xml": extSchemaObject(),
		"Reports/ВыработкаПакетом/Ext/ObjectModule.bsl":                                     extBatchModule,
		"Reports/ВыработкаТаблицей.xml": extObj("Report", "ВыработкаТаблицей", "Выработка (таблица в группировке)",
			"<DefaultForm>Report.ВыработкаТаблицей.Form.ФормаОтчета</DefaultForm>"+
				"<MainDataCompositionSchema>Report.ВыработкаТаблицей.Template.ОсновнаяСхемаКомпоновкиДанных</MainDataCompositionSchema>",
			"<Form>ФормаОтчета</Form><Template>ОсновнаяСхемаКомпоновкиДанных</Template>"),
		"Reports/ВыработкаТаблицей/Forms/ФормаОтчета/Ext/Form.xml":                           strings.ReplaceAll(extForm, "Выработка", "ВыработкаТаблицей"),
		"Reports/ВыработкаТаблицей/Templates/ОсновнаяСхемаКомпоновкиДанных/Ext/Template.xml": extSchemaNested(),
	}
	cache := filepath.Join(t.TempDir(), "ext-repo", sha)
	for rel, text := range files {
		p := filepath.Join(cache, "files", "src", "cf", filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := source.Open("ext-repo", sha, "src/cf", cache)
	r.Call = func(method, url string, body any, timeout time.Duration, retries int) (int, []byte, error) {
		if url == source.Templatize+"/code-search" { // поиск по коду – пустая выдача на коммите
			return 200, []byte(`{"commit_sha": "` + sha + `", "total": 0, "matches": []}`), nil
		}
		if url == source.Templatize+"/functional-option-values" { // опций у синтетики нет
			return 200, []byte(`{"options": {}}`), nil
		}
		return offlineCall(method, url, body, timeout, retries)
	}
	r.Absent = func(string) bool { return true }
	r.Write = func(string, []byte) error { return nil }
	return r
}

// extServer – сервис на конфигурации extRepo с подставной моделью: её ответ – answer, промпт – в *prompt.
func extServer(t *testing.T, ext bool, sha string, answer canon.Obj, prompt *string) *Server {
	t.Helper()
	old := base.Ext
	base.Ext = ext
	t.Cleanup(func() { base.Ext = old })
	ResetCaches()
	viz.ResetCaches()
	repo := extRepo(t, sha)
	forms.SetCanvasRepo(repo.Name, false, repo)
	t.Cleanup(func() { forms.SetCanvasRepo(repo.Name, false, nil) })
	s := New(t.TempDir())
	s.Log = io.Discard
	s.Call = offlineCall
	open := func(name string) (*source.Repo, error) {
		if name != repo.Name {
			return nil, &source.SourceError{Msg: "нет конфигурации " + name}
		}
		return repo, nil
	}
	s.Open, s.Flow = open, open
	var mu sync.Mutex
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		v, _ := canon.ParsePy(string(b))
		msgs, _ := extField(v, "messages").([]any)
		if len(msgs) > 1 && prompt != nil {
			mu.Lock()
			*prompt, _ = extField(msgs[1], "content").(string)
			mu.Unlock()
		}
		content := string(canon.PyDumps(answer, false))
		_, _ = w.Write(canon.PyDumps(canon.O("id", "test", "provider", "test", "model", "test",
			"choices", []any{canon.O("message", canon.O("role", "assistant", "content", content))},
			"usage", canon.Obj{}), false))
	}))
	t.Cleanup(srv.Close)
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	s.LLM = &OpenRouter{URL: srv.URL + "/api/v1", Key: "test", TLS: &tls.Config{RootCAs: pool, ServerName: "example.com"},
		Timeout: 30 * time.Second}
	return s
}

func extField(v any, k string) any {
	o, _ := v.(canon.Obj)
	x, _ := o.Get(k)
	return x
}

func extPost(t *testing.T, s *Server, path string, body canon.Obj) (int, any) {
	t.Helper()
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("POST", path, bytes.NewReader(canon.PyDumps(body, false))))
	v, err := canon.ParsePy(w.Body.String())
	if err != nil {
		t.Fatalf("%s: не JSON: %s", path, w.Body.String())
	}
	return w.Code, v
}

func extNeed(d any) []string {
	var out []string
	for _, n := range listOf(extField(d, "need")) {
		out = append(out, canon.PyStr(extField(n, "id")))
	}
	return out
}

// extTexts – тексты ячеек листа ленты.
func extTexts(d any) string {
	var out []string
	for _, c := range listOf(extField(extField(d, "sheet"), "cells")) {
		out = append(out, canon.PyStr(extField(c, "text")))
	}
	return strings.Join(out, " | ")
}

// extSample – база примера: по документу каждого вида и движения с регистратором «Документ.Имя №N».
func extSample() canon.Obj {
	rec := func(fields ...any) canon.Obj { return canon.O("fields", canon.O(fields...)) }
	doc := func(fields ...any) canon.Obj { return canon.O("fields", canon.O(fields...), "as_posted", true) }
	return canon.O(
		"Справочник.Сотрудники", []any{rec("Наименование", "Иванов Пётр"), rec("Наименование", "Смирнова Анна")},
		"Справочник.Товары", []any{rec("Наименование", "Стул офисный")},
		"Документ.Приход", []any{doc("Дата", "05.10.2026", "Номер", "П-1", "Ответственный", "Справочник.Сотрудники №1")},
		"Документ.Перемещение", []any{doc("Дата", "06.10.2026", "Номер", "М-1", "Исполнитель",
			"Справочник.Сотрудники №2")},
		"РегистрНакопления.ТоварыНаСкладе", []any{rec("Период", "05.10.2026", "ВидДвижения", "Приход", "Товар",
			"Справочник.Товары №1", "Количество", int64(7), "Регистратор", "Документ.Приход №1")},
		"РегистрНакопления.ТоварыКОтбору", []any{rec("Период", "06.10.2026", "ВидДвижения", "Расход", "Товар",
			"Справочник.Товары №1", "Отобрано", int64(3), "Регистратор", "Документ.Перемещение №1")})
}

// Порт (Python): «чего не хватает» – только таблица первой части, регистратор записей примера не задаётся – отбор по
// виду регистратора отсекает все записи.
func TestExtOffAsPython(t *testing.T) {
	s := extServer(t, false, "e0e0e0e0e0e0e0e0e0e0", nil, nil)
	req := canon.O("repo", "ext-repo", "object", "Отчет.Выработка", "date", "2026-10-28")
	code, v := extPost(t, s, "/api/flow/compose", req)
	if code != 200 {
		t.Fatalf("compose: %d %v", code, v)
	}
	d := extField(v, "diagram")
	if got := strings.Join(extNeed(d), ","); got != "AccumulationRegister.ТоварыНаСкладе" {
		t.Fatalf("need порта: %s", got)
	}
	code, v = extPost(t, s, "/api/flow/compose", append(req, canon.KV{K: "records", V: extSample()}))
	if code != 200 {
		t.Fatalf("compose с примером: %d %v", code, v)
	}
	if txt := extTexts(extField(v, "diagram")); strings.Contains(txt, "Иванов") {
		t.Fatalf("порт без регистратора не даёт строк, а лист: %s", txt)
	}
}

// Сверх оракула: «чего не хватает» – таблицы всех частей и документы-регистраторы; запись регистра с регистратором –
// строка отчёта с реквизитом регистратора.
func TestExtComposeRecorder(t *testing.T) {
	s := extServer(t, true, "e1e1e1e1e1e1e1e1e1e1", nil, nil)
	req := canon.O("repo", "ext-repo", "object", "Отчет.Выработка", "date", "2026-10-28")
	code, v := extPost(t, s, "/api/flow/compose", req)
	if code != 200 {
		t.Fatalf("compose: %d %v", code, v)
	}
	want := "AccumulationRegister.ТоварыНаСкладе,AccumulationRegister.ТоварыКОтбору,Document.Приход,Document.Перемещение"
	if got := strings.Join(extNeed(extField(v, "diagram")), ","); got != want {
		t.Fatalf("need: %s, ждали %s", got, want)
	}
	code, v = extPost(t, s, "/api/flow/compose", append(req, canon.KV{K: "records", V: extSample()}))
	if code != 200 {
		t.Fatalf("compose с примером: %d %v", code, v)
	}
	d := extField(v, "diagram")
	txt := extTexts(d)
	for _, w := range []string{"Иванов Пётр", "Смирнова Анна", "7", "3"} {
		if !strings.Contains(txt, w) {
			t.Fatalf("на листе нет «%s»: %s; заметки %v, история %v", w, txt, extField(d, "notes"),
				extField(d, "history"))
		}
	}
	if len(extNeed(d)) != 0 {
		t.Fatalf("строки есть, а need: %v", extNeed(d))
	}
	t.Logf("лист: %s", txt)
}

// «Заполнить примером»: поле «Регистратор» у регистров, по которым есть документы-регистраторы во входе; ответ модели
// «Документ.Имя №Номер» – «Документ.Имя №K» по номеру шапки; документа с таким номером нет – регистратор пуст.
func TestExtFillRecorder(t *testing.T) {
	val := func(f, v string) canon.Obj { return canon.O("field", f, "value", v) }
	row := func(vs ...any) canon.Obj { return canon.O("values", vs) }
	answer := canon.O("task", "Склад принимает и отбирает стулья", "tables", []any{
		canon.O("table", "РегистрНакопления.ТоварыНаСкладе", "rows", []any{
			row(val("Период", "05.10.2026"), val("ВидДвижения", "Приход"), val("Товар", "Стул офисный"),
				val("Количество", "7"), val("Регистратор", "Документ.Приход №П-1")),
			row(val("Период", "07.10.2026"), val("ВидДвижения", "Приход"), val("Товар", "Стул офисный"),
				val("Количество", "2"), val("Регистратор", "Документ.Приход №П-9")),
			row(val("Период", "08.10.2026"), val("ВидДвижения", "Приход"), val("Товар", "Стул офисный"),
				val("Количество", "4"), val("Регистратор", "П-1"))}),
		canon.O("table", "РегистрНакопления.ТоварыКОтбору", "rows", []any{
			row(val("Период", "06.10.2026"), val("ВидДвижения", "Расход"), val("Товар", "Стул офисный"),
				val("Отобрано", "3"), val("Регистратор", "М-1"))}),
		canon.O("table", "Документ.Приход", "rows", []any{
			row(val("Дата", "05.10.2026"), val("Номер", "П-1"), val("Ответственный", "Иванов Пётр"))}),
		canon.O("table", "Документ.Перемещение", "rows", []any{
			row(val("Дата", "06.10.2026"), val("Номер", "М-1"), val("Исполнитель", "Смирнова Анна"))})})
	var prompt string
	s := extServer(t, true, "e2e2e2e2e2e2e2e2e2e2", answer, &prompt)
	req := canon.O("repo", "ext-repo", "object", "Отчет.Выработка", "date", "2026-10-28")
	code, v := extPost(t, s, "/api/flow/compose/fill", req)
	if code != 200 {
		t.Fatalf("fill: %d %v", code, v)
	}
	if !strings.Contains(prompt, "- Регистратор – документ, который записал эту запись") ||
		!strings.Contains(prompt, "«Документ.Приход»") || !strings.Contains(prompt, "«Документ.Перемещение»") {
		t.Fatalf("в промпте нет поля «Регистратор»:\n%s", prompt)
	}
	recs := extField(v, "records")
	regOf := func(key string, i int) any {
		return extField(extField(listOf(extField(recs, key))[i], "fields"), "Регистратор")
	}
	if got := regOf("РегистрНакопления.ТоварыНаСкладе", 0); got != "Документ.Приход №1" {
		t.Fatalf("регистратор прихода: %v", got)
	}
	if got := regOf("РегистрНакопления.ТоварыНаСкладе", 1); got != nil {
		t.Fatalf("регистратор с неизвестным номером: %v", got)
	}
	// «Товары на складе» пишут оба документа – номер без вида не подходит; «Товары к отбору» – только перемещение
	if got := regOf("РегистрНакопления.ТоварыНаСкладе", 2); got != nil {
		t.Fatalf("регистратор без вида у регистра двух документов: %v", got)
	}
	if got := regOf("РегистрНакопления.ТоварыКОтбору", 0); got != "Документ.Перемещение №1" {
		t.Fatalf("регистратор отбора: %v", got)
	}
	notes := string(canon.PyDumps(extField(v, "notes"), false))
	for _, w := range []string{"нет документа-регистратора с таким номером", "значения полей Регистратор не подошли"} {
		if !strings.Contains(notes, w) {
			t.Fatalf("в заметках нет «%s»: %s", w, notes)
		}
	}
	// лента на придуманной базе: строка приёмки с ответственным из документа
	code, v = extPost(t, s, "/api/flow/compose", append(req, canon.KV{K: "records", V: recs}))
	if code != 200 {
		t.Fatalf("compose: %d %v", code, v)
	}
	if txt := extTexts(extField(v, "diagram")); !strings.Contains(txt, "Иванов Пётр") {
		t.Fatalf("на листе нет строки приёмки: %s", txt)
	}
}

// Отчёт без основной схемы компоновки: порт – 500 с AttributeError, как у Python; сверх оракула – 400 со словами.
func TestExtReportWithoutSchema(t *testing.T) {
	req := canon.O("repo", "ext-repo", "object", "Отчет.БезСхемы", "date", "2026-10-28")
	s := extServer(t, false, "e3e3e3e3e3e3e3e3e3e3", nil, nil)
	if code, v := extPost(t, s, "/api/flow/compose", req); code != 500 ||
		!strings.Contains(canon.PyStr(extField(v, "error")), "has no attribute 'variant'") {
		t.Fatalf("порт: %d %v", code, v)
	}
	s = extServer(t, true, "e4e4e4e4e4e4e4e4e4e4", nil, nil)
	if code, v := extPost(t, s, "/api/flow/compose", req); code != 400 ||
		!strings.Contains(canon.PyStr(extField(v, "error")), "нет основной схемы компоновки") {
		t.Fatalf("сверх оракула: %d %v", code, v)
	}
}

// Отчёт, строки которого собирает код (внешний набор): порт – «чего не хватает» пусто (таблиц у схемы нет), кнопки нет;
// сверх оракула – таблицы, которые прочитали запросы кода при «Сформировать» (с документом-регистратором), и лист по
// базе примера.
func TestExtCodeReport(t *testing.T) {
	req := canon.O("repo", "ext-repo", "object", "Отчет.ВыработкаКодом", "date", "2026-10-28")
	s := extServer(t, false, "e5e5e5e5e5e5e5e5e5e5", nil, nil)
	code, v := extPost(t, s, "/api/flow/compose", req)
	if code != 200 || len(extNeed(extField(v, "diagram"))) != 0 {
		t.Fatalf("порт: %d need %v", code, extNeed(extField(v, "diagram")))
	}
	var prompt string
	answer := canon.O("task", "Склад принимает стулья", "tables", []any{})
	s = extServer(t, true, "e6e6e6e6e6e6e6e6e6e6", answer, &prompt)
	code, v = extPost(t, s, "/api/flow/compose", req)
	if code != 200 {
		t.Fatalf("compose: %d %v", code, v)
	}
	d := extField(v, "diagram")
	if got := strings.Join(extNeed(d), ","); got != "AccumulationRegister.ТоварыНаСкладе,Document.Приход" {
		t.Fatalf("need: %s; заметки %v", got, extField(d, "notes"))
	}
	_, _ = extPost(t, s, "/api/flow/compose/fill", req) // ответ модели пуст – смотрим только вход
	for _, w := range []string{"Документ.Приход – ", "   - Ответственный", "   - Количество", "   - Регистратор"} {
		if !strings.Contains(prompt, w) {
			t.Fatalf("в промпте нет «%s»:\n%s", w, prompt)
		}
	}
	code, v = extPost(t, s, "/api/flow/compose", append(req, canon.KV{K: "records", V: extSample()}))
	if code != 200 {
		t.Fatalf("compose с примером: %d %v", code, v)
	}
	d = extField(v, "diagram")
	if txt := extTexts(d); !strings.Contains(txt, "Иванов Пётр") || !strings.Contains(txt, "7") {
		t.Fatalf("лист: %s; заметки %v", txt, extField(d, "notes"))
	}
}

// Пакет кода по одному запросу через СхемаЗапроса и обход временных таблиц менеджера: порт – текст запроса пакета
// неизвестен (ПолучитьТекстЗапроса у запроса схемы), строк нет; сверх оракула – лист по базе примера.
func TestExtBatchReport(t *testing.T) {
	req := canon.O("repo", "ext-repo", "object", "Отчет.ВыработкаПакетом", "date", "2026-10-28", "records", extSample())
	for _, ext := range []bool{false, true} {
		s := extServer(t, ext, "e7e7e7e7e7e7e7e7e7e"+map[bool]string{false: "0", true: "1"}[ext], nil, nil)
		code, v := extPost(t, s, "/api/flow/compose", req)
		if code != 200 {
			t.Fatalf("ext=%v: %d %v", ext, code, v)
		}
		d := extField(v, "diagram")
		txt := extTexts(d)
		if got := strings.Contains(txt, "Иванов Пётр"); got != ext {
			t.Fatalf("ext=%v: лист %q; заметки %v", ext, txt, extField(d, "notes"))
		}
	}
}

// Группировка с вложенной таблицей: порт таблицу не рисует – колонки «Количество» и чисел на листе нет; сверх оракула –
// одна таблица: исполнитель, под ним товар, колонка «Количество».
func TestExtNestedTable(t *testing.T) {
	req := canon.O("repo", "ext-repo", "object", "Отчет.ВыработкаТаблицей", "date", "2026-10-28", "records", extSample())
	for _, ext := range []bool{false, true} {
		s := extServer(t, ext, "e8e8e8e8e8e8e8e8e8e"+map[bool]string{false: "0", true: "1"}[ext], nil, nil)
		code, v := extPost(t, s, "/api/flow/compose", req)
		if code != 200 {
			t.Fatalf("ext=%v: %d %v", ext, code, v)
		}
		txt := extTexts(extField(v, "diagram"))
		has := strings.Contains(txt, "Количество") && strings.Contains(txt, "Стул офисный") && strings.Contains(txt, "7")
		if has != ext {
			t.Fatalf("ext=%v: лист %q", ext, txt)
		}
		if ext {
			t.Logf("лист: %s", txt)
		}
	}
}
