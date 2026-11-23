// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// engine – командная строка исполнителя: engine dump <слой> --root КАТАЛОГ --items ФАЙЛ – вывод Go на границе слоя,
// «вход<TAB>JSON» на строку (то же, что python -m conform_py у оракула); engine flows – как python -m engine.flows
// (flows.go); engine chat – чат об объекте (chat.go); engine viz – схемы 1Yes.Flow, как python -m engine.viz.cli
// (viz.go); engine forms – мастер форм, как python -m engine.forms.cli (forms.go); engine check – проверка правки для
// sdd-агента (check.go); engine local – то же по git-репо выгрузки на своей машине (local.go); engine sls – исполнитель в Serverless Containers (sls.go); engine repost – перепроведение
// документов базы (repost.go).
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) >= 2 && os.Args[1] == "flows" {
		os.Exit(flowsMain(os.Args[2:]))
	}
	if len(os.Args) >= 2 && os.Args[1] == "chat" {
		os.Exit(chatMain(os.Args[2:]))
	}
	if len(os.Args) >= 2 && os.Args[1] == "viz" {
		os.Exit(vizMain(os.Args[2:]))
	}
	if len(os.Args) >= 2 && os.Args[1] == "forms" {
		os.Exit(formsMain(os.Args[2:]))
	}
	if len(os.Args) >= 2 && os.Args[1] == "check" {
		os.Exit(checkMain(os.Args[2:]))
	}
	if len(os.Args) >= 2 && os.Args[1] == "sls" {
		os.Exit(slsMain(os.Args[2:]))
	}
	if len(os.Args) >= 2 && os.Args[1] == "snapshot" {
		os.Exit(snapshotMain(os.Args[2:]))
	}
	if len(os.Args) >= 2 && os.Args[1] == "local" {
		os.Exit(localMain(os.Args[2:]))
	}
	if len(os.Args) >= 2 && os.Args[1] == "mcp" {
		os.Exit(localMCPMain(os.Args[2:]))
	}
	if len(os.Args) >= 2 && os.Args[1] == "repost" {
		os.Exit(repostMain(os.Args[2:]))
	}
	if len(os.Args) < 3 || os.Args[1] != "dump" {
		fmt.Fprintln(os.Stderr, localUsage+"\n\n"+localMCPUsage+"\n\nengine version | engine license\n\nКоманды сервиса исполнителя "+
			"(нужны сервисы исходников конфигурации, см. README.md):\n"+flowsUsage+"\n"+chatUsage+"\n"+vizUsage+"\n"+formsUsage+"\n"+checkUsage+"\n"+repostUsage+"\n"+snapshotUsage)
		os.Exit(2)
	}
	os.Exit(dumpMain(os.Args[2], os.Args[3:]))
}
