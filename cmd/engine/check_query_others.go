// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Модули вне правки, которые ломает правка метаданных: запросы и обращения к реквизиту,
// значению, предопределённому элементу, которых после правки нет.
package main

import (
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// qColls – вид метаданных → менеджер глобального контекста, через который к объекту обращается код («Справочники.Имя»).
var qColls = map[string]string{"Catalog": "Справочники", "Document": "Документы", "Enum": "Перечисления",
	"ChartOfCharacteristicTypes": "ПланыВидовХарактеристик", "ChartOfAccounts": "ПланыСчетов",
	"ChartOfCalculationTypes": "ПланыВидовРасчета", "InformationRegister": "РегистрыСведений",
	"AccumulationRegister": "РегистрыНакопления", "AccountingRegister": "РегистрыБухгалтерии",
	"CalculationRegister": "РегистрыРасчета", "BusinessProcess": "БизнесПроцессы", "Task": "Задачи",
	"ExchangePlan": "ПланыОбмена", "DataProcessor": "Обработки", "Report": "Отчеты", "DocumentJournal": "ЖурналыДокументов"}

// qXMLName – имя в XML объекта (реквизит, табличная часть и её колонка, измерение, ресурс, значение перечисления,
// форма – «<Form>» выгрузки конфигуратора, у EDT – «<name>» в «<forms>») и в его Predefined.xml (предопределённый
// элемент).
var qXMLName = pyre.MustCompile(`<(?:Name|Form)>([^<]+)</(?:Name|Form)>`, pyre.I)

// qOthersCap – модулей, где есть и объект, и убранное имя, больше – этот объект без проверки: читать каждый ради
// одной правки дорого; qGoneCap – убранных имён у объекта больше (объект переделан целиком) – тоже.
const (
	qOthersCap = 400
	qGoneCap   = 30
)

// qOthersMark – пометка пункта о модуле вне правки (draftOthers): notStale его не снимает – убранное имя известно из
// диффа, а не из метаданных ветки.
const qOthersMark = " (модуль вне правки)"

// draftOthers – модули вне правки, которые читают объект, чьи метаданные правка изменила, а имя, которое правка из них
// убрала (реквизит переименовали в «УдалитьИмя», значение перечисления или форму удалили), осталось в модуле: ошибки
// запросов, имён форм строкой (moduleErrs) и обращений через менеджеры (refErrs) того же текста, которых по метаданным
// до правки не было. Текст
// модуля правка не меняла – 1С компилирует его, как раньше, а падает он при выполнении. Убранное – из XML объекта и его
// Predefined.xml в черновике (xmlGone) и из gone (метаданные ветки клиента, которые прогон не применяет: ca уже без
// них – qConf.without). Модули находит поиск по коду: имя таблицы в запросе («Справочник.Имя») или менеджер в коде
// («Справочники.Имя») и убранное имя в том же модуле; поиск не ответил или выдал неполное – этот объект без проверки.
func draftOthers(before, after *source.Repo, drafts map[string]string, gone map[string][]string, cb, ca qConf) []string {
	tags := map[string]string{} // папка выгрузки → вид метаданных
	for tag, dir := range source.TypeDirs.All() {
		tags[dir] = tag
	}
	ru := map[string]string{} // вид метаданных → имя таблицы в запросе
	for name, tag := range source.RuTypes.All() {
		ru[tag] = name
	}
	leaf := path.Base(before.Root) // поиск отдаёт пути от папки над корнем выгрузки: «cf/...»
	names := map[string]bool{}     // имена, которые правка убрала
	mods := map[string]bool{}      // модуль вне правки → искать ли в нём обращения через менеджеры
	// consider – модули, где есть и объект tag.name (таблица запроса, менеджер), и убранное имя
	consider := func(tag, name string, removed []string) {
		if ru[tag] == "" || len(removed) == 0 || len(removed) > qGoneCap {
			return
		}
		coll := qColls[tag] + "." + name
		found := map[string]bool{} // модуль → есть ли менеджер (искать обращения через него)
		named := map[string]bool{}
		for _, term := range append([]string{ru[tag] + "." + name, coll}, removed...) {
			ms, err := before.SearchAll(term, leaf+"/**/*.bsl")
			if err != nil {
				return
			}
			for _, m := range ms {
				fp, _ := m.Get("file_path")
				s, _ := fp.(string)
				if line, has := m.Get("text"); has && !qMentions(canon.PyStr(line), term) {
					continue
				}
				r, in := strings.CutPrefix(s, leaf+"/")
				if _, own := drafts[after.Root+"/"+r]; !in || r == "" || own {
					continue
				}
				if slices.Contains(removed, term) {
					named[r] = true
				} else {
					found[r] = found[r] || term == coll
				}
			}
		}
		maps.DeleteFunc(found, func(r string, _ bool) bool { return !named[r] })
		if len(found) > qOthersCap {
			return
		}
		for _, n := range removed {
			names[n] = true
		}
		for r, code := range found {
			mods[r] = mods[r] || code
		}
	}
	for _, p := range slices.Sorted(maps.Keys(drafts)) {
		rel, ok := strings.CutPrefix(p, after.Root+"/")
		if !ok {
			continue
		}
		parts := strings.Split(rel, "/")
		var tag, name string
		switch {
		case len(parts) == 2 && strings.HasSuffix(parts[1], ".xml"):
			tag, name = tags[parts[0]], strings.TrimSuffix(parts[1], ".xml")
		case len(parts) == 4 && parts[2] == "Ext" && parts[3] == "Predefined.xml":
			tag, name = tags[parts[0]], parts[1]
		}
		if tag == "" {
			continue
		}
		if old, has, err := before.Read(rel, before.Root); err == nil && has {
			consider(tag, name, xmlGone(old, drafts[p], name))
		}
	}
	for _, k := range slices.Sorted(maps.Keys(gone)) {
		if tag, name, ok := strings.Cut(k, "."); ok {
			consider(tag, name, gone[k])
		}
	}
	if len(mods) == 0 {
		return nil
	}
	rels := slices.Sorted(maps.Keys(mods))
	texts, _ := source.Pmap(rels, func(rel string) (string, error) {
		t, _, err := before.Read(rel, before.Root)
		if err != nil { // модуль не прочитан (не в UTF-8) – без проверки, как и его компиляция
			return "", nil
		}
		return strings.TrimPrefix(t, "\ufeff"), nil
	})
	var out []string
	for i, rel := range rels {
		if i >= len(texts) || texts[i] == "" {
			continue
		}
		olds, news := moduleErrs(texts[i], cb), moduleErrs(texts[i], ca)
		m, ok := draftModuleOf(rel)
		s := qSelf{}
		if ok {
			s = m.self(after)
		}
		olds, news = append(olds, moduleSelfErrs(texts[i], cb, s)...), append(news, moduleSelfErrs(texts[i], ca, s)...)
		own := m.tplOwner()
		olds, news = append(olds, moduleTemplateErrs(texts[i], cb, own)...), append(news, moduleTemplateErrs(texts[i], ca, own)...)
		if ok && mods[rel] {
			if refs, err := m.refs(after, nil); err == nil {
				olds, news = append(olds, refErrs(refs, cb)...), append(news, refErrs(refs, ca)...)
			}
		}
		was := map[string]int{}
		for _, e := range olds {
			was[e.text]++
		}
		for _, e := range news {
			if was[e.text] > 0 {
				was[e.text]--
				continue
			}
			if qGoneIn(e.text, names) {
				out = append(out, after.Root+"/"+rel+":"+strconv.Itoa(e.line)+": "+e.text+qOthersMark)
			}
		}
	}
	return out
}

// xmlGone – имена (<Name> выгрузки конфигуратора, <name> EDT), которые есть в тексте метаданных объекта name до
// правки (was) и которых нет после (now): реквизит, табличная часть и колонка, значение, предопределённый элемент.
func xmlGone(was, now, name string) []string {
	have := map[string]bool{}
	for _, n := range qXMLName.FindAll(now) {
		have[n] = true
	}
	var out []string
	for _, n := range qXMLName.FindAll(was) {
		if !have[n] && n != name && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// without – конфигурация c без имён, которые убрала правка ветки, чьи метаданные (.mdo) прогон не применяет: gone –
// «Catalog.Имя» → убранные имена. Реквизиты, табличные части и колонки (names), значения и предопределённые
// (predef), реквизиты, измерения и ресурсы в метаданных (metas: поля регистров в запросе и у записей наборов в коде).
func (c qConf) without(gone map[string][]string) qConf {
	if len(gone) == 0 {
		return c
	}
	drop := map[[2]string]map[string]bool{}
	for k, ns := range gone {
		if tag, name, ok := strings.Cut(k, "."); ok {
			d := map[string]bool{}
			for _, n := range ns {
				d[py.Lower(n)] = true
			}
			drop[[2]string{tag, py.Lower(name)}] = d
		}
	}
	out := c
	out.names = func(tag, name string) (*py.Dict[string, bool], map[string]bool, map[string]map[string]bool) {
		own, props, tabs := c.names(tag, name)
		d := drop[[2]string{tag, py.Lower(name)}]
		if d == nil || own == nil {
			return own, props, tabs
		}
		left := py.NewDict[string, bool]()
		for n, v := range own.All() {
			if !d[py.Lower(n)] {
				left.Set(n, v)
			}
		}
		cut := map[string]map[string]bool{}
		for t, cols := range tabs {
			if d[t] {
				continue
			}
			cut[t] = map[string]bool{}
			for col := range cols {
				if !d[col] {
					cut[t][col] = true
				}
			}
		}
		return left, props, cut
	}
	if c.metas != nil { // поля регистров – для записей наборов в коде (regErrs)
		out.metas = func(tag, name string) (*meta.Meta, *py.Dict[string, string]) {
			md, common := c.metas(tag, name)
			d := drop[[2]string{tag, py.Lower(name)}]
			if d == nil || md == nil || md.Attrs == nil {
				return md, common
			}
			cut := *md
			cut.Attrs = py.NewDict[string, *meta.Attr]()
			for n, a := range md.Attrs.All() {
				if !d[py.Lower(n)] {
					cut.Attrs.Set(n, a)
				}
			}
			return &cut, common
		}
	}
	out.predef = func(tag, name string) map[string]bool {
		vs := c.predef(tag, name)
		d := drop[[2]string{tag, py.Lower(name)}]
		if d == nil || vs == nil {
			return vs
		}
		left := map[string]bool{}
		for v := range vs {
			if !d[v] {
				left[v] = true
			}
		}
		return left
	}
	return out
}

// qMentions – строка text называет объект term целиком, а не начало другого имени («Справочник.Объекты» – не
// «Справочник.ОбъектыСтроительства»).
func qMentions(text, term string) bool {
	for i := strings.Index(text, term); i >= 0; {
		if r, _ := utf8.DecodeRuneInString(text[i+len(term):]); i+len(term) == len(text) || !py.IsWord(r) {
			return true
		}
		j := strings.Index(text[i+1:], term)
		if j < 0 {
			return false
		}
		i += 1 + j
	}
	return false
}

// qGoneIn – ошибка text – о последнем звене «...Имя», которое правка убрала.
func qGoneIn(text string, gone map[string]bool) bool {
	for _, part := range strings.Split(text, "«")[1:] {
		if in, _, ok := strings.Cut(part, "»"); ok && gone[in[strings.LastIndexByte(in, '.')+1:]] {
			return true
		}
	}
	return false
}
