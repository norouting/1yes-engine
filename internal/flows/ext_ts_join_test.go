// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): табличная часть после ветки по неизвестному условию, где добавили строку.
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

// extTsJoinRepo – документ Тест с табличной частью Участники (Пользователь, Ответственный) и формой с командой
// Заполнить; module – модуль формы.
func extTsJoinRepo(t *testing.T, module string) *source.Repo {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"src/cf/Documents/Тест.xml": `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
			`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Document uuid="00000000-0000-0000-0000-000000000001">` +
			`<Properties><Name>Тест</Name><DefaultObjectForm>Document.Тест.Form.ФормаДокумента</DefaultObjectForm>` +
			`</Properties><ChildObjects><Attribute uuid="1"><Properties><Name>Вид</Name><Type><v8:Type>xs:string` +
			`</v8:Type></Type></Properties></Attribute><TabularSection uuid="2"><Properties><Name>Участники</Name>` +
			`</Properties><ChildObjects><Attribute uuid="3"><Properties><Name>Пользователь</Name><Type><v8:Type>` +
			`xs:string</v8:Type></Type></Properties></Attribute><Attribute uuid="4"><Properties><Name>Ответственный` +
			`</Name><Type><v8:Type>xs:boolean</v8:Type></Type></Properties></Attribute></ChildObjects>` +
			`</TabularSection><Form>ФормаДокумента</Form></ChildObjects></Document></MetaDataObject>`,
		"src/cf/Documents/Тест/Forms/ФормаДокумента/Ext/Form.xml": `<?xml version="1.0" encoding="UTF-8"?>
<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
			`xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config"><ChildItems><InputField name="Вид" ` +
			`id="1"><DataPath>Объект.Вид</DataPath></InputField></ChildItems><Attributes><Attribute name="Объект" ` +
			`id="1"><Type><v8:Type>cfg:DocumentObject.Тест</v8:Type></Type><MainAttribute>true</MainAttribute>` +
			`</Attribute></Attributes><Commands><Command name="Заполнить" id="1"><Action>Заполнить</Action>` +
			`</Command></Commands></Form>`,
		extFormWitPath:  module,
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

// Команда добавляет строку участника под неизвестным условием, затем – строку ответственного; правка убирает
// «Ответственный = Истина» второй строки. У порта после первой ветки «Объект.Участники» – неизвестно, и поле второй
// строки – без следа; под base.Ext – изменение поля строк наверняка, у записанного и у нового объекта.
func TestExtTsJoin(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	mod := func(set string) string {
		return "&НаКлиенте\nПроцедура Заполнить(Команда)\n\tЗаполнитьНаСервере();\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура ЗаполнитьНаСервере()\n" +
			"\tЕсли ЗначениеЗаполнено(ПараметрыСеанса.ТекущийПользователь) Тогда\n" +
			"\t\tУчастник = Объект.Участники.Добавить();\n\t\tУчастник.Пользователь = \"у\";\n\tКонецЕсли;\n" +
			"\tСтрока = Объект.Участники.Добавить();\n\tСтрока.Пользователь = \"о\";\n" + set + "КонецПроцедуры\n"
	}
	before := extTsJoinRepo(t, mod("\tСтрока.Ответственный = Истина;\n"))
	after := extTsJoinRepo(t, mod(""))
	diffs := []canon.Obj{canon.O("old_path", extFormWitPath, "new_path", extFormWitPath)}
	for _, ext := range []bool{false, true} {
		base.Ext = ext
		for _, existing := range []bool{false, true} {
			spec := canon.O("base", "Документ.Тест", "form", nil, "existing", existing, "data", canon.Obj{},
				"change", []any{}, "write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow",
				false, "press", []any{"Заполнить"})
			_, d, err := Check(before, after, diffs, spec, "проба", CheckOpts{})
			if err != nil {
				t.Fatal(err)
			}
			var rows []string
			for _, x := range list(get(d, "changes")) {
				if pstr(get(x, "kind")) == "строки" && strings.Contains(pstr(get(x, "key")), "Ответственный") {
					rows = append(rows, pstr(get(x, "a"))+" → "+pstr(get(x, "b")))
				}
			}
			if ext != (len(rows) == 1 && rows[0] == "Истина → нет") || !ext && len(rows) > 0 {
				t.Errorf("Ext=%v записанный=%v: поле строк %v\n%s", ext, existing, rows, canon.Encode(d))
			}
		}
	}
}
