// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/cli.py
//
// Инструменты генерации прототипов форм 1С для редактора «Формы» 1Yes (для локального агента): engine forms <команда>.
// Ядро команды – здесь (CLI), cmd/engine – только вызов. Конфигурация открывается OpenRepo (стенд подменяет её
// корпусом), холсты и спецификации – в config.Lab на момент вызова.
package forms

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/1yes-pro/engine/internal/config"
	"github.com/1yes-pro/engine/internal/core/fonts"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
	"github.com/1yes-pro/engine/internal/reference"
)

// CLIUsage – описание команд (docstring модуля Python).
const CLIUsage = `Инструменты генерации прототипов форм 1С для редактора «Формы» 1Yes (для локального агента).

  engine forms find   "<слова>"            --repo R [--type Document]   поиск объектов (имя и синоним из графа)
  engine forms object Документ.Имя         --repo R                     реквизиты, ТЧ, формы со сводкой
  engine forms asis   Документ.Имя[.Форма] --repo R [--fo О=0,...] [--data Р=з,...] [--existing] [--rights full]   форма
                                                                              «как есть»: дерево + FormSpec JSON + параметры
                  ... --shot <каталог прогона form-shot>/<режим>           с параметрами эталона: опции базы, права, режим,
                                                                              данные полей, ширина кадра
  engine forms quick  Документ.Имя[.Форма] --repo R [--fo О=0,...] [--data Р=з,...] [--existing] [--rights ...] [--name N]
                                                                              на холст
  engine forms src    CommonModules/Имя/Ext/Module.bsl --repo R [--grep X]  прочитать файл выгрузки (код, XML)
  engine forms profile --repo R [--set О=0,... [--note ...]]               значения опций конфигурации; правка профиля
  engine forms build  <холст.spec.json> [--name N] [--force]           собрать холст → проверить → PNG → лаборатория
  engine forms build  - --name N [--force] < холст.spec.json          то же, спецификация из stdin
  engine forms inputs <холст> [--form N] [--all]                        параметры формы: что код прочитал при открытии
  engine forms shot   <каталог кадров form-shot> [режим ...]              эталон: структура формы + место элементов на кадрах
  engine forms compare <каталог прогона>/<режим> --repo R               сверка «как есть» с эталоном: видимость, тексты,
                                                                              раскладка; картинка «редактор | кадр 1С»
  engine forms logic  Документ.Имя[.Форма] --repo R [--data Р=з,...] [--existing] [--write] [--json F] [--journal F]
  engine forms look   Документ.Имя[.Форма] --repo R [--write] [--change ...] --out F  выжимка агенту
  engine forms look-react <выжимка> --repo R --fields П1,П2 | --question "..."   реакции полей в готовую выжимку
  engine forms explain Документ.Имя[.Форма] --repo R [--field П] [--from-journal F]   почему у поля такое значение
  engine forms validate <холст.json> | render <холст.json> [-o png] | list

R – repository_id конфигурации в продукте (repo-config, контур TEST).`

// имя холста – как его принимает сервис
var cliName = pyre.MustCompile(`^[\w.-]+$`, pyre.U)

// cliExit – sys.exit: код и текст в stderr (nil – без текста).
type cliExit struct {
	code int
	msg  *string
}

func cliDie(msg string) { panic(&cliExit{1, &msg}) }

// cliOpt – параметр подкоманды: v – значение, i – целое, f – флажок, ? – значение или const «*».
type cliOpt struct {
	name, dest string
	kind       byte
}

type cliSub struct {
	pos      []string // позиционные; последний с «*» – список (nargs="*")
	opts     []cliOpt
	required []string
	repo     bool
	fn       func(c *cliRun, a *cliArgs)
}

type cliArgs struct {
	val  map[string]string
	set  map[string]bool
	list []string
}

func (a *cliArgs) s(k string) string { return a.val[k] }
func (a *cliArgs) has(k string) bool { return a.set[k] }
func (a *cliArgs) flag(k string) bool {
	return a.set[k] && a.val[k] == "\x00true"
}
func (a *cliArgs) int(k string) int {
	n, _ := strconv.Atoi(a.val[k])
	return n
}

// cliRun – окружение команды: вывод и ввод.
type cliRun struct {
	out   *bufio.Writer
	stdin io.Reader
}

func (c *cliRun) p(s string) { fmt.Fprintln(c.out, s) }

var cliRepoOpts = []cliOpt{{"--repo", "repo", 'v'}, {"--refresh", "refresh", 'f'}}

var cliScenario = []cliOpt{{"--form", "form", 'v'}, {"--fo", "fo", 'v'}, {"--data", "data", 'v'},
	{"--existing", "existing", 'f'}, {"--rights", "rights", 'v'}}

func cliSubs() map[string]*cliSub {
	sc := func(more ...cliOpt) []cliOpt { return append(append([]cliOpt{}, cliScenario...), more...) }
	return map[string]*cliSub{
		"find": {pos: []string{"query"}, repo: true, opts: []cliOpt{{"--type", "type", 'v'}, {"--limit", "limit", 'i'},
			{"--synonyms", "synonyms", 'i'}}, fn: cmdFind},
		"object": {pos: []string{"object"}, repo: true, fn: cmdObject},
		"asis": {pos: []string{"object"}, repo: true, opts: sc(cliOpt{"--shot", "shot", 'v'},
			cliOpt{"--output", "output", 'v'}, cliOpt{"-o", "output", 'v'}), fn: cmdAsis},
		"quick": {pos: []string{"object"}, repo: true, opts: sc(cliOpt{"--shot", "shot", 'v'}, cliOpt{"--name", "name", 'v'},
			cliOpt{"--force", "force", 'f'}, cliOpt{"--no-png", "no_png", 'f'}), fn: cmdQuick},
		"logic": {pos: []string{"object"}, repo: true, opts: sc(cliOpt{"--write", "write", 'f'},
			cliOpt{"--post", "post", 'f'}, cliOpt{"--change", "change", 'v'}, cliOpt{"--sample", "sample", 'f'},
			cliOpt{"--json", "json", 'v'}, cliOpt{"--journal", "journal", 'v'}), fn: cmdLogic},
		"look": {pos: []string{"object"}, repo: true, opts: sc(cliOpt{"--write", "write", 'f'},
			cliOpt{"--post", "post", 'f'}, cliOpt{"--react", "react", '?'}, cliOpt{"--change", "change", 'v'},
			cliOpt{"--out", "out", 'v'}), required: []string{"out"}, fn: cmdLook},
		"look-react": {pos: []string{"file"}, repo: true, opts: []cliOpt{{"--fields", "fields", 'v'},
			{"--question", "question", 'v'}, {"--fo", "fo", 'v'}, {"--out", "out", 'v'}}, fn: cmdLookReact},
		"explain": {pos: []string{"object"}, repo: true, opts: sc(cliOpt{"--write", "write", 'f'},
			cliOpt{"--post", "post", 'f'}, cliOpt{"--change", "change", 'v'}, cliOpt{"--sample", "sample", 'f'},
			cliOpt{"--field", "field", 'v'}, cliOpt{"--from-journal", "from_journal", 'v'},
			cliOpt{"--json", "json", 'v'}, cliOpt{"--journal", "journal", 'v'}), fn: cmdExplain},
		"profile": {repo: true, opts: []cliOpt{{"--set", "set", 'v'}, {"--session", "session", 'v'},
			{"--note", "note", 'v'}}, fn: cmdProfile},
		"src": {pos: []string{"path"}, repo: true, opts: []cliOpt{{"--grep", "grep", 'v'}, {"--start", "start", 'i'},
			{"--lines", "lines", 'i'}}, fn: cmdSrc},
		"build": {pos: []string{"spec"}, opts: []cliOpt{{"--name", "name", 'v'}, {"--force", "force", 'f'},
			{"--refresh", "refresh", 'f'}, {"--no-png", "no_png", 'f'}}, fn: cmdBuild},
		"inputs": {pos: []string{"canvas"}, opts: []cliOpt{{"--form", "form", 'i'}, {"--all", "all", 'f'}},
			fn: cmdInputs},
		"validate": {pos: []string{"canvas"}, fn: cmdValidate},
		"render": {pos: []string{"canvas"}, opts: []cliOpt{{"--output", "output", 'v'}, {"-o", "output", 'v'}},
			fn: cmdRender},
		"shot": {pos: []string{"dir", "modes*"}, fn: cmdShot},
		"compare": {pos: []string{"ref"}, repo: true, opts: []cliOpt{{"--no-png", "no_png", 'f'}, {"--lab", "lab", 'v'},
			{"--limit", "limit", 'i'}, {"--params", "params", 'v'}}, fn: cmdCompare},
		"list": {fn: cmdList},
	}
}

var cliDefaults = map[string]map[string]string{
	"find":    {"limit": "15", "synonyms": "8"},
	"src":     {"start": "1", "lines": "200"},
	"compare": {"limit": "0", "lab": "http://localhost:5190"},
}

// cliParse – argparse подкоманды: параметры в любом месте, «--имя=значение»; ошибка – текст (код 2).
func cliParse(name string, sub *cliSub, argv []string) (*cliArgs, string) {
	a := &cliArgs{val: map[string]string{}, set: map[string]bool{}}
	for k, v := range cliDefaults[name] {
		a.val[k] = v
	}
	opts := sub.opts
	if sub.repo {
		opts = append(append([]cliOpt{}, opts...), cliRepoOpts...)
	}
	var pos []string
	for i := 0; i < len(argv); i++ {
		x := argv[i]
		if len(x) < 2 || x[0] != '-' || x == "--" {
			pos = append(pos, x)
			continue
		}
		key, val, eq := strings.Cut(x, "=")
		var o *cliOpt
		for j := range opts {
			if opts[j].name == key {
				o = &opts[j]
			}
		}
		if o == nil {
			if _, err := strconv.ParseFloat(x, 64); err == nil {
				pos = append(pos, x)
				continue
			}
			return nil, "unrecognized arguments: " + x
		}
		switch o.kind {
		case 'f':
			if eq {
				return nil, "argument " + o.name + ": ignored explicit argument '" + val + "'"
			}
			a.val[o.dest], a.set[o.dest] = "\x00true", true
			continue
		case '?':
			if !eq {
				if i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "-") {
					val = argv[i+1]
					i++
				} else {
					val = "*"
				}
			}
		default:
			if !eq {
				if i+1 >= len(argv) {
					return nil, "argument " + o.name + ": expected one argument"
				}
				val = argv[i+1]
				i++
			}
			if o.kind == 'i' {
				if _, err := strconv.Atoi(strings.TrimSpace(val)); err != nil {
					return nil, "argument " + o.name + ": invalid int value: '" + val + "'"
				}
				val = strings.TrimSpace(val)
			}
		}
		a.val[o.dest], a.set[o.dest] = val, true
	}
	for i, p := range sub.pos {
		if strings.HasSuffix(p, "*") {
			a.list = append([]string{}, pos[min(i, len(pos)):]...)
			pos = pos[:min(i, len(pos))]
			break
		}
		if i >= len(pos) {
			return nil, "the following arguments are required: " + p
		}
		a.val[p], a.set[p] = pos[i], true
	}
	if n := len(sub.pos); n > 0 && !strings.HasSuffix(sub.pos[n-1], "*") && len(pos) > n || n == 0 && len(pos) > 0 {
		return nil, "unrecognized arguments: " + strings.Join(pos[n:], " ")
	}
	for _, r := range sub.required {
		if !a.set[r] {
			return nil, "the following arguments are required: --" + r
		}
	}
	return a, ""
}

// CLI – main: engine forms <команда> ...; → код выхода (sys.exit). Необработанное исключение Python – «Traceback» и
// последняя строка трассировки в stderr, код 1.
func CLI(argv []string, stdin io.Reader, stdout, stderr io.Writer) (code int) {
	w := bufio.NewWriter(stdout)
	defer w.Flush()
	subs := cliSubs()
	if len(argv) == 0 || subs[argv[0]] == nil {
		fmt.Fprintln(stderr, CLIUsage)
		if len(argv) == 0 {
			fmt.Fprintln(stderr, "engine forms: error: the following arguments are required: cmd")
		} else {
			fmt.Fprintf(stderr, "engine forms: error: argument cmd: invalid choice: '%s'\n", argv[0])
		}
		return 2
	}
	sub := subs[argv[0]]
	a, err := cliParse(argv[0], sub, argv[1:])
	if err != "" {
		fmt.Fprintf(stderr, "engine forms %s: error: %s\n", argv[0], err)
		return 2
	}
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		w.Flush()
		switch x := r.(type) {
		case *cliExit:
			if x.msg != nil {
				fmt.Fprintln(stderr, *x.msg)
			}
			code = x.code
		case *py.Exc:
			if x.Type == "SourceError" {
				fmt.Fprintln(stderr, x.Msg)
			} else {
				fmt.Fprintf(stderr, "Traceback (most recent call last):\n%s\n", x.Error())
			}
			code = 1
		default:
			panic(r)
		}
	}()
	sub.fn(&cliRun{out: w, stdin: stdin}, a)
	return 0
}

// ---------- помощники ----------

func cliRepo(a *cliArgs) *source.Repo {
	name := a.s("repo")
	if name == "" {
		name = os.Getenv("FORMS_REPO")
	}
	if name == "" {
		cliDie("укажите --repo (repository_id конфигурации в продукте) или FORMS_REPO")
	}
	return must(OpenRepo(name, a.flag("refresh")))
}

func cliRepoName(a *cliArgs) string {
	name := a.s("repo")
	if name == "" {
		name = os.Getenv("FORMS_REPO")
	}
	if name == "" {
		cliDie("укажите --repo")
	}
	return name
}

// cliParseObject – parse_object: ошибка – SourceError.
func cliParseObject(ref string) (string, string, string) {
	t, name, form, err := source.ParseObject(ref)
	if err != nil {
		raise(err)
	}
	f := ""
	if form != nil {
		f = *form
	}
	return t, name, f
}

// cliFo – _fo: «Опция=0,Другая=1» → {"Опция": False, "Другая": True}.
func cliFo(text string) D {
	out := newD()
	for _, part := range strings.Split(text, ",") {
		if k, v, ok := strings.Cut(part, "="); ok {
			out.Set(py.Strip(k), !strIn(py.Lower(py.Strip(v)), []string{"0", "false", "нет", "выкл", "off"}))
		}
	}
	return out
}

// cliData – _data: «Реквизит=значение,Другой=1» → {"Реквизит": "значение", "Другой": "1"}.
func cliData(text string) D {
	out := newD()
	for _, part := range strings.Split(text, ",") {
		if k, v, ok := strings.Cut(part, "="); ok {
			out.Set(py.Strip(k), py.Strip(v))
		}
	}
	return out
}

// cliChanges – _changes: «Поле=значение,Другое=заполнено» → [[поле, значение]] по порядку.
func cliChanges(text string) L {
	out := newL()
	for _, part := range strings.Split(text, ",") {
		if k, v, ok := strings.Cut(part, "="); ok {
			out.Append(newL(py.Strip(k), py.Strip(v)))
		}
	}
	return out
}

// cliRights – _rights: «full» | «readonly» | «роль:Имя=1,право:...=0» → допущения о правах.
func cliRights(text string) D {
	out := newD()
	for _, part := range strings.Split(text, ",") {
		part = py.Strip(part)
		if part == "" {
			continue
		}
		if k, v, ok := strings.Cut(part, "="); ok {
			out.Set(py.Lower(py.Strip(k)), !strIn(py.Lower(py.Strip(v)), []string{"0", "false", "нет", "ложь"}))
			continue
		}
		preset := map[string]string{"полные": "full", "full": "full", "чтение": "readonly",
			"readonly": "readonly"}[py.Lower(part)]
		if preset == "" {
			cliDie("--rights: «" + part + "» – ожидается full, readonly или проверка=0/1")
		}
		out.Set("*", preset)
	}
	return out
}

func cliExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// cliShot – _shot: путь эталона form-shot для холста; «latest» раскрывается в каталог прогона (иначе новый прогон тихо
// сменит параметры холста). Корень у Python – рабочая копия engine; у Go – текущий каталог (от него путь и читается).
func cliShot(path string) string {
	mode := strings.TrimSuffix(filepath.Base(path), ".elements.json")
	d := resolvePath(filepath.Dir(path))
	if ref := filepath.Join(d, mode+".elements.json"); !cliExists(ref) {
		cliDie("--shot: нет эталона " + ref)
	}
	if wd, err := os.Getwd(); err == nil {
		root := resolvePath(wd)
		if rel, err := filepath.Rel(root, d); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
			return filepath.Join(rel, mode)
		}
	}
	return filepath.Join(d, mode)
}

// withSuffix – Path.with_suffix: замена последнего расширения имени (у «.имя» расширения нет).
func withSuffix(p, suf string) string {
	dir, name := filepath.Split(p)
	if i := strings.LastIndexByte(name, '.'); i > 0 && i < len(name)-1 {
		name = name[:i]
	}
	return dir + name + suf
}

// cliStem – Path.stem.
func cliStem(p string) string {
	name := filepath.Base(p)
	if i := strings.LastIndexByte(name, '.'); i > 0 && i < len(name)-1 {
		return name[:i]
	}
	return name
}

func cliMkdir(p string) {
	if err := os.MkdirAll(p, 0o755); err != nil {
		raise(err)
	}
}

func cliWrite(p string, b []byte) {
	if err := os.WriteFile(p, b, 0o644); err != nil {
		raise(err)
	}
}

func cliRead(p string) []byte {
	b, err := os.ReadFile(p)
	if err != nil {
		raise(err)
	}
	return b
}

func cliPrintInputs(c *cliRun, inp D) {
	c.p("\n  параметры формы: " + Summary(inp))
	var forked []string
	for _, k := range []string{"attrs", "params", "rights", "consts"} {
		for _, r := range items(get(inp, k)) {
			if truthy(get(r, "forked")) {
				forked = append(forked, pyStr(or(get(r, "path"), idx(r, "name"))))
			}
		}
	}
	if len(forked) > 0 {
		s := "  решают ветки по неизвестному значению – задай в data/rights: " + strings.Join(forked[:min(12, len(forked))],
			", ")
		if len(forked) > 12 {
			s += " и ещё " + itoa(len(forked)-12)
		}
		c.p(s)
	}
}

// cliScenarioF – сценарий формы из параметров: base, form, data, existing, rights (порядок ключей – как у Python).
func cliScenarioF(a *cliArgs) D {
	f := newD("base", a.s("object"))
	if a.s("form") != "" {
		f.Set("form", a.s("form"))
	}
	if a.s("data") != "" {
		f.Set("data", cliData(a.s("data")))
	}
	if a.flag("existing") {
		f.Set("existing", true)
	}
	if a.s("rights") != "" {
		f.Set("rights", cliRights(a.s("rights")))
	}
	return f
}

// ---------- команды ----------

func cmdFind(c *cliRun, a *cliArgs) {
	repo := cliRepo(a)
	var types []string
	if a.s("type") != "" {
		for _, t := range strings.Split(a.s("type"), ",") {
			types = append(types, py.Strip(t))
		}
	}
	hits := must(source.FindObjects(repo, a.s("query"), types, a.int("limit")))
	if len(hits) == 0 {
		c.p("ничего не найдено – попробуйте другие слова (имена или синонимы объектов, без окончаний)")
	}
	synonyms := must(repo.Synonyms())
	for i, h := range hits {
		syn, _ := synonyms.Get(h)
		if syn == "" && i < a.int("synonyms") {
			if xml, ok, err := repo.ObjectXML(h.Type, h.Name); err != nil {
				raise(err)
			} else if ok && xml != "" {
				syn = must(meta.LoadMeta(xml)).Synonym
			}
		}
		s := h.Type + "." + h.Name
		if syn != "" {
			s += "  «" + syn + "»"
		}
		c.p(s)
	}
}

func cmdObject(c *cliRun, a *cliArgs) {
	repo := cliRepo(a)
	t, name, _ := cliParseObject(a.s("object"))
	xml, ok := must2(repo.ObjectXML(t, name))
	if !ok {
		cliDie(t + "." + name + " не найден в исходниках")
	}
	ext := must(repo.ObjectXMLExt(t, name))
	m := must(meta.MergeMeta(must(meta.LoadMeta(xml)), ext))
	var exts []string
	for _, e := range ext {
		exts = append(exts, e.Ext)
	}
	s := DescribeObject(m)
	if len(exts) > 0 {
		s += "\n  расширения объекта: " + strings.Join(exts, ", ")
	}
	c.p(s)
	if len(m.Forms) > 0 {
		c.p("  сводка форм:")
	}
	defaults := map[string]bool{}
	if m.Defaults != nil {
		for _, v := range m.Defaults.All() {
			defaults[v] = true
		}
	}
	for _, f := range m.Forms {
		fx, origin, ok := must3(repo.FormXML(t, name, f))
		if !ok {
			c.p("    " + f + ": нет Form.xml (обычная форма?)")
			continue
		}
		sm := SummarizeForm(fx, m)
		mark := ""
		if defaults[f] {
			mark += " [по умолчанию]"
		}
		if origin != "конфигурация" {
			mark += " [" + origin + "]"
		}
		tables := strings.Join(strsOf(idx(sm, "tables")), ", ")
		if tables == "" {
			tables = "\u2014"
		}
		line := "    " + f + mark + ": полей " + pyStr(idx(sm, "fields")) + ", таблицы: " + tables
		if truthy(idx(sm, "pages")) {
			line += ", вкладки: " + strings.Join(strsOf(idx(sm, "pages")), ", ")
		}
		c.p(line)
	}
}

func cmdAsis(c *cliRun, a *cliArgs) {
	repoName := cliRepoName(a)
	_, name, form := cliParseObject(a.s("object"))
	inp := newD()
	f := cliScenarioF(a)
	if a.s("shot") != "" {
		f.Set("shot", cliShot(a.s("shot")))
	}
	var spec D
	var hints []string
	cliValueErr(func() { spec, hints = ResolveBase(f, repoName, a.flag("refresh"), cliFo(a.s("fo")), inp, nil) })
	if a.s("form") != "" {
		form = a.s("form")
	} else if form == "" {
		form = "форма"
	}
	asis := filepath.Join(config.Lab, "asis")
	cliMkdir(asis)
	out := a.s("output")
	if out == "" {
		n := name + "." + form
		if a.flag("existing") {
			n += ".existing"
		}
		if a.s("shot") != "" {
			n += ".shot-" + filepath.Base(a.s("shot"))
		}
		out = filepath.Join(asis, n+".json")
	}
	cliWrite(out, []byte(dumpsUI(spec, 1)))
	c.p(Outline(spec))
	if len(hints) > 0 {
		c.p("\n  ⚠ сборка и код формы:")
		for _, h := range hints[:min(20, len(hints))] {
			c.p("    " + h)
		}
	}
	cliPrintInputs(c, inp)
	for _, line := range Listing(inp, 8) {
		c.p("    " + line)
	}
	c.p("\nFormSpec: " + out)
}

// cliValueErr – try: ... except ValueError as e: sys.exit(str(e)).
func cliValueErr(fn func()) {
	if e := py.Catch(fn); e != nil {
		if e.Type == "ValueError" {
			cliDie(e.Msg)
		}
		panic(e)
	}
}

// cliRunErr – except logic.NotRun: «Прогон не дошёл: ...»; except ValueError: текст.
func cliRunErr(fn func()) {
	if e := py.Catch(fn); e != nil {
		switch e.Type {
		case NotRun:
			cliDie("Прогон не дошёл: " + e.Msg)
		case "ValueError":
			cliDie(e.Msg)
		}
		panic(e)
	}
}

// cliWriteF – _write: --write – «Записать» после открытия, --post – «Провести».
func cliWriteF(f D, a *cliArgs) {
	if a.flag("post") {
		f.Set("write", "post")
	} else if a.flag("write") {
		f.Set("write", true)
	}
}

func cliJSONFile(p string, data any, indent bool) {
	cliMkdir(filepath.Dir(p))
	if indent {
		cliWrite(p, []byte(dumpsUI(data, 1)))
	} else {
		cliWrite(p, []byte(dumpsU(data)))
	}
}

func cmdLogic(c *cliRun, a *cliArgs) {
	repoName := cliRepoName(a)
	f := cliScenarioF(a)
	cliWriteF(f, a)
	if a.s("change") != "" {
		f.Set("change", cliChanges(a.s("change")))
	}
	if a.flag("sample") {
		f.Set("sample", true)
	}
	var summary, journal, result D
	cliRunErr(func() { summary, journal, result = LogicRun(repoName, f, cliFo(a.s("fo"))) })
	if p := a.s("json"); p != "" {
		cliJSONFile(p, newD("summary", summary, "result", result), true)
	}
	if p := a.s("journal"); p != "" {
		cliJSONFile(p, journal, false)
	}
	c.p(RenderSummary(summary, nil))
}

func cmdLook(c *cliRun, a *cliArgs) {
	repoName := cliRepoName(a)
	f := cliScenarioF(a)
	if a.flag("write") {
		f.Set("write", true)
	}
	if a.flag("post") {
		f.Set("post", true)
	}
	if a.has("react") {
		if a.s("react") == "*" {
			f.Set("react", true)
		} else {
			l := newL()
			for _, x := range strings.Split(a.s("react"), ",") {
				if py.Strip(x) != "" {
					l.Append(py.Strip(x))
				}
			}
			f.Set("react", l)
		}
	}
	if a.s("change") != "" {
		f.Set("change", cliChanges(a.s("change")))
	}
	var out D
	cliValueErr(func() { out = LookBuild(repoName, f, cliFo(a.s("fo"))) })
	cliMkdir(filepath.Dir(a.s("out")))
	cliWrite(a.s("out"), []byte(dumpsU(out)))
	c.p(fmt.Sprintf("%s: элементов %d, реквизитов %d, опций %d, событий %d, процедур %d", a.s("out"),
		pyLen(idx(out, "elements")), pyLen(idx(out, "attrs")), pyLen(idx(out, "options")), pyLen(idx(out, "events")),
		pyLen(idx(out, "procs"))))
}

func cliGunzip(b []byte) []byte {
	r, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		raise(err)
	}
	out, err := io.ReadAll(r)
	if err != nil {
		raise(err)
	}
	return out
}

func cliGzip(b []byte) []byte {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	_, _ = w.Write(b)
	_ = w.Close()
	return buf.Bytes()
}

func cmdLookReact(c *cliRun, a *cliArgs) {
	repoName := cliRepoName(a)
	file := a.s("file")
	raw := cliRead(file)
	if strings.HasSuffix(file, ".gz") {
		raw = cliGunzip(raw)
	}
	lk := asD(mustLoads(string(raw)))
	sc := orD(get(lk, "scenario"))
	var fields []any
	for _, x := range strings.Split(a.s("fields"), ",") {
		if py.Strip(x) != "" {
			fields = append(fields, py.Strip(x))
		}
	}
	if len(fields) == 0 && a.s("question") != "" {
		for _, x := range ReactWanted(lk, a.s("question")) {
			fields = append(fields, x)
		}
	}
	if len(fields) == 0 {
		cliDie("полей для реакций нет: укажите --fields или вопрос с изменением поля (--question)")
	}
	if !truthy(get(sc, "write")) {
		cliDie("реакции – у записанного: выжимка без «Записать» (--write)")
	}
	f := newD("base", idx(sc, "object"))
	if truthy(get(sc, "form")) {
		f.Set("form", idx(sc, "form"))
	}
	f.Set("write", true)
	if truthy(get(sc, "data")) {
		f.Set("data", idx(sc, "data"))
	}
	if truthy(get(sc, "change")) {
		f.Set("change", idx(sc, "change"))
	}
	if !truthy(getOr(sc, "new", true)) {
		f.Set("existing", true)
	}
	before := pyLen(or(get(lk, "events"), newL()))
	LookAddReact(lk, repoName, f, cliFo(a.s("fo")), fields, 0)
	out := a.s("out")
	if out == "" {
		out = file
	}
	data := []byte(dumpsU(lk))
	if strings.HasSuffix(out, ".gz") {
		data = cliGzip(data)
	}
	cliWrite(out, data)
	var added []string
	evs := items(idx(lk, "events"))
	for _, e := range evs[min(before, len(evs)):] {
		if truthy(get(e, "field")) {
			added = append(added, pyStr(idx(idx(e, "field"), "element")))
		}
	}
	s := out + ": поля " + strings.Join(strsOf(lOf(fields)), ", ") + " – добавлено реакций " + itoa(len(added))
	if len(added) > 0 {
		s += " (" + strings.Join(added, ", ") + ")"
	} else {
		s += " (уже были или не исполнены); " + pyStr(get(idx(lk, "scenario"), "react"))
	}
	c.p(s)
}

func cmdExplain(c *cliRun, a *cliArgs) {
	repoName := cliRepoName(a)
	f := cliScenarioF(a)
	cliWriteF(f, a)
	if a.s("change") != "" {
		f.Set("change", cliChanges(a.s("change")))
	}
	if a.flag("sample") {
		f.Set("sample", true)
	}
	var journal D
	if p := a.s("from_journal"); p != "" {
		raw := cliRead(p)
		if filepath.Ext(p) == ".gz" {
			raw = cliGunzip(raw)
		}
		journal = asD(mustLoads(string(raw)))
	}
	var fields []string
	if a.s("field") != "" {
		fields = []string{}
		for _, x := range strings.Split(a.s("field"), ",") {
			if py.Strip(x) != "" {
				fields = append(fields, py.Strip(x))
			}
		}
	}
	var out D
	cliRunErr(func() { out, journal = ExplainScenario(repoName, f, cliFo(a.s("fo")), fields, journal) })
	if p := a.s("json"); p != "" {
		cliJSONFile(p, out, true)
	}
	if p := a.s("journal"); p != "" {
		cliJSONFile(p, journal, false)
	}
	c.p(RenderExplain(out))
}

// cliSlice – lines[a:b] Python по целым (отрицательные – с конца).
func cliSlice(n, a, b int) (int, int) {
	norm := func(i int) int {
		if i < 0 {
			i += n
		}
		return max(0, min(i, n))
	}
	a, b = norm(a), norm(b)
	return a, max(a, b)
}

func cmdSrc(c *cliRun, a *cliArgs) {
	repo := cliRepo(a)
	rel := strings.TrimPrefix(a.s("path"), repo.Root+"/")
	text, ok := must2(repo.Read(rel, ""))
	if !ok {
		for _, e := range must(repo.InExt(rel)) {
			c.p("(из расширения " + e.Ext + ")")
			text, ok = e.Text, true
			break
		}
	}
	if !ok {
		cliDie("нет файла " + rel)
	}
	lines := py.SplitLines(text)
	if g := a.s("grep"); a.has("grep") && g != "" {
		rx, err := pyre.Compile(g, pyre.I)
		if err != nil {
			raise(err)
		}
		for i, line := range lines {
			if rx.Search(line) != nil {
				c.p(itoa(i+1) + ": " + py.RStrip(line))
			}
		}
		return
	}
	start := a.int("start")
	lo, hi := cliSlice(len(lines), start-1, start-1+a.int("lines"))
	for i, line := range lines[lo:hi] {
		c.p(itoa(start+i) + ": " + py.RStrip(line))
	}
}

func cmdProfile(c *cliRun, a *cliArgs) {
	repo := cliRepo(a)
	if a.s("set") != "" || a.s("session") != "" {
		url := source.Distributor + "/api/v1/profiles/" + repo.Name
		status, payload, err := source.Call("GET", url, nil, source.DefaultTimeout, source.DefaultRetries)
		if err != nil {
			raise(err)
		}
		current := newD()
		if status == 200 {
			current = orD(fromCanon(source.PyJSON(payload)))
		}
		options := dcopy(orD(get(current, "functional_options")))
		for k, v := range cliFo(a.s("set")).All() {
			options.Set(k, v)
		}
		var session D
		if a.s("session") != "" {
			v, err := loads(a.s("session"))
			if err != nil {
				cliDie("--session: не JSON (" + err.Error() + ")")
			}
			d, isD := v.(D)
			if !isD {
				cliDie("--session: нужен объект {параметр сеанса: значение}")
			}
			session = d
		} else {
			session = newD()
		}
		merged := dcopy(orD(get(current, "session_parameters")))
		for k, v := range session.All() {
			merged.Set(k, v)
		}
		session = merged
		note := any(a.s("note"))
		if !a.has("note") {
			note = getOr(current, "note", "")
		}
		status, payload, err = source.Call("PUT", url, Canon(newD("functional_options", options, "note", note,
			"session_parameters", session)), source.DefaultTimeout, source.DefaultRetries)
		if err != nil {
			raise(err)
		}
		if status != 200 {
			cliDie("профиль не записан: HTTP " + itoa(status) + " " + pyStr(getOr(orD(fromCanon(source.PyJSON(payload))),
				"detail", "")))
		}
		saved := orD(fromCanon(source.PyJSON(payload)))
		if session.Len() > 0 && !truthy(get(saved, "session_parameters")) {
			cliDie("профиль записан без допущений о сеансе: дистрибьютор старее v1.9.2 – поле не хранит")
		}
		c.p(fmt.Sprintf("профиль %s записан: опций %d, параметров сеанса %d", repo.Name, options.Len(), session.Len()))
		repo = must(OpenRepo(repo.Name, a.flag("refresh"))) // repo._fo_values = repo._profile = None
	}
	sa := must(repo.SessionAssumptions())
	keys := sa.Keys()
	sort.Strings(keys)
	for _, k := range keys {
		v, _ := sa.Get(k)
		c.p("  сеанс: " + k + " = " + dumpsU(fromCanon(v)))
	}
	fv := must(repo.FOValues())
	for _, n := range fv.Notes {
		c.p(n)
	}
	names := fv.Values.Keys()
	sort.Strings(names)
	for _, n := range names {
		v, _ := fv.Values.Get(n)
		on := "выкл"
		if truthy(v) {
			on = "вкл"
		}
		src, _ := fv.Sources.Get(n)
		if src == nil {
			src = ""
		}
		c.p("  " + n + " = " + on + " (" + pyStr(src) + ")")
	}
}

func cmdBuild(c *cliRun, a *cliArgs) {
	specs := filepath.Join(config.Lab, "specs")
	if a.s("spec") != "-" {
		specPath := a.s("spec")
		cspec := asD(mustLoads(string(cliRead(specPath))))
		name := a.s("name")
		if name == "" {
			name = strOf(get(cspec, "name"))
		}
		if name == "" {
			name = strings.TrimSuffix(cliStem(specPath), ".spec")
		}
		abs := resolvePath(specPath)
		cliSaveCanvas(c, cspec, name, abs, a)
		return
	}
	// спецификация из stdin: в $ENGINE_LAB/specs/<имя>.spec.json – по ней пересобирает лаборатория; прежняя – в .history/
	raw, err := io.ReadAll(c.stdin)
	if err != nil {
		raise(err)
	}
	v, err := loads(string(raw))
	if err != nil {
		cliDie("build -: спецификация не JSON (" + err.Error() + ")")
	}
	cspec := asD(v)
	name := a.s("name")
	if name == "" {
		name = strOf(get(cspec, "name"))
	}
	if name == "" {
		cliDie("build -: укажите --name или \"name\" в спецификации")
	}
	if cliName.Match(name) == nil {
		cliDie("build -: имя холста «" + name + "» – только буквы, цифры, «.», «-», «_»")
	}
	cliGuardEdited(name, a.flag("force"))
	specPath := filepath.Join(specs, name+".spec.json")
	if cliExists(specPath) {
		hist := filepath.Join(specs, ".history")
		cliMkdir(hist)
		cliWrite(filepath.Join(hist, name+".spec-"+time.Now().Format("20060102-150405")+".json"), cliRead(specPath))
	}
	cliMkdir(specs)
	cliWrite(specPath, []byte(dumpsUI(cspec, 1)))
	c.p("спецификация: " + specPath)
	cliSaveCanvas(c, cspec, name, specPath, a)
}

var cliTR = func() map[rune]string {
	ks := []rune("абвгдеёжзийклмнопрстуфхцчшщыэюя")
	vs := strings.Fields("a b v g d e e zh z i y k l m n o p r s t u f h ts ch sh sch y e yu ya")
	m := map[rune]string{'ъ': "", 'ь': ""}
	for i, k := range ks {
		m[k] = vs[i]
	}
	return m
}()

var (
	reSlug   = pyre.MustCompile(`[^a-z0-9]+`, 0)
	reDigits = pyre.MustCompile(`\d+`, 0)
)

// cliSlug – _slug: транслитерация, не латиница и не цифры – «-», не длиннее 60.
func cliSlug(text string) string {
	var b strings.Builder
	for _, r := range py.Lower(text) {
		if s, ok := cliTR[r]; ok {
			b.WriteString(s)
		} else {
			b.WriteRune(r)
		}
	}
	s := strings.Trim(reSlug.Sub("-", b.String(), 0), "-")
	return py.Slice(s, 0, 60)
}

func cmdQuick(c *cliRun, a *cliArgs) {
	repoName := cliRepoName(a)
	_, obj, form := cliParseObject(a.s("object"))
	base := cliScenarioF(a)
	if a.s("shot") != "" {
		base.Set("shot", cliShot(a.s("shot")))
	}
	title := a.s("object") + " – как есть"
	if a.s("shot") != "" {
		title += " (параметры эталона " + filepath.Base(a.s("shot")) + ")"
	}
	cspec := newD("title", title, "repo", repoName, "forms", newL(base), "functional_options", cliFo(a.s("fo")))
	name := a.s("name")
	if name == "" {
		f := a.s("form")
		if f == "" {
			f = form
		}
		s := repoName + "-" + obj + "-" + f
		if a.flag("existing") {
			s += "-existing"
		}
		if a.s("shot") != "" {
			s += "-shot-" + filepath.Base(a.s("shot"))
		}
		name = cliSlug(s)
	}
	cliSaveCanvas(c, cspec, name, "", a)
}

func cliGuardEdited(name string, force bool) {
	out := filepath.Join(config.Lab, "canvases", name+".json")
	metaP := withSuffix(out, ".meta.json")
	if cliExists(out) && cliExists(metaP) && !force {
		m := asD(mustLoads(string(cliRead(metaP))))
		if e := get(m, "edited_at"); truthy(e) && pyStr(e) > pyStr(getOr(m, "built_at", "")) {
			cliDie("холст «" + name + "» правили в редакторе (" + pyStr(e) + ") после сборки – " +
				"пересборка сотрёт правки. Соберите под другим --name или добавьте --force.")
		}
	}
}

// cliNow – datetime.now().isoformat(timespec="seconds").
func cliNow() string { return time.Now().Format("2006-01-02T15:04:05") }

// PicturePNG – render(nodes).save(png): PNG картинки (байты не как у Pillow, пиксели те же).
func PicturePNG(p *Picture) []byte { return (&rgba{p.W, p.H, p.RGBA()}).encodePNG() }

func cliSaveCanvas(c *cliRun, cspec D, name, specPath string, a *cliArgs) {
	canvases := filepath.Join(config.Lab, "canvases")
	out := filepath.Join(canvases, name+".json")
	metaP := withSuffix(out, ".meta.json")
	cliGuardEdited(name, a.flag("force"))
	var collect []D
	var nodes L
	var report []string
	if e := py.Catch(func() { nodes, report = BuildCanvas(cspec, a.flag("refresh"), &collect, nil) }); e != nil {
		if strIn(e.Type, []string{"PatchError", "SourceError", "ValueError"}) {
			cliDie("ошибка сборки: " + e.Msg)
		}
		panic(e)
	}
	errs, warns := Validate(nodes, true)
	cliMkdir(canvases)
	cliWrite(out, []byte(dumpsU(nodes)))
	inputs := newL()
	for _, x := range collect {
		inputs.Append(x)
	}
	m := newD("title", getOr(cspec, "title", ""), "requirement", getOr(cspec, "requirement", ""), "spec", specPath,
		"built_at", cliNow(), "errors", strs(errs), "warns", strs(warns), "report", strs(report), "cspec", cspec,
		"inputs", inputs)
	cliWrite(metaP, []byte(dumpsUI(m, 1)))
	png := withSuffix(out, ".png")
	if !a.flag("no_png") {
		cliWrite(png, PicturePNG(Render(nodes, 20, nil)))
	}
	forms := 0
	for _, n := range items(nodes) {
		if pyEq(idx(n, "type"), "form") {
			forms++
		}
	}
	c.p(fmt.Sprintf("холст «%s»: форм %d, узлов %d → %s", name, forms, nodes.Len(), out))
	if !a.flag("no_png") {
		c.p("превью: " + png)
	}
	for _, r := range report {
		c.p("  заметка: " + r)
	}
	for _, x := range collect {
		c.p("  " + pyStr(idx(x, "label")) + " – параметры: " + Summary(asD(idx(x, "inputs"))))
	}
	if len(collect) > 0 {
		c.p("  параметры подробно: python -m engine.forms.cli inputs " + name +
			"; менять и пересобирать – панель «Параметры сборки» в лаборатории")
	}
	c.p(fmt.Sprintf("проверка: ошибок %d, предупреждений %d", len(errs), len(warns)))
	all := append(append([]string{}, errs...), warns...)
	for _, x := range all[:min(20, len(all))] {
		c.p("  " + x)
	}
	c.p("в браузере: http://localhost:5190/ui/forms-lab?c=" + name)
	if len(errs) > 0 {
		panic(&cliExit{code: 1})
	}
}

func cmdInputs(c *cliRun, a *cliArgs) {
	metaP := filepath.Join(config.Lab, "canvases", strings.TrimSuffix(a.s("canvas"), ".json")+".meta.json")
	if !cliExists(metaP) {
		cliDie("нет сводки холста " + metaP)
	}
	m := asD(mustLoads(string(cliRead(metaP))))
	forms := items(get(m, "inputs"))
	if len(forms) == 0 {
		cliDie("в сводке нет параметров: холст собран до панели параметров или в нём нет форм «как есть» – пересоберите")
	}
	top := 15
	if a.flag("all") {
		top = 0
	}
	for _, x := range forms {
		if a.has("form") && a.int("form") != 0 && num(idx(x, "index")).Int()+1 != a.int("form") {
			continue
		}
		c.p(pyStr(idx(x, "label")) + ": " + pyStr(getOr(x, "title", "")))
		for _, line := range Listing(asD(idx(x, "inputs")), top) {
			c.p("  " + line)
		}
	}
	if lab := get(m, "lab"); truthy(lab) {
		c.p("\nпараметры, заданные в лаборатории (ещё не в спецификации): " + dumpsU(lab))
	}
}

func cmdValidate(c *cliRun, a *cliArgs) {
	nodes := asL(mustLoads(string(cliRead(a.s("canvas")))))
	errs, warns := Validate(nodes, false)
	c.p(fmt.Sprintf("ошибок %d, предупреждений %d", len(errs), len(warns)))
	for _, x := range append(append([]string{}, errs...), warns...) {
		c.p("  " + x)
	}
	if len(errs) > 0 {
		panic(&cliExit{code: 1})
	}
	panic(&cliExit{code: 0})
}

func cmdRender(c *cliRun, a *cliArgs) {
	nodes := mustLoads(string(cliRead(a.s("canvas"))))
	out := a.s("output")
	if out == "" {
		out = withSuffix(a.s("canvas"), ".png")
	}
	cliWrite(out, PicturePNG(Render(nodes, 20, nil)))
	c.p(out)
}

func cmdShot(c *cliRun, a *cliArgs) {
	d := a.s("dir")
	if st, err := os.Stat(d); err != nil || !st.IsDir() {
		cliDie("нет каталога " + d + ": кадры form-shot – $ENGINE_SHOTS/<база>/<Тип.Имя>/<время>|latest")
	}
	modes := a.list
	if len(modes) == 0 {
		got, _ := filepath.Glob(filepath.Join(d, "*.elements.json"))
		for _, p := range got {
			modes = append(modes, strings.TrimSuffix(filepath.Base(p), ".elements.json"))
		}
		sort.Strings(modes)
	}
	if len(modes) == 0 {
		cliDie("в каталоге нет <режим>.elements.json – прогон form-shot без структуры (FORM_SHOT_ELEMENTS=0)?")
	}
	for _, m := range modes {
		lines, err := reference.Merge(d, m)
		if err != nil {
			raise(err)
		}
		if len(lines) == 0 {
			lines = []string{"нет структуры"}
		}
		for i, line := range lines {
			head := ""
			if i == 0 {
				head = m
			}
			c.p(pad14(head) + " " + line)
		}
	}
}

// pad14 – f"{s:<14}".
func pad14(s string) string {
	if n := py.Len(s); n < 14 {
		return s + strings.Repeat(" ", 14-n)
	}
	return s
}

func cmdCompare(c *cliRun, a *cliArgs) {
	repoName := cliRepoName(a)
	mode := strings.TrimSuffix(filepath.Base(a.s("ref")), ".elements.json")
	d := resolvePath(filepath.Dir(a.s("ref")))
	refFile := filepath.Join(d, mode+".elements.json")
	if !cliExists(refFile) {
		cliDie("нет эталона " + refFile + ": снимите форму form-shot.sh и укажите <каталог прогона>/<режим>")
	}
	doc := asD(mustLoads(strings.TrimPrefix(string(cliRead(refFile)), "\ufeff")))
	if !doc.Has("summary") {
		if _, err := reference.Merge(d, mode); err != nil { // структура без мест на кадрах – слить с UI Automation
			raise(err)
		}
	}
	doc, _, _ = LoadReference(filepath.Join(d, mode))
	form := FormOf(doc)
	base := BaseOf(doc)
	if form == "" && DefaultNamed(doc) { // основная форма объекта без своей формы – как у платформы
		r0 := CanvasRepo(repoName, a.flag("refresh"))
		t0, n0, _ := cliParseObject(base)
		xml, _ := must2(r0.ObjectXML(t0, n0))
		form = must(r0.DefaultForm(t0, must(meta.LoadMeta(xml)).Defaults))
	}
	if form == "" {
		why := get(doc, "fatal")
		if !truthy(why) {
			why = "прогон без структуры (FORM_SHOT_ELEMENTS=0)?"
		}
		cliDie("в эталоне нет имени формы: " + pyStr(why))
	}
	inputs := newD()
	var spec D
	var hints []string
	cliValueErr(func() {
		f := newD("base", base, "form", form, "shot", filepath.Join(d, mode))
		if p := a.s("params"); p != "" {
			text := p
			if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
				text = string(cliRead(p))
			}
			f.Set("params", mustLoads(text))
		}
		spec, hints = ResolveBase(f, repoName, a.flag("refresh"), nil, inputs, nil)
	})
	repo := CanvasRepo(repoName, a.flag("refresh"))
	t, name, _ := cliParseObject(base)
	xml, origin, _ := must3(repo.FormXML(t, name, form))
	baseXML := ""
	if origin != "конфигурация" {
		baseXML, _ = must2(repo.FormXMLBase(t, name, form))
	}
	rows, trace, summary := Compare(doc, mode, spec, strs(hints), inputs, XMLNames(xml, baseXML))
	run := filepath.Base(filepath.Dir(filepath.Dir(d))) + "/" + filepath.Base(filepath.Dir(d)) + "/" + filepath.Base(d)
	out := filepath.Join(config.Lab, "compare", filepath.Base(filepath.Dir(filepath.Dir(d))), filepath.Base(filepath.Dir(d)),
		mode)
	cliMkdir(out)
	head := "Сверка " + pyStr(idx(doc, "form")) + " (" + mode + ") с кадром 1С, прогон " + run
	for i, fname := range []string{"visibility", "texts", "layout"} {
		lr := newL()
		for _, r := range items(rows) {
			if pyEq(idx(r, "layer"), CompareLayers[i]) {
				lr.Append(r)
			}
		}
		cliWrite(filepath.Join(out, fname+".tsv"), []byte(CompareTSV(lr)))
	}
	cliWrite(filepath.Join(out, "compare.json"), []byte(dumpsUI(newD("ref", filepath.Join(d, mode), "repo", repoName,
		"form", idx(doc, "form"), "mode", mode, "summary", summary, "rows", rows, "hints", strs(hints), "trace", trace,
		"spec", spec), 1)))
	cliWrite(filepath.Join(out, "summary.md"), []byte(CompareMarkdown(rows, summary, head)))
	c.p(head)
	for _, line := range CompareReportLines(rows, summary, a.int("limit")) {
		c.p(line)
	}
	sheetHTML, sheetXLSX := filepath.Join(d, mode+".sheet.html"), filepath.Join(d, mode+".sheet.xlsx")
	hasSheet := cliExists(sheetHTML) || cliExists(sheetXLSX)
	if hasSheet {
		cliCompareSheet(c, spec, d, mode, sheetHTML, sheetXLSX, out, a.int("limit"))
	}
	tail := "\nтаблицы: " + out + " (visibility.tsv, texts.tsv, layout.tsv, summary.md, compare.json"
	if hasSheet {
		tail += ", result.tsv"
	}
	c.p(tail + ")")
	if !a.flag("no_png") {
		cliComparePictures(c, spec, doc, mode, d, out, a, head)
	}
}

// cliCompareSheet – _compare_sheet: лист поля табличного документа против документа 1С из кадра form-shot.
func cliCompareSheet(c *cliRun, spec D, d, mode, sheetHTML, sheetXLSX, out string, limit int) {
	var field any
	if b, err := os.ReadFile(filepath.Join(d, mode+".sheet.json")); err == nil {
		if v, err := loads(strings.TrimPrefix(string(b), "\ufeff")); err == nil {
			field = get(v, "field")
		}
	}
	var found []D
	Walk(asL(or(get(spec, "body"), newL())), func(it D, _ L, _ int) {
		if pyEq(get(it, "doc"), "spreadsheet") || truthy(get(it, "sheet")) {
			found = append(found, it)
		}
	})
	var item D
	for _, it := range found {
		if pyEq(get(it, "name"), field) {
			item = it
			break
		}
	}
	if item == nil {
		for _, it := range found {
			if truthy(get(it, "sheet")) {
				item = it
				break
			}
		}
	}
	var res []reference.Row
	var err error
	switch {
	case item == nil || !truthy(get(item, "sheet")):
		t := "не нарисован"
		if item != nil && truthy(get(item, "status")) {
			t += ": " + pyStr(idx(item, "status"))
		}
		res = []reference.Row{{Kind: "результат", Text: t}}
	case get(item, "sheet_marks") != nil:
		if cliExists(sheetXLSX) {
			res, err = reference.CompareTemplate(sheetXLSX, reference.FromJSON(Canon(idx(item, "sheet"))),
				reference.FromJSON(Canon(idx(idx(item, "sheet_marks"), "values"))))
		} else {
			res = []reference.Row{{Kind: "результат", Text: "нет эталона " + filepath.Base(sheetXLSX)}}
		}
	default:
		if cliExists(sheetHTML) {
			res, err = reference.Compare(sheetHTML, reference.FromJSON(Canon(idx(item, "sheet"))))
		} else {
			res = []reference.Row{{Kind: "результат", Text: "нет эталона " + filepath.Base(sheetHTML)}}
		}
	}
	if err != nil {
		raise(err)
	}
	what := "результат отчёта"
	if item != nil && get(item, "sheet_marks") != nil {
		what = "лист по макету"
	}
	good := 0
	for _, r := range res {
		if r.Good {
			good++
		}
	}
	fl := ""
	if truthy(field) {
		fl = " (" + pyStr(field) + ")"
	}
	c.p(fmt.Sprintf("── %s%s: совпало %d из %d", what, fl, good, len(res)))
	var sm []string
	for _, x := range reference.Summary(res) {
		sm = append(sm, fmt.Sprintf("%v %v/%v", x[0], x[1], x[2]))
	}
	c.p("  " + strings.Join(sm, " · "))
	var bad []reference.Row
	for _, r := range res {
		if !r.Good {
			bad = append(bad, r)
		}
	}
	n := len(bad)
	if limit != 0 {
		n = min(n, limit)
	}
	for _, r := range bad[:n] {
		k := r.Kind
		if l := py.Len(k); l < 26 {
			k += strings.Repeat(" ", 26-l)
		}
		c.p("  " + k + " " + r.Text)
	}
	if limit != 0 && len(bad) > limit {
		c.p("  \u2026 ещё " + itoa(len(bad)-limit) + " (result.tsv)")
	}
	var b strings.Builder
	b.WriteString("вид\tчто\tсовпало\n")
	for _, r := range res {
		g := "0"
		if r.Good {
			g = "1"
		}
		b.WriteString(r.Kind + "\t" + r.Text + "\t" + g + "\n")
	}
	cliWrite(filepath.Join(out, "result.tsv"), []byte(b.String()))
}

//go:embed assets/compare-shot.js
var compareShotJS []byte

// cliNode20 – _node20: Node 20+ из nvm (как у lab.sh), иначе node из PATH.
func cliNode20() string {
	home, _ := os.UserHomeDir()
	bins, _ := filepath.Glob(filepath.Join(home, ".nvm/versions/node/v2[0-9]*/bin/node"))
	ver := func(p string) []int {
		var out []int
		for _, x := range reDigits.FindAll(filepath.Base(filepath.Dir(filepath.Dir(p)))) {
			n, _ := strconv.Atoi(x)
			out = append(out, n)
		}
		return out
	}
	sort.SliceStable(bins, func(i, k int) bool {
		a, b := ver(bins[i]), ver(bins[k])
		for j := 0; j < min(len(a), len(b)); j++ {
			if a[j] != b[j] {
				return a[j] < b[j]
			}
		}
		return len(a) < len(b)
	})
	if len(bins) > 0 {
		return bins[len(bins)-1]
	}
	if p, err := exec.LookPath("node"); err == nil {
		return p
	}
	return "node"
}

// cliComparePictures – _compare_pictures: холст сверки в лаборатории (форма + по форме на вкладку), снимок редактора
// 1:1 и картинки «редактор | 1С». Скрипт снимка – копия engine/reference/formshot/compare-shot.js во временном
// каталоге: Playwright – из FORMS_PLAYWRIGHT (путь по умолчанию у скрипта – от рабочей копии engine).
func cliComparePictures(c *cliRun, spec, doc D, mode, d, out string, a *cliArgs, head string) {
	frames := []any{mode}
	for _, f := range items(get(doc, "frames")) {
		if truthy(get(f, "size")) && !pyEq(idx(f, "frame"), mode) {
			frames = append(frames, idx(f, "frame"))
		}
	}
	nodes, forms := CompareCanvas(spec, frames, mode)
	name := "compare-" + cliSlug(filepath.Base(filepath.Dir(filepath.Dir(d)))+"-"+filepath.Base(filepath.Dir(d))+"-"+mode)
	canvases := filepath.Join(config.Lab, "canvases")
	cliMkdir(canvases)
	cliWrite(filepath.Join(canvases, name+".json"), []byte(dumpsU(nodes)))
	errs, warns := Validate(nodes, true)
	var fs []string
	for _, f := range frames {
		fs = append(fs, pyStr(f))
	}
	cliWrite(filepath.Join(canvases, name+".meta.json"), []byte(dumpsUI(newD("title", head, "built_at", cliNow(),
		"errors", strs(errs), "warns", strs(warns), "report", newL("кадры сверху вниз: "+strings.Join(fs, ", "),
			"таблицы сверки: "+out)), 1)))
	lab := a.s("lab")
	url := strings.TrimRight(lab, "/") + "/ui/forms-lab?c=" + name
	cl := &http.Client{Timeout: 5 * time.Second}
	resp, err := cl.Get(lab)
	if err == nil {
		_, err = resp.Body.Read(make([]byte, 1))
		if err == io.EOF {
			err = nil
		}
		resp.Body.Close()
		if err == nil && resp.StatusCode >= 400 {
			err = fmt.Errorf("HTTP %d", resp.StatusCode)
		}
	}
	if err != nil {
		c.p("картинка не снята: лаборатория не отвечает на " + lab + " – scripts/forms/lab.sh; холст " + name + " записан")
		return
	}
	var w, h float64
	for _, n := range items(nodes) {
		if truthy(get(n, "parentId")) {
			continue
		}
		pos := idx(n, "position")
		w = max(w, num(idx(pos, "x")).V+num(getOr(n, "width", 0)).V)
		h = max(h, num(idx(pos, "y")).V+num(getOr(n, "height", 0)).V)
	}
	vw, vh := int(w*1.3)+800, int(h*1.3)+240
	tmp, err := os.MkdirTemp("", "compare-shot-")
	if err != nil {
		raise(err)
	}
	defer os.RemoveAll(tmp)
	script := filepath.Join(tmp, "compare-shot.js")
	cliWrite(script, compareShotJS)
	args := []string{script, url, itoa(vw), itoa(vh)}
	for _, f := range items(forms) {
		args = append(args, pyStr(at(f, 1))+"="+filepath.Join(out, "ours."+pyStr(at(f, 0))+".png"))
	}
	cmd := exec.Command(cliNode20(), args...)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	timer := time.AfterFunc(600*time.Second, func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})
	err = cmd.Run()
	timer.Stop()
	if err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			raise(err)
		}
		msg := se.String()
		if msg == "" {
			msg = so.String()
		}
		msg = py.Strip(msg)
		c.p("картинка не снята: " + py.Slice(msg, -600, py.Len(msg)))
		return
	}
	for _, f := range items(forms) {
		frame, note := pyStr(at(f, 0)), at(f, 2)
		ref := filepath.Join(d, frame+".png")
		if !cliExists(ref) {
			ref = ""
		}
		cap1 := "1Yes – редактор, 1:1"
		if truthy(note) {
			cap1 += " (" + pyStr(note) + ")"
		}
		CompareCompose(filepath.Join(out, "ours."+frame+".png"), ref, filepath.Join(out, frame+".png"), cap1,
			"1С – кадр "+frame)
		c.p("картинка: " + filepath.Join(out, frame+".png"))
	}
	c.p("холст сверки: http://localhost:5190/ui/forms-lab?c=" + name)
}

// CompareCompose – compare.compose: одна картинка – наша форма в редакторе (слева) и кадр 1С (справа), 1:1, подписи
// сверху. ref "" – кадра нет.
func CompareCompose(oursPNG, refPNG, out, captionOurs, captionRef string) {
	ft := fonts.Get(14, "Arial", false)
	if ft == nil {
		py.Throw("OSError", "нет шрифта Arial: ImageFont.load_default в Go не перенесён")
	}
	var imgs [2]*pimage
	for i, p := range []string{oursPNG, refPNG} {
		if p == "" {
			continue
		}
		m, ok := decodePNG(cliRead(p))
		if !ok {
			py.Throw("UnidentifiedImageError", "cannot identify image file "+py.ReprStr(p))
		}
		im := &pimage{W: m.W, H: m.H, Pix: make([]uint8, 3*m.W*m.H)}
		for j, k := 0, 0; j < len(m.Pix); j, k = j+4, k+3 {
			im.Pix[k], im.Pix[k+1], im.Pix[k+2] = m.Pix[j], m.Pix[j+1], m.Pix[j+2] // convert("RGB"): альфа отбрасывается
		}
		imgs[i] = im
	}
	pad, head := 16, 30
	ws := [2]int{320, 320}
	h := 0
	for i, im := range imgs {
		if im != nil {
			ws[i] = im.W
			h = max(h, im.H)
		} else {
			h = max(h, 60)
		}
	}
	canvas := newImage(ws[0]+ws[1]+3*pad, h+head+2*pad, rgb{0xE9, 0xEE, 0xF0})
	x := pad
	for i, cp := range []string{captionOurs, captionRef} {
		canvas.text(float64(x), float64(pad), cp, ft, rgb{0x1F, 0x29, 0x33})
		if imgs[i] != nil {
			canvas.paste(imgs[i], x, pad+head)
		} else {
			canvas.text(float64(x), float64(pad+head+20), "нет снимка", ft, rgb{0xB0, 0x00, 0x20})
		}
		x += ws[i] + pad
	}
	cliWrite(out, (&rgba{canvas.W, canvas.H, canvas.RGBA()}).encodePNG())
}

func cmdList(c *cliRun, _ *cliArgs) {
	canvases := filepath.Join(config.Lab, "canvases")
	got, _ := filepath.Glob(filepath.Join(canvases, "*.json"))
	type ent struct {
		p string
		t time.Time
	}
	var es []ent
	for _, p := range got {
		st, err := os.Stat(p)
		if err != nil {
			raise(err)
		}
		es = append(es, ent{p, st.ModTime()})
	}
	sort.SliceStable(es, func(i, k int) bool { return es[i].t.After(es[k].t) })
	for _, e := range es {
		if strings.HasSuffix(filepath.Base(e.p), ".meta.json") {
			continue
		}
		m := newD()
		if mp := withSuffix(e.p, ".meta.json"); cliExists(mp) {
			m = asD(mustLoads(string(cliRead(mp))))
		}
		s := cliStem(e.p) + "\t" + pyStr(getOr(m, "title", "")) + "\tсобран " + pyStr(getOr(m, "built_at", "?"))
		if truthy(get(m, "edited_at")) {
			s += "\tправлен " + pyStr(idx(m, "edited_at"))
		}
		c.p(s)
	}
}
