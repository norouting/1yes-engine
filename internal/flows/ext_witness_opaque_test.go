// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): правка значения, которого перебор не вычисляет, за условием пути – «при X»
// по условиям пути.
package flows

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
)

func TestExtWitnessOpaque(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	a := "Процедура Обновить(Форма)\n\tК = Форма.Строки.Количество();\n\tЕсли К > 0 Тогда\n" +
		"\t\tН = Форма.Строки.НайтиСтроки(Новый Структура(\"Пометка\", Истина));\n\tКонецЕсли;\nКонецПроцедуры\n"
	fs, err := WitnessFindings(a, strings.Replace(a, "Истина", "Ложь", 1), nil)
	if err != nil || len(fs) != 1 {
		t.Fatalf("находки: %v %d", err, len(fs))
	}
	// перебор порта значений не вычислил (раздел «Перебор значений правки» – прежний), «при X» – условие пути
	if f := fs[0]; f.Cases != 0 || len(f.ExtAssume) == 0 ||
		!strings.Contains(string(canon.Encode(f.ExtAssume[0].Values)), `"к":1`) {
		t.Errorf("нет «при К = 1» у значения, которого перебор не вычисляет: случаев %d, %+v", f.Cases, f.ExtAssume)
	}
	// без условия пути – допущений нет
	b := "Процедура Обновить(Форма)\n\tН = Форма.Строки.НайтиСтроки(Новый Структура(\"Пометка\", Истина));\n" +
		"КонецПроцедуры\n"
	fs, _ = WitnessFindings(b, strings.Replace(b, "Истина", "Ложь", 1), nil)
	if len(fs) != 1 || len(fs[0].ExtAssume) > 0 {
		t.Errorf("допущения без условия пути: %+v", fs)
	}
}
