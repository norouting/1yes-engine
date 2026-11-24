// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

package facts

import (
	"fmt"
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

func (w walk) expression(e bsl.Expr, line int, env bindings, conditions []string) {
	if field := w.field(e, env); field != "" {
		w.add("read", field, "", line, conditions)
	}
	read := func(child bsl.Expr) { w.expression(child, line, env, conditions) }
	guard := func(child bsl.Expr, condition string) {
		w.expression(child, line, env, append(slices.Clone(conditions), condition))
	}
	switch x := e.(type) {
	case *bsl.M:
		read(x.X)
	case *bsl.I:
		read(x.X)
		read(x.Index)
	case *bsl.F:
		if member, ok := x.Fn.(*bsl.M); ok {
			read(member.X)
		}
		for _, arg := range x.Args {
			read(arg)
		}
		w.call(x, line, env, conditions)
	case *bsl.New:
		for _, arg := range x.Args {
			read(arg)
		}
	case *bsl.NewD:
		for _, arg := range x.Args {
			read(arg)
		}
	case *bsl.Cond:
		read(x.If)
		guard(x.Then, display(x.If))
		guard(x.Else, "НЕ ("+display(x.If)+")")
	case *bsl.And:
		read(x.A)
		guard(x.B, display(x.A))
	case *bsl.Or:
		read(x.A)
		guard(x.B, "НЕ ("+display(x.A)+")")
	case *bsl.Op:
		read(x.A)
		read(x.B)
	case *bsl.Not:
		read(x.X)
	case *bsl.Neg:
		read(x.X)
	}
}

func display(expr bsl.Expr) string {
	return expressionText(expr, false)
}

func expressionText(expr bsl.Expr, nested bool) string {
	binary := func(left bsl.Expr, operator string, right bsl.Expr) string {
		term := expressionText(left, true) + " " + operator + " " + expressionText(right, true)
		if nested {
			return "(" + term + ")"
		}
		return term
	}
	switch e := expr.(type) {
	case nil:
		return ""
	case *bsl.N:
		return e.Name
	case *bsl.M:
		return expressionText(e.X, true) + "." + e.Name
	case *bsl.I:
		return expressionText(e.X, true) + "[" + display(e.Index) + "]"
	case *bsl.F:
		return expressionText(e.Fn, true) + "(" + displayArgs(e.Args) + ")"
	case *bsl.New:
		return "Новый " + e.Type + "(" + displayArgs(e.Args) + ")"
	case *bsl.NewD:
		return "Новый(" + displayArgs(e.Args) + ")"
	case *bsl.Cond:
		return "?(" + display(e.If) + ", " + display(e.Then) + ", " + display(e.Else) + ")"
	case *bsl.And:
		return binary(e.A, "И", e.B)
	case *bsl.Or:
		return binary(e.A, "ИЛИ", e.B)
	case *bsl.Op:
		return binary(e.A, e.Sign, e.B)
	case *bsl.Not:
		return "НЕ " + expressionText(e.X, true)
	case *bsl.Neg:
		return "-" + expressionText(e.X, true)
	case *bsl.Null:
		return "NULL"
	case *bsl.D:
		return "'" + e.Digits + "'"
	case *bsl.C:
		return constant(e.V)
	}
	return "..."
}

func displayArgs(list []bsl.Expr) string {
	args := make([]string, len(list))
	for i, expr := range list {
		args[i] = display(expr)
	}
	return strings.Join(args, ", ")
}

func constant(value any) string {
	switch v := value.(type) {
	case nil:
		return "Неопределено"
	case bool:
		if v {
			return "Истина"
		}
		return "Ложь"
	case string:
		return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
	case float64:
		return py.FloatRepr(v)
	default:
		return fmt.Sprint(v)
	}
}
