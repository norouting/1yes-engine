// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

// Подпись «при X» сценария формы: в сравнении «Результат = КодВозвратаДиалога.Да» перебор считает значение
// системного перечисления вторым свободным именем, и подпись выходила «при КодВозвратаДиалога.Да = пусто, Результат =
// пусто» – читателю бессмыслица, хотя прогон честный (имена равны: ответ – «Да»). Здесь такая пара (имя, с которым
// значение перечисления сравнивают в коде, – подсказка перебора «link») – одной частью: «Результат =
// КодВозвратаДиалога.Да» или «Результат <> КодВозвратаДиалога.Да»; без пары – как было.

// extSysLinks – значения системных перечислений среди допущений vals → ключ имени, с которым их сравнивают.
func extSysLinks(vals canon.Obj, hints wHints) canon.Obj {
	var out canon.Obj
	for _, kv := range vals {
		if !extSysEnum(kv.K) {
			continue
		}
		for _, h := range hints[kv.K].list() {
			if c, _ := h.c.(string); h.kind == "link" && slices.ContainsFunc(vals, func(x canon.KV) bool { return x.K == c }) {
				out = setKV(out, kv.K, c)
				break
			}
		}
	}
	return out
}

// extLabelParts – части подписи «имя = значение» допущений a.
func extLabelParts(a *WitnessAssume) []string {
	pair := map[string][2]string{} // ключ имени → (знак, имя значения перечисления)
	skip := map[string]bool{}
	for _, kv := range a.Links {
		n, ok := a.Names.Get(kv.K)
		other := pstr(kv.V)
		if _, has := a.Names.Get(other); !ok || !has || pair[other][1] != "" {
			continue
		}
		sign := " <> "
		if string(canon.Encode(getKV(a.Values, kv.K))) == string(canon.Encode(getKV(a.Values, other))) {
			sign = " = "
		}
		pair[other], skip[kv.K] = [2]string{sign, pstr(n)}, true
	}
	var out []string
	for _, kv := range a.Values {
		n, ok := a.Names.Get(kv.K)
		t, try := extTryLabel(kv.K, pstr(n)) // исключение в Попытке – ext_witness_try.go
		switch {
		case !ok || skip[kv.K] || extNotPassed(kv.K, kv.V, a.Values):
		case try:
			if !slices.Contains(out, t) {
				out = append(out, t)
			}
		case pair[kv.K][1] != "":
			out = append(out, pstr(n)+pair[kv.K][0]+pair[kv.K][1])
		default:
			out = append(out, pstr(n)+" = "+WitnessAssumeText(kv.V))
		}
	}
	return out
}

// extSysEnum – ключ имени перебора k – значение системного перечисления («кодвозвратадиалога.да»).
func extSysEnum(k string) bool {
	head, rest, ok := strings.Cut(k, ".")
	if !ok || rest == "" || strings.ContainsAny(rest, ".()[") {
		return false
	}
	if base.SysenumCanon.Has(head) {
		return true
	}
	for _, names := range base.FormEnums {
		if slices.Contains(strings.Fields(names), head) {
			return true
		}
	}
	return false
}

// В цепочке веток по параметрам открытия («Если Параметры.Свойство("Ипотека") ... ИначеЕсли
// Параметры.Свойство("Полная")») путь к правке требует, чтобы предыдущие параметры не были переданы, и подпись
// перечисляла их все: «Параметры.Свойство("Ипотека") = Ложь, ...» – полтора десятка частей о том, что и так верно:
// сценарий открывает форму без параметров (ext_witness_prune.go). Такие части подпись опускает, если остаётся другая.

// extNotPassed – допущение k = v среди vals: свойство параметра формы или ПараметрыЗаписи ложно – как у сценария без
// параметров, а в vals есть допущение не такого вида.
func extNotPassed(k string, v any, vals canon.Obj) bool {
	not := func(k string, v any) bool {
		if v != false {
			return false
		}
		for _, p := range []string{"параметры.", "parameters.", "параметрызаписи.", "writeparameters."} {
			if rest, ok := strings.CutPrefix(k, p); ok {
				return strings.Contains(rest, "свойство(") || strings.Contains(rest, "property(")
			}
		}
		return false
	}
	return not(k, v) && slices.ContainsFunc(vals, func(x canon.KV) bool { return !not(x.K, x.V) })
}
