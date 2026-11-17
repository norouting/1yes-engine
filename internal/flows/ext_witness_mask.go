// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Правка присваивания, которое повторяет присваивание того же имени в другой ветке: две ветки по неизвестным условиям
// добавляют строку участника с «Ответственный = Истина», правка убрала поле во второй. Перебор открывал путь к правке,
// но другая ветка по неизвестному условию ставила то же значение – значения поля строк сливаются в одно множество, до
// и после правки одинаковы, и правка была «без изменений» (бенч мутантов 56:001). Здесь первое своё условие пути
// каждого другого присваивания той же цели (не общее с путём правки) – ложно: тоже условие пути (wCond.ext: только
// допущениям «при X»).

// extMaskMax – условий других присваиваний на изменение.
const extMaskMax = 3

// extMaskPath – условия, при которых другие присваивания цели изменения ch в процедуре pa (сторона до правки: её
// условия – условия пути ch) не исполняются; nil – изменение не присваивание или других нет.
func extMaskPath(pa *bsl.Proc, ch *wChange) []wCond {
	ast, err := pa.AST()
	if err != nil {
		return nil
	}
	var self *bsl.Set
	target := ""
	switch ch.kind {
	case "значение":
		value, ok := ch.a.(bsl.Expr)
		if !ok {
			return nil
		}
		extSetPaths(ast.Body, nil, func(s *bsl.Set, _ []wCond) {
			if s.Value == value && s.At == ch.lineA {
				self, target = s, wKey(s.Target)
			}
		})
	case "оператор":
		if s, ok := ch.a.(*bsl.Set); ok {
			self, target = s, wKey(s.Target)
		} else if s, ok := ch.b.(*bsl.Set); ok {
			target = wKey(s.Target)
		}
	}
	if target == "" {
		return nil
	}
	on := map[bsl.Expr]bool{}
	for _, c := range ch.path {
		on[c.e] = c.want
	}
	var out []wCond
	extSetPaths(ast.Body, nil, func(s *bsl.Set, path []wCond) {
		if len(out) >= extMaskMax || s == self || wKey(s.Target) != target {
			return
		}
		for _, c := range path {
			if want, ok := on[c.e]; ok {
				if want != c.want {
					return // ветка, которая исключает путь правки
				}
				continue
			}
			out = append(out, wCond{e: c.e, want: !c.want, ext: true})
			return
		}
	})
	return out
}

// extSetPaths – присваивания блока b с условиями пути к ним (ветки «Если», условие «Пока»), как у wPair.
func extSetPaths(b bsl.Block, path []wCond, fn func(*bsl.Set, []wCond)) {
	for _, s := range b {
		switch x := s.(type) {
		case *bsl.Set:
			fn(x, path)
		case *bsl.If:
			prev := path
			for _, br := range x.Branches {
				extSetPaths(br.Body, wAppendCond(prev, wCond{br.Cond, true, false}), fn)
				prev = wAppendCond(prev, wCond{br.Cond, false, false})
			}
			extSetPaths(x.Else, prev, fn)
		case *bsl.While:
			extSetPaths(x.Body, wAppendCond(path, wCond{x.Cond, true, false}), fn)
		case *bsl.Each:
			extSetPaths(x.Body, path, fn)
		case *bsl.For:
			extSetPaths(x.Body, path, fn)
		case *bsl.Try:
			extSetPaths(x.Body, path, fn)
			extSetPaths(x.Except, path, fn)
		}
	}
}
