// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md)
package source

import (
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
)

// ExtFunctionalOptionParams – {параметр функциональных опций: с чем он связан} – строки <xr:Item> его «Использования»
// («InformationRegister.Имя.Dimension.Измерение», «Catalog.Имя»), основной конфигурации и расширений. По ним
// ПолучитьФункциональнуюОпцию(Имя, Параметры) отбирает записи места хранения опции. Один раз на коммит.
func (r *Repo) ExtFunctionalOptionParams() (*py.Dict[string, []string], error) {
	v, err := r.Cached("_functional_option_params.json", func() (any, error) {
		by := py.NewDict[string, []string]()
		for _, g := range []string{"cf/FunctionalOptionsParameters/*.xml", "cfe/*/FunctionalOptionsParameters/*.xml"} {
			ms, err := r.SearchAll("<xr:Item", g)
			if err != nil {
				return nil, err
			}
			for _, m := range ms {
				text, err := item(m, "text")
				if err != nil {
					return nil, err
				}
				fp, err := item(m, "file_path")
				if err != nil {
					return nil, err
				}
				s := canon.PyStr(text)
				_, rest, ok := strings.Cut(s, ">")
				if !ok {
					continue
				}
				use, _, ok := strings.Cut(rest, "</xr:Item>")
				if !ok {
					continue
				}
				name := strings.TrimSuffix(rsplitLast(canon.PyStr(fp)), ".xml")
				by.Set(name, append(by.SetDefault(name, []string{}), py.Strip(use)))
			}
		}
		out := canon.Obj{}
		for k, lst := range by.All() {
			out = append(out, canon.KV{K: k, V: lst})
		}
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	d, err := listDict(v)
	if err != nil {
		return nil, err
	}
	return d, nil
}
