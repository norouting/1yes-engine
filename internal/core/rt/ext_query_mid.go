// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/py"
)

// extQueryMid – под base.Ext ВыполнитьПакетСПромежуточнымиДанными исполняется по известным строкам, как
// ВыполнитьПакет: у порта такой пакет не исполнялся вовсе. ERP 2.6 (АвансовыйОтчет.СгенерироватьПервичныеДокументы
// при записи) загружает ПрочиеРасходы из его результата – табличная часть становилась неполной, и с ней неизвестны
// все движения авансового отчёта; ЗаявкаНаРасходованиеДенежныхСредств читает так реквизиты документов.
func extQueryMid(key string) bool {
	return base.Ext && qMidKey(key)
}

// extMidStmt – запрос пакета с промежуточными данными: результат ПОМЕСТИТЬ – содержимое временной таблицы
// (колонки и записи, как у запроса без ПОМЕСТИТЬ), а не одна запись «Количество», как у ВыполнитьПакет.
func extMidStmt(x *dcs.BatchStmt, mid bool) *dcs.BatchStmt {
	if !mid || x.Into == "" {
		return x
	}
	y := *x
	y.Into, y.Append = "", false
	return &y
}

func (e *Engine) qUnknownBatchResult(x *dcs.BatchStmt, mid bool) *base.Coll {
	result := e.qUnknownResult(extMidStmt(x, mid))
	if mid && x.Into != "" {
		result.B.P().Set(qTempResultProp, base.H(true))
	}
	return result
}

// extMidResult – результат ПОМЕСТИТЬ пакета с промежуточными данными: строки помещённой таблицы (с ДОБАВИТЬ – все
// её строки); их нет – неизвестно, сколько записей.
func (e *Engine) extMidResult(x *dcs.BatchStmt, params *py.Dict[string, base.Value], st *base.State) *base.Coll {
	got, _ := e.QRows.Get(py.Lower(x.Into))
	if got == nil {
		return e.qUnknownBatchResult(x, true)
	}
	result := e.QResult(extMidStmt(x, true), params, st, got, false)
	result.B.P().Set(qTempResultProp, base.H(true))
	return result
}
