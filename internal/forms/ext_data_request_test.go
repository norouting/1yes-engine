// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Запрос данных базы мастера (только Go, base.Ext; conform/EXT.md): строки наборов записей (records:) – поля набора
// без персональных данных, строк не больше, чем в примере; id – без now и порядка; подпись даты базы; без кеша подбора
// на диске при данных базы.
package forms

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
)

const drNS = `xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
	`xmlns:xr="http://v8.1c.ru/8.3/xcf/readable" xmlns:xs="http://www.w3.org/2001/XMLSchema" ` +
	`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" version="2.21"`

func drAttrXML(tag, name, typ string) string {
	return `<` + tag + `><Properties><Name>` + name + `</Name><Type><v8:Type>` + typ + `</v8:Type></Type></Properties></` +
		tag + `>`
}

func drObjXML(kind, name, children string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>` + "\n<MetaDataObject " + drNS + `><` + kind + `><Properties><Name>` +
		name + `</Name></Properties><ChildObjects>` + children + `</ChildObjects></` + kind + `></MetaDataObject>`
}

func drTSXML(name, cols string) string {
	return `<TabularSection><Properties><Name>` + name + `</Name></Properties><ChildObjects>` + cols +
		`</ChildObjects></TabularSection>`
}

// drRepo – конфигурация: склады с ответственным-пользователем, контактной информацией и товарами; регистр контактов
// физлиц (измерение – физлицо).
func drRepo(t *testing.T) *source.Repo {
	t.Helper()
	files := map[string]string{
		"Configuration.xml": `<?xml version="1.0" encoding="UTF-8"?>` + "\n<MetaDataObject " + drNS +
			`><Configuration><Properties><Name>Склад3</Name><Version>1.0</Version></Properties></Configuration></MetaDataObject>`,
		"Catalogs/Склады.xml": drObjXML("Catalog", "Склады", drAttrXML("Attribute", "Адрес", "xs:string")+
			drAttrXML("Attribute", "Ответственный", "cfg:CatalogRef.Пользователи")+
			drTSXML("КонтактнаяИнформация", drAttrXML("Attribute", "Представление", "xs:string"))+
			drTSXML("Товары", drAttrXML("Attribute", "Товар", "cfg:CatalogRef.Товары")+
				drAttrXML("Attribute", "Кладовщик", "cfg:CatalogRef.Сотрудники"))),
		"Catalogs/ДокументыФизлиц.xml": `<?xml version="1.0" encoding="UTF-8"?>` + "\n<MetaDataObject " + drNS +
			`><Catalog><Properties><Name>ДокументыФизлиц</Name><Owners><xr:Item xsi:type="xr:MDObjectRef">` +
			`Catalog.ФизическиеЛица</xr:Item></Owners></Properties><ChildObjects>` +
			drAttrXML("Attribute", "Номер", "xs:string") + `</ChildObjects></Catalog></MetaDataObject>`,
		"InformationRegisters/КонтактыФизлиц.xml": drObjXML("InformationRegister", "КонтактыФизлиц",
			drAttrXML("Dimension", "ФизЛицо", "cfg:CatalogRef.ФизическиеЛица")+drAttrXML("Resource", "Телефон", "xs:string")),
	}
	cache := filepath.Join(t.TempDir(), "dr-repo", "dr00000001")
	for rel, text := range files {
		p := filepath.Join(cache, "files", "src", "cf", filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := source.Open("dr-repo", "dr00000001", "src/cf", cache)
	r.Call = func(method, url string, body any, timeout time.Duration, retries int) (int, []byte, error) {
		if url == source.Templatize+"/code-search" { // поиск по коду (расширения) – пустая выдача на коммите
			return 200, []byte(`{"commit_sha": "dr00000001", "total": 0, "matches": []}`), nil
		}
		return 0, nil, &source.SourceError{Msg: "без сети: " + url}
	}
	r.Absent = func(string) bool { return true }
	r.Write = func(string, []byte) error { return nil }
	SetCanvasRepo(r.Name, false, r)
	t.Cleanup(func() { SetCanvasRepo(r.Name, false, nil) })
	return r
}

// drRecordsQ – вопрос records: в виде плана мастера (recordsQuestions).
func drRecordsQ(obj, origin string, fields, ts L, recs int) D {
	value := newL()
	for i := 0; i < recs; i++ {
		value.Append(newD("fields", newD("Наименование", "Запись "+itoa(i+1))))
	}
	return newD("key", "records:"+obj, "label", "Склады", "tech", obj,
		"type", newD("kind", "records", "set", newD("hier", false, "fields", fields, "ts", ts)), "value", value,
		"known", true, "impact", 1, "affects", newL(newD("name", "СписокСкладов", "title", "Склады", "shown", true)),
		"origin", origin)
}

func drField0(name, kind, ref string) D {
	t := newD("kind", kind)
	if ref != "" {
		t.Set("ref", ref)
	}
	return newD("name", name, "title", name, "type", t)
}

func drRun(t *testing.T, qs ...any) map[string]D {
	t.Helper()
	res := newD("object", newD("ref", "Документ.Заказ"), "form", newD("name", "ФормаДокумента"), "elements", newD(),
		"plan", newD("steps", newL(newD("id", "data", "items", newL(qs...))), "more", newL(), "other", newL()))
	x := &buildExt{opts: BuildOpts{Request: true}, keys: map[string]bool{}, baseFo: newD(), session: newD(),
		saved: newD(), infos: map[D]D{}}
	x.infos[res] = newD()
	dr := dataRequest("dr-repo", res, x)
	if !pyEq(get(dr, "v"), 1) || !pyEq(get(get(dr, "config"), "name"), "Склад3") {
		t.Errorf("шапка: %s", canon.PyDumps(toCanon(dr), true))
	}
	out := map[string]D{}
	for _, r := range items(get(dr, "rows")) {
		out[pyStr(get(r, "key"))] = r.(D)
	}
	return out
}

func TestDataRequestRecords(t *testing.T) {
	drRepo(t)
	fields := newL(drField0("Наименование", "str", ""), drField0("Адрес", "str", ""),
		drField0("Ответственный", "ref", "Справочник.Пользователи"), drField0("Владелец", "ref", "Справочник.Сотрудники"))
	ts := newL(newD("name", "КонтактнаяИнформация", "title", "Контакты",
		"cols", newL(drField0("Представление", "str", ""))),
		newD("name", "Товары", "title", "Товары", "cols", newL(drField0("Товар", "ref", "Справочник.Товары"),
			drField0("Кладовщик", "any", ""))))
	rows := drRun(t,
		drRecordsQ("Справочник.Склады", "example", fields, ts, 3),
		drRecordsQ("РегистрСведений.КонтактыФизлиц", "profile", newL(drField0("Телефон", "str", "")), newL(), 2),
		drRecordsQ("Справочник.ФизическиеЛица", "example", newL(drField0("Наименование", "str", "")), newL(), 1),
		drRecordsQ("Справочник.Товары", "answer", newL(drField0("Наименование", "str", "")), newL(), 1))
	st := rows["records:Справочник.Склады"]
	if st == nil {
		t.Fatalf("нет набора складов: %v", rows)
	}
	read := asD(get(st, "read"))
	got := canon.PyDumps(toCanon(read), true)
	// поля набора без ссылок на пользователей и сотрудников (по метаданным и по типу поля), без контактной
	// информации и колонок-персональных данных; строк – сколько в примере
	want := canon.PyDumps(canon.O("fields", []any{"Наименование", "Адрес"}, "kind", "records", "limit", 3,
		"obj", "Справочник.Склады", "ts", canon.O("Товары", []any{"Товар"})), true)
	if string(got) != string(want) {
		t.Errorf("read набора складов:\n%s\nждали\n%s", got, want)
	}
	if !pyEq(get(st, "section"), "sensitive") || !pyEq(get(st, "type"), "records") ||
		!pyEq(get(get(st, "now"), "source"), "example") || len(items(get(get(st, "now"), "value"))) != 3 {
		t.Errorf("набор складов: %s", canon.PyDumps(toCanon(st), true))
	}
	if w := items(get(st, "where")); len(w) != 1 || !pyEq(get(w[0], "place"), "Склады") || !pyEq(get(w[0], "affects"), 1) {
		t.Errorf("where: %s", canon.PyDumps(toCanon(get(st, "where")), true))
	}
	// регистр с измерением-физлицом и справочник физлиц – персональные данные, без read
	for _, k := range []string{"records:РегистрСведений.КонтактыФизлиц", "records:Справочник.ФизическиеЛица"} {
		r := rows[k]
		if r == nil || !pyEq(get(r, "section"), "personal") || r.Has("read") {
			t.Errorf("%s – персональные данные без read: %v", k, r)
		}
	}
	if !pyEq(get(get(rows["records:РегистрСведений.КонтактыФизлиц"], "now"), "source"), "profile") {
		t.Errorf("набор из профиля конфигурации: now %v", get(rows["records:РегистрСведений.КонтактыФизлиц"], "now"))
	}
	// ответ аналитика не спрашивается
	if _, ok := rows["records:Справочник.Товары"]; ok {
		t.Error("набор, заданный ответом аналитика, – не из базы и не спрашивается")
	}
	// подчинённый справочнику физлиц: владелец – персональные данные, остальные поля читаются
	own := drRun(t, drRecordsQ("Справочник.ДокументыФизлиц", "example",
		newL(drField0("Номер", "str", ""), drField0("Владелец", "any", "")), newL(), 2))
	if got := canon.PyDumps(toCanon(get(get(own["records:Справочник.ДокументыФизлиц"], "read"), "fields")), true); string(got) != `["Номер"]` {
		t.Errorf("поля подчинённого физлицам справочника: %s", got)
	}
	// пустой пример – хотя бы одна запись
	one := drRun(t, drRecordsQ("Справочник.Склады", "example", newL(drField0("Адрес", "str", "")), newL(), 0))
	if !pyEq(get(get(one["records:Справочник.Склады"], "read"), "limit"), 1) {
		t.Errorf("limit пустого примера: %v", get(one["records:Справочник.Склады"], "read"))
	}
}

func TestDataRequestID(t *testing.T) {
	a := newL(newD("key", "const:А", "read", newD("kind", "const", "name", "А"), "now", newD("value", 1)),
		newD("key", "const:Б", "read", newD("kind", "const", "name", "Б"), "now", newD("value", 2)))
	b := newL(newD("key", "const:Б", "read", newD("kind", "const", "name", "Б"), "now", newD("value", "другое")),
		newD("key", "const:А", "read", newD("kind", "const", "name", "А"), "now", newD("value", nil, "source", "profile")))
	c := newL(newD("key", "const:А", "read", newD("kind", "const", "name", "А")),
		newD("key", "const:Б", "read", newD("kind", "session", "name", "Б")))
	if drID(a) != drID(b) {
		t.Error("now и порядок строк в id не входят")
	}
	if drID(a) == drID(c) || len(drID(a)) != 64 {
		t.Errorf("другое чтение – другой id (sha256): %s %s", drID(a), drID(c))
	}
}

func TestDataRequestField(t *testing.T) {
	q := func(tech string, ts bool) D {
		d := newD("tech", tech)
		if ts {
			d.Set("ts", "Товары")
		}
		return d
	}
	for _, c := range []struct {
		q    D
		obj  string
		want string
	}{
		{q("Справочник.Организации.ИНН#1", false), "Справочник.Организации", "ИНН"},
		{q("Справочник.Организации.Товары.Цена#1", true), "Справочник.Организации", ""},
		{q("РегистрСведений.Цены[Товар=1].Цена#1", false), "РегистрСведений.Цены", ""},
		{q("Справочник.Банки.БИК#2", false), "Справочник.Организации", ""},
	} {
		if got := drField(c.q, c.obj); got != c.want {
			t.Errorf("drField(%v, %s) = %q", c.q, c.obj, got)
		}
	}
	if id := drRecID("Справочник.Организации", "3"); id != "ref:справочникссылка.организации:3" {
		t.Errorf("drRecID: %s", id)
	}
	if id := drRecID("ПланВидовХарактеристик.ВидыСубконто", "1"); id != "ref:планвидовхарактеристикссылка.видысубконто:1" {
		t.Errorf("drRecID ПВХ: %s", id)
	}
}

// С данными базы клиента готовый подбор из кеша на диске не читается; без них – читается, как у Python.
func TestSuggestCachedBase(t *testing.T) {
	r := drRepo(t)
	old := base.Ext
	base.Ext = true
	t.Cleanup(func() { base.Ext = old })
	answers := newD("records:Справочник.Склады", newL())
	sgSave(r, sgResultName("Документ.Заказ", "", answers), newD("answers", newD("x", 1), "task", "", "log", newL()))
	if got := SuggestCachedWith("dr-repo", "Документ.Заказ", "", answers, BuildOpts{}); !pyEq(get(got, "cached"), true) {
		t.Errorf("без данных базы – из кеша: %v", got)
	}
	got := SuggestCachedWith("dr-repo", "Документ.Заказ", "", answers, BuildOpts{Base: &BaseData{At: "2026-10-28"}})
	if !pyEq(get(got, "miss"), true) {
		t.Errorf("с данными базы кеш на диске не читается: %v", got)
	}
	base.Ext = false
	if got := SuggestCachedWith("dr-repo", "Документ.Заказ", "", answers, BuildOpts{Base: &BaseData{}}); !pyEq(get(got, "cached"), true) {
		t.Errorf("без base.Ext – как у Python: %v", got)
	}
	if strings.Contains(BaseLabel("2026-10-28T09:00:00Z"), "28.10.2026") == false {
		t.Error("BaseLabel ISO")
	}
}
