// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): правка условия в цепочке ИначеЕсли – значения соседних веток в переборе
// «при X».
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtWitnessSib(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// обращённое условие первой ветки уводит «Раздел» в выход: «Корень» и пусто ни одна ветка ниже не берёт
	mod := func(c string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tДанные = ОбщийМодуль.Данные();\n\tЕсли " + c + " Тогда\n\t\tВозврат;\n" +
			"\tИначеЕсли Данные.Тип = \"Раздел\" Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n\tКонецЕсли;\n" +
			"КонецПроцедуры\n"
	}
	a, b := mod("Данные.Тип = \"Корень\""), mod("Не (Данные.Тип = \"Корень\")")
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true}
	// ОбщийМодуль – в каталоге: имени, которого нет, 1С не компилирует (cprobe58), и путь оборвался бы
	repo := func(text string) *source.Repo {
		return extFormWitRepoFiles(t, map[string]string{extFormWitPath: text, "_catalog.json": `{"common": ` +
			`{"общиймодуль": "ОбщийМодуль"}, "global": {}, "objects": {"Document.тест": "Тест"}}`})
	}
	before, after := repo(a), repo(b)
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}}, NewRunner(before),
		NewRunner(after))
	hit := false
	for _, x := range got {
		label := pstr(mustGet(x, "label"))
		hit = hit || strings.Contains(label, `Данные.Тип = "Раздел"`) &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !hit {
		t.Errorf("нет «при X» со значением соседней ветки\n%s", canon.Encode(got))
	}
	// перебор порта значений соседних веток не знает
	fs, err := WitnessFindings(a, b, nil)
	if err != nil || len(fs) != 1 {
		t.Fatalf("находок %d, ошибка %v", len(fs), err)
	}
	for _, x := range fs[0].Assume {
		if v, _ := x.Values.Get("данные.тип"); v == "Раздел" {
			t.Errorf("значение соседней ветки в переборе порта: %s", canon.Encode(x.Values))
		}
	}
	base.Ext = false
	if fs, _ = WitnessFindings(a, b, nil); len(fs) != 1 || len(fs[0].ExtAssume) != 0 {
		t.Errorf("без Ext – как у порта: %v", fs)
	}
}
