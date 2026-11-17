// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
package base

import "github.com/1yes-pro/engine/internal/py"

// Словари таблиц – *py.Dict: порядок ключей, как у dict Python (обход таблицы доходит до результата).

func dictS(kv ...string) *py.Dict[string, string] {
	d := py.NewDict[string, string]()
	for i := 0; i+1 < len(kv); i += 2 {
		d.Set(kv[i], kv[i+1])
	}
	return d
}

func dictI(kv ...any) *py.Dict[string, int] {
	d := py.NewDict[string, int]()
	for i := 0; i+1 < len(kv); i += 2 {
		d.Set(kv[i].(string), kv[i+1].(int))
	}
	return d
}

func dictSet(kv ...any) *py.Dict[string, map[string]bool] {
	d := py.NewDict[string, map[string]bool]()
	for i := 0; i+1 < len(kv); i += 2 {
		d.Set(kv[i].(string), kv[i+1].(map[string]bool))
	}
	return d
}

func dictL(kv ...any) *py.Dict[string, []string] {
	d := py.NewDict[string, []string]()
	for i := 0; i+1 < len(kv); i += 2 {
		d.Set(kv[i].(string), kv[i+1].([]string))
	}
	return d
}

func dictL2(kv ...any) *py.Dict[string, [][2]string] {
	d := py.NewDict[string, [][2]string]()
	for i := 0; i+1 < len(kv); i += 2 {
		d.Set(kv[i].(string), kv[i+1].([][2]string))
	}
	return d
}

func dictD(kv ...any) *py.Dict[string, *py.Dict[string, string]] {
	d := py.NewDict[string, *py.Dict[string, string]]()
	for i := 0; i+1 < len(kv); i += 2 {
		d.Set(kv[i].(string), kv[i+1].(*py.Dict[string, string]))
	}
	return d
}

// Get – d.get(k, def) таблицы-словаря.
func Get[V any](d *py.Dict[string, V], k string, def V) V {
	if v, ok := d.Get(k); ok {
		return v
	}
	return def
}

// set – множество строк (set Python в коде порта).
func set(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}
