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

// Правка в глубине цепочки «Если Вид = "А" Тогда ... ИначеЕсли Вид = "Я" Тогда <правка>»: перебор берёт у имени не
// больше wDomain значений – константы сравнений по порядку подсказок, и константы ветки правки среди них может не быть:
// путь к правке не открывает ни один вариант (вариантов 0), «при X» нет, и прогон, который до ветки не доходит, говорил
// «без изменений». Здесь константы сравнений из условий пути, которые должны быть истинны (ветка правки), – в домене
// имени первыми.
//
// То же у правки самого условия ветки («ИначеЕсли Отношение = Перечисления.Отношения.Риелтор» → «Не (...)»): константа
// изменения – не на пути, и домен её отрезал (бенч мутантов 9:028), – константы сравнений изменения тоже первые. И у
// правки в «Иначе» той же цепочки: её открывает только значение, которого нет среди констант («иное»), а домен из
// констант его отрезал, – «иное» остаётся в домене имени, у которого есть сравнения с константами.

// extPathEq – константы сравнений «Имя = константа» в условиях пути ch, которые должны быть истинны, затем в самом
// изменении, по ключу имени.
func extPathEq(ch *wChange, ext bool) map[string][]any {
	out := map[string][]any{}
	var es []bsl.Expr
	for _, c := range ch.path {
		if !(c.ext && !ext || !c.want) {
			es = append(es, c.e)
		}
	}
	if ch.kind != "оператор" {
		for _, x := range []any{ch.a, ch.b} {
			if e, ok := x.(bsl.Expr); ok {
				es = append(es, e)
			}
		}
	}
	for _, e := range es {
		syms, hints := &wSyms{expr: map[string]bsl.Expr{}}, wHints{}
		wScan(e, syms, hints, true)
		for _, k := range syms.keys {
			for _, h := range hints[k].list() {
				if h.kind == "eq" {
					out[k] = append(out[k], h.c)
				}
			}
		}
	}
	return out
}

// extDomainOther – домен dom имени с подсказками hs: «иное» вместо последнего значения, если имя сравнивают с
// константами (у порта «иное» тогда в домене), а отрезал его предел.
func extDomainOther(dom []any, hs *wHintSet) []any {
	if slices.Contains(dom, any(wOther)) || !slices.ContainsFunc(hs.list(), func(h wHint) bool {
		return h.kind == "eq" && !isIntFloat(h.c)
	}) {
		return dom
	}
	if len(dom) < wDomain {
		return append(dom, wOther)
	}
	return append(slices.Clone(dom[:len(dom)-1]), wOther)
}

// extDomainFirst – домен dom с константами first впереди (без повторов), не длиннее wDomain.
func extDomainFirst(dom, first []any) []any {
	if len(first) == 0 {
		return dom
	}
	seen := map[string]bool{}
	var out []any
	for _, v := range append(append([]any{}, first...), dom...) {
		if k := wTypeName(v) + "\x00" + wValKey(v); !seen[k] {
			seen[k] = true
			out = append(out, v)
		}
	}
	if len(out) > wDomain {
		out = out[:wDomain]
	}
	return out
}
