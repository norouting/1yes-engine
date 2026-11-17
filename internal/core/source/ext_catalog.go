// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package source

import (
	"strings"

	"github.com/1yes-pro/engine/internal/py"
)

// ExtOverlayCatalog – каталог копии Overlay с объектами и общими модулями, которые правка добавила в состав
// (Configuration.xml конфигурации и расширений из файлов правки), сверх каталога исходного Repo. У Python копия делит
// каталог исходного: объект, который черновик добавил в состав вместе с его файлом, прогону «после» неизвестен –
// Справочники.Новый на пути становился исключением «Поле объекта не обнаружено», а 1С такую конфигурацию загружает.
// Состав правка не меняла – каталог исходного. Состав (InComposition) копия тоже берёт у исходного – у правки, которая
// меняет Configuration.xml, он читается заново. Новые экспортные процедуры глобальных модулей правки – в Global
// (extOverlayGlobals). Не копия Overlay – ничего.
func (r *Repo) ExtOverlayCatalog() error {
	if r.parent == nil || r.Over == nil {
		return nil
	}
	c, err := r.parent.Catalog()
	if err != nil {
		return err
	}
	exts, err := r.Extensions()
	if err != nil {
		return err
	}
	bases := []string{""}
	for _, e := range exts {
		bases = append(bases, r.ExtRoot+"/"+e)
	}
	var objs, commons [][2]string // (ключ каталога, имя)
	for _, b := range bases {
		x, ok, mine, err := r.Over("Configuration.xml", b)
		if err != nil {
			return err
		}
		if !ok || !mine {
			continue
		}
		ext := strings.TrimPrefix(b, r.ExtRoot+"/")
		r.mu.Lock()
		delete(r.compKnown, ext) // состав – из Configuration.xml правки, не из копии исходного (InComposition)
		r.mu.Unlock()
		for _, tn := range tagPairs(afterChildObjects(string(x))) {
			switch {
			case TypeDirs.Has(tn[0]) && c.Objects != nil && !c.Objects.Has(tn[0]+"."+py.Lower(tn[1])):
				objs = append(objs, [2]string{tn[0] + "." + py.Lower(tn[1]), tn[1]})
			case tn[0] == "CommonModule" && c.Common != nil && !c.Common.Has(py.Lower(py.Strip(tn[1]))):
				commons = append(commons, [2]string{py.Lower(py.Strip(tn[1])), py.Strip(tn[1])})
			}
		}
	}
	globs, err := r.extOverlayGlobals(c, bases, commons)
	if err != nil {
		return err
	}
	if objs != nil || commons != nil || globs != nil {
		cp := *c
		if objs != nil {
			cp.Objects = c.Objects.Copy()
			for _, o := range objs {
				cp.Objects.SetDefault(o[0], o[1])
			}
		}
		if commons != nil {
			cp.Common = c.Common.Copy()
			for _, o := range commons {
				cp.Common.SetDefault(o[0], o[1])
			}
		}
		if globs != nil {
			cp.Global = c.Global.Copy()
			for _, o := range globs {
				cp.Global.SetDefault(o[0], o[1])
			}
		}
		c = &cp
	}
	r.mu.Lock()
	r.catalog = c
	r.mu.Unlock()
	return nil
}

// extOverlayGlobals – экспортные процедуры глобальных общих модулей (<Global>true</Global>), которых нет в Global
// каталога c: у модуля, который правка добавила в состав (commons), и у глобального модуля каталога, текст которого
// правка меняет. Их зовут без имени модуля – иначе вызов новой процедуры был «Процедура или функция с указанным именем
// не определена», а 1С его компилирует (проба x-glob, 02.11). Модуль, который правка сделала глобальным, – нет.
func (r *Repo) extOverlayGlobals(c *Catalog, bases []string, commons [][2]string) ([][2]string, error) {
	if c.Global == nil {
		return nil, nil
	}
	cands := map[string]bool{}
	for _, o := range commons {
		cands[o[1]] = true
	}
	for _, m := range c.Global.Values() {
		cands[m] = true
	}
	var out [][2]string
	for _, n := range sortedKeys(cands) {
		global := false
		for _, b := range bases {
			_, ok, mine, err := r.Over("CommonModules/"+n+"/Ext/Module.bsl", b)
			if err != nil {
				return nil, err
			}
			if !ok || !mine {
				continue
			}
			x, _, err := r.Read("CommonModules/"+n+".xml", b)
			if err != nil {
				return nil, err
			}
			if b != "" && x == "" { // заимствованный модуль – признак у основной конфигурации
				if x, _, err = r.Read("CommonModules/"+n+".xml", ""); err != nil {
					return nil, err
				}
			}
			global = global || strings.Contains(x, "<Global>true</Global>")
		}
		if !global {
			continue
		}
		mods, err := r.ModuleTexts("common", "", n)
		if err != nil {
			return nil, err
		}
		for _, m := range mods {
			for _, p := range exportProc.FindAll(m.Text) {
				if k := py.Lower(p); !c.Global.Has(k) {
					out = append(out, [2]string{k, n})
				}
			}
		}
	}
	return out, nil
}
