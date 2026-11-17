// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package flows

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// TestExtReachEntries – своё (только Go, base.Ext): правку общего модуля вызывает процедура формы документа, её –
// команда формы (нажать), начало выбора поля и оповещение формы (событие); экспортный метод модуля обработки – общая форма через переменную обработки при открытии.
// Форма, до которой доходит больше правок, – первой; сценарий – base и форма по пути модуля.
func TestExtReachEntries(t *testing.T) {
	dir := t.TempDir()
	const (
		cpath = "src/cf/CommonModules/Печать/Ext/Module.bsl"
		fpath = "src/cf/Documents/Заказ/Forms/ФормаДокумента/Ext/Form/Module.bsl"
		opath = "src/cf/DataProcessors/Выгрузка/Ext/ObjectModule.bsl"
		gpath = "src/cf/CommonForms/Обмен/Ext/Form/Module.bsl"
	)
	cbefore := "Процедура Сформировать() Экспорт\nКонецПроцедуры\n\nПроцедура Шапка() Экспорт\nКонецПроцедуры\n"
	obefore := "Процедура Выполнить() Экспорт\nКонецПроцедуры\n"
	files := map[string]string{
		cpath: cbefore,
		fpath: "&НаСервере\nПроцедура ПечатьНаСервере()\n\tПечать.Сформировать();\n\tПечать.Шапка();\nКонецПроцедуры\n\n" +
			"&НаКлиенте\nПроцедура Печатать(Команда)\n\tПечатьНаСервере();\nКонецПроцедуры\n\n" +
			"&НаСервере\nПроцедура ПриЧтенииНаСервере(ТекущийОбъект)\n\tПечать.Шапка();\nКонецПроцедуры\n\n" +
			"&НаКлиенте\nПроцедура СуммаПриИзменении(Элемент)\n\tПечатьНаСервере();\nКонецПроцедуры\n\n" +
			"&НаКлиенте\nПроцедура КлиентНачалоВыбора(Элемент, ДанныеВыбора, СтандартнаяОбработка)\n\tПечатьНаСервере();\nКонецПроцедуры\n\n" +
			"&НаКлиенте\nПроцедура ОбработкаОповещения(ИмяСобытия, Параметр, Источник)\n\tПечатьНаСервере();\nКонецПроцедуры\n",
		"src/cf/Documents/Заказ/Forms/ФормаДокумента/Ext/Form.xml": "<Form><ChildItems><InputField name=\"Сумма\" id=\"3\">" +
			"<Events><Event name=\"OnChange\">СуммаПриИзменении</Event></Events></InputField>" +
			"<InputField name=\"Клиент\" id=\"4\"><Events><Event name=\"StartChoice\">КлиентНачалоВыбора</Event></Events>" +
			"</InputField></ChildItems><Events>" +
			"<Event name=\"OnReadAtServer\">ПриЧтенииНаСервере</Event>" +
			"<Event name=\"NotificationProcessing\">ОбработкаОповещения</Event></Events><Commands>" +
			"<Command name=\"Печать\" id=\"1\"><Action>Печатать</Action></Command>" +
			"<Command name=\"Другая\" id=\"2\"><Action>Другая</Action></Command></Commands></Form>",
		opath: obefore,
		gpath: "&НаСервере\nПроцедура ПриСозданииНаСервере(Отказ, СтандартнаяОбработка)\n" +
			"\tОбработка = Обработки.Выгрузка.Создать();\n\tОбработка.Выполнить();\nКонецПроцедуры\n",
		"src/cf/CommonForms/Обмен/Ext/Form.xml": "<Form><Events>" +
			"<Event name=\"OnCreateAtServer\">ПриСозданииНаСервере</Event></Events></Form>",
	}
	for p, text := range files {
		c := filepath.Join(dir, "files", p)
		if err := os.MkdirAll(filepath.Dir(c), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(c, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	hits := map[string][]any{
		"печать.сформировать(": {canon.O("file_path", fpath, "line", 3, "text", "\tПечать.Сформировать();")},
		"печать.шапка(": {canon.O("file_path", fpath, "line", 4, "text", "\tПечать.Шапка();"),
			canon.O("file_path", fpath, "line", 13, "text", "\tПечать.Шапка();")},
		".выполнить(": {canon.O("file_path", gpath, "line", 4, "text", "\tОбработка.Выполнить();")},
	}
	catalog := `{"common": {"печать": "Печать"}, "global": {}, "objects": {}}`
	if err := os.WriteFile(filepath.Join(dir, "_catalog.json"), []byte(catalog), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := source.Open("test-repo", "abc", "src/cf", dir)
	repo.Absent = func(string) bool { return true }
	repo.Call = func(method, url string, body any, _ time.Duration, _ int) (int, []byte, error) {
		ms := hits[py.Lower(pstr(get(body.(canon.Obj), "query")))] // поиск по коду – без учёта регистра
		if ms == nil || !strings.HasSuffix(pstr(get(body.(canon.Obj), "path_glob")), ".bsl") ||
			strings.HasPrefix(pstr(get(body.(canon.Obj), "path_glob")), "cfe") {
			ms = []any{}
		}
		return 200, canon.Encode(canon.O("matches", ms, "total", len(ms), "commit_sha", "abc")), nil
	}
	edits := py.NewDict[string, []byte]()
	edits.Set(cpath, []byte(strings.Replace(cbefore, "Экспорт\n", "Экспорт\n\tА = 1;\n", 2)))
	edits.Set(opath, []byte(strings.Replace(obefore, "Экспорт\n", "Экспорт\n\tБ = 1;\n", 1)))
	b, a, diffs, _, err := Sides(repo, "", edits, "черновик")
	if err != nil {
		t.Fatal(err)
	}
	edited, err := Edited(b, a, diffs)
	if err != nil {
		t.Fatal(err)
	}
	var unreached []Proc
	for p, ns := range edited.All() {
		for _, n := range ns {
			unreached = append(unreached, Proc{p, n})
		}
	}
	ix := newImpIx(b, a, edited, NewSearcher())
	es := ix.extFormEntries(unreached)
	if len(es) != 2 || es[0].file != fpath || es[0].edits != 2 || es[1].file != gpath || es[1].edits != 1 {
		t.Fatalf("формы: %+v", es)
	}
	for _, c := range []struct {
		e     extFormEntry
		label string
		spec  []string
	}{
		{es[0], "форма Документ.Заказ.ФормаДокумента (изменить: Сумма) (нажать: Печать) " +
			"(событие: NotificationProcessing, Клиент.StartChoice) (записанный)",
			[]string{`"base":"Документ.Заказ"`, `"form":"ФормаДокумента"`, `"existing":true`, `"write":false`,
				`"press":["Печать",":NotificationProcessing","Клиент:StartChoice"]`, `"change":[["Сумма","заполнено"]]`}},
		{es[1], "форма ОбщаяФорма.Обмен", []string{`"base":"ОбщаяФорма.Обмен"`, `"form":null`, `"existing":false`}},
	} {
		spec, label, ok := ix.extFormSpec(c.e)
		if !ok || label != c.label {
			t.Errorf("%s: %q %v", c.e.file, label, ok)
		}
		s := string(canon.Encode(spec))
		for _, w := range c.spec {
			if !strings.Contains(s, w) {
				t.Errorf("%s: нет %s в %s", c.e.file, w, s)
			}
		}
	}
}

// TestExtReachReport – своё (только Go, base.Ext): разница формы, которую исполнитель открыл сам, – пункт с местом
// «форма ...» и пояснение места; форма, которая не исполнилась с обеих сторон, – в «Не проверено».
func TestExtReachReport(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	ch := canon.O("kind", "движение", "key", []any{"РегистрСведений.Очередь", "Добавить", ""}, "a", "да", "b", "нет",
		"at", "", "service", false)
	d := canon.O("changes", []any{}, "ext_forms", []any{
		canon.O("label", "форма Документ.Заказ.ФормаДокумента (нажать: Печать)", "kind", "form", "base", "Документ.Заказ",
			"changes", []any{ch}, "error", []any{nil, nil}, "ran", []any{}),
		canon.O("label", "форма ОбщаяФорма.Обмен", "kind", "form", "base", "ОбщаяФорма.Обмен", "changes", []any{},
			"error", []any{"нет формы", "нет формы"}, "ran", []any{})})
	d = with(d, "ext_forms", append([]any{canon.O("label", "сценарий формы, новый объект", "kind", "variant",
		"base", "Документ.Тест", "changes", []any{ch}, "error", []any{"нет", "нет"}, "ran", []any{})},
		list(get(d, "ext_forms"))...))
	touched := &Touched{Edited: py.NewDict[string, []string](), Ran: map[Proc]bool{}}
	got := ReportMarkdown("т", "Документ.Тест", d, touched, nil)
	if strings.Contains(got, "новый объект не исполнилась") {
		t.Errorf("вариант объекта, который не исполнился, – не пункт «Не проверено»\n%s", got)
	}
	if _, _, ok := extVariant(canon.O("base", "Обработка.Х", "existing", false), nil, nil, nil, true); ok {
		t.Error("у обработки нет нового и записанного")
	}
	for _, w := range []string{"## Что правка меняет – 2", ExtReachNote, ExtVariantNote, "   - сценарий формы, новый объект\n", "форма Документ.Заказ.ФормаДокумента (нажать: Печать)",
		"движение РегистрСведений.Очередь · Добавить: да → нет", "форма ОбщаяФорма.Обмен не исполнилась: нет формы"} {
		if !strings.Contains(got, w) {
			t.Errorf("нет %q\n%s", w, got)
		}
	}
}

// TestExtReachNearFields – своё (только Go, base.Ext): полей с ПриИзменении на пути к правке больше предела – в прогон
// идут ближние к правке (обработчик – сама правка), а не первые по описанию формы.
func TestExtReachNearFields(t *testing.T) {
	dir := t.TempDir()
	const fpath = "src/cf/Documents/Заказ/Forms/ФормаДокумента/Ext/Form/Module.bsl"
	xml := "<Form><ChildItems>"
	e := extFormEntry{file: fpath, depth: map[string]int{}}
	for i, n := range []string{"Д1", "Д2", "Д3", "Д4", "Д5", "Д6", "Б1", "Б2"} {
		xml += "<InputField name=\"" + n + "\" id=\"" + string(rune('1'+i)) + "\"><Events><Event name=\"OnChange\">" + n +
			"ПриИзменении</Event></Events></InputField>"
		e.procs = append(e.procs, n+"ПриИзменении")
		e.depth[py.Lower(n+"ПриИзменении")] = map[bool]int{true: 0, false: 2}[strings.HasPrefix(n, "Б")]
	}
	files := map[string]string{fpath: "", "src/cf/Documents/Заказ/Forms/ФормаДокумента/Ext/Form.xml": xml + "</ChildItems></Form>"}
	for p, text := range files {
		c := filepath.Join(dir, "files", p)
		if err := os.MkdirAll(filepath.Dir(c), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(c, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "_catalog.json"), []byte(`{"common": {}, "global": {}, "objects": {}}`),
		0o644); err != nil {
		t.Fatal(err)
	}
	repo := source.Open("test-repo", "abc", "src/cf", dir)
	repo.Absent = func(string) bool { return true }
	ix := newImpIx(repo, repo, py.NewDict[string, []string](), NewSearcher())
	spec, label, ok := ix.extFormSpec(e)
	if !ok {
		t.Fatal("форма не разобрана")
	}
	s := string(canon.Encode(spec))
	for _, w := range []string{`["Б1","заполнено"]`, `["Б2","заполнено"]`} {
		if !strings.Contains(s, w) {
			t.Errorf("нет ближнего поля %s: %s\n%s", w, label, s)
		}
	}
	if strings.Contains(s, `["Д5","заполнено"]`) {
		t.Errorf("дальнее поле вытеснило ближнее: %s", label)
	}
}
