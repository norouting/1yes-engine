// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"sort"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
)

// Проверка заполнения: что проверит платформа, решает список проверяемых реквизитов после обработчиков
// (ОбработкаПроверкиЗаполненияНаСервере формы, ОбработкаПроверкиЗаполнения объекта). Не заполненные исполнитель
// видит, только когда значения известны; правка, которая убрала реквизит из проверки или вернула его (условие
// «Если ЭтоГруппа»), на неизвестных данных была «без изменений». Список после обработчиков – в журнал этапов
// присваиваниями «итог проверки заполнения» (порядок не важен платформе – по алфавиту), отчёт сравнивает его до и
// после правки. Обработчик проверки заполнения завершился исключением – запись обрывается, проверки по списку у
// платформы нет: итога нет, и списка «проверит при записи» у записи тоже (WriteCheck).

// ExtCheckOf – присваивание журнала этапов: список проверяемых реквизитов после обработчиков проверки заполнения.
const ExtCheckOf = "итог проверки заполнения"

// extChecked – список проверяемых c после обработчиков в журнал под именем name: строки через запятую по алфавиту,
// неизвестный список (побывал в неисполненном вызове) – неизвестно; обработчики после события n0 журнала завершились
// исключением – ничего.
func (e *Engine) extChecked(st *base.State, name string, c *base.Coll, n0 int) {
	if !base.Ext || e.Trace == nil || c == nil || e.raised(n0) {
		return
	}
	b := st.R(c)
	var v base.Value = base.U
	if b.Partial == 0 {
		var xs []string
		for _, x := range startListItems(b) {
			s, ok := x.(string)
			if !ok {
				xs = nil
				break
			}
			xs = append(xs, s)
		}
		if len(xs) == len(startListItems(b)) {
			sort.Strings(xs)
			v = "(нет)"
			if len(xs) > 0 {
				v = strings.Join(xs, ", ")
			}
		}
	}
	e.Trace.Assign(ExtCheckOf, name, v)
}

// extMark – номер следующего события журнала (для extChecked, raised).
func (e *Engine) extMark() int {
	if e.Trace == nil {
		return 0
	}
	return len(e.Trace.Events)
}
