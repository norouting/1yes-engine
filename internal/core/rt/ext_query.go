// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Запросы сверх оракула (только Go, base.Ext; список – conform/EXT.md): пакет по одному запросу через СхемаЗапроса и
// обход временных таблиц менеджера – как расчёт себестоимости ERP исполняет пакеты с замером
// (РасчетСебестоимостиПрикладныеАлгоритмы.ВыполнитьЗапросСЗамеромДляПротокола).
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	reExtAppend = pyre.MustCompile(`(?i)(?<![\wЁё])(?:ДОБАВИТЬ|INSERT)\s+([^\W\d][\wЁё]*)`, 0)
	reExtDrop   = pyre.MustCompile(`(?i)(?:УНИЧТОЖИТЬ|DROP)\s+([^\W\d][\wЁё]*)`, 0)
)

// extQsProps – запрос пакета схемы (QsStmt) после УстановитьТекстЗапроса: ТаблицаДляДобавления у запроса выбора
// («ДОБАВИТЬ Имя» – имя, иначе ""), ИмяТаблицы у запроса уничтожения – как у платформы; без них код, который делит
// пакет по типу запроса, ветвится по неизвестному.
func extQsProps(q *base.Coll) {
	p := q.B.P()
	text, _ := dcrGet(p, "\x00text", base.U).(string)
	switch q.Kind {
	case "p:qsq":
		name := ""
		if m := reExtAppend.Search(dcs.Mask(text)); m != nil {
			name = m.Group(1)
		}
		p.Set("таблицадлядобавления", base.E("ТаблицаДляДобавления", name))
	case "p:qsdrop":
		if m := reExtDrop.Search(text); m != nil {
			p.Set("имятаблицы", base.E("ИмяТаблицы", m.Group(1)))
		}
	}
}

// extQsText – ЗапросВыбораСхемыЗапроса.ПолучитьТекстЗапроса() (и запроса уничтожения): текст этого запроса пакета –
// как его часть в СхемаЗапроса.ПолучитьТекстЗапроса (dcvQsText), с правками кода.
func (e *Engine) extQsText(q *base.Coll, st *base.State) base.Value {
	return e.dcvQsText(e.Rt().Plist("qsq", []base.Value{q}, false, false), st)
}

// extTempTables – Для Каждого ВременнаяТаблица Из МенеджерВременныхТаблиц.Таблицы: временные таблицы менеджера, когда
// все известны (как Таблицы.Количество).
func (e *Engine) extTempTables(tables *base.Coll, st *base.State) ([]base.Value, bool) {
	mgr := mvItem(mvProps(st.R(tables)), "\x00mgr")
	var temps *py.Dict[string, *QKnown]
	var lost *Set[string]
	if mvProps(mvR(st, mgr)).Has("\x00global") {
		temps = e.QRows.Copy()
		lost = NewSet[string]()
		if e.qLost != nil {
			lost = e.qLost.Copy()
		}
	} else {
		temps, lost = mgrState(mgr, st)
	}
	if lost == nil || lost.Len() > 0 {
		return nil, false
	}
	out := []base.Value{}
	for k, known := range temps.All() {
		name := k
		if n, ok := e.extTemps[k]; ok {
			name = n
		}
		out = append(out, e.extTempTable(name, known))
	}
	return out, true
}

// extTempTable – таблица менеджера и колонки результата, включая пустую таблицу.
func (e *Engine) extTempTable(name string, known *QKnown) *base.Coll {
	rt := e.Rt()
	cols := []base.Value{}
	if known != nil {
		for _, raw := range known.Cols {
			col := raw.(base.Tuple)
			name := col[1].(string)
			cols = append(cols, rt.Pobj("tempcol", []base.NV{{N: "Имя", V: name}}, false))
		}
	}
	return rt.Pobj("temptable", []base.NV{{N: "ПолноеИмя", V: name},
		{N: "Колонки", V: rt.Plist("tempcol", cols, known == nil, false)}}, false)
}

// extTempNamed – временная таблица into, которую поместил пакет: ПолноеИмя у обхода Таблицы – как в запросе
// (ГлобальныеВременныеТаблицы.Найти(ВременнаяТаблица.ПолноеИмя) в ERP сравнивает строки с учётом регистра: имя в
// нижнем регистре не находилось, и таблица уничтожалась).
func (e *Engine) extTempNamed(into string) {
	if e.extTemps == nil {
		e.extTemps = map[string]string{}
	}
	e.extTemps[py.Lower(into)] = into
}
