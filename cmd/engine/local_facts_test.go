// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func localFactsFixture(t *testing.T, root string) (repo, head, module string) {
	t.Helper()
	if root != "" {
		root += "/"
	}
	module = root + "Catalogs/Товар/Ext/ObjectModule.bsl"
	repo, head = snapTestRepo(t, map[string]string{
		root + "Configuration.xml": `<MetaDataObject><Configuration><Properties><Name>Проба</Name></Properties>` +
			`<ChildObjects><Catalog>Товар</Catalog></ChildObjects></Configuration></MetaDataObject>`,
		root + "Catalogs/Товар.xml": `<MetaDataObject><Catalog><Properties><Name>Товар</Name></Properties>` +
			`<ChildObjects><Attribute><Properties><Name>Комментарий</Name></Properties></Attribute></ChildObjects>` +
			`</Catalog></MetaDataObject>`,
		module: "Процедура ПередЗаписью(Отказ)\n\tКомментарий = \"ПЕРВОЕ\";\nКонецПроцедуры\n",
	})
	return
}

func localFactsJSON(t *testing.T, result localFactsResult) string {
	t.Helper()
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestLocalObjectFactsWorktreeCache(t *testing.T) {
	const src = "выгрузка"
	repo, head, file := localFactsFixture(t, src)
	state := t.TempDir()
	read := func(object string, refresh bool) localFactsResult {
		t.Helper()
		result, err := localObjectFacts(t.Context(), state, repo, src, object, refresh, head[:12])
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	first := read("Справочник.Товар", false)
	if body := localFactsJSON(t, first); first.CacheHit || first.HeadSHA != head || first.Snapshot == "" ||
		!strings.Contains(body, "ПЕРВОЕ") || !strings.Contains(body, file) || strings.Contains(body, "src/cf/") {
		t.Fatalf("первая карточка: %s", body)
	}
	if again := read("Catalog.Товар", false); !again.CacheHit || again.Snapshot != first.Snapshot {
		t.Fatalf("повтор через локальный кеш: %+v", again)
	}
	if fresh := read("Catalog.Товар", true); fresh.CacheHit || fresh.Snapshot != first.Snapshot {
		t.Fatalf("обновление той же версии: %+v", fresh)
	}

	cfgWrite(t, repo, map[string]string{file: "Процедура ПередЗаписью(Отказ)\n\tКомментарий = \"В ИНДЕКСЕ\";\nКонецПроцедуры\n"})
	cfgGit(t, repo, "add", "--", file)
	index := cfgGit(t, repo, "ls-files", "--stage")
	cfgWrite(t, repo, map[string]string{file: "Процедура ПередЗаписью(Отказ)\n\tКомментарий = \"ВТОРОЕ\";\nКонецПроцедуры\n"})
	changed := read("Catalog.Товар", false)
	if body := localFactsJSON(t, changed); changed.CacheHit || changed.HeadSHA != head || changed.Snapshot == first.Snapshot ||
		!strings.Contains(body, "ВТОРОЕ") || strings.Contains(body, "В ИНДЕКСЕ") || strings.Contains(body, "ПЕРВОЕ") {
		t.Fatalf("карточка после сохранения без коммита: %s", body)
	}
	if after := cfgGit(t, repo, "ls-files", "--stage"); after != index {
		t.Fatalf("индекс изменился\nдо: %s\nпосле: %s", index, after)
	}
	if err := os.Remove(filepath.Join(repo, filepath.FromSlash(file))); err != nil {
		t.Fatal(err)
	}
	deleted := read("Catalog.Товар", false)
	if body := localFactsJSON(t, deleted); deleted.CacheHit || deleted.Snapshot == changed.Snapshot || strings.Contains(body, "ВТОРОЕ") {
		t.Fatalf("карточка после удаления файла без коммита: %s", body)
	}
	cfgGit(t, repo, "restore", "--source=HEAD", "--worktree", "--", file)
	if restored := read("Catalog.Товар", false); !restored.CacheHit || restored.Snapshot != first.Snapshot {
		t.Fatalf("возврат к сохранённой версии карточки: %+v", restored)
	}
	const createdModule = src + "/Catalogs/Новый/Ext/ObjectModule.bsl"
	metadata, err := os.ReadFile(filepath.Join(repo, src, "Catalogs", "Товар.xml"))
	if err != nil {
		t.Fatal(err)
	}
	cfgWrite(t, repo, map[string]string{
		src + "/Catalogs/Новый.xml": strings.ReplaceAll(string(metadata), "Товар", "Новый"),
		createdModule:               "Процедура ПередЗаписью(Отказ)\n\tКомментарий = \"ДОБАВЛЕНО\";\nКонецПроцедуры\n",
	})
	created := read("Catalog.Новый", false)
	if body := localFactsJSON(t, created); created.CacheHit || created.Snapshot == first.Snapshot || created.HeadSHA != head ||
		!strings.Contains(body, "ДОБАВЛЕНО") || !strings.Contains(body, createdModule) {
		t.Fatalf("карточка нового объекта без коммита: %s", body)
	}
	if after := cfgGit(t, repo, "ls-files", "--stage"); after != index {
		t.Fatalf("новый объект изменил Git-индекс\nдо: %s\nпосле: %s", index, after)
	}
	if _, err := localObjectFacts(t.Context(), state, repo, src, "Catalog.Товар", false, strings.Repeat("f", 40)); err == nil ||
		!strings.Contains(err.Error(), "коммит не совпадает") {
		t.Fatalf("проверка ожидаемого HEAD: %v", err)
	}
}

func TestLocalObjectFactsCacheInsideRepository(t *testing.T) {
	repo, head, _ := localFactsFixture(t, "")
	state := filepath.Join(repo, ".engine-test")
	first, err := localObjectFacts(t.Context(), state, repo, "", "Catalog.Товар", false, head)
	if err != nil {
		t.Fatal(err)
	}
	again, err := localObjectFacts(t.Context(), state, repo, "", "Catalog.Товар", false, head)
	if err != nil || !again.CacheHit || again.Snapshot != first.Snapshot {
		t.Fatalf("созданный кеш попал в снимок: %+v, %v", again, err)
	}
}

func TestLocalObjectFactsSeparateWorktrees(t *testing.T) {
	repo, head, _ := localFactsFixture(t, "src/cf")
	state := t.TempDir()
	clone := filepath.Join(t.TempDir(), "worktree")
	cfgGit(t, repo, "worktree", "add", "--detach", clone, head)
	read := func(work string) localFactsResult {
		t.Helper()
		result, err := localObjectFacts(t.Context(), state, work, "", "Catalog.Товар", false, "")
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	first, other := read(repo), read(clone)
	if first.CacheHit || other.CacheHit || first.Snapshot != other.Snapshot || !read(repo).CacheHit || !read(clone).CacheHit {
		t.Fatalf("кеши рабочих копий смешались: %+v, %+v", first, other)
	}
}
