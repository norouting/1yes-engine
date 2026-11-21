// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/formcode.py
package rt

import (
	"math/big"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Общие типы разделов: то, что ходит между разделами и наружу (forms, стенд). Тип, нужный только разделу, – в его
// файле.

// Dict – dict Python со строковыми ключами (записи журналов, ответы мастера, данные сценария, результат run):
// порядок вставки. Значения – как в Python: nil (None), bool, int64, float64, string, значения base, *Dict, []any.
type Dict = py.Dict[string, any]

// NewDict – {k1: v1, k2: v2, ...}.
func NewDict(kv ...any) *Dict {
	d := py.NewDict[string, any]()
	d.Grow(len(kv) / 2) // сразу нужного размера: словари событий журнала – на каждом шаге
	for i := 0; i+1 < len(kv); i += 2 {
		d.Set(kv[i].(string), kv[i+1])
	}
	return d
}

// Set – set Python. Обход – в порядке добавления: у Python порядок set – хеши, повторять его нельзя
// (docs/interpreter.md, раздел 12); где он доходит до результата – PYBUGS.md.
type Set[K comparable] struct{ d py.Dict[K, struct{}] }

// NewSet – set(xs).
func NewSet[K comparable](xs ...K) *Set[K] {
	s := &Set[K]{}
	for _, x := range xs {
		s.Add(x)
	}
	return s
}

// Add – s.add(x).
func (s *Set[K]) Add(x K) { s.d.Set(x, struct{}{}) }

// Has – x in s (nil – пустое).
func (s *Set[K]) Has(x K) bool { return s != nil && s.d.Has(x) }

// Discard – s.discard(x).
func (s *Set[K]) Discard(x K) {
	if s != nil {
		s.d.Delete(x)
	}
}

// Len – len(s) (nil – 0).
func (s *Set[K]) Len() int {
	if s == nil {
		return 0
	}
	return s.d.Len()
}

// Items – list(s): порядок добавления.
func (s *Set[K]) Items() []K {
	if s == nil {
		return nil
	}
	return s.d.Keys()
}

// Copy – set(s).
func (s *Set[K]) Copy() *Set[K] {
	if s == nil {
		return &Set[K]{}
	}
	return &Set[K]{*s.d.Copy()}
}

// OptInt – число или None (бюджеты, глубина обработчика).
type OptInt struct {
	V  int
	Ok bool
}

// SomeInt – OptInt с числом.
func SomeInt(v int) OptInt { return OptInt{v, true} }

// OptStr – строка или None (там, где пустая строка – тоже значение).
type OptStr struct {
	V  string
	Ok bool
}

// SomeStr – OptStr со строкой.
func SomeStr(v string) OptStr { return OptStr{v, true} }

// OptBool – True, False или None.
type OptBool struct {
	V, Ok bool
}

// Key2 – кортеж из двух строк: (тип ссылки, имя), (вид, ключ), (где, реквизит) ...
type Key2 = [2]string

// ModKey – ключ разобранных модулей (Engine.mods): (вид, тип, имя); модуль формы – ("form", "", "").
type ModKey = [3]string

// Tok – метка журналов входов (dep_log, cond_dep, rhs_dep, aff_log): кортеж Python. Вход формы – (вид, ключ):
// Kind, Key. Поток данных (rt/flow.py) добавляет (CALL, номер вызова) – Kind = flow.CALL, N; (ROW, табличная часть)
// – Kind = flow.ROW, Key; (IN, (вид, ключ)) – In, Kind и Key – вход.
type Tok struct {
	Kind, Key string
	N         int64
	In        bool
}

// Dep – запись dep_log: метка и «значение неизвестно» (развилка в неизвестном условии).
type Dep struct {
	T   Tok
	Unk bool
}

// Aff – запись aff_log: (вход, элемент): элемент получил свойство под условием или из выражения с этим входом.
type Aff struct {
	T   Tok
	Key string
	// Props – свойства, которые вход решает у элемента (links.go, при Links); nil – запись без пометки
	Props []string
}

// UnsureMark – unsure_at: (вызов журнала этапов, строка неизвестного условия, служебная проверка guard_if).
type UnsureMark struct {
	Call, Line int
	Guard      bool
}

// Change – изменение поля пользователем (changes): реквизит или элемент и значение, как в данных сценария.
type Change struct {
	Key   string
	Value any
}

// Mode – флаг Python, который бывает и строкой: "" – False, "true" – True, иначе – строка ("post", "all").
type Mode string

// JournalMode – Engine.journal: False, True или TRACE_ONLY («этапы»: при заполнении нового объекта – только журнал
// этапов).
type JournalMode int8

const (
	JournalOff JournalMode = iota
	JournalOn
	JournalTraceOnly
)

// Loader – loader(вид, тип, Имя) → [(откуда, текст)] модуля (source.Repo.module_texts); nil в ответе – None.
// Исключение источника – panic(*py.Exc), как у Python (formcode.run ловит KeyError и др.).
type Loader func(kind, typ, name string) []base.ModuleText

// PredefinedFn – predefined(вид, имя) → [(имя, наименование, типы)] предопределённых элементов; nil – None.
type PredefinedFn func(kind, name string) []source.Predef

// Meta – meta Python у Engine: метаданные объекта формы (load_meta + merge_meta) и то, что кладёт сборщик форм:
// meta["form"] – имя формы (Форма.ИмяФормы; "" – не передано), meta["attr_fo"] – опции реквизитов.
type Meta struct {
	*meta.Meta
	Form   string
	AttrFo *py.Dict[string, []string]
}

// Movements – movements у formcode.run: {"meta_of", "derived", "input", "const_types", "assume"} (или только meta_of).
type Movements struct {
	MetaOf     *MetaOf                    // nil – не функция
	Derived    []string                   // регистры-кеши, которые 1С считает сама
	Input      Mode                       // ввод пользователя: "" – нет, "true" – числа и даты, "all" – и ссылки
	ConstTypes func(name string) []string // nil – не функция
	Assume     *py.Dict[string, any]      // nil – не dict (режим допущений выключен)
	// Own – (base.Ext) документ базы целиком в данных прогона (engine repost – перепроведение записанного документа):
	// запросы проведения о нём читают данные прогона, как у нового, записанного прогоном (ссылка – Born)
	Own bool
	// Base – (base.Ext) данные базы прогона (engine repost --base): объекты по идентификатору и таблицы, ext_base_rows.go
	Base *BaseData
	// FoStore – (base.Ext) где хранится функциональная опция и с чем связаны параметры функциональных опций
	// (ext_fo_params.go); nil – не функция.
	FoStore *FoStore
	// RegRecs – (base.Ext) регистры движений документов конфигурации: {имя документа: «ВидRegister.Имя»}
	// (source.Repo.ExtRegisterRecords), документа без движений нет; nil – не прочитаны. Метаданные.Документы и
	// Движения любого документа в прогоне с данными базы: ext_meta_coll.go.
	RegRecs *py.Dict[string, []string]
}

// MayKey – ключ procs._MAY_CHANGE: (id(Proc), номер параметра).
type MayKey struct {
	Proc *bsl.Proc
	I    int
}

// RowKey – ключ procs._ROW_FIELDS: (id(Proc), номер параметра, вид).
type RowKey struct {
	Proc *bsl.Proc
	I    int
	Kind string
}

// AllRefsKey – ключ base._ALL_REFS: (коммит каталога или id(objs), len(objs), вид, тип ссылки); Catalog – nil,
// если есть коммит.
type AllRefsKey struct {
	Commit  string
	Catalog *source.Catalog
	N       int
	Kind    string
	Pref    string
}

// Shared – общее для повторов одного formcode.run (docs/interpreter.md, разделы 4 и 8): состояние base (в Python –
// процесс), вызовы вне бюджета (over) и разобранные модули (mods), кеши rt с историей процесса.
type Shared struct {
	Rt   *base.Rt
	Over *py.Dict[string, int] // вызов → бюджет, в который он не уложился
	Mods map[ModKey]*base.ModuleCtx
	// MayChange – procs._MAY_CHANGE: (меняет содержимое, переприсваивает по ссылке, возвращает).
	MayChange map[MayKey][3]bool
	// RowFields – procs._ROW_FIELDS: поля строк (nil – None).
	RowFields map[RowKey]*Set[string]
	// AllRefs – base._ALL_REFS: ТипВсеСсылки() по каталогу.
	AllRefs map[AllRefsKey]*base.TypeDesc
	// History – памятка истории базы примера (base_history; Python – mods[_HISTORY_MEMO]): на один run, общая для
	// повторов; nil – нет
	History *historyMemo
}

// NewShared – новый прогон: base с нуля, кеши пустые.
func NewShared() *Shared {
	return &Shared{Rt: base.NewRt(), Over: py.NewDict[string, int](), Mods: map[ModKey]*base.ModuleCtx{},
		MayChange: map[MayKey][3]bool{}, RowFields: map[RowKey]*Set[string]{}, AllRefs: map[AllRefsKey]*base.TypeDesc{}}
}

// Kept – _Kept (calls.kept_args): номера параметров вызова неизвестной процедуры, значения которых остаются
// известными, и откуда это известно – модуль и ключ процедуры.
type Kept struct {
	I   *Set[int]
	Ctx *base.ModuleCtx
	Key string
	// Rebind – rebind у unknown_call: номера аргументов, которые вызов может только переприсвоить (ReboundArgs);
	// nil – пусто
	Rebind *Set[int]
}

// CaRow – ca_row: строка таблицы, для которой проверяется условное оформление (ключ таблицы формы, строка).
type CaRow struct {
	Key string
	Row base.Value
}

// ColCond – условие поиска строк таблицы значений: колонка и значение (Найти, НайтиСтроки).
type ColCond struct {
	Col string
	V   base.Value
}

// QTable – строки, известные целиком: ([(колонка в нижнем регистре, имя)], [{колонка: значение}]) Python
// (mov_own_rows, q_temp_rows).
type QTable struct {
	Cols [][2]string
	Rows []*py.Dict[string, base.Value]
}

// QKnown – запрос, исполненный по известным строкам (q_rows_exec), и временная таблица пакета (q_rows, mov_temps_in):
// (колонки, записи[, неполные[, допущения]]) Python. Колонки – (имя в нижнем регистре, имя, типы), записи – как в
// результате запроса: ((значения,), подчинённые | None). Partial – известные строки и, может быть, ещё; Taint –
// допущения, на которых посчитан (nil – нет).
type QKnown struct {
	Cols, Recs base.Tuple
	Partial    bool
	Taint      []string
}

// TextParts – mov_join (mov_text_parts): части текста запроса СтрСоединить(Массив, Разделитель) – строки или base.U
// (неизвестный хвост) – и разделитель.
type TextParts struct {
	Parts []base.Value
	Sep   string
}

// ShadowKey – ключ shadow_cache: id(block) Python – первый оператор блока и длина (тело блока у Go не копируется).
type ShadowKey struct {
	First *bsl.Stmt
	N     int
}

// RepeatKey – ключ repeat (procs.run_repeat): (вид модуля, объект или имя, процедура, известные простые параметры).
// Args – параметры строкой, с равенством Python (1 == 1.0 == True) – его строит раздел procs.
type RepeatKey struct {
	Kind, Obj, Key, Args string
}

// RepeatHit – repeat[ключ]: (результат, опции, входы) первого вызова.
type RepeatHit struct {
	Ret base.Value
	Fo  []string
	Dep []Dep
}

// ClearSnap – clear_watch[uid]: что было в списке, который код очистил под наблюдением (posting_check).
type ClearSnap struct {
	Items   []base.Value
	Partial bool
}

// truthy – bool(x) Python у значений данных (JSON, параметры run).
func truthy(x any) bool {
	switch v := x.(type) {
	case nil:
		return false
	case bool:
		return v
	case int:
		return v != 0
	case int64:
		return v != 0
	case *big.Int:
		return v.Sign() != 0
	case float64:
		return v != 0
	case string:
		return v != ""
	case Mode:
		return v != ""
	case *Dict:
		return v.Len() > 0
	case []any:
		return len(v) > 0
	case []string:
		return len(v) > 0
	}
	return true
}

// Facts – facts у formcode.run: факты конфигурации под exact вне режима примера (в режиме примера факты – sample, те же
// ключи). Как у flows/scenario.py: основной язык, дерево подсистем, подписки на события, метаданные регистров, какие
// наборы записей исполняют свои события, допущения сценария о значениях. nil-функция – ключа нет (у Language – None).
type Facts struct {
	Language      *[2]string                                  // Repo.language(): (основной язык, код); nil – None
	Subsystem     func(names []string) *Dict                  // Repo.subsystem: {"kids": [имена], "cmd": булево} | nil
	Subscriptions func(typeName string) []source.Subscription // Repo.subscriptions(«DocumentObject.Имя»)
	Register      func(kind, name string) *meta.Meta          // метаданные регистра (load_meta); nil – нет объекта
	SetEvents     func(kind, name string) bool                // исполнять ли события набора регистра; nil – у всех
	Assume        []Assumption                                // "assume": допущения перебора правки; nil – нет ключа
	// AssumeSeen – (только Go, base.Ext) куда прогоны отмечают, подставлено ли допущение Assume или код вычислил значение
	// сам (ext_assume_seen.go); nil – не отмечать
	AssumeSeen *AssumeSeen
	// Object – (только Go, base.Ext) метаданные объекта с изменениями расширений (load_meta, merge_meta): имена объекта у
	// проверки компиляции его модулей (ext_compile_obj.go); nil – нет функции, ответ nil – нет объекта
	Object func(kind, name string) *meta.Meta
	// Predef – (только Go, base.Ext) имена предопределённых элементов объекта (Predefined.xml); nil – нет функции
	Predef func(kind, name string) []string
	// Common – (только Go, base.Ext) где платформа компилирует общий модуль (флаги его XML, ext_compile_ctx.go); nil –
	// нет функции, ответ nil – нет XML
	Common func(name string) *CommonSides
	// Watch – (только Go, base.Ext) процедуры правки: итог их вызовов – в журнал этапов (ext_callout.go); nil – нет
	Watch map[ExtWatchKey]bool
	// Lines – (только Go, base.Ext) куда прогоны отмечают исполненные строки процедур Watch (ext_lines.go); nil – не
	// отмечать
	Lines *ExtLines
	// CompileWas – (только Go, base.Ext) ошибки компиляции модуля в конфигурации до правки (engine check): вид, тип
	// объекта, имя объекта или общего модуля (у формы сценария – вид "form", остальное пусто); такая ошибка путь не
	// обрывает (ext_compile.go). nil – нет функции, ok=false – не знаем: обрывает любая.
	CompileWas func(kind, typ, name string) (errs []CompileErr, ok bool)
	// CompileDisk – (только Go, base.Ext) итоги проверки компиляции модулей, которые переживают прогон: процесс (engine
	// sls) или отчёт – по стороне правки (ext_compile_disk.go); nil – нет
	CompileDisk *CompileDisk
	// Reuse – (только Go, base.Ext) итоги ПовтИсп стороны правки на весь отчёт (ext_reuse.go); nil – нет
	Reuse *ReuseShared
	// Stale – (только Go, base.Ext) объекты, чьи метаданные правка ветки меняет, а прогон их не применяет («catalog.имя»
	// – в нижнем регистре): «нет в метаданных» по ним – без проверки (extStale); nil – нет
	Stale map[string]bool
}

// Assumption – элемент facts["assume"]: допущения сценария о значениях выражений одного модуля (impact).
type Assumption struct {
	Module [3]string // (вид модуля, тип – "" у общего, имя объекта или общего модуля)
	// Values – ключ выражения (bsl.ExprKey) → значение, как у данных сценария: bool, int64, float64, nil, строка
	// («заполнено», «Перечисление.Вид.Значение», предопределённое), *Dict {"date": ГГГГММДДччммсс} или {"type": тип}
	Values *Dict
}

// Code – code у formcode.run (под exact): объект пишет код, а не форма (StartMixin.code_scenario) – контекст
// вызывающего. nil – None (форма открывается).
type Code struct {
	Op     string // "write" ("" – тоже) | "post" | "unpost" | "mark" | "check" | "call"
	Load   bool   // ОбменДанными.Загрузка
	Props  *Dict  // ДополнительныеСвойства: {ключ: значение (_plain_in)}; nil – нет
	Calls  []string
	Fill   Mode   // Заполнить(): "" – нет, "true" – ДанныеЗаполнения Неопределено, "data" – неизвестны
	Rest   string // "unknown" – код заполняет новый объект непрозрачно: незаданное неизвестно
	Posted bool   // записанный документ проведён
	// Prefill – (base.Ext) данные сценария – и до Заполнить(): вызывающий ставит их раньше (ext_prefill.go)
	Prefill bool
}

// TsLoopKey – ключ ts_loops: (глубина вызова, переменная цикла в нижнем регистре).
type TsLoopKey struct {
	Depth int
	Var   string
}

// dict – facts словарём, как его видит исполнитель (те же ключи, что у sample): ключи language, subsystem,
// subscriptions, register – всегда (как у flows/scenario.py), set_events и assume – если заданы. Ничего не задано –
// пустой словарь (facts={} Python: «if self.facts» – ложь).
func (f *Facts) dict() *Dict {
	if f.Language == nil && f.Subsystem == nil && f.Subscriptions == nil && f.Register == nil && f.SetEvents == nil &&
		f.Assume == nil {
		return NewDict()
	}
	var lang any
	if f.Language != nil {
		lang = []any{f.Language[0], f.Language[1]}
	}
	d := NewDict("language", lang)
	if f.Subsystem != nil {
		d.Set("subsystem", f.Subsystem)
	} else {
		d.Set("subsystem", nil)
	}
	if f.Subscriptions != nil {
		d.Set("subscriptions", f.Subscriptions)
	} else {
		d.Set("subscriptions", nil)
	}
	if f.Register != nil {
		d.Set("register", f.Register)
	} else {
		d.Set("register", nil)
	}
	if f.SetEvents != nil {
		d.Set("set_events", f.SetEvents)
	}
	if f.Assume != nil {
		d.Set("assume", f.Assume)
	}
	return d
}
