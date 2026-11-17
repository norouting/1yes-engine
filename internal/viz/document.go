// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/document.py
//
// Схема объекта для 1Yes.Flow, сценарий «Документ», слой метаданных (без исполнения кода): объект в центре и то, что
// прямо с ним связано, – граф узлов и связей для отрисовки (формат – docs/flow.md engine). Вокруг объекта – четыре
// группы (#composition, #behavior, #links, #environment), в каждой – свои группы (CATS). Структура – из XML объекта и
// модулей на коммите графа, описания, события с описаниями и права ролей – из графа метаданных (graph.go), без него
// схема та же, только без описаний и ролей. Группы LAZY требуют поиска по всей конфигурации – их узлы отдаёт Expand.
package viz

import (
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/querylin"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	// Version – формат схемы; меняется – кеш групп по запросу на диске сбрасывается.
	Version   = 5
	Writers   = 7                 // поиск «Кто пишет» (writers.go): меняется – его кеш сбрасывается
	repoTTL   = 60 * time.Second  // коммит графа перепроверяется не чаще
	buildTTL  = 300 * time.Second // собранная схема объекта в памяти процесса
	subsGroup = 2                 // подписок у события столько и больше – они в группе «Подписки» внутри события
)

// Kind – вид метаданных → вид узла схемы.
var Kind = map[string]string{"Document": "document", "Catalog": "catalog", "Enum": "enum",
	"ChartOfCharacteristicTypes": "chart", "ChartOfAccounts": "accounts", "ChartOfCalculationTypes": "calctypes",
	"AccumulationRegister": "register", "InformationRegister": "register", "AccountingRegister": "register",
	"CalculationRegister": "register", "BusinessProcess": "process", "Task": "task", "ExchangePlan": "exchange",
	"Report": "report", "DocumentJournal": "journal", "DataProcessor": "processor", "CommonForm": "form",
	"ScheduledJob": "job", "Constant": "constant"}

// TypeTitle – вид метаданных словами.
var TypeTitle = map[string]string{"Document": "Документ", "Catalog": "Справочник", "Enum": "Перечисление",
	"ChartOfCharacteristicTypes": "План видов характеристик", "ChartOfAccounts": "План счетов",
	"ChartOfCalculationTypes": "План видов расчета", "AccumulationRegister": "Регистр накопления",
	"InformationRegister": "Регистр сведений", "AccountingRegister": "Регистр бухгалтерии",
	"CalculationRegister": "Регистр расчета", "BusinessProcess": "Бизнес-процесс", "Task": "Задача",
	"ExchangePlan": "План обмена", "Report": "Отчет", "DocumentJournal": "Журнал документов",
	"DataProcessor": "Обработка", "CommonForm": "Общая форма", "ScheduledJob": "Регламентное задание",
	"EventSubscription": "Подписка на событие", "CommonModule": "Общий модуль", "CommonCommand": "Общая команда",
	"Constant": "Константа"}

var refTypes = func() map[string]string {
	out := map[string]string{}
	for _, t := range []string{"Catalog", "Document", "Enum", "ChartOfCharacteristicTypes", "ChartOfAccounts",
		"ChartOfCalculationTypes", "BusinessProcess", "Task", "ExchangePlan"} {
		out[t+"Ref"] = t
	}
	return out
}()

var queryTable = map[string]string{"AccumulationRegister": "РегистрНакопления",
	"InformationRegister": "РегистрСведений", "AccountingRegister": "РегистрБухгалтерии",
	"CalculationRegister": "РегистрРасчета"}

// Event – событие объекта: имя (как в подписках и графе), обработчик в модуле, модуль (object | manager).
type Event struct{ Name, Proc, Module string }

// Events – события объекта в порядке вызова платформой, затем события менеджера.
var Events = []Event{{"Filling", "ОбработкаЗаполнения", "object"}, {"OnCopy", "ПриКопировании", "object"},
	{"FillCheckProcessing", "ОбработкаПроверкиЗаполнения", "object"}, {"BeforeWrite", "ПередЗаписью", "object"},
	{"OnSetNewNumber", "ПриУстановкеНовогоНомера", "object"}, {"OnSetNewCode", "ПриУстановкеНовогоКода", "object"},
	{"OnWrite", "ПриЗаписи", "object"}, {"Posting", "ОбработкаПроведения", "object"},
	{"UndoPosting", "ОбработкаУдаленияПроведения", "object"}, {"BeforeDelete", "ПередУдалением", "object"},
	{"FormGetProcessing", "ОбработкаПолученияФормы", "manager"},
	{"ChoiceDataGetProcessing", "ОбработкаПолученияДанныхВыбора", "manager"},
	{"PresentationGetProcessing", "ОбработкаПолученияПредставления", "manager"},
	{"PresentationFieldsGetProcessing", "ОбработкаПолученияПолейПредставления", "manager"}}

var eventByProc = func() map[string]Event {
	out := map[string]Event{}
	for _, e := range Events {
		out[py.Lower(e.Proc)] = e
	}
	return out
}()

var intercept = map[string]string{"перед": "перед", "после": "после", "вместо": "вместо",
	"изменениеиконтроль": "изменение и контроль", "before": "перед", "after": "после", "around": "вместо",
	"changeandvalidate": "изменение и контроль"}

var templateType = map[string]string{"SpreadsheetDocument": "табличный документ",
	"DataCompositionSchema": "схема компоновки данных", "TextDocument": "текстовый документ",
	"BinaryData": "двоичные данные", "HTMLDocument": "HTML", "GeographicalSchema": "географическая схема",
	"GraphicalSchema": "графическая схема", "ActiveDocument": "активный документ",
	"DataCompositionAppearanceTemplate": "макет оформления"}

var commandGroup = map[string]string{"NavigationPanelImportant": "панель навигации, важное",
	"NavigationPanelOrdinary": "панель навигации", "NavigationPanelSeeAlso": "панель навигации, см. также",
	"ActionsPanelCreate": "панель действий, создать", "ActionsPanelReports": "панель действий, отчеты",
	"ActionsPanelTools": "панель действий, сервис", "FormNavigationPanelImportant": "панель навигации формы, важное",
	"FormNavigationPanelGoTo":     "панель навигации формы, перейти",
	"FormNavigationPanelSeeAlso":  "панель навигации формы, см. также",
	"FormCommandBarImportant":     "командная панель формы, важное",
	"FormCommandBarCreateBasedOn": "командная панель формы, создать на основании"}

// top – группы вокруг объекта; cats – группы внутри: ключ → заголовок и в какой из четырёх.
var top = map[string]string{"composition": "Состав", "behavior": "Поведение", "links": "Связи",
	"environment": "Окружение"}

type catInfo struct{ title, group string }

var cats = map[string]catInfo{"attrs": {"Реквизиты и табличные части", "composition"},
	"attrs.header": {"Реквизиты", "composition"}, "attrs.tables": {"Табличные части", "composition"},
	"forms": {"Формы", "composition"}, "events": {"События", "behavior"}, "posting": {"Проведение", "behavior"},
	"based_on": {"Ввод на основании", "links"}, "based_on.from": {"Из чего вводится", "links"},
	"based_on.to": {"Что вводится из него", "links"}, "journals": {"Журналы документов", "links"},
	"reports": {"Отчеты по его регистрам", "links"}, "reads": {"Что читает", "links"},
	// регистр (kinds.go): поля сразу вокруг объекта; кто пишет – регистраторы, вручную, другие записи; кто читает
	"dims": {"Измерения", "composition"}, "key": {"Ключ записи", "composition"},
	"resources": {"Ресурсы", "composition"}, "fields": {"Реквизиты", "composition"},
	"writes": {"Кто пишет", "links"}, "registrars": {"Документы-регистраторы", "links"},
	"manual": {"Вручную", "links"}, "writers": {"Другие записи", "links"},
	"readers": {"Кто читает", "links"}, "read_by": {"Отчеты", "links"},
	// справочник: реквизиты группами карточки, предопределенные, владелец и подчиненные, где используется
	"predefined": {"Предопределенные", "composition"}, "owners": {"Владелец", "links"},
	"owned": {"Владелец для", "links"}, "used": {"Где используется", "links"},
	// перечисление: значения, где хранится
	"values": {"Значения", "composition"}, "values.rest": {"Остальные значения", "composition"},
	"stored": {"Где хранится", "links"},
	// регламентное задание: что делает, когда работает, где настраивают
	"does": {"Что делает", "behavior"}, "when": {"Когда работает", "environment"},
	"where": {"Где настраивают", "links"},
	// отчёт (viz.report): поля, параметры и варианты схемы компоновки; откуда открывают
	"dcs_fields": {"Поля", "composition"}, "params": {"Параметры", "composition"},
	"variants": {"Варианты", "composition"}, "opened": {"Откуда открывают", "links"},
	"roles":   {"Роли", "environment"},
	"options": {"Функциональные опции", "environment"}, "templates": {"Макеты", "environment"},
	"commands": {"Команды", "environment"}}

// Lazy – группы, которым нужен поиск по всей конфигурации: узлы – отдельным запросом (Expand); ещё – группы, которые
// приходят в ответе такого запроса (LazyIn: «used.Document» – документы, которые ссылаются на справочник) и значения
// перечисления («где проверяется»).
var Lazy = []string{"based_on.to", "journals", "reports", "writers", "read_by", "registrars", "owned", "used", "stored",
	"does", "when", "where", "opened"}

// LazyIn – начала ключей групп, которые приходят в ответе запроса (LAZY_IN).
var LazyIn = []string{"used.", "stored.", "value."}

// OldLazy – группы документа и регистра (_lazy); остальные раскрывает kinds.go.
var OldLazy = []string{"based_on.to", "journals", "reports", "writers", "read_by"}

// ruOf – EN_RU (writers, записи): вид по-русски (Document → Документ).
var ruOf = func() map[string]string {
	out := map[string]string{}
	for k, v := range source.RuTypes.All() {
		out[v] = k
	}
	return out
}()

// ruOfDoc – RU_OF: ruOf и виды, которых нет в RU_TYPES ядра.
var ruOfDoc = func() map[string]string {
	out := map[string]string{}
	for k, v := range ruOf {
		out[k] = v
	}
	out["ScheduledJob"], out["Constant"] = "РегламентноеЗадание", "Константа"
	return out
}()

// vizTypes – VIZ_TYPES: виды, которых нет в TYPE_DIRS ядра (ParseRef): имя → вид; vizDirs – VIZ_DIRS: вид → папка.
var (
	vizTypes = map[string]string{"РегламентноеЗадание": "ScheduledJob", "ScheduledJob": "ScheduledJob"}
	vizDirs  = map[string]string{"ScheduledJob": "ScheduledJobs", "Constant": "Constants"}
)

var rightsOrderShort = []string{"Read", "Insert", "Update", "Posting", "Delete"}

var rightsShort = map[string]string{"Read": "чтение", "Insert": "добавление", "Update": "изменение",
	"Posting": "проведение", "Delete": "удаление"}

var (
	reRefOf     = pyre.MustCompile(`cfg:(\w+)\.(.+)$`, 0)
	reProcDecl  = pyre.MustCompile(`(?i)(?:асинх\s+|async\s+)?(?:процедура|функция|procedure|function)\s+([^\W\d]\w*)\s*\(`, 0)
	reSubName   = pyre.MustCompile(`<EventSubscription>([^<]+)</EventSubscription>`, 0)
	reDefSet    = pyre.MustCompile(`<v8:TypeSet>cfg:DefinedType\.([^<]+)</v8:TypeSet>`, 0)
	reV8Type    = pyre.MustCompile(`<v8:Type>cfg:([^<]+)</v8:Type>`, 0)
	reV8TypeSet = pyre.MustCompile(`<v8:TypeSet>cfg:([^<]+)</v8:TypeSet>`, 0)
	reEvent     = pyre.MustCompile(`<Event>([^<]*)</Event>`, 0)
	reHandler   = pyre.MustCompile(`<Handler>([^<]*)</Handler>`, 0)
	reSynonym   = pyre.MustCompile(`<Synonym>.*?<v8:content>([^<]*)</v8:content>`, pyre.S)
	reVersion   = pyre.MustCompile(`<Version>([^<]*)</Version>`, 0)
	reTplType   = pyre.MustCompile(`<TemplateType>([^<]*)</TemplateType>`, 0)
	reFieldID   = pyre.MustCompile(`((?:Attribute|Dimension|Resource)\.\w+|TabularSection\.\w+(\.Attribute\.\w+)?)`, 0)
	reNoteOpen  = pyre.MustCompile(`&(\w+)\s*\(\s*"`, 0)
	reNoteFull  = pyre.MustCompile(`&(\w+)\s*\(\s*"([^"]+)"`, 0)
)

type repoHit struct {
	repo *source.Repo
	at   time.Time
}

type builtHit struct {
	out canon.Obj
	at  time.Time
}

var (
	cacheMu sync.Mutex
	repos   = map[string]repoHit{}
	built   = map[[4]string]builtHit{}
)

// RepoOf – repo_of: конфигурация по repository_id; коммит графа перепроверяется не чаще repoTTL.
func RepoOf(name string) (*source.Repo, error) {
	cacheMu.Lock()
	hit, ok := repos[name]
	cacheMu.Unlock()
	if ok && time.Since(hit.at) < repoTTL {
		return hit.repo, nil
	}
	repo, err := source.New(name, false)
	if err != nil {
		return nil, err
	}
	cacheMu.Lock()
	repos[name] = repoHit{repo, time.Now()}
	cacheMu.Unlock()
	return repo, nil
}

// ResetCaches – сброс собранных схем и конфигураций процесса (стенд: состояние с нуля на вход).
func ResetCaches() {
	cacheMu.Lock()
	repos = map[string]repoHit{}
	built = map[[4]string]builtHit{}
	cacheMu.Unlock()
	ResetGraphMemo()
}

// Find – find: объекты для схемы по словам: [{type, name, title, kind, type_title, ref}]; регламентные задания (их нет
// в каталоге ядра) – по имени словами, не больше jobsFound в конце списка.
func Find(repo *source.Repo, query string, limit int) ([]any, error) {
	out, err := findObjects(repo, query, limit)
	if err != nil {
		return nil, err
	}
	var words []string
	for _, w := range strings.Fields(source.Norm(query)) {
		if py.Len(w) > 1 {
			words = append(words, w)
		}
	}
	names, err := ScheduledJobs(repo)
	if err != nil {
		return nil, err
	}
	type job struct {
		score int
		n     string
	}
	var jobs []job
	for _, n := range names {
		hay := source.Norm(source.Humanize(n) + " " + n)
		score := 0
		for _, w := range words {
			if strings.Contains(hay, w) {
				score += 2
			}
		}
		for _, w := range words {
			if py.Len(w) > 4 && strings.Contains(hay, py.Slice(w, 0, 5)) {
				score++
			}
		}
		if score != 0 {
			jobs = append(jobs, job{score, n})
		}
	}
	sort.SliceStable(jobs, func(i, j int) bool {
		if jobs[i].score != jobs[j].score {
			return jobs[i].score > jobs[j].score
		}
		return jobs[i].n < jobs[j].n
	})
	jobs = jobs[:min(len(jobs), jobsFound)]
	keep := min(len(out), max(0, limit-len(jobs)))
	out = out[:keep]
	for _, j := range jobs {
		out = append(out, canon.O("type", "ScheduledJob", "name", j.n, "title", source.Humanize(j.n), "kind", "job",
			"type_title", TypeTitle["ScheduledJob"], "ref", "ScheduledJob."+j.n))
	}
	return out, nil
}

// jobsFound – JOBS_FOUND: регламентных заданий в выдаче Find – не больше.
const jobsFound = 5

var reScheduledJob = pyre.MustCompile(`<ScheduledJob>([^<]+)</ScheduledJob>`, 0)

// ScheduledJobs – scheduled_jobs: имена регламентных заданий конфигурации (Configuration.xml).
func ScheduledJobs(repo *source.Repo) ([]string, error) {
	x, _, err := repo.Read("Configuration.xml", "")
	if err != nil {
		return nil, err
	}
	if i := strings.Index(x, "<ChildObjects>"); i >= 0 {
		x = x[i+len("<ChildObjects>"):]
	}
	return reScheduledJob.FindAll(x), nil
}

func findObjects(repo *source.Repo, query string, limit int) ([]any, error) {
	syn, err := repo.Synonyms()
	if err != nil {
		return nil, err
	}
	objs, err := source.FindObjects(repo, query, nil, limit)
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, o := range objs {
		k, ok := Kind[o.Type]
		if !ok || o.Type == "CommonForm" {
			continue
		}
		title, _ := syn.Get(o)
		if title == "" {
			title = source.Humanize(o.Name)
		}
		out = append(out, canon.O("type", o.Type, "name", o.Name, "title", title, "kind", k,
			"type_title", typeTitle(o.Type), "ref", o.Type+"."+o.Name))
	}
	return out, nil
}

func typeTitle(t string) string {
	if v, ok := TypeTitle[t]; ok {
		return v
	}
	return t
}

func kindOf(t string) string {
	if v, ok := Kind[t]; ok {
		return v
	}
	return "object"
}

// ---------- узлы и связи ----------

// Schema – узлы и связи схемы (порядок – как их добавили).
type Schema struct {
	Root  string
	Nodes *py.Dict[string, D]
	Edges *py.Dict[string, D]
}

// NewSchema – пустая схема объекта root.
func NewSchema(root string) *Schema {
	return &Schema{Root: root, Nodes: py.NewDict[string, D](), Edges: py.NewDict[string, D]()}
}

// blank – v in (None, "", [], {}).
func blank(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return x == ""
	case []any:
		return len(x) == 0
	case []string:
		return len(x) == 0
	case canon.Obj:
		return len(x) == 0
	case D:
		return x.Len() == 0
	}
	return false
}

// Node – узел nid (уже есть – дописываются только новые ключи): kw – пары ключ, значение; пустые не пишутся.
func (s *Schema) Node(nid, kind, title string, kw ...any) D {
	n, ok := s.Nodes.Get(nid)
	if !ok {
		n = newD("id", nid, "kind", kind, "title", title)
		s.Nodes.Set(nid, n)
	}
	for i := 0; i < len(kw); i += 2 {
		if v := kw[i+1]; !blank(v) {
			n.SetDefault(kw[i].(string), v)
		}
	}
	return n
}

// Edge – связь src → dst вида kind (одна на тройку).
func (s *Schema) Edge(src, dst, kind, label string) D {
	eid := src + "|" + kind + "|" + dst
	e, ok := s.Edges.Get(eid)
	if !ok {
		e = newD("id", eid, "from", src, "to", dst, "kind", kind)
		if label != "" {
			e.Set("label", label)
		}
		s.Edges.Set(eid, e)
	}
	return e
}

// Member – узел входит в контейнер: связь «in» (у ввода на основании – «basis» и «based»).
func (s *Schema) Member(container, nid, label, kind string) D {
	if kind == "" {
		kind = "in"
	}
	return s.Edge(container, nid, kind, label)
}

// Out – схема словарём: strict – только связи между узлами схемы; extra – пары ключ, значение в конец.
func (s *Schema) Out(strict bool, extra ...any) canon.Obj {
	nodes := make([]any, 0, s.Nodes.Len())
	for _, n := range s.Nodes.All() {
		nodes = append(nodes, n)
	}
	edges := []any{}
	for _, e := range s.Edges.All() {
		if !strict || s.Nodes.Has(pyStr(jget(e, "from"))) && s.Nodes.Has(pyStr(jget(e, "to"))) {
			edges = append(edges, e)
		}
	}
	out := canon.O("nodes", nodes, "edges", edges)
	for i := 0; i < len(extra); i += 2 {
		out = append(out, canon.KV{K: extra[i].(string), V: extra[i+1]})
	}
	return ToObj(out).(canon.Obj)
}

// ToObj – словари узлов (D) → canon.Obj вглубь: значение для canon и json.dumps.
func ToObj(v any) any {
	switch x := v.(type) {
	case D:
		out := make(canon.Obj, 0, x.Len())
		for k, e := range x.All() {
			out = append(out, canon.KV{K: k, V: ToObj(e)})
		}
		return out
	case canon.Obj:
		out := make(canon.Obj, len(x))
		for i, kv := range x {
			out[i] = canon.KV{K: kv.K, V: ToObj(kv.V)}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = ToObj(e)
		}
		return out
	}
	return v
}

func refOf(t string) (string, string, bool) {
	m := reRefOf.Match(t)
	if m == nil {
		return "", "", false
	}
	rt, ok := refTypes[m.Group(1)]
	if !ok {
		return "", "", false
	}
	return rt, m.Group(2), true
}

type synFunc func(t, n string) string

// typeText – _type_text: тип реквизита словами.
func typeText(a *meta.Attr, syn synFunc) string {
	var words []string
	for _, t := range a.Types {
		if rt, rn, ok := refOf(t); ok {
			words = append(words, TypeTitle[rt]+" «"+syn(rt, rn)+"»")
			continue
		}
		switch {
		case t == "xs:string":
			w := "Строка"
			if a.Unlimited {
				w += " (неограниченная)"
			} else if a.Length != nil && *a.Length != 0 {
				w += " (" + itoa(*a.Length) + ")"
			}
			words = append(words, w)
		case t == "xs:decimal":
			w := "Число"
			d, f := a.Digits, a.Fraction
			if d != nil && *d != 0 && f != nil && *f != 0 {
				w += " (" + itoa(*d) + ", " + itoa(*f) + ")"
			} else if d != nil && *d != 0 {
				w += " (" + itoa(*d) + ")"
			}
			words = append(words, w)
		case t == "xs:boolean":
			words = append(words, "Булево")
		case t == "xs:dateTime":
			if a.DateTime {
				words = append(words, "Дата и время")
			} else {
				words = append(words, "Дата")
			}
		case t == "v8:ValueStorage":
			words = append(words, "Хранилище значения")
		case t == "v8:UUID":
			words = append(words, "Уникальный идентификатор")
		case strings.HasPrefix(t, "cfg:Characteristic."):
			words = append(words, "Характеристика «"+strings.SplitN(t, ".", 2)[1]+"»")
		case strings.HasPrefix(t, "cfg:DefinedType."):
			words = append(words, "Определяемый тип «"+strings.SplitN(t, ".", 2)[1]+"»")
		default:
			p := strings.SplitN(t, ":", 2)
			words = append(words, p[len(p)-1])
		}
	}
	if len(words) > 3 {
		return "Составной (" + itoa(len(words)) + " типов)"
	}
	if len(words) == 0 {
		return ""
	}
	if len(words) > 1 {
		return "Составной: " + strings.Join(words, ", ")
	}
	return words[0]
}

type command struct {
	name    any // nil – None (findtext без Name)
	synonym string
	group   string
}

// objectExtra – то, чего нет в meta.LoadMeta: основания, команды, макеты, проведение и нумерация, пояснение.
type objectExtra struct {
	basedOn     []string
	explanation string
	comment     string
	props       map[string]string
	commands    []command
	templates   []string
}

func objectExtraOf(text string) (*objectExtra, error) {
	root, err := etree.FromText(text)
	if err != nil {
		return nil, err
	}
	if len(root.Children) == 0 {
		return nil, py.Raise("IndexError", "child index out of range")
	}
	obj := root.Children[0]
	props := obj.Find("{*}Properties")
	if props == nil {
		return nil, py.Raise("AttributeError", "'NoneType' object has no attribute 'findall'")
	}
	out := &objectExtra{basedOn: []string{}, props: map[string]string{}, commands: []command{}, templates: []string{}}
	for _, x := range props.FindAll("{*}BasedOn/{*}Item") {
		if s := py.Strip(x.Text); s != "" {
			out.basedOn = append(out.basedOn, s)
		}
	}
	out.explanation = meta.Content(props.Find("{*}Explanation"))
	out.comment = props.FindTextOr("{*}Comment", "")
	for _, tag := range []string{"Posting", "RealTimePosting", "RegisterRecordsDeletion", "RegisterRecordsWritingOnPost",
		"PostInPrivilegedMode", "UnpostInPrivilegedMode", "Autonumbering", "NumberPeriodicity", "CheckUnique",
		"NumberType", "NumberLength", "CodeLength", "Hierarchical"} {
		if v := props.FindTextOr("{*}"+tag, ""); v != "" {
			out.props[tag] = v
		}
	}
	if child := obj.Find("{*}ChildObjects"); child != nil {
		for _, ch := range child.Children {
			tag, ok := etree.Local(ch.Tag)
			if !ok {
				return nil, py.Raise("IndexError", "list index out of range")
			}
			switch tag {
			case "Template":
				out.templates = append(out.templates, py.Strip(ch.Text))
			case "Command":
				if p := ch.Find("{*}Properties"); p != nil {
					var name any
					if v, ok := p.FindText("{*}Name"); ok {
						name = v
					}
					out.commands = append(out.commands, command{name, meta.Content(p.Find("{*}Synonym")),
						p.FindTextOr("{*}Group", "")})
				}
			}
		}
	}
	return out, nil
}

type procDecl struct {
	name  string
	line  int
	notes []string
}

// procs – _procs: процедуры и функции модуля: имя, строка объявления, аннотации перед ней.
func procs(text string) []procDecl {
	var out []procDecl
	var notes []string
	for i, line := range py.SplitLines(text) {
		s := py.Strip(line)
		if strings.HasPrefix(s, "&") {
			notes = append(notes, s)
			continue
		}
		if m := reProcDecl.Match(s); m != nil {
			out = append(out, procDecl{m.Group(1), i + 1, notes})
		}
		if s != "" && !strings.HasPrefix(s, "//") {
			notes = nil
		}
	}
	return out
}

// eventSubscriptions – event_subscriptions: подписки на события конфигурации и расширений – [{name, synonym, event,
// handler, types}], один раз на коммит.
func eventSubscriptions(repo *source.Repo) ([]any, error) {
	v, err := repo.Cached("_viz/event_subscriptions_v"+itoa(Version)+".json", func() (any, error) {
		cfg, _, err := repo.Read("Configuration.xml", "")
		if err != nil {
			return nil, err
		}
		type base struct{ base, text string }
		bases := []base{{"", cfg}}
		exts, err := repo.InExt("Configuration.xml")
		if err != nil {
			return nil, err
		}
		for _, e := range exts {
			bases = append(bases, base{repo.ExtRoot + "/" + e.Ext, e.Text})
		}
		type item struct{ base, name string }
		var items []item
		for _, b := range bases {
			for _, n := range reSubName.FindAll(b.text) {
				items = append(items, item{b.base, n})
			}
		}
		texts, err := source.Pmap(items, func(it item) (string, error) {
			s, _, err := repo.Read("EventSubscriptions/"+it.name+".xml", it.base)
			return s, err
		})
		if err != nil {
			return nil, err
		}
		defSet := map[string]bool{}
		for _, x := range texts {
			for _, n := range reDefSet.FindAll(x) {
				defSet[n] = true
			}
		}
		defined := make([]string, 0, len(defSet))
		for n := range defSet {
			defined = append(defined, n)
		}
		slices.Sort(defined)
		dts, err := source.Pmap(defined, func(n string) ([]string, error) {
			s, _, err := repo.DefinedType(n)
			return reV8Type.FindAll(s), err
		})
		if err != nil {
			return nil, err
		}
		dtypes := map[string][]string{}
		for i, n := range defined {
			dtypes[n] = dts[i]
		}
		var out []canon.Obj
		seen := map[string]bool{}
		for i, it := range items {
			x := texts[i]
			if seen[py.Lower(it.name)] {
				continue
			}
			seen[py.Lower(it.name)] = true
			ev, h := reEvent.Search(x), reHandler.Search(x)
			src := ""
			if _, rest, ok := strings.Cut(x, "<Source>"); ok {
				src, _, _ = strings.Cut(rest, "</Source>")
			}
			types := reV8Type.FindAll(src)
			for _, s := range reV8TypeSet.FindAll(src) {
				if strings.HasPrefix(s, "DefinedType.") {
					types = append(types, dtypes[strings.SplitN(s, ".", 2)[1]]...)
				} else {
					types = append(types, s)
				}
			}
			syn := ""
			if m := reSynonym.Search(x); m != nil {
				syn = m.Group(1)
			}
			if ev != nil && h != nil && strings.HasPrefix(h.Group(1), "CommonModule.") {
				out = append(out, canon.O("name", it.name, "synonym", syn, "event", ev.Group(1), "handler", h.Group(1),
					"types", sortedSet(types)))
			}
		}
		sort.SliceStable(out, func(i, j int) bool { return jget(out[i], "name").(string) < jget(out[j], "name").(string) })
		res := make([]any, len(out))
		for i, o := range out {
			res[i] = o
		}
		return res, nil
	})
	if err != nil {
		return nil, err
	}
	return jlist(v), nil
}

func sortedSet(xs []string) []string {
	set := map[string]bool{}
	out := []string{}
	for _, x := range xs {
		if !set[x] {
			set[x] = true
			out = append(out, x)
		}
	}
	slices.Sort(out)
	return out
}

// ---------- сборка ----------

// ParseRef – parse_ref: «Вид.Имя» объекта схемы → (Type, Name): виды ядра (source.ParseObject) и регламентное
// задание – его в TYPE_DIRS ядра нет, XML – ScheduledJobs/<Имя>.xml.
func ParseRef(ref string) (string, string, error) {
	head, rest, _ := strings.Cut(ref, ".")
	if t, ok := vizTypes[head]; ok {
		name, _, _ := strings.Cut(rest, ".")
		return t, name, nil
	}
	t, name, _, err := source.ParseObject(ref)
	return t, name, err
}

// objectXML – object_xml: XML объекта, и вида, которого нет в TYPE_DIRS ядра (регламентное задание); ok=false – нет.
func objectXML(repo *source.Repo, t, name string) (string, bool, error) {
	if d, ok := vizDirs[t]; ok {
		return repo.Read(d+"/"+name+".xml", "")
	}
	return repo.ObjectXML(t, name)
}

// properRef – ParseRef и имя как в конфигурации (proper_name – у видов ядра).
func properRef(repo *source.Repo, ref string) (string, string, error) {
	t, name, err := ParseRef(ref)
	if err != nil {
		return "", "", err
	}
	if source.TypeDirs.Has(t) {
		name, err = repo.ProperName(t, name)
	}
	return t, name, err
}

// Build – build: схема объекта (Тип.Имя, по-русски или по-английски) – слой метаданных; группы Lazy – без узлов,
// с "expand": "lazy". Документ и виды без своего графа – шаблоном документа; регистр, справочник, перечисление,
// регламентное задание, отчёт – своими группами (kinds.go, report.go). Ошибка – *py.Exc / *source.SourceError, как
// исключение Python.
func Build(repo *source.Repo, ref string) (out canon.Obj, err error) {
	t, name, err := properRef(repo, ref)
	if err != nil {
		return nil, err
	}
	key := [4]string{repo.Name, repo.Sha, t, name}
	cacheMu.Lock()
	hit, ok := built[key]
	cacheMu.Unlock()
	if ok && time.Since(hit.at) < buildTTL {
		return hit.out, nil
	}
	maker := build
	if b, ok := kindBuilders[t]; ok {
		maker = b
	}
	if e := py.Catch(func() { out, err = maker(repo, t, name) }); e != nil {
		return nil, e
	}
	if err != nil {
		return nil, err
	}
	cacheMu.Lock()
	built[key] = builtHit{out, time.Now()}
	cacheMu.Unlock()
	return out, nil
}

func synOf(repo *source.Repo) (synFunc, error) {
	syn, err := repo.Synonyms()
	if err != nil {
		return nil, err
	}
	return func(t, n string) string {
		if v, _ := syn.Get(source.Object{Type: t, Name: n}); v != "" {
			return v
		}
		return source.Humanize(n)
	}, nil
}

type loaded struct {
	meta     *meta.Meta
	extra    *objectExtra
	extNames map[string]bool
}

func load(repo *source.Repo, t, name string) (*loaded, error) {
	xml, ok, err := repo.ObjectXML(t, name)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, &source.SourceError{Msg: typeTitle(t) + " «" + name + "» не найден в конфигурации " + repo.Name}
	}
	exts, err := repo.ObjectXMLExt(t, name)
	if err != nil {
		return nil, err
	}
	texts := []string{xml}
	for _, e := range exts {
		texts = append(texts, e.Text)
	}
	if err := repo.PrefetchDefinedTypes(texts...); err != nil {
		return nil, err
	}
	m, err := meta.LoadMeta(xml)
	if err != nil {
		return nil, err
	}
	if m, err = meta.MergeMeta(m, exts); err != nil {
		return nil, err
	}
	if m, err = meta.ExpandDefinedTypes(m, repo.DefinedType); err != nil {
		return nil, err
	}
	extNames := map[string]bool{}
	for _, e := range exts {
		em, err := meta.LoadMeta(e.Text)
		if err != nil {
			if py.TypeOf(err) == "ParseError" {
				continue
			}
			return nil, err
		}
		for _, n := range em.Attrs.Keys() {
			extNames["Attribute."+n] = true
		}
		for _, n := range em.TS.Keys() {
			extNames["TabularSection."+n] = true
		}
	}
	extra, err := objectExtraOf(xml)
	if err != nil {
		return nil, err
	}
	return &loaded{m, extra, extNames}, nil
}

func rows(rs ...[]any) []any {
	out := make([]any, len(rs))
	for i, r := range rs {
		out[i] = r
	}
	return out
}

func row(k string, v any) []any { return []any{k, v} }

func strs(xs []string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

// Plural – _plural: «1 поле», «2 поля», «5 полей».
func Plural(n int, one, few, many string) string {
	m10, m100 := n%10, n%100
	word := many
	if m10 == 1 && m100 != 11 {
		word = one
	} else if 2 <= m10 && m10 <= 4 && !(12 <= m100 && m100 <= 14) {
		word = few
	}
	return itoa(n) + " " + word
}

func mdSynonym(xml string) string {
	if m := reSynonym.Search(xml); m != nil {
		return m.Group(1)
	}
	return ""
}

// ObjectTitle – object_title: синоним объекта из графа, чего в нём нет – из XML объекта, не прочитан – имя словами.
func ObjectTitle(repo *source.Repo, t, name string) string {
	got := ""
	py.Catch(func() {
		if syn, err := repo.Synonyms(); err == nil {
			got, _ = syn.Get(source.Object{Type: t, Name: name})
		}
	})
	if got == "" {
		var xml string
		var ok bool
		var err error
		if e := py.Catch(func() { xml, ok, err = objectXML(repo, t, name) }); e == nil && err == nil && ok {
			got = mdSynonym(xml)
		}
	}
	if got == "" {
		return source.Humanize(name)
	}
	return got
}

func objectNode(s *Schema, syn synFunc, t, n, group string) string {
	nid := t + "." + n
	s.Node(nid, kindOf(t), syn(t, n), "name", n, "type", t, "sub", typeTitle(t), "ref", canon.O("type", t, "name", n),
		"group", group)
	return nid
}

// fieldID – _field_id: «Document.X.Attribute.Y» / «...TabularSection.T» / «...TabularSection.T.Attribute.C» → id поля.
func fieldID(root, path string) (string, bool) {
	rest := path[len(root)+1:]
	if reFieldID.FullMatch(rest) != nil {
		return root + "." + rest, true
	}
	return "", false
}

// ctx – Ctx: начало сборки схемы объекта: XML и карточка графа, корень, группы. Схема – s, вокруг корня – группы top
// (одна из четырёх по смыслу) и cat (группа cats внутри своей из четырёх или там, куда скажут).
type ctx struct {
	repo          *source.Repo
	t, name, root string
	syn           synFunc
	meta          *meta.Meta
	extra         *objectExtra
	extNames      map[string]bool
	s             *Schema
	notes         []string
	card          *Card
	desc          Desc
	fo            *py.Dict[string, []string]
}

// newCtx – Ctx(repo, t, name, xml): xml=false – вид без XML ядра (регламентное задание): ни метаданных, ни карточки
// графа (её граф у такого вида не отдаёт – это не «граф не ответил»), только описание.
func newCtx(repo *source.Repo, t, name string, xml bool) (*ctx, error) {
	syn, err := synOf(repo)
	if err != nil {
		return nil, err
	}
	c := &ctx{repo: repo, t: t, name: name, root: t + "." + name, syn: syn, notes: []string{},
		meta: &meta.Meta{}, extra: &objectExtra{}, extNames: map[string]bool{}, fo: py.NewDict[string, []string]()}
	if xml {
		ld, err := load(repo, t, name)
		if err != nil {
			return nil, err
		}
		c.meta, c.extra, c.extNames = ld.meta, ld.extra, ld.extNames
	}
	c.s = NewSchema(c.root)
	if xml {
		if c.card, err = ObjectCard(repo, t, name); err != nil {
			return nil, err
		}
		if c.card == nil {
			c.notes = append(c.notes, "граф метаданных не ответил: описаний, событий из графа и ролей нет")
		}
	}
	if c.card == nil {
		c.card = emptyCard()
	}
	descs, err := Descriptions(repo, []source.Object{{Type: t, Name: name}})
	if err != nil {
		return nil, err
	}
	c.desc, _ = descs.Get(source.Object{Type: t, Name: name})
	if xml {
		fo, err := repo.FunctionalOptions()
		if err != nil {
			return nil, err
		}
		c.fo = fo.ByObject
	}
	return c, nil
}

// foOf – функциональные опции поля path объекта.
func (c *ctx) foOf(path string) []string {
	v, _ := c.fo.Get(c.root + "." + path)
	return v
}

// top – одна из четырёх групп вокруг объекта – появляется, когда в ней есть что показать.
func (c *ctx) top(group string) string {
	tid := c.root + "#" + group
	if !c.s.Nodes.Has(tid) {
		c.s.Node(tid, "category", top[group], "group", group, "expand", "closed")
		c.s.Member(c.root, tid, "", "")
	}
	return tid
}

// catAs – Ctx.cat: группа cats[key] (заголовок и цвет – свои, если title, group не пусты); parent – куда (пусто – её
// группа из четырёх; корень – группа сразу вокруг объекта); нет такой группы – KeyError, как у Python.
func (c *ctx) catAs(key string, count any, parent, title, group string, kw ...any) string {
	ci, ok := cats[key]
	if !ok {
		py.Throw("KeyError", py.ReprStr(key))
	}
	if title == "" {
		title = ci.title
	}
	if group == "" {
		group = ci.group
	}
	cid := c.root + "#" + key
	expand := "closed"
	if slices.Contains(Lazy, key) {
		expand = "lazy"
	}
	c.s.Node(cid, "category", title, append([]any{"group", group, "count", count, "expand", expand}, kw...)...)
	if parent == "" {
		parent = c.top(ci.group)
	}
	c.s.Member(parent, cid, "", "")
	return cid
}

func (c *ctx) cat(key string, count any, parent string, kw ...any) string {
	return c.catAs(key, count, parent, "", "", kw...)
}

// out – схема словарём (strict) со сценарием вида и ключом объекта.
func (c *ctx) out(scenario string, extra ...any) (canon.Obj, error) {
	ci, err := ConfigInfo(c.repo)
	if err != nil {
		return nil, err
	}
	return c.s.Out(true, append([]any{"version", Version, "root", c.root, "scenario", scenario, "layout", "radial",
		"key", canon.O("repo", c.repo.Name, "commit", py.Slice(c.repo.Sha, 0, 12), "object", c.root, "config", ci),
		"notes", strs(c.notes)}, extra...)...), nil
}

// attrNode – attr_node: узел реквизита (измерения, ресурса) объекта: тип словами, обязательность, опции, расширение;
// path – путь в метаданных от объекта («Attribute.Имя», у регистра – «Dimension.Имя», «Resource.Имя»; пусто –
// Attribute).
func (c *ctx) attrNode(parent, n string, a *meta.Attr, path string) string {
	if path == "" {
		path = "Attribute." + n
	}
	nid := c.root + "." + path
	opts := c.foOf(path)
	badges := []any{}
	if a.Required {
		badges = append(badges, "обязательный")
	}
	if len(opts) > 0 {
		badges = append(badges, "опция")
	}
	if c.extNames["Attribute."+n] {
		badges = append(badges, "расширение")
	}
	r := rows(row("Тип", typeText(a, c.syn)), row("Имя", n))
	if a.Required {
		r = append(r, row("Проверка заполнения", "выдавать ошибку"))
	}
	if a.Fill != nil {
		r = append(r, row("Значение заполнения", a.Fill.Text))
	}
	if len(opts) > 0 {
		r = append(r, row("Функциональные опции", strings.Join(opts, ", ")))
	}
	c.s.Node(nid, "attribute", orStr(a.Synonym, source.Humanize(n)), "name", n, "sub", typeText(a, c.syn),
		"badges", badges, "group", "composition", "info", canon.O("rows", r))
	c.s.Member(parent, nid, "", "")
	return nid
}

// fieldRef – (id узла поля, реквизит) для refEdges.
type fieldRef struct {
	id string
	a  *meta.Attr
}

// refEdges – ref_edges: ссылочные типы реквизитов и колонок – раскрываются из самого поля (связь refs).
func (c *ctx) refEdges(fields []fieldRef) {
	for _, f := range fields {
		n := 0
		for _, tt := range f.a.Types {
			if rt, rn, ok := refOf(tt); ok {
				c.s.Edge(f.id, objectNode(c.s, c.syn, rt, rn, "links"), "refs", "")
				n++
			}
		}
		if n > 0 {
			node, _ := c.s.Nodes.Get(f.id)
			node.Set("expand", "closed")
			node.Set("count", n)
		}
	}
}

// formRole – FORM_ROLE: основная форма объекта словами.
var formRole = map[string]string{"DefaultObjectForm": "основная форма объекта", "DefaultListForm": "основная форма списка",
	"DefaultChoiceForm": "основная форма выбора", "DefaultForm": "основная форма",
	"DefaultRecordForm": "основная форма записи"}

// forms – forms: формы объекта: синоним, основная, краткое описание графа; полное – по ключу узла графа. key – группа
// cats, parent и group – куда и каким цветом (пусто – как у группы) → id группы | "" – форм нет.
func (c *ctx) forms(parent, key, group string) (string, error) {
	m, t, name, s := c.meta, c.t, c.name, c.s
	if len(m.Forms) == 0 {
		return "", nil
	}
	cid := c.catAs(key, len(m.Forms), parent, "", group)
	if group == "" {
		group = cats[key].group
	}
	defaults := map[string]string{}
	for k, v := range m.Defaults.All() {
		defaults[v] = k
	}
	mdl, err := source.Pmap(m.Forms, func(f string) (string, error) {
		s, _, err := c.repo.FormMd(t, name, f)
		return s, err
	})
	if err != nil {
		return "", err
	}
	mds := map[string]string{}
	for i, f := range m.Forms {
		mds[f] = mdl[i]
	}
	for _, f := range m.Forms {
		fid := c.root + ".Form." + f
		ftitle := ""
		if mm := reSynonym.Search(mds[f]); mm != nil {
			ftitle = mm.Group(1)
		}
		r := rows(row("Имя", f))
		def, isDef := defaults[f]
		if isDef {
			r = append(r, row("Роль", formRole[def]))
		}
		fsub, _ := c.card.Forms.Get(f)
		if !truthy(fsub) {
			fsub = ""
			if isDef {
				fsub = formRole[def]
			}
		}
		badges := []any{}
		if isDef {
			badges = append(badges, "основная")
		}
		info := canon.O("rows", r)
		if k, ok := c.card.FormKeys.Get(f); ok {
			info = append(info, canon.KV{K: "graph", V: k})
		}
		info = append(info, canon.KV{K: "link", V: canon.O("kind", "form", "object", ruName(t)+"."+name, "form", f)})
		s.Node(fid, "form", orStr(ftitle, source.Humanize(f)), "name", f, "sub", fsub, "badges", badges,
			"group", group, "info", info)
		s.Member(cid, fid, "", "")
	}
	return cid, nil
}

// environment – environment: окружение: роли и права, функциональные опции (весь объект или поля), макеты, команды.
func (c *ctx) environment() error {
	s, root, t, name, card := c.s, c.root, c.t, c.name, c.card
	if len(card.Roles) > 0 {
		cid := c.cat("roles", len(card.Roles), "", "info", canon.O("description", card.RLS))
		for _, r := range card.Roles {
			nid := "Role:" + r.Role
			granted := map[string]bool{}
			for _, g := range r.Granted {
				granted[g.Name] = true
			}
			var main []string
			for _, g := range rightsOrderShort {
				if granted[g] {
					main = append(main, rightsShort[g])
				}
			}
			sub := strings.Join(main, ", ")
			if r.Denylist {
				sub = "все права, кроме запрещенных"
			} else if sub == "" {
				sub = "без основных прав"
			}
			var gs []string
			for _, g := range r.Granted {
				w := mapOr(RightsRu, g.Name)
				if g.Interactive {
					w += " (в т.ч. интерактивно)"
				}
				gs = append(gs, w)
			}
			rights := strings.Join(gs, ", ")
			if r.Denylist {
				rights = "все, кроме запрещенных"
			} else if rights == "" {
				rights = "нет явных прав"
			}
			rr := rows(row("Права", rights))
			if len(r.Denied) > 0 {
				rr = append(rr, row("Запрещено", joinMapped(r.Denied)))
			}
			if len(r.Restricted) > 0 {
				v := joinMapped(r.Restricted)
				if len(r.Rules) > 0 {
					v += " (" + strings.Join(r.Rules, ", ") + ")"
				}
				rr = append(rr, row("Ограничено РЛС", v))
			}
			badges := []any{}
			if len(r.Restricted) > 0 {
				badges = append(badges, "РЛС")
			}
			if len(r.Denied) > 0 {
				badges = append(badges, "запрет")
			}
			s.Node(nid, "role", r.Role, "sub", sub, "group", "environment", "info", canon.O("rows", rr),
				"badges", badges)
			s.Member(cid, nid, "", "")
		}
	}
	opts := py.NewDict[string, []string]()
	for path, names := range c.fo.All() {
		if path == root || strings.HasPrefix(path, root+".") {
			for _, o := range names {
				cur, _ := opts.Get(o)
				opts.Set(o, append(cur, path))
			}
		}
	}
	if opts.Len() > 0 {
		cid := c.cat("options", opts.Len(), "")
		fov, err := c.repo.FOValues()
		if err != nil {
			return err
		}
		names := slices.Clone(opts.Keys())
		slices.Sort(names)
		syns, err := source.Pmap(names, func(o string) (string, error) {
			x, _, err := c.repo.Read("FunctionalOptions/"+o+".xml", "")
			return mdSynonym(x), err
		})
		if err != nil {
			return err
		}
		foSyn := map[string]string{}
		for i, o := range names {
			foSyn[o] = syns[i]
		}
		order := slices.Clone(names)
		whole := func(o string) bool { v, _ := opts.Get(o); return slices.Contains(v, root) }
		sort.SliceStable(order, func(i, j int) bool {
			wi, wj := whole(order[i]), whole(order[j])
			if wi != wj {
				return wi
			}
			return order[i] < order[j]
		})
		for _, o := range order {
			nid := "FunctionalOption." + o
			paths, _ := opts.Get(o)
			isWhole := whole(o)
			var fields []string
			for _, p := range paths {
				if p == root {
					continue
				}
				if id, ok := fieldID(root, p); ok && s.Nodes.Has(id) {
					fields = append(fields, p)
				}
			}
			val, hasVal := fov.Values.Get(o)
			acts := "весь объект"
			if !isWhole {
				acts = Plural(len(fields), "поле", "поля", "полей")
			}
			vtext := "не задано"
			if hasVal && val != nil {
				src := ""
				if v, ok := fov.Sources.Get(o); ok {
					src = pyFormat(v)
				}
				vtext = "выключена"
				if truthy(val) {
					vtext = "включена"
				}
				vtext += " (" + src + ")"
			}
			r := rows(row("Имя", o), row("Действует на", acts), row("Значение", vtext))
			badges := []any{}
			if truthy(val) {
				badges = append(badges, "вкл")
			} else if hasVal && val != nil {
				badges = append(badges, "выкл")
			}
			s.Node(nid, "option", orStr(foSyn[o], source.Humanize(o)), "name", o, "group", "environment",
				"ref", canon.O("type", "FunctionalOption", "name", o), "sub", acts, "badges", badges,
				"info", canon.O("rows", r))
			s.Member(cid, nid, "", "")
			for _, p := range fields {
				id, _ := fieldID(root, p)
				s.Edge(nid, id, "gates", "")
			}
		}
	}
	if len(c.extra.templates) > 0 {
		cid := c.cat("templates", len(c.extra.templates), "")
		dir, _ := source.TypeDirs.Get(t)
		mds, err := source.Pmap(c.extra.templates, func(n string) (string, error) {
			x, _, err := c.repo.Read(dir+"/"+name+"/Templates/"+n+".xml", "")
			return x, err
		})
		if err != nil {
			return err
		}
		for i, n := range c.extra.templates {
			md := mds[i]
			kind := ""
			if tt := reTplType.Search(md); tt != nil {
				kind = mapOr(templateType, tt.Group(1))
			}
			s.Node(root+".Template."+n, "template", orStr(mdSynonym(md), source.Humanize(n)), "name", n, "sub", kind,
				"group", "environment", "info", canon.O("rows", rows(row("Имя", n), row("Вид", kind))))
			s.Member(cid, root+".Template."+n, "", "")
		}
	}
	if len(c.extra.commands) > 0 {
		cid := c.cat("commands", len(c.extra.commands), "")
		for _, cmd := range c.extra.commands {
			grp := mapOr(commandGroup, cmd.group)
			nm := pyFormat(cmd.name)
			title := cmd.synonym
			if title == "" {
				title = source.Humanize(nm)
			}
			s.Node(root+".Command."+nm, "command", title, "name", cmd.name, "sub", grp, "group", "environment",
				"info", canon.O("rows", rows(row("Имя", cmd.name), row("Где", grp))))
			s.Member(cid, root+".Command."+nm, "", "")
		}
	}
	return nil
}

// colKey – (табличная часть, колонка).
type colKey struct{ ts, col string }

// tables – tables: табличные части объекта узлами в parent, колонки – в табличной части → {(ТЧ, колонка): id}.
func (c *ctx) tables(parent string) map[colKey]string {
	s := c.s
	colIDs := map[colKey]string{}
	for n, ts := range c.meta.TS.All() {
		tid := c.root + ".TabularSection." + n
		opts := c.foOf("TabularSection." + n)
		badges := []any{}
		if ts.Required {
			badges = append(badges, "обязательная")
		}
		if len(opts) > 0 {
			badges = append(badges, "опция")
		}
		if c.extNames["TabularSection."+n] {
			badges = append(badges, "расширение")
		}
		r := rows(row("Имя", n), row("Колонок", itoa(ts.Cols.Len())))
		if ts.Required {
			r = append(r, row("Проверка заполнения", "без строк не записать"))
		}
		if len(opts) > 0 {
			r = append(r, row("Функциональные опции", strings.Join(opts, ", ")))
		}
		s.Node(tid, "tabular", orStr(ts.Synonym, source.Humanize(n)), "name", n, "count", ts.Cols.Len(),
			"sub", Plural(ts.Cols.Len(), "колонка", "колонки", "колонок"), "badges", badges, "group", "composition",
			"expand", "closed", "info", canon.O("rows", r))
		s.Member(parent, tid, "", "")
		for cn, a := range ts.Cols.All() {
			cid := tid + ".Attribute." + cn
			colIDs[colKey{n, cn}] = cid
			copts := c.foOf("TabularSection." + n + ".Attribute." + cn)
			r := rows(row("Тип", typeText(a, c.syn)), row("Имя", n+"."+cn))
			if a.Required {
				r = append(r, row("Проверка заполнения", "выдавать ошибку"))
			}
			if len(copts) > 0 {
				r = append(r, row("Функциональные опции", strings.Join(copts, ", ")))
			}
			cb := []any{}
			if a.Required {
				cb = append(cb, "обязательная")
			}
			if len(copts) > 0 {
				cb = append(cb, "опция")
			}
			s.Node(cid, "column", orStr(a.Synonym, source.Humanize(cn)), "name", cn, "sub", typeText(a, c.syn),
				"badges", cb, "group", "composition", "info", canon.O("rows", r))
			s.Member(tid, cid, "", "")
		}
	}
	return colIDs
}

// colFields – колонки табличных частей объекта для refEdges (порядок – как в метаданных).
func (c *ctx) colFields(colIDs map[colKey]string) []fieldRef {
	var out []fieldRef
	for tsn, ts := range c.meta.TS.All() {
		for cn, a := range ts.Cols.All() {
			out = append(out, fieldRef{colIDs[colKey{tsn, cn}], a})
		}
	}
	return out
}

// rootDesc – описание корня: краткое описание графа или sub, полное – графа или карточки.
func (c *ctx) rootDesc(sub any) (any, any) {
	if truthy(c.desc.Short) {
		sub = c.desc.Short
	}
	var description any = c.desc.Description
	if !truthy(description) {
		description = orEmpty(c.card.Description)
	}
	return sub, description
}

func build(repo *source.Repo, t, name string) (canon.Obj, error) {
	c, err := newCtx(repo, t, name, true)
	if err != nil {
		return nil, err
	}
	s, root, m, extra, syn := c.s, c.root, c.meta, c.extra, c.syn

	rs := rows(row("Вид", typeTitle(t)), row("Имя", name))
	if extra.props["Autonumbering"] == "true" {
		per := map[string]string{"Year": "в пределах года", "Quarter": "в пределах квартала",
			"Month": "в пределах месяца", "Day": "в пределах дня", "Nonperiodical": "сквозная"}[extra.props["NumberPeriodicity"]]
		v := "автоматическая"
		if per != "" {
			v += ", " + per
		}
		rs = append(rs, row("Нумерация", v))
	}
	if m.Posting {
		rs = append(rs, row("Проведение", realtimeText(m.RealTime)))
	}
	if extra.explanation != "" {
		rs = append(rs, row("Пояснение", extra.explanation))
	}
	title := m.Synonym
	if title == "" {
		title = syn(t, name)
	}
	var sub any = typeTitle(t)
	if extra.explanation != "" {
		sub = extra.explanation
	}
	sub, description := c.rootDesc(sub)
	s.Node(root, kindOf(t), title, "name", name, "type", t, "root", true, "sub", sub, "expand", "open",
		"info", canon.O("description", description, "rows", rs))

	// --- состав ---
	attrIDs := map[string]string{}
	// реквизиты и табличные части – одна группа, внутри две: реквизиты шапки и табличные части (сколько всего – сумма)
	composition := ""
	if m.Attrs.Len() > 0 || m.TS.Len() > 0 {
		composition = c.cat("attrs", nil, "")
	}
	if m.Attrs.Len() > 0 {
		cid := c.cat("attrs.header", m.Attrs.Len(), composition)
		for n, a := range m.Attrs.All() {
			attrIDs[n] = c.attrNode(cid, n, a, "")
		}
	}
	colIDs := map[colKey]string{}
	if m.TS.Len() > 0 {
		colIDs = c.tables(c.cat("attrs.tables", m.TS.Len(), composition))
	}
	if _, err := c.forms("", "forms", ""); err != nil {
		return nil, err
	}

	// --- поведение ---
	if _, err := c.events("object", true); err != nil {
		return nil, err
	}
	if len(m.RegisterRecords) > 0 {
		rr := m.RegisterRecords
		r := rows(row("Проведение", realtimeText(m.RealTime)))
		if v := extra.props["RegisterRecordsDeletion"]; v != "" {
			r = append(r, row("Удаление движений", mapOr(map[string]string{"AutoDelete": "автоматически",
				"AutoDeleteOnUnpost": "автоматически при отмене проведения", "AutoDeleteOff": "не удалять автоматически"}, v)))
		}
		if v := extra.props["RegisterRecordsWritingOnPost"]; v != "" {
			r = append(r, row("Запись движений", mapOr(map[string]string{"WriteModified": "записывать измененные",
				"WriteSelected": "записывать выбранные", "WriteLoaded": "записывать загруженные"}, v)))
		}
		if extra.props["PostInPrivilegedMode"] == "true" {
			r = append(r, row("Привилегированный режим", "проведение и отмена проведения"))
		}
		cid := c.cat("posting", len(rr), "", "info", canon.O("rows", r))
		postingEv := root + "#event.Posting"
		if s.Nodes.Has(postingEv) {
			s.Edge(cid, postingEv, "handler", "обработка проведения")
		}
		for _, full := range rr {
			rt, rn, _ := strings.Cut(full, ".")
			rid := rt + "." + rn
			s.Node(rid, "register", ObjectTitle(repo, rt, rn), "name", rn, "type", rt, "sub", typeTitle(rt),
				"ref", canon.O("type", rt, "name", rn), "group", "behavior")
			s.Member(cid, rid, "движения", "")
		}
	}

	// --- связи ---
	// ввод на основании – две группы внутри: из чего вводится (XML объекта) и что вводится из него (запросом)
	based := c.cat("based_on", nil, "")
	cid := c.cat("based_on.from", len(extra.basedOn), based)
	for _, full := range extra.basedOn {
		bt, bn, _ := strings.Cut(full, ".")
		s.Member(cid, objectNode(s, syn, bt, bn, "links"), "", "basis")
	}
	c.cat("based_on.to", nil, based)
	// ссылочные типы реквизитов и колонок – раскрываются из самого поля (связь refs)
	var fields []fieldRef
	for n, a := range m.Attrs.All() {
		fields = append(fields, fieldRef{attrIDs[n], a})
	}
	c.refEdges(append(fields, c.colFields(colIDs)...))
	if t == "Document" {
		c.cat("journals", nil, "")
	}
	if len(m.RegisterRecords) > 0 {
		c.cat("reports", nil, "")
	}

	// --- окружение ---
	if err := c.environment(); err != nil {
		return nil, err
	}
	return c.out("document")
}

func realtimeText(rt bool) string {
	if rt {
		return "оперативное разрешено"
	}
	return "оперативное запрещено"
}

func mapOr(m map[string]string, k string) string {
	if v, ok := m[k]; ok {
		return v
	}
	return k
}

func joinMapped(xs []string) string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = mapOr(RightsRu, x)
	}
	return strings.Join(out, ", ")
}

func orStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func ruName(t string) string {
	if v, ok := ruOfDoc[t]; ok {
		return v
	}
	return t
}

// pyFormat – f"{v}" значения: строка – как есть, None – «None», иное – str().
func pyFormat(v any) string {
	if v == nil {
		return "None"
	}
	return pyStr(v)
}

// ConfigInfo – config_info: синоним и версия конфигурации из Configuration.xml.
func ConfigInfo(repo *source.Repo) (canon.Obj, error) {
	text, _, err := repo.Read("Configuration.xml", "")
	if err != nil {
		return nil, err
	}
	props, _, _ := strings.Cut(text, "<ChildObjects>")
	syn, ver := "", ""
	if m := reSynonym.Search(props); m != nil {
		syn = m.Group(1)
	}
	if m := reVersion.Search(props); m != nil {
		ver = m.Group(1)
	}
	return canon.O("title", syn, "version", ver), nil
}

type handler struct {
	title  string
	badges []any
	info   canon.Obj
}

// events – _events: события объекта и их обработчики (свой, перехват расширения, подписка) – узлами под событием.
// own – модуль событий записи: объекта или набора записей (регистр, «recordset»); common=false – без подписок, общих
// для всех объектов вида (у регистра и перечисления они аналитику ничего не говорят) → id группы | "".
func (c *ctx) events(own string, common bool) (string, error) {
	repo, t, name, card, s, root := c.repo, c.t, c.name, c.card, c.s, c.root
	found := py.NewDict[string, *py.Dict[string, handler]]()
	put := func(ev, hid string, h handler) {
		hs, ok := found.Get(ev)
		if !ok {
			hs = py.NewDict[string, handler]()
			found.Set(ev, hs)
		}
		hs.Set(hid, h)
	}
	for _, mod := range []string{own, "manager"} {
		texts, err := repo.ModuleTexts(mod, t, name)
		if err != nil {
			return "", err
		}
		for _, mt := range texts {
			for _, p := range procs(mt.Text) {
				ext := strings.HasPrefix(mt.From, "расширение")
				target, how := p.name, ""
				if ext {
					var m *pyre.Match
					for _, a := range p.notes {
						if reNoteOpen.Match(a) != nil {
							m = reNoteFull.Match(a)
							break
						}
					}
					if m == nil {
						continue
					}
					h, ok := intercept[py.Lower(m.Group(1))]
					if !ok {
						continue
					}
					how, target = h, m.Group(2)
				}
				ev, ok := eventByProc[py.Lower(target)]
				want := mod
				if mod == own {
					want = "object" // события набора записей – как события объекта
				}
				if !ok || ev.Module != want {
					continue
				}
				if ext {
					_, extName, ok := strings.Cut(mt.From, " ")
					if !ok {
						return "", py.Raise("IndexError", "list index out of range")
					}
					when := mapOr(map[string]string{"перед": "перед основным", "после": "после основного",
						"вместо": "вместо основного"}, how)
					put(ev.Name, root+"#event."+ev.Name+".ext."+extName, handler{"Расширение «" + extName + "»",
						[]any{"расширение"}, canon.O("rows", rows(row("Когда", when)))})
				} else {
					put(ev.Name, root+"#event."+ev.Name+".own", handler{"Свой обработчик", []any{"свой код"}, canon.Obj{}})
				}
			}
		}
	}
	obj := "Object"
	if own == "recordset" {
		obj = "RecordSet"
	}
	kinds := map[string]bool{t + obj + "." + name: true, t + obj: true, t + "Manager." + name: true, t + "Manager": true}
	mine := map[string]bool{t + obj + "." + name: true, t + "Manager." + name: true}
	everyTitle := "для всех объектов этого вида"
	if t == "Document" {
		everyTitle = "для всех документов"
	}
	subs, err := eventSubscriptions(repo)
	if err != nil {
		return "", err
	}
	for _, x := range subs {
		hit, isMine := false, false
		for _, ty := range jlist(jget(x, "types")) {
			ts, _ := ty.(string)
			if kinds[ts] {
				hit = true
			}
			if mine[ts] {
				isMine = true
			}
		}
		if !hit || !isMine && !common {
			continue
		}
		nm := pyStr(jget(x, "name"))
		title := pyStr(jget(x, "synonym"))
		if title == "" {
			title = source.Humanize(nm)
		}
		badges := []any{"подписка"}
		if !isMine {
			badges = append(badges, everyTitle)
		}
		put(pyStr(jget(x, "event")), "EventSubscription."+nm, handler{title, badges, canon.Obj{}})
	}
	if found.Len() == 0 {
		return "", nil
	}
	cid := c.cat("events", found.Len(), "")
	known := map[string]bool{}
	var order []string
	procOf := map[string]string{}
	for _, e := range Events {
		order = append(order, e.Name)
		known[e.Name] = true
		procOf[e.Name] = e.Proc
	}
	var rest []string
	for _, ev := range found.Keys() {
		if !known[ev] {
			rest = append(rest, ev)
		}
	}
	slices.Sort(rest)
	order = append(order, rest...)
	rank := map[string]int{"свой код": 0, "расширение": 1, "подписка": 2}
	for _, ev := range order {
		handlers, ok := found.Get(ev)
		if !ok {
			continue
		}
		eid := root + "#event." + ev
		kindsOf := map[string]bool{}
		var subIDs []string
		for hid, h := range handlers.All() {
			kindsOf[h.badges[0].(string)] = true
			if h.badges[0] == "подписка" {
				subIDs = append(subIDs, hid)
			}
		}
		grouped := len(subIDs) >= subsGroup
		count := handlers.Len()
		if grouped {
			count -= len(subIDs) - 1
		}
		var badges []any
		for _, b := range []string{"свой код", "расширение", "подписка"} {
			if kindsOf[b] {
				badges = append(badges, b)
			}
		}
		proc := mapOr(procOf, ev)
		evDesc, ok := card.Events.Get(ev)
		if !ok {
			evDesc = ""
		}
		s.Node(eid, "event", source.Humanize(proc), "name", proc, "group", "behavior", "count", count,
			"expand", "closed", "badges", badges, "info", canon.O("description", evDesc))
		s.Member(cid, eid, "", "")
		sid := ""
		if grouped {
			sid = eid + "#subs"
			s.Node(sid, "category", "Подписки", "group", "behavior", "count", len(subIDs), "expand", "closed")
		}
		hids := slices.Clone(handlers.Keys()) // sorted(handlers.items()): ключи словаря – копией
		sort.SliceStable(hids, func(i, j int) bool {
			hi, _ := handlers.Get(hids[i])
			hj, _ := handlers.Get(hids[j])
			ri, rj := rank[hi.badges[0].(string)], rank[hj.badges[0].(string)]
			if ri != rj {
				return ri < rj
			}
			return hi.title < hj.title
		})
		for _, hid := range hids {
			h, _ := handlers.Get(hid)
			s.Node(hid, "handler", h.title, "group", "behavior", "badges", h.badges, "info", h.info)
			to := eid
			if grouped && slices.Contains(subIDs, hid) {
				to = sid
			}
			s.Member(to, hid, "", "")
		}
		if grouped {
			s.Member(eid, sid, "", "")
		}
	}
	return cid, nil
}

// ---------- группы по запросу ----------

// Expand – expand: узлы группы «по запросу» (Lazy) → {nodes, edges, count, notes}; кеш – на коммит графа. Группы
// видов (kinds.go) и значение перечисления («где проверяется») – там же.
func Expand(repo *source.Repo, ref, node string) (out canon.Obj, err error) {
	t, name, err := properRef(repo, ref)
	if err != nil {
		return nil, err
	}
	root := t + "." + name
	key := ""
	if strings.HasPrefix(node, root+"#") {
		key = node[strings.LastIndex(node, "#")+1:]
	}
	if ev := root + ".EnumValue."; key == "" && strings.HasPrefix(node, ev) {
		key = "value." + node[len(ev):]
	}
	if !slices.Contains(Lazy, key) && !slices.ContainsFunc(LazyIn, func(p string) bool { return strings.HasPrefix(key, p) }) {
		return nil, py.Raise("ValueError", "группа «%s» не раскрывается запросом", node)
	}
	if e := py.Catch(func() {
		if !slices.Contains(OldLazy, key) {
			out, err = kindExpand(repo, t, name, node, key)
		} else {
			out, err = expand(repo, t, name, root, node, key)
		}
	}); e != nil {
		return nil, e
	}
	return out, err
}

func expand(repo *source.Repo, t, name, root, node, key string) (canon.Obj, error) {
	data, err := lazy(repo, t, name, key)
	if err != nil {
		return nil, err
	}
	s := NewSchema(root)
	syn, err := synOf(repo)
	if err != nil {
		return nil, err
	}
	items := jlist(jget(data, "items"))
	edge, _ := orEmpty(jget(data, "edge")).(string)
	if edge == "" {
		edge = "in"
	}
	for _, it := range items {
		nid := objectNode(s, syn, pyStr(jget(it, "type")), pyStr(jget(it, "name")), "links")
		if info := jget(it, "info"); truthy(info) {
			n, _ := s.Nodes.Get(nid)
			n.Set("info", info)
		}
		label, _ := jget(it, "label").(string)
		s.Member(node, nid, label, edge)
		for _, r := range jlist(orList(jget(it, "reads"))) {
			s.Edge(nid, pyStr(r), "reads", "")
		}
	}
	if _, ok := queryTable[t]; ok {
		// у регистра (kinds.go) длинный список – «ещё N» списком в панели, как у других групп его графа
		kindSplit(s, node, "links")
	}
	return s.Out(false, "count", len(items), "notes", orList(jget(data, "notes"))), nil
}

// search – _search: совпадения поиска по коду (все страницы) в нескольких местах выгрузки.
func search(repo *source.Repo, query string, globs []string) ([]canon.Obj, error) {
	var out []canon.Obj
	for _, g := range globs {
		hits, err := repo.SearchAll(query, g)
		if err != nil {
			return nil, err
		}
		out = append(out, hits...)
	}
	return out, nil
}

// readFound – _read_found: файл из выдачи поиска по коду («src/cf/...», «src/cfe/<расширение>/...»).
func readFound(repo *source.Repo, path string) (string, bool, error) {
	if strings.HasPrefix(path, repo.Root+"/") {
		return repo.Read(path[len(repo.Root)+1:], "")
	}
	if strings.HasPrefix(path, repo.ExtRoot+"/") {
		ext, rel, ok := strings.Cut(path[len(repo.ExtRoot)+1:], "/")
		if !ok {
			return "", false, py.Raise("ValueError", "not enough values to unpack (expected 2, got 1)")
		}
		return repo.Read(rel, repo.ExtRoot+"/"+ext)
	}
	return "", false, nil
}

// reverse – _reverse: где объект назван в свойствах других объектов: основания – «на его основании», журналы
// документов, владельцы справочников (Owners) – «владелец для», движения документов (RegisterRecords) – регистраторы.
func reverse(repo *source.Repo, t, name string) (any, error) {
	q := ">" + t + "." + name + "</xr:Item>"
	return repo.Cached("_viz/reverse2_v"+itoa(Version)+"_"+t+"."+name+".json", func() (any, error) {
		hits, err := search(repo, q, []string{"cf/*/*.xml", "cfe/*/*/*.xml"})
		if err != nil {
			return nil, err
		}
		set := map[string]bool{}
		var files []string
		for _, h := range hits {
			f := pyStr(jget(h, "file_path"))
			if !set[f] {
				set[f] = true
				files = append(files, f)
			}
		}
		slices.Sort(files)
		texts, err := source.Pmap(files, func(f string) (string, error) {
			s, _, err := readFound(repo, f)
			return s, err
		})
		if err != nil {
			return nil, err
		}
		type item struct{ t, n string }
		basis, journals, owned, registrars := []item{}, []item{}, []item{}, []item{}
		for i, f := range files {
			text := texts[i]
			ft := ""
			for k, d := range source.TypeDirs.All() {
				if strings.Contains(f, "/"+d+"/") {
					ft = k
					break
				}
			}
			if ft == "" || text == "" {
				continue
			}
			it := item{ft, strings.TrimSuffix(f[strings.LastIndex(f, "/")+1:], ".xml")}
			for _, kb := range []struct {
				dst   *[]item
				block string
			}{{&basis, "BasedOn"}, {&journals, "RegisteredDocuments"}, {&owned, "Owners"},
				{&registrars, "RegisterRecords"}} {
				re := pyre.Cached(`<`+kb.block+`>(.*?)</`+kb.block+`>`, pyre.S)
				if m := re.Search(text); m != nil && strings.Contains(m.Group(1), q) && !slices.Contains(*kb.dst, it) {
					*kb.dst = append(*kb.dst, it)
				}
			}
		}
		conv := func(xs []item) []any {
			sort.SliceStable(xs, func(i, j int) bool {
				if xs[i].t != xs[j].t {
					return xs[i].t < xs[j].t
				}
				return xs[i].n < xs[j].n
			})
			out := make([]any, len(xs))
			for i, x := range xs {
				out[i] = canon.O("type", x.t, "name", x.n)
			}
			return out
		}
		return canon.O("basis_for", conv(basis), "journals", conv(journals), "owned", conv(owned),
			"registrars", conv(registrars)), nil
	})
}

func lazy(repo *source.Repo, t, name, key string) (any, error) {
	switch key {
	case "based_on.to": // что вводится на его основании
		r, err := reverse(repo, t, name)
		if err != nil {
			return nil, err
		}
		return canon.O("items", jget(r, "basis_for"), "edge", "based"), nil
	case "journals":
		r, err := reverse(repo, t, name)
		if err != nil {
			return nil, err
		}
		return canon.O("items", jget(r, key)), nil
	case "writers":
		return repo.Cached("_viz/writers_v"+itoa(Version)+"."+itoa(Writers)+"_"+t+"."+name+".json", func() (any, error) {
			return findWriters(repo, t, name)
		})
	case "read_by":
		return repo.Cached("_viz/readby_v"+itoa(Version)+"_"+t+"."+name+".json", func() (any, error) {
			return readBy(repo, t, name)
		})
	}
	return repo.Cached("_viz/reports_v"+itoa(Version)+"_"+t+"."+name+".json", func() (any, error) {
		return reports(repo, t, name)
	})
}

// readBy – _read_by: отчёты на СКД, в запросах схем которых есть регистр (поиск по макетам схем, как у «Отчетов по
// его регистрам»).
func readBy(repo *source.Repo, t, name string) (any, error) {
	qt, ok := queryTable[t]
	if !ok {
		return nil, py.Raise("KeyError", "%s", py.ReprStr(t))
	}
	word := qt + "." + name
	hits, err := repo.SearchAll(word, "cf/Reports/*/Templates/*/Ext/Template.xml")
	if err != nil {
		return nil, err
	}
	re := pyre.Cached(pyre.Escape(word)+`(?![\wЁё])`, 0)
	set := map[string]bool{}
	for _, h := range hits {
		text, ok := jget(h, "text").(string)
		if !ok || text == "" {
			text = word
		}
		if re.Search(text) == nil {
			continue
		}
		_, after, ok := strings.Cut(pyStr(jget(h, "file_path")), "/Reports/")
		if !ok {
			return nil, py.Raise("IndexError", "list index out of range")
		}
		rep, _, _ := strings.Cut(after, "/")
		set[rep] = true
	}
	reports := make([]string, 0, len(set))
	for r := range set {
		reports = append(reports, r)
	}
	slices.Sort(reports)
	items := make([]any, len(reports))
	for i, r := range reports {
		items[i] = canon.O("type", "Report", "name", r)
	}
	return canon.O("items", items,
		"notes", []any{"отчеты на СКД, в запросах схем которых есть регистр; код отчёта может подставить и другие"}), nil
}

var reComposeHandler = pyre.MustCompile(`(?im)^\s*Процедура\s+(?:ПриКомпоновкеРезультата|OnComposeResult)\s*\(`, 0)

// reportReads – _report_reads: таблицы конфигурации, которые читают запросы схемы отчёта (querylin: через временные
// таблицы и вложенные запросы) → {"tables": [{"kind", "name", "subs": [виртуальная таблица]}], "handler": есть ли
// ПриКомпоновкеРезультата}.
func reportReads(repo *source.Repo, name string) (any, error) {
	return repo.Cached("_viz/reads_v"+itoa(Version)+"_Report."+name+".json", func() (any, error) {
		var schema *dcs.Schema
		// except Exception: схема не прочитана – группы нет
		if e := py.Catch(func() {
			xml, _, err := repo.ObjectXML("Report", name)
			if err == nil {
				if schema, err = dcs.Load(repo, "Report", name, xml); err != nil {
					schema = nil
				}
			}
		}); e != nil {
			schema = nil
		}
		type tkey struct{ kind, name string }
		keys := []tkey{}
		subs := map[tkey][]any{}
		if schema != nil {
			for _, ds := range schema.Sets {
				if ds.Kind != "query" {
					continue
				}
				for _, r := range querylin.New(ds.Query).Rows(nil) {
					if !source.TypeDirs.Has(r.Kind) {
						continue
					}
					k := tkey{r.Kind, r.Name}
					got, ok := subs[k]
					if !ok {
						keys = append(keys, k)
						got = []any{}
					}
					if r.Sub != "" && !slices.Contains(got, any(r.Sub)) {
						got = append(got, r.Sub)
					}
					subs[k] = got
				}
			}
		}
		tables := make([]any, len(keys))
		for i, k := range keys {
			tables[i] = canon.O("kind", k.kind, "name", k.name, "subs", subs[k])
		}
		handler := false
		// except Exception: модуль не прочитан – без заметки
		if e := py.Catch(func() {
			ms, err := repo.ModuleTexts("object", "Report", name)
			if err != nil {
				return
			}
			for _, x := range ms {
				if reComposeHandler.Search(x.Text) != nil {
					handler = true
					break
				}
			}
		}); e != nil {
			handler = false
		}
		return canon.O("tables", tables, "handler", handler), nil
	})
}

// reports – _reports: отчёты на СКД, в запросах схем которых есть регистры движений объекта.
func reports(repo *source.Repo, t, name string) (any, error) {
	xml, ok, err := repo.ObjectXML(t, name)
	if err != nil {
		return nil, err
	}
	if !ok { // load_meta(None): нет XML объекта
		return nil, py.Raise("AttributeError", "'NoneType' object has no attribute 'encode'")
	}
	m, err := meta.LoadMeta(xml)
	if err != nil {
		return nil, err
	}
	type reg struct{ t, n string }
	var regs []reg
	for _, r := range m.RegisterRecords {
		rt, rn, _ := strings.Cut(r, ".")
		if _, ok := queryTable[rt]; ok {
			regs = append(regs, reg{rt, rn})
		}
	}
	type hit struct{ rep, t, n string }
	found, err := source.Pmap(regs, func(r reg) ([]hit, error) {
		word := queryTable[r.t] + "." + r.n
		hits, err := repo.SearchAll(word, "cf/Reports/*/Templates/*/Ext/Template.xml")
		if err != nil {
			return nil, err
		}
		re := pyre.Cached(pyre.Escape(word)+`(?!\w)`, 0)
		var out []hit
		for _, h := range hits {
			text, ok := jget(h, "text").(string)
			if !ok || text == "" {
				text = word
			}
			if re.Search(text) == nil {
				continue
			}
			fp := pyStr(jget(h, "file_path"))
			_, after, ok := strings.Cut(fp, "/Reports/")
			if !ok {
				return nil, py.Raise("IndexError", "list index out of range")
			}
			rep, _, _ := strings.Cut(after, "/")
			out = append(out, hit{rep, r.t, r.n})
		}
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	byReport := py.NewDict[string, map[string]bool]()
	for _, f := range found {
		for _, h := range f {
			v, ok := byReport.Get(h.rep)
			if !ok {
				v = map[string]bool{}
				byReport.Set(h.rep, v)
			}
			v[h.t+"."+h.n] = true
		}
	}
	names := slices.Clone(byReport.Keys())
	sort.SliceStable(names, func(i, j int) bool {
		a, _ := byReport.Get(names[i])
		b, _ := byReport.Get(names[j])
		if len(a) != len(b) {
			return len(a) > len(b)
		}
		return names[i] < names[j]
	})
	items := []any{}
	for _, r := range names {
		v, _ := byReport.Get(r)
		reads := make([]string, 0, len(v))
		for k := range v {
			reads = append(reads, k)
		}
		slices.Sort(reads)
		var label any
		if len(v) > 1 {
			label = itoa(len(v)) + " рег."
		}
		items = append(items, canon.O("type", "Report", "name", r, "reads", reads, "label", label))
	}
	return canon.O("items", items, "notes", []any{"отчеты на СКД, в запросах которых есть регистры движений объекта"}), nil
}

// Summary – summary: схема текстом для CLI – группы и сколько в них.
func Summary(schema canon.Obj) string {
	nodes := map[string]canon.Obj{}
	for _, n := range jlist(jget(schema, "nodes")) {
		nodes[pyStr(jget(n, "id"))] = n.(canon.Obj)
	}
	root := pyStr(jget(schema, "root"))
	key := jget(schema, "key")
	lines := []string{pyStr(jget(nodes[root], "title")) + " (" + root + ") – " + pyStr(jget(key, "repo")) + " @ " +
		pyStr(jget(key, "commit"))}
	edges := jlist(jget(schema, "edges"))
	var walk func(nid, pad string)
	walk = func(nid, pad string) {
		for _, e := range edges {
			to := pyStr(jget(e, "to"))
			if isStr(jget(e, "kind"), "in") && isStr(jget(e, "from"), nid) && isStr(jget(nodes[to], "kind"), "category") {
				n := nodes[to]
				what := ""
				if isStr(jget(n, "expand"), "lazy") {
					what = "по запросу"
				} else if c := jgetOr(n, "count", ""); c != nil {
					what = pyStr(c)
				} else {
					what = "None"
				}
				lines = append(lines, pad+pyStr(jget(n, "title"))+": "+what)
				walk(pyStr(jget(n, "id")), pad+"  ")
			}
		}
	}
	walk(root, "  ")
	for _, x := range jlist(orList(jget(schema, "notes"))) {
		lines = append(lines, "  ! "+pyStr(x))
	}
	return strings.Join(lines, "\n")
}

// Dumps – dumps: json.dumps(obj, ensure_ascii=False, indent=1).
func Dumps(obj any) string { return string(canon.PyDumpsIndent(ToObj(obj), 1)) }
