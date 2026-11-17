// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): реквизит формы, который ставит команда, – нажатием этой команды.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Отметку сбрасывает открытие формы и переключает через копию команда «Отметить», правка – в команде «Назначить» под
// «Если Отметка»: прогон «при Отметка = Истина» нажимает «Отметить» перед «Назначить» (бенч мутантов 81:005).
func TestExtWitnessSetter(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(v string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\tСнятьОтметки();\n" +
			"КонецПроцедуры\n\n&НаКлиенте\nПроцедура СнятьОтметки()\n\tОтметка = Ложь;\nКонецПроцедуры\n\n" +
			"&НаКлиенте\nПроцедура КомандаОтметить(Команда)\n\tБыло = Отметка;\n\tСнятьОтметки();\n" +
			"\tОтметка = НЕ Было;\nКонецПроцедуры\n\n&НаКлиенте\nПроцедура КомандаНазначить(Команда)\n" +
			"\tЕсли Отметка Тогда\n\t\tЭлементы.Вид.Заголовок = \"" + v + "\";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	extra := []string{`<Attribute name="Отметка" id="7"><Type><v8:Type>xs:boolean</v8:Type></Type></Attribute>`,
		`<Commands><Command name="КомандаОтметить" id="5"><Action>КомандаОтметить</Action></Command>` +
			`<Command name="КомандаНазначить" id="6"><Action>КомандаНазначить</Action></Command></Commands>`}
	before, after := extFormWitRepo(t, mod("А"), extra...), extFormWitRepo(t, mod("Б"), extra...)
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"команданазначить"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"press", []any{"КомандаНазначить"})
	ran := map[Proc]bool{{extFormWitPath, "команданазначить"}: true}
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "форма (нажать: КомандаНазначить)", ran}},
		NewRunner(before), NewRunner(after))
	hit := false
	for _, x := range got {
		hit = hit || strings.Contains(pstr(mustGet(x, "label")), "(после нажатия КомандаОтметить)") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"a":"А","b":"Б"`)
	}
	if !hit {
		t.Errorf("нет прогона после нажатия КомандаОтметить с заголовком «А» → «Б»\n%s", canon.Encode(got))
	}
	// без нажатий сценария – команда перед записью; литерал – как переключатель
	press, c, ok := extSetterPress(nil, canon.Obj{{K: "отметка", V: "Х"}}, map[string]string{"отметка": "Отметка"},
		map[string]map[string][]any{"отметка": {"поставить": {"Х"}}}, nil,
		map[string][]string{"поставить": {"Поставить"}}, "Назначить")
	if !ok || c != "Поставить" || len(press) != 1 {
		t.Errorf("литерал из команды – не нажатие перед записью: %v %q %v", press, c, ok)
	}
	// переключатель, когда модуль сбрасывает отметку в то же значение, что нужно перебору, – не установщик
	if _, c, ok := extSetterPress(nil, canon.Obj{{K: "отметка", V: false}}, map[string]string{"отметка": "Отметка"},
		map[string]map[string][]any{"отметка": {"снять": {false}}}, map[string][]string{"отметка": {"отметить"}},
		map[string][]string{"отметить": {"Отметить"}}, "Назначить"); ok {
		t.Errorf("переключатель к значению сброса – нажатие %q", c)
	}
	// команды отметок сбрасывают отметки друг друга: «Один = Ложь, Два = Ложь, Три = Истина» – «Три», а не первая по
	// имени команда, которая ставит Один = Ложь и снимает Три (бенч мутантов 206:008)
	attrs := map[string]string{"один": "Один", "два": "Два", "три": "Три"}
	sets := map[string]map[string][]any{"один": {"два": {false}, "три": {false}, "сброс": {false}},
		"два": {"один": {false}, "три": {false}, "сброс": {false}},
		"три": {"один": {false}, "два": {false}, "сброс": {false}}}
	toggles := map[string][]string{"один": {"один"}, "два": {"два"}, "три": {"три"}}
	cmds := map[string][]string{"один": {"Один"}, "два": {"Два"}, "три": {"Три"}}
	vals := canon.Obj{{K: "один", V: false}, {K: "два", V: false}, {K: "три", V: true}}
	if _, c, ok := extSetterPress(nil, vals, attrs, sets, toggles, cmds, "Записать"); !ok || c != "Три" {
		t.Errorf("нажатие %q (%v), а нужна команда «Три»", c, ok)
	}
}
