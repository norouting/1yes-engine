// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

// (только Go, base.Ext; список – conform/EXT.md)
package flows

// extContextsMax – контекстов вне формы на отчёт. У порта предел – только на объект (impContexts): правка общего
// модуля, который зовут при записи почти любого объекта, давала 505 контекстов на 22 объекта и ещё 1264 их прогона на
// входах правки (переворотов – по входу на контекст, дошедший до правки) – отчёт 40–60 мин (слияние Клиент1 16836). На 25
// слияниях скана шума контекстов не больше 125. Сверх предела – как у порта, в «Не проверено» числом.
const extContextsMax = 200

// extContextsCut – контексты all (порядок impContextsOf) не больше extContextsMax: предел на объект снижается, пока
// сумма не влезет, – объекты поровну, порядок тот же.
func extContextsCut(all []*impCtx) []*impCtx {
	for q := impContexts; q > 0; q-- {
		per := map[impT]int{}
		var keep []*impCtx
		for _, c := range all {
			per[c.typ]++
			if per[c.typ] <= q {
				keep = append(keep, c)
			}
		}
		if len(keep) <= extContextsMax {
			return keep
		}
	}
	return nil
}
