// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package main

import (
	"bufio"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/core/source"
)

const xdtoXS = "{http://www.w3.org/2001/XMLSchema}"

// xdtoKV – пары «ключ=значение» строки выгрузки модели XDTO.
func xdtoKV(fs []string) map[string]string {
	m := map[string]string{}
	for _, s := range fs {
		if k, v, ok := strings.Cut(s, "="); ok {
			m[k] = v
		}
	}
	return m
}

// xdtoBuiltin – тип XML Schema, на котором основан тип значения tn (vals – строки V выгрузки).
func xdtoBuiltin(vals map[string]map[string]string, tn string) string {
	for seen := map[string]bool{}; !strings.HasPrefix(tn, xdtoXS) && vals[tn] != nil && !seen[tn]; {
		seen[tn] = true
		tn = vals[tn]["base"]
	}
	return tn
}

// xdtoEnumOf – литералы перечисления tn: тип на основе xs:string с фасетами-идентификаторами (вид фасета внешнее
// соединение не отдаёт: образцы и границы длины – не идентификаторы); не перечисление – nil.
func xdtoEnumOf(vals map[string]map[string]string, tn string) []string {
	ident := func(s string) bool {
		digits := strings.Trim(s, "0123456789") == ""
		const word = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_"
		return s != "" && !digits && strings.Trim(s, word) == ""
	}
	for seen := map[string]bool{}; vals[tn] != nil && !seen[tn]; tn = vals[tn]["base"] {
		seen[tn] = true
		v := vals[tn]
		if v["members"] != "" || v["item"] != "" {
			return nil
		}
		var fs []string
		for _, s := range strings.Split(v["facets"], "|") {
			if _, x, ok := strings.Cut(s, "="); ok {
				fs = append(fs, x)
			}
		}
		if len(fs) == 0 {
			continue
		}
		if strings.HasPrefix(tn, xdtoXS) || xdtoBuiltin(vals, tn) != xdtoXS+"string" ||
			slices.ContainsFunc(fs, func(s string) bool { return !ident(s) }) {
			return nil
		}
		return fs
	}
	return nil
}

// Таблица модели XDTO (check_xml_xdto_table.go): ENGINE_XDTO_MODEL – выгрузка модели пакетов глобальной фабрики XDTO
// платформы 8.3.27 в TSV (внешнее соединение, XDTOFactory.Packages: строки O – тип объекта, p – его свойство, V – тип
// значения с фасетами). В таблицу – типы, достижимые от корней макетов (xdtoTemplates) по свойствам, базовым типам и
// производным (кроме производных от типов XML Schema), и имена остальных типов их пространств имён – для xsi:type.
// Перечисление – xdtoEnumOf.
func TestXDTOGen(t *testing.T) {
	path := os.Getenv("ENGINE_XDTO_MODEL")
	if path == "" {
		t.Skip("ENGINE_XDTO_MODEL не задан")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	type obj struct {
		kv    map[string]string
		props [][3]string // имя, тип, форма
	}
	objs, vals := map[string]*obj{}, map[string]map[string]string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		fs := strings.Split(sc.Text(), "\t")
		switch fs[0] {
		case "O":
			objs[fs[1]] = &obj{kv: xdtoKV(fs[2:])}
		case "p":
			if o := objs[fs[1]]; o != nil {
				o.props = append(o.props, [3]string{fs[2], fs[3], fs[6]})
			}
		case "V":
			vals[fs[1]] = xdtoKV(fs[2:])
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	reach := map[string]bool{}
	for _, v := range xdtoTemplates {
		reach[v[0]] = true
	}
	for n := -1; n != len(reach); {
		n = len(reach)
		for tn := range maps.Clone(reach) {
			if o := objs[tn]; o != nil {
				reach[o.kv["base"]] = true
				for _, p := range o.props {
					reach[p[1]] = true
				}
			} else if v := vals[tn]; v != nil {
				reach[v["base"]], reach[v["item"]] = true, true
				for _, m := range strings.Fields(v["members"]) {
					reach[m] = true
				}
			}
		}
		for tn, o := range objs {
			if b := o.kv["base"]; reach[b] && !strings.HasPrefix(b, xdtoXS) {
				reach[tn] = true
			}
		}
	}
	delete(reach, "")
	kindOf := func(tn string) (byte, []string) {
		if e := xdtoEnumOf(vals, tn); e != nil {
			return 'e', e
		}
		switch strings.TrimPrefix(xdtoBuiltin(vals, tn), xdtoXS) {
		case "boolean":
			return 'b', nil
		case "decimal":
			return 'n', nil
		case "float", "double":
			return 'f', nil
		case "integer", "int", "long", "short", "byte", "nonNegativeInteger", "positiveInteger", "nonPositiveInteger",
			"negativeInteger", "unsignedLong", "unsignedInt", "unsignedShort", "unsignedByte":
			return 'i', nil
		}
		return 0, nil
	}
	split := func(tn string) (string, string) {
		if !strings.HasPrefix(tn, "{") {
			return "", tn
		}
		u, l, _ := strings.Cut(tn[1:], "}")
		return u, l
	}
	nsSet := map[string]bool{}
	for tn := range reach {
		u, _ := split(tn)
		nsSet[u] = true
	}
	uris := slices.Sorted(maps.Keys(nsSet))
	short := func(tn string) string {
		u, l := split(tn)
		return strconv.Itoa(slices.Index(uris, u)) + ":" + l
	}
	var src strings.Builder
	src.WriteString("// Код сгенерирован TestXDTOGen (ENGINE_XDTO_MODEL) по модели XDTO платформы 8.3.27; руками не " +
		"править.\npackage main\n\n// xmlXDTOText – типы XDTO содержимого макетов (разбор – xdtoLoad).\n" +
		"const xmlXDTOText = `\n")
	for _, u := range uris {
		src.WriteString(strings.TrimRight("n "+u, " ") + "\n")
	}
	wrap := func(head string, items []string) {
		line := head
		for _, s := range items {
			if len(line)+1+len(s) > 116 {
				src.WriteString(line + "\n")
				line = "\t" + s
				continue
			}
			if line == "\t" || line == "" {
				line += s
			} else {
				line += " " + s
			}
		}
		src.WriteString(line + "\n")
	}
	emitted := map[string]bool{}
	nObj, nVal, nProp := 0, 0, 0
	for _, tn := range slices.Sorted(maps.Keys(reach)) {
		if o := objs[tn]; o != nil && !strings.HasPrefix(tn, xdtoXS) {
			b := o.kv["base"]
			if b == "" || strings.HasPrefix(b, xdtoXS) || objs[b] == nil {
				b = "-"
			} else {
				b = short(b)
			}
			open := "0"
			if o.kv["open"] == "true" || o.kv["mixed"] == "true" {
				open = "1"
			}
			var pairs []string
			for _, p := range o.props {
				if p[2] == "Item" {
					pairs = append(pairs, short(p[0])+" "+short(p[1]))
					nProp++
				}
			}
			src.WriteString("o " + short(tn) + " " + b + " " + open + "\n")
			if len(pairs) > 0 {
				wrap("\t", pairs)
			}
			emitted[tn] = true
			nObj++
		} else if k, e := kindOf(tn); vals[tn] != nil && k != 0 {
			wrap("v "+short(tn)+" "+string(k), e)
			emitted[tn] = true
			nVal++
		}
	}
	var known []string
	for _, tn := range slices.Sorted(slices.Values(append(slices.Collect(maps.Keys(objs)),
		slices.Collect(maps.Keys(vals))...))) {
		if u, _ := split(tn); nsSet[u] && !emitted[tn] {
			known = append(known, short(tn))
		}
	}
	wrap("k", known)
	src.WriteString("`\n")
	if err := os.WriteFile("check_xml_xdto_table.go", []byte(src.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("пространств имён %d, типов объектов %d (свойств %d), значений %d, прочих имён %d", len(uris), nObj, nProp,
		nVal, len(known))
}

// Макеты (проба 101): схема компоновки – тег с опечаткой, булево «да», xsi:type и элемент корня, которых нет;
// табличный документ – перечисление, число словом, тег с опечаткой; содержимое не по TemplateType – в разделе;
// источник и тип источника строкой, которых нет, – нет (1С загружает).
func TestTemplateErrs(t *testing.T) {
	const dcs = `<DataCompositionSchema xmlns="http://v8.1c.ru/8.1/data-composition-system/schema" ` +
		`xmlns:dcscom="http://v8.1c.ru/8.1/data-composition-system/common" ` +
		`xmlns:xs="http://www.w3.org/2001/XMLSchema" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
		`<dataSource><name>И1</name>` +
		`<dataSourceType>Local</dataSourceType></dataSource><dataSet xsi:type="DataSetQuery"><name>Н1</name>` +
		`<field xsi:type="DataSetFieldField"><dataPath>А</dataPath><field>А</field><role>` +
		`<dcscom:dimension>true</dcscom:dimension></role></field><dataSource>И1</dataSource>` +
		`<query>ВЫБРАТЬ 1</query></dataSet><parameter><name>П</name><value xsi:type="xs:dateTime">` +
		`0001-01-01T00:00:00</value></parameter></DataCompositionSchema>`
	const mxl = `<document xmlns="http://v8.1c.ru/8.2/data/spreadsheet"><templateMode>true</templateMode><format>` +
		`<width>96</width><horizontalAlignment>Center</horizontalAlignment></format></document>`
	for _, c := range []struct{ name, x, tt, want string }{
		{"схема", dcs, "", ""},
		{"табличный", mxl, "SpreadsheetDocument", ""},
		{"источник", strings.Replace(strings.Replace(dcs, "Local", "Locale", 1), "<dataSource>И1</dataSource>",
			"<dataSource>И2</dataSource>", 1), "DataCompositionSchema", ""},
		{"T01", strings.Replace(dcs, "<dataPath>А</dataPath>", "<dataPth>А</dataPth>", 1), "DataCompositionSchema",
			"Error converting XDTO data (PropertyStart: dataSet/field/dataPth – у DataSetFieldField такого свойства " +
				"нет; есть: dataPath, field"},
		{"T03", strings.Replace(dcs, ">true<", ">да<", 1), "", "Error transforming XML data (dataSet/field/role/" +
			"dimension «да» – только true или false)"},
		{"T04", strings.Replace(dcs, `"DataSetQuery"`, `"DataSetQueryy"`, 1), "", "Type mapping error: Missing " +
			"mapping for type 'DataSetQueryy' (dataSet – можно: "},
		{"T09", strings.Replace(dcs, "</DataCompositionSchema>", "<calculatedFieldd/></DataCompositionSchema>", 1),
			"", "Error converting XDTO data (PropertyStart: calculatedFieldd – у DataCompositionSchema такого " +
				"свойства нет; есть: dataSource, dataSet"},
		{"T10", strings.Replace(mxl, ">Center<", ">Centre<", 1), "", "Type mapping error: Mapping lexical value " +
			"'Centre' to value type 'HorizontalAlign' (format/horizontalAlignment – можно: Left, Center, Right"},
		{"T11", strings.Replace(mxl, ">96<", ">широко<", 1), "", "Error transforming XML data (format/width " +
			"«широко» – нужно число)"},
		{"T14", strings.ReplaceAll(mxl, "templateMode>", "templateMod>"), "", "Error converting XDTO data " +
			"(PropertyStart: templateMod – у SpreadsheetDocument такого свойства нет"},
		{"T15", mxl, "DataCompositionSchema", "Error converting XDTO data (макет вида DataCompositionSchema, а в " +
			"файле – табличный документ: TemplateType в описании макета – по содержимому)"},
	} {
		got := strings.Join(templateErrs(c.x, c.tt), "\n")
		if c.want == "" && got != "" || !strings.HasPrefix(got, c.want) || strings.Contains(got, "\n") {
			t.Errorf("%s:\n%s\nждали:\n%s", c.name, got, c.want)
		}
	}
	// T16 и правка только описания: тип макета не из перечисления – пункт по описанию; тип схемы у табличного
	// документа – пункт по содержимому, хотя его в черновике нет; ошибка содержимого, которая была до правки, – нет.
	const md = "src/cf/Documents/Д/Templates/М.xml"
	const body = "src/cf/Documents/Д/Templates/М/Ext/Template.xml"
	const old = "src/cf/CommonTemplates/Старый/Ext/Template.xml"
	tmpl := func(tt string) string {
		return `<MetaDataObject xmlns="http://v8.1c.ru/8.3/MDClasses"><Template uuid="1"><Properties><Name>М</Name>` +
			`<TemplateType>` + tt + `</TemplateType></Properties></Template></MetaDataObject>`
	}
	bad := strings.Replace(mxl, ">96<", ">широко<", 1)
	repo := func(files map[string]string) *source.Repo {
		dir := t.TempDir()
		files["_extensions_ordered.json"] = `[]`
		files["_catalog.json"] = `{"common": {}, "global": {}, "objects": {}}`
		for rel, text := range files {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		r := source.Open("test-repo", "abc", "src/cf", dir)
		r.Absent = func(string) bool { return true }
		return r
	}
	files := map[string]string{"files/" + md: tmpl("SpreadsheetDocument"), "files/" + body: mxl,
		"files/src/cf/CommonTemplates/Старый.xml": tmpl("SpreadsheetDocument"), "files/" + old: bad}
	before := repo(files)
	after := repo(maps.Clone(files))
	for _, c := range []struct {
		drafts map[string]string
		want   string
	}{
		{map[string]string{md: tmpl("SpreadSheetDocument")}, md + ": Wrong enumeration value (Template М: " +
			"TemplateType «SpreadSheetDocument» – можно: ActiveDocument, AddIn, BinaryData, " +
			"DataCompositionAppearanceTemplate, DataCompositionSchema, GeographicalSchema, GraphicalSchema, " +
			"HTMLDocument, SpreadsheetDocument, TextDocument)"},
		{map[string]string{md: tmpl("DataCompositionSchema")}, body + ": Error converting XDTO data (макет вида " +
			"DataCompositionSchema, а в файле – табличный документ: TemplateType в описании макета – по содержимому)"},
		{map[string]string{old: strings.Replace(bad, "Center", "Right", 1)}, ""},
		{map[string]string{body: bad}, body + ": Error transforming XML data (format/width «широко» – нужно число)"},
		{map[string]string{body: "<document"}, ""},
	} {
		var skip []string
		if c.drafts[body] == "<document" {
			skip = []string{body}
		}
		items, err := draftTemplates(before, after, c.drafts, skip)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(items, "\n"); got != c.want {
			t.Errorf("черновик %v:\n%s\nждали:\n%s", slices.Sorted(maps.Keys(c.drafts)), got, c.want)
		}
	}
}

// Ссылки табличного документа за пределами списков (проба 102): шрифт, формат ячейки, линия, columnsID и формат по
// умолчанию – пункты; формат 0, число не числом и ссылка в пределах – нет; та же ссылка, что до правки, – нет.
func TestMXLRefsUnread(t *testing.T) {
	const p = "src/cf/Documents/Д/Templates/М/Ext/Template.xml"
	doc := func(body string) string {
		return `<document xmlns="http://v8.1c.ru/8.2/data/spreadsheet"><columns><id>c1</id><size>2</size>` +
			`<columnsItem><index>0</index><column><formatIndex>1</formatIndex></column></columnsItem></columns>` +
			body + `<defaultFormatIndex>2</defaultFormatIndex><line width="1"/><font faceName="Arial"/>` +
			`<font faceName="Arial"/><format><font>1</font><border>0</border></format><format><width>9</width>` +
			`</format></document>`
	}
	row := func(f, cols string) string {
		return `<rowsItem><index>0</index><row><columnsID>` + cols + `</columnsID><c><i>0</i><c><f>` + f +
			`</f></c></c></row></rowsItem>`
	}
	if got := mxlRefsUnread(p, doc(row("2", "c1")+row("0", "c1")+row("х", "c1"))); got != nil {
		t.Fatalf("в пределах: %v", got)
	}
	bad := strings.NewReplacer("<font>1</font>", "<font>2</font>", "<border>0</border>", "<border>1</border>",
		"<defaultFormatIndex>2<", "<defaultFormatIndex>3<").Replace(doc(row("3", "c9")))
	want := []string{
		p + ": набор колонок c9 (rowsItem/row/columnsID) – такого id нет в <columns>, 1С его молча отбросит: " +
			"область возьмёт колонки документа",
		p + ": формат №3 (rowsItem/row/c/c/f) – в макете их 2 (<format>, с 1), 1С молча подставит другой – " +
			"печатная форма выйдет не такой",
		p + ": формат №3 (defaultFormatIndex) – в макете их 2 (<format>, с 1), 1С молча подставит другой – " +
			"печатная форма выйдет не такой",
		p + ": шрифт №2 (format/font) – в макете их 2 (<font>, с 0), 1С молча подставит другой – печатная " +
			"форма выйдет не такой",
		p + ": линия №1 (format/border) – в макете их 1 (<line>, с 0), 1С молча подставит другой – печатная " +
			"форма выйдет не такой",
	}
	if got := mxlRefsUnread(p, bad); !slices.Equal(got, want) {
		t.Fatalf("за пределами:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// лист расширения (baseSheet) – со своими списками: формат 3 и шрифт 2 у него есть, а у корня – нет (скан 12
	// корпусов: макеты расширения client2)
	base := `<baseSheet><columns><id>c9</id></columns><line width="1"/><font/><font/><font/><format><font>2</font>` +
		`</format><format/><format/>` + row("3", "c9") + `</baseSheet>`
	if got := mxlRefsUnread(p, strings.Replace(doc(row("2", "c1")), "</document>", base+"</document>", 1)); got != nil {
		t.Fatalf("лист расширения: %v", got)
	}
	// картинки (проба 104): ссылка – index плюс 1; drawingBorder – линия с 0
	pic := `<picture><index>0</index><picture t="false">AA==</picture></picture>`
	ok := strings.Replace(doc(row("2", "c1")), "</document>", `<drawing><pictureIndex>1</pictureIndex></drawing>`+
		pic+"</document>", 1)
	if got := mxlRefsUnread(p, strings.Replace(ok, "<width>9</width>", "<width>9</width><picIndex>1</picIndex>"+
		"<drawingBorder>0</drawingBorder>", 1)); got != nil {
		t.Fatalf("картинка в пределах: %v", got)
	}
	got := mxlRefsUnread(p, strings.Replace(strings.Replace(ok, "<pictureIndex>1<", "<pictureIndex>2<", 1),
		"<width>9</width>", "<width>9</width><picIndex>5</picIndex><drawingBorder>1</drawingBorder>", 1))
	want = []string{
		p + ": картинка №5 (format/picIndex) – картинки с <index>4</index> (ссылка – index плюс 1) в макете нет, 1С " +
			"молча подставит другую или пустую – печатная форма выйдет не такой",
		p + ": линия №1 (format/drawingBorder) – в макете их 1 (<line>, с 0), 1С молча подставит другой – печатная " +
			"форма выйдет не такой",
		p + ": картинка №2 (drawing/pictureIndex) – картинки с <index>1</index> (ссылка – index плюс 1) в макете " +
			"нет, 1С молча подставит другую или пустую – печатная форма выйдет не такой",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("картинки:\n%s\nждали:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
