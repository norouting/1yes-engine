// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package bsl

import (
	"strings"

	"github.com/1yes-pro/engine/internal/py"
)

// PPHidden – строки text (с 1), код которых препроцессор исполнителя вырезает, как Tokenize: ветка ложного «#Если»
// в контексте «сервер и тонкий клиент» (ppTrue) и «#Удаление»; значение – директива ветки («#Если ВебКлиент Тогда»,
// у «#Иначе» – и её «#Если»). Условие, которое не вычисляется, – как у Tokenize: модуль не разбирается, здесь –
// ветка не вырезана.
func PPHidden(text string) map[int]string {
	type frame struct {
		parent, taken, active bool
		dir                   string
	}
	out := map[int]string{}
	var stack []frame
	active, deleting := true, 0
	cond := func(d, w string) bool {
		v, err := ppTrue(dropRunes(d, py.Len(w)))
		return err != nil || v
	}
	for i, line := range strings.Split(text, "\n") {
		s := py.Strip(line)
		if strings.HasPrefix(s, "#") {
			d := py.Strip(s[1:])
			low := lower(d)
			w := low[:identEnd(low, 0)]
			switch {
			case w == "если" || w == "if":
				c := active && cond(d, w)
				stack = append(stack, frame{parent: active, taken: c, active: c, dir: s})
				active = c
			case (w == "иначеесли" || w == "elsif") && len(stack) > 0:
				f := &stack[len(stack)-1]
				active = f.parent && !f.taken && cond(d, w)
				f.taken = f.taken || active
				f.active = active
				f.dir = strings.SplitN(f.dir, " ... ", 2)[0] + " ... " + s
			case (w == "иначе" || w == "else") && len(stack) > 0:
				f := &stack[len(stack)-1]
				active = f.parent && !f.taken
				f.taken, f.active = true, active
				f.dir = strings.SplitN(f.dir, " ... ", 2)[0] + " ... " + s
			case (w == "конецесли" || w == "endif") && len(stack) > 0:
				active = stack[len(stack)-1].parent
				stack = stack[:len(stack)-1]
			case w == "удаление" || w == "delete":
				deleting++
			case w == "конецудаления" || w == "enddelete":
				deleting = max(0, deleting-1)
			}
			continue
		}
		if active && deleting == 0 {
			continue
		}
		dir := "#Удаление"
		for _, f := range stack {
			if f.parent && !f.active {
				dir = f.dir
				break
			}
		}
		out[i+1] = dir
	}
	return out
}
