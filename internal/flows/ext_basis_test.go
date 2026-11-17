// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): сценарий формы «ввод на основании» для правки ОбработкаЗаполнения.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtBasis(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const obj = "src/cf/Documents/Тест/Ext/ObjectModule.bsl"
	const head = "Процедура ОбработкаЗаполнения(ДанныеЗаполнения, ТекстЗаполнения, СтандартнаяОбработка)\n" +
		"\tЕсли ДанныеЗаполнения <> Неопределено Тогда\n"
	a := head + "\t\tВид = \"основание\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	b := head + "\t\tВид = \"другое\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	edited := py.NewDict[string, []string]()
	edited.Set(obj, []string{"обработказаполнения"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ra := NewRunner(extFormWitRepoFiles(t, map[string]string{extFormWitPath: "", obj: a}))
	rb := NewRunner(extFormWitRepoFiles(t, map[string]string{extFormWitPath: "", obj: b}))
	// «Создать»: ДанныеЗаполнения = Неопределено – ветка правки не исполняется
	if got := extRunPair(spec, "сценарий формы", "variant", ra, rb, edited); len(list(mustGet(got, "changes"))) > 0 {
		t.Errorf("«Создать» исполнил ветку основания\n%s", canon.Encode(got))
	}
	got, _, ok := extBasis(spec, ra, rb, edited, true)
	if !ok || !strings.Contains(string(canon.Encode(mustGet(got, "changes"))), "«основание»") {
		t.Errorf("ввод на основании: нет Вид «основание» → «другое»\n%s", canon.Encode(got))
	}
	// правка не в ОбработкаЗаполнения – не нужен
	other := py.NewDict[string, []string]()
	other.Set(obj, []string{"передзаписью"})
	if _, _, ok := extBasis(spec, ra, rb, other, true); ok {
		t.Errorf("ввод на основании без правки ОбработкаЗаполнения")
	}
}
