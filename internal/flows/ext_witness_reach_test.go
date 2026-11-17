// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): константы ветки правки и самого изменения в глубине цепочки ИначеЕсли – в
// переборе первыми, «иное» домен не теряет.
package flows

import (
	"fmt"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

func TestExtWitnessReach(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	// правка – в десятой ветке: констант сравнений больше, чем значений имени в переборе
	mod := func(cond, last, other string) string {
		var b strings.Builder
		b.WriteString("Процедура ПриИзменении(Вид) Экспорт\n")
		for i := range 10 {
			kw, c := "ИначеЕсли", fmt.Sprintf("Вид = \"Вид%d\"", i)
			if i == 0 {
				kw = "Если"
			}
			body := fmt.Sprintf("\t\tТип = %d;\n", i)
			if i == 9 {
				c, body = cond, last
			}
			fmt.Fprintf(&b, "\t%s %s Тогда\n%s", kw, c, body)
		}
		b.WriteString("\tИначе\n\t\tТип = 10;\n" + other + "\tКонецЕсли;\nКонецПроцедуры\n")
		return b.String()
	}
	const eq, body = `Вид = "Вид9"`, "\t\tТип = 9;\n"
	for _, c := range []struct {
		name, a, b, want string
	}{
		// правка – в десятой ветке
		{"ветка", mod(eq, body+"\t\tСумма = 1;\n", ""), mod(eq, body, ""), `"вид":"Вид9"`},
		// правка – условие десятой ветки: её константа – из самого изменения
		{"условие", mod(eq, body, ""), mod("Не ("+eq+")", body, ""), `"вид":"Вид9"`},
		// правка – в «Иначе»: её открывает значение, которого нет среди констант
		{"иначе", mod(eq, body, "\t\tСумма = 1;\n"), mod(eq, body, ""), `"Вид":"иное значение"`},
	} {
		for _, ext := range []bool{false, true} {
			base.Ext = ext
			fs, err := WitnessFindings(c.a, c.b, nil)
			if err != nil || len(fs) != 1 {
				t.Fatalf("%s: находок %d, ошибка %v", c.name, len(fs), err)
			}
			got := string(canon.Encode(fs[0].Canon()))
			if hit := strings.Contains(got, c.want); hit != ext {
				t.Errorf("%s, Ext %v: значение, которое открывает правку, в переборе – %v\n%s", c.name, ext, hit, got)
			}
		}
	}
}
