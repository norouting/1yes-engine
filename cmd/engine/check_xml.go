// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// XML черновика, который 1С не загрузит (только Go: отчёт engine check для sdd-агента).
package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	draftTypeRe    = pyre.MustCompile(`<v8:Type(?:Set)?(\s[^>]*)?>\s*([^<]*?)\s*</v8:Type(?:Set)?>`, 0)
	draftNSRe      = pyre.MustCompile(`xmlns:([^\s=]+)\s*=\s*"([^"]*)"`, 0)
	draftChildRe   = pyre.MustCompile(`<(\w+)>\s*([^<]*?)\s*</\1>`, 0)
	draftEventRe   = pyre.MustCompile(`<Event\s+name="([^"]*)"[^>]*>([^<]*)</Event>`, 0)
	draftMDRefRe   = pyre.MustCompile(`xsi:type="xr:MDObjectRef"[^>]*>\s*([^<]*?)\s*</`, 0)
	draftDTRefRe   = pyre.MustCompile(`xsi:type="xr:DesignTimeRef"[^>]*>\s*([^<]*?)\s*</`, 0)
	draftEnumRe    = pyre.MustCompile(`<EnumValue\b[^>]*>\s*<Properties>\s*<Name>\s*([^<]*?)\s*</Name>`, 0)
	draftPredefRe  = pyre.MustCompile(`<Item\b[^>]*>\s*<Name>\s*([^<]*?)\s*</Name>`, 0)
	draftTextRefRe = pyre.MustCompile(`<([\w:]+)(\s[^>]*)?>\s*([A-Za-z]+\.[^<\s]+)\s*</\1>`, 0)
	draftCmdRe     = pyre.MustCompile(`<Command\s+uuid="[^"]*">\s*<Properties>\s*<Name>\s*([^<]*?)\s*</Name>`, 0)
)

const (
	nsConfig   = "http://v8.1c.ru/8.1/data/enterprise/current-config"
	nsXS       = "http://www.w3.org/2001/XMLSchema"
	nsReadable = "http://v8.1c.ru/8.3/xcf/readable"
)

// xsdTypes – встроенные типы XML Schema: 1С знает их все (xs:int, xs:date, xs:double – проба 87g4), другое имя в xs: –
// «XDTO exception ... Property: 'Type'» (xs:строка).
var xsdTypes = words("anyType anySimpleType string normalizedString token language Name NCName NMTOKEN " +
	"NMTOKENS ID IDREF IDREFS ENTITY ENTITIES QName NOTATION anyURI boolean decimal integer nonPositiveInteger " +
	"negativeInteger long int short byte nonNegativeInteger unsignedLong unsignedInt unsignedShort unsignedByte " +
	"positiveInteger float double duration dateTime time date gYearMonth gYear gMonthDay gDay gMonth hexBinary " +
	"base64Binary")

// cfgKindTail – окончания вида типа конфигурации (CatalogRef.Имя, InformationRegisterRecordManager.Имя,
// BusinessProcessRoutePointRef.Имя): без окончания – вид объекта в составе конфигурации.
var cfgKindTail = []string{"TabularSectionRow", "TabularSection", "RoutePointRef", "RecordManager", "ValueManager",
	"RecordSet", "RecordKey", "Selection", "ValueKey", "Manager", "Object", "Record", "List", "Ref"}

// cfgTag – вид объекта состава конфигурации (тег ChildObjects) для вида типа cfg:; "" – вид не объекта состава
// (DynamicList, AnyRef, перерасчёт) или незнакомый.
func cfgTag(kind string) string {
	top := func(t string) bool {
		_, ok := source.CheckDirs[t]
		return source.ExtDirs.Has(t) || ok
	}
	if kind == "Characteristic" { // характеристики плана видов характеристик
		return "ChartOfCharacteristicTypes"
	}
	if top(kind) {
		return kind
	}
	for _, s := range cfgKindTail {
		if b, ok := strings.CutSuffix(kind, s); ok && top(b) {
			return b
		}
	}
	return ""
}

func cyrillic(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }) >= 0
}

// subEvents – события подписки и виды источника, у которых они есть (проба 94d и подписки 12 корпусов); nil – вид
// источника не судим (события задачи и плана обмена).
var subEvents = func() map[string]func(kind string) bool {
	obj := func(k string) bool { return strings.HasSuffix(k, "Object") }
	write := func(k string) bool {
		return obj(k) || strings.HasSuffix(k, "RecordSet") || k == "ConstantValueManager"
	}
	mgr := func(k string) bool { return strings.HasSuffix(k, "Manager") } // и ConstantValueManager – не проверено
	of := func(s string) func(string) bool { w := words(s); return func(k string) bool { return w[k] } }
	m := map[string]func(string) bool{
		"BeforeDelete": obj, "OnCopy": obj,
		"OnSetNewCode": of("CatalogObject ChartOfCharacteristicTypesObject ChartOfAccountsObject " +
			"ChartOfCalculationTypesObject ExchangePlanObject"),
		"OnSetNewNumber": of("DocumentObject BusinessProcessObject TaskObject"),
		"Posting":        of("DocumentObject"), "UndoPosting": of("DocumentObject"),
	}
	for e := range words("BeforeWrite OnWrite FillCheckProcessing Filling") {
		m[e] = write
	}
	for e := range words("FormGetProcessing ChoiceDataGetProcessing PresentationGetProcessing " +
		"PresentationFieldsGetProcessing") {
		m[e] = mgr
	}
	for e := range words("BeforeExecute OnExecute OnSendDataToMaster OnSendDataToSlave OnReceiveDataFromMaster " +
		"OnReceiveDataFromSlave OnSendNodeDataToSlave") {
		m[e] = nil
	}
	return m
}()

// subEventOK – 1С загрузит подписку с этим событием: имя знакомо и его поддерживает хотя бы один вид источника
// (OnWrite с источниками DocumentObject и DocumentManager загружается). Иначе загрузка не начинается – «Event name
// required» (OnWrite у менеджера, Posting у справочника, BeforeDelete у набора записей, опечатка OnWrit). Источник
// определяемым типом (DefinedType.Имя) или незнакомого вида – вид не судим.
func subEventOK(ev string, kinds []string) bool {
	ok, known := subEvents[ev]
	if !known || ok == nil || len(kinds) == 0 {
		return known
	}
	for _, k := range kinds {
		if t := cfgTag(k); ok(k) || t == "" || t == k {
			return true
		}
	}
	return false
}

// xmlComposition – объекты состава конфигурации и расширений (тег, имя в нижнем регистре): имя типа 1С сверяет без
// учёта регистра (cfg:CatalogRef.валюты загружается – проба 87g3).
func xmlComposition(r *source.Repo) (map[[2]string]bool, error) {
	exts, err := r.Extensions()
	if err != nil {
		return nil, err
	}
	bases := []string{""}
	for _, e := range exts {
		bases = append(bases, r.ExtRoot+"/"+e)
	}
	out := map[[2]string]bool{}
	for _, b := range bases {
		x, _, err := r.Read("Configuration.xml", b)
		if err != nil {
			return nil, err
		}
		maps.Copy(out, xmlChildren(x))
	}
	return out, nil
}

// xmlTypeErrs – типы в <v8:Type> и <v8:TypeSet>, которых 1С не знает (проба 87: загрузка из XML падает целиком –
// «Unknown type name» у объекта, «XDTO exception» у формы): объект cfg:, которого нет в составе; вид cfg: по-русски;
// xs: не из XML Schema; тип платформы с кириллицей в имени. Опечатку латиницей в типе платформы (v8:ValueTabel) не
// судим: полного списка типов платформы у нас нет.
func xmlTypeErrs(x string, comp map[[2]string]bool) []string {
	root := map[string]string{}
	if i := strings.Index(x, "<"); i >= 0 {
		for strings.HasPrefix(x[i:], "<?") || strings.HasPrefix(x[i:], "<!") {
			j := strings.Index(x[i+1:], "<")
			if j < 0 {
				break
			}
			i += j + 1
		}
		if j := strings.Index(x[i:], ">"); j >= 0 {
			for _, g := range draftNSRe.FindIter(x[i : i+j]) {
				root[g.Group(1)] = g.Group(2)
			}
		}
	}
	var out []string
	for _, g := range draftTypeRe.FindIter(x) {
		t := g.Group(2)
		pre, local, ok := strings.Cut(t, ":")
		if !ok {
			continue
		}
		ns, found := root[pre]
		for _, d := range draftNSRe.FindIter(g.Group(1)) {
			if d.Group(1) == pre {
				ns, found = d.Group(2), true
			}
		}
		bad := false
		switch {
		case !found:
		case ns == nsXS:
			bad = !xsdTypes[local]
		case ns == nsConfig:
			kind, name, _ := strings.Cut(local, ".")
			tag := cfgTag(kind)
			obj, _, _ := strings.Cut(name, ".")
			bad = tag == "" && cyrillic(kind) || tag != "" && obj != "" && !comp[[2]string{tag, py.Lower(obj)}]
		case strings.HasPrefix(ns, "http://v8.1c.ru/"):
			bad = cyrillic(local)
		}
		if e := "Unknown type name (" + t + ")"; bad && !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}

// xmlPredef – имена значений перечисления или предопределённых элементов объекта (вид, имя) в нижнем регистре; nil – не
// прочитать (не судим).
type xmlPredef func(tag, name string) map[string]bool

// xmlPredefOf – xmlPredef по конфигурации r с расширениями: значения перечисления – из его XML, предопределённые –
// Ext/Predefined.xml объекта со вложенными (счета плана счетов, группы справочника); с кешем по объекту.
func xmlPredefOf(r *source.Repo) xmlPredef {
	cache := map[[2]string]map[string]bool{}
	return func(tag, name string) map[string]bool {
		k := [2]string{tag, py.Lower(name)}
		if v, ok := cache[k]; ok {
			return v
		}
		var xs []string
		re := draftEnumRe
		if tag == "Enum" {
			xs, _ = r.EnumXMLs(name)
		} else if d, ok := source.TypeDirs.Get(tag); ok { // Repo.Predefined вложенные элементы (ChildItems) не видит
			re = draftPredefRe
			rel := d + "/" + name + "/Ext/Predefined.xml"
			if x, ok, err := r.Read(rel, ""); err == nil && ok {
				xs = append(xs, x)
			}
			ext, _ := r.InExt(rel)
			for _, e := range ext {
				xs = append(xs, e.Text)
			}
		}
		var v map[string]bool
		for _, x := range xs {
			if v == nil {
				v = map[string]bool{}
			}
			for _, g := range re.FindIter(x) {
				v[py.Lower(g.Group(1))] = true
			}
		}
		cache[k] = v
		return v
	}
}

// xmlRefErrs – ссылки XML объекта или формы на метаданные, которых нет: 1С загрузку не начинает (проба 90). Объект в
// MDObjectRef (состав подсистемы, движения документа, базовые виды расчёта ...) – «Unknown metadata object»; общий
// модуль обработчика подписки на событие и метода регламентного задания – «Link to unknown method» (процедуры нет или
// она без Экспорт – 1С загружает, CheckConfig молчит); значение перечисления и предопределённый элемент в DesignTimeRef
// (значение заполнения ...) – «Link to unknown predefined object»; событие подписки по-русски, незнакомое или которого
// нет ни у одного вида источника (subEventOK) – «Event name required».
// Вид не из состава, звенья глубже объекта и предопределённые объекта без Predefined.xml не судим.
func xmlRefErrs(x string, comp map[[2]string]bool, predef xmlPredef) []string {
	var out []string
	add := func(e string) {
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	obj := func(ref string) []string { // звенья ссылки с видом из состава; nil – не судим
		segs := strings.Split(ref, ".")
		if len(segs) < 2 || segs[0] == "" || cfgTag(segs[0]) != segs[0] {
			return nil
		}
		return segs
	}
	for _, g := range draftMDRefRe.FindIter(x) {
		if s := obj(g.Group(1)); s != nil && !comp[[2]string{s[0], py.Lower(s[1])}] {
			add("Unknown metadata object (" + s[0] + "." + s[1] + ")")
		}
	}
	method := ""
	switch {
	case strings.Contains(x, "<EventSubscription "):
		method = "Handler"
		var kinds []string // виды источника: cfg:DocumentObject.Имя → DocumentObject
		if i, j := strings.Index(x, "<Source>"), strings.Index(x, "</Source>"); i >= 0 && j > i {
			for _, g := range draftTypeRe.FindIter(x[i:j]) {
				kinds = append(kinds, strings.SplitN(strings.TrimPrefix(g.Group(2), "cfg:"), ".", 2)[0])
			}
		}
		for _, g := range draftChildRe.FindIter(x) {
			if g.Group(1) == "Event" && !subEventOK(g.Group(2), kinds) {
				add("Event name required (" + g.Group(2) + ")")
			}
		}
	case strings.Contains(x, "<ScheduledJob "):
		method = "MethodName"
	}
	for _, g := range draftChildRe.FindIter(x) {
		if g.Group(1) != method {
			continue
		}
		s := obj(g.Group(2))
		if s != nil && s[0] == "CommonModule" && len(s) == 3 && !comp[[2]string{s[0], py.Lower(s[1])}] {
			add("Link to unknown method (" + g.Group(2) + ")")
		}
	}
	for _, g := range draftDTRefRe.FindIter(x) {
		s := obj(g.Group(1))
		if s == nil {
			continue
		}
		item := ""
		switch {
		case s[0] == "Enum" && len(s) == 4 && s[2] == "EnumValue":
			item = s[3]
		case s[0] != "Enum" && len(s) == 3 && s[2] != "EmptyRef":
			item = s[2]
		default:
			continue
		}
		if !comp[[2]string{s[0], py.Lower(s[1])}] {
			add("Unknown metadata object (" + s[0] + "." + s[1] + ")")
		} else if v := predef(s[0], s[1]); v != nil && !v[py.Lower(item)] {
			add("Link to unknown predefined object (" + g.Group(1) + ")")
		}
	}
	return out
}

// xmlKids – формы, макеты и команды объекта (вид, имя): пары (тег, имя в нижнем регистре) ChildObjects его XML с
// расширениями (Form, Template, Command), у независимого регистра сведений – ещё ("WriteMode", "independent"); nil –
// XML объекта не прочитать (не судим).
type xmlKids func(tag, name string) map[[2]string]bool

// xmlKidsOf – xmlKids по конфигурации r с расширениями, с кешем по объекту.
func xmlKidsOf(r *source.Repo) xmlKids {
	cache := map[[2]string]map[[2]string]bool{}
	return func(tag, name string) map[[2]string]bool {
		k := [2]string{tag, py.Lower(name)}
		if v, ok := cache[k]; ok {
			return v
		}
		var xs []string
		if d, ok := source.TypeDirs.Get(tag); ok {
			rel := d + "/" + name + ".xml"
			if x, ok, err := r.Read(rel, ""); err == nil && ok {
				xs = append(xs, x)
			}
			ext, _ := r.InExt(rel)
			for _, e := range ext {
				xs = append(xs, e.Text)
			}
		}
		var v map[[2]string]bool
		for _, x := range xs {
			if v == nil {
				v = map[[2]string]bool{}
			}
			maps.Copy(v, xmlChildren(x))
			if strings.Contains(x, "<WriteMode>Independent</WriteMode>") {
				v[[2]string{"WriteMode", "independent"}] = true
			}
			for _, g := range draftCmdRe.FindIter(x) {
				v[[2]string{"Command", py.Lower(g.Group(1))}] = true
			}
		}
		cache[k] = v
		return v
	}
}

// cmdCategories – стандартные группы команд (Group команды объекта и общей команды).
var cmdCategories = words("FormCommandBarImportant FormCommandBarCreateBasedOn FormNavigationPanelImportant " +
	"FormNavigationPanelGoTo FormNavigationPanelSeeAlso NavigationPanelImportant NavigationPanelOrdinary " +
	"NavigationPanelSeeAlso ActionsPanelCreate ActionsPanelReports ActionsPanelTools")

// xmlLinkErrs – ссылки XML текстом на то, чего нет (проба 91: 1С загрузку не начинает); f – форма (nil – XML
// объекта). Форма и макет объекта (основные формы, форма выбора реквизита и поля формы, основная схема отчёта),
// нумератор документа и функциональная опция реквизита формы – «Unknown metadata object»; у объекта реквизит в вводе
// по строке (xr:Field) – «Link to unknown field or field does not exist», в связях параметров выбора и связи по типу
// (xr:DataPath) – «Wrong field path»; группа команды – «Unknown command category» (группы команд нет или имя не
// стандартной группы); общая картинка, которой нет, и стандартная по-русски – «Invalid picture name» (у формы – XDTO
// exception: файл не прочитать); команда кнопки и командного интерфейса формы (команды формы нет – кроме
// заимствованной формы, общей команды и команды объекта нет, объекта стандартной команды нет) – «Invalid name of form
// item command». Объекта нет в составе – «Unknown metadata object». Место хранения и состав функциональной опции
// (объекта, реквизита, колонки нет) – «Unknown metadata object» со всей ссылкой (проба 92, P20–P22). Стандартные
// реквизиты, команды и картинки латиницей, измерения и ресурсы регистров не судим: их списков у нас нет. Движения
// документа в независимый регистр сведений – «Register records list contains references to objects that cannot act as
// register records» (проба 95, S04).
func xmlLinkErrs(x string, f *xmlForm, comp map[[2]string]bool, kids xmlKids, names xmlObjNames) []string {
	var out []string
	add := func(e string) {
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	has := func(kind, name string) bool { return comp[[2]string{kind, py.Lower(name)}] }
	obj := func(s []string) bool { // объект ссылки в составе; нет – пункт
		if !has(s[0], s[1]) {
			add("Unknown metadata object (" + s[0] + "." + s[1] + ")")
			return false
		}
		return true
	}
	if _, rr, ok := strings.Cut(x, "<RegisterRecords>"); ok && f == nil {
		rr, _, _ = strings.Cut(rr, "</RegisterRecords>")
		for _, g := range draftMDRefRe.FindIter(rr) {
			s := strings.Split(g.Group(1), ".")
			if len(s) == 2 && s[0] == "InformationRegister" && kids(s[0], s[1])[[2]string{"WriteMode", "independent"}] {
				add("Register records list contains references to objects that cannot act as register records (" +
					g.Group(1) + ")")
			}
		}
	}
	fo := f == nil && strings.Contains(x, "<FunctionalOption ")
	for _, g := range draftTextRefRe.FindIter(x) {
		tag, ref := g.Group(1), g.Group(3)
		if a := g.Group(2); strings.Contains(a, "xr:MDObjectRef") || strings.Contains(a, "xr:DesignTimeRef") ||
			tag == "v8:content" || tag == "Comment" {
			continue
		}
		s := strings.Split(ref, ".")
		top := cfgTag(s[0]) == s[0]
		switch {
		case (tag == "CommandName" || tag == "Command") && f != nil: // кнопка и командный интерфейс формы
			bad := cmdMissing(s, comp, kids)
			if len(s) == 3 && s[0] == "Form" && s[1] == "Command" {
				bad = !f.based && !f.cmds[py.Lower(s[2])]
			}
			if bad {
				add("Invalid name of form item command (" + ref + ")")
			}
		case tag == "Numerator" && len(s) == 2 && s[0] == "DocumentNumerator",
			tag == "Item" && len(s) == 2 && s[0] == "FunctionalOption": // функциональные опции реквизита формы
			obj(s)
		case tag == "xr:Ref" && len(s) == 2 && (s[0] == "CommonPicture" && !has(s[0], s[1]) ||
			s[0] == "StdPicture" && cyrillic(s[1])):
			add("Invalid picture name (" + ref + ")")
		case len(s) == 2 && s[0] == "CommonForm" && strings.HasSuffix(tag, "Form"):
			obj(s)
		case len(s) == 4 && top && (s[2] == "Form" || s[2] == "Template"):
			if k := kids(s[0], s[1]); obj(s) && k != nil && !k[[2]string{s[2], py.Lower(s[3])}] {
				add("Unknown metadata object (" + ref + ")")
			}
		case fo && top && (tag == "Location" || tag == "xr:Object"): // место хранения и состав функциональной опции
			if !has(s[0], s[1]) || fieldMissing(s, names) {
				add("Unknown metadata object (" + ref + ")")
			}
		case f == nil && top && (tag == "xr:Field" || tag == "xr:DataPath") && (len(s) == 4 || len(s) == 6):
			if !obj(s) {
				continue
			}
			switch bad := fieldMissing(s, names); {
			case bad && tag == "xr:Field":
				add("Link to unknown field or field does not exist (" + ref + ")")
			case bad:
				add("Wrong field path (" + ref + ")")
			}
		}
	}
	if f != nil {
		return out
	}
	for _, g := range draftChildRe.FindIter(x) { // группа команды объекта и общей команды
		if c := g.Group(2); g.Group(1) == "Group" && c != "" && groupBad(c, comp) {
			add("Unknown command category (" + c + ")")
		}
	}
	return out
}

// fieldMissing – у объекта ссылки s (звенья, объект в составе) нет реквизита («Вид.Имя.Attribute.Р») или колонки
// («Вид.Имя.TabularSection.Т.Attribute.К»); другие звенья (стандартные реквизиты, измерения, ресурсы) не судим.
func fieldMissing(s []string, names xmlObjNames) bool {
	own, _, tabs := names(s[0], s[1])
	switch {
	case own == nil:
	case len(s) == 4 && s[2] == "Attribute":
		return !own.Has(py.Lower(s[3]))
	case len(s) == 6 && s[2] == "TabularSection" && s[4] == "Attribute":
		cols, ok := tabs[py.Lower(s[3])]
		return !ok || !cols[py.Lower(s[5])]
	}
	return false
}

// cmdMissing – команды по ссылке s (звенья) нет: общей команды, объекта стандартной команды, команды объекта (xmlKids);
// ссылку другого вида (команда формы, по uuid) не судим.
func cmdMissing(s []string, comp map[[2]string]bool, kids xmlKids) bool {
	has := func() bool { return comp[[2]string{s[0], py.Lower(s[1])}] }
	top := len(s) >= 2 && cfgTag(s[0]) == s[0]
	switch {
	case len(s) == 2 && s[0] == "CommonCommand":
		return !has()
	case len(s) >= 4 && top && s[2] == "StandardCommand":
		return !has()
	case len(s) == 4 && top && s[2] == "Command":
		k := kids(s[0], s[1])
		return !has() || k != nil && !k[[2]string{"Command", py.Lower(s[3])}]
	}
	return false
}

// groupBad – группа команд c не стандартная (cmdCategories) и не CommandGroup из состава; группу по uuid (пустая
// 00000000-..., группа расширения или формы) не судим.
func groupBad(c string, comp map[[2]string]bool) bool {
	kind, name, dot := strings.Cut(c, ".")
	if !dot {
		return !cmdCategories[c] && !uuidLike(c)
	}
	return kind != "CommandGroup" || !comp[[2]string{kind, py.Lower(name)}]
}

// uuidLike – строка вида 8-4-4-4-12 шестнадцатеричных цифр.
func uuidLike(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		dash := i == 8 || i == 13 || i == 18 || i == 23
		if dash != (r == '-') || !dash && !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return false
		}
	}
	return true
}

// xmlSubs – подсистема по звеньям ссылки «Subsystem.А.Subsystem.Б» есть: верхняя – в составе, вложенная – в
// ChildObjects XML родителя (Subsystems/А.xml, Subsystems/А/Subsystems/Б.xml ...); XML родителя не прочитать – есть.
type xmlSubs func(segs []string) bool

// xmlSubsOf – xmlSubs по конфигурации r (без расширений: их подсистемы не судим).
func xmlSubsOf(r *source.Repo, comp map[[2]string]bool) xmlSubs {
	return func(segs []string) bool {
		if len(segs)%2 != 0 || len(segs) < 2 || !comp[[2]string{"Subsystem", py.Lower(segs[1])}] {
			return len(segs) < 2 || len(segs)%2 != 0 // не путь подсистемы – не судим
		}
		dir := "Subsystems/" + segs[1]
		for i := 2; i+1 < len(segs); i += 2 {
			if segs[i] != "Subsystem" {
				return true
			}
			x, ok, err := r.Read(dir+".xml", "")
			if err != nil || !ok {
				return true
			}
			if !xmlChildren(x)[[2]string{"Subsystem", py.Lower(segs[i+1])}] {
				return false
			}
			dir += "/Subsystems/" + segs[i+1]
		}
		return true
	}
}

var (
	draftCINameRe = pyre.MustCompile(`<Command\s+name="([^"]+)"`, 0)
	draftCIRe     = pyre.MustCompile(`<(CommandGroup|Group|Subsystem)>\s*([^<]*?)\s*</\1>`, 0)
)

// xmlCIErrs – командный интерфейс подсистемы или конфигурации (Ext/CommandInterface.xml) со ссылками на то, чего
// нет (проба 91: 1С загрузку не начинает): команда видимости, размещения и порядка (общей, объекта, объекта
// стандартной команды нет) – «Unknown command»; группа размещения, порядка команд и групп не стандартная и не
// CommandGroup из состава – «Unknown command group»; подсистема в порядке подсистем, которой нет, – XDTO (файл не
// прочитать). Подсистему по uuid и подсистемы расширений не судим.
func xmlCIErrs(x string, comp map[[2]string]bool, kids xmlKids, subs xmlSubs) []string {
	var out []string
	add := func(e string) {
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	for _, g := range draftCINameRe.FindIter(x) {
		if cmdMissing(strings.Split(g.Group(1), "."), comp, kids) {
			add("Unknown command (" + g.Group(1) + ")")
		}
	}
	for _, g := range draftCIRe.FindIter(x) {
		switch v := g.Group(2); {
		case v == "":
		case g.Group(1) != "Subsystem":
			if groupBad(v, comp) {
				add("Unknown command group (" + v + ")")
			}
		case strings.HasPrefix(v, "Subsystem.") && !subs(strings.Split(v, ".")):
			add("XDTO exception, Subsystem (" + v + ")")
		}
	}
	return out
}

// latin – в имени есть латинская буква.
func latin(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r < 128 && unicode.IsLetter(r) }) >= 0
}

// tabProps – звенья пути после табличной части объекта, кроме колонок: номер строки и число строк (подвал таблицы).
var tabProps = map[string]bool{"номерстроки": true, "linenumber": true, "количествострок": true, "rowscount": true}

// xmlForm – Form.xml: реквизиты формы (имя в нижнем регистре → типы), имена элементов (нижний регистр) и пути к
// данным элементов – без заимствованной формы расширения (BaseForm).
type xmlForm struct {
	attrs map[string][]string
	items map[string]bool
	paths []string
	links map[string]bool            // пути связей параметров выбора и по типу (xr:DataPath)
	extra map[string]map[string]bool // дополнительные колонки таблицы объекта в форме: «объект.тч» → колонки
	lists map[string]*xmlList        // динамические списки: реквизит в нижнем регистре → настройки
	cmds  map[string]bool            // команды формы (Commands) в нижнем регистре
	based bool                       // заимствованная форма расширения (BaseForm): команды базовой формы – не в cmds
}

// xmlList – настройки динамического списка формы: свой запрос, основная таблица, текст запроса, поля настроек
// (dataPath полей и вычисляемых полей – первое звено в нижнем регистре); fields – поля списка в нижнем регистре (nil –
// не знаем, не судим), считаются при первом пути к списку.
type xmlList struct {
	manual      bool
	main, query string
	set         []string
	fields      map[string]bool
	done        bool
	broken      string // поле запроса, которого нет у таблицы: 1С гасит все пути списка (queryMissing)
}

// xmlFormOf – разбор Form.xml; nil – не разобрался (такую форму не судим).
func xmlFormOf(x string) *xmlForm {
	root, err := etree.FromText(strings.TrimPrefix(x, "\ufeff"))
	if err != nil {
		return nil
	}
	f := &xmlForm{attrs: map[string][]string{}, items: map[string]bool{}, links: map[string]bool{},
		extra: map[string]map[string]bool{}, lists: map[string]*xmlList{}, cmds: map[string]bool{}}
	var walk func(e *etree.Element)
	walk = func(e *etree.Element) {
		for _, c := range e.Children {
			loc, _ := etree.Local(c.Tag)
			switch {
			case loc == "BaseForm":
				continue
			case (loc == "DataPath" || loc == "RowPictureDataPath") && py.Strip(c.Text) != "": // картинка строки – проба 91
				f.paths = append(f.paths, py.Strip(c.Text))
				if strings.HasPrefix(c.Tag, "{"+nsReadable+"}") {
					f.links[py.Strip(c.Text)] = true
				}
			}
			walk(c)
		}
	}
	walk(root)
	for _, c := range root.Children {
		switch loc, _ := etree.Local(c.Tag); loc {
		case "Attributes":
			for _, a := range c.Children {
				if n, ok := a.Get("name"); ok {
					ts := []string{}
					for _, t := range a.FindAll("{*}Type/{*}Type") {
						ts = append(ts, py.Strip(t.Text))
					}
					f.attrs[py.Lower(n)] = ts
					if st := a.Find("{*}Settings"); st != nil && slices.Contains(ts, "cfg:DynamicList") {
						l := &xmlList{manual: py.Strip(st.FindTextOr("{*}ManualQuery", "")) == "true",
							main: py.Strip(st.FindTextOr("{*}MainTable", "")), query: st.FindTextOr("{*}QueryText", "")}
						for _, c := range st.Children { // Field, CalculatedField ...
							for _, d := range c.FindAll("{*}dataPath") {
								first, _, _ := strings.Cut(py.Strip(d.Text), ".")
								l.set = append(l.set, py.Lower(first))
							}
						}
						f.lists[py.Lower(n)] = l
					}
				}
				for _, ac := range a.FindAll("{*}Columns/{*}AdditionalColumns") {
					tab, _ := ac.Get("table")
					cols := f.extra[py.Lower(tab)]
					if cols == nil {
						cols = map[string]bool{}
						f.extra[py.Lower(tab)] = cols
					}
					for _, c := range ac.FindAll("{*}Column") {
						if n, ok := c.Get("name"); ok {
							cols[py.Lower(n)] = true
						}
					}
				}
			}
		case "ChildItems", "AutoCommandBar":
			for e := range c.Iter("") {
				if n, ok := e.Get("name"); ok {
					f.items[py.Lower(n)] = true
				}
			}
		case "BaseForm":
			f.based = true
		case "Commands":
			for _, e := range c.Children {
				if n, ok := e.Get("name"); ok {
					f.cmds[py.Lower(n)] = true
				}
			}
		}
	}
	return f
}

// xmlObjNames – имена объекта для второго звена пути «Объект.Имя»: свои (реквизиты, ТЧ, общие реквизиты –
// rt.ObjNames) и свойства объекта у платформы (rt.ObjProps); метаданные – с расширениями. nil – без проверки.
type xmlObjNames func(tag, name string) (*py.Dict[string, bool], map[string]bool, map[string]map[string]bool)

// xmlPathErrs – пути к данным Form.xml, которых нет (проба 87: «invalid data path», загрузка падает целиком):
// первое звено – не реквизит формы и не Items (регистр не важен, «~» в начале можно); Items.<элемента нет>; у
// реквизита с типом объекта или ссылки (cfg:CatalogObject.Имя, cfg:CatalogRef.Имя и т. п.) звенья дальше – путь от
// объекта (xmlObjPathBad: имя, колонка ТЧ, через реквизит-ссылку – имя её объекта, после примитива – ничего; проба
// 93); у динамического списка второе звено – не его поле (listFields); путь формы расширения по id («84») и индекс
// строки («Таблица[0].Поле») – не звено. Другие типы, составной и определяемый – не судим.
func xmlPathErrs(f *xmlForm, names xmlObjNames, types xmlTypes) []string {
	var out []string
	broken := map[string][2]int{} // список с неверным запросом → место его пункта и число путей в нём
	for _, p := range f.paths {
		if p[0] >= '0' && p[0] <= '9' { // путь формы расширения к элементу базовой формы по id («84», «1/0:uuid»)
			continue
		}
		segs := strings.Split(strings.TrimPrefix(p, "~"), ".")
		low := make([]string, len(segs))
		for i, s := range segs {
			s, _, _ = strings.Cut(s, "[") // строка коллекции по индексу: «Таблица[0].Поле»
			low[i] = py.Lower(py.Strip(s))
		}
		bad := false
		if low[0] == "items" || low[0] == "элементы" {
			bad = len(low) > 1 && !f.items[low[1]]
		} else if ts, ok := f.attrs[low[0]]; !ok {
			bad = true
		} else if l := f.lists[low[0]]; l != nil && len(low) > 1 {
			// «~Список.Поле» – поле, которого в списке уже нет: 1С такой путь не проверяет (у типовых); имя с латиницей –
			// стандартный реквизит по-английски или его часть (Code к полю Код – проба 90, S14; ValueType, AccountDr;
			// поле запроса «Т.Задание.Номер» без псевдонима – «ЗаданиеNumber»): таблицы английских имён у нас нет – не судим
			bad = !strings.HasPrefix(p, "~") && !latin(low[1]) && l.listFields(names) != nil && !l.fields[low[1]]
			if bad && l.broken != "" { // пути такого списка – одним пунктом
				b, ok := broken[low[0]]
				if !ok {
					b = [2]int{len(out), 0}
					out = append(out, "")
				}
				head := "invalid data path ("
				if b[1] > 0 {
					head, _, _ = strings.Cut(out[b[0]], "): ")
					head += ", "
				}
				out[b[0]] = head + p + "): в запросе списка " + l.broken
				broken[low[0]] = [2]int{b[0], b[1] + 1}
				continue
			}
		} else if len(low) > 1 && len(ts) == 1 {
			pre, local, _ := strings.Cut(ts[0], ":")
			kind, name, _ := strings.Cut(local, ".")
			b, ok := strings.CutSuffix(kind, "Object")
			if !ok {
				b, ok = strings.CutSuffix(kind, "Ref") // реквизит формы – ссылка (проба 93 a: «ФизическоеЛицо.ИНН»)
			}
			if ok && pre == "cfg" && name != "" && cfgTag(b) == b {
				bad = xmlObjPathBad(b, name, low[1:], f.extra[low[0]+"."+low[1]], names, types)
			}
		}
		e := "invalid data path (" + p + ")"
		if f.links[p] { // связь параметров выбора поля формы (проба 92, P10)
			e = "Wrong field path (" + p + ")"
		}
		if bad && !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}

// xmlTypes – типы реквизитов объекта (вид, имя): имя в нижнем регистре («реквизит», «тч.колонка») → типы его XML с
// расширениями (meta.Attr.Types); nil – метаданных не прочитать.
type xmlTypes func(tag, name string) map[string][]string

// xmlTypesOf – xmlTypes по конфигурации r, с кешем по объекту.
func xmlTypesOf(r *source.Repo) xmlTypes {
	cache := map[[2]string]map[string][]string{}
	return func(tag, name string) map[string][]string {
		k := [2]string{tag, py.Lower(name)}
		if v, ok := cache[k]; ok {
			return v
		}
		var v map[string][]string
		if md, err := draftMeta(r, tag, name); err == nil && md != nil {
			v = map[string][]string{}
			for n, a := range md.Attrs.All() {
				v[py.Lower(n)] = a.Types
			}
			for n, ts := range md.TS.All() {
				for c, a := range ts.Cols.All() {
					v[py.Lower(n)+"."+py.Lower(c)] = a.Types
				}
			}
		}
		cache[k] = v
		return v
	}
}

// xmlObjPathBad – путь segs (звенья в нижнем регистре) от объекта вида kind с именем name неверен: первое звено – не
// его имя (реквизит, ТЧ, общий реквизит, свойство у платформы), у ТЧ второе – не колонка (extra – дополнительные
// колонки формы; итог колонки TotalИмя, НомерСтроки, RowsCount – можно), дальше – по типу реквизита или колонки
// (xmlDeepBad). Имён объекта не знаем – не судим.
func xmlObjPathBad(kind, name string, segs []string, extra map[string]bool, names xmlObjNames, types xmlTypes) bool {
	own, props, tabs := names(kind, name)
	if own == nil {
		return false
	}
	if !own.Has(segs[0]) && !props[segs[0]] {
		return true
	}
	t := types(kind, name)
	if cols, ok := tabs[segs[0]]; ok && len(segs) > 1 {
		col := func(c string) bool { return cols[c] || extra[c] }
		tot, isTot := strings.CutPrefix(segs[1], "total") // итог колонки в подвале таблицы
		if !col(segs[1]) && !(isTot && col(tot)) && !tabProps[segs[1]] {
			return true
		}
		return xmlDeepBad(t[segs[0]+"."+segs[1]], segs[2:], names, types)
	}
	return xmlDeepBad(t[segs[0]], segs[1:], names, types)
}

// xmlDeepBad – звенья segs после реквизита с типами ts неверны: у ссылки (cfg:<Вид>Ref.Имя) – путь от её объекта
// (xmlObjPathBad), после примитива (xs:) любое звено – поля нет (проба 93: Q06, Q07 – «invalid data path», через
// ссылку к стандартному реквизиту по-английски – можно); составной, определяемый тип и тип платформы не судим.
func xmlDeepBad(ts []string, segs []string, names xmlObjNames, types xmlTypes) bool {
	if len(segs) == 0 || len(ts) != 1 {
		return false
	}
	pre, local, _ := strings.Cut(ts[0], ":")
	if pre == "xs" {
		return true
	}
	kind, name, _ := strings.Cut(local, ".")
	b, ok := strings.CutSuffix(kind, "Ref")
	if !ok || pre != "cfg" || name == "" || cfgTag(b) != b {
		return false
	}
	return xmlObjPathBad(b, name, segs, nil, names, types)
}

// xmlListProps – свойства динамического списка, не поля: путь «Список.Отбор», «Список.КомпоновщикНастроек.Настройки ...»
// у типовых; и МоментВремени – поле списка документов. Английские имена (DefaultPicture, SettingsComposer, Code,
// ValueType ...) не судим вовсе – см. xmlPathErrs.
var xmlListProps = words("картинкапоумолчанию компоновщикнастроек отбор порядок условноеоформление группировка параметры " +
	"текстзапроса основнаятаблица произвольныйзапрос динамическоесчитываниеданных моментвремени")

// listFields – поля динамического списка (проба 90): без своего запроса – имена основной таблицы (xmlObjNames); со
// своим – только поля запроса (поля таблицы вне запроса – invalid data path): псевдоним, у поля без псевдонима – его
// звенья после псевдонима источника слитно и последнее звено, Ссылка – всегда, и поля настроек списка (Field – у
// типовых там и реквизиты основной таблицы вне запроса: не судим их). Свойства списка (xmlListProps) – всегда. Запрос, который не разобрали (ИТОГИ ...), «*», вложенная выборка табличной
// части, выражение без псевдонима, основная таблица не объект или регистр (измерения – ключ записи, в полях и вне
// запроса; в xmlObjNames их нет) – nil (не судим).
func (l *xmlList) listFields(names xmlObjNames) map[string]bool {
	if l.done {
		return l.fields
	}
	l.done = true
	if !l.manual {
		kind, name, ok := strings.Cut(l.main, ".")
		if !ok || strings.Contains(name, ".") || cfgTag(kind) != kind || strings.HasSuffix(kind, "Register") {
			return nil
		}
		own, props, _ := names(kind, name)
		if own == nil {
			return nil
		}
		l.fields = maps.Clone(props)
		maps.Copy(l.fields, xmlListProps)
		for _, n := range l.set {
			l.fields[n] = true
		}
		for n := range own.All() {
			l.fields[n] = true
		}
		return l.fields
	}
	if kind, _, _ := strings.Cut(l.main, "."); strings.HasSuffix(kind, "Register") {
		return nil // ключ записи регистра – измерения: 1С добавляет их в поля списка и вне запроса (ERP 2.6)
	}
	var strs []string
	q, _, failed := dcs.ParseSelect(dcs.CleanStrings(l.query, &strs), strs)
	if failed || q == nil || len(q.Parts) == 0 {
		return nil
	}
	if l.broken = queryMissing(q, names); l.broken != "" {
		l.fields = maps.Clone(xmlListProps)
		return l.fields
	}
	srcs := map[string]bool{}
	for _, src := range base.QFlat(q.Parts[0].From) {
		srcs[py.Lower(src.Alias)] = true
	}
	f := maps.Clone(xmlListProps)
	f["ссылка"], f["ref"] = true, true
	for _, n := range l.set {
		f[n] = true
	}
	add := func(n string) { f[py.Lower(n)] = true }
	for _, c := range q.Parts[0].Cols {
		if len(c) < 3 || c[0] != "col" {
			return nil
		}
		if n, _ := c[1].(string); n != "" {
			add(n)
			continue
		}
		e, ok := c[2].(base.Tuple)
		if !ok || len(e) < 2 || e[0] != "path" {
			return nil
		}
		ps, ok := e[1].(base.Tuple)
		if !ok || len(ps) == 0 {
			return nil
		}
		segs := make([]string, len(ps))
		for i, x := range ps {
			segs[i], _ = x.(string)
		}
		if len(segs) > 1 && srcs[py.Lower(segs[0])] {
			segs = segs[1:]
		}
		add(strings.Join(segs, ""))
		add(segs[len(segs)-1])
	}
	l.fields = f
	return f
}

// querySrcFields – поля любой ссылочной таблицы запроса вне реквизитов объекта (xmlObjNames их не знает).
var querySrcFields = words("представление моментвремени")

// queryMissing – поле «Источник.Поле» запроса динамического списка, которого нет у объекта источника (справочник,
// документ, план ... без табличной части и виртуальной таблицы): 1С считает запрос неверным и не загружает ни одного
// пути списка (проба 90, S11, S13, S18); "" – все поля есть или источник не судим. Имя с латиницей (по-английски) и
// звенья глубже первого не судим.
func queryMissing(q *base.QQuery, names xmlObjNames) string {
	for _, part := range q.Parts {
		srcs := map[string]base.QMeta{}
		for _, s := range base.QFlat(part.From) {
			if m := s.Meta; s.Kind == "meta" && m.Sub == "" && !m.Args && m.Kind != "Enum" && dcs.RefKinds[m.Kind] {
				srcs[s.Alias] = m
			}
		}
		miss := ""
		var walk func(v base.Value)
		walk = func(v base.Value) {
			var t base.Tuple
			switch x := v.(type) {
			case base.Tuple:
				t = x
			case []base.Value:
				t = x
			case []base.Tuple:
				for _, y := range x {
					walk(y)
				}
				return
			default:
				return
			}
			if len(t) == 2 && t[0] == "path" {
				ps, _ := t[1].(base.Tuple)
				if len(ps) < 2 {
					return
				}
				a, _ := ps[0].(string)
				f, _ := ps[1].(string)
				m, ok := srcs[py.Lower(a)]
				if !ok || f == "" || latin(f) || querySrcFields[py.Lower(f)] {
					return
				}
				if own, props, _ := names(m.Kind, m.Name); own != nil && !own.Has(py.Lower(f)) && !props[py.Lower(f)] {
					miss = "поля " + a + "." + f + " нет у " + m.Kind + "." + m.Name +
						" – 1С не загрузит ни один путь списка"
				}
				return
			}
			for _, x := range t {
				if miss == "" {
					walk(x)
				}
			}
		}
		for _, c := range part.Cols {
			walk(c)
		}
		walk(part.Where)
		if miss != "" {
			return miss
		}
	}
	return ""
}

// xmlListErrs – основная таблица динамического списка, которой нет в составе (проба 90, S09): «invalid main table
// specified for the dynamic list». Вид не из состава не судим.
func xmlListErrs(f *xmlForm, comp map[[2]string]bool) []string {
	var out []string
	for _, n := range slices.Sorted(maps.Keys(f.lists)) {
		main := f.lists[n].main
		kind, rest, ok := strings.Cut(main, ".")
		name, _, _ := strings.Cut(rest, ".")
		e := "invalid main table specified for the dynamic list (" + main + ")"
		if ok && cfgTag(kind) == kind && !comp[[2]string{kind, py.Lower(name)}] && !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}

// xmlNamesOf – xmlObjNames по метаданным конфигурации r (draftMeta) и общим реквизитам каталога, с кешем по объекту.
func xmlNamesOf(r *source.Repo) xmlObjNames {
	type got struct {
		own   *py.Dict[string, bool]
		props map[string]bool
		tabs  map[string]map[string]bool
	}
	cache := map[[2]string]got{}
	return func(tag, name string) (*py.Dict[string, bool], map[string]bool, map[string]map[string]bool) {
		k := [2]string{tag, py.Lower(name)}
		if g, ok := cache[k]; ok {
			return g.own, g.props, g.tabs
		}
		var g got
		cat, err := r.Catalog()
		md, err2 := draftMeta(r, tag, name)
		if props := rt.ObjProps("object", tag); err == nil && err2 == nil && md != nil && props != nil {
			ctx := base.NewModuleCtx("object", name, nil, tag, false)
			ctx.Obj = name
			if own := rt.ObjNames(ctx, md, cat.Attrs, nil); own != nil {
				g = got{own, props, map[string]map[string]bool{}}
				for n, ts := range md.TS.All() {
					cols := map[string]bool{}
					for c := range ts.Cols.All() {
						cols[py.Lower(c)] = true
					}
					g.tabs[py.Lower(n)] = cols
				}
			}
		}
		cache[k] = g
		return g.own, g.props, g.tabs
	}
}

// xmlReserved – имена реквизитов, которые 1С не загрузит у вида объекта («Invalid attribute name», пробы 88–89 – 02.11):
// стандартные реквизиты и ЭтотОбъект, по-русски и по-английски; у колонки табличной части – "<Вид>.TabularSection"
// (у ТЧ обработки и отчёта колонка Ссылка – можно: ссылки у них нет).
// ВерсияДанных, Предопределенный, ИмяПредопределенныхДанных, ДополнительныеСвойства, ОбменДанными, Метаданные,
// МоментВремени и имена методов 1С принимает; у плана обмена, видов характеристик, счетов и видов расчёта и колонки
// ТЧ обработки – проба 92 (фаза c: у плана обмена ВерсияДанных – нет, Предопределенный – можно; у видов
// характеристик Владелец, у плана счетов Порядок, у колонки обработки Ссылка – можно); другие виды не проверяли – не
// судим.
var xmlReserved = map[string]map[string]bool{
	"Catalog": words("код code наименование description ссылка ref владелец owner родитель parent пометкаудаления " +
		"deletionmark этогруппа isfolder этотобъект thisobject"),
	"Document": words("номер number дата date проведен posted движения registerrecords ссылка ref пометкаудаления " +
		"deletionmark этотобъект thisobject"),
	"InformationRegister": words("период period регистратор recorder активность active номерстроки linenumber"),
	"AccumulationRegister": words("период period регистратор recorder активность active виддвижения recordtype " +
		"номерстроки linenumber"),
	"ExchangePlan": words("код code наименование description ссылка ref пометкаудаления deletionmark " +
		"номеротправленного sentno номерпринятого receivedno этотузел thisnode этотобъект thisobject версияданных"),
	"ChartOfCharacteristicTypes": words("код code наименование description ссылка ref пометкаудаления deletionmark " +
		"родитель parent этогруппа isfolder типзначения valuetype этотобъект thisobject предопределенный"),
	"ChartOfAccounts": words("код code наименование description ссылка ref пометкаудаления deletionmark родитель " +
		"parent вид type забалансовый offbalance видысубконто extdimensiontypes этотобъект thisobject " +
		"предопределенный"),
	"ChartOfCalculationTypes": words("код code наименование description ссылка ref пометкаудаления deletionmark " +
		"периоддействиябазовый actionperiodisbasic вытесняющиевидырасчета displacingcalculationtypes " +
		"базовыевидырасчета basecalculationtypes ведущиевидырасчета leadingcalculationtypes этотобъект thisobject " +
		"предопределенный"),
	"Catalog.TabularSection":       words("номерстроки linenumber ссылка ref"),
	"Document.TabularSection":      words("номерстроки linenumber ссылка ref"),
	"DataProcessor.TabularSection": words("номерстроки linenumber"),
}

// words – множество слов строки.
func words(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// xmlNCName – имя проходит схему XDTO (NCName: буквы, цифры, «_», «-», «.», не с цифры, «-» и «.»): иначе
// обновление базы после загрузки падает – «does not match simple type NCName» (проба 87e, имя с цифры).
func xmlNCName(n string) bool {
	for i, r := range n {
		if i == 0 && (py.IsDigit(r) || r == '-' || r == '.') || !py.IsWord(r) && r != '-' && r != '.' {
			return false
		}
	}
	return n != ""
}

// xmlNameErrs – имена реквизитов XML объекта, с которыми 1С не загрузит конфигурацию: имя стандартного реквизита
// вида («Invalid attribute name»), повтор имени среди реквизитов, табличных частей, измерений и ресурсов объекта и
// среди колонок табличной части («Duplicate metadata object name», без учёта регистра; реквизит и табличная часть –
// «The same name for attribute and tabular section»), имя не по схеме (xmlNCName); повтор значения перечисления (проба
// 92, P12). Строка в типе (проба 95): неограниченной длины с индексированием – «Indexing is not available for the
// specified type» (S02), неограниченной длины в измерении регистра и длиннее 1024 – 1С загрузит, но базу не обновит
// («Attempt to include TEXT ... field in index», «Length descriptor too large» – S01, S11, S10; 1024 – можно). Ресурс
// регистра накопления строкой, разрядность числа больше 38 и дробная часть длиннее числа 1С принимает (S03, S05, S06).
// Колонка с именем реквизита объекта – можно.
func xmlNameErrs(x string) []string {
	root, err := etree.FromText(strings.TrimPrefix(x, "\ufeff"))
	if err != nil || len(root.Children) == 0 {
		return nil
	}
	obj := root.Children[0]
	kind, _ := etree.Local(obj.Tag)
	var out []string
	add := func(e string) {
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	var names func(co *etree.Element, kind, prefix string)
	names = func(co *etree.Element, kind, prefix string) {
		if co == nil {
			return
		}
		seen := map[string]string{} // имя в нижнем регистре → тег первого
		for _, c := range co.Children {
			switch tag, _ := etree.Local(c.Tag); tag {
			case "Attribute", "TabularSection", "Dimension", "Resource", "AddressingAttribute", "EnumValue":
				n := py.Strip(c.FindTextOr("{*}Properties/{*}Name", ""))
				low := py.Lower(n)
				switch was := seen[low]; {
				case tag != "EnumValue" && !xmlNCName(n): // значение перечисления с цифры 1С загружает (проба 92, P13)
					add("does not match simple type NCName (" + prefix + n + ")")
				case xmlReserved[kind][low]:
					add("Invalid attribute name (" + prefix + n + ")")
				case was != "" && (was == "TabularSection") != (tag == "TabularSection"):
					add("The same name for attribute and tabular section is specified (" + prefix + n + ")")
				case was != "":
					add("Duplicate metadata object name (" + prefix + n + ")")
				}
				ln, str := xmlStrLength(c)
				ix := py.Strip(c.FindTextOr("{*}Properties/{*}Indexing", ""))
				switch l, _ := strconv.Atoi(ln); {
				case str && ln == "0" && ix != "" && ix != "DontIndex":
					add("Indexing is not available for the specified type (" + prefix + n + ")")
				case str && ln == "0" && tag == "Dimension":
					add("Attempt to include TEXT, NTEXT, IMAGE or ROWVERSION type field in index (" + prefix + n + ")")
				case str && l > 1024:
					add("Length descriptor too large (" + prefix + n + ")")
				}
				if seen[low] == "" {
					seen[low] = tag
				}
				if tag == "TabularSection" {
					names(c.Find("{*}ChildObjects"), kind+".TabularSection", prefix+n+".")
				}
			}
		}
	}
	names(obj.Find("{*}ChildObjects"), kind, "")
	return out
}

// xmlStrLength – длина строки (StringQualifiers/Length, "0" – неограниченная) в типе реквизита (измерения, ресурса,
// колонки) c и есть ли в типе строка (xs:string).
func xmlStrLength(c *etree.Element) (string, bool) {
	t := c.Find("{*}Properties/{*}Type")
	if t == nil {
		return "", false
	}
	for _, e := range t.FindAll("{*}Type") {
		if py.Strip(e.Text) == "xs:string" {
			return py.Strip(t.FindTextOr("{*}StringQualifiers/{*}Length", "")), true
		}
	}
	return "", false
}

// xmlMissingFiles – объекты состава Configuration.xml x, которых нет в was, без файла «Папка/Имя.xml» (base – как у
// Repo.ReadBytes): 1С загрузку не начинает – «Object file not found» (проба 87, M06). Вид без известной папки не судим.
func xmlMissingFiles(r *source.Repo, x, base string, was map[[2]string]bool) ([]string, error) {
	_, rest, ok := strings.Cut(x, "<ChildObjects>")
	if !ok {
		return nil, nil
	}
	var out []string
	for _, g := range draftChildRe.FindIter(rest) {
		tag, name := g.Group(1), g.Group(2)
		if was[[2]string{tag, py.Lower(name)}] {
			continue
		}
		dir, ok := source.ExtDirs.Get(tag)
		if !ok {
			c, ok := source.CheckDirs[tag]
			if !ok {
				continue
			}
			dir = c[0]
		}
		rel := dir + "/" + name + ".xml"
		_, found, err := r.ReadBytes(rel, base)
		if err != nil {
			return nil, err
		}
		if !found {
			out = append(out, "Object file not found ("+rel+")")
		}
	}
	return out, nil
}

// xmlChildren – объекты ChildObjects Configuration.xml (тег, имя в нижнем регистре).
func xmlChildren(x string) map[[2]string]bool {
	out := map[[2]string]bool{}
	if _, rest, ok := strings.Cut(x, "<ChildObjects>"); ok {
		for _, g := range draftChildRe.FindIter(rest) {
			out[[2]string{g.Group(1), py.Lower(g.Group(2))}] = true
		}
	}
	return out
}

// draftXMLFile – XML черновика, который загрузка 1С разбирает по схеме: объект (Каталог/Имя.xml, подчинённая подсистема
// Subsystems/Имя/Subsystems/Имя.xml), форма (Form.xml), командный интерфейс (Ext/CommandInterface.xml подсистемы и
// конфигурации), предопределённые (Каталог/Имя/Ext/Predefined.xml), состав плана обмена (Ext/Content.xml) и права
// роли (Roles/Имя/Ext/Rights.xml); rel и base – как у Repo.ReadBytes.
func draftXMLFile(r *source.Repo, p string) (rel, base string, ok bool) {
	switch {
	case r.ExtRoot != r.Root && strings.HasPrefix(p, r.ExtRoot+"/"):
		e, x, found := strings.Cut(strings.TrimPrefix(p, r.ExtRoot+"/"), "/")
		if !found {
			return "", "", false
		}
		rel, base = x, r.ExtRoot+"/"+e
	case strings.HasPrefix(p, r.Root+"/"):
		rel = strings.TrimPrefix(p, r.Root+"/")
	default:
		return "", "", false
	}
	parts := strings.Split(rel, "/")
	sub := len(parts)%2 == 0 && parts[0] == "Subsystems" && !strings.Contains(rel, "/Ext/")
	ext := len(parts) == 4 && parts[2] == "Ext" && (parts[3] == "Predefined.xml" ||
		parts[0] == "ExchangePlans" && parts[3] == "Content.xml" || parts[0] == "Roles" && parts[3] == "Rights.xml")
	return rel, base, (len(parts) == 2 || sub) && strings.HasSuffix(rel, ".xml") || strings.HasSuffix(rel, "/Ext/Form.xml") ||
		strings.HasSuffix(rel, "/Ext/CommandInterface.xml") || ext
}

// xmlErrsOf – ошибки XML rel (как у draftXMLFile) с текстом x по виду файла: у всех – xmlTypeErrs и xmlRefErrs, у
// командного интерфейса – xmlCIErrs, у Predefined.xml – xmlPredefNameErrs, у состава плана обмена – xmlContentErrs, у
// прав роли – xmlRightsErrs, у формы – xmlValueErrs, xmlListErrs, xmlPathErrs и xmlLinkErrs, у объекта – xmlNameErrs,
// xmlLinkErrs и xmlValueErrs.
func xmlErrsOf(rel, x string, comp map[[2]string]bool, predef xmlPredef, names xmlObjNames, kids xmlKids,
	subs xmlSubs, types xmlTypes) []string {
	out := append(xmlTypeErrs(x, comp), xmlRefErrs(x, comp, predef)...)
	switch {
	case strings.HasSuffix(rel, "/CommandInterface.xml"):
		return append(out, xmlCIErrs(x, comp, kids, subs)...)
	case strings.HasSuffix(rel, "/Ext/Predefined.xml"):
		return append(out, xmlPredefNameErrs(x)...)
	case strings.HasSuffix(rel, "/Ext/Content.xml"):
		return append(out, xmlContentErrs(x, comp)...)
	case strings.HasSuffix(rel, "/Ext/Rights.xml"):
		return append(out, xmlRightsErrs(x)...)
	case !strings.HasSuffix(rel, "/Ext/Form.xml"):
		out = append(append(out, xmlNameErrs(x)...), xmlLinkErrs(x, nil, comp, kids, names)...)
		return append(out, xmlValueErrs(x, "obj")...)
	}
	out = append(out, xmlValueErrs(x, "form")...)
	if f := xmlFormOf(x); f != nil {
		out = append(append(out, xmlListErrs(f, comp)...), xmlPathErrs(f, names, types)...)
		out = append(out, xmlLinkErrs(x, f, comp, kids, names)...)
	}
	return out
}

// xmlPredefNameErrs – Predefined.xml с повтором имени предопределённого (со вложенными, без учёта регистра): 1С
// загрузку не начинает – «Predefined item name is not unique» (проба 92, P01, P05 – и у подчинённого с именем
// родителя). Повтор кода и id, имя с цифры, группа у неиерархического – 1С загружает, CheckConfig молчит (P02, P03,
// P06, P07).
func xmlPredefNameErrs(x string) []string {
	var out []string
	seen := map[string]bool{}
	for _, g := range draftPredefRe.FindIter(x) {
		n := g.Group(1)
		if e := "Predefined item name is not unique (" + n + ")"; seen[py.Lower(n)] && !slices.Contains(out, e) {
			out = append(out, e)
		}
		seen[py.Lower(n)] = true
	}
	return out
}

// xmlContentErrs – состав плана обмена (Ext/Content.xml) с объектом, которого нет в составе конфигурации: файл не
// прочитать – XDTO (проба 92, P08: «Different property and XDTO data item: Property: 'Metadata'»). Объект дважды –
// загружает (P09).
func xmlContentErrs(x string, comp map[[2]string]bool) []string {
	var out []string
	for _, g := range draftChildRe.FindIter(x) {
		kind, name, ok := strings.Cut(g.Group(2), ".")
		e := "XDTO exception, Metadata (" + g.Group(2) + ")"
		if g.Group(1) == "Metadata" && ok && cfgTag(kind) == kind && !strings.Contains(name, ".") &&
			!comp[[2]string{kind, py.Lower(name)}] && !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out
}

// xmlRightsErrs – права роли со значением не true и не false (право объекта, setForNewObjects ...): 1С загрузку не
// начинает – XDTO (проба 99, R10: «Error converting XDTO data: Value: Да Type: boolean»).
func xmlRightsErrs(x string) []string {
	root, err := etree.FromText(strings.TrimPrefix(x, "\ufeff"))
	if err != nil {
		return nil
	}
	var out []string
	add := func(v, what string) {
		if v = py.Strip(v); v != "true" && v != "false" {
			out = append(out, "Error converting XDTO data (Value: "+v+" – "+what+": только true или false)")
		}
	}
	for _, o := range root.Children {
		switch loc, _ := etree.Local(o.Tag); loc {
		case "setForNewObjects", "setForAttributesByDefault", "independentRightsOfChildObjects":
			add(o.Text, loc)
		case "object":
			name := py.Strip(o.FindTextOr("{*}name", ""))
			for _, r := range o.Children {
				if l, _ := etree.Local(r.Tag); l == "right" {
					add(r.FindTextOr("{*}value", ""), "право "+py.Strip(r.FindTextOr("{*}name", ""))+" у "+name)
				}
			}
		}
	}
	return out
}

// platformRights – имена прав ролей в 1С 8.3.27: все, что есть в ролях 12 корпусов и учебной конфигурации (у полных
// прав типовых – все права всех видов объектов).
var platformRights = map[string]bool{}

func init() {
	for _, n := range strings.Fields(`ActiveUsers Administration AnalyticsSystemClient Automation
		CollaborationSystemInfoBaseRegistration ConfigurationExtensionsAdministration DataAdministration Delete Edit
		EditDataHistoryVersionComment EventLog ExclusiveMode ExclusiveModeTerminationAtSessionStart Execute
		ExternalConnection Get InputByString Insert InteractiveActivate InteractiveChangeOfPosted
		InteractiveClearDeletionMark InteractiveClearDeletionMarkPredefinedData InteractiveDelete
		InteractiveDeleteMarked InteractiveDeleteMarkedPredefinedData InteractiveDeletePredefinedData InteractiveExecute
		InteractiveInsert
		InteractiveOpenExtDataProcessors InteractiveOpenExtReports InteractivePosting InteractivePostingRegular
		InteractiveSetDeletionMark InteractiveSetDeletionMarkPredefinedData InteractiveStart InteractiveUndoPosting
		MainWindowModeEmbeddedWorkplace MainWindowModeFullscreenWorkplace MainWindowModeKiosk MainWindowModeNormal
		MainWindowModeWorkplace MobileClient Output Posting Read ReadDataHistory ReadDataHistoryOfMissingData
		SaveUserData SessionOSAuthenticationChange SessionStandardAuthenticationChange Set
		StandardAuthenticationChange Start SwitchToDataHistoryVersion TechnicalSpecialistMode ThickClient ThinClient
		TotalsControl UndoPosting Update UpdateDataBaseConfiguration UpdateDataHistory UpdateDataHistoryOfMissingData
		UpdateDataHistorySettings UpdateDataHistoryVersionComment Use View ViewDataHistory WebClient`) {
		platformRights[n] = true
	}
}

// xmlRightsUnread – права роли x (Ext/Rights.xml черновика p), которые загрузка 1С пропустит молча (проба 99, сверка с
// выгрузкой из базы): право, которого нет в платформе (по-русски, с опечаткой – R02, R03), – роль его не даст;
// объект, которого нет в составе конфигурации (R01), – его права пропадут. Реквизиты, команды и подчинённые
// подсистемы, которых нет, 1С тоже пропускает (R07, R12, R13), – не судим; объекты ролей расширения – тоже (там и
// права на объекты основной конфигурации). Право не своего вида (Posting у справочника), объект и право дважды,
// условие ограничения доступа с ошибкой 1С сохраняет как есть (R04, R05, R06, R08). Пункты – новые против was (тот же
// файл до правки, "" – не судим): в выгрузках клиентов бывают права на удалённые объекты, правка их не пишет.
func xmlRightsUnread(r *source.Repo, p, x, was string, main bool) ([]string, error) {
	now, err := rightsUnread(r, p, x, main)
	if err != nil || len(now) == 0 || was == "" {
		return now, err
	}
	old, err := rightsUnread(r, p, was, main)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(now, func(e string) bool { return slices.Contains(old, e) }), nil
}

// rightsUnread – пункты xmlRightsUnread по одному тексту Rights.xml.
func rightsUnread(r *source.Repo, p, x string, main bool) ([]string, error) {
	root, err := etree.FromText(strings.TrimPrefix(x, "\ufeff"))
	if err != nil {
		return nil, nil
	}
	var out []string
	for _, o := range root.Children {
		if loc, _ := etree.Local(o.Tag); loc != "object" {
			continue
		}
		name := py.Strip(o.FindTextOr("{*}name", ""))
		kind, obj, _ := strings.Cut(name, ".")
		obj, _, _ = strings.Cut(obj, ".")
		if d, ok := source.ExtDirs.Get(kind); ok && main && obj != "" {
			in, err := r.InComposition(d+"/"+obj+".xml", "")
			if err != nil {
				return nil, err
			}
			if !in {
				out = append(out, p+": права на "+kind+"."+obj+" – объекта нет в составе Configuration.xml, 1С их "+
					"пропустит (имя объекта – как в составе)")
				continue
			}
		}
		for _, rt := range o.Children {
			if l, _ := etree.Local(rt.Tag); l != "right" {
				continue
			}
			if n := py.Strip(rt.FindTextOr("{*}name", "")); !platformRights[n] {
				out = append(out, p+": право «"+n+"» у "+name+" – такого права в платформе нет, 1С его "+
					"пропустит, роль его не даст (имена прав – по-английски: Read, Insert, Update, Delete, View, "+
					"Edit, Posting, Use ...)")
			}
		}
	}
	return out, nil
}

// formLoaded – форму rel 1С загрузит: она есть среди форм своего объекта (Form в ChildObjects XML объекта), общая –
// в составе конфигурации. Файл формы, которой там нет, загрузка не читает (ERP 2.5: форма удалённого справочника
// ссылается на его реквизиты); XML объекта не прочитать – считаем, что загрузит.
func formLoaded(r *source.Repo, rel, base string, comp map[[2]string]bool) (bool, error) {
	parts := strings.Split(rel, "/")
	if len(parts) == 4 && parts[0] == "CommonForms" {
		return comp[[2]string{"CommonForm", py.Lower(parts[1])}], nil
	}
	if len(parts) != 6 || parts[2] != "Forms" {
		return true, nil
	}
	x, ok, err := r.ReadBytes(parts[0]+"/"+parts[1]+".xml", base)
	if err != nil || !ok {
		return true, err
	}
	return strings.Contains(string(x), "<Form>"+parts[3]+"</Form>"), nil
}

// xmlParseErr – XML x не разбирается (etree – как expat: что и где, строка и столбец); nil – разбирается.
func xmlParseErr(x string) error {
	_, err := etree.FromText(strings.TrimPrefix(x, "\ufeff"))
	return err
}

// draftXML – ошибки XML черновика, с которыми 1С не загрузит конфигурацию (xmlTypeErrs и xmlRefErrs, у формы ещё
// xmlPathErrs и xmlLinkErrs, у объекта – xmlNameErrs и xmlLinkErrs, у командного интерфейса – xmlCIErrs, у
// Configuration.xml – xmlMissingFiles и xmlValueErrs), – новые против того же файла до правки; неизменённые формы
// объекта черновика, которые сломала его правка (draftObjForms); TypeId и ValueId объекта, которые уже есть у другого
// (draftGenIDs).
// Любой XML черновика в каталоге конфигурации или расширения, который не разбирается, а до правки разбирался или
// которого не было, – «XML parsing error» (проба 98: «&» и «<» в тексте, перепутанный и незакрытый тег, префикс без
// xmlns, атрибут дважды, &nbsp; – в форме, объекте, макете, схеме компоновки и правах роли 1С загрузку не начинает;
// &amp; – можно); другие проверки такой файл не судят (не разбирался и до правки – судят как раньше).
// Макеты черновика (содержимое и описание) – draftTemplates.
func draftXML(before, after *source.Repo, drafts map[string]string) ([]string, error) {
	var out []string
	var comp map[[2]string]bool
	var broken []string
	for _, p := range slices.Sorted(maps.Keys(drafts)) {
		rel, base, ok := draftXMLFile(after, p)
		var e error
		if strings.HasSuffix(rel, ".xml") {
			e = xmlParseErr(drafts[p])
		}
		if e != nil {
			orig, was, err := before.ReadBytes(rel, base)
			if err != nil {
				return nil, err
			}
			if !was || xmlParseErr(string(orig)) == nil {
				out = append(out, p+": XML parsing error ("+e.Error()+")")
				broken = append(broken, p)
				continue
			}
		}
		if rel == "Configuration.xml" {
			orig, _, err := before.ReadBytes(rel, base)
			if err != nil {
				return nil, err
			}
			es, err := xmlMissingFiles(after, drafts[p], base, xmlChildren(string(orig)))
			if err != nil {
				return nil, err
			}
			was := xmlValueErrs(string(orig), "obj") // перечисления свойств конфигурации (проба 103 V04, V05)
			for _, e := range xmlValueErrs(drafts[p], "obj") {
				if !slices.Contains(was, e) {
					es = append(es, e)
				}
			}
			for _, e := range es {
				out = append(out, p+": "+e)
			}
		}
		if !ok {
			continue
		}
		if comp == nil {
			var err error
			if comp, err = xmlComposition(after); err != nil {
				return nil, err
			}
		}
		form := strings.HasSuffix(rel, "/Ext/Form.xml")
		if form {
			loaded, err := formLoaded(after, rel, base, comp)
			if err != nil {
				return nil, err
			}
			if !loaded {
				continue
			}
		}
		errs := func(x string, r *source.Repo) []string {
			return xmlErrsOf(rel, x, comp, xmlPredefOf(r), xmlNamesOf(r), xmlKidsOf(r), xmlSubsOf(r, comp),
				xmlTypesOf(r))
		}
		now := errs(drafts[p], after)
		if len(now) == 0 {
			continue
		}
		orig, ok, err := before.ReadBytes(rel, base)
		if err != nil {
			return nil, err
		}
		var was []string
		if ok {
			was = errs(string(orig), before)
		}
		for _, e := range now {
			if !slices.Contains(was, e) {
				out = append(out, p+": "+e)
			}
		}
	}
	if len(broken) > 0 {
		drafts = maps.Clone(drafts)
		for _, p := range broken {
			delete(drafts, p)
		}
	}
	es, err := draftObjForms(before, after, drafts, comp)
	if err != nil {
		return nil, err
	}
	tpl, err := draftTemplates(before, after, drafts, broken)
	if err != nil {
		return nil, err
	}
	return append(append(append(out, es...), draftGenIDs(before, drafts)...), tpl...), nil
}

var (
	draftGenIDRe   = pyre.MustCompile(`<xr:(?:TypeId|ValueId)>\s*([0-9A-Fa-f-]{36})\s*</`, 0)
	draftObjUUIDRe = pyre.MustCompile(`<MetaDataObject\b[^>]*>\s*<\w+\s+uuid="([0-9A-Fa-f-]{36})"`, 0)
)

// genIDs – TypeId и ValueId InternalInfo XML объекта x и uuid объекта («obj:uuid»), в нижнем регистре.
func genIDs(x string) []string {
	head, _, _ := strings.Cut(x, "</InternalInfo>")
	var out []string
	for _, g := range draftGenIDRe.FindIter(head) {
		out = append(out, py.Lower(g.Group(1)))
	}
	if g := draftObjUUIDRe.Search(head); g != nil { // после TypeId: у копии со всеми id 1С называет InternalInfo
		out = append(out, "obj:"+py.Lower(g.Group(1)))
	}
	return out
}

// draftGenIDs – XML объекта конфигурации в черновике, у которого TypeId или ValueId InternalInfo – как у другого
// объекта того же вида (до правки или в черновике): копия XML без новых id (проба 96, U02, U03) – 1С загрузку не
// начинает, «type generated by the InternalInfo object contains a value that is not unique»; uuid объекта – как у
// другого (проба 97: справочник V01, подсистема V05) – «Duplicate metadata object name». Судим только id, которых
// у объекта до правки не было; другие объекты вида – по файлам кеша коммита before (os.ReadDir, без запросов к
// distributor): копию делают с объекта того же вида. Повтор uuid реквизитов другого объекта 1С принимает (U04), как и
// форму с uuid исходной и с чужим типом реквизита «Объект» (97: V02, V03); объекты расширений не судим.
func draftGenIDs(before *source.Repo, drafts map[string]string) []string {
	kinds := map[string]map[string]string{} // папка вида → id → объект
	index := func(dir string) map[string]string {
		if m, ok := kinds[dir]; ok {
			return m
		}
		m := map[string]string{}
		local := filepath.Join(before.Cache, "files", filepath.FromSlash(before.Root), dir)
		es, _ := os.ReadDir(local)
		for _, e := range es {
			name, ok := strings.CutSuffix(e.Name(), ".xml")
			if !ok || e.IsDir() {
				continue
			}
			if b, err := os.ReadFile(filepath.Join(local, e.Name())); err == nil {
				for _, id := range genIDs(string(b)) {
					m[id] = name
				}
			}
		}
		kinds[dir] = m
		return m
	}
	var out []string
	for _, p := range slices.Sorted(maps.Keys(drafts)) {
		rel, base, _ := draftXMLFile(before, p)
		parts := strings.Split(rel, "/")
		if base != "" || len(parts) != 2 || rel == "Configuration.xml" || !strings.HasSuffix(rel, ".xml") {
			continue
		}
		ids := genIDs(drafts[p])
		if len(ids) == 0 {
			continue
		}
		was := map[string]bool{}
		if b, ok, err := before.ReadBytes(rel, ""); err == nil && ok {
			for _, id := range genIDs(string(b)) {
				was[id] = true
			}
		}
		name, m := strings.TrimSuffix(parts[1], ".xml"), index(parts[0])
		for _, id := range ids {
			if o, dup := m[id]; dup && o != name && !was[id] {
				e := "type generated by the InternalInfo object contains a value that is not unique"
				if u, ok := strings.CutPrefix(id, "obj:"); ok {
					e, id = "Duplicate metadata object name", "uuid объекта "+u
				}
				out = append(out, p+": "+e+" ("+id+" – как у "+parts[0]+"/"+o+".xml)")
				break
			}
		}
		for _, id := range ids {
			if _, dup := m[id]; !dup {
				m[id] = name // id черновика – для следующих объектов черновика
			}
		}
	}
	return out
}

// draftObjForms – формы объекта черновика (Form в ChildObjects его XML), которых в черновике нет: правка XML объекта
// (реквизит, табличная часть, команда удалены или переименованы) ломает их пути и ссылки, и 1С не загружает
// конфигурацию (проба 92 a3: переименованный реквизит обработки – invalid data path в её неизменённой форме). Ошибки
// формы с объектом после правки, которых не было до неё; comp nil – XML черновика нет.
func draftObjForms(before, after *source.Repo, drafts map[string]string, comp map[[2]string]bool) ([]string, error) {
	var out []string
	for _, p := range slices.Sorted(maps.Keys(drafts)) {
		rel, base, ok := draftXMLFile(after, p)
		if !ok || comp == nil || strings.Count(rel, "/") != 1 || rel == "Configuration.xml" {
			continue
		}
		_, rest, _ := strings.Cut(drafts[p], "<ChildObjects>")
		for _, g := range draftChildRe.FindIter(rest) {
			tail := "/Forms/" + g.Group(2) + "/Ext/Form.xml"
			if _, in := drafts[strings.TrimSuffix(p, ".xml")+tail]; g.Group(1) != "Form" || in {
				continue
			}
			frel := strings.TrimSuffix(rel, ".xml") + tail
			x, ok, err := after.ReadBytes(frel, base)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			errs := func(r *source.Repo) []string {
				return xmlErrsOf(frel, string(x), comp, xmlPredefOf(r), xmlNamesOf(r), xmlKidsOf(r),
					xmlSubsOf(r, comp), xmlTypesOf(r))
			}
			was := errs(before)
			for _, e := range errs(after) {
				if !slices.Contains(was, e) {
					out = append(out, strings.TrimSuffix(p, ".xml")+tail+": "+e+" – формы нет в черновике, её сломала "+
						"правка "+rel)
				}
			}
		}
	}
	return out, nil
}

// objModules – виды объектов с модулем объекта, набора записей и менеджера значения (draftObjFiles): у других видов
// 1С такой файл не читает (проба 94b2: ObjectModule.bsl перечисления и регистра сведений, RecordSetModule.bsl
// справочника – загрузка молчит, CheckConfig тоже).
var objModules = map[string]map[string]bool{
	"ObjectModule.bsl": words("Catalog Document ChartOfCharacteristicTypes ChartOfAccounts ChartOfCalculationTypes " +
		"ExchangePlan BusinessProcess Task DataProcessor Report"),
	"RecordSetModule.bsl": words("InformationRegister AccumulationRegister AccountingRegister CalculationRegister " +
		"Sequence"),
	"ValueManagerModule.bsl": words("Constant"),
}

// draftUnread – файлы черновика, которые загрузка 1С пропускает молча (проба 87: M07, форма не из ChildObjects объекта):
// объект вне состава Configuration.xml конфигурации или расширения и его файлы; файлы формы, которой нет среди форм
// объекта (<Form> в ChildObjects его XML); модуль объекта, набора записей или менеджера значения у вида, у которого
// такого модуля нет (objModules); реквизит с uuid того, что выше в XML объекта (xmlDupUUIDs). Конфигурация
// загрузится, но без них – объекта, формы, модуля или реквизита в базе не будет.
// Пункты – по объекту и форме; skip – эти файлы черновика (разделам о модулях и XML их не судить). Модули расширения
// вне состава – раздел перехватов (draftHooks); XML объекта не прочитать – форму не судим. Ещё – событие прочитанной
// формы с русским именем: 1С его не загружает («event ... has not been loaded as it is not an event of this item»,
// проба 87c), исполнитель зовёт события тоже по английскому имени – обработчик молчит у обоих. Права роли, которые
// 1С пропустит (xmlRightsUnread), элементы формы вида, которого нет (formItemsUnread), и ссылки табличного документа
// за пределами его списков (mxlRefsUnread) – новые против before (nil – все).
func draftUnread(before, after *source.Repo, drafts map[string]string) (items []string, skip map[string]bool,
	err error) {
	tags := map[string]string{} // папка → вид (Catalogs → Catalog)
	for k, d := range source.ExtDirs.All() {
		tags[d] = k
	}
	skip = map[string]bool{}
	judged := map[string]bool{} // объект или форма → 1С не читает
	for _, p := range slices.Sorted(maps.Keys(drafts)) {
		rel, base, _ := draftXMLFile(after, p)
		parts := strings.Split(rel, "/")
		if len(parts) < 2 || rel == "" {
			continue
		}
		ext := strings.TrimPrefix(base, after.ExtRoot+"/")
		in, err := after.InComposition(rel, ext)
		if err != nil {
			return nil, nil, err
		}
		top := strings.TrimSuffix(parts[1], ".xml")
		var k, item string
		switch {
		case !in && !(base != "" && strings.HasSuffix(p, ".bsl")):
			where := " в составе Configuration.xml"
			if base != "" {
				where = " в составе расширения " + ext
			}
			k = parts[0] + "/" + top
			item = k + ": объекта нет" + where + " – 1С его файлы не читает (добавь <" + tags[parts[0]] + ">" + top +
				"</" + tags[parts[0]] + "> в ChildObjects)"
		case in && len(parts) == 4 && parts[2] == "Ext" && objModules[parts[3]] != nil && tags[parts[0]] != "" &&
			!objModules[parts[3]][tags[parts[0]]]:
			k = rel
			item = k + ": у вида " + tags[parts[0]] + " нет модуля " + strings.TrimSuffix(parts[3], ".bsl") +
				" – 1С файл не читает, его код не выполнится (модуль объекта – у справочника, документа, плана видов " +
				"характеристик, счетов, видов расчёта и обмена, бизнес-процесса, задачи, обработки и отчёта, модуль " +
				"набора записей – у регистра и последовательности, менеджера значения – у константы)"
		case in && len(parts) > 4 && parts[2] == "Forms" && parts[0] != "CommonForms":
			k = strings.Join(parts[:4], "/")
			if _, done := judged[k]; !done {
				x, ok, err := after.ReadBytes(parts[0]+"/"+parts[1]+".xml", base)
				if err != nil {
					return nil, nil, err
				}
				if !ok || strings.Contains(string(x), "<Form>"+parts[3]+"</Form>") {
					judged[k] = false
				}
			}
			item = k + ": формы нет в ChildObjects " + parts[0] + "/" + parts[1] + ".xml – 1С её файлы не читает " +
				"(добавь <Form>" + parts[3] + "</Form>)"
		default:
			continue
		}
		unread, done := judged[k]
		if !done {
			unread, judged[k] = true, true
			items = append(items, item)
		}
		skip[p] = unread
	}
	for p, s := range skip {
		if !s {
			delete(skip, p)
		}
	}
	for _, p := range slices.Sorted(maps.Keys(drafts)) { // повтор uuid в XML объекта (проба 96, U01)
		rel, _, _ := draftXMLFile(after, p)
		if strings.Count(rel, "/") == 1 && strings.HasSuffix(rel, ".xml") && !skip[p] {
			items = append(items, xmlDupUUIDs(rel, drafts[p])...)
		}
	}
	for _, p := range slices.Sorted(maps.Keys(drafts)) { // права прочитанных ролей (проба 99)
		rel, base, _ := draftXMLFile(after, p)
		if parts := strings.Split(rel, "/"); len(parts) == 4 && parts[0] == "Roles" && parts[3] == "Rights.xml" &&
			!skip[p] {
			var was []byte
			if before != nil {
				if was, _, err = before.ReadBytes(rel, base); err != nil {
					return nil, nil, err
				}
			}
			es, err := xmlRightsUnread(after, p, drafts[p], string(was), base == "")
			if err != nil {
				return nil, nil, err
			}
			items = append(items, es...)
		}
	}
	for _, p := range slices.Sorted(maps.Keys(drafts)) { // ссылки табличных документов (проба 102)
		if strings.HasSuffix(p, "/Ext/Template.xml") && !skip[p] {
			es := mxlRefsUnread(p, drafts[p])
			if rel, base, _ := draftXMLFile(after, p); len(es) > 0 && before != nil {
				was, _, err := before.ReadBytes(rel, base)
				if err != nil {
					return nil, nil, err
				}
				old := mxlRefsUnread(p, string(was))
				es = slices.DeleteFunc(es, func(e string) bool { return slices.Contains(old, e) })
			}
			items = append(items, es...)
		}
	}
	for _, p := range slices.Sorted(maps.Keys(drafts)) { // события и элементы прочитанных форм
		if strings.HasSuffix(p, "/Ext/Form.xml") && !skip[p] {
			es := formItemsUnread(p, drafts[p])
			if rel, base, _ := draftXMLFile(after, p); len(es) > 0 && before != nil {
				was, _, err := before.ReadBytes(rel, base)
				if err != nil {
					return nil, nil, err
				}
				old := formItemsUnread(p, string(was))
				es = slices.DeleteFunc(es, func(e string) bool { return slices.Contains(old, e) })
			}
			items = append(items, es...)
			for _, g := range draftEventRe.FindIter(drafts[p]) {
				if cyrillic(g.Group(1)) {
					items = append(items, p+": событие «"+g.Group(1)+"» (обработчик "+py.Strip(g.Group(2))+") – 1С его "+
						"не загрузит, обработчик не вызовется: имя события в Form.xml – по-английски (OnOpen, "+
						"OnCreateAtServer, OnChange, BeforeWrite ...)")
				}
			}
		}
	}
	return items, skip, nil
}

var draftUUIDRe = pyre.MustCompile(`<(\w+) uuid="([^"]+)">\s*<Properties>\s*<Name>\s*([^<]*?)\s*</Name>`, 0)

// xmlDupUUIDs – реквизиты, табличные части, колонки, измерения, ресурсы и команды XML объекта x (rel – путь от корня
// выгрузки) с uuid того, что выше в файле: 1С загружает только первый, второго в базе нет – форма с его путём не
// загрузится, код с ним упадёт (проба 96, U01: «invalid data path» в форме, конфигурация без реквизита).
func xmlDupUUIDs(rel, x string) []string {
	var out []string
	first := map[string]string{} // uuid → «тег имя» первого
	for _, g := range draftUUIDRe.FindIter(x) {
		id, what := py.Lower(g.Group(2)), g.Group(1)+" "+g.Group(3)
		if was, ok := first[id]; ok {
			out = append(out, rel+": "+what+" с uuid "+id+", как у "+was+" выше, – 1С прочитает только первый, "+
				"второго в базе не будет (дай ему свой uuid)")
			continue
		}
		first[id] = what
	}
	return out
}

// withUnread – раздел о файлах черновика, которые 1С не прочитает (draftUnread), – перед первым разделом отчёта.
func withUnread(text string, items []string) string {
	if len(items) == 0 {
		return text
	}
	section := "## Что 1С не прочитает – " + strconv.Itoa(len(items)) + "\n" +
		"Загрузка конфигурации из файлов (1С 8.3.27) это пропустит молча: конфигурация загрузится без этих файлов – " +
		"объекта или формы в базе не будет, код, который к ним обращается, упадёт («Поле объекта не обнаружено») или не " +
		"скомпилируется; событие формы не загрузится – его обработчик не вызовется; модуля, которого у вида нет, в " +
		"базе не будет – его код не выполнится; из реквизитов с одним uuid 1С читает первый; элемента формы " +
		"вида, которого нет, в базе не будет вместе с вложенными (поле – InputField, надпись – LabelDecoration ...); " +
		"право роли с " +
		"именем не из платформы и права на объект вне состава 1С пропустит – роль их не даст; ссылку табличного " +
		"документа на формат, шрифт, линию, картинку или набор колонок, которых в макете нет, 1С заменит другой " +
		"(форматы – <format> с 1, шрифты <font> и линии <line> – с 0, картинка – index из <picture> плюс 1, " +
		"columnsID – id из <columns>). Объект – строкой в " +
		"ChildObjects Configuration.xml (конфигурации или расширения), форма – <Form>Имя</Form> в ChildObjects XML " +
		"своего объекта.\n- " +
		strings.Join(items, "\n- ") + "\n\n"
	if i := strings.Index(text, "\n## "); i >= 0 {
		return text[:i+1] + section + text[i+1:]
	}
	return text + "\n\n" + section
}

// withXML – раздел об XML черновика, который 1С не загрузит (draftXML), – перед первым разделом отчёта.
func withXML(text string, items []string) string {
	if len(items) == 0 {
		return text
	}
	section := "## Что 1С не загрузит – " + strconv.Itoa(len(items)) + "\n" +
		"Загрузка конфигурации из файлов (1С 8.3.27) остановится на XML черновика: конфигурация не загрузится целиком, " +
		"ни один её модуль не проверится. Error converting XDTO data (Value: ...) в правах роли – значение права " +
		"не true и не false; Error transforming XML data и Error converting XDTO data («значение» – только true или " +
		"false, нужно число) – свойство формы или объекта не своего типа: булево пиши true или false, число – " +
		"цифрами; Wrong enumeration value и Different property and XDTO data item – значение перечисления не из " +
		"набора свойства (в скобках – какие можно). XML parsing error – файл не разбирается как XML (в скобках – " +
		"что и где: строка и столбец): «&» и «<» в тексте пиши &amp; и &lt;, каждый тег закрой тем же именем, " +
		"префикс (xr:, v8: ...) объяви через xmlns в корне, атрибут не повторяй; сущностей HTML (&nbsp; ...) в XML " +
		"нет – только &amp; " +
		"&lt; &gt; &quot; &apos; и числовые (&#160;). Unknown type name – тип реквизита формы или объекта, " +
		"которого 1С не знает: " +
		"объекта нет в составе конфигурации, вид или имя типа по-русски, имя xs: не из XML Schema; имя объекта пиши как в " +
		"составе, вид – CatalogRef, DocumentRef, EnumRef и так далее, простые типы – xs:string, xs:decimal, xs:boolean, " +
		"xs:dateTime. invalid data path – путь к данным поля, которого нет: реквизита формы (добавь его в Attributes " +
		"Form.xml), реквизита или табличной части объекта (добавь в XML объекта), колонки табличной части, элемента " +
		"в Items. Invalid attribute name – реквизит объекта с именем стандартного реквизита (Код, Наименование, Ссылка, " +
		"Родитель, Владелец, Номер, Дата, Проведен, Период, Регистратор ... – по-русски и по-английски), колонка " +
		"табличной части справочника или документа НомерСтроки или Ссылка; Duplicate metadata object name и The same name for attribute and " +
		"tabular section – два реквизита (табличные части, колонки одной табличной части) с одним именем без учёта " +
		"регистра; does not match simple type NCName – имя с цифры в начале, с пробелом или знаком (можно буквы, " +
		"цифры, «_»); Indexing is not available for the specified type – индексирование у строки неограниченной " +
		"длины (Length 0); Attempt to include TEXT, NTEXT, IMAGE or ROWVERSION type field in index – строка " +
		"неограниченной длины в измерении регистра, Length descriptor too large – строка длиннее 1024 (обе 1С " +
		"загрузит, но базу не обновит: задай длину до 1024); Register records list contains references to objects " +
		"that cannot act as register records – движения документа в регистр сведений с WriteMode Independent (нужен " +
		"RecorderSubordinate); type generated by the InternalInfo object contains a value that is not unique – " +
		"TypeId или ValueId в InternalInfo – как у другого объекта (копия XML: задай всем TypeId и ValueId новые " +
		"uuid); Duplicate metadata object name (uuid объекта) – uuid объекта – как у другого (задай новый); Object " +
		"file not found – объект в составе Configuration.xml без своего файла " +
		"«Папка/Имя.xml» " +
		"(добавь файл или убери строку из состава). Unknown metadata object – ссылка на объект, которого нет в составе " +
		"(состав подсистемы, движения документа, базовые виды расчёта ...); Link to unknown method – обработчик " +
		"подписки на событие или метод регламентного задания в общем модуле, которого нет; Link to unknown predefined " +
		"object – значение перечисления или предопределённый элемент, которого нет (значение заполнения, параметры " +
		"выбора ...); Event name required – событие подписки по-русски (пиши BeforeWrite, OnWrite, Posting ...), с " +
		"опечаткой или которого нет ни у одного вида источника: Posting и UndoPosting – у DocumentObject, " +
		"OnSetNewNumber – у документа, бизнес-процесса и задачи, OnSetNewCode – у справочника и планов, " +
		"BeforeDelete и OnCopy – у объектов, BeforeWrite, OnWrite, Filling, FillCheckProcessing – у объектов, " +
		"наборов записей и ConstantValueManager, FormGetProcessing, ChoiceDataGetProcessing, " +
		"PresentationGetProcessing – у менеджеров (CatalogManager ...); " +
		"invalid main table specified for the dynamic list – основной таблицы динамического списка нет в составе; путь " +
		"«Список.Поле» динамического списка – поле, которого в списке нет: без своего запроса (ManualQuery false) – " +
		"реквизит основной таблицы, со своим – только поле запроса (псевдоним после КАК), поля таблицы вне запроса " +
		"недоступны; запрос с ошибкой или с полем, которого нет у таблицы, делает недоступными все пути списка. " +
		"Ссылка текстом на то, чего нет: форма или макет объекта (основная форма, форма выбора, основная схема " +
		"отчёта), нумератор и функциональная опция реквизита формы – Unknown metadata object; реквизит в вводе по " +
		"строке – Link to unknown field or field does not exist, в связях параметров выбора и связи по типу – Wrong " +
		"field path; Unknown command category – группа команды не стандартная (FormCommandBarImportant, " +
		"FormNavigationPanelGoTo, NavigationPanelOrdinary, ActionsPanelTools ...) и не CommandGroup.Имя из состава; " +
		"Invalid picture name – общей картинки нет в составе, стандартная – по-русски (имена StdPicture – латиницей); " +
		"Invalid name of form item command – команда кнопки или командного интерфейса формы, которой нет: " +
		"Form.Command.Имя – в Commands формы, команда объекта – в его XML, общая – в составе. Командный интерфейс " +
		"подсистемы и конфигурации (Ext/CommandInterface.xml): Unknown command – команда видимости, размещения или " +
		"порядка, которой нет; Unknown command group – группа не стандартная и не CommandGroup.Имя из состава; XDTO " +
		"exception, Subsystem – в порядке подсистем подсистема, которой нет (Subsystem.Имя.Subsystem.Имя). " +
		"Predefined item name is not unique – два предопределённых с одним именем в Ext/Predefined.xml (и " +
		"вложенный с именем родителя); XDTO exception, Metadata – в составе плана обмена (Ext/Content.xml) объект, " +
		"которого нет; место хранения и состав функциональной опции с объектом, реквизитом или колонкой, которых " +
		"нет, – Unknown metadata object; Wrong field path в форме – путь связи параметров выбора поля, которого нет. " +
		"Стандартные имена реквизитов есть и у плана обмена (Код, Наименование, НомерОтправленного, ЭтотУзел ...), " +
		"планов видов характеристик (ТипЗначения, Родитель ...), счетов (Вид, Забалансовый ...) и видов расчёта; у " +
		"колонки табличной части обработки – НомерСтроки; Duplicate metadata object name – и у значений " +
		"перечисления. Макет (Templates/Имя/Ext/Template.xml) 1С читает по схеме XDTO его вида: PropertyStart – тег, " +
		"которого у этого элемента схемы компоновки или табличного документа нет (в скобках – путь и какие есть), " +
		"Missing mapping for type – xsi:type, которого нет, Mapping lexical value – значение не из перечисления; " +
		"содержимое должно быть того вида, что TemplateType в описании макета (SpreadsheetDocument – табличный " +
		"документ, DataCompositionSchema – схема компоновки): новый макет копируй с рабочего макета конфигурации и " +
		"меняй значения, а не пиши теги по памяти. " +
		"Пункт по форме, которой нет в черновике, – её путь или команду сломала правка XML объекта " +
		"(реквизит, табличная часть, команда удалены или переименованы): верни имя или поправь форму в черновике.\n- " +
		strings.Join(items, "\n- ") + "\n\n"
	if i := strings.Index(text, "\n## "); i >= 0 {
		return text[:i+1] + section + text[i+1:]
	}
	return text + "\n\n" + section
}
