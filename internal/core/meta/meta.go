// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/meta.py
//
// Package meta – метаданные конфигурации из файлов выгрузки: XML объекта → реквизиты, табличные части, формы,
// представления; квалификаторы типов, значения заполнения, определяемые типы, реквизиты из расширений.
package meta

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
)

const (
	F  = "{http://v8.1c.ru/8.3/xcf/logform}"
	V8 = "{http://v8.1c.ru/8.1/data/core}"

	xsiNil  = "{http://www.w3.org/2001/XMLSchema-instance}nil"
	xsiType = "{http://www.w3.org/2001/XMLSchema-instance}type"
)

// NoName – имя, которого нет (findtext без элемента – None Python): ключом словаря такое имя тоже бывает. В XML
// символа NUL нет – с настоящим именем не спутать.
const NoName = "\x00"

// Fill – значение заполнения реквизита: тип XML и текст.
type Fill struct{ Type, Text string }

// Quals – квалификаторы типа: строка неограниченной длины, дата со временем, знаки после запятой, разряды, длина
// строки (nil – None), строка фиксированной длины (пустое значение – пробелы этой длины).
type Quals struct {
	Unlimited, DateTime      bool
	Fraction, Digits, Length *int
	Fixed                    bool
}

// Attr – реквизит (_attr): ключи в порядке Python – synonym, types, required, fill, unlimited, datetime, fraction,
// digits, length, fixed, multiline, links и cparams (непустые – choice_params); Role – «role» реквизита объекта (Attribute, Dimension, Resource), "" – ключа нет.
type Attr struct {
	Synonym  string
	Types    []string
	Required bool
	Fill     *Fill // nil – None
	Quals
	MultiLine bool
	Choice
	Role string
}

// ChoiceLink – связь параметра выбора: имя, путь к данным, очищать (режим «Очищать», а не «Не изменять»).
type ChoiceLink struct {
	Name, Path string
	Clear      bool
}

// ChoiceParam – параметр выбора: имя, тип XML значения и текст.
type ChoiceParam struct{ Name, Type, Text string }

// Choice – choice_params: связи параметров выбора и параметры выбора реквизита или поля формы.
type Choice struct {
	Links   []ChoiceLink
	CParams []ChoiceParam
}

// TS – табличная часть: синоним, колонки, проверка заполнения «выдавать ошибку».
type TS struct {
	Synonym  string
	Cols     *py.Dict[string, *Attr]
	Required bool
}

// Meta – результат load_meta; порядок полей – порядок ключей словаря Python.
type Meta struct {
	Kind, Name, Synonym string // Name: NoName – None
	Attrs               *py.Dict[string, *Attr]
	TS                  *py.Dict[string, *TS]
	Forms               []string // "" – None (текст элемента ElementTree пустым не бывает)
	Defaults            *py.Dict[string, string]
	Values              []string
	ValueNames          [][2]string // имя: NoName – None
	Code, Description   bool
	CodeType            string
	NumberType          string
	StdLen              *py.Dict[string, int]
	ObjectPres          string
	ExtObjectPres       string
	ListPres            string
	ExtListPres         string
	DefaultPres         string
	Hierarchical        bool
	Owners              []string
	StdRequired         []string
	Periodicity         string
	WriteMode           string
	RegisterType        string
	Posting, RealTime   bool
	RegisterRecords     []string
	RecordsWriting      string   // RegisterRecordsWritingOnPost: какие наборы платформа пишет после ОбработкаПроведения
	Flags               []string // (base.Ext) признаки учёта плана счетов (AccountingFlag) – свойства объекта счёта
	Templates           []string // (base.Ext) макеты объекта (ChildObjects Template): ПолучитьМакет("Имя") в engine check
}

// Content – _content: текст первого потомка v8:content ("" – нет).
func Content(el *etree.Element) string {
	if el == nil {
		return ""
	}
	if c := el.Find(".//" + V8 + "content"); c != nil {
		return c.Text
	}
	return ""
}

// Types – _types: типы реквизита – Type и TypeSet (определяемый тип, характеристика). Ошибка – IndexError у
// элемента без пространства имён.
func Types(el *etree.Element) ([]string, error) {
	out := []string{}
	if el == nil {
		return out, nil
	}
	for _, t := range el.FindAll("{*}Type/*") {
		loc, ok := etree.Local(t.Tag)
		if !ok {
			return nil, py.Raise("IndexError", "list index out of range")
		}
		if (loc == "Type" || loc == "TypeSet") && t.Text != "" {
			out = append(out, t.Text)
		}
	}
	return out, nil
}

// findText – findtext: NoName – элемента нет (None), "" – есть без текста.
func findText(el *etree.Element, path string) string {
	if t, ok := el.FindText(path); ok {
		return t
	}
	return NoName
}

// text – findtext(...) or "": None и пустой текст – "".
func text(el *etree.Element, path string) string {
	t, _ := el.FindText(path)
	return t
}

// intOf – int(v) if v and v.isdigit() else None: isdigit шире десятичных цифр – int() на «²» падает ValueError.
func intOf(v string) (*int, error) {
	if v == "" || !py.IsDigitStr(v) {
		return nil, nil
	}
	n, err := py.ParseInt(v)
	if err != nil {
		return nil, err
	}
	i := int(n.Int64())
	return &i, nil
}

// QualsOf – _quals: квалификаторы типа реквизита (длина строки, 0 – неограниченная; разряды и знаки после
// запятой; дата со временем) – ими платформа выбирает ширину поля и вид значения.
func QualsOf(el *etree.Element) (Quals, error) {
	var q Quals
	var t *etree.Element
	if el != nil {
		t = el.Find("{*}Type")
	}
	if t == nil {
		return q, nil
	}
	l, ok := t.FindText("{*}StringQualifiers/{*}Length")
	q.Unlimited = ok && l == "0"
	d, ok := t.FindText("{*}DateQualifiers/{*}DateFractions")
	q.DateTime = ok && d == "DateTime"
	var err error
	if q.Fraction, err = intOf(text(t, "{*}NumberQualifiers/{*}FractionDigits")); err != nil {
		return q, err
	}
	if q.Digits, err = intOf(text(t, "{*}NumberQualifiers/{*}Digits")); err != nil {
		return q, err
	}
	if q.Length, err = intOf(text(t, "{*}StringQualifiers/{*}Length")); err != nil {
		return q, err
	}
	al, ok := t.FindText("{*}StringQualifiers/{*}AllowedLength")
	q.Fixed = ok && al == "Fixed"
	return q, nil
}

// FillValue – _fill_value: значение заполнения реквизита (FillValue), если оно не пустое; nil – None.
func FillValue(p *etree.Element) *Fill {
	fv := p.Find("{*}FillValue")
	if fv == nil {
		return nil
	}
	if v, ok := fv.Get(xsiNil); ok && v == "true" {
		return nil
	}
	t, _ := fv.Get(xsiType)
	if i := strings.LastIndexByte(t, ':'); i >= 0 {
		t = t[i+1:]
	}
	txt := py.Strip(fv.Text)
	meaningful := t == "boolean" && txt == "true" || t == "decimal" && txt != "" && txt != "0" ||
		t == "string" && txt != "" || t == "DesignTimeRef" && txt != "" && !strings.HasSuffix(txt, "EmptyRef")
	if !meaningful {
		return nil
	}
	return &Fill{t, txt}
}

// AttrOf – _attr: реквизит по его Properties.
func AttrOf(p *etree.Element) (*Attr, error) {
	a := &Attr{Synonym: Content(p.Find("{*}Synonym"))}
	if a.Synonym == "" {
		a.Synonym = source.Humanize(text(p, "{*}Name"))
	}
	var err error
	if a.Types, err = Types(p); err != nil {
		return nil, err
	}
	a.Required = text(p, "{*}FillChecking") == "ShowError"
	a.Fill = FillValue(p)
	if a.Quals, err = QualsOf(p); err != nil {
		return nil, err
	}
	a.MultiLine = text(p, "{*}MultiLine") == "true"
	a.Choice = ChoiceParamsOf(p)
	return a, nil
}

// ChoiceParamsOf – choice_params: связи параметров выбора и параметры выбора реквизита (метаданные) или поля
// (Form.xml) – отбор списка, из которого пользователь выбирает значение. Путь связи: «Document.Имя.Attribute.Реквизит»
// (метаданные), «Объект.Реквизит» (форма); значение параметра – простое или DesignTimeRef, в Form.xml – внутри
// FormChoiceListDesTimeValue; массив значений («В списке») – ("FixedArray", "").
func ChoiceParamsOf(el *etree.Element) Choice {
	var out Choice
	for _, x := range el.FindAll("{*}ChoiceParameterLinks/{*}Link") {
		l := ChoiceLink{py.Strip(text(x, "{*}Name")), py.Strip(text(x, "{*}DataPath")), true}
		if v, ok := x.FindText("{*}ValueChange"); ok && v != "" {
			l.Clear = py.Strip(v) != "DontChange"
		}
		if l.Name != "" && l.Path != "" {
			out.Links = append(out.Links, l)
		}
	}
	for _, it := range el.FindAll("{*}ChoiceParameters/{*}item") {
		v := it.Find("{*}value")
		name, _ := it.Get("name")
		if v == nil || name == "" {
			continue
		}
		t := xsiTail(v)
		if t == "FormChoiceListDesTimeValue" {
			v = v.Find("{*}Value")
			t = ""
			if v != nil {
				t = xsiTail(v)
			}
		}
		p := ChoiceParam{Name: name, Type: t}
		if t != "FixedArray" && v != nil {
			p.Text = py.Strip(v.Text)
		}
		out.CParams = append(out.CParams, p)
	}
	return out
}

// xsiTail – (el.get(xsi:type) or "").split(":")[-1].
func xsiTail(el *etree.Element) string {
	t, _ := el.Get(xsiType)
	if i := strings.LastIndexByte(t, ':'); i >= 0 {
		t = t[i+1:]
	}
	return t
}

// Canon – непустые ключи choice_params: links – [имя, путь, очищать], cparams – [имя, [тип, текст]].
func (c Choice) Canon() canon.Obj {
	var out canon.Obj
	if len(c.Links) > 0 {
		l := make([]any, len(c.Links))
		for i, x := range c.Links {
			l[i] = []any{x.Name, x.Path, x.Clear}
		}
		out = append(out, canon.KV{K: "links", V: l})
	}
	if len(c.CParams) > 0 {
		l := make([]any, len(c.CParams))
		for i, x := range c.CParams {
			l[i] = []any{x.Name, []any{x.Type, x.Text}}
		}
		out = append(out, canon.KV{K: "cparams", V: l})
	}
	return out
}

// humanize – humanize(name) Python: у None – TypeError.
func humanize(name string) (string, error) {
	if name == NoName {
		return "", py.Raise("TypeError", "expected string or bytes-like object, got 'NoneType'")
	}
	return source.Humanize(name), nil
}

func local(tag string) (string, error) {
	l, ok := etree.Local(tag)
	if !ok {
		return "", py.Raise("IndexError", "list index out of range")
	}
	return l, nil
}

// items – (x.text or "").strip() элементов пути, непустые.
func items(props *etree.Element, path string) []string {
	out := []string{}
	for _, x := range props.FindAll(path) {
		if s := py.Strip(x.Text); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// LoadMeta – load_meta: реквизиты, табличные части, формы объекта по тексту XML. Ошибка – как исключение Python
// (etree.ParseError – XML не разобран).
func LoadMeta(objectXML string) (*Meta, error) {
	root, err := etree.FromText(objectXML)
	if err != nil {
		return nil, err
	}
	if len(root.Children) == 0 {
		return nil, py.Raise("IndexError", "child index out of range")
	}
	obj := root.Children[0]
	kind, err := local(obj.Tag)
	if err != nil {
		return nil, err
	}
	props := obj.Find("{*}Properties")
	if props == nil {
		return nil, py.Raise("AttributeError", "'NoneType' object has no attribute 'findtext'")
	}
	m := &Meta{Kind: kind, Name: findText(props, "{*}Name"), Synonym: Content(props.Find("{*}Synonym")),
		Attrs: py.NewDict[string, *Attr](), TS: py.NewDict[string, *TS](), Forms: []string{},
		Defaults: py.NewDict[string, string](), Values: []string{}, ValueNames: [][2]string{}}
	or1 := func(path string) string {
		if v := text(props, path); v != "" {
			return v
		}
		return "1"
	}
	// есть ли у объекта код и наименование (у справочника длина 0 – реквизита нет)
	m.Code = or1("{*}CodeLength") != "0"
	m.Description = or1("{*}DescriptionLength") != "0"
	m.CodeType = orStr(text(props, "{*}CodeType"), "String")
	m.NumberType = orStr(text(props, "{*}NumberType"), "String")
	// длины стандартных реквизитов – для ширины их полей
	m.StdLen = py.NewDict[string, int]()
	for _, kv := range [][2]string{{"Number", "{*}NumberLength"}, {"Code", "{*}CodeLength"},
		{"Description", "{*}DescriptionLength"}} {
		v := text(props, kv[1])
		if v != "" && py.IsDigitStr(v) {
			n, err := py.ParseInt(v)
			if err != nil {
				return nil, err
			}
			m.StdLen.Set(kv[0], int(n.Int64()))
		}
	}
	// представления объекта для заголовков форм (пустые – синоним)
	m.ObjectPres = Content(props.Find("{*}ObjectPresentation"))
	m.ExtObjectPres = Content(props.Find("{*}ExtendedObjectPresentation"))
	m.ListPres = Content(props.Find("{*}ListPresentation"))
	m.ExtListPres = Content(props.Find("{*}ExtendedListPresentation"))
	m.DefaultPres = text(props, "{*}DefaultPresentation")
	// иерархия и владельцы справочника
	m.Hierarchical = text(props, "{*}Hierarchical") == "true"
	m.Owners = items(props, "{*}Owners/{*}Item")
	// стандартные реквизиты с проверкой заполнения «выдавать ошибку»
	m.StdRequired = []string{}
	for _, sa := range props.FindAll("{*}StandardAttributes/{*}StandardAttribute") {
		if n, _ := sa.Get("name"); n != "" && text(sa, "{*}FillChecking") == "ShowError" {
			m.StdRequired = append(m.StdRequired, n)
		}
	}
	// регистр сведений: периодичность и режим записи; регистр накопления: остатков или оборотов
	m.Periodicity = text(props, "{*}InformationRegisterPeriodicity")
	m.WriteMode = text(props, "{*}WriteMode")
	m.RegisterType = text(props, "{*}RegisterType")
	// документ проводится; оперативное проведение разрешено
	m.Posting = text(props, "{*}Posting") == "Allow"
	m.RealTime = text(props, "{*}RealTimePosting") == "Allow"
	// регистры движений документа («Вид.Имя»)
	m.RegisterRecords = items(props, "{*}RegisterRecords/{*}Item")
	// какие наборы платформа пишет после ОбработкаПроведения (WriteSelected, WriteModified) (rt/posting.go)
	m.RecordsWriting = text(props, "{*}RegisterRecordsWritingOnPost")
	for _, tag := range []string{"DefaultObjectForm", "DefaultListForm", "DefaultChoiceForm", "DefaultForm",
		"DefaultRecordForm"} {
		v := text(props, "{*}"+tag)
		if v == "" {
			continue
		}
		// своя форма – по имени, общая форма конфигурации – «ОбщаяФорма.Имя» (source.CommonForm)
		if rest, ok := strings.CutPrefix(v, "CommonForm."); ok {
			m.Defaults.Set(tag, "ОбщаяФорма."+rest)
		} else {
			m.Defaults.Set(tag, v[strings.LastIndexByte(v, '.')+1:])
		}
	}
	var kids []*etree.Element
	if co := obj.Find("{*}ChildObjects"); co != nil {
		kids = co.Children
	}
	for _, ch := range kids {
		tag, err := local(ch.Tag)
		if err != nil {
			return nil, err
		}
		if tag == "Form" {
			m.Forms = append(m.Forms, ch.Text)
			continue
		}
		if tag == "Template" { // (base.Ext) макет объекта – у порта его нет
			if ExtOn != nil && ExtOn() {
				m.Templates = append(m.Templates, ch.Text)
			}
			continue
		}
		p := ch.Find("{*}Properties")
		if p == nil {
			continue
		}
		name := findText(p, "{*}Name")
		switch tag {
		case "EnumValue":
			v := Content(p.Find("{*}Synonym"))
			if v == "" {
				if v, err = humanize(name); err != nil {
					return nil, err
				}
			}
			m.Values = append(m.Values, v)
			m.ValueNames = append(m.ValueNames, [2]string{name, v})
		case "Attribute", "Dimension", "Resource":
			a, err := AttrOf(p)
			if err != nil {
				return nil, err
			}
			a.Role = tag // реквизит, измерение или ресурс регистра
			m.Attrs.Set(name, a)
		case "AddressingAttribute":
			// (base.Ext) реквизит адресации задачи (Исполнитель, РольИсполнителя ...) – реквизит объекта задачи:
			// код читает и ставит его, как любой реквизит; у порта его нет (ext_addressing.go)
			if ExtOn == nil || !ExtOn() {
				continue
			}
			a, err := AttrOf(p)
			if err != nil {
				return nil, err
			}
			a.Role = "Attribute"
			m.Attrs.Set(name, a)
		case "AccountingFlag":
			// (base.Ext) признак учёта плана счетов (Валютный, Количественный ...): модуль объекта счёта читает его без
			// объекта, как реквизит; признак учёта субконто – свойство строки ВидыСубконто, не счёта (cprobe68)
			if ExtOn != nil && ExtOn() {
				m.Flags = append(m.Flags, name)
			}
		case "TabularSection":
			cols := py.NewDict[string, *Attr]()
			if co := ch.Find("{*}ChildObjects"); co != nil {
				for _, c := range co.Children {
					cp := c.Find("{*}Properties")
					if cp == nil {
						continue
					}
					cn := findText(cp, "{*}Name")
					a, err := AttrOf(cp)
					if err != nil {
						return nil, err
					}
					cols.Set(cn, a)
				}
			}
			// required – проверка заполнения табличной части «выдавать ошибку»: без строк объект не пройдёт проверку
			syn := Content(p.Find("{*}Synonym"))
			if syn == "" {
				if syn, err = humanize(name); err != nil {
					return nil, err
				}
			}
			m.TS.Set(name, &TS{Synonym: syn, Cols: cols, Required: text(p, "{*}FillChecking") == "ShowError"})
		}
	}
	return m, nil
}

func orStr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// ExtXML – XML объекта в расширении (Repo.ObjectXMLExt).
type ExtXML = source.ExtText

// adoptedProps – _ADOPTED_PROPS: свойства объекта, которые расширение может поменять у заимствованного (тег XML →
// поле Meta).
var adoptedProps = []struct {
	tag string
	set func(m *Meta, v string)
}{
	{"Synonym", func(m *Meta, v string) { m.Synonym = v }},
	{"ObjectPresentation", func(m *Meta, v string) { m.ObjectPres = v }},
	{"ExtendedObjectPresentation", func(m *Meta, v string) { m.ExtObjectPres = v }},
	{"ListPresentation", func(m *Meta, v string) { m.ListPres = v }},
	{"ExtendedListPresentation", func(m *Meta, v string) { m.ExtListPres = v }},
}

// ownProp – свойство из adoptedProps (номер) со своим значением расширения.
type ownProp struct {
	i int
	v string
}

// ownProps – _own_props: XML объекта в расширении → (свойства из adoptedProps, которые в нём есть; {реквизит: синоним}
// у реквизитов и измерений со своим синонимом). У заимствованного объекта выгрузка хранит только то, что расширение
// поменяло, – есть тег, значит, своё значение.
func ownProps(text string) ([]ownProp, *py.Dict[string, string], error) {
	root, err := etree.FromText(text)
	if err != nil {
		return nil, nil, err
	}
	if len(root.Children) == 0 {
		return nil, nil, py.Raise("IndexError", "child index out of range")
	}
	obj := root.Children[0]
	var own []ownProp
	if props := obj.Find("{*}Properties"); props != nil {
		for i, p := range adoptedProps {
			if el := props.Find("{*}" + p.tag); el != nil {
				own = append(own, ownProp{i, Content(el)})
			}
		}
	}
	syn := py.NewDict[string, string]()
	if co := obj.Find("{*}ChildObjects"); co != nil {
		for _, ch := range co.Children {
			tag, err := local(ch.Tag)
			if err != nil {
				return nil, nil, err
			}
			p := ch.Find("{*}Properties")
			if (tag == "Attribute" || tag == "Dimension" || tag == "Resource") && p != nil {
				if s := p.Find("{*}Synonym"); s != nil && Content(s) != "" {
					syn.Set(findText(p, "{*}Name"), Content(s))
				}
			}
		}
	}
	return own, syn, nil
}

// MergeMeta – merge_meta: объект с расширениями, как его видит платформа: реквизиты и ТЧ, которые объекту дописали
// расширения, и свойства, которые расширение поменяло у заимствованного объекта и его реквизитов (синоним,
// представления объекта и списка – по ним заголовки форм), – по порядку расширений, последнее важнее (XML расширения,
// который не разобран, пропускается).
func MergeMeta(m *Meta, ext []ExtXML) (*Meta, error) {
	for _, e := range ext {
		em, err := LoadMeta(e.Text)
		var own []ownProp
		var syn *py.Dict[string, string]
		if err == nil {
			own, syn, err = ownProps(e.Text)
		}
		if err != nil {
			if t := py.TypeOf(err); t == "ParseError" || t == "IndexError" {
				continue
			}
			return nil, err
		}
		for _, o := range own {
			adoptedProps[o.i].set(m, o.v)
		}
		for n, a := range em.Attrs.All() {
			m.Attrs.SetDefault(n, a)
		}
		for n, s := range syn.All() {
			if a, ok := m.Attrs.Get(n); ok {
				c := *a
				c.Synonym = s
				m.Attrs.Set(n, &c)
			}
		}
		for n, ts := range em.TS.All() {
			if cur, ok := m.TS.Get(n); ok {
				for c, a := range ts.Cols.All() {
					cur.Cols.SetDefault(c, a)
				}
			} else {
				m.TS.Set(n, ts)
			}
		}
		for _, fm := range em.Forms {
			found := false
			for _, x := range m.Forms {
				if x == fm {
					found = true
					break
				}
			}
			if !found {
				m.Forms = append(m.Forms, fm)
			}
		}
		for _, f := range em.Flags { // (base.Ext) свои признаки учёта расширения
			if !slices.Contains(m.Flags, f) {
				m.Flags = append(m.Flags, f)
			}
		}
		for _, t := range em.Templates { // (base.Ext) свои макеты расширения
			if !slices.Contains(m.Templates, t) {
				m.Templates = append(m.Templates, t)
			}
		}
	}
	return m, nil
}

// EnumValueNames – enum_value_names: значения перечисления из XML конфигурации и расширений (Repo.EnumXMLs) →
// [(имя, синоним)], как их видит платформа: значения конфигурации по порядку, свои значения расширений – после;
// заимствованное значение (в выгрузке расширения – без синонима) – с синонимом конфигурации, свой синоним
// расширения – его.
func EnumValueNames(texts []string) ([][2]string, error) {
	out := py.NewDict[string, string]()
	for _, t := range texts {
		root, err := etree.FromText(t)
		if err != nil {
			if py.TypeOf(err) == "ParseError" {
				continue
			}
			return nil, err
		}
		if len(root.Children) == 0 {
			continue
		}
		co := root.Children[0].Find("{*}ChildObjects")
		if co == nil {
			continue
		}
		for _, ch := range co.Children {
			p := ch.Find("{*}Properties")
			tag, err := local(ch.Tag)
			if err != nil {
				return nil, err
			}
			if tag != "EnumValue" || p == nil {
				continue
			}
			name := text(p, "{*}Name")
			if name == "" {
				continue
			}
			syn := Content(p.Find("{*}Synonym"))
			if syn != "" || !out.Has(name) {
				if syn == "" {
					syn = source.Humanize(name)
				}
				out.Set(name, syn)
			}
		}
	}
	res := make([][2]string, 0, out.Len())
	for n, s := range out.All() {
		res = append(res, [2]string{n, s})
	}
	return res, nil
}

// Fetch – XML определяемого типа по имени (Repo.DefinedType): ok=false – нет (None).
type Fetch func(name string) (string, bool, error)

// DefinedTypeFixer – defined_type_fixer: fix(реквизит) – «cfg:DefinedType.X» → типы и квалификаторы из
// DefinedTypes/X.xml (кеш по имени на один fix). fetch nil – определяемые типы не читаются.
func DefinedTypeFixer(fetch Fetch) func(a *Attr) error {
	cache := map[string]*Attr{}
	return func(a *Attr) error {
		ts := a.Types
		if len(ts) == 0 || !strings.HasPrefix(ts[0], "cfg:DefinedType.") {
			return nil
		}
		_, name, _ := strings.Cut(ts[0], ".")
		d, ok := cache[name]
		if !ok {
			cache[name] = nil
			var xml string
			if fetch != nil {
				x, _, err := fetch(name)
				if err != nil {
					return err
				}
				xml = x
			}
			if xml != "" {
				root, err := etree.FromText(xml)
				switch {
				case err != nil && py.TypeOf(err) == "ParseError":
				case err != nil:
					return err
				case len(root.Children) == 0:
					return py.Raise("IndexError", "child index out of range")
				default:
					if p := root.Children[0].Find("{*}Properties"); p != nil {
						at, err := AttrOf(p)
						if err != nil {
							return err
						}
						cache[name] = at
					}
				}
			}
			d = cache[name]
		}
		if d != nil && len(d.Types) > 0 {
			a.Types = append(append([]string{}, d.Types...), ts[1:]...)
			a.DateTime = a.DateTime || d.DateTime
			a.Unlimited = a.Unlimited || d.Unlimited
			if a.Fraction == nil {
				a.Fraction = d.Fraction
			}
			if a.Digits == nil {
				a.Digits = d.Digits
			}
			if a.Length == nil {
				a.Length = d.Length
			}
			a.Fixed = a.Fixed || d.Fixed
		}
		return nil
	}
}

// ExpandDefinedTypes – expand_defined_types: раскрыть определяемые типы у реквизитов объекта и колонок ТЧ.
func ExpandDefinedTypes(m *Meta, fetch Fetch) (*Meta, error) {
	fix := DefinedTypeFixer(fetch)
	for _, a := range m.Attrs.All() {
		if err := fix(a); err != nil {
			return nil, err
		}
	}
	for _, ts := range m.TS.All() {
		for _, a := range ts.Cols.All() {
			if err := fix(a); err != nil {
				return nil, err
			}
		}
	}
	return m, nil
}

// ---------- вид словаря Python (стенд, эталоны) ----------

// nameOf – имя из XML: NoName – None.
func nameOf(s string) any {
	if s == NoName {
		return nil
	}
	return s
}

func intOrNone(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

func strs(xs []string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

// Canon – словарь _quals.
func (q Quals) Canon() any {
	return canon.O("unlimited", q.Unlimited, "datetime", q.DateTime, "fraction", intOrNone(q.Fraction),
		"digits", intOrNone(q.Digits), "length", intOrNone(q.Length), "fixed", q.Fixed)
}

// Canon – словарь _attr (с «role» у реквизита объекта).
func (a *Attr) Canon() any {
	var fill any
	if a.Fill != nil {
		fill = []any{a.Fill.Type, a.Fill.Text}
	}
	out := canon.O("synonym", a.Synonym, "types", strs(a.Types), "required", a.Required, "fill", fill)
	out = append(out, a.Quals.Canon().(canon.Obj)...)
	out = append(out, canon.KV{K: "multiline", V: a.MultiLine})
	out = append(out, a.Choice.Canon()...)
	if a.Role != "" {
		out = append(out, canon.KV{K: "role", V: a.Role})
	}
	return out
}

func attrPairs(d *py.Dict[string, *Attr]) []any {
	out := []any{}
	for k, a := range d.All() {
		out = append(out, []any{nameOf(k), a.Canon()})
	}
	return out
}

// Canon – словарь load_meta; attrs, ts и cols – списками пар [имя, значение]: имя бывает None, ключом JSON его не
// записать.
func (m *Meta) Canon() any {
	ts := []any{}
	for k, t := range m.TS.All() {
		ts = append(ts, []any{nameOf(k), canon.O("synonym", t.Synonym, "cols", attrPairs(t.Cols), "required", t.Required)})
	}
	forms := []any{}
	for _, f := range m.Forms {
		var x any // текст элемента: "" – None
		if f != "" {
			x = f
		}
		forms = append(forms, x)
	}
	vn := []any{}
	for _, p := range m.ValueNames {
		vn = append(vn, []any{nameOf(p[0]), p[1]})
	}
	defs, std := canon.Obj{}, canon.Obj{}
	for k, v := range m.Defaults.All() {
		defs = append(defs, canon.KV{K: k, V: v})
	}
	for k, v := range m.StdLen.All() {
		std = append(std, canon.KV{K: k, V: v})
	}
	return canon.O("kind", m.Kind, "name", nameOf(m.Name), "synonym", m.Synonym, "attrs", attrPairs(m.Attrs), "ts", ts,
		"forms", forms, "defaults", defs, "values", strs(m.Values), "value_names", vn,
		"code", m.Code, "description", m.Description, "code_type", m.CodeType, "number_type", m.NumberType,
		"std_len", std, "object_pres", m.ObjectPres, "ext_object_pres", m.ExtObjectPres, "list_pres", m.ListPres,
		"ext_list_pres", m.ExtListPres, "default_pres", m.DefaultPres, "hierarchical", m.Hierarchical,
		"owners", strs(m.Owners), "std_required", strs(m.StdRequired), "periodicity", m.Periodicity,
		"write_mode", m.WriteMode, "register_type", m.RegisterType, "posting", m.Posting, "realtime", m.RealTime,
		"register_records", strs(m.RegisterRecords), "records_writing", m.RecordsWriting)
}
