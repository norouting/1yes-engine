// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): параметр «Команда» нажатия – команда формы с именем.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

// Две команды с одним действием, которое ветвится по Команда.Имя; правка – в ветке «ПоказатьБ». Нажатие «ПоказатьА»
// до правки не доходит, нажатие «ПоказатьБ» – доходит наверняка (без «может быть»).
func TestExtPressCommandName(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(b string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\nКонецПроцедуры\n\n" +
			"&НаКлиенте\nПроцедура Показать(Команда)\n\tЕсли Команда.Имя = \"ПоказатьБ\" Тогда\n" +
			"\t\tЭлементы.Вид.Видимость = " + b + ";\n\tИначе\n\t\tЭлементы.Вид.Доступность = Ложь;\n\tКонецЕсли;\n" +
			"\tЕсли ТипЗнч(Команда) = Тип(\"КомандаФормы\") Тогда\n\t\tЭлементы.Вид.Заголовок = \"" + b + "\";\n\tКонецЕсли;\n" +
			"КонецПроцедуры\n"
	}
	extra := []string{`<Commands><Command name="ПоказатьА" id="1"><Action>Показать</Action></Command>` +
		`<Command name="ПоказатьБ" id="2"><Action>Показать</Action></Command></Commands>`}
	before := extFormWitRepo(t, mod("Ложь"), extra...)
	after := extFormWitRepo(t, mod("Истина"), extra...)
	diffs := []canon.Obj{canon.O("old_path", extFormWitPath, "new_path", extFormWitPath)}
	for _, c := range []struct {
		press string
		want  bool
	}{{"ПоказатьА", false}, {"ПоказатьБ", true}} {
		spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change",
			[]any{}, "write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
			"press", []any{c.press})
		_, d, err := Check(before, after, diffs, spec, "проба", CheckOpts{})
		if err != nil {
			t.Fatal(err)
		}
		var title, vis []string // заголовок – тип параметра КомандаФормы; видимость – ветка по имени
		for _, x := range list(get(d, "changes")) {
			k, v := pstr(get(x, "key")), pstr(get(x, "a"))+" → "+pstr(get(x, "b"))
			switch {
			case strings.Contains(k, "заголовок"):
				title = append(title, v)
			case strings.Contains(k, "видимость"):
				vis = append(vis, v)
			}
		}
		if len(title) != 1 || strings.Contains(title[0], "неизвестно") || strings.HasSuffix(title[0], "?") ||
			c.want != (len(vis) == 1 && vis[0] == "Ложь → Истина") || !c.want && len(vis) > 0 {
			got := append(title, vis...)
			t.Errorf("нажатие %s: изменения %v\n%s", c.press, got, canon.Encode(d))
		}
	}
}
