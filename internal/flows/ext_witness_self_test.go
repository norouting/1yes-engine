// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): ЭтотОбъект в переборе – сам модуль, не свободное имя.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

// TestExtWitnessSelf – правка И → ИЛИ под «Если ИсточникВыбора.ВладелецФормы = ЭтотОбъект Тогда»: владелец в примере –
// сама форма, ЭтотОбъект – не имя примера («пусто», которое ядро не примет).
func TestExtWitnessSelf(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	mod := func(op string) string {
		return "&НаКлиенте\nПроцедура ОбработкаВыбора(ВыбранноеЗначение, ИсточникВыбора)\n" +
			"\tЕсли ИсточникВыбора.ВладелецФормы = ЭтотОбъект Тогда\n" +
			"\t\tЕсли ИсточникВыбора.ИмяФормы = \"Ф\" " + op + " ВыбранноеЗначение = 1 Тогда\n" +
			"\t\t\tОбъект.Вид = ВыбранноеЗначение;\n\t\tКонецЕсли;\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	find := func() string {
		fs, err := WitnessFindings(mod("И"), mod("ИЛИ"), nil)
		if err != nil || len(fs) != 1 {
			t.Fatalf("находок %d, ошибка %v", len(fs), err)
		}
		return string(canon.Encode(fs[0].Canon()))
	}
	base.Ext = true
	got := find()
	if strings.Contains(got, `"ЭтотОбъект":`) || !strings.Contains(got, `"ИсточникВыбора.ВладелецФормы":"ЭтотОбъект"`) {
		t.Errorf("ЭтотОбъект – свободное имя или владелец – не форма: %s", got)
	}
	base.Ext = false
	if got := find(); !strings.Contains(got, `"ЭтотОбъект":`) {
		t.Errorf("без Ext – как у порта: %s", got)
	}
}
