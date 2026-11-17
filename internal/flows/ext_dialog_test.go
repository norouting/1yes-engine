// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): кнопки, таймаут и заголовок диалога – в сообщении.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtDialog – правка ставит вопросу таймаут, кнопки или заголовок, текст тот же: изменение видно.
func TestExtDialog(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(args string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\nКонецПроцедуры\n\n" +
			"&НаКлиенте\nПроцедура КомандаОтметить(Команда)\n\tОповещение = Новый ОписаниеОповещения(\"После\", " +
			"ЭтотОбъект);\n\tПоказатьВопрос(Оповещение, \"Продолжить?\", " + args + ");\nКонецПроцедуры\n"
	}
	cmd := `<Commands><Command name="КомандаОтметить" id="5"><Action>КомандаОтметить</Action></Command></Commands>`
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"командаотметить"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"КомандаОтметить"})
	for _, c := range []struct{ a, b, want string }{
		{"РежимДиалогаВопрос.ДаНет, 0", "РежимДиалогаВопрос.ДаНет, 1", "таймаут 1"},
		{"РежимДиалогаВопрос.ДаНет", "РежимДиалогаВопрос.ДаНетОтмена", "кнопки"},
		{"РежимДиалогаВопрос.ДаНет, , КодВозвратаДиалога.Да", "РежимДиалогаВопрос.ДаНет, , КодВозвратаДиалога.Нет",
			"по умолчанию"},
		{"РежимДиалогаВопрос.ДаНет, , , \"Внимание\"", "РежимДиалогаВопрос.ДаНет, , , \"Вопрос\"", "заголовок «Вопрос»"},
	} {
		before, after := extFormWitRepo(t, mod(c.a), cmd), extFormWitRepo(t, mod(c.b), cmd)
		x := extRunPair(spec, "сценарий формы", "variant", NewRunner(before), NewRunner(after), edited)
		got := string(canon.Encode(mustGet(x, "changes")))
		if !strings.Contains(got, "Продолжить?") || !strings.Contains(got, c.want) {
			t.Errorf("%s → %s: нет изменения «%s»\n%s", c.a, c.b, c.want, got)
		}
	}
	// таймаут 0 – как не передан
	before, after := extFormWitRepo(t, mod("РежимДиалогаВопрос.ДаНет, 0"), cmd),
		extFormWitRepo(t, mod("РежимДиалогаВопрос.ДаНет"), cmd)
	x := extRunPair(spec, "сценарий формы", "variant", NewRunner(before), NewRunner(after), edited)
	if got := list(mustGet(x, "changes")); len(got) != 0 {
		t.Errorf("таймаут 0 и без таймаута – разница\n%s", canon.Encode(got))
	}
}
