// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/rt/queries.py: таблицы ссылочных объектов в запросе по строкам (q_obj_planned ... q_ts_demand)
package rt

import (
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// qAnchor – привязка поля (q_anchors): значения (base.Blank – «не заполнено» отбора) и откуда: "join", "where", "ext".
type qAnchor struct {
	vals []base.Value
	hows map[string]bool
}

// qHow – hows & {a, b ...} не пусто.
func (a *qAnchor) qHow(xs ...string) bool {
	for _, x := range xs {
		if a.hows[x] {
			return true
		}
	}
	return false
}

// qAnchors – {поле в нижнем регистре: привязка} по порядку условий.
type qAnchors = *py.Dict[string, *qAnchor]

// qKindRef – _KIND_REF[kind]: префикс типа ссылки; нет – KeyError, как у Python.
func qKindRef(kind string) string {
	p, ok := base.KindRef.Get(kind)
	if !ok {
		py.Throw("KeyError", py.ReprStr(kind))
	}
	return p
}

// qXmlRef – _XML_REF[x]: тип ссылки по имени XML; нет – KeyError.
func qXmlRef(x string) string {
	p, ok := base.XmlRef.Get(x)
	if !ok {
		py.Throw("KeyError", py.ReprStr(x))
	}
	return p
}

// qRu – _RU_KINDS.get(kind, kind).
func qRu(kind string) string { return base.Get(base.RuKinds, kind, kind) }

// qObjName – «Вид.Объект» по-русски: f"{_RU_KINDS.get(kind, kind)}.{имя}".
func qObjName(kind, name string) string { return qRu(kind) + "." + name }

// qRefKey – (ref.type, ref.name).
func qRefKey(r *base.Ref) Key2 { return Key2{r.Type, r.Name} }

// qMetaName – meta["name"] (NoName – None: имени нет).
func qMetaName(m *meta.Meta, def string) string {
	if m == nil || m.Name == "" || m.Name == meta.NoName {
		return def
	}
	return m.Name
}

// qOf – self.meta_of(kind, name) (вне режима примера – None).
func (e *Engine) qOf(kind, name string) *meta.Meta { return e.qMetaOf().Of(kind, name) }

// qConds – q_conds: части условий ГДЕ и ПО (всех источников, и вложенных соединений) части запроса, соединённые «И».
func (e *Engine) qConds(part QPart) []base.Tuple {
	out := slices.Clone(base.QConj(part.Where))
	todo := slices.Clone(part.From)
	for len(todo) > 0 {
		s := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		out = append(out, base.QConj(s.On)...)
		if s.Kind == "nest" {
			todo = append(todo, s.From...)
		}
	}
	return out
}

// qIsValueLit – x[0] == "lit" and x[1][0] == "value".
func qIsValueLit(x base.Value) bool {
	t, ok := x.(base.Tuple)
	if !ok || len(t) < 2 || t[0] != "lit" {
		return false
	}
	l, ok := t[1].(base.Tuple)
	return ok && len(l) > 0 && l[0] == "value"
}

// qParOf – x[0] == "par": имя параметра.
func qParOf(x base.Value) (string, bool) {
	t, ok := x.(base.Tuple)
	if !ok || len(t) < 2 || t[0] != "par" {
		return "", false
	}
	return t[1].(string), true
}

// qParam – params.get(имя).
func qParam(params *py.Dict[string, base.Value], name string) base.Value {
	v, _ := params.Get(name)
	return v
}

// qObjPlanned – q_obj_planned: таблица ссылочного объекта в запросе про пример (пример мастера) – по строкам, если её
// записи к чему-то привязаны: часть соединяет её с известными строками (временная таблица, таблица-параметр,
// вложенный запрос), её касается отбор компоновки по полю расширения запроса или условие задаёт её ссылку значением
// (ЗНАЧЕНИЕ(...) – предопределённый элемент) или параметром, в котором записи с известными данными – предопределённые
// элементы и записи наборов примера. Записи – q_obj_rows. st nil – None.
func (e *Engine) qObjPlanned(s QSrc, part QPart, params *py.Dict[string, base.Value], st *base.State) bool {
	if !(e.QRel || e.QKnownOnly) || !base.ObjKinds[s.Meta.Kind] {
		return false
	}
	flat := base.QFlat(part.From)
	if e.QRel && slices.ContainsFunc(flat, func(x *base.QSrc) bool {
		return x != s && (x.Kind == "temp" || x.Kind == "param" || x.Kind == "sub")
	}) {
		return true
	}
	alias := s.Alias
	single := len(flat) == 1
	af := e.alwaysFilled(s.Meta.Kind, s.Meta.Name)
	for _, c := range e.qConds(part) {
		if e.QRel && c[0] == "dcx" {
			if f, _ := base.QField(c[1], alias, single); f != "" {
				return true // отбор компоновки по полю расширения запроса
			}
		}
		if c[0] == "in" && !c[3].(bool) {
			if f, _ := base.QField(c[1], alias, single); f == "ссылка" {
				all := true
				for _, x := range c[2].(base.Tuple) {
					p, isPar := qParOf(x)
					if !(qIsValueLit(x) || isPar && e.qKnownRecs(qParam(params, p), st)) {
						all = false
						break
					}
				}
				if all {
					return true // «Т.Ссылка В (ЗНАЧЕНИЕ(...), &П ...)» – предопределённые и записи примера
				}
			}
		}
		f, other := base.QOwn(c, alias, single)
		p, isPar := qParOf(other)
		if f == "ссылка" && other != nil && (qIsValueLit(other) || isPar && e.qKnownRecs(qParam(params, p), st)) {
			return true
		}
		if f != "" && f != "ссылка" && other != nil && len(base.QPaths(other)) == 0 && len(e.qKnownOf(s)) > 0 {
			return true // по значению реквизита – среди записей примера (они – все записи таблицы)
		}
		if f != "" && other != nil && len(base.QPaths(other)) == 0 && af != "" && f == af {
			return true // справочник, заполненный на каждый объект метаданных (ALWAYS_FILLED)
		}
	}
	for _, c := range e.qConds(part) {
		if c[0] == "in" && !c[3].(bool) {
			if f, _ := base.QField(c[1], alias, single); f != "" && f == af {
				if !slices.ContainsFunc(c[2].(base.Tuple), func(it base.Value) bool { return len(base.QPaths(it)) > 0 }) {
					return true
				}
			}
		}
	}
	if e.qBase(s, part, params, st) != nil {
		return true // записи под предопределённой группой: база примера после создания
	}
	if st != nil {
		if _, ok := e.qWhole(s, false); ok {
			// записи таблицы в базе примера (q_whole) – и перебор целиком, и отбор по реквизиту; не по ссылке и не
			// поиск по значению примера в запросе про пример (там – свои записи: q_fact)
			anchors := e.qAnchors(s, part, params, st, nil)
			ident := false
			for f, a := range anchors.All() {
				if f != "ссылка" && a.qHow("join", "where") && qAnySample(a.vals) {
					ident = true
					break
				}
			}
			if !anchors.Has("ссылка") && !(ident && e.QRel) {
				return true
			}
		}
	}
	return e.qNoneFit(s, part, params, st)
}

// qAnySample – any(isinstance(v, Ref) and v.kind == "sample" for v in vals).
func qAnySample(vals []base.Value) bool {
	return slices.ContainsFunc(vals, func(v base.Value) bool {
		r, ok := v.(*base.Ref)
		return ok && r.Kind == "sample"
	})
}

// qBase – q_base: пример мастера: записи таблицы объекта с предопределёнными данными, которые часть запроса отбирает
// по родителю – предопределённой группе (Родитель или Родитель.Родитель = группа, и в «ИЛИ»), – это записи, которые
// создало создание базы (base_of): своих записей в предопределённые группы пример не придумывает. Пока база создаётся
// – все записи её объекта (код создания базы видит только их). → база | nil. part nil – None.
func (e *Engine) qBase(s QSrc, part QPart, params *py.Dict[string, base.Value], st *base.State) *Dict {
	kind, name := s.Meta.Kind, s.Meta.Name
	if !e.Track || !slices.Contains(base.BaseKinds, kind) || s.Meta.Sub != "" || s.Meta.Args {
		return nil
	}
	m := e.qOf(kind, name)
	if m == nil {
		return nil
	}
	if e.Bases != nil {
		if b, _ := e.Bases.Get(Key2{kind, py.Lower(m.Name)}); b != nil && dictGet(b, "state") == "building" {
			return b
		}
	}
	if part == nil || !e.qUnderGroup(s, part, params, qKindRef(kind)+"."+py.Lower(m.Name)) {
		return nil
	}
	return e.BaseOf(kind, m.Name)
}

// qUnderGroup – q_under_group: q_base: в условиях части (ГДЕ, ПО; и внутри «ИЛИ» / «И») –
// «Т.Родитель[.Родитель...] = значение», значение – предопределённый элемент этого объекта (параметр или ЗНАЧЕНИЕ(...)).
func (e *Engine) qUnderGroup(s QSrc, part QPart, params *py.Dict[string, base.Value], refType string) bool {
	alias := py.Lower(s.Alias)
	single := len(base.QFlat(part.From)) == 1
	parentPath := func(x base.Value) bool {
		t, ok := x.(base.Tuple)
		if !ok || len(t) == 0 || t[0] != "path" {
			return false
		}
		var bits []string
		for _, b := range t[1].(base.Tuple) {
			bits = append(bits, py.Lower(qStr(b)))
		}
		if len(bits) > 0 && bits[0] == alias {
			bits = bits[1:]
		} else if !single {
			return false
		}
		if len(bits) == 0 {
			return false
		}
		for _, b := range bits {
			if b != "родитель" && b != "parent" {
				return false
			}
		}
		return true
	}
	value := func(x base.Value) base.Value {
		if p, ok := qParOf(x); ok {
			if params == nil {
				return nil
			}
			return qParam(params, p)
		}
		if qIsValueLit(x) {
			if s, ok := x.(base.Tuple)[1].(base.Tuple)[1].(string); ok {
				return e.Predef(s)
			}
		}
		return nil
	}
	var walk func(c base.Value) bool
	walk = func(c base.Value) bool {
		t, ok := c.(base.Tuple)
		if !ok {
			return false
		}
		if len(t) > 0 && (t[0] == "or" || t[0] == "and") {
			for _, x := range t[1:] {
				if walk(x) {
					return true
				}
			}
			return false
		}
		if len(t) > 3 && t[0] == "cmp" && t[1] == "=" {
			for _, ab := range [][2]base.Value{{t[2], t[3]}, {t[3], t[2]}} {
				var v base.Value
				if parentPath(ab[0]) {
					v = value(ab[1])
				}
				if r, ok := v.(*base.Ref); ok && r.Kind == "predef" && r.Type == refType {
					return true
				}
			}
		}
		return false
	}
	for _, c := range e.qConds(part) {
		if walk(c) {
			return true
		}
	}
	return false
}

// qWholeRec – запись таблицы в базе примера (q_whole): ссылка и запись ли базы после создания.
type qWholeRec struct {
	ref  *base.Ref
	base bool
}

// qReDigits – re.split(r"(\d+)", x) у естественного порядка имён записей.
var qReDigits = pyre.MustCompile(`(\d+)`, 0)

// qNaturalLess – key=lambda x: [int(p) if p.isdigit() else p for p in re.split(r"(\d+)", x)].
func qNaturalLess(a, b string) int {
	pa, pb := qReDigits.Split(a, 0), qReDigits.Split(b, 0)
	for i := 0; i < len(pa) && i < len(pb); i++ {
		x, y := pa[i], pb[i]
		if py.IsDigitStr(x) && py.IsDigitStr(y) {
			bx, err1 := py.ParseInt(x)
			by, err2 := py.ParseInt(y)
			if err1 != nil || err2 != nil {
				py.Throw("ValueError", "invalid literal for int() with base 10")
			}
			if c := bx.Cmp(by); c != 0 {
				return c
			}
			continue
		}
		if py.IsDigitStr(x) != py.IsDigitStr(y) {
			py.Throw("TypeError", "'<' not supported between instances of 'int' and 'str'")
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return len(pa) - len(pb)
}

// qWhole – q_whole: пример мастера, формирование отчёта: таблица справочника, которую часть запроса читает без привязки
// к записям примера, – её записи в базе примера, как в новой базе 1С: записи базы после создания и записи, которые
// пример уже придумал (whole_names). Справочник, который пример не заполнял, – пустой. note – прочитано
// (whole_reads). Минимальная база (sample["minimal"]): справочник без записей – одна запись примера №1. ok false –
// None: не справочник, табличная часть, подчинённый справочник, набор задан мастером, справочник, заполненный на
// каждый объект метаданных, база создана не до конца.
func (e *Engine) qWhole(s QSrc, note bool) ([]qWholeRec, bool) {
	kind, name := s.Meta.Kind, s.Meta.Name
	minimal := truthy(dictGet(e.Sample, "minimal"))
	// форма владельца, открытая аналитику (сеанс session_open): её запросы видят ту же базу, что лист, – записи,
	// которые придумала сборка (sample["whole"])
	session := truthy(dictGet(e.Sample, "session"))
	if !(e.Track && (e.Pressing || minimal || session)) || !(e.QRel || e.QKnownOnly) ||
		!slices.Contains(base.BaseKinds, kind) || s.Meta.Sub != "" || s.Meta.Args {
		return nil, false
	}
	m := e.qOf(kind, name)
	if m == nil || len(m.Owners) > 0 || e.alwaysFilled(kind, m.Name) != "" ||
		e.RecData.Has(py.Lower(qObjName(kind, m.Name))) {
		return nil, false
	}
	b := e.BaseOf(kind, m.Name)
	if b != nil && !truthy(dictGet(b, "sure")) {
		e.BaseGap(b)
		return nil, false
	}
	refType := qKindRef(kind) + "." + py.Lower(m.Name)
	out := []qWholeRec{}
	have := map[string]bool{}
	if b != nil {
		recs, _ := dictGet(b, "recs").(*Dict)
		order, _ := dictGet(b, "order").([]any)
		for _, k := range order {
			rec, _ := dictGet(recs, k.(string)).(*Dict)
			r := dictGet(rec, "ref").(*base.Ref)
			out = append(out, qWholeRec{r, true})
			have[r.Name] = true
		}
	}
	known := e.wholeNames(refType)
	names := known.Keys()
	slices.SortStableFunc(names, qNaturalLess)
	for _, n := range names {
		if !have[n] {
			pres, _ := known.Get(n)
			out = append(out, qWholeRec{&base.Ref{Kind: "sample", Type: refType, Name: n, Pres: pres}, false})
		}
	}
	if len(out) == 0 && minimal {
		pres := e.qSamples().Value([]string{"cfg:" + kind + "Ref." + m.Name}, 1, m.Name, m.Name)
		r := &base.Ref{Kind: "sample", Type: refType, Name: "1", Pres: pres}
		e.RecPres.Set(qRefKey(r), pres)
		// запись, которую завёл пользователь, – как новая запись в своей форме объекта и записанная (фактура без
		// привязки: rec_form, fact_value – значение заполнения, иначе по умолчанию фактуры)
		if !e.RecInfo.Has(qRefKey(r)) {
			e.RecInfo.Set(qRefKey(r), NewDict("path", "1", "k", 1, "owner", nil, "parent",
				&base.Ref{Kind: "empty", Type: refType}, "data", NewDict(), "obj", qObjName(kind, m.Name),
				"fix", NewDict()))
		}
		out = append(out, qWholeRec{r, false})
	}
	if note {
		seen, ok := e.WholeReads.Get(refType)
		if !ok {
			seen = NewSet[string]()
			e.WholeReads.Set(refType, seen)
		}
		for _, n := range known.Keys() {
			seen.Add(n)
		}
	}
	return out, true
}

// qRecPresKeys – ключи rec_pres по порядку вставки (копия: обход не зависит от записей в словарь).
func (e *Engine) qRecPresKeys() []Key2 {
	return slices.Clone(e.RecPres.Keys())
}

// qRecPres – self.rec_pres.get(key) (None – нет).
func (e *Engine) qRecPres(k Key2) base.Value {
	if p, ok := e.RecPres.Get(k); ok {
		return p
	}
	return nil
}

// wholeNames – whole_names: записи примера типа refType, которые есть сейчас (q_whole): {имя: представление | nil}.
func (e *Engine) wholeNames(refType string) *py.Dict[string, base.Value] {
	known := py.NewDict[string, base.Value]()
	if wk, _ := e.WholeKnown.Get(refType); wk != nil {
		for k, v := range wk.All() {
			known.Set(k, v)
		}
	}
	for _, k := range slices.Concat(e.RecInfo.Keys(), e.qRecPresKeys()) {
		if k[0] == refType && !known.Has(k[1]) {
			known.Set(k[1], e.qRecPres(k))
		}
	}
	return known
}

// qNoneFit – q_none_fit: условие ГДЕ части ложно для любой записи таблицы объекта s: проверка на записи общего вида
// (ссылка своего типа, какая – неизвестно, остальные поля неизвестны) – «Т.Ссылка = &П» со значением другого типа и
// т. п. Записей у такой части нет, известно и без базы.
func (e *Engine) qNoneFit(s QSrc, part QPart, params *py.Dict[string, base.Value], st *base.State) bool {
	kind, name := s.Meta.Kind, s.Meta.Name
	var m *meta.Meta
	if base.KindRef.Has(kind) {
		m = e.qOf(kind, name)
	}
	if m == nil || s.Meta.Sub != "" {
		return false
	}
	row := py.NewDict[string, base.Value]()
	row.Set("ссылка", &base.Ref{Kind: "filled", Type: qKindRef(kind) + "." + py.Lower(m.Name)})
	alias := s.Alias
	single := len(base.QFlat(part.From)) == 1
	env := py.NewDict[string, any]()
	env.Set(alias, row)
	var scope []base.QScope
	if single {
		scope = []base.QScope{{Alias: alias, Cols: map[string]bool{"ссылка": true}}}
	}
	for _, c := range base.QConj(part.Where) {
		paths := base.QPaths(c)
		sub := true
		for a := range paths {
			if a != alias {
				sub = false
				break
			}
		}
		if sub && (len(paths) > 0 || single) {
			var v base.Value
			if nk := qTry(func() { v = e.qEval(c, env, scope, params, st, nil) }); nk != nil {
				continue
			}
			if qIsBool(v, false) {
				return true
			}
		}
	}
	return false
}

// qKnownOf – q_known_of: фактуры ссылочного объекта таблицы s (q_fact) – все его записи в примере → [ссылка]; нет –
// []. Набор мастера (records:) здесь не участвует: его записи отбирают свои правила (rec_set).
func (e *Engine) qKnownOf(s QSrc) []*base.Ref {
	kind, name := s.Meta.Kind, s.Meta.Name
	m := e.qOf(kind, name)
	if m == nil || !base.KindRef.Has(kind) {
		return nil
	}
	if e.RecData.Has(py.Lower(qObjName(kind, m.Name))) {
		return nil
	}
	refType := qKindRef(kind) + "." + py.Lower(m.Name)
	// и записи по требованию кода у объекта без владельца (q_ts_demand, ALWAYS_FILLED) – тоже все записи таблицы
	var out []*base.Ref
	if fact, _ := e.RecSets.Get(qSetKey(refType, qOwnerFact)); fact != nil {
		out = append(out, qRefs(dictGet(fact, "order"))...)
	}
	if dem, _ := e.RecSets.Get(qSetKey(refType, nil)); dem != nil && truthy(dictGet(dem, "demand")) {
		order := qRefs(dictGet(dem, "order"))
		if slices.ContainsFunc(order, func(r *base.Ref) bool { return e.qInfo(r).Has("dem") }) {
			out = append(out, order...)
		}
	}
	return out
}

// qRefs – список ссылок набора ("order", "kids"): []*base.Ref.
func qRefs(x any) []*base.Ref {
	l, _ := x.([]*base.Ref)
	return l
}

// qInfo – self.rec_info[(r.type, r.name)] (нет – KeyError, как у Python).
func (e *Engine) qInfo(r *base.Ref) *Dict {
	info, ok := e.RecInfo.Get(qRefKey(r))
	if !ok {
		py.Throw("KeyError", "("+py.ReprStr(r.Type)+", "+py.ReprStr(r.Name)+")")
	}
	return info
}

// qKnownRecs – q_known_recs: значение параметра – записи с известными данными: предопределённые элементы и записи
// наборов примера (rec_info; список – все такие).
func (e *Engine) qKnownRecs(v base.Value, st *base.State) bool {
	var vals []base.Value
	if c, ok := v.(*base.Coll); ok {
		if st != nil {
			vals = e.QList(c, st)
		} else {
			vals = []base.Value{base.U}
		}
	} else {
		vals = []base.Value{v}
	}
	if len(vals) == 0 {
		return false
	}
	live := e.BaseLive() // пустая ссылка – тоже известно: записи с ней нет
	for _, x := range vals {
		r, ok := x.(*base.Ref)
		if !ok || !(r.Kind == "predef" || live && r.Kind == "empty" || e.AlwaysInfo(r) != nil) {
			return false
		}
	}
	return true
}

// qAssumedObj – объект «пустой базы» (assumed_obj_meta): «Вид.Имя», метаданные, {реквизит в нижнем регистре: (Имя,
// значение, задал ли аналитик)} по порядку.
type qAssumedObj struct {
	full  string
	meta  *meta.Meta // nil – {}
	attrs *py.Dict[string, qAssumedAttr]
}

// qAssumedAttr – реквизит объекта «пустой базы».
type qAssumedAttr struct {
	name  string
	v     base.Value
	given bool
}

// qSyn – meta.get("synonym") or "".
func qSyn(m *meta.Meta) string {
	if m == nil {
		return ""
	}
	return m.Synonym
}

// qAssumedStd – _assumed_std: стандартные реквизиты объекта «пустой базы» (q_assumed_objs): значения по умолчанию.
func qAssumedStd(refType string) *py.Dict[string, base.Value] {
	d := py.NewDict[string, base.Value]()
	d.Set("пометкаудаления", false)
	d.Set("код", "")
	d.Set("наименование", "")
	d.Set("этогруппа", false)
	d.Set("номер", "")
	d.Set("дата", base.EmptyDate)
	d.Set("проведен", false)
	d.Set("родитель", &base.Ref{Kind: "empty", Type: refType})
	return d
}

// qRefsOf – q_refs_of: заполненные ссылки типа refType, на которые ссылаются уже соединённые строки запроса (views) и
// его параметры (массивы – поэлементно), без повторов: объекты «пустой базы» (q_assumed_objs, q_assumed_ts).
func (e *Engine) qRefsOf(refType string, params *py.Dict[string, base.Value], st *base.State, views [][]qEnv) []*base.Ref {
	var refs []*base.Ref
	var take func(v base.Value)
	take = func(v base.Value) {
		if c, ok := v.(*base.Coll); ok && (c.Kind == "array" || c.Kind == "farray") {
			for _, x := range st.R(c).L().V {
				take(x)
			}
			return
		}
		r, ok := v.(*base.Ref)
		if !ok || r.Type != refType || r.Kind == "empty" || r.New {
			return
		}
		if slices.ContainsFunc(refs, func(x *base.Ref) bool {
			return x == r || (r.Kind != "filled" || base.Ext && r.Name != "") && x.Kind == r.Kind && x.Name == r.Name
		}) {
			return
		}
		refs = append(refs, r)
	}
	for _, envs := range views {
		for _, en := range envs {
			for _, row := range en.Values() {
				if d, ok := row.(*py.Dict[string, base.Value]); ok {
					for _, x := range d.Values() {
						take(x)
					}
				}
			}
		}
	}
	for _, v := range params.Values() {
		take(v)
	}
	return refs
}

// qAssumedRef – ссылка объекта «пустой базы» (q_assumed_refs).
func (e *Engine) qAssumedRef(r *base.Ref) {
	if e.qAssumedRefs == nil {
		e.qAssumedRefs = map[*base.Ref]bool{}
	}
	e.qAssumedRefs[r] = true
}

// qAssumedObjs – q_assumed_objs: допущения («пустая база»): таблица ссылочного объекта – только объекты, на которые
// ссылаются уже соединённые строки запроса и его параметры: заполненная ссылка в 1С указывает на объект в базе.
// Реквизиты объекта – пустые значения своих типов (допущение «Вид.Имя»), Ссылка – та же ссылка: в соединении объект
// совпадает со своей ссылкой и ни с какой другой (q_cmp). И предопределённые элементы, которые запрос привязывает по
// реквизиту (q_predef_rows): они есть в любой базе. Остальных объектов нет. Ссылку таблицы запрос привязывает к
// заполненному значению неизвестного типа (составной тип «заполнено») – строки неизвестны (nil).
func (e *Engine) qAssumedObjs(s QSrc, params *py.Dict[string, base.Value], st *base.State, views [][]qEnv,
	part QPart) *qRows {
	kind, name := s.Meta.Kind, s.Meta.Name
	if part != nil {
		if a, ok := e.qAnchors(s, part, params, st, views).Get("ссылка"); ok {
			for _, x := range a.vals {
				if sm, isSome := x.(*base.Some); isSome && sm.Kind == "any" {
					return nil // ссылка неизвестного типа (составной «заполнено»): объект этой таблицы или нет – неизвестно
				}
			}
		}
	}
	refType := qKindRef(kind) + "." + py.Lower(name)
	refs := e.qRefsOf(refType, params, st, views)
	ao := e.assumedObjMeta(kind, name)
	std := qAssumedStd(refType)
	out := &qRows{Cols: [][2]string{}, Rows: []any{}}
	for _, n := range base.ObjStd {
		out.Cols = append(out.Cols, [2]string{py.Lower(n), n})
	}
	for low, x := range ao.attrs.All() {
		out.Cols = append(out.Cols, [2]string{low, x.name})
	}
	newRow := func() *py.Dict[string, base.Value] {
		row := py.NewDict[string, base.Value]()
		for _, c := range out.Cols {
			row.Set(c[0], base.U)
		}
		for k, v := range std.All() {
			row.Set(k, v)
		}
		return row
	}
	if part != nil {
		for _, pr := range e.qPredefRows(s, kind, ao.meta, refType, part, params, st, views, refs) {
			// предопределённый элемент – в базе, а не допущение: реквизиты – начального заполнения, остальные – пустые
			row := newRow()
			for low, x := range ao.attrs.All() {
				var types []string
				if ao.meta != nil {
					if a, ok := ao.meta.Attrs.Get(x.name); ok && a != nil {
						types = a.Types
					}
				}
				row.Set(low, base.EmptyValue(types))
			}
			for k, v := range pr.vals.All() {
				row.Set(k, v)
			}
			row.Set("ссылка", pr.ref)
			row.Set("предопределенный", true)
			row.Set("имяпредопределенныхданных", pr.ref.Name)
			out.Rows = append(out.Rows, row)
		}
	}
	var own base.Value
	docState := st
	if e.extMovDoc != nil {
		docState = e.extMovDoc
	}
	if e.Movements && kind == e.Meta.Kind && py.Lower(name) == py.Lower(metaRtName(e.Meta)) {
		own, _ = docState.Obj.Get("ссылка")
	}
	withObj := false
	for _, r := range refs {
		if got := e.extBaseObjRow(r, out.Cols); got != nil {
			out.Rows = append(out.Rows, got) // (base.Ext) объект из данных базы: ext_base_rows.go
			continue
		}
		e.qAssumedRef(r)
		row := newRow()
		if or, isRef := own.(*base.Ref); isRef && (or == r && r.Born || extOwnBaseRef(or, r)) {
			// проводимый документ: в транзакции записи 1С читает записанное – его реквизиты (mov_own_rows), а не
			// объект «пустой базы»
			cp := *s
			cp.Meta = base.QMeta{Kind: kind, Name: name}
			if got := e.MovOwnRows(&cp, docState); got != nil && len(got.Rows) > 0 {
				for k, v := range got.Rows[0].All() {
					row.Set(k, v)
				}
				out.Rows = append(out.Rows, row)
				e.Impure++ // данные, записанные прогоном
				continue
			}
		}
		for low, x := range ao.attrs.All() {
			if x.v != base.U {
				row.Set(low, e.asDoc(x.v, st))
			}
		}
		over := e.choiceAttrs(r) // реквизиты, которые решил выбор пользователя (choice_bind), – не допущение
		for k, v := range over.All() {
			row.Set(k, v)
		}
		row.Set("ссылка", r)
		row.Set("предопределенный", r.Kind == "predef")
		if r.Kind == "predef" {
			row.Set("имяпредопределенныхданных", r.Name)
		} else {
			row.Set("имяпредопределенныхданных", "")
		}
		obj := ao
		if over.Len() > 0 {
			cp := *ao
			cp.attrs = py.NewDict[string, qAssumedAttr]()
			for a, x := range ao.attrs.All() {
				if !over.Has(a) {
					cp.attrs.Set(a, x)
				}
			}
			obj = &cp
		}
		row.Set("\x00obj", obj) // q_path: прочитанный реквизит – допущение
		withObj = true
		out.Rows = append(out.Rows, row)
	}
	if withObj {
		title := qSyn(ao.meta)
		if title == "" {
			title = source.Humanize(qMetaName(ao.meta, name))
		}
		e.AssumeNote(ao.full, "значение: объект базы", "есть, реквизиты пустые", title, false)
	} else if len(out.Rows) == 0 {
		e.AssumeLog = append(e.AssumeLog, "таблица:"+ao.full)
		e.extBaseAskTable(ao.full) // (base.Ext) таблица без записей – дочитать целиком
	}
	return out
}

// qPredefRow – предопределённый элемент «пустой базы» и постоянные его начального заполнения (q_predef_rows).
type qPredefRow struct {
	ref  *base.Ref
	vals *py.Dict[string, base.Value]
}

// qPredefConst – элемент начального заполнения и постоянные, которые ему ставит заполнение (predef_consts).
type qPredefConst struct {
	item string
	sets *py.Dict[string, base.Value]
}

// qPredefRows – q_predef_rows: «пустая база» (q_assumed_objs): предопределённые элементы объекта есть в любой базе,
// реквизиты им ставит начальное заполнение (соглашение БСП INITIAL_FILL). Запрос привязывает таблицу по реквизиту
// (q_anchors: соединение или отбор, не по ссылке) – элементы, у которых заполнение ставит каждый такой реквизит
// постоянным из значений привязки (без тех, что уже в refs).
func (e *Engine) qPredefRows(s QSrc, kind string, m *meta.Meta, refType string, part QPart,
	params *py.Dict[string, base.Value], st *base.State, views [][]qEnv, refs []*base.Ref) []qPredefRow {
	anchors := e.qAnchors(s, part, params, st, views)
	want := py.NewDict[string, []base.Value]()
	for f, a := range anchors.All() {
		if f != "ссылка" && (a.hows["join"] || a.hows["where"]) && len(a.vals) > 0 {
			want.Set(f, a.vals)
		}
	}
	if want.Len() == 0 {
		return nil
	}
	have := map[string]bool{}
	for _, r := range refs {
		if r.Kind == "predef" {
			have[r.Name] = true
		}
	}
	name := qMetaName(m, s.Meta.Name)
	var out []qPredefRow
	for _, pc := range e.predefConstsOf(kind, name) {
		if have[pc.item] {
			continue
		}
		fits := true
		for f, cands := range want.All() {
			sv, ok := pc.sets.Get(f)
			if !ok || !slices.ContainsFunc(cands, func(c base.Value) bool {
				_, isColl := c.(*base.Coll)
				return c != base.Blank && !isColl && qIsBool(e.Rt().Eq1C(sv, c), true)
			}) {
				fits = false
				break
			}
		}
		if !fits {
			continue
		}
		out = append(out, qPredefRow{&base.Ref{Kind: "predef", Type: refType, Name: pc.item}, pc.sets.Copy()})
		if len(out) >= base.RegMax {
			break
		}
	}
	return out
}

// predefConstsOf – predef_consts: предопределённые элементы объекта и постоянные, которые им ставит начальное
// заполнение (INITIAL_FILL: блок «X = <Элементы>.Добавить() ... X.ИмяПредопределенныхДанных = "Имя" ... X.Реквизит =
// <постоянное>»; постоянное – литерал, Перечисления.Имя.Значение, Справочники.Имя.Предопределенный) → [(имя в нижнем
// регистре, {реквизит в нижнем регистре: значение})]; процедуры нет – []. Раз на объект за прогон.
func (e *Engine) predefConstsOf(kind, name string) []qPredefConst {
	key := Key2{kind, py.Lower(name)}
	if got, ok := e.predefConsts[key]; ok {
		return got
	}
	if e.predefConsts == nil {
		e.predefConsts = map[Key2][]qPredefConst{}
	}
	e.predefConsts[key] = []qPredefConst{}
	ctx := e.Module("manager", kind, name)
	var proc *bsl.Proc
	if ctx != nil {
		proc, _ = ctx.Procs.Get(py.Lower(base.Get(base.InitialFill, "proc", "")))
	}
	if proc == nil {
		return e.predefConsts[key]
	}
	ast, perr := procAST(proc)
	if perr != nil || len(ast.Params) < 3 {
		return e.predefConsts[key]
	}
	rowsKey, nameKey := ast.Params[1].Key, py.Lower(base.Get(base.InitialFill, "key", ""))
	var adds []int
	for i, x := range ast.Body {
		if base.AddsRow(x, rowsKey) {
			adds = append(adds, i)
		}
	}
	out := []qPredefConst{}
	for j, a := range adds {
		b := len(ast.Body)
		if j+1 < len(adds) {
			b = adds[j+1]
		}
		var v0 string
		hasVar := false
		if n, ok := ast.Body[a].(*bsl.Set).Target.(*bsl.N); ok {
			v0, hasVar = n.Key, true
		}
		item, sets := "", py.NewDict[string, base.Value]()
		for _, x := range ast.Body[a+1 : b] {
			set, ok := x.(*bsl.Set)
			if !ok {
				continue
			}
			m, ok := set.Target.(*bsl.M)
			if !ok {
				continue
			}
			if n, ok := m.X.(*bsl.N); !ok || !hasVar || n.Key != v0 {
				continue
			}
			v := predefConst(set.Value)
			if sv, isStr := v.(string); m.Key == nameKey && isStr {
				item = py.Lower(sv)
			} else if v != base.Missing {
				sets.Set(m.Key, v)
			}
		}
		if item != "" {
			out = append(out, qPredefConst{item, sets})
		}
	}
	e.predefConsts[key] = out
	return out
}

// predefConst – _predef_const: выражение начального заполнения → постоянное: литерал, «Перечисления.Имя.Значение»
// (значение перечисления), «Справочники.Имя.Элемент» (предопределённый элемент); иначе base.Missing.
func predefConst(x bsl.Expr) base.Value {
	switch y := x.(type) {
	case *bsl.C:
		switch y.V.(type) {
		case string, bool, int64, float64, *big.Int:
			return y.V
		}
		return base.Missing
	case *bsl.M:
		if in, ok := y.X.(*bsl.M); ok {
			if n, ok := in.X.(*bsl.N); ok {
				kind := base.Get(base.MetaColl, n.Key, "")
				if p, ok := base.KindRef.Get(kind); ok {
					rk := "predef"
					if kind == "Enum" {
						rk = "enum"
					}
					return &base.Ref{Kind: rk, Type: p + "." + in.Key, Name: y.Key}
				}
			}
		}
	}
	return base.Missing
}

// qAssumedTable – q_assumed_table: ключ допущения «таблица базы без записей» (q_src): «таблица:Вид.Имя», у табличной
// части ссылочного объекта – «таблица:Справочник.Имя.ТЧ» (имена – как в конфигурации, если метаданные прочитаны).
func (e *Engine) qAssumedTable(s QSrc) string {
	kind, name, sub := s.Meta.Kind, s.Meta.Name, s.Meta.Sub
	if !base.ObjKinds[kind] || sub == "" {
		return "таблица:" + base.Get(base.RuKinds, kind, kind) + "." + name
	}
	ao := e.assumedObjMeta(kind, name)
	tn := sub
	if ao.meta != nil {
		for n := range ao.meta.TS.All() {
			if py.Lower(n) == py.Lower(sub) {
				tn = n
				break
			}
		}
	}
	return "таблица:" + ao.full + "." + tn
}

// qAssumedTs – q_assumed_ts: допущения («пустая база»): табличная часть ссылочного объекта, у которой аналитик задал
// строку (профиль: «Справочник.Имя.ТЧ» – «есть строка»), – по строке у каждого объекта базы, к которому её
// привязывает запрос («ТЧ.Ссылка = ...», q_anchors; без привязки – объекты, на которые ссылаются соединённые строки и
// параметры). Колонка, которую условие связывает со значением, – это значение (несколько значений – по строке на
// каждое), ссылка на объект без привязки – заполнена (объект базы), остальное – пустые значения своих типов. Не задано
// – nil: таблица без записей.
func (e *Engine) qAssumedTs(s QSrc, params *py.Dict[string, base.Value], st *base.State, part QPart,
	views [][]qEnv) *qRows {
	kind, name, sub := s.Meta.Kind, s.Meta.Name, s.Meta.Sub
	ao := e.assumedObjMeta(kind, name)
	var tn string
	var tsm *meta.TS
	if ao.meta != nil {
		for n, t := range ao.meta.TS.All() {
			if py.Lower(n) == py.Lower(sub) {
				tn, tsm = n, t
				break
			}
		}
	}
	if tsm == nil {
		return nil
	}
	anchors := e.qAnchors(s, part, params, st, views)
	if given, _ := e.AssumeSet[ao.full+"."+tn].(string); given != "есть строка" {
		return nil
	}
	refType := qKindRef(kind) + "." + py.Lower(qMetaName(ao.meta, name))
	var owners []*base.Ref
	if a, ok := anchors.Get("ссылка"); ok {
		for _, v := range a.vals {
			if r, isRef := v.(*base.Ref); isRef && r.Type == refType && r.Kind != "empty" && !r.New {
				owners = append(owners, r)
			}
		}
	} else {
		owners = e.qRefsOf(refType, params, st, views)
	}
	cols := tsm.Cols
	if cols == nil {
		cols = py.NewDict[string, *meta.Attr]()
	}
	out := &qRows{Cols: [][2]string{{"ссылка", "Ссылка"}, {"номерстроки", "НомерСтроки"}}, Rows: []any{}}
	for c := range cols.All() {
		out.Cols = append(out.Cols, [2]string{py.Lower(c), c})
	}
	var fixedKeys []string
	var fixedVals [][]base.Value
	free := py.NewDict[string, base.Value]()
	for c, a := range cols.All() {
		var vals []base.Value
		if an, ok := anchors.Get(py.Lower(c)); ok {
			for _, x := range an.vals {
				if _, isColl := x.(*base.Coll); x != base.Blank && !isColl {
					vals = append(vals, x)
				}
			}
		}
		if len(vals) > 0 {
			fixedKeys = append(fixedKeys, py.Lower(c))
			fixedVals = append(fixedVals, vals[:min(len(vals), base.RegMax)])
			continue
		}
		var types []string
		if a != nil {
			types = a.Types
		}
		v := base.EmptyValue(types)
		if r, isRef := v.(*base.Ref); isRef && r.Kind == "empty" {
			pref, _, _ := strings.Cut(r.Type, ".")
			if base.ObjKinds[base.Get(base.RefKind, pref, "")] {
				// ссылка на объект в строке, которую задал аналитик, – объект базы (его реквизиты – допущения)
				nr := &base.Ref{Kind: "filled", Type: r.Type}
				e.qAssumedRef(nr)
				v = nr
			}
		}
		free.Set(py.Lower(c), v)
	}
	for _, r := range owners {
		e.qAssumedRef(r)
		qProduct(fixedVals, base.RegMax, func(combo []base.Value) {
			row := py.NewDict[string, base.Value]()
			row.Set("ссылка", r)
			row.Set("номерстроки", int64(1))
			for k, v := range free.All() {
				row.Set(k, v)
			}
			for i, k := range fixedKeys {
				row.Set(k, combo[i])
			}
			out.Rows = append(out.Rows, row)
		})
	}
	syn := qSyn(ao.meta)
	if syn == "" {
		syn = source.Humanize(ao.full[strings.LastIndex(ao.full, ".")+1:])
	}
	tsyn := tsm.Synonym
	if tsyn == "" {
		tsyn = source.Humanize(tn)
	}
	e.AssumeNote(ao.full+"."+tn, "строки табличной части объекта базы", "есть строка", syn+": "+tsyn, true)
	return out
}

// assumedObjMeta – assumed_obj_meta: объект «пустой базы» вида kind и имени name: значение реквизита – пустое своего
// типа или из профиля («Справочник.Имя.Реквизит», как данные сценария). Один раз на прогон.
func (e *Engine) assumedObjMeta(kind, name string) *qAssumedObj {
	key := Key2{kind, py.Lower(name)}
	if got := e.qAssumed[key]; got != nil {
		return got
	}
	mo := e.MovMetaOf
	if mo == nil {
		mo = e.MetaOf
	}
	var m *meta.Meta
	if mo != nil {
		m = mo.Of(kind, e.MetaProper(kind, py.Lower(name), name))
	}
	got := &qAssumedObj{full: qObjName(kind, qMetaName(m, name)), meta: m, attrs: py.NewDict[string, qAssumedAttr]()}
	if m != nil {
		for n, a := range m.Attrs.All() {
			given, isStr := e.AssumeSet[got.full+"."+n].(string)
			var v base.Value
			switch doc := qAsDocRe.FullMatch(given); {
			case !isStr:
				v = base.EmptyValue(a.Types)
			case doc != nil:
				// «как в документе: Реквизит» – реквизит записываемого объекта (as_doc)
				low := py.Lower(doc.Group(1))
				v = &base.AsDoc{Key: base.Get(base.StdAlias, low, low), Name: doc.Group(1)}
			default:
				v = e.Convert(given, a.Types, got.full+"."+n)
			}
			got.attrs.Set(py.Lower(n), qAssumedAttr{n, v, isStr})
		}
	}
	if e.qAssumed == nil {
		e.qAssumed = map[Key2]*qAssumedObj{}
	}
	e.qAssumed[key] = got
	return got
}

// assumedRefAttr – assumed_ref_attr: реквизит через точку у заполненной ссылки в режиме допущений («пустая база»):
// объект есть (q_assumed_objs), значение – как у его строки в соединении: стандартный – по умолчанию, свой – пустой
// или из профиля. Вид объекта или реквизит неизвестны – U.
func (e *Engine) assumedRefAttr(v *base.Ref, attr string) base.Value {
	over := e.choiceAttrs(v)
	ak := base.Get(base.StdAlias, py.Lower(attr), py.Lower(attr))
	if x, ok := over.Get(ak); ok {
		return x
	}
	if x, ok := e.extBaseAttr(v, attr); ok {
		return x // (base.Ext) объект из данных базы: ext_base_rows.go
	}
	pref, low, _ := strings.Cut(v.Type, ".")
	kind, _ := base.RefKind.Get(pref)
	if !base.ObjKinds[kind] || low == "" {
		return base.U
	}
	ao := e.assumedObjMeta(kind, low)
	if a, ok := ao.attrs.Get(py.Lower(attr)); ok {
		e.qAssumedAttrNote(ao, a)
		return e.asDoc(a.v, e.qSt)
	}
	return base.Get(qAssumedStd(v.Type), py.Lower(attr), base.Value(base.U))
}

// qAsDocRe – значение профиля «как в документе: Реквизит» (assumed_obj_meta).
var qAsDocRe = pyre.MustCompile(`\s*как в документе\s*:\s*(\w+)\s*`, pyre.I)

// asDoc – as_doc: значение реквизита объекта «пустой базы» «как в документе» (AsDoc) – реквизит записываемого объекта
// пути st (тот же объект); прочее – как есть.
func (e *Engine) asDoc(v base.Value, st *base.State) base.Value {
	a, ok := v.(*base.AsDoc)
	if !ok {
		return v
	}
	if st == nil {
		return base.U
	}
	got, has := st.Obj.Get(a.Key)
	if !has {
		return base.U
	}
	if _, isSp := got.(*base.Sp); isSp {
		return base.U
	}
	return got
}

// choiceAttrs – choice_attrs: реквизиты заполненной ссылки, которые решил выбор пользователя в поле с параметрами
// выбора (choice_bind): {реквизит в нижнем регистре: значение}; нет – пусто.
func (e *Engine) choiceAttrs(v base.Value) *py.Dict[string, base.Value] {
	if r, ok := v.(*base.Ref); ok {
		if got := e.choiceBound[r]; got != nil {
			return got.vals
		}
	}
	return py.NewDict[string, base.Value]()
}

// qStdAttrs – _Q_STD_ATTRS: стандартные реквизиты и поля справочника и документа (q_no_attr).
var qStdAttrs = map[string]bool{"ссылка": true, "код": true, "наименование": true, "владелец": true, "родитель": true,
	"этогруппа": true, "пометкаудаления": true, "предопределенный": true, "имяпредопределенныхданных": true,
	"версияданных": true, "представление": true, "номер": true, "дата": true, "проведен": true, "моментвремени": true,
	"уникальныйидентификатор": true}

// qNoAttr – q_no_attr: у объекта ссылки v (справочник, документ) нет реквизита attr – ни своего, ни стандартного, ни
// табличной части: по метаданным. Метаданных нет – неизвестно (Ложь).
func (e *Engine) qNoAttr(v *base.Ref, attr string) bool {
	pref, low, _ := strings.Cut(v.Type, ".")
	kind := base.Get(base.RefKind, pref, "")
	if kind != "Catalog" && kind != "Document" || low == "" {
		return false
	}
	var m *meta.Meta
	if e.MetaOf != nil {
		m = e.metaRtOf(kind, e.MetaProper(kind, low, low))
	}
	if m == nil || m.Attrs.Len() == 0 {
		return false
	}
	a := base.Get(base.StdAlias, py.Lower(attr), py.Lower(attr))
	if qStdAttrs[a] {
		return false
	}
	for n := range m.Attrs.All() {
		if py.Lower(n) == a {
			return false
		}
	}
	for n := range m.TS.All() {
		if py.Lower(n) == a {
			return false
		}
	}
	return true
}

// qAssumedAttrNote – assume_note реквизита объекта «пустой базы».
func (e *Engine) qAssumedAttrNote(ao *qAssumedObj, a qAssumedAttr) {
	syn := qSyn(ao.meta)
	if syn == "" {
		syn = source.Humanize(ao.full[strings.LastIndex(ao.full, ".")+1:])
	}
	e.AssumeNote(ao.full+"."+a.name, "значение реквизита объекта базы", a.v, syn+": "+source.Humanize(a.name), a.given)
}

// qObjAttrRead – q_obj_attr_read: запрос прочитал реквизит объекта «пустой базы» (q_assumed_objs): допущение
// «Справочник.Имя.Реквизит» – его значение решает запрос; ключ – пункт профиля.
func (e *Engine) qObjAttrRead(row any, col string) {
	ao, _ := qGet(row, "\x00obj", nil).(*qAssumedObj)
	if ao == nil {
		return
	}
	if a, ok := ao.attrs.Get(col); ok {
		// заголовок – синоним объекта (у q_assumed_objs – meta.get("synonym") or "")
		syn := qSyn(ao.meta)
		if syn == "" {
			syn = source.Humanize(ao.full[strings.LastIndex(ao.full, ".")+1:])
		}
		e.AssumeNote(ao.full+"."+a.name, "значение реквизита объекта базы", a.v, syn+": "+source.Humanize(a.name),
			a.given)
	}
}

// alwaysFilled – always_filled: поле справочника, заполненного на каждый объект метаданных (ALWAYS_FILLED), в нижнем
// регистре | "" – None.
func (e *Engine) alwaysFilled(kind, name string) string {
	for obj, fld := range base.AlwaysFilled.All() {
		k, n, _ := strings.Cut(obj, ".")
		if base.Get(base.KindByName, py.Lower(k), "") == kind && py.Lower(n) == py.Lower(name) {
			return py.Lower(fld)
		}
	}
	return ""
}

// AlwaysInfo – always_info: данные записи набора примера по её ссылке (rec_info) | nil. Запись справочника,
// заполненного на каждый объект метаданных (ALWAYS_FILLED), которой в наборах этого прогона нет, – её ссылку сохранили
// база примера после создания (создание исполняется на копии наборов, base_isolate) или история, – появляется по
// имени ссылки (полное имя объекта метаданных, rec_demand): та же запись, что найдёт поиск по полному имени.
func (e *Engine) AlwaysInfo(ref *base.Ref) *Dict {
	info, _ := e.RecInfo.Get(qRefKey(ref))
	if info != nil || ref.Kind != "sample" || !e.Track {
		return info
	}
	pref, low, _ := strings.Cut(ref.Type, ".")
	kind, hasKind := base.RefKind.Get(pref)
	var m *meta.Meta
	if hasKind {
		m = e.metaRtOf(kind, e.MetaProper(kind, low, low))
	}
	always := ""
	if m != nil {
		always = e.alwaysFilled(kind, m.Name)
	}
	if always == "" || strings.Contains(ref.Name, "@") {
		return nil
	}
	parts := strings.Split(ref.Name, ".")
	t := base.Get(base.KindByName, parts[0], "")
	var value string
	if ps, isStr := ref.Pres.(string); isStr && py.Lower(ps) == ref.Name {
		value = ps // значение ключевого поля – как его искал код (представление ссылки)
	} else if t != "" && len(parts) > 1 {
		value = strings.Join(append([]string{base.Get(base.RuKinds, t, parts[0]), e.MetaProper(t, parts[1], parts[1])},
			parts[2:]...), ".")
	} else {
		return nil // не по имени (номер по порядку) – не такая запись
	}
	aname, title := always, ""
	for n, x := range m.Attrs.All() {
		if py.Lower(n) == always {
			aname, title = n, x.Synonym
			break
		}
	}
	if title == "" {
		title = source.Humanize(aname)
	}
	f := py.NewDict[string, base.Value]()
	f.Set(always, value)
	r := e.RecDemand(e.RecSet(kind, m.Name, nil), nil, f, e.DemandWhy(title, value, nil), nil)
	if r != nil && r.Name == ref.Name {
		info, _ = e.RecInfo.Get(qRefKey(ref))
		return info
	}
	return nil
}

// qObjFits – q_obj_fits: запись подходит к привязке: значения её полей – среди значений привязки (пусто – «не
// заполнено» отбора); неизвестное значение не отсекает – решат условия запроса.
func (e *Engine) qObjFits(row any, anchors qAnchors) bool {
	for f, a := range anchors.All() {
		if f == "ссылка" {
			continue
		}
		v := qGet(row, f, nil)
		if v == base.U {
			continue
		}
		hit := false
		for _, x := range a.vals {
			if x == base.Blank && base.QBlank(v) || x != base.Blank && qIsBool(e.Rt().Eq1C(v, x), true) {
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	return true
}

// qAnchorKey – ("blank",) if v is _BLANK else _q_key(v).
func qAnchorKey(v base.Value) any {
	if v == base.Blank {
		return qBlankKey{}
	}
	return base.QKey(v)
}

// qBlankKey – ключ ("blank",).
type qBlankKey struct{}

// qAnchors – q_anchors: привязка записей таблицы ссылочного объекта s (q_obj_rows) по условиям ГДЕ и ПО части запроса
// (и вложенных соединений) → {поле в нижнем регистре: ([значения], {откуда})}: «Т.Поле = Выражение» (в любую сторону),
// «Т.Поле В (...)», то же у «ВЫРАЗИТЬ(Т.Поле КАК Тип)»; выражение – параметр, литерал или поле другого источника части.
// Несколько условий на поле – общие значения.
func (e *Engine) qAnchors(s QSrc, part QPart, params *py.Dict[string, base.Value], st *base.State,
	views [][]qEnv) qAnchors {
	alias := s.Alias
	single := len(base.QFlat(part.From)) == 1
	out := py.NewDict[string, *qAnchor]()
	add := func(f string, vals []base.Value, how string) {
		var uniq []base.Value
		seen := map[any]bool{}
		for _, v := range vals {
			k := qAnchorKey(v)
			if v != base.U && v != base.NULL && !seen[k] {
				seen[k] = true
				uniq = append(uniq, v)
			}
		}
		if old, ok := out.Get(f); ok {
			keys := map[any]bool{}
			for _, v := range uniq {
				keys[qAnchorKey(v)] = true
			}
			var kept []base.Value
			for _, v := range old.vals {
				if keys[qAnchorKey(v)] {
					kept = append(kept, v)
				}
			}
			hows := map[string]bool{how: true}
			for h := range old.hows {
				hows[h] = true
			}
			out.Set(f, &qAnchor{kept, hows})
		} else {
			out.Set(f, &qAnchor{uniq, map[string]bool{how: true}})
		}
	}
	for _, c := range e.qConds(part) {
		if c[0] == "dcx" {
			f, _ := base.QField(c[1], alias, single)
			cmp, _ := c[2].(string)
			if f != "" && (cmp == "equal" || cmp == "inlist" || cmp == "inlistbyhierarchy" || cmp == "inhierarchy" ||
				cmp == "notfilled") {
				var vals []base.Value
				switch {
				case cmp == "notfilled":
					vals = []base.Value{base.Blank}
				default:
					if cc, ok := c[3].(*base.Coll); ok {
						vals = e.QList(cc, st)
					} else {
						vals = []base.Value{c[3]}
					}
				}
				add(f, vals, "ext")
			}
			continue
		}
		if c[0] == "in" && !c[3].(bool) {
			f, _ := base.QField(c[1], alias, single)
			items := c[2].(base.Tuple)
			if f != "" && !slices.ContainsFunc(items, func(it base.Value) bool { return base.QPaths(it)[alias] }) {
				vals := []base.Value{}
				ok := true
				for _, it := range items {
					got, has := e.qFreeVals(it, alias, part, params, st, views)
					if !has {
						ok = false
						break
					}
					vals = append(vals, got...)
				}
				if ok {
					add(f, vals, "where")
				}
			}
			continue
		}
		f, other := base.QOwn(c, alias, single)
		if f != "" {
			if got, has := e.qFreeVals(other, alias, part, params, st, views); has {
				how := "where"
				if len(base.QPaths(other)) > 0 {
					how = "join"
				}
				add(f, got, how)
			}
		}
	}
	return out
}

// qFreeVals – q_free_vals: значения выражения привязки (q_anchors): без полей источников – одно значение
// (параметр-список – его элементы); поле другого источника – значения его строк: уже соединённых (views), иначе строк
// известного источника части; не вычислить – ok false (None).
func (e *Engine) qFreeVals(x base.Value, alias string, part QPart, params *py.Dict[string, base.Value],
	st *base.State, views [][]qEnv) ([]base.Value, bool) {
	paths := base.QPaths(x)
	xt, _ := x.(base.Tuple)
	if len(paths) == 0 {
		v := e.qEval(xt, py.NewDict[string, any](), nil, params, st, nil)
		if v == base.U {
			return nil, false
		}
		if c, ok := v.(*base.Coll); ok {
			return e.QList(c, st), true
		}
		return []base.Value{v}, true
	}
	if len(paths) != 1 || paths[alias] {
		return nil, false
	}
	var other string
	for a := range paths {
		other = a
	}
	for _, envs := range views {
		if len(envs) > 0 && envs[0].Has(other) {
			scope := []base.QScope{{Alias: other, Cols: map[string]bool{}}}
			var out []base.Value
			for _, en := range envs {
				if r, _ := en.Get(other); r != nil {
					if v := e.qEval(xt, en, scope, params, st, nil); v != base.U {
						out = append(out, v)
					}
				}
			}
			return out, true
		}
	}
	var src QSrc
	for _, y := range base.QFlat(part.From) {
		if y.Alias == other && (y.Kind == "temp" || y.Kind == "param" || y.Kind == "sub") {
			src = y
			break
		}
	}
	if src == nil {
		return nil, false
	}
	got := e.qSrc(src, params, st, part, nil)
	if got == nil {
		return nil, false
	}
	cols := map[string]bool{}
	for _, c := range got.Cols {
		cols[c[0]] = true
	}
	scope := []base.QScope{{Alias: other, Cols: cols}}
	var out []base.Value
	for _, r := range got.Rows {
		en := py.NewDict[string, any]()
		en.Set(other, r)
		if v := e.qEval(xt, en, scope, params, st, nil); v != base.U {
			out = append(out, v)
		}
	}
	return out, true
}

// qHint – q_hint: типы, к которым запрос приводит поля записей объекта (ВЫРАЗИТЬ(Т.Поле КАК Тип) – в любом месте
// части), – для значения поля фактуры с составным типом (rec_default); первое приведение важнее.
func (e *Engine) qHint(part QPart, alias, refType string) {
	var walk func(y base.Value)
	walk = func(y base.Value) {
		t, ok := y.(base.Tuple)
		if !ok || len(t) == 0 {
			return
		}
		if t[0] == "cast" {
			if p, ok := t[1].(base.Tuple); ok && len(p) > 0 && p[0] == "path" {
				if pp := p[1].(base.Tuple); len(pp) == 2 && py.Lower(qStr(pp[0])) == alias {
					if ty := t[2].(base.Tuple); ty[0] == "ref" {
						k := Key2{refType, py.Lower(qStr(pp[1]))}
						if !e.QHints.Has(k) {
							e.QHints.Set(k, []string{"cfg:" + ty[1].(string) + "Ref." + ty[2].(string)})
						}
					}
				}
			}
		}
		for _, z := range t {
			if _, ok := z.(base.Tuple); ok {
				walk(z)
			} else if l, ok := z.(base.QCols); ok {
				walk(l.Tuple()) // walk(tuple(z))
			}
		}
	}
	for _, c := range part.Cols {
		walk(c)
	}
	walk(part.Where)
	for _, x := range base.QFlat(part.From) {
		walk(x.On)
	}
}

// qObjCols – колонки таблицы объекта: стандартные поля, реквизиты и табличные части (поле – вложенная таблица записи,
// q_ts_value).
func qObjCols(m *meta.Meta) [][2]string {
	var cols [][2]string
	for _, n := range base.ObjStd {
		cols = append(cols, [2]string{py.Lower(n), n})
	}
	for n := range m.Attrs.All() {
		cols = append(cols, [2]string{py.Lower(n), n})
	}
	for n := range m.TS.All() {
		cols = append(cols, [2]string{py.Lower(n), n})
	}
	return cols
}

// qObjRowsOf – [_ObjRow(self, r, base) ...], отобранные q_obj_fits (anchors nil – все).
func (e *Engine) qObjRowsOf(recs []qWholeRec, anchors qAnchors) []any {
	out := []any{}
	for _, w := range recs {
		r := base.NewObjRow(e.Base(), w.ref, w.base)
		if anchors == nil || e.qObjFits(r, anchors) {
			out = append(out, r)
		}
	}
	return out
}

// qObjRows – q_obj_rows: пример мастера: записи таблицы ссылочного объекта в запросе по строкам – по привязке
// (q_anchors): по ссылке – сами записи; по реквизиту – записи объекта с этим значением: заданные мастером или
// профилем, иначе фактура (q_fact); только отбор компоновки – только заданные. Табличная часть – строки привязанных
// записей (q_obj_ts). Привязки нет – записи таблицы в базе примера (q_whole), иначе nil (запрос как раньше).
func (e *Engine) qObjRows(s QSrc, params *py.Dict[string, base.Value], st *base.State, part QPart,
	views [][]qEnv) *qRows {
	kind, name, sub := s.Meta.Kind, s.Meta.Name, s.Meta.Sub
	m := e.qOf(kind, name)
	if m == nil || s.Meta.Args {
		return nil
	}
	if sub != "" {
		return e.qObjTs(s, m, params, st, part, views)
	}
	cols := qObjCols(m)
	if e.qNoneFit(s, part, params, st) {
		return &qRows{cols, []any{}}
	}
	anchors := e.qAnchors(s, part, params, st, views)
	own := py.NewDict[string, *qAnchor]() // не условия соединения
	for f, a := range anchors.All() {
		if a.qHow("where", "ext") {
			own.Set(f, a)
		}
	}
	var b *Dict
	if !own.Has("ссылка") {
		b = e.qBase(s, part, params, st)
	}
	if b != nil {
		// все записи таблицы – записи базы примера после создания (условия соединения отберёт сам запрос); их
		// реквизиты – служебно (base_attr)
		recs, _ := dictGet(b, "recs").(*Dict)
		order, _ := dictGet(b, "order").([]any)
		var ws []qWholeRec
		for _, k := range order {
			rec, _ := dictGet(recs, k.(string)).(*Dict)
			ws = append(ws, qWholeRec{dictGet(rec, "ref").(*base.Ref), true})
		}
		return &qRows{cols, e.qObjRowsOf(ws, own)}
	}
	if anchors.Len() == 0 {
		// без привязки – записи таблицы в базе примера, как в новой базе 1С (q_whole); условия отберёт запрос
		whole, ok := e.qWhole(s, true)
		if !ok {
			return nil
		}
		return &qRows{cols, e.qObjRowsOf(whole, nil)}
	}
	refType := qKindRef(kind) + "." + py.Lower(m.Name)
	e.qHint(part, s.Alias, refType)
	cols = qObjCols(m)
	var recs []*base.Ref
	if a, ok := anchors.Get("ссылка"); ok {
		type seenKey struct{ kind, name string }
		seen := map[seenKey]bool{}
		for _, v := range a.vals {
			if r, ok := v.(*base.Ref); ok && r.Type == refType && (r.Kind == "sample" || r.Kind == "predef") &&
				!seen[seenKey{r.Kind, r.Name}] {
				seen[seenKey{r.Kind, r.Name}] = true
				recs = append(recs, r)
			}
		}
	} else {
		obj := qObjName(kind, m.Name)
		ident := py.NewDict[string, []base.Value]()
		for f, a := range anchors.All() {
			if a.qHow("join", "where") && qAnySample(a.vals) {
				ident.Set(f, a.vals)
			}
		}
		given := e.RecData.Has(py.Lower(obj))
		var dem []*base.Ref
		hasDem := false
		if !given {
			dem, hasDem = e.qDemand(kind, m, anchors)
		}
		switch {
		case given:
			recs = slices.Clone(qRefs(dictGet(e.RecSet(kind, m.Name, nil), "order")))
		case hasDem:
			recs = dem
		case ident.Len() > 0 && e.QRel:
			recs = e.qFact(kind, m, refType, obj, ident, anchors)
		default:
			if whole, ok := e.qWhole(s, true); ok {
				// по значению реквизита – среди записей таблицы в базе примера (q_whole; фактуры – в их числе)
				return &qRows{cols, e.qObjRowsOf(whole, anchors)}
			}
			recs = e.qKnownOf(s) // по значению реквизита – среди записей примера (фактуры)
		}
	}
	ws := make([]qWholeRec, len(recs))
	for i, r := range recs {
		ws[i] = qWholeRec{r, false}
	}
	return &qRows{cols, e.qObjRowsOf(ws, anchors)}
}

// qDemand – q_demand: пример мастера: таблица объекта с владельцем в запросе по строкам, привязанная к записи
// примера-владельцу («Т.Владелец = &В»), – записи набора владельца по требованию кода (rec_set, rs["demand"]). Запрос
// ищет записи владельца по значению поля и ни одна не подходит – запись верхнего уровня с первым значением каждого
// такого условия (rec_demand); запрос по родителю записей не создаёт; только владелец – перебор записей набора. →
// [ссылки набора] (отберёт q_obj_fits) | ok false – не набор по требованию.
func (e *Engine) qDemand(kind string, m *meta.Meta, anchors qAnchors) ([]*base.Ref, bool) {
	var own []*base.Ref
	if a, ok := anchors.Get("владелец"); ok {
		for _, v := range a.vals {
			if r, ok := v.(*base.Ref); ok && r.Kind == "sample" {
				own = append(own, r)
			}
		}
	}
	always := e.alwaysFilled(kind, m.Name)
	if anchors.Has("ссылка") || !(len(own) == 1 && len(m.Owners) > 0 || always != "" && anchors.Has(always)) {
		return nil, false
	}
	var owner base.Value
	if len(own) > 0 {
		owner = own[0]
	}
	rs := e.RecSet(kind, m.Name, owner)
	if !truthy(dictGet(rs, "demand")) {
		return nil, false
	}
	recs := slices.Clone(qRefs(dictGet(rs, "order")))
	type attr struct {
		name string
		a    *meta.Attr
	}
	attrs := map[string]attr{}
	for n, a := range m.Attrs.All() {
		attrs[py.Lower(n)] = attr{n, a}
	}
	want := py.NewDict[string, base.Value]()
	for f, a := range anchors.All() {
		if _, ok := attrs[f]; ok && a.hows["where"] && len(a.vals) > 0 && a.vals[0] != base.Blank {
			if _, isColl := a.vals[0].(*base.Coll); !isColl {
				want.Set(f, a.vals[0])
			}
		}
	}
	if want.Len() == 0 {
		rs.Set("read_all", true) // перебор записей набора: появится запись позже – прочитанное устареет
		for _, r := range recs {
			e.qInfo(r).Set("seen", true) // запись по умолчанию код получил перебором
		}
	}
	if want.Len() == 0 || anchors.Has("родитель") || !(e.QRel || always != "" && want.Has(always)) {
		return recs, true
	}
	synOr := func(f string) string {
		if s := attrs[f].a.Synonym; s != "" {
			return s
		}
		return source.Humanize(attrs[f].name)
	}
	if always != "" && want.Has(always) {
		// заполнен на каждый объект: запись на каждое искомое значение
		have := map[any]bool{}
		for _, r := range recs {
			have[base.QKey(e.SampleAttr(r, always, always))] = true
		}
		var vals []base.Value
		if a, ok := anchors.Get(always); ok {
			vals = a.vals
		}
		for _, v := range vals {
			if _, isColl := v.(*base.Coll); v != base.Blank && !isColl && v != base.U && !have[base.QKey(v)] {
				have[base.QKey(v)] = true
				f := py.NewDict[string, base.Value]()
				f.Set(always, v)
				if r := e.RecDemand(rs, nil, f, e.DemandWhy(synOr(always), v, nil), nil); r != nil &&
					!slices.ContainsFunc(recs, func(x *base.Ref) bool { return base.Eq(x, r) }) {
					recs = append(recs, r)
				}
			}
		}
		return recs, true
	}
	for _, r := range recs {
		if e.qObjFits(base.NewObjRow(e.Base(), r, false), anchors) {
			return recs, true
		}
	}
	f0 := want.Keys()[0]
	w0, _ := want.Get(f0)
	if len(own) == 0 { // own[0] Python: поле «на каждый объект» в привязке без значения «где», владельца нет
		py.Throw("IndexError", "list index out of range")
	}
	why := e.DemandWhy(synOr(f0), w0, own[0])
	wanted := py.NewDict[string, []base.Value]()
	for _, f := range want.Keys() {
		var xs []base.Value
		if a, ok := anchors.Get(f); ok {
			for _, x := range a.vals {
				if _, isColl := x.(*base.Coll); x != base.Blank && !isColl && x != base.U {
					xs = append(xs, x)
				}
			}
		}
		wanted.Set(f, xs)
	}
	return append(recs, e.DemandTop(rs, want, wanted, why)...), true
}

// qFactKey – ключ fact_recs: (тип ссылки, ((поле, _q_key(значение)), ...)); неизвестное значение – ключа нет (в Python
// – свой object(): запись не находится никогда).
func qFactKey(refType string, names []string, combo []base.Value) (Key2, bool) {
	var sb strings.Builder
	for i, f := range names {
		k := base.QKey(combo[i])
		if qKeyUnknown(k) {
			return Key2{}, false
		}
		sb.WriteString(strconv.Quote(f))
		sb.WriteByte(0)
		sb.WriteString(qKeyText(k))
		sb.WriteByte(0)
	}
	return Key2{refType, sb.String()}, true
}

// qFact – q_fact: фактура (пример мастера): записи объекта, привязанные к записям примера значением реквизита, которых
// нет ни в профиле, ни у мастера, – одна запись на сочетание значений привязки (не больше REG_MAX); значения других
// полей привязки – первое из допустимых, остальные поля – при чтении (rec_default). Запись – с идентичностью, как у
// набора записей примера (rec_info).
func (e *Engine) qFact(kind string, m *meta.Meta, refType, obj string, ident *py.Dict[string, []base.Value],
	anchors qAnchors) []*base.Ref {
	sk := qSetKey(refType, qOwnerFact)
	rs, ok := e.RecSets.Get(sk)
	if !ok {
		rs = NewDict("order", []*base.Ref{}, "kids", py.NewDict[string, []*base.Ref](), "obj", obj, "kind", kind,
			"name", m.Name, "fact", true)
		kids := dictGet(rs, "kids").(*py.Dict[string, []*base.Ref])
		kids.Set("", []*base.Ref{})
		e.RecSets.Set(sk, rs)
	}
	title, ok := e.qSamples().ObjectTitle("cfg:" + kind + "Ref." + m.Name)
	if !ok || title == "" {
		title = source.Humanize(m.Name)
	}
	names := ident.Keys()
	lists := make([][]base.Value, len(names))
	for i, f := range names {
		lists[i], _ = ident.Get(f)
	}
	var out []*base.Ref
	qProduct(lists, base.RegMax, func(combo []base.Value) {
		key, known := qFactKey(refType, names, combo)
		var r *base.Ref
		if known {
			r, _ = e.FactRecs[key].(*base.Ref)
		}
		if r == nil {
			order := qRefs(dictGet(rs, "order"))
			n := len(order) + 1
			path := strconv.Itoa(n)
			for _, v := range combo {
				if a0, ok := v.(*base.Ref); ok && a0.Kind == "sample" {
					_, t, _ := strings.Cut(a0.Type, ".")
					path = strconv.Itoa(n) + "@" + t + "." + a0.Name
					break
				}
			}
			r = &base.Ref{Kind: "sample", Type: refType, Name: path, Pres: title + " " + strconv.Itoa(n)}
			fix := NewDict()
			for i, f := range names {
				fix.Set(f, combo[i])
			}
			for f, a := range anchors.All() {
				if !fix.Has(f) && f != "ссылка" && len(a.vals) > 0 {
					fix.Set(f, a.vals[0])
				}
			}
			e.RecInfo.Set(qRefKey(r), NewDict("path", path, "k", n, "owner", nil, "parent",
				&base.Ref{Kind: "empty", Type: refType}, "data", NewDict(), "obj", obj, "fix", fix))
			if known {
				e.FactRecs[key] = r
			}
			rs.Set("order", append(order, r))
			kids := dictGet(rs, "kids").(*py.Dict[string, []*base.Ref])
			top, _ := kids.Get("")
			kids.Set("", append(top, r))
		}
		out = append(out, r)
	})
	return out
}

// qProduct – itertools.islice(itertools.product(*lists), limit): сочетания по порядку (последний список – быстрее
// всех), не больше limit.
func qProduct(lists [][]base.Value, limit int, f func(combo []base.Value)) {
	for _, l := range lists {
		if len(l) == 0 {
			return
		}
	}
	idx := make([]int, len(lists))
	for n := 0; n < limit; n++ {
		combo := make([]base.Value, len(lists))
		for i, l := range lists {
			combo[i] = l[idx[i]]
		}
		f(combo)
		i := len(lists) - 1
		for ; i >= 0; i-- {
			idx[i]++
			if idx[i] < len(lists[i]) {
				break
			}
			idx[i] = 0
		}
		if i < 0 {
			return
		}
	}
}

// qTsOf – табличная часть объекта по имени в нижнем регистре: (имя, метаданные) | nil.
func qTsOf(m *meta.Meta, low string) (string, *meta.TS) {
	for n, t := range m.TS.All() {
		if py.Lower(n) == low {
			return n, t
		}
	}
	return "", nil
}

// qTsRow – {"ссылка": r, "номерстроки": i, **{колонка: row.get(колонка)}}.
func qTsRow(r *base.Ref, i int, cols *py.Dict[string, *meta.Attr], get func(low string) base.Value) *py.Dict[string, base.Value] {
	row := py.NewDict[string, base.Value]()
	row.Set("ссылка", r)
	row.Set("номерстроки", int64(i))
	for c := range cols.All() {
		row.Set(py.Lower(c), get(py.Lower(c)))
	}
	return row
}

// qDictRow – row.get(k) у строки данных (dict).
func qDictRow(row any) func(low string) base.Value {
	return func(low string) base.Value {
		d, _ := row.(*Dict)
		v, _ := d.Get(low)
		return v
	}
}

// qTsCols – [("ссылка", "Ссылка"), ("номерстроки", "НомерСтроки")] + колонки табличной части.
func qTsCols(cols *py.Dict[string, *meta.Attr]) [][2]string {
	out := [][2]string{{"ссылка", "Ссылка"}, {"номерстроки", "НомерСтроки"}}
	for n := range cols.All() {
		out = append(out, [2]string{py.Lower(n), n})
	}
	return out
}

// qDataTs – next((x for n, x in (info["data"].get("ts") or {}).items() if str(n).lower() == ts), None) or [].
func qDataTs(info *Dict, ts string) []any {
	data, _ := dictGet(info, "data").(*Dict)
	tss, _ := dictGet(data, "ts").(*Dict)
	if tss == nil {
		return nil
	}
	for n, x := range tss.All() {
		if py.Lower(n) == ts {
			l, _ := x.([]any)
			return l
		}
	}
	return nil
}

// qObjTs – q_obj_ts: табличная часть ссылочного объекта в запросе по строкам: строки записей, к которым её привязывает
// условие «ТЧ.Ссылка = ...» (q_anchors), – из данных записи (заданной мастером или профилем; у фактуры строк нет); у
// других записей строки неизвестны – nil.
func (e *Engine) qObjTs(s QSrc, m *meta.Meta, params *py.Dict[string, base.Value], st *base.State, part QPart,
	views [][]qEnv) *qRows {
	anchors := e.qAnchors(s, part, params, st, views)
	refs, hasRefs := anchors.Get("ссылка")
	tname, tsm := qTsOf(m, py.Lower(s.Meta.Sub))
	if !hasRefs && tsm != nil {
		return e.qTsDemand(s, m, tname, tsm, anchors)
	}
	if !hasRefs || tsm == nil {
		return nil
	}
	cols := tsm.Cols
	if cols == nil {
		cols = py.NewDict[string, *meta.Attr]()
	}
	out := []any{}
	for _, v := range refs.vals {
		r, isRef := v.(*base.Ref)
		if isRef && r.Kind == "empty" && e.BaseLive() {
			continue // записи с пустой ссылкой нет – строк нет
		}
		var info *Dict
		if isRef {
			info, _ = e.RecInfo.Get(qRefKey(r))
		}
		if info == nil && isRef && r.Kind == "predef" {
			// предопределённый элемент: строки – из начального заполнения (predef_fill)
			fill := e.PredefFill(s.Meta.Kind, m.Name, r.Name)
			var rows []*py.Dict[string, base.Value]
			has := false
			if fill != nil {
				var x base.Value
				x, has = fill.Get(py.Lower(tname))
				rows, _ = x.([]*py.Dict[string, base.Value])
				if x == nil {
					has = false
				}
			}
			if !has {
				return nil
			}
			for i, row := range rows {
				out = append(out, qTsRow(r, i+1, cols, func(low string) base.Value { v, _ := row.Get(low); return v }))
			}
			continue
		}
		if info == nil {
			return nil
		}
		if dts, ok := dictGet(info, "dem_ts").(*Dict); ok && dts != nil {
			// запись по требованию кода (q_ts_demand): строки, которые искал код
			rows, _ := dictGet(dts, py.Lower(tname)).([]any)
			for i, row := range rows {
				out = append(out, qTsRow(r, i+1, cols, qDictRow(row)))
			}
			continue
		}
		for i, row := range qDataTs(info, py.Lower(tname)) {
			d, _ := row.(*Dict)
			if d == nil {
				d = NewDict()
			}
			full := py.NewDict[string, base.Value]()
			full.Set("ссылка", r)
			full.Set("номерстроки", int64(i+1))
			for k, v := range e.TsRowValues(d, cols, r, py.Lower(tname)+"#"+strconv.Itoa(i+1)).All() {
				full.Set(k, v)
			}
			out = append(out, full)
		}
	}
	return &qRows{qTsCols(cols), out}
}

// qTsDemand – q_ts_demand: пример мастера: табличная часть объекта без владельца, которую часть запроса ищет по
// колонке («ТЧ.Колонка = поле известной строки / параметр» – запись примера), – строки записей набора по требованию
// кода (rec_set без владельца): нет записи со строкой с этими значениями – запись по требованию (rec_demand) с такой
// строкой табличной части. → ([(колонка, имя)], [строка]) | nil – не такая привязка.
func (e *Engine) qTsDemand(s QSrc, m *meta.Meta, tname string, tsm *meta.TS, anchors qAnchors) *qRows {
	kind := s.Meta.Kind
	obj := qObjName(kind, m.Name)
	if e.RecData.Has(py.Lower(obj)) || len(m.Owners) > 0 || !base.KindRef.Has(kind) {
		return nil
	}
	cols := tsm.Cols
	if cols == nil {
		cols = py.NewDict[string, *meta.Attr]()
	}
	low := map[string]string{}
	for c := range cols.All() {
		low[py.Lower(c)] = c
	}
	want := py.NewDict[string, []base.Value]()
	for f, a := range anchors.All() {
		if _, ok := low[f]; ok && a.qHow("join", "where") {
			var vals []base.Value
			for _, v := range a.vals {
				if r, ok := v.(*base.Ref); ok && r.Kind == "sample" {
					vals = append(vals, v)
				}
			}
			if len(vals) > 0 {
				want.Set(f, vals)
			}
		}
	}
	if want.Len() == 0 {
		return nil
	}
	rs := e.RecSet(kind, m.Name, nil)
	if !truthy(dictGet(rs, "demand")) {
		return nil
	}
	ts := py.Lower(tname)
	rd, ok := e.SetReads.Get(obj)
	if !ok {
		rd = NewDict("fields", NewDict(), "ts", NewDict())
		e.SetReads.Set(obj, rd)
	}
	if rts := dictGet(rd, "ts").(*Dict); !rts.Has(tname) {
		rts.Set(tname, cols)
	}
	rowsOf := func(r *base.Ref) []*Dict {
		info := e.qInfo(r)
		if dts, ok := dictGet(info, "dem_ts").(*Dict); ok && dts != nil {
			rows, _ := dictGet(dts, ts).([]any)
			out := make([]*Dict, 0, len(rows))
			for _, x := range rows {
				d, _ := x.(*Dict)
				out = append(out, d)
			}
			return out
		}
		var out []*Dict
		for i, x := range qDataTs(info, ts) {
			d, _ := x.(*Dict)
			if d == nil {
				d = NewDict()
			}
			out = append(out, e.TsRowValues(d, cols, r, ts+"#"+strconv.Itoa(i+1)))
		}
		return out
	}
	names := want.Keys()
	lists := make([][]base.Value, len(names))
	for i, f := range names {
		lists[i], _ = want.Get(f)
	}
	qProduct(lists, base.RegMax, func(combo []base.Value) {
		for _, r := range qRefs(dictGet(rs, "order")) {
			for _, row := range rowsOf(r) {
				all := true
				for i, f := range names {
					v, _ := row.Get(f)
					if !qIsBool(e.Rt().Eq1C(v, combo[i]), true) {
						all = false
						break
					}
				}
				if all {
					return
				}
			}
		}
		f0 := names[0]
		syn := ""
		if a, ok := cols.Get(low[f0]); ok && a != nil {
			syn = a.Synonym
		}
		if syn == "" {
			syn = source.Humanize(low[f0])
		}
		why := e.DemandWhy(syn, combo[0], nil)
		tsyn := ""
		if t, ok := m.TS.Get(tname); ok {
			tsyn = t.Synonym
		}
		if tsyn == "" {
			tsyn = source.Humanize(tname)
		}
		why.Set("need", tsyn+": "+dictGet(why, "need").(string))
		if r := e.RecDemand(rs, nil, py.NewDict[string, base.Value](), why, nil); r != nil {
			need := NewDict()
			for i, f := range names {
				need.Set(f, combo[i])
			}
			e.qInfo(r).Set("dem_ts", NewDict(ts, []any{need}))
		}
	})
	out := []any{}
	for _, r := range qRefs(dictGet(rs, "order")) {
		for i, row := range rowsOf(r) {
			out = append(out, qTsRow(r, i+1, cols, qDictRow(row)))
		}
	}
	return &qRows{qTsCols(cols), out}
}

// qStr – str(x) Python для значений раздела: строка – как есть, None – «None», число и булево – py.Str.
func qStr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return "None"
	}
	return py.Str(v)
}
