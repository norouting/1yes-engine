// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): строки, которые код добавил в табличную часть нового объекта, – известны.
package flows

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

// extNewRowsRepo – справочник без форм с табличной частью Секции (module – модуль объекта).
func extNewRowsRepo(t *testing.T, module string) *source.Repo {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"src/cf/Catalogs/Тест.xml": `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
			`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Catalog uuid="00000000-0000-0000-0000-000000000001">` +
			`<Properties><Name>Тест</Name></Properties><ChildObjects><TabularSection uuid="2"><Properties>` +
			`<Name>Секции</Name></Properties><ChildObjects>` +
			`<Attribute uuid="3"><Properties><Name>Имя</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties>` +
			`</Attribute><Attribute uuid="4"><Properties><Name>Свернута</Name><Type><v8:Type>xs:boolean</v8:Type>` +
			`</Type></Properties></Attribute></ChildObjects></TabularSection></ChildObjects></Catalog></MetaDataObject>`,
		"src/cf/Catalogs/Тест/Ext/ObjectModule.bsl": module,
		"_catalog.json": `{"common": {}, "global": {}, "objects": {"Catalog.тест": "Тест"}}`,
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

func TestExtNewRows(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	// ОбработкаЗаполнения нового элемента добавляет строку: правка меняет значение поля строки
	mod := func(v string) string {
		return "Процедура ОбработкаЗаполнения(ДанныеЗаполнения, ТекстЗаполнения, СтандартнаяОбработка)\n" +
			"\tСекция = Секции.Добавить();\n\tСекция.Имя = \"Основная\";\n\tСекция.Свернута = " + v + ";\n" +
			"КонецПроцедуры\n"
	}
	spec := canon.O("base", "Справочник.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"code", canon.O("op", "write", "fill", true))
	run := func(a, b string) string {
		ra, err := Scenario(extNewRowsRepo(t, a), spec)
		if err != nil {
			t.Fatal(err)
		}
		rb, err := Scenario(extNewRowsRepo(t, b), spec)
		if err != nil {
			t.Fatal(err)
		}
		d, err := Compare(ra, rb, []string{"src/cf/Catalogs/Тест/Ext/ObjectModule.bsl"})
		if err != nil {
			t.Fatal(err)
		}
		return string(canon.Encode(mustGet(d, "changes")))
	}
	base.Ext = true
	if got := run(mod("Ложь"), mod("Истина")); !strings.Contains(got, `"Секции","=","Свернута"],"a":"Ложь","b":"Истина"`) {
		t.Errorf("нет поля новой строки\n%s", got)
	}
	base.Ext = false
	if got := run(mod("Ложь"), mod("Истина")); strings.Contains(got, "Свернута") {
		t.Errorf("без Ext – как у порта\n%s", got)
	}
}
