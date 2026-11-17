// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/dcs.py
package dcs

import (
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

// ---------- схема компоновки данных отчёта ----------

// Param – параметр схемы: имя, заголовок, типы, элемент значения, доступен список значений, доступные значения (nil –
// не заданы), ограничение использования, использование «Всегда» (параметр нельзя выключить).
type Param struct {
	Name, Title        string
	Types              []string
	Value              *etree.Element
	List               bool
	Avail              []base.AvailValue
	Restricted, Always bool
	Expr               string // выражение схемы («&Период.ДатаНачала») | ""
}

// Field – поле набора данных или вычисляемое поле схемы: путь, заголовок, типы (пусто – неизвестен), доступные
// значения (nil – не заданы).
type Field struct {
	Path, Title string
	Types       []string
	Avail       []base.AvailValue
}

// DataSet – набор данных схемы (_dataset): имя, вид (query | object | union | ?), запрос, имя объекта внешнего
// набора, поля [(путь к данным, поле набора)], наборы объединения.
type DataSet struct {
	Name, Kind, Query, Object string
	Fields                    [][2]string
	Items                     []*DataSet
}

// Link – связь наборов данных (_link): источник, приёмник, их выражения, параметр запроса приёмника, разрешён список
// значений параметра, начальное выражение рекурсивной связи, условие связи.
type Link struct {
	Src, Dst, SrcExpr, DstExpr, Param string
	List                              bool
	Start, Cond                       string
}

// Calc – вычисляемое поле (calc): путь, выражение, типы.
type Calc struct {
	Path, Expr string
	Types      []string
}

// Schema – схема: Variants – варианты настроек; Params – {имя в нижнем регистре: параметр}; Fields – {путь в нижнем
// регистре: поле}; MetaOf – метаданные источников запросов (nil – тип поля без valueType неизвестен); Queries – типы
// колонок запросов (nil – без MetaOf); Totals – ресурсы {путь: выражение итога}; Appearance – оформление полей {путь:
// {параметр: значение}} (Формат, MinWidth, MaxWidth ...) – для вывода результата; Sets, Links, Calc – для компоновки в
// коллекцию значений (режим примера мастера).
type Schema struct {
	Name       string
	Variants   []*base.DcVariant
	Params     *py.Dict[string, *Param]
	Fields     *py.Dict[string, *Field]
	MetaOf     *MetaOf
	Queries    *QueryTypes
	Totals     *py.Dict[string, string]
	Appearance *py.Dict[string, *py.Dict[string, string]]
	Sets       []*DataSet
	Links      []*Link
	Calc       *py.Dict[string, *Calc]
	// Code – схема, которую собрал код (_CodeSchema, rt: «Сформировать» по ней): заголовки, типы и поиск полей – её;
	// nil – схема из макета
	Code SchemaFields

	// TotalGroups – «Рассчитывать по» ресурсов (только Go, base.Ext: dcsresult; ext_totals.go)
	TotalGroups map[string][]string

	ds map[*etree.Element]*py.Dict[string, []string] // _ds: типы полей набора
}

// SchemaFields – заголовок, типы и поиск поля схемы (_CodeSchema: field_title, field_types, find_field).
type SchemaFields interface {
	FieldTitle(path string) string
	FieldTypes(path string) []string
	FindField(path string) *base.SchemaField
}

var _ base.SchemaBase = (*Schema)(nil)

// NewSchema – Schema(text, name, meta_of): разбор макета Template.xml; ошибка – *etree.ParseError (ET.ParseError).
func NewSchema(text, name string, metaOf *MetaOf) (*Schema, error) {
	root, err := etree.FromText(text)
	if err != nil {
		return nil, err
	}
	s := &Schema{Name: name, ds: map[*etree.Element]*py.Dict[string, []string]{}}
	s.Variants = []*base.DcVariant{}
	for _, v := range Kids(root, "settingsVariant") {
		s.Variants = append(s.Variants, &base.DcVariant{Name: TextS(v, "name"), Title: Local(Kid(v, "presentation")),
			Settings: Kid(v, "settings")})
	}
	s.Params = py.NewDict[string, *Param]()
	for _, p := range Kids(root, "parameter") {
		n := TextS(p, "name")
		title := Local(Kid(p, "title"))
		if title == "" {
			title = source.Humanize(n)
		}
		lst, _ := Text(p, "valueListAllowed")
		restr, _ := Text(p, "useRestriction")
		use, _ := Text(p, "use")
		s.Params.Set(py.Lower(n), &Param{Name: n, Title: title, Types: Vtypes(Kid(p, "valueType")),
			Value: Kid(p, "value"), List: lst == "true", Avail: Avail(p), Restricted: restr == "true",
			Always: use == "Always", Expr: TextS(p, "expression")})
	}
	s.Fields = py.NewDict[string, *Field]()
	s.MetaOf = metaOf
	// ресурсы (поле с выражением итога) и оформление полей (Формат, MinWidth, MaxWidth, ...) – для вывода
	// результата (dcsresult)
	s.Totals = py.NewDict[string, string]()
	for _, t := range Kids(root, "totalField") {
		s.Totals.Set(py.Lower(TextS(t, "dataPath")), TextS(t, "expression"))
	}
	s.TotalGroups = extTotalGroups(root)
	s.Appearance = py.NewDict[string, *py.Dict[string, string]]()
	if metaOf != nil {
		params := map[string][]string{}
		for k, v := range s.Params.All() {
			if len(v.Types) > 0 {
				params[k] = v.Types
			}
		}
		s.Queries = NewQueryTypes(metaOf, params)
	}
	for _, ds := range Kids(root, "dataSet") {
		s.fields(ds)
	}
	for _, f := range Kids(root, "calculatedField") {
		s.field(f, nil)
	}
	// для компоновки в коллекцию значений (режим примера мастера): наборы данных, связи, вычисляемые поля
	s.Sets = []*DataSet{}
	for _, ds := range Kids(root, "dataSet") {
		s.Sets = append(s.Sets, dataset(ds))
	}
	s.Links = []*Link{}
	for _, x := range Kids(root, "dataSetLink") {
		s.Links = append(s.Links, link(x))
	}
	s.Calc = py.NewDict[string, *Calc]()
	for _, f := range Kids(root, "calculatedField") {
		dp := TextS(f, "dataPath")
		s.Calc.Set(py.Lower(dp), &Calc{Path: dp, Expr: TextS(f, "expression"), Types: Vtypes(Kid(f, "valueType"))})
	}
	return s, nil
}

func (s *Schema) fields(ds *etree.Element) {
	types := s.dsTypes(ds)
	for _, f := range Kids(ds, "field") {
		t, _ := types.Get(py.Lower(TextS(f, "dataPath")))
		s.field(f, t)
	}
	for _, sub := range Kids(ds, "item") { // наборы данных объединения
		s.fields(sub)
	}
}

func (s *Schema) field(f *etree.Element, types []string) {
	dp, _ := Text(f, "dataPath")
	ap := Kid(f, "appearance")
	low := py.Lower(dp)
	if dp != "" && ap != nil && !s.Appearance.Has(low) {
		a := py.NewDict[string, string]()
		for _, i := range Kids(ap, "item") {
			if u, ok := Text(i, "use"); ok && u == "false" {
				continue
			}
			a.Set(TextS(i, "parameter"), Local(Kid(i, "value")))
		}
		s.Appearance.Set(low, a)
	}
	if dp != "" && !s.Fields.Has(low) {
		if len(types) == 0 {
			types = Vtypes(Kid(f, "valueType"))
		}
		s.Fields.Set(low, &Field{Path: dp, Title: Local(Kid(f, "title")), Types: types, Avail: Avail(f)})
	}
}

// dsTypes – _ds_types: {путь поля в нижнем регистре: типы} набора данных: тип из схемы; без него у набора-запроса –
// тип колонки запроса (имя колонки – field), у объединения – типы поля во всех его наборах (где поле есть; неизвестен
// в одном – неизвестен); пусто – неизвестен.
func (s *Schema) dsTypes(ds *etree.Element) *py.Dict[string, []string] {
	if got, ok := s.ds[ds]; ok {
		return got
	}
	kind := rpartition(xsiType(ds), ":")
	var subs []*py.Dict[string, []string]
	for _, x := range Kids(ds, "item") {
		subs = append(subs, s.dsTypes(x))
	}
	var cols Cols
	out := py.NewDict[string, []string]()
	for _, f := range Kids(ds, "field") {
		dp := py.Lower(TextS(f, "dataPath"))
		col := TextS(f, "field")
		if col == "" {
			col = dp
		}
		col = py.Lower(col)
		types := Vtypes(Kid(f, "valueType"))
		if dp != "" && len(types) == 0 && s.Queries != nil && kind == "DataSetQuery" {
			if cols == nil {
				cols = s.queryColumns(TextS(ds, "query"))
			}
			bits := strings.Split(col, ".")
			c, _ := cols.Get(bits[0])
			types = c.Types
			if types == nil {
				types = []string{}
			}
			for _, attr := range bits[1:] {
				if len(types) == 1 {
					types = s.Queries.AttrOf(types[0], attr)
					if types == nil {
						types = []string{}
					}
				} else {
					types = []string{}
				}
			}
		} else if dp != "" && len(types) == 0 && len(subs) > 0 {
			var got [][]string
			all := true
			for _, sub := range subs {
				if g, ok := sub.Get(col); ok {
					got = append(got, g)
					all = all && len(g) > 0
				}
			}
			if len(got) == 0 || !all {
				types = []string{}
			} else {
				var flat []string
				for _, g := range got {
					flat = append(flat, g...)
				}
				types = uniq(flat)
			}
		}
		if dp != "" {
			out.Set(dp, append([]string{}, types...))
		}
	}
	s.ds[ds] = out
	return out
}

// queryColumns – self.queries.columns(...) с except (RecursionError, re.error, IndexError, ValueError): {}.
func (s *Schema) queryColumns(q string) (cols Cols) {
	err := py.Catch(func() { cols = s.Queries.Columns(q) })
	if err != nil {
		switch err.Type {
		case "RecursionError", "error", "IndexError", "ValueError":
			return py.NewDict[string, Col]()
		}
		panic(err)
	}
	return cols
}

// Variant – вариант по имени (ключу); key nil – первый вариант схемы (так открывает платформа без ключа).
func (s *Schema) Variant(key *string) *base.DcVariant {
	if key == nil {
		if len(s.Variants) > 0 {
			return s.Variants[0]
		}
		return nil
	}
	k := py.Lower(*key)
	for _, v := range s.Variants {
		if py.Lower(v.Name) == k {
			return v
		}
	}
	return nil
}

// FieldTitle – field_title: заголовок поля: из схемы; путь через точку – заголовки частей через точку; нет – имя по
// словам.
func (s *Schema) FieldTitle(path string) string {
	if s.Code != nil {
		return s.Code.FieldTitle(path)
	}
	if f, ok := s.Fields.Get(py.Lower(path)); ok && f.Title != "" {
		return f.Title
	}
	parts := strings.Split(path, ".")
	if len(parts) > 1 {
		head := strings.Join(parts[:len(parts)-1], ".")
		t := ""
		if h, ok := s.Fields.Get(py.Lower(head)); ok && h.Title != "" {
			t = h.Title
		} else {
			t = source.Humanize(head)
		}
		return t + "." + source.Humanize(parts[len(parts)-1])
	}
	return source.Humanize(path)
}

// FieldTypes – field_types: типы поля схемы (копия); поля нет – пусто.
func (s *Schema) FieldTypes(path string) []string {
	if s.Code != nil {
		return s.Code.FieldTypes(path)
	}
	if f, ok := s.Fields.Get(py.Lower(path)); ok {
		return append([]string{}, f.Types...)
	}
	return []string{}
}

// FindField – find_field: доступное поле по пути (ДоступныеПоляОтбора.НайтиПоле): путь, заголовок, типы (пусто – тип
// неизвестен), доступные значения; поле через точку от поля схемы – заголовок по частям, тип неизвестен; nil – поля в
// схеме нет (доступно ли оно, неизвестно: поля ресурсов, характеристик, параметров).
func (s *Schema) FindField(path string) *base.SchemaField {
	if s.Code != nil {
		return s.Code.FindField(path)
	}
	low := py.Lower(path)
	if f, ok := s.Fields.Get(low); ok {
		t := f.Title
		if t == "" {
			t = source.Humanize(f.Path)
		}
		return &base.SchemaField{Path: f.Path, Title: t, Types: append([]string{}, f.Types...), Avail: f.Avail}
	}
	head, _, dot := strings.Cut(low, ".")
	if dot && s.Fields.Has(head) {
		return &base.SchemaField{Path: path, Title: s.FieldTitle(path), Types: []string{}}
	}
	return nil
}

// SchemaVariants – variants (base.SchemaBase).
func (s *Schema) SchemaVariants() []*base.DcVariant { return s.Variants }

// SchemaAppearance – appearance (base.SchemaBase).
func (s *Schema) SchemaAppearance() *py.Dict[string, *py.Dict[string, string]] { return s.Appearance }

var reSchemaName = pyre.MustCompile(`<MainDataCompositionSchema>[^<.]+\.[^<.]+\.Template\.([^<]+)</MainDataCompositionSchema>`, 0)

// SchemaName – schema_name: имя макета основной схемы из XML объекта (MainDataCompositionSchema); "" – None.
func SchemaName(objectXML string) string {
	if m := reSchemaName.Search(objectXML); m != nil {
		return m.Group(1)
	}
	return ""
}

// Load – load: основная схема отчёта → Schema или nil (схемы нет или макет не прочитан); ошибка – чтения файла
// (source) или разбора XML (ParseError), как исключение Python.
func Load(repo *source.Repo, t, name, objectXML string) (*Schema, error) {
	tpl := SchemaName(objectXML)
	dir, ok := source.TypeDirs.Get(t)
	if tpl == "" || !ok {
		return nil, nil
	}
	text, ok, err := repo.Read(dir+"/"+name+"/Templates/"+tpl+"/Ext/Template.xml", "")
	if err != nil {
		return nil, err
	}
	if !ok || text == "" {
		return nil, nil
	}
	return NewSchema(text, tpl, MetaReader(repo))
}

// MetaReader – meta_reader: meta_of(вид, имя) для типов колонок запроса: метаданные объекта конфигурации (LoadMeta) с
// реквизитами расширений и раскрытыми определяемыми типами; объекта нет или XML не прочитан – nil. Кеш – на читателя.
func MetaReader(repo *source.Repo) *MetaOf {
	var mu sync.Mutex
	cache := map[[2]string]*meta.Meta{}
	read := func(kind, name string) *meta.Meta {
		if !source.TypeDirs.Has(kind) {
			return nil
		}
		var out *meta.Meta
		// except Exception: источник не прочитан – тип его колонок неизвестен
		if err := py.Catch(func() {
			text, ok, err := repo.ObjectXML(kind, name)
			if err != nil || !ok || text == "" {
				return
			}
			m, err := meta.LoadMeta(text)
			if err != nil {
				return
			}
			ext, err := repo.ObjectXMLExt(kind, name)
			if err != nil {
				return
			}
			if m, err = meta.MergeMeta(m, ext); err != nil {
				return
			}
			if m, err = meta.ExpandDefinedTypes(m, repo.DefinedType); err != nil {
				return
			}
			out = m
		}); err != nil {
			return nil
		}
		return out
	}
	return &MetaOf{
		Of: func(kind, name string) *meta.Meta {
			key := [2]string{kind, name}
			mu.Lock()
			m, ok := cache[key]
			mu.Unlock()
			if ok {
				return m
			}
			m = read(kind, name)
			mu.Lock()
			if old, ok := cache[key]; ok {
				m = old
			} else {
				cache[key] = m
			}
			mu.Unlock()
			return m
		},
		// типы значения константы (таблица константы и таблица констант в запросе – QueryTypes.column)
		ConstantTypes: func(name string) []string {
			var out []string
			if err := py.Catch(func() {
				n, err := repo.ProperName("Constant", name)
				if err != nil {
					return
				}
				t, err := repo.ConstantTypes(n)
				if err != nil {
					return
				}
				out = t
			}); err != nil {
				return []string{}
			}
			if out == nil {
				return []string{}
			}
			return out
		},
	}
}

// dataset – _dataset: набор данных схемы.
func dataset(ds *etree.Element) *DataSet {
	kind := rpartition(xsiType(ds), ":")
	k := map[string]string{"DataSetQuery": "query", "DataSetObject": "object", "DataSetUnion": "union"}[kind]
	if k == "" {
		k = "?"
	}
	out := &DataSet{Name: TextS(ds, "name"), Kind: k, Query: TextS(ds, "query"), Object: TextS(ds, "objectName"),
		Fields: [][2]string{}, Items: []*DataSet{}}
	for _, f := range Kids(ds, "field") {
		if strings.HasSuffix(xsiType(f), "DataSetFieldField") {
			fl := TextS(f, "field")
			if fl == "" {
				fl = TextS(f, "dataPath")
			}
			out.Fields = append(out.Fields, [2]string{TextS(f, "dataPath"), fl})
		}
	}
	for _, s := range Kids(ds, "item") {
		out.Items = append(out.Items, dataset(s))
	}
	return out
}

// link – _link: связь наборов данных.
func link(el *etree.Element) *Link {
	lst, _ := Text(el, "parameterListAllowed")
	return &Link{Src: TextS(el, "sourceDataSet"), Dst: TextS(el, "destinationDataSet"),
		SrcExpr: TextS(el, "sourceExpression"), DstExpr: TextS(el, "destinationExpression"),
		Param: TextS(el, "parameter"), List: lst != "false", Start: TextS(el, "startExpression"),
		Cond: TextS(el, "linkConditionExpression")}
}
