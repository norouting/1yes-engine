// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
)

// Сценарий формы с изменением поля («изменить: НовыйКонтрагент», ext_reach.go) вводит в поле «заполнено», а «при X»
// ставит реквизиту объекта значение перебора данными сценария – до открытия формы: ввод в поле его перезаписывал, и
// ветка обработчика изменения по новому значению («Если Не ЗначениеЗаполнено(Объект.НовыйКонтрагент) Тогда
// Объект.Доли.Очистить(); ...; Возврат») не исполнялась ни до, ни после правки (бенч мутантов 14:023 – убранный
// Возврат после очистки при пустом поле). Здесь поле, привязанное к такому реквизиту, получает значение перебора:
// пользователь очищает поле или выбирает в нём то значение, при котором правка решает иначе.

// extChangeAttrs – поля, которые меняет сценарий spec, привязанные к реквизиту объекта («Объект.Реквизит»): реквизит
// (нижний регистр) → имя поля; описание формы – на стороне правки, затем до неё.
func extChangeAttrs(before, after *source.Repo, spec Spec) map[string]string {
	out := map[string]string{}
	items := map[string]bool{}
	for _, c := range list(get(spec, "change")) {
		items[pstr(list(c)[0])] = true
	}
	kind, name, _ := strings.Cut(pstr(get(spec, "base")), ".")
	form, _ := get(spec, "form").(string)
	t, ok := source.RuTypes.Get(kind)
	if !ok || len(items) == 0 || form == "" {
		return out
	}
	d, ok := source.TypeDirs.Get(t)
	if !ok {
		return out
	}
	path := d + "/" + name + "/Forms/" + form + "/Ext/Form.xml"
	text, _ := extReadText(after, path)
	if text == "" {
		text, _ = extReadText(before, path)
	}
	root, err := etree.FromText(text)
	if text == "" || err != nil {
		return out
	}
	for el := range root.Iter("") {
		if n, _ := el.Get("name"); items[n] {
			p, _ := el.FindText(logform + "DataPath")
			head, attr, ok := strings.Cut(py.Strip(p), ".")
			if h := py.Lower(head); ok && (h == "объект" || h == "object") && attr != "" &&
				!strings.Contains(attr, ".") {
				out[py.Lower(attr)] = n
			}
		}
	}
	return out
}

// extChangeData – ввод сценария change, в котором поля attrs (extChangeAttrs) вместо «заполнено» получают значения
// перебора data; typed – реквизиты (нижний регистр), чьё значение стало вводом.
func extChangeData(change []any, data canon.Obj, attrs map[string]string) ([]any, map[string]bool) {
	typed := map[string]bool{}
	if len(attrs) == 0 {
		return change, typed
	}
	out := make([]any, len(change))
	for i, c := range change {
		out[i] = c
		p := list(c)
		if !pyEq(p[1], Filled) {
			continue
		}
		for _, kv := range data {
			k := py.Lower(kv.K)
			if attrs[k] != pstr(p[0]) || pyEq(kv.V, Filled) {
				continue
			}
			switch kv.V.(type) {
			case []any, []canon.Obj: // строки табличной части – не значение поля
				continue
			}
			out[i], typed[k] = []any{p[0], kv.V}, true
			break
		}
	}
	return out, typed
}
