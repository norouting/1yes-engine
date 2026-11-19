// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) ERP отбирает проводимый документ через временный список ссылок.
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// extOwnSubquery – положительный отбор по списку, содержащему только ссылку проводимого документа.
// Не читаем метаданные и вложенные запросы: доказательство берётся из уже вычисленной временной таблицы,
// без повторного входа в распознавание своего документа. Неизвестный или смешанный список – не доказательство.
func (e *Engine) extOwnSubquery(c base.Tuple, alias string, ref *base.Ref, params *py.Dict[string, base.Value], st *base.State) bool {
	if mvKind(c) == "and" {
		for _, x := range c[1:] {
			if t, ok := x.(base.Tuple); ok && e.extOwnSubquery(t, alias, ref, params, st) {
				return true
			}
		}
		return false
	}
	vals, known := e.extRefSubquery(c, alias, params, st)
	if !known || len(vals) == 0 {
		return false
	}
	for _, v := range vals {
		if !base.Is(v, ref) {
			return false
		}
	}
	return true
}

// extRefSubquery – ссылки из положительного отбора по уже вычисленной временной таблице.
func (e *Engine) extRefSubquery(c base.Tuple, alias string, params *py.Dict[string, base.Value], st *base.State) ([]base.Value, bool) {
	if mvKind(c) != "insub" || len(c) != 4 || truthy(c[3]) {
		return nil, false
	}
	left, ok := c[1].(base.Tuple)
	if !ok {
		return nil, false
	}
	fields := base.Tuple{left}
	isTuple := mvKind(left) == "tuple"
	if isTuple {
		fields = left[1].(base.Tuple)
	}
	refCol := -1
	for i, value := range fields {
		field, cast := base.QField(value, alias, false)
		if cast == nil && (field == "ссылка" || field == "ref") {
			refCol = i
			break
		}
	}
	if refCol < 0 {
		return nil, false
	}
	sub, ok := c[2].(*base.QQuery)
	if !ok || len(sub.Parts) != 1 {
		return nil, false
	}
	p := sub.Parts[0]
	if len(p.From) != 1 || p.From[0].Kind != "temp" || len(p.Cols) != len(fields) ||
		len(p.Where) != 0 || len(p.Group) != 0 || len(p.Having) != 0 {
		return nil, false
	}
	// Только проекция полей: выражение само может содержать подзапрос.
	for _, col := range p.Cols {
		if len(col) != 3 || col[0] != "col" || mvKind(col[2]) != "path" {
			return nil, false
		}
	}
	temp, _ := e.QRows.Get(p.From[0].Name)
	if temp == nil || temp.Partial {
		return nil, false
	}
	env := py.NewDict[string, any]()
	if !isTuple {
		return e.qSubVals(sub, env, nil, params, st)
	}
	rows, known := e.qSubRows(sub, env, nil, params, st)
	if !known {
		return nil, false
	}
	refs := make([]base.Value, 0, len(rows))
	for _, row := range rows {
		if len(row) != len(fields) {
			return nil, false
		}
		refs = append(refs, row[refCol])
	}
	return refs, true
}
