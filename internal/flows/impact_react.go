// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/impact.py: chain, refuses, reactions, _react, _up, _obj_method, _nocomment, _word, _open, _handler,
// _handled, _shown, _after, _kept, _if_end, _use
package flows

import (
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// impChainKey – память chain: (модуль, процедура в нижнем регистре, уровней).
type impChainKey struct {
	f, proc string
	depth   int
}

// chain – откуда вызывается процедура места: регламентные задания, подписки, формы, вызывающие до depth уровней →
// корни без повторов. Память – на ix (рекурсия по кругу вызовов – пусто): только последовательно, в порядке Python.
func (ix *impIx) chain(f, proc string, depth int) []string {
	key := impChainKey{f, py.Lower(proc), depth}
	if v, ok := ix.chains[key]; ok {
		return v
	}
	ix.chains[key] = []string{}
	md := impModule(ix.before, f)
	var roots []string
	if md.mk == "common" {
		for _, h := range ix.find("CommonModule."+md.name+"."+proc+"<", []string{"cf/ScheduledJobs/*.xml"}) {
			x := h.File[strings.LastIndex(h.File, "/")+1:]
			roots = append(roots, "регламентное задание "+strings.TrimSuffix(x, ".xml"))
		}
	}
	if md.mk == "form" {
		roots = append(roots, "форма "+ImpShort(f, nil))
	}
	if md.mk == "object" && impEvents[py.Lower(proc)] {
		roots = append(roots, "событие "+proc+" объекта "+md.name)
	}
	_, rel := Split(ix.before, f)
	top, _, _ := strings.Cut(rel, "/")
	if s, ok := impServiceOf[top]; ok {
		roots = append(roots, s+" "+md.name)
	}
	var ups []impCaller
	if depth > 0 && len(roots) == 0 {
		ups = ix.callers(f, proc)
	}
	if depth > 0 && len(ups) == 0 && len(roots) == 0 {
		why := "вызывающих не найдено"
		if ix.objMethod(f, proc) {
			why = impObjMethod
		}
		roots = append(roots, ImpShort(f, nil)+"."+proc+" ("+why+")")
	}
	for _, u := range head(ups, 6) {
		rs := ix.chain(u.File, u.Proc, depth-1)
		if len(rs) == 0 {
			rs = []string{ImpShort(u.File, nil) + "." + u.Proc}
		}
		roots = append(roots, rs...)
	}
	out := uniq(roots)
	if out == nil {
		out = []string{}
	}
	ix.chains[key] = out
	return out
}

// refuses – правка добавляет отказ записи: в изменённых процедурах после неё больше Отказ = Истина, исключений, Отказ
// параметром вызова, чем до.
func (ix *impIx) refuses() bool {
	for path, names := range ix.edited.All() {
		a, b := Procedures(ix.text(path, "before")), Procedures(ix.text(path, "after"))
		for _, n := range names {
			ta, _ := a.Get(n)
			tb, _ := b.Get(n)
			if len(impRefuse.FindAll(tb)) > len(impRefuse.FindAll(ta)) {
				return true
			}
		}
	}
	return false
}

// reactions – что делает вызывающий код, когда запись объекта правки откажет: по местам записи контекстов, которые
// исполнили правку и поменялись → [{"site", "proc", "text"}].
func (ix *impIx) reactions(ctxs []any) []any {
	out := []any{}
	seen := map[string]bool{}
	for _, c := range ctxs {
		if !(truthy(get(c, "hit")) && (truthy(mustGet(c, "changes")) || truthy(get(c, "path")))) {
			continue
		}
		for _, s := range list(mustGet(c, "sites")) {
			via := get(s, "via")
			vl := list(via)
			if vl == nil {
				vl = []any{}
			}
			file := mustGet(s, "file")
			key := string(canon.Encode([]any{file, mustGet(s, "line"), vl}))
			if op := get(s, "op"); !truthy(file) || pyEq(op, "check") || pyEq(op, "call") || seen[key] ||
				len(out) >= impReact {
				continue // проверка заполнения и метод объекта не пишут: отказа записи у места нет
			}
			seen[key] = true
			side := "before"
			if v := get(s, "side"); truthy(v) {
				side = pstr(v)
			}
			f, line := pstr(file), toInt(mustGet(s, "line"))
			p := impEnclosing(ix.procs(f, side), line)
			if p == nil {
				continue
			}
			var vs []impCaller
			if truthy(via) {
				vs = []impCaller{{pstr(vl[0]), pstr(vl[1]), toInt(vl[2])}}
			}
			out = append(out, canon.O("site", ImpShort(f, line), "proc", mustGet(s, "proc"),
				"text", ix.react(f, p, line-p.Line, impRoots, map[Proc]bool{}, vs)))
		}
	}
	return out
}

var impReturnRe = pyre.MustCompile(`(?<![\w.])(?:Возврат|Return)\s+([^;]+);`, pyre.I)

// react – _react: отказ на строке k процедуры p модуля f → текст: перехват, циклы, транзакция; не перехвачено –
// вызывающие; перехвачено в функции – как её результат берёт вызывающий (via – вместо всех вызывающих; nil – None).
func (ix *impIx) react(f string, p *impProc, k, depth int, path map[Proc]bool, via []impCaller) string {
	lines := p.Lines()
	at := func(j int) string { return ":" + strconv.Itoa(p.Line+j) }
	stack, tx := impOpen(lines, k)
	var parts []string
	if tx >= 0 {
		parts = append(parts, "откатит транзакцию "+at(tx))
	}
	last := -1
	for i, x := range stack {
		if x.w == "try" {
			last = i
		}
	}
	if last >= 0 {
		t := stack[last].j
		for _, x := range stack[last+1:] {
			if x.w == "loop" {
				parts = append(parts, "оборвёт цикл "+at(x.j))
				break
			}
		}
		exc, end := impHandler(lines, t)
		var did, kept []string
		if exc >= 0 && end >= 0 {
			did = impHandled(impLinesRange(lines, exc+1, end))
			if len(did) == 0 {
				kept = impKept(impLinesRange(lines, exc+1, end))
			}
		}
		s := "перехват " + at(t) + ": "
		switch {
		case len(did) > 0:
			s += strings.Join(did, "; ")
		case len(kept) > 0:
			s += "только запоминает: " + strings.Join(kept, "; ")
		default:
			s += "обработчик ничего не делает – отказ молча"
		}
		parts = append(parts, s)
		for _, x := range did {
			if impReraise.Search(x) != nil {
				return ix.upR(f, p, depth, path, strings.Join(append(parts, "исключение дальше"), ", "), via)
			}
		}
		outer := -1
		for _, x := range stack[:last] {
			if x.w == "loop" {
				outer = x.j
			}
		}
		if outer >= 0 {
			parts = append(parts, "цикл "+at(outer)+" идёт дальше")
		}
		var after []impAfterLine
		if end >= 0 {
			after = impAfter(lines, end, 2)
		}
		if len(after) > 0 {
			var xs []string
			for _, x := range after {
				xs = append(xs, x.s)
			}
			parts = append(parts, "после блока исполняется: "+strings.Join(xs, "; "))
		}
		ret := impReturnRe.FindAll(p.Text)
		if len(ret) > 0 && depth > 0 && !path[Proc{f, py.Lower(p.Name)}] { // функция: результат – вызывающему
			cs := via
			if cs == nil {
				cs = head(ix.callers(f, p.Name), impReactCallers)
			}
			var ups []string
			for _, c := range cs {
				if cp := impEnclosing(ix.procs(c.File, "before"), c.Line); cp != nil {
					ups = append(ups, ImpShort(c.File, c.Line)+" ("+c.Proc+"): "+impUse(cp, c.Line-cp.Line, p.Name))
				}
			}
			if len(ups) > 0 {
				parts = append(parts, "функция вернёт "+impCut(py.Strip(ret[len(ret)-1]), 40)+" → "+strings.Join(ups, " | "))
			}
		}
		return strings.Join(parts, ", ")
	}
	for _, x := range stack {
		if x.w == "loop" {
			parts = append(parts, "оборвёт цикл "+at(x.j))
			break
		}
	}
	return ix.upR(f, p, depth, path, strings.Join(append(parts, "не перехвачено"), ", "), via)
}

// upR – _up: исключение уходит из процедуры p модуля f: hd и до чего дойдёт (корни chain), иначе – react у вызывающих.
func (ix *impIx) upR(f string, p *impProc, depth int, path map[Proc]bool, hd string, via []impCaller) string {
	roots := ix.chain(f, p.Name, 0)
	if len(roots) > 0 || depth <= 0 || path[Proc{f, py.Lower(p.Name)}] {
		tail := "дальше вызывающих не разбирал"
		if len(roots) > 0 {
			tail = "исключение дойдёт до: " + strings.Join(head(roots, 3), ", ")
			for _, r := range roots {
				if strings.HasPrefix(r, "событие ") {
					tail += " – откажет и запись этого объекта"
					break
				}
			}
		}
		return hd + ", " + tail
	}
	cs := via
	if cs == nil {
		cs = head(ix.callers(f, p.Name), impReactCallers)
	}
	np := make(map[Proc]bool, len(path)+1)
	for k := range path {
		np[k] = true
	}
	np[Proc{f, py.Lower(p.Name)}] = true
	var ups []string
	for _, c := range cs {
		if cp := impEnclosing(ix.procs(c.File, "before"), c.Line); cp != nil {
			ups = append(ups, ImpShort(c.File, c.Line)+" ("+c.Proc+"): "+ix.react(c.File, cp, c.Line-cp.Line, depth-1, np, nil))
		}
	}
	switch {
	case len(ups) > 0:
		return hd + " → " + strings.Join(ups, " | ")
	case ix.objMethod(f, p.Name):
		return hd + ", " + impObjMethod
	}
	return hd + ", вызывающих не найдено"
}

// objMethod – _obj_method: экспортная процедура модуля объекта – её зовут через объект.
func (ix *impIx) objMethod(f, proc string) bool {
	if impModule(ix.before, f).mk != "object" {
		return false
	}
	for _, x := range ix.procs(f, "before") {
		if x.Export && py.Lower(x.Name) == py.Lower(proc) {
			return true
		}
	}
	return false
}

// impNocomment – _nocomment: строка кода без комментария (// вне строки в кавычках).
func impNocomment(ln string) string {
	q := false
	for i := 0; i < len(ln); i++ {
		switch {
		case ln[i] == '"':
			q = !q
		case ln[i] == '/' && !q && strings.HasPrefix(ln[i:], "//"):
			return ln[:i]
		}
	}
	return ln
}

// impWord – _word: ключевое слово блока в начале строки кода в нижнем регистре или "".
func impWord(ln string) string {
	s := py.Strip(impNocomment(ln))
	if s == "" || strings.HasPrefix(s, "|") {
		return ""
	}
	if m := impBlock.Match(s); m != nil {
		return py.Lower(m.Group(1))
	}
	return ""
}

type impBlockAt struct {
	w string
	j int
}

// impOpen – _open: блоки, открытые на строке k процедуры, снаружи внутрь, и начало незавершённой транзакции (-1 – нет).
func impOpen(lines []string, k int) ([]impBlockAt, int) {
	var stack []impBlockAt
	tx := -1
	for i, ln := range impLinesTo(lines, k) {
		switch w := impWord(ln); {
		case w == "попытка" || w == "try":
			stack = append(stack, impBlockAt{"try", i})
		case (w == "исключение" || w == "except") && len(stack) > 0 && stack[len(stack)-1].w == "try":
			stack[len(stack)-1].w = "except"
		case (w == "конецпопытки" || w == "endtry") && len(stack) > 0 &&
			(stack[len(stack)-1].w == "try" || stack[len(stack)-1].w == "except"):
			stack = stack[:len(stack)-1]
		case w == "для" || w == "for" || w == "пока" || w == "while":
			stack = append(stack, impBlockAt{"loop", i})
		case (w == "конеццикла" || w == "enddo") && len(stack) > 0 && stack[len(stack)-1].w == "loop":
			stack = stack[:len(stack)-1]
		case w == "начатьтранзакцию" || w == "begintransaction":
			tx = i
		case w == "зафиксироватьтранзакцию" || w == "committransaction" || w == "отменитьтранзакцию" ||
			w == "rollbacktransaction":
			tx = -1
		}
	}
	return stack, tx
}

// impHandler – _handler: Попытка на строке t → (строка «Исключение», строка «КонецПопытки»); -1 – нет.
func impHandler(lines []string, t int) (int, int) {
	depth, exc := 0, -1
	for i := t + 1; i < len(lines); i++ {
		switch w := impWord(lines[i]); {
		case w == "попытка" || w == "try":
			depth++
		case (w == "исключение" || w == "except") && depth == 0:
			exc = i
		case w == "конецпопытки" || w == "endtry":
			if depth == 0 {
				return exc, i
			}
			depth--
		}
	}
	return exc, -1
}

// impHandled – _handled: что обработчик исключения делает – строки кода, до 5.
func impHandled(lines []string) []string {
	var xs []string
	for _, x := range lines {
		s := py.Strip(impNocomment(x))
		if s != "" && !strings.HasPrefix(s, "|") && impHandledRe.Search(s) != nil {
			xs = append(xs, impShown(s))
		}
	}
	out := uniq(xs)
	if len(out) > 5 {
		return append(head(out, 5), "ещё "+strconv.Itoa(len(out)-5))
	}
	return out
}

// impShown – _shown: строка кода для отчёта – без «;», вызов на несколько строк – «Имя(...)».
func impShown(s string) string {
	s = strings.TrimRight(s, ";")
	if strings.Count(s, "(") > strings.Count(s, ")") {
		s += "...)"
	}
	return impCut(s, 70)
}

type impAfterLine struct {
	j int
	s string
}

var (
	impEndIfRe   = pyre.MustCompile(`(?<![\w.])(?:КонецЕсли|EndIf)(?!\w)`, pyre.I)
	impProcEndRe = pyre.MustCompile(`(?:КонецПроцедуры|КонецФункции|EndProcedure|EndFunction)(?!\w)`, pyre.I)
	impKeptRe    = pyre.MustCompile(`[\w.]+\s*=(?!=)`, 0)
	impIfRe      = pyre.MustCompile(`\s*(?:Если|If|ИначеЕсли|ElsIf)(?!\w)`, pyre.I)
	impLeaveRe   = pyre.MustCompile(`(?<![\w.])(?:Возврат|Return|ВызватьИсключение|Raise|Продолжить|Continue|Прервать|Break)(?!\w)`,
		pyre.I)
)

// impFlowWord – слово ветки или Возврат в начале строки (FLOW) в нижнем регистре; строка запроса – "".
func impFlowWord(s string) string {
	if m := impFlow.Match(s); m != nil && !strings.HasPrefix(s, "|") {
		return py.Lower(m.Group(1))
	}
	return ""
}

// impAfter – _after: что исполняется после строки end – первые вызовы (до n) того же уровня и снаружи блока.
func impAfter(lines []string, end, n int) []impAfterLine {
	var out []impAfterLine
	depth, skip := 0, false
	for j := end + 1; j < len(lines); j++ {
		s := py.Strip(impNocomment(lines[j]))
		w := impFlowWord(s)
		if w == "попытка" || w == "try" {
			continue // тело Попытки исполняется, её Исключение – ветка мимо
		}
		_, opens := impOpens[w]
		_, closes := impCloses[w]
		_, nexts := impNexts[w]
		switch {
		case opens && !((w == "если" || w == "if") && impEndIfRe.Search(s) != nil):
			depth++
		case closes:
			if depth > 0 {
				depth--
			} else {
				depth, skip = 0, false // конец объемлющего блока – дальше снаружи
			}
		case nexts:
			skip = skip || depth == 0 // другая ветка объемлющего блока – до его конца мимо
		case depth > 0 || skip || s == "" || strings.HasPrefix(s, "|") || w == "если" || w == "if":
			continue
		case w == "возврат" || w == "return" || impProcEndRe.Match(s) != nil:
			return out
		case strings.Contains(s, "("):
			out = append(out, impAfterLine{j, impShown(s)})
			if len(out) == n {
				return out
			}
		}
	}
	return out
}

// impKept – _kept: обработчик исключения только присваивает – присваивания, до 2.
func impKept(lines []string) []string {
	var out []string
	for _, x := range lines {
		if s := py.Strip(impNocomment(x)); impKeptRe.Match(s) != nil {
			out = append(out, impShown(s))
		}
	}
	return head(out, 2)
}

// impIfEnd – _if_end: Если на строке i → (конец ветки Тогда, строка КонецЕсли) по вложенности Если.
func impIfEnd(lines []string, i int) (int, int) {
	depth, then := 0, -1
	for j := i + 1; j < len(lines); j++ {
		s := py.Strip(impNocomment(lines[j]))
		switch w := impFlowWord(s); {
		case (w == "если" || w == "if") && impEndIfRe.Search(s) == nil:
			depth++
		case (w == "иначеесли" || w == "elsif" || w == "иначе" || w == "else") && depth == 0:
			if then < 0 {
				then = j
			}
		case w == "конецесли" || w == "endif":
			if depth == 0 {
				if then < 0 {
					return j, j
				}
				return then, j
			}
			depth--
		}
	}
	return len(lines), len(lines)
}

// impUse – _use: вызывающий функции name (строка k процедуры p), когда отказ в ней перехвачен: где проверяет результат
// или не проверяет, что исполняется дальше.
func impUse(p *impProc, k int, name string) string {
	lines := p.Lines()
	at := func(j int) string { return ":" + strconv.Itoa(p.Line+j) }
	if k < 0 || k >= len(lines) {
		indexErr()
	}
	s := impNocomment(lines[k])
	v := pyre.Cached(`\s*([\w.]+)\s*=\s*(?:[\w.]+\.)?`+pyre.Escape(name)+`\s*\(`, pyre.I).Match(s)
	chk := -1
	if impIfRe.Match(s) != nil {
		chk = k
	}
	end := k
	for j := k; j < len(lines); j++ {
		if strings.HasSuffix(py.RStrip(impNocomment(lines[j])), ";") {
			end = j
			break
		}
	}
	if v != nil {
		chk = -1
		re := pyre.Cached(`(?<![\w.])`+pyre.Escape(v.Group(1))+`(?!\w)`, pyre.I)
		for j := end + 1; j < len(lines); j++ {
			if re.Search(impNocomment(lines[j])) != nil {
				chk = j
				break
			}
		}
	}
	var hd string
	var after []impAfterLine
	switch {
	case chk >= 0 && impIfRe.Match(lines[chk]) != nil:
		then, endif := impIfEnd(lines, chk)
		did := impHandled(impLinesRange(lines, chk+1, then))
		hd = "проверяет " + at(chk) + " " + impShown(py.Strip(impNocomment(lines[chk])))
		if len(did) > 0 {
			hd += ": " + strings.Join(did, "; ")
		}
		for _, x := range did {
			if impLeaveRe.Search(x) != nil {
				return hd
			}
		}
		after = impAfter(lines, endif, 3)
	case chk >= 0:
		hd, after = "результат дальше "+at(chk)+": "+impShown(py.Strip(impNocomment(lines[chk]))), impAfter(lines, chk, 3)
	default:
		hd, after = "результат не проверяет", impAfter(lines, end, 3)
	}
	if len(after) == 0 {
		return hd
	}
	var xs []string
	for _, x := range after {
		xs = append(xs, x.s+" "+at(x.j))
	}
	return hd + ", дальше исполняется: " + strings.Join(xs, "; ")
}
