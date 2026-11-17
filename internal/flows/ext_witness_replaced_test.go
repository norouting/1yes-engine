// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): присваивание не тому под условием – значения пути к нему в «при X».
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtWitnessReplaced(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// правка в ветке «Б» меняет не то свойство: оператор другой при любых данных, ветка – только при Тип = "Б"
	mod := func(c string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tДанные = ОбщийМодуль.Данные();\n\tЕсли Данные.Тип = \"А\" Тогда\n\t\tЭлементы.Вид.Видимость = Ложь;\n" +
			"\tИначеЕсли Данные.Тип = \"Б\" Тогда\n\t\t" + c + "\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	a, b := mod("Элементы.Вид.Доступность = Ложь;"), mod("Элементы.Вид.ТолькоПросмотр = Истина;")
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true}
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
		hit = hit || strings.Contains(label, `Данные.Тип = "Б"`) &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !hit {
		t.Errorf("нет «при X» со значением ветки заменённого присваивания\n%s", canon.Encode(got))
	}
	// метод не у тех данных – так же
	fs, _ := witnessFindings(mod("Объект.Секции.Очистить();"), mod("Объект.Вид.Очистить();"), nil, true)
	if len(fs) != 1 {
		t.Errorf("метод у других данных: находок %d", len(fs))
	}
	// перебор порта заменённое присваивание пропускает – и с Ext, и без
	for _, ext := range []bool{true, false} {
		base.Ext = ext
		if fs, err := WitnessFindings(a, b, nil); err != nil || len(fs) != 0 {
			t.Errorf("Ext=%v: у перебора порта находок %d, ошибка %v", ext, len(fs), err)
		}
	}
	// присваивание вне условий исполняет любой прогон: «при X» ему не нужен; вызов другого общего модуля – нет
	base.Ext = true
	top := func(c string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n\t" + c + "\nКонецПроцедуры\n"
	}
	if fs, _ := witnessFindings(top("Элементы.Вид.Доступность = Ложь;"), top("Элементы.Вид.ТолькоПросмотр = Истина;"),
		nil, true); len(fs) != 0 {
		t.Errorf("находка у присваивания вне условий: %v", fs)
	}
	if fs, _ := witnessFindings(mod("ОбщийМодуль.Сообщить(1);"), mod("ОбщийМодульСервер.Сообщить(1);"), nil,
		true); len(fs) != 0 {
		t.Errorf("находка у вызова другого общего модуля: %v", fs)
	}
}
