// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext) Вложенная выборка табличной части после ВЫРАЗИТЬ (select.go, fieldsAfter).
package dcs_test

import (
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
)

// Как запрос реквизитов при проведении списания безналичных ERP: колонка «ВЫРАЗИТЬ(Д.Ссылка КАК Документ.Имя).
// ТабличнаяЧасть.(Поле)» – то же, что «Д.Ссылка.ТабличнаяЧасть.(Поле)».
func TestExtCastTsel(t *testing.T) {
	saved := base.Ext
	t.Cleanup(func() { base.Ext = saved })
	sel := func(text string) *base.QQuery {
		st := dcs.Statements(text)[0]
		return dcs.Select(st.Text, st.Strings)
	}
	const text = `ВЫБРАТЬ Д.Ссылка КАК Ссылка,
	ВЫРАЗИТЬ(Д.Ссылка КАК Документ.Списание).Расшифровка.(Заявка, Сумма КАК Сумма) КАК Расшифровка
ИЗ Шапка КАК Д
ГДЕ Д.Ссылка = &Ссылка`
	const notRef = `ВЫБРАТЬ ВЫРАЗИТЬ(Д.Имя КАК СТРОКА(10)).Расшифровка.(Заявка) КАК Р ИЗ Шапка КАК Д`

	base.Ext = true
	q := sel(text)
	if q == nil || len(q.Parts) != 1 || len(q.Parts[0].Cols) != 2 {
		t.Fatalf("запрос не разобран: %#v", q)
	}
	col := q.Parts[0].Cols[1]
	x, _ := col[2].(base.Tuple)
	if len(x) != 3 || x[0] != "tsel" {
		t.Fatalf("колонка – не вложенная выборка: %#v", col)
	}
	path := x[1].(base.Tuple)
	if len(path) != 3 || path[0] != "Д" || path[1] != "Ссылка" || path[2] != "Расшифровка" {
		t.Errorf("путь вложенной выборки: %#v", path)
	}
	if cols := x[2].(base.QCols); len(cols) != 2 {
		t.Errorf("колонки вложенной выборки: %#v", cols)
	}
	if sel(notRef) != nil {
		t.Error("ВЫРАЗИТЬ к примитивному типу с табличной частью разобран")
	}
	base.Ext = false
	if sel(text) != nil {
		t.Fatal("Ext=false: вложенная выборка после ВЫРАЗИТЬ разобрана")
	}
}
