// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/impact.py: _op_sites, _edits, _reach, _text_calls, _call_receiver, _Forward, _local_reaching,
// _qualifier, _proc_text, _returns, _sinks, _module_sources, _named_calls, _var_hits, _named_module, _set_path,
// _sub_handlers, _missed
package flows

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// impNoLine – строка вызова None (вызов нашёл поиск, а разбор нет).
const impNoLine = -1

var (
	impLiteralRe = pyre.MustCompile(`//[^\n]*|"[^"]*"`, 0) // LITERAL: комментарий и строка
	impNameCall  = pyre.MustCompile(`(?<![\w&])(\w+)\s*\(`, 0)
	impNotCall   = pyre.MustCompile(`(?:Новый|New|Процедура|Функция|Procedure|Function)\s+$`, pyre.I)
	impEval      = pyre.MustCompile(`(?<![\w.])(?:Вычислить|Eval)\s*\(`, pyre.I)
)

const impNoArg = `\s*(?!"[^"\n]*"\s*[,)])` // NO_ARG: первый параметр вызова – не одна строка

// impCallE – вызов в графе _reach и у _Forward: (вызываемая (модуль, процедура) | ("?", ключ) – Path "?", строка |
// impNoLine, условия пути, метод платформы | impPosted | impNamed | "" – None).
type impCallE struct {
	t     Proc
	line  int
	gates []CallGate
	via   string
}

// impGNode – узел графа: (имя, экспортная, вызовы | None – не разбирается).
type impGNode struct {
	name   string
	export bool
	calls  []impCallE
	parsed bool
}

// impOpSiteKey – место операции (_op_sites): (сторона, модуль, строка, операция).
type impOpSiteKey struct {
	side, file string
	line       int
	op         string
}

// impOpSites – _op_sites: место → {(тип, имя) | impT{} – None}.
type impOpSites = *py.Dict[impOpSiteKey, map[impT]bool]

// impOpSitesOf – _op_sites(found, unknown).
func impOpSitesOf(found, unknown []any) impOpSites {
	out := py.NewDict[impOpSiteKey, map[impT]bool]()
	add := func(s any, t impT) {
		if !truthy(get(s, "file")) {
			return
		}
		side := "before"
		if v := get(s, "side"); truthy(v) {
			side = pstr(v)
		}
		k := impOpSiteKey{side, pstr(mustGet(s, "file")), toInt(mustGet(s, "line")), pstr(mustGet(s, "op"))}
		m, ok := out.Get(k)
		if !ok {
			m = map[impT]bool{}
			out.Set(k, m)
		}
		m[t] = true
	}
	for _, x := range found {
		add(x, impTypeOfSite(x))
	}
	for _, x := range unknown {
		add(x, impT{})
	}
	return out
}

// impSortedT – набор типов по порядку: None (impT{}) первым, затем по возрастанию (порядок set Python – PYBUGS.md).
func impSortedT(m map[impT]bool) []impT {
	out := make([]impT, 0, len(m))
	for t := range m {
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b impT) int {
		if c := strings.Compare(a[0], b[0]); c != 0 {
			return c
		}
		return strings.Compare(a[1], b[1])
	})
	return out
}

func impProcCmp(a, b Proc) int {
	if c := strings.Compare(a.Path, b.Path); c != 0 {
		return c
	}
	return strings.Compare(a.Name, b.Name)
}

func impSortedP(m map[Proc]bool) []Proc {
	out := make([]Proc, 0, len(m))
	for p := range m {
		out = append(out, p)
	}
	slices.SortFunc(out, impProcCmp)
	return out
}

// edits – _edits: изменения процедур правки с условиями пути → {(модуль, процедура в нижнем регистре): [изменения]}.
func (ix *impIx) edits() map[Proc][]WitnessEdit {
	out := map[Proc][]WitnessEdit{}
	for _, path := range ix.edited.Keys() {
		for _, e := range impMust(WitnessEdits(ix.text(path, "before"), ix.text(path, "after"))) {
			k := Proc{path, py.Lower(e.Proc)}
			out[k] = append(out[k], e)
		}
	}
	return out
}

// impSoft – f(); SourceError (поиск не ответил) – false.
func impSoft(f func()) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			switch x := r.(type) {
			case impFail:
				if py.TypeOf(x.err) == "SourceError" {
					ok = false
					return
				}
			case *py.Exc:
				if x.Type == "SourceError" {
					ok = false
					return
				}
			}
			panic(r)
		}
	}()
	f()
	return true
}

// impNoComment – t.lstrip().startswith("//").
func impIsComment(t string) bool { return strings.HasPrefix(py.LStrip(t), "//") }

// impLitStrip – LITERAL.sub(repl): комментарии и строки → repl(совпадение).
func impLitSub(text string, f func(string) string) string {
	out, _ := impLiteralRe.SubFunc(text, func(m *pyre.Match) string { return f(m.Group(0)) }, 0)
	return out
}

// ---------- _reach ----------

type impEdge struct {
	t    Proc
	line int
}

// impVague – вызов через значение в переменной: (место, почему).
type impVague struct{ at, text string }

type impVagueKey struct {
	node Proc
	key  string
}

// impUp – вызывающий из ups_of: how 0 – по коду, 1 – NAMED, 2 – через значение в переменной (vk, vv).
type impUp struct {
	f, p string
	line int
	how  int
	vk   string
	vv   impVague
}

type impUpsOut struct {
	out    []impUp
	ok     bool
	blind  string
	blinds bool
	byName bool
}

// impReachSide – сторона _reach ("a" | "b"): модули форм правки, разобранные модули (owners), подписки, путь вниз.
type impReachSide struct {
	forms   map[string]bool
	modules map[string]bool
	subs    map[Proc][]string
	fwd     *impFwdT
}

type impSiteAtKey struct {
	t  impT // impT{} – тип не определён однозначно
	op string
}

type impSiteAt struct {
	file string
	line int
}

// impSources – _reach sources: откуда значение общего модуля берётся (once на модуль; nil – поиск не ответил).
type impSources struct {
	mu sync.Mutex
	m  map[string]*impOnce[*pyre.Regexp]
}

// reach – _reach(ix, types, sites): путь к правке по коду → {"a" | "b": сторона}.
func (ix *impIx) reach(types map[impT]bool, sites impOpSites) map[string]*impReachSide {
	forms := map[string]bool{}
	for _, p := range ix.edited.Keys() {
		if impModule(ix.before, p).mk == "form" {
			forms[p] = true
		}
	}
	edges := py.NewDict[Proc, map[impEdge]bool]()
	subs := map[string][]source.EventSubscription{}
	local := map[[2]string]map[string]*WitnessProcCalls{}
	byName := map[string]bool{}
	sets := py.NewDict[string, []Proc]()
	handlers := py.NewDict[Proc, []source.EventSubscription]()
	inside := map[Proc]bool{}
	closed := true
	vague := map[impVagueKey]impVague{}
	strs := map[Proc][]impCallE{}
	var blind []string
	type link struct{ a, b Proc }
	var links []link
	for _, x := range ix.subscriptions() {
		k := py.Lower(x.Handler)
		subs[k] = append(subs[k], x)
	}
	siteAt := map[impSiteAtKey][]impSiteAt{}
	for k, ts := range sites.All() {
		if k.side != "before" {
			continue
		}
		for _, t := range impSortedT(ts) {
			key := impSiteAtKey{op: k.op}
			if t != (impT{}) {
				key.t = impT{t[0], py.Lower(t[1])}
			}
			siteAt[key] = append(siteAt[key], impSiteAt{k.file, k.line})
		}
	}
	globs := ix.catalogGlobal()
	low := map[impT]bool{}
	for t := range types {
		low[impT{t[0], py.Lower(t[1])}] = true
	}
	lowSorted := impSortedT(low)
	var queue []Proc
	sources := &impSources{m: map[string]*impOnce[*pyre.Regexp]{}}
	cut := ix.cut.Load()
	sink, hasSink := ix.sinks()

	var up func(f, p string, line int, callee Proc, u impUp)
	var enter func(f string, keys []string)
	var atSites func(f, h string, key impSiteAtKey)
	var setCallers func(f string, h Proc)

	up = func(f, p string, line int, callee Proc, u impUp) {
		cm := impModule(ix.before, f)
		node := Proc{f, py.Lower(p)}
		switch u.how {
		case 0:
			e, ok := edges.Get(node)
			if !ok {
				e = map[impEdge]bool{}
				edges.Set(node, e)
			}
			e[impEdge{callee, line}] = true
			links = append(links, link{node, callee})
		case 1:
			strs[node] = append(strs[node], impCallE{callee, line, nil, impNamed})
		default:
			if _, ok := vague[impVagueKey{node, u.vk}]; !ok {
				vague[impVagueKey{node, u.vk}] = u.vv
			}
		}
		if inside[node] {
			return
		}
		if cm.mk == "form" || cm.mk == "object" && !low[impT{cm.kind, py.Lower(cm.name)}] {
			inside[node] = true // форму и чужой объект операция места не исполняет: выше не ищем
			return
		}
		if cm.mk == "object" {
			enter(f, []string{node.Name})
			return
		}
		inside[node] = true
		if cm.mk == "common" || cm.mk == "manager" || cm.mk == "recordset" {
			queue = append(queue, node)
		}
	}

	atSites = func(f, h string, key impSiteAtKey) {
		for _, s := range siteAt[key] {
			if pp := impEnclosing(ix.procs(s.file, "before"), s.line); pp != nil {
				up(s.file, pp.Name, s.line, Proc{f, h}, impUp{})
			}
		}
		for _, s := range siteAt[impSiteAtKey{op: key.op}] {
			pp := impEnclosing(ix.procs(s.file, "before"), s.line)
			if pp == nil {
				continue
			}
			hn := h
			for _, p := range ix.procs(f, "before") {
				if py.Lower(p.Name) == h {
					hn = p.Name
					break
				}
			}
			for _, w := range impOps.Keys() {
				if op, _ := impOps.Get(w); op != key.op {
					continue
				}
				up(s.file, pp.Name, s.line, Proc{f, h}, impUp{how: 2, vk: w, vv: impVague{ImpShort(s.file, s.line),
					w + "() у объекта, тип которого разбор не определил однозначно, – если это объект правки, его " + hn +
						" доходит до правки"}})
			}
		}
	}

	enter = func(f string, keys []string) {
		md := impModule(ix.before, f)
		reached := ix.localReaching(f, keys, local)
		var fresh []Proc
		for _, k := range reached {
			if n := (Proc{f, k}); !inside[n] {
				fresh = append(fresh, n)
			}
		}
		for _, n := range fresh {
			inside[n] = true
		}
		for _, n := range fresh {
			for _, k := range keys {
				links = append(links, link{n, Proc{f, k}})
			}
		}
		exported := map[string]bool{}
		for _, side := range []string{"before", "after"} {
			for _, p := range ix.procs(f, side) {
				if p.Export {
					exported[py.Lower(p.Name)] = true
				}
			}
		}
		for _, n := range fresh {
			if exported[n.Name] {
				queue = append(queue, n)
			}
		}
		names := map[string]bool{}
		for _, n := range fresh {
			names[n.Name] = true
		}
		for _, op := range impImplied.Keys() {
			var hs []string
			for _, h := range impImpliedOf(op) {
				if names[h] && !slices.Contains(hs, h) {
					hs = append(hs, h)
				}
			}
			slices.Sort(hs)
			for _, h := range hs {
				switch {
				case md.mk == "object":
					atSites(f, h, impSiteAtKey{impT{md.kind, py.Lower(md.name)}, op})
				case op == "write" && RegNames.Has(md.kind):
					setCallers(f, Proc{f, h})
				}
			}
		}
	}

	setCallers = func(f string, h Proc) {
		md := impModule(ix.before, f)
		v, _ := sets.Get(f)
		sets.Set(f, append(v, h))
		var hits, docs []impHit
		if !impSoft(func() {
			rn, ok := RegNames.Get(md.kind)
			if !ok {
				panic(&py.Exc{Type: "KeyError", Msg: py.ReprStr(md.kind)})
			}
			var hs []impHit
			for _, q := range []string{rn[1] + "." + md.name + ".СоздатьНаборЗаписей(",
				rn[1] + "." + md.name + ".СоздатьМенеджерЗаписи(", "Движения." + md.name + ".Записать("} {
				hs = append(hs, ix.find(q, BSL)...)
			}
			ds := ix.find(md.kind+"."+md.name+"<", impRegistrars)
			hits, docs = hs, ds
		}) {
			closed, hits, docs = false, nil, nil
		}
		for _, x := range hits {
			if impIsComment(x.Text) {
				continue
			}
			if pp := impEnclosing(ix.procs(x.File, "before"), x.Line); pp != nil {
				up(x.File, pp.Name, x.Line, h, impUp{})
			}
		}
		for _, x := range docs { // движения пишет проведение документа-регистратора
			m := impDocXML.Search(x.File)
			if m == nil || !low[impT{"Document", py.Lower(m.Group(1))}] {
				continue
			}
			doc := ix.objectPath("Document", m.Group(1))
			var ks []string
			for _, p := range ix.procs(doc, "before") {
				if l := py.Lower(p.Name); l == "обработкапроведения" || l == "posting" {
					ks = append(ks, l)
				}
			}
			for _, k := range ks {
				links = append(links, link{Proc{doc, k}, h})
			}
			enter(doc, ks)
		}
	}

	subscribed := func(node Proc, ss []source.EventSubscription) {
		for _, x := range ss {
			ev := py.Lower(x.Event)
			for _, t := range x.Types {
				src, n, _ := strings.Cut(t, ".")
				kind := strings.TrimSuffix(src, "Object")
				if strings.HasSuffix(src, "Object") && ObjNames.Has(kind) {
					for _, op := range impImplied.Keys() {
						if !slices.Contains(impImpliedOf(op), ev) {
							continue
						}
						for _, kn := range lowSorted {
							if kn[0] == kind && (n == "" || kn[1] == py.Lower(n)) {
								atSites(node.Path, node.Name, impSiteAtKey{kn, op})
							}
						}
					}
					continue
				}
				kind = strings.TrimSuffix(src, "RecordSet")
				if strings.HasSuffix(src, "RecordSet") && RegNames.Has(kind) && n != "" &&
					slices.Contains(impImpliedOf("write"), ev) {
					setCallers(ix.setPath(kind, n), node)
				}
			}
		}
	}

	for path, ns := range ix.edited.All() {
		md := impModule(ix.before, path)
		if md.mk == "object" || md.mk == "recordset" && RegNames.Has(md.kind) {
			enter(path, ns)
			continue
		}
		for _, n := range ns {
			inside[Proc{path, n}] = true
		}
		if md.mk == "common" || md.mk == "manager" {
			for _, n := range ns {
				queue = append(queue, Proc{path, n})
			}
		}
	}
	done := map[Proc]bool{}
	for len(queue) > 0 {
		wm := map[Proc]bool{}
		for _, n := range queue {
			if !done[n] {
				wm[n] = true
			}
		}
		wave := impSortedP(wm)
		queue = nil
		if len(done)+len(wave) > impReach {
			closed = false // дальше – путь вниз от исполненного (_Forward)
			break
		}
		for _, n := range wave {
			done[n] = true
		}
		res := impParallel(len(wave), func(i int) impUpsOut {
			return ix.upsOf(wave[i], globs, low, sink, hasSink, sources)
		})
		for i, node := range wave {
			r := res[i]
			closed = closed && r.ok
			if r.blinds { // Python: порядок завершения потоков – здесь порядок волны (PYBUGS.md)
				blind = append(blind, r.blind)
			}
			if r.byName {
				byName[node.Path] = true
			}
			for _, u := range r.out {
				up(u.f, u.p, u.line, node, u)
			}
			md := impModule(ix.before, node.Path)
			if md.mk == "common" {
				if sub := subs[py.Lower("commonmodule."+md.name+"."+node.Name)]; len(sub) > 0 {
					handlers.Set(node, sub)
					subscribed(node, sub)
				}
			}
		}
	}
	if ix.cut.Load() > cut {
		closed = false // выдача поиска урезана: вызывающие найдены не все
	}
	places := map[string]bool{}
	for t := range types {
		if ObjNames.Has(t[0]) {
			if p := ix.objectPath(t[0], t[1]); ix.text(p, "before") != "" {
				places[p] = true
			}
		}
	}
	owner := func(f string) (impT, bool) {
		md := impModule(ix.before, f)
		if md.mk == "object" || md.mk == "form" || md.mk == "manager" && ObjNames.Has(md.kind) && !byName[f] {
			return impT{md.kind, py.Lower(md.name)}, true
		}
		return impT{}, false
	}
	cand := map[string]bool{}
	for _, f := range ix.edited.Keys() {
		cand[f] = true
	}
	for _, n := range edges.Keys() {
		cand[n.Path] = true
	}
	for f := range places {
		cand[f] = true
	}
	modules := map[string]bool{}
	for f := range cand {
		if ix.edited.Has(f) {
			modules[f] = true
			continue
		}
		if impModule(ix.before, f).mk == "form" {
			continue
		}
		if o, ok := owner(f); !ok || low[o] {
			modules[f] = true
		}
	}
	foreign := map[string]map[[2]string][][2]string{}
	addForeign := func(f string, k [2]string, v [2]string) {
		if foreign[f] == nil {
			foreign[f] = map[[2]string][][2]string{}
		}
		foreign[f][k] = append(foreign[f][k], v)
	}
	for node, cs := range edges.All() {
		for _, e := range impSortedEdges(cs) {
			if e.t.Path == node.Path {
				continue
			}
			if q, ok := ix.qualifier(e.t.Path); ok {
				addForeign(node.Path, [2]string{q, e.t.Name}, [2]string{e.t.Path, e.t.Name})
			}
		}
	}
	posted := map[string][]Proc{} // движения пишет проведение: обработчик проведения документа места → записи набора
	placesSorted := make([]string, 0, len(places))
	for f := range places {
		placesSorted = append(placesSorted, f)
	}
	slices.Sort(placesSorted)
	for path, writes := range sets.All() {
		md := impModule(ix.before, path)
		docs := map[string]bool{}
		for _, h := range ix.find(md.kind+"."+md.name+"<", impRegistrars) {
			if m := impDocXML.Search(h.File); m != nil {
				docs[py.Lower(m.Group(1))] = true
			}
		}
		for _, f := range placesSorted {
			o, ok := owner(f)
			if !ok || o[0] != "Document" || !docs[o[1]] {
				continue
			}
			posted[f] = append(posted[f], writes...)
			for _, q := range []string{"движения", "этотобъект.движения"} {
				for _, w := range writes {
					addForeign(f, [2]string{py.Lower(q + "." + md.name), "записать"}, [2]string{w.Path, w.Name})
				}
			}
		}
	}
	implied := impImpliedAll()
	// экспортные методы модулей объектов и менеджеров объектов мест: их зовут через объект или менеджер в переменной
	methods := map[string]map[Proc]bool{}
	for f := range modules {
		md := impModule(ix.before, f)
		if !(md.mk == "object" || md.mk == "manager") || !(low[impT{md.kind, py.Lower(md.name)}] || ix.edited.Has(f)) {
			continue
		}
		for _, side := range []string{"before", "after"} {
			for _, p := range ix.procs(f, side) {
				if p.Export {
					k := py.Lower(p.Name)
					if methods[k] == nil {
						methods[k] = map[Proc]bool{}
					}
					methods[k][Proc{f, k}] = true
				}
			}
		}
	}
	methodKeys := map[string]bool{}
	for k := range methods {
		methodKeys[k] = true
	}
	modSorted := make([]string, 0, len(modules))
	for f := range modules {
		modSorted = append(modSorted, f)
	}
	slices.Sort(modSorted)
	parsed := map[[2]string][]WitnessProcCalls{}
	type sideG struct {
		graph map[Proc]*impGNode
		got   map[Proc]bool
	}
	var sidesG [2]sideG
	procTexts := map[Proc][]string{}
	for si, sd := range [][2]string{{"a", "before"}, {"b", "after"}} {
		graph := map[Proc]*impGNode{}
		for _, f := range modSorted {
			ts := "before"
			if ix.edited.Has(f) {
				ts = sd[1]
			}
			pc, ok := parsed[[2]string{f, ts}]
			if !ok {
				pc = impMust(WitnessModuleCalls(ix.text(f, ts), WitnessCallsOpts{Implied: implied, Foreign: foreign[f],
					Methods: methodKeys}))
				parsed[[2]string{f, ts}] = pc
			}
			for _, p := range pc {
				node := Proc{f, p.Key}
				if !p.Parsed {
					graph[node] = &impGNode{name: p.Name, export: p.Export}
					continue
				}
				got := []impCallE{}
				for _, c := range p.Calls {
					via := ""
					if c.HasMethod {
						via = c.Method
					}
					switch {
					case c.Callee.Foreign:
						got = append(got, impCallE{Proc{c.Callee.Path, c.Callee.Key}, c.Line, c.Gates, via})
					case !c.Callee.Unknown:
						got = append(got, impCallE{Proc{f, c.Callee.Key}, c.Line, c.Gates, via})
					case !(c.Callee.HasRecv && c.Callee.Recv != "" && ix.namedModule(c.Callee.Recv)):
						for _, t := range impSortedP(methods[c.Callee.Key]) { // получатель – не модуль и не менеджер
							if t.Path != f {
								got = append(got, impCallE{t, c.Line, c.Gates, via})
							}
						}
					}
				}
				graph[node] = &impGNode{p.Name, p.Export, got, true}
			}
		}
		for node, cs := range edges.All() { // вызов нашёл поиск, а разбор – нет: к сверке по коду
			g := graph[node]
			if g == nil || !g.parsed {
				continue
			}
			have := map[Proc]bool{}
			for _, c := range g.calls {
				have[c.t] = true
			}
			for _, e := range impSortedEdges(cs) {
				if !have[e.t] && modules[e.t.Path] {
					g.calls = append(g.calls, impCallE{e.t, impNoLine, nil, ""})
				}
			}
		}
		for f, writes := range posted {
			for _, k := range []string{"обработкапроведения", "posting"} {
				if g := graph[Proc{f, k}]; g != nil && g.parsed {
					for _, w := range writes {
						g.calls = append(g.calls, impCallE{w, 0, nil, impPosted})
					}
				}
			}
		}
		got := map[Proc]bool{}
		for p, ns := range ix.edited.All() {
			for _, n := range ns {
				if graph[Proc{p, n}] != nil {
					got[Proc{p, n}] = true
				}
			}
		}
		for {
			var more []Proc
			for n, g := range graph {
				if got[n] {
					continue
				}
				if g.parsed {
					for _, c := range g.calls {
						if got[c.t] {
							more = append(more, n)
							break
						}
					}
					continue
				}
				ws, ok := procTexts[n]
				if !ok {
					ws = impCalled.FindAll(ix.procText(n))
					procTexts[n] = ws
				}
				for _, w := range ws {
					if got[Proc{n.Path, py.Lower(w)}] {
						more = append(more, n)
						break
					}
				}
			}
			if len(more) == 0 {
				break
			}
			for _, n := range more {
				got[n] = true
			}
		}
		sidesG[si] = sideG{graph, got}
	}
	// вызов по имени в строке («Модуль.Процедура"») экспортных общих модулей, до которых поиск вверх не дошёл (REACH)
	type want struct {
		n    Proc
		name string
	}
	wm := map[want]bool{}
	for _, s := range sidesG {
		for n := range s.got {
			if g := s.graph[n]; !done[n] && g.export && impModule(ix.before, n.Path).mk == "common" {
				wm[want{n, g.name}] = true
			}
		}
	}
	wanted := make([]want, 0, len(wm))
	for w := range wm {
		wanted = append(wanted, w)
	}
	slices.SortFunc(wanted, func(a, b want) int {
		if c := impProcCmp(a.n, b.n); c != 0 {
			return c
		}
		return strings.Compare(a.name, b.name)
	})
	type namedOut struct {
		hits []impCaller
		ok   bool
	}
	named := impParallel(len(wanted), func(i int) namedOut {
		hits, ok := ix.namedCalls(wanted[i].n, wanted[i].name)
		return namedOut{hits, ok}
	})
	for i, w := range wanted {
		if !named[i].ok {
			blind = append(blind, w.name)
		}
	}
	for i, w := range wanted {
		for _, h := range named[i].hits {
			k := Proc{h.File, py.Lower(h.Proc)}
			strs[k] = append(strs[k], impCallE{w.n, h.Line, nil, impNamed})
		}
	}
	found := map[Proc]bool{}
	for p, ns := range ix.edited.All() {
		for _, n := range ns {
			found[Proc{p, n}] = true
		}
	}
	ups := map[Proc][]Proc{}
	for _, l := range links {
		ups[l.b] = append(ups[l.b], l.a)
	}
	var stack []Proc
	for p := range found {
		stack = append(stack, p)
	}
	for len(stack) > 0 {
		x := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, a := range ups[x] {
			if !found[a] {
				found[a] = true
				stack = append(stack, a)
			}
		}
	}
	out := map[string]*impReachSide{}
	for si, side := range []string{"a", "b"} {
		graph, got := sidesG[si].graph, sidesG[si].got
		// операция над объектом в переменной: её обработчики в модуле объекта или набора доходят до правки
		ops := map[string]string{}
		gs := impSortedP(got)
		for _, n := range gs {
			for _, op := range impImplied.Keys() {
				if slices.Contains(impImpliedOf(op), n.Name) {
					if mk := impModule(ix.before, n.Path).mk; mk == "object" || mk == "recordset" {
						ops[op] = graph[n].name
					}
				}
			}
		}
		for _, n := range gs { // и подписки места
			hs, ok := handlers.Get(n)
			if !ok {
				continue
			}
			for _, x := range hs {
				for _, op := range impImplied.Keys() {
					if !slices.Contains(impImpliedOf(op), py.Lower(x.Event)) || !impSubOfLow(x, lowSorted) {
						continue
					}
					ops[op] = graph[n].name
				}
			}
		}
		subsOut := map[Proc][]string{}
		for n, h := range handlers.All() {
			if got[n] {
				var ss []string
				for _, x := range h {
					ss = append(ss, x.Name+" ("+x.Event+")")
				}
				subsOut[n] = ss
			}
		}
		var ins map[Proc]bool
		if closed {
			ins = make(map[Proc]bool, len(inside)+len(got))
			for n := range inside {
				ins[n] = true
			}
			for n := range got {
				ins[n] = true
			}
		}
		out[side] = &impReachSide{forms: forms, modules: modules, subs: subsOut,
			fwd: newImpFwd(ix, side, graph, got, methods, ops, strs, slices.Clone(blind), sites, ins, vague, found, done)}
	}
	return out
}

func impSubOfLow(x source.EventSubscription, low []impT) bool {
	for _, t := range x.Types {
		a, b, _ := strings.Cut(t, ".")
		a = strings.TrimSuffix(a, "Object")
		for _, kn := range low {
			if a == kn[0] && (py.Lower(b) == "" || py.Lower(b) == kn[1]) {
				return true
			}
		}
	}
	return false
}

func impSortedEdges(m map[impEdge]bool) []impEdge {
	out := make([]impEdge, 0, len(m))
	for e := range m {
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b impEdge) int {
		if c := impProcCmp(a.t, b.t); c != 0 {
			return c
		}
		return a.line - b.line
	})
	return out
}

// impImpliedAll – {метод: обработчики} для всех OPS (операция в коде модуля – её обработчики).
func impImpliedAll() map[string][]string {
	out := map[string][]string{}
	for _, k := range impOps.Keys() {
		op, _ := impOps.Get(k)
		out[k] = impImpliedOf(op)
	}
	return out
}

// impParallel – [f(i) для i < n] горутинами (WORKERS); паника – в вызывающем, первая по порядку.
func impParallel[T any](n int, f func(i int) T) []T {
	out := make([]T, n)
	if n == 0 {
		return out
	}
	panics := make([]any, n)
	var wg sync.WaitGroup
	sem := make(chan struct{}, impSearchWorkers)
	for i := range n {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					panics[i] = r
				}
				<-sem
			}()
			out[i] = f(i)
		}()
	}
	wg.Wait()
	for _, p := range panics {
		if p != nil {
			panic(p)
		}
	}
	return out
}

// upsOf – ups_of: вызывающие процедуры node и найдены ли все (поиск – горутиной, итог применяет reach по порядку).
func (ix *impIx) upsOf(node Proc, globs *py.Dict[string, string], low map[impT]bool, sink string, hasSink bool,
	sources *impSources) (r impUpsOut) {
	path, key := node.Path, node.Name
	md := impModule(ix.before, path)
	name, named, exported := key, false, false
	for _, side := range []string{"before", "after"} {
		for _, p := range ix.procs(path, side) {
			if py.Lower(p.Name) != key {
				continue
			}
			if !named {
				name, named = p.Name, true
			}
			exported = exported || p.Export
		}
	}
	r.ok = true
	if !impSoft(func() {
		if md.mk != "object" {
			cs := ix.callers(path, name)
			for _, c := range cs {
				if (Proc{c.File, py.Lower(c.Proc)}) != node {
					r.out = append(r.out, impUp{f: c.File, p: c.Proc, line: c.Line})
				}
			}
		}
		if g, _ := globs.Get(key); md.mk == "common" && py.Lower(g) == py.Lower(md.name) { // глобальный модуль
			call := pyre.Cached(`(?<![\w.])`+pyre.Escape(name)+`\s*\(`, pyre.I)
			var tmp []impUp
			for _, h := range ix.find(name+"(", BSL) {
				if h.File == path || call.Search(h.Text) == nil || impIsComment(h.Text) {
					continue
				}
				p := impEnclosing(ix.procs(h.File, "before"), h.Line)
				if p == nil {
					continue
				}
				own := false // своя с тем же именем
				for _, x := range ix.procs(h.File, "before") {
					if py.Lower(x.Name) == key {
						own = true
						break
					}
				}
				if !own {
					tmp = append(tmp, impUp{f: h.File, p: p.Name, line: h.Line})
				}
			}
			r.out = append(r.out, tmp...)
		}
		if exported && (md.mk == "object" || md.mk == "manager" || md.mk == "common" || md.mk == "recordset") {
			own := md.mk == "object" || md.mk == "manager" && low[impT{md.kind, py.Lower(md.name)}]
			var src *pyre.Regexp
			if md.mk == "common" && hasSink {
				src = sources.get(ix, md.name, sink)
			}
			if md.mk == "common" && src == nil {
				r.ok = false
			}
			for _, h := range ix.varHits(path, name) {
				pp := impEnclosing(ix.procs(h.File, "before"), h.Line)
				if pp == nil {
					continue
				}
				if own {
					r.out = append(r.out, impUp{f: h.File, p: pp.Name, line: h.Line})
					continue
				}
				re := src
				if re == nil {
					re = pyre.Cached(`"`+pyre.Escape(md.name)+`"`, pyre.I)
				}
				if md.mk != "common" || re.Search(impLitSub(pp.Text, impKeepStrings)) != nil {
					r.out = append(r.out, impUp{f: h.File, p: pp.Name, line: h.Line, how: 2, vk: key,
						vv: impVague{ImpShort(h.File, h.Line), name + "() у значения в переменной – такая процедура " +
							"доходит до правки, чья она – прогон не знает"}})
				}
			}
		}
		if md.mk == "common" && exported {
			hits, ok := ix.namedCalls(node, name)
			if !ok {
				r.blind, r.blinds, r.ok = name, true, false
			}
			for _, h := range hits {
				r.out = append(r.out, impUp{f: h.File, p: h.Proc, line: h.Line, how: 1})
			}
		}
	}) {
		r.ok = false
	}
	if md.mk == "manager" {
		for _, u := range r.out {
			if u.how == 0 && u.f != path {
				r.byName = true
				break
			}
		}
	}
	return r
}

func impKeepStrings(s string) string {
	if strings.HasPrefix(s, `"`) {
		return s
	}
	return ""
}

func (s *impSources) get(ix *impIx, mod, sink string) *pyre.Regexp {
	s.mu.Lock()
	e, ok := s.m[mod]
	if !ok {
		e = &impOnce[*pyre.Regexp]{}
		s.m[mod] = e
	}
	s.mu.Unlock()
	e.once.Do(func() {
		defer func() {
			if r := recover(); r != nil {
				e.err = impPanicErr(r)
			}
		}()
		e.v = ix.moduleSources(mod, sink)
	})
	if e.err != nil {
		panic(impFail{e.err})
	}
	return e.v
}

// localReaching – _local_reaching: процедуры модуля path, которые по его коду доходят до edited (и сами они), до и
// после правки; memo – разбор модуля на вызов reach. Итог – по возрастанию.
func (ix *impIx) localReaching(path string, edited []string, memo map[[2]string]map[string]*WitnessProcCalls) []string {
	out := map[string]bool{}
	var own map[string][]string
	if impModule(ix.before, path).mk == "object" {
		own = impImpliedAll()
	}
	sides := []string{"before"}
	if ix.edited.Has(path) {
		sides = []string{"before", "after"}
	}
	for _, side := range sides {
		cm, ok := memo[[2]string{path, side}]
		if !ok {
			ps := impMust(WitnessModuleCalls(ix.text(path, side), WitnessCallsOpts{Implied: own}))
			cm = make(map[string]*WitnessProcCalls, len(ps))
			for i := range ps {
				if _, dup := cm[ps[i].Key]; !dup {
					cm[ps[i].Key] = &ps[i]
				}
			}
			memo[[2]string{path, side}] = cm
		}
		got := map[string]bool{}
		for _, n := range edited {
			if cm[n] != nil {
				got[n] = true
			}
		}
		for {
			var more []string
			for k, p := range cm {
				if got[k] || !p.Parsed || len(p.Calls) == 0 {
					continue
				}
				for _, c := range p.Calls {
					if !c.Callee.Foreign && !c.Callee.Unknown && got[c.Callee.Key] {
						more = append(more, k)
						break
					}
				}
			}
			if len(more) == 0 {
				break
			}
			for _, k := range more {
				got[k] = true
			}
		}
		for k := range got {
			out[k] = true
		}
	}
	keys := make([]string, 0, len(out))
	for k := range out {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// qualifier – _qualifier: как код зовёт процедуру модуля path из другого модуля; ok=false – не по имени.
func (ix *impIx) qualifier(path string) (string, bool) {
	md := impModule(ix.before, path)
	if md.mk == "common" {
		return py.Lower(md.name), true
	}
	if md.mk == "manager" {
		if v, ok := ObjNames.Get(md.kind); ok {
			return py.Lower(v[0] + "." + md.name), true
		}
		if v, ok := RegNames.Get(md.kind); ok {
			return py.Lower(v[1] + "." + md.name), true
		}
	}
	return "", false
}

// procText – _proc_text: текст процедуры node – после правки у модулей правки, иначе до.
func (ix *impIx) procText(node Proc) string {
	side := "before"
	if ix.edited.Has(node.Path) {
		side = "after"
	}
	for _, p := range ix.procs(node.Path, side) {
		if py.Lower(p.Name) == node.Name {
			return p.Text
		}
	}
	return ""
}

// impReturns – _returns: функция body возвращает значение вызова call (шаблон).
func impReturns(body, call string) bool {
	if pyre.Cached(`(?<![\w.])(?:Возврат|Return)\s+(?:\w+\.)*`+call, pyre.I).Search(body) != nil {
		return true
	}
	for _, m := range pyre.Cached(`(?<![\w.])(\w+)\s*=\s*(?:\w+\.)*`+call, pyre.I).FindIter(body) {
		if pyre.Cached(`(?<![\w.])(?:Возврат|Return)\s+`+pyre.Escape(m.Group(1))+`\s*;`, pyre.I).Search(body) != nil {
			return true
		}
	}
	return false
}

// sinks – _sinks: где строка становится общим модулем по имени – шаблон вызова; ok=false – поиск не ответил или его
// выдача урезана.
func (ix *impIx) sinks() (string, bool) {
	cut := ix.cut.Load()
	var hits []impHit
	if !impSoft(func() { hits = append(ix.find("Вычислить(", BSL), ix.find("Eval(", BSL)...) }) {
		return "", false
	}
	if ix.cut.Load() > cut {
		return "", false
	}
	names := map[string]bool{"Вычислить": true, "Eval": true}
	for _, h := range hits {
		if impIsComment(h.Text) {
			continue
		}
		if p := impEnclosing(ix.procs(h.File, "before"), h.Line); p != nil &&
			impReturns(impLitSub(p.Text, impEmptyStr), impEval.Pattern()) {
			names[p.Name] = true
		}
	}
	var es []string
	for n := range names {
		es = append(es, pyre.Escape(n))
	}
	slices.Sort(es)
	return `(?<!\w)(?:` + strings.Join(es, "|") + `)\s*\(`, true
}

func impEmptyStr(string) string { return `""` }

// moduleSources – _module_sources: откуда значение общего модуля mod берётся в процедуре; nil – поиск не ответил.
func (ix *impIx) moduleSources(mod, sink string) *pyre.Regexp {
	lit := `"` + pyre.Escape(mod) + `"`
	var hits []impHit
	if !impSoft(func() { hits = ix.find(`"`+mod+`"`, BSL) }) {
		return nil
	}
	wraps := map[string]bool{}
	for _, h := range hits {
		if impIsComment(h.Text) || pyre.Cached(sink+`\s*`+lit, pyre.I).Search(h.Text) == nil {
			continue
		}
		if p := impEnclosing(ix.procs(h.File, "before"), h.Line); p != nil && impReturns(impLitSub(p.Text, impEmptyStr), sink) {
			wraps[p.Name] = true
		}
	}
	ws := make([]string, 0, len(wraps))
	for w := range wraps {
		ws = append(ws, w)
	}
	slices.Sort(ws)
	parts := []string{lit, sink + impNoArg}
	for _, w := range ws {
		parts = append(parts, `(?<!\w)`+pyre.Escape(w)+`\s*\(`)
	}
	return pyre.Cached(strings.Join(parts, "|"), pyre.I)
}

// namedCalls – _named_calls: вызовы процедуры общего модуля node по имени в строке; ok=false – поиск не ответил.
func (ix *impIx) namedCalls(node Proc, name string) ([]impCaller, bool) {
	mod := impModule(ix.before, node.Path).name
	var hits []impHit
	if !impSoft(func() { hits = ix.find(mod+"."+name+`"`, BSL) }) {
		return nil, false
	}
	out := []impCaller{}
	for _, h := range hits {
		if impIsComment(h.Text) {
			continue
		}
		if p := impEnclosing(ix.procs(h.File, "before"), h.Line); p != nil {
			out = append(out, impCaller{h.File, p.Name, h.Line})
		}
	}
	return out, true
}

// varHits – _var_hits: вызовы «.Имя(» процедуры модуля path с получателем – не общим модулем и не менеджером по имени.
func (ix *impIx) varHits(path, name string) []impHit {
	var out []impHit
	re := pyre.Cached(`([\w.]+)\.`+pyre.Escape(name)+`\s*\(`, pyre.I)
	for _, h := range ix.find("."+name+"(", BSL) {
		if h.File == path || impIsComment(h.Text) || impModule(ix.before, h.File).mk == "form" {
			continue
		}
		if m := re.Search(h.Text); m != nil && ix.namedModule(m.Group(1)) {
			continue
		}
		out = append(out, h)
	}
	return out
}

// namedModule – _named_module: получатель вызова – общий модуль или менеджер по имени.
func (ix *impIx) namedModule(qual string) bool {
	parts := strings.Split(qual, ".")
	if len(parts) == 1 {
		return ix.commonPath(parts[0]) != ""
	}
	return len(parts) == 2 && (impByMgr.Has(py.Lower(parts[0])) || impRegByMgr.Has(py.Lower(parts[0])))
}

// setPath – _set_path: модуль набора записей регистра kind.name.
func (ix *impIx) setPath(kind, name string) string {
	d, ok := source.TypeDirs.Get(kind)
	if !ok {
		panic(&py.Exc{Type: "KeyError", Msg: py.ReprStr(kind)})
	}
	return ix.before.Root + "/" + d + "/" + ix.properName(kind, name) + "/Ext/RecordSetModule.bsl"
}

// subHandlers – _sub_handlers: обработчики подписок на события events источника «src.name» и «src» по возрастанию.
func (ix *impIx) subHandlers(src, name string, events []string) []Proc {
	ix.subsOnce.Do(func() {
		subs := py.NewDict[[2]string, [][2]string]()
		ix.subs = subs
		defer func() {
			if r := recover(); r != nil {
				ix.subsErr = impPanicErr(r)
			}
		}()
		impSoft(func() { // SourceError – подписки, прочитанные до него
			for _, x := range ix.subscriptions() {
				parts := append(strings.Split(x.Handler, "."), "", "")
				path := ix.commonPath(parts[1])
				if path == "" {
					continue
				}
				for _, t := range x.Types {
					k := [2]string{py.Lower(t), py.Lower(x.Event)}
					v, _ := subs.Get(k)
					subs.Set(k, append(v, [2]string{path, py.Lower(parts[2])}))
				}
			}
		})
	})
	if ix.subsErr != nil {
		panic(impFail{ix.subsErr})
	}
	set := map[Proc]bool{}
	for _, t := range []string{py.Lower(src + "." + name), py.Lower(src)} {
		for _, ev := range events {
			hs, _ := ix.subs.Get([2]string{t, ev})
			for _, h := range hs {
				set[Proc{h[0], h[1]}] = true
			}
		}
	}
	return impSortedP(set)
}

// ---------- _text_calls ----------

// impTextCall – вызов в тексте: ключ процедуры модуля или ("?", ключ, получатель | None).
type impTextCall struct {
	key     string
	unknown bool
	recv    string
	hasRecv bool
	line    int
	via     string
}

// impTextCalls – _text_calls: вызовы в тексте процедуры (first – строка её начала) без комментариев и строк.
func impTextCalls(text string, procs *py.Dict[string, *impProc], own bool, first int,
	globals *py.Dict[string, string]) []impTextCall {
	code := impLitSub(text, func(s string) string { return `""` + strings.Repeat("\n", strings.Count(s, "\n")) })
	var out []impTextCall
	for _, m := range impNameCall.FindIter(code) {
		k, at := py.Lower(m.Group(1)), m.Start(0)
		if impNotCall.Search(impBackRunes(code, at, 12)) != nil {
			continue
		}
		q, hasQ := impCallReceiver(code, at)
		line := first + strings.Count(code[:at], "\n")
		if hasQ && (q == "" || q == "этотобъект" || q == "thisobject") {
			switch {
			case procs.Has(k):
				out = append(out, impTextCall{key: k, line: line})
			case own && impOps.Has(k):
				op, _ := impOps.Get(k)
				for _, h := range impImpliedOf(op) {
					if procs.Has(h) {
						out = append(out, impTextCall{key: h, line: line, via: m.Group(1)})
					}
				}
			case q == "" && globals.Has(k):
				g, _ := globals.Get(k)
				out = append(out, impTextCall{key: k, unknown: true, recv: py.Lower(g), hasRecv: true, line: line})
			}
			continue
		}
		out = append(out, impTextCall{key: k, unknown: true, recv: q, hasRecv: hasQ, line: line})
	}
	return out
}

// impBackRunes – code[max(0, at-n):at] в символах.
func impBackRunes(code string, at, n int) string {
	i := at
	for range n {
		if i == 0 {
			break
		}
		_, sz := utf8.DecodeLastRuneInString(code[:i])
		i -= sz
	}
	return code[i:at]
}

// impCallReceiver – _call_receiver: получатель вызова, имя которого начинается с at: "" – без получателя, имена через
// точку в нижнем регистре; ok=false – выражение (None).
func impCallReceiver(code string, at int) (string, bool) {
	var names []string
	i := at
	for {
		j := len(py.RStrip(code[:i]))
		if j == 0 || code[j-1] != '.' {
			slices.Reverse(names)
			return py.Lower(strings.Join(names, ".")), true
		}
		j = len(py.RStrip(code[:j-1]))
		k := j
		for k > 0 {
			r, sz := utf8.DecodeLastRuneInString(code[:k])
			if !py.IsWord(r) {
				break
			}
			k -= sz
		}
		if k == j {
			return "", false
		}
		names = append(names, code[k:j])
		i = k
	}
}

// ---------- _Forward ----------

// impFwdT – _Forward: путь вниз от исполненного (_missed) на стороне правки. Память (memo, index, spent) зависит от
// порядка вопросов – только последовательно, в порядке Python.
type impFwdT struct {
	ix         *impIx
	side       string
	graph      map[Proc]*impGNode
	got        map[Proc]bool
	methods    map[string]map[Proc]bool
	ops        map[string]string
	strings    map[Proc][]impCallE
	blind      []string
	sites      impOpSites
	inside     map[Proc]bool // nil – None: поиск вверх не замкнулся
	vague      map[impVagueKey]impVague
	vagueNames map[string]bool
	found      map[Proc]bool
	globals    *py.Dict[string, string]
	globalsMap map[string]string
	names      map[string][]Proc
	memo       map[Proc]any // true | false | строка
	rough      map[Proc][]impCallE
	parsed     map[Proc][]impCallE
	texts      map[string]*py.Dict[string, *impProc]
	mods       map[[2]string]*bsl.Module
	index      map[Proc]int
	spent      int
}

func newImpFwd(ix *impIx, side string, graph map[Proc]*impGNode, got map[Proc]bool, methods map[string]map[Proc]bool,
	ops map[string]string, strs map[Proc][]impCallE, blind []string, sites impOpSites, inside map[Proc]bool,
	vague map[impVagueKey]impVague, found, searched map[Proc]bool) *impFwdT {
	w := &impFwdT{ix: ix, side: side, graph: graph, got: got, methods: methods, ops: ops, strings: strs, blind: blind,
		sites: sites, inside: inside, vague: vague, vagueNames: map[string]bool{}, found: found,
		names: map[string][]Proc{}, memo: map[Proc]any{}, rough: map[Proc][]impCallE{}, parsed: map[Proc][]impCallE{},
		texts: map[string]*py.Dict[string, *impProc]{}, mods: map[[2]string]*bsl.Module{}, index: map[Proc]int{}}
	for k := range vague {
		w.vagueNames[k.key] = true
	}
	w.globals = ix.catalogGlobal()
	w.globalsMap = map[string]string{}
	for k, v := range w.globals.All() {
		w.globalsMap[k] = v
	}
	rest := map[Proc]bool{}
	for n := range got {
		if !searched[n] {
			rest[n] = true
		}
	}
	for _, n := range impSortedP(rest) {
		if g := graph[n]; g != nil && g.export {
			w.names[n.Name] = append(w.names[n.Name], n)
		}
	}
	return w
}

func (w *impFwdT) name(node Proc) string {
	if g := w.graph[node]; g != nil {
		return g.name
	}
	if p, ok := w.procsOf(node.Path).Get(node.Name); ok {
		return p.Name
	}
	return node.Name
}

func (w *impFwdT) sideOf(path string) string {
	if w.side == "b" && w.ix.edited.Has(path) {
		return "after"
	}
	return "before"
}

// procsOf – _procs: процедуры модуля на стороне правки {ключ: процедура}.
func (w *impFwdT) procsOf(path string) *py.Dict[string, *impProc] {
	if d, ok := w.texts[path]; ok {
		return d
	}
	d := py.NewDict[string, *impProc]()
	for _, p := range w.ix.procs(path, w.sideOf(path)) {
		d.Set(py.Lower(p.Name), p)
	}
	w.texts[path] = d
	return d
}

func (w *impFwdT) extra(node Proc) []impCallE {
	var out []impCallE
	if g := w.graph[node]; g != nil {
		for _, c := range g.calls {
			if c.line == impNoLine || c.via == impPosted {
				out = append(out, c)
			}
		}
	}
	return append(out, w.strings[node]...)
}

func (w *impFwdT) own(path string) bool { return impModule(w.ix.before, path).mk == "object" }

// roughOf – rough: вызовы процедуры node по тексту.
func (w *impFwdT) roughOf(node Proc) []impCallE {
	if c, ok := w.rough[node]; ok {
		return c
	}
	procs := w.procsOf(node.Path)
	text, first := "", 1
	if p, ok := procs.Get(node.Name); ok {
		text, first = p.Text, p.Line
	}
	out := []impCallE{}
	for _, c := range impTextCalls(text, procs, w.own(node.Path), first, w.globals) {
		if !c.unknown {
			out = append(out, impCallE{Proc{node.Path, c.key}, c.line, []CallGate{}, c.via})
			continue
		}
		for _, t := range w.resolve(c.key, c.recv, node.Path, c.line) {
			out = append(out, impCallE{t, c.line, []CallGate{}, c.via})
		}
	}
	have := map[Proc]bool{}
	for _, x := range out {
		have[x.t] = true
	}
	res := append(slices.Clip(out), w.strings[node]...)
	for _, c := range w.extra(node) {
		if !have[c.t] {
			res = append(res, c)
		}
	}
	w.rough[node] = res
	return res
}

// callsOf – calls: вызовы процедуры node по разбору.
func (w *impFwdT) callsOf(node Proc) []impCallE {
	if c, ok := w.parsed[node]; ok {
		return c
	}
	path, key := node.Path, node.Name
	mk := [2]string{path, w.sideOf(path)}
	m, ok := w.mods[mk]
	if !ok {
		m = wModule(w.ix.text(path, mk[1]))
		w.mods[mk] = m
	}
	var out []impCallE
	var cs []WitnessCall
	parsedOK := true
	if m.Proc(key) != nil {
		var implied map[string][]string
		if w.own(path) {
			implied = impImpliedAll()
		}
		var err error
		cs, parsedOK, err = WitnessProcCallsOf(m, key, WitnessCallsOpts{Implied: implied, AllMethods: true,
			Globals: w.globalsMap})
		impCheck(err)
	}
	if !parsedOK { // не разбирается: вызовы – по тексту, без условий пути: к сверке по коду
		for _, c := range w.roughOf(node) {
			line := impNoLine
			if c.via == impPosted || c.via == impNamed {
				line = c.line
			}
			out = append(out, impCallE{c.t, line, c.gates, c.via})
		}
	} else {
		out = []impCallE{}
		for _, c := range cs {
			via := ""
			if c.HasMethod {
				via = c.Method
			}
			if !c.Callee.Unknown && !c.Callee.Foreign {
				out = append(out, impCallE{Proc{path, c.Callee.Key}, c.Line, c.Gates, via})
				continue
			}
			recv := c.Callee.Recv
			if !c.Callee.HasRecv {
				recv = ""
			}
			for _, t := range w.resolve(c.Callee.Key, recv, path, c.Line) {
				out = append(out, impCallE{t, c.Line, c.Gates, via})
			}
		}
		seen := map[Proc]bool{}
		for _, x := range out {
			seen[x.t] = true
		}
		for _, c := range w.extra(node) {
			if !seen[c.t] {
				out = append(out, c)
			}
		}
		for _, x := range out {
			seen[x.t] = true
		}
		for _, c := range w.roughOf(node) { // в тексте есть, разбор не видит: к сверке по коду
			if !seen[c.t] {
				out = append(out, impCallE{c.t, impNoLine, []CallGate{}, c.via})
			}
		}
	}
	w.parsed[node] = out
	return out
}

// resolve – _resolve: вызов «Получатель.Метод(» (q – получатель, "" – None или без получателя) → вызываемые.
func (w *impFwdT) resolve(k, q, path string, line int) []Proc {
	ix := w.ix
	parts := strings.Split(q, ".")
	if q != "" && len(parts) == 1 {
		if f := ix.commonPath(q); f != "" {
			return []Proc{{f, k}}
		}
	}
	if len(parts) == 2 {
		if kind, ok := impRegByMgr.Get(parts[0]); ok && impNewSet[k] {
			return w.setWrites(kind, parts[1])
		}
		kind, ok := impByMgr.Get(parts[0])
		if !ok {
			kind, ok = impRegByMgr.Get(parts[0])
		}
		if ok {
			d, _ := source.TypeDirs.Get(kind)
			return []Proc{{ix.before.Root + "/" + d + "/" + ix.properName(kind, parts[1]) + "/Ext/ManagerModule.bsl", k}}
		}
	}
	if (k == "записать" || k == "write") && len(parts) >= 2 &&
		(parts[len(parts)-2] == "движения" || parts[len(parts)-2] == "registerrecords") {
		var out []Proc
		for _, kind := range RegNames.Keys() {
			out = append(out, w.setWrites(kind, parts[len(parts)-1])...)
		}
		return out
	}
	out := impSortedP(w.methods[k])
	in := func(p Proc) bool { return slices.Contains(out, p) }
	need := false
	for _, n := range w.names[k] {
		if !in(n) {
			need = true
		}
	}
	if need || w.vagueNames[k] {
		out = append(out, Proc{"?", k})
	}
	if op, ok := impOps.Get(k); ok {
		for _, t := range w.siteTypes(path, line, op) {
			if t == (impT{}) {
				if _, has := w.ops[op]; (has || w.vagueNames[k]) && !in(Proc{"?", k}) {
					out = append(out, Proc{"?", k})
				}
				continue
			}
			f := ix.objectPath(t[0], t[1])
			if ix.text(f, "before") != "" {
				for _, h := range impImpliedOf(op) {
					if w.procsOf(f).Has(h) {
						out = append(out, Proc{f, h})
					}
				}
			}
			out = append(out, ix.subHandlers(t[0]+"Object", t[1], impImpliedOf(op))...)
		}
	}
	return out
}

func (w *impFwdT) setWrites(kind, name string) []Proc {
	f := w.ix.setPath(kind, name)
	var out []Proc
	if w.ix.text(f, "before") != "" {
		for _, k := range w.procsOf(f).Keys() {
			if slices.Contains(impImpliedOf("write"), k) {
				out = append(out, Proc{f, k})
			}
		}
	}
	return append(out, w.ix.subHandlers(kind+"RecordSet", name, impImpliedOf("write"))...)
}

// siteTypes – _site_types: типы объекта места операции op в строке line модуля path на стороне правки.
func (w *impFwdT) siteTypes(path string, line int, op string) []impT {
	side := w.sideOf(path)
	got, ok := w.sites.Get(impOpSiteKey{side, path, line, op})
	if ok || side == "before" || line == impNoLine {
		return impSortedT(got)
	}
	p := impEnclosing(w.ix.procs(path, "after"), line)
	if p == nil {
		return nil
	}
	for _, q := range w.ix.procs(path, "before") {
		if py.Lower(q.Name) == py.Lower(p.Name) {
			got, _ := w.sites.Get(impOpSiteKey{"before", path, q.Line + line - p.Line, op})
			return impSortedT(got)
		}
	}
	return nil
}

// known – _known: итог вызываемой, если его не надо искать: true | false | строка | nil – искать.
func (w *impFwdT) known(t Proc, at *Proc, line int, top bool) any {
	if t.Path == "?" {
		var x *impVague
		if at != nil {
			if v, ok := w.vague[impVagueKey{*at, t.Name}]; ok {
				x = &v
			}
		}
		if x != nil || w.inside != nil {
			switch {
			case x == nil:
				return false
			case top:
				return x.text
			}
			return x.at + " зовёт " + x.text
		}
	}
	if w.inside != nil && !w.inside[t] {
		return false
	}
	if t.Path == "?" {
		where := ""
		if at != nil && !top {
			where = impShortL(at.Path, line) + " зовёт "
		}
		for _, n := range w.names[t.Name] {
			if !w.methods[t.Name][n] {
				return where + w.graph[n].name + "() у значения в переменной – такая процедура доходит до правки, " +
					"чья она – прогон не знает"
			}
		}
		op, ok := impOps.Get(t.Name)
		v, has := w.ops[op]
		if !ok || !has {
			return false // имя процедуры, до которой дошёл поиск вверх, а здесь не она (vague)
		}
		return where + t.Name + "() у объекта, тип которого разбор не определил однозначно, – если это объект " +
			"правки, его " + v + " доходит до правки"
	}
	if w.got[t] || w.found[t] {
		return true
	}
	if v, ok := w.memo[t]; ok {
		return v
	}
	return nil
}

func impIsStr(x any) bool {
	_, ok := x.(string)
	return ok
}

// reaches – доходит ли процедура node (вызов at в строке line) по коду до правки: true | false | строка. Обход вглубь
// с компонентами сильной связности (Тарьян).
func (w *impFwdT) reaches(node Proc, at *Proc, line int) any {
	if x := w.known(node, at, line, true); x != nil {
		return x
	}
	low, local := map[Proc]int{}, map[Proc]any{}
	var stack []Proc
	on := map[Proc]bool{}
	type frame struct {
		n  Proc
		cs []impCallE
		i  int
	}
	enter := func(n Proc) *frame {
		v := len(w.index)
		w.index[n], low[n] = v, v
		stack = append(stack, n)
		on[n] = true
		local[n] = false
		w.spent++
		return &frame{n, w.roughOf(n), 0}
	}
	frames := []*frame{enter(node)}
	for len(frames) > 0 {
		f := frames[len(frames)-1]
		n := f.n
		pushed := false
		for f.i < len(f.cs) {
			c := f.cs[f.i]
			f.i++
			x := w.known(c.t, &n, c.line, false)
			if c.via == impNamed && x != false && !impIsStr(x) {
				x = impShortL(n.Path, c.line) + " зовёт " + w.name(c.t) + " по имени в строке"
			}
			if x == nil {
				if on[c.t] {
					low[n] = min(low[n], w.index[c.t])
					continue
				}
				if w.spent < impFwd {
					frames = append(frames, enter(c.t))
					pushed = true
					break
				}
				x = "путь дальше " + impShortL(n.Path, c.line) + " разбор не довёл – предел " + strconv.Itoa(impFwd) +
					" процедур"
			}
			if x == true { // доходит: и всё, что на пути к ней
				for _, s := range stack {
					w.memo[s] = true
				}
				return true
			}
			if x != false && local[n] == false {
				local[n] = x
			}
		}
		if pushed {
			continue
		}
		frames = frames[:len(frames)-1]
		if low[n] == w.index[n] {
			var scc []Proc
			for len(scc) == 0 || scc[len(scc)-1] != n {
				s := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				scc = append(scc, s)
				delete(on, s)
			}
			var v any = false
			for _, m := range scc {
				if local[m] != false {
					v = local[m]
					break
				}
			}
			for _, m := range scc {
				w.memo[m] = v
			}
		}
		if len(frames) > 0 {
			p := frames[len(frames)-1].n
			low[p] = min(low[p], low[n])
			if v, ok := w.memo[n]; ok && v != false && local[p] == false {
				local[p] = v
			}
		}
	}
	return w.memo[node]
}

// ---------- _missed ----------

// impSideRun – прогон стороны для _missed: исполненные, вызванные, решения условий.
type impSideRun struct {
	side        string
	ran, called map[Proc]bool
	conds       impConds
}

// impMissed – _missed: прогон до изменённых процедур не дошёл – что помешало, по пути к правке по коду.
func impMissed(reach map[string]*impReachSide, watch map[Proc]bool, runs []impSideRun) any {
	var open, fixed []impWhy
	for _, sr := range runs {
		r, ok := reach[sr.side]
		if !ok {
			continue
		}
		fwd := r.fwd
		ran, called := sr.ran, sr.called
		seen := false
		notRan := map[Proc]bool{}
		for p := range called {
			if !ran[p] {
				notRan[p] = true
			}
		}
		for _, node := range impSortedP(notRan) {
			if fwd.reaches(node, nil, impNoLine) != false {
				open = append(open, impWhy{"вызов " + ImpShort(node.Path, nil) + "." + fwd.name(node) +
					" упёрся в бюджет исполнителя – что он даст, прогон не знает", 2})
				seen = true
			}
		}
		for _, node := range impSortedP(ran) {
			all := true
			for _, c := range fwd.roughOf(node) {
				if !(called[c.t] || fwd.reaches(c.t, &node, c.line) == false) {
					all = false
					break
				}
			}
			if all {
				continue // ни один вызов в тексте до правки не доходит – разбор с условиями не нужен
			}
			whole := sr.conds.whole[node]
			for _, c := range fwd.callsOf(node) {
				if called[c.t] {
					continue
				}
				x := fwd.reaches(c.t, &node, c.line)
				if x == false {
					continue
				}
				seen = true
				at := ImpShort(node.Path, nil) + "." + fwd.name(node)
				if c.line > 0 {
					at = ImpShort(node.Path, c.line)
				}
				gates := make([]impGate, len(c.gates))
				for i, g := range c.gates {
					gates[i] = impGate{g.Line, impB(g.Branch)}
				}
				if c.line > 0 && c.via != impPosted {
					if g, ok := impGateOf(node.Path, gates, sr.conds, whole); ok && g.by == "место" {
						fixed = append(fixed, g.impWhy) // вызов не пускает код места: что он дал бы – не важно
						continue
					}
				}
				switch {
				case x != true:
					open = append(open, impWhy{"через " + at + " – " + pstr(x), 2})
				case c.via == impNamed:
					open = append(open, impWhy{at + " зовёт " + fwd.name(c.t) + " по имени в строке – дойдёт ли, решают " +
						"данные: сверь по коду", 2})
				case c.line == impNoLine:
					open = append(open, impWhy{at + " зовёт " + fwd.name(c.t) + " – вызов нашёл поиск, разбор – нет: " +
						"сверь по коду", 2})
				case c.via == impPosted:
					open = append(open, impWhy{ImpShort(node.Path, nil) + "." + fwd.name(node) + " исполнена, а набор " +
						ImpShort(c.t.Path, nil) + " прогон не записал – запишет ли его проведение при других данных, " +
						"прогон не разбирает", 1})
				default:
					if g, ok := impGateOf(node.Path, gates, sr.conds, whole); ok {
						if g.by == "данные" {
							open = append(open, g.impWhy)
						} else {
							fixed = append(fixed, g.impWhy)
						}
					} else if c.via != "" {
						open = append(open, impWhy{at + " " + c.via + "() – обработчик " + fwd.name(c.t) + " платформа " +
							"вызовет, исполнитель в коде модуля – нет: сверь по коду", 1})
					} else {
						open = append(open, impWhy{"через " + at + " до правки не дошли – путь решили данные, которых " +
							"прогон не знает", 1})
					}
				}
			}
		}
		subNodes := make(map[Proc]bool, len(r.subs))
		for n := range r.subs {
			subNodes[n] = true
		}
		for _, node := range impSortedP(subNodes) {
			if !called[node] {
				fixed = append(fixed, impWhy{fwd.name(node) + " – обработчик подписки " +
					strings.Join(head(r.subs[node], 2), ", ") + ": операция места это событие не вызвала", 1})
			}
		}
		if seen {
			continue
		}
		if len(fwd.blind) > 0 {
			open = append(open, impWhy{"вызовы " + strings.Join(head(fwd.blind, 3), ", ") + " по имени в строке " +
				"поиск не нашёл: не ответил", 2})
			continue
		}
		mods := py.NewDict[string, []string]()
		for _, p := range impSortedP(ran) {
			if r.modules[p.Path] {
				v, _ := mods.Get(p.Path)
				mods.Set(p.Path, append(v, fwd.name(p)))
			}
		}
		var shown []string
		rest := 0
		for i, p := range mods.Keys() {
			ns, _ := mods.Get(p)
			rest += len(ns)
			if i < 2 {
				shown = append(shown, ImpShort(p, nil)+": "+strings.Join(head(ns, 3), ", "))
				rest -= len(head(ns, 3))
			}
		}
		editedSet := map[string]bool{}
		for p := range watch {
			editedSet[p.Path] = true
		}
		edited := make([]string, 0, len(editedSet))
		for p := range editedSet {
			edited = append(edited, p)
		}
		slices.Sort(edited)
		if len(ran) > 0 {
			s := "исполнено процедур: " + strconv.Itoa(len(ran))
			if mods.Len() > 0 {
				s = "исполнены " + strings.Join(shown, "; ")
				if rest != 0 {
					s += " и ещё " + strconv.Itoa(rest)
				}
			}
			fixed = append(fixed, impWhy{s + " – до правки по коду не доходят ни на какой ветке", 2})
		}
		for _, p := range edited {
			if r.forms[p] {
				fixed = append(fixed, impWhy{ImpShort(p, nil) + " – модуль формы: операция вне формы его не исполняет", 2})
			}
		}
		if mods.Len() == 0 {
			var other []string
			for _, p := range edited {
				if !r.forms[p] {
					other = append(other, ImpShort(p, nil))
				}
			}
			if len(other) > 0 {
				fixed = append(fixed, impWhy{"операция места " + strings.Join(other, ", ") + " не исполняла – до " +
					"правки не доходит", 2})
			}
		}
	}
	return impVerdict(open, fixed)
}
