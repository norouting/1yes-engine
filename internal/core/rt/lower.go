// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/dcs.py, engine/core/dcsresult.py: типы нижних слоёв в сигнатурах rt
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/dcsresult"
)

// Типы dcs, dcsresult и деревьев запроса (base) в сигнатурах rt.
type (
	DcsSchema    = *dcs.Schema        // схема компоновки отчёта (dcs.Schema); nil – None
	DcsBatchStmt = *dcs.BatchStmt     // запрос пакета с колонками (QueryTypes.batch)
	DcsShape     = *dcs.Shape         // форма запроса (dcs.shape): источники, отборы, литералы, итоги
	QQuery       = *base.QQuery       // разбор запроса пакета (dcs.select)
	QPart        = *base.QPart        // часть объединения
	QSrc         = *base.QSrc         // источник части
	QOrder       = base.QOrder        // элемент УПОРЯДОЧИТЬ ПО
	Samples      = *dcsresult.Samples // примерные значения по типам
)

// MetaOf – meta_of (dcs.meta_reader): Of(вид, имя) – метаданные объекта конфигурации или nil; ConstantTypes –
// атрибут constant_types (nil – нет).
type MetaOf = dcs.MetaOf
