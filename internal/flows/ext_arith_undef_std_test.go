// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): свойство объекта у платформы (стандартный реквизит задачи) – не «забыли
// присвоить».
package flows

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
)

// extTaskRepo – задача без форм с реквизитом Сумма (module – модуль объекта).
func extTaskRepo(t *testing.T, module string) *source.Repo {
	t.Helper()
	const ns = `xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xr="http://v8.1c.ru/8.3/xcf/readable" xmlns:xs="http://www.w3.org/2001/XMLSchema" ` +
		`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`
	dir := t.TempDir()
	files := map[string]string{
		"src/cf/Tasks/Тест.xml": `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject ` + ns + `><Task uuid="00000000-0000-0000-0000-000000000001"><Properties><Name>Тест</Name>` +
			`<DescriptionLength>150</DescriptionLength></Properties><ChildObjects>` +
			`<Attribute uuid="2"><Properties><Name>Сумма</Name><Type><v8:Type>xs:decimal</v8:Type></Type></Properties>` +
			`</Attribute></ChildObjects></Task></MetaDataObject>`,
		"src/cf/Tasks/Тест/Ext/ObjectModule.bsl": module,
		"_catalog.json": `{"common": {}, "global": {}, "objects": {"Task.тест": "Тест"}}`,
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

func TestExtArithUndefStd(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// ПередЗаписью задачи БСП: «Выполнена» читают в условии, а ниже ей присваивают – это реквизит задачи
	mod := func(v string) string {
		return "Процедура ПередЗаписью(Отказ)\n\tЕсли Выполнена Тогда\n\t\tВозврат;\n\tКонецЕсли;\n" +
			"\tСумма = " + v + ";\n\tЕсли ДополнительныеСвойства.Свойство(\"ТолькоПроверка\") Тогда\n" +
			"\t\tВыполнена = Ложь;\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	spec := canon.O("base", "Задача.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ra, err := Scenario(extTaskRepo(t, mod("1")), spec)
	if err != nil {
		t.Fatal(err)
	}
	rb, err := Scenario(extTaskRepo(t, mod("2")), spec)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Compare(ra, rb, []string{"src/cf/Tasks/Тест/Ext/ObjectModule.bsl"})
	if err != nil {
		t.Fatal(err)
	}
	got := string(canon.Encode(mustGet(d, "changes")))
	if strings.Contains(got, rt.ExtNotBool) || !strings.Contains(got, "Сумма") {
		t.Errorf("запись задачи оборвана на стандартном реквизите\n%s", got)
	}
}
