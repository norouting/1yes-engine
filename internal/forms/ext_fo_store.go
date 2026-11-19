// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md)
package forms

import (
	"sync"

	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
)

var foStores sync.Map // rkey → *rt.FoStore

// foStoreOf – метаданные функциональных опций конфигурации для ПолучитьФункциональнуюОпцию(Имя, Параметры) прогона с
// данными базы (rt/ext_fo_params.go), один раз на коммит; не прочитались – nil (опция с параметрами неизвестна).
func foStoreOf(repo *source.Repo) *rt.FoStore {
	k := rkey(repo)
	if x, ok := foStores.Load(k); ok {
		return x.(*rt.FoStore)
	}
	locs, err := repo.FunctionalOptionLocations()
	if err != nil {
		return nil
	}
	params, err := repo.ExtFunctionalOptionParams()
	if err != nil {
		return nil
	}
	x, _ := foStores.LoadOrStore(k, &rt.FoStore{Locations: locs, Params: params})
	return x.(*rt.FoStore)
}
