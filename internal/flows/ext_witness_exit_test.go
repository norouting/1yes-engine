// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): ранний выход перед правкой – условие пути сценария формы «при X».
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtWitnessExit(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// проверка заполнения с выходом, правка ниже: у нового объекта Вид пуст – без условия выхода прогон до правки не
	// доходит
	mod := func(v string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tЕсли Не ЗначениеЗаполнено(Объект.Вид) Тогда\n\t\tСообщить(\"Заполните вид\");\n\t\tВозврат;\n\tКонецЕсли;\n" +
			"\tЕсли Параметры.Скрыть Тогда\n\t\tЭлементы.Вид.Видимость = " + v + ";\n\tКонецЕсли;\nКонецПроцедуры\n"
	}
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"присозданиинасервере"})
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", false, "session_date", nil, "fo", canon.Obj{}, "flow", false)
	ran := map[Proc]bool{{extFormWitPath, "присозданиинасервере"}: true}
	before, after := extFormWitRepo(t, mod("Ложь")), extFormWitRepo(t, mod("Истина"))
	got := extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}}, NewRunner(before),
		NewRunner(after))
	hit := false
	for _, x := range got {
		label := pstr(mustGet(x, "label"))
		s := string(canon.Encode(mustGet(x, "changes")))
		hit = hit || strings.Contains(label, "Объект.Вид") && strings.Contains(label, "Параметры.Скрыть") &&
			strings.Contains(s, `"Вид"`)
	}
	if !hit {
		t.Errorf("нет «при X» с условием раннего выхода\n%s", canon.Encode(got))
	}
	// перебор порта (пример, входы контекста) условий раннего выхода не видит
	fs, err := WitnessFindings(mod("Ложь"), mod("Истина"), nil)
	if err != nil || len(fs) != 1 {
		t.Fatalf("находок %d, ошибка %v", len(fs), err)
	}
	if s := string(canon.Encode(fs[0].Canon())); strings.Contains(s, "Объект.Вид") {
		t.Errorf("условие раннего выхода в переборе порта\n%s", s)
	}
	// выход по «= Неопределено»: пусто перебора – не Неопределено, допущением ядру (nil) его не передать
	undef := func(v string) string {
		return "&НаКлиенте\nПроцедура ОбработкаВыбора(Значение, Источник)\n\tЕсли Значение = Неопределено Тогда\n" +
			"\t\tВозврат;\n\tКонецЕсли;\n\tЕсли Флаг Тогда\n\t\tЭлементы.Вид.Видимость = " + v + ";\n\tКонецЕсли;\n" +
			"КонецПроцедуры\n"
	}
	if fs, err = WitnessFindings(undef("Ложь"), undef("Истина"), nil); err != nil || len(fs) != 1 ||
		len(fs[0].ExtAssume) == 0 {
		t.Fatalf("выход по Неопределено: находок %d, ошибка %v", len(fs), err)
	}
	for _, a := range fs[0].ExtAssume {
		if v, ok := a.Values.Get("значение"); ok && v == nil {
			t.Errorf("пусто имени, которое сравнивают с Неопределено, – допущением ядру: %s", canon.Encode(a.Values))
		}
	}
	// правка самого «= Неопределено»: и Неопределено (нет текущей строки) – допущением, не только «заполнено»
	cur := func(c string) string {
		return "&НаКлиенте\nПроцедура СписокВыбор(Элемент)\n\tТекущиеДанные = Элементы.Список.ТекущиеДанные;\n" +
			"\tЕсли " + c + " Тогда\n\t\tВозврат;\n\tКонецЕсли;\n\tОткрытьФорму(\"Форма\");\nКонецПроцедуры\n"
	}
	fs, err = WitnessFindings(cur("ТекущиеДанные = Неопределено"), cur("Не (ТекущиеДанные = Неопределено)"), nil)
	undefSeen := false
	for _, f := range fs {
		for _, a := range f.ExtAssume {
			v, ok := a.Values.Get("текущиеданные")
			undefSeen = undefSeen || ok && v == nil
		}
	}
	if err != nil || !undefSeen {
		t.Errorf("нет допущения Неопределено: %v %v", err, fs)
	}
	// убранный выход, ниже – ещё выход по пустому реквизиту: у нового объекта процедура выходила бы ниже и после правки
	ret := func(r string) string {
		return "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tЕсли Параметры.Режим = 1 Тогда\n\t\t" + r + "\n\tКонецЕсли;\n" +
			"\tЕсли Не ЗначениеЗаполнено(Объект.Вид) Тогда\n\t\tВозврат;\n\tКонецЕсли;\n" +
			"\tЭлементы.Вид.Видимость = Ложь;\nКонецПроцедуры\n"
	}
	before, after = extFormWitRepo(t, ret("Возврат;")), extFormWitRepo(t, ret("// Возврат;"))
	got = extFormWitness(before, after, edited, []extWitBase{{spec, "сценарий формы", ran}}, NewRunner(before),
		NewRunner(after))
	hit = false
	for _, x := range got {
		label := pstr(mustGet(x, "label"))
		hit = hit || strings.Contains(label, "Параметры.Режим = 1") && strings.Contains(label, "Объект.Вид") &&
			strings.Contains(string(canon.Encode(mustGet(x, "changes"))), `"Вид"`)
	}
	if !hit {
		t.Errorf("нет «при X» с условием выхода после убранного выхода\n%s", canon.Encode(got))
	}
	base.Ext = false
	if fs, _ = WitnessFindings(mod("Ложь"), mod("Истина"), nil); len(fs) != 1 || len(fs[0].ExtAssume) != 0 {
		t.Errorf("без Ext – как у порта: %v", fs)
	}
}
