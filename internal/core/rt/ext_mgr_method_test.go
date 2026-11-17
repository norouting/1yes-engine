// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): метод менеджера, которого нет ни у платформы, ни в модуле менеджера, –
// исключение на пути.
package rt_test

import (
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
)

// Модуль объекта справочника Товары (extObjRun): у модуля менеджера – экспортная Пересчитать.
func TestExtNoMgrMethod(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	attrs := []string{"ОбластьДанных"}
	for _, c := range []struct {
		name, module, manager, raise string
		stale                        map[string]bool
	}{
		{"метода нет", "Справочники.Товары.НетМетода();\n", "", "НетМетода", nil},
		{"экспортная и платформы", "Справочники.Товары.Пересчитать();\nА = Справочники.Товары.НайтиПоКоду(\"1\");\n" +
			"Б = Catalogs.Товары.EmptyRef();\n", "", "", nil},
		{"не экспортная", "Справочники.Товары.Внутренняя();\n", "КонецПроцедуры\n\nПроцедура Внутренняя()\n",
			"Внутренняя", nil},
		{"менеджер из переменной", "М = Справочники.Товары;\nМ.НетМетода();\n", "", "", nil},
		{"имя вычислено", "Справочники[\"Товары\"].НетМетода();\n", "", "", nil},
		{"внутри Попытка", "Попытка\nСправочники.Товары.НетМетода();\nИсключение\nКонецПопытки;\n", "", "", nil},
		{"объект ветки", "Справочники.Товары.НетМетода();\n", "", "", map[string]bool{"catalog.товары": true}},
	} {
		for _, ext := range []bool{true, false} {
			base.Ext = ext
			got := extObjRunStale(t, "", c.module, c.manager, attrs, nil, c.stale)
			want := c.raise != "" && ext
			if raised := strings.Contains(got, rt.NoMethod); raised != want ||
				want && !strings.Contains(got, rt.NoMethod+" ("+c.raise+")") {
				t.Errorf("Ext=%v %s: ошибка %v, ждали %v\n%.600s", ext, c.name, raised, want, got)
			}
		}
	}
}
