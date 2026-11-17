// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/check.py
//
// Проверка правки: что поменяет черновик агента или поменял накат – разница одного сценария и, с картой, разница карт
// до и после правки по всем входам (CompareMaps). Одно место для CLI (--patch, --commit), сервиса и бенча.
package flows

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Sides – sides(repo, ref, files, label): исходники до и после правки – накат (ref «A» или «A..B») или черновик (files –
// {путь от корня репо: содержимое} поверх коммита графа или коммита A; nil – не черновик) → (до, после, файлы правки,
// подпись).
func Sides(repo *source.Repo, ref string, files *py.Dict[string, []byte], label string) (*source.Repo, *source.Repo,
	[]canon.Obj, string, error) {
	refA, refB, _ := strings.Cut(ref, "..")
	if files != nil && refB != "" {
		return nil, nil, nil, "", &py.Exc{Type: "ValueError", Msg: "черновик – поверх одного коммита: A, а не A..B"}
	}
	before, moved := repo, []canon.Obj{}
	if refA != "" {
		var err error
		if before, moved, err = AtCommit(repo, refA, nil); err != nil {
			return nil, nil, nil, "", err
		}
	}
	or := func(a, b string) string {
		if a != "" {
			return a
		}
		return b
	}
	if files != nil {
		over := map[string][]byte{}
		var paths []canon.Obj
		var exts []string
		for k, v := range files.All() {
			over[k] = v
			paths = append(paths, canon.O("new_path", k))
			// своё (только Go): новое расширение черновика – src/cfe/<имя>/Configuration.xml
			if rest, ok := strings.CutPrefix(k, repo.ExtRoot+"/"); ok && repo.ExtRoot != repo.Root {
				if name, tail, _ := strings.Cut(rest, "/"); tail == "Configuration.xml" && name != "" {
					exts = append(exts, name)
				}
			}
		}
		after := Overlay(before, over)
		if exts != nil {
			if err := after.AddExtensions(exts); err != nil {
				return nil, nil, nil, "", err
			}
		}
		if err := extOverlayCatalogs(before, after); err != nil {
			return nil, nil, nil, "", err
		}
		return before, after, paths, "что поменяет " + label + " (файлов " +
			strconv.Itoa(files.Len()) + ") поверх " + py.Slice(or(refA, repo.Sha), 0, 12), nil
	}
	after := repo
	if refB != "" {
		var err error
		if after, _, err = AtCommit(repo, refB, nil); err != nil {
			return nil, nil, nil, "", err
		}
		if moved, err = Changed(repo, refA, refB); err != nil {
			return nil, nil, nil, "", err
		}
	}
	if err := extOverlayCatalogs(before, after); err != nil {
		return nil, nil, nil, "", err
	}
	return before, after, moved, "что поменял накат " + py.Slice(refA, 0, 12) + " → " +
		py.Slice(or(refB, repo.Sha), 0, 12) + " (файлов в разнице коммитов " + strconv.Itoa(len(moved)) + ")", nil
}

// extOverlayCatalogs – (только Go, base.Ext) каталоги сторон с объектами, которые коммит или черновик добавил в
// состав (source.ExtOverlayCatalog): иначе новый объект правки на пути «после» – «Поле объекта не обнаружено».
func extOverlayCatalogs(sides ...*source.Repo) error {
	if !base.Ext {
		return nil
	}
	for _, r := range sides {
		if err := r.ExtOverlayCatalog(); err != nil {
			return err
		}
	}
	return nil
}

// BaseMap – base_map(repo, spec, limit, paths): карта до правки для повторных проверок одного объекта: исполненные
// процедуры – по всем процедурам модулей paths (пути от корня репо).
func BaseMap(r *Runner, spec Spec, limit int, paths []string, procs int) (canon.Obj, error) {
	watch := map[Proc]bool{}
	for _, p := range paths {
		b, rel := Split(r.Repo, p)
		text, ok, err := r.Repo.Read(rel, b)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, &py.Exc{Type: "TypeError", Msg: "expected string or bytes-like object, got 'NoneType'"}
		}
		for n := range Procedures(text).All() {
			watch[Proc{p, n}] = true
		}
	}
	return Build(r, spec, BuildOpts{Limit: limit, Procs: procs, Second: true, Watch: watch})
}

// CheckOpts – параметры run: Limit – с картой (до Limit переворотов), BeforeMap – готовая карта до правки (BaseMap),
// Impact – и контексты записи вне формы, Full – разница по каждому прогону, а не отчёт по изменениям; Procs – горутин
// карты; Post – обработка итога прогона (Runner.Post).
type CheckOpts struct {
	Limit     int
	BeforeMap canon.Obj
	Impact    bool
	Full      bool
	Procs     int
	Post      func(*Run)
	// FormWords – (только Go, base.Ext) слова XML форм ветки (ImpactOpts.ExtFormWords)
	FormWords []string
	// CompileWas – (только Go, base.Ext) ошибки компиляции модуля до правки: их путь не обрывает ни до, ни после
	// (rt.Facts.CompileWas); nil – обрывает любая
	CompileWas CompileWas
	// AssumeSeen – (только Go, base.Ext) итог допущений сценария до и после правки (NewAssumeSeen); nil – не собирать
	AssumeSeen *rt.AssumeSeen
	// Stale – (только Go, base.Ext) объекты («Catalog.Имя»), чьи метаданные правка ветки меняет, а прогон их не
	// применяет: «нет в метаданных» по ним – без проверки (rt.Facts.Stale)
	Stale []string
	// ExtSites – (только Go, base.Ext) число контекстов прогонов вне формы (ImpactOpts.ExtSites)
	ExtSites func(contexts int) error
	// ExtShard – (только Go, base.Ext) раздача прогонов контекстов вне формы по экземплярам (ImpactOpts.ExtShard)
	ExtShard *ExtShard
}

// CompileWas – ошибки компиляции модуля в конфигурации до правки: вид (form, common, object, manager, recordset),
// тип объекта, имя объекта или общего модуля, форма (у вида form); ok=false – не знаем.
type CompileWas func(kind, typ, name, form string) (errs []rt.CompileErr, ok bool)

// caught – r.Run(spec) под except Exception: исключение ядра (паника) – ошибкой.
func caught(r *Runner, spec Spec) (run *Run, err error) {
	if e := base.CatchAny(func() { run, err = r.Run(spec) }); e != nil {
		return nil, e
	}
	return run, err
}

func editedObj(edited *py.Dict[string, []string]) canon.Obj {
	out := canon.Obj{}
	for k, v := range edited.All() {
		out = append(out, canon.KV{K: k, V: strs(v)})
	}
	return out
}

// keepWatch – [h for h in hs if tuple(h) in watch].
func keepWatch(hs []any, watch map[Proc]bool) []any {
	out := []any{}
	for _, h := range hs {
		x := list(h)
		if len(x) == 2 && watch[Proc{pstr(x[0]), pstr(x[1])}] {
			out = append(out, h)
		}
	}
	return out
}

// Check – run(before, after, moved, spec, title, limit, before_map, impact, full): разница сценария до и после правки;
// с картой – карты до и после на одних входах, поверх переворотов, где правка поменяла поведение (до ModesOver), –
// режимы сценария → (текст, данные: разница сценария или карт с "scenario", "maps", "edited", "impact"; "error" – после
// правки сценарий не исполнился).
func Check(before, after *source.Repo, moved []canon.Obj, spec Spec, title string, o CheckOpts) (string, canon.Obj,
	error) {
	edited, err := Edited(before, after, moved)
	if err != nil {
		return "", nil, err
	}
	ra, rb := NewRunner(before), NewRunner(after)
	ra.Post, rb.Post = o.Post, o.Post
	if base.Ext { // (base.Ext) итог и вход вызова процедур правки – в журнал прогонов: ext_callout.go
		w := extWatchOf(before, edited)
		ra.extWatch, rb.extWatch = w, w
		ra.extLines, rb.extLines = rt.NewExtLines(), rt.NewExtLines() // исполненные строки правки – ext_lines.go
		ra.compileWas, rb.compileWas = o.CompileWas, o.CompileWas
		ra.AssumeSeen, rb.AssumeSeen = o.AssumeSeen, o.AssumeSeen
		if len(o.Stale) > 0 {
			stale := map[string]bool{}
			for _, s := range o.Stale {
				stale[py.Lower(s)] = true
			}
			ra.extStale, rb.extStale = stale, stale
		}
		// итоги проверки компиляции модулей и ПовтИсп – на весь отчёт, по сторонам правки: прогоны контекстов
		// исполняли одно и то же заново (rt/ext_compile_disk.go, rt/ext_reuse.go)
		ra.CompileDisk, rb.CompileDisk = rt.NewCompileDisk(nil), rt.NewCompileDisk(nil)
		ra.extReuse, rb.extReuse = rt.NewReuseShared(), rt.NewReuseShared()
	}
	runA, err := caught(ra, spec)
	if err != nil {
		return "", nil, err
	}
	runB, err := caught(rb, spec)
	if err != nil {
		msg, ok := PyExcText(err)
		if !ok {
			return "", nil, err
		}
		return "# " + title + "\nПосле правки сценарий не исполнился: " + msg + "\n",
			canon.O("error", msg, "edited", editedObj(edited)), nil
	}
	if ra.extReuse != nil {
		rt.ReuseJoin(ra.extReuse, rb.extReuse)
	}
	d, err := Compare(runA, runB, slices.Clone(edited.Keys()))
	if err != nil {
		return "", nil, err
	}
	ba, err := NewBrief(runA, nil)
	if err != nil {
		return "", nil, err
	}
	bb, err := NewBrief(runB, nil)
	if err != nil {
		return "", nil, err
	}
	ran := Ran(ba)
	for k := range Ran(bb) {
		ran[k] = true
	}
	touched := &Touched{Edited: edited, Ran: ran}
	text := Markdown(title, d, touched)
	d = append(d, canon.KV{K: "edited", V: editedObj(edited)})
	baseName := ""
	if b := get(spec, "base"); truthy(b) {
		baseName = pstr(b)
	}
	// прогоны контекстов вне формы – одной памятью на run и over (как _BEFORE у Python), с нормализацией стенда
	impOpts := ImpactOpts{Procs: o.Procs, Memo: NewImpactMemo()}
	if base.Ext {
		impOpts.ExtSites = o.ExtSites
		if o.ExtShard != nil { // раздача прогонов: и строки правки, исполненные прогонами помощников, – ext_shard.go
			impOpts.ExtShard = o.ExtShard.with(ra.extLines, rb.extLines)
		}
	}
	if base.Ext && len(o.FormWords) > 0 {
		impOpts.ExtFormWords = map[string]bool{}
		for _, w := range o.FormWords {
			impOpts.ExtFormWords[py.Lower(w)] = true
		}
	}
	// (base.Ext) процедуры правки и ошибки компиляции до правки – и в прогоны контекстов: ext_callout.go, ext_compile.go
	if o.Post != nil || ra.extWatch != nil || ra.compileWas != nil || ra.extStale != nil {
		impOpts.Run = func(repo *source.Repo, s Spec) (*Run, error) {
			r := ra
			if repo == after {
				r = rb
			}
			run, err := scenarioWatch(repo, s, ra.extWatch, r.extLines, ra.compileWas, ra.AssumeSeen, r.CompileDisk,
				r.extReuse, ra.extStale)
			if err == nil && o.Post != nil {
				o.Post(run)
			}
			return run, err
		}
	}
	var imp canon.Obj
	if o.Impact { // процедуры, которые исполнил сценарий формы, засчитываются в покрытие
		more, data, err := ImpactRun(before, after, edited, ran, baseName, list(mustGet(d, "changes")), moved,
			impOpts)
		if err != nil {
			return "", nil, err
		}
		imp = data
		d = append(d, canon.KV{K: "impact", V: imp})
		text += "\n" + more
	}
	if base.Ext && o.Impact { // (base.Ext) сценарий на другом объекте (новый ↔ записанный; с картой – её переворот) и
		// формы, из которых вызывается неисполненная правка, – ext_reach.go
		form := ""
		if f := get(spec, "form"); truthy(f) {
			form = pstr(f)
		}
		var forms []any
		ran := maps.Clone(touched.Ran) // процедуры, которые исполнил сценарий формы
		mark := func(fs []any) {
			forms = append(forms, fs...)
			for _, f := range fs {
				for _, r := range list(mustGet(f, "ran")) {
					x := list(r)
					touched.Ran[Proc{pstr(x[0]), pstr(x[1])}] = true
				}
			}
		}
		var vbases []extWitBase // другой объект и ввод на основании – и сценарии для «при X»
		if v, b, ok := extVariant(spec, ra, rb, edited, o.Limit == 0); ok {
			mark([]any{v})
			vbases = append(vbases, b)
		}
		if v, b, ok := extBasis(spec, ra, rb, edited, o.Limit == 0); ok { // ввод на основании – ext_basis.go
			mark([]any{v})
			vbases = append(vbases, b)
		}
		// новый объект, которого не записала проверка заполнения, – с «заполнено» у обязательных: ext_unfilled.go
		if v, b, ok := extUnfilledVariant(spec, runA, ran, len(list(mustGet(d, "changes"))) > 0, ra, rb, edited,
			o.Limit == 0); ok {
			mark([]any{v})
			vbases = append(vbases, b)
		}
		// процедура правки, строк правки которой не исполнил ни один прогон, – как неисполненная: ext_lines.go
		reach, bases := extReach(before, after, edited,
			extLineHit(before, after, edited, repHit(touched, list(get(imp, "contexts")), nil), ra.extLines, rb.extLines),
			ra, rb, baseName, form)
		mark(reach)
		// (base.Ext) процедуры общих модулей, менеджеров и форм, до которых не дошёл никто, – вызовом напрямую
		direct, dbases := extDirect(before, after, edited, repHit(touched, list(get(imp, "contexts")), nil), ra, rb,
			baseName)
		mark(direct)
		bases = append(bases, dbases...)
		if o.Limit == 0 { // (base.Ext) сценарий формы «при X» по перебору значений правки модуля формы – ext_formwit.go
			bases = append(append([]extWitBase{{spec: spec, label: "сценарий формы", ran: ran}}, vbases...), bases...)
			mark(extFormWitness(before, after, edited, bases, ra, rb))
		}
		if len(forms) > 0 {
			d = append(d, canon.KV{K: "ext_forms", V: forms})
		}
	}
	if base.Ext { // (base.Ext) правка только в строках, которые вырезает препроцессор, – ext_pp_hidden.go
		if pp := extPPHidden(before, after, edited); len(pp) > 0 {
			d = append(d, canon.KV{K: "ext_pp", V: pp})
		}
	}
	if o.Limit == 0 {
		if o.Full {
			return text, d, nil
		}
		return ReportMarkdown(title, baseName, d, touched, nil), d, nil
	}
	watch := map[Proc]bool{}
	for p, ns := range edited.All() {
		for _, n := range ns {
			watch[Proc{p, n}] = true
		}
	}
	build := func(r *Runner, s Spec, bo BuildOpts) (canon.Obj, error) {
		bo.Watch, bo.Procs = watch, o.Procs
		return Build(r, s, bo)
	}
	var ma canon.Obj
	if o.BeforeMap != nil { // исполненные процедуры карты – по всем модулям объекта, здесь – только правки
		var fs []any
		for _, f := range list(mustGet(o.BeforeMap, "flips")) {
			fs = append(fs, with(f.(canon.Obj), "hit", keepWatch(list(mustGet(f, "hit")), watch)))
		}
		ma = with(o.BeforeMap, "base_hit", keepWatch(list(mustGet(o.BeforeMap, "base_hit")), watch), "flips", fs)
	} else if ma, err = build(ra, spec, BuildOpts{Limit: o.Limit, Second: true}); err != nil {
		return "", nil, err
	}
	mb, err := build(rb, spec, BuildOpts{Limit: o.Limit, Second: true, Extra: FlipsOf(First(ma))})
	if err != nil {
		return "", nil, err
	}
	addFlips := func(m canon.Obj, fs []any) canon.Obj {
		return with(m, "flips", append(slices.Clone(list(mustGet(m, "flips"))), fs...))
	}
	seen := map[string]bool{}
	for _, f := range list(mustGet(ma, "flips")) {
		seen[pstr(mustGet(f, "label"))] = true
	}
	var nw []any
	for _, f := range First(mb) {
		if !seen[pstr(mustGet(f, "label"))] {
			nw = append(nw, f)
		}
	}
	if len(nw) > 0 { // входы, которые добавила правка, – и до неё: иначе «только после» не отличить от нового поведения
		got, err := build(ra, spec, BuildOpts{Extra: FlipsOf(nw)})
		if err != nil {
			return "", nil, err
		}
		ma = addFlips(ma, list(mustGet(got, "flips")))
	}
	// второй шаг «при X: Y» только с одной стороны – и с другой: поверх X той стороны, разница – с X
	maps := []canon.Obj{ma, mb}
	runners := []*Runner{ra, rb}
	for s := range 2 {
		side, other := maps[s], maps[1-s]
		have := map[string]bool{}
		top := map[string]any{}
		for _, f := range list(mustGet(side, "flips")) {
			l := pstr(mustGet(f, "label"))
			have[l] = true
			if !truthy(get(f, "after")) {
				top[l] = f
			}
		}
		lone := py.NewDict[string, []any]()
		for _, f := range list(mustGet(other, "flips")) {
			a := get(f, "after")
			if a == nil {
				continue
			}
			if _, ok := top[pstr(a)]; ok && !have[pstr(mustGet(f, "label"))] {
				xs, _ := lone.Get(pstr(a))
				lone.Set(pstr(a), append(xs, f))
			}
		}
		for x, fs := range lone.All() {
			var extra []Flip
			for _, f := range fs {
				s, _ := mustGet(f, "spec").(canon.Obj)
				extra = append(extra, Flip{Label: strings.TrimPrefix(pstr(mustGet(f, "label")), "при "+x+": "),
					Input: list(mustGet(f, "input")), Spec: s})
			}
			ts, _ := mustGet(top[x], "spec").(canon.Obj)
			got, err := build(runners[s], ts, BuildOpts{Extra: extra})
			if err != nil {
				return "", nil, err
			}
			var add []any
			for _, g := range list(mustGet(got, "flips")) {
				add = append(add, with(g.(canon.Obj), "label", "при "+x+": "+pstr(mustGet(g, "label")), "after", x))
			}
			maps[s] = addFlips(maps[s], add)
		}
	}
	ma, mb = maps[0], maps[1]
	// где правка поменяла поведение – и в других режимах сценария (записанный, провести, обмен)
	m := CompareMaps(ma, mb)
	entry := map[string]canon.Obj{}
	for _, f := range list(mustGet(mb, "flips")) {
		entry[pstr(mustGet(f, "label"))] = f.(canon.Obj)
	}
	var over []string
	for _, c := range list(mustGet(m, "changed")) {
		e := list(mustGet(c, "error"))
		l := pstr(mustGet(c, "label"))
		if f, ok := entry[l]; ok && !truthy(e[0]) && !truthy(e[1]) && !pyEq(list(mustGet(f, "input"))[0], "mode") {
			over = append(over, l)
		}
	}
	hasAfter := func(l string) bool { _, ok := entry[l].Get("after"); return ok }
	slices.SortStableFunc(over, func(a, b string) int { return b2i(hasAfter(a)) - b2i(hasAfter(b)) })
	for _, label := range head(over, ModesOver) {
		at := label
		if hasAfter(label) {
			at = strings.Replace(py.Slice(label, 4, py.Len(label)), ": ", ", ", 1)
		}
		es, _ := mustGet(entry[label], "spec").(canon.Obj)
		for s := range 2 {
			got, err := build(runners[s], es, BuildOpts{ModesOnly: true})
			if err != nil {
				return "", nil, err
			}
			var add []any
			for _, f := range list(mustGet(got, "flips")) {
				add = append(add, with(f.(canon.Obj), "label", "при "+at+": "+pstr(mustGet(f, "label")), "after", label))
			}
			maps[s] = addFlips(maps[s], add)
		}
	}
	ma, mb = maps[0], maps[1]
	scen := canon.Obj{}
	for _, kv := range d {
		if kv.K != "edited" && kv.K != "impact" {
			scen = append(scen, kv)
		}
	}
	m = append(CompareMaps(ma, mb), canon.O("maps", []any{ma, mb}, "edited", editedObj(edited), "scenario", scen)...)
	if o.Impact { // контексты вне формы – и при входах переворотов, где правка поменяла исход записи
		ctxs := list(mustGet(imp, "contexts"))
		said := list(get(imp, "edit_inputs"))
		var inps []canon.KV
		for _, x := range ImpInputs(m) {
			i := x.V.(canon.Obj)
			inData := false
			for _, s := range said {
				inData = inData || pyEq(s, mustGet(i, "data"))
			}
			if truthy(mustGet(i, "fo")) || truthy(mustGet(i, "rights")) || !inData {
				inps = append(inps, x)
			}
		}
		var own []any
		for _, c := range ctxs {
			if !truthy(get(c, "over")) {
				own = append(own, c)
			}
		}
		same, err := ImpactSamePath(before, after, edited, moved)
		if err != nil {
			return "", nil, err
		}
		more, err := ImpactOver(before, after, edited, own, inps, baseName, same, impOpts)
		if err != nil {
			return "", nil, err
		}
		imp = with(imp, "contexts", append(slices.Clone(ctxs), more...)) // d["impact"] – тот же словарь у m
		d = with(d, "impact", imp)
		m = append(m, canon.KV{K: "impact", V: imp})
	}
	nA, nB := strconv.Itoa(len(list(mustGet(ma, "flips")))), strconv.Itoa(len(list(mustGet(mb, "flips"))))
	if !o.Full {
		return ReportMarkdown(title+" (переворотов до "+nA+", после "+nB+")", baseName, d, touched, m), m, nil
	}
	return MapMarkdown(title+" – по карте влияния (переворотов до "+nA+", после "+nB+")", m, text, PerFlip, Shown,
		SameShown), m, nil
}
