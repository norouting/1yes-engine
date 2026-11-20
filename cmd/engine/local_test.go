// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/fonts"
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
		"check r --profile p": false,
		"form r Справочник.Т --out o --branch b": true,
		"scenario r Справочник.Т --out o":        false,
		"explain r Справочник.Т --field Вид":     true,
		"explain r Справочник.Т":                 false,
		"report r Справочник.Т --field Вид":      false,
		"scenario r Справочник.Т --profile p":    true,
	} {
		if _, msg := localParse(strings.Fields(argv)); (msg == "") != ok {
			t.Errorf("%q: %q", argv, msg)
		}
	}
}

// localFormFixture – справочник Т с формой Ф: поле «Вид» ставит модуль формы при создании; ветка deco – надпись на форме.
func localFormFixture(t *testing.T) (string, string) {
	t.Helper()
	work, state := localFixture(t)
	const form = `<Form xmlns="http://v8.1c.ru/8.3/xcf/logform"><ChildItems>` +
		`<InputField name="Вид" id="1"><DataPath>Объект.Вид</DataPath><ChoiceList>` +
		`<xr:Item xmlns:xr="http://v8.1c.ru/8.3/xcf/readable" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" ` +
		`xmlns:v8="http://v8.1c.ru/8.1/data/core"><xr:Presentation/><xr:CheckState>0</xr:CheckState>` +
		`<xr:Value xsi:type="FormChoiceListDesTimeValue"><Presentation><v8:item><v8:lang>ru</v8:lang>` +
		`<v8:content>Оптовый</v8:content></v8:item></Presentation><Value xsi:type="xs:string">опт</Value></xr:Value>` +
		`</xr:Item><xr:Item xmlns:xr="http://v8.1c.ru/8.3/xcf/readable" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
		`<xr:Presentation/><xr:CheckState>0</xr:CheckState><xr:Value xsi:type="FormChoiceListDesTimeValue"><Presentation/>` +
		`<Value xsi:type="xr:DesignTimeRef">Enum.Нет.EnumValue.Розница</Value></xr:Value></xr:Item></ChoiceList>` +
		`</InputField>%s</ChildItems>` +
		`<Attributes><Attribute name="Объект" id="2"><Type><v8:Type xmlns:v8="http://v8.1c.ru/8.1/data/core">` +
		`cfg:CatalogObject.Т</v8:Type></Type><MainAttribute>true</MainAttribute></Attribute></Attributes></Form>`
	cfgGit(t, work, "switch", "-q", "main")
	cfgWrite(t, work, map[string]string{
		"Catalogs/Т/Forms/Ф.xml": `<?xml version="1.0" encoding="UTF-8"?><MetaDataObject ` +
			`xmlns="http://v8.1c.ru/8.3/MDClasses"><Form uuid="00000000-0000-0000-0000-000000000002"><Properties>` +
			`<Name>Ф</Name><FormType>Managed</FormType></Properties></Form></MetaDataObject>`,
		"Catalogs/Т/Forms/Ф/Ext/Form.xml": strings.Replace(form, "%s", "", 1),
		"Catalogs/Т/Forms/Ф/Ext/Form/Module.bsl": "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tОбъект.Вид = \"из формы\";\nКонецПроцедуры\n",
	})
	cfgGit(t, work, "add", "-A")
	cfgGit(t, work, "commit", "-q", "-m", "форма")
	cfgGit(t, work, "switch", "-q", "-c", "deco")
	cfgWrite(t, work, map[string]string{"Catalogs/Т/Forms/Ф/Ext/Form.xml": strings.Replace(form, "%s",
		`<LabelDecoration name="Надпись" id="3"><Title><v8:item xmlns:v8="http://v8.1c.ru/8.1/data/core">`+
			`<v8:lang>ru</v8:lang><v8:content>Подсказка</v8:content></v8:item></Title></LabelDecoration>`, 1)})
	cfgGit(t, work, "commit", "-q", "-am", "надпись")
	return work, state
}

// Форма на main и на ветке: картинка и холст – в --out, правка ветки – в тексте; объяснение поля – из кода формы.
func TestLocalForm(t *testing.T) {
	work, state := localFormFixture(t)
	out := t.TempDir()
	text, _, err := localRun(state, localOpts{cmd: "form", repo: work, object: "Справочник.Т.Ф", out: out})
	if err != nil || !strings.Contains(text, "# Форма Справочник.Т.Ф") || !strings.Contains(text, "Вид") ||
		strings.Contains(text, "## Правка") {
		t.Fatalf("main: %v\n%s", err, text)
	}
	for _, f := range []string{"Справочник.Т.Ф.png", "Справочник.Т.Ф.json"} {
		if st, err := os.Stat(filepath.Join(out, f)); err != nil || st.Size() == 0 {
			t.Errorf("%s: %v", f, err)
		}
	}
	var nodes []struct {
		Type string `json:"type"`
		Data struct {
			Name    string `json:"name"`
			Choices *struct {
				Kind   string   `json:"kind"`
				Values []string `json:"values"`
			} `json:"choices"`
		} `json:"data"`
	}
	raw, _ := os.ReadFile(filepath.Join(out, "Справочник.Т.Ф.json"))
	if err := json.Unmarshal(raw, &nodes); err != nil {
		t.Fatalf("холст: %v", err)
	}
	named := false
	for _, n := range nodes {
		named = named || (n.Type == "input" && n.Data.Name == "Вид" && n.Data.Choices != nil &&
			n.Data.Choices.Kind == "list" && strings.Join(n.Data.Choices.Values, ",") == "Оптовый,Розница")
	}
	if !named {
		t.Errorf("у поля на холсте нет имени «Вид» и списка выбора: %.600s", raw)
	}
	text, _, err = localRun(state, localOpts{cmd: "form", repo: work, object: "Справочник.Т.Ф", branch: "deco", out: out})
	if err != nil || !strings.Contains(text, "## Правка deco на форме") || !strings.Contains(text, "добавлено (1): Надпись") {
		t.Fatalf("ветка: %v\n%s", err, text)
	}
	if canvas, _ := os.ReadFile(filepath.Join(out, "Справочник.Т.Ф@deco.json")); !strings.Contains(string(canvas), "Подсказка") {
		t.Errorf("холст ветки без надписи: %.300s", canvas)
	}
	text, _, err = localRun(state, localOpts{cmd: "explain", repo: work, object: "Справочник.Т.Ф", field: "Вид",
		args: `{"write": true}`})
	if err != nil || !strings.Contains(text, "# Откуда значения: Справочник.Т.Ф") || !strings.Contains(text, "из кода") {
		t.Fatalf("объяснение: %v\n%s", err, text)
	}
	text, _, err = localRun(state, localOpts{cmd: "explain", repo: work, object: "Справочник.Т.Ф", branch: "deco",
		field: "Надпись"})
	if err != nil || !strings.Contains(text, "Шагов кода для «Надпись» в этом сценарии нет") {
		t.Fatalf("декорация без кода – не пустой ответ: %v\n%s", err, text)
	}
}

// Без шрифтов Arial картинку формы не нарисовать: отказ говорит, где их указать, а не ошибку порта.
func TestLocalFormNoFonts(t *testing.T) {
	work, state := localFormFixture(t)
	saved := fonts.Dir
	fonts.Dir = t.TempDir()
	defer func() { fonts.Dir = saved }()
	if fonts.Get(12, "Arial", true) != nil {
		t.Skip("Arial Bold есть в шрифтах системы")
	}
	_, _, err := localRun(state, localOpts{cmd: "form", repo: work, object: "Справочник.Т.Ф", out: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "ENGINE_FONT_DIR") {
		t.Fatalf("без шрифтов: %v", err)
	}
}

// Профиль базы из файла: опечатка в поле – отказ, константы и опции – в прогон.
func TestLocalProfile(t *testing.T) {
	work, state := localFixture(t)
	dir := t.TempDir()
	bad, good := filepath.Join(dir, "bad.json"), filepath.Join(dir, "good.json")
	if err := os.WriteFile(bad, []byte(`{"fo": {}, "consts": {}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(good, []byte(`{"fo": {"Опция": true}, "const": {"Конст": 1}, "infobase": "проба"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := localRun(state, localOpts{cmd: "scenario", repo: work, object: "Справочник.Т", profile: bad}); err == nil ||
		!strings.Contains(err.Error(), "consts") {
		t.Errorf("опечатка: %v", err)
	}
	text, _, err := localRun(state, localOpts{cmd: "scenario", repo: work, object: "Справочник.Т", profile: good,
		args: `{"write": true}`})
	if err != nil || !strings.Contains(text, "из кода") {
		t.Fatalf("профиль: %v\n%s", err, text)
	}
}
