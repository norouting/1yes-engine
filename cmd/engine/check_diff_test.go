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

	"github.com/1yes-pro/engine/internal/core/source"
)

// Пути диффа → пути выгрузки графа: EDT, конфигуратор от корня и от папки объектов, расширения; отказы.
func TestDiffTarget(t *testing.T) {
	exts := []string{"Расш"}
	cases := []struct{ in, want, msg string }{
		{"src/Documents/Заказ/ObjectModule.bsl", "src/cf/Documents/Заказ/Ext/ObjectModule.bsl", ""},
		{"Клиент1/src/Documents/Заказ/ManagerModule.bsl", "src/cf/Documents/Заказ/Ext/ManagerModule.bsl", ""},
		{"src/Documents/Заказ/Forms/ФормаДокумента/Module.bsl",
			"src/cf/Documents/Заказ/Forms/ФормаДокумента/Ext/Form/Module.bsl", ""},
		{"src/CommonForms/Выбор/Module.bsl", "src/cf/CommonForms/Выбор/Ext/Form/Module.bsl", ""},
		{"src/CommonModules/Общий/Module.bsl", "src/cf/CommonModules/Общий/Ext/Module.bsl", ""},
		{"src/Documents/Заказ/Commands/Печать/CommandModule.bsl",
			"src/cf/Documents/Заказ/Commands/Печать/Ext/CommandModule.bsl", ""},
		{"src/Configuration/ManagedApplicationModule.bsl", "src/cf/Ext/ManagedApplicationModule.bsl", ""},
		{"src/cf/Documents/Заказ/Ext/ObjectModule.bsl", "src/cf/Documents/Заказ/Ext/ObjectModule.bsl", ""},
		{"Documents/Заказ/Ext/ObjectModule.bsl", "src/cf/Documents/Заказ/Ext/ObjectModule.bsl", ""},
		{"cf/Documents/Заказ.xml", "src/cf/Documents/Заказ.xml", ""},
		{"src/cfe/Расш/Documents/Заказ/Ext/ObjectModule.bsl", "src/cfe/Расш/Documents/Заказ/Ext/ObjectModule.bsl", ""},
		{"Расш/src/Documents/Заказ/ObjectModule.bsl", "src/cfe/Расш/Documents/Заказ/Ext/ObjectModule.bsl", ""},
		{"src/Documents/Заказ/Заказ.mdo", "", "метаданные EDT"},
		{"src/Documents/Заказ/Forms/Ф/Form.form", "", "метаданные EDT"},
		{"README.md", "", "принимаются модули"},
		{"src/Прочее/x.bsl", "", "не понял"},
		{"src/../x.bsl", "", "без «..»"},
	}
	for _, c := range cases {
		got, msg := diffTarget(c.in, exts, "src/cf", "src/cfe")
		if got != c.want || !strings.Contains(msg, c.msg) || (c.msg == "") != (msg == "") {
			t.Errorf("%s: %q %q, ждали %q %q", c.in, got, msg, c.want, c.msg)
		}
	}
}

// git diff: путь в кавычках с восьмеричными кодами, CRLF, «\ No newline», новый файл; наложение со сдвигом, контекст
// – из кода графа, отказ на несовпавшем фрагменте.
func TestParseApplyDiff(t *testing.T) {
	diff := "diff --git \"a/src/Documents/\\320\\227/ObjectModule.bsl\" \"b/src/Documents/\\320\\227/ObjectModule.bsl\"\r\n" +
		"index 1..2 100644\r\n" +
		"--- \"a/src/Documents/\\320\\227/ObjectModule.bsl\"\r\n" +
		"+++ \"b/src/Documents/\\320\\227/ObjectModule.bsl\"\r\n" +
		"@@ -1,3 +1,4 @@\r\n" +
		" \ufeffПроцедура А()\r\n" +
		"-\tБ = 1;\r\n" +
		"+\tБ = 2;\r\n" +
		"+\tВ = 3;\r\n" +
		" КонецПроцедуры\r\n" +
		"@@ -5,2 +6,2 @@ КонецПроцедуры\r\n" +
		" Процедура Г()\r\n" +
		"-КонецПроцедуры\r\n" +
		"\\ No newline at end of file\r\n" +
		"+КонецПроцедуры // Г\r\n" +
		"diff --git a/src/CommonModules/Н/Module.bsl b/src/CommonModules/Н/Module.bsl\n" +
		"new file mode 100644\n" +
		"--- /dev/null\n" +
		"+++ b/src/CommonModules/Н/Module.bsl\n" +
		"@@ -0,0 +1,2 @@\n" +
		"+Процедура Н() Экспорт\n" +
		"+КонецПроцедуры\n"
	fs, err := parseDiff(diff)
	if err != nil {
		t.Fatal(err)
	}
	if len(fs) != 2 || fs[0].path() != "src/Documents/З/ObjectModule.bsl" || len(fs[0].hunks) != 2 ||
		!fs[0].hunks[1].noEOLOld || fs[0].hunks[1].noEOLNew || !fs[1].isNew || fs[1].path() != "src/CommonModules/Н/Module.bsl" {
		t.Fatalf("разбор: %+v %+v", fs[0], fs[1])
	}
	// в графе выше по файлу на строку больше (сдвиг), контекст отличается хвостовым пробелом, в конце нет перевода строки
	graph := "// шапка\nПроцедура А() \n\tБ = 1;\nКонецПроцедуры\n\nПроцедура Г()\nКонецПроцедуры"
	got, err := applyHunks(graph, fs[0].hunks)
	want := "// шапка\nПроцедура А() \n\tБ = 2;\n\tВ = 3;\nКонецПроцедуры\n\nПроцедура Г()\nКонецПроцедуры // Г\n"
	if err != nil || got != want {
		t.Fatalf("наложение: %q %v\nждали %q", got, err, want)
	}
	if got, err := applyHunks("", fs[1].hunks); err != nil || got != "Процедура Н() Экспорт\nКонецПроцедуры\n" {
		t.Fatalf("новый файл: %q %v", got, err)
	}
	if _, err := applyHunks("Процедура А()\n\tБ = 5;\nКонецПроцедуры\n", fs[0].hunks[:1]); err == nil ||
		!strings.Contains(err.Error(), "не совпал") {
		t.Fatalf("несовпавший фрагмент: %v", err)
	}
	for _, bad := range []string{
		"@@ -1 +1 @@\n-а\n+б\n",                               // без заголовка файла
		"--- a/x.bsl\n+++ b/x.bsl\n@@ -1,3 +1,3 @@\n а\n-б\n", // оборван
	} {
		if _, err := parseDiff(bad); err == nil {
			t.Errorf("%q: ждали ошибку", bad)
		}
	}
}

// diffFiles на кеше коммита: BOM и CRLF файла графа сохраняются, отказы – удаление, нет файла, аннотация перехвата в
// модуле основной конфигурации.
func TestDiffFiles(t *testing.T) {
	cache := t.TempDir()
	put := func(rel, text string) {
		p := filepath.Join(cache, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("_extensions_ordered.json", `["Расш"]`)
	put("files/src/cf/Documents/З/Ext/ObjectModule.bsl", "\ufeffПроцедура А()\r\n\tБ = 1;\r\nКонецПроцедуры\r\n")
	repo := source.Open("t", "0123456789abcdef", "src/cf", cache)
	repo.Absent = func(string) bool { return true }
	edit := "--- a/src/Documents/З/ObjectModule.bsl\n+++ b/src/Documents/З/ObjectModule.bsl\n" +
		"@@ -1,3 +1,3 @@\n Процедура А()\n-\tБ = 1;\n+\tБ = 2;\n КонецПроцедуры\n"
	files, done, msg := diffFiles(repo, edit, "src/cf")
	if msg != "" || files["src/cf/Documents/З/Ext/ObjectModule.bsl"] != "\ufeffПроцедура А()\r\n\tБ = 2;\r\nКонецПроцедуры\r\n" ||
		len(done) != 1 || !strings.Contains(done[0], "(+1 −1)") {
		t.Fatalf("%q %v %q", files, done, msg)
	}
	cases := []struct{ diff, msg string }{
		{"diff --git a/src/Documents/З/ObjectModule.bsl b/src/Documents/З/ObjectModule.bsl\ndeleted file mode 100644\n" +
			"--- a/src/Documents/З/ObjectModule.bsl\n+++ /dev/null\n@@ -1,3 +0,0 @@\n-Процедура А()\n-\tБ = 1;\n-КонецПроцедуры\n",
			"удаление"},
		{strings.ReplaceAll(edit, "Documents/З/", "Documents/Нет/"), "файла нет в конфигурации"},
		{"--- a/src/Documents/З/ObjectModule.bsl\n+++ b/src/Documents/З/ObjectModule.bsl\n" +
			"@@ -1,3 +1,4 @@\n+&После(\"А\")\n Процедура А()\n \tБ = 1;\n КонецПроцедуры\n", "аннотации перехвата"},
		{"просто текст", "нет файлов"},
	}
	for _, c := range cases {
		if _, _, msg := diffFiles(repo, c.diff, "src/cf"); !strings.Contains(msg, c.msg) {
			t.Errorf("ждали %q, получили %q", c.msg, msg)
		}
	}
}

// Правка уже в коде графа: сама не накладывается, откат – накладывается; счёт строк – самой правки.
func TestApplyDiffsRevert(t *testing.T) {
	cache := t.TempDir()
	p := filepath.Join(cache, "files", "src", "cf", "Documents", "З", "Ext", "ObjectModule.bsl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("Процедура А()\n\tБ = 2;\n\tВ = 3;\nКонецПроцедуры\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "_extensions_ordered.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := source.Open("t", "0123456789abcdef", "src/cf", cache)
	repo.Absent = func(string) bool { return true }
	head := "--- a/src/Documents/З/ObjectModule.bsl\n+++ b/src/Documents/З/ObjectModule.bsl\n"
	d := []gitDiff{{root: "src/cf",
		text: head + "@@ -1,3 +1,4 @@\n Процедура А()\n-\tБ = 1;\n+\tБ = 2;\n+\tВ = 3;\n КонецПроцедуры\n",
		back: head + "@@ -1,4 +1,3 @@\n Процедура А()\n-\tБ = 2;\n-\tВ = 3;\n+\tБ = 1;\n КонецПроцедуры\n"}}
	if _, _, msg := applyDiffs(repo, d, false); msg == "" {
		t.Fatal("правка наложилась на код, где она уже есть")
	}
	files, done, msg := applyDiffs(repo, d, true)
	if msg != "" || files["src/cf/Documents/З/Ext/ObjectModule.bsl"] != "Процедура А()\n\tБ = 1;\nКонецПроцедуры\n" ||
		len(done) != 1 || flipCounts(done[0]) != "src/cf/Documents/З/Ext/ObjectModule.bsl (+2 −1)" {
		t.Fatalf("%q %q %q", files, done, msg)
	}
}
