// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/source"
)

// Обработчики Form.xml черновика без процедуры: новые – в разделе (событие элемента, команда, событие расширения с
// callType), были до правки – нет; процедура в другом регистре и «Асинх» – есть.
func TestDraftHandlers(t *testing.T) {
	const xml = "src/cf/Catalogs/Т/Forms/Ф/Ext/Form.xml"
	const mod = "src/cf/Catalogs/Т/Forms/Ф/Ext/Form/Module.bsl"
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
		files["_extensions_ordered.json"] = `[]`
		files["_catalog.json"] = `{"common": {}, "global": {}, "objects": {"Catalog.т": "Т"}}`
		for rel, text := range files {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		r := source.Open("test-repo", "abc", "src/cf", dir)
		r.Absent = func(string) bool { return true }
		return r
	}
	const old = `<Form><Events><Event name="OnOpen">ПриОткрытии</Event><Event name="OnClose">СтароеНет</Event></Events>`
	const code = "&НаКлиенте\nПроцедура ПриОткрытии(Отказ)\nКонецПроцедуры\n"
	before := open(map[string]string{"files/" + xml: old + "</Form>", "files/" + mod: code})
	drafts := map[string]string{
		xml: old + `<ChildItems><InputField name="Поле"><Events><Event name="OnChange">ПолеПриИзменении</Event>` +
			`<Event name="StartChoice">ЕстьНачалоВыбора</Event><Event name="Clearing" callType="After">` +
			"\n\t\tРасш_Очистка\n\t</Event></Events></InputField></ChildItems><Commands><Command name=\"К\">" +
			"<Action>КомандаНет</Action></Command><Command name=\"К2\"><Action>АсинхКоманда</Action></Command></Commands>" +
			"</Form>",
		mod: code + "\n&НаКлиенте\nПроцедура естьначаловыбора(Элемент, ДанныеВыбора, СтандартнаяОбработка)\n" +
			"КонецПроцедуры\n\n&НаКлиенте\nАсинх Процедура АсинхКоманда(Команда)\nКонецПроцедуры\n",
	}
	files := map[string]string{}
	for p, x := range drafts {
		files["files/"+p] = x
	}
	got, err := draftHandlers(before, open(files), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{xml + ": Отсутствует обработчик (ПолеПриИзменении)", xml + ": Отсутствует обработчик (Расш_Очистка)",
		xml + ": Отсутствует обработчик (КомандаНет)"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if s := withHandlers("# Заголовок\n\n## Что правка меняет – 0\n", got); !strings.Contains(s,
		"# Заголовок\n\n## Обработчики без процедуры – 3\n") {
		t.Fatalf("отчёт:\n%s", s)
	}
}

// Обработчики HTTP-сервиса и веб-сервиса без процедуры в модуле сервиса (проба 114): правка XML добавила метод с
// обработчиком, которого нет, правка модуля веб-сервиса убрала процедуру операции; был до правки, другой регистр,
// процедура вместо функции – нет.
func TestDraftSvcHandlers(t *testing.T) {
	const (
		hx = "src/cf/HTTPServices/Апи.xml"
		hm = "src/cf/HTTPServices/Апи/Ext/Module.bsl"
		wx = "src/cf/WebServices/Обмен.xml"
		wm = "src/cf/WebServices/Обмен/Ext/Module.bsl"
	)
	open := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
		all := map[string]string{"_extensions_ordered.json": `[]`,
			"_catalog.json": `{"common": {}, "global": {}, "objects": {}}`}
		for rel, text := range files {
			all["files/"+rel] = text
		}
		for rel, text := range all {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		r := source.Open("test-repo", "abc", "src/cf", dir)
		r.Absent = func(string) bool { return true }
		return r
	}
	http := func(hs ...string) string {
		x := "<MetaDataObject><HTTPService><ChildObjects><URLTemplate><ChildObjects>"
		for _, h := range hs {
			x += "<Method><Properties><Handler>" + h + "</Handler></Properties></Method>"
		}
		return x + "</ChildObjects></URLTemplate></ChildObjects></HTTPService></MetaDataObject>"
	}
	ws := "<MetaDataObject><WebService><ChildObjects><Operation><Properties><ProcedureName>Получить</ProcedureName>" +
		"</Properties></Operation><Operation><Properties><ProcedureName>Отправить</ProcedureName></Properties>" +
		"</Operation></ChildObjects></WebService></MetaDataObject>"
	wcode := "Функция Получить()\n\tВозврат 1;\nКонецФункции\nФункция Отправить()\n\tВозврат 1;\nКонецФункции\n"
	was := map[string]string{hx: http("СтароеНет", "МетодGET"), hm: "Процедура методget(Запрос)\nКонецПроцедуры\n",
		wx: ws, wm: wcode}
	now := map[string]string{}
	for k, v := range was {
		now[k] = v
	}
	drafts := map[string]string{hx: http("СтароеНет", "МетодGET", "МетодPOST"),
		wm: strings.Replace(wcode, "Функция Отправить()\n\tВозврат 1;\nКонецФункции\n", "", 1)}
	for k, v := range drafts {
		now[k] = v
	}
	got, err := draftHandlers(open(was), open(now), drafts)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{hx + ": Отсутствует обработчик (МетодPOST)", wx + ": Отсутствует обработчик (Отправить)"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("раздел:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestExtSvcHandlerScan – кеши корпусов ENGINE_SVC_SCAN (через запятую; только на сервере): HTTP-сервисы и
// веб-сервисы состава конфигурации и расширений – «НАЙДЕНО путь: обработчик» svcMissing.
func TestExtSvcHandlerScan(t *testing.T) {
	roots := os.Getenv("ENGINE_SVC_SCAN")
	if roots == "" {
		t.Skip("ENGINE_SVC_SCAN не задан")
	}
	for _, dir := range strings.Split(roots, ",") {
		r := source.Open("scan", filepath.Base(dir), "src/cf", dir)
		r.Absent = func(string) bool { return true }
		files := filepath.Join(dir, "files", "src")
		bases := []string{filepath.Join(files, "cf")}
		exts, _ := filepath.Glob(filepath.Join(files, "cfe", "*"))
		bases = append(bases, exts...)
		n, found := 0, 0
		for _, b := range bases {
			c, err := os.ReadFile(filepath.Join(b, "Configuration.xml"))
			if err != nil {
				continue
			}
			root := ""
			if b != filepath.Join(files, "cf") {
				root = r.ExtRoot + "/" + filepath.Base(b)
			}
			for _, kind := range [][2]string{{"HTTPService", "HTTPServices"}, {"WebService", "WebServices"}} {
				for _, name := range subTagTexts(string(c), kind[0]) {
					n++
					for _, h := range svcMissing(r, root, kind[1], name) {
						found++
						rel, _ := filepath.Rel(files, filepath.Join(b, kind[1], name+".xml"))
						os.Stdout.WriteString("НАЙДЕНО " + filepath.ToSlash(rel) + ": " + h + "\n")
					}
				}
			}
		}
		os.Stdout.WriteString("КОРПУС " + filepath.Base(filepath.Dir(dir)) + ": сервисов " + strconv.Itoa(n) +
			", найдено " + strconv.Itoa(found) + "\n")
	}
}
