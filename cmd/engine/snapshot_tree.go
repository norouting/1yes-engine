// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Версия снимка конфигурации (только Go) – хеш дерева выгрузки по правилам git (git write-tree): одно и то же
// содержимое даёт одну версию, откуда бы оно ни пришло – из коммита, рабочего дерева или каталога без git. Сборщик
// снимка (/pack) пересчитывает версию по родителю и присланным файлам и не публикует слой, если она не совпала с
// заявленной: отчёт «до/после» не может тихо посчитаться на смеси двух версий.
//
// Дерево снимка – путь → запись: "<oid>" – обычный файл (100644), "<режим> <oid>" – исполняемый (100755) или ссылка
// (120000); oid – git-хеш содержимого (sha1 «blob <размер>\0…»).
package main

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	snapModeFile = "100644"
	snapModeExec = "100755"
	snapModeLink = "120000"
)

// snapBlobID – git-хеш содержимого файла.
func snapBlobID(b []byte) string {
	h := sha1.New()
	h.Write([]byte("blob " + strconv.Itoa(len(b)) + "\x00"))
	h.Write(b)
	return hex.EncodeToString(h.Sum(nil))
}

// snapEntry – запись дерева снимка по режиму и хешу.
func snapEntry(mode, oid string) string {
	if mode == snapModeFile {
		return oid
	}
	return mode + " " + oid
}

// snapSplitEntry – режим и хеш записи дерева; ok false – запись не из снимка.
func snapSplitEntry(e string) (mode, oid string, ok bool) {
	mode, oid = snapModeFile, e
	if m, o, cut := strings.Cut(e, " "); cut {
		mode, oid = m, o
	}
	return mode, oid, (mode == snapModeFile || mode == snapModeExec || mode == snapModeLink) &&
		len(oid) == 40 && isHex(oid) && strings.ToLower(oid) == oid
}

// snapPathOK – путь файла снимка: от корня, через «/», без пустых, «.» и «..», без каталога .git, UTF-8.
func snapPathOK(p string) bool {
	if p == "" || len(p) > 4096 || !utf8.ValidString(p) || strings.ContainsRune(p, 0) {
		return false
	}
	for _, part := range strings.Split(p, "/") {
		if part == "" || part == "." || part == ".." || strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

// snapTreeID – хеш дерева снимка, как git write-tree по тем же файлам.
func snapTreeID(tree map[string]string) (string, error) {
	paths := make([]string, 0, len(tree))
	for p := range tree {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	for _, p := range paths {
		if !snapPathOK(p) {
			return "", fmt.Errorf("недопустимый путь %q", p)
		}
		// файл и каталог с одним именем в git невозможны; соседство в сортировке не годится: «a», «a-b», «a/c»
		for i := range len(p) {
			if p[i] != '/' {
				continue
			}
			if _, ok := tree[p[:i]]; ok {
				return "", fmt.Errorf("путь %q – и файл, и каталог", p[:i])
			}
		}
	}
	id, _, err := snapTreeHash(tree, paths, "")
	return hex.EncodeToString(id), err
}

// snapTreeHash – хеш каталога prefix по отсортированным путям под ним; rest – пути после каталога.
func snapTreeHash(tree map[string]string, paths []string, prefix string) ([]byte, []string, error) {
	type item struct {
		name, key, mode string
		oid             []byte
	}
	var items []item
	for len(paths) > 0 && strings.HasPrefix(paths[0], prefix) {
		rest := paths[0][len(prefix):]
		if name, _, dir := strings.Cut(rest, "/"); dir {
			sub, after, err := snapTreeHash(tree, paths, prefix+name+"/")
			if err != nil {
				return nil, nil, err
			}
			items = append(items, item{name, name + "/", "40000", sub})
			paths = after
			continue
		}
		mode, oid, ok := snapSplitEntry(tree[paths[0]])
		if !ok {
			return nil, nil, fmt.Errorf("недопустимая запись дерева у %q", paths[0])
		}
		raw, _ := hex.DecodeString(oid)
		items = append(items, item{rest, rest, mode, raw})
		paths = paths[1:]
	}
	// порядок git: каталог сравнивается с «/» на конце
	slices.SortFunc(items, func(a, b item) int { return strings.Compare(a.key, b.key) })
	var body []byte
	for _, it := range items {
		body = append(body, it.mode...)
		body = append(body, ' ')
		body = append(body, it.name...)
		body = append(body, 0)
		body = append(body, it.oid...)
	}
	h := sha1.New()
	h.Write([]byte("tree " + strconv.Itoa(len(body)) + "\x00"))
	h.Write(body)
	return h.Sum(nil), paths, nil
}
