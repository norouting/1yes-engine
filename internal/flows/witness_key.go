// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/bsl.py (expr_key – вклад ветки fast-impact в ядро; когда C1 перенесёт его в internal/core/bsl,
// звать оттуда).
package flows

import (
	"math/big"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// exprKey – bsl.expr_key: выражение → текст без регистра и номеров строк (одно выражение в разных местах кода и в
// разных вариантах модуля – один ключ); nil – "".
func exprKey(e bsl.Expr) string {
	var b strings.Builder
	writeKey(&b, e)
	return b.String()
}

func writeKey(b *strings.Builder, e bsl.Expr) {
	switch x := e.(type) {
	case nil:
	case *bsl.C:
		b.WriteString(pyRepr(x.V))
	case *bsl.D:
		b.WriteByte('\'')
		b.WriteString(x.Digits)
		b.WriteByte('\'')
	case *bsl.Null:
		b.WriteString("null")
	case *bsl.N:
		b.WriteString(x.Key)
	case *bsl.M:
		writeKey(b, x.X)
		b.WriteByte('.')
		b.WriteString(x.Key)
	case *bsl.I:
		writeKey(b, x.X)
		b.WriteByte('[')
		writeKey(b, x.Index)
		b.WriteByte(']')
	case *bsl.F:
		writeKey(b, x.Fn)
		writeArgsKey(b, x.Args)
	case *bsl.New:
		b.WriteString("новый ")
		b.WriteString(x.Type)
		writeArgsKey(b, x.Args)
	case *bsl.NewD:
		b.WriteString("новый")
		writeArgsKey(b, x.Args)
	case *bsl.Cond:
		b.WriteString("?(")
		writeKey(b, x.If)
		b.WriteByte(',')
		writeKey(b, x.Then)
		b.WriteByte(',')
		writeKey(b, x.Else)
		b.WriteByte(')')
	case *bsl.And:
		b.WriteByte('(')
		writeKey(b, x.A)
		b.WriteString(" and ")
		writeKey(b, x.B)
		b.WriteByte(')')
	case *bsl.Or:
		b.WriteByte('(')
		writeKey(b, x.A)
		b.WriteString(" or ")
		writeKey(b, x.B)
		b.WriteByte(')')
	case *bsl.Not:
		b.WriteString("не ")
		writeKey(b, x.X)
	case *bsl.Neg:
		b.WriteByte('-')
		writeKey(b, x.X)
	case *bsl.Op:
		b.WriteByte('(')
		writeKey(b, x.A)
		b.WriteString(x.Sign)
		writeKey(b, x.B)
		b.WriteByte(')')
	}
}

func writeArgsKey(b *strings.Builder, args []bsl.Expr) {
	b.WriteByte('(')
	for i, a := range args {
		if i > 0 {
			b.WriteByte(',')
		}
		writeKey(b, a)
	}
	b.WriteByte(')')
}

// pyRepr – repr() константы разбора: None, True/False, строка, целое, float.
func pyRepr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	case string:
		return py.ReprStr(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case *big.Int:
		return x.String()
	case float64:
		return py.FloatRepr(x)
	}
	panic("flows: константа разбора неизвестного типа")
}
