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

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Событие элемента или формы, которое вызывает пользователь, а не ввод значения и не команда: начало выбора, нажатие
// надписи, выбор и активизация строки таблицы, автоподбор; оповещение, обработка выбора и закрытие формы. Сценарий
// нажимает «Элемент:Событие» (событие – имя в Form.xml, элемента нет – событие формы): обработчики – как у платформы
// («перед» и «после» расширений, действие, поставленное кодом), параметры, кроме элемента, неизвестны. Так отчёт об
// изменениях исполняет правку, до которой ведут только такие события (flows/ext_reach.go): их не вызывал ни один
// прогон. Параметры события, которые решают за платформу, – Отказ (Ложь) и СтандартнаяОбработка (Истина), как их
// передаёт платформа; их значения после обработчиков, если не те, что передала платформа, – в журнал этапов
// присваиваниями «итог события»: правка, которая включила или отменила стандартную обработку (откроется форма выбора,
// объект, ссылка), видна в отчёте об изменениях, а обработчик, который значения не тронул, – как без обработчика.

// ExtEventOf – присваивание журнала этапов: параметр события после обработчиков (Отказ, СтандартнаяОбработка).
const ExtEventOf = "итог события"

// extEventOut – параметры события, значения которых после обработчиков решают за платформу: имя в нижнем регистре →
// имя в журнале и значение, которое передаёт платформа.
var extEventOut = map[string]struct {
	name string
	v    bool
}{"отказ": {"Отказ", false}, "cancel": {"Отказ", false}, "стандартнаяобработка": {"СтандартнаяОбработка", true},
	"standardprocessing": {"СтандартнаяОбработка", true}}

// extEventData – параметры события – данные, которые обработчик отдаёт платформе: список выбора поля (НачалоВыбора,
// АвтоПодбор, ОкончаниеВводаТекста), имя в нижнем регистре → имя в журнале. Платформа передаёт Неопределено; список,
// который поставил обработчик, пользователь видит в поле (пункты, форма выбора и её параметры), – в журнал этапов
// «итог события» текстом пунктов (extChoiceText): убранный параметр формы выбора в пункте списка был «без изменений»
// (бенч мутантов 35:002).
var extEventData = map[string]string{"данныевыбора": "ДанныеВыбора", "choicedata": "ДанныеВыбора"}

// ExtEventSep – разделитель элемента и события в нажатии сценария («Партнер:StartChoice», «:NotificationProcessing»).
const ExtEventSep = ":"

// extPressEvent – нажатие name – событие «Элемент:Событие»; ok=false – не такое (кнопка или команда, как у порта).
func (e *Engine) extPressEvent(st *base.State, name string) (*base.State, bool) {
	if s, ok := e.extPressCall(st, name); ok {
		return s, true
	}
	item, event, found := strings.Cut(name, ExtEventSep)
	if !base.Ext || !found || event == "" {
		return st, false
	}
	label := event
	if item != "" {
		label = item + "." + event
	}
	_, end := e.Stage("Событие: "+label, "форма")
	defer end()
	saved := e.HasCancel
	e.HasCancel = false // Отказ события не обрывает сценарий
	defer func() { e.HasCancel = saved }()
	var hs []string
	key := py.Lower(item)
	if item == "" {
		for _, h := range e.Form.Handlers(event, e.Procs.Has) {
			if e.startHas(h) {
				hs = append(hs, py.Lower(h))
			}
		}
	} else if _, ok := e.Form.Items.Get(key); !ok {
		e.Note("событие " + label + ": элемента нет на форме – не вызвано")
		return st, true
	} else {
		var unk bool
		if hs, unk = e.ItemHandlers(key, event, st); unk {
			e.Note("событие " + label + ": действие поставил код, какое – неизвестно; не вызвано")
		}
	}
	outs := map[string]base.Value{} // имя параметра события в журнале → значение после обработчиков (следующему – оно же)
	pass := map[string]bool{}       // имя → значение, которое передаёт платформа
	var names, dnames []string
	datas := map[string]base.Value{} // данные для платформы (extEventData): имя в журнале → значение после обработчиков
	for _, h := range hs {
		p, _ := e.Procs.Get(h)
		ast, err := p.AST()
		if err != nil {
			startThrow(err)
		}
		vals := make([]base.Value, len(ast.Params))
		for i, a := range ast.Params {
			vals[i] = base.U
			if o, ok := extEventOut[a.Key]; ok {
				vals[i] = o.v
				if v, ok := outs[o.name]; ok {
					vals[i] = v
				}
			}
			if n, ok := extEventData[a.Key]; ok {
				vals[i] = datas[n] // нет – Неопределено, как передаёт платформа
			}
		}
		if item != "" && len(vals) > 0 {
			vals[0] = &base.Item{Key: key}
		}
		var out []base.Value
		_, st, out = e.RunChain(e.FormCtx, h, vals, st, true)
		for i, a := range ast.Params {
			if o, ok := extEventOut[a.Key]; ok && i < len(out) {
				if _, seen := outs[o.name]; !seen {
					names = append(names, o.name)
					pass[o.name] = o.v
				}
				outs[o.name] = out[i]
			}
			if n, ok := extEventData[a.Key]; ok && i < len(out) {
				if _, seen := datas[n]; !seen {
					dnames = append(dnames, n)
				}
				datas[n] = out[i]
			}
		}
	}
	if e.Trace != nil {
		for _, n := range names {
			if v, ok := outs[n].(bool); !ok || v != pass[n] {
				e.Trace.Assign(ExtEventOf, n, outs[n])
			}
		}
		for _, n := range dnames {
			if s, ok := e.extChoiceText(datas[n], st); ok {
				e.extOutEvent(ExtEventOf, n, s)
			}
		}
	}
	return st, true
}

// extChoiceText – список выбора v текстом пунктов через «; »: «Представление: значение», значение-структура – ключи и
// значения (extParamsText: имя формы выбора, её параметры); Неопределено, неизвестно и не список – ok=false.
func (e *Engine) extChoiceText(v base.Value, st *base.State) (string, bool) {
	c, ok := v.(*base.Coll)
	if !ok || c.Kind != "p:list:vl" && c.Kind != "array" && c.Kind != "farray" {
		return "", false
	}
	b := st.R(c)
	var parts []string
	for _, it := range appearElems(b) {
		val, pres := it, base.Value("")
		if c.Kind == "p:list:vl" {
			val, pres = base.Prop(it, "значение", base.U, st), base.Prop(it, "представление", "", st)
		}
		s := e.ValueText(val, st)
		if p := extParamsText(val, st); p != "" {
			s = p
		}
		if ps, _ := pres.(string); ps != "" {
			s = ps + ": " + s
		}
		parts = append(parts, s)
	}
	n := strconv.Itoa(len(parts))
	if b.Partial != 0 {
		n = "не меньше " + n
	}
	return "пунктов " + n + ": " + strings.Join(parts, "; "), true
}

// Процедура модуля формы, которую не вызывает ни команда, ни событие из описания формы (обработчик, который ставит код,
// продолжение диалога, процедура за веткой на неизвестных данных), – нажатие сценария «()Процедура»: вызов напрямую в
// открытой форме, параметры неизвестны, результат функции – в журнал этапов, как у вызова напрямую общего модуля
// (ext_direct.go). Так отчёт об изменениях исполняет правку в ней (flows/ext_reach.go: extFormDirect).

// ExtCallPrefix – нажатие сценария «()Процедура».
const ExtCallPrefix = "()"

// extPressCall – нажатие name – «()Процедура»; ok=false – не такое.
func (e *Engine) extPressCall(st *base.State, name string) (*base.State, bool) {
	proc, found := strings.CutPrefix(name, ExtCallPrefix)
	if !base.Ext || !found || proc == "" {
		return st, false
	}
	key := py.Lower(proc)
	p, ok := e.Procs.Get(key)
	if !ok {
		e.Note("вызов напрямую " + proc + ": процедуры нет в модуле формы")
		return st, true
	}
	ast, err := p.AST()
	if err != nil {
		startThrow(err)
	}
	_, end := e.Stage("Вызов напрямую: "+proc, "форма")
	defer end()
	saved := e.HasCancel
	e.HasCancel = false // Отказ процедуры не обрывает сценарий
	defer func() { e.HasCancel = saved }()
	vals := make([]base.Value, len(ast.Params))
	for i := range vals {
		vals[i] = base.U
	}
	var ret base.Value
	ret, st, _ = e.RunChain(e.FormCtx, key, vals, st, true)
	if head := py.Lower(py.LStrip(p.Text)); e.Trace != nil && (strings.HasPrefix(head, "функция") ||
		strings.HasPrefix(head, "function")) {
		e.extReturn(ret, st)
	}
	return st, true
}
