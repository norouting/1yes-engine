// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Перехваты черновика, которые исполнитель не применит (только Go: отчёт engine check для sdd-агента).
package main

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// draftHooks – перехваты в модулях расширений черновика, до которых прогон не дойдёт: неизвестная аннотация (её
// исполнитель, как и платформа, перехватом не считает), объект не в составе расширения (ChildObjects его
// Configuration.xml). Без этого раздела агент видит только «исполнены 0» и ищет причину в данных сценария (26.10:
// четыре проверки подряд с &Вокруг); &Перед и &После – функцией (метод расширения с ними – процедура, даже у
// функции). Метода нет в основной конфигурации, вид, параметры и текст &ИзменениеИКонтроль – по проверке
// применимости 1С (rt.ApplyErrors, раздел «Что 1С не скомпилирует»): событие модуля 1С перехватывает и без метода.
// after – конфигурация с черновиком; drafts – тексты черновика как есть (с #Вставка и #Удаление).
func draftHooks(after *source.Repo, drafts map[string]string) ([]string, error) {
	var out []string
	for _, p := range slices.Sorted(maps.Keys(drafts)) {
		rest, ok := strings.CutPrefix(p, after.ExtRoot+"/")
		if !ok || after.ExtRoot == after.Root || !strings.HasSuffix(p, ".bsl") {
			continue
		}
		ext, rel, _ := strings.Cut(rest, "/")
		text := drafts[p]
		inComp, err := after.InComposition(rel, ext)
		if err != nil {
			return nil, err
		}
		for _, proc := range bsl.NewModule(text, p, false).Procs {
			for _, a := range proc.Annots {
				if _, dir := bsl.Directives[a.Key]; dir {
					continue
				}
				where := p + ":" + strconv.Itoa(proc.Line) + " " + proc.Name
				hook, known := base.Hooks.Get(a.Key)
				switch {
				case !known:
					out = append(out, where+": аннотация &"+a.Key+" – не перехват (есть &Перед, &После, &Вместо, "+
						"&ИзменениеИКонтроль), процедура не исполняется, платформа расширение не примет")
				case !inComp:
					out = append(out, where+": объекта нет в составе расширения "+ext+
						" (ChildObjects его Configuration.xml) – перехват не применяется")
				case (hook == "before" || hook == "after") && procIsFunc(proc.Text):
					out = append(out, where+": &"+a.Key+"(«"+a.Arg+"») – функция: метод расширения с &Перед и &После – "+
						"процедура, даже если исходный метод – функция; платформа расширение не примет")
				}
			}
		}
	}
	return out, nil
}

// procIsFunc – заголовок метода (первая строка текста) – «Функция»: перед ней может стоять «Асинх».
func procIsFunc(text string) bool {
	head, _, _ := strings.Cut(text, "\n")
	w := strings.Fields(py.Lower(head))
	if len(w) > 1 && (w[0] == "асинх" || w[0] == "async") {
		w = w[1:]
	}
	return len(w) > 0 && (w[0] == "функция" || w[0] == "function")
}
