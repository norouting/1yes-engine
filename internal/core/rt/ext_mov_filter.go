// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Отбор наборов «Движения» в режиме движений: Регистратор – ссылка проводимого документа, как ставит платформа (и как
// у наборов движений в режиме записей, records.go). У порта Отбор здесь – неизвестно: тип документа
// «ТипЗнч(Движения.РасчетыСКлиентами.Отбор.Регистратор.Значение)» в ВзаиморасчетыПроведение и модулях наборов
// взаиморасчётов (→ ОперативныеВзаиморасчетыСервер.НомерТипа → ПорядокОперации, ПорядокЗачетаПоДатеПлатежа) неизвестен,
// и порядок операции взаиморасчётов шёл допущением (замер регресса исполнителем 16.11: 232 поля записей ERP 2.6).

// extMovFilter – Отбор набора движений документа: элемент Регистратор = его ссылка; ссылка не заполнена (новый
// документ до записи) – неизвестно, как у порта.
func (e *Engine) extMovFilter(st *base.State) base.Value {
	ref, ok := mvVar(st.Obj, "ссылка", nil).(*base.Ref)
	if !base.Ext || !ok || ref.Kind != "filled" {
		return base.U
	}
	fixed := py.NewDict[string, base.NV]()
	fixed.Set("регистратор", base.NV{N: "Регистратор", V: ref})
	return e.RecfilterNew(fixed)
}
