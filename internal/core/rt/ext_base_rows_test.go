// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Данные базы в прогоне движений: ext_base_rows.go.
package rt_test

import (
	"os"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/formcode"
	"github.com/1yes-pro/engine/internal/core/rt"
)

const extBasePosting = `
Процедура ОбработкаПроведения(Отказ, РежимПроведения)
    Если Константы.РежимУчета.Получить() = "Стоп" Тогда
        Отказ = Истина;
        Возврат;
    КонецЕсли;
    Если Товары[0].Номенклатура.Тип = "Услуга" Тогда
        Отказ = Истина;
        Возврат;
    КонецЕсли;
    Запрос = Новый Запрос;
    Запрос.УстановитьПараметр("Ссылка", Ссылка);
    Запрос.Текст = "ВЫБРАТЬ ЗНАЧЕНИЕ(ВидДвиженияНакопления.Приход) КАК ВидДвижения, Т.Номенклатура КАК Номенклатура,
    |Н.Тип КАК Склад, К.Ключ КАК Ключ, Т.Количество КАК Количество
    |ИЗ Документ.Тест.Товары КАК Т
    |ЛЕВОЕ СОЕДИНЕНИЕ Справочник.Номенклатура КАК Н ПО Т.Номенклатура = Н.Ссылка
    |ЛЕВОЕ СОЕДИНЕНИЕ РегистрСведений.Ключи КАК К ПО Т.Номенклатура = К.Номенклатура
    |ГДЕ Т.Ссылка = &Ссылка";
    Движения.Остатки.Записывать = Истина;
    Движения.Остатки.Загрузить(Запрос.Выполнить().Выгрузить());
    Движения.Записать();
КонецПроцедуры
`

const extBaseMetaHead = `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core"
                xmlns:xs="http://www.w3.org/2001/XMLSchema">
`

func extBaseAttr(tag, name, typ string) string {
	return "<" + tag + ` uuid="1"><Properties><Name>` + name + "</Name><Type><v8:Type>" + typ +
		"</v8:Type></Type></Properties></" + tag + ">\n"
}

// extBaseMetas – метаданные синтетики: регистр движений Остатки, справочник Номенклатура (реквизит Тип), регистр
// сведений Ключи (Номенклатура → Ключ).
var extBaseMetas = []any{
	[]any{"AccumulationRegister", "Остатки", canon.O("object", extBaseMetaHead+
		`<AccumulationRegister uuid="22"><Properties><Name>Остатки</Name></Properties><ChildObjects>`+
		extBaseAttr("Dimension", "Номенклатура", "cfg:CatalogRef.Номенклатура")+
		extBaseAttr("Dimension", "Склад", "xs:string")+extBaseAttr("Dimension", "Ключ", "xs:string")+
		extBaseAttr("Resource", "Количество", "xs:decimal")+
		"</ChildObjects></AccumulationRegister></MetaDataObject>")},
	[]any{"Catalog", "Номенклатура", canon.O("object", extBaseMetaHead+
		`<Catalog uuid="23"><Properties><Name>Номенклатура</Name></Properties><ChildObjects>`+
		extBaseAttr("Attribute", "Тип", "xs:string")+"</ChildObjects></Catalog></MetaDataObject>")},
	[]any{"InformationRegister", "Ключи", canon.O("object", extBaseMetaHead+
		`<InformationRegister uuid="24"><Properties><Name>Ключи</Name><InformationRegisterPeriodicity>Nonperiodical`+
		`</InformationRegisterPeriodicity><WriteMode>Independent</WriteMode></Properties><ChildObjects>`+
		extBaseAttr("Dimension", "Номенклатура", "cfg:CatalogRef.Номенклатура")+
		extBaseAttr("Resource", "Ключ", "xs:string")+"</ChildObjects></InformationRegister></MetaDataObject>")},
}

func extBaseRef(id, pres string) canon.Obj {
	return canon.O("$dict", []any{[]any{"ref", id}, []any{"pres", pres}, []any{"type", "Справочник.Номенклатура"}})
}

// extBaseArgs – случай test_records_like_erp_through_temp_tables_and_load: записанный документ с двумя строками
// (ссылки с идентификаторами), проведение синтетики extBasePosting.
func extBaseArgs(t *testing.T) canon.Obj {
	b, err := os.ReadFile("../../../testdata/rt/movements_run.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	var args canon.Obj
	for _, r := range v.([]any) {
		row := r.(canon.Obj)
		if n, _ := row.Get("name"); strings.HasPrefix(n.(string), "test_movements.test_records_like_erp_through_temp_tables_and_load") {
			a, _ := row.Get("args")
			args = a.(canon.Obj)
			break
		}
	}
	if args == nil {
		t.Fatal("нет случая test_records_like_erp_through_temp_tables_and_load")
	}
	rows := canon.O("$list", []any{
		canon.O("$dict", []any{[]any{"Номенклатура", extBaseRef("ID-1", "Холодильник")}, []any{"Количество", int64(3)}}),
		canon.O("$dict", []any{[]any{"Номенклатура", extBaseRef("id-2", "Провод")}, []any{"Количество", int64(5)}})})
	out := make(canon.Obj, 0, len(args))
	for _, kv := range args {
		switch kv.K {
		case "existing":
			kv.V = true
		case "changes":
			kv.V = []any{}
		case "data":
			kv.V = canon.O("$dict", []any{[]any{"Склад", "Основной"}, []any{"Товары", rows}})
		case "asked":
			asked := make(canon.Obj, 0)
			for _, x := range kv.V.(canon.Obj) {
				switch x.K {
				case "loader":
					var l []any
					for _, it := range x.V.([]any) {
						s := it.([]any)
						if s[0] == "object" {
							s = []any{s[0], s[1], s[2], []any{[]any{"конфигурация", extBasePosting}}}
						}
						l = append(l, s)
					}
					x.V = l
				case "meta_of":
					x.V = extBaseMetas
				}
				asked = append(asked, x)
			}
			kv.V = asked
		}
		out = append(out, kv)
	}
	return out
}

// extBaseRun – прогон с данными базы data (nil – без них) → (движения, base_asked).
func extBaseRun(args canon.Obj, data *rt.Dict) (string, string) {
	return extBaseRunMode(args, data, true)
}

func extBaseRunMode(args canon.Obj, data *rt.Dict, enabled bool) (string, string) {
	saved := base.Ext
	base.Ext = enabled
	defer func() { base.Ext = saved }()
	a := startRunArgs(rt.NewShared(), args)
	a.Movements.Own = true
	a.Movements.Assume = rt.NewDict()
	a.Movements.Base = rt.NewBaseData(data)
	res := startRunPlain(formcode.Run(a), base.NewDumper(nil)).(canon.Obj)
	mv, _ := res.Get("movements")
	var out []any
	ms, _ := mv.([]any)
	for _, m := range ms {
		o := m.(canon.Obj)
		reg, _ := o.Get("register")
		written, _ := o.Get("written")
		rows, _ := o.Get("rows")
		out = append(out, []any{reg, written, rows})
	}
	asked, _ := res.Get("base_asked")
	return string(canon.Encode(out)), string(canon.Encode(asked))
}

func extBaseData(typ1 string) *rt.Dict {
	obj := func(typ string) *rt.Dict { return rt.NewDict("Тип", typ) }
	objs := rt.NewDict("id-1", obj(typ1), "ID-2", obj("Материал"))
	key := func(id, k string) *rt.Dict {
		return rt.NewDict("Номенклатура", rt.NewDict("ref", id, "type", "Справочник.Номенклатура"), "Ключ", k)
	}
	return rt.NewDict("own", "doc-1", "objects", rt.NewDict("Справочник.Номенклатура", objs),
		"tables", rt.NewDict("РегистрСведений.Ключи", []any{key("id-2", "К2"), key("id-1", "К1")}))
}

func TestExtMovementLoadDefaults(t *testing.T) {
	raw := string(canon.Encode(extBaseArgs(t)))
	raw = strings.ReplaceAll(raw, "Н.Тип КАК Склад", "NULL КАК Склад")
	raw = strings.ReplaceAll(raw, "</ChildObjects></AccumulationRegister>",
		strings.ReplaceAll(strings.TrimSpace(extBaseAttr("Resource", "Стоимость", "xs:decimal")), `"`, `\"`)+
			"</ChildObjects></AccumulationRegister>")
	parsed, err := canon.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	args := parsed.(canon.Obj)
	for i, kv := range args {
		if kv.K == "catalog" {
			args[i].V = canon.O("objects", canon.O("AccumulationRegister.остатки", "Остатки"))
		}
	}
	got, _ := extBaseRun(args, extBaseData("Товар"))
	if !strings.Contains(got, `"Стоимость":"0"`) || !strings.Contains(got, `"Количество":"3"`) ||
		!strings.Contains(got, `"Склад":"?"`) {
		t.Fatalf("поля записи после Загрузить: %s", got)
	}
	legacy, _ := extBaseRunMode(args, extBaseData("Товар"), false)
	if strings.Contains(legacy, `"Стоимость":`) {
		t.Fatalf("режим без Ext: %s", legacy)
	}
}

// Неопределено из запроса в поле одного типа – пустое значение типа поля (как у 1С); составной тип – Неопределено.
func TestExtMovementLoadUndefined(t *testing.T) {
	raw := string(canon.Encode(extBaseArgs(t)))
	raw = strings.ReplaceAll(raw, "Н.Тип КАК Склад", "НЕОПРЕДЕЛЕНО КАК Склад, НЕОПРЕДЕЛЕНО КАК Вид")
	raw = strings.ReplaceAll(raw, "</ChildObjects></AccumulationRegister>",
		strings.ReplaceAll(`<Dimension uuid="1"><Properties><Name>Вид</Name><Type><v8:Type>xs:string</v8:Type>`+
			`<v8:Type>xs:decimal</v8:Type></Type></Properties></Dimension>`, `"`, `\"`)+
			"</ChildObjects></AccumulationRegister>")
	parsed, err := canon.Parse([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	args := parsed.(canon.Obj)
	for i, kv := range args {
		if kv.K == "catalog" {
			args[i].V = canon.O("objects", canon.O("AccumulationRegister.остатки", "Остатки"))
		}
	}
	got, _ := extBaseRun(args, extBaseData("Товар"))
	if !strings.Contains(got, `"Склад":"«»"`) || strings.Contains(got, `"Вид":"«»"`) || strings.Contains(got, `"Вид":"0"`) {
		t.Fatalf("Неопределено в полях записи после Загрузить: %s", got)
	}
	legacy, _ := extBaseRunMode(args, extBaseData("Товар"), false)
	if strings.Contains(legacy, `"Склад":"«»"`) {
		t.Fatalf("режим без Ext: %s", legacy)
	}
}

// Записанный документ, строки которого ссылаются на объекты базы по идентификатору: соединение со справочником и
// регистром сведений – по переданным данным базы (каждая строка – свой объект, регистр идентификатора не различает),
// реквизит через точку в коде и константа – тоже; без данных – допущение «пустой базы» и запрос: что дочитать.
func TestExtBaseRows(t *testing.T) {
	args := extBaseArgs(t)
	got, asked := extBaseRun(args, extBaseData("Товар"))
	for _, want := range []string{`"Склад":"«Товар»","Ключ":"«К1»","Количество":"3"`,
		`"Склад":"«Материал»","Ключ":"«К2»","Количество":"5"`} {
		if !strings.Contains(got, want) {
			t.Errorf("с данными базы нет %s:\n  %s", want, got)
		}
	}
	if !strings.Contains(asked, `"objects":{}`) || !strings.Contains(asked, `"tables":[]`) {
		t.Errorf("с данными базы – запрос: %s", asked)
	}
	none, asked := extBaseRun(args, rt.NewDict("own", "doc-1"))
	if strings.Contains(none, "«Товар»") || strings.Contains(none, "«К1»") {
		t.Errorf("без данных базы – значения базы: %s", none)
	}
	for _, want := range []string{`"Справочник.Номенклатура":["id-1","id-2"]`, `"РегистрСведений.Ключи"`} {
		if !strings.Contains(asked, want) {
			t.Errorf("без данных базы запрос без %s: %s", want, asked)
		}
	}
	if refused, _ := extBaseRun(args, extBaseData("Услуга")); strings.Contains(refused, `"Остатки",true,[{`) {
		t.Errorf("Тип «Услуга» у первой строки – отказ проведения, а записи: %s", refused)
	}
	if !strings.Contains(asked, `"constants":["РежимУчета"]`) {
		t.Errorf("без данных базы запрос без константы: %s", asked)
	}
	stop := extBaseData("Товар")
	stop.Set("constants", rt.NewDict("РежимУчета", "Стоп"))
	refused, asked := extBaseRun(args, stop)
	if strings.Contains(refused, `"Остатки",true,[{`) || !strings.Contains(asked, `"constants":[]`) {
		t.Errorf("константа «Стоп» из данных базы – отказ проведения, а записи: %s; запрос: %s", refused, asked)
	}
}

// Срез отбирает строки до выбора последней записи; будущие и исключённые записи не скрывают подходящую.
func TestExtBaseSlices(t *testing.T) {
	for _, tc := range []struct{ vt, want string }{{"СрезПоследних", "К1"}, {"СрезПервых", "Будущий"}} {
		t.Run(tc.vt, func(t *testing.T) {
			raw := string(canon.Encode(extBaseArgs(t)))
			raw = strings.ReplaceAll(raw, "Nonperiodical", "Day")
			raw = strings.ReplaceAll(raw, "РегистрСведений.Ключи КАК К", "РегистрСведений.Ключи."+tc.vt+`(ДАТАВРЕМЯ(2024, 2, 1), Ключ <> \"\"Исключён\"\") КАК К`)
			parsed, err := canon.Parse([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			data := extBaseData("Товар")
			row := func(date, key string) any {
				return rt.NewDict("Период", date, "Номенклатура", rt.NewDict("ref", "id-1", "type", "Справочник.Номенклатура"), "Ключ", key)
			}
			data.Set("tables", rt.NewDict("РегистрСведений.Ключи", []any{row("01.01.2024", "Ранний"), row("15.01.2024", "К1"), row("20.01.2024", "Исключён"), row("01.03.2024", "Будущий")}))
			got, _ := extBaseRun(parsed.(canon.Obj), data)
			if !strings.Contains(got, "«"+tc.want+"»") {
				t.Fatalf("%s: %s", tc.vt, got)
			}
			off, _ := extBaseRunMode(parsed.(canon.Obj), data, false)
			if strings.Contains(off, "«"+tc.want+"»") {
				t.Fatalf("Ext=false прочитал срез: %s", off)
			}
			data.Set("tables", rt.NewDict())
			_, asked := extBaseRun(parsed.(canon.Obj), data)
			if !strings.Contains(asked, "РегистрСведений.Ключи") {
				t.Fatalf("не запрошена основная таблица: %s", asked)
			}
			data.Set("tables", rt.NewDict("РегистрСведений.Ключи", []any{}))
			empty, asked := extBaseRun(parsed.(canon.Obj), data)
			if strings.Contains(empty, "«"+tc.want+"»") || !strings.Contains(asked, `"tables":[]`) {
				t.Fatalf("пустая таблица: %s; %s", empty, asked)
			}
		})
	}
}
