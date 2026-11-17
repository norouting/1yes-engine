// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Имя объекта конфигурации, которого нет, вне менеджеров видов: константа и параметр сеанса
// через менеджер («Константы.Имя», «ПараметрыСеанса.Имя»), объекты коллекций Метаданные («Метаданные.Роли.Имя»,
// ФункциональныеОпции, ОбщиеМодули, ОбщиеМакеты, ОбщиеКартинки, Подсистемы, Константы, ПараметрыСеанса), имя строкой
// в ПолучитьФункциональнуюОпцию("Имя"), РольДоступна("Имя") и Пользователи.РолиДоступны("Имя1, Имя2"). 1С такой код
// компилирует, а имя ищет при выполнении (проба 8.3.27, 12.11): «Поле объекта не обнаружено (Имя)»,
// ПолучитьФункциональнуюОпцию – «Функциональная опция не найдена», РольДоступна – «Неверное значение параметра (номер
// параметра '1')». Объект переименовали или убрали, код скопировали из другой конфигурации – строка падает.
// ОбщегоНазначения.ОбщийМодуль("Имя") не судим: это способ БСП звать модуль, которого может не быть (библиотека общая
// у ЕРП, ЗУП, БП), условие вызова – любое («Если ОхранаТрудаДоступна() Тогда»).
package main

import (
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// qConfColl – коллекция объектов конфигурации: папка выгрузки, чего нет в тексте ошибки, менеджер ли без Метаданные
type qConfColl struct {
	dir, of string
	mgr     bool
}

var (
	qConfColls = map[string]qConfColl{
		"константы": {"Constants", "константы", true}, "constants": {"Constants", "константы", true},
		"параметрысеанса":   {"SessionParameters", "параметра сеанса", true},
		"sessionparameters": {"SessionParameters", "параметра сеанса", true},
		"роли":              {"Roles", "роли", false}, "roles": {"Roles", "роли", false},
		"функциональныеопции": {"FunctionalOptions", "функциональной опции", false},
		"functionaloptions":   {"FunctionalOptions", "функциональной опции", false},
		"общиемодули":         {"CommonModules", "общего модуля", false},
		"commonmodules":       {"CommonModules", "общего модуля", false},
		"общиемакеты":         {"CommonTemplates", "общего макета", false},
		"commontemplates":     {"CommonTemplates", "общего макета", false},
		"общиекартинки":       {"CommonPictures", "общей картинки", false},
		"commonpictures":      {"CommonPictures", "общей картинки", false},
		"подсистемы":          {"Subsystems", "подсистемы", false}, "subsystems": {"Subsystems", "подсистемы", false},
	}
	// qConfRef – «Метаданные.Коллекция.Имя» и «Менеджер.Имя» не методом (Метаданные – группа 1, коллекция – 2, имя – 3)
	qConfRef = pyre.MustCompile(`(?<![\w.])(?:(Метаданные|Metadata)\s*\.\s*)?(Константы|Constants|ПараметрыСеанса|`+
		`SessionParameters|Роли|Roles|ФункциональныеОпции|FunctionalOptions|ОбщиеМодули|CommonModules|ОбщиеМакеты|`+
		`CommonTemplates|ОбщиеКартинки|CommonPictures|Подсистемы|Subsystems)\s*\.\s*(\w+)(?![\w])(?!\s*\()`, pyre.I)
	// вызовы с именем строкой: код перед литералом
	qConfFO    = pyre.MustCompile(`(?<![\w.])(?:ПолучитьФункциональнуюОпцию|GetFunctionalOption)\s*\(\s*$`, pyre.I)
	qConfRole  = pyre.MustCompile(`(?<![\w.])(?:РольДоступна|IsInRole)\s*\(\s*$`, pyre.I)
	qConfRoles = pyre.MustCompile(`(?<![\w.])(?:Пользователи|Users)\s*\.\s*(?:РолиДоступны|RolesAvailable)\s*\(\s*$`, pyre.I)
	// qConfOwnVar – имя менеджера – своё имя процедуры (присваивание, параметр в заголовке) или переменная модуля (Перем)
	qConfOwnVar = pyre.MustCompile(`(?<![\w.])(Константы|Constants|ПараметрыСеанса|SessionParameters)\s*=(?!=)|`+
		`(?:Перем|Var|Процедура|Функция|Procedure|Function)\s[^;\n]*(?<![\w.])(Константы|Constants|ПараметрыСеанса|`+
		`SessionParameters)(?![\w])`, pyre.I)
	// qConfKey – ключ структуры («С.Вставить("Имя", Константы.Имя.Получить())») – не проверка имени
	qConfKey = pyre.MustCompile(`(?:(?<![\w])(?:Вставить|Insert)|(?<![\w.])(?:Новый|New)\s+(?:Структура|Structure|`+
		`ФиксированнаяСтруктура|FixedStructure))\s*\(\s*$`, pyre.I)
	qConfSubsys = pyre.MustCompile(`(?<![\w])(?:ПодсистемаСуществует|SubsystemExists)\s*\(`, pyre.I)
)

// moduleConfNameErrs – обращения модуля text к объекту конфигурации, которого нет ни в составе конфигурации, ни в
// составе расширений (c.conf): см. выше. Не судим: склейку (имя строкой – весь литерал), имя, которое процедура
// проверяет литералом (qGuards: «Метаданные.Роли.Найти("Имя")»), тело Попытка, процедуру с проверкой подсистемы
// (ОбщегоНазначения.ПодсистемаСуществует: библиотека зовёт объекты необязательной подсистемы) и процедуры модуля,
// которые она зовёт, процедуру с оператором Выполнить и с Перейти (запутанный код поставщика: какие ветки исполняются,
// по тексту не видно), менеджер, имя которого – переменная модуля или процедуры, имя, которое модуль держит строкой
// (проверяет сам). Одно имя – одна строка (первая).
func moduleConfNameErrs(text string, c qConf) []qErr {
	if c.conf == nil {
		return nil
	}
	lits, code := moduleScan(text)
	off := qTryLines(code) // строки, которые не судим
	type proc struct {
		a, b int
		all  string
	}
	var procs []proc
	skip := map[string]bool{} // процедуры, которые зовёт процедура с проверкой подсистемы
	for a := 0; a < len(code); a++ {
		if qProcHead.Search(code[a]) == nil {
			continue
		}
		b := a
		for b < len(code)-1 && qProcEnd.Search(code[b]) == nil {
			b++
		}
		pr := proc{a, b, strings.Join(code[a:b+1], "\n")}
		procs = append(procs, pr)
		if qConfSubsys.Search(pr.all) != nil {
			for _, m := range qCallName.FindIter(strings.Join(code[a+1:b+1], "\n")) {
				skip[py.Lower(m.Group(1))] = true
			}
		}
		a = b
	}
	guards := map[int]map[string]bool{} // строка → имена, которые её процедура проверяет литералом
	vars := map[int]map[string]bool{}   // строка → менеджеры, чьё имя у процедуры своё
	mods := map[string]bool{}           // то же у модуля (Перем)
	outer := strings.Join(code, "\n")
	for _, pr := range procs {
		h := qCallName.Search(pr.all)
		dead := h != nil && skip[py.Lower(h.Group(1))] || qConfSubsys.Search(pr.all) != nil ||
			qExecOp.Search(pr.all) != nil || qGoto.Search(pr.all) != nil
		g, own := qGuards(lits, pr.a, pr.b), map[string]bool{}
		for _, m := range qConfOwnVar.FindIter(pr.all) {
			own[py.Lower(m.Group(1)+m.Group(2))] = true
		}
		for i := pr.a; i <= pr.b; i++ {
			off[i] = off[i] || dead
			guards[i], vars[i] = g, own
		}
		outer = strings.Replace(outer, pr.all, "", 1)
	}
	for _, m := range qConfOwnVar.FindIter(outer) {
		mods[py.Lower(m.Group(1)+m.Group(2))] = true
	}
	if qGoto.Search(outer) != nil { // Перейти вне процедур: запутанный код, процедуры слиты в строки – его не судим
		for i := range code {
			if _, in := guards[i]; !in {
				off[i] = true
			}
		}
	}
	// имена строкой в модуле вне вызовов, которые судим: модуль сам проверяет, есть ли объект («ИмяКонстанты = "Имя";
	// ... Метаданные.Константы.Найти(ИмяКонстанты)» в другой функции, «РольСуществует("Имя") И РольДоступна("Имя")»,
	// «ЕстьМетаданные("ПараметрыСеанса.Имя")» – и последнее звено пути), – такое имя не судим
	named := map[string]bool{}
	for _, l := range lits {
		if qConfFO.Search(l.pre) != nil || qConfRole.Search(l.pre) != nil || qConfRoles.Search(l.pre) != nil ||
			qConfKey.Search(l.pre) != nil {
			continue
		}
		for _, part := range strings.Split(l.text, ",") {
			part = py.Lower(py.Strip(part))
			named[part], named[part[strings.LastIndexByte(part, '.')+1:]] = true, true
		}
	}
	var out []qErr
	seen := map[string]bool{}
	add := func(line int, coll qConfColl, name, msg string) {
		if k := coll.dir + "." + py.Lower(name); !seen[k] && !off[line] && !guards[line][py.Lower(name)] &&
			!c.conf(coll.dir, name) {
			seen[k] = true
			out = append(out, qErr{line + 1, msg})
		}
	}
	none := " нет ни в конфигурации, ни в расширениях"
	for i, ln := range code {
		for _, m := range qConfRef.FindIter(ln) {
			coll := qConfColls[py.Lower(m.Group(2))]
			if k := py.Lower(m.Group(2)); m.Group(1) == "" && (!coll.mgr || vars[i][k] || mods[k]) ||
				named[py.Lower(m.Group(3))] {
				continue
			}
			path := m.Group(2) + "." + m.Group(3)
			if m.Group(1) != "" {
				path = m.Group(1) + "." + path
			}
			add(i, coll, m.Group(3), "Поле объекта не обнаружено («"+path+"»): "+coll.of+" «"+m.Group(3)+"»"+none)
		}
	}
	for _, l := range lits {
		next := strings.TrimLeft(code[l.end][l.col:], " \t")
		closed, comma := strings.HasPrefix(next, ")"), strings.HasPrefix(next, ",")
		name := py.Strip(l.text)
		if name == "" || !closed && !comma || named[py.Lower(name)] {
			continue
		}
		switch one := !strings.ContainsAny(name, " \t\"."); {
		case one && qConfFO.Search(l.pre) != nil:
			add(l.line-1, qConfColls["функциональныеопции"], name, "Ошибка при вызове метода контекста "+
				"(ПолучитьФункциональнуюОпцию): функциональной опции «"+name+"»"+none+" – «Функциональная опция не найдена»")
		case one && qConfRole.Search(l.pre) != nil:
			add(l.line-1, qConfColls["роли"], name, "Ошибка при вызове метода контекста (РольДоступна): роли «"+name+"»"+
				none+" – «Неверное значение параметра (номер параметра '1')»")
		case qConfRoles.Search(l.pre) != nil:
			for _, r := range strings.Split(l.text, ",") {
				if r = py.Strip(r); r != "" && !strings.ContainsAny(r, " \t\".") && !named[py.Lower(r)] {
					add(l.line-1, qConfColls["роли"], r, "Ошибка при вызове метода контекста (РольДоступна) "+
						"(Пользователи.РолиДоступны): роли «"+r+"»"+none+" – у полноправного пользователя не проявится")
				}
			}
		}
	}
	slices.SortStableFunc(out, func(a, b qErr) int { return a.line - b.line })
	return out
}

// qConfAny – объект в ChildObjects Configuration.xml: вид – группа 1, имя – 2
var qConfAny = pyre.MustCompile(`<(\w+)>\s*([^<\s]+)\s*</\1>`, 0)

// confHas – есть ли объект name папки выгрузки dir («Roles») в составе конфигурации r или её расширений: ChildObjects
// их Configuration.xml, прочитанных через r (у копии с правкой – с правкой: кеш состава Repo.InComposition копия берёт
// у исходного); Configuration.xml не прочитался – есть.
func confHas(r *source.Repo) func(dir, name string) bool {
	var have map[[2]string]bool // nil – состав не знаем
	known := false
	return func(dir, name string) bool {
		if !known {
			known = true
			bases := []string{""}
			exts, err := r.Extensions()
			if err != nil {
				return true
			}
			for _, e := range exts {
				bases = append(bases, r.ExtRoot+"/"+e)
			}
			have = map[[2]string]bool{}
			for _, b := range bases {
				text, ok, err := r.Read("Configuration.xml", b)
				if err != nil || !ok {
					have = nil
					return true
				}
				_, rest, _ := strings.Cut(text, "<ChildObjects>")
				for _, m := range qConfAny.FindIter(rest) {
					if d, ok := source.ExtDirs.Get(m.Group(1)); ok {
						have[[2]string{py.Lower(d), py.Lower(m.Group(2))}] = true
					}
				}
			}
		}
		return have == nil || have[[2]string{py.Lower(dir), py.Lower(name)}]
	}
}

// qConfChild – объект состава конфигурации вне менеджеров видов в ChildObjects Configuration.xml: вид – группа 1, имя – 2
var qConfChild = pyre.MustCompile(`<(Constant|SessionParameter|Role|FunctionalOption|CommonModule|CommonTemplate|`+
	`CommonPicture|Subsystem)>\s*([^<\s]+)\s*</\1>`, 0)

// draftConfOthers – модули вне правки, которые зовут объект, который правка убрала из состава конфигурации или
// расширения (Configuration.xml черновика): роль, константу, функциональную опцию, общий модуль ... (moduleConfNameErrs),
// – ошибки, которых по составу до правки не было. Модули находит поиск по коду (имя объекта); поиск не ответил, убрано
// больше qGoneCap объектов или модулей с именем больше qOthersCap – этот объект без проверки.
func draftConfOthers(before, after *source.Repo, drafts map[string]string, cb, ca qConf) []string {
	leaf := path.Base(before.Root)
	names := map[string]bool{}
	mods := map[string]bool{}
	for _, p := range slices.Sorted(maps.Keys(drafts)) {
		if path.Base(p) != "Configuration.xml" {
			continue
		}
		base := ""
		if p != after.Root+"/Configuration.xml" {
			ext, ok := strings.CutPrefix(path.Dir(p), after.ExtRoot+"/")
			if !ok || strings.Contains(ext, "/") {
				continue
			}
			base = after.ExtRoot + "/" + ext
		}
		was, has, err := before.Read("Configuration.xml", base)
		if err != nil || !has {
			continue
		}
		now := map[string]bool{}
		for _, m := range qConfChild.FindIter(drafts[p]) {
			now[m.Group(1)+"."+m.Group(2)] = true
		}
		var gone []string
		for _, m := range qConfChild.FindIter(was) {
			if !now[m.Group(1)+"."+m.Group(2)] && !slices.Contains(gone, m.Group(2)) {
				gone = append(gone, m.Group(2))
			}
		}
		if len(gone) > qGoneCap {
			continue
		}
		for _, n := range gone {
			ms, err := before.SearchAll(n, leaf+"/**/*.bsl")
			if err != nil {
				continue
			}
			found := map[string]bool{}
			for _, m := range ms {
				fp, _ := m.Get("file_path")
				s, _ := fp.(string)
				if line, has := m.Get("text"); has && !qMentions(canon.PyStr(line), n) {
					continue
				}
				if r, in := strings.CutPrefix(s, leaf+"/"); in && r != "" {
					if _, own := drafts[after.Root+"/"+r]; !own {
						found[r] = true
					}
				}
			}
			if len(found) > qOthersCap {
				continue
			}
			names[n] = true
			for r := range found {
				mods[r] = true
			}
		}
	}
	var out []string
	for _, rel := range slices.Sorted(maps.Keys(mods)) {
		t, _, err := before.Read(rel, before.Root)
		if err != nil {
			continue
		}
		t = strings.TrimPrefix(t, "\ufeff")
		was := map[string]int{}
		for _, e := range moduleConfNameErrs(t, cb) {
			was[e.text]++
		}
		for _, e := range moduleConfNameErrs(t, ca) {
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
