// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/compose_fill.py
//
// Данные примера отчёта от модели – «Заполнить примером» ленты «Сформировать» (решение пользователя 27.10.2026:
// «каких данных не хватает – писать, нужна возможность заполнить»).
//
// Модель 1С не исполняет и имён конфигурации не угадывает: ей дают отчёт словами – ленту «Сформировать» и таблицы, из
// которых отчёт берёт строки, с полями (тип, у перечисления – значения, у ссылки – справочник), – и она придумывает
// записи этих таблиц: значения полей строками. Здесь – вход модели (FillContext, FillPrompt), схема ответа и проверка
// (FillCheck: таблицы и поля – только из входа, перечисление – одно из значений, ссылка – наименование элемента
// справочника, дата, число, булево) → данные базы примера ленты: записи регистров, справочников («№N» – ссылка на
// элемент) и документов (шапка и строки табличных частей, которые читает отчёт; табличная часть – отдельная таблица
// входа «Документ.Имя.Часть», строка – с номером своего документа). Документ ложится в базу загрузкой, как данные
// обмена (as_posted). Сеть, кеш и ограничения – service/flow_fill.
package viz

import (
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

// FillVersion – VERSION: правка промпта, входа или проверки – новая версия: старые ответы в кеше не берутся.
const FillVersion = 5

const (
	cfRowsMax   = 10 // записей таблицы – не больше (формирование на базе примера укладывается в бюджет)
	cfFieldsMax = 48 // полей таблицы во входе (регистр выручки ERP читает 30 ресурсов)
	cfEnumMax   = 40 // значений перечисления во входе
	cfPartsMax  = 20 // строк табличной части – не больше (по 1–4 на документ)
	cfRefDepth  = 2  // реквизиты справочников по ссылкам – на столько уровней
)

var (
	// TABLES: таблицы, которые модель заполняет: вид метаданных → начало ключа данных примера
	cfTables = map[string]string{"InformationRegister": "РегистрСведений", "AccumulationRegister": "РегистрНакопления",
		"Catalog": "Справочник", "Document": "Документ"}
	// REFS: ссылки, которые модель задаёт наименованием: вид ссылки → (вид метаданных, начало ключа данных примера)
	cfRefs = map[string][2]string{"CatalogRef": {"Catalog", "Справочник"},
		"ChartOfCharacteristicTypesRef": {"ChartOfCharacteristicTypes", "ПланВидовХарактеристик"}}
	// поле ресурса в виртуальной таблице: «КоличествоОстаток» – поле «Количество»
	cfVTSuffix = []string{"", "остаток", "оборот", "приход", "расход", "начальныйостаток", "конечныйостаток"}
	cfPeriodic = map[string]string{"Second": "по секундам", "Day": "по дням", "Month": "по месяцам",
		"Quarter": "по кварталам", "Year": "по годам", "RecorderPosition": "по регистратору"}
	cfCatalogKinds = map[string]string{"Справочник": "Catalog", "ПланВидовХарактеристик": "ChartOfCharacteristicTypes"}
	cfSimple       = map[string][2]string{"xs:dateTime": {"date", "дата"}, "xs:date": {"date", "дата"},
		"xs:decimal": {"number", "число"}, "xs:boolean": {"bool", "булево"}, "xs:string": {"string", "строка"}}
	cfRoleWords = map[string]string{"Dimension": "измерение", "Resource": "ресурс", "Attribute": "реквизит"}

	reCfWord    = pyre.MustCompile(`[^\W\d][\wЁё]*`, 0)
	reCfRef     = pyre.MustCompile(`(?:cfg:)?(\w+Ref)\.(\w+)`, 0)
	reCfISO     = pyre.MustCompile(`(\d{4})-(\d\d)-(\d\d)`, 0)
	reCfDates   = pyre.MustCompile(`\d\d\.\d\d\.\d{4}`, 0)
	reCfDotted  = pyre.MustCompile(`\.([^\W\d][\wЁё]*)`, 0)
	reCfDateRu  = pyre.MustCompile(`(\d\d)\.(\d\d)\.(\d{4})(?:\s.*)?`, 0)
	reCfDateISO = pyre.MustCompile(`(\d{4})-(\d\d)-(\d\d)(?:[T\s].*)?`, 0)
	reCfSpaces  = pyre.MustCompile("[\\s ]", 0)
)

// FillSystem – SYSTEM: инструкция модели.
const FillSystem = `Ты придумываешь правдоподобные данные для отчёта 1С, чтобы аналитик увидел, как отчёт работает на настоящих данных: откуда строки, какие проходят отбор, как считаются показатели. Тебе дают отчёт словами – его ленту «Сформировать» (параметры, откуда строки и как таблицы соединены, условия отбора, показатели, группировки) – и таблицы, которые нужно заполнить, с полями (тип поля; у перечисления – допустимые значения; у ссылки – справочник).

Придумай одну типичную, понятную ситуацию для этого отчёта (например, небольшая производственная компания арендует пять основных средств) и записи таблиц под неё:
- task – ситуация одной фразой: что происходит в компании, без слов об отчёте, отборе и записях;
- tables – по каждой таблице из входа: table – ключ таблицы как во входе, rows – записи, values – значения полей записи: field – имя поля как во входе, value – значение строкой.

Правила значений:
- ссылка на справочник – наименование элемента, как его пишут в настоящей базе; один и тот же элемент – одним и тем же наименованием во всех таблицах (по нему таблицы соединяются); справочник среди таблиц входа – его элементы с реквизитами, на них и ссылайся;
- перечисление – одно из значений, как во входе;
- дата – ДД.ММ.ГГГГ, строго внутри периода отчёта из входа (иначе записи в отчёт не попадут);
- число – цифрами, без пробелов и единиц; булево – «да» или «нет»;
- регистр накопления остатков: «ВидДвижения» – «Приход» или «Расход», приходов больше, чем расходов;
- документ: запись – его шапка, «Номер» – свой у каждого документа, дата – внутри периода; табличная часть – отдельная таблица «Документ.Имя.Часть»: у каждого документа 1–4 строки, поле «Документ» строки – номер её документа.

Правила записей:
- заполняй все поля из входа (их читает отчёт);
- первая таблица – 5–8 записей; большинство проходит условия отбора, но 1–2 – нет: аналитик увидит, что отбор отсекает; присоединённые таблицы – записи для большинства записей первой с теми же значениями полей соединения;
- только таблицы и поля из входа; названия – по-русски, как в настоящей базе, без слов «пример», «тест», «демо».`

// FillSchema – SCHEMA: схема ответа модели.
var FillSchema = func() canon.Obj {
	value := canon.O("type", "object", "additionalProperties", false, "required", []any{"field", "value"},
		"properties", canon.O("field", canon.O("type", "string"), "value", canon.O("type", "string")))
	row := canon.O("type", "object", "additionalProperties", false, "required", []any{"values"},
		"properties", canon.O("values", canon.O("type", "array", "items", value)))
	table := canon.O("type", "object", "additionalProperties", false, "required", []any{"table", "rows"},
		"properties", canon.O("table", canon.O("type", "string"), "rows", canon.O("type", "array", "items", row)))
	return canon.O("type", "object", "additionalProperties", false, "required", []any{"task", "tables"},
		"properties", canon.O("task", canon.O("type", "string"), "tables", canon.O("type", "array", "items", table)))
}()

// cfField – поле таблицы входа: имя, название, вид (string | date | number | bool | enum | ref), словами, читает ли
// отчёт; у перечисления – значения (имя, представление), имя перечисления, поле одного типа; у ссылки – ключ
// справочника и варианты ссылок составного типа (alts – только до _same_refs и _ref_attrs).
type cfField struct {
	name, title, kind, words string
	used                     bool
	enum                     [][2]string
	of                       string
	one                      bool
	ref                      string
	alts                     [][2]string
	recs                     []string // поле «Регистратор» (сверх оракула, ext_compose.go): ключи таблиц документов
}

// cfTable – таблица входа: ключ данных примера, id узла, название, вид, пояснение, поля; part – у табличной части
// документа (ключ документа, имя части).
type cfTable struct {
	key, id, title, what, about string
	part                        *[2]string
	fields                      []*cfField
}

// FillCtx – вход модели (context): отчёт, дата сеанса, лента строками, период (nil – нет), таблицы, пропущенные
// таблицы (их модель не заполняет).
type FillCtx struct {
	Report, Date string
	Lane         []string
	Period       *[2]string
	tables       []*cfTable
	Skipped      []string
	Links        []string // сверх оракула (ext_compose.go): запросы кода отчёта по таблицам входа
	Rules        []string // сверх оракула (ext_compose.go): правила связей записей из соединений запросов кода
}

// HasTables – ctx["tables"] не пусто.
func (c *FillCtx) HasTables() bool { return len(c.tables) > 0 }

// FillContext – context: отчёт name и его лента (diagram ленты «Сформировать») → вход модели. Таблицы – из «чего не
// хватает» ленты (need).
func FillContext(repo *source.Repo, name string, diagram any, sdate string) (out *FillCtx, err error) {
	err = catchAll(func() { out = fillContext(repo, name, diagram, sdate) })
	return out, err
}

func fillContext(repo *source.Repo, name string, diagram any, sdate string) *FillCtx {
	metaOf := dcs.MetaReader(repo)
	xml, _, err := repo.ObjectXML("Report", name)
	throwErr(err)
	schema, err := dcs.Load(repo, "Report", name, xml)
	throwErr(err)
	tokens := cfTokens(schema)
	more := ""
	var links, rules []string
	if base.Ext {
		// сверх оракула (ext_compose.go): слова запросов кода отчёта – и исполненных, и тех, что модель видит во входе
		// (их поля – поля входа: КорПартия расхода в производство)
		more = cfCodeReads(diagram, tokens)
		links = cfLinks(diagram)
		rules = cfRules(diagram)
		more += cfLinkWords(append(slices.Clone(links), rules...), tokens)
	}
	rmeta := metaOf.Of("Report", name)
	var tables []*cfTable
	var skipped []string
	for _, t := range jlist(orList(jget(diagram, "need"))) {
		k, n, _ := strings.Cut(pyStr(jget(t, "id")), ".")
		title, what := pyStr(orStrAny(jget(t, "title"))), pyStr(orStrAny(jget(t, "what")))
		if _, ok := cfTables[k]; !ok {
			skipped = append(skipped, orStr(what, k)+" «"+orStr(title, n)+"»")
			continue
		}
		m := metaOf.Of(k, n)
		key := cfTables[k] + "." + cfMetaName(m, n)
		id := pyStr(jget(t, "id"))
		tables = append(tables, &cfTable{key: key, id: id, title: orStr(title, n), what: what, about: cfAbout(k, m),
			fields: cfFields(k, m, metaOf, tokens)})
		if k == "Document" {
			for _, p := range cfParts(m, metaOf, tokens) {
				doc := &cfField{name: "Документ", title: "Документ", kind: "string", used: true,
					words: "номер документа (поле «Номер» его шапки)"}
				tables = append(tables, &cfTable{key: key + "." + p.name, id: id, title: orStr(title, n) +
					", табличная часть «" + p.title + "»", what: "строки табличной части документа",
					part: &[2]string{key, p.name}, fields: append([]*cfField{doc}, p.fields...)})
			}
		}
	}
	cfSameRefs(tables)
	tables = cfRefAttrs(tables, schema, metaOf, more)
	if base.Ext {
		cfRecorderFields(tables, metaOf, tokens)
		cfDocRefFields(tables, metaOf, tokens)
	}
	report := source.Humanize(name)
	if rmeta != nil && rmeta.Synonym != "" {
		report = rmeta.Synonym
	}
	return &FillCtx{Report: report, Date: sdate, Lane: FillLaneWords(diagram), Period: FillPeriod(diagram, sdate),
		tables: tables, Skipped: skipped, Links: links, Rules: rules}
}

// cfMetaName – m.get("name") or n.
func cfMetaName(m *meta.Meta, n string) string {
	if m != nil && m.Name != "" && m.Name != meta.NoName {
		return m.Name
	}
	return n
}

// FillPeriod – period: период отчёта датами для дат записей: (начало, конец) «ДД.ММ.ГГГГ» по значению шага
// «Параметры» («01.10.2026 – 31.12.2026» или стандартный период словами – от даты сеанса, как у платформы), конец – не
// позже даты сеанса; периода нет или не посчитать – с начала месяца сеанса по дату сеанса; дата сеанса не
// ГГГГ-ММ-ДД – nil.
func FillPeriod(d any, sdate string) *[2]string {
	m := reCfISO.FullMatch(sdate)
	if m == nil {
		return nil
	}
	y, mo, dd := m.Group(1), m.Group(2), m.Group(3)
	day := dd + "." + mo + "." + y
	var ps any = newD()
	for _, s := range jlist(orList(jget(d, "steps"))) {
		if strings.HasSuffix(pyStr(jgetOr(s, "id", "")), "#compose.params") {
			ps = s
			break
		}
	}
	fill := orDict(jget(ps, "fill"))
	var got *[2]string
	if isStr(jget(fill, "how"), "период") {
		v := pyStr(orStrAny(jget(fill, "value")))
		dates := reCfDates.FindAll(v)
		if len(dates) == 2 {
			got = &[2]string{dates[0], dates[1]}
		} else if a, b, ok := base.PeriodDates(py.Lower(strings.ReplaceAll(v, " ", "")),
			&base.Date{S: y + mo + dd + "000000"}); ok {
			got = &[2]string{a.S[6:8] + "." + a.S[4:6] + "." + a.S[:4], b.S[6:8] + "." + b.S[4:6] + "." + b.S[:4]}
		}
	}
	if got == nil {
		return &[2]string{"01." + mo + "." + y, day}
	}
	key := func(x string) string { return py.Slice(x, 6, py.Len(x)) + py.Slice(x, 3, 5) + py.Slice(x, 0, 2) }
	end := got[1]
	if key(got[0]) <= key(day) && key(day) < key(got[1]) {
		end = day
	}
	return &[2]string{got[0], end}
}

// cfRefAttrs – _ref_attrs: справочники, реквизиты которых отчёт читает через ссылку («....Номенклатура.Артикул» – в
// запросе, путём поля схемы или настроек варианта), – таблицами входа с наименованием и этими реквизитами. На
// cfRefDepth уровней ссылок.
func cfRefAttrs(tables []*cfTable, schema *dcs.Schema, metaOf *dcs.MetaOf, more string) []*cfTable {
	var parts []string
	if more != "" {
		parts = append(parts, more) // сверх оракула: запросы кода отчёта (ext_compose.go)
	}
	for _, ds := range schema.Sets {
		parts = append(parts, ds.Query)
		for _, it := range ds.Items {
			parts = append(parts, it.Query)
		}
	}
	for _, f := range schema.Fields.Values() {
		parts = append(parts, f.Path)
	}
	for _, v := range schema.Variants {
		if v.Settings != nil {
			parts = append(parts, etree.ToString(v.Settings))
		}
	}
	text := strings.Join(parts, "\n")
	// реквизит после точки в путях отчёта, который не поле таблиц входа, – реквизит справочника по ссылке
	dotted := map[string]bool{}
	for _, m := range reCfDotted.FindIter(text) {
		dotted[py.Lower(m.Group(1))] = true
	}
	for _, t := range tables {
		for _, f := range t.fields {
			delete(dotted, py.Lower(f.name))
		}
	}
	delete(dotted, "наименование")
	todo := slices.Clone(tables)
	for range cfRefDepth {
		want := py.NewDict[string, map[string]bool]()
		for _, t := range todo {
			for _, f := range t.fields {
				if f.kind != "ref" {
					continue
				}
				got, ok := want.Get(f.ref)
				if !ok {
					got = map[string]bool{}
					want.Set(f.ref, got)
				}
				re := pyre.MustCompile(`(?i)(?<![\wЁё])`+pyre.Escape(f.name)+`\.([^\W\d][\wЁё]*)`, 0)
				for _, m := range re.FindIter(text) {
					got[py.Lower(m.Group(1))] = true
				}
			}
		}
		todo = nil
		for key, attrs := range want.All() {
			ru, n, _ := strings.Cut(key, ".")
			kind, ok := cfCatalogKinds[ru]
			if !ok {
				continue
			}
			m := metaOf.Of(kind, n)
			all := map[string]bool{}
			for a := range attrs {
				all[a] = true
			}
			if m != nil {
				for an := range m.Attrs.All() {
					if dotted[py.Lower(an)] {
						all[py.Lower(an)] = true
					}
				}
			}
			if len(all) == 0 {
				continue
			}
			var old *cfTable
			for _, t := range tables {
				if t.key == key {
					old = t
					break
				}
			}
			var fields []*cfField
			if old != nil {
				fields = old.fields
			} else {
				fields = []*cfField{{name: "Наименование", title: "Наименование", kind: "string", words: "строка",
					used: true}}
			}
			names := map[string]bool{}
			for _, f := range fields {
				names[py.Lower(f.name)] = true
			}
			if m != nil {
				for an, a := range m.Attrs.All() {
					if !all[py.Lower(an)] || names[py.Lower(an)] {
						continue
					}
					if ft := cfFType(a.Types, metaOf, nil); ft != nil {
						ft.name, ft.title, ft.used = an, orStr(a.Synonym, source.Humanize(an)), true
						fields = append(fields, ft)
					}
				}
			}
			if old != nil {
				old.fields = fields
				continue
			}
			if len(fields) < 2 {
				continue
			}
			title := source.Humanize(n)
			if m != nil && m.Synonym != "" {
				title = m.Synonym
			}
			t := &cfTable{key: key, id: kind + "." + n, title: title, what: "справочник",
				about: "элементы, на которые ссылаются записи выше", fields: fields}
			tables = append(tables, t)
			todo = append(todo, t)
		}
	}
	for _, t := range tables {
		for _, f := range t.fields {
			f.alts = nil
		}
	}
	return tables
}

// cfSameRefs – _same_refs: ссылка составного типа – на справочник, как у поля с тем же именем в другой таблице, где
// он один: по этому полю таблицы соединяются, а придуманный элемент – запись одного справочника.
func cfSameRefs(tables []*cfTable) {
	one := map[string][2]string{}
	for _, t := range tables {
		for _, f := range t.fields {
			if len(f.alts) == 1 {
				if _, ok := one[py.Lower(f.name)]; !ok {
					one[py.Lower(f.name)] = f.alts[0]
				}
			}
		}
	}
	for _, t := range tables {
		for _, f := range t.fields {
			alts := f.alts
			f.alts = nil
			want, ok := one[py.Lower(f.name)]
			if len(alts) > 1 && ok && slices.Contains(alts, want) {
				_, after, _ := strings.Cut(f.words, "»")
				f.ref, f.words = want[0], "ссылка на справочник «"+want[1]+"»"+after
			}
		}
	}
}

// cfAbout – _about: пояснение к таблице: периодичность регистра сведений, вид регистра накопления.
func cfAbout(kind string, m *meta.Meta) string {
	var p, rt string
	if m != nil {
		p, rt = m.Periodicity, m.RegisterType
	}
	switch kind {
	case "InformationRegister":
		if p != "" && p != "Nonperiodical" {
			if w, ok := cfPeriodic[p]; ok {
				p = w
			}
			return "периодический (" + p + ")"
		}
		return "непериодический"
	case "AccumulationRegister":
		if rt == "Turnovers" {
			return "оборотов"
		}
		return "остатков: приход и расход"
	case "Document":
		return "шапка; проведён"
	}
	return ""
}

// cfTokens – _tokens: слова запросов наборов схемы (в нижнем регистре): поле, имя которого в них есть, читает отчёт.
func cfTokens(schema *dcs.Schema) map[string]bool {
	out := map[string]bool{}
	for _, ds := range schema.Sets {
		qs := []string{ds.Query}
		for _, it := range ds.Items {
			qs = append(qs, it.Query)
		}
		for _, q := range qs {
			for _, m := range reCfWord.FindIter(q) {
				out[py.Lower(m.Group(0))] = true
			}
		}
	}
	return out
}

func cfUsed(name string, tokens map[string]bool) bool {
	low := py.Lower(name)
	for _, s := range cfVTSuffix {
		if tokens[low+s] {
			return true
		}
	}
	return false
}

// cfFields – _fields: поля таблицы для входа – нужные отчёту; поля, которые модель не задаёт (ссылка на документ,
// хранилище, уникальный идентификатор), – нет.
func cfFields(kind string, m *meta.Meta, metaOf *dcs.MetaOf, tokens map[string]bool) []*cfField {
	var out []*cfField
	if kind == "Catalog" {
		out = append(out, &cfField{name: "Наименование", title: "Наименование", kind: "string", words: "строка",
			used: true})
	}
	if kind == "Document" {
		out = append(out, &cfField{name: "Дата", title: "Дата", kind: "date", words: "дата документа", used: true},
			&cfField{name: "Номер", title: "Номер", kind: "string", used: true,
				words: "номер документа, свой у каждого (по нему – строки табличных частей)"})
		if tokens["проведен"] && m != nil && m.Posting {
			out = append(out, &cfField{name: "Проведен", title: "Проведен", kind: "bool", used: true,
				words: "булево: «да» – документ проведён, «нет» – только записан"})
		}
	}
	periodicity, regType := "Nonperiodical", ""
	if m != nil {
		periodicity, regType = orStr(m.Periodicity, "Nonperiodical"), m.RegisterType
	}
	if kind == "InformationRegister" && periodicity != "Nonperiodical" || kind == "AccumulationRegister" {
		out = append(out, &cfField{name: "Период", title: "Период", kind: "date", words: "дата", used: true})
	}
	if kind == "AccumulationRegister" && regType != "Turnovers" {
		out = append(out, &cfField{name: "ВидДвижения", title: "Вид движения", kind: "enum", words: "вид движения",
			enum: [][2]string{{"Приход", "Приход"}, {"Расход", "Расход"}}, used: true})
	}
	if m != nil {
		for n, a := range m.Attrs.All() {
			f := cfFType(a.Types, metaOf, tokens)
			if f == nil {
				continue
			}
			f.name, f.title = n, orStr(a.Synonym, source.Humanize(n))
			if role := cfRoleWords[a.Role]; role != "" {
				f.words += ", " + role
			}
			f.used = cfUsed(n, tokens)
			out = append(out, f)
		}
	}
	// только поля, которые читает отчёт: остальные пример не меняют, а вход модели длиннее
	var used []*cfField
	for _, f := range out {
		if f.used {
			used = append(used, f)
		}
	}
	if len(used) > cfFieldsMax {
		used = used[:cfFieldsMax]
	}
	return used
}

type cfPart struct {
	name, title string
	fields      []*cfField
}

// cfParts – _parts: табличные части документа, которые читает отчёт (имя – в словах запроса), с полями, которые он
// читает.
func cfParts(m *meta.Meta, metaOf *dcs.MetaOf, tokens map[string]bool) []cfPart {
	var out []cfPart
	if m == nil {
		return out
	}
	for n, p := range m.TS.All() {
		if !tokens[py.Lower(n)] {
			continue
		}
		var fields []*cfField
		for cn, a := range p.Cols.All() {
			if f := cfFType(a.Types, metaOf, tokens); f != nil && cfUsed(cn, tokens) {
				f.name, f.title, f.used = cn, orStr(a.Synonym, source.Humanize(cn)), true
				fields = append(fields, f)
			}
		}
		if len(fields) > 0 {
			if len(fields) > cfFieldsMax {
				fields = fields[:cfFieldsMax]
			}
			out = append(out, cfPart{n, orStr(p.Synonym, source.Humanize(n)), fields})
		}
	}
	return out
}

// cfFType – _ftype: типы поля → поле с видом и словами (enum, ref – с данными) | nil – поле модель не задаёт. Составной
// тип – ссылка на справочник, если она в нём есть, иначе первый понятный. Значения перечисления – сначала те, что в
// словах запроса (tokens).
func cfFType(types []string, metaOf *dcs.MetaOf, tokens map[string]bool) *cfField {
	refs := make([]*pyre.Match, len(types))
	for i, t := range types {
		refs[i] = reCfRef.FullMatch(t)
	}
	for _, r := range refs {
		if r == nil || r.Group(1) != "EnumRef" {
			continue
		}
		m := metaOf.Of("Enum", r.Group(2))
		var vals [][2]string
		if m != nil {
			for _, v := range m.ValueNames {
				if tokens[py.Lower(v[0])] {
					vals = append(vals, v)
				}
			}
			for _, v := range m.ValueNames {
				if !tokens[py.Lower(v[0])] {
					vals = append(vals, v)
				}
			}
		}
		if len(vals) > 0 {
			syn := source.Humanize(r.Group(2))
			if m.Synonym != "" {
				syn = m.Synonym
			}
			if len(vals) > cfEnumMax {
				vals = vals[:cfEnumMax]
			}
			return &cfField{kind: "enum", words: "перечисление «" + syn + "»", enum: vals,
				of: cfMetaName(m, r.Group(2)), one: len(types) == 1}
		}
	}
	var alts [][2]string
	for _, r := range refs {
		if r == nil {
			continue
		}
		kr, ok := cfRefs[r.Group(1)]
		if !ok {
			continue
		}
		m := metaOf.Of(kr[0], r.Group(2))
		syn := source.Humanize(r.Group(2))
		if m != nil && m.Synonym != "" {
			syn = m.Synonym
		}
		alts = append(alts, [2]string{kr[1] + "." + cfMetaName(m, r.Group(2)), syn})
	}
	if len(alts) > 0 {
		return &cfField{kind: "ref", words: "ссылка на справочник «" + alts[0][1] + "»", ref: alts[0][0], alts: alts}
	}
	for _, t := range types {
		if s, ok := cfSimple[t]; ok {
			return &cfField{kind: s[0], words: s[1]}
		}
	}
	return nil
}

// FillLaneWords – lane_words: лента «Сформировать» строками: шаг – заголовок и его строки (вложенные – с отступом,
// развилки – условием).
func FillLaneWords(d any) []string {
	out := []string{}
	var effs func(items any, pad string)
	effs = func(items any, pad string) {
		for _, e := range jlist(orList(items)) {
			if t := jget(e, "text"); truthy(t) {
				out = append(out, pad+"- "+pyStr(t))
			}
			effs(jget(e, "sub"), pad+"  ")
		}
	}
	for _, s := range jlist(orList(jget(d, "steps"))) {
		out = append(out, pyStr(jget(s, "title"))+":")
		effs(jget(s, "lead"), "  ")
		for _, f := range jlist(orList(jget(s, "forks"))) {
			line := "  - условие: " + pyStr(jget(f, "text"))
			if n := jget(f, "note"); truthy(n) {
				line += " (" + pyStr(n) + ")"
			}
			out = append(out, line)
		}
		effs(jget(s, "tail"), "  ")
	}
	return out
}

// FillPrompt – prompt: вход модели текстом.
func FillPrompt(ctx *FillCtx) string {
	head := "Отчёт «" + ctx.Report + "». Дата сеанса – " + cfRuDate(ctx.Date) + "."
	if ctx.Period != nil {
		head += " Период отчёта – с " + ctx.Period[0] + " по " + ctx.Period[1] + ": даты записей – в нём."
	}
	lines := []string{head, "", "Лента «Сформировать»:"}
	lines = append(lines, ctx.Lane...)
	lines = append(lines, "", "Таблицы, которые заполнить:")
	for i, t := range ctx.tables {
		l := itoa(i+1) + ". " + t.key + " – «" + t.title + "», " + t.what
		if t.about != "" {
			l += ", " + t.about
		}
		lines = append(lines, l, "   поля:")
		for _, f := range t.fields {
			extra := ""
			if len(f.enum) > 0 {
				vs := make([]string, len(f.enum))
				for j, v := range f.enum {
					vs[j] = "«" + v[1] + "»"
				}
				extra = " – одно из: " + strings.Join(vs, ", ")
			}
			l := "   - " + f.name
			if f.title != f.name {
				l += " «" + f.title + "»"
			}
			lines = append(lines, l+" – "+f.words+extra)
		}
	}
	lines = append(lines, cfRulesPrompt(ctx.Rules)...) // сверх оракула (ext_compose.go); у порта – пусто
	lines = append(lines, cfLinksPrompt(ctx.Links)...)
	return strings.Join(lines, "\n")
}

func cfRuDate(iso string) string {
	if m := reCfISO.FullMatch(iso); m != nil {
		return m.Group(3) + "." + m.Group(2) + "." + m.Group(1)
	}
	return iso
}

// cfCats – справочники ответа: ключ справочника → элементы по наименованию в нижнем регистре (по порядку) → поля.
type cfCats = *py.Dict[string, *py.Dict[string, D]]

// FillCheck – check: ответ модели → {"records": данные базы примера, "task", "notes": что отброшено, "rows": {ключ:
// записей}}. Таблицы и поля – только из входа (по имени или названию, без учёта регистра), значения – по типу поля;
// запись без единого значения – нет. Ссылка на справочник – элемент по наименованию (один на наименование во всех
// таблицах). Документ – запись as_posted (проведён, если отчёт читает «Проведен» и модель не сказала «нет»), строки
// его табличных частей – по номеру из поля «Документ».
func FillCheck(answer any, ctx *FillCtx) (out D, err error) {
	err = catchAll(func() { out = fillCheck(answer, ctx) })
	return out, err
}

func fillCheck(answer any, ctx *FillCtx) D {
	tables := map[string]*cfTable{}
	for _, t := range ctx.tables {
		tables[py.Lower(t.key)] = t
	}
	cats := py.NewDict[string, *py.Dict[string, D]]()
	notes := []any{}
	got := py.NewDict[string, []any]()
	parts := py.NewDict[string, []D]()
	byName := func(fs []*cfField) map[string]*cfField {
		out := map[string]*cfField{}
		for _, f := range fs {
			if _, ok := out[py.Lower(f.name)]; !ok {
				out[py.Lower(f.name)] = f
			}
			if _, ok := out[py.Lower(f.title)]; !ok {
				out[py.Lower(f.title)] = f
			}
		}
		return out
	}
	values := func(vals any, fields map[string]*cfField, odd, bad map[string]bool) D {
		rec := newD()
		for _, v := range jlist(orList(vals)) {
			v = orDict(v)
			name := py.Lower(py.Strip(pyStr(orStrAny(jget(v, "field")))))
			f := fields[name]
			if f == nil {
				if name != "ссылка" && name != "ref" { // ссылку записи даёт база, не модель – молча
					odd[pyStr(jget(v, "field"))] = true
				}
				continue
			}
			val := cfValue(f, jget(v, "value"), cats)
			if val == nil {
				bad[f.title] = true
				continue
			}
			rec.Set(f.name, val)
		}
		return rec
	}
	a := FromJSON(answer)
	var raw []any
	for _, t := range jlist(orList(jget(orDict(a), "tables"))) {
		if isDict(t) {
			raw = append(raw, t)
		}
	}
	// справочники-таблицы – первыми: ссылки других таблиц на их элементы – по наименованию
	sort.SliceStable(raw, func(i, j int) bool {
		ci := cfIsCatalog(pyStr(orStrAny(jget(raw[i], "table"))))
		cj := cfIsCatalog(pyStr(orStrAny(jget(raw[j], "table"))))
		return ci && !cj
	})
	for _, t := range raw {
		tb := tables[py.Lower(py.Strip(pyStr(orStrAny(jget(t, "table")))))]
		if tb == nil {
			notes = append(notes, "таблицы «"+pyStr(jget(t, "table"))+"» во входе нет – пропущена")
			continue
		}
		fields := byName(tb.fields)
		odd, bad := map[string]bool{}, map[string]bool{}
		limit := cfRowsMax
		if tb.part != nil {
			limit = cfPartsMax
			if !parts.Has(tb.key) {
				parts.Set(tb.key, nil)
			}
		} else if !got.Has(tb.key) {
			got.Set(tb.key, []any{})
		}
		rs := jlist(orList(jget(t, "rows")))
		if len(rs) > limit {
			rs = rs[:limit]
		}
		for _, r := range rs {
			rec := values(jget(orDict(r), "values"), fields, odd, bad)
			if rec.Len() == 0 {
				continue
			}
			ru, _, _ := strings.Cut(tb.key, ".")
			switch {
			case tb.part != nil:
				ps, _ := parts.Get(tb.key)
				parts.Set(tb.key, append(ps, rec))
			case cfCatalogKinds[ru] != "" && truthy(jget(rec, "Наименование")):
				it := cfItem(cats, tb.key, pyStr(jget(rec, "Наименование")))
				for k, v := range rec.All() {
					it.Set(k, v)
				}
			case strings.HasPrefix(tb.key, "Документ."):
				// документ – загрузкой, проведённым (без обработчиков записи и проведения)
				if slices.ContainsFunc(tb.fields, func(f *cfField) bool { return f.name == "Проведен" }) &&
					!rec.Has("Проведен") {
					rec.Set("Проведен", true)
				}
				rows, _ := got.Get(tb.key)
				got.Set(tb.key, append(rows, newD("fields", rec, "as_posted", true)))
			default:
				rows, _ := got.Get(tb.key)
				got.Set(tb.key, append(rows, newD("fields", rec)))
			}
		}
		if len(odd) > 0 {
			notes = append(notes, "«"+tb.title+"»: полей "+strings.Join(cfSorted(odd), ", ")+" нет – пропущены")
		}
		if len(bad) > 0 {
			notes = append(notes, "«"+tb.title+"»: значения полей "+strings.Join(cfSorted(bad), ", ")+
				" не подошли по типу – пусто")
		}
	}
	// строки табличных частей – к документу с номером из поля «Документ»
	for _, t := range ctx.tables {
		ps, _ := parts.Get(t.key)
		if t.part == nil || len(ps) == 0 {
			continue
		}
		doc, pn := t.part[0], t.part[1]
		byNo := map[string]D{}
		docs, _ := got.Get(doc)
		for _, r := range docs {
			no := jget(jget(r, "fields"), "Номер")
			byNo[py.Lower(py.Strip(pyStr(orStrAny(no))))] = r.(D)
		}
		lost := 0
		for _, row := range ps {
			dv, _ := row.Get("Документ")
			row.Delete("Документ")
			r := byNo[py.Lower(py.Strip(pyStr(orStrAny(dv))))]
			if r == nil || row.Len() == 0 {
				lost++
				continue
			}
			ts, ok := r.Get("ts")
			if !ok {
				ts = newD()
				r.Set("ts", ts)
			}
			cur, _ := ts.(D).Get(pn)
			l, _ := cur.([]any)
			ts.(D).Set(pn, append(l, row))
		}
		if lost > 0 {
			notes = append(notes, "«"+t.title+"»: "+itoa(lost)+" строк без своего документа – пропущены")
		}
	}
	if base.Ext {
		notes = append(notes, cfRecorders(ctx, got)...)
	}
	records := newD()
	for k, v := range got.All() {
		if len(v) > 0 {
			records.Set(k, v)
		}
	}
	for ck, items := range cats.All() {
		l := make([]any, 0, items.Len())
		for _, it := range items.Values() {
			l = append(l, newD("fields", it))
		}
		records.Set(ck, l)
	}
	rows := newD()
	for k, v := range records.All() {
		rows.Set(k, len(v.([]any)))
	}
	return newD("records", records, "task", py.Strip(pyStr(orStrAny(jget(orDict(a), "task")))), "notes", notes,
		"rows", rows)
}

func cfIsCatalog(table string) bool {
	ru, _, _ := strings.Cut(table, ".")
	_, ok := cfCatalogKinds[ru]
	return ok
}

func cfSorted(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// cfItem – _item: элемент справочника ck по наименованию (нет – новый, по порядку) → его поля.
func cfItem(cats cfCats, ck, name string) D {
	items, ok := cats.Get(ck)
	if !ok {
		items = py.NewDict[string, D]()
		cats.Set(ck, items)
	}
	key := py.Lower(py.Strip(name))
	it, ok := items.Get(key)
	if !ok {
		it = newD("Наименование", py.Strip(name))
		items.Set(key, it)
	}
	return it
}

// cfUnquote – _unquote: кавычки вокруг значения целиком («В аренде» → В аренде), а не внутри названия («ООО «Север»»
// – как есть).
func cfUnquote(s string) string {
	s = py.Strip(s)
	if n := py.Len(s); n > 1 {
		a, b := py.Slice(s, 0, 1), py.Slice(s, n-1, n)
		in := py.Slice(s, 1, n-1)
		if (a == "«" && b == "»" || a == `"` && b == `"`) && !strings.Contains(in, a) && !strings.Contains(in, b) {
			return py.Strip(in)
		}
	}
	return s
}

// cfValue – _value: значение поля строкой модели → значение данных примера по типу поля | nil – не подошло.
func cfValue(f *cfField, v any, cats cfCats) any {
	s := ""
	if v != nil {
		s = pyStr(v)
	}
	s = py.Strip(s)
	if s == "" {
		return nil
	}
	switch f.kind {
	case "recorder":
		return cfRecorderValue(f, s)
	case "enum":
		low := py.Lower(cfUnquote(s))
		hit, found := "", false
		for _, e := range f.enum {
			if low == py.Lower(e[0]) || low == py.Lower(e[1]) {
				hit, found = e[0], true
				break
			}
		}
		if !found {
			return nil
		}
		// поле одного типа – именем значения (ядро даёт значение с синонимом); составной тип – полным именем
		if f.name == "ВидДвижения" || f.one {
			return hit
		}
		return "Перечисление." + f.of + "." + hit
	case "ref":
		if base.Ext && len(f.recs) > 0 {
			if d := cfDocValue(f, s); d != nil {
				return d // сверх оракула: документ из таблиц входа (ext_compose.go)
			}
		}
		// «Вид.Имя №N» – запись N справочника и в поле составного типа
		name := cfUnquote(s)
		cfItem(cats, f.ref, name)
		items, _ := cats.Get(f.ref)
		idx := slices.Index(items.Keys(), py.Lower(name))
		if idx < 0 {
			py.Throw("ValueError", py.ReprStr(py.Lower(name))+" is not in list")
		}
		return f.ref + " №" + itoa(idx+1)
	case "date":
		if m := reCfDateRu.FullMatch(s); m != nil {
			return m.Group(1) + "." + m.Group(2) + "." + m.Group(3)
		}
		if m := reCfDateISO.FullMatch(s); m != nil {
			return m.Group(3) + "." + m.Group(2) + "." + m.Group(1)
		}
		return nil
	case "number":
		t := strings.ReplaceAll(reCfSpaces.Sub("", s, 0), ",", ".")
		var x float64
		if e := catchAll(func() { x = py.ParseFloat(t) }); e != nil {
			if py.TypeOf(e) == "ValueError" {
				return nil
			}
			panic(e)
		}
		i := py.ToInt(x)
		if !math.IsInf(x, 0) && x == math.Trunc(x) {
			return i
		}
		return x
	case "bool":
		switch py.Lower(s) {
		case "да", "истина", "true", "yes":
			return true
		case "нет", "ложь", "false", "no":
			return false
		}
		return nil
	}
	return s
}
