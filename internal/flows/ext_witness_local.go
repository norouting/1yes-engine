// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// Локальная константа процедуры: «ТипКредитныеСредства = ПредопределенноеЗначение("Перечисление.ВидыПлатежей.
// КредитныеСредства")» до цикла, затем «Если Строка.ВидПлатежа = ТипКредитныеСредства И Строка.Тип = "" Тогда».
// Перебор считает такое имя свободным (пусто / заполнено), а у ядра оно известно: допущение его не перекрывает, и
// значения, при которых правка решает иначе (вид платежа – кредитные средства), перебор не находит: «при ТипКредит =
// пусто» (бенч мутантов 22:034). Здесь в текстах для перебора имя после присваивания – его значением, как
// функция-константа модуля (ext_witness_const.go): имя, которое процедура присваивает один раз, на верхнем уровне
// тела, константой перебора (wConst: литерал, ПредопределенноеЗначение, Перечисления.Вид.Значение, ПустаяСсылка()),
// не параметр и не переменная цикла, и значение то же до и после правки. Так же – менеджер «Статусы =
// Перечисления.СтатусыДоговоров» (справочники, планы видов характеристик и счетов): «Если Статус = Статусы.ВОбработке
// Тогда» после подстановки – значение перечисления, а не свободное имя «Статусы.ВОбработке = пусто» (29:047).

// extLocalConst – локальная константа: значение текстом BSL и строка присваивания.
type extLocalConst struct {
	src  string
	line int
}

// extLocalConsts – локальные константы процедур модуля text: ключ процедуры → ключ имени → константа.
func extLocalConsts(text string) map[string]map[string]extLocalConst {
	out := map[string]map[string]extLocalConst{}
	for _, p := range wModule(text).Procs {
		ast, err := p.AST()
		if err != nil {
			continue
		}
		sets, loops := map[string]int{}, map[string]bool{}
		var walk func(b bsl.Block)
		walk = func(b bsl.Block) {
			for _, s := range b {
				switch x := s.(type) {
				case *bsl.Set:
					if n, ok := x.Target.(*bsl.N); ok {
						sets[n.Key]++
					}
				case *bsl.If:
					for _, br := range x.Branches {
						walk(br.Body)
					}
					walk(x.Else)
				case *bsl.Each:
					loops[py.Lower(x.Var)] = true
					walk(x.Body)
				case *bsl.For:
					loops[py.Lower(x.Var)] = true
					walk(x.Body)
				case *bsl.While:
					walk(x.Body)
				case *bsl.Try:
					walk(x.Body)
					walk(x.Except)
				}
			}
		}
		walk(ast.Body)
		params := map[string]bool{}
		for _, x := range ast.Params {
			params[x.Key] = true
		}
		for _, s := range ast.Body {
			x, ok := s.(*bsl.Set)
			if !ok {
				continue
			}
			n, ok := x.Target.(*bsl.N)
			if !ok || sets[n.Key] != 1 || loops[n.Key] || params[n.Key] || wConst(x.Value) == wMiss &&
				!extManager(x.Value) {
				continue
			}
			if src, ok := extConstSrc(x.Value); ok {
				if out[p.Key] == nil {
					out[p.Key] = map[string]extLocalConst{}
				}
				out[p.Key][n.Key] = extLocalConst{src, x.At}
			}
		}
	}
	return out
}

// extManager – менеджер значений перебора: «Перечисления.Вид», «Справочники.Вид».
func extManager(e bsl.Expr) bool {
	if m, ok := e.(*bsl.M); ok {
		if n, ok := m.X.(*bsl.N); ok {
			_, ok = wManagers[n.Key]
			return ok
		}
	}
	return false
}

// extConstSrc – константа перебора текстом BSL (имена – как в коде).
func extConstSrc(e bsl.Expr) (string, bool) {
	switch x := e.(type) {
	case *bsl.C:
		switch v := x.V.(type) {
		case nil:
			return "Неопределено", true
		case string:
			if !strings.ContainsAny(v, "\n\r") {
				return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`, true
			}
		case int64:
			return strconv.FormatInt(v, 10), true
		case bool:
			return map[bool]string{true: "Истина", false: "Ложь"}[v], true
		}
	case *bsl.D:
		return "'" + x.Digits + "'", true
	case *bsl.N:
		return x.Name, true
	case *bsl.M:
		if s, ok := extConstSrc(x.X); ok {
			return s + "." + x.Name, true
		}
	case *bsl.F:
		fn, ok := extConstSrc(x.Fn)
		if !ok {
			return "", false
		}
		args := make([]string, len(x.Args))
		for i, a := range x.Args {
			if args[i], ok = extConstSrc(a); a == nil || !ok {
				return "", false
			}
		}
		return fn + "(" + strings.Join(args, ", ") + ")", true
	}
	return "", false
}

// extLocalSubst – тексты модуля до и после правки для перебора: локальная константа процедуры (то же значение у обеих
// сторон) после строки присваивания до конца процедуры – её значением.
func extLocalSubst(textA, textB string) (string, string) {
	ca, cb := extLocalConsts(textA), extLocalConsts(textB)
	for p, ns := range ca {
		for n, c := range ns {
			if cb[p][n].src != c.src {
				delete(ns, n)
				delete(cb[p], n)
			}
		}
	}
	for p, ns := range cb {
		for n := range ns {
			if _, ok := ca[p][n]; !ok {
				delete(ns, n)
			}
		}
	}
	return extLocalApply(textA, ca), extLocalApply(textB, cb)
}

// extLocalApply – text с константами consts процедур: имя (не после точки и не вызов) в строках после присваивания.
func extLocalApply(text string, consts map[string]map[string]extLocalConst) string {
	n := 0
	for _, ns := range consts {
		n += len(ns)
	}
	if n == 0 {
		return text
	}
	lines := strings.SplitAfter(text, "\n")
	for _, p := range wModule(text).Procs {
		ns := consts[p.Key]
		if len(ns) == 0 {
			continue
		}
		last := min(p.Line+strings.Count(strings.TrimRight(p.Text, "\n"), "\n"), len(lines)) // строки модуля – с 1
		for name, c := range ns {
			if c.line < p.Line || c.line >= last {
				continue
			}
			body := strings.Join(lines[c.line:last], "") // после строки присваивания
			sub := strings.SplitAfter(extSubstName(body, name, c.src), "\n")
			if len(sub) > 0 && sub[len(sub)-1] == "" {
				sub = sub[:len(sub)-1] // текст кончается переводом строки
			}
			if len(sub) != last-c.line {
				continue
			}
			copy(lines[c.line:last], sub)
		}
	}
	return strings.Join(lines, "")
}

// extSubstName – имя name (ключ) в text (не после точки, не вызов, вне строк и комментариев) → src.
func extSubstName(text, name, src string) string { return extSubstNameX(text, name, src, false) }

// extSubstNameX – extSubstName; bare – и не перед точкой или индексом (только само значение имени).
func extSubstNameX(text, name, src string, bare bool) string {
	var b strings.Builder
	inStr, lineStart := false, true
	for i := 0; i < len(text); {
		r, n := utf8.DecodeRuneInString(text[i:])
		switch {
		case r == '\n':
			lineStart = true
			b.WriteRune(r)
			i += n
			continue
		case inStr:
			if r == '"' {
				inStr = false
			}
			b.WriteRune(r)
			i += n
		case r == '"':
			inStr = true
			b.WriteRune(r)
			i += n
		case lineStart && r == '|':
			inStr = true // продолжение многострочной строки
			b.WriteRune(r)
			i += n
		case r == '/' && strings.HasPrefix(text[i:], "//"):
			j := strings.IndexByte(text[i:], '\n')
			if j < 0 {
				j = len(text) - i
			}
			b.WriteString(text[i : i+j])
			i += j
		case py.IsIdentStart(r):
			j := i
			for j < len(text) {
				q, m := utf8.DecodeRuneInString(text[j:])
				if !py.IsWord(q) {
					break
				}
				j += m
			}
			word := text[i:j]
			k := j
			for k < len(text) && (text[k] == ' ' || text[k] == '\t') {
				k++
			}
			if py.Lower(word) == name && !extAfterDot(text[:i]) && (k == len(text) || text[k] != '(' &&
				!(bare && (text[k] == '.' || text[k] == '['))) {
				b.WriteString(src)
			} else {
				b.WriteString(word)
			}
			i = j
		default:
			b.WriteRune(r)
			i += n
		}
		if r != ' ' && r != '\t' && r != '\r' {
			lineStart = false
		}
	}
	return b.String()
}
