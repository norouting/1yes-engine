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
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// extQueryReserved – слова языка запросов, которые платформа не принимает псевдонимом поля или таблицы после КАК
// («Ожидается имя»): проверено на 1С 8.3 (query-validator, 29.10) по всем ключевым словам и функциям языка запросов;
// ВЫБРАТЬ, ИТОГИ, СОЕДИНЕНИЕ, КОНЕЦ, ССЫЛКА, ЗНАЧЕНИЕ, функции и типы псевдонимом быть могут.
var extQueryReserved = procWords(`разрешенные различные первые как из где по внутреннее и или не в между подобно
	спецсимвол есть null истина ложь неопределено выбор когда тогда иначе поместить для возр убыв автоупорядочивание
	общие выразить периодами только allowed distinct top as from where by inner on and or not in between like escape
	is true false undefined case when then else into for asc desc autoorder overall cast periods only`)

// ExtQueryAlias – псевдоним после КАК в тексте запроса, который платформа не разберёт: «{(строка, колонка)}: ...»
// (как у ошибки синтаксиса запроса 1С); "" – такого нет. Строки и комментарии текста не смотрятся.
func ExtQueryAlias(text string) string {
	line, col := 1, 0
	prev := "" // предыдущее слово (в нижнем регистре); "" – после не-слова
	for i := 0; i < len(text); {
		r, n := utf8.DecodeRuneInString(text[i:])
		switch {
		case r == '\n':
			line, col, prev = line+1, 0, ""
			i += n
			continue
		case r == '"': // строка: кавычка внутри – две кавычки
			i += n
			col++
			for i < len(text) {
				r, n = utf8.DecodeRuneInString(text[i:])
				i += n
				col++
				if r == '\n' {
					line, col = line+1, 0
				}
				if r == '"' {
					if i < len(text) && text[i] == '"' {
						i++
						col++
						continue
					}
					break
				}
			}
			prev = ""
			continue
		case r == '/' && strings.HasPrefix(text[i:], "//"):
			for i < len(text) && text[i] != '\n' {
				i++
			}
			continue
		case py.IsWord(r) || r == '&':
			j := i + n
			for j < len(text) {
				r2, n2 := utf8.DecodeRuneInString(text[j:])
				if !py.IsWord(r2) {
					break
				}
				j += n2
			}
			word := text[i:j]
			low := py.Lower(word)
			at := col + 1
			col += utf8.RuneCountInString(word)
			i = j
			if (prev == "как" || prev == "as") && extQueryReserved[low] {
				return "{(" + strconv.Itoa(line) + ", " + strconv.Itoa(at) + ")}: Ожидается имя: «" + word +
					"» – слово языка запросов, псевдонимом быть не может"
			}
			if r == '&' { // параметр
				prev = ""
			} else {
				prev = low
			}
			continue
		case !py.IsSpace(r):
			prev = ""
		}
		i += n
		col++
	}
	return ""
}

// extQuerySyntax – Выполнить (ВыполнитьПакет) запроса, текст которого платформа не разберёт: исключение платформы,
// путь обрывается, как у 1С. Внутри Попытка – ничего (как extNoItem); неизвестный текст – не проверяется.
func (e *Engine) extQuerySyntax(c *base.Coll, st *base.State) {
	if !(e.Exact && e.Trace != nil) || e.Trace.Flow != nil || e.Tries != 0 {
		return
	}
	text, ok := qText(c, st)
	if !ok {
		return
	}
	if msg := ExtQueryAlias(text); msg != "" {
		t := OptStr{V: msg, Ok: true}
		e.Trace.Raise(t, e.CurLine, false)
		panic(&base.Raise{What: t.V})
	}
}
