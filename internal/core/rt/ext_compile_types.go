// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// NotType – ошибка компиляции модуля у платформы: «Новый» с именем типа, которого нет.
const NotType = "Тип не определен"

type extTypesKey struct {
	procs *py.Dict[string, *bsl.Proc]
	chain *py.Dict[string, []*base.Layer]
}

var (
	extTypesMu    sync.Mutex
	extTypesCache = map[extTypesKey][]UndefCall{}
)

// UndefinedTypes – «Новый Имя» модуля ctx с русским именем, которого нет среди типов платформы (extPlatformTypes) или
// которое «Новый» не создаёт нигде (extNoNewTypes: перечисления, менеджеры): опечатка или тип, придуманный правкой.
// Английские имена платформа переименовывала и принимает старые (NotifyDescription – CallbackDescription) – их не
// проверяем; «Новый(Тип)» – тоже. Строки внутри #Если и процедуры, которые разбор не берёт, – без проверки. По строкам;
// имя – как в коде.
func UndefinedTypes(ctx *base.ModuleCtx) []UndefCall {
	if ctx == nil {
		return nil
	}
	key := extTypesKey{ctx.Procs, ctx.Chain}
	extTypesMu.Lock()
	got, ok := extTypesCache[key]
	extTypesMu.Unlock()
	if ok {
		return got
	}
	var out []UndefCall
	_, cond := extProcLines(ctx)
	for _, p := range ctx.Procs.Values() {
		if p.InPP {
			continue
		}
		ast, err := extParse(ctx, p)
		if err != nil || ast == nil {
			continue
		}
		lines := strings.Split(p.Text, "\n")
		extWalkBlock(ast.Body, func(x bsl.Expr, line int) {
			n, ok := x.(*bsl.New)
			if !ok || cond[line] || extPlatformTypes[n.Type] && !extNoNewTypes[n.Type] || extPrimitive[n.Type] ||
				!strings.ContainsFunc(n.Type, extCyrillic) {
				return
			}
			name := n.Type
			if i := line - p.Line; i >= 0 && i < len(lines) {
				name = extWordOf(lines[i], n.Type)
			}
			out = append(out, UndefCall{Name: name, Proc: p.Name, Line: line})
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	extTypesMu.Lock()
	if len(extTypesCache) > 20000 {
		extTypesCache = map[extTypesKey][]UndefCall{}
	}
	extTypesCache[key] = out
	extTypesMu.Unlock()
	return out
}

func extCyrillic(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }

// extWordOf – слово строки, которое в нижнем регистре – key (имя, как в коде); нет – key.
func extWordOf(line, key string) string {
	for _, w := range strings.FieldsFunc(line, func(r rune) bool { return !py.IsWord(r) }) {
		if py.Lower(w) == key {
			return w
		}
	}
	return key
}
