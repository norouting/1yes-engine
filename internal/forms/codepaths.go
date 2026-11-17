// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/codepaths.py
//
// Код, которого сценарий не прошёл, рядом с тем, что исполнилось, – для выжимки агенту (look) и объяснения записи
// (explain): ветки решения, места своего кода, где читаются реквизит или опция, проверки кода при записи. Исполнилось
// ли – по журналу этапов; без исполнения – разбор процедуры (дерево в виде Python, ast.go).
package forms

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	cpWidth        = 220 // символов в строке обзора (длиннее – «...»)
	cpInside       = 2   // охватывающих условий у решения
	cpDynamicTexts = 5   // текстов сообщений журнала у проверки в вызове
	cpNotCalled    = "процедура в сценарии не вызывалась"
	cpOneline      = 300 // символов в ветке одной строкой
	cpBranches     = 4   // веток цепочки в выжимке (ближайшие к решению; Иначе – тоже ветка)
)

// ---------- код одной строкой ----------

// pk – e[0] (как у Python: у строки – первый символ).
func pk(e any) any { return tt(e, 0) }

// pkIn – e[0] in (...).
func pkIn(k any, xs ...string) bool {
	s, ok := k.(string)
	return ok && slices.Contains(xs, s)
}

// seqOf – for x in v: список, кортеж, строка (символы); None и число – TypeError.
func seqOf(v any) []any {
	switch v.(type) {
	case nil:
		py.Throw("TypeError", "'NoneType' object is not iterable")
	case L, []any, Tuple, string:
		return items(v)
	}
	py.Throw("TypeError", "'"+typeName(v)+"' object is not iterable")
	return nil
}

// par – _par: операнд «И» / «ИЛИ» / «Не» – в скобках, если без них смысл другой.
func par(e any, parent string) string {
	t := pcode(e)
	if truthy(e) {
		if k := pk(e); pkIn(k, "and", "or") && k != parent {
			return "(" + t + ")"
		}
	}
	return t
}

func pjoin(args any) string {
	xs := seqOf(args)
	out := make([]string, len(xs))
	for i, a := range xs {
		out[i] = pcode(a)
	}
	return strings.Join(out, ", ")
}

// pcode – выражение разбора → код одной строкой, как в модуле; НСтр("ru = '...'") – «русский текст».
func pcode(e any) string {
	if e == nil {
		return ""
	}
	k := pk(e)
	switch k {
	case "n":
		return pyStr(tt(e, 2))
	case "m":
		return pcode(tt(e, 1)) + "." + pyStr(tt(e, 3))
	case "i":
		return pcode(tt(e, 1)) + "[" + pcode(tt(e, 2)) + "]"
	case "f":
		if c := tt(e, 1); pk(c) == "n" && pkIn(tt(c, 1), "нстр", "nstr") {
			if t, ok := staticText(e); ok {
				return "«" + t + "»"
			}
		}
		return pcode(tt(e, 1)) + "(" + pjoin(tt(e, 2)) + ")"
	case "c":
		switch v := tt(e, 1).(type) {
		case bool:
			if v {
				return "Истина"
			}
			return "Ложь"
		case nil:
			return "Неопределено"
		case string:
			if py.Len(v) <= 80 {
				return "\"" + v + "\""
			}
			return "\"" + py.Slice(v, 0, 79) + "\u2026" + "\""
		default:
			return pyStr(v)
		}
	case "d":
		return "'" + pyStr(tt(e, 1)) + "'"
	case "op":
		return par(tt(e, 2), "op") + " " + pyStr(tt(e, 1)) + " " + par(tt(e, 3), "op")
	case "and", "or":
		w := "ИЛИ"
		if k == "and" {
			w = "И"
		}
		return par(tt(e, 1), k.(string)) + " " + w + " " + par(tt(e, 2), k.(string))
	case "not":
		inner := pcode(tt(e, 1))
		if x := tt(e, 1); truthy(x) && pkIn(pk(x), "and", "or", "op") {
			return "Не (" + inner + ")"
		}
		return "Не " + inner
	case "neg":
		return "-" + pcode(tt(e, 1))
	case "?":
		return "?(" + pcode(tt(e, 1)) + ", " + pcode(tt(e, 2)) + ", " + pcode(tt(e, 3)) + ")"
	case "new":
		s := "Новый " + pyStr(tt(e, 1))
		if truthy(tt(e, 2)) {
			s += "(" + pjoin(tt(e, 2)) + ")"
		}
		return s
	case "newd":
		return "Новый(\u2026)"
	case "null":
		return "NULL"
	}
	return "\u2026"
}

// cut – _cut: строка не длиннее cpWidth символов.
func cut(s string) string {
	if py.Len(s) <= cpWidth {
		return s
	}
	return py.Slice(s, 0, cpWidth-1) + "\u2026"
}

func ifHead(j int) string {
	if j == 0 {
		return "Если"
	}
	return "ИначеЕсли"
}

// nrow – строка с номером (ветка цепочки).
type nrow struct {
	n int
	t string
}

// nearest – _nearest: тексты по порядку – не больше most ближайших к номеру at и «... ещё N».
func nearest(rows []nrow, at, most int, what string) []string {
	out := []string{}
	if len(rows) <= most {
		for _, r := range rows {
			out = append(out, r.t)
		}
		return out
	}
	by := slices.Clone(rows)
	sort.SliceStable(by, func(a, b int) bool {
		da, db := abs(by[a].n-at), abs(by[b].n-at)
		if da != db {
			return da < db
		}
		return by[a].n < by[b].n
	})
	keep := map[int]bool{}
	for _, r := range by[:most] {
		keep[r.n] = true
	}
	for _, r := range rows {
		if keep[r.n] {
			out = append(out, r.t)
		}
	}
	return append(out, "\u2026 ещё "+what+": "+strconv.Itoa(len(rows)-most))
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// oneline – операторы блока одной строкой: «А = Б; Ф(...); Если У Тогда { ... } Иначе { ... }»; длиннее budget – «...».
func oneline(block any, budget int) string {
	var gofn func(blk any) string
	gofn = func(blk any) string {
		var out []string
		size := 0
		for _, s := range items(blk) {
			var x string
			add := true
			switch pk(s) {
			case "set":
				x = pcode(tt(s, 1)) + " = " + pcode(tt(s, 2))
			case "call":
				x = pcode(tt(s, 1))
			case "if":
				var parts []string
				for j, br := range items(tt(s, 1)) {
					parts = append(parts, ifHead(j)+" "+pcode(tt(br, 0))+" Тогда { "+gofn(tt(br, 1))+" }")
				}
				x = strings.Join(parts, " ")
				if tt(s, 2) != nil {
					x += " Иначе { " + gofn(tt(s, 2)) + " }"
				}
			case "each":
				x = "Для Каждого " + pyStr(tt(s, 1)) + " Из " + pcode(tt(s, 2)) + " Цикл { " + gofn(tt(s, 3)) + " }"
			case "for":
				x = "Для " + pyStr(tt(s, 1)) + " = " + pcode(tt(s, 2)) + " По " + pcode(tt(s, 3)) + " Цикл { " +
					gofn(tt(s, 4)) + " }"
			case "while":
				x = "Пока " + pcode(tt(s, 1)) + " Цикл { " + gofn(tt(s, 2)) + " }"
			case "ret":
				x = "Возврат"
				if tt(s, 1) != nil {
					x += " " + pcode(tt(s, 1))
				}
			case "raise":
				x = "ВызватьИсключение"
				if tt(s, 1) != nil {
					x += " " + pcode(tt(s, 1))
				}
			case "try":
				x = gofn(tt(s, 1))
			case "cont":
				x = "Продолжить"
			case "brk":
				x = "Прервать"
			default:
				add = false
			}
			if add {
				out = append(out, x)
				size += py.Len(x)
			}
			if size > budget*2 {
				break
			}
		}
		var keep []string
		for _, x := range out {
			if x != "" {
				keep = append(keep, x)
			}
		}
		return strings.Join(keep, "; ")
	}
	text := gofn(block)
	if text == "" {
		text = "(ничего)"
	}
	if py.Len(text) <= budget {
		return text
	}
	return py.Slice(text, 0, budget-1) + "\u2026"
}

// stmtLines – _lines: строки всех операторов блока со вложенными.
func stmtLines(block any, out map[int]bool) map[int]bool {
	if out == nil {
		out = map[int]bool{}
	}
	for _, s := range items(block) {
		if !truthy(s) {
			continue
		}
		out[jint(tt(s, -1))] = true
		switch pk(s) {
		case "if":
			for _, br := range items(tt(s, 1)) {
				out[jint(tt(br, 2))] = true
				stmtLines(tt(br, 1), out)
			}
			stmtLines(tt(s, 2), out)
		case "each", "for", "while":
			stmtLines(loopBody(s), out)
		case "try":
			stmtLines(tt(s, 1), out)
			stmtLines(tt(s, 2), out)
		}
	}
	return out
}

// hasLoop – any(x[0] == "loop" for x in path).
func hasLoop(path []any) bool {
	return slices.ContainsFunc(path, func(x any) bool { return pk(x) == "loop" })
}

// strSet – множество строк Python.
type strSet = map[string]bool

// collect – _collect: что читает выражение: keys – реквизиты объекта (кандидаты: в модуле объекта – имя не параметра и
// ЭтотОбъект.Имя, в модуле формы – Объект.Имя и Форма.Объект.Имя), fos – опции, names – имена.
func collect(e any, kind string, params, keys, fos, names strSet) {
	if l, ok := e.(L); ok {
		for _, x := range items(l) {
			collect(x, kind, params, keys, fos, names)
		}
		return
	}
	t, ok := e.(Tuple)
	if !ok || len(t) == 0 {
		return
	}
	switch pk(t) {
	case "n":
		n := ts(t, 1)
		names[n] = true
		if kind == "object" && !params[n] {
			keys[n] = true
		}
		return
	case "m":
		b := tt(t, 1)
		if kind == "object" && pk(b) == "n" && pkIn(tt(b, 1), "этотобъект", "thisobject") {
			keys[ts(t, 2)] = true
		} else if kind == "form" && ((pk(b) == "n" && pkIn(tt(b, 1), "объект", "object")) ||
			(pk(b) == "m" && pkIn(tt(b, 2), "объект", "object"))) {
			keys[ts(t, 2)] = true
		}
		collect(b, kind, params, keys, fos, names)
		return
	case "f":
		callee := tt(t, 1)
		if pk(callee) == "n" && pkIn(tt(callee, 1), "получитьфункциональнуюопцию", "getfunctionaloption") {
			if a0, ok := firstStrArg(t); ok {
				fos[py.Lower(a0)] = true
			}
		}
		if pk(callee) != "n" {
			collect(callee, kind, params, keys, fos, names)
		}
		collect(tt(t, 2), kind, params, keys, fos, names)
		return
	}
	for _, x := range t[1:] {
		if isTuple(x) || isL(x) {
			collect(x, kind, params, keys, fos, names)
		}
	}
}

// stmtExprs – выражения оператора, которые он читает: условия «Если», условие «Пока», правая часть присваивания,
// вызов и возврат.
func stmtExprs(s any) []any {
	switch pk(s) {
	case "if":
		var out []any
		for _, br := range items(tt(s, 1)) {
			out = append(out, tt(br, 0))
		}
		return out
	case "while":
		return []any{tt(s, 1)}
	case "set":
		return []any{tt(s, 2)}
	case "call", "ret":
		if tt(s, 1) != nil {
			return []any{tt(s, 1)}
		}
	}
	return nil
}

// directReads – _direct_reads: что читают операторы прямо в блоке (без вложенных ветвлений и тел циклов; Попытка –
// насквозь).
func directReads(block any, kind string, params strSet) strSet {
	keys := strSet{}
	for _, s := range items(block) {
		if !truthy(s) {
			continue
		}
		k := pk(s)
		var exprs []any
		switch k {
		case "each":
			exprs = []any{tt(s, 2)}
		case "for":
			exprs = []any{tt(s, 2), tt(s, 3)}
		default:
			exprs = stmtExprs(s)
		}
		if k == "try" {
			for x := range directReads(tt(s, 1), kind, params) {
				keys[x] = true
			}
			for x := range directReads(tt(s, 2), kind, params) {
				keys[x] = true
			}
		}
		for _, e := range exprs {
			collect(e, kind, params, keys, strSet{}, strSet{})
		}
	}
	return keys
}

// hasNode – _has: в выражении есть узел, для которого pred истинно.
func hasNode(e any, pred func(Tuple) bool) bool {
	if l, ok := e.(L); ok {
		return slices.ContainsFunc(items(l), func(x any) bool { return hasNode(x, pred) })
	}
	t, ok := e.(Tuple)
	if !ok || len(t) == 0 {
		return false
	}
	if pred(t) {
		return true
	}
	for _, x := range t[1:] {
		if (isTuple(x) || isL(x)) && hasNode(x, pred) {
			return true
		}
	}
	return false
}

var writeModeNames = []string{"режимзаписидокумента", "documentwritemode"}

// writeModes – _modes: значения режима записи документа, которые читают выражения, – отсортированные.
func writeModes(exprs []any) []string {
	out := strSet{}
	var gofn func(e any)
	gofn = func(e any) {
		if l, ok := e.(L); ok {
			for _, x := range items(l) {
				gofn(x)
			}
			return
		}
		t, ok := e.(Tuple)
		if !ok || len(t) == 0 {
			return
		}
		if t[0] == "m" {
			if b, isT := t[1].(Tuple); isT && len(b) > 0 && b[0] == "n" && pkIn(tt(b, 1), writeModeNames...) {
				if len(t) > 3 {
					if s, isS := t[3].(string); isS {
						out[s] = true
					} else {
						out[pyStr(t[2])] = true
					}
				} else {
					out[pyStr(t[2])] = true
				}
			}
		}
		for _, x := range t[1:] {
			if isTuple(x) || isL(x) {
				gofn(x)
			}
		}
	}
	for _, e := range exprs {
		gofn(e)
	}
	return sortedSet(out)
}

// strConsts – _strings: строковые константы выражения по порядку.
func strConsts(e any, out []string) []string {
	if l, ok := e.(L); ok {
		for _, x := range items(l) {
			out = strConsts(x, out)
		}
		return out
	}
	t, ok := e.(Tuple)
	if !ok || len(t) == 0 {
		return out
	}
	if t[0] == "c" {
		if s, isS := tt(t, 1).(string); isS {
			return append(out, s)
		}
	}
	for _, x := range t[1:] {
		if isTuple(x) || isL(x) {
			out = strConsts(x, out)
		}
	}
	return out
}

var reIdentPath = pyre.MustCompile(`[A-Za-zА-Яа-яЁё_][\wА-Яа-яЁё]*(?:\.[A-Za-zА-Яа-яЁё_][\wА-Яа-яЁё]*)*$`, 0)

// ---------- Paths ----------

// vset – множество значений решения (по repr).
type vset = map[string]bool

var (
	vTrue    = pyRepr("Истина")
	vFalse   = pyRepr("Ложь")
	vUnknown = pyRepr("неизвестно")
)

func only(vs vset, v string) bool { return len(vs) == 1 && vs[v] }

// cl – вызов и строка.
type cl struct{ call, line int }

// procKey – (модуль, вид, процедура в нижнем регистре, расширение).
type procKey [4]string

// idxEntry – оператор строки: оператор, путь, ветка (-1 – None).
type idxEntry struct {
	s    any
	path []any
	i    int
}

// codeRef – место своего кода, где читаются реквизит, опция или имя (refs_index).
type codeRef struct {
	mod, kind string
	proc      *fproc
	body      L
	s         any
	path      []any
	i         int // -1 – None
	e         any
	line      int
	keys      strSet
	fos       strSet
	names     strSet
	foVars    *py.Dict[string, strSet]
	params    strSet
}

// checkRaw – проверка своего кода при записи и (оператор, путь, вызовы обработчика).
type checkRaw struct {
	rec   D
	s     any
	path  []any
	calls []int
}

// Paths – код вокруг журнала: что исполнилось по строкам, ветки, места чтения данных, проверки при записи.
type Paths struct {
	jr         *Journal
	cd         *Code
	meta       *meta.Meta
	form       *base.FormModel
	foSyn      D
	enumValues EnumValuesFn
	dec        map[cl]vset
	hit        map[int]map[int]bool
	free       map[cl]vset
	calls      map[procKey][]int
	idx        map[procKey]map[int]idxEntry
	lines      map[L]map[int]bool
	says       map[L]*Say
	refs       []*codeRef
	refsDone   bool
	atLinks    *py.Dict[string, strSet]
	checks     []checkRaw
	checksDone bool
}

// NewPaths – Paths(jr, cd, meta, form, fo_syn, enum_values).
func NewPaths(jr *Journal, cd *Code, m *meta.Meta, form *base.FormModel, foSyn D, enumValues EnumValuesFn) *Paths {
	p := &Paths{jr: jr, cd: cd, meta: m, form: form, foSyn: foSyn, enumValues: enumValues, dec: map[cl]vset{},
		hit: map[int]map[int]bool{}, free: map[cl]vset{}, calls: map[procKey][]int{},
		idx: map[procKey]map[int]idxEntry{}, lines: map[L]map[int]bool{}, says: map[L]*Say{}}
	addHit := func(c, ln int) {
		if p.hit[c] == nil {
			p.hit[c] = map[int]bool{}
		}
		p.hit[c][ln] = true
	}
	for _, e := range jr.Events {
		c := evCall(e)
		if c < 0 || jr.Rolled[c] {
			continue
		}
		addHit(c, evLine(e))
		if evKind(e) == "decision" {
			k := cl{c, evLine(e)}
			if p.dec[k] == nil {
				p.dec[k] = vset{}
			}
			p.dec[k][pyRepr(idx(evData(e), "v"))] = true
		}
	}
	for i, par := range jr.Parent {
		if par >= 0 && !jr.Rolled[i] {
			addHit(par, jr.Line[i])
		}
	}
	for _, x := range items(get(jr.J, "cond_lines")) {
		xs := items(x)
		if len(xs) != 3 {
			py.Throw("ValueError", "not enough values to unpack (expected 3)")
		}
		c, ln, m := jint(xs[0]), jint(xs[1]), jint(xs[2])
		if jr.Rolled[c] {
			continue
		}
		addHit(c, ln)
		vs := vset{}
		if m&1 != 0 {
			vs[vTrue] = true
		}
		if m&2 != 0 {
			vs[vFalse] = true
		}
		if m&4 != 0 {
			vs[vUnknown] = true
		}
		p.free[cl{c, ln}] = vs
	}
	for i := range jr.Proc {
		if jr.Rolled[i] || jr.Status[i] != 0 {
			continue
		}
		mi := jr.module(i)
		k := procKey{mi.mod, mi.kind, py.Lower(mi.name), mi.ext}
		p.calls[k] = append(p.calls[k], i)
	}
	return p
}

// --- разбор и индексы ---

// body – (процедура разбора, тело) процедуры модуля; нет – (nil, nil); тело не разобрано – (процедура, nil).
func (p *Paths) body(mod, kind, name, ext string) (*fproc, L) {
	pr := p.cd.moduleAST(mod, kind, ext).m.proc(py.Lower(name))
	if pr == nil {
		return nil, nil
	}
	_, b, ok := pr.ast()
	if !ok {
		return pr, nil
	}
	return pr, b
}

// index – строка → (оператор, путь, ветка): у «Если» – строка каждой ветки, у остальных – строка оператора.
func (p *Paths) index(key procKey, body L) map[int]idxEntry {
	got, ok := p.idx[key]
	if !ok {
		got = map[int]idxEntry{}
		walkStmts(body, nil, func(s any, path []any) {
			if pk(s) == "if" {
				for i, br := range items(tt(s, 1)) {
					ln := jint(tt(br, 2))
					if _, has := got[ln]; !has {
						got[ln] = idxEntry{s, path, i}
					}
				}
				return
			}
			ln := jint(tt(s, -1))
			if _, has := got[ln]; !has {
				got[ln] = idxEntry{s, path, -1}
			}
		})
		p.idx[key] = got
	}
	return got
}

// at – оператор строки line в процедуре вызова; ok=false – None.
func (p *Paths) at(call, line int) (idxEntry, bool) {
	mi := p.jr.module(call)
	_, body := p.body(mi.mod, mi.kind, mi.name, mi.ext)
	if !truthy(body) {
		return idxEntry{}, false
	}
	e, ok := p.index(procKey{mi.mod, mi.kind, py.Lower(mi.name), mi.ext}, body)[line]
	return e, ok
}

func (p *Paths) blockLines(block any) map[int]bool {
	l, _ := block.(L)
	got, ok := p.lines[l]
	if !ok {
		got = stmtLines(block, nil)
		p.lines[l] = got
	}
	return got
}

// say – словами аналитика (Say): call >= 0 – вид и тело процедуры вызова.
func (p *Paths) say(call int, kind string, body L) *Say {
	if call >= 0 {
		kind = p.jr.module(call).kind
		_, body = p.cd.procAST(call)
	}
	return NewSay(kind, p.meta, p.form, p.foSyn, p.enumValues, p.jr.FoValues, assignedNames(body))
}

// words – условие словами, если оно называет данные; иначе ok=false.
func (p *Paths) words(say *Say, cond any) (string, bool) {
	var t string
	var data bool
	if exc := catchPy(func() { t, data = say.said(func() string { return say.cond(cond, false) }) },
		"KeyError", "IndexError", "TypeError"); exc != nil {
		return "", false
	}
	return t, data
}

// --- исполнилось ли ---

// ran – в блоке что-то случилось в этом вызове (событие, решение, вызов).
func (p *Paths) ran(call int, block any) bool {
	h := p.hit[call]
	for ln := range p.blockLines(block) {
		if h[ln] {
			return true
		}
	}
	return false
}

// флаги веток: true, false, "some", "maybe", nil
const (
	tSome  = "some"
	tMaybe = "maybe"
)

// taken – ветки «Если» в вызове: [true | false | "some" | "maybe" | nil] по веткам и Иначе (если есть).
func (p *Paths) taken(call int, s any) []any {
	var flags []any
	done, unsure := false, false
	for _, br := range items(tt(s, 1)) {
		if done {
			flags = append(flags, false)
			continue
		}
		k := cl{call, jint(tt(br, 2))}
		vs := p.dec[k]
		if len(vs) == 0 {
			vs = p.free[k]
		}
		var t any
		switch {
		case only(vs, vTrue):
			t = true
		case only(vs, vFalse):
			t = false
		case len(vs) > 0 && !vs[vUnknown]:
			t = tSome
		case len(vs) > 0:
			t = tMaybe
		case p.ran(call, tt(br, 1)):
			t = true
		}
		flags = append(flags, t)
		done = done || t == true
		unsure = unsure || t == nil || t == tMaybe || t == tSome
	}
	if tt(s, 2) != nil {
		switch {
		case done:
			flags = append(flags, false)
		case p.ran(call, tt(s, 2)):
			if unsure {
				flags = append(flags, tSome)
			} else {
				flags = append(flags, true)
			}
		default:
			if unsure {
				flags = append(flags, nil)
			} else {
				flags = append(flags, true)
			}
		}
	}
	return flags
}

// takenAt – ветки «Если» в одном исполнении решения: ветка i с итогом v.
func (p *Paths) takenAt(call int, s any, i int, v any) []any {
	var t any = tMaybe
	if vs, ok := v.(string); ok {
		switch vs {
		case "Истина":
			t = true
		case "Ложь":
			t = false
		}
	}
	flags := make([]any, 0, i+1)
	for range i {
		flags = append(flags, false)
	}
	flags = append(flags, t)
	tail := len(items(tt(s, 1))) - i - 1
	if tt(s, 2) != nil {
		tail++
	}
	switch t {
	case true:
		for range max(tail, 0) {
			flags = append(flags, false)
		}
		return flags
	case tMaybe:
		for range max(tail, 0) {
			flags = append(flags, tMaybe)
		}
		return flags
	}
	all := p.taken(call, s)
	if i+1 < len(all) {
		flags = append(flags, all[i+1:]...)
	}
	return flags
}

// whyNot – почему не дошло: вид («ложно», «иначе», «цикл»), узел, строка.
type whyNot struct {
	kind string
	line any
}

// reached – дошло ли исполнение вызова до оператора с путём path: (true | false | "maybe" | nil, почему нет).
func (p *Paths) reached(call int, path []any) (any, *whyNot) {
	var res any = true
	for _, step := range path {
		if pk(step) == "if" {
			s, i := tt(step, 1), jint(tt(step, 2))
			brs := items(tt(s, 1))
			j := i
			if i < 0 {
				j = len(brs)
			}
			t := at(lOf(p.taken(call, s)), j)
			if t == false {
				if i >= 0 {
					return false, &whyNot{"ложно", tt(brs[i], 2)}
				}
				return false, &whyNot{"иначе", tt(at(tt(s, 1), -1), 2)}
			}
			if t == nil {
				res = nil
			} else if t == tMaybe && res == true {
				res = tMaybe
			}
		} else if !p.ran(call, loopBody(tt(step, 1))) {
			return false, &whyNot{"цикл", tt(tt(step, 1), -1)}
		}
	}
	return res, nil
}

// flagText – flag: отметка ветки словами.
func flagText(t any) string {
	switch t {
	case true:
		return "да"
	case false:
		return "нет"
	case tSome:
		return "в части проходов цикла"
	case tMaybe:
		return "при некоторых данных"
	case nil:
		return "неизвестно"
	}
	py.Throw("KeyError", pyRepr(t))
	return ""
}

// --- ветки решения ---

// branches – ветки цепочки строками «заголовок [исполнилась ли]: операторы одной строкой»; ветка own (-1 – нет) –
// «Тогда». call < 0 – без вызова; flags nil – по вызову (или без отметки).
func (p *Paths) branches(call int, s any, own int, flags []any, budget, most int) []string {
	if flags == nil && call >= 0 {
		flags = p.taken(call, s)
	}
	var rows []nrow
	brs := items(tt(s, 1))
	for j, br := range brs {
		head := ifHead(j) + " " + pcode(tt(br, 0)) + " Тогда"
		if j == own {
			head = "Тогда"
		}
		ran := ""
		if flags != nil {
			ran = " [" + flagText(at(lOf(flags), j)) + "]"
		}
		rows = append(rows, nrow{j, head + ran + ": " + oneline(tt(br, 1), budget)})
	}
	if tt(s, 2) != nil {
		ran := ""
		if flags != nil {
			ran = " [" + flagText(at(lOf(flags), -1)) + "]"
		}
		rows = append(rows, nrow{len(brs), "Иначе" + ran + ": " + oneline(tt(s, 2), budget)})
	}
	return nearest(rows, max(own, 0), most, "веток")
}

// inside – охватывающие «Если» (ближайшие levels) строками; params != nil – только условия, которые читают эти
// параметры процедуры.
func (p *Paths) inside(call int, path []any, budget, levels int, params strSet) []string {
	out := []string{}
	var ifs []any
	for _, x := range path {
		if pk(x) == "if" {
			ifs = append(ifs, x)
		}
	}
	if params != nil {
		var keep []any
		for _, x := range ifs {
			i := jint(tt(x, 2))
			if i < 0 {
				i = 0
			}
			c := tt(at(tt(tt(x, 1), 1), i), 0)
			if hasNode(c, func(e Tuple) bool { return e[0] == "n" && params[ts(e, 1)] }) {
				keep = append(keep, x)
			}
		}
		ifs = keep
	}
	if len(ifs) > levels {
		ifs = ifs[len(ifs)-levels:]
	}
	for k := len(ifs) - 1; k >= 0; k-- {
		step := ifs[k]
		s, i := tt(step, 1), jint(tt(step, 2))
		brs := items(tt(s, 1))
		var flags []any
		if call >= 0 {
			flags = p.taken(call, s)
		}
		var head string
		if i >= 0 {
			head = ifHead(i) + " " + pcode(tt(brs[i], 0)) + " Тогда"
		} else {
			head = "Иначе (к «Если " + pcode(tt(at(tt(s, 1), 0), 0)) + "»)"
		}
		ran := ""
		if flags != nil {
			j := i
			if i < 0 {
				j = -1
			}
			ran = " [" + flagText(at(lOf(flags), j)) + "]"
		}
		var rows []nrow
		for j, br := range brs {
			if j != i {
				rows = append(rows, nrow{j, ifHead(j) + " " + pcode(tt(br, 0)) + " Тогда: " + oneline(tt(br, 1), budget)})
			}
		}
		if tt(s, 2) != nil && i >= 0 {
			rows = append(rows, nrow{len(brs), "Иначе: " + oneline(tt(s, 2), budget)})
		}
		atN := i
		if i < 0 {
			atN = len(brs)
		}
		other := nearest(rows, atN, cpBranches-1, "веток")
		line := "внутри «" + cut(head) + "»" + ran
		if len(other) > 0 {
			line += "; рядом – " + strings.Join(other, " | ")
		}
		out = append(out, line)
	}
	return out
}

// Decision – decision: решение журнала (вызов, строка, итог; v nil – None) → {"if", "say", "branches", "inside"};
// не нашлось в разборе – {}.
func (p *Paths) Decision(call, line int, v any) D {
	found, ok := p.at(call, line)
	if !ok {
		return newD()
	}
	s, path, i := found.s, found.path, found.i
	say := p.say(call, "", nil)
	out := newD()
	switch pk(s) {
	case "if":
		c := tt(at(tt(s, 1), i), 0)
		out.Set("if", ifHead(i)+" "+pcode(c)+" Тогда")
		if w, ok := p.words(say, c); ok && w != "" {
			out.Set("say", w)
		}
		var flags []any
		if truthy(v) {
			flags = p.takenAt(call, s, i, v)
		}
		out.Set("branches", strs(p.branches(call, s, i, flags, cpOneline, cpBranches)))
	case "while":
		out.Set("if", "Пока "+pcode(tt(s, 1))+" Цикл")
		if w, ok := p.words(say, tt(s, 1)); ok && w != "" {
			out.Set("say", w)
		}
	default:
		t := pcode(tt(s, 1))
		if pk(s) == "set" {
			t += " = " + pcode(tt(s, 2))
		}
		out.Set("if", cut(t))
	}
	own := p.cd.isOwn(call)
	if own || !hasLoop(path) {
		var params strSet
		levels := cpInside
		if !own {
			levels = 1
			raw := strSet{}
			for _, x := range p.cd.procParams(call) {
				raw[strOf(x[0])] = true
			}
			params = strSet{}
			for x := range raw {
				params[py.Lower(x)] = true
			}
		}
		if ins := p.inside(call, path, 160, levels, params); len(ins) > 0 {
			out.Set("inside", strs(ins))
		}
	}
	return out
}

// Modes – modes: режимы записи документа, от которых зависит решение строки line, – значения как в коде.
func (p *Paths) Modes(call, line int) []string {
	found, ok := p.at(call, line)
	if !ok {
		return []string{}
	}
	s, path := found.s, found.path
	var exprs []any
	switch pk(s) {
	case "if":
		exprs = stmtExprs(s)
	case "while":
		exprs = []any{tt(s, 1)}
	}
	for _, x := range path {
		if pk(x) == "if" {
			exprs = append(exprs, stmtExprs(tt(x, 1))...)
		}
	}
	return writeModes(exprs)
}

// CondText – cond_text: условие решения строки line целиком; ok=false – не нашлось.
func (p *Paths) CondText(call, line int) (string, bool) {
	found, ok := p.at(call, line)
	if !ok {
		return "", false
	}
	switch pk(found.s) {
	case "if":
		return ifHead(found.i) + " " + pcode(tt(at(tt(found.s, 1), found.i), 0)) + " Тогда", true
	case "while":
		return "Пока " + pcode(tt(found.s, 1)) + " Цикл", true
	}
	return "", false
}

// Side – side: строка inner – в ветке условия строки line (true) или в ветке после неё (false); иначе nil.
func (p *Paths) Side(call, line, inner int) any {
	found, ok := p.at(call, line)
	if !ok || pk(found.s) != "if" {
		return nil
	}
	s, i := found.s, found.i
	brs := items(tt(s, 1))
	if p.blockLines(tt(brs[i], 1))[inner] {
		return true
	}
	for _, br := range brs[i+1:] {
		if inner == jint(tt(br, 2)) || p.blockLines(tt(br, 1))[inner] {
			return false
		}
	}
	if tt(s, 2) != nil && p.blockLines(tt(s, 2))[inner] {
		return false
	}
	return nil
}

// CondNeg – cond_neg: условие строки line отрицанием, кодом; ok=false – None.
func (p *Paths) CondNeg(call, line int) (string, bool) {
	found, ok := p.at(call, line)
	if !ok || pk(found.s) != "if" {
		return "", false
	}
	c := tt(at(tt(found.s, 1), found.i), 0)
	k := pk(c)
	if k == "not" {
		return pcode(tt(c, 1)), true
	}
	if pkIn(k, "n", "m", "f", "i") {
		return "не " + pcode(c), true
	}
	return "не (" + pcode(c) + ")", true
}

// SkippedLoop – цикл, до которого исполнение дошло, а тело не исполнялось: строка, заголовок, тело одной строкой.
type SkippedLoop struct {
	Line       int
	Head, Body string
}

// SkippedLoops – skipped_loops: циклы процедуры вызова, до которых исполнение дошло, а тело не исполнялось.
func (p *Paths) SkippedLoops(call int) []SkippedLoop {
	mi := p.jr.module(call)
	_, body := p.body(mi.mod, mi.kind, mi.name, mi.ext)
	text := strings.Split(p.cd.moduleAST(mi.mod, mi.kind, mi.ext).text, "\n")
	var out []SkippedLoop
	walkStmts(body, nil, func(s any, path []any) {
		if !pkIn(pk(s), "each", "for", "while") || hasLoop(path) {
			return
		}
		if p.ran(call, loopBody(s)) {
			return
		}
		if r, _ := p.reached(call, path); r != true {
			return
		}
		ln := jint(tt(s, -1))
		src := ""
		if 0 < ln && ln <= len(text) {
			src = py.Strip(text[ln-1])
		}
		head := src
		if !hasSuffixAny(py.Lower(src), "цикл", "do") {
			switch pk(s) {
			case "each":
				head = "Для Каждого " + pyStr(tt(s, 1)) + " Из " + pcode(tt(s, 2)) + " Цикл"
			case "for":
				head = "Для " + pyStr(tt(s, 1)) + " = " + pcode(tt(s, 2)) + " По " + pcode(tt(s, 3)) + " Цикл"
			default:
				head = "Пока " + pcode(tt(s, 1)) + " Цикл"
			}
		}
		out = append(out, SkippedLoop{ln, head, oneline(loopBody(s), 400)})
	})
	return out
}

// Untaken – untaken: ветки, которых вызов не исполнил, у решения строки line со значением v – [(заголовок,
// операторы)].
func (p *Paths) Untaken(call, line int, v any) [][2]string {
	found, ok := p.at(call, line)
	if !ok || pk(found.s) != "if" {
		return [][2]string{}
	}
	s, i := found.s, found.i
	brs := items(tt(s, 1))
	switch {
	case pyEq(v, "Ложь"):
		b := tt(brs[i], 1)
		if truthy(b) {
			return [][2]string{{"Тогда", oneline(b, 240)}}
		}
		return [][2]string{}
	case pyEq(v, "Истина"):
		out := [][2]string{}
		for _, br := range brs[i+1:] {
			if truthy(tt(br, 1)) {
				out = append(out, [2]string{"ИначеЕсли " + pcode(tt(br, 0)) + " Тогда", oneline(tt(br, 1), 240)})
			}
		}
		if truthy(tt(s, 2)) {
			out = append(out, [2]string{"Иначе", oneline(tt(s, 2), 240)})
		}
		return out
	}
	return [][2]string{}
}

// --- где свой код читает данные ---

func (p *Paths) ownModules() [][2]string {
	return [][2]string{{"модуль формы", "form"}, {p.cd.own + "МодульОбъекта", "object"}}
}

// lowerNames – {n.lower() for n in ...}.
func attrTSKeys(m *meta.Meta, withTS bool) strSet {
	out := strSet{}
	if m == nil {
		return out
	}
	if m.Attrs != nil {
		for n := range m.Attrs.All() {
			out[py.Lower(n)] = true
		}
	}
	if withTS && m.TS != nil {
		for n := range m.TS.All() {
			out[py.Lower(n)] = true
		}
	}
	return out
}

func tsKeys(m *meta.Meta) strSet {
	out := strSet{}
	if m != nil && m.TS != nil {
		for n := range m.TS.All() {
			out[py.Lower(n)] = true
		}
	}
	return out
}

// paramSet – {x[0] for x in params}.
func paramSet(params L) strSet {
	out := strSet{}
	for _, x := range items(params) {
		out[ts(x, 0)] = true
	}
	return out
}

// refsIndex – refs_index: один проход по своим модулям – что читает каждое условие, присваивание, вызов и возврат.
func (p *Paths) refsIndex() []*codeRef {
	if p.refsDone {
		return p.refs
	}
	attrs := attrTSKeys(p.meta, true)
	var out []*codeRef
	for _, mk := range p.ownModules() {
		mod, kind := mk[0], mk[1]
		m := p.cd.moduleAST(mod, kind, "").m
		if m == nil {
			continue
		}
		for _, pr := range m.procs.Values() {
			params, body, ok := pr.ast()
			if !ok {
				continue
			}
			pset := paramSet(params)
			foVars := py.NewDict[string, strSet]()
			walkStmts(body, nil, func(s any, path []any) {
				k := pk(s)
				type ex struct {
					i  int
					e  any
					ln int
				}
				var exprs []ex
				switch k {
				case "if":
					for i, br := range items(tt(s, 1)) {
						exprs = append(exprs, ex{i, tt(br, 0), jint(tt(br, 2))})
					}
				case "while":
					exprs = []ex{{-1, tt(s, 1), jint(tt(s, -1))}}
				case "set":
					exprs = []ex{{-1, tt(s, 2), jint(tt(s, -1))}}
				case "call", "ret":
					if tt(s, 1) != nil {
						exprs = []ex{{-1, tt(s, 1), jint(tt(s, -1))}}
					}
				}
				for _, x := range exprs {
					keys, fos, names := strSet{}, strSet{}, strSet{}
					collect(x.e, kind, pset, keys, fos, names)
					for kk := range keys {
						if !attrs[kk] {
							delete(keys, kk)
						}
					}
					if k == "set" && pk(tt(s, 1)) == "n" && len(fos) > 0 {
						for _, f := range sortedSet(fos) {
							got, has := foVars.Get(f)
							if !has {
								got = strSet{}
								foVars.Set(f, got)
							}
							got[ts(tt(s, 1), 1)] = true
						}
					}
					if len(keys) > 0 || len(fos) > 0 || len(names) > 0 {
						out = append(out, &codeRef{mod: mod, kind: kind, proc: pr, body: body, s: s, path: path,
							i: x.i, e: x.e, line: x.ln, keys: keys, fos: fos, names: names, foVars: foVars,
							params: pset})
					}
				}
			})
		}
	}
	p.refs, p.refsDone = out, true
	return out
}

func intersects(a, b strSet) bool {
	for x := range a {
		if b[x] {
			return true
		}
	}
	return false
}

// OptionLinks – option_links: связи опций с реквизитами и табличными частями объекта по местам своего кода →
// {опция в нижнем регистре: {реквизит или табличная часть}}. Порядок опций – по первому месту (в месте – по имени:
// порядок set Python, PYBUGS.md).
func (p *Paths) OptionLinks(formAttrs *py.Dict[string, []string]) *py.Dict[string, strSet] {
	attrs := attrTSKeys(p.meta, true)
	fattrs := py.NewDict[string, strSet]()
	if formAttrs != nil {
		for o, v := range formAttrs.All() {
			set := strSet{}
			for _, a := range v {
				set[py.Lower(a)] = true
			}
			fattrs.Set(py.Lower(o), set)
		}
	}
	out := py.NewDict[string, strSet]()
	options := func(r *codeRef) strSet {
		got := strSet{}
		for f := range r.fos {
			got[f] = true
		}
		for o, vs := range r.foVars.All() {
			if intersects(r.names, vs) {
				got[o] = true
			}
		}
		if r.kind == "form" {
			for o, vs := range fattrs.All() {
				if intersects(r.names, vs) {
					got[o] = true
				}
			}
		}
		return got
	}
	for _, r := range p.refsIndex() {
		opts := options(r)
		if len(opts) == 0 {
			continue
		}
		keys := strSet{}
		for k := range r.keys {
			keys[k] = true
		}
		if pk(r.s) == "if" && r.i >= 0 {
			brs := items(tt(r.s, 1))
			var blocks []any
			for _, br := range brs[r.i:] {
				blocks = append(blocks, tt(br, 1))
			}
			blocks = append(blocks, tt(r.s, 2))
			for _, b := range blocks {
				for k := range directReads(b, r.kind, r.params) {
					keys[k] = true
				}
			}
		}
		for _, o := range sortedSet(opts) {
			var hit []string
			for k := range keys {
				if attrs[k] {
					hit = append(hit, k)
				}
			}
			if len(hit) > 0 {
				got, has := out.Get(o)
				if !has {
					got = strSet{}
					out.Set(o, got)
				}
				for _, h := range hit {
					got[h] = true
				}
			}
		}
	}
	return out
}

// AttrTableLinks – attr_table_links: связи реквизитов с табличными частями объекта через переменную процедуры →
// {реквизит: {табличная часть}}. Порядок реквизитов – по имени таблицы, затем по имени (порядок set Python,
// PYBUGS.md).
func (p *Paths) AttrTableLinks() *py.Dict[string, strSet] {
	if p.atLinks != nil {
		return p.atLinks
	}
	attrs := attrTSKeys(p.meta, false)
	tss := tsKeys(p.meta)
	out := py.NewDict[string, strSet]()
	for _, mk := range p.ownModules() {
		mod, kind := mk[0], mk[1]
		m := p.cd.moduleAST(mod, kind, "").m
		if m == nil {
			continue
		}
		for _, pr := range m.procs.Values() {
			params, body, ok := pr.ast()
			if !ok {
				continue
			}
			pset := paramSet(params)
			carry := map[string]strSet{}
			walkStmts(body, nil, func(s any, _ []any) {
				k := pk(s)
				for _, e := range stmtExprs(s) {
					keys, names := strSet{}, strSet{}
					collect(e, kind, pset, keys, strSet{}, names)
					for _, v := range sortedSet(names) {
						cv, ok := carry[v]
						if !ok {
							continue
						}
						for _, t := range sortedSet(keys) {
							if !tss[t] {
								continue
							}
							got, has := out.Get(t)
							if !has {
								got = strSet{}
								out.Set(t, got)
							}
							for a := range cv {
								got[a] = true
							}
						}
					}
				}
				if k == "set" && pk(tt(s, 1)) == "n" {
					keys := strSet{}
					collect(tt(s, 2), kind, pset, keys, strSet{}, strSet{})
					got := strSet{}
					for x := range keys {
						if attrs[x] {
							got[x] = true
						}
					}
					carry[ts(tt(s, 1), 1)] = got
				} else if k == "call" && truthy(tt(s, 1)) && pk(tt(s, 1)) == "f" && pk(tt(tt(s, 1), 1)) == "m" &&
					pk(tt(tt(tt(s, 1), 1), 1)) == "n" {
					if cv, ok := carry[ts(tt(tt(tt(s, 1), 1), 1), 1)]; ok {
						keys := strSet{}
						collect(tt(tt(s, 1), 2), kind, pset, keys, strSet{}, strSet{})
						for x := range keys {
							if attrs[x] {
								cv[x] = true
							}
						}
					}
				}
			})
		}
	}
	res := py.NewDict[string, strSet]()
	for t, got := range out.All() {
		for _, a := range sortedSet(got) {
			x, has := res.Get(a)
			if !has {
				x = strSet{}
				res.Set(a, x)
			}
			x[t] = true
		}
	}
	p.atLinks = res
	return res
}

// UsesAttr – uses_attr: места своего кода, где читается реквизит key, без решения журнала.
func (p *Paths) UsesAttr(key string) L {
	var hits []*codeRef
	for _, r := range p.refsIndex() {
		if r.keys[key] {
			hits = append(hits, r)
		}
	}
	return p.uses(hits)
}

// UsesOption – uses_option: места своего кода, где читается опция.
func (p *Paths) UsesOption(name string, formAttrs []string) L {
	low := py.Lower(name)
	fattrs := strSet{}
	for _, a := range formAttrs {
		fattrs[py.Lower(a)] = true
	}
	var hits []*codeRef
	for _, r := range p.refsIndex() {
		names := strSet{}
		if vs, ok := r.foVars.Get(low); ok {
			for x := range vs {
				names[x] = true
			}
		}
		if r.kind == "form" {
			for x := range fattrs {
				names[x] = true
			}
		}
		if r.fos[low] || intersects(r.names, names) {
			hits = append(hits, r)
		}
	}
	return p.uses(hits)
}

func onClient(pr *fproc) bool {
	return slices.ContainsFunc(pr.Annots, func(a bsl.Annot) bool { return hasPrefixAny(a.Key, "наклиенте", "atclient") })
}

// uses – _uses: [{where, code, say, on, ran, why, branches}]; строки с решением журнала пропускаются.
func (p *Paths) uses(hits []*codeRef) L {
	hits = slices.Clone(hits)
	sort.SliceStable(hits, func(a, b int) bool {
		ka, kb := hits[a].kind != "object", hits[b].kind != "object"
		if ka != kb {
			return !ka
		}
		ca, cb := onClient(hits[a].proc), onClient(hits[b].proc)
		if ca != cb {
			return !ca
		}
		return hits[a].line < hits[b].line
	})
	out := newL()
	for _, r := range hits {
		mod, kind, pr, s, ln := r.mod, r.kind, r.proc, r.s, r.line
		calls := p.calls[procKey{mod, kind, pr.Key, ""}]
		if slices.ContainsFunc(calls, func(x int) bool { _, ok := p.dec[cl{x, ln}]; return ok }) {
			continue
		}
		k := pk(s)
		say := p.says[r.body]
		if say == nil {
			say = p.say(-1, kind, r.body)
			p.says[r.body] = say
		}
		where := mod + "."
		if kind == "form" {
			where = "Модуль формы, "
		}
		rec := newD("where", where+pr.Name+", стр. "+strconv.Itoa(ln))
		switch k {
		case "if":
			rec.Set("code", ifHead(r.i)+" "+pcode(r.e)+" Тогда")
		case "while":
			rec.Set("code", "Пока "+pcode(r.e)+" Цикл")
		case "set":
			rec.Set("code", cut(pcode(tt(s, 1))+" = "+pcode(tt(s, 2))))
		default:
			pre := ""
			if k == "ret" {
				pre = "Возврат "
			}
			rec.Set("code", cut(pre+pcode(tt(s, 1))))
		}
		if pkIn(k, "if", "while", "set") {
			if w, ok := p.words(say, r.e); ok && w != "" {
				if k == "set" {
					w = pcode(tt(s, 1)) + " = " + w
				}
				rec.Set("say", w)
			}
		}
		if onClient(pr) {
			rec.Set("on", "клиент")
		}
		for kk, v := range p.status(calls, r.path).All() {
			rec.Set(kk, v)
		}
		if k == "if" {
			rec.Set("branches", strs(p.branches(-1, s, r.i, nil, 180, cpBranches)))
		}
		out.Append(rec)
	}
	return out
}

// Assignments – assignments: присваивание строки line → все присваивания той же цели в процедуре вызова.
func (p *Paths) Assignments(call, line int) L {
	found, ok := p.at(call, line)
	if !ok || pk(found.s) != "set" {
		return newL()
	}
	target := pcode(tt(found.s, 1))
	mi := p.jr.module(call)
	_, body := p.body(mi.mod, mi.kind, mi.name, mi.ext)
	say := p.say(call, "", nil)
	hit := map[int][]any{}
	for _, k := range p.jr.ByCall[call] {
		e := p.jr.Events[k]
		if evKind(e) == "attr" {
			hit[evLine(e)] = append(hit[evLine(e)], at(e, 4))
		}
	}
	out := newL()
	walkStmts(body, nil, func(s any, path []any) {
		if pk(s) != "set" || pcode(tt(s, 1)) != target {
			return
		}
		ln := jint(tt(s, -1))
		rec := newD("where", p.jr.where(call, ln), "code", cut(pcode(tt(s, 1))+" = "+pcode(tt(s, 2))))
		if when := p.pathWords(path, say); len(when) > 0 {
			rec.Set("when", strs(when))
		}
		if hs, ok := hit[ln]; ok {
			all := true
			for _, x := range hs {
				if !truthy(x) {
					all = false
					break
				}
			}
			if all {
				rec.Set("ran", "при некоторых данных")
			} else {
				rec.Set("ran", "да")
			}
		} else {
			for kk, v := range p.status([]int{call}, path).All() {
				rec.Set(kk, v)
			}
		}
		out.Append(rec)
	})
	return out
}

// status – исполнялось ли место в сценарии: {"ran", "why"?}.
func (p *Paths) status(calls []int, path []any) D {
	if len(calls) == 0 {
		return newD("ran", "нет", "why", cpNotCalled)
	}
	vals := make([]any, len(calls))
	whys := make([]*whyNot, len(calls))
	for i, c := range calls {
		vals[i], whys[i] = p.reached(c, path)
	}
	if slices.ContainsFunc(vals, func(v any) bool { return v == true }) {
		return newD("ran", "да")
	}
	if slices.ContainsFunc(vals, func(v any) bool { return v == tMaybe }) {
		return newD("ran", "при некоторых данных")
	}
	if slices.ContainsFunc(vals, func(v any) bool { return v == nil }) {
		return newD("ran", "неизвестно")
	}
	rec := newD("ran", "нет")
	for _, w := range whys {
		if w != nil {
			rec.Set("why", whyText(w))
			break
		}
	}
	return rec
}

func whyText(w *whyNot) string {
	if w.kind == "цикл" {
		return "тело цикла (стр. " + pyStr(w.line) + ") не исполнялось"
	}
	t := "исполнилась другая ветка"
	if w.kind == "ложно" {
		t = "условие ложно"
	}
	return t + " (стр. " + pyStr(w.line) + ")"
}

// --- проверки кода при записи ---

// handlerRef – обработчик: модуль, вид, процедура.
type handlerRef struct{ mod, kind, name string }

func (p *Paths) formHandlers(ev string) []string {
	if p.form == nil {
		return nil
	}
	return p.form.Handlers(ev, nil)
}

// handlers – обработчики проверки заполнения и записи своих модулей.
func (p *Paths) handlers() []handlerRef {
	var out []handlerRef
	for _, n := range []string{"ОбработкаПроверкиЗаполнения", "ПередЗаписью", "ПриЗаписи"} {
		out = append(out, handlerRef{p.cd.own + "МодульОбъекта", "object", n})
	}
	for _, ev := range []string{"FillCheckProcessingAtServer", "BeforeWriteAtServer", "OnWriteAtServer"} {
		for _, h := range p.formHandlers(ev) {
			out = append(out, handlerRef{"модуль формы", "form", h})
		}
	}
	return out
}

// Checks – checks: сообщения и отказы своего кода при записи – по всем обработчикам.
func (p *Paths) Checks() L {
	out := newL()
	for _, x := range p.checksRaw() {
		out.Append(x.rec)
	}
	return out
}

// checksRaw – [(проверка, (оператор, путь, вызовы обработчика))] – раз на объект.
func (p *Paths) checksRaw() []checkRaw {
	if p.checksDone {
		return p.checks
	}
	var out []checkRaw
	fill := strSet{"обработкапроверкизаполнения": true}
	for _, h := range p.formHandlers("FillCheckProcessingAtServer") {
		fill[py.Lower(h)] = true
	}
	for _, h := range p.handlers() {
		pr, body := p.body(h.mod, h.kind, h.name, "")
		if !truthy(body) {
			continue
		}
		params, _, ok := pr.ast()
		if !ok {
			continue
		}
		cancel := ""
		if params.Len() > 0 {
			cancel = ts(params.At(0), 0)
		}
		got := p.procChecks(h.mod, h.kind, pr, body, cancel)
		if fill[py.Lower(h.name)] && p.meta != nil && p.meta.Kind == "Document" && p.meta.Posting {
			for _, x := range got {
				if pyEq(get(x.rec, "why"), cpNotCalled) {
					x.rec.Set("why", "проверка заполнения – при проведении; при «Записать» 1С её не вызывает")
				}
			}
		}
		out = append(out, got...)
	}
	p.checks, p.checksDone = out, true
	return out
}

var reObjPrefix = pyre.MustCompile(`^(?:объект|object)\.`, pyre.I)

// ChecksFor – checks_for: проверки своего кода, которые проверяют реквизит или колонку name, хотя платформа их не
// проверяет.
func (p *Paths) ChecksFor(name string) []D {
	column := strings.Contains(name, ".")
	parts := strings.Split(name, ".")
	col := py.Lower(parts[len(parts)-1])
	rx := pyre.MustCompile(`(?i)\.`+pyre.Escape(col)+`(?![\wА-Яа-яЁё])`, 0)
	var out []D
	for _, x := range p.checksRaw() {
		rec, s, path, calls := x.rec, x.s, x.path, x.calls
		fv := get(rec, "field")
		fs := ""
		if truthy(fv) {
			fs = pyStr(fv)
		}
		fld := py.Lower(reObjPrefix.Sub("", fs, 0))
		var hit bool
		if column {
			hit = strings.HasSuffix(fld, "."+col)
		} else {
			hit = fld == col
		}
		if !hit && column {
			// условие над сообщением читает колонку у строки; Python берёт st[1][st[2]][0] – элемент оператора «Если»
			// по номеру ветки, а не условие ветки (PYBUGS.md)
			var conds []any
			for _, st := range path {
				if pk(st) == "if" && jint(tt(st, 2)) >= 0 {
					conds = append(conds, tt(tt(tt(st, 1), jint(tt(st, 2))), 0))
				}
			}
			hit = slices.ContainsFunc(conds, func(c any) bool {
				return hasNode(c, func(e Tuple) bool { return e[0] == "m" && pyEq(tt(e, 2), col) })
			})
		}
		if !hit && column && pyEq(get(rec, "kind"), "сообщение и отказ") && truthy(get(rec, "call")) {
			line := jint(tt(s, -1))
		calls:
			for _, c := range calls {
				for _, kid := range p.jr.Kids[c] {
					if p.jr.Line[kid] != line {
						continue
					}
					_, body := p.cd.procAST(kid)
					if !truthy(body) {
						continue
					}
					found := false
					walkStmts(body, nil, func(st any, _ []any) {
						if found {
							return
						}
						found = hasNode(st, func(e Tuple) bool {
							if e[0] == "m" && pyEq(tt(e, 2), col) {
								return true
							}
							if e[0] == "c" {
								if v, ok := tt(e, 1).(string); ok && rx.Search(v) != nil {
									return true
								}
							}
							return false
						})
					})
					if found {
						hit = true
						break calls
					}
				}
			}
		}
		if hit {
			out = append(out, rec)
		}
	}
	return out
}

// setAt – присваивание переменной: строка и оператор.
type setAt struct {
	line int
	s    any
}

// procChecks – proc_checks: проверки обработчика: вызовы с Отказ, сообщения платформы, Отказ = Истина, исключения.
func (p *Paths) procChecks(mod, kind string, pr *fproc, body L, cancel string) []checkRaw {
	calls := p.calls[procKey{mod, kind, pr.Key, ""}]
	say := p.say(-1, kind, body)
	var sets []setAt
	walkStmts(body, nil, func(s any, _ []any) {
		if pk(s) == "set" && pk(tt(s, 1)) == "n" {
			sets = append(sets, setAt{jint(tt(s, -1)), s})
		}
	})
	sort.SliceStable(sets, func(a, b int) bool { return sets[a].line < sets[b].line })
	var out []checkRaw
	walkStmts(body, nil, func(s any, path []any) {
		var rec D
		ln := jint(tt(s, -1))
		if f := callOf(s); f != nil {
			args := items(tt(f, 2))
			name := ""
			hasName := false
			if pk(tt(f, 1)) == "n" {
				name, hasName = ts(tt(f, 1), 1), true
			}
			msg, isMsg := rt.Messages[name]
			if cancel != "" && slices.ContainsFunc(args, func(a any) bool {
				return truthy(a) && pk(a) == "n" && pyEq(tt(a, 1), cancel)
			}) {
				text, hasText := p.textOf(args, sets, ln, 0)
				kindT := "проверка в вызове"
				if hasText && text != "" {
					kindT = "сообщение и отказ"
				}
				rec = newD("kind", kindT, "call", cut(pcode(tt(f, 1))))
				if hasText && text != "" {
					rec.Set("text", text)
				}
				if fld, ok := fieldOf(args); ok && fld != "" {
					rec.Set("field", fld)
				}
			} else if hasName && isMsg && msg != "ЗаписьЖурналаРегистрации" {
				rec = newD("kind", "сообщение", "call", msg)
				if text, ok := p.textOf(args, sets, ln, 0); ok && text != "" {
					rec.Set("text", text)
				}
			}
		} else if pk(s) == "set" && cancel != "" && pk(tt(s, 1)) == "n" && pyEq(tt(tt(s, 1), 1), cancel) &&
			pyEq(tt(s, 2), Tuple{"c", true}) {
			rec = newD("kind", "отказ")
		} else if pk(s) == "raise" {
			rec = newD("kind", "исключение")
			if tt(s, 1) != nil {
				if t, ok := p.textOf([]any{tt(s, 1)}, sets, ln, 0); ok && t != "" {
					rec.Set("text", t)
				}
			}
		}
		if rec == nil {
			return
		}
		where := mod + "."
		if kind == "form" {
			where = "Модуль формы, "
		}
		rec.Set("where", where+pr.Name+", стр. "+strconv.Itoa(ln))
		if conds := p.pathWords(path, say); len(conds) > 0 {
			rec.Set("when", strs(conds))
		}
		var exprs []any
		for _, x := range path {
			if pk(x) == "if" {
				exprs = append(exprs, stmtExprs(tt(x, 1))...)
			}
		}
		if modes := writeModes(exprs); len(modes) > 0 {
			rec.Set("modes", strs(modes))
		}
		for kk, v := range p.fired(calls, path, ln).All() {
			rec.Set(kk, v)
		}
		out = append(out, checkRaw{rec, s, path, calls})
	})
	return out
}

// pathWords – path_words: условия пути словами (как у path_conditions) и циклы – «для каждой строки «...»».
func (p *Paths) pathWords(path []any, say *Say) []string {
	out := []string{}
	for _, step := range path {
		if pk(step) == "if" {
			for _, c := range PathConditions([]any{step, nil}, say) {
				out = append(out, strOf(get(c, "text")))
			}
			continue
		}
		s := tt(step, 1)
		var coll any
		switch pk(s) {
		case "each":
			coll = tt(s, 2)
		case "for":
			coll = tt(s, 3)
		}
		tsName := ""
		if coll != nil {
			tsName = p.tableOf(coll)
		}
		switch {
		case tsName != "":
			out = append(out, "для каждой строки «"+tsName+"»")
		case pk(s) == "while":
			w, ok := p.words(say, tt(s, 1))
			if !ok || w == "" {
				w = pcode(tt(s, 1))
			}
			out = append(out, "пока "+w)
		case coll != nil:
			out = append(out, "в цикле по «"+cut(pcode(coll))+"»")
		}
	}
	return out
}

// tableOf – table_of: табличная часть объекта в выражении цикла – синоним; "" – нет.
func (p *Paths) tableOf(e any) string {
	tsyn := map[string]string{}
	if p.meta != nil && p.meta.TS != nil {
		for n, x := range p.meta.TS.All() {
			s := x.Synonym
			if s == "" {
				s = n
			}
			tsyn[py.Lower(n)] = s
		}
	}
	var hit []string
	hasNode(e, func(x Tuple) bool {
		if x[0] == "n" {
			if s, ok := tsyn[ts(x, 1)]; ok {
				hit = append(hit, s)
				return true
			}
		}
		if x[0] == "m" {
			if s, ok := tsyn[ts(x, 2)]; ok && pk(tt(x, 1)) == "n" &&
				pkIn(tt(tt(x, 1), 1), "объект", "object", "этотобъект", "thisobject") {
				hit = append(hit, s)
				return true
			}
		}
		return false
	})
	if len(hit) > 0 {
		return hit[0]
	}
	return ""
}

// textOf – text_of: текст сообщения из аргументов; ok=false – None.
func (p *Paths) textOf(args []any, sets []setAt, line, depth int) (string, bool) {
	if depth > 4 {
		return "", false
	}
	for n, a := range args {
		if a == nil {
			continue
		}
		if n == 0 && pk(a) == "c" {
			if v, ok := tt(a, 1).(string); ok && py.Strip(v) != "" {
				return v, true
			}
		}
		t := p.textIn(a, sets, line, depth)
		if t != "" && (n == 0 || strings.Contains(py.Strip(t), " ")) {
			return t, true
		}
	}
	return "", false
}

// textIn – text_in: НСтр в выражении или в переменной (по присваиванию выше) – первый по порядку обхода; "" – нет.
func (p *Paths) textIn(e any, sets []setAt, line, depth int) string {
	t, ok := e.(Tuple)
	if !ok || len(t) == 0 {
		return ""
	}
	if t[0] == "f" && pk(tt(t, 1)) == "n" && pkIn(tt(tt(t, 1), 1), "нстр", "nstr") {
		s, _ := staticText(t)
		return s
	}
	if t[0] == "n" {
		var prev []any
		for _, x := range sets {
			if x.line < line && pyEq(tt(tt(x.s, 1), 1), tt(t, 1)) {
				prev = append(prev, x.s)
			}
		}
		if len(prev) > 0 && depth < 4 {
			last := prev[len(prev)-1]
			return p.textIn(tt(last, 2), sets, jint(tt(last, -1)), depth+1)
		}
		return ""
	}
	for _, x := range t[1:] {
		if l, isL := x.(L); isL {
			for _, y := range items(l) {
				if r := p.textIn(y, sets, line, depth); r != "" {
					return r
				}
			}
		} else if isTuple(x) {
			if r := p.textIn(x, sets, line, depth); r != "" {
				return r
			}
		}
	}
	return ""
}

// fieldOf – field_of: поле сообщения: строка-имя или путь из строк вызова; ok=false – None.
func fieldOf(args []any) (string, bool) {
	if len(args) < 2 {
		return "", false
	}
	for _, a := range args[1:] {
		if a == nil {
			continue
		}
		if pk(a) == "c" {
			if v, ok := tt(a, 1).(string); ok && reIdentPath.Match(v) != nil {
				return v, true
			}
		}
		if pk(a) == "f" {
			var names []string
			for _, x := range strConsts(tt(a, 2), nil) {
				if reIdentPath.Match(x) != nil {
					names = append(names, x)
				}
			}
			if len(names) > 0 {
				return strings.Join(names, "."), true
			}
		}
	}
	return "", false
}

// fired – сработала ли проверка строки line: {"ran", "why"?, "texts"?}.
func (p *Paths) fired(calls []int, path []any, line int) D {
	var texts []any
	maybe, fired := true, false
	for _, c := range calls {
		for _, e := range p.under(c, line) {
			k, d := evKind(e), evData(e)
			if (k != "message" && k != "raise") || (k == "message" && pyEq(get(d, "how"), "ЗаписьЖурналаРегистрации")) ||
				(k == "raise" && !truthy(get(d, "text"))) {
				continue
			}
			fired = true
			maybe = maybe && evMaybe(e)
			t := or(get(d, "text"), get(d, "tpl"))
			if truthy(t) && !slices.ContainsFunc(texts, func(x any) bool { return pyEq(x, t) }) &&
				len(texts) < cpDynamicTexts {
				texts = append(texts, t)
			}
		}
	}
	var rec D
	if fired {
		if maybe {
			rec = newD("ran", "сработало при некоторых данных")
		} else {
			rec = newD("ran", "сработало")
		}
	} else {
		st := p.status(calls, path)
		ran := strOf(get(st, "ran"))
		switch ran {
		case "да":
			ran = "исполнилось, не сработало"
		case "нет":
			ran = "не исполнялось"
		}
		rec = newD("ran", ran)
		if w := get(st, "why"); truthy(w) {
			rec.Set("why", w)
		}
	}
	if len(texts) > 0 {
		rec.Set("texts", lOf(texts))
	}
	return rec
}

// under – события вызова в строке line и в поддереве вызовов из этой строки.
func (p *Paths) under(call, line int) []any {
	jr := p.jr
	var out []any
	for _, k := range jr.ByCall[call] {
		if evLine(jr.Events[k]) == line {
			out = append(out, jr.Events[k])
		}
	}
	var stack []int
	for _, k := range jr.Kids[call] {
		if jr.Line[k] == line {
			stack = append(stack, k)
		}
	}
	n := 0
	for len(stack) > 0 && n < 20000 {
		c := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		n++
		if jr.Rolled[c] {
			continue
		}
		for _, k := range jr.ByCall[c] {
			out = append(out, jr.Events[k])
		}
		stack = append(stack, jr.Kids[c]...)
	}
	return out
}
