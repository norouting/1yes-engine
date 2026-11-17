// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): «при X» на прогоне вызова напрямую метода объекта.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtWitnessDirect(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// функция проверки заполнения, которую не вызывает ни одна форма: ветка правки – при реквизите записанного объекта
	// и пустой табличной части, которых прогон вызова не знает
	const obj = "src/cf/Documents/Тест/Ext/ObjectModule.bsl"
	mod := func(v string) string {
		return "Функция Заполнено() Экспорт\n\tРезультат = Истина;\n\tЕсли Вид = \"Список\" Тогда\n" +
			"\t\tЕсли Секции.Количество() = 0 Тогда\n\t\t\tРезультат = " + v + ";\n\t\tКонецЕсли;\n\tКонецЕсли;\n" +
			"\tВозврат Результат;\nКонецФункции\n"
	}
	repo := func(v string) *Runner {
		return NewRunner(extFormWitRepoFiles(t, map[string]string{extFormWitPath: "", obj: mod(v),
			"src/cf/Documents/Тест.xml": extTsDoc}))
	}
	ra, rb := repo("Ложь"), repo("Истина")
	edited := py.NewDict[string, []string]()
	edited.Set(obj, []string{"заполнено"})
	w := extWatchOf(ra.Repo, edited) // процедуры правки – как у check.go
	ra.extWatch, rb.extWatch = w, w
	_, bases := extDirect(ra.Repo, rb.Repo, edited, map[Proc]bool{}, ra, rb, "Документ.Тест")
	if len(bases) != 1 {
		t.Fatalf("прогон вызова напрямую – не сценарий для «при X»: %d", len(bases))
	}
	got := extFormWitness(ra.Repo, rb.Repo, edited, bases, ra, rb)
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), `Вид = "Список"`) &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), "Ложь")
	}
	if !hit {
		t.Errorf("нет «при Вид = \"Список\"» с итогом функции\n%s", canon.Encode(got))
	}
}
