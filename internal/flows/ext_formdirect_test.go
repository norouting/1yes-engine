// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): процедура модуля формы, которую не вызывает ни команда, ни событие из описания
// формы, – вызовом напрямую в открытой форме.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtFormDirect(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const head = "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\nКонецПроцедуры\n\n"
	// обработчик, который ставит код (в Form.xml его нет), и функция – продолжение диалога; обработчику нужен
	// заполненный реквизит – на записанном объекте (у нового он пуст)
	mod := func(v, ret string) string {
		return head + "&НаКлиенте\nПроцедура Подключаемый_ВыполнитьКоманду(Команда)\n" +
			"\tЕсли ПустаяСтрока(Объект.Вид) Тогда\n\t\tВозврат;\n\tКонецЕсли;\n\tОбъект.Вид = \"" + v +
			"\";\nКонецПроцедуры\n\n&НаКлиенте\nФункция ПослеВопроса(Ответ, Контекст) Экспорт\n\tВозврат " + ret +
			";\nКонецФункции\n"
	}
	before, after := extFormWitRepo(t, mod("старый", "Истина")), extFormWitRepo(t, mod("новый", "Ложь"))
	edited := py.NewDict[string, []string]()
	edited.Set(extFormWitPath, []string{"подключаемый_выполнитькоманду", "послевопроса"})
	got, bases := extDirect(before, after, edited, map[Proc]bool{}, NewRunner(before), NewRunner(after),
		"Документ.Тест")
	s := string(canon.Encode(got))
	if len(got) != 1 || !strings.Contains(s,
		`"label":"вызов Документ.Тест.ФормаДокумента (записанный): Подключаемый_ВыполнитьКоманду, ПослеВопроса"`) {
		t.Fatalf("нет вызова процедур формы напрямую\n%s", s)
	}
	for _, w := range []string{`"Вид"`, `"результат"`} {
		if !strings.Contains(s, w) {
			t.Errorf("нет %s в разнице\n%s", w, s)
		}
	}
	if len(bases) != 1 || !bases[0].ran[Proc{extFormWitPath, "послевопроса"}] { // сценарий для «при X»
		t.Errorf("прогон вызова напрямую – не сценарий для «при X»: %v", bases)
	}
	// исполненную процедуру напрямую не зовут
	hit := map[Proc]bool{{extFormWitPath, "подключаемый_выполнитькоманду"}: true, {extFormWitPath, "послевопроса"}: true}
	got, _ = extDirect(before, after, edited, hit, NewRunner(before), NewRunner(after), "Документ.Тест")
	if len(got) != 0 {
		t.Errorf("исполненная процедура – вызвана напрямую\n%s", canon.Encode(got))
	}
}
