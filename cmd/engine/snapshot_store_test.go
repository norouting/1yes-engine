// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

func TestSnapshotSearchShadowsReplacedAndDeletedFiles(t *testing.T) {
	const (
		removed  = "src/cf/Documents/Проба.xml"
		replaced = "src/cfe/Расширение/Configuration.xml"
		kept     = "src/cf/CommonModules/Проверка/Ext/Module.bsl"
		added    = "src/cfe/Расширение/CommonModules/Новое/Ext/Module.bsl"
	)
	newStore := func(files map[string]string) *slsStore {
		t.Helper()
		repo, pack := t.TempDir(), t.TempDir()
		cfgGit(t, repo, "init", "-q", "-b", "main")
		cfgWrite(t, repo, files)
		cfgGit(t, repo, "add", "-A")
		cfgGit(t, repo, "commit", "-q", "-m", "fixture")
		if err := slsBuildStore(repo, pack, 1); err != nil {
			t.Fatal(err)
		}
		store, err := slsOpenStore(pack)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			store.dat.(*os.File).Close()
			if f, ok := store.tri.(io.Closer); ok {
				f.Close()
			}
		})
		return store
	}
	before := newStore(map[string]string{
		removed:  "<Value>Метка</Value>\n",
		replaced: "<Value>Метка</Value>\n",
		kept:     "Метка();\n",
	})
	changes := newStore(map[string]string{
		replaced: "<Value>Другой текст</Value>\n",
		added:    "Метка();\n",
	})
	changes.parent, changes.deleted = before, map[string]bool{removed: true}
	full := newStore(map[string]string{
		replaced: "<Value>Другой текст</Value>\n",
		kept:     "Метка();\n",
		added:    "Метка();\n",
	})
	for _, query := range []string{"Метка", "Другой текст", "Метка\nДругой текст"} {
		got, partial, err := changes.search(nil, query)
		want, wantPartial, wantErr := full.search(nil, query)
		if err != nil || wantErr != nil || partial != wantPartial || !reflect.DeepEqual(got, want) {
			t.Fatalf("поиск %q по слоям отличается от полного пакета: %v, %v, %v", query, got, err, wantErr)
		}
	}
	for _, file := range []string{removed, replaced, kept, added} {
		got, present, err := changes.file(file)
		want, wantPresent, wantErr := full.file(file)
		if err != nil || wantErr != nil || present != wantPresent || string(got) != string(want) {
			t.Fatalf("%s: слои отличаются от полного пакета", filepath.Base(file))
		}
	}
	if _, present, err := before.file(removed); !present || err != nil {
		t.Fatalf("дельта изменила родителя: %v", err)
	}
}

type countingReaderAt struct {
	r     io.ReaderAt
	mu    sync.Mutex
	calls int
}

func (c *countingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
	return c.r.ReadAt(p, off)
}

// Индекс триграмм снимка в S3 читается кусками (triSrc): поиск тот же, что по файлу, заголовок – за два обращения.
func TestSnapshotTrigramIndexFromReaderAt(t *testing.T) {
	repo, pack := t.TempDir(), t.TempDir()
	cfgGit(t, repo, "init", "-q", "-b", "main")
	files := map[string]string{}
	for i := range 300 {
		files[filepath.Join("src/cf/CommonModules", "М"+string(rune('А'+i%32))+string(rune('0'+i/32)), "Ext/Module.bsl")] = "Процедура Метка" + string(rune('А'+i%32)) + "()\nКонецПроцедуры\n"
	}
	cfgWrite(t, repo, files)
	cfgGit(t, repo, "add", "-A")
	cfgGit(t, repo, "commit", "-q", "-m", "fixture")
	if err := slsBuildStore(repo, pack, 1); err != nil {
		t.Fatal(err)
	}
	local, err := slsOpenStore(pack)
	if err != nil {
		t.Fatal(err)
	}
	remote, err := slsOpenStore(pack)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(pack, "trigrams.idx"))
	if err != nil {
		t.Fatal(err)
	}
	src := &countingReaderAt{r: f}
	remote.triSrc = src
	t.Cleanup(func() {
		f.Close()
		for _, st := range []*slsStore{local, remote} {
			st.dat.(*os.File).Close()
			if c, ok := st.tri.(io.Closer); ok {
				c.Close()
			}
		}
	})
	if err = remote.loadTri(); err != nil {
		t.Fatal(err)
	}
	if src.calls > 2 {
		t.Fatalf("заголовок индекса – %d обращений к источнику, ждали не больше двух", src.calls)
	}
	header := src.calls
	for _, query := range []string{"МеткаБ", "Процедура", "КонецПроцедуры\n", "нет такого"} {
		got, partial, err := remote.search(nil, query)
		want, wantPartial, wantErr := local.search(nil, query)
		if err != nil || wantErr != nil || partial != wantPartial || !reflect.DeepEqual(got, want) {
			t.Fatalf("поиск %q через ReaderAt отличается от файла: %v, %v, %v", query, got, err, wantErr)
		}
	}
	if src.calls == header {
		t.Fatal("поиск не читал списки кусков из источника")
	}
}

// Кеш кусков отдаёт те же байты, что источник, на любых границах, и не запрашивает кусок дважды.
func TestSnapshotCachedChunks(t *testing.T) {
	data := make([]byte, 10_000)
	for i := range data {
		data[i] = byte(i * 7)
	}
	src := &countingReaderAt{r: bytes.NewReader(data)}
	c, err := newSnapCached(src, int64(len(data)), 1000, filepath.Join(t.TempDir(), "part"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, span := range [][2]int{{0, 10}, {995, 1010}, {2500, 6100}, {9990, 10_010}, {0, 10_000}} {
		p := make([]byte, span[1]-span[0])
		n, err := c.ReadAt(p, int64(span[0]))
		want := min(span[1], len(data)) - span[0]
		if n != want || !bytes.Equal(p[:n], data[span[0]:span[0]+want]) || (want < len(p)) != (err == io.EOF) {
			t.Fatalf("кусок %v: %d байт, %v", span, n, err)
		}
	}
	if src.calls != 10 {
		t.Fatalf("запросов к источнику %d, ждали 10 (по одному на кусок)", src.calls)
	}
}
