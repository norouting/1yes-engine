// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/source"
)

// Ветка клиента: правка – от точки ответвления (влитое в основную после – не в правке), модули .bsl проекта – диффом
// с путями от папки проекта, метаданные, удалённые модули и файлы вне проектов – неучтёнными; коммит ветки, которой
// нет в клоне, – по sha; влитая ветка – от точки ответвления, коммит слияния – от первого родителя; нет ветки и имя
// с «-» – отказ; back – откат только изменённых модулей, новые – в added; основной ветки нет в GitLab – коммит от
// первого родителя, ветка – отказ.
func TestBranchDiff(t *testing.T) {
	tmp := t.TempDir()
	remote := filepath.Join(tmp, "remote")
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", remote, "-c", "user.name=т", "-c", "user.email=t@t"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	put := func(rel, text string) {
		p := filepath.Join(remote, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(remote, 0o755); err != nil {
		t.Fatal(err)
	}
	git("init", "-q", "-b", "master")
	git("config", "uploadpack.allowFilter", "true")
	git("config", "uploadpack.allowAnySHA1InWant", "true")
	mod := "src/src/Documents/З/ObjectModule.bsl"
	put(mod, "Процедура А()\n\tБ = 1;\nКонецПроцедуры\n")
	put("src/src/Documents/З/З.mdo", "<mdo><name>З</name><attributes><name>Сумма</name></attributes></mdo>\n")
	put("src/src/CommonModules/У/Module.bsl", "Процедура У() Экспорт\nКонецПроцедуры\n")
	put("README.md", "крм\n")
	git("add", ".")
	git("commit", "-q", "-m", "начало")
	git("checkout", "-q", "-b", "feature")
	put(mod, "Процедура А()\n\tБ = 2;\nКонецПроцедуры\n")
	put("src/src/Documents/З/З.mdo", "<mdo><name>З</name><attributes><name>УдалитьСумма</name></attributes></mdo>\n")
	put("EDT.YAXUNIT/src/CommonModules/Т/Module.bsl", "Процедура Т() Экспорт\nКонецПроцедуры\n")
	put("src/src/CommonModules/Н/Module.bsl", "Процедура Н() Экспорт\nКонецПроцедуры\n")
	git("rm", "-q", "src/src/CommonModules/У/Module.bsl")
	git("add", ".")
	git("commit", "-q", "-m", "правка")
	git("checkout", "-q", "master")
	put("README.md", "крм 2\n")
	git("commit", "-q", "-am", "после ответвления")

	g := &mcpGit{URL: "file://" + remote, Main: "master", Projects: []gitProject{{"src", "src/cf"}}}
	clone := filepath.Join(tmp, "git", "client1.git")
	check := func(branch, wantLabel string) {
		t.Helper()
		diffs, skipped, label, err := g.branchDiff(clone, branch)
		if err != nil {
			t.Fatal(err)
		}
		if len(diffs) != 1 || diffs[0].root != "src/cf" || !strings.Contains(diffs[0].text, "+\tБ = 2;") ||
			strings.Contains(diffs[0].text, "README") || !strings.Contains(label, wantLabel) {
			t.Fatalf("%s: %q %+v", branch, label, diffs)
		}
		fs, err := parseDiff(diffs[0].text)
		if err != nil || len(fs) != 2 || !fs[0].isNew {
			t.Fatalf("%s: дифф не разобран: %v", branch, err)
		}
		if got, msg := diffTarget(fs[1].path(), nil, "src/cf", "src/cfe"); got != "src/cf/Documents/З/Ext/ObjectModule.bsl" {
			t.Fatalf("%s: путь %q %q", branch, got, msg)
		}
		if back, err := parseDiff(diffs[0].back); err != nil || len(back) != 1 || back[0].isNew ||
			!strings.Contains(diffs[0].back, "+\tБ = 1;") ||
			strings.Join(diffs[0].added, ";") != "src/src/CommonModules/Н/Module.bsl" {
			t.Fatalf("%s: откат %v %q %q", branch, err, diffs[0].back, diffs[0].added)
		}
		if strings.Join(skipped, ";") != "EDT.YAXUNIT/src/CommonModules/Т/Module.bsl (вне проектов конфигурации);"+
			"src/src/CommonModules/У/Module.bsl (модуль удалён);src/src/Documents/З/З.mdo" {
			t.Fatalf("%s: неучтённые %q", branch, skipped)
		}
		if gone := g.goneNames(clone, diffs, skipped); len(gone) != 1 || strings.Join(gone["Document.З"], ";") != "Сумма" {
			t.Fatalf("%s: убранные имена %v", branch, gone)
		}
	}
	check("feature", "ветка feature")
	git("checkout", "-q", "-b", "поздняя", "feature") // после клона: в клоне её нет
	put(mod, "Процедура А()\n\tБ = 3;\nКонецПроцедуры\n")
	git("commit", "-q", "-am", "ещё правка")
	late := git("rev-parse", "--short=9", "HEAD")
	git("checkout", "-q", "master")
	if diffs, _, label, err := g.branchDiff(clone, late); err != nil || len(diffs) != 1 ||
		!strings.Contains(diffs[0].text, "+\tБ = 3;") || !strings.Contains(label, "от master") {
		t.Fatalf("коммит другой ветки: %v %q %+v", err, label, diffs)
	}
	git("merge", "-q", "--no-ff", "-m", "слияние", "feature")
	check("feature", "уже влита в master слиянием")
	check(git("rev-parse", "HEAD"), "уже в master: правка от его первого родителя")
	for branch, want := range map[string]string{"нет": "нет ветки", "-x": "«-»", "deadbeef0": "нет ветки или коммита"} {
		if _, _, _, err := g.branchDiff(clone, branch); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", branch, err)
		}
	}
	g.Main = "develop" // в GitLab клиента её нет
	check(git("rev-parse", "HEAD"), "основной ветки develop в GitLab нет): правка от его первого родителя")
	if _, _, _, err := g.branchDiff(clone, "feature"); err == nil || !strings.Contains(err.Error(), "develop не забрана") {
		t.Errorf("ветка без основной: %v", err)
	}
}

// Влитая правка, а строки её модуля в коде графа уже другие (ни правка, ни откат не ложатся): модули целиком – «до» в
// версии до правки, «после» – с правкой; новый модуль – только «после», модуля нет в графе – неучтённый; живая ветка –
// не merged (по другой базе её не собираем).
func TestWholeFiles(t *testing.T) {
	tmp := t.TempDir()
	remote := filepath.Join(tmp, "remote")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", remote, "-c", "user.name=т", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	put := func(dir, rel, text string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(remote, 0o755); err != nil {
		t.Fatal(err)
	}
	git("init", "-q", "-b", "master")
	git("config", "uploadpack.allowFilter", "true")
	git("config", "uploadpack.allowAnySHA1InWant", "true")
	mod, gone := "src/src/Documents/З/ObjectModule.bsl", "src/src/Documents/Ж/ObjectModule.bsl"
	put(remote, mod, "Процедура А()\n\tБ = 1;\nКонецПроцедуры\n")
	put(remote, gone, "Процедура Ж()\nКонецПроцедуры\n")
	git("add", ".")
	git("commit", "-q", "-m", "начало")
	git("checkout", "-q", "-b", "feature")
	put(remote, mod, "Процедура А()\n\tБ = 2;\nКонецПроцедуры\n")
	put(remote, gone, "Процедура Ж()\n\tЖ = 1;\nКонецПроцедуры\n")
	put(remote, "src/src/CommonModules/Н/Module.bsl", "Процедура Н() Экспорт\nКонецПроцедуры\n")
	git("add", ".")
	git("commit", "-q", "-m", "правка")
	git("checkout", "-q", "master")

	cache := t.TempDir() // граф: модуль правки – уже третьей версии, модуля Ж нет
	put(cache, "files/src/cf/Documents/З/Ext/ObjectModule.bsl", "Процедура А()\n\tБ = 5;\nКонецПроцедуры\n")
	put(cache, "_extensions_ordered.json", "[]")
	repo := source.Open("t", "0123456789abcdef", "src/cf", cache)
	repo.Absent = func(string) bool { return true }

	g := &mcpGit{URL: "file://" + remote, Main: "master", Projects: []gitProject{{"src", "src/cf"}}}
	clone := filepath.Join(tmp, "git", "client1.git")
	if diffs, _, _, err := g.branchDiff(clone, "feature"); err != nil || diffs[0].merged {
		t.Fatalf("живая ветка: %v %+v", err, diffs)
	}
	git("merge", "-q", "--no-ff", "-m", "слияние", "feature")
	diffs, _, _, err := g.branchDiff(clone, "feature")
	if err != nil || !diffs[0].merged {
		t.Fatalf("влитая ветка: %v %+v", err, diffs)
	}
	if _, _, msg := applyDiffs(repo, diffs, false); msg == "" {
		t.Fatal("правка легла на код третьей версии")
	}
	if _, _, msg := applyDiffs(repo, diffs, true); msg == "" {
		t.Fatal("откат лёг на код третьей версии")
	}
	before, after, done, skipped, msg := g.wholeFiles(clone, repo, diffs)
	target, added := "src/cf/Documents/З/Ext/ObjectModule.bsl", "src/cf/CommonModules/Н/Ext/Module.bsl"
	if msg != "" || len(before) != 1 || before[target] != "Процедура А()\n\tБ = 1;\nКонецПроцедуры\n" ||
		len(after) != 2 || after[target] != "Процедура А()\n\tБ = 2;\nКонецПроцедуры\n" ||
		after[added] != "Процедура Н() Экспорт\nКонецПроцедуры\n" {
		t.Fatalf("%q %q %q", before, after, msg)
	}
	if strings.Join(done, ";") != added+" (+2 −0);"+target+" (+1 −1)" ||
		strings.Join(skipped, ";") != gone+" (модуля нет в коде графа)" {
		t.Fatalf("%q %q", done, skipped)
	}
}

func TestFormXMLNames(t *testing.T) {
	text := "<?xml version=\"1.0\"?>\n<form:Form>\n<items xsi:type=\"form:FormField\">\n<name>КУ_Звонок</name>\n<id>5</id>\n" +
		"<extendedTooltip><name>КУ_ЗвонокПодсказка</name></extendedTooltip>\n<handlers><event>OnChange</event>" +
		"<name>КУ_ЗвонокПриИзменении</name></handlers>\n<name>не слово</name>\n</items>\n" +
		"<attributes><name>Реквизит</name><columns><name>Колонка</name></columns></attributes>\n" +
		"<formCommands><name>Команда</name></formCommands>\n<InputField name=\"Поле1\" id=\"2\"/>\n" +
		"<Attribute name=\"Реквизит2\" id=\"3\"/>\n<Event name=\"OnOpen\">ПриОткрытии</Event>\n<Button name=\"\"/>\n</form:Form>"
	got := formXMLNames(text)
	if want := []string{"КУ_Звонок", "КУ_ЗвонокПодсказка", "Поле1"}; !slices.Equal(got, want) {
		t.Errorf("formXMLNames: %q, ждали %q", got, want)
	}
	words := formXMLWords(text)
	for _, w := range []string{"КУ_ЗвонокПриИзменении", "ПриОткрытии", "OnChange", "5"} {
		if !slices.Contains(words, w) {
			t.Errorf("formXMLWords: нет %q в %q", w, words)
		}
	}
	if slices.Contains(words, "не слово") {
		t.Errorf("formXMLWords: не слово в %q", words)
	}
}

// Объекты, чьи метаданные меняет правка ветки: .mdo объекта EDT, XML объекта и Predefined.xml выгрузки конфигуратора;
// формы, справка, модули и файлы вне проектов – нет.
func TestStaleObjects(t *testing.T) {
	got := staleObjects([]string{"src/src/Documents/З/З.mdo", "src/src/Documents/З/Forms/Ф/Form.form",
		"src/cf/Catalogs/Т.xml", "src/cf/Catalogs/Т/Ext/Predefined.xml", "src/cf/Enums/В/Ext/Help.xml",
		"src/src/CommonModules/У/Module.bsl (модуль удалён)", "EDT/src/Enums/П/П.mdo (вне проектов конфигурации)",
		"src/src/Enums/П/П.mdo"})
	if strings.Join(got, ";") != "Document.З;Catalog.Т;Enum.П" {
		t.Errorf("объекты: %q", got)
	}
}
