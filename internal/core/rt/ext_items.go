// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strings"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// NoItem – ошибка платформы: у формы нет элемента, к которому обращается код (Элементы.Имя).
const NoItem = "Поле объекта не обнаружено"

// extNoItem – свойство или метод элемента формы Элементы.Имя, которого у формы нет ни в Form.xml, ни среди добавленных
// кодом на этом пути: ошибка платформы «Поле объекта не обнаружено (Имя)». Обращается сам модуль формы – путь
// обрывается, как у 1С; добавлен ли элемент – решают данные (Добавить в ветке с неизвестным условием) или обращается
// другой модуль (библиотека, общий модуль с формой параметром: элемент мог добавить вызов, который исполнитель не
// исполнил, – предел, рекурсия) – событие исключения «может быть», путь идёт дальше. Внутри Попытка – ничего (как
// outOfRange). У Python обращение к несуществующему элементу проходило молча: правка, которая трогает элемент,
// добавленный кодом не всегда, падала у клиента, а отчёт молчал (Клиент1, KOMM-16255). Код добавил элементы, имени
// которых исполнитель не знает (extUnnamedMaybe), – тоже «может быть».
func (e *Engine) extNoItem(key string, st *base.State) {
	if !base.Ext || !(e.Exact && e.Trace != nil) || e.Trace.Flow != nil || e.Tries != 0 || key == "" {
		return
	}
	ex := e.Exists(key, st)
	if ex == true || e.Form.ExtKnown[key] { // элемент объявляет форма правки (метаданные ветки прогон не применяет)
		return
	}
	text := OptStr{V: NoItem + " (" + e.extItemName(key) + ")", Ok: true}
	if ex == false && !e.extAutoItem(key) && !e.extUnnamedMaybe(key, st) && len(e.Stack) > 0 && e.Stack[len(e.Stack)-1].Ctx != nil &&
		e.Stack[len(e.Stack)-1].Ctx.Kind == "form" {
		e.Trace.Raise(text, e.CurLine, false)
		panic(&base.Raise{What: text.V})
	}
	e.Trace.Raise(text, e.CurLine, true)
}

// extUnnamedMaybe – элемента key нет ни в Form.xml, ни среди добавленных кодом с известным именем, но код добавлял
// элементы, имени которых исполнитель не знает (Unnamed: имя из данных – библиотека контактной информации строит имена
// кнопок из реквизитов видов КИ): у 1С любой из них мог получить имя key. Элементы.Найти(key) – неизвестно, а не
// Неопределено, обращение Элементы.Key – исключение «может быть», а не обрыв пути. У порта Найти отвечала
// «Неопределено» точно: ветка «Если Элементы.Найти(...) <> Неопределено» не исполнялась ни в одном прогоне, правка в
// ней – «без изменений» (бенч мутантов 30:033).
func (e *Engine) extUnnamedMaybe(key string, st *base.State) bool {
	return base.Ext && e.Unnamed > 0 && !e.Form.Items.Has(key) && itemsGet(itemsProps(st, key), "\x00new", nil) == nil
}

// extNamed – (base.Ext) обращение Элементы.Имя к элементу, которого нет в Form.xml: как имя написал код (итог открытия
// показывает свойства такого элемента под этим именем – ext_item_props.go).
func (e *Engine) extNamed(key, text string) {
	if !base.Ext || e.Form.Items.Has(key) || text == "" {
		return
	}
	if e.extNames == nil {
		e.extNames = map[string]string{}
	}
	if _, ok := e.extNames[key]; !ok {
		e.extNames[key] = text
	}
}

// extAutoItem – key – имя, которое платформа даёт элементу автозаполнения: кнопке и подменю командной панели формы
// («Форма» + команда: ФормаСоздать, ФормаРежимПросмотра), кнопке, контекстному меню и колонке таблицы формы (имя
// таблицы + команда или поле: СписокСоздать, КомпоновщикНастроекОтборЛевоеЗначение). В Form.xml их нет, а у 1С они
// есть, если команду показывает автозаполнение: Клиент1 обращается к ним в модулях форм без проверки (форма списка
// контрагентов – в ПриСозданииНаСервере, на каждом открытии). Путь обрывался – правка ниже такой строки была «без
// изменений» (бенч мутантов 26:000); здесь – исключение «может быть», путь идёт дальше.
func (e *Engine) extAutoItem(key string) bool {
	if rest, ok := strings.CutPrefix(key, "форма"); ok && rest != "" {
		return true
	}
	for name, it := range e.Form.Items.All() {
		if it != nil && it.Tag == "Table" && len(key) > len(name) && strings.HasPrefix(key, name) {
			return true
		}
	}
	return false
}

// extItemName – имя элемента, как его пишет код текущей строки (key – в нижнем регистре); не нашлось – key.
func (e *Engine) extItemName(key string) string {
	src, _ := e.Trace.src(e.CurLine).(string)
	low, r := py.Lower(src), []rune(src)
	if i := strings.Index(low, key); i >= 0 && utf8.RuneCountInString(low) == len(r) {
		at := utf8.RuneCountInString(low[:i])
		return string(r[at : at+utf8.RuneCountInString(key)])
	}
	return key
}
