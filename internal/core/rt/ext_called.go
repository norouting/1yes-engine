// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Вызвано правкой: процедура правки зовёт метод платформы (не процедуру конфигурации) отдельным оператором –
// «УсловноеОформление.Элементы.Очистить()», «СписокОбластей.Добавить("Служебная", "1")», «УстановитьСсылкуНового(С)»,
// «Массив.Добавить(Справочники.Состояния.Бронь)» – а то, что метод меняет, прогон дальше не видит (коллекция, которую
// потом читают при неизвестных данных, оформление, ссылка нового). Убранный вызов или другой аргумент-литерал были «без
// изменений». Здесь каждый такой вызов – присваивание журнала этапов «вызвано правкой»: «Получатель.Метод» – два
// последних звена получателя и метод, без процедуры (extCalledName), значение – аргументы текстом кода («да» – без
// аргументов). Как присвоено правкой – пункт, только когда больше ничего не видно (flows: extBehind). Оператор,
// который исполнил процедуру конфигурации (своего модуля, общего модуля, обработчик записи), – нет: её видно иначе
// (вход вызова, её события); кроме метода коллекции платформы в локальной переменной (extSafeRecv): сам он кода
// конфигурации не исполняет, процедура – из аргумента («Заголовок.Добавить(Новый ФорматированнаяСтрока(Т, Новый
// Шрифт(, , Истина), Модуль.Цвет(Ф)))»), и убранный или изменённый такой вызов был «без изменений» (бенч мутантов
// 36:008).

// ExtCalledOf – присваивание журнала этапов: вызов метода платформы процедурой правки («Получатель.Метод»).
const ExtCalledOf = "вызвано правкой"

// extCalled – оператор-вызов x исполнен (локальные переменные – в st); runs – число исполненных процедур
// конфигурации до него (extRuns).
func (e *Engine) extCalled(x bsl.Expr, runs int, st *base.State) {
	f, ok := x.(*bsl.F)
	if !ok || e.extRuns != runs && !extSafeRecv(f, st) {
		return
	}
	if _, ok := e.extWatchedTop(); !ok {
		return
	}
	name := extCalledName(f.Fn)
	if !e.extOutRoom(ExtCalledOf, name) {
		return
	}
	args := make([]string, len(f.Args))
	for i, a := range f.Args {
		if a != nil {
			args[i] = extExprText(a)
		}
	}
	v := strings.Join(args, ", ")
	if strings.TrimSpace(strings.ReplaceAll(v, ",", "")) == "" {
		v = "да"
	}
	e.extOutEvent(ExtCalledOf, name, v)
}

// extCalledName – вызов fn в ключе «вызвано правкой»: два последних звена получателя и метод, первая буква звена –
// заглавная. Тот же вызов, вынесенный в новую процедуру правки («Форма.Объект.Товары.Очистить()» вместо
// «объект.Товары.Очистить()» в каждой процедуре, откуда её вынесли), – тот же ключ на том же этапе, а не «убран» в
// каждой процедуре и «добавлен» в новой (ретро-скан Клиент1, 15481: 1 → 15 пунктов).
func extCalledName(fn bsl.Expr) string {
	var parts []string
	x := fn
	for len(parts) < 3 {
		m, ok := x.(*bsl.M)
		if !ok {
			break
		}
		parts, x = append(parts, m.Name), m.X
	}
	if len(parts) < 3 && x != nil {
		parts = append(parts, extExprText(x))
	}
	slices.Reverse(parts)
	for i, p := range parts {
		if r, n := utf8.DecodeRuneInString(p); unicode.IsLower(r) {
			parts[i] = string(unicode.ToUpper(r)) + p[n:]
		}
	}
	return strings.Join(parts, ".")
}

// extSafeKinds – коллекции платформы, методы которых кода конфигурации не исполняют.
var extSafeKinds = map[string]bool{"array": true, "farray": true, "struct": true, "fstruct": true, "map": true,
	"fmap": true, "p:list:vl": true, "p:vt": true}

// extSafeRecv – вызов f – метод коллекции платформы (extSafeKinds) в локальной переменной процедуры.
func extSafeRecv(f *bsl.F, st *base.State) bool {
	m, ok := f.Fn.(*bsl.M)
	if !ok || st == nil {
		return false
	}
	n, ok := m.X.(*bsl.N)
	if !ok {
		return false
	}
	v, _ := stmtTop(st).Get(n.Key)
	c, ok := v.(*base.Coll)
	return ok && extSafeKinds[c.Kind]
}
