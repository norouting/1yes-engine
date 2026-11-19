// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
)

// Тип реквизита, измерения, ресурса объекта метаданных («Метаданные.РегистрыНакопления.Имя.Ресурсы.Найти(Поле).Тип») и
// стандартного реквизита Период регистра – по метаданным объекта, без примера мастера. У порта – неизвестно, а механизм
// себестоимости ERP (РасчетСебестоимостиПроведениеДокументов.ДобавитьОписаниеПоляОперации) по этим типам делит поля
// на числовые и прочие: на допущении «не число» список числовых полей пуст, текст выборки кончается запятой,
// ПроведениеДокументов.СтруктураПолейВыборки бросает «Для всех полей выборки должен быть задан псевдоним», и движения
// документа (таможенная декларация на импорт ERP 2.6) не формируются.

// extMetaType – Тип объекта метаданных parts (Вид, Имя, Реквизит | Ресурс | Измерение | СтандартныйРеквизит, Поле);
// метаданных или поля нет – неизвестно.
func (e *Engine) extMetaType(parts []string) base.Value {
	if len(parts) != 4 {
		return base.U
	}
	m := e.extMetaOf(parts[0], parts[1])
	if m == nil {
		return base.U
	}
	low := py.Lower(parts[3])
	if parts[2] == "СтандартныйРеквизит" {
		register := parts[0] == "AccumulationRegister" ||
			parts[0] == "InformationRegister" && m.Periodicity != "" && m.Periodicity != "Nonperiodical"
		if register && low == "период" {
			return &base.TypeDesc{Names: []string{"дата"}, Quals: []base.Qual{{K: "datetime", V: true}}}
		}
		return base.U
	}
	role, ok := metaRtRoles[parts[2]]
	if !ok {
		return base.U
	}
	for n, a := range m.Attrs.All() {
		r := a.Role
		if r == "" {
			r = "Attribute"
		}
		if r == role && py.Lower(n) == low {
			return extAttrTd(a)
		}
	}
	return base.U
}

// extAttrTd – ОписаниеТипов реквизита по его метаданным: типы и квалификаторы (как DefinedTd у определяемого типа);
// тип не описать – неизвестно.
func extAttrTd(a *meta.Attr) base.Value {
	td, ok := base.TdAttr(a.Types, a.Fixed, a.Length).(*base.TypeDesc)
	if !ok {
		return base.U
	}
	q := []base.Qual{{K: "datetime", V: a.DateTime}}
	for _, x := range []struct {
		k string
		v *int
	}{{"digits", a.Digits}, {"fraction", a.Fraction}, {"length", a.Length}} {
		if x.v != nil {
			q = append(q, base.Qual{K: x.k, V: int64(*x.v)})
		}
	}
	if a.Fixed && len(td.Names) == 1 && td.Names[0] == "строка" && a.Length != nil && *a.Length != 0 {
		q = append(q, base.Qual{K: "fixed", V: true})
	}
	return &base.TypeDesc{Names: td.Names, Quals: q}
}
