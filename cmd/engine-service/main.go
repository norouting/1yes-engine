// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/__main__.py, engine/service/server.py (serve), engine/service/warm.py (main)
//
// engine-service [--host 127.0.0.1] [--port 8766] [--only flow|flow-run|flow-forms] [--root КАТАЛОГ] – сервис
// исполнителя (internal/service, README.md там же). --only flow – открытый экземпляр схем 1Yes.Flow для теста: только
// /health и GET /api/flow/* общих (типовых) конфигураций; flow-run – то же, и логика, лента реквизита и «что задать»
// считаются, краткий режим – только готовый ответ; flow-forms – и мастер форм для прототипа формы. --reload Python (перезапуск по правке engine/**/*.py) не перенесён: бинарник
// Go собирают заново.
//
// engine-service warm [--repo R ...] [--full R ...] [--peer КАТАЛОГ] [--budget С] [--threads N] – прогрев кеша
// исходников экземпляра ($ENGINE_HOME), как python -m engine.service.warm (internal/service/warm.go).
package main

import (
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/service"
)

func main() {
	if len(os.Args) >= 2 && os.Args[1] == "warm" {
		os.Exit(service.WarmMain(os.Args[2:], os.Stdout, os.Stderr))
	}
	fs := flag.NewFlagSet("engine-service", flag.ExitOnError)
	host := fs.String("host", "127.0.0.1", "адрес")
	port := fs.Int("port", 8766, "порт")
	only := fs.String("only", "", "открытый экземпляр: только схемы 1Yes.Flow типовых конфигураций (flow-run – и логика, лента; "+
		"flow-forms – и мастер форм для прототипа формы)")
	root := fs.String("root", ".", "рабочая копия: .engine-version или git – для /version")
	reload := fs.Bool("reload", false, "не перенесено: перезапуск по правке кода – у Python")
	_ = fs.Parse(os.Args[1:])
	if *only != "" && *only != "flow" && *only != "flow-run" && *only != "flow-forms" {
		fmt.Fprintf(os.Stderr, "engine-service: --only: допустимо flow, flow-run или flow-forms, получено %q\n", *only)
		os.Exit(2)
	}
	if *reload {
		fmt.Fprintln(os.Stderr, "engine-service: --reload не перенесено (отладочный экземпляр Python, bin/serve)")
		os.Exit(2)
	}
	base.Ext = true // продукт – с поведением сверх оракула (base/ext.go)
	s := service.New(*root)
	s.Only = *only
	v := s.Version()
	get := func(k string) any { x, _ := v.Get(k); return x }
	what := "холсты: не перенесены (engine/forms)"
	if *only != "" {
		what = "только схемы 1Yes.Flow (--only " + *only + ")"
	}
	commit, branch := canon.PyStr(get("commit")), canon.PyStr(get("branch"))
	if len(commit) > 12 {
		commit = commit[:12]
	}
	if commit == "" {
		commit = "?"
	}
	if branch == "" {
		branch = "?"
	}
	dirty := ""
	if d, _ := get("dirty").(bool); d {
		dirty = " + правки"
	}
	addr := net.JoinHostPort(*host, strconv.Itoa(*port))
	fmt.Fprintf(os.Stderr, "%s\nкод: %s %s%s (подпись %s)\nсервис: http://%s\n", what, branch, commit, dirty,
		canon.PyStr(get("code")), addr)
	if err := http.ListenAndServe(addr, s); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
