// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Табличная часть своего документа через соединение с шапкой.
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Ссылка справа во внутреннем соединении равна ссылке источника, отобранного ГДЕ по проводимому документу; или
// наоборот – табличная часть первая в ИЗ, а шапку, отобранную ГДЕ, присоединяют к ней внутренним соединением по
// ссылке (данные операций себестоимости и ТоварыКОформлениюДокументовИмпорта таможенной декларации ERP 2.6).
func extOwnInnerJoin(s QSrc, part QPart, ref *base.Ref, params *py.Dict[string, base.Value], st *base.State) bool {
	if s.Meta.Sub == "" || len(part.Where) == 0 {
		return false
	}
	if s.Join == "" { // первая в ИЗ
		return extOwnJoinedHead(s, part, ref, params, st)
	}
	if s.Join != "inner" {
		return false
	}
	for _, cond := range base.QConj(s.On) {
		if cond[0] != "cmp" || cond[1] != "=" {
			continue
		}
		for _, sides := range [][2]base.Value{{cond[2], cond[3]}, {cond[3], cond[2]}} {
			field, cast := base.QField(sides[0], s.Alias, false)
			if cast != nil || field != "ссылка" && field != "ref" {
				continue
			}
			for alias := range base.QPaths(sides[1]) {
				if alias == s.Alias {
					continue
				}
				field, cast := base.QField(sides[1], alias, false)
				if cast == nil && (field == "ссылка" || field == "ref") && mvByRef(part.Where, alias, ref, params, st) {
					return true
				}
			}
		}
	}
	return false
}

// extOwnJoinedHead – источник s (табличная часть, первая в ИЗ) соединён внутренним соединением с другим источником ПО s.Ссылка =
// Другой.Ссылка, и другой отобран ГДЕ по проводимому документу.
func extOwnJoinedHead(s QSrc, part QPart, ref *base.Ref, params *py.Dict[string, base.Value], st *base.State) bool {
	for _, x := range part.From {
		if x == nil || x.Join != "inner" || x.Alias == s.Alias {
			continue
		}
		for _, cond := range base.QConj(x.On) {
			if cond[0] != "cmp" || cond[1] != "=" {
				continue
			}
			for _, sides := range [][2]base.Value{{cond[2], cond[3]}, {cond[3], cond[2]}} {
				own, cast1 := base.QField(sides[0], s.Alias, false)
				head, cast2 := base.QField(sides[1], x.Alias, false)
				if cast1 == nil && cast2 == nil && (own == "ссылка" || own == "ref") && (head == "ссылка" || head == "ref") &&
					mvByRef(part.Where, py.Lower(x.Alias), ref, params, st) {
					return true
				}
			}
		}
	}
	return false
}
