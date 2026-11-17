// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/py"
)

// Реквизит формы, который видит пользователь: у порта значение реквизита формы – служебный факт (в отчёт не идёт), и
// правка, которая поменяла, что стоит в поле формы (сумма и дата, которые обработчик флажка очищает; параметры, которые
// форма вернёт при закрытии), была «без изменений». Здесь реквизит с полем на форме (путь к данным поля – сам реквизит
// или его подчинённое) – пункт отчёта; реквизит без поля (флаг, кеш, адрес во временном хранилище) – служебный, как у
// порта.

var extShownPaths sync.Map // *base.FormModel → map[string]bool: пути к данным полей формы (в нижнем регистре)

// extShown – реквизит формы name видно пользователю: у него есть поле на форме.
func (e *Engine) extShown(name string) bool {
	if e.Form == nil {
		return false
	}
	paths, ok := extShownPaths.Load(e.Form)
	if !ok {
		m := map[string]bool{}
		for _, it := range e.Form.Items.Values() {
			if p, _ := it.XML.Get("DataPath"); p != "" {
				m[py.Lower(p)] = true
			}
		}
		paths, _ = extShownPaths.LoadOrStore(e.Form, m)
	}
	low := py.Lower(name)
	for p := range paths.(map[string]bool) {
		if p == low || strings.HasPrefix(p, low+".") {
			return true
		}
	}
	return false
}
