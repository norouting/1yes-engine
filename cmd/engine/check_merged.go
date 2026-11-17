// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check, base.Ext) Разделы о модулях влитой правки – отчёт по ветке клиента (MCP).
package main

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Отчёт по влитой правке (модули правки целиком до и после неё) – те же разделы о модулях правки, что у черновика:
// ошибки компиляции (draftCompile), запросы, которые 1С не выполнит (draftQueries), и обработчики форм и сервисов без
// процедуры (draftHandlers), новые против до правки.
// Сценарий проверяет модуль только на своём пути, а 1С не компилирует модуль с ошибкой целиком и разбирает текст
// запроса только при выполнении: ошибка в процедуре, до которой прогоны не дошли, иначе молчит. Объекты, чьи
// метаданные меняет ветка (stale: её .mdo к коду графа не применяется), – не судим: их реквизитов граф не знает.

// mergedSections – отчёт text с разделами о модулях влитой правки. drafts – тексты правки по путям; revert – они «до»
// (правка уже в коде графа, «после» – файлы after).
func mergedSections(text string, before, after *source.Repo, drafts map[string]string, revert bool,
	stale []string) (string, error) {
	if revert {
		now := map[string]string{}
		for p := range drafts {
			b, ok, err := after.ReadBytes(strings.TrimPrefix(p, after.Root+"/"), "")
			if err != nil {
				return "", err
			}
			if ok && strings.HasPrefix(p, after.Root+"/") {
				now[p] = string(b)
			}
		}
		drafts = now
	}
	compiled, err := draftCompile(before, after, drafts)
	if err != nil {
		return "", err
	}
	queries, err := draftQueries(before, after, drafts)
	if err != nil {
		return "", err
	}
	handlers, err := draftHandlers(before, after, drafts) // обработчики форм и сервисов без процедуры – как у черновика
	if err != nil {
		return "", err
	}
	return withQueries(withCompileIntro(withHandlers(text, notStale(handlers, stale)), notStale(compiled, stale),
		mergedCompileIntro), notStale(queries, stale)), nil
}

// mergedCompileIntro – вступление раздела компиляции у влитой правки.
const mergedCompileIntro = "В модулях правки ошибки компиляции, которых до неё не было (так их находит CheckConfig " +
	"1С 8.3.27): модуль с такой ошибкой 1С не компилирует целиком – не работает ни одна его процедура, в том числе вне " +
	"сценария этой проверки. Реквизиты формы компилятор берёт из Form.xml (с расширениями)."

// notStale – пункты, в которых нет имени объекта из stale («Catalog.Имя») отдельным словом, и пункты о модулях вне
// правки (qOthersMark).
func notStale(items, stale []string) []string {
	var names []string
	for _, s := range stale {
		if _, n, ok := strings.Cut(s, "."); ok && n != "" {
			names = append(names, py.Lower(n))
		}
	}
	if len(names) == 0 {
		return items
	}
	var out []string
	for _, x := range items {
		if strings.HasSuffix(x, qOthersMark) { // убранное имя – из диффа, не из метаданных ветки
			out = append(out, x)
			continue
		}
		low, hit := py.Lower(x), false
		for _, n := range names {
			for i := 0; !hit; {
				j := strings.Index(low[i:], n)
				if j < 0 {
					break
				}
				a, b := i+j, i+j+len(n)
				hit = (a == 0 || !wordBefore(low[:a])) && (b == len(low) || !wordAfter(low[b:]))
				i = a + 1
			}
		}
		if !hit {
			out = append(out, x)
		}
	}
	return out
}

// notStaleGone – notStale, но пункт о последнем звене, которое правка убрала (gone: «Catalog.Имя» → имена), остаётся:
// убранное известно из диффа, а не из метаданных ветки.
func notStaleGone(items, stale []string, gone map[string][]string) []string {
	names := map[string]bool{}
	for _, ns := range gone {
		for _, n := range ns {
			names[n] = true
		}
	}
	var out []string
	for _, x := range items {
		if qGoneIn(x, names) || len(notStale([]string{x}, stale)) == 1 {
			out = append(out, x)
		}
	}
	return out
}

func wordBefore(s string) bool {
	r := []rune(s)
	return len(r) > 0 && py.IsWord(r[len(r)-1])
}

func wordAfter(s string) bool {
	for _, r := range s {
		return py.IsWord(r)
	}
	return false
}
