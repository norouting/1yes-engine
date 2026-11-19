// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// extStarCols – под base.Ext колонки «ВЫБРАТЬ *» у таблицы объекта (или его табличной части), записи которой не
// читались: соединение с пустой стороной или ГДЕ без полей источников ложно – строк в результате нет, колонки – по
// метаданным, как у прочитанной (q_obj_rows, q_obj_ts). У порта такой запрос был неизвестен целиком: ERP 2.6
// (АвансовыйОтчет.СгенерироватьПервичныеДокументы) выбирает «*» из пустых прочих расходов с соединением с первичными
// документами и загружает результат в табличную часть. nil – колонки неизвестны.
func (e *Engine) extStarCols(s *base.QSrc) [][2]string {
	if !base.Ext || s.Kind != "meta" || s.Meta.Args || !base.ObjKinds[s.Meta.Kind] {
		return nil
	}
	mo := e.MetaOf
	if mo == nil {
		mo = e.MovMetaOf // режим движений – метаданные из movements (как q_enum_rows)
	}
	if mo == nil {
		return nil
	}
	m := mo.Of(s.Meta.Kind, s.Meta.Name)
	if m == nil {
		return nil
	}
	if s.Meta.Sub == "" {
		return qObjCols(m)
	}
	for n, tm := range m.TS.All() {
		if py.Lower(n) == py.Lower(s.Meta.Sub) {
			return qTsCols(recCols(tm))
		}
	}
	return nil
}
