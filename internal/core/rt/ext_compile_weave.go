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

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/py"
)

// CompileErr – ошибка компиляции модуля: текст исключения, процедура и строка.
type CompileErr struct {
	Text, Proc string
	Line       int
}

var (
	extWeaveMu    sync.Mutex
	extWeaveCache = map[*py.Dict[string, *bsl.Proc]][]CompileErr{}
)

// WeaveErrors – аннотации над методами, которые платформа не компилирует (проверено CheckConfig 1С 8.3 на учебной
// конфигурации, 29.10): неизвестная («&Вокруг» – у платформы «&Вместо», англ. &Around) и &Перед или &После над
// функцией расширения (метод «перед» и «после» – только процедура; расширяемый метод при этом может быть функцией,
// и ПродолжитьВызов вне &Вместо, и перехват несуществующего метода CheckConfig пропускает). Любой вид модуля; строка –
// заголовка метода.
func WeaveErrors(ctx *base.ModuleCtx) []CompileErr {
	if ctx == nil {
		return nil
	}
	extWeaveMu.Lock()
	got, ok := extWeaveCache[ctx.Procs]
	extWeaveMu.Unlock()
	if ok {
		return got
	}
	var out []CompileErr
	for _, p := range ctx.Procs.Values() {
		for _, a := range p.Annots {
			if a.Cut {
				continue
			}
			_, dir := bsl.Directives[a.Key]
			hook, _ := base.Hooks.Get(a.Key)
			name := "&" + a.Key // регистр в Annot не хранится
			switch {
			case !dir && hook == "":
				out = append(out, CompileErr{Text: "Неизвестная аннотация (" + name + ")", Proc: p.Name, Line: p.Line})
			case (hook == "before" || hook == "after") && extIsFunc(p):
				out = append(out, CompileErr{Text: "Неверное использование аннотации (" + name +
					"): неприменима к функциям", Proc: p.Name, Line: p.Line})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Line < out[j].Line })
	extWeaveMu.Lock()
	if len(extWeaveCache) > 20000 {
		extWeaveCache = map[*py.Dict[string, *bsl.Proc]][]CompileErr{}
	}
	extWeaveCache[ctx.Procs] = out
	extWeaveMu.Unlock()
	return out
}

// extIsFunc – заголовок процедуры – «Функция» («Асинх Функция»).
func extIsFunc(p *bsl.Proc) bool {
	head, _, _ := strings.Cut(p.Text, "\n")
	for _, w := range strings.Fields(py.Lower(head)) {
		switch w {
		case "асинх", "async":
			continue
		case "функция", "function":
			return true
		}
		return false
	}
	return false
}
