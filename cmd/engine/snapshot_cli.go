// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// engine snapshot (только Go) – сторона загрузчика снимков конфигурации: агент у разработчика, CI клиента или наш
// синхронизатор git. Считает версию (хеш дерева выгрузки) и собирает архив для POST /pack: при известном дереве
// родителя – только изменённые файлы и список удалённых, иначе всю выгрузку. Так в облако уходит только то, чего там
// нет, а версия сверяется сборщиком: от того, что лежит в облаке, результат не зависит.
//
// Выгрузка в снимке – как у /cfg/* и engine local: src/cf (основная) и src/cfe/<расширение>. Выгрузка в корне
// (Configuration.xml) или в каталоге --src кладётся в src/cf; остальные файлы репо в снимок не идут.
package main

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
)

const snapshotUsage = "engine snapshot diff <репо или каталог> --out АРХИВ [--rev REV | --worktree | --dir] [--src КАТАЛОГ] " +
	"[--parent tree.json.gz или ссылка] – версия и архив изменений для /pack (JSON в stdout)\n" +
	"engine snapshot version <репо или каталог> [--rev REV | --worktree | --dir] [--src КАТАЛОГ] – только версия\n" +
	"engine snapshot pack --root КАТАЛОГ --id ID --mode base|delta|compact --version V [--archive АРХИВ] " +
	"[--parent ВЕРСИЯ --parent-layout full|delta] [--commit SHA] – слой в КАТАЛОГ/<id>/<раскладка>/<версия>"

// snapFile – файл выгрузки: запись дерева и откуда взять содержимое (oid в git или путь на диске).
type snapFile struct {
	entry, oid, disk, repoPath string
}

func snapshotMain(argv []string) int {
	if len(argv) == 0 {
		return flowsFail(2, snapshotUsage)
	}
	fl := flag.NewFlagSet("engine snapshot "+argv[0], flag.ContinueOnError)
	out := fl.String("out", "", "")
	rev := fl.String("rev", "", "")
	worktree := fl.Bool("worktree", false, "")
	dir := fl.Bool("dir", false, "")
	src := fl.String("src", "", "")
	parent := fl.String("parent", "", "")
	root := fl.String("root", "", "")
	id := fl.String("id", "", "")
	mode := fl.String("mode", "", "")
	version := fl.String("version", "", "")
	archive := fl.String("archive", "", "")
	parentLayout := fl.String("parent-layout", "full", "")
	commit := fl.String("commit", "", "")
	cmd := argv[0]
	args := argv[1:]
	var pos []string
	for len(args) > 0 { // позиционные аргументы – где угодно среди флагов
		if err := fl.Parse(args); err != nil {
			return flowsFail(2, snapshotUsage)
		}
		if args = fl.Args(); len(args) > 0 {
			pos, args = append(pos, args[0]), args[1:]
		}
	}
	switch {
	case cmd == "pack" && len(pos) == 0:
		if err := snapshotPackLocal(*root, *id, *mode, *version, *commit, *archive, *parent, *parentLayout); err != nil {
			return flowsFail(1, err.Error())
		}
		return 0
	case (cmd == "diff" && *out != "" || cmd == "version") && len(pos) == 1:
		if *dir && (*rev != "" || *worktree) || *worktree && *rev != "" {
			return flowsFail(2, "--rev, --worktree и --dir – что-то одно")
		}
		files, commitSHA, read, err := snapCollect(pos[0], *rev, *worktree, *dir, *src)
		if err != nil {
			return flowsFail(1, err.Error())
		}
		tree := map[string]string{}
		for p, f := range files {
			tree[p] = f.entry
		}
		v, err := snapTreeID(tree)
		if err != nil {
			return flowsFail(1, err.Error())
		}
		if cmd == "version" {
			fmt.Println(v)
			return 0
		}
		res, err := snapWriteDiff(files, tree, v, *parent, *out, read)
		if err != nil {
			return flowsFail(1, err.Error())
		}
		res["commit"] = commitSHA
		b, _ := json.Marshal(res)
		fmt.Println(string(b))
		return 0
	}
	return flowsFail(2, snapshotUsage)
}

// snapCollect – файлы выгрузки и чтение их содержимого: из коммита rev (по умолчанию HEAD), из рабочего дерева git
// (worktree: с неотслеживаемыми, без игнорируемых – временным индексом, индекс пользователя не трогается) или из
// каталога без git (dir).
func snapCollect(path, rev string, worktree, dir bool, src string) (map[string]snapFile, string, func([]snapFile) (func() ([]byte, error), func() error, error), error) {
	all := map[string]snapFile{}
	commit := ""
	if dir {
		root, err := filepath.Abs(path)
		if err != nil {
			return nil, "", nil, err
		}
		err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if d.IsDir() {
				if d.Name() == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			var b []byte
			mode := snapModeFile
			switch {
			case info.Mode()&fs.ModeSymlink != 0:
				target, err := os.Readlink(p)
				if err != nil {
					return err
				}
				b, mode = []byte(filepath.ToSlash(target)), snapModeLink
			case info.Mode().IsRegular():
				if b, err = os.ReadFile(p); err != nil {
					return err
				}
				if info.Mode()&0o111 != 0 {
					mode = snapModeExec
				}
			default:
				return nil
			}
			all[rel] = snapFile{entry: snapEntry(mode, snapBlobID(b)), disk: p}
			return nil
		})
		if err != nil {
			return nil, "", nil, err
		}
	} else {
		git := func(env []string, args ...string) ([]byte, error) {
			c := exec.Command("git", append([]string{"-C", path}, args...)...)
			c.Env = append(os.Environ(), env...)
			var stderr strings.Builder
			c.Stderr = &stderr
			b, err := c.Output()
			if err != nil {
				return nil, fmt.Errorf("git %s: %v %s", args[0], err, strings.TrimSpace(stderr.String()))
			}
			return b, nil
		}
		treeish := rev
		if worktree {
			idx, err := git(nil, "rev-parse", "--path-format=absolute", "--git-path", "index")
			if err != nil {
				return nil, "", nil, err
			}
			tmp, err := os.CreateTemp("", "engine-snapshot-index-")
			if err != nil {
				return nil, "", nil, err
			}
			tmp.Close()
			defer os.Remove(tmp.Name())
			if b, err := os.ReadFile(strings.TrimSpace(string(idx))); err == nil {
				if err = os.WriteFile(tmp.Name(), b, 0o600); err != nil {
					return nil, "", nil, err
				}
			} else {
				os.Remove(tmp.Name()) // новый репо без индекса: git создаст
			}
			env := []string{"GIT_INDEX_FILE=" + tmp.Name()}
			if _, err := git(env, "add", "-A"); err != nil {
				return nil, "", nil, err
			}
			t, err := git(env, "write-tree")
			if err != nil {
				return nil, "", nil, err
			}
			treeish = strings.TrimSpace(string(t))
		} else {
			if treeish == "" {
				treeish = "HEAD"
			}
			c, err := git(nil, "rev-parse", "--verify", "--end-of-options", treeish+"^{commit}")
			if err != nil {
				return nil, "", nil, err
			}
			commit = strings.TrimSpace(string(c))
			treeish = commit
		}
		b, err := git(nil, "-c", "core.quotePath=false", "ls-tree", "-r", "-z", "--full-tree", treeish)
		if err != nil {
			return nil, "", nil, err
		}
		for _, rec := range strings.Split(strings.TrimSuffix(string(b), "\x00"), "\x00") {
			if rec == "" {
				continue
			}
			head, p, ok := strings.Cut(rec, "\t")
			f := strings.Fields(head)
			if !ok || len(f) != 3 {
				return nil, "", nil, fmt.Errorf("дерево git: %q", rec)
			}
			if f[1] != "blob" {
				continue // подмодули – не выгрузка
			}
			all[p] = snapFile{entry: snapEntry(f[0], f[2]), oid: f[2], repoPath: p}
		}
	}
	files, err := snapLayout(all, src)
	if err != nil {
		return nil, "", nil, err
	}
	read := func(list []snapFile) (func() ([]byte, error), func() error, error) {
		if dir {
			k := 0
			return func() ([]byte, error) {
				f := list[k]
				k++
				if strings.HasPrefix(f.entry, snapModeLink) { // содержимое ссылки – её цель, по ней не ходим
					t, err := os.Readlink(f.disk)
					return []byte(filepath.ToSlash(t)), err
				}
				return os.ReadFile(f.disk)
			}, func() error { return nil }, nil
		}
		oids := make([]string, len(list))
		for i, f := range list {
			oids[i] = f.oid
		}
		cat, err := slsCatFile(path, oids)
		if err != nil {
			return nil, nil, err
		}
		return cat.next, cat.close, nil
	}
	return files, commit, read, nil
}

// snapLayout – файлы выгрузки по путям снимка: src/cf и src/cfe как есть, выгрузка в корне или в src – в src/cf.
func snapLayout(all map[string]snapFile, src string) (map[string]snapFile, error) {
	src = strings.Trim(filepath.ToSlash(src), "/")
	files := map[string]snapFile{}
	switch {
	case src == "" && all["src/cf/Configuration.xml"].entry != "":
		for p, f := range all {
			if strings.HasPrefix(p, "src/cf/") || strings.HasPrefix(p, "src/cfe/") {
				files[p] = f
			}
		}
	case all[strings.TrimPrefix(src+"/Configuration.xml", "/")].entry != "":
		prefix := strings.TrimPrefix(src+"/", "/")
		for p, f := range all {
			if rest, ok := strings.CutPrefix(p, prefix); ok {
				files["src/cf/"+rest] = f
			}
		}
	default:
		return nil, fmt.Errorf("нет выгрузки конфигурации: ни src/cf/Configuration.xml, ни Configuration.xml в %q – "+
			"укажите --src", "/"+src)
	}
	for p := range files {
		if p == snapDeletedName || !snapPathOK(p) {
			return nil, fmt.Errorf("недопустимый путь %q", p)
		}
	}
	return files, nil
}

// snapWriteDiff – архив для /pack в out: файлы, которых нет в дереве родителя (или все без него), по порядку путей,
// удалённые – .engine-deleted первым.
func snapWriteDiff(files map[string]snapFile, tree map[string]string, version, parent, out string,
	read func([]snapFile) (func() ([]byte, error), func() error, error)) (map[string]any, error) {
	var prior map[string]string
	mode := "base"
	if parent != "" {
		var err error
		if prior, err = snapLoadTree(parent); err != nil {
			return nil, fmt.Errorf("дерево родителя: %w", err)
		}
		mode = "delta"
		pv, err := snapTreeID(prior)
		if err != nil {
			return nil, fmt.Errorf("дерево родителя: %w", err)
		}
		if pv == version {
			return map[string]any{"version": version, "mode": "none", "files": 0, "deleted": 0, "bytes": 0}, nil
		}
	}
	paths := []string{}
	for p, e := range tree {
		if prior == nil || prior[p] != e {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	deleted := []string{}
	for p := range prior {
		if _, ok := tree[p]; !ok {
			deleted = append(deleted, p)
		}
	}
	slices.Sort(deleted)
	list := make([]snapFile, len(paths))
	for i, p := range paths {
		list[i] = files[p]
	}
	next, done, err := read(list)
	if err != nil {
		return nil, err
	}
	f, err := os.Create(out)
	if err != nil {
		done()
		return nil, err
	}
	zw, err := zstd.NewWriter(f, zstd.WithEncoderLevel(zstd.SpeedBetterCompression))
	if err != nil {
		done()
		f.Close()
		return nil, err
	}
	bw := bufio.NewWriterSize(zw, 1<<20)
	tw := tar.NewWriter(bw)
	when := time.Unix(0, 0)
	write := func() error {
		if len(deleted) > 0 {
			body := []byte(strings.Join(deleted, "\n") + "\n")
			if err := tw.WriteHeader(&tar.Header{Name: snapDeletedName, Mode: 0o644, Size: int64(len(body)),
				ModTime: when, Typeflag: tar.TypeReg}); err != nil {
				return err
			}
			if _, err := tw.Write(body); err != nil {
				return err
			}
		}
		for i, p := range paths {
			b, err := next()
			if err != nil {
				return fmt.Errorf("%s: %w", p, err)
			}
			m, oid, _ := snapSplitEntry(list[i].entry)
			if snapBlobID(b) != oid {
				return fmt.Errorf("%s изменился во время сборки архива – повторите", p)
			}
			h := &tar.Header{Name: p, Mode: 0o644, Size: int64(len(b)), ModTime: when, Typeflag: tar.TypeReg}
			switch m {
			case snapModeExec:
				h.Mode = 0o755
			case snapModeLink:
				h.Typeflag, h.Linkname, h.Size = tar.TypeSymlink, string(b), 0
			}
			if err := tw.WriteHeader(h); err != nil {
				return err
			}
			if m != snapModeLink {
				if _, err := tw.Write(b); err != nil {
					return err
				}
			}
		}
		return nil
	}
	err = errors.Join(write(), done(), tw.Close())
	if err == nil {
		err = bw.Flush()
	}
	err = errors.Join(err, zw.Close(), f.Close())
	if err != nil {
		os.Remove(out)
		return nil, err
	}
	st, err := os.Stat(out)
	if err != nil {
		return nil, err
	}
	return map[string]any{"version": version, "mode": mode, "files": len(paths), "deleted": len(deleted),
		"bytes": st.Size()}, nil
}

// snapLoadTree – дерево версии из tree.json.gz: файл или ссылка (подписанная ссылка на объект слоя).
func snapLoadTree(src string) (map[string]string, error) {
	var in io.ReadCloser
	if strings.HasPrefix(src, "https://") || strings.HasPrefix(src, "http://") {
		resp, err := (&http.Client{Timeout: 5 * time.Minute}).Get(src)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != 200 {
			resp.Body.Close()
			return nil, snapHTTPErr("GET", resp.StatusCode)
		}
		in = resp.Body
	} else {
		f, err := os.Open(src)
		if err != nil {
			return nil, err
		}
		in = f
	}
	defer in.Close()
	gz, err := gzip.NewReader(in)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	var tree map[string]string
	if err := json.NewDecoder(io.LimitReader(gz, 512<<20)).Decode(&tree); err != nil {
		return nil, err
	}
	for p, e := range tree {
		if _, _, ok := snapSplitEntry(e); !ok || !snapPathOK(p) {
			return nil, fmt.Errorf("запись %q не из дерева снимка", p)
		}
	}
	return tree, nil
}

// snapshotPackLocal – слой в каталоге снимков root (раскладка как в бакете): родитель – слой оттуда же.
func snapshotPackLocal(root, id, mode, version, commit, archive, parent, parentLayout string) error {
	if root == "" || !slsID(id) {
		return fmt.Errorf("нужны --root и --id\n%s", snapshotUsage)
	}
	scratch, err := os.MkdirTemp("", "engine-snapshot-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	a := &snapshotAPI{origin: &snapOrigin{local: root}, scratch: scratch, procs: flowsProcs(),
		views: map[snapshotRef]*snapshotView{}}
	defer a.clear()
	var prior *snapshotView
	if parent != "" {
		if prior, err = a.load(snapshotRef{id, parent, parentLayout}, map[snapshotRef]bool{}, false); err != nil {
			return fmt.Errorf("родитель: %w", err)
		}
	}
	layout := "full"
	if mode == "delta" {
		layout = "delta"
	}
	dst := filepath.Join(root, snapshotRef{id, version, layout}.prefix())
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("слой %s уже есть", dst)
	}
	tmp := filepath.Join(scratch, "out")
	res, err := snapPackLayer(mode, version, commit, archive, "", prior, tmp, flowsProcs())
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := snapCopyDir(tmp, dst); err != nil {
		return err
	}
	fmt.Printf("%s %s: файлов %d, удалено %d\n", mode, version, res.Manifest.Files, len(res.Manifest.Deleted))
	return nil
}

// snapCopyDir – объекты слоя в каталог dst (через временный рядом: неполный слой не виден).
func snapCopyDir(src, dst string) error {
	tmp := dst + ".part"
	os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	for _, name := range snapLayerObjects {
		if err := slsCopy(filepath.Join(src, name), filepath.Join(tmp, name)); err != nil {
			return err
		}
	}
	return os.Rename(tmp, dst)
}
