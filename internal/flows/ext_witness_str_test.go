// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): строка, которую ядро прочтёт иначе («00037»), – допущением «при X».
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtWitnessStr(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// отказ по коду: правка снимает его, а второй отказ ниже по неизвестному реквизиту сливает ветки – без «при X»
	// разницы нет
	const obj = "src/cf/Documents/Тест/Ext/ObjectModule.bsl"
	mod := func(v string) string {
		return "Процедура ПередЗаписью(Отказ, РежимЗаписи, РежимПроведения)\n\tЕсли Вид = \"00037\" Тогда\n" +
			"\t\tОтказ = " + v + ";\n\tКонецЕсли;\n\tЕсли Номер = \"1\" Тогда\n\t\tОтказ = Истина;\n\tКонецЕсли;\n" +
			"КонецПроцедуры\n"
	}
	before := extFormWitRepoFiles(t, map[string]string{extFormWitPath: "", obj: mod("Истина")})
	after := extFormWitRepoFiles(t, map[string]string{extFormWitPath: "", obj: mod("Ложь")})
	ra, rb := NewRunner(before), NewRunner(after)
	edited := py.NewDict[string, []string]()
	edited.Set(obj, []string{"передзаписью"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{}, "change", []any{},
		"write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	x := extRunPair(spec, "сценарий формы", "variant", ra, rb, edited)
	got := extFormWitness(before, after, edited, []extWitBase{extRanBase(spec, "сценарий формы", x)}, ra, rb)
	hit := false
	for _, w := range got {
		hit = hit || strings.Contains(pstr(mustGet(w, "label")), `Вид = "00037"`) && len(list(mustGet(w, "changes"))) > 0
	}
	if !hit {
		t.Errorf("нет «при Вид = \"00037\"» с изменением записи\nсценарий: %s\nпри X: %s",
			canon.Encode(mustGet(x, "changes")), canon.Encode(got))
	}
}
