// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Запрос данных базы отчёта (только Go, base.Ext; список – conform/EXT.md): что коннектор 1Yes прочитает в базе
// клиента, чтобы лента «Сформировать» собрала лист на её записях (data_request v1, target.kind report). Источники и
// поля – те же, что «Заполнить примером» даёт модели (FillContext по ленте на пустой базе: таблицы, из которых отчёт
// берёт строки, – по запросам схемы и коду, – справочники, реквизиты которых он читает по ссылкам), и справочники, на
// которые ссылаются их поля: по коду и метаданным, а не по данным примера. Регистры и документы – за период аналитика
// (поле «Период», у документа – «Дата»), справочники – записи, на которые ссылаются прочитанные (read.by); отбор
// аналитика – по полю источника с тем же именем и типом. Поля отбора – параметры и отборы варианта отчёта со ссылкой
// на справочник, которые есть у источников (list:). Персональные данные (И9, О5 06-report-scenario.md): поле целиком
// персонального типа не читается; поле составного типа, среди вариантов которого есть люди, читается с отметкой
// read.mask (ссылку на человека коннектор отдаёт скрытой); источник без read – только когда персональны все нужные
// отчёту поля (справочник физлиц и пользователей – всегда).
package viz

import (
	"slices"
	"strings"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

const (
	rrLimit     = 1000 // записей источника – предел коннектора; не влезло – «часть данных» (truncated)
	rrListLimit = 50   // значений поля отбора в списке выбора
)

// rrKinds – вид объекта по-русски (начало ключа данных примера) → вид метаданных.
var rrKinds = map[string]string{"РегистрСведений": "InformationRegister", "РегистрНакопления": "AccumulationRegister",
	"Справочник": "Catalog", "Документ": "Document", "ПланВидовХарактеристик": "ChartOfCharacteristicTypes"}

// ReportPeriod – период аналитика: from, to – границы чтения (ISO, конец – до 23:59:59 дня), day – даты ГГГГ-ММ-ДД.
type ReportPeriod struct {
	From, To       string
	FromDay, ToDay string
}

// rrBy – откуда ссылка на справочник: строка запроса, поле, табличная часть документа ("" – шапка).
type rrBy struct{ key, field, ts string }

// rrSource – источник запроса: ключ данных примера («РегистрНакопления.Имя»), вид и имя метаданных, название, поля,
// поля табличных частей, источник ли отчёта (need) или справочник по ссылкам, откуда ссылки; mask – поля, у которых
// среди вариантов типа есть люди («Поле», колонка – «ТЧ.Колонка»), wanted/dropped – сколько полей нужно отчёту и
// сколько из них персональны целиком.
type rrSource struct {
	key, kind, name, title string
	m                      *meta.Meta
	fields                 []string
	ts                     *py.Dict[string, []string]
	need                   bool
	by                     []rrBy
	places                 []string
	mask                   []string
	wanted, dropped        int
}

// personal – источник не читается (О5): справочник физлиц и пользователей; персональны все нужные отчёту поля.
func (s *rrSource) personal() bool {
	return meta.PersonalObject(s.key) || s.wanted > 0 && s.dropped == s.wanted
}

// Персональность поля отчёта (О5): нет; составной тип, среди вариантов которого есть люди (читается, ссылка на
// человека – скрытой); целиком персональное (не читается).
const (
	rrPersonNone = iota
	rrPersonMixed
	rrPersonAll
)

// rrPersonOf – персональность значения по типам (определяемые раскрыты): все варианты – люди → rrPersonAll, часть →
// rrPersonMixed.
func rrPersonOf(types []string) int {
	n := 0
	for _, t := range types {
		if meta.PersonalType(t) {
			n++
		}
	}
	switch {
	case n == 0:
		return rrPersonNone
	case n == len(types):
		return rrPersonAll
	}
	return rrPersonMixed
}

// read – источник читается сам (за период и по отбору): регистр, документ, справочник – источник отчёта; справочник по
// ссылкам – нет (by).
func (s *rrSource) read() bool {
	return s.need || s.kind != "Catalog" && s.kind != "ChartOfCharacteristicTypes"
}

// rrField – поле отбора отчёта: имя, название, справочник («Справочник.Имя»), типы.
type rrField struct {
	name, title, cat string
	types            []string
}

// ReportRequest – запрос данных базы отчёта name по ленте diagram на пустой базе (need есть всегда): источники и поля
// FillContext, справочники по ссылкам, поля отбора; period – выбор аналитика (ReportPeriodOf), filter – base_data.filter
// (nil – без отбора): только поля отбора отчёта, значение – ссылка {ref, type?} или {in: [ссылки]}; foRead – опции,
// которые прочитал код отчёта при «Сформировать» (О7); o – all_options и base_data.keys (О6, О7). Второе значение –
// параметры отчёта для панели (О10, rrParams). Тексты ошибок – без значений period и filter.
func ReportRequest(repo *source.Repo, name string, diagram any, sdate string, period ReportPeriod,
	filter any, foRead []string, o meta.ReqOpts) (out D, params []any, err error) {
	err = catchAll(func() { out, params = reportRequest(repo, name, diagram, sdate, period, filter, foRead, o) })
	return out, params, err
}

func reportRequest(repo *source.Repo, name string, diagram any, sdate string, period ReportPeriod, filter any,
	foRead []string, o meta.ReqOpts) (D, []any) {
	if truthy(jget(diagram, "own")) {
		throwErr(py.Raise("ValueError", "результат этого отчёта выводит его код, ядро его не формирует – лист на "+
			"данных базы не собрать"))
	}
	ctx := fillContext(repo, name, diagram, sdate)
	srcs := rrSources(repo, ctx, diagram, dcs.MetaReader(repo))
	fields := rrFilterFields(repo, name, srcs)
	flt := rrFilterOf(filter, fields)
	rows := []any{}
	seen := map[string]bool{}
	add := func(r D) {
		if k := pyStr(jget(r, "key")); !seen[k] {
			seen[k] = true
			rows = append(rows, r)
		}
	}
	for _, s := range srcs {
		add(rrRow(repo, s, period, flt, fields))
	}
	for _, r := range rrListRows(fields) {
		add(r)
	}
	params, cats := rrParams(repo, name)
	for _, cat := range cats {
		if !seen["list:"+cat] { // список значений параметра – без окна, как у отбора; полей отбора у него нет
			r := meta.RequestRow("list:"+cat, newD("kind", "list", "obj", cat, "limit", int64(rrListLimit)),
				meta.Section("list:"+cat, nil), rrCatTitle(repo, cat), "rows", frPlaces([]string{"Параметры"}), nil,
				"не задана")
			r.Set("filter_fields", []any{})
			add(r)
		}
	}
	syn, err := synOf(repo)
	throwErr(err)
	label := func(n string) string { return syn("FunctionalOption", n) }
	for _, n := range rrOptions(repo, diagram, foRead) {
		v, now := meta.OptionNow(repo, n)
		add(meta.OptionRow(n, label(n), frPlaces([]string{"Код отчёта"}), v, now, o.Keys["fo:"+n]))
	}
	if o.AllOptions {
		for _, r := range meta.AllOptionRows(repo, func(k string) bool { return seen[k] }, label,
			func(k string) bool { return o.Keys[k] }) {
			add(r)
		}
	}
	target := newD("kind", "report", "object", "Отчет."+name, "period", newD("from", period.FromDay, "to", period.ToDay))
	if len(flt) > 0 {
		target.Set("filter", FromJSON(flt))
	}
	canonRows := make([]canon.Obj, 0, len(rows))
	for _, r := range rows {
		c, _ := ToObj(r).(canon.Obj)
		canonRows = append(canonRows, c)
	}
	return meta.Request(repo, repo.Name, target, rows, canonRows), params
}

// rrSources – источники по входу модели «Заполнить примером»: таблицы (табличная часть – к своему документу) по
// порядку, затем справочники, на которые ссылаются поля, которых среди таблиц нет (наименование).
func rrSources(repo *source.Repo, ctx *FillCtx, diagram any, metaOf *dcs.MetaOf) []*rrSource {
	need := map[string]bool{}
	for _, n := range jlist(orList(jget(diagram, "need"))) {
		need[pyStr(jget(n, "id"))] = true
	}
	var out []*rrSource
	byKey := map[string]*rrSource{}
	src := func(key, title string) *rrSource {
		if s := byKey[key]; s != nil {
			return s
		}
		ru, n, _ := strings.Cut(key, ".")
		s := &rrSource{key: key, kind: rrKinds[ru], name: n, title: title, ts: py.NewDict[string, []string]()}
		if s.kind != "" {
			s.m = metaOf.Of(s.kind, n)
		}
		if s.m != nil && s.m.Synonym != "" && s.title == "" {
			s.title = s.m.Synonym
		}
		if s.title == "" {
			s.title = source.Humanize(n)
		}
		byKey[key] = s
		out = append(out, s)
		return s
	}
	type ref struct {
		cat string
		by  *rrBy  // nil – по этой ссылке не читаем: справочник людей – только строкой «Не загружаем»
		of  string // название источника ссылки – место строки справочника
	}
	var refs []ref
	// поле f источника s (ts – табличная часть) с персональностью level: целиком персональное не читается, составное с
	// людьми – с отметкой mask; ссылка – в by справочника (на справочник людей – без by)
	take := func(s *rrSource, ts string, f *cfField, level int) bool {
		s.wanted++
		if f.kind == "ref" && f.ref != "" && (level != rrPersonAll || meta.PersonalObject(f.ref)) {
			var by *rrBy
			if level != rrPersonAll && !meta.PersonalObject(f.ref) {
				by = &rrBy{"records:" + s.key, f.name, ts}
			}
			refs = append(refs, ref{f.ref, by, s.title})
		}
		switch level {
		case rrPersonAll:
			s.dropped++
			return false
		case rrPersonMixed:
			name := f.name
			if ts != "" {
				name = ts + "." + f.name
			}
			s.mask = append(s.mask, name)
		}
		return true
	}
	for _, t := range ctx.tables {
		if t.part != nil {
			d := src(t.part[0], "")
			var cols []string
			for _, f := range t.fields {
				if f.name == "Документ" { // номер документа строки – только для модели
					continue
				}
				level := rrPersonalCol(repo, d.m, t.part[1], f)
				if t.part[1] == meta.PersonalTS {
					level = rrPersonAll
				}
				if take(d, t.part[1], f, level) {
					cols = append(cols, f.name)
				}
			}
			if len(cols) > 0 {
				d.ts.Set(t.part[1], cols)
			}
			continue
		}
		s := src(t.key, t.title)
		s.need = s.need || need[t.id]
		for _, f := range t.fields {
			// наименования у справочника без него (длина 0) в базе нет – его не спрашиваем
			if f.name == "Наименование" && (s.kind == "Catalog" || s.kind == "ChartOfCharacteristicTypes") && s.m != nil &&
				!s.m.Description {
				continue
			}
			if take(s, "", f, rrPersonalField(repo, s.m, f)) {
				s.fields = append(s.fields, f.name)
			}
		}
		// проведён ли документ: запись примера ложится проведённой (as_posted) только у проведённого
		if s.kind == "Document" && s.m != nil && s.m.Posting && !slices.Contains(s.fields, "Проведен") {
			s.fields = append(s.fields, "Проведен")
		}
	}
	for _, r := range refs {
		c := byKey[r.cat]
		if c == nil {
			c = src(r.cat, "")
			if c.m == nil || c.m.Description {
				c.fields = []string{"Наименование"}
			}
		}
		if c.need {
			continue // источник отчёта: читается за период и по отбору, а не по ссылкам
		}
		if !slices.Contains(c.places, r.of) {
			c.places = append(c.places, r.of)
		}
		if r.by != nil && !slices.Contains(c.by, *r.by) {
			c.by = append(c.by, *r.by)
		}
	}
	return out
}

// rrPersonalField – персональность поля таблицы входа (О5): по типам реквизита (определяемые раскрыты), у «Владельца»
// – по владельцам справочника; поля нет в метаданных (стандартное) – ссылка на справочник людей целиком персональна.
func rrPersonalField(repo *source.Repo, m *meta.Meta, f *cfField) int {
	if m != nil && m.Attrs != nil {
		if a, _ := m.Attrs.Get(f.name); a != nil {
			return rrPersonOf(frFixed(repo, a.Types))
		}
	}
	if m != nil && (f.name == "Владелец" || f.name == "Owner") && len(m.Owners) > 0 {
		var types []string
		for _, o := range m.Owners {
			if k, n, ok := strings.Cut(o, "."); ok {
				types = append(types, "cfg:"+k+"Ref."+n)
			}
		}
		return rrPersonOf(types)
	}
	if f.kind == "ref" && meta.PersonalObject(f.ref) {
		return rrPersonAll
	}
	return rrPersonNone
}

// rrPersonalCol – персональность колонки табличной части (О5); колонки нет в метаданных – как у поля без метаданных.
func rrPersonalCol(repo *source.Repo, m *meta.Meta, ts string, f *cfField) int {
	if m != nil && m.TS != nil {
		if t, _ := m.TS.Get(ts); t != nil && t.Cols != nil {
			if a, _ := t.Cols.Get(f.name); a != nil {
				return rrPersonOf(frFixed(repo, a.Types))
			}
		}
	}
	if f.kind == "ref" && meta.PersonalObject(f.ref) {
		return rrPersonAll
	}
	return rrPersonNone
}

// rrPeriodField – поле периода источника: «Период» у регистра накопления и периодического регистра сведений, «Дата» у
// документа; справочник и непериодический регистр – "".
func rrPeriodField(s *rrSource) string {
	switch s.kind {
	case "AccumulationRegister":
		return "Период"
	case "InformationRegister":
		if s.m != nil && s.m.Periodicity != "" && s.m.Periodicity != "Nonperiodical" {
			return "Период"
		}
	case "Document":
		return "Дата"
	}
	return ""
}

// rrRow – строка запроса источника: регистр – записи таблицы регистра (reg без виртуальной таблицы), документ и
// справочник – records; период и отбор аналитика – у источников отчёта, справочник по ссылкам – by.
func rrRow(repo *source.Repo, s *rrSource, period ReportPeriod, filter canon.Obj, fields []rrField) D {
	key := "records:" + s.key
	sec := meta.Section(key, nil)
	var read any
	if s.personal() {
		sec = meta.SectionPersonal
	} else {
		kind := "records"
		if strings.HasSuffix(s.kind, "Register") {
			kind = "reg"
		}
		fs := []any{}
		for _, f := range s.fields {
			fs = append(fs, f)
		}
		rd := newD("kind", kind, "obj", s.key, "fields", fs)
		if s.ts.Len() > 0 {
			ts := newD()
			for n, cols := range s.ts.All() {
				cs := []any{}
				for _, c := range cols {
					cs = append(cs, c)
				}
				ts.Set(n, cs)
			}
			rd.Set("ts", ts)
		}
		if len(s.mask) > 0 {
			ms := []any{}
			for _, m := range s.mask {
				ms = append(ms, m)
			}
			rd.Set("mask", ms)
		}
		if pf := rrPeriodField(s); pf != "" {
			rd.Set("period", newD("from", period.From, "to", period.To, "field", pf))
		}
		if s.read() {
			if f := rrFilter(repo, s, filter, fields); f.Len() > 0 {
				rd.Set("filter", f)
			}
		} else {
			by := []any{}
			for _, b := range s.by {
				x := newD("key", b.key, "field", b.field)
				if b.ts != "" {
					x.Set("ts", b.ts)
				}
				by = append(by, x)
			}
			rd.Set("by", by)
		}
		rd.Set("limit", int64(rrLimit))
		read = rd
	}
	places := s.places
	if s.need || len(places) == 0 {
		places = []string{"Откуда строки"}
	}
	return meta.RequestRow(key, read, sec, s.title, "records", frPlaces(places), nil, "не задана")
}

// rrFilter – отбор аналитика по полям источника: поле с тем же именем, что поле отбора отчёта, и с его справочником в
// типах (определяемые раскрыты); персональных полей нет.
func rrFilter(repo *source.Repo, s *rrSource, filter canon.Obj, fields []rrField) D {
	out := newD()
	for _, kv := range filter {
		for _, f := range fields {
			if py.Lower(f.name) != py.Lower(kv.K) {
				continue
			}
			if n := rrFieldOf(repo, s, f); n != "" {
				out.Set(n, FromJSON(kv.V))
			}
		}
	}
	return out
}

// rrFieldOf – поле источника s для поля отбора f: реквизит, измерение или ресурс с тем же именем (без учёта регистра)
// и ссылкой на справочник f среди типов; нет – "".
func rrFieldOf(repo *source.Repo, s *rrSource, f rrField) string {
	if s.m == nil || s.m.Attrs == nil {
		return ""
	}
	for n, a := range s.m.Attrs.All() {
		if a == nil || py.Lower(n) != py.Lower(f.name) {
			continue
		}
		types := frFixed(repo, a.Types)
		if meta.PersonalTypes(types) {
			return ""
		}
		for _, t := range types {
			if slices.Contains(f.types, rrRefType(t)) {
				return n
			}
		}
	}
	return ""
}

// rrRefType – тип-ссылка без пространства имён («cfg:CatalogRef.Имя» → «CatalogRef.Имя»).
func rrRefType(t string) string {
	if i := strings.IndexByte(t, ':'); i >= 0 {
		return t[i+1:]
	}
	return t
}

// rrFilterFields – поля отбора отчёта name: параметры данных и элементы отбора варианта по умолчанию, которые
// пользователь видит (не «недоступно»), со ссылкой на один справочник, – если такое поле (не персональное) есть хотя бы
// у одного источника srcs, который читается сам (иначе отбор при чтении не применить).
func rrFilterFields(repo *source.Repo, name string, srcs []*rrSource) []rrField {
	xml, _, err := repo.ObjectXML("Report", name)
	throwErr(err)
	schema, err := dcs.Load(repo, "Report", name, xml)
	throwErr(err)
	if schema == nil {
		return nil
	}
	v := schema.Variant(nil)
	if v == nil || v.Settings == nil {
		return nil
	}
	st := dcs.ParseSettings(v.Settings, schema)
	var cand []rrField
	add := func(n, title string, types []string) {
		var cats []string
		for _, t := range types {
			rt := rrRefType(t)
			head, cn, ok := strings.Cut(rt, ".")
			if !ok || head != "CatalogRef" && head != "ChartOfCharacteristicTypesRef" {
				return // не только ссылки на справочник – списком не выбрать
			}
			ru := "Справочник."
			if head != "CatalogRef" {
				ru = "ПланВидовХарактеристик."
			}
			if !slices.Contains(cats, ru+cn) {
				cats = append(cats, ru+cn)
			}
		}
		if len(cats) != 1 || strings.Contains(n, ".") {
			return
		}
		for _, c := range cand {
			if py.Lower(c.name) == py.Lower(n) {
				return
			}
		}
		rts := make([]string, len(types))
		for i, t := range types {
			rts[i] = rrRefType(t)
		}
		cand = append(cand, rrField{n, orStr(title, source.Humanize(n)), cats[0], rts})
	}
	for _, p := range st.Params {
		if p.View == "inaccessible" {
			continue
		}
		add(p.Name, p.Title, p.Types)
	}
	var walk func(items []*base.Setting)
	walk = func(items []*base.Setting) {
		for _, it := range items {
			if len(it.Items) > 0 {
				walk(it.Items)
			}
			if it.Kind != "fitem" || it.View == "inaccessible" || it.Left == "" {
				continue
			}
			add(it.Left, orStr(it.Pres, it.Title), it.Types)
		}
	}
	if st.Filter != nil {
		walk(st.Filter.Items)
	}
	var out []rrField
	for _, f := range cand {
		for _, s := range srcs {
			if s.read() && rrFieldOf(repo, s, f) != "" {
				out = append(out, f)
				break
			}
		}
	}
	return out
}

// rrListRows – строки списков выбора значений полей отбора (без окна): справочник – одна строка, его поля отбора –
// filter_fields (персонального поля отбора нет: rrFieldOf).
func rrListRows(fields []rrField) []D {
	var order []string
	by := map[string][]rrField{}
	for _, f := range fields {
		if _, ok := by[f.cat]; !ok {
			order = append(order, f.cat)
		}
		by[f.cat] = append(by[f.cat], f)
	}
	var out []D
	for _, cat := range order {
		key := "list:" + cat
		var titles []string
		ff := []any{}
		for _, f := range by[cat] {
			titles = append(titles, f.title)
			ff = append(ff, newD("name", f.name, "title", f.title))
		}
		row := meta.RequestRow(key, newD("kind", "list", "obj", cat, "limit", int64(rrListLimit)), meta.Section(key, nil),
			strings.Join(titles, ", "), "rows", frPlaces([]string{"Отбор"}), nil, "не задана")
		row.Set("filter_fields", ff)
		out = append(out, row)
	}
	return out
}

// rrFilterOf – отбор аналитика base_data.filter: только поля отбора отчёта fields; значение – ссылка {ref, type?} или
// {in: [ссылки]} (до rrLimit) → те же ссылки без лишних ключей, поле – по имени поля отбора. Тексты ошибок – без
// значений.
func rrFilterOf(filter any, fields []rrField) canon.Obj {
	if filter == nil {
		return nil
	}
	obj, ok := filter.(canon.Obj)
	if !ok {
		throwErr(py.Raise("ValueError", "base_data.filter – объект JSON {поле отбора: ссылка}"))
	}
	var out canon.Obj
	for _, kv := range obj {
		var f *rrField
		for i := range fields {
			if py.Lower(fields[i].name) == py.Lower(kv.K) {
				f = &fields[i]
			}
		}
		if f == nil {
			throwErr(py.Raise("ValueError", "base_data.filter – поле не из полей отбора отчёта (строки list: запроса)"))
		}
		out = append(out, canon.KV{K: f.name, V: rrRefValue(kv.V, true)})
	}
	return out
}

// rrRefValue – значение отбора: ссылка {ref, type?} → {ref, type?}; {in: [ссылки]} (in – только сверху, до rrLimit).
func rrRefValue(v any, top bool) canon.Obj {
	o, ok := v.(canon.Obj)
	if !ok {
		throwErr(py.Raise("ValueError", "base_data.filter – значение: ссылка {ref, type} или {in: [ссылки]}"))
	}
	if in, ok := o.Get("in"); ok && top {
		l, ok := in.([]any)
		if !ok || len(l) == 0 || len(l) > rrLimit {
			throwErr(py.Raise("ValueError", "base_data.filter – in: список ссылок, от 1 до 1000"))
		}
		refs := []any{}
		for _, x := range l {
			refs = append(refs, rrRefValue(x, false))
		}
		return canon.O("in", refs)
	}
	ref, _ := o.Get("ref")
	rs, ok := ref.(string)
	if !ok || py.Strip(rs) == "" {
		throwErr(py.Raise("ValueError", "base_data.filter – значение: ссылка {ref, type} или {in: [ссылки]}"))
	}
	out := canon.O("ref", rs)
	if t, ok := o.Get("type"); ok {
		ts, ok := t.(string)
		if !ok {
			throwErr(py.Raise("ValueError", "base_data.filter – type ссылки – строка"))
		}
		out = append(out, canon.KV{K: "type", V: ts})
	}
	return out
}

// ReportPeriodOf – base_data.period {from, to}: даты ГГГГ-ММ-ДД или ГГГГ-ММ-ДДTчч:мм:сс, from не позже to → границы
// чтения (дата без времени: from – с 00:00:00, to – по 23:59:59); nil – периода нет (ok=false). Тексты ошибок – без
// значений.
func ReportPeriodOf(v any) (p ReportPeriod, ok bool, err error) {
	if v == nil {
		return p, false, nil
	}
	bad := py.Raise("ValueError", "base_data.period – {from, to}: даты ГГГГ-ММ-ДД, from не позже to")
	o, isObj := v.(canon.Obj)
	if !isObj {
		return p, false, bad
	}
	at := func(k string, end bool) (string, bool) {
		x, _ := o.Get(k)
		s, _ := x.(string)
		switch len(s) {
		case 10:
			if _, e := time.Parse("2006-01-02", s); e != nil {
				return "", false
			}
			if end {
				return s + "T23:59:59", true
			}
			return s + "T00:00:00", true
		case 19:
			if _, e := time.Parse("2006-01-02T15:04:05", s); e != nil {
				return "", false
			}
			return s, true
		}
		return "", false
	}
	from, ok1 := at("from", false)
	to, ok2 := at("to", true)
	if !ok1 || !ok2 || from > to {
		return p, false, bad
	}
	return ReportPeriod{From: from, To: to, FromDay: from[:10], ToDay: to[:10]}, true, nil
}

// ReportLabel – подпись листа на данных базы за период: «по данным вашей базы за ДД.ММ.ГГГГ – ДД.ММ.ГГГГ».
func ReportLabel(p ReportPeriod) string {
	ru := func(d string) string { return d[8:10] + "." + d[5:7] + "." + d[:4] }
	return "по данным вашей базы за " + ru(p.FromDay) + " – " + ru(p.ToDay)
}
