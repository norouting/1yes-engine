// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Десятичные суммы при проведении на данных 1С.
package rt

import (
	"math"
	"math/big"
	"strconv"

	"github.com/1yes-pro/engine/internal/core/base"
)

// extMovementDecimal – +, − и * над десятичными представлениями операндов. В прогонах на записях 1С
// двоичная погрешность сложения и вычитания превращает полностью распределённую сумму в ненулевой остаток.
// Промежуточное вычисление точное, наружу отдаём обычное число ядра.
func (e *Engine) extMovementDecimal(op string, a, b base.Value) (base.Value, bool) {
	if !base.Ext || !e.Movements || e.extRows == nil || op != "+" && op != "-" && op != "*" ||
		!base.IsFloatV(a) && !base.IsFloatV(b) {
		return nil, false
	}
	x, y := movementDecimalRat(a), movementDecimalRat(b)
	if x == nil || y == nil {
		return nil, false
	}
	switch op {
	case "+":
		x.Add(x, y)
	case "-":
		x.Sub(x, y)
	case "*":
		x.Mul(x, y)
	}
	result, _ := x.Float64()
	if math.IsInf(result, 0) {
		return nil, false
	}
	return base.Norm(base.Traced(result, base.SrcOf(a).Union(base.SrcOf(b)))), true
}

// extDecAdd – a + b в суммах: СУММА и СРЕДНЕЕ запроса, остатки и обороты регистра, Итог и Свернуть таблицы значений.
// В прогоне движений на данных базы – десятично, как «+» выражения (extMovementDecimal), иначе – как у порта. ERP 2.6,
// начисление резервов по сомнительным долгам: остаток регистра из трёх записей – 69099.93000000001, условие «резерв не
// изменился» ложно, и 33 записи резервов лишние (у 1С ни одной; замер регресса исполнителем 20.11).
func (e *Engine) extDecAdd(a, b base.Value) base.Value {
	if r, ok := e.extMovementDecimal("+", a, b); ok {
		return r
	}
	return base.Add(a, b)
}

func movementDecimalRat(v base.Value) *big.Rat {
	switch n := base.Plain(v).(type) {
	case float64:
		r, _ := new(big.Rat).SetString(strconv.FormatFloat(n, 'g', -1, 64))
		return r
	case int64:
		return new(big.Rat).SetInt64(n)
	case *big.Int:
		return new(big.Rat).SetInt(n)
	}
	return nil
}
