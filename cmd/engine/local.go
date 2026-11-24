// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт – нет (только Go): engine local – проверка ветки, сценарий объекта и отчёт об изменениях по git-репо выгрузки
// конфигурации на своей машине, одним файлом, без сервисов 1Yes. Работает через те же ручки, что /cfg/* (check_cfg.go):
// вместо клона из GitLab – свой голый репо-«вид» с alternates на объекты репо пользователя, его не трогает.
package main

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/config"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/par"
)

const localUsage = `engine local check    РЕПО [--branch ВЕТКА] [--main main] [--src КАТАЛОГ]
    ошибки, из-за которых 1С не скомпилирует, не загрузит или не исполнит правку ветки от main; код выхода 1 – найдены
engine local scenario РЕПО ОБЪЕКТ [--main main] [--src КАТАЛОГ] [--args JSON]
    сценарий объекта («Документ.Имя») на main: ход, решения, что код ставит в объект, движения
engine local report   РЕПО ОБЪЕКТ [--branch ВЕТКА] [--main main] [--src КАТАЛОГ] [--args JSON]
    что правка ветки меняет в сценарии объекта
engine local facts    РЕПО ОБЪЕКТ [--src КАТАЛОГ] [--state КАТАЛОГ] [--refresh] [--expected-sha SHA]
    карточка объекта в JSON по сохранённым файлам рабочей папки, включая правки до коммита
engine local form     РЕПО ОБЪЕКТ[.Форма] [--branch ВЕТКА] [--args JSON] [--out КАТАЛОГ]
    форма, как её увидит пользователь: дерево, скрытое и почему; картинка PNG и холст редактора «Формы» 1Yes – в
    --out (по умолчанию ~/.cache/engine/local/forms); с --branch – на правке ветки, что она поменяла, подсвечено
engine local explain  РЕПО ОБЪЕКТ[.Форма] --field ПОЛЕ[,ПОЛЕ] [--branch ВЕТКА] [--args JSON]
    откуда значение поля формы: шаги кода, реквизиты, константы, опции и регистры, от которых оно зависит
  РЕПО – git-репо выгрузки конфигурации в файлы (конфигуратор: «Выгрузить конфигурацию в файлы»): src/cf и
    src/cfe/<расширение>, или Configuration.xml в корне, или в каталоге --src
  --branch – по умолчанию текущая ветка; проверяются её коммиты от main, незакоммиченное – нет
  --main – основная ветка (конфигурация как есть), по умолчанию main, master, origin/main или origin/master
  --args – сценарий JSON: {"form", "existing", "write", "post", "data", "change", "press", "session_date", "fo", "assume"};
    у form – {"form", "existing", "data", "fo"}, у explain – и {"write", "post"}
  --profile ФАЙЛ – профиль базы (scenario, report, form, explain): JSON {"fo": {опция: bool}, "const": {имя: значение},
    "session": {имя: значение}, "at", "infobase"}, как его читает обработка «Подключение 1Yes»; значения базы, которых
    прогону не хватило, – в конце вывода`

// localToken – токен ручек /cfg внутри процесса: наружу ничего не слушается.
const localToken = "local"

// localOpts – разобранная командная строка.
type localOpts struct {
	cmd, repo, object, branch, main, src, args, profile, out, field string
	factsExpectedSHA, factsState                                    string
	refreshFacts                                                    bool
}

// localRepo – вид репо пользователя для ручек /cfg: id, адрес «GitLab» и ветка; fix – подмена коммитов вида на
// коммиты пользователя и путей src/cf на его каталог в тексте ответа (выгрузка не в src/cf).
type localRepo struct {
	id, url, branch              string
	mainName, mainRev, branchRev string
	fix                          *strings.Replacer
}

func localMain(argv []string) int {
	o, msg := localParse(argv)
	if msg != "" {
		return flowsFail(2, msg)
	}
	base.Ext = true // продукт: с поведением сверх оракула, как engine check
	par.GC()
	text, errs, err := localRun(filepath.Join(config.Home, "local"), o)
	if err != nil {
		return flowsFail(2, err.Error())
	}
	fmt.Println(text)
	if errs > 0 {
		return 1
	}
	return 0
}

func localParse(argv []string) (localOpts, string) {
	if len(argv) < 2 || strings.HasPrefix(argv[1], "-") {
		return localOpts{}, localUsage
	}
	o := localOpts{cmd: argv[0], repo: argv[1]}
	rest := argv[2:]
	switch o.cmd {
	case "check":
	case "scenario", "report", "form", "explain", "facts":
		if len(rest) == 0 || strings.HasPrefix(rest[0], "-") {
			return o, localUsage
		}
		o.object, rest = rest[0], rest[1:]
	default:
		return o, localUsage
	}
	fs := flag.NewFlagSet("local", flag.ContinueOnError)
	fs.StringVar(&o.branch, "branch", "", "")
	fs.StringVar(&o.main, "main", "", "")
	fs.StringVar(&o.src, "src", "", "")
	fs.StringVar(&o.args, "args", "", "")
	fs.StringVar(&o.profile, "profile", "", "")
	fs.StringVar(&o.out, "out", "", "")
	fs.StringVar(&o.field, "field", "", "")
	if o.cmd == "facts" {
		fs.StringVar(&o.factsExpectedSHA, "expected-sha", "", "")
		fs.StringVar(&o.factsState, "state", "", "")
		fs.BoolVar(&o.refreshFacts, "refresh", false, "")
	}
	fs.Usage = func() {}
	if err := fs.Parse(rest); err != nil || fs.NArg() > 0 || o.cmd == "check" && (o.args != "" || o.profile != "") ||
		o.cmd == "scenario" && o.branch != "" || o.out != "" && o.cmd != "form" ||
		(o.field != "") != (o.cmd == "explain") ||
		o.cmd == "facts" && (o.branch != "" || o.main != "" || o.args != "" || o.profile != "") {
		return o, localUsage
	}
	return o, ""
}

// localRun – команда целиком: вид репо в state, ручка /cfg, текст ответа; errs – ошибок проверки.
func localRun(state string, o localOpts) (string, int, error) {
	if o.cmd == "facts" {
		if o.factsState != "" {
			state = o.factsState
		}
		result, err := localObjectFacts(context.Background(), state, o.repo, o.src, o.object, o.refreshFacts, o.factsExpectedSHA)
		if err != nil {
			return "", 0, err
		}
		encoded, err := json.MarshalIndent(result, "", "  ")
		return string(encoded), 0, err
	}
	body := map[string]any{}
	if o.args != "" {
		if err := json.Unmarshal([]byte(o.args), &body); err != nil {
			return "", 0, fmt.Errorf("--args – объект JSON: %v", err)
		}
	}
	if o.profile != "" {
		p, err := localProfile(o.profile)
		if err != nil {
			return "", 0, err
		}
		body["profile"] = p
	}
	if o.field != "" {
		var fields []string
		for _, f := range strings.Split(o.field, ",") {
			if f = strings.TrimSpace(f); f != "" {
				fields = append(fields, f)
			}
		}
		body["field"] = fields
	}
	l, err := localOpen(state, o)
	if err != nil {
		return "", 0, err
	}
	s, err := localServer(state)
	if err != nil {
		return "", 0, err
	}
	body["repository_id"], body["git_url"], body["token"] = l.id, l.url, localToken
	if l.branch != "" {
		body["branch"] = l.branch
	}
	if o.object != "" {
		body["object"] = o.object
	}
	out, err := localCall(s, "POST", "/cfg/"+o.cmd, body)
	if err != nil {
		return "", 0, err
	}
	switch o.cmd {
	case "check":
		n, _ := out["errors"].(float64)
		return l.fix.Replace(out["text"].(string)), int(n), nil
	case "scenario", "explain":
		return l.fix.Replace(out["text"].(string)), 0, nil
	case "form":
		text, err := localFormFiles(o, state, out)
		return l.fix.Replace(text), 0, err
	}
	id, _ := out["id"].(string)
	for {
		j, _ := s.mcp.get(id)
		switch {
		case j == nil:
			return "", 0, errors.New("отчёт пропал")
		case j.State == "failed":
			return "", 0, errors.New(cfgJobError(j.Error))
		case j.State == "done":
			text, err := os.ReadFile(filepath.Join(s.mcp.dir, id+".md"))
			if err != nil {
				return "", 0, err
			}
			_ = os.Remove(filepath.Join(s.mcp.dir, id+".md"))
			_ = os.Remove(filepath.Join(s.mcp.dir, id+".json"))
			return l.fix.Replace(string(text)), 0, nil
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// localServer – сервис проверок в процессе: без пределов, токенов и GitLab.
func localServer(state string) (*checkServer, error) {
	m := &mcpServer{admin: localToken, scen: make(chan struct{}, 1), dir: filepath.Join(state, "reports"),
		keep: 24 * time.Hour, jobs: map[string]*mcpJob{}, limits: map[string]mcpLimits{},
		usage: map[string]map[string]*mcpUsage{}, defaults: mcpLimits{Scenarios: 1 << 30, Reports: 1 << 30, Open: 1 << 30}}
	if err := os.MkdirAll(m.dir, 0o750); err != nil {
		return nil, err
	}
	return &checkServer{parallel: make(chan struct{}, 1), procs: flowsProcs(),
		trimAt: uint64(max(envInt("ENGINE_CHECK_TRIM_MB", 1536), 1)) << 20, mcp: m,
		cfg: &cfgRepos{mcp: m, local: true, gitlab: "file://" + state + "/", dir: state, locks: map[string]*sync.Mutex{},
			git: make(chan struct{}, cfgGitParallel)}}, nil
}

// localCall – ручка сервиса без сети; отказ – ошибкой с его текстом.
func localCall(s *checkServer, method, path string, body any) (map[string]any, error) {
	b, _ := json.Marshal(body)
	req := httptest.NewRequest(method, path, strings.NewReader(string(b)))
	req.Header.Set("Authorization", "Bearer "+localToken)
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		return nil, fmt.Errorf("%s: %d %s", path, rec.Code, rec.Body.String())
	}
	if rec.Code != http.StatusOK {
		msg, _ := out["error"].(string)
		return nil, errors.New(msg)
	}
	return out, nil
}

// localGit – git в каталоге dir с входом stdin и окружением env; вывод без хвостовых пробелов.
func localGit(dir, stdin string, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(append(os.Environ(), "GIT_TERMINAL_PROMPT=0"), env...)
	cmd.Stdin = strings.NewReader(stdin)
	var out, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// localCommit – коммит вида с фиксированными автором и датой: одна выгрузка – один коммит, кеш исходников по коммиту
// переживает запуски.
var localCommit = []string{"GIT_AUTHOR_NAME=engine", "GIT_AUTHOR_EMAIL=engine@local", "GIT_AUTHOR_DATE=@0 +0000",
	"GIT_COMMITTER_NAME=engine", "GIT_COMMITTER_EMAIL=engine@local", "GIT_COMMITTER_DATE=@0 +0000"}

// localOpen – вид репо пользователя: голый репо в state с alternates на его объекты, в нём main и ветка. Выгрузка не в
// src/cf – коммиты вида с её деревом под src/cf: точка ответвления, main и ветка от неё.
func localOpen(state string, o localOpts) (*localRepo, error) {
	repo, err := filepath.Abs(o.repo)
	if err != nil {
		return nil, err
	}
	common, err := localGit(repo, "", nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return nil, fmt.Errorf("%s – не git-репо: %v", o.repo, err)
	}
	rev := func(ref string) string {
		r, _ := localGit(repo, "", nil, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
		return r
	}
	mainName := o.main
	if mainName == "" {
		// свежий клон держит основную ветку только как origin/main: своей main в нём нет, пока её не выгрузили
		mainName = "main"
		for _, name := range []string{"main", "master", "origin/main", "origin/master"} {
			if rev("refs/heads/"+name) != "" || strings.HasPrefix(name, "origin/") && rev("refs/remotes/"+name) != "" {
				mainName = name
				break
			}
		}
	}
	mainRev := rev(mainName)
	if mainRev == "" {
		return nil, fmt.Errorf("в репо нет ветки %s – укажите основную ветку: --main", mainName)
	}
	h := sha1.Sum([]byte(common))
	l := &localRepo{id: "l-" + hex.EncodeToString(h[:])[:10]}
	l.url = "file://" + state + "/" + l.id + ".git"
	var branchRev string
	if o.cmd == "check" || o.cmd == "report" || o.branch != "" { // форма и объяснение – на main, если ветку не назвали
		l.branch = o.branch
		if l.branch == "" {
			l.branch, _ = localGit(repo, "", nil, "symbolic-ref", "--short", "-q", "HEAD")
			if l.branch == "" {
				return nil, errors.New("HEAD не на ветке – укажите ветку с правкой: --branch")
			}
			if st, _ := localGit(repo, "", nil, "status", "--porcelain", "-uno"); st != "" {
				fmt.Fprintf(os.Stderr, "незакоммиченные правки не проверяются – проверяется ветка %s как в последнем коммите\n",
					l.branch)
			}
		}
		if branchRev = rev(l.branch); branchRev == "" {
			return nil, fmt.Errorf("в репо нет ветки «%s»", l.branch)
		}
		if l.branch == mainName || branchRev == mainRev {
			return nil, fmt.Errorf("ветка «%s» – это %s; проверяется ветка с правкой от %s (--branch)", l.branch,
				mainName, mainName)
		}
	}
	src := strings.Trim(filepath.ToSlash(o.src), "/")
	native := src == "" && localHas(repo, mainRev, "src/cf/Configuration.xml")
	if !native && !localHas(repo, mainRev, strings.TrimPrefix(src+"/Configuration.xml", "/")) {
		where := "корне"
		if src != "" {
			where = src
		}
		return nil, fmt.Errorf("в %s нет выгрузки конфигурации: ни src/cf/Configuration.xml, ни Configuration.xml в %s – "+
			"каталог выгрузки укажите --src", mainName, where)
	}
	view := filepath.Join(state, l.id+".git")
	if _, err := os.Stat(filepath.Join(view, "HEAD")); err != nil {
		if err := os.MkdirAll(state, 0o750); err != nil {
			return nil, err
		}
		_ = os.RemoveAll(view)
		if _, err := localGit(state, "", nil, "init", "-q", "--bare", view); err != nil {
			return nil, err
		}
	}
	alt := filepath.Join(view, "objects", "info", "alternates")
	if err := os.WriteFile(alt, []byte(common+"/objects\n"), 0o640); err != nil {
		return nil, err
	}
	mainView, branchView := mainRev, branchRev
	pairs := []string{}
	if !native {
		wrap := func(commit, parent string) (string, error) {
			tree, err := localGit(repo, "", nil, "rev-parse", commit+":"+src)
			if err != nil {
				return "", err
			}
			for _, name := range []string{"cf", "src"} {
				if tree, err = localGit(view, "040000 tree "+tree+"\t"+name+"\n", nil, "mktree"); err != nil {
					return "", err
				}
			}
			args := []string{"commit-tree", tree, "-m", "выгрузка " + commit}
			if parent != "" {
				args = append(args, "-p", parent)
			}
			return localGit(view, "", localCommit, args...)
		}
		baseRev := mainRev
		if branchRev != "" {
			if baseRev, err = localGit(repo, "", nil, "merge-base", branchRev, mainRev); err != nil {
				return nil, fmt.Errorf("у ветки «%s» нет общей истории с %s", l.branch, mainName)
			}
		}
		baseView, err := wrap(baseRev, "")
		if err != nil {
			return nil, err
		}
		mainView = baseView
		if mainRev != baseRev {
			if mainView, err = wrap(mainRev, baseView); err != nil {
				return nil, err
			}
		}
		pairs = append(pairs, baseView[:12], baseRev[:12], mainView[:12], mainRev[:12])
		if branchRev != "" {
			if branchView, err = wrap(branchRev, baseView); err != nil {
				return nil, err
			}
			pairs = append(pairs, branchView[:12], branchRev[:12])
		}
		pairs = append(pairs, "src/cf/", strings.TrimPrefix(src+"/", "/"))
	}
	// в виде – только main и ветка: прежние ссылки могли остаться на объекты, которых в репо пользователя уже нет
	refs, _ := localGit(view, "", nil, "for-each-ref", "--format=%(refname)", "refs/heads/")
	for _, ref := range strings.Fields(refs) {
		if _, err := localGit(view, "", nil, "update-ref", "-d", ref); err != nil {
			return nil, err
		}
	}
	if _, err := localGit(view, "", nil, "update-ref", "refs/heads/main", mainView); err != nil {
		return nil, err
	}
	if branchView != "" {
		if _, err := localGit(view, "", nil, "update-ref", "refs/heads/"+l.branch, branchView); err != nil {
			return nil, err
		}
	}
	l.mainName, l.mainRev, l.branchRev = mainName, mainRev, branchRev
	l.fix = strings.NewReplacer(pairs...)
	return l, nil
}

// localHas – есть ли файл path в коммите.
func localHas(repo, commit, path string) bool {
	_, err := localGit(repo, "", nil, "cat-file", "-e", commit+":"+path)
	return err == nil
}

// localProfile – профиль базы из файла: JSON {"fo", "const", "session", "at", "infobase"}; лишнее поле – отказ (опечатка
// в имени иначе молча оставила бы прогон без значений базы).
func localProfile(path string) (*checkProfile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("--profile: %v", err)
	}
	p := &checkProfile{}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	if err := d.Decode(p); err != nil {
		return nil, fmt.Errorf("--profile %s – JSON {\"fo\", \"const\", \"session\", \"at\", \"infobase\"}: %v", path, err)
	}
	if len(p.FO) == 0 || string(p.FO) == "null" {
		p.FO = json.RawMessage("{}")
	}
	if msg := p.parse(); msg != "" {
		return nil, fmt.Errorf("--profile %s: %s", path, msg)
	}
	return p, nil
}

// localFormFiles – картинка и холст формы в каталог --out (по умолчанию state/forms); текст – с путями к ним.
func localFormFiles(o localOpts, state string, out map[string]any) (string, error) {
	dir := o.out
	if dir == "" {
		dir = filepath.Join(state, "forms")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	name := strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(o.object)
	if o.branch != "" {
		name += "@" + strings.NewReplacer("/", "_", "\\", "_").Replace(o.branch)
	}
	png, err := base64.StdEncoding.DecodeString(fmt.Sprint(out["png"]))
	if err != nil {
		return "", err
	}
	canvas, err := json.Marshal(out["canvas"])
	if err != nil {
		return "", err
	}
	pngPath, canvasPath := filepath.Join(dir, name+".png"), filepath.Join(dir, name+".json")
	if err := os.WriteFile(pngPath, png, 0o640); err != nil {
		return "", err
	}
	if err := os.WriteFile(canvasPath, canvas, 0o640); err != nil {
		return "", err
	}
	return fmt.Sprint(out["text"]) + "\n\nКартинка: " + pngPath + "\nХолст редактора «Формы» 1Yes: " + canvasPath, nil
}
