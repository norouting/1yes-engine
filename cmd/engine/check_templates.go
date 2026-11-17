// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Макет строкой, которого нет у объекта или среди общих макетов.
// ПолучитьМакет("Имя") модуля объекта и менеджера (и «Документы.Х.ПолучитьМакет("Имя")»), ПолучитьОбщийМакет("Имя") 1С
// компилирует, а макет по имени ищет только при вызове: имени нет – «Ошибка при вызове метода контекста
// (ПолучитьМакет): Неверное значение параметра (номер параметра '1')» (проба 8.3.27, 12.11). Путь печатной формы БСП
// («УправлениеПечатью.МакетПечатнойФормы("Документ.Х.Имя")») – исключение библиотеки «Макет ... не существует». Макет
// переименовали или убрали, процедуру печати скопировали из другого объекта – печать падает.
package main

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	// qTplOwn – свой макет: «ПолучитьМакет(» и «ЭтотОбъект.ПолучитьМакет(» перед литералом
	qTplOwn = pyre.MustCompile(`(?<![\w.])(?:(?:ЭтотОбъект|ThisObject)\s*\.\s*)?(?:ПолучитьМакет|GetTemplate)\s*\(\s*$`,
		pyre.I)
	// qTplMgr – макет объекта через менеджер: «Документы.Имя.ПолучитьМакет(» (коллекция – группа 1, имя – 2)
	qTplMgr = pyre.MustCompile(`(?<![\w.])(\w+)\s*\.\s*(\w+)\s*\.\s*(?:ПолучитьМакет|GetTemplate)\s*\(\s*$`, pyre.I)
	// qTplCommon – общий макет
	qTplCommon = pyre.MustCompile(`(?<![\w.])(?:ПолучитьОбщийМакет|GetCommonTemplate)\s*\(\s*$`, pyre.I)
	// qTplPrint – путь печатной формы БСП
	qTplPrint = pyre.MustCompile(`(?<![\w.])(?:УправлениеПечатью|PrintManagement)\s*\.\s*`+
		`(?:МакетПечатнойФормы|PrintFormTemplate)\s*\(\s*$`, pyre.I)
	// qTplKinds – виды объектов с макетами
	qTplKinds = words("Catalog Document Enum DataProcessor Report InformationRegister AccumulationRegister " +
		"AccountingRegister CalculationRegister ChartOfCharacteristicTypes ChartOfAccounts ChartOfCalculationTypes " +
		"ExchangePlan BusinessProcess Task DocumentJournal")
	// qTplNoArg – текст ошибки платформы
	qTplNoArg = "Неверное значение параметра (номер параметра '1')"
)

// moduleTemplateErrs – имена макетов строкой модуля text, которых нет: ПолучитьМакет("Имя") модуля объекта или
// менеджера own (вид и имя; "" – модуль не объекта) – у own, «Менеджер.Объект.ПолучитьМакет("Имя")» – у объекта,
// ПолучитьОбщийМакет("Имя") – среди общих макетов (c.tpls), путь БСП «Вид.Объект.Имя» и «ОбщийМакет.Имя» – так же, с
// суффиксом языка («Имя_ru» – есть). Макеты объекта – из метаданных с расширениями (c.metas). Не судим: склейку
// (аргумент – весь литерал), имя, которое процедура проверяет литералом («Метаданные().Макеты.Найти("Имя")»),
// объект, которого нет (скажет обращение к нему) или метаданные которого не прочитались, вызов внутри Попытка (код
// так проверяет, есть ли макет: «Попытка М = ПолучитьОбщийМакет("Имя"); Исключение ...»). Одно имя – одна строка.
func moduleTemplateErrs(text string, c qConf, own [2]string) []qErr {
	if c.metas == nil || !strings.Contains(text, "акет") && !strings.Contains(text, "emplate") {
		return nil
	}
	lits, code := moduleScan(text)
	tries := qTryLines(code)
	var out []qErr
	seen := map[string]bool{}
	add := func(line int, key, msg string) {
		if !seen[key] {
			seen[key] = true
			out = append(out, qErr{line, msg})
		}
	}
	// guarded – имя проверяет литералом процедура со строкой line
	guarded := func(line int, name string) bool {
		a, b := line-1, line-1
		for a > 0 && qProcHead.Search(code[a]) == nil {
			a--
		}
		for b < len(code)-1 && qProcEnd.Search(code[b]) == nil {
			b++
		}
		return qGuards(lits, a, b)[py.Lower(name)]
	}
	// has – у объекта kind name есть макет tpl (lang – и с суффиксом языка); ok=false – не знаем
	has := func(kind, name, tpl string, lang bool) (bool, bool) {
		if !qTplKinds[kind] {
			return false, false
		}
		md, _ := c.metas(kind, name)
		if md == nil {
			return false, false
		}
		low := py.Lower(tpl)
		return slices.ContainsFunc(md.Templates, func(t string) bool {
			t = py.Lower(t)
			return t == low || lang && strings.HasPrefix(t, low+"_")
		}), true
	}
	for _, l := range lits {
		next := strings.TrimLeft(code[l.end][l.col:], " \t")
		closed := strings.HasPrefix(next, ")")
		name := l.text
		if name == "" || strings.ContainsAny(name, " \t\"") || tries[l.line-1] {
			continue
		}
		switch {
		case closed && qTplCommon.Search(l.pre) != nil:
			if c.tpls != nil && !c.tpls(name) && !guarded(l.line, name) {
				add(l.line, "общий."+py.Lower(name), "Ошибка при вызове метода контекста (ПолучитьОбщийМакет): общего макета «"+
					name+"» нет ни в конфигурации, ни в расширениях – «"+qTplNoArg+"»")
			}
		case closed && qTplMgr.Search(l.pre) != nil:
			m := qTplMgr.Search(l.pre)
			kind, _ := base.MetaColl.Get(py.Lower(m.Group(1)))
			obj, ok := c.table(kind, m.Group(2))
			if kind == "" || !ok {
				continue
			}
			if there, known := has(kind, obj, name, false); known && !there && !guarded(l.line, name) {
				add(l.line, kind+"."+py.Lower(obj)+"."+py.Lower(name), "Ошибка при вызове метода контекста (ПолучитьМакет): у "+
					qTplOf(kind)+" «"+obj+"» нет макета «"+name+"» – «"+qTplNoArg+"»")
			}
		case closed && own[0] != "" && qTplOwn.Search(l.pre) != nil:
			if there, known := has(own[0], own[1], name, false); known && !there && !guarded(l.line, name) {
				add(l.line, own[0]+"."+py.Lower(own[1])+"."+py.Lower(name), "Ошибка при вызове метода контекста (ПолучитьМакет): у "+
					qTplOf(own[0])+" «"+own[1]+"» нет макета «"+name+"» – «"+qTplNoArg+"»")
			}
		case (closed || strings.HasPrefix(next, ",")) && qTplPrint.Search(l.pre) != nil:
			segs := strings.Split(name, ".")
			head := py.Lower(segs[0])
			msg := "Исключение «Макет \"" + name + "\" не существует. Операция прервана.» (УправлениеПечатью.МакетПечатнойФормы): "
			switch {
			case len(segs) == 2 && (head == "общиймакет" || head == "commontemplate"):
				tpl := segs[1]
				if c.tpls != nil && !c.tpls(tpl) && !qTplCommonLang(c, tpl) && !guarded(l.line, tpl) {
					add(l.line, "общий."+py.Lower(tpl), msg+"общего макета «"+tpl+"» нет ни в конфигурации, ни в расширениях")
				}
			case len(segs) == 3:
				kind := dcs.SrcKind(head)
				if kind == "" {
					kind = qTypeKinds[head]
				}
				obj, ok := c.table(kind, segs[1])
				if kind == "" || !ok || slices.Contains(segs, "") {
					continue
				}
				if there, known := has(kind, obj, segs[2], true); known && !there && !guarded(l.line, segs[2]) {
					add(l.line, kind+"."+py.Lower(obj)+"."+py.Lower(segs[2]), msg+"у "+qTplOf(kind)+" «"+obj+
						"» нет макета «"+segs[2]+"»")
				}
			}
		}
	}
	return out
}

// qTplCommonLang – общий макет name есть с суффиксом языка («Имя_ru»): путь БСП ищет и его.
func qTplCommonLang(c qConf, name string) bool {
	return c.tplsLang != nil && c.tplsLang(name)
}

// qTplOf – чей макет в тексте ошибки
func qTplOf(kind string) string {
	if of := qObjOf[kind]; of != "" {
		return of
	}
	return map[string]string{"Enum": "перечисления", "InformationRegister": "регистра сведений",
		"AccumulationRegister": "регистра накопления", "AccountingRegister": "регистра бухгалтерии",
		"CalculationRegister": "регистра расчёта", "DocumentJournal": "журнала документов"}[kind]
}

// commonTemplates – есть ли общий макет в составе конфигурации r или её расширений (состав не прочитался – есть); и
// есть ли общий макет с суффиксом языка («Имя_ru» – путь печатной формы БСП ищет и его).
func commonTemplates(r *source.Repo) (func(name string) bool, func(name string) bool) {
	has := confHas(r)
	var names []string // общие макеты конфигурации и расширений (нижний регистр); nil – не прочитали
	known := false
	lang := func(name string) bool {
		if !known {
			known = true
			names = commonTemplateNames(r)
		}
		low := py.Lower(name) + "_"
		return names == nil || slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, low) })
	}
	return func(name string) bool { return has("CommonTemplates", name) }, lang
}

// commonTemplateNames – имена общих макетов (ChildObjects Configuration.xml конфигурации и расширений) в нижнем
// регистре; не прочитать – nil.
func commonTemplateNames(r *source.Repo) []string {
	texts := []string{}
	conf, ok, err := r.Read("Configuration.xml", "")
	if err != nil || !ok {
		return nil
	}
	texts = append(texts, conf)
	ext, err := r.InExt("Configuration.xml")
	if err != nil {
		return nil
	}
	for _, e := range ext {
		texts = append(texts, e.Text)
	}
	var out []string
	for _, t := range texts {
		for _, m := range qCommonTplTag.FindIter(t) {
			out = append(out, py.Lower(py.Strip(m.Group(1))))
		}
	}
	return out
}

// qCommonTplTag – общий макет в составе (имя – группа 1)
var qCommonTplTag = pyre.MustCompile(`<CommonTemplate>([^<]*)</CommonTemplate>`, 0)

// tplOwner – чьи макеты у ПолучитьМакет("Имя") без объекта: модуль объекта и менеджера – вид и имя объекта; иначе – "".
func (m draftModule) tplOwner() [2]string {
	if (m.kind == "object" || m.kind == "manager") && qTplKinds[m.typ] {
		return [2]string{m.typ, m.name}
	}
	return [2]string{}
}

// qTryLines – строки code (с 0), где исполняется тело Попытка (до её Исключение), хоть с середины строки.
func qTryLines(code []string) map[int]bool {
	out := map[int]bool{}
	type blk struct{ try, except bool }
	var stack []blk
	active := func() bool {
		for _, b := range stack {
			if b.try && !b.except {
				return true
			}
		}
		return false
	}
	for i, ln := range code {
		in := active()
		for _, m := range qBlockWord.FindIter(ln) {
			switch {
			case m.Group(1) != "":
				w := py.Lower(m.Group(1))
				stack = append(stack, blk{try: w == "попытка" || w == "try"})
			case m.Group(2) != "":
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			case m.Group(3) != "":
				if w := py.Lower(m.Group(3)); (w == "исключение" || w == "except") && len(stack) > 0 && stack[len(stack)-1].try {
					stack[len(stack)-1].except = true
				}
			}
			in = in || active()
		}
		if in {
			out[i] = true
		}
	}
	return out
}
