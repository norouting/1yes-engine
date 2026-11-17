// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/warm.py (journal – журнал сборок мастера; прогрев исходников – шаги 1–3, engine-service warm)
//
// Прогрев кеша исполнителя для прода (engine-go-prod на сервере): исходники нового коммита графа догружаются
// заранее, а не по файлу в первой сборке пользователя. Отдельный процесс (nice 19, таймер engine-go-warm-prod) с тем же
// $ENGINE_HOME, что у сервиса. Python-прогрев (CI warm-prod) грел кеш Python engine-prod, а Go брал его жёсткими
// ссылками (bin/service-links); с отказом от Python прогрев – свой (решение пользователя 30.10.2026).
//
// Шаги – как у Python: коммит графа (/cache/revision, затем code-search); исходники «горячего списка» коммита, если он
// не прогрет (нет отметки _warm.json или она старше FILES_TTL): из кеша теста (--peer) того же коммита, с прежнего
// коммита – что между коммитами не менялось (bsl-code-distributor /git/compare), остальное – по файлу; производные
// индексы коммита (каталог модулей, опции, синонимы, подсистемы...) и отметка «прогрето». Шага 4 (сборки мастера из
// журнала – производные кеши _memo и _editors на диске) нет: Go держит производные кеши сборок в памяти процесса.
package service

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/config"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/forms"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	journalMax = 256 * 1024 // JOURNAL_MAX: байт; длиннее – остаётся вторая половина

	warmFilesTTL  = 6 * time.Hour     // FILES_TTL: отметка о файлах старше – горячий список сверяется снова
	warmCommonMin = 2                 // COMMON_MIN: общий путь – есть в кешах стольких других конфигураций
	warmSettle    = 120 * time.Second // SETTLE: файл чужого кеша моложе – может быть ещё недописан, не копируется
	warmThreads   = 8                 // THREADS: запросов к bsl-code-distributor за раз
)

// warmDiffable – DIFFABLE: что видит сравнение коммитов bsl-code-distributor (/git/compare).
var warmDiffable = []string{".bsl", ".xml", ".bin"}

var reCommonModule = pyre.MustCompile(`<CommonModule>([^<]+)</CommonModule>`, 0)

// warmJournal – journal: строка журнала $ENGINE_HOME/builds.jsonl после удачной сборки мастера: конфигурация, объект,
// форма и команда печати – без ответов и данных аналитика. Сбой записи сборке не мешает.
func warmJournal(body canon.Obj) {
	or := func(v any, d any) any {
		if truthy(v) {
			return v
		}
		return d
	}
	answers, _ := or(get(body, "answers"), canon.Obj{}).(canon.Obj)
	row := canon.O("at", time.Now().Format("2006-01-02T15:04:05"), "repo", or(get(body, "repo"), ""),
		"base", or(get(body, "base"), ""), "form", or(get(body, "form"), nil),
		"print", or(get(answers, "print_command"), nil))
	p := filepath.Join(config.Home, "builds.jsonl")
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, err = f.Write(append(canon.PyDumps(row, false), '\n'))
	f.Close()
	if err != nil {
		return
	}
	if st, err := os.Stat(p); err == nil && st.Size() > journalMax {
		b, err := os.ReadFile(p)
		if err != nil {
			return
		}
		lines := strings.SplitAfter(string(b), "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		_ = source.WriteAtomic(p, []byte(strings.Join(lines[len(lines)/2:], "")))
	}
}

// journalRepos – конфигурации journal_forms: разные формы журнала, новые первыми (прогреву нужны только имена).
func journalRepos(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	lines := strings.Split(string(b), "\n")
	var out []string
	seen := map[string]bool{}
	for i := len(lines) - 1; i >= 0; i-- {
		v, err := canon.ParsePy(lines[i])
		if err != nil {
			continue
		}
		r, ok := v.(canon.Obj)
		if !ok || !truthy(get(r, "repo")) || !truthy(get(r, "base")) {
			continue
		}
		k := string(canon.Encode([]any{get(r, "repo"), get(r, "base"), get(r, "form"), get(r, "print")}))
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, canon.PyStr(get(r, "repo")))
	}
	return out
}

// ---------- что лежит в кешах ----------

// warmer – прогон прогрева: кеши (свой и теста), срок прогона, листинги каталогов конфигурации и общие пути.
type warmer struct {
	bases    []string
	peer     string
	threads  int
	deadline time.Time
	log      io.Writer
	listed   map[string]map[string]bool
	count    map[string]int
}

func (w *warmer) logf(format string, a ...any) {
	fmt.Fprintf(w.log, "%s %s\n", time.Now().Format("15:04:05"), fmt.Sprintf(format, a...))
}

// listing – {путь от корня репозитория: true – файл, false – маркер «нет файла»} каталога files/ коммита; cached – один
// раз на конфигурацию (чужие кеши и прежние коммиты за прогон почти не меняются, свой – читать заново; у Python – раз за
// прогон: листинги всех кешей держали бы в памяти гигабайты).
func (w *warmer) listing(files string, cached bool) map[string]bool {
	if m, ok := w.listed[files]; cached && ok {
		return m
	}
	out := map[string]bool{}
	n := len(files) + 1
	_ = filepath.WalkDir(files, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		f := d.Name()
		if strings.HasPrefix(f, ".") && strings.HasSuffix(f, ".tmp") {
			return nil
		}
		rel := strings.Clone(p[n:]) // без копии ключ держит в памяти весь абсолютный путь
		if k, ok := strings.CutSuffix(rel, ".404"); ok {
			if _, seen := out[k]; !seen {
				out[k] = false
			}
		} else {
			out[rel] = true
		}
		return nil
	})
	if cached {
		w.listed[files] = out
	}
	return out
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// warmCommits – commits: каталоги коммитов конфигурации name во всех кешах bases (те, где есть files/).
func warmCommits(bases []string, name string) []string {
	var out []string
	for _, b := range bases {
		ents, err := os.ReadDir(filepath.Join(b, name))
		if err != nil {
			continue
		}
		for _, e := range ents {
			c := filepath.Join(b, name, e.Name())
			if isDir(c) && isDir(filepath.Join(c, "files")) {
				out = append(out, c)
			}
		}
	}
	return out
}

// warmRoot – _root: корень выгрузки конфигурации из _graph.json кеша (нет – src/cf).
func warmRoot(base, name string) string {
	b, err := os.ReadFile(filepath.Join(base, name, "_graph.json"))
	if err != nil {
		return "src/cf"
	}
	v, err := canon.ParsePy(string(b))
	if err != nil || !truthy(get(v, "root")) {
		return "src/cf"
	}
	return canon.PyStr(get(v, "root"))
}

// rels – пути от корня выгрузки, которые сборки брали на коммитах конфигурации name во всех кешах.
func (w *warmer) rels(name string) map[string]bool {
	out := map[string]bool{}
	for _, b := range w.bases {
		root := warmRoot(b, name) + "/"
		for _, c := range warmCommits([]string{b}, name) {
			for p := range w.listing(filepath.Join(c, "files"), false) {
				if rel, ok := strings.CutPrefix(p, root); ok {
					out[rel] = true
				}
			}
		}
	}
	return out
}

// commonOf – Common.of: пути от корня выгрузки, которые сборки брали в кешах других конфигураций (хотя бы у
// COMMON_MIN). Сколько конфигураций брали путь – один раз за прогон, при первом вопросе, по конфигурации за раз (у
// Python – наборы путей всех конфигураций сразу).
func (w *warmer) commonOf(name string) map[string]bool {
	if w.count == nil {
		w.count = map[string]int{}
		seen := map[string]bool{}
		for _, b := range w.bases {
			ents, err := os.ReadDir(b)
			if err != nil {
				continue
			}
			for _, e := range ents {
				if seen[e.Name()] || !isDir(filepath.Join(b, e.Name())) {
					continue
				}
				seen[e.Name()] = true
				for r := range w.rels(e.Name()) {
					w.count[r]++
				}
			}
		}
	}
	own := w.rels(name)
	out := map[string]bool{}
	for r, c := range w.count {
		if own[r] {
			c--
		}
		if c >= warmCommonMin {
			out[r] = true
		}
	}
	return out
}

// allModules – all_modules: все общие модули конфигурации (состав Configuration.xml): описание и модуль – пути от
// корня выгрузки.
func allModules(repo *source.Repo) ([]string, error) {
	text, _, err := repo.Read("Configuration.xml", "")
	if err != nil {
		return nil, err
	}
	if i := strings.Index(text, "<ChildObjects>"); i >= 0 {
		text = text[i+len("<ChildObjects>"):]
	}
	var out []string
	for _, n := range reCommonModule.FindAll(text) {
		out = append(out, "CommonModules/"+n+".xml", "CommonModules/"+n+"/Ext/Module.bsl")
	}
	return out, nil
}

// hot – горячий список путей коммита repo: что сборки брали на коммитах этой конфигурации во всех кешах и общие пути
// других конфигураций, full – и все её общие модули; в корне выгрузки и в каждом расширении. Пути объектов вне состава
// конфигурации или расширения (и пути расширений, которых больше нет) – не в списке: исполнитель их не спрашивает.
func (w *warmer) hot(repo *source.Repo, full bool) (map[string]bool, error) {
	exts, err := repo.Extensions()
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, c := range warmCommits(w.bases, repo.Name) {
		for p := range w.listing(filepath.Join(c, "files"), true) {
			out[p] = true
		}
	}
	rels := w.commonOf(repo.Name)
	if full {
		mods, err := allModules(repo)
		if err != nil {
			return nil, err
		}
		for _, m := range mods {
			rels[m] = true
		}
	}
	for r := range rels {
		out[repo.Root+"/"+r] = true
		for _, e := range exts {
			out[repo.ExtRoot+"/"+e+"/"+r] = true
		}
	}
	keep := map[string]bool{}
	root, pre := repo.Root+"/", repo.ExtRoot+"/"
	for p := range out {
		if rest, ok := strings.CutPrefix(p, pre); ok {
			e, rel, _ := strings.Cut(rest, "/")
			if !slices.Contains(exts, e) {
				continue
			}
			if in, err := repo.InComposition(rel, e); err != nil {
				return nil, err
			} else if !in {
				continue
			}
		} else if rel, ok := strings.CutPrefix(p, root); ok {
			if in, err := repo.InComposition(rel, ""); err != nil {
				return nil, err
			} else if !in {
				continue
			}
		}
		keep[p] = true
	}
	return keep, nil
}

// ---------- исходники коммита ----------

// warmCopy – _copy: файлы и маркеры «нет файла» из каталога files/ другого кеша (только чтение) – в кеш коммита:
// непустые файлы, записанные не позже SETTLE назад (свежий может быть ещё недописан, пустой – недописанным при сбое).
// → что разрешено.
func warmCopy(src, dest string, paths []string, now time.Time) (map[string]bool, error) {
	done := map[string]bool{}
	if !isDir(src) {
		return done, nil
	}
	for _, p := range paths {
		s := filepath.Join(src, p)
		if st, err := os.Stat(s); err == nil {
			if st.Size() > 0 && now.Sub(st.ModTime()) > warmSettle {
				b, err := os.ReadFile(s)
				if err != nil {
					continue
				}
				if err := source.WriteAtomic(filepath.Join(dest, p), b); err != nil {
					return done, err
				}
				done[p] = true
			}
			continue
		}
		if _, err := os.Stat(s + ".404"); err == nil {
			m := filepath.Join(dest, p+".404")
			if err := os.MkdirAll(filepath.Dir(m), 0o777); err != nil {
				return done, err
			}
			f, err := os.OpenFile(m, os.O_CREATE|os.O_WRONLY, 0o666)
			if err != nil {
				return done, err
			}
			f.Close()
			done[p] = true
		}
	}
	return done, nil
}

// changed – пути, которые между коммитом baseSha и коммитом графа изменились, появились или исчезли (*.bsl, *.xml,
// *.bin), – bsl-code-distributor /git/compare без отсева «формального шума» XML; ok = false – сравнить не удалось.
func changed(repo *source.Repo, baseSha string) (map[string]bool, bool) {
	status, payload, err := repo.Caller()("POST", source.Distributor+"/api/v1/git/compare",
		canon.O("repository_id", repo.Name, "base_ref", baseSha, "head_ref", repo.Sha, "xml_noise_filter", false),
		300*time.Second, 1)
	if err != nil {
		return nil, false
	}
	data := pyJSON(payload)
	if status != 200 || truthy(get(data, "compare_timeout")) || strOrEmpty(get(data, "head_commit_sha")) != repo.Sha ||
		strOrEmpty(get(data, "base_commit_sha")) != baseSha {
		return nil, false
	}
	out := map[string]bool{}
	diffs, _ := get(data, "diffs").([]any)
	for _, d := range diffs {
		for _, k := range []string{"old_path", "new_path"} {
			if p := get(d, k); truthy(p) {
				out[canon.PyStr(p)] = true
			}
		}
	}
	return out, true
}

func diffable(p string) bool {
	return slices.ContainsFunc(warmDiffable, func(s string) bool { return strings.HasSuffix(p, s) })
}

// warmStats – счётчики warm_files: hot, peer, prev, file, miss, fail, late.
type warmStats struct{ hot, peer, prev, file, miss, fail, late int }

// warmFiles – warm_files: исходники горячего списка коммита repo в его кеш → (счётчики; первые сбои).
func (w *warmer) warmFiles(repo *source.Repo, full bool) (warmStats, []string, error) {
	dest := filepath.Join(repo.Cache, "files")
	have := w.listing(dest, false)
	hot, err := w.hot(repo, full)
	if err != nil {
		return warmStats{}, nil, err
	}
	var todo []string
	for p := range hot {
		if _, ok := have[p]; !ok {
			todo = append(todo, p)
		}
	}
	sort.Strings(todo)
	st := warmStats{hot: len(todo) + len(have)}
	drop := func(done map[string]bool) {
		todo = slices.DeleteFunc(todo, func(p string) bool { return done[p] })
	}
	if w.peer != "" && len(todo) > 0 { // а. кеш теста, тот же коммит
		done, err := warmCopy(filepath.Join(w.peer, repo.Name, repo.Sha, "files"), dest, todo, time.Now())
		if err != nil {
			return st, nil, err
		}
		st.peer += len(done)
		drop(done)
	}
	var prev []string
	for _, c := range warmCommits(w.bases, repo.Name) {
		if filepath.Base(c) != repo.Sha {
			prev = append(prev, c)
		}
	}
	if len(prev) > 0 && len(todo) > 0 { // б. прежний коммит: что не менялось
		best, bestN := prev[0], -1
		for _, c := range prev {
			if n := len(w.listing(filepath.Join(c, "files"), true)); n > bestN {
				best, bestN = c, n
			}
		}
		best = filepath.Base(best)
		if diff, ok := changed(repo, best); ok {
			var same []string
			for _, p := range todo {
				if diffable(p) && !diff[p] {
					same = append(same, p)
				}
			}
			for _, c := range prev {
				if filepath.Base(c) != best {
					continue
				}
				done, err := warmCopy(filepath.Join(c, "files"), dest, same, time.Now())
				if err != nil {
					return st, nil, err
				}
				st.prev += len(done)
				same = slices.DeleteFunc(same, func(p string) bool { return done[p] })
			}
			left := map[string]bool{}
			for _, p := range same {
				left[p] = true
			}
			for _, p := range todo {
				if !diffable(p) || diff[p] {
					left[p] = true
				}
			}
			todo = slices.DeleteFunc(todo, func(p string) bool { return !left[p] })
		}
	}
	var failed []string
	if len(todo) > 0 { // в. остальное – по файлу
		var mu sync.Mutex
		jobs := make(chan string)
		var wg sync.WaitGroup
		for range max(w.threads, 1) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for p := range jobs {
					if time.Now().After(w.deadline) {
						mu.Lock()
						st.late++
						mu.Unlock()
						continue
					}
					_, ok, err := repo.Fetch(p)
					mu.Lock()
					switch {
					case err != nil:
						st.fail++
						failed = append(failed, py.Slice(err.Error(), 0, 300))
					case ok:
						st.file++
					default:
						st.miss++
					}
					mu.Unlock()
				}
			}()
		}
		for _, p := range todo {
			jobs <- p
		}
		close(jobs)
		wg.Wait()
	}
	if len(failed) > 10 {
		failed = failed[:10]
	}
	return st, failed, nil
}

// warmIndexes – warm_indexes: производные индексы коммита (их считает и первая сборка, один раз на коммит) → [что не
// посчиталось].
func warmIndexes(repo *source.Repo) []string {
	ih := base.InitialHandlers
	conv := canon.O("flag", ih.Flag, "proc", ih.Proc, "add", ih.Add,
		"integration", []any{ih.Integration[0], ih.Integration[1]},
		"write", []any{ih.Write[0], ih.Write[1], ih.Write[2]})
	var bad []string
	for _, x := range []struct {
		name string
		fn   func() error
	}{
		{"расширения", func() error { _, err := repo.Extensions(); return err }},
		{"основные формы", func() error { _, err := repo.ConfigDefaults(); return err }},
		{"каталог модулей", func() error { _, err := repo.Catalog(); return err }},
		{"опции", func() error { _, err := repo.FunctionalOptions(); return err }},
		{"где хранятся опции", func() error { _, err := repo.FunctionalOptionLocations(); return err }},
		{"синонимы опций", func() error { forms.FoSynonyms(repo); return nil }},
		{"длины наименований", func() error { _, err := repo.DescriptionLengths(); return err }},
		{"подсистемы", func() error { _, err := repo.Subsystems(); return err }},
		{"состав подсистем", func() error { _, err := repo.SubsystemMembers(); return err }},
		{"синонимы", func() error { _, err := repo.Synonyms(); return err }},
		{"язык", func() error { _, _, err := repo.Language(); return err }},
		{"обработчики создания базы", func() error { _, err := repo.InitialHandlers(conv); return err }},
	} {
		if err := safeCall(x.fn); err != nil { // индекс посчитает первая сборка, прогрев – в следующий раз
			_, msg := errText(err)
			bad = append(bad, py.Slice(x.name+": "+msg, 0, 200))
		}
	}
	return bad
}

// safeCall – fn с исключением Python (panic) как ошибкой.
func safeCall(fn func() error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			if e, ok := p.(error); ok {
				err = e
			} else {
				err = fmt.Errorf("%v", p)
			}
		}
	}()
	return fn()
}

// warmStateOf – _state: отметка прогрева коммита (нет или не читается – пустая).
func warmStateOf(repo *source.Repo) canon.Obj {
	b, err := os.ReadFile(filepath.Join(repo.Cache, warmState))
	if err != nil {
		return canon.Obj{}
	}
	v, err := canon.ParsePy(string(b))
	if err != nil {
		return canon.Obj{}
	}
	o, _ := v.(canon.Obj)
	return o
}

// objSet – state[k] = v (dict.update: ключ на месте, новый – в конец).
func objSet(o canon.Obj, k string, v any) canon.Obj {
	for i := range o {
		if o[i].K == k {
			o[i].V = v
			return o
		}
	}
	return append(o, canon.KV{K: k, V: v})
}

func num(v any) float64 {
	switch x := v.(type) {
	case int64:
		return float64(x)
	case float64:
		return x
	}
	return 0
}

// warmRepo – warm_repo: шаги 2–3 для коммита графа repo → строка итога (ok = false – коммит уже прогрет). full – и все
// общие модули.
func (w *warmer) warmRepo(repo *source.Repo, full bool) (string, bool, error) {
	state := warmStateOf(repo)
	if v, _ := get(state, "version").(int64); v == warmVersion &&
		float64(time.Now().UnixNano())/1e9-num(get(state, "files_ts")) < warmFilesTTL.Seconds() &&
		(truthy(get(state, "full")) || !full) {
		return "", false, nil
	}
	t0 := time.Now()
	st, failed, err := w.warmFiles(repo, full)
	if err != nil {
		return "", false, err
	}
	bad := []string{"время прогона вышло"}
	if time.Now().Before(w.deadline) {
		bad = warmIndexes(repo)
	}
	took := time.Since(t0).Seconds()
	strs := func(ss []string) []any {
		out := []any{}
		for _, s := range ss {
			out = append(out, s)
		}
		return out
	}
	state = warmStateOf(repo)
	state = objSet(state, "version", int64(warmVersion))
	state = objSet(state, "files", canon.O("hot", int64(st.hot), "peer", int64(st.peer), "prev", int64(st.prev),
		"file", int64(st.file), "miss", int64(st.miss), "fail", int64(st.fail), "late", int64(st.late),
		"at", time.Now().Format("2006-01-02T15:04:05"), "took", math.Round(took*10)/10))
	state = objSet(state, "failed", strs(failed))
	state = objSet(state, "indexes_failed", strs(bad))
	if st.fail == 0 && st.late == 0 && len(bad) == 0 {
		state = objSet(state, "files_at", time.Now().Format("2006-01-02T15:04:05"))
		state = objSet(state, "files_ts", float64(time.Now().UnixNano())/1e9)
		state = objSet(state, "full", full)
	}
	if err := source.WriteAtomic(filepath.Join(repo.Cache, warmState), canon.PyDumpsIndent(state, 1)); err != nil {
		return "", false, err
	}
	line := fmt.Sprintf("горячих %d, из кеша теста %d, с прежнего коммита %d, скачано %d, нет файла %d", st.hot,
		st.peer, st.prev, st.file, st.miss)
	if st.fail > 0 {
		line += fmt.Sprintf(", сбоев %d", st.fail)
	}
	if st.late > 0 {
		line += fmt.Sprintf(", не успел %d", st.late)
	}
	if len(bad) > 0 {
		line += "; индексы: " + strings.Join(bad, "; ")
	}
	return line + fmt.Sprintf(" – %.0f с", time.Since(t0).Seconds()), true, nil
}

// ---------- прогон ----------

// warmConfigurations – configurations: конфигурации прогрева в порядке важности → (имена, те, что греются целиком – с
// общими модулями): журнал сборок и реестр приложения (ими пользуются – целиком), каталоги кешей (свой и теста),
// профили bsl-code-distributor (у каждой конфигурации продукта есть профиль).
func warmConfigurations(peer string) ([]string, map[string]bool) {
	out := journalRepos(filepath.Join(config.Home, "builds.jsonl"))
	if status, payload, err := source.Call("GET", config.GatewayURL+"/api/repo-config", nil, 15*time.Second,
		1); err == nil && status == 200 {
		rows, _ := get(pyJSON(payload), "data").([]any)
		for _, r := range rows {
			out = append(out, strOrEmpty(get(r, "repo_id")))
		}
	}
	full := map[string]bool{}
	for _, n := range out {
		full[n] = true
	}
	bases := []string{config.SrcCache}
	if peer != "" {
		bases = append(bases, peer)
	}
	for _, b := range bases {
		ents, err := os.ReadDir(b)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if isDir(filepath.Join(b, e.Name())) {
				out = append(out, e.Name())
			}
		}
	}
	if status, payload, err := source.Call("GET", source.Distributor+"/api/v1/profiles", nil, 20*time.Second,
		2); err == nil && status == 200 {
		rows, _ := pyJSON(payload).([]any)
		for _, p := range rows {
			if _, ok := p.(canon.Obj); ok {
				out = append(out, strOrEmpty(get(p, "repository_id")))
			}
		}
	}
	var names []string
	seen := map[string]bool{}
	for _, n := range out {
		if n != "" && !strings.HasPrefix(n, "_") && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	return names, full
}

// WarmRun – run: прогон прогрева; names – конфигурации (пусто – warmConfigurations), full – какие греть целиком (nil – по
// warmConfigurations).
func WarmRun(names []string, full map[string]bool, peer string, budget time.Duration, threads int, log io.Writer) {
	w := &warmer{peer: peer, threads: threads, deadline: time.Now().Add(budget), log: log,
		listed: map[string]map[string]bool{}, bases: []string{config.SrcCache}}
	if peer != "" {
		w.bases = append(w.bases, peer)
	}
	if len(names) == 0 {
		var auto map[string]bool
		names, auto = warmConfigurations(peer)
		if full == nil {
			full = auto
		}
	}
	w.logf("конфигураций %d", len(names))
	for _, name := range names {
		if time.Now().After(w.deadline) {
			w.logf("время прогона вышло – остальное в следующий раз")
			break
		}
		clear(w.listed) // листинги – на конфигурацию
		repo, err := source.New(name, false)
		if err == nil {
			var line string
			var did bool
			if line, did, err = w.warmRepo(repo, full[name]); err == nil && did {
				w.logf("%s %s: %s", name, cut(repo.Sha, 10), line)
			}
		}
		if err != nil { // у Python – SourceError; прочее Go тоже не роняет прогон остальных конфигураций
			_, msg := errText(err)
			w.logf("%s: %s", name, msg)
		}
	}
}

// WarmMain – python -m engine.service.warm: engine-service warm [--repo R ...] [--full R ...] [--peer КАТАЛОГ]
// [--budget С] [--threads N]. Второй прогрев рядом не идёт – выходит сразу (замок $ENGINE_HOME/warm.lock: по нему же
// сервис знает, что прогрев есть, и ждёт прогрева нового коммита – warmActive).
func WarmMain(argv []string, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet("engine-service warm", flag.ContinueOnError)
	fl.SetOutput(stderr)
	var repos, fulls multiFlag
	fl.Var(&repos, "repo", "только эти конфигурации (repository_id)")
	fl.Var(&fulls, "full", "греть целиком (с общими модулями) – по умолчанию журнал и реестр")
	peer := fl.String("peer", "", "кеш исходников теста – копировать оттуда сырые файлы (только чтение)")
	budget := fl.Float64("budget", 780, "секунд на прогон (остальное – в следующий)")
	threads := fl.Int("threads", warmThreads, "запросов к bsl-code-distributor за раз")
	if err := fl.Parse(argv); err != nil {
		return 2
	}
	base.Ext = true // кеши – как у продукта (engine-service)
	if err := os.MkdirAll(config.Home, 0o777); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	lock, err := os.OpenFile(filepath.Join(config.Home, "warm.lock"), os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer lock.Close()
	if err := warmLock(lock); err != nil {
		fmt.Fprintf(stdout, "%s прогрев уже идёт – выхожу\n", time.Now().Format("15:04:05"))
		return 0
	}
	var full map[string]bool
	if len(fulls) > 0 {
		full = map[string]bool{}
		for _, n := range fulls {
			full[n] = true
		}
	}
	WarmRun(repos, full, *peer, time.Duration(*budget*float64(time.Second)), *threads, stdout)
	return 0
}

// multiFlag – повторяемый флаг (argparse action="append").
type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }
