// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"slices"

	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Процедура правки, которую модуль вызывает из ветки другой процедуры: «Если ИспользуетсяКанал(email) Тогда
// ЗаполнитьИзПочты(); Иначе ЗаполнитьИзСМС(); КонецЕсли». Условие вызывающей неизвестно – сценарий исполняет обе
// ветки, слияние путей теряет разницу правки в одной из них, а перебор брал только условия самой процедуры правки:
// «при X» ветку вызова не выбирал, и правка оставалась «без изменений» (бенч мутантов 55:049). Здесь условия пути к
// месту вызова – и выше, пока у вызывающей процедуры место вызова в модуле одно, – тоже условия пути (wCond.ext:
// только допущениям «при X»).

// extCallPathDepth – сколько вызывающих процедур вверх.
const extCallPathDepth = 3

// extCallPath – условия пути к единственному месту вызова процедуры p в модуле m и выше; nil – мест не одно или
// вызов без условий.
func extCallPath(m *bsl.Module, p string) []wCond {
	var out []wCond
	seen := map[string]bool{p: true}
	for range extCallPathDepth {
		var sites [][]wCond
		caller := ""
		for _, q := range m.Procs {
			ast, err := q.AST()
			if err != nil {
				continue
			}
			extCallSites(ast.Body, p, nil, func(path []wCond) {
				sites, caller = append(sites, path), q.Key
			})
		}
		if len(sites) != 1 || seen[caller] {
			break
		}
		out = append(slices.Clone(sites[0]), out...)
		seen[caller], p = true, caller
	}
	return out
}

// extCallSites – места вызова процедуры p в блоке b: fn – с условиями пути к месту (ветки «Если», условие «Пока»).
func extCallSites(b bsl.Block, p string, path []wCond, fn func([]wCond)) {
	calls := func(e bsl.Expr) bool {
		hit := false
		valWalk(e, func(x bsl.Expr) {
			if f, ok := x.(*bsl.F); ok {
				if n, ok := f.Fn.(*bsl.N); ok && n.Key == p {
					hit = true
				}
			}
		})
		return hit
	}
	with := func(cs ...wCond) []wCond { return append(slices.Clone(path), cs...) }
	for _, s := range b {
		switch x := s.(type) {
		case *bsl.If:
			var prev []wCond
			for _, br := range x.Branches {
				if calls(br.Cond) {
					fn(with(prev...))
				}
				extCallSites(br.Body, p, with(append(slices.Clone(prev), wCond{e: br.Cond, want: true, ext: true})...), fn)
				prev = append(prev, wCond{e: br.Cond, want: false, ext: true})
			}
			extCallSites(x.Else, p, with(prev...), fn)
		case *bsl.While:
			if calls(x.Cond) {
				fn(path)
			}
			extCallSites(x.Body, p, with(wCond{e: x.Cond, want: true, ext: true}), fn)
		case *bsl.Each:
			if calls(x.Coll) {
				fn(path)
			}
			extCallSites(x.Body, p, path, fn)
		case *bsl.For:
			if calls(x.From) || calls(x.To) {
				fn(path)
			}
			extCallSites(x.Body, p, path, fn)
		case *bsl.Try:
			extCallSites(x.Body, p, path, fn)
			extCallSites(x.Except, p, path, fn)
		default:
			for _, o := range valOwn(s) {
				if calls(o.e) {
					fn(path)
				}
			}
		}
	}
}
