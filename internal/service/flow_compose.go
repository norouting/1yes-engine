// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/flow_logic.py (compose_layer, _user_settings, dcs_parse)
package service

import (
	"crypto/sha1"
	"encoding/hex"
	"strings"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/forms"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/viz"
)

// лента «Сформировать» – в памяти процесса (_LAYERS): ключ – конфигурация, коммит графа, подпись кода, отчёт, подпись
// данных, дата сеанса, версия ленты
type composeKey struct {
	repo, sha, sig, name, dsig, sdate string
	v                                 int
}

var (
	composeMu     sync.Mutex
	composeLayers = map[composeKey]viz.D{}
	// сверх оракула (ext_report.go): опции, которые прочитал код отчёта, – у ленты в памяти процесса
	composeFoRead = map[composeKey][]string{}
)

// composeLayer – compose_layer: лента «Сформировать» отчёта ref («Отчет.Имя»): форма отчёта открывается на базе
// примера (records – записи примера: история базы – документы, записи регистров сведений, регламентные задания;
// константы – «Константы.Имя») и формируется (forms.LogicRun, compose: core/rt/dcs_compose.go); лента –
// viz.ComposeBuild. settings – ввод пользователя в панели отчёта {идентификатор пользовательской настройки | имя
// параметра: значение}; параметр «Стандартный период» варианта без значения, которого пользователь не задал, –
// квартал даты сеанса (так пользователь формирует отчёт из меню: период он задаёт сам). Итог ядра – кеш на диске на
// коммит графа, подпись кода, данные и дату; лента – в памяти процесса. records, date, settings, opened – значения
// JSON запроса (nil – None).
func (s *Server) composeLayer(repo *source.Repo, ref string, records, date, settings, opened any) viz.D {
	out, _ := s.composeLayerFo(repo, ref, records, date, settings, opened, nil)
	return out
}

// composeLayerFo – composeLayer и сверх оракула (base.Ext; ext_report.go): fo – опции set.fo тела поверх продукта
// (nil – нет), параметры и отбор панели 1Yes в settings по имени (extReportSettings); второе значение – опции, которые
// прочитал код отчёта. Без них – composeLayer как есть.
func (s *Server) composeLayerFo(repo *source.Repo, ref string, records, date, settings, opened any,
	fo canon.Obj) (viz.D, []string) {
	t, name, _ := strings.Cut(ref, ".")
	if t != "Отчет" && t != "Report" {
		py.Throw("ValueError", "лента «Сформировать» – только у отчёта")
	}
	sdate := pyDate(date)
	if sdate == "" || reSDate.FullMatch(sdate) == nil {
		sdate = s.sessionDate()
	}
	recs := pyDictOf(records)
	consts, sets := canon.Obj{}, canon.Obj{}
	for _, kv := range recs {
		if low := py.Lower(py.Strip(kv.K)); strings.HasPrefix(low, "константы.") || strings.HasPrefix(low, "constants.") {
			consts = setObj(consts, kv.K, kv.V)
		} else {
			sets = setObj(sets, kv.K, kv.V)
		}
	}
	xml, _, err := repo.ObjectXML("Report", name)
	throw(err)
	schema, err := dcs.Load(repo, "Report", name, xml)
	throw(err)
	if schema == nil && base.Ext {
		// сверх оракула (conform/EXT.md): у Python – AttributeError и 500 на каждый такой отчёт
		py.Throw("ValueError", "у отчёта нет основной схемы компоновки: его результат выводит код – ленту «Сформировать» "+
			"строят по схеме")
	}
	data := append(canon.Obj{}, consts...)
	var extData canon.Obj
	if base.Ext {
		settings, extData = extReportSettings(schema, settings)
	}
	for _, kv := range userSettings(schema, settings, sdate) {
		data = setObj(data, "Настройки."+kv.K, kv.V)
	}
	for _, kv := range extData {
		data = setObj(data, "Настройки."+kv.K, kv.V)
	}
	sigOf := []any{sets, data, opened}
	if base.Ext && len(fo) > 0 {
		sigOf = append(sigOf, fo) // сверх оракула: опции set.fo – другой итог
	}
	h := sha1.Sum(canon.PyDumps(sigOf, true))
	dsig := hex.EncodeToString(h[:])[:12]
	key := composeKey{repo.Name, repo.Sha, scenarioSig(), name, dsig, sdate, viz.ComposeVersion}
	// сверх оракула (ext_report.go): записи из базы клиента – мимо кеша, и на диске, и в памяти процесса
	nodisk := s.noDisk()
	if !nodisk {
		composeMu.Lock()
		hit, ok := composeLayers[key]
		read := composeFoRead[key]
		composeMu.Unlock()
		if ok {
			return hit, read
		}
	}
	got, err := s.vizCached(repo, "_viz/compose_"+key.sig+"_"+name+"_"+dsig+"_"+sdate+".json", func() (any, error) {
		var out any
		e := base.CatchAny(func() {
			f, _ := forms.FromJSON(canon.O("base", "Отчет."+name, "sample", true, "session_date", sdate, "data", data,
				"sample_records", sets, "compose", true)).(forms.D)
			var setFo forms.D
			if base.Ext && len(fo) > 0 {
				setFo, _ = forms.FromJSON(fo).(forms.D)
			}
			_, _, r, read := forms.LogicRunFo(repo.Name, f, setFo)
			notes := []any{}
			for _, n := range viz.Items(forms.Canon(forms.Get(r, "sample_notes"))) {
				if ns, ok := n.(string); ok && strings.HasPrefix(ns, "история базы") {
					notes = append(notes, ns)
				}
			}
			out = canon.O("compose", forms.Canon(forms.Get(r, "compose")), "notes", notes)
			if base.Ext {
				fr := []any{}
				for _, n := range read {
					fr = append(fr, n)
				}
				out = append(out.(canon.Obj), canon.KV{K: "fo_read", V: fr})
			}
		})
		if e != nil {
			return nil, e
		}
		return out, nil
	})
	throw(err)
	// значения опций не получены: развилка по опции – «не известна»
	foVals := py.NewDict[string, any]()
	_ = base.CatchAny(func() {
		if v, err := repo.FOValues(); err == nil && v != nil && v.Values != nil {
			foVals = v.Values
		}
	})
	if base.Ext && len(fo) > 0 {
		foVals = foVals.Copy() // сверх оракула: опции set.fo – и у развилок ленты
		for _, kv := range fo {
			foVals.Set(kv.K, kv.V)
		}
	}
	op, _ := opened.(string)
	out, err := viz.ComposeBuild(repo, name, viz.FromJSON(get(got, "compose")), foVals, op, viz.FromJSON(recs))
	throw(err)
	hist := get(got, "notes")
	if !truthy(hist) {
		hist = []any{}
	}
	mustGet(out, "diagram").(viz.D).Set("history", viz.FromJSON(hist))
	var read []string
	for _, n := range listOf(get(got, "fo_read")) {
		if ns, ok := n.(string); ok {
			read = append(read, ns)
		}
	}
	if !nodisk {
		composeMu.Lock()
		composeLayers[key] = out
		composeFoRead[key] = read
		composeMu.Unlock()
	}
	return out, read
}

// userSettings – _user_settings: ввод пользователя в панели отчёта → {идентификатор пользовательской настройки:
// значение}: по идентификатору или имени параметра данных варианта; «Стандартный период» без значения в варианте и без
// ввода – квартал даты сеанса.
func userSettings(schema *dcs.Schema, settings any, sdate string) canon.Obj {
	if schema == nil {
		py.Throw("AttributeError", "'NoneType' object has no attribute 'variant'")
	}
	var params []*base.Setting
	if variant := schema.Variant(nil); variant != nil {
		params = dcs.ParseSettings(variant.Settings, schema).Params
	}
	out := canon.Obj{}
	low := canon.Obj{}
	for _, kv := range pyItems(settings) {
		low = setObj(low, py.Lower(kv.K), kv.V)
	}
	for _, p := range params {
		if p.ID == "" {
			continue
		}
		v, ok := low.Get(py.Lower(p.ID))
		if !ok {
			v, _ = low.Get(py.Lower(p.Name))
		}
		empty := p.Value == nil
		if !empty {
			nl, _ := p.Value.Get(dcs.NIL)
			empty = nl == "true"
		}
		if v == nil && len(p.Types) == 1 && p.Types[0] == "v8:StandardPeriod" && empty {
			y, m, d := reSDateParts(sdate)
			dt := base.NewPyDT(y, m, d, 0, 0, 0)
			q0 := time.Date(dt.Year(), time.Month((dt.Month()-1)/3*3+1), 1, 0, 0, 0, 0, time.UTC)
			q1 := q0.AddDate(0, 3, -1)
			v = q0.Format("02.01.2006") + " - " + q1.Format("02.01.2006")
		}
		if v != nil {
			out = setObj(out, p.ID, v)
		}
	}
	return out
}

// pyDate – дата страницы для re.fullmatch: nil – ""; не строка – TypeError Python.
func pyDate(v any) string {
	if v == nil {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		py.Throw("TypeError", "expected string or bytes-like object, got '"+pyTypeName(v)+"'")
	}
	return s
}

// reSDateParts – части даты ГГГГ-ММ-ДД (date.fromisoformat; календарь проверяет base.NewPyDT).
func reSDateParts(s string) (int, int, int) {
	n := func(a string) int {
		x := 0
		for _, c := range a {
			x = x*10 + int(c-'0')
		}
		return x
	}
	return n(s[:4]), n(s[5:7]), n(s[8:10])
}

// pyDictOf – dict(x or {}) у значения JSON запроса и строковые ключи (k.strip()): объект – как есть; пусто – {};
// строка, число, массив – ошибки Python (массив пар – словарь).
func pyDictOf(v any) canon.Obj {
	if o, ok := v.(canon.Obj); ok {
		return o
	}
	if !truthy(v) {
		return canon.Obj{}
	}
	x, ok := v.([]any)
	if !ok {
		if _, ok := v.(string); ok {
			py.Throw("ValueError", "dictionary update sequence element #0 has length 1; 2 is required")
		}
		py.Throw("TypeError", "'"+pyTypeName(v)+"' object is not iterable")
	}
	out := canon.Obj{}
	var bad any
	for i, e := range x {
		var pair []any
		switch y := e.(type) {
		case []any:
			pair = y
		case string:
			for _, c := range y {
				pair = append(pair, string(c))
			}
		default:
			py.Throw("TypeError", "cannot convert dictionary update sequence element #"+itoa(i)+" to a sequence")
		}
		if len(pair) != 2 {
			py.Throw("ValueError", "dictionary update sequence element #"+itoa(i)+" has length "+itoa(len(pair))+
				"; 2 is required")
		}
		switch k := pair[0].(type) {
		case string:
			out = setObj(out, k, pair[1])
		case []any, canon.Obj:
			py.Throw("TypeError", "unhashable type: '"+pyTypeName(k)+"'")
		default:
			if bad == nil {
				bad = canon.O("k", k)
			}
		}
	}
	if bad != nil {
		py.Throw("AttributeError", "'"+pyTypeName(get(bad, "k"))+"' object has no attribute 'strip'")
	}
	return out
}
