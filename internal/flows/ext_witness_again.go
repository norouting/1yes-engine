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
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Правка за состоянием формы, которое меняет сама команда: «Если МодифицированностьУчастника Тогда <записать>;
// МодифицированностьУчастника = Ложь ИначеЕсли Закрывать Тогда <правка>». При открытии формы флаг – Истина, первое
// нажатие идёт первой веткой и сбрасывает его, ветку правки исполняет только следующее нажатие («Записать», затем
// «Записать и закрыть»). Перебор «при X» давал флагу Ложь допущением, а допущение известного ядру не перекрывает:
// ветка правки не исполнялась ни в одном прогоне (бенч мутантов 7:002). Здесь, если допущение даёт имени модуля
// значение, которое ему присваивает литералом процедура, исполненная сценарием, нажатия сценария идут дважды – второе
// видит состояние после первого, как у пользователя, который нажал команду ещё раз.

// То же у переключателя: команда «Объект.Нецелевая = Не Объект.Нецелевая; Если Объект.Нецелевая Тогда ... Иначе
// <правка>» у нового объекта идёт первой веткой, ветку «Иначе» исполняет только следующее нажатие (бенч мутантов
// 8:015). Имя, которое процедура, исполненная сценарием, переключает («Имя = Не Имя»), – тоже нажатия дважды.
// Переключение и через копию: «Было = Имя; СнятьОтметки(); Имя = Не Было» (копия присвоена в процедуре один раз;
// бенч мутантов 81:005).

// extPressAgain – нажатия сценария spec дважды: допущения vals дают имени значение, которое присваивает ему литералом
// (sets – extModuleSets) или переключает (toggles – extModuleToggles) процедура модуля path, исполненная сценарием
// (ran).
func extPressAgain(spec Spec, ran map[Proc]bool, path string, vals canon.Obj, sets map[string]map[string][]any,
	toggles map[string][]string) ([]any, bool) {
	press := list(get(spec, "press"))
	if !base.Ext || len(press) == 0 {
		return nil, false
	}
	for _, kv := range vals {
		if _, ok := kv.V.(bool); ok && slices.ContainsFunc(toggles[kv.K], func(p string) bool {
			return ran[Proc{path, p}]
		}) {
			// переключатель – каждое нажатие дважды подряд: повтор всей последовательности ([А, Б, А, Б]) у команд,
			// которые сбрасывают флаги друг друга («Б = Ложь; А = Не А»), состояния «оба сняты» не даёт (бенч мутантов
			// 42:016)
			twice := make([]any, 0, 2*len(press))
			for _, p := range press {
				twice = append(twice, p, p)
			}
			return twice, true
		}
		if strings.ContainsAny(kv.K, ".()[") {
			continue
		}
		for p, vs := range sets[kv.K] {
			if ran[Proc{path, p}] && slices.Contains(vs, kv.V) {
				return append(slices.Clone(press), press...), true
			}
		}
	}
	return nil, false
}

// extModuleToggles – имена (ключ перебора), которые процедура модуля m переключает: «Имя = Не Имя» или «Было = Имя;
// ...; Имя = Не Было» → процедуры.
func extModuleToggles(m *bsl.Module) map[string][]string {
	out := map[string][]string{}
	copies, sets := map[string]map[string]string{}, map[string]map[string]int{} // процедура → копия → имя; присваивания
	extEachStmt(m, func(p *bsl.Proc, s bsl.Stmt) {
		if x, ok := s.(*bsl.Set); ok {
			if n, ok := x.Target.(*bsl.N); ok {
				if sets[p.Key] == nil {
					sets[p.Key], copies[p.Key] = map[string]int{}, map[string]string{}
				}
				sets[p.Key][n.Key]++
				switch x.Value.(type) {
				case *bsl.N, *bsl.M:
					copies[p.Key][n.Key] = wKey(x.Value)
				}
			}
		}
	})
	var walk func(proc string, b bsl.Block)
	walk = func(proc string, b bsl.Block) {
		for _, s := range b {
			switch x := s.(type) {
			case *bsl.Set:
				if n, ok := x.Value.(*bsl.Not); ok {
					k, src := wKey(x.Target), wKey(n.X)
					if c, ok := n.X.(*bsl.N); ok && src != k && sets[proc][c.Key] == 1 && copies[proc][c.Key] != "" {
						src = copies[proc][c.Key] // переключение через копию
					}
					if k == src && !slices.Contains(out[k], proc) {
						out[k] = append(out[k], proc)
					}
				}
			case *bsl.If:
				for _, br := range x.Branches {
					walk(proc, br.Body)
				}
				walk(proc, x.Else)
			case *bsl.Each:
				walk(proc, x.Body)
			case *bsl.For:
				walk(proc, x.Body)
			case *bsl.While:
				walk(proc, x.Body)
			case *bsl.Try:
				walk(proc, x.Body)
				walk(proc, x.Except)
			}
		}
	}
	for _, p := range m.Procs {
		if ast, err := p.AST(); err == nil {
			walk(p.Key, ast.Body)
		}
	}
	return out
}
