// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import "github.com/1yes-pro/engine/internal/core/bsl"

// Ранний выход перед правкой: «Если Не ЗначениеЗаполнено(Объект.Комментарий) Тогда Сообщить(...); Возврат;
// КонецЕсли;» – проверка в начале команды или обработчика, правка ниже. Путь перебора (условия веток над изменением)
// таких проверок не знал: сценарий формы «при X» (ext_formwit.go) ставил значения только условиям веток, а данные
// сценария (новый объект, пустые реквизиты) уводили процедуру в ранний выход, и до правки прогон не доходил – «без
// изменений». Здесь ранние выходы выше в том же блоке и в объемлющих – условия пути «Условие = Ложь» (wCond.ext):
// только допущениям «при X», перебор порта (входы контекста, пример, равносильность) их не видит.

// extExitConds – условия ранних выходов перед каждым оператором блока: «Если Условие Тогда ... Возврат» выше – до
// оператора доходят, только если Условие – Ложь.
func extExitConds(block bsl.Block) [][]wCond {
	out := make([][]wCond, len(block))
	var acc []wCond
	for i, s := range block {
		out[i] = acc
		if wExitIf(s) != 0 {
			acc = wAppendCond(acc, wCond{s.(*bsl.If).Branches[0].Cond, false, true})
		}
	}
	return out
}

// extExitPath – путь к оператору i блока: path и условия ранних выходов перед ним (x; nil – не base.Ext).
func extExitPath(path []wCond, x [][]wCond, i int) []wCond {
	if x == nil || len(x[i]) == 0 {
		return path
	}
	return wAppendCond(path, x[i]...)
}

// extExitIn – в пути есть условие раннего выхода.
func extExitIn(path []wCond) bool {
	for _, c := range path {
		if c.ext {
			return true
		}
	}
	return false
}

// Ранний выход после правки выхода: «ИначеЕсли Ответ = КодВозвратаДиалога.Отмена Тогда Возврат;» убран, а ниже –
// «Если Не ЗначениеЗаполнено(Объект.Карта) Тогда Возврат; ... ОткрытьФорму(...)». Убранный (добавленный) выход виден,
// только если код после него идёт дальше следующих выходов: у нового объекта реквизит пуст, процедура выходила ниже и
// до, и после правки – «без изменений» (бенч мутантов 06.11, набор 23:057). Здесь у изменения выхода (оператор
// «Возврат», условие «Если ... Тогда Возврат») ранние выходы после него в том же блоке и в объемлющих – условия пути
// «Условие = Ложь», как ранние выходы выше.

// extExitAfter – изменениям выхода got процедуры (a – до правки, b – после) – ранние выходы после них.
func extExitAfter(a, b bsl.Block, got []*wChange) {
	for _, ch := range got {
		_, ra := ch.a.(*bsl.Ret)
		_, rb := ch.b.(*bsl.Ret)
		if !(ch.kind == "оператор" && (ra || rb)) && ch.kind != "выход" && ch.kind != "условие" {
			continue
		}
		body, line := b, ch.lineB
		if line == 0 {
			body, line = a, ch.lineA
		}
		conds, s := extExitsAfter(body, line)
		if ch.kind == "условие" && (s == nil || wExitIf(s) == 0) {
			continue
		}
		ch.path = wAppendCond(ch.path, conds...)
	}
}

// extExitsAfter – оператор в строке line блока body и условия ранних выходов после него в его блоке и в объемлющих
// (изнутри наружу).
func extExitsAfter(body bsl.Block, line int) ([]wCond, bsl.Stmt) {
	var out []wCond
	var hit bsl.Stmt
	var find func(b bsl.Block) bool
	find = func(b bsl.Block) bool {
		for i, s := range b {
			found := s.Line() == line
			if found {
				hit = s
			} else {
				for _, sub := range extSubBlocks(s) {
					if find(sub) {
						found = true
						break
					}
				}
			}
			if found {
				for _, t := range b[i+1:] {
					if wExitIf(t) != 0 {
						out = append(out, wCond{t.(*bsl.If).Branches[0].Cond, false, true})
					}
				}
				return true
			}
		}
		return false
	}
	find(body)
	return out, hit
}

// extSubBlocks – вложенные блоки оператора.
func extSubBlocks(s bsl.Stmt) []bsl.Block {
	switch x := s.(type) {
	case *bsl.If:
		out := make([]bsl.Block, 0, len(x.Branches)+1)
		for _, br := range x.Branches {
			out = append(out, br.Body)
		}
		return append(out, x.Else)
	case *bsl.Each:
		return []bsl.Block{x.Body}
	case *bsl.For:
		return []bsl.Block{x.Body}
	case *bsl.While:
		return []bsl.Block{x.Body}
	case *bsl.Try:
		return []bsl.Block{x.Body, x.Except}
	}
	return nil
}
