// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/impact.py
//
// Влияние правки вне формы объекта: где ещё код конфигурации пишет объекты, которых касается правка, и что правка
// меняет в каждом таком месте (регламентные задания, обработки, общие модули – со своим контекстом записи). Один
// механизм на любую правку:
//
//  1. затронутые объекты (touched) – модуль объекта которых правка меняет, и те, чьи обработчики доходят до изменённых
//     процедур общих модулей и модулей менеджеров (вызовы вверх до impDepth уровней, подписки на события);
//  2. места, где код пишет такой объект (sites): файлы – буквальным поиском имени объекта и экспортных методов его
//     модуля на коммите графа (Searcher), тип объекта переменной – по потоку значений (ValFlow) или по присваиваниям
//     в тексте, контекст места – что код ставит объекту до операции;
//  3. каждый контекст – прогон ядра до и после правки (Scenario, "code"), разница фактов (DiffFacts); и при значениях,
//     с которыми изменённые строки сравнивают реквизит объекта (edit_inputs, witness);
//  4. покрытие: изменённые процедуры, которых не исполнил ни один контекст, места без типа, удаление – «прочитать
//     руками»; откуда место вызывается – вверх до регламентного задания, подписки, формы, сервиса (chain);
//  5. кто читает изменённое (readers): поле объекта и колонка движений регистра, которые изменились в прогоне.
//
// Скорость: прогоны контекстов (до и после правки) – горутинами через par.Map (выдача – в порядке Python), одинаковый
// прогон – один раз (ImpactMemo по SpecKey и модулям правки); путь к правке по коду (_reach) считается, пока идут
// прогоны (прогоны Index не трогают). Поиск по коду – Searcher (потокобезопасный, общий кеш); то, что в Python идёт
// пулом потоков, – горутинами, результат – в порядке Python. Память, от порядка заполнения которой зависит ответ
// (chain – обрыв рекурсии, _Forward – предел FWD на сторону), считается последовательно в порядке Python.
// Глобального изменяемого состояния нет: всё – на вызов Impact (impRun).
//
// Порядок set Python в impact.py – хеши строк и id узлов разбора (значения values): здесь наборы перебираются по
// возрастанию канонического ключа (кортежи – по порядку элементов, значения – Val.Key); стенд ставит Python тот же
// порядок (conform_py/flows_impact.py, PYBUGS.md).
package flows

import (
	"slices"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	impDepth        = 3    // DEPTH: уровней вызовов вверх от изменённой процедуры общего модуля до модуля объекта
	impRoots        = 4    // ROOTS: уровней вверх от места записи до регламентного задания, подписки, формы
	impFiles        = 400  // FILES: файлов-кандидатов на объект
	impContexts     = 120  // CONTEXTS: контекстов на объект
	impChanges      = 14   // CHANGES: изменений в разделе изменения
	impReaders      = 400  // READERS: мест чтения на поле
	impEditInputs   = 3    // EDIT_INPUTS
	impWitnessInps  = 4    // WITNESS_INPUTS
	impReact        = 24   // REACT: мест записи в разделе «если запись откажет»
	impReactCallers = 3    // REACT_CALLERS
	impReach        = 300  // REACH: процедур в разборе пути к правке через вызывающих
	impFwd          = 3000 // FWD: процедур пути вниз от исполненного на сторону правки

	impRanQuery = "\x00запрос"   // RAN_QUERY: decisions – отпечатки текстов запросов
	impPosted   = "\x00движения" // POSTED: вызов обработчиков записи набора платформой после проведения
	impNamed    = "\x00строка"   // NAMED: вызов по имени в строке

	impObjMethod = "экспортный метод объекта – вызывают через объект, по имени не искали" // OBJ_METHOD
	impAny       = "любой объект вида"                                                    // ANY
)

// impPlace – PLACE: основания решения условия, которые ставит само место.
var impPlace = map[string]bool{"код": true, "сценарий": true}

var (
	// REFUSE: отказ записи в коде правки
	impRefuse = pyre.MustCompile(`(?<![\w.])(?:Отказ|Cancel)\s*=\s*(?:Истина|True)\b|(?<![\w.])(?:ВызватьИсключение|Raise)\b|`+
		`[(,]\s*(?:Отказ|Cancel)\s*\)`, pyre.I)
	impBlock = pyre.MustCompile(`(Попытка|Try|Исключение|Except|КонецПопытки|EndTry|Для|For|Пока|While|КонецЦикла|EndDo|`+
		`НачатьТранзакцию|BeginTransaction|ЗафиксироватьТранзакцию|CommitTransaction|ОтменитьТранзакцию|`+
		`RollbackTransaction)(?!\w)`, pyre.I)
	impHandledRe = pyre.MustCompile(`ОтменитьТранзакцию|RollbackTransaction|ВызватьИсключение|Raise|\.(?:Записать|Write)\s*\(|`+
		`(?<![\w.])(?:Продолжить|Continue|Прервать|Break|Возврат|Return)(?!\w)|ЗаписьЖурналаРегистрации|`+
		`WriteLogEvent|Сообщить|Message|=\s*(?:Истина|Ложь|True|False)(?!\w)`, pyre.I)
	impReraise = pyre.MustCompile(`(?<![\w.])(?:ВызватьИсключение|Raise)(?!\w)`, pyre.I)
	impHook    = pyre.MustCompile(`^[ \t]*&[ \t]*(?:Перед|После|Вместо|ИзменениеИКонтроль|Before|After|Around|ChangeAndValidate)\b`+
		`[^\n]*\n(?:[ \t]*&[^\n]*\n)*[ \t]*(?:(?:Асинх|Async)[ \t]+)?(?:Процедура|Функция|Procedure|`+
		`Function)[ \t]+(\w+)`, pyre.I|pyre.M)
	impDirective = pyre.MustCompile(`&[ \t]*(?:НаСервере|НаКлиенте|НаСервереБезКонтекста|НаКлиентеНаСервереБезКонтекста|`+
		`НаКлиентеНаСервере|AtServer|AtClient|AtServerNoContext|AtClientAtServerNoContext|`+
		`AtClientAtServer)`, pyre.I)
	impRegion = pyre.MustCompile(`#[ \t]*(?:Область|КонецОбласти|Region|EndRegion)\b`, pyre.I)
)

const impSaidValue = `(?:(Перечисления|Enums|Справочники|Catalogs|ПланыВидовХарактеристик|ChartsOfCharacteristicTypes)` +
	`\.(\w+)\.(\w+)|ПредопределенноеЗначение\s*\(\s*["'](\w+)\.(\w+)\.(\w+)["']\s*\))`

var (
	impSaidLeft  = pyre.MustCompile(`(?<![\w.])(?:\w+\.)?(\w+)\s*(?:=|<>)\s*`+impSaidValue, pyre.I)
	impSaidRight = pyre.MustCompile(impSaidValue+`\s*(?:=|<>)\s*(?:\w+\.)?(\w+)\b(?!\s*[.(])`, pyre.I)
)

var impSaidKind = map[string]string{"перечисления": "Enum", "enums": "Enum", "перечисление": "Enum", "enum": "Enum",
	"справочники": "Catalog", "catalogs": "Catalog", "справочник": "Catalog", "catalog": "Catalog",
	"планывидовхарактеристик":     "ChartOfCharacteristicTypes",
	"chartsofcharacteristictypes": "ChartOfCharacteristicTypes",
	"планвидовхарактеристик":      "ChartOfCharacteristicTypes",
	"chartofcharacteristictypes":  "ChartOfCharacteristicTypes"}

// impKindOfDir – DIR_TYPE: каталог выгрузки → вид.
var impKindOfDir = func() map[string]string {
	m := map[string]string{}
	for k, v := range source.TypeDirs.All() {
		m[v] = k
	}
	return m
}()

// impRU – RU: вид объекта → по-русски (Document → Документ).
var impRU = func() *py.Dict[string, string] {
	d := py.NewDict[string, string]()
	for k, v := range ObjNames.All() {
		for ru, m := range ManagersRu.All() {
			if m == v[0] {
				d.Set(k, ru)
				break
			}
		}
	}
	return d
}()

func impRu(kind string) string {
	v, ok := impRU.Get(kind)
	if !ok {
		panic(&py.Exc{Type: "KeyError", Msg: py.ReprStr(kind)})
	}
	return v
}

// impByMgr – BY_MGR: менеджер в нижнем регистре → вид (документы → Document).
var impByMgr = func() *py.Dict[string, string] {
	d := py.NewDict[string, string]()
	for k, v := range ObjNames.All() {
		d.Set(py.Lower(v[0]), k)
	}
	return d
}()

// impByRu – BY_RU: вид по-русски, «...Ссылка», «...Объект», менеджер – в нижнем регистре → вид.
var impByRu = func() *py.Dict[string, string] {
	d := py.NewDict[string, string]()
	for k, ru := range impRU.All() {
		d.Set(py.Lower(ru), k)
	}
	for k, ru := range impRU.All() {
		d.Set(py.Lower(ru+"ссылка"), k)
	}
	for k, ru := range impRU.All() {
		d.Set(py.Lower(ru+"объект"), k)
	}
	for k, v := range impByMgr.All() {
		d.Set(k, v)
	}
	return d
}()

// impQueryKind – QUERY_KIND: таблица запроса «Документ.Имя», «РегистрНакопления.Имя» → вид.
var impQueryKind = func() *py.Dict[string, string] {
	d := py.NewDict[string, string]()
	for k, ru := range impRU.All() {
		d.Set(py.Lower(ru), k)
	}
	for k, v := range RegNames.All() {
		d.Set(py.Lower(v[0]), k)
	}
	for _, k := range ObjNames.Keys() {
		d.Set(py.Lower(k), k)
	}
	for _, k := range RegNames.Keys() {
		d.Set(py.Lower(k), k)
	}
	return d
}()

// impRegByMgr – REG_BY_MGR: менеджер регистра в нижнем регистре → вид (регистрысведений → InformationRegister).
var impRegByMgr = func() *py.Dict[string, string] {
	d := py.NewDict[string, string]()
	for k, v := range RegNames.All() {
		d.Set(py.Lower(v[1]), k)
	}
	return d
}()

// impAlt – "|".join(sorted(keys, key=len, reverse=True)): длинные первыми, равные – в порядке ключей.
func impAlt(keys []string) string {
	ks := slices.Clone(keys)
	slices.SortStableFunc(ks, func(a, b string) int { return py.Len(b) - py.Len(a) })
	return strings.Join(ks, "|")
}

var (
	impInto        = pyre.MustCompile(`(?<![\w.])(?:ПОМЕСТИТЬ|INTO)(?!\w)`, pyre.I)
	impColumn      = pyre.MustCompile(`\s*(?:(?:РАЗЛИЧНЫЕ|DISTINCT|РАЗРЕШЕННЫЕ|ALLOWED|(?:ПЕРВЫЕ|TOP)\s+\d+)\s+)*(\w+)\.(\w+)(?:\s+(?:КАК|AS)\s+(\w+))?\s*`, pyre.I)
	impWhere       = pyre.MustCompile(`(?<![\w.])(?:ГДЕ|WHERE)(?!\w)(.*)`, pyre.I|pyre.S)
	impSelectList  = pyre.MustCompile(`(?<![\w.])(?:ВЫБРАТЬ|SELECT)(?!\w)(.*?)(?<![\w.])(?:ИЗ|FROM)(?!\w)`, pyre.I|pyre.S)
	impQueryTable  = pyre.MustCompile(`(?<![\w.])(`+impAlt(impQueryKind.Keys())+`)\.(\w+)(?:\.(\w+))?`, pyre.I)
	impTypeToken   = pyre.MustCompile(`(?<![\w.])(`+impAlt(impByRu.Keys())+`)\.(\w+)`, pyre.I)
	impMetaMention = pyre.MustCompile(`(?<![\w.])(?:Метаданные|Metadata)\.(`+impAlt(impByMgr.Keys())+`)\.(\w+)`,
		pyre.I)
)

const impRowsOf = `([\w.]*?)(\w+)\.(?:НайтиСтроки|Выгрузить|Скопировать|FindRows|Unload|Copy)\s*\(`

var (
	impXML        = []string{"cf/**/*.xml", "cfe/**/*.xml"}
	impRegistrars = []string{"cf/Documents/*.xml", "cfe/*/Documents/*.xml"}
	impExchange   = []string{"cf/ExchangePlans/*/Ext/Content.xml", "cfe/*/ExchangePlans/*/Ext/Content.xml"}
)

// impOps – OPS: метод записи в нижнем регистре → операция (порядок – как у Python: альтернативы регулярок).
var impOps = func() *py.Dict[string, string] {
	d := py.NewDict[string, string]()
	for _, x := range [][2]string{{"записать", "write"}, {"write", "write"},
		{"установитьпометкуудаления", "mark"}, {"setdeletionmark", "mark"},
		{"проверитьзаполнение", "check"}, {"checkfilling", "check"}, {"удалить", "delete"}, {"delete", "delete"}} {
		d.Set(x[0], x[1])
	}
	return d
}()

func impOp(k string) (string, bool) { return impOps.Get(k) }

var (
	impOpCall = pyre.MustCompile(`(?<![\w.])(\w+)\s*\.\s*(`+strings.Join(impOps.Keys(), "|")+
		`)\s*\(([^()]*(?:\([^()]*\)[^()]*)*)\)`, pyre.I)
	impMethodCall = pyre.MustCompile(`(?<![\w.])(\w+)\s*\.\s*(\w+)\s*\(`, 0)
	impCalled     = pyre.MustCompile(`(\w+)\s*\(`, 0)
	impOwnOp      = pyre.MustCompile(`(?<![\w.])(`+strings.Join(impOps.Keys(), "|")+
		`)\s*\(([^()]*(?:\([^()]*\)[^()]*)*)\)`, pyre.I)
	impNotObject = pyre.MustCompile(`СоздатьНаборЗаписей|СоздатьМенеджерЗаписи|Движения\.|Новый\s|РегистрыСведений\.|`+
		`РегистрыНакопления\.|РегистрыБухгалтерии\.|Константы\.|ПолучитьФорму|ОткрытьФорму`, pyre.I)
	impNoValue = pyre.MustCompile(`\s*(?:Неопределено|Undefined|Null)\s*`, pyre.I)
)

var impNewSet = map[string]bool{"создатьнаборзаписей": true, "createrecordset": true, "создатьменеджерзаписи": true,
	"createrecordmanager": true}

const impWriteOp = `\.\s*(?:Записать|УстановитьПометкуУдаления|Write|SetDeletionMark)\s*\(`

// WEAK, SURE: тип угадан или выведен (_typed, _sure)
var (
	impWeak = map[string]bool{"таблица запроса": true, "имя объекта в процедуре": true, "метод модуля объекта": true,
		"имя переменной": true, "метаданные модуля": true, "реквизит с тем же именем": true, "имя реквизита": true,
		impAny: true}
	impSureHow = map[string]bool{"менеджер": true, "тип ссылки": true, "поле запроса": true, "реквизит формы": true,
		"модуль объекта": true, "проверка типа": true, "другой объект": true}
)

const impBranch = `(Если|If|ИначеЕсли|ElsIf|Иначе|Else|КонецЕсли|EndIf|Для|For|Пока|While|КонецЦикла|EndDo|Попытка|Try|` +
	`Исключение|Except|КонецПопытки|EndTry)`

var (
	impFlow       = pyre.MustCompile(impBranch[:len(impBranch)-1]+`|Возврат|Return)(?!\w)`, pyre.I)
	impStatement  = pyre.MustCompile(`(?:^|;|(?<![\w.])(?:Тогда|Then|Иначе|Else|Цикл|Do|Попытка|Try|Исключение|Except))\s*$`, pyre.I)
	impObjBinding = pyre.MustCompile(`\.(?:ПолучитьОбъект|Скопировать|GetObject|Copy)\s*\(|РеквизитФормыВЗначение|`+
		`ДанныеФормыВЗначение|FormAttributeToValue|FormDataToValue`, pyre.I)
)

var (
	impOpens  = map[string]string{"если": "if", "if": "if", "для": "loop", "for": "loop", "пока": "loop", "while": "loop", "попытка": "try", "try": "try"}
	impNexts  = map[string]string{"иначеесли": "if", "elsif": "if", "иначе": "if", "else": "if", "исключение": "try", "except": "try"}
	impCloses = map[string]string{"конецесли": "if", "endif": "if", "конеццикла": "loop", "enddo": "loop", "конецпопытки": "try",
		"endtry": "try"}
)

// impImplied – IMPLIED: операция в коде модуля объекта → обработчики, которые она вызывает (порядок – как у Python).
var impImplied = func() *py.Dict[string, []string] {
	d := py.NewDict[string, []string]()
	d.Set("check", []string{"обработкапроверкизаполнения", "fillcheckprocessing"})
	d.Set("write", []string{"передзаписью", "beforewrite", "призаписи", "onwrite", "обработкапроведения", "posting",
		"обработкаудаленияпроведения", "undoposting", "приустановкеновогономера", "onsetnewnumber"})
	d.Set("mark", []string{"передзаписью", "beforewrite", "призаписи", "onwrite", "обработкаудаленияпроведения",
		"undoposting"})
	d.Set("delete", []string{"передудалением", "beforedelete"})
	return d
}()

func impImpliedOf(op string) []string { v, _ := impImplied.Get(op); return v }

var impEvents = map[string]bool{"передзаписью": true, "призаписи": true, "обработкапроведения": true,
	"обработкаудаленияпроведения": true, "передудалением": true, "обработказаполнения": true,
	"обработкапроверкизаполнения": true, "прикопировании": true, "приустановкеновогономера": true,
	"beforewrite": true, "onwrite": true, "posting": true, "undoposting": true, "beforedelete": true, "filling": true,
	"fillcheckprocessing": true}

var impStd = map[string]bool{"ссылка": true, "дата": true, "номер": true, "проведен": true, "пометкаудаления": true,
	"обменданными": true, "дополнительныесвойства": true, "движения": true, "записать": true,
	"установитьпометкуудаления": true, "проверитьзаполнение": true, "заполнить": true, "скопировать": true,
	"удалить": true, "этоновый": true, "модифицированность": true, "прочитать": true, "заблокировать": true,
	"разблокировать": true, "заблокирован": true, "установитьссылкунового": true, "получитьссылкунового": true,
	"метаданные": true, "код": true, "наименование": true, "родитель": true, "владелец": true, "этогруппа": true,
	"предопределенный": true, "версияданных": true, "ref": true, "date": true, "number": true, "posted": true,
	"deletionmark": true, "dataexchange": true, "additionalproperties": true, "write": true, "fill": true,
	"copy": true, "isnew": true, "metadata": true, "description": true, "code": true}

var impSkipAttrs = map[string]bool{"обменданными": true, "дополнительныесвойства": true, "пометкаудаления": true,
	"проведен": true, "ссылка": true}

var impPredef = map[string]string{"перечисление": "Перечисления", "справочник": "Справочники",
	"планвидовхарактеристик": "ПланыВидовХарактеристик"}

// impServiceOf – SERVICES: модули, процедуры которых зовёт внешняя система.
var impServiceOf = map[string]string{"HTTPServices": "HTTP-сервис", "WebServices": "Web-сервис"}

var (
	impQuery   = pyre.MustCompile(`<query>.*?</query>`, pyre.S)
	impVirtual = `(?:НачальныйОстаток|КонечныйОстаток|Остаток|Оборот|Приход|Расход)?(?:Дт|Кт)?`
)

var impClause = pyre.MustCompile(`(?<![\w.&])(ВЫБРАТЬ|SELECT|ГДЕ|WHERE|ИМЕЮЩИЕ|HAVING|ИЗ|FROM|СОЕДИНЕНИЕ|JOIN|ПО|ON|BY|`+
	`СГРУППИРОВАТЬ|GROUP|УПОРЯДОЧИТЬ|ORDER|ИТОГИ|TOTALS|ВЫБОР|CASE|КОГДА|WHEN|ТОГДА|THEN|ИНАЧЕ|`+
	`ELSE|КОНЕЦ|END)(?!\w)`, pyre.I)

// impClasses – CLASSES: имена классов метаданных в нижнем регистре.
var impClasses = func() map[string]bool {
	m := map[string]bool{}
	for k, v := range ManagersRu.All() {
		m[py.Lower(k)], m[py.Lower(v)] = true, true
	}
	for _, k := range ObjNames.Keys() {
		m[py.Lower(k)] = true
	}
	for _, k := range RegNames.Keys() {
		m[py.Lower(k)] = true
	}
	return m
}()

var impSource = func() *pyre.Regexp {
	seen := map[string]bool{}
	var ks []string
	for _, k := range append(append(ManagersRu.Keys(), ObjNames.Keys()...), RegNames.Keys()...) {
		if !seen[k] {
			seen[k] = true
			ks = append(ks, k)
		}
	}
	slices.Sort(ks) // set Python: порядок равных по длине не важен – совпасть могут лишь одинаковые
	return pyre.MustCompile(`(?<![\w.])(`+impAlt(ks)+`)\.(\w+)((?:\.\w+)*)\s*(?:\([^()]*(?:\([^()]*\)[^()]*)*\))?\s+(?:КАК|AS)\s+(\w+)`,
		pyre.I)
}()

var impSearchRe = pyre.MustCompile(`НайтиПо\w+|НайтиСтроки|\.Найти\s*\(|Отбор\.|УстановитьПараметр|FindBy\w+|FindRows|`+
	`Filter\.|SetParameter`, pyre.I)

// impBase – BASE: прогон «из кода» – как у карты.
func impBase() Spec {
	return canon.O("form", nil, "change", []any{}, "write", false, "post", false, "session_date", nil,
		"fo", canon.Obj{}, "flow", false, "fo_consts", true)
}

// ---------- API ----------

// ImpactOpts – параметры ImpactRun и ImpactOver (необязательные).
type ImpactOpts struct {
	// Procs – горутин на прогоны контекстов (<= 0 – GOMAXPROCS).
	Procs int
	// Run – прогон сценария (scenario.run); nil – Scenario. Стенд подставляет свой (порядок множеств итога).
	Run func(repo *source.Repo, spec Spec) (*Run, error)
	// Memo – память прогонов контекстов (_BEFORE Python: черновики одной задачи, повторная проверка, Run и Over
	// одной правки); nil – своя на вызов.
	Memo *ImpactMemo
	// Search – кеш поиска по коду; nil – Searches.
	Search *Searcher
	// ExtFormWords – (только Go, base.Ext) слова XML форм, которые меняет правка ветки (в нижнем регистре): её
	// метаданные прогон не применяет, а обработчик, который назначает форма ветки, вызван (extDead)
	ExtFormWords map[string]bool
	// ExtSites – (только Go, base.Ext) число контекстов, как только найдены места записи (прогоны до этого идут только
	// наперёд); ошибка обрывает ImpactRun ею – engine check: тяжёлый отчёт уходит на машину с большим числом ядер
	ExtSites func(contexts int) error
	// ExtShard – (только Go, base.Ext) раздача прогонов контекстов по экземплярам исполнителя (ext_shard.go); nil – все
	// здесь
	ExtShard *ExtShard
}

// ImpactMemo – прогоны контекстов по входу: (исходники, сценарий – SpecKey, модули правки) → то, что impact берёт
// у прогона (факты, решения условий, сбой, исполненные и вызванные процедуры). Одинаковый прогон – один раз, и в
// параллельных горутинах; сбой не запоминается (мог быть от сети, как _remember Python). Потокобезопасна.
type ImpactMemo struct {
	mu   sync.Mutex
	runs map[impMemoKey]*impMemoEntry
	in   impIntern // строки итогов прогонов – по одной на значение
}

// NewImpactMemo – пустая память прогонов.
func NewImpactMemo() *ImpactMemo { return &ImpactMemo{runs: map[impMemoKey]*impMemoEntry{}} }
