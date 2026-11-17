// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/flows"
	"github.com/1yes-pro/engine/internal/py"
)

// Перехваты черновика, которые не применятся: неизвестная аннотация, объект не в составе, &Перед функцией; нет метода
// и тело &ИзменениеИКонтроль не как в исходнике – не здесь (проверка применимости, TestDraftApply); верные перехваты в
// раздел не попадают (кеш коммита, без сети).
func TestDraftHooks(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, text string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("_extensions_ordered.json", `[]`)
	main := "Процедура ПередЗаписью(Отказ)\r\n\tА = 1;\r\n\t\r\n\tБ = 2;\r\nКонецПроцедуры\r\n"
	write("files/src/cf/Documents/Заказ/Ext/ObjectModule.bsl", main)
	write("files/src/cf/Documents/Другой/Ext/ObjectModule.bsl", main)
	write("files/src/cf/Documents/Третий/Ext/ObjectModule.bsl", main)
	repo := source.Open("test-repo", "abc", "src/cf", dir)
	ext := "src/cfe/Расш/"
	draft := map[string]string{
		ext + "Configuration.xml": "<ChildObjects><Document>Заказ</Document><Document>Третий</Document></ChildObjects>",
		ext + "Documents/Заказ/Ext/ObjectModule.bsl": "&НаСервере\n&Вокруг(\"ПередЗаписью\")\nПроцедура Р_А(Отказ)\nКонецПроцедуры\n\n" +
			"&После(\"НетТакого\")\nПроцедура Р_Б()\nКонецПроцедуры\n\n" +
			"&После(\"ПередЗаписью\")\nПроцедура Р_В(Отказ)\nКонецПроцедуры\n\n" +
			"&ИзменениеИКонтроль(\"ПередЗаписью\")\nПроцедура Р_Г(Отказ)\n\tА = 1;\n\t\n#Вставка\n\tВ = 3;\n#КонецВставки\n\tБ = 2;\nКонецПроцедуры\n\n" +
			"&ИзменениеИКонтроль(\"ПередЗаписью\")\nПроцедура Р_Д(Отказ)\n\tА = 1;\n\n\tБ = 2;\nКонецПроцедуры\n\n" +
			"&ИзменениеИКонтроль(\"ПередЗаписью\")\nПроцедура Р_Е(Отказ)\n\tА = 1;\n#Удаление\n\t\n\tБ = 2;\n#КонецУдаления\n\tБ = 5;\nКонецПроцедуры\n\n" +
			"&Перед(\"ПередЗаписью\")\nФункция Р_К(Отказ)\nКонецФункции\n",
		ext + "Documents/Другой/Ext/ObjectModule.bsl": "&Перед(\"ПередЗаписью\")\nПроцедура Р_Ж(Отказ)\nКонецПроцедуры\n",
		// типовой модуль в черновике: перехват нового метода и копия правленого – верные
		"src/cf/Documents/Третий/Ext/ObjectModule.bsl": "Процедура ПередЗаписью(Отказ)\r\n\tА = 2;\r\nКонецПроцедуры\r\n" +
			"Процедура Новый()\r\nКонецПроцедуры\r\n",
		ext + "Documents/Третий/Ext/ObjectModule.bsl": "&После(\"Новый\")\nПроцедура Р_З()\nКонецПроцедуры\n\n" +
			"&ИзменениеИКонтроль(\"ПередЗаписью\")\nПроцедура Р_И(Отказ)\n\tА = 2;\nКонецПроцедуры\n",
	}
	files := py.NewDict[string, []byte]()
	for p, text := range draft {
		files.Set(p, []byte(text))
	}
	_, after, _, _, err := flows.Sides(repo, "", files, "черновик")
	if err != nil {
		t.Fatal(err)
	}
	got, err := draftHooks(after, draft)
	if err != nil {
		t.Fatal(err)
	}
	// пути по порядку, процедуры – по тексту модуля
	want := []string{
		"Documents/Другой/Ext/ObjectModule.bsl:", " Р_Ж: объекта нет в составе",
		"Documents/Заказ/Ext/ObjectModule.bsl:", " Р_А: аннотация &вокруг – не перехват",
		"Documents/Заказ/Ext/ObjectModule.bsl:", " Р_К: &перед(«ПередЗаписью») – функция",
	}
	if len(got) != len(want)/2 {
		t.Fatalf("перехватов %d, ждали %d:\n%s", len(got), len(want)/2, strings.Join(got, "\n"))
	}
	for i := range got {
		if !strings.HasPrefix(got[i], ext+want[2*i]) || !strings.Contains(got[i], want[2*i+1]) {
			t.Errorf("%d: %s\nждали %s...%s", i, got[i], ext+want[2*i], want[2*i+1])
		}
	}
	text := withHooks("# Заголовок\n\nИзменённых процедур 1, исполнены 0.\n\n## Что правка меняет – 0\n", got)
	if !strings.Contains(text, "исполнены 0.\n\n## Перехваты черновика не применяются – 3\n") ||
		!strings.Contains(text, "\n\n## Что правка меняет") {
		t.Errorf("раздел не на месте:\n%s", text)
	}
}

// Вставка и удаление внутри текста запроса (&ИзменениеИКонтроль): после checkExtPrep литерал цел, в нём вставленное и
// нет удалённого, номера строк те же; без неё разбор обрывает литерал на строке «#».
func TestCheckExtPrep(t *testing.T) {
	text := "\ufeff&ИзменениеИКонтроль(\"Текст\")\r\nФункция Р_Текст()\r\n\tВозврат \"ВЫБРАТЬ\r\n\t|\tТ.А\r\n" +
		"#Вставка\r\n\t|\t, Т.Новое\r\n#КонецВставки\r\n#Удаление\r\n\t|\t, Т.Старое\r\n#КонецУдаления\r\n\t|ИЗ Т КАК Т\";\r\n" +
		"КонецФункции\r\n"
	got := checkExtPrep(text)
	if strings.Count(got, "\n") != strings.Count(text, "\n") || !strings.HasPrefix(got, "\ufeff&") ||
		strings.Contains(got, "#") || strings.Contains(got, "Старое") || !strings.Contains(got, "Новое") {
		t.Fatalf("checkExtPrep:\n%q", got)
	}
	toks, err := bsl.Tokenize(got, 1)
	if err != nil {
		t.Fatal(err)
	}
	var lit string
	for _, tok := range toks {
		if tok.Kind == bsl.KStr {
			lit = tok.Text
		}
	}
	if !strings.Contains(lit, ", Т.Новое") || !strings.Contains(lit, "ИЗ Т КАК Т") {
		t.Errorf("литерал после подготовки: %q", lit)
	}
	if toks, err := bsl.Tokenize(text, 1); err == nil {
		for _, tok := range toks {
			if tok.Kind == bsl.KStr && strings.Contains(tok.Text, "Новое") {
				t.Errorf("без подготовки литерал разобран – обход не нужен: %q", tok.Text)
			}
		}
	}
}
