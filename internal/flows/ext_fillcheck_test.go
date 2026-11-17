// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): итог проверки заполнения в разнице – без повтора «проверит при записи».
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtFillCheckFacts(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const obj = "src/cf/Documents/Тест/Ext/ObjectModule.bsl"
	const head = "Процедура ОбработкаПроверкиЗаполнения(Отказ, ПроверяемыеРеквизиты)\n"
	a := head + "\tПроверяемыеРеквизиты.Добавить(\"Вид\");\nКонецПроцедуры\n"
	edited := py.NewDict[string, []string]()
	edited.Set(obj, []string{"обработкапроверкизаполнения"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", true, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	repo := func(text string) *Runner {
		return NewRunner(extFormWitRepoFiles(t, map[string]string{extFormWitPath: "", obj: text}))
	}
	run := func(b string) string {
		x := extRunPair(spec, "сценарий формы", "variant", repo(a), repo(b), edited)
		return string(canon.Encode(mustGet(x, "changes")))
	}
	// обработчик проверки падает (запись обрывается) или убирает реквизит: пункт – «проверит при записи · Вид», итог
	// списка – тот же, не повторяется
	for _, b := range []string{head + "\tВызватьИсключение \"сбой\";\nКонецПроцедуры\n", head + "КонецПроцедуры\n"} {
		got := run(b)
		if !strings.Contains(got, "проверит при записи") {
			t.Errorf("нет «проверит при записи»\n%s", got)
		}
		if strings.Contains(got, "итог проверки заполнения") {
			t.Errorf("итог списка повторяет «проверит при записи»\n%s", got)
		}
	}
}
