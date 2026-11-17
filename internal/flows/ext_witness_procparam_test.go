// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): параметр процедуры из параметра формы и пусто своего типа – в переборе «при X».
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// ПриСозданииНаСервере передаёт Параметры.Основание в процедуру, правка – «И» на «ИЛИ» в проверке основания. Иначе
// решает пустая ссылка своего типа (ЗначениеЗаполнено – ложь, ТипЗнч – тот) и заполненное основание.
func TestExtWitnessProcParam(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(op string) map[string]string {
		return map[string]string{extFormWitPath: "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, " +
			"СтандартнаяОбработка)\n\tЗаполнитьПоОснованию(Параметры.Основание);\nКонецПроцедуры\n\n&НаСервере\n" +
			"Процедура ЗаполнитьПоОснованию(Основание)\n\tЕсли ЗначениеЗаполнено(Основание) " + op +
			" ТипЗнч(Основание) = Тип(\"ДокументСсылка.Тест\") Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n" +
			"\tКонецЕсли;\nКонецПроцедуры\n"}
	}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"заполнитьпооснованию"})
	before, after := extFormWitRepoFiles(t, mod("И")), extFormWitRepoFiles(t, mod("ИЛИ"))
	s := string(canon.Encode(extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы",
		map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true, {extFormWitPath, "заполнитьпооснованию"}: true}}},
		NewRunner(before), NewRunner(after))))
	for _, want := range []string{`при Основание = пусто, ТипЗнч(Основание) = Тип(\"ДокументСсылка.Тест\")",` +
		`"kind":"witness","base":"Документ.Тест","changes":[{"kind":"форма","key":["Вид","видимость"],"a":"нет","b":"Ложь"`,
		`при Основание = заполнено","kind":"witness","base":"Документ.Тест","changes":[{"kind":"форма",` +
			`"key":["Вид","видимость"]`} {
		if !strings.Contains(s, want) {
			t.Errorf("нет %s\n%s", want, s)
		}
	}
	for in, want := range map[string]string{"ДокументСсылка.Тест": "Документ.Тест.ПустаяСсылка",
		"СправочникСсылка.Виды": "Справочник.Виды.ПустаяСсылка", "Строка": "", "ДокументСсылка.А.Б": ""} {
		if got := extEmptyRefData(in); got != want {
			t.Errorf("extEmptyRefData(%q) = %q, ждали %q", in, got, want)
		}
	}
}
