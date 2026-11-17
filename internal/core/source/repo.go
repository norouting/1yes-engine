// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/source.py
package source

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/extform"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Repo – конфигурация по repository_id: файлы выгрузки на коммите графа, индекс опций, значения опций. Методы
// безопасны для параллельного вызова (Python зовёт их из потоков _pmap).
type Repo struct {
	Name    string
	Refresh bool
	Sha     string
	Root    string // корень выгрузки на коммите (src/cf)
	ExtRoot string // корень расширений (src/cfe)
	Cache   string // $ENGINE_SRC_CACHE/<repository_id>/<коммит>

	// Call – запросы к сервисам (nil – Call пакета); Write – запись файла кеша (nil – WriteAtomic). Стенд и тесты
	// подставляют свои. Absent – стенд на полном снимке коммита: файла нет в кеше – нет и на коммите (Fetch – None без
	// запроса, как маркер .404).
	Call   CallFunc
	Write  func(path string, data []byte) error
	Absent func(path string) bool
	// Over – чтение файла правки вместо ReadBytes (flows/patch: правка поверх коммита графа, Repo.Overlay): mine=false –
	// файл не из правки, его читает исходный Repo (parent); nil – коммит графа.
	Over   func(rel, base string) (b []byte, ok, mine bool, err error)
	parent *Repo // Overlay: исходный Repo – файлы не из правки и их кеш модулей

	mu         sync.Mutex
	exts       []string
	extsOK     bool
	foValues   *FOValues
	synonyms   *py.Dict[Object, string]
	profile    any
	profileOK  bool
	names      *py.Dict[string, string]
	namesOK    bool
	subsystems *py.Dict[string, *Subsystem]
	// разобранный _subsystem_members.json: файл производный, на коммите не меняется – разбор один раз на Repo (Python
	// читает его на каждый сценарий flows – library; разбор в Go – 3-5% отчёта impact)
	subMembers  *py.Dict[string, []string]
	composition map[string]map[[2]string]bool // расширение ("" – конфигурация) → состав; nil – не прочитан (None)
	compKnown   map[string]bool
	// собранные формы (FormXML): (тип, имя, форма) → (текст, откуда); у копии Overlay – снимок на момент копии
	// (PYBUGS: у Python словарь общий с исходным)
	forms map[[3]string]formOut
	// разобранный _catalog.json: файл производный, на коммите не меняется – разбор один раз на Repo (Python читает его
	// на каждый вызов, но json у него на C; ParsePy в Go – больше половины времени маленьких форм formcode)
	catalog *Catalog
	modules map[string]modText // модули .bsl по пути от корня репозитория (readModule)
	// подписки на события (_event_subscriptions.json): файл производный – разбор один раз на Repo
	eventSubs   []EventSubscription
	eventSubsOK bool
	// разобранные _functional_options.json и _functional_option_locations.json: файлы производные, на коммите не
	// меняются – разбор один раз на Repo (Python читает их на каждый сценарий flows; разбор в Go – 3% выделений
	// отчёта impact erp26)
	foIndex *FOIndex
	foLocs  *py.Dict[string, string]
	// (только Go, base.Ext) константы и параметры сеанса базы клиента – WithBase (ext_profile.go)
	extConsts, extSession canon.Obj
	// язык по умолчанию (Language): Configuration.xml читается целиком на каждый сценарий flows – один раз на Repo
	lang   [2]string
	langOK bool
}

// Module – текст модуля и откуда он: «конфигурация» или «расширение <имя>».
type Module struct{ From, Text string }

// ExtText – текст файла из расширения.
type ExtText struct{ Ext, Text string }

// Predef – предопределённый элемент: имя, наименование, типы значения (у видов характеристик).
type Predef struct {
	Name, Description string
	Types             []string
}

// Handler – обработчик создания базы (initial_handlers): процедура, файл, строка, место в порядке библиотеки.
type Handler struct {
	Proc, File string
	Line       int
	Rank       *int // nil – None
}

// Subsystem – узел дерева подсистем: включать в командный интерфейс, подчинённые.
type Subsystem struct {
	Cmd  bool
	Kids *py.Dict[string, *Subsystem]
}

// SubsystemInfo – Repo.Subsystem: Cmd nil – корень конфигурации (None).
type SubsystemInfo struct {
	Cmd  *bool
	Kids []string
}

// EventSubscription – подписка на событие (Repo.event_subscriptions): имя, событие (BeforeWrite, Posting ...),
// обработчик «CommonModule.Модуль.Процедура», источники – типы объектов и наборов.
type EventSubscription struct {
	Name, Event, Handler string
	Types                []string
}

// Subscription – подписка на событие объекта (Repo.subscriptions): имя, событие, общий модуль и процедура.
type Subscription struct {
	Name, Event, Module, Proc string
}

// Catalog – каталог для исполнения кода других модулей (_catalog.json).
type Catalog struct {
	Common  *py.Dict[string, string] // имя в нижнем регистре → Имя общего модуля
	Global  *py.Dict[string, string] // экспортная процедура глобального модуля (нижний регистр) → модуль
	Objects *py.Dict[string, string] // «Тип.имя в нижнем регистре» → Имя
	// Commit – коммит графа (ключ «commit» у Repo.catalog: ключ вычисленного по каталогу, ТипВсеСсылки()); "" – нет
	// (каталог не от Repo)
	Commit string
	// Attrs – общие реквизиты конфигурации и расширений (только Go, base.Ext: имена объекта у проверки компиляции):
	// имя в нижнем регистре → Имя; nil – не читали
	Attrs *py.Dict[string, string]
}

// FOIndex – индекс функциональных опций: имена и состав «Вид.Имя.Attribute.X» → опции.
type FOIndex struct {
	Names    []string
	ByObject *py.Dict[string, []string]
}

// FOValues – значения функциональных опций из продукта: значения, источники, заметки для отчёта.
type FOValues struct {
	Values  *py.Dict[string, any]
	Sources *py.Dict[string, any]
	Notes   []string
}

// New – Repo(repository_id, refresh): коммит и корень выгрузки – у templatize (или из _graph.json, пока ревизия графа
// та же).
func New(repositoryID string, refresh bool) (*Repo, error) {
	if !validID(repositoryID) {
		return nil, srcErr("ожидается repository_id из repo-config продукта (например my-config-vendor), получено: %s",
			py.ReprStr(repositoryID))
	}
	r := &Repo{Name: repositoryID, Refresh: refresh}
	sha, root, err := r.graphCommit()
	if err != nil {
		return nil, err
	}
	r.Sha, r.Root = sha, root
	r.ExtRoot = extRoot(root)
	r.Cache = ppath(CacheDir, repositoryID, sha)
	return r, nil
}

// Open – Repo без запроса коммита графа: имя, коммит, корень выгрузки и каталог кеша известны (стенд, тесты).
func Open(name, sha, root, cache string) *Repo {
	return &Repo{Name: name, Sha: sha, Root: root, ExtRoot: extRoot(root), Cache: cache}
}

// extRoot – re.sub(r"cf$", "cfe", root).
func extRoot(root string) string {
	if strings.HasSuffix(root, "cf") {
		return root[:len(root)-2] + "cfe"
	}
	if strings.HasSuffix(root, "cf\n") {
		return root[:len(root)-3] + "cfe\n"
	}
	return root
}

func validID(s string) bool {
	if s == "" || len(s) > 63 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' && i > 0
		if !ok {
			return false
		}
	}
	return true
}

func (r *Repo) call() CallFunc {
	if r.Call != nil {
		return r.Call
	}
	return Call
}

// Caller – запросы к сервисам этого Repo (Call или Call пакета): инструменты (flows/patch) ходят в сервисы так же,
// как Repo, – стенд без сети отвечает им тем же.
func (r *Repo) Caller() CallFunc { return r.call() }

func (r *Repo) write(path string, data []byte) error {
	if r.Write != nil {
		return r.Write(path, data)
	}
	return WriteAtomic(path, data)
}

// WriteCache – запись файла кеша коммита через Write (nil – WriteAtomic): ответы моделей сервиса – как производные
// данные коммита (стенд их не пишет).
func (r *Repo) WriteCache(path string, data []byte) error { return r.write(path, data) }

func (r *Repo) codeSearch(query, glob string, offset, limit int) (canon.Obj, error) {
	return codeSearch(r.call(), r.Name, query, glob, offset, limit)
}

// CodeSearch – code_search(repo.name, ...) через Call этого Repo (стенд без сети, тесты – свой ответ): поиск
// инструментов (flows/xref) по коду конфигурации.
func (r *Repo) CodeSearch(query, glob string, offset, limit int) (canon.Obj, error) {
	return r.codeSearch(query, glob, offset, limit)
}

// ---------- пути (pathlib) ----------

// ppath – Path(a) / b / ...: путь от корня сбрасывает начало; лишние «/» и «.» убираются, «..» – нет.
func ppath(parts ...string) string {
	out := ""
	for _, p := range parts {
		if strings.HasPrefix(p, "/") || out == "" {
			out = p
		} else {
			out = out + "/" + p
		}
	}
	root := ""
	switch {
	case strings.HasPrefix(out, "//") && !strings.HasPrefix(out, "///"):
		root, out = "//", out[2:]
	case strings.HasPrefix(out, "/"):
		root, out = "/", strings.TrimLeft(out, "/")
	}
	var segs []string
	for _, s := range strings.Split(out, "/") {
		if s != "" && s != "." {
			segs = append(segs, s)
		}
	}
	res := root + strings.Join(segs, "/")
	if res == "" {
		return "."
	}
	return res
}

// exists – Path.exists(): ENOENT, ENOTDIR, EBADF, ELOOP – False; другая ошибка ОС – исключение.
func exists(p string) (bool, error) {
	if strings.IndexByte(p, 0) >= 0 { // ValueError – False
		return false, nil
	}
	_, err := os.Stat(p)
	if err == nil {
		return true, nil
	}
	if missing(err) {
		return false, nil
	}
	return false, osErr(err)
}

// missing – ошибка, которую Path.exists() считает отсутствием файла.
func missing(err error) bool {
	return errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) ||
		errors.Is(err, syscall.EBADF)
}

// ---------- версия ----------

// graphCommit – (коммит графа, корень выгрузки вида src/cf). Ревизия графа не сменилась – коммит из кеша.
func (r *Repo) graphCommit() (string, string, error) {
	stateP := ppath(CacheDir, r.Name, "_graph.json")
	var state any = canon.Obj{}
	if ok, err := exists(stateP); err != nil {
		return "", "", err
	} else if ok {
		v, err := readJSON(stateP)
		if err != nil {
			return "", "", err
		}
		state = v
	}
	status, payload, err := r.call()("GET", Templatize+"/cache/revision?repository_id="+quote(r.Name), nil,
		20*time.Second, DefaultRetries)
	if err != nil {
		return "", "", err
	}
	if status == 404 {
		return "", "", srcErr("репозиторий «%s» не зарегистрирован в продукте (repo-config TEST)", r.Name)
	}
	var revision any
	if status == 200 {
		if revision, _, err = get(pyJSON(payload), "revision"); err != nil {
			return "", "", err
		}
	}
	if !r.Refresh && truthy(revision) {
		sr, _, err := get(state, "revision")
		if err != nil {
			return "", "", err
		}
		if pyEq(sr, revision) {
			ss, _, _ := get(state, "sha")
			if truthy(ss) {
				root, err := item(state, "root")
				if err != nil {
					return "", "", err
				}
				return canon.PyStr(ss), canon.PyStr(root), nil
			}
		}
	}
	probe, err := r.codeSearch("<?xml", "cf/Configuration.xml", 0, 1)
	if err != nil {
		return "", "", err
	}
	sha, _ := probe.Get("commit_sha")
	matches, _ := probe.Get("matches")
	var files []string
	if truthy(matches) {
		ms, ok := matches.([]any)
		if !ok {
			return "", "", py.Raise("TypeError", "matches")
		}
		for _, m := range ms {
			fp, err := item(m, "file_path")
			if err != nil {
				return "", "", err
			}
			files = append(files, canon.PyStr(fp))
		}
	}
	if !truthy(sha) || len(files) == 0 {
		return "", "", srcErr("%s: коммит графа или Configuration.xml не найдены", r.Name)
	}
	shaS, ok := sha.(string)
	if !ok {
		return "", "", py.Raise("TypeError", "unsupported operand type(s) for /: 'PosixPath' and '%s'", typeName(sha))
	}
	root := files[0]
	if i := strings.LastIndexByte(root, '/'); i >= 0 {
		root = root[:i]
	}
	st := canon.O("revision", revision, "sha", shaS, "root", root, "checked_at", time.Now().Format("2006-01-02T15:04:05"))
	if err := r.write(stateP, canon.PyDumps(st, false)); err != nil {
		return "", "", err
	}
	return shaS, root, nil
}

func readJSON(p string) (any, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, osErr(err)
	}
	return canon.ParsePy(string(b)) // json.loads(read_text()): неверный UTF-8 – UnicodeDecodeError
}

// ---------- файлы ----------

// Read – текст файла относительно корня выгрузки (Root или base) на коммите графа; ok=false – файла нет (None).
func (r *Repo) Read(rel, base string) (string, bool, error) {
	if strings.HasSuffix(rel, ".bsl") {
		return r.readModule(rel, base)
	}
	return r.read(rel, base)
}

func (r *Repo) read(rel, base string) (string, bool, error) {
	b, ok, err := r.ReadBytes(rel, base)
	if err != nil || !ok {
		return "", false, err
	}
	return decodeSig(b)
}

// modText – прочитанный модуль: текст и есть ли файл.
type modText struct {
	text string
	ok   bool
}

// readModule – Read модуля .bsl, один раз на Repo: formcode читает модули других объектов в каждом прогоне заново (у
// Python так же, но чтение и декодирование у него на C), а файл кеша коммита и маркер «нет файла» не меняются. Ошибка
// (сеть, неверный UTF-8) не запоминается – следующий вызов читает заново, как Python. Строка та же, что ключ кеша
// разбора bsl: памяти сверх него – только карта.
func (r *Repo) readModule(rel, base string) (string, bool, error) {
	if base == "" {
		base = r.Root
	}
	key := base + "/" + rel
	r.mu.Lock()
	m, hit := r.modules[key]
	r.mu.Unlock()
	if hit {
		return m.text, m.ok, nil
	}
	var text string
	var ok bool
	var err error
	if r.Over != nil && r.parent != nil {
		// файл не из правки – у исходного Repo: тот же текст и та же строка (ключ кеша разбора bsl по месту в памяти –
		// копии на каждую правку держали бы каждая свою строку всех модулей прогона)
		b, found, mine, oerr := r.Over(rel, base)
		switch {
		case oerr != nil:
			return "", false, oerr
		case !mine:
			return r.parent.readModule(rel, base)
		case found:
			text, ok, err = decodeSig(b)
		}
	} else {
		text, ok, err = r.read(rel, base)
	}
	if err != nil {
		return "", false, err
	}
	r.mu.Lock()
	if r.modules == nil {
		r.modules = map[string]modText{}
	}
	r.modules[key] = modText{text, ok}
	r.mu.Unlock()
	return text, ok, nil
}

// decodeSig – bytes.decode("utf-8-sig"). b после вызова не менять: строка – те же байты (файлы модулей и XML велики,
// копия – вторая их половина в выделениях чтения).
func decodeSig(b []byte) (string, bool, error) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(b) {
		return "", false, py.UTF8Error(b) // позиция – от конца BOM, как у utf_8_sig.decode
	}
	if len(b) == 0 {
		return "", true, nil
	}
	return unsafe.String(&b[0], len(b)), true, nil
}

// ReadBytes – содержимое файла (картинка, архив) относительно корня выгрузки на коммите графа.
func (r *Repo) ReadBytes(rel, base string) ([]byte, bool, error) {
	if r.Over != nil {
		b, ok, mine, err := r.Over(rel, base)
		if err != nil || mine || r.parent == nil {
			return b, ok, err
		}
		return r.parent.ReadBytes(rel, base)
	}
	if base == "" {
		base = r.Root
	}
	return r.Fetch(base + "/" + rel)
}

// Overlay – copy.copy(repo) с read_bytes = over (flows/patch.py: overlay, at_commit): та же конфигурация и коммит
// графа, файлы правки – через over (mine=false – файл не из правки: его читает исходный Repo, модули – из его кеша).
// Уже прочитанное исходным Repo (расширения, подсистемы, каталог, состав, значения опций) – общее, как у копии Python;
// тексты модулей правки (кеш Go) – свои.
func (r *Repo) Overlay(over func(rel, base string) (b []byte, ok, mine bool, err error)) *Repo {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := &Repo{Name: r.Name, Refresh: r.Refresh, Sha: r.Sha, Root: r.Root, ExtRoot: r.ExtRoot, Cache: r.Cache,
		Call: r.Call, Write: r.Write, Absent: r.Absent, Over: over, parent: r,
		exts: r.exts, extsOK: r.extsOK, foValues: r.foValues, synonyms: r.synonyms, profile: r.profile,
		profileOK: r.profileOK, names: r.names, namesOK: r.namesOK, subsystems: r.subsystems, subMembers: r.subMembers, catalog: r.catalog,
		foIndex: r.foIndex, foLocs: r.foLocs, extConsts: r.extConsts, extSession: r.extSession}
	if r.composition != nil {
		c.composition = maps.Clone(r.composition)
		c.compKnown = maps.Clone(r.compKnown)
	}
	c.forms = maps.Clone(r.forms)
	return c
}

// Fetch – файл коммита графа по пути от корня репозитория: из кеша, иначе из bsl-code-distributor. В кеше – сам файл
// или маркер «нет файла» (<путь>.404): на коммите ни то, ни другое не меняется.
func (r *Repo) Fetch(path string) ([]byte, bool, error) {
	cache := ppath(r.Cache, "files", path)
	miss := cache + ".404"               // with_name(name + ".404"): путь уже без «/» на конце
	if strings.IndexByte(cache, 0) < 0 { // exists() и read_bytes() одним чтением: те же исходы, на stat меньше
		b, err := os.ReadFile(cache)
		switch {
		case err == nil:
			return b, true, nil
		case !missing(err):
			return nil, false, osErr(err)
		}
	}
	if r.Absent != nil && r.Absent(path) {
		return nil, false, nil
	}
	if ok, err := exists(miss); err != nil || ok {
		return nil, false, err
	}
	status, payload, err := r.call()("POST", Distributor+"/api/v1/git/file",
		canon.O("repository_id", r.Name, "ref", r.Sha, "file_path", path), DefaultTimeout, DefaultRetries)
	if err != nil {
		return nil, false, err
	}
	if err := os.MkdirAll(filepath.Dir(cache), 0o777); err != nil {
		return nil, false, osErr(err)
	}
	if status == 400 && slices.ContainsFunc(noFile, func(m []byte) bool { return bytes.Contains(payload, m) }) {
		if err := touch(miss); err != nil {
			return nil, false, err
		}
		return nil, false, nil
	}
	if status != 200 {
		detail, ok, err := get(pyJSON(payload), "detail")
		if err != nil {
			return nil, false, err
		}
		if !ok {
			detail = ""
		}
		return nil, false, srcErr("bsl-code-distributor: %s – HTTP %d %s", path, status, canon.PyStr(detail))
	}
	if err := r.write(cache, payload); err != nil {
		return nil, false, err
	}
	return payload, true, nil
}

func touch(p string) error {
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE, 0o666)
	if err != nil {
		return osErr(err)
	}
	f.Close()
	now := time.Now()
	return osErr(os.Chtimes(p, now, now))
}

// Picture – общая картинка конфигурации (CommonPicture.<имя>) в масштабе 100%: PNG или nil. Файл картинки назван в
// Ext/Picture.xml (xr:Abs): архив вариантов масштабов (100.png..., Picture.png) или один PNG; векторная – nil. Нет в
// конфигурации – своя картинка расширения.
func (r *Repo) Picture(name string) ([]byte, error) {
	rel := "CommonPictures/" + name + "/Ext/Picture.xml"
	bases := []string{""}
	exts, err := r.Extensions()
	if err != nil {
		return nil, err
	}
	for _, e := range exts {
		ok, err := r.InComposition(rel, e)
		if err != nil {
			return nil, err
		}
		if ok {
			bases = append(bases, r.ExtRoot+"/"+e)
		}
	}
	for _, base := range bases {
		desc, _, err := r.Read(rel, base)
		var se *SourceError
		if errors.As(err, &se) {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		var data []byte
		if abs, ok := tagText(desc, "<xr:Abs>", "</xr:Abs>", true); ok {
			data, _, err = r.ReadBytes("CommonPictures/"+name+"/Ext/Picture/"+abs, base)
			if errors.As(err, &se) {
				return nil, nil
			} else if err != nil {
				return nil, err
			}
		}
		if len(data) == 0 {
			continue
		}
		if bytes.HasPrefix(data, []byte("PK\x03\x04")) { // архив масштабов: битый (BadZipFile) – нет картинки
			b, ok, err := zipPick(data, "100.png", "Picture.png")
			if py.TypeOf(err) == "BadZipFile" || err == nil && !ok {
				return nil, nil
			}
			return b, err
		}
		if bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
			return data, nil
		}
		return nil, nil
	}
	return nil, nil
}

// purposeOrder – _PURPOSE: назначение расширения → очередь применения (Repo.Extensions): исправления, адаптации,
// дополнения.
var purposeOrder = map[string]int{"Patch": 0, "Customization": 1, "AddOn": 2}

var purposeRe = pyre.MustCompile(`<ConfigurationExtensionPurpose>([^<]*)<`, 0)

// Extensions – имена расширений (src/cfe/<имя>) в порядке, в котором их применяет платформа: по назначению –
// исправления, адаптации, дополнения (ConfigurationExtensionPurpose), внутри – по имени (порядка подключения в
// выгрузке нет). Последнее – внешнее: его форма и перехваты поверх остальных.
func (r *Repo) Extensions() ([]string, error) {
	r.mu.Lock()
	if r.extsOK {
		defer r.mu.Unlock()
		return r.exts, nil
	}
	r.mu.Unlock()
	v, err := r.Cached("_extensions_ordered.json", func() (any, error) {
		res, err := r.codeSearch("<?xml", "cfe/*/Configuration.xml", 0, 100)
		if err != nil {
			return nil, err
		}
		set := map[string]bool{}
		ms, _ := res.Get("matches")
		if truthy(ms) {
			for _, m := range ms.([]any) {
				fp, err := item(m, "file_path")
				if err != nil {
					return nil, err
				}
				parts := strings.Split(canon.PyStr(fp), "/")
				if len(parts) < 2 {
					return nil, py.Raise("IndexError", "list index out of range")
				}
				set[parts[len(parts)-2]] = true
			}
		}
		names := sortedKeys(set)
		texts, err := pmap(names, func(e string) (string, error) {
			t, _, err := r.Read("Configuration.xml", r.ExtRoot+"/"+e)
			return t, err
		})
		if err != nil {
			return nil, err
		}
		type ext struct {
			rank int
			name string
		}
		order := make([]ext, len(names))
		for i, n := range names {
			p := ""
			if m := purposeRe.Search(texts[i]); m != nil {
				p = m.Group(1)
			}
			rank, ok := purposeOrder[p]
			if !ok {
				rank = 1
			}
			order[i] = ext{rank, n}
		}
		sort.SliceStable(order, func(i, j int) bool {
			if order[i].rank != order[j].rank {
				return order[i].rank < order[j].rank
			}
			return order[i].name < order[j].name
		})
		out := make([]any, 0, len(order))
		for _, e := range order {
			out = append(out, e.name)
		}
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	exts, err := strList(v)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.exts, r.extsOK = exts, true
	r.mu.Unlock()
	return exts, nil
}

// AddExtensions – в списке расширений и новые (только Go: черновик правки sdd-агента с новым src/cfe/<имя>): список –
// поиск по коду коммита графа, расширения черновика он не знает. Звать у копии Overlay – исходный Repo не меняется.
// Перехваты в модулях заимствованных объектов новое расширение даёт; индексы конфигурации (имена, подписки, каталог)
// – исходного Repo, новых объектов расширения в них нет.
func (r *Repo) AddExtensions(names []string) error {
	exts, err := r.Extensions()
	if err != nil {
		return err
	}
	out := slices.Clone(exts)
	for _, n := range names {
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	r.mu.Lock()
	r.exts, r.extsOK = out, true
	r.mu.Unlock()
	return nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Cached – производные данные коммита (список расширений, индекс опций...) – один раз на коммит: файл
// <кеш>/<name> (json.dumps Python), нет – build и запись. Значение – как из canon.Parse.
func (r *Repo) Cached(name string, build func() (any, error)) (any, error) {
	p := ppath(r.Cache, name)
	if ok, err := exists(p); err != nil {
		return nil, err
	} else if ok {
		return readJSON(p)
	}
	data, err := build()
	if err != nil {
		return nil, err
	}
	enc := canon.PyDumps(data, false)
	if err := r.write(p, enc); err != nil {
		return nil, err
	}
	return canon.ParsePy(string(enc))
}

// InComposition – может ли файл rel (путь от корня выгрузки) быть в конфигурации (ext "") или в расширении ext:
// объект верхнего уровня пути («CommonModules/Имя/...», «Documents/Имя.xml») – в её составе (ChildObjects
// Configuration.xml). Платформа применяет только объекты состава – файл другого объекта 1С не читает. Корень
// выгрузки, папка не из ExtDirs, нечитаемый состав – может.
func (r *Repo) InComposition(rel, ext string) (bool, error) {
	parts := strings.Split(rel, "/")
	if len(parts) < 2 || !extKnown[py.Lower(parts[0])] {
		return true, nil
	}
	r.mu.Lock()
	known := r.compKnown[ext]
	objs := r.composition[ext]
	r.mu.Unlock()
	if !known {
		base := ""
		if ext != "" {
			base = r.ExtRoot + "/" + ext
		}
		text, ok, err := r.Read("Configuration.xml", base)
		if err != nil {
			return false, err
		}
		objs = nil
		if ok {
			objs = map[[2]string]bool{}
			for _, tn := range tagPairs(afterChildObjects(text)) {
				if d, ok := ExtDirs.Get(tn[0]); ok {
					objs[[2]string{py.Lower(d), py.Lower(py.Strip(tn[1]))}] = true
				}
			}
		}
		r.mu.Lock()
		if r.compKnown == nil {
			r.compKnown, r.composition = map[string]bool{}, map[string]map[[2]string]bool{}
		}
		r.compKnown[ext], r.composition[ext] = true, objs
		r.mu.Unlock()
	}
	top := parts[1]
	if len(parts) == 2 {
		top = strings.TrimSuffix(top, ".xml")
	}
	return objs == nil || objs[[2]string{py.Lower(parts[0]), py.Lower(top)}], nil
}

// InExt – _in_ext: [(расширение, текст)] для файла, который есть в расширениях (спрашиваются только расширения, в
// составе которых его объект).
func (r *Repo) InExt(rel string) ([]ExtText, error) {
	all, err := r.Extensions()
	if err != nil {
		return nil, err
	}
	var exts []string
	for _, e := range all {
		ok, err := r.InComposition(rel, e)
		if err != nil {
			return nil, err
		}
		if ok {
			exts = append(exts, e)
		}
	}
	type res struct {
		text string
		ok   bool
	}
	texts, err := pmap(exts, func(e string) (res, error) {
		t, ok, err := r.Read(rel, r.ExtRoot+"/"+e)
		return res{t, ok}, err
	})
	if err != nil {
		return nil, err
	}
	var out []ExtText
	for i, e := range exts {
		if texts[i].ok {
			out = append(out, ExtText{e, texts[i].text})
		}
	}
	return out, nil
}

// typeDir – TYPE_DIRS[t]: нет такого вида – KeyError.
func typeDir(t string) (string, error) {
	d, ok := TypeDirs.Get(t)
	if !ok {
		return "", py.Raise("KeyError", "%s", py.ReprStr(t))
	}
	return d, nil
}

// fmtForm – форма в f-строке Python: None – «None».
func fmtForm(form string) string {
	if form == "" {
		return "None"
	}
	return form
}

// formRel – _form_rel: путь файла формы (leaf – Form.xml, Form/Module.bsl); form "" – None.
func formRel(t, name, form, leaf string) (string, error) {
	if cf := CommonForm(form); t == "CommonForm" || cf != "" {
		if cf == "" {
			cf = name
		}
		return "CommonForms/" + cf + "/Ext/" + leaf, nil
	}
	d, err := typeDir(t)
	if c, ok := CheckDirs[t]; ok && err != nil { // только Go (engine check): формы критерия отбора и хранилища настроек
		d, err = c[0], nil
	}
	if err != nil {
		return "", err
	}
	return d + "/" + name + "/Forms/" + fmtForm(form) + "/Ext/" + leaf, nil
}

// FormMd – XML описания формы в метаданных (синоним формы).
func (r *Repo) FormMd(t, name, form string) (string, bool, error) {
	if cf := CommonForm(form); cf != "" {
		return r.Read("CommonForms/"+cf+".xml", "")
	}
	d, err := typeDir(t)
	if err != nil {
		return "", false, err
	}
	return r.Read(d+"/"+name+"/Forms/"+fmtForm(form)+".xml", "")
}

// ConfigDefaults – основные формы конфигурации (свойства Configuration.xml): {"DefaultReportForm": "ОбщаяФорма.Имя"}.
func (r *Repo) ConfigDefaults() (*py.Dict[string, string], error) {
	v, err := r.Cached("_config_defaults.json", func() (any, error) {
		x, _, err := r.Read("Configuration.xml", "")
		if err != nil {
			return nil, err
		}
		out := canon.Obj{}
		for _, tag := range []string{"DefaultReportForm", "DefaultReportSettingsForm", "DefaultReportVariantForm"} {
			if m, ok := tagText(x, "<"+tag+">", "</"+tag+">", false); ok && strings.HasPrefix(m, "CommonForm.") {
				_, rest, _ := strings.Cut(m, ".")
				out = append(out, canon.KV{K: tag, V: "ОбщаяФорма." + rest})
			}
		}
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	return strDict(v)
}

// ConfigVersion – версия конфигурации (свойство Version Configuration.xml – Метаданные.Версия) | "" – не задана.
func (r *Repo) ConfigVersion() (string, error) {
	v, err := r.Cached("_config_version.json", func() (any, error) {
		x, _, err := r.Read("Configuration.xml", "")
		if err != nil {
			return nil, err
		}
		m, _ := tagText(x, "<Version>", "</Version>", false)
		return canon.Obj{{K: "version", V: m}}, nil
	})
	if err != nil {
		return "", err
	}
	d, err := strDict(v)
	if err != nil {
		return "", err
	}
	s, _ := d.Get("version")
	return s, nil
}

// DefaultForm – основная форма объекта: своя (DefaultObjectForm, DefaultForm – может быть общей формой); у отчёта без
// основной формы – основная форма отчётов конфигурации (DefaultReportForm). "" – форму строит платформа.
func (r *Repo) DefaultForm(t string, defaults *py.Dict[string, string]) (string, error) {
	form, _ := defaults.Get("DefaultObjectForm")
	if form == "" {
		form, _ = defaults.Get("DefaultForm")
	}
	if form == "" && t == "Report" {
		d, err := r.ConfigDefaults()
		if err != nil {
			return "", err
		}
		form, _ = d.Get("DefaultReportForm")
	}
	return form, nil
}

// ObjectXML – XML объекта.
func (r *Repo) ObjectXML(t, name string) (string, bool, error) {
	d, err := typeDir(t)
	if err != nil {
		return "", false, err
	}
	return r.Read(d+"/"+name+".xml", "")
}

// ObjectXMLExt – XML объекта в расширениях (добавленные реквизиты и ТЧ).
func (r *Repo) ObjectXMLExt(t, name string) ([]ExtText, error) {
	d, err := typeDir(t)
	if err != nil {
		return nil, err
	}
	return r.InExt(d + "/" + name + ".xml")
}

// formOut – собранная форма: текст (ok=false – None) и откуда.
type formOut struct {
	text, origin string
	ok           bool
}

// FormXML – (текст Form.xml, откуда): форма, которую видит пользователь. Заимствованная расширениями – как её собирает
// платформа: форма конфигурации с изменениями каждого расширения по порядку (extform.Compose); своя форма расширения –
// как есть. Собранная форма – на объект Repo (коммит графа не меняется).
func (r *Repo) FormXML(t, name, form string) (string, string, bool, error) {
	key := [3]string{t, name, form}
	r.mu.Lock()
	o, done := r.forms[key]
	r.mu.Unlock()
	if done {
		return o.text, o.origin, o.ok, nil
	}
	rel, err := formRel(t, name, form, "Form.xml")
	if err != nil {
		return "", "", false, err
	}
	ext, err := r.InExt(rel)
	if err != nil {
		return "", "", false, err
	}
	if len(ext) > 0 {
		base, baseOK, err := r.Read(rel, "")
		if err != nil {
			return "", "", false, err
		}
		texts := make([]string, len(ext))
		names := make([]string, len(ext))
		for i, e := range ext {
			texts[i], names[i] = e.Text, e.Ext
		}
		text, ok, err := extform.Compose(base, baseOK, texts)
		if err != nil {
			return "", "", false, err
		}
		o := formOut{text, "расширение " + strings.Join(names, ", "), ok}
		if len(ext) > 1 {
			o.origin = "расширения " + strings.Join(names, ", ")
		}
		r.mu.Lock()
		if r.forms == nil {
			r.forms = map[[3]string]formOut{}
		}
		r.forms[key] = o
		r.mu.Unlock()
		return o.text, o.origin, o.ok, nil
	}
	txt, ok, err := r.Read(rel, "")
	if err != nil || !ok {
		return "", "", false, err
	}
	return txt, "конфигурация", true, nil
}

// FormXMLBase – Form.xml основной конфигурации: у формы из расширения в нём обработчики событий основной формы.
func (r *Repo) FormXMLBase(t, name, form string) (string, bool, error) {
	rel, err := formRel(t, name, form, "Form.xml")
	if err != nil {
		return "", false, err
	}
	return r.Read(rel, "")
}

func (r *Repo) withExt(rel string) ([]Module, error) {
	base, ok, err := r.Read(rel, "")
	if err != nil {
		return nil, err
	}
	var out []Module
	if ok {
		out = append(out, Module{"конфигурация", base})
	}
	ext, err := r.InExt(rel)
	if err != nil {
		return nil, err
	}
	for _, e := range ext {
		out = append(out, Module{"расширение " + e.Ext, e.Text})
	}
	return out, nil
}

// FormModules – [(откуда, текст)] модулей формы: основная конфигурация первой, затем расширения.
func (r *Repo) FormModules(t, name, form string) ([]Module, error) {
	rel, err := formRel(t, name, form, "Form/Module.bsl")
	if err != nil {
		return nil, err
	}
	return r.withExt(rel)
}

// CommandModules – [(откуда, текст)] модуля команды cmd объекта t name (общей команды: t "CommonCommand", name – её
// имя): основная конфигурация первой, затем расширения. Только Go (engine check: ошибки компиляции модуля черновика).
func (r *Repo) CommandModules(t, name, cmd string) ([]Module, error) {
	if t == "CommonCommand" {
		return r.withExt("CommonCommands/" + name + "/Ext/CommandModule.bsl")
	}
	d, err := typeDir(t)
	if err != nil {
		return nil, err
	}
	return r.withExt(d + "/" + name + "/Commands/" + cmd + "/Ext/CommandModule.bsl")
}

// moduleFiles – _MODULE_FILES: файл модуля объекта метаданных по виду модуля (нет – ObjectModule); valuemanager –
// модуль менеджера значения константы.
var moduleFiles = map[string]string{"manager": "ManagerModule", "object": "ObjectModule", "recordset": "RecordSetModule",
	"valuemanager": "ValueManagerModule"}

// ModuleTexts – [(откуда, текст)] модуля: общего (kind "common"), менеджера, объекта, набора записей регистра
// ("recordset"), менеджера значения константы ("valuemanager"), модуля сеанса ("session"), приложения
// ("application", "ordinaryapplication"), внешнего соединения ("external") или сервиса ("service"); основная
// конфигурация первой, затем расширения (их перехваты).
func (r *Repo) ModuleTexts(kind, t, name string) ([]Module, error) {
	var rel string
	switch kind {
	case "common":
		rel = "CommonModules/" + name + "/Ext/Module.bsl"
	case "session":
		rel = "Ext/SessionModule.bsl"
	case "application", "ordinaryapplication": // только Go (rt/ext_compile_vars.go): экспортные переменные – глобальные
		rel = map[string]string{"application": "Ext/ManagedApplicationModule.bsl",
			"ordinaryapplication": "Ext/OrdinaryApplicationModule.bsl"}[kind]
	case "external": // только Go (engine check): модуль внешнего соединения
		rel = "Ext/ExternalConnectionModule.bsl"
	case "service": // только Go (engine check): модуль HTTP- (t "HTTPService") и веб-сервиса ("WebService")
		rel = t + "s/" + name + "/Ext/Module.bsl"
	default:
		d, ok := ExtDirs.Get(t)
		if c, own := CheckDirs[t]; !ok && own && c[1] == kind { // только Go (engine check): CheckDirs
			d, ok = c[0], true
		}
		if !ok {
			return nil, py.Raise("KeyError", "%s", py.ReprStr(t))
		}
		leaf, ok := moduleFiles[kind]
		if !ok {
			leaf = "ObjectModule"
		}
		rel = d + "/" + name + "/Ext/" + leaf + ".bsl"
	}
	return r.withExt(rel)
}

// Catalog – для исполнения кода других модулей: общие модули, экспортные процедуры глобальных модулей, объекты,
// коммит графа – ключ вычисленного по каталогу. Один раз на коммит (_catalog.json).
func (r *Repo) Catalog() (*Catalog, error) {
	r.mu.Lock()
	c := r.catalog
	r.mu.Unlock()
	if c != nil {
		return c, nil
	}
	v, err := r.Cached("_catalog.json", r.buildCatalog)
	if err != nil {
		return nil, err
	}
	o, ok := v.(canon.Obj)
	if !ok {
		return nil, py.Raise("TypeError", "каталог – не словарь")
	}
	c = &Catalog{Commit: r.Sha}
	for _, f := range []struct {
		k string
		d **py.Dict[string, string]
	}{{"common", &c.Common}, {"global", &c.Global}, {"objects", &c.Objects}} {
		if x, ok := o.Get(f.k); ok {
			if *f.d, err = strDict(x); err != nil {
				return nil, err
			}
		}
	}
	c.Attrs = r.commonAttrs()
	r.mu.Lock()
	r.catalog = c
	r.mu.Unlock()
	return c, nil
}

// commonAttrs – Catalog.Attrs: ChildObjects Configuration.xml конфигурации и расширений; не прочитать – nil.
func (r *Repo) commonAttrs() *py.Dict[string, string] {
	conf, ok, err := r.Read("Configuration.xml", "")
	if err != nil || !ok {
		return nil
	}
	ext, err := r.InExt("Configuration.xml")
	if err != nil {
		return nil
	}
	texts := []string{conf}
	for _, e := range ext {
		texts = append(texts, e.Text)
	}
	out := py.NewDict[string, string]()
	for _, text := range texts {
		for _, n := range tagTexts(afterChildObjects(text), "<CommonAttribute>", "</CommonAttribute>", true, false) {
			out.SetDefault(py.Lower(n), n)
		}
	}
	return out
}

var exportProc = pyre.MustCompile(`(?im)^[ \t]*(?:функция|процедура|function|procedure)[ \t]+([^\W\d]\w*)[ \t]*\(`+
	`[^)]*\)[ \t]*(?:экспорт|export)`, 0)

func (r *Repo) buildCatalog() (any, error) {
	conf, ok, err := r.Read("Configuration.xml", "")
	if err != nil {
		return nil, err
	}
	ext, err := r.InExt("Configuration.xml")
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, py.Raise("AttributeError", "'NoneType' object has no attribute 'split'")
	}
	texts := []string{conf}
	for _, e := range ext {
		texts = append(texts, e.Text)
	}
	common := py.NewDict[string, string]()
	for _, text := range texts {
		for _, n := range tagTexts(afterChildObjects(text), "<CommonModule>", "</CommonModule>", true, false) {
			common.SetDefault(py.Lower(n), n)
		}
	}
	set := map[string]bool{}
	for _, g := range []string{"cf/CommonModules/*.xml", "cfe/*/CommonModules/*.xml"} {
		ms, err := r.SearchAll("<Global>true</Global>", g)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			fp, err := item(m, "file_path")
			if err != nil {
				return nil, err
			}
			set[strings.TrimSuffix(rsplitLast(canon.PyStr(fp)), ".xml")] = true
		}
	}
	names := sortedKeys(set)
	mods, err := pmap(names, func(n string) ([]Module, error) { return r.ModuleTexts("common", "", n) })
	if err != nil {
		return nil, err
	}
	glob := py.NewDict[string, string]()
	for i, n := range names {
		for _, m := range mods[i] {
			for _, p := range exportProc.FindAll(m.Text) {
				glob.SetDefault(py.Lower(p), n)
			}
		}
	}
	objs, err := r.Objects()
	if err != nil {
		return nil, err
	}
	objects := canon.Obj{}
	seen := map[string]int{}
	for _, o := range objs {
		k := o.Type + "." + py.Lower(o.Name)
		if i, ok := seen[k]; ok {
			objects[i].V = o.Name
			continue
		}
		seen[k] = len(objects)
		objects = append(objects, canon.KV{K: k, V: o.Name})
	}
	return canon.O("common", dictObj(common), "global", dictObj(glob), "objects", objects), nil
}

func dictObj(d *py.Dict[string, string]) canon.Obj {
	out := make(canon.Obj, 0, d.Len())
	for k, v := range d.All() {
		out = append(out, canon.KV{K: k, V: v})
	}
	return out
}

// Template – текст Template.xml макета объекта (t – вид метаданных, owner – имя объекта) или общего макета
// (t "CommonTemplate"); макет из расширения важнее. ok=false – макета нет.
func (r *Repo) Template(t, owner, name string) (string, bool, error) {
	var rel string
	switch {
	case t == "CommonTemplate":
		rel = "CommonTemplates/" + name + "/Ext/Template.xml"
	case TypeDirs.Has(t) && owner != "":
		d, _ := TypeDirs.Get(t)
		rel = d + "/" + owner + "/Templates/" + name + "/Ext/Template.xml"
	default:
		return "", false, nil
	}
	ext, err := r.InExt(rel)
	if err != nil {
		return "", false, err
	}
	if len(ext) > 0 {
		return ext[len(ext)-1].Text, true, nil
	}
	return r.Read(rel, "")
}

// Predefined – предопределённые элементы объекта (Ext/Predefined.xml): типы есть у видов характеристик.
func (r *Repo) Predefined(t, name string) ([]Predef, error) {
	d, ok := TypeDirs.Get(t)
	if !ok {
		return nil, nil
	}
	text, _, err := r.Read(d+"/"+name+"/Ext/Predefined.xml", "")
	if err != nil {
		return nil, err
	}
	var out []Predef
	for _, it := range predefItems(text) {
		n, ok := tagText(it, "<Name>", "</Name>", true)
		if !ok {
			continue
		}
		desc, _ := tagText(it, "<Description>", "</Description>", false)
		types := []string{}
		for _, x := range v8Types(it) {
			if i := strings.LastIndexByte(x, ':'); i >= 0 {
				x = x[i+1:]
			}
			switch x {
			case "decimal", "string", "boolean", "dateTime":
				types = append(types, "xs:"+x)
			default:
				types = append(types, "cfg:"+x)
			}
		}
		nm := py.Strip(n)
		ds := py.Strip(desc)
		if ds == "" {
			ds = Humanize(nm)
		}
		out = append(out, Predef{nm, ds, types})
	}
	return out, nil
}

// predefItems – re.findall(r"<Item\b[^>]*>(.*?)</Item>", text, re.S).
func predefItems(text string) []string {
	var out []string
	for i := 0; i < len(text); {
		j := strings.Index(text[i:], "<Item")
		if j < 0 {
			break
		}
		at := i + j
		k := at + len("<Item")
		if k < len(text) {
			if c, _ := decodeRune(text[k:]); py.IsWord(c) {
				i = at + 1
				continue
			}
		}
		for k < len(text) && text[k] != '>' {
			k++
		}
		if k < len(text) {
			if e := strings.Index(text[k+1:], "</Item>"); e >= 0 {
				out = append(out, text[k+1:k+1+e])
				i = k + 1 + e + len("</Item>")
				continue
			}
		}
		i = at + 1
	}
	return out
}

// Language – основной язык конфигурации: имя и код (Configuration.xml DefaultLanguage и Languages/<Имя>.xml).
func (r *Repo) Language() (string, string, error) {
	r.mu.Lock()
	if r.langOK {
		l := r.lang
		r.mu.Unlock()
		return l[0], l[1], nil
	}
	r.mu.Unlock()
	x, _, err := r.Read("Configuration.xml", "")
	if err != nil {
		return "", "", err
	}
	name, _ := tagText(x, "<DefaultLanguage>Language.", "</DefaultLanguage>", true)
	lang := ""
	if name != "" {
		if lang, _, err = r.Read("Languages/"+name+".xml", ""); err != nil {
			return "", "", err
		}
	}
	code, _ := tagText(lang, "<LanguageCode>", "</LanguageCode>", false)
	r.mu.Lock()
	r.lang, r.langOK = [2]string{name, code}, true
	r.mu.Unlock()
	return name, code, nil
}

// InitialHandlers – обработчики обновления, которые 1С исполняет при создании базы (соглашение conv –
// INITIAL_HANDLERS base.py), поиском продукта по коду; порядок – как у создания базы: сначала подсистемы
// библиотеки в порядке вызовов её модуля интеграции, затем остальные – по файлу и строке. Один раз на коммит.
func (r *Repo) InitialHandlers(conv canon.Obj) ([]Handler, error) {
	h := sha1.Sum(canon.PyDumps(conv, true))
	name := "_initial_handlers_" + hex.EncodeToString(h[:])[:10] + ".json"
	v, err := r.Cached(name, func() (any, error) { return r.initialHandlers(conv) })
	if err != nil {
		return nil, err
	}
	xs, ok := v.([]any)
	if !ok {
		return nil, py.Raise("TypeError", "обработчики – не список")
	}
	out := make([]Handler, 0, len(xs))
	for _, x := range xs {
		var hd Handler
		var e error
		get := func(k string) any {
			v, err := item(x, k)
			if err != nil && e == nil {
				e = err
			}
			return v
		}
		hd.Proc, hd.File = canon.PyStr(get("proc")), canon.PyStr(get("file"))
		if l, ok := get("line").(int64); ok {
			hd.Line = int(l)
		}
		if rk, ok := get("rank").(int64); ok {
			n := int(rk)
			hd.Rank = &n
		}
		if e != nil {
			return nil, e
		}
		out = append(out, hd)
	}
	return out, nil
}

func convStr(conv canon.Obj, k string) (string, error) {
	v, err := item(conv, k)
	if err != nil {
		return "", err
	}
	return canon.PyStr(v), nil
}

func (r *Repo) initialHandlers(conv canon.Obj) (any, error) {
	flag, err := convStr(conv, "flag")
	if err != nil {
		return nil, err
	}
	procProp, err := convStr(conv, "proc")
	if err != nil {
		return nil, err
	}
	add, err := convStr(conv, "add")
	if err != nil {
		return nil, err
	}
	files := map[string]bool{}
	off := 0
	for {
		res, err := r.codeSearch(flag+" = Истина", "cf/**/*.bsl", off, Page)
		if err != nil {
			return nil, err
		}
		if ms, _ := res.Get("matches"); truthy(ms) {
			for _, m := range ms.([]any) {
				fp, err := item(m, "file_path")
				if err != nil {
					return nil, err
				}
				files[canon.PyStr(fp)] = true
			}
		}
		next, _ := res.Get("next_offset")
		if !truthy(next) {
			break
		}
		n, ok := next.(int64)
		if !ok {
			return nil, py.Raise("TypeError", "next_offset")
		}
		off = int(n)
	}
	prefix := r.Root + "/"
	var rels []string
	for f := range files {
		if strings.HasPrefix(f, prefix) {
			rels = append(rels, f[len(prefix):])
		}
	}
	slices.Sort(rels)
	texts, err := pmap(rels, func(rel string) (string, error) {
		t, _, err := r.Read(rel, "")
		return t, err
	})
	if err != nil {
		return nil, err
	}
	type found struct {
		proc, file string
		line       int
		rank       *int
	}
	var hs []found
	procStart := pyre.Cached(`\s*(Процедура|Функция|Procedure|Function)\b`, pyre.I)
	procEnd := pyre.Cached(`\s*(КонецПроцедуры|КонецФункции|EndProcedure|EndFunction)\b`, pyre.I)
	flagRe := pyre.Cached(`\s*(\w+)\.`+flag+`\s*=\s*Истина\b`, pyre.I)
	for fi, rel := range rels {
		lines := py.SplitLines(texts[fi])
		for i, ln := range lines {
			m := flagRe.Match(ln)
			if m == nil {
				continue
			}
			v := m.Group(1)
			block := pyre.Cached(`\s*`+v+`\s*=\s*[\w.]+\.`+add+`\(\s*\)`, pyre.I)
			start := -1
			for j := i - 1; j >= 0; j-- { // начало блока регистрации: «X = <...>.Добавить()»
				if procStart.Match(lines[j]) != nil {
					break
				}
				if block.Match(lines[j]) != nil {
					start = j
					break
				}
			}
			if start < 0 {
				continue
			}
			stop := len(lines)
			for j := i + 1; j < len(lines); j++ { // конец блока: следующий блок или конец процедуры
				if block.Match(lines[j]) != nil || procEnd.Match(lines[j]) != nil {
					stop = j
					break
				}
			}
			procRe := pyre.Cached(`\s*`+v+`\.`+procProp+`\s*=\s*"([^"]+)"`, pyre.I)
			for k := start; k < stop; k++ {
				if x := procRe.Match(lines[k]); x != nil {
					hs = append(hs, found{proc: x.Group(1), file: rel, line: start + 1})
					break
				}
			}
		}
	}
	// модули подсистем библиотеки – в порядке их регистрации её модулем интеграции
	integ, err := item(conv, "integration")
	if err != nil {
		return nil, err
	}
	il, ok := integ.([]any)
	if !ok || len(il) != 2 {
		return nil, py.Raise("ValueError", "integration")
	}
	libMod, libProc := canon.PyStr(il[0]), canon.PyStr(il[1])
	text, _, err := r.Read("CommonModules/"+libMod+"/Ext/Module.bsl", "")
	if err != nil {
		return nil, err
	}
	body := ""
	if m := pyre.Cached(`^\s*Процедура\s+`+libProc+`\s*\((.*?)^\s*КонецПроцедуры`, pyre.S|pyre.M|pyre.I).
		Search(text); m != nil {
		body = m.Group(1)
	}
	cat, err := r.Catalog()
	if err != nil {
		return nil, err
	}
	if cat.Common == nil {
		return nil, py.Raise("KeyError", "'common'")
	}
	common := map[string]bool{}
	for _, v := range cat.Common.Values() {
		common[v] = true
	}
	var order []string
	for _, x := range pyre.Cached(`(\w+)\.`+libProc+`\s*\(|ОбщийМодуль\(\s*"(\w+)"\s*\)`, 0).FindIter(body) {
		n := x.Group(1)
		if n == "" {
			n = x.Group(2)
		}
		if common[n] && !slices.Contains(order, n) {
			order = append(order, n)
		}
	}
	rank := map[string]int{}
	for n, x := range order {
		rank["CommonModules/"+x+"/Ext/Module.bsl"] = n
	}
	for i := range hs {
		if n, ok := rank[hs[i].file]; ok {
			hs[i].rank = &n
		}
	}
	slices.SortStableFunc(hs, func(a, b found) int {
		ra, rb := 0, 0
		if a.rank != nil {
			ra = *a.rank
		}
		if b.rank != nil {
			rb = *b.rank
		}
		switch {
		case (a.rank == nil) != (b.rank == nil):
			if a.rank == nil {
				return 1
			}
			return -1
		case ra != rb:
			return ra - rb
		case a.file != b.file:
			return strings.Compare(a.file, b.file)
		}
		return a.line - b.line
	})
	out := make([]any, 0, len(hs))
	for _, h := range hs {
		var rk any
		if h.rank != nil {
			rk = *h.rank
		}
		out = append(out, canon.O("proc", h.proc, "file", h.file, "line", h.line, "rank", rk))
	}
	return out, nil
}

// Subsystem – подсистема по пути имён (пустой путь – корень конфигурации): включать в командный интерфейс,
// имена подчинённых; nil – нет такой.
func (r *Repo) Subsystem(path []string) (*SubsystemInfo, error) {
	tree, err := r.Subsystems()
	if err != nil {
		return nil, err
	}
	var cmd *bool
	kids := tree
	for _, name := range path {
		node, ok := kids.Get(name)
		if !ok {
			return nil, nil
		}
		c := node.Cmd
		cmd, kids = &c, node.Kids
	}
	return &SubsystemInfo{Cmd: cmd, Kids: slices.Clone(kids.Keys())}, nil
}

// Subsystems – дерево подсистем конфигурации (Configuration.xml и Subsystems/<Имя>[/Subsystems/<Имя>...].xml):
// один раз на коммит, файлы уровня – параллельно; в процессе – одно дерево.
func (r *Repo) Subsystems() (*py.Dict[string, *Subsystem], error) {
	r.mu.Lock()
	if r.subsystems != nil {
		defer r.mu.Unlock()
		return r.subsystems, nil
	}
	r.mu.Unlock()
	v, err := r.Cached("_subsystems.json", r.buildSubsystems)
	if err != nil {
		return nil, err
	}
	tree, err := subsystemTree(v)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.subsystems = tree
	r.mu.Unlock()
	return tree, nil
}

func subsystemTree(v any) (*py.Dict[string, *Subsystem], error) {
	o, ok := v.(canon.Obj)
	if !ok {
		return nil, py.Raise("TypeError", "подсистемы – не словарь")
	}
	out := py.NewDict[string, *Subsystem]()
	for _, kv := range o {
		cmd, err := item(kv.V, "cmd")
		if err != nil {
			return nil, err
		}
		k, err := item(kv.V, "kids")
		if err != nil {
			return nil, err
		}
		kids, err := subsystemTree(k)
		if err != nil {
			return nil, err
		}
		out.Set(kv.K, &Subsystem{Cmd: truthy(cmd), Kids: kids})
	}
	return out, nil
}

type subPath struct {
	path []string
	node *Subsystem
}

func subFile(path []string) string {
	return "Subsystems/" + strings.Join(path, "/Subsystems/") + ".xml"
}

func (r *Repo) buildSubsystems() (any, error) {
	x, _, err := r.Read("Configuration.xml", "")
	if err != nil {
		return nil, err
	}
	tree := py.NewDict[string, *Subsystem]()
	for _, n := range tagTexts(afterChildObjects(x), "<Subsystem>", "</Subsystem>", true, false) {
		tree.Set(n, &Subsystem{Cmd: true, Kids: py.NewDict[string, *Subsystem]()})
	}
	var level []subPath
	for n, node := range tree.All() {
		level = append(level, subPath{[]string{n}, node})
	}
	for len(level) > 0 {
		texts, err := pmap(level, func(it subPath) (string, error) {
			t, _, err := r.Read(subFile(it.path), "")
			return t, err
		})
		if err != nil {
			return nil, err
		}
		var nxt []subPath
		for i, it := range level {
			text := texts[i]
			cmd, ok := tagText(text, "<IncludeInCommandInterface>", "</IncludeInCommandInterface>", false)
			it.node.Cmd = !ok || cmd == "true"
			kids := ""
			if _, rest, ok := strings.Cut(text, "<ChildObjects>"); ok {
				kids = rest
			}
			for _, k := range tagTexts(kids, "<Subsystem>", "</Subsystem>", true, false) {
				node := &Subsystem{Cmd: true, Kids: py.NewDict[string, *Subsystem]()}
				it.node.Kids.Set(k, node)
				nxt = append(nxt, subPath{append(slices.Clone(it.path), k), node})
			}
		}
		level = nxt
	}
	return subsystemObj(tree), nil
}

func subsystemObj(t *py.Dict[string, *Subsystem]) canon.Obj {
	out := canon.Obj{}
	for k, n := range t.All() {
		out = append(out, canon.KV{K: k, V: canon.O("cmd", n.Cmd, "kids", subsystemObj(n.Kids))})
	}
	return out
}

// SubsystemMembers – состав подсистем: «Вид.Имя» объекта метаданных → пути подсистем («Корень/Подчинённая»), в
// состав которых он входит. Один раз на коммит (_subsystem_members.json). Результат – общий: не менять.
func (r *Repo) SubsystemMembers() (*py.Dict[string, []string], error) {
	r.mu.Lock()
	if m := r.subMembers; m != nil {
		r.mu.Unlock()
		return m, nil
	}
	r.mu.Unlock()
	v, err := r.Cached("_subsystem_members.json", func() (any, error) {
		tree, err := r.Subsystems()
		if err != nil {
			return nil, err
		}
		out := py.NewDict[string, []string]()
		var level []subPath
		for n, node := range tree.All() {
			level = append(level, subPath{[]string{n}, node})
		}
		for len(level) > 0 {
			texts, err := pmap(level, func(it subPath) (string, error) {
				t, _, err := r.Read(subFile(it.path), "")
				return t, err
			})
			if err != nil {
				return nil, err
			}
			var nxt []subPath
			for i, it := range level {
				content := ""
				if _, rest, ok := strings.Cut(texts[i], "<Content>"); ok {
					content, _, _ = strings.Cut(rest, "</Content>")
				}
				for _, m := range contentItems(content) {
					k := m[0] + "." + m[1]
					lst, _ := out.Get(k)
					out.Set(k, append(lst, strings.Join(it.path, "/")))
				}
				for k, kid := range it.node.Kids.All() {
					nxt = append(nxt, subPath{append(slices.Clone(it.path), k), kid})
				}
			}
			level = nxt
		}
		res := canon.Obj{}
		for k, v := range out.All() {
			res = append(res, canon.KV{K: k, V: v})
		}
		return res, nil
	})
	if err != nil {
		return nil, err
	}
	m, err := listDict(v)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.subMembers = m
	r.mu.Unlock()
	return m, nil
}

// contentItems – re.finditer(r">([A-Za-z]+)\.([^<]+)</xr:Item>", content).
func contentItems(s string) [][2]string {
	var out [][2]string
	for i := 0; i < len(s); {
		j := strings.IndexByte(s[i:], '>')
		if j < 0 {
			break
		}
		at := i + j
		k := at + 1
		for k < len(s) && (s[k] >= 'A' && s[k] <= 'Z' || s[k] >= 'a' && s[k] <= 'z') {
			k++
		}
		if k > at+1 && k < len(s) && s[k] == '.' {
			v := k + 1
			e := v
			for e < len(s) && s[e] != '<' {
				e++
			}
			if e > v && strings.HasPrefix(s[e:], "</xr:Item>") {
				out = append(out, [2]string{s[at+1 : k], s[v:e]})
				i = e + len("</xr:Item>")
				continue
			}
		}
		i = at + 1
	}
	return out
}

// ConstantTypes – типы значения константы (Constants/<Имя>.xml) – как у реквизита: ["cfg:EnumRef.X"], ["xs:boolean"].
func (r *Repo) ConstantTypes(name string) ([]string, error) {
	return r.typesOf("Constants/", name)
}

// SessionParameterTypes – типы значения параметра сеанса (SessionParameters/<Имя>.xml).
func (r *Repo) SessionParameterTypes(name string) ([]string, error) {
	return r.typesOf("SessionParameters/", name)
}

func (r *Repo) typesOf(dir, name string) ([]string, error) {
	x := ""
	if isWordName(name) {
		var err error
		if x, _, err = r.Read(dir+name+".xml", ""); err != nil {
			return nil, err
		}
	}
	out := tagTexts(x, "<v8:Type>", "</v8:Type>", true, false)
	if out == nil {
		out = []string{}
	}
	return out, nil
}

// ModuleReuse – общий модуль с повторным использованием возвращаемых значений (ReturnValuesReuse): платформа
// возвращает запомненное значение для тех же параметров.
func (r *Repo) ModuleReuse(name string) (bool, error) {
	x := ""
	if isWordName(name) {
		var err error
		if x, _, err = r.Read("CommonModules/"+name+".xml", ""); err != nil {
			return false, err
		}
	}
	m, ok := tagText(x, "<ReturnValuesReuse>", "</ReturnValuesReuse>", false)
	return ok && m != "DontUse" && m != "", nil
}

// EventSubscriptions – подписки на события конфигурации и расширений: имя, событие (BeforeWrite, OnWrite, Posting
// ...), обработчик (CommonModule.Модуль.Процедура), источники – типы объектов («DocumentObject.Имя») и наборы
// («DocumentObject» – все документы), определяемый тип – его типами. Один раз на коммит (_event_subscriptions.json),
// файлы – параллельно.
func (r *Repo) EventSubscriptions() ([]EventSubscription, error) {
	r.mu.Lock()
	if r.eventSubsOK {
		defer r.mu.Unlock()
		return r.eventSubs, nil
	}
	r.mu.Unlock()
	v, err := r.Cached("_event_subscriptions.json", r.buildEventSubscriptions)
	if err != nil {
		return nil, err
	}
	var out []EventSubscription
	for _, x := range v.([]any) {
		o := x.(canon.Obj)
		s := func(k string) string { y, _ := o.Get(k); return y.(string) }
		ts, _ := o.Get("types")
		var types []string
		for _, t := range ts.([]any) {
			types = append(types, t.(string))
		}
		out = append(out, EventSubscription{Name: s("name"), Event: s("event"), Handler: s("handler"), Types: types})
	}
	r.mu.Lock()
	r.eventSubs, r.eventSubsOK = out, true
	r.mu.Unlock()
	return out, nil
}

func (r *Repo) buildEventSubscriptions() (any, error) {
	type item struct{ base, name string }
	conf, _, err := r.Read("Configuration.xml", "")
	if err != nil {
		return nil, err
	}
	exts, err := r.InExt("Configuration.xml")
	if err != nil {
		return nil, err
	}
	var items []item
	for _, n := range tagTexts(conf, "<EventSubscription>", "</EventSubscription>", true, false) {
		items = append(items, item{"", n})
	}
	for _, e := range exts {
		for _, n := range tagTexts(e.Text, "<EventSubscription>", "</EventSubscription>", true, false) {
			items = append(items, item{r.ExtRoot + "/" + e.Ext, n})
		}
	}
	texts, err := pmap(items, func(it item) (string, error) {
		t, _, err := r.Read("EventSubscriptions/"+it.name+".xml", it.base)
		return t, err
	})
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, x := range texts {
		for _, n := range tagTexts(x, "<v8:TypeSet>cfg:DefinedType.", "</v8:TypeSet>", true, false) {
			seen[n] = true
		}
	}
	defined := sortedKeys(seen)
	dt, err := pmap(defined, func(n string) ([]string, error) {
		x, _, err := r.DefinedType(n)
		return tagTexts(x, "<v8:Type>cfg:", "</v8:Type>", true, false), err
	})
	if err != nil {
		return nil, err
	}
	dtypes := map[string][]string{}
	for i, n := range defined {
		dtypes[n] = dt[i]
	}
	var out []canon.Obj
	done := map[string]bool{}
	for i, it := range items {
		x := texts[i]
		if done[py.Lower(it.name)] {
			continue // заимствованная расширением – та же подписка конфигурации
		}
		done[py.Lower(it.name)] = true
		ev, evOK := tagText(x, "<Event>", "</Event>", false)
		h, hOK := tagText(x, "<Handler>", "</Handler>", false)
		src := ""
		if _, rest, ok := strings.Cut(x, "<Source>"); ok {
			src, _, _ = strings.Cut(rest, "</Source>")
		}
		types := map[string]bool{}
		for _, t := range tagTexts(src, "<v8:Type>cfg:", "</v8:Type>", true, false) {
			types[t] = true
		}
		for _, s := range tagTexts(src, "<v8:TypeSet>cfg:", "</v8:TypeSet>", true, false) {
			if d, ok := strings.CutPrefix(s, "DefinedType."); ok {
				for _, t := range dtypes[d] {
					types[t] = true
				}
			} else {
				types[s] = true
			}
		}
		if evOK && hOK && strings.HasPrefix(h, "CommonModule.") {
			ts := []any{}
			for _, t := range sortedKeys(types) {
				ts = append(ts, t)
			}
			out = append(out, canon.O("name", it.name, "event", ev, "handler", h, "types", ts))
		}
	}
	slices.SortStableFunc(out, func(a, b canon.Obj) int {
		x, _ := a.Get("name")
		y, _ := b.Get("name")
		return strings.Compare(x.(string), y.(string))
	})
	res := []any{}
	for _, o := range out {
		res = append(res, o)
	}
	return res, nil
}

// Subscriptions – подписки на события объекта типа «DocumentObject.Имя» (по типу и по набору «DocumentObject»): имя,
// событие, общий модуль и процедура – по имени подписки (порядок между ними платформа не определяет).
func (r *Repo) Subscriptions(typeName string) ([]Subscription, error) {
	subs, err := r.EventSubscriptions()
	if err != nil {
		return nil, err
	}
	kind, _, _ := strings.Cut(typeName, ".")
	out := []Subscription{}
	for _, s := range subs {
		if !slices.Contains(s.Types, typeName) && !slices.Contains(s.Types, kind) {
			continue
		}
		parts := strings.Split(s.Handler, ".")
		if len(parts) < 3 {
			return nil, py.Raise("IndexError", "list index out of range")
		}
		out = append(out, Subscription{Name: s.Name, Event: s.Event, Module: parts[1], Proc: parts[2]})
	}
	return out, nil
}

var colorNS = map[string]string{"http://v8.1c.ru/8.1/data/ui/colors/web": "web",
	"http://v8.1c.ru/8.1/data/ui/colors/windows": "win", "http://v8.1c.ru/8.1/data/ui/style": "style"}

// StyleColor – цвет элемента стиля конфигурации (StyleItems/<Имя>.xml): «#hex», «web:Имя», «style:Имя»; ok=false –
// нет (None).
func (r *Repo) StyleColor(name string) (string, bool, error) {
	x := ""
	if isWordName(name) {
		var err error
		if x, _, err = r.Read("StyleItems/"+name+".xml", ""); err != nil {
			return "", false, err
		}
	}
	nsURI, val, ok := styleValue(x)
	if !ok {
		return "", false, nil
	}
	val = py.Strip(val)
	ns := colorNS[nsURI]
	if ns != "" && strings.Contains(val, ":") {
		_, rest, _ := strings.Cut(val, ":")
		return ns + ":" + rest, true, nil
	}
	return val, true, nil
}

// styleValue – re.search(r'<Value xsi:type="v8ui:Color"(?:\s+xmlns:(\w+)="([^"]+)")?>([^<]+)</Value>', x): адрес
// пространства имён (группа 2) и значение.
func styleValue(x string) (string, string, bool) {
	const open = `<Value xsi:type="v8ui:Color"`
	for i := 0; i < len(x); {
		j := strings.Index(x[i:], open)
		if j < 0 {
			break
		}
		at := i + j
		k := at + len(open)
		uri := ""
		// необязательная группа: \s+xmlns:(\w+)="([^"]+)"
		if g, u, ok := styleNS(x, k); ok {
			if v, ok := styleTail(x, g); ok {
				return u, v, true
			}
		}
		if v, ok := styleTail(x, k); ok {
			return uri, v, true
		}
		i = at + 1
	}
	return "", "", false
}

func styleNS(x string, k int) (int, string, bool) {
	s := k
	for s < len(x) {
		r, n := decodeRune(x[s:])
		if !py.IsSpace(r) {
			break
		}
		s += n
	}
	if s == k || !strings.HasPrefix(x[s:], "xmlns:") {
		return 0, "", false
	}
	s += len("xmlns:")
	w := s
	for w < len(x) {
		r, n := decodeRune(x[w:])
		if !py.IsWord(r) {
			break
		}
		w += n
	}
	if w == s || !strings.HasPrefix(x[w:], `="`) {
		return 0, "", false
	}
	v := w + 2
	e := strings.IndexByte(x[v:], '"')
	if e <= 0 {
		return 0, "", false
	}
	return v + e + 1, x[v : v+e], true
}

func styleTail(x string, k int) (string, bool) {
	if k >= len(x) || x[k] != '>' {
		return "", false
	}
	v := k + 1
	e := v
	for e < len(x) && x[e] != '<' {
		e++
	}
	if e > v && strings.HasPrefix(x[e:], "</Value>") {
		return x[v:e], true
	}
	return "", false
}

// ProperName – имя объекта метаданных так, как оно записано в конфигурации (имена 1С – без учёта регистра, а
// файловая система сервера регистр различает). Нет объекта в каталоге – имя как есть.
func (r *Repo) ProperName(t, name string) (string, error) {
	r.mu.Lock()
	ok := r.namesOK
	names := r.names
	r.mu.Unlock()
	if !ok {
		c, err := r.Catalog()
		if err != nil {
			return "", err
		}
		names = c.Objects
		r.mu.Lock()
		r.names, r.namesOK = names, true
		r.mu.Unlock()
	}
	if v, ok := names.Get(t + "." + py.Lower(name)); ok {
		return v, nil
	}
	return name, nil
}

// EnumXMLs – XML перечисления в конфигурации и расширениях – из них значения для данных сценария.
func (r *Repo) EnumXMLs(name string) ([]string, error) {
	name, err := r.ProperName("Enum", name)
	if err != nil {
		return nil, err
	}
	base, ok, err := r.Read("Enums/"+name+".xml", "")
	if err != nil {
		return nil, err
	}
	var out []string
	if ok {
		out = append(out, base)
	}
	ext, err := r.InExt("Enums/" + name + ".xml")
	if err != nil {
		return nil, err
	}
	for _, e := range ext {
		out = append(out, e.Text)
	}
	return out, nil
}

// DefinedType – XML определяемого типа (ОпределяемыйТип) – из него тип реквизита.
func (r *Repo) DefinedType(name string) (string, bool, error) {
	return r.Read("DefinedTypes/"+name+".xml", "")
}

// PrefetchDefinedTypes – определяемые типы, упомянутые в XML объекта и формы, – параллельно, а не по одному при
// разборе.
func (r *Repo) PrefetchDefinedTypes(texts ...string) error {
	set := map[string]bool{}
	for _, t := range texts {
		for _, n := range definedTypeRefs(t) {
			set[n] = true
		}
	}
	_, err := pmap(sortedKeys(set), func(n string) (bool, error) {
		_, ok, err := r.DefinedType(n)
		return ok, err
	})
	return err
}

// definedTypeRefs – re.findall(r"cfg:DefinedType\.(\w+)", t).
func definedTypeRefs(t string) []string {
	const lit = "cfg:DefinedType."
	var out []string
	for i := 0; i < len(t); {
		j := strings.Index(t[i:], lit)
		if j < 0 {
			break
		}
		v := i + j + len(lit)
		e := v
		for e < len(t) {
			r, n := decodeRune(t[e:])
			if !py.IsWord(r) {
				break
			}
			e += n
		}
		if e > v {
			out = append(out, t[v:e])
			i = e
			continue
		}
		i = i + j + 1
	}
	return out
}

// ---------- функциональные опции ----------

// FunctionalOptions – индекс опций: состав – строки <xr:Object> в XML опций основной конфигурации и расширений; один
// раз на коммит.
func (r *Repo) FunctionalOptions() (*FOIndex, error) {
	r.mu.Lock()
	if x := r.foIndex; x != nil {
		r.mu.Unlock()
		return x, nil
	}
	r.mu.Unlock()
	v, err := r.Cached("_functional_options.json", r.buildFOIndex)
	if err != nil {
		return nil, err
	}
	names, err := item(v, "names")
	if err != nil {
		return nil, err
	}
	by, err := item(v, "by_object")
	if err != nil {
		return nil, err
	}
	out := &FOIndex{}
	if out.Names, err = strList(names); err != nil {
		return nil, err
	}
	if out.ByObject, err = listDict(by); err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.foIndex = out
	r.mu.Unlock()
	return out, nil
}

func (r *Repo) buildFOIndex() (any, error) {
	by := py.NewDict[string, []string]()
	for _, g := range []string{"cf/FunctionalOptions/*.xml", "cfe/*/FunctionalOptions/*.xml"} {
		ms, err := r.SearchAll("<xr:Object>", g)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			text, err := item(m, "text")
			if err != nil {
				return nil, err
			}
			obj, ok := tagText(canon.PyStr(text), "<xr:Object>", "</xr:Object>", true)
			if !ok {
				continue
			}
			fp, err := item(m, "file_path")
			if err != nil {
				return nil, err
			}
			name := strings.TrimSuffix(rsplitLast(canon.PyStr(fp)), ".xml")
			k := py.Strip(obj)
			lst := by.SetDefault(k, []string{})
			if !slices.Contains(lst, name) {
				by.Set(k, append(lst, name))
			}
		}
	}
	set := map[string]bool{}
	for _, lst := range by.Values() {
		for _, n := range lst {
			set[n] = true
		}
	}
	res := canon.Obj{}
	for k, v := range by.All() {
		res = append(res, canon.KV{K: k, V: v})
	}
	return canon.O("names", sortedKeys(set), "by_object", res), nil
}

// FunctionalOptionLocations – {опция: где хранится значение} – все опции основной конфигурации и расширений:
// Constant.X – одно значение на базу, ресурс регистра или реквизит – опция с параметрами. Один раз на коммит.
func (r *Repo) FunctionalOptionLocations() (*py.Dict[string, string], error) {
	r.mu.Lock()
	if x := r.foLocs; x != nil {
		r.mu.Unlock()
		return x, nil
	}
	r.mu.Unlock()
	v, err := r.Cached("_functional_option_locations.json", func() (any, error) {
		out := canon.Obj{}
		seen := map[string]bool{}
		for _, g := range []string{"cf/FunctionalOptions/*.xml", "cfe/*/FunctionalOptions/*.xml"} {
			ms, err := r.SearchAll("<Location>", g)
			if err != nil {
				return nil, err
			}
			for _, m := range ms {
				text, err := item(m, "text")
				if err != nil {
					return nil, err
				}
				loc, ok := tagText(canon.PyStr(text), "<Location>", "</Location>", false)
				fp, err := item(m, "file_path")
				if err != nil {
					return nil, err
				}
				name := strings.TrimSuffix(rsplitLast(canon.PyStr(fp)), ".xml")
				if seen[name] {
					continue
				}
				seen[name] = true
				val := ""
				if ok {
					val = py.Strip(loc)
				}
				out = append(out, canon.KV{K: name, V: val})
			}
		}
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	d, err := strDict(v)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.foLocs = d
	r.mu.Unlock()
	return d, nil
}

// DescriptionLengths – {"Catalog.Имя": длина наименования} справочников и планов видов характеристик – по ней
// платформа выбирает ширину поля со ссылкой на них. Один раз на коммит.
func (r *Repo) DescriptionLengths() (*py.Dict[string, int], error) {
	v, err := r.Cached("_description_lengths.json", func() (any, error) {
		out := py.NewDict[string, int]()
		for _, t := range []string{"Catalog", "ChartOfCharacteristicTypes"} {
			d, _ := TypeDirs.Get(t)
			ms, err := r.SearchAll("<DescriptionLength>", "cf/"+d+"/*.xml")
			if err != nil {
				return nil, err
			}
			for _, m := range ms {
				text, err := item(m, "text")
				if err != nil {
					return nil, err
				}
				fp, err := item(m, "file_path")
				if err != nil {
					return nil, err
				}
				val, ok := descLength(canon.PyStr(text))
				path := canon.PyStr(fp)
				if _, rest, cut := strings.Cut(path, "/"+d+"/"); cut {
					path = rest
				}
				if ok && !strings.Contains(path, "/") {
					n, err := py.ParseInt(val)
					if err != nil {
						return nil, err
					}
					out.Set(t+"."+strings.TrimSuffix(path, ".xml"), int(n.Int64()))
				}
			}
		}
		res := canon.Obj{}
		for k, v := range out.All() {
			res = append(res, canon.KV{K: k, V: v})
		}
		return res, nil
	})
	if err != nil {
		return nil, err
	}
	o, ok := v.(canon.Obj)
	if !ok {
		return nil, py.Raise("TypeError", "длины – не словарь")
	}
	out := py.NewDict[string, int]()
	for _, kv := range o {
		n, ok := kv.V.(int64)
		if !ok {
			return nil, py.Raise("TypeError", "длина – не число")
		}
		out.Set(kv.K, int(n))
	}
	return out, nil
}

// descLength – re.search(r"<DescriptionLength>(\d+)</DescriptionLength>", text).
func descLength(text string) (string, bool) {
	const open, close = "<DescriptionLength>", "</DescriptionLength>"
	for i := 0; i < len(text); {
		j := strings.Index(text[i:], open)
		if j < 0 {
			break
		}
		v := i + j + len(open)
		e := v
		for e < len(text) {
			r, n := decodeRune(text[e:])
			if !py.IsDigit(r) {
				break
			}
			e += n
		}
		if e > v && strings.HasPrefix(text[e:], close) {
			return text[v:e], true
		}
		i += j + 1
	}
	return "", false
}

// SearchAll – все совпадения поиска по коду: первая страница, затем остальные параллельно, в порядке выдачи.
func (r *Repo) SearchAll(query, glob string) ([]canon.Obj, error) {
	first, err := r.codeSearch(query, glob, 0, Page)
	if err != nil {
		return nil, err
	}
	total := 0
	if t, _ := first.Get("total"); truthy(t) {
		n, ok := t.(int64)
		if !ok {
			return nil, py.Raise("TypeError", "'%s' object cannot be interpreted as an integer", typeName(t))
		}
		total = int(n)
	}
	var offs []int
	for off := Page; off < total; off += Page {
		offs = append(offs, off)
	}
	rest, err := pmap(offs, func(off int) (canon.Obj, error) { return r.codeSearch(query, glob, off, Page) })
	if err != nil {
		return nil, err
	}
	pages := append([]canon.Obj{first}, rest...)
	for _, p := range pages {
		sha, _ := p.Get("commit_sha")
		if s, ok := sha.(string); !ok || s != r.Sha {
			return nil, srcErr("%s: граф сменился во время чтения (%s вместо %s) – повторите с --refresh", r.Name,
				canon.PyStr(sha), r.Sha)
		}
		if cov, _ := p.Get("coverage"); cov == "partial" {
			notes, _ := p.Get("notes")
			return nil, srcErr("%s: поиск «%s» в %s вернул неполную выдачу: %s", r.Name, query, glob, canon.PyStr(notes))
		}
	}
	var out []canon.Obj
	for _, p := range pages {
		ms, _ := p.Get("matches")
		if !truthy(ms) {
			continue
		}
		for _, m := range ms.([]any) {
			o, ok := m.(canon.Obj)
			if !ok {
				return nil, py.Raise("TypeError", "совпадение – не словарь")
			}
			out = append(out, o)
		}
	}
	return out, nil
}

// FOValues – значения функциональных опций из продукта: значения, источники, заметки для отчёта. Не кешируется на
// диске: снимок и профиль меняются без смены графа.
func (r *Repo) FOValues() (*FOValues, error) {
	r.mu.Lock()
	if r.foValues != nil {
		defer r.mu.Unlock()
		return r.foValues, nil
	}
	r.mu.Unlock()
	status, payload, err := r.call()("POST", Templatize+"/functional-option-values",
		canon.O("repository_id", r.Name), DefaultTimeout, DefaultRetries)
	if err != nil {
		return nil, err
	}
	data := pyJSON(payload)
	res := &FOValues{Values: py.NewDict[string, any](), Sources: py.NewDict[string, any]()}
	if status != 200 {
		e, _, err := get(data, "error")
		if err != nil {
			return nil, err
		}
		es := ""
		if truthy(e) {
			es = canon.PyStr(e)
		}
		res.Notes = []string{py.RStrip("значения функциональных опций не получены: HTTP " + itoa(status) + " " + es)}
	} else {
		opts, _, err := get(data, "options")
		if err != nil {
			return nil, err
		}
		if truthy(opts) {
			o, ok := opts.(canon.Obj)
			if !ok {
				return nil, py.Raise("AttributeError", "'%s' object has no attribute 'items'", typeName(opts))
			}
			for _, kv := range dedup(o) {
				val, _, err := get(kv.V, "value")
				if err != nil {
					return nil, err
				}
				if val != nil {
					res.Values.Set(kv.K, val)
				}
			}
			for _, kv := range dedup(o) {
				if !res.Values.Has(kv.K) {
					continue
				}
				src, _, _ := get(kv.V, "source")
				if s, ok := src.(string); ok {
					if v, ok := FOSources.Get(s); ok {
						res.Sources.Set(kv.K, v)
						continue
					}
				}
				res.Sources.Set(kv.K, src)
			}
		}
		var notes []string
		if sd, _, _ := get(data, "snapshot_date"); truthy(sd) {
			notes = append(notes, "снимок инфобазы от "+canon.PyStr(sd))
		}
		if p, _, _ := get(data, "profile"); truthy(p) {
			upd, _, err := get(p, "updated_at")
			if err != nil {
				return nil, err
			}
			if !truthy(upd) {
				upd = ""
			}
			head, err := first10(upd)
			if err != nil {
				return nil, err
			}
			note := "профиль конфигурации от " + head
			if n, _, _ := get(p, "note"); truthy(n) {
				note += " (" + canon.PyStr(n) + ")"
			}
			notes = append(notes, note)
		}
		if pe, _, _ := get(data, "profile_error"); truthy(pe) {
			notes = append(notes, "профиль не прочитан: "+canon.PyStr(pe))
		}
		msg := "ни снимка инфобазы, ни профиля – все опции не заданы"
		if len(notes) > 0 {
			msg = strings.Join(notes, "; ")
		}
		res.Notes = []string{"значения функциональных опций: " + msg}
	}
	r.mu.Lock()
	if r.foValues == nil {
		r.foValues = res
	}
	res = r.foValues
	r.mu.Unlock()
	return res, nil
}

// dedup – пары словаря JSON как у dict Python: повтор ключа – последнее значение на месте первого.
func dedup(o canon.Obj) canon.Obj {
	idx := map[string]int{}
	out := canon.Obj{}
	for _, kv := range o {
		if i, ok := idx[kv.K]; ok {
			out[i].V = kv.V
			continue
		}
		idx[kv.K] = len(out)
		out = append(out, kv)
	}
	return out
}

// first10 – str(v)[:10] у строки (срез списка – список, у прочего – TypeError).
func first10(v any) (string, error) {
	switch x := v.(type) {
	case string:
		return py.Slice(x, 0, 10), nil
	case []any:
		return canon.PyRepr(x[:min(10, len(x))]), nil
	}
	return "", py.Raise("TypeError", "'%s' object is not subscriptable", typeName(v))
}

// Profile – профиль конфигурации в продукте (bsl-code-distributor /api/v1/profiles/<repository_id>) – особенности
// базы, которых нет в метаданных; нет профиля или сервис не ответил – {}. Не кешируется между процессами.
func (r *Repo) Profile() any {
	r.mu.Lock()
	if r.profileOK {
		defer r.mu.Unlock()
		return r.profile
	}
	r.mu.Unlock()
	status, payload, err := r.call()("GET", Distributor+"/api/v1/profiles/"+quote(r.Name), nil, 20*time.Second, 2)
	var p any = canon.Obj{}
	if err == nil && status == 200 {
		p = pyJSON(payload)
	}
	r.mu.Lock()
	if !r.profileOK {
		r.profile, r.profileOK = p, true
	}
	p = r.profile
	r.mu.Unlock()
	return p
}

// SessionAssumptions – допущения профиля о сеансе: {параметр сеанса: значение} – код формы читает их вместо
// неизвестного. «заполнено» – заполнено неизвестным значением типа параметра: {"\x00filled": типы}.
func (r *Repo) SessionAssumptions() (*py.Dict[string, any], error) {
	sp, _, err := get(r.Profile(), "session_parameters")
	if err != nil {
		return nil, err
	}
	out := py.NewDict[string, any]()
	if !truthy(sp) {
		return out, nil
	}
	o, ok := sp.(canon.Obj)
	if !ok {
		return nil, py.Raise("TypeError", "'%s' object is not iterable", typeName(sp))
	}
	for _, kv := range o {
		out.Set(kv.K, kv.V)
	}
	for _, k := range slices.Clone(out.Keys()) {
		v, _ := out.Get(k)
		if s, ok := v.(string); ok {
			if l := py.Lower(py.Strip(s)); l == "заполнено" || l == "filled" {
				types, err := r.SessionParameterTypes(k)
				if err != nil {
					return nil, err
				}
				ts := make([]any, len(types))
				for i, t := range types {
					ts[i] = t
				}
				out.Set(k, canon.O("\x00filled", ts))
			}
		}
	}
	return out, nil
}

// ProfileSig – отпечаток профиля – то, чем он меняет исполнение: опции и допущения о сеансе (12 знаков sha1).
func (r *Repo) ProfileSig() (string, error) {
	p := r.Profile()
	fo, _, err := get(p, "functional_options")
	if err != nil {
		return "", err
	}
	sp, _, _ := get(p, "session_parameters")
	h := sha1.Sum(canon.PyDumps(canon.O("functional_options", fo, "session_parameters", sp), true))
	return hex.EncodeToString(h[:])[:12], nil
}

// ---------- каталог объектов ----------

// ScheduledJob – регламентное задание (ScheduledJobs/<Имя>.xml): имя, синоним, MethodName «CommonModule.Модуль.Метод».
type ScheduledJob struct {
	Name, Title, Method string
}

var (
	reSchedJob    = pyre.MustCompile(`<ScheduledJob>([^<]+)</ScheduledJob>`, 0)
	reSchedMethod = pyre.MustCompile(`<MethodName>([^<]*)</MethodName>`, 0)
	reSchedTitle  = pyre.MustCompile(`<Synonym>\s*<v8:item>\s*<v8:lang>ru</v8:lang>\s*<v8:content>([^<]*)</v8:content>`, 0)
)

// ScheduledJob – scheduled_job: регламентное задание по имени без учёта регистра; ok=false – нет в конфигурации.
func (r *Repo) ScheduledJob(name string) (ScheduledJob, bool, error) {
	xml, _, err := r.Read("Configuration.xml", "")
	if err != nil {
		return ScheduledJob{}, false, err
	}
	if i := strings.Index(xml, "<ChildObjects>"); i >= 0 {
		xml = xml[i+len("<ChildObjects>"):]
	}
	proper := ""
	for _, n := range reSchedJob.FindAll(xml) {
		if py.Lower(n) == py.Lower(name) {
			proper = n
			break
		}
	}
	if proper == "" {
		return ScheduledJob{}, false, nil
	}
	text, _, err := r.Read("ScheduledJobs/"+proper+".xml", "")
	if err != nil || text == "" {
		return ScheduledJob{}, false, err
	}
	out := ScheduledJob{Name: proper, Title: Humanize(proper)}
	if m := reSchedMethod.Search(text); m != nil {
		out.Method = m.Group(1)
	}
	if m := reSchedTitle.Search(text); m != nil {
		out.Title = m.Group(1)
	}
	return out, true, nil
}

// Objects – [(тип, имя)] из Configuration.xml конфигурации и расширений.
func (r *Repo) Objects() ([]Object, error) {
	xml, ok, err := r.Read("Configuration.xml", "")
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, srcErr("на коммите графа нет Configuration.xml – это не выгрузка конфигуратора?")
	}
	ext, err := r.InExt("Configuration.xml")
	if err != nil {
		return nil, err
	}
	texts := []string{xml}
	for _, e := range ext {
		texts = append(texts, e.Text)
	}
	seen := map[Object]bool{}
	var out []Object
	for _, text := range texts {
		for _, tn := range tagPairs(afterChildObjects(text)) {
			o := Object{tn[0], tn[1]}
			if TypeDirs.Has(o.Type) && !seen[o] {
				seen[o] = true
				out = append(out, o)
			}
		}
	}
	return out, nil
}

// Synonyms – {(тип, имя): синоним} из графа метаданных; пусто, если граф не ответил (SourceError); другая ошибка –
// наружу, как исключение Python.
func (r *Repo) Synonyms() (*py.Dict[Object, string], error) {
	r.mu.Lock()
	if r.synonyms != nil {
		defer r.mu.Unlock()
		return r.synonyms, nil
	}
	r.mu.Unlock()
	res, err := r.synonymsLoad()
	var se *SourceError
	if errors.As(err, &se) {
		res = py.NewDict[Object, string]()
	} else if err != nil {
		return nil, err
	}
	r.mu.Lock()
	if r.synonyms == nil {
		r.synonyms = res
	}
	res = r.synonyms
	r.mu.Unlock()
	return res, nil
}

func (r *Repo) synonymsLoad() (*py.Dict[Object, string], error) {
	v, err := r.Cached("_synonyms.json", func() (any, error) {
		status, payload, err := r.call()("GET", Templatize+"/synonyms?repository_id="+quote(r.Name), nil,
			DefaultTimeout, DefaultRetries)
		if err != nil {
			return nil, err
		}
		var items any
		if status == 200 {
			if items, _, err = get(pyJSON(payload), "data"); err != nil {
				return nil, err
			}
		}
		out := []any{}
		if !truthy(items) {
			return out, nil
		}
		xs, ok := items.([]any)
		if !ok {
			return nil, py.Raise("TypeError", "data – не список")
		}
		for _, it := range xs {
			t, _, err := get(it, "type")
			if err != nil {
				return nil, err
			}
			ts, isStr := t.(string)
			if !isStr || !TypeDirs.Has(ts) {
				continue
			}
			syn, _, _ := get(it, "synonym")
			if !truthy(syn) {
				continue
			}
			s2, err := item(it, "synonym")
			if err != nil {
				return nil, err
			}
			name, err := item(it, "name")
			if err != nil {
				return nil, err
			}
			if pyEq(s2, name) {
				continue
			}
			out = append(out, []any{t, name, s2})
		}
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	xs, ok := v.([]any)
	if !ok {
		return nil, py.Raise("TypeError", "синонимы – не список")
	}
	res := py.NewDict[Object, string]()
	for _, x := range xs {
		row, ok := x.([]any)
		if !ok || len(row) != 3 {
			return nil, py.Raise("ValueError", "not enough values to unpack (expected 3)")
		}
		res.Set(Object{canon.PyStr(row[0]), canon.PyStr(row[1])}, canon.PyStr(row[2]))
	}
	return res, nil
}

// ---------- значения JSON → типы ----------

func strList(v any) ([]string, error) {
	xs, ok := v.([]any)
	if !ok {
		return nil, py.Raise("TypeError", "ожидался список")
	}
	out := make([]string, len(xs))
	for i, x := range xs {
		s, ok := x.(string)
		if !ok {
			return nil, py.Raise("TypeError", "ожидалась строка")
		}
		out[i] = s
	}
	return out, nil
}

func strDict(v any) (*py.Dict[string, string], error) {
	o, ok := v.(canon.Obj)
	if !ok {
		return nil, py.Raise("TypeError", "ожидался словарь")
	}
	out := py.NewDict[string, string]()
	for _, kv := range o {
		s, ok := kv.V.(string)
		if !ok {
			return nil, py.Raise("TypeError", "ожидалась строка")
		}
		out.Set(kv.K, s)
	}
	return out, nil
}

func listDict(v any) (*py.Dict[string, []string], error) {
	o, ok := v.(canon.Obj)
	if !ok {
		return nil, py.Raise("TypeError", "ожидался словарь")
	}
	out := py.NewDict[string, []string]()
	for _, kv := range o {
		l, err := strList(kv.V)
		if err != nil {
			return nil, err
		}
		out.Set(kv.K, l)
	}
	return out, nil
}
