// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): реквизит объекта формы из параметра – в переборе данными параметра.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// У нового объекта код ставит реквизит из параметра, если его передали, иначе – своё значение; правка – под условием
// по реквизиту. Различающий пример открывает форму с параметром.
func TestExtWitnessObjParam(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(v string) map[string]string {
		return map[string]string{extFormWitPath: "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, " +
			"СтандартнаяОбработка)\n\tЕсли Параметры.Свойство(\"Вид\") Тогда\n\t\tОбъект.Вид = Параметры.Вид;\n" +
			"\tИначе\n\t\tОбъект.Вид = \"А\";\n\tКонецЕсли;\n\tЕсли Объект.Вид = \"Б\" Тогда\n" +
			"\t\tЭлементы.Вид.Видимость = " + v + ";\n\tКонецЕсли;\nКонецПроцедуры\n"}
	}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	before, after := extFormWitRepoFiles(t, mod("Ложь")), extFormWitRepoFiles(t, mod("Истина"))
	s := string(canon.Encode(extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы",
		map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true}}}, NewRunner(before), NewRunner(after))))
	if !strings.Contains(s, `"key":["Вид","видимость"],"a":"Ложь","b":"Истина"`) {
		t.Errorf("нет изменения видимости при Объект.Вид из параметра\n%s", s)
	}
}
