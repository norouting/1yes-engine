// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): объект без форм – сценарий кода вместо «нет основной формы».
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

func TestExtNoForm(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	dir := t.TempDir()
	files := map[string]string{
		"src/cf/Catalogs/Тест.xml": `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xs="http://www.w3.org/2001/XMLSchema">
  <Catalog uuid="00000000-0000-0000-0000-000000000001">
    <Properties><Name>Тест</Name></Properties>
    <ChildObjects>
      <Attribute uuid="1"><Properties><Name>Вид</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>
    </ChildObjects>
  </Catalog>
</MetaDataObject>`,
		"src/cf/Catalogs/Тест/Ext/ObjectModule.bsl": "Процедура ПередЗаписью(Отказ)\n\tВид = \"из кода\";\nКонецПроцедуры\n",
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
	spec := canon.O("base", "Справочник.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	base.Ext = false
	if _, err := Scenario(repo, spec); err == nil || !strings.Contains(err.Error(), "нет основной формы") {
		t.Fatalf("без Ext – как у порта: %v", err)
	}
	base.Ext = true
	run, err := Scenario(repo, spec)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(canon.Encode(run.Result)); !strings.Contains(got, "из кода") {
		t.Errorf("ПередЗаписью не исполнено\n%.1500s", got)
	}
	// только форма списка: элемент открывает автоматическая форма – тоже сценарий кода
	x := filepath.Join(dir, "files", "src/cf/Catalogs/Тест.xml")
	b, err := os.ReadFile(x)
	if err != nil {
		t.Fatal(err)
	}
	listed := strings.Replace(string(b), "</ChildObjects>", "  <Form>ФормаСписка</Form>\n    </ChildObjects>", 1)
	if err := os.WriteFile(x, []byte(listed), 0o644); err != nil {
		t.Fatal(err)
	}
	repo = source.Open("test-repo", "abd", "src/cf", dir)
	repo.Absent = func(string) bool { return true }
	repo.Call = func(string, string, any, time.Duration, int) (int, []byte, error) {
		return 200, canon.Encode(canon.O("matches", []any{}, "total", 0, "commit_sha", "abd")), nil
	}
	if run, err = Scenario(repo, spec); err != nil {
		t.Fatalf("только форма списка: %v", err)
	}
	if got := string(canon.Encode(run.Result)); !strings.Contains(got, "из кода") {
		t.Errorf("только форма списка: ПередЗаписью не исполнено\n%.1500s", got)
	}
}

// Код зовёт метод объекта, который разбор не берёт (черновик агента): как у Python – ошибка сценария «код формы не
// исполнен: BslError: ...», а не падение всей проверки (паника *bsl.Error мимо except в formcode.run).
func TestExtCodeCallUnparsed(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	dir := t.TempDir()
	files := map[string]string{
		"src/cf/Catalogs/Тест.xml": `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses">
  <Catalog uuid="00000000-0000-0000-0000-000000000001"><Properties><Name>Тест</Name></Properties><ChildObjects/></Catalog>
</MetaDataObject>`,
		"src/cf/Catalogs/Тест/Ext/ObjectModule.bsl": "Процедура Проба() Экспорт\n\tПерем А Экспорт;\nКонецПроцедуры\n",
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
	repo.Call = func(string, string, any, time.Duration, int) (int, []byte, error) {
		return 200, canon.Encode(canon.O("matches", []any{}, "total", 0, "commit_sha", "abc")), nil
	}
	spec := canon.O("base", "Справочник.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"code", canon.O("op", "call", "calls", []any{"Проба"}))
	if _, err := Scenario(repo, spec); err == nil ||
		err.Error() != "RuntimeError: код формы не исполнен: BslError: строка 2: ожидается «;», а не 'Экспорт'" {
		t.Errorf("ошибка сценария: %v", err)
	}
}
