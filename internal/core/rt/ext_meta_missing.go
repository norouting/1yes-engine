// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Обращение к тому, чего в конфигурации нет: Справочники.Имя, Перечисления.Вид.Значение, ЭтотОбъект.Реквизит. 1С
// модуль компилирует (CheckConfig – только предупреждение), а на пути – исключение платформы «Поле объекта не обнаружено
// (Имя)»: путь обрывается, как у 1С. Внутри Попытка – ничего (как extNoItem). У Python такое имя – неизвестное значение,
// путь шёл дальше, отчёт молчал.

// extMgrTypes – ссылочный префикс менеджеров (base.Managers: «справочникссылка») → тип метаданных (Catalog).
var extMgrTypes = sync.OnceValue(func() map[string]string {
	out := map[string]string{}
	for names, pref := range base.Managers.All() {
		if t, ok := base.MetaColl.Get(splitNames(names)[0]); ok {
			out[pref] = t
		}
	}
	return out
})

// extMissingOn – проверка на пути включена: точный прогон с журналом, не 1Yes.Flow, не внутри Попытка.
func (e *Engine) extMissingOn(key string) bool {
	return base.Ext && e.Exact && e.Trace != nil && e.Trace.Flow == nil && e.Tries == 0 && key != "" && len(e.Stack) > 0
}

// extStale – метаданные объекта вида t (Catalog) с именем name правка ветки меняет, а прогон их не применяет (engine
// check по ветке GitLab клиента: .mdo ветки – в «Не учтено»): что в коде правки есть, а в метаданных графа нет (новый
// реквизит, объект, значение), – не ошибка, и наоборот (переименованный реквизит у отката влитой правки).
func (e *Engine) extStale(t, name string) bool {
	return e.extFacts != nil && e.extFacts.Stale[py.Lower(t+"."+name)]
}

// extMissing – исключение платформы «Поле объекта не обнаружено (Имя)» на текущей строке (имя – как в коде).
func (e *Engine) extMissing(key string) {
	text := OptStr{V: NoItem + " (" + e.extItemName(key) + ")", Ok: true}
	e.Trace.Raise(text, e.CurLine, false)
	panic(&base.Raise{What: text.V})
}

// extNoObject – менеджер pref (Справочники ...) и имя объекта key: объекта нет ни в конфигурации, ни в расширениях
// (каталог прогона). Каталога объектов нет (пуст) – без проверки. Имя вычислено (РегистрыСведений[Имя]) и объект с ним
// есть у другого вида – не исключение: это ветка разбора по виду метаданных (Если ЭтоРегистрСведений(Объект) Тогда
// РегистрыСведений[Объект.Имя] ... ИначеЕсли ЭтоРегистрНакопления ...), чьё условие исполнителю неизвестно, а у 1С
// ветка не того вида не исполняется.
func (e *Engine) extNoObject(pref, key string) {
	if !e.extMissingOn(key) || e.Catalog == nil || e.Catalog.Objects == nil || e.Catalog.Objects.Len() == 0 {
		return
	}
	t, ok := extMgrTypes()[pref]
	if !ok || e.Catalog.Objects.Has(t+"."+key) || e.extStale(t, key) {
		return
	}
	if e.extByName {
		for _, other := range extMgrTypes() {
			if e.Catalog.Objects.Has(other + "." + key) {
				return
			}
		}
	}
	e.extMissing(key)
}

// extNoEnumValue – значение key перечисления typ («перечислениессылка.вид»): у перечисления (конфигурация и расширения)
// его нет. Перечисления нет в каталоге или значений не знаем – без проверки.
func (e *Engine) extNoEnumValue(typ, key string) {
	if !e.extMissingOn(key) || e.Catalog == nil || e.Catalog.Objects == nil {
		return
	}
	name, ok := e.Catalog.Objects.Get("Enum." + strings.TrimPrefix(typ, "перечислениессылка."))
	if !ok || e.extStale("Enum", name) {
		return
	}
	vals := e.EnumList(name)
	for _, x := range vals {
		if py.Lower(x[0]) == key {
			return
		}
	}
	if len(vals) > 0 {
		e.extMissing(key)
	}
}

// extNoAttr – ЭтотОбъект.key в модуле объекта или набора записей: не реквизит, не табличная часть, не общий реквизит
// (extObjNames) и не свойство или метод объекта у платформы (extObjSpecs). Имён объекта не знаем – без проверки.
func (e *Engine) extNoAttr(key string) {
	if !e.extMissingOn(key) {
		return
	}
	ctx := e.Stack[len(e.Stack)-1].Ctx
	if ctx == nil || ctx.Kind != "object" && ctx.Kind != "recordset" || e.extStale(ctx.Type, ctx.Obj) {
		return
	}
	s, ok := extObjSpecOf(ctx)
	if own := e.extObjNames(ctx); ok && own != nil && !own.Has(key) && !s.props[key] && !s.calls[key] {
		e.extMissing(key)
	}
}
