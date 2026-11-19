// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Слово запроса как имя перед точкой (select.go, prefix).
package dcs_test

import (
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
)

// Как РасчетСебестоимостиПроведениеДокументов.ТекстЗапросаКодыСтрокДляАналитикиУчетаПартий ERP 2.6: источник с
// псевдонимом «Итоги» (ИТОГИ – слово запроса); раздел ИТОГИ по строкам по-прежнему не разбирается.
func TestExtKwAlias(t *testing.T) {
	saved := base.Ext
	t.Cleanup(func() { base.Ext = saved })
	sel := func(text string) *base.QQuery {
		st := dcs.Statements(text)[0]
		return dcs.Select(st.Text, st.Strings)
	}
	const alias = `ВЫБРАТЬ Т.НомерСтроки КАК НомерСтроки,
	ВЫБОР КОГДА Итоги.КоличествоСтрок > 1 ТОГДА Т.НомерСтроки ИНАЧЕ 0 КОНЕЦ КАК КодСтроки
ИЗ Документ.Порча.ВидыЗапасов КАК Т
	ВНУТРЕННЕЕ СОЕДИНЕНИЕ ВТСводно КАК Итоги
	ПО Т.Аналитика.Номенклатура = Итоги.Номенклатура И Итоги.ИмяТабличнойЧасти = "ВидыЗапасов"`
	const totals = `ВЫБРАТЬ Т.Номенклатура КАК Номенклатура, Т.Количество КАК Количество ИЗ ВТ КАК Т
ИТОГИ СУММА(Количество) ПО ОБЩИЕ`

	base.Ext = true
	q := sel(alias)
	if q == nil || len(q.Parts) != 1 || len(q.Parts[0].From) != 2 || q.Parts[0].From[1].Alias != "итоги" {
		t.Fatalf("псевдоним «Итоги»: %#v", q)
	}
	if sel(totals) != nil {
		t.Fatal("ИТОГИ ПО разобран по строкам")
	}
	base.Ext = false
	if sel(alias) != nil {
		t.Fatal("Ext=false: псевдоним «Итоги» разобран")
	}
}
