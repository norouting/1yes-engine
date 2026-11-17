// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/formxml.py
//
// Файлы выгрузки конфигуратора (Form.xml, XML объекта) → FormSpec «как есть» и сведения об объекте. Подпись элемента:
// Title → синоним реквизита по DataPath → имя, разбитое на слова (как делает платформа); тип поля – из типа реквизита.
// Что платформа делает сама, без сценария (функциональные опции, видимость у пользователя, код при открытии,
// условное оформление), – Platform; что скрыто и почему – spec["auto_hidden"]. Метаданные объекта – в ядре (meta).
package forms

import (
	"encoding/base64"
	"fmt"
	"math"
	"math/big"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

// F, V8 – пространства имён Form.xml (formxml.F, formxml.V8).
const (
	F  = meta.F
	V8 = meta.V8

	xsiTypeAttr = "{http://www.w3.org/2001/XMLSchema-instance}type"
	readableRef = "{http://v8.1c.ru/8.3/xcf/readable}Ref"
)

// ---------- имена элементов и исключения ----------

// noName – атрибута name нет (el.get("name") – None).
const noName = meta.NoName

// elName – el.get("name"): noName – нет атрибута.
func elName(el *etree.Element) string {
	if v, ok := el.Get("name"); ok {
		return v
	}
	return noName
}

// named – bool(name).
func named(s string) bool { return s != "" && s != noName }

// nameV – имя значением спецификации: None – nil.
func nameV(s string) any {
	if s == noName {
		return nil
	}
	return s
}

// nameS – f"{name}": None – «None».
func nameS(s string) string {
	if s == noName {
		return "None"
	}
	return s
}

// orName – name or "".
func orName(s string) string {
	if s == noName {
		return ""
	}
	return s
}

// raise – ошибка ядра с типом Python – исключение Python (panic *py.Exc), как у вызова в Python.
func raise(err error) {
	if x, ok := err.(*py.Exc); ok {
		panic(x)
	}
	t := py.TypeOf(err)
	if t == "" {
		panic(err)
	}
	panic(&py.Exc{Type: t, Msg: err.Error()})
}

// must – значение или исключение Python.
func must[T any](v T, err error) T {
	if err != nil {
		raise(err)
	}
	return v
}

// parseXML – ET.fromstring(текст.encode("utf-8")).
func parseXML(text string) *etree.Element { return must(etree.FromText(text)) }

// humanizeName – humanize(name): у None – TypeError.
func humanizeName(name string) string {
	if name == noName {
		py.Throw("TypeError", "expected string or bytes-like object, got 'NoneType'")
	}
	return source.Humanize(name)
}

// ltag – el.tag.split("}")[1].
func ltag(el *etree.Element) string {
	l, ok := etree.Local(el.Tag)
	if !ok {
		py.Throw("IndexError", "list index out of range")
	}
	return l
}

// fx – el.findtext(F + tag): "" – нет элемента или текста.
func fx(el *etree.Element, tag string) string {
	t, _ := el.FindText(F + tag)
	return t
}

// fxOK – el.findtext(F + tag) и есть ли элемент (None – ok=false).
func fxOK(el *etree.Element, tag string) (string, bool) { return el.FindText(F + tag) }

// lastDot – s.split(".")[-1].
func lastDot(s string) string { return s[strings.LastIndexByte(s, '.')+1:] }

// parseFloat – float(s) Python для строки: пробелы по краям, знак, «_» между цифрами, inf / nan; не число – ok=false.
func parseFloat(s string) (float64, bool) {
	t := py.Strip(s)
	if reFloatPy.FullMatch(t) == nil {
		return 0, false
	}
	t = strings.ReplaceAll(t, "_", "")
	l := strings.ToLower(strings.TrimLeft(t, "+-"))
	neg := strings.HasPrefix(t, "-")
	switch l {
	case "inf", "infinity":
		if neg {
			return math.Inf(-1), true
		}
		return math.Inf(1), true
	case "nan":
		return math.NaN(), true
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
			return f, true
		}
		return 0, false
	}
	return f, true
}

var reFloatPy = pyre.MustCompile(`[+-]?(?:(?:[0-9](?:_?[0-9])*)?\.[0-9](?:_?[0-9])*(?:[eE][+-]?[0-9](?:_?[0-9])*)?|`+
	`[0-9](?:_?[0-9])*\.?(?:[eE][+-]?[0-9](?:_?[0-9])*)?|(?i:inf|infinity|nan))`, 0)

// roundF – int(round(x)) для float: половина – к чётному; бесконечность – OverflowError, nan – ValueError.
func roundF(x float64) int {
	if math.IsInf(x, 0) {
		py.Throw("OverflowError", "cannot convert float infinity to integer")
	}
	if math.IsNaN(x) {
		py.Throw("ValueError", "cannot convert float NaN to integer")
	}
	return int(math.RoundToEven(x))
}

// clampInt – min(hi, max(lo, int(s or def))); не целое – def (except ValueError).
func clampInt(s string, def, lo, hi int) int {
	if s == "" {
		return min(hi, max(lo, def))
	}
	b, err := py.ParseInt(s)
	if err != nil {
		return def
	}
	if b.Cmp(big.NewInt(int64(hi))) > 0 {
		return hi
	}
	if b.Cmp(big.NewInt(int64(lo))) < 0 {
		return lo
	}
	return int(b.Int64())
}

// strsOf – список имён опций (list Python) срезом строк.
func strsOf(v any) []string {
	var out []string
	for _, x := range items(v) {
		out = append(out, pyStr(x))
	}
	return out
}

// strOf – значение состояния кода строкой: str – как есть, None – "", иное – str().
func strOf(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	}
	return pyStr(v)
}

// ---------- тип поля, сводка объекта ----------

var reRefKind = pyre.MustCompile(`^(Catalog|Document|ChartOf\w+|BusinessProcess|Task|ExchangePlan)\.`, 0)

// FieldType – field_type: реквизит → тип поля FormSpec.
func FieldType(a *meta.Attr) string {
	t := ""
	if len(a.Types) > 0 {
		t = a.Types[0]
	}
	if strings.Contains(t, "EnumRef.") || strings.HasPrefix(t, "Enum.") {
		return "enum"
	}
	if strings.Contains(t, "Ref.") || strings.HasPrefix(t, "cfg:Characteristic.") || reRefKind.Match(t) != nil {
		return "ref"
	}
	switch t {
	case "xs:decimal":
		return "number"
	case "xs:boolean":
		return "bool"
	case "v8:StandardBeginningDate":
		return "date"
	case "xs:dateTime":
		if a.DateTime {
			return "datetime"
		}
		return "date"
	}
	return "string"
}

// periodDates – части стандартного периода (реквизит формы v8:StandardPeriod): путь к данным поля → имя свойства.
var periodDates = map[string]string{"StartDate": "ДатаНачала", "EndDate": "ДатаОкончания", "ДатаНачала": "ДатаНачала",
	"ДатаОкончания": "ДатаОкончания"}

// STD – стандартные реквизиты: имя → (подпись, тип поля).
var STD = map[string][2]string{"Number": {"Номер", "string"}, "Date": {"Дата", "datetime"}, "LineNumber": {"N", "number"},
	"НомерСтроки": {"N", "number"}, "Parent": {"Группа", "ref"}, "Ref": {"Ссылка", "ref"},
	"Code": {"Код", "string"}, "Description": {"Наименование", "string"}, "Owner": {"Владелец", "ref"},
	"Posted": {"Проведен", "bool"}, "DeletionMark": {"Пометка удаления", "bool"}, "Period": {"Период", "datetime"}}

// joinStrs – ", ".join(список строк): None в списке – TypeError, как у Python.
func joinNames(xs []string) string {
	for i, x := range xs {
		if x == "" || x == noName {
			py.Throw("TypeError", fmt.Sprintf("sequence item %d: expected str instance, NoneType found", i))
		}
	}
	return strings.Join(xs, ", ")
}

// DescribeObject – describe_object: текстовая сводка объекта для агента.
func DescribeObject(m *meta.Meta) string {
	out := []string{fmt.Sprintf("%s.%s «%s»", m.Kind, nameS(m.Name), m.Synonym)}
	var ds []string
	for k, v := range m.Defaults.All() {
		k = strings.ReplaceAll(strings.ReplaceAll(k, "Default", ""), "Form", "")
		if k == "" {
			k = "Form"
		}
		ds = append(ds, k+"="+v)
	}
	d := strings.Join(ds, ", ")
	forms := joinNames(m.Forms)
	if forms == "" {
		forms = "\u2014"
	}
	line := "  формы: " + forms
	if d != "" {
		line += " (по умолчанию: " + d + ")"
	}
	out = append(out, line)
	if len(m.Values) > 0 {
		out = append(out, "  значения: "+strings.Join(m.Values, ", "))
	}
	out = append(out, "  реквизиты:")
	for n, a := range m.Attrs.All() {
		flags := ""
		if a.Unlimited {
			flags = " неогр.строка"
		}
		out = append(out, fmt.Sprintf("    %s «%s»: %s [%s]%s", nameS(n), a.Synonym, FieldType(a),
			strings.Join(a.Types, ", "), flags))
	}
	for ts, v := range m.TS.All() {
		out = append(out, fmt.Sprintf("  ТЧ %s «%s»:", nameS(ts), v.Synonym))
		for n, a := range v.Cols.All() {
			out = append(out, fmt.Sprintf("    %s «%s»: %s [%s]", nameS(n), a.Synonym, FieldType(a),
				strings.Join(a.Types, ", ")))
		}
	}
	return strings.Join(out, "\n")
}

// ---------- форма ----------

// fattr – реквизит для поля: реквизит объекта (meta.Attr) или реквизит формы (колонки, основной, опции, виртуальный).
type fattr struct {
	meta.Attr
	cols    *py.Dict[string, *fattr]
	main    bool
	fo      []string
	virtual bool
}

func wrapAttr(a *meta.Attr) *fattr {
	if a == nil {
		return nil
	}
	return &fattr{Attr: *a}
}

type resolver struct {
	meta      *meta.Meta
	formAttrs *py.Dict[string, *fattr]
	listAttr  string // "" – None
	hasList   bool
	tables    map[string]string
}

func newResolver(m *meta.Meta, root *etree.Element, fix func(*meta.Attr) error) *resolver {
	r := &resolver{meta: m, formAttrs: py.NewDict[string, *fattr](), tables: map[string]string{}}
	doFix := func(a *meta.Attr) {
		if fix != nil {
			if err := fix(a); err != nil {
				raise(err)
			}
		}
	}
	if attrs := root.Find(F + "Attributes"); attrs != nil {
		for _, a := range attrs.Children {
			an := elName(a)
			if !named(an) {
				continue
			}
			cols := py.NewDict[string, *fattr]()
			for _, c := range a.FindAll(F + "Columns/" + F + "Column") {
				cn := elName(c)
				syn := meta.Content(c.Find(F + "Title"))
				if syn == "" {
					syn = humanizeName(cn)
				}
				ca := &fattr{Attr: meta.Attr{Synonym: syn, Types: must(meta.Types(c)), Quals: must(meta.QualsOf(c))}}
				doFix(&ca.Attr)
				cols.Set(cn, ca)
			}
			syn := meta.Content(a.Find(F + "Title"))
			if syn == "" {
				syn = humanizeName(an)
			}
			fa := &fattr{Attr: meta.Attr{Synonym: syn, Types: must(meta.Types(a))}, cols: cols}
			fa.Quals = must(meta.QualsOf(a))
			fa.main = fx(a, "MainAttribute") == "true"
			fa.fo = foList(a)
			v, _ := a.Get("virtual")
			fa.virtual = v == "true"
			doFix(&fa.Attr)
			r.formAttrs.Set(an, fa)
		}
	}
	for n, a := range r.formAttrs.All() {
		if slices.Contains(a.Types, "cfg:DynamicList") {
			r.listAttr, r.hasList = n, true
			break
		}
	}
	// таблица формы → её DataPath: поля «Items.Таблица.CurrentData.Колонка» показывают текущую строку
	for t := range root.Iter(F + "Table") {
		if n := elName(t); n != noName {
			r.tables[n] = fx(t, "DataPath")
		}
	}
	return r
}

// dataPath – Items.Таблица.CurrentData.X → путь реквизита таблицы (Объект.ТЧ.X); список – как Объект.
func (r *resolver) dataPath(dp string) []string {
	parts := strings.Split(dp, ".")
	if len(parts) >= 4 && parts[0] == "Items" && parts[2] == "CurrentData" && r.tables[parts[1]] != "" {
		parts = append(strings.Split(r.tables[parts[1]], "."), parts[3:]...)
	}
	if len(parts) > 0 && r.listAttr != "" && parts[0] == r.listAttr {
		parts = append([]string{"Объект"}, parts[1:]...)
	}
	return parts
}

// resolve – DataPath → (подпись, тип поля, реквизит | nil).
func (r *resolver) resolve(dp string) (string, string, *fattr) {
	parts := r.dataPath(dp)
	head := parts[0]
	if head == "Объект" || head == "Запись" || r.hasList && head == r.listAttr {
		if len(parts) == 2 {
			if s, ok := STD[parts[1]]; ok {
				return s[0], s[1], nil
			}
			if a, ok := r.meta.Attrs.Get(parts[1]); ok && a != nil {
				return a.Synonym, FieldType(a), wrapAttr(a)
			}
			return source.Humanize(parts[1]), "string", nil
		}
		if len(parts) == 3 && r.meta.TS.Has(parts[1]) {
			if s, ok := STD[parts[2]]; ok {
				return s[0], s[1], nil
			}
			ts, _ := r.meta.TS.Get(parts[1])
			if a, ok := ts.Cols.Get(parts[2]); ok && a != nil {
				return a.Synonym, FieldType(a), wrapAttr(a)
			}
			return source.Humanize(parts[2]), "string", nil
		}
	}
	fa, _ := r.formAttrs.Get(head)
	if fa != nil && len(parts) == 2 && fa.cols.Has(parts[1]) {
		c, _ := fa.cols.Get(parts[1])
		return c.Synonym, FieldType(&c.Attr), c
	}
	if fa != nil && len(parts) == 2 && slices.Contains(fa.Types, "v8:StandardPeriod") && periodDates[parts[1]] != "" {
		// дата начала или окончания стандартного периода – дата без времени
		return source.Humanize(periodDates[parts[1]]), "date", &fattr{Attr: meta.Attr{Types: []string{"xs:dateTime"}}}
	}
	if fa != nil && len(parts) == 1 {
		return fa.Synonym, FieldType(&fa.Attr), fa
	}
	last := parts[len(parts)-1]
	// путь через ссылку на другой объект: подпись – имя последнего сегмента
	if s, ok := STD[last]; ok {
		return s[0], s[1], nil
	}
	return source.Humanize(last), "string", nil
}

// STD_COMMANDS – стандартные команды формы → текст кнопки.
var stdCommands = map[string]string{
	"Post": "Провести", "UndoPosting": "Отмена проведения", "PostAndClose": "Провести и закрыть",
	"Write": "Записать", "WriteAndClose": "Записать и закрыть", "Create": "Создать", "Copy": "Скопировать",
	"Change": "Изменить", "Delete": "Удалить", "SetDeletionMark": "Пометить на удаление", "Refresh": "Обновить",
	"Find": "Найти", "CancelSearch": "Отменить поиск", "Close": "Закрыть", "Reread": "Перечитать",
	"Choose": "Выбрать", "OutputList": "Вывести список", "ListSettings": "Настроить список", "Help": "Справка",
	"CreateFolder": "Создать группу", "Add": "Добавить", "MoveUp": "Переместить вверх",
	"MoveDown": "Переместить вниз", "SortListAsc": "Сортировать по возрастанию", "SortListDesc": "Сортировать по убыванию",
}

// pictureIcons – стандартная картинка кнопки → иконка редактора (ICONS); общая картинка конфигурации – ближайший
// значок спрайта (Platform.pictureIcon); неизвестная картинка – кнопка остаётся текстом.
var pictureIcons = map[string]string{
	"StdPicture.Write": "save", "StdPicture.SaveFile": "save", "StdPicture.Post": "post",
	"StdPicture.MarkToDelete": "delete", "StdPicture.InputOnBasis": "based", "StdPicture.Print": "print",
	"StdPicture.CreateListItem": "add", "StdPicture.Change": "edit", "StdPicture.Find": "find",
	"StdPicture.Close": "close", "StdPicture.CheckAll": "checkall", "StdPicture.UncheckAll": "uncheckall",
	"StdPicture.SendMessage": "send",
}

// stdCommandIcons – стандартные команды табличного документа без картинки в Form.xml → иконка редактора.
var stdCommandIcons = map[string]string{"FindNext": "findnext", "ExpandAllGroups": "expand",
	"CollapseAllGroups": "collapse", "Preview": "preview"}

// pictureEN – картинки библиотеки, которые код ставит кнопкам (имя в коде → картинка Form.xml).
var pictureEN = map[string]string{"БиблиотекаКартинок.ПолеВводаВыбрать": "StdPicture.InputFieldSelect"}

// pictureText – кнопка-картинка, для которой у редактора нет значка, – текстом, как её видно в 1С.
var pictureText = map[string]string{"StdPicture.InputFieldSelect": "\u2026"}

var stdCommandPictures = map[string]string{"Write": "StdPicture.Write", "Post": "StdPicture.Post",
	"Create": "StdPicture.CreateListItem", "Change": "StdPicture.Change", "Find": "StdPicture.Find",
	"Close": "StdPicture.Close", "SetDeletionMark": "StdPicture.MarkToDelete", "Print": "StdPicture.Print"}

// mapEN – _PICTURE_EN.get(ref, ref).
func mapEN(ref string) string {
	if v, ok := pictureEN[ref]; ok {
		return v
	}
	return ref
}

// foList – _fo_list: функциональные опции, указанные у элемента/реквизита/команды формы.
func foList(el *etree.Element) []string {
	out := []string{}
	if el == nil {
		return out
	}
	for _, i := range el.FindAll(F + "FunctionalOptions/{*}Item") {
		if i.Text != "" {
			out = append(out, lastDot(py.Strip(i.Text)))
		}
	}
	return out
}

// pxChars – _px: ширина 1С в символах → пиксели редактора (колонки таблиц); nil – None.
func pxChars(chars string, ok bool, pad int) any {
	if !ok {
		return nil
	}
	n, good := parseFloat(chars)
	if !good || !(n > 0) {
		return nil
	}
	return roundF(8*n) + pad
}

// ширина поля у платформы (кадры тонкого клиента 8.5, «Такси»): символ ≈ 10 px, рамка поля ввода ≈ 11 px;
// автоматическая ширина – не больше 40 символов
const (
	charW, fieldPad, autoMax = 10, 11, 40
)

// chars – _chars: число символов > 0 или ok=false.
func chars(v string, present bool) (float64, bool) {
	if !present {
		return 0, false
	}
	n, ok := parseFloat(v)
	if !ok || !(n > 0) {
		return 0, false
	}
	return n, true
}

func charsOf(el *etree.Element, tag string) (float64, bool) { return chars(fxOK(el, tag)) }

var reCatRef = pyre.MustCompile(`(?:cfg:)?(Catalog|ChartOfCharacteristicTypes)Ref\.(.+)$`, 0)

// autoChars – _auto_chars: автоматическая ширина поля по типу данных, в символах (от 5 до 40). stdLen nil – None.
func autoChars(t string, a *fattr, descLen D, stdLen any) int {
	if a == nil {
		a = &fattr{}
	}
	switch t {
	case "date":
		return 10
	case "datetime":
		return 19
	case "number":
		d, f := 15, 0
		if a.Digits != nil && *a.Digits != 0 {
			d = *a.Digits
		}
		if a.Fraction != nil {
			f = *a.Fraction
		}
		x := d + floorDiv(d-1, 3)
		if f != 0 {
			x++
		}
		return max(5, min(14, x))
	case "string":
		var n int
		if stdLen != nil {
			n = num(stdLen).Int()
		} else if a.Length != nil {
			n = *a.Length
		}
		if n != 0 {
			return max(5, min(n, autoMax))
		}
		return autoMax
	}
	var types []string
	for _, x := range a.Types {
		if x != "" {
			types = append(types, x)
		}
	}
	if len(types) == 1 {
		if m := reCatRef.Match(types[0]); m != nil && descLen != nil {
			key := m.Group(1) + "." + m.Group(2)
			if v := get(descLen, key); truthy(v) {
				return max(5, min(num(v).Int(), autoMax))
			}
		}
	}
	return autoMax
}

func floorDiv(a, b int) int {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// isRefType – _is_ref_type: тип XML – ссылка на объект (не перечисление).
func isRefType(x string) bool {
	return !strings.Contains(x, "EnumRef.") && (strings.Contains(x, "Ref.") || strings.HasPrefix(x, "cfg:Characteristic."))
}

// fieldButtons – _field_buttons: кнопки поля ввода, как их рисует платформа (list ▾, choice «...», clear ×, open ⧉,
// spin ▲▼); свойство Form.xml или кода важнее, Авто – по типу; поле только для просмотра – у ссылки только ⧉.
func fieldButtons(el *etree.Element, t string, types []string, setting, readonly bool) L {
	refs := 0
	for _, x := range types {
		if isRefType(x) {
			refs++
		}
	}
	single, many := t == "ref" && refs <= 1, refs > 1
	vlist := slices.Contains(types, "v8:ValueListType")
	if readonly {
		if (single || many) && fx(el, "OpenButton") != "false" {
			return newL("open")
		}
		return newL()
	}
	auto := map[string]bool{"list": t == "enum" || single || vlist || slices.Contains(types, "v8:StandardBeginningDate"),
		"choice": many, "clear": vlist, "open": (single || many) && !setting, "spin": false}
	out := newL()
	for _, kt := range [][2]string{{"list", "DropListButton"}, {"choice", "ChoiceButton"}, {"clear", "ClearButton"},
		{"open", "OpenButton"}, {"spin", "SpinButton"}} {
		key, tag := kt[0], kt[1]
		if key == "choice" && (t == "date" || t == "datetime") {
			continue
		}
		x := fx(el, tag)
		on := auto[key]
		if x == "true" || x == "false" {
			on = x == "true"
		}
		if on {
			out.Append(key)
		}
	}
	return out
}

// fieldWidth – _field_width: ширина поля в px, как её выбирает платформа; nil – поле тянется на всю ширину.
func fieldWidth(el *etree.Element, t string, a *fattr, descLen D, stdLen any, label bool) any {
	hs, hsOK := fxOK(el, "HorizontalStretch")
	w, wOK := charsOf(el, "Width")
	m, mOK := charsOf(el, "MaxWidth")
	stretch := hsOK && hs == "true" || !hsOK && !(t == "number" || t == "date" || t == "datetime" || t == "bool")
	px := func(n float64) int {
		p := fieldPad
		if label {
			p = 0
		}
		return roundF(charW*n) + p
	}
	if wOK && hs != "true" {
		if mOK {
			return px(min(w, m))
		}
		return px(w)
	}
	if !stretch {
		auto := float64(autoChars(t, a, descLen, stdLen))
		if mOK {
			return px(min(auto, m))
		}
		return px(auto)
	}
	if mOK {
		return px(m)
	}
	if fx(el, "AutoMaxWidth") != "false" {
		return px(float64(autoChars(t, a, descLen, stdLen)))
	}
	return nil
}

// basisOf – _basis: ширина из формы (Width) у поля, которое тянется, в px; nil – нет Width.
func basisOf(el *etree.Element, pad int) any {
	w, ok := charsOf(el, "Width")
	if !ok {
		return nil
	}
	return roundF(charW*w) + pad
}

// ---------- Platform ----------

// PlatformOpts – аргументы Platform(...) Python (nil – None).
type PlatformOpts struct {
	FoIndex      *source.FOIndex
	FoValues     D
	State        D
	FetchDefined meta.Fetch
	FoSources    D
	DescLen      D
	PictureIcon  func(name string) any    // общая картинка (имя) → иконка редактора или nil
	PicturePNG   func(name string) []byte // общая картинка (имя) → PNG или nil
}

// Platform – что платформа делает с формой сама, до сценария: функциональные опции, видимость у пользователя, код
// при открытии (State – результат formcode.run). Копит, что скрыто и почему, – для отчёта и для патча.
type Platform struct {
	DescLen     D
	PictureIcon func(name string) any
	PicturePNG  func(name string) []byte
	ByObject    *py.Dict[string, []string]
	FoKnown     bool
	FoValues    D
	FoSources   D
	State       D
	Fix         func(*meta.Attr) error
	Hidden      L // [{"name", "why", "title"?}]
	FoUsed      *py.Dict[string, int]
	FoItems     D // опция → имена элементов
	FoLists     D // элемент → списки его опций
	Notes       []string
	Disabled    int
	ReadOnly    int
	TablePaths  D // таблица → (путь к данным, [(путь колонки, флажок ли)])
}

// NewPlatform – Platform(...).
func NewPlatform(o PlatformOpts) *Platform {
	// кеш определяемых типов – общий у параллельных прогонов мастера (у Python – свой у каждого дочернего процесса)
	fix, fixMu := meta.DefinedTypeFixer(o.FetchDefined), &sync.Mutex{}
	p := &Platform{DescLen: o.DescLen, PictureIcon: o.PictureIcon, PicturePNG: o.PicturePNG,
		FoValues: dcopy(o.FoValues), FoSources: dcopy(o.FoSources), State: o.State,
		Fix: func(a *meta.Attr) error {
			fixMu.Lock()
			defer fixMu.Unlock()
			return fix(a)
		}, Hidden: newL(), FoUsed: py.NewDict[string, int](),
		FoItems: newD(), FoLists: newD(), TablePaths: newD()}
	if p.DescLen == nil {
		p.DescLen = newD()
	}
	if p.PictureIcon == nil {
		p.PictureIcon = func(string) any { return nil }
	}
	if p.PicturePNG == nil {
		p.PicturePNG = func(string) []byte { return nil }
	}
	p.ByObject = py.NewDict[string, []string]()
	if o.FoIndex != nil {
		p.FoKnown = true
		if o.FoIndex.ByObject != nil {
			p.ByObject = o.FoIndex.ByObject
		}
	}
	if p.State == nil {
		p.State = newD()
	}
	return p
}

// code – что код при открытии поставил элементу: key – visible, title, page, switch, collapsed, enabled, readonly.
func (p *Platform) code(key, name string) any {
	d := getOr(p.State, key, newD())
	if name == noName {
		get(d, "") // d.get(None): не словарь – AttributeError
		return nil
	}
	return get(d, name)
}

// mayReceive – мог ли код положить в элемент то, что не нарисовано: false – точно нет; nil – код не исполнялся.
func (p *Platform) mayReceive(names []string) any {
	if !p.State.Has("tree") {
		return nil
	}
	skipped := map[string]bool{}
	for _, k := range items(orD(get(idx(p.State, "tree"), "skipped_in"))) {
		skipped[lower(strOf(k))] = true
	}
	if skipped["?"] {
		return true
	}
	for _, n := range names {
		if skipped[lower(orName(n))] {
			return true
		}
	}
	return false
}

// foOn – значение опции; не задана – включена.
func (p *Platform) foOn(name string) bool { return truthy(getOr(p.FoValues, name, true)) }

func (p *Platform) count(fos []string, name string) {
	for _, f := range fos {
		n, _ := p.FoUsed.Get(f)
		p.FoUsed.Set(f, n+1)
		if named(name) {
			setdefaultL(p.FoItems, f).Append(name)
		}
	}
}

// foOff – элемент скрыт, если в каком-то списке выключены ВСЕ опции → выключенные опции или nil.
func (p *Platform) foOff(lists [][]string, name string) []string {
	if named(name) {
		l := newL()
		for _, f := range lists {
			if len(f) > 0 {
				l.Append(lOf(f))
			}
		}
		p.FoLists.Set(name, l)
	}
	for _, fos := range lists {
		if len(fos) == 0 {
			continue
		}
		p.count(fos, name)
		on := false
		for _, f := range fos {
			if p.foOn(f) {
				on = true
				break
			}
		}
		if !on {
			return fos
		}
	}
	return nil
}

// codeVisible – true/false – код при открытии ставит видимость; nil – код молчит или решает по неизвестным данным.
func (p *Platform) codeVisible(name string) any {
	v := p.code("visible", name)
	if v != nil {
		p.count(strsOf(or(p.code("fo", name), newL())), name)
	}
	return v
}

// hide – скрыто при сборке: имя, причина и подпись.
func (p *Platform) hide(name, why, title string) {
	if !named(name) {
		return
	}
	h := newD("name", name, "why", why)
	if title != "" && title != name {
		h.Set("title", title)
	}
	p.Hidden.Append(h)
}

// Report – report: строки для отчёта сборки.
func (p *Platform) Report() []string {
	var out []string
	if truthy(get(p.State, "existing")) {
		out = append(out, "форма существующего объекта: ссылка, номер и дата заполнены, обязательные реквизиты – "+
			"заполнены неизвестными значениями, строки табличных частей неизвестны; перед "+
			"ПриСозданииНаСервере исполнен ПриЧтенииНаСервере")
	}
	if p.Hidden.Len() > 0 {
		by := py.NewDict[string, int]()
		for _, h := range *p.Hidden {
			why := strOf(idx(h, "why"))
			key := why
			switch {
			case strings.HasPrefix(why, "выключена"):
				key = "выключена опция"
			case strings.HasPrefix(why, "внутри скрытого"):
				key = "вложены в скрытое"
			case strings.HasPrefix(why, "код при открытии"):
				key = "код при открытии формы"
			case strings.HasPrefix(why, "условное оформление"):
				key = "условное оформление"
			}
			n, _ := by.Get(key)
			by.Set(key, n+1)
		}
		type kn struct {
			k string
			n int
		}
		var ks []kn
		for k, n := range by.All() {
			ks = append(ks, kn{k, n})
		}
		slices.SortStableFunc(ks, func(a, b kn) int { return b.n - a.n })
		var parts []string
		for _, x := range ks {
			parts = append(parts, fmt.Sprintf("%s: %d", x.k, x.n))
		}
		out = append(out, fmt.Sprintf("платформа скрыла элементов: %d – ", p.Hidden.Len())+strings.Join(parts, "; "))
	}
	if p.FoUsed.Len() > 0 {
		type kn struct {
			k string
			n int
		}
		var its []kn
		for k, n := range p.FoUsed.All() {
			its = append(its, kn{k, n})
		}
		slices.SortStableFunc(its, func(a, b kn) int { return b.n - a.n })
		var parts []string
		for _, x := range its[:min(16, len(its))] {
			st := "ВЫКЛ"
			if p.foOn(x.k) {
				st = "вкл"
			}
			src := get(p.FoSources, x.k)
			ss := "не задана"
			if truthy(src) {
				ss = pyStr(src)
			}
			parts = append(parts, fmt.Sprintf("%s – %s (%s) · %d", x.k, st, ss, x.n))
		}
		s := "функциональные опции формы (значение · элементов): " + strings.Join(parts, "; ")
		if len(its) > 16 {
			s += fmt.Sprintf("; ещё %d", len(its)-16)
		}
		out = append(out, s)
	} else if !p.FoKnown {
		out = append(out, "функциональные опции не проверены: нет индекса опций")
	}
	unknown := strsOf(or(get(p.State, "unknown"), newL()))
	if len(unknown) > 0 {
		s := "видимость не вычислена (решают данные или вызовы других модулей) – задай данные сценария " +
			"(data) или скрой по именам: " + strings.Join(unknown[:min(16, len(unknown))], ", ")
		if len(unknown) > 16 {
			s += fmt.Sprintf("; ещё %d", len(unknown)-16)
		}
		out = append(out, s)
	}
	if p.Disabled != 0 || p.ReadOnly != 0 {
		out = append(out, fmt.Sprintf("полей недоступно: %d, только просмотр: %d – в описании поля "+
			"(Form.xml и код при открытии)", p.Disabled, p.ReadOnly))
	}
	for _, n := range items(or(get(p.State, "ca_report"), newL())) {
		out = append(out, "условное оформление: "+pyStr(n))
	}
	for _, n := range items(or(get(p.State, "notes"), newL())) {
		out = append(out, "код формы: "+pyStr(n))
	}
	if ud := get(p.State, "unused_data"); truthy(ud) {
		out = append(out, "данные сценария не к чему применить (нет такого реквизита объекта или формы): "+
			strings.Join(strsOf(ud), ", "))
	}
	return append(out, p.Notes...)
}

// ---------- разбор Form.xml ----------

var (
	reTag  = pyre.MustCompile(`<[^<>]*>`, 0)
	reLink = pyre.MustCompile(`<link\b[^>]*>(.*?)</[^>]*>`, pyre.S)
)

type textPart struct {
	text string
	link bool
}

// formatted – _formatted: форматированная строка 1С («Текст <link Команда>Изменить</>») → [(текст, гиперссылка?)].
func formatted(text string) []textPart {
	plain := func(x string) string {
		x = reTag.Sub("", x, 0)
		x = strings.ReplaceAll(x, "&lt;", "<")
		x = strings.ReplaceAll(x, "&gt;", ">")
		x = strings.ReplaceAll(x, "&quot;", "\"")
		x = strings.ReplaceAll(x, "&amp;", "&")
		return py.Strip(x)
	}
	var out []textPart
	pos := 0
	for _, m := range reLink.FindIter(text) {
		out = append(out, textPart{plain(text[pos:m.Start(0)]), false}, textPart{plain(m.Group(1)), true})
		pos = m.End(0)
	}
	out = append(out, textPart{plain(text[pos:]), false})
	var res []textPart
	for _, x := range out {
		if x.text != "" {
			res = append(res, x)
		}
	}
	return res
}

// isEmptyValue – _is_empty_value: значение варианта списка выбора – пустое значение своего типа.
func isEmptyValue(v *etree.Element) bool {
	if v == nil {
		return false
	}
	t, _ := v.Get(xsiTypeAttr)
	t = lastColon(t)
	s := py.Strip(v.Text)
	if t == "decimal" {
		f, ok := parseFloat(s)
		return ok && f == 0
	}
	return t == "boolean" && s == "false" || t == "string" && s == "" || t == "dateTime" && strings.HasPrefix(s, "0001-01-01")
}

func lastColon(s string) string { return s[strings.LastIndexByte(s, ':')+1:] }

// choicePres – _content(Value/Presentation) or _content(Presentation).
func choicePres(it *etree.Element) string {
	if p := meta.Content(it.Find("{*}Value/{*}Presentation")); p != "" {
		return p
	}
	return meta.Content(it.Find("{*}Presentation"))
}

// radioIndex – _radio_index: вариант переключателя при значении реквизита cur; nil – неизвестно или нет такого.
func radioIndex(el *etree.Element, cur any) any {
	if cur == nil {
		return nil
	}
	var want string
	if b, ok := cur.(bool); ok {
		want = "false"
		if b {
			want = "true"
		}
	} else {
		want = py.Strip(pyStr(cur))
	}
	var its []*etree.Element
	for _, it := range el.FindAll(F + "ChoiceList/{*}Item") {
		if choicePres(it) != "" {
			its = append(its, it)
		}
	}
	for i, it := range its {
		v := it.Find("{*}Value/{*}Value")
		t, s := "", ""
		if v != nil {
			x, _ := v.Get(xsiTypeAttr)
			t, s = lastColon(x), py.Strip(v.Text)
		}
		pres := choicePres(it)
		switch {
		case t == "decimal":
			if want != "" {
				a, ok1 := parseFloat(s)
				if !ok1 {
					continue
				}
				b, ok2 := parseFloat(strings.ReplaceAll(strings.ReplaceAll(want, ",", "."), " ", ""))
				if ok2 && a == b {
					return i
				}
			}
		case (t == "boolean" || t == "string") && s == want:
			return i
		case t == "DesignTimeRef" && want != "" && lower(py.Strip(pres)) == lower(want):
			return i
		}
	}
	return nil
}

// splitRadioValues – _split_radio_values: переключатели, разнесённые по нескольким полям с одним DataPath:
// {имя поля: выбранный вариант | nil} и {DataPath: [поля]} без варианта с пустым значением.
func splitRadioValues(root *etree.Element) (map[string]any, *py.Dict[string, []string]) {
	groups := py.NewDict[string, []*etree.Element]()
	for el := range root.Iter(F + "RadioButtonField") {
		if dp := fx(el, "DataPath"); dp != "" {
			l, _ := groups.Get(dp)
			groups.Set(dp, append(l, el))
		}
	}
	out, undecided := map[string]any{}, py.NewDict[string, []string]()
	for dp, members := range groups.All() {
		if len(members) < 2 {
			continue
		}
		chosenName, chosenI, found := noName, 0, false
	scan:
		for _, m := range members {
			for i, it := range m.FindAll(F + "ChoiceList/{*}Item") {
				if isEmptyValue(it.Find("{*}Value/{*}Value")) {
					chosenName, chosenI, found = elName(m), i, true
					break scan
				}
			}
		}
		if !found || chosenName == noName {
			var names []string
			for _, m := range members {
				names = append(names, elName(m))
			}
			undecided.Set(dp, names)
		}
		for _, m := range members {
			if found && elName(m) == chosenName && chosenName != noName {
				out[elName(m)] = chosenI
			} else {
				out[elName(m)] = nil
			}
		}
	}
	return out, undecided
}

// ---------- form_to_spec ----------

type acc2 [2]bool

type fts struct {
	root      *etree.Element
	meta      *meta.Meta
	p         *Platform
	r         *resolver
	cmdTitle  map[string]string
	cmdPic    map[string]string
	cmdRep    map[string]string
	cmdFo     map[string][]string
	base      string
	radio     map[string]any
	undecided *py.Dict[string, []string]
}

// FormToSpec – form_to_spec: Form.xml → FormSpec «как есть» с тем, что платформа делает сама (Platform); p nil –
// Platform() по умолчанию.
func FormToSpec(formXML string, m *meta.Meta, p *Platform) D {
	root := parseXML(formXML)
	if p == nil {
		p = NewPlatform(PlatformOpts{})
	}
	c := &fts{root: root, meta: m, p: p, r: newResolver(m, root, p.Fix), cmdTitle: map[string]string{},
		cmdPic: map[string]string{}, cmdRep: map[string]string{}, cmdFo: map[string][]string{}}
	if cmds := root.Find(F + "Commands"); cmds != nil {
		for _, x := range cmds.Children {
			n := elName(x)
			t := meta.Content(x.Find(F + "Title"))
			if t == "" {
				t = humanizeName(n)
			}
			c.cmdTitle[n] = t
		}
		for _, x := range cmds.Children {
			if pic := x.Find(F + "Picture"); pic != nil {
				c.cmdPic[elName(x)] = pic.FindTextOr("{*}Ref", "")
			} else {
				c.cmdPic[elName(x)] = ""
			}
		}
		for _, x := range cmds.Children {
			c.cmdRep[elName(x)] = fx(x, "Representation")
		}
		for _, x := range cmds.Children {
			c.cmdFo[elName(x)] = foList(x)
		}
	}
	c.base = m.Kind + "." + nameS(m.Name)
	c.radio, c.undecided = splitRadioValues(root)
	return c.run()
}

// foLists – опции, решающие видимость элемента: свои, реквизита объекта/ТЧ, реквизита формы, команды.
func (c *fts) foLists(el *etree.Element, dp string) [][]string {
	lists := [][]string{foList(el)}
	var parts []string
	if dp != "" {
		parts = c.r.dataPath(dp)
	}
	byObj := func(k string) []string {
		v, _ := c.p.ByObject.Get(k)
		return v
	}
	if len(parts) >= 2 && (parts[0] == "Объект" || parts[0] == "Запись") {
		if c.meta.TS.Has(parts[1]) {
			lists = append(lists, byObj(c.base+".TabularSection."+parts[1]))
			if len(parts) >= 3 {
				lists = append(lists, byObj(c.base+".TabularSection."+parts[1]+".Attribute."+parts[2]))
			}
		} else {
			lists = append(lists, byObj(c.base+".Attribute."+parts[1]))
		}
	} else if len(parts) > 0 && c.r.formAttrs.Has(parts[0]) {
		fa, _ := c.r.formAttrs.Get(parts[0])
		lists = append(lists, fa.fo)
	}
	cmd := fx(el, "CommandName")
	if strings.HasPrefix(cmd, "Form.Command.") {
		lists = append(lists, c.cmdFo[lastDot(cmd)])
	}
	return lists
}

func (c *fts) hiddenReason(el *etree.Element, dp string) string {
	name := elName(el)
	var code any
	if named(name) {
		code = c.p.codeVisible(name)
	}
	if fx(el, "Visible") == "false" && code != true {
		return "Visible=false в Form.xml"
	}
	if uv := el.Find(F + "UserVisible"); uv != nil {
		if t, _ := uv.FindText("{*}Common"); t == "false" {
			return "скрыт у пользователя по умолчанию (UserVisible)"
		}
	}
	if code == false {
		where := strOf(c.p.code("why", name))
		if strings.HasPrefix(where, "условное оформление") {
			return where
		}
		if where != "" {
			return "код при открытии формы скрывает (" + where + ")"
		}
		return "код при открытии формы скрывает"
	}
	if off := c.p.foOff(c.foLists(el, dp), name); len(off) > 0 {
		return "выключена опция: " + strings.Join(off, ", ")
	}
	return ""
}

// access – (недоступен, только просмотр) с учётом родителя: Form.xml, поверх – код при открытии.
func (c *fts) access(el *etree.Element, inh acc2) acc2 {
	name := elName(el)
	en, ro := c.p.code("enabled", name), c.p.code("readonly", name)
	return acc2{inh[0] || en == false || en == nil && fx(el, "Enabled") == "false",
		inh[1] || ro == true || ro == nil && fx(el, "ReadOnly") == "true"}
}

// shown – значение реквизита из данных сценария – поле показывает его, как форма с этими данными.
func (c *fts) shown(dp string) any {
	var parts []string
	if dp != "" {
		parts = c.r.dataPath(dp)
	}
	var key string
	switch {
	case len(parts) == 2 && (parts[0] == "Объект" || parts[0] == "Запись"):
		key = parts[1]
		if s, ok := STD[parts[1]]; ok {
			key = s[0]
		}
	case len(parts) == 2 && periodDates[parts[1]] != "" && c.r.formAttrs.Has(parts[0]):
		key = parts[0] + "." + periodDates[parts[1]] // дата стандартного периода (formcode.final_shown)
	case len(parts) == 1:
		key = parts[0]
	default:
		return nil
	}
	return get(orD(get(c.p.State, "shown")), lower(key))
}

// stdLen – длина стандартного реквизита объекта (номер, код, наименование); nil – None.
func (c *fts) stdLen(dp string) any {
	var parts []string
	if dp != "" {
		parts = c.r.dataPath(dp)
	}
	if len(parts) == 2 && (parts[0] == "Объект" || parts[0] == "Запись") && c.meta.StdLen != nil {
		if v, ok := c.meta.StdLen.Get(parts[1]); ok {
			return v
		}
	}
	return nil
}

// marked – поле с пометкой: у редактора нет вида «недоступно», она уходит в описание поля.
func marked(spec D, a acc2) D {
	if a[0] {
		return with(spec, "disabled", true)
	}
	if a[1] {
		return with(spec, "readonly", true)
	}
	return spec
}

// appearance – условное оформление поля: текст – вместо значения, в пустом поле – подсказкой; отметка
// незаполненного – у пустого поля.
func (c *fts) appearance(spec D, name string, value any) D {
	if text := c.p.code("text", name); text != nil {
		switch {
		case truthy(value):
			spec.Set("value", text)
		case spec.Has("field"):
			spec.Set("placeholder", text)
		default:
			spec.Set("value", text)
		}
	}
	if truthy(c.p.code("required", name)) && !truthy(value) && spec.Has("field") {
		spec.Set("required", true)
	}
	return spec
}

// pictureIcon – иконка редактора для картинки кнопки: своей, команды формы или стандартной команды; nil – картинки
// нет или значок не подобран; alone – кнопка только картинкой: значка нет – заглушка «picture».
func (c *fts) pictureIcon(el *etree.Element, cmd string, alone bool) any {
	ref := ""
	if pic := el.Find(F + "Picture"); pic != nil {
		ref = pic.FindTextOr("{*}Ref", "")
	}
	ref = mapEN(ref)
	if ref == "" && strings.HasPrefix(cmd, "Form.Command.") {
		ref = c.cmdPic[lastDot(cmd)]
	}
	var icon any
	if ref == "" && strings.Contains(cmd, "StandardCommand.") {
		std := lastDot(cmd)
		ref = stdCommandPictures[std]
		if ref == "" {
			ref = "std:" + std // у стандартной команды картинка своя
		}
		if v, ok := stdCommandIcons[std]; ok {
			icon = v
		}
	}
	if icon == nil {
		if v, ok := pictureIcons[ref]; ok {
			icon = v
		}
	}
	// общая картинка конфигурации (из Form.xml – CommonPicture.<имя>, из кода – БиблиотекаКартинок.<имя>)
	head, pname, _ := strings.Cut(ref, ".")
	if icon == nil && (head == "CommonPicture" || head == "БиблиотекаКартинок") && pname != "" {
		icon = c.p.PictureIcon(pname)
	}
	if icon != nil || !(alone && ref != "") {
		return icon
	}
	return "picture"
}

// picturePNG – картинка декорации: PNG общей картинки или значок стандартной картинки из спрайта; nil – неизвестна.
func (c *fts) picturePNG(el *etree.Element) []byte {
	ref := ""
	if pic := el.Find(F + "Picture"); pic != nil {
		ref = pic.FindTextOr("{*}Ref", "")
	}
	ref = mapEN(ref)
	head, pname, _ := strings.Cut(ref, ".")
	var png []byte
	if (head == "CommonPicture" || head == "БиблиотекаКартинок") && pname != "" {
		png = c.p.PicturePNG(pname)
	}
	if png == nil {
		if ic, ok := pictureIcons[ref]; ok {
			i, ok := ICONS.Get(ic)
			if !ok {
				py.Throw("KeyError", py.ReprStr(ic))
			}
			png = SpritePNG(i)
		}
	}
	return png
}

// label – подпись элемента, как её видит пользователь: заголовок, текст команды кнопки, синоним реквизита.
func (c *fts) label(el *etree.Element, title, dp string) string {
	if title != "" {
		return title
	}
	if ltag(el) == "Button" {
		b := c.button(el)
		return strOf(or(or(get(b, "button"), get(b, "note")), ""))
	}
	if dp != "" {
		l, _, _ := c.r.resolve(dp)
		return l
	}
	return ""
}

// formPrefix – re.sub(r"^Форма(?=[А-ЯЁ])", "", имя).
func formPrefix(s string) string {
	rest, ok := strings.CutPrefix(s, "Форма")
	if !ok || rest == "" {
		return s
	}
	r := []rune(rest)[0]
	if r >= 'А' && r <= 'Я' || r == 'Ё' {
		return rest
	}
	return s
}

func (c *fts) button(el *etree.Element) D {
	title := strOf(c.p.code("title", elName(el))) // заголовок из кода – важнее
	if title == "" {
		title = meta.Content(el.Find(F + "Title"))
	}
	cmd := fx(el, "CommandName")
	if title == "" && strings.HasPrefix(cmd, "Form.Command.") {
		title = c.cmdTitle[lastDot(cmd)]
	}
	if title == "" && strings.Contains(cmd, "StandardCommand.") {
		title = stdCommands[lastDot(cmd)]
	}
	if title == "" {
		title = source.Humanize(formPrefix(orName(elName(el))))
	}
	orHelp := func() string {
		if title != "" {
			return title
		}
		return "Справка"
	}
	if strings.HasSuffix(cmd, "StandardCommand.Help") {
		if fx(el, "LocationInCommandBar") == "InAdditionalSubmenu" {
			return newD("button", orHelp(), "more_only", true) // справка только в «Еще» (кадры)
		}
		return newD("button", "", "icon", "help", "right", true, "help", true, "note", orHelp())
	}
	// отображение Авто – как у команды формы (кадры: команда «Картинка» – значок, «Текст» – текст)
	shape := fx(el, "Representation")
	if shape == "" {
		shape = "Auto"
	}
	if shape == "Auto" && strings.HasPrefix(cmd, "Form.Command.") {
		shape = c.cmdRep[lastDot(cmd)]
		if shape == "" {
			shape = "Auto"
		}
	}
	ptext := ""
	if pic := el.Find(F + "Picture"); pic != nil && shape == "Picture" {
		ptext = pictureText[mapEN(pic.FindTextOr("{*}Ref", ""))]
	}
	var icon any
	if shape == "Picture" || shape == "PictureAndText" || shape == "TextPicture" {
		icon = c.pictureIcon(el, cmd, shape == "Picture" && ptext == "")
	}
	if ptext != "" && icon != nil && icon != "picture" {
		ptext = ""
	}
	var b D
	switch {
	case icon != nil && shape == "Picture":
		b = newD("button", "", "icon", icon, "note", title)
	case icon != nil:
		b = newD("button", title, "icon", icon)
	case ptext != "":
		b = newD("button", ptext, "note", title)
	default:
		b = newD("button", title)
	}
	if strings.HasSuffix(cmd, "StandardCommand.CustomizeForm") || strings.HasSuffix(cmd, "StandardCommand.ShowMultipleSelection") ||
		fx(el, "OnlyInAllActions") == "true" || fx(el, "LocationInCommandBar") == "InAdditionalSubmenu" {
		b.Set("more_only", true) // платформа выводит её только в «Еще»
	}
	// кнопка по умолчанию – выделенная (жёлтая) у платформы
	if fx(el, "DefaultButton") == "true" {
		return with(b, "primary", true)
	}
	return b
}

// btext – b.get("button") or b.get("note") or "".
func btext(b any) string { return strOf(or(or(get(b, "button"), get(b, "note")), "")) }

// noKey – {k: v for k, v in b.items() if k != key}.
func noKey(b any, key string) D { return without(b.(D), key) }

func (c *fts) buttonsOf(x *etree.Element) []any {
	it := c.conv(x, acc2{})
	if it == nil {
		return nil
	}
	return items(getOr(it, "buttons", newL()))
}

// tableBar – командная панель таблицы – как у формы: автозаполнение стандартными командами таблицы, кнопки из
// Form.xml, «Еще»; CommandBarLocation=None – панели нет.
func (c *fts) tableBar(el *etree.Element, dp string, a acc2) L {
	if fx(el, "CommandBarLocation") == "None" {
		return newL()
	}
	tacb := el.Find(F + "AutoCommandBar")
	autofill := tacb == nil || fx(tacb, "Autofill") != "false"
	excluded := map[string]bool{}
	for _, x := range el.FindAll(F + "CommandSet/" + F + "ExcludedCommand") {
		if x.Text != "" {
			excluded[x.Text] = true
		}
	}
	type stdB struct {
		c string
		b D
	}
	var std []stdB
	if autofill && c.r.listAttr != "" && dp == c.r.listAttr {
		std = []stdB{{"Create", newD("button", "Создать")}}
	} else if autofill && !(a[1] || fx(el, "ReadOnly") == "true") {
		if fx(el, "ChangeRowSet") != "false" {
			std = append(std, stdB{"Add", newD("button", "Добавить")})
		}
		if fx(el, "ChangeRowOrder") != "false" {
			std = append(std, stdB{"MoveUp", newD("button", "", "icon", "up", "note", "Переместить вверх")},
				stdB{"MoveDown", newD("button", "", "icon", "down", "note", "Переместить вниз")})
		}
	}
	var own []any
	if tacb != nil {
		for _, x := range tacb.FindAll(F + "ChildItems/*") {
			own = append(own, c.buttonsOf(x)...)
		}
	}
	var more []string
	var helps []any
	var rest []any
	for _, b := range own {
		if truthy(get(b, "more_only")) {
			more = append(more, btext(b))
		}
	}
	for _, b := range own {
		if truthy(get(b, "help")) && len(helps) == 0 {
			helps = append(helps, noKey(b, "help"))
		}
	}
	for _, b := range own {
		if !truthy(get(b, "more_only")) && !truthy(get(b, "help")) {
			rest = append(rest, b)
		}
	}
	titles := map[string]bool{}
	for _, b := range rest {
		titles[lower(btext(b))] = true
	}
	bar := newL()
	for _, s := range std {
		if !excluded[s.c] && !titles[lower(strOf(or(get(s.b, "button"), get(s.b, "note"))))] {
			bar.Append(s.b)
		}
	}
	bar.Append(rest...)
	if bar.Len() > 0 && (autofill || len(more) > 0) {
		bar.Append(helps...)
		bar.Append(moreButton(more))
	} else if bar.Len() > 0 {
		bar.Append(helps...)
	}
	return bar
}

// moreButton – кнопка «Еще» (с подсказкой, что в ней).
func moreButton(more []string) D {
	b := newD("button", "Еще", "menu", true, "right", true)
	if len(more) > 0 {
		b.Set("note", "в «Еще»: "+strings.Join(more, ", "))
	}
	return b
}

var docFields = map[string]string{"SpreadSheetDocumentField": "табличный документ", "HTMLDocumentField": "HTML-документ",
	"FormattedDocumentField": "форматированный документ", "TextDocumentField": "текстовый документ",
	"PDFDocumentField": "PDF-документ", "GraphicalSchemaField": "графическая схема",
	"GeographicalSchemaField": "географическая схема", "PlannerField": "планировщик",
	"ChartField": "диаграмма", "GanttChartField": "диаграмма Ганта", "DendrogramField": "дендрограмма"}

var serviceTags = map[string]bool{"ContextMenu": true, "ExtendedTooltip": true, "AutoCommandBar": true,
	"SearchStringAddition": true, "ViewStatusAddition": true, "SearchControlAddition": true}

// conv – элемент Form.xml → элемент FormSpec или nil (скрыт, пустой, не нужен в прототипе).
func (c *fts) conv(el *etree.Element, inh acc2) D {
	p, r := c.p, c.r
	tag := ltag(el)
	name := elName(el)
	title := strOf(p.code("title", name))
	if title == "" {
		title = meta.Content(el.Find(F + "Title"))
	}
	dp := fx(el, "DataPath")
	if dp == "" && (tag == "InputField" || tag == "LabelField" || tag == "CheckBoxField" || tag == "RadioButtonField") {
		dp = guessDP(orName(name), c.meta) // заимствованные элементы расширения без DataPath
	}
	if why := c.hiddenReason(el, dp); why != "" {
		p.hide(name, why, c.label(el, title, dp))
		for d := range el.Iter("") {
			if d == el || !named(elName(d)) {
				continue
			}
			if dt := ltag(d); serviceTags[dt] || dt == "Event" {
				continue
			}
			p.hide(elName(d), "внутри скрытого «"+nameS(name)+"»", c.label(d, meta.Content(d.Find(F+"Title")),
				fx(d, "DataPath")))
		}
		return nil
	}
	a := c.access(el, inh)
	kidsEl := el.Find(F + "ChildItems")
	// колонки таблицы разбирает сама таблица (addCols) – иначе каждая проверялась бы дважды
	kids := newL()
	if tag != "Table" && tag != "ColumnGroup" && kidsEl != nil {
		for _, x := range kidsEl.Children {
			if k := c.convNamed(x, a); truthy(k) {
				kids.Append(k)
			}
		}
	}
	nolabel := newD()
	if fx(el, "TitleLocation") == "None" {
		nolabel.Set("nolabel", true)
	}
	switch tag {
	case "Pages":
		for _, k := range *kids {
			if has(k, "_page") && !truthy(idx(k, "items")) {
				p.hide(strOf(idx(k, "_name")), "на странице не осталось видимых элементов", "")
			}
		}
		pages := newL()
		for _, k := range *kids {
			if truthy(get(k, "items")) {
				pages.Append(newD("title", idx(k, "_page"), "name", idx(k, "_name"), "items", idx(k, "items")))
			}
		}
		if pages.Len() == 0 {
			p.hide(name, "нет видимых страниц", "")
			return nil
		}
		spec := newD("pages", pages, "active", 0)
		cur := p.code("page", name)
		for i, pg := range *pages {
			if pyEq(idx(pg, "name"), cur) {
				spec.Set("active", i)
				break
			}
		}
		sw := p.code("switch", name)
		var on bool
		if sw == nil {
			on = fx(el, "PagesRepresentation") == "None"
		} else {
			on = truthy(sw)
		}
		if on {
			spec.Set("switch", true) // страницы без закладок: видна одна, переключает код
		}
		return spec
	case "Page":
		// группировка страницы (Group): горизонтальная – содержимое рядом, как у горизонтальной группы
		grp := fx(el, "Group")
		if grp == "" {
			grp = "Vertical"
		}
		if strings.Contains(grp, "Horizontal") && kids.Len() > 1 {
			kids = newL(newD("row", kids, "wrap", grp == "HorizontalIfPossible"))
		}
		pt := title
		if pt == "" {
			pt = source.Humanize(orName(name))
		}
		return newD("_page", pt, "_name", nameV(name), "items", kids)
	case "CommandBar", "ButtonGroup", "Popup":
		btns := newL()
		for _, k := range *kids {
			btns.Append(items(getOr(k, "buttons", newL()))...)
		}
		if tag == "CommandBar" {
			// командная панель в теле формы – как панель формы: «только в Еще» – в «Еще», справка – «?» справа
			var more []string
			var helps []any
			nb := newL()
			for _, b := range *btns {
				if truthy(get(b, "more_only")) {
					more = append(more, btext(b))
				}
				if truthy(get(b, "help")) && len(helps) == 0 {
					helps = append(helps, noKey(b, "help"))
				}
				if !truthy(get(b, "more_only")) && !truthy(get(b, "help")) {
					nb.Append(b)
				}
			}
			nb.Append(helps...)
			btns = nb
			if len(more) > 0 {
				btns.Append(newD("button", "Еще", "menu", true, "right", true, "note", "в «Еще»: "+strings.Join(more, ", ")))
			}
		}
		if tag == "Popup" {
			// подменю: Картинка – значок и ▾; Авто, Картинка и текст – значок, текст и ▾; без значка или Текст –
			// текст и ▾
			t := title
			if t == "" {
				t = source.Humanize(orName(name))
			}
			if btns.Len() == 0 {
				var names []string
				for d := range el.Iter("") {
					if n := elName(d); named(n) {
						names = append(names, n)
					}
				}
				if p.mayReceive(names) == false {
					// подменю без видимых кнопок платформа не показывает; код не добавлял сюда элементов
					p.hide(name, "в подменю нет видимых кнопок", t)
					return nil
				}
			}
			if btns.Len() > 0 {
				all := true
				for _, b := range *btns {
					if !truthy(get(b, "more_only")) {
						all = false
						break
					}
				}
				if all {
					// всё известное содержимое – только в «Еще»: подменю на панели нет, оно в «Еще»
					return newD("buttons", newL(newD("button", t, "menu", true, "more_only", true)))
				}
			}
			shape := fx(el, "Representation")
			if shape == "" {
				shape = "Auto"
			}
			var icon any
			if shape != "Text" {
				icon = c.pictureIcon(el, "", shape == "Picture")
			}
			if icon != nil && shape == "Picture" {
				return newD("buttons", newL(newD("button", "", "icon", icon, "menu", true, "note", t)))
			}
			b := newD("button", t, "menu", true)
			if icon != nil {
				b.Set("icon", icon)
			}
			return newD("buttons", newL(b))
		}
		if btns.Len() == 0 {
			return nil
		}
		// командная панель тянется по ширине и уводит не влезшее в «Еще»; группа кнопок – своей ширины; панель,
		// прижатая вправо, и панель с HorizontalStretch=false – своей ширины, но в тесном ряду тоже уводит в «Еще»
		right := fx(el, "HorizontalLocation") == "Right"
		out := newD("buttons", btns)
		if tag == "CommandBar" {
			out.Set("bar", true)
			if right || fx(el, "HorizontalStretch") == "false" {
				out.Set("natural", true)
			}
		}
		return out
	case "UsualGroup":
		if kids.Len() == 0 {
			p.hide(name, "в группе нет видимых элементов", "")
			return nil
		}
		grp := fx(el, "Group")
		if grp == "" {
			grp = "HorizontalIfPossible"
		}
		var body D
		if strings.Contains(grp, "Horizontal") {
			body = newD("row", kids, "wrap", grp == "HorizontalIfPossible")
		} else {
			body = newD("col", kids)
		}
		// выравнивание содержимого группы (HorizontalAlign) и растягивание самой группы (HorizontalStretch)
		if ha := fx(el, "HorizontalAlign"); ha == "Right" || ha == "Center" {
			body.Set("align", strings.ToLower(ha))
		}
		stretch := fx(el, "HorizontalStretch") == "true"
		show := fx(el, "ShowTitle") != "false"
		rep := fx(el, "Representation")
		if title != "" && show && (fx(el, "Behavior") == "Collapsible" ||
			rep == "NormalSeparation" || rep == "StrongSeparation" || rep == "WeakSeparation") {
			col := p.code("collapsed", name)
			var collapsed any = col
			if col == nil {
				collapsed = fx(el, "Collapsed") == "true"
			}
			out := newD("group", title, "collapsed", collapsed, "items", newL(body))
			if stretch {
				out.Set("stretch", true)
			}
			return out
		}
		if title != "" && show {
			// заголовок группы без рамки (ShowTitle по умолчанию включён) – строкой над её содержимым
			out := newD("col", newL(newD("label", title, "group_title", true), body))
			if stretch {
				out.Set("stretch", true)
			}
			return out
		}
		out := dcopy(body)
		if stretch {
			out.Set("stretch", true)
		}
		return out
	case "InputField":
		return c.inputField(el, name, title, dp, a, nolabel)
	case "CheckBoxField":
		lab := title
		if lab == "" {
			lab, _, _ = r.resolve(dp)
		}
		spec := merge(newD("check", lab), nolabel)
		if c.shown(dp) == true {
			spec.Set("value", true)
		}
		return marked(spec, a)
	case "RadioButtonField":
		opts := newL()
		for _, i := range el.FindAll(F + "ChoiceList/{*}Item") {
			if o := choicePres(i); o != "" {
				opts.Append(o)
			}
		}
		if opts.Len() == 0 {
			opts = newL("Вариант 1", "Вариант 2")
		}
		lab := title
		if lab == "" {
			lab, _, _ = r.resolve(dp)
		}
		spec := merge(newD("radio", lab, "options", opts), nolabel)
		if fx(el, "RadioButtonType") == "Tumbler" {
			spec.Set("tumbler", true)
		}
		if v, ok := c.radio[name]; ok {
			spec.Set("value", v) // nil – вариант этого поля не выбран
		} else if i := radioIndex(el, c.shown(dp)); i != nil {
			spec.Set("value", i) // вариант со значением реквизита (код, данные, ввод)
		}
		return marked(spec, a)
	case "LabelField":
		// поле надписи – как поле ввода без рамки: заголовок в колонке заголовков группы, значение – текстом
		lab, t, at := "", "string", (*fattr)(nil)
		if dp != "" {
			lab, t, at = r.resolve(dp)
		}
		v := or(p.code("text", name), c.shown(dp))
		w := fieldWidth(el, t, at, p.DescLen, c.stdLen(dp), true)
		if title != "" {
			lab = title
		}
		val := any("\u2026")
		if s, ok := v.(string); ok && s != "" {
			val = s
		}
		plain := "text"
		if fx(el, "Hyperlink") == "true" {
			plain = "link"
		}
		spec := merge(newD("field", lab, "value", val, "type", t, "plain", plain), nolabel)
		if truthy(w) {
			spec.Set("width", w)
		}
		return spec
	case "LabelDecoration":
		// HorizontalStretch – надпись забирает свободную ширину ряда; пустая – распорка; VerticalStretch – свободную
		// высоту группы
		st := newD()
		if fx(el, "HorizontalStretch") == "true" {
			st.Set("stretch", true)
		}
		if fx(el, "VerticalStretch") == "true" {
			st.Set("vstretch", true)
		}
		tel := el.Find(F + "Title")
		if title != "" && tel != nil {
			if f, _ := tel.Get("formatted"); f == "true" {
				parts := newL()
				for _, x := range formatted(title) {
					if x.link {
						parts.Append(newD("link", x.text))
					} else {
						parts.Append(newD("label", x.text))
					}
				}
				if parts.Len() == 0 {
					return nil
				}
				if parts.Len() == 1 {
					return merge((*parts)[0].(D), st)
				}
				return merge(newD("row", parts), st)
			}
		}
		if title != "" && fx(el, "Hyperlink") == "true" {
			return merge(newD("link", title), st)
		}
		if title != "" || st.Len() > 0 {
			return merge(newD("label", title), st)
		}
		return nil
	case "PictureDecoration":
		// картинка (РазмерКартинки): «Авто» и «Реальный размер» – своего размера, «По размеру шрифта» – 16 px,
		// пропорционально или растянуть – в рамке заданных ширины и высоты (символ ≈ 10 px, строка ≈ 20 px)
		png := c.picturePNG(el)
		w, h, ok := PNGSize(png)
		if !ok || w == 0 || h == 0 {
			return nil
		}
		mode := fx(el, "PictureSize")
		if mode == "" {
			mode = "AutoSize"
		}
		cw, cwOK := charsOf(el, "Width")
		chh, chOK := charsOf(el, "Height")
		if mode == "ByFontSize" {
			w, h = max(1, roundF(float64(w)*16/float64(h))), 16
		} else if (mode == "Proportionally" || mode == "Stretch" || mode == "Tile") && cwOK && chOK {
			w, h = int(cw*charW), int(chh*20)
		}
		spec := newD("image", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(png), "width", w,
			"height", max(h, 32))
		if title != "" {
			spec.Set("note", title)
		}
		return spec
	case "Button":
		b := c.button(el)
		if fx(el, "Type") == "Hyperlink" { // кнопка-гиперссылка в теле формы – ссылкой
			return newD("link", btext(b))
		}
		return newD("buttons", newL(b))
	case "Table", "ColumnGroup":
		return c.table(el, tag, name, title, dp, kidsEl, a)
	}
	if lab, ok := docFields[tag]; ok {
		return c.docField(el, tag, lab, name, title, dp, a)
	}
	return nil // картинки, декорации-картинки, служебные дополнения – в прототипе не нужны
}

func (c *fts) inputField(el *etree.Element, name, title, dp string, a acc2, nolabel D) D {
	p := c.p
	lab, t, at := c.r.resolve(dp)
	if title != "" {
		lab = title
	}
	// многострочный режим: свой у поля или, если не задан, – у реквизита метаданных
	ml, mlOK := fxOK(el, "MultiLine")
	if ml == "true" || !mlOK && t == "string" && at != nil && at.MultiLine {
		lines := clampInt(fx(el, "Height"), 2, 1, 6)
		v := or(c.shown(dp), "")
		// заголовок многострочного поля – слева, в колонке заголовков группы; сверху – только при Top
		spec := merge(newD("memo", lab, "value", v, "lines", lines), nolabel)
		if fx(el, "TitleLocation") != "Top" {
			spec.Set("title_left", true)
		}
		if mw := fieldWidth(el, "string", at, p.DescLen, c.stdLen(dp), false); truthy(mw) {
			spec.Set("width", mw)
		} else if b := basisOf(el, fieldPad); truthy(b) {
			spec.Set("basis", b)
		}
		return marked(c.appearance(spec, name, v), a)
	}
	if t == "bool" {
		spec := merge(newD("check", lab), nolabel)
		if c.shown(dp) == true {
			spec.Set("value", true)
		}
		return marked(spec, a)
	}
	extra := dcopy(nolabel)
	if fx(el, "TitleLocation") == "Top" {
		extra.Set("title_top", true) // заголовок над полем
	}
	if fx(el, "ToolTipRepresentation") == "Button" {
		extra.Set("hint", true) // «?» справа от поля: подсказка по кнопке
	}
	if w := fieldWidth(el, t, at, p.DescLen, c.stdLen(dp), false); truthy(w) {
		extra.Set("width", w)
	} else if b := basisOf(el, fieldPad); truthy(b) {
		extra.Set("basis", b) // тянется, ширина из формы – доля в ряду
	}
	if fx(el, "ListChoiceMode") == "true" && (t == "string" || t == "number" || t == "ref") {
		t = "enum" // выбор из списка – выпадающий список
	}
	if hint := meta.Content(el.Find(F + "InputHint")); hint != "" && t != "date" && t != "datetime" {
		extra.Set("placeholder", hint) // пустая дата показывает маску, не подсказку (кадры)
	}
	var v any = ""
	if s, ok := c.shown(dp).(string); ok {
		v = s
	}
	var types []string
	virtual := false
	if at != nil {
		types, virtual = at.Types, at.virtual
	}
	extra.Set("field_buttons", fieldButtons(el, t, types, virtual, a[1]))
	return marked(c.appearance(merge(newD("field", lab, "value", v, "type", t), extra), name, v), a)
}

func (c *fts) docField(el *etree.Element, tag, kindName, name, title, dp string, a acc2) D {
	// поле документа: содержимое строит код – рамка поля с видом документа
	lab := ""
	if fx(el, "TitleLocation") != "None" {
		lab = title
		if lab == "" && dp != "" {
			lab, _, _ = c.r.resolve(dp)
		}
	}
	lines := clampInt(fx(el, "Height"), 6, 3, 8)
	// надпись состояния поверх поля, которую поставил код; поле тянется по высоте и ширине (по умолчанию): Width –
	// его доля в ряду; не тянется – ширина Width
	status := c.p.code("status", name)
	fixed := fx(el, "HorizontalStretch") == "false"
	spec := newD("memo", lab, "value", "<"+kindName+">", "lines", lines)
	if b := basisOf(el, 0); truthy(b) {
		if fixed {
			spec.Set("width", b)
		} else {
			spec.Set("basis", b)
		}
	}
	if tag == "SpreadSheetDocumentField" {
		spec.Set("doc", "spreadsheet")
	}
	if s, ok := status.(string); ok {
		spec.Set("status", s)
	}
	if fx(el, "VerticalStretch") != "false" {
		spec.Set("vstretch", true)
	}
	return marked(spec, a)
}

func (c *fts) table(el *etree.Element, tag, name, title, dp string, kidsEl *etree.Element, a acc2) D {
	p, r := c.p, c.r
	cols, paths := newL(), newL()
	var addCols func(container *etree.Element, groupTitle string)
	addCols = func(container *etree.Element, groupTitle string) {
		if container == nil {
			return
		}
		for _, cl := range container.Children {
			ctag := ltag(cl)
			if serviceTags[ctag] {
				continue
			}
			cdp := fx(cl, "DataPath")
			if cdp == "" && (ctag == "InputField" || ctag == "LabelField" || ctag == "CheckBoxField") {
				cdp = guessColDP(el, cl, dp, c.meta, r)
			}
			if cwhy := c.hiddenReason(cl, cdp); cwhy != "" {
				p.hide(elName(cl), cwhy, c.label(cl, meta.Content(cl.Find(F+"Title")), cdp))
				continue
			}
			if ctag == "ColumnGroup" {
				// заголовок группы колонок виден в шапке только при явном ShowInHeader=true
				gtitle := ""
				if fx(cl, "ShowInHeader") == "true" {
					gtitle = meta.Content(cl.Find(F + "Title"))
				}
				if gtitle == "" {
					gtitle = groupTitle
				}
				addCols(cl.Find(F+"ChildItems"), gtitle)
				continue
			}
			if cdp == "" {
				continue
			}
			clab, ctype, _ := r.resolve(cdp)
			ct := strOf(p.code("title", elName(cl)))
			if ct == "" {
				ct = meta.Content(cl.Find(F + "Title"))
			}
			if ct == "" {
				ct = clab
			}
			wt, wOK := fxOK(cl, "Width")
			cw := pxChars(wt, wOK, 10)
			// растягивается ли колонка по ширине таблицы: явно – HorizontalStretch, иначе строки и ссылки
			// растягиваются, числа, даты, флажки держат свою ширину
			hs, hsOK := fxOK(cl, "HorizontalStretch")
			fixed := hsOK && hs == "false" || !hsOK && (ctype == "number" || ctype == "date" || ctype == "datetime" ||
				ctype == "bool" || ctag == "CheckBoxField")
			col := newD("title", ct)
			if groupTitle != "" {
				col.Set("group", groupTitle)
			}
			if truthy(cw) {
				col.Set("width", cw)
			}
			if fixed {
				col.Set("fixed", true)
			}
			cols.Append(col)
			paths.Append(Tuple{cdp, ctag == "CheckBoxField"})
		}
	}
	addCols(kidsEl, "")
	if tag == "ColumnGroup" || cols.Len() == 0 {
		return nil
	}
	spec := newD("table", nameV(name), "title", title, "columns", cols, "rows", newL(), "visible_rows", 4)
	p.TablePaths.Set(name, Tuple{dp, paths})
	if bar := c.tableBar(el, dp, a); bar.Len() > 0 {
		spec.Set("toolbar", bar)
	}
	return spec
}

func (c *fts) convNamed(el *etree.Element, inh acc2) any {
	it := c.conv(el, inh)
	if it == nil {
		return nil
	}
	var out any = it
	if n := elName(el); named(n) && !it.Has("_page") && !it.Has("buttons") {
		if !it.Has("name") {
			it.Set("name", n)
		}
	}
	if !it.Has("_page") {
		if text, pos, ok := tip(el); ok {
			if it.Has("field") {
				it.Set("tip", text)
				it.Set("tip_pos", pos)
			} else if pos == "right" {
				out = newD("row", newL(it, newD("label", text)))
			} else {
				out = newD("col", newL(it, newD("label", text)))
			}
		}
	}
	d := out.(D)
	if !d.Has("_page") && fx(el, "HorizontalLocation") == "Right" {
		d.Set("hpos", "right") // положение по горизонтали «Право»: к правому краю группы
	}
	return d
}

func (c *fts) run() D {
	p, root := c.p, c.root
	top := acc2{false, get(p.State, "form_readonly") == true} // ТолькоПросмотр формы – у всех полей
	body := newL()
	if itemsEl := root.Find(F + "ChildItems"); itemsEl != nil {
		for _, x := range itemsEl.Children {
			if it := c.convNamed(x, top); truthy(it) {
				body.Append(it)
			}
		}
	}
	// пустые обёртки row/col из одного элемента разворачиваем
	for i, it := range *body {
		(*body)[i] = unwrap(it.(D))
	}
	if grp := fx(root, "Group"); strings.Contains(or2(grp, "Vertical"), "Horizontal") && body.Len() > 1 {
		body = newL(newD("row", body, "wrap", grp == "HorizontalIfPossible")) // группировка формы
	}
	p.Disabled, p.ReadOnly = marks(*body)
	isList := c.r.hasList
	kind := c.meta.Kind
	acb := root.Find(F + "AutoCommandBar")
	// автозаполнение командной панели формы: стандартные команды (кроме исключённых), «?» справки у правого края,
	// остальное – в «Еще». Без автозаполнения – только кнопки из Form.xml
	autofill := acb == nil || fx(acb, "Autofill") != "false"
	excluded := map[string]bool{}
	for _, x := range root.FindAll(F + "CommandSet/" + F + "ExcludedCommand") {
		if x.Text != "" {
			excluded[x.Text] = true
		}
	}
	type stdB struct {
		c string
		b D
	}
	var stdAll []stdB
	switch {
	case isList:
		stdAll = []stdB{{"Create", newD("button", "Создать", "primary", true)}}
	case kind == "Document":
		stdAll = []stdB{{"PostAndClose", newD("button", "Провести и закрыть", "primary", true)},
			{"Write", newD("button", "Записать")}, {"Post", newD("button", "Провести")}}
	case kind == "Catalog" || kind == "ChartOfCharacteristicTypes" || kind == "ChartOfAccounts" ||
		kind == "InformationRegister" || kind == "ExchangePlan":
		stdAll = []stdB{{"WriteAndClose", newD("button", "Записать и закрыть", "primary", true)},
			{"Write", newD("button", "Записать")}}
	}
	var std []any
	for _, s := range stdAll {
		if autofill && !excluded[s.c] {
			std = append(std, s.b)
		}
	}
	var own []any
	if acb != nil {
		for _, x := range acb.FindAll(F + "ChildItems/*") {
			own = append(own, c.buttonsOf(x)...)
		}
	}
	var helps, rest []any
	var more []string
	for _, b := range own {
		if truthy(get(b, "help")) {
			helps = append(helps, b)
		}
	}
	for _, b := range own {
		if truthy(get(b, "more_only")) {
			more = append(more, btext(b))
		}
	}
	for _, b := range own {
		if !truthy(get(b, "help")) && !truthy(get(b, "more_only")) {
			rest = append(rest, b)
		}
	}
	own = rest
	if autofill && len(helps) == 0 && !excluded["Help"] {
		helps = []any{newD("button", "", "icon", "help", "right", true, "note", "Справка")}
	}
	key := func(b any) string { return lower(btext(b)) } // у кнопки-иконки текста нет – сравниваем по подсказке
	// типовые формы кладут стандартные команды в панель явно – тогда свои не добавляем
	titles := map[string]bool{}
	ownPrimary := false
	for _, b := range own {
		titles[key(b)] = true
		if truthy(get(b, "primary")) {
			ownPrimary = true
		}
	}
	if ownPrimary { // своя кнопка по умолчанию – стандартная не выделяется
		for i, b := range std {
			std[i] = noKey(b, "primary")
		}
	}
	var commands []any
	for _, b := range std {
		if !titles[key(b)] {
			commands = append(commands, b)
		}
	}
	commands = append(commands, own...)
	anyPrimary := false
	for _, x := range commands {
		if truthy(get(x, "primary")) {
			anyPrimary = true
			break
		}
	}
	seen := map[string]bool{}
	uniq := newL()
	for _, b := range commands {
		k := key(b)
		if seen[k] {
			continue
		}
		seen[k] = true
		if (k == "провести и закрыть" || k == "записать и закрыть") && !anyPrimary {
			b = with(b.(D), "primary", true)
		}
		uniq.Append(b)
	}
	// справа: «?» у самого края, левее – «Еще»; «Еще» есть, когда в нём что-то, чего нет на панели
	cmds := uniq
	if len(helps) > 0 {
		cmds.Append(noKey(helps[0], "help"))
	}
	if autofill || len(more) > 0 {
		cmds.Append(moreButton(more))
	}
	if fx(root, "CommandBarLocation") == "None" {
		cmds = newL() // командной панели у формы нет
	}
	hiddenNames := map[string]bool{}
	for _, h := range *p.Hidden {
		hiddenNames[strOf(idx(h, "name"))] = true
	}
	for dp, names := range c.undecided.All() {
		vis := false
		for _, n := range names {
			if n == noName || !hiddenNames[n] {
				vis = true
				break
			}
		}
		if vis {
			p.Notes = append(p.Notes, "переключатель «"+dp+"»: ни один вариант не пустое значение – вариант ставит код "+
				"формы по данным; выбери его в сценарии: set «"+nameS(names[0])+"», props {\"value\": 0}, \"mark\": false")
		}
	}
	spec := newD("title", windowTitle(root, c.meta, p, isList), "commands", cmds, "body", body)
	if p.Hidden.Len() > 0 {
		spec.Set("auto_hidden", p.Hidden)
	}
	return spec
}

func or2(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

var tipShown = map[string]string{"ShowRight": "right", "ShowLeft": "right", "ShowTop": "bottom", "ShowBottom": "bottom"}

// tip – _tip: расширенная подсказка, которую платформа рисует текстом рядом с элементом: (текст, right | bottom).
func tip(el *etree.Element) (string, string, bool) {
	pos := tipShown[fx(el, "ToolTipRepresentation")]
	if pos == "" {
		return "", "", false
	}
	var t *etree.Element
	if et := el.Find(F + "ExtendedTooltip"); et != nil {
		t = et.Find(F + "Title")
	}
	text := meta.Content(t)
	if text != "" {
		if f, _ := t.Get("formatted"); f == "true" {
			var xs []string
			for _, x := range formatted(text) {
				xs = append(xs, x.text)
			}
			text = strings.Join(xs, " ")
		}
	}
	if text == "" {
		text = meta.Content(el.Find(F + "ToolTip"))
	}
	if text == "" {
		return "", "", false
	}
	return text, pos, true
}

var (
	objectKinds = []string{"Catalog", "ChartOfCharacteristicTypes", "ChartOfAccounts", "ChartOfCalculationTypes", "ExchangePlan"}
	docKinds    = []string{"Document", "BusinessProcess", "Task"}
)

// windowTitle – _window_title: заголовок окна, как его строит платформа (автозаголовок списка, нового и
// записанного объекта; заголовок формы при АвтоЗаголовок – перед представлением через двоеточие).
func windowTitle(root *etree.Element, m *meta.Meta, p *Platform, isList bool) string {
	own := strOf(get(p.State, "form_title"))
	if own == "" {
		own = meta.Content(root.Find(F + "Title"))
	}
	autoOn := get(p.State, "form_autotitle")
	if autoOn == nil {
		autoOn = fx(root, "AutoTitle") != "false"
	}
	kind, syn := m.Kind, m.Synonym
	shown := orD(get(p.State, "shown"))
	if isList {
		return firstS(own, m.ExtListPres, m.ListPres, syn)
	}
	hasMain := false
	for _, a := range root.FindAll(F + "Attributes/" + F + "Attribute") {
		if fx(a, "MainAttribute") == "true" {
			hasMain = true
			break
		}
	}
	if !(slices.Contains(docKinds, kind) || slices.Contains(objectKinds, kind)) || !hasMain {
		// у формы без основного реквизита (общая форма, открытая для объекта) автозаголовка объекта нет
		return firstS(own, syn)
	}
	obj := firstS(m.ExtObjectPres, m.ObjectPres, syn)
	sh := func(k, def string) string {
		if v := get(shown, k); truthy(v) {
			return pyStr(v)
		}
		return def
	}
	var auto string
	switch {
	case !truthy(get(p.State, "existing")):
		auto = obj + " (создание)"
	case slices.Contains(docKinds, kind):
		auto = firstS(m.ObjectPres, syn) + " " + sh("номер", "<Номер>") + " от " + sh("дата", "<Дата>")
	case m.DefaultPres == "AsCode" || !m.Description:
		auto = sh("код", "<Код>") + " (" + obj + ")"
	default:
		auto = sh("наименование", "<Наименование>") + " (" + obj + ")"
	}
	if own != "" && truthy(autoOn) {
		return own + ": " + auto
	}
	return firstS(own, auto)
}

func firstS(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return xs[len(xs)-1]
}

func guessDP(name string, m *meta.Meta) string {
	if _, ok := STD[name]; ok || m.Attrs.Has(name) {
		return "Объект." + name
	}
	return name
}

// guessColDP – колонка без DataPath (заимствована расширением): путь по имени таблицы и колонки.
func guessColDP(tableEl, colEl *etree.Element, tableDP string, m *meta.Meta, r *resolver) string {
	tname, cname := orName(elName(tableEl)), orName(elName(colEl))
	if strings.HasPrefix(cname, tname) && len(cname) > len(tname) {
		cname = cname[len(tname):]
	}
	if tableDP != "" {
		return tableDP + "." + cname
	}
	if m.TS.Has(tname) {
		return "Объект." + tname + "." + cname
	}
	if r.listAttr != "" && tname == r.listAttr {
		return r.listAttr + "." + cname
	}
	return cname
}

// marks – _marks: (недоступных, только просмотр) полей в итоговой форме.
func marks(its []any) (int, int) {
	dis, ro := 0, 0
	for _, it := range its {
		if truthy(get(it, "disabled")) {
			dis++
		}
		if truthy(get(it, "readonly")) {
			ro++
		}
		var subs []any
		for _, k := range []string{"row", "col", "items"} {
			if has(it, k) {
				subs = append(subs, idx(it, k))
			}
		}
		for _, pg := range items(getOr(it, "pages", newL())) {
			subs = append(subs, idx(pg, "items"))
		}
		for _, s := range subs {
			a, b := marks(items(s))
			dis, ro = dis+a, ro+b
		}
	}
	return dis, ro
}

func unwrap(item D) D {
	for _, k := range []string{"row", "col"} {
		if item.Has(k) && pyLen(idx(item, k)) == 1 && item.Len() == 1 {
			return unwrap(items(idx(item, k))[0].(D))
		}
	}
	return item
}

// ---------- дерево элементов после кода формы ----------

type enumPair struct{ names, xml string }

// newTags – вид элемента, созданного кодом (свойство Вид) → тег Form.xml; вид не задан – вид по умолчанию.
var newTags = map[string]struct {
	def   string
	kinds []enumPair
}{
	"field": {"InputField", []enumPair{{"полеввода inputfield", "InputField"}, {"полефлажка checkboxfield", "CheckBoxField"},
		{"поленадписи labelfield", "LabelField"}, {"полепереключателя radiobuttonfield", "RadioButtonField"},
		{"полекартинки picturefield", "PictureField"},
		{"полетабличногодокумента spreadsheetdocumentfield", "SpreadSheetDocumentField"},
		{"полетекстовогодокумента textdocumentfield", "TextDocumentField"},
		{"полеhtmlдокумента htmldocumentfield", "HTMLDocumentField"},
		{"полекалендаря calendarfield", "CalendarField"},
		{"полеиндикатора progressbarfield", "ProgressBarField"},
		{"полеполосырегулирования trackbarfield", "TrackBarField"},
		{"полепериода periodfield", "PeriodField"},
		{"полеформатированногодокумента formatteddocumentfield", "FormattedDocumentField"}}},
	"group": {"UsualGroup", []enumPair{{"обычнаягруппа usualgroup", "UsualGroup"}, {"страницы pages", "Pages"},
		{"страница page", "Page"}, {"команднаяпанель commandbar", "CommandBar"}, {"подменю popup", "Popup"},
		{"группакнопок buttongroup", "ButtonGroup"}, {"группаколонок columngroup", "ColumnGroup"}}},
	"decoration": {"LabelDecoration", []enumPair{{"надпись label", "LabelDecoration"}, {"картинка picture", "PictureDecoration"}}},
	"button":     {"Button", nil},
	"table":      {"Table", nil},
}

var buttonTypes = []enumPair{{"обычнаякнопка usualbutton", "UsualButton"},
	{"кнопкакоманднойпанели commandbarbutton", "CommandBarButton"}, {"гиперссылка hyperlink", "Hyperlink"},
	{"гиперссылкакоманднойпанели commandbarhyperlink", "CommandBarHyperlink"}}

var bars = []string{"CommandBar", "AutoCommandBar", "Popup", "ButtonGroup"}

const (
	propPlain = iota
	propEnum
	propPicture
	propText
)

type newProp struct {
	tag    string
	kind   int
	values []enumPair
}

// newProps – свойство элемента → (тег Form.xml, значения перечисления по-русски и по-английски → значение XML).
var newProps = map[string]newProp{
	"путькданным": {"DataPath", propPlain, nil},
	"группировка": {"Group", propEnum, []enumPair{{"вертикальная vertical", "Vertical"}, {"горизонтальная horizontal", "Horizontal"},
		{"горизонтальнаяесливозможно horizontalifpossible", "HorizontalIfPossible"},
		{"горизонтальнаявсегда всегдагоризонтальная alwayshorizontal", "AlwaysHorizontal"}}},
	"отображениезаголовка": {"ShowTitle", propPlain, nil}, "отображатьзаголовок": {"ShowTitle", propPlain, nil},
	"положениезаголовка": {"TitleLocation", propEnum, []enumPair{{"нет none", "None"}, {"лево left", "Left"},
		{"право right", "Right"}, {"верх top", "Top"}, {"низ bottom", "Bottom"}, {"авто auto", "Auto"}}},
	"отображение": {"Representation", propEnum, []enumPair{{"нет none", "None"}, {"слабоевыделение weakseparation", "WeakSeparation"},
		{"обычноевыделение normalseparation", "NormalSeparation"}, {"сильноевыделение strongseparation", "StrongSeparation"},
		{"картинка picture", "Picture"}, {"текст text", "Text"}, {"картинкаитекст picturetext", "PictureAndText"},
		{"авто auto", "Auto"}}},
	"картинка": {"Picture", propPicture, nil},
	"отображениеподсказки": {"ToolTipRepresentation", propEnum, []enumPair{{"нет none", "None"}, {"кнопка button", "Button"},
		{"показыватьснизу showbottom", "ShowBottom"}, {"показыватьсверху showtop", "ShowTop"},
		{"показыватьслева showleft", "ShowLeft"}, {"показыватьсправа showright", "ShowRight"}, {"авто auto", "Auto"}}},
	"горизонтальноеположение": {"HorizontalAlign", propEnum, []enumPair{{"лево left", "Left"}, {"центр center", "Center"},
		{"право right", "Right"}, {"авто auto", "Auto"}}},
	"ширина": {"Width", propPlain, nil}, "высота": {"Height", propPlain, nil}, "максимальнаяширина": {"MaxWidth", propPlain, nil},
	"автомаксимальнаяширина": {"AutoMaxWidth", propPlain, nil}, "растягиватьпогоризонтали": {"HorizontalStretch", propPlain, nil},
	"гиперссылка": {"Hyperlink", propPlain, nil}, "многострочныйрежим": {"MultiLine", propPlain, nil},
	"режимвыбораизсписка": {"ListChoiceMode", propPlain, nil},
	"подсказка":           {"ToolTip", propText, nil}, "подсказкаввода": {"InputHint", propText, nil},
	"имякоманды":   {"CommandName", propPlain, nil},
	"кнопкавыбора": {"ChoiceButton", propPlain, nil}, "кнопкаочистки": {"ClearButton", propPlain, nil},
	"кнопкавыпадающегосписка": {"DropListButton", propPlain, nil}, "кнопкаоткрытия": {"OpenButton", propPlain, nil},
	"кнопкарегулирования": {"SpinButton", propPlain, nil},
}

// enumXML – _enum_xml: значение системного перечисления («перечисление.значение») → значение Form.xml; "" – нет.
func enumXML(v any, values []enumPair) string {
	s := pyStr(v)
	name := lower(s[strings.LastIndexByte(s, '.')+1:])
	for _, x := range values {
		if slices.Contains(strings.Fields(x.names), name) {
			return x.xml
		}
	}
	return ""
}

// newElement – _new_element: элемент Form.xml для элемента, который создал код (formcode.Engine.tree).
func newElement(rec any, parentTag string) *etree.Element {
	props := orD(get(rec, "props"))
	kind := strOf(idx(rec, "kind"))
	nt, ok := newTags[kind]
	if !ok {
		py.Throw("KeyError", pyRepr(idx(rec, "kind")))
	}
	tag := ""
	if props.Has("вид") && nt.kinds != nil {
		tag = enumXML(idx(props, "вид"), nt.kinds)
	}
	if kind == "group" && parentTag == "Pages" && tag == "" {
		tag = "Page" // в группе-страницах платформа держит только страницы: вид не вычислен – страница
	}
	el := &etree.Element{Tag: F + or2(tag, nt.def), Attrib: []etree.Attr{{Name: "name", Value: pyStr(idx(rec, "name"))},
		{Name: "id", Value: "-1"}}}
	if kind == "button" {
		bk := ""
		if props.Has("вид") {
			bk = enumXML(idx(props, "вид"), buttonTypes)
		}
		if bk == "" {
			bk = "UsualButton"
			if slices.Contains(bars, parentTag) {
				bk = "CommandBarButton"
			}
		}
		etree.SubElement(el, F+"Type").Text = bk
	}
	setProps(el, props)
	return el
}

func removeEl(parent, c *etree.Element) {
	if !parent.Remove(c) {
		py.Throw("ValueError", "list.remove(x): x not in list")
	}
}

// setProps – _set_props: свойства, которые код поставил элементу, → теги Form.xml (прежнее значение заменяется).
func setProps(el *etree.Element, props D) {
	for key, value := range props.All() {
		np, ok := newProps[key]
		if !ok {
			continue
		}
		old := el.Find(F + np.tag)
		switch np.kind {
		case propPicture: // картинка из библиотеки, которую поставил код: имя, как в коде
			if s, ok := value.(string); ok && strings.HasPrefix(s, "картинка:") {
				if old != nil {
					removeEl(el, old)
				}
				_, after, _ := strings.Cut(s, ":")
				etree.SubElement(etree.SubElement(el, F+np.tag), readableRef).Text = "БиблиотекаКартинок." + after
			}
			continue
		case propText:
			if s, ok := value.(string); ok && s != "" {
				if old != nil {
					removeEl(el, old)
				}
				item := etree.SubElement(etree.SubElement(el, F+np.tag), V8+"item")
				etree.SubElement(item, V8+"lang").Text = "ru"
				etree.SubElement(item, V8+"content").Text = s
			}
			continue
		}
		var x string
		has := true
		if np.kind == propEnum {
			x = enumXML(value, np.values)
			has = x != ""
		} else if b, ok := value.(bool); ok {
			x = "false"
			if b {
				x = "true"
			}
		} else if s, ok := value.(string); ok && key == "имякоманды" && s != "" {
			x = s
			if !strings.Contains(s, ".") {
				x = "Form.Command." + s
			}
		} else if (key == "ширина" || key == "высота" || key == "максимальнаяширина") && pyEq(value, 0) {
			if old != nil { // 0 – автоматически: как без тега
				removeEl(el, old)
			}
			continue
		} else {
			switch v := value.(type) {
			case string:
				x, has = v, v != ""
			case int, int64, float64, *big.Int:
				x = pyStr(v)
			default:
				has = false
			}
		}
		if has {
			if old == nil {
				old = etree.SubElement(el, F+np.tag)
			}
			old.Text = x
		}
	}
}

var reXmlns = pyre.MustCompile(`xmlns(?::(\w+))?="([^"]+)"`, 0)

// ApplyTree – apply_tree: дерево элементов формы после кода при открытии (formcode: Элементы.Добавить/Вставить/
// Переместить/Удалить и ИзменитьРеквизиты) → Form.xml. Пространства имён регистрируются на процесс, как
// ET.register_namespace у Python.
func ApplyTree(formXML string, tree any) string {
	t := orD(tree)
	changed := false
	for _, k := range []string{"add", "move", "delete", "attrs", "props"} {
		if truthy(get(t, k)) {
			changed = true
		}
	}
	if !changed {
		return formXML
	}
	for _, g := range reXmlns.FindAllGroups(py.Slice(formXML, 0, 5000)) {
		if !etree.RegisterNamespace(g[0], g[1]) {
			py.Throw("ValueError", "Prefix format reserved for internal use")
		}
	}
	root := parseXML(formXML)
	up := map[*etree.Element]*etree.Element{}
	byName := map[string]*etree.Element{}
	for el := range root.Iter("") {
		for _, c := range el.Children {
			up[c] = el
		}
		if el == root || !named(elName(el)) {
			continue
		}
		switch ltag(el) {
		case "Attribute", "Command", "Parameter", "Column", "Event":
			continue
		}
		k := lower(elName(el))
		if _, ok := byName[k]; !ok {
			byName[k] = el
		}
	}
	box := func(parent any) (*etree.Element, *etree.Element) {
		var owner *etree.Element
		if s, ok := parent.(string); ok && s == "" {
			owner = root
		} else {
			owner = byName[lower(strOf(parent))]
		}
		if owner == nil {
			return nil, nil
		}
		kids := owner.Find(F + "ChildItems")
		if kids == nil {
			kids = etree.SubElement(owner, F+"ChildItems")
		}
		return owner, kids
	}
	put := func(el *etree.Element, rec any) bool {
		owner, kids := box(idx(rec, "parent"))
		if kids == nil {
			return false
		}
		if u := up[el]; u != nil {
			removeEl(u, el)
		}
		sib := byName[lower(strOf(get(rec, "before")))]
		pos := len(kids.Children)
		if sib != nil && up[sib] == kids {
			pos = slices.Index(kids.Children, sib)
			if pos < 0 {
				py.Throw("ValueError", "list.index(x): x not in list")
			}
		}
		kids.Insert(pos, el)
		up[el] = kids
		if owner.Tag == F+"Pages" && el.Tag == F+"UsualGroup" {
			el.Tag = F + "Page" // группу, положенную кодом в группу-страницы, платформа показывает страницей
		}
		return true
	}
	for _, n := range items(or(get(t, "delete"), newL())) {
		k := lower(strOf(n))
		el := byName[k]
		delete(byName, k)
		if el != nil && up[el] != nil {
			removeEl(up[el], el)
		}
	}
	// созданные кодом – заранее, пока без места: у созданного, которого потом переложили, порядок (seq) – последнего
	// действия, а его подчинённые (созданные и перенесённые в него раньше) ложатся в него по своему порядку кода
	adds := map[string]any{}
	var addKeys []string
	for _, r := range items(or(get(t, "add"), newL())) {
		k := lower(strOf(idx(r, "name")))
		if _, ok := adds[k]; !ok {
			addKeys = append(addKeys, k)
		}
		adds[k] = r
	}
	var mk func(key string, depth int) *etree.Element
	mk = func(key string, depth int) *etree.Element {
		if el, ok := byName[key]; ok || depth > 50 {
			return el
		}
		r := adds[key]
		par := lower(strOf(or(idx(r, "parent"), "")))
		var owner *etree.Element
		if par == "" {
			owner = root
		} else if _, ok := adds[par]; ok {
			owner = mk(par, depth+1)
		} else {
			owner = byName[par]
		}
		ptag := ""
		if owner != nil {
			ptag = ltag(owner)
		}
		byName[key] = newElement(r, ptag)
		return byName[key]
	}
	for _, k := range addKeys {
		mk(k, 0)
	}
	steps := append(slices.Clone(items(or(get(t, "add"), newL()))), items(or(get(t, "move"), newL()))...)
	sort.SliceStable(steps, func(i, j int) bool { return cmpAny(idx(steps[i], "seq"), idx(steps[j], "seq")) < 0 })
	for _, r := range steps {
		if el := byName[lower(strOf(idx(r, "name")))]; el != nil {
			put(el, r)
		}
	}
	for _, r := range items(or(get(t, "props"), newL())) {
		if el := byName[lower(strOf(idx(r, "name")))]; el != nil {
			setProps(el, orD(idx(r, "props")))
		}
	}
	attrs := root.Find(F + "Attributes")
	for _, a := range items(or(get(t, "attrs"), newL())) {
		if attrs == nil {
			attrs = etree.SubElement(root, F+"Attributes")
		}
		an := strOf(idx(a, "name"))
		dup := false
		for _, x := range attrs.Children {
			v, _ := x.Get("name")
			if lower(v) == lower(an) {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		el := etree.SubElement(attrs, F+"Attribute", etree.Attr{Name: "name", Value: an}, etree.Attr{Name: "id", Value: "-1"})
		if truthy(get(a, "virtual")) {
			el.Set("virtual", "true") // значение пользовательской настройки отчёта, не реквизит данных формы
		}
		if tt := get(a, "title"); truthy(tt) {
			item := etree.SubElement(etree.SubElement(el, F+"Title"), V8+"item")
			etree.SubElement(item, V8+"lang").Text = "ru"
			etree.SubElement(item, V8+"content").Text = pyStr(tt)
		}
		typ := etree.SubElement(el, F+"Type")
		for _, x := range items(or(get(a, "types"), newL())) {
			etree.SubElement(typ, V8+"Type").Text = pyStr(x)
		}
	}
	return etree.ToString(root)
}

var genericMain = map[string]string{"Report": "ReportObject", "DataProcessor": "DataProcessorObject"}

var reAttrBlock = pyre.MustCompile(`<Attribute\b[^>]*>.*?</Attribute>`, pyre.S)

// BindCommonForm – bind_common_form: общая форма, открытая как основная форма объекта: основной реквизит общего типа
// (ОтчетОбъект, ОбработкаОбъект) – объект этого отчёта или обработки, как его подставляет платформа.
func BindCommonForm(formXML, t, name string) string {
	generic := genericMain[t]
	if generic == "" {
		return formXML
	}
	out, _ := reAttrBlock.SubFunc(formXML, func(m *pyre.Match) string {
		block := m.Group(0)
		if !strings.Contains(block, "<MainAttribute>true</MainAttribute>") {
			return block
		}
		return strings.ReplaceAll(block, "<v8:Type>cfg:"+generic+"</v8:Type>", "<v8:Type>cfg:"+generic+"."+name+"</v8:Type>")
	}, 0)
	return out
}

// Bindings – bindings: элементы формы, связанные с данными: {имя: {"path", "choices": [(представление, xsi-тип,
// значение)], "format"}}; главный реквизит формы – ключ "".
func Bindings(formXML string) D {
	root := parseXML(formXML)
	out := newD()
	if attrs := root.Find(F + "Attributes"); attrs != nil {
		for _, a := range attrs.Children {
			if fx(a, "MainAttribute") == "true" {
				if n := elName(a); named(n) {
					out.Set("", newD("path", n, "choices", newL(), "format", ""))
				}
				break
			}
		}
	}
	for el := range root.Iter("") {
		name := elName(el)
		dp := fx(el, "DataPath")
		if !named(name) || dp == "" {
			continue
		}
		choices := newL()
		for _, it := range el.FindAll(F + "ChoiceList/{*}Item") {
			v := it.Find("{*}Value/{*}Value")
			pres := choicePres(it)
			if v != nil {
				x, _ := v.Get(xsiTypeAttr)
				choices.Append(Tuple{pres, lastColon(x), py.Strip(v.Text)})
			}
		}
		out.Set(name, newD("path", dp, "choices", choices, "format", meta.Content(el.Find(F+"Format"))))
	}
	return out
}

// SummarizeForm – summarize_form: короткая сводка формы: сколько полей, какие таблицы и страницы.
func SummarizeForm(formXML string, m *meta.Meta) D {
	spec := FormToSpec(formXML, m, nil)
	fields, tables, pages := 0, newL(), newL()
	var walk func(its []any)
	walk = func(its []any) {
		for _, it := range its {
			for _, k := range []string{"field", "check", "memo", "radio"} {
				if has(it, k) {
					fields++
					break
				}
			}
			if has(it, "table") {
				tables.Append(fmt.Sprintf("%s(%d)", pyStr(idx(it, "table")), pyLen(idx(it, "columns"))))
			}
			for _, k := range []string{"row", "col", "items"} {
				if has(it, k) {
					walk(items(idx(it, k)))
				}
			}
			for _, p := range items(getOr(it, "pages", newL())) {
				pages.Append(idx(p, "title"))
				walk(items(idx(p, "items")))
			}
		}
	}
	walk(items(idx(spec, "body")))
	return newD("fields", fields, "tables", tables, "pages", pages)
}

var reAddElement = pyre.MustCompile(`Элементы\.Добавить\(\s*\"([^\"]+)\"`, 0)

// DynamicHints – dynamic_hints: элементы, добавленные кодом формы (чего не видно в Form.xml).
func DynamicHints(moduleText string) []string {
	set := map[string]bool{}
	for _, m := range reAddElement.FindIter(moduleText) {
		set["код формы добавляет элемент «"+m.Group(1)+"»"] = true
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}
