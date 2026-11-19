// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// ПолучитьФункциональнуюОпцию(Имя, Параметры) в прогоне с данными базы (engine repost --base): опция, которая хранится
// в ресурсе регистра сведений, переданного в данных базы целиком, – по его записям. Параметры, связанные с измерениями
// регистра («Использование» параметра функциональных опций), отбирают записи; параметр «Период» – дата среза. Значение
// известно, когда его не меняет толкование отбора: все отобранные записи дают одно значение (у периодического регистра
// с периодом – и первая из них не позже периода), записей нет – пустое значение ресурса. Иначе, и без данных базы, –
// неизвестно, как раньше (base.Fo). Без этого ERP 2.6.2 (принятие к учёту ОС) скрывала по неизвестному
// «ПлательщикНалогаНаПрибыль» реквизит ПорядокУчетаНУ, и прогон на допущении чистил его перед записью: НУ не принят к
// учёту, хотя организация – плательщик.

// FoStore – метаданные функциональных опций (rt.Movements.FoStore): Locations – {опция: где хранится значение}
// (source.Repo.FunctionalOptionLocations), Params – {параметр функциональных опций: с чем связан}
// (source.Repo.ExtFunctionalOptionParams).
type FoStore struct {
	Locations *py.Dict[string, string]
	Params    *py.Dict[string, []string]
	once      sync.Once
	locs      map[string]string   // нижний регистр
	params    map[string][]string // нижний регистр
}

func (s *FoStore) init() {
	s.once.Do(func() {
		s.locs, s.params = map[string]string{}, map[string][]string{}
		if s.Locations != nil {
			for k, v := range s.Locations.All() {
				s.locs[py.Lower(k)] = v
			}
		}
		if s.Params != nil {
			for k, v := range s.Params.All() {
				s.params[py.Lower(k)] = v
			}
		}
	})
}

// FoParams – base.Engine (по запросу base): ПолучитьФункциональнуюОпцию(Имя, Параметры).
func (b baseEng) FoParams(v []base.Value, st *base.State) base.Value {
	return b.Engine.extFoParams(v, st)
}

func (e *Engine) extFoParams(v []base.Value, st *base.State) base.Value {
	fs := e.extFoStore
	name, ok := v[0].(string)
	if !ok || fs == nil || e.extRows == nil {
		return base.U
	}
	fs.init()
	parts := strings.Split(fs.locs[py.Lower(name)], ".")
	if len(parts) != 4 || parts[0] != "InformationRegister" || parts[2] != "Resource" {
		return base.U
	}
	reg, res := parts[1], py.Lower(parts[3])
	p, ok := v[1].(*base.Coll)
	if !ok || (p.Kind != "struct" && p.Kind != "fstruct") {
		return base.U
	}
	props := st.R(p).P()
	m := e.extMetaOf("InformationRegister", reg)
	if props == nil || m == nil {
		return base.U
	}
	var types []string
	for n, a := range m.Attrs.All() {
		if py.Lower(n) == res && a.Role == "Resource" {
			types = a.Types
		}
	}
	if types == nil {
		return base.U
	}
	periodic := m.Periodicity != "" && py.Lower(m.Periodicity) != "nonperiodical"
	pref := "informationregister." + py.Lower(reg) + ".dimension."
	flt := py.NewDict[string, base.Value]()
	var upTo *base.Date
	for k, en := range props.All() {
		k = py.Lower(k)
		if k == "период" {
			if !periodic {
				continue
			}
			d, ok := en.V.(*base.Date)
			if !ok {
				return base.U
			}
			upTo = d
			continue
		}
		for _, use := range fs.params[k] {
			if dim, ok := strings.CutPrefix(py.Lower(use), pref); ok {
				flt.Set(dim, en.V)
			}
		}
	}
	src := e.extBaseSrc(&base.QSrc{Meta: base.QMeta{Kind: "InformationRegister", Name: reg}})
	if src == nil {
		return base.U // регистра нет в данных – в Asked
	}
	var got base.Value
	have, early := false, false
	for _, r := range src.Rows {
		row, _ := r.(*py.Dict[string, base.Value])
		if row == nil {
			return base.U
		}
		hit := true
		for f, want := range flt.All() {
			x, _ := row.Get(f)
			eq := e.Rt().Eq1C(x, want)
			if eq != true && eq != false {
				return base.U
			}
			if eq == false {
				hit = false
				break
			}
		}
		if !hit {
			continue
		}
		x, _ := row.Get(res)
		if have {
			if e.Rt().Eq1C(x, got) != true {
				return base.U
			}
		} else {
			got, have = x, true
		}
		if upTo != nil {
			if d, ok := row.Get("период"); ok {
				if dd, ok := d.(*base.Date); ok && dd.S <= upTo.S {
					early = true
				}
			}
		}
	}
	if !have {
		if ev := base.EmptyValue(types); ev != nil && ev != base.U {
			return ev
		}
		return base.U
	}
	if upTo != nil && !early {
		return base.U // на дату периода записи нет: срез и записи регистра дают разное
	}
	return got
}
