// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): свойство ПараметрыЗаписи из допущения – в переборе «при X» записи формы.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// ПередЗаписьюНаСервере ставит реквизит по свойству ПараметрыЗаписи, которое передаёт команда кодом; правка – одна
// ветка вместо двух. Сценарий записывает кнопкой: «при Свойство = Истина» – запись со свойством, реквизит другой.
func TestExtWitnessWriteParams(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	form := `<?xml version="1.0" encoding="UTF-8"?>
<Form xmlns="http://v8.1c.ru/8.3/xcf/logform" xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config">
  <Events><Event name="BeforeWriteAtServer">ПередЗаписьюНаСервере</Event></Events>
  <ChildItems><InputField name="Вид" id="1"><DataPath>Объект.Вид</DataPath></InputField></ChildItems>
  <Attributes><Attribute name="Объект" id="1"><Type><v8:Type>cfg:DocumentObject.Тест</v8:Type></Type><MainAttribute>true</MainAttribute></Attribute></Attributes>
</Form>`
	mod := func(a string) map[string]string {
		return map[string]string{"src/cf/Documents/Тест/Forms/ФормаДокумента/Ext/Form.xml": form,
			extFormWitPath: "&НаСервере\nПроцедура ПередЗаписьюНаСервере(Отказ, ТекущийОбъект, ПараметрыЗаписи)\n" +
				"\tТекущийОбъект.Вид = ?(ПараметрыЗаписи.Свойство(\"Пуск\"), \"" + a + "\", \"черновик\");\n" +
				"КонецПроцедуры\n"}
	}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"передзаписьюнасервере"})
	before, after := extFormWitRepoFiles(t, mod("проверка")), extFormWitRepoFiles(t, mod("черновик"))
	s := string(canon.Encode(extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы",
		map[Proc]bool{{extFormWitPath, "передзаписьюнасервере"}: true}}}, NewRunner(before), NewRunner(after))))
	want := `при ПараметрыЗаписи.Свойство(\"Пуск\") = Истина","kind":"witness","base":"Документ.Тест","changes":[`
	if !strings.Contains(s, want) || !strings.Contains(s, `"a":"«проверка»","b":"«черновик»"`) {
		t.Errorf("нет %s с проверка → черновик\n%s", want, s)
	}
}
