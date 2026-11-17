// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go) Скан текстов запросов в коде корпусов: поля и таблицы, которых нет в метаданных (check_query_fields.go).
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
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtQueryScan – кеши корпусов ENGINE_QUERY_SCAN (ENGINE_HOME/src/<репо>/<коммит> через запятую; только на
// сервере): каждая ошибка запросов, литералов ПредопределенноеЗначение, обращений через менеджеры (refErrs) и полей
// основного реквизита формы объекта (fieldErrs) и функций общих модулей в схеме компоновки без разрешения (dcsErrs) –
// строка «НАЙДЕНО путь:строка: ошибка». В типовых всё найденное – ложное срабатывание или ошибка поставщика.
func TestExtQueryScan(t *testing.T) {
	roots := os.Getenv("ENGINE_QUERY_SCAN")
	if roots == "" {
		t.Skip("ENGINE_QUERY_SCAN не задан")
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
		c := queryConf(r)
		files := filepath.Join(dir, "files", "src")
		mods, found := 0, 0
		err := filepath.WalkDir(files, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".bsl") {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			text := strings.TrimPrefix(string(b), "\ufeff")
			mods++
			rel, _ := filepath.Rel(files, p)
			errs := moduleErrs(text, c)
			m, ok := draftModuleOf(strings.TrimPrefix(filepath.ToSlash(rel), "cf/"))
			s := qSelf{}
			if ok {
				s = m.self(r)
			}
			errs = append(errs, moduleSelfErrs(text, c, s)...)
			if ok {
				refs, err := m.refs(r, nil)
				if err != nil { // модуль не в UTF-8 – и компиляция его не прочтёт
					fmt.Printf("ОШИБКА %s: %v\n", rel, err)
				}
				errs = append(errs, refErrs(refs, c)...)
				low := py.Lower(text)
				dcs := strings.Contains(low, "инициализировать") || strings.Contains(low, "initialize")
				if m.kind == "form" || dcs { // поля основного реквизита формы объекта, процессор компоновки
					if ctx, _, _, err := m.compileIn(r, nil, nil); err == nil && ctx != nil {
						fe, _ := m.fieldErrs(r, ctx)
						errs = append(errs, fe...)
						if dcs {
							de, _ := dcsErrs(r, ctx)
							errs = append(errs, de...)
						}
					}
				}
			}
			for _, e := range errs {
				found++
				fmt.Printf("НАЙДЕНО %s:%d: %s\n", rel, e.line, e.text)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("КОРПУС %s: модулей %d, найдено %d\n", filepath.Base(filepath.Dir(dir)), mods, found)
	}
}
