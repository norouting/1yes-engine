// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): строки модуля для проверки компиляции (extProcLines) – py.Lower только у строк,
// которые могут быть заголовком или #Если, итог – как у Lower каждой строки.
package rt

import (
	"maps"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
)

// extScanLinesAll – extScanLines с py.Lower каждой строки (как до 07.11).
func extScanLinesAll(ctx *base.ModuleCtx) (decl map[string]bool, cond map[int]bool) {
	decl, cond = map[string]bool{}, map[int]bool{}
	for _, t := range ctx.Texts {
		head := false
		for _, line := range strings.Split(t.Text, "\n") {
			low := py.Lower(py.Strip(line))
			if head && low != "" {
				if j := strings.IndexFunc(low, func(r rune) bool { return !py.IsWord(r) }); j > 0 {
					decl[low[:j]] = true
				}
			}
			head = head && low == "" || low == "процедура" || low == "функция" || low == "procedure" || low == "function"
		}
	}
	for _, p := range ctx.Procs.Values() {
		depth := 0
		for i, line := range strings.Split(p.Text, "\n") {
			low := py.Lower(strings.TrimLeftFunc(line, py.IsSpace))
			if rest, ok := strings.CutPrefix(low, "#"); ok {
				low = "#" + strings.TrimLeft(rest, " \t")
			}
			switch {
			case strings.HasPrefix(low, "#если") || strings.HasPrefix(low, "#if"):
				depth++
			case strings.HasPrefix(low, "#конецесли") || strings.HasPrefix(low, "#endif"):
				depth = max(depth-1, 0)
			}
			if depth > 0 {
				cond[p.Line+i] = true
			}
			for _, w := range []string{"процедура", "функция", "procedure", "function"} {
				if rest, ok := strings.CutPrefix(low, w); ok && rest != "" && py.IsSpace([]rune(rest)[0]) {
					rest = strings.TrimLeftFunc(rest, py.IsSpace)
					if j := strings.IndexFunc(rest, func(r rune) bool { return !py.IsWord(r) }); j > 0 {
						decl[rest[:j]] = true
					} else if j < 0 && rest != "" {
						decl[rest] = true
					}
				}
			}
		}
	}
	return decl, cond
}

func TestExtScanLines(t *testing.T) {
	texts := []string{
		"&НаКлиенте\nПроцедура П()\n#Если ВебКлиент Тогда\nНетТакой();\n#КонецЕсли\nКонецПроцедуры\n",
		"ПРОЦЕДУРА Б()\n  # если Сервер Тогда\n\tА = 1;\n  #ENDIF\nКонецПроцедуры\n" +
			"function F() Export\n#IF Server THEN\nПерем Х;\n#EndIf\nreturn 1;\nEndFunction\n",
		"&НаКлиенте\nФункция\n\tЕщё()\nВозврат 1;\nКонецФункции\n\nФУНКЦИЯ \n\n  ИмяНиже(А)\nКонецФункции\n" +
			"Procedure\nNameBelow()\nEndProcedure\n",
		// буквы, у которых Lower меняет длину или ведёт себя особо: İ, Σ, знак Кельвина; неразрывный пробел; Ѐ..Џ
		"Процедура İмя()\n\u00a0Процедура Вложенная()\nΣ = 1;\nKфункция = 2;\nКонецПроцедуры\nЀ = 1;\nПроцедура\u00a0Х()\n" +
			"КонецПроцедуры\n#Если\n#КонецЕсли\n#КонецЕсли\nфункция\tТаб(А)\nКонецФункции\nПроцедураНеЗаголовок = 1;\n",
		"Функция Ф(А) Экспорт\n\tПока А Цикл\n\t\tФ = 1;\n\tКонецЦикла;\n\tFunctionX();\n\tProcedures = 1;\nКонецФункции\n" +
			"\xff\xfeПроцедура Битая()\nКонецПроцедуры\n",
	}
	for i, text := range texts {
		ctx := base.NewModuleCtx("common", "М", []base.ModuleText{{Text: text, Origin: "конфигурация"}}, "", false)
		decl, cond := extScanLines(ctx)
		wantDecl, wantCond := extScanLinesAll(ctx)
		if !maps.Equal(decl, wantDecl) || !maps.Equal(cond, wantCond) {
			t.Errorf("текст %d:\nимена %v, ждали %v\nстроки #Если %v, ждали %v", i, decl, wantDecl, cond, wantCond)
		}
	}
}
