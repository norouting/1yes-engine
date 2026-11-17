// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package bsl

import "testing"

// NewProcAST – срез процедуры: заданный разбор не перезаписывается ленивым разбором текста (текст не разбирается и
// не экспортный), локальных переменных нет, процедура экспортная.
func TestNewProcASTPreset(t *testing.T) {
	src, err := ParseProc("Процедура П(А, Б)\n\tX = 1;\n\tY = 2;\nКонецПроцедуры", 1, false)
	if err != nil {
		t.Fatal(err)
	}
	part := &ProcAST{Params: src.Params, Body: src.Body[:1]}
	p := NewProcAST("П", nil, "Процедура П(\nэто не разбирается", 7, "o", false, part)
	if p.Key != "п" || p.Line != 7 || p.Origin != "o" {
		t.Fatalf("заголовок: %+v", p)
	}
	ast, err := p.AST()
	if err != nil || ast != part {
		t.Fatalf("AST: %v %v", ast, err)
	}
	locals, err := p.Locals()
	if err != nil || len(locals) != 0 {
		t.Fatalf("Locals: %v %v", locals, err)
	}
	if !p.Export() {
		t.Fatal("Export: false")
	}
	if q := NewProc("П", nil, "Процедура П(\nэто не разбирается", 7, "o", false); q.Export() {
		t.Fatal("NewProc: Export у неэкспортной")
	} else if _, err := q.AST(); err == nil {
		t.Fatal("NewProc: нет ошибки разбора")
	}
}
