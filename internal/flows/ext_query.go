// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package flows

import (
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/py"
)

// Запрос своего кода: данных базы у прогона нет, итог запроса – «строки базы», и правка, которая меняет только сам
// запрос (условие в тексте, параметр, таблицу), была «без изменений»: читается другое, а прогон этого не видит. Здесь –
// текст и параметры запросов своего кода по этапам (запросов у процедуры несколько – значения через « / »); пункт –
// только когда больше ничего не видно, как итог вызова (ext_callout.go): иначе это шаг к тому, что видно и так.

// extQueryOf – вид факта «реквизит» запроса: («реквизит», этап, «запрос», «Модуль.Процедура · текст» | «... ·
// параметр Имя»).
const extQueryOf = "запрос"

// extQueryCtx – (контекст текста) слов вокруг различия текстов запроса, extQueryWords – слов текста целиком, когда
// запроса в другом прогоне нет.
const (
	extQueryCtx   = 4
	extQueryWords = 12
)

// extQuery – факты запроса e своего кода на этапе stage: текст (пробелы – одним) и параметры.
func (r *factsRun) extQuery(e TEvent, stage string, sure bool, texts func() []any) {
	b := r.b
	if e.Call < 0 || b.Layer[e.Call] == LIB {
		return
	}
	pr := b.T.Procs[b.T.Calls.Proc[e.Call]]
	w := b.Short(pr.Mod) + "." + pr.Name
	o := putOpt{call: e.Call, line: e.Line, many: true}
	if x := get(e.D, "text"); isInt(x) {
		r.put(tup("реквизит", stage, extQueryOf, w+" · текст"), impWords(pstr(impIndex(texts(), toInt(x)))), sure, o)
	}
	ps, _ := get(e.D, "params").(canon.Obj)
	for _, kv := range ps {
		r.put(tup("реквизит", stage, extQueryOf, w+" · параметр "+pstr(kv.K)), text(kv.V), sure, o)
	}
}

// extBehind – of факта «реквизит» – шаг к видимому (итог и вход вызова, запрос, присвоено и вызвано правкой): пункт,
// только когда больше ничего не видно.
func extBehind(of any) bool {
	return pyEq(of, rt.ExtCallOutOf) || pyEq(of, rt.ExtCallInOf) || pyEq(of, extQueryOf) || pyEq(of, rt.ExtSetOf) ||
		pyEq(of, rt.ExtCalledOf)
}

// extQueryShort – изменения с текстом запроса: «было» и «стало» – различие текстов с extQueryCtx словами вокруг;
// запроса в одном прогоне нет – первые extQueryWords слов.
func extQueryShort(changes []any) {
	for _, c := range changes {
		k := list(mustGet(c, "key"))
		if !pyEq(mustGet(c, "kind"), "реквизит") || len(k) < 3 || !pyEq(k[1], extQueryOf) ||
			!strings.HasSuffix(pstr(k[2]), " · текст") {
			continue
		}
		o := c.(canon.Obj)
		a, b := pstr(mustGet(o, "a")), pstr(mustGet(o, "b"))
		qa, qb := strings.HasSuffix(a, "?"), strings.HasSuffix(b, "?")
		wa := strings.FieldsFunc(strings.TrimSuffix(a, "?"), py.IsSpace)
		wb := strings.FieldsFunc(strings.TrimSuffix(b, "?"), py.IsSpace)
		switch {
		case a == "нет":
			b = extQueryCut(wb, 0, min(len(wb), extQueryWords))
		case b == "нет":
			a = extQueryCut(wa, 0, min(len(wa), extQueryWords))
		default:
			p := 0
			for p < len(wa) && p < len(wb) && wa[p] == wb[p] {
				p++
			}
			s := 0
			for s < len(wa)-p && s < len(wb)-p && wa[len(wa)-1-s] == wb[len(wb)-1-s] {
				s++
			}
			from := max(0, p-extQueryCtx)
			a = extQueryCut(wa, from, min(len(wa), len(wa)-s+extQueryCtx))
			b = extQueryCut(wb, from, min(len(wb), len(wb)-s+extQueryCtx))
		}
		if qa {
			a += "?"
		}
		if qb {
			b += "?"
		}
		set(o, "a", a)
		set(o, "b", b)
	}
}

// extQueryCut – слова ws[i:j] с «...» там, где текст обрезан.
func extQueryCut(ws []string, i, j int) string {
	s := strings.Join(ws[i:j], " ")
	if i > 0 {
		s = "..." + s
	}
	if j < len(ws) {
		s += "..."
	}
	if s == "" {
		return "(пусто)"
	}
	return s
}

// extOwnCall – (base.Ext) вызов call – свой код объекта сценария (модуль формы, объекта, менеджера) или модуль правки:
// режим сеанса (привилегированный) по ходу переключает и прикладной и библиотечный код, в счёт – только этот.
func (b *Brief) extOwnCall(call int) bool {
	if call < 0 || call >= len(b.Layer) {
		return false
	}
	return b.Layer[call] == OWN || b.extEd != nil && b.extEd[b.T.Procs[b.T.Calls.Proc[call]].Mod]
}
