// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; список – conform/EXT.md) Табличные части связанных документов из данных базы.
package rt

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
)

// extBaseLinkedRefs – известные ссылки положительного отбора ГДЕ. Остальные условия проверяет сам запрос.
func (e *Engine) extBaseLinkedRefs(s QSrc, part QPart, params *py.Dict[string, base.Value], st *base.State) ([]base.Value, bool) {
	single := len(base.QFlat(part.From)) == 1
	for _, cond := range base.QConj(part.Where) {
		field, expr := base.QOwn(cond, s.Alias, single)
		if field == "ссылка" || field == "ref" {
			if param, ok := qParOf(expr); ok {
				return []base.Value{qParam(params, param)}, true
			}
		}
		if values, known := e.extRefSubquery(cond, s.Alias, params, st); known {
			return values, true
		}
	}
	return nil, false
}

// extBaseLinkedRows читает табличную часть только по полному списку владельцев из отбора.
// Пустой переданный массив – известное отсутствие строк; ненайденная часть требует дочитать объект.
func (e *Engine) extBaseLinkedRows(s QSrc, part QPart, params *py.Dict[string, base.Value], st *base.State) *qRows {
	sm := s.Meta
	if sm.Kind != "Document" || sm.Sub == "" || sm.Args || part == nil {
		return nil
	}
	values, known := e.extBaseLinkedRefs(s, part, params, st)
	if !known {
		return nil
	}
	refType := qKindRef(sm.Kind) + "." + py.Lower(sm.Name)
	proper := e.MetaProper(sm.Kind, py.Lower(sm.Name), sm.Name)
	m := e.extMetaOf(sm.Kind, proper)
	if m == nil {
		return nil
	}
	var ts *meta.TS
	for name, part := range m.TS.All() {
		if py.Lower(name) == py.Lower(sm.Sub) {
			ts = part
			break
		}
	}
	if ts == nil {
		return nil
	}
	out := &qRows{Cols: [][2]string{{"ссылка", "Ссылка"}, {"номерстроки", "НомерСтроки"}}}
	prefix := qObjName(sm.Kind, qMetaName(m, proper)) + "." + sm.Sub + "."
	cols := []extBaseCol{{"номерстроки", []string{"xs:decimal"}, prefix + "НомерСтроки"}}
	for name, attr := range ts.Cols.All() {
		low := py.Lower(name)
		out.Cols = append(out.Cols, [2]string{low, name})
		var types []string
		if attr != nil {
			types = attr.Types
		}
		cols = append(cols, extBaseCol{low, types, prefix + name})
	}

	seen := map[string]bool{}
	missing := false
	for _, value := range values {
		ref, ok := value.(*base.Ref)
		if !ok || ref.Kind != "filled" || ref.Type != refType || ref.Name == "" || ref.Name == e.extRows.own {
			return nil
		}
		if seen[ref.Name] {
			continue
		}
		seen[ref.Name] = true
		obj := e.extBaseObj(ref)
		if obj == nil {
			missing = true
			continue
		}
		rows, ok := dictGet(obj, py.Lower(sm.Sub)).([]any)
		if !ok {
			e.extBaseAskObj(ref)
			missing = true
			continue
		}
		for _, item := range rows {
			raw, ok := item.(*Dict)
			if !ok {
				return nil
			}
			normalized := NewDict()
			for key, value := range raw.All() {
				normalized.Set(py.Lower(key), value)
			}
			row := e.extBaseRow(normalized, cols, ref)
			out.Rows = append(out.Rows, row)
		}
	}
	if missing {
		return nil
	}
	return out
}
