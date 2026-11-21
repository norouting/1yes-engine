// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext)
package source

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// regRecordRe – регистр в «Движениях» документа: <xr:Item xsi:type="xr:MDObjectRef">ВидRegister.Имя</xr:Item>.
var regRecordRe = pyre.MustCompile(`<xr:Item xsi:type="xr:MDObjectRef">(\w+Register\.[^<\s]+)</xr:Item>`, 0)

// ExtRegisterRecords – {документ: регистры его движений «ВидRegister.Имя»} – RegisterRecords XML документов основной
// конфигурации и расширений; документа без движений в словаре нет. По нему МетаДокумент.Движения.Содержит(Регистр)
// любого документа без чтения его метаданных: ERP так перебирает Метаданные.Документы
// (РасчетСебестоимостиПрикладныеАлгоритмы.ДокументыСРазнымиПериодамиИлиОрганизациямиВДвижениях). Один раз на коммит.
func (r *Repo) ExtRegisterRecords() (*py.Dict[string, []string], error) {
	v, err := r.Cached("_register_records.json", func() (any, error) {
		by := py.NewDict[string, []string]()
		for _, g := range []string{"cf/Documents/*.xml", "cfe/*/Documents/*.xml"} {
			ms, err := r.SearchAll("Register.", g)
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
				// XML самого документа: «.../Documents/Имя.xml», не его форм и макетов
				path := strings.Split(canon.PyStr(fp), "/")
				if len(path) < 2 || path[len(path)-2] != "Documents" || !strings.HasSuffix(path[len(path)-1], ".xml") {
					continue
				}
				g := regRecordRe.Search(canon.PyStr(text))
				if g == nil {
					continue
				}
				name := strings.TrimSuffix(path[len(path)-1], ".xml")
				regs := by.SetDefault(name, []string{})
				if reg := g.Group(1); !slices.Contains(regs, reg) {
					by.Set(name, append(regs, reg))
				}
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
	return listDict(v)
}
