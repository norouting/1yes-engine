// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Правка под «#Если ВебКлиент Тогда» (мобильный, толстый клиент, внешнее соединение, «#Удаление»): исполнитель
// исполняет код сервера и тонкого клиента, такие строки препроцессор вырезает, – процедуру сценарий исполнил, а правку
// нет, и отчёт говорил «Поведение не изменилось ни в одном прогоне» (бенч мутантов 06.11, наборы 21:042 и 22:037:
// «Возврат» в ветке веб-клиента). Здесь правка процедуры, все изменённые строки которой вырезаны с обеих сторон, – в «Не
// проверено» с директивой ветки.

// extPPHidden – правки процедур edited, все изменённые строки которых препроцессор вырезает до и после правки:
// [{"path", "proc", "dir"}].
func extPPHidden(before, after *source.Repo, edited *py.Dict[string, []string]) []any {
	var out []any
	for path, ns := range edited.All() {
		textA, okA := extReadText(before, path)
		textB, okB := extReadText(after, path)
		if !okA || !okB {
			continue
		}
		hidA, hidB := bsl.PPHidden(textA), bsl.PPHidden(textB)
		if len(hidA) == 0 && len(hidB) == 0 {
			continue
		}
		la, lb := strings.Split(textA, "\n"), strings.Split(textB, "\n")
		ops := py.Opcodes(la, lb)
		procs := wModule(textB).Procs
		for _, n := range ns {
			first, last, name := 0, 0, n // строки процедуры после правки – с 1, имя – как в коде
			for _, p := range procs {
				if p.Key == py.Lower(n) {
					first, last = p.Line, p.Line+strings.Count(strings.TrimRight(p.Text, "\n"), "\n")
					name = p.Name
				}
			}
			if first == 0 {
				continue
			}
			dir, hidden := "", true
			// строка изменённая и непустая – вырезана; директива – первой такой
			cut := func(hid map[int]string, lines []string, i int) bool {
				d, ok := hid[i+1]
				if ok && dir == "" {
					dir = d
				}
				return ok || py.Strip(lines[i]) == ""
			}
			for _, op := range ops {
				if lo, hi := op.J1+1, max(op.J2, op.J1+1); op.Tag == "equal" || hi < first || lo > last {
					continue
				}
				for i := op.I1; i < op.I2 && hidden; i++ {
					hidden = cut(hidA, la, i)
				}
				for j := op.J1; j < op.J2 && hidden; j++ {
					hidden = cut(hidB, lb, j)
				}
			}
			if hidden && dir != "" {
				out = append(out, canon.O("path", path, "proc", name, "dir", dir))
			}
		}
	}
	return out
}
