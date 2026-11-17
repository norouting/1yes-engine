// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import "github.com/1yes-pro/engine/internal/core/base"

// Итог открытия формы у порта знает свойства элементов, которые видит пользователь при открытии (видимость,
// доступность, только просмотр, заголовок, страница ...). Код ставит элементам и другие: РежимПароля, Подсказка,
// ОтображениеКнопки, Ширина, ПропускатьПриВводе ... – правка, которая убрала такую строку или её вызов, меняет то, что
// видит пользователь, а разница прогонов её не видела. Здесь – простые значения (булево, строка, число, системное
// перечисление) остальных свойств, которые поставил код, отдельной частью итога (ExtPropsPart): элемент → свойство →
// значение (невычисленное – неизвестно; «Нет» системного перечисления – с его именем). Цвет, шрифт и картинка – по
// имени элемента стиля (ЦветаСтиля, WebЦвета, ШрифтыСтиля, БиблиотекаКартинок), созданные конструктором – «Новый Цвет»
// («Если Отбор Тогда ЦветТекста = Новый Цвет Иначе ЦветТекста = ЦветаСтиля.ЦветНедоступногоТекста» с обращённым
// условием было «без изменений» – бенч мутантов 06.11, набор 26:000; аргументы конструктора не различаются). Прочие
// объекты (ТекущиеДанные ...) – нет: их значение текстом не сравнить. Свойство, известное порту (заголовок, доступность,
// только просмотр, свернута, текущая страница), с невычисленным значением (строка с константой базы, страница по
// неизвестной ветке) у порта – как не поставлено: здесь – тоже «неизвестно».

// ExtPropsPart – часть итога открытия формы со свойствами элементов сверх известных порту.
const ExtPropsPart = "ext_props"

// extUndrawn – имя элемента key, которого нет в дереве формы, но свойства которого видит пользователь: создан кодом с
// известным именем и есть на этом пути, но не нарисован (Tree: родитель, вид или место неизвестны – библиотека добавила
// его в группу, которую получила параметром), или код обратился к нему по имени, а создан он мог быть с неизвестным
// именем (extUnnamedMaybe). У порта итог открытия брал свойства только нарисованных: «Элементы.Кнопка.Видимость =
// Ложь» у кнопки, которую добавил общий модуль, правка обращала в «Истина» – «без изменений» (бенч мутантов 30:033).
func (e *Engine) extUndrawn(key string, st *base.State) (string, bool) {
	if !base.Ext {
		return "", false
	}
	if s, ok := itemsGet(itemsProps(st, key), "\x00name", nil).(string); ok {
		return s, e.Exists(key, st) == true
	}
	s, ok := e.extNames[key]
	return s, ok && e.extUnnamedMaybe(key, st)
}

// extPropCtor – значение свойства, созданное конструктором (без имени элемента стиля), по виду.
var extPropCtor = map[string]string{"цвет": "Новый Цвет", "шрифт": "Новый Шрифт"}

// extPropTitle – как код написал свойство элемента (подпись в отчёте): первое написание.
func (e *Engine) extPropTitle(low, text string) {
	if e.extPropTitles == nil {
		e.extPropTitles = map[string]string{}
	}
	if _, ok := e.extPropTitles[low]; !ok && text != "" {
		e.extPropTitles[low] = text
	}
}

// extItemProp – свойство p («p:имя») элемента name (it – элемент Form.xml, nil – добавлен кодом) со значением v в
// часть ext (создаёт её); не простое значение и то же, что в Form.xml, – мимо (код поставил то, что и так было).
func (e *Engine) extItemProp(ext *Dict, it *base.FormItem, name, p string, v base.Value) *Dict {
	if len(p) < 2 || p[:2] != "p:" || it != nil && e.sh.Rt.Jv(v, e.XmlProp(it, p[2:])) != base.U {
		return ext
	}
	var out any
	switch x := v.(type) {
	case bool, string, int64, float64:
		out = x
	case *base.SysVal:
		if out = x.Name; x.Name == "нет" {
			// «ОтображениеОбычнойГруппы.Нет»: разница пишет «нет» и у свойства, которого код не ставил, – убранное
			// присваивание было неотличимо (бенч мутантов 9:005)
			out = x.Enum + "." + x.Name
		}
	case *base.Opaque:
		if out = x.Text; x.Text == "" {
			c, ok := extPropCtor[x.Kind]
			if !ok {
				return ext
			}
			out = c
		}
	case *base.Some:
		out = nil // заполненное, какое – неизвестно (строка с неизвестной частью, ext_some_str.go): «неизвестно»
	default:
		if !base.Unknown(v) {
			return ext
		}
		out = nil // код поставил значение, которого исполнитель не знает: «неизвестно», а не «не поставлено»
	}
	title := p[2:]
	if t, ok := e.extPropTitles[title]; ok {
		title = t
	}
	if ext == nil {
		ext = NewDict()
	}
	el, _ := ext.Get(name)
	d, ok := el.(*Dict)
	if !ok {
		d = NewDict()
		ext.Set(name, d)
	}
	d.Set(title, out)
	return ext
}
