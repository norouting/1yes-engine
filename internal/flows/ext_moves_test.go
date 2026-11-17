// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): записи движений – число записей и поля, которые код поставил не во всех.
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
)

// extMovesRepo – проводимый документ без форм: проведение пишет записи регистра (module – модуль объекта).
func extMovesRepo(t *testing.T, module string) *source.Repo {
	t.Helper()
	const ns = `xmlns="http://v8.1c.ru/8.3/MDClasses" xmlns:v8="http://v8.1c.ru/8.1/data/core" ` +
		`xmlns:xr="http://v8.1c.ru/8.3/xcf/readable" xmlns:xs="http://www.w3.org/2001/XMLSchema" ` +
		`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`
	dir := t.TempDir()
	files := map[string]string{
		"src/cf/Documents/Тест.xml": `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject ` + ns + `><Document uuid="00000000-0000-0000-0000-000000000001"><Properties><Name>Тест</Name>` +
			`<Posting>Allow</Posting><RegisterRecords><xr:Item xsi:type="xr:MDObjectRef">AccumulationRegister.Рег` +
			`</xr:Item></RegisterRecords></Properties><ChildObjects/></Document></MetaDataObject>`,
		"src/cf/AccumulationRegisters/Рег.xml": `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject ` + ns + `><AccumulationRegister uuid="00000000-0000-0000-0000-000000000002"><Properties>` +
			`<Name>Рег</Name><RegisterType>Turnovers</RegisterType></Properties><ChildObjects>` +
			`<Dimension uuid="3"><Properties><Name>Вид</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties>` +
			`</Dimension><Resource uuid="4"><Properties><Name>Сумма</Name><Type><v8:Type>xs:decimal</v8:Type></Type>` +
			`</Properties></Resource></ChildObjects></AccumulationRegister></MetaDataObject>`,
		"src/cf/InformationRegisters/Св.xml": `<?xml version="1.0" encoding="UTF-8"?>
<MetaDataObject ` + ns + `><InformationRegister uuid="00000000-0000-0000-0000-000000000005"><Properties>` +
			`<Name>Св</Name><WriteMode>Independent</WriteMode></Properties><ChildObjects>` +
			`<Dimension uuid="6"><Properties><Name>Объект</Name><Type><v8:Type>xs:string</v8:Type></Type></Properties>` +
			`</Dimension></ChildObjects></InformationRegister></MetaDataObject>`,
		"src/cf/Documents/Тест/Ext/ObjectModule.bsl": module,
		"_catalog.json": `{"common": {}, "global": {}, "objects": {"Document.тест": "Тест", ` +
			`"AccumulationRegister.рег": "Рег", "InformationRegister.св": "Св"}}`,
	}
	for p, text := range files {
		c := filepath.Join(dir, "files", p)
		if p == "_catalog.json" {
			c = filepath.Join(dir, p)
		}
		if err := os.MkdirAll(filepath.Dir(c), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(c, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	repo := source.Open("test-repo", "abc", "src/cf", dir)
	repo.Absent = func(string) bool { return true }
	repo.Call = func(string, string, any, time.Duration, int) (int, []byte, error) { // поиск по коду – пусто
		return 200, canon.Encode(canon.O("matches", []any{}, "total", 0, "commit_sha", "abc")), nil
	}
	return repo
}

func TestExtMoves(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	// две записи на одно значение: правка убирает поле у второй – набор значений колонки тот же
	mod := func(second string) string {
		return "Процедура ОбработкаПроведения(Отказ, Режим)\n\tДвижения.Рег.Записывать = Истина;\n" +
			"\tДвижение = Движения.Рег.Добавить();\n\tДвижение.Вид = \"Взнос\";\n\tДвижение.Сумма = 1;\n" +
			"\tДвижение = Движения.Рег.Добавить();\n" + second + "\tДвижение.Сумма = 1;\nКонецПроцедуры\n"
	}
	spec := canon.O("base", "Документ.Тест", "form", nil, "existing", false, "data", canon.Obj{}, "change", []any{},
		"write", false, "post", true, "session_date", nil, "fo", canon.Obj{}, "flow", false,
		"code", canon.O("op", "post"))
	run := func(a, b string) string {
		ra, err := Scenario(extMovesRepo(t, a), spec)
		if err != nil {
			t.Fatal(err)
		}
		rb, err := Scenario(extMovesRepo(t, b), spec)
		if err != nil {
			t.Fatal(err)
		}
		d, err := Compare(ra, rb, []string{"src/cf/Documents/Тест/Ext/ObjectModule.bsl"})
		if err != nil {
			t.Fatal(err)
		}
		return string(canon.Encode(mustGet(d, "changes")))
	}
	got := run(mod("\tДвижение.Вид = \"Взнос\";\n"), mod("\t//Движение.Вид = \"Взнос\";\n"))
	if !strings.Contains(got, `"(записи)"],"a":"записей 2","b":"записей 2; поле не во всех: Вид – 1"`) {
		t.Errorf("нет поля не во всех записях\n%s", got)
	}
	// убрана вторая запись: поля – в предыдущую, значения те же
	one := "Процедура ОбработкаПроведения(Отказ, Режим)\n\tДвижения.Рег.Записывать = Истина;\n" +
		"\tДвижение = Движения.Рег.Добавить();\n\tДвижение.Вид = \"Взнос\";\n\tДвижение.Сумма = 1;\n" +
		"\t//Движение = Движения.Рег.Добавить();\n\tДвижение.Вид = \"Взнос\";\n\tДвижение.Сумма = 1;\nКонецПроцедуры\n"
	if got = run(mod("\tДвижение.Вид = \"Взнос\";\n"), one); !strings.Contains(got, `"a":"записей 2","b":"записей 1"`) {
		t.Errorf("нет числа записей\n%s", got)
	}
	// у регистра видно и другое (значение поля): записи – его следствие, не отдельный пункт
	other := "Процедура ОбработкаПроведения(Отказ, Режим)\n\tДвижения.Рег.Записывать = Истина;\n" +
		"\tДвижение = Движения.Рег.Добавить();\n\tДвижение.Вид = \"Взнос\";\n\tДвижение.Сумма = 1;\n" +
		"\tДвижение = Движения.Рег.Добавить();\n\tДвижение.Сумма = 2;\nКонецПроцедуры\n"
	if got = run(mod("\tДвижение.Вид = \"Взнос\";\n"), other); !strings.Contains(got, `"Сумма"`) ||
		strings.Contains(got, "(записи)") {
		t.Errorf("записи рядом с другим изменением регистра\n%s", got)
	}
	// отбор независимого набора: без него Прочитать читает и Записать заменяет весь регистр
	setMod := func(filter string) string {
		return "Процедура ОбработкаПроведения(Отказ, Режим)\n\tНабор = РегистрыСведений.Св.СоздатьНаборЗаписей();\n" +
			filter + "\tНабор.Прочитать();\n\tНабор.Записать();\nКонецПроцедуры\n"
	}
	const flt = "Набор.Отбор.Объект.Установить(\"А\");\n"
	filtered, open := setMod("\t"+flt), setMod("\t//"+flt)
	got = run(filtered, open)
	for _, op := range []string{"Прочитать", "Записать"} {
		if !strings.Contains(got, `"`+op+`","отбор"],"a":"Объект = «А»","b":"нет"`) {
			t.Errorf("нет отбора набора у %s\n%s", op, got)
		}
	}
	// Прочитать пропал: отбор – его следствие, не отдельный пункт
	noRead := strings.Replace(filtered, "\tНабор.Прочитать();\n", "", 1)
	if got = run(filtered, noRead); !strings.Contains(got, `"Прочитать",""]`) ||
		strings.Contains(got, `"Прочитать","отбор"]`) {
		t.Errorf("отбор рядом с пропавшим Прочитать\n%s", got)
	}
	base.Ext = false
	if got = run(mod("\tДвижение.Вид = \"Взнос\";\n"), mod("\t//Движение.Вид = \"Взнос\";\n")); strings.Contains(got,
		"(записи)") {
		t.Errorf("без Ext – как у порта\n%s", got)
	}
	if got = run(filtered, open); strings.Contains(got, "отбор") {
		t.Errorf("без Ext отбора набора нет\n%s", got)
	}
}
