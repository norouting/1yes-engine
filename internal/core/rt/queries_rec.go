// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/queries.py: наборы записей примера, записи по требованию, предопределённые (rec_set ...
// predef_items)
package rt

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/dcsresult"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// qPredefTreeFn – sample["predef_tree"](вид, имя) → [{"name", "title", "folder", "parent"}] (холст).
type qPredefTreeFn = func(kind, name string) []*Dict

// qEditOwnerFn – sample["edit_owner"](вид, имя, значения владельца, план, «Вид.Объект», текущие записи) → {"records",
// "notes"} | nil (холст: сеанс редактора набора).
type qEditOwnerFn = func(kind, name string, values func() *Dict, plan *Dict, obj string, current []any) *Dict

// qOwnerFact – владелец набора фактур (rec_sets[(тип, "fact")]).
var qOwnerFact = &base.Ref{Kind: "\x00fact"}

// qSetKey – ключ rec_sets: (тип ссылки, (тип, имя) владельца | None | "fact").
func qSetKey(refType string, own *base.Ref) RecSetKey {
	switch {
	case own == nil:
		return RecSetKey{refType, ""}
	case own == qOwnerFact:
		return RecSetKey{refType, "fact"}
	}
	return RecSetKey{refType, "ref\x00" + own.Type + "\x00" + own.Name}
}

// qOrder – rs["order"].
func qOrder(rs *Dict) []*base.Ref { return qRefs(dictGet(rs, "order")) }

// qKids – rs["kids"].
func qKids(rs *Dict) *py.Dict[string, []*base.Ref] {
	k, _ := dictGet(rs, "kids").(*py.Dict[string, []*base.Ref])
	return k
}

// qUsed – rs.setdefault("used", {}).
func qUsed(rs *Dict) *py.Dict[string, int] {
	u, _ := dictGet(rs, "used").(*py.Dict[string, int])
	if u == nil {
		u = py.NewDict[string, int]()
		rs.Set("used", u)
	}
	return u
}

// qOwnerOf – rs["owner"]: ссылка примера | nil.
func qOwnerOf(rs *Dict) *base.Ref {
	r, _ := dictGet(rs, "owner").(*base.Ref)
	return r
}

// qOrNil – ссылка или None (без типизированного nil в словаре).
func qOrNil(r *base.Ref) any {
	if r == nil {
		return nil
	}
	return r
}

// qSamples – self.samples(): примерные значения (dcsresult.Samples).
func (e *Engine) qSamples() *dcsresult.Samples { return e.Samples() }

// qNumber – _norm(self.samples().number(key, n, формат)): число примера (number – статический метод Samples).
func (e *Engine) qNumber(key string, n int64, f string) base.Value {
	return base.Norm(dcsresult.Number(key, n, f))
}

// qTitleOf – self.samples().object_title(t) or humanize(proper).
func (e *Engine) qTitleOf(t, proper string) string {
	if s, ok := e.qSamples().ObjectTitle(t); ok && s != "" {
		return s
	}
	return source.Humanize(proper)
}

// qTruthyStr – значение – непустая строка после strip.
func qTruthyStr(v any) bool {
	s, ok := v.(string)
	return ok && py.Strip(s) != ""
}

// recSet – тело RecSet (rec_set).
func (e *Engine) recSet(kind, name string, owner base.Value) *Dict {
	var own *base.Ref
	if r, ok := owner.(*base.Ref); ok && r.Kind == "sample" {
		own = r
	}
	refType := qKindRef(kind) + "." + py.Lower(name)
	key := qSetKey(refType, own)
	if rs, _ := e.RecSets.Get(key); rs != nil {
		return rs
	}
	m := e.qOf(kind, e.MetaProper(kind, py.Lower(name), name))
	proper := qMetaName(m, name)
	obj := qObjName(kind, proper)
	title := e.qTitleOf("cfg:"+kind+"Ref."+proper, proper)
	suffix := ""
	if own != nil {
		_, t, _ := strings.Cut(own.Type, ".")
		suffix = "@" + t + "." + own.Name
	}
	kids := py.NewDict[string, []*base.Ref]()
	rs := NewDict("order", []*base.Ref{}, "kids", kids, "obj", obj, "kind", kind, "name", proper,
		"owner", qOrNil(own), "suffix", suffix, "ref_type", refType)
	e.RecSets.Set(key, rs)
	data, given := e.RecData.Get(py.Lower(obj))
	rs.Set("demand", !given)
	always := e.alwaysFilled(kind, proper)
	var seeds []any
	hasSeeds := false
	if !given {
		seeds, hasSeeds = e.Demand.Get(py.Lower(obj))
		// снимок записей по требованию из прошлого прогона (пустой – записей нет: форма владельца, в которой аналитик
		// их ещё не создал); нет снимка – запись по умолчанию (первые значения), пока код в наборе ничего не искал
		// (справочник, который библиотека заполняет сама, – без неё)
		switch {
		case hasSeeds:
			data = seeds
		case always != "":
			data = []any{}
		default:
			data = []any{NewDict()}
		}
	}
	seeded := hasSeeds && len(seeds) > 0
	hier := m != nil && m.Hierarchical
	var grow func(items []any, path string, parent *base.Ref)
	grow = func(items []any, path string, parent *base.Ref) {
		kids.Set(path, []*base.Ref{})
		qUsed(rs).Set(path, len(items)) // номера путей (rec_demand – следующие)
		for i, x := range items {
			it, _ := x.(*Dict)
			if it == nil {
				it = NewDict()
			}
			p := strconv.Itoa(i + 1)
			if path != "" {
				p = path + "." + p
			}
			if seeded && always != "" && path == "" {
				if dem, _ := dictGet(it, "dem").(*Dict); dem != nil {
					if key, isStr := dictGet(dem, always).(string); isStr && key != "" {
						p = py.Lower(key) // справочник, заполненный на каждый объект метаданных: имя – полное имя
					}
				}
			}
			fields := py.NewDict[string, any]()
			if fd, _ := dictGet(it, "fields").(*Dict); fd != nil {
				for k, v := range fd.All() {
					fields.Set(py.Lower(k), v)
				}
			}
			var pres any
			if seeded {
				pres = dictGet(it, "pres")
			} else {
				for _, f := range []string{"наименование", "description"} {
					if v, _ := fields.Get(f); qTruthyStr(v) {
						pres = v
						break
					}
				}
			}
			if !truthy(pres) {
				pres = title + " " + p
			}
			r := &base.Ref{Kind: "sample", Type: refType, Name: p + suffix, Pres: pres}
			rs.Set("order", append(qOrder(rs), r))
			top, _ := kids.Get(path)
			kids.Set(path, append(top, r))
			info := NewDict("path", p, "k", len(qOrder(rs)), "owner", qOrNil(own), "parent", parent, "data", it,
				"obj", obj, "rs", rs)
			e.RecInfo.Set(qRefKey(r), info)
			if seeded {
				// запись по требованию из прошлого прогона: то, что искал код, и строки табличных частей
				dem := NewDict()
				if d, _ := dictGet(it, "dem").(*Dict); d != nil {
					dem = d.Copy()
				}
				why, _ := dictGet(it, "why").([]any)
				info.Set("data", NewDict())
				info.Set("dem", dem)
				info.Set("why", slices.Clone(why))
				if dts, _ := dictGet(it, "dem_ts").(*Dict); dts != nil && dts.Len() > 0 {
					info.Set("dem_ts", dts.Copy())
				}
			} else if truthy(dictGet(rs, "demand")) {
				info.Set("default", true)
			}
			for fld, val := range fields.All() {
				e.SrcAnswers.Set(py.Lower(obj)+"."+fld+"#"+p, val) // поле записи – как ответ по записи
			}
			var sub []any
			if hier || seeded {
				sub, _ = dictGet(it, "kids").([]any)
			}
			grow(sub, p, r)
		}
	}
	grow(data, "", &base.Ref{Kind: "empty", Type: refType})
	return rs
}

// recDemand – тело RecDemand (rec_demand).
func (e *Engine) recDemand(rs *Dict, parent base.Value, fields *py.Dict[string, base.Value], why *Dict,
	pres base.Value) *base.Ref {
	// справочник, заполненный на каждый объект метаданных (ALWAYS_FILLED): имя записи – значение ключевого поля
	// (полное имя) в нижнем регистре; такая запись есть – она же, предела нет
	named := ""
	if parent == nil {
		if always := e.alwaysFilled(dictGet(rs, "kind").(string), dictGet(rs, "name").(string)); always != "" {
			if v, ok := fields.Get(always); ok {
				if sv, isStr := v.(string); isStr && sv != "" {
					named = py.Lower(sv)
				}
			}
		}
	}
	if named != "" && truthy(dictGet(rs, "demand")) {
		for _, x := range qOrder(rs) {
			if x.Name == named {
				return x
			}
		}
	}
	if !truthy(dictGet(rs, "demand")) || len(qOrder(rs)) >= base.DemandMax && named == "" {
		return nil
	}
	kids := qKids(rs)
	var dflt []*base.Ref
	for _, x := range qOrder(rs) {
		if truthy(dictGet(e.qInfo(x), "default")) {
			dflt = append(dflt, x)
		}
	}
	if len(dflt) > 0 {
		// запись по умолчанию уступает место найденным: видел её код – прогон надо повторить без неё
		if slices.ContainsFunc(dflt, func(x *base.Ref) bool { return truthy(dictGet(e.qInfo(x), "seen")) }) {
			e.DemandStale++
		}
		keep := func(xs []*base.Ref) []*base.Ref {
			out := []*base.Ref{}
			for _, x := range xs {
				if !slices.ContainsFunc(dflt, func(d *base.Ref) bool { return base.Eq(d, x) }) {
					out = append(out, x)
				}
			}
			return out
		}
		rs.Set("order", keep(qOrder(rs)))
		for _, k := range kids.Keys() {
			v, _ := kids.Get(k)
			kids.Set(k, keep(v))
		}
	}
	var pinfo *Dict
	if r, ok := parent.(*base.Ref); ok {
		pinfo, _ = e.RecInfo.Get(qRefKey(r))
	}
	ppath := ""
	if pinfo != nil {
		ppath = dictGet(pinfo, "path").(string)
	}
	top, ok := kids.Get(ppath)
	if !ok {
		top = []*base.Ref{}
		kids.Set(ppath, top)
	}
	p := named
	if named == "" {
		// номер – после всех, что были (запись по умолчанию ушла, её ссылка у кода осталась – путь не повторяем)
		used := qUsed(rs)
		u, _ := used.Get(ppath)
		n := max(len(top), u) + 1
		used.Set(ppath, n)
		p = strconv.Itoa(n)
		if ppath != "" {
			p = ppath + "." + p
		}
	}
	if !truthy(pres) && fields.Len() > 0 {
		if first := fields.Values()[0]; first != nil {
			pres = e.DemandTitle(first)
		}
	}
	name := dictGet(rs, "name").(string)
	if !truthy(pres) {
		pres = source.Humanize(name) + " " + p
	}
	refType := dictGet(rs, "ref_type").(string)
	r := &base.Ref{Kind: "sample", Type: refType, Name: p + dictGet(rs, "suffix").(string), Pres: pres}
	rs.Set("order", append(qOrder(rs), r))
	kids.Set(ppath, append(top, r))
	kids.Set(p, []*base.Ref{})
	var par any = &base.Ref{Kind: "empty", Type: refType}
	if pinfo != nil {
		par = parent
	}
	e.RecInfo.Set(qRefKey(r), NewDict("path", p, "k", len(qOrder(rs)), "owner", dictGet(rs, "owner"), "parent", par,
		"data", NewDict(), "obj", dictGet(rs, "obj"), "dem", fields.Copy(), "why", []any{why}, "fresh", true, "rs", rs))
	e.DemandNew++
	if truthy(dictGet(rs, "read_all")) && e.alwaysFilled(dictGet(rs, "kind").(string), name) == "" {
		// перебор справочника, который библиотека заполняет сама, неполон всегда – повтор его не исправит
		e.DemandStale++
	}
	note := "запись " + source.Humanize(name) + " по требованию кода: " + qStr(dictGet(why, "need"))
	if under := dictGet(why, "under"); truthy(under) {
		note += " (под «" + qStr(under) + "»)"
	}
	e.Note(note)
	return r
}

// demandTop – тело DemandTop (demand_top).
func (e *Engine) demandTop(rs *Dict, want *py.Dict[string, base.Value], wanted *py.Dict[string, []base.Value],
	why *Dict) []*base.Ref {
	fn, _ := dictGet(e.Sample, "edit_owner").(qEditOwnerFn)
	own := qOwnerOf(rs)
	if fn != nil && own != nil && own.Kind == "sample" && !truthy(dictGet(rs, "edited")) {
		rs.Set("edited", true) // одна сессия редактора на набор за прогон: следующий прогон начнёт с её записей
		var fits []*base.Ref
		for _, r := range e.ownerEditor(fn, rs, wanted) {
			dem, _ := dictGet(e.qInfo(r), "dem").(*Dict)
			ok := true
			for a, vals := range wanted.All() {
				v, _ := dem.Get(a)
				if !slices.ContainsFunc(vals, func(x base.Value) bool { return qIsBool(e.Rt().Eq1C(v, x), true) }) {
					ok = false
					break
				}
			}
			if ok {
				fits = append(fits, r)
			}
		}
		if len(fits) > 0 {
			return fits
		}
	}
	if r := e.RecDemand(rs, nil, want, why, nil); r != nil {
		return []*base.Ref{r}
	}
	return []*base.Ref{}
}

// qOwnerMeta – вид и метаданные владельца набора по типу его ссылки | "", nil.
func (e *Engine) qOwnerMeta(own *base.Ref) (string, *meta.Meta) {
	pref, low, _ := strings.Cut(own.Type, ".")
	kind, _ := base.RefKind.Get(pref)
	if kind == "" {
		return "", nil
	}
	return kind, e.qOf(kind, e.MetaProper(kind, low, low))
}

// ownerEditor – owner_editor: пример мастера: основная форма владельца набора, если она – редактор набора,
// открывается для записанного владельца с записями набора, которые уже есть; аналитик в ней добавляет искомое
// (sample["edit_owner"] → Engine.editor_session во вложенном прогоне). Работа вложенного прогона – не в бюджет этого.
// → новые записи набора (demand_insert); форма не редактор – [] (запись по требованию – rec_demand).
func (e *Engine) ownerEditor(fn qEditOwnerFn, rs *Dict, wanted *py.Dict[string, []base.Value]) []*base.Ref {
	own := qOwnerOf(rs)
	kind, m := e.qOwnerMeta(own)
	if m == nil {
		return nil
	}
	values := func() *Dict { return e.ownerValues(own) } // читаются, только если его форма – редактор набора
	current := []any{}
	if e.demandFound(rs) {
		current = e.demandSnapshot(rs)
	}
	rt := e.Rt()
	tok, opt, w0 := rt.Tok, rt.Optimistic, e.Work()
	obj := dictGet(rs, "obj").(string)
	w := NewDict()
	for k, v := range wanted.All() {
		w.Set(k, v)
	}
	var got *Dict
	func() {
		defer func() {
			rt.Tok, rt.Optimistic = tok, opt
			e.Steps -= max(0, e.Work()-w0)
		}()
		defer func() {
			if r := recover(); r != nil {
				// except Exception: форма не открылась – запись по искомому (rec_demand)
				var what string
				switch x := r.(type) {
				case *py.Exc:
					what = x.Type + ": " + x.Msg
				case *base.Raise:
					what = "_Raise: " + x.What
				case *base.NotKnown:
					what = "_NotKnown: " + x.What
				case *base.Budget:
					what = "_Budget: "
				case *base.Restart:
					what = "_Restart: "
				default:
					panic(r)
				}
				e.Note("форма " + source.Humanize(m.Name) + " не открыта: " + what)
				got = nil
			}
		}()
		got = fn(kind, m.Name, values, NewDict("set", obj, "wanted", w), obj, current)
	}()
	notes, _ := dictGet(got, "notes").([]any)
	for _, n := range notes {
		e.Note("форма " + source.Humanize(m.Name) + ": " + qStr(n))
	}
	recs, _ := dictGet(got, "records").([]any)
	return e.demandInsert(rs, recs)
}

// ownerValues – owner_values: значения записанного владельца набора own – как их читает любой код, служебно
// (мастеру не показываются): с ними открывается его форма. → {реквизит: значение} без неизвестных.
func (e *Engine) ownerValues(own *base.Ref) *Dict {
	_, m := e.qOwnerMeta(own)
	if m == nil {
		return NewDict()
	}
	got := NewDict("ссылка", own)
	mark := e.QuietMark()
	func() {
		defer e.QuietBack(mark)
		for n, a := range m.Attrs.All() {
			if !(len(a.Types) == 1 && a.Types[0] == "v8:ValueStorage") {
				got.Set(py.Lower(n), e.SampleAttr(own, py.Lower(n), n))
			}
		}
		for _, k := range []string{"наименование", "код", "владелец"} {
			got.Set(k, e.SampleAttr(own, k, k))
		}
	}()
	out := NewDict()
	for k, v := range got.All() {
		switch v.(type) {
		case *base.Coll, *base.Sp:
			continue
		}
		if v != base.U {
			out.Set(k, v)
		}
	}
	return out
}

// demandInsert – demand_insert: записи, которые аналитик создал в форме владельца (editor_capture: [{"parent",
// "rec"}]), – в набор по требованию: под записью-родителем (имя её ссылки) или на верхнем уровне, с подчинёнными. →
// новые записи по порядку.
func (e *Engine) demandInsert(rs *Dict, items []any) []*base.Ref {
	out := []*base.Ref{}
	var add func(parent base.Value, snap *Dict)
	add = func(parent base.Value, snap *Dict) {
		whys, _ := dictGet(snap, "why").([]any)
		whys = slices.Clone(whys)
		if len(whys) == 0 {
			whys = []any{NewDict("code", "", "need", "", "under", "")}
		}
		dem := py.NewDict[string, base.Value]()
		if d, _ := dictGet(snap, "dem").(*Dict); d != nil {
			dem = d.Copy()
		}
		w0, _ := whys[0].(*Dict)
		r := e.RecDemand(rs, parent, dem, w0, dictGet(snap, "pres"))
		if r == nil {
			return
		}
		info := e.qInfo(r)
		info.Set("why", whys)
		if dts, _ := dictGet(snap, "dem_ts").(*Dict); dts != nil && dts.Len() > 0 {
			info.Set("dem_ts", dts.Copy())
		}
		out = append(out, r)
		kids, _ := dictGet(snap, "kids").([]any)
		for _, k := range kids {
			kd, _ := k.(*Dict)
			add(r, kd)
		}
	}
	for _, x := range items {
		it, _ := x.(*Dict)
		var parent base.Value
		if p := dictGet(it, "parent"); truthy(p) {
			i := slices.IndexFunc(qOrder(rs), func(r *base.Ref) bool { return base.Eq(r.Name, p) })
			if i < 0 {
				continue
			}
			parent = qOrder(rs)[i]
		}
		rec, _ := dictGet(it, "rec").(*Dict)
		add(parent, rec)
	}
	return out
}

// demandTitle – тело DemandTitle (demand_title).
func (e *Engine) demandTitle(v base.Value) string {
	if r, ok := v.(*base.Ref); ok && r.Kind == "enum" {
		_, low, _ := strings.Cut(r.Type, ".")
		for _, x := range e.EnumList(e.MetaProper("Enum", low, low)) {
			if py.Lower(x[0]) == r.Name {
				if x[1] != "" {
					return x[1]
				}
				break
			}
		}
	}
	if s, ok := v.(string); ok {
		return s
	}
	return e.ValueText(v, nil)
}

// qReCharKindRef, qReCharacteristic – колонки табличной части: вид и значение характеристики.
var (
	qReCharKindRef     = pyre.MustCompile(`cfg:ChartOfCharacteristicTypesRef\.(\w+)`, 0)
	qReCharacteristic  = pyre.MustCompile(`cfg:Characteristic\.(\w+)`, 0)
	qReRefTypeFull     = pyre.MustCompile(`(?:cfg:)?(\w+)Ref\.(\w+)`, 0)
	qReRefTypeStart    = pyre.MustCompile(`(?:cfg:)?\w+Ref\.`, 0)
	qRePredefValue     = pyre.MustCompile(`(?:Перечисление|Справочник|ПланВидовХарактеристик|ПланСчетов|ПланВидовРасчета)\.\w+\.\w+`, pyre.I)
	qReSampleNo        = pyre.MustCompile(`№?\s*(\d+)`, 0)
	qValueStorageTypes = []string{"v8:ValueStorage"}
)

// setsReport – тело SetsReport (sets_report).
func (e *Engine) setsReport() []any {
	out := []any{}
	for obj, rd := range e.SetReads.All() {
		var rs *Dict
		for _, x := range e.RecSets.Values() {
			if dictGet(x, "obj") == obj {
				rs = x
				break
			}
		}
		if rs == nil || e.alwaysFilled(dictGet(rs, "kind").(string), dictGet(rs, "name").(string)) != "" {
			continue // справочник, который библиотека заполняет сама (ALWAYS_FILLED), – не ввод
		}
		kind, name := dictGet(rs, "kind").(string), dictGet(rs, "name").(string)
		m := e.qOf(kind, name)
		var owner *base.Ref
		if order := qOrder(rs); len(order) > 0 {
			owner, _ = dictGet(e.qInfo(order[0]), "owner").(*base.Ref)
		}
		fields := []any{}
		fd, _ := dictGet(rd, "fields").(*Dict)
		for n, x := range fd.All() {
			t := x.(base.Tuple)
			ts, _ := t[0].([]string)
			title, _ := t[1].(string)
			if slices.Equal(ts, qValueStorageTypes) {
				continue
			}
			if title == "" {
				title = source.Humanize(n)
			}
			fields = append(fields, NewDict("name", n, "title", title, "type", e.InputType(ts)))
		}
		tss := []any{}
		tsd, _ := dictGet(rd, "ts").(*Dict)
		for n, x := range tsd.All() {
			cols, _ := x.(*py.Dict[string, *meta.Attr])
			cs := []any{}
			for c, a := range cols.All() {
				types := slices.Clone(a.Types)
				var mk, ch *pyre.Match
				if len(types) > 0 {
					mk, ch = qReCharKindRef.FullMatch(types[0]), qReCharacteristic.FullMatch(types[0])
				}
				col := NewDict("name", c, "title", qSynOr(a, c), "type", e.InputType(types))
				if mk != nil {
					items := []any{}
					for _, p := range e.PredefItems("ChartOfCharacteristicTypes", mk.Group(1)) {
						items = append(items, NewDict("name", p.Name, "title", p.Description, "type", e.InputType(p.Types)))
					}
					col.Set("items", items)
				}
				if ch != nil {
					col.Set("type", NewDict("kind", "characteristic"))
				}
				cs = append(cs, col)
			}
			ttitle := ""
			if m != nil {
				if t, ok := m.TS.Get(n); ok && t != nil {
					ttitle = t.Synonym
				}
			}
			if ttitle == "" {
				ttitle = source.Humanize(n)
			}
			tss = append(tss, NewDict("name", n, "title", ttitle, "cols", cs))
		}
		data, given := e.RecData.Get(py.Lower(obj))
		title := qSyn(m)
		if title == "" {
			title = source.Humanize(name)
		}
		ownerPres, ownerID, of := "", "", ""
		if owner != nil {
			if s, ok := owner.Pres.(string); ok {
				ownerPres = s
			}
			ownerID = "ref:" + owner.Type + ":" + owner.Name
			of = e.ScenLabel[qRefKey(owner)]
		}
		d := NewDict("obj", obj, "title", title, "hier", m != nil && m.Hierarchical, "owner", ownerPres,
			"owner_id", ownerID, "of", of, "given", given, "fields", fields, "ts", tss)
		found := e.demandFound(rs)
		if found {
			why := []any{}
			for _, r := range qOrder(rs) {
				w, _ := dictGet(e.qInfo(r), "why").([]any)
				why = append(why, w...)
			}
			d.Set("demand", true)
			d.Set("why", why)
		}
		switch {
		case given:
			d.Set("records", data)
		case found:
			d.Set("records", e.demandRecords(rs, rd))
		default:
			d.Set("records", e.recRecords(rs, rd))
		}
		// пример мастера: владелец-запись примера – его форма может быть редактором набора (сеанс редактора:
		// canvas.records_open); значения – как их читает код, служебно
		if own := qOwnerOf(rs); e.Track && truthy(dictGet(e.Sample, "edit_owner")) && own != nil {
			for k, v := range e.ownerReport(own).All() {
				d.Set(k, v)
			}
		}
		out = append(out, d)
	}
	return out
}

// ownerReport – owner_report: владелец набора для сеанса редактора набора: объект («Справочник.Имя») и значения
// записи (owner_values).
func (e *Engine) ownerReport(own *base.Ref) *Dict {
	pref, low, _ := strings.Cut(own.Type, ".")
	kind, _ := base.RefKind.Get(pref)
	proper := ""
	if kind != "" {
		proper = e.MetaProper(kind, low, low)
	}
	if proper == "" {
		return NewDict()
	}
	return NewDict("owner_obj", kind+"."+proper, "owner_values", e.ownerValues(own))
}

// demandFound – demand_found: в наборе по требованию есть записи, которые искал код (не запись по умолчанию).
func (e *Engine) demandFound(rs *Dict) bool {
	return truthy(dictGet(rs, "demand")) &&
		slices.ContainsFunc(qOrder(rs), func(r *base.Ref) bool { return e.qInfo(r).Has("dem") })
}

// demandSnapshot – demand_snapshot: снимок записей по требованию для следующего прогона той же сборки
// (sample["demand"], rec_set): то, что искал код, строки табличных частей, почему нужна, представление.
func (e *Engine) demandSnapshot(rs *Dict) []any {
	kids := qKids(rs)
	var one func(r *base.Ref) *Dict
	one = func(r *base.Ref) *Dict {
		info := e.qInfo(r)
		var sub []any
		ks, _ := kids.Get(dictGet(info, "path").(string))
		for _, x := range ks {
			sub = append(sub, one(x))
		}
		dem := NewDict()
		if d, _ := dictGet(info, "dem").(*Dict); d != nil {
			dem = d.Copy()
		}
		why, _ := dictGet(info, "why").([]any)
		out := NewDict("dem", dem, "pres", r.Pres, "why", slices.Clone(append([]any{}, why...)))
		if dts, _ := dictGet(info, "dem_ts").(*Dict); dts != nil && dts.Len() > 0 {
			out.Set("dem_ts", dts.Copy())
		}
		if len(sub) > 0 {
			out.Set("kids", sub)
		}
		return out
	}
	out := []any{}
	top, _ := kids.Get("")
	for _, r := range top {
		out = append(out, one(r))
	}
	return out
}

// demandRecords – demand_records: записи набора по требованию в формате ответа records: поля – что искал код, что
// задал прошлый прогон и что код прочитал, наименование – представление записи; "why" – почему запись нужна.
func (e *Engine) demandRecords(rs, rd *Dict) []any {
	kids := qKids(rs)
	var one func(r *base.Ref) *Dict
	one = func(r *base.Ref) *Dict {
		info := e.qInfo(r)
		var sub []any
		ks, _ := kids.Get(dictGet(info, "path").(string))
		for _, x := range ks {
			sub = append(sub, one(x))
		}
		out := e.RecordAnswer(r, rs, rd, nil, nil)
		if len(sub) > 0 {
			out.Set("kids", sub)
		}
		if why := dictGet(info, "why"); truthy(why) {
			out.Set("why", why)
		}
		return out
	}
	out := []any{}
	top, _ := kids.Get("")
	for _, r := range top {
		out = append(out, one(r))
	}
	return out
}

// recordAnswer – тело RecordAnswer (record_answer).
func (e *Engine) recordAnswer(r *base.Ref, rs, rd *Dict, dem *py.Dict[string, base.Value], demTs *Dict) *Dict {
	m := e.qOf(dictGet(rs, "kind").(string), dictGet(rs, "name").(string))
	proper := map[string]string{"наименование": "Наименование", "этогруппа": "ЭтоГруппа",
		"пометкаудаления": "ПометкаУдаления"}
	if m != nil {
		for n := range m.Attrs.All() {
			proper[py.Lower(n)] = n
		}
	}
	properOf := func(k string) string {
		if p, ok := proper[k]; ok {
			return p
		}
		return k
	}
	info := NewDict()
	if r != nil {
		info = e.qInfo(r)
	}
	data, _ := dictGet(info, "data").(*Dict)
	fields := NewDict()
	if fd, _ := dictGet(data, "fields").(*Dict); fd != nil {
		fields = fd.Copy()
	}
	have := py.NewDict[string, string]()
	for k := range fields.All() {
		have.Set(py.Lower(k), k)
	}
	all := NewDict()
	if d, _ := dictGet(info, "dem").(*Dict); d != nil {
		for k, v := range d.All() {
			all.Set(k, v)
		}
	}
	for k, v := range dem.All() {
		all.Set(k, v)
	}
	for k, v := range all.All() {
		if k == "код" || (k == "этогруппа" || k == "пометкаудаления") && qIsBool(v, false) {
			continue // записанная кодом запись: порядок и пустые признаки – не данные аналитика
		}
		if have.Has(k) && dem.Len() > 0 && dem.Has(k) {
			old, _ := have.Get(k)
			have.Delete(k)
			fields.Delete(old)
		}
		if !have.Has(k) {
			fields.Set(properOf(k), e.RecAnswer(v))
			have.Set(k, properOf(k))
		}
	}
	if s, ok := qPresStr(r); !have.Has("наименование") && ok {
		fields.Set("Наименование", s)
		have.Set("наименование", "Наименование")
	}
	if rfd, _ := dictGet(rd, "fields").(*Dict); rfd != nil {
		for n := range rfd.All() {
			if r == nil {
				continue
			}
			v, ok := e.SrcVals.Get(SrcValKey{py.Lower(dictGet(rs, "obj").(string) + "." + n), qRefKey(r)})
			if !have.Has(py.Lower(n)) && ok && e.RecAnswer(v) != nil {
				fields.Set(n, e.RecAnswer(v))
			}
		}
	}
	ts := NewDict()
	if td, _ := dictGet(data, "ts").(*Dict); td != nil {
		ts = td.Copy()
	}
	tall := NewDict()
	if d, _ := dictGet(info, "dem_ts").(*Dict); d != nil {
		for k, v := range d.All() {
			tall.Set(k, v)
		}
	}
	for k, v := range demTs.All() {
		tall.Set(k, v)
	}
	for tlow, x := range tall.All() {
		// строки табличной части, которые искал код (q_ts_demand) или положила форма
		tname, cnames := tlow, map[string]string{}
		if m != nil {
			if n, t := qTsOf(m, tlow); t != nil {
				tname = n
				for c := range t.Cols.All() {
					cnames[py.Lower(c)] = c
				}
			}
		}
		drop := tname
		for _, n := range ts.Keys() {
			if py.Lower(n) == tlow {
				drop = n
				break
			}
		}
		ts.Delete(drop)
		rows, _ := x.([]any)
		out := []any{}
		for _, row := range rows {
			rd, _ := row.(*Dict)
			o := NewDict()
			for c, v := range rd.All() {
				cn := c
				if p, ok := cnames[c]; ok {
					cn = p
				}
				o.Set(cn, e.RecAnswer(v))
			}
			out = append(out, o)
		}
		ts.Set(tname, out)
	}
	res := NewDict("fields", fields)
	if ts.Len() > 0 {
		res.Set("ts", ts)
	}
	return res
}

// qPresStr – r is not None and isinstance(r.pres, str).
func qPresStr(r *base.Ref) (string, bool) {
	if r == nil {
		return "", false
	}
	s, ok := r.Pres.(string)
	return s, ok
}

// recRecords – rec_records: записи набора, которые мастер не задавал (минимальный набор), в формате ответа: поля –
// значения, которые прочитал код (по умолчанию – первые из списка вариантов).
func (e *Engine) recRecords(rs, rd *Dict) []any {
	kids := qKids(rs)
	obj := dictGet(rs, "obj").(string)
	fd, _ := dictGet(rd, "fields").(*Dict)
	var one func(path string) *Dict
	one = func(path string) *Dict {
		i := slices.IndexFunc(qOrder(rs), func(x *base.Ref) bool { return dictGet(e.qInfo(x), "path") == path })
		if i < 0 {
			py.Throw("StopIteration", "") // next() без значения по умолчанию – не в генераторе
		}
		r := qOrder(rs)[i]
		fields := NewDict()
		for n := range fd.All() {
			if v, ok := e.SrcVals.Get(SrcValKey{py.Lower(obj + "." + n), qRefKey(r)}); ok {
				fields.Set(n, e.RecAnswer(v))
			}
		}
		var sub []any
		ks, _ := kids.Get(path)
		for _, x := range ks {
			sub = append(sub, one(dictGet(e.qInfo(x), "path").(string)))
		}
		out := NewDict("fields", fields)
		if len(sub) > 0 {
			out.Set("kids", sub)
		}
		return out
	}
	out := []any{}
	top, _ := kids.Get("")
	for _, r := range top {
		out = append(out, one(dictGet(e.qInfo(r), "path").(string)))
	}
	return out
}

// recAnswer – тело RecAnswer (rec_answer).
func (e *Engine) recAnswer(v base.Value) any {
	if r, ok := v.(*base.Ref); ok {
		switch r.Kind {
		case "empty":
			return ""
		case "enum":
			return e.EnumProper(r)
		case "predef":
			if p, ok := e.Pretty[qRefKey(r)]; ok {
				return p
			}
			return r.Name
		case "sample":
			if py.IsDigitStr(r.Name) {
				return "№" + r.Name
			}
		}
		if s, ok := r.Pres.(string); ok {
			return s
		}
		return ""
	}
	if d, ok := v.(*base.Date); ok {
		if d.S == base.EmptyDate.S {
			return ""
		}
		return d.S[6:8] + "." + d.S[4:6] + "." + d.S[:4]
	}
	switch v.(type) {
	case nil, bool, string:
		return v
	}
	if base.Num(v) {
		return v
	}
	return nil
}

// recDefault – тело RecDefault (rec_default).
func (e *Engine) recDefault(types []string, k int, key, title string, fact OptBool) base.Value {
	t := ""
	if len(types) > 0 {
		t = types[0]
	}
	if fact.Ok {
		if len(types) != 1 || strings.HasPrefix(t, "cfg:Characteristic.") {
			return nil
		}
		m := qReRefTypeFull.FullMatch(t)
		if m != nil && m.Group(1) != "Enum" {
			if !fact.V {
				return base.EmptyValue(slices.Clone(types))
			}
			for _, x := range e.PredefTree(m.Group(1), m.Group(2)) {
				if !truthy(dictGet(x, "folder")) {
					return &base.Ref{Kind: "predef", Type: qXmlRef(m.Group(1)+"Ref") + "." + py.Lower(m.Group(2)),
						Name: py.Lower(dictGet(x, "name").(string)), Pres: dictGet(x, "title")}
				}
			}
			return e.SampleValue(slices.Clone(types), 1, key, title)
		}
		if m == nil && t != "v8:ValueStorage" {
			return base.EmptyValue(slices.Clone(types))
		}
	}
	if len(types) != 1 || strings.HasPrefix(t, "cfg:Characteristic.") || t == "v8:ValueStorage" {
		if t != "v8:ValueStorage" {
			return nil // составной тип, характеристика – пусто
		}
		return e.Rt().Empty("p:vstore")
	}
	if qReRefTypeStart.Match(t) != nil {
		return e.SampleValue(slices.Clone(types), 1, key, title)
	}
	return e.SampleValue(slices.Clone(types), k, key, title)
}

// recValue – тело RecValue (rec_value). owned – «№N» у справочника, подчинённого объекту записи, – N-я запись у
// этого владельца (recOwned); «Вид.Имя №N» – нет.
func (e *Engine) recValue(value any, types []string, key string, mark, owned bool) base.Value {
	v := value
	if s, ok := value.(string); ok {
		v = py.Strip(s)
	}
	if s, ok := v.(string); ok && qRePredefValue.FullMatch(s) != nil {
		r := base.Predefined(s)
		if ref, ok := r.(*base.Ref); ok && ref.Kind == "enum" && (ref.Pres == nil || ref.Pres == "") {
			// значение перечисления – с представлением (синоним), как у convert: на листе отчёта – «Приход денежных
			// средств», а не имя
			for _, x := range e.EnumList(strings.Split(s, ".")[1]) {
				if py.Lower(x[0]) == ref.Name {
					if x[1] != "" {
						nr := *ref
						nr.Pres = x[1]
						r = &nr
					}
					break
				}
			}
		}
		return r
	}
	if s, ok := v.(string); ok {
		if typed := qReTypedNo.FullMatch(s); typed != nil {
			if k := base.Get(base.KindByName, py.Lower(typed.Group(1)), ""); k != "" {
				// поле составного типа: «Справочник.Имя №N» – запись N этого объекта (тип – из значения); среди типов
				// поля его нет (определяемый тип, характеристика) – всё равно этот тип: данные назвали его явно
				t := "cfg:" + k + "Ref." + typed.Group(2)
				hit := t
				for _, x := range types {
					if py.Lower(x) == py.Lower(t) {
						hit = x
						break
					}
				}
				return e.recValue("№"+typed.Group(3), []string{hit}, key, mark, false)
			}
		}
	}
	t := ""
	if len(types) == 1 {
		t = types[0]
	}
	var r base.Value
	m := qReRefTypeFull.FullMatch(t)
	if s, isStr := v.(string); m != nil && m.Group(1) != "Enum" && isStr && s != "" {
		n := qReSampleNo.FullMatch(s)
		kind := m.Group(1)
		typ := qXmlRef(kind+"Ref") + "." + py.Lower(m.Group(2))
		if n == nil {
			for _, x := range e.PredefItems(kind, m.Group(2)) {
				if py.Lower(x.Name) == py.Lower(s) || py.Lower(x.Description) == py.Lower(s) {
					return &base.Ref{Kind: "predef", Type: typ, Name: py.Lower(x.Name), Pres: x.Description}
				}
			}
			r = &base.Ref{Kind: "sample", Type: typ, Name: "1", Pres: s}
		} else {
			b, err := py.ParseInt(n.Group(1))
			if err != nil || !b.IsInt64() {
				py.Throw("OverflowError", "Python int too large to convert to C ssize_t")
			}
			var own *base.Ref
			if owned {
				own = e.recOwned(kind, m.Group(2), int(b.Int64()))
			}
			if own != nil {
				r = own
			} else {
				r = e.SampleValue([]string{t}, int(b.Int64()), key, key)
			}
			if ref, ok := r.(*base.Ref); ok && ref.Kind == "sample" {
				if name := e.SetName(ref.Type, ref.Name); name != "" {
					nr := *ref
					nr.Pres = name // запись справочника, заданная мастером, – её наименованием, как в 1С
					r = &nr
				}
			}
		}
	} else {
		r = e.Convert(value, slices.Clone(types), key)
	}
	if ref, ok := r.(*base.Ref); mark && e.Track && ok && ref.Kind == "sample" {
		e.RecVals.Add(qRefKey(ref)) // значение из записей примера: запрос с ним – про пример
	}
	return r
}

// qReTypedNo – «Справочник.Имя №N» в данных записи мастера (rec_value).
var qReTypedNo = pyre.MustCompile(`(\w+)\.(\w+)\s*№\s*(\d+)`, 0)

// recOwned – rec_owned: «№N» в данных записи мастера (rec_ctx – запись, чьи поля и строки читаются), когда тип поля –
// справочник, подчинённый её объекту: N-я запись этого справочника у этого владельца, как в 1С (этап спецификации –
// свой у каждой спецификации) → ссылка | nil.
func (e *Engine) recOwned(kind, name string, n int) *base.Ref {
	ctx := e.RecCtx
	if kind != "Catalog" || ctx == nil || ctx.Kind != "sample" || !e.Track {
		return nil
	}
	m := e.metaRtOf(kind, e.MetaProper(kind, py.Lower(name), name))
	pref, low, _ := strings.Cut(ctx.Type, ".")
	okind := base.Get(base.RefKind, pref, "")
	if okind == "" || m == nil || !slices.ContainsFunc(m.Owners, func(o string) bool {
		return py.Lower(o) == py.Lower(okind+"."+low)
	}) {
		return nil
	}
	rs := e.RecSet(kind, qMetaName(m, name), ctx)
	want := strconv.Itoa(n)
	for _, x := range qOrder(rs) {
		if p, _ := dictGet(e.qInfo(x), "path").(string); p == want {
			return x
		}
	}
	return nil
}

// predefTree – тело PredefTree (predef_tree).
func (e *Engine) predefTree(kind, name string) (out []*Dict) {
	fn, _ := dictGet(e.Sample, "predef_tree").(qPredefTreeFn)
	if fn == nil {
		return []*Dict{}
	}
	defer func() {
		if r := recover(); r != nil {
			switch r.(type) { // except Exception: и служебные исключения прогона
			case *py.Exc, *base.Raise, *base.NotKnown, *base.Budget, *base.Restart:
			default:
				panic(r)
			}
			out = []*Dict{} // не прочитаны: предопределённых нет
		}
	}()
	// ответ Python – тот же на каждый вызов (новые словари из того же файла): здесь – один разбор на прогон, словари
	// общие (читатели их не меняют)
	key := kind + "\x00" + name
	if got, ok := e.predefMemo[key]; ok {
		return slices.Clone(got)
	}
	got := fn(kind, name)
	if e.predefMemo == nil {
		e.predefMemo = map[string][]*Dict{}
	}
	e.predefMemo[key] = got
	return slices.Clone(got)
}

// predefAttr – predef_attr: пример мастера: реквизит предопределённого элемента. Имя, наименование, группа, родитель
// – из Predefined.xml; реквизиты – из начального заполнения (predef_fill), иначе по типу. Чтение – источник, как у
// реквизита записи (src_read).
func (e *Engine) predefAttr(ref *base.Ref, key string) base.Value {
	pref, low, _ := strings.Cut(ref.Type, ".")
	kind, _ := base.RefKind.Get(pref)
	var m *meta.Meta
	if kind != "" {
		m = e.qOf(kind, e.MetaProper(kind, low, low))
	}
	if m == nil {
		return base.U
	}
	key = base.Get(base.StdAlias, key, key)
	tree := e.PredefTree(kind, m.Name)
	var item *Dict
	for _, x := range tree {
		if py.Lower(dictGet(x, "name").(string)) == ref.Name {
			item = x
			break
		}
	}
	switch key {
	case "ссылка":
		return ref
	case "имяпредопределенныхданных", "predefineddataname":
		if item != nil {
			return dictGet(item, "name")
		}
		return ref.Name
	case "предопределенный":
		return true
	}
	if got := e.BaseAttr(ref, key, false); got != base.Missing {
		return got // не задано блоком элемента – база примера после создания (служебно)
	}
	switch key {
	case "наименование", "представление", "presentation":
		if item != nil {
			return dictGet(item, "title")
		}
		if s, ok := ref.Pres.(string); ok {
			return s
		}
		return source.Humanize(ref.Name)
	case "этогруппа":
		return item != nil && truthy(dictGet(item, "folder"))
	case "пометкаудаления":
		return false
	case "родитель":
		if item != nil {
			for _, x := range tree {
				if base.Eq(dictGet(x, "name"), dictGet(item, "parent")) {
					return &base.Ref{Kind: "predef", Type: ref.Type, Name: py.Lower(dictGet(x, "name").(string)),
						Pres: dictGet(x, "title")}
				}
			}
		}
		return &base.Ref{Kind: "empty", Type: ref.Type}
	}
	var n string
	var a *meta.Attr
	for an, aa := range m.Attrs.All() {
		if py.Lower(an) == key {
			n, a = an, aa
			break
		}
	}
	if a == nil {
		return base.U
	}
	var def base.Value = base.Missing
	if fill := e.PredefFill(kind, m.Name, ref.Name); fill != nil {
		if v, ok := fill.Get(py.Lower(n)); ok {
			def = v
		}
	}
	if (def == base.Missing || def == base.U) && e.QKnownOnly {
		// служебный пакет: реквизит, которого не задало начальное заполнение (его ставят и обработчики обновления
		// базы), – неизвестен, как без режима
		return base.U
	}
	title := a.Synonym
	if title == "" {
		title = n
	}
	if def == base.Missing || def == base.U {
		def = e.SampleValue(a.Types, 1, m.Name+"."+key, title)
	}
	return e.SrcRead(base.Tuple{kind, m.Name, nil, n}, a.Types, 1, title, qRefKey(ref), def)
}

// qPredefFill – кеш predef_fills: значение (nil – None).
type qPredefFill struct{ v *py.Dict[string, base.Value] }

// predefFill – тело PredefFill (predef_fill).
func (e *Engine) predefFill(kind, name, item string) *py.Dict[string, base.Value] {
	ck := [3]string{kind, py.Lower(name), py.Lower(item)}
	if got, ok := e.qPredefFills[ck]; ok {
		return got.v
	}
	if e.qPredefFills == nil {
		e.qPredefFills = map[[3]string]qPredefFill{}
	}
	e.qPredefFills[ck] = qPredefFill{}
	got := e.predefFillRun(kind, name, py.Lower(item))
	e.qPredefFills[ck] = qPredefFill{got}
	return got
}

// predefFillRun – predef_fill_run: исполнение пролога процедуры начального заполнения и блока элемента.
func (e *Engine) predefFillRun(kind, name, item string) (out *py.Dict[string, base.Value]) {
	var m *meta.Meta
	if kind != "" {
		m = e.qMetaOf().Of(kind, name)
	}
	var ctx *base.ModuleCtx
	if m != nil && m.Name != meta.NoName {
		ctx = e.Module("manager", kind, m.Name)
	}
	key := py.Lower(base.Get(base.InitialFill, "proc", ""))
	var proc *bsl.Proc
	if ctx != nil {
		proc, _ = ctx.Procs.Get(key)
	}
	if proc == nil || ctx.Chain.Has(key) {
		return nil
	}
	ast, perr := procAST(proc)
	if perr != nil {
		return nil
	}
	if len(ast.Params) < 3 {
		return nil
	}
	rowsKey, nameKey := ast.Params[1].Key, py.Lower(base.Get(base.InitialFill, "key", ""))
	var adds []int
	for i, s := range ast.Body {
		if base.AddsRow(s, rowsKey) {
			adds = append(adds, i)
		}
	}
	lo, hi := -1, -1
	for j, a := range adds {
		b := len(ast.Body)
		if j+1 < len(adds) {
			b = adds[j+1]
		}
		if slices.ContainsFunc(ast.Body[a:b], func(s bsl.Stmt) bool { return base.NamesItem(s, nameKey, item) }) {
			lo, hi = a, b
			break
		}
	}
	if lo < 0 {
		return nil
	}
	body := append(append(bsl.Block{}, ast.Body[:adds[0]]...), ast.Body[lo:hi]...)
	part := bsl.NewProcAST(proc.Name, proc.Annots, proc.Text, proc.Line, proc.Origin, proc.Exec,
		&bsl.ProcAST{Params: ast.Params, Body: body})
	sl := base.NewModuleCtx(ctx.Kind, ctx.Name, nil, ctx.Type, e.Rt().Mech.Exec)
	sl.Obj, sl.Vars = ctx.Obj, ctx.Vars
	sl.Procs = ctx.Procs.Copy()
	sl.Procs.Set("\x00срез", part)
	std := []string{"Ссылка", "ПометкаУдаления", "Предопределенный", "ИмяПредопределенныхДанных"}
	if m.Code {
		std = append(std, "Код")
	}
	if m.Description {
		std = append(std, "Наименование")
	}
	if m.Hierarchical {
		std = append(std, "Родитель", "ЭтоГруппа")
	}
	if len(m.Owners) > 0 {
		std = append(std, "Владелец")
	}
	if kind == "ChartOfCharacteristicTypes" {
		std = append(std, "ТипЗначения")
	}
	rt := e.Rt()
	col := func(n string, td base.Value) base.Value {
		t, _ := td.(*base.TypeDesc)
		return rt.VtCol(n, t, "")
	}
	var cols []base.Value
	for _, n := range std {
		cols = append(cols, col(n, nil))
	}
	if m.Attrs != nil {
		for n, a := range m.Attrs.All() {
			cols = append(cols, col(n, base.Td(a.Types)))
		}
	}
	if m.TS != nil {
		for n := range m.TS.All() {
			cols = append(cols, col(n, &base.TypeDesc{Names: []string{"таблицазначений"}}))
		}
	}
	elems := rt.Vt(cols)
	base.VtRows(elems, nil).B.Partial = 1 // строки других элементов неизвестны
	props := base.NewProps()
	if m.TS != nil {
		for n, tm := range m.TS.All() {
			tc := []base.Value{col("НомерСтроки", nil)}
			if tm.Cols != nil {
				for c, a := range tm.Cols.All() {
					tc = append(tc, col(c, base.Td(a.Types)))
				}
			}
			props.Set(py.Lower(n), base.E(n, rt.Vt(tc)))
		}
	}
	tables := rt.NewColl("struct", props, 0, false)
	lang := ""
	if l := anyList(dictGet(e.Sample, "language")); len(l) > 1 {
		lang, _ = l[1].(string)
	}
	var codes *base.Coll
	if lang != "" {
		codes = rt.Arr("array", lang)
	} else {
		codes = rt.NewColl("array", nil, 1, false)
	}
	tok := rt.NextTok()
	work := rt.NewState([]*base.Vars{rt.NewVars(nil)}, rt.NewVars(nil), nil, rt.NewVars(nil), nil,
		map[int64]*base.Body{}, map[int64]*base.Body{}, base.NewLog(nil, nil, tok), tok)
	saved, w0, mark := rt.Tok, e.Work(), e.quietMark()
	// бюджеты – свои, обычные: заполнение было при создании базы, не часть действия, внутри которого его читают
	// (проведение истории базы примера – full_depth, бюджеты ×BASE_BUDGET_X)
	budgets, full := e.Budgets, e.FullDepth
	bEnd, bHard, bBase := e.BudgetEnd, e.BudgetHard, e.BudgetBase
	failed := func() (failed bool) {
		defer func() {
			rt.Tok = saved
			e.Budgets, e.FullDepth = budgets, full
			e.BudgetEnd, e.BudgetHard, e.BudgetBase = bEnd, bHard, bBase
			e.Steps -= max(0, e.Work()-w0)
			e.quietBack(mark)
			if r := recover(); r != nil {
				switch r.(type) {
				case *base.Restart, *base.Raise:
					failed = true
					return
				}
				panic(r)
			}
		}()
		rt.Tok = tok
		e.Budgets, e.FullDepth = slices.Clone(base.Budgets[:]), 0
		e.BudgetEnd, e.BudgetHard, e.BudgetBase = OptInt{}, OptInt{}, OptInt{}
		e.Foreign(sl, "\x00срез", make([]bsl.Expr, 3), work, []base.Value{codes, elems, tables}, 0)
		return false
	}()
	if failed {
		return nil
	}
	for _, r := range work.R(base.VtRows(elems, work)).L().V {
		d := work.R(r.(*base.Coll)).P()
		en, _ := d.Get(nameKey)
		if n, ok := en.V.(string); !ok || py.Lower(n) != item {
			continue
		}
		out = py.NewDict[string, base.Value]()
		for k, x := range d.All() {
			if strings.HasPrefix(k, "\x00") {
				continue
			}
			v := x.V
			if c, ok := v.(*base.Coll); ok && c.Kind == "p:vt" {
				sure, unsure := e.Iterate(c, work)
				if unsure {
					v = nil
				} else {
					rows := []*py.Dict[string, base.Value]{}
					for _, row := range sure {
						rd := py.NewDict[string, base.Value]()
						for cn, cx := range work.R(row.(*base.Coll)).P().All() {
							if !strings.HasPrefix(cn, "\x00") {
								rd.Set(cn, cx.V)
							}
						}
						rows = append(rows, rd)
					}
					v = rows
				}
			}
			out.Set(k, v)
		}
		return out
	}
	return nil
}

// quietMark – тело QuietMark (quiet_mark).
func (e *Engine) quietMark() *Quiet {
	return &Quiet{Src: NewSet(e.Src.Keys()...), SetReads: NewSet(e.SetReads.Keys()...),
		RecSets: NewSet(e.RecSets.Keys()...), LogLen: len(e.SrcLog)}
}

// quietBack – тело QuietBack (quiet_back).
func (e *Engine) quietBack(mark *Quiet) {
	for _, k := range slices.Clone(e.Src.Keys()) { // удаление сдвигает срез ключей
		if !mark.Src.Has(k) {
			e.Src.Delete(k)
		}
	}
	for _, k := range slices.Clone(e.SetReads.Keys()) {
		if !mark.SetReads.Has(k) {
			e.SetReads.Delete(k)
		}
	}
	for _, k := range slices.Clone(e.RecSets.Keys()) {
		if mark.RecSets.Has(k) {
			continue
		}
		if rs, _ := e.RecSets.Get(k); truthy(dictGet(rs, "demand")) && len(qOrder(rs)) > 0 {
			continue // записи по требованию – данные этой сборки (следующий прогон начнёт с них)
		}
		e.RecSets.Delete(k)
	}
	if mark.LogLen < len(e.SrcLog) {
		e.SrcLog = e.SrcLog[:mark.LogLen]
	}
}

// predefItems – тело PredefItems (predef_items).
func (e *Engine) predefItems(kind, name string) (out []source.Predef) {
	fn, _ := dictGet(e.Sample, "predefined").(PredefinedFn)
	if fn == nil {
		fn = e.PredefinedFn
	}
	if fn == nil {
		return []source.Predef{}
	}
	defer func() {
		if r := recover(); r != nil {
			switch r.(type) { // except Exception: и служебные исключения прогона
			case *py.Exc, *base.Raise, *base.NotKnown, *base.Budget, *base.Restart:
			default:
				panic(r)
			}
			out = []source.Predef{} // не прочитаны: предопределённых нет
		}
	}()
	return slices.Clone(fn(kind, name))
}

// qFmtExc – f"{type(e).__name__}: {e}".
func qFmtExc(x *py.Exc) string { return fmt.Sprintf("%s: %s", x.Type, x.Msg) }
