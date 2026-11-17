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
	"github.com/1yes-pro/engine/internal/core/bsl"
)

// Процедуры платформы, действие которых видит пользователь, а исполнитель не исполняет: оповещение других форм
// (Оповестить – их ОбработкаОповещения, ОповеститьОбИзменении – обновление списков), выбор значения в форме-владельце
// (ОповеститьОВыборе – форма закрывается, значение уходит в поле), открытие формы значения, закрытие формы кодом
// (Закрыть(), ЭтаФорма.Закрыть() – из calls.go), обновление списка формы (Элементы.Список.Обновить() – перечитать
// строки из базы, и у другой формы: Форма.Элементы.Список.Обновить(); calls.go). У порта в журнале этапов
// из них только ОткрытьФорму (open_form), и разница прогонов её не сравнивает. Правка, которая убрала или добавила
// такой вызов, меняет поведение формы для пользователя, а отчёт был «без изменений». Здесь – событие ExtActionEvent
// журнала: что за действие и для Оповестить – имя события (строкой; иначе неизвестно). Так же – процедуры платформы,
// действие которых – на весь сеанс, а исполнитель его не моделирует: сброс кеша повторно используемых значений (общие
// модули с повторным использованием прочитают базу заново), обновление интерфейса, привилегированный режим (с
// значением: без него код упирается в права пользователя). Значение, которое действие передаёт (параметр оповещения,
// выбранное значение, что обновить или открыть), – тоже в событии: правка, которая передаёт другое, меняет то, что
// получит другая форма (Оповестить("Обновить", Объект.Ссылка) → Объект.Флаг – бенч мутантов 06.11, набор 23:059).
// И значение, с которым форма закрывается («Закрыть(Результат)» – его получает обработчик оповещения вызвавшей формы):
// без него правка результата («ТекущийПодписант = НайденныеСтроки[0].Подписант» убрано из ветки) шла «без изменений»
// (бенч мутантов 09.11, наборы 80:048, 201:023). Структура – с полями: «Структура (Ключ = значение, ...)».

// ExtActionEvent – вид события журнала этапов: действие платформы, которое видит пользователь.
const ExtActionEvent = "ext_action"

var extActions = map[string]string{"оповестить": "Оповестить", "notify": "Оповестить",
	"оповеститьобизменении": "ОповеститьОбИзменении", "notifychanged": "ОповеститьОбИзменении",
	"оповеститьовыборе": "ОповеститьОВыборе", "notifychoice": "ОповеститьОВыборе",
	"открытьзначение": "ОткрытьЗначение", "openvalue": "ОткрытьЗначение",
	"показатьзначение": "ПоказатьЗначение", "showvalue": "ПоказатьЗначение", "закрыть": "Закрыть форму",
	"close": "Закрыть форму",
	"обновитьповторноиспользуемыезначения": "ОбновитьПовторноИспользуемыеЗначения",
	"refreshreusablevalues": "ОбновитьПовторноИспользуемыеЗначения",
	"обновитьинтерфейс":     "ОбновитьИнтерфейс", "refreshinterface": "ОбновитьИнтерфейс",
	"установитьпривилегированныйрежим": "УстановитьПривилегированныйРежим",
	"setprivilegedmode": "УстановитьПривилегированныйРежим"}

// extActionArg – номер аргумента со значением, которое действие передаёт другой форме.
var extActionArg = map[string]int{"Оповестить": 1, "ОповеститьОбИзменении": 0, "ОповеститьОВыборе": 0,
	"ОткрытьЗначение": 0, "ПоказатьЗначение": 1}

// extAction – вызов процедуры платформы key со значениями vals: действие – в журнал.
func (e *Engine) extAction(key string, vals []base.Value) {
	how, ok := extActions[key]
	if !ok {
		return
	}
	var what any
	if how == "Оповестить" && len(vals) > 0 {
		if s, ok := vals[0].(string); ok {
			what = s
		}
	}
	if how == "УстановитьПривилегированныйРежим" && len(vals) > 0 {
		what = e.Trace.Value(vals[0])
	}
	d := NewDict("how", how, "what", what)
	if i, ok := extActionArg[how]; ok && i < len(vals) && vals[i] != nil && vals[i] != base.U {
		d.Set("arg", extActionText(e, vals[i])) // Неопределено – как без значения, неизвестное – не сравнить
	}
	e.Trace.event(ExtActionEvent, e.CurLine, d, nil)
}

// extActionText – значение аргумента действия словами (ValueText); ссылка с представлением не строкой – «заполнено».
func extActionText(e *Engine, v base.Value) string {
	if r, ok := v.(*base.Ref); ok && r.Kind != "empty" && r.Kind != "enum" && r.Kind != "predef" && r.Pres != nil {
		if _, isStr := r.Pres.(string); !isStr {
			return "заполнено"
		}
	}
	return e.Trace.Value(v)
}

// extCloseArg – (Закрыть) значение, с которым форма закрывается, – к событию действия, которое только что записал
// extAction: словами, структура – с полями («Структура (Ключ = значение, ...)»; Неопределено и неизвестное – не
// сравнить, как у extAction).
func (e *Engine) extCloseArg(vals []base.Value, st *base.State) {
	if e.Trace == nil || len(e.Trace.Events) == 0 || len(vals) == 0 || vals[0] == nil || vals[0] == base.U {
		return
	}
	if ev := e.Trace.Events[len(e.Trace.Events)-1]; ev.Kind == ExtActionEvent {
		ev.Data.Set("arg", extResultText(e, vals[0], st, extParamsDepth))
	}
}

// extResultText – значение v словами (extActionText), структура – с полями до depth уровней.
func extResultText(e *Engine, v base.Value, st *base.State, depth int) string {
	c, ok := v.(*base.Coll)
	if !ok || c.Kind != "struct" && c.Kind != "fstruct" || depth == 0 {
		if v == base.U {
			return "неизвестно"
		}
		return extActionText(e, v)
	}
	d := st.R(c).P()
	if d == nil {
		return e.Trace.Value(v)
	}
	var parts []string
	for _, k := range d.Keys() {
		x, _ := d.Get(k)
		if strings.HasPrefix(k, "\x00") || x.Implicit {
			continue
		}
		name := x.Name
		if name == "" {
			name = k
		}
		parts = append(parts, name+" = "+extResultText(e, x.V, st, depth-1))
	}
	return e.Trace.Value(v) + " (" + strings.Join(parts, ", ") + ")"
}

// extItemAction – метод key элемента формы k (ключ – имя в нижнем регистре), действие которого видит пользователь
// (Обновить): в журнал, с именем элемента, как в Form.xml.
func (e *Engine) extItemAction(k, key string) {
	if key != "обновить" && key != "refresh" || e.Trace == nil {
		return
	}
	name := k
	if e.Form != nil && e.Form.Items != nil {
		if it, ok := e.Form.Items.Get(k); ok {
			name = it.Name
		}
	}
	e.Trace.event(ExtActionEvent, e.CurLine, NewDict("how", "Обновить "+name, "what", nil), nil)
}

// extOtherRefresh – вызов x.Обновить() у «<форма>.Элементы.<Имя>», которое не элемент своей формы (другая форма –
// значение неизвестно): действие – в журнал с именем элемента, как в коде.
func (e *Engine) extOtherRefresh(x *bsl.M, obj base.Value) {
	if x.Key != "обновить" && x.Key != "refresh" || e.Trace == nil {
		return
	}
	if _, ok := obj.(*base.Item); ok {
		return // свой элемент – method0
	}
	if m, ok := x.X.(*bsl.M); ok {
		if p, ok := m.X.(*bsl.M); ok && (p.Key == "элементы" || p.Key == "items") {
			e.Trace.event(ExtActionEvent, e.CurLine, NewDict("how", "Обновить "+m.Name, "what", nil), nil)
		}
	}
}

// extOpenParams – (ОткрытьФорму) параметры формы v – к событию open_form, которое только что записал TracePlatform.
func (e *Engine) extOpenParams(v base.Value, st *base.State) {
	if e.Trace == nil || len(e.Trace.Events) == 0 {
		return
	}
	ev := e.Trace.Events[len(e.Trace.Events)-1]
	if p := extParamsText(v, st); ev.Kind == "open_form" && p != "" {
		ev.Data.Set("params", p)
	}
}

// extGetForm – ПолучитьФорму(Имя, Параметры): действие «ПолучитьФорму» с именем и параметрами формы (форму затем
// открывают её методом Открыть(), исполнитель его не видит).
func (e *Engine) extGetForm(vals []base.Value, st *base.State) {
	var name, params any
	if len(vals) > 0 {
		if s, ok := vals[0].(string); ok {
			name = s
		}
	}
	if len(vals) > 1 {
		if p := extParamsText(vals[1], st); p != "" {
			params = p
		}
	}
	e.Trace.event(ExtActionEvent, e.CurLine, NewDict("how", "ПолучитьФорму", "form", name, "params", params), nil)
}

// extParamsText – параметры формы v (структура) текстом «Ключ = значение, ...» (значение – строка, булево, целое;
// вложенная структура – её ключи в скобках: «Настройки (Ключ1, Ключ2)», до extParamsDepth уровней; иное – только ключ):
// форма открывается с другими параметрами (КлючВарианта, РежимВыбора, ключ настроек, который форма читает) – другое
// поведение для пользователя; не структура или пустая – "".
func extParamsText(v base.Value, st *base.State) string {
	return extParamsText0(v, st, extParamsDepth)
}

// extParamsDepth – уровней вложенных структур в тексте параметров формы.
const extParamsDepth = 3

func extParamsText0(v base.Value, st *base.State, depth int) string {
	c, ok := v.(*base.Coll)
	if !ok || c.Kind != "struct" && c.Kind != "fstruct" || depth == 0 {
		return ""
	}
	d := st.R(c).P()
	if d == nil {
		return ""
	}
	var parts []string
	for _, k := range d.Keys() {
		x, _ := d.Get(k)
		if strings.HasPrefix(k, "\x00") {
			continue
		}
		name := x.Name
		if name == "" {
			name = k
		}
		switch y := x.V.(type) {
		case string:
			name += ` = "` + y + `"`
		case bool:
			name += " = " + map[bool]string{true: "Истина", false: "Ложь"}[y]
		case int64:
			name += " = " + strconv.FormatInt(y, 10)
		case *base.Coll:
			if in := extParamsText0(y, st, depth-1); in != "" {
				name += " (" + in + ")"
			}
		}
		parts = append(parts, name)
	}
	return strings.Join(parts, ", ")
}

// Параметры диалога, которые видит пользователь, кроме текста (он – в сообщении): кнопки, таймаут, кнопка по
// умолчанию, заголовок и кнопка таймаута вопроса (ПоказатьВопрос), таймаут и заголовок предупреждения. У порта
// сообщение – только текст, и правка, после которой вопрос закрывается сам через секунду (таймаут 0 → 1) или
// предлагает другие кнопки, была «без изменений» (бенч мутантов 07.11, набор 30:008). Здесь они – в событии сообщения
// («dialog»): таймаут 0 – как не передан; системное перечисление кнопок и ответа, которого ядро не знает
// («РежимДиалогаВопрос.ДаНет» вне механики платформы), – именем из кода; другое неизвестное – не сравнить, его нет.

// extDialogArgs – процедура (как в Messages) → номера аргументов диалога и подписи.
var extDialogArgs = map[string][]struct {
	i    int
	name string
}{"ПоказатьВопрос": {{2, "кнопки"}, {3, "таймаут"}, {4, "по умолчанию"}, {5, "заголовок"}, {6, "кнопка таймаута"}},
	"ПоказатьПредупреждение": {{2, "таймаут"}, {3, "заголовок"}}, "Предупреждение": {{1, "таймаут"}, {2, "заголовок"}}}

// extDialogEnums – системные перечисления параметров диалога (кнопки, ответ по умолчанию и по таймауту).
var extDialogEnums = map[string]bool{"режимдиалогавопрос": true, "questiondialogmode": true,
	"кодвозвратадиалога": true, "dialogreturncode": true}

// extDialog – параметры диалога процедуры платформы key (аргументы a) со значениями vals – в событие сообщения n
// журнала этапов (только что записанное).
func (e *Engine) extDialog(n int, key string, a []bsl.Expr, vals []base.Value, st *base.State) {
	args := extDialogArgs[Messages[key]]
	if len(args) == 0 || n >= len(e.Trace.Events) || e.Trace.Events[n].Kind != "message" {
		return
	}
	var parts []string
	for _, x := range args {
		if x.i >= len(vals) {
			break
		}
		v := vals[x.i]
		if v == base.U && x.i < len(a) {
			if m, ok := a[x.i].(*bsl.M); ok {
				if r, ok := m.X.(*bsl.N); ok && extDialogEnums[r.Key] {
					parts = append(parts, x.name+" "+m.Name)
				}
			}
			continue
		}
		if v == nil || v == base.U || v == base.Missing || v == "" || x.name == "таймаут" && base.IsNumber(v) &&
			base.IsZero(v) {
			continue
		}
		s, ok := e.extChoiceText(v, st)
		if !ok {
			s = e.Trace.Value(v)
		}
		parts = append(parts, x.name+" "+s)
	}
	if len(parts) > 0 {
		e.Trace.Events[n].Data.Set("dialog", strings.Join(parts, ", "))
	}
}
