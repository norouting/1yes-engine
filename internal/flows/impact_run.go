// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/impact.py: run, over, _pairs (прогоны контекстов до и после правки), _run_context, _conds,
// _called, decisions, path_changes, _edited_conditions, _decided, _side, _gate, _cond_text, _same_path, _outside,
// _stage, _restage, edit_inputs, _said, witnesses, _takes, _same, _with, contexts, _key, _loads, _variants, _pair,
// label, spec, universal, _fields
package flows

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"hash/maphash"
	"maps"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/par"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// impCodeOps – CODE_OPS ядра (rt/start): операция места → имя этапа «Из кода: ...».
var impCodeOps = map[string]string{"write": "запись", "post": "проведение", "unpost": "отмена проведения",
	"mark": "пометка на удаление", "check": "проверка заполнения", "call": "вызов"}

// ---------- прогон контекста ----------

type impCondKey struct {
	path string
	line int
}

// impIn – вход условия: (значение, основание).
type impIn struct {
	val   any
	basis string
}

// impCond – решения условия строки: итоги (1 – Истина, 2 – Ложь, 4 – неизвестно), основания (множество), входы
// (dict: порядок вставки). Срезами, а не картами: условий – тысячи на прогон, и прогоны лежат в памяти до отчёта.
type impCond struct {
	m     int
	basis []string
	ins   []impInKV
}

type impInKV struct {
	name string
	in   impIn
}

func (c *impCond) addBasis(b string) {
	if !slices.Contains(c.basis, b) {
		c.basis = append(c.basis, b)
	}
}

// setIn – ins[name] = in (ключ, который уже есть, остаётся на своём месте).
func (c *impCond) setIn(name string, in impIn) {
	for i := range c.ins {
		if c.ins[i].name == name {
			c.ins[i].in = in
			return
		}
	}
	c.ins = append(c.ins, impInKV{name, in})
}

func (c *impCond) hasIn(name string) bool {
	return slices.ContainsFunc(c.ins, func(x impInKV) bool { return x.name == name })
}

// impConds – _conds: решения по строкам и процедуры, все решения которых – основаниями PLACE.
type impConds struct {
	out   map[impCondKey]*impCond
	whole map[Proc]bool
}

// impDecKey – ключ decisions: (модуль коротко, процедура, условие | RAN_QUERY).
type impDecKey [3]string

// impRunOut – _run_context: факты (nil – None), решения условий, сбой (nil | текст), исполненные, вызванные,
// решения условий по строкам; cost – секунд прогона (помощник Go: порядок запуска прогонов входов правки).
type impRunOut struct {
	facts  *Facts
	dec    map[impDecKey][]string
	err    any
	ran    map[Proc]bool
	called map[Proc]bool
	conds  impConds
	cost   float64
}

func impFailed(text string) *impRunOut {
	return &impRunOut{err: text, dec: map[impDecKey][]string{}, ran: map[Proc]bool{}, called: map[Proc]bool{},
		conds: impConds{out: map[impCondKey]*impCond{}, whole: map[Proc]bool{}}}
}

// impRunContext – _run_context: прогон сценария и то, что impact берёт у него; исключение Python – сбой контекста
// (текстом), ошибка не из Python – ошибкой.
func impRunContext(run func(*source.Repo, Spec) (*Run, error), repo *source.Repo, spec Spec, files []string) (
	*impRunOut, error) {
	var out *impRunOut
	var err error
	if e := base.CatchAny(func() {
		var r *Run
		if r, err = run(repo, spec); err != nil {
			return
		}
		var b *Brief
		if b, err = NewBrief(r, files); err != nil {
			return
		}
		o := &impRunOut{facts: FactsOf(b)}
		o.dec = impDecisions(b)
		o.ran = Ran(b)
		o.called = impCalledOf(b)
		o.conds = impCondsOf(b)
		out = o
	}); e != nil {
		err = e
	}
	if err != nil {
		text, ok := PyExcText(err)
		if !ok {
			return nil, err
		}
		return impFailed(text), nil
	}
	return out, nil
}

// impCallAt – (модуль, процедура в нижнем регистре) вызова i; ok=false – KeyError или IndexError (вида нет в путях
// журнала).
func impCallAt(b *Brief, i int) (p Proc, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			if e, isExc := r.(*py.Exc); isExc && (e.Type == "IndexError" || e.Type == "KeyError") {
				p, ok = Proc{}, false
				return
			}
			panic(r)
		}
	}()
	if i < 0 || i >= len(b.T.Calls.Proc) {
		return Proc{}, false
	}
	pi := b.T.Calls.Proc[i]
	if pi < 0 || pi >= len(b.T.Procs) {
		return Proc{}, false
	}
	path, found := b.Path(pi)
	if !found {
		return Proc{}, false
	}
	return Proc{path, b.ProcLow(pi)}, true
}

func impIndex(xs []any, i int) any {
	if i < 0 || i >= len(xs) {
		indexErr()
	}
	return xs[i]
}

// impCondsOf – _conds(b): решения условий всех модулей прогона по строкам; основание условия без входов – «код», со
// входами – из журнала; входы через данные – «поток».
func impCondsOf(b *Brief) impConds {
	// процедура вызова по номеру – один раз: вызовы прогона – номера подряд от 0 (срез, а не словарь: его рост – 1,5%
	// выделений отчёта e3), номера вне журнала – словарём
	where, seenAt := make([]Proc, max(b.N, 0)), make([]int8, max(b.N, 0)) // seenAt: 1 – есть, 2 – нет
	whereX, none := map[int]Proc{}, map[int]bool{}
	at := func(i int) (Proc, bool) {
		if i >= 0 && i < len(where) {
			switch seenAt[i] {
			case 1:
				return where[i], true
			case 2:
				return Proc{}, false
			}
			w, ok := impCallAt(b, i)
			if seenAt[i] = 2; ok {
				where[i], seenAt[i] = w, 1
			}
			return w, ok
		}
		if w, ok := whereX[i]; ok {
			return w, true
		}
		if none[i] {
			return Proc{}, false
		}
		w, ok := impCallAt(b, i)
		if ok {
			whereX[i] = w
		} else {
			none[i] = true
		}
		return w, ok
	}
	out := map[impCondKey]*impCond{}
	of := func(k impCondKey) *impCond {
		c := out[k]
		if c == nil {
			c = &impCond{}
			out[k] = c
		}
		return c
	}
	seen, bad := map[Proc]bool{}, map[Proc]bool{}
	cu := list(get(get(b.T.Raw, "calls"), "cond_unknown"))
	for i := 0; i < b.N; i++ {
		if w, ok := at(i); ok {
			seen[w] = true
			if truthy(impIndex(cu, i)) {
				bad[w] = true
			}
		}
	}
	for _, x := range list(get(b.T.Raw, "cond_lines")) {
		v := list(x)
		call, line, m := toInt(v[0]), toInt(v[1]), toInt(v[2])
		if call < 0 {
			continue
		}
		w, ok := at(call)
		if !ok {
			continue
		}
		c := of(impCondKey{w.Path, line})
		c.m |= m
		if m&4 != 0 {
			c.addBasis("неизвестно")
		} else {
			c.addBasis("код")
		}
	}
	one := func(call int, kind string, line int, d any, via bool) {
		if kind != "decision" || call < 0 {
			return
		}
		w, ok := at(call)
		if !ok {
			return
		}
		c := of(impCondKey{w.Path, line})
		bit := 4
		if s, isStr := get(d, "v").(string); isStr {
			switch s {
			case "Истина":
				bit = 1
			case "Ложь":
				bit = 2
			}
		}
		c.m |= bit
		how := "поток"
		if !via {
			how = "неизвестно"
			if h := get(d, "how"); truthy(h) {
				how = pstr(h)
			}
		}
		c.addBasis(how)
		ins := list(get(d, "in"))
		basis := list(get(d, "basis"))
		if !truthy(get(d, "basis")) {
			basis = make([]any, len(ins))
			for j := range basis {
				basis[j] = "неизвестно"
			}
		}
		for j := 0; j < min(len(ins), len(basis)); j++ {
			y := list(ins[j])
			c.setIn(pstr(y[2]), impIn{y[3], pstr(basis[j])})
		}
		for _, y0 := range list(get(d, "from_in")) {
			y := list(y0)
			if !c.hasIn(pstr(y[2])) {
				c.setIn(pstr(y[2]), impIn{y[3], "поток"})
			}
		}
		if !impPlace[how] || c.m&4 != 0 {
			bad[w] = true
		}
	}
	for _, e := range b.T.Events {
		one(e.Call, e.Kind, e.Line, e.D, false)
	}
	for _, e := range list(get(b.T.Raw, "via_dec")) {
		x := list(e)
		one(toInt(x[0]), pstr(x[2]), toInt(x[3]), x[5], true)
	}
	whole := map[Proc]bool{}
	for w := range seen {
		if !bad[w] {
			whole[w] = true
		}
	}
	return impConds{out, whole}
}

// impCalledOf – _called(b): процедуры, которые прогон вызвал, с любым исходом.
func impCalledOf(b *Brief) map[Proc]bool {
	out := map[Proc]bool{}
	seen := map[int]bool{}
	for _, p := range b.T.Calls.Proc {
		if seen[p] {
			continue
		}
		seen[p] = true
		path, ok := b.Path(p)
		if !ok {
			continue // модуль вида, которого нет в путях журнала
		}
		out[Proc{path, py.Lower(b.T.Procs[p].Name)}] = true
	}
	return out
}

func impWords(s string) string { return strings.Join(strings.FieldsFunc(s, py.IsSpace), " ") }

// impDecisions – decisions(brief): решения условий своего и прикладного кода {(модуль, процедура, условие):
// [значения]}, запросы – отпечатки текстов.
func impDecisions(b *Brief) map[impDecKey][]string {
	t, c := b.T, b.T.Calls
	acc := map[impDecKey]map[string]bool{}
	add := func(k impDecKey, v string) {
		if acc[k] == nil {
			acc[k] = map[string]bool{}
		}
		acc[k][v] = true
	}
	texts := list(t.Texts)
	for _, e := range t.Events {
		if e.Kind != "decision" && e.Kind != "query" || e.Call < 0 {
			continue
		}
		if e.Call >= len(b.Layer) {
			indexErr()
		}
		if b.Layer[e.Call] == LIB {
			continue
		}
		pr := t.Procs[c.Proc[e.Call]]
		if e.Kind == "query" {
			text := ""
			if x := get(e.D, "text"); isInt(x) {
				text = pstr(impIndex(texts, toInt(x)))
			}
			v := "?"
			if text != "" {
				h := sha1.Sum([]byte(impWords(py.Lower(text))))
				v = hex.EncodeToString(h[:])[:8]
			}
			add(impDecKey{b.Short(pr.Mod), pr.Name, impRanQuery}, v)
			continue
		}
		src := ""
		if s := get(e.D, "src"); truthy(s) {
			src = pstr(s)
		}
		v := pstr(get(e.D, "v"))
		if e.Maybe != 0 {
			v += "?"
		}
		add(impDecKey{b.Short(pr.Mod), pr.Name, impWords(src)}, v)
	}
	out := make(map[impDecKey][]string, len(acc))
	for k, vs := range acc {
		xs := make([]string, 0, len(vs))
		for v := range vs {
			xs = append(xs, v)
		}
		slices.Sort(xs)
		out[k] = xs
	}
	return out
}

// impStage – _stage(s): этап прогона «из кода» по операции места.
func impStage(s Spec) string {
	op := "write"
	if v := get(get(s, "code"), "op"); truthy(v) {
		op = pstr(v)
	}
	t, ok := impCodeOps[op]
	if !ok {
		t = "запись"
	}
	return "Из кода: " + t
}

// impRestage – _restage(f, a, b): факты прогона до правки под имя этапа после неё.
func impRestage(f *Facts, a, b string) *Facts {
	out := NewFacts()
	out.ext = f.ext
	for i := 0; i < f.Len(); i++ {
		k, v := f.At(i)
		nk := make([]any, len(k))
		for j, x := range k {
			s, ok := x.(string)
			switch {
			case ok && s == a:
				nk[j] = b
			case ok && strings.HasSuffix(s, " · "+a):
				nk[j] = s[:len(s)-len(a)] + b
			default:
				nk[j] = x
			}
		}
		out.Set(nk, v)
	}
	return out
}

func impDecKeys(m map[impDecKey][]string) []impDecKey {
	out := make([]impDecKey, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.SortFunc(out, impDecCmp)
	return out
}

func impDecCmp(a, b impDecKey) int {
	for i := range 3 {
		if c := strings.Compare(a[i], b[i]); c != 0 {
			return c
		}
	}
	return 0
}

// impMaybe – [v + "?" for v in xs if not v.endswith("?")].
func impMaybe(xs []string) []string {
	var out []string
	for _, v := range xs {
		if !strings.HasSuffix(v, "?") {
			out = append(out, v+"?")
		}
	}
	return out
}

func impCut80(s string) string {
	if py.Len(s) <= 80 {
		return s
	}
	return py.Slice(s, 0, 80) + "..."
}

func impKeyList(k impDecKey) []any { return []any{k[0], k[1], k[2]} }

// impPathChanges – path_changes: путь кода – процедура вне правки стала исполняться или перестала, условие с тем же
// текстом решается иначе, запрос с другим текстом, условие, которое правка переписала.
func impPathChanges(changes []any, da, db map[impDecKey][]string, own map[string]bool) []any {
	out := []any{}
	for _, x := range changes {
		a, b := mustGet(x, "a"), mustGet(x, "b")
		if !pyEq(mustGet(x, "kind"), "процедура") || !(pyEq(a, "нет") || pyEq(b, "нет")) {
			continue
		}
		key := list(mustGet(x, "key"))
		last := pstr(impIndex(key, len(key)-1))
		nm, _, _ := strings.Cut(last, " [")
		if own[py.Lower(nm)] {
			continue
		}
		out = append(out, with(x.(canon.Obj), "text",
			pstr(impIndex(key, len(key)-2))+"."+last+": "+pstr(a)+" → "+pstr(b)))
	}
	for _, k := range impDecKeys(da) {
		vb, ok := db[k]
		if !ok {
			continue
		}
		va := da[k]
		if k[2] == impRanQuery {
			if !slices.Equal(va, vb) && !slices.Contains(va, "?") && !slices.Contains(vb, "?") {
				out = append(out, canon.O("kind", "запрос", "key", impKeyList(k), "a", strings.Join(va, "/"),
					"b", strings.Join(vb, "/"),
					"text", k[0]+"."+k[1]+": текст запроса изменился – что он вернёт, решают данные базы"))
			}
			continue
		}
		if !slices.Equal(va, vb) && !slices.Equal(vb, impMaybe(va)) {
			out = append(out, canon.O("kind", "условие", "key", impKeyList(k), "a", strings.Join(va, "/"),
				"b", strings.Join(vb, "/"), "text", k[0]+"."+k[1]+" «"+impCut80(k[2])+"»: "+strings.Join(va, "/")+
					" → "+strings.Join(vb, "/")))
		}
	}
	for _, p := range impEditedConditions(da, db) {
		ka, kb := p[0], p[1]
		va, vb := da[ka], db[kb]
		if !slices.Equal(va, vb) && !slices.Equal(vb, impMaybe(va)) {
			out = append(out, canon.O("kind", "условие", "key", impKeyList(kb), "a", strings.Join(va, "/"),
				"b", strings.Join(vb, "/"), "text", kb[0]+"."+kb[1]+" «"+impCut80(ka[2])+"» → «"+impCut80(kb[2])+"»: "+
					strings.Join(va, "/")+" → "+strings.Join(vb, "/")))
		}
	}
	return out
}

// impEditedConditions – _edited_conditions: условие, которое правка переписала, – пара ключей до и после одной
// процедуры по сходству текста (не меньше половины).
func impEditedConditions(da, db map[impDecKey][]string) [][2]impDecKey {
	var onlyB []impDecKey
	for k := range db {
		if _, ok := da[k]; !ok {
			onlyB = append(onlyB, k)
		}
	}
	var pairs [][2]impDecKey
	used := map[impDecKey]bool{}
	for _, ka := range impDecKeys(da) {
		if _, ok := db[ka]; ok || ka[2] == impRanQuery {
			continue
		}
		best, found := 0.0, false
		var bk impDecKey
		for _, kb := range onlyB {
			if kb[0] != ka[0] || kb[1] != ka[1] || kb[2] == impRanQuery || used[kb] {
				continue
			}
			r := impRatio(ka[2], kb[2])
			if !found || r > best || r == best && impDecCmp(kb, bk) > 0 {
				best, bk, found = r, kb, true
			}
		}
		if found && best >= 0.5 {
			used[bk] = true
			pairs = append(pairs, [2]impDecKey{ka, bk})
		}
	}
	return pairs
}

// impRatio – difflib.SequenceMatcher(None, a, b).ratio() над символами: autojunk – в b от 200 символов популярные
// (больше 1% + 1 вхождений) не якоря совпадений; мусора нет.
func impRatio(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	if la+lb == 0 {
		return 1.0
	}
	b2j := map[rune][]int{}
	for j, r := range rb {
		b2j[r] = append(b2j[r], j)
	}
	if lb >= 200 {
		ntest := lb/100 + 1
		for r, js := range b2j {
			if len(js) > ntest {
				delete(b2j, r)
			}
		}
	}
	longest := func(alo, ahi, blo, bhi int) (int, int, int) {
		besti, bestj, bestsize := alo, blo, 0
		j2len := map[int]int{}
		for i := alo; i < ahi; i++ {
			newj2len := map[int]int{}
			for _, j := range b2j[ra[i]] {
				if j < blo {
					continue
				}
				if j >= bhi {
					break
				}
				k := j2len[j-1] + 1
				newj2len[j] = k
				if k > bestsize {
					besti, bestj, bestsize = i-k+1, j-k+1, k
				}
			}
			j2len = newj2len
		}
		for besti > alo && bestj > blo && ra[besti-1] == rb[bestj-1] {
			besti, bestj, bestsize = besti-1, bestj-1, bestsize+1
		}
		for besti+bestsize < ahi && bestj+bestsize < bhi && ra[besti+bestsize] == rb[bestj+bestsize] {
			bestsize++
		}
		return besti, bestj, bestsize
	}
	matches := 0
	queue := [][4]int{{0, la, 0, lb}}
	for len(queue) > 0 {
		q := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		i, j, k := longest(q[0], q[1], q[2], q[3])
		if k > 0 {
			matches += k
			if q[0] < i && q[2] < j {
				queue = append(queue, [4]int{q[0], i, q[2], j})
			}
			if i+k < q[1] && j+k < q[3] {
				queue = append(queue, [4]int{i + k, q[1], j + k, q[3]})
			}
		}
	}
	return 2.0 * float64(matches) / float64(la+lb)
}

// ---------- кто решил ----------

// impWhy – причина: текст, порядок (0 – решение условия, 1 – до условия не дошли, 2 – исполнено).
type impWhy struct {
	text  string
	order int
}

// impGot – ("место" | "данные", причина, порядок).
type impGot struct {
	by string
	impWhy
}

// impGate – условие пути: строка (0 – None) и ветка (-1 – None, 0 – Ложь, 1 – Истина).
type impGate struct {
	at     int
	branch int8
}

func impB(b bool) int8 {
	if b {
		return 1
	}
	return 0
}

// impShortL – _short(path, line): строка 0 и None – без строки.
func impShortL(path string, line int) string {
	if line > 0 {
		return ImpShort(path, line)
	}
	return ImpShort(path, nil)
}

var impBasisText = map[string]string{"поток": "через данные", "умолчание": "по умолчанию", "снимок": "снимок базы",
	"допущение": "допущение"}

// impCondText – _cond_text: решение условия строкой – где, итог, чем решено.
func impCondText(path string, line int, x *impCond) string {
	var vs []string
	for _, b := range []struct {
		bit int
		n   string
	}{{1, "Истина"}, {2, "Ложь"}, {4, "неизвестно"}} {
		if x.m&b.bit != 0 {
			vs = append(vs, b.n)
		}
	}
	var own, other []string
	for _, kv := range x.ins {
		n, in := kv.name, kv.in
		if impPlace[in.basis] {
			own = append(own, n+" = "+pstr(in.val))
		} else {
			s := n
			if t, ok := impBasisText[in.basis]; ok {
				s += " (" + t + ")"
			}
			other = append(other, s)
		}
	}
	s := impShortL(path, line) + " " + strings.Join(vs, "/")
	if len(own) > 0 {
		s += " при " + strings.Join(own, ", ")
	}
	if len(other) > 0 {
		s += "; не знает: " + strings.Join(other, ", ")
	}
	if len(own) == 0 && len(other) == 0 && x.m&4 == 0 {
		s += " по коду места"
	}
	return s
}

// impGateOf – _gate: первое условие пути, которое не пускает дальше; ok=false – пускают все.
func impGateOf(path string, gates []impGate, c impConds, whole bool) (impGot, bool) {
	for _, g := range gates {
		if g.at == 0 {
			continue // условие только на другой стороне правки
		}
		x := c.out[impCondKey{path, g.at}]
		if x == nil {
			if whole {
				return impGot{"место", impWhy{"до " + impShortL(path, g.at) + " не дошли – путь решил код места", 1}}, true
			}
			return impGot{"данные", impWhy{"до " + impShortL(path, g.at) +
				" не дошли – путь решили данные, которых прогон не знает", 1}}, true
		}
		sub := true
		for _, b := range x.basis {
			sub = sub && impPlace[b]
		}
		if x.m&4 != 0 || !sub {
			return impGot{"данные", impWhy{impCondText(path, g.at, x), 0}}, true
		}
		bit := 2
		if g.branch == 1 {
			bit = 1
		}
		if g.branch < 0 || x.m&bit == 0 {
			return impGot{"место", impWhy{impCondText(path, g.at, x), 0}}, true
		}
	}
	return impGot{}, false
}

// impSide – _side: одно изменение на одной стороне.
func impSide(path string, e WitnessEdit, line int, gates []impGate, c impConds, whole bool) impGot {
	if line == 0 && e.LineA == 0 && e.LineB == 0 {
		return impGot{"данные", impWhy{"процедура не разбирается – что изменилось, не видно", 2}}
	}
	if line == 0 {
		return impGot{"место", impWhy{"", 0}}
	}
	if e.Kind == "условие" || e.Kind == "выход" {
		gates = append(slices.Clip(gates), impGate{line, -1})
	}
	if got, ok := impGateOf(path, gates, c, whole); ok {
		return got
	}
	if e.Kind == "вызов" {
		return impGot{"место", impWhy{"", 0}}
	}
	return impGot{"данные", impWhy{"изменение " + impShortL(path, line) + " исполнено – что оно даст, прогон не знает", 2}}
}

// impVerdict – {"by", "why"} по причинам: данные, если есть открытые, иначе место; None – причин нет.
func impVerdict(open, fixed []impWhy) any {
	if len(open) == 0 && len(fixed) == 0 {
		return nil
	}
	by, got := "данные", open
	if len(open) == 0 {
		by, got = "место", fixed
	}
	got = slices.Clone(got)
	slices.SortStableFunc(got, func(a, b impWhy) int { return a.order - b.order })
	var texts []string
	for _, x := range got {
		if x.text != "" {
			texts = append(texts, x.text)
		}
	}
	why := []any{}
	for _, x := range head(uniq(texts), ImpWhy) {
		why = append(why, x)
	}
	return canon.O("by", by, "why", why)
}

// impDecided – _decided: кто решил изменения правки в исполненных процедурах hit.
func impDecided(gates map[Proc][]WitnessEdit, hit []Proc, ca, cb impConds) any {
	var open, fixed []impWhy
	for _, key := range hit {
		for _, e := range gates[key] {
			for _, side := range []struct {
				line int
				c    impConds
				a    bool
			}{{e.LineA, ca, true}, {e.LineB, cb, false}} {
				gs := make([]impGate, len(e.Gates))
				for i, g := range e.Gates {
					at := g.B
					if side.a {
						at = g.A
					}
					gs[i] = impGate{at, impB(g.Branch)}
				}
				got := impSide(key.Path, e, side.line, gs, side.c, side.c.whole[key])
				if got.by == "данные" {
					open = append(open, got.impWhy)
				} else {
					fixed = append(fixed, got.impWhy)
				}
			}
		}
	}
	return impVerdict(open, fixed)
}

// ---------- _same_path ----------

// impSamePath – _same_path: правка меняет только тела процедур – прогон после неё повторяет прогон до, пока не
// вызовет её процедуру. moved nil – неизвестны (None).
func impSamePath(before, after *source.Repo, edited *py.Dict[string, []string], moved []canon.Obj) (bool, error) {
	if moved == nil {
		return false, nil
	}
	soft := func(err error) bool {
		t := py.TypeOf(err)
		return t == "SourceError" || t == "UnicodeDecodeError"
	}
	type added struct{ path, name string }
	var news []added
	texts := py.NewDict[[2]string, string]()
	for _, d := range moved {
		op, np := gets(d, "old_path"), gets(d, "new_path")
		if op != "" && np != "" && op != np {
			return false, nil
		}
		path := np
		if path == "" {
			path = op
		}
		root, rel := Split(before, path)
		ba, oka, err := before.ReadBytes(rel, root)
		if err != nil {
			if soft(err) {
				return false, nil
			}
			return false, err
		}
		bb, okb, err := after.ReadBytes(rel, root)
		if err != nil {
			if soft(err) {
				return false, nil
			}
			return false, err
		}
		if oka == okb && string(ba) == string(bb) {
			continue
		}
		if !strings.HasSuffix(py.Lower(path), ".bsl") {
			return false, nil
		}
		ta, _, err := before.Read(rel, root)
		if err != nil {
			if soft(err) {
				return false, nil
			}
			return false, err
		}
		tb, _, err := after.Read(rel, root)
		if err != nil {
			if soft(err) {
				return false, nil
			}
			return false, err
		}
		ed := map[string]bool{}
		if ns, ok := edited.Get(path); ok {
			for _, n := range ns {
				ed[n] = true
			}
		}
		if !slices.Equal(impOutside(ta), impOutside(tb)) {
			return false, nil
		}
		for _, t := range []string{ta, tb} {
			for _, m := range impHook.FindIter(t) {
				if ed[py.Lower(m.Group(1))] {
					return false, nil
				}
			}
		}
		pa, pb := Procedures(ta), Procedures(tb)
		for _, n := range pb.Keys() {
			if !pa.Has(n) {
				news = append(news, added{path, n})
			}
		}
		for n := range ed {
			if t, ok := pb.Get(n); ok {
				texts.Set([2]string{path, n}, t)
			}
		}
	}
	for _, x := range news {
		call := pyre.Cached(`(?<!\w)`+pyre.Escape(x.name)+`\s*\(`, pyre.I)
		found := false
		for k, t := range texts.All() {
			if k != [2]string{x.path, x.name} && call.Search(t) != nil {
				found = true
				break
			}
		}
		if !found {
			return false, nil
		}
	}
	return true, nil
}

// impOutside – _outside: строки модуля вне процедур без пустых, комментариев, областей и директив компиляции.
func impOutside(text string) []string {
	var parts []string
	pos := 0
	for _, m := range ProcRe.FindIter(text) {
		if m.Start(0) < pos {
			continue
		}
		parts = append(parts, text[pos:m.Start(0)])
		if e := EndRe.SearchAt(text, m.End(0)); e != nil {
			pos = e.End(0)
		} else {
			pos = len(text)
		}
	}
	parts = append(parts, text[pos:])
	var out []string
	for _, x := range py.SplitLines(strings.Join(parts, "")) {
		x = py.Strip(x)
		if x != "" && !strings.HasPrefix(x, "//") && impRegion.Match(x) == nil && impDirective.FullMatch(x) == nil {
			out = append(out, x)
		}
	}
	return out
}

// ---------- контексты ----------

// impCtx – контекст: объект, код места (операция, Загрузка, свойства, методы до операции), записанный ли, данные,
// места; after – пара: контекст после правки.
type impCtx struct {
	typ      impT
	code     canon.Obj
	existing any
	data     any
	sites    []any
	after    *impCtx
}

func impCodeOf(s any) canon.Obj {
	c, _ := mustGet(s, "code").(canon.Obj)
	return c
}

// impLoads – _loads(s): Загрузка места – известна, неизвестна (оба варианта), None – Ложь.
func impLoads(s any) []bool {
	switch x := mustGet(impCodeOf(s), "load").(type) {
	case bool:
		return []bool{x}
	case nil:
		return []bool{false}
	}
	return []bool{true, false}
}

func impSortedStr(o any) []any {
	ob, _ := o.(canon.Obj)
	ks := make([]canon.KV, len(ob))
	copy(ks, ob)
	slices.SortStableFunc(ks, func(a, b canon.KV) int { return strings.Compare(a.K, b.K) })
	out := make([]any, len(ks))
	for i, kv := range ks {
		out[i] = []any{kv.K, pstr(kv.V)}
	}
	return out
}

// impKey – _key(s, load): ключ контекста и код места с Загрузкой.
func impKey(s any, load bool) (string, canon.Obj) {
	code := with(impCodeOf(s), "load", load)
	k := []any{list(mustGet(s, "type")), mustGet(code, "op"), load, impSortedStr(mustGet(code, "props")),
		list(mustGet(code, "calls")), mustGet(s, "existing"), impSortedStr(mustGet(s, "data")), get(code, "fill"),
		get(code, "rest"), get(code, "posted")}
	return string(canon.Encode(k)), code
}

// impVariants – _variants(s): режим записи – переменная – запись и проведение; пометка документа, о котором не
// известно, проведён ли, – с отменой проведения и без.
func impVariants(s canon.Obj) []canon.Obj {
	code := impCodeOf(s)
	var out []canon.Obj
	for _, op := range strings.Split(pstr(mustGet(code, "op")), "|") {
		x := with(s, "code", with(code, "op", op))
		xc := impCodeOf(x)
		if pyEq(get(xc, "posted"), "both") {
			for _, p := range []bool{false, true} {
				out = append(out, with(x, "code", with(xc, "posted", p)))
			}
			continue
		}
		out = append(out, x)
	}
	return out
}

func impNewCtx(s any, code canon.Obj) *impCtx {
	return &impCtx{typ: impTypeOfSite(s), code: code, existing: mustGet(s, "existing"), data: mustGet(s, "data")}
}

// impContextsOf – contexts(found): места → контексты, сверх impContexts на объект – числом.
func impContextsOf(found []any) ([]*impCtx, int) {
	out := py.NewDict[string, *impCtx]()
	type group struct{ before, after []canon.Obj }
	groups := py.NewDict[string, *group]()
	var all []canon.Obj
	for _, s := range found {
		all = append(all, impVariants(s.(canon.Obj))...)
	}
	for _, s := range all {
		if truthy(mustGet(s, "in_edit")) {
			gk := string(canon.Encode([]any{mustGet(s, "file"), py.Lower(pstr(mustGet(s, "proc"))), mustGet(s, "op"),
				mustGet(s, "n")}))
			g, ok := groups.Get(gk)
			if !ok {
				g = &group{}
				groups.Set(gk, g)
			}
			switch pstr(mustGet(s, "side")) {
			case "before":
				g.before = append(g.before, s)
			case "after":
				g.after = append(g.after, s)
			}
			continue
		}
		for _, load := range impLoads(s) {
			key, code := impKey(s, load)
			c, ok := out.Get(key)
			if !ok {
				c = impNewCtx(s, code)
				out.Set(key, c)
			}
			c.sites = append(c.sites, s)
		}
	}
	for _, g := range groups.Values() {
		var pairs [][2]canon.Obj
		if len(g.before) == 1 && len(g.after) == 1 {
			pairs = [][2]canon.Obj{{g.before[0], g.after[0]}}
		} else { // вариантов несколько: пара – вариант с тем же режимом
			mode := func(x canon.Obj) string {
				c := impCodeOf(x)
				return string(canon.Encode([]any{mustGet(c, "op"), get(c, "posted")}))
			}
			left := py.NewDict[string, canon.Obj]()
			for _, x := range g.after {
				left.Set(mode(x), x)
			}
			for _, x := range g.before {
				m := mode(x)
				y, _ := left.Get(m)
				left.Delete(m)
				pairs = append(pairs, [2]canon.Obj{x, y})
			}
			for _, x := range left.Values() {
				pairs = append(pairs, [2]canon.Obj{nil, x})
			}
		}
		for _, p := range pairs {
			impPairCtx(out, p[0], p[1])
		}
	}
	all2 := out.Values()
	slices.SortStableFunc(all2, func(a, b *impCtx) int {
		ka, kb := b2i(a.after == nil), b2i(b.after == nil)
		if ka != kb {
			return ka - kb
		}
		return len(b.sites) - len(a.sites)
	})
	per := map[impT]int{}
	var keep []*impCtx
	for _, c := range all2 {
		per[c.typ]++
		if per[c.typ] <= impContexts {
			keep = append(keep, c)
		}
	}
	if base.Ext && len(keep) > extContextsMax { // (base.Ext) предел на отчёт – ext_contexts.go
		keep = extContextsCut(all2)
	}
	return keep, len(all2) - len(keep)
}

// impPairCtx – _pair: место в изменённой процедуре до правки (a) и после (b) – в контексты.
func impPairCtx(out *py.Dict[string, *impCtx], a, b canon.Obj) {
	one := a
	if one == nil {
		one = b
	}
	var ka, kb string
	var ca, cb canon.Obj
	if a != nil {
		ka, ca = impKey(a, impLoads(a)[0])
	}
	if b != nil {
		kb, cb = impKey(b, impLoads(b)[0])
	}
	if a != nil && b != nil && ka == kb || !(a != nil && b != nil) {
		pair := ""
		switch {
		case a == nil:
			pair = "добавлено правкой"
		case b == nil:
			pair = "убрано правкой"
		}
		for _, load := range impLoads(one) {
			key, code := impKey(one, load)
			c, ok := out.Get(key)
			if !ok {
				c = impNewCtx(one, code)
				out.Set(key, c)
			}
			c.sites = append(c.sites, with(one, "pair", pair))
		}
		return
	}
	key := string(canon.Encode([]any{"пара", mustGet(a, "file"), mustGet(a, "proc"), mustGet(a, "op"), mustGet(a, "n"),
		ka, kb}))
	c := impNewCtx(a, ca)
	c.sites = []any{b}
	c.after = impNewCtx(b, cb)
	out.Set(key, c)
}

var impOpLabel = map[string]string{"write": "записать", "post": "провести", "unpost": "отменить проведение",
	"mark": "пометить на удаление", "check": "ПроверитьЗаполнение", "call": "вызов метода"}

func impKeysOf(v any) []string {
	o, _ := v.(canon.Obj)
	out := make([]string, len(o))
	for i, kv := range o {
		out[i] = kv.K
	}
	return out
}

func impStrs(v any) []string {
	var out []string
	for _, x := range list(v) {
		out = append(out, pstr(x))
	}
	return out
}

// impLabel – label(c): контекст коротко; у пары – «до правки ... → после правки ...».
func impLabel(c *impCtx) string {
	one := func(x *impCtx) string {
		code := x.code
		op := pstr(mustGet(code, "op"))
		name, ok := impOpLabel[op]
		if !ok {
			panic(&py.Exc{Type: "KeyError", Msg: py.ReprStr(op)})
		}
		parts := []string{name, "новый"}
		if truthy(x.existing) {
			parts[1] = "записанный"
		}
		if truthy(get(code, "posted")) {
			parts = append(parts, "проведённый")
		}
		if truthy(get(code, "fill")) {
			parts = append(parts, "Заполнить()")
		}
		if truthy(get(code, "rest")) {
			parts = append(parts, "прочие реквизиты неизвестны")
		}
		if truthy(mustGet(code, "load")) {
			parts = append(parts, "Загрузка")
		}
		if props := mustGet(code, "props"); truthy(props) {
			parts = append(parts, "свойства "+strings.Join(impKeysOf(props), ", "))
		}
		calls := mustGet(code, "calls")
		if truthy(calls) && op != "call" {
			parts = append(parts, "до операции "+strings.Join(impStrs(calls), ", "))
		}
		if op == "call" {
			parts = append(parts, "метод "+strings.Join(impStrs(calls), ", "))
		}
		if truthy(x.data) {
			parts = append(parts, "данные "+strings.Join(impKeysOf(x.data), ", "))
		}
		return strings.Join(parts, ", ")
	}
	h := impRu(c.typ[0]) + "." + c.typ[1] + ": "
	if c.after != nil {
		return h + "до правки " + one(c) + " → после правки " + one(c.after)
	}
	return h + one(c)
}

// impSpec – spec(c): сценарий прогона «из кода» контекста.
func impSpec(c *impCtx) Spec {
	return with(impBase(), "base", impRu(c.typ[0])+"."+c.typ[1], "existing", c.existing, "data", c.data,
		"code", c.code)
}

// impUniversal – universal: запись, которую делает любой код (без своего контекста).
func (ix *impIx) universal(types *py.Dict[impT, []string]) []any {
	var out []any
	for _, t := range types.Keys() {
		posting := false
		if t[0] == "Document" {
			if m := ix.meta(t[0], t[1]); m != nil {
				posting = m.Posting
			}
		}
		ops := []struct {
			op   string
			load bool
		}{{"write", false}, {"write", true}, {"mark", false}}
		if posting {
			ops = append(ops, struct {
				op   string
				load bool
			}{"post", false})
		}
		for _, x := range ops {
			code := canon.O("op", x.op, "load", x.load, "props", canon.Obj{}, "calls", []any{})
			if x.op == "mark" && posting {
				code = append(code, canon.KV{K: "posted", V: "both"})
			}
			out = append(out, canon.O("file", "", "line", 0, "proc", "", "side", "before", "in_edit", false,
				"var", "", "op", x.op, "text", "", "n", 0, "tx", false, "type", impTypeVal(t), "how", "любой код",
				"universal", true, "code", code, "data", canon.Obj{}, "existing", true, "fill", canon.Obj{}))
		}
	}
	return out
}

// ---------- входы контекстов ----------

// impInp – вход контекстов вне формы: (метка, {"data", "fo", "rights", "read"[, "assume"]}, объект «Документ.Имя»).
type impInp struct {
	label string
	in    canon.Obj
	obj   string
}

type impSaid struct{ attr, kind, tname, item string }

// impSaidOf – _said(line): сравнения реквизита со значением в строке кода.
func impSaidOf(line string) []impSaid {
	var raw [][4]string
	for _, m := range impSaidLeft.FindIter(line) {
		g := func(i int) string { s, _ := m.GroupOK(i); return s }
		if _, ok := m.GroupOK(2); ok {
			raw = append(raw, [4]string{g(1), g(2), g(3), g(4)})
		} else {
			raw = append(raw, [4]string{g(1), g(5), g(6), g(7)})
		}
	}
	for _, m := range impSaidRight.FindIter(line) {
		g := func(i int) string { s, _ := m.GroupOK(i); return s }
		if _, ok := m.GroupOK(1); ok {
			raw = append(raw, [4]string{g(7), g(1), g(2), g(3)})
		} else {
			raw = append(raw, [4]string{g(7), g(4), g(5), g(6)})
		}
	}
	var out []impSaid
	for _, x := range raw {
		k, ok := impSaidKind[py.Lower(x[1])]
		if !ok {
			continue
		}
		if v := py.Lower(x[3]); v == "пустаяссылка" || v == "emptyref" {
			continue
		}
		out = append(out, impSaid{x[0], k, x[2], x[3]})
	}
	return out
}

// editInputs – edit_inputs: значения, с которыми изменённые строки правки сравнивают реквизит затронутого объекта
// того же типа, – входы контекстов вне формы (до impEditInputs).
func (ix *impIx) editInputs(types *py.Dict[impT, []string]) []impInp {
	var out []impInp
	seen := map[[3]string]bool{}
	for _, path := range ix.edited.Keys() {
		a, b := py.SplitLines(ix.text(path, "before")), py.SplitLines(ix.text(path, "after"))
		var lines []string
		for _, op := range py.Opcodes(a, b) {
			if op.Tag != "equal" {
				lines = append(lines, a[op.I1:op.I2]...)
				lines = append(lines, b[op.J1:op.J2]...)
			}
		}
		for _, x := range lines {
			code, _, _ := strings.Cut(x, "//")
			for _, s := range impSaidOf(code) {
				for _, t := range types.Keys() {
					m := ix.meta(t[0], t[1])
					if m == nil || m.Attrs == nil {
						continue
					}
					proper, found := "", false
					var tts []string
					for n, a := range m.Attrs.All() {
						if py.Lower(n) == py.Lower(s.attr) {
							proper, tts, found = n, a.Types, true
							break
						}
					}
					if !found {
						continue
					}
					want := py.Lower("cfg:" + s.kind + "Ref." + s.tname)
					hit := false
					for _, tt := range tts {
						hit = hit || py.Lower(tt) == want
					}
					if !hit {
						continue
					}
					value := s.item
					if s.kind != "Enum" {
						pd, ok := predefData[s.kind]
						if !ok {
							panic(&py.Exc{Type: "KeyError", Msg: py.ReprStr(s.kind)})
						}
						value = pd + "." + s.tname + "." + s.item
					}
					key := [3]string{t[0] + "\x00" + t[1], py.Lower(proper), py.Lower(value)}
					if seen[key] {
						continue
					}
					seen[key] = true
					out = append(out, impInp{proper + " = " + s.item, canon.O("data", canon.O(proper, value),
						"fo", canon.Obj{}, "rights", canon.Obj{}, "read", canon.Obj{}), impRu(t[0]) + "." + t[1]})
				}
			}
		}
	}
	return head(out, impEditInputs)
}

// witnesses – witnesses: перебор изменённых условий и значений правки (witness.findings) по изменённым модулям, кроме
// модулей форм → (находки с "file", входы контекстов до impWitnessInps).
func (ix *impIx) witnesses(types *py.Dict[impT, []string]) ([]any, []impInp) {
	found := []any{}
	var inps []impInp
	for _, path := range ix.edited.Keys() {
		md := impModule(ix.before, path)
		if md.mk == "form" {
			continue
		}
		var wm *WitnessMeta
		if md.mk == "object" && types.Has(impT{md.kind, md.name}) {
			wm = WitnessMetaOf(ix.meta(md.kind, md.name))
		}
		obj := ""
		if ru, ok := impRU.Get(md.kind); ok {
			obj = ru + "." + md.name
		}
		fs := impMust(WitnessFindings(ix.text(path, "before"), ix.text(path, "after"), wm))
		for _, f := range fs {
			found = append(found, append(canon.O("file", path), f.Canon().(canon.Obj)...))
			type given struct {
				data canon.Obj
				a    *WitnessAssume
			}
			var gs []given
			for _, d := range f.Inputs {
				gs = append(gs, given{d, nil})
			}
			assumes := f.Assume
			if base.Ext {
				assumes = extOutAssume(&f) // (base.Ext) и с условиями ранних выходов пути – ext_witness_outexit.go
			}
			for i := range assumes {
				gs = append(gs, given{assumes[i].Data, &assumes[i]})
			}
			for _, g := range gs {
				if base.Ext && g.a != nil && !extWitnessBoth(ix.text(path, "before"), ix.text(path, "after"), f.Proc,
					g.a.Names) {
					continue
				}
				assume := []any{}
				if g.a != nil {
					t := md.kind
					if md.mk == "common" {
						t = ""
					}
					assume = []any{canon.O("module", []any{md.mk, t, md.name}, "values", g.a.Values)}
				}
				if len(inps) >= impWitnessInps {
					continue
				}
				dup := false
				for _, x := range inps {
					was := get(x.in, "assume")
					if was == nil {
						was = []any{}
					}
					if pyEq(g.data, mustGet(x.in, "data")) && pyEq(assume, was) {
						dup = true
						break
					}
				}
				if dup {
					continue
				}
				var parts []string
				for _, kv := range g.data {
					if rows, isList := kv.V.([]any); isList {
						var cs []string
						r0, _ := impIndex(rows, 0).(canon.Obj)
						for _, c := range r0 {
							cs = append(cs, kv.K+"."+c.K+" = "+pstr(c.V))
						}
						parts = append(parts, strings.Join(cs, ", "))
						continue
					}
					parts = append(parts, kv.K+" = "+pstr(kv.V))
				}
				if g.a != nil {
					for _, kv := range g.a.Values {
						n, ok := g.a.Names.Get(kv.K)
						if !ok {
							panic(&py.Exc{Type: "KeyError", Msg: py.ReprStr(kv.K)})
						}
						parts = append(parts, pstr(n)+" = "+WitnessAssumeText(kv.V))
					}
				}
				in := canon.O("data", g.data, "fo", canon.Obj{}, "rights", canon.Obj{}, "read", canon.Obj{}, "assume",
					assume)
				if base.Ext && g.a != nil && md.mk == "object" {
					if props := extPropsOf(g.a); len(props) > 0 { // (base.Ext) ДополнительныеСвойства – ext_witness_props.go
						in = append(in, canon.KV{K: "props", V: props})
					}
					if isNew, ok := extNewOf(g.a); ok { // (base.Ext) ЭтоНовый() – ext_witness_new.go
						in = append(in, canon.KV{K: "new", V: isNew})
					}
				}
				if base.Ext && md.mk == "object" && extFillProc(f.Proc) && len(g.data) > 0 {
					in = append(in, canon.KV{K: "prefill", V: true}) // (base.Ext) и до Заполнить(): ext_witness_prefill.go
				}
				inps = append(inps, impInp{strings.Join(parts, ", "), in, obj})
			}
		}
	}
	return found, inps
}

// impTakes – _takes(s, name, value): может ли у объекта места реквизит name быть value.
func impTakes(s any, name string, value any) bool {
	k, fill := py.Lower(name), get(s, "fill")
	own := map[string]any{}
	if d, ok := get(s, "data").(canon.Obj); ok {
		for _, kv := range d {
			own[py.Lower(kv.K)] = kv.V
		}
	}
	fo, _ := fill.(canon.Obj)
	v, inOwn := own[k]
	_, inFill := fo.Get(k)
	if inOwn || truthy(fill) && inFill {
		if !inOwn {
			v, _ = fo.Get(k)
		}
		return pyEq(v, "заполнено") || impSameVal(v, value)
	}
	return fill == nil || truthy(get(s, "existing"))
}

// impSameVal – _same(a, b): предопределённое и перечисление – по виду и имени.
func impSameVal(a, b any) bool {
	sa, okA := a.(string)
	sb, okB := b.(string)
	if okA && okB && strings.Count(sa, ".") == 2 && strings.Count(sb, ".") == 2 {
		return slices.Equal(strings.Split(py.Lower(sa), ".")[1:], strings.Split(py.Lower(sb), ".")[1:])
	}
	return pyEq(a, b)
}

// impWith – _with(s, inp, base): сценарий контекста при входах переворота.
func impWith(s Spec, inp canon.Obj, base string) Spec {
	out := slices.Clone(s)
	data := canon.Obj{}
	if r, ok := get(inp, "read").(canon.Obj); ok {
		for _, kv := range r {
			data = set(data, kv.K, kv.V)
		}
	}
	for _, kv := range mustGet(inp, "data").(canon.Obj) {
		data = set(data, kv.K, kv.V)
	}
	if len(data) > 0 && py.Lower(pstr(mustGet(s, "base"))) == py.Lower(base) {
		sd, _ := mustGet(s, "data").(canon.Obj)
		own := map[string]bool{}
		for _, kv := range sd {
			own[py.Lower(kv.K)] = true
		}
		nd := canon.Obj{}
		for _, kv := range data {
			if !own[py.Lower(kv.K)] {
				nd = set(nd, kv.K, kv.V)
			}
		}
		for _, kv := range sd {
			nd = set(nd, kv.K, kv.V)
		}
		out = set(out, "data", nd)
	}
	for _, k := range []string{"fo", "rights"} {
		if x, _ := mustGet(inp, k).(canon.Obj); len(x) > 0 {
			m, _ := get(s, k).(canon.Obj)
			m = slices.Clone(m)
			if m == nil {
				m = canon.Obj{}
			}
			for _, kv := range x {
				m = set(m, kv.K, kv.V)
			}
			out = set(out, k, m)
		}
	}
	if a := get(inp, "assume"); truthy(a) {
		out = set(out, "assume", a)
	}
	out = extInpProps(out, inp, base)   // (base.Ext) ДополнительныеСвойства – ext_witness_props.go
	out = extInpPrefill(out, inp, base) // (base.Ext) данные и до Заполнить() – ext_witness_prefill.go
	return extInpNew(out, inp, base)    // (base.Ext) ЭтоНовый() – ext_witness_new.go
}

// impFields – _fields: поля, которые изменились в прогоне: {тип: {имя}} в порядке появления типов.
type impFields struct {
	keys []impT
	m    map[impT]map[string]bool
}

func (f *impFields) add(t impT, name string) {
	if f.m[t] == nil {
		f.m[t] = map[string]bool{}
		f.keys = append(f.keys, t)
	}
	f.m[t][name] = true
}

func (f *impFields) of(t impT, changes []any) {
	for _, x := range changes {
		kind := mustGet(x, "kind")
		key := list(mustGet(x, "key"))
		if pyEq(kind, "движение") && truthy(impIndex(key, 2)) {
			ru, name, _ := strings.Cut(pstr(key[0]), ".")
			if en, ok := RegEn.Get(ru); ok {
				f.add(impT{en, name}, pstr(key[2]))
			}
			continue
		}
		switch {
		case pyEq(kind, "реквизит") && pyEq(impIndex(key, 1), "объект") && truthy(impIndex(key, 2)) &&
			!impSkipAttrs[py.Lower(pstr(key[2]))]:
			f.add(t, pstr(key[2]))
		case pyEq(kind, "строки") && truthy(impIndex(key, 1)):
			f.add(t, pstr(key[1]))
		}
	}
}

// ---------- прогоны ----------

type impMemoKey struct {
	repo  *source.Repo
	spec  string
	files string
}

type impMemoEntry struct {
	done chan struct{}
	out  *impRunOut
	err  error
}

// get – прогон из памяти или f(); сбой и ошибка не запоминаются (параллельные ждут первый).
func (m *ImpactMemo) get(k impMemoKey, f func() (*impRunOut, error)) (*impRunOut, error) {
	m.mu.Lock()
	if e, ok := m.runs[k]; ok {
		m.mu.Unlock()
		<-e.done
		return e.out, e.err
	}
	e := &impMemoEntry{done: make(chan struct{})}
	m.runs[k] = e
	m.mu.Unlock()
	func() {
		defer func() {
			if r := recover(); r != nil {
				e.err = fmt.Errorf("impact: паника прогона контекста: %v\n%s", r, debug.Stack())
			}
		}()
		e.out, e.err = f()
	}()
	if e.err != nil || e.out.err != nil {
		m.mu.Lock()
		delete(m.runs, k)
		m.mu.Unlock()
	}
	close(e.done)
	return e.out, e.err
}

// has – прогон есть в памяти (готов или идёт).
func (m *ImpactMemo) has(k impMemoKey) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.runs[k]
	return ok
}

// impIntern – строки итогов прогонов, которые лежат в памяти до отчёта: одна копия на значение. Пути, имена и
// тексты условий повторяются из прогона в прогон, а подстрока держит весь текст, из которого вырезана (XML объекта
// и формы каждый прогон читает заново). Наборы процедур – тоже: прогоны одного сценария в основном исполняют одно и то
// же (e3: 702 набора, 246 разных). Потокобезопасна.
type impIntern struct {
	mu   sync.Mutex
	m    map[string]string
	seed maphash.Seed
	sets map[uint64][]map[Proc]bool // сумма хешей элементов → наборы
}

func (in *impIntern) str(s string) string {
	in.mu.Lock()
	defer in.mu.Unlock()
	if t, ok := in.m[s]; ok {
		return t
	}
	if in.m == nil {
		in.m = map[string]string{}
	}
	t := strings.Clone(s)
	in.m[t] = t
	return t
}

// val – значение канонического вида с теми же строками через str: списки и словари – новые, прочее – как есть.
func (in *impIntern) val(v any) any {
	switch x := v.(type) {
	case string:
		return in.str(x)
	case []any:
		if x == nil {
			return v
		}
		out := make([]any, len(x))
		for i, y := range x {
			out[i] = in.val(y)
		}
		return out
	case canon.Obj:
		if x == nil {
			return v
		}
		out := make(canon.Obj, len(x))
		for i, kv := range x {
			out[i] = canon.KV{K: in.str(kv.K), V: in.val(kv.V)}
		}
		return out
	}
	return v
}

// procs – набор со строками через str; такой же набор уже есть – он (наборы итогов только читают).
func (in *impIntern) procs(m map[Proc]bool) map[Proc]bool {
	out := make(map[Proc]bool, len(m))
	for p, v := range m {
		out[Proc{in.str(p.Path), in.str(p.Name)}] = v
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.sets == nil {
		in.seed, in.sets = maphash.MakeSeed(), map[uint64][]map[Proc]bool{}
	}
	var h uint64 // сумма – от порядка обхода не зависит
	for p, v := range out {
		x := maphash.Comparable(in.seed, p)
		if v {
			x = ^x
		}
		x ^= x >> 31
		h += x * 0x9e3779b97f4a7c15
	}
	for _, x := range in.sets[h] {
		if maps.Equal(x, out) {
			return x
		}
	}
	in.sets[h] = append(in.sets[h], out)
	return out
}

// intern – итог прогона со строками через in (до того, как он ляжет в память).
func (o *impRunOut) intern(in *impIntern) {
	if o.facts != nil {
		o.facts.intern(in.str, in.val)
	}
	if s, ok := o.err.(string); ok {
		o.err = in.str(s)
	}
	dec := make(map[impDecKey][]string, len(o.dec))
	for k, vs := range o.dec {
		for i, v := range vs {
			vs[i] = in.str(v)
		}
		dec[impDecKey{in.str(k[0]), in.str(k[1]), in.str(k[2])}] = vs
	}
	o.dec = dec
	o.ran, o.called = in.procs(o.ran), in.procs(o.called)
	out := make(map[impCondKey]*impCond, len(o.conds.out))
	for k, c := range o.conds.out {
		for i, b := range c.basis {
			c.basis[i] = in.str(b)
		}
		for i, x := range c.ins {
			c.ins[i] = impInKV{in.str(x.name), impIn{in.val(x.in.val), in.str(x.in.basis)}}
		}
		c.basis, c.ins = slices.Clip(c.basis), slices.Clip(c.ins)
		out[impCondKey{in.str(k.path), k.line}] = c
	}
	o.conds = impConds{out, in.procs(o.conds.whole)}
}

// impRun – вызов run или over: исходники, правка, параметры, память прогонов.
type impRun struct {
	before, after *source.Repo
	edited        *py.Dict[string, []string]
	ix            *impIx
	run           func(*source.Repo, Spec) (*Run, error)
	memo          *ImpactMemo
	procs         int
	slots         chan struct{} // прогонов разом – не больше procs (волна и наперёд)
	ahead         *impAhead
	watch         map[Proc]bool
	files         []string
	filesKey      string
	own           map[string]bool
}

func newImpRun(before, after *source.Repo, edited *py.Dict[string, []string], o ImpactOpts) *impRun {
	r := &impRun{before: before, after: after, edited: edited, ix: newImpIx(before, after, edited, o.Search),
		run: o.Run, memo: o.Memo, procs: o.Procs, watch: map[Proc]bool{}, own: map[string]bool{}}
	r.ix.formWords = o.ExtFormWords
	if r.run == nil {
		r.run = Scenario
	}
	if r.memo == nil {
		r.memo = NewImpactMemo()
	}
	if r.procs <= 0 {
		r.procs = runtime.GOMAXPROCS(0)
	}
	r.slots = make(chan struct{}, r.procs)
	for p, ns := range edited.All() {
		if len(ns) > 0 { // files – модули процедур правки (watch)
			r.files = append(r.files, p)
		}
		for _, n := range ns {
			r.watch[Proc{p, n}] = true
			r.own[n] = true
		}
	}
	slices.Sort(r.files)
	r.filesKey = strings.Join(r.files, "\x00")
	return r
}

// impBatch – прогоны _pairs: до правки – по ключу сценария (sort_keys, как память Python), после – по сценарию с
// порядком ключей; идут горутинами, пока считается остальное. ready – номера specs, у которых готовы все прогоны (в
// порядке готовности; сбой волны – не все). keep – (base.Ext, помощник ExtShard) прогоняются только эти specs.
type impBatch struct {
	specs [][2]Spec
	keep  []bool
	keys  []string // SpecKey сценария до правки
	sure  []bool
	mu    sync.Mutex
	runsA map[string]*impRunOut
	runsB []*impRunOut
	left  []int // прогонов specs[i], которые ещё идут
	ready chan int
	done  chan struct{}
	err   error
}

// runs – прогоны specs[i] (готовые: из ready или после done).
func (b *impBatch) runs(i int) (a, o *impRunOut) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.runsA[b.keys[i]], b.runsB[i]
}

func (r *impRun) runA(spec Spec, key string) (*impRunOut, error) {
	return r.memo.get(impMemoKey{r.before, "a:" + key, r.filesKey}, func() (*impRunOut, error) {
		if o, err, ok := r.ahead.take(false, spec); ok {
			return o, err
		}
		return r.compute(false, spec)
	})
}

func (r *impRun) runB(spec Spec) (*impRunOut, error) {
	return r.memo.get(impMemoKey{r.after, "b:" + string(canon.Encode(spec)), r.filesKey}, func() (*impRunOut, error) {
		if o, err, ok := r.ahead.take(true, spec); ok {
			return o, err
		}
		return r.compute(true, spec)
	})
}

// compute – прогон сценария на исходниках до (b=false) или после правки, в слоте; паника – ошибкой.
func (r *impRun) compute(b bool, spec Spec) (out *impRunOut, err error) {
	repo := r.before
	if b {
		repo = r.after
	}
	r.slots <- struct{}{}
	defer func() { <-r.slots }()
	defer func() {
		if x := recover(); x != nil {
			out, err = nil, fmt.Errorf("impact: паника прогона контекста: %v\n%s", x, debug.Stack())
		}
	}()
	t := time.Now()
	out, err = impRunContext(r.run, repo, spec, r.files)
	if out != nil {
		out.intern(&r.memo.in)
		out.cost = time.Since(t).Seconds()
	}
	return out, err
}

func (o *impRunOut) calls(watch map[Proc]bool) bool {
	for p := range o.called {
		if watch[p] {
			return true
		}
	}
	return false
}

// start – прогоны specs (до и после правки) горутинами; same – правка только тел процедур (_same_path): прогон после
// – если сценарии различаются, прогон до упал или вызвал процедуру правки. cost – цена specs[i] (nil – по порядку):
// дорогие запускаются первыми. Прогоны наперёд не из этой волны – выбрасываются. keep – (base.Ext) только specs[i] с
// keep[i] (доля помощника ExtShard; сценарий до правки по ключу – тот же, что у всей волны); nil – все.
func (r *impRun) start(specs [][2]Spec, same bool, cost []float64, keep []bool) *impBatch {
	b := &impBatch{specs: specs, keep: keep, keys: make([]string, len(specs)), sure: make([]bool, len(specs)),
		runsA: map[string]*impRunOut{}, runsB: make([]*impRunOut, len(specs)), left: make([]int, len(specs)),
		ready: make(chan int, len(specs)), done: make(chan struct{})}
	type task struct {
		key  string
		spec Spec
		of   []int // specs, чей прогон до – этот
		rest []int
		b    int
	}
	var tasks []*task
	byKey := map[string]*task{}
	need := map[string]bool{}
	for i, sp := range specs {
		b.keys[i] = SpecKey(sp[0])
		b.sure[i] = !same || !pyEq(sp[0], sp[1])
		b.left[i] = 1
		t := byKey[b.keys[i]]
		if t == nil {
			t = &task{key: b.keys[i], b: -1}
			byKey[b.keys[i]] = t
			tasks = append(tasks, t)
		}
		t.spec = sp[0] // dict {k: sa}: сценарий – последний с этим ключом
		t.of = append(t.of, i)
		if !b.sure[i] {
			t.rest = append(t.rest, i)
		}
		need[impAheadKey(true, sp[1])] = true
	}
	for i := range specs {
		if b.sure[i] {
			b.left[i]++
			tasks = append(tasks, &task{b: i})
		}
	}
	if keep != nil { // (base.Ext) доля помощника: прогоны чужих specs не нужны
		in := func(is []int) []int { return slices.DeleteFunc(slices.Clone(is), func(i int) bool { return !keep[i] }) }
		tasks = slices.DeleteFunc(tasks, func(t *task) bool {
			if t.b >= 0 {
				return !keep[t.b]
			}
			t.of, t.rest = in(t.of), in(t.rest)
			return len(t.of) == 0
		})
	}
	var tcost []float64
	for _, t := range tasks {
		i := t.b
		if i < 0 {
			need[impAheadKey(false, t.spec)] = true
			i = t.of[0]
		}
		if cost != nil {
			tcost = append(tcost, cost[i])
		}
	}
	r.ahead.retain(need)
	// готов прогон: specs, у которых готово всё, – в ready
	got := func(of []int) {
		for _, i := range of {
			b.left[i]--
			if b.left[i] == 0 {
				b.ready <- i
			}
		}
	}
	go func() {
		defer close(b.done)
		if len(tasks) == 0 {
			return
		}
		type res struct{ err error }
		b.err = par.Map(par.Pool{Procs: r.procs, Cost: tcost}, len(tasks), func(n int) (res, int) {
			t := tasks[n]
			if t.b >= 0 {
				o, err := r.runB(specs[t.b][1])
				if err != nil {
					return res{err}, 0
				}
				b.mu.Lock()
				b.runsB[t.b] = o
				got([]int{t.b})
				b.mu.Unlock()
				return res{}, 0
			}
			a, err := r.runA(t.spec, t.key)
			if err != nil {
				return res{err}, 0
			}
			bs := map[int]*impRunOut{}
			if a.err != nil || a.calls(r.watch) {
				for _, i := range t.rest {
					o, err := r.runB(specs[i][1])
					if err != nil {
						return res{err}, 0
					}
					bs[i] = o
				}
			}
			b.mu.Lock()
			b.runsA[t.key] = a
			for i, o := range bs {
				b.runsB[i] = o
			}
			got(t.of)
			b.mu.Unlock()
			return res{}, 0
		}, func(n int, x res) error { return x.err })
	}()
	return b
}

// finish – _pairs после прогонов: {"error", "changes", "path", "cascade", "hit", "decided"} по порядку specs; gates,
// reach – nil у over из check (gates=None, reach=None).
func (r *impRun) finish(b *impBatch, gates map[Proc][]WitnessEdit, reach map[string]*impReachSide) ([]canon.Obj, error) {
	<-b.done
	if b.err != nil {
		return nil, b.err
	}
	out := make([]canon.Obj, len(b.specs))
	for i, sp := range b.specs {
		if b.keep != nil && !b.keep[i] {
			continue
		}
		a, o := b.runs(i)
		if o == nil { // не вызвал процедур правки (same): прогон после – тот же
			var decided any
			if a.err == nil {
				decided = impMissed(reach, r.watch, []impSideRun{{"a", a.ran, a.called, a.conds}})
			}
			out[i] = canon.O("error", []any{nil, nil}, "changes", []any{}, "path", []any{}, "cascade", []any{},
				"hit", []any{}, "decided", decided)
			continue
		}
		fa := a.facts
		if fa != nil {
			if sa, sb := impStage(sp[0]), impStage(sp[1]); sa != sb {
				fa = impRestage(fa, sa, sb)
			}
		}
		var d canon.Obj
		if fa != nil && o.facts != nil {
			d = DiffFacts(fa, o.facts)
		} else {
			d = canon.O("changes", []any{}, "cascade", []any{}, "noise", []any{})
		}
		changes := list(mustGet(d, "changes"))
		kept := []any{}
		for _, x := range changes {
			if !truthy(mustGet(x, "service")) {
				kept = append(kept, x)
			}
		}
		both := map[Proc]bool{}
		for p := range a.ran {
			if r.watch[p] {
				both[p] = true
			}
		}
		for p := range o.ran {
			if r.watch[p] {
				both[p] = true
			}
		}
		hit := SortedProcs(both)
		hits := []any{}
		for _, p := range hit {
			hits = append(hits, []any{p.Path, p.Name})
		}
		var decided any
		if a.err == nil && o.err == nil {
			if len(hit) > 0 {
				decided = impDecided(gates, hit, a.conds, o.conds)
			} else {
				decided = impMissed(reach, r.watch, []impSideRun{{"a", a.ran, a.called, a.conds},
					{"b", o.ran, o.called, o.conds}})
			}
		}
		out[i] = canon.O("error", []any{a.err, o.err}, "changes", kept,
			"path", impPathChanges(changes, a.dec, o.dec, r.own), "cascade", mustGet(d, "cascade"), "hit", hits,
			"decided", decided)
	}
	return out, nil
}

// cost – секунд прогонов specs[i] (после волны).
func (b *impBatch) cost(i int) float64 {
	a, o := b.runs(i)
	c := 0.0
	if a != nil {
		c += a.cost
	}
	if o != nil {
		c += o.cost
	}
	return c
}

// overAhead – прогоны входов правки наперёд (over с hit_only, помощник Go): контекст первой волны с готовыми
// прогонами, который дошёл до процедуры правки, – его сценарии при входах kvs объектов objs; цена – его прогоны.
// Исключение – мимо: его даст over в порядке Python.
func (r *impRun) overAhead(b *impBatch, ctxs []*impCtx, specs [][2]Spec, objs []string, kvs [][]canon.KV) {
	one := func(i int) {
		defer func() { _ = recover() }()
		a, o := b.runs(i)
		if a == nil || o == nil {
			return
		}
		hit := false
		for p := range a.ran {
			hit = hit || r.watch[p]
		}
		for p := range o.ran {
			hit = hit || r.watch[p]
		}
		if !hit {
			return
		}
		var sb any
		if ctxs[i].after != nil {
			sb = specs[i][1]
		}
		c := canon.O("spec", specs[i][0], "spec_after", sb, "sites", ctxs[i].sites, "hit", true)
		cost := a.cost + o.cost
		for n, obj := range objs {
			for _, j := range overJobs([]any{c}, kvs[n], obj, true) {
				r.ahead.pair(j.sa, j.sb, cost)
			}
		}
	}
	for {
		select {
		case i := <-b.ready:
			one(i)
			continue
		case <-b.done:
		}
		select {
		case i := <-b.ready:
			one(i)
		default:
			return
		}
	}
}

// ---------- over ----------

type impOverJob struct {
	name   string
	i      int
	sa, sb Spec
	places []any
}

// overJobs – over: контексты ctxs при входах переворотов inps; base – объект сценария «Документ.Имя».
func overJobs(ctxs []any, inps []canon.KV, base string, hitOnly bool) []impOverJob {
	var jobs []impOverJob
	for _, x := range inps {
		inp := x.V.(canon.Obj)
		data, _ := mustGet(inp, "data").(canon.Obj)
		for i, c := range ctxs {
			if hitOnly && !truthy(get(c, "hit")) {
				continue
			}
			places := list(mustGet(c, "sites"))
			spec := mustGet(c, "spec").(canon.Obj)
			if len(data) > 0 && py.Lower(pstr(mustGet(spec, "base"))) == py.Lower(base) {
				var keep []any
				for _, s := range places {
					all := true
					for _, kv := range data {
						if !impTakes(s, kv.K, kv.V) {
							all = false
							break
						}
					}
					if all {
						keep = append(keep, s)
					}
				}
				if len(keep) == 0 {
					continue
				}
				places = keep
			}
			after, _ := mustGet(c, "spec_after").(canon.Obj)
			if !truthy(mustGet(c, "spec_after")) {
				after = spec
			}
			sa, sb := impWith(spec, inp, base), impWith(after, inp, base)
			if keep := extNewPlaces(places, spec, sa); len(keep) < len(places) { // (base.Ext) ext_witness_new.go
				if places = keep; len(places) == 0 {
					continue
				}
			}
			if !pyEq(sa, spec) || !pyEq(sb, after) {
				jobs = append(jobs, impOverJob{x.K, i, sa, sb, places})
			}
		}
	}
	return jobs
}

func overOut(ctxs []any, jobs []impOverJob, got []canon.Obj) []any {
	out := make([]any, len(jobs))
	for n, j := range jobs {
		var sb any
		if truthy(mustGet(ctxs[j.i], "spec_after")) {
			sb = j.sb
		}
		// (base.Ext) вход перевёл сценарий в новый объект – метка новым: ext_witness_new.go
		label := extNewLabel(pstr(mustGet(ctxs[j.i], "label")), mustGet(ctxs[j.i], "spec").(canon.Obj), j.sa)
		out[n] = append(canon.O("label", label, "over", j.name, "of", j.i, "spec", j.sa,
			"spec_after", sb, "sites", j.places), got[n]...)
	}
	return out
}

func impOptsOf(opts []ImpactOpts) ImpactOpts {
	if len(opts) > 0 {
		return opts[0]
	}
	return ImpactOpts{}
}

// ImpactOver – over(before, after, edited, ctxs, inps, base, same=same): контексты вне формы ctxs (без "over") при
// входах переворотов inps (ImpInputs), до и после правки → [{"label", "over", "of", "spec", "spec_after", "sites",
// "error", "changes", "path", "cascade", "hit", "decided"}].
func ImpactOver(before, after *source.Repo, edited *py.Dict[string, []string], ctxs []any, inps []canon.KV,
	base string, same bool, opts ...ImpactOpts) (out []any, err error) {
	defer impCatch(&err)
	r := newImpRun(before, after, edited, impOptsOf(opts))
	jobs := overJobs(ctxs, inps, base, false)
	specs := make([][2]Spec, len(jobs))
	for i, j := range jobs {
		specs[i] = [2]Spec{j.sa, j.sb}
	}
	got, err := r.finish(r.start(specs, same, nil, nil), nil, nil)
	if err != nil {
		return nil, err
	}
	return overOut(ctxs, jobs, got), nil
}

// ImpactSamePath – _same_path(before, after, edited, moved): правка меняет только тела процедур – прогон после неё
// повторяет прогон до, пока не вызовет её процедуру.
func ImpactSamePath(before, after *source.Repo, edited *py.Dict[string, []string], moved []canon.Obj) (bool, error) {
	return impSamePath(before, after, edited, moved)
}

// ---------- run ----------

// ImpactRun – run(before, after, edited, form_ran, form_changes=(formBase, formChanges), moved): влияние правки вне
// формы → (текст, данные {"types", "contexts", "capped", "edit_inputs", "witness", "unreached", "unknown",
// "unsupported", "readers", "reactions", "roots"}). formBase "" – None; moved nil – файлы правки неизвестны (прогон
// после правки – у каждого контекста).
func ImpactRun(before, after *source.Repo, edited *py.Dict[string, []string], formRan map[Proc]bool, formBase string,
	formChanges []any, moved []canon.Obj, opts ...ImpactOpts) (text string, data canon.Obj, err error) {
	defer impCatch(&err)
	same, err := impSamePath(before, after, edited, moved)
	if err != nil {
		return "", nil, err
	}
	io := impOptsOf(opts)
	r := newImpRun(before, after, edited, io)
	ix := r.ix
	var sh *ExtShard // (base.Ext) раздача прогонов по экземплярам – ext_shard.go
	if base.Ext {
		sh = io.ExtShard
	}
	if sh == nil || sh.Of == 0 { // помощнику наперёд не нужно: прогоняет только свою долю
		r.ahead = newImpAhead(r, same, r.procs-1) // главная – места записи и путь к правке
	}
	defer r.ahead.close()
	if r.ahead != nil {
		ix.onSite, ix.shadow = r.ahead.site, r.ahead.shadow
	}
	tch := ix.touched()
	types := tch.types
	so := func() impSitesOut {
		if r.ahead != nil { // слот главной: места записи – последовательно, их ждёт всё остальное
			r.slots <- struct{}{}
			defer func() { <-r.slots }()
		}
		return ix.sites(types)
	}()
	ix.onSite, ix.shadow = nil, nil
	uni := ix.universal(types)
	for _, x := range uni {
		r.ahead.site(x)
	}
	found := append(slices.Clip(so.found), uni...)
	ctxs, capped := impContextsOf(found)
	if base.Ext && io.ExtSites != nil { // (base.Ext) число контекстов – вызывающему до прогонов
		if err := io.ExtSites(len(ctxs)); err != nil {
			return "", nil, err
		}
	}
	specs := make([][2]Spec, len(ctxs))
	for i, c := range ctxs {
		after := c
		if c.after != nil {
			after = c.after
		}
		specs[i] = [2]Spec{impSpec(c), impSpec(after)}
	}
	hit := map[Proc]bool{}
	for p := range formRan {
		if tch.watch[p] {
			hit[p] = true
		}
	}
	var key string
	if sh != nil {
		key = extShardKey(specs)
	}
	remote := sh.remote(len(ctxs))
	var batch *impBatch
	var wave1 chan extShardGot
	if remote { // (base.Ext) первая волна – у помощников, пока здесь считается путь к правке
		r.ahead.retain(nil)
		wave1 = make(chan extShardGot, 1)
		go func() { wave1 <- extShardWave(sh, key, 1, specs) }()
	} else if sh == nil || sh.Of == 0 {
		batch = r.start(specs, same, nil, nil) // прогоны – пока считается путь к правке по коду
	}
	gates := ix.edits()
	ctxTypes := map[impT]bool{}
	for _, c := range ctxs {
		ctxTypes[c.typ] = true
	}
	reach := ix.reach(ctxTypes, impOpSitesOf(found, so.unknown))
	if sh != nil && sh.Of > 0 {
		return "", nil, r.extShardPart(sh, key, specs, same, gates, reach)
	}
	// входы правки (edit_inputs, witnesses) – тоже пока идёт первая волна; исключение – после её итога, как у Python
	var inps []impInp
	var foundW []any
	var late any
	func() {
		defer func() { late = recover() }()
		inps = ix.editInputs(types)
		var wInps []impInp
		foundW, wInps = ix.witnesses(types)
		had := make([]any, len(inps))
		for i, x := range inps {
			had[i] = mustGet(x.in, "data")
		}
		for _, x := range wInps {
			in := truthy(get(x.in, "assume"))
			if !in {
				in = true
				for _, h := range had {
					if pyEq(h, mustGet(x.in, "data")) {
						in = false
						break
					}
				}
			}
			if in {
				inps = append(inps, x)
			}
		}
	}()
	// входы правки: прогоны всех объектов разом, разбор – по объектам в порядке Python
	var objs []string
	var kvs [][]canon.KV
	seenObj := map[string]bool{}
	for _, x := range inps {
		if !seenObj[x.obj] {
			seenObj[x.obj] = true
			objs = append(objs, x.obj)
		}
	}
	for _, obj := range objs {
		var kv []canon.KV
		for _, x := range inps {
			if x.obj == obj {
				kv = append(kv, canon.KV{K: x.label, V: x.in})
			}
		}
		kvs = append(kvs, kv)
	}
	if late == nil && len(objs) > 0 && batch != nil {
		r.overAhead(batch, ctxs, specs, objs, kvs)
	}
	var got []canon.Obj
	var costs []float64
	if remote {
		w := <-wave1
		got, costs = w.got, w.cost
		if got == nil { // помощники не ответили – волна здесь
			remote, batch = false, r.start(specs, same, nil, nil)
		}
	}
	if got == nil {
		if got, err = r.finish(batch, gates, reach); err != nil {
			return "", nil, err
		}
	}
	if late != nil {
		panic(late)
	}
	out := make([]any, 0, len(ctxs))
	for i, c := range ctxs {
		for _, h := range list(mustGet(got[i], "hit")) {
			x := list(h)
			hit[Proc{pstr(x[0]), pstr(x[1])}] = true
		}
		var sb any
		if c.after != nil {
			sb = specs[i][1]
		}
		out = append(out, append(canon.O("label", impLabel(c), "spec", specs[i][0], "spec_after", sb,
			"sites", c.sites), got[i]...))
	}
	own := out[:len(ctxs)]
	var jobs []impOverJob
	var spans [][2]int
	for n, obj := range objs {
		js := overJobs(own, kvs[n], obj, true)
		spans = append(spans, [2]int{len(jobs), len(jobs) + len(js)})
		jobs = append(jobs, js...)
	}
	ospecs := make([][2]Spec, len(jobs))
	ocost := make([]float64, len(jobs))
	for i, j := range jobs {
		ospecs[i] = [2]Spec{j.sa, j.sb}
		if costs != nil {
			ocost[i] = costs[j.i]
		} else {
			ocost[i] = batch.cost(j.i)
		}
	}
	var ogot []canon.Obj
	if remote && len(ospecs) > 0 {
		ogot = extShardWave(sh, key, 2, ospecs).got
	}
	if ogot == nil {
		if ogot, err = r.finish(r.start(ospecs, same, ocost, nil), gates, reach); err != nil {
			return "", nil, err
		}
	}
	for _, sp := range spans {
		more := overOut(own, jobs[sp[0]:sp[1]], ogot[sp[0]:sp[1]])
		for _, g := range more {
			for _, h := range list(mustGet(g, "hit")) {
				x := list(h)
				hit[Proc{pstr(x[0]), pstr(x[1])}] = true
			}
		}
		out = append(out, more...)
	}
	fields := &impFields{m: map[impT]map[string]bool{}}
	for i, o := range out {
		n := i
		if v, ok := o.(canon.Obj).Get("of"); ok {
			n = toInt(v)
		}
		fields.of(ctxs[n].typ, list(mustGet(o, "changes")))
	}
	if formBase != "" {
		ru, name, _ := strings.Cut(formBase, ".")
		if k, ok := impByRu.Get(py.Lower(ru)); ok && ObjNames.Has(k) {
			var cs []any
			for _, x := range formChanges {
				if !truthy(get(x, "service")) {
					cs = append(cs, x)
				}
			}
			fields.of(impT{k, name}, cs)
		}
	}
	var unreached []Proc
	for _, p := range SortedProcs(tch.watch) {
		if !hit[p] {
			unreached = append(unreached, p)
		}
	}
	var where [][2]string
	seenW := map[[2]string]bool{}
	for _, c := range out {
		for _, s := range list(mustGet(c, "sites")) {
			if f := mustGet(s, "file"); truthy(f) {
				k := [2]string{pstr(f), pstr(mustGet(s, "proc"))}
				if !seenW[k] {
					seenW[k] = true
					where = append(where, k)
				}
			}
		}
	}
	roots := ImpRoots{}
	rootsData := canon.Obj{}
	for _, x := range where {
		rs := ix.chain(x[0], x[1], impRoots)
		roots[x] = rs
	}
	up := map[Proc][]string{}
	for _, p := range unreached {
		up[p] = ix.chain(p.Path, p.Name, impRoots)
	}
	typesData := canon.Obj{}
	for t, why := range types.All() {
		ws := make([]any, len(why))
		for i, w := range why {
			ws[i] = w
		}
		typesData = append(typesData, canon.KV{K: impRu(t[0]) + "." + t[1], V: ws})
	}
	inData := make([]any, len(inps))
	for i, x := range inps {
		inData[i] = mustGet(x.in, "data")
	}
	unData := []any{}
	for _, p := range unreached {
		unData = append(unData, canon.O("proc", ImpShort(p.Path, nil)+"."+p.Name, "roots", impAnyStrs(up[p])))
	}
	readers := ix.readers(fields)
	reactions := []any{}
	if ix.refuses() {
		reactions = ix.reactions(out)
	}
	for _, x := range where {
		rootsData = append(rootsData, canon.KV{K: x[0] + "#" + x[1], V: impAnyStrs(roots[x])})
	}
	data = canon.O("types", typesData, "contexts", out, "capped", capped, "edit_inputs", inData, "witness", foundW,
		"unreached", unData, "unknown", impAnyList(so.unknown), "unsupported", impAnyList(so.unsupported),
		"readers", readers, "reactions", reactions, "roots", rootsData)
	if base.Ext {
		data = append(data, canon.KV{K: "dead", V: ix.extDead(unreached)}) // новые процедуры без вызова (ext_dead.go)
		data = append(data, canon.KV{K: "const", V: ix.extConst()})        // сравнения с постоянным результатом (ext_const.go)
	}
	return impMarkdown(data, roots), data, nil
}

func impAnyStrs(xs []string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

func impAnyList(xs []any) []any {
	if xs == nil {
		return []any{}
	}
	return xs
}
