// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/impact.py: исходники до и после правки (Index), модули и процедуры, вызывающие, затронутые
// объекты (touched).
package flows

import (
	"errors"
	"fmt"
	"math/big"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// impFail – исключение Python, которое impact не ловит (ошибка исходников, поиска): до границы Impact – panic.
type impFail struct{ err error }

func impMust[T any](v T, err error) T {
	if err != nil {
		panic(impFail{err})
	}
	return v
}

func impCheck(err error) {
	if err != nil {
		panic(impFail{err})
	}
}

// impCatch – ошибка из impFail, valFail или исключение Python (*py.Exc); иная паника – дальше.
func impCatch(err *error) {
	if r := recover(); r != nil {
		switch x := r.(type) {
		case impFail:
			*err = x.err
		case valFail:
			*err = x.err
		case *py.Exc:
			*err = x
		default:
			panic(r)
		}
	}
}

// impMod – _module: вид модуля ("object" | "manager" | "recordset" | "common" | "form" | ""), тип, имя объекта.
type impMod struct{ mk, kind, name string }

func impModule(repo *source.Repo, path string) impMod {
	_, rel := Split(repo, path)
	parts := strings.Split(rel, "/")
	name := ""
	if len(parts) > 1 {
		name = parts[1]
	}
	if parts[0] == "CommonModules" {
		return impMod{"common", "CommonModule", name}
	}
	kind := impKindOfDir[parts[0]]
	for _, p := range parts {
		if p == "Forms" {
			return impMod{"form", kind, name}
		}
	}
	if parts[0] == "CommonForms" {
		return impMod{"form", kind, name}
	}
	switch parts[len(parts)-1] {
	case "ObjectModule.bsl":
		return impMod{"object", kind, name}
	case "ManagerModule.bsl":
		return impMod{"manager", kind, name}
	case "RecordSetModule.bsl":
		return impMod{"recordset", kind, name}
	}
	return impMod{"", kind, name}
}

// impProc – процедура модуля (_procs): имя, строки начала и конца, текст, параметры, экспорт.
type impProc struct {
	Name      string
	Line, End int
	Text      string
	Params    []string
	Export    bool
	lines     []string
	linesOnce sync.Once
}

// Lines – text.splitlines() (память на процедуру).
func (p *impProc) Lines() []string {
	p.linesOnce.Do(func() { p.lines = py.SplitLines(p.Text) })
	return p.lines
}

var (
	impValRe    = pyre.MustCompile(`^\s*(?:Знач|Val)\s+`, pyre.I)
	impExportRe = pyre.MustCompile(`\s*(?:Экспорт|Export)\b`, pyre.I)
)

// impProcs – _procs: процедуры модуля по порядку.
func impProcs(text string) []*impProc {
	var out []*impProc
	// номер строки позиции – text.count("\n", 0, pos) + 1 у Python; здесь – поиском по смещениям переводов строк
	// (подсчёт от начала на каждую процедуру – квадратичен по длине модуля)
	var nl []int
	for i := strings.IndexByte(text, '\n'); i >= 0; {
		nl = append(nl, i)
		j := strings.IndexByte(text[i+1:], '\n')
		if j < 0 {
			break
		}
		i += j + 1
	}
	lineAt := func(pos int) int {
		n, _ := slices.BinarySearch(nl, pos)
		return n + 1
	}
	for _, m := range ProcRe.FindIter(text) {
		stop := len(text)
		if e := EndRe.SearchAt(text, m.End(0)); e != nil {
			stop = e.End(0)
		}
		body := text[m.Start(0):stop]
		head := body
		if i := strings.IndexByte(body, ')'); i >= 0 {
			head = body[:i+1]
		}
		tail := py.Slice(body[len(head):], 0, 40)
		var params []string
		if i := strings.IndexByte(head, '('); i >= 0 {
			inner := head[i+1:]
			if inner != "" {
				_, w := lastRune(inner)
				inner = inner[:len(inner)-w]
			}
			for _, p := range strings.Split(inner, ",") {
				p = impValRe.Sub("", p, 0)
				p, _, _ = strings.Cut(p, "=")
				if p = py.Strip(p); p != "" {
					params = append(params, p)
				}
			}
		}
		out = append(out, &impProc{Name: m.Group(1), Line: lineAt(m.Start(0)), End: lineAt(stop), Text: body,
			Params: params,
			Export: impExportRe.Match(tail) != nil})
	}
	return out
}

func lastRune(s string) (rune, int) {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] < 0x80 || s[i] >= 0xC0 {
			r := []rune(s[i:])
			if len(r) > 0 {
				return r[0], len(s) - i
			}
		}
	}
	return 0, 1
}

// impEnclosing – _enclosing: процедура, в которой строка line.
func impEnclosing(procs []*impProc, line int) *impProc {
	for _, p := range procs {
		if p.Line <= line && line <= p.End {
			return p
		}
	}
	return nil
}

var (
	impLitUndef  = pyre.MustCompile(`Неопределено|Undefined`, pyre.I)
	impLitEmpty  = pyre.MustCompile(`\.(?:ПустаяСсылка|EmptyRef)\(\)$`, pyre.I)
	impLitTrue   = pyre.MustCompile(`Истина|True`, pyre.I)
	impLitFalse  = pyre.MustCompile(`Ложь|False`, pyre.I)
	impLitNum    = pyre.MustCompile(`-?\d+(?:\.\d+)?`, 0)
	impLitStr    = pyre.MustCompile(`"[^"]*"`, 0)
	impLitEnum   = pyre.MustCompile(`(?:Перечисления|Справочники|ПланыВидовХарактеристик)\.\w+\.\w+`, pyre.I)
	impLitPredef = pyre.MustCompile(`(?:ПредопределенноеЗначение|PredefinedValue)\s*\(\s*"(Перечисление|Справочник|`+
		`ПланВидовХарактеристик)\.(\w+\.\w+)"\s*\)`, pyre.I)
)

// impLiteral – _literal: значение выражения кода для данных сценария.
func impLiteral(expr string) any {
	e := py.Strip(expr)
	switch {
	case impLitUndef.FullMatch(e) != nil:
		return nil
	case impLitEmpty.Search(e) != nil:
		return ""
	case impLitTrue.FullMatch(e) != nil:
		return true
	case impLitFalse.FullMatch(e) != nil:
		return false
	case impLitNum.FullMatch(e) != nil:
		if strings.Contains(e, ".") {
			f, _ := strconv.ParseFloat(impASCIIDigits(e), 64)
			return f
		}
		return impInt(e)
	case impLitStr.FullMatch(e) != nil:
		return e[1 : len(e)-1]
	case impLitEnum.FullMatch(e) != nil:
		return e
	}
	if m := impLitPredef.FullMatch(e); m != nil {
		return impPredef[py.Lower(m.Group(1))] + "." + m.Group(2)
	}
	return "заполнено"
}

// impASCIIDigits – цифры Unicode (\d Python) – десятичными ASCII: int() и float() Python их принимают.
func impASCIIDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' || r == '-' || r == '.' {
			b.WriteRune(r)
		} else if py.IsDigit(r) {
			b.WriteByte(byte('0' + impDigitVal(r)))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func impDigitVal(r rune) int {
	for _, z := range impZeros {
		if r >= z && r <= z+9 {
			return int(r - z)
		}
	}
	return 0
}

// нули десятичных цифр Unicode (категория Nd): блоки по 10
var impZeros = func() []rune {
	var out []rune
	for r := rune(0x30); r < 0x20000; r++ {
		if py.IsDigit(r) && (r == 0x30 || !py.IsDigit(r-1)) {
			out = append(out, r)
		}
	}
	return out
}()

// impInt – int(e) Python: int64, а вне его – *big.Int.
func impInt(e string) any {
	s := impASCIIDigits(e)
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n
	}
	z, _ := new(big.Int).SetString(s, 10)
	return z
}

// impStruct – _struct: структура, которую код собрал в тексте (name = Новый Структура("К1, К2", З1, З2), затем
// Вставить и name.К = З) → {ключ в нижнем регистре: значение}; ok=false – собрана не здесь (None).
func impStruct(text, name string) (canon.Obj, bool) {
	v := pyre.Escape(name)
	ms := pyre.Cached(`(?<![\w.])`+v+`\s*=\s*([^;]+);`, pyre.I).FindIter(text)
	if len(ms) == 0 {
		return nil, false
	}
	last := ms[len(ms)-1]
	if pyre.Cached(`(?:Новый|New)\s+(?:Структура|Structure)\b`, pyre.I).Match(py.Strip(last.Group(1))) == nil {
		return nil, false
	}
	args, ok := impCallArgs(last.Group(1), "Структура")
	if !ok || len(args) == 0 {
		args, ok = impCallArgs(last.Group(1), "Structure")
		if !ok {
			args = nil
		}
	}
	var names []string
	if len(args) > 0 && strings.HasPrefix(args[0], `"`) {
		for _, k := range strings.Split(strings.Trim(args[0], `"`), ",") {
			names = append(names, py.Lower(py.Strip(k)))
		}
	}
	out := canon.Obj{}
	for i, k := range names {
		if k == "" {
			continue
		}
		var val any
		if i+1 < len(args) {
			val = impLiteral(args[i+1])
		}
		out = set(out, k, val)
	}
	rest := text[last.End(0):]
	for _, m := range pyre.Cached(`(?<![\w.])`+v+`\.(?:Вставить|Insert)\(\s*"(\w+)"\s*(?:,\s*([^;]*?))?\)\s*;`, pyre.I).
		FindIter(rest) {
		var val any
		if g, ok := m.GroupOK(2); ok && g != "" {
			val = impLiteral(g)
		}
		out = set(out, py.Lower(m.Group(1)), val)
	}
	for _, m := range pyre.Cached(`(?<![\w.])`+v+`\.(\w+)\s*=\s*([^;]+);`, pyre.I).FindIter(rest) {
		k := py.Lower(m.Group(1))
		if _, ok := out.Get(k); ok {
			out = set(out, k, impLiteral(m.Group(2)))
		}
	}
	return out, true
}

// impCallArgs – _call_args: аргументы первого вызова «name(...)» в тексте; ok=false – вызова нет (None).
func impCallArgs(text, name string) ([]string, bool) {
	m := pyre.Cached(`(?<!\w)`+pyre.Escape(name)+`\s*\(`, pyre.I).Search(text)
	if m == nil {
		return nil, false
	}
	var out []string
	var cur strings.Builder
	depth, i := 1, m.End(0)
	for i < len(text) {
		ch := text[i]
		if ch == '"' {
			j := strings.IndexByte(text[i+1:], '"')
			if j < 0 {
				j = len(text) - 1
			} else {
				j += i + 1
			}
			cur.WriteString(text[i : j+1])
			i = j + 1
			continue
		}
		switch ch {
		case '(':
			depth++
		case ')':
			depth--
		}
		if depth == 0 {
			break
		}
		if ch == ',' && depth == 1 {
			out = append(out, cur.String())
			cur.Reset()
		} else {
			cur.WriteByte(ch)
		}
		i++
	}
	out = append(out, cur.String())
	for k := range out {
		out[k] = py.Strip(out[k])
	}
	return out, true
}

// ---------- Index ----------

type impOnce[T any] struct {
	once sync.Once
	v    T
	err  error
}

// impHit – совпадение поиска (путь, строка, текст).
type impHit struct {
	File string
	Line int
	Text string
}

type impMeth struct {
	Name   string
	Export bool
}

// impIx – Index: исходники до правки (поиск – по коммиту графа) и после (тексты изменённых модулей); кеши
// потокобезопасны. cut – запросов поиска, выдача которых урезана (Index.cut Python – его длина).
type impIx struct {
	before, after *source.Repo
	edited        *py.Dict[string, []string]
	search        *Searcher

	mu       sync.Mutex
	texts    map[[2]string]*impOnce[string]
	parsed   map[[2]string]*impOnce[[]*impProc]
	metas    map[[2]string]*impOnce[*meta.Meta]
	objProcs map[[2]string]*impOnce[*py.Dict[string, impMeth]]
	subsOnce sync.Once
	subs     *py.Dict[[2]string, [][2]string] // _sub_handlers: (источник, событие) → [(модуль, процедура)]
	subsErr  error
	commons  ValCommons
	cut      atomic.Int64
	// formWords – (только Go, base.Ext) ImpactOpts.ExtFormWords
	formWords map[string]bool

	chains map[impChainKey][]string // chain: только последовательно

	// прогоны наперёд (impact_ahead.go): место записи, как только sites его нашёл; места наперёд по тем же файлам –
	// пока sites идёт по порядку (→ остановить); halt – у Index мест наперёд: больше не искать. nil – нет.
	onSite func(any)
	shadow func(order []string, affected []impT) (stop func())
	halt   *atomic.Bool
}

func newImpIx(before, after *source.Repo, edited *py.Dict[string, []string], search *Searcher) *impIx {
	if search == nil {
		search = Searches
	}
	return &impIx{before: before, after: after, edited: edited, search: search,
		texts: map[[2]string]*impOnce[string]{}, parsed: map[[2]string]*impOnce[[]*impProc]{},
		metas: map[[2]string]*impOnce[*meta.Meta]{}, objProcs: map[[2]string]*impOnce[*py.Dict[string, impMeth]]{},
		chains: map[impChainKey][]string{}}
}

func impOnceOf[T any](mu *sync.Mutex, m map[[2]string]*impOnce[T], k [2]string) *impOnce[T] {
	mu.Lock()
	e, ok := m[k]
	if !ok {
		e = &impOnce[T]{}
		m[k] = e
	}
	mu.Unlock()
	return e
}

// impRead – _read: текст модуля; нет его или он не читается (SourceError, UnicodeDecodeError) – "".
func impRead(repo *source.Repo, path string) string {
	base, rel := Split(repo, path)
	s, _, err := repo.Read(rel, base)
	if err != nil {
		var se *source.SourceError
		if errors.As(err, &se) || py.TypeOf(err) == "UnicodeDecodeError" || py.TypeOf(err) == "SourceError" {
			return ""
		}
		panic(impFail{err})
	}
	return s
}

func (ix *impIx) text(path, side string) string {
	e := impOnceOf(&ix.mu, ix.texts, [2]string{path, side})
	e.once.Do(func() {
		defer func() {
			if r := recover(); r != nil {
				e.err = impPanicErr(r)
			}
		}()
		r := ix.before
		if side == "after" {
			r = ix.after
		}
		e.v = impRead(r, path)
	})
	if e.err != nil {
		panic(impFail{e.err})
	}
	return e.v
}

// impPanicErr – ошибка из паники impFail, valFail, *py.Exc (под once: повторный вызов отдаёт её же); иная – текстом.
func impPanicErr(r any) error {
	switch x := r.(type) {
	case impFail:
		return x.err
	case valFail:
		return x.err
	case *py.Exc:
		return x
	}
	return fmt.Errorf("impact: паника: %v\n%s", r, debug.Stack())
}

func (ix *impIx) procs(path, side string) []*impProc {
	e := impOnceOf(&ix.mu, ix.parsed, [2]string{path, side})
	e.once.Do(func() { e.v = impProcs(ix.text(path, side)) })
	return e.v
}

// find – Index.find: места буквального поиска по всем глобам; выдача урезана – счётчик cut.
func (ix *impIx) find(query string, globs []string) []impHit {
	var out []impHit
	for _, g := range globs {
		ms, total := impMust2(ix.search.Search(ix.before, query, g))
		for _, m := range ms {
			out = append(out, impHit{gets(m, "file_path"), toInt(get(m, "line")), impTextOf(m)})
		}
		if total > len(ms) {
			ix.cut.Add(1)
		}
	}
	return out
}

func impTextOf(m canon.Obj) string {
	if t, ok := get(m, "text").(string); ok {
		return t
	}
	return ""
}

func impMust2[A, B any](a A, b B, err error) (A, B) {
	if err != nil {
		panic(impFail{err})
	}
	return a, b
}

// meta – метаданные объекта с расширениями | nil.
func (ix *impIx) meta(kind, name string) *meta.Meta {
	e := impOnceOf(&ix.mu, ix.metas, [2]string{kind, name})
	e.once.Do(func() {
		x, ok, err := ix.before.ObjectXML(kind, name)
		if err != nil || !ok || x == "" {
			e.err = err
			return
		}
		m, err := meta.LoadMeta(x)
		if err != nil {
			e.err = err
			return
		}
		ext, err := ix.before.ObjectXMLExt(kind, name)
		if err != nil {
			e.err = err
			return
		}
		e.v, e.err = meta.MergeMeta(m, ext)
	})
	if e.err != nil {
		panic(impFail{e.err})
	}
	return e.v
}

func (ix *impIx) objectPath(kind, name string) string {
	d, _ := source.TypeDirs.Get(kind)
	return ix.before.Root + "/" + d + "/" + name + "/Ext/ObjectModule.bsl"
}

// methods – процедуры модуля объекта (до и после правки): {имя в нижнем регистре: (Имя, экспорт)}.
func (ix *impIx) methods(kind, name string) *py.Dict[string, impMeth] {
	e := impOnceOf(&ix.mu, ix.objProcs, [2]string{kind, name})
	e.once.Do(func() {
		path := ix.objectPath(kind, name)
		got := py.NewDict[string, impMeth]()
		for _, side := range []string{"before", "after"} {
			for _, p := range ix.procs(path, side) {
				got.Set(py.Lower(p.Name), impMeth{p.Name, p.Export})
			}
		}
		e.v = got
	})
	return e.v
}

// ValIndex

func (ix *impIx) Text(path, side string) string { return ix.text(path, side) }
func (ix *impIx) Edited(path string) bool       { return ix.edited.Has(path) }
func (ix *impIx) Meta(kind, name string) (m *meta.Meta, err error) {
	defer impCatch(&err)
	return ix.meta(kind, name), nil
}
func (ix *impIx) Root() string { return ix.before.Root }
func (ix *impIx) ProperName(kind, name string) (string, error) {
	return ix.before.ProperName(kind, name)
}
func (ix *impIx) DefinedType(name string) (string, bool, error) {
	return ix.before.DefinedType(name)
}
func (ix *impIx) Catalog() (*source.Catalog, error) { return ix.before.Catalog() }
func (ix *impIx) Commons() *ValCommons              { return &ix.commons }

func (ix *impIx) properName(kind, name string) string {
	return impMust(ix.before.ProperName(kind, name))
}

func (ix *impIx) commonPath(name string) string { return impMust(ValCommonPath(ix, name)) }

func (ix *impIx) catalogGlobal() *py.Dict[string, string] {
	c := impMust(ValCatalog(ix))
	if c == nil || c.Global == nil {
		return py.NewDict[string, string]()
	}
	return c.Global
}

// impSubscriptions – event_subscriptions; SourceError – нет подписок.
func (ix *impIx) subscriptions() []source.EventSubscription {
	ss, err := ix.before.EventSubscriptions()
	if err != nil {
		var se *source.SourceError
		if errors.As(err, &se) {
			return nil
		}
		panic(impFail{err})
	}
	return ss
}

// ---------- вызывающие ----------

// impCaller – вызывающий: (модуль, процедура, строка).
type impCaller struct {
	File, Proc string
	Line       int
}

// callers – кто вызывает процедуру: общего модуля – «Модуль.Процедура(» и внутри модуля, менеджера – «Документы.Имя.
// Процедура(», модуля объекта, набора записей и формы – внутри модуля.
func (ix *impIx) callers(path, proc string) []impCaller {
	md := impModule(ix.before, path)
	var out []impCaller
	local := pyre.Cached(`(?<![\w.])`+pyre.Escape(proc)+`\s*\(`, pyre.I)
	lp := py.Lower(proc)
	for _, p := range ix.procs(path, "before") {
		if py.Lower(p.Name) == lp {
			continue
		}
		for k, ln := range p.Lines() {
			if local.Search(ln) != nil && !strings.HasPrefix(py.LStrip(ln), "//") {
				out = append(out, impCaller{path, p.Name, p.Line + k})
				break
			}
		}
	}
	q := ""
	switch {
	case md.mk == "common":
		q = md.name + "." + proc + "("
	case md.mk == "manager" && (ObjNames.Has(md.kind) || RegNames.Has(md.kind)):
		if v, ok := ObjNames.Get(md.kind); ok {
			q = v[0] + "." + md.name + "." + proc + "("
		} else {
			v, _ := RegNames.Get(md.kind)
			q = v[1] + "." + md.name + "." + proc + "("
		}
	default:
		return out
	}
	for _, h := range ix.find(q, BSL) {
		if p := impEnclosing(ix.procs(h.File, "before"), h.Line); p != nil {
			out = append(out, impCaller{h.File, p.Name, h.Line})
		}
	}
	return out
}

// ---------- затронутые объекты ----------

// impT – (вид, имя) объекта.
type impT = [2]string

// impTouched – touched: {"types": {(вид, имя): [почему]}, "watch", "up"}.
type impTouched struct {
	types *py.Dict[impT, []string]
	watch map[Proc]bool
}

var impDocXML = pyre.MustCompile(`/Documents/(\w+)\.xml$`, 0)

func impAppend(d *py.Dict[impT, []string], k impT, why string) {
	v, _ := d.Get(k)
	d.Set(k, append(v, why))
}

func (ix *impIx) touched() impTouched {
	types := py.NewDict[impT, []string]()
	watch := map[Proc]bool{}
	for path, ns := range ix.edited.All() {
		for _, n := range ns {
			watch[Proc{path, n}] = true
		}
	}
	subs := map[string][]source.EventSubscription{}
	for _, s := range ix.subscriptions() {
		k := py.Lower(s.Handler)
		subs[k] = append(subs[k], s)
	}
	type qItem struct {
		path, proc string
		depth      int
		origin     string
	}
	var queue []qItem
	sets := py.NewDict[impT, []string]()
	for path, ns := range ix.edited.All() {
		md := impModule(ix.before, path)
		for _, n := range ns {
			proper := n
		found:
			for _, side := range []string{"after", "before"} {
				for _, p := range ix.procs(path, side) {
					if py.Lower(p.Name) == n {
						proper = p.Name
						break found
					}
				}
			}
			switch {
			case md.mk == "object" && ObjNames.Has(md.kind):
				impAppend(types, impT{md.kind, md.name}, "модуль объекта: "+proper)
			case md.mk == "common" || md.mk == "manager":
				queue = append(queue, qItem{path, proper, 0, proper})
			case md.mk == "recordset" && RegNames.Has(md.kind):
				v, _ := sets.Get(impT{md.kind, md.name})
				sets.Set(impT{md.kind, md.name}, append(v, proper))
			}
		}
	}
	for t, ns := range sets.All() {
		rn, _ := RegNames.Get(t[0])
		reg := rn[0] + "." + t[1]
		why := "модуль набора " + reg + ": " + strings.Join(ns, ", ")
		for _, h := range ix.find(t[0]+"."+t[1]+"<", impRegistrars) {
			if m := impDocXML.Search(h.File); m != nil {
				impAppend(types, impT{"Document", m.Group(1)}, why+" – движения документа")
			}
		}
		for _, h := range ix.find(rn[1]+"."+t[1]+".СоздатьНаборЗаписей(", BSL) {
			cm := impModule(ix.before, h.File)
			p := impEnclosing(ix.procs(h.File, "before"), h.Line)
			if p == nil {
				continue
			}
			switch {
			case cm.mk == "object" && ObjNames.Has(cm.kind):
				impAppend(types, impT{cm.kind, cm.name}, ImpShort(h.File, h.Line)+" пишет набор ← "+why)
			case cm.mk == "common" || cm.mk == "manager":
				queue = append(queue, qItem{h.File, p.Name, 1, "набор " + reg})
			}
		}
	}
	seen := map[Proc]bool{}
	for len(queue) > 0 {
		it := queue[0]
		queue = queue[1:]
		md := impModule(ix.before, it.path)
		k := Proc{it.path, py.Lower(it.proc)}
		if seen[k] {
			continue
		}
		seen[k] = true
		tail := ""
		if it.origin != it.proc {
			tail = " ← " + it.origin
		}
		if md.mk == "common" {
			for _, s := range subs[py.Lower("commonmodule."+md.name+"."+it.proc)] {
				for _, t := range s.Types {
					k, n, _ := strings.Cut(t, ".")
					kind := strings.TrimSuffix(k, "Object")
					if ObjNames.Has(kind) && n != "" {
						impAppend(types, impT{kind, n}, "подписка "+s.Name+" → "+md.name+"."+it.proc+tail)
					}
				}
			}
		}
		if it.depth >= impDepth {
			continue
		}
		ups := ix.callers(it.path, it.proc)
		if len(ups) == 0 && md.mk == "manager" && ObjNames.Has(md.kind) {
			for _, p := range ix.procs(it.path, "before") {
				if p.Export && py.Lower(p.Name) == py.Lower(it.proc) {
					// экспортную процедуру менеджера библиотеки зовут через менеджер в переменной – по имени не
					// найти; исполняют её этапы самого объекта
					impAppend(types, impT{md.kind, md.name}, "модуль менеджера: "+it.proc+", вызывающих по имени нет"+tail)
					break
				}
			}
		}
		for _, u := range ups {
			cm := impModule(ix.before, u.File)
			switch {
			case cm.mk == "object" && ObjNames.Has(cm.kind):
				impAppend(types, impT{cm.kind, cm.name}, ImpShort(u.File, u.Line)+" вызывает "+md.name+"."+it.proc+tail)
			case cm.mk == "common" || cm.mk == "manager":
				queue = append(queue, qItem{u.File, u.Proc, it.depth + 1, it.origin})
			}
		}
	}
	return impTouched{types: types, watch: watch}
}
