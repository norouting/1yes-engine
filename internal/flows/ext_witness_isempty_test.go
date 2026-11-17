// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): «Объект.А.Пустая()» в переборе – реквизит А данными сценария.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtWitnessIsEmpty – правка заменила «Объект.Ссылка.Пустая()» на «Объект.Автор.Пустая()», сценарий – новый
// объект: Автор у нового пустой, разница – только при заполненном Автор.
func TestExtWitnessIsEmpty(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(x string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура КомандаОтметить(Команда)\n\tЕсли Объект." + x + ".Пустая() Тогда\n" +
			"\t\tОбъект.Вид = \"А\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	meta := `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config">
  <Document uuid="00000000-0000-0000-0000-000000000001">
    <Properties><Name>Тест</Name><DefaultObjectForm>Document.Тест.Form.ФормаДокумента</DefaultObjectForm></Properties>
    <ChildObjects>
      <Attribute uuid="1"><Properties><Name>Вид</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties></Attribute>
      <Attribute uuid="2"><Properties><Name>Автор</Name><Type><v8:Type>cfg:DocumentRef.Тест</v8:Type></Type></Properties></Attribute>
      <Form>ФормаДокумента</Form>
    </ChildObjects>
  </Document>
</MetaDataObject>`
	extra := []string{`<Commands><Command name="КомандаОтметить" id="5"><Action>КомандаОтметить</Action></Command></Commands>`}
	repo := func(x string) map[string]string {
		return map[string]string{extFormWitPath: mod(x), "src/cf/Documents/Тест.xml": meta}
	}
	before, after := extFormWitRepoFiles(t, repo("Ссылка"), extra...), extFormWitRepoFiles(t, repo("Автор"), extra...)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"командаотметить"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"КомандаОтметить"})
	ran := map[Proc]bool{{extFormWitPath, "командаотметить"}: true}
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "форма (нажать: КомандаОтметить)", ran}},
		NewRunner(before), NewRunner(after))
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "Объект.Автор.Пустая() = Ложь") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !hit {
		t.Errorf("нет прогона с заполненным Автор и изменением Вид\n%s", canon.Encode(got))
	}
	for _, c := range []struct {
		k, name string
		v       any
		attr    string
		data    any
		ok      bool
	}{
		{"объект.автор.пустая()", "Объект.Автор.Пустая()", false, "Автор", "заполнено", true},
		{"объект.автор.пустая()", "Объект.Автор.Пустая()", true, "Автор", "", true},
		{"объект.ссылка.пустая()", "Объект.Ссылка.Пустая()", true, "", nil, false},
		{"объект.строка.автор.пустая()", "Объект.Строка.Автор.Пустая()", true, "", nil, false},
		{"параметры.ключ.пустая()", "Параметры.Ключ.Пустая()", true, "", nil, false},
	} {
		if a, d, ok := extEmptyData(c.k, c.name, c.v); a != c.attr || d != c.data || ok != c.ok {
			t.Errorf("%s = %v: %q %v %v", c.name, c.v, a, d, ok)
		}
	}
}
