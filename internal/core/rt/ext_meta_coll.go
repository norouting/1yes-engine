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
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Коллекции метаданных без примера мастера. У порта Метаданные.<Вид>.Содержит(Объект) и коллекции объекта метаданных
// (ТабличныеЧасти.Найти, обход Реквизиты табличной части) известны только в режиме примера (MetaItems), в режиме
// движений – неизвестно: ERP при проведении проверяет «Метаданные.Документы.Содержит(МетаДокумент)»
// (РасчетСебестоимостиПроведениеДокументов – «Не удалось определить тип документа») и берёт табличную часть серий
// (СкладыСервер.ПолучитьТЧОбъектаМетаданных – исключение «не существует табличной части»), и движения себестоимости,
// ТоварыНаСкладах, ТоварыКПоступлению шли допущением исключения (замер регресса исполнителем 16.11). Здесь – по
// каталогу конфигурации и метаданным объекта (MovMetaOf, MetaOf).

// extMetaContains – Метаданные.<Вид>.Содержит(x) (коллекция path = "#Вид"): объект метаданных этого вида из каталога –
// Истина, другого вида, не объект верхнего уровня (реквизит, коллекция) или нет в каталоге – Ложь; каталога нет, вид
// вне каталога (подсистемы, роли ...), аргумент не объект метаданных – неизвестно.
func (e *Engine) extMetaContains(path string, x base.Value) base.Value {
	sp, ok := x.(*base.Sp)
	if !ok || sp.Kind != "meta" {
		return base.U
	}
	kind := path[1:]
	if kind != "CommonModule" && !source.TypeDirs.Has(kind) {
		return base.U // подсистемы, роли ... – каталога по ним нет
	}
	parts := strings.Split(sp.Name, ".")
	if strings.Contains(sp.Name, "#") || len(parts) != 2 || parts[0] != kind {
		return false
	}
	low := py.Lower(parts[1])
	if kind == "CommonModule" {
		if proper, _ := e.Catalog.Common.Get(low); proper != "" {
			return true
		}
		if e.Catalog.Common.Len() > 0 {
			return false
		}
		return base.U
	}
	if proper, _ := e.Catalog.Objects.Get(kind + "." + low); proper != "" {
		return true
	}
	if e.Catalog.Objects.Len() > 0 {
		return false
	}
	return base.U
}

// extMetaItems – коллекция объекта метаданных (Вид.Имя#Реквизит | Ресурс | Измерение | ТабличнаяЧасть,
// Вид.Имя.ТабличнаяЧасть.Т#Реквизит) по его метаданным, как MetaItems примера; метаданных нет, другая коллекция – nil.
func (e *Engine) extMetaItems(path string) []base.Value {
	owner, sub, _ := strings.Cut(path, "#")
	parts := strings.Split(owner, ".")
	if len(parts) != 2 && !(len(parts) == 4 && parts[2] == "ТабличнаяЧасть" && sub == "Реквизит") {
		return nil
	}
	m := e.extMetaOf(parts[0], parts[1])
	if m == nil {
		return nil
	}
	if len(parts) == 4 {
		low := py.Lower(parts[3])
		for n, t := range m.TS.All() {
			if py.Lower(n) == low {
				out := []base.Value{}
				for _, c := range t.Cols.Keys() {
					out = append(out, metaRtSp(owner+"."+sub+"."+c))
				}
				return out
			}
		}
		return nil
	}
	if role, ok := metaRtRoles[sub]; ok {
		out := []base.Value{}
		for n, a := range m.Attrs.All() {
			r := a.Role
			if r == "" {
				r = "Attribute"
			}
			if r == role {
				out = append(out, metaRtSp(owner+"."+sub+"."+n))
			}
		}
		return out
	}
	if sub == "ТабличнаяЧасть" {
		out := []base.Value{}
		for _, n := range m.TS.Keys() {
			out = append(out, metaRtSp(owner+"."+sub+"."+n))
		}
		return out
	}
	return nil
}
