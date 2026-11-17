// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): что стало с допущениями сценария – подставлено, известно коду, не встретилось.
package flows

import (
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/rt"
)

func TestExtAssumeSeen(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	repo := extFormWitRepo(t, "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n"+
		"\tЕсли Параметры.Скрыть Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\n"+
		"\tЕсли Объект.Проведен Тогда\n\t\tЭлементы.Вид.Видимость = Истина;\n\tКонецЕсли;\n"+
		"\tСеанс = ПолучитьТекущийСеансИнформационнойБазы();\n\tЕсли Сеанс.ИмяПриложения = \"1CV8C\" Тогда\n"+
		"\t\tЭлементы.Вид.Заголовок = \"Тонкий\";\n\tКонецЕсли;\n"+
		"\tСеанс2 = ПолучитьТекущийСеансИнформационнойБазы();\n\tЕсли Сеанс2.ИмяПриложения = \"1CV8\" Тогда\n"+
		"\t\tЭлементы.Вид.Заголовок = \"Толстый\";\n\tКонецЕсли;\nКонецПроцедуры\n")
	key := func(s string) string {
		x, err := bsl.Expression(s)
		if err != nil {
			t.Fatal(err)
		}
		return bsl.ExprKey(x)
	}
	mod := rt.ModKey{"form", "", "модуль формы"}
	vals := canon.Obj{{K: key("Параметры.Скрыть"), V: true}, {K: key("Объект.Проведен"), V: true},
		{K: key("НетТакого"), V: 1}, {K: key("Сеанс.ИмяПриложения"), V: "1CV8C"},
		{K: key("Сеанс2.ИмяПриложения"), V: "Чужое"}}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"assume", []any{canon.O("module", []any{mod[0], mod[1], mod[2]}, "values", vals)})
	r := NewRunner(repo)
	r.AssumeSeen = NewAssumeSeen(spec)
	if _, err := r.Run(spec); err != nil {
		t.Fatal(err)
	}
	type state struct {
		used  bool
		known string
		met   bool
	}
	for _, c := range []struct {
		expr string
		want state
	}{
		{"Параметры.Скрыть", state{true, "", true}},     // параметр без типа – неизвестен: подставлено
		{"Объект.Проведен", state{false, "Ложь", true}}, // у нового объекта известен – не подставлено
		{"НетТакого", state{false, "", false}},          // в коде модуля нет
		{"Сеанс.ИмяПриложения", state{true, "", true}},  // одно из клиентских – сужено до допущения
		// допущения нет среди возможных – не подставлено
		{"Сеанс2.ИмяПриложения", state{false, "одно из: «1CV8C», «1CV8», «WebClient», «MobileClient»", true}},
	} {
		used, known, met := r.AssumeSeen.State(rt.AssumeAt{Mod: mod, Key: key(c.expr)})
		if got := (state{used, known, met}); got != c.want {
			t.Errorf("%s: %+v, ждали %+v", c.expr, got, c.want)
		}
	}
	// прогон с другими допущениями (перебор «при X») итог не трогает
	other := NewRunner(repo)
	other.AssumeSeen = rt.NewAssumeSeen("другие")
	if _, err := other.Run(spec); err != nil {
		t.Fatal(err)
	}
	if used, _, met := other.AssumeSeen.State(rt.AssumeAt{Mod: mod, Key: key("Параметры.Скрыть")}); used || met {
		t.Errorf("прогон с другими допущениями отметил их")
	}
}
