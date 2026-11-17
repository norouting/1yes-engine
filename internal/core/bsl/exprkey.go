// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/bsl.py: expr_key.
package bsl

import (
	"math/big"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
)

// ExprKey – expr_key: выражение → текст без регистра и номеров строк: одно выражение в разных местах кода и в разных
// вариантах модуля (до и после правки) – один ключ. nil – "".
func ExprKey(e Expr) string {
	var b strings.Builder
	exprKey(&b, e)
	return b.String()
}

func exprKey(b *strings.Builder, e Expr) {
	args := func(xs []Expr) {
		b.WriteByte('(')
		for i, a := range xs {
			if i > 0 {
				b.WriteByte(',')
			}
			exprKey(b, a)
		}
		b.WriteByte(')')
	}
	switch x := e.(type) {
	case nil:
	case *C:
		b.WriteString(constRepr(x.V))
	case *D:
		b.WriteString("'" + x.Digits + "'")
	case *Null:
		b.WriteString("null")
	case *N:
		b.WriteString(x.Key)
	case *M:
		exprKey(b, x.X)
		b.WriteString("." + x.Key)
	case *I:
		exprKey(b, x.X)
		b.WriteByte('[')
		exprKey(b, x.Index)
		b.WriteByte(']')
	case *F:
		exprKey(b, x.Fn)
		args(x.Args)
	case *New:
		b.WriteString("новый " + x.Type)
		args(x.Args)
	case *NewD:
		b.WriteString("новый")
		args(x.Args)
	case *Cond:
		b.WriteString("?(")
		exprKey(b, x.If)
		b.WriteByte(',')
		exprKey(b, x.Then)
		b.WriteByte(',')
		exprKey(b, x.Else)
		b.WriteByte(')')
	case *And:
		b.WriteByte('(')
		exprKey(b, x.A)
		b.WriteString(" and ")
		exprKey(b, x.B)
		b.WriteByte(')')
	case *Or:
		b.WriteByte('(')
		exprKey(b, x.A)
		b.WriteString(" or ")
		exprKey(b, x.B)
		b.WriteByte(')')
	case *Not:
		b.WriteString("не ")
		exprKey(b, x.X)
	case *Neg:
		b.WriteByte('-')
		exprKey(b, x.X)
	case *Op:
		b.WriteByte('(')
		exprKey(b, x.A)
		b.WriteString(x.Sign)
		exprKey(b, x.B)
		b.WriteByte(')')
	default:
		panic("bsl.ExprKey: узел без ключа")
	}
}

// constRepr – repr() значения константы.
func constRepr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case string:
		return py.ReprStr(x)
	case bool, int64, *big.Int, float64:
		return py.Str(x)
	}
	panic("bsl.ExprKey: константа неизвестного вида")
}
