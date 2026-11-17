// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/__init__.py (строки, множества и исключения Python, которыми пользуются объяснения мастера форм)
package forms

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// splitWS – str.split(): слова по пробельным символам Python.
func splitWS(s string) []string { return strings.FieldsFunc(s, py.IsSpace) }

// joinWS – " ".join(s.split()).
func joinWS(s string) string { return strings.Join(splitWS(s), " ") }

// stripChars – str.strip(chars).
func stripChars(s, chars string) string { return strings.Trim(s, chars) }

// isUpperStr – str.isupper(): все буквы с регистром – заглавные, и такая буква есть.
func isUpperStr(s string) bool {
	cased := false
	for _, r := range s {
		if unicode.In(r, unicode.Lower, unicode.Other_Lowercase) || unicode.IsTitle(r) {
			return false
		}
		if unicode.In(r, unicode.Upper, unicode.Other_Uppercase) {
			cased = true
		}
	}
	return cased
}

// isLowerStr – str.islower(): все буквы с регистром – строчные, и такая буква есть.
func isLowerStr(s string) bool {
	cased := false
	for _, r := range s {
		if unicode.In(r, unicode.Upper, unicode.Other_Uppercase) || unicode.IsTitle(r) {
			return false
		}
		if unicode.In(r, unicode.Lower, unicode.Other_Lowercase) {
			cased = true
		}
	}
	return cased
}

// first – s[:1].
func first(s string) string {
	if s == "" {
		return ""
	}
	_, n := utf8.DecodeRuneInString(s)
	return s[:n]
}

// rest1 – s[1:].
func rest1(s string) string { return s[len(first(s)):] }

// upFirst – s[:1].upper() + s[1:].
func upFirst(s string) string { return py.Upper(first(s)) + rest1(s) }

// lowFirst – s[:1].lower() + s[1:].
func lowFirst(s string) string { return py.Lower(first(s)) + rest1(s) }

// capitalize – str.capitalize(): первая буква – заглавная (титульная), остальные – строчные.
func capitalize(s string) string {
	if s == "" {
		return s
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToTitle(r)) + py.Lower(s[n:])
}

// hasPrefixAny – s.startswith((...)).
func hasPrefixAny(s string, ps ...string) bool {
	for _, p := range ps {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// hasSuffixAny – s.endswith((...)).
func hasSuffixAny(s string, ps ...string) bool {
	for _, p := range ps {
		if strings.HasSuffix(s, p) {
			return true
		}
	}
	return false
}

// humanize – source.humanize.
func humanize(s string) string { return source.Humanize(s) }

// uniq – list(dict.fromkeys(xs)).
func uniq(xs []string) []string {
	out := make([]string, 0, len(xs))
	seen := map[string]bool{}
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// strs – список строк списком Python (*List).
func strs(xs []string) L { return lOf(xs) }

// sortedSet – sorted(set) строк.
func sortedSet(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// jint – целое журнала (номер вызова, строка, этап): int; bool – 0/1, как у Python; None – TypeError.
func jint(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case bool:
		if x {
			return 1
		}
		return 0
	case int64:
		return int(x)
	case float64:
		return int(x)
	case nil:
		py.Throw("TypeError", "'NoneType' object cannot be interpreted as an integer")
	}
	py.Throw("TypeError", "'"+typeName(v)+"' object cannot be interpreted as an integer")
	return 0
}

// at – v[i] списка или кортежа (индекс за пределами – IndexError).
func at(v any, i int) any {
	xs := items(v)
	if t, ok := v.(Tuple); ok {
		xs = t
	}
	if i < 0 {
		i += len(xs)
	}
	if i < 0 || i >= len(xs) {
		py.Throw("IndexError", "list index out of range")
	}
	return xs[i]
}

// catchPy – try: f() except <типы>: исключение Python (паника *py.Exc) указанных типов – ok=false; типов нет –
// любое исключение Python (except Exception). Другое – дальше.
func catchPy(f func(), types ...string) (exc *py.Exc) {
	defer func() {
		if p := recover(); p != nil {
			x, ok := p.(*py.Exc)
			if !ok || (len(types) > 0 && !slices.Contains(types, x.Type)) {
				panic(p)
			}
			exc = x
		}
	}()
	f()
	return nil
}

// keyOf – ключ значения для словаря и множества Python (кортеж, строка, число): repr.
func keyOf(v any) string { return pyRepr(v) }
