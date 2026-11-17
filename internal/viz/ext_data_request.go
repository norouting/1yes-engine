// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Запрос данных базы 1Yes.Flow (только Go, base.Ext; список – conform/EXT.md): что коннектор 1Yes прочитает в базе
// клиента по документу, который пользователь выбрал в своей базе (data_request v1, target.kind flow). Без документа –
// список документов для выбора (docs:); с ним – значения документа, от которых зависит логика слоя (строки профиля:
// реквизиты, табличные части, колонки, реквизиты объектов базы – путём от документа), и регистры, записей которых в
// «пустой базе» сценария нет (записи по отбору от реквизитов документа). Значений базы в запросе нет – только что
// прочитать; персональные данные – строкой без read.
package viz

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
)

const (
	frDocsLimit = 50 // документов в списке выбора
	frRowsLimit = 1  // строк табличной части: сценарий заполняет одну, как пример (И2)
	frRegLimit  = 1  // записей регистра: есть ли данные в базе
)

// frRegKinds – регистры, записи которых коннектор читает (вид по-русски → вид метаданных); бухгалтерии и расчёта – нет.
var frRegKinds = map[string]string{"РегистрНакопления": "AccumulationRegister", "РегистрСведений": "InformationRegister"}

// FlowRequestRun – сценарий, по слою которого строится запрос данных: «Провести» у проводимого документа, иначе
// «Записать». По метаданным, а не по сценарию страницы: запрос админки и страницы один.
func FlowRequestRun(repo *source.Repo, ref string) (run string, err error) {
	err = catchAll(func() {
		t, name, e := properRef(repo, ref)
		throwErr(e)
		run = "write"
		if t == "Document" {
			l, e := load(repo, t, name)
			throwErr(e)
			if l.meta.Posting {
				run = "post"
			}
		}
	})
	return run, err
}

// AssumedTables – регистры, записей которых в «пустой базе» сценария нет, а незаписанный регистр движений от них
// зависел (допущение «таблица базы без записей», movements[].assumed): [(«РегистрНакопления.Имя», регистр движений)]
// по порядку.
func AssumedTables(scenario D) [][2]string {
	var out [][2]string
	if scenario == nil {
		return out
	}
	for _, m := range jlist(orList(jget(scenario, "movements"))) {
		if w, ok := jget(orDict(m), "written").(bool); !ok || w {
			continue
		}
		for _, k := range jlist(orList(jget(orDict(m), "assumed"))) {
			if tab := frRegTable(k); tab != "" {
				out = append(out, [2]string{tab, strOr(jget(orDict(m), "register"))})
			}
		}
	}
	return out
}

// frRegTable – ключ допущения «таблица:РегистрНакопления.Имя» → «РегистрНакопления.Имя»; не регистр – "".
func frRegTable(k any) string {
	s, ok := k.(string)
	if !ok || !strings.HasPrefix(s, "таблица:") {
		return ""
	}
	kind, name, _ := strings.Cut(strings.TrimPrefix(s, "таблица:"), ".")
	if name == "" || strings.Contains(name, ".") {
		return ""
	}
	if _, ok := frRegKinds[kind]; ok {
		return kind + "." + name
	}
	if ru := RuOf(kind); frRegKinds[ru] == kind {
		return ru + "." + name
	}
	return ""
}

// FlowRequest – запрос данных базы Flow для объекта ref: doc – выбранный документ ({ref, title}; nil – не выбран:
// строка docs:), layer – слой логики сценария FlowRequestRun, tables – AssumedTables его сценария; o – all_options и
// base_data.keys тела (О6, О7).
func FlowRequest(repo *source.Repo, ref string, doc, layer D, tables [][2]string, o meta.ReqOpts) (out D, err error) {
	err = catchAll(func() { out = flowRequest(repo, ref, doc, layer, tables, o) })
	return out, err
}

func flowRequest(repo *source.Repo, ref string, doc, layer D, tables [][2]string, o meta.ReqOpts) D {
	t, name, err := properRef(repo, ref)
	throwErr(err)
	obj := RuOf(t) + "." + name
	l, err := load(repo, t, name)
	throwErr(err)
	dm := docMeta{l.meta}
	syn, err := synOf(repo)
	throwErr(err)
	personal := meta.PersonalObject(obj) || meta.PersonalMeta(dm.m)
	rows := []any{}
	seen := map[string]bool{}
	add := func(r D) {
		if k := pyStr(jget(r, "key")); !seen[k] {
			seen[k] = true
			rows = append(rows, r)
		}
	}
	target := newD("kind", "flow", "object", obj)
	if doc == nil || !truthy(jget(doc, "ref")) {
		// документ не выбран: список документов базы клиента (последние по дате) – выбрать, на каком считать
		key := "docs:" + obj
		var read any = newD("kind", "docs", "obj", obj, "limit", int64(frDocsLimit))
		sec := meta.Section(key, nil)
		if personal {
			sec, read = meta.SectionPersonal, nil
		}
		add(meta.RequestRow(key, read, sec, orStr(dm.m.Synonym, syn(t, name)), "rows", []any{}, nil, "не задана"))
	} else {
		target.Set("document", newD("ref", pyStr(jget(doc, "ref")), "title", strOr(jget(doc, "title"))))
		where := frWhere(layer, syn)
		var prof []any
		if layer != nil {
			prof = jlist(orList(jget(layer, "profile")))
		}
		for _, r := range prof {
			if x := frDocRow(repo, obj, dm, r, where, personal); x != nil {
				add(x)
			}
		}
		for _, x := range frRegRows(repo, dm, prof, tables, syn) {
			add(x)
		}
		// опции, от которых зависит проведение (строки профиля «опция»), – всегда, и прочитанные раньше (О7)
		for _, r := range prof {
			if !isStr(jget(r, "kind"), "option") {
				continue
			}
			nm := strOr(jget(r, "name"))
			add(meta.OptionRow(nm, orStr(strOr(jget(r, "title")), syn("FunctionalOption", nm)),
				frPlaces(where[strOr(jget(r, "id"))]), frBool(jget(r, "value")), "assumed", o.Keys["fo:"+nm]))
		}
	}
	if o.AllOptions {
		for _, r := range meta.AllOptionRows(repo, func(k string) bool { return seen[k] },
			func(n string) string { return syn("FunctionalOption", n) }, func(k string) bool { return o.Keys[k] }) {
			add(r)
		}
	}
	canonRows := make([]canon.Obj, 0, len(rows))
	for _, r := range rows {
		o, _ := ToObj(r).(canon.Obj)
		canonRows = append(canonRows, o)
	}
	return meta.Request(repo, repo.Name, target, rows, canonRows)
}

// frWhere – где значение документа влияет: строка профиля (id) → регистры движений, условия и поля которых её читают
// (records[].reads слоя).
func frWhere(layer D, syn synFunc) map[string][]string {
	out := map[string][]string{}
	if layer == nil {
		return out
	}
	for _, rec := range jlist(orList(jget(orDict(jget(layer, "diagram")), "records"))) {
		title := frTitle(strOr(jget(orDict(rec), "register")), syn)
		for _, x := range jlist(orList(jget(orDict(rec), "reads"))) {
			p := jlist(x)
			if len(p) == 0 {
				continue
			}
			id := pyStr(p[0])
			if title != "" && !slices.Contains(out[id], title) {
				out[id] = append(out[id], title)
			}
		}
	}
	return out
}

// frTitle – синоним объекта «Вид.Имя» (вид по-русски или по-английски).
func frTitle(full string, syn synFunc) string {
	kind, name, ok := strings.Cut(full, ".")
	if !ok || name == "" {
		return full
	}
	if en, ok := source.RuTypes.Get(kind); ok {
		kind = en
	}
	return syn(kind, name)
}

// frPlaces – where строки запроса: места и сколько их.
func frPlaces(places []string) []any {
	out := []any{}
	for _, p := range places {
		out = append(out, newD("place", p, "affects", int64(len(places))))
	}
	return out
}

// frDocRow – строка запроса по строке профиля r: реквизит шапки, колонка и табличная часть документа, реквизит
// объекта базы, на который ссылается документ (путь – через поле документа этого типа); остальное (предположения,
// опции, реквизиты формы, табличная часть объекта базы – путём от документа не адресовать) – nil.
func frDocRow(repo *source.Repo, obj string, dm docMeta, r any, where map[string][]string, personal bool) D {
	if dm.m == nil {
		return nil
	}
	kind, nm, ptype := strOr(jget(r, "kind")), strOr(jget(r, "name")), strOr(jget(r, "type"))
	var path, types []string
	limit := 0
	key := "doc:" + nm
	switch kind {
	case "attribute":
		var ok bool
		if types, ok = frAttrTypes(repo, dm.m, nm); !ok {
			return nil
		}
		path = []string{nm}
		personal = personal || meta.PersonalTypes(types) || frPersonalOwner(dm.m, nm)
	case "column":
		ts, col, _ := strings.Cut(nm, ".")
		if !dm.hasTS(ts) || col == "" {
			return nil
		}
		if a := dm.col(ts, col); a != nil {
			types = frFixed(repo, a.Types)
		} else if col != "НомерСтроки" {
			return nil
		}
		path, limit = []string{ts, col}, frRowsLimit
		personal = personal || ts == meta.PersonalTS || meta.PersonalTypes(types)
	case "tabular":
		if !dm.hasTS(nm) {
			return nil
		}
		// есть ли строка: номер первой строки
		path, limit, ptype = []string{nm, "НомерСтроки"}, frRowsLimit, "rows"
		personal = personal || nm == meta.PersonalTS
	case "base":
		bits := strings.Split(nm, ".")
		en := ""
		if len(bits) == 3 {
			en = ruObj[bits[0]]
		}
		if en == "" {
			return nil
		}
		var bm *meta.Meta
		if catchAll(func() {
			l, err := load(repo, en, bits[1])
			throwErr(err)
			bm = l.meta
		}) != nil || bm == nil || bm.TS != nil && bm.TS.Has(bits[2]) {
			return nil // метаданные не прочитаны; табличная часть объекта базы – путём от документа не войти
		}
		var ok bool
		if types, ok = frAttrTypes(repo, bm, bits[2]); !ok {
			return nil
		}
		field := fieldOf(en+"."+bits[1], dm, nil, nil)
		if field == "" {
			return nil // поля документа этого типа нет: от документа не дойти
		}
		fp := strings.Split(field, ".")
		path = append(fp, bits[2])
		if len(fp) == 2 {
			limit = frRowsLimit
		}
		key = "doc:" + strings.Join(path, ".")
		personal = personal || meta.PersonalObject(bits[0]+"."+bits[1]) || meta.PersonalMeta(bm) ||
			meta.PersonalTypes(types) || frPersonalOwner(bm, bits[2]) || fp[0] == meta.PersonalTS
	default:
		return nil
	}
	sec := meta.Section(key, types)
	var read any
	if personal || sec == meta.SectionPersonal {
		sec = meta.SectionPersonal
	} else {
		p := []any{}
		for _, x := range path {
			p = append(p, x)
		}
		rd := newD("kind", "path", "root", newD("doc", obj), "path", p)
		if limit > 0 {
			rd.Set("limit", int64(limit))
		}
		read = rd
	}
	now := "assumed" // сценарий счёл так («пустая база», заполнено, чтобы провести)
	if isStr(jget(r, "section"), "input") {
		now = "example" // ввод пользователя в сценарии
	}
	id := strOr(jget(r, "id"))
	row := meta.RequestRow(key, read, sec, strOr(jget(r, "title")), frType(ptype, types), frPlaces(where[id]),
		jget(r, "value"), now)
	row.Set("flow", newD("id", id, "kind", kind, "name", nm))
	return row
}

// frBool – значение строки профиля «опция» да/нет → true/false; иначе (не задано, «да / нет») – nil.
func frBool(v any) any {
	switch {
	case isStr(v, "да"):
		return true
	case isStr(v, "нет"):
		return false
	}
	if b, ok := v.(bool); ok {
		return b
	}
	return nil
}

// frStd – стандартные реквизиты: типы по платформе (Владелец, Родитель – по метаданным).
var frStd = map[string]string{"Номер": "xs:string", "Код": "xs:string", "Наименование": "xs:string",
	"Дата": "xs:dateTime", "Проведен": "xs:boolean", "ПометкаУдаления": "xs:boolean", "ЭтоГруппа": "xs:boolean"}

// frAttrTypes – типы реквизита nm объекта m (определяемые типы раскрыты); стандартный – по платформе; нет – ok=false.
func frAttrTypes(repo *source.Repo, m *meta.Meta, nm string) ([]string, bool) {
	if m.Attrs != nil {
		if a, _ := m.Attrs.Get(nm); a != nil {
			return frFixed(repo, a.Types), true
		}
	}
	if t, ok := frStd[nm]; ok {
		return []string{t}, true
	}
	switch nm {
	case "Владелец":
		var out []string
		for _, o := range m.Owners {
			if k, n, ok := strings.Cut(o, "."); ok {
				out = append(out, "cfg:"+k+"Ref."+n)
			}
		}
		return out, len(m.Owners) > 0
	case "Родитель":
		return []string{"cfg:" + m.Kind + "Ref." + m.Name}, m.Hierarchical
	}
	return nil, false
}

// frFixed – типы с раскрытыми определяемыми типами; не раскрыть – как есть.
func frFixed(repo *source.Repo, types []string) []string {
	a := &meta.Attr{Types: slices.Clone(types)}
	if err := meta.DefinedTypeFixer(repo.DefinedType)(a); err != nil {
		return types
	}
	return a.Types
}

// frPersonalOwner – «Владелец» объекта, подчинённого справочнику физлиц или пользователей.
func frPersonalOwner(m *meta.Meta, nm string) bool {
	return (nm == "Владелец" || nm == "Owner") && slices.ContainsFunc(m.Owners, meta.PersonalObject)
}

// frType – вид значения запроса по переключателю профиля и типам метаданных.
func frType(ptype string, types []string) string {
	switch ptype {
	case "bool", "enum", "date", "rows":
		return ptype
	case "number":
		return "num"
	}
	if len(types) > 0 {
		return meta.TypeKind(types)
	}
	return "str"
}

// frRegRows – строки запроса регистров, записей которых в «пустой базе» сценария нет (tables) и от которых зависело
// значение строки профиля (by.assumed), – записи (остатки, срез последних) по отбору от реквизитов документа того же
// типа, что измерение; измерения без такого поля – без отбора.
func frRegRows(repo *source.Repo, dm docMeta, prof []any, tables [][2]string, syn synFunc) []D {
	var order []string
	places := map[string][]string{}
	note := func(tab, place string) {
		if _, ok := places[tab]; !ok {
			order = append(order, tab)
			places[tab] = nil
		}
		if place != "" && !slices.Contains(places[tab], place) {
			places[tab] = append(places[tab], place)
		}
	}
	for _, p := range tables {
		note(p[0], frTitle(p[1], syn))
	}
	for _, r := range prof {
		for _, k := range jlist(orList(jget(orDict(jget(r, "by")), "assumed"))) {
			if tab := frRegTable(k); tab != "" {
				note(tab, strOr(jget(r, "title")))
			}
		}
	}
	var out []D
	for _, tab := range order {
		ru, name, _ := strings.Cut(tab, ".")
		en := frRegKinds[ru]
		var m *meta.Meta
		if catchAll(func() {
			l, err := load(repo, en, name)
			throwErr(err)
			m = l.meta
		}) != nil || m == nil {
			continue
		}
		key := "records:" + tab
		fields, filter := []any{}, newD()
		if m.Attrs != nil {
			for n, a := range m.Attrs.All() {
				if a == nil || a.Role != "Dimension" && a.Role != "Resource" {
					continue
				}
				types := frFixed(repo, a.Types)
				if meta.PersonalTypes(types) {
					continue
				}
				fields = append(fields, n)
				if a.Role == "Dimension" {
					if f := frDocField(dm, types); f != "" {
						p := []any{}
						for _, x := range strings.Split(f, ".") {
							p = append(p, x)
						}
						filter.Set(n, newD("path", p))
					}
				}
			}
		}
		var read any
		sec := meta.Section(key, nil)
		if meta.PersonalMeta(m) {
			sec = meta.SectionPersonal
		} else {
			rd := newD("kind", "reg", "obj", tab)
			if v := frVirtual(en, m); v != "" {
				rd.Set("virtual", v)
			}
			rd.Set("filter", filter)
			rd.Set("fields", fields)
			rd.Set("limit", int64(frRegLimit))
			read = rd
		}
		row := meta.RequestRow(key, read, sec, orStr(m.Synonym, syn(en, name)), "records", frPlaces(places[tab]), nil,
			"assumed")
		row.Set("flow", newD("id", en+"."+name, "kind", "table", "name", tab))
		out = append(out, row)
	}
	return out
}

// frVirtual – виртуальная таблица чтения: остатки (у оборотного – обороты) регистра накопления, срез последних
// периодического регистра сведений.
func frVirtual(en string, m *meta.Meta) string {
	switch {
	case en == "AccumulationRegister" && m.RegisterType == "Turnovers":
		return "Обороты"
	case en == "AccumulationRegister":
		return "Остатки"
	case m.Periodicity != "" && m.Periodicity != "Nonperiodical":
		return "СрезПоследних"
	}
	return ""
}

// frDocField – поле документа (реквизит шапки, иначе «ТЧ.Колонка»), тип которого – ссылочный тип из types; нет – "".
// Контактная информация – не поле отбора (персональные данные).
func frDocField(dm docMeta, types []string) string {
	if dm.m == nil {
		return ""
	}
	for _, t := range types {
		if !strings.Contains(t, "Ref.") {
			continue
		}
		if dm.m.Attrs != nil {
			for n, a := range dm.m.Attrs.All() {
				if a != nil && slices.Contains(a.Types, t) {
					return n
				}
			}
		}
		if dm.m.TS != nil {
			for ts, x := range dm.m.TS.All() {
				if x == nil || x.Cols == nil || ts == meta.PersonalTS {
					continue
				}
				for c, a := range x.Cols.All() {
					if a != nil && slices.Contains(a.Types, t) {
						return ts + "." + c
					}
				}
			}
		}
	}
	return ""
}
