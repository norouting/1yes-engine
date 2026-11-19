// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Сборка слоя снимка конфигурации (только Go): POST /pack сервиса engine sls и engine snapshot pack. Слой – хранилище
// files.idx/files.dat/trigrams.idx (sls_store.go) с файлами слоя, полное дерево версии tree.json.gz (путь → запись,
// snapshot_tree.go) и manifest.json. Виды:
//
//	base    – архив всей выгрузки;
//	delta   – архив изменённых и добавленных файлов поверх цепочки layers, удалённые пути – .engine-deleted в корне
//	          архива (UTF-8, путь на строку); родитель – верхний слой цепочки;
//	compact – полная сборка верхней версии цепочки без архива (цепочка выросла).
//
// Файлы архива – по порядку путей git (байтовому), как их пишет engine snapshot diff: слой собирается потоком, без
// распаковки выгрузки ERP (~7 ГБ) на диск экземпляра. Версия слоя – хеш дерева (snapTreeID) родителя с изменениями;
// не совпала с заявленной – слой не публикуется (422).
package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/1yes-pro/engine/internal/canon"
)

const (
	snapDeletedName  = ".engine-deleted"
	snapManifestName = "manifest.json"
	snapTreeName     = "tree.json.gz"
	snapFormat       = 2
	snapMaxFile      = 2 << 30 // файл выгрузки больше – не конфигурация (.cf родителя у клиента – 1,5 ГБ)
	snapMaxArchive   = 5 << 30 // одиночный PUT S3 – до 5 ГБ
)

// snapLayerObjects – объекты слоя, без которых он не опубликован; manifest.json пишется последним.
var snapLayerObjects = []string{"files.idx", "files.dat", "trigrams.idx", snapTreeName, snapManifestName}

// snapManifest – manifest.json слоя: Version – хеш дерева версии, Parent – версия слоя ниже (у полного – ""),
// Deleted – удалённые относительно родителя пути, Source – коммит, из которого собрана версия (справочно).
type snapManifest struct {
	Format    int                   `json:"format"`
	Version   string                `json:"version"`
	Parent    string                `json:"parent"`
	Source    string                `json:"source,omitempty"`
	Files     int                   `json:"files"`
	Deleted   []string              `json:"deleted"`
	Artifacts map[string]snapObject `json:"artifacts"`
}

type snapPackResult struct {
	Manifest snapManifest
	Computed string // версия по дереву, когда она не совпала с заявленной
}

var errSnapVersion = errors.New("версия не совпала с деревом")

// snapPackLayer – слой mode в каталог out: archive – путь к архиву (base, delta), parent – верхний слой цепочки
// (delta, compact).
func snapPackLayer(mode, version, source, archive, format string, parent *snapshotView, out string,
	procs int) (snapPackResult, error) {
	var res snapPackResult
	switch {
	case len(version) != 40 || !isHex(version) || strings.ToLower(version) != version:
		return res, fmt.Errorf("version – хеш дерева, 40 знаков hex")
	case mode == "base" && (parent != nil || archive == ""),
		mode == "delta" && (parent == nil || archive == ""),
		mode == "compact" && (parent == nil || archive != ""):
		return res, fmt.Errorf("вид %q: base – архив без цепочки, delta – архив и цепочка, compact – цепочка", mode)
	case mode != "base" && mode != "delta" && mode != "compact":
		return res, fmt.Errorf("mode – base, delta или compact")
	}
	tree := map[string]string{}
	if mode == "delta" {
		tree = maps.Clone(parent.tree)
	}
	var deleted []string
	written := map[string]bool{}
	var next func() (string, []byte, bool, bool, error)
	if mode == "compact" {
		paths := slices.Sorted(maps.Keys(parent.tree))
		k := 0
		next = func() (string, []byte, bool, bool, error) {
			if k == len(paths) {
				return "", nil, false, false, nil
			}
			p := paths[k]
			k++
			b, ok, err := parent.store.file(p)
			if err == nil && !ok {
				err = fmt.Errorf("в цепочке нет файла %q", p)
			}
			if err != nil {
				return "", nil, false, false, err
			}
			mode, oid, _ := snapSplitEntry(parent.tree[p])
			if snapBlobID(b) != oid { // слои – не того содержимого, что их дерево
				return "", nil, false, false, fmt.Errorf("содержимое %q в цепочке не совпало с деревом", p)
			}
			written[p] = true
			return p, b, mode == snapModeLink, true, nil
		}
		tree = maps.Clone(parent.tree)
	} else {
		tr, done, err := snapOpenArchive(archive, format)
		if err != nil {
			return res, err
		}
		defer done()
		next = func() (string, []byte, bool, bool, error) {
			for {
				h, err := tr.Next()
				if err == io.EOF {
					return "", nil, false, false, nil
				}
				if err != nil {
					return "", nil, false, false, fmt.Errorf("архив: %w", err)
				}
				name := strings.TrimPrefix(h.Name, "./")
				switch h.Typeflag {
				case tar.TypeDir:
					continue
				case tar.TypeReg, tar.TypeSymlink:
				default:
					return "", nil, false, false, fmt.Errorf("в архиве не файл: %q", name)
				}
				if name == snapDeletedName && h.Typeflag == tar.TypeReg {
					if deleted != nil {
						return "", nil, false, false, fmt.Errorf("в архиве два %s", snapDeletedName)
					}
					b, err := io.ReadAll(io.LimitReader(tr, 256<<20))
					if err != nil {
						return "", nil, false, false, err
					}
					deleted = []string{}
					for line := range strings.SplitSeq(strings.TrimSuffix(string(b), "\n"), "\n") {
						if line != "" {
							deleted = append(deleted, line)
						}
					}
					continue
				}
				if !snapPathOK(name) {
					return "", nil, false, false, fmt.Errorf("недопустимый путь в архиве: %q", name)
				}
				var b []byte
				m := snapModeFile
				if h.Typeflag == tar.TypeSymlink {
					b, m = []byte(h.Linkname), snapModeLink
				} else {
					if h.Size > snapMaxFile {
						return "", nil, false, false, fmt.Errorf("файл %q больше 2 ГБ", name)
					}
					if b, err = io.ReadAll(io.LimitReader(tr, h.Size)); err != nil {
						return "", nil, false, false, err
					}
					if h.Mode&0o111 != 0 {
						m = snapModeExec
					}
				}
				tree[name] = snapEntry(m, snapBlobID(b))
				written[name] = true
				return name, b, m == snapModeLink, true, nil
			}
		}
	}
	if err := slsWriteStore(out, version, procs, next); err != nil {
		return res, err
	}
	switch {
	case mode != "delta" && len(deleted) > 0:
		return res, fmt.Errorf("%s – у полной сборки удалений нет", snapDeletedName)
	case mode == "delta":
		slices.Sort(deleted)
		for i, p := range deleted {
			if _, ok := parent.tree[p]; !ok || written[p] || i > 0 && deleted[i-1] == p {
				return res, fmt.Errorf("удалённый путь %q: нет в родителе, повторён или записан в архиве", p)
			}
			delete(tree, p)
		}
	}
	if deleted == nil {
		deleted = []string{}
	}
	got, err := snapTreeID(tree)
	if err != nil {
		return res, err
	}
	if got != version {
		res.Computed = got
		return res, fmt.Errorf("%w: заявлена %s, дерево родителя с архивом – %s", errSnapVersion, version, got)
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err := json.NewEncoder(zw).Encode(tree); err != nil {
		return res, err
	}
	if err := zw.Close(); err != nil {
		return res, err
	}
	if err := os.WriteFile(filepath.Join(out, snapTreeName), buf.Bytes(), 0o644); err != nil {
		return res, err
	}
	m := snapManifest{Format: snapFormat, Version: version, Source: source, Files: len(written), Deleted: deleted,
		Artifacts: map[string]snapObject{}}
	if mode == "delta" {
		m.Parent = parent.version
	}
	for _, name := range snapLayerObjects[:4] {
		obj, err := snapFileObject(filepath.Join(out, name))
		if err != nil {
			return res, err
		}
		m.Artifacts[name] = obj
	}
	b, err := json.MarshalIndent(m, "", " ")
	if err != nil {
		return res, err
	}
	res.Manifest = m
	return res, os.WriteFile(filepath.Join(out, snapManifestName), b, 0o644)
}

func snapFileObject(path string) (snapObject, error) {
	f, err := os.Open(path)
	if err != nil {
		return snapObject{}, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return snapObject{Size: n, SHA256: hex.EncodeToString(h.Sum(nil))}, err
}

// snapOpenArchive – tar архива: format – tar.zst, tar.gz, tar или "" (по первым байтам).
func snapOpenArchive(path, format string) (*tar.Reader, func(), error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	br := bufio.NewReaderSize(f, 1<<20)
	if format == "" {
		head, _ := br.Peek(4)
		switch {
		case bytes.Equal(head, []byte{0x28, 0xb5, 0x2f, 0xfd}):
			format = "tar.zst"
		case len(head) >= 2 && head[0] == 0x1f && head[1] == 0x8b:
			format = "tar.gz"
		default:
			format = "tar"
		}
	}
	switch format {
	case "tar":
		return tar.NewReader(br), func() { f.Close() }, nil
	case "tar.gz":
		zr, err := gzip.NewReader(br)
		if err != nil {
			f.Close()
			return nil, nil, err
		}
		return tar.NewReader(zr), func() { zr.Close(); f.Close() }, nil
	case "tar.zst":
		zr, err := zstd.NewReader(br, zstd.WithDecoderMaxMemory(1<<30))
		if err != nil {
			f.Close()
			return nil, nil, err
		}
		return tar.NewReader(zr), func() { zr.Close(); f.Close() }, nil
	}
	f.Close()
	return nil, nil, fmt.Errorf("format – tar.zst, tar.gz или tar")
}

// snapURLOK – подписанная ссылка вызывающего: https на хост из ENGINE_SNAPSHOT_URL_HOSTS (через запятую, по умолчанию
// storage.yandexcloud.net); http – только на 127.0.0.1 из того же списка (тесты). Иначе экземпляр с правами вызова
// ходил бы за чужими адресами.
func snapURLOK(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Host == "" {
		return false
	}
	hosts := strings.Split(envOr("ENGINE_SNAPSHOT_URL_HOSTS", "storage.yandexcloud.net"), ",")
	if !slices.Contains(hosts, u.Hostname()) {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "http" && u.Hostname() == "127.0.0.1"
}

// fetch – объект по подписанной ссылке в файл dst, не больше limit байт.
func (o *snapOrigin) fetch(raw, dst string, limit int64) (int64, error) {
	done := o.begin()
	defer done()
	var n int64
	err := snapRetry(func() (bool, error) {
		resp, err := o.client.Get(raw)
		if err != nil {
			return true, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return resp.StatusCode == 429 || resp.StatusCode >= 500, snapHTTPErr("GET", resp.StatusCode)
		}
		f, err := os.Create(dst)
		if err != nil {
			return false, err
		}
		n, err = io.Copy(f, io.LimitReader(resp.Body, limit+1))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil && n > limit {
			return false, fmt.Errorf("объект больше %d байт", limit)
		}
		return err != nil, err
	})
	o.whole.Add(n)
	return n, err
}

// put – файл по подписанной ссылке на запись, только если объекта ещё нет (If-None-Match: *): объекты слоя не
// меняются, а 412 – слой этой версии уже записан (повтор после потерянного ответа или та же версия от другой сборки –
// содержимое версии одно).
func (o *snapOrigin) put(raw, path string) error {
	return snapRetry(func() (bool, error) {
		f, err := os.Open(path)
		if err != nil {
			return false, err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return false, err
		}
		req, err := http.NewRequest(http.MethodPut, raw, f)
		if err != nil {
			return false, err
		}
		req.ContentLength = st.Size()
		req.Header.Set("If-None-Match", "*")
		resp, err := o.client.Do(req)
		if err != nil {
			return true, err
		}
		resp.Body.Close()
		if resp.StatusCode == http.StatusPreconditionFailed {
			return false, nil
		}
		if resp.StatusCode != 200 && resp.StatusCode != 201 && resp.StatusCode != 204 {
			return resp.StatusCode == 429 || resp.StatusCode >= 500, snapHTTPErr("PUT", resp.StatusCode)
		}
		return false, nil
	})
}

func snapHTTPErr(method string, code int) error {
	if code == 403 {
		return fmt.Errorf("хранилище: %s – HTTP 403 (подпись ссылки истекла или не та)", method)
	}
	return fmt.Errorf("хранилище: %s – HTTP %d", method, code)
}

// snapRetry – повтор с растущей паузой, пока f просит (again) и попыток меньше 4.
func snapRetry(f func() (again bool, err error)) error {
	for try := 0; ; try++ {
		again, err := f()
		if err == nil || !again || try == 3 {
			return err
		}
		time.Sleep(time.Duration(200<<try) * time.Millisecond)
	}
}

type snapPackRequest struct {
	Mode    string            `json:"mode"`
	ID      string            `json:"id"`
	Version string            `json:"version"`
	Commit  string            `json:"commit"`
	Format  string            `json:"format"`
	Source  *string           `json:"source"`
	Layers  []snapLayerDoc    `json:"layers"`
	Out     map[string]string `json:"out"`
}

// servePack – POST /pack: слой из архива или цепочки по подписанным ссылкам (вход – source и layers, выход – out).
func (a *snapshotAPI) servePack(w http.ResponseWriter, r *http.Request) {
	t0 := time.Now()
	var q snapPackRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&q); err != nil {
		http.Error(w, "тело – JSON /pack: "+err.Error(), 400)
		return
	}
	bad := func(msg string) { http.Error(w, msg, 400) }
	if !slsID(q.ID) {
		bad("id – строчные латиница, цифры и «-»")
		return
	}
	for _, name := range snapLayerObjects {
		if !snapURLOK(q.Out[name]) {
			bad("out." + name + " – подписанная ссылка на запись в хранилище")
			return
		}
	}
	if u := q.Out["deleted"]; u != "" && !snapURLOK(u) {
		bad("out.deleted – подписанная ссылка на запись в хранилище")
		return
	}
	source := ""
	if q.Source != nil {
		if source = *q.Source; !snapURLOK(source) {
			bad("source – подписанная ссылка на архив в хранилище")
			return
		}
	}
	if q.Commit != "" && (len(q.Commit) != 40 || !isHex(q.Commit)) {
		bad("commit – 40 знаков hex")
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.views) > 3 {
		a.clear()
	}
	var parent *snapshotView
	if len(q.Layers) > 0 {
		top, err := a.register(q.ID, q.Layers)
		if err != nil {
			bad(err.Error())
			return
		}
		if parent, err = a.load(top, map[snapshotRef]bool{}, false); err != nil {
			a.fail(w, q.ID, err)
			return
		}
	}
	dir, err := os.MkdirTemp(a.scratch, "pack-")
	if err != nil {
		a.fail(w, q.ID, err)
		return
	}
	defer os.RemoveAll(dir)
	archive := ""
	var got int64
	if source != "" {
		archive = filepath.Join(dir, "source")
		if got, err = a.origin.fetch(source, archive, snapMaxArchive); err != nil {
			a.fail(w, q.ID, fmt.Errorf("архив: %w", err))
			return
		}
	}
	downloaded := time.Now()
	out := filepath.Join(dir, "out")
	res, err := snapPackLayer(q.Mode, q.Version, q.Commit, archive, q.Format, parent, out, a.procs)
	if errors.Is(err, errSnapVersion) {
		checkReply(w, http.StatusUnprocessableEntity, canon.O("error", err.Error(), "version", q.Version,
			"computed", res.Computed))
		return
	}
	if err != nil {
		bad("слой не собран: " + err.Error())
		return
	}
	built := time.Now()
	written := []any{}
	if u := q.Out["deleted"]; u != "" && q.Mode == "delta" {
		p := filepath.Join(dir, "deleted")
		body := strings.Join(res.Manifest.Deleted, "\n")
		if body != "" {
			body += "\n"
		}
		if err = os.WriteFile(p, []byte(body), 0o644); err == nil {
			err = a.origin.put(u, p)
		}
		if err != nil {
			a.fail(w, q.ID, err)
			return
		}
		written = append(written, "deleted")
	}
	for _, name := range snapLayerObjects {
		if err := a.origin.put(q.Out[name], filepath.Join(out, name)); err != nil {
			a.fail(w, q.ID, fmt.Errorf("%s: %w", name, err))
			return
		}
		written = append(written, name)
	}
	log.Printf("pack %s %s %s: файлов %d, удалено %d, архив %d байт, %.1f с", q.ID, q.Mode, q.Version,
		res.Manifest.Files, len(res.Manifest.Deleted), got, time.Since(t0).Seconds())
	checkReply(w, 200, canon.O("objects", written, "version", q.Version, "files", res.Manifest.Files,
		"deleted", len(res.Manifest.Deleted), "archive_bytes", got, "download_sec", slsSec(downloaded.Sub(t0)),
		"build_sec", slsSec(built.Sub(downloaded)), "upload_sec", slsSec(time.Since(built))))
}

// fail – ошибка слоя или хранилища: 404 – слоя цепочки нет, иначе 502 с причиной (журнал облака читается не всегда).
func (a *snapshotAPI) fail(w http.ResponseWriter, id string, err error) {
	if errors.Is(err, errSnapshotNotFound) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	log.Printf("snapshot %s: %v", id, err)
	http.Error(w, "снимок: "+err.Error(), http.StatusBadGateway)
}
