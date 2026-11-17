// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/patch.py
//
// Прогон с правкой: исходники конфигурации на другом коммите или с правкой поверх коммита графа – слоем над
// Repo.ReadBytes (source.Repo.Overlay). Файлы, которые отличаются, – из правки, остальные – коммит графа. Индексы
// коммита (общие модули, подписки, опции, определяемые типы) – графа. Что поменялось в поведении – разница двух
// прогонов (diff.go), по всем входам – разница двух карт (CompareMaps).
package flows

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	ProcRe = pyre.MustCompile(`^[ \t]*(?:(?:Асинх|Async)[ \t]+)?(?:Процедура|Функция|Procedure|Function)[ \t]+(\w+)`,
		pyre.I|pyre.M)
	EndRe = pyre.MustCompile(`^[ \t]*(?:КонецПроцедуры|КонецФункции|EndProcedure|EndFunction)\b`, pyre.I|pyre.M)
)

// SameMin – разница карт: изменение у стольких переворотов и больше – одной строкой в разделе «Одинаково».
const SameMin = 3

var outcomeKinds = map[string]bool{"запись": true, "отказ": true} // разница карт: исход записи – первым разделом

// Overlay – overlay(repo, files): repo + {путь от корня репо (src/cf/...): содержимое; nil – файла нет} → копия repo,
// которая читает эти файлы из правки (пустой файл – не nil, а []byte{}).
func Overlay(repo *source.Repo, files map[string][]byte) *source.Repo {
	return repo.Overlay(func(rel, base string) ([]byte, bool, bool, error) {
		b := base
		if b == "" {
			b = repo.Root
		}
		if data, ok := files[b+"/"+rel]; ok {
			return data, data != nil, true, nil
		}
		return nil, false, false, nil // не из правки – repo.read_bytes исходного
	})
}

// pathStr – str(Path(p)): лишние «/» и «.» убраны, «..» – нет.
func pathStr(p string) string {
	root := ""
	switch {
	case strings.HasPrefix(p, "//") && !strings.HasPrefix(p, "///"):
		root, p = "//", p[2:]
	case strings.HasPrefix(p, "/"):
		root, p = "/", strings.TrimLeft(p, "/")
	}
	var segs []string
	for _, s := range strings.Split(p, "/") {
		if s != "" && s != "." {
			segs = append(segs, s)
		}
	}
	if out := root + strings.Join(segs, "/"); out != "" {
		return out
	}
	return "."
}

// ReadDir – read_dir: черновик – папка с файлами по путям от корня репо → {путь: содержимое} в порядке
// sorted(rglob) Python (по частям пути). roots – корни выгрузок репо (src/cf, src/cfe): файл вне них – ValueError.
func ReadDir(path string, roots []string) (*py.Dict[string, []byte], error) {
	var rels []string
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == path {
			return nil
		}
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			rel, _ := filepath.Rel(path, p)
			rels = append(rels, filepath.ToSlash(rel))
		}
		return nil
	})
	slices.SortFunc(rels, func(a, b string) int { return slices.Compare(strings.Split(a, "/"), strings.Split(b, "/")) })
	files := py.NewDict[string, []byte]()
	for _, rel := range rels {
		b, err := os.ReadFile(filepath.Join(path, filepath.FromSlash(rel)))
		if err != nil {
			return nil, err
		}
		files.Set(rel, b)
	}
	var stray []string
	for _, x := range rels {
		if !slices.ContainsFunc(roots, func(r string) bool { return strings.HasPrefix(x, r+"/") }) {
			stray = append(stray, x)
		}
	}
	if len(stray) > 0 {
		return nil, &py.Exc{Type: "ValueError", Msg: "файлы черновика не от корня репо (" + strings.Join(roots, ", ") +
			"): " + strings.Join(head(stray, 5), ", ")}
	}
	if files.Len() == 0 {
		return nil, &py.Exc{Type: "ValueError", Msg: "черновик " + pathStr(path) + ": файлов нет"}
	}
	return files, nil
}

// Changed – changed: файлы, которые отличаются между коммитами (bsl-code-distributor /git/compare, без отсева
// формального шума XML): [{"old_path", "new_path", "new_file", "deleted_file", "renamed_file", "diff"}].
func Changed(repo *source.Repo, baseRef, headRef string) ([]canon.Obj, error) {
	if headRef == "" {
		headRef = repo.Sha
	}
	status, payload, err := repo.Caller()("POST", source.Distributor+"/api/v1/git/compare",
		canon.O("repository_id", repo.Name, "base_ref", baseRef, "head_ref", headRef, "xml_noise_filter", false),
		300*time.Second, 1)
	if err != nil {
		return nil, err
	}
	data := source.PyJSON(payload)
	if status != 200 {
		detail := get(data, "detail")
		if _, ok := data.(canon.Obj); ok {
			if _, has := data.(canon.Obj).Get("detail"); !has {
				detail = ""
			}
		}
		return nil, &source.SourceError{Msg: "bsl-code-distributor /git/compare " + py.Slice(baseRef, 0, 12) + ".." +
			py.Slice(headRef, 0, 12) + ": HTTP " + strconv.Itoa(status) + " " + pstr(detail)}
	}
	var out []canon.Obj
	for _, d := range list(get(data, "diffs")) {
		o, _ := d.(canon.Obj)
		out = append(out, o)
	}
	return out, nil
}

// FileAt – file_at: файл (путь от корня репо) на коммите ref; ok=false – файла нет. Кеш – рядом с файлами коммита
// графа ($ENGINE_SRC_CACHE/<репо>/<ref>/files).
func FileAt(repo *source.Repo, ref, path string) ([]byte, bool, error) {
	cache := filepath.Join(source.CacheDir, repo.Name, ref, "files", path)
	miss := cache + ".404"
	if b, err := os.ReadFile(cache); err == nil {
		return b, true, nil
	}
	if _, err := os.Stat(miss); err == nil {
		return nil, false, nil
	}
	status, payload, err := repo.Caller()("POST", source.Distributor+"/api/v1/git/file",
		canon.O("repository_id", repo.Name, "ref", ref, "file_path", path), source.DefaultTimeout,
		source.DefaultRetries)
	if err != nil {
		return nil, false, err
	}
	if err := os.MkdirAll(filepath.Dir(cache), 0o777); err != nil {
		return nil, false, err
	}
	if status == 404 || status == 400 && (strings.Contains(string(payload), "does not exist") ||
		strings.Contains(string(payload), "but not in")) {
		f, err := os.Create(miss)
		if err != nil {
			return nil, false, err
		}
		return nil, false, f.Close()
	}
	if status != 200 {
		return nil, false, &source.SourceError{Msg: "bsl-code-distributor: " + path + "@" + py.Slice(ref, 0, 12) +
			" – HTTP " + strconv.Itoa(status)}
	}
	if err := os.WriteFile(cache, payload, 0o666); err != nil {
		return nil, false, err
	}
	return payload, true, nil
}

// AtCommit – at_commit: repo на коммите ref – файлы, которые отличаются от коммита графа, – с ref (по требованию),
// остальные – графа. diffs nil – спросить Changed.
func AtCommit(repo *source.Repo, ref string, diffs []canon.Obj) (*source.Repo, []canon.Obj, error) {
	if diffs == nil {
		var err error
		if diffs, err = Changed(repo, ref, repo.Sha); err != nil {
			return nil, nil, err
		}
		if diffs == nil {
			diffs = []canon.Obj{}
		}
	}
	paths := map[string]bool{}
	for _, d := range diffs {
		for _, k := range []string{"old_path", "new_path"} {
			if p := get(d, k); truthy(p) {
				paths[pstr(p)] = true
			}
		}
	}
	r := repo.Overlay(func(rel, base string) ([]byte, bool, bool, error) {
		b := base
		if b == "" {
			b = repo.Root
		}
		if path := b + "/" + rel; paths[path] {
			data, ok, err := FileAt(repo, ref, path)
			return data, ok, true, err
		}
		return nil, false, false, nil // не из разницы коммитов – repo.read_bytes исходного
	})
	return r, diffs, nil
}

// Procedures – procedures: {имя процедуры в нижнем регистре: текст от объявления до КонецПроцедуры / КонецФункции}.
func Procedures(text string) *py.Dict[string, string] {
	out := py.NewDict[string, string]()
	for _, m := range ProcRe.FindIter(text) {
		end := len(text)
		if e := EndRe.SearchAt(text, m.End(0)); e != nil {
			end = e.End(0)
		}
		out.Set(py.Lower(m.Group(1)), text[m.Start(0):end])
	}
	return out
}

// Split – _split: путь от корня репо → (корень выгрузки; "" – основная конфигурация, путь от него).
func Split(repo *source.Repo, path string) (string, string) {
	if strings.HasPrefix(path, repo.ExtRoot+"/") {
		ext, rel, _ := strings.Cut(path[len(repo.ExtRoot)+1:], "/")
		return repo.ExtRoot + "/" + ext, rel
	}
	if strings.HasPrefix(path, repo.Root+"/") {
		return "", path[len(repo.Root)+1:]
	}
	return "", path
}

// Edited – edited: процедуры модулей, которые правка меняет, добавляет или удаляет: {путь модуля: [имена]}.
func Edited(repoA, repoB *source.Repo, diffs []canon.Obj) (*py.Dict[string, []string], error) {
	out := py.NewDict[string, []string]()
	for _, d := range diffs {
		path := ""
		if p := get(d, "new_path"); truthy(p) {
			path = pstr(p)
		} else if p := get(d, "old_path"); truthy(p) {
			path = pstr(p)
		}
		if !strings.HasSuffix(py.Lower(path), ".bsl") {
			continue
		}
		base, rel := Split(repoA, path)
		ta, _, err := repoA.Read(rel, base)
		if err == nil {
			var tb string
			if tb, _, err = repoB.Read(rel, base); err == nil {
				a, b := Procedures(ta), Procedures(tb)
				names := map[string]bool{}
				for _, x := range []*py.Dict[string, string]{a, b} {
					for n := range x.All() {
						va, oka := a.Get(n)
						vb, okb := b.Get(n)
						if oka != okb || va != vb {
							names[n] = true
						}
					}
				}
				if len(names) > 0 {
					ns := make([]string, 0, len(names))
					for n := range names {
						ns = append(ns, n)
					}
					slices.Sort(ns)
					out.Set(path, ns)
				}
				continue
			}
		}
		if py.TypeOf(err) == "UnicodeDecodeError" {
			continue // модуль без исходного текста (поставляется скомпилированным): процедур не видно
		}
		return nil, err
	}
	return out, nil
}

// Proc – процедура модуля: путь файла от корня репо и имя в нижнем регистре.
type Proc struct{ Path, Name string }

// Ran – ran: процедуры, которые прогон исполнил (не упёрлись в бюджет исполнителя).
func Ran(b *Brief) map[Proc]bool {
	out := map[Proc]bool{}
	for i := 0; i < b.N; i++ {
		p := b.T.Calls.Proc[i]
		if BudgetStatus[b.Status[i]] {
			continue
		}
		path, ok := b.Path(p)
		if !ok {
			continue // модуль вида, которого нет в путях журнала
		}
		out[Proc{path, b.ProcLow(p)}] = true
	}
	return out
}

// SortedProcs – sorted(набор процедур).
func SortedProcs(s map[Proc]bool) []Proc {
	out := make([]Proc, 0, len(s))
	for p := range s {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Proc) int {
		if c := strings.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// Touched – какие процедуры правка изменила (Edited) и какие из них сценарий исполнил (Ran).
type Touched struct {
	Edited *py.Dict[string, []string]
	Ran    map[Proc]bool
}

// Markdown – markdown(title, d, touched): разница двух прогонов (DiffFacts) текстом: изменения поведения, затем
// служебное числом. touched nil – без строки об изменённых процедурах.
func Markdown(title string, d canon.Obj, touched *Touched) string {
	var main []any
	for _, c := range list(mustGet(d, "changes")) {
		if !truthy(mustGet(c, "service")) {
			main = append(main, c)
		}
	}
	out := []string{"# " + title}
	if len(main) > 0 {
		out = append(out, "Изменений поведения "+strconv.Itoa(len(main))+".")
	} else {
		out = append(out, "Поведение не изменилось.")
	}
	if touched != nil {
		var names, hit []Proc
		for path, ns := range touched.Edited.All() {
			for _, n := range ns {
				names = append(names, Proc{path, n})
			}
		}
		for _, x := range names {
			if touched.Ran[x] {
				hit = append(hit, x)
			}
		}
		s := "Изменённых процедур " + strconv.Itoa(len(names)) + ", сценарий исполнил " + strconv.Itoa(len(hit))
		if len(hit) > 0 {
			var xs []string
			for _, x := range head(hit, 12) {
				xs = append(xs, modName(x.Path)+"."+x.Name)
			}
			s += ": " + strings.Join(xs, ", ")
		} else {
			s += " – правка не на пути сценария, вывод о поведении – только для него"
		}
		out = append(out, s+".")
	}
	for _, c := range main {
		out = append(out, "- "+ChangeLine(c, false))
	}
	svc := newCounter[string]()
	for _, c := range list(mustGet(d, "changes")) {
		if truthy(mustGet(c, "service")) {
			svc.add(pstr(mustGet(c, "kind")), 1)
		}
	}
	if len(svc.keys) > 0 {
		var xs []string
		for _, k := range svc.keys {
			xs = append(xs, k+" "+strconv.Itoa(svc.get(k)))
		}
		out = append(out, "- служебное: "+strings.Join(xs, ", "))
	}
	if cs := get(d, "cascade"); truthy(cs) {
		out = append(out, "- следствие отмены записи: ушло фактов "+strconv.Itoa(len(list(cs))))
	}
	if ns := mustGet(d, "noise"); truthy(ns) {
		out = append(out, "- вне бюджета исполнителя в одном из прогонов: процедур "+strconv.Itoa(len(list(ns))))
	}
	return strings.Join(out, "\n") + "\n"
}

// ChangeLine – _line: изменение строкой; адрес – в коде «после», факт, которого «после» нет (или before), – в коде
// «до».
func ChangeLine(c any, before bool) string {
	at := pstr(mustGet(c, "at"))
	if at != "" && (before || pyEq(mustGet(c, "b"), "нет")) {
		at = "до: " + at
	}
	s := ""
	if truthy(get(c, "cascade")) {
		s = "при отмене записи в одном из прогонов: "
	}
	var ks []string
	for _, x := range list(mustGet(c, "key")) {
		ks = append(ks, pstr(x))
	}
	s += pstr(mustGet(c, "kind")) + " " + strings.Join(ks, " · ") + ": " + pstr(mustGet(c, "a")) + " → " +
		pstr(mustGet(c, "b"))
	if at != "" {
		s += " (" + at + ")"
	}
	return s
}

// First – first(m): перевороты первого шага карты (flips.build) – extra другой карты.
func First(m canon.Obj) []any {
	out := []any{}
	for _, f := range list(mustGet(m, "flips")) {
		if !truthy(get(f, "after")) {
			out = append(out, canon.O("label", mustGet(f, "label"), "input", mustGet(f, "input"),
				"spec", mustGet(f, "spec")))
		}
	}
	return out
}

// mapMain – изменения поведения переворота (changes и cascade, не служебные) по смыслу, без адреса.
func mapMain(f any) *py.Dict[string, canon.Obj] {
	out := py.NewDict[string, canon.Obj]()
	for _, part := range []string{"changes", "cascade"} {
		for _, c := range list(get(f, part)) {
			if truthy(mustGet(c, "service")) {
				continue
			}
			var ks []any
			for _, x := range list(mustGet(c, "key")) {
				ks = append(ks, pstr(x))
			}
			key := string(canon.Encode([]any{part, mustGet(c, "kind"), ks, pstr(mustGet(c, "a")),
				pstr(mustGet(c, "b"))}))
			out.Set(key, with(c.(canon.Obj), "cascade", part == "cascade"))
		}
	}
	return out
}

func behavior(f any) int {
	n := 0
	for _, c := range list(mustGet(f, "changes")) {
		if !truthy(mustGet(c, "service")) {
			n++
		}
	}
	return n
}

// CompareMaps – compare_maps(ma, mb): карты одного сценария до и после правки (flips.build) → {"changed": [{"label",
// "gone", "new", "error": [до, после]}], "only_a": [[метка, изменений поведения]], "only_b", "same", "runs", "hit":
// {метка: [[путь, процедура]]}}. Изменение переворота – по смыслу, без адреса.
func CompareMaps(ma, mb canon.Obj) canon.Obj {
	byLabel := func(m canon.Obj) *py.Dict[string, any] {
		out := py.NewDict[string, any]()
		for _, f := range list(mustGet(m, "flips")) {
			out.Set(pstr(mustGet(f, "label")), f)
		}
		return out
	}
	a, b := byLabel(ma), byLabel(mb)
	type tset struct {
		seen  map[string]bool
		items [][]any
	}
	hit := py.NewDict[string, *tset]() // процедура, которую правка убрала, исполняется только до неё
	add := func(label string, xs []any) {
		s, ok := hit.Get(label)
		if !ok {
			s = &tset{seen: map[string]bool{}}
			hit.Set(label, s)
		}
		for _, x := range xs {
			t := list(x)
			if k := string(canon.Encode(t)); !s.seen[k] {
				s.seen[k] = true
				s.items = append(s.items, t)
			}
		}
	}
	for _, m := range []canon.Obj{ma, mb} {
		add("базовый прогон", list(get(m, "base_hit")))
		for _, f := range list(mustGet(m, "flips")) {
			add(pstr(mustGet(f, "label")), list(get(f, "hit")))
		}
	}
	hits := canon.Obj{}
	for label, s := range hit.All() {
		if len(s.items) == 0 {
			continue
		}
		items := slices.Clone(s.items)
		slices.SortFunc(items, func(x, y []any) int {
			for i := 0; i < min(len(x), len(y)); i++ {
				if c := strings.Compare(pstr(x[i]), pstr(y[i])); c != 0 {
					return c
				}
			}
			return len(x) - len(y)
		})
		vs := make([]any, len(items))
		for i, t := range items {
			vs[i] = t
		}
		hits = append(hits, canon.KV{K: label, V: vs})
	}
	labels := map[string]bool{}
	for _, d := range []*py.Dict[string, any]{a, b} {
		for l := range d.All() {
			labels[l] = true
		}
	}
	changed, onlyA, onlyB, same := []any{}, []any{}, []any{}, 0
	for label, fa := range a.All() {
		fb, ok := b.Get(label)
		if !ok {
			onlyA = append(onlyA, []any{label, behavior(fa)})
			continue
		}
		ca, cb := mapMain(fa), mapMain(fb)
		gone, nw := []any{}, []any{}
		for k, c := range ca.All() {
			if !cb.Has(k) {
				gone = append(gone, c)
			}
		}
		for k, c := range cb.All() {
			if !ca.Has(k) {
				nw = append(nw, c)
			}
		}
		errs := []any{mustGet(fa, "error"), mustGet(fb, "error")}
		if len(gone) > 0 || len(nw) > 0 || !pyEq(errs[0], errs[1]) {
			changed = append(changed, canon.O("label", mustGet(fa, "label"), "gone", gone, "new", nw, "error", errs))
		} else {
			same++
		}
	}
	for label, fb := range b.All() {
		if !a.Has(label) {
			onlyB = append(onlyB, []any{label, behavior(fb)})
		}
	}
	return canon.O("changed", changed, "only_a", onlyA, "only_b", onlyB, "same", same, "runs", 1+len(labels),
		"hit", hits)
}

// Пределы MapMarkdown по умолчанию (map_markdown).
const (
	PerFlip   = 8
	Shown     = 20
	SameShown = 12
)

func orNet(v any) string {
	if truthy(v) {
		return pstr(v)
	}
	return "нет"
}

// MapMarkdown – map_markdown(title, d, base, per_flip, shown, same_shown): разница карт (CompareMaps) текстом.
func MapMarkdown(title string, d canon.Obj, base string, perFlip, shown, sameShown int) string {
	out := []string{"# " + title, "", "## Сценарий"}
	if ls := py.SplitLines(base); len(ls) > 1 {
		out = append(out, ls[1:]...)
	}
	out = append(out, "")
	if h, _ := mustGet(d, "hit").(canon.Obj); len(h) > 0 {
		set := map[string]bool{}
		var runs []string
		for _, kv := range h {
			runs = append(runs, kv.K)
			for _, x := range list(kv.V) {
				pn := list(x)
				if len(pn) != 2 {
					panic(&py.Exc{Type: "ValueError", Msg: "too many values to unpack (expected 2)"})
				}
				set[modName(pstr(pn[0]))+"."+pstr(pn[1])] = true
			}
		}
		names := make([]string, 0, len(set))
		for n := range set {
			names = append(names, n)
		}
		slices.Sort(names)
		s := "Правку исполнили прогонов " + strconv.Itoa(len(runs)) + " из " + pstr(mustGet(d, "runs"))
		if len(runs) <= 8 {
			s += " (" + strings.Join(runs, "; ") + ")"
		}
		out = append(out, s+": "+strings.Join(names, ", ")+".")
	} else {
		out = append(out, "Процедуры правки не исполнил ни один прогон карты – правка не на пути сценария и его "+
			"переворотов.")
	}
	errOf := func(c any, i int) any { return list(mustGet(c, "error"))[i] }
	var broken, rows []any
	for _, c := range list(mustGet(d, "changed")) {
		if truthy(errOf(c, 1)) && !truthy(errOf(c, 0)) {
			broken = append(broken, c)
		} else {
			rows = append(rows, c)
		}
	}
	if len(broken) > 0 {
		out = append(out, "", "## Сбой после правки")
		for _, c := range broken {
			out = append(out, "- "+pstr(mustGet(c, "label"))+": "+pstr(errOf(c, 1)))
		}
	}
	var outcome []string
	for _, c := range rows {
		if slices.ContainsFunc(append(slices.Clone(list(mustGet(c, "new"))), list(mustGet(c, "gone"))...),
			func(x any) bool { return outcomeKinds[pstr(mustGet(x, "kind"))] && !truthy(get(x, "cascade")) }) {
			outcome = append(outcome, pstr(mustGet(c, "label")))
		}
	}
	if len(outcome) > 0 {
		s := strings.Join(head(outcome, 12), "; ")
		if len(outcome) > 12 {
			s += "; ещё " + strconv.Itoa(len(outcome)-12)
		}
		out = append(out, "", "## Исход записи стал другим – "+strconv.Itoa(len(outcome)), s+".")
	}
	lines := make([][]string, len(rows))
	count := map[string]int{}
	for i, c := range rows {
		for _, x := range list(mustGet(c, "new")) {
			lines[i] = append(lines[i], "стало: "+ChangeLine(x, false))
		}
		for _, x := range list(mustGet(c, "gone")) {
			lines[i] = append(lines[i], "было: "+ChangeLine(x, true))
		}
		for _, x := range uniq(lines[i]) {
			count[x]++
		}
	}
	var common []string
	for x, n := range count {
		if n >= SameMin {
			common = append(common, x)
		}
	}
	slices.SortFunc(common, func(x, y string) int {
		if count[x] != count[y] {
			return count[y] - count[x]
		}
		return strings.Compare(x, y)
	})
	isCommon := map[string]bool{}
	for _, x := range common {
		isCommon[x] = true
	}
	if len(rows) > 0 {
		out = append(out, "", "## Поведение переворота стало другим – "+strconv.Itoa(len(rows)),
			"«стало: что – а → б» – после правки переворот меняет это так, до правки – нет; «было» – наоборот.")
	}
	if len(common) > 0 {
		out = append(out, "", "### Одинаково у нескольких переворотов")
		for _, x := range head(common, sameShown) {
			var labels []string
			for i, c := range rows {
				if slices.Contains(lines[i], x) {
					labels = append(labels, pstr(mustGet(c, "label")))
				}
			}
			s := "- " + x + " – у " + strconv.Itoa(len(labels)) + ": " + strings.Join(head(labels, 6), "; ")
			if len(labels) > 6 {
				s += "; ..."
			}
			out = append(out, s)
		}
		if len(common) > sameShown {
			out = append(out, "- ещё одинаковых изменений "+strconv.Itoa(len(common)-sameShown))
		}
	}
	type ownRow struct {
		c  any
		ls []string
	}
	var own []ownRow
	for i, c := range rows {
		var ls []string
		for _, x := range lines[i] {
			if !isCommon[x] {
				ls = append(ls, x)
			}
		}
		if len(ls) > 0 || !pyEq(errOf(c, 0), errOf(c, 1)) {
			own = append(own, ownRow{c, ls})
		}
	}
	slices.SortStableFunc(own, func(x, y ownRow) int { return len(y.ls) - len(x.ls) })
	for _, r := range head(own, shown) {
		out = append(out, "", "### "+pstr(mustGet(r.c, "label")))
		if !pyEq(errOf(r.c, 0), errOf(r.c, 1)) {
			out = append(out, "- сбой: "+orNet(errOf(r.c, 0))+" → "+orNet(errOf(r.c, 1)))
		}
		for _, x := range head(r.ls, perFlip) {
			out = append(out, "- "+x)
		}
		if len(r.ls) > perFlip {
			out = append(out, "- ещё "+strconv.Itoa(len(r.ls)-perFlip))
		}
	}
	if len(own) > shown {
		var xs []string
		for _, r := range own[shown:] {
			xs = append(xs, pstr(mustGet(r.c, "label"))+" ("+strconv.Itoa(len(r.ls))+")")
		}
		out = append(out, "", "Ещё переворотов со своими изменениями "+strconv.Itoa(len(own)-shown)+": "+
			strings.Join(xs, "; ")+".")
	}
	for _, part := range []struct{ key, head string }{{"only_b", "Только после правки"}, {"only_a", "Только до правки"}} {
		xs := list(mustGet(d, part.key))
		if len(xs) == 0 {
			continue
		}
		var items []string
		for _, x := range xs {
			ln := list(x)
			s := pstr(ln[0])
			if truthy(ln[1]) {
				s += " (" + pstr(ln[1]) + ")"
			}
			items = append(items, s)
		}
		out = append(out, "", "## "+part.head+" – "+strconv.Itoa(len(xs)), "«при X: Y» с одной стороны – вход Y код "+
			"читает после X только с этой стороны (или предел второго шага); в скобках – изменений поведения.",
			strings.Join(items, "; "))
	}
	out = append(out, "", "Переворотов без разницы: "+pstr(mustGet(d, "same"))+".")
	return strings.Join(out, "\n") + "\n"
}

// modName – _mod: src/cf/Documents/Заказ/Ext/ObjectModule.bsl → Documents/Заказ/ObjectModule.
func modName(path string) string {
	parts := strings.Split(path, "/")
	var keep []string
	for i, x := range parts {
		if i >= 2 && x != "Ext" && x != "Form" {
			keep = append(keep, x)
		}
	}
	return strings.TrimSuffix(strings.Join(keep, "/"), ".bsl")
}
