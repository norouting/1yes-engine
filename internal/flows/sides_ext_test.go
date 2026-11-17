// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package flows

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// TestSidesNewExtension – своё (только Go): черновик с новым расширением src/cfe/<имя> – после правки расширение в
// списке и его состав читается из черновика; до правки и у исходного Repo – как было (кеш коммита, без сети).
func TestSidesNewExtension(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "_extensions_ordered.json"), []byte(`["Старое"]`), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := source.Open("test-repo", "abc", "src/cf", dir)
	files := py.NewDict[string, []byte]()
	files.Set("src/cfe/Новое/Configuration.xml", []byte("<ChildObjects><Document>Заказ</Document></ChildObjects>"))
	files.Set("src/cfe/Новое/Documents/Заказ/Ext/ObjectModule.bsl", []byte("&После(\"ПередЗаписью\")\nПроцедура П()\nКонецПроцедуры\n"))
	files.Set("src/cfe/Старое/Configuration.xml", []byte("<ChildObjects></ChildObjects>"))
	before, after, _, _, err := Sides(repo, "", files, "черновик")
	if err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]*source.Repo{"исходный": repo, "до": before} {
		if got, err := r.Extensions(); err != nil || !slices.Equal(got, []string{"Старое"}) {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	if got, err := after.Extensions(); err != nil || !slices.Equal(got, []string{"Старое", "Новое"}) {
		t.Errorf("после: %v %v", got, err)
	}
	if ok, err := after.InComposition("Documents/Заказ/Ext/ObjectModule.bsl", "Новое"); err != nil || !ok {
		t.Errorf("состав нового расширения: %v %v", ok, err)
	}
}
