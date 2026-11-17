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
	"github.com/1yes-pro/engine/internal/py"
)

// ДополнительныеСвойства записываемого объекта ставит вызывающий код («Объект.ДополнительныеСвойства.Вставить("Х",
// ...)» перед Записать, форма в ПередЗаписьюНаСервере), а модуль объекта ветвится по ним («Если
// ДополнительныеСвойства.Свойство("Х") И ЗначениеЗаполнено(ДополнительныеСвойства.Х) Тогда»). Перебор значений правки
// находит такое значение, но допущение ядру известного не перекрывает: у объекта сценария ДополнительныеСвойства –
// известная пустая структура, и ветка правки не исполнялась ни в одном контексте. Здесь значение перебора – ключом Х в
// ДополнительныеСвойства сценария кода (props контекста, как у вызова, который их ставит): Свойство("Х") = Истина –
// ключ со значением «заполнено», «ДополнительныеСвойства.Х» – значение перебора.

// extPropsPrefixes – начала имени перебора: ДополнительныеСвойства объекта модуля.
var extPropsPrefixes = []string{"дополнительныесвойства.", "additionalproperties.",
	"этотобъект.дополнительныесвойства.", "thisobject.additionalproperties."}

// extPropsOf – ДополнительныеСвойства сценария кода из допущений перебора a: ключ → значение.
func extPropsOf(a *WitnessAssume) canon.Obj {
	var out canon.Obj
	for _, kv := range a.Values {
		rest := ""
		for _, p := range extPropsPrefixes {
			if strings.HasPrefix(kv.K, p) {
				rest = kv.K[len(p):]
				break
			}
		}
		if rest == "" {
			continue
		}
		name, val := "", kv.V
		if arg, ok := strings.CutPrefix(rest, "свойство('"); ok || strings.HasPrefix(rest, "property('") {
			if !ok {
				arg = strings.TrimPrefix(rest, "property('")
			}
			arg, ok = strings.CutSuffix(arg, "')")
			if !ok || kv.V != true || strings.ContainsAny(arg, "'.()") {
				continue
			}
			name, val = arg, "заполнено"
		} else if !strings.ContainsAny(rest, ".()[") {
			if n, ok := a.Names.Get(kv.K); ok {
				_, name = extPropsCut(pstr(n))
			}
		}
		if name == "" || val == nil {
			continue
		}
		if !slices.ContainsFunc(out, func(x canon.KV) bool { return py.Lower(x.K) == py.Lower(name) }) {
			out = append(out, canon.KV{K: name, V: val})
		}
	}
	return out
}

// extPropsCut – «ДополнительныеСвойства.Имя» как в коде → (начало, Имя).
func extPropsCut(s string) (string, string) {
	i := strings.LastIndexByte(s, '.')
	if i < 0 {
		return "", ""
	}
	return s[:i], s[i+1:]
}

// extInpProps – сценарий out входа контекста inp (impWith) с ДополнительныеСвойства перебора inp["props"]: только
// сценарий кода объекта obj входа.
func extInpProps(out Spec, inp canon.Obj, obj string) Spec {
	p, _ := get(inp, "props").(canon.Obj)
	if !base.Ext || len(p) == 0 || py.Lower(pstr(mustGet(out, "base"))) != py.Lower(obj) {
		return out
	}
	if code, ok := get(out, "code").(canon.Obj); ok {
		return set(out, "code", extWithProps(code, p))
	}
	return out
}

// extWithProps – сценарий кода code (spec["code"]) с ключами ДополнительныеСвойства props, которых он не ставит сам.
func extWithProps(code, props canon.Obj) canon.Obj {
	own, _ := get(code, "props").(canon.Obj)
	merged := slices.Clone(own)
	for _, kv := range props {
		if !slices.ContainsFunc(own, func(x canon.KV) bool { return py.Lower(x.K) == py.Lower(kv.K) }) {
			merged = append(merged, kv)
		}
	}
	return set(slices.Clone(code), "props", merged)
}
