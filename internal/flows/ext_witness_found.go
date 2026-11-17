// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Так же строкам, которые находит поиск в таблице формы: «Найденные = Подписанты.НайтиСтроки(Новый Структура("Активный",
// Истина)); Если Найденные.Количество() = 0 Тогда ... Иначе <правка>» в команде формы – у только что открытой формы
// таблица пуста, найденных строк нет ни при каком допущении, и ветка правки не исполнялась (бенч многострочных мутантов
// 09.11, 201:023). Допущение «Найденные.Количество() = N» (N ≥ 1) имени, которое процедура правки присвоила поиском в
// реквизите формы по отбору из констант («Новый Структура("Поле", Значение)» прямо в вызове или в имени, которое
// процедура присвоила один раз, с «Вставить("Поле", Значение)»), – данные сценария «ЭтаФорма.Имя»: N строк с полями
// отбора (rt/ext_form_rows.go).

// extFound – поиск строк таблицы формы: имя реквизита и поля отбора.
type extFound struct {
	table  string
	filter canon.Obj
}

// extFoundRowsCount – данные сценария data и строки таблиц формы attrs (имя в нижнем регистре → имя), которые находит
// поиск процедуры proc модуля text, по допущениям vals.
func extFoundRowsCount(data, vals canon.Obj, attrs map[string]string, text, proc string) canon.Obj {
	var found map[string]extFound
	for _, kv := range vals {
		n, ok := strings.CutSuffix(kv.K, ".количество()")
		if !ok {
			n, ok = strings.CutSuffix(kv.K, ".count()")
		}
		if !ok || isBool(kv.V) || !py.IsNum(kv.V) || !py.Ge(kv.V, int64(1)) {
			continue
		}
		if found == nil {
			found = extFoundSearches(text, proc, attrs)
		}
		f, ok := found[n]
		if !ok || get(data, "ЭтаФорма."+f.table) != nil {
			continue
		}
		c := int64(1)
		if x, ok := kv.V.(int64); ok && x <= extCountMax {
			c = x
		}
		rows := make([]any, c)
		for i := range rows {
			rows[i] = f.filter
		}
		data = set(data, "ЭтаФорма."+f.table, rows)
	}
	return data
}

// extFoundSearches – имена (ключ), которые процедура proc модуля text присвоила поиском «Таблица.НайтиСтроки(Отбор)» в
// реквизите формы attrs по отбору из констант.
func extFoundSearches(text, proc string, attrs map[string]string) map[string]extFound {
	out := map[string]extFound{}
	m := wModule(text)
	sets, filters := map[string]int{}, map[string]canon.Obj{}
	var finds []*bsl.Set
	extEachStmt(m, func(p *bsl.Proc, s bsl.Stmt) {
		if p.Key != py.Lower(proc) {
			return
		}
		switch x := s.(type) {
		case *bsl.Set:
			k := wKey(x.Target)
			sets[k]++
			if f, ok := extFilterNew(x.Value); ok {
				filters[k] = f
			}
			finds = append(finds, x)
		case *bsl.Call: // Отбор.Вставить("Поле", Значение)
			f, ok := x.X.(*bsl.F)
			if !ok {
				return
			}
			mm, ok := f.Fn.(*bsl.M)
			if !ok || mm.Key != "вставить" && mm.Key != "insert" || len(f.Args) != 2 {
				return
			}
			k := wKey(mm.X)
			c, isC := f.Args[1].(*bsl.C)
			if name, ok := strConst(f.Args[0]); ok && isC && c.V != nil && filters[k] != nil {
				filters[k] = set(filters[k], py.Strip(name), c.V)
			}
		}
	})
	for _, x := range finds {
		f, ok := x.Value.(*bsl.F)
		if !ok || len(f.Args) != 1 || sets[wKey(x.Target)] != 1 {
			continue
		}
		mm, ok := f.Fn.(*bsl.M)
		if !ok || mm.Key != "найтистроки" && mm.Key != "findrows" {
			continue
		}
		t, ok := mm.X.(*bsl.N)
		if !ok {
			continue
		}
		name, attr := attrs[t.Key]
		if !attr {
			continue
		}
		filter, ok := extFilterNew(f.Args[0])
		if n, isN := f.Args[0].(*bsl.N); isN && sets[n.Key] == 1 {
			filter, ok = filters[n.Key], filters[n.Key] != nil
		}
		if ok && len(filter) > 0 {
			out[wKey(x.Target)] = extFound{name, filter}
		}
	}
	return out
}

// extFilterNew – «Новый Структура("Поле1, Поле2", Значение1, Значение2)» с константами → поля; без значений – пустой
// отбор (его заполнит «Вставить»).
func extFilterNew(e bsl.Expr) (canon.Obj, bool) {
	x, ok := e.(*bsl.New)
	if !ok || py.Lower(x.Type) != "структура" && py.Lower(x.Type) != "structure" {
		return nil, false
	}
	out := canon.Obj{}
	if len(x.Args) == 0 {
		return out, true
	}
	keys, ok := strConst(x.Args[0])
	if !ok {
		return nil, false
	}
	for i, k := range strings.Split(keys, ",") {
		if i+1 >= len(x.Args) {
			return nil, false // поле без значения – отбор по пустому
		}
		c, ok := x.Args[i+1].(*bsl.C)
		if !ok || c.V == nil {
			return nil, false
		}
		out = set(out, py.Strip(k), c.V)
	}
	return out, true
}
