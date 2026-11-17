// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/viz/cli.py
package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/viz"
)

const vizUsage = `engine viz – схемы 1Yes.Flow из командной строки (то же отдают ручки сервиса /api/flow/*):
  engine viz find   "<слова>"      --repo R              объекты для схемы
  engine viz object Документ.Имя   --repo R [--json F]   схема объекта: группы и сколько в них; --json – вся схема
                                                         в файл («-» – в stdout)
  engine viz expand Документ.Имя   --repo R --node <ключ группы: based_on | journals | reports> [--json -]
R – repository_id конфигурации в продукте (repo-config, контур TEST).`

// pad – f"{s:60}": строка, дополненная пробелами до n символов.
func pad(s string, n int) string {
	if l := py.Len(s); l < n {
		return s + strings.Repeat(" ", n-l)
	}
	return s
}

func vizFail(err error) int {
	fmt.Fprintln(os.Stderr, err)
	return 1
}

func vizMain(argv []string) int {
	var pos []string
	opt := map[string]string{}
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		if k, ok := strings.CutPrefix(a, "--"); ok && (k == "repo" || k == "json" || k == "node") {
			if k2, v, eq := strings.Cut(k, "="); eq {
				opt[k2] = v
				continue
			}
			if i+1 >= len(argv) {
				fmt.Fprintln(os.Stderr, vizUsage)
				return 2
			}
			opt[k] = argv[i+1]
			i++
			continue
		}
		pos = append(pos, a)
	}
	cmd := ""
	if len(pos) > 0 {
		cmd = pos[0]
	}
	if len(pos) != 2 || opt["repo"] == "" || (cmd != "find" && cmd != "object" && cmd != "expand") {
		fmt.Fprintln(os.Stderr, vizUsage)
		return 2
	}
	repo, err := viz.RepoOf(opt["repo"])
	if err != nil {
		return vizFail(err)
	}
	t0 := time.Now()
	took := func() string { return fmt.Sprintf("%.1f", time.Since(t0).Seconds()) }
	switch cmd {
	case "find":
		got, err := viz.Find(repo, pos[1], 20)
		if err != nil {
			return vizFail(err)
		}
		for _, x := range got {
			fmt.Println(pad(canon.PyStr(objGet(x, "ref")), 60) + " " + canon.PyStr(objGet(x, "title")))
		}
		return 0
	case "object":
		schema, err := viz.Build(repo, pos[1])
		if err != nil {
			return vizFail(err)
		}
		if j := opt["json"]; j != "" {
			text := viz.Dumps(schema)
			if j == "-" {
				fmt.Println(text)
			} else if err := os.WriteFile(j, []byte(text), 0o644); err != nil {
				return vizFail(err)
			}
		}
		if opt["json"] != "-" {
			fmt.Println(viz.Summary(schema))
			fmt.Printf("узлов %d, связей %d, %s с\n", len(objGet(schema, "nodes").([]any)),
				len(objGet(schema, "edges").([]any)), took())
		}
		return 0
	}
	schema, err := viz.Build(repo, pos[1])
	if err != nil {
		return vizFail(err)
	}
	node := opt["node"]
	if !strings.Contains(node, "#") {
		node = canon.PyStr(objGet(schema, "root")) + "#" + node
	}
	out, err := viz.Expand(repo, pos[1], node)
	if err != nil {
		return vizFail(err)
	}
	if opt["json"] != "" {
		fmt.Println(string(canon.PyDumpsIndent(out, 1)))
		return 0
	}
	for _, n := range objGet(out, "nodes").([]any) {
		fmt.Println("  " + pad(canon.PyStr(objGet(n, "id")), 60) + " " + canon.PyStr(objGet(n, "title")))
	}
	fmt.Println(canon.PyStr(objGet(out, "count")) + " – " + took() + " с")
	return 0
}

// objGet – d[k] словаря canon (нет ключа – nil).
func objGet(d any, k string) any {
	if o, ok := d.(canon.Obj); ok {
		for _, kv := range o {
			if kv.K == k {
				return kv.V
			}
		}
	}
	return nil
}
