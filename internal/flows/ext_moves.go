// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"slices"
	"strconv"
	"strings"
)

// Записи движений: факт колонки – набор значений, которые код ставил полю в записях набора (без повторов), факт
// «Добавить» – «да». Правка, которая убрала «Движение.Поле = ...» в одной из нескольких записей с тем же значением в
// других (на строку табличной части – несколько записей: приход, взнос, вознаграждение) или убрала одну
// «Движения.Регистр.Добавить()», не меняла ни набора значений, ни «да» – «без изменений», хотя у записи пусто поле или
// записей в регистре меньше. Здесь – факт набора «(записи)»: число записей и поля, которые код поставил не во всех.

// extMoveRows – факт записей набора: («движение», регистр, «Добавить», extMoveRows).
const extMoveRows = "(записи)"

// extMoves – записи наборов прогона: регистр (как в журнале) → записи и поля.
type extMoves struct {
	regs  []any            // регистры по первому событию
	rows  map[string][]any // fkey регистра → записи (uid) по порядку
	cols  map[string][]string
	byCol map[string]map[string]map[string]bool // fkey регистра → поле → записи
	sure  map[string]bool
	svc   map[string]bool // только независимые наборы библиотеки – служебное, как сами движения
}

// extMove – событие move d (Добавить или поле записи) в учёт записей; svc – служебное (независимый набор библиотеки).
func (r *factsRun) extMove(d any, sure, svc bool) {
	op, row := get(d, "op"), get(d, "row")
	if row == nil || !pyEq(op, "Добавить") && !pyEq(op, "поле") {
		return
	}
	m := r.extMv
	if m == nil {
		m = &extMoves{rows: map[string][]any{}, cols: map[string][]string{},
			byCol: map[string]map[string]map[string]bool{}, sure: map[string]bool{}, svc: map[string]bool{}}
		r.extMv = m
	}
	reg := get(d, "reg")
	k := fkey(tup(reg))
	if _, ok := m.rows[k]; !ok {
		m.regs = append(m.regs, reg)
		m.byCol[k] = map[string]map[string]bool{}
		m.sure[k], m.svc[k] = true, true
	}
	m.sure[k], m.svc[k] = m.sure[k] && sure, m.svc[k] && svc
	rk := hkey(row)
	if !containsKey(m.rows[k], rk) {
		m.rows[k] = append(m.rows[k], row)
	}
	if pyEq(op, "поле") {
		col := pstr(get(d, "col"))
		if m.byCol[k][col] == nil {
			m.byCol[k][col] = map[string]bool{}
			m.cols[k] = append(m.cols[k], col)
		}
		m.byCol[k][col][rk] = true
	}
}

// containsKey – среди xs есть значение с hkey k.
func containsKey(xs []any, k string) bool {
	for _, x := range xs {
		if hkey(x) == k {
			return true
		}
	}
	return false
}

// extMovesPut – факты записей наборов: «записей N; поле не во всех: Поле – M, ...».
func (r *factsRun) extMovesPut() {
	m := r.extMv
	if m == nil {
		return
	}
	for _, reg := range m.regs {
		k := fkey(tup(reg))
		n := len(m.rows[k])
		v := "записей " + strconv.Itoa(n)
		var part []string
		for _, col := range m.cols[k] {
			if c := len(m.byCol[k][col]); c < n {
				part = append(part, col+" – "+strconv.Itoa(c))
			}
		}
		if len(part) > 0 {
			slices.Sort(part)
			v += "; поле не во всех: " + strings.Join(part, ", ")
		}
		r.put(tup("движение", reg, "Добавить", extMoveRows), v, m.sure[k], putOpt{call: -1, service: m.svc[k]})
	}
}

// extMovesOnly – изменения прогона (changes, cascade) без следствий другого изменения движений: факта записей регистра,
// у которого видно другое изменение (поле, Записывать, запись набора), и отбора операции набора, которая сама
// появилась или пропала (Прочитать, Записать – rt/ext_set_filter.go).
func extMovesOnly(changes, cascade []any) ([]any, []any) {
	key := func(c any) []any {
		if !pyEq(mustGet(c, "kind"), "движение") {
			return nil
		}
		return list(mustGet(c, "key"))
	}
	rows := func(k []any) bool { return len(k) > 2 && pyEq(k[2], extMoveRows) }
	filter := func(k []any) bool { return len(k) > 2 && pyEq(k[2], "отбор") }
	op := func(k []any) string { return hkey(k[0]) + "\x00" + hkey(k[1]) }
	other, gone := map[string]bool{}, map[string]bool{}
	for _, l := range [][]any{changes, cascade} {
		for _, c := range l {
			k := key(c)
			if len(k) == 0 || rows(k) || filter(k) || truthy(mustGet(c, "service")) {
				continue
			}
			other[hkey(k[0])] = true
			if len(k) > 2 && pyEq(k[2], "") && (pyEq(mustGet(c, "a"), "нет") || pyEq(mustGet(c, "b"), "нет")) {
				gone[op(k)] = true
			}
		}
	}
	keep := func(l []any) []any {
		out := make([]any, 0, len(l))
		for _, c := range l {
			k := key(c)
			if len(k) == 0 || !(rows(k) && other[hkey(k[0])] || filter(k) && gone[op(k)]) {
				out = append(out, c)
			}
		}
		if len(out) == len(l) {
			return l
		}
		return out
	}
	return keep(changes), keep(cascade)
}
