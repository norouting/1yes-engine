// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/canvas.py
//
// Мастер: описание данных примера для вопросов – источники, значения, наборы записей, кеш, который 1С считает сама;
// элементы, которые код создал только в прогоне примера.
package forms

import (
	"slices"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// varKey – ключ варианта значений: ("enum", имя) | ("ref", «Вид.Имя»).
type varKey [2]string

// variant – значения перечисления [(имя, синоним)] или предопределённые элементы [(имя, наименование, типы)].
type variant struct {
	enum   [][2]string
	predef []source.Predef
}

// variants – _variants: варианты значений мастера для типов ({"kind": "enum", "enum"} | {"kind": "ref", "ref"}):
// значения перечисления (конфигурация и расширения) и предопределённые элементы – все, заранее и параллельно; сервис
// не ответил – вариантов нет.
func variants(repo *source.Repo, types []any) map[varKey]variant {
	set := map[varKey]bool{}
	for _, t := range types {
		if !truthy(t) {
			continue
		}
		kind := get(t, "kind")
		switch {
		case pyEq(kind, "enum") && truthy(get(t, "enum")):
			set[varKey{"enum", pyStr(idx(t, "enum"))}] = true
		case pyEq(kind, "ref") && truthy(get(t, "ref")):
			set[varKey{"ref", pyStr(idx(t, "ref"))}] = true
		}
	}
	keys := make([]varKey, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b varKey) int {
		if c := strings.Compare(a[0], b[0]); c != 0 {
			return c
		}
		return strings.Compare(a[1], b[1])
	})
	one := func(k varKey) variant {
		var out variant
		if e := catchAll(func() {
			if k[0] == "enum" {
				out.enum = EnumValuesOf(repo, k[1])
				return
			}
			kind, name, _ := strings.Cut(k[1], ".")
			if en, ok := source.RuTypes.Get(kind); ok {
				kind = en
			}
			out.predef = must(repo.Predefined(kind, name))
		}); e {
			return variant{}
		}
		return out
	}
	out := make(map[varKey]variant, len(keys))
	got := make([]variant, len(keys))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, k := range keys {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() {
				<-sem
				wg.Done()
			}()
			got[i] = one(k)
		}()
	}
	wg.Wait()
	for i, k := range keys {
		out[k] = got[i]
	}
	return out
}

// catchAll – _safe: исключение Python – true.
func catchAll(f func()) bool {
	return catchPy(f) != nil
}

// enumList – [[имя, синоним]] значений перечисления (имя NoName – None).
func enumList(vals [][2]string) L {
	out := newL()
	for _, x := range vals {
		out.Append(newL(nameOrNone(x[0]), x[1]))
	}
	return out
}

// refValues – [["", "Пусто"]] + предопределённые + примеры №1–3.
func refValues(pre []source.Predef, title string) L {
	out := newL(newL("", "Пусто"))
	for _, p := range pre {
		out.Append(newL(p.Name, p.Description))
	}
	for i := 1; i <= 3; i++ {
		out.Append(newL("№"+itoa(i), title+" "+itoa(i)))
	}
	return out
}

// describeSet – _describe_set: набор записей примера по ссылке из данных сценария для мастера: у полей и колонок –
// варианты значений: перечисление – его значения, ссылка – «пусто», предопределённые элементы и примеры №1–3.
func describeSet(s D, repo *source.Repo) D {
	var cols []any
	for _, t := range items(or(get(s, "ts"), newL())) {
		cols = append(cols, items(idx(t, "cols"))...)
	}
	var types []any
	for _, f := range items(or(get(s, "fields"), newL())) {
		types = append(types, idx(f, "type"))
	}
	for _, c := range cols {
		types = append(types, idx(c, "type"))
	}
	for _, c := range cols {
		for _, x := range items(or(get(c, "items"), newL())) {
			types = append(types, idx(x, "type"))
		}
	}
	vr := variants(repo, types)
	typed := func(t any) D {
		d := dcopy(orDict(t))
		switch {
		case pyEq(get(d, "kind"), "enum") && truthy(get(d, "enum")):
			d.Set("values", enumList(vr[varKey{"enum", pyStr(idx(d, "enum"))}].enum))
		case pyEq(get(d, "kind"), "ref") && truthy(get(d, "ref")):
			// предопределённые – первыми (они есть в любой базе), примеры мастера – после
			_, name, _ := strings.Cut(pyStr(idx(d, "ref")), ".")
			d.Set("values", refValues(vr[varKey{"ref", pyStr(idx(d, "ref"))}].predef, humanize(name)))
		}
		return d
	}
	// значения записи-владельца – только для открытия его формы, мастеру не показываются
	out := without(s, "owner_obj", "owner_values")
	fields := newL()
	for _, f := range items(or(get(s, "fields"), newL())) {
		fields.Append(with(asD(f), "type", typed(idx(f, "type"))))
	}
	out.Set("fields", fields)
	ts := newL()
	for _, t := range items(or(get(s, "ts"), newL())) {
		cl := newL()
		for _, c := range items(idx(t, "cols")) {
			x := with(asD(c), "type", typed(idx(c, "type")))
			if truthy(get(c, "items")) {
				il := newL()
				for _, it := range items(idx(c, "items")) {
					il.Append(with(asD(it), "type", typed(idx(it, "type"))))
				}
				x.Set("items", il)
			}
			cl.Append(x)
		}
		ts.Append(with(asD(t), "cols", cl))
	}
	out.Set("ts", ts)
	return out
}

// ruKind – _RU_KIND: вид объекта в имени источника → вид метаданных.
var ruKind = map[string]string{"справочник": "Catalog", "документ": "Document", "регистрсведений": "InformationRegister",
	"регистрнакопления": "AccumulationRegister", "регистрбухгалтерии": "AccountingRegister",
	"регистррасчета": "CalculationRegister", "планвидовхарактеристик": "ChartOfCharacteristicTypes",
	"плансчетов": "ChartOfAccounts", "планвидоврасчета": "ChartOfCalculationTypes",
	"бизнеспроцесс": "BusinessProcess", "задача": "Task", "планобмена": "ExchangePlan"}

// valueKindWords – _KIND_WORDS: вид объекта метаданных словами – для полного пути значения в подсказке мастера.
var valueKindWords = map[string]string{"Справочник": "Справочник", "Документ": "Документ",
	"РегистрСведений": "Регистр сведений", "РегистрНакопления": "Регистр накопления",
	"РегистрБухгалтерии": "Регистр бухгалтерии", "РегистрРасчета": "Регистр расчета",
	"ПланВидовХарактеристик": "План видов характеристик", "ПланСчетов": "План счетов",
	"ПланВидовРасчета": "План видов расчета", "БизнесПроцесс": "Бизнес-процесс", "Задача": "Задача",
	"ПланОбмена": "План обмена"}

var (
	reSourceKey = pyre.MustCompile(`([^.\[]+)\.([^.\[]+)(?:\.([^.\[]+))?\.([^.\[]+)(?:\[(.*)\])?`, 0)
	reEnumRef   = pyre.MustCompile(`cfg:EnumRef\.(\w+)`, 0)
	reParenTail = pyre.MustCompile(`\s*\([^)]*\)\s*$`, 0)
)

// metaOrNil – meta_of(вид, имя) or {}: метаданные или nil.
func metaOrNil(metaOf *dcs.MetaOf, kind, name string) *meta.Meta {
	if kind == "" {
		return nil
	}
	return metaOf.Of(kind, name)
}

// attrTypes – ((meta.get("attrs") or {}).get(name) or {}).get("types") or [].
func attrTypes(m *meta.Meta, name string) []string {
	if m == nil || m.Attrs == nil {
		return nil
	}
	a, _ := m.Attrs.Get(name)
	if a == nil {
		return nil
	}
	return a.Types
}

// enumOf – re.fullmatch(r"cfg:EnumRef\.(\w+)", ts[0]) if len(ts) == 1: имя перечисления | "".
func enumOf(ts []string) string {
	if len(ts) != 1 {
		return ""
	}
	if m := reEnumRef.FullMatch(ts[0]); m != nil {
		return m.Group(1)
	}
	return ""
}

// presOf – meta.get("object_pres") or meta.get("synonym") or dflt.
func presOf(m *meta.Meta, dflt string) string {
	if m != nil && m.ObjectPres != "" {
		return m.ObjectPres
	}
	if m != nil && m.Synonym != "" {
		return m.Synonym
	}
	return dflt
}

// enumSyn – next((sy for n, sy in values if eq(n)), None): "" и false – нет.
func enumSyn(vals [][2]string, eq func(n string) bool) (string, bool) {
	for _, x := range vals {
		if eq(x[0]) {
			return x[1], true
		}
	}
	return "", false
}

// lowerName – n.lower() имени значения перечисления: None – AttributeError.
func lowerName(n string) string {
	if n == meta.NoName {
		py.Throw("AttributeError", "'NoneType' object has no attribute 'lower'")
	}
	return py.Lower(n)
}

// enumDescribed – _enum_described: тип и значение источника для вопроса: у перечисления – его значения и
// представление выбранного.
func enumDescribed(s D, enum func(string) [][2]string) (D, D) {
	t := dcopy(orDict(get(s, "type")))
	value := dcopy(orDict(get(s, "value")))
	if pyEq(get(t, "kind"), "enum") {
		vals := enum(strOf(or(get(t, "enum"), "")))
		t.Set("values", enumList(vals))
		if v, ok := get(value, "v").(string); ok {
			for _, x := range vals {
				if lowerName(x[0]) == py.Lower(v) {
					if x[1] != "" {
						value.Set("text", x[1])
					}
					break
				}
			}
		}
	}
	return t, value
}

// describeSource – _describe_source: источник примера для мастера: подпись без технических имён (у записи регистра
// с отбором по перечислению – значение перечисления), значения перечисления, группа – данные сценария, к которым
// относится запись (of), иначе объект.
func describeSource(s D, metaOf *dcs.MetaOf, enum func(string) [][2]string) D {
	key := pyStr(idx(s, "key"))
	t, value := enumDescribed(s, enum)
	if strings.HasPrefix(key, "Константа.") {
		// константа – вопрос const: мастера (тип – из описания константы)
		_, c, _ := strings.Cut(key, ".")
		return newD("key", key, "label", humanize(c), "type", t, "value", value, "reads", getOr(s, "reads", 0),
			"group", "", "group_label", "", "const", c)
	}
	m := reSourceKey.FullMatch(key)
	kind, obj := "", ""
	if m != nil {
		kind, obj = ruKind[py.Lower(m.Group(1))], m.Group(2)
	}
	md := metaOrNil(metaOf, kind, obj)
	label := pyStr(or(get(s, "title"), key))
	if m != nil {
		if g5, ok := m.GroupOK(5); ok && g5 != "" {
			// запись регистра, которую отличает значение перечисления в отборе: подпись – это значение
			var names []string
			for _, part := range strings.Split(g5, ",") {
				dim, val, _ := strings.Cut(part, "=")
				syn := ""
				if en := enumOf(attrTypes(md, dim)); en != "" {
					syn, _ = enumSyn(enum(en), func(n string) bool { return n != meta.NoName && n == val })
				}
				if syn == "" {
					syn = val
				}
				names = append(names, syn)
			}
			label = strings.Join(names, ", ")
			if !pyEq(get(orD(get(s, "type")), "kind"), "bool") {
				label += ": " + pyStr(or(get(s, "title"), key))
			}
		}
	}
	of := pyStr(or(get(s, "of"), ""))
	group := of
	if group == "" && m != nil {
		group = "obj:" + m.Group(1) + "." + obj
	}
	gl := ""
	if of == "" {
		gl = presOf(md, obj)
	}
	return newD("key", key, "label", label, "type", t, "value", value, "reads", getOr(s, "reads", 0),
		"group", group, "group_label", gl)
}

// refVariants – _ref_variants: варианты значения-ссылки в мастере: пусто, предопределённые элементы и примеры №1–3.
func refVariants(t D, metaOf *dcs.MetaOf, vr map[varKey]variant) D {
	kind, name, _ := strings.Cut(pyStr(idx(t, "ref")), ".")
	en := kind
	if x, ok := source.RuTypes.Get(kind); ok {
		en = x
	}
	title := presOf(metaOf.Of(en, name), humanize(name))
	if x := py.Strip(reParenTail.Sub("", title, 0)); x != "" {
		title = x
	}
	v, ok := vr[varKey{"ref", pyStr(idx(t, "ref"))}]
	if !ok {
		py.Throw("KeyError", "('ref', "+py.ReprStr(pyStr(idx(t, "ref")))+")")
	}
	return with(t, "values", refValues(v.predef, title))
}

// constTitle – _const_title: синоним константы – из её описания, иначе имя словами.
func constTitle(repo *source.Repo, name string) string {
	out := ""
	if catchAll(func() {
		x, ok := must2(repo.Read("Constants/"+name+".xml", ""))
		if ok && x != "" {
			out = must(meta.LoadMeta(x)).Synonym
		}
	}) {
		return humanize(name)
	}
	if out == "" {
		return humanize(name)
	}
	return out
}

// qualText – _qual_text: уточнение записи регистра (значения перечислений в отборе) → синонимы значений
// перечислений, остальное – как есть.
func qualText(objKind, obj string, qual any, metaOf *dcs.MetaOf, enum func(string) [][2]string) string {
	md := metaOrNil(metaOf, ruKind[py.Lower(objKind)], obj)
	var names []string
	for _, p := range items(qual) {
		pr := items(p)
		dim, val := pyStr(pr[0]), pr[1]
		en := enumOf(attrTypes(md, dim))
		syn := ""
		if en != "" {
			if catchAll(func() {
				syn, _ = enumSyn(enum(en), func(n string) bool { return pyEq(nameOrNone(n), val) })
			}) {
				syn = "" // значения перечисления не прочитаны (сервис): подпись – по имени
			}
		}
		switch {
		case syn != "":
			names = append(names, syn)
		case en != "":
			names = append(names, humanize(pyStr(val)))
		default:
			names = append(names, pyStr(val))
		}
	}
	return strings.Join(names, ", ")
}

// describeValue – _describe_value: значение примера для мастера: где оно в базе – запись и поле по синонимам,
// полный путь и техническое имя – для подсказки; тип со значениями перечисления, у ссылки – варианты; ответ –
// sample:<источник>#<запись>, у константы – const:<Имя>. cand – прочитано перед решением на форме.
func describeValue(v D, repo *source.Repo, m *meta.Meta, metaOf *dcs.MetaOf, enum func(string) [][2]string,
	vr map[varKey]variant, cand bool) D {
	rec := dcopy(orDict(get(v, "record")))
	t, value := enumDescribed(v, enum)
	if pyEq(get(t, "kind"), "ref") && truthy(get(t, "ref")) {
		t = refVariants(t, metaOf, vr)
	}
	if ts := items(or(get(v, "types"), newL())); len(ts) == 1 && pyEq(ts[0], "v8:ValueStorage") {
		t = newD("kind", "storage") // хранилище значения: значением в мастере не задать – только видно, что оно есть
	}
	var example any
	if truthy(get(v, "example")) {
		_, example = enumDescribed(newD("type", get(v, "type"), "value", idx(v, "example")), enum)
	}
	kind := get(rec, "kind")
	objKind, obj, _ := strings.Cut(pyStr(or(get(rec, "obj"), "")), ".")
	vkey := pyStr(idx(v, "key"))
	field := ""
	if x := get(v, "title"); truthy(x) {
		field = pyStr(x)
	} else {
		field = vkey[strings.LastIndexByte(vkey, '.')+1:]
	}
	tech := vkey
	if !pyEq(kind, "const") {
		tech += "#" + pyStr(idx(v, "rec"))
	}
	if pyEq(kind, "const") {
		field = constTitle(repo, obj)
		return newD("key", vkey, "answer", "const:"+obj, "label", field, "tech", vkey, "type", t, "value", value,
			"example", example, "reads", getOr(v, "reads", 0), "cand", cand, "session", truthy(get(v, "session")),
			"path", "Константа «"+field+"»",
			"record", newD("id", "const", "kind", "const", "label", "Настройки", "hint", ""))
	}
	via := pyStr(or(get(rec, "via"), ""))
	hint := ""
	switch {
	case strings.HasPrefix(via, "param:"):
		hint = "параметр открытия «" + humanize(via[6:]) + "»"
	case strings.HasPrefix(via, "data:"):
		syn := ""
		if m != nil && m.Attrs != nil {
			if a, _ := m.Attrs.Get(via[5:]); a != nil {
				syn = a.Synonym
			}
		}
		if syn == "" {
			syn = humanize(via[5:])
		}
		hint = "реквизит «" + syn + "»"
	}
	pres := pyStr(or(get(rec, "pres"), ""))
	recNo := pyStr(idx(v, "rec"))
	var where []string
	switch {
	case pyEq(kind, "reg"):
		qual := qualText(objKind, obj, get(rec, "qual"), metaOf, enum)
		if qual != "" {
			where = append(where, "запись «"+qual+"»")
		}
		if pres != "" {
			where = append(where, "для «"+pres+"»")
		}
		if len(where) == 0 {
			where = []string{"запись " + recNo}
		}
	case pyEq(kind, "ref"):
		if pres != "" {
			where = []string{"«" + pres + "»"}
		} else {
			where = []string{"№" + recNo}
		}
	default:
		where = []string{"запись " + recNo}
	}
	var label string
	if pyEq(kind, "ref") {
		label = pyStr(get(rec, "title")) + " " + where[0]
	} else {
		head := pyStr(or(get(rec, "title"), obj))
		label = strings.Join(append([]string{head}, where...), " · ")
	}
	omet := metaOrNil(metaOf, ruKind[py.Lower(objKind)], obj)
	kw, ok := valueKindWords[objKind]
	if !ok {
		kw = objKind
	}
	osyn := ""
	if omet != nil {
		osyn = omet.Synonym
	}
	headSyn := osyn
	if headSyn == "" {
		headSyn = humanize(obj)
	}
	parts := []string{kw + " «" + headSyn + "»"}
	parts = append(parts, where...)
	parts = append(parts, pyStr(or(get(v, "ts"), "")), field)
	var path []string
	for _, x := range parts {
		if x != "" {
			path = append(path, x)
		}
	}
	objLabel := osyn
	if objLabel == "" {
		if x := get(rec, "title"); truthy(x) {
			objLabel = pyStr(x)
		} else {
			objLabel = humanize(obj)
		}
	}
	id := get(rec, "id")
	if !truthy(id) {
		id = tech
	}
	// раздел мастера: запись данных сценария – сама, остальные – объект (справочник, регистр), записи – внутри
	return newD("key", vkey, "answer", "sample:"+vkey+"#"+recNo, "label", field, "tech", tech, "type", t,
		"value", value, "example", example, "reads", getOr(v, "reads", 0), "cand", cand,
		"ts", or(get(v, "ts"), ""), "session", truthy(get(v, "session")), "path", strings.Join(path, " · "),
		"via", via, "derived", pyEq(kind, "reg") && derivedHas(repo, py.Lower(obj)),
		"record", newD("id", id, "kind", kind, "label", label, "short", strings.Join(where, " · "),
			"obj", or(get(rec, "obj"), ""), "obj_label", objLabel, "hint", hint))
}

// describeDerived – _describe_derived: запись регистра, которую код записал сам (кеш: 1С считает его по данным) →
// {"label", "reg", "record", "fields"}: ресурсы; двоичные данные (хранилище) – «посчитано».
func describeDerived(x D, metaOf *dcs.MetaOf, enum func(string) [][2]string) D {
	md := metaOf.Of("InformationRegister", pyStr(idx(x, "reg")))
	var qual []string
	fields := newL()
	for name, val := range orDict(get(x, "fields")).All() {
		var a *meta.Attr
		if md != nil && md.Attrs != nil {
			a, _ = md.Attrs.Get(name)
		}
		var ts []string
		if a != nil {
			ts = a.Types
		}
		text := pyStr(or(get(val, "text"), ""))
		en := enumOf(ts)
		if en != "" {
			want := py.Lower(pyStr(or(get(val, "v"), "")))
			if syn, ok := enumSyn(enum(en), func(n string) bool { return lowerName(n) == want }); ok {
				text = syn
			}
		}
		if a != nil && a.Role == "Dimension" {
			if en != "" && get(val, "v") != nil && !pyEq(get(val, "v"), "") {
				qual = append(qual, text)
			}
			continue
		}
		if len(ts) == 1 && ts[0] == "v8:ValueStorage" || text == "неизвестно" {
			text = "посчитано"
		} else if b, ok := get(val, "v").(bool); ok {
			text = "Нет"
			if b {
				text = "Да"
			}
		}
		lb := ""
		if a != nil {
			lb = a.Synonym
		}
		if lb == "" {
			lb = humanize(name)
		}
		fields.Append(newD("label", lb, "text", text))
	}
	reg := ""
	if md != nil {
		reg = md.Synonym
	}
	if reg == "" {
		reg = humanize(pyStr(idx(x, "reg")))
	}
	record := ""
	if len(qual) > 0 {
		record = "«" + strings.Join(qual, ", ") + "»"
	}
	var ls []string
	for _, y := range []string{reg, map[bool]string{true: "запись " + record}[record != ""]} {
		if y != "" {
			ls = append(ls, y)
		}
	}
	label := strings.Join(ls, " · ")
	return newD("label", label, "reg", reg, "record", record, "fields", fields)
}

// addNum – a + b двух целых Python (int и int64 исполнителя).
func addNum(a, b any) any {
	x, y := num(a), num(b)
	if x.F || y.F {
		return x.V + y.V
	}
	return int64(x.V + y.V)
}

// sampleTree – _sample_tree: мастер: элементы, которые код формы создал только в прогоне примера, а обычный прогон
// не нарисовал, – на холст: в дерево обычного прогона после его элементов, в порядке создания, с реквизитами, которые
// для них добавил код; видимость и заголовки – из прогона примера. Элемент с неизвестной подписью – не рисуется,
// вместе со своей строкой.
func sampleTree(st, S D) {
	tree, stree := orD(get(st, "tree")), orD(get(S, "tree"))
	adds := items(or(get(tree, "add"), newL()))
	have := map[string]bool{}
	for _, r := range adds {
		have[py.Lower(pyStr(idx(r, "name")))] = true
	}
	var nw []any
	for _, r := range items(or(get(stree, "add"), newL())) {
		if !have[py.Lower(pyStr(idx(r, "name")))] {
			nw = append(nw, r)
		}
	}
	if len(nw) == 0 {
		return
	}
	var top any = 0
	for i, r := range append(slices.Clone(adds), items(or(get(tree, "move"), newL()))...) {
		if s := or(get(r, "seq"), 0); i == 0 || num(s).Gt(num(top)) {
			top = s
		}
	}
	vis := orD(get(S, "visible"))
	titles := orD(get(S, "title"))
	attrTitles := map[string]string{}
	for _, a := range items(or(get(stree, "attrs"), newL())) {
		attrTitles[py.Lower(pyStr(or(get(a, "name"), "")))] = pyStr(or(get(a, "title"), ""))
	}
	untitled := func(r any) bool {
		props, kind := orD(get(r, "props")), get(r, "kind")
		if truthy(get(titles, pyStr(idx(r, "name")))) {
			return false
		}
		switch {
		case pyEq(kind, "field"):
			if strings.HasSuffix(pyStr(or(get(props, "положениезаголовка"), "")), ".нет") {
				return false
			}
			return attrTitles[py.Lower(pyStr(or(get(props, "путькданным"), "")))] == ""
		case pyEq(kind, "button"):
			return !truthy(get(props, "картинка"))
		}
		return pyEq(kind, "decoration")
	}
	nameOf := func(r any) string { return py.Lower(pyStr(idx(r, "name"))) }
	parentOf := func(r any) string { return py.Lower(pyStr(or(get(r, "parent"), ""))) }
	// элемент без подписи не рисуется, и с ним – созданная кодом группа, где он лежит
	parent := map[string]string{}
	for _, r := range nw {
		parent[nameOf(r)] = parentOf(r)
	}
	drop := map[string]bool{}
	for _, r := range nw {
		if untitled(r) {
			n := nameOf(r)
			drop[n] = true
			if p, ok := parent[n]; ok {
				if _, isNew := parent[p]; isNew {
					drop[p] = true // его строка – созданная кодом группа
				}
			}
		}
	}
	var keep []any
	for _, r := range nw {
		if !drop[nameOf(r)] && !drop[parentOf(r)] {
			keep = append(keep, r)
		}
	}
	for changed := true; changed; {
		kept := map[string]bool{}
		for _, r := range keep {
			kept[nameOf(r)] = true
		}
		gone := map[string]bool{}
		for _, r := range nw {
			if !kept[nameOf(r)] {
				gone[nameOf(r)] = true
			}
		}
		var nxt []any
		for _, r := range keep {
			if !gone[parentOf(r)] {
				nxt = append(nxt, r)
			}
		}
		changed = len(nxt) != len(keep)
		keep = nxt
	}
	if len(keep) == 0 {
		return
	}
	attrs := map[string]bool{}
	for _, a := range items(or(get(tree, "attrs"), newL())) {
		attrs[py.Lower(pyStr(or(get(a, "name"), "")))] = true
	}
	add := lOf(adds)
	for _, r := range keep {
		add.Append(with(asD(r), "seq", addNum(top, or(get(r, "seq"), 0))))
	}
	al := lOf(items(or(get(tree, "attrs"), newL())))
	for _, a := range items(or(get(stree, "attrs"), newL())) {
		if !attrs[py.Lower(pyStr(or(get(a, "name"), "")))] {
			al.Append(a)
		}
	}
	tree = with(tree, "add", add, "sample_add", len(keep), "attrs", al)
	st.Set("tree", tree)
	names := map[string]bool{}
	for _, r := range keep {
		names[pyStr(idx(r, "name"))] = true
	}
	v := merge(orD(get(st, "visible")))
	for n, x := range vis.All() {
		if names[n] {
			v.Set(n, x)
		}
	}
	st.Set("visible", v)
	tl := merge(orD(get(st, "title")))
	for n, x := range orD(get(S, "title")).All() {
		if names[n] {
			tl.Set(n, x)
		}
	}
	st.Set("title", tl)
	made := make([]string, 0, len(names))
	for n := range names {
		made = append(made, n)
	}
	slices.Sort(made)
	st.Set("sample_made", strs(made))
}
