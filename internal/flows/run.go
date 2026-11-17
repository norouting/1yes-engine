// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/scenario.py (итог run), engine/core/rt/trace.py (журнал этапов – как его читают flows)
package flows

import (
	"fmt"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
)

// Spec – сценарий (словарь Python, порядок ключей – как задал вызывающий): base, form, existing, data, change, press,
// write, post, load, session_date, fo, fo_consts, rights, code, assume, flow (docstring scenario.run). Значения –
// канонического вида; {**spec, k: v} – with.
type Spec = canon.Obj

// Run – итог scenario.run: результат formcode.run (канонического вида, журнал – "trace") и что о сценарии знает
// сводка. Нулевое значение поля – ключа нет (Brief читает их через get(...) or ...).
type Run struct {
	Result     canon.Obj
	Spec       Spec
	Repo       *source.Repo
	Type, Name string
	Form       any // имя формы; nil – None (прогон «из кода» без формы)
	FormOrigin string
	FoNotes    []string
	Registers  []string  // регистры движений документа («AccumulationRegister.Имя»)
	Attrs      []string  // реквизиты объекта
	AttrTypes  canon.Obj // реквизит → [типы]
	TsTypes    canon.Obj // ТЧ → {колонка: [типы]}
	FoLists    canon.Obj // элемент → [[опции]]
	FoHidden   canon.Obj // элемент → [опции] – скрыт опциями
	Took       float64
}

// TProc – процедура журнала: [модуль, имя, строка объявления | None, расширение].
type TProc struct {
	Mod    int
	Name   string
	Decl   int
	DeclOK bool // строка объявления известна (иначе None)
	Ext    string
}

// TCalls – вызовы столбцами (calls[столбец][номер вызова]).
type TCalls struct {
	Proc, Parent, Line, Stage, Maybe, Status []int
}

// TEvent – событие журнала: [вызов, этап, вид, строка, «может быть», данные].
type TEvent struct {
	Call, Stage int
	Kind        string
	Line        int
	Maybe       int
	D           canon.Obj
}

// Trace – журнал этапов (result["trace"]) в разобранном виде; Raw – целиком.
type Trace struct {
	Modules [][2]string
	Procs   []TProc
	Calls   TCalls
	Status  []string
	Stages  []canon.Obj
	Events  []TEvent
	Texts   any
	Raw     canon.Obj
}

// TraceOf – журнал из результата formcode.run канонического вида.
func TraceOf(res canon.Obj) (*Trace, error) {
	raw, ok := get(res, "trace").(canon.Obj)
	if !ok {
		return nil, fmt.Errorf("нет журнала этапов")
	}
	t := &Trace{Raw: raw, Texts: get(raw, "texts")}
	for _, m := range list(get(raw, "modules")) {
		x := list(m)
		t.Modules = append(t.Modules, [2]string{pstr(x[0]), pstr(x[1])})
	}
	procs, evs := list(get(raw, "procs")), list(get(raw, "events"))
	if len(procs) > 0 { // место – сразу (событий у прогона – сотни тысяч)
		t.Procs = make([]TProc, 0, len(procs))
	}
	if len(evs) > 0 {
		t.Events = make([]TEvent, 0, len(evs))
	}
	for _, p := range procs {
		x := list(p)
		pr := TProc{Mod: toInt(x[0]), Name: pstr(x[1]), Ext: gstr(x[3])}
		if x[2] != nil {
			pr.Decl, pr.DeclOK = toInt(x[2]), true
		}
		t.Procs = append(t.Procs, pr)
	}
	c := get(raw, "calls")
	col := func(k string) []int {
		xs := list(get(c, k))
		out := make([]int, len(xs))
		for i, x := range xs {
			out[i] = toInt(x)
		}
		return out
	}
	t.Calls = TCalls{Proc: col("proc"), Parent: col("parent"), Line: col("line"), Stage: col("stage"),
		Maybe: col("maybe"), Status: col("status")}
	for _, s := range list(get(raw, "status")) {
		t.Status = append(t.Status, pstr(s))
	}
	for _, s := range list(get(raw, "stages")) {
		o, _ := s.(canon.Obj)
		t.Stages = append(t.Stages, o)
	}
	for _, e := range evs {
		x := list(e)
		d, _ := x[5].(canon.Obj)
		stage := -1
		if x[1] != nil {
			stage = toInt(x[1])
		}
		t.Events = append(t.Events, TEvent{Call: toInt(x[0]), Stage: stage, Kind: pstr(x[2]), Line: toInt(x[3]),
			Maybe: toInt(x[4]), D: d})
	}
	return t, nil
}

// gstr – строка или "" (None).
func gstr(v any) string {
	s, _ := v.(string)
	return s
}

// RunFromCanon – Run из словаря итога scenario.run канонического вида (ключи – как у Python; repo – отдельно):
// эталоны тестов, кеш результатов прогонов.
func RunFromCanon(o canon.Obj, repo *source.Repo) *Run {
	strs := func(k string) []string {
		var out []string
		for _, x := range list(get(o, k)) {
			out = append(out, pstr(x))
		}
		return out
	}
	obj := func(k string) canon.Obj {
		x, _ := get(o, k).(canon.Obj)
		return x
	}
	res, _ := get(o, "result").(canon.Obj)
	spec, _ := get(o, "spec").(canon.Obj)
	took, _ := get(o, "took").(float64)
	return &Run{Result: res, Spec: spec, Repo: repo, Type: gstr(get(o, "type")), Name: gstr(get(o, "name")),
		Form: get(o, "form"), FormOrigin: gstr(get(o, "form_origin")), FoNotes: strs("fo_notes"),
		Registers: strs("registers"), Attrs: strs("attrs"), AttrTypes: obj("attr_types"), TsTypes: obj("ts_types"),
		FoLists: obj("fo_lists"), FoHidden: obj("fo_hidden"), Took: took}
}
