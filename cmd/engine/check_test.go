// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/flows"
)

// Отказы до прогона: токен, разбор тела, сценарий, пути черновика – без обращения к templatize.
func TestCheckRejects(t *testing.T) {
	s := &checkServer{token: "т0кен", parallel: make(chan struct{}, 1)}
	h := s.handler()
	cases := []struct {
		name, auth, body string
		code             int
		msg              string
	}{
		{"без токена", "", `{}`, 401, "нужен токен"},
		{"чужой токен", "Bearer другой", `{}`, 401, "нужен токен"},
		{"неизвестное поле", "Bearer т0кен", `{"repository_id":"r","base":"Документ.А","patch":"x"}`, 400, "не разобран"},
		{"нет base", "Bearer т0кен", `{"repository_id":"r"}`, 400, "нужны repository_id и base"},
		{"диапазон коммитов", "Bearer т0кен", `{"repository_id":"r","base":"Документ.А","commit":"a..b"}`, 400,
			"один коммит"},
		{"выход из корня", "Bearer т0кен", `{"repository_id":"r","base":"Документ.А","files":{"src/cf/../x":"1"}}`, 400,
			"от корня репо"},
		{"абсолютный путь", "Bearer т0кен", `{"repository_id":"r","base":"Документ.А","files":{"/etc/x":"1"}}`, 400,
			"от корня репо"},
		{"before: выход из корня", "Bearer т0кен",
			`{"repository_id":"r","base":"Документ.А","files":{"a":"1"},"before":{"../x":"1"}}`, 400, "от корня репо"},
		{"before без files", "Bearer т0кен", `{"repository_id":"r","base":"Документ.А","before":{"a":"1"}}`, 400,
			"вместе с files"},
		{"before с откатом", "Bearer т0кен",
			`{"repository_id":"r","base":"Документ.А","files":{"a":"1"},"before":{"a":"1"},"revert":true}`, 400,
			"без revert"},
		{"fo не bool", "Bearer т0кен", `{"repository_id":"r","base":"Документ.А","fo":{"Опция":"0"}}`, 400,
			"true или false"},
		{"data не объект", "Bearer т0кен", `{"repository_id":"r","base":"Документ.А","data":[1]}`, 400,
			"ожидается объект"},
		{"profile.fo не объект", "Bearer т0кен", `{"repository_id":"r","base":"Документ.А","profile":{"fo":[1]}}`,
			400, "profile.fo"},
		{"profile без fo", "Bearer т0кен", `{"repository_id":"r","base":"Документ.А","profile":{"at":"2026-11-10"}}`,
			400, "profile.fo"},
		{"profile.const не объект", "Bearer т0кен",
			`{"repository_id":"r","base":"Документ.А","profile":{"fo":{},"const":["А"]}}`, 400, "profile.const"},
		{"profile.session не объект", "Bearer т0кен",
			`{"repository_id":"r","base":"Документ.А","profile":{"fo":{},"session":1}}`, 400, "profile.session"},
		{"assume: не модуль", "Bearer т0кен",
			`{"repository_id":"r","base":"Документ.А","assume":[{"module":"src/cf/Documents/А.xml","values":{"Х":1}}]}`,
			400, "assume: module"},
		{"assume: не выражение", "Bearer т0кен", `{"repository_id":"r","base":"Документ.А",` +
			`"assume":[{"module":"src/cf/CommonModules/М/Ext/Module.bsl","values":{"А +":1}}]}`, 400, "не разобрано"},
		{"assume: сравнение", "Bearer т0кен", `{"repository_id":"r","base":"Документ.А",` +
			`"assume":[{"module":"src/cf/CommonModules/М/Ext/Module.bsl","values":{"Страна = Справочники.Страны.Россия":true}}]}`,
			400, "не переменная, свойство или вызов"},
		{"assume: индекс", "Bearer т0кен", `{"repository_id":"r","base":"Документ.А",` +
			`"assume":[{"module":"src/cf/CommonModules/М/Ext/Module.bsl","values":{"Т[0]":1}}]}`, 400, "не переменная"},
		{"assume: без значений", "Bearer т0кен", `{"repository_id":"r","base":"Документ.А",` +
			`"assume":[{"module":"src/cf/CommonModules/М/Ext/Module.bsl","values":{}}]}`, 400, "assume: values"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "/check", strings.NewReader(c.body))
		if c.auth != "" {
			r.Header.Set("Authorization", c.auth)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.msg) {
			t.Errorf("%s: %d %s, ждали %d с %q", c.name, w.Code, w.Body.String(), c.code, c.msg)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/health", nil))
	if w.Code != http.StatusOK {
		t.Errorf("/health: %d", w.Code)
	}
}

// Сценарий из запроса – тот же spec, что собирает engine flows из флагов, с порядком data и fo из тела.
func TestCheckSpec(t *testing.T) {
	form, date := "ФормаДокумента", "01.10.2026"
	q := &checkRequest{RepositoryID: "r", Base: "Документ.А", Form: &form, Existing: true,
		Data: []byte(`{"Б":"1","А":{"x":2}}`), Change: [][2]string{{"Поле", "З"}}, Press: []string{"Заполнить"}, Post: true,
		SessionDate: &date, FO: []byte(`{"Опция2":false,"Опция1":true}`)}
	spec, msg := checkSpec(q)
	if msg != "" {
		t.Fatal(msg)
	}
	want := `{"base": "Документ.А", "form": "ФормаДокумента", "existing": true, "data": {"Б": "1", "А": {"x": 2}}, ` +
		`"change": [["Поле", "З"]], "write": true, "post": true, "session_date": "01.10.2026", ` +
		`"fo": {"Опция2": false, "Опция1": true}, "flow": false, "press": ["Заполнить"]}`
	if got := string(canon.PyDumps(spec, false)); got != want {
		t.Errorf("spec:\n%s\nждали\n%s", got, want)
	}
	spec, _ = checkSpec(&checkRequest{RepositoryID: "r", Base: "Документ.А"})
	want = `{"base": "Документ.А", "form": null, "existing": false, "data": {}, "change": [], "write": false, ` +
		`"post": false, "session_date": null, "fo": {}, "flow": false}`
	if got := string(canon.PyDumps(spec, false)); got != want {
		t.Errorf("spec по умолчанию:\n%s\nждали\n%s", got, want)
	}
}

// Допущения: путь модуля (и расширения – тот же модуль объекта) → ключ модуля ядра, выражение – ключ ядра (регистр и
// пробелы не важны), раздел отчёта – перед первым разделом.
func TestCheckAssume(t *testing.T) {
	q := &checkRequest{RepositoryID: "r", Base: "Документ.А", Assume: []checkAssume{
		{Module: "src/cfe/Расш/Documents/Заказ/Ext/ObjectModule.bsl", Values: []byte(`{"Непокрытые.Количество()": 1}`)},
		{Module: "src/cf/Catalogs/Товары/Ext/ManagerModule.bsl", Values: []byte(`{"Выборка.Свободно": 6, "Флаг": true}`)},
		{Module: "src/cf/CommonModules/Общий/Ext/Module.bsl", Values: []byte(`{"Константы.Х.Получить()": null}`)},
		{Module: "src/cf/Documents/Заказ/Forms/Форма/Ext/Form/Module.bsl", Values: []byte(`{"Объект.Склад": "заполнено"}`)},
	}}
	spec, msg := checkSpec(q)
	if msg != "" {
		t.Fatal(msg)
	}
	want := `[{"module": ["object", "Document", "Заказ"], "values": {"%s": 1}}, ` +
		`{"module": ["manager", "Catalog", "Товары"], "values": {"%s": 6, "%s": true}}, ` +
		`{"module": ["common", "", "Общий"], "values": {"%s": null}}, ` +
		`{"module": ["form", "", "модуль формы"], "values": {"%s": "заполнено"}}]`
	var keys []any
	for _, e := range []string{"непокрытые . КОЛИЧЕСТВО ( )", "Выборка.Свободно", "Флаг", "Константы.Х.Получить()",
		"Объект.Склад"} {
		x, err := bsl.Expression(e)
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, bsl.ExprKey(x))
	}
	got := string(canon.PyDumps(spec[len(spec)-1].V, false))
	if w := fmt.Sprintf(want, keys...); got != w {
		t.Errorf("assume:\n%s\nждали\n%s", got, w)
	}
	text := withAssume("# Заголовок\n\nИзменённых процедур 1.\n\n## Что правка меняет – 0\n", q.Assume[:1], true, nil)
	if !strings.Contains(text, "процедур 1.\n\n## Допущения сценария – 1\n") ||
		!strings.Contains(text, "- src/cfe/Расш/Documents/Заказ/Ext/ObjectModule.bsl · Непокрытые.Количество() = 1\n\n## Что") {
		t.Errorf("раздел допущений:\n%s", text)
	}
	if text := withAssume("# Сценарий\n\n## 1. Ход\n", q.Assume[:1], false, nil); strings.Contains(text, "правки") {
		t.Errorf("сценарий без черновика – без «до и после правки»:\n%s", text)
	}
}

// Черновик агента (LF, без BOM) поверх выгрузки 1С (CRLF, BOM) – в стиле выгрузки; уже в стиле или новый файл – как есть.
func TestCheckStyle(t *testing.T) {
	for _, c := range []struct{ orig, text, want string }{
		{"\ufeffА\r\nБ\r\n", "А\nВ\n", "\ufeffА\r\nВ\r\n"},
		{"\ufeffА\r\nБ\r\n", "\ufeffА\r\nВ\r\n", "\ufeffА\r\nВ\r\n"},
		{"А\nБ\n", "А\nВ\n", "А\nВ\n"},
		{"", "А\nВ\n", "А\nВ\n"},
		{"\ufeffА\r\nБ\r\n", "А\nВ\r\nГ\n", "\ufeffА\r\nВ\r\nГ\r\n"}, // смешанные концы – все CRLF
		{"А\nБ\n", "А\r\nВ\nГ\r\n", "А\nВ\nГ\n"},                     // CRLF поверх LF – LF
	} {
		if got := string(checkStyle([]byte(c.orig), []byte(c.text))); got != c.want {
			t.Errorf("%q поверх %q: %q, ждали %q", c.text, c.orig, got, c.want)
		}
	}
}

// Порог тяжёлого отчёта (heavy): больше порога – checkHeavy и через обёртку ошибки (flows.Check отдаёт её как есть),
// в пределе и без порога – отчёт идёт.
func TestCheckSites(t *testing.T) {
	start := time.Now()
	if err := checkSites(0, start)(500); err != nil {
		t.Errorf("без порога: %v", err)
	}
	if err := checkSites(30, start)(30); err != nil {
		t.Errorf("в пределе: %v", err)
	}
	var h checkHeavy
	if err := checkSites(30, start)(31); !errors.As(fmt.Errorf("отчёт: %w", err), &h) || h.contexts != 31 || h.after < 0 {
		t.Errorf("сверх порога: %v", err)
	}
}

// Опции базы клиента в отчёте по черновику: строка перед первым разделом – откуда и сколько; без профиля – отчёт как был.
func TestCheckProfile(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	text := "# Заголовок\n\nИзменённых процедур 1.\n\n## Что правка меняет – 0\n"
	if got := withProfile(text, nil); got != text {
		t.Errorf("без профиля:\n%s", got)
	}
	p := &checkProfile{At: "2026-11-10T09:15:00Z", Infobase: "ERP (копия)", fo: canon.Obj{{K: "А", V: true}, {K: "Б", V: false}}}
	want := "# Заголовок\n\nИзменённых процедур 1.\n\nФункциональные опции из базы клиента «ERP (копия)» от 2026-11-10 " +
		"(2): в прогонах – «снимок базы», остальные – значения продукта.\n\n## Что правка меняет – 0\n"
	if got := withProfile(text, p); got != want {
		t.Errorf("с профилем:\n%s\nждали\n%s", got, want)
	}
	if got := profileFrom(&checkProfile{fo: canon.Obj{}}); got != "из базы клиента (0)" {
		t.Errorf("без базы и даты: %q", got)
	}
	p.consts, p.session = canon.Obj{{K: "ВалютаУчета", V: nil}}, canon.Obj{{K: "ТекущийПользователь", V: nil}}
	if got := withProfile(text, p); !strings.Contains(got, "(2): в прогонах – «снимок базы», остальные – значения "+
		"продукта. Константы (1) и параметры сеанса (1) из базы: булевы, числа, строки, перечисления и ссылки – в "+
		"прогонах, основание «снимок». Параметры сеанса – из сеанса пользователя, который подключил базу: у "+
		"пользователя с другими правами и настройками прогон может пойти иначе.\n\n## Что правка меняет") {
		t.Errorf("с константами и параметрами сеанса:\n%s", got)
	}
	p.session = nil // только константы – общие у базы, без оговорки о сеансе
	if got := withProfile(text, p); strings.Contains(got, "сеанса пользователя") {
		t.Errorf("без параметров сеанса – без оговорки:\n%s", got)
	}
	base.Ext = false
	if got := withProfile(text, p); got != text {
		t.Errorf("без base.Ext – как прежде:\n%s", got)
	}
}

// Входы прогонов для базы клиента: константы и параметры сеанса, которых не дали ни профиль, ни данные сценария, и
// которые не поставил код, – по одному, по алфавиту; текст, хранилище, дата и составной тип – не спрашиваются (пароли и
// ключи из базы не просим); спрашивать нечего – nil.
func TestCheckBaseInputs(t *testing.T) {
	dir := t.TempDir()
	typed := map[string]string{"Constants/А": "xs:boolean", "Constants/Б": "xs:boolean", "Constants/В": "xs:decimal",
		"Constants/Г": "xs:boolean", "Constants/Д": "cfg:EnumRef.Режимы", "Constants/Пароль": "xs:string",
		"Constants/Настройки": "v8:ValueStorage", "SessionParameters/Сеанс": "xs:boolean",
		"SessionParameters/Пользователь": "cfg:CatalogRef.Пользователи", "SessionParameters/Язык": "xs:string"}
	for rel, typ := range typed {
		p := filepath.Join(dir, "files", "src", "cf", filepath.FromSlash(rel)+".xml")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		x := "<MetaDataObject><Properties><Type><v8:Type>" + typ + "</v8:Type></Type></Properties></MetaDataObject>"
		if err := os.WriteFile(p, []byte(x), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	repo := source.Open("test-repo", "abc", "src/cf", dir)
	repo.Absent = func(string) bool { return true }
	p := &checkProfile{consts: canon.Obj{{K: "А", V: true}}, session: canon.Obj{{K: "Сеанс", V: nil}}}
	b := newBaseInputs(p, canon.Obj{{K: "Константы.Б", V: int64(1)}, {K: "Вид", V: "х"}})
	if got := b.reply(); got != nil {
		t.Errorf("до прогонов: %v", got)
	}
	rec := func(key, name string, code bool) canon.Obj {
		r := canon.O("key", key, "name", name, "reads", int64(1))
		if code {
			r = append(r, canon.KV{K: "set_by_code", V: true})
		}
		return r
	}
	run := func(consts, session []any) *flows.Run {
		return &flows.Run{Repo: repo, Result: canon.O("inputs", canon.O("consts", consts, "session", session))}
	}
	b.Post(run([]any{rec("а", "А", false), rec("б", "Б", false), rec("д", "Д", false), rec("г", "Г", true),
		rec("пароль", "Пароль", false), rec("настройки", "Настройки", false), rec("нет", "Нет", false)},
		[]any{rec("сеанс", "Сеанс", false), rec("пользователь", "Пользователь", false), rec("язык", "Язык", false)}))
	b.Post(run([]any{rec("в", "В", false), rec("д", "Д", false)}, nil))
	b.Post(&flows.Run{Repo: repo, Result: canon.O("trace", []any{})}) // сбой исполнения: входов нет
	want := canon.O("const", []any{"В", "Д"}, "session", []any{"Пользователь"})
	if got := b.reply(); !reflect.DeepEqual(got, want) {
		t.Errorf("входы: %v, ждали %v", got, want)
	}
}
