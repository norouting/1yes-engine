// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import "strings"

// Условное оформление формы после открытия (ca_report итога прогона, rt/appearance.go): видимость, доступность,
// только просмотр, отметка и текст полей вне таблиц – уже факты формы; остальное (число элементов, оформление строк
// таблиц по данным строки, колонок, цвет, шрифт и формат, невычисленное) было только строками отчёта, и правка
// условия или параметра оформления (вид сравнения, значение, поле) была «без изменений», хотя пользователь видит другое
// оформление. Здесь эти строки – факты формы «(условное оформление)».

// extCaParts – начала строк ca_report, которых нет в свойствах полей (строки ApplyCa – там).
var extCaParts = []string{"элементов ", "строки «", "в таблицах ", "цвет, шрифт, формат ", "не вычислено: "}

// extCa – факты условного оформления из итога res: заголовок – начало строки до пояснения в скобках, значение – после
// «: » (у числа элементов – число с Form.xml).
func (r *factsRun) extCa(res any) {
	for _, x := range list(get(res, "ca_report")) {
		s := pstr(x)
		for _, p := range extCaParts {
			if !strings.HasPrefix(s, p) {
				continue
			}
			title, v := "элементов", strings.TrimPrefix(s, p)
			if p != "элементов " {
				i := strings.Index(s, ": ")
				if i < 0 {
					break
				}
				title, v = s[:i], s[i+2:]
				if j := strings.Index(title, " ("); j > 0 {
					title = title[:j]
				}
			}
			r.put(tup("форма", "(условное оформление)", title), v, true, putOpt{call: -1})
			break
		}
	}
}
