// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"maps"
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
)

// Реквизит формы, который ставит команда: «Было = Отметка; СнятьОтметки(); Отметка = НЕ Было» в обработчике команды
// «Отметить», а правка в процедуре, до которой доходит другая команда («Назначить») или запись, читает «Если НЕ
// Отметка И ... Тогда». При открытии реквизит – Ложь (его ставит обработчик открытия или процедура, которую тот
// вызывает), допущение перебора «Отметка = Истина» известного не перекрывает, и ветка, где правка решает иначе, не
// исполнялась ни в одном прогоне (бенч мутантов 09.11, набор 81:005). Пользователь доходит до такого состояния, нажав
// команду, которая ставит реквизит. Здесь, если допущение даёт реквизиту формы без поля значение, которое литералом
// присваивает (extModuleSets) или переключает (extModuleToggles; если модуль где-то ставит реквизиту литералом обратное
// значение – иначе переключение его не даст) обработчик команды формы – не процедура правки, –
// сценарий нажимает эту команду перед каждым своим нажатием, а без нажатий – перед записью: команды таких форм
// сбрасывают отметки друг друга, и состояние должно дожить до команды, которая доходит до правки. Поэтому и сама
// команда не должна ломать остальные допущения прогона (extSetterFits): «при Первая = Ложь, Третья = Истина» – нажатие
// «Третья», а не первой по имени команды, которая ставит Первая = Ложь и заодно снимает Третью (бенч мутантов 206:008:
// удалённую ветку «ИначеЕсли Третья» не открывал ни один прогон).

// extFormCommands – команды формы модуля path по обработчику: ключ процедуры → имена команд (Form.xml, Commands).
func extFormCommands(r *source.Repo, path string) map[string][]string {
	out := map[string][]string{}
	text, ok := extReadText(r, strings.TrimSuffix(path, "/Module.bsl")+".xml")
	if !ok || text == "" {
		return out
	}
	root, err := etree.FromText(text)
	if err != nil {
		return out
	}
	for _, c := range root.FindAll(logform + "Commands/" + logform + "Command") {
		name, _ := c.Get("name")
		if a, ok := c.FindText(logform + "Action"); ok && name != "" {
			k := py.Lower(py.Strip(a))
			out[k] = append(out[k], name)
		}
	}
	return out
}

// extSetterPress – нажатия сценария press с командой-установщиком: допущения vals дают реквизиту формы без поля
// (attrs) значение, которое литералом ставит (sets – extModuleSets) или переключает (toggles – extModuleToggles)
// обработчик команды (cmds – extFormCommands), не процедура правки proc. Второе – имя команды; ложь – такой команды нет.
func extSetterPress(press []any, vals canon.Obj, attrs map[string]string, sets map[string]map[string][]any,
	toggles map[string][]string, cmds map[string][]string, proc string) ([]any, string, bool) {
	for _, kv := range vals {
		if _, ok := attrs[kv.K]; !ok {
			continue
		}
		var ps []string
		for p, vs := range sets[kv.K] {
			if slices.Contains(vs, kv.V) {
				ps = append(ps, p)
			}
		}
		if v, ok := kv.V.(bool); ok && extResets(sets[kv.K], !v) {
			ps = append(ps, toggles[kv.K]...) // переключатель – если модуль сбрасывает реквизит в обратное значение
		}
		slices.Sort(ps)
		for _, p := range ps {
			if p == py.Lower(proc) || len(cmds[p]) == 0 || slices.Contains(press, any(cmds[p][0])) {
				continue // команду и так нажимает сценарий – нажатия дважды: ext_witness_again.go
			}
			if !extSetterFits(p, vals, attrs, sets, toggles) {
				continue
			}
			c := cmds[p][0]
			if len(press) == 0 {
				return []any{c}, c, true
			}
			out := make([]any, 0, 2*len(press))
			for _, x := range press {
				out = append(out, c, x)
			}
			return out, c, true
		}
	}
	return nil, "", false
}

// extSetterFits – нажатие обработчика p не ломает допущения vals о реквизитах формы без поля (attrs): литерал, который
// он ставит, – значение допущения, а переключает он только реквизит, который модуль сбрасывает в обратное допущению
// значение (переключение – от сброса).
func extSetterFits(p string, vals canon.Obj, attrs map[string]string, sets map[string]map[string][]any,
	toggles map[string][]string) bool {
	for _, kv := range vals {
		if _, ok := attrs[kv.K]; !ok {
			continue
		}
		if vs, ok := sets[kv.K][p]; ok && !slices.Contains(vs, kv.V) {
			return false
		}
		if v, ok := kv.V.(bool); slices.Contains(toggles[kv.K], p) && (!ok || !extResets(sets[kv.K], !v)) {
			return false
		}
	}
	return true
}

// extResets – какой-то обработчик модуля ставит реквизиту литерал v (sets – его литералы по обработчикам).
func extResets(sets map[string][]any, v bool) bool {
	return slices.ContainsFunc(slices.Collect(maps.Values(sets)), func(vs []any) bool { return slices.Contains(vs, any(v)) })
}
