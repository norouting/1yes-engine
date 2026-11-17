// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go) Скан параметров форм на клиенте, которых форма не объявила (formParamErrs), по корпусам.
package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
)

// TestExtFormParamScan – кеши корпусов ENGINE_FORM_PARAM_SCAN (ENGINE_HOME/src/<репо>/<коммит> через запятую; только на
// сервере): каждое обращение клиентской процедуры модуля формы к необъявленному параметру – «НАЙДЕНО путь:строка:
// ошибка». В типовых всё найденное – ложное срабатывание или ошибка поставщика.
func TestExtFormParamScan(t *testing.T) {
	roots := os.Getenv("ENGINE_FORM_PARAM_SCAN")
	if roots == "" {
		t.Skip("ENGINE_FORM_PARAM_SCAN не задан")
	}
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	for _, dir := range strings.Split(roots, ",") {
		r := source.Open("scan", filepath.Base(dir), "src/cf", dir)
		r.Absent = func(string) bool { return true }
		if _, err := r.Catalog(); err != nil {
			t.Fatal(err)
		}
		files := filepath.Join(dir, "files", "src")
		mods, found := 0, 0
		err := filepath.WalkDir(files, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, "/Ext/Form/Module.bsl") {
				return nil
			}
			rel, _ := filepath.Rel(files, p)
			m, ok := draftModuleOf(strings.TrimPrefix(filepath.ToSlash(rel), "cf/"))
			if !ok || m.kind != "form" {
				return nil
			}
			mods++
			ctx, _, _, err := m.compileIn(r, nil, nil)
			if err != nil || ctx == nil {
				return nil
			}
			errs, _ := m.formParamErrs(r, ctx)
			for _, e := range errs {
				found++
				fmt.Printf("НАЙДЕНО %s:%d: %s\n", rel, e.line, e.text)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("КОРПУС %s: модулей форм %d, найдено %d\n", filepath.Base(filepath.Dir(dir)), mods, found)
	}
}
