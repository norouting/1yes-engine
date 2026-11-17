// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): вход перебора правки в ОбработкаЗаполнения – данными и до Заполнить().
package flows

import (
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

// extPrefillRepo – документ Тест с реквизитом Срочно (булево) и модулем объекта module.
func extPrefillRepo(t *testing.T, module string) *source.Repo {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"src/cf/Documents/Тест.xml": `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
			`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Document uuid="00000000-0000-0000-0000-000000000001">` +
			`<Properties><Name>Тест</Name></Properties><ChildObjects><Attribute uuid="1"><Properties><Name>Срочно` +
			`</Name><Type><v8:Type>xs:boolean</v8:Type></Type></Properties></Attribute></ChildObjects></Document>` +
			`</MetaDataObject>`,
		"src/cf/Documents/Тест/Ext/ObjectModule.bsl": module,
		"_catalog.json": `{"common": {}, "global": {}, "objects": {"Document.тест": "Тест"}}`,
	}
	for p, text := range files {
		c := filepath.Join(dir, "files", p)
		if p == "_catalog.json" {
			c = filepath.Join(dir, p)
		}
		if err := os.MkdirAll(filepath.Dir(c), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(c, []byte(text), 0o644); err != nil {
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

// Правка – в сравнении реквизита в ОбработкаЗаполнения; место создаёт объект и заполняет его Заполнить(Данные).
// Вход перебора «при Срочно = Истина» доходит до правки, только если данные стоят до заполнения.
func TestExtWitnessPrefill(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const path = "src/cf/Documents/Тест/Ext/ObjectModule.bsl"
	mod := func(c string) string {
		return "Процедура ОбработкаЗаполнения(ДанныеЗаполнения)\n\tЕсли " + c + " Тогда\n" +
			"\t\tСообщить(\"Срочно\");\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	files := py.NewDict[string, []byte]()
	files.Set(path, []byte(mod("Не Срочно")))
	b, a, diffs, _, err := Sides(extPrefillRepo(t, mod("Срочно")), "", files, "черновик")
	if err != nil {
		t.Fatal(err)
	}
	edited, err := Edited(b, a, diffs)
	if err != nil {
		t.Fatal(err)
	}
	types := py.NewDict[impT, []string]()
	types.Set(impT{"Document", "Тест"}, []string{"правка"})
	_, inps := newImpIx(b, a, edited, NewSearcher()).witnesses(types)
	var in canon.Obj
	for _, x := range inps {
		if truthy(get(x.in, "prefill")) && strings.Contains(x.label, "Срочно = True") {
			in = x.in
		}
	}
	if in == nil {
		t.Fatalf("нет входа «при Срочно = Истина» с данными до Заполнить(): %+v", inps)
	}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"code", canon.O("op", "write", "load", false, "props", canon.Obj{}, "calls", []any{}, "fill", "data",
			"rest", "unknown"))
	run := func(in canon.Obj) string {
		s := impWith(spec, in, "Документ.Тест")
		ra, err := Scenario(b, s)
		if err != nil {
			t.Fatal(err)
		}
		rb, err := Scenario(a, s)
		if err != nil {
			t.Fatal(err)
		}
		d, err := Compare(ra, rb, []string{path})
		if err != nil {
			t.Fatal(err)
		}
		return string(canon.Encode(mustGet(d, "changes")))
	}
	if got := run(in); !strings.Contains(got, `"Срочно"],"a":"да","b":"нет"`) {
		t.Errorf("при Срочно = Истина до Заполнить() нет сообщения правки\n%s", got)
	}
	// данные после заполнения, как у порта, – до правки Срочно = Ложь
	late := slices.DeleteFunc(slices.Clone(in), func(kv canon.KV) bool { return kv.K == "prefill" })
	if got := run(late); strings.Contains(got, `"Срочно"],"a":"да"`) {
		t.Errorf("без данных до Заполнить() – сообщение правки\n%s", got)
	}
	// сценарий без Заполнить() – как был
	nofill := with(spec, "code", canon.O("op", "write", "load", false, "props", canon.Obj{}, "calls", []any{}))
	if c := get(impWith(nofill, in, "Документ.Тест"), "code"); truthy(get(c, "prefill")) {
		t.Errorf("prefill без Заполнить(): %s", canon.Encode(c))
	}
}
