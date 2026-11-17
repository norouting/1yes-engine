// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package base

import (
	"math/big"
	"strconv"
	"strings"
)

// Число(Строка): десятичная запись – число, как литерал BSL (с точкой – дробное, иначе целое). У Python строка в Число –
// неизвестно: текст переноса авансов ERP (ВзаиморасчетыПроведениеПоставщики.ОтразитьПереносРасчетовСПоставщиком:
// «Строка(Число(ПорядокОперацииВПределахДокумента)+1)») был неизвестен, с ним – весь пакет запросов проведения
// приобретения, и таблицы движений почти всех регистров не строились (замер регресса исполнителем 16.11). Запись
// не «[+-]цифры[.цифры]» (пустая, пробелы, запятая, экспонента, буквы – у платформы исключение или своё правило) –
// неизвестно.

// extNumberStr – Число(s); ok=false – неизвестно.
func extNumberStr(s string) (Value, bool) {
	body := strings.TrimLeft(s, "+-")
	if len(s)-len(body) > 1 || body == "" {
		return nil, false
	}
	whole, frac, dot := strings.Cut(body, ".")
	digits := func(x string) bool {
		for i := 0; i < len(x); i++ {
			if x[i] < '0' || x[i] > '9' {
				return false
			}
		}
		return x != ""
	}
	if !digits(whole) || dot && !digits(frac) {
		return nil, false
	}
	if dot {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, false
		}
		return f, true
	}
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		return v, true
	}
	b, ok := new(big.Int).SetString(strings.TrimPrefix(s, "+"), 10)
	if !ok {
		return nil, false
	}
	return b, true
}
