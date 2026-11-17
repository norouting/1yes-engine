// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): путь кода формы – своя процедура вне правки перестала исполняться.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtFormPaths(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const head = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n"
	const tail = "КонецПроцедуры\n&НаСервере\nПроцедура Подготовить()\n\tА = 1;\nКонецПроцедуры\n"
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	report := func(a, b string) string {
		ra, rb := NewRunner(extFormWitRepo(t, head+a+tail)), NewRunner(extFormWitRepo(t, head+b+tail))
		x := extRunPair(spec, "сценарий формы", "variant", ra, rb, edited)
		return strings.Join(extFormPaths(canon.O("changes", mustGet(x, "changes")), &Touched{Edited: edited}), "\n")
	}
	got := report("\tПодготовить();\n", "\t//Подготовить();\n")
	if !strings.Contains(got, "## Путь кода формы изменился – 1") ||
		!strings.Contains(got, "- ФМ.Подготовить (Открытие формы): исполнена → нет – сценарий формы") {
		t.Errorf("нет пути кода формы\n%s", got)
	}
	// вызов на ветке неизвестного условия: «может быть» → нет
	if got := report("\tЕсли Параметры.Скрыть Тогда\n\t\tПодготовить();\n\tКонецЕсли;\n",
		"\tЕсли Параметры.Скрыть Тогда\n\t\t//Подготовить();\n\tКонецЕсли;\n"); !strings.Contains(got,
		"- ФМ.Подготовить (Открытие формы): может быть? → нет – сценарий формы") {
		t.Errorf("нет пути кода формы на ветке неизвестного условия\n%s", got)
	}
	// поведение видно – путь не нужен
	if got := report("\tПодготовить();\n\tЭлементы.Вид.Видимость = Ложь;\n", "\t//Подготовить();\n"); got != "" {
		t.Errorf("поведение видно, а путь – отдельным разделом\n%s", got)
	}
	// процедура самой правки – не путь
	edited.Set(extFormWitPath, []string{"присозданиинасервере", "подготовить"})
	if got := report("\tПодготовить();\n", "\t//Подготовить();\n"); got != "" {
		t.Errorf("процедура правки – в пути\n%s", got)
	}
	// одноимённая процедура общего модуля, которую зовёт процедура правки, – не процедура правки
	proc := func(mod string) canon.Obj {
		return canon.O("kind", "процедура", "key", []any{"Открытие формы", mod, "ПриСозданииНаСервере"}, "a", "исполнена",
			"b", "нет", "at", "", "service", true)
	}
	if got := strings.Join(extFormPaths(canon.O("changes", []any{proc("ФМ"), proc("МодульФормСервер")}),
		&Touched{Edited: edited}), "\n"); !strings.Contains(got, "- МодульФормСервер.ПриСозданииНаСервере") ||
		strings.Contains(got, "ФМ.") {
		t.Errorf("общий модуль с тем же именем процедуры\n%s", got)
	}
	base.Ext = false
	if got := report("\tПодготовить();\n", "\t//Подготовить();\n"); got != "" {
		t.Errorf("без Ext – как у порта\n%s", got)
	}
}
