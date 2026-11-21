// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/formcode.py
//
// Package rt – исполнитель кода формы: класс Engine (formcode.py) с методами миксинов engine/core/rt/*.py. Одна
// структура Engine; метод миксина Python – метод *Engine в файле своего раздела (rt/<раздел>.go), поле, нужное
// только разделу, – в структуре раздела <раздел>State (встроена в Engine). Устройство, имена, исключения,
// бюджеты, кеши – docs/interpreter.md, разделы 5–8 и 11.
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Engine – formcode.Engine: состояние одного исполнения формы. Поля – атрибуты Python (имя – по правилу раздела 5
// docs/interpreter.md), порядок – как в __init__. Словарь, по которому Python где-то идёт обходом, – *py.Dict;
// только по ключу – map; set – *Set; None у числа – OptInt, у указателя – nil.
type Engine struct {
	appearanceState
	callsState
	dcsComposeState
	dcsReportState
	dcsValuesState
	expressionsState
	itemsState
	journalState
	metadataState
	post postingState // set_busy, set_spent, own_spent (rt/posting.go)
	movementsState
	lineageState
	mxlRuntimeState
	procsState
	queriesState
	recordsState
	sampleState
	sampleBaseState
	sampleRegsState
	sampleSourcesState
	startState
	statementsState

	sh *Shared // общее для повторов run: Rt, over, mods, кеши процесса
	// pyDepth – кадры Python в рекурсивном цикле исполнения: предел 20000 – RecursionError (раздел 7)
	pyDepth int
	// initConstsGot – _init_consts: константы базы после первого запуска (initConsts); nil – не считались
	initConstsGot *initConstsRes
	// predefMemo – ответы predef_tree прогона по «вид\x00имя»: Predefined.xml за прогон не меняется, а разбор его на каждый
	// реквизит предопределённого (начальное заполнение базы читает их запросами построчно) – основное время прогона
	predefMemo map[string][]*Dict
	// extCompileLast – сверх оракула (ext_compile.go): модуль верхнего кадра, который оператор проверил последним
	extCompileLast *base.ModuleCtx
	// extCompileMemo – сверх оракула (ext_compile.go): ошибки компиляции модуля, новые после правки
	extCompileMemo map[*base.ModuleCtx][]CompileErr
	// extObjOwn – сверх оракула (ext_compile_obj.go): имена объекта модуля по модулю (nil в ответе – без проверки)
	extObjOwn map[*base.ModuleCtx]*py.Dict[string, bool]
	// extPrims – сверх оракула (ext_prim_member.go): реквизиты простого и ссылочного типа объекта модуля по модулю
	extPrims map[*base.ModuleCtx]map[string]extAttr
	// extRefObjs – сверх оракула (ext_ref_field.go): поля и реквизиты объекта ссылочного типа по имени типа
	extRefObjs map[string]*extRefObj
	// extFacts – сверх оракула (ext_compile_obj.go): facts вызывающего (Object, Predef); nil – нет
	extFacts *Facts
	// extLineSeen – сверх оракула (ext_lines.go): строки процедур, которые прогон уже отметил
	extLineSeen map[extLineAt]bool
	// extArgX, extArgV – сверх оракула (ext_callout.go): выражения и значения аргументов последнего вызова (CallArgs)
	extArgX []bsl.Expr
	extArgV []base.Value
	// extWatchObj – сверх оракула (ext_callout.go): имя объекта модуля в нижнем регистре для ключа процедуры правки
	extWatchObj map[*base.ModuleCtx]string
	// extWatched – сверх оракула (ext_callout.go): процедура модуля – процедура правки, по указателям
	extWatched map[extWatchPK]bool
	// extReuse, extReuseRec, extReuseWatch – сверх оракула (ext_reuse.go): итоги ПовтИсп отчёта (Facts.Reuse); прогон
	// их записывает (сценарий отчёта) или читает; сколько раз прогон, пока записывает, входил в процедуры правки
	extReuse      *ReuseShared
	extReuseRec   bool
	extReuseWatch int64
	// extFormTexts – сверх оракула (ext_compile_vars.go): тексты модуля формы (основной и расширений) – переменные модуля
	extFormTexts []base.ModuleText
	// extForeign – сверх оракула (ext_foreign.go): исполняется обработчик модуля чужого объекта – ЭтотОбъект в нём не
	// объект формы, реквизиты основного объекта в журнале не трогаем
	extForeign int
	extMovBusy map[int64]bool  // наборы движений, ПередЗаписью которых идёт (ext_set_rows.go)
	extMovDoc  *base.State     // документ, чьи движения записывает ПередЗаписью набора (ext_set_rows.go)
	extDlMust  map[string]bool // поля Данные динамического списка, которые есть всегда (ext_dynlist.go)
	// extQParams – сверх оракула (ext_query_params.go): имена параметров, которые код ставил запросу (по UID), на любом
	// пути
	extQParams map[int64]map[string]bool
	extQTexts  map[int64][]string        // параметры текстов, которые код ставил запросу (по UID) на любом пути
	extQGone   map[int64]map[string]bool // из них не в счёт: код убрал из текста или текст стал неизвестен
	// extQsExpr, extQsCols – сверх оракула (ext_qs_union.go): текст выражения схемы запроса из её текста (по UID) и
	// выражения колонки (Колонка.Поля, по UID списка) → колонка
	extQsExpr map[int64]string
	extQsCols map[int64]extQsColRef
	// extPropTitles – сверх оракула (ext_item_props.go): свойство элемента в нижнем регистре → как его написал код;
	// extNames (ext_items.go) – элемент не из Form.xml → как его имя написал код
	extPropTitles map[string]string
	extNames      map[string]string
	extWriting    bool             // Записать() формы из её кода пишет (ext_form_write.go)
	extCopyBack   bool             // обратная запись параметров по ссылке после вызова (ext_byref_ref.go)
	extInWrite    int              // идёт запись формы: Записать() её обработчиков не пишет снова (ext_form_write.go)
	extFound      map[int64]string // НайтиСтроки табличной части с неизвестными строками: массив → ТЧ (ext_found_rows.go)
	// extAssumedBranch – глубина веток «Если», выбранных по допущению при проведении кодом.
	extAssumedBranch int
	extBaseEnums     map[Key2]base.Ref // значения перечислений из снимка для текущего прогона (ext_base_rows.go)
	// extCur – текущая строка таблицы формы в переменной: ключ TsLoops (ext_cur_row.go)
	extCur     map[TsLoopKey]bool
	extStructs map[*base.Coll]bool // структуры, которые создал код (ext_struct_key.go)
	extWhen    []string            // условия веток «при некоторых данных», от внешней (ext_when.go)
	extAfter   []string            // условия пути после раннего выхода по неизвестному (ext_when.go)
	extRuns    int                 // исполненные процедуры конфигурации (ext_called.go)
	extConds   map[bsl.Expr]string // текст условия (ext_when.go)
	extUnfill  []string            // незаполненные обязательные последней проверки записи (ext_unfilled.go)
	extWrite   *base.Props         // ПараметрыЗаписи из данных сценария (ext_write_params.go)

	Form        *base.FormModel
	Meta        *Meta
	ReuseFn     func(module string) bool // reuse: у общего модуля повторное использование; nil – None
	Changes     []Change
	React       any // False | True | [поля] | {"fields": ...} (react_fields)
	Trace       *Trace
	CurLine     int
	PropVia     string               // журнал этапов: как поставлено свойство ("по имени"); "" – None
	WriteAfter  Mode                 // write: "" | "true" | "post" | "load"
	Writing     Mode                 // идёт запись сценария: "" | "true" | "post"
	Exact       bool                 // механизмы платформы и записи журнала под флагом (цепочки flows)
	FoSources   map[string]string    // опция в нижнем регистре → источник значения ("infobase", "profile" или подпись)
	extBase     map[string]bool      // (base.Ext) входы из базы клиента: «const:имя», «session:имя» (Opts.ExtBase)
	Presses     []string             // сценарий: команды формы, которые нажимает пользователь
	Code        *Code                // объект пишет код, а не форма (code_scenario); nil – None
	Make        *Dict                // новый объект не «Создать» (make_new): {"copy": ...} | {"basis": ...}; nil – None
	TsLoops     map[TsLoopKey]string // цикл по ТЧ объекта с неизвестными строками: (глубина, переменная) → ТЧ
	GivenForm   *Set[string]         // реквизиты формы из данных сценария
	WriteCut    bool                 // исполняется обработчик записи объекта, путь с Отказом обрывается (cut_refused)
	CancelAlias map[int]string       // cut_refused: глубина → параметр вложенной процедуры, которой Отказ передан по ссылке
	Refusals    int                  // сколько путей оборвал Отказ (dead)
	// Refusal – refusal: почему запись не записана (проверка заполнения, Отказ обработчика) – в причину отказа документа
	// истории (historyDoc); "" – нет. Unfilled – unfilled: что не заполнено при последней проверке заполнения; "" – None
	Refusal, Unfilled string
	// Facts – факты конфигурации: в режиме примера – Sample, под exact – facts вызывающего (Facts.dict), иначе пустой
	Facts *Dict
	// subKids – SubsystemKids: путь коллекции → пути подчинённых подсистем (nil – None); строки – одни на все вызовы
	// (дерево подсистем из Facts за прогон не меняется)
	subKids map[string][]string
	argSlab []base.Value // argVals: свободное место куска
	// AssumeValues – допущения сценария о значениях (exact, вне примера): (вид модуля, тип, имя) → {ключ выражения:
	// значение}
	AssumeValues map[ModKey]map[string]base.Value
	assumeOf     map[*base.ModuleCtx]map[string]base.Value // допущения модуля по контексту (assumedValue): без py.Lower имени
	// assumeSeen – (base.Ext) итог допущений сценария на все прогоны проверки (Facts.AssumeSeen, ext_assume_seen.go);
	// nil – не собирать
	assumeSeen   *AssumeSeen
	AttrNames    map[string]string
	Rights       map[string]any
	Consts       map[string]base.Value
	Journal      JournalMode
	Jr           *py.Dict[Key2, *Dict] // (вид, ключ) входа → запись журнала входов
	InCa         bool
	DepLog       []Dep
	CondDep      []*Set[Tok]
	RhsDep       []Dep
	AffLog       []Aff
	Assigned     *Set[Key2]   // (где, реквизит): код уже присвоил
	UserOver     *Set[Key2]   // ... а потом ввёл пользователь (InputSet): чтения – снова вход в зависимостях
	UserSet      *Set[string] // реквизиты, которые ввёл пользователь
	Existing     bool
	UnknownRest  bool
	Given        *Set[string]
	FoOn         func(name string) bool
	EnumValues   func(name string) [][2]string // перечисление → [(имя, синоним)]
	Mods         map[ModKey]*base.ModuleCtx    // общий с Shared
	FormCtx      *base.ModuleCtx
	NestedFork   bool
	Procs        *py.Dict[string, *bsl.Proc]     // FormCtx.Procs
	Chain        *py.Dict[string, []*base.Layer] // FormCtx.Chain
	ModVars      *py.Dict[string, bool]          // FormCtx.Vars
	Loader       Loader
	Catalog      *source.Catalog
	BudgetEnd    OptInt
	BudgetHard   OptInt
	Cut          *Set[string]
	Gaps         map[string][]string // прогон примера: вид пробела → что именно (порядок вывода – GAP_KINDS)
	Messages     int
	Tries        int
	Over         *py.Dict[string, int] // общий с Shared
	BudgetBase   OptInt
	Work0        int64
	HandlerDepth OptInt
	Written      bool
	Ca           *base.Coll
	Uncertain    int
	Ops          map[bsl.Expr][2]base.Value // «И / ИЛИ» → значения частей (id(e))
	BoolVars     map[*bsl.Proc]*Set[string] // процедура → её булевы переменные (id(proc))
	UnsureAt     []UnsureMark
	// RegWrites – записи регистров прогона: (вид, имя) → {uid набора: [{поле: значение}]}; значение nil – записи
	// неизвестны (None); ("*", "*") – код трогал движения объекта
	RegWrites                                                     *py.Dict[Key2, *py.Dict[int64, []*py.Dict[string, base.Value]]]
	Movements                                                     bool
	MovLog                                                        []MovLogEntry
	MovOut                                                        []*Dict // nil – None
	MovPosting                                                    bool
	MovChanging                                                   bool
	MovInput                                                      Mode // "" | "true" | "all"
	MovOwnDoc                                                     bool // (base.Ext) Movements.Own
	Entered                                                       [][]any
	extRows                                                       *BaseData
	extFoStore                                                    *FoStore            // (base.Ext) Movements.FoStore
	extRegRecs                                                    map[string][]string // (base.Ext) Movements.RegRecs при данных базы: документ (нижний регистр) → регистры
	extMetaEach                                                   bool                // (base.Ext) обходится коллекция, тело цикла спрашивает Движения элемента
	RowSet                                                        *Set[string]        // nil – None
	MovConstTypes                                                 func(name string) []string
	RetWant                                                       *RetWant // nil – None
	Assume                                                        bool
	Assumed                                                       *py.Dict[string, *Dict]
	AssumeLog                                                     []string
	MovAssumed                                                    *py.Dict[string, []string]
	ShadowCache                                                   map[ShadowKey][]bsl.Expr // блок → цели записи наборов в нём (mov_shadow_targets)
	MovBy, MovTried                                               map[string][]any         // кто пишет регистр: стек первой записи набора, непройденной ветки, которая его пишет (mov_when_if)
	MovWhen                                                       map[string][]*Dict       // условия, от исхода которых зависело, дойдёт ли код до регистра (mov_when_if)
	MovEmpty                                                      map[string]*Dict         // пустая таблица движений, из-за которой код до регистра не дошёл (mov_empty_of)
	MovDflt                                                       []map[string]base.Value  // параметры со значением по умолчанию (вызов их не передал), параллельно Stack; nil – нет
	AssumeSet                                                     map[string]any           // ключ → bool | строка (значение реквизита «пустой базы»)
	EvCache                                                       map[bsl.Expr]base.Value
	MovMetaOf                                                     *MetaOf                 // nil – не функция
	MovColsBy                                                     *py.Dict[string, *Dict] // кто последним присвоил колонку ТЧ или реквизит до проведения (mov_col_set): {stage, kind, at, assumed?}
	MovConds                                                      []*MovCond              // условия «Если», под которыми исполняется код (допущения до проведения)
	MovSkips                                                      bool                    // были строки, колонки которых решили данные на допущениях (mov_skip_rows)
	MovObjSet                                                     OptStr                  // реквизит шапки, который присвоил последний оператор (mov_attr_set)
	MovTgt                                                        OptInt                  // начало журнала выражения цели «Объект[Имя] = ...» (mov_set_data)
	MovDerived                                                    *Set[string]
	MovRmWrites                                                   *Set[string]
	MovReadFirst                                                  *Set[string]
	MovJoin                                                       *TextParts // nil – None
	QPartPartial, QLastPartPartial, QLastExecPartial, QSrcPartial bool
	qPartCut, qLastPartCut                                        *qPartCut    // строки части: сколько дал первый источник, отсекло ли ГДЕ все (q_part_cut); nil – None
	qLastExecCut                                                  *[]*qPartCut // по частям последнего q_rows_exec_ (список Python: вложенный запрос подменяет)
	Calls                                                         *py.Dict[string, int]
	Skipped                                                       []string
	Eff, Impure                                                   int
	Repeat                                                        map[RepeatKey]RepeatHit
	Steps, Depth                                                  int
	Truncated                                                     string
	Action0                                                       int
	Notes                                                         []string
	Why                                                           *py.Dict[string, string]       // элемент → где код ставит видимость
	VisFo                                                         *py.Dict[string, *Set[string]] // элемент → опции в условиях видимости
	FoLog                                                         []string
	CondFo                                                        []*Set[string]
	RhsFo                                                         []string
	Stack                                                         []Frame
	Cont                                                          []ContFrame
	Unused                                                        []string
	Shown                                                         *py.Dict[string, any]
	FilledKeys                                                    *Set[string] // реквизиты нового объекта, которые поставило заполнение (fill_new): поле их показывает
	Created                                                       []*Dict      // объекты, которые создал код (Документы.Имя.СоздатьДокумент() в примере): {type, values}
	Cancel                                                        string       // параметр Отказ обработчика открытия; "" – None
	HasCancel                                                     bool
	Exits                                                         *Set[string]
	ExitFo                                                        *Set[string]
	enums                                                         map[string][][2]string
	Data                                                          *py.Dict[string, any]
	Params                                                        *py.Dict[string, base.Value]
	FormNames                                                     map[string]base.Value
	Globals                                                       map[string]base.Value
	Pretty                                                        map[Key2]string         // (тип ссылки, имя значения) → как написано в коде
	AddedAttrs                                                    *py.Dict[string, *Dict] // реквизиты формы, добавленные кодом
	Unnamed                                                       int
	UnnamedIn                                                     *py.Dict[string, int]
	Schema                                                        DcsSchema // основная схема отчёта; nil – None
	Variant                                                       *Dict     // загруженный вариант; nil – None
	SettingData                                                   map[string]any
	Panel                                                         *Dict // nil – None
	Session                                                       map[string]any
	SessionDate                                                   *base.Date     // nil – None
	parsed                                                        map[string]any // настройки варианта по имени (dcs.parse_settings)
	Sample                                                        *Dict          // nil – None
	PredefinedFn                                                  PredefinedFn
	Budgets                                                       []int
	PendingForms                                                  []PendingForm
	Closed                                                        *base.Tuple // результат Закрыть вложенной формы – кортеж из значения; nil – None
	EditorOut                                                     *Dict       // nil – None
	DcCalls                                                       int
	TmpPut                                                        *Set[string]
	// режим примерных данных (sample)
	Boost       int
	MetaOf      *MetaOf
	SampleK     map[string]int
	SampleNotes []string
	DcUnknown   [][2]string // (схема, почему)
	// пример мастера (track)
	Track       bool
	SrcAnswers  *py.Dict[string, any]
	Src         *py.Dict[string, *Dict]
	SrcVals     *py.Dict[SrcValKey, base.Value]
	SrcLog      []SrcLogEntry
	SrcPos      []int
	SrcDec      *py.Dict[SrcDecKey, [][2]int]
	Settings    *py.Dict[string, *Dict]
	ScenN       map[string]int
	ScenLabel   map[Key2]string
	RecInfo     *py.Dict[Key2, *Dict]
	RecSets     *py.Dict[RecSetKey, *Dict]
	RecData     *py.Dict[string, []any]
	Demand      *py.Dict[string, []any]
	DemandNew   int
	DemandStale int
	SetReads    *py.Dict[string, *Dict]
	RegRows     *py.Dict[string, []*py.Dict[string, base.Value]]
	Derived     *Set[string]
	RegFirst    *Set[string]
	DerReads    *py.Dict[string, *Dict]
	RecPres     *py.Dict[Key2, string]
	WholeKnown  *py.Dict[string, *Dict]
	WholeReads  *py.Dict[string, *Set[string]]
	RecVals     *Set[Key2]
	RegRecs     map[string]map[string]int
	QExt        *py.Dict[string, any]
	QExtUsed    *Set[string]
	QExtAll     *py.Dict[string, any]
	QRel        bool
	QKnownOnly  bool
	DcRel       bool
	QExtTpl     *py.Dict[string, any]
	QHints      *py.Dict[Key2, []string]
	FactRecs    map[Key2]base.Value
	// атрибуты класса
	Pressing, PressChain bool
	StmtCallee           bsl.Expr // вызов, который исполняется оператором; nil – None
	QExtHint             *py.Dict[string, any]
	DcHints              *py.Dict[string, any]
	// ленивые атрибуты нескольких разделов (nil – не заведён)
	Bases      *py.Dict[Key2, *Dict] // база примера: (вид, имя) → описание | None (nil значение)
	ClearWatch map[int64][]ClearSnap // uid списка → его очистки кодом (posting_check); nil – не заведён
	IdleProcs  []string
	// QuestionProcs – question_procs: вопросы пользователю при записи сценария с ответом (questionAsk)
	QuestionProcs []questionProc
	// extNotifyLevel – (base.Ext) продолжений диалогов на стеке (ext_notify.go)
	extNotifyLevel int
	// extByName – (base.Ext) имя объекта менеджера вычислено: Справочники[Имя] (ext_meta_missing.go)
	extByName  bool
	QCounts    map[string]base.Value     // временная таблица → записей: число, base.AtLeast или base.U
	QRows      *py.Dict[string, *QKnown] // временные таблицы пакета с известными строками
	QUnknown   []string                  // почему результат запроса неизвестен (лист не досчитан)
	ReuseCache *py.Dict[ReuseKey, base.Value]
	// ReuseLogs – reuse_logs: что первый вызов функции ПовтИсп положил в журнал выражения (exact, вне примера); не
	// откатывается вместе с ReuseCache (как в Python)
	ReuseLogs  map[ReuseKey]ReuseLog
	Scenario   *Set[Key2]
	WriteState *Dict // {"written", "fail"}; nil – не заведён
}

// Frame – кадр stack: (процедура, модуль).
type Frame struct {
	Proc *bsl.Proc
	Ctx  *base.ModuleCtx
}

// ContFrame – кадр cont (ПродолжитьВызов внутри &Вместо): модуль, слои перехватов процедуры, следующий слой (ниже
// «вместо», которое исполняется) и исходная процедура (или «изменение и контроль»).
type ContFrame struct {
	Ctx    *base.ModuleCtx
	Layers []*base.Layer
	N      int
	Main   *bsl.Proc
}

// MovLogEntry – mov_log: (регистр «Вид.Имя», состояние набора – movements.mov_state).
type MovLogEntry struct {
	Full  string
	State any
}

// RetWant – ret_want (разделение по возвратам, split_cond): [глубина функции, итог, оставлено, отсечено].
type RetWant struct {
	Depth     int
	Want      base.Value
	Kept, Cut int
}

// PendingForm – pending_forms: форма, которую открыл код (имя, параметры копией, процедура оповещения).
type PendingForm struct {
	Name   string
	Params base.Value
	Notify base.Value
}

// SrcValKey – ключ src_vals: (источник, запись).
type SrcValKey struct {
	Src string
	Rec any
}

// SrcLogEntry – src_log: источник (строкой) или служебная пара («\x00set» | «\x00der», ключ).
type SrcLogEntry struct {
	Tag, Key string
}

// SrcDecKey – ключ src_dec: (ключ элемента, свойство).
type SrcDecKey = Key2

// RecSetKey – ключ rec_sets: (тип ссылки, владелец – имя ссылки примера | "" – None).
type RecSetKey = Key2

// ReuseKey – ключ reuse_cache (ПовтИсп): модуль, функция, известные параметры – строкой.
type ReuseKey = string

// Opts – аргументы Engine(...) Python. Shared – over, mods и состояние base, общие для повторов run.
type Opts struct {
	Shared      *Shared
	Modules     []base.ModuleText
	Form        *base.FormModel
	Meta        *Meta
	FoOn        func(name string) bool // nil – lambda name: True
	Data        *py.Dict[string, any]
	EnumValues  func(name string) [][2]string // nil – lambda name: []
	Existing    bool
	Loader      Loader
	Catalog     *source.Catalog // nil – пустой
	Rights      *py.Dict[string, any]
	UnknownRest bool
	NestedFork  bool
	Report      DcsSchema
	Session     *py.Dict[string, any]
	SessionDate *base.Date
	Sample      *Dict
	Trace       bool
	Write       Mode
	Flow        bool
	Changes     []Change
	Reuse       func(module string) bool
	React       any
	Movements   *Movements
	Predefined  PredefinedFn
	// Exact – механизмы платформы и записи журнала, ещё не включённые для всех (цепочки flows); без флага – как было
	Exact bool
	// FoSources – откуда значения функциональных опций: {опция: "infobase" | "profile" | подпись source.FOSources}
	// (основание входа «опция»); nil – нет
	FoSources map[string]string
	Facts     *Facts   // факты конфигурации (под exact вне режима примера); nil – нет
	Press     []string // команды формы, которые пользователь нажимает после изменений полей
	Code      *Code    // объект пишет код, а не форма (под exact); nil – None
	Make      *Dict    // новый объект не командой «Создать» (make_new); nil – None
	// ExtBase – (только Go, base.Ext) входы, значения которых – из базы клиента: «const:имя», «session:имя» (в нижнем
	// регистре; flows/ext_base_data.go) – основание «снимок»; nil – нет
	ExtBase map[string]bool
}

// NewEngine – Engine.__init__ целиком.
func NewEngine(o Opts) *Engine {
	sh, form, m := o.Shared, o.Form, o.Meta
	rt := sh.Rt
	e := &Engine{sh: sh, Form: form, Meta: m, ReuseFn: o.Reuse, Changes: append([]Change{}, o.Changes...),
		React: o.React}
	if o.Trace {
		e.Trace = NewTrace(e, o.Flow)
	}
	e.WriteAfter = o.Write
	e.Exact = o.Exact
	e.extBase = o.ExtBase
	e.FoSources = map[string]string{}
	for k, x := range o.FoSources {
		// источники Repo.fo_values – подписями: подпись → ключ
		for kk, label := range source.FOSources.All() {
			if label == x {
				x = kk
				break
			}
		}
		e.FoSources[py.Lower(k)] = x
	}
	if truthy(o.Make) {
		e.Make = o.Make
	}
	e.Presses = append([]string{}, o.Press...)
	if o.Exact || base.Ext {
		// (base.Ext) и без exact: сборка формы, где документ проводит код (forms/ext_code.go, engine repost --code);
		// flows и стенд передают Code только с exact
		e.Code = o.Code
	}
	e.TsLoops = map[TsLoopKey]string{}
	e.AttrNames = map[string]string{}
	for _, n := range m.Attrs.Keys() {
		e.AttrNames[py.Lower(n)] = n
	}
	e.Rights = map[string]any{}
	for k, v := range o.Rights.All() {
		e.Rights[py.Lower(k)] = v
	}
	e.Consts = map[string]base.Value{}
	e.Jr = py.NewDict[Key2, *Dict]()
	e.DepLog, e.CondDep, e.RhsDep, e.AffLog = []Dep{}, []*Set[Tok]{}, []Dep{}, []Aff{}
	e.Assigned, e.UserOver, e.UserSet = NewSet[Key2](), NewSet[Key2](), NewSet[string]()
	e.Existing = o.Existing && base.KindRef.Has(m.Kind)
	e.UnknownRest, e.Given = o.UnknownRest, NewSet[string]()
	e.GivenForm = NewSet[string]()
	e.FoOn = o.FoOn
	if e.FoOn == nil {
		e.FoOn = func(string) bool { return true }
	}
	e.EnumValues = o.EnumValues
	if e.EnumValues == nil {
		e.EnumValues = func(string) [][2]string { return nil }
	}
	e.Mods = sh.Mods
	fk := ModKey{"form", "", ""}
	e.FormCtx = e.Mods[fk]
	if e.FormCtx == nil {
		e.FormCtx = base.NewModuleCtx("form", "модуль формы", o.Modules, "", rt.Mech.Exec)
	}
	e.Mods[fk] = e.FormCtx
	e.extFormTexts = o.Modules
	e.NestedFork = o.NestedFork
	e.Procs, e.Chain, e.ModVars = e.FormCtx.Procs, e.FormCtx.Chain, e.FormCtx.Vars
	e.Loader, e.Catalog = o.Loader, o.Catalog
	if e.Catalog == nil {
		e.Catalog = &source.Catalog{Common: py.NewDict[string, string](), Global: py.NewDict[string, string](),
			Objects: py.NewDict[string, string]()}
	}
	e.Cut, e.Gaps = NewSet[string](), map[string][]string{}
	e.Over = sh.Over
	e.Work0 = rt.Copied
	items := make([]base.Value, len(form.CA))
	for i, x := range form.CA {
		items[i] = rt.CaFromXml(x)
	}
	e.Ca = rt.Pobj("ca", []base.NV{{N: "Элементы", V: rt.Plist("caitem", items, false, true)}}, true)
	e.Ops, e.BoolVars, e.UnsureAt = map[bsl.Expr][2]base.Value{}, map[*bsl.Proc]*Set[string]{}, []UnsureMark{}
	e.RegWrites = py.NewDict[Key2, *py.Dict[int64, []*py.Dict[string, base.Value]]]()
	mv := o.Movements
	e.Movements, e.MovLog = mv != nil, []MovLogEntry{}
	var massume *py.Dict[string, any]
	if mv != nil {
		e.MovInput, e.MovConstTypes, e.MovMetaOf, massume = mv.Input, mv.ConstTypes, mv.MetaOf, mv.Assume
		e.MovOwnDoc = base.Ext && mv.Own
		if base.Ext {
			e.extRows, e.extFoStore = mv.Base, mv.FoStore
			if mv.Base != nil && mv.RegRecs != nil {
				e.extRegRecs = map[string][]string{}
				for k, v := range mv.RegRecs.All() {
					e.extRegRecs[py.Lower(k)] = v
				}
			}
		}
	}
	e.Entered = [][]any{}
	sample := o.Sample
	on := truthy(sample)
	e.Assume = on && truthy(dictGet(sample, "assume")) || massume != nil
	e.Assumed = py.NewDict[string, *Dict]()
	e.AssumeLog, e.MovAssumed, e.ShadowCache = []string{}, py.NewDict[string, []string](), map[ShadowKey][]bsl.Expr{}
	e.MovBy, e.MovTried, e.MovWhen, e.MovEmpty = map[string][]any{}, map[string][]any{}, map[string][]*Dict{}, map[string]*Dict{}
	e.MovColsBy, e.MovConds = py.NewDict[string, *Dict](), []*MovCond{}
	e.MovDflt = []map[string]base.Value{}
	e.AssumeSet = map[string]any{}
	var given any = massume
	if on {
		given = dictGet(sample, "assumptions")
	}
	if d, ok := given.(*Dict); ok {
		for k, v := range d.All() {
			if s, ok := v.(string); ok {
				e.AssumeSet[k] = s
			} else {
				e.AssumeSet[k] = truthy(v)
			}
		}
	} else if d, ok := given.(*py.Dict[string, any]); ok && d != nil {
		for k, v := range d.All() {
			if s, ok := v.(string); ok {
				e.AssumeSet[k] = s
			} else {
				e.AssumeSet[k] = truthy(v)
			}
		}
	}
	e.EvCache = map[bsl.Expr]base.Value{}
	e.MovDerived = NewSet[string]()
	if mv != nil {
		for _, x := range mv.Derived {
			e.MovDerived.Add(py.Lower(x))
		}
	}
	e.MovRmWrites, e.MovReadFirst = NewSet[string](), NewSet[string]()
	e.Calls, e.Skipped = py.NewDict[string, int](), []string{}
	e.Repeat = map[RepeatKey]RepeatHit{}
	e.Notes, e.Why, e.VisFo, e.FoLog, e.CondFo, e.RhsFo = []string{}, py.NewDict[string, string](),
		py.NewDict[string, *Set[string]](), []string{}, []*Set[string]{}, []string{}
	e.Stack, e.Cont, e.Unused, e.Shown = []Frame{}, []ContFrame{}, []string{}, py.NewDict[string, any]()
	e.FilledKeys, e.Created = NewSet[string](), []*Dict{}
	e.HasCancel = true
	e.Exits, e.ExitFo = NewSet[string](), NewSet[string]()
	e.CancelAlias = map[int]string{}
	e.enums = map[string][][2]string{}
	e.Data = o.Data
	if e.Data == nil {
		e.Data = py.NewDict[string, any]()
	}
	e.Params = py.NewDict[string, base.Value]()
	e.FormNames = map[string]base.Value{}
	for _, kv := range [][2]string{{"элементы", "items"}, {"items", "items"}, {"этотобъект", "form"},
		{"thisobject", "form"}, {"этаформа", "form"}, {"thisform", "form"}, {"параметры", "params"},
		{"parameters", "params"}} {
		e.FormNames[kv[0]] = &base.Sp{Kind: kv[1]}
	}
	e.Globals = map[string]base.Value{}
	g := func(names string, sp *base.Sp) {
		for _, n := range splitNames(names) {
			e.Globals[n] = sp
		}
	}
	sp := func(kind, name string) *base.Sp { return &base.Sp{Kind: kind, Name: name} }
	for _, x := range []struct {
		n  string
		sp *base.Sp
	}{{"символы chars", sp("chars", "")}, {"метаданные metadata", sp("meta", "")},
		{"отображениестраницформы formpagesrepresentation", sp("sysenum", "отображениестраницформы")},
		{"режимзаписидокумента documentwritemode", sp("sysenum", "режимзаписидокумента")},
		{"режимпроведениядокумента documentpostingmode", sp("sysenum", "режимпроведениядокумента")},
		{"константы constants", sp("consts", "")}, {"сериализаторxdto xdtoserializer", sp("xdto", "")},
		{"параметрысеанса sessionparameters", sp("sess", "")},
		{"расширенияконфигурации configurationextensions", sp("cfgext", "")}} {
		for _, n := range splitNames(x.n) {
			e.Globals[n] = &base.Sp{Kind: x.sp.Kind, Name: x.sp.Name}
		}
	}
	for n, ru := range base.Stores.All() {
		e.Globals[n] = sp("store", ru)
	}
	for names, pref := range base.Managers.All() {
		for _, n := range splitNames(names) {
			e.Globals[n] = sp("mgrs", pref)
		}
	}
	for _, x := range []struct{ n, kind, name string }{
		{"видсравнениякомпоновкиданных datacompositioncomparisontype", "sysenum", "видсравнения"},
		{"типгруппыэлементовотборакомпоновкиданных datacompositionfilteritemsgrouptype", "sysenum", "типгруппы"},
		{"режимотображенияэлементанастройкикомпоновкиданных datacompositionsettingsitemviewmode", "sysenum",
			"режимотображения"},
		{"режимотображениянастроеккомпоновкиданных datacompositionsettingsviewmode", "sysenum",
			"режимотображениянастроек"},
		{"типпримененияотборакомпоновкиданных datacompositionfilterapplicationtype", "sysenum",
			"типпримененияотбора"},
		{"типформыотчета reportformtype", "sysenum", "типформыотчета"},
		// тип группировки поля группировки компоновки (поля группировки варианта: dcGfield)
		{"типгруппировкикомпоновкиданных datacompositiongrouptype", "sysenum", "типгруппировкикомпоновкиданных"},
		{"вариантстандартногопериода standardperiodvariant", "sysenum", "вариантстандартногопериода"},
		{"цветастиля stylecolors webцвета webcolors цветаwindows windowscolors", "style", "цвет"},
		{"библиотекакартинок picturelib", "style", "картинка"},
		{"направлениепоиска searchdirection", "sysenum", "направлениепоиска"},
		{"хешфункция hashfunction", "sysenum", "хешфункция"},
		// фоновые задания примера (bgJobsMethod) и их состояние
		{"фоновыезадания backgroundjobs", "bgjobs", ""},
		{"состояниефоновогозадания backgroundjobstate", "sysenum", "состояниефоновогозадания"},
		{"скоростьклиентскогосоединения clientconnectionspeed", "sysenum", "скоростьклиентскогосоединения"},
		{"режимзапускаклиентскогоприложения clientrunmode", "sysenum", "режимзапускаклиентскогоприложения"},
		{"видчисловогозначения numericvaluetype", "sysenum", "видчисловогозначения"},
		{"виддвижениянакопления accumulationrecordtype", "sysenum", "виддвижениянакопления"},
		{"виддвиженийбухгалтерии accountingrecordtype", "sysenum", "виддвиженийбухгалтерии"},
		// режим записи набора записей регистра: Записать(РежимЗамещения.Удаление) (rt/sample_regs.go)
		{"режимзамещения replacementmode", "sysenum", "режимзамещения"},
		{"шрифтыстиля stylefonts", "style", "шрифт"}} {
		g(x.n, sp(x.kind, x.name)) // одно значение на все имена, как в Python
	}
	if base.Ext {
		g("режимблокировкиданных datalockmode", sp("sysenum", "режимблокировкиданных")) // ext_lock.go
		// вид границы: Граница в параметре виртуальной таблицы регистра (ext_vt_bound.go)
		g("видграницы boundarytype", sp("sysenum", "видграницы"))
	}
	for _, names := range base.FormEnums {
		for _, n := range splitNames(names) {
			e.Globals[n] = sp("sysenum", splitNames(names)[0])
		}
	}
	if rt.Mech.Platform {
		for _, n := range []string{"обходрезультатазапроса", "queryresultiteration"} {
			e.Globals[n] = sp("sysenum", "обходрезультата")
		}
		// ответ на вопрос (ПоказатьВопрос, оповещение): «Результат <> КодВозвратаДиалога.Нет» у ответа Ложь – Истина
		for _, n := range []string{"кодвозвратадиалога", "dialogreturncode"} {
			e.Globals[n] = sp("sysenum", "кодвозвратадиалога")
		}
		// кнопки вопроса (ПоказатьВопрос: ответ пользователя при записи сценария – первая кнопка режима)
		for _, n := range []string{"режимдиалогавопрос", "questiondialogmode"} {
			e.Globals[n] = sp("sysenum", "режимдиалогавопрос")
		}
	}
	e.Pretty, e.AddedAttrs = map[Key2]string{}, py.NewDict[string, *Dict]()
	e.UnnamedIn = py.NewDict[string, int]()
	if m.Kind == "Report" {
		e.Schema = o.Report
	}
	e.SettingData = map[string]any{}
	e.Session = map[string]any{}
	for k, v := range o.Session.All() {
		e.Session[py.Lower(k)] = v
	}
	e.SessionDate = o.SessionDate
	e.parsed = map[string]any{}
	e.Sample = sample
	e.PredefinedFn = o.Predefined
	e.extFacts, e.extLineSeen, e.extWatched = o.Facts, nil, nil
	if base.Ext && o.Facts != nil && o.Facts.Reuse != nil && !truthy(sample) {
		e.extReuse = o.Facts.Reuse
		e.extReuseRec = e.extReuse.recording()
	}
	if e.Trace != nil && truthy(dictGet(sample, "cells")) {
		e.Trace.Cells = NewCells(e.Trace)
	}
	// факты конфигурации (основной язык, дерево подсистем, коллекции объектов метаданных по каталогу): в режиме
	// примера – из sample, под exact – из facts вызывающего; нет – {}
	switch {
	case truthy(sample):
		e.Facts = sample
	case o.Exact && o.Facts != nil:
		e.Facts = o.Facts.dict()
	default:
		e.Facts = NewDict()
	}
	// допущения сценария о значениях, которых исполнитель не знает (impact: значения перебора правки) – под exact; не
	// путать с режимом допущений 1Yes.Flow (Assume, AssumeCond)
	e.AssumeValues = map[ModKey]map[string]base.Value{}
	e.assumeOf = nil
	e.assumeSeen = nil
	if o.Exact && !truthy(sample) && o.Facts != nil {
		e.AssumeValues = Assumptions(o.Facts.Assume)
		if base.Ext && len(e.AssumeValues) > 0 {
			e.assumeSeen = o.Facts.AssumeSeen
		}
	}
	if e.RecordsOn() {
		for k, v := range RecordEnums {
			e.Globals[k] = v // виды движения регистров: наборы записей (rt/posting.go)
		}
	}
	e.Budgets = base.Budgets[:]
	e.PendingForms = []PendingForm{}
	e.TmpPut = NewSet[string]()
	if on {
		e.Boost = base.Budgets[0] * base.SampleBudgetX
		e.MetaOf, _ = dictGet(sample, "meta_of").(*MetaOf)
		if e.MetaOf == nil {
			e.MetaOf = &MetaOf{Of: func(string, string) *meta.Meta { return nil }}
		}
		e.SampleK, e.SampleNotes, e.DcUnknown = map[string]int{}, []string{}, [][2]string{}
		for _, x := range []struct{ n, name string }{
			{"типлинииячейкитабличногодокумента spreadsheetdocumentcelllinetype", "типлинии"},
			{"горизонтальноеположение horizontalalign", "горизонтальноеположение"},
			{"вертикальноеположение verticalalign", "вертикальноеположение"},
			{"типразмещениятекстатабличногодокумента spreadsheetdocumenttextplacementtype", "размещениетекста"},
			{"ориентациястраницы pageorientation", "ориентациястраницы"},
			{"обходрезультатазапроса queryresultiteration", "обходрезультата"},
			{"типзаполненияобластитабличногодокумента spreadsheetdocumentareafilltype", "типзаполнения"}} {
			g(x.n, sp("sysenum", x.name))
		}
	}
	_, isDict := dictGet(sample, "sources").(*Dict)
	e.Track = on && isDict
	if e.Track {
		e.initTrack(sample)
	}
	return e
}

// initTrack – часть __init__ примера мастера (track).
func (e *Engine) initTrack(sample *Dict) {
	e.SrcAnswers = py.NewDict[string, any]()
	for k, v := range dictGet(sample, "sources").(*Dict).All() {
		e.SrcAnswers.Set(py.Lower(k), v)
	}
	e.Src, e.SrcVals, e.SrcLog = py.NewDict[string, *Dict](), py.NewDict[SrcValKey, base.Value](), []SrcLogEntry{}
	e.SrcPos, e.SrcDec, e.Settings = []int{}, py.NewDict[SrcDecKey, [][2]int](), py.NewDict[string, *Dict]()
	e.ScenN, e.ScenLabel = map[string]int{}, map[Key2]string{}
	e.RecInfo, e.RecSets = py.NewDict[Key2, *Dict](), py.NewDict[RecSetKey, *Dict]()
	e.RecData, e.Demand = listsOf(dictGet(sample, "sets")), listsOf(dictGet(sample, "demand"))
	e.SetReads = py.NewDict[string, *Dict]()
	e.RegRows = py.NewDict[string, []*py.Dict[string, base.Value]]()
	// записи регистров базы примера, которые записал код наборами записей (rt/sample_regs.go)
	e.BaseRegs = py.NewDict[Key2, baseRows]()
	e.Derived = NewSet[string]()
	for _, x := range anyList(dictGet(sample, "derived")) {
		e.Derived.Add(py.Lower(x.(string)))
	}
	e.RegFirst = NewSet[string]()
	e.DerReads = py.NewDict[string, *Dict]()
	for _, x := range anyList(dictGet(sample, "derived_set")) {
		t := anyList(x)
		reg := py.Lower(t[0].(string))
		row := py.NewDict[string, base.Value]()
		for _, part := range t[1:3] {
			if d, ok := part.(*Dict); ok {
				for k, v := range d.All() {
					row.Set(k, v)
				}
			}
		}
		got, _ := e.RegRows.Get(reg)
		e.RegRows.Set(reg, append(got, row))
	}
	e.RecPres = py.NewDict[Key2, string]()
	e.WholeKnown = py.NewDict[string, *Dict]()
	if d, ok := dictGet(sample, "whole").(*Dict); ok {
		for k, v := range d.All() {
			if x, ok := v.(*Dict); ok {
				e.WholeKnown.Set(k, x.Copy())
			}
		}
	}
	e.WholeReads = py.NewDict[string, *Set[string]]()
	e.RecVals, e.RegRecs = NewSet[Key2](), map[string]map[string]int{}
	e.QExt, e.QExtUsed, e.QExtAll = py.NewDict[string, any](), NewSet[string](), py.NewDict[string, any]()
	e.QRel, e.QKnownOnly, e.DcRel = false, false, false
	e.QExtTpl, e.QHints, e.FactRecs = py.NewDict[string, any](), py.NewDict[Key2, []string](), map[Key2]base.Value{}
}

// dictGet – (d or {}).get(k).
func dictGet(d *Dict, k string) any {
	v, _ := d.Get(k)
	return v
}

// listsOf – {str(k).lower(): v for k, v in (x or {}).items() if isinstance(v, list)}.
func listsOf(x any) *py.Dict[string, []any] {
	out := py.NewDict[string, []any]()
	if d, ok := x.(*Dict); ok {
		for k, v := range d.All() {
			if l, ok := v.([]any); ok {
				out.Set(py.Lower(k), l)
			}
		}
	}
	return out
}

// anyList – x or () как список (кортежи и списки JSON – []any; строки – []string).
func anyList(x any) []any {
	switch v := x.(type) {
	case []any:
		return v
	case []string:
		out := make([]any, len(v))
		for i, s := range v {
			out[i] = s
		}
		return out
	case *Set[string]:
		return anyList(v.Items())
	}
	return nil
}

// splitNames – names.split().
func splitNames(s string) []string {
	var out []string
	start := -1
	for i, r := range s {
		if py.IsSpace(r) {
			if start >= 0 {
				out = append(out, s[start:i])
				start = -1
			}
		} else if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		out = append(out, s[start:])
	}
	return out
}

// Rt – состояние base прогона.
func (e *Engine) Rt() *base.Rt { return e.sh.Rt }

// Shared – общее для повторов run.
func (e *Engine) Shared() *Shared { return e.sh }

// Base – обёртка для функций base (base.Engine).
func (e *Engine) Base() base.Engine { return baseEng{e} }

// baseEng – base.Engine поверх Engine: имена интерфейса совпали бы с полями Engine (Track, Sample, Journal ...),
// поэтому реализует обёртка; методы только передают вызов (docs/interpreter.md, раздел 5).
type baseEng struct{ *Engine }

func (b baseEng) Rt() *base.Rt                                   { return b.Engine.sh.Rt }
func (b baseEng) ToStr(v base.Value, st *base.State) base.Value  { return b.Engine.ToStr(v, st) }
func (b baseEng) TypeOf(v base.Value, st *base.State) base.Value { return b.Engine.TypeOf(v, st) }
func (b baseEng) Right(key, text string, def base.Value) base.Value {
	return b.Engine.Right(key, text, def)
}
func (b baseEng) FoOn(name string) bool { return b.Engine.FoOn(name) }
func (b baseEng) FoLog(name string)     { b.Engine.FoLog = append(b.Engine.FoLog, name) }
func (b baseEng) Journal() bool         { return b.Engine.Journal != JournalOff }
func (b baseEng) Seen(kind, key, name string, on base.Value) {
	b.Engine.Seen(kind, key, name, on, nil)
}
func (b baseEng) FoValue(name string) base.Value { return b.Engine.FoValue(name) }
func (b baseEng) BaseLive() bool                 { return b.Engine.BaseLive() }
func (b baseEng) Track() bool                    { return b.Engine.Track }
func (b baseEng) Sample() bool                   { return truthy(b.Engine.Sample) }

// SampleLanguage – sample["language"][0] у примера мастера ("" – нет).
func (b baseEng) SampleLanguage() string {
	if !b.Engine.Track {
		return ""
	}
	if l := anyList(dictGet(b.Engine.Sample, "language")); len(l) > 0 {
		s, _ := l[0].(string)
		return s
	}
	return ""
}
func (b baseEng) Predef(name string) base.Value { return b.Engine.Predef(name) }
func (b baseEng) FillProps(v []base.Value, st *base.State) base.Value {
	return b.Engine.FillProps(v, st)
}
func (b baseEng) FromFormAttr(v base.Value, st *base.State) base.Value {
	return b.Engine.FromFormAttr(v, st)
}
func (b baseEng) Evaluate(v base.Value, st *base.State) base.Value { return b.Engine.Evaluate(v, st) }
func (b baseEng) ToFormAttr(v base.Value, name string, st *base.State) base.Value {
	return b.Engine.ToFormAttr(v, name, st)
}
func (b baseEng) UnknownCall(a []bsl.Expr, st *base.State) base.Value {
	return b.Engine.UnknownCall(a, st, nil, nil)
}
func (b baseEng) SessionDate() (base.Value, bool) {
	if b.Engine.SessionDate == nil {
		return nil, false
	}
	return b.Engine.SessionDate, true
}
func (b baseEng) Written() bool                      { return b.Engine.Written }
func (b baseEng) SafeMode(st *base.State) base.Value { return b.Engine.SafeMode(st) }
func (b baseEng) SetSafeMode(v base.Value, st *base.State) base.Value {
	b.Engine.SetSafeMode(v, st)
	return nil
}
func (b baseEng) Messages() bool                          { return b.Engine.Messages != 0 }
func (b baseEng) ExclusiveMode(st *base.State) base.Value { return b.Engine.ExclusiveMode(st) }
func (b baseEng) SetExclusiveMode(v base.Value, st *base.State) base.Value {
	b.Engine.SetExclusiveMode(v, st)
	return nil
}
func (b baseEng) SessionFn(key string) base.Value { return b.Engine.SessionFn(key) }
func (b baseEng) Tries() int                      { return b.Engine.Tries }
func (b baseEng) QAttr(ref base.Value, key string, isBase bool) base.Value {
	return b.Engine.QAttr(ref, key, isBase)
}
