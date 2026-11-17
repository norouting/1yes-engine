// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Запрос данных базы мастера (только Go, base.Ext; список – conform/EXT.md): что сборка взяла не из базы клиента и что
// коннектор 1Yes прочитает в 1С правами пользователя (data_request v1, target.kind form). В запросе нет значений
// базы – только что прочитать; now – чем подменено сейчас (пример, профиль конфигурации).
package forms

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// drRecordsMax – больше записей на строку коннектор 1Yes не читает.
const drRecordsMax = 1000

var reRecNo = pyre.MustCompile(`№(\d+)`, 0)

// drVia – путь в базе клиента до записи примера: корень (константа) и реквизиты по пути; obj – объект записи
// («Справочник.Организации»), labels – подписи пути, personal – по пути есть персональные данные.
type drVia struct {
	root     D
	path     []string
	obj      string
	labels   []string
	personal bool
}

// dataRequest – запрос данных базы по сборке res: опции, которые читает код формы, константы и записи примера,
// параметры сеанса из журнала входов, значения записей, до которых есть путь от константы, наборы записей; с
// all_options – и остальные опции конфигурации (О6). Ответы аналитика не спрашиваются; ключи base_data.keys – тоже,
// кроме опций: опция, которая меняет форму, спрашивается всегда, прочитанная раньше – с refresh (О7). Персональные
// данные – строкой без read.
func dataRequest(repoName string, res D, x *buildExt) D {
	repo := CanvasRepo(repoName, false)
	info := orD(x.infos[res])
	metaOf := dcs.MetaReader(repo)
	var qs []D
	seen := map[string]bool{}
	for _, q := range planQuestions(asD(idx(res, "plan"))) {
		k := pyStr(idx(q, "key"))
		if !seen[k] {
			seen[k] = true
			qs = append(qs, q)
		}
	}
	asked := func(q D) bool { // взято не из базы и не ответом аналитика
		k := pyStr(idx(q, "key"))
		o := pyStr(or(get(q, "origin"), ""))
		return !x.keys[k] && o != "answer" && o != "base"
	}
	of := func(prefix string) []D {
		var out []D
		for _, q := range qs {
			if strings.HasPrefix(pyStr(idx(q, "key")), prefix) {
				out = append(out, q)
			}
		}
		return out
	}
	rows := newL()

	// опции, которые читает код формы (О7): всегда, кроме ответа аналитика, – и прочитанные из базы раньше (refresh);
	// now – откуда значение сейчас: не задана, профиль (конфигурации – templatize, или компании), база клиента
	foSrc := map[string]string{}
	for _, r := range items(get(info, "fo")) {
		foSrc[pyStr(idx(r, "name"))] = pyStr(or(get(r, "source"), ""))
	}
	for _, q := range of("fo:") {
		if pyEq(get(q, "origin"), "answer") {
			continue // аналитик задал опцию требованием: это не значение базы
		}
		k := pyStr(idx(q, "key"))
		name := strings.TrimPrefix(k, "fo:")
		src, ok := foSrc[name]
		if !ok || src == "" {
			src = "не задана" // опция из условия отказа формы, которой нет в журнале
		}
		now := "profile" // профиль конфигурации (и его снимок инфобазы); опция профиля компании, заданная не из базы
		switch {
		case x.keys[k]:
			now = "base"
		case src == "не задана":
			now = "не задана"
		}
		rows.Append(meta.OptionRow(name, pyStr(or(get(q, "label"), "")), drWhere(q), get(q, "value"), now, x.keys[k]))
	}

	// константы: значение – пример или профиль конфигурации
	for _, q := range of("const:") {
		if !asked(q) {
			continue
		}
		k := pyStr(idx(q, "key"))
		name := strings.TrimPrefix(k, "const:")
		types := drTypes(repo, func() ([]string, error) { return repo.ConstantTypes(name) })
		sec := meta.Section(k, types)
		var read any = newD("kind", "const", "name", name)
		if sec == meta.SectionPersonal {
			read = nil
		}
		val, now := drNow(q)
		rows.Append(drRow(k, read, sec, get(q, "label"), drKind(q, types), drWhere(q), val, now))
	}

	// параметры сеанса, которые прочитал код формы (журнал входов)
	assumed := must(repo.SessionAssumptions())
	elements := orD(get(res, "elements"))
	for _, r := range items(get(info, "session")) {
		name := pyStr(idx(r, "name"))
		k := "session:" + name
		if name == "" || x.keys[k] || seen[k] {
			continue
		}
		seen[k] = true
		types := drTypes(repo, func() ([]string, error) { return repo.SessionParameterTypes(name) })
		sec := meta.Section(k, types)
		var read any = newD("kind", "session", "name", name)
		if sec == meta.SectionPersonal {
			read = nil
		}
		label := ""
		if xml, ok, err := repo.Read("SessionParameters/"+name+".xml", ""); err == nil && ok {
			label = synonymOf(xml)
		}
		if label == "" {
			label = humanize(name)
		}
		aff := items(get(r, "affects"))
		where := newL()
		for _, n := range aff {
			title := get(orD(get(elements, pyStr(n))), "title")
			if !truthy(title) {
				title = humanize(pyStr(n))
			}
			where.Append(newD("place", title, "affects", len(aff)))
		}
		var val any
		now := "не задана"
		if v, ok := x.session.Get(name); ok {
			val, now = v, "profile"
		} else if v, ok := assumed.Get(name); ok {
			val, now = fromCanon(v), "assumed"
		}
		rows.Append(drRow(k, read, sec, label, meta.TypeKind(types), where, val, now))
	}

	// значения записей примера: только записи, до которых есть путь от константы (по реквизитам-ссылкам)
	reach := map[string]*drVia{}
	var order []string
	for _, q := range of("const:") {
		if pyEq(get(q, "origin"), "answer") {
			continue // аналитик задал константу примером: её запись – не запись базы
		}
		t := orD(get(q, "type"))
		obj := pyStr(or(get(t, "ref"), ""))
		if !pyEq(get(t, "kind"), "ref") || obj == "" {
			continue
		}
		// константа читается примером №1 своего типа (rt: SrcRead константы с k=1); «№N» – явный номер
		n := "1"
		if m := reRecNo.FullMatch(pyStr(or(get(orD(get(q, "value")), "a"), ""))); m != nil {
			n = m.Group(1)
		}
		id := drRecID(obj, n)
		if id == "" || reach[id] != nil {
			continue
		}
		name := strings.TrimPrefix(pyStr(idx(q, "key")), "const:")
		types := drTypes(repo, func() ([]string, error) { return repo.ConstantTypes(name) })
		reach[id] = &drVia{root: newD("const", name), obj: obj, labels: []string{pyStr(get(q, "label"))},
			personal: meta.PersonalTypes(types) || meta.PersonalObject(obj)}
		order = append(order, id)
	}
	byRec := map[string][]D{}
	for _, q := range of("sample:") {
		id := pyStr(or(get(orD(get(q, "record")), "id"), ""))
		byRec[id] = append(byRec[id], q)
	}
	for i := 0; i < len(order); i++ {
		v := reach[order[i]]
		for _, q := range byRec[order[i]] {
			field := drField(q, v.obj)
			t := orD(get(q, "type"))
			obj := pyStr(or(get(t, "ref"), ""))
			m := reRecNo.FullMatch(pyStr(or(get(orD(get(q, "value")), "a"), "")))
			if field == "" || !pyEq(get(t, "kind"), "ref") || obj == "" || m == nil {
				continue
			}
			id := drRecID(obj, m.Group(1))
			if id == "" || reach[id] != nil {
				continue
			}
			reach[id] = &drVia{root: v.root, path: append(slices.Clone(v.path), field), obj: obj,
				labels:   append(slices.Clone(v.labels), pyStr(get(q, "label"))),
				personal: v.personal || meta.PersonalObject(obj) || meta.PersonalTypes(drAttrTypes(metaOf, v.obj, field))}
			order = append(order, id)
		}
	}
	for _, q := range of("sample:") {
		if !asked(q) {
			continue
		}
		v := reach[pyStr(or(get(orD(get(q, "record")), "id"), ""))]
		if v == nil {
			continue // запись примера в базе клиента не адресовать: нет пути от константы
		}
		field := drField(q, v.obj)
		if field == "" {
			continue
		}
		types := drAttrTypes(metaOf, v.obj, field)
		t := orD(get(q, "type"))
		personal := v.personal || meta.PersonalTypes(types) || pyEq(get(t, "kind"), "ref") &&
			meta.PersonalObject(pyStr(or(get(t, "ref"), "")))
		sec := meta.SectionSensitive
		var read any = newD("kind", "path", "root", dcopy(v.root), "path", strs(append(slices.Clone(v.path), field)))
		if personal {
			sec, read = meta.SectionPersonal, nil
		}
		val, now := drNow(q)
		label := strings.Join(append(slices.Clone(v.labels), pyStr(get(q, "label"))), " · ")
		rows.Append(drRow(pyStr(idx(q, "key")), read, sec, label, drKind(q, types), drWhere(q), val, now))
	}

	// наборы записей, которые читает код: поля набора, строк – не больше, чем в примере
	for _, q := range of("records:") {
		if !asked(q) {
			continue
		}
		k := pyStr(idx(q, "key"))
		obj := strings.TrimPrefix(k, "records:")
		kind, name, _ := strings.Cut(obj, ".")
		m := metaOrNil(metaOf, ruKind[py.Lower(kind)], name)
		personal := meta.PersonalObject(obj) || meta.PersonalMeta(m)
		set := orD(get(orD(get(q, "type")), "set"))
		fields := newL()
		for _, f := range items(get(set, "fields")) {
			n := pyStr(idx(f, "name"))
			if !drPersonalField(m, n, f) {
				fields.Append(n)
			}
		}
		ts := newD()
		for _, tv := range items(get(set, "ts")) {
			tn := pyStr(idx(tv, "name"))
			if tn == meta.PersonalTS {
				continue // контактная информация – персональные данные
			}
			var tm *meta.TS
			if m != nil && m.TS != nil {
				tm, _ = m.TS.Get(tn)
			}
			cols := newL()
			for _, c := range items(get(tv, "cols")) {
				cn := pyStr(idx(c, "name"))
				var a *meta.Attr
				if tm != nil && tm.Cols != nil {
					a, _ = tm.Cols.Get(cn)
				}
				if !(a != nil && meta.PersonalTypes(a.Types)) && !drPersonalRef(c) {
					cols.Append(cn)
				}
			}
			ts.Set(tn, cols)
		}
		// не больше, чем в примере (И2), и в пределах коннектора (1000 записей на строку)
		limit := min(max(len(items(get(q, "value"))), 1), drRecordsMax)
		sec := meta.SectionSensitive
		var read any = newD("kind", "records", "obj", obj, "fields", fields, "ts", ts, "limit", limit)
		if personal {
			sec, read = meta.SectionPersonal, nil
		}
		_, now := drNow(q)
		rows.Append(drRow(k, read, sec, get(q, "label"), "records", drWhere(q), get(q, "value"), now))
	}

	// all_options (О6): в профиле компании опций нет – остальные опции конфигурации, где пусто
	if x.opts.AllOptions {
		have := map[string]bool{}
		for _, r := range items(rows) {
			have[pyStr(idx(r, "key"))] = true
		}
		syn := FoSynonyms(repo)
		label := func(n string) string { return pyStr(or(get(syn, n), humanize(n))) }
		for _, r := range meta.AllOptionRows(repo, func(k string) bool { return have[k] }, label,
			func(k string) bool { return x.keys[k] }) {
			rows.Append(r)
		}
	}

	target := newD("kind", "form", "object", get(orD(get(res, "object")), "ref"))
	if f := get(orD(get(res, "form")), "name"); truthy(f) {
		target.Set("form", f)
	}
	return meta.Request(repo, repoName, target, rows, drCanon(rows))
}

// drRow – строка запроса (meta.RequestRow); read nil – персональные данные (не читать).
func drRow(key string, read any, section string, label any, kind string, where L, value any, now string) D {
	return meta.RequestRow(key, read, section, pyStr(or(label, "")), kind, where, value, now)
}

// drWhere – где значение меняет форму: подпись элемента и сколько элементов меняет вопрос (impact).
func drWhere(q D) L {
	out := newL()
	for _, a := range items(get(q, "affects")) {
		out.Append(newD("place", get(a, "title"), "affects", getOr(q, "impact", 0)))
	}
	return out
}

// drNow – чем подменено значение вопроса данных: значение и откуда (пример, профиль конфигурации; нет значения –
// «не задана»).
func drNow(q D) (any, string) {
	v := get(q, "value")
	if d := asD(v); d != nil {
		if d.Has("v") {
			v = get(d, "v")
		} else {
			v = get(d, "text")
		}
	}
	switch {
	case pyEq(get(q, "origin"), "profile"):
		return v, "profile"
	case v == nil:
		return nil, "не задана"
	}
	return v, "example"
}

// drKind – вид значения: по вопросу (bool, enum, num, str, date, ref), иначе по типам метаданных.
func drKind(q D, types []string) string {
	k := pyStr(or(get(orD(get(q, "type")), "kind"), ""))
	switch k {
	case "bool", "enum", "num", "str", "date", "ref":
		return k
	}
	return meta.TypeKind(types)
}

// drTypes – типы значения из метаданных с раскрытыми определяемыми типами; не прочитаны – нет.
func drTypes(repo *source.Repo, read func() ([]string, error)) []string {
	types, err := read()
	if err != nil {
		return nil
	}
	a := &meta.Attr{Types: slices.Clone(types)}
	if err := meta.DefinedTypeFixer(repo.DefinedType)(a); err != nil {
		return types
	}
	return a.Types
}

// drRecID – id записи примера мастера («ref:справочникссылка.организации:1») по объекту «Справочник.Организации» и
// номеру примера.
func drRecID(obj, n string) string {
	kind, name, ok := strings.Cut(obj, ".")
	if !ok || name == "" {
		return ""
	}
	return "ref:" + py.Lower(kind) + "ссылка." + py.Lower(name) + ":" + n
}

// drField – реквизит записи obj, значение которого спрашивает вопрос sample: («Справочник.Организации.ИНН#1» → «ИНН»);
// поле табличной части, запись с отбором – "" (путём от корня не адресовать).
func drField(q D, obj string) string {
	if truthy(get(q, "ts")) {
		return ""
	}
	tech := pyStr(or(get(q, "tech"), ""))
	if i := strings.LastIndexByte(tech, '#'); i >= 0 {
		tech = tech[:i]
	}
	rest, ok := strings.CutPrefix(tech, obj+".")
	if !ok || rest == "" || strings.ContainsAny(rest, ".[") {
		return ""
	}
	return rest
}

// drAttrTypes – типы реквизита field объекта obj («Справочник.Имя») по метаданным.
func drAttrTypes(metaOf *dcs.MetaOf, obj, field string) []string {
	kind, name, _ := strings.Cut(obj, ".")
	m := metaOrNil(metaOf, ruKind[py.Lower(kind)], name)
	if m == nil || m.Attrs == nil {
		return nil
	}
	if a, _ := m.Attrs.Get(field); a != nil {
		return a.Types
	}
	return nil
}

// drPersonalField – поле набора – персональные данные: по типам реквизита объекта, владелец – справочник физлиц или
// пользователей, по типу поля набора. Такое поле в запрос не идёт: строку набора с ним коннектор пропустил бы
// целиком (skipped: personal), а остальные поля прочитать можно.
func drPersonalField(m *meta.Meta, name string, f any) bool {
	if m != nil && m.Attrs != nil {
		if a, _ := m.Attrs.Get(name); a != nil && meta.PersonalTypes(a.Types) {
			return true
		}
	}
	if m != nil && (name == "Владелец" || name == "Owner") && slices.ContainsFunc(m.Owners, meta.PersonalObject) {
		return true
	}
	return drPersonalRef(f)
}

// drPersonalRef – тип поля набора ({"type": {"kind": "ref", "ref": "Справочник.Имя"}}) – ссылка на физлиц или
// пользователей.
func drPersonalRef(f any) bool {
	t := orD(get(orD(f), "type"))
	return pyEq(get(t, "kind"), "ref") && meta.PersonalObject(pyStr(or(get(t, "ref"), "")))
}

// drCanon – строки запроса в каноническом виде (для id: meta.RequestID).
func drCanon(rows L) []canon.Obj {
	out := []canon.Obj{}
	for _, r := range items(rows) {
		o, _ := toCanon(r).(canon.Obj)
		out = append(out, o)
	}
	return out
}

// drID – id запроса (meta.RequestID): одинаковый запрос – одинаковый id, чем бы ни было подменено сейчас и в каком бы
// порядке ни шли вопросы плана.
func drID(rows L) string { return meta.RequestID(drCanon(rows)) }
