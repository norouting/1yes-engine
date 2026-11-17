// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Процедуры черновика, которые разбор исполнителя не берёт (только Go: отчёт engine check для sdd-агента).
package main

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/source"
)

// draftSyntax – процедуры модулей черновика, которые после правки не разбираются, а до правки разбирались (или их не
// было): прогон обходит такую процедуру («код не разобран») и молча исполняет остальное – удалённый «КонецЕсли» в
// пробе 29.10 давал отчёт о другой логике без слова об ошибке, а 1С модуль с синтаксической ошибкой не компилирует.
// Процедура, которую разбор не брал и до правки, – не в разделе: разбор исполнителя берёт не всё, что принимает 1С.
// repo – код графа (модуль до правки), drafts – тексты черновика (расширения – как их исполняет прогон, checkExtPrep).
func draftSyntax(repo *source.Repo, drafts map[string]string) ([]string, error) {
	var out []string
	for _, p := range slices.Sorted(maps.Keys(drafts)) {
		if !strings.HasSuffix(p, ".bsl") {
			continue
		}
		text := drafts[p]
		if strings.HasPrefix(p, repo.ExtRoot+"/") && repo.ExtRoot != repo.Root {
			text = checkExtPrep(text)
		}
		var was *bsl.Module
		orig, ok, err := repo.Fetch(p)
		if err != nil {
			return nil, err
		}
		if ok {
			was = bsl.NewModule(strings.TrimPrefix(string(orig), "\ufeff"), p, false)
		}
		for _, proc := range bsl.NewModule(text, p, false).Procs {
			if proc.InPP {
				continue
			}
			_, perr := bsl.ParseProc(proc.Text, proc.Line, false)
			if perr == nil {
				continue
			}
			if was != nil {
				if old := was.Proc(proc.Key); old != nil {
					if _, e := bsl.ParseProc(old.Text, old.Line, false); e != nil {
						continue
					}
				}
			}
			out = append(out, p+":"+strconv.Itoa(proc.Line)+" "+proc.Name+": "+perr.Error())
		}
	}
	return out, nil
}

// withSyntax – раздел о процедурах черновика, которые исполнитель не разобрал (draftSyntax), – перед первым разделом
// отчёта.
func withSyntax(text string, procs []string) string {
	if len(procs) == 0 {
		return text
	}
	section := "## Процедуры, которые исполнитель не разобрал – " + strconv.Itoa(len(procs)) + "\n" +
		"После правки процедура не разбирается (до правки разбиралась или её не было): прогон её не исполнял, отчёт " +
		"изменений в ней не видит. Синтаксическую ошибку 1С не скомпилирует – исправь черновик.\n- " +
		strings.Join(procs, "\n- ") + "\n\n"
	if i := strings.Index(text, "\n## "); i >= 0 {
		return text[:i+1] + section + text[i+1:]
	}
	return text + "\n\n" + section
}
