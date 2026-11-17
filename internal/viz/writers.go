// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/writers.py
//
// Кто пишет регистр – по коду конфигурации и расширений (поиск по тексту, templatize code-search) до точек входа:
// событие объекта или набора записей, форма, команда, регламентное задание, подписка на событие; запуск процедуры по
// имени строкой (фоновое задание, очередь отложенных заданий) – переход в «в фоне».
//
// Место записи – набор или менеджер записи регистра («РегистрыСведений.Имя.СоздатьНаборЗаписей()», в модуле менеджера
// самого регистра – «СоздатьНаборЗаписей()»), у которого в той же процедуре есть «Записать», либо движения документа
// «Движения.Имя». Вверх – вызовы «Модуль.Процедура(» общих модулей и модулей менеджера, имя процедуры строкой, вызовы
// внутри модуля. Не находятся (заметка группы, а не догадка): имя регистра строкой или переменной
// («РегистрыСведений[Имя]»), набор, переданный в другую процедуру, вызов через переменную модуля.
package viz

import (
	"errors"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// wManagers – MANAGERS: вид метаданных → менеджер в коде.
var wManagers = map[string]string{"InformationRegister": "РегистрыСведений",
	"AccumulationRegister": "РегистрыНакопления", "AccountingRegister": "РегистрыБухгалтерии",
	"CalculationRegister": "РегистрыРасчета", "Document": "Документы", "Catalog": "Справочники",
	"DataProcessor": "Обработки", "Report": "Отчеты", "ChartOfCharacteristicTypes": "ПланыВидовХарактеристик",
	"ChartOfAccounts": "ПланыСчетов", "ChartOfCalculationTypes": "ПланыВидовРасчета",
	"BusinessProcess": "БизнесПроцессы", "Task": "Задачи", "ExchangePlan": "ПланыОбмена"}

// wDirType – DIR_TYPE: каталог выгрузки → вид метаданных.
var wDirType = func() map[string]string {
	out := map[string]string{}
	for k, v := range source.TypeDirs.All() {
		out[v] = k
	}
	return out
}()

// wEventWords – EVENT_WORDS: события модулей объекта, набора записей и менеджера: обработчик → словами (метка точки
// входа).
var wEventWords = map[string]string{"обработкапроведения": "проведение",
	"обработкаудаленияпроведения": "отмена проведения", "призаписи": "при записи", "передзаписью": "перед записью",
	"обработказаполнения": "заполнение", "прикопировании": "копирование", "передудалением": "перед удалением",
	"обработкапроверкизаполнения": "проверка заполнения", "приустановкеновогономера": "новый номер",
	"приустановкеновогокода": "новый код", "обработкаполученияформы": "получение формы"}

const (
	wMaxDepth    = 7   // вызовов от места записи до точки входа – не больше
	wBudget      = 200 // поисков по коду на регистр – не больше (дальше – заметка «не до конца»)
	wPerPlace    = 30  // поисков на одно место записи (подъём и «Запускают») – не больше: одно место не съедает все
	wFan         = 12  // мест вызова одной процедуры – не больше
	wLaunchDepth = 3   // кто запускает фоновое – вызовов вверх от места запуска не больше
	wItems       = 12  // пунктов в группе – не больше; остальные – заметкой по видам
	wGlob        = "**/*.bsl"
)

// wSearch – SEARCH: поисков по коду из слоя схем одновременно – не больше трёх: поиск идёт в общий дистрибьютор кода
// тестового контура, а параллельные поиски с параллельными страницами выдачи (до 64 сразу) 17.10.2026 раздули его до
// 21 ГБ – выселен.
var wSearch = make(chan struct{}, 3)

// wSearchAll – search_all: поиск по коду с ограничением одновременных (wSearch).
func wSearchAll(repo *source.Repo, query, glob string) ([]canon.Obj, error) {
	wSearch <- struct{}{}
	defer func() { <-wSearch }()
	return repo.SearchAll(query, glob)
}

var (
	reWPath = pyre.MustCompile(`(?:^|/)(?:cf|cfe/[^/]+)/(?P<dir>[A-Za-z]+)/(?P<name>[^/]+)/`+
		`(?:(?P<sub>Forms|Commands)/(?P<subname>[^/]+)/)?Ext/(?:Form/)?(?P<file>\w+)\.bsl$`, 0)
	reWHead    = pyre.MustCompile(`(?i)^\s*(?:Асинх\s+|Async\s+)?(?:Процедура|Функция|Procedure|Function)\s+([\wЁё]+)\s*\(`, 0)
	reWEnd     = pyre.MustCompile(`(?i)^\s*(?:КонецПроцедуры|КонецФункции|EndProcedure|EndFunction)\b`, 0)
	reWWrite   = pyre.MustCompile(`(?i)\.\s*(?:Записать|Write)\s*\(`, 0)
	reWExport  = pyre.MustCompile(`(?i)\)\s*(?:Экспорт|Export)\b`, 0)
	reWComment = pyre.MustCompile(`//.*`, 0)
	reWOwnMake = pyre.MustCompile(`(?<![\wЁё.])(?:СоздатьНаборЗаписей|СоздатьМенеджерЗаписи)\s*\(`, 0)
)

// wMod – модуль из пути (module_of): ("common", М) | ("object" | "manager" | "recordset", Тип, Имя) | ("form", Тип, Имя,
// Форма) | ("commonform", Форма) | ("command", Тип, Имя, Команда) | ("commoncommand", Команда); n – длина кортежа.
type wMod struct {
	k       string
	a, b, c string
	n       int
}

// at – mod[i] кортежа.
func (m wMod) at(i int) string {
	return [...]string{m.k, m.a, m.b, m.c}[i]
}

// last – mod[-1].
func (m wMod) last() string { return m.at(m.n - 1) }

// wModuleOf – module_of: путь файла из поиска → модуль; ok=false – None.
func wModuleOf(path string) (wMod, bool) {
	m := reWPath.Search(path)
	if m == nil {
		return wMod{}, false
	}
	d, n, f := m.Named("dir"), m.Named("name"), m.Named("file")
	sub, _ := m.NamedOK("sub")
	sn := m.Named("subname")
	switch d {
	case "CommonModules":
		return wMod{k: "common", a: n, n: 2}, true
	case "CommonForms":
		return wMod{k: "commonform", a: n, n: 2}, true
	case "CommonCommands":
		return wMod{k: "commoncommand", a: n, n: 2}, true
	}
	t, ok := wDirType[d]
	if !ok || t == "" {
		return wMod{}, false
	}
	switch sub {
	case "Forms":
		return wMod{k: "form", a: t, b: n, c: sn, n: 4}, true
	case "Commands":
		return wMod{k: "command", a: t, b: n, c: sn, n: 4}, true
	}
	kind := map[string]string{"ObjectModule": "object", "ManagerModule": "manager", "RecordSetModule": "recordset"}[f]
	if kind == "" {
		return wMod{}, false
	}
	return wMod{k: kind, a: t, b: n, n: 3}, true
}

// wModuleTitle – module_title: модуль словами – для пути и строки «Пишет»: «СтруктураЗаказа»,
// «Документ.ЭтапПроизводства2_2.МодульОбъекта».
func wModuleTitle(mod wMod) string {
	switch mod.k {
	case "common", "commonform", "commoncommand":
		return mod.a
	}
	ru, ok := ruOf[mod.a]
	if !ok {
		ru = mod.a
	}
	base := ru + "." + mod.b
	third := ""
	if mod.n > 3 {
		third = mod.c
	}
	switch mod.k {
	case "object":
		return base + ".МодульОбъекта"
	case "manager":
		return base + ".МодульМенеджера"
	case "recordset":
		return base + ".МодульНабораЗаписей"
	case "form":
		return base + ".Форма." + third
	case "command":
		return base + ".Команда." + third
	}
	panic(&py.Exc{Type: "KeyError", Msg: py.ReprStr(mod.k)})
}

// wProc – процедура модуля: имя, строки начала и конца (с 1), экспорт.
type wProc struct {
	name string
	a, b int
	exp  bool
}

// wProcedures – procedures: текст модуля → процедуры.
func wProcedures(text string) []wProc {
	var out []wProc
	var cur *wProc
	lines := strings.Split(text, "\n")
	for k0, ln := range lines {
		k := k0 + 1
		if m := reWHead.Match(ln); m != nil {
			head := strings.Join(lines[k-1:min(k+3, len(lines))], " ")
			cur = &wProc{name: m.Group(1), a: k, exp: reWExport.Search(head) != nil}
		} else if cur != nil && reWEnd.Match(ln) != nil {
			cur.b = k
			out = append(out, *cur)
			cur = nil
		}
	}
	return out
}

// wPlace – место в коде: модуль, путь файла, процедура, экспорт, начало, конец.
type wPlace struct {
	mod  wMod
	path string
	proc string
	exp  bool
	a, b int
}

type wQuery struct{ query, glob string }

type wKey struct {
	mod  wMod
	proc string
}

// wEntry – точка входа процедуры (up): kind – event | command | job | subscription | form | background | module.
type wEntry struct {
	kind, typ, name, label string
	chain                  []string
	launchers              []wPlace
}

// wFail – исключение Python не из SourceError: идёт до find (как у Python – из _lazy в expand).
type wFail struct{ err error }

func wThrow(err error) { panic(wFail{err}) }

func isSourceErr(err error) bool {
	var se *source.SourceError
	return errors.As(err, &se)
}

// wFinder – Finder: поиск писателей одного регистра: места записи и подъём до точек входа; тексты модулей – один раз.
type wFinder struct {
	repo     *source.Repo
	mu       sync.Mutex
	texts    map[string]string
	procs    map[string][]wProc
	searches int
	cut      bool
	notes    []string
	budget   int
	memo     map[wKey][]wEntry
	found    map[wQuery][]canon.Obj
	left     int
	entries  map[string][][2]string
}

func newFinder(repo *source.Repo) *wFinder {
	return &wFinder{repo: repo, texts: map[string]string{}, procs: map[string][]wProc{}, budget: wBudget,
		memo: map[wKey][]wEntry{}, found: map[wQuery][]canon.Obj{}, left: wPerPlace, entries: wEntryIndex(repo)}
}

var reWEntryTag = map[string]*pyre.Regexp{
	"MethodName": pyre.MustCompile(`<MethodName>CommonModule\.([\wЁё]+\.[\wЁё]+)</MethodName>`, 0),
	"Handler":    pyre.MustCompile(`<Handler>CommonModule\.([\wЁё]+\.[\wЁё]+)</Handler>`, 0)}

// wEntryIndex – entry_index: регламентные задания и подписки на события по процедуре общего модуля: {«модуль.процедура»
// в нижнем регистре: [[job | subscription, имя объекта]]} – два поиска по XML на коммит (кеш).
func wEntryIndex(repo *source.Repo) map[string][][2]string {
	got, err := repo.Cached("_viz/entry_index_v1.json", func() (any, error) {
		var keys []string
		by := map[string][]any{}
		for _, x := range [][3]string{{"job", "cf/ScheduledJobs/*.xml", "MethodName"},
			{"subscription", "cf/EventSubscriptions/*.xml", "Handler"}} {
			kind, glob, tag := x[0], x[1], x[2]
			hits, err := repo.SearchAll("<"+tag+">CommonModule.", glob)
			if err != nil {
				if isSourceErr(err) {
					continue
				}
				return nil, err
			}
			for _, h := range hits {
				m := reWEntryTag[tag].Search(strOr(jget(h, "text")))
				if m == nil {
					continue
				}
				fp := pyStr(jget(h, "file_path"))
				name := strings.TrimSuffix(fp[strings.LastIndex(fp, "/")+1:], ".xml")
				k := py.Lower(m.Group(1))
				if _, ok := by[k]; !ok {
					keys = append(keys, k)
				}
				by[k] = append(by[k], []any{kind, name})
			}
		}
		out := canon.Obj{}
		for _, k := range keys {
			out = append(out, canon.KV{K: k, V: by[k]})
		}
		return out, nil
	})
	if err != nil {
		if isSourceErr(err) {
			return map[string][][2]string{}
		}
		wThrow(err)
	}
	out := map[string][][2]string{}
	for _, k := range jlist(got) {
		var xs [][2]string
		for _, e := range jlist(jget(got, k.(string))) {
			p := jlist(e)
			xs = append(xs, [2]string{pyStr(p[0]), pyStr(p[1])})
		}
		out[k.(string)] = xs
	}
	return out
}

func (f *wFinder) note(query string, err error) string {
	return "поиск «" + query + "» не ответил: " + err.Error()
}

// searchSafe – search_safe: поиск места записи (до бюджета подъёма); заметка – результатом, в порядке запросов.
func (f *wFinder) searchSafe(query string) ([]canon.Obj, string, error) {
	got, err := wSearchAll(f.repo, query, wGlob)
	if err != nil {
		if !isSourceErr(err) {
			return nil, "", err
		}
		return []canon.Obj{}, f.note(query, err), nil
	}
	return got, "", nil
}

func (f *wFinder) search(query, glob string) []canon.Obj {
	q := wQuery{query, glob}
	if got, ok := f.found[q]; ok {
		return got
	}
	if f.searches >= f.budget || f.left <= 0 {
		f.cut = true
		return []canon.Obj{}
	}
	f.searches++
	f.left--
	got, err := wSearchAll(f.repo, query, glob)
	if err != nil {
		if !isSourceErr(err) {
			wThrow(err)
		}
		f.notes = append(f.notes, f.note(query, err))
		got = []canon.Obj{}
	}
	f.found[q] = got
	return got
}

// queries – поиски, которые сделает callers для процедуры (для подкачки заранее).
func (f *wFinder) queries(mod wMod, proc string, exp bool) []wQuery {
	if mod.k == "common" && exp {
		return []wQuery{{mod.a + "." + proc, wGlob}}
	}
	if mgr, ok := wManagers[mod.a]; mod.k == "manager" && exp && ok {
		return []wQuery{{mgr + "." + mod.b + "." + proc, wGlob}}
	}
	return nil
}

// prefetch – поиски вызовов мест одного уровня – параллельно, в пределах бюджета; затем тексты модулей выдачи.
func (f *wFinder) prefetch(places []wPlace) {
	var todo []wQuery
	seen := map[wQuery]bool{}
	for _, pl := range places {
		for _, q := range f.queries(pl.mod, pl.proc, pl.exp) {
			if !seen[q] {
				seen[q] = true
				if _, ok := f.found[q]; !ok {
					todo = append(todo, q)
				}
			}
		}
	}
	room := max(0, min(f.budget-f.searches, f.left))
	if len(todo) > room {
		f.cut = true
	}
	todo = todo[:min(len(todo), room)]
	f.searches += len(todo)
	f.left -= len(todo)
	type res struct {
		hits []canon.Obj
		note string
	}
	got, err := source.Pmap(todo, func(q wQuery) (res, error) {
		hits, err := wSearchAll(f.repo, q.query, q.glob)
		if err != nil {
			if !isSourceErr(err) {
				return res{}, err
			}
			return res{[]canon.Obj{}, f.note(q.query, err)}, nil
		}
		return res{hits, ""}, nil
	})
	if err != nil {
		wThrow(err)
	}
	// заметки – в порядке запросов (у Python – в порядке завершения потоков: PYBUGS.md)
	for _, r := range got {
		if r.note != "" {
			f.notes = append(f.notes, r.note)
		}
	}
	var paths []string
	for i, q := range todo {
		f.found[q] = got[i].hits
	}
	for _, q := range todo {
		for _, h := range f.found[q] {
			if p := pyStr(jget(h, "file_path")); strings.HasSuffix(p, ".bsl") {
				paths = append(paths, p)
			}
		}
	}
	f.load(paths)
}

// load – тексты модулей – параллельно (чтение из дистрибьютора – по файлу).
func (f *wFinder) load(paths []string) {
	var todo []string
	seen := map[string]bool{}
	f.mu.Lock()
	for _, p := range paths {
		if _, ok := f.texts[p]; !ok && !seen[p] {
			seen[p] = true
			todo = append(todo, p)
		}
	}
	f.mu.Unlock()
	if _, err := source.Pmap(todo, func(p string) (string, error) { return f.textErr(p) }); err != nil {
		wThrow(err)
	}
}

func (f *wFinder) text(path string) string {
	s, err := f.textErr(path)
	if err != nil {
		wThrow(err)
	}
	return s
}

// textErr – text: текст модуля по пути из поиска; не прочитан – "".
func (f *wFinder) textErr(path string) (string, error) {
	f.mu.Lock()
	if s, ok := f.texts[path]; ok {
		f.mu.Unlock()
		return s, nil
	}
	f.mu.Unlock()
	rel := path
	for _, root := range []string{f.repo.Root, f.repo.ExtRoot} {
		if strings.HasPrefix(path, root+"/") {
			rel = path[len(root)+1:]
			break
		}
	}
	var text string
	var err error
	if strings.HasPrefix(path, f.repo.ExtRoot+"/") {
		ext, r, ok := strings.Cut(rel, "/")
		if !ok {
			return "", py.Raise("ValueError", "not enough values to unpack (expected 2, got 1)")
		}
		text, _, err = f.repo.Read(r, f.repo.ExtRoot+"/"+ext)
	} else {
		text, _, err = f.repo.Read(rel, "")
	}
	if err != nil { // except (SourceError, OSError)
		if py.TypeOf(err) != "" && !isSourceErr(err) {
			return "", err
		}
		text = ""
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.texts[path] = text
	return text, nil
}

// proceduresOf – procedures(text(path)) – один раз на файл.
func (f *wFinder) proceduresOf(path string) []wProc {
	text := f.text(path)
	f.mu.Lock()
	defer f.mu.Unlock()
	if ps, ok := f.procs[path]; ok {
		return ps
	}
	ps := wProcedures(text)
	f.procs[path] = ps
	return ps
}

// place – файл и строка → место; ok=false – None.
func (f *wFinder) place(path string, line int) (wPlace, bool) {
	mod, ok := wModuleOf(path)
	if !ok {
		return wPlace{}, false
	}
	for _, p := range f.proceduresOf(path) {
		b := p.b
		if b == 0 {
			b = p.a
		}
		if p.a <= line && line <= b {
			return wPlace{mod, path, p.name, p.exp, p.a, p.b}, true
		}
	}
	return wPlace{}, false
}

// wWrite – место записи: модуль, путь, процедура, экспорт, строка.
type wWrite struct {
	mod        wMod
	path, proc string
	exp        bool
	line       int
}

func hitLine(h canon.Obj) int {
	if n, ok := intOf(jget(h, "line")); ok && n != 0 {
		return int(n)
	}
	return 0
}

// writes – процедуры, которые пишут регистр t.name.
func (f *wFinder) writes(t, name string) []wWrite {
	mgr := wManagers[t]
	var out []wWrite
	seen := map[wKey]bool{}
	add := func(pl wPlace, ok bool, line int, check bool) {
		if !ok {
			return
		}
		lines := strings.Split(f.text(pl.path), "\n")
		b := pl.b
		if b == 0 {
			b = pl.a
		}
		lo, hi := min(pl.a-1, len(lines)), min(b, len(lines))
		body := strings.Join(lines[lo:max(lo, hi)], "\n")
		if check && reWWrite.Search(body) == nil {
			return // набор создают, но не записывают (читают, сравнивают)
		}
		k := wKey{pl.mod, pl.proc}
		if !seen[k] {
			seen[k] = true
			out = append(out, wWrite{pl.mod, pl.path, pl.proc, pl.exp, line})
		}
	}
	qs := []string{mgr + "." + name + ".СоздатьНаборЗаписей", mgr + "." + name + ".СоздатьМенеджерЗаписи",
		"Движения." + name}
	type res struct {
		hits []canon.Obj
		note string
	}
	all, err := source.Pmap(qs, func(q string) (res, error) {
		hits, note, err := f.searchSafe(q)
		return res{hits, note}, err
	})
	if err != nil {
		wThrow(err)
	}
	var paths []string
	for i, r := range all {
		f.found[wQuery{qs[i], wGlob}] = r.hits
		if r.note != "" {
			f.notes = append(f.notes, r.note)
		}
		for _, h := range r.hits {
			paths = append(paths, pyStr(jget(h, "file_path")))
		}
	}
	f.load(paths)
	for i, x := range []struct {
		rx    string
		check bool
	}{{`\b` + mgr + `\.` + name + `\.СоздатьНаборЗаписей\s*\(`, true},
		{`\b` + mgr + `\.` + name + `\.СоздатьМенеджерЗаписи\s*\(`, true},
		{`\bДвижения\.` + name + `(?![\wЁё])`, false}} {
		re := pyre.Cached(x.rx, 0)
		for _, hit := range f.search(qs[i], wGlob) {
			if re.Search(strOr(jget(hit, "text"))) != nil {
				line := hitLine(hit)
				pl, ok := f.place(pyStr(jget(hit, "file_path")), line)
				add(pl, ok, line, x.check)
			}
		}
	}
	// модуль менеджера и набора записей самого регистра: методы менеджера без префикса
	dir, _ := source.TypeDirs.Get(t)
	for _, fname := range []string{"ManagerModule", "RecordSetModule"} {
		path := f.repo.Root + "/" + dir + "/" + name + "/Ext/" + fname + ".bsl"
		for k0, ln := range strings.Split(f.text(path), "\n") {
			if reWOwnMake.Search(ln) != nil {
				pl, ok := f.place(path, k0+1)
				add(pl, ok, k0+1, true)
			}
		}
	}
	return out
}

type wCaller struct {
	pl wPlace
	bg bool
}

// callers – кто вызывает процедуру: места (в фоне ли) и точки входа XML: [job | subscription, имя].
func (f *wFinder) callers(mod wMod, path, proc string, exp bool) ([]wCaller, [][2]string) {
	var places []wCaller
	var xml [][2]string
	own := pyre.Cached(`(?<![\wЁё.])`+pyre.Escape(proc)+`\s*\(`, 0)
	for k0, ln := range strings.Split(f.text(path), "\n") {
		if own.Search(reWComment.Sub("", ln, 0)) != nil && reWHead.Match(ln) == nil {
			if pl, ok := f.place(path, k0+1); ok && pl.proc != proc {
				places = append(places, wCaller{pl, false})
			}
		}
	}
	prefix := ""
	if mod.k == "common" && exp {
		prefix = mod.a
		// регламентные задания и подписки – по индексу XML на коммит (entry_index)
		xml = append(xml, f.entries[py.Lower(mod.a+"."+proc)]...)
	} else if mgr, ok := wManagers[mod.a]; mod.k == "manager" && exp && ok {
		prefix = mgr + "." + mod.b
	}
	if prefix != "" {
		// вызов «М.П(» и запуск по имени «"М.П"» – одним поиском, вид – по тексту строки
		call := pyre.Cached(`(?<![\wЁё.])`+pyre.Escape(prefix)+`\.`+pyre.Escape(proc)+`\s*\(`, 0)
		named := pyre.Cached(`"`+pyre.Escape(prefix)+`\.`+pyre.Escape(proc)+`"`, 0)
		for _, hit := range f.search(prefix+"."+proc, wGlob) {
			txt := strOr(jget(hit, "text"))
			bg := named.Search(txt) != nil
			if !bg && call.Search(txt) == nil {
				continue
			}
			pl, ok := f.place(pyStr(jget(hit, "file_path")), hitLine(hit))
			if ok && (bg || pl.mod != mod || pl.proc != proc) {
				places = append(places, wCaller{pl, bg})
			}
		}
	}
	var uniq []wCaller
	seen := map[wKey]bool{}
	for _, c := range places {
		k := wKey{c.pl.mod, c.pl.proc}
		if !seen[k] {
			seen[k] = true
			uniq = append(uniq, c)
		}
	}
	// ширина ограничена (FAN): места с точкой входа из индекса XML – первыми, чтобы не отрезались
	entry := func(c wCaller) bool {
		if c.pl.mod.k != "common" {
			return false
		}
		_, ok := f.entries[py.Lower(c.pl.mod.a+"."+c.pl.proc)]
		return ok
	}
	sort.SliceStable(uniq, func(i, j int) bool { return entry(uniq[i]) && !entry(uniq[j]) })
	return uniq[:min(len(uniq), wFan)], xml
}

// up – точки входа процедуры: подъём останавливается на запуске по имени (фоновое задание, очередь): процедура –
// точка «в фоне», кто её запускает – launchers (сводка – summary).
func (f *wFinder) up(mod wMod, path, proc string, exp bool, depth int, stack []wKey, limit int) []wEntry {
	key := wKey{mod, proc}
	if slices.Contains(stack, key) {
		return nil
	}
	if got, ok := f.memo[key]; ok {
		return got
	}
	me := wModuleTitle(mod) + "." + proc
	var out []wEntry
	ev, isEv := wEventWords[py.Lower(proc)]
	lp := py.Lower(proc)
	switch {
	case (mod.k == "object" || mod.k == "recordset" || mod.k == "manager") && isEv && ev != "":
		out = append(out, wEntry{kind: "event", typ: mod.a, name: mod.b, label: ev, chain: []string{me}})
	case (mod.k == "command" || mod.k == "commoncommand") && (lp == "обработкакоманды" || lp == "commandprocessing"):
		typ, name := "CommonCommand", mod.a
		if mod.k == "command" {
			typ, name = mod.a, mod.b
		}
		out = append(out, wEntry{kind: "command", typ: typ, name: name,
			label: "команда «" + source.Humanize(mod.last()) + "»", chain: []string{me}})
	default:
		var places []wCaller
		var xml [][2]string
		if depth < limit {
			places, xml = f.callers(mod, path, proc, exp)
		}
		for _, x := range xml {
			typ, label := "EventSubscription", "подписка на событие"
			if x[0] == "job" {
				typ, label = "ScheduledJob", "регламентное задание"
			}
			out = append(out, wEntry{kind: x[0], typ: typ, name: x[1], label: label, chain: []string{me}})
		}
		var direct, launchers []wPlace
		for _, c := range places {
			if c.bg {
				launchers = append(launchers, c.pl)
			} else {
				direct = append(direct, c.pl)
			}
		}
		f.prefetch(direct)
		if len(launchers) > 0 {
			t, n := "CommonModule", mod.a
			if mod.k != "common" && mod.n > 2 {
				t, n = mod.a, mod.b
			}
			out = append(out, wEntry{kind: "background", typ: t, name: n,
				label: "в фоне: «" + source.Humanize(proc) + "»", chain: []string{me}, launchers: launchers})
		}
		for _, c := range places {
			if c.bg {
				continue
			}
			for _, e := range f.up(c.pl.mod, c.pl.path, c.pl.proc, c.pl.exp, depth+1, append(slices.Clip(stack), key), limit) {
				e.chain = append(slices.Clone(e.chain), me)
				out = append(out, e)
			}
		}
		if len(out) == 0 {
			if mod.k == "form" || mod.k == "commonform" {
				typ, name := "CommonForm", mod.a
				if mod.k == "form" {
					typ, name = mod.a, mod.b
				}
				out = append(out, wEntry{kind: "form", typ: typ, name: name,
					label: "форма «" + source.Humanize(mod.last()) + "»", chain: []string{me}})
			} else {
				t, n := mod.a, mod.b
				if mod.k == "common" || mod.k == "commonform" || mod.k == "commoncommand" {
					t, n = "CommonModule", mod.a
				}
				label := "вызовы глубже"
				if depth < limit {
					label = "откуда вызывается, не найдено"
				}
				out = append(out, wEntry{kind: "module", typ: t, name: n, label: label, chain: []string{me}})
			}
		}
	}
	f.memo[key] = out
	return out
}

// summaryAt – summary с depth > 0: кто запускает процедуру по имени – словами и сколько мест без точки входа.
func (f *wFinder) summaryAt(launchers []wPlace, depth int, seen map[string]bool) ([]string, int) {
	var named []string
	others := 0
	for _, pl := range launchers[:min(len(launchers), wFan)] {
		for _, e := range f.up(pl.mod, pl.path, pl.proc, pl.exp, 0, nil, wLaunchDepth) {
			switch e.kind {
			case "job":
				named = append(named, "регламентное задание «"+source.Humanize(e.name)+"»")
			case "event":
				named = append(named, e.label+" «"+source.Humanize(e.name)+"»")
			case "subscription":
				named = append(named, "подписка «"+source.Humanize(e.name)+"»")
			case "background":
				k := e.chain[0]
				if seen[k] {
					continue
				}
				seen[k] = true
				if depth < 2 {
					sub, n := f.summaryAt(e.launchers, depth+1, seen)
					named = append(named, sub...)
					others += n
				} else {
					named = append(named, "фоновое «"+source.Humanize(k[strings.LastIndex(k, ".")+1:])+"»")
				}
			case "form", "command":
				named = append(named, e.label+" ("+source.Humanize(e.name)+")")
			default:
				others++
			}
		}
	}
	return named, others
}

var wRank = []string{"регламентное", "проведение", "при записи", "подписка", "команда", "форма"}

// summary – кто запускает процедуру по имени – словами: точки входа мест запуска (короткий подъём), по видам; запуск
// тоже фоновый – его запускающие (на уровень глубже).
func (f *wFinder) summary(launchers []wPlace) string {
	all, others := f.summaryAt(launchers, 0, map[string]bool{})
	var named []string
	for _, x := range all {
		if !slices.Contains(named, x) {
			named = append(named, x)
		}
	}
	rank := func(x string) int {
		for i, w := range wRank {
			if strings.HasPrefix(x, w) {
				return i
			}
		}
		return 9
	}
	sort.SliceStable(named, func(i, j int) bool { return rank(named[i]) < rank(named[j]) })
	text := strings.Join(named[:min(len(named), 6)], "; ")
	if len(named) > 6 {
		text += " и ещё " + itoa(len(named)-6)
	}
	if others > 0 {
		if text != "" {
			text += "; "
		}
		text += "ещё мест запуска, откуда вызов не найден: " + itoa(others)
	}
	if text == "" {
		return "места запуска не найдены"
	}
	return text
}

// wOrder – ORDER: порядок пунктов: что пишет регулярно и само – регламентное, фоновое, подписка, затем события,
// команды, формы.
var wOrder = map[string]int{"job": 0, "background": 1, "subscription": 2, "event": 3, "command": 4, "form": 5,
	"module": 6}

func wOrderOf(kind string) int {
	if n, ok := wOrder[kind]; ok {
		return n
	}
	return 9
}

var wKindWords = map[string]string{"job": "регламентные задания", "background": "в фоне", "subscription": "подписки",
	"event": "события объектов", "command": "команды", "form": "формы", "module": "без точки входа"}

// findWriters – find: кто пишет регистр → {"items": [{"type", "name", "label", "info": {"rows"}}], "notes"}: точка
// входа или фоновое задание, у каждой – путь вызовов, место записи, у фонового – кто его запускает.
func findWriters(repo *source.Repo, t, name string) (out any, err error) {
	if _, ok := wManagers[t]; !ok {
		return canon.O("items", []any{}, "notes", []any{}), nil
	}
	defer func() {
		if r := recover(); r != nil {
			w, ok := r.(wFail)
			if !ok {
				panic(r)
			}
			out, err = nil, w.err
		}
	}()
	f := newFinder(repo)
	type item struct {
		kind, typ, name   string
		labels, paths, at []string
		launchers         []wPlace
	}
	var items []*item
	index := map[[2]string]*item{}
	f.left = wBudget
	for _, w := range f.writes(t, name) {
		f.left = wPerPlace
		where := wModuleTitle(w.mod) + "." + w.proc + ":" + itoa(w.line)
		for _, e := range f.up(w.mod, w.path, w.proc, w.exp, 0, nil, wMaxDepth) {
			// один объект – один узел схемы: точки входа одного объекта – одним пунктом, метки вместе
			k := [2]string{e.typ, e.name}
			it, ok := index[k]
			if !ok {
				it = &item{kind: e.kind, typ: e.typ, name: e.name}
				index[k] = it
				items = append(items, it)
			}
			if !slices.Contains(it.labels, e.label) {
				it.labels = append(it.labels, e.label)
			}
			if wOrderOf(e.kind) < wOrderOf(it.kind) {
				it.kind = e.kind
			}
			if p := strings.Join(e.chain, " → "); !slices.Contains(it.paths, p) {
				it.paths = append(it.paths, p)
			}
			if !slices.Contains(it.at, where) {
				it.at = append(it.at, where)
			}
			var add []wPlace
			for _, pl := range e.launchers {
				if !slices.Contains(it.launchers, pl) {
					add = append(add, pl)
				}
			}
			it.launchers = append(it.launchers, add...)
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return wOrderOf(items[i].kind) < wOrderOf(items[j].kind) })
	rest := items[min(len(items), wItems):]
	res := []any{}
	for _, it := range items[:min(len(items), wItems)] {
		rows := []any{}
		for _, p := range it.paths[:min(len(it.paths), 3)] {
			rows = append(rows, []any{"Как пишет", p})
		}
		rows = append(rows, []any{"Где пишет", strings.Join(it.at[:min(len(it.at), 3)], ", ")})
		if len(it.launchers) > 0 {
			f.left = wPerPlace
			rows = append(rows, []any{"Запускают", f.summary(it.launchers)})
		}
		res = append(res, canon.O("type", it.typ, "name", it.name, "label", strings.Join(it.labels, "; "),
			"info", canon.O("rows", rows)))
	}
	notes := []any{"по коду конфигурации: имя регистра строкой или переменной и вызов через переменную модуля не находятся"}
	if len(rest) > 0 {
		var kinds []string
		by := map[string][]string{}
		for _, it := range rest {
			if _, ok := by[it.kind]; !ok {
				kinds = append(kinds, it.kind)
			}
			by[it.kind] = append(by[it.kind], source.Humanize(it.name))
		}
		sort.SliceStable(kinds, func(i, j int) bool { return wOrderOf(kinds[i]) < wOrderOf(kinds[j]) })
		var parts []string
		for _, k := range kinds {
			v := by[k]
			w, ok := wKindWords[k]
			if !ok {
				w = k
			}
			s := w + " (" + itoa(len(v)) + "): " + strings.Join(v[:min(len(v), 5)], ", ")
			if len(v) > 5 {
				s += " \u2026" // символ многоточия – как в тексте Python (байт в байт)
			}
			parts = append(parts, s)
		}
		notes = append(notes, "ещё "+itoa(len(rest))+": "+strings.Join(parts, "; "))
	}
	if f.cut {
		notes = append(notes, "поиск ограничен по глубине и числу мест – писателей и мест запуска может быть больше")
	}
	for _, n := range f.notes[:min(len(f.notes), 3)] {
		notes = append(notes, n)
	}
	return canon.O("items", res, "notes", notes), nil
}
