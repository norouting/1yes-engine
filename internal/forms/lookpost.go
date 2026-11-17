// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/look.py
//
// Сборка выжимки на сценарии (build), второй сценарий «Провести» (add_post) и третий – реакции полей записанного
// (add_react): прогон сценария – LogicRun / Prepare (canvas), построитель – lookBuilder.
package forms

import (
	"slices"
	"sort"
	"strings"

	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	lookReact      = "Изменение поля: " // приставка событий реакций в events
	lookReactStage = "Реакции полей"    // этап журнала сценария react (formcode Engine.react_fields)
)

var reactProps = []string{"видимость", "заголовок", "доступность", "толькопросмотр", "пометка"}

// LookBuild – build: сценарий формы (как LogicRun: f – base, form, data, existing, write, change) → выжимка. "post":
// true – у проводимого документа ещё второй сценарий «Провести» – только его отличия от «Записать» (LookAddPost);
// "react": true (с write) – и реакции полей записанного (LookAddReact), список – только этих полей.
func LookBuild(repoName string, f, fo D) D {
	base := without(f, "post", "react")
	ctx := Prepare(repoName, base, fo, nil)
	out := ExplainRun(ctx, nil, fo)
	journal := ctx.Journal
	look := Assemble(ctx, out, journal, base)
	if truthy(get(f, "post")) && ctx.Meta.Kind == "Document" && ctx.Meta.Posting {
		LookAddPost(look, repoName, base, fo, ctx, journal)
	}
	if truthy(get(f, "react")) && truthy(get(base, "write")) {
		var fields []any
		r := get(f, "react")
		switch r.(type) {
		case L, []any, Tuple:
			fields = items(r)
			if fields == nil {
				fields = []any{}
			}
		}
		LookAddReact(look, repoName, base, fo, fields, 0)
	}
	return look
}

// lookBlocks – _blocks: псевдокод → блоки: строка и её продолжения («↳ не исполнялось ...»).
func lookBlocks(code []string) [][]string {
	var out [][]string
	for _, line := range code {
		if strings.HasPrefix(strings.TrimLeft(line, " \t\n\r\v\f"), "↳") && len(out) > 0 {
			out[len(out)-1] = append(out[len(out)-1], line)
		} else {
			out = append(out, []string{line})
		}
	}
	return out
}

// CodeDiff – code_diff: строки псевдокода этапа, которых нет у того же этапа другого сценария (base): блок другой – он
// и строки вызовов над ним (контекст: в какой своей процедуре); одинаковые – нет.
func CodeDiff(code, base []string) []string {
	seen := map[string]int{}
	for _, b := range lookBlocks(base) {
		seen[strings.Join(b, "\n")]++
	}
	type head struct {
		ind  int
		line string
		done bool
	}
	out := []string{}
	var heads []*head
	for _, b := range lookBlocks(code) {
		ind := len(b[0]) - len(strings.TrimLeft(b[0], " "))
		for len(heads) > 0 && heads[len(heads)-1].ind >= ind {
			heads = heads[:len(heads)-1]
		}
		key := strings.Join(b, "\n")
		same := seen[key] > 0
		if same {
			seen[key]--
		} else {
			for _, h := range heads {
				if !h.done {
					out = append(out, h.line)
					h.done = true
				}
			}
			out = append(out, b...)
		}
		heads = append(heads, &head{ind, b[0], !same})
	}
	return out
}

// detailBuilder – _detail_builder: построитель части «Провести» по журналу сценария и его контексту.
func detailBuilder(ctx *ExplainCtx, journal D) *lookBuilder {
	jr := NewJournal(journal)
	cd := NewCode(jr, ctx.Src, ctx.Meta, ctx.Form, ctx.FoSyn, ctx.EnumValues, ctx.Own)
	result, foSyn := ctx.Result, ctx.FoSyn
	if !truthy(result) {
		result = newD()
	}
	if !truthy(foSyn) {
		foSyn = newD()
	}
	b := newLookBuilder(jr, cd, ctx.Meta, ctx.Form, result, foSyn, NewPaths(jr, cd, ctx.Meta, ctx.Form, ctx.FoSyn,
		ctx.EnumValues))
	b.detail = true
	return b
}

// writeEvents – данные событий записи журнала (e[2] == "write").
func writeEvents(j D) []D {
	var out []D
	for _, e := range items(get(j, "events")) {
		if evKind(e) == "write" {
			out = append(out, evData(e))
		}
	}
	return out
}

func strsOfAny(v any) []string {
	xs := items(v)
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		out = append(out, pyStr(x))
	}
	return out
}

// LookAddPost – add_post: второй сценарий – «Провести»: открыть и провести; не провёл, потому что не заполнены поля,
// которые заполняет пользователь, или в табличной части нет строк, – он заполняет поля и добавляет строку и проводит
// снова. В выжимку – только отличия от «Записать»: этапы проведения, которых при записи нет, целиком, общие с записью
// – строки, которых при записи нет (CodeDiff), под именем «Провести: этап»; итог – write.post; свои процедуры,
// которых при записи нет, – procs.
func LookAddPost(look D, repoName string, f, fo D, ctx *ExplainCtx, journal D) D {
	f0 := dcopy(f)
	f0.Set("write", "post")
	_, j0, _ := LogicRun(repoName, f0, fo)
	c0 := Prepare(repoName, f0, fo, j0)
	m, form := c0.Meta, c0.Form
	jr0 := NewJournal(j0)
	fill := Blockers(jr0, m)
	emptyTS := NoRows(jr0, m, nil)
	var first D
	rows := py.NewDict[string, D]()
	var f1 D
	var c1 *ExplainCtx
	attrSyn := func(n string) string {
		a, ok := m.Attrs.Get(n)
		if !ok {
			py.Throw("KeyError", py.ReprStr(n))
		}
		if a.Synonym != "" {
			return a.Synonym
		}
		return n
	}
	tsSyn := func(t string) string {
		x, ok := m.TS.Get(t)
		if !ok {
			py.Throw("KeyError", py.ReprStr(t))
		}
		if x.Synonym != "" {
			return x.Synonym
		}
		return t
	}
	if len(fill) > 0 || len(emptyTS) > 0 {
		w0 := writeEvents(j0)
		var written, why any
		if len(w0) > 0 {
			written, why = idx(w0[len(w0)-1], "written"), get(w0[len(w0)-1], "why")
		}
		nf := newL()
		for _, n := range fill {
			nf.Append(attrSyn(n))
		}
		first = newD("written", written, "why", why, "not_filled", nf)
		if len(emptyTS) > 0 {
			nr := newL()
			for _, t := range emptyTS {
				nr.Append(tsSyn(t))
			}
			first.Set("no_rows", nr)
		}
		// что 1С проверит при проведении (после исключений кода) – итог проверки у «Записать»
		var pw []any
		for _, e := range items(get(orD(journal), "events")) {
			if evKind(e) == "write" {
				pw = append(pw, get(evData(e), "posting"))
			}
		}
		var checked []string
		if len(pw) > 0 && truthy(pw[len(pw)-1]) && truthy(get(pw[len(pw)-1], "sure")) {
			checked = strsOfAny(idx(pw[len(pw)-1], "checked"))
		}
		for _, t := range emptyTS {
			rows.Set(t, RowInput(m, form, t, checked))
		}
		ch := newL(items(get(f, "change"))...)
		for _, n := range fill {
			ch.Append(newL(n, "заполнено"))
		}
		for t, r := range rows.All() {
			ch.Append(newL(t, r))
		}
		f1 = dcopy(f0)
		f1.Set("change", ch)
		c1 = Prepare(repoName, f1, fo, nil)
	} else {
		f1, c1 = f0, c0
	}
	b := detailBuilder(c1, c1.Journal)
	jr, j1 := b.jr, c1.Journal
	post := Posting(jr)
	evs := b.stageEvents(post)
	postSorted := PostingSorted(jr)
	type twin struct {
		si int
		e  D
	}
	written := map[[2]string]twin{}
	var ba *lookBuilder
	if ctx != nil && journal != nil {
		ba = detailBuilder(ctx, journal)
		sts := items(idx(journal, "stages"))
		wst := map[int]bool{}
		var wsorted []int
		for i, s := range sts {
			if p := get(s, "parent"); p != nil && pyEq(idx(at(sts, jint(p)), "name"), "Запись") {
				wst[i] = true
				wsorted = append(wsorted, i)
			}
		}
		for k, e := range ba.stageEvents(wst) {
			if k >= len(wsorted) {
				break
			}
			ed := asD(e)
			written[[2]string{pyStr(idx(ed, "stage")), pyStr(idx(ed, "kind"))}] = twin{wsorted[k], ed}
		}
	}
	type place struct {
		pos, si, twin int
		hasTwin       bool
	}
	var added []any
	var placed []place
	atPos := asL(idx(look, "events")).Len() + 1 // первое событие проведения – после заглушки этапа «Проведение»
	j1st := items(idx(j1, "stages"))
	for k, ev := range evs {
		if k >= len(postSorted) {
			break
		}
		i, e := postSorted[k], asD(ev)
		if pyEq(idx(e, "stage"), "Проведение") {
			continue
		}
		rec := dcopy(e)
		rec.Set("stage", lookPost+pyStr(idx(e, "stage")))
		if !pyEq(get(e, "of"), "Проведение") {
			rec.Set("of", lookPost+pyStr(idx(e, "of")))
		} else {
			rec.Set("of", "Проведение")
		}
		var tw twin
		hasTwin := false
		if pyEq(get(e, "of"), "Проведение") || strings.HasPrefix(pyStr(idx(at(j1st, jint(idx(at(j1st, i), "parent"))),
			"name")), "Обработчик ожидания") {
			tw, hasTwin = written[[2]string{pyStr(idx(e, "stage")), pyStr(idx(e, "kind"))}]
		}
		if hasTwin {
			diff := CodeDiff(strsOfAny(get(e, "code")), strsOfAny(get(tw.e, "code")))
			rec.Set("code", strs(diff))
			if len(diff) > 0 {
				rec.Set("as_write", "строки, которых нет при «Записать»; остальное – как при «Записать»")
			} else {
				rec.Set("as_write", "как при «Записать»")
			}
		}
		if !truthy(get(rec, "code")) {
			rec.Delete("code")
		}
		placed = append(placed, place{atPos + len(added), i, tw.si, hasTwin})
		added = append(added, rec)
	}
	ev := asL(idx(look, "events"))
	ev.Append(newD("stage", "Проведение", "kind", "платформа", "handlers", newL()))
	ev.Append(added...)
	lp := asD(idx(look, "procs"))
	var newProcs []string
	for _, n := range b.procs.Keys() {
		if !lp.Has(n) {
			newProcs = append(newProcs, n)
		}
	}
	for _, n := range newProcs {
		l := newL()
		for _, c := range items(idx(b.procs, n)) {
			x := dcopy(asD(c))
			x.Set("stage", lookPost+pyStr(idx(c, "stage")))
			l.Append(x)
		}
		lp.Set(n, l)
	}
	// ссылки частей «Провести»
	have := lookHave(look)
	refs := setdefaultD(look, "refs")
	for _, p := range placed {
		var got []lref
		for r := range b.refs[lpart{"event", itoa(p.si)}] {
			got = append(got, r)
		}
		if p.hasTwin {
			if !truthy(get(at(idx(look, "events"), p.pos), "code")) {
				continue
			}
			var baseRefs map[lref]bool
			if ba != nil {
				baseRefs = ba.refs[lpart{"event", itoa(p.twin)}]
			}
			var keep []lref
			for _, r := range got {
				if r.kind == "mode" || !baseRefs[r] {
					keep = append(keep, r)
				}
			}
			got = keep
		}
		if rec := refsRec(got, "event", itoa(p.pos), have); rec.Len() > 0 {
			refs.Set("event:"+itoa(p.pos), rec)
		}
	}
	for _, n := range newProcs {
		var got []lref
		for r := range b.refs[lpart{"proc", n}] {
			got = append(got, r)
		}
		if rec := refsRec(got, "proc", n, have); rec.Len() > 0 {
			refs.Set("proc:"+n, rec)
		}
	}
	postDecides(look, c1, j1, post)
	w1 := writeEvents(j1)
	var wr any
	if len(w1) > 0 {
		wr = idx(w1[len(w1)-1], "written")
	}
	var res string
	switch {
	case wr == true:
		res = "проведён"
	case wr == false:
		res = "не проведён"
	case wr == nil:
		res = "зависит от данных"
	default:
		py.Throw("KeyError", pyRepr(wr))
	}
	after := postAfter(b, j1, post)
	pd := newD()
	r := res
	if len(w1) > 0 && truthy(get(w1[len(w1)-1], "why")) {
		r += " – " + pyStr(idx(w1[len(w1)-1], "why"))
	}
	pd.Set("result", r)
	if res != "не проведён" {
		pd.Set("posted", "проведённый документ платформа записывает с «Проведен» = Истина (в ПриЗаписи и дальше)")
	}
	if first != nil {
		pd.Set("first_try", first)
	}
	if after.Len() > 0 {
		pd.Set("after_write", after)
	}
	pd.Set("movements", "движения регистров при проведении исполнитель не ведёт – неизвестны")
	w := dcopy(orD(get(look, "write")))
	w.Set("post", pd)
	look.Set("write", w)
	var syn []string
	for _, n := range fill {
		syn = append(syn, attrSyn(n))
	}
	colSay := func(t, c string, v any) string {
		s := c
		if x, ok := m.TS.Get(t); ok && x.Cols != nil {
			if a, ok := x.Cols.Get(c); ok && a != nil && a.Synonym != "" {
				s = a.Synonym
			}
		}
		if _, isStr := v.(string); !isStr {
			return "«" + s + "» = " + pyStr(v)
		}
		return "«" + s + "»"
	}
	var why, did []string
	if len(fill) > 0 {
		var q []string
		for _, x := range syn {
			q = append(q, "«"+x+"»")
		}
		why = append(why, "не заполнены "+strings.Join(q, ", "))
		did = append(did, "их заполняет (значения неизвестны, ПриИзменении полей исполнились)")
	}
	for _, t := range emptyTS {
		why = append(why, "нет строк в «"+tsSyn(t)+"»")
	}
	for t, rr := range rows.All() {
		s := "добавляет строку «" + tsSyn(t) + "»"
		if rr.Len() > 0 {
			var cs []string
			for c, v := range rr.All() {
				cs = append(cs, colSay(t, c, v))
			}
			s += " и вводит в ней то, что 1С проверит в строке, и количество: " + strings.Join(cs, ", ") +
				" (что форма уже заполнила при вводе предыдущих, не вводит; значения неизвестны, ПриИзменении колонок " +
				"исполнились)"
		}
		did = append(did, s)
	}
	text := "второй сценарий – «Провести» (РежимЗаписи = Проведение) после открытия; в выжимке – только его отличия от " +
		"«Записать»: этапы «Провести: \u2026» и write.post"
	if len(why) > 0 {
		text += "; пустой документ 1С не проводит (" + strings.Join(why, "; ") + ") – перед «Провести» пользователь " +
			strings.Join(did, "; ")
	}
	asD(idx(look, "scenario")).Set("post", text)
	return look
}

// postDecides – post_decides: решения опций в этапах «Провести» – в часть опции: этап – «Провести: ...»; решение,
// которое уже есть у опции (то же место и условие), не повторяется.
func postDecides(look D, ctx *ExplainCtx, journal D, post map[int]bool) {
	jf := dcopy(journal)
	evs, via := newL(), newL()
	for _, e := range items(idx(journal, "events")) {
		if post[evStage(e)] {
			evs.Append(e)
		}
	}
	for _, e := range items(get(journal, "via_dec")) {
		if post[jint(at(e, 1))] {
			via.Append(e)
		}
	}
	jf.Set("events", evs)
	jf.Set("via_dec", via)
	bf := detailBuilder(ctx, jf)
	opts := asD(idx(look, "options"))
	for n, o := range bf.options().All() {
		pv, ok := opts.Get(n)
		if !ok || pv == nil || !truthy(get(o, "decides")) {
			continue
		}
		part := asD(pv)
		have := map[string]bool{}
		for _, x := range items(get(part, "decides")) {
			have[keyOf(newL(get(x, "where"), get(x, "if")))] = true
		}
		var nw []any
		for _, x := range items(idx(o, "decides")) {
			if have[keyOf(newL(get(x, "where"), get(x, "if")))] {
				continue
			}
			y := dcopy(asD(x))
			var ss []string
			for _, s := range strings.Split(pyStr(or(get(x, "stage"), "")), ", ") {
				ss = append(ss, lookPost+s)
			}
			y.Set("stage", strings.Join(ss, ", "))
			nw = append(nw, y)
		}
		room := max(0, listMax-len(items(get(part, "decides"))))
		if len(nw) > 0 {
			d := newL(items(get(part, "decides"))...)
			d.Append(nw[:min(room, len(nw))]...)
			part.Set("decides", d)
			if len(nw) > room {
				more := 0
				if v := get(part, "decides_more"); truthy(v) {
					more = jint(v)
				}
				part.Set("decides_more", more+len(nw)-room)
			}
		}
	}
}

// lookAt – _at: место события для changed: процедура и строка, у библиотеки – и место вызова из своего кода.
func lookAt(b *lookBuilder, e any) D {
	p := b.place(evCall(e), evLine(e))
	out := newD()
	for k, v := range p.All() {
		if k == "where" || k == "called_from" {
			out.Set(k, v)
		}
	}
	return out
}

// postAfter – post_after: что пользователь видит после записи при проведении: сообщения и оповещения этапов
// ПослеЗаписиНаСервере и ПослеЗаписи (не журнал регистрации).
func postAfter(b *lookBuilder, journal D, post map[int]bool) L {
	sts := items(idx(journal, "stages"))
	out := newL()
	for _, e := range items(idx(journal, "events")) {
		if evKind(e) != "message" || !post[evStage(e)] || logWrite(e) || !b.live(evCall(e)) {
			continue
		}
		if n := pyStr(idx(at(sts, evStage(e)), "name")); n != "ПослеЗаписиНаСервере" && n != "ПослеЗаписи" {
			continue
		}
		d := evData(e)
		text := or(or(get(d, "text"), get(d, "tpl")), "текст собирает код")
		rec := newD("text", text)
		for k, v := range lookAt(b, e).All() {
			rec.Set(k, v)
		}
		if b.isMaybe(e) {
			rec.Set("when", strings.Trim(py.Strip(b.maybeMark(e, 0, false)), "()"))
		}
		dup := false
		for _, x := range items(out) {
			if pyEq(x, rec) {
				dup = true
				break
			}
		}
		if !dup {
			out.Append(rec)
		}
	}
	return out
}

// ---------- реакции полей ----------

type ofName struct{ of, name string }

// reactBefore – _react_before: реквизиты до реакций (после записи): последнее присваивание или чтение до этапа top.
func reactBefore(j D, top int) map[ofName]any {
	calls := ints(idx(idx(j, "calls"), "stage"))
	type cv struct {
		call int
		v    any
	}
	last := map[ofName]cv{}
	for _, r := range items(get(j, "reads")) {
		var of string
		switch pyStr(at(r, 1)) {
		case "attr":
			of = "объект"
		case "fattr":
			of = "форма"
		}
		c := jint(at(r, 0))
		if of != "" && c >= 0 && 0 <= calls[c] && calls[c] < top {
			k := ofName{of, pyStr(at(r, 3))}
			prev, ok := last[k]
			if !ok {
				prev = cv{-1, nil}
			}
			if c >= prev.call {
				last[k] = cv{c, at(r, 5)}
			}
		}
	}
	for _, e := range items(idx(j, "events")) {
		d := evData(e)
		if of := get(d, "of"); evKind(e) == "attr" && 0 <= evStage(e) && evStage(e) < top &&
			(pyEq(of, "объект") || pyEq(of, "форма")) {
			k := ofName{pyStr(of), pyStr(idx(d, "name"))}
			prev, ok := last[k]
			if !ok {
				prev = cv{-1, nil}
			}
			if evCall(e) >= prev.call {
				last[k] = cv{evCall(e), get(d, "v")}
			}
		}
	}
	out := map[ofName]any{}
	for k, v := range last {
		out[k] = v.v
	}
	return out
}

// tfWord – _tf: булево словами 1С (Истина / Ложь), остальное – как есть.
func tfWord(v any) any {
	if n, ok := numOf(v); ok {
		switch n.V {
		case 1:
			return "Истина"
		case 0:
			return "Ложь"
		}
	}
	return v
}

var (
	// вопрос «что будет, если пользователь изменит поле»: глагол изменения
	lookReChange = pyre.MustCompile(`(?<![а-яё])(измен\w*|меня\w*|смен\w*|поменя\w*|правк\w*|поправ\w*|переключ\w*|сня\w*|`+
		`снима\w*|отмет\w*|постав(?:ить|ит|ят|лю|ил|или)(?![а-яё])|выбра\w*|выбер\w*|выбор\w*|введ\w*|ввод\w*|`+
		`очист\w*)`, pyre.I)
	reStemWord   = pyre.MustCompile(`[а-яёa-z0-9]+`, 0)
	lookReQuoted = pyre.MustCompile(`«([^»]+)»`, 0)
	reObjData    = pyre.MustCompile(`(?:Объект|Object)\.\w+`, 0)
	reCamel      = pyre.MustCompile(`[А-ЯЁA-Z][а-яёa-z0-9]*`, 0)
	reactKinds   = []string{"InputField", "CheckBoxField", "RadioButtonField"}
	stemSuf      = func() []string {
		xs := strings.Fields(`яется яются ется ются ться тся ями ами ого его ому ему ыми ими ой ей ий ый ая яя ое ее ую юю
ом ем ам ям ах ях ов ев ые ие ых их яет яют ает ают ит ет ют ут ат ят ать ять ить еть уть ия ии ию ье ья ьи ью ием
иям иях а я о е ы и у ю ь`)
		sort.SliceStable(xs, func(i, k int) bool { return py.Len(xs[i]) > py.Len(xs[k]) })
		return xs
	}()
)

// stemWords – _stem_words: слова (от трёх букв) без окончаний.
func stemWords(text any) []string {
	s := ""
	if truthy(text) {
		s = pyStr(text)
	}
	var out []string
	for _, w := range reStemWord.FindAll(strings.ReplaceAll(py.Lower(s), "ё", "е")) {
		n := py.Len(w)
		if n < 3 {
			continue
		}
		suf := ""
		for _, x := range stemSuf {
			if strings.HasSuffix(w, x) && n-py.Len(x) >= 3 {
				suf = x
				break
			}
		}
		out = append(out, w[:len(w)-len(suf)])
	}
	return out
}

// ReactWanted – react_wanted: из вопроса явно понятно, что нужна реакция поля: глагол изменения и название поля с
// ПриИзменении (поле реквизита шапки) → имена элементов по порядку формы; глагола нет – пусто.
func ReactWanted(look D, text any) []string {
	s := ""
	if truthy(text) {
		s = pyStr(text)
	}
	if lookReChange.Search(s) == nil {
		return []string{}
	}
	words := map[string]bool{}
	for _, w := range stemWords(text) {
		words[w] = true
	}
	quoted := map[string]bool{}
	for _, q := range lookReQuoted.FindAll(s) {
		quoted[strings.Join(stemWords(q), " ")] = true
	}
	out := []string{}
	els := orD(get(look, "elements"))
	for _, n := range els.Keys() {
		e, _ := els.Get(n)
		data := pyStr(or(get(e, "data"), ""))
		hs := items(get(e, "handlers"))
		hasOC := false
		for _, h := range hs {
			if pyEq(h, "OnChange") {
				hasOC = true
			}
		}
		if !strIn(get(e, "kind"), reactKinds) || !hasOC || reObjData.FullMatch(data) == nil {
			continue
		}
		names := [][]string{stemWords(or(get(e, "title"), "")),
			stemWords(strings.Join(reCamel.FindAll(n), " "))}
		for _, ws := range names {
			if len(ws) == 0 {
				continue
			}
			all := true
			for _, w := range ws {
				if !words[w] {
					all = false
				}
			}
			if all || quoted[strings.Join(ws, " ")] {
				out = append(out, n)
				break
			}
		}
	}
	return out
}

// reactHave – react_have: поля, реакции которых в выжимке уже есть: {имя элемента, путь к данным без «Объект.»}.
func reactHave(look D) map[string]bool {
	out := map[string]bool{}
	for _, e := range items(get(look, "events")) {
		if !strings.HasPrefix(pyStr(or(get(e, "stage"), "")), lookReact) {
			continue
		}
		if fld := get(e, "field"); truthy(fld) {
			out[py.Lower(pyStr(or(get(fld, "element"), "")))] = true
			_, rest, _ := strings.Cut(py.Lower(pyStr(or(get(fld, "data"), ""))), ".")
			out[rest] = true
		}
	}
	delete(out, "")
	return out
}

// reactRes – часть реакций полей (_react_part).
type reactRes struct {
	fields  []reactField
	procs   *py.Dict[string, []reactCall]
	skipped []string
}

type reactField struct {
	index any
	el    string
	title any
	rec   D
	refs  []lref
	notes []reactNote
}

type reactNote struct {
	kind, name string
	x          D
}

type reactCall struct {
	index any
	c     D
}

// LookAddReact – add_react: третий сценарий – «реакции полей»: у записанного объекта пользователь меняет поле – каждое
// поле, которое он может изменить и у которого есть ПриИзменении, отдельно от записанного. fields – только эти поля
// (nil – все); поля, реакции которых в выжимке уже есть, не пересчитываются. Поля считаются частями (procs; 0 –
// ENGINE_PROCS или ядер без одного) и сливаются по номеру поля.
func LookAddReact(look D, repoName string, f, fo D, fields []any, nprocs int) D {
	have := reactHave(look)
	base := without(f, "post", "react")
	var want []any
	if fields != nil {
		want = []any{}
		for _, x := range fields {
			if !have[rt.ReactKey(x)] {
				want = append(want, x)
			}
		}
		if len(want) == 0 {
			return look
		}
	}
	n := nprocs
	if n == 0 {
		n = procs()
	}
	n = max(1, n)
	if want != nil {
		n = min(n, len(want))
	}
	els, attrs := asD(idx(look, "elements")), asD(idx(look, "attrs"))
	var wantL any
	if want != nil {
		wantL = newL(want...)
	}
	part := func(k, of int) *reactRes {
		return reactPart(repoName, base, fo, newD("fields", wantL, "part", k, "of", of), els, attrs)
	}
	parts := make([]*reactRes, n)
	if n > 1 {
		got := make([]*reactRes, n)
		parMap(n, func(i int) D {
			got[i] = part(i, n)
			return newD()
		})
		parts = got
	} else {
		parts[0] = part(0, 1)
	}
	var got []reactField
	skippedSet := map[string]bool{}
	for _, p := range parts {
		if p == nil {
			continue
		}
		for _, r := range p.fields {
			if !have[py.Lower(r.el)] {
				got = append(got, r)
			}
		}
		for _, x := range p.skipped {
			skippedSet[x] = true
		}
	}
	sort.SliceStable(got, func(i, k int) bool { return pyLess(got[i].index, got[k].index) })
	skipped := sortedSet(skippedSet)
	evs := asL(idx(look, "events"))
	hasStage := func() bool {
		for _, e := range items(evs) {
			if pyEq(get(e, "stage"), lookReactStage) {
				return true
			}
		}
		return false
	}
	sc := asD(idx(look, "scenario"))
	if len(got) == 0 {
		if !hasStage() {
			s := "реакций полей нет: у записанного нет полей с ПриИзменении, которые можно изменить"
			if len(skipped) > 0 {
				s += " (" + strings.Join(skipped, "; ") + ")"
			}
			sc.Set("react", s)
		}
		return look
	}
	if !hasStage() {
		evs.Append(newD("stage", lookReactStage, "kind", "платформа", "handlers", newL()))
	}
	refs := setdefaultD(look, "refs")
	for _, r := range got {
		pos := evs.Len()
		evs.Append(r.rec)
		if rec := refsRec(r.refs, "event", itoa(pos), lookHave(look)); rec.Len() > 0 {
			refs.Set("event:"+itoa(pos), rec)
		}
		for _, nt := range r.notes {
			var pv any
			var ok bool
			if nt.kind == "attr" {
				pv, ok = attrs.Get(nt.name)
			} else {
				pv, ok = els.Get(nt.name)
			}
			if !ok || pv == nil {
				continue
			}
			lst := asL(asD(pv).SetDefault("on_change", newL()))
			var same D
			for _, y := range items(lst) {
				if pyEq(without(asD(y), "fields"), without(nt.x, "fields")) {
					same = asD(y)
					break
				}
			}
			if same == nil {
				x := dcopy(nt.x)
				x.Set("fields", newL(r.title))
				lst.Append(x)
			} else {
				fl := asL(idx(same, "fields"))
				in := false
				for _, t := range items(fl) {
					if pyEq(t, r.title) {
						in = true
					}
				}
				if !in {
					fl.Append(r.title)
				}
			}
		}
	}
	calls := py.NewDict[string, []reactCall]()
	for _, p := range parts {
		if p == nil {
			continue
		}
		for n2, cs := range p.procs.All() {
			old, _ := calls.Get(n2)
			calls.Set(n2, append(old, cs...))
		}
	}
	lp := asD(idx(look, "procs"))
	for n2, cs := range calls.All() {
		if lp.Has(n2) {
			continue
		}
		cs = slices.Clone(cs)
		sort.SliceStable(cs, func(i, k int) bool { return pyLess(cs[i].index, cs[k].index) })
		l := newL()
		for _, c := range cs[:min(3, len(cs))] {
			l.Append(c.c)
		}
		lp.Set(n2, l)
	}
	done := newL()
	for _, e := range items(evs) {
		if strings.HasPrefix(pyStr(or(get(e, "stage"), "")), lookReact) && truthy(get(e, "field")) {
			done.Append(idx(idx(e, "field"), "element"))
		}
	}
	sc.Set("react_fields", done)
	var ds []string
	for _, x := range items(done) {
		ds = append(ds, pyStr(x))
	}
	what := "каждое поле, которое можно изменить и у которого есть ПриИзменении,"
	if !(fields == nil && len(have) == 0) {
		what = "поля по запросу (" + strings.Join(ds, ", ") + "),"
	}
	s := "третий сценарий – реакции полей: у записанного (после «Записать») пользователь меняет поле – " + what +
		" отдельно от записанного: флажок переключает, перечисление – на другое значение, остальное – «заполнено» " +
		"(значение неизвестно); события «Изменение поля: Элемент» – что сделал код поля и что стало с реквизитами и " +
		"элементами (changed); у реквизита и элемента – on_change: при изменении каких полей что им ставит код"
	if len(skipped) > 0 {
		s += "; не исполнены: " + strings.Join(skipped, "; ")
	}
	sc.Set("react", s)
	return look
}

// pyLess – a < b Python для номеров полей (целые).
func pyLess(a, b any) bool { return num(a).V < num(b).V }

// reactPart – _react_part: сценарий «Записать» + react=spec → поля (номер, элемент, заголовок, событие, ссылки,
// заметки), процедуры, заметки ядра о запрошенных, но не исполненных полях.
func reactPart(repoName string, f, fo, spec, els, attrs D) *reactRes {
	ff := dcopy(f)
	ff.Set("write", true)
	ff.Set("react", spec)
	c2 := Prepare(repoName, ff, fo, nil)
	j := c2.Journal
	sts := items(idx(j, "stages"))
	var skipped []string
	for _, x := range items(get(orD(c2.Result), "notes")) {
		if s := pyStr(x); strings.HasPrefix(s, "реакция поля «") {
			skipped = append(skipped, s)
		}
	}
	top := -1
	for i, x := range sts {
		if pyEq(idx(x, "name"), lookReactStage) && pyEq(idx(x, "kind"), "платформа") {
			top = i
			break
		}
	}
	var kids []int
	kidSet := map[int]bool{}
	for i, x := range sts {
		if p := get(x, "parent"); top >= 0 && p != nil && jint(p) == top {
			kids = append(kids, i)
			kidSet[i] = true
		}
	}
	if len(kids) == 0 {
		return &reactRes{procs: py.NewDict[string, []reactCall](), skipped: skipped}
	}
	b := detailBuilder(c2, j)
	evList := b.stageEvents(kidSet)
	evs := map[int]D{}
	for k, i := range kids {
		if k < len(evList) {
			evs[i] = asD(evList[k])
		}
	}
	ofKid := map[int]int{}
	for i := range sts {
		var p any = i
		for p != nil && jint(p) >= 0 && !kidSet[jint(p)] {
			p = get(at(sts, jint(p)), "parent")
		}
		if p != nil && jint(p) >= 0 {
			ofKid[i] = jint(p)
		}
	}
	was := reactBefore(j, top)
	var out []reactField
	for _, i := range kids {
		name := pyStr(idx(at(sts, i), "name"))
		_, el, ok := strings.Cut(name, ": ")
		if !ok {
			py.Throw("IndexError", "list index out of range")
		}
		inp := orD(get(at(sts, i), "input"))
		chA := py.NewDict[ofName, D]()
		chP := py.NewDict[[2]string, D]()
		for _, e := range items(idx(j, "events")) {
			if k, ok := ofKid[evStage(e)]; !ok || k != i || !b.live(evCall(e)) {
				continue
			}
			d := evData(e)
			switch {
			case evKind(e) == "attr" && (pyEq(get(d, "of"), "объект") || pyEq(get(d, "of"), "форма")):
				of, an := pyStr(idx(d, "of")), idx(d, "name")
				w, ok := was[ofName{of, pyStr(an)}]
				if !ok {
					w = "неизвестно"
				}
				x := newD("attr", an)
				if of == "форма" {
					x.Set("of", "форма")
				}
				x.Set("value", get(d, "v"))
				x.Set("was", w)
				for k, v := range lookAt(b, e).All() {
					x.Set(k, v)
				}
				if b.isMaybe(e) {
					x.Set("maybe", true)
				}
				chA.Set(ofName{of, pyStr(an)}, x)
			case evKind(e) == "prop" && strIn(get(d, "p"), reactProps) && !pyEq(get(d, "how"), "уже"):
				r := orD(get(els, pyStr(idx(d, "el"))))
				p := pyStr(idx(d, "p"))
				var before any
				if a := orD(get(r, "after")); a.Has(p) {
					before = get(a, p)
				} else {
					before = get(orD(get(r, "form_xml")), p)
				}
				var w any = "неизвестно"
				if before != nil {
					w = tfWord(before)
				}
				x := newD("element", idx(d, "el"), "prop", idx(d, "p"), "value", get(d, "v"), "was", w)
				for k, v := range lookAt(b, e).All() {
					x.Set(k, v)
				}
				if b.isMaybe(e) {
					x.Set("maybe", true)
				}
				chP.Set([2]string{pyStr(idx(d, "el")), p}, x)
			}
		}
		var aList, pList []D
		for k, x := range chA.All() {
			if k.of == "объект" || !pyEq(idx(x, "value"), idx(x, "was")) {
				aList = append(aList, x)
			}
		}
		for _, x := range chP.All() {
			if !pyEq(idx(x, "value"), idx(x, "was")) {
				pList = append(pList, x)
			}
		}
		var title any = el
		if t := get(orD(get(els, el)), "title"); truthy(t) {
			title = t
		}
		rec := dcopy(evs[i])
		rec.Set("stage", lookReact+el)
		rec.Set("of", lookReactStage)
		rec.Set("field", newD("element", el, "title", title, "data", get(inp, "field"), "value", get(inp, "value")))
		if len(aList) > 0 || len(pList) > 0 {
			ch := newD()
			if len(aList) > 0 {
				ch.Set("attrs", lOf(aList))
			}
			if len(pList) > 0 {
				ch.Set("elements", lOf(pList))
			}
			rec.Set("changed", ch)
		}
		// ссылки события: поле и то, что оно меняет
		gotSet := map[lref]bool{{"element", el}: true}
		for _, x := range aList {
			if !x.Has("of") {
				gotSet[lref{"attr", pyStr(idx(x, "attr"))}] = true
			}
		}
		for _, x := range pList {
			gotSet[lref{"element", pyStr(idx(x, "element"))}] = true
		}
		data := pyStr(or(get(inp, "field"), ""))
		if l := py.Lower(data); strings.HasPrefix(l, "объект.") || strings.HasPrefix(l, "object.") {
			_, rest, _ := strings.Cut(data, ".")
			gotSet[lref{"attr", rest}] = true
		}
		refs := make([]lref, 0, len(gotSet))
		for r := range gotSet {
			refs = append(refs, r)
		}
		sort.Slice(refs, func(a, c int) bool {
			if refs[a].kind != refs[c].kind {
				return refs[a].kind < refs[c].kind
			}
			return refs[a].name < refs[c].name
		})
		// у реквизита и элемента – при изменении каких полей что им ставит код
		var notes []reactNote
		for _, x := range aList {
			an := pyStr(idx(x, "attr"))
			if x.Has("of") || !attrs.Has(an) {
				continue
			}
			nx := newD("value", idx(x, "value"))
			for _, w := range []string{"where", "called_from"} {
				if truthy(get(x, w)) {
					nx.Set(w, idx(x, w))
				}
			}
			notes = append(notes, reactNote{"attr", an, nx})
		}
		for _, x := range pList {
			en := pyStr(idx(x, "element"))
			if !els.Has(en) {
				continue
			}
			nx := newD("prop", idx(x, "prop"), "value", idx(x, "value"))
			for _, w := range []string{"where", "called_from"} {
				if truthy(get(x, w)) {
					nx.Set(w, idx(x, w))
				}
			}
			notes = append(notes, reactNote{"element", en, nx})
		}
		out = append(out, reactField{index: getOr(at(sts, i), "index", i), el: el, title: title, rec: rec, refs: refs,
			notes: notes})
	}
	index := map[string]any{}
	for _, i := range kids {
		index[pyStr(idx(at(sts, i), "name"))] = getOr(at(sts, i), "index", i)
	}
	procsOut := py.NewDict[string, []reactCall]()
	for n, cs := range b.procs.All() {
		var l []reactCall
		for _, c := range items(cs) {
			st := pyStr(idx(c, "stage"))
			ix, ok := index[st]
			if !ok {
				ix = 0
			}
			x := dcopy(asD(c))
			if strings.HasPrefix(st, "ПриИзменении: ") {
				parts := strings.SplitN(st, ": ", 2)
				x.Set("stage", lookReact+parts[len(parts)-1])
			}
			l = append(l, reactCall{ix, x})
		}
		procsOut.Set(n, l)
	}
	return &reactRes{fields: out, procs: procsOut, skipped: skipped}
}
