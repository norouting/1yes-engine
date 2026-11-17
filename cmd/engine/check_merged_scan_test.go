// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go) Скан влитых правок корпуса: разделы о модулях правки (check_merged.go) без прогонов.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/flows"
)

// TestExtMergedScan – ENGINE_MERGED_SCAN=<кеш корпуса ENGINE_HOME/src/<репо>/<коммит>> и
// ENGINE_MERGED_LIST=<строки JSON {"name", "before": {путь: текст}, "after": {путь: текст}, "base": {путь: текст}}>
// («base» – необязательно: файлы вне правки в версии её коммита, не черновик; только на сервере): у
// каждой правки – ошибки компиляции и запросов, новые против модулей до неё, строкой «НАЙДЕНО правка путь:строка ...».
// Метаданные – коммита кеша, не правки: найденное в старых правках сверять с историей.
func TestExtMergedScan(t *testing.T) {
	dir, list := os.Getenv("ENGINE_MERGED_SCAN"), os.Getenv("ENGINE_MERGED_LIST")
	if dir == "" || list == "" {
		t.Skip("ENGINE_MERGED_SCAN или ENGINE_MERGED_LIST не задан")
	}
	saved := base.Ext
	base.Ext = true
	defer func() { base.Ext = saved }()
	f, err := os.Open(list)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	repo := source.Open("scan", filepath.Base(dir), "src/cf", dir)
	repo.Absent = func(string) bool { return true }
	localSearch(repo, dir) // модули вне правки (draftOthers, draftCallers) – поиском по файлам кеша
	if _, err := repo.Catalog(); err != nil {
		t.Fatal(err)
	}
	side := func(fs, base map[string]*string) (*source.Repo, map[string]string) {
		over, texts := map[string][]byte{}, map[string]string{}
		for p, x := range base { // файлы вне правки в версии её коммита: не черновик
			if x != nil {
				over[p] = []byte(*x)
			}
		}
		for p, x := range fs {
			if x == nil {
				over[p] = nil
				continue
			}
			over[p] = []byte(*x)
			texts[p] = *x
		}
		return flows.Overlay(repo, over), texts
	}
	found, n := 0, 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<30)
	for sc.Scan() {
		var m struct {
			Name                string
			Before, After, Base map[string]*string
		}
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		n++
		before, _ := side(m.Before, m.Base)
		after, drafts := side(m.After, m.Base)
		compiled, err := draftCompile(before, after, drafts)
		if err != nil {
			fmt.Printf("ОШИБКА %s: %v\n", m.Name, err)
			continue
		}
		queries, err := draftQueries(before, after, drafts)
		if err != nil {
			fmt.Printf("ОШИБКА %s: %v\n", m.Name, err)
			continue
		}
		for _, x := range append(compiled, queries...) {
			found++
			fmt.Printf("НАЙДЕНО %s %s\n", m.Name, x)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	fmt.Printf("ПРАВОК %d, найдено %d\n", n, found)
}
