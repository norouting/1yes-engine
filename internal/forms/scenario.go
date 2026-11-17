// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/flow_logic.py (scenario, _movements – сценарий объекта со сводкой; слой схемы – internal/service)
package forms

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// ScenarioRuns – RUNS: сценарии слоя логики схем.
var ScenarioRuns = []string{"write", "post"}

// scenarioWriteAssume – WRITE_ASSUME: «Записать» – в режиме допущений («пустая база»), как «Провести».
const scenarioWriteAssume = true

// scenarioRows – ROWS: профиль у табличной части, которую пришлось заполнить.
var scenarioRows = []string{"есть строка", "нет строк"}

// FlowScenario – scenario: сценарий объекта base («Документ.Имя») → {run, summary, first?, checked?, entered?, flipped?,
// movements?, set?}: summary – сводка logic.run; у «Провести» first – что пришлось ввести пользователю, чтобы
// провести, checked – что 1С проверит при проведении, entered – что он ввёл в форму, flipped – перевёрнутые
// допущения, movements – записи регистров; values ([[реквизит, значение]]), fo и assume – профиль аналитика (set – он
// же в ответе); sdate – дата сеанса («ГГГГ-ММ-ДД»; "" – нет); mk (make) – новый копированием или вводом на основании (nil –
// «Создать»).
func FlowScenario(repoName, baseRef, run string, fo D, values any, assume D, sdate string, mk any) D {
	if run != "write" && run != "post" {
		py.Throw("ValueError", "сценарий – "+strings.Join(ScenarioRuns, " или "))
	}
	var asked []any
	for _, nv := range items(values) {
		v := at(nv, 1)
		if v == nil {
			v = ""
		}
		asked = append(asked, newL(pyStr(at(nv, 0)), v))
	}
	prof := newD()
	if len(asked) > 0 {
		prof.Set("values", newL(asked...))
	}
	if fo != nil && fo.Len() > 0 {
		prof.Set("fo", dcopy(fo))
	}
	if assume != nil && assume.Len() > 0 {
		prof.Set("assume", dcopy(assume))
	}
	out := newD("run", run)
	if prof.Len() > 0 {
		out.Set("set", prof)
	}
	// строки табличной части – не ввод поля: только «добавлять ли строку»; «ТЧ.Колонка» – значение колонки строки
	rows := newD()
	for _, nv := range asked {
		if v := at(nv, 1); strIn(v, scenarioRows) {
			rows.Set(pyStr(at(nv, 0)), v)
		}
	}
	cols := newD()
	var given []any
	for _, nv := range asked {
		n, v := pyStr(at(nv, 0)), at(nv, 1)
		if strIn(v, scenarioRows) {
			continue
		}
		if t, c, _ := strings.Cut(n, "."); c != "" {
			x, ok := cols.Get(t)
			if !ok {
				x = newD()
				cols.Set(t, x)
			}
			x.(D).Set(c, v)
		} else {
			given = append(given, newL(n, v))
		}
	}
	fw := newD("base", baseRef, "write", true)
	if sdate != "" {
		fw.Set("session_date", sdate)
	}
	if len(given) > 0 {
		fw.Set("change", newL(given...))
	}
	if truthy(mk) {
		fw.Set("make", mk)
	}
	if run == "write" && scenarioWriteAssume {
		fw = with(fw, "movements", true, "assume", dcopy(assume))
	}
	if run == "write" {
		summary, _, r := LogicRun(repoName, fw, fo)
		res := dcopy(out)
		res.Set("summary", summary)
		if truthy(get(r, "made")) {
			res.Set("made", idx(r, "made"))
		}
		return res
	}
	f0 := newD("base", baseRef, "write", "post", "movements", true, "assume", dcopy(assume), "input", true)
	if sdate != "" {
		f0.Set("session_date", sdate)
	}
	if len(given) > 0 {
		f0.Set("change", newL(given...))
	}
	if truthy(mk) {
		f0.Set("make", mk)
	}
	var noRows []string
	for t, v := range rows.All() {
		if pyEq(v, "нет строк") {
			noRows = append(noRows, t)
		}
	}
	s, j, r, done := PostAsUser(repoName, f0, fo, 4, cols, noRows)
	m := Prepare(repoName, f0, fo, j).Meta
	inTS := func(n string) bool { return m.TS != nil && m.TS.Has(n) }
	var head, tabs []string
	for _, x := range items(get(done, "filled")) {
		n, v := pyStr(at(x, 0)), at(x, 1)
		if inTS(n) || isD(v) {
			tabs = append(tabs, n)
		} else {
			head = append(head, n)
		}
	}
	var names []string
	seen := map[string]bool{}
	for _, n := range append(append([]string{}, head...), tabs...) {
		k := n
		if t, _, _ := strings.Cut(n, "."); inTS(t) {
			k = t
		}
		if !seen[k] {
			seen[k] = true
			names = append(names, k)
		}
	}
	syn := func(n string) string {
		t, c, _ := strings.Cut(n, ".")
		if inTS(t) {
			ts, _ := m.TS.Get(t)
			if c == "" {
				if ts.Synonym != "" {
					return ts.Synonym
				}
				return t
			}
			if ts.Cols != nil {
				if a, ok := ts.Cols.Get(c); ok && a != nil && a.Synonym != "" {
					return a.Synonym
				}
			}
			return c
		}
		a, ok := m.Attrs.Get(n)
		if !ok {
			return source.Humanize(n) // таблица значений формы («Продукция по датам»)
		}
		if a != nil && a.Synonym != "" {
			return a.Synonym
		}
		return n
	}
	res := dcopy(out)
	res.Set("summary", s)
	if len(names) > 0 {
		var nf []string
		seenS := map[string]bool{}
		for _, n := range head {
			if x := syn(n); !seenS[x] {
				seenS[x] = true
				nf = append(nf, x)
			}
		}
		noR := make([]string, 0, len(tabs))
		for _, t := range tabs {
			noR = append(noR, syn(t))
		}
		res.Set("first", newD("not_filled", strs(nf), "no_rows", strs(noR), "change_names", strs(names)))
	}
	res.Set("checked", or(get(done, "checked"), newL()))
	res.Set("entered", or(get(r, "entered"), newL()))
	res.Set("flipped", or(get(done, "flipped"), newL()))
	if truthy(get(r, "made")) {
		res.Set("made", idx(r, "made"))
	}
	res.Set("movements", scenarioMovements(get(r, "movements")))
	return res
}

// scenarioMovements – _movements: записи регистров движений (core movements) → для слоя: регистр, записан ли,
// записи, неполные ли, откуда значения полей, «не записан» по допущению, кто пишет, условия, реквизиты шапки, части
// запроса без строк, кто присвоил колонки строк.
func scenarioMovements(mv any) L {
	out := newL()
	for _, m := range items(mv) {
		d := newD("register", get(m, "register"), "written", get(m, "written"), "rows", get(m, "rows"))
		if truthy(get(m, "partial")) {
			d.Set("partial", true)
		}
		if truthy(get(m, "maybe")) {
			d.Set("maybe", true)
		}
		if truthy(get(m, "parts")) {
			d.Set("parts", idx(m, "parts"))
		}
		if get(m, "assumed") != nil {
			d.Set("assumed", idx(m, "assumed"))
		}
		for _, k := range []string{"by", "when", "doc", "empty", "set_by"} {
			if truthy(get(m, k)) {
				d.Set(k, idx(m, k))
			}
		}
		out.Append(d)
	}
	return out
}
