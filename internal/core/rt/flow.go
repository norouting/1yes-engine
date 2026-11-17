// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/flow.py
package rt

import (
	"slices"
	"strings"
	"unsafe"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Поток данных журнала этапов (formcode.run(..., trace=True, flow=True), docs/journal.md оракула «Поток данных»): какие
// вызовы дали значение результата, который видно, – свойства элемента, реквизита, сообщения, исключения, Отказ.
//
// Вызов, закончившись, кладёт в журнал выражения вызывающего (DepLog) метку (CALL, номер вызова) – как чтение входа;
// дальше метки идут через переменные, параметры, поля коллекций, Возврат и параметры по ссылке. Строка табличной
// части – метка (ROW, имя табличной части); шаблон текста сообщения – метка TPL + номер шаблона среди меток вызовов;
// вход формы, пришедший через данные, – метка (IN, (вид, ключ)). Исполнение не меняется: журнал входов получает
// DepLog без меток.
//
// В Python поток ставит обёртки на экземпляр Engine и Trace (Flow._install). В Go диспетчер крючка – метод раздела
// (Engine.Name, ...: с Trace.Flow – метод Flow, иначе тело <имя>0), обёртки методов Trace – в trace.go (с Flow –
// метод Flow, иначе <имя>0). Множества Python (frozenset вызовов, табличных частей, входов) – отсортированные срезы
// без повторов: их не меняют, обновление – новый срез; порядок обхода set Python до результата не доходит
// (потребители собирают множество снова или сортируют).
//
// Содержимое коллекции (массив, соответствие, список значений) – тоже данные: его входы (cdat) – входы значений,
// которые в неё добавили (Добавить, Вставить, «Массив[Индекс] = ...»), и условий своей процедуры, под которыми её меняли
// или не меняли: «Если», в ветках которого код меняет коллекцию, – исполненная ветка или нет; «Для Каждого», тело
// которого её меняет, – входы обходимой коллекции, сколько бы раз тело ни исполнилось. Элемент коллекции – переменная
// цикла по ней, Найти, Получить, Количество, «Массив[Индекс]» – получает её входы. Присваивание реквизиту по имени – и
// входы имени.

// HOOKS – методы Engine, которые поток данных оборачивает (Flow._install): у Go – диспетчер в методе раздела (с
// потоком – метод Flow, иначе <имя>0).
var Hooks = []string{"name", "member", "index", "assign", "cond_seen", "copy_back", "coll_method", "call",
	"call_args", "iterate", "loop", "trace_ensured", "if_", "iterate_loop"}

// метки потока данных в журнале входов (Tok.Kind)
const (
	Call = "\x00call" // (CALL, номер вызова)
	Row  = "\x00row"  // (ROW, имя табличной части): значение – строка табличной части объекта
	In   = "\x00in"   // (IN, (вид, ключ)): вход формы, чьё значение пришло в выражение через данные
	Mod  = -2         // переменные модуля (формы, объекта): var[MOD]
)

const (
	flowTPL    int64 = 1 << 40 // метка шаблона текста – среди меток вызовов: TPL + номер шаблона (Flow.tpls)
	flowTplMax       = 1000    // длиннее – не текст сообщения (тексты запросов): шаблон не ведётся
)

// flowRowRet – ROW_RET: методы табличной части объекта, которые возвращают её строку или строки.
var flowRowRet = map[string]bool{"добавить": true, "add": true, "вставить": true, "insert": true, "найти": true,
	"find": true, "найтистроки": true, "findrows": true, "получить": true, "get": true}

// flowTextFuncs – TEXT_FUNCS.
var flowTextFuncs = map[string]bool{"стрзаменить": true, "strreplace": true, "стршаблон": true, "strtemplate": true}

// flowMutate – MUTATE: методы коллекции, которые меняют её содержимое.
var flowMutate = map[string]bool{"вставить": true, "insert": true, "добавить": true, "add": true,
	"заполнитьзначения": true, "fillvalues": true, "загрузить": true, "load": true, "загрузитьколонку": true,
	"loadcolumn": true, "установитьзначение": true, "setvalue": true, "удалить": true, "delete": true,
	"очистить": true, "clear": true, "свернуть": true, "groupby": true}

// flowLists – LISTS: коллекции, у которых ведутся входы содержимого (cdat).
var flowLists = map[string]bool{"array": true, "farray": true, "map": true, "fmap": true, "p:list:vl": true}

// flowReads – READS: методы, результат которых – из содержимого коллекции.
var flowReads = map[string]bool{"найти": true, "find": true, "получить": true, "get": true, "количество": true,
	"count": true, "найтипозначению": true, "findbyvalue": true, "выгрузитьзначения": true, "unloadvalues": true}

// flowPlain – _plain: выражение без вызовов: переменная, свойство, элемент по индексу без вызовов, константа.
func flowPlain(x bsl.Expr) bool {
	switch e := x.(type) {
	case *bsl.N, *bsl.C:
		return true
	case *bsl.M:
		return flowPlain(e.X)
	case *bsl.I:
		return flowPlain(e.X) && flowPlain(e.Index)
	}
	return false
}

// flowAddExpr – «x not in out: out.append(x)» (равенство кортежей разбора).
func flowAddExpr(out []bsl.Expr, x bsl.Expr) []bsl.Expr {
	for _, y := range out {
		if journalSame(x, y, false) {
			return out
		}
	}
	return append(out, x)
}

// flowMutated – _mutated: Коллекции, которые операторы меняют (вложенные блоки тоже, вызовы – нет): цели методов
// MUTATE («Массив.Добавить(...)», «Стр = Таблица.Добавить()») и «Цель[Индекс] = ...» – выражения без вызовов, в out по
// порядку.
func flowMutated(stmts bsl.Block, out []bsl.Expr) []bsl.Expr {
	for _, s := range stmts {
		switch x := s.(type) {
		case *bsl.Call, *bsl.Set:
			var e bsl.Expr
			if c, ok := x.(*bsl.Call); ok {
				e = c.X
			} else {
				e = x.(*bsl.Set).Value
			}
			if f, ok := e.(*bsl.F); ok {
				if m, ok := f.Fn.(*bsl.M); ok && flowMutate[m.Key] && flowPlain(m.X) {
					out = flowAddExpr(out, m.X)
				}
			}
			if st, ok := x.(*bsl.Set); ok {
				if i, ok := st.Target.(*bsl.I); ok && flowPlain(i.X) {
					out = flowAddExpr(out, i.X)
				}
			}
		case *bsl.If:
			for _, b := range x.Branches {
				out = flowMutated(b.Body, out)
			}
			out = flowMutated(x.Else, out)
		case *bsl.Each:
			out = flowMutated(x.Body, out)
		case *bsl.While:
			out = flowMutated(x.Body, out)
		case *bsl.For:
			out = flowMutated(x.Body, out)
		case *bsl.Try:
			out = flowMutated(x.Body, out)
			out = flowMutated(x.Except, out)
		}
	}
	return out
}

// flowBlockKey – id(блок) Python: начало и длина среза операторов.
type flowBlockKey struct {
	p *bsl.Stmt
	n int
}

var flowTplRe = pyre.MustCompile(`%%|%\((\d+)\)|%(\d)`, 0)

// ---------- множества ----------

func flowSetInts(xs []int64) []int64 {
	s := slices.Clone(xs)
	slices.Sort(s)
	return slices.Compact(s)
}

func flowSetStrs(xs []string) []string {
	s := slices.Clone(xs)
	slices.Sort(s)
	return slices.Compact(s)
}

func flowSetKeys(xs []Key2) []Key2 {
	s := slices.Clone(xs)
	slices.SortFunc(s, traceKeyCmp)
	return slices.Compact(s)
}

func flowUnionInts(a, b []int64) []int64 {
	if len(b) == 0 {
		return a
	}
	if len(a) == 0 {
		return b
	}
	return flowSetInts(append(slices.Clone(a), b...))
}

func flowUnionKeys(a, b []Key2) []Key2 {
	if len(b) == 0 {
		return a
	}
	if len(a) == 0 {
		return b
	}
	return flowSetKeys(append(slices.Clone(a), b...))
}

func flowHasKey(xs []Key2, k Key2) bool {
	_, ok := slices.BinarySearchFunc(xs, k, traceKeyCmp)
	return ok
}

// ---------- метки журнала выражения ----------

func flowIsCall(t Tok) bool { return !t.In && t.Kind == Call }

func flowIsRow(t Tok) bool { return !t.In && t.Kind == Row }

func flowIsDirect(t Tok) bool { return !t.In && t.Kind != Call && t.Kind != Row }

// flowSeg – dl[d:] Python (d за концом – пусто).
func flowSeg(dl []Dep, d int) []Dep {
	return dl[min(max(d, 0), len(dl)):]
}

// flowFlows – _flows: номера вызовов.
func flowFlows(seg []Dep) []int64 {
	var out []int64
	for _, x := range seg {
		if flowIsCall(x.T) {
			out = append(out, x.T.N)
		}
	}
	return flowSetInts(out)
}

// flowRows – _rows: табличные части.
func flowRows(seg []Dep) []string {
	var out []string
	for _, x := range seg {
		if flowIsRow(x.T) {
			out = append(out, x.T.Key)
		}
	}
	return flowSetStrs(out)
}

// flowStrip – _strip: без меток вызовов и строк.
func flowStrip(seg []Dep) []Dep {
	out := []Dep{}
	for _, x := range seg {
		if !flowIsCall(x.T) && !flowIsRow(x.T) {
			out = append(out, x)
		}
	}
	return out
}

// flowStripAll – _strip_all: без меток вызовов, строк и входов по потоку – то, что видит журнал входов.
func flowStripAll(seg []Dep) []Dep {
	out := []Dep{}
	for _, x := range seg {
		if flowIsDirect(x.T) {
			out = append(out, x)
		}
	}
	return out
}

// flowIns – _ins: входы значения: прочитанные в выражении и пришедшие в него по потоку.
func flowIns(seg []Dep) []Key2 {
	var out []Key2
	for _, x := range seg {
		if x.T.In || flowIsDirect(x.T) {
			out = append(out, Key2{x.T.Kind, x.T.Key})
		}
	}
	return flowSetKeys(out)
}

// flowFlowIns – _flow_ins: только входы по потоку (метки IN).
func flowFlowIns(seg []Dep) []Key2 {
	var out []Key2
	for _, x := range seg {
		if x.T.In {
			out = append(out, Key2{x.T.Kind, x.T.Key})
		}
	}
	return flowSetKeys(out)
}

// flowDirect – _direct: только прочитанные в самом выражении входы (без меток).
func flowDirect(seg []Dep) []Key2 {
	var out []Key2
	for _, x := range seg {
		if flowIsDirect(x.T) {
			out = append(out, Key2{x.T.Kind, x.T.Key})
		}
	}
	return flowSetKeys(out)
}

// flowMarked – _marked: входы по потоку – меткой IN.
func flowMarked(ins []Key2) []Tok {
	out := make([]Tok, len(ins))
	for i, k := range ins {
		out[i] = Tok{Kind: k[0], Key: k[1], In: true}
	}
	return out
}

// flowCalls – _calls: метки вызовов без меток шаблонов текста – для "from", возвратов и Отказ журнала.
func flowCalls(fl []int64) []any {
	out := []any{}
	for _, x := range fl {
		if x < flowTPL {
			out = append(out, x)
		}
	}
	return out
}

// flowSame – a is b у списков Python: тот же массив и длина. Пустой список, тождество которого важно (Iterate), –
// свой массив (cap 1), чтобы не совпасть с другим пустым.
func flowSame(a, b []base.Value) bool {
	return len(a) == len(b) && unsafe.SliceData(a) == unsafe.SliceData(b) && (len(a) > 0 || cap(a) > 0)
}

// ExprText – expr_text: текст выражения для места подстановки шаблона: имя, свойство, индекс, литерал, вызов,
// операция; параметр процедуры – текстом аргумента в месте вызова (names; nil – None).
func ExprText(x bsl.Expr, names map[string]string) string {
	if x == nil {
		return ""
	}
	var t string
	switch e := x.(type) {
	case *bsl.N:
		if t = names[e.Key]; t == "" {
			t = e.Name
		}
	case *bsl.M:
		t = ExprText(e.X, names) + "." + e.Name
	case *bsl.I:
		t = ExprText(e.X, names) + "[" + ExprText(e.Index, names) + "]"
	case *bsl.C:
		switch v := e.V.(type) {
		case string:
			t = `"` + v + `"`
		case nil:
			t = "Неопределено"
		case bool:
			t = "Ложь"
			if v {
				t = "Истина"
			}
		default:
			t = py.Str(v)
		}
	case *bsl.F:
		args := make([]string, len(e.Args))
		for i, a := range e.Args {
			args[i] = ExprText(a, names)
		}
		t = ExprText(e.Fn, names) + "(" + strings.Join(args, ", ") + ")"
	case *bsl.Op:
		t = ExprText(e.A, names) + " " + e.Sign + " " + ExprText(e.B, names)
	default:
		t = traceEllipsis
	}
	if py.Len(t) <= 120 {
		return t
	}
	return py.Slice(t, 0, 119) + traceEllipsis
}

// ---------- Flow ----------

// Flow – поток данных журнала этапов (formcode.run(..., trace=True, flow=True)).
type Flow struct {
	eng *Engine
	tr  *Trace

	vars     map[int]map[string][]int64  // вызов | MOD → {имя: вызовы}; переменные вызова стираются на выходе из него
	coll     map[int64][]int64           // uid коллекции → вызовы
	entry    map[int]int                 // вызов → длина DepLog на входе в него
	ret      map[int][]int64             // вызов → вызовы, чьи результаты вошли в его результат
	sinks    []flowSink                  // Отказ = ...: от каких вызовов зависело
	rhs      []int64                     // вызовы правой части присваивания, которое исполняется
	condFrom []int64                     // вызовы условия, которое вычисляется
	last     int                         // последний закончившийся вызов (copy_back – параметры по ссылке)
	rowvar   map[int]map[string][]string // вызов | MOD → {имя: табличные части}: переменная – строка табличной части
	args     *flowArgs                   // значения аргументов и метки строк по аргументу вызова, который начнётся
	iter     *flowIter                   // обход в Для Каждого, который сейчас начнётся
	rowAt    *[2]int                     // (начало, конец) меток строки последнего прочитанного значения
	byref    map[*bsl.Proc]*flowByref    // процедура → параметры по ссылке, которые она присваивает (nil – таких нет)
	pset     map[int]*flowByref          // вызов → (такие параметры, имена всех параметров)
	wrote    map[int]map[string]bool     // вызов на стеке → какие из них присвоил
	wrotePos map[int]map[int]bool        // закончившийся вызов → номера этих параметров (для copy_back)
	tpls     []flowTpl                   // шаблоны текста
	ptext    map[int]map[string]string   // вызов → {параметр: текст аргумента в месте вызова}
	argAst   *flowArgAst                 // значения и выражения аргументов вызова, который начнётся
	msgText  map[int64][]int64           // uid объекта СообщениеПользователю → метки его Текст
	msgUID   *int64                      // объект, чей метод сейчас исполняется (Сообщить); nil – None
	// поток входов: какие входы формы пришли в значение
	vin        map[int]map[string][]Key2   // вызов | MOD → {имя переменной: входы}
	cin        map[int64]map[string][]Key2 // uid коллекции → {поле: входы} – поля структуры
	argIn      *flowArgIns                 // значения аргументов и входы по аргументу вызова, который начнётся
	outIn      map[int]map[int][]Key2      // вызов → {номер параметра по ссылке: входы}, которые он ему присвоил
	rhsIn      []Key2                      // входы по потоку правой части присваивания, которое исполняется
	rhsDir     []Key2                      // прочитанные в ней самой
	condIn     []Key2                      // входы по потоку условия, которое вычисляется
	lastCondIn []Key2                      // ... последнего вычисленного (свойство «уже» – trace_ensured)
	// содержимое коллекций
	cdat     map[int64][]Key2   // uid коллекции (LISTS) → входы её содержимого
	ifd      []*flowIfd         // «Если», которые исполняются; nil – ветки коллекций не меняют
	muts     map[any][]bsl.Expr // «Если» (*bsl.If) или тело цикла (flowBlockKey) → коллекции, которые он меняет
	tgtAt    OptInt             // начало журнала выражения цели «Цель[Имя] = ...» (входы имени – событию реквизита)
	iterData *flowIterData      // обход коллекции в Для Каждого, который сейчас начнётся: элементы и входы содержимого
	ctlAt    *flowCtl           // кеш ctl()
	cd0      map[int]int        // вызов → длина CondDep на входе в него (условия своей процедуры – ctl)
}

// flowIfd – [глубина стека, входы условий] «Если», ветки которого меняют коллекции.
type flowIfd struct {
	depth int
	got   []Key2
}

type flowIterData struct {
	items []base.Value
	data  []Key2
}

// flowCtl – ([элементы CondDep], входы) – кеш ctl().
type flowCtl struct {
	cd  []*Set[Tok]
	out []Key2
}

type flowSink struct {
	call  int
	calls []int64
}

type flowArgs struct {
	vals []base.Value
	rows [][]string
}

type flowArgIns struct {
	vals []base.Value
	ins  [][]Key2
}

type flowArgAst struct {
	vals []base.Value
	a    []bsl.Expr
}

type flowIter struct {
	items []base.Value
	tabs  []string
}

type flowByref struct {
	mine  map[string]bool
	names []string
}

// flowTpl – шаблон текста: {"text", "args": {место подстановки: текст аргумента}}.
type flowTpl struct {
	text string
	args *Dict
}

// NewFlow – Flow(eng, tr): обёртки крючков – методы Flow, их зовут диспетчеры Engine.
func NewFlow(eng *Engine, tr *Trace) *Flow {
	return &Flow{eng: eng, tr: tr, vars: map[int]map[string][]int64{}, coll: map[int64][]int64{},
		entry: map[int]int{}, ret: map[int][]int64{}, last: -1, rowvar: map[int]map[string][]string{},
		byref: map[*bsl.Proc]*flowByref{}, pset: map[int]*flowByref{}, wrote: map[int]map[string]bool{},
		wrotePos: map[int]map[int]bool{}, ptext: map[int]map[string]string{}, msgText: map[int64][]int64{},
		vin: map[int]map[string][]Key2{}, cin: map[int64]map[string][]Key2{}, outIn: map[int]map[int][]Key2{},
		cdat: map[int64][]Key2{}, muts: map[any][]bsl.Expr{}, cd0: map[int]int{}}
}

// FlowSaved – снимок Flow.save для Flow.restore: переменные модуля (var, vin, rowvar с ключом MOD) и поля коллекций
// (coll, cin, cdat).
type FlowSaved struct {
	vars   map[string][]int64 // nil – ключа MOD не было
	vin    map[string][]Key2
	rowvar map[string][]string
	coll   map[int64][]int64
	cin    map[int64]map[string][]Key2
	cdat   map[int64][]Key2
}

func flowCopy[K comparable, V any](m map[K]V) map[K]V {
	if m == nil {
		return nil
	}
	out := make(map[K]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// Save – save: Состояние, которое переживает вызовы: переменные модуля (var, vin, rowvar с ключом MOD) и поля
// коллекций (coll, cin, cdat) – снимок для restore (реакции полей: каждое поле – от состояния после записи).
func (f *Flow) Save() *FlowSaved {
	s := &FlowSaved{vars: flowCopy(f.vars[Mod]), vin: flowCopy(f.vin[Mod]), rowvar: flowCopy(f.rowvar[Mod]),
		coll: flowCopy(f.coll), cin: map[int64]map[string][]Key2{}, cdat: flowCopy(f.cdat)}
	if s.vars == nil {
		if _, ok := f.vars[Mod]; ok {
			s.vars = map[string][]int64{}
		}
	}
	if s.vin == nil {
		if _, ok := f.vin[Mod]; ok {
			s.vin = map[string][]Key2{}
		}
	}
	if s.rowvar == nil {
		if _, ok := f.rowvar[Mod]; ok {
			s.rowvar = map[string][]string{}
		}
	}
	for k, v := range f.cin {
		s.cin[k] = flowCopy(v)
	}
	return s
}

// Restore – restore.
func (f *Flow) Restore(saved *FlowSaved) {
	delete(f.vars, Mod)
	if saved.vars != nil {
		f.vars[Mod] = flowCopy(saved.vars)
	}
	delete(f.vin, Mod)
	if saved.vin != nil {
		f.vin[Mod] = flowCopy(saved.vin)
	}
	delete(f.rowvar, Mod)
	if saved.rowvar != nil {
		f.rowvar[Mod] = flowCopy(saved.rowvar)
	}
	f.coll = flowCopy(saved.coll)
	f.cin = map[int64]map[string][]Key2{}
	for k, v := range saved.cin {
		f.cin[k] = flowCopy(v)
	}
	f.cdat = flowCopy(saved.cdat)
}

// Forget – forget: Пользователь ввёл реквизит key (InputSet): то, из чего его раньше собрал код (переменная модуля с
// этим именем – метки вызовов, входы, строки), – уже не его значение.
func (f *Flow) Forget(key string) {
	delete(f.vars[Mod], key)
	delete(f.vin[Mod], key)
	delete(f.rowvar[Mod], key)
}

// ctl – ctl: Входы условий своей процедуры, под которыми исполняется код сейчас (CondDep с входа в вызов):
// прочитанные и по потоку; условия вызывающего решают сам вызов – у его результатов они и так есть. Кеш – по составу
// этих условий (элементы стека после push не меняются).
func (f *Flow) ctl() []Key2 {
	cd := f.eng.CondDep
	n0 := f.cd0[f.cur()]
	if n0 >= len(cd) {
		return nil
	}
	cd = cd[n0:]
	if g := f.ctlAt; g != nil && len(g.cd) == len(cd) {
		same := true
		for i := range cd {
			if g.cd[i] != cd[i] {
				same = false
				break
			}
		}
		if same {
			return g.out
		}
	}
	var out []Key2
	for _, s := range cd {
		for _, t := range s.Items() {
			out = append(out, Key2{t.Kind, t.Key})
		}
	}
	out = flowSetKeys(out)
	f.ctlAt = &flowCtl{slices.Clone(cd), out}
	return out
}

// flowSubset – a <= b (b – отсортированное множество).
func flowSubset(a, b []Key2) bool {
	for _, k := range a {
		if !flowHasKey(b, k) {
			return false
		}
	}
	return true
}

// putData – put_data: Входы ins и more (входы условий – ctl) – содержимому коллекции c (вид из LISTS).
func (f *Flow) putData(c *base.Coll, ins, more []Key2) {
	if len(ins) == 0 && len(more) == 0 || c == nil || !flowLists[c.Kind] {
		return
	}
	cur, ok := f.cdat[c.UID]
	if !ok || !(flowSubset(ins, cur) && flowSubset(more, cur)) {
		f.cdat[c.UID] = flowUnionKeys(flowUnionKeys(ins, more), cur)
	}
}

// pushData – push_data: Прочитан элемент коллекции c: входы её содержимого – в журнал выражения (метки IN).
func (f *Flow) pushData(c *base.Coll) {
	for _, t := range f.cdat[c.UID] {
		f.eng.DepLog = append(f.eng.DepLog, Dep{T: Tok{Kind: t[0], Key: t[1], In: true}})
	}
}

// mutated – mutated: Коллекции (LISTS), которые меняет оператор «Если» (ветки) или тело цикла key (кеш по нему), –
// значения целей сейчас.
func (f *Flow) mutated(key any, st *base.State) []*base.Coll {
	k := key
	if b, ok := key.(bsl.Block); ok {
		k = flowBlockKey{unsafe.SliceData(b), len(b)}
	}
	got, ok := f.muts[k]
	if !ok {
		if s, isIf := key.(*bsl.If); isIf {
			for _, b := range s.Branches {
				got = flowMutated(b.Body, got)
			}
			got = flowMutated(s.Else, got)
		} else {
			got = flowMutated(key.(bsl.Block), got)
		}
		f.muts[k] = got
	}
	var res []*base.Coll
	for _, t := range got {
		v, ok := f.eng.mvQuiet(t, st) // цель не вычислить: не знаем, чья коллекция
		if !ok {
			continue
		}
		if c, isC := v.(*base.Coll); isC && flowLists[c.Kind] {
			res = append(res, c)
		}
	}
	return res
}

func (f *Flow) cur() int { return f.tr.top() }

// stmtFlows – stmt_flows: метки, прочитанные в операторе, который исполняется (аргументы Сообщить и т. п.).
func (f *Flow) stmtFlows() []int64 {
	e, ok := f.entry[f.cur()]
	if !ok {
		return nil
	}
	return flowFlows(flowSeg(f.eng.DepLog, e))
}

// stmtIns – stmt_ins: входы оператора, который исполняется: прочитанные в нём и пришедшие по потоку.
func (f *Flow) stmtIns() ([]Key2, []Key2) {
	e, ok := f.entry[f.cur()]
	if !ok {
		return nil, nil
	}
	seg := flowSeg(f.eng.DepLog, e)
	return flowDirect(seg), flowFlowIns(seg)
}

// flowTopFrame – st.frames[-1].
func flowTopFrame(st *base.State) *base.Vars {
	if st.NFrames() == 0 {
		py.Throw("IndexError", "list index out of range")
	}
	return st.Frame()
}

func (f *Flow) slot(key string, st *base.State) int {
	if flowTopFrame(st).Has(key) {
		return f.cur()
	}
	return Mod
}

func (f *Flow) get(row int, key string) []int64 {
	return f.vars[row][key]
}

func (f *Flow) put(row int, key string, fs []int64) {
	d := f.vars[row]
	if d == nil {
		d = map[string][]int64{}
		f.vars[row] = d
	}
	d[key] = fs
}

func (f *Flow) extendCalls(cs []int64) {
	for _, c := range cs {
		f.eng.DepLog = append(f.eng.DepLog, Dep{T: Tok{Kind: Call, N: c}})
	}
}

func (f *Flow) extendIns(ins []Key2) {
	for _, k := range ins {
		f.eng.DepLog = append(f.eng.DepLog, Dep{T: Tok{Kind: k[0], Key: k[1], In: true}})
	}
}

// pushRows – push_rows: значение – строка табличных частей tabs: метки – в журнал выражения; где они – чтобы поле
// их сняло.
func (f *Flow) pushRows(tabs []string) {
	e := f.eng
	p0 := len(e.DepLog)
	for _, t := range flowSetStrs(tabs) {
		e.DepLog = append(e.DepLog, Dep{T: Tok{Kind: Row, Key: t}})
	}
	f.rowAt = &[2]int{p0, len(e.DepLog)}
}

// dropRows – drop_rows: прочитано поле значения: метки строки, которые положило само значение (и ничего после них), –
// снять. Только их: журнал выражения ниже держит входы других операндов, а ядро потом удаляет их диапазоны по
// позициям («А И Б»).
func (f *Flow) dropRows() {
	at := f.rowAt
	f.rowAt = nil
	if e := f.eng; at != nil && at[1] == len(e.DepLog) {
		e.DepLog = e.DepLog[:at[0]]
	}
}

// putRows – put_rows: переменная – строка табличных частей tabs (пусто – уже не строка).
func (f *Flow) putRows(row int, key string, tabs []string) {
	if len(tabs) > 0 {
		d := f.rowvar[row]
		if d == nil {
			d = map[string][]string{}
			f.rowvar[row] = d
		}
		d[key] = tabs
	} else if d := f.rowvar[row]; d != nil {
		delete(d, key)
	}
}

// byrefOf – byref_of: параметры процедуры по ссылке, которые она где-то присваивает, и имена всех параметров; nil –
// нет таких.
func (f *Flow) byrefOf(proc *bsl.Proc) *flowByref {
	got, ok := f.byref[proc]
	if !ok {
		var params []bsl.Param
		assigned := map[string]bool{}
		if ast, err := proc.AST(); err == nil { // разбор не удался – у run_proc
			if ls, err := proc.Locals(); err == nil {
				params = ast.Params
				for _, k := range ls {
					assigned[k] = true
				}
			}
		}
		names := make([]string, len(params))
		mine := map[string]bool{}
		for i, p := range params {
			names[i] = p.Key
			if !p.ByVal && assigned[p.Key] {
				mine[p.Key] = true
			}
		}
		if len(mine) > 0 {
			got = &flowByref{mine, names}
		}
		f.byref[proc] = got
	}
	return got
}

// flowItemName – it["name"] if it else (st.items.get(key) or {}).get("\x00name") or key.
func flowItemName(e *Engine, st *base.State, key string) string {
	if it, ok := e.Form.Items.Get(key); ok && it != nil {
		return it.Name
	}
	if v, ok := st.Items.Get(key); ok {
		if d, ok := v.(*Dict); ok {
			if n, ok := dictGet(d, "\x00name").(string); ok && n != "" {
				return n
			}
		}
	}
	return key
}

// byrefProps – byref_props: Параметр по ссылке, который процедура присвоила, а аргумент – свойство элемента формы
// (Элементы.Поле.Видимость): событие prop с via «параметр» – значение, которое код поставил; oi – входы, из которых
// процедура собрала значение параметра (номер аргумента → входы), – from_in. Исполнение не меняется: известное
// значение исполнитель уже вернул в свойство (Engine.CopyBack) – событие присваивания с since и есть событие
// параметра, оно получает via и входы, второго нет; в примере мастера исполнитель возвращает любое значение сам.
func (f *Flow) byrefProps(a []bsl.Expr, out []base.Value, st *base.State, oi map[int][]Key2, since int) {
	e, tr := f.eng, f.tr
	pos := f.wrotePos[f.last]
	delete(f.wrotePos, f.last)
	if len(pos) == 0 {
		return
	}
	for j, x := range a {
		m, ok := x.(*bsl.M)
		if !pos[j] || x == nil || !ok || j >= len(out) || out[j] == base.Missing {
			continue
		}
		p, _ := base.FormProps.Get(m.Key)
		var b base.Value
		if p != "" {
			b = e.Quiet(m.X, st)
		}
		it, ok := b.(*base.Item)
		if !(ok && it.Key != "") || e.Track {
			continue
		}
		n := len(tr.Events)
		tr.Prop(flowItemName(e, st, it.Key), p, out[j], int(tr.c.at(f.last).line), NewSet(flowMarked(oi[j])...), OptStr{})
		if len(tr.Events) > n {
			nw := tr.Events[len(tr.Events)-1].Data
			nw.Set("via", "параметр")
			var same []int
			for i := min(since, n); i < n; i++ {
				ev := tr.Events[i]
				if ev.Kind == "prop" && dictGet(ev.Data, "el") == dictGet(nw, "el") &&
					dictGet(ev.Data, "p") == dictGet(nw, "p") {
					same = append(same, i)
				}
			}
			if len(same) > 0 {
				lastEv := tr.Events[len(tr.Events)-1]
				tr.Events = tr.Events[:len(tr.Events)-1]
				tr.Events[same[len(same)-1]].Data = lastEv.Data
			}
		}
	}
}

// template – template: СтрЗаменить / СтрШаблон дали неизвестную строку, а шаблон известен – строкой или меткой шаблона
// у первого аргумента: новый шаблон (известная часть; место подстановки неизвестного значения остаётся, у места –
// текст аргумента), его метка – в журнал выражения. vals – значения аргументов (пропущенный – nil).
func (f *Flow) template(key string, vals []base.Value, a []bsl.Expr, spans []int) {
	e := f.eng
	var tb string
	args := NewDict()
	if s, ok := traceAt(vals, 0).(string); ok && len(vals) > 0 {
		tb = s
	} else {
		if len(spans) == 0 {
			return
		}
		end := len(e.DepLog)
		if len(spans) > 1 {
			end = spans[1]
		}
		lo, hi := min(max(spans[0], 0), len(e.DepLog)), min(max(end, 0), len(e.DepLog))
		var rec *flowTpl
		if lo < hi {
			rec = f.templateOf(flowFlows(e.DepLog[lo:hi]))
		}
		if rec == nil {
			return
		}
		tb, args = rec.text, rec.args.Copy()
	}
	if py.Len(tb) > flowTplMax {
		return
	}
	names := f.ptext[f.cur()]
	var text string
	if key == "стрзаменить" || key == "strreplace" {
		what, ok := traceAt(vals, 1).(string)
		if !ok || what == "" || !strings.Contains(tb, what) {
			return
		}
		var w base.Value = base.U
		if len(vals) > 2 {
			if s, ok := base.ImplicitStr(vals[2]); ok {
				w = s
			}
		}
		if s, ok := w.(string); ok {
			text = strings.ReplaceAll(tb, what, s)
		} else {
			text = tb
			var x bsl.Expr
			if len(a) > 2 {
				x = a[2]
			}
			args.Set(what, ExprText(x, names))
		}
	} else {
		params := vals[min(1, len(vals)):]
		text, _ = flowTplRe.SubFunc(tb, func(m *pyre.Match) string {
			if m.Group(0) == "%%" {
				return m.Group(0)
			}
			d, ok := m.GroupOK(1)
			if !ok || d == "" {
				d = m.Group(2)
			}
			n, err := py.ParseInt(d)
			if err != nil {
				panic(err) // \d+ – всегда число
			}
			var x base.Value = ""
			if n.IsInt64() && n.Int64() <= int64(len(params)) {
				k := int(n.Int64()) - 1
				if k < 0 { // %0 – params[-1] Python
					k += len(params)
					if k < 0 {
						py.Throw("IndexError", "list index out of range")
					}
				}
				x = e.ToStr(params[k], nil)
			}
			if s, ok := x.(string); ok {
				return s
			}
			var ax bsl.Expr
			if n.IsInt64() && n.Int64() < int64(len(a)) {
				ax = a[n.Int64()]
			}
			args.Set("%"+n.String(), ExprText(ax, names))
			return m.Group(0)
		}, 0)
	}
	f.tpls = append(f.tpls, flowTpl{text, args})
	e.DepLog = append(e.DepLog, Dep{T: Tok{Kind: Call, N: flowTPL + int64(len(f.tpls)-1)}})
}

// templateOf – template_of: шаблон текста по меткам результата: ближайший по потоку (метки, затем возвраты вызовов),
// из равных – последний; nil – шаблона нет.
func (f *Flow) templateOf(fl []int64) *flowTpl {
	seen := map[int64]bool{}
	level := fl
	for len(level) > 0 {
		best := int64(-1)
		for _, x := range level {
			if x >= flowTPL && x-flowTPL > best {
				best = x - flowTPL
			}
		}
		if best >= 0 {
			return &f.tpls[best]
		}
		for _, x := range level {
			seen[x] = true
		}
		var next []int64
		for _, x := range level {
			for _, y := range f.ret[int(x)] {
				if !seen[y] {
					next = append(next, y)
				}
			}
		}
		level = flowSetInts(next)
	}
	return nil
}

// ---------- обёртки крючков Engine ----------

// frame – кадр обёртки Python (Flow._install): с потоком данных крючок – на кадр Python глубже (docs/interpreter.md,
// раздел 7); предел проверяют функции цикла исполнения.
func (f *Flow) frame() func() {
	f.eng.pyDepth++
	return func() { f.eng.pyDepth-- }
}

// Name – обёртка name потока данных (Flow._install): метки потока и тело раздела (Engine.name0).
func (f *Flow) Name(key string, st *base.State) base.Value {
	defer f.frame()()
	v := f.eng.name0(key, st)
	row := Mod
	if flowTopFrame(st).Has(key) {
		row = f.cur()
	}
	if p := f.vars[row][key]; len(p) > 0 {
		f.extendCalls(p)
	}
	if ins := f.vin[row][key]; len(ins) > 0 {
		f.extendIns(ins)
	}
	f.rowAt = nil
	if len(f.rowvar) > 0 {
		if tabs, ok := f.rowvar[row][key]; ok {
			f.pushRows(tabs)
		}
	}
	return v
}

// Member – обёртка member потока данных (Flow._install): метки потока и тело раздела (Engine.member0).
func (f *Flow) Member(v base.Value, key, text string, st *base.State) base.Value {
	defer f.frame()()
	if f.rowAt != nil {
		f.dropRows()
	}
	if c, ok := v.(*base.Coll); ok {
		if p := f.coll[c.UID]; len(p) > 0 {
			f.extendCalls(p)
		}
		if ins := f.cin[c.UID][key]; len(ins) > 0 {
			f.extendIns(ins) // поле структуры
		}
	}
	return f.eng.member0(v, key, text, st)
}

// Index – обёртка index потока данных (Flow._install): метки потока и тело раздела (Engine.index0).
func (f *Flow) Index(v, idx base.Value, st *base.State) base.Value {
	defer f.frame()()
	if _, ok := idx.(string); ok && f.rowAt != nil {
		f.dropRows() // Строка["Поле"] – поле; Массив[0] – элемент (строка из строк)
	}
	if c, ok := v.(*base.Coll); ok {
		if p := f.coll[c.UID]; len(p) > 0 {
			f.extendCalls(p)
		}
		if _, ok := f.cdat[c.UID]; ok {
			f.pushData(c) // элемент коллекции – из её содержимого
		}
	}
	r := f.eng.index0(v, idx, st)
	if sp, ok := v.(*base.Sp); ok && (sp.Kind == "table" || sp.Kind == "tablex") {
		f.pushRows([]string{sp.Name}) // ТабличнаяЧасть[Индекс] – её строка
	}
	return r
}

// Assign – обёртка assign потока данных (Flow._install): метки потока и тело раздела (Engine.assign0).
func (f *Flow) Assign(target bsl.Expr, v base.Value, st *base.State, line int) {
	defer f.frame()()
	e, tr := f.eng, f.tr
	if n, ok := target.(*bsl.N); ok && len(f.pset) > 0 {
		if ps := f.pset[f.cur()]; ps != nil && ps.mine[n.Key] {
			w := f.wrote[f.cur()]
			if w == nil {
				w = map[string]bool{}
				f.wrote[f.cur()] = w
			}
			w[n.Key] = true
		}
	}
	rhs := e.RhsDep
	var fl []int64
	var tabs []string
	var dirs, fin []Key2
	if len(rhs) > 0 {
		fl, tabs, dirs, fin = flowFlows(rhs), flowRows(rhs), flowDirect(rhs), flowFlowIns(rhs)
	}
	ins := flowUnionKeys(dirs, fin)
	if len(fl) > 0 || len(tabs) > 0 || len(fin) > 0 {
		e.RhsDep = flowStripAll(rhs)
	}
	d := len(e.DepLog)
	func() {
		saved, savedIn, savedDir := f.rhs, f.rhsIn, f.rhsDir
		f.rhs, f.rhsIn, f.rhsDir = fl, fin, dirs
		// «Цель[Имя] = ...»: входы имени – событию реквизита (tassign)
		savedAt := f.tgtAt
		f.tgtAt = OptInt{}
		if i, ok := target.(*bsl.I); ok {
			if _, c := i.Index.(*bsl.C); !c {
				f.tgtAt = SomeInt(d)
			}
		}
		defer func() { f.rhs, f.rhsIn, f.rhsDir, f.tgtAt = saved, savedIn, savedDir, savedAt }()
		e.assign0(target, v, st, line)
	}()
	if n, ok := target.(*bsl.N); ok {
		if len(fl) > 0 && (n.Key == "отказ" || n.Key == "cancel") {
			f.sinks = append(f.sinks, flowSink{f.cur(), fl})
		}
		row := f.slot(n.Key, st)
		if len(fl) > 0 {
			f.put(row, n.Key, fl)
		} else if len(f.get(row, n.Key)) > 0 {
			delete(f.vars[row], n.Key)
		}
		if len(ins) > 0 {
			m := f.vin[row]
			if m == nil {
				m = map[string][]Key2{}
				f.vin[row] = m
			}
			m[n.Key] = ins
		} else if m := f.vin[row]; m != nil {
			delete(m, n.Key)
		}
		if len(tabs) > 0 || len(f.rowvar) > 0 {
			f.putRows(row, n.Key, tabs)
		}
		return
	}
	// поле строки табличной части: база присваивания – строка (метка строки осталась в журнале выражения: поле её
	// не сняло); присваивания платформы и уточнения по условию (строка 0) – нет
	var field OptStr
	var x bsl.Expr
	switch t := target.(type) {
	case *bsl.M:
		field, x = SomeStr(t.Name), t.X
	case *bsl.I:
		if c, ok := t.Index.(*bsl.C); ok {
			if s, ok := c.V.(string); ok {
				field = SomeStr(s)
			}
		}
		x = t.X
	default:
		return
	}
	if line != 0 && field.V != "" {
		for _, tab := range flowRows(flowSeg(e.DepLog, d)) {
			n := len(tr.Events)
			tr.Row(tab, field.V, v, "=", line)
			f.mark(n, fl)
			f.markIn(n, dirs, fin)
		}
	}
	if c, ok := e.Target(x, st).(*base.Coll); ok {
		s := flowUnionInts(f.coll[c.UID], fl)
		f.coll[c.UID] = flowUnionInts(s, []int64{int64(f.cur())})
		if _, isI := target.(*bsl.I); isI && flowLists[c.Kind] {
			f.putData(c, ins, f.ctl()) // «Массив[Индекс] = ...»
		}
		if m, ok := target.(*bsl.M); ok && (m.Key == "текст" || m.Key == "text") {
			f.msgText[c.UID] = fl // СообщениеПользователю.Текст
		}
		if field.Ok {
			k := py.Lower(field.V)
			if len(ins) > 0 {
				m := f.cin[c.UID]
				if m == nil {
					m = map[string][]Key2{}
					f.cin[c.UID] = m
				}
				m[k] = ins
			} else if m := f.cin[c.UID]; m != nil {
				delete(m, k)
			}
		}
	}
}

// CallArgs – обёртка call_args потока данных (Flow._install): метки потока и тело раздела (Engine.callArgs0).
// То же, что Engine.call_args, и метки строк и входы по каждому аргументу – параметрам вызова (enter).
func (f *Flow) CallArgs(a []bsl.Expr, st *base.State) []base.Value {
	defer f.frame()()
	e := f.eng
	out := make([]base.Value, 0, len(a))
	rows := make([][]string, 0, len(a))
	ins := make([][]Key2, 0, len(a))
	anyRows, anyIns := false, false
	for _, x := range a {
		d := len(e.DepLog)
		if x != nil {
			out = append(out, e.Eval(x, st))
		} else {
			out = append(out, base.Missing)
		}
		var seg []Dep
		if len(e.DepLog) > d {
			seg = e.DepLog[d:]
		}
		r, in := flowRows(seg), flowIns(seg)
		rows, ins = append(rows, r), append(ins, in)
		anyRows, anyIns = anyRows || len(r) > 0, anyIns || len(in) > 0
	}
	f.args, f.argIn = nil, nil
	if anyRows {
		f.args = &flowArgs{out, rows}
	}
	if anyIns {
		f.argIn = &flowArgIns{out, ins}
	}
	f.argAst = &flowArgAst{out, a}
	return out
}

// Call – обёртка call потока данных (Flow._install): метки потока и тело раздела (Engine.call0).
// СтрЗаменить / СтрШаблон: то же, что Engine.call у функции платформы, и шаблон текста (template).
func (f *Flow) Call(callee bsl.Expr, a []bsl.Expr, st *base.State) base.Value {
	defer f.frame()()
	e := f.eng
	n, ok := callee.(*bsl.N)
	if !ok || !flowTextFuncs[n.Key] {
		return e.call0(callee, a, st)
	}
	ctx := e.Ctx()
	if ctx == nil {
		py.Throw("AttributeError", "'NoneType' object has no attribute 'has'")
	}
	if ctx.Has(n.Key, false) {
		return e.call0(callee, a, st)
	}
	vals := make([]base.Value, 0, len(a))
	spans := make([]int, 0, len(a))
	for _, x := range a {
		spans = append(spans, len(e.DepLog))
		if x != nil {
			vals = append(vals, e.Eval(x, st))
		} else {
			vals = append(vals, nil)
		}
	}
	r := base.Builtins[n.Key](e.Base(), vals, a, st)
	if r == base.U {
		f.template(n.Key, vals, a, spans)
	}
	return r
}

// Iterate – обёртка iterate потока данных (Flow._install): метки потока и тело раздела (Engine.iterate0).
// Для Каждого по табличной части объекта или по коллекции её строк: переменная цикла – строка.
func (f *Flow) Iterate(v base.Value, st *base.State) (items []base.Value, partial bool) {
	defer f.frame()()
	e := f.eng
	items, partial = e.iterate0(v, st)
	var tabs []string
	if ent := f.entry[f.cur()]; len(e.DepLog) > ent {
		tabs = flowRows(e.DepLog[ent:])
	}
	if sp, ok := v.(*base.Sp); ok && (sp.Kind == "table" || sp.Kind == "tablex") {
		tabs = flowSetStrs(append(tabs, sp.Name))
	}
	f.iter = nil
	if len(tabs) > 0 {
		if len(items) == 0 {
			items = make([]base.Value, 0, 1) // свой пустой список: тождество в Loop (flowSame)
		}
		f.iter = &flowIter{items, tabs}
	}
	return items, partial
}

// Loop – обёртка loop потока данных (Flow._install): метки потока и тело раздела (Engine.loop0).
func (f *Flow) Loop(name string, items []base.Value, partial bool, body bsl.Block, st *base.State, line int,
	maybe []base.Value) base.Out {
	defer f.frame()()
	it := f.iter
	f.iter = nil
	var tabs []string
	if it != nil && flowSame(it.items, items) {
		tabs = it.tabs
	}
	if len(tabs) > 0 || len(f.rowvar) > 0 {
		f.putRows(f.slot(name, st), name, tabs)
	}
	dt := f.iterData
	f.iterData = nil
	var data []Key2
	if dt != nil && flowSame(dt.items, items) {
		data = dt.data
	}
	if len(data) > 0 {
		// элемент – из содержимого обходимой коллекции; коллекции, которые меняет тело, – от него (сколько раз тело
		// исполнится, решает оно: ни разу – тоже)
		row := f.slot(name, st)
		m := f.vin[row]
		if m == nil {
			m = map[string][]Key2{}
			f.vin[row] = m
		}
		m[name] = data
		if len(body) > 0 {
			for _, c := range f.mutated(body, st) {
				f.putData(c, data, f.ctl())
			}
		}
	}
	return f.eng.loop0(name, items, partial, body, st, line, maybe)
}

// IterateLoop – обёртка iterate_loop потока данных (Flow._install): Для Каждого по коллекции с входами содержимого:
// переменной цикла – они (Loop).
func (f *Flow) IterateLoop(v base.Value, st *base.State) ([]base.Value, bool) {
	defer f.frame()()
	items, partial := f.eng.stmtIterateLoop(v, st)
	f.iterData = nil
	if c, ok := v.(*base.Coll); ok {
		if data := f.cdat[c.UID]; len(data) > 0 {
			if cap(items) == 0 {
				items = make([]base.Value, 0, 1) // свой пустой список: тождество в Loop (flowSame)
			}
			f.iterData = &flowIterData{items, data}
		}
	}
	return items, partial
}

// If – обёртка if_ потока данных (Flow._install): «Если», в ветках которого код меняет коллекцию: входы его условий –
// её содержимому, какая бы ветка ни исполнилась (условия своего «Если» – на той же глубине стека: не вызовов из
// веток).
func (f *Flow) If(s *bsl.If, st *base.State) base.Out {
	defer f.frame()()
	if got, ok := f.muts[s]; ok && len(got) == 0 {
		f.ifd = append(f.ifd, nil) // ветки коллекций не меняют – условия ни к чему не идут (самое частое)
		defer func() { f.ifd = f.ifd[:len(f.ifd)-1] }()
		return f.eng.stmtIf(s, st)
	}
	cs := f.mutated(s, st)
	var fr *flowIfd
	if len(cs) > 0 {
		fr = &flowIfd{depth: len(f.eng.Stack)}
	}
	f.ifd = append(f.ifd, fr)
	defer func() {
		fr := f.ifd[len(f.ifd)-1]
		f.ifd = f.ifd[:len(f.ifd)-1]
		if fr != nil {
			got, more := flowSetKeys(fr.got), f.ctl()
			for _, c := range cs {
				f.putData(c, got, more)
			}
		}
	}()
	return f.eng.stmtIf(s, st)
}

// CondSeen – обёртка cond_seen потока данных (Flow._install): метки потока и тело раздела (Engine.condSeen0).
// Журнал входов меток не знает: убрать их из выражения условия; решению – "from" и "from_in"; входы по потоку – и
// ветке (cond_dep, меткой IN): их получат результаты под условием.
func (f *Flow) CondSeen(d0 int, v base.Value) *Set[Tok] {
	defer f.frame()()
	e := f.eng
	seg := flowSeg(e.DepLog, d0)
	fl, fin := flowFlows(seg), flowFlowIns(seg)
	if len(fl) > 0 || len(fin) > 0 || len(flowRows(seg)) > 0 {
		e.DepLog = append(e.DepLog[:len(e.DepLog)-len(seg)], flowStripAll(seg)...)
	}
	var toks *Set[Tok]
	func() {
		saved, savedIn := f.condFrom, f.condIn
		f.condFrom, f.condIn = fl, fin
		defer func() { f.condFrom, f.condIn = saved, savedIn }()
		toks = e.condSeen0(d0, v)
	}()
	f.lastCondIn = fin
	got := toks
	if len(fin) > 0 {
		got = toks.Copy()
		for _, t := range flowMarked(fin) {
			got.Add(t)
		}
	}
	if n := len(f.ifd); n > 0 && f.ifd[n-1] != nil && f.ifd[n-1].depth == len(e.Stack) {
		fr := f.ifd[n-1] // условие «Если», ветки которого меняют коллекции (If)
		for _, t := range got.Items() {
			fr.got = append(fr.got, Key2{t.Kind, t.Key})
		}
	}
	return got
}

// CopyBack – обёртка copy_back потока данных (Flow._install): метки потока и тело раздела (Engine.copyBack0).
func (f *Flow) CopyBack(a []bsl.Expr, vals, out []base.Value, fin, st *base.State) {
	defer f.frame()()
	since := len(f.tr.Events)
	f.eng.copyBack0(a, vals, out, fin, st)
	c := f.last
	if c < 0 {
		return
	}
	oi := f.outIn[c]
	delete(f.outIn, c)
	if _, ok := f.wrotePos[c]; ok {
		f.byrefProps(a, out, st, oi, since)
	}
	for j := 0; j < min(len(a), len(vals), len(out)); j++ {
		n, ok := a[j].(*bsl.N)
		if !ok || base.Is(out[j], vals[j]) || out[j] == base.Missing {
			continue
		}
		row := f.slot(n.Key, st)
		f.put(row, n.Key, flowUnionInts(f.get(row, n.Key), []int64{int64(c)}))
		if ins := oi[j]; len(ins) > 0 {
			m := f.vin[row]
			if m == nil {
				m = map[string][]Key2{}
				f.vin[row] = m
			}
			m[n.Key] = flowUnionKeys(m[n.Key], ins)
		}
	}
}

// CollMethod – обёртка coll_method потока данных (Flow._install): метки потока и тело раздела (Engine.collMethod0).
func (f *Flow) CollMethod(c *base.Coll, key string, a []bsl.Expr, st *base.State) base.Value {
	defer f.frame()()
	e := f.eng
	d := len(e.DepLog)
	var r base.Value
	func() {
		saved := f.msgUID
		f.msgUID = nil
		if c != nil {
			uid := c.UID
			f.msgUID = &uid
		}
		defer func() { f.msgUID = saved }()
		r = e.collMethod0(c, key, a, st)
	}()
	if flowMutate[key] && c != nil {
		seg := flowSeg(e.DepLog, d)
		s := flowUnionInts(f.coll[c.UID], flowFlows(seg))
		f.coll[c.UID] = flowUnionInts(s, []int64{int64(f.cur())})
		if flowLists[c.Kind] {
			var ins []Key2
			if len(e.DepLog) > d {
				ins = flowIns(e.DepLog[d:])
			}
			f.putData(c, ins, f.ctl()) // значения аргументов, условия
		}
		if key == "вставить" || key == "insert" {
			if len(a) > 0 {
				if x, ok := a[0].(*bsl.C); ok {
					if name, ok := x.V.(string); ok {
						// Структура.Вставить("Поле", Значение): входы значения – полю
						k, ins := py.Lower(name), flowIns(flowSeg(e.DepLog, d))
						if len(ins) > 0 {
							m := f.cin[c.UID]
							if m == nil {
								m = map[string][]Key2{}
								f.cin[c.UID] = m
							}
							m[k] = ins
						} else if m := f.cin[c.UID]; m != nil {
							delete(m, k)
						}
					}
				}
			}
		}
	} else if flowReads[key] && c != nil {
		if _, ok := f.cdat[c.UID]; ok {
			f.pushData(c) // Найти, Получить, Количество – из содержимого
		}
	}
	return r
}

// TraceEnsured – обёртка trace_ensured потока данных (Flow._install): метки потока и тело раздела
// (Engine.traceEnsured0). «Уже»: свойство не присвоено, значение – из условия; его входы по потоку – свойству.
func (f *Flow) TraceEnsured(cond bsl.Expr, body bsl.Block, st *base.State, line int) {
	defer f.frame()()
	saved := f.rhsIn
	f.rhsIn = f.lastCondIn
	defer func() { f.rhsIn = saved }()
	f.eng.traceEnsured0(cond, body, st, line)
}

// ---------- обёртки методов Trace ----------

func (f *Flow) enter(proc *bsl.Proc, ctx *base.ModuleCtx, line int, vals []base.Value) int {
	e := f.eng
	caller := f.cur()
	i := f.tr.enter0(proc, ctx, line)
	f.entry[i] = len(e.DepLog)
	f.cd0[i] = len(e.CondDep) // условия своей процедуры – с этого места (ctl)
	if br := f.byrefOf(proc); br != nil {
		f.pset[i] = br
	}
	// метки оператора вызова (аргументы); обработчик верхнего уровня зовёт платформа – меток у него нет
	var fl []int64
	if ent, ok := f.entry[caller]; ok {
		fl = flowFlows(flowSeg(e.DepLog, ent))
	}
	args := f.args
	f.args = nil
	var rows [][]string
	if args != nil && flowSame(args.vals, vals) {
		rows = args.rows
	}
	params := func() []bsl.Param {
		if ast, err := proc.AST(); err == nil { // разбор уже не удался у run_proc
			return ast.Params
		}
		return nil
	}
	ast := f.argAst
	f.argAst = nil
	if ast != nil && flowSame(ast.vals, vals) && len(ast.a) > 0 {
		ps := params()
		names := f.ptext[caller]
		pt := map[string]string{}
		for j := 0; j < min(len(ps), len(ast.a)); j++ {
			if ast.a[j] != nil {
				pt[ps[j].Key] = ExprText(ast.a[j], names)
			}
		}
		f.ptext[i] = pt
	}
	argIn := f.argIn
	f.argIn = nil
	var ains [][]Key2
	if argIn != nil && flowSame(argIn.vals, vals) {
		ains = argIn.ins
	}
	if len(fl) > 0 || len(rows) > 0 || len(ains) > 0 {
		ps := params()
		if len(ps) > 0 && len(fl) > 0 {
			m := map[string][]int64{}
			for _, p := range ps {
				m[p.Key] = fl
			}
			f.vars[i] = m
		}
		// строка табличной части – только тому параметру, в чей аргумент её передали
		for j := 0; j < min(len(ps), len(rows)); j++ {
			if len(rows[j]) > 0 {
				d := f.rowvar[i]
				if d == nil {
					d = map[string][]string{}
					f.rowvar[i] = d
				}
				d[ps[j].Key] = rows[j]
			}
		}
		// входы – тоже по своему аргументу
		got := map[string][]Key2{}
		for j := 0; j < min(len(ps), len(ains)); j++ {
			if len(ains[j]) > 0 {
				got[ps[j].Key] = ains[j]
			}
		}
		if len(got) > 0 {
			f.vin[i] = got
		}
	}
	return i
}

func (f *Flow) leave(i int) {
	e := f.eng
	f.tr.leave0(i)
	delete(f.vars, i)
	delete(f.rowvar, i)
	vin := f.vin[i]
	delete(f.vin, i)
	ps := f.pset[i]
	delete(f.pset, i)
	if names, ok := f.wrote[i]; ok {
		delete(f.wrote, i)
		pos := map[int]bool{}
		if ps != nil {
			for j, k := range ps.names {
				if names[k] {
					pos[j] = true
				}
			}
		}
		f.wrotePos[i] = pos
		if len(vin) > 0 && ps != nil {
			// входы, которые процедура присвоила параметрам по ссылке, – вызывающему (copy_back)
			oi := map[int][]Key2{}
			for j, k := range ps.names {
				if names[k] && len(vin[k]) > 0 {
					oi[j] = vin[k]
				}
			}
			if len(oi) > 0 {
				f.outIn[i] = oi
			}
		}
	}
	delete(f.ptext, i)
	delete(f.cd0, i)
	ent, ok := f.entry[i]
	delete(f.entry, i)
	var tabs []string
	if ok && ent <= len(e.DepLog) {
		seg := e.DepLog[ent:]
		fl := flowFlows(seg)
		tabs = flowRows(seg)
		if len(fl) > 0 {
			f.ret[i] = fl
		}
		if len(fl) > 0 || len(tabs) > 0 {
			e.DepLog = append(e.DepLog[:ent], flowStrip(seg)...)
		}
	}
	e.DepLog = append(e.DepLog, Dep{T: Tok{Kind: Call, N: int64(i)}})
	f.rowAt = nil
	if len(tabs) > 0 {
		f.pushRows(tabs) // функция вернула строку табличной части
	}
	f.last = i
}

func (f *Flow) notRun(ctx *base.ModuleCtx, proc *bsl.Proc, key, status string, line int) {
	f.tr.notRun0(ctx, proc, key, status, line)
	i := f.tr.N - 1
	f.eng.DepLog = append(f.eng.DepLog, Dep{T: Tok{Kind: Call, N: int64(i)}})
	f.last = i
}

// mark – последнему событию журнала, если оно записано, – вызовы, чьи значения в нём.
func (f *Flow) mark(n int, fl []int64) {
	if tr := f.tr; len(fl) > 0 && len(tr.Events) > n {
		if calls := flowCalls(fl); len(calls) > 0 {
			tr.Events[len(tr.Events)-1].Data.Set("from", calls)
		}
	}
}

// markText – mark_text: сообщение или исключение: вызовы и шаблон текста, если текст неизвестен.
func (f *Flow) markText(n int, fl []int64) {
	f.mark(n, fl)
	tr := f.tr
	if len(fl) == 0 || len(tr.Events) <= n {
		return
	}
	data := tr.Events[len(tr.Events)-1].Data
	if dictGet(data, "text") != nil {
		return
	}
	if t := f.templateOf(fl); t != nil {
		data.Set("tpl", t.text)
		if t.args.Len() > 0 {
			data.Set("args", t.args.Copy())
		}
	}
}

// markIn – mark_in: последнему событию журнала, если оно записано, – входы: прочитанные (in) и по потоку (from_in),
// вместе с входами условий, под которыми оно случилось (cond_dep).
func (f *Flow) markIn(n int, direct, fin []Key2) {
	tr := f.tr
	if len(tr.Events) <= n {
		return
	}
	dirs := map[Tok]bool{}
	for _, k := range direct {
		dirs[Tok{Kind: k[0], Key: k[1]}] = true
	}
	flows := map[Tok]bool{}
	for _, k := range fin {
		flows[Tok{Kind: k[0], Key: k[1]}] = true
	}
	for _, s := range f.eng.CondDep {
		for _, t := range s.Items() {
			if t.In {
				flows[Tok{Kind: t.Kind, Key: t.Key}] = true
			} else {
				dirs[t] = true
			}
		}
	}
	data := tr.Events[len(tr.Events)-1].Data
	if len(dirs) > 0 {
		var in []string
		for t := range dirs {
			in = append(in, traceTokText(t))
		}
		slices.Sort(in)
		data.Set("in", traceStrs(in))
	}
	var fs []string
	for t := range flows {
		if !dirs[t] {
			fs = append(fs, traceTokText(t))
		}
	}
	if len(fs) > 0 {
		slices.Sort(fs)
		data.Set("from_in", traceStrs(fs))
	}
}

func (f *Flow) tcond(v base.Value, toks *Set[Tok]) {
	tr := f.tr
	n := len(tr.Events)
	if len(f.condIn) > 0 {
		all := toks.Copy()
		for _, t := range flowMarked(f.condIn) {
			all.Add(t)
		}
		toks = all
	}
	tr.cond0(v, toks)
	f.mark(n, f.condFrom)
}

func (f *Flow) tprop(element, prop string, v base.Value, line int, deps *Set[Tok], text OptStr) {
	tr := f.tr
	n := len(tr.Events)
	if len(f.rhsIn) > 0 {
		all := deps.Copy()
		for _, t := range flowMarked(f.rhsIn) {
			all.Add(t)
		}
		deps = all
	}
	tr.prop0(element, prop, v, line, deps, text)
	f.mark(n, f.rhs)
}

func (f *Flow) tassign(where, name string, v base.Value) {
	n := len(f.tr.Events)
	f.tr.assign0(where, name, v)
	f.mark(n, f.rhs)
	if f.tgtAt.Ok {
		// «Объект[Имя] = ...»: какой реквизит присвоен, решило имя – его входы тоже
		seg := flowSeg(f.eng.DepLog, f.tgtAt.V)
		f.markIn(n, flowUnionKeys(f.rhsDir, flowDirect(seg)), flowUnionKeys(f.rhsIn, flowFlowIns(seg)))
	} else {
		f.markIn(n, f.rhsDir, f.rhsIn)
	}
}

func (f *Flow) tmessage(how string, text base.Value, field OptStr, line int, note string) {
	n := len(f.tr.Events)
	f.tr.message0(how, text, field, line, note)
	fl := f.stmtFlows()
	if f.msgUID != nil {
		if mt, ok := f.msgText[*f.msgUID]; ok {
			fl = flowUnionInts(fl, mt) // Сообщение.Сообщить(): метки его Текст
		}
	}
	f.markText(n, fl)
	d, fin := f.stmtIns()
	f.markIn(n, d, fin)
}

func (f *Flow) traise(text OptStr, line int) {
	n := len(f.tr.Events)
	f.tr.raise0(text, line)
	f.markText(n, f.stmtFlows())
	d, fin := f.stmtIns()
	f.markIn(n, d, fin)
}

func (f *Flow) ttable(tab, key string, vals []base.Value) {
	tr := f.tr
	n := len(tr.Events)
	tr.tableOp0(tab, key, vals)
	calls := flowCalls(f.stmtFlows())
	for k := n; k < len(tr.Events); k++ {
		if len(calls) > 0 {
			tr.Events[k].Data.Set("from", calls)
		}
	}
	if flowRowRet[key] {
		f.pushRows([]string{tab}) // значение вызова – строка (строки) табличной части
	}
}

func (f *Flow) tlist(uid int64, key string, vals []base.Value) {
	n := len(f.tr.Events)
	f.tr.choiceList0(uid, key, vals)
	f.mark(n, f.stmtFlows())
}

func (f *Flow) export() *Dict {
	out := f.tr.export0()
	keys := make([]int, 0, len(f.ret))
	for k := range f.ret {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	ret := []any{}
	for _, i := range keys {
		if calls := flowCalls(f.ret[i]); len(calls) > 0 {
			ret = append(ret, []any{i, calls})
		}
	}
	sinks := []any{}
	for _, s := range f.sinks {
		if calls := flowCalls(s.calls); len(calls) > 0 {
			sinks = append(sinks, []any{s.call, calls})
		}
	}
	out.Set("flow", NewDict("ret", ret, "sinks", sinks))
	return out
}
