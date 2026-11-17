// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package flows

import (
	"slices"
	"testing"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/pyre"
)

// TestImpTail – поиск impOurs по хвосту (impTail) – тот же, что по всему префиксу тела, на каждом префиксе.
func TestImpTail(t *testing.T) {
	bodies := []string{
		"Процедура П()\n\tЗначение = Тип(\"Справочник.Номенклатура\");\n\tОТ = ОписаниеТипов( \"Строка\");\n" +
			"\tX = Объект.Поле.Под; Y = а..б.в; Z = Ссылка.Реквизит\n\n\tЗ = ТИП \n(\"Дата\")\nКонецПроцедуры\n",
		"Запрос.Текст = \"ВЫБРАТЬ\n\t|\tВЫРАЗИТЬ(Т.Владелец КАК Справочник.Контрагенты).ИНН,\n" +
			"\t|\tвыразить(т.х as Документ.Заказ )\n.Номер, Т.Поле\n\t|ИЗ\n\t|\tРегистрСведений.Цены КАК Т\";\n",
		"а.б\n", "а.б\n\n", ".x", "x.", "\x1c Тип\t( ", "«Объект».Поле", "ПоследняяСтрока", "",
		"А = typedescription(\r\n", "ВЫРАЗИТЬ(Т.Х КАК　Справочник.Ё_1)\n",
	}
	groups := func(m *pyre.Match) []string {
		if m == nil {
			return nil
		}
		return []string{m.Group(0), m.Group(1), m.Group(2)}
	}
	for _, body := range bodies {
		for pos := 0; pos <= len(body); pos++ {
			if pos < len(body) && !utf8.RuneStart(body[pos]) {
				continue
			}
			s := body[:pos]
			if (impTypeCall.Search(s) == nil) != (impTypeCall.Search(impTail(s, impTypeKeep)) == nil) {
				t.Errorf("impTypeCall на %q", s)
			}
			if a, b := impChainEnd.Search(s), impChainEnd.Search(impTail(s, impChainKeep)); (a == nil) != (b == nil) ||
				a != nil && a.Group(1) != b.Group(1) {
				t.Errorf("impChainEnd на %q", s)
			}
			a, b := groups(impCastEnd.Search(s)), groups(impCastEnd.Search(impTail(s, impCastKeep)))
			if !slices.Equal(a, b) {
				t.Errorf("impCastEnd на %q: %v ≠ %v", s, a, b)
			}
		}
	}
}
