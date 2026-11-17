// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package chat

import (
	"cmp"
	"encoding/json"
	"fmt"
	"log"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/flows"
)

// Env – конфигурация и объект страницы, над которыми модель исполняет код.
type Env struct {
	Repo   *source.Repo
	Object string // «Документ.Имя» – объект страницы
	Procs  int    // горутин карты переворотов
	// RulesWait – сколько ждать правила объекта, которых нет в кеше (0 – rulesWait); прогрев из CLI ждёт до конца
	RulesWait time.Duration

	MCP *MCP // инструменты templatize по всей конфигурации; nil – только свои
	// Code – инструменты кода общего чата (и чата страницы на его архитектуре): "grep" – код через grep, glob, read
	// templatize вместо read_code, find_code и своего read; "bare" – только grep, glob, read и ready, без инструментов
	// исполнителя; "" – свои инструменты
	Code string
	// Offload – (только Go) run_scenario в другом месте, когда машина занята: ответ и true; false – прогон здесь
	// (cmd/engine: engine sls); nil – всегда здесь
	Offload func(rp *source.Repo, object, args string) (string, bool)

	commonOnce sync.Once
	common     map[string]bool // имена общих модулей – адреса «Модуль.Процедура» в «Вызывает» read_code
	synonyms   sync.Map        // «Тип.Имя» → синоним (named, foNotes)
}

const enumInline = 12 // перечисления до стольких значений – значения прямо в составе объекта

const rulesWait = 10 * time.Second // сколько вопрос ждёт правила объекта, которых ещё нет в кеше

var objectParam = map[string]any{"type": "string",
	"description": "Объект «Вид.Имя» (Документ.X, Справочник.X, Перечисление.X, РегистрНакопления.X, ...); " +
		"нет – объект страницы"}

var scenarioParams = map[string]any{
	"object": objectParam,
	"action": map[string]any{"type": "string", "enum": []string{"open", "write", "post"},
		"description": "open – открыть форму; write – открыть и записать; post – открыть и провести (документ)"},
	"existing": map[string]any{"type": "boolean",
		"description": "true – открыть уже записанный объект (по умолчанию новый)"},
	"data": map[string]any{"type": "object",
		"description": "Данные объекта до открытия: {\"Реквизит\": значение, \"ТабличнаяЧасть\": [{\"Колонка\": " +
			"значение}]}. Значение: перечисление – имя значения (из object_info), ссылка – \"заполнено\" или " +
			"\"Справочник.Имя.ПредопределенныйЭлемент\", число, true/false, дата \"ДД.ММ.ГГГГ\". Обязательные " +
			"реквизиты и колонки, которые не заданы, пусты – проведение остановит проверка заполнения"},
	"change": map[string]any{"type": "array",
		"description": "Пользователь меняет поля шапки после открытия (срабатывает ПриИзменении), по порядку",
		"items": map[string]any{"type": "object", "properties": map[string]any{
			"field": map[string]any{"type": "string"}, "value": map[string]any{}},
			"required": []string{"field", "value"}}},
	"fo": map[string]any{"type": "object",
		"description":          "Функциональные опции: {\"ИмяОпции\": true|false}; не заданы – значения профиля конфигурации",
		"additionalProperties": map[string]any{"type": "boolean"}},
}

// Tools – инструменты модели.
func (e *Env) Tools() []Tool {
	tools := []Tool{
		{Name: "object_info",
			Description: "Состав объекта по метаданным конфигурации: реквизиты (тип, обязательность), табличные " +
				"части и колонки, формы, проводится ли документ и по каким регистрам; у регистра – измерения, " +
				"ресурсы, реквизиты; у перечисления – значения. Без исполнения кода.",
			Params: map[string]any{"type": "object", "properties": map[string]any{"object": objectParam}}},
		{Name: "run_scenario",
			Description: "Исполнить код конфигурации по сценарию: открыть форму объекта, записать или провести. " +
				"Ответ – журнал этапов: обработчики и процедуры по ходу, от каких реквизитов и опций зависят " +
				"решения, что может отменить запись, что код ставит в объект, движения по регистрам (поле ← " +
				"выражение), что читается из базы, что не исполнено. Секунды.",
			Params: map[string]any{"type": "object", "properties": scenarioParams}},
		{Name: "rules",
			Description: "Правила поведения объекта: по каждому факту (проверка заполнения при записи и " +
				"проведении, сообщение, значение, которое код ставит в реквизит, действие со строками, свойство " +
				"формы, движение) – значение в базовом сценарии и при каких входах оно другое (опции, значения " +
				"реквизитов и перечислений, заполненность ссылок, флажки строк, новый или записанный, права). " +
				"Базовый сценарий – новый объект с заполненными обязательными реквизитами и строкой. Для вопросов " +
				"«когда / при каком условии / от чего зависит / чем отличается». Первый раз по объекту – минуты, " +
				"дальше – из кеша.",
			Params: map[string]any{"type": "object", "properties": map[string]any{
				"object": objectParam,
				"action": map[string]any{"type": "string", "enum": []string{"open", "write", "post"},
					"description": "Сценарий: open – открыть форму, write – записать, post – провести (по " +
						"умолчанию: документ, который проводится, – post, иначе write)"},
				"topic": map[string]any{"type": "string", "enum": []string{"checks", "values", "form",
					"movements", "all"},
					"description": "Раздел: checks – проверки заполнения, отказы и сообщения; values – что код " +
						"ставит в реквизиты и строки; form – форма; movements – движения и запись других объектов; " +
						"all – всё (по умолчанию)"}}}},
		{Name: "read_code",
			Description: "Прочитать процедуру целиком по адресу из журнала или правил: «МО.Процедура:строка» " +
				"(модуль объекта), «ММ.» (менеджера), «ФМ.» (основной формы; «ФМ:ИмяФормы.»), «Лок.» (модуль " +
				"локализации), «ИмяОбщегоМодуля.Процедура»; любой объект – «Вид.Имя.МО|ММ|МН|ФМ|Лок.Процедура» " +
				"(«Документ.ЗаказКлиента.МО.ОбработкаПроверкиЗаполнения»). Ответ – текст с " +
				"номерами строк; длинная – страницами (from_line). Если процедуры по имени нет, но есть строка – " +
				"окно вокруг строки.",
			Params: map[string]any{"type": "object", "properties": map[string]any{
				"address":   map[string]any{"type": "string"},
				"from_line": map[string]any{"type": "integer", "description": "продолжение длинной процедуры"}},
				"required": []string{"address"}}},
		{Name: "ready",
			Description: "Прочитано всё нужное для полного ответа – перейти к ответу (следующий ход, без инструментов).",
			Params:      map[string]any{"type": "object", "properties": map[string]any{}}},
		{Name: "find_code",
			Description: "Буквальный поиск в коде: scope=object (по умолчанию) – модули объекта (object или объект " +
				"страницы: МО, ММ, ФМ, Лок), у совпадения – адрес «Модуль.Процедура:строка» для read_code; scope=all – " +
				"вся конфигурация (путь и строка). Например, тексты запросов движений: find_code «ТекстЗапросаТаблица».",
			Params: map[string]any{"type": "object", "properties": map[string]any{
				"text":   map[string]any{"type": "string"},
				"object": objectParam,
				"scope":  map[string]any{"type": "string", "enum": []string{"object", "all"}}},
				"required": []string{"text"}}},
	}
	// общий чат: свои 7 инструментов – найти объект, состав, код, поиск, файл, сценарий, ready; чат страницы с Code – те же
	if e.Object == "" || e.Code != "" {
		general := []Tool{{Name: "find_object",
			Description: "Найти объекты конфигурации по словам в имени и синониме (как их называет пользователь): " +
				"«возврат товаров от клиента», «заказ клиента». Ответ – «Вид.Имя «Синоним»» для object_info и адресов " +
				"read_code. Несколько вариантов слов – несколькими вызовами в одном ходе.",
			Params: map[string]any{"type": "object", "properties": map[string]any{
				"query": map[string]any{"type": "string"},
				"kind": map[string]any{"type": "string", "description": "только этот вид: Документ, Справочник, " +
					"РегистрНакопления, РегистрСведений, Обработка, Отчет, Перечисление, ..."},
				"limit": map[string]any{"type": "integer", "description": "сколько вернуть (15, не больше 40)"}},
				"required": []string{"query"}}},
			{Name: "read",
				Description: "Файл выгрузки конфигурации по пути от корня: XML объекта (Documents/Имя.xml), формы " +
					"(Documents/Имя/Forms/Форма/Ext/Form.xml), макета, подписки, роли. Строки с номерами, длинный – " +
					"кусками (from_line). Код процедур – read_code.",
				Params: map[string]any{"type": "object", "properties": map[string]any{
					"path":      map[string]any{"type": "string"},
					"from_line": map[string]any{"type": "integer"}},
					"required": []string{"path"}}}}
		var own []Tool
		for _, t := range tools {
			switch {
			case t.Name == "rules":
			case e.Code != "" && (t.Name == "read_code" || t.Name == "find_code"):
			case e.Code == "bare" && (t.Name == "object_info" || t.Name == "run_scenario"):
			default:
				own = append(own, t)
			}
		}
		if e.Code != "" { // замер: код – инструментами templatize, как у агента без исполнителя
			general = general[:1]
			if e.Code == "bare" {
				general = nil
			}
			for _, t := range e.MCP.Tools() {
				if t.Name == "grep" || t.Name == "glob" || t.Name == "read" {
					own = append(own, t)
				}
			}
		}
		return append(general, own...)
	}
	if e.MCP != nil { // поиск и чтение по всей конфигурации
		tools = append(tools, e.MCP.Tools()...)
	}
	return tools
}

// Exec – исполнить вызов инструмента; ошибка входа или исполнения – текстом для модели. Паника исполнителя на
// незнакомом коде роняла бы весь сервис – она тоже становится ошибкой вызова.
func (e *Env) Exec(c Call) (out string) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("chat: паника %s %s: %v\n%s", c.Name, c.Args, p, debug.Stack())
			out = fmt.Sprintf("Ошибка: исполнение прервано (%v)", p)
		}
	}()
	var err error
	switch c.Name {
	case "object_info":
		out, err = e.objectInfo(c.Args)
	case "run_scenario":
		out, err = e.scenario(c.Args)
	case "rules":
		out, err = e.rulesTool(c.Args)
	case "read_code":
		out, err = e.readCode(c.Args)
	case "find_object":
		out, err = e.findObject(c.Args)
	case "ready": // в чате ход ответа перехватывает агент; внешнему агенту (MCP) – просто сигнал
		out = "Прочитано достаточно – пиши ответ."
	case "read":
		if e.Object == "" && e.Code == "" || e.MCP == nil { // в чате страницы и в замере Code read – инструмент MCP
			out, err = e.readFile(c.Args)
		} else {
			out, err = e.MCP.Call(c.Name, c.Args, e.Repo.Name)
		}
	case "find_code":
		out, err = e.findCode(c.Args)
	default:
		if e.MCP != nil && e.MCP.Has(c.Name) {
			out, err = e.MCP.Call(c.Name, c.Args, e.Repo.Name)
		} else {
			err = fmt.Errorf("нет инструмента %s", c.Name)
		}
	}
	if err != nil {
		return "Ошибка: " + errText(err)
	}
	return out
}

func errText(err error) string {
	if s, ok := flows.PyExcText(err); ok {
		return s
	}
	return err.Error()
}

// objectOf – «Вид.Имя» из аргумента или объект страницы.
func (e *Env) objectOf(obj string) string {
	if obj = strings.TrimSpace(obj); obj == "" {
		return e.Object
	}
	return obj
}

func (e *Env) objectInfo(args string) (string, error) {
	var a struct{ Object string }
	if err := json.Unmarshal([]byte(orEmpty(args)), &a); err != nil {
		return "", fmt.Errorf("аргументы не разобраны: %w", err)
	}
	ref := e.objectOf(a.Object)
	t, name, _, err := source.ParseObject(ref)
	if err != nil {
		return "", err
	}
	if t == "Enum" {
		xs, err := e.Repo.EnumXMLs(name)
		if err != nil {
			return "", err
		}
		if len(xs) == 0 {
			return "", fmt.Errorf("перечисления %s в конфигурации нет", name)
		}
		var b strings.Builder
		for i, x := range xs {
			m, err := meta.LoadMeta(x)
			if err != nil {
				return "", err
			}
			if i == 0 {
				fmt.Fprintf(&b, "Перечисление.%s «%s», значений %d\n", name, m.Synonym, len(m.ValueNames))
			} else {
				fmt.Fprintf(&b, "Расширение добавляет %d:\n", len(m.ValueNames))
			}
			for _, v := range m.ValueNames {
				fmt.Fprintf(&b, "- %s «%s»\n", v[0], v[1])
			}
		}
		return b.String(), nil
	}
	m, err := e.meta(ref, t, name)
	if err != nil {
		return "", err
	}
	if ref != e.Object { // другой объект – и процедуры его модулей, чтобы читать код без поиска
		return e.describe(ref, m) + e.procIndex(ref+"."), nil
	}
	return e.describe(ref, m), nil
}

// meta – метаданные объекта с расширениями и раскрытыми определяемыми типами.
func (e *Env) meta(ref, t, name string) (*meta.Meta, error) {
	x, ok, err := e.Repo.ObjectXML(t, name)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("объекта %s в конфигурации нет", ref)
	}
	m, err := meta.LoadMeta(x)
	if err != nil {
		return nil, err
	}
	ext, err := e.Repo.ObjectXMLExt(t, name)
	if err != nil {
		return nil, err
	}
	if m, err = meta.MergeMeta(m, ext); err != nil {
		return nil, err
	}
	return meta.ExpandDefinedTypes(m, e.Repo.DefinedType)
}

// describe – метаданные объекта текстом для модели.
func (e *Env) describe(ref string, m *meta.Meta) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s «%s»\n", ref, m.Synonym)
	if m.Kind == "Document" {
		if m.Posting {
			fmt.Fprintf(&b, "Проводится. Регистры движений (%d): %s\n", len(m.RegisterRecords),
				strings.Join(e.named(m.RegisterRecords), ", "))
		} else {
			b.WriteString("Не проводится\n")
		}
	}
	if m.RegisterType != "" {
		fmt.Fprintf(&b, "Вид регистра: %s\n", map[string]string{"Balance": "остатков", "Turnovers": "оборотов"}[m.RegisterType])
	}
	if m.Periodicity != "" {
		fmt.Fprintf(&b, "Периодичность: %s; режим записи: %s\n", m.Periodicity, m.WriteMode)
	}
	if len(m.Owners) > 0 {
		fmt.Fprintf(&b, "Владельцы: %s\n", strings.Join(ruRefs(m.Owners), ", "))
	}
	enums := map[string]bool{}
	fo := e.foNotes()
	_, name, _, _ := source.ParseObject(ref)
	own := m.Kind + "." + name
	section := map[string]string{"Attribute": "Реквизиты", "Dimension": "Измерения", "Resource": "Ресурсы"}
	for _, role := range []string{"Dimension", "Resource", "Attribute"} {
		var lines []string
		for n, a := range m.Attrs.All() {
			if a.Role == role || role == "Attribute" && a.Role == "" {
				lines = append(lines, attrLine(n, a, enums, fo(own+"."+role+"."+n)))
			}
		}
		if len(lines) > 0 {
			fmt.Fprintf(&b, "\n%s (%d):\n%s\n", section[role], len(lines), strings.Join(lines, "\n"))
		}
	}
	if m.TS.Len() > 0 {
		fmt.Fprintf(&b, "\nТабличные части (%d):\n", m.TS.Len())
		for n, ts := range m.TS.All() {
			req := ""
			if ts.Required {
				req = ", обязательна (без строк проверка заполнения откажет)"
			}
			tsKey := own + ".TabularSection." + n
			fmt.Fprintf(&b, "- %s «%s»%s%s, колонки:\n", n, ts.Synonym, req, fo(tsKey))
			for c, a := range ts.Cols.All() {
				b.WriteString("  " + attrLine(c, a, enums, fo(tsKey+".Attribute."+c)) + "\n")
			}
		}
	}
	if len(m.Forms) > 0 {
		fmt.Fprintf(&b, "\nФормы: %s\n", strings.Join(m.Forms, ", "))
	}
	if len(enums) > 0 {
		var names, small, big []string
		for r := range enums {
			names = append(names, r)
		}
		sort.Strings(names)
		for _, r := range names {
			if vals := e.enumValues(strings.TrimPrefix(r, "Перечисление.")); len(vals) > 0 && len(vals) <= enumInline {
				small = append(small, "- "+r+": "+strings.Join(vals, ", "))
			} else {
				big = append(big, r)
			}
		}
		if len(small) > 0 {
			fmt.Fprintf(&b, "\nЗначения перечислений (имя «как видит пользователь»):\n%s\n", strings.Join(small, "\n"))
		}
		if len(big) > 0 {
			fmt.Fprintf(&b, "\nЗначения остальных перечислений (%s) – object_info с объектом «Перечисление.Имя».\n",
				strings.Join(big, ", "))
		}
	}
	return b.String()
}

// enumValues – значения перечисления с расширениями: «Имя «Синоним»».
func (e *Env) enumValues(name string) []string {
	xs, err := e.Repo.EnumXMLs(name)
	if err != nil {
		return nil
	}
	var out []string
	for _, x := range xs {
		m, err := meta.LoadMeta(x)
		if err != nil {
			return nil
		}
		for _, v := range m.ValueNames {
			out = append(out, v[0]+" «"+v[1]+"»")
		}
	}
	return out
}

// synonym – синоним объекта «Тип.Имя» (тип английский): из графа, нет там – из XML объекта; нет – пусто.
func (e *Env) synonym(t, name string) string {
	key := t + "." + name
	if v, ok := e.synonyms.Load(key); ok {
		return v.(string)
	}
	v := ""
	if syn, _ := e.Repo.Synonyms(); syn != nil {
		v, _ = syn.Get(source.Object{Type: t, Name: name})
	}
	if dir, ok := source.ExtDirs.Get(t); ok && v == "" {
		if x, ok, err := e.Repo.Read(dir+"/"+name+".xml", ""); err == nil && ok {
			if _, rest, ok := strings.Cut(x, "<Synonym>"); ok {
				if _, rest, ok = strings.Cut(rest, "<v8:content>"); ok {
					v, _, _ = strings.Cut(rest, "</v8:content>")
				}
			}
		}
	}
	e.synonyms.Store(key, v)
	return v
}

// named – ссылки «AccumulationRegister.X» → «РегистрНакопления.X «Синоним»».
func (e *Env) named(refs []string) []string {
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = ruRef(r)
		if t, n, ok := strings.Cut(r, "."); ok {
			if v := e.synonym(t, n); v != "" {
				out[i] += " «" + v + "»"
			}
		}
	}
	return out
}

// foNotes – по ключу состава опций («Document.X.Attribute.Y», «Document.X.TabularSection.T.Attribute.C») – какие
// функциональные опции включают элемент: «; опции: «Синоним» (Имя)»; нет – пусто.
func (e *Env) foNotes() func(key string) string {
	idx, err := e.Repo.FunctionalOptions()
	if err != nil {
		return func(string) string { return "" }
	}
	return func(key string) string {
		names, ok := idx.ByObject.Get(key)
		if !ok || len(names) == 0 {
			return ""
		}
		out := make([]string, len(names))
		for i, n := range names {
			out[i] = n
			if v := e.synonym("FunctionalOption", n); v != "" {
				out[i] = "«" + v + "» (" + n + ")"
			}
		}
		return "; опции: " + strings.Join(out, ", ")
	}
}

func attrLine(name string, a *meta.Attr, enums map[string]bool, note string) string {
	var types []string
	for _, t := range a.Types {
		r := ruType(t)
		if strings.HasPrefix(r, "Перечисление.") {
			enums[r] = true
		}
		types = append(types, r)
	}
	s := fmt.Sprintf("- %s «%s»: %s", name, a.Synonym, strings.Join(types, " | "))
	if a.Required {
		s += "; обязательный"
	}
	if a.Fill != nil && a.Fill.Text != "" {
		s += "; заполнение по умолчанию " + ruRef(a.Fill.Text)
	}
	return s + note
}

var refKinds = map[string]string{"CatalogRef": "Справочник", "DocumentRef": "Документ", "EnumRef": "Перечисление",
	"ChartOfCharacteristicTypesRef": "ПланВидовХарактеристик", "ChartOfAccountsRef": "ПланСчетов",
	"ChartOfCalculationTypesRef": "ПланВидовРасчета", "BusinessProcessRef": "БизнесПроцесс", "TaskRef": "Задача",
	"ExchangePlanRef": "ПланОбмена", "DefinedType": "ОпределяемыйТип", "Characteristic": "Характеристика"}

var simpleTypes = map[string]string{"string": "Строка", "decimal": "Число", "dateTime": "Дата", "boolean": "Булево",
	"ValueStorage": "ХранилищеЗначения", "UUID": "УникальныйИдентификатор", "TypeDescription": "ОписаниеТипов"}

// ruType – тип из XML («cfg:CatalogRef.Партнеры», «xs:string») → имя 1С («Справочник.Партнеры», «Строка»).
func ruType(t string) string {
	if i := strings.IndexByte(t, ':'); i >= 0 {
		t = t[i+1:]
	}
	kind, rest, _ := strings.Cut(t, ".")
	if r, ok := refKinds[kind]; ok && rest != "" {
		return r + "." + rest
	}
	if r, ok := simpleTypes[t]; ok {
		return r
	}
	return t
}

var enKinds = func() map[string]string {
	m := map[string]string{}
	for _, ru := range source.RuTypes.Keys() {
		en, _ := source.RuTypes.Get(ru)
		m[en] = ru
	}
	return m
}()

// ruRef – «AccumulationRegister.ЗаказыПоставщикам» → «РегистрНакопления.ЗаказыПоставщикам».
func ruRef(s string) string {
	kind, rest, ok := strings.Cut(s, ".")
	if r, found := enKinds[kind]; found && ok {
		return r + "." + rest
	}
	return s
}

func ruRefs(xs []string) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = ruRef(x)
	}
	return out
}

func orEmpty(s string) string {
	if strings.TrimSpace(s) == "" {
		return "{}"
	}
	return s
}

// scenario – run_scenario: журнал этапов.
func (e *Env) scenario(args string) (string, error) {
	if e.Offload != nil {
		if out, ok := e.Offload(e.Repo, e.Object, args); ok {
			return out, nil
		}
	}
	return Scenario(e.Repo, e.Object, args)
}

// Scenario – run_scenario на конфигурации rp: журнал этапов; object – объект страницы (объект сценария, когда его нет в
// аргументах), args – аргументы инструмента (JSON).
func Scenario(rp *source.Repo, object, args string) (string, error) {
	var a struct {
		Object   string
		Action   string
		Existing bool
		Data     json.RawMessage
		Change   []struct {
			Field string
			Value json.RawMessage
		}
		Fo map[string]bool
	}
	if err := json.Unmarshal([]byte(orEmpty(args)), &a); err != nil {
		return "", fmt.Errorf("аргументы не разобраны: %w", err)
	}
	data := canon.Obj{}
	if len(a.Data) > 0 && string(a.Data) != "null" {
		v, err := canon.Parse(a.Data)
		if err != nil {
			return "", fmt.Errorf("data: %w", err)
		}
		o, ok := v.(canon.Obj)
		if !ok {
			return "", fmt.Errorf("data: ожидается объект")
		}
		data = o
	}
	change := []any{}
	for _, c := range a.Change {
		v, err := canon.Parse(c.Value)
		if err != nil {
			return "", fmt.Errorf("change %s: %w", c.Field, err)
		}
		change = append(change, []any{c.Field, v})
	}
	fo := canon.Obj{}
	for k, v := range a.Fo {
		fo = append(fo, canon.KV{K: k, V: v})
	}
	post := a.Action == "post"
	obj := strings.TrimSpace(a.Object)
	if obj == "" {
		obj = object
	}
	spec := canon.O("base", obj, "form", nil, "existing", a.Existing, "data", data,
		"change", change, "write", post || a.Action == "write", "post", post, "session_date", nil, "fo", fo,
		"flow", false)
	runner := flows.NewRunner(rp)
	run, err := runner.Run(spec)
	if err != nil {
		return "", err
	}
	b, err := flows.NewBrief(run, nil)
	if err != nil {
		return "", err
	}
	if err := b.Cross(); err != nil {
		return "", err
	}
	return b.Markdown(flows.Budget), nil
}

// rulesTool – rules: правила объекта по базовому сценарию (baseData), раздел topic.
func (e *Env) rulesTool(args string) (string, error) {
	var a struct{ Object, Action, Topic string }
	if err := json.Unmarshal([]byte(orEmpty(args)), &a); err != nil {
		return "", fmt.Errorf("аргументы не разобраны: %w", err)
	}
	ref := e.objectOf(a.Object)
	t, name, _, err := source.ParseObject(ref)
	if err != nil {
		return "", err
	}
	m, err := e.meta(ref, t, name)
	if err != nil {
		return "", err
	}
	if a.Action == "" {
		a.Action = "write"
		if m.Kind == "Document" && m.Posting {
			a.Action = "post"
		}
	}
	post := a.Action == "post"
	data := baseData(m)
	spec := canon.O("base", ref, "form", nil, "existing", false, "data", data, "change", []any{},
		"write", post || a.Action == "write", "post", post, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	// первый расчёт правил объекта – минуты: вопрос его не ждёт, расчёт доходит в фоне и ложится в кеш
	type built struct {
		r   *rulesMap
		err error
	}
	done := make(chan built, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				log.Printf("chat: паника правил %s: %v\n%s", ref, p, debug.Stack())
				done <- built{err: fmt.Errorf("расчёт правил прерван (%v)", p)}
			}
		}()
		r, err := e.rules(spec)
		done <- built{r, err}
	}()
	var r *rulesMap
	select {
	case b := <-done:
		if b.err != nil {
			return "", b.err
		}
		r = b.r
	case <-time.After(cmp.Or(e.RulesWait, rulesWait)):
		return "Правила этого объекта ещё считаются (первый раз – несколько минут): отвечай по коду (read_code, " +
			"find_code) и run_scenario, rules больше не вызывай.", nil
	}
	what := map[string]string{"open": "открыть форму", "write": "записать", "post": "провести"}[a.Action]
	return fmt.Sprintf("Правила %s, базовый сценарий: новый, %s; данные: %s.\n", ref, what, canon.PyStr(data)) +
		RulesText(r.Map, r.Base, a.Topic, rulesBudget), nil
}
