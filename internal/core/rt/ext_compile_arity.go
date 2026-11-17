// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/bsl"
)

// ExprWant – текст платформы (CheckConfig 1С 8.3.27 с /Lru, пробы cprobe40–41, 01.11): пустая позиция аргумента
// встроенной функции.
const ExprWant = "Ожидается выражение"

// extArity – допустимые числа аргументов вызова функции платформы на одной стороне: ks – биты чисел до 63, from – от
// этого числа допустимы все (-1 – нет); ok=false – на этой стороне 1С вызов не судит.
type extArity struct {
	ks   uint64
	from int
	ok   bool
}

func (a extArity) allows(n int) bool { return n < 64 && a.ks&(1<<n) != 0 || a.from >= 0 && n >= a.from }

// max – наибольшее допустимое число; -1 – без предела.
func (a extArity) max() int {
	if a.from >= 0 {
		return -1
	}
	for n := 63; n >= 0; n-- {
		if a.allows(n) {
			return n
		}
	}
	return -1
}

func (a extArity) min() int {
	for n := 0; n < 64; n++ {
		if a.allows(n) {
			return n
		}
	}
	return a.from
}

// extArityOf – разбор extArityTable: имя (нижний регистр, каждое из «имя/name») → (сервер, тонкий клиент).
func extArityOf(s string) map[string][2]extArity {
	out := map[string][2]extArity{}
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) != 3 {
			continue
		}
		sides := [2]extArity{extAritySpec(f[1]), extAritySpec(f[2])}
		for _, n := range strings.Split(f[0], "/") {
			out[n] = sides
		}
	}
	return out
}

// extAritySpec – «2-5», «1-», «1,3,6», «-» (не судит), «нет» (ни одного числа – extCtorTable).
func extAritySpec(s string) extArity {
	a := extArity{from: -1}
	if s == "-" {
		return a
	}
	a.ok = true
	if s == "нет" {
		return a
	}
	for _, part := range strings.Split(s, ",") {
		lo, hi, rng := strings.Cut(part, "-")
		l, _ := strconv.Atoi(lo)
		switch {
		case !rng:
			a.ks |= 1 << l
		case hi == "":
			a.from = l
		default:
			h, _ := strconv.Atoi(hi)
			for n := l; n <= h; n++ {
				a.ks |= 1 << n
			}
		}
	}
	return a
}

// extArityErr – ошибка числа аргументов вызова функции платформы key (name – как в коде) с позициями args (пустая –
// nil) там, где 1С компилирует процедуру (server, thin); "" – нет. Встроенная функция (extArityBuiltin) – как её
// разбирает 1С: пустая позиция – «Ожидается выражение», запятая за последним допустимым аргументом – «Ожидается символ
// ')'», «)» на недопустимом числе – «Ожидается символ ','»; прочие – «Слишком много (Недостаточно) фактических
// параметров (Имя)», пустая позиция – передана (cprobe41: «СтрНайти(, "а")» – можно, «ЗначениеЗаполнено(, )» – два).
func extArityErr(key, name string, args []bsl.Expr, server, thin bool) string {
	sides, ok := extArityTable[key]
	if !ok {
		return ""
	}
	for i, on := range [2]bool{server, thin} {
		if a := sides[i]; on && a.ok {
			if t := a.err(extArityBuiltin[key], name, args); t != "" {
				return t
			}
		}
	}
	return ""
}

func (a extArity) err(builtin bool, name string, args []bsl.Expr) string {
	n := len(args)
	if !builtin {
		switch {
		case a.allows(n):
			return ""
		case n < a.min():
			return NotEnough + " (" + name + ")"
		}
		return TooMany + " (" + name + ")"
	}
	if n == 0 {
		if a.allows(0) {
			return ""
		}
		return ExprWant
	}
	top := a.max()
	if top == 0 {
		return WantParen
	}
	for i, x := range args {
		if x == nil {
			return ExprWant
		}
		if k := i + 1; i < n-1 {
			if top >= 0 && k >= top {
				return WantParen
			}
		} else if a.allows(k) {
			return ""
		}
	}
	return WantComma
}
