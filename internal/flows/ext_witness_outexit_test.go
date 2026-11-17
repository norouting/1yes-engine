// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): контекстам вне формы – допущения перебора и для условий ранних выходов пути.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// ОбработкаЗаполнения начинается с раннего выхода по данным заполнения, правка – ниже. Место заполняет объект данными,
// которых исполнитель не знает: без допущения для ДанныеЗаполнения пути сливаются, и сообщение правки – «да?».
func TestExtWitnessOutExit(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const path = "src/cf/Documents/Тест/Ext/ObjectModule.bsl"
	mod := func(v string) string {
		return "Процедура ОбработкаЗаполнения(ДанныеЗаполнения)\n\tЕсли ЗначениеЗаполнено(ДанныеЗаполнения) И " +
			"ТипЗнч(ДанныеЗаполнения) = Тип(\"Структура\") Тогда\n\t\tВозврат;\n\tКонецЕсли;\n" +
			"\tЕсли Вычислить(\"1\") = " + v + " Тогда\n\t\tСообщить(\"Вид\");\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	files := py.NewDict[string, []byte]()
	files.Set(path, []byte(mod("2")))
	b, a, diffs, _, err := Sides(extMovesRepo(t, mod("1")), "", files, "черновик")
	if err != nil {
		t.Fatal(err)
	}
	edited, err := Edited(b, a, diffs)
	if err != nil {
		t.Fatal(err)
	}
	_, inps := newImpIx(b, a, edited, NewSearcher()).witnesses(py.NewDict[impT, []string]())
	var in canon.Obj
	for _, x := range inps {
		if strings.Contains(x.label, "ДанныеЗаполнения = пусто") && strings.Contains(x.label, "Вычислить(\"1\") = 1") {
			in = x.in
		}
	}
	if in == nil {
		t.Fatalf("нет входа «при ДанныеЗаполнения = пусто»: %+v", inps)
	}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"code", canon.O("op", "write", "load", false, "props", canon.Obj{}, "calls", []any{}, "fill", "data",
			"rest", "unknown"))
	run := func(in canon.Obj) string {
		s := impWith(spec, in, "Документ.Тест")
		ra, err := Scenario(b, s)
		if err != nil {
			t.Fatal(err)
		}
		rb, err := Scenario(a, s)
		if err != nil {
			t.Fatal(err)
		}
		d, err := Compare(ra, rb, []string{path})
		if err != nil {
			t.Fatal(err)
		}
		return string(canon.Encode(mustGet(d, "changes")))
	}
	if got := run(in); !strings.Contains(got, `"key":["Открытие формы","Вид"],"a":"да","b":"нет"`) {
		t.Errorf("при ДанныеЗаполнения = пусто сообщение правки – не «да»\n%s", got)
	}
	// без допущения для раннего выхода – «да?»: ради этого и допущение
	plain := canon.O("data", canon.Obj{}, "fo", canon.Obj{}, "rights", canon.Obj{}, "read", canon.Obj{}, "assume",
		[]any{canon.O("module", []any{"object", "Document", "Тест"}, "values", canon.O("вычислить('1')", int64(1)))})
	if got := run(plain); !strings.Contains(got, `"a":"да?"`) {
		t.Errorf("без допущения раннего выхода – не «да?»\n%s", got)
	}
}
