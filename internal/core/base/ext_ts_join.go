// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package base

import "github.com/1yes-pro/engine/internal/py"

// Табличная часть объекта после ветвления по неизвестному условию, в одной ветке которого код добавил строку
// («Если ... Тогда Строка = Объект.Товары.Добавить(); ... КонецЕсли»): у одного пути она – «строки изменены» (Sp
// tablex) или таблица с известными строками нового объекта (rt/ext_new_rows.go), у другого – прежняя (Sp table). У
// порта слияние разных значений – неизвестно: дальше «Объект.Товары» – уже не табличная часть объекта, и следующая
// «Объект.Товары.Добавить()» давала строку без следа – правка поля этой строки была «без изменений» (бенч мутантов
// 56:001). Здесь слитое – та же табличная часть со строками «неизвестны» (Sp tablex), как у записанного объекта после
// Добавить: какие строки, неизвестно, но это строки той же табличной части.

// extTsJoin – слияние двух путей, где x и y – одна табличная часть объекта; ok=false – не она.
func extTsJoin(x, y Value) (Value, bool) {
	n, ok := extTsName(x)
	if !ok {
		return nil, false
	}
	if m, ok := extTsName(y); !ok || py.Lower(m) != py.Lower(n) {
		return nil, false
	}
	return &Sp{Kind: "tablex", Name: n}, true
}

// extTsName – имя табличной части объекта: заготовка (Sp table, tablex) или таблица с отметкой «\x00ts».
func extTsName(v Value) (string, bool) {
	switch x := v.(type) {
	case *Sp:
		return x.Name, x.Kind == "table" || x.Kind == "tablex"
	case *Coll:
		if x.Kind != "p:vt" || x.B == nil {
			return "", false
		}
		if p, ok := x.B.D.(*Props); ok {
			if e, ok := p.Get("\x00ts"); ok {
				s, _ := e.V.(string)
				return s, s != ""
			}
		}
	}
	return "", false
}
