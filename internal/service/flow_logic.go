// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/flow_logic.py (layer, need_path, parse_set, session_date; scenario – internal/forms/scenario.go)
package service

import (
	"crypto/sha1"
	"encoding/hex"
	"slices"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/forms"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
	"github.com/1yes-pro/engine/internal/viz"
)

var (
	reSDate   = pyre.MustCompile(`\d{4}-\d\d-\d\d`, 0)
	reRefused = pyre.MustCompile(`^[^«]*«(.*)»$`, pyre.S)
)

// слой схемы – в памяти процесса (_LAYERS): ключ – конфигурация, коммит графа, подпись кода, объект, сценарий,
// профиль, дата сеанса, шаги открытия
type layerKey struct {
	repo, sha, sig, t, name, run, vsig, sdate string
	opening                                   bool
}

type layerHit struct {
	schema *canon.KV // та же схема (document.build из кеша) – тот же слой
	out    viz.D
	tables [][2]string // сверх оракула (base.Ext): регистры «пустой базы» сценария – запрос данных базы Flow
}

var (
	layersMu sync.Mutex
	layers   = map[layerKey]layerHit{}
)

// throw – ошибка Go дальше исключением Python (до границы ручки – base.CatchAny).
func throw(err error) {
	if err == nil {
		return
	}
	if e, ok := err.(*py.Exc); ok {
		panic(e)
	}
	panic(err)
}

// catch – f() до границы ручки: исключение Python – ошибка (ValueError, SourceError – 400, остальное – 500).
func catch(f func()) error {
	if e := base.CatchAny(f); e != nil {
		return e
	}
	return nil
}

// flowSet – профиль из запроса после parse_set: значения JSON (canon), nil – None.
type flowSet struct {
	values     []any     // [[реквизит, значение]]
	fo, assume canon.Obj // {опция: bool}, {ключ: bool | строка}
}

// parseSet – parse_set: профиль из запроса (JSON {"values": [[реквизит, значение]], "fo": {опция: bool}, "assume":
// {ключ: bool}}) → values, fo, assume (пусто – None).
func parseSet(text string) flowSet {
	var out flowSet
	if text == "" {
		return out
	}
	v, err := canon.ParsePy(text)
	if err != nil {
		py.Throw("ValueError", err.Error())
	}
	d := viz.FromJSON(v)
	for _, nv := range viz.Items(viz.Get(d, "values")) {
		xs := viz.Items(nv)
		if len(xs) != 2 {
			if len(xs) > 2 {
				py.Throw("ValueError", "too many values to unpack (expected 2)")
			}
			py.Throw("ValueError", "not enough values to unpack (expected 2, got "+itoa(len(xs))+")")
		}
		out.values = append(out.values, []any{viz.PyStr(xs[0]), viz.ToObj(xs[1])})
	}
	for _, k := range viz.Items(viz.Get(d, "fo")) {
		out.fo = append(out.fo, canon.KV{K: viz.PyStr(k), V: viz.Truthy(viz.Get(viz.Get(d, "fo"), viz.PyStr(k)))})
	}
	// исход условия – булево; значение реквизита объекта базы («Справочник.Имя.Реквизит») – строкой, как в данных
	for _, k := range viz.Items(viz.Get(d, "assume")) {
		x := viz.Get(viz.Get(d, "assume"), viz.PyStr(k))
		if _, ok := x.(string); !ok {
			x = viz.Truthy(x)
		}
		out.assume = append(out.assume, canon.KV{K: viz.PyStr(k), V: x})
	}
	return out
}

func itoa(n int) string { return canon.PyStr(int64(n)) }

// sessionDate – session_date: дата сеанса сценария, если страница своей не прислала, – сегодняшняя по UTC.
func (s *Server) sessionDate() string { return s.now().UTC().Format("2006-01-02") }

// scenarioSig – _scenario_sig: подпись кода сценария (у Go – подпись бинарника, как code в /version).
var scenarioSig = sync.OnceValue(codeSig)

// flowLayer – layer: слой логики схемы объекта ref (viz.LogicBuild): сценарий – кеш на диске на коммит графа,
// подпись кода сценария, профиль и дату сеанса (sdate – дата страницы, ГГГГ-ММ-ДД; нет – sessionDate), слой – в
// памяти процесса. opening – и шаги открытия формы развилками (лента реквизита); mk – как создан новый (nil –
// «Создать»).
func (s *Server) flowLayer(repo *source.Repo, ref, run string, set flowSet, sdate string, opening bool, mk any) viz.D {
	out, _ := s.flowLayerTables(repo, ref, run, set, sdate, opening, mk)
	return out
}

// flowLayerTables – flowLayer и (сверх оракула, base.Ext) регистры, записей которых в «пустой базе» сценария нет
// (viz.AssumedTables), – для запроса данных базы Flow.
func (s *Server) flowLayerTables(repo *source.Repo, ref, run string, set flowSet, sdate string, opening bool,
	mk any) (viz.D, [][2]string) {
	schema, err := viz.Build(repo, ref)
	throw(err)
	obj, _ := schema.Get("key")
	t, name, _ := strings.Cut(viz.PyStr(viz.Get(obj, "object")), ".")
	if sdate == "" || reSDate.FullMatch(sdate) == nil {
		sdate = s.sessionDate()
	}
	prof := ""
	if len(set.values) > 0 || len(set.fo) > 0 || len(set.assume) > 0 || viz.Truthy(mk) {
		vs := set.values
		if vs == nil {
			vs = []any{}
		}
		fo, as := set.fo, set.assume
		if fo == nil {
			fo = canon.Obj{}
		}
		if as == nil {
			as = canon.Obj{}
		}
		arr := []any{vs, fo, as}
		if viz.Truthy(mk) {
			arr = append(arr, viz.ToObj(mk))
		}
		prof = string(canon.PyDumps(arr, true))
	}
	vsig := ""
	if prof != "" {
		h := sha1.Sum([]byte(prof))
		vsig = "_" + hex.EncodeToString(h[:])[:10]
	}
	key := layerKey{repo.Name, repo.Sha, scenarioSig(), t, name, run, vsig, sdate, opening}
	var sid *canon.KV
	if len(schema) > 0 {
		sid = &schema[0]
	}
	layersMu.Lock()
	hit, ok := layers[key]
	layersMu.Unlock()
	if ok && hit.schema == sid {
		return hit.out, hit.tables
	}
	baseRef := viz.RuOf(t) + "." + name
	rel := "_viz/logic_" + key.sig + "_" + t + "." + name + "_" + run + vsig + "_" + sdate + ".json"
	sc, err := s.vizCached(repo, rel, func() (any, error) {
		var out any
		e := base.CatchAny(func() {
			var fo, as forms.D
			if set.fo != nil {
				fo = forms.FromJSON(set.fo).(forms.D)
			}
			if set.assume != nil {
				as = forms.FromJSON(set.assume).(forms.D)
			}
			var vals any
			if set.values != nil {
				vals = forms.FromJSON(set.values)
			}
			var m any
			if mk != nil {
				m = forms.FromJSON(viz.ToObj(mk))
			}
			out = forms.Canon(forms.FlowScenario(repo.Name, baseRef, run, fo, vals, as, sdate, m))
		})
		if e != nil {
			return nil, e
		}
		return out, nil
	})
	throw(err)
	scd, _ := viz.FromJSON(sc).(viz.D)
	out, err := viz.LogicBuild(repo, schema, scd, opening)
	throw(err)
	var tables [][2]string
	if base.Ext {
		tables = viz.AssumedTables(scd)
	}
	layersMu.Lock()
	layers[key] = layerHit{sid, out, tables}
	layersMu.Unlock()
	return out, tables
}

// setOf – профиль need_path (cur: {"values", "fo", "assume"}) → профиль слоя (пустое – None).
func setOf(cur viz.D) flowSet {
	var out flowSet
	for _, x := range viz.Items(viz.Get(cur, "values")) {
		out.values = append(out.values, viz.ToObj(x))
	}
	if fo, ok := viz.ToObj(viz.Get(cur, "fo")).(canon.Obj); ok && len(fo) > 0 {
		out.fo = fo
	}
	if as, ok := viz.ToObj(viz.Get(cur, "assume")).(canon.Obj); ok && len(as) > 0 {
		out.assume = as
	}
	return out
}

func vd(kv ...any) viz.D {
	d := py.NewDict[string, any]()
	for i := 0; i+1 < len(kv); i += 2 {
		d.Set(kv[i].(string), kv[i+1])
	}
	return d
}

// with – {**a, k: v, ...}.
func with(a any, kv ...any) viz.D {
	d := viz.CopyD(a)
	for i := 0; i+1 < len(kv); i += 2 {
		d.Set(kv[i].(string), kv[i+1])
	}
	return d
}

// keyOf – ключ словаря или множества Python по значению.
func keyOf(v any) string { return canon.PyRepr(viz.ToObj(v)) }

// same – a is b у словарей узлов.
func same(a, b any) bool {
	x, ok1 := a.(viz.D)
	y, ok2 := b.(viz.D)
	return ok1 && ok2 && x == y
}

// needPath – need_path: что задать в профиле, чтобы «Провести» записал регистр register (пересчёты, пока не
// запишется, не больше rounds; каждый – под lock, как слой; nil – без замка) → {written, need, set, when?, breaks,
// refused?, missing?, missing_by?}; missing_by reset – missing это таблицы, из-за которых 1С сбросила заданное, а в
// профиле их не задать (записи регистра).
func (s *Server) needPath(repo *source.Repo, ref, register string, set flowSet, sdate string, lock sync.Locker,
	rounds int) viz.D {
	vals := []any{}
	for _, x := range set.values {
		vals = append(vals, append([]any{}, viz.Items(x)...))
	}
	fo, as := canon.Obj{}, canon.Obj{}
	if set.fo != nil {
		fo = set.fo
	}
	if set.assume != nil {
		as = set.assume
	}
	cur := vd("values", vals, "fo", viz.FromJSON(fo), "assume", viz.FromJSON(as))
	run := func(c viz.D) viz.D {
		if lock != nil {
			lock.Lock()
			defer lock.Unlock()
		}
		return s.flowLayer(repo, ref, "post", setOf(c), sdate, false, nil)
	}
	first := run(cur)
	lay := first
	need := []any{}
	given := map[string]any{} // строка профиля → значение, заданное по ходу
	swapped := map[string]bool{}
	valued := func(picked []any) []any {
		var out []any
		for _, av := range picked {
			out = append(out, with(viz.Items(av)[0], "value", viz.Items(av)[1]))
		}
		return out
	}
	for i := range rounds + 1 {
		recs := viz.Items(viz.Get(orD(viz.Get(lay, "diagram")), "records"))
		var rec any
		for _, r := range recs {
			if viz.PyEq(viz.Get(r, "register"), register) {
				rec = r
				break
			}
		}
		if rec == nil {
			out := vd("written", nil, "need", need, "set", cur, "breaks", []any{})
			if refused := flowRefused(lay); refused != nil {
				out.Set("refused", refused)
			}
			return out
		}
		if viz.Truthy(viz.Get(rec, "written")) {
			was := map[string]bool{}
			for _, r := range viz.Items(viz.Get(orD(viz.Get(first, "diagram")), "records")) {
				if viz.Truthy(viz.Get(r, "written")) {
					was[keyOf(viz.Get(r, "register"))] = true
				}
			}
			breaks := []any{}
			for _, r := range recs {
				if was[keyOf(viz.Get(r, "register"))] && !viz.Truthy(viz.Get(r, "written")) {
					breaks = append(breaks, mustGet(r, "register"))
				}
			}
			return vd("written", true, "need", need, "set", cur, "when", viz.Get(orD(viz.Get(rec, "when")), "expr"),
				"breaks", breaks)
		}
		got := viz.Items(viz.Get(orD(viz.Get(rec, "when")), "need"))
		prof := viz.Items(viz.Get(lay, "profile"))
		var nxtSet viz.D
		var nxtPicked []any
		nxt := false
		if len(got) > 0 && i < rounds {
			nxtSet, nxtPicked, nxt = viz.NeedSet(got, prof, cur)
		}
		// часть требует у строки другое значение, чем задали по ходу раньше, – условия не выполнить одним профилем:
		// не качаться между ними
		var clash []any
		seen := map[string]any{}
		for k, v := range given {
			seen[k] = v
		}
		for _, av := range nxtPicked {
			a, v := viz.Items(av)[0], viz.Items(av)[1]
			pk := keyOf(viz.Get(a, "pid"))
			if prev, ok := seen[pk]; ok && !viz.PyEq(prev, v) {
				clash = []any{a, prev, v}
				break
			}
			seen[pk] = v
		}
		if clash != nil && !swapped[keyOf(viz.Get(clash[0], "pid"))] && i < rounds {
			// ветки кода требуют разного: как пользователь – значение, которое требует последняя часть, вместо
			// заданного раньше; один раз на строку – вернулось к прежнему – противоречие
			pid := mustGet(clash[0], "pid")
			swapped[keyOf(pid)] = true
			cur = nxtSet
			kept := []any{}
			for _, a := range need {
				if !viz.PyEq(viz.Get(a, "pid"), pid) {
					kept = append(kept, a)
				}
			}
			need = append(kept, flowOnce(valued(nxtPicked))...)
			for _, av := range nxtPicked {
				a, v := viz.Items(av)[0], viz.Items(av)[1]
				if viz.Truthy(viz.Get(a, "pid")) {
					given[keyOf(mustGet(a, "pid"))] = v
				}
			}
			lay = run(cur)
			continue
		}
		if !nxt || clash != nil {
			rows := py.NewDict[string, any]()
			for _, r := range prof {
				rows.Set(keyOf(mustGet(r, "id")), r)
			}
			rowOf := func(pid any) any {
				r, _ := rows.Get(keyOf(pid))
				return r
			}
			// задано, а проведение прочитало другое: кто сбросил – у строки профиля (by: шаг, который присвоил)
			var tail []any
			for _, a := range got {
				switch {
				case clash != nil && same(a, clash[0]):
					tail = append(tail, with(a, "clash", clash[1], "want", clash[2]))
				case flowKept(a, rows, cur):
					x := with(a, "reset", true)
					if viz.Truthy(viz.Get(orD(rowOf(viz.Get(a, "pid"))), "by")) {
						x.Set("by", mustGet(rowOf(mustGet(a, "pid")), "by"))
					}
					tail = append(tail, x)
				default:
					tail = append(tail, viz.CopyD(a))
				}
			}
			// сбросил под условием над данными на допущениях: чего нет в базе – задать и пересчитать
			if clash == nil && i < rounds {
				if mset, mpicked, ok := flowResetBase(tail, prof, cur); ok {
					cur = mset
					need = append(need, flowOnce(valued(mpicked))...)
					for _, av := range mpicked {
						a, v := viz.Items(av)[0], viz.Items(av)[1]
						given[keyOf(mustGet(a, "pid"))] = v
					}
					lay = run(cur)
					continue
				}
			}
			// сбросил под условием над таблицей базы, которой в профиле не задать (записи регистра): нет данных в базе –
			// причина сброса (missing_by: reset)
			missing := viz.Get(rec, "missing")
			var byReset []any
			if !viz.Truthy(missing) && clash == nil {
				names := map[string]bool{}
				for _, r := range prof {
					if viz.PyEq(viz.Get(r, "kind"), "base") {
						names[keyOf(viz.Get(r, "name"))] = true
					}
				}
				var keys []string
				for _, a := range tail {
					by := orD(viz.Get(a, "by"))
					if !viz.Truthy(viz.Get(a, "reset")) || viz.Truthy(viz.Get(by, "fields")) {
						continue
					}
					for _, k := range viz.Items(viz.Get(by, "assumed")) {
						if ks := viz.PyStr(k); !names[keyOf(strings.TrimPrefix(ks, "таблица:"))] {
							keys = append(keys, ks)
						}
					}
				}
				if len(keys) > 0 {
					byReset = viz.BaseTables(repo, keys)
				}
				if len(byReset) > 0 {
					missing = byReset
				}
			}
			var written any
			if len(got) == 0 {
				written = false
			}
			out := vd("written", written, "need", append(need, flowOnce(tail)...), "set", cur, "breaks", []any{})
			if missing != nil {
				out.Set("missing", missing)
			}
			if len(byReset) > 0 {
				out.Set("missing_by", "reset")
			}
			return out
		}
		cur = nxtSet
		need = append(need, flowOnce(valued(nxtPicked))...)
		for _, av := range nxtPicked {
			a, v := viz.Items(av)[0], viz.Items(av)[1]
			if viz.Truthy(viz.Get(a, "pid")) {
				given[keyOf(mustGet(a, "pid"))] = v
			}
		}
		lay = run(cur)
	}
	return vd("written", nil, "need", need, "set", cur, "breaks", []any{})
}

// orD – v or {}.
func orD(v any) any {
	if !viz.Truthy(v) {
		return canon.Obj{}
	}
	return v
}

// mustGet – d[k]: нет ключа – KeyError.
func mustGet(d any, k string) any {
	switch x := d.(type) {
	case viz.D:
		if v, ok := x.Get(k); ok {
			return v
		}
	case canon.Obj:
		if v, ok := x.Get(k); ok {
			return v
		}
	default:
		py.Throw("TypeError", "'NoneType' object is not subscriptable")
	}
	py.Throw("KeyError", py.ReprStr(k))
	return nil
}

// flowOnce – _once: одна и та же часть условия в нескольких местах кода – один раз.
func flowOnce(parts []any) []any {
	seen := map[string]bool{}
	out := []any{}
	for _, a := range parts {
		pf := viz.Get(a, "pid")
		if !viz.Truthy(pf) {
			pf = viz.Get(a, "f")
		}
		k := keyOf([]any{pf, viz.Get(a, "rel"), viz.Items(viz.Get(a, "v")), viz.Get(a, "value")})
		if !seen[k] {
			seen[k] = true
			out = append(out, a)
		}
	}
	return out
}

// flowResetBase – _reset_base: заданное 1С сбросила до проведения под условием над данными на допущениях – что
// задать в «Нет в базе», чтобы код не сбрасывал (одно булево за пересчёт); пустое поле документа, которое ссылается
// на таблицу объектов базы ключа (by.fields: склад), – «заполнено» → как viz.NeedSet; ok=false – нечего.
func flowResetBase(tail, prof []any, cur viz.D) (viz.D, []any, bool) {
	byname := map[string]any{}
	for _, r := range prof {
		if viz.PyEq(viz.Get(r, "kind"), "base") {
			byname[viz.PyStr(mustGet(r, "name"))] = r
		}
	}
	var keys []string
	seenK := map[string]bool{}
	for _, a := range tail {
		if !viz.Truthy(viz.Get(a, "reset")) {
			continue
		}
		for _, k := range viz.Items(viz.Get(orD(viz.Get(a, "by")), "assumed")) {
			ks := viz.PyStr(k)
			if !seenK[ks] {
				seenK[ks] = true
				keys = append(keys, ks)
			}
		}
	}
	rows := map[string]any{}
	for _, r := range prof {
		rows[keyOf(mustGet(r, "id"))] = r
	}
	var parts []any
	flag := false
	// поле документа, которое ссылается на таблицу объектов базы ключа сброса, пусто (by.fields слоя: склад) – как
	// пользователь, сначала заполнить его
	for _, a := range tail {
		if !viz.Truthy(viz.Get(a, "reset")) {
			continue
		}
		for _, f := range viz.Items(viz.Get(orD(viz.Get(a, "by")), "fields")) {
			r, ok := rows[keyOf(mustGet(f, "id"))]
			if !ok {
				continue
			}
			v := viz.Get(r, "value")
			if viz.Truthy(viz.Get(r, "set")) || !(v == nil || viz.PyEq(v, "не заполнено") || viz.PyEq(v, "пусто") ||
				viz.PyEq(v, "")) || slices.ContainsFunc(parts, func(p any) bool {
				return viz.PyEq(viz.Get(p, "pid"), mustGet(r, "id"))
			}) {
				continue
			}
			k := "attr"
			if viz.PyEq(viz.Get(r, "kind"), "column") {
				k = "row"
			}
			parts = append(parts, vd("f", mustGet(r, "title"), "k", k, "n", mustGet(r, "name"), "pid", mustGet(r, "id"),
				"rel", "заполнено"))
		}
	}
	for _, k := range keys {
		r, ok := byname[strings.TrimPrefix(k, "таблица:")]
		if !ok || viz.Truthy(viz.Get(r, "set")) {
			continue
		}
		part := vd("f", mustGet(r, "title"), "k", "base", "n", mustGet(r, "name"), "pid", mustGet(r, "id"))
		typ, val := viz.Get(r, "type"), viz.Get(r, "value")
		switch {
		case viz.PyEq(typ, "rows") && !viz.PyEq(val, viz.BaseTS[1]):
			parts = append(parts, with(part, "rel", "=", "v", []any{viz.BaseTS[1]}))
		case viz.PyEq(typ, "filled") && (val == nil || viz.PyEq(val, "не заполнено") || viz.PyEq(val, "пусто") ||
			viz.PyEq(val, "")):
			parts = append(parts, with(part, "rel", "заполнено"))
		case viz.PyEq(typ, "bool") && !viz.PyEq(val, "да") && !flag:
			parts = append(parts, with(part, "rel", "да"))
			flag = true
		}
	}
	if len(parts) == 0 {
		return nil, nil, false
	}
	return viz.NeedSet(parts, prof, cur)
}

// flowKept – _kept: часть «что мешает» уже задана в профиле cur тем значением, которое ей нужно, а не выполняется:
// проведение прочитало другое – 1С его сбросила или пересчитала.
func flowKept(a any, rows *py.Dict[string, any], cur viz.D) bool {
	r, _ := rows.Get(keyOf(viz.Get(a, "pid")))
	if !viz.Truthy(r) || viz.NeedValue(a, r) == nil {
		return false
	}
	_, _, ok := viz.NeedSet([]any{a}, rows.Values(), cur)
	return !ok
}

// flowRefused – _refused: слой «Провести»: 1С не провела документ – что она сказала (сообщения шагов с отказом,
// нет таких – сообщения всех шагов; «при некоторых данных» – нет) → [текст]; провела – nil.
func flowRefused(lay viz.D) []any {
	d := orD(viz.Get(lay, "diagram"))
	if !viz.PyEq(viz.Get(d, "end"), "не проведён") {
		return nil
	}
	steps := viz.Items(viz.Get(d, "steps"))
	var said []any
	for _, st := range steps {
		if viz.PyEq(viz.Get(st, "mark"), "отказ") {
			for _, x := range viz.Items(viz.Get(st, "says")) {
				if !viz.Truthy(viz.Get(x, "under")) {
					said = append(said, x)
				}
			}
		}
	}
	if len(said) == 0 {
		for _, st := range steps {
			for _, x := range viz.Items(viz.Get(st, "says")) {
				if viz.PyEq(viz.Get(x, "kind"), "message") && !viz.Truthy(viz.Get(x, "under")) {
					said = append(said, x)
				}
			}
		}
	}
	out := []any{}
	seen := map[string]bool{}
	for _, x := range said {
		t := reRefused.Sub(`\1`, viz.PyStr(mustGet(x, "text")), 0)
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}
