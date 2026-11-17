// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
package base

import (
	"math"
	"math/big"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// ---------- исполнение: исключения-управление ----------
// Исключения Python, которыми исполнитель управляет ходом (не ошибки), – panic со значением своего типа; ловит их
// recover там же, где Python ловит исключение (docs/interpreter.md, «Исключения-управление»). Error() – str(e),
// PyType() – type(e).__name__: там, где Python ловит Exception целиком (formcode.run – «код формы не исполнен: Тип:
// текст»), их видно так же, как исключения Python (*py.Exc).

// Raise – _Raise: исключение платформы в выражении (метод объекта не обнаружен): путь обрывается, как у
// ВызватьИсключение. What – str(e). Refused – _Refused (подкласс _Raise): обработчик записи (cut_refused) –
// вложенная процедура, которой передан Отказ, отказала на всех путях: путь вызывающего тоже оборван (запись не идёт),
// а не исключение.
type Raise struct {
	What    string
	Refused bool
}

// Budget – _Budget: вызов другого модуля превысил свой бюджет работы вдвое: откат.
type Budget struct{}

// Restart – _Restart: вложенный вызов другого модуля (без копии пути) превысил свой бюджет вдвое: исполнение формы
// повторяется, этот вызов на повторе не исполняется (Engine.over).
type Restart struct{}

// NotKnown – _NotKnown: запрос не исполняется по строкам: источник или условие неизвестны (Engine.q_rows_exec).
// What – e.args[0] ("" – без аргументов).
type NotKnown struct{ What string }

// Unk – _Unk: подстановка СтрШаблон не строкой (локальное, ловит Template).
type Unk struct{}

func (e *Raise) Error() string { return e.What }
func (e *Raise) PyType() string {
	if e.Refused {
		return "_Refused"
	}
	return "_Raise"
}
func (*Budget) Error() string     { return "" }
func (*Budget) PyType() string    { return "_Budget" }
func (*Restart) Error() string    { return "" }
func (*Restart) PyType() string   { return "_Restart" }
func (e *NotKnown) Error() string { return e.What }
func (*NotKnown) PyType() string  { return "_NotKnown" }
func (*Unk) Error() string        { return "" }
func (*Unk) PyType() string       { return "_Unk" }

// PyErr – исключение Python в Go: *py.Exc (исключения Python, которые порт бросает там же) и исключения-управление.
type PyErr interface {
	error
	PyType() string
}

// CatchAny – f(); исключение Python любого вида (except Exception) – результат; прочие panic Go идут дальше.
func CatchAny(f func()) (err PyErr) {
	defer func() {
		if r := recover(); r != nil {
			switch e := r.(type) {
			case *py.Exc:
				err = excErr{e}
			case PyErr:
				err = e
			default:
				panic(r)
			}
		}
	}()
	f()
	return nil
}

type excErr struct{ e *py.Exc }

func (x excErr) Error() string  { return x.e.Msg }
func (x excErr) PyType() string { return x.e.Type }

// Rethrow – бросить пойманное CatchAny дальше тем же значением (у *py.Exc – им самим).
func Rethrow(err PyErr) {
	if x, ok := err.(excErr); ok {
		panic(x.e)
	}
	panic(err)
}

// ---------- контекст модуля ----------

// Layer – слой перехватов процедуры одним расширением: Ext – номер текста модуля (конфигурация, затем расширения в
// порядке применения), «перед», «после» (по порядку процедур), «вместо», «изменение и контроль» (rt.runLayer).
type Layer struct {
	Ext             int
	Before, After   []*bsl.Proc
	Instead, Change *bsl.Proc
}

// ModuleText – текст модуля и его происхождение (основной модуль – первым, за ним расширения).
type ModuleText struct{ Origin, Text string }

// ModuleCtx – модуль, в котором исполняется код: процедуры с перехватами расширений и то, как в нём разрешаются
// имена. Kind: form – реквизиты формы, Элементы, Параметры; object – реквизиты объекта по имени, ЭтотОбъект;
// manager и common – без состояния. Procs, Chain, Vars, VarDirs – общие у контекстов одних и тех же текстов (разобраны
// один раз на процесс): не менять, срез модуля – новый контекст с копией.
type ModuleCtx struct {
	Kind, Name, Type string
	// Obj – имя объекта модуля объекта или менеджера (ПолучитьМакет без объекта); "" – None
	Obj   string
	Procs *py.Dict[string, *bsl.Proc]
	// Chain – перехваты расширений: процедура → слои по расширениям в порядке применения
	Chain *py.Dict[string, []*Layer]
	// Vars – переменные модуля (Перем) всех текстов: порядок объявления (основная конфигурация, затем расширения),
	// повтор – на месте первого; Has – поиск. В Python – set: порядок обхода – хеши строк (conform/PYBUGS.md).
	Vars *py.Dict[string, bool]
	// VarDirs – переменная модуля → директива компиляции над Перем (модуль формы: видимость)
	VarDirs map[string]string
	// Texts – только Go (проверка компиляции, rt/ext_compile_vars.go): тексты модуля – Перем в несколько строк
	Texts []ModuleText
}

// ctxParts – части ModuleCtx, которые зависят только от разобранных модулей.
type ctxParts struct {
	procs   *py.Dict[string, *bsl.Proc]
	chain   *py.Dict[string, []*Layer]
	vars    *py.Dict[string, bool]
	varDirs map[string]string
}

// ctxKey – модули текстов по порядку (bsl.Module – один на процесс для текста, происхождения и флага exec).
type ctxKey [4]*bsl.Module

var (
	ctxMu    sync.Mutex
	ctxCache = map[ctxKey]*ctxParts{} // части контекста по модулям: Python собирает их на каждый ModuleCtx заново
)

// DropCaches – забыть части контекстов модулей и итоги QueryColumns и НСтр (вместе с bsl.DropCaches: части держат
// разобранные модули). Для долгого процесса между прогонами.
func DropCaches() {
	ctxMu.Lock()
	ctxCache = map[ctxKey]*ctxParts{}
	ctxMu.Unlock()
	qcMemo.Clear()
	qcMemoN.Store(0)
	nstrMemo.Clear()
	nstrMemoN.Store(0)
}

// NewModuleCtx – ModuleCtx(kind, name, texts, type_): модули – из кеша процесса (bsl.ModuleOf); exec – Mech.Exec
// прогона (разбор «Выполнить Строка» без скобок). Контекст – новый (тождество – как у Python), части – общие.
func NewModuleCtx(kind, name string, texts []ModuleText, typ string, exec bool) *ModuleCtx {
	ms := make([]*bsl.Module, len(texts))
	for i, t := range texts {
		ms[i] = bsl.ModuleOf(t.Text, t.Origin, exec)
	}
	var key ctxKey
	cache := len(ms) <= len(key)
	var parts *ctxParts
	if cache {
		copy(key[:], ms)
		ctxMu.Lock()
		parts = ctxCache[key]
		ctxMu.Unlock()
	}
	if parts == nil {
		parts = newCtxParts(ms)
		if cache {
			ctxMu.Lock()
			ctxCache[key] = parts
			ctxMu.Unlock()
		}
	}
	return &ModuleCtx{Kind: kind, Name: name, Type: typ, Procs: parts.procs, Chain: parts.chain, Vars: parts.vars,
		VarDirs: parts.varDirs, Texts: texts}
}

func newCtxParts(ms []*bsl.Module) *ctxParts {
	c := &ctxParts{procs: py.NewDict[string, *bsl.Proc](), chain: py.NewDict[string, []*Layer](),
		vars: py.NewDict[string, bool](), varDirs: map[string]string{}}
	for i, m := range ms {
		for _, v := range m.Vars {
			c.vars.SetDefault(v, true)
		}
		for k, d := range m.VarDirs {
			if _, ok := c.varDirs[k]; !ok {
				c.varDirs[k] = d
			}
		}
		for _, p := range m.Procs {
			hook, arg := "", ""
			for _, a := range p.Annots {
				if h, ok := Hooks.Get(a.Key); ok && a.HasArg && a.Arg != "" {
					hook, arg = h, a.Arg
					break
				}
			}
			if i > 0 && hook != "" {
				key := py.Lower(arg)
				layers, _ := c.chain.Get(key)
				if len(layers) == 0 || layers[len(layers)-1].Ext != i {
					layers = append(layers, &Layer{Ext: i, Before: []*bsl.Proc{}, After: []*bsl.Proc{}})
					c.chain.Set(key, layers)
				}
				ch := layers[len(layers)-1]
				switch hook {
				case "before":
					ch.Before = append(ch.Before, p)
				case "after":
					ch.After = append(ch.After, p)
				case "instead":
					ch.Instead = p
				case "change":
					ch.Change = p
				}
			}
			if !c.procs.Has(p.Key) {
				c.procs.Set(p.Key, p)
			}
		}
	}
	return c
}

// Has – есть ли процедура key (exported – только экспортная) или перехват её расширением.
func (c *ModuleCtx) Has(key string, exported bool) bool {
	p, _ := c.Procs.Get(key)
	return p != nil && (p.Export() || !exported) || c.Chain.Has(key)
}

// Var – ключ переменной модуля объекта в данных пути (st.mod); false – не переменная модуля.
func (c *ModuleCtx) Var(key string) (string, bool) {
	if c.Vars.Has(key) {
		return "\x00" + c.Name + ":" + key, true
	}
	return "", false
}

// VarHidden – модуль формы: переменная модуля key не видна в процедуре proc по директивам компиляции – клиентская
// в серверной процедуре, серверная (или без директивы) в клиентской, любая – в процедуре без контекста формы. Там
// одноимённое имя – локальная переменная.
func (c *ModuleCtx) VarHidden(key string, proc *bsl.Proc) bool {
	d, ok := c.VarDirs[key]
	if c.Kind != "form" || !ok || proc == nil {
		return false
	}
	side, ok := bsl.Directives[d]
	if !ok {
		side = "server"
	}
	where := "server"
	for _, a := range proc.Annots {
		if w, ok := bsl.Directives[a.Key]; ok {
			where = w
			break
		}
	}
	return where == "nocontext" || where != "both" && where != side
}

// ---------- колонки запроса ----------

var (
	QEnd = pyre.MustCompile(`(?:ИЗ|FROM|ОБЪЕДИНИТЬ|UNION|ГДЕ|WHERE|СГРУППИРОВАТЬ|GROUP|УПОРЯДОЧИТЬ|ORDER|ИМЕЮЩИЕ|HAVING|`+
		`ПОМЕСТИТЬ|INTO|ИНДЕКСИРОВАТЬ|INDEX|ДЛЯ|FOR|ИТОГИ|TOTALS)$`, pyre.I)
	QMods = pyre.MustCompile(`^\s*(?:(?:РАЗРЕШЕННЫЕ|ALLOWED|РАЗЛИЧНЫЕ|DISTINCT)\s+|(?:ПЕРВЫЕ|TOP)\s+\d+\s+)*`, pyre.I)

	qcComment = pyre.MustCompile(`//[^\n]*`, 0)
	qcSelect  = pyre.MustCompile(`\b(?:ВЫБРАТЬ|SELECT)\b`, pyre.I)
	qcInto    = pyre.MustCompile(`\b(?:ПОМЕСТИТЬ|INTO)\b`, pyre.I)
	qcTokens  = pyre.MustCompile(`"[^"]*"|[^\W\d][\w.]*|\d+|\S`, 0)
	qcAlias   = pyre.MustCompile(`(?:КАК|AS)\s+([^\W\d]\w*)$`, pyre.I)
	qcPath    = pyre.MustCompile(`[^\W\d][\w.]*`, 0)
)

// qcMemo – итог QueryColumns по тексту на процесс: чистая функция текста, а текст – почти всегда литерал кода, один и
// тот же в каждом прогоне (разбор регулярками на каждом Выполнить – 1,3% formcode). Сверх qcMemoMax байт не
// запоминается.
var (
	qcMemo  sync.Map // string → []string
	qcMemoN atomic.Int64
)

const qcMemoMax = 32 << 20

// QueryColumns – _query_columns: колонки результата запроса по его тексту (ЗаполнитьЗначенияСвойств из выборки):
// последний запрос пакета без ПОМЕСТИТЬ, поля до ИЗ – псевдоним (КАК) или последняя часть пути; не разобрать –
// nil. → имена в нижнем регистре; срез общий (из памяти процесса) – не менять.
func QueryColumns(v Value) []string {
	text, ok := v.(string)
	if !ok {
		return nil
	}
	if c, ok := qcMemo.Load(text); ok {
		return c.([]string)
	}
	if qcMemoN.Load() >= qcMemoMax {
		return queryColumns(text)
	}
	k := strings.Clone(text) // текст – бывает срезом текста модуля: память не держит его целиком
	out := queryColumns(k)
	if _, had := qcMemo.LoadOrStore(k, out); !had {
		n := len(k)
		for _, c := range out {
			n += len(c)
		}
		qcMemoN.Add(int64(n))
	}
	return out
}

func queryColumns(text string) []string {
	text = qcComment.Sub("", text, 0)
	var queries []string
	for _, q := range strings.Split(text, ";") {
		if qcSelect.Search(q) != nil {
			queries = append(queries, q)
		}
	}
	q := ""
	for i := len(queries) - 1; i >= 0; i-- {
		if qcInto.Search(queries[i]) == nil {
			q = queries[i]
			break
		}
	}
	m := qcSelect.Search(q)
	if m == nil {
		return nil
	}
	var fields []string
	depth, cas, cur := 0, 0, ""
toks:
	for _, tok := range qcTokens.FindAll(q[m.End(0):]) {
		up := py.Upper(tok)
		switch {
		case tok == "(":
			depth++
		case tok == ")":
			depth--
		case up == "ВЫБОР" || up == "CASE":
			cas++
		case up == "КОНЕЦ" || up == "END":
			cas--
		case depth == 0 && cas == 0 && tok == ",":
			fields = append(fields, cur)
			cur = ""
			continue
		case depth == 0 && cas == 0 && QEnd.Match(tok) != nil:
			break toks
		}
		cur += " " + tok
	}
	fields = append(fields, cur)
	var out []string
	for i, f := range fields {
		if i == 0 {
			f = QMods.Sub("", f, 0)
		}
		f = py.Strip(f)
		if a := qcAlias.Search(f); a != nil {
			out = append(out, py.Lower(a.Group(1)))
		} else if qcPath.FullMatch(f) != nil {
			parts := strings.Split(f, ".")
			out = append(out, py.Lower(parts[len(parts)-1]))
		} else {
			return nil
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ---------- помощники исполнения ----------

// PropsOfRec – _props_of: свойства записи элемента, созданного кодом, для Form.xml (formxml.apply_tree).
func PropsOfRec(rec *py.Dict[string, Value]) *py.Dict[string, Value] {
	out := py.NewDict[string, Value]()
	for p, x := range rec.All() {
		if strings.HasPrefix(p, "p:") {
			if v := PlainProp(x); v != nil {
				out.Set(p[2:], v)
			}
		}
	}
	return out
}

// Unknown – _unknown: значение неизвестно целиком: U или объект неизвестного вида.
func Unknown(v Value) bool {
	if v == U {
		return true
	}
	c, ok := v.(*Coll)
	return ok && c.Kind == "?"
}

// GroupKey – _group_key: значение, по которому группируют строки (Свернуть): известное и сравнимое по значению.
func GroupKey(x Value) bool {
	switch y := x.(type) {
	case nil, string, bool, int64, *big.Int, TInt, float64, TFloat, *Date, *TypeV, *SysVal, *TypeDesc, *DcsField, *Uid:
		return true
	case *Ref:
		return y.Kind != "filled" || Ext && y.Name != ""
	case *Item:
		return y.Key != ""
	}
	return false
}

// KnownKey – _known_key: УникальныйИдентификатор – тоже ключ соответствия (БСП: учёт фоновых заданий по
// идентификатору в параметре сеанса).
func KnownKey(k Value) bool {
	switch y := k.(type) {
	case string, bool, int64, *big.Int, TInt, float64, TFloat, *Date, *Ref, *TypeV, *SysVal, *Uid:
		return true
	case *Item:
		return y.Key != ""
	}
	return false
}

// JsonValue – _json_value: значение из профиля (JSON, canon.Parse): объект – фиксированное соответствие (другие
// ключи неизвестны), массив – фиксированный массив, «заполнено» по типу ({"\x00filled": типы}) – заполненное
// значение, остальное – как есть.
func (rt *Rt) JsonValue(x any) Value {
	switch y := x.(type) {
	case canon.Obj:
		if f, ok := y.Get("\x00filled"); ok {
			var ts []string
			if l, ok := f.([]any); ok {
				for _, t := range l {
					s, _ := t.(string)
					ts = append(ts, s)
				}
			}
			got := FilledValue(ts)
			if got == U {
				return &Some{Kind: "any"}
			}
			return got
		}
		m := NewVMap()
		for _, kv := range y {
			m.Set(kv.K, rt.JsonValue(kv.V))
		}
		return rt.NewColl("fmap", m, 1, false)
	case []any:
		l := make([]Value, 0, len(y))
		for _, v := range y {
			l = append(l, rt.JsonValue(v))
		}
		return rt.NewColl("farray", &List{l}, 0, false)
	case nil, bool, string:
		return x
	case int64, *big.Int, float64:
		return Norm(x)
	case *Ref, *Some:
		if Ext { // (base.Ext) значение базы клиента уже по типу параметра сеанса – flows/ext_base_data.go
			return x
		}
	}
	return U
}

// Loose – _loose: значение из данных сценария без известного типа (константа, параметр открытия): булево и число –
// по виду, «заполнено» – заполнено неизвестным значением, пусто – Неопределено, иначе строка.
func Loose(x Value) Value {
	switch x.(type) {
	case nil, bool, int64, *big.Int, TInt, float64, TFloat:
		return x
	case *Ref, *Some:
		if Ext { // (base.Ext) значение базы клиента уже по типу константы – flows/ext_base_data.go
			return x
		}
	}
	s := py.Strip(canon.PyStr(x))
	low := py.Lower(s)
	switch low {
	case "", "неопределено", "undefined":
		return nil
	case "заполнено", "filled":
		return &Some{Kind: "any"}
	}
	if b, ok := AsBool(s).(bool); ok && low != "0" && low != "1" {
		return b
	}
	var out Value
	if err := py.Catch(func() {
		out = Norm(py.ParseFloat(strings.ReplaceAll(strings.ReplaceAll(s, ",", "."), " ", "")))
	}); err != nil {
		if err.Type != "ValueError" {
			panic(err)
		}
		return s
	}
	return out
}

// SrcKey – _src_key: источник данных примера → «Справочник.Имя[.ТабличнаяЧасть].Поле[Измерение=Значение,...]».
func SrcKey(kind, obj, sub, attr string, qual [][2]string) string {
	s := Get(RuKinds, kind, kind) + "." + obj
	if sub != "" {
		s += "." + sub
	}
	if attr != "" {
		s += "." + attr
	}
	if len(qual) > 0 {
		q := make([]string, len(qual))
		for i, x := range qual {
			q[i] = x[0] + "=" + x[1]
		}
		s += "[" + strings.Join(q, ",") + "]"
	}
	return s
}

// QualSplit – _QUAL_SPLIT.
var QualSplit = pyre.MustCompile(`,(?=\w+=)`, 0)

// SrcCanon – _src_canon: ключ источника без порядка условий отбора: «...[Б=2,А=1]#5» → «...[А=1,Б=2]#5».
func SrcCanon(key string) string {
	i, j := strings.Index(key, "["), strings.LastIndex(key, "]")
	if i < 0 || j < i {
		return key
	}
	parts := QualSplit.Split(key[i+1:j], 0)
	slices.Sort(parts)
	return key[:i+1] + strings.Join(parts, ",") + key[j:]
}

// AsBool – _as_bool.
func AsBool(x Value) Value {
	if b, ok := x.(bool); ok {
		return b
	}
	if Num(x) {
		return !IsZero(x)
	}
	s, ok := x.(string)
	if !ok {
		return U
	}
	switch py.Lower(py.Strip(s)) {
	case "1", "да", "истина", "true", "вкл", "on", "yes":
		return true
	case "0", "нет", "ложь", "false", "выкл", "off", "no":
		return false
	}
	return U
}

var predefPrefix = dictS("перечисление", "перечислениессылка", "enum", "перечислениессылка", "справочник",
	"справочникссылка", "catalog", "справочникссылка", "планвидовхарактеристик", "планвидовхарактеристикссылка",
	"chartofcharacteristictypes", "планвидовхарактеристикссылка", "плансчетов", "плансчетовссылка",
	"chartofaccounts", "плансчетовссылка", "планвидоврасчета", "планвидоврасчетассылка",
	"chartofcalculationtypes", "планвидоврасчетассылка")

// Predefined – _predefined: ПредопределенноеЗначение("Перечисление.X.Y" | "Справочник.X.Y" | "....ПустаяСсылка").
func Predefined(s string) Value {
	parts := strings.Split(s, ".")
	pref, ok := predefPrefix.Get(py.Lower(py.Strip(parts[0])))
	if !ok || len(parts) < 3 {
		return U
	}
	t, n := pref+"."+py.Lower(py.Strip(parts[1])), py.Lower(py.Strip(parts[2]))
	if n == "пустаяссылка" || n == "emptyref" {
		return &Ref{Kind: "empty", Type: t}
	}
	kind := "predef"
	if pref == "перечислениессылка" {
		kind = "enum"
	}
	return &Ref{Kind: kind, Type: t, Name: n}
}

var uidText = pyre.MustCompile(`[0-9a-f-]{36}`, 0)

// ImplicitStr – _implicit_str: неявное приведение к строке в строковых функциях платформы: Неопределено – "",
// булево – Да/Нет, целое – число, ссылка – её представление, поле компоновки – его путь; остальное (даты,
// неизвестное) – не приводится (false).
func ImplicitStr(x Value) (string, bool) {
	switch y := x.(type) {
	case string:
		return y, true
	case nil:
		return "", true
	case *DcsField:
		return y.Path, true
	case bool:
		if y {
			return "Да", true
		}
		return "Нет", true
	case int64, *big.Int, TInt:
		if Lt(Abs(y), int64(1000)) {
			return NumStr(y), true
		}
	case *Ref:
		if y.Kind == "empty" {
			return "", true
		}
		s, ok := y.Pres.(string)
		return s, ok
	case *Uid:
		if uidText.FullMatch(y.V) != nil {
			return y.V, true // УникальныйИдентификатор – строкой
		}
	case *Bin:
		return y.Text(), true // ДвоичныеДанные – пары шестнадцатеричных цифр через пробел
	}
	return "", false
}

// StrArgs – _str_args: первые n аргументов – строки (неявное приведение); иначе nil.
func StrArgs(v []Value, n int) []string {
	out := make([]string, n)
	for i := range n {
		var x Value = U
		if i < len(v) {
			x = v[i]
		}
		s, ok := ImplicitStr(x)
		if !ok {
			return nil
		}
		out[i] = s
	}
	return out
}

var tplRe = pyre.MustCompile(`%%|%\((\d+)\)|%(\d)`, 0)

// StrTemplate – _template: СтрШаблон(Шаблон, Параметры...): %1...%9, %(N), %% – «%»; параметр не строкой – неизвестно.
func StrTemplate(e Engine, v []Value) Value {
	var t Value = U
	if len(v) > 0 {
		t = v[0]
	}
	s, ok := t.(string)
	if !ok {
		return U
	}
	params := make([]Value, 0, max(0, len(v)-1))
	for _, x := range v[min(1, len(v)):] {
		params = append(params, e.ToStr(x, nil))
	}
	var out string
	unk := false
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(*Unk); !ok {
					panic(r)
				}
				unk = true
			}
		}()
		out, _ = tplRe.SubFunc(s, func(m *pyre.Match) string {
			if m.Group(0) == "%%" {
				return "%"
			}
			d, ok := m.GroupOK(1)
			if !ok || d == "" {
				d = m.Group(2)
			}
			n, err := py.ParseInt(d)
			if err != nil {
				panic(err)
			}
			var x Value = ""
			// номер – только цифры (≥ 0); больше числа параметров, в том числе за пределом int64, – пустая строка
			if !n.IsInt64() || n.Int64() > int64(len(params)) {
				return ""
			}
			i := int(n.Int64()) - 1
			if i < 0 {
				if i+len(params) < 0 {
					py.Throw("IndexError", "list index out of range")
				}
				x = params[i+len(params)]
			} else if i < len(params) {
				x = params[i]
			}
			r, ok := x.(string)
			if !ok {
				panic(&Unk{})
			}
			return r
		}, 0)
	}()
	if unk {
		if Ext && extTplFilled(s) { // (base.Ext) текст шаблона известен – строка заполнена (ext_some_str.go)
			return &Some{Kind: "str"}
		}
		return U
	}
	return out
}

// Round – _round: Окр(Число, Разрядность): половина – от нуля.
func Round(x Value, n Value) Value {
	k := py.Pow(int64(10), Plain(n))
	a := py.Add(py.Mul(py.Abs(Plain(x)), k), 0.5)
	f := py.TrueDiv(py.FloorToInt(a), k)
	return Norm(math.Copysign(py.ToFloat(f), py.ToFloat(Plain(x))))
}
