// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/cells.py
//
// От чего зависит ячейка листа – для мастера форм (лаборатория: широкая панель ячейки). Ячейку объясняет журнал ячеек
// (core/rt Cells): сборка мастера в режиме ячеек (BuildCells) формирует лист ещё раз с журналом этапов; у ячейки со
// значением параметра области – номер вывода ("k" узла листа) и параметры ("kp"). По выводу: путь – вызовы от команды
// до вывода и условия над строкой вызова в каждом; ячейка – срез кода процедуры вывода от значения параметра назад
// (присваивания, от которых значение зависит по данным, и условия, под которыми они исполнились); данные – записи
// базы, прочитанные при формировании. Дерево – как логика шага 1Yes.Flow: развилка с итогом и веткой, ход.
package forms

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	cellsCacheMax = 4   // сборок в режиме ячеек в памяти процесса
	cellsSubDepth = 3   // вложенность раскрытых вызовов
	cellsMaxNodes = 400 // строк дерева на ячейку
	cellsScopeMax = 64  // «на что влияет настройка» в памяти процесса
	cellsInf      = math.MaxInt
)

// cellsEntry – сборка в режиме ячеек: коробка и контекст объяснения (nil – журнала нет).
type cellsEntry struct {
	box *CellsBox
	ctx *ExplainCtx
}

var (
	cellsMu     sync.Mutex
	cellsBuilds = py.NewDict[string, cellsEntry]() // вход сборки → (коробка, контекст)
	scopes      = py.NewDict[string, *ScopeGot]()  // (вход сборки, вопрос, элемент) → ячейки | nil
	scopesMu    sync.Mutex                         // переворот сервис считает вне замка сборки
)

// ResetCells – пустые кеши сборок и «на что влияет» (стенд: каждый вход – с чистого листа).
func ResetCells() {
	cellsMu.Lock()
	cellsBuilds = py.NewDict[string, cellsEntry]()
	cellsMu.Unlock()
	scopesMu.Lock()
	scopes = py.NewDict[string, *ScopeGot]()
	scopesMu.Unlock()
}

// ---------- сборка ----------

// cellsKey – _key: вход сборки – с коммитом графа (rkey): сервис переходит на новый коммит без перезапуска.
func cellsKey(repoName, base, form string, answers, profile D, sessionDate string) string {
	return dumps(newL(rkey(CanvasRepo(repoName, false)), base, nameOrNone0(form), orD(answers), orD(profile),
		nameOrNone0(sessionDate)), jopt{Indent: -1, Sort: true, Default: true})
}

// CellsBuild – build: сборка мастера в режиме ячеек (BuildCells) → (коробка {"trace", "sheets", "values", "press"} и
// вопросы мастера, контекст объяснения | nil). Тот же вход – из памяти процесса.
func CellsBuild(repoName, base, form string, answers, profile D, sessionDate string) (*CellsBox, *ExplainCtx) {
	key := cellsKey(repoName, base, form, answers, profile, sessionDate)
	cellsMu.Lock()
	if e, ok := cellsBuilds.Get(key); ok {
		cellsBuilds.Delete(key)
		cellsBuilds.Set(key, e)
		cellsMu.Unlock()
		return e.box, e.ctx
	}
	cellsMu.Unlock()
	box := NewCellsBox()
	res := BuildCells(repoName, base, form, orD(answers), nil, profile, sessionDate, box)
	plan := orD(get(res, "plan"))
	every := planQuestions(plan)
	// вопросы мастера этой сборки – куда ведут ссылки краткого объяснения (правка значения на месте)
	box.Questions = map[string]bool{}
	for _, q := range every {
		box.Questions[pyStr(idx(q, "key"))] = true
	}
	box.FieldQuestions = dcopy(orD(get(plan, "values")))
	// тип и значение вопроса – другое значение настройки для «на что влияет» (SettingScope)
	box.QMeta, box.Parts, box.Editors = newD(), newD(), newD()
	for _, q := range every {
		k := pyStr(idx(q, "key"))
		box.QMeta.Set(k, newD("type", or(get(q, "type"), newD()), "value", get(q, "value")))
	}
	// настройки записей наборов (части: запись, поле, значение) и форма владельца набора – подписи настроек
	for _, q := range every {
		k := pyStr(idx(q, "key"))
		if strings.HasPrefix(k, "records:") && truthy(get(q, "parts")) {
			box.Parts.Set(k, get(q, "parts"))
		}
	}
	for _, q := range every {
		k := pyStr(idx(q, "key"))
		if tok := get(orD(get(q, "editor")), "token"); strings.HasPrefix(k, "records:") && truthy(tok) {
			box.Editors.Set(k, tok)
		}
	}
	var ctx *ExplainCtx
	if tr := get(box.D, "trace"); truthy(tr) {
		ctx = PrepareWith(CanvasRepo(repoName, false), newD("base", base, "form", idx(idx(res, "form"), "name")),
			asD(tr), nil)
	}
	cellsMu.Lock()
	cellsBuilds.Set(key, cellsEntry{box, ctx})
	for cellsBuilds.Len() > cellsCacheMax {
		cellsBuilds.Delete(cellsBuilds.Keys()[0])
	}
	cellsMu.Unlock()
	return box, ctx
}

// cellRC – «строка:колонка» → (строка, колонка): int() Python.
func cellRC(cell string) (int, int) {
	ps := strings.Split(cell, ":")
	if len(ps) < 2 {
		py.Throw("ValueError", "not enough values to unpack (expected 2, got "+itoa(len(ps))+")")
	}
	return pyInt(ps[0]), pyInt(ps[1])
}

// CellsRun – run: от чего зависит ячейка cell («строка:колонка» узла листа) листа элемента element → дерево
// (ExplainCell).
func CellsRun(repoName, base, form string, answers D, element, cell string, profile D, sessionDate string) D {
	box, ctx := CellsBuild(repoName, base, form, answers, profile, sessionDate)
	sheets := orD(get(box.D, "sheets"))
	var node any = get(sheets, element)
	if !truthy(node) {
		node = nil
		if vs := sheets.Values(); len(vs) > 0 {
			node = vs[0]
		}
	}
	if node == nil && box.Dcs != nil && box.Dcs.Len() > 0 {
		// лист отчёта на СКД – по схеме: поле ячейки, колонка запроса, таблицы конфигурации (dcscell)
		return cellsExplainDcs(repoName, box, element, cell)
	}
	if node == nil || ctx == nil {
		return newD("error", "лист не сформирован")
	}
	r, c := cellRC(cell)
	hit := cellAt(asD(node), r, c)
	if hit == nil {
		return newD("cell", newD("r", r, "c", c, "text", ""), "static", true)
	}
	return ExplainCell(box, ctx, hit)
}

// cellsExplainDcs – explain_dcs: ячейка листа СКД → DcsExplain; обработчик ПриКомпоновкеРезультата – по модулю
// объекта отчёта.
func cellsExplainDcs(repoName string, box *CellsBox, element, cell string) D {
	d, ok := box.Dcs.Get(element)
	if !ok || d == nil {
		d = box.Dcs.Values()[0]
	}
	r, c := cellRC(cell)
	var texts []string
	if d.Object != "" {
		if catchPy(func() {
			t, name, ok := strings.Cut(d.Object, ".")
			if !ok {
				py.Throw("ValueError", "not enough values to unpack (expected 2, got 1)")
			}
			for _, x := range must(CanvasRepo(repoName, false).ModuleTexts("object", t, name)) {
				texts = append(texts, x.Text)
			}
		}) != nil { // модуль не прочитан: без заметки об обработчике
			texts = nil
		}
	}
	return DcsExplain(d, r, c, "", texts)
}

// cellAt – _cell_at: ячейка узла листа, которая покрывает (r, c) с учётом объединения.
func cellAt(node D, r, c int) D {
	for _, x := range items(get(node, "cells")) {
		rs, cs := 1, 1
		if v := get(x, "rs"); truthy(v) {
			rs = jint(v)
		}
		if v := get(x, "cs"); truthy(v) {
			cs = jint(v)
		}
		xr, xc := jint(idx(x, "r")), jint(idx(x, "c"))
		if xr <= r && r < xr+rs && xc <= c && c < xc+cs {
			return asD(x)
		}
	}
	return nil
}

// ---------- журнал ячеек ----------

// cellLog – Log: журнал ячеек по вызовам: условия, присваивания и проходы циклов – по порядку (seq).
type cellLog struct {
	conds, sets, iters map[int][]any
	starts             map[int]int
	outs               []any
}

func newCellLog(cl D) *cellLog {
	g := &cellLog{conds: map[int][]any{}, sets: map[int][]any{}, iters: map[int][]any{}, starts: map[int]int{}}
	for _, x := range items(get(cl, "conds")) {
		c := jint(at(x, 1))
		g.conds[c] = append(g.conds[c], x)
	}
	for _, x := range items(get(cl, "sets")) {
		c := jint(at(x, 1))
		g.sets[c] = append(g.sets[c], x)
	}
	for _, x := range items(get(cl, "iters")) {
		c := jint(at(x, 1))
		g.iters[c] = append(g.iters[c], x)
	}
	for _, x := range items(get(cl, "starts")) {
		g.starts[jint(at(x, 0))] = jint(at(x, 1))
	}
	g.outs = items(get(cl, "outs"))
	return g
}

// start – starts.get(call, dflt).
func (g *cellLog) start(call, dflt int) int {
	if v, ok := g.starts[call]; ok {
		return v
	}
	return dflt
}

// cellLast – Log.last: последняя запись строки line в окне [lo, hi); nil – None.
func cellLast(rows []any, line, lo, hi int) any {
	for i := len(rows) - 1; i >= 0; i-- {
		x := rows[i]
		if q := jint(at(x, 0)); q < hi && pyEq(at(x, 2), line) {
			if q >= lo {
				return x
			}
			return nil
		}
	}
	return nil
}

// cellStmtLines – _stmt_lines: строки операторов блока (вглубь) – чтобы знать, какие внутри цикла.
func cellStmtLines(block any, out map[int]bool) map[int]bool {
	if out == nil {
		out = map[int]bool{}
	}
	for _, s := range items(block) {
		if !truthy(s) {
			continue
		}
		switch tk(s) {
		case "if":
			for _, br := range items(tt(s, 1)) {
				if l, ok := lineOf(Tuple{tt(br, 2)}); ok {
					out[l] = true
				}
				cellStmtLines(tt(br, 1), out)
			}
			cellStmtLines(tt(s, 2), out)
		case "each", "for", "while":
			if l, ok := lineOf(s); ok {
				out[l] = true
			}
			cellStmtLines(loopBody(s), out)
		case "try":
			cellStmtLines(tt(s, 1), out)
			cellStmtLines(tt(s, 2), out)
		}
		if l, ok := lineOf(s); ok {
			out[l] = true
		}
	}
	return out
}

// ---------- код: что читает и что меняет ----------

// cellReads – _reads: переменные (корни), которые выражение читает, – в нижнем регистре.
func cellReads(e any, out map[string]bool) map[string]bool {
	t, ok := e.(Tuple)
	if !ok || len(t) == 0 {
		return out
	}
	switch tk(e) {
	case "n":
		out[pyStr(t[1])] = true
	case "m":
		cellReads(t[1], out)
	case "i":
		cellReads(t[1], out)
		cellReads(t[2], out)
	case "f":
		if tk(t[1]) != "n" {
			cellReads(t[1], out) // метод – его объект; имя процедуры – не переменная
		}
		for _, a := range items(t[2]) {
			cellReads(a, out)
		}
	default:
		for _, x := range t[1:] {
			switch x.(type) {
			case Tuple:
				cellReads(x, out)
			case L:
				for _, y := range items(x) {
					cellReads(y, out)
				}
			}
		}
	}
	return out
}

// cellRoot – _root: корень цели присваивания (переменная); ok=false – None.
func cellRoot(e any) (string, bool) {
	for truthy(e) && (tk(e) == "m" || tk(e) == "i") {
		e = tt(e, 1)
	}
	if truthy(e) && tk(e) == "n" {
		return pyStr(tt(e, 1)), true
	}
	return "", false
}

// cellExits – _exits: в блоке (вглубь, кроме вложенных циклов) есть выход: Возврат, исключение, Прервать, Продолжить
// – ветка, которую не взяли, могла бы не дать дойти до оператора.
func cellExits(block any) bool {
	for _, s := range items(block) {
		if !truthy(s) {
			continue
		}
		switch tk(s) {
		case "ret", "raise", "cont", "brk":
			return true
		case "if":
			for _, br := range items(tt(s, 1)) {
				if cellExits(tt(br, 1)) {
					return true
				}
			}
			if cellExits(tt(s, 2)) {
				return true
			}
		case "try":
			if cellExits(tt(s, 1)) || cellExits(tt(s, 2)) {
				return true
			}
		}
	}
	return false
}

// areaParam – _area_param: присваивание параметру области: Область.Параметры.Имя = ... (Имя – из names).
func areaParam(target any, names map[string]bool) bool {
	if tk(target) != "m" || !names[pyStr(tt(target, 2))] {
		return false
	}
	p := tt(target, 1)
	return tk(p) == "m" && (pyEq(tt(p, 2), "параметры") || pyEq(tt(p, 2), "parameters"))
}

// ---------- исполненный путь процедуры ----------

// wfork – развилка над оператором: оператор «Если», номер взятой ветки (-1 – Иначе), записи условий; или цикл.
type wfork struct {
	loop  bool
	s     any
	taken int
	rows  []any
}

// wstep – исполненный оператор с развилками над ним; decision – сама развилка (s – оператор «Если»).
type wstep struct {
	s        any
	decision bool
	forks    []*wfork
}

// cellWalk – Walk: исполненные операторы процедуры вызова call в окне журнала до hi (и до оператора строки stop
// включительно). Ветки – по итогам условий в журнале ячеек; в цикле на пути к stop – проход, в котором исполнялся stop,
// в остальных циклах – последний.
type cellWalk struct {
	log        *cellLog
	call       int
	hi, stop   int // stop 0 – None
	conds      []any
	sets       []any
	lo         map[int]int // строка → начало окна (проход цикла на пути)
	start      int
	out        []wstep
	done       bool
	ret        any
	condsCache map[int]any
}

func newCellWalk(log *cellLog, call int, body any, hi, stop int) *cellWalk {
	w := &cellWalk{log: log, call: call, hi: hi, stop: stop, conds: log.conds[call], sets: log.sets[call],
		lo: map[int]int{}}
	start := log.start(call, 0)
	var path []any
	if stop != 0 {
		path = FindPath(body, stop)
	}
	for _, step := range path {
		if tk(step) != "loop" {
			continue
		}
		s := tt(step, 1)
		l, _ := lineOf(s)
		if it := cellLast(log.iters[call], l, start, hi); it != nil {
			for ln := range cellStmtLines(loopBody(s), nil) {
				w.lo[ln] = jint(at(it, 0))
			}
		}
	}
	w.start = start
	w.block(body, nil)
	return w
}

func (w *cellWalk) loOf(line int) int {
	if v, ok := w.lo[line]; ok {
		return v
	}
	return w.start
}

func (w *cellWalk) cond(line int) any { return cellLast(w.conds, line, w.loOf(line), w.hi) }

// value – значение присваивания строки line (None – nil).
func (w *cellWalk) value(line int) any {
	if x := cellLast(w.sets, line, w.loOf(line), w.hi); x != nil {
		return at(x, 3)
	}
	return nil
}

// src – источники числа присваивания (данные примера, из которых оно получилось), если есть.
func (w *cellWalk) src(line int) any {
	if x := cellLast(w.sets, line, w.loOf(line), w.hi); x != nil && len(items(x)) > 4 {
		return at(x, 4)
	}
	return nil
}

func (w *cellWalk) block(block any, forks []*wfork) {
	for _, s := range items(block) {
		if w.done || !truthy(s) {
			continue
		}
		k := tk(s)
		switch k {
		case "if":
			taken, has := 0, false
			var rows []any
			brs := items(tt(s, 1))
			for i, br := range brs {
				x := w.cond(jint(tt(br, 2)))
				if x == nil {
					break
				}
				rows = append(rows, x)
				if !pyEq(at(x, 3), 2) { // Истина или неизвестно – эта ветка
					taken, has = i, true
					break
				}
			}
			if len(rows) == 0 {
				continue // до условия не дошли
			}
			if !has && len(rows) == len(brs) {
				taken, has = -1, true
			}
			if !has {
				continue
			}
			f := append(slices.Clip(forks), &wfork{s: s, taken: taken, rows: rows})
			w.out = append(w.out, wstep{s: s, decision: true, forks: f}) // развилка – и без операторов в ветке
			if taken >= 0 {
				w.block(tt(brs[taken], 1), f)
			} else {
				w.block(tt(s, 2), f)
			}
		case "each", "for", "while":
			w.block(loopBody(s), append(slices.Clip(forks), &wfork{loop: true, s: s}))
		case "try":
			w.block(tt(s, 1), forks)
		case "set", "call", "ret", "raise":
			w.out = append(w.out, wstep{s: s, forks: forks})
			if l, ok := lineOf(s); ok && w.stop != 0 && l == w.stop {
				w.done = true
			} else if k == "ret" {
				w.done, w.ret = true, s
			}
		}
		if k == "cont" || k == "brk" {
			return
		}
	}
}

// ---------- дерево ----------

// cellTree – Tree: дерево среза по журналу ячеек.
type cellTree struct {
	j   D
	log *cellLog
	jr  *Journal
	cd  *Code
	say *Say
	n   int
}

func newCellTree(box *CellsBox, ctx *ExplainCtx) *cellTree {
	j := asD(idx(box.D, "trace"))
	t := &cellTree{j: j, log: newCellLog(asD(idx(j, "cells")))}
	t.jr = NewJournal(j)
	t.cd = NewCode(t.jr, ctx.Src, ctx.Meta, ctx.Form, ctx.FoSyn, ctx.EnumValues, ctx.Own)
	t.say = NewSay("common", nil, nil, ctx.FoSyn, ctx.EnumValues, nil, nil)
	return t
}

func (t *cellTree) nid() string {
	t.n++
	return "n" + itoa(t.n)
}

// where – модуль и процедура вызова («Модуль формы.Имя, стр. N»); line 0 – без строки.
func (t *cellTree) where(call, line int) string {
	mi := t.jr.module(call)
	mod := mi.mod
	if mi.kind == "form" {
		mod = "Модуль формы"
	}
	s := mod + "." + mi.name
	if line != 0 {
		s += ", стр. " + itoa(line)
	}
	return s
}

func (t *cellTree) title(call int) string { return upFirst(humanize(t.jr.module(call).name)) }

var forkResult = map[int]string{1: "да", 2: "нет", 4: "?"}

// fork – развилка: условие взятой ветки словами (у Иначе – невзятые условия с отрицанием), итог, операнды.
func (t *cellTree) fork(s any, taken int, rows []any) D {
	branches := items(tt(s, 1))
	var text, res string
	var ln any
	var ops []any
	if taken >= 0 {
		br := branches[taken]
		ln = tt(br, 2)
		text = t.say.cond(tt(br, 0), false)
		last := rows[len(rows)-1]
		ops = items(at(last, 4))
		r, ok := forkResult[jint(at(last, 3))]
		if !ok {
			py.Throw("KeyError", pyStr(at(last, 3)))
		}
		res = r
	} else {
		ln = tt(branches[len(branches)-1], 2)
		var ps []string
		for _, br := range branches {
			ps = append(ps, t.say.cond(tt(br, 0), true))
		}
		text = strings.Join(ps, " и ")
		for _, r := range rows {
			ops = append(ops, items(at(r, 4))...)
		}
		res = "иначе"
	}
	seen, vals := map[string]bool{}, newL()
	for _, o := range ops {
		if k := keyOf(at(o, 0)); !seen[k] {
			seen[k] = true
			vals.Append(o)
		}
	}
	other := newL()
	for i, br := range branches {
		if i != taken {
			other.Append(t.say.cond(tt(br, 0), false))
		}
	}
	if taken >= 0 && truthy(tt(s, 2)) {
		other.Append("иначе")
	}
	var code string
	if taken >= 0 {
		var cs []string
		for _, br := range branches[:max(taken, 0)+1] {
			cs = append(cs, CodeText(tt(br, 0)))
		}
		code = "Если " + strings.Join(cs, " ИначеЕсли ")
	} else {
		var cs []string
		for _, br := range branches {
			cs = append(cs, CodeText(tt(br, 0)))
		}
		code = "Иначе (" + strings.Join(cs, "; ") + ")"
	}
	unsure := false
	for _, r := range rows {
		if pyEq(at(r, 3), 4) {
			unsure = true
		}
	}
	return newD("id", t.nid(), "kind", "fork", "text", text, "result", res, "vals", vals, "line", ln, "code", code,
		"other", other, "unsure", unsure, "kids", newL())
}

// kidsAt – вызовы конфигурации из строки line вызова call в окне [lo, hi).
func (t *cellTree) kidsAt(call, line, lo, hi int) []int {
	var out []int
	for _, c := range t.jr.Kids[call] {
		if q := t.log.start(c, -1); t.jr.Line[c] == line && lo <= q && q < hi {
			out = append(out, c)
		}
	}
	return out
}

var moveKinds = map[string]string{"set": "set", "call": "call", "ret": "ret", "raise": "raise"}

func (t *cellTree) move(call int, w *cellWalk, s any, depth int) D {
	k := tk(s)
	line, _ := lineOf(s)
	kind, ok := moveKinds[k]
	if !ok {
		py.Throw("KeyError", py.ReprStr(k))
	}
	id := t.nid()
	code := CodeText(tt(s, 1))
	if k == "set" {
		code += " = " + CodeText(tt(s, 2))
	}
	node := newD("id", id, "kind", kind, "line", lineAny(s), "code", code, "kids", newL())
	if k == "set" {
		node.Set("target", CodeText(tt(s, 1)))
		node.Set("value", w.value(line))
		if src := w.src(line); truthy(src) {
			node.Set("src", src)
		}
	}
	lo := w.loOf(line)
	ks := t.kidsAt(call, line, lo, w.hi)
	if len(ks) > 2 {
		ks = ks[:2]
	}
	kids := asL(idx(node, "kids"))
	for _, c := range ks {
		var sub D
		lazy := true
		if depth < cellsSubDepth {
			sub = t.proc(c, cellsInf, 0, depth+1, nil)
			lazy = sub == nil
		}
		subKids := newL()
		if sub != nil && truthy(get(sub, "kids")) {
			subKids = asL(get(sub, "kids"))
		}
		kids.Append(newD("id", t.nid(), "kind", "proc", "text", t.title(c), "where", t.where(c, 0), "kids", subKids,
			"lazy", lazy))
	}
	return node
}

// branchConds – условия веток развилки до взятой (у Иначе – все).
func branchConds(f *wfork) []any {
	brs := items(tt(f.s, 1))
	if f.taken >= 0 {
		brs = brs[:min(f.taken+1, len(brs))]
	}
	out := make([]any, len(brs))
	for i, br := range brs {
		out[i] = tt(br, 0)
	}
	return out
}

// proc – срез процедуры вызова: от оператора stop (у вызова без stop – от исполненного Возврат) назад; seeds – имена
// параметров области ячейки (nil – не ячейка). nil – None (кода нет или дерево переполнено).
func (t *cellTree) proc(call, hi, stop, depth int, seeds map[string]bool) D {
	_, body := t.cd.procAST(call)
	if !truthy(body) || t.n > cellsMaxNodes {
		return nil
	}
	w := newCellWalk(t.log, call, body, hi, stop)
	if len(w.out) == 0 {
		return newD("kids", newL())
	}
	need, keep := map[string]bool{}, make([]bool, len(w.out))
	last := len(w.out) - 1
	target := w.out[last]
	if target.decision {
		return newD("kids", newL()) // до оператора вывода (Возврат) по журналу не дошли
	}
	if seeds != nil {
		// ячейка: присваивания параметрам её области – последние до вывода
		hit := map[string]bool{}
		for i := last - 1; i >= 0; i-- {
			st := w.out[i]
			if st.decision || tk(st.s) != "set" {
				continue
			}
			tg := tt(st.s, 1)
			if areaParam(tg, seeds) && !hit[pyStr(tt(tg, 2))] {
				hit[pyStr(tt(tg, 2))] = true
				keep[i] = true
				cellReads(tt(st.s, 2), need)
			}
		}
	} else if tk(target.s) == "ret" {
		cellReads(tt(target.s, 1), need)
	}
	keep[last] = true
	for _, f := range target.forks {
		if !f.loop {
			for _, c := range branchConds(f) {
				cellReads(c, need)
			}
		}
	}
	for i := last - 1; i >= 0; i-- {
		st := w.out[i]
		if keep[i] {
			continue
		}
		hit := false
		switch {
		case st.decision:
			f := st.forks[len(st.forks)-1]
			brs := items(tt(st.s, 1))
			for j, br := range brs {
				if j != f.taken && cellExits(tt(br, 1)) {
					hit = true
				}
			}
			if f.taken >= 0 && cellExits(tt(st.s, 2)) {
				hit = true
			}
		case tk(st.s) == "set":
			if r, ok := cellRoot(tt(st.s, 1)); ok && need[r] {
				hit = true
				if tk(tt(st.s, 1)) == "n" {
					delete(need, r)
				}
				cellReads(tt(st.s, 2), need)
			}
		case tk(st.s) == "call":
			got := cellReads(tt(st.s, 1), map[string]bool{})
			for g := range got {
				if need[g] {
					hit = true
				}
			}
			if hit {
				for g := range got {
					need[g] = true
				}
			}
		}
		if hit {
			keep[i] = true
			for _, f := range st.forks {
				if !f.loop {
					for _, c := range branchConds(f) {
						cellReads(c, need)
					}
				}
			}
		}
	}
	// дерево: развилки взятых веток над оставленными операторами – по порядку кода
	root := newD("kids", newL())
	made := map[*wfork]D{}
	for i, st := range w.out {
		if !keep[i] || t.n > cellsMaxNodes {
			continue
		}
		parent := root
		for _, f := range st.forks {
			if f.loop {
				continue
			}
			n, ok := made[f]
			if !ok {
				n = t.fork(f.s, f.taken, f.rows)
				made[f] = n
				asL(idx(parent, "kids")).Append(n)
			}
			parent = n
		}
		if st.decision {
			continue // развилка уже в дереве (made)
		}
		if i == last && seeds != nil {
			asL(idx(parent, "kids")).Append(newD("id", t.nid(), "kind", "out", "line", lineAny(st.s),
				"code", CodeText(tt(st.s, 1)), "kids", newL()))
		} else {
			asL(idx(parent, "kids")).Append(t.move(call, w, st.s, depth))
		}
	}
	return root
}

// path – вызовы от команды до вывода: у каждого – условия над строкой следующего вызова (как вышли).
func (t *cellTree) path(stack []any, line int) L {
	out := newL()
	for i := 0; i < len(stack)-1; i++ {
		call, child := jint(stack[i]), jint(stack[i+1])
		atLine := t.jr.Line[child]
		_, body := t.cd.procAST(call)
		var p []any
		var w *cellWalk
		if truthy(body) {
			p = FindPath(body, atLine)
			w = newCellWalk(t.log, call, body, t.log.start(child, cellsInf), atLine)
		}
		conds := newL()
		if len(p) > 0 {
			for _, step := range p[:len(p)-1] {
				if tk(step) != "if" {
					continue
				}
				s, it := tt(step, 1), jint(tt(step, 2))
				brs := items(tt(s, 1))
				if it >= 0 {
					brs = brs[:min(it+1, len(brs))]
				}
				var rows []any
				for _, br := range brs {
					if x := w.cond(jint(tt(br, 2))); x != nil {
						rows = append(rows, x)
					}
				}
				if len(rows) > 0 {
					conds.Append(t.fork(s, it, rows))
				}
			}
		}
		out.Append(newD("id", t.nid(), "kind", "proc", "text", t.title(call), "where", t.where(call, atLine),
			"kids", conds))
	}
	return out
}

// lowerSet – {p.lower() for p in xs}.
func lowerSet(v any) map[string]bool {
	out := map[string]bool{}
	for _, p := range items(v) {
		out[py.Lower(pyStr(p))] = true
	}
	return out
}

// ExplainCell – explain_cell: ячейка узла листа (с номером вывода "k") → {"cell", "path": вызовы до вывода, "tree":
// срез процедуры вывода, "proc": она словами, "params": параметры области этого вывода, "data": записи базы,
// прочитанные при формировании}.
func ExplainCell(box *CellsBox, ctx *ExplainCtx, cell D) D {
	j := orD(get(box.D, "trace"))
	cl := orD(get(j, "cells"))
	k := get(cell, "k")
	head := newD("r", idx(cell, "r"), "c", idx(cell, "c"), "text", or(get(cell, "text"), ""))
	outs := items(get(cl, "outs"))
	if k == nil || jint(k) >= len(outs) {
		return newD("cell", head, "static", true)
	}
	o := items(at(outs, jint(k)))
	seq, stack, line, kind, params := o[0], items(o[1]), o[2], o[3], o[4]
	t := newCellTree(box, ctx)
	names := lowerSet(get(cell, "kp"))
	leaf := -1
	if len(stack) > 0 {
		leaf = jint(stack[len(stack)-1])
	}
	var tree D
	if leaf >= 0 {
		tree = t.proc(leaf, jint(seq), jint(line), 0, names)
	}
	kids := newL()
	if tree != nil && truthy(get(tree, "kids")) {
		kids = asL(get(tree, "kids"))
	}
	path := newL()
	if len(stack) > 0 {
		path = t.path(stack, jint(line))
	}
	var proc any
	if leaf >= 0 {
		proc = newD("text", t.title(leaf), "where", t.where(leaf, jint(line)))
	}
	ch := dcopy(head)
	ch.Set("params", or(get(cell, "kp"), newL()))
	return newD("cell", ch, "path", path, "proc", proc, "params", params, "kind", kind, "tree", kids,
		"src", strs(sortedSet(cellSrc(cl, jint(k), names, kids, pyStr(get(head, "text"))))),
		"data", cellData(items(or(get(box.D, "values"), newL()))))
}

// cellSrc – _cell_src: из каких данных примера значение ячейки (ответы «источник#запись»): числа параметров её области
// при выводе (out_src); значение – строка (Формат) – источники чисел среза. Нет числа в ячейке – только числа
// параметров.
func cellSrc(cl D, k int, names map[string]bool, kids L, text string) map[string]bool {
	got := map[string]bool{}
	for _, x := range items(get(cl, "out_src")) {
		if jint(at(x, 0)) != k {
			continue
		}
		src := asD(at(x, 1))
		for p, ss := range src.All() {
			if names[p] {
				for _, s := range items(ss) {
					got[pyStr(s)] = true
				}
			}
		}
	}
	if len(got) == 0 && strings.IndexFunc(text, py.IsDigit) >= 0 {
		cellTexts(items(kids), map[string]bool{}, got)
	}
	return got
}

// cellTexts – _texts: значения среза словами (присваивания, операнды развилок) и источники чисел в нём.
func cellTexts(nodes []any, texts, src map[string]bool) map[string]bool {
	for _, n := range nodes {
		if v := get(n, "value"); truthy(v) {
			texts[pyStr(v)] = true
		}
		for _, o := range items(get(n, "vals")) {
			texts[pyStr(at(o, 1))] = true
		}
		for _, s := range items(get(n, "src")) {
			src[pyStr(s)] = true
		}
		cellTexts(items(get(n, "kids")), texts, src)
	}
	return texts
}

// cellData – _data: записи базы, прочитанные при формировании: регистры – по записям (поля: подпись, значение,
// источник#запись – ответ мастера sample:).
func cellData(values []any) L {
	recs := py.NewDict[string, D]()
	for _, v := range values {
		rec := orD(get(v, "record"))
		if !pyEq(get(rec, "kind"), "reg") {
			continue
		}
		id := idx(rec, "id")
		x, ok := recs.Get(keyOf(id))
		if !ok {
			x = newD("id", id, "obj", get(rec, "obj"), "title", get(rec, "title"), "qual", or(get(rec, "qual"), newL()),
				"fields", newL())
			recs.Set(keyOf(id), x)
		}
		val := or(get(v, "value"), newD())
		var text any = val
		if isD(val) {
			text = get(val, "text")
		}
		label := ""
		if truthy(get(v, "key")) {
			label = pyStr(idx(v, "key")) + "#" + pyStr(idx(v, "rec"))
		}
		asL(idx(x, "fields")).Append(newL(get(v, "title"), text, label))
	}
	out := newL()
	for _, x := range recs.Values() {
		out.Append(x)
	}
	return out
}

// ---------- кратко: словами для аналитика (модель – сервис cells_explain) ----------

// BriefVersion – правка промпта, входа или схемы – новая версия: старые ответы в кеше не берутся.
const BriefVersion = 10

// BriefSystem – системный промпт краткого объяснения ячейки.
const BriefSystem = "Ты объясняешь аналитику 1С, как в ячейке отчёта получилось это значение и от чего оно зависит. Тебе " +
	"дают: отчёт и ячейку; настройки отчёта (s\u2026); структуру отчёта – его строки и колонки (t\u2026); записи " +
	"базы, прочитанные при формировании (r\u2026, их поля – r\u2026.1, r\u2026.2); у строки и колонки ячейки – их настройки " +
	"(t13.1), как берутся их данные; из какого поля взято значение, если это известно; и как 1С получила " +
	"значение – по шагам деревом (e\u2026).\n\nОтвет:\n- steps – 2–4 шага, как взялось значение, по данным и " +
	"по порядку: что задаёт строка, что – колонка, какие записи базы берутся (по каким их значениям) " +
	"и какое их поле попадает в ячейку (если во входе сказано, из какого поля взято значение, – только " +
	"это поле). Шаг – одна короткая фраза, до 15 слов. В шаге строки и шаге колонки – только что они " +
	"задают (статья, месяц), без отборов и настроек; откуда значение отбора (настройка отчёта или отбор " +
	"строки) – один раз, в шаге, где берётся запись, и больше нигде не повторяй.\n- depends – одна короткая " +
	"фраза: от чего зависит значение («Зависит от \u2026»), только объекты, которые его меняют.\n\nОбъекты пиши " +
	"метками в фигурных скобках: {s7}, {t13}, {r5}, {r5.1}. Страница покажет на месте метки название " +
	"объекта (у настройки – её значение), по нему аналитик перейдёт к правке. Поэтому:\n- не пиши название " +
	"объекта рядом с его меткой – ни до, ни после, ни в кавычках, ни пересказом: метка уже его показывает. " +
	"«Строка {t13} задаёт статью», а не «Строка {t13} задаёт статью «Закупка молока»» и не «\u2026 задаёт " +
	"статью закупки молока»;\n- поле записи – меткой поля ({r5.1}), запись целиком – меткой записи ({r5}); " +
	"какая запись берётся – прямо: «Берётся запись {r5} этой статьи по сценарию {s7}», без «соответствует», " +
	"«совпадает», «подходит»;\n- каждый объект, о котором шаг, – меткой; без метки – только значения (даты, " +
	"месяцы, числа);\n- перед меткой – что это, словами в нужном падеже: «месяца колонки {t5}», «статьи " +
	"строки {t13}», «сценария {s7}», а не «Зависит от {t5}».\n\nПример формы ответа (другой отчёт):\nsteps: " +
	"[\"Строка {t3} – номенклатура, по которой отбираются продажи.\", \"Колонка {t6} – склад «Центральный».\", " +
	"\"Складываются записи {r2} и {r4} этой номенклатуры за период {s1}.\", \"В ячейку – сумма их {r2.1}.\"]\ndepends: " +
	"\"Зависит от {r2.1} и {r4.1}, номенклатуры строки {t3} и периода {s1}.\"\n\nЯчейка не число:\n- текст " +
	"(подпись строки, заголовок колонки) – откуда эта подпись: какой элемент структуры её задаёт; записи " +
	"базы и их поля не упоминай – значение не из них;\n- пусто – почему пусто, одной-двумя фразами по " +
	"логике (например, у группы статей своего значения нет); записи, которые в ячейку не попали, не перечисляй.\n\nПравила:\n- " +
	"Настройки строки и колонки (t13.1) – как их видит аналитик; откуда значение отбора записи, по одной " +
	"подписи настройки не заключай: называй источник, только если он виден из логики (e\u2026) или из записи. " +
	"Отбор, значение которого совпадает с настройкой отчёта (s\u2026), – меткой этой настройки.\n- Не пиши " +
	"«для ячейки», «в ячейке», где речь и так о ней: «Строка {t13} задаёт статью», а не «\u2026 статью бюджетов " +
	"для ячейки».\n- Только то, что есть во входе: не придумывай отборов, периодов и связей, которых во " +
	"входе нет. О самом входе не пиши: чего в нём нет, что не указано или неизвестно.\n- Не пересказывай, " +
	"как 1С это делает (сопоставляет, ищет, использует, помещает, выводит), и технических подробностей, " +
	"которые не меняют значение (флаги, постфиксы, знак, проверки): только данные – что откуда взялось.\n- " +
	"Не пиши слов «код», «процедура», «функция», «переменная», «вызов», «условие», «ветка», «шаг», «журнал», " +
	"«ресурс», «показатель «Сумма»», «строка данных», «сейчас», «текущий», «при некоторых данных», «в " +
	"некоторых случаях».\n- Значения перечислений – словами, числа – как в 1С: «550 000», даты – «октябрь " +
	"2026 г.».\n- По-русски, просто и коротко, как объяснял бы коллеге."

// BriefSchema – схема ответа модели: шаги и «от чего зависит».
func BriefSchema() D {
	return newD("type", "object", "additionalProperties", false, "required", newL("steps", "depends"),
		"properties", newD("steps", newD("type", "array", "items", newD("type", "string")),
			"depends", newD("type", "string")))
}

var (
	cellReMark = pyre.MustCompile(`\{([str]\d{1,3}(?:\.\d{1,2})?)\}`, 0)
	reNum      = pyre.MustCompile(`-?[\d\s\xa0]+(?:,\d+)?`, 0)
	rePlain    = pyre.MustCompile(`[-\d\s,.]+`, 0)
	reBare     = pyre.MustCompile(`\s*\(?\b[stre]\d{1,3}(?:\.\d{1,2})?\b\)?`, 0)
	reWS2      = pyre.MustCompile(`\s{2,}`, 0)
	rePunct    = pyre.MustCompile(`\s+([.,;:])`, 0)
	reRefN     = pyre.MustCompile(`(?:№|\s)(\d+)$`, 0)
	reDate3    = pyre.MustCompile(`(\d\d)\.(\d\d)\.(\d{4})`, 0)
	rePart     = pyre.MustCompile(`#[^:]*:`, 0)
)

var briefOpaque = map[string]bool{"ТаблицаЗначений": true, "Структура": true, "ФиксированнаяСтруктура": true,
	"Соответствие": true, "ФиксированноеСоответствие": true, "Массив": true, "ФиксированныйМассив": true,
	"СписокЗначений": true, "ДеревоЗначений": true, "объект": true}

const (
	briefLines = 160 // строк логики во входе
	namePrefix = 60  // наименование 1С элемента структуры: по его началу – в значениях среза ячейки
)

var settingWords = map[string]string{"fattr": "Настройка отчёта", "param": "Параметр открытия формы",
	"const": "Константа"}

var ofKind = map[string]string{"РегистрНакопления": "регистра накопления", "РегистрСведений": "регистра сведений",
	"РегистрБухгалтерии": "регистра бухгалтерии", "РегистрРасчета": "регистра расчёта"}

// briefSetting – настройка, с которой сформирован отчёт (_settings).
type briefSetting struct {
	kind, name, title, full, value string
}

// briefSettings – _settings: реквизиты формы, параметры открытия, константы – что прочитано при формировании и
// известно (не коллекция, не «неизвестно»).
func briefSettings(j D, ctx *ExplainCtx) []briefSetting {
	var out []briefSetting
	seen := map[[2]string]bool{}
	for _, r := range items(get(j, "reads")) {
		kind, key, name := pyStr(at(r, 1)), at(r, 2), at(r, 3)
		v, ok := at(r, 5).(string)
		if (kind != "param" && kind != "fattr" && kind != "const") || !ok {
			continue
		}
		if v == "неизвестно" || v == "«»" || v == "Неопределено" || v == "ТабличныйДокумент" || briefOpaque[v] {
			continue
		}
		var aTitle, aName string
		if ks, isStr := key.(string); isStr && ctx.Form != nil && ctx.Form.Attrs != nil {
			if a, ok := ctx.Form.Attrs.Get(ks); ok && a != nil {
				aTitle, aName = a.Title, a.Name
			}
		}
		title := aTitle
		if title == "" {
			n := pyStr(key)
			if truthy(name) {
				n = pyStr(name)
			}
			title = humanize(n)
		}
		title = upFirst(title)
		if strings.HasPrefix(v, "«") && strings.HasSuffix(v, "»") {
			v = py.Slice(v, 1, -1)
		}
		if k := [2]string{py.Lower(title), v}; !seen[k] {
			seen[k] = true
			nm := aName
			if nm == "" {
				if truthy(name) {
					nm = pyStr(name)
				} else {
					nm = pyStr(key)
				}
			}
			out = append(out, briefSetting{kind: kind, name: nm, title: title,
				full: settingWords[kind] + " «" + title + "»", value: v})
		}
	}
	return out
}

// structItem – элемент структуры отчёта (_structure).
type structItem struct {
	d             int
	line, full    string
	name          any
	c1, obj, path string
}

// briefStructure – _structure: структура отчёта – записи наборов деревом; у набора path пустой.
func briefStructure(sets any, enumValues EnumValuesFn) []structItem {
	var out []structItem
	kindWords := func(s, v any) string {
		var f any
		for _, x := range items(get(s, "fields")) {
			if pyEq(get(x, "name"), "ВидЭлемента") {
				f = x
				break
			}
		}
		enum := get(orD(get(orD(f), "type")), "enum")
		syn := ""
		if truthy(enum) && enumValues != nil {
			for _, ab := range enumValues(pyStr(enum)) {
				if py.Lower(ab[0]) == py.Lower(pyStr(v)) {
					syn = ab[1]
					break
				}
			}
		}
		t := syn
		if t == "" {
			t = humanize(pyStr(v))
		}
		return lowFirst(t)
	}
	var named func(recs any) bool
	named = func(recs any) bool {
		for _, r := range items(recs) {
			f := orD(get(r, "fields"))
			if truthy(get(f, "НаименованиеДляПечати")) || truthy(get(f, "Наименование")) || named(get(r, "kids")) {
				return true
			}
		}
		return false
	}
	var walk func(s, recs any, d int, path []string, head string, nums []string)
	walk = func(s, recs any, d int, path []string, head string, nums []string) {
		for i, r := range items(recs) {
			f := orD(get(r, "fields"))
			name := or(or(get(f, "НаименованиеДляПечати"), get(f, "Наименование")), "")
			num := append(slices.Clip(nums), itoa(i+1))
			if !truthy(name) {
				continue
			}
			kind := ""
			if truthy(get(f, "ВидЭлемента")) {
				kind = kindWords(s, idx(f, "ВидЭлемента"))
			}
			line := "«" + pyStr(name) + "»"
			if kind != "" {
				line += " – " + kind
			}
			full := pyStr(or(get(f, "Наименование"), ""))
			// наименование, которое строит сама 1С (вид и параметры элемента: «Измерение: Месяц, Период, Месяц»)
			more := ""
			if full != "" && !pyEq(full, name) && strings.Contains(full, ":") {
				more = "; в 1С: «" + py.Slice(full, 0, 90) + "»"
			}
			out = append(out, structItem{d: d, line: line + more,
				full: head + " › " + strings.Join(append(slices.Clip(path), line), " › "), name: name, c1: full,
				obj: pyStr(or(get(s, "obj"), "")), path: strings.Join(num, ".")})
			walk(s, get(r, "kids"), d+1, append(slices.Clip(path), "«"+pyStr(name)+"»"), head, num)
		}
	}
	for _, s := range items(sets) {
		if !named(get(s, "records")) {
			continue
		}
		// что это в 1С: вид объекта и его название, чей набор
		obj := pyStr(or(get(s, "obj"), ""))
		kind := ""
		if strings.Contains(obj, ".") {
			p, _, _ := strings.Cut(obj, ".")
			kind = humanize(p)
		}
		title := get(s, "title")
		if !truthy(title) {
			_, r, _ := strings.Cut(obj, ".")
			title = r
			if r == "" {
				title = obj
			}
		}
		head := pyStr(title)
		if kind != "" {
			head = kind + " «" + pyStr(title) + "»"
		}
		if truthy(get(s, "owner")) {
			head += " · " + pyStr(idx(s, "owner"))
		}
		out = append(out, structItem{d: 0, line: head, full: head, name: or(or(get(s, "title"), get(s, "obj")), ""),
			obj: obj})
		walk(s, get(s, "records"), 1, nil, head, nil)
	}
	return out
}

// treeLines – _tree_lines: логика для модели: строки с короткими id, без служебных шагов.
func treeLines(nodes []any, ids *int, d int, out []string) []string {
	for _, n := range nodes {
		if len(out) >= briefLines {
			break
		}
		k := pyStr(idx(n, "kind"))
		if v, isStr := get(n, "value").(string); k == "set" && isStr && briefOpaque[v] {
			proc := false
			for _, c := range items(get(n, "kids")) {
				if pyEq(idx(c, "kind"), "proc") {
					proc = true
					break
				}
			}
			if !proc {
				continue
			}
		}
		if k == "call" && !truthy(get(n, "kids")) {
			continue
		}
		*ids++
		e := "e" + itoa(*ids)
		var text string
		switch k {
		case "fork":
			var vs []string
			for _, ab := range items(get(n, "vals")) {
				xs := items(ab)
				if len(xs) != 2 {
					py.Throw("ValueError", "unpack")
				}
				vs = append(vs, pyStr(xs[0])+" = "+pyStr(xs[1]))
			}
			text = "условие выполнено: " + pyStr(get(n, "text"))
			if len(vs) > 0 {
				text += " (" + strings.Join(vs, "; ") + ")"
			}
		case "set":
			code := pyStr(getOr(n, "code", ""))
			if _, r, ok := strings.Cut(code, "="); ok {
				code = r
			}
			text = pyStr(get(n, "target")) + " = " + pyStr(get(n, "value")) + "  ← " + py.Strip(code)
		case "proc":
			text = "расчёт «" + pyStr(get(n, "text")) + "»:"
		case "ret":
			text = "возвращает " + pyStr(get(n, "code"))
		case "out":
			text = "выводит значение в ячейку"
		default:
			text = pyStr(or(get(n, "code"), ""))
		}
		out = append(out, strings.Repeat("  ", d)+e+" "+text)
		out = treeLines(items(get(n, "kids")), ids, d+1, out)
	}
	return out
}

// fmtComma2 – f"{x:,.2f}" Python.
func fmtComma2(x float64) string {
	switch {
	case math.IsNaN(x):
		return "nan"
	case math.IsInf(x, 1):
		return "inf"
	case math.IsInf(x, -1):
		return "-inf"
	}
	s := strconv.FormatFloat(x, 'f', 2, 64)
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	ip, fp := s[:len(s)-3], s[len(s)-3:]
	var b strings.Builder
	for i := range len(ip) {
		if i > 0 && (len(ip)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteByte(ip[i])
	}
	return sign + b.String() + fp
}

// numText – _num_text: число словами, как в 1С («550 000», «8 750,44»); не число – как есть.
func numText(v any) string {
	x, ok := parseFloat(strings.ReplaceAll(strings.ReplaceAll(pyStr(v), " ", ""), ",", "."))
	if !ok {
		return pyStr(v)
	}
	t := strings.ReplaceAll(strings.ReplaceAll(fmtComma2(x), ",", " "), ".", ",")
	if strings.HasSuffix(t, ",00") {
		return t[:len(t)-3]
	}
	return t
}

// cellMapItem – ячейка листа по журналу: значения её среза словами, источники числа, текст.
type cellMapItem struct {
	texts, src map[string]bool
	text       string
}

// cellmap – _cellmap: ячейки листа по журналу: (строка, колонка) → значения среза, источники числа, текст. Один раз на
// сборку.
func cellmap(box *CellsBox, ctx *ExplainCtx) map[[2]int]*cellMapItem {
	if box.cellmap != nil {
		return box.cellmap
	}
	cl := orD(get(orD(get(box.D, "trace")), "cells"))
	outs := items(get(cl, "outs"))
	var node any
	if vs := orD(get(box.D, "sheets")).Values(); len(vs) > 0 {
		node = vs[0]
	}
	t := newCellTree(box, ctx)
	m := map[[2]int]*cellMapItem{}
	for _, c := range items(get(orD(node), "cells")) {
		k := get(c, "k")
		if k == nil || jint(k) >= len(outs) {
			continue
		}
		o := items(at(outs, jint(k)))
		seq, stack, line := o[0], items(o[1]), o[2]
		names := lowerSet(get(c, "kp"))
		t.n = 0
		var tree D
		if len(stack) > 0 {
			tree = t.proc(jint(stack[len(stack)-1]), jint(seq), jint(line), 0, names)
		}
		kids := newL()
		if tree != nil && truthy(get(tree, "kids")) {
			kids = asL(get(tree, "kids"))
		}
		texts := cellTexts(items(kids), map[string]bool{}, map[string]bool{})
		if len(stack) > 0 {
			cellTexts(items(t.path(stack, jint(line))), texts, map[string]bool{})
		}
		text := pyStr(or(get(c, "text"), ""))
		m[[2]int{jint(idx(c, "r")), jint(idx(c, "c"))}] = &cellMapItem{texts: texts,
			src: cellSrc(cl, jint(k), names, kids, text), text: text}
	}
	box.cellmap = m
	return m
}

type rcSet = map[[2]int]bool

// structHit – _struct_hit: ячейки, срез которых читал элемент структуры x: его наименование 1С или наименование для
// печати строкой.
func structHit(x structItem, m map[[2]int]*cellMapItem) rcSet {
	pre, name := py.Slice(x.c1, 0, namePrefix), "«"+pyStr(x.name)+"»"
	out := rcSet{}
	if x.path == "" {
		return out
	}
	for rc, c := range m {
		for t := range c.texts {
			if (pre != "" && strings.HasPrefix(t, pre)) || t == name {
				out[rc] = true
				break
			}
		}
	}
	return out
}

func plural(n int, one, few, many string) string {
	switch {
	case n%10 == 1 && n%100 != 11:
		return one
	case 2 <= n%10 && n%10 <= 4 && !(12 <= n%100 && n%100 <= 14):
		return few
	}
	return many
}

func rcSubset(a, b rcSet) bool {
	for x := range a {
		if !b[x] {
			return false
		}
	}
	return true
}

// scopeWords – _scope: на что влияет: ячейки hit словами относительно ячейки here; nums – ячейки листа с числами;
// wide – все числа листа в hit – «все числа отчёта»; whole – меняется сам лист.
func scopeWords(hit rcSet, here [2]int, nums rcSet, whole, wide bool) string {
	if len(hit) == 0 {
		return ""
	}
	if whole {
		return "весь отчёт"
	}
	if len(hit) == 1 && hit[here] {
		return "эта ячейка"
	}
	if wide && len(nums) > 1 && rcSubset(nums, hit) {
		return "все числа отчёта"
	}
	rows, cols := map[int]bool{}, map[int]bool{}
	for rc := range hit {
		rows[rc[0]] = true
		cols[rc[1]] = true
	}
	sub := func(i int) bool {
		for x := range nums {
			if x[i] == here[i] && !hit[x] {
				return false
			}
		}
		return true
	}
	if len(rows) == 1 && rows[here[0]] && sub(0) {
		return "вся строка"
	}
	if len(cols) == 1 && cols[here[1]] && sub(1) {
		return "вся колонка"
	}
	n := len(hit)
	if n == 1 {
		return "одна ячейка отчёта"
	}
	return itoa(n) + " " + plural(n, "ячейка", "ячейки", "ячеек") + " отчёта"
}

// settingKey – _setting_key: вопрос мастера настройки: поле формы (data:, его поле на виду – input:), константа,
// параметр; nil – нет вопроса.
func settingKey(x briefSetting, box *CellsBox) any {
	qs := box.Questions
	var k any
	switch x.kind {
	case "const":
		k = "const:" + x.name
	case "param":
		k = "param:" + x.name
	default:
		if qs["data:"+x.name] {
			k = "data:" + x.name
		} else {
			k = get(box.FieldQuestions, x.name)
		}
	}
	if s, ok := k.(string); ok && qs[s] {
		return s
	}
	return nil
}

// flipValue – _flip: другое значение вопроса мастера (meta – тип и значение вопроса, cur – ответ, nil – нет) – как
// его выбрал бы аналитик; ok=false – другое значение не выбрать.
func flipValue(meta D, cur any, hasCur bool) (any, bool) {
	t, v := orD(get(meta, "type")), or(get(meta, "value"), newD())
	if !hasCur || cur == nil {
		if isD(v) {
			if vd := asD(v); vd.Has("a") {
				cur = idx(vd, "a")
			} else {
				cur = get(vd, "v")
			}
		} else {
			cur = v
		}
	}
	kind := get(t, "kind")
	listed := []any{}
	for _, x := range items(get(t, "list")) {
		listed = append(listed, idx(x, "value"))
	}
	if len(listed) == 0 {
		for _, x := range items(get(t, "values")) {
			listed = append(listed, at(x, 0))
		}
	}
	if len(listed) == 0 {
		for _, x := range items(get(t, "choices")) {
			if isD(x) {
				listed = append(listed, get(x, "value"))
			} else {
				listed = append(listed, x)
			}
		}
	}
	if len(listed) == 0 {
		for _, x := range items(get(t, "options")) {
			listed = append(listed, get(x, "value"))
		}
	}
	scur := pyStr(cur)
	switch {
	case pyEq(kind, "bool"):
		l := py.Lower(scur)
		return !(cur == true || l == "истина" || l == "да" || l == "true"), true
	case pyEq(kind, "ref"):
		for _, x := range items(get(t, "values")) {
			if truthy(at(x, 0)) && !pyEq(scur, at(x, 0)) && !pyEq(scur, at(x, 1)) {
				return at(x, 0), true
			}
		}
		if s := py.Strip(scur); s == "" || s == "пустая ссылка" || s == "Пусто" {
			return "№1", true
		}
		if m := reRefN.Search(scur); m != nil && m.Group(1) == "2" {
			return "№1", true
		}
		return "№2", true
	case pyEq(kind, "records"):
		if truthy(cur) {
			return newL(), true // набор без записей
		}
		return nil, false
	case pyEq(kind, "date"):
		s := ""
		if truthy(cur) {
			s = scur
		}
		m := reDate3.FullMatch(s)
		if m == nil {
			return nil, false
		}
		d, mo, y := pyInt(m.Group(1)), pyInt(m.Group(2)), pyInt(m.Group(3))
		if mo == 1 {
			y, mo = y-1, 12
		} else {
			mo--
		}
		return pad2(min(d, 28)) + "." + pad2(mo) + "." + itoa(y), true
	}
	for _, x := range listed {
		if pyStr(x) != scur {
			return x, x != nil
		}
	}
	return nil, false
}

func pad2(n int) string {
	if n >= 0 && n < 10 {
		return "0" + itoa(n)
	}
	return itoa(n)
}

// ScopeGot – setting_scope: ячейки листа, которые меняет другое значение настройки; whole – лист другой формы; nums –
// ячейки с числами данных.
type ScopeGot struct {
	Hit, Nums rcSet
	Whole     bool
}

// ScopeJob – задание переворота: вход FlipSheet и лист этой сборки.
type ScopeJob struct {
	RepoName, Base, Form string
	Answers, Profile     D
	SessionDate, Name    string
	Was                  D
}

// SettingScope – setting_scope: ячейки листа элемента element, которые меняет другое значение настройки (вопрос
// мастера key): сборка с ним в режиме ячеек, разница с листом этой сборки; nil – не определяется. Один раз на вход
// сборки и вопрос.
func SettingScope(repoName, base, form string, answers D, key, element string, profile D, sessionDate string) *ScopeGot {
	sk, done, job := ScopeStart(repoName, base, form, answers, key, element, profile, sessionDate)
	if job == nil {
		return done
	}
	return ScopeDone(sk, job, FlipSheet(job))
}

// ScopeStart – scope_job: сборка этого входа (в памяти): (ключ, ответ из памяти | nil, задание переворота | nil –
// ответ уже есть или другое значение не выбрать).
func ScopeStart(repoName, base, form string, answers D, key, element string, profile D,
	sessionDate string) (string, *ScopeGot, *ScopeJob) {
	answers = orD(answers)
	sk := dumps(newL(cellsKey(repoName, base, form, answers, profile, sessionDate), key, nameOrNone0(element)),
		jopt{Indent: -1})
	scopesMu.Lock()
	if got, ok := scopes.Get(sk); ok {
		scopes.Delete(sk)
		scopes.Set(sk, got)
		scopesMu.Unlock()
		return sk, got, nil
	}
	scopesMu.Unlock()
	box, _ := CellsBuild(repoName, base, form, answers, profile, sessionDate)
	sheets := orD(get(box.D, "sheets"))
	name := ""
	if element != "" && sheets.Has(element) {
		name = element
	} else if ks := sheets.Keys(); len(ks) > 0 {
		name = ks[0]
	}
	meta := get(box.QMeta, key)
	var other any
	ok := false
	if truthy(meta) && name != "" {
		cur, has := answers.Get(key)
		other, ok = flipValue(asD(meta), cur, has)
	}
	if !ok {
		remember(sk, nil)
		return sk, nil, nil
	}
	a := dcopy(answers)
	a.Set(key, other)
	return sk, nil, &ScopeJob{RepoName: repoName, Base: base, Form: form, Answers: a, Profile: profile,
		SessionDate: sessionDate, Name: name, Was: asD(idx(sheets, name))}
}

// FlipSheet – flip_sheet: сборка в режиме ячеек с ответами задания → лист поля (узел листа) | nil – не построен.
func FlipSheet(job *ScopeJob) D {
	flipped := NewCellsBox()
	BuildCells(job.RepoName, job.Base, job.Form, job.Answers, nil, job.Profile, job.SessionDate, flipped)
	n, _ := get(orD(get(flipped.D, "sheets")), job.Name).(D)
	return n
}

// ScopeDone – scope_done: лист с другим значением (nil – не построен) против листа сборки → ответ, в память.
func ScopeDone(sk string, job *ScopeJob, flipped D) *ScopeGot {
	var got *ScopeGot
	if flipped != nil {
		old := job.Was
		cellTextMap := func(n D) map[[2]int]string {
			out := map[[2]int]string{}
			for _, c := range items(get(n, "cells")) {
				out[[2]int{jint(idx(c, "r")), jint(idx(c, "c"))}] = pyStr(or(get(c, "text"), ""))
			}
			return out
		}
		was, now := cellTextMap(old), cellTextMap(flipped)
		nums := rcSet{}
		for _, c := range items(get(old, "cells")) {
			txt := py.Strip(pyStr(or(get(c, "text"), "")))
			if txt == "" {
				txt = "x"
			}
			if get(c, "k") != nil && reNum.FullMatch(txt) != nil {
				nums[[2]int{jint(idx(c, "r")), jint(idx(c, "c"))}] = true
			}
		}
		hit := rcSet{}
		for rc, w := range was {
			if n, ok := now[rc]; !ok || n != w {
				hit[rc] = true
			}
		}
		for rc := range now {
			if _, ok := was[rc]; !ok {
				hit[rc] = true
			}
		}
		got = &ScopeGot{Hit: hit, Nums: nums,
			Whole: len(items(get(old, "rows"))) != len(items(get(flipped, "rows"))) ||
				len(items(get(old, "columns"))) != len(items(get(flipped, "columns")))}
	}
	remember(sk, got)
	return got
}

func remember(sk string, got *ScopeGot) {
	scopesMu.Lock()
	defer scopesMu.Unlock()
	scopes.Set(sk, got)
	for scopes.Len() > cellsScopeMax {
		scopes.Delete(scopes.Keys()[0])
	}
}

// ScopeFn – функция «на что влияет настройка» (SettingScope или своя у сервиса).
type ScopeFn func(repoName, base, form string, answers D, key, element string, profile D, sessionDate string) *ScopeGot

// SheetReach – sheet_reach: меняет ли значение вопроса мастера лист → {вопрос: true | false | nil – не определено}:
// число данных примера и константы – по меткам ячеек, набор записей структуры – по срезам ячеек, остальное –
// переворотом (flip: scope или SettingScope; без flip – nil).
func SheetReach(repoName, base, form string, answers D, keys []string, flip bool, profile D, sessionDate string,
	scope ScopeFn) D {
	box, ctx := CellsBuild(repoName, base, form, orD(answers), profile, sessionDate)
	sheets := orD(get(box.D, "sheets"))
	out := newD()
	if sheets.Len() == 0 || ctx == nil {
		for _, k := range keys {
			out.Set(k, nil)
		}
		return out
	}
	cl := orD(get(orD(get(box.D, "trace")), "cells"))
	ks := map[int]bool{}
	for _, n := range sheets.Values() {
		for _, c := range items(get(n, "cells")) {
			if k := get(c, "k"); k != nil {
				ks[jint(k)] = true
			}
		}
	}
	srcs := map[string]bool{}
	for _, x := range items(get(cl, "out_src")) {
		if !ks[jint(at(x, 0))] {
			continue
		}
		for _, ss := range asD(at(x, 1)).Values() {
			for _, s := range items(ss) {
				v := pyStr(s)
				if strings.HasPrefix(v, "Константа.") {
					v, _, _ = strings.Cut(v, "#")
				}
				srcs[v] = true
			}
		}
	}
	m := cellmap(box, ctx)
	var st []structItem
	for _, x := range briefStructure(get(box.D, "sets"), ctx.EnumValues) {
		if x.path != "" {
			st = append(st, x)
		}
	}
	if scope == nil {
		scope = SettingScope
	}
	for _, key := range keys {
		kind := get(orD(get(orD(get(box.QMeta, key)), "type")), "kind")
		pre, name, _ := strings.Cut(key, ":")
		inStruct := false
		for _, x := range st {
			if x.obj == name {
				inStruct = true
				break
			}
		}
		switch {
		case pyEq(kind, "num") && (pre == "sample" || pre == "const"):
			n := name
			if pre != "sample" {
				n = "Константа." + name
			}
			out.Set(key, srcs[n])
		case pyEq(kind, "records") && inStruct:
			hit := false
			for _, x := range st {
				if x.obj == name && len(structHit(x, m)) > 0 {
					hit = true
					break
				}
			}
			out.Set(key, hit)
		case flip:
			if got := scope(repoName, base, form, answers, key, "", profile, sessionDate); got == nil {
				out.Set(key, nil)
			} else {
				out.Set(key, len(got.Hit) > 0)
			}
		default:
			out.Set(key, nil)
		}
	}
	return out
}

// SettingScopeWords – setting_scope_words: на что влияет словами относительно ячейки here; не определено или лист не
// меняется – "".
func SettingScopeWords(got *ScopeGot, here [2]int) string {
	if got == nil {
		return ""
	}
	return scopeWords(got.Hit, here, got.Nums, got.Whole, true)
}

// PartGeneric – part_generic: ключ части набора без записи («объект#1.2.2:таблица[ключ]» → «объект:таблица[ключ]»).
func PartGeneric(key any) string { return rePart.Sub(":", pyStr(key), 1) }

// same – _same: числа – как числа, иначе строки без регистра и пробелов по краям.
func same(a, b any) bool {
	var fa, fb float64
	if catchPy(func() { fa, fb = pyFloat(a), pyFloat(b) }, "TypeError", "ValueError") == nil {
		return fa == fb
	}
	return py.Lower(py.Strip(pyStr(a))) == py.Lower(py.Strip(pyStr(b)))
}

// partWords – _part_words: настройка записи словами: подпись и значение – как в форме записи (cap), иначе – по
// метаданным.
func partWords(p D, cp D) (any, string) {
	cur := get(p, "cur")
	if p.Has("value") {
		cur = get(p, "value")
	}
	if cp != nil && cp.Len() > 0 && truthy(get(cp, "title")) {
		var text any
		for _, vt := range items(get(cp, "choices")) {
			if same(at(vt, 0), cur) {
				text = at(vt, 1)
				break
			}
		}
		if text == nil && cur == nil {
			if cs := items(get(cp, "choices")); len(cs) > 0 { // строки нет – первый вариант формы
				text = at(cs[0], 1)
			}
		}
		if text != nil {
			return idx(cp, "title"), pyStr(text)
		}
		return idx(cp, "title"), pyStr(cur)
	}
	label := or(or(get(p, "label"), get(p, "title")), "")
	if _, isB := cur.(bool); isB || reNum.FullMatch(pyStr(cur)) != nil {
		if same(cur, 1) {
			return label, "Да"
		}
		return label, "Нет"
	}
	if cur == nil {
		return label, ""
	}
	return label, pyStr(cur)
}

// BriefInput – brief_input: вход модели для ячейки (результат ExplainCell) → (system, user, chk): chk["objs"] –
// объекты входа по меткам, chk["took"] – поля, из которых число ячейки. captions – подписи настроек записей наборов
// из формы записи ({PartGeneric: {"title", "choices"}}).
func BriefInput(out D, box *CellsBox, ctx *ExplainCtx, report string, captions D) (string, string, D) {
	j := orD(get(box.D, "trace"))
	cell := orD(get(out, "cell"))
	here := [2]int{jint(get(cell, "r")), jint(get(cell, "c"))}
	text := py.Strip(pyStr(or(get(cell, "text"), "")))
	// что в ячейке: число – откуда оно; текст (подпись строки, заголовок колонки), пусто – не из полей записей
	var what string
	switch {
	case reNum.FullMatch(orStr(text, "x")) != nil:
		what = "число " + text
	case text != "":
		what = "текст «" + text + "»"
	default:
		what = "пусто"
	}
	head := "Отчёт"
	if report != "" {
		head = "Отчёт: " + report
	}
	c2 := "Ячейка: " + what
	if truthy(get(out, "row")) {
		c2 += "; строка «" + pyStr(idx(out, "row")) + "»"
	}
	if truthy(get(out, "col")) {
		c2 += "; колонка «" + pyStr(idx(out, "col")) + "»"
	}
	lines := []string{head, c2}
	m := map[[2]int]*cellMapItem{}
	if truthy(get(box.D, "sheets")) {
		m = cellmap(box, ctx)
	}
	nums := rcSet{}
	for rc, c := range m {
		if reNum.FullMatch(orStr(py.Strip(c.text), "x")) != nil {
			nums[rc] = true
		}
	}
	objs := newD()
	st := briefSettings(j, ctx)
	if len(st) > 0 {
		lines = append(lines, "\nНастройки отчёта:")
		for i, x := range st {
			i++
			plain := x.value == "Истина" || x.value == "Ложь" || x.value == "Да" || x.value == "Нет" || x.value == "" ||
				rePlain.FullMatch(x.value) != nil
			short := x.value
			if plain {
				short = x.title
			}
			objs.Set("s"+itoa(i), newD("kind", "setting", "short", short, "title", x.title, "full", x.full,
				"value", x.value, "key", settingKey(x, box)))
			lines = append(lines, "s"+itoa(i)+" "+lowFirst(x.full)+" = "+x.value)
		}
	}
	structs := briefStructure(get(box.D, "sets"), ctx.EnumValues)
	if len(structs) > 0 {
		lines = append(lines, "\nСтруктура отчёта:")
		// настройки записей, которые прочитал код формирования (не только те, что меняют вид формы, – части плана)
		reads := map[[2]string][]D{}
		for _, p := range items(get(box.D, "settings")) {
			k := [2]string{"records:" + pyStr(get(p, "obj")), pyStr(get(p, "path"))}
			reads[k] = append(reads[k], asD(p))
		}
		for i, x := range structs {
			i++
			hit := structHit(x, m)
			key := "records:" + x.obj
			ti := "t" + itoa(i)
			objs.Set(ti, newD("kind", "struct", "short", x.name, "full", x.full, "key", key, "path", x.path,
				"scope", scopeWords(hit, here, nums, false, false)))
			lines = append(lines, strings.Repeat("  ", x.d)+ti+" "+x.line)
			if !hit[here] {
				continue
			}
			// настройки строки, колонки этой ячейки – только то, что форма записи показывает выбором из вариантов
			n := 0
			for _, p := range reads[[2]string{key, x.path}] {
				cp, _ := get(orD(captions), PartGeneric(idx(p, "key"))).(D)
				if cp == nil || cp.Len() == 0 || !truthy(get(cp, "choices")) {
					continue
				}
				n++
				title, txt := partWords(p, cp)
				mk := ti + "." + itoa(n)
				objs.Set(mk, newD("kind", "part", "short", title, "full", x.full+" › настройка «"+pyStr(title)+"»",
					"value", txt, "key", key, "path", x.path, "part", idx(p, "key")))
				lines = append(lines, strings.Repeat("  ", x.d+1)+mk+" настройка «"+pyStr(title)+"» = «"+txt+"»")
			}
		}
	}
	data := items(get(out, "data"))
	src := map[string]bool{}
	var srcOrder []string
	for _, s := range items(get(out, "src")) {
		if v := pyStr(s); !src[v] {
			src[v] = true
			srcOrder = append(srcOrder, v)
		}
	}
	took := newL()
	if len(data) > 0 {
		lines = append(lines, "\nЗаписи базы, прочитанные при формировании:")
		for i, r := range data {
			i++
			kind, _, _ := strings.Cut(pyStr(or(get(r, "obj"), "")), ".")
			w := "таблица"
			if kind != "" {
				w = py.Lower(humanize(kind))
			}
			w += " «" + pyStr(get(r, "title")) + "»"
			var qs []string
			for _, kv := range items(get(r, "qual")) {
				qs = append(qs, py.Lower(humanize(pyStr(at(kv, 0))))+" «"+pyStr(at(kv, 1))+"»")
			}
			qual := strings.Join(qs, ", ")
			ri := "r" + itoa(i)
			fields, hits := newL(), rcSet{}
			lines = append(lines, ri+" "+w+": "+qual)
			for n, f := range items(get(r, "fields")) {
				fs := append(slices.Clone(items(f)), "")
				if len(fs) < 3 {
					py.Throw("ValueError", "not enough values to unpack (expected 3, got "+itoa(len(fs))+")")
				}
				title, value, label := fs[0], fs[1], pyStr(fs[2])
				mark := ri + "." + itoa(n+1)
				cellsOf := rcSet{}
				for rc, c := range m {
					if label != "" && c.src[label] {
						cellsOf[rc] = true
					}
				}
				for rc := range cellsOf {
					hits[rc] = true
				}
				var key any
				if label != "" && box.Questions["sample:"+label] {
					key = "sample:" + label
				}
				objs.Set(mark, newD("kind", "field", "short", title, "of", ri, "value", numText(value), "key", key,
					"scope", scopeWords(cellsOf, here, nums, false, false)))
				fields.Append(mark)
				if label != "" && src[label] {
					took.Append(mark)
				}
				lines = append(lines, "  "+mark+" "+pyStr(title)+" = "+numText(value))
			}
			whose, ok := ofKind[kind]
			if !ok {
				whose = "таблицы"
				if kind != "" {
					whose = py.Lower(humanize(kind))
				}
			}
			objs.Set(ri, newD("kind", "record", "short", or(get(r, "title"), ""),
				"full", "Запись "+whose+" «"+pyStr(get(r, "title"))+"»: "+qual, "fields", fields,
				"scope", scopeWords(hits, here, nums, false, false)))
		}
	}
	// константа, из которой число ячейки (источник «Константа.Имя#...»), – её настройка
	for _, label := range srcOrder {
		name := ""
		if strings.HasPrefix(label, "Константа.") {
			b, _, _ := strings.Cut(label, "#")
			_, name, _ = strings.Cut(b, ".")
		}
		if name == "" {
			continue
		}
		for _, mk := range objs.Keys() {
			o := asD(idx(objs, mk))
			if pyEq(idx(o, "kind"), "setting") && pyEq(idx(o, "key"), "const:"+name) {
				took.Append(mk)
			}
		}
	}
	if took.Len() > 0 {
		var ts []string
		for _, x := range items(took) {
			ts = append(ts, pyStr(x))
		}
		if took.Len() == 1 {
			lines = append(lines, "\nЗначение ячейки взято из поля: "+strings.Join(ts, ", "))
		} else {
			lines = append(lines, "\nЗначение ячейки получено из полей: "+strings.Join(ts, ", "))
		}
	}
	proc := orD(get(out, "proc"))
	tree := []any{newD("id", "proc", "kind", "proc", "text", getOr(proc, "text", ""),
		"kids", or(get(out, "tree"), newL()))}
	lines = append(lines, "\nКак 1С получила значение:")
	ids := 0
	lines = append(lines, treeLines(tree, &ids, 0, nil)...)
	return BriefSystem, strings.Join(lines, "\n"), newD("objs", objs, "took", took)
}

func orStr(s, dflt string) string {
	if s == "" {
		return dflt
	}
	return s
}

// BriefCheck – brief_check: ответ модели → шаги и «от чего зависит» с метками только известных объектов, пустые шаги
// выброшены; объекты, о которых текст (objs), и карточки внизу панели по порядку упоминания (cards: поле записи –
// вместо записи; запись без своих полей в тексте – с полями, из которых число ячейки).
func BriefCheck(answer, chk D) D {
	objs, took := orD(get(chk, "objs")), items(or(get(chk, "took"), newL()))
	tookSet := map[string]bool{}
	for _, x := range took {
		tookSet[pyStr(x)] = true
	}
	clean := func(t string) string {
		parts := cellReMark.Split(t, 0)
		for i := 0; i < len(parts); i += 2 {
			// обозначения входа, которые модель вписала без скобок («из записи r6»), – вон
			parts[i] = reBare.Sub("", parts[i], 0)
		}
		for i := 1; i < len(parts); i += 2 {
			if objs.Has(parts[i]) {
				parts[i] = "{" + parts[i] + "}"
			} else {
				parts[i] = ""
			}
		}
		return py.Strip(rePunct.Sub(`\1`, reWS2.Sub(" ", strings.Join(parts, ""), 0), 0))
	}
	steps := newL()
	for _, s := range items(get(answer, "steps")) {
		if str, ok := s.(string); ok {
			if x := clean(str); x != "" {
				steps.Append(x)
			}
		}
	}
	dep := ""
	if d := get(answer, "depends"); truthy(d) {
		ds, ok := d.(string)
		if !ok {
			py.Throw("TypeError", "expected string or bytes-like object, got '"+typeName(d)+"'")
		}
		dep = ds
	}
	depends := clean(dep)
	var used []string
	for _, t := range append([]any{depends}, items(steps)...) {
		for _, mk := range cellReMark.FindAll(t.(string)) {
			if !slices.Contains(used, mk) {
				used = append(used, mk)
			}
		}
	}
	obj := func(mk string) D { return asD(idx(objs, mk)) }
	keep := newD()
	for _, mk := range used {
		keep.Set(mk, obj(mk))
		if of := get(obj(mk), "of"); truthy(of) {
			if !keep.Has(pyStr(of)) {
				keep.Set(pyStr(of), obj(pyStr(of)))
			}
		}
	}
	type card struct {
		mark   string
		fields []string
		isList bool
	}
	var cards []*card
	cardOf := map[string]*card{}
	for _, mk := range used {
		o := obj(mk)
		switch pyStr(idx(o, "kind")) {
		case "field":
			of := pyStr(idx(o, "of"))
			c, ok := cardOf[of]
			if !ok {
				c = &card{mark: of, isList: true}
				cardOf[of] = c
				cards = append(cards, c)
			}
			c.fields = append(c.fields, mk)
		case "record":
			if _, ok := cardOf[mk]; !ok {
				c := &card{mark: mk, isList: true}
				cardOf[mk] = c
				cards = append(cards, c)
			}
		default:
			if _, ok := cardOf[mk]; !ok {
				c := &card{mark: mk}
				cardOf[mk] = c
				cards = append(cards, c)
			}
		}
	}
	for _, c := range cards {
		if !c.isList || len(c.fields) > 0 {
			continue
		}
		// запись без своих полей в тексте – с полями, из которых число ячейки (иначе – все её поля)
		all := items(idx(obj(c.mark), "fields"))
		var fs []string
		for _, f := range all {
			if tookSet[pyStr(f)] {
				fs = append(fs, pyStr(f))
			}
		}
		if len(fs) == 0 {
			for _, f := range all {
				fs = append(fs, pyStr(f))
			}
		}
		c.fields = fs
		for _, f := range fs {
			keep.Set(f, obj(f))
		}
	}
	uniq := newL()
	for _, c := range cards {
		d := newD("mark", c.mark)
		if c.isList {
			d.Set("fields", strs(c.fields))
		}
		uniq.Append(d)
	}
	return newD("steps", steps, "depends", depends, "objs", keep, "cards", uniq)
}
