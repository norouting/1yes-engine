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

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
)

// Динамический список формы (реквизит «Список» формы списка, выбора и любой другой) у порта без примера мастера –
// неизвестное значение: «Список.Отбор.Элементы.Добавить(...)», «Список.Параметры.УстановитьЗначениеПараметра(...)» и
// библиотечные помощники отбора списка ничего не оставляли, и правка поля или значения отбора, которую видит
// пользователь (список показывает другие строки), была «без изменений» (бенч мутантов 42:016). Здесь список – объект
// платформы, как у примера мастера (Dynlist: компоновщик с настройками списка из Form.xml), а отбор и параметры, которые
// на нём стоят после открытия, – свойства «отбор» и «параметры» реквизита в итоге формы (ext_props).

// extIsDynlist – реквизит формы a – динамический список: настройки списка из Form.xml или тип (у формы, выгруженной из
// EDT, настроек может не быть – список без отбора и параметров из Form.xml).
func extIsDynlist(a *base.FormAttr) bool {
	return a.List != nil || slices.ContainsFunc(a.Types, func(t string) bool { return strings.Contains(t, "DynamicList") })
}

// extDynlist – начальное значение реквизита формы a – динамического списка.
func (e *Engine) extDynlist(a *base.FormAttr) base.Value {
	var parsed *base.Setting
	if a.List != nil && a.List.Settings != nil {
		parsed = dcs.ParseSettings(a.List.Settings, nil)
	}
	return e.Rt().Dynlist(a, parsed)
}

// extListProps – отбор и параметры динамических списков формы в часть ext (создаёт её): элемент – имя реквизита.
func (e *Engine) extListProps(ext *Dict, st *base.State) *Dict {
	for key, a := range e.Form.Attrs.All() {
		v, _ := st.Mod.Get(key)
		c, ok := v.(*base.Coll)
		if !extIsDynlist(a) || !ok || c.Kind != "p:dynlist" {
			continue
		}
		for _, p := range []struct{ title, text string }{
			{"отбор", e.extFilterText(base.Prop(c, "отбор", nil, st), st)},
			{"параметры", e.extParamsText(base.Prop(c, "параметры", nil, st), st)}} {
			if p.text == "" {
				continue
			}
			if ext == nil {
				ext = NewDict()
			}
			el, _ := ext.Get(a.Name)
			d, ok := el.(*Dict)
			if !ok {
				d = NewDict()
				ext.Set(a.Name, d)
			}
			d.Set(p.title, p.text)
		}
	}
	return ext
}

// extListValue – значение отбора или параметра текстом: невычисленное – «неизвестно».
func (e *Engine) extListValue(v base.Value, st *base.State) string {
	if f, ok := v.(*base.DcsField); ok {
		return f.Path
	}
	if base.Unknown(v) {
		return "неизвестно"
	}
	return e.ValueText(v, st)
}

// extFilterText – используемые элементы отбора f (ОтборКомпоновкиДанных) текстом через « И »; пусто – отбора нет.
func (e *Engine) extFilterText(f base.Value, st *base.State) string {
	c, ok := f.(*base.Coll)
	if !ok {
		if base.Unknown(f) {
			return "неизвестно"
		}
		return ""
	}
	l, ok := base.Prop(c, "элементы", nil, st).(*base.Coll)
	if !ok {
		return ""
	}
	return e.extFilterItems(l, " И ", st)
}

// extFilterItems – используемые элементы списка отбора l текстом через sep (группа – в скобках, «НЕ» – перед ними);
// элемент, добавленный не на всех путях или неизвестного вида, – «неизвестно».
func (e *Engine) extFilterItems(l *base.Coll, sep string, st *base.State) string {
	b := st.R(l)
	var parts []string
	for _, x := range callsList(b) {
		c, ok := x.(*base.Coll)
		if !ok || c.Kind != "p:filteritem" && c.Kind != "p:filtergroup" {
			parts = append(parts, "неизвестно")
			continue
		}
		use := base.Truth(base.Prop(c, "использование", base.U, st))
		if use == false {
			continue
		}
		var s string
		if c.Kind == "p:filtergroup" {
			kind := "and"
			if sv, ok := base.Prop(c, "типгруппы", base.U, st).(*base.SysVal); ok {
				kind = sv.Name
			}
			sub, ok := base.Prop(c, "элементы", nil, st).(*base.Coll)
			if !ok {
				continue
			}
			in := ""
			if kind == "or" {
				in = e.extFilterItems(sub, " ИЛИ ", st)
			} else {
				in = e.extFilterItems(sub, " И ", st)
			}
			if in == "" {
				continue
			}
			if s = "(" + in + ")"; kind == "not" {
				s = "НЕ " + s
			}
		} else {
			cmp := "?"
			if sv, ok := base.Prop(c, "видсравнения", base.U, st).(*base.SysVal); ok && sv.Enum == "видсравнения" {
				cmp = base.Get(base.CmpText, sv.Name, sv.Name)
			}
			s = e.extListValue(base.Prop(c, "левоезначение", base.U, st), st) + " " + cmp
			if cmp != "заполнено" && cmp != "не заполнено" {
				s += " " + e.extListValue(base.Prop(c, "правоезначение", base.U, st), st)
			}
		}
		if use != true {
			s += " (использование неизвестно)"
		}
		parts = append(parts, s)
	}
	if b.Partial != 0 {
		parts = append(parts, "неизвестно")
	}
	return strings.Join(parts, sep)
}

// extParamsText – используемые параметры данных p (ЗначенияПараметровНастроекКомпоновкиДанных) списка: «Имя =
// значение» через «; »; пусто – ни один не задан.
func (e *Engine) extParamsText(p base.Value, st *base.State) string {
	c, ok := p.(*base.Coll)
	if !ok {
		return ""
	}
	l, ok := base.Prop(c, "элементы", nil, st).(*base.Coll)
	if !ok {
		return ""
	}
	b := st.R(l)
	var parts []string
	for _, x := range callsList(b) {
		pc, ok := x.(*base.Coll)
		if !ok {
			continue
		}
		use := base.Truth(base.Prop(pc, "использование", base.U, st))
		name, _ := base.Prop(pc, "параметр", nil, st).(string)
		if use == false || name == "" {
			continue
		}
		s := name + " = " + e.extListValue(base.Prop(pc, "значение", base.U, st), st)
		if use != true {
			s += " (использование неизвестно)"
		}
		parts = append(parts, s)
	}
	if b.Partial != 0 {
		parts = append(parts, "неизвестно")
	}
	return strings.Join(parts, "; ")
}
