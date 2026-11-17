// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Лист компоновки сверх оракула (только Go, base.Ext; conform/EXT.md) на синтетической схеме – устройство варианта
// ERP «Фактическая себестоимость продукции» (лист 1С – testdata/ext/compose/erp26-fact-cost.1c.txt): группировка по
// изделию с вложенной таблицей, «Рассчитывать по», условное оформление «Текст», ноль без ЧН, параметры.
package dcsresult

import (
	"sort"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/py"
)

const extNS = `xmlns="http://v8.1c.ru/8.1/data-composition-system/schema" ` +
	`xmlns:dcscom="http://v8.1c.ru/8.1/data-composition-system/common" ` +
	`xmlns:dcscor="http://v8.1c.ru/8.1/data-composition-system/core" ` +
	`xmlns:dcsset="http://v8.1c.ru/8.1/data-composition-system/settings" ` +
	`xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:xs="http://www.w3.org/2001/XMLSchema" ` +
	`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"`

func extTestSchema() string {
	field := func(p, title string) string {
		return `<field xsi:type="DataSetFieldField"><dataPath>` + p + `</dataPath><field>` + p + `</field>` +
			`<title xsi:type="v8:LocalStringType"><v8:item><v8:lang>ru</v8:lang><v8:content>` + title +
			`</v8:content></v8:item></title></field>`
	}
	gf := func(p string) string {
		return `<dcsset:item xsi:type="dcsset:GroupItemField"><dcsset:field>` + p +
			`</dcsset:field><dcsset:groupType>Items</dcsset:groupType></dcsset:item>`
	}
	sf := func(p string) string {
		return `<dcsset:item xsi:type="dcsset:SelectedItemField"><dcsset:field>` + p + `</dcsset:field></dcsset:item>`
	}
	return `<?xml version="1.0" encoding="UTF-8"?><DataCompositionSchema ` + extNS + `>` +
		`<dataSource><name>И</name><dataSourceType>Local</dataSourceType></dataSource>` +
		`<dataSet xsi:type="DataSetObject"><name>Факт</name>` + field("Изделие", "Изделие") +
		field("Полуфабрикат", "Продукция / Полуфабрикат") + field("Затрата", "Затрата") +
		field("Количество", "Количество") + field("Стоимость", "Стоимость") + field("КоличествоВыпуск", "Выпуск") +
		field("Трудозатраты", "Трудозатраты") + `<dataSource>И</dataSource><objectName>Факт</objectName></dataSet>` +
		`<totalField><dataPath>Количество</dataPath><expression>Сумма(Количество)</expression><group>Затрата</group></totalField>` +
		`<totalField><dataPath>Стоимость</dataPath><expression>Сумма(Стоимость)</expression></totalField>` +
		`<totalField><dataPath>КоличествоВыпуск</dataPath><expression>Сумма(КоличествоВыпуск)</expression></totalField>` +
		`<totalField><dataPath>Трудозатраты</dataPath><expression>Сумма(Трудозатраты)</expression></totalField>` +
		`<parameter><name>Данные</name><title xsi:type="v8:LocalStringType"><v8:item><v8:lang>ru</v8:lang>` +
		`<v8:content>Данные</v8:content></v8:item></title><valueType><v8:Type>xs:decimal</v8:Type></valueType>` +
		`<value xsi:type="xs:decimal">1</value><useRestriction>false</useRestriction>` +
		`<availableValue><value xsi:type="xs:decimal">1</value><presentation xsi:type="v8:LocalStringType"><v8:item>` +
		`<v8:lang>ru</v8:lang><v8:content>С НДС</v8:content></v8:item></presentation></availableValue>` +
		`<use>Always</use></parameter>` +
		`<settingsVariant><dcsset:name>Основной</dcsset:name><dcsset:settings>` +
		`<dcsset:selection><dcsset:item xsi:type="dcsset:SelectedItemFolder">` + sf("Затрата") +
		`<dcsset:item xsi:type="dcsset:SelectedItemField"><dcsset:field>Изделие</dcsset:field><dcsset:lwsTitle>` +
		`<v8:item><v8:lang>ru</v8:lang><v8:content>Изд.</v8:content></v8:item></dcsset:lwsTitle></dcsset:item>` +
		`<dcsset:placement>Together</dcsset:placement></dcsset:item></dcsset:selection>` +
		`<dcsset:conditionalAppearance><dcsset:item><dcsset:selection><dcsset:item><dcsset:field>Стоимость` +
		`</dcsset:field></dcsset:item></dcsset:selection><dcsset:filter><dcsset:item xsi:type="dcsset:FilterItemComparison">` +
		`<dcsset:left xsi:type="dcscor:Field">Затрата</dcsset:left><dcsset:comparisonType>NotFilled</dcsset:comparisonType>` +
		`</dcsset:item></dcsset:filter><dcsset:appearance><dcscor:item xsi:type="dcsset:SettingsParameterValue">` +
		`<dcscor:parameter>Text</dcscor:parameter><dcscor:value xsi:type="v8:LocalStringType"/></dcscor:item>` +
		`</dcsset:appearance></dcsset:item></dcsset:conditionalAppearance>` +
		`<dcsset:item xsi:type="dcsset:StructureItemGroup"><dcsset:groupItems>` + gf("Изделие") + `</dcsset:groupItems>` +
		`<dcsset:order><dcsset:item xsi:type="dcsset:OrderItemAuto"/></dcsset:order><dcsset:selection>` +
		`<dcsset:item xsi:type="dcsset:SelectedItemAuto"/></dcsset:selection>` +
		`<dcsset:item xsi:type="dcsset:StructureItemTable"><dcsset:column><dcsset:selection>` + sf("Количество") +
		sf("Стоимость") + sf("Трудозатраты") + `</dcsset:selection></dcsset:column>` +
		`<dcsset:row><dcsset:groupItems>` + gf("Полуфабрикат") + `</dcsset:groupItems><dcsset:order>` +
		`<dcsset:item xsi:type="dcsset:OrderItemAuto"/></dcsset:order><dcsset:selection>` +
		`<dcsset:item xsi:type="dcsset:SelectedItemAuto"/></dcsset:selection>` +
		`<dcsset:conditionalAppearance><dcsset:item><dcsset:selection><dcsset:item><dcsset:field>Количество` +
		`</dcsset:field></dcsset:item></dcsset:selection><dcsset:filter><dcsset:item xsi:type="dcsset:FilterItemComparison">` +
		`<dcsset:left xsi:type="dcscor:Field">Полуфабрикат</dcsset:left><dcsset:comparisonType>Filled</dcsset:comparisonType>` +
		`</dcsset:item></dcsset:filter><dcsset:appearance><dcscor:item xsi:type="dcsset:SettingsParameterValue">` +
		`<dcscor:parameter>Text</dcscor:parameter><dcscor:value xsi:type="dcscor:Field">КоличествоВыпуск</dcscor:value>` +
		`</dcscor:item></dcsset:appearance></dcsset:item></dcsset:conditionalAppearance>` +
		`<dcsset:item><dcsset:groupItems>` + gf("Затрата") + `</dcsset:groupItems><dcsset:order>` +
		`<dcsset:item xsi:type="dcsset:OrderItemAuto"/></dcsset:order><dcsset:selection>` +
		`<dcsset:item xsi:type="dcsset:SelectedItemAuto"/></dcsset:selection></dcsset:item></dcsset:row>` +
		`<dcsset:outputParameters><dcscor:item xsi:type="dcsset:SettingsParameterValue"><dcscor:parameter>` +
		`VerticalOverallPlacement</dcscor:parameter><dcscor:value xsi:type="dcscor:DataCompositionTotalPlacement">Begin` +
		`</dcscor:value></dcscor:item></dcsset:outputParameters></dcsset:item></dcsset:item>` +
		`</dcsset:settings></settingsVariant></DataCompositionSchema>`
}

// extTestData – записи «Факт»: изделие «Стол» – строка изделия (полуфабрикат – оно же, затраты нет) и две затраты, одна
// без имени; у изделия «Шкаф» – одна затрата.
func extTestData() *Data {
	rec := func(kv ...any) *py.Dict[string, base.Value] {
		d := py.NewDict[string, base.Value]()
		for i := 0; i < len(kv); i += 2 {
			d.Set(py.Lower(kv[i].(string)), kv[i+1])
		}
		return d
	}
	recs := []*py.Dict[string, base.Value]{
		rec("Изделие", "Стол", "Полуфабрикат", "Стол", "Затрата", "Доска", "Количество", int64(6), "Стоимость",
			int64(90), "КоличествоВыпуск", int64(10), "Трудозатраты", int64(0)),
		rec("Изделие", "Стол", "Полуфабрикат", "Стол", "Затрата", "", "Количество", int64(4), "Стоимость",
			int64(10), "КоличествоВыпуск", int64(10), "Трудозатраты", int64(0)),
		rec("Изделие", "Шкаф", "Полуфабрикат", "Шкаф", "Затрата", "Клей", "Количество", int64(2), "Стоимость",
			int64(50), "КоличествоВыпуск", int64(3), "Трудозатраты", int64(0)),
	}
	text := func(_ string, v base.Value) string {
		switch x := v.(type) {
		case nil:
			return ""
		case string:
			return x
		}
		return FmtNumber(v, "")
	}
	return &Data{Recs: recs, Text: text, Key: func(v base.Value) any { return v },
		Order: base.DcSortKey,
		Total: func(_ string, vals []base.Value) base.Value {
			var s int64
			for _, v := range vals {
				n, _ := v.(int64)
				s += n
			}
			return s
		}}
}

// extTestRows – тексты листа строками «ячейка | ячейка» (по номеру строки).
func extTestRows(n *Node) []string {
	by := map[int][]Cell{}
	for _, c := range n.Cells {
		by[c.R] = append(by[c.R], c)
	}
	var keys []int
	for r := range by {
		keys = append(keys, r)
	}
	sort.Ints(keys)
	var out []string
	for _, r := range keys {
		cs := by[r]
		sort.Slice(cs, func(i, j int) bool { return cs[i].C < cs[j].C })
		ts := make([]string, len(cs))
		for i, c := range cs {
			ts[i] = c.Text
		}
		out = append(out, strings.Join(ts, " | "))
	}
	return out
}

func extTestBuild(t *testing.T, ext bool) []string {
	t.Helper()
	old := base.Ext
	base.Ext = ext
	defer func() { base.Ext = old }()
	schema, err := dcs.NewSchema(extTestSchema(), "Схема", nil)
	if err != nil {
		t.Fatal(err)
	}
	pt := func(p *dcs.Setting, _ *User) *string {
		if py.Lower(p.Name) != "данные" {
			return nil
		}
		s := "1"
		if ext {
			s = "С НДС" // представление доступного значения – rt (extParamPres), здесь – готовым текстом
		}
		return &s
	}
	node, _, _ := BuildFields(schema, schema.Variants[0], nil, nil, nil, nil, pt, nil, extTestData())
	return extTestRows(node)
}

func TestExtNestedTableLikeOneC(t *testing.T) {
	got := strings.Join(extTestBuild(t, true), "\n")
	for _, want := range []string{
		"Параметры: | Данные: С НДС", // параметр схемы «Всегда» – и без варианта
		"Изд. | Стол",                // поле группировки строкой «заголовок | значение» (заголовок – из выбора)
		"Итого |  | 100 | ",          // общий итог под шапкой, «Количество» в нём не считается, ноль – пусто
		"Стол |  | 100 | ",           // строка изделия: «Количество» не считается – оформления нет
		"Доска | 6 | 90 | ",          // затрата: «Количество» считается
		" | 4 |  | ",                 // затрата без имени: «Стоимость» скрыта оформлением
		"Изд. | Шкаф",                // вторая группа – своя таблица
		"Итого |  | 50 | ",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("нет строки %q в листе:\n%s", want, got)
		}
	}
}

// Без переключателя – как у порта: вложенная таблица не рисуется, параметра «Всегда» нет.
func TestExtNestedTableOff(t *testing.T) {
	got := strings.Join(extTestBuild(t, false), "\n")
	if strings.Contains(got, "Изд. | Стол") || strings.Contains(got, "Данные: С НДС") {
		t.Fatalf("без base.Ext лист изменился:\n%s", got)
	}
}
