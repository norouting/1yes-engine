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
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
)

// Состояние формы, которое ставит обработчик изменения другого поля: «Флаг = Ложь» при создании формы, «Флаг =
// Истина» – в обработчике изменения поля А, а читает его обработчик изменения поля Б («Если Объект.Ссылка.Пустая() И
// Не Флаг Тогда <пересобрать наименование>»). Данные сценария ставятся до открытия, и обработчик создания их
// перезаписывает (extFormState), допущение известного не перекрывает – ветка, где правка решает иначе, не исполнялась
// ни в одном прогоне (бенч мутантов 06.11, набор 25:015). Пользователь доходит до такого состояния, изменив поле А.
// Здесь, если реквизиту формы без поля обработчик открытия формы что-то присваивает, а значение перебора литералом
// присваивает обработчик изменения поля формы (не процедура правки), сценарий сначала вводит в это поле «заполнено»,
// затем – свои изменения.

// extFormCreate – обработчики событий формы, которые исполняются при её открытии, по стандартным именам.
var extFormCreate = []string{"присозданиинасервере", "приоткрытии", "причтениинасервере"}

// extFormOnChange – обработчики изменения полей формы модуля path (ключ процедуры → имя поля) и обработчики событий
// открытия формы (OnCreateAtServer, OnOpen, OnReadAtServer; и по стандартным именам – extFormCreate).
func extFormOnChange(r *source.Repo, path string) (map[string]string, map[string]bool) {
	onChange, create := map[string]string{}, map[string]bool{}
	for _, p := range extFormCreate {
		create[p] = true
	}
	text, ok := extReadText(r, strings.TrimSuffix(path, "/Module.bsl")+".xml")
	if !ok || text == "" {
		return onChange, create
	}
	root, err := etree.FromText(text)
	if err != nil {
		return onChange, create
	}
	for _, ev := range root.FindAll(logform + "Events/" + logform + "Event") {
		if n, _ := ev.Get("name"); n == "OnCreateAtServer" || n == "OnOpen" || n == "OnReadAtServer" {
			create[py.Lower(py.Strip(ev.Text))] = true
		}
	}
	for el := range root.Iter("") {
		name, _ := el.Get("name")
		if name == "" || el == root {
			continue
		}
		for _, ev := range el.FindAll(logform + "Events/" + logform + "Event") {
			h := py.Lower(py.Strip(ev.Text))
			if n, _ := ev.Get("name"); n == "OnChange" && onChange[h] == "" {
				onChange[h] = name
			}
		}
	}
	return onChange, create
}

// extStateChange – изменения полей перед изменениями сценария change: допущения vals дают реквизиту формы без поля
// (attrs) значение, которое литералом присваивает обработчик изменения поля (onChange; sets – extModuleSets), не
// процедура правки proc, а обработчик открытия формы (create) реквизиту что-то присваивает. Второе – реквизит → поле.
func extStateChange(vals canon.Obj, attrs map[string]string, sets map[string]map[string][]any,
	onChange map[string]string, create map[string]bool, proc string, change []any) ([]any, map[string]string) {
	var out []any
	fields := map[string]string{}
	in := func(field string) bool {
		return slices.ContainsFunc(append(slices.Clone(change), out...), func(c any) bool {
			return pstr(list(c)[0]) == field
		})
	}
	for _, kv := range vals {
		switch kv.V.(type) {
		case bool, int64, string:
		default:
			continue
		}
		if _, ok := attrs[kv.K]; !ok {
			continue
		}
		ps := make([]string, 0, len(sets[kv.K]))
		opened := false
		for p := range sets[kv.K] {
			ps = append(ps, p)
			opened = opened || create[p]
		}
		if !opened {
			continue // данные сценария до открытия никто не перезаписывает – extFormState
		}
		slices.Sort(ps)
		for _, p := range ps {
			field, ok := onChange[p]
			if !ok || p == py.Lower(proc) || !slices.Contains(sets[kv.K][p], any(kv.V)) || in(field) {
				continue
			}
			out = append(out, []any{field, Filled})
			fields[kv.K] = field
			break
		}
	}
	return out, fields
}
