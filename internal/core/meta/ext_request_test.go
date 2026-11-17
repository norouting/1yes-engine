// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Строки функциональных опций запроса данных базы (только Go, base.Ext; conform/EXT.md): все опции конфигурации и
// расширений (О6), строка опции и отметка обновления прочитанного раньше (О7), флаги тела.
package meta

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// rqRepo – конфигурация с тремя опциями и расширение с четвёртой (и заимствованной опцией основной); templatize –
// значение одной опции в профиле конфигурации.
func rqRepo(t *testing.T) *source.Repo {
	t.Helper()
	ns := `xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" version="2.21"`
	files := map[string]string{
		"cf/Configuration.xml": `<?xml version="1.0" encoding="UTF-8"?>` + "\n<MetaDataObject " + ns +
			`><Configuration><Properties><Name>Склад</Name></Properties><ChildObjects><Catalog>Склады</Catalog>` +
			`<FunctionalOption>ВестиСклады</FunctionalOption><FunctionalOption>ВестиПартии</FunctionalOption>` +
			`<Constant>УчетСкладов</Constant><FunctionalOption>ВестиСерии</FunctionalOption></ChildObjects>` +
			`</Configuration></MetaDataObject>`,
		"cfe/Доработка/Configuration.xml": `<?xml version="1.0" encoding="UTF-8"?>` + "\n<MetaDataObject " + ns +
			`><Configuration><Properties><Name>Доработка</Name></Properties><ChildObjects>` +
			`<FunctionalOption>ВестиСклады</FunctionalOption><FunctionalOption>ВестиМаркировку</FunctionalOption>` +
			`</ChildObjects></Configuration></MetaDataObject>`,
	}
	cache := filepath.Join(t.TempDir(), "rq-repo", "rq01")
	for rel, text := range files {
		p := filepath.Join(cache, "files", "src", filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := source.Open("rq-repo", "rq01", "src/cf", cache)
	r.Call = func(method, url string, body any, timeout time.Duration, retries int) (int, []byte, error) {
		switch url {
		case source.Templatize + "/functional-option-values":
			return 200, []byte(`{"options": {"ВестиПартии": {"value": false, "source": "profile"}}}`), nil
		case source.Templatize + "/code-search":
			return 200, []byte(`{"commit_sha": "rq01", "total": 0, "matches": []}`), nil
		}
		return 0, nil, &source.SourceError{Msg: "без сети: " + url}
	}
	r.Absent = func(string) bool { return true }
	r.Write = func(string, []byte) error { return nil }
	if err := r.AddExtensions([]string{"Доработка"}); err != nil {
		t.Fatal(err)
	}
	return r
}

func rqJSON(v any) string { return string(canon.PyDumps(rqCanon(v), true)) }

// rqCanon – строка запроса (словари py) → значение canon.
func rqCanon(v any) any {
	switch x := v.(type) {
	case *py.Dict[string, any]:
		o := canon.Obj{}
		for k, e := range x.All() {
			o = append(o, canon.KV{K: k, V: rqCanon(e)})
		}
		return o
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = rqCanon(e)
		}
		return out
	}
	return v
}

// Все опции – по порядку Configuration.xml, расширения – после, заимствованная – раз; не опции – нет.
func TestOptionNames(t *testing.T) {
	got := strings.Join(OptionNames(rqRepo(t)), ",")
	if got != "ВестиСклады,ВестиПартии,ВестиСерии,ВестиМаркировку" {
		t.Fatalf("опции: %s", got)
	}
}

// Строка опции: ключ fo:, чтение опции, раздел «Функциональные опции», да/нет; refresh – только у прочитанной раньше.
func TestOptionRow(t *testing.T) {
	r := OptionRow("ВестиСклады", "Вести склады", []any{}, true, "base", true)
	if got := rqJSON(r); got != `{"key": "fo:ВестиСклады", "label": "Вести склады", "now": {"source": "base", "value": true}, `+
		`"read": {"kind": "fo", "name": "ВестиСклады"}, "refresh": true, "section": "options", "type": "bool", "where": []}` {
		t.Errorf("строка: %s", got)
	}
	if r := OptionRow("ВестиСклады", "Вести склады", []any{}, nil, "не задана", false); r.Has("refresh") {
		t.Errorf("не прочитанная раньше – без refresh: %s", rqJSON(r))
	}
}

// Все опции, которых в запросе нет: где пусто, значение профиля конфигурации – profile, иначе «не задана»; подпись –
// функцией; refresh – по ключам base_data.keys.
func TestAllOptionRows(t *testing.T) {
	repo := rqRepo(t)
	rows := AllOptionRows(repo, func(k string) bool { return k == "fo:ВестиСерии" },
		func(n string) string { return "«" + n + "»" }, func(k string) bool { return k == "fo:ВестиСклады" })
	var keys []string
	by := map[string]string{}
	for _, r := range rows {
		k, _ := r.Get("key")
		keys = append(keys, k.(string))
		by[k.(string)] = rqJSON(r)
	}
	if got := strings.Join(keys, ","); got != "fo:ВестиСклады,fo:ВестиПартии,fo:ВестиМаркировку" {
		t.Fatalf("строки: %s", got)
	}
	if got := by["fo:ВестиПартии"]; !strings.Contains(got, `"now": {"source": "profile", "value": false}`) ||
		!strings.Contains(got, `"where": []`) || !strings.Contains(got, `"label": "«ВестиПартии»"`) ||
		strings.Contains(got, "refresh") {
		t.Errorf("опция профиля конфигурации: %s", got)
	}
	if got := by["fo:ВестиСклады"]; !strings.Contains(got, `"now": {"source": "не задана", "value": null}`) ||
		!strings.Contains(got, `"refresh": true`) {
		t.Errorf("прочитанная раньше: %s", got)
	}
	if v, now := OptionNow(repo, "ВестиПартии"); v != false || now != "profile" {
		t.Errorf("OptionNow: %v %s", v, now)
	}
}

// Флаги тела: all_options – только true; ключи – строки списка.
func TestReqOptsOf(t *testing.T) {
	o := ReqOptsOf(true, []any{"fo:ВестиСклады", int64(1), "const:УчетСкладов"})
	if !o.AllOptions || !o.Keys["fo:ВестиСклады"] || !o.Keys["const:УчетСкладов"] || len(o.Keys) != 2 {
		t.Errorf("флаги: %+v", o)
	}
	for _, v := range []any{nil, "true", int64(1), false} {
		if ReqOptsOf(v, nil).AllOptions {
			t.Errorf("all_options %v – не флаг", v)
		}
	}
}
