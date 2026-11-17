// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): форма задачи в бизнес-процессе – объект основного реквизита.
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

// extTaskFormRepo – бизнес-процесс Процесс с формой ФормаЗадачи, основной реквизит которой – задача Задача (реквизит
// Сумма, module – модуль объекта задачи).
func extTaskFormRepo(t *testing.T, module string) *source.Repo {
	t.Helper()
	const ns = `xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xr="http://v8.1c.ru/8.3/xcf/readable" xmlns:xs="http://www.w3.org/2001/XMLSchema" ` +
		`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`
	dir := t.TempDir()
	files := map[string]string{
		"src/cf/Tasks/Задача.xml": `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject ` + ns + `><Task uuid="00000000-0000-0000-0000-000000000001"><Properties><Name>Задача</Name>` +
			`<DescriptionLength>150</DescriptionLength></Properties><ChildObjects>` +
			`<Attribute uuid="2"><Properties><Name>Сумма</Name><Type><v8:Type>xs:decimal</v8:Type></Type></Properties>` +
			`</Attribute></ChildObjects></Task></MetaDataObject>`,
		"src/cf/Tasks/Задача/Ext/ObjectModule.bsl": module,
		"src/cf/BusinessProcesses/Процесс.xml": `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject ` + ns + `><BusinessProcess uuid="00000000-0000-0000-0000-000000000003"><Properties>` +
			`<Name>Процесс</Name><Task>Task.Задача</Task></Properties><ChildObjects><Form>ФормаЗадачи</Form>` +
			`</ChildObjects></BusinessProcess></MetaDataObject>`,
		"src/cf/BusinessProcesses/Процесс/Forms/ФормаЗадачи/Ext/Form.xml": `<?xml version="1.0" encoding="UTF-8"?>
<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
			`xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config"><ChildItems><InputField name="Сумма" ` +
			`id="1"><DataPath>Объект.Сумма</DataPath></InputField></ChildItems><Attributes><Attribute name="Объект" ` +
			`id="1"><Type><v8:Type>cfg:TaskObject.Задача</v8:Type></Type><MainAttribute>true</MainAttribute>` +
			`</Attribute></Attributes></Form>`,
		"src/cf/BusinessProcesses/Процесс/Forms/ФормаЗадачи/Ext/Form/Module.bsl": "",
		"_catalog.json": `{"common": {}, "global": {}, "objects": {"Task.задача": "Задача", ` +
			`"BusinessProcess.процесс": "Процесс"}}`,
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

// TestExtFormOwner – запись из формы задачи бизнес-процесса исполняет модуль объекта задачи.
func TestExtFormOwner(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	const om = "src/cf/Tasks/Задача/Ext/ObjectModule.bsl"
	mod := func(v string) string {
		return "Процедура ПередЗаписью(Отказ)\n\tСумма = " + v + ";\nКонецПроцедуры\n"
	}
	spec := canon.O("base", "БизнесПроцесс.Процесс", "form", "ФормаЗадачи", "existing", false, "data", canon.Obj{},
		"change", []any{}, "write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	run := func() string {
		ra, err := Scenario(extTaskFormRepo(t, mod("1")), spec)
		if err != nil {
			t.Fatal(err)
		}
		rb, err := Scenario(extTaskFormRepo(t, mod("2")), spec)
		if err != nil {
			t.Fatal(err)
		}
		d, err := Compare(ra, rb, []string{om})
		if err != nil {
			t.Fatal(err)
		}
		return string(canon.Encode(mustGet(d, "changes")))
	}
	base.Ext = false
	if got := run(); strings.Contains(got, "Сумма") {
		t.Errorf("порт: объект формы – бизнес-процесс, модуль задачи не исполняется\n%s", got)
	}
	base.Ext = true
	if got := run(); !strings.Contains(got, `"Сумма"],"a":"1","b":"2"`) {
		t.Errorf("запись из формы задачи не исполнила модуль задачи\n%s", got)
	}
	if _, _, ok := extFormMainObject(`<Form><Attributes><Attribute name="Объект"><Type><v8:Type>`+
		`cfg:BusinessProcessObject.Процесс</v8:Type></Type><MainAttribute>true</MainAttribute></Attribute>`+
		`</Attributes></Form>`, "BusinessProcess", "Процесс"); ok {
		t.Error("основной реквизит – сам владелец: объект сменён")
	}
}
