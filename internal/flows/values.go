// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/values.py: значения выражений BSL по потоку данных, без исполнения – что может лежать в
// переменной в точке процедуры. Общий вывод типа объекта для impact – по разбору ядра (core/bsl), а не по тексту:
//
//   - значение переменной – присваивания, которые доходят до точки по веткам Если, циклам и Попытке (Возврат,
//     Прервать, Продолжить, ВызватьИсключение обрывают путь; в Исключение доходит любая точка Попытки);
//   - результат функции – все её Возврат с аргументами вызова на месте параметров, на любую глубину (valFuncDepth):
//     функция модуля, общего модуля, модуля менеджера, экспортная модуля объекта;
//   - параметр процедуры, с которой начали, – ("param", номер, проверки типа на пути), выведенное из него – ("pv",):
//     значение ставят вызывающие (impact считает то же выражение с их аргументами);
//   - элемент коллекции – из коллекции: строка таблицы запроса, табличной части, таблицы формы, таблицы и массива,
//     собранных кодом (Добавить, Вставить, Поле = ..., ЗаполнитьЗначенияСвойств), пара Соответствия и Структуры;
//   - колонка запроса – по тексту этого запроса (Новый Запрос(Текст), Запрос.Текст = ..., сложение строк,
//     СтрЗаменить): пакет и номер его запроса, временные таблицы, ОБЪЕДИНИТЬ, вложенный запрос, ВЫРАЗИТЬ, ЕСТЬNULL,
//     ВЫБОР, разыменование, отбор «ССЫЛКА» в ГДЕ; поле таблицы – по метаданным;
//   - реквизит объекта, ссылки, колонка табличной части – по метаданным (и определяемым типам); реквизит формы – по
//     Form.xml;
//   - чего не вычислить – ("?",): impact угадывает тип эвристиками и помечает угадку.
//
// Значения (Val, кортежи Python); тип объекта – Typ (вид, имя в нижнем регистре), имя "*" – любой объект вида:
// ("obj", тип, новый, как) – объект (новый: True – СоздатьДокумент, Скопировать; False – ПолучитьОбъект; None –
// неизвестно); ("ref", тип, как) – ссылка; ("fdata", тип) – данные формы объекта; ("mgrs", вид), ("mgr", тип) –
// менеджеры; ("cmod", путь) – общий модуль; ("form", путь) – форма; ("recset",), ("moves", тип) – набор записей и
// движения; ("tab", источник), ("row", источник[, проверки полей]) – таблица и её строка, источник – ("q", текст,
// номер), ("ts", тип, часть), ("form", путь, имя) или коллекция ("heap", ...); ("res", текст, номер), ("sel", текст,
// номер), ("batch", текст) – результат, выборка, пакет запроса; ("heap", контекст, место, вид) – Массив, Структура,
// Соответствие, ТаблицаЗначений, Запрос; ("elems", значения), ("kv", (ключи, значения)); ("s", текст) – строка,
// неизвестная часть – "\x00"; ("type", имя); ("param", номер, проверки), ("pv",), ("?",).
//
// ValFlow – вывод с памятью на прогон: не для параллельных вызовов (у каждого потока impact – свой ValFlow).
// Функции пакета без ValFlow – чистые. Порядок перебора наборов – по ключу значения (values_val.go).
package flows

import (
	"errors"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	valFuncDepth  = 5     // вложенных результатов функций
	valLoops      = 4     // проходов тела цикла до неподвижной точки
	valWideN      = 40    // значений у выражения – дальше только объекты, ссылки, параметры и «неизвестно»
	valTextsN     = 8     // вариантов строки при сложении и замене
	valQueryDepth = 6     // временных таблиц и вложенных запросов в глубину
	valPasses     = 8     // проходов цикла зависимостей до неподвижной точки, дальше – «неизвестно»
	valWidenFrom  = 2     // с этого прохода новое в меняющемся значении цикла – только конечное (valWiden)
	valPaths      = 64    // путей через проверки типа к полю (under) – дальше проверки не применяются
	valScanDepth  = 3     // вложенных процедур, куда коллекция уходит аргументом, – дальше её содержимое неполное
	valFuel       = 10000 // вычислений на один запрос (reaching, value) – дальше «неизвестно»
	valChecked    = 8     // наборов проверок типа у одного параметра – дальше один, с проверками всех путей (cap)
	valInit       = -1    // определение «значение на входе процедуры»; меньше – проверка типа ветки (guards)
)

var valAtInit = []int{valInit}

var (
	valDirKind = func() map[string]string {
		m := map[string]string{}
		for k, v := range source.TypeDirs.All() {
			m[v] = k
		}
		return m
	}()
	valKinds  = func() []string { return append(ObjNames.Keys(), RegNames.Keys()...) }()
	valIsKind = func() map[string]bool {
		m := map[string]bool{}
		for _, k := range valKinds {
			m[k] = true
		}
		return m
	}()
	valFills     = setOf("добавить", "add", "вставить", "insert") // методы, кладущие значение в коллекцию
	valCopyProps = setOf("заполнитьзначениясвойств", "fillpropertyvalues")
	valDataKinds = setOf("DataProcessor", "Report") // объект без записи: реквизиты и ТЧ – по метаданным
	// ValManagers – имя менеджера в нижнем регистре → вид (документы → Document).
	ValManagers = func() map[string]string {
		m := map[string]string{}
		for k, v := range ObjNames.All() {
			m[py.Lower(v[0])] = k
		}
		for k, v := range RegNames.All() {
			m[py.Lower(v[1])] = k
		}
		for _, k := range valKinds {
			d, _ := source.TypeDirs.Get(k)
			m[py.Lower(d)] = k
		}
		return m
	}()
	// valSingle – вид по-русски и по-английски в нижнем регистре → вид (документ, document → Document).
	valSingle = func() map[string]string {
		m := map[string]string{}
		for ru, k := range source.RuTypes.All() {
			if valIsKind[k] {
				m[py.Lower(ru)] = k
			}
		}
		for _, k := range valKinds {
			m[py.Lower(k)] = k
		}
		return m
	}()
	valTypeName  = pyre.MustCompile(`(?:cfg:)?(\w+?)(Объект|Ссылка|Object|Ref)?\.(\w+)`, pyre.I)
	valFormItem  = pyre.MustCompile(`<(?:Attribute|Column)\s+name="(\w+)"`, pyre.I)
	valFormTag   = pyre.MustCompile(`<(/?)(Attribute|Column|AdditionalColumns)\b([^>]*?)(/?)>`, 0)
	valFormTable = pyre.MustCompile(`ValueTable|ValueTree|DynamicList|TabularSection|FormDataCollection|FormDataTree`, 0)
	valV8Type    = pyre.MustCompile(`<v8:Type(?:Set)?>([^<]+)</v8:Type(?:Set)?>`, 0)
	valRefType   = pyre.MustCompile(`(\w+)Ref(?:\.(\w+))?$`, 0)
	valFormName  = pyre.MustCompile(`\s(?:name|table)="([^"]*)"`, 0)
	valDefType   = pyre.MustCompile(`cfg:DefinedType\.(\w+)`, 0)
	valObjModule = pyre.MustCompile(`/(\w+)/([^/]+)/Ext/ObjectModule\.bsl$`, 0)
	valObjectT   = pyre.MustCompile(`(\w+)Object\.(\w+)$`, 0)
	valRecordT   = pyre.MustCompile(`Record(?:Manager|Set)\.`, 0)
	valPlainT    = pyre.MustCompile(`xs:|cfg:EnumRef\.`, 0)
	// поля без объекта у любой таблицы: стандартные реквизиты-примитивы
	valStdNone = setOf("дата", "date", "номер", "number", "проведен", "posted", "пометкаудаления", "deletionmark",
		"код", "code", "наименование", "description", "номерстроки", "linenumber", "период", "period", "активность",
		"active", "видвижения", "recordtype", "предопределенный", "predefined", "этогруппа", "isfolder",
		"версияданных", "dataversion", "имяпредопределенныхданных", "predefineddataname")
	valCreate = setOf("создатьдокумент", "создатьэлемент", "создатьгруппу", "создатьсчет", "создатьвидрасчета",
		"создатьбизнеспроцесс", "создатьзадачу", "создатьузел", "createdocument", "createitem", "createfolder",
		"createaccount", "createcalculationtype", "createbusinessprocess", "createtask", "createnode")
	// элемент выборки менеджера – как ссылка: Ссылка, реквизиты, ПолучитьОбъект
	valRefs = setOf("получитьссылку", "пустаяссылка", "getref", "emptyref", "выбрать", "выбратьиерархически",
		"select", "selecthierarchically")
	valRecords = setOf("создатьнаборзаписей", "createrecordset", "создатьменеджерзаписи", "createrecordmanager")
	// ValObjPlatform – методы объекта платформы без объекта в результате (OBJ_PLATFORM).
	ValObjPlatform = setOf("записать", "write", "проверитьзаполнение", "checkfilling", "заполнить", "fill",
		"прочитать", "read", "заблокировать", "lock", "разблокировать", "unlock", "заблокирован", "islocked",
		"этоновый", "isnew", "удалить", "delete", "установитьпометкуудаления", "setdeletionmark",
		"установитьссылкунового", "setnewobjectref", "модифицированность", "modified", "метаданные", "metadata",
		"установитьновыйномер", "setnewnumber", "установитьновыйкод", "setnewcode", "провести", "отменитьпроведение")
	valHeaps = map[string]string{"массив": "массив", "array": "массив", "структура": "структура",
		"structure": "структура", "соответствие": "соответствие", "map": "соответствие",
		"таблицазначений": "таблица", "valuetable": "таблица", "запрос": "запрос", "query": "запрос"}
	// глобальные функции платформы без объекта в результате
	valPure = setOf("значениезаполнено", "valueisfilled", "стрнайти", "strfind", "стрдлина", "strlen", "стршаблон",
		"strtemplate", "нстр", "nstr", "формат", "format", "строка", "string", "число", "number", "булево", "boolean",
		"дата", "date", "текущаядата", "currentdate", "текущаядатасеанса", "currentsessiondate", "лев", "left",
		"прав", "right", "сред", "mid", "сокрлп", "trimall", "сокрл", "triml", "сокрп", "trimr", "врег", "upper",
		"нрег", "lower", "трег", "title", "окр", "round", "цел", "int", "мин", "min", "макс", "max", "типзнч",
		"typeof", "представление", "presentation", "пустаястрока", "isblankstring", "символы", "chars", "символ",
		"char")
	// глобальные имена, которые не общие модули
	valGlobals = setOf("метаданные", "metadata", "параметрысеанса", "sessionparameters", "константы", "constants",
		"перечисления", "enums", "элементы", "items", "параметры", "parameters", "обработки", "dataprocessors",
		"отчеты", "reports", "истина", "ложь", "неопределено", "символы", "chars")
	// значения из конечного набора (типы конфигурации, параметры): цикл зависимостей с ними сходится
	valBounded = setOf("obj", "ref", "param", "pv", "?", "mgr", "mgrs", "type", "cmod", "form", "fdata", "recset",
		"moves")
)

// ValIndex – исходники для вывода (impact.Index): тексты сторон «до» и «после», метаданные объектов, каталог
// исходников «до». Методы могут звать из разных ValFlow параллельно.
type ValIndex interface {
	// Text – текст файла (путь от корня репозитория) на стороне "before" | "after"; "" – файла нет.
	Text(path, side string) string
	// Edited – path in ix.edited: модуль правки (сторона "after" – его текст после).
	Edited(path string) bool
	// Meta – метаданные объекта с расширениями | nil – нет объекта.
	Meta(kind, name string) (*meta.Meta, error)
	// Root – корень выгрузки «до» (src/cf).
	Root() string
	// ProperName – имя объекта так, как оно в конфигурации.
	ProperName(kind, name string) (string, error)
	// DefinedType – XML определяемого типа; ok=false – нет (или Repo без определяемых типов).
	DefinedType(name string) (string, bool, error)
	// Catalog – каталог исходников (Repo.catalog) | nil – его нет.
	Catalog() (*source.Catalog, error)
	// Commons – память ValCommonPath на этот ix.
	Commons() *ValCommons
}

// valFail – исключение Python, которое вывод не ловит (ошибка исходников, разбора метаданных): уходит к вызывающему
// через panic до границы ValFlow.
type valFail struct{ err error }

func valMust[T any](v T, err error) T {
	if err != nil {
		panic(valFail{err})
	}
	return v
}

// valCatch – ошибка из valFail (граница ValFlow); иная паника – дальше.
func valCatch(err *error) {
	if r := recover(); r != nil {
		f, ok := r.(valFail)
		if !ok {
			panic(r)
		}
		*err = f.err
	}
}

// ---------- типы ----------

type valTypeOf struct {
	t       Typ
	obj, ok bool
}

var valTypeCache sync.Map // имя → valTypeOf (lru_cache type_of)

// ValTypeOf – type_of: имя типа («ДокументОбъект.Имя», «cfg:DocumentRef.Имя», «Документ.Имя») → (вид, имя в нижнем
// регистре), объект ли; ok=false – не объект и не регистр.
func ValTypeOf(name string) (Typ, bool, bool) {
	if x, ok := valTypeCache.Load(name); ok {
		r := x.(valTypeOf)
		return r.t, r.obj, r.ok
	}
	var r valTypeOf
	if m := valTypeName.FullMatch(py.Strip(name)); m != nil {
		if kind, ok := valSingle[py.Lower(m.Group(1))]; ok {
			g2 := py.Lower(m.Group(2))
			r = valTypeOf{Typ{kind, py.Lower(m.Group(3))}, g2 == "объект" || g2 == "object", true}
		}
	}
	valTypeCache.Store(name, r)
	return r.t, r.obj, r.ok
}

// ValRefTypes – ref_types: типы реквизита (cfg:DocumentRef.Имя) → ссылки на объекты (по возрастанию); набор типов без
// имени (cfg:DocumentRef – любой документ) – (вид, "*"), cfg:AnyRef – ("*", "*").
func ValRefTypes(types []string) []Typ {
	var out []Typ
	for _, x := range types {
		m := valRefType.Search(x)
		if m == nil {
			continue
		}
		g2, has2 := m.GroupOK(2)
		if ObjNames.Has(m.Group(1)) {
			n := "*"
			if has2 && g2 != "" {
				n = py.Lower(g2)
			}
			out = append(out, Typ{m.Group(1), n})
		} else if m.Group(1) == "Any" && g2 == "" {
			out = append(out, Typ{"*", "*"})
		}
	}
	return valTyps(out)
}

// valTyps – типы по возрастанию, без повторов (set типов Python, перебор – по ключу).
func valTyps(ts []Typ) []Typ {
	if len(ts) < 2 {
		return ts
	}
	sortTyps(ts)
	out := ts[:1]
	for _, t := range ts[1:] {
		if t != out[len(out)-1] {
			out = append(out, t)
		}
	}
	return out
}

func sortTyps(ts []Typ) {
	for i := 1; i < len(ts); i++ {
		for j := i; j > 0 && typLess(ts[j], ts[j-1]); j-- {
			ts[j], ts[j-1] = ts[j-1], ts[j]
		}
	}
}

func typLess(a, b Typ) bool {
	if a.Kind != b.Kind {
		return a.Kind < b.Kind
	}
	return a.Name < b.Name
}

func hasTyp(ts []Typ, t Typ) bool {
	for _, x := range ts {
		if x == t {
			return true
		}
	}
	return false
}

// ValFormNames – form_names: модуль формы → {имя реквизита формы или колонки его таблицы в нижнем регистре: [типы]}
// из Form.xml.
func ValFormNames(ix ValIndex, path string) *py.Dict[string, []string] {
	out := py.NewDict[string, []string]()
	if !strings.HasSuffix(path, "/Ext/Form/Module.bsl") {
		return out
	}
	x := ix.Text(path[:len(path)-len("Form/Module.bsl")]+"Form.xml", "before")
	marks := valFormItem.FindIter(x)
	for i, m := range marks {
		end := len(x)
		if i+1 < len(marks) {
			end = marks[i+1].Start(0)
		}
		body := x[m.End(0):end]
		typ := ""
		if strings.Contains(body, "<Type>") {
			typ, _, _ = strings.Cut(body, "</Type>")
		}
		k := py.Lower(m.Group(1))
		got, _ := out.Get(k)
		out.Set(k, append(got, valV8Type.FindAll(typ)...))
	}
	return out
}

// valFormKey – ключ form_items: (таблица | None, имя).
type valFormKey struct {
	table    string
	hasTable bool
	name     string
}

// valFormItems – form_items: модуль формы → {(таблица, имя): [типы]} из Form.xml, имена в нижнем регистре:
// реквизит формы – (None, имя), колонка таблицы-реквизита – (реквизит, колонка), дополнительная колонка табличной
// части – («объект.товары», колонка).
func valFormItems(ix ValIndex, path string) map[valFormKey][]string {
	out := map[valFormKey][]string{}
	if !strings.HasSuffix(path, "/Ext/Form/Module.bsl") {
		return out
	}
	x := ix.Text(path[:len(path)-len("Form/Module.bsl")]+"Form.xml", "before")
	var open []string
	tags := valFormTag.FindIter(x)
	for i, m := range tags {
		closing, tag, attrs, empty := m.Group(1), m.Group(2), m.Group(3), m.Group(4)
		if closing != "" {
			if len(open) > 0 {
				open = open[:len(open)-1]
			}
			continue
		}
		name := ""
		if n := valFormName.Search(attrs); n != nil {
			name = py.Lower(n.Group(1))
		}
		if tag != "AdditionalColumns" {
			end := len(x)
			if i+1 < len(tags) {
				end = tags[i+1].Start(0)
			}
			body := x[m.End(0):end]
			typ := ""
			if strings.Contains(body, "<Type>") {
				typ, _, _ = strings.Cut(body, "</Type>")
			}
			k := valFormKey{name: name}
			if len(open) > 0 {
				k.table, k.hasTable = open[len(open)-1], true
			}
			out[k] = append(out[k], valV8Type.FindAll(typ)...)
			if out[k] == nil {
				out[k] = []string{}
			}
		}
		if empty == "" {
			open = append(open, name)
		}
	}
	return out
}

// ValColTypes – col_types: типы объектов в поле col таблицы (вид, имя, табличная часть или виртуальная таблица
// регистра); ok=false – поля нет в метаданных (или тип – характеристика): неизвестно. Ссылка – сам объект (и у строки
// табличной части), Регистратор – документы правки, у которых регистр в движениях, Родитель и Владелец – по иерархии
// и владельцам, стандартные реквизиты-примитивы – пусто. affected – (вид, Имя) объектов правки.
func ValColTypes(ix ValIndex, kind, name, part, col string, affected [][2]string) ([]Typ, bool, error) {
	var out []Typ
	var ok bool
	err := func() (err error) {
		defer valCatch(&err)
		out, ok = valColTypes(ix, kind, name, part, col, affected)
		return nil
	}()
	return out, ok, err
}

func valColTypes(ix ValIndex, kind, name, part, col string, affected [][2]string) ([]Typ, bool) {
	c := py.Lower(col)
	if (c == "ссылка" || c == "ref") && ObjNames.Has(kind) {
		return []Typ{{kind, py.Lower(name)}}, true
	}
	if (c == "регистратор" || c == "recorder") && RegNames.Has(kind) {
		reg := py.Lower(kind + "." + name)
		var out []Typ
		for _, t := range affected {
			if t[0] != "Document" {
				continue
			}
			m := valMust(ix.Meta(t[0], t[1]))
			if m == nil {
				continue
			}
			for _, r := range m.RegisterRecords {
				if py.Lower(r) == reg {
					out = append(out, Typ{t[0], py.Lower(t[1])})
					break
				}
			}
		}
		return valTyps(out), true
	}
	if valStdNone[c] {
		return nil, true
	}
	m := valMust(ix.Meta(kind, name))
	if (c == "родитель" || c == "parent") && m != nil && m.Hierarchical {
		return []Typ{{kind, py.Lower(name)}}, true
	}
	if (c == "владелец" || c == "owner") && m != nil && len(m.Owners) > 0 {
		var out []Typ
		for _, o := range m.Owners {
			if t, _, ok := ValTypeOf(o); ok {
				out = append(out, t)
			}
		}
		return valTyps(out), true
	}
	if m == nil {
		return nil, false
	}
	var ts *meta.TS
	if part != "" {
		for n, t := range m.TS.All() {
			if py.Lower(n) == py.Lower(part) {
				ts = t
				break
			}
		}
	}
	attrs := m.Attrs
	if ts != nil {
		attrs = ts.Cols
	}
	for n, a := range attrs.All() {
		if py.Lower(n) == c {
			return valAttrTypes(ix, a.Types)
		}
	}
	return nil, false
}

// valAttrTypes – _types: типы реквизита → ссылки; определяемый тип – по его XML; характеристика – неизвестно.
func valAttrTypes(ix ValIndex, types []string) ([]Typ, bool) {
	out := ValRefTypes(types)
	for _, x := range types {
		if m := valDefType.FullMatch(x); m != nil {
			got, _, err := ix.DefinedType(m.Group(1))
			if err != nil {
				panic(valFail{err})
			}
			if got == "" {
				return nil, false
			}
			out = valTyps(append(out, ValRefTypes(valV8Type.FindAll(got))...))
		} else if strings.HasPrefix(x, "cfg:Characteristic.") {
			return nil, false
		}
	}
	return out, true
}

// ---------- общие модули ----------

// ValCommons – память ValCommonPath на ix (_COMMONS): имя в нижнем регистре → путь модуля | "" – нет модуля.
type ValCommons struct {
	mu sync.Mutex
	m  map[string]string
}

// ValCatalog – catalog(repo): каталог исходников | nil – его нет (ошибка исходников – тоже nil, без памяти).
func ValCatalog(ix ValIndex) (*source.Catalog, error) {
	c, err := ix.Catalog()
	var se *source.SourceError
	if errors.As(err, &se) {
		return nil, nil
	}
	return c, err
}

// ValCommonPath – common_path: модуль общего модуля по имени в любом регистре (код зовёт его как угодно, каталог –
// как в конфигурации) | "" – такого нет. Память – на ix.
func ValCommonPath(ix ValIndex, name string) (string, error) {
	memo, key := ix.Commons(), py.Lower(name)
	memo.mu.Lock()
	got, ok := memo.m[key]
	memo.mu.Unlock()
	if ok {
		return got, nil
	}
	c, err := ValCatalog(ix)
	if err != nil {
		return "", err
	}
	proper := ""
	if c != nil && c.Common != nil {
		proper, _ = c.Common.Get(key)
	}
	if proper == "" {
		if proper, err = ix.ProperName("CommonModule", name); err != nil {
			return "", err
		}
	}
	path := ix.Root() + "/CommonModules/" + proper + "/Ext/Module.bsl"
	if ix.Text(path, "before") == "" {
		path = ""
	}
	memo.mu.Lock()
	defer memo.mu.Unlock()
	if memo.m == nil {
		memo.m = map[string]string{}
	}
	if old, ok := memo.m[key]; ok {
		return old, nil
	}
	memo.m[key] = path
	return path, nil
}
