// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): перебор по ДополнительныеСвойства записываемого объекта – ключом в props
// сценария кода.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

func TestExtWitnessProps(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// ветку правки открывает ключ, который ставит вызывающий код: у объекта сценария ДополнительныеСвойства пусты
	mod := func(lock string) string {
		return "Процедура ОбработкаПроведения(Отказ, Режим)\n" +
			"\tЕсли ДополнительныеСвойства.Свойство(\"Группа\") И ЗначениеЗаполнено(ДополнительныеСвойства.Группа) Тогда\n" +
			"\t\tБлокировка = Новый БлокировкаДанных;\n" + lock + "\t\tБлокировка.Заблокировать();\n\tКонецЕсли;\n" +
			"КонецПроцедуры\n"
	}
	const lock = "\t\tБлокировка.Добавить(\"РегистрСведений.Св\");\n"
	fs, err := WitnessFindings(mod(lock), mod(""), nil)
	if err != nil || len(fs) == 0 {
		t.Fatalf("находок %d, ошибка %v", len(fs), err)
	}
	var props canon.Obj
	for _, f := range fs {
		for i := range f.Assume {
			if p := extPropsOf(&f.Assume[i]); len(p) > 0 {
				props = p
			}
		}
	}
	if !strings.Contains(string(canon.Encode(props)), `"Группа":"заполнено"`) {
		t.Fatalf("нет ключа ДополнительныеСвойства из перебора: %s", canon.Encode(props))
	}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", true, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"code", canon.O("op", "post", "load", false, "props", canon.Obj{}, "calls", []any{}))
	in := canon.O("data", canon.Obj{}, "fo", canon.Obj{}, "rights", canon.Obj{}, "read", canon.Obj{}, "assume", []any{},
		"props", props)
	run := func(s Spec) string {
		ra, err := Scenario(extMovesRepo(t, mod(lock)), s)
		if err != nil {
			t.Fatal(err)
		}
		rb, err := Scenario(extMovesRepo(t, mod("")), s)
		if err != nil {
			t.Fatal(err)
		}
		d, err := Compare(ra, rb, []string{"src/cf/Documents/Тест/Ext/ObjectModule.bsl"})
		if err != nil {
			t.Fatal(err)
		}
		return string(canon.Encode(mustGet(d, "changes")))
	}
	if got := run(spec); strings.Contains(got, "Заблокировать") {
		t.Errorf("без ключа ветка правки исполнилась\n%s", got)
	}
	if got := run(impWith(spec, in, "Документ.Тест")); !strings.Contains(got, "Заблокировать «РегистрСведений.Св") {
		t.Errorf("с ключом из перебора нет убранной блокировки\n%s", got)
	}
	// ключ, который вызов ставит сам, перебор не перекрывает
	own := with(spec, "code", canon.O("op", "post", "load", false, "props", canon.O("группа", nil), "calls", []any{}))
	if p := get(get(impWith(own, in, "Документ.Тест"), "code"), "props"); len(p.(canon.Obj)) != 1 {
		t.Errorf("перебор перекрыл ключ вызова: %s", canon.Encode(p))
	}
	base.Ext = false
	if got := impWith(spec, in, "Документ.Тест"); len(get(get(got, "code"), "props").(canon.Obj)) != 0 {
		t.Errorf("без Ext – как у порта: %s", canon.Encode(got))
	}
}
