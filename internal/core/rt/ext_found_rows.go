// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// НайтиСтроки по табличной части, строк которой прогон не знает (записанный объект; строки добавили или загрузили
// кодом): найденные строки неизвестны, и присваивание поля в цикле по ним следа не оставляло («Для Каждого Стр Из
// Объект.Товары.НайтиСтроки(Отбор) Цикл Стр.Цена = 0») – правка такого цикла или пути к нему шла «без изменений», хотя
// цикл прямо по такой табличной части пишет поле событием строк «может быть» (TsLoops). Здесь цикл по найденным строкам
// – как по самой табличной части.

// extFoundRows – массив found – НайтиСтроки табличной части ts с неизвестными строками.
func (e *Engine) extFoundRows(found *base.Coll, ts string) *base.Coll {
	if base.Ext {
		if e.extFound == nil {
			e.extFound = map[int64]string{}
		}
		e.extFound[found.UID] = ts
	}
	return found
}

// extFoundOf – табличная часть, строки которой нашёл НайтиСтроки, давший v; "" – не он.
func (e *Engine) extFoundOf(v base.Value) string {
	if c, ok := v.(*base.Coll); ok && base.Ext {
		return e.extFound[c.UID]
	}
	return ""
}

// Строка, которую дал поиск по такой табличной части, – тоже: «Стр = Товары.Найти(...)», «Стр = Строки[0]» (Строки –
// найденные НайтиСтроки), «Стр = ?(Строки.Количество() = 0, Товары.Добавить(), Строки[0])» – неизвестное значение, и
// присваивание её поля следа не оставляло. Такая переменная до конца процедуры (или другого присваивания) – как
// переменная цикла по табличной части (extCurRow, TsLoops).

// extRowExpr – табличная часть объекта со строками, которые прогон не знает, строку которой даёт выражение x (поиск,
// индекс, ?(...) с такой строкой и новой строкой той же табличной части или Неопределено); "" – не такое выражение.
func (e *Engine) extRowExpr(x bsl.Expr, st *base.State) string {
	switch t := x.(type) {
	case *bsl.I:
		ts, _ := e.extRowSrc(t.X, st)
		return ts
	case *bsl.F:
		m, ok := t.Fn.(*bsl.M)
		if !ok {
			return ""
		}
		ts, found := e.extRowSrc(m.X, st)
		switch m.Key {
		case "получить", "get":
			return ts
		case "найти", "find", "добавить", "add", "вставить", "insert":
			if !found { // у массива найденных – номер элемента
				return ts
			}
		}
	case *bsl.Cond:
		a, b := e.extRowExpr(t.Then, st), e.extRowExpr(t.Else, st)
		switch {
		case a != "" && (a == b || extUndefLit(t.Else)):
			return a
		case b != "" && extUndefLit(t.Then):
			return b
		}
	}
	return ""
}

// extRowSrc – табличная часть объекта, которую называет x («Товары» в модуле объекта, «Объект.Товары»,
// «ЭтотОбъект.Товары»), или массив её найденных строк (found); "" – не такое выражение.
func (e *Engine) extRowSrc(x bsl.Expr, st *base.State) (ts string, found bool) {
	var v base.Value
	switch t := x.(type) {
	case *bsl.N:
		if got, ok := stmtTop(st).Get(t.Key); ok {
			if ts := e.extFoundOf(got); ts != "" {
				return ts, true
			}
			v = got
		} else if e.Ctx().Kind == "object" {
			v, _ = st.Obj.Get(t.Key)
		}
	case *bsl.M:
		n, ok := t.X.(*bsl.N)
		if !ok {
			return "", false
		}
		switch {
		case (n.Key == "объект" || n.Key == "object") && e.Ctx().Kind == "form",
			(n.Key == "этотобъект" || n.Key == "thisobject") && e.Ctx().Kind == "object":
			v, _ = st.Obj.Get(t.Key)
		}
	}
	if sp, ok := v.(*base.Sp); ok && (sp.Kind == "table" || sp.Kind == "tablex") && st.Obj.Has(py.Lower(sp.Name)) {
		return sp.Name, false
	}
	return "", false
}

// extUndefLit – x – литерал Неопределено.
func extUndefLit(x bsl.Expr) bool {
	c, ok := x.(*bsl.C)
	return ok && c.V == nil
}
