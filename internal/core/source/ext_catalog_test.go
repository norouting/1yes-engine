// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): каталог копии Overlay с объектами, которые правка добавила в состав.
package source_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1yes-pro/engine/internal/core/source"
)

// Справочник и общий модуль, которые правка добавила в Configuration.xml, – в каталоге и составе копии (состав исходного
// уже прочитан), новая экспортная процедура глобального модуля правки – в Global (неглобального – нет); у исходного и у
// копии без правок – нет; объекты исходного – на месте.
func TestExtOverlayCatalog(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "oc-repo", "oc00000001")
	conf := "<MetaDataObject><Configuration><ChildObjects>\n\t<CommonModule>Общий</CommonModule>\n" +
		"\t<CommonModule>Глоб</CommonModule>\n" +
		"\t<Catalog>Валюты</Catalog>\n"
	files := map[string]string{
		"_extensions_ordered.json": `[]`,
		"_catalog.json": `{"common": {"общий": "Общий", "глоб": "Глоб"}, "global": {"старая": "Глоб"}, ` +
			`"objects": {"Catalog.валюты": "Валюты"}}`,
		"files/src/cf/CommonModules/Глоб.xml":             "<CommonModule><Global>true</Global></CommonModule>",
		"files/src/cf/CommonModules/Глоб/Ext/Module.bsl":  "Процедура Старая() Экспорт\nКонецПроцедуры\n",
		"files/src/cf/CommonModules/Общий.xml":            "<CommonModule><Global>false</Global></CommonModule>",
		"files/src/cf/CommonModules/Общий/Ext/Module.bsl": "",
		"files/src/cf/Configuration.xml":                  conf + "</ChildObjects></Configuration></MetaDataObject>",
	}
	for rel, text := range files {
		p := filepath.Join(cache, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := source.Open("oc-repo", "oc00000001", "src/cf", cache)
	r.Absent = func(string) bool { return true }
	if in, err := r.InComposition("Catalogs/Новый.xml", ""); err != nil || in { // состав исходного – уже прочитан
		t.Fatalf("Новый в составе исходного: %v %v", in, err)
	}
	draft := conf + "\t<Catalog>Новый</Catalog>\n\t<CommonModule>НовыйМодуль</CommonModule>\n" +
		"\t<Role>НоваяРоль</Role>\n</ChildObjects></Configuration></MetaDataObject>"
	over := r.Overlay(func(rel, base string) ([]byte, bool, bool, error) {
		if base != "" && base != "src/cf" { // модули читаются с корнем выгрузки, как у flows.Overlay
			return nil, false, false, nil
		}
		switch {
		case rel == "Configuration.xml":
			return []byte(draft), true, true, nil
		case rel == "CommonModules/Глоб/Ext/Module.bsl":
			return []byte("Процедура Старая() Экспорт\nКонецПроцедуры\nПроцедура Новая() Экспорт\nКонецПроцедуры\n"), true,
				true, nil
		case rel == "CommonModules/Общий/Ext/Module.bsl":
			return []byte("Процедура НеГлобальная() Экспорт\nКонецПроцедуры\n"), true, true, nil
		}
		return nil, false, false, nil
	})
	same := r.Overlay(func(string, string) ([]byte, bool, bool, error) { return nil, false, false, nil })
	for _, x := range []*source.Repo{over, same} {
		if err := x.ExtOverlayCatalog(); err != nil {
			t.Fatal(err)
		}
	}
	c, err := over.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := c.Objects.Get("Catalog.новый"); v != "Новый" || !c.Objects.Has("Catalog.валюты") || c.Objects.Len() != 2 {
		t.Errorf("объекты копии: %v", c.Objects.Keys())
	}
	if v, _ := c.Common.Get("новыймодуль"); v != "НовыйМодуль" || !c.Common.Has("общий") {
		t.Errorf("общие модули копии: %v", c.Common.Keys())
	}
	if v, _ := c.Global.Get("новая"); v != "Глоб" || !c.Global.Has("старая") || c.Global.Has("неглобальная") {
		t.Errorf("глобальные процедуры копии: %v", c.Global.Keys())
	}
	if in, err := over.InComposition("Catalogs/Новый.xml", ""); err != nil || !in {
		t.Errorf("Новый не в составе копии: %v %v", in, err)
	}
	if in, err := same.InComposition("Catalogs/Новый.xml", ""); err != nil || in {
		t.Errorf("Новый в составе копии без правки состава: %v %v", in, err)
	}
	for _, x := range []*source.Repo{r, same} {
		c, err := x.Catalog()
		if err != nil {
			t.Fatal(err)
		}
		if c.Objects.Has("Catalog.новый") || c.Common.Has("новыймодуль") || c.Global.Has("новая") {
			t.Errorf("каталог без правки состава изменился: %v %v", c.Objects.Keys(), c.Common.Keys())
		}
	}
}
