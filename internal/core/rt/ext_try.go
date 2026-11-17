// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Обработчик «Исключение» Попытки ядро не исполняет (исключения не моделируются, statements.go): правка в нём –
// убранный «Возврат Ложь» после ОтменитьТранзакцию(), другое сообщение об ошибке – не исполнялась ни в одном прогоне,
// и отчёт писал «Поведение не изменилось» (бенч мутантов 27:047). Перебор «при X» ставит такой Попытке допущение
// ExtTryKey = Истина (flows/ext_witness_try.go): исключение – в начале тела (транзакция отменена, тело не исполнено),
// исполняется обработчик.

// ExtTryPrefix – начало ключа допущения «исключение в Попытке»; скобка – чтобы перебор не принял ключ за имя
// реквизита или параметра.
const ExtTryPrefix = "исключение("

// ExtTryKey – ключ допущения Попытки s: по тексту тела без номеров строк (правка обработчика тело не меняет).
func ExtTryKey(s *bsl.Try) string {
	var b strings.Builder
	extTryText(&b, s.Body)
	h := fnv.New64a()
	h.Write([]byte(b.String()))
	return ExtTryPrefix + strconv.FormatUint(h.Sum64(), 36) + ")"
}

// extTryText – текст блока без номеров строк: операторы и условия вложенных «Если», у циклов и Попыток – вид.
func extTryText(b *strings.Builder, block bsl.Block) {
	for _, s := range block {
		switch x := s.(type) {
		case *bsl.Set:
			b.WriteString(bsl.ExprKey(x.Target) + "=" + bsl.ExprKey(x.Value))
		case *bsl.Call:
			b.WriteString(bsl.ExprKey(x.X))
		case *bsl.Ret:
			b.WriteString("возврат " + bsl.ExprKey(x.X))
		case *bsl.If:
			for _, br := range x.Branches {
				b.WriteString("если " + bsl.ExprKey(br.Cond) + "{")
				extTryText(b, br.Body)
				b.WriteString("}")
			}
			b.WriteString("иначе{")
			extTryText(b, x.Else)
			b.WriteString("}")
		default:
			fmt.Fprintf(b, "%T", s)
		}
		b.WriteByte(';')
	}
}

// extTryExcept – допущение «исключение в Попытке» s: обработчик от состояния st до тела (ok).
func (e *Engine) extTryExcept(s *bsl.Try, st *base.State) (base.Out, bool) {
	got := e.assumesHere()
	if len(got) == 0 {
		return base.Out{}, false
	}
	k := ExtTryKey(s)
	if v, ok := got[k].(bool); !ok || !v {
		return base.Out{}, false
	}
	if e.assumeSeen != nil {
		e.assumeSeen.use(AssumeAt{e.assumeMod(), k})
	}
	return e.Block(s.Except, st), true
}
