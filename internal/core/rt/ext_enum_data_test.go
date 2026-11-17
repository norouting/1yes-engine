// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): данные сценария «Перечисление.Тип.Имя» у реквизита-перечисления.
package rt

import (
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtEnumData(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	e := stmtTestEngine(t, stmtTestShared(nil, false), "", nil, nil)
	e.EnumValues = func(name string) [][2]string {
		if py.Lower(name) == "виды" {
			return [][2]string{{"Первый", "Первый вид"}, {"Второй", "Второй вид"}}
		}
		return nil
	}
	types := []string{"cfg:EnumRef.Виды"}
	show := func(v base.Value) string {
		r, ok := v.(*base.Ref)
		if !ok {
			return "не ссылка"
		}
		return r.Kind + ":" + r.Type + ":" + r.Name
	}
	for _, c := range []struct {
		ext      bool
		in, want string
	}{
		{true, "Перечисление.Виды.Второй", "enum:перечислениессылка.виды:второй"},
		{true, "Перечисления.Виды.Первый", "enum:перечислениессылка.виды:первый"},
		{true, "Второй", "enum:перечислениессылка.виды:второй"},
		{true, "Перечисление.Виды.ПустаяСсылка", "empty:перечислениессылка.виды:"},
		{true, "Перечисление.Другие.Второй", "filled:перечислениессылка.виды:"}, // чужое перечисление – как у порта
		{true, "Перечисление.Виды.Третий", "filled:перечислениессылка.виды:"},   // нет такого значения
		{false, "Перечисление.Виды.Второй", "filled:перечислениессылка.виды:"},  // порт
	} {
		base.Ext = c.ext
		if got := show(e.Convert(c.in, types, "Вид")); got != c.want {
			t.Errorf("Ext=%v %s: %s, ждали %s", c.ext, c.in, got, c.want)
		}
	}
}
