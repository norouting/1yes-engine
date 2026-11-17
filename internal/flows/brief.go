// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/summary.py (Brief: слои, якоря, адреса; library, module_key)
package flows

import (
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// слой вызова: свой код (модули объекта сценария и его формы), прикладной, библиотека
const (
	OWN = "own"
	APP = "app"
	LIB = "lib"
)

var modFile = map[string]string{"object": "ObjectModule.bsl", "manager": "ManagerModule.bsl",
	"recordset": "RecordSetModule.bsl"}

var modShort = map[string]string{"МодульОбъекта": "МО", "МодульМенеджера": "ММ", "МодульНабораЗаписей": "МНЗ"}

var procEnd = []string{"конецпроцедуры", "конецфункции", "endprocedure", "endfunction"}

// ModuleKey – module_key: [имя модуля журнала, вид] → «Вид.Имя» объекта метаданных, как в составе подсистем
// (CommonModule.X, Document.Y).
func ModuleKey(name, kind string) string {
	if kind == "common" {
		return "CommonModule." + name
	}
	parts := strings.Split(name, ".")
	if len(parts) > 1 {
		t, ok := source.RuTypes.Get(parts[0])
		if !ok {
			t = parts[0]
		}
		return t + "." + parts[1]
	}
	return name
}

// Library – library(repo, own_key): объект метаданных («Вид.Имя») – библиотека: в подсистеме с корнем вне
// командного интерфейса, не своём (ownKey – объект сценария).
func Library(r *source.Repo, ownKey string) (func(string) bool, error) {
	members, err := r.SubsystemMembers()
	if err != nil {
		return nil, err
	}
	subs, err := r.Subsystems()
	if err != nil {
		return nil, err
	}
	roots := map[string]bool{}
	for k, node := range subs.All() {
		roots[k] = node.Cmd
	}
	rootsOf := func(k string) map[string]bool {
		out := map[string]bool{}
		ps, _ := members.Get(k)
		for _, s := range ps {
			r, _, _ := strings.Cut(s, "/")
			out[r] = true
		}
		return out
	}
	ownRoots := rootsOf(ownKey)
	// объект → библиотека: сортировка раздела 6 спрашивает об одних и тех же объектах (07.11: 10% CPU сценария)
	var mu sync.Mutex
	memo := map[string]bool{}
	return func(k string) bool {
		mu.Lock()
		lib, ok := memo[k]
		mu.Unlock()
		if ok {
			return lib
		}
		for r := range rootsOf(k) {
			if cmd, ok := roots[r]; ok && !cmd && !ownRoots[r] {
				lib = true
				break
			}
		}
		mu.Lock()
		memo[k] = lib
		mu.Unlock()
		return lib
	}, nil
}

// Brief – журнал сценария (scenario.run) и производные: слой вызова, якорь (первый свой или прикладной предок),
// адреса. edited – пути модулей правки (check, impact): их код – прикладной, даже если подсистемы относят его к
// библиотеке (доработки клиента в скрытых подсистемах): правка в нём и есть то, что сравнивают.
type Brief struct {
	Run    *Run
	Repo   *source.Repo
	T      *Trace
	OwnKey string
	IsLib  func(string) bool
	ML     []string // слой модуля журнала
	N      int      // вызовов
	Layer  []string // слой вызова
	Anchor []int    // первый свой или прикладной предок вызова (сам вызов, если не библиотека); -1 – нет
	Status []string // статус вызова: "" – исполнен
	Xref   *XrefResult
	Search *Searcher // кеш поиска справочника; nil – Searches

	ranges map[int][2]int
	lines  map[linesKey]linesVal
	paths  []briefPath // Path по номеру процедуры (вызовов – миллионы, процедур – тысячи)
	low    []string    // ProcLow: имя процедуры в нижнем регистре; "" – ещё нет
	extEd  []bool      // (base.Ext) модуль журнала среди путей правки
}

// briefPath – Path процедуры: путь, ok; done – посчитан (падение Rel не запоминается).
type briefPath struct {
	path     string
	ok, done bool
}

type linesKey struct {
	mod int
	ext string
}

type linesVal struct {
	lines []string
	ok    bool
}

// NewBrief – Brief(run, edited).
func NewBrief(run *Run, edited []string) (*Brief, error) {
	t, err := TraceOf(run.Result)
	if err != nil {
		return nil, err
	}
	b := &Brief{Run: run, Repo: run.Repo, T: t, OwnKey: run.Type + "." + run.Name, ranges: map[int][2]int{},
		lines: map[linesKey]linesVal{}}
	if b.IsLib, err = Library(b.Repo, b.OwnKey); err != nil {
		return nil, err
	}
	for i, m := range t.Modules {
		b.ML = append(b.ML, b.layerOf(i, m, edited))
		if base.Ext {
			b.extEd = append(b.extEd, b.edited(i, edited))
		}
	}
	c := t.Calls
	b.N = len(c.Proc)
	b.Layer = make([]string, b.N)
	b.Anchor = make([]int, b.N)
	b.Status = make([]string, b.N)
	for i, p := range c.Proc {
		b.Layer[i] = b.ML[t.Procs[p].Mod]
	}
	for i := 0; i < b.N; i++ { // родитель идёт раньше потомка: якорь – за один проход
		par := c.Parent[i]
		switch {
		case b.Layer[i] != LIB:
			b.Anchor[i] = i
		case par >= 0:
			b.Anchor[i] = b.Anchor[par]
		default:
			b.Anchor[i] = -1
		}
	}
	for i, s := range c.Status {
		b.Status[i] = t.Status[s]
	}
	return b, nil
}

func (b *Brief) layerOf(i int, m [2]string, edited []string) string {
	if m[1] == "form" {
		return OWN
	}
	k := ModuleKey(m[0], m[1])
	if (m[1] == "object" || m[1] == "manager") && k == b.OwnKey {
		return OWN
	}
	if b.IsLib(k) && !b.edited(i, edited) {
		return LIB
	}
	return APP
}

// Cross – cross(): справочник «кто ещё пишет и читает» (Xref) для раздела 6 и JOURNAL.json; поиск по коду в продукте.
// Поиск не ответил (SourceError) – раздел говорит, что справочник не собран, остальная сводка – как есть.
func (b *Brief) Cross() error {
	x, err := NewXref(b).Collect()
	if err != nil {
		if se, ok := err.(*source.SourceError); ok {
			msg := se.Msg
			b.Xref = &XrefResult{Err: &msg}
			return nil
		}
		return err
	}
	b.Xref = x
	return nil
}

// ---------- адреса ----------

func indexErr() { panic(&py.Exc{Type: "IndexError", Msg: "list index out of range"}) }

// Rel – rel: путь модуля журнала относительно корня выгрузки; ok=false – KeyError (вида нет в путях журнала).
func (b *Brief) Rel(mod int) (string, bool) {
	name, kind := b.T.Modules[mod][0], b.T.Modules[mod][1]
	switch kind {
	case "form":
		d, ok := source.TypeDirs.Get(b.Run.Type)
		if !ok {
			return "", false
		}
		return d + "/" + b.Run.Name + "/Forms/" + pstr(b.Run.Form) + "/Ext/Form/Module.bsl", true
	case "common":
		return "CommonModules/" + name + "/Ext/Module.bsl", true
	case "service": // (base.Ext) модуль HTTP- и веб-сервиса «HTTPService.Имя.МодульОбъекта» – rt/ext_direct.go
		if t, rest, ok := strings.Cut(name, "."); ok && base.Ext {
			n, _, _ := strings.Cut(rest, ".")
			return t + "s/" + n + "/Ext/Module.bsl", true
		}
		return "", false
	}
	parts := strings.Split(name, ".")
	t, ok := source.RuTypes.Get(parts[0])
	if !ok {
		t = parts[0]
	}
	d, ok := source.TypeDirs.Get(t)
	if !ok {
		return "", false
	}
	if len(parts) < 2 {
		indexErr()
	}
	f, ok := modFile[kind]
	if !ok {
		return "", false
	}
	return d + "/" + parts[1] + "/Ext/" + f, true
}

func (b *Brief) mustRel(mod int) string {
	r, ok := b.Rel(mod)
	if !ok {
		panic(&py.Exc{Type: "KeyError", Msg: b.T.Modules[mod][1]})
	}
	return r
}

// edited – модуль журнала среди путей правки (основная конфигурация или расширение).
func (b *Brief) edited(mod int, edited []string) bool {
	if len(edited) == 0 {
		return false
	}
	rel, ok := b.Rel(mod)
	if !ok {
		return false // модуль вида, которого нет в путях журнала
	}
	rel = "/" + rel
	for _, f := range edited {
		if strings.HasSuffix(f, rel) {
			return true
		}
	}
	return false
}

// Base – корень выгрузки процедуры: основная конфигурация или расширение («расширение Имя» журнала).
func (b *Brief) Base(ext string) string {
	if ext != "" {
		_, name, ok := strings.Cut(ext, " ")
		if !ok {
			indexErr()
		}
		return b.Repo.ExtRoot + "/" + name
	}
	return b.Repo.Root
}

// Path – путь файла процедуры в репозитории конфигурации (src/cf/... или src/cfe/<Имя>/...); ok=false – KeyError.
func (b *Brief) Path(p int) (string, bool) {
	if p >= 0 && p < len(b.paths) && b.paths[p].done {
		return b.paths[p].path, b.paths[p].ok
	}
	pr := b.T.Procs[p]
	rel, ok := b.Rel(pr.Mod)
	path := ""
	if ok {
		path = b.Base(pr.Ext) + "/" + rel
	}
	if b.paths == nil {
		b.paths = make([]briefPath, len(b.T.Procs))
	}
	b.paths[p] = briefPath{path, ok, true}
	return path, ok
}

// ProcLow – py.Lower(b.T.Procs[p].Name) с памятью.
func (b *Brief) ProcLow(p int) string {
	if b.low == nil {
		b.low = make([]string, len(b.T.Procs))
	}
	s := b.low[p]
	if s == "" {
		s = py.Lower(b.T.Procs[p].Name)
		b.low[p] = s
	}
	return s
}

func (b *Brief) mustPath(p int) string {
	pr := b.T.Procs[p]
	return b.Base(pr.Ext) + "/" + b.mustRel(pr.Mod)
}

// Short – модуль в тексте сводки: свои – ФМ / МО / ММ, общие – имя (Лок – локализация объекта), прочие – Вид.Имя.ММ.
func (b *Brief) Short(mod int) string {
	name, kind := b.T.Modules[mod][0], b.T.Modules[mod][1]
	switch kind {
	case "form":
		return "ФМ"
	case "common":
		if name == b.Run.Name+"Локализация" {
			return "Лок"
		}
		return name
	}
	parts := strings.Split(name, ".")
	if len(parts) < 3 {
		indexErr()
	}
	t, ok := modShort[parts[2]]
	if !ok {
		t = parts[2]
	}
	if ModuleKey(name, kind) == b.OwnKey {
		return t
	}
	return parts[0] + "." + parts[1] + "." + t
}

// Lines – строки файла процедуры (кеш исходников Repo); ok=false – нет файла.
func (b *Brief) Lines(p int) ([]string, bool) {
	pr := b.T.Procs[p]
	key := linesKey{pr.Mod, pr.Ext}
	if v, hit := b.lines[key]; hit {
		return v.lines, v.ok
	}
	base := ""
	if pr.Ext != "" {
		base = b.Base(pr.Ext)
	}
	text, ok, err := b.Repo.Read(b.mustRel(pr.Mod), base)
	if err != nil {
		panic(err)
	}
	v := linesVal{ok: ok}
	if ok {
		v.lines = py.SplitLines(text)
	}
	b.lines[key] = v
	return v.lines, v.ok
}

// ProcRange – (строка объявления, строка конца) процедуры; исходник не прочитан – (объявление, объявление).
func (b *Brief) ProcRange(p int) (int, int) {
	if r, ok := b.ranges[p]; ok {
		return r[0], r[1]
	}
	pr := b.T.Procs[p]
	lines, _ := b.Lines(p)
	if !pr.DeclOK {
		panic(&py.Exc{Type: "TypeError", Msg: "'NoneType' object cannot be interpreted as an integer"})
	}
	decl, end := pr.Decl, pr.Decl
	for k := max(decl, 0); k < len(lines); k++ {
		l := py.Lower(py.Strip(lines[k]))
		if slices.ContainsFunc(procEnd, func(e string) bool { return strings.HasPrefix(l, e) }) {
			end = k + 1
			break
		}
	}
	b.ranges[p] = [2]int{decl, end}
	return decl, end
}

// ProcRef – proc_ref: «Модуль.Процедура:N[-M] [расширение]».
func (b *Brief) ProcRef(p int, withRange bool) string {
	pr := b.T.Procs[p]
	var a, e int
	if withRange {
		a, e = b.ProcRange(p)
	} else {
		if !pr.DeclOK {
			panic(&py.Exc{Type: "TypeError", Msg: "'>' not supported between instances of 'NoneType' and 'NoneType'"})
		}
		a, e = pr.Decl, pr.Decl
	}
	out := b.Short(pr.Mod) + "." + pr.Name + ":" + strconv.Itoa(a)
	if e > a {
		out += "-" + strconv.Itoa(e)
	}
	if pr.Ext != "" {
		out += " [" + pr.Ext + "]"
	}
	return out
}

// At – адрес строки внутри исполненного вызова: модуль.процедура:строка.
func (b *Brief) At(call, line int) string {
	pr := b.T.Procs[b.T.Calls.Proc[call]]
	out := b.Short(pr.Mod) + "." + pr.Name + ":" + strconv.Itoa(line)
	if pr.Ext != "" {
		out += " [" + pr.Ext + "]"
	}
	return out
}

// Site – место события в своём или прикладном коде: само событие, если вызов не библиотечный, иначе строка, где
// якорь позвал библиотеку.
func (b *Brief) Site(call, line int) (int, string) {
	c := b.T.Calls
	if call < 0 {
		return -1, "платформа"
	}
	if b.Layer[call] != LIB {
		return call, b.At(call, line)
	}
	a := b.Anchor[call]
	if a < 0 {
		return -1, "библиотека"
	}
	child := call
	for c.Parent[child] != a {
		child = c.Parent[child]
	}
	return a, b.At(a, c.Line[child]) + " → библ."
}
