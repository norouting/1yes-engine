// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Мастер на данных базы клиента (только Go, base.Ext; conform/EXT.md): запрос данных базы (request), профиль тенанта
// с опциями и параметрами сеанса (fo:, session:), «из вашей базы» (base_data) – на синтетической конфигурации склада:
// форма заказа читает опцию, константы, параметры сеанса, реквизиты организации из константы и справочник складов.
package service

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/forms"
	"github.com/1yes-pro/engine/internal/viz"
)

func bpTyped(kind, name, typ string) string {
	return extObj(kind, name, name, `<Type><v8:Type>`+typ+`</v8:Type></Type>`, "")
}

const bpForm = `<?xml version="1.0" encoding="UTF-8"?>
<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config">
  <Events><Event name="OnCreateAtServer">ПриСозданииНаСервере</Event></Events>
  <Attributes>
    <Attribute name="Объект" id="1"><Type><v8:Type>cfg:DocumentObject.Заказ</v8:Type></Type><MainAttribute>true</MainAttribute></Attribute>
  </Attributes>
  <ChildItems>
    <InputField name="Склад" id="2"><DataPath>Объект.Склад</DataPath></InputField>
    <InputField name="Комментарий" id="3"><DataPath>Объект.Комментарий</DataPath></InputField>
    <LabelDecoration name="НадписьИНН" id="4"><Title><v8:item><v8:lang>ru</v8:lang><v8:content>ИНН организации</v8:content></v8:item></Title></LabelDecoration>
    <LabelDecoration name="НадписьБИК" id="5"><Title><v8:item><v8:lang>ru</v8:lang><v8:content>БИК банка</v8:content></v8:item></Title></LabelDecoration>
    <LabelDecoration name="НадписьРуководитель" id="6"><Title><v8:item><v8:lang>ru</v8:lang><v8:content>Руководитель</v8:content></v8:item></Title></LabelDecoration>
    <LabelDecoration name="НадписьУчет" id="7"><Title><v8:item><v8:lang>ru</v8:lang><v8:content>Полный учёт</v8:content></v8:item></Title></LabelDecoration>
    <LabelDecoration name="НадписьОбмен" id="8"><Title><v8:item><v8:lang>ru</v8:lang><v8:content>Режим обмена</v8:content></v8:item></Title></LabelDecoration>
    <LabelDecoration name="НадписьАвтор" id="9"><Title><v8:item><v8:lang>ru</v8:lang><v8:content>Автор</v8:content></v8:item></Title></LabelDecoration>
    <LabelDecoration name="НадписьСклады" id="10"><Title><v8:item><v8:lang>ru</v8:lang><v8:content>Склады есть</v8:content></v8:item></Title></LabelDecoration>
    <LabelDecoration name="НадписьАдреса" id="11"><Title><v8:item><v8:lang>ru</v8:lang><v8:content>Адреса</v8:content></v8:item></Title></LabelDecoration>
    <LabelDecoration name="НадписьОпция" id="12"><Title><v8:item><v8:lang>ru</v8:lang><v8:content>Партии</v8:content></v8:item></Title></LabelDecoration>
    <LabelDecoration name="НадписьСнимок" id="13"><Title><v8:item><v8:lang>ru</v8:lang><v8:content>Снимок</v8:content></v8:item></Title></LabelDecoration>
  </ChildItems>
</Form>`

const bpModule = `&НаСервере
Процедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)
	Элементы.НадписьОпция.Видимость = ПолучитьФункциональнуюОпцию("ВестиПартии");
	Элементы.НадписьСнимок.Видимость = ПолучитьФункциональнуюОпцию("ВестиСерии");
	Элементы.НадписьАдреса.Видимость = Константы.ИспользоватьАдреса.Получить();
	Элементы.НадписьУчет.Видимость = Константы.ВидУчета.Получить() = Перечисления.ВидыУчета.Полный;
	Орг = Константы.ОсновнаяОрганизация.Получить();
	Элементы.НадписьИНН.Видимость = ЗначениеЗаполнено(Орг.ИНН);
	Элементы.НадписьБИК.Видимость = ЗначениеЗаполнено(Орг.Банк.БИК);
	Элементы.НадписьРуководитель.Видимость = ЗначениеЗаполнено(Орг.Руководитель.ДатаРождения);
	Элементы.Комментарий.Видимость = ЗначениеЗаполнено(Константы.ОтветственныйЗаСклад.Получить());
	Элементы.НадписьОбмен.Видимость = ПараметрыСеанса.РежимОбмена;
	Элементы.НадписьАвтор.Видимость = ЗначениеЗаполнено(ПараметрыСеанса.ТекущийПользователь);
КонецПроцедуры
`

// bpRepo – синтетическая конфигурация склада; templatize: опция «ВестиПартии» – из профиля конфигурации (типовой базы),
// «ВестиСерии» – из снимка инфобазы; distributor: допущение о сеансе «РежимОбмена» нет (профиль пуст).
func bpRepo(t *testing.T, sha string) *source.Repo {
	t.Helper()
	cfg := `<?xml version="1.0" encoding="UTF-8"?>` + "\n<MetaDataObject " + extNS +
		`><Configuration uuid="00000000-0000-0000-0000-000000000001"><Properties><Name>Склад2</Name>` +
		`<Version>2.6.1</Version></Properties><ChildObjects>` +
		`<Catalog>Организации</Catalog><Catalog>Банки</Catalog><Catalog>ФизическиеЛица</Catalog>` +
		`<Catalog>Пользователи</Catalog><Catalog>Склады</Catalog><Enum>ВидыУчета</Enum><Document>Заказ</Document>` +
		`<Constant>ИспользоватьАдреса</Constant><Constant>ВидУчета</Constant><Constant>ОсновнаяОрганизация</Constant>` +
		`<Constant>ОтветственныйЗаСклад</Constant><SessionParameter>РежимОбмена</SessionParameter>` +
		`<SessionParameter>ТекущийПользователь</SessionParameter></ChildObjects></Configuration></MetaDataObject>`
	enum := `<?xml version="1.0" encoding="UTF-8"?>` + "\n<MetaDataObject " + extNS +
		`><Enum uuid="00000000-0000-0000-0000-000000000002"><Properties><Name>ВидыУчета</Name></Properties><ChildObjects>` +
		`<EnumValue uuid="00000000-0000-0000-0000-000000000003"><Properties><Name>Полный</Name></Properties></EnumValue>` +
		`<EnumValue uuid="00000000-0000-0000-0000-000000000004"><Properties><Name>Упрощенный</Name></Properties></EnumValue>` +
		`</ChildObjects></Enum></MetaDataObject>`
	files := map[string]string{
		"Configuration.xml": cfg,
		"Catalogs/Организации.xml": extObj("Catalog", "Организации", "Организации", "",
			extAttr("Attribute", "ИНН", "xs:string")+extAttr("Attribute", "Банк", "cfg:CatalogRef.Банки")+
				extAttr("Attribute", "Руководитель", "cfg:CatalogRef.ФизическиеЛица")),
		"Catalogs/Банки.xml":          extObj("Catalog", "Банки", "Банки", "", extAttr("Attribute", "БИК", "xs:string")),
		"Catalogs/ФизическиеЛица.xml": extObj("Catalog", "ФизическиеЛица", "Физические лица", "", extAttr("Attribute", "ДатаРождения", "xs:dateTime")),
		"Catalogs/Пользователи.xml":   extObj("Catalog", "Пользователи", "Пользователи", "", ""),
		"Catalogs/Склады.xml": extObj("Catalog", "Склады", "Склады", "",
			extAttr("Attribute", "Адрес", "xs:string")+extAttr("Attribute", "Ответственный", "cfg:CatalogRef.Пользователи")),
		"Enums/ВидыУчета.xml": enum,
		"Documents/Заказ.xml": extObj("Document", "Заказ", "Заказ", "<DefaultObjectForm>Document.Заказ.Form.ФормаДокумента</DefaultObjectForm>",
			extAttr("Attribute", "Склад", "cfg:CatalogRef.Склады")+extAttr("Attribute", "Комментарий", "xs:string")+
				"<Form>ФормаДокумента</Form>"),
		"Documents/Заказ/Forms/ФормаДокумента/Ext/Form.xml":        bpForm,
		"Documents/Заказ/Forms/ФормаДокумента/Ext/Form/Module.bsl": bpModule,
		"Constants/ИспользоватьАдреса.xml":                         bpTyped("Constant", "ИспользоватьАдреса", "xs:boolean"),
		"Constants/ВидУчета.xml":                                   bpTyped("Constant", "ВидУчета", "cfg:EnumRef.ВидыУчета"),
		"Constants/ОсновнаяОрганизация.xml":                        bpTyped("Constant", "ОсновнаяОрганизация", "cfg:CatalogRef.Организации"),
		"Constants/ОтветственныйЗаСклад.xml":                       bpTyped("Constant", "ОтветственныйЗаСклад", "cfg:CatalogRef.Пользователи"),
		"SessionParameters/РежимОбмена.xml":                        bpTyped("SessionParameter", "РежимОбмена", "xs:boolean"),
		"SessionParameters/ТекущийПользователь.xml":                bpTyped("SessionParameter", "ТекущийПользователь", "cfg:CatalogRef.Пользователи"),
	}
	cache := filepath.Join(t.TempDir(), "bp-repo", sha)
	for rel, text := range files {
		p := filepath.Join(cache, "files", "src", "cf", filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := source.Open("bp-repo", sha, "src/cf", cache)
	r.Call = func(method, url string, body any, timeout time.Duration, retries int) (int, []byte, error) {
		switch url {
		case source.Templatize + "/code-search":
			return 200, []byte(`{"commit_sha": "` + sha + `", "total": 0, "matches": []}`), nil
		case source.Templatize + "/functional-option-values":
			return 200, []byte(`{"options": {"ВестиПартии": {"value": false, "source": "profile"}, ` +
				`"ВестиСерии": {"value": true, "source": "infobase"}}}`), nil
		}
		return offlineCall(method, url, body, timeout, retries)
	}
	r.Absent = func(string) bool { return true }
	r.Write = func(string, []byte) error { return nil }
	return r
}

// bpServer – сервис на bpRepo; ext – base.Ext.
func bpServer(t *testing.T, ext bool) (*Server, *source.Repo) {
	t.Helper()
	old := base.Ext
	base.Ext = ext
	t.Cleanup(func() { base.Ext = old })
	ResetCaches()
	viz.ResetCaches()
	forms.ResetWizard()
	repo := bpRepo(t, "bp00000000000000000000000000000000000001")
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
	return s, repo
}

func bpBuild(t *testing.T, s *Server, kv ...any) canon.Obj {
	t.Helper()
	body := canon.O(append([]any{"repo", "bp-repo", "base", "Документ.Заказ", "form", "ФормаДокумента",
		"answers", canon.Obj{}}, kv...)...)
	code, v := extPost(t, s, "/api/config/build", body)
	o, _ := v.(canon.Obj)
	if code != 200 {
		t.Fatalf("сборка: %d %s", code, canon.PyDumps(v, false))
	}
	return o
}

// bpStable – ответ без времени сборки (took) и без случайных id узлов холста (nodes, els) – для сравнения ответов.
func bpStable(v any) string {
	var strip func(v any) any
	strip = func(v any) any {
		switch x := v.(type) {
		case canon.Obj:
			out := canon.Obj{}
			for _, kv := range x {
				if kv.K != "took" && kv.K != "nodes" && kv.K != "els" {
					out = append(out, canon.KV{K: kv.K, V: strip(kv.V)})
				}
			}
			return out
		case []any:
			out := make([]any, len(x))
			for i, e := range x {
				out[i] = strip(e)
			}
			return out
		}
		return v
	}
	return string(canon.PyDumps(strip(v), false))
}

func bpRows(t *testing.T, out canon.Obj) map[string]canon.Obj {
	t.Helper()
	dr, _ := extField(out, "data_request").(canon.Obj)
	if dr == nil {
		t.Fatalf("нет data_request: %s", bpStable(out))
	}
	rows := map[string]canon.Obj{}
	for _, r := range extField(dr, "rows").([]any) {
		o := r.(canon.Obj)
		rows[extField(o, "key").(string)] = o
	}
	return rows
}

// bpQuestions – вопросы плана по ключу.
func bpQuestions(out canon.Obj) map[string]canon.Obj {
	qs := map[string]canon.Obj{}
	plan, _ := extField(out, "plan").(canon.Obj)
	add := func(groups any) {
		for _, g := range asList(groups) {
			for _, q := range asList(extField(g, "items")) {
				o := q.(canon.Obj)
				qs[extField(o, "key").(string)] = o
			}
		}
	}
	add(extField(plan, "steps"))
	add(extField(plan, "more"))
	for _, q := range asList(extField(plan, "other")) {
		o := q.(canon.Obj)
		qs[extField(o, "key").(string)] = o
	}
	return qs
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

func bpJSON(v any) string { return string(canon.PyDumps(v, true)) }

// Без base.Ext флаги запроса, base_data и ключи fo:/session: профиля не меняют ответ – сборка как у Python.
func TestBaseProfileOffAsPython(t *testing.T) {
	s, _ := bpServer(t, false)
	plain := bpStable(bpBuild(t, s))
	got := bpStable(bpBuild(t, s, "request", true, "base_data", canon.O("at", "2026-10-28T10:00:00Z",
		"infobase", "Склад (рабочая)", "keys", []any{"fo:ВестиПартии", "session:РежимОбмена"}),
		"profile", canon.O("fo:ВестиПартии", true, "session:РежимОбмена", true)))
	if got != plain {
		t.Fatalf("без base.Ext ответ изменился:\n%s\n---\n%s", got, plain)
	}
}

// С base.Ext, но без request, base_data и ключей fo:/session: – ответ тот же, что без base.Ext.
func TestBaseProfileExtWithoutFlags(t *testing.T) {
	s0, _ := bpServer(t, false)
	plain := bpStable(bpBuild(t, s0, "profile", canon.O("const:ИспользоватьАдреса", true)))
	s1, _ := bpServer(t, true)
	got := bpStable(bpBuild(t, s1, "profile", canon.O("const:ИспользоватьАдреса", true)))
	if got != plain {
		t.Fatalf("base.Ext без флагов меняет ответ:\n%s\n---\n%s", got, plain)
	}
	if strings.Contains(got, "data_request") || strings.Contains(got, "base_label") {
		t.Fatal("без флагов – ни запроса данных, ни подписи базы")
	}
}

// Запрос данных базы: всё, что сборка взяла не из базы клиента, – с тем, что прочитать, разделом и где влияет.
func TestDataRequestForm(t *testing.T) {
	s, _ := bpServer(t, true)
	// профиль конфигурации задал банк и руководителя организации примером №1 – так код дочитывает их реквизиты (в
	// примере без профиля ссылки пусты); строки наборов records: – forms/ext_data_request_test.go
	prof := canon.O("sample:Справочник.Организации.Банк#1", "№1", "sample:Справочник.Организации.Руководитель#1", "№1")
	out := bpBuild(t, s, "request", true, "profile", prof)
	dr := extField(out, "data_request").(canon.Obj)
	rows := bpRows(t, out)
	t.Logf("data_request: %s", bpJSON(dr))
	if extField(dr, "v") != int64(1) || extField(dr, "repo") != "bp-repo" {
		t.Errorf("шапка запроса: %s", bpJSON(dr))
	}
	if bpJSON(extField(dr, "target")) != bpJSON(canon.O("form", "ФормаДокумента", "kind", "form", "object", "Документ.Заказ")) {
		t.Errorf("target: %s", bpJSON(extField(dr, "target")))
	}
	if bpJSON(extField(dr, "config")) != bpJSON(canon.O("name", "Склад2", "version", "2.6.1")) {
		t.Errorf("config: %s", bpJSON(extField(dr, "config")))
	}
	want := func(key, section string, read any) canon.Obj {
		t.Helper()
		r := rows[key]
		if r == nil {
			t.Errorf("нет строки %s", key)
			return canon.Obj{}
		}
		if extField(r, "section") != section {
			t.Errorf("%s: раздел %v, ждали %s", key, extField(r, "section"), section)
		}
		if read == nil {
			if _, has := r.Get("read"); has {
				t.Errorf("%s: персональные данные не читаются, а read есть: %s", key, bpJSON(r))
			}
		} else if bpJSON(extField(r, "read")) != bpJSON(read) {
			t.Errorf("%s: read %s, ждали %s", key, bpJSON(extField(r, "read")), bpJSON(read))
		}
		return r
	}
	// опции, которые читает код формы, – спрашиваются (О7): из профиля конфигурации и из его снимка инфобазы (это не
	// база клиента)
	fo := want("fo:ВестиПартии", "options", canon.O("kind", "fo", "name", "ВестиПартии"))
	if bpJSON(extField(fo, "now")) != bpJSON(canon.O("source", "profile", "value", false)) {
		t.Errorf("fo:ВестиПартии now: %s", bpJSON(extField(fo, "now")))
	}
	ser := want("fo:ВестиСерии", "options", canon.O("kind", "fo", "name", "ВестиСерии"))
	if bpJSON(extField(ser, "now")) != bpJSON(canon.O("source", "profile", "value", true)) || extField(ser, "refresh") != nil {
		t.Errorf("fo:ВестиСерии: %s", bpJSON(ser))
	}
	// константы: булево, перечисление – настройки; ссылка – раздел решает коннектор; ссылка на пользователя – не читаем
	want("const:ИспользоватьАдреса", "settings", canon.O("kind", "const", "name", "ИспользоватьАдреса"))
	want("const:ВидУчета", "settings", canon.O("kind", "const", "name", "ВидУчета"))
	org := want("const:ОсновнаяОрганизация", "ref", canon.O("kind", "const", "name", "ОсновнаяОрганизация"))
	if extField(org, "type") != "ref" {
		t.Errorf("const:ОсновнаяОрганизация type: %v", extField(org, "type"))
	}
	want("const:ОтветственныйЗаСклад", "personal", nil)
	// параметры сеанса из журнала входов
	sess := want("session:РежимОбмена", "settings", canon.O("kind", "session", "name", "РежимОбмена"))
	if bpJSON(extField(sess, "now")) != bpJSON(canon.O("source", "не задана", "value", nil)) {
		t.Errorf("session:РежимОбмена now: %s", bpJSON(extField(sess, "now")))
	}
	if w := asList(extField(sess, "where")); len(w) != 1 || extField(w[0], "place") != "Режим обмена" {
		t.Errorf("session:РежимОбмена where: %s", bpJSON(extField(sess, "where")))
	}
	want("session:ТекущийПользователь", "personal", nil)
	// значения записи организации из константы – путём от константы; банк – через реквизит-ссылку
	var inn, bik, boss, bank canon.Obj
	for k, r := range rows {
		switch {
		case strings.HasPrefix(k, "sample:Справочник.Организации.ИНН#"):
			inn = r
		case strings.HasPrefix(k, "sample:Справочник.Банки.БИК#"):
			bik = r
		case strings.HasPrefix(k, "sample:Справочник.ФизическиеЛица.ДатаРождения#"):
			boss = r
		case strings.HasPrefix(k, "sample:Справочник.Организации.Банк#"):
			bank = r
		case strings.HasPrefix(k, "sample:Справочник.Склады"):
			t.Errorf("запись склада из примера в базе клиента не адресовать – в запросе её нет: %s", k)
		}
	}
	root := canon.O("const", "ОсновнаяОрганизация")
	if inn == nil || bpJSON(extField(inn, "read")) != bpJSON(canon.O("kind", "path", "path", []any{"ИНН"}, "root", root)) ||
		extField(inn, "section") != "sensitive" {
		t.Errorf("ИНН организации: %s", bpJSON(inn))
	}
	if bik == nil || bpJSON(extField(bik, "read")) != bpJSON(canon.O("kind", "path", "path", []any{"Банк", "БИК"}, "root", root)) {
		t.Errorf("БИК банка организации: %s", bpJSON(bik))
	}
	// банк задан профилем конфигурации, а не базой – тоже спрашивается, «чем подменено» – профиль
	if bank == nil || extField(extField(bank, "now"), "source") != "profile" ||
		bpJSON(extField(bank, "read")) != bpJSON(canon.O("kind", "path", "path", []any{"Банк"}, "root", root)) {
		t.Errorf("банк организации: %s", bpJSON(bank))
	}
	if boss == nil || extField(boss, "section") != "personal" {
		t.Errorf("дата рождения руководителя – персональные данные: %s", bpJSON(boss))
	} else if _, has := boss.Get("read"); has {
		t.Errorf("персональные данные не читаются: %s", bpJSON(boss))
	}
	if inn != nil {
		if w := asList(extField(inn, "where")); len(w) == 0 || extField(w[0], "place") != "ИНН организации" {
			t.Errorf("ИНН where: %s", bpJSON(extField(inn, "where")))
		}
		if extField(extField(inn, "now"), "source") != "example" {
			t.Errorf("ИНН now: %s", bpJSON(extField(inn, "now")))
		}
	}
	// у персональных – никогда нет read
	for k, r := range rows {
		if _, has := r.Get("read"); has && extField(r, "section") == "personal" {
			t.Errorf("%s: персональные данные с read", k)
		}
	}
	// id – sha256 канонического JSON строк без now
	bare := []any{}
	for _, r := range asList(extField(dr, "rows")) {
		o := canon.Obj{}
		for _, kv := range r.(canon.Obj) {
			if kv.K != "now" {
				o = append(o, kv)
			}
		}
		bare = append(bare, o)
	}
	sort.SliceStable(bare, func(i, j int) bool {
		return extField(bare[i], "key").(string) < extField(bare[j], "key").(string)
	})
	h := sha256.Sum256(canon.PyDumps(bare, true))
	if extField(dr, "id") != hex.EncodeToString(h[:]) {
		t.Errorf("id %v – не sha256 строк без now", extField(dr, "id"))
	}
	// тот же запрос – тот же id; константа из профиля конфигурации – «чем подменено» профиль; без request – запроса нет
	again := bpBuild(t, s, "request", true, "profile", prof)
	if extField(extField(again, "data_request"), "id") != extField(dr, "id") {
		t.Errorf("тот же запрос – другой id: %v != %v", extField(extField(again, "data_request"), "id"), extField(dr, "id"))
	}
	withConst := bpBuild(t, s, "request", true, "profile", canon.O("const:ИспользоватьАдреса", false))
	if r := bpRows(t, withConst)["const:ИспользоватьАдреса"]; extField(extField(r, "now"), "source") != "profile" {
		t.Errorf("константа из профиля конфигурации: now %s", bpJSON(extField(r, "now")))
	}
	if _, ok := bpBuild(t, s).Get("data_request"); ok {
		t.Error("без request – без запроса данных")
	}
}

// Профиль тенанта из базы: ключи base_data.keys не спрашиваются (кроме опций – О7), их вопросы – origin base, опция
// из базы – «как в вашей базе», над templatize; base_label – дата чтения.
func TestBaseDataProfile(t *testing.T) {
	s, _ := bpServer(t, true)
	first := bpRows(t, bpBuild(t, s, "request", true))
	innKey := ""
	for k := range first {
		if strings.HasPrefix(k, "sample:Справочник.Организации.ИНН#") {
			innKey = k
		}
	}
	if innKey == "" {
		t.Fatal("нет строки ИНН в первом запросе")
	}
	keys := []any{"fo:ВестиПартии", "const:ИспользоватьАдреса", "session:РежимОбмена", innKey}
	out := bpBuild(t, s, "request", true,
		"profile", canon.O("fo:ВестиПартии", true, "const:ИспользоватьАдреса", false, "session:РежимОбмена", true,
			innKey, "7700000001"),
		"base_data", canon.O("at", "2026-10-28T10:15:00+03:00", "infobase", "Склад (рабочая)", "keys", keys))
	if extField(out, "base_label") != "по данным вашей базы на 28.10.2026" {
		t.Errorf("base_label: %v", extField(out, "base_label"))
	}
	rows := bpRows(t, out)
	for _, k := range keys[1:] {
		if _, ok := rows[k.(string)]; ok {
			t.Errorf("%s пришёл из базы – в запросе его нет", k)
		}
	}
	// опция, которая меняет форму, – в запросе всегда: прочитанная раньше – обновление (О7)
	if r := rows["fo:ВестиПартии"]; extField(r, "refresh") != true ||
		bpJSON(extField(r, "now")) != bpJSON(canon.O("source", "base", "value", true)) {
		t.Errorf("опция из базы – обновлением: %s", bpJSON(r))
	}
	qs := bpQuestions(out)
	for _, k := range []string{"fo:ВестиПартии", "const:ИспользоватьАдреса", innKey} {
		if extField(qs[k], "origin") != "base" {
			t.Errorf("%s: origin %v, ждали base", k, extField(qs[k], "origin"))
		}
	}
	fo := qs["fo:ВестиПартии"]
	if extField(fo, "source") != "как в вашей базе" || extField(fo, "value") != true {
		t.Errorf("опция из базы над templatize (там Ложь): %s", bpJSON(fo))
	}
	// ответ аналитика – над опцией из базы
	ans := bpQuestions(bpBuild(t, s, "answers", canon.O("fo:ВестиПартии", false),
		"profile", canon.O("fo:ВестиПартии", true), "base_data", canon.O("at", "2026-10-28", "keys", []any{"fo:ВестиПартии"})))
	if q := ans["fo:ВестиПартии"]; extField(q, "value") != false || extField(q, "origin") != "answer" ||
		extField(q, "source") != "задано вами" {
		t.Errorf("ответ над опцией из базы: %s", bpJSON(q))
	}
	// опция профиля не из base_data.keys – как заданная на холсте
	prof := bpQuestions(bpBuild(t, s, "profile", canon.O("fo:ВестиПартии", true)))
	if q := prof["fo:ВестиПартии"]; extField(q, "source") != "задано вами" || extField(q, "origin") != "profile" ||
		extField(q, "value") != true {
		t.Errorf("опция профиля не из базы: %s", bpJSON(q))
	}
	// без даты – подпись без даты
	if l := forms.BaseLabel(""); l != "по данным вашей базы" {
		t.Errorf("BaseLabel без даты: %q", l)
	}
	if l := forms.BaseLabel("28.10.2026"); l != "по данным вашей базы на 28.10.2026" {
		t.Errorf("BaseLabel ДД.ММ.ГГГГ: %q", l)
	}
}

// Параметр сеанса профиля тенанта – наложение на прогон: видимость меняется, Repo (общий на конфигурацию) – нет.
func TestSessionOverlay(t *testing.T) {
	s, repo := bpServer(t, true)
	visible := func(out canon.Obj) string {
		return bpJSON(extField(extField(out, "elements"), "НадписьОбмен")) + bpJSON(extField(out, "hidden"))
	}
	plain := bpBuild(t, s)
	on := bpBuild(t, s, "profile", canon.O("session:РежимОбмена", true))
	off := bpBuild(t, s, "profile", canon.O("session:РежимОбмена", false))
	if visible(on) == visible(off) {
		t.Errorf("параметр сеанса из профиля не дошёл до прогона: %s", visible(on))
	}
	got, err := repo.SessionAssumptions()
	if err != nil || got.Len() != 0 {
		t.Errorf("допущения о сеансе Repo изменились: %v %v", got, err)
	}
	// снова без наложения – как в первый раз (кеши процесса – по отпечатку наложения)
	if bpStable(bpBuild(t, s)) != bpStable(plain) {
		t.Error("сборка без наложения после сборки с ним – другая")
	}
	r := bpRows(t, bpBuild(t, s, "request", true, "profile", canon.O("session:РежимОбмена", true)))["session:РежимОбмена"]
	if bpJSON(extField(r, "now")) != bpJSON(canon.O("source", "profile", "value", true)) {
		t.Errorf("параметр сеанса из профиля не из базы: %s", bpJSON(r))
	}
}

// Подбор на данных базы: готовый подбор из кеша на диске не читается (кеш общий для тенантов конфигурации).
func TestSuggestCachedWithBase(t *testing.T) {
	s, _ := bpServer(t, true)
	code, v := extPost(t, s, "/api/config/suggest", canon.O("repo", "bp-repo", "base", "Документ.Заказ",
		"form", "ФормаДокумента", "answers", canon.Obj{}, "cached", true, "base_data", canon.O("at", "2026-10-28")))
	if code != 200 || extField(v, "miss") != true {
		t.Errorf("кеш подбора с данными базы: %d %s", code, bpJSON(v))
	}
}
