// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): предопределённое значение в домене перебора – только имени своего типа.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Правка подменила реквизит формы (из параметров открытия) в сравнении с значением перечисления на реквизит-ссылку на
// справочник. Различающий пример – «при Роль = Заемщик», а не «при Клиент = Заемщик»: такого значения у Клиента не
// бывает.
func TestExtWitnessTyped(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(name string) map[string]string {
		return map[string]string{extFormWitPath: "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, " +
			"СтандартнаяОбработка)\n\tРоль = Параметры.Роль;\n\tКлиент = Параметры.Клиент;\n" +
			"\tЭтоЗаемщик = (" + name +
			" = ПредопределенноеЗначение(\"Перечисление.Роли.Заемщик\"));\n" +
			"\tЭлементы.Вид.Видимость = ЭтоЗаемщик;\nКонецПроцедуры\n",
			"src/cf/Enums/Роли.xml": strings.NewReplacer("Типы", "Роли", "Почта", "Заемщик", "Сайт",
				"Кредитор").Replace(extSetEnum), "_catalog.json": `{"common": {}, "global": {}, ` +
				`"objects": {"Document.тест": "Тест", "Enum.роли": "Роли"}}`}
	}
	attrs := []string{`<Attribute name="Роль" id="2"><Type><v8:Type>cfg:EnumRef.Роли</v8:Type></Type></Attribute>`,
		`<Attribute name="Клиент" id="3"><Type><v8:Type>cfg:CatalogRef.Клиенты</v8:Type></Type></Attribute>`,
		`<Attribute name="ЭтоЗаемщик" id="4"><Type><v8:Type>xs:boolean</v8:Type></Type></Attribute>`}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	before, after := extFormWitRepoFiles(t, mod("Роль"), attrs...), extFormWitRepoFiles(t, mod("Клиент"), attrs...)
	s := string(canon.Encode(extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы",
		map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true}}}, NewRunner(before), NewRunner(after))))
	if !strings.Contains(s, `при Клиент = пусто, Роль = Перечисление.Роли.Заемщик`) ||
		!strings.Contains(s, `"видимость"`) {
		t.Errorf("нет «при Роль = Заемщик» с изменением видимости\n%s", s)
	}
	if strings.Contains(s, `Клиент = Перечисление.Роли.Заемщик`) {
		t.Errorf("значение перечисления – в примере для ссылки на справочник\n%s", s)
	}
}
