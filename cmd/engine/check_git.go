// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Ветка клиента для build_report клиентского MCP (только Go): клиент пушит правку в свой GitLab, сервер забирает ветку
// и берёт её правку модулей. Клон – частичный, без блобов (<ENGINE_MCP_DIR>/../git/<конфигурация>.git): блобы
// изменённых файлов git догружает сам при diff. Правка ветки – от её точки ответвления от основной ветки: что влито в
// основную после, в отчёт не идёт. Ветка, уже влитая в основную слиянием, – тоже от точки ответвления; коммит основной
// ветки (слияние MR) – правка от его первого родителя. Модули – только проектов EDT, из которых собран граф (projects,
// как у источника автонаката: edt_dir → mirror_dir); метаданные (.mdo, формы), удалённые модули и файлы вне проектов
// исполнитель не применяет – отчёт перечисляет их как неучтённые.
// Токен клиента – в заголовке через окружение git, не в аргументах и не в конфиге клона.
package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

const gitTimeout = 3 * time.Minute

// mcpGit – GitLab клиента одной конфигурации (ENGINE_MCP_GIT – JSON {конфигурация: mcpGit}, файл 0600 вне git).
type mcpGit struct {
	URL      string       `json:"url"`
	User     string       `json:"user"`
	Token    string       `json:"token"`
	Main     string       `json:"main"` // основная ветка, по умолчанию master
	Projects []gitProject `json:"projects"`
}

type gitProject struct {
	EDTDir    string `json:"edt_dir"`    // папка проекта EDT в репо клиента
	MirrorDir string `json:"mirror_dir"` // папка выгрузки в графе: src/cf или src/cfe/<Имя>
}

// gitDiff – дифф модулей одного проекта: пути – от папки проекта EDT, root – папка выгрузки в графе; back – откат
// изменённых модулей (правка уже в коде графа – «до» строится им), added – новые модули правки (пути в репо);
// edt – папка проекта в репо, base..rev – коммиты правки (модули целиком – wholeFiles); merged – правка уже в основной
// ветке (или коммит без неё): живую ветку по другой базе не собираем, влитую – можно модулями целиком.
type gitDiff struct {
	root, text, back string
	added            []string
	edt, base, rev   string
	merged           bool
}

func loadGit(path string) (map[string]*mcpGit, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out map[string]*mcpGit
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for repo, g := range out {
		if g.URL == "" || len(g.Projects) == 0 {
			return nil, fmt.Errorf("%s: у %s нет url или projects", path, repo)
		}
		if g.Main == "" {
			g.Main = "master"
		}
	}
	return out, nil
}

// run – git в клоне dir, вывод как есть (дифф – без обрезки: последняя строка контекста бывает пробелом); ошибка – с
// текстом git (токена в нём нет).
func (g *mcpGit) run(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	if g.Token != "" {
		auth := base64.StdEncoding.EncodeToString([]byte(g.User + ":" + g.Token))
		cmd.Env = append(cmd.Env, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.extraHeader",
			"GIT_CONFIG_VALUE_0=Authorization: Basic "+auth)
	}
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out.String(), nil
}

// line – однострочный вывод git (sha, ref).
func (g *mcpGit) line(dir string, args ...string) (string, error) {
	out, err := g.run(dir, args...)
	return strings.TrimSpace(out), err
}

func isHex(s string) bool {
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return len(s) >= 7 && len(s) <= 40
}

// branchDiff – правка ветки (или коммита) branch: дифф модулей .bsl по проектам, неучтённые файлы и подпись правки.
// Ошибка – текст для клиента.
func (g *mcpGit) branchDiff(dir, branch string) ([]gitDiff, []string, string, error) {
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err != nil {
		if err := os.MkdirAll(filepath.Dir(dir), 0o750); err != nil {
			return nil, nil, "", err
		}
		if _, err := g.run(filepath.Dir(dir), "clone", "-q", "--bare", "--filter=blob:none", g.URL, dir); err != nil {
			return nil, nil, "", fmt.Errorf("GitLab клиента недоступен: %w", err)
		}
	}
	main := "refs/remotes/origin/" + g.Main
	_, mainErr := g.run(dir, "fetch", "-q", "--no-tags", "--filter=blob:none", "origin", "+refs/heads/"+g.Main+":"+main)
	if mainErr != nil && !isHex(branch) { // коммит считается и без основной – от первого родителя
		return nil, nil, "", fmt.Errorf("основная ветка %s не забрана: %w", g.Main, mainErr)
	}
	if strings.HasPrefix(branch, "-") {
		return nil, nil, "", errors.New("имя ветки не может начинаться с «-»")
	}
	var rev string
	heads, err := g.line(dir, "ls-remote", "--heads", "origin", "refs/heads/"+branch)
	if err != nil {
		return nil, nil, "", fmt.Errorf("GitLab клиента недоступен: %w", err)
	}
	switch {
	case heads != "":
		if _, err := g.run(dir, "check-ref-format", "--branch", branch); err != nil {
			return nil, nil, "", fmt.Errorf("недопустимое имя ветки «%s»", branch)
		}
		ref := "refs/remotes/origin/" + branch
		if _, err := g.run(dir, "fetch", "-q", "--no-tags", "--filter=blob:none", "origin",
			"+refs/heads/"+branch+":"+ref); err != nil {
			return nil, nil, "", fmt.Errorf("ветка %s не забрана: %w", branch, err)
		}
		rev, _ = g.line(dir, "rev-parse", ref)
	case isHex(branch):
		commit := func() (string, error) { return g.line(dir, "rev-parse", "--verify", "--quiet", branch+"^{commit}") }
		if rev, err = commit(); err != nil { // коммит другой ветки: в клоне – только основная
			if _, ferr := g.run(dir, "fetch", "-q", "--no-tags", "--prune", "--filter=blob:none", "origin",
				"+refs/heads/*:refs/remotes/origin/*"); ferr == nil {
				rev, err = commit()
			}
		}
		if err != nil && len(branch) == 40 { // ни в одной ветке: GitLab отдаёт и коммит MR по полному sha
			if _, ferr := g.run(dir, "fetch", "-q", "--no-tags", "--filter=blob:none", "origin", branch); ferr == nil {
				rev, err = commit()
			}
		}
		if err != nil {
			return nil, nil, "", fmt.Errorf("в GitLab клиента нет ветки или коммита «%s» – правку надо запушить", branch)
		}
	default:
		return nil, nil, "", fmt.Errorf("в GitLab клиента нет ветки «%s» – правку надо запушить", branch)
	}
	var base, label string
	if mainErr != nil { // основной ветки нет в GitLab клиента: коммит сам по себе
		if base, err = g.line(dir, "rev-parse", "--verify", "--quiet", rev+"^1"); err != nil {
			return nil, nil, "", fmt.Errorf("у коммита %.12s нет родителя", rev)
		}
		label = fmt.Sprintf("коммит %.12s (основной ветки %s в GitLab нет): правка от его первого родителя %.12s",
			rev, g.Main, base)
		return g.projectDiffs(dir, base, rev, label, true)
	}
	mainRev, err := g.line(dir, "rev-parse", main)
	if err != nil {
		return nil, nil, "", err
	}
	if base, err = g.line(dir, "merge-base", rev, mainRev); err != nil {
		return nil, nil, "", fmt.Errorf("у %s нет общей истории с %s", branch, g.Main)
	}
	label = fmt.Sprintf("ветка %s (%.12s) от %s в %.12s", branch, rev, g.Main, base)
	merged := base == rev
	if merged { // уже в основной
		if m := g.mergedBy(dir, rev, mainRev); m != "" { // влита слиянием: своя правка – от точки ответвления
			if base, err = g.line(dir, "merge-base", rev, m+"^1"); err != nil {
				return nil, nil, "", err
			}
			label = fmt.Sprintf("ветка %s (%.12s), уже влита в %s слиянием %.12s: правка от точки ответвления %.12s",
				branch, rev, g.Main, m, base)
		} else {
			if base, err = g.line(dir, "rev-parse", "--verify", "--quiet", rev+"^1"); err != nil {
				return nil, nil, "", fmt.Errorf("у коммита %.12s нет родителя", rev)
			}
			label = fmt.Sprintf("коммит %.12s, уже в %s: правка от его первого родителя %.12s", rev, g.Main, base)
		}
	}
	return g.projectDiffs(dir, base, rev, label, merged)
}

// formItems – (base.Ext) имена из форм, которые меняет правка (Form.form EDT, Form.xml), – в версиях до и после неё:
// метаданные ветки прогон не применяет, а элемент, который правка добавила на форму (или убрала с неё), код правки
// трогает – без этих имён ядро сочло бы его несуществующим («Поле объекта не обнаружено»). words – все слова-значения
// XML этих форм (обработчики событий и действия команд): процедура, которую назначает форма ветки, вызвана.
func (g *mcpGit) formItems(dir string, diffs []gitDiff, skipped []string) (items, words []string) {
	if len(diffs) == 0 {
		return nil, nil
	}
	seen, seenW := map[string]bool{}, map[string]bool{}
	for _, p := range skipped {
		if !strings.HasSuffix(p, "/Form.form") && !strings.HasSuffix(p, "/Ext/Form.xml") {
			continue
		}
		for _, rev := range []string{diffs[0].base, diffs[0].rev} {
			text, err := g.run(dir, "show", rev+":"+p)
			if err != nil {
				continue // формы нет с этой стороны правки
			}
			for _, n := range formXMLNames(text) {
				if l := py.Lower(n); !seen[l] {
					seen[l] = true
					items = append(items, l)
				}
			}
			for _, n := range formXMLWords(text) {
				if l := py.Lower(n); !seenW[l] {
					seenW[l] = true
					words = append(words, l)
				}
			}
		}
	}
	return items, words
}

// staleObjects – (base.Ext) объекты, чьи метаданные меняет правка ветки (в неучтённых skipped – .mdo объекта EDT, XML
// объекта и Ext/Predefined.xml выгрузки конфигуратора): «Catalog.Имя». Метаданные ветки прогон не применяет: новый
// реквизит, объект или значение правки ядро сочло бы несуществующим («Поле объекта не обнаружено»), а у отката уже
// влитой правки – прежний, переименованный ею.
func staleObjects(skipped []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range skipped {
		if k, _, ok := metaObjectOf(p); ok && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

// metaDirTypes – папка выгрузки → вид метаданных (source.TypeDirs наоборот).
var metaDirTypes = func() map[string]string {
	out := map[string]string{}
	for t, dir := range source.TypeDirs.All() {
		out[dir] = t
	}
	return out
}()

// metaObjectOf – объект метаданных файла p («Catalog.Имя») и его имя: .mdo объекта EDT (Catalogs/Имя/Имя.mdo), XML
// объекта (Catalogs/Имя.xml) и Ext/Predefined.xml выгрузки конфигуратора.
func metaObjectOf(p string) (string, string, bool) {
	parts := strings.Split(p, "/")
	for i := 0; i+1 < len(parts); i++ {
		t, ok := metaDirTypes[parts[i]]
		if !ok {
			continue
		}
		name, rest := parts[i+1], parts[i+2:]
		switch {
		case len(rest) == 0 && strings.HasSuffix(name, ".xml"): // Catalogs/Имя.xml
			name = strings.TrimSuffix(name, ".xml")
		case len(rest) == 1 && rest[0] == name+".mdo": // Catalogs/Имя/Имя.mdo
		case len(rest) == 2 && rest[0] == "Ext" && rest[1] == "Predefined.xml":
		default:
			continue
		}
		return t + "." + name, name, true
	}
	return "", "", false
}

// goneNames – (base.Ext) имена, которые правка ветки убрала из метаданных объектов (metaObjectOf неучтённых skipped):
// «Catalog.Имя» → имена, которые были в файле до правки и которых нет после (xmlGone: реквизит переименовали, значение
// удалили). Метаданные ветки прогон не применяет – отчёт судит модули по метаданным без этих имён. Объект новый или
// удалён целиком, файл не прочитан – не в счёт.
func (g *mcpGit) goneNames(dir string, diffs []gitDiff, skipped []string) map[string][]string {
	if len(diffs) == 0 {
		return nil
	}
	out := map[string][]string{}
	for _, p := range skipped {
		k, name, ok := metaObjectOf(p)
		if !ok {
			continue
		}
		was, err := g.run(dir, "show", diffs[0].base+":"+p)
		if err != nil {
			continue
		}
		now, err := g.run(dir, "show", diffs[0].rev+":"+p)
		if err != nil {
			continue
		}
		for _, n := range xmlGone(was, now, name) {
			if !slices.Contains(out[k], n) {
				out[k] = append(out[k], n)
			}
		}
	}
	return out
}

// formXMLWords – значения XML формы из одного слова: >Имя< (обработчик события, действие команды, имя в EDT).
func formXMLWords(text string) []string {
	var out []string
	for _, part := range strings.Split(text, ">")[1:] {
		n, _, ok := strings.Cut(part, "<")
		if ok && n != "" && strings.IndexFunc(n, func(r rune) bool { return !py.IsWord(r) }) < 0 {
			out = append(out, n)
		}
	}
	return out
}

// formNotItems – теги XML формы, имена в которых – не элементы: реквизиты и их колонки, команды, параметры, события
// (EDT – родитель <name>, конфигуратор – тег с name="..."). Реквизит часто зовут как элемент, который добавляет код:
// его имя элемент известным не делает.
var formNotItems = map[string]bool{"attributes": true, "columns": true, "formCommands": true, "parameters": true,
	"handlers": true, "Attribute": true, "Column": true, "Command": true, "Parameter": true, "Event": true}

// formXMLNames – имена элементов из XML формы: <name>Имя</name> (EDT) и name="Имя" (выгрузка конфигуратора); только
// слова.
func formXMLNames(text string) []string {
	word := func(n string) bool {
		return n != "" && strings.IndexFunc(n, func(r rune) bool { return !py.IsWord(r) }) < 0
	}
	var out, stack []string
	for rest := text; ; {
		i := strings.IndexByte(rest, '<')
		if i < 0 {
			break
		}
		rest = rest[i+1:]
		j := strings.IndexByte(rest, '>')
		if j < 0 {
			break
		}
		tag := rest[:j]
		rest = rest[j+1:]
		switch {
		case strings.HasPrefix(tag, "/"):
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			continue
		case strings.HasPrefix(tag, "?"), strings.HasPrefix(tag, "!"):
			continue
		}
		name, attrs, _ := strings.Cut(tag, " ")
		if k := strings.Index(attrs, `name="`); k >= 0 && (k == 0 || attrs[k-1] == ' ') && !formNotItems[name] {
			if n, _, ok := strings.Cut(attrs[k+len(`name="`):], `"`); ok && word(n) {
				out = append(out, n)
			}
		}
		if name == "name" && (len(stack) == 0 || !formNotItems[stack[len(stack)-1]]) {
			if n, _, ok := strings.Cut(rest, "</name>"); ok && word(n) {
				out = append(out, n)
			}
		}
		if !strings.HasSuffix(tag, "/") {
			stack = append(stack, name)
		}
	}
	return out
}

// projectDiffs – правка base..rev: дифф модулей .bsl по проектам (и откат изменённых), неучтённые файлы.
func (g *mcpGit) projectDiffs(dir, base, rev, label string, merged bool) ([]gitDiff, []string, string, error) {
	changed, err := g.run(dir, "diff", "--no-renames", "--name-status", "-z", base, rev)
	if err != nil {
		return nil, nil, "", err
	}
	var diffs []gitDiff
	var skipped []string
	used := map[string]bool{}
	added := map[string][]string{}
	f := strings.Split(changed, "\x00")
	for i := 0; i+1 < len(f); i += 2 { // без переименований: статус и один путь
		st, p := f[i], f[i+1]
		in := false
		for _, pr := range g.Projects {
			if strings.HasPrefix(p, strings.Trim(pr.EDTDir, "/")+"/") {
				in = true
				switch {
				case !strings.HasSuffix(p, ".bsl"):
					skipped = append(skipped, p)
				case st == "D":
					skipped = append(skipped, p+" (модуль удалён)")
				default:
					used[pr.EDTDir] = true
					if st == "A" {
						added[pr.EDTDir] = append(added[pr.EDTDir], p)
					}
				}
				break
			}
		}
		if !in {
			skipped = append(skipped, p+" (вне проектов конфигурации)")
		}
	}
	for _, pr := range g.Projects {
		if !used[pr.EDTDir] {
			continue
		}
		d := strings.Trim(pr.EDTDir, "/")
		diff := func(filter, from, to string) (string, error) {
			return g.run(dir, "diff", "--no-renames", "--diff-filter="+filter, "--no-color", "--no-ext-diff",
				"--relative="+d, from, to, "--", ":(glob)"+d+"/**/*.bsl")
		}
		text, err := diff("d", base, rev)
		if err != nil {
			return nil, nil, "", err
		}
		back, err := diff("M", rev, base) // новые модули правки откатом не убрать – они остаются и «до»
		if err != nil {
			return nil, nil, "", err
		}
		diffs = append(diffs, gitDiff{root: pr.MirrorDir, text: text, back: back, added: added[pr.EDTDir], edt: d,
			base: base, rev: rev, merged: merged})
	}
	if len(diffs) == 0 {
		return nil, skipped, label, fmt.Errorf("в правке (%s) нет изменённых модулей .bsl проектов конфигурации", label)
	}
	return diffs, skipped, label, nil
}

// mergedBy – слияние на первой линии основной ветки, которым влит rev (rev – его не первый родитель), или "".
func (g *mcpGit) mergedBy(dir, rev, mainRev string) string {
	out, err := g.run(dir, "rev-list", "--first-parent", "--merges", "--parents", mainRev, "^"+rev)
	if err != nil {
		return ""
	}
	for _, ln := range strings.Split(out, "\n") {
		if f := strings.Fields(ln); len(f) > 2 && slices.Contains(f[2:], rev) {
			return f[0]
		}
	}
	return ""
}

// wholeFiles – модули правки целиком, когда в коде графа строки правки уже другие (ни правка, ни откат не легли):
// before – их версия до правки, after – с правкой, обе поверх кода графа; у нового модуля «до» нет, а если граф его
// уже знает – с обеих сторон версия правки. Пути – выгрузки графа; done – «модуль (+N −M)», skipped – что не взято.
func (g *mcpGit) wholeFiles(dir string, rp *source.Repo, diffs []gitDiff) (map[string]string, map[string]string,
	[]string, []string, string) {
	exts, err := rp.Extensions()
	if err != nil {
		return nil, nil, nil, nil, "расширения конфигурации: " + err.Error()
	}
	before, after := map[string]string{}, map[string]string{}
	var done, skipped []string
	for _, d := range diffs {
		fs, err := parseDiff(d.text)
		if err != nil {
			return nil, nil, nil, nil, "дифф не разобран: " + err.Error()
		}
		for _, f := range fs {
			rel := f.path()
			path := d.edt + "/" + rel
			target, msg := diffTarget(rel, exts, d.root, rp.ExtRoot)
			if msg != "" {
				return nil, nil, nil, nil, msg
			}
			_, inGraph, err := rp.Fetch(target)
			if err != nil {
				return nil, nil, nil, nil, target + ": " + err.Error()
			}
			if !f.isNew && !inGraph {
				skipped = append(skipped, path+" (модуля нет в коде графа)")
				continue
			}
			text, err := g.run(dir, "show", d.rev+":"+path)
			if err != nil {
				return nil, nil, nil, nil, path + ": " + err.Error()
			}
			after[target] = text
			switch {
			case !f.isNew:
				if before[target], err = g.run(dir, "show", d.base+":"+path); err != nil {
					return nil, nil, nil, nil, path + ": " + err.Error()
				}
			case inGraph:
				before[target] = text
				skipped = append(skipped, path+" (новый модуль правки уже в коде графа – есть и «до»)")
				continue
			}
			plus, minus := 0, 0
			for _, h := range f.hunks {
				for _, l := range h.lines {
					switch l[0] {
					case '+':
						plus++
					case '-':
						minus++
					}
				}
			}
			done = append(done, target+" (+"+strconv.Itoa(plus)+" −"+strconv.Itoa(minus)+")")
		}
	}
	if len(done) == 0 {
		return nil, nil, nil, skipped, "в коде графа нет модулей правки"
	}
	return before, after, done, skipped, ""
}
