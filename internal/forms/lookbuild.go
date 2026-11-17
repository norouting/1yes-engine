// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/look.py
//
// Сборка выжимки (assemble, _Builder): объяснение и журнал этапов – по элементам формы, реквизитам объекта, опциям,
// табличным частям и этапам (псевдокод вызовов), со ссылками частей (refs) для отбора без модели.
package forms

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	lookVersion = 2   // 2 – табличные части (tables), ссылки частей (refs)
	ownDepth    = 6   // глубина своих вызовов в псевдокоде этапа
	stageLines  = 700 // строк псевдокода этапа; дальше – «... ещё», остальное – proc
	libResults  = 6   // результатов библиотечного вызова в строке псевдокода
	listMax     = 25  // решений и мест в списках элемента, реквизита, опции
	usesMax     = 15  // мест своего кода без решения журнала (codepaths) у реквизита, опции
	textMax     = 200 // символов текста сообщения или исключения в строке псевдокода
	legendMin   = 60  // пометка короче – повтор пишется целиком (номер «[у1]» – только длинным)
	ellipsis    = "\u2026"
)

var (
	lookDisplay = []string{"видимость", "заголовок", "текущаястраница", "подсказка", "отображение"}
	lookState   = []string{"доступность", "толькопросмотр", "пометка", "автоотметканезаполненного",
		"отметканезаполненного"}
	lookChoice = []string{"параметрывыбора", "связипараметроввыбора", "ограничениетипа", "списоквыбора"}
	lookKinds  = map[string]string{"attr": "реквизит", "fattr": "реквизит формы", "param": "параметр формы",
		"fo": "опция", "right": "право", "const": "константа", "session": "параметр сеанса", "mode": "режим",
		"query": "запрос", "store": "настройка"}
	reIfWords   = pyre.MustCompile(`^(?:Если|ИначеЕсли)\s+|\s+Тогда$`, 0)
	reLoopHead  = pyre.MustCompile(`(?:Для|Пока)\b`, pyre.I)
	reNonWord   = pyre.MustCompile(`[\W_]+`, 0)
	reHeadSplit = pyre.MustCompile(`[.\[]`, 0)
)

// tkOf – _tk: вход журнала «вид:ключ» – строкой у результатов, [вид, ключ, имя, значение] у решений.
func tkOf(x any) string {
	if s, ok := x.(string); ok {
		return s
	}
	return pyStr(at(x, 0)) + ":" + pyStr(at(x, 1))
}

// logWrite – _log_write: событие – запись в журнал регистрации (пользователь её не видит).
func logWrite(e any) bool {
	return evKind(e) == "message" && pyEq(get(evData(e), "how"), "ЗаписьЖурналаРегистрации")
}

// flatText – _flat: текст сообщения одной строкой, длинный – с многоточием.
func flatText(t any) string {
	s := strings.Join(strings.FieldsFunc(pyStr(t), py.IsSpace), " ")
	if py.Len(s) <= textMax {
		return s
	}
	return py.Slice(s, 0, textMax-1) + ellipsis
}

// lookWords – _words: буквы и цифры без регистра (сравнить «словами то же, что кодом»).
func lookWords(s any) string {
	return py.Lower(reNonWord.Sub("", pyStr(or(s, "")), 0))
}

// ifBare – условие без «Если»/«ИначеЕсли» и «Тогда».
func ifBare(s string) string { return reIfWords.Sub("", s, 0) }

// evIdx – номер события (isinstance(n, int)).
func evIdx(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

// isFalse – v is False.
func isFalse(v any) bool {
	b, ok := v.(bool)
	return ok && !b
}

// mergeInto – dst.update(src).
func mergeInto(dst, src D) {
	for k, v := range src.All() {
		dst.Set(k, v)
	}
}

// pick – {k: d[k] для k из keys, если d.get(k)}.
func pickTruthy(d D, keys ...string) D {
	out := newD()
	for _, k := range keys {
		if v := get(d, k); truthy(v) {
			out.Set(k, v)
		}
	}
	return out
}

// emptyish – v in (None, [], ""): пустое значение поля объяснения.
func emptyish(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case L:
		return x == nil || len(*x) == 0
	case []any:
		return len(x) == 0
	}
	return false
}

func isObjWord(s string) bool { return s == "объект" || s == "object" }

func strIn(v any, xs []string) bool {
	s, ok := v.(string)
	return ok && slices.Contains(xs, s)
}

func itemOf(form *base.FormModel, key string) *base.FormItem {
	it, ok := form.Items.Get(key)
	if !ok {
		py.Throw("KeyError", py.ReprStr(key))
	}
	return it
}

// ---------- сборка ----------

type tokK struct{ kind, key string } // key – keyOf
type nameVal struct{ name, v any }
type lref struct{ kind, name string }
type lpart struct{ kind, name string } // этап – номером строкой
type mifKey struct {
	call, line int
	neg        bool
}
type outerRes struct {
	set   map[string]bool
	where []string
}
type condLine struct {
	line int
	v    string
}
type decItem struct {
	lib bool
	e   any
}
type foContent struct {
	attrs, tables, commands []string
	columns                 [][2]string
}
type libRes struct {
	r, mark string
	key     *mifKey // nil – None
}
type codeCheck struct {
	rec   D
	field any
	modes []string
}

type lookBuilder struct {
	jr        *Journal
	cd        *Code
	m         *meta.Meta
	form      *base.FormModel
	result    D
	foSyn     D
	paths     *Paths
	j         D
	events    []any
	first     map[tokK]nameVal
	texts     map[[3]string][]string
	procs     D
	attrSyn   map[string]string
	attrSynM  map[string]*meta.Attr
	byName    map[string]string
	detail    bool
	conds     map[int][]condLine
	condsDone bool
	decAt     map[cl]any
	mif       map[mifKey]D
	attrNames map[string]string
	tsNames   map[string]string
	refs      map[lpart]map[lref]bool
	cur       map[lref]bool
	procCalls *py.Dict[string, []int]
	checkEv   map[string][]int
	foItems   map[string]*foContent
	decIdx    map[cl][]any
	outerMemo map[cl]outerRes
	branches  map[cl]L
	viaBy     map[int][]any
	cchecks   []codeCheck
	ccDone    bool
	libOwn    int
}

func newLookBuilder(jr *Journal, cd *Code, m *meta.Meta, form *base.FormModel, result, foSyn D,
	paths *Paths) *lookBuilder {
	b := &lookBuilder{jr: jr, cd: cd, m: m, form: form, result: result, foSyn: foSyn, paths: paths, j: jr.J,
		events: items(idx(jr.J, "events")), first: map[tokK]nameVal{}, texts: map[[3]string][]string{},
		procs: newD(), attrSyn: map[string]string{}, attrSynM: map[string]*meta.Attr{}, byName: map[string]string{},
		decAt: map[cl]any{}, mif: map[mifKey]D{}, attrNames: map[string]string{}, tsNames: map[string]string{},
		refs: map[lpart]map[lref]bool{}, procCalls: py.NewDict[string, []int](), checkEv: map[string][]int{},
		foItems: map[string]*foContent{}, outerMemo: map[cl]outerRes{}, branches: map[cl]L{}}
	reads := slices.Clone(items(get(b.j, "reads")))
	sort.SliceStable(reads, func(i, k int) bool { return jint(at(reads[i], 0)) < jint(at(reads[k], 0)) })
	for _, r := range reads {
		k := tokK{pyStr(at(r, 1)), keyOf(at(r, 2))}
		if _, ok := b.first[k]; !ok {
			b.first[k] = nameVal{at(r, 3), at(r, 5)}
		}
	}
	for n, a := range m.Attrs.All() {
		syn := a.Synonym
		if syn == "" {
			syn = n
		}
		b.attrSyn[py.Lower(n)] = syn
		b.attrSynM[py.Lower(n)] = a
		b.attrNames[py.Lower(n)] = n
	}
	for k, it := range form.Items.All() {
		b.byName[py.Lower(it.Name)] = k
	}
	for _, e := range b.events {
		if evKind(e) == "decision" {
			k := cl{evCall(e), evLine(e)}
			if _, ok := b.decAt[k]; !ok {
				b.decAt[k] = e
			}
		}
	}
	for n := range m.TS.All() {
		b.tsNames[py.Lower(n)] = n
	}
	return b
}

// --- общие ---

func (b *lookBuilder) stage(si any) string {
	if si == nil || jint(si) < 0 {
		return "вне этапа"
	}
	st := asD(at(idx(b.j, "stages"), jint(si)))
	if !truthy(st) {
		return "вне этапа"
	}
	kind := idx(st, "kind")
	if pyEq(kind, "форма") || pyEq(kind, "платформа") {
		return strOf(idx(st, "name"))
	}
	return strOf(idx(st, "name")) + " (" + pyStr(kind) + ")"
}

// procName – proc_name и proc_key: у формы – имя, иначе «Модуль.Имя».
func (b *lookBuilder) procName(call int) string {
	mi := b.jr.module(call)
	if mi.kind == "form" {
		return mi.name
	}
	return mi.mod + "." + mi.name
}

func (b *lookBuilder) line(c int) int   { return b.jr.Line[pyI(c, len(b.jr.Line))] }
func (b *lookBuilder) parent(c int) int { return b.jr.Parent[pyI(c, len(b.jr.Parent))] }
func (b *lookBuilder) statusOf(c int) string {
	return strOf(at(idx(b.j, "status"), b.jr.Status[pyI(c, len(b.jr.Status))]))
}

// code – оператор кода в строке line модуля вызова целиком, с продолжением до «;»; ok=false – None.
func (b *lookBuilder) code(call, line int) (string, bool) {
	mi := b.jr.module(call)
	key := [3]string{mi.mod, mi.kind, mi.ext}
	ls, ok := b.texts[key]
	if !ok {
		cm := b.cd.moduleAST(mi.mod, mi.kind, mi.ext)
		text := ""
		if cm.hasText {
			text = cm.text
		}
		ls = strings.Split(text, "\n")
		b.texts[key] = ls
	}
	if line == 0 || line > len(ls) {
		return "", false
	}
	var out []string
	for i := line - 1; i < len(ls) && len(out) < 25; i++ {
		s := py.Strip(ls[pyI(i, len(ls))])
		out = append(out, s)
		lw := py.Lower(s)
		if strings.HasSuffix(s, ";") || strings.HasSuffix(lw, "тогда") || strings.HasSuffix(lw, "then") ||
			strings.HasSuffix(lw, "цикл") || strings.HasSuffix(lw, "do") || s == "" {
			break
		}
	}
	var parts []string
	for _, x := range out {
		if x != "" {
			parts = append(parts, x)
		}
	}
	text := strings.Join(parts, " ")
	if text == "" {
		return "", false
	}
	if py.Len(text) > 1500 {
		text = py.Slice(text, 0, 1499) + ellipsis
	}
	return text, true
}

// --- ссылки частей ---

func (b *lookBuilder) part(kind, name string) {
	k := lpart{kind, name}
	if b.refs[k] == nil {
		b.refs[k] = map[lref]bool{}
	}
	b.cur = b.refs[k]
}

func (b *lookBuilder) add(kind string, name any) {
	if b.cur != nil && truthy(name) {
		b.cur[lref{kind, pyStr(name)}] = true
	}
}

func (b *lookBuilder) refTo(p lpart, r lref) {
	if b.refs[p] == nil {
		b.refs[p] = map[lref]bool{}
	}
	b.refs[p][r] = true
}

func optName(m map[string]string, k string) any {
	if v, ok := m[k]; ok {
		return v
	}
	return nil
}

// procOf – ссылка на свою процедуру вызова; у библиотеки – на свою, откуда её вызвали.
func (b *lookBuilder) procOf(call int) {
	if b.cur == nil || call < 0 {
		return
	}
	if b.cd.isOwn(call) {
		b.add("proc", b.procName(call))
	} else if a, _, ok := b.cd.ownCall(call); ok {
		b.add("proc", b.procName(a))
	}
}

func (b *lookBuilder) tok(kind string, key any) {
	switch kind {
	case "attr":
		b.add("attr", optName(b.attrNames, py.Lower(pyStr(key))))
	case "fo":
		nv, ok := b.first[tokK{kind, keyOf(key)}]
		if ok {
			b.add("option", nv.name)
		} else {
			b.add("option", key)
		}
	}
}

// splitTok – «вид:ключ» → (вид, ключ); без двоеточия – ValueError распаковки.
func splitTok(s string) (string, string) {
	k, v, ok := strings.Cut(s, ":")
	if !ok {
		py.Throw("ValueError", "not enough values to unpack (expected 2, got 1)")
	}
	return k, v
}

func tokPair(x any) (string, any) {
	if s, ok := x.(string); ok {
		return splitTok(s)
	}
	return pyStr(at(x, 0)), at(x, 1)
}

func inputsAll(d D) []any {
	return append(slices.Clone(items(get(d, "in"))), items(get(d, "from_in"))...)
}

// ev – событие журнала n → ссылки части: входы, что поставлено, своя процедура, режимы записи решения.
func (b *lookBuilder) ev(v any) {
	n, ok := evIdx(v)
	if b.cur == nil || !ok || n < 0 || n >= len(b.events) {
		return
	}
	e := b.events[n]
	d := evData(e)
	for _, x := range inputsAll(d) {
		kind, key := tokPair(x)
		b.tok(kind, key)
	}
	switch evKind(e) {
	case "prop":
		if k, ok := b.byName[py.Lower(pyStr(get(d, "el")))]; ok {
			b.add("element", itemOf(b.form, k).Name)
		}
	case "attr":
		if pyEq(get(d, "of"), "объект") {
			b.add("attr", optName(b.attrNames, py.Lower(pyStr(get(d, "name")))))
		}
	case "row":
		b.add("table", optName(b.tsNames, py.Lower(pyStr(get(d, "tab")))))
	}
	if c := evCall(e); c >= 0 {
		b.procOf(c)
		if evKind(e) == "decision" && b.paths != nil {
			for _, m := range b.paths.Modes(c, evLine(e)) {
				b.add("mode", m)
			}
		}
	}
}

// libInputs – шаг объяснения, где значение ставит библиотека, → ссылки на реквизиты и опции её решений.
func (b *lookBuilder) libInputs(st D, lib bool) {
	n, ok := evIdx(get(st, "event"))
	if b.cur == nil || !lib || !ok || n < 0 || n >= len(b.events) {
		return
	}
	call := evCall(b.events[n])
	if call < 0 || b.cd.isOwn(call) {
		return
	}
	for _, x := range namedInputs(b.jr, call, b.attrSynM, inputsMax) {
		b.tok(pyStr(x[0]), x[1])
	}
}

// tree – ссылки псевдокода вызовов: свой код – его события и вложенные вызовы до ownDepth, библиотека – что сделала.
func (b *lookBuilder) tree(calls []int, depth int) {
	for _, c := range calls {
		if b.jr.Rolled[c] || b.statusOf(c) != "" {
			continue
		}
		if !b.cd.isOwn(c) {
			b.libRefs(c, 3000)
			continue
		}
		b.add("proc", b.procName(c))
		for _, k := range b.jr.ByCall[c] {
			b.ev(k)
		}
		if depth+1 < ownDepth {
			b.tree(b.jr.Kids[c], depth+1)
		}
	}
}

func (b *lookBuilder) libRefs(call, limit int) {
	stack, n := []int{call}, 0
	for len(stack) > 0 && n < limit {
		c := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		n++
		if b.jr.Rolled[c] {
			continue
		}
		for _, k := range b.jr.ByCall[c] {
			e := b.events[k]
			d := evData(e)
			switch {
			case evKind(e) == "prop":
				if key, ok := b.byName[py.Lower(pyStr(get(d, "el")))]; ok {
					b.add("element", itemOf(b.form, key).Name)
				}
			case evKind(e) == "attr" && pyEq(get(d, "of"), "объект"):
				b.add("attr", optName(b.attrNames, py.Lower(pyStr(get(d, "name")))))
			case evKind(e) == "row":
				b.add("table", optName(b.tsNames, py.Lower(pyStr(get(d, "tab")))))
			}
		}
		stack = append(stack, b.jr.Kids[c]...)
	}
}

// refsOut – ссылки частей {"вид:имя": {"attrs", ...}}: только на части, которые в выжимке есть.
func (b *lookBuilder) refsOut(look D) D {
	have := lookHave(look)
	keys := make([]lpart, 0, len(b.refs))
	for k := range b.refs {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, k int) bool {
		if keys[i].kind != keys[k].kind {
			return keys[i].kind < keys[k].kind
		}
		return keys[i].name < keys[k].name
	})
	out := newD()
	for _, k := range keys {
		if k.kind != "event" && !has(have[k.kind], k.name) {
			continue
		}
		var refs []lref
		for r := range b.refs[k] {
			refs = append(refs, r)
		}
		if rec := refsRec(refs, k.kind, k.name, have); rec.Len() > 0 {
			out.Set(k.kind+":"+k.name, rec)
		}
	}
	return out
}

// lookHave – _have: части выжимки, на которые бывают ссылки.
func lookHave(look D) map[string]any {
	return map[string]any{"attr": idx(look, "attrs"), "option": idx(look, "options"),
		"element": idx(look, "elements"), "table": idx(look, "tables"), "proc": idx(look, "procs")}
}

func refsRec(refs []lref, kind, name string, have map[string]any) D {
	rec := map[string]map[string]bool{}
	put := func(k, v string) {
		if rec[k] == nil {
			rec[k] = map[string]bool{}
		}
		rec[k][v] = true
	}
	for _, r := range refs {
		k, v := r.kind, r.name
		if k == "where" {
			k, v = "proc", wherePro(v)
		}
		if k == "mode" {
			put("modes", v)
		} else if h, ok := have[k]; ok && has(h, v) && (k != kind || v != name) {
			put(k+"s", v)
		}
	}
	out := newD()
	for _, k := range sortedKeys(rec) {
		out.Set(k, strs(sortedSet(rec[k])))
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// wherePro – _where_proc: место кода → своя процедура, как ключ procs.
func wherePro(where any) string {
	w := pyStr(or(where, ""))
	if i := strings.LastIndex(w, ", стр. "); i >= 0 {
		w = w[:i]
	}
	if s, ok := strings.CutPrefix(w, "Модуль формы, "); ok {
		return s
	}
	return w
}

// token – «вид:ключ» или (вид, ключ) → {что, значение} (и ссылка части).
func (b *lookBuilder) token(kind string, key any, flow bool) D {
	b.tok(kind, key)
	name, v := key, any(nil)
	if nv, ok := b.first[tokK{kind, keyOf(key)}]; ok {
		name, v = nv.name, nv.v
	}
	var title string
	switch kind {
	case "attr":
		ks, ok := key.(string)
		if !ok {
			py.Throw("AttributeError", "'"+typeName(key)+"' object has no attribute 'lower'")
		}
		t := pyStr(name)
		if s, ok := b.attrSyn[py.Lower(ks)]; ok {
			t = s
		}
		title = "реквизит «" + t + "» (" + pyStr(name) + ")"
	case "fo":
		title = "опция «" + pyStr(getOr(b.foSyn, pyStr(name), name)) + "» (" + pyStr(name) + ")"
	default:
		k := kind
		if s, ok := lookKinds[kind]; ok {
			k = s
		}
		title = k + " " + pyStr(name)
	}
	r := newD("what", title, "value", v)
	if flow {
		r.Set("via_data", true)
	}
	return r
}

// inputs – входы события (in и from_in) словами, со значениями.
func (b *lookBuilder) inputs(d D) []any {
	var out []any
	for _, x := range items(get(d, "in")) {
		k, v := tokPair(x)
		out = append(out, b.token(k, v, false))
	}
	for _, x := range items(get(d, "from_in")) {
		k, v := tokPair(x)
		out = append(out, b.token(k, v, true))
	}
	return out
}

// --- входы результата: свои и вызывающего кода ---

func (b *lookBuilder) decs() map[cl][]any {
	if b.decIdx == nil {
		b.decIdx = map[cl][]any{}
		all := append(slices.Clone(b.events), items(get(b.j, "via_dec"))...)
		for _, e := range all {
			if evKind(e) == "decision" {
				k := cl{evCall(e), evLine(e)}
				b.decIdx[k] = append(b.decIdx[k], e)
			}
		}
	}
	return b.decIdx
}

type condOver struct {
	line int
	ds   []any
}

func (b *lookBuilder) condsOver(call, line int) []condOver {
	var out []condOver
	if b.paths == nil || call < 0 {
		return out
	}
	found, ok := b.paths.at(call, line)
	if !ok {
		return out
	}
	for _, step := range found.path {
		if pk(step) != "if" {
			continue
		}
		s, i := tt(step, 1), jint(tt(step, 2))
		brs := items(tt(s, 1))
		if i >= 0 {
			brs = brs[:min(i+1, len(brs))]
		}
		for _, br := range brs {
			ln := jint(tt(br, 2))
			if ds := b.decs()[cl{call, ln}]; len(ds) > 0 {
				out = append(out, condOver{ln, ds})
			}
		}
	}
	return out
}

func (b *lookBuilder) stmtText(call, line int) string {
	if b.paths == nil || call < 0 {
		return ""
	}
	found, ok := b.paths.at(call, line)
	if !ok {
		return ""
	}
	s := found.s
	switch pk(s) {
	case "set":
		return py.Lower(pcode(tt(s, 2)))
	case "call":
		return py.Lower(pcode(tt(s, 1)))
	case "if":
		if found.i >= 0 {
			return py.Lower(pcode(tt(at(tt(s, 1), found.i), 0)))
		}
	}
	return ""
}

// outer – входы события только от условий вызывающего кода: ({«вид:ключ»}, [условия вызывающего кода]).
func (b *lookBuilder) outer(e any) outerRes {
	call, line := evCall(e), evLine(e)
	if b.paths == nil || call < 0 {
		return outerRes{set: map[string]bool{}}
	}
	k := cl{call, line}
	if got, ok := b.outerMemo[k]; ok {
		return got
	}
	type tokAt struct {
		c, line int
		ts      map[string]bool
	}
	mine := map[string]bool{}
	var chain []tokAt
	c, ln, own := call, line, false
	for c >= 0 {
		for _, co := range b.condsOver(c, ln) {
			ts := map[string]bool{}
			for _, d := range co.ds {
				for _, x := range inputsAll(evData(d)) {
					ts[tkOf(x)] = true
				}
			}
			if own {
				chain = append(chain, tokAt{c, co.line, ts})
			} else {
				for t := range ts {
					mine[t] = true
				}
			}
		}
		own = own || b.cd.isOwn(c)
		ln, c = b.line(c), b.parent(c)
	}
	text := b.stmtText(call, line)
	res := outerRes{set: map[string]bool{}}
	for _, x := range chain {
		got := false
		for t := range x.ts {
			_, after, _ := strings.Cut(t, ":")
			if !mine[t] && !strings.Contains(text, after) {
				res.set[t] = true
				got = true
			}
		}
		if got {
			ct, _ := b.paths.CondText(x.c, x.line)
			w := strings.TrimRight(b.jr.where(x.c, x.line)+": "+ct, ": ")
			if !slices.Contains(res.where, w) {
				res.where = append(res.where, w)
			}
		}
	}
	b.outerMemo[k] = res
	return res
}

// inputsOf – входы события без входов только вызывающего кода; их условия – в rec["called_under"].
func (b *lookBuilder) inputsOf(e any, rec D) []any {
	o := b.outer(e)
	d := evData(e)
	if len(o.set) > 0 {
		var in, from []any
		for _, x := range items(get(d, "in")) {
			if !o.set[tkOf(x)] {
				in = append(in, x)
			}
		}
		for _, x := range items(get(d, "from_in")) {
			if !o.set[tkOf(x)] {
				from = append(from, x)
			}
		}
		d = newD("in", lOf(in), "from_in", lOf(from))
	}
	ins := b.inputs(d)
	if rec != nil && len(o.where) > 0 {
		for _, x := range inputsAll(evData(e)) {
			if o.set[tkOf(x)] {
				rec.Set("called_under", strs(o.where))
				break
			}
		}
	}
	return ins
}

// decidedBy – решения своей процедуры, из-за которых значение из переменной осталось таким.
func (b *lookBuilder) decidedBy(e any) []any {
	call, line, v := evCall(e), evLine(e), get(evData(e), "v")
	if b.paths == nil || call < 0 {
		return nil
	}
	found, ok := b.paths.at(call, line)
	if !ok || pk(found.s) != "set" {
		return nil
	}
	rhs := tt(found.s, 2)
	if !truthy(rhs) || !pyEq(tt(rhs, 0), "n") {
		return nil
	}
	vr := tt(rhs, 1)
	isVar := func(x any) bool { return truthy(x) && pyEq(tt(x, 0), "n") && pyEq(tt(x, 1), vr) }
	mi := b.jr.module(call)
	_, body := b.paths.body(mi.mod, mi.kind, mi.name, mi.ext)
	var out []any
	seen := map[int]bool{}
	for _, sp := range listStmts(body) {
		s, path := sp.s, sp.path
		if pk(s) != "set" || !isVar(tt(s, 1)) || jint(tt(s, -1)) >= line {
			continue
		}
		x := tt(s, 2)
		if truthy(x) && (pyEq(tt(x, 0), "and") || pyEq(tt(x, 0), "or")) && (isVar(tt(x, 1)) || isVar(tt(x, 2))) {
			want := "Истина"
			if pyEq(tt(x, 0), "and") {
				want = "Ложь"
			}
			if pyEq(v, want) {
				continue
			}
		}
		if r, _ := b.paths.reached(call, path); !isFalse(r) {
			continue
		}
		ln, hasLn := 0, false
		for _, st := range path {
			if pk(st) != "if" {
				continue
			}
			s2, i := tt(st, 1), jint(tt(st, 2))
			flags := b.paths.taken(call, s2)
			brs := items(tt(s2, 1))
			j := i
			if i < 0 {
				j = len(brs)
			}
			if !isFalse(flags[pyI(j, len(flags))]) {
				continue
			}
			if i >= 0 {
				ln, hasLn = jint(tt(at(tt(s2, 1), i), 2)), true
			} else {
				for jj, f := range flags[:min(len(brs), len(flags))] {
					if f == true {
						ln, hasLn = jint(tt(at(tt(s2, 1), jj), 2)), true
						break
					}
				}
			}
			break
		}
		if !hasLn || seen[ln] || len(b.decs()[cl{call, ln}]) == 0 {
			continue
		}
		seen[ln] = true
		r := b.decision(b.decs()[cl{call, ln}][0])
		rec := pickTruthy(r, "where", "if", "result", "maybe", "by")
		code := pcode(tt(s, 1)) + " = " + pcode(tt(s, 2))
		if py.Len(code) > 160 {
			code = py.Slice(code, 0, 159) + ellipsis
		}
		rec.Set("skipped", "стр. "+pyStr(tt(s, -1))+": "+code)
		out = append(out, rec)
	}
	return out
}

// place – где событие: процедура, строка, код; у библиотеки – и место вызова из своего кода.
func (b *lookBuilder) place(call, line int) D {
	b.procOf(call)
	r := newD("where", b.jr.where(call, line))
	if b.cd.isOwn(call) {
		if c, ok := b.code(call, line); ok {
			r.Set("code", c)
		}
	} else if a, child, ok := b.cd.ownCall(call); ok {
		r.Set("called_from", b.jr.where(a, b.line(child)))
		if c, ok := b.code(a, b.line(child)); ok {
			r.Set("called_code", c)
		}
	}
	return r
}

func (b *lookBuilder) live(call int) bool { return call < 0 || !b.jr.Rolled[call] }

// underOf – ближайшее неизвестное условие над событием [вызов, строка]; nil – нет.
func (b *lookBuilder) underOf(e any) any {
	if !evMaybe(e) {
		return nil
	}
	d := evData(e)
	if truthy(get(d, "guard")) {
		return get(d, "up")
	}
	return get(d, "under")
}

func (b *lookBuilder) isMaybe(e any) bool {
	d := evData(e)
	return evMaybe(e) && !(truthy(get(d, "guard")) && !truthy(get(d, "up")))
}

// sideOf – событие в ветке условия u (true), после неё (false) или не нашлось (nil).
func (b *lookBuilder) sideOf(e any, u any) any {
	if b.paths == nil {
		return nil
	}
	c, line := evCall(e), evLine(e)
	u0 := jint(at(u, 0))
	for c >= 0 && c != u0 {
		line, c = b.line(c), b.parent(c)
	}
	if c == u0 {
		return b.paths.Side(u0, jint(at(u, 1)), line)
	}
	return nil
}

// maybeIf – ближайшее условие, которое осталось неизвестным: {"where", "if", "branch", "say", "unknown"|"by", ...}.
func (b *lookBuilder) maybeIf(e any) D {
	u := b.underOf(e)
	if !truthy(u) || jint(at(u, 0)) < 0 || !b.live(jint(at(u, 0))) {
		return nil
	}
	neg := isFalse(b.sideOf(e, u))
	call, line := jint(at(u, 0)), jint(at(u, 1))
	key := mifKey{call, line, neg}
	if got, ok := b.mif[key]; ok {
		return got
	}
	pl := b.place(call, line)
	rec := newD("where", idx(pl, "where"))
	txt, hasTxt := "", false
	if b.paths != nil {
		txt, hasTxt = b.paths.CondText(call, line)
		hasTxt = hasTxt && txt != ""
	}
	if hasTxt {
		rec.Set("if", txt)
	} else if c := get(pl, "code"); truthy(c) {
		rec.Set("if", c)
	} else {
		c, ok := b.code(call, line)
		rec.Set("if", optStr(c, ok))
	}
	if neg {
		rec.Set("branch", "Иначе: результат – когда это условие ложно")
	}
	if b.paths != nil && hasTxt {
		say := get(b.paths.Decision(call, line, nil), "say")
		if truthy(say) && lookWords(say) != lookWords(ifBare(txt)) {
			rec.Set("say", say)
		}
	}
	if de, ok := b.decAt[cl{call, line}]; ok {
		ins := b.decBy(evData(de))
		var unk []any
		for _, x := range ins {
			if pyEq(get(x, "value"), "неизвестно") {
				unk = append(unk, x)
			}
		}
		if len(unk) > 0 {
			rec.Set("unknown", lOf(unk))
		} else if len(ins) > 0 {
			rec.Set("by", lOf(ins))
		}
	}
	for _, k := range []string{"called_from", "called_code"} {
		if v := get(pl, k); truthy(v) {
			rec.Set(k, v)
		}
	}
	b.mif[key] = rec
	return rec
}

// decBy – входы решения словами со значениями: in, затем from_in (через данные).
func (b *lookBuilder) decBy(d D) []any {
	var out []any
	for _, x := range items(get(d, "in")) {
		out = append(out, newD("what", idx(b.token(pyStr(at(x, 0)), at(x, 1), false), "what"), "value", at(x, 3)))
	}
	for _, x := range items(get(d, "from_in")) {
		out = append(out, newD("what", idx(b.token(pyStr(at(x, 0)), at(x, 1), false), "what"), "value", at(x, 3),
			"via_data", true))
	}
	return out
}

// putMaybe – maybe и maybe_if записи события (место вызова в условии – если не то же, что у записи).
func (b *lookBuilder) putMaybe(rec D, e any) D {
	rec.Set("maybe", b.isMaybe(e))
	if mi := b.maybeIf(e); truthy(mi) {
		if cf := get(rec, "called_from"); truthy(cf) && pyEq(get(mi, "called_from"), cf) {
			mi = without(mi, "called_from", "called_code")
		}
		rec.Set("maybe_if", mi)
	}
	return rec
}

// maybeMark – пометка строки псевдокода «(при некоторых данных: где – если ...)».
func (b *lookBuilder) maybeMark(e any, top int, hasTop bool) string {
	if !b.isMaybe(e) {
		return ""
	}
	m := b.maybeIf(e)
	text := pyStr(or(get(or(m, newD()), "if"), ""))
	if text == "" {
		return " (при некоторых данных)"
	}
	u := b.underOf(e)
	loop := reLoopHead.Match(text) != nil
	var cond string
	switch {
	case loop:
		cond = text
	case truthy(get(m, "branch")):
		if s, ok := b.paths.CondNeg(jint(at(u, 0)), jint(at(u, 1))); ok && s != "" {
			cond = s
		} else {
			cond = "не (" + ifBare(text) + ")"
		}
	default:
		cond = ifBare(text)
	}
	if py.Len(cond) > 100 {
		cond = py.Slice(cond, 0, 99) + ellipsis
	}
	ref := evCall(e)
	if hasTop {
		ref = top
	}
	where := pyStr(idx(m, "where"))
	if jint(at(u, 0)) == ref {
		where = "стр. " + pyStr(at(u, 1))
	}
	if loop {
		return " (при некоторых данных: " + where + " – в цикле «" + cond + "»)"
	}
	return " (при некоторых данных: " + where + " – если " + cond + ")"
}

// --- элементы ---

func (b *lookBuilder) elements(out D) D {
	form := b.form
	why := map[string][]any{}
	for _, x0 := range items(get(out, "elements")) {
		x := asD(x0)
		k := py.Lower(strOf(idx(x, "element")))
		r := newD()
		for _, kk := range []string{"prop", "state", "text", "steps"} {
			if v := get(x, kk); v != nil {
				r.Set(kk, v)
			}
		}
		why[k] = append(why[k], r)
	}
	fields := map[[2]string]D{}
	for _, x0 := range items(get(out, "fields")) {
		x := asD(x0)
		fields[[2]string{pyStr(idx(x, "of")), py.Lower(strOf(idx(x, "field")))}] = x
	}
	checks := b.checks()
	props := map[string][]any{}
	for n, e := range b.events {
		if evKind(e) != "prop" || !b.live(evCall(e)) {
			continue
		}
		d := evData(e)
		key, ok := b.byName[py.Lower(pyStr(idx(d, "el")))]
		if !ok {
			continue
		}
		b.part("element", itemOf(form, key).Name)
		b.ev(n)
		rec := newD("stage", b.stage(at(e, 1)), "prop", idx(d, "p"), "value", idx(d, "v"))
		mergeInto(rec, b.place(evCall(e), evLine(e)))
		b.putMaybe(rec, e)
		if v := get(d, "how"); truthy(v) {
			rec.Set("how", v)
		}
		if v := get(d, "via"); truthy(v) {
			rec.Set("via", v)
		}
		under := newD()
		ins := b.inputsOf(e, under)
		dec := b.decidedBy(e)
		if len(dec) > 0 { // решения, из-за которых значение осталось таким, – первыми входами
			have := map[string]bool{}
			for _, x := range ins {
				have[keyOf(get(x, "what"))] = true
			}
			var first []any
			for _, r := range dec {
				for _, x0 := range items(get(r, "by")) {
					x := asD(x0)
					w := keyOf(idx(x, "what"))
					if have[w] {
						continue
					}
					have[w] = true
					nd := newD()
					for _, kk := range []string{"what", "value", "via_data"} {
						if x.Has(kk) {
							nd.Set(kk, idx(x, kk))
						}
					}
					first = append(first, nd)
				}
			}
			ins = append(first, ins...)
		}
		if len(ins) > 0 {
			rec.Set("by", lOf(ins))
		}
		if len(dec) > 0 {
			rec.Set("decided_by", lOf(dec))
		}
		mergeInto(rec, under)
		props[key] = append(props[key], rec)
	}
	b.cur = nil
	res := b.result
	outEl := newD()
	for key, it := range form.Items.All() {
		name := it.Name
		dp0, _ := it.XML.Get("DataPath")
		dp := py.Strip(dp0)
		var content D
		var attr *[2]string
		head, rest, dot := strings.Cut(dp, ".")
		if dot && isObjWord(py.Lower(head)) && !strings.Contains(rest, ".") {
			attr = &[2]string{"объект", py.Lower(rest)}
		} else if dp != "" && !dot && form.Attrs.Has(py.Lower(dp)) {
			attr = &[2]string{"форма", py.Lower(dp)}
		}
		if attr != nil {
			if x := fields[*attr]; truthy(x) {
				content = b.content(x, "value", "default", "platform", "chosen", "steps", "text")
			}
		}
		objAttr := attr != nil && attr[0] == "объект"
		evs := props[key]
		w := why[py.Lower(name)]
		var ch []any
		var cc []any
		if objAttr {
			ch = checks[attr[1]]
			cc = b.codeChecksOf(attr[1])
		}
		if !(len(evs) > 0 || len(w) > 0 || truthy(content) || len(ch) > 0 || len(cc) > 0) {
			continue
		}
		b.part("element", name)
		bits := strings.Split(dp, ".")
		if objAttr {
			b.add("attr", optName(b.attrNames, attr[1]))
		} else if len(bits) > 2 && isObjWord(py.Lower(bits[0])) {
			b.add("table", optName(b.tsNames, py.Lower(bits[1])))
		}
		for _, x := range w {
			for _, st := range items(get(x, "steps")) {
				b.ev(get(st, "event"))
				b.libInputs(asD(st), get(st, "proc") == nil) // не правило модуля формы: ставит библиотека
			}
		}
		if content != nil {
			for _, st := range items(get(content, "steps")) {
				b.ev(get(st, "event"))
				b.libInputs(asD(st), isFalse(get(st, "own")))
			}
		}
		if objAttr {
			for _, ev := range b.checkEv[attr[1]] {
				b.ev(ev)
			}
			b.codeCheckRefs(attr[1])
		}
		b.cur = nil
		after := newD()
		for _, rw := range [][2]string{{"visible", "видимость"}, {"enabled", "доступность"},
			{"readonly", "толькопросмотр"}, {"title", "заголовок"}} {
			if v := get(or(get(res, rw[0]), newD()), name); v != nil {
				after.Set(rw[1], v)
			}
		}
		rec := newD("name", name, "title", elementTitle(key, form, b.m), "kind", it.Tag)
		if dp != "" {
			rec.Set("data", dp)
		}
		rec.Set("form_xml", newD("видимость", it.Visible, "доступность", it.Enabled, "толькопросмотр", it.ReadOnly))
		if after.Len() > 0 {
			rec.Set("after", after)
		}
		if it.Parent != "" {
			rec.Set("parent", itemOf(form, it.Parent).Name)
		}
		if it.Events.Len() > 0 {
			rec.Set("handlers", strs(it.Events.Keys()))
		}
		var disp, state, choice, other []any
		for _, r := range evs {
			p := get(r, "prop")
			switch {
			case strIn(p, lookDisplay):
				disp = append(disp, r)
			case strIn(p, lookState):
				state = append(state, r)
			case strIn(p, lookChoice):
				choice = append(choice, r)
			default:
				other = append(other, r)
			}
		}
		for _, kv := range []struct {
			k string
			v []any
		}{{"display", disp}, {"state", state}, {"choice", choice}, {"other", other}, {"why", w}} {
			if len(kv.v) > 0 {
				rec.Set(kv.k, lOf(kv.v))
			}
		}
		if truthy(content) {
			rec.Set("content", content)
		}
		if len(ch) > 0 {
			rec.Set("checks", lOf(ch))
		}
		if len(cc) > 0 {
			rec.Set("code_checks", lOf(cc))
		}
		outEl.Set(name, rec)
	}
	return outEl
}

// content – содержание поля (explain) для агента: у шага библиотеки – что умеет процедура и её ветки.
func (b *lookBuilder) content(x D, keys ...string) D {
	rec := newD()
	for _, k := range keys {
		if v := get(x, k); !emptyish(v) {
			rec.Set(k, v)
		}
	}
	if !truthy(get(rec, "steps")) {
		return rec
	}
	text := get(rec, "text")
	var steps []any
	for _, st0 := range items(idx(rec, "steps")) {
		st := dcopy(asD(st0))
		doc := get(st, "proc_doc")
		st.Delete("proc_doc")
		n, nok := evIdx(get(st, "event"))
		inRange := nok && n >= 0 && n < len(b.events)
		if truthy(doc) && !truthy(get(st, "own")) && inRange {
			e := b.events[n]
			c := evCall(e)
			var proc any
			if c >= 0 {
				proc = b.procName(c)
			}
			st.Set("proc_can", "что умеет процедура "+pyStr(proc)+" (её описание в коде, не то, что случилось): "+
				pyStr(doc))
			if b.paths != nil && c >= 0 {
				k := cl{c, evLine(e)}
				got, ok := b.branches[k]
				if !ok {
					got = b.paths.Assignments(c, evLine(e))
					b.branches[k] = got
				}
				if truthy(got) {
					st.Set("branches", got)
				}
			}
			if ts, ok := text.(string); ok {
				ds := strings.TrimRight(strOf(doc), ".")
				text = strings.Replace(ts, ": "+ds, ": ставит процедура "+pyStr(proc)+" (по описанию она умеет: "+ds+
					"; что исполнилось – steps[].branches)", 1)
			}
		} else if truthy(get(st, "own")) && truthy(get(st, "sources")) && inRange {
			var srcs []any
			for _, x0 := range items(get(st, "sources")) {
				xd := asD(x0)
				if truthy(get(xd, "doc")) {
					nd := without(xd, "doc")
					nd.Set("can", "что умеет функция (её описание в коде, не то, что случилось): "+pyStr(idx(xd, "doc")))
					srcs = append(srcs, nd)
				} else {
					srcs = append(srcs, x0)
				}
			}
			st.Set("sources", lOf(srcs))
			e := b.events[n]
			if got := b.returnedBy(evCall(e), evLine(e), 3); len(got) > 0 {
				st.Set("returned_by", lOf(got))
				var ran []string
				for _, r := range got {
					for _, br := range items(get(r, "branches")) {
						if s := strOf(br); strings.Contains(s, "[да]:") {
							ran = append(ran, s)
						}
					}
				}
				if len(ran) > 0 {
					st.Set("returned", "в сценарии исполнилось: "+strings.Join(ran, "; "))
				}
			}
		}
		steps = append(steps, st)
	}
	rec.Set("steps", lOf(steps))
	if text != nil {
		rec.Set("text", text)
	}
	return rec
}

// returnedBy – что решилось в вызове функции на строке своего кода: решения по порядку (не больше limit).
func (b *lookBuilder) returnedBy(call, line, limit int) []any {
	if call < 0 || b.paths == nil {
		return nil
	}
	var kids []int
	for _, k := range b.jr.Kids[call] {
		if b.jr.Line[k] == line && !b.jr.Rolled[k] {
			kids = append(kids, k)
		}
	}
	if len(kids) == 0 {
		return nil
	}
	if b.viaBy == nil {
		b.viaBy = map[int][]any{}
		for _, e := range items(get(b.j, "via_dec")) {
			b.viaBy[evCall(e)] = append(b.viaBy[evCall(e)], e)
		}
	}
	var out []any
	for _, k := range kids[:1] {
		var evs []any
		for _, i := range b.jr.ByCall[k] {
			if evKind(b.events[i]) == "decision" {
				evs = append(evs, b.events[i])
			}
		}
		evs = append(evs, b.viaBy[k]...)
		sort.SliceStable(evs, func(i, j int) bool { return evLine(evs[i]) < evLine(evs[j]) })
		for _, e := range evs {
			r := b.decision(e)
			dup := false
			if f := get(r, "if"); truthy(f) {
				fs := strOf(f)
				for _, x := range out {
					for _, br := range items(get(x, "branches")) {
						if strings.Contains(strOf(br), fs) {
							dup = true
						}
					}
				}
			}
			if dup {
				continue // ИначеЕсли той же цепочки: её ветки уже показаны у первого условия
			}
			out = append(out, pickTruthy(r, "where", "if", "result", "by", "branches", "maybe"))
			if len(out) >= limit {
				return out
			}
		}
	}
	return out
}

// --- реквизиты ---

// checks – сообщения при записи по полю реквизита объекта.
func (b *lookBuilder) checks() map[string][]any {
	out := map[string][]any{}
	for n, e := range b.events {
		if evKind(e) != "message" || !b.live(evCall(e)) {
			continue
		}
		d := evData(e)
		fld := py.Lower(reObjPrefix.Sub("", pyStr(or(get(d, "field"), "")), 0))
		if fld == "" || strings.Contains(fld, "[") {
			continue
		}
		if !slices.Contains(b.checkEv[fld], n) {
			b.checkEv[fld] = append(b.checkEv[fld], n)
		}
		rec := newD("stage", b.stage(at(e, 1)), "text", or(or(get(d, "text"), get(d, "tpl")), "текст собирает код"))
		mergeInto(rec, b.place(evCall(e), evLine(e)))
		b.putMaybe(rec, e)
		if v := get(d, "args"); truthy(v) {
			rec.Set("args", v)
		}
		under := newD()
		if ins := b.inputsOf(e, under); len(ins) > 0 {
			rec.Set("by", lOf(ins))
		}
		mergeInto(rec, under)
		out[fld] = append(out[fld], rec)
	}
	return out
}

func x0Of(x any) any {
	if s, ok := x.(string); ok {
		r := []rune(s)
		if len(r) == 0 {
			py.Throw("IndexError", "string index out of range")
		}
		return string(r[0])
	}
	return at(x, 0)
}

func x1Of(x any) any {
	if s, ok := x.(string); ok {
		r := []rune(s)
		if len(r) < 2 {
			py.Throw("IndexError", "string index out of range")
		}
		return string(r[1])
	}
	return at(x, 1)
}

func (b *lookBuilder) attrs(out D) D {
	fields := map[string]D{}
	for _, x0 := range items(get(out, "fields")) {
		x := asD(x0)
		if pyEq(idx(x, "of"), "объект") {
			fields[py.Lower(strOf(idx(x, "field")))] = x
		}
	}
	checks := b.checks()
	sets := map[string][]any{}
	decides := map[string][]decItem{}
	for n, e := range b.events {
		if !b.live(evCall(e)) {
			continue
		}
		d := evData(e)
		switch {
		case evKind(e) == "attr" && pyEq(get(d, "of"), "объект"):
			nm := pyStr(idx(d, "name"))
			if a, ok := b.attrNames[py.Lower(nm)]; ok {
				b.part("attr", a)
			} else {
				b.part("attr", pyStr(idx(d, "name")))
			}
			b.ev(n)
			rec := newD("stage", b.stage(at(e, 1)), "value", idx(d, "v"))
			mergeInto(rec, b.place(evCall(e), evLine(e)))
			b.putMaybe(rec, e)
			if v := get(d, "how"); truthy(v) {
				rec.Set("how", v)
			}
			under := newD()
			if ins := b.inputsOf(e, under); len(ins) > 0 {
				rec.Set("by", lOf(ins))
			}
			mergeInto(rec, under)
			k := py.Lower(nm)
			sets[k] = append(sets[k], rec)
			b.cur = nil
		case evKind(e) == "decision":
			for _, x := range inputsAll(d) {
				if pyEq(x0Of(x), "attr") {
					k := keyOf(x1Of(x))
					decides[k] = append(decides[k], decItem{!b.cd.isOwn(evCall(e)), e})
				}
			}
		}
	}
	bound := map[string][]string{}
	for _, it := range b.form.Items.All() {
		dp0, _ := it.XML.Get("DataPath")
		dp := py.Strip(dp0)
		head, rest, dot := strings.Cut(dp, ".")
		if dot && isObjWord(py.Lower(head)) && !strings.Contains(rest, ".") {
			bound[py.Lower(rest)] = append(bound[py.Lower(rest)], it.Name)
		}
	}
	res := newD()
	for n, a := range b.m.Attrs.All() {
		k := py.Lower(n)
		x := fields[k]
		title := a.Synonym
		if title == "" {
			title = n
		}
		rec := newD("name", n, "title", title)
		b.part("attr", n)
		for _, el := range bound[k] {
			b.add("element", el)
		}
		if x != nil {
			for _, st := range items(get(x, "steps")) {
				b.ev(get(st, "event"))
				b.libInputs(asD(st), isFalse(get(st, "own")))
			}
		}
		for _, ev := range b.checkEv[k] {
			b.ev(ev)
		}
		b.codeCheckRefs(k)
		if len(bound[k]) > 0 {
			rec.Set("elements", strs(bound[k]))
		}
		if truthy(x) {
			rec.Set("content", b.content(x, "value", "default", "platform", "steps", "text"))
		}
		if s := sets[k]; len(s) > 0 {
			rec.Set("set", lOf(s[:min(len(s), listMax)]))
		}
		dd := slices.Clone(decides[keyOf(k)])
		sort.SliceStable(dd, func(i, j int) bool { return !dd[i].lib && dd[j].lib })
		if len(dd) > 0 {
			got, more := b.decisions(dd)
			rec.Set("decides", lOf(got))
			if more > 0 {
				rec.Set("decides_more", more)
			}
		}
		if c := checks[k]; len(c) > 0 {
			rec.Set("checks", lOf(c))
		}
		if b.paths != nil {
			uses := items(b.paths.UsesAttr(k))
			for _, u := range uses {
				b.add("where", idx(u, "where"))
			}
			if len(uses) > 0 {
				rec.Set("code_uses", lOf(uses[:min(len(uses), usesMax)]))
				if len(uses) > usesMax {
					rec.Set("code_uses_more", len(uses)-usesMax)
				}
			}
			if cc := b.codeChecksOf(k); len(cc) > 0 {
				rec.Set("code_checks", lOf(cc))
			}
		}
		b.cur = nil
		if rec.Len() > 2 {
			res.Set(n, rec)
		}
	}
	return res
}

// codeChecks – проверки своего кода при записи (codepaths.checks) – раз на выжимку, кратко.
func (b *lookBuilder) codeChecks() []any {
	if !b.ccDone {
		b.ccDone = true
		var all []any
		if b.paths != nil {
			all = items(b.paths.Checks())
		}
		for _, c0 := range all {
			c := asD(c0)
			k := idx(c, "kind")
			var what string
			switch {
			case truthy(get(c, "text")):
				what = "сообщение «" + pyStr(idx(c, "text")) + "»"
				if pyEq(k, "сообщение и отказ") {
					what += " и отказ"
				}
			case pyEq(k, "проверка в вызове"):
				what = "проверка в " + pyStr(idx(c, "call")) + " (ей передан Отказ)"
			case pyEq(k, "отказ"):
				what = "Отказ = Истина"
			default:
				what = pyStr(k)
			}
			if f := get(c, "field"); truthy(f) {
				what += ", поле " + pyStr(f)
			}
			r := newD("where", idx(c, "where"), "what", what)
			if wh := get(c, "when"); truthy(wh) {
				r.Set("if", strings.Join(strsOf(wh), "; "))
			}
			r.Set("ran", idx(c, "ran"))
			for _, x := range []string{"why", "texts"} {
				if v := get(c, x); truthy(v) {
					r.Set(x, v)
				}
			}
			var modes []string
			for _, m := range items(get(c, "modes")) {
				modes = append(modes, pyStr(m))
			}
			b.cchecks = append(b.cchecks, codeCheck{r, get(c, "field"), modes})
		}
	}
	out := make([]any, 0, len(b.cchecks))
	for _, c := range b.cchecks {
		out = append(out, c.rec.Copy())
	}
	return out
}

func checkField(f any) string { return py.Lower(reObjPrefix.Sub("", pyStr(or(f, "")), 0)) }

// codeChecksOf – проверки своего кода по реквизиту шапки key.
func (b *lookBuilder) codeChecksOf(key string) []any {
	b.codeChecks()
	var out []any
	for _, c := range b.cchecks {
		if fld := checkField(c.field); fld != "" && !strings.Contains(fld, ".") && fld == key {
			out = append(out, c.rec.Copy())
		}
	}
	return out
}

// codeCheckRefs – ссылки части на проверки своего кода по реквизиту key: процедура и режимы записи.
func (b *lookBuilder) codeCheckRefs(key string) {
	if b.cur == nil {
		return
	}
	b.codeChecks()
	for _, c := range b.cchecks {
		if fld := checkField(c.field); fld != "" && !strings.Contains(fld, ".") && fld == key {
			b.add("where", idx(c.rec, "where"))
			for _, m := range c.modes {
				b.add("mode", m)
			}
		}
	}
}

// decisions – решения [(библиотека ли, событие)] → (записи, сколько не вошло): то же решение на разных этапах – одна
// запись с этапами через запятую.
func (b *lookBuilder) decisions(dd []decItem) ([]any, int) {
	var out []any
	seen := map[string]D{}
	extra := 0
	for _, it := range dd {
		e := it.e
		c := evCall(e)
		var w any = false
		if c >= 0 {
			w = b.jr.where(c, at(e, 3))
		}
		d := evData(e)
		key := keyOf(Tuple{w, get(d, "src"), idx(d, "v"), evMaybe(e)})
		if !truthy(at(e, 3)) || c < 0 {
			continue
		}
		if r, ok := seen[key]; ok {
			st := b.stage(at(e, 1))
			if !slices.Contains(strings.Split(strOf(idx(r, "stage")), ", "), st) {
				r.Set("stage", strOf(idx(r, "stage"))+", "+st)
			}
			continue
		}
		if len(out) >= listMax {
			extra++
			continue
		}
		r := b.decision(e)
		seen[key] = r
		out = append(out, r)
	}
	return out, extra
}

// decision – решение журнала: условие целиком и словами, итог, входы, ветки цепочки, место вызова библиотеки.
func (b *lookBuilder) decision(e any) D {
	d := evData(e)
	c, ln := evCall(e), evLine(e)
	b.procOf(c)
	if b.cur != nil && b.paths != nil && c >= 0 {
		for _, m := range b.paths.Modes(c, ln) {
			b.add("mode", m)
		}
	}
	rec := newD("stage", b.stage(at(e, 1)), "if", get(d, "src"), "result", idx(d, "v"))
	if b.isMaybe(e) {
		rec.Set("maybe", true)
	}
	rec.Set("where", b.jr.where(c, at(e, 3)))
	rec.Set("by", lOf(b.decBy(d)))
	if c >= 0 && b.paths != nil {
		ctx := b.paths.Decision(c, ln, idx(d, "v"))
		if v := get(ctx, "if"); truthy(v) {
			rec.Set("if", v)
		}
		if say := get(ctx, "say"); truthy(say) && lookWords(say) == lookWords(ifBare(pyStr(or(get(rec, "if"), "")))) {
			ctx = without(ctx, "say") // словами – то же, что кодом
		}
		for _, k := range []string{"say", "branches", "inside"} {
			if v := get(ctx, k); truthy(v) {
				rec.Set(k, v)
			}
		}
	}
	if c >= 0 && !b.cd.isOwn(c) {
		rec.Set("library", true)
		pl := b.place(c, ln)
		for _, k := range []string{"called_from", "called_code"} {
			if v := get(pl, k); truthy(v) {
				rec.Set(k, v)
			}
		}
	}
	if mi := b.maybeIf(e); truthy(mi) {
		if cf := get(rec, "called_from"); truthy(cf) && pyEq(get(mi, "called_from"), cf) {
			mi = without(mi, "called_from", "called_code")
		}
		rec.Set("maybe_if", mi)
	}
	return rec
}

// --- опции ---

func (b *lookBuilder) options() D {
	type fv struct {
		key, name, v any
	}
	var vals []fv
	seenK := map[string]bool{}
	for _, r := range items(get(b.j, "reads")) {
		if pyEq(at(r, 1), "fo") && !seenK[keyOf(at(r, 2))] {
			seenK[keyOf(at(r, 2))] = true
			vals = append(vals, fv{at(r, 2), at(r, 3), at(r, 5)})
		}
	}
	res := newD()
	for _, x := range vals {
		res.Set(pyStr(x.name), newD("name", x.name, "title", getOr(b.foSyn, pyStr(x.name), x.name), "value", x.v))
	}
	byKey := map[string]D{}
	for _, x := range vals {
		byKey[keyOf(x.key)] = asD(idx(res, pyStr(x.name)))
	}
	dec := map[D][]decItem{}
	for n, e := range b.events {
		if !b.live(evCall(e)) {
			continue
		}
		d := evData(e)
		k := evKind(e)
		if (k == "prop" || k == "message" || k == "attr") && !logWrite(e) {
			for _, x := range inputsAll(d) {
				kind, key, _ := strings.Cut(pyStr(x), ":")
				if kind != "fo" {
					continue
				}
				o := byKey[keyOf(key)]
				if o == nil {
					continue
				}
				b.part("option", pyStr(idx(o, "name")))
				b.ev(n)
				b.cur = nil
				var lk string
				var rec D
				switch k {
				case "prop":
					lk = "elements"
					rec = newD("element", idx(d, "el"), "prop", idx(d, "p"), "value", idx(d, "v"), "stage",
						b.stage(at(e, 1)), "maybe", b.isMaybe(e))
				case "message":
					lk = "messages"
					rec = newD("text", or(or(get(d, "text"), get(d, "tpl")), "текст собирает код"), "stage",
						b.stage(at(e, 1)), "maybe", b.isMaybe(e))
				default:
					lk = "attrs"
					rec = newD("attr", idx(d, "name"), "of", idx(d, "of"), "value", idx(d, "v"), "stage",
						b.stage(at(e, 1)))
				}
				lst := setdefaultL(o, lk)
				dupe := false
				for _, y := range *lst {
					if pyEq(y, rec) {
						dupe = true
						break
					}
				}
				if !dupe && lst.Len() < listMax {
					lst.Append(rec)
				}
			}
		} else if k == "decision" {
			for _, x := range inputsAll(d) {
				if !pyEq(x0Of(x), "fo") {
					continue
				}
				if o := byKey[keyOf(x1Of(x))]; o != nil {
					dec[o] = append(dec[o], decItem{!b.cd.isOwn(evCall(e)), e})
				}
			}
		}
	}
	// решения, все входы которых пришли через данные (журнал via_dec), – у опции; у библиотеки – только в вызове, где
	// по опции что-то поставлено или сообщено
	hit := map[string]map[int]bool{}
	for _, e := range b.events {
		switch evKind(e) {
		case "prop", "message", "attr", "raise":
			for _, x := range inputsAll(evData(e)) {
				if t := pyStr(x); strings.HasPrefix(t, "fo:") {
					k := keyOf(t[3:])
					if hit[k] == nil {
						hit[k] = map[int]bool{}
					}
					hit[k][evCall(e)] = true
				}
			}
		}
	}
	for _, e := range items(get(b.j, "via_dec")) {
		if !b.live(evCall(e)) {
			continue
		}
		own := b.cd.isOwn(evCall(e))
		for _, x := range items(get(evData(e), "from_in")) {
			if !pyEq(x0Of(x), "fo") {
				continue
			}
			k := keyOf(x1Of(x))
			if o := byKey[k]; o != nil && (own || hit[k][evCall(e)]) {
				dec[o] = append(dec[o], decItem{!own, e})
			}
		}
	}
	for _, o0 := range res.Values() {
		o := asD(o0)
		name := idx(o, "name")
		b.part("option", pyStr(name))
		dd := slices.Clone(dec[o])
		sort.SliceStable(dd, func(i, j int) bool { return !dd[i].lib && dd[j].lib })
		if len(dd) > 0 {
			got, more := b.decisions(dd)
			o.Set("decides", lOf(got))
			if more > 0 {
				o.Set("decides_more", more)
			}
			// сама опция во входах решения – «эта опция»
			var fk any
			for _, x := range vals {
				if pyEq(x.name, name) {
					fk = x.key
					break
				}
			}
			me := idx(b.token("fo", fk, false), "what")
			var nd []any
			for _, r := range got {
				var by []any
				for _, x := range items(idx(r, "by")) {
					if pyEq(idx(x, "what"), me) {
						by = append(by, with(asD(x), "what", "эта опция"))
					} else {
						by = append(by, x)
					}
				}
				nd = append(nd, with(asD(r), "by", lOf(by)))
			}
			o.Set("decides", lOf(nd))
		}
		if b.paths != nil {
			var fattrs []string
			for _, a := range items(get(o, "attrs")) {
				if pyEq(get(a, "of"), "форма") {
					fattrs = append(fattrs, strOf(idx(a, "attr")))
				}
			}
			uses := items(b.paths.UsesOption(pyStr(name), fattrs))
			for _, u := range uses {
				b.add("where", idx(u, "where"))
			}
			if len(uses) > 0 {
				o.Set("code_uses", lOf(uses[:min(len(uses), usesMax)]))
				if len(uses) > usesMax {
					o.Set("code_uses_more", len(uses)-usesMax)
				}
			}
		}
		b.cur = nil
	}
	b.optionContent(res)
	if b.paths != nil {
		// опция ↔ реквизит, табличная часть по местам своего кода (codepaths.option_links) – ссылки обеих частей
		low := map[string]string{}
		fa := py.NewDict[string, []string]()
		for n, o := range res.All() {
			low[py.Lower(n)] = n
			var xs []string
			for _, a := range items(get(o, "attrs")) {
				if pyEq(get(a, "of"), "форма") {
					xs = append(xs, strOf(idx(a, "attr")))
				}
			}
			fa.Set(n, xs)
		}
		for ol, keys := range b.paths.OptionLinks(fa).All() {
			on, ok := low[ol]
			if !ok {
				continue
			}
			for k := range keys {
				var p lpart
				if t, ok := b.tsNames[k]; ok {
					p = lpart{"table", t}
				} else if a, ok := b.attrNames[k]; ok {
					p = lpart{"attr", a}
				} else {
					continue
				}
				b.refTo(lpart{"option", on}, lref(p))
				b.refTo(p, lref{"option", on})
			}
		}
	}
	return res
}

// optionContent – состав опции из метаданных (fo_content) – в часть опции (content) и в ссылки опция → реквизит,
// табличная часть, элемент, который их показывает. Обратных ссылок у состава нет.
func (b *lookBuilder) optionContent(res D) {
	tm := b.m.TS
	for n, o0 := range res.All() {
		o := asD(o0)
		got := b.foItems[py.Lower(n)]
		if got == nil || (len(got.attrs) == 0 && len(got.tables) == 0 && len(got.columns) == 0 &&
			len(got.commands) == 0) {
			continue
		}
		rec := newD("about", "состав опции (метаданные): когда выключены все опции, в состав которых входит реквизит, "+
			"табличная часть или команда, платформа не показывает их на форме и не проверяет заполнение")
		var paths []string
		on := lpart{"option", n}
		for _, a := range got.attrs {
			an := a
			if v, ok := b.attrNames[py.Lower(a)]; ok {
				an = v
			}
			syn := an
			if v, ok := b.attrSyn[py.Lower(an)]; ok {
				syn = v
			}
			setdefaultL(rec, "attrs").Append(syn + " (" + an + ")")
			paths = append(paths, "объект."+py.Lower(an))
			b.refTo(on, lref{"attr", an})
		}
		for _, tc := range got.columns {
			t, c := tc[0], tc[1]
			tn := t
			if v, ok := b.tsNames[py.Lower(t)]; ok {
				tn = v
			}
			ts, _ := tm.Get(tn)
			var cols *py.Dict[string, *meta.Attr]
			tsyn := tn
			if ts != nil {
				cols = ts.Cols
				if ts.Synonym != "" {
					tsyn = ts.Synonym
				}
			}
			cn := c
			for x := range cols.All() {
				if py.Lower(x) == py.Lower(c) {
					cn = x
					break
				}
			}
			csyn := cn
			if ca, ok := cols.Get(cn); ok && ca != nil && ca.Synonym != "" {
				csyn = ca.Synonym
			}
			setdefaultL(rec, "columns").Append(tsyn + ": " + csyn + " (" + tn + "." + cn + ")")
			paths = append(paths, "объект."+py.Lower(tn)+"."+py.Lower(cn))
			b.refTo(on, lref{"table", tn})
		}
		for _, t := range got.tables {
			tn := t
			if v, ok := b.tsNames[py.Lower(t)]; ok {
				tn = v
			}
			tsyn := tn
			if ts, _ := tm.Get(tn); ts != nil && ts.Synonym != "" {
				tsyn = ts.Synonym
			}
			setdefaultL(rec, "tables").Append(tsyn + " (" + tn + ")")
			paths = append(paths, "объект."+py.Lower(tn))
			b.refTo(on, lref{"table", tn})
		}
		if len(got.commands) > 0 {
			rec.Set("commands", strs(got.commands))
		}
		for _, it := range b.form.Items.All() {
			dp, _ := it.XML.Get("DataPath")
			dp = strings.Replace(py.Lower(dp), "object.", "объект.", 1)
			if slices.Contains(paths, dp) {
				b.refTo(on, lref{"element", it.Name})
			}
		}
		o.Set("content", rec)
	}
}

// --- табличные части ---

func (b *lookBuilder) tables() D {
	type elCol struct {
		el  string
		col string
		has bool
	}
	bound := map[string][]elCol{}
	for _, it := range b.form.Items.All() {
		dp, _ := it.XML.Get("DataPath")
		bits := strings.Split(py.Strip(dp), ".")
		if len(bits) >= 2 && isObjWord(py.Lower(bits[0])) {
			if _, ok := b.tsNames[py.Lower(bits[1])]; ok {
				x := elCol{el: it.Name}
				if len(bits) > 2 {
					x.col, x.has = bits[2], true
				}
				bound[py.Lower(bits[1])] = append(bound[py.Lower(bits[1])], x)
			}
		}
	}
	type rowEv struct {
		n int
		e any
	}
	rows := map[string][]rowEv{}
	for n, e := range b.events {
		if evKind(e) == "row" && b.live(evCall(e)) {
			if _, ok := b.tsNames[py.Lower(pyStr(get(evData(e), "tab")))]; ok {
				k := py.Lower(pyStr(idx(evData(e), "tab")))
				rows[k] = append(rows[k], rowEv{n, e})
			}
		}
	}
	res := newD()
	for name, t := range b.m.TS.All() {
		k := py.Lower(name)
		title := t.Synonym
		if title == "" {
			title = name
		}
		rec := newD("name", name, "title", title)
		b.part("table", name)
		if els := bound[k]; len(els) > 0 {
			cols := t.Cols
			var names []string
			for _, x := range els {
				names = append(names, x.el)
			}
			rec.Set("elements", strs(names))
			var got []any
			for _, x := range els {
				if !x.has || x.col == "" {
					continue
				}
				ct := x.col
				for cn, a := range cols.All() {
					if py.Lower(cn) == py.Lower(x.col) {
						if a != nil && a.Synonym != "" {
							ct = a.Synonym
						}
						break
					}
				}
				got = append(got, newD("name", x.col, "title", ct, "element", x.el))
			}
			if len(got) > 0 {
				rec.Set("columns", lOf(got))
			}
			for _, x := range els {
				b.add("element", x.el)
			}
		}
		if rs := rows[k]; len(rs) > 0 {
			lst := newL()
			for _, r := range rs[:min(len(rs), listMax)] {
				b.ev(r.n)
				d := evData(r.e)
				rec2 := newD("stage", b.stage(at(r.e, 1)), "how", get(d, "how"), "field", get(d, "field"), "value",
					get(d, "v"))
				mergeInto(rec2, b.place(evCall(r.e), evLine(r.e)))
				lst.Append(b.putMaybe(rec2, r.e))
			}
			rec.Set("rows", lst)
		}
		if b.paths != nil {
			uses := items(b.paths.UsesAttr(k))
			for _, u := range uses {
				b.add("where", idx(u, "where"))
			}
			if len(uses) > 0 {
				rec.Set("code_uses", lOf(uses[:min(len(uses), usesMax)]))
				if len(uses) > usesMax {
					rec.Set("code_uses_more", len(uses)-usesMax)
				}
			}
		}
		b.cur = nil
		if rec.Len() > 2 {
			res.Set(name, rec)
		}
	}
	if b.paths != nil {
		// реквизит ↔ табличная часть через переменную процедуры (codepaths.attr_table_links) – ссылки обеих частей
		for a, tabs := range b.paths.AttrTableLinks().All() {
			an, ok := b.attrNames[a]
			if !ok || an == "" {
				continue
			}
			for _, t := range sortedSet(tabs) {
				tn, ok := b.tsNames[t]
				if !ok {
					py.Throw("KeyError", py.ReprStr(t))
				}
				b.refTo(lpart{"attr", an}, lref{"table", tn})
				b.refTo(lpart{"table", tn}, lref{"attr", an})
			}
		}
	}
	return res
}

// --- события формы ---

// events – этапы журнала по порядку с псевдокодом от вызовов первого уровня этапа. only – номера этапов (их
// процедуры – в procs), остальные пропускаются; nil – все.
func (b *lookBuilder) stageEvents(only map[int]bool) []any {
	jr := b.jr
	tops := map[int][]int{}
	for i, p := range jr.Parent {
		if p == -1 || jr.StageOf[pyI(p, len(jr.StageOf))] != jr.StageOf[i] {
			tops[jr.StageOf[i]] = append(tops[jr.StageOf[i]], i)
		}
	}
	var out []any
	stages := items(idx(b.j, "stages"))
	for si, st0 := range stages {
		if only != nil && !only[si] {
			continue
		}
		st := asD(st0)
		var lines []string
		for _, c := range tops[si] {
			b.render(c, 0, &lines, ownDepth)
		}
		if len(lines) > stageLines {
			lines = append(lines[:stageLines:stageLines], ellipsis+" ещё "+strconv.Itoa(len(lines)-stageLines)+
				" строк: proc <процедура>")
		}
		rec := newD("stage", idx(st, "name"), "kind", idx(st, "kind"), "handlers", or(get(st, "handlers"), newL()))
		if p := get(st, "parent"); p != nil {
			rec.Set("of", idx(asD(at(idx(b.j, "stages"), jint(p))), "name"))
		}
		if v := get(st, "outcome"); truthy(v) {
			rec.Set("outcome", v)
		}
		if len(lines) > 0 {
			rec.Set("code", strs(lines))
		}
		out = append(out, rec)
		b.part("event", strconv.Itoa(si))
		b.tree(tops[si], 0)
		b.cur = nil
	}
	for key, calls := range b.procCalls.All() {
		b.part("proc", key)
		b.tree(calls, 0)
		b.cur = nil
	}
	return out
}

// evLineText – ev_line: событие журнала строкой псевдокода; ok=false – не для агента.
func (b *lookBuilder) evLineText(e any) (string, bool) {
	k, d := evKind(e), evData(e)
	mark := ""
	if b.isMaybe(e) {
		switch k {
		case "prop", "attr", "message", "raise":
			mark = b.maybeMark(e, 0, false)
		default:
			mark = " (при некоторых данных)"
		}
	}
	ln := "стр. " + pyStr(at(e, 3)) + ": "
	pair := func(x any) string { return pyStr(or(at(x, 2), at(x, 1))) + " = " + pyStr(at(x, 3)) }
	switch k {
	case "decision":
		var by, fl []string
		for _, x := range items(get(d, "in")) {
			by = append(by, pair(x))
		}
		for _, x := range items(get(d, "from_in")) {
			fl = append(fl, pair(x))
		}
		var src any
		if b.paths != nil && evCall(e) >= 0 {
			if s, ok := b.paths.CondText(evCall(e), evLine(e)); ok && s != "" {
				src = s
			}
		}
		if src == nil {
			src = get(d, "src")
		}
		s := ln + pyStr(src) + " → " + pyStr(idx(d, "v")) + mark
		if len(by) > 0 {
			s += "  [" + strings.Join(by, "; ") + "]"
		}
		if len(fl) > 0 {
			s += "  [через данные: " + strings.Join(fl, "; ") + "]"
		}
		return s, true
	case "prop":
		by := b.inputsOf(e, nil)
		var why []string
		for _, x := range by {
			why = append(why, pyStr(idx(x, "what"))+" = "+pyStr(idx(x, "value")))
		}
		if pyEq(idx(d, "p"), "списоквыбора") {
			what := pyStr(or(get(d, "how"), "меняет"))
			if v := get(d, "v"); v != nil && !pyEq(v, "") {
				what += " " + pyStr(v)
			}
			return ln + "Элементы." + pyStr(idx(d, "el")) + ".СписокВыбора: " + what + mark, true
		}
		s := ln + "Элементы." + pyStr(idx(d, "el")) + "." + pyStr(idx(d, "p")) + " = " + pyStr(idx(d, "v")) + mark
		if len(why) > 0 {
			s += "  [по: " + strings.Join(why, "; ") + "]"
		}
		return s, true
	case "attr":
		var of string
		switch {
		case pyEq(idx(d, "of"), "объект"):
			of = "Объект"
		case pyEq(idx(d, "of"), "форма"):
			of = "Форма"
		default:
			return "", false
		}
		return ln + of + "." + pyStr(idx(d, "name")) + " = " + pyStr(idx(d, "v")) + mark, true
	case "message":
		t := or(or(get(d, "text"), get(d, "tpl")), "текст собирает код")
		if logWrite(e) { // журнал регистрации – не сообщение: пользователь его не видит
			return ln + "ЗаписьЖурналаРегистрации «" + flatText(t) + "»" + mark, true
		}
		s := ln + "Сообщение «" + pyStr(t) + "»"
		if f := get(d, "field"); truthy(f) {
			s += " (поле " + pyStr(f) + ")"
		}
		return s + mark, true
	case "raise":
		if t := get(d, "text"); truthy(t) {
			return ln + "ВызватьИсключение «" + flatText(t) + "»" + mark, true
		}
	case "row":
		return py.RStrip(ln+"строки «"+pyStr(idx(d, "tab"))+"»: "+pyStr(idx(d, "how"))+" "+
			pyStr(or(get(d, "field"), ""))) + mark, true
	case "query":
		var ts []string
		if v := get(d, "tables"); truthy(v) {
			ts = joinStrs(v)
		} else {
			ts = []string{"(текст неизвестен)"}
		}
		return ln + "запрос к " + strings.Join(ts, ", ") + mark, true
	case "add":
		return ln + "добавляет на форму " + pyStr(idx(d, "what")) + " " + pyStr(get(d, "name")) + mark, true
	case "write":
		var res string
		switch w := get(d, "written"); {
		case w == nil:
			res = "зависит от данных"
		case pyEq(w, true):
			res = "записан"
		case pyEq(w, false):
			res = "не записан"
		default:
			py.Throw("KeyError", pyRepr(w))
		}
		s := "Запись " + pyStr(idx(d, "what")) + ": " + res
		if v := get(d, "why"); truthy(v) {
			s += " – " + pyStr(v)
		}
		return s, true
	case "frontier", "cancel", "open_form":
		return ln + k + ": " + pyStr(or(or(get(d, "why"), get(d, "how")), get(d, "form"))) + mark, true
	}
	return "", false
}

// joinStrs – элементы для str.join: не строка – TypeError, как у Python.
func joinStrs(v any) []string {
	var out []string
	for i, x := range items(v) {
		s, ok := x.(string)
		if !ok {
			py.Throw("TypeError", "sequence item "+strconv.Itoa(i)+": expected str instance, "+typeName(x)+" found")
		}
		out = append(out, s)
	}
	return out
}

// libResults – что вызов библиотеки сделал форме и объекту: свойства и реквизиты, сообщения по полям объекта,
// прочие сообщения, исключения; повторы – один раз.
func (b *lookBuilder) libResults(call, limit int) []libRes {
	jr := b.jr
	stack, n := []int{call}, 0
	whole := jr.Maybe[call] != 0 // весь вызов «при некоторых данных» – пометка у строки вызова
	var got [4][]libRes
	total := func() int { return len(got[0]) + len(got[1]) + len(got[2]) + len(got[3]) }
	for len(stack) > 0 && n < limit && total() < 60 {
		c := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		n++
		if jr.Rolled[c] {
			continue
		}
		for _, k := range jr.ByCall[c] {
			e := b.events[k]
			d := evData(e)
			if !pyEq(at(e, 1), jr.StageOf[call]) {
				continue // событие этапа, начатого внутри вызова (запись из кода), – у того этапа
			}
			var slot int
			var r string
			switch kind := evKind(e); {
			case kind == "prop":
				if pyEq(idx(d, "p"), "списоквыбора") {
					r = pyStr(idx(d, "el")) + ".СписокВыбора: " + pyStr(or(get(d, "how"), "меняет"))
					if v := get(d, "v"); v != nil && !pyEq(v, "") {
						r += " " + pyStr(v)
					}
				} else {
					r = pyStr(idx(d, "el")) + "." + pyStr(idx(d, "p")) + " = " + pyStr(idx(d, "v"))
				}
			case kind == "attr" && (pyEq(get(d, "of"), "объект") || pyEq(get(d, "of"), "форма")):
				of := "Форма"
				if pyEq(idx(d, "of"), "объект") {
					of = "Объект"
				}
				r = of + "." + pyStr(idx(d, "name")) + " = " + pyStr(idx(d, "v"))
			case kind == "message" && !logWrite(e):
				slot = 2
				if b.ownField(get(d, "field")) {
					slot = 1
				}
				r = "сообщение «" + flatText(or(or(get(d, "text"), get(d, "tpl")), "текст собирает код")) + "»"
			case kind == "raise" && truthy(get(d, "text")):
				slot, r = 3, "исключение «"+flatText(idx(d, "text"))+"»"
			case kind == "row" && b.detail:
				r = py.RStrip("строки «" + pyStr(idx(d, "tab")) + "»: " + pyStr(idx(d, "how")) + " " +
					pyStr(or(get(d, "field"), "")))
			default:
				continue
			}
			mark := ""
			if !whole {
				mark = b.maybeMark(e, call, true)
			}
			x := libRes{r: r, mark: mark}
			if mark != "" {
				if u := b.underOf(e); truthy(u) {
					x.key = &mifKey{jint(at(u, 0)), jint(at(u, 1)), isFalse(b.sideOf(e, u))}
				}
			}
			// свойства – только подряд одинаковые (порядок решает итог), сообщения и исключения – все повторы
			ys := got[slot]
			if slot == 0 && len(ys) > 0 {
				ys = ys[len(ys)-1:]
			}
			dup := false
			for _, y := range ys {
				if y.r == x.r && y.mark == x.mark {
					dup = true
					break
				}
			}
			if !dup {
				got[slot] = append(got[slot], x)
			}
		}
		var next []int
		for _, k := range jr.Kids[c] {
			if jr.StageOf[k] == jr.StageOf[call] && !(b.detail && b.cd.isOwn(k)) {
				next = append(next, k)
			}
		}
		for i := len(next) - 1; i >= 0; i-- {
			stack = append(stack, next[i])
		}
	}
	b.libOwn = len(got[0]) + len(got[1])
	return slices.Concat(got[0], got[1], got[2], got[3])
}

// ownField – поле сообщения – данные этого объекта: реквизит, табличная часть или колонка её строки.
func (b *lookBuilder) ownField(field any) bool {
	f := reObjPrefix.Sub("", py.Strip(pyStr(or(field, ""))), 0)
	head := py.Lower(reHeadSplit.Split(f, 1)[0])
	if head == "" {
		return false
	}
	_, a := b.attrNames[head]
	_, t := b.tsNames[head]
	return a || t
}

// condsOf – detail: условия своего кода без входов (журнал cond_lines) у вызова → [(строка, итог)].
func (b *lookBuilder) condsOf(call int) []condLine {
	if !b.condsDone {
		b.condsDone = true
		b.conds = map[int][]condLine{}
		for _, x := range items(get(b.j, "cond_lines")) {
			xs := items(x)
			if len(xs) != 3 {
				py.Throw("ValueError", "not enough values to unpack (expected 3)")
			}
			c, ln, bits := jint(xs[0]), jint(xs[1]), jint(xs[2])
			v := "Истина и Ложь"
			switch bits {
			case 1:
				v = "Истина"
			case 2:
				v = "Ложь"
			case 4:
				v = "неизвестно"
			}
			b.conds[c] = append(b.conds[c], condLine{ln, v})
		}
	}
	return b.conds[call]
}

// libInner – внутри вызова библиотеки (detail): свои процедуры, которые она вызвала, и неисполненные вызовы двух
// верхних уровней под ней.
func (b *lookBuilder) libInner(call int) ([]int, []string) {
	jr := b.jr
	type cd struct{ c, depth int }
	var own []int
	var cut []string
	var stack []cd
	kids := jr.Kids[call]
	for i := len(kids) - 1; i >= 0; i-- {
		stack = append(stack, cd{kids[i], 1})
	}
	for len(stack) > 0 {
		x := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if jr.StageOf[x.c] != jr.StageOf[call] {
			continue
		}
		if b.cd.isOwn(x.c) {
			own = append(own, x.c)
			continue
		}
		if b.statusOf(x.c) != "" {
			if n := b.procName(x.c); x.depth <= 2 && !slices.Contains(cut, n) {
				cut = append(cut, n)
			}
			continue
		}
		ks := jr.Kids[x.c]
		for i := len(ks) - 1; i >= 0; i-- {
			stack = append(stack, cd{ks[i], x.depth + 1})
		}
	}
	return own, cut
}

// groupText – результаты свёрнутого вызова строкой: подряд с одной пометкой – вместе («оба – ...», «все N – ...»);
// те же результаты при разных условиях – «если А; или если Б», при обеих ветках одного «Если ... Иначе» – без пометки.
func (b *lookBuilder) groupText(res []libRes) string {
	type group struct {
		items, marks []string
		keys         []*mifKey
	}
	var groups []*group
	for _, x := range res {
		if n := len(groups); n > 0 && len(groups[n-1].marks) == 1 && groups[n-1].marks[0] == x.mark {
			groups[n-1].items = append(groups[n-1].items, x.r)
		} else {
			groups = append(groups, &group{[]string{x.r}, []string{x.mark}, []*mifKey{x.key}})
		}
	}
	allMarks := func(xs ...[]string) bool {
		for _, ms := range xs {
			for _, m := range ms {
				if m == "" {
					return false
				}
			}
		}
		return true
	}
	var merged []*group
	for _, g := range groups {
		if n := len(merged); n > 0 && slices.Equal(merged[n-1].items, g.items) && allMarks(g.marks, merged[n-1].marks) {
			merged[n-1].marks = append(merged[n-1].marks, g.marks...)
			merged[n-1].keys = append(merged[n-1].keys, g.keys...)
		} else {
			merged = append(merged, g)
		}
	}
	var out []string
	for _, g := range merged {
		marks := g.marks
		if len(marks) > 1 && b.bothWays(g.keys) {
			marks = []string{""}
		}
		var mark string
		if len(marks) > 1 {
			var inner []string
			for i, m := range marks {
				s := py.Slice(py.Strip(m), 1, -1)
				if i > 0 {
					s = strings.Replace(s, "при некоторых данных: ", "", 1)
				}
				inner = append(inner, s)
			}
			mark = " (" + strings.Join(inner, "; или ") + ")"
		} else {
			mark = marks[0]
		}
		if mark != "" && len(g.items) > 1 {
			n := len(g.items)
			cnt := "оба"
			if n != 2 {
				cnt = "все " + strconv.Itoa(n)
			}
			out = append(out, strings.Join(g.items, "; ")+" ("+cnt+" – "+py.Slice(py.Strip(mark), 1, -1)+")")
		} else {
			for _, r := range g.items {
				out = append(out, r+mark)
			}
		}
	}
	return strings.Join(out, "; ")
}

// bothWays – условия – обе ветки одного «Если ... Иначе» без ИначеЕсли: итог при любых данных.
func (b *lookBuilder) bothWays(keys []*mifKey) bool {
	if b.paths == nil {
		return false
	}
	at2 := map[cl]bool{}
	negs := map[bool]bool{}
	for _, k := range keys {
		if k == nil {
			return false
		}
		at2[cl{k.call, k.line}] = true
		negs[k.neg] = true
	}
	if len(at2) != 1 || len(negs) != 2 {
		return false
	}
	found, ok := b.paths.at(keys[0].call, keys[0].line)
	return ok && truthy(found.s) && pk(found.s) == "if" && len(items(tt(found.s, 1))) == 1 && tt(found.s, 2) != nil
}

type bodyItem struct {
	line, order, x int
	text           string // "e" – событие, "c" – вызов, иначе – готовая строка
	cond           *condLine
	condSrc        string
}

// render – вызов строками псевдокода: свой – события и вложенные вызовы по строкам, библиотека – одной строкой с тем,
// что она сделала форме и объекту.
func (b *lookBuilder) render(call, depth int, lines *[]string, ownOnly int) {
	jr := b.jr
	pad := strings.Repeat("  ", depth)
	st := b.statusOf(call)
	mark := ""
	if jr.Maybe[call] != 0 {
		mark = " (при некоторых данных)"
	}
	name := b.procName(call)
	if st != "" {
		*lines = append(*lines, pad+name+"() – не исполнен: "+st+mark)
		return
	}
	if jr.Rolled[call] {
		*lines = append(*lines, pad+name+"() – откачен (бюджет)"+mark)
		return
	}
	if !b.cd.isOwn(call) {
		res := b.libResults(call, 3000)
		// подробно (часть «Провести»): что сделано форме и объекту и сообщения по его полям – все (до listMax)
		n := libResults
		if b.detail {
			n = min(max(libResults, b.libOwn), listMax)
		}
		tail := b.groupText(res[:min(n, len(res))])
		if len(res) > n {
			tail += " и ещё " + strconv.Itoa(len(res)-n)
		}
		var own []int
		var cut []string
		if b.detail {
			own, cut = b.libInner(call)
		}
		if len(cut) > 0 {
			if tail != "" {
				tail += "; "
			}
			tail += "не исполнено (бюджет): " + strings.Join(cut[:min(len(cut), listMax)], ", ")
			if len(cut) > listMax {
				tail += " и ещё " + strconv.Itoa(len(cut)-listMax)
			}
		}
		s := pad + name + "()" + mark
		if tail != "" {
			s += " → " + tail
		}
		*lines = append(*lines, s)
		for _, c := range own {
			at := len(*lines)
			b.render(c, depth+1, lines, ownOnly)
			(*lines)[at] += " – её вызвала библиотека выше"
		}
		return
	}
	*lines = append(*lines, pad+name+"()"+mark)
	var body []bodyItem
	for _, k := range jr.ByCall[call] {
		e := b.events[k]
		if pyEq(at(e, 1), jr.StageOf[call]) { // этап, начатый внутри вызова, – свой псевдокод (events)
			body = append(body, bodyItem{line: evLine(e), order: 0, x: k, text: "e"})
		}
	}
	for _, kid := range jr.Kids[call] {
		if jr.StageOf[kid] == jr.StageOf[call] {
			body = append(body, bodyItem{line: jr.Line[kid], order: 1, x: kid, text: "c"})
		}
	}
	if b.paths != nil { // цикл, тело которого не исполнялось (нет строк), – событий у него нет
		for n, sl := range b.paths.SkippedLoops(call) {
			body = append(body, bodyItem{line: sl.Line, order: 2, x: n,
				text: "стр. " + strconv.Itoa(sl.Line) + ": " + sl.Head + " – тело не исполнялось: " + sl.Body})
		}
	}
	if b.detail && b.paths != nil {
		dec := map[int]bool{}
		for _, k := range jr.ByCall[call] {
			if evKind(b.events[k]) == "decision" {
				dec[evLine(b.events[k])] = true
			}
		}
		for _, c := range b.condsOf(call) {
			if dec[c.line] {
				continue
			}
			if src, ok := b.paths.CondText(call, c.line); ok && src != "" {
				cc := c
				body = append(body, bodyItem{line: c.line, order: 0, x: -1, cond: &cc, condSrc: src})
			}
		}
	}
	sort.SliceStable(body, func(i, k int) bool {
		a, c := body[i], body[k]
		if a.line != c.line {
			return a.line < c.line
		}
		if a.order != c.order {
			return a.order < c.order
		}
		return a.x < c.x
	})
	start := len(*lines)
	type shownKey struct{ line, v string }
	shown := map[shownKey]bool{} // невзятые ветки – раз на строку решения и итог (решения в цикле повторяются)
	untaken := func(line int, v any) {
		for _, u := range b.paths.Untaken(call, line, v) {
			*lines = append(*lines, pad+"    ↳ не исполнялось – "+u[0]+": "+u[1])
		}
	}
	for _, it := range body {
		if it.cond != nil { // условие без входов (detail): итог и невзятые ветки
			*lines = append(*lines, pad+"  стр. "+strconv.Itoa(it.cond.line)+": "+it.condSrc+" → "+it.cond.v)
			if k := (shownKey{strconv.Itoa(it.cond.line), keyOf(it.cond.v)}); (it.cond.v == "Истина" ||
				it.cond.v == "Ложь") && !shown[k] {
				shown[k] = true
				untaken(it.cond.line, it.cond.v)
			}
			continue
		}
		switch it.text {
		case "e":
			e := b.events[it.x]
			if s, ok := b.evLineText(e); ok && s != "" {
				*lines = append(*lines, pad+"  "+s)
			}
			if evKind(e) == "decision" && b.paths != nil {
				v := idx(evData(e), "v")
				if k := (shownKey{pyRepr(at(e, 3)), keyOf(v)}); !shown[k] {
					shown[k] = true
					untaken(evLine(e), v)
				}
			}
		case "c":
			if depth+1 < ownOnly || !b.cd.isOwn(it.x) {
				b.render(it.x, depth+1, lines, ownDepth)
			} else {
				*lines = append(*lines, pad+"  "+b.procName(it.x)+"() – подробнее: proc "+b.jr.module(it.x).name)
			}
		default:
			*lines = append(*lines, pad+"  "+it.text)
		}
	}
	key := b.procName(call)
	got := setdefaultL(b.procs, key)
	if got.Len() < 3 {
		calls, _ := b.procCalls.Get(key)
		b.procCalls.Set(key, append(calls, call))
		from := "платформа"
		if jr.Parent[call] >= 0 {
			from = b.jr.where(jr.Parent[call], jr.Line[call])
		}
		var code []string
		for _, x := range (*lines)[start-1:] {
			code = append(code, x[min(len(pad), len(x)):])
		}
		got.Append(newD("stage", b.stage(jr.StageOf[call]), "maybe", jr.Maybe[call] != 0, "called_from", from,
			"code", strs(code)))
	}
}

// --- запись ---

func (b *lookBuilder) write(w any) any {
	out := newD()
	for _, e := range b.events {
		if evKind(e) == "write" {
			d := evData(e)
			out.Set("what", idx(d, "what"))
			out.Set("written", idx(d, "written"))
			out.Set("why", get(d, "why"))
		}
	}
	if truthy(w) {
		ex := newD()
		for _, k := range []string{"written", "why", "maybe", "required", "text"} {
			if v := get(w, k); !emptyish(v) {
				ex.Set(k, v)
			}
		}
		out.Set("explain", ex)
	}
	cc := b.codeChecks()
	if out.Len() > 0 && len(cc) > 0 {
		out.Set("code_checks", lOf(cc))
	}
	if out.Len() == 0 {
		return nil
	}
	return out
}

// lookFoContent – fo_content: состав функциональных опций у объекта формы из метаданных; нет метаданных – пусто.
func lookFoContent(c *ExplainCtx) map[string]*foContent {
	out := map[string]*foContent{}
	var by *py.Dict[string, []string]
	failed := false
	if exc := catchPy(func() {
		fi, err := c.Repo.FunctionalOptions()
		if err != nil {
			failed = true
			return
		}
		if fi != nil {
			by = fi.ByObject
		}
	}); exc != nil || failed { // без состава опций: выжимка без него
		return out
	}
	name := c.Meta.Name
	if name == "" || name == meta.NoName {
		name = c.Name
	}
	pre := c.T + "." + name + "."
	for key, opts := range by.All() {
		rest, ok := strings.CutPrefix(key, pre)
		if !ok {
			continue
		}
		bits := strings.Split(rest, ".")
		for _, o := range opts {
			x := out[py.Lower(o)]
			if x == nil {
				x = &foContent{}
				out[py.Lower(o)] = x
			}
			switch {
			case bits[0] == "Attribute" && len(bits) == 2:
				if !slices.Contains(x.attrs, bits[1]) {
					x.attrs = append(x.attrs, bits[1])
				}
			case bits[0] == "TabularSection" && len(bits) == 2:
				if !slices.Contains(x.tables, bits[1]) {
					x.tables = append(x.tables, bits[1])
				}
			case bits[0] == "TabularSection" && len(bits) == 4 && bits[2] == "Attribute":
				if !slices.Contains(x.columns, [2]string{bits[1], bits[3]}) {
					x.columns = append(x.columns, [2]string{bits[1], bits[3]})
				}
			case bits[0] == "Command" && len(bits) == 2:
				if !slices.Contains(x.commands, bits[1]) {
					x.commands = append(x.commands, bits[1])
				}
			}
		}
	}
	return out
}

// Assemble – assemble: контекст объяснения (PrepareWith), объяснение (ExplainRun) и журнал → выжимка.
func Assemble(c *ExplainCtx, out, journal, f D) D {
	m, form := c.Meta, c.Form
	result := c.Result
	if !truthy(result) {
		result = newD()
	}
	jr := NewJournal(journal)
	cd := NewCode(jr, c.Src, m, form, c.FoSyn, c.EnumValues, c.Own)
	paths := NewPaths(jr, cd, m, form, c.FoSyn, c.EnumValues)
	foSyn := c.FoSyn
	if !truthy(foSyn) {
		foSyn = newD()
	}
	b := newLookBuilder(jr, cd, m, form, result, foSyn, paths)
	b.foItems = lookFoContent(c)
	var title any = m.Synonym
	if m.Synonym == "" {
		title = nil
		if m.Name != meta.NoName {
			title = m.Name
		}
	}
	scenario := newD("object", idx(f, "base"), "title", title, "form", c.FormName, "new", !truthy(get(f, "existing")),
		"write", truthy(get(f, "write")), "data", or(get(f, "data"), newD()), "change", or(get(f, "change"), newL()))
	if truthy(get(f, "write")) && m.Kind == "Document" {
		scenario.Set("write_mode", "Записать (без проведения): РежимЗаписи = Запись")
	}
	look := newD("version", lookVersion, "scenario", scenario)
	look.Set("elements", b.elements(out))
	look.Set("attrs", b.attrs(out))
	look.Set("options", b.options())
	look.Set("tables", b.tables())
	look.Set("events", lOf(b.stageEvents(nil)))
	look.Set("procs", b.procs)
	look.Set("write", b.write(get(out, "write")))
	look.Set("form_xml_only", or(get(out, "xml_only"), newD()))
	look.Set("refs", b.refsOut(look))
	return look
}
