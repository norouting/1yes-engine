// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
)

const cfgTestID = "c-0a1b2c3d4e"

func cfgGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func cfgWrite(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, text := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// cfgFixture – «GitLab» с репо конфигурации: main – поставка, ветка fix – правка общего модуля с лишним аргументом,
// новый реквизит в метаданных справочника, удалённый модуль и файл вне конфигурации.
func cfgFixture(t *testing.T) (*checkServer, string, string) {
	t.Helper()
	tmp := t.TempDir()
	cache := source.CacheDir
	source.CacheDir = filepath.Join(tmp, "src")
	t.Cleanup(func() { source.CacheDir = cache })
	work := filepath.Join(tmp, "work")
	cfgGit(t, tmp, "init", "-q", "-b", "main", work)
	conf := `<?xml version="1.0" encoding="UTF-8"?><MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses"><Configuration>` +
		`<Properties><Name>Проба</Name></Properties><ChildObjects><Catalog>Т</Catalog><CommonModule>М</CommonModule>` +
		`<CommonModule>Старый</CommonModule></ChildObjects></Configuration></MetaDataObject>`
	cfgWrite(t, work, map[string]string{
		"src/cf/Configuration.xml":                   conf,
		"src/cf/Catalogs/Т.xml":                      "<Catalog><Properties><Name>Т</Name></Properties></Catalog>",
		"src/cf/CommonModules/М.xml":                 "<Properties><Server>true</Server></Properties>",
		"src/cf/CommonModules/М/Ext/Module.bsl":      "Процедура П(А) Экспорт\nКонецПроцедуры\n",
		"src/cf/CommonModules/Старый/Ext/Module.bsl": "Процедура С() Экспорт\nКонецПроцедуры\n",
		"src/cfe/Доработки/Configuration.xml":        `<?xml version="1.0"?><Configuration><Name>Доработки</Name></Configuration>`,
	})
	cfgGit(t, work, "add", "-A")
	cfgGit(t, work, "commit", "-q", "-m", "поставка")
	main := cfgGit(t, work, "rev-parse", "HEAD")
	cfgGit(t, work, "switch", "-q", "-c", "fix")
	cfgWrite(t, work, map[string]string{
		"src/cf/CommonModules/М/Ext/Module.bsl": "Процедура П(А) Экспорт\nКонецПроцедуры\n\nПроцедура Г() Экспорт\n\tП(1, 2);\nКонецПроцедуры\n",
		"src/cf/Catalogs/Т.xml":                 "<Catalog><Properties><Name>Т</Name></Properties><ChildObjects/></Catalog>",
		"README.md":                             "заметки",
	})
	cfgGit(t, work, "rm", "-q", "src/cf/CommonModules/Старый/Ext/Module.bsl")
	cfgGit(t, work, "add", "-A")
	cfgGit(t, work, "commit", "-q", "-m", "правка")
	remote := filepath.Join(tmp, "gitlab", "t-1", cfgTestID+".git")
	cfgGit(t, tmp, "clone", "-q", "--bare", work, remote)
	cfgGit(t, remote, "branch", "other", "main")
	m := &mcpServer{admin: "panel", scen: make(chan struct{}, 1), dir: filepath.Join(tmp, "reports"),
		keep: 7 * 24 * time.Hour, jobs: map[string]*mcpJob{}, limits: map[string]mcpLimits{},
		usage: map[string]map[string]*mcpUsage{}, defaults: mcpLimits{Scenarios: 10, Reports: 10, Open: 1}}
	s := &checkServer{token: "sdd", parallel: make(chan struct{}, 1), procs: 1, trimAt: 1 << 40, mcp: m,
		cfg: &cfgRepos{mcp: m, gitlab: "file://" + filepath.Join(tmp, "gitlab") + "/", dir: filepath.Join(tmp, "cfg"),
			locks: map[string]*sync.Mutex{}, git: make(chan struct{}, cfgGitParallel)}}
	return s, "file://" + remote, main
}

func cfgPost(t *testing.T, s *checkServer, path, token string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", path, strings.NewReader(string(b)))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
	}
	return rec.Code, out
}

// Правка ветки – файлами целиком от точки ответвления: модуль и метаданные – в прогон, удалённое и чужое – в «не
// проверено»; ветка без своих коммитов, main и чужой адрес – отказ.
func TestCfgBranch(t *testing.T) {
	s, git, main := cfgFixture(t)
	q := &cfgRequest{RepositoryID: cfgTestID, GitURL: git, Token: "glpat-x"}
	q.Branch = "fix"
	b, err := s.cfg.branch(q)
	if err != nil {
		t.Fatal(err)
	}
	if b.base != main || b.rev == main {
		t.Fatalf("база %s, ветка %s, main %s", b.base, b.rev, main)
	}
	if got := strings.Join(slices.Sorted(maps.Keys(b.files)), ","); got != "src/cf/Catalogs/Т.xml,src/cf/CommonModules/М/Ext/Module.bsl" {
		t.Fatalf("файлы правки: %s", got)
	}
	if want := []string{"README.md (вне конфигурации)", "src/cf/CommonModules/Старый/Ext/Module.bsl (удалён)"}; !reflect.DeepEqual(b.skipped, want) {
		t.Fatalf("не проверено: %q", b.skipped)
	}
	if refs := cfgGit(t, s.cfg.clone(cfgTestID), "for-each-ref", "--format=%(refname)"); refs != "refs/heads/fix\nrefs/heads/main" {
		t.Errorf("в клоне – только main и проверяемая ветка: %q", refs)
	}
	for branch, want := range map[string]string{"main": "main – конфигурация клиента", "нет": "нет ветки «нет»",
		"-x": "недопустимое имя", "a..b": "недопустимое имя", "other": "нет своих коммитов"} {
		q.Branch = branch
		if _, err := s.cfg.branch(q); err == nil || !strings.Contains(err.Error(), want) || !errors.As(err, new(cfgUser)) {
			t.Errorf("ветка %s: %v", branch, err)
		}
	}
	code, out := cfgPost(t, s, "/cfg/check", "panel", map[string]any{"repository_id": cfgTestID,
		"git_url": "https://evil.example/" + cfgTestID + ".git", "token": "x", "branch": "fix"})
	if code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "git_url") {
		t.Errorf("чужой адрес: %d %v", code, out)
	}
	if code, _ := cfgPost(t, s, "/cfg/check", "sdd", map[string]any{}); code != http.StatusUnauthorized {
		t.Errorf("токен проверок sdd на ручке панели: %d", code)
	}
}

// Ответы исходников по клону: поиск – как у графа (путь от корня репо, коммит, страницы), расширения находятся
// поиском, файла нет – маркер «does not exist».
func TestCfgSources(t *testing.T) {
	s, git, main := cfgFixture(t)
	q := &cfgRequest{RepositoryID: cfgTestID, GitURL: git, Token: "x"}
	q.Branch = "fix"
	if _, err := s.cfg.branch(q); err != nil {
		t.Fatal(err)
	}
	rp, err := s.cfg.open(cfgTestID, main)
	if err != nil {
		t.Fatal(err)
	}
	res, err := rp.CodeSearch("Процедура", "{CommonModules/М/*,CommonModules/Старый/*}", 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	sha, _ := res.Get("commit_sha")
	total, _ := res.Get("total")
	ms, _ := res.Get("matches")
	next, _ := res.Get("next_offset")
	if sha != main || canon.PyStr(total) != "2" || len(ms.([]any)) != 1 || canon.PyStr(next) != "1" {
		t.Fatalf("поиск: %s", canon.PyDumps(res, false))
	}
	first := ms.([]any)[0].(canon.Obj)
	if fp, _ := first.Get("file_path"); fp != "src/cf/CommonModules/М/Ext/Module.bsl" {
		t.Errorf("путь совпадения: %v", fp)
	}
	if exts, err := rp.Extensions(); err != nil || !reflect.DeepEqual(exts, []string{"Доработки"}) {
		t.Errorf("расширения: %v %v", exts, err)
	}
	if b, ok, err := rp.Fetch("src/cf/CommonModules/Старый/Ext/Module.bsl"); err != nil || !ok || !strings.Contains(string(b), "С()") {
		t.Errorf("файл main: %q %v %v", b, ok, err)
	}
	if _, ok, err := rp.Fetch("src/cf/CommonModules/Нет/Ext/Module.bsl"); err != nil || ok {
		t.Errorf("нет файла: %v %v", ok, err)
	}
}

// Проверка ветки: лишний аргумент в правке – ошибка компиляции с модулем и строкой.
func TestCfgCheck(t *testing.T) {
	s, git, _ := cfgFixture(t)
	code, out := cfgPost(t, s, "/cfg/check", "panel", map[string]any{"repository_id": cfgTestID, "git_url": git,
		"token": "x", "branch": "fix"})
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, out)
	}
	text := out["text"].(string)
	if out["errors"] != 1.0 || !strings.Contains(text, "## Что 1С не скомпилирует – 1") ||
		!strings.Contains(text, "src/cf/CommonModules/М/Ext/Module.bsl:5 Г: ") {
		t.Fatalf("проверка: %v\n%s", out["errors"], text)
	}
	if !strings.Contains(text, "Не проверено: README.md (вне конфигурации)") {
		t.Errorf("не проверено: %s", text)
	}
	if strings.Contains(text, "черновик") || strings.Contains(text, "Работы вручную") || strings.Contains(text, "CheckConfig") ||
		strings.Contains(text, "8.3.27") || strings.Contains(text, "ИзменитьРеквизиты") ||
		!strings.Contains(text, "В модулях ветки ошибки компиляции (как их найдёт «Проверка конфигурации» в конфигураторе)") {
		t.Errorf("слова sdd-агента: %s", text)
	}
	if _, ok := out["files"]; !ok {
		t.Errorf("files в ответе: %v", out)
	}
	if !strings.Contains(withCompile("# П", []string{"x"}), cfgFormAttrs) {
		t.Error("cfgFormAttrs разошёлся с текстом раздела компиляции")
	}
}

// Отказ по ветке – 422 его текстом; сбой git (нет репо в GitLab) – 503 общими словами без stderr; суточный предел
// проверок – 429.
func TestCfgCheckRefusals(t *testing.T) {
	s, git, _ := cfgFixture(t)
	body := map[string]any{"repository_id": cfgTestID, "git_url": git, "token": "x", "branch": "нет"}
	if code, out := cfgPost(t, s, "/cfg/check", "panel", body); code != http.StatusUnprocessableEntity ||
		!strings.Contains(out["error"].(string), "git push -u origin нет") {
		t.Errorf("нет ветки: %d %v", code, out)
	}
	body["git_url"], body["branch"] = strings.Replace(git, "/t-1/", "/t-2/", 1), "fix"
	if code, out := cfgPost(t, s, "/cfg/check", "panel", body); code != http.StatusServiceUnavailable || out["error"] != cfgBusy {
		t.Errorf("сбой git: %d %v", code, out)
	}
	s.mcp.defaults.Scenarios = 1
	body["git_url"] = git
	if code, out := cfgPost(t, s, "/cfg/check", "panel", body); code != http.StatusOK {
		t.Fatalf("первая проверка: %d %v", code, out)
	}
	if code, out := cfgPost(t, s, "/cfg/check", "panel", body); code != http.StatusTooManyRequests ||
		!strings.Contains(out["error"].(string), "1 в сутки") {
		t.Errorf("предел: %d %v", code, out)
	}
}

// Больше checkMaxFiles изменённых файлов – отказ до чтения их текстов, с подсказкой про кодировку и переводы строк.
func TestCfgTooManyFiles(t *testing.T) {
	s, git, _ := cfgFixture(t)
	work := filepath.Join(t.TempDir(), "w")
	cfgGit(t, filepath.Dir(work), "clone", "-q", strings.TrimPrefix(git, "file://"), work)
	cfgGit(t, work, "switch", "-q", "-c", "big", "origin/main")
	files := map[string]string{}
	for i := range checkMaxFiles + 1 {
		files[fmt.Sprintf("src/cf/CommonModules/М%d/Ext/Module.bsl", i)] = "Процедура П() Экспорт\nКонецПроцедуры\n"
	}
	cfgWrite(t, work, files)
	cfgGit(t, work, "add", "-A")
	cfgGit(t, work, "commit", "-q", "-m", "big")
	cfgGit(t, work, "push", "-q", "origin", "big")
	q := &cfgRequest{RepositoryID: cfgTestID, GitURL: git, Token: "x"}
	q.Branch = "big"
	_, err := s.cfg.branch(q)
	if err == nil || !errors.As(err, new(cfgUser)) || !strings.Contains(err.Error(), "переводов строк") {
		t.Fatalf("много файлов: %v", err)
	}
}

// warm забирает только main; удаление репо – клон, исходники и отчёты репо с диска, чужие отчёты – на месте.
func TestCfgWarmForget(t *testing.T) {
	s, git, _ := cfgFixture(t)
	code, out := cfgPost(t, s, "/cfg/warm", "panel", map[string]any{"repository_id": cfgTestID, "git_url": git, "token": "x"})
	if code != http.StatusOK {
		t.Fatalf("warm: %d %v", code, out)
	}
	dir := s.cfg.clone(cfgTestID)
	if refs := cfgGit(t, dir, "for-each-ref", "--format=%(refname)"); refs != "refs/heads/main" {
		t.Fatalf("warm: %q", refs)
	}
	if err := os.MkdirAll(s.mcp.dir, 0o750); err != nil {
		t.Fatal(err)
	}
	mine, _ := s.mcp.add(cfgTestID, "1yes", "Справочник.Т", "ветка fix", nil)
	other, _ := s.mcp.add("c-ffffffffff", "1yes", "Справочник.Т", "ветка fix", nil)
	src := filepath.Join(source.CacheDir, cfgTestID)
	if err := os.MkdirAll(src, 0o750); err != nil {
		t.Fatal(err)
	}
	del := func(token string) int {
		req := httptest.NewRequest("DELETE", "/cfg/repo?repository_id="+cfgTestID, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		s.handler().ServeHTTP(rec, req)
		return rec.Code
	}
	if code := del("sdd"); code != http.StatusUnauthorized {
		t.Fatalf("удаление чужим токеном: %d", code)
	}
	if code := del("panel"); code != http.StatusOK {
		t.Fatalf("удаление: %d", code)
	}
	for _, p := range []string{dir, src, filepath.Join(s.mcp.dir, mine.ID+".json")} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s остался: %v", p, err)
		}
	}
	if j, _ := s.mcp.get(mine.ID); j != nil {
		t.Error("задание удалённого репо осталось")
	}
	if j, _ := s.mcp.get(other.ID); j == nil {
		t.Error("задание чужого репо удалено")
	}
}

// Прогон проверок sdd (/check) не открывает клоны репо конфигураций: туда – только из ручек /cfg/*.
func TestCfgOpenOnlyFromCfg(t *testing.T) {
	s, _, main := cfgFixture(t)
	s.cfg = nil
	if _, err := s.open(cfgTestID, main, true); err == nil {
		t.Fatal("клон без репо конфигураций")
	}
}

// Тексты отчёта, общие с sdd-агентом: данных проверки клиент не получает.
func TestCfgWordsReport(t *testing.T) {
	text := cfgWords("при X в сценарии формы (данные – в JSON). Ещё изменений 3 – в данных проверки. поведение; где – в " +
		"данных проверки.")
	if text != "при X в сценарии формы. Ещё изменений 3 – в отчёт не вошли. поведение." {
		t.Fatalf("%q", text)
	}
}

// XML ветки, который 1С не загрузит, – тоже ошибка проверки.
func TestCfgCheckXML(t *testing.T) {
	s, git, _ := cfgFixture(t)
	work := filepath.Join(t.TempDir(), "w")
	cfgGit(t, filepath.Dir(work), "clone", "-q", strings.TrimPrefix(git, "file://"), work)
	cfgGit(t, work, "switch", "-q", "-c", "xml", "origin/main")
	cfgWrite(t, work, map[string]string{"src/cf/Catalogs/Т.xml": "<Catalog><Properties><Name>Т & Ко</Name></Properties></Catalog>"})
	cfgGit(t, work, "commit", "-q", "-am", "xml")
	cfgGit(t, work, "push", "-q", "origin", "xml")
	code, out := cfgPost(t, s, "/cfg/check", "panel", map[string]any{"repository_id": cfgTestID, "git_url": git,
		"token": "x", "branch": "xml"})
	text, _ := out["text"].(string)
	if code != http.StatusOK || out["errors"] != 1.0 || !strings.Contains(text, "## Что 1С не загрузит – 1") ||
		strings.Contains(text, "черновик") {
		t.Fatalf("%d %v\n%s", code, out["errors"], text)
	}
}

// Раздел «Не учтено из ветки» у репо конфигурации – без оговорки про метаданные: они в прогоне.
func TestCfgSkippedSection(t *testing.T) {
	text := withSkipped("# Отчёт\n\n## Что правка меняет – 0\n", []string{"README.md (вне конфигурации)"}, false, false, true)
	if !strings.Contains(text, "## Не учтено из ветки – 1\nУдалённые файлы и файлы вне конфигурации") ||
		strings.Contains(text, "метаданные") || strings.Contains(text, "граф") {
		t.Fatalf("раздел: %s", text)
	}
}

// Сбой исполнителя клиенту – общими словами, сообщение о сценарии – как есть.
func TestCfgJobError(t *testing.T) {
	for msg, keep := range map[string]bool{"IndexError: child index out of range": false,
		"исполнитель упал: runtime error: index out of range": false, "у объекта нет формы «Проба»": true,
		"KeyError: «Реквизит»": false, "bsl-code-distributor: 500": false} {
		if got := cfgJobError(msg); (got == msg) != keep || strings.Contains(got, "Error") {
			t.Errorf("%q → %q", msg, got)
		}
	}
	if got := cfgJobError("сервис перезапущен во время сборки – поставьте отчёт снова (build_report)"); strings.Contains(got,
		"build_report") || !strings.Contains(got, "снова") {
		t.Errorf("перезапуск: %q", got)
	}
}

// Сценарий – на свежей main репо, без правки ветки: объект без формы – сценарий кода; нет объекта в main – отказ до
// слота; конфигурации организации (l-) – те же ручки.
func TestCfgScenario(t *testing.T) {
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	s, git, _ := cfgFixture(t)
	work := filepath.Join(t.TempDir(), "w")
	cfgGit(t, filepath.Dir(work), "clone", "-q", "-b", "main", strings.TrimPrefix(git, "file://"), work)
	cfgWrite(t, work, map[string]string{
		"src/cf/Catalogs/Т.xml": `<?xml version="1.0" encoding="UTF-8"?><MetaDataObject ` +
			`xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
			`xmlns:xs="http://www.w3.org/2001/XMLSchema"><Catalog uuid="00000000-0000-0000-0000-000000000001">` +
			`<Properties><Name>Т</Name></Properties><ChildObjects><Attribute uuid="1"><Properties><Name>Вид</Name>` +
			`<Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute></ChildObjects></Catalog></MetaDataObject>`,
		"src/cf/Catalogs/Т/Ext/ObjectModule.bsl": "Процедура ПередЗаписью(Отказ)\n\tВид = \"из кода\";\nКонецПроцедуры\n",
	})
	cfgGit(t, work, "add", "-A")
	cfgGit(t, work, "commit", "-q", "-m", "поставка 2")
	cfgGit(t, work, "push", "-q", "origin", "main")
	head := cfgGit(t, work, "rev-parse", "HEAD")
	body := map[string]any{"repository_id": cfgTestID, "git_url": git, "token": "x", "object": "Справочник.Т",
		"write": true}
	code, out := cfgPost(t, s, "/cfg/scenario", "panel", body)
	text, _ := out["text"].(string)
	if code != http.StatusOK || out["commit"] != head || !strings.Contains(text, "# Сценарий: Справочник.Т") ||
		!strings.Contains(text, "из кода") || strings.Contains(text, "граф") || strings.Contains(text, "[[src]]") ||
		strings.Contains(text, "JOURNAL") {
		t.Fatalf("%d %v\n%s", code, out, text)
	}
	body["object"] = "Справочник.Нет"
	if code, out := cfgPost(t, s, "/cfg/scenario", "panel", body); code != http.StatusUnprocessableEntity ||
		!strings.Contains(out["error"].(string), "в main нет объекта Справочник.Нет") {
		t.Errorf("нет объекта: %d %v", code, out)
	}
	delete(body, "object")
	if code, _ := cfgPost(t, s, "/cfg/scenario", "panel", body); code != http.StatusBadRequest {
		t.Errorf("без объекта: %d", code)
	}
	if !cfgID("l-0a1b2c3d4e") || cfgID("x-0a1b2c3d4e") || cfgID("l-0a1b2c3d4") {
		t.Error("id репо конфигураций: c- и l- с 10 знаками hex")
	}
}
