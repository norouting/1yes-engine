// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/canvas.py (_ref_variants, _variants – варианты значения-ссылки для ленты реквизита
// service/flow_attr.py)
package forms

import (
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/source"
)

// RefChoices – _ref_variants(t, meta_reader(repo), _variants(repo, [t]))["values"]: варианты значения-ссылки в
// мастере – [(значение, как показать)]: пусто, предопределённые элементы, примеры №1–3.
func RefChoices(repo *source.Repo, t D) [][2]string {
	var out [][2]string
	for _, v := range items(get(refVariants(t, dcs.MetaReader(repo), variants(repo, []any{t})), "values")) {
		out = append(out, [2]string{pyStr(pyIndex(v, 0)), pyStr(pyIndex(v, 1))})
	}
	return out
}
