// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

package main

import (
	"cmp"
	"fmt"
	"slices"
)

// Скрываем заменённые пути перед ограничением выдачи, в том числе если в новой версии совпадение исчезло.
func (st *slsStore) searchLayers(specs []string, query string) ([]slsHit, bool, error) {
	var hits []slsHit
	partial := false
	hidden := map[string]bool{}
	for layer := st; layer != nil; layer = layer.parent {
		if len(layer.ents) > 0 {
			ids, pats, err := layer.plan(specs, query)
			if err != nil {
				return nil, false, err
			}
			ids = slices.DeleteFunc(ids, func(id int32) bool { return hidden[layer.ents[id].path] })
			found, truncated, err := layer.scan(ids, pats)
			if err != nil {
				return nil, false, err
			}
			hits = append(hits, found...)
			partial = partial || truncated
		}
		if layer.parent != nil {
			for p := range layer.byPath {
				hidden[p] = true
			}
			for p := range layer.deleted {
				hidden[p] = true
			}
		}
	}
	slices.SortStableFunc(hits, func(a, b slsHit) int { return cmp.Compare(a.path, b.path) })
	return hits[:min(len(hits), cfgGrepCap)], partial || len(hits) > cfgGrepCap, nil
}

// snapCheckLayer – слой согласован с деревом своей версии: у полного (parent nil) в хранилище ровно файлы дерева,
// у дельты – все файлы, которые отличаются от родителя, а удалены ровно пути родителя, которых нет в дереве.
// Возвращает удалённые пути для поиска по слоям.
func snapCheckLayer(st *slsStore, tree, parent map[string]string, deleted []string) (map[string]bool, error) {
	bad := fmt.Errorf("слой не согласован с деревом версии")
	for p := range st.byPath {
		if _, ok := tree[p]; !ok {
			return nil, bad
		}
	}
	gone := map[string]bool{}
	if parent == nil {
		if len(st.byPath) != len(tree) || len(deleted) != 0 {
			return nil, bad
		}
		return gone, nil
	}
	for _, p := range deleted {
		if _, ok := tree[p]; ok {
			return nil, bad
		}
		if _, ok := parent[p]; !ok {
			return nil, bad
		}
		gone[p] = true
	}
	for p, e := range tree {
		if _, ok := st.byPath[p]; !ok && parent[p] != e {
			return nil, bad
		}
	}
	for p := range parent {
		if _, ok := tree[p]; !ok && !gone[p] {
			return nil, bad
		}
	}
	return gone, nil
}
