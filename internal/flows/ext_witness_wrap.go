// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Правка обернула операторы в «Если Условие Тогда ... КонецЕсли» без других веток или сняла такое «Если», оставив тело:
// «ПоказатьВопрос(...)» → «Если УжеЗаписано = Неопределено Тогда ПоказатьВопрос(...) КонецЕсли», «Если Результат =
// КодВозвратаДиалога.Да Тогда Заполнить() КонецЕсли» → «Заполнить()». Порт сравнивает оператор с «Если» целиком
// («иное»): значений, при которых решение изменилось бы, у него нет, допущений перебор не даёт, и прогон, где условие
// ложно, не строился – «без изменений» (бенч многострочных мутантов 09.11, набор 202: 000, 024, 049). Здесь тело такого
// «Если» сопоставлено с операторами другой стороны: они исполняются на обеих сторонах, кроме случая, когда условие ложно,
// – как операторы, убранные (обёрнутые) или добавленные (снятое условие) под условием «Условие = Ложь».

// extWrapped – участок op блоков a (до правки) и b (после) – одни и те же операторы, на одной стороне – в теле «Если» без
// других веток: изменения – операторы под ложным условием в out (путь path, ранние выходы xa, xb и pa, pb – как у
// wWalk); ложь – участок не такой.
func extWrapped(a, b bsl.Block, op py.Opcode, path []wCond, xa, xb [][]wCond, pa, pb [][]Gate, loops []wLoop,
	out *[]*wChange, gates []Gate) bool {
	sa, sb := a[op.I1:op.I2], b[op.J1:op.J2]
	if x, ok := extBareIf(sb); ok && len(sa) > 0 && wBK(x.Branches[0].Body) == wBK(sa) { // обёрнуты
		for i := op.I1; i < op.I2; i++ {
			wGuard(a[i], wAppendCond(extExitPath(path, xa, i), wCond{x.Branches[0].Cond, false, false}), loops, out,
				true, concatGates(gates, pa[i], pb[op.J1], []Gate{{0, x.Branches[0].At, false}}), false)
		}
		return true
	}
	if x, ok := extBareIf(sa); ok && len(sb) > 0 && wBK(x.Branches[0].Body) == wBK(sb) { // условие снято
		for j := op.J1; j < op.J2; j++ {
			wGuard(b[j], wAppendCond(extExitPath(path, xb, j), wCond{x.Branches[0].Cond, false, false}), loops, out,
				false, concatGates(gates, pa[op.I1], pb[j], []Gate{{x.Branches[0].At, 0, false}}), false)
		}
		return true
	}
	return false
}

// extBareIf – участок – один оператор «Если» с одной веткой без «Иначе».
func extBareIf(s []bsl.Stmt) (*bsl.If, bool) {
	if len(s) != 1 {
		return nil, false
	}
	x, ok := s[0].(*bsl.If)
	return x, ok && len(x.Branches) == 1 && !x.HasElse
}
