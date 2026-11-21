// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext)
package forms

import (
	"sync"

	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

var regRecords sync.Map // rkey → *py.Dict[string, []string]

// regRecordsOf – регистры движений документов конфигурации (Метаданные.Документы и Движения любого документа в
// прогоне с данными базы: rt/ext_meta_coll.go), один раз на коммит; не прочитались – nil (как раньше: неизвестно).
func regRecordsOf(repo *source.Repo) *py.Dict[string, []string] {
	k := rkey(repo)
	if x, ok := regRecords.Load(k); ok {
		return x.(*py.Dict[string, []string])
	}
	recs, err := repo.ExtRegisterRecords()
	if err != nil {
		return nil
	}
	x, _ := regRecords.LoadOrStore(k, recs)
	return x.(*py.Dict[string, []string])
}
