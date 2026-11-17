// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): перебор «ЭтоНовый()» – состоянием объекта сценария кода.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

func TestExtWitnessNew(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// убранная защита нового объекта: контекст пишет записанный, у него ЭтоНовый() – Ложь
	mod := func(guard string) string {
		return "Процедура ПередЗаписью(Отказ, РежимЗаписи, РежимПроведения)\n" +
			"\tЕсли ЭтоНовый() Или Отказ Тогда\n" + guard + "\tКонецЕсли;\n\tСообщить(\"Прежние значения\");\n" +
			"КонецПроцедуры\n"
	}
	const guard = "\t\tВозврат;\n"
	fs, err := WitnessFindings(mod(guard), mod(""), nil)
	if err != nil || len(fs) == 0 {
		t.Fatalf("находок %d, ошибка %v", len(fs), err)
	}
	isNew, found := false, false
	for _, f := range fs {
		for i := range f.Assume {
			if v, ok := extNewOf(&f.Assume[i]); ok && v {
				isNew, found = true, true
			}
		}
	}
	if !found || !isNew {
		t.Fatalf("нет «ЭтоНовый() = Истина» в переборе: %+v", fs)
	}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", true, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", true, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"code", canon.O("op", "post", "load", false, "props", canon.Obj{}, "calls", []any{}))
	in := canon.O("data", canon.Obj{}, "fo", canon.Obj{}, "rights", canon.Obj{}, "read", canon.Obj{}, "assume", []any{},
		"new", true)
	run := func(s Spec) string {
		ra, err := Scenario(extMovesRepo(t, mod(guard)), s)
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
	if got := run(spec); strings.Contains(got, "Прежние значения") {
		t.Errorf("у записанного ветка правки исполнилась\n%s", got)
	}
	got := impWith(spec, in, "Документ.Тест")
	if out := run(got); !strings.Contains(out, "Прежние значения") {
		t.Errorf("у нового объекта из перебора нет убранной защиты\n%s", out)
	}
	if l := extNewLabel("Документ.Тест: провести, записанный", spec, got); l !=
		"Документ.Тест: провести, новый, прочие реквизиты неизвестны" {
		t.Errorf("метка %q", l)
	}
	// место, которое получает записанный объект, нового не пишет; любой код – пишет
	places := []any{canon.O("existing", true, "universal", false), canon.O("existing", true, "universal", true)}
	if keep := extNewPlaces(places, spec, got); len(keep) != 1 || !truthy(get(keep[0], "universal")) {
		t.Errorf("места нового объекта: %s", canon.Encode(keep))
	}
	if keep := extNewPlaces(places, spec, spec); len(keep) != 2 {
		t.Errorf("состояние не менялось – места те же: %s", canon.Encode(keep))
	}
	// проведённый и пометка на удаление – только у записанного
	posted := with(spec, "code", canon.O("op", "mark", "load", false, "props", canon.Obj{}, "calls", []any{}))
	if x := impWith(posted, in, "Документ.Тест"); !truthy(get(x, "existing")) {
		t.Errorf("пометка на удаление – новым: %s", canon.Encode(x))
	}
	base.Ext = false
	if x := impWith(spec, in, "Документ.Тест"); !truthy(get(x, "existing")) {
		t.Errorf("без Ext – как у порта: %s", canon.Encode(x))
	}
}
