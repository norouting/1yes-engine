// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): правка аргумента вызова в условии «И» – другие части условия входят в
// допущения «при X».
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

// ПередЗаписью: «Если Имя = "Х" И НЕ ЗначениеЗаполнено(Значение) И НЕ ТипЗнч(Значение) = Тип("Строка")» – правка
// подставила в ТипЗнч другой реквизит (бенч мутантов 68:059). Допущение «при X» ставит и литерал «Х», и пустое
// значение – иначе условие не выполняется ни в одном прогоне.
func TestExtWitnessArgSiblings(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	mod := func(arg string) string {
		return "Процедура ПередЗаписью(Отказ)\n\tЕсли ЭтотОбъект.Имя = \"Х\" И НЕ ЗначениеЗаполнено(ЭтотОбъект.Значение) " +
			"И НЕ ТипЗнч(ЭтотОбъект." + arg + ") = Тип(\"Строка\") Тогда\n\t\tЭтотОбъект.Значение = \"\";\n\tКонецЕсли;\n" +
			"КонецПроцедуры\n"
	}
	fs, err := witnessFindingsT(mod("Значение"), mod("Имя"), nil, true, nil)
	if err != nil || len(fs) != 1 || fs[0].Arg == nil {
		t.Fatalf("ждали одно изменение аргумента: %v %+v", err, fs)
	}
	var got []string
	for _, x := range fs[0].ExtAssume {
		got = append(got, string(canon.Encode(x.Values)))
	}
	if !strings.Contains(strings.Join(got, "\n"), `{"этотобъект.значение":null,"этотобъект.имя":"Х"}`) {
		t.Errorf("нет допущения «Имя = Х, Значение пусто»:\n%s", strings.Join(got, "\n"))
	}
}
