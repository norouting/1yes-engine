// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Параметры отчёта из панели 1Yes (только Go, base.Ext; список – conform/EXT.md): «Сформировать» на значениях
// параметров данных и отбора, которые пользователь выбрал на странице (О10, 06-report-scenario.md). Данные сценария
// «Настройки.Параметр:<Имя>» – значение параметра данных схемы: элемент параметров данных варианта получает значение и
// используется; у варианта его нет (параметр схемы без пользовательской настройки, как «Отображать ПР и ВР» ERP) –
// элемент добавляется, как его добавляет платформа по схеме. «Настройки.Отбор:<Поле>» – значение элемента отбора
// варианта по этому полю (верхнего уровня), он используется. Ссылка «Вид.Объект №N» – запись N базы примера. Нет таких
// данных – вариант как был.
package rt

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// ключи SettingData значений из панели 1Yes (данные «Настройки.Параметр:<Имя>», «Настройки.Отбор:<Поле>»)
const (
	ExtParamKey  = "параметр:"
	ExtFilterKey = "отбор:"
)

// extParamsApply – значения параметров данных и отбора из панели 1Yes в настройки варианта settings (до
// компоновщика), по порядку ключей: параметр не из схемы, стандартный период (он – пользовательской настройкой) и поле
// без элемента отбора – мимо.
func (e *Engine) extParamsApply(settings base.Value, st *base.State) {
	if !base.Ext || e.Schema == nil {
		return
	}
	var keys []string
	for k := range e.SettingData {
		if strings.HasPrefix(k, ExtParamKey) || strings.HasPrefix(k, ExtFilterKey) {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return
	}
	slices.Sort(keys)
	elems := func(part string) *base.Coll {
		l, _ := base.Prop(base.Prop(settings, part, nil, st), "элементы", nil, st).(*base.Coll)
		return l
	}
	for _, k := range keys {
		if f, ok := strings.CutPrefix(k, ExtFilterKey); ok {
			e.extFilterApply(elems("отбор"), f, e.SettingData[k], st)
			continue
		}
		p, ok := e.Schema.Params.Get(strings.TrimPrefix(k, ExtParamKey))
		lst := elems("параметрыданных")
		if !ok || lst == nil || len(p.Types) == 1 && p.Types[0] == "v8:StandardPeriod" {
			continue
		}
		v := e.extValue(e.SettingData[k], p.Types, p.Title)
		var hit *base.Coll
		for _, x := range dcrElems(st.R(lst)) {
			xc, isColl := x.(*base.Coll)
			if !isColl {
				continue
			}
			if n, isStr := base.Prop(xc, "параметр", nil, st).(string); isStr && py.Lower(n) == py.Lower(p.Name) {
				hit = xc
				break
			}
		}
		if hit != nil {
			d := st.W(hit).P()
			n := "Значение"
			if old, ok := d.Get("значение"); ok {
				n = old.Name
			}
			d.Set("значение", base.E(n, v))
			d.Set("использование", base.E("Использование", true))
			continue
		}
		st.W(lst).L().Append(e.Rt().ParamValue(p.Name, v, true, false))
	}
}

// extFilterApply – значение raw элементу отбора варианта по полю field (верхнего уровня, первому): правое значение и
// использование.
func (e *Engine) extFilterApply(lst *base.Coll, field string, raw any, st *base.State) {
	if lst == nil {
		return
	}
	for _, x := range dcrElems(st.R(lst)) {
		xc, isColl := x.(*base.Coll)
		if !isColl || xc.Kind != "p:filteritem" {
			continue
		}
		left, _ := base.Prop(xc, "левоезначение", nil, st).(*base.DcsField)
		if left == nil || py.Lower(left.Path) != field {
			continue
		}
		v := e.extValue(raw, e.Schema.FieldTypes(left.Path), e.Schema.FieldTitle(left.Path))
		d := st.W(xc).P()
		n := "ПравоеЗначение"
		if old, ok := d.Get("правоезначение"); ok {
			n = old.Name
		}
		d.Set("правоезначение", base.E(n, v))
		d.Set("использование", base.E("Использование", true))
		return
	}
}

// extValue – значение из панели по типам: ссылка «Вид.Объект №N» – запись N базы примера, иначе – как данные
// сценария (Convert).
func (e *Engine) extValue(raw any, types []string, title string) base.Value {
	ts := []string{}
	for _, t := range types {
		if t != "" {
			ts = append(ts, t)
		}
	}
	if s, ok := raw.(string); ok && smpAnsTypedRe.FullMatch(py.Strip(s)) != nil {
		return e.AnswerValue(raw, ts, title)
	}
	return e.Convert(raw, ts, title)
}
