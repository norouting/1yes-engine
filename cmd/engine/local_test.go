// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
)

// localFixture – репо выгрузки с Configuration.xml в корне (как у конфигуратора): main – как есть, ветка fix – вызов
// общего модуля с лишним аргументом.
func localFixture(t *testing.T) (string, string) {
	t.Helper()
	tmp := t.TempDir()
	cache := source.CacheDir
	source.CacheDir = filepath.Join(tmp, "src")
	t.Cleanup(func() { source.CacheDir = cache })
	saved := base.Ext
	base.Ext = true
	t.Cleanup(func() { base.Ext = saved })
	work := filepath.Join(tmp, "work")
	cfgGit(t, tmp, "init", "-q", "-b", "main", work)
	cfgWrite(t, work, map[string]string{
		"Configuration.xml": `<?xml version="1.0" encoding="UTF-8"?><MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses">` +
			`<Configuration><Properties><Name>Проба</Name></Properties><ChildObjects><Catalog>Т</Catalog>` +
			`<CommonModule>М</CommonModule></ChildObjects></Configuration></MetaDataObject>`,
		"Catalogs/Т.xml": `<?xml version="1.0" encoding="UTF-8"?><MetaDataObject ` +
			`xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
			`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Catalog uuid="00000000-0000-0000-0000-000000000001">` +
			`<Properties><Name>Т</Name></Properties><ChildObjects><Attribute uuid="1"><Properties><Name>Вид</Name>` +
			`<Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute></ChildObjects></Catalog></MetaDataObject>`,
		"Catalogs/Т/Ext/ObjectModule.bsl": "Процедура ПередЗаписью(Отказ)\n\tВид = \"из кода\";\nКонецПроцедуры\n",
		"CommonModules/М.xml":             "<Properties><Server>true</Server></Properties>",
		"CommonModules/М/Ext/Module.bsl":  "Процедура П(А) Экспорт\nКонецПроцедуры\n",
	})
	cfgGit(t, work, "add", "-A")
	cfgGit(t, work, "commit", "-q", "-m", "выгрузка")
	cfgGit(t, work, "switch", "-q", "-c", "fix")
	cfgWrite(t, work, map[string]string{
		"CommonModules/М/Ext/Module.bsl": "Процедура П(А) Экспорт\nКонецПроцедуры\n\nПроцедура Г() Экспорт\n\tП(1, 2);\nКонецПроцедуры\n",
	})
	cfgGit(t, work, "commit", "-q", "-am", "правка")
	return work, filepath.Join(tmp, "state")
}

// Проверка ветки по своему репо: выгрузка в корне – пути и коммиты в ответе – репо пользователя; его репо не меняется.
func TestLocalCheck(t *testing.T) {
	work, state := localFixture(t)
	head := cfgGit(t, work, "rev-parse", "HEAD")
	text, errs, err := localRun(state, localOpts{cmd: "check", repo: work})
	if err != nil {
		t.Fatal(err)
	}
	if errs != 1 || !strings.Contains(text, "## Что 1С не скомпилирует – 1") ||
		!strings.Contains(text, "CommonModules/М/Ext/Module.bsl:5 Г: ") || strings.Contains(text, "src/cf/") ||
		!strings.Contains(text, head[:12]) {
		t.Fatalf("%d\n%s", errs, text)
	}
	if refs := cfgGit(t, work, "for-each-ref", "--format=%(refname)"); refs != "refs/heads/fix\nrefs/heads/main" {
		t.Errorf("репо пользователя изменилось: %q", refs)
	}
	// повторный запуск – тот же вид, тот же ответ
	again, _, err := localRun(state, localOpts{cmd: "check", repo: work})
	if err != nil || again != text {
		t.Fatalf("повтор: %v\n%s", err, again)
	}
	for o, want := range map[localOpts]string{
		{cmd: "check", repo: work, branch: "main"}:         "это main",
		{cmd: "check", repo: work, branch: "нет"}:          "нет ветки «нет»",
		{cmd: "check", repo: work, main: "trunk"}:          "нет ветки trunk",
		{cmd: "check", repo: work, src: "cf"}:              "нет выгрузки конфигурации",
		{cmd: "check", repo: filepath.Dir(state) + "/нет"}: "не git-репо",
	} {
		if _, _, err := localRun(state, o); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v", o, err)
		}
	}
	// свежий клон: основная ветка – только origin/main
	clone := filepath.Join(t.TempDir(), "clone")
	cfgGit(t, filepath.Dir(clone), "clone", "-q", work, clone)
	if _, errs, err := localRun(state, localOpts{cmd: "check", repo: clone}); err != nil || errs != 1 {
		t.Fatalf("клон: %d %v", errs, err)
	}
}

// Сценарий – на main, отчёт – по ветке; аргументы сценария – JSON.
func TestLocalScenarioReport(t *testing.T) {
	work, state := localFixture(t)
	text, _, err := localRun(state, localOpts{cmd: "scenario", repo: work, object: "Справочник.Т", args: `{"write": true}`})
	if err != nil || !strings.Contains(text, "# Сценарий: Справочник.Т") || !strings.Contains(text, "из кода") {
		t.Fatalf("сценарий: %v\n%s", err, text)
	}
	if _, _, err := localRun(state, localOpts{cmd: "scenario", repo: work, object: "Справочник.Нет"}); err == nil ||
		!strings.Contains(err.Error(), "нет объекта Справочник.Нет") {
		t.Errorf("нет объекта: %v", err)
	}
	text, _, err = localRun(state, localOpts{cmd: "report", repo: work, object: "Справочник.Т", branch: "fix",
		args: `{"write": true}`})
	if err != nil || text == "" || strings.Contains(text, "src/cf/") {
		t.Fatalf("отчёт: %v\n%s", err, text)
	}
	if left, _ := os.ReadDir(filepath.Join(state, "reports")); len(left) != 0 {
		t.Errorf("отчёты остались: %v", left)
	}
}

func TestLocalParse(t *testing.T) {
	for argv, ok := range map[string]bool{
		"check r":                                    true,
		"check r --branch b --main m":                true,
		"check r --args {}":                          false,
		"scenario r Справочник.Т":                    true,
		"scenario r Справочник.Т --branch b":         false,
		"report r Справочник.Т --branch b --args {}": true,
		"report r":            false,
		"report r --branch b": false,
		"check":               false,
		"x r":                 false,
		"check r лишнее":      false,
	} {
		if _, msg := localParse(strings.Fields(argv)); (msg == "") != ok {
			t.Errorf("%q: %q", argv, msg)
		}
	}
}
