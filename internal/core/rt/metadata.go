// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/core/rt/metadata.py
package rt

import (
	"errors"
	"math/big"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

// metadataState – поля раздела metadata, нужные только ему (ленивые атрибуты Python, кеши Go):
// встроена в Engine, заводит и правит раздел.
type metadataState struct {
	// metaObjects – _meta_objects: вид → объекты метаданных вида из каталога (MetaObjects); nil – не заведён
	metaObjects map[string][]base.Value
}

// Функции примера (sample) у раздела – значения словаря Sample:
//   - "subsystem": func(names []string) *Dict – подсистема по пути имён: {"kids": [имена], "cmd": ...}; nil – None;
//   - "defined_type": func(name string) string – XML определяемого типа; "" – нет;
//   - "template": func(kind string, name base.Value, x string) base.Value – текст макета; nil – None
//     (name nil – общий макет); исключение – как нет;
//   - "const_types": func(name string) []string – типы константы.

// metaRtSp – Sp("meta", путь).
func metaRtSp(path string) *base.Sp { return &base.Sp{Kind: "meta", Name: path} }

// metaRtName – str(meta["name"]): имени нет – «None».
func metaRtName(m *Meta) string {
	if m.Name == meta.NoName {
		return "None"
	}
	return m.Name
}

// metaRtOwn – «Вид.Имя» объекта формы.
func (e *Engine) metaRtOwn() string { return e.Meta.Kind + "." + metaRtName(e.Meta) }

// metaRtSample – sample.get(k) (нет примера – None).
func (e *Engine) metaRtSample(k string) any {
	if e.Sample == nil {
		return nil
	}
	v, _ := e.Sample.Get(k)
	return v
}

// metaRtFact – facts.get(k): факты конфигурации (пример мастера или exact; нет – None).
func (e *Engine) metaRtFact(k string) any {
	if e.Facts == nil {
		return nil
	}
	v, _ := e.Facts.Get(k)
	return v
}

// metaRtSubName – k.name.partition(".")[2].split("/")[-1]: имя подсистемы Sp("meta", "Subsystem.А/Б") – «Б».
func metaRtSubName(name string) string {
	_, rest, _ := strings.Cut(name, ".")
	return metaRtLast(rest, "/")
}

// metaRtLang – sample["language"] (пример задал язык) или nil.
func (e *Engine) metaRtLang() []any {
	l := anyList(e.metaRtSample("language"))
	if len(l) == 0 {
		return nil
	}
	return l
}

// metaRtStr – str(x) значения данных примера.
func metaRtStr(x any) string {
	if s, ok := x.(string); ok {
		return s
	}
	if x == nil {
		return "None"
	}
	return py.Str(x)
}

// metaRtLast – path.split(sep)[-1].
func metaRtLast(s, sep string) string {
	i := strings.LastIndex(s, sep)
	return s[i+len(sep):]
}

// metaRtUnpack2 – a, b = s.split(sep): частей не две – ValueError Python.
func metaRtUnpack2(s, sep string) (string, string) {
	p := strings.Split(s, sep)
	if len(p) > 2 {
		py.Throw("ValueError", "too many values to unpack (expected 2)")
	}
	if len(p) < 2 {
		py.Throw("ValueError", "not enough values to unpack (expected 2, got 1)")
	}
	return p[0], p[1]
}

// metaRtOf – meta_of(вид, имя) режима примера: метаданные объекта или nil.
func (e *Engine) metaRtOf(kind, name string) *meta.Meta {
	if e.MetaOf == nil {
		py.Throw("AttributeError", "'Engine' object has no attribute 'meta_of'")
	}
	if e.MetaOf.Of == nil {
		return nil
	}
	return e.MetaOf.Of(kind, name)
}

// FormFullName – form_full_name: Форма.ИмяФормы – полное имя формы, как у платформы:
// «Документ.Имя.Форма.ФормаДокумента», у общей формы – «ОбщаяФорма.Имя». По нему диспетчеры БСП и конфигурации
// выбирают менеджер объекта и настройки формы. Имя формы сборщик не передал (meta["form"]) – неизвестно.
func (e *Engine) FormFullName() base.Value {
	form := e.Meta.Form
	if form == "" {
		return base.U
	}
	if common := source.CommonForm(form); common != "" {
		return "ОбщаяФорма." + common
	}
	return base.Get(base.RuKinds, e.Meta.Kind, e.Meta.Kind) + "." + metaRtName(e.Meta) + ".Форма." + form
}

// MetaProper – meta_proper: Имя объекта метаданных, как в конфигурации (из каталога); не знаем объект – как написано в
// коде.
func (e *Engine) MetaProper(t, key, text string) string {
	if t == "CommonModule" {
		if v, ok := e.Catalog.Common.Get(key); ok {
			return v
		}
		return text
	}
	if v, ok := e.Catalog.Objects.Get(t + "." + key); ok {
		return v
	}
	return text
}

// MetaMember – meta_member: свойство объекта метаданных Sp("meta", путь): "" – Метаданные, "#Document" – коллекция,
// "Document.Имя" – объект, "Document.Имя#Реквизит" – его коллекция, "Document.Имя.Реквизит.X" – реквизит.
func (e *Engine) MetaMember(path, key, text string) base.Value {
	if truthy(e.Facts) {
		if got := e.SampleMetaMember(path, key, text); got != base.Missing {
			return got
		}
	}
	if path == "" && (key == "свойстваобъектов" || key == "objectproperties") {
		return metaRtSp("@СвойстваОбъектов")
	}
	if path == "@СвойстваОбъектов" {
		// Метаданные.СвойстваОбъектов.Проведение.Разрешить – значение системного перечисления (sysenum)
		if v, ok := base.ObjPropEnums.Get(key); ok {
			return &base.Sp{Kind: "sysenum", Name: v}
		}
		if base.Ext && (key == "режимзаписирегистра" || key == "registerwritemode") {
			return &base.Sp{Kind: "sysenum", Name: "режимзаписирегистра"}
		}
		if base.Ext && (key == "видрегистранакопления" || key == "accumulationregistertype") {
			return &base.Sp{Kind: "sysenum", Name: "видрегистранакопления"}
		}
		return base.U
	}
	if path == "" {
		t, ok := base.MetaColl.Get(key)
		if !ok && truthy(e.Sample) && (key == "общиемакеты" || key == "commontemplates") {
			return metaRtSp("#CommonTemplate")
		}
		if t != "" {
			return metaRtSp("#" + t)
		}
		return base.U
	}
	if strings.HasPrefix(path, "#") {
		return metaRtSp(path[1:] + "." + e.MetaProper(path[1:], key, text))
	}
	if strings.Contains(path, "#") {
		owner, sub := metaRtUnpack2(path, "#")
		return metaRtSp(owner + "." + sub + "." + text)
	}
	parts := strings.Split(path, ".")
	if key == "имя" || key == "name" {
		return parts[len(parts)-1]
	}
	own := e.metaRtOwn()
	if len(parts) == 2 {
		if base.Ext && parts[0] == "InformationRegister" && (key == "режимзаписи" || key == "writemode") {
			if m := e.extMetaOf(parts[0], parts[1]); m != nil {
				switch m.WriteMode {
				case "Independent":
					return &base.SysVal{Enum: "режимзаписирегистра", Name: "независимый"}
				case "RecorderSubordinate":
					return &base.SysVal{Enum: "режимзаписирегистра", Name: "подчинениерегистратору"}
				}
			}
		}
		if base.Ext && parts[0] == "AccumulationRegister" && (key == "видрегистра" || key == "registertype") {
			// вид регистра накопления – по метаданным: по нему ERP решает, есть ли у записей ВидДвижения
			// (РасчетСебестоимостиПрикладныеАлгоритмы.СформироватьОписаниеРегистра)
			if m := e.extMetaOf(parts[0], parts[1]); m != nil {
				if m.RegisterType == "Turnovers" {
					return &base.SysVal{Enum: "видрегистранакопления", Name: "обороты"}
				}
				return &base.SysVal{Enum: "видрегистранакопления", Name: "остатки"}
			}
		}
		if sub := base.Get(base.MetaSub, key, ""); sub != "" {
			return metaRtSp(path + "#" + sub)
		}
		if (key == "синоним" || key == "synonym") && path == own {
			return e.Meta.Synonym
		}
		if (key == "движения" || key == "registerrecords") && (e.Movements && path == own ||
			e.BaseLive() && parts[0] == "Document" || e.extRegRecs != nil && parts[0] == "Document") {
			// регистры движений документа (MovMetaRegs; пример мастера – любого документа: проведение объекта
			// набора, setobjPost; (base.Ext) с данными базы – любого документа по индексу движений, ext_meta_coll.go)
			return metaRtSp(path + "#Движения")
		}
		if (key == "проведение" || key == "posting") && path == own && e.Meta.Kind == "Document" {
			// Объект.Метаданные().Проведение – по метаданным, без базы (Метаданные.СвойстваОбъектов.Проведение)
			if e.Meta.Posting {
				return &base.SysVal{Enum: "проведение", Name: "разрешить"}
			}
			return &base.SysVal{Enum: "проведение", Name: "запретить"}
		}
	}
	if len(parts) == 4 && parts[2] == "Реквизит" && (key == "значениезаполнения" || key == "fillvalue") {
		return e.metaFillValue(parts)
	}
	if len(parts) == 4 && parts[2] == "ТабличнаяЧасть" && base.Get(base.MetaSub, key, "") == "Реквизит" && e.Track {
		return metaRtSp(path + "#Реквизит") // реквизиты табличной части (MetaItems) – пример мастера
	}
	if e.Rt().Mech.Platform && (len(parts) == 4 || len(parts) == 6) && py.Lower(parts[0]+"."+parts[1]) == py.Lower(own) {
		if got := e.ownMetaMember(path, parts, key); got != base.Missing {
			return got
		}
	}
	if truthy(e.Sample) && (key == "синоним" || key == "synonym") {
		return e.MetaSynonym(parts)
	}
	if base.Ext && (key == "тип" || key == "type") {
		return e.extMetaType(parts) // (base.Ext) тип поля объекта метаданных: ext_meta_type.go
	}
	return base.U
}

// ConfigVersion – config_version: Метаданные.Версия – версия конфигурации из примера (sample["config_version"]:
// значение или функция) | "".
func (e *Engine) ConfigVersion() string {
	switch v := dictGet(e.Sample, "config_version").(type) {
	case string:
		return v
	case func() string:
		return v()
	}
	return ""
}

// ConfigExtensions – config_extensions: расширения конфигурации базы примера (sample["extensions"]: список имён или
// функция); ok false – неизвестны.
func (e *Engine) ConfigExtensions() ([]string, bool) {
	v := dictGet(e.Sample, "extensions")
	if f, ok := v.(func() []string); ok {
		return f(), true
	}
	switch x := v.(type) {
	case []string:
		return slices.Clone(x), true
	case []any:
		out := make([]string, 0, len(x))
		for _, y := range x {
			s, _ := y.(string)
			out = append(out, s)
		}
		return out, true
	}
	return nil, false
}

// ownMetaMember – own_meta_member: метаданные своего объекта (MECH platform) – по его метаданным, без примера мастера:
// реквизиты табличной части (Метаданные().ТабличныеЧасти[Имя].Реквизиты) и синонимы реквизита, табличной части, её
// реквизита (ERP ДенежныеСредстваСервер: «Поле "%1" не заполнено» с синонимом реквизита расшифровки платежа). Нет
// такого в метаданных – неизвестно; другое свойство – base.Missing (как без механизма).
func (e *Engine) ownMetaMember(path string, parts []string, key string) base.Value {
	syn := key == "синоним" || key == "synonym"
	findTs := func(name string) *meta.TS {
		for n, x := range e.Meta.TS.All() {
			if py.Lower(n) == py.Lower(name) {
				return x
			}
		}
		return nil
	}
	findAttr := func(d *py.Dict[string, *meta.Attr], name string) *meta.Attr {
		for n, x := range d.All() {
			if py.Lower(n) == py.Lower(name) {
				return x
			}
		}
		return nil
	}
	synOr := func(s, name string) base.Value {
		if s != "" {
			return s
		}
		return source.Humanize(name)
	}
	if len(parts) == 4 && parts[2] == "ТабличнаяЧасть" {
		ts := findTs(parts[3])
		if base.Get(base.MetaSub, key, "") == "Реквизит" {
			if ts != nil {
				return metaRtSp(path + "#Реквизит")
			}
			return base.U
		}
		if syn {
			if ts == nil {
				return base.U
			}
			return synOr(ts.Synonym, parts[3])
		}
		return base.Missing
	}
	if len(parts) == 4 && parts[2] == "Реквизит" && syn {
		if a := findAttr(e.Meta.Attrs, parts[3]); a != nil {
			return synOr(a.Synonym, parts[3])
		}
		return base.U
	}
	if len(parts) == 6 && parts[2] == "ТабличнаяЧасть" && parts[4] == "Реквизит" && syn {
		var cols *py.Dict[string, *meta.Attr]
		if ts := findTs(parts[3]); ts != nil {
			cols = ts.Cols
		}
		if c := findAttr(cols, parts[5]); c != nil {
			return synOr(c.Synonym, parts[5])
		}
		return base.U
	}
	return base.Missing
}

// SampleMetaMember – sample_meta_member: Метаданные в режиме примерных данных: основной язык и его код, подсистемы
// (дерево из выгрузки); в примере мастера – тип определяемого типа (ОписаниеТипов с квалификаторами). Не про это –
// base.Missing.
func (e *Engine) SampleMetaMember(path, key, text string) base.Value {
	if e.Track && strings.HasPrefix(path, "DefinedType.") && (key == "тип" || key == "type") {
		_, name, _ := strings.Cut(path, ".")
		return e.DefinedTd(name)
	}
	if path == "" && (key == "версия" || key == "version") && e.ConfigVersion() != "" {
		return e.ConfigVersion() // свойство конфигурации Version (Configuration.xml)
	}
	var lang []any
	if l := e.metaRtFact("language"); truthy(l) {
		lang = anyList(l)
	}
	if path == "" && (key == "основнойязык" || key == "defaultlanguage") && lang != nil {
		return metaRtSp("Language." + metaRtStr(lang[0]))
	}
	if e.Track && path == "" && (key == "общиекоманды" || key == "commoncommands") {
		return metaRtSp("#CommonCommand") // общие команды: Метаданные.ОбщиеКоманды.Имя.Имя – пример мастера
	}
	if strings.HasPrefix(path, "Language.") && (key == "кодязыка" || key == "languagecode") && lang != nil {
		if path == "Language."+metaRtStr(lang[0]) {
			if len(lang) < 2 {
				py.Throw("IndexError", "list index out of range")
			}
			return lang[1]
		}
		return base.U
	}
	if strings.HasPrefix(path, "#Subsystem") && key != "количество" && key != "count" {
		if kids := e.SubsystemKids(path); kids != nil {
			for _, k := range kids {
				if py.Lower(metaRtSubName(k.(*base.Sp).Name)) == key {
					return k
				}
			}
			return base.U
		}
	}
	if strings.HasPrefix(path, "Subsystem.") {
		names := strings.Split(path[len("Subsystem."):], "/")
		switch key {
		case "имя", "name":
			return names[len(names)-1]
		case "подсистемы", "subsystems":
			return metaRtSp("#Subsystem:" + strings.Join(names, "/"))
		case "включатьвкомандныйинтерфейс", "includeincommandinterface":
			if fn := e.metaRtFact("subsystem"); truthy(fn) {
				info := metaRtSubsystem(fn, names)
				if info == nil || info.Len() == 0 {
					return base.U
				}
				v, ok := info.Get("cmd")
				if !ok {
					py.Throw("KeyError", py.ReprStr("cmd"))
				}
				return v
			}
		case "полноеимя", "fullname":
			return "Подсистема." + strings.Join(names, ".Подсистема.")
		}
	}
	return base.Missing
}

// metaRtSubsystem – sample["subsystem"](names).
func metaRtSubsystem(fn any, names []string) *Dict {
	f, ok := fn.(func([]string) *Dict)
	if !ok {
		py.Throw("TypeError", "'"+reflect.TypeOf(fn).String()+"' object is not callable")
	}
	return f(names)
}

// DefinedTd – defined_td: Метаданные.ОпределяемыеТипы.Имя.Тип → ОписаниеТипов по XML определяемого типа (типы и
// квалификаторы); не прочитан, тип не описать – неизвестно.
func (e *Engine) DefinedTd(name string) base.Value {
	xml := ""
	if fn, ok := e.metaRtSample("defined_type").(func(string) string); ok && fn != nil {
		xml = fn(name)
	}
	if xml == "" {
		return base.U
	}
	root, err := etree.FromText(xml)
	if err != nil {
		var pe *etree.ParseError
		if errors.As(err, &pe) {
			return base.U
		}
		panic(err)
	}
	if len(root.Children) == 0 {
		py.Throw("IndexError", "child index out of range")
	}
	p := root.Children[0].Find("{*}Properties")
	if p == nil {
		return base.U
	}
	a, err := meta.AttrOf(p)
	if err != nil {
		panic(err)
	}
	td, ok := base.Td(a.Types).(*base.TypeDesc)
	if !ok {
		return base.U
	}
	// квалификаторы по ключу: datetime (всегда Булево), digits, fraction, length – известные числа
	q := []base.Qual{{K: "datetime", V: a.DateTime}}
	for _, x := range []struct {
		k string
		v *int
	}{{"digits", a.Digits}, {"fraction", a.Fraction}, {"length", a.Length}} {
		if x.v != nil {
			q = append(q, base.Qual{K: x.k, V: int64(*x.v)})
		}
	}
	return &base.TypeDesc{Names: td.Names, Quals: q}
}

// SubsystemKids – subsystem_kids: Подчинённые подсистемы коллекции «#Subsystem[:Имя/Имя...]» → [Sp meta] или None
// (дерево неизвестно).
// nil – None.
func (e *Engine) SubsystemKids(path string) []base.Value {
	fn := e.metaRtFact("subsystem")
	if !truthy(fn) {
		return nil
	}
	paths, ok := e.subKids[path]
	if !ok {
		paths = metaRtKids(fn, path)
		if e.subKids == nil {
			e.subKids = map[string][]string{}
		}
		e.subKids[path] = paths
	}
	if paths == nil {
		return nil
	}
	// Sp – свои на каждый вызов (как у Python: тождество значений), но одним выделением
	sps := make([]base.Sp, len(paths))
	out := make([]base.Value, len(paths))
	for i, p := range paths {
		sps[i] = base.Sp{Kind: "meta", Name: p}
		out[i] = &sps[i]
	}
	return out
}

// metaRtKids – пути подчинённых подсистем коллекции path (SubsystemKids: имена Sp); nil – None.
func metaRtKids(fn any, path string) []string {
	names := []string{}
	if _, rest, ok := strings.Cut(path, ":"); ok {
		for _, x := range strings.Split(rest, "/") {
			if x != "" {
				names = append(names, x)
			}
		}
	}
	info := metaRtSubsystem(fn, names)
	if info == nil {
		return nil
	}
	kids, ok := info.Get("kids")
	if !ok {
		py.Throw("KeyError", py.ReprStr("kids"))
	}
	// путь подчинённой – «Subsystem.» и имена через «/» с её именем: начало – одно на все
	prefix := "Subsystem."
	if len(names) > 0 {
		prefix += strings.Join(names, "/") + "/"
	}
	kl := anyList(kids)
	out := make([]string, 0, len(kl))
	for _, k := range kl {
		out = append(out, prefix+metaRtStr(k))
	}
	return out
}

// MetaObjects – meta_objects: Коллекция объектов метаданных вида (Метаданные.ПланыСчетов, Метаданные.Справочники ...) –
// режим примерных данных: объекты конфигурации и расширений этого вида в порядке конфигурации (каталог) → [Sp meta] или
// None – вид, объектов которого каталог не перечисляет (общие модули, константы, роли ...), или каталог пуст.
// nil – None.
func (e *Engine) MetaObjects(kind string) []base.Value {
	objs := e.Catalog.Objects
	if !source.TypeDirs.Has(kind) || objs.Len() == 0 {
		return nil
	}
	if e.metaObjects == nil {
		e.metaObjects = map[string][]base.Value{}
	}
	if _, ok := e.metaObjects[kind]; !ok {
		out := []base.Value{}
		for k, n := range objs.All() {
			if head, _, _ := strings.Cut(k, "."); head == kind {
				out = append(out, metaRtSp(kind+"."+n))
			}
		}
		e.metaObjects[kind] = out
	}
	return e.metaObjects[kind]
}

// MetaSynonym – meta_synonym: Синоним объекта метаданных другого объекта или его реквизита (Kind.Имя[.Вид.Имя]) –
// режим примерных данных.
func (e *Engine) MetaSynonym(parts []string) base.Value {
	if len(parts) < 2 {
		return base.U
	}
	m := e.metaRtOf(parts[0], parts[1])
	if m == nil {
		return base.U
	}
	if len(parts) == 2 {
		if m.Synonym != "" {
			return m.Synonym
		}
		return source.Humanize(parts[1])
	}
	if len(parts) == 4 {
		low := py.Lower(parts[3])
		for n, a := range m.Attrs.All() {
			if py.Lower(n) == low {
				if a.Synonym != "" {
					return a.Synonym
				}
				return source.Humanize(parts[3])
			}
		}
		for n, t := range m.TS.All() {
			if py.Lower(n) == low {
				return t.Synonym
			}
		}
		return base.U
	}
	return base.U
}

// metaRtRoles – роль реквизита по имени коллекции объекта метаданных.
var metaRtRoles = map[string]string{"Реквизит": "Attribute", "Ресурс": "Resource", "Измерение": "Dimension"}

// MetaItems – meta_items: Коллекция объекта метаданных (Kind.Имя#Реквизит | Ресурс | Измерение | ТабличнаяЧасть) по
// метаданным – режим примерных данных → [Sp meta] или None.
// nil – None.
func (e *Engine) MetaItems(path string) []base.Value {
	owner, sub := metaRtUnpack2(path, "#")
	parts := strings.Split(owner, ".")
	if len(parts) == 4 && parts[2] == "ТабличнаяЧасть" && sub == "Реквизит" && e.Track {
		// реквизиты табличной части объекта (ТабличныеЧасти.Имя.Реквизиты) – пример мастера
		m := e.metaRtOf(parts[0], parts[1])
		if m == nil {
			return nil
		}
		low := py.Lower(parts[3])
		for n, t := range m.TS.All() {
			if py.Lower(n) == low {
				out := []base.Value{}
				for _, c := range t.Cols.Keys() {
					out = append(out, metaRtSp(owner+"."+sub+"."+c))
				}
				return out
			}
		}
		return nil
	}
	if len(parts) != 2 {
		return nil
	}
	m := e.metaRtOf(parts[0], parts[1])
	if m == nil {
		return nil
	}
	if role, ok := metaRtRoles[sub]; ok {
		out := []base.Value{}
		for n, a := range m.Attrs.All() {
			r := a.Role
			if r == "" {
				r = "Attribute"
			}
			if r == role {
				out = append(out, metaRtSp(owner+"."+sub+"."+n))
			}
		}
		return out
	}
	if sub == "ТабличнаяЧасть" {
		out := []base.Value{}
		for _, n := range m.TS.Keys() {
			out = append(out, metaRtSp(owner+"."+sub+"."+n))
		}
		return out
	}
	return nil
}

// metaRtFindName – next((x for x in items if x.name.split(sep)[-1].lower() == low), None).
func metaRtFindName(items []base.Value, sep, low string) base.Value {
	for _, x := range items {
		if py.Lower(metaRtLast(x.(*base.Sp).Name, sep)) == low {
			return x
		}
	}
	return nil
}

// MetaMethod – meta_method: методы объекта метаданных (Содержит, Количество, Найти, ПолноеИмя, НайтиПоТипу,
// НайтиПоПолномуИмени).
func (e *Engine) MetaMethod(obj *base.Sp, key string, vals []base.Value) base.Value {
	path := obj.Name
	var x0 base.Value = base.U
	if len(vals) > 0 {
		x0 = vals[0]
	}
	isCount := key == "количество" || key == "count"
	isFind := key == "найти" || key == "find"
	if (e.Movements || e.Track) && strings.HasSuffix(path, "#Движения") && (key == "содержит" || key == "contains" || isCount) {
		// Метаданные().Движения документа (режим движений, пример мастера): регистры RegisterRecords
		regs := e.MovRegsOf(path)
		if isCount {
			return int64(len(regs))
		}
		if sp, ok := x0.(*base.Sp); ok && sp.Kind == "meta" {
			low := py.Lower(sp.Name)
			for _, r := range regs {
				if py.Lower(r) == low {
					return true
				}
			}
			return false
		}
		return base.U
	}
	facts, sample := truthy(e.Facts), truthy(e.Sample)
	if facts && strings.HasPrefix(path, "#Subsystem") && (isCount || isFind) {
		if kids := e.SubsystemKids(path); kids != nil {
			if isCount {
				return int64(len(kids))
			}
			s, ok := x0.(string)
			if !ok {
				return nil
			}
			for _, k := range kids {
				if py.Lower(metaRtSubName(k.(*base.Sp).Name)) == py.Lower(s) {
					return k
				}
			}
			return nil
		}
	}
	if facts && isCount && strings.HasPrefix(path, "#") && !strings.Contains(path, ":") {
		if items := e.MetaObjects(path[1:]); items != nil {
			return int64(len(items))
		}
	}
	if key == "полноеимя" || key == "fullname" {
		parts := strings.Split(path, ".")
		if strings.Contains(path, "#") || len(parts) < 2 {
			return base.U
		}
		return strings.Join(append([]string{base.Get(base.RuKinds, parts[0], parts[0])}, parts[1:]...), ".")
	}
	if path == "" && (key == "найтипотипу" || key == "findbytype") {
		tv, isT := x0.(*base.TypeV)
		if isT && !strings.Contains(tv.Name, ".") {
			return nil // тип платформы (Дата, Строка, Null...): объекта метаданных у него нет
		}
		pref, low := "", ""
		if isT {
			pref, low, _ = strings.Cut(tv.Name, ".")
		}
		if t := base.Get(base.RefKind, pref, ""); t != "" && low != "" {
			return metaRtSp(t + "." + e.MetaProper(t, low, low))
		}
		return base.U
	}
	if s, ok := x0.(string); ok && path == "" && (key == "найтипополномуимени" || key == "findbyfullname") {
		parts := strings.Split(s, ".")
		t := base.Get(base.KindByName, py.Lower(parts[0]), "")
		if t == "" || len(parts) < 2 {
			return base.U
		}
		return metaRtSp(strings.Join(append([]string{t, e.MetaProper(t, py.Lower(parts[1]), parts[1])}, parts[2:]...),
			"."))
	}
	s, isStr := x0.(string)
	if sample && isFind && isStr && (strings.HasSuffix(path, "#Макет") || path == "#CommonTemplate") {
		owner, _, _ := strings.Cut(path, "#")
		kind, name := "CommonTemplate", base.Value(nil)
		if owner != "" {
			p := strings.Split(owner, ".")
			if len(p) < 2 {
				py.Throw("ValueError", "not enough values to unpack (expected 2, got 1)")
			}
			kind, name = p[0], p[1]
		}
		var text base.Value
		if fn := e.metaRtSample("template"); truthy(fn) {
			text = metaRtTemplate(fn, kind, name, s)
		}
		if text == nil {
			return nil
		}
		if owner == "" {
			owner = "CommonTemplate"
		}
		return metaRtSp(owner + ".Макет." + s)
	}
	if sample && isFind && isStr && strings.Contains(path, "#") && !strings.HasPrefix(path, "#") {
		if items := e.MetaItems(path); items != nil {
			return metaRtFindName(items, ".", py.Lower(s))
		}
	}
	if isFind && isStr {
		own := e.metaRtOwn()
		low := py.Lower(s)
		if path == own+"#Реквизит" {
			for _, n := range e.Meta.Attrs.Keys() {
				if py.Lower(n) == low {
					return metaRtSp(own + ".Реквизит." + s)
				}
			}
			return nil
		}
		if path == "#CommonModule" {
			if proper, _ := e.Catalog.Common.Get(low); proper != "" {
				return metaRtSp("CommonModule." + proper)
			}
			if e.Catalog.Common.Len() > 0 {
				return nil
			}
			return base.U
		}
		if strings.HasPrefix(path, "#") && metaRtRefKind(path[1:]) {
			if proper, _ := e.Catalog.Objects.Get(path[1:] + "." + low); proper != "" {
				return metaRtSp(path[1:] + "." + proper)
			}
			if e.Catalog.Objects.Len() > 0 {
				return nil
			}
			return base.U
		}
		if path == "#Constant" && e.Track {
			if fn := e.metaRtSample("const_types"); truthy(fn) {
				// константа конфигурации (Метаданные.Константы.Найти) – есть, если у неё есть тип (пример мастера)
				f, ok := fn.(func(string) []string)
				if !ok {
					py.Throw("TypeError", "'"+reflect.TypeOf(fn).String()+"' object is not callable")
				}
				if len(f(s)) > 0 {
					return metaRtSp("Constant." + s)
				}
				return nil
			}
		}
	}
	if base.Ext && !sample {
		// (base.Ext) Метаданные.<Вид>.Содержит, коллекции объекта метаданных без примера: ext_meta_coll.go
		if (key == "содержит" || key == "contains") && strings.HasPrefix(path, "#") && !strings.Contains(path, ":") {
			return e.extMetaContains(path, x0)
		}
		if isFind && isStr && strings.Contains(path, "#") && !strings.HasPrefix(path, "#") {
			if items := e.extMetaItems(path); items != nil {
				return metaRtFindName(items, ".", py.Lower(s))
			}
		}
	}
	return base.U
}

// metaRtRefKind – t in _REF_KIND.values().
func metaRtRefKind(t string) bool {
	for _, v := range base.RefKind.Values() {
		if v == t {
			return true
		}
	}
	return false
}

// metaRtTemplate – sample["template"](вид, имя, макет): исключение – как нет (None).
func metaRtTemplate(fn any, kind string, name base.Value, x string) (text base.Value) {
	f, ok := fn.(func(string, base.Value, string) base.Value)
	if !ok {
		return nil // вызов не той функции – TypeError, его ловит except Exception
	}
	if err := base.CatchAny(func() { text = f(kind, name, x) }); err != nil {
		return nil
	}
	return text
}

// FormMethod – form_method: Методы формы, меняющие её данные: реквизиты, добавленные кодом, перенос значений в них и из
// них; у формы отчёта – элементы пользовательских настроек (settings_items).
func (e *Engine) FormMethod(key string, vals []base.Value, st *base.State) base.Value {
	var x0 base.Value = base.U
	if len(vals) > 0 {
		x0 = vals[0]
	}
	switch key {
	case "создатьэлементыформыпользовательскихнастроек", "createusersettingsformitems":
		if !e.Form.Report {
			return nil
		}
		var parent base.Value = base.U
		if x0 == nil || x0 == base.Missing {
			if e.Form.SettingsGroup != "" {
				parent = e.Form.SettingsGroup
			}
		} else if it, ok := x0.(*base.Item); ok && it.Key != "" {
			parent = it.Key
		}
		var mode base.Value
		if len(vals) > 1 && vals[1] != base.Missing {
			mode = vals[1]
		}
		var m base.Value = base.U
		if sv, ok := mode.(*base.SysVal); ok {
			m = sv.Name
		} else if mode == nil {
			m = nil
		}
		e.SettingsItems(st, parent, m, "метод формы")
		return nil
	case "изменитьреквизиты", "changeattributes":
		e.metaRtChangeAttrs(x0, st)
		return nil
	case "значениевреквизитформы", "valuetoformattribute":
		if len(vals) > 1 {
			if s, ok := vals[1].(string); ok {
				e.ToFormAttr(x0, s, st)
			}
		}
		return nil
	case "реквизитформывзначение", "formattributetovalue":
		return e.FromFormAttr(x0, st)
	case "получитьреквизиты", "getattributes":
		var p base.Value
		if len(vals) > 0 {
			p = vals[0]
		}
		return e.FormAttrs(p)
	}
	if truthy(e.Sample) && (key == "проверитьзаполнение" || key == "checkfilling") {
		return true // пример: обязательные заполнены перед формированием (Engine.press)
	}
	if e.Track && (key == "закрыть" || key == "close") {
		// пример мастера: Форма.Закрыть(Результат) из другого модуля – результат закрытия вложенной формы
		var v base.Value
		if len(vals) > 0 && x0 != base.Missing {
			v = x0
		}
		t := base.Tuple{base.PlainOut(v, st)}
		e.Closed = &t
		return nil
	}
	isWrite := (key == "записать" || key == "write") && e.Form.MainKind == "object"
	if e.Track && e.Writing == "" && isWrite {
		// пример мастера: Записать() формы из кода – запись в порядке платформы; Отказ – Ложь (форма элемента пишет
		// данные во временное хранилище в ПередЗаписьюНаСервере и отказывается от записи в базу)
		var params base.Value
		if len(vals) > 0 {
			if c, ok := vals[0].(*base.Coll); ok {
				params = c
			}
		}
		if got := e.WriteObject(st, false, params, ""); got != st {
			st.Become(got)
		}
		v, _ := e.WriteState.Get("written")
		return v
	}
	if base.Ext && e.Writing != "" && isWrite && e.extInWrite > 0 {
		return base.U // (base.Ext) Записать() из обработчика идущей записи сценария – без записи: ext_form_write.go
	}
	if e.Writing != "" && isWrite {
		// запись сценария, которую код формы отложил (write_scenario): обработчик ожидания пишет сам – запись до
		// конца, как у кнопки; ПараметрыЗаписи – его (РежимЗаписи – тот, с которым запись начиналась); переданы, но
		// неизвестны (код запомнил их на одном из путей: вопрос пользователю перед записью) – действия сценария
		var params base.Value
		if len(vals) > 0 {
			if c, ok := vals[0].(*base.Coll); ok {
				params = c
			}
		}
		if len(vals) > 0 && params == nil && vals[0] != nil {
			mode := ""
			if e.WriteAfter == "post" && e.Meta.Posting {
				mode = "post"
			}
			params = e.WriteParams(nil, mode, st)
			e.Note("отложенная запись: ПараметрыЗаписи неизвестны – режим записи действия сценария")
		}
		if got := e.WriteFromCode(st, params); got != st {
			st.Become(got)
		}
		v, _ := e.WriteState.Get("written")
		return v
	}
	if e.Writing != "" && base.Idle[key] {
		e.IdleAttach(key, vals)
		return nil
	}
	if base.Ext && isWrite && !e.Track {
		if v, ok := e.extFormWrite(vals, st); ok {
			return v // (base.Ext) Записать() формы из команды или события – запись, ext_form_write.go
		}
	}
	return base.U
}

// metaRtChangeAttrs – ИзменитьРеквизиты(Добавляемые): реквизиты формы, добавленные кодом (верхнего уровня – в данные
// формы и added_attrs), колонки табличных реквизитов.
func (e *Engine) metaRtChangeAttrs(x0 base.Value, st *base.State) {
	c, ok := x0.(*base.Coll)
	if !ok || c.Kind != "array" && c.Kind != "farray" {
		return
	}
	for _, fa := range append([]base.Value(nil), appearElems(st.R(c))...) {
		name, ok := base.Prop(fa, "имя", nil, st).(string)
		path := base.Prop(fa, "путь", "", st)
		td := base.Prop(fa, "типзначения", nil, st)
		if !ok {
			continue
		}
		if e.Trace != nil {
			title := base.Prop(fa, "заголовок", "", st)
			p, _ := path.(string)
			if !appearIsStr(path) {
				p = "?"
			}
			t, _ := title.(string)
			e.Trace.Add("реквизит", name, NewDict("path", p, "title", t))
		}
		low := py.Lower(name)
		if !truthy(path) {
			if _, has := st.Mod.Get(low); !has {
				var v base.Value
				if t, ok := td.(*base.TypeDesc); ok && truthy(e.Sample) && len(t.Names) == 1 &&
					t.Names[0] == "табличныйдокумент" {
					v = e.Rt().MxlDoc(nil, nil)
				} else {
					v = e.Rt().Default(td)
				}
				st.Put(st.Mod, low, v)
			}
			title, _ := base.Prop(fa, "заголовок", "", st).(string)
			if !e.AddedAttrs.Has(low) {
				e.AddedAttrs.Set(low, NewDict("name", name, "types", e.XmlTypes(td), "title", title))
			}
			continue
		}
		var vt base.Value
		if p, ok := path.(string); ok {
			vt, _ = st.Mod.Get(py.Lower(p))
		}
		if v, ok := vt.(*base.Coll); ok && v.Kind == "p:vt" && base.VtColumn(v, low, st) == nil {
			t, _ := td.(*base.TypeDesc)
			cols := base.Prop(v, "колонки", base.U, st).(*base.Coll)
			st.W(cols).L().Append(e.Rt().VtCol(name, t, ""))
		}
	}
}

// metaRtTypes – a.get("types") реквизита, добавленного кодом.
func metaRtTypes(a *Dict) []string {
	switch t := dictGet(a, "types").(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, x := range t {
			s, _ := x.(string)
			out = append(out, s)
		}
		return out
	}
	return nil
}

// FormAttrs – form_attrs: ПолучитьРеквизиты([Путь]): реквизиты формы верхнего уровня – из Form.xml и добавленные кодом
// (ИзменитьРеквизиты), РеквизитФормы с именем, типом и путём; реквизиты табличного реквизита – неизвестны.
func (e *Engine) FormAttrs(path base.Value) base.Value {
	if !(path == nil || path == base.Missing || path == "") {
		return e.Rt().NewColl("array", nil, 1, false)
	}
	var out []base.Value
	for _, a := range e.Form.Attrs.Values() {
		out = append(out, e.Rt().Pobj("formattr", []base.NV{{N: "Имя", V: a.Name}, {N: "ТипЗначения", V: base.Td(a.Types)},
			{N: "Путь", V: ""}, {N: "Заголовок", V: base.U}}, false))
	}
	for k, a := range e.AddedAttrs.All() {
		if e.Form.Attrs.Has(k) || truthy(dictGet(a, "virtual")) {
			continue
		}
		title := dictGet(a, "title")
		if !truthy(title) {
			title = ""
		}
		out = append(out, e.Rt().Pobj("formattr", []base.NV{{N: "Имя", V: dictGet(a, "name")},
			{N: "ТипЗначения", V: base.Td(metaRtTypes(a))}, {N: "Путь", V: ""}, {N: "Заголовок", V: title}}, false))
	}
	return e.Rt().Arr("array", out...)
}

// ToFormAttr – to_form_attr: ЗначениеВРеквизитФормы: реквизит формы – копия значения (основной реквизит – сам объект
// формы). Коллекция в реквизите формы (таблица настроек и т. п.) – общая для путей, как условное оформление: не
// копируется при ветвлении.
func (e *Engine) ToFormAttr(v base.Value, name string, st *base.State) base.Value {
	k := py.Lower(name)
	if k == e.Form.Main {
		return nil
	}
	if c, ok := v.(*base.Coll); ok && e.Track && c.Kind == "p:vt" && base.InTree(c, st) == c {
		// дерево значений → дерево данных формы: новая коллекция, колонки – реквизита формы, идентификаторы строк –
		// заново по порядку
		nv := e.Deep(c, st, nil).(*base.Coll)
		st.W(nv).P().Set("\x00fdt", base.H(true))
		e.FormCols(nv, k, st)
		e.TreeIds(nv, st, true)
		st.Put(st.Mod, k, nv)
	} else {
		st.Put(st.Mod, k, base.Share(v, st)) // тот же объект: код после переноса источник не меняет
	}
	e.AssignSeen("mod", k)
	return nil
}

// metaRtLowName – (_prop(c, "имя", "", st) or "").lower(): имя колонки в нижнем регистре.
func metaRtLowName(c base.Value, st *base.State) string {
	s, _ := base.Prop(c, "имя", "", st).(string) // имя колонки – всегда строка (VtCol)
	return py.Lower(s)
}

// metaRtPyType – type(x) Python у значения колонки: int и bool, float и число с источником – разные типы.
func metaRtPyType(x base.Value) string {
	switch x.(type) {
	case nil:
		return "NoneType"
	case bool:
		return "bool"
	case int64, *big.Int:
		return "int"
	case float64:
		return "float"
	case string:
		return "str"
	}
	return reflect.TypeOf(x).String()
}

// FormCols – form_cols: Колонки дерева данных формы – реквизита k из Form.xml (ЗначениеВРеквизитФормы): у данных формы
// платформы они ровно такие – значение колонки источника приводится к её типу (один простой тип: число, строка,
// булево; Неопределено в колонке одного типа – пустое значение этого типа), колонка, которой в источнике нет, – пустое
// значение типа (у составного и неизвестного – Неопределено).
func (e *Engine) FormCols(v *base.Coll, k string, st *base.State) {
	type col struct {
		n  string
		td base.Value
	}
	var cols []col
	if a, ok := e.Form.Attrs.Get(k); ok && a != nil {
		for _, c := range a.Cols {
			cols = append(cols, col{c.Name, base.Td(c.Types)})
		}
	}
	if len(cols) == 0 {
		return
	}
	cc := base.Prop(v, "колонки", base.U, st).(*base.Coll)
	have := map[string]bool{}
	for _, c := range appearElems(st.R(cc)) {
		have[metaRtLowName(c, st)] = true
	}
	var add []base.Value
	for _, c := range cols {
		if !have[py.Lower(c.n)] {
			t, _ := c.td.(*base.TypeDesc)
			add = append(add, e.Rt().VtCol(c.n, t, ""))
		}
	}
	if len(add) > 0 {
		st.W(cc).L().Append(add...)
	}
	// тип колонки, которая есть и в источнике, – реквизита формы: строка, которую код добавит в дерево данных формы,
	// получит его пустое значение (у колонки из компоновки «тип + Null» новая строка несла бы Неопределено)
	tds := map[string]*base.TypeDesc{}
	for _, c := range cols {
		if t, ok := c.td.(*base.TypeDesc); ok && len(t.Names) > 0 {
			tds[py.Lower(c.n)] = t
		}
	}
	for _, c := range appearElems(st.R(cc)) {
		low := metaRtLowName(c, st)
		if t, ok := tds[low]; ok && !base.Eq(base.Prop(c, "типзначения", nil, st), t) {
			st.W(c.(*base.Coll)).P().Set("типзначения", base.E("ТипЗначения", t))
		}
	}
	rows, _ := e.TreeRows(v, st, true)
	for _, r := range rows {
		d := st.R(r).P()
		for _, c := range cols {
			low := py.Lower(c.n)
			td, isTd := c.td.(*base.TypeDesc)
			en, ok := d.Get(low)
			if !ok {
				var x base.Value
				if isTd {
					x = e.Rt().Default(td)
				}
				st.W(r).P().Set(low, base.E(c.n, x))
				continue
			}
			if en.V == nil && isTd && len(td.Names) == 1 {
				// пустое значение типа считается один раз: новый объект (таблица, структура) берёт номер коллекции
				if x0 := e.Rt().Default(td); metaRtSimple(x0) {
					st.W(r).P().Set(low, base.Entry{Name: en.Name, V: x0, Implicit: en.Implicit})
					continue
				}
			}
			if isTd && len(td.Names) == 1 && (td.Names[0] == "число" || td.Names[0] == "строка" ||
				td.Names[0] == "булево") {
				x := e.Adjust(td, en.V, st)
				if x != base.U && (metaRtPyType(x) != metaRtPyType(en.V) || !base.Eq(x, en.V)) {
					st.W(r).P().Set(low, base.Entry{Name: en.Name, V: x, Implicit: en.Implicit})
				}
			}
		}
	}
}

// metaRtSimple – isinstance(x, (Ref, str, int, float, bool, Date)).
func metaRtSimple(x base.Value) bool {
	switch x.(type) {
	case *base.Ref, string, *base.Date:
		return true
	}
	return base.IsNumber(x)
}

// FromFormAttr – from_form_attr: РеквизитФормыВЗначение: копия реквизита формы (основной реквизит формы объекта – сам
// объект); дерево данных формы → дерево значений.
func (e *Engine) FromFormAttr(name base.Value, st *base.State) base.Value {
	s, ok := name.(string)
	if !ok {
		return e.Rt().Empty("?")
	}
	k := py.Lower(s)
	if k == e.Form.Main && e.Form.MainKind == "object" {
		return &base.Sp{Kind: "obj"}
	}
	v, has := st.Mod.Get(k)
	if !has {
		return e.Rt().Empty("?")
	}
	got := e.Deep(v, st, nil)
	if c, ok := got.(*base.Coll); ok && c.Kind == "p:vt" && base.InTree(c, st) == c && base.FormTree(c, st) {
		st.W(c).P().Delete("\x00fdt") // дерево данных формы → дерево значений
	}
	return got
}

// metaRtPath – имя или путь через точку (общий модуль, менеджер): Вычислить без разбора выражения.
var metaRtPath = pyre.MustCompile(`\s*[^\W\d]\w*(?:\s*\.\s*[^\W\d]\w*)*\s*`, 0)

// Evaluate – evaluate: Вычислить(Выражение): выражение строкой в контексте вызывающего (его переменные видны) – имя или
// путь через точку (общий модуль, менеджер), вызов функции по имени (ОбщегоНазначения.ВызватьФункциюКонфигурации,
// длительные операции); строка неизвестна или не разобрана – неизвестно.
func (e *Engine) Evaluate(text base.Value, st *base.State) base.Value {
	s, ok := text.(string)
	if !ok {
		return base.U
	}
	if metaRtPath.FullMatch(s) != nil {
		parts := strings.Split(s, ".")
		for i := range parts {
			parts[i] = py.Strip(parts[i])
		}
		v := e.Name(py.Lower(parts[0]), st)
		for _, part := range parts[1:] {
			v = e.Member(v, py.Lower(part), part, st)
		}
		return v
	}
	if !(e.Rt().Mech.Exec || e.Track) {
		return base.U
	}
	x, err := bsl.Expression(s)
	if err != nil {
		var pe *bsl.PyError
		if errors.As(err, &pe) {
			py.Throw(pe.Type, pe.Msg)
		}
		return base.U
	}
	return e.Eval(x, st)
}

// Predef – predef: ПредопределенноеЗначение("Перечисление.X.Y") – и имя значения, как в коде, для отчёта.
func (e *Engine) Predef(s string) base.Value {
	r := base.Predefined(s)
	if ref, ok := r.(*base.Ref); ok && ref.Name != "" {
		k := Key2{ref.Type, ref.Name}
		if _, has := e.Pretty[k]; !has {
			e.Pretty[k] = py.Strip(metaRtLast(s, "."))
		}
	}
	return r
}

// metaRtNames – names(i) fill_props: имена свойств списком через запятую в нижнем регистре; nil – None.
func metaRtNames(v []base.Value, i int) map[string]bool {
	if len(v) <= i {
		return nil
	}
	s, ok := v[i].(string)
	if !ok {
		return nil
	}
	out := map[string]bool{}
	for _, k := range strings.Split(s, ",") {
		if k = py.Strip(k); k != "" {
			out[py.Lower(k)] = true
		}
	}
	return out
}

// metaRtDictKeys – set(db.d) приёмника-словаря: ключи свойств или строковые ключи соответствия; nil – тело не словарь.
func metaRtDictKeys(b *base.Body) map[string]bool {
	switch d := b.D.(type) {
	case *base.Props:
		out := map[string]bool{}
		for _, k := range d.Keys() {
			out[k] = true
		}
		return out
	case *base.VMap:
		out := map[string]bool{}
		for _, k := range d.Keys() {
			if s, ok := k.(string); ok {
				out[s] = true
			}
		}
		return out
	}
	return nil
}

// FillProps – fill_props: ЗаполнитьЗначенияСвойств(Приемник, Источник[, Список][, Исключая]): одноимённые свойства
// структуры, объекта, формы (реквизиты), строки таблицы значений и других объектов платформы. Свойства приёмника только
// для чтения (у объекта платформы – коллекции и объекты, созданные вместе с ним) не заполняются: новая группа отбора,
// заполненная по группе-источнику, получает свои значения, а не её элементы.
func (e *Engine) FillProps(v []base.Value, st *base.State) base.Value {
	dst, src := base.Value(base.U), base.Value(base.U)
	if len(v) > 0 {
		dst = v[0]
	}
	if len(v) > 1 {
		src = v[1]
	}
	if (src == nil || dst == nil) && e.Track && e.BaseLive() {
		// Неопределено вместо объекта со свойствами – у платформы исключение (несоответствие типов): код с Попыткой
		// берёт значения по умолчанию (настройки из пустого хранилища новой базы)
		panic(&base.Raise{What: "заполнитьзначениясвойств"})
	}
	if e.Movements && e.Assume && !e.MovPosting {
		var only base.Value
		if len(v) > 2 {
			only = v[2]
		}
		e.MovSkipCopy(dst, src, st, only) // колонки, решённые данными на допущениях
	}
	only, skip := metaRtNames(v, 2), metaRtNames(v, 3)
	if skip == nil {
		skip = map[string]bool{}
	}
	pass := func(k string) bool { return (only == nil || only[k]) && !skip[k] }
	sc, srcColl := src.(*base.Coll)
	dc, dstColl := dst.(*base.Coll)
	var sb, db *base.Body
	if srcColl {
		sb = st.R(sc)
	}
	if dstColl {
		db = st.R(dc)
	}
	var items *py.Dict[string, base.Value] // nil – None
	ssp, srcSp := src.(*base.Sp)
	switch {
	case sb != nil && (sc.Kind == "struct" || sc.Kind == "fstruct" || strings.HasPrefix(sc.Kind, "p:")) &&
		sb.P() != nil && (sb.Partial == 0 || sb.Mk != nil):
		items = py.NewDict[string, base.Value]()
		for k, en := range sb.P().All() {
			if !en.Implicit {
				items.Set(k, en.V)
			}
		}
		if sb.Mk != nil {
			for _, k := range sb.Mk.Values() { // ключ, который может быть: значение неизвестно
				if s, ok := k.(string); ok {
					items.Set(s, base.U)
				}
			}
		}
	case sb != nil && sc.Kind == "?" && metaRtHasCols(sb):
		items = py.NewDict[string, base.Value]()
		cols, _ := sb.P().Get("\x00cols")
		for _, k := range cols.V.(base.Tuple) { // выборка запроса: свои колонки, значения неизвестны
			if s, ok := k.(string); ok {
				items.Set(s, base.U)
			}
		}
	case srcSp && (ssp.Kind == "obj" || ssp.Kind == "form"):
		d := st.Obj
		if ssp.Kind != "obj" {
			d = st.Mod
		}
		var want map[string]bool // nil – все ключи d
		if db != nil && dc.Kind != "p:vtrow" {
			want = metaRtDictKeys(db)
		}
		// обход – в порядке словаря-источника (set Python – порядок хешей, conform/PYBUGS.md)
		items = py.NewDict[string, base.Value]()
		for k, x := range d.All() {
			if (want == nil || want[k]) && !strings.HasPrefix(k, "\x00") {
				items.Set(k, x)
			}
		}
	case srcSp && ssp.Kind == "params":
		items = e.FormParams(st) // параметры формы: известные значения (не переданные – по умолчанию)
	}
	if items != nil && items.Len() > 0 && e.PressLogging() {
		// путь значения к созданному объекту (лента реквизита «Обработкой»): приёмник и источник – вид и uid, какие
		// свойства скопированы (у структуры и объекта – только свои, строке – любые колонки)
		var have map[string]bool // nil – None
		if dsp, ok := dst.(*base.Sp); ok && (dsp.Kind == "obj" || dsp.Kind == "form") {
			d := st.Obj
			if dsp.Kind != "obj" {
				d = st.Mod
			}
			have = map[string]bool{}
			for _, k := range d.Keys() {
				have[k] = true
			}
		} else if db != nil && dc.Kind != "p:vtrow" {
			have = metaRtDictKeys(db)
		}
		kindOf := func(x base.Value) any {
			switch c := x.(type) {
			case *base.Coll:
				return c.Kind
			case *base.Sp:
				return c.Kind
			}
			return nil
		}
		uidOf := func(x base.Value) any {
			if c, ok := x.(*base.Coll); ok {
				return c.UID
			}
			return nil
		}
		names := []any{}
		ks := []string{}
		for _, k := range items.Keys() {
			if pass(k) && (have == nil || have[k]) {
				ks = append(ks, k)
			}
		}
		sort.Strings(ks)
		for _, k := range ks {
			names = append(names, k)
		}
		e.pressLog("fills", NewDict("dst", kindOf(dst), "dst_uid", uidOf(dst), "src", kindOf(src),
			"src_uid", uidOf(src), "names", names))
		if dstColl && dc.Kind == "p:vtrow" && srcColl && (sc.Kind == "p:vtrow" || sc.Kind == "p:qsel") {
			// строка таблицы из строки запроса: откуда её колонки (лента колонки – значение по строкам)
			var rn []string
			for _, k := range items.Keys() {
				if !strings.HasPrefix(k, "\x00") && pass(k) {
					rn = append(rn, k)
				}
			}
			sort.Strings(rn)
			e.pressRowfill(dc, sc, rn, st)
		}
	}
	if it, ok := dst.(*base.Item); ok && it.Key != "" {
		// элемент формы: свойства, которые у него есть (у элемента Form.xml – те, что исполнение отслеживает; у
		// созданного кодом – любые, сборка берёт свои); источник неизвестен – элемент не трогаем
		if items != nil {
			for k, x := range items.All() {
				if pass(k) {
					e.SetMember(dst, k, k, x, st, 0)
				}
			}
		}
		return nil
	}
	dsp, dstSp := dst.(*base.Sp)
	if dstSp && (dsp.Kind == "obj" || dsp.Kind == "form") {
		d := st.Obj
		if dsp.Kind != "obj" {
			d = st.Mod
		}
		// у объекта Ссылка и Проведен – только для чтения: их ставит платформа при записи, код – нет
		ro := dsp.Kind == "obj"
		if items != nil { // источник неизвестен – приёмник формы и объекта не трогаем
			for k, x := range items.All() {
				cur, has := d.Get(k)
				if _, isSp := cur.(*base.Sp); !has || isSp || !pass(k) || ro && (k == "ссылка" || k == "проведен") {
					continue
				}
				if e.Assume && dsp.Kind == "obj" {
					x = e.AssumeAttr(k, x) // допущения: неизвестное – пустое значение типа
				}
				d = st.Put(d, k, x) // общий с другим путём словарь заменён копией – дальше пишем в неё
				where := "mod"
				if dsp.Kind == "obj" {
					where = "obj"
				}
				e.AssignSeen(where, k)
			}
		}
		return nil
	}
	if db == nil || !(dc.Kind == "struct" || dc.Kind == "?" || strings.HasPrefix(dc.Kind, "p:")) || db.P() == nil {
		return nil
	}
	switch {
	case items == nil && strings.HasPrefix(dc.Kind, "p:") && dc.Kind != "p:vtrow":
		// источник неизвестен: свойства, которые можно записать, – неизвестны
		var ks []string
		for k, en := range db.P().All() {
			if !en.Implicit && pass(k) && !base.Readonly(dc.Kind, k) {
				ks = append(ks, k)
			}
		}
		if len(ks) > 0 {
			b := st.W(dc).P()
			for _, k := range ks {
				en, _ := b.Get(k)
				b.Set(k, base.E(en.Name, base.U))
			}
		}
	case items == nil:
		// источник неизвестен: заполняемые свойства приёмника (из списка, кроме исключённых) – неизвестны; новых
		// свойств ЗаполнитьЗначенияСвойств не добавляет
		b := st.W(dc)
		p := b.P()
		for _, k := range p.Keys() {
			en, _ := p.Get(k)
			if !en.Implicit && pass(k) {
				p.Set(k, base.Entry{Name: en.Name, V: base.U, Implicit: en.Implicit})
			}
		}
		if dc.Kind == "?" {
			b.Partial = 1
		}
	default:
		for k, x := range items.All() {
			if !pass(k) || base.Readonly(dc.Kind, k) {
				continue
			}
			en, ok := st.R(dc).P().Get(k)
			if ok && !en.Implicit {
				if dc.Kind == "p:vtrow" {
					x = e.ColValue(dc, k, x, st)
				}
				st.W(dc).P().Set(k, base.Entry{Name: en.Name, V: x, Implicit: en.Implicit})
			} else if dc.Kind == "p:vtrow" {
				e.SetPprop(dc, k, k, x, st)
			} else if base.Ext && dc.Kind == "p:fobj" {
				if name := e.extForeignAttr(dc, k, st); name != "" { // реквизит чужого объекта (ext_foreign.go)
					e.SetPprop(dc, k, name, x, st)
				}
			}
		}
	}
	return nil
}

// metaRtHasCols – isinstance(sb.d["\x00cols"][1], tuple): выборка запроса с известными колонками.
func metaRtHasCols(b *base.Body) bool {
	p := b.P()
	if p == nil {
		return false
	}
	en, ok := p.Get("\x00cols")
	if !ok {
		return false
	}
	_, isT := en.V.(base.Tuple)
	return isT
}

// metaFillValue – meta_fill_value: Метаданные.Вид.Имя.Реквизиты.X.ЗначениеЗаполнения – значение заполнения реквизита из
// метаданных (FillValue: то же, что платформа ставит новому объекту); своего объекта – по его метаданным, другого – в
// режиме примерных данных; не задано (или задано пустым – метаданные этого не различают) или не прочитано –
// неизвестно.
func (e *Engine) metaFillValue(parts []string) base.Value {
	var m *meta.Meta
	if py.Lower(parts[0]+"."+parts[1]) == py.Lower(e.metaRtOwn()) {
		m = e.Meta.Meta
	} else if e.MetaOf != nil && e.MetaOf.Of != nil {
		m = e.MetaOf.Of(parts[0], parts[1])
	}
	if m == nil {
		return base.U
	}
	for n, a := range m.Attrs.All() {
		if py.Lower(n) == py.Lower(parts[3]) {
			if a != nil && a.Fill != nil {
				return e.FillValue(a)
			}
			return base.U
		}
	}
	return base.U
}
