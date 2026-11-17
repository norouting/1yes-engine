// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): имена предопределённых элементов, и вложенных в группы.
package source_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/1yes-pro/engine/internal/core/source"
)

func TestExtPredefinedNames(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "pd-repo", "pd00000001")
	p := filepath.Join(cache, "files", "src", "cf", "Catalogs", "Виды", "Ext", "Predefined.xml")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	xml := `<PredefinedData><Item id="1"><Name>Группа</Name><IsFolder>true</IsFolder><ChildItems>` +
		`<Item id="2"><Name>Первый</Name><IsFolder>false</IsFolder></Item>` +
		`<Item id="3"><Name>Второй</Name><IsFolder>false</IsFolder></Item></ChildItems></Item>` +
		`<Item id="4"><Name>Отдельный</Name><IsFolder>false</IsFolder></Item></PredefinedData>`
	if err := os.WriteFile(p, []byte(xml), 0o644); err != nil {
		t.Fatal(err)
	}
	r := source.Open("pd-repo", "pd00000001", "src/cf", cache)
	r.Absent = func(string) bool { return true }
	got, err := r.ExtPredefinedNames("Catalog", "Виды")
	if want := []string{"Группа", "Первый", "Второй", "Отдельный"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("имена: %q (%v), ждали %q", got, err, want)
	}
	// у Predefined (порт Python) первый элемент группы теряется – Ext нужен ради него
	ps, _ := r.Predefined("Catalog", "Виды")
	for _, x := range ps {
		if x.Name == "Первый" {
			t.Errorf("Predefined нашёл первый элемент группы – запись PYBUGS устарела: %v", ps)
		}
	}
}
