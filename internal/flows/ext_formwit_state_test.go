// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): реквизит формы без поля, который ставит другая процедура модуля, – данными
// сценария «при X», и когда процедура правки ему присваивает после чтения.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtFormWitState(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// флаг ставит создание по переданному параметру, читает и сбрасывает процедура правки
	mod := func(vis string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tЕсли Параметры.Свойство(\"ИзЗвонка\") Тогда\n\t\tФлаг = Истина;\n\tКонецЕсли;\n\tНастроить();\n" +
			"КонецПроцедуры\n\n&НаСервере\nПроцедура Настроить()\n\tЕсли Флаг Тогда\n\t\tЭлементы.Вид.Видимость = " +
			vis + ";\n\t\tФлаг = Ложь;\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	const attr = `<Attribute name="Флаг" id="5"><Type><v8:Type>xs:boolean</v8:Type></Type></Attribute>`
	before, after := extFormWitRepo(t, mod("Ложь"), attr), extFormWitRepo(t, mod("Истина"), attr)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"настроить"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ra, rb := NewRunner(before), NewRunner(after)
	x := extRunPair(spec, "сценарий формы", "variant", ra, rb, edited)
	got := extFormWitness(before, after, edited, []extWitBase{extRanBase(spec, "сценарий формы", x)}, ra, rb)
	hit := false
	for _, w := range got {
		hit = hit || strings.Contains(pstr(mustGet(w, "label")), "Флаг = Истина") &&
			strings.Contains(string(canon.Encode(mustGet(w, "changes"))), "Вид")
	}
	if !hit {
		t.Errorf("нет «при Флаг = Истина» с видимостью поля\n%s", canon.Encode(got))
	}
}
