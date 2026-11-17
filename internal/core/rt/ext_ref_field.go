// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; список – conform/EXT.md)
package rt

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// Поле через ссылку: «Объект.Контрагент.НетПоля», где Контрагент – реквизит ссылочного типа, а поля НетПоля нет у
// объекта ни одного из его типов (реквизиты, табличные части, общие реквизиты, стандартные реквизиты и свойства
// платформы), – у 1С исключение платформы «Поле объекта не обнаружено (НетПоля)»: что лежит в реквизите, решают его
// типы в метаданных, а не данные (пустая ссылка – тоже). Модуль компилируется (позднее связывание), проверка
// конфигурации молчит: так ломается код после переименования или удаления реквизита у другого объекта. Пути – как у
// extPrimMember и дальше по ссылкам («Объект.Договор.Контрагент.ИНН» – по метаданным Договоры, если тип Договор один).
// Тип, чьих метаданных не знаем (нет в каталоге, нет ответа Object), перечисление, бизнес-процесс, задача, ЛюбаяСсылка,
// определяемый тип – без проверки. Так же – поле самого основного реквизита формы объекта («Объект.НетПоля»,
// extNoMainField): ЭтотОбъект.НетПоля модуля объекта – extNoAttr. Внутри Попытка – ничего.

// extRefObj – объект ссылочного типа: его поля (ObjNames и свойства платформы extObjSpecs; nil – не знаем) и реквизиты
// простого и ссылочного типа (extMetaAttrs).
type extRefObj struct {
	names *py.Dict[string, bool]
	attrs map[string]extAttr
}

// extRefObj – объект типа n («справочникссылка.имя», base.Td); nil – метаданных не знаем.
func (e *Engine) extRefObj(n string) *extRefObj {
	head, obj, _ := strings.Cut(n, ".")
	t, ok := extMgrTypes()[head]
	if !ok {
		return nil
	}
	return e.extObjFields(t, obj)
}

// extObjFields – объект вида метаданных t («Catalog») с именем low (нижний регистр) по каталогу прогона; nil – метаданных
// не знаем или правка ветки их меняет (extStale).
func (e *Engine) extObjFields(t, low string) *extRefObj {
	key := t + "." + low
	if e.extStale(t, low) {
		return nil
	}
	if got, ok := e.extRefObjs[key]; ok {
		return got
	}
	var out *extRefObj
	if e.Catalog != nil && e.Catalog.Objects != nil {
		if name, ok := e.Catalog.Objects.Get(key); ok {
			ctx := &base.ModuleCtx{Kind: "object", Type: t, Obj: name}
			s, ok := extObjSpecOf(ctx)
			if m, read := e.extObjMeta(ctx); ok && read && m != nil {
				if names := ObjNames(ctx, m, e.Catalog.Attrs, nil); names != nil {
					for p := range s.props {
						names.Set(p, true)
					}
					out = &extRefObj{names, extMetaAttrs(m)}
				}
			}
		}
	}
	if e.extRefObjs == nil {
		e.extRefObjs = map[string]*extRefObj{}
	}
	e.extRefObjs[key] = out
	return out
}

// extNoMainField – свойство name (как в коде) основного реквизита формы объекта («Объект.НетПоля»): у объекта формы нет
// ни реквизита, ни табличной части, ни общего реквизита, ни свойства платформы – исключение «Поле объекта не
// обнаружено». Метаданных объекта не знаем – без проверки.
func (e *Engine) extNoMainField(name string) {
	if !e.extFormObj() {
		return
	}
	if o := e.extObjFields(e.Meta.Meta.Kind, py.Lower(e.Meta.Meta.Name)); o != nil && !o.names.Has(py.Lower(name)) {
		e.extRaise(NoItem + " (" + name + ")")
	}
}

// extRefAttr – реквизит key объекта по ссылке с типами types: только у единственного ссылочного типа (у составного
// реквизит с этим именем у разных типов разный); иначе нулевой.
func (e *Engine) extRefAttr(types []string, key string) extAttr {
	td, ok := base.Td(types).(*base.TypeDesc)
	if !ok || len(td.Names) != 1 {
		return extAttr{}
	}
	if o := e.extRefObj(td.Names[0]); o != nil {
		return o.attrs[key]
	}
	return extAttr{}
}

// extNoRefField – свойство name (как в коде) реквизита ссылочного типа с типами types: поля нет у объекта ни одного
// ссылочного типа – исключение «Поле объекта не обнаружено». Простые типы составного пропускаются (у их значений
// свойств нет вовсе – тоже исключение, другое); метаданные хоть одного типа неизвестны – без проверки.
func (e *Engine) extNoRefField(types []string, name string) {
	td, ok := base.Td(types).(*base.TypeDesc)
	if !ok {
		return
	}
	key, seen := py.Lower(name), false
	for _, n := range td.Names {
		if !strings.Contains(n, ".") {
			continue
		}
		o := e.extRefObj(n)
		if o == nil || o.names.Has(key) {
			return
		}
		seen = true
	}
	if seen {
		e.extRaise(NoItem + " (" + name + ")")
	}
}
