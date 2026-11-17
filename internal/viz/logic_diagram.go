// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/logic.py (диаграмма: развилки шагов по коду, этапы отложенной записи, предположения профиля)

package viz

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	reFormStep = pyre.MustCompile(`([^.]+)\.([^.]+)\.Form\.([^#]+)#`, 0)
	reIfHead   = pyre.MustCompile(`(?i)\s*(?:Если|If)(?![\wЁё])`, 0)
	reAnswer   = pyre.MustCompile(`(?i)КодВозвратаДиалога|DialogReturnCode`, 0)
	reCallName = pyre.MustCompile(`(?<![\wЁё.])([\wЁё]+)\s*\(`, 0)
	reQuoted   = pyre.MustCompile(`«[^»]+»`, 0)
)

// Info – _Info: имя реквизита, табличной части или опции → (название, вид узла, id); Cols – колонки табличных частей:
// «ТабличнаяЧасть.Колонка» → (название, id узла); Types – тип-ссылка реквизита или колонки («справочник
// «Пользователи»»): имя или «ТабличнаяЧасть.Колонка» → тип (у даты, числа, строки – нет).
type Info struct {
	Dict  *py.Dict[string, Name]
	Cols  map[string][2]string
	Types map[string]string
}

// titles – {имя: название}.
func (in *Info) titles() *py.Dict[string, string] {
	out := py.NewDict[string, string]()
	for nm, v := range in.Dict.All() {
		out.Set(nm, v.Title)
	}
	return out
}

// modKey – ключ модуля места: (вид, тип, имя, форма).
type modKey struct{ kind, t, name, form string }

type rdKey struct {
	key modKey
	k   int
}

// forkRng – _rng развилки: строки веток «да» и «нет» в модуле (nil – ветки нет).
type forkRng struct{ yes, no *[2]int }

// lctx – общее для разбора мест одной сборки: исходники, имена документа, кеши модулей и разборов.
type lctx struct {
	repo    *source.Repo
	info    *Info
	run     string
	et      EnumTitle
	cache   map[modKey][][]string
	readers map[rdKey]*Reader
}

// lineOf – p.get("line") or 0.
func lineOf(v any) int {
	if i, ok := intOf(v); ok {
		return int(i)
	}
	return 0
}

// mergeNames – {**a, **b}.
func mergeNames(a, b *py.Dict[string, string]) *py.Dict[string, string] {
	out := a.Copy()
	if b != nil {
		for k, v := range b.All() {
			out.Set(k, v)
		}
	}
	return out
}

// localTitles – {имя: название} переменных процедуры, которые прочли до строки.
func localTitles(rd *Reader, line int) *py.Dict[string, string] {
	out := py.NewDict[string, string]()
	if rd == nil {
		return out
	}
	for n, l := range rd.Locals(line).All() {
		out.Set(n, l.title)
	}
	return out
}

func uniq(xs []any) []any {
	out := []any{}
	for _, x := range xs {
		if !inEq(x, out) {
			out = append(out, x)
		}
	}
	return out
}

func rdOf(f any) *Reader {
	r, _ := jget(f, "_rd").(*Reader)
	return r
}

func fLine(f any) int {
	l, _ := jget(f, "_line").(int)
	return l
}

func rngOf(f any, b string) *[2]int {
	r, _ := jget(f, "_rng").(*forkRng)
	if r == nil {
		return nil
	}
	if b == "yes" {
		return r.yes
	}
	return r.no
}

// atOf – f.get("at") or 0.
func atOf(f any) int {
	switch x := jget(f, "at").(type) {
	case int64:
		return int(x)
	case int:
		return x
	}
	return 0
}

func strOrNil(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// moduleLines – _module_lines: место решения сводки → строки текстов модуля (основная конфигурация и расширения) и
// ключ модуля; ok=false – место не модуля.
func (c *lctx) moduleLines(where, stepID string) ([][]string, modKey, bool) {
	parts := strings.Split(where, ".")
	var key modKey
	switch {
	case len(parts) == 1:
		m := reFormStep.Match(stepID)
		if m == nil {
			return nil, key, false
		}
		key = modKey{"form", m.Group(1), m.Group(2), m.Group(3)}
	case len(parts) >= 4 && (parts[2] == "МодульОбъекта" || parts[2] == "МодульМенеджера"):
		kind := "manager"
		if parts[2] == "МодульОбъекта" {
			kind = "object"
		}
		t := parts[0]
		if v, ok := source.RuTypes.Get(t); ok {
			t = v
		}
		key = modKey{kind, t, parts[1], ""}
	default:
		key = modKey{"common", "", parts[0], ""}
	}
	if texts, ok := c.cache[key]; ok {
		return texts, key, true
	}
	var mods []source.Module
	if catchAll(func() {
		var err error
		if key.kind == "form" {
			mods, err = c.repo.FormModules(key.t, key.name, key.form)
		} else {
			mods, err = c.repo.ModuleTexts(key.kind, key.t, key.name)
		}
		throwErr(err)
	}) != nil {
		mods = nil // модуль не прочитан: ветки без хода, как не прочитанные
	}
	texts := make([][]string, 0, len(mods))
	for _, m := range mods {
		texts = append(texts, strings.Split(strings.TrimLeft(m.Text, "\ufeff"), "\n"))
	}
	c.cache[key] = texts
	return texts, key, true
}

// newReader – _new_reader.
func (c *lctx) newReader(lines []string, form bool) *Reader {
	titles := c.info.titles()
	et := c.et
	rd := NewReader(lines, c.info.Dict, c.run, func(src string, local *py.Dict[string, string]) *string {
		return condWords(src, titles, local, et)
	}, form, c.info.Cols, c.info.Types)
	rd.ET = et
	return rd
}

func (c *lctx) readerAt(key modKey, k int, texts [][]string) *Reader {
	rk := rdKey{key, k}
	if rd, ok := c.readers[rk]; ok {
		return rd
	}
	rd := c.newReader(texts[k], key.kind == "form")
	c.readers[rk] = rd
	return rd
}

// placeReader – _place_reader: место решения → разбор его модуля (текст, где строка совпала); не прочитан – nil.
func (c *lctx) placeReader(eid string, p any) *Reader {
	texts, key, ok := c.moduleLines(strOr(jget(p, "where")), eid)
	if !ok {
		return nil
	}
	line, src := lineOf(jget(p, "line")), py.Strip(strOr(jget(p, "src")))
	k := -1
	for i, ls := range texts {
		if 0 < line && line <= len(ls) && py.Slice(py.Strip(ls[line-1]), 0, 200) == py.Slice(src, 0, 200) {
			k = i
			break
		}
	}
	if k < 0 && len(texts) > 0 {
		k = 0
	}
	if k < 0 {
		return nil
	}
	return c.readerAt(key, k, texts)
}

// reader – _reader: разбор модуля места; proc – процедура, которая в нём должна быть.
func (c *lctx) reader(eid, where, proc string) *Reader {
	texts, key, ok := c.moduleLines(where, eid)
	if !ok {
		return nil
	}
	k := 0
	if proc != "" {
		k = -1
		for i, ls := range texts {
			if Procedures(ls, nil).Has(py.Lower(proc)) {
				k = i
				break
			}
		}
		if k < 0 {
			return nil
		}
	}
	if len(texts) == 0 {
		return nil
	}
	return c.readerAt(key, k, texts)
}

// says – _says: в ветках развилки есть ходы частых приёмов (не только «в остальном» – rest).
func says(code D) bool {
	for _, b := range []string{"yes", "no"} {
		for _, e := range jlist(orList(jget(orDict(jget(code, b)), "effects"))) {
			if !truthy(jget(e, "rest")) {
				return true
			}
		}
	}
	return false
}

// fields – _fields: поля условия для разбора (condexpr).
func (c *lctx) fields(rd *Reader, line int) Fields {
	out := infoFields(c.info.Dict)
	for nm, l := range rd.Locals(line).All() {
		if fo := reBFO.FullMatch(l.expr); fo != nil {
			o := fo.Group(1)
			t := source.Humanize(o)
			var id any
			if v, ok := c.info.Dict.Get(o); ok {
				t = v.Title
				id = strOrNil(v.ID)
			}
			out.Set(nm, newD("t", t, "k", "opt", "id", id, "n", o))
		} else if strings.Contains(nm, ".") {
			var id any
			if v, ok := c.info.Dict.Get(lastPart(l.expr, ".")); ok {
				id = strOrNil(v.ID)
			}
			out.Set(nm, newD("t", l.title, "k", "row", "id", id))
		} else {
			out.Set(nm, newD("t", l.title, "k", "calc"))
		}
	}
	// присвоенные несколько раз (по умолчанию и под условием) – вычислением, что в них – defs развилки
	for nm, d := range rd.Defs(line).All() {
		if !out.Has(nm) {
			out.Set(nm, newD("t", d.title, "k", "calc"))
		}
	}
	return out
}

// condReads – [info[nm][2] for nm in condition_names(src, names) if info[nm][2]].
func (c *lctx) condReads(src any, names *py.Dict[string, string]) []any {
	var out []any
	for _, nm := range ConditionNames(src, names.Has) {
		if v, _ := c.info.Dict.Get(nm); v.ID != "" {
			out = append(out, v.ID)
		}
	}
	return out
}

// popReads – code.pop("reads", []).
func popReads(code D) []any {
	v, ok := code.Get("reads")
	if !ok {
		return nil
	}
	code.Delete("reads")
	return jlist(v)
}

// forkBranches – _fork_branches: развилка по коду: что читает условие, условие словами или кодом, ходы веток «да» и
// «нет»; модуль не прочитан или строка не развилка – {}.
func (c *lctx) forkBranches(eid string, p D, invert bool, msgs []any, local *py.Dict[string, string]) D {
	rd := c.placeReader(eid, p)
	if rd == nil {
		return newD()
	}
	src, line := rd.Lines, lineOf(jget(p, "line"))
	blk := IfBlock(src, line, rd.Code)
	if blk == nil {
		return newD()
	}
	names := c.info.titles()
	cond := ConditionSource(src, blk)
	// переменные, которые присвоили несколько раз, – названием и что в них (defs), читает – и их источники
	defs := py.NewDict[string, def]()
	for nm, d := range rd.Defs(line).All() {
		if pyre.Cached(`(?<![\wЁё.])`+pyre.Escape(nm)+`(?![\wЁё])`, 0).Search(cond) != nil {
			defs.Set(nm, d)
		}
	}
	loc := py.NewDict[string, string]()
	if local != nil {
		loc = local.Copy()
	}
	for nm, d := range defs.All() {
		loc.Set(nm, d.title)
	}
	reads := c.condReads(cond, names)
	if reads == nil {
		reads = []any{}
	}
	var more []any
	for _, x := range rd.LocalReads(line, ConditionNames(cond, loc.Has)) {
		if !inEq(x, reads) {
			more = append(more, x)
		}
	}
	reads = append(reads, more...)
	more = nil
	for _, d := range defs.Values() {
		for _, w := range d.ways {
			for _, x := range jlist(orList(jget(w, "from"))) {
				if !inEq(x, reads) {
					more = append(more, x)
				}
			}
		}
	}
	reads = append(reads, more...)
	out := newD("reads", reads)
	if defs.Len() > 0 {
		var ds []any
		for _, d := range defs.Values() {
			ds = append(ds, newD("name", d.title, "ways", d.ways))
		}
		out.Set("defs", ds)
	}
	a, b := blk.Cond[0], blk.Cond[1]
	all := mergeNames(names, loc)
	if b > a {
		if whole, ok := ConditionText(cond, all, false, c.et); ok && !whole.invert {
			out.Set("full", whole.text)
		} else {
			cl := []any{}
			for _, x := range lines(src, a-1, b) {
				cl = append(cl, py.Strip(x))
			}
			out.Set("cond", cl)
			// целиком словами не прочесть – что прочлось словами, остальное кодом
			if rough, ok := ConditionText(cond, all, true, c.et); ok {
				if rough.invert {
					out.Set("rough", "не "+strings.TrimRight(rough.text, "?"))
				} else {
					out.Set("rough", rough.text)
				}
			}
		}
	}
	// условие разбором (группы «и» / «или», части) – для схемы условия; one – из одного сравнения
	if expr, n := CondParseN(cond, c.fields(rd, line), c.et); expr != nil && expr.Len() > 0 {
		out.Set("expr", expr)
		if n == 1 {
			out.Set("one", true)
		}
	}
	// проверка-выход («Если ... Тогда Возврат; КонецЕсли» вверху процедуры): другая ветка – остальное в процедуре
	then := blk.Then
	other := blk.Other
	if other == nil && rd.Ends(&then) && rd.Depth(line) == 0 && rd.ProcAt(line) != "" {
		span, _ := rd.Procs.Get(rd.ProcAt(line))
		rest := [2]int{then[1] + 2, span.b - 1}
		if rest[0] <= rest[1] {
			other = &rest
		}
	}
	thenBr, otherBr := rd.Branch(&then, false), rd.Branch(other, blk.Chain)
	yes, no := thenBr, otherBr
	rngYes, rngNo := &then, other
	if invert {
		yes, no = otherBr, thenBr
		rngYes, rngNo = other, &then
	}
	out.Set("yes", yes)
	out.Set("no", no)
	// где развилка и строки её веток в модуле – вложенность развилок и ходов (nest), в ответ не идут
	out.Set("_rd", rd)
	out.Set("_line", line)
	out.Set("_rng", &forkRng{rngYes, rngNo})
	out.Set("_invert", invert) // «да» развилки – ветка «Иначе» кода (допущение исхода – assumed)
	// сообщения выполненной ветки по сводке: у сообщения – процедура и строка вызова в ней
	for _, x := range []struct {
		res string
		br  D
		r   *[2]int
	}{{"да", yes, rngYes}, {"нет", no, rngNo}} {
		if !isStr(jget(p, "_result"), x.res) || x.r == nil {
			continue
		}
		var have []string
		for _, e := range jlist(must(x.br, "effects")) {
			have = append(have, pyStr(must(e, "text")))
		}
		for _, m := range msgs {
			ml := lineOf(jget(m, "line"))
			if !pyEq(jget(m, "where"), jget(p, "where")) || !(x.r[0] <= ml && ml <= x.r[1]) {
				continue
			}
			t := messageTitle(m)
			text := sayText(m, t)
			if t == "" || slices.ContainsFunc(have, func(h string) bool { return strings.Contains(h, t) }) {
				continue
			}
			e := newD("kind", "message", "text", text)
			if truthy(jget(m, "maybe")) {
				e.Set("under", true)
			}
			x.br.Set("effects", append(jlist(must(x.br, "effects")), e))
			have = append(have, text)
		}
	}
	return out
}

// summaryText – _summary_text: что делает продолжение – одной строкой; нечего – ok=false.
func summaryText(eff []any) (string, bool) {
	var fills []string
	seen := map[string]bool{}
	for _, e := range eff {
		if !isStr(must(e, "kind"), "fill") {
			continue
		}
		if m := reQuoted.Search(pyStr(must(e, "text"))); m != nil && !seen[m.Group(0)] {
			seen[m.Group(0)] = true
			fills = append(fills, m.Group(0))
		}
	}
	var parts []string
	if len(fills) > 0 {
		parts = append(parts, "заполняет "+strings.Join(fills, ", "))
	}
	for _, e := range eff {
		if !isStr(must(e, "kind"), "fill") {
			parts = append(parts, pyStr(must(e, "text")))
		}
	}
	if len(parts) == 0 {
		return "", false
	}
	text := strings.Join(parts[:min(2, len(parts))], "; ")
	if len(parts) > 2 {
		text += " и ещё " + itoa(len(parts)-2)
	}
	if text == "" {
		py.Throw("IndexError", "string index out of range")
	}
	return upperFirst(text), true
}

// deferPhases – _defer: форма откладывает запись – этапами по коду: «Отменяет запись» и что спрашивает, «После
// ответа» – ходы продолжения и его развилки, вложенные продолжения (до трёх уровней), в конце – «Записывает документ
// сама». whereOf – развилка → процедура её места.
func deferPhases(rd *Reader, handler, eid string, st any, whereOf *py.Dict[string, any], nextTitle string) []any {
	msgs := jlist(orList(jget(st, "messages")))
	var phases []any
	used := map[string]bool{}
	forksOf := func(procs map[string]bool) []any {
		ids := []any{}
		for fid, w := range whereOf.All() {
			if procs[py.Lower(strOr(w))] && !used[fid] {
				ids = append(ids, fid)
			}
		}
		for _, x := range ids {
			used[x.(string)] = true
		}
		return ids
	}
	ask := func(call string) string {
		for _, m := range msgs {
			if isStr(jget(m, "where"), call) && (isStr(jget(m, "how"), "ПоказатьВопрос") ||
				isStr(jget(m, "how"), "ПоказатьПредупреждение")) {
				if truthy(m) {
					return messageTitle(m)
				}
				return ""
			}
		}
		return ""
	}
	var follow func(proc string, depth int, first bool)
	follow = func(proc string, depth int, first bool) {
		for _, w := range rd.Waits(proc) {
			call, then := pyStr(must(w, "call")), pyStr(must(w, "then"))
			q := ask(call)
			what := "«" + source.Humanize(lastPart(call, ".")) + "»"
			if q != "" {
				what = "спрашивает «" + q + "»"
			}
			var title, text string
			switch {
			case first && truthy(must(w, "cancel")):
				title, text = "Отменяет запись", what
			case q != "":
				title, text = "Спрашивает", "«"+q+"»"
			default:
				title, text = "Вызывает", what
			}
			ph := newD("id", eid+"#phase."+itoa(len(phases)), "kind", "ask", "title", title, "text", text)
			if c := must(w, "if"); truthy(c) {
				ph.Set("if", c)
			}
			ph.Set("forks", []any{})
			ph.Set("_rd", rd)
			ph.Set("_at", lineOf(must(w, "at")))
			phases = append(phases, ph)
			a, b, ok := rd.Body(then)
			if !ok {
				continue
			}
			rng := [2]int{a, b}
			eff := rd.Effects(a, b, 0, nil, 3)
			summ, hasSumm := summaryText(eff)
			br := rd.Branch(&rng, false)
			af := newD("id", eid+"#phase."+itoa(len(phases)), "kind", "after", "title", "После ответа")
			if hasSumm && summ != "" {
				af.Set("text", summ)
			}
			if eff == nil {
				eff = []any{}
			}
			af.Set("effects", eff)
			af.Set("forks", forksOf(rd.Calls(then)))
			af.Set("code", must(br, "code"))
			af.Set("proc", then)
			af.Set("_rd", rd)
			af.Set("_rng", &rng)
			phases = append(phases, af)
			if depth < 3 {
				follow(then, depth+1, false)
			}
		}
	}
	own := forksOf(rd.Calls(handler))
	follow(handler, 0, true)
	if len(phases) == 0 {
		return nil
	}
	p0 := phases[0].(D)
	p0.Set("forks", append(own, jlist(must(p0, "forks"))...))
	w := newD("id", eid+"#phase."+itoa(len(phases)), "kind", "write", "title", "Записывает документ сама")
	if nextTitle != "" {
		w.Set("text", "дальше – «"+nextTitle+"»")
	}
	w.Set("forks", []any{})
	return append(phases, w)
}

type siteKey struct {
	rd   *Reader
	line int
}

func haveOf(forks []any) (map[siteKey]bool, map[string]bool) {
	have, taken := map[siteKey]bool{}, map[string]bool{}
	for _, f := range forks {
		have[siteKey{rdOf(f), fLine(f)}] = true
		taken[pyStr(must(f, "id"))] = true
	}
	return have, taken
}

// spread – {**code} в конец развилки.
func spread(dst, code D) {
	for k, v := range code.All() {
		dst.Set(k, v)
	}
}

// codeForks – _code_forks: проверки продолжения после ответа, которых нет в сценарии, – развилки по коду продолжения и
// процедур, которые оно зовёт; идут в этап «После ответа» (forks). → новые развилки.
func (c *lctx) codeForks(eid string, dfr []any, forks []any, names *py.Dict[string, string]) []any {
	have, taken := haveOf(forks)
	var out []any
	for _, x := range dfr {
		ph := x.(D)
		rd, _ := jget(ph, "_rd").(*Reader)
		if !isStr(must(ph, "kind"), "after") || rd == nil {
			continue
		}
		var procs []string
		for p := range rd.Calls(pyStr(must(ph, "proc"))) {
			procs = append(procs, p)
		}
		slices.SortStableFunc(procs, func(x, y string) int {
			sx, _ := rd.Procs.Get(x)
			sy, _ := rd.Procs.Get(y)
			return sx.a - sy.a
		})
		for _, proc := range procs {
			a, b, _ := rd.Body(proc)
			for k := a; k <= b; k++ {
				if reIfHead.Match(at(rd.Code, k-1)) == nil || have[siteKey{rd, k}] {
					continue
				}
				have[siteKey{rd, k}] = true
				src := py.Strip(at(rd.Lines, k-1))
				local := localTitles(rd, k)
				cond, ok := ConditionText(src, mergeNames(names, local), false, c.et)
				if !ok {
					continue
				}
				code := c.forkBranches(eid, newD("where", proc, "line", int64(k), "src", src, "_result", "?"), cond.invert,
					nil, local)
				if code.Len() == 0 || rdOf(code) != rd || !says(code) {
					continue
				}
				fid := eid + "#fork." + key8(cond.text)
				if taken[fid] {
					fid = eid + "#fork." + key8(cond.text, proc, int64(k))
				}
				taken[fid] = true
				reads := uniq(append(c.condReads(src, names), popReads(code)...))
				f := newD("id", fid, "text", cond.text, "result", "?")
				if reAnswer.Search(src) != nil {
					f.Set("answer", true)
				}
				if len(reads) > 0 {
					f.Set("reads", reads)
				}
				spread(f, code)
				out = append(out, f)
				ph.Set("forks", append(jlist(must(ph, "forks")), fid))
			}
		}
	}
	return out
}

// branchForks – _branch_forks: проверки внутри веток развилок, которых сценарий не записал решением, – развилками по
// коду (исход «?»); их ветки – так же. whereOf – процедура места новой развилки. → новые развилки.
func (c *lctx) branchForks(eid string, forks []any, names *py.Dict[string, string], whereOf *py.Dict[string, any]) []any {
	have, taken := haveOf(forks)
	var out, todo []any
	for _, f := range forks {
		if rdOf(f) != nil && jget(f, "_rng") != nil {
			todo = append(todo, f)
		}
	}
	for len(todo) > 0 {
		q := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		rd := rdOf(q)
		for _, rng := range []*[2]int{rngOf(q, "yes"), rngOf(q, "no")} {
			k := 1
			if rng != nil {
				k = rng[0]
			}
			for rng != nil && k <= rng[1] {
				var blk *Block
				if reIfHead.Match(at(rd.Code, k-1)) != nil {
					blk = IfBlock(rd.Lines, k, rd.Code)
				}
				if blk == nil {
					k++
					continue
				}
				var f D
				if !have[siteKey{rd, k}] {
					have[siteKey{rd, k}] = true
					src := py.Strip(at(rd.Lines, k-1))
					local := localTitles(rd, k)
					cond, ok := ConditionText(src, mergeNames(names, local), false, c.et)
					proc := rd.ProcAt(k)
					where := jget(q, "_where")
					if !truthy(where) {
						where = strOrNil(proc)
					}
					code := newD()
					if ok {
						code = c.forkBranches(eid, newD("where", where, "line", int64(k), "src", src, "_result", "?"),
							cond.invert, nil, local)
					}
					if code.Len() > 0 && rdOf(code) == rd && says(code) {
						fid := eid + "#fork." + key8(cond.text)
						if taken[fid] {
							fid = eid + "#fork." + key8(cond.text, int64(k))
						}
						taken[fid] = true
						reads := uniq(append(c.condReads(src, names), popReads(code)...))
						f = newD("id", fid, "text", cond.text, "result", "?")
						if truthy(jget(q, "maybe")) {
							f.Set("maybe", true)
						}
						if len(reads) > 0 {
							f.Set("reads", reads)
						}
						spread(f, code)
						f.Set("_where", where)
						whereOf.Set(fid, strOrNil(proc))
						out = append(out, f)
						todo = append(todo, f)
					}
				}
				// развилка – её ветки разберёт она сама; не развилка – вложенное смотрим дальше
				if f != nil {
					end := blk.Then
					if blk.Other != nil {
						end = *blk.Other
					}
					k = end[1] + 2
				} else {
					k++
				}
			}
		}
	}
	return out
}

type upHit struct {
	k              int
	inThen, unsure bool
}

// pathForks – _path_forks: условия пути к развилке сценария, которых сценарий не записал решением, – развилками по
// коду: исход – ветка, где лежит путь; процедуру на пути зовут из нескольких мест – «?». → новые развилки.
func (c *lctx) pathForks(eid string, forks []any, names *py.Dict[string, string], whereOf *py.Dict[string, any]) []any {
	have, taken := haveOf(forks)
	var out []any
	sites := func(rd *Reader, proc string) []int {
		var found []int
		for x, s := range rd.Procs.All() {
			if x == proc {
				continue
			}
			for ln := s.a + 1; ln < s.b; ln++ {
				for _, cl := range reCallName.FindAll(at(rd.Code, ln-1)) {
					if py.Lower(cl) == proc {
						found = append(found, ln)
						break
					}
				}
			}
		}
		return found
	}
	var up func(rd *Reader, line, depth int, unsure bool, seen map[string]bool, out *[]upHit)
	up = func(rd *Reader, line, depth int, unsure bool, seen map[string]bool, out *[]upHit) {
		proc := rd.ProcAt(line)
		if proc == "" || seen[proc] {
			return
		}
		s, _ := rd.Procs.Get(proc)
		for k := s.a + 1; k < line; k++ {
			if reIfHead.Match(at(rd.Code, k-1)) == nil {
				continue
			}
			blk := IfBlock(rd.Lines, k, rd.Code)
			if blk == nil {
				continue
			}
			then, other := blk.Then, blk.Other
			if then[0] <= line && line <= then[1] {
				*out = append(*out, upHit{k, true, unsure})
			} else if other != nil && other[0] <= line && line <= other[1] {
				*out = append(*out, upHit{k, false, unsure})
			}
		}
		if depth < 4 {
			calls := sites(rd, proc)
			next := map[string]bool{proc: true}
			for p := range seen {
				next[p] = true
			}
			for _, ln := range calls {
				up(rd, ln, depth+1, unsure || len(calls) > 1, next, out)
			}
		}
	}
	var qs []any
	for _, f := range forks {
		if rdOf(f) != nil && fLine(f) != 0 {
			qs = append(qs, f)
		}
	}
	for _, q := range qs {
		rd := rdOf(q)
		var hits []upHit
		up(rd, fLine(q), 0, false, map[string]bool{}, &hits)
		for _, h := range hits {
			k := h.k
			if have[siteKey{rd, k}] {
				continue
			}
			have[siteKey{rd, k}] = true
			src := py.Strip(at(rd.Lines, k-1))
			local := localTitles(rd, k)
			cond, ok := ConditionText(src, mergeNames(names, local), false, c.et)
			if !ok {
				continue
			}
			var res string
			switch {
			case h.unsure:
				res = "?"
			case cond.invert:
				res = map[bool]string{true: "нет", false: "да"}[h.inThen]
			default:
				res = map[bool]string{true: "да", false: "нет"}[h.inThen]
			}
			code := c.forkBranches(eid, newD("where", jget(q, "_where"), "line", int64(k), "src", src, "_result", res),
				cond.invert, nil, local)
			if code.Len() == 0 || rdOf(code) != rd {
				continue
			}
			fid := eid + "#fork." + key8(cond.text)
			if taken[fid] {
				fid = eid + "#fork." + key8(cond.text, int64(k))
			}
			taken[fid] = true
			reads := uniq(append(c.condReads(src, names), popReads(code)...))
			fact, other, hasFact := facts(cond.text, res)
			f := newD("id", fid, "text", cond.text, "result", res)
			if truthy(jget(q, "maybe")) {
				f.Set("maybe", true)
			}
			if len(reads) > 0 {
				f.Set("reads", reads)
			}
			if hasFact && fact != "" {
				f.Set("fact", fact)
				f.Set("other", other)
			}
			spread(f, code)
			f.Set("_where", jget(q, "_where"))
			out = append(out, f)
			whereOf.Set(fid, strOrNil(rd.ProcAt(k)))
		}
	}
	return out
}

func parentFork(x any) any { return jget(orDict(jget(x, "parent")), "fork") }

// mergeTwins – _merge_twins: одна проверка дважды подряд (сервер и клиент в соседних строках) – одна развилка.
func mergeTwins(forks []any, dfr []any) []any {
	by := map[string]D{}
	for _, f := range forks {
		by[pyStr(must(f, "id"))] = f.(D)
	}
	phaseOf := map[string]any{}
	for _, ph := range dfr {
		for _, fid := range jlist(orList(jget(ph, "forks"))) {
			phaseOf[pyStr(fid)] = ph
		}
	}
	type placeT struct{ fork, branch, phase string }
	place := func(f any) placeT {
		p := orDict(jget(f, "parent"))
		var ph any = canon0
		if x, ok := phaseOf[pyStr(must(f, "id"))]; ok && truthy(x) {
			ph = x
		}
		return placeT{jtextOf(jget(p, "fork")), jtextOf(jget(p, "branch")), jtextOf(jget(ph, "id"))}
	}
	within := func(f any, a, b int) bool { x := atOf(f); return a < x && x < b }
	between := func(f1, f2 D) bool {
		a, b := atOf(f1), atOf(f2)
		p1 := place(f1)
		for _, q := range forks {
			if q.(D) != f1 && q.(D) != f2 && place(q) == p1 && within(q, a, b) {
				return true
			}
		}
		pp := orDict(jget(f1, "parent"))
		pf, pb := jget(pp, "fork"), jget(pp, "branch")
		var effects []any
		if truthy(pf) {
			effects = jlist(orList(jget(orDict(jget(by[pyStr(pf)], pyStr(pb))), "effects")))
		} else {
			var ph any
			if x, ok := phaseOf[pyStr(must(f1, "id"))]; ok && truthy(x) {
				ph = jget(x, "id")
			}
			for _, x := range dfr {
				if pyEq(must(x, "id"), ph) {
					effects = jlist(orList(jget(x, "effects")))
					break
				}
			}
		}
		for _, e := range effects {
			if !truthy(jget(e, "in")) && within(e, a, b) {
				return true
			}
		}
		for _, x := range dfr {
			if pyEq(parentFork(x), pf) && within(x, a, b) {
				return true
			}
		}
		return false
	}
	changes := func(f D) map[string]bool {
		out := map[string]bool{}
		todo := []D{f}
		for len(todo) > 0 {
			q := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			for _, b := range []string{"yes", "no"} {
				for _, e := range jlist(orList(jget(orDict(jget(q, b)), "effects"))) {
					out[jtextOf(jget(e, "node"))] = true
				}
			}
			for _, x := range forks {
				if pyEq(parentFork(x), must(q, "id")) {
					todo = append(todo, x.(D))
				}
			}
		}
		return out
	}
	// whole – условие целиком: словами или строками кода; только начало («...») – не сравнить (ok=false).
	whole := func(f D) (string, bool) {
		if full := jget(f, "full"); truthy(full) || truthy(jget(f, "cond")) {
			if truthy(full) {
				return "s" + jtextOf(full), true
			}
			return "t" + jtextOf(must(f, "cond")), true
		}
		t := pyStr(must(f, "text"))
		if strings.HasSuffix(t, "\u2026") {
			return "", false
		}
		return "s" + jtextOf(t), true
	}
	gone := map[string]bool{}
	for _, x := range forks {
		f1 := x.(D)
		id1 := pyStr(must(f1, "id"))
		if gone[id1] {
			continue
		}
		var cands []D
		p1 := place(f1)
		for _, y := range forks {
			q := y.(D)
			if q != f1 && !gone[pyStr(must(q, "id"))] && place(q) == p1 && atOf(q) > atOf(f1) {
				cands = append(cands, q)
			}
		}
		slices.SortStableFunc(cands, func(a, b D) int { return atOf(a) - atOf(b) })
		for _, f2 := range cands[:min(1, len(cands))] {
			w2, ok2 := whole(f2)
			w1, ok1 := whole(f1)
			if !ok2 || ok1 != ok2 || w1 != w2 || !pyEq(must(f2, "result"), must(f1, "result")) || between(f1, f2) {
				continue
			}
			ch, clash := changes(f1), false
			for _, r := range jlist(orList(jget(f2, "reads"))) {
				if ch[jtextOf(r)] {
					clash = true
				}
			}
			if clash {
				continue
			}
			for _, b := range []string{"yes", "no"} {
				b1, b2 := jget(f1, b), jget(f2, b)
				if !truthy(b2) {
					continue
				}
				if !truthy(b1) {
					f1.Set(b, b2)
					continue
				}
				setKey(b1, "effects", append(slices.Clone(jlist(orList(jget(b1, "effects")))), jlist(orList(jget(b2, "effects")))...))
				code := slices.Clone(jlist(orList(jget(b1, "code"))))
				if truthy(jget(b1, "code")) && truthy(jget(b2, "code")) {
					code = append(code, "\u2026")
				}
				setKey(b1, "code", append(code, jlist(orList(jget(b2, "code")))...))
				setKey(b1, "empty", truthy(jget(b1, "empty")) && truthy(jget(b2, "empty")))
			}
			f1.Set("reads", uniq(append(slices.Clone(jlist(orList(jget(f1, "reads")))), jlist(orList(jget(f2, "reads")))...)))
			if !truthy(jget(f2, "maybe")) {
				f1.Delete("maybe")
			}
			id2 := must(f2, "id")
			for _, q := range forks {
				if pyEq(parentFork(q), id2) {
					setKey(must(q, "parent"), "fork", must(f1, "id"))
				}
				for _, b := range []string{"yes", "no"} {
					for _, e := range jlist(orList(jget(orDict(jget(q, b)), "effects"))) {
						if pyEq(jget(e, "in"), id2) {
							setKey(e, "in", must(f1, "id"))
						}
					}
				}
			}
			for _, y := range dfr {
				ph := y.(D)
				if pyEq(parentFork(ph), id2) {
					setKey(must(ph, "parent"), "fork", must(f1, "id"))
				}
				var keep []any
				for _, fid := range jlist(orList(jget(ph, "forks"))) {
					if !pyEq(fid, id2) {
						keep = append(keep, fid)
					}
				}
				if keep == nil {
					keep = []any{}
				}
				ph.Set("forks", keep)
				for _, e := range jlist(orList(jget(ph, "effects"))) {
					if pyEq(jget(e, "in"), id2) {
						setKey(e, "in", must(f1, "id"))
					}
				}
			}
			gone[pyStr(id2)] = true
		}
	}
	var out []any
	for _, f := range forks {
		if !gone[pyStr(must(f, "id"))] {
			out = append(out, f)
		}
	}
	return out
}

// canon0 – {} (словарь без ключей) для (x or {}).get(...).
var canon0 = newD()

// uses – _uses: ход «Вычисляет «...»» ветки: значение читает условие ниже – for: id развилки этого условия.
func uses(forks []any) {
	at := map[siteKey]any{}
	for _, f := range forks {
		if rdOf(f) != nil && fLine(f) != 0 {
			at[siteKey{rdOf(f), fLine(f)}] = must(f, "id")
		}
	}
	for _, f := range forks {
		for _, b := range []string{"yes", "no"} {
			for _, e := range jlist(orList(jget(orDict(jget(f, b)), "effects"))) {
				use, _ := jget(e, "use").(int64)
				e.(D).Delete("use")
				if use == 0 {
					continue
				}
				if id, ok := at[siteKey{rdOf(f), int(use)}]; ok && !pyEq(id, must(f, "id")) {
					setKey(e, "for", id)
				}
			}
		}
	}
}

// dropBare – _drop_bare: развилка, о которой по коду нечего сказать, – не на диаграмму; снятая – и из этапов.
func dropBare(forks []any, dfr []any) []any {
	for {
		held := map[string]bool{}
		for _, f := range forks {
			held[jtextOf(parentFork(f))] = true
		}
		for _, ph := range dfr {
			held[jtextOf(parentFork(ph))] = true
		}
		bare := map[string]bool{}
		for _, f := range forks {
			id := must(f, "id")
			if held[jtextOf(id)] {
				continue
			}
			empty := true
			for _, b := range []string{"yes", "no"} {
				if truthy(jget(orDict(jget(f, b)), "effects")) {
					empty = false
				}
			}
			if empty {
				bare[pyStr(id)] = true
			}
		}
		if len(bare) == 0 {
			return forks
		}
		var keep []any
		for _, f := range forks {
			if !bare[pyStr(must(f, "id"))] {
				keep = append(keep, f)
			}
		}
		forks = keep
		for _, ph := range dfr {
			var fs []any
			for _, x := range jlist(orList(jget(ph, "forks"))) {
				if !bare[pyStr(x)] {
					fs = append(fs, x)
				}
			}
			if fs == nil {
				fs = []any{}
			}
			setKey(ph, "forks", fs)
		}
	}
}

type cand struct {
	fid string
	b   string
	at  int
}

// nest – _nest: вложенность логики шага по коду: parent {fork, branch}, at – строка в ветке родителя; ход ветки во
// вложенной развилке – in; этап отложенной записи – в ветке развилки, где вызван диалог. Служебное убирается.
func nest(forks []any, dfr []any) {
	by := map[string]D{}
	for _, f := range forks {
		by[pyStr(must(f, "id"))] = f.(D)
	}
	holds := func(f any, b string, line int, rd *Reader) int {
		if rdOf(f) != rd {
			return 0
		}
		rng := rngOf(f, b)
		if rng == nil {
			return 0
		}
		return rdOf(f).Reach(rng, line)
	}
	inner := func(cs []cand, of map[string][]cand) cand {
		ids := map[string]bool{}
		for _, c := range cs {
			ids[c.fid] = true
		}
		best, bestN := cs[0], -1
		for _, c := range cs {
			n := 0
			for _, x := range of[c.fid] {
				if ids[x.fid] {
					n++
				}
			}
			if n > bestN {
				best, bestN = c, n
			}
		}
		return best
	}
	cands := map[string][]cand{}
	for _, q := range forks {
		if rdOf(q) == nil {
			continue
		}
		var cs []cand
		for _, f := range forks {
			if f == q {
				continue
			}
			for _, b := range []string{"yes", "no"} {
				if at := holds(f, b, fLine(q), rdOf(q)); at != 0 {
					cs = append(cs, cand{pyStr(must(f, "id")), b, at})
				}
			}
		}
		cands[pyStr(must(q, "id"))] = cs
	}
	for _, q := range forks {
		if cs := cands[pyStr(must(q, "id"))]; len(cs) > 0 {
			c := inner(cs, cands)
			setKey(q, "parent", newD("fork", c.fid, "branch", c.b))
			setKey(q, "at", int64(c.at))
		}
	}
	// рекурсия процедур дала цикл – связь рвётся
	for _, q := range forks {
		seen := map[string]bool{pyStr(must(q, "id")): true}
		cur := q.(D)
		for truthy(jget(cur, "parent")) {
			nxt, ok := by[pyStr(must(must(cur, "parent"), "fork"))]
			if !ok || seen[pyStr(must(nxt, "id"))] {
				cur.Delete("parent")
				break
			}
			seen[pyStr(must(nxt, "id"))] = true
			cur = nxt
		}
	}
	depth := map[string]int{}
	var dep func(f D) int
	dep = func(f D) int {
		id := pyStr(must(f, "id"))
		if d, ok := depth[id]; ok {
			return d
		}
		d := 0
		if p := jget(f, "parent"); truthy(p) {
			d = dep(by[pyStr(must(p, "fork"))]) + 1
		}
		depth[id] = d
		return d
	}
	kids := map[string][]D{}
	for _, q := range forks {
		if p := jget(q, "parent"); truthy(p) {
			k := pyStr(must(p, "fork"))
			kids[k] = append(kids[k], q.(D))
		}
	}
	var below func(f D) []D
	below = func(f D) []D {
		var out []D
		for _, k := range kids[pyStr(must(f, "id"))] {
			out = append(out, k)
			out = append(out, below(k)...)
		}
		return out
	}
	mark := func(effects any, among []D) {
		for _, e := range jlist(orList(effects)) {
			ls := jlist(orList(jget(e, "lines")))
			var hit []D
			for _, q := range among {
				for _, b := range []string{"yes", "no"} {
					r := rngOf(q, b)
					if r == nil {
						continue
					}
					for _, ln := range ls {
						if n := lineOf(ln); r[0] <= n && n <= r[1] {
							hit = append(hit, q)
							break
						}
					}
				}
			}
			if len(hit) > 0 {
				best := hit[0]
				for _, q := range hit[1:] {
					if dep(q) > dep(best) {
						best = q
					}
				}
				setKey(e, "in", must(best, "id"))
			}
		}
	}
	for _, f := range forks {
		var sub []D
		for _, q := range below(f.(D)) {
			if rdOf(q) == rdOf(f) {
				sub = append(sub, q)
			}
		}
		for _, b := range []string{"yes", "no"} {
			mark(jget(orDict(jget(f, b)), "effects"), sub)
		}
	}
	for i, x := range dfr {
		ph := x.(D)
		rd, _ := jget(ph, "_rd").(*Reader)
		switch {
		case isStr(must(ph, "kind"), "after"):
			var own []D
			for _, fid := range jlist(must(ph, "forks")) {
				if f, ok := by[pyStr(fid)]; ok && rdOf(f) == rd {
					own = append(own, f)
				}
			}
			mark(jget(ph, "effects"), own)
			rng, _ := jget(ph, "_rng").(*[2]int)
			for _, q := range own {
				if !truthy(jget(q, "parent")) && rng != nil {
					at := rd.Reach(rng, fLine(q))
					if at == 0 {
						at = fLine(q)
					}
					q.Set("at", int64(at))
				}
			}
		case isStr(must(ph, "kind"), "ask") && rd != nil:
			var cs []cand
			pat, _ := jget(ph, "_at").(int)
			for _, f := range forks {
				for _, b := range []string{"yes", "no"} {
					if at := holds(f, b, pat, rd); at != 0 {
						cs = append(cs, cand{pyStr(must(f, "id")), b, at})
					}
				}
			}
			if len(cs) > 0 {
				c := inner(cs, cands)
				ph.Set("parent", newD("fork", c.fid, "branch", c.b))
				ph.Set("at", int64(c.at))
				if i+1 < len(dfr) {
					if nxt := dfr[i+1].(D); isStr(must(nxt, "kind"), "after") {
						nxt.Set("parent", copyD(must(ph, "parent")))
						nxt.Set("at", int64(c.at))
					}
				}
			}
		}
	}
	// служебное – из ответа
	cleanEffects := func(effects any, dropUse bool) {
		for _, e := range jlist(orList(effects)) {
			d := e.(D)
			if ls := jget(d, "lines"); truthy(ls) {
				d.Set("at", jlist(ls)[0])
			}
			d.Delete("lines")
			if dropUse {
				d.Delete("use")
			}
		}
	}
	for _, x := range forks {
		f := x.(D)
		if !truthy(jget(f, "at")) && fLine(f) != 0 {
			f.Set("at", int64(fLine(f)))
		}
		for _, k := range []string{"_rd", "_line", "_rng", "_where", "_invert"} {
			f.Delete(k)
		}
		for _, b := range []string{"yes", "no"} {
			cleanEffects(jget(orDict(jget(f, b)), "effects"), false)
		}
	}
	for _, x := range dfr {
		ph := x.(D)
		for _, k := range []string{"_rd", "_at", "_rng"} {
			ph.Delete(k)
		}
		cleanEffects(jget(ph, "effects"), true)
	}
}

// assumeMark – (id развилки, id шага, текст, on) допущения на диаграмме.
type assumeMark struct {
	fid, eid, text string
	on             bool
}

type placeKey struct {
	module, proc string
	line         int64
}

// assumed – _assumed: развилки, условие которых решило допущение: отметка assume, исход «?» – по допущению.
func assumed(forks []any, places map[placeKey]any, eid string) *py.Dict[string, assumeMark] {
	out := py.NewDict[string, assumeMark]()
	for _, x := range forks {
		f := x.(D)
		rd, line := rdOf(f), fLine(f)
		if rd == nil || line == 0 {
			continue
		}
		where := strOr(jget(f, "_where"))
		module := "модуль формы"
		if strings.Contains(where, ".") {
			module = where[:strings.LastIndex(where, ".")]
		}
		a, ok := places[placeKey{py.Lower(module), py.Lower(rd.ProcAt(line)), int64(line)}]
		if !ok || !truthy(a) {
			continue
		}
		on := !truthy(jget(f, "_invert"))
		code := isStr(jget(a, "value"), "Истина")
		as := newD("key", must(a, "key"), "on", on)
		if truthy(jget(a, "set")) {
			as.Set("set", true)
		}
		f.Set("assume", as)
		if isStr(jget(f, "result"), "?") {
			res := "нет"
			if code == on {
				res = "да"
			}
			f.Set("result", res)
			if fact, other, ok := facts(pyStr(must(f, "text")), res); ok && fact != "" {
				f.Set("fact", fact)
				f.Set("other", other)
			}
		}
		k := pyStr(must(a, "key"))
		if !out.Has(k) {
			out.Set(k, assumeMark{pyStr(must(f, "id")), eid, pyStr(must(f, "text")), on})
		}
	}
	return out
}

// assumeRows – _assume_rows: предположения профиля: условия своего кода объекта, решённые допущением, на шагах
// диаграммы → (строки профиля, счёт {shown, logic, service}).
func assumeRows(steps []step, marked *py.Dict[string, assumeMark], summary any, names *py.Dict[string, string],
	root string, reader func(p D, eid string) *Reader, et EnumTitle) ([]any, D) {
	var rows []any
	seen := map[string]bool{}
	asm := orDict(jget(summary, "assumptions"))
	logic := jlist(orList(jget(asm, "logic")))
	byKey := map[string]any{}
	for _, a := range logic {
		byKey[pyStr(must(a, "key"))] = a
	}
	// этап сводки и чей модуль (у формы и объекта одноимённые этапы: ПередЗаписью) → шаг диаграммы
	stageStep := py.NewDict[string, string]()
	for _, s := range steps {
		k := jtextOf(jget(s.st, "stage")) + "\x00" + map[bool]string{true: "1", false: "0"}[isStr(jget(s.st, "kind"), "форма")]
		if !stageStep.Has(k) {
			stageStep.Set(k, s.eid)
		}
	}
	setOf := func(r D, a any) D {
		if truthy(jget(a, "set")) {
			r.Set("set", true)
		}
		return r
	}
	for key, m := range marked.All() {
		a, ok := byKey[key]
		if !ok {
			py.Throw("KeyError", py.ReprStr(key))
		}
		code := isStr(jget(a, "value"), "Истина")
		v := "нет"
		if code == m.on {
			v = "да"
		}
		rows = append(rows, setOf(newD("id", root+"#assume."+key8(key), "name", key, "kind", "assume", "title", m.text,
			"value", v, "type", "bool", "choices", []any{"да", "нет"}, "on", m.on, "fork", m.fid, "step", m.eid,
			"section", "logic"), a))
		seen[key] = true
	}
	for _, a := range logic {
		key := pyStr(must(a, "key"))
		if k := jget(a, "kind"); seen[key] || !truthy(jget(a, "own")) || !(isStr(k, "если") || isStr(k, "?()")) {
			continue
		}
		where := strOr(jget(a, "where"))
		form := strings.HasPrefix(where, "модуль формы.")
		fk := map[bool]string{true: "1", false: "0"}[form]
		eid := ""
		for _, x := range jlist(orList(jget(a, "stages"))) {
			if e, ok := stageStep.Get(jtextOf(x) + "\x00" + fk); ok {
				eid = e
				break
			}
		}
		if eid == "" {
			continue
		}
		place := newD("where", strings.TrimPrefix(where, "модуль формы."), "line", jget(a, "line"), "src", jget(a, "src"))
		rd := reader(place, eid)
		local := localTitles(rd, lineOf(jget(a, "line")))
		// словами целиком не прочесть (переменная процедуры, вызов) – в профиль не идёт, такое условие – в счёте
		cond, ok := ConditionText(jget(a, "src"), mergeNames(names, local), false, et)
		if !ok {
			continue
		}
		code := isStr(jget(a, "value"), "Истина")
		v := "нет"
		if code != cond.invert {
			v = "да"
		}
		rows = append(rows, setOf(newD("id", root+"#assume."+key8(must(a, "key")), "name", must(a, "key"), "kind", "assume",
			"title", cond.text, "value", v, "type", "bool", "choices", []any{"да", "нет"}, "on", !cond.invert, "step", eid,
			"section", "logic"), a))
		seen[key] = true
	}
	service := jget(asm, "service")
	if !truthy(service) {
		service = int64(0)
	}
	if rows == nil {
		rows = []any{}
	}
	return rows, newD("shown", int64(len(rows)), "logic", int64(len(logic)), "service", service)
}

// diagramOut – _diagram: диаграмма (без служебного) и служебное: шаги, предположения профиля и счёт, имена документа,
// разбор мест в коде.
type diagramOut struct {
	out    D
	steps  []any
	assume []any
	counts D
	info   *Info
	reader func(where string, line, src any) *Reader
}

// nameInfo – _name_info: реквизиты, табличные части и опции схемы и слоя для разбора кода модуля → имя → название,
// имя → id узла, Info (имя → название, вид узла, id; колонки – Cols).
func nameInfo(schema any, s *Schema, syn *py.Dict[source.Object, string]) (*py.Dict[string, string],
	*py.Dict[string, string], *Info) {
	root := pyStr(must(schema, "root"))
	names, ids := py.NewDict[string, string](), py.NewDict[string, string]()
	info := &Info{Dict: py.NewDict[string, Name](), Cols: map[string][2]string{}, Types: map[string]string{}}
	// тип-ссылка из подписи узла («Справочник «Пользователи»») – строчными, в скобки после названия; дата, число – нет
	refType := func(n any) string {
		sub := strOr(jget(n, "sub"))
		if !strings.Contains(sub, "«") {
			return ""
		}
		return py.Lower(py.Slice(sub, 0, 1)) + py.Slice(sub, 1, py.Len(sub))
	}
	reCol := pyre.Cached(pyre.Escape(root)+`\.TabularSection\.([\wЁё]+)\.Attribute\.([\wЁё]+)`, 0)
	for _, n := range append(slices.Clone(jlist(must(schema, "nodes"))), dList(s.Nodes.Values())...) {
		kind := must(n, "kind")
		nm := jget(n, "name")
		if (isStr(kind, "attribute") || isStr(kind, "tabular")) && truthy(nm) && !pyIn(".", must(n, "name")) ||
			isStr(kind, "option") && truthy(nm) {
			name, title, id := pyStr(nm), pyStr(must(n, "title")), pyStr(must(n, "id"))
			if !names.Has(name) {
				names.Set(name, title)
			}
			if !ids.Has(name) {
				ids.Set(name, id)
			}
			if !info.Dict.Has(name) {
				info.Dict.Set(name, Name{title, pyStr(kind), id})
			}
			if t := refType(n); isStr(kind, "attribute") && t != "" {
				if _, ok := info.Types[name]; !ok {
					info.Types[name] = t
				}
			}
		}
		if m := reCol.FullMatch(pyStr(must(n, "id"))); m != nil && isStr(kind, "column") {
			k := m.Group(1) + "." + m.Group(2)
			if _, ok := info.Cols[k]; !ok {
				info.Cols[k] = [2]string{pyStr(must(n, "title")), pyStr(must(n, "id"))}
			}
			if t := refType(n); t != "" {
				if _, ok := info.Types[k]; !ok {
					info.Types[k] = t
				}
			}
		}
	}
	for o, title := range syn.All() {
		if o.Type == "FunctionalOption" {
			if !names.Has(o.Name) {
				names.Set(o.Name, title)
			}
			if !info.Dict.Has(o.Name) {
				id, _ := ids.Get(o.Name)
				info.Dict.Set(o.Name, Name{title, "option", id})
			}
		}
	}
	return names, ids, info
}

var reConstHow = pyre.MustCompile(`пусто|да|нет|«[^»]*»|-?\d+(?:\.\d+)?`, 0)

// fillHow – _fill_how: чем событие заполнило реквизит name – словами (Reader.FillHow) по присваиванию ему в процедуре,
// которую назвал журнал (where сводки: «Документ.Имя.МодульОбъекта.Процедура», у формы – «Процедура»); присваиваний с
// разным «чем», рядом – постоянное значение (какое выполнилось, не известно) или не прочесть – "" (что поставлено –
// подпись связи, значение).
func (c *lctx) fillHow(eid, name string, wheres []string) string {
	hows := map[string]bool{}
	consts := false
	for _, where := range wheres {
		if where == "платформа" || strings.Contains(name, ".") {
			continue
		}
		proc := where[strings.LastIndex(where, ".")+1:]
		rd := c.reader(eid, where, proc)
		if rd == nil {
			continue
		}
		span, ok := Procedures(rd.Lines, rd.Code).Get(py.Lower(proc))
		if !ok {
			continue
		}
		own := `(?:ЭтотОбъект\.|ThisObject\.)?`
		if rd.Form {
			own = `Объект\.`
		}
		head := pyre.Cached(`(?i)^\s*`+own+pyre.Escape(name)+`\s*=(?!=)`, 0)
		for k := span.a; k < span.b; {
			if head.Match(rd.Code[k-1]) == nil {
				k++
				continue
			}
			// оператор до «;» – может быть на нескольких строках; выражение – из текста с литералами
			end := k
			for end < span.b && !strings.Contains(rd.Code[end-1], ";") {
				end++
			}
			parts := make([]string, 0, end-k+1)
			for i := k; i <= end; i++ {
				parts = append(parts, py.Strip(rd.Text[i-1]))
			}
			expr := strings.Join(parts, " ")
			eq := strings.Index(expr, "=")
			if eq < 0 {
				py.Throw("ValueError", "substring not found")
			}
			expr = expr[eq+1:]
			if j := strings.LastIndex(expr, ";"); j >= 0 {
				expr = expr[:j]
			}
			how := rd.FillHow(name, py.Strip(expr), k)
			// постоянное значение («пусто», «да», перечисление, число) – это подпись связи, а не «чем»; и оно может
			// быть не тем присваиванием, что поставило значение (поставили в другом месте, здесь – очищают)
			isConst := how != nil && *how != "" && reConstHow.FullMatch(*how) != nil
			consts = consts || isConst
			if !isConst && how != nil {
				hows[*how] = true
			}
			k = end + 1
		}
	}
	// рядом есть присваивание постоянного значения – какое из них выполнилось, не известно: неизвестно лучше неверного
	if len(hows) == 1 && !consts {
		for h := range hows {
			return h
		}
	}
	return ""
}

// diagram – _diagram: диаграмма записи или проведения – шаги по порядку, у шага – что он делает, отказ и развилки;
// в конце – регистры движений и итог.
func diagram(repo *source.Repo, schema any, steps []step, s *Schema, states, marks D, summary any, run string,
	syn *py.Dict[source.Object, string], et EnumTitle) diagramOut {
	root := pyStr(must(schema, "root"))
	names, ids, info := nameInfo(schema, s, syn)
	count := func(cid string) any {
		n, _ := s.Nodes.Get(cid)
		var v any
		if n != nil {
			v = jget(n, "count")
		}
		if !truthy(v) {
			return int64(0)
		}
		return v
	}
	c := &lctx{repo: repo, info: info, run: run, et: et, cache: map[modKey][][]string{}, readers: map[rdKey]*Reader{}}
	var out []any
	// условия, которые решило допущение («пустая база», сводка assumptions.logic): место в коде → допущение
	places := map[placeKey]any{}
	for _, a := range jlist(orList(jget(orDict(jget(summary, "assumptions")), "logic"))) {
		w := strOr(jget(a, "where"))
		module, proc := "", w
		if i := strings.LastIndex(w, "."); i >= 0 {
			module, proc = w[:i], w[i+1:]
		}
		line, ok := intOf(jget(a, "line"))
		if !ok {
			continue // строки нет: с местом развилки не совпадёт
		}
		k := placeKey{py.Lower(module), py.Lower(proc), line}
		if _, ok := places[k]; !ok {
			places[k] = a
		}
	}
	marked := py.NewDict[string, assumeMark]()
	nodeOf := func(eid string) any {
		if n, ok := s.Nodes.Get(eid); ok && n.Len() > 0 {
			return n
		}
		for _, n := range jlist(must(schema, "nodes")) {
			if isStr(must(n, "id"), eid) {
				return n
			}
		}
		return canon0
	}
	for si, sp := range steps {
		eid, st := sp.eid, sp.st
		var forks []any
		seen := map[string]bool{}
		whereOf := py.NewDict[string, any]()
		for _, d := range jlist(orList(jget(st, "decisions"))) {
			if !truthy(jget(d, "own")) {
				continue
			}
			for _, x := range jlist(orList(jget(d, "places"))) {
				p := x
				// переменные процедуры – и в начале условия, и в нём целиком (full)
				rd := c.placeReader(eid, p)
				var local *py.Dict[string, string]
				if rd != nil {
					local = localTitles(rd, lineOf(jget(p, "line")))
				} else {
					local = py.NewDict[string, string]()
				}
				cond, ok := ConditionText(jget(p, "src"), names, false, et)
				if !ok && local.Len() > 0 {
					cond, ok = ConditionText(jget(p, "src"), mergeNames(names, local), false, et)
				}
				// развилка – место в коде: одно условие в двух местах – две развилки; одно место в решениях по разным
				// реквизитам – одна
				where, line := jget(p, "where"), jget(p, "line")
				sk := jtextOf([]any{cond.text, where, line})
				if !ok || seen[sk] {
					continue
				}
				fid := eid + "#fork." + key8(cond.text)
				if slices.ContainsFunc(forks, func(f any) bool { return isStr(must(f, "id"), fid) }) {
					fid = eid + "#fork." + key8(cond.text, where, line)
				}
				seen[sk] = true
				resSet := map[string]bool{}
				for _, r := range jlist(orList(jget(p, "results"))) {
					v := "?"
					if rs, ok := r.(string); ok && resultOf[rs] != "" {
						v = resultOf[rs]
					}
					resSet[v] = true
				}
				res := "?"
				if len(resSet) == 1 {
					for v := range resSet {
						res = v
					}
				}
				if cond.invert && res != "?" {
					res = map[string]string{"да": "нет", "нет": "да"}[res]
				}
				var reads []any
				for _, nm := range ConditionNames(jget(p, "src"), names.Has) {
					if id, ok := ids.Get(nm); ok {
						reads = append(reads, id)
					}
				}
				pr := copyD(p)
				pr.Set("_result", res)
				code := c.forkBranches(eid, pr, cond.invert, jlist(orList(jget(st, "messages"))), local)
				// длинное условие – что читает оно целиком (первая строка – раньше, по порядку)
				reads = uniq(append(reads, popReads(code)...))
				fact, other, hasFact := facts(cond.text, res)
				whereOf.Set(fid, where)
				f := newD("id", fid, "text", cond.text, "result", res)
				if truthy(jget(p, "maybe")) {
					f.Set("maybe", true)
				}
				if len(reads) > 0 {
					f.Set("reads", reads)
				}
				if hasFact && fact != "" {
					f.Set("fact", fact)
					f.Set("other", other)
				}
				spread(f, code)
				f.Set("_where", where)
				forks = append(forks, f)
			}
		}
		forks = append(forks, c.pathForks(eid, forks, names, whereOf)...)
		forks = append(forks, c.branchForks(eid, forks, names, whereOf)...)
		node := nodeOf(eid)
		// форма откладывает запись – этапами (развилки – по этапам, по порядку)
		var dfr []any
		var mark0 any // (marks.get(eid) or [None])[0]
		if mk := jget(marks, eid); truthy(mk) {
			mark0 = at1(jlist(mk), 0)
		}
		if isStr(mark0, "откладывает запись") && truthy(jget(st, "handlers")) {
			handler := pyStr(jlist(must(st, "handlers"))[0])
			if rd := c.reader(eid, handler, handler); rd != nil {
				next := ""
				if si+1 < len(steps) {
					nx := steps[si+1]
					next = strOr(jget(nodeOf(nx.eid), "title"))
					if next == "" {
						next = source.Humanize(pyStr(must(nx.st, "stage")))
					}
				}
				dfr = deferPhases(rd, handler, eid, st, whereOf, next)
				forks = append(forks, c.codeForks(eid, dfr, forks, names)...)
				if len(dfr) > 0 {
					var order []any
					for _, ph := range dfr {
						order = append(order, jlist(must(ph, "forks"))...)
					}
					var re []any
					for _, f := range forks {
						if !inEq(must(f, "id"), order) {
							re = append(re, f)
						}
					}
					for _, fid := range order {
						for _, f := range forks {
							if pyEq(must(f, "id"), fid) {
								re = append(re, f)
							}
						}
					}
					forks = re
				}
			}
		}
		uses(forks)
		for k, v := range assumed(forks, places, eid).All() {
			marked.Set(k, v)
		}
		nest(forks, dfr)
		forks = dropBare(mergeTwins(forks, dfr), dfr)
		if forks == nil {
			forks = []any{}
		}
		// сообщения шага, которых нет в ветках развилок и этапах, – ходами шага; проверка заполнения – не здесь
		var said []string
		for _, x := range append(slices.Clone(forks), dfr...) {
			for _, b := range []any{x, orDict(jget(x, "yes")), orDict(jget(x, "no"))} {
				for _, e := range jlist(orList(jget(b, "effects"))) {
					if isStr(jget(e, "kind"), "message") {
						said = append(said, strOr(jget(e, "text")))
					}
				}
			}
		}
		saidText := strings.Join(said, " ")
		var sayList []any
		for _, m := range jlist(orList(jget(st, "messages"))) {
			t := messageTitle(m)
			if t == "" || isStr(jget(m, "how"), "проверка заполнения") || strings.Contains(saidText, "«"+t+"»") {
				continue
			}
			e := newD("kind", "message", "text", sayText(m, t))
			if truthy(jget(m, "maybe")) {
				e.Set("under", true)
			}
			if !slices.ContainsFunc(sayList, func(x any) bool { return pyEq(must(x, "text"), must(e, "text")) }) {
				sayList = append(sayList, e)
			}
		}
		title := jget(node, "title")
		if !truthy(title) {
			title = source.Humanize(pyStr(must(st, "stage")))
		}
		of := "объект"
		if isStr(must(st, "kind"), "форма") {
			of = "форма"
		}
		state, ok := states.Get(eid)
		if !ok {
			state = "on"
		}
		r := newD("id", eid, "title", title, "of", of, "state", state)
		if mv, ok := marks.Get(eid); ok {
			r.Set("mark", jlist(mv)[0])
		}
		does := newD()
		for _, k := range []string{"fills", "checks", "if", "says"} {
			if v := count(eid + "#" + k); truthy(v) {
				does.Set(k, v)
			}
		}
		r.Set("does", does)
		r.Set("forks", forks)
		if len(dfr) > 0 {
			r.Set("defer", dfr)
		}
		if len(sayList) > 0 {
			r.Set("says", sayList)
		}
		out = append(out, r)
	}
	w := orDict(jget(summary, "write"))
	var end string
	switch wr := jget(w, "written"); {
	case truthy(wr) && run == "post":
		end = "проведён"
	case truthy(wr):
		end = "записан"
	case wr == false && run == "post":
		end = "не проведён"
	case wr == false:
		end = "не записан"
	default:
		end = "при некоторых данных"
	}
	regs := []any{}
	for _, e := range jlist(must(schema, "edges")) {
		if isStr(must(e, "kind"), "in") && isStr(must(e, "from"), root+"#posting") {
			regs = append(regs, must(e, "to"))
		}
	}
	logic, counts := assumeRows(steps, marked, summary, names, root, func(p D, eid string) *Reader {
		return c.placeReader(eid, p)
	}, et)
	// разбор условий мест в коде – и для «когда пишет» регистров (records)
	reader := func(where string, line, src any) *Reader {
		return c.placeReader(root, newD("where", where, "line", line, "src", src))
	}
	if out == nil {
		out = []any{}
	}
	start := "Записать"
	if run == "post" {
		start = "Провести"
	}
	d := newD("start", start, "steps", out)
	if run == "post" {
		d.Set("registers", regs)
	}
	d.Set("end", end)
	return diagramOut{out: d, steps: out, assume: logic, counts: counts, info: info, reader: reader}
}
