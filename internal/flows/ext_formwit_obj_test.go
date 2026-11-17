// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): сценарий формы «при X» по правке модуля объекта, которую он исполнил.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtFormWitObject(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// ввод на основании структурой: правка обращает «есть ли ключ» – основание неизвестно, обе стороны «может быть»,
	// различие – только в условиях веток (ext_when.go)
	const obj = "src/cf/Documents/Тест/Ext/ObjectModule.bsl"
	mod := func(c string) string {
		return "Процедура ОбработкаЗаполнения(ДанныеЗаполнения, ТекстЗаполнения, СтандартнаяОбработка)\n" +
			"\tЕсли ТипЗнч(ДанныеЗаполнения) = Тип(\"Структура\") Тогда\n\t\tЕсли " + c + " Тогда\n" +
			"\t\t\tВид = \"из данных\";\n\t\tКонецЕсли;\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	before := extFormWitRepoFiles(t, map[string]string{extFormWitPath: "", obj: mod("ДанныеЗаполнения.Свойство(\"Вид\")")})
	after := extFormWitRepoFiles(t, map[string]string{extFormWitPath: "",
		obj: mod("Не ДанныеЗаполнения.Свойство(\"Вид\")")})
	ra, rb := NewRunner(before), NewRunner(after)
	edited := py.NewDict[string, []string]()
	edited.Set(obj, []string{"обработказаполнения"})
	w := extWatchOf(before, edited) // процедуры правки – как у check.go
	ra.extWatch, rb.extWatch = w, w
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	x, b, ok := extBasis(spec, ra, rb, edited, true)
	want := `"b":"при «ТипЗнч(ДанныеЗаполнения) = Тип(\"Структура\") И ` +
		`Не ДанныеЗаполнения.Свойство(\"Вид\")»: «из данных»?"`
	if !ok || !strings.Contains(string(canon.Encode(mustGet(x, "changes"))), want) {
		t.Fatalf("ввод на основании без допущений: %s", canon.Encode(x))
	}
	got := extFormWitness(before, after, edited, []extWitBase{b}, ra, rb)
	hit := false
	for _, w := range got {
		hit = hit || strings.Contains(pstr(mustGet(w, "label")), "ДанныеЗаполнения.Свойство(\"Вид\") = Истина") &&
			strings.Contains(string(canon.Encode(mustGet(w, "changes"))), "«из данных»")
	}
	if !hit {
		t.Errorf("нет «при ДанныеЗаполнения.Свойство(\"Вид\") = Истина» с Вид «из данных»\n%s", canon.Encode(got))
	}
	for _, w := range got {
		if len(list(mustGet(w, "changes"))) == 0 {
			t.Errorf("прогон модуля объекта без изменений в отчёте: %s", mustGet(w, "label"))
		}
	}
}
