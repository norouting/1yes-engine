// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Строки табличной части своего объекта модуля и таблицы значений формы: колонка, которой нет.
package main

import (
	"path"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

// «Стр.Имя» строки табличной части без колонки Имя – исключение «Поле объекта не обнаружено (Имя)», и чтение, и
// присваивание, когда строка выполнится; модуль компилируется (как у строк объекта из метода менеджера,
// moduleObjErrs). Здесь – строки своего объекта модуля: в модуле объекта табличная часть по имени («Товары»,
// «ЭтотОбъект.Товары»), в основной форме объекта – «Объект.Товары» (у строки данных формы есть и дополнительные
// колонки, которые форма объявляет в Form.xml) и текущие данные таблицы формы с этим путём к данным
// («Элементы.Товары.ТекущиеДанные»). Строка – переменная перебора, «Стр = Товары.Добавить()» (Вставить, Найти,
// Получить, НайтиПоИдентификатору, индекс) с одним присваиванием, «Товары[0].Имя». Колонки строки формы бывают и
// динамическими: форма или общий модуль, которому её отдали, добавляет их ИзменитьРеквизиты с именем строкой. Поэтому
// в форме не судим: форму, которая сама зовёт ИзменитьРеквизиты; колонку, имя которой есть строкой в модуле формы или в
// модуле конфигурации, который зовёт ИзменитьРеквизиты (qConf.dyn; не знаем – не судим); строку, которую код проверяет
// на колонку (Свойство, ЕстьРеквизитИлиСвойствоОбъекта). У строки данных формы есть и ИсходныйНомерСтроки.
// Так же – строки реквизита любой формы с типом ТаблицаЗначений или ДеревоЗначений: колонки объявлены в Form.xml
// («Таблица», «ЭтаФорма.Таблица», перебор дерева – ПолучитьЭлементы(), текущие данные таблицы формы с путём «Таблица»).

// qFormRows – форма модуля: дополнительные колонки табличных частей основного реквизита («объект.товары» → колонки,
// нижний регистр), элементы формы с путём к данным (имя таблицы или поля в нижнем регистре → путь, как в Form.xml) и
// реквизиты формы – таблицы и деревья значений (имя в нижнем регистре → колонки).
type qFormRows struct {
	extra map[string]map[string]bool
	paths map[string]string
	vals  map[string]qFormVals
}

// qFormVals – колонки реквизита формы – таблицы (дерева) значений, нижний регистр.
type qFormVals struct {
	cols map[string]bool
	tree bool
}

// formRows – qFormRows по тексту Form.xml x; nil – не разобрался.
func formRows(x string) *qFormRows {
	root, err := etree.FromText(strings.TrimPrefix(x, "\ufeff"))
	if err != nil {
		return nil
	}
	out := &qFormRows{map[string]map[string]bool{}, map[string]string{}, map[string]qFormVals{}}
	var walk func(e *etree.Element)
	walk = func(e *etree.Element) {
		for _, c := range e.Children {
			if loc, _ := etree.Local(c.Tag); loc == "BaseForm" { // форма основной конфигурации у заимствованной
				continue
			}
			if n, ok := c.Get("name"); ok {
				if p := py.Strip(c.FindTextOr("{*}DataPath", "")); p != "" {
					out.paths[py.Lower(n)] = p
				}
			}
			walk(c)
		}
	}
	walk(root)
	for _, as := range root.FindAll("{*}Attributes") {
		for _, a := range as.Children {
			for _, ac := range a.FindAll("{*}Columns/{*}AdditionalColumns") { // как xmlFormOf
				tab, _ := ac.Get("table")
				cols := out.extra[py.Lower(tab)]
				if cols == nil {
					cols = map[string]bool{}
					out.extra[py.Lower(tab)] = cols
				}
				for _, c := range ac.FindAll("{*}Column") {
					if n, ok := c.Get("name"); ok {
						cols[py.Lower(n)] = true
					}
				}
			}
			n, ok := a.Get("name")
			ts := a.FindAll("{*}Type/{*}Type")
			if !ok || len(ts) != 1 {
				continue
			}
			if t := py.Strip(ts[0].Text); t == "v8:ValueTable" || t == "v8:ValueTree" {
				v := qFormVals{map[string]bool{}, t == "v8:ValueTree"}
				for _, c := range a.FindAll("{*}Columns/{*}Column") {
					if cn, ok := c.Get("name"); ok {
						v.cols[py.Lower(cn)] = true
					}
				}
				out.vals[py.Lower(n)] = v
			}
		}
	}
	return out
}

var (
	// qRowGet – метод табличной части, который возвращает строку (переменная – перед ним)
	qRowGet = `\s*(?:\[[^\]\n]*\]|\.\s*(?:Добавить|Add|Вставить|Insert|Найти|Find|Получить|Get|НайтиПоИдентификатору|` +
		`FindByID)\s*\([^()\n]*\))\s*;`
	// qFormDyn – вызов ИзменитьРеквизиты («ЭтаФорма.ИзменитьРеквизиты(», «Форма.ИзменитьРеквизиты(»): колонки строк
	// известны не все
	qFormDyn = pyre.MustCompile(`(?<![\w])(?:ИзменитьРеквизиты|ChangeAttributes)\s*\(`, pyre.I)
	// qFormRowStd – свойства строки данных формы, кроме колонок
	qFormRowStd = words("исходныйномерстроки originallinenumber")
)

// moduleSelfErrs – ошибки имён своего объекта модуля text: реквизит строкой в ЗначениеРеквизитаОбъекта
// (moduleAttrErrs), движения документа по регистру не из его движений (moduleRecordsErrs), реквизит через ЭтотОбъект и
// Ссылка (moduleOwnRefErrs), путь по метаданным к реквизиту, табличной части, форме или макету, которых нет
// (moduleMetaPathErrs), колонка строки табличной части и строки реквизита формы – таблицы значений (selfRowErrs).
func moduleSelfErrs(text string, c qConf, s qSelf) []qErr {
	out := append(append(moduleAttrErrs(text, c, s), moduleRecordsErrs(text, c, s)...), moduleOwnRefErrs(text, c, s)...)
	out = append(out, moduleMetaPathErrs(text, c, s)...)
	form := s.form != nil
	var tabs map[string]map[string]bool
	if s.kind != "" && s.kind != "InformationRegister" && c.names != nil && (s.main == "" && s.bare || s.main != "" && form) {
		_, _, tabs = c.names(s.kind, s.name)
	}
	if len(tabs) == 0 && (!form || len(s.form.vals) == 0) || form && (c.dyn == nil || qFormDyn.Search(text) != nil) {
		return out
	}
	lits, code := moduleScan(text)
	whole := strings.Join(code, "\n")
	// known – колонка может быть динамической (только форма): имя строкой в модуле или в модуле, который зовёт
	// ИзменитьРеквизиты
	known := func(string) bool { return false }
	if form {
		said := map[string]bool{}
		for _, x := range lits {
			for _, w := range strings.FieldsFunc(x.text, isNotWord) {
				said[py.Lower(w)] = true
			}
		}
		orig := map[string]string{} // имя в нижнем регистре → как написано в коде (поиск по коду – с регистром)
		for _, w := range strings.FieldsFunc(whole, isNotWord) {
			if _, ok := orig[py.Lower(w)]; !ok {
				orig[py.Lower(w)] = w
			}
		}
		known = func(k string) bool {
			if said[k] {
				return true
			}
			d, ok := c.dyn(orig[k])
			return d || !ok
		}
	}
	for a := 0; a < len(code); a++ {
		if qProcHead.Search(code[a]) == nil {
			continue
		}
		b := a
		for b < len(code)-1 && qProcEnd.Search(code[b]) == nil {
			b++
		}
		q := qProc{code: code, a: a, b: b, all: strings.Join(code[a:b+1], "\n"), guard: qGuards(lits, a, b)}
		if qExecOp.Search(q.all) == nil {
			out = q.selfRowErrs(out, s, tabs, whole, known)
		}
		a = b
	}
	return out
}

// qRowOf – колонки строки коллекции по имени (свои, дополнительные формы, динамические) и текст ошибки; ложь – не
// коллекция, которую судим.
type qRowOf = func(name string) (func(string) bool, func(string) string, bool)

// selfRowErrs – к out – обращения процедуры q к колонке, которой нет, у строки табличной части своего объекта s
// (колонки – tabs) и у строки реквизита формы – таблицы (дерева) значений; whole – код модуля, known – колонка может
// быть динамической.
func (q qProc) selfRowErrs(out []qErr, s qSelf, tabs map[string]map[string]bool, whole string,
	known func(string) bool) []qErr {
	form := s.form != nil
	if s.main != "" && q.local(s.main, whole) {
		tabs = nil
	}
	of := qObjOf[s.kind] + " «" + s.name + "»"
	// own – имя – не параметр и не переменная процедуры или модуля, процедура его не присваивает
	own := func(n string) bool {
		return !q.local(n, whole) && pyre.MustCompile(`(?<![\w.])`+pyre.Escape(n)+`\s*=(?!=)`, pyre.I).Search(q.all) == nil
	}
	// hint – имя поля формы с путём «<prefix>.Колонка» вместо колонки (prefix – в нижнем регистре)
	hint := func(prefix, k string) string {
		if !form {
			return ""
		}
		parts := strings.Split(s.form.paths[py.Lower(k)], ".")
		if n := len(parts); n > 1 && py.Lower(strings.Join(parts[:n-1], ".")) == prefix {
			return " («" + k + "» – имя поля формы, его колонка – «" + parts[n-1] + "»)"
		}
		return ""
	}
	// табличная часть своего объекта
	rowTS := func(ts string) (func(string) bool, func(string) string, bool) {
		lt := py.Lower(ts)
		cols, ok := tabs[lt]
		if !ok || !form && !own(ts) {
			return nil, nil, false
		}
		var extra map[string]bool
		tail := func(string) string { return "" }
		if form {
			extra = s.form.extra[s.main+"."+lt]
			tail = func(k string) string { return ", и форма её не добавляет" + hint(s.main+"."+lt, k) }
		}
		return func(k string) bool {
				return cols[k] || extra[k] || qRowStd[k] || form && qFormRowStd[k] || known(k)
			},
			func(k string) string {
				return "у табличной части «" + ts + "» " + of + " нет колонки «" + k + "»" + tail(k)
			}, true
	}
	// реквизит формы – таблица (дерево) значений: колонки – из Form.xml
	rowVal := func(v string) (func(string) bool, func(string) string, bool) {
		if !form {
			return nil, nil, false
		}
		val, ok := s.form.vals[py.Lower(v)]
		if !ok || !own(v) {
			return nil, nil, false
		}
		what := "таблицы значений"
		if val.tree {
			what = "дерева значений"
		}
		return func(k string) bool { return val.cols[k] || qRowStd[k] || known(k) },
			func(k string) string {
				return "у " + what + " «" + v + "» (реквизит формы) нет колонки «" + k + "»" + hint(py.Lower(v), k)
			}, true
	}
	// коллекции: модуль объекта – «Товары», «ЭтотОбъект.Товары»; форма – «Объект.Товары» и реквизит формы
	// («Таблица», «ЭтаФорма.Таблица»); группа – имя
	type src struct {
		coll string
		row  qRowOf
	}
	var srcs []src
	if len(tabs) > 0 && form {
		srcs = append(srcs, src{`(?<![\w.])` + pyre.Escape(s.main) + `\s*\.\s*(\w+)`, rowTS})
	} else if len(tabs) > 0 {
		srcs = append(srcs, src{`(?<![\w.])(?:(?:ЭтотОбъект|ThisObject)\s*\.\s*)?(\w+)`, rowTS})
	}
	if form && len(s.form.vals) > 0 {
		srcs = append(srcs, src{`(?<![\w.])(?:(?:ЭтаФорма|ЭтотОбъект|ThisForm|ThisObject)\s*\.\s*)?(\w+)`, rowVal})
	}
	// checked – строку r код проверяет на колонку: её колонки – не все известные
	checked := func(r string) bool {
		er := pyre.Escape(r)
		return pyre.MustCompile(`(?<![\w.])`+er+`\s*\.\s*(?:Свойство|Property)\s*\(|(?<![\w.])(?:ОбщегоНазначенияКлиентСервер\s*\.\s*)?`+
			`Есть\w*\s*\(\s*`+er+`\s*,`, pyre.I).Search(q.all) != nil
	}
	for _, sc := range srcs {
		coll, row := sc.coll, sc.row
		// переменная перебора: Каждого один раз, не присваивается – тело цикла (дерево – ПолучитьЭлементы)
		for _, m := range pyre.MustCompile(qEach+coll+`(?:\s+(?:Цикл|Do)(?![\w])|\s*\.\s*(?:НайтиСтроки|FindRows)\s*\(|`+
			`\s*\.\s*(?:ПолучитьЭлементы|GetItems)\s*\(\s*\)\s+(?:Цикл|Do)(?![\w]))`, pyre.I).FindIter(q.all) {
			r := pyre.Escape(m.Group(1))
			has, miss, ok := row(m.Group(2))
			if ok && !checked(m.Group(1)) && len(pyre.MustCompile(`(?:Каждого|Each)\s+`+r+`(?![\w])`, pyre.I).FindIter(q.all)) == 1 &&
				pyre.MustCompile(`(?<![\w.])`+r+`\s*=(?!=)`, pyre.I).Search(q.all) == nil {
				i := q.lineOf(m)
				out = q.access(out, m.Group(1), i, qLoopEnd(q.code, i, q.b), has, miss)
			}
		}
		// строка из метода коллекции или по индексу – одно присваивание
		for _, m := range pyre.MustCompile(`(?<![\w.])(\w+)\s*=\s*`+coll+qRowGet, pyre.I).FindIter(q.all) {
			if has, miss, ok := row(m.Group(2)); ok && q.once(m.Group(1)) && !checked(m.Group(1)) {
				out = q.access(out, m.Group(1), q.lineOf(m)+1, q.b, has, miss)
			}
		}
		// «Товары[0].Имя»
		for _, m := range pyre.MustCompile(coll+`\s*\[[^\]\n]*\]\s*\.(\w+)(?![\w])(?!\s*\()`, pyre.I).FindIter(q.all) {
			ts, k := m.Group(1), m.Group(2)
			if has, miss, ok := row(ts); ok && !latin(k) && !has(py.Lower(k)) && !q.guard[py.Lower(k)] {
				out = append(out, qErr{q.lineOf(m) + 1, "Поле объекта не обнаружено («" + ts + "[...]." + k + "»): " + miss(k)})
			}
		}
	}
	if !form {
		return out
	}
	// текущие данные таблицы формы с путём «Объект.Товары» или к реквизиту – таблице значений
	cur := `(?<![\w.])(?:Элементы|Items)\s*\.\s*(\w+)\s*\.\s*(?:ТекущиеДанные|CurrentData)`
	tab := func(t string) (func(string) bool, func(string) string, bool) {
		p, ok := s.form.paths[py.Lower(t)]
		if !ok {
			return nil, nil, false
		}
		head, ts, cut := strings.Cut(p, ".")
		if !cut {
			return rowVal(p)
		}
		if len(tabs) == 0 || py.Lower(head) != s.main || strings.Contains(ts, ".") {
			return nil, nil, false
		}
		return rowTS(ts)
	}
	for _, m := range pyre.MustCompile(`(?<![\w.])(\w+)\s*=\s*`+cur+`\s*;`, pyre.I).FindIter(q.all) {
		if has, miss, ok := tab(m.Group(2)); ok && q.once(m.Group(1)) && !checked(m.Group(1)) {
			out = q.access(out, m.Group(1), q.lineOf(m)+1, q.b, has, miss)
		}
	}
	for _, m := range pyre.MustCompile(cur+`\s*\.\s*(\w+)(?![\w])(?!\s*\()`, pyre.I).FindIter(q.all) {
		t, k := m.Group(1), m.Group(2)
		if has, miss, ok := tab(t); ok && !latin(k) && !has(py.Lower(k)) && !q.guard[py.Lower(k)] {
			out = append(out, qErr{q.lineOf(m) + 1, "Поле объекта не обнаружено («Элементы." + t + ".ТекущиеДанные." + k +
				"»): " + miss(k)})
		}
	}
	return out
}

func isNotWord(r rune) bool { return !py.IsWord(r) }

// qDynMod – модуль меняет реквизиты формы кодом: ИзменитьРеквизиты, обёртки («ЗарплатаКадры.ИзменитьРеквизитыФормы») и
// «Новый РеквизитФормы(...)» (поиск – по двум строкам, модуль – по qDynCall)
var (
	qDynMod  = []string{"ИзменитьРеквизиты", "Новый РеквизитФормы"}
	qDynCall = pyre.MustCompile(`(?<![\w])(?:ИзменитьРеквизиты\w*|ChangeAttributes\w*|(?:Новый|New)\s+(?:РеквизитФормы|FormAttribute))\s*\(`, pyre.I)
)

// dynNames – есть ли имя строкой (в кавычках или в строке-продолжении «|...») в модуле конфигурации r, который меняет
// реквизиты формы (qDynCall): такой модуль может добавить форме, которую ему отдали, колонку с этим именем. Ложь второго – поиск
// по коду не ответил или выдал неполное (не знаем).
func dynNames(r *source.Repo) func(string) (bool, bool) {
	leaf := path.Base(r.Root)
	return dynBy(func(term string) ([][2]string, error) {
		ms, err := r.SearchAll(term, leaf+"/**/*.bsl")
		if err != nil {
			return nil, err
		}
		out := make([][2]string, 0, len(ms))
		for _, m := range ms {
			fp, _ := m.Get("file_path")
			f, _ := fp.(string)
			t, _ := m.Get("text")
			out = append(out, [2]string{f, canon.PyStr(t)})
		}
		return out, nil
	})
}

// dynBy – dynNames по поиску search (строка → пары «файл, текст строки»), с кешем.
func dynBy(search func(string) ([][2]string, error)) func(string) (bool, bool) {
	var mods map[string]bool
	failed := false
	cache := map[string][2]bool{}
	return func(name string) (bool, bool) {
		if v, ok := cache[name]; ok {
			return v[0], v[1]
		}
		if mods == nil && !failed {
			mods = map[string]bool{}
			for _, term := range qDynMod {
				hits, err := search(term)
				failed = failed || err != nil
				for _, h := range hits {
					if qDynCall.Search(h[1]) != nil {
						mods[h[0]] = true
					}
				}
			}
		}
		if failed || name == "" {
			cache[name] = [2]bool{false, false}
			return false, false
		}
		hits, err := search(name)
		if err != nil {
			cache[name] = [2]bool{false, false}
			return false, false
		}
		word := pyre.MustCompile(`(?:"[^"\n]*|^\s*\|[^"\n]*)(?<![\w])`+pyre.Escape(name)+`(?![\w])`, pyre.I)
		d := false
		for _, h := range hits {
			if mods[h[0]] && word.Search(h[1]) != nil {
				d = true
				break
			}
		}
		cache[name] = [2]bool{d, true}
		return d, true
	}
}
