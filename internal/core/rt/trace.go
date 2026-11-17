// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/trace.py
package rt

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// tracePredefName – eng.predef_name у value_text (тесты журнала подменяют: у Stub генератора метода нет).
var tracePredefName = (*Engine).PredefName

// Журнал этапов исполнителя (Engine.Trace): что произошло при исполнении и в каком порядке – этапы платформы, дерево
// вызовов процедур, решения по условиям, чтения входов, запросы, результаты и граница исполнения. Без журнала
// Engine.Trace == nil. С потоком данных (Trace.Flow) методы enter, leave, not_run, cond, prop, assign, export,
// message, raise_, table_op, choice_list идут через обёртки Flow (flow.go), как подмена методов экземпляра в Python.
// Формат выгрузки – docs/journal.md оракула.

// traceVersion – VERSION.
const traceVersion = 1

// traceEllipsis – многоточие U+2026 Python в текстах журнала (байт в байт).
const traceEllipsis = "\u2026"

// traceTableOps – TABLE_OPS: методы табличной части объекта, которые меняют её строки (событие row).
var traceTableOps = map[string]string{"добавить": "Добавить", "add": "Добавить", "вставить": "Вставить",
	"insert": "Вставить", "очистить": "Очистить", "clear": "Очистить", "загрузить": "Загрузить", "load": "Загрузить",
	"загрузитьколонку": "ЗагрузитьКолонку", "loadcolumn": "ЗагрузитьКолонку",
	"заполнитьзначения": "ЗаполнитьЗначения", "fillvalues": "ЗаполнитьЗначения", "удалить": "Удалить",
	"delete": "Удалить", "свернуть": "Свернуть", "groupby": "Свернуть", "сдвинуть": "Сдвинуть", "move": "Сдвинуть",
	"сортировать": "Сортировать", "sort": "Сортировать"}

// traceListOps – LIST_OPS: методы списка выбора элемента, которые его меняют.
var traceListOps = map[string]string{"добавить": "Добавить", "add": "Добавить", "вставить": "Вставить",
	"insert": "Вставить", "очистить": "Очистить", "clear": "Очистить", "удалить": "Удалить", "delete": "Удалить",
	"загрузитьзначения": "ЗагрузитьЗначения", "loadvalues": "ЗагрузитьЗначения"}

// traceStatus – STATUS: статус вызова (код – номер в списке).
var traceStatus = []string{"", "cut", "over", "rollback", "depth", "recursion", "unparsed"}

// traceNotRun – NOT_RUN: почему вызов не исполнен (порядок – как в словаре Python).
var traceNotRun = [][2]string{{"cut", "бюджет исчерпан"}, {"over", "не уложился в бюджет раньше"},
	{"rollback", "откачен: превысил бюджет"}, {"depth", "глубина вызовов"},
	{"recursion", "рекурсия по неизвестному значению"}, {"unparsed", "код не разобран"}}

// traceCode – _CODE: статус → код.
var traceCode = func() map[string]int {
	m := map[string]int{}
	for i, s := range traceStatus {
		m[s] = i
	}
	return m
}()

// traceColls – _COLL: вид коллекции словами.
var traceColls = map[string]string{"struct": "Структура", "fstruct": "ФиксированнаяСтруктура", "array": "Массив",
	"farray": "ФиксированныйМассив", "map": "Соответствие", "fmap": "ФиксированноеСоответствие",
	"p:vt": "ТаблицаЗначений", "p:list:vl": "СписокЗначений", "p:mxl": "ТабличныйДокумент", "?": "неизвестно"}

// traceTables – _TABLES: таблицы запроса (ИЗ / СОЕДИНЕНИЕ).
var traceTables = pyre.MustCompile(
	`(?:ИЗ|FROM|СОЕДИНЕНИЕ|JOIN)\s+([^\W\d][\w]*\.[^\W\d][\w]*(?:\.[^\W\d][\w]*)?)`, pyre.I)

// traceRu – русский текст НСтр.
var traceRu = pyre.MustCompile(`ru\s*=\s*'((?:[^']|'')*)'`, 0)

// Trace.after – дальше дошли не всеми путями: ветка по неизвестному условию вышла Возвратом – до конца процедуры
// (RET), Прервать / Продолжить – до конца цикла (JUMP); вызов из такого места – всё его тело (CALLER).
const (
	traceRet    = 1
	TraceJump   = 2
	traceCaller = 4
)

// traceBasis – BASIS: на чём держится значение входа решения (exact, Journal.input_basis) – от сильного к слабому:
// код конфигурации и платформа; данные и действия сценария; снимок инфобазы; допущение профиля или пресета прав;
// умолчание исполнителя (опция не задана – включена, право – есть, реквизит записанного объекта вне данных – пустой);
// неизвестно.
var traceBasis = []string{"код", "сценарий", "снимок", "допущение", "умолчание", "неизвестно"}

// traceStmtLines – STMT_LINES: строк оператора присваивания в src события attr (вызов с параметрами на нескольких
// строках).
const traceStmtLines = 6

// Cells.OPERANDS, Cells.TEXT.
const (
	traceOperands = 4   // операндов условия
	traceText     = 120 // символов значения словами
)

// ---------- функции модуля ----------

var uidRe = pyre.MustCompile(`[0-9a-f-]{36}`, 0)

// ValueText – value_text: значение словами, как его показал бы отладчик 1С, без пути (коллекция – вид); eng –
// исполнитель (имена значений перечислений).
func ValueText(eng *Engine, v base.Value) string {
	if v == base.U {
		return "неизвестно"
	}
	if v == nil {
		return "Неопределено"
	}
	switch x := v.(type) {
	case bool:
		if x {
			return "Истина"
		}
		return "Ложь"
	case string:
		return "«" + py.Slice(x, 0, 200) + "»"
	}
	if base.Num(v) {
		return base.NumStr(v)
	}
	switch x := v.(type) {
	case *base.Date:
		if x.S == base.EmptyDate.S {
			return "пустая дата"
		}
		return traceCut(x.S, 6, 8) + "." + traceCut(x.S, 4, 6) + "." + traceCut(x.S, 0, 4)
	case *base.Ref:
		if x.Kind == "empty" {
			return "пустая ссылка"
		}
		if x.Kind == "enum" || x.Kind == "predef" {
			got, ok := eng.Pretty[Key2{x.Type, x.Name}]
			if !ok && x.Kind == "enum" {
				// значение, которого нет в тексте кода (значение заполнения из метаданных), – имя из метаданных
				low := x.Type
				if i := strings.IndexByte(low, '.'); i >= 0 {
					low = low[i+1:]
				} else {
					low = ""
				}
				for _, ns := range eng.EnumList(eng.MetaProper("Enum", low, low)) {
					if py.Lower(ns[0]) == x.Name {
						got = ns[0]
						break
					}
				}
			}
			if !ok && x.Kind == "predef" {
				// предопределённый, которого нет в тексте кода (из запроса, из базы примера), – имя из конфигурации
				got = tracePredefName(eng, x)
			}
			if got != "" {
				return got
			}
			return x.Name
		}
		switch p := x.Pres.(type) {
		case nil:
			return "заполнено"
		case string:
			if p != "" {
				return p
			}
			return "заполнено"
		}
		// Python вернул бы само представление (не строку): в rt его нет – не повторяем молча
		panic(Pending{"trace.value_text (представление ссылки не строкой)"})
	case *base.Some:
		return "заполнено"
	case *base.Maybe:
		return ValueText(eng, x.V) + " или Неопределено"
	case *base.SysVal:
		return x.Name
	case *base.TypeV:
		return "Тип(" + x.Name + ")"
	case *base.Uid:
		// УникальныйИдентификатор: пустой (нулевой) – словом, как пустая дата; известный – строкой, как Строка();
		// новый (случайный) – только «заполнено»
		if x.V == base.ZeroUid.V {
			return "пустой идентификатор"
		}
		if uidRe.FullMatch(x.V) != nil {
			return x.V
		}
		return "заполнено"
	case *base.Item:
		return "элемент формы"
	case *base.Coll:
		if s, ok := traceColls[x.Kind]; ok {
			return s
		}
		return "объект"
	case *base.Sp:
		return "объект"
	}
	return "?"
}

// traceCut – s[a:b] Python по байтам (строка даты – цифры ASCII), с границами среза Python.
func traceCut(s string, a, b int) string {
	a, b = min(a, len(s)), min(b, len(s))
	return s[a:b]
}

// StaticText – static_text: текст выражения без исполнения: строка – как есть, НСтр("ru = '...'") – русский текст;
// иначе false (текст вычисляет код, журнал его не исполняет).
func StaticText(x bsl.Expr) (string, bool) {
	switch e := x.(type) {
	case *bsl.C:
		s, ok := e.V.(string)
		return s, ok
	case *bsl.F:
		n, ok := e.Fn.(*bsl.N)
		if !ok || n.Key != "нстр" && n.Key != "nstr" || len(e.Args) == 0 {
			return "", false
		}
		c, ok := e.Args[0].(*bsl.C)
		if !ok {
			return "", false
		}
		s, ok := c.V.(string)
		if !ok {
			return "", false
		}
		if m := traceRu.Search(s); m != nil {
			return strings.ReplaceAll(m.Group(1), "''", "'"), true
		}
		return s, true
	}
	return "", false
}

// ---------- журнал ячеек ----------

// Cells – журнал ячеек (режим примера с sample["cells"]): по нему инструмент объясняет ячейку табличного документа –
// из какого вывода области она, по какому пути кода и при каких значениях условий. Номер Seq – общий порядок
// записей. Исполнение не меняется: операнды читаются без следа в журналах (Engine.Quiet) и без шагов бюджета.
type Cells struct {
	trace  *Trace
	Seq    int
	conds  []any              // [seq, вызов, строка, итог (1 Истина, 2 Ложь, 4 неизвестно), [[код операнда, значение]]]
	iters  []any              // [seq, вызов, строка цикла, значение элемента словами]
	sets   []any              // [seq, вызов, строка, значение словами(, [источники числа])] – присваивания
	outs   []any              // [seq, [вызовы стека], строка, вид (put | join), [[параметр, значение]]]
	outSrc []any              // [номер вывода, {параметр: [источники числа]}] – из каких данных примера значения
	starts *py.Dict[int, int] // вызов → seq начала
}

// NewCells – Cells(trace).
func NewCells(t *Trace) *Cells {
	return &Cells{trace: t, conds: []any{}, iters: []any{}, sets: []any{}, outs: []any{}, outSrc: []any{},
		starts: py.NewDict[int, int]()}
}

func (c *Cells) next() int {
	c.Seq++
	return c.Seq
}

func (c *Cells) call() int {
	if s := c.trace.Stack; len(s) > 0 {
		return s[len(s)-1]
	}
	return -1
}

// Text – text: значение словами, не длиннее TEXT символов.
func (c *Cells) Text(v base.Value) string {
	return py.Slice(c.trace.Value(v), 0, traceText)
}

// Enter – enter.
func (c *Cells) Enter(call int) {
	c.starts.Set(call, c.next())
}

// Cond – cond.
func (c *Cells) Cond(line int, v base.Value, operands []any) {
	call := c.call()
	c.conds = append(c.conds, []any{c.next(), call, line, traceBit(v), operands})
}

// traceBit – 1 Истина, 2 Ложь, 4 неизвестно (v is True / v is False).
func traceBit(v base.Value) int {
	if b, ok := v.(bool); ok {
		if b {
			return 1
		}
		return 2
	}
	return 4
}

// Assign – assign.
func (c *Cells) Assign(line int, v base.Value) {
	call := c.call()
	row := []any{c.next(), call, line, c.Text(v)}
	if src := base.SrcOf(v); src.Len() > 0 {
		// число из данных примера: ответы «источник#запись», из которых оно получилось
		row = append(row, traceStrs(src.List()))
	}
	c.sets = append(c.sets, row)
}

// Iteration – iteration.
func (c *Cells) Iteration(line int, v base.Value) {
	call := c.call()
	c.iters = append(c.iters, []any{c.next(), call, line, c.Text(v)})
}

// Out – out: Вывод области → номер вывода (метка ячеек); values – [(параметр, значение)]: у числа из данных примера –
// его источники (out_src).
// values – [(параметр, значение)]; → номер вывода.
func (c *Cells) Out(line int, kind string, params []any, values [][2]base.Value) int {
	stack := make([]any, len(c.trace.Stack))
	for i, x := range c.trace.Stack {
		stack[i] = x
	}
	c.outs = append(c.outs, []any{c.next(), stack, line, kind, params})
	k := len(c.outs) - 1
	src := NewDict()
	for _, pv := range values {
		if s := base.SrcOf(pv[1]); s.Len() > 0 {
			p, ok := pv[0].(string)
			if !ok {
				panic(Pending{"trace.Cells.out (параметр области не строкой)"})
			}
			src.Set(p, traceStrs(s.List()))
		}
	}
	if src.Len() > 0 {
		c.outSrc = append(c.outSrc, []any{k, src})
	}
	return k
}

// Export – export.
func (c *Cells) Export() *Dict {
	starts := []any{}
	for k, q := range c.starts.All() {
		starts = append(starts, []any{k, q})
	}
	return NewDict("conds", c.conds, "iters", c.iters, "sets", c.sets, "outs", c.outs, "out_src", c.outSrc,
		"starts", starts)
}

func traceStrs(xs []string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

// ---------- журнал этапов ----------

// Event – событие журнала (Trace.events): [вызов, этап, вид, строка, под неизвестным условием, данные].
type Event struct {
	Call, Stage int
	Kind        string
	Line, Maybe int
	Data        *Dict
}

func (ev Event) export() []any {
	return []any{traceBox(ev.Call), traceBox(ev.Stage), ev.Kind, traceBox(ev.Line), traceBox(ev.Maybe), ev.Data}
}

// traceBoxed – числа 0 ... traceBoxN-1 в any, одни на процесс: выгрузка журнала – миллионы чисел (номера вызовов,
// строки, шаги), а число в any – своё выделение. Числа – int64, как в итоге после flows.Plain (там – без перевода).
const traceBoxN = 1 << 17

var traceBoxed = func() []any {
	out := make([]any, traceBoxN)
	for i := range out {
		out[i] = int64(i)
	}
	return out
}()

// traceBox – any(x) без выделения для частых чисел.
func traceBox(x int) any {
	if uint(x) < traceBoxN {
		return traceBoxed[x]
	}
	return int64(x)
}

// Trace – журнал этапов (formcode.run(..., trace=True)). Поля, которые читают другие разделы: Events, Stack, Stages,
// Lists, N, Flow, Cells; остальное – раздела trace. Вызов – строка столбцов c (вход – Enter, выход – Leave),
// события – в порядке исполнения со ссылкой на вызов, в котором случились; чтения входов – сводом по вызову.
type Trace struct {
	eng    *Engine
	Events []Event
	Stack  []int            // вызовы на стеке исполнителя
	Stages []*Dict          // {"name", "kind", "parent", "handlers", "outcome"} – в порядке начала
	Lists  map[int64]string // uid списка выбора элемента → имя элемента
	N      int              // сколько вызовов
	Flow   *Flow            // поток данных; nil – нет
	Cells  *Cells           // журнал ячеек; nil – нет
	// After – дальше дошли не всеми путями (traceRet | TraceJump | traceCaller) – тоже «может быть»; ставит только
	// exact
	After int

	afterSaved []int           // After вызывающих
	basis      map[Key2]string // (вид, ключ) входа → основание значения при последнем чтении (traceBasis; exact)

	modules   []any                      // [имя, вид] модуля
	modIx     map[*base.ModuleCtx]int    // id(ctx) → номер модуля
	procs     []any                      // [модуль, имя, строка объявления | None, расширение]
	procIx    map[traceProcKey]int       // (id(ctx), имя в нижнем регистре) → номер процедуры
	procAs    map[traceProcKey]int       // (id(ctx), имя как написано) → номер: без py.Lower на каждый вызов
	c         traceChunks[traceCall]     // вызовы – строками (выгрузка – столбцами)
	free      [3]int                     // условия вне вызовов: Истина, Ложь, неизвестно
	condLines traceChunks[traceCondLine] // (вызов, строка) условия без входов → итоги (1 | 2 | 4), в порядке первой записи
	viaDec    []Event                    // решения только по входам через данные (cond) – своим списком
	viaSeen   map[traceViaKey]bool       // (вызов, строка, итог) уже записанных в viaDec
	reads     *py.Dict[traceReadKey, *traceRead]
	stageNow  OptInt                 // индекс этапа или None
	last      map[Key2][2]string     // (вид, ключ) входа → [имя, значение словами] при последнем чтении
	lines     map[*bsl.Proc][]string // процедура → строки её текста (текст условия решения)
	texts     []any                  // тексты запросов
	textIx    map[string]int
	names     map[int64]string // uid параметра или связи параметра выбора → имя («Отбор.Склад»)
	extOutN   map[string]int   // (base.Ext) событий присваивания журнала по виду и имени – extOutRoom
}

// traceCall – вызов (_COLS): процедура, родитель (-1 – верхний уровень), строка вызова (0 – нет), этап (-1 – вне
// этапа), под неизвестным условием, статус (STATUS), операторов, условий Истина / Ложь / неизвестно. int32 – номера и
// строки; шаги – int: счётчик шагов движка не ограничен.
type traceCall struct {
	proc, parent, line, stage, maybe, status, condTrue, condFalse, condUnknown int32
	condLast                                                                   int32 // последняя строка condLines вызова (номер + 1; 0 – нет)
	steps                                                                      int
}

// traceChunks – строки журнала (вызовы, строки условий) кусками по traceChunk: рост без копий. Срез растёт в 1,25 раза
// с копией – выделений впятеро больше итога, а вызовов и условий у прогона – сотни тысяч.
type traceChunks[T any] struct {
	ch [][]T
	n  int
}

const (
	traceChunkBits = 9
	traceChunk     = 1 << traceChunkBits
)

func (r *traceChunks[T]) at(i int) *T { return &r.ch[i>>traceChunkBits][i&(traceChunk-1)] }

// add – новая строка в конец; первый кусок растёт вдвое до traceChunk (у коротких журналов – без лишнего места).
func (r *traceChunks[T]) add(x T) {
	k := r.n >> traceChunkBits
	if k == len(r.ch) {
		c := traceChunk
		if k == 0 {
			c = 8
		}
		r.ch = append(r.ch, make([]T, 0, c))
	} else if c := r.ch[k]; len(c) == cap(c) { // первый кусок
		nc := make([]T, len(c), 2*len(c))
		copy(nc, c)
		r.ch[k] = nc
	}
	r.ch[k] = append(r.ch[k], x)
	r.n++
}

// traceCondLine – строка cond_lines: условие без входов в вызове и его итоги; prev – прежняя строка того же вызова
// (номер + 1; 0 – нет): поиск строки – по строкам вызова, без словаря на все вызовы прогона.
type traceCondLine struct {
	call, line, prev int32
	m                int8
}

type traceProcKey struct {
	ctx *base.ModuleCtx
	key string
}

type traceViaKey struct {
	call, line int
	v          string
}

type traceReadKey struct {
	call      int
	kind, key string
}

// traceRead – запись reads: [имя, сколько раз, значение при первом чтении].
type traceRead struct {
	name string
	n    int
	v    string
}

// NewTrace – Trace(eng, flow).
func NewTrace(eng *Engine, flow bool) *Trace {
	t := &Trace{eng: eng, Events: []Event{}, Stack: []int{}, Stages: []*Dict{}, Lists: map[int64]string{},
		modules: []any{}, modIx: map[*base.ModuleCtx]int{}, procs: []any{}, procIx: map[traceProcKey]int{},
		viaDec: []Event{}, viaSeen: map[traceViaKey]bool{},
		reads: py.NewDict[traceReadKey, *traceRead](), last: map[Key2][2]string{},
		lines: map[*bsl.Proc][]string{}, texts: []any{}, textIx: map[string]int{}, names: map[int64]string{},
		afterSaved: []int{}, basis: map[Key2]string{}, procAs: map[traceProcKey]int{}}
	if flow {
		t.Flow = NewFlow(eng, t)
	}
	return t
}

// ---------- справочники ----------

func (t *Trace) module(ctx *base.ModuleCtx) int {
	i, ok := t.modIx[ctx]
	if !ok {
		i = len(t.modules)
		t.modIx[ctx] = i // как Python: номер – до строки модуля (у None строки нет, номер остаётся)
		if ctx == nil {
			py.Throw("AttributeError", "'NoneType' object has no attribute 'name'")
		}
		t.modules = append(t.modules, []any{ctx.Name, ctx.Kind})
	}
	return i
}

// proc – _proc; line – строка объявления (None – false у Ok).
func (t *Trace) proc(ctx *base.ModuleCtx, name string, line OptInt, origin string) int {
	as := traceProcKey{ctx, name}
	if i, ok := t.procAs[as]; ok {
		return i
	}
	k := traceProcKey{ctx, py.Lower(name)}
	i, ok := t.procIx[k]
	if !ok {
		i = len(t.procs)
		t.procIx[k] = i // как Python: номер – до строки процедуры (её модуль может упасть)
		m := t.module(ctx)
		ext := ""
		if strings.HasPrefix(origin, "расширение") {
			ext = origin
		}
		var decl any
		if line.Ok {
			decl = line.V
		}
		t.procs = append(t.procs, []any{m, name, decl, ext})
	}
	t.procAs[as] = i
	return i
}

func (t *Trace) text(s string) int {
	i, ok := t.textIx[s]
	if !ok {
		i = len(t.texts)
		t.textIx[s] = i
		t.texts = append(t.texts, s)
	}
	return i
}

// Value – value: Значение словами: как его показал бы отладчик 1С, без пути (коллекция – вид).
func (t *Trace) Value(v base.Value) string {
	return ValueText(t.eng, v)
}

// ---------- этапы ----------

// Begin – begin: Начать этап (событие формы или объекта, запись, изменение поля): вызовы верхнего уровня и события вне
// вызовов – его. Этапы вложены: «Запись» → «ПередЗаписью» ... → что восстановить в End.
func (t *Trace) Begin(name, kind string) OptInt {
	saved := t.stageNow
	t.stageNow = SomeInt(len(t.Stages))
	var parent any
	if saved.Ok {
		parent = saved.V
	}
	t.Stages = append(t.Stages, NewDict("name", name, "kind", kind, "parent", parent, "handlers", []any{},
		"outcome", nil))
	return saved
}

// End – end.
func (t *Trace) End(saved OptInt) {
	t.stageNow = saved
}

// Stage – stage: with trace.stage(...) as stg; end – выход из with (звать и при panic: defer).
func (t *Trace) Stage(name, kind string) (stg *Dict, end func()) {
	saved := t.Begin(name, kind)
	return t.Stages[len(t.Stages)-1], func() { t.End(saved) }
}

// traceHandlers – stg["handlers"].
func traceHandlers(stg *Dict) []any {
	l, _ := dictGet(stg, "handlers").([]any)
	return l
}

// traceAddHandler – if name not in stg["handlers"]: stg["handlers"].append(name).
func traceAddHandler(stg *Dict, name string) {
	l := traceHandlers(stg)
	if !slices.Contains(l, any(name)) {
		stg.Set("handlers", append(l, name))
	}
}

// topStage – _top_stage: этап вызова верхнего уровня. Вне явного этапа (команда, обработчик ожидания, смена
// страницы, вычисляемое поле компоновки) – этап по обработчику; подряд идущие вызовы того же обработчика – один этап.
func (t *Trace) topStage(procName string) int {
	if t.stageNow.Ok {
		traceAddHandler(t.Stages[t.stageNow.V], procName)
		return t.stageNow.V
	}
	if n := len(t.Stages); n > 0 {
		last := t.Stages[n-1]
		if h := traceHandlers(last); dictGet(last, "kind") == "обработчик" && len(h) == 1 && h[0] == any(procName) {
			return n - 1
		}
	}
	t.Stages = append(t.Stages, NewDict("name", procName, "kind", "обработчик", "parent", nil,
		"handlers", []any{procName}, "outcome", nil))
	return len(t.Stages) - 1
}

// ---------- вызовы ----------

func (t *Trace) call(proc, parent, line, stage, status, steps int) int {
	t.c.add(traceCall{proc: int32(proc), parent: int32(parent), line: int32(line), stage: int32(stage),
		maybe: int32(t.maybe()), status: int32(status), steps: steps})
	t.N++
	return t.N - 1
}

// innerStage – _inner_stage: этап вызова или события внутри вызова: этап вызывающего (-1 – вне этапа), а если внутри
// него начался свой этап платформы (запись из кода: Записать() формы в обработчике ожидания – ПередЗаписью, проверка
// заполнения ...), – этот этап; вызов верхнего уровня в нём – его обработчик (procName "" – None).
func (t *Trace) innerStage(stage int, procName string, named bool) int {
	if !t.stageNow.Ok || t.stageNow.V <= stage {
		return stage
	}
	if named {
		traceAddHandler(t.Stages[t.stageNow.V], procName)
	}
	return t.stageNow.V
}

func (t *Trace) top() int {
	if n := len(t.Stack); n > 0 {
		return t.Stack[n-1]
	}
	return -1
}

// Enter – enter: Вызов начался; vals – значения аргументов (поток данных: метки параметров по аргументам).
// vals nil – None.
func (t *Trace) Enter(proc *bsl.Proc, ctx *base.ModuleCtx, line int, vals []base.Value) int {
	if t.Flow != nil {
		return t.Flow.enter(proc, ctx, line, vals)
	}
	return t.enter0(proc, ctx, line)
}

func (t *Trace) enter0(proc *bsl.Proc, ctx *base.ModuleCtx, line int) int {
	parent := t.top()
	var stage int
	if parent < 0 {
		stage = t.topStage(proc.Name)
	} else {
		stage = t.innerStage(int(t.c.at(parent).stage), proc.Name, true)
	}
	i := t.call(t.proc(ctx, proc.Name, SomeInt(proc.Line), proc.Origin), parent, line, stage, 0, t.eng.Steps)
	t.Stack = append(t.Stack, i)
	if t.Cells != nil {
		t.Cells.Enter(i)
	}
	t.afterSaved = append(t.afterSaved, t.After)
	if t.After != 0 {
		t.After = traceCaller
	}
	return i
}

// Leave – leave.
func (t *Trace) Leave(i int) {
	if t.Flow != nil {
		t.Flow.leave(i)
		return
	}
	t.leave0(i)
}

func (t *Trace) leave0(i int) {
	c := t.c.at(i)
	c.steps = t.eng.Steps - c.steps
	if len(t.Stack) == 0 {
		py.Throw("IndexError", "pop from empty list")
	}
	t.Stack = t.Stack[:len(t.Stack)-1]
	t.After = t.afterSaved[len(t.afterSaved)-1]
	t.afterSaved = t.afterSaved[:len(t.afterSaved)-1]
}

// maybe – 1: под неизвестным условием (исполнитель прошёл обе ветки) или дальше дошли не всеми путями (After).
func (t *Trace) maybe() int {
	if t.eng.Uncertain > 0 || t.After > 0 {
		return 1
	}
	return 0
}

// AfterFork – after_fork: After после развилки (Если): before – до неё, branches – ветки, cont – путь дальше есть.
// Ветка по неизвестному вышла Возвратом – дальше до конца процедуры дошли не всеми путями, Прервать / Продолжить – до
// конца цикла; ветка, которая дошла до конца, несёт своё After. Исключение не в счёт: путь с ним обрывается и так
// (оптимистично, как у вызывающего).
func (t *Trace) AfterFork(before int, branches []TraceBranch, cont bool) int {
	if !cont {
		return before
	}
	a := before
	for _, br := range branches {
		if br.O.N != nil {
			a |= br.End
		}
		if br.Unsure && br.O.R != nil {
			a |= traceRet
		}
		if br.Unsure && (br.O.B != nil || br.O.C != nil) {
			a |= TraceJump
		}
	}
	return a
}

// TraceBranch – ветка развилки для AfterFork: по неизвестному условию ли, её исходы, After в конце ветки.
type TraceBranch struct {
	Unsure bool
	O      base.Out
	End    int
}

// NotRun – not_run: Вызов, который исполнитель не исполнил (бюджет, глубина, рекурсия, код не разобран): строка дерева
// без детей. proc – процедура модуля или её ключ (имя в нижнем регистре).
// proc nil – процедура по ключу key (имя в нижнем регистре), как str у Python.
func (t *Trace) NotRun(ctx *base.ModuleCtx, proc *bsl.Proc, key, status string, line int) {
	if t.Flow != nil {
		t.Flow.notRun(ctx, proc, key, status, line)
		return
	}
	t.notRun0(ctx, proc, key, status, line)
}

func (t *Trace) notRun0(ctx *base.ModuleCtx, proc *bsl.Proc, key, status string, line int) {
	if proc == nil && ctx != nil {
		proc, _ = ctx.Procs.Get(key)
	}
	name, decl, origin := key, OptInt{}, ""
	if proc != nil {
		name, decl, origin = proc.Name, SomeInt(proc.Line), proc.Origin
	}
	parent := t.top()
	var stage int
	if parent >= 0 {
		stage = t.innerStage(int(t.c.at(parent).stage), "", false)
	} else {
		stage = t.topStage(name)
	}
	code, ok := traceCode[status]
	if !ok {
		py.Throw("KeyError", py.ReprStr(status))
	}
	t.call(t.proc(ctx, name, decl, origin), parent, line, stage, code, 0)
}

// Rollback – rollback: Вызов откачен (превысил бюджет вдвое): его поддерево исполнилось, но результат отброшен.
func (t *Trace) Rollback(first int) {
	for i := max(first, 0); i < t.N; i++ {
		if c := t.c.at(i); c.status == 0 {
			c.status = int32(traceCode["rollback"])
		}
	}
}

// ---------- события ----------

// event – _event: to nil – events, иначе – свой список (via_dec).
func (t *Trace) event(kind string, line int, data *Dict, to *[]Event) {
	call := t.top()
	stage := -1
	if call >= 0 {
		stage = t.innerStage(int(t.c.at(call).stage), "", false)
	} else if t.stageNow.Ok {
		stage = t.stageNow.V
	}
	eng := t.eng
	maybe := t.maybe()
	if eng.Uncertain > 0 && len(eng.UnsureAt) > 0 {
		// «при некоторых данных»: ближайшее неизвестное условие, под которым идёт исполнение, – (вызов, строка);
		// служебная проверка «Если А <> Б Тогда А = Б» итог не меняет – guard и ближайшее условие над ней (up)
		at := eng.UnsureAt
		lastAt := at[len(at)-1]
		data.Set("under", []any{lastAt.Call, lastAt.Line})
		if lastAt.Guard {
			data.Set("guard", true)
			for i := len(at) - 1; i >= 0; i-- {
				if !at[i].Guard {
					data.Set("up", []any{at[i].Call, at[i].Line})
					break
				}
			}
		}
	}
	if base.Ext && maybe != 0 {
		if w := eng.extWhenOf(); w != "" {
			data.Set(ExtWhenKey, w) // условия веток текстом (ext_when.go)
		}
	}
	ev := Event{Call: call, Stage: stage, Kind: kind, Line: line, Maybe: maybe, Data: data}
	if to == nil {
		t.Events = append(t.Events, ev)
	} else {
		*to = append(*to, ev)
	}
}

// curLine – line or self.eng.cur_line.
func (t *Trace) curLine(line int) int {
	if line != 0 {
		return line
	}
	return t.eng.CurLine
}

// src – _src: текст строки кода текущей процедуры (условие решения); nil – None.
func (t *Trace) src(line int) any {
	eng := t.eng
	if len(eng.Stack) == 0 || line == 0 {
		return nil
	}
	proc := eng.Stack[len(eng.Stack)-1].Proc
	lines, ok := t.lines[proc]
	if !ok {
		lines = strings.Split(proc.Text, "\n")
		t.lines[proc] = lines
	}
	first := proc.Line
	if first == 0 {
		first = 1
	}
	k := line - first
	if k < 0 || k >= len(lines) {
		return nil
	}
	return py.Slice(py.Strip(lines[k]), 0, 200)
}

// stmt – _stmt: оператор с этой строки текущей процедуры: строки до «;» (вызов с параметрами на нескольких строках)
// – одной строкой, не больше most строк; nil – None.
func (t *Trace) stmt(line, most int) any {
	var out []string
	for k := range most {
		x := t.src(line + k)
		if x == nil {
			break
		}
		s := x.(string)
		if strings.Contains(s, "//") && !strings.Contains(s, `"`) {
			s0, _, _ := strings.Cut(s, "//")
			out = append(out, py.Strip(s0))
		} else {
			out = append(out, s)
		}
		if strings.HasSuffix(py.RStrip(s), ";") {
			break
		}
	}
	var parts []string
	for _, x := range out {
		if x != "" {
			parts = append(parts, x)
		}
	}
	if r := py.Slice(strings.Join(parts, " "), 0, 300); r != "" {
		return r
	}
	return nil
}

// traceVText – «Истина» / «Ложь» / «неизвестно» (v is True / v is False).
func traceVText(v base.Value) string {
	if b, ok := v.(bool); ok {
		if b {
			return "Истина"
		}
		return "Ложь"
	}
	return "неизвестно"
}

// Cond – cond: Условие вычислено: счётчик вызова; прочитало входы – событие «решение» со значениями входов.
func (t *Trace) Cond(v base.Value, toks *Set[Tok]) {
	if t.Flow != nil {
		t.Flow.tcond(v, toks)
		return
	}
	t.cond0(v, toks)
}

// lastIn – [вид, ключ, имя, значение при последнем чтении].
func (t *Trace) lastIn(k Key2) []any {
	l, ok := t.last[k]
	if !ok {
		l = [2]string{"", ""}
	}
	return []any{k[0], k[1], l[0], l[1]}
}

func (t *Trace) cond0(v base.Value, toks *Set[Tok]) {
	call := t.top()
	bit := traceBit(v)
	if call < 0 {
		t.free[bit/2]++ // 1 → 0, 2 → 1, 4 → 2
	} else {
		switch c := t.c.at(call); bit {
		case 1:
			c.condTrue++
		case 2:
			c.condFalse++
		default:
			c.condUnknown++
		}
	}
	var direct []Tok
	seen := map[Tok]bool{}
	for _, x := range toks.Items() {
		if !x.In {
			direct = append(direct, x)
			seen[x] = true
		}
	}
	var flows []Key2 // поток входов (flow.go)
	fseen := map[Key2]bool{}
	for _, x := range toks.Items() {
		k := Key2{x.Kind, x.Key}
		if x.In && !seen[Tok{Kind: x.Kind, Key: x.Key}] && !fseen[k] {
			fseen[k] = true
			flows = append(flows, k)
		}
	}
	slices.SortFunc(flows, traceKeyCmp)
	if len(direct) == 0 && call >= 0 {
		// решения без прочитанных входов событием не пишутся: итог по строке – чтобы знать, какая ветка исполнилась
		line := int32(t.eng.CurLine)
		c := t.c.at(call)
		j := c.condLast
		for j != 0 && t.condLines.at(int(j)-1).line != line {
			j = t.condLines.at(int(j) - 1).prev
		}
		if j != 0 {
			t.condLines.at(int(j) - 1).m |= int8(bit)
		} else {
			t.condLines.add(traceCondLine{int32(call), line, c.condLast, int8(bit)})
			c.condLast = int32(t.condLines.n)
		}
	}
	if len(direct) == 0 && len(flows) == 0 {
		return
	}
	line := t.eng.CurLine
	slices.SortFunc(direct, traceTokCmp)
	in := make([]any, len(direct))
	for i, x := range direct {
		in[i] = t.lastIn(Key2{x.Kind, x.Key})
	}
	data := NewDict("v", traceVText(v), "in", in, "src", t.src(line))
	if len(flows) > 0 {
		fin := make([]any, len(flows))
		for i, k := range flows {
			fin[i] = t.lastIn(k)
		}
		data.Set("from_in", fin)
	}
	if len(direct) == 0 {
		// все входы пришли через данные (поле структуры, возврат, параметр: опция из запроса по константе): условие
		// их не читает, а решают они – решение в своём списке журнала via_dec (одно на вызов, строку и итог; события
		// и итог строки cond_lines – как без потока)
		k := traceViaKey{call, line, traceVText(v)}
		if !t.viaSeen[k] {
			t.viaSeen[k] = true
			t.event("decision", line, data, &t.viaDec)
		}
		return
	}
	if t.eng.Exact {
		// основание входов (по порядку in) и решения: самое слабое из известных входов – неизвестный вход ветку не
		// решил, раз она известна; без известных – по коду
		basis := make([]any, len(direct))
		how, best := "код", -1
		for i, x := range direct {
			b, ok := t.basis[Key2{x.Kind, x.Key}]
			if !ok {
				b = "неизвестно"
			}
			basis[i] = b
			if b != "неизвестно" {
				if j := slices.Index(traceBasis, b); j > best {
					best, how = j, b
				}
			}
		}
		data.Set("basis", basis)
		if _, ok := v.(bool); !ok {
			how = "неизвестно"
		}
		data.Set("how", how)
	}
	t.event("decision", line, data, nil)
}

// traceTokCmp – порядок кортежей Python: (вид, ключ) – строки; у меток потока (вызов) – номер.
func traceTokCmp(a, b Tok) int {
	if c := strings.Compare(a.Kind, b.Kind); c != 0 {
		return c
	}
	if c := strings.Compare(a.Key, b.Key); c != 0 {
		return c
	}
	switch {
	case a.N < b.N:
		return -1
	case a.N > b.N:
		return 1
	}
	return 0
}

func traceKeyCmp(a, b Key2) int {
	if c := strings.Compare(a[0], b[0]); c != 0 {
		return c
	}
	return strings.Compare(a[1], b[1])
}

// traceTokText – f"{k}:{x}" у метки (вид, ключ).
func traceTokText(t Tok) string {
	if t.Kind == Call && !t.In {
		return t.Kind + ":" + py.Str(t.N)
	}
	return t.Kind + ":" + t.Key
}

// Read – read; basis – основание значения (exact, input_basis): "" – None.
func (t *Trace) Read(kind, key, name string, v base.Value, basis string) {
	call := t.top()
	text := t.Value(v)
	t.last[Key2{kind, key}] = [2]string{name, text}
	if basis != "" {
		t.basis[Key2{kind, key}] = basis
	}
	k := traceReadKey{call, kind, key}
	if r, ok := t.reads.Get(k); ok {
		r.n++
	} else {
		t.reads.Set(k, &traceRead{name, 1, text})
	}
}

// Prop – prop: Свойство элемента формы; deps – входы условий, под которыми и из выражения которого оно поставлено
// (прямая связь, как aff_log журнала входов; с потоком данных – и входы, пришедшие через данные, меткой IN: from_in);
// text – значение словами, если его готовит вызывающий (параметры выбора).
func (t *Trace) Prop(element, prop string, v base.Value, line int, deps *Set[Tok], text OptStr) {
	if t.Flow != nil {
		t.Flow.tprop(element, prop, v, line, deps, text)
		return
	}
	t.prop0(element, prop, v, line, deps, text)
}

func (t *Trace) prop0(element, prop string, v base.Value, line int, deps *Set[Tok], text OptStr) {
	direct := map[Tok]bool{}
	var in []string
	for _, d := range deps.Items() {
		if !d.In && !direct[d] {
			direct[d] = true
			in = append(in, traceTokText(d))
		}
	}
	slices.Sort(in)
	vt := text.V
	if !text.Ok {
		vt = t.Value(v)
	}
	data := NewDict("el", element, "p", prop, "v", vt, "in", traceStrs(in))
	var flows []string
	fseen := map[Tok]bool{}
	for _, d := range deps.Items() {
		k := Tok{Kind: d.Kind, Key: d.Key}
		if d.In && !direct[k] && !fseen[k] {
			fseen[k] = true
			flows = append(flows, traceTokText(k))
		}
	}
	if len(flows) > 0 {
		slices.Sort(flows)
		data.Set("from_in", traceStrs(flows))
	}
	t.event("prop", line, data, nil)
}

// ChoiceText – choice_text: Что можно выбрать в поле – словами: параметры и связи параметров выбора – именами
// («Отбор.Склад»), ограничение типа – типами.
func (t *Trace) ChoiceText(v base.Value, st *base.State) string {
	if c, ok := v.(*base.Coll); ok && (c.Kind == "array" || c.Kind == "farray") {
		b := st.R(c)
		var names []string
		if l := b.L(); l != nil {
			for _, x := range l.V {
				if xc, ok := x.(*base.Coll); ok {
					n, ok := t.names[xc.UID]
					if !ok {
						n = "?"
					}
					names = append(names, n)
				} else {
					names = append(names, t.Value(x))
				}
			}
		}
		if b.Partial != 0 {
			names = append(names, traceEllipsis)
		}
		if s := strings.Join(names, ", "); s != "" {
			return s
		}
		return "пусто"
	}
	if td, ok := v.(*base.TypeDesc); ok {
		if len(td.Names) == 0 {
			return "неизвестно"
		}
		s := strings.Join(td.Names[:min(8, len(td.Names))], ", ")
		if len(td.Names) > 8 {
			s += " " + traceEllipsis
		}
		return s
	}
	return t.Value(v)
}

// ChoiceNew – choice_new: Новый ПараметрВыбора или СвязьПараметраВыбора: имя – подпись в событии свойства элемента;
// под exact у параметра выбора (st не nil) – и значение: «Отбор.ТипНоменклатуры = Товар, Услуга» (чем отбирает,
// решает код).
func (t *Trace) ChoiceNew(c *base.Coll, vals []base.Value, st *base.State) {
	if len(vals) > 0 {
		if s, ok := vals[0].(string); ok {
			if st != nil && len(vals) > 1 {
				s += " = " + t.items(vals[1], st)
			}
			t.names[c.UID] = s
		}
	}
}

// items – значение словами, массив – значениями через запятую.
func (t *Trace) items(v base.Value, st *base.State) string {
	if c, ok := v.(*base.Coll); ok && (c.Kind == "array" || c.Kind == "farray") {
		b := st.R(c)
		var parts []string
		for _, x := range b.L().V {
			parts = append(parts, t.Value(x))
		}
		if b.Partial != 0 {
			parts = append(parts, traceEllipsis)
		}
		if s := strings.Join(parts, ", "); s != "" {
			return s
		}
		return "пусто"
	}
	return t.Value(v)
}

// ChoiceList – choice_list: Список выбора элемента меняет код (Добавить, Очистить, ЗагрузитьЗначения...) – событие prop
// "списоквыбора": how – действие, v – добавленное значение (представление, иначе значение).
func (t *Trace) ChoiceList(uid int64, key string, vals []base.Value) {
	if t.Flow != nil {
		t.Flow.tlist(uid, key, vals)
		return
	}
	t.choiceList0(uid, key, vals)
}

func (t *Trace) choiceList0(uid int64, key string, vals []base.Value) {
	el, ok := t.Lists[uid]
	how, ok2 := traceListOps[key]
	if !ok || !ok2 {
		return
	}
	a := vals
	if how == "Вставить" {
		a = vals[min(1, len(vals)):]
	}
	var v any
	if (how == "Добавить" || how == "Вставить") && len(a) > 0 {
		if s, ok := traceAt(a, 1).(string); ok && len(a) > 1 && s != "" {
			v = s
		} else {
			v = t.Value(a[0])
		}
	}
	t.event("prop", t.eng.CurLine, NewDict("el", el, "p", "списоквыбора", "v", v, "how", how, "in", []any{}), nil)
}

// traceAt – xs[i] или nil, если элемента нет.
func traceAt(xs []base.Value, i int) base.Value {
	if i < len(xs) {
		return xs[i]
	}
	return nil
}

// Row – row: Строки табличной части объекта: поле строки (how "=", field – колонка, v – значение) или действие со
// строками (Добавить, Очистить, Загрузить; у ЗаполнитьЗначения и ЗагрузитьКолонку – колонка).
// line 0 – None.
func (t *Trace) Row(tab, field string, v base.Value, how string, line int) {
	var vt any
	if v != base.Missing {
		vt = t.Value(v)
	}
	t.event("row", t.curLine(line), NewDict("tab", tab, "field", field, "how", how, "v", vt), nil)
}

// TableOp – table_op: Метод табличной части объекта (Объект.Товары.Добавить()...): действие, которое меняет строки, –
// событие row.
func (t *Trace) TableOp(tab, key string, vals []base.Value) {
	if t.Flow != nil {
		t.Flow.ttable(tab, key, vals)
		return
	}
	t.tableOp0(tab, key, vals)
}

func (t *Trace) tableOp0(tab, key string, vals []base.Value) {
	how, ok := traceTableOps[key]
	switch {
	case !ok:
	case how == "ЗаполнитьЗначения":
		cols, _ := traceAt(vals, 1).(string)
		var v base.Value = base.U
		if len(vals) > 0 {
			v = vals[0]
		}
		for _, c := range strings.Split(cols, ",") { // без колонок – все колонки
			t.Row(tab, py.Strip(c), v, how, 0)
		}
	case how == "ЗагрузитьКолонку":
		col, _ := traceAt(vals, 1).(string)
		t.Row(tab, col, base.Missing, how, 0)
	default:
		t.Row(tab, "", base.Missing, how, 0)
	}
}

// Add – add: Код добавил форме реквизит (ИзменитьРеквизиты) или элемент (Элементы.Добавить).
// info – **info Python.
func (t *Trace) Add(what, name string, info *Dict) {
	data := NewDict("what", what, "name", name)
	for k, x := range info.All() {
		if truthy(x) {
			data.Set(k, x)
		}
	}
	t.event("add", t.eng.CurLine, data, nil)
}

// Assign – assign.
func (t *Trace) Assign(where, name string, v base.Value) {
	if t.Flow != nil {
		t.Flow.tassign(where, name, v)
		return
	}
	t.assign0(where, name, v)
}

func (t *Trace) assign0(where, name string, v base.Value) {
	d := NewDict("of", where, "name", name, "v", t.Value(v))
	if base.Ext && where == "форма" && t.eng.extShown(name) {
		d.Set("shown", true) // (base.Ext) реквизит в поле формы – видит пользователь (ext_form_shown.go)
	}
	if vt, _ := d.Get("v"); t.eng.Exact && (vt == "неизвестно" || vt == "заполнено") {
		// значение не вычислено (или ссылка без представления): чем его считает код – оператор присваивания
		d.Set("src", t.stmt(t.eng.CurLine, traceStmtLines))
	}
	t.event("attr", t.eng.CurLine, d, nil)
}

// Message – message: сообщение пользователю; note – пояснение оповещения (ПоказатьОповещениеПользователя: под
// заголовком; "" – None).
// line 0 – None.
func (t *Trace) Message(how string, text base.Value, field OptStr, line int, note string) {
	if t.Flow != nil {
		t.Flow.tmessage(how, text, field, line, note)
		return
	}
	t.message0(how, text, field, line, note)
}

func (t *Trace) message0(how string, text base.Value, field OptStr, line int, note string) {
	var s, f any
	if x, ok := text.(string); ok {
		s = x
	}
	if field.Ok {
		f = field.V
	}
	d := NewDict("how", how, "text", s, "field", f)
	if note != "" {
		d.Set("note", note)
	}
	t.event("message", t.curLine(line), d, nil)
}

// Raise – raise_: Исключение (ВызватьИсключение или ошибка платформы); maybe – может случиться при некоторых данных
// (индекс за неизвестными строками), путь идёт дальше; внутри Попытка – caught (обработчик исключения исполнитель не
// исполняет).
func (t *Trace) Raise(text OptStr, line int, maybe bool) {
	if t.Flow != nil {
		if maybe {
			// обёртка потока данных – traise(text, line): ключевого maybe у неё нет (PYBUGS.md)
			py.Throw("TypeError", "Flow._install.<locals>.traise() got an unexpected keyword argument 'maybe'")
		}
		t.Flow.traise(text, line)
		return
	}
	t.raise0(text, line)
	if maybe {
		t.Events[len(t.Events)-1].Maybe = 1
	}
}

func (t *Trace) raise0(text OptStr, line int) {
	var s any
	if text.Ok {
		s = text.V
	}
	d := NewDict("text", s)
	if t.eng.Tries != 0 {
		d.Set("caught", true)
	}
	t.event("raise", line, d, nil)
}

// Cancel – cancel.
func (t *Trace) Cancel(how string) {
	t.event("cancel", t.eng.CurLine, NewDict("how", how), nil)
}

// Dynamic – dynamic.
func (t *Trace) Dynamic(how string, line int) {
	t.event("frontier", line, NewDict("why", how+": код строкой не исполняется"), nil)
}

// Frontier – frontier.
func (t *Trace) Frontier(why string) {
	t.event("frontier", t.eng.CurLine, NewDict("why", why), nil)
}

// Query – query.
func (t *Trace) Query(text base.Value, params *py.Dict[string, base.Value], line int) {
	var txt, tables any
	if s, ok := text.(string); ok {
		var ts []string
		for _, m := range traceTables.FindIter(s) {
			if g := m.Group(1); !slices.Contains(ts, g) {
				ts = append(ts, g)
			}
		}
		slices.Sort(ts)
		tables, txt = traceStrs(ts), t.text(s)
	}
	keys := slices.Clone(params.Keys())
	slices.Sort(keys)
	ps := NewDict()
	for _, k := range keys {
		v, _ := params.Get(k)
		ps.Set(k, t.Value(v))
	}
	t.event("query", line, NewDict("text", txt, "tables", tables, "params", ps), nil)
}

// OpenForm – open_form.
func (t *Trace) OpenForm(name OptStr) {
	var n any
	if name.Ok {
		n = name.V
	}
	t.event("open_form", t.eng.CurLine, NewDict("form", n), nil)
}

// stageUnknown – этапы под текущим, у которых Отказ решают неизвестные данные.
func (t *Trace) stageUnknown() []*Dict {
	var out []*Dict
	for _, s := range t.Stages {
		p := dictGet(s, "parent")
		same := p == nil && !t.stageNow.Ok || p != nil && t.stageNow.Ok && p == any(t.stageNow.V)
		if !same {
			continue
		}
		if o, ok := dictGet(s, "outcome").(*Dict); ok && dictGet(o, "Отказ") == any("неизвестно") {
			out = append(out, s)
		}
	}
	return out
}

// Write – write: Итог записи объекта: записан, нет (почему) или неизвестно – Отказ событий записи решают неизвестные
// данные; posting – у «Записать» проводимого документа: что 1С проверит при проведении (Engine.posting_check);
// checked – у справочника и другого объекта, который проверяется при записи: что 1С проверила (write_check).
// posting, checked nil – None.
func (t *Trace) Write(what string, ok bool, why string, posting, checked any) {
	var written any = ok
	if ok {
		if unk := t.stageUnknown(); len(unk) > 0 {
			parts := make([]string, len(unk))
			for i, s := range unk {
				parts[i] = dictGet(s, "name").(string) + " (" + dictGet(s, "kind").(string) + ")"
			}
			written, why = nil, "Отказ решают неизвестные данные: "+strings.Join(parts, ", ")
		}
	}
	data := NewDict("what", what, "written", written, "why", why)
	if posting != nil {
		data.Set("posting", posting)
	}
	if checked != nil {
		data.Set("checked", checked)
	}
	t.event("write", t.eng.CurLine, data, nil)
}

// Note – note.
func (t *Trace) Note(text string) {
	t.event("note", t.eng.CurLine, NewDict("text", py.Slice(text, 0, 500)), nil)
}

// Assume – assume: Допущение исполнителя (Engine.assume_cond): условие, которое данные не решили, – исход v.
func (t *Trace) Assume(key, kind string, v base.Value, line int) {
	t.event("assume", line, NewDict("key", key, "kind", kind, "v", v), nil)
}

// ---------- выгрузка ----------

// Export – export: Журнал словарём для JSON (docs/journal.md): вызовы – столбцами (calls[столбец][номер вызова]).
func (t *Trace) Export() *Dict {
	if t.Flow != nil {
		return t.Flow.export()
	}
	return t.export0()
}

func traceInts[T int | int32](xs []T) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = traceBox(int(x))
	}
	return out
}

func traceEvents(evs []Event) []any {
	out := make([]any, len(evs))
	for i, ev := range evs {
		out[i] = ev.export()
	}
	return out
}

func (t *Trace) export0() *Dict {
	// столбцы – части одного среза (место – ровно n: append копирует)
	n := t.c.n
	cells := make([]any, 10*n)
	i := 0
	for _, ch := range t.c.ch {
		for k := range ch {
			c := &ch[k]
			cells[i], cells[n+i], cells[2*n+i] = traceBox(int(c.proc)), traceBox(int(c.parent)), traceBox(int(c.line))
			cells[3*n+i], cells[4*n+i], cells[5*n+i] = traceBox(int(c.stage)), traceBox(int(c.maybe)), traceBox(int(c.status))
			cells[6*n+i], cells[7*n+i] = traceBox(c.steps), traceBox(int(c.condTrue))
			cells[8*n+i], cells[9*n+i] = traceBox(int(c.condFalse)), traceBox(int(c.condUnknown))
			i++
		}
	}
	col := func(j int) []any { return cells[j*n : (j+1)*n : (j+1)*n] }
	calls := NewDict("proc", col(0), "parent", col(1), "line", col(2), "stage", col(3), "maybe", col(4),
		"status", col(5), "steps", col(6), "cond_true", col(7), "cond_false", col(8), "cond_unknown", col(9))
	notRun := NewDict()
	for _, kv := range traceNotRun {
		notRun.Set(kv[0], kv[1])
	}
	stages := make([]any, len(t.Stages))
	for i, s := range t.Stages {
		stages[i] = s
	}
	condLines := make([]any, t.condLines.n)
	cells = make([]any, 3*t.condLines.n) // строки – части одного среза (место – ровно три: append копирует)
	i = 0
	for _, ch := range t.condLines.ch {
		for _, x := range ch {
			e := cells[3*i : 3*i+3 : 3*i+3]
			e[0], e[1], e[2] = traceBox(int(x.call)), traceBox(int(x.line)), traceBox(int(x.m))
			condLines[i] = e
			i++
		}
	}
	reads := []any{}
	for k, r := range t.reads.All() {
		reads = append(reads, []any{k.call, k.kind, k.key, r.name, r.n, r.v})
	}
	out := NewDict("version", traceVersion, "modules", t.modules, "procs", t.procs, "stages", stages,
		"calls", calls, "status", traceStrs(traceStatus), "not_run", notRun, "events", traceEvents(t.Events),
		"conds_outside", traceInts(t.free[:]), "cond_lines", condLines, "via_dec", traceEvents(t.viaDec),
		"reads", reads, "texts", t.texts)
	if t.Cells != nil {
		out.Set("cells", t.Cells.Export())
	}
	return out
}

// события формы и объекта – как их называет 1С (этап журнала)
var Stages = map[string]string{
	"OnReadAtServer": "ПриЧтенииНаСервере", "OnCreateAtServer": "ПриСозданииНаСервере", "OnOpen": "ПриОткрытии",
	"BeforeWrite": "ПередЗаписью", "FillCheckProcessingAtServer": "ОбработкаПроверкиЗаполненияНаСервере",
	"BeforeWriteAtServer": "ПередЗаписьюНаСервере", "OnWriteAtServer": "ПриЗаписиНаСервере",
	"AfterWriteAtServer": "ПослеЗаписиНаСервере", "AfterWrite": "ПослеЗаписи",
	"обработказаполнения": "ОбработкаЗаполнения", "fillingprocessing": "ОбработкаЗаполнения",
	"обработкапроверкизаполнения": "ОбработкаПроверкиЗаполнения", "fillcheckprocessing": "ОбработкаПроверкиЗаполнения",
	"передзаписью": "ПередЗаписью", "beforewrite": "ПередЗаписью", "призаписи": "ПриЗаписи", "onwrite": "ПриЗаписи",
	"обработкапроведения": "ОбработкаПроведения", "posting": "ОбработкаПроведения",
	"обработкаудаленияпроведения": "ОбработкаУдаленияПроведения", "undoposting": "ОбработкаУдаленияПроведения"}

// процедуры платформы, которые показывают сообщение пользователю (вызов в журнал – результатом «сообщение»)
var Messages = map[string]string{"сообщить": "Сообщить", "message": "Сообщить",
	"показатьпредупреждение": "ПоказатьПредупреждение", "showmessagebox": "ПоказатьПредупреждение",
	"предупреждение": "Предупреждение", "domessagebox": "Предупреждение",
	"показатьоповещениепользователя": "ПоказатьОповещениеПользователя",
	"showusernotification": "ПоказатьОповещениеПользователя", "показатьвопрос": "ПоказатьВопрос",
	"showquerybox": "ПоказатьВопрос", "записьжурналарегистрации": "ЗаписьЖурналаРегистрации",
	"writelogevent": "ЗаписьЖурналаРегистрации"}

// свойства формы, которые код присваивает как переменные модуля формы (ЭтаФорма.Заголовок = ...)
var FormProps = map[string]string{"заголовок": "Заголовок", "толькопросмотр": "ТолькоПросмотр",
	"автозаголовок": "АвтоЗаголовок", "модифицированность": "Модифицированность",
	"ключтекущеговарианта": "КлючТекущегоВарианта", "ключназначенияиспользования": "КлючНазначенияИспользования"}

// что можно выбрать в поле: свойства элемента формы, которые журнал пишет событием prop, как видимость
var ChoiceProps = map[string]string{"параметрывыбора": "параметрывыбора", "choiceparameters": "параметрывыбора",
	"связипараметроввыбора": "связипараметроввыбора", "choiceparameterlinks": "связипараметроввыбора",
	"ограничениетипа": "ограничениетипа", "typerestriction": "ограничениетипа"}

// параметр и связь параметра выбора (Новый ...): имя – подпись значения в событии
var ChoiceNew = map[string]bool{"параметрвыбора": true, "choiceparameter": true, "связьпараметравыбора": true,
	"choiceparameterlink": true}

// вызов, который исполнитель не исполняет: код строкой
var Dynamic = map[string]string{"выполнить": "Выполнить", "execute": "Выполнить", "вычислить": "Вычислить",
	"eval": "Вычислить"}

// TraceOnly – Engine.journal при заполнении нового объекта с журналом этапов (JournalTraceOnly).
const TraceOnly = "этапы"
