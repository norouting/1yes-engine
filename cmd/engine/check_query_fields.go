// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Поля и таблицы текстов запросов в коде – против метаданных конфигурации.
package main

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Текст запроса в коде («ВЫБРАТЬ ...» литералом в модуле) 1С разбирает только при выполнении: поле «Псевдоним.Поле»,
// которого нет у таблицы источника, – исключение «Поле не найдено», таблица, которой нет в конфигурации, – «Таблица не
// найдена». Ни компиляция модуля, ни проверка конфигурации тексты запросов не смотрят: реквизит переименовали или
// удалили, а запрос, который его читает, падает у пользователя при первом выполнении.

// qLit – строковый литерал модуля: текст, как его видит 1С, строка начала, код строки перед литералом и место
// конца в коде (moduleScan: строка от 0 и байт после закрывающей кавычки).
type qLit struct {
	text     string
	line     int
	pre      string
	end, col int
}

// moduleLiterals – строковые литералы текста BSL (moduleScan).
func moduleLiterals(text string) []qLit {
	lits, _ := moduleScan(text)
	return lits
}

// moduleScan – строковые литералы текста BSL и код его строк без комментариев и содержимого литералов («""» на месте
// литерала): «""» внутри литерала – кавычка; перенос внутри литерала – продолжение с «|», строка-комментарий между
// продолжениями пропускается; комментарии «//» и даты вне строк – не литералы.
func moduleScan(text string) ([]qLit, []string) {
	var out []qLit
	var code []string
	var cur, cb strings.Builder
	in, start, pre := false, 0, ""
	for i, ln := range strings.Split(text, "\n") {
		ln = strings.TrimSuffix(ln, "\r")
		cb.Reset()
		j := 0
		if in {
			k := strings.IndexFunc(ln, func(r rune) bool { return r != ' ' && r != '\t' })
			switch {
			case k < 0 || strings.HasPrefix(ln[k:], "//"):
				code = append(code, "")
				continue
			case ln[k] == '|':
				cur.WriteByte('\n')
				j = k + 1
			default: // литерал без продолжения 1С не скомпилирует – не судим
				in = false
				cur.Reset()
			}
		}
		for j < len(ln) {
			c := ln[j]
			switch {
			case in && c == '"' && j+1 < len(ln) && ln[j+1] == '"':
				cur.WriteByte('"')
				j += 2
			case in && c == '"':
				in = false
				cb.WriteByte('"')
				out = append(out, qLit{cur.String(), start, pre, i, cb.Len()})
				cur.Reset()
				j++
			case in:
				cur.WriteByte(c)
				j++
			case c == '"':
				in, start, pre = true, i+1, cb.String()
				cb.WriteByte('"')
				j++
			case c == '/' && j+1 < len(ln) && ln[j+1] == '/':
				j = len(ln)
			case c == '\'':
				k := strings.IndexByte(ln[j+1:], '\'')
				if k < 0 {
					k = len(ln) - j - 2
				}
				cb.WriteString(ln[j : j+k+2])
				j += k + 2
			default:
				cb.WriteByte(c)
				j++
			}
		}
		code = append(code, cb.String())
	}
	return out, code
}

// qTabFields – звенья пути после псевдонима табличной части объекта, кроме колонок.
var qTabFields = words("ссылка ref номерстроки linenumber")

// qTabKinds – виды объектов, у которых подтаблица источника – только табличная часть (и «Изменения» плана обмена у
// регистрации изменений – она у любого вида с планом обмена): «Таблица не найдена», если такой нет.
var qTabKinds = map[string]bool{"Catalog": true, "Document": true}

// queryFieldErrs – ошибки 1С при выполнении запроса q (и его вложенных): поле «Псевдоним.Поле» объекта источника
// (справочник, документ, план ..., его табличная часть – без параметров виртуальной таблицы) и таблицы регистра
// сведений и накопления (основная, срез, остатки и обороты – qRegFields), которого у таблицы нет, и таблица-объект или
// регистр, которых нет в конфигурации (table – каноническое имя объекта вида tag; ложь – такого нет). Звенья дальше
// («Т.Контрагент.ИНН») – поле объекта единственного ссылочного типа предыдущего звена (qSrcTypes). Временная таблица
// (temps – помещённые раньше в пакете, qTempOf) – её колонки. Имена с латиницей, звенья за полем составного,
// примитивного и определяемого типа и за колонкой временной таблицы, вложенные запросы-источники не судим. scope –
// псевдонимы и поля всех источников запроса (qAliasScope, nil – не судим): начало пути «Х.Поле», которого в нём нет, –
// тоже «Поле не найдено» (псевдоним таблицы переименовали, псевдоним колонки, имя таблицы при другом псевдониме).
func queryFieldErrs(q *base.QQuery, c qConf, temps map[string]qTemp, scope map[string]bool) []string {
	var out []string
	add := func(s string) {
		for _, x := range out {
			if x == s {
				return
			}
		}
		out = append(out, s)
	}
	var subs []*base.QQuery
	value := func(path string) { // ЗНАЧЕНИЕ(Вид.Имя.Значение)
		if e := qValueErr(path, c); e != "" {
			add(e)
		}
	}
	for _, part := range q.Parts {
		srcs := map[string]qSrc{} // псевдоним → таблица и её поля
		var ons []base.Value
		var src func(ss []*base.QSrc)
		src = func(ss []*base.QSrc) {
			for _, s := range ss {
				if s.On != nil {
					ons = append(ons, s.On)
				}
				for _, v := range s.Params {
					qValues(v, value)
				}
				switch s.Kind {
				case "nest":
					src(s.From)
				case "sub":
					subs = append(subs, s.Query)
				case "temp":
					if t, ok := temps[s.Name]; ok {
						srcs[py.Lower(s.Alias)] = qSrc{"временная таблица " + t.name, t.cols, nil, nil}
					}
				case "meta":
					if f, name, ok := qSrcFields(s.Meta, c, add); ok {
						t := s.Meta.Kind + "." + name
						if s.Meta.Sub != "" {
							t += "." + s.Meta.Sub
						}
						srcs[py.Lower(s.Alias)] = qSrc{t, f, qSrcTypes(s.Meta, name, c.metas), qSrcLong(s.Meta, name, c.metas)}
					}
				}
			}
		}
		src(part.From)
		var walk func(v base.Value)
		walk = func(v base.Value) {
			var t base.Tuple
			switch x := v.(type) {
			case *base.QQuery:
				subs = append(subs, x)
				return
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
			if len(t) == 2 && t[0] == "lit" {
				qValues(t, value)
				return
			}
			// сравнение и В со строкой неограниченной длины («ГДЕ Комментарий = &Метка») 1С не выполняет: «Неверные
			// параметры в операции сравнения» (стенд Vanessa 16.11). Пока только код вне модулей, как поле без псевдонима
			if c.code && len(t) >= 3 && (t[0] == "cmp" && len(t) == 4 || t[0] == "in") {
				ops := t[1:2]
				if t[0] == "cmp" {
					ops = t[2:4]
				}
				for _, o := range ops {
					if e := qLongErr(o, srcs); e != "" {
						add(e)
					}
				}
			}
			// вложенная выборка табличной части («Т.Товары.(Поле)») – путь к табличной части: её нет – «Поле не найдено»
			if len(t) == 2 && t[0] == "path" || len(t) == 3 && t[0] == "tsel" {
				ps, _ := t[1].(base.Tuple)
				if len(ps) < 2 {
					// поле без псевдонима («ГДЕ Реквизит = ...»): 1С ищет его среди полей всех источников части – нет ни
					// у одного, и это не псевдоним, – «Поле не найдено» (scope – все источники известны). Пока только код
					// вне модулей (POST /code): отчёт по модулям питает режим разработки SDD и стадию «Разработка» прода
					if a, _ := pathHead(ps); c.code && t[0] == "path" && a != "" && scope != nil && !scope[py.Lower(a)] &&
						!latin(a) && dcs.SrcKind(py.Lower(a)) == "" {
						add("Поле не найдено «" + a + "»")
					}
					return
				}
				a, _ := ps[0].(string)
				f, _ := ps[1].(string)
				s, ok := srcs[py.Lower(a)]
				if !ok && scope != nil && a != "" && !scope[py.Lower(a)] && !latin(a) && dcs.SrcKind(py.Lower(a)) == "" {
					add("Поле не найдено «" + a + "." + f + "» (в запросе нет таблицы и поля «" + a + "»)")
				}
				if !ok || f == "" || latin(f) {
					return
				}
				if !s.fields[py.Lower(f)] {
					add("Поле не найдено «" + a + "." + f + "» (" + s.table + ")")
					return
				}
				// звенья дальше – через поле единственного ссылочного типа: поля объекта этого типа
				path, ref := a+"."+f, s.types[py.Lower(f)]
				for _, x := range ps[2:] {
					g, _ := x.(string)
					if ref[0] == "" || g == "" || latin(g) {
						return
					}
					fields, name, ok := qSrcFields(base.QMeta{Kind: ref[0], Name: ref[1]}, c,
						func(string) {})
					if !ok {
						return
					}
					if !fields[py.Lower(g)] {
						add("Поле не найдено «" + path + "." + g + "» (" + ref[0] + "." + name + ")")
						return
					}
					path, ref = path+"."+g, qSrcTypes(base.QMeta{Kind: ref[0], Name: name}, name, c.metas)[py.Lower(g)]
				}
				return
			}
			for _, x := range t {
				walk(x)
			}
		}
		for _, col := range part.Cols {
			walk(col)
		}
		walk(part.Where)
		walk(part.Group)
		walk(part.Having)
		walk(ons)
	}
	for _, s := range subs {
		for _, e := range queryFieldErrs(s, c, temps, scope) {
			add(e)
		}
	}
	return out
}

// pathHead – первое звено пути запроса ("" – пути нет).
func pathHead(ps base.Tuple) (string, bool) {
	if len(ps) == 0 {
		return "", false
	}
	a, ok := ps[0].(string)
	return a, ok
}

// qAliasScope – псевдонимы источников и имена полей всех источников запроса q на всех уровнях (части объединения,
// вложенные запросы: 1С пускает и псевдоним внешнего запроса), нижний регистр; nil – поля какого-то источника
// неизвестны (параметр, временная таблица не из пакета, «*» вложенного запроса ...), есть вложенная выборка
// табличной части или часть без ИЗ (там путь сам называет таблицу: «ВЫБРАТЬ ВТ.А» без ИЗ 1С выполняет, проба 11.11) –
// начало пути тогда может быть полем или таблицей, не судим.
func qAliasScope(q *base.QQuery, c qConf, temps map[string]qTemp) map[string]bool {
	scope := map[string]bool{}
	ok := true
	var query func(q *base.QQuery)
	var expr func(v base.Value)
	expr = func(v base.Value) {
		switch t := v.(type) {
		case *base.QQuery:
			query(t)
		case base.QCols:
			expr(t.Tuple())
		case base.Tuple:
			if len(t) > 0 && t[0] == "tsel" {
				ok = false
				return
			}
			for _, y := range t {
				expr(y)
			}
		case []base.Tuple:
			for _, y := range t {
				expr(y)
			}
		}
	}
	query = func(q *base.QQuery) {
		for _, part := range q.Parts {
			ok = ok && len(part.From) > 0
			for _, s := range base.QFlat(part.From) {
				scope[py.Lower(s.Alias)] = true
				var f map[string]bool
				switch s.Kind {
				case "meta":
					var has bool
					f, _, has = qSrcFields(s.Meta, c, func(string) {})
					ok = ok && has
				case "temp":
					t, has := temps[s.Name]
					f, ok = t.cols, ok && has
				case "sub":
					t, has := qTempOf(s.Query)
					f, ok = t.cols, ok && has
					query(s.Query)
				default:
					ok = false
				}
				for n := range f {
					scope[n] = true
				}
				expr(s.On)
			}
			for _, col := range part.Cols {
				expr(col)
			}
			expr(part.Where)
			expr(part.Group)
			expr(part.Having)
		}
	}
	query(q)
	if !ok {
		return nil
	}
	return scope
}

// qValueKinds – виды объектов, значения которых судим в ЗНАЧЕНИЕ(): перечисление и объекты с предопределёнными.
var qValueKinds = map[string]bool{"Enum": true, "Catalog": true, "ChartOfCharacteristicTypes": true,
	"ChartOfAccounts": true, "ChartOfCalculationTypes": true}

// qValueErr – ЗНАЧЕНИЕ(path) запроса, которого нет в конфигурации c: объекта («Таблица не найдена») или значения
// перечисления (предопределённого элемента). Системные перечисления (ВидДвиженияНакопления.Приход – два звена) и
// другие виды не судим (qValue). "" – ошибки нет.
func qValueErr(path string, c qConf) string {
	segs := strings.Split(path, ".")
	if len(segs) != 3 {
		return ""
	}
	switch qValue(dcs.SrcKind(py.Lower(segs[0])), segs[1], segs[2], c) {
	case "object":
		return "Таблица не найдена «" + path + "» (ЗНАЧЕНИЕ)"
	case "value":
		return "Значение не найдено «" + path + "» (ЗНАЧЕНИЕ)"
	}
	return ""
}

// qValue – чего нет у значения val объекта (вид kind, имя obj) конфигурации c: "object" – объекта, "value" – значения
// перечисления или предопределённого элемента, "" – всё есть или не судим. Пустая ссылка есть всегда; объект без
// Predefined.xml и виды не из qValueKinds не судим.
func qValue(kind, obj, val string, c qConf) string {
	if !qValueKinds[kind] || obj == "" || val == "" {
		return ""
	}
	name, ok := c.table(kind, obj)
	if !ok {
		return "object"
	}
	if v := py.Lower(val); v == "пустаяссылка" || v == "emptyref" {
		return ""
	}
	if vs := c.predef(kind, name); vs != nil && !vs[py.Lower(val)] {
		return "value"
	}
	return ""
}

// qPredefCall – код перед литералом-аргументом ПредопределенноеЗначение
var qPredefCall = pyre.MustCompile(`(?<![\w.])(?:ПредопределенноеЗначение|PredefinedValue)\s*\(\s*$`, pyre.I)

// moduleErrs – ошибки 1С при выполнении модуля text: запросы (moduleQueryErrs, синтаксис – moduleSyntaxErrs), литералы
// ПредопределенноеЗначение (moduleValueErrs), имена типов строкой (moduleTypeErrs), имена форм строкой (moduleFormErrs)
// ключи структуры (moduleStructErrs), колонки выборки и таблицы значений запроса (moduleSelectErrs), своей таблицы
// значений процедуры (moduleOwnTableErrs) и убранные Свернуть, Скопировать и Выгрузить (moduleCutTableErrs) и
// реквизиты объекта из метода менеджера (moduleObjErrs).
func moduleErrs(text string, c qConf) []qErr {
	out := append(append(moduleQueryErrs(text, c), moduleSyntaxErrs(text)...), moduleValueErrs(text, c)...)
	out = append(append(append(out, moduleTypeErrs(text, c)...), moduleFormErrs(text, c)...),
		moduleStructErrsWith(text, c.common)...)
	out = append(append(out, moduleSelectErrs(text)...), moduleOwnTableErrs(text)...)
	// колонку, которой нет у таблицы запроса или своей, после Свернуть не повторяем
	seen := map[string]bool{}
	for _, e := range out {
		head, _, _ := strings.Cut(e.text, ": ")
		seen[strconv.Itoa(e.line)+"\x00"+head] = true
	}
	for _, e := range moduleCutTableErrs(text) {
		if head, _, _ := strings.Cut(e.text, ": "); !seen[strconv.Itoa(e.line)+"\x00"+head] {
			out = append(out, e)
		}
	}
	return append(append(out, moduleObjErrs(text, c)...), moduleConfNameErrs(text, c)...)
}

// qFormCall – код перед литералом-аргументом открытия формы (имя вызова – группа 1)
var qFormCall = pyre.MustCompile(`(?<![\w.])(ОткрытьФормуМодально|ОткрытьФорму|ПолучитьФорму|OpenFormModal|OpenForm|`+
	`GetForm)\s*\(\s*$`, pyre.I)

// moduleFormErrs – имена форм строкой – первый аргумент ОткрытьФорму, ПолучитьФорму, ОткрытьФормуМодально модуля
// text, – которых нет в конфигурации c с расширениями: «Вид.Объект.Форма.Имя» – формы у объекта, «Вид.Объект.Имя»
// (стандартная форма: ФормаСписка ...) и «Вид.Объект.Форма.Имя» – объекта, «ОбщаяФорма.Имя» – общей формы. 1С
// компилирует такой код, а форму по имени ищет только при вызове: открыть её не сможет. Аргумент – весь литерал:
// склейку и внешние отчёты и обработки не судим.
func moduleFormErrs(text string, c qConf) []qErr {
	var out []qErr
	lits, code := moduleScan(text)
	for _, l := range lits {
		m := qFormCall.Search(l.pre)
		next := strings.TrimLeft(code[l.end][l.col:], " \t")
		if m == nil || !strings.HasPrefix(next, ")") && !strings.HasPrefix(next, ",") {
			continue
		}
		call := " (" + m.Group(1) + ")"
		segs := strings.Split(l.text, ".")
		head := py.Lower(segs[0])
		if len(segs) == 2 && (head == "общаяформа" || head == "commonform") {
			if _, ok := c.table("CommonForm", segs[1]); !ok {
				out = append(out, qErr{l.line, "Объект не найден «" + l.text + "»" + call})
			}
			continue
		}
		form := len(segs) == 4 && (py.Lower(segs[2]) == "форма" || py.Lower(segs[2]) == "form")
		if !form && len(segs) != 3 {
			continue
		}
		kind := dcs.SrcKind(head)
		if kind == "" && head != "константа" && head != "constant" {
			kind = qTypeKinds[head]
		}
		if kind == "" || slices.Contains(segs, "") {
			continue
		}
		if _, ok := c.table(kind, segs[1]); !ok {
			out = append(out, qErr{l.line, "Объект не найден «" + l.text + "»" + call})
			continue
		}
		if md, _ := c.metas(kind, segs[1]); form && md != nil && !slices.ContainsFunc(md.Forms, func(f string) bool {
			return py.Lower(f) == py.Lower(segs[3])
		}) {
			out = append(out, qErr{l.line, "Формы нет «" + l.text + "»" + call +
				": ни у объекта, ни в расширениях – 1С её не откроет"})
		}
	}
	return out
}

var (
	// qTypeCall, qTypeDescCall – код перед литералом-аргументом Тип и первым аргументом Новый ОписаниеТипов
	qTypeCall     = pyre.MustCompile(`(?<![\w.])(?:Тип|Type)\s*\(\s*$`, pyre.I)
	qTypeDescCall = pyre.MustCompile(`(?<![\w.])(?:Новый|New)\s+(?:ОписаниеТипов|TypeDescription)\s*\(\s*$`, pyre.I)
	// qTypeSuffixes – окончание имени типа объекта конфигурации после вида: «СправочникСсылка», «ДокументОбъект» ...
	qTypeSuffixes = words("ссылка ref объект object менеджер manager выборка selection список list наборзаписей " +
		"recordset запись record менеджерзаписи recordmanager ключзаписи recordkey менеджерзначения valuemanager " +
		"табличнаячасть tabularsection табличнаячастьстрока tabularsectionrow")
	// qTypeKinds – виды с типами объекта, которых нет среди источников запроса (dcs.SrcKind)
	qTypeKinds = map[string]string{"обработка": "DataProcessor", "dataprocessor": "DataProcessor", "отчет": "Report",
		"report": "Report", "журналдокументов": "DocumentJournal", "documentjournal": "DocumentJournal",
		"константа": "Constant", "constant": "Constant"}
)

// moduleTypeErrs – имена типов объектов конфигурации строкой – аргумент Тип("СправочникСсылка.Имя") и типы первого
// аргумента Новый ОписаниеТипов("Строка, ДокументСсылка.Имя", ...) – модуля text, объекта которых нет в конфигурации c.
// 1С компилирует такой код, а на строке – исключение: Тип – «Тип не определен (Имя типа)», ОписаниеТипов – «Неверное
// значение параметра (номер параметра '1')» (проба 8.3.27, 10.11; и сравнение «ТипЗнч(Х) = Тип(...)»). Аргумент –
// весь литерал: склейку («"СправочникСсылка." + Имя») и типы платформы не судим.
func moduleTypeErrs(text string, c qConf) []qErr {
	var out []qErr
	lits, code := moduleScan(text)
	for _, l := range lits {
		next := strings.TrimLeft(code[l.end][l.col:], " \t")
		desc := ""
		switch {
		case qTypeCall.Search(l.pre) != nil && strings.HasPrefix(next, ")"):
		case qTypeDescCall.Search(l.pre) != nil && (strings.HasPrefix(next, ")") || strings.HasPrefix(next, ",")):
			desc = " (ОписаниеТипов)"
		default:
			continue
		}
		for _, name := range strings.Split(l.text, ",") {
			name = py.Strip(name)
			head, rest, ok := strings.Cut(name, ".")
			obj, _, _ := strings.Cut(rest, ".")
			if !ok || obj == "" {
				continue
			}
			if kind := qTypeKind(py.Lower(head)); kind != "" {
				if _, ok := c.table(kind, obj); !ok {
					out = append(out, qErr{l.line, rt.NotType + " (" + name + ")" + desc})
				}
			}
		}
	}
	return out
}

// qTypeKind – вид метаданных объекта по началу имени его типа в нижнем регистре («справочникссылка» – Catalog); "" –
// не тип объекта конфигурации.
func qTypeKind(head string) string {
	for suf := range qTypeSuffixes {
		if k, ok := strings.CutSuffix(head, suf); ok && k != "" {
			if kind := dcs.SrcKind(k); kind != "" {
				return kind
			}
			if kind := qTypeKinds[k]; kind != "" {
				return kind
			}
		}
	}
	return ""
}

// refErrs – обращения кода к объектам через менеджеры (rt.ManagerRefs), которых нет в конфигурации c: объект –
// «Объект не найден», значение перечисления или предопределённый элемент (qValue) – «Значение не найдено»; одно место
// – один раз.
func refErrs(refs []rt.ManagerRef, c qConf) []qErr {
	var out []qErr
	seen := map[qErr]bool{}
	add := func(e qErr) {
		if !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	for _, r := range refs {
		switch {
		case r.Value == "":
			if _, ok := c.table(r.Kind, r.Name); !ok {
				add(qErr{r.Line, "Объект не найден «" + r.Coll + "." + r.Name + "»"})
			}
		case qValue(r.Kind, r.Name, r.Value, c) == "value": // объекта нет – скажет обращение к нему
			add(qErr{r.Line, "Значение не найдено «" + r.Coll + "." + r.Name + "." + r.Value + "»"})
		}
	}
	return out
}

// moduleValueErrs – литералы ПредопределенноеЗначение("Перечисление.Вид.Значение") модуля text, значения (объекта)
// которых нет в конфигурации c. 1С компилирует такой код, а при выполнении строки – исключение; видит его только
// расширенная проверка конфигурации – «Возможно ошибочный параметр» (проба 8.3.27, 09.11).
func moduleValueErrs(text string, c qConf) []qErr {
	var out []qErr
	lits, code := moduleScan(text)
	for _, l := range lits {
		// аргумент – весь литерал: «"Перечисление.Вид." + Имя» – начало имени, не значение
		if qPredefCall.Search(l.pre) == nil || !strings.HasPrefix(strings.TrimLeft(code[l.end][l.col:], " \t"), ")") {
			continue
		}
		segs := strings.Split(l.text, ".")
		if len(segs) != 3 {
			continue
		}
		switch qValue(dcs.SrcKind(py.Lower(segs[0])), segs[1], segs[2], c) {
		case "object":
			out = append(out, qErr{l.line, "Объект не найден «" + l.text + "» (ПредопределенноеЗначение)"})
		case "value":
			out = append(out, qErr{l.line, "Значение не найдено «" + l.text + "» (ПредопределенноеЗначение)"})
		}
	}
	return out
}

// qValues – пути ЗНАЧЕНИЕ() выражения v в f; вложенные запросы не обходит (их судит queryFieldErrs).
func qValues(v base.Value, f func(string)) {
	var t base.Tuple
	switch x := v.(type) {
	case base.Tuple:
		t = x
	case []base.Value:
		t = x
	case []base.Tuple:
		for _, y := range x {
			qValues(y, f)
		}
		return
	default:
		return
	}
	if len(t) == 2 && t[0] == "lit" {
		if l, ok := t[1].(base.Tuple); ok && len(l) == 2 && l[0] == "value" {
			if path, ok := l[1].(string); ok {
				f(path)
			}
		}
		return
	}
	for _, x := range t {
		qValues(x, f)
	}
}

// qSrc – источник-объект части запроса: таблица (Вид.Имя[.ТабличнаяЧасть]), её поля в нижнем регистре и объекты
// единственного ссылочного типа полей (qSrcTypes).
type qSrc struct {
	table  string
	fields map[string]bool
	types  map[string][2]string
	long   map[string]bool // строки неограниченной длины (qSrcLong)
}

// qSrcLong – поля источника-объекта m (имена в нижнем регистре) – строки неограниченной длины: в сравнении и В
// запроса 1С их не принимает. Составной тип не судим.
func qSrcLong(m base.QMeta, name string, metas qMetaOf) map[string]bool {
	md, _ := metas(m.Kind, name)
	if md == nil {
		return nil
	}
	attrs := md.Attrs
	if m.Sub != "" && !qRegKinds[m.Kind] {
		attrs = nil
		for n, ts := range md.TS.All() {
			if py.Lower(n) == py.Lower(m.Sub) {
				attrs = ts.Cols
			}
		}
	}
	out := map[string]bool{}
	for n, a := range attrs.All() {
		if a.Unlimited && len(a.Types) == 1 && a.Types[0] == "xs:string" {
			out[py.Lower(n)] = true
		}
	}
	return out
}

// qLongErr – операнд o сравнения – поле строки неограниченной длины источника из srcs («Псевдоним.Поле» или поле
// без псевдонима, которое есть у одного источника): текст ошибки, иначе "".
func qLongErr(o base.Value, srcs map[string]qSrc) string {
	t, ok := o.(base.Tuple)
	if !ok || len(t) != 2 || t[0] != "path" {
		return ""
	}
	ps, _ := t[1].(base.Tuple)
	var name, table string
	switch len(ps) {
	case 1:
		f, _ := ps[0].(string)
		n := 0
		for _, s := range srcs {
			if s.fields[py.Lower(f)] {
				n++
				if s.long[py.Lower(f)] {
					name, table = f, s.table
				}
			}
		}
		if n != 1 {
			return ""
		}
	case 2:
		a, _ := ps[0].(string)
		f, _ := ps[1].(string)
		if s, ok := srcs[py.Lower(a)]; ok && s.long[py.Lower(f)] {
			name, table = a+"."+f, s.table
		}
	}
	if name == "" {
		return ""
	}
	return "Строка неограниченной длины «" + name + "» (" + table + ") в сравнении: 1С такие поля не сравнивает – " +
		"ПОДОБНО или ВЫРАЗИТЬ(" + name + " КАК Строка(N))"
}

// qRefKinds – вид объекта ссылочного типа («cfg:CatalogRef.Имя» – Catalog); перечисления – без полей, не судим.
var qRefKinds = map[string]string{"CatalogRef": "Catalog", "DocumentRef": "Document",
	"ChartOfCharacteristicTypesRef": "ChartOfCharacteristicTypes", "ChartOfAccountsRef": "ChartOfAccounts",
	"ChartOfCalculationTypesRef": "ChartOfCalculationTypes", "BusinessProcessRef": "BusinessProcess",
	"TaskRef": "Task", "ExchangePlanRef": "ExchangePlan"}

// qRefOf – объект единственного типа types, если он ссылочный (вид, имя); ложь – тип составной, примитивный,
// определяемый, перечисление.
func qRefOf(types []string) ([2]string, bool) {
	if len(types) != 1 {
		return [2]string{}, false
	}
	t, ok := strings.CutPrefix(types[0], "cfg:")
	ref, name, cut := strings.Cut(t, ".")
	if kind := qRefKinds[ref]; ok && cut && kind != "" && name != "" {
		return [2]string{kind, name}, true
	}
	return [2]string{}, false
}

// qSrcTypes – поля источника m (объект name) единственного ссылочного типа (нижний регистр) – вид и имя объекта
// типа: реквизиты и колонки табличной части, измерения и реквизиты регистра; Ссылка – сам объект, Родитель
// иерархического – он же, Владелец с одним владельцем – владелец. Остальные поля – без звеньев дальше (не судим).
func qSrcTypes(m base.QMeta, name string, metas qMetaOf) map[string][2]string {
	out := map[string][2]string{}
	md, _ := metas(m.Kind, name)
	if md == nil {
		return out
	}
	attrs, self := md.Attrs, [2]string{m.Kind, name}
	switch {
	case qRegKinds[m.Kind]:
	case m.Sub != "":
		attrs = nil
		for n, ts := range md.TS.All() {
			if py.Lower(n) == py.Lower(m.Sub) {
				attrs = ts.Cols
			}
		}
		out["ссылка"] = self
	default:
		out["ссылка"] = self
		if md.Hierarchical {
			out["родитель"] = self
		}
		if len(md.Owners) == 1 {
			if k, n, ok := strings.Cut(md.Owners[0], "."); ok {
				out["владелец"] = [2]string{k, n}
			}
		}
	}
	for n, a := range attrs.All() {
		if r, ok := qRefOf(a.Types); ok {
			out[py.Lower(n)] = r
		}
	}
	return out
}

// qSrcFields – поля источника-объекта m запроса (имена в нижнем регистре) и каноническое имя объекта; ложь – не
// судим. Таблицы, которой нет, – ошибка в add.
func qSrcFields(m base.QMeta, c qConf, add func(string)) (map[string]bool, string, bool) {
	if qRegKinds[m.Kind] && m.Name != "" && !latin(m.Name) {
		name, ok := c.table(m.Kind, m.Name)
		if !ok {
			add("Таблица не найдена «" + m.Kind + "." + m.Name + "»")
			return nil, "", false
		}
		md, common := c.metas(m.Kind, name)
		f, ok := qRegFields(m, name, md, common, add)
		return f, name, ok
	}
	if !dcs.RefKinds[m.Kind] || m.Kind == "Enum" || m.Name == "" || latin(m.Name) {
		return nil, "", false
	}
	name, ok := c.table(m.Kind, m.Name)
	if !ok {
		add("Таблица не найдена «" + m.Kind + "." + m.Name + "»")
		return nil, "", false
	}
	if m.Args {
		return nil, "", false
	}
	own, props, tabs := c.names(m.Kind, name)
	if own == nil {
		return nil, "", false
	}
	if m.Sub == "" {
		f := map[string]bool{}
		for n := range own.All() {
			f[n] = true
		}
		for n := range props {
			f[n] = true
		}
		for n := range querySrcFields {
			f[n] = true
		}
		return f, name, true
	}
	if latin(m.Sub) {
		return nil, "", false
	}
	cols, ok := tabs[py.Lower(m.Sub)]
	if !ok {
		if qTabKinds[m.Kind] && py.Lower(m.Sub) != "изменения" {
			add("Таблица не найдена «" + m.Kind + "." + name + "." + m.Sub + "»")
		}
		return nil, "", false
	}
	f := map[string]bool{}
	for n := range cols {
		f[n] = true
	}
	for n := range qTabFields {
		f[n] = true
	}
	return f, name, true
}

// qRegKinds – регистры как источник запроса: таблицы, которой нет, – «Таблица не найдена»; поля и виртуальные
// таблицы – у регистров сведений и накопления (qRegFields).
var qRegKinds = map[string]bool{"InformationRegister": true, "AccumulationRegister": true, "AccountingRegister": true,
	"CalculationRegister": true}

// qRegStd – поля таблиц регистра, кроме измерений, ресурсов и реквизитов: стандартные реквизиты записи и поля периода
// виртуальных таблиц («ПериодДень» ...; у какой таблицы и при каких параметрах они есть, не судим).
var qRegStd = func() map[string]bool {
	m := words("период регистратор номерстроки активность виддвижения моментвремени представление")
	for _, x := range strings.Fields("секунда минута час день неделя декада месяц квартал полугодие год") {
		m[x], m["период"+x] = true, true
	}
	return m
}()

// qRegVirtual – виртуальные таблицы регистра накопления: суффиксы полей ресурсов (поля самого ресурса в них нет).
var qRegVirtual = map[string][]string{"остатки": {"остаток"}, "обороты": {"оборот", "приход", "расход"},
	"остаткииобороты": {"начальныйостаток", "конечныйостаток", "оборот", "приход", "расход"}}

// qMetaOf – метаданные объекта (с расширениями) и общие реквизиты конфигурации; nil – не судим.
type qMetaOf func(tag, name string) (*meta.Meta, *py.Dict[string, string])

// qRegFields – поля таблицы m регистра сведений или накопления name (имена в нижнем регистре): у основной таблицы и
// среза (СрезПоследних, СрезПервых) – измерения, ресурсы и реквизиты; у остатков и оборотов регистра накопления –
// измерения и ресурсы с суффиксом таблицы («КоличествоОстаток»: ресурса без суффикса там нет), реквизиты – не судим; у
// всех – общие реквизиты и qRegStd. Срез непериодического регистра сведений, остатки регистра оборотов и виртуальная
// таблица, которой у вида регистра нет, – «Таблица не найдена» в add. Ложь – поля не судим (регистр бухгалтерии и
// расчёта, «Изменения», имя с латиницей, метаданные не прочитались).
func qRegFields(m base.QMeta, name string, md *meta.Meta, common *py.Dict[string, string],
	add func(string)) (map[string]bool, bool) {
	info := m.Kind == "InformationRegister"
	if md == nil || !info && m.Kind != "AccumulationRegister" || latin(m.Sub) {
		return nil, false
	}
	sub := py.Lower(m.Sub)
	if sub == "изменения" {
		return nil, false
	}
	suffixes, virtual := qRegVirtual[sub]
	switch {
	case sub == "":
	case info && (sub == "срезпоследних" || sub == "срезпервых"):
		if md.Periodicity == "Nonperiodical" {
			add("Таблица не найдена «" + m.Kind + "." + name + "." + m.Sub + "» (регистр непериодический)")
			return nil, false
		}
	case !info && virtual:
		if sub != "обороты" && md.RegisterType == "Turnovers" {
			add("Таблица не найдена «" + m.Kind + "." + name + "." + m.Sub + "» (регистр оборотов)")
			return nil, false
		}
	default:
		add("Таблица не найдена «" + m.Kind + "." + name + "." + m.Sub + "»")
		return nil, false
	}
	f := map[string]bool{}
	for n, a := range md.Attrs.All() { // nil – пусто
		n = py.Lower(n)
		if !virtual || a.Role != "Resource" {
			f[n] = true
			continue
		}
		for _, s := range suffixes {
			f[n+s] = true
		}
	}
	if common != nil {
		for n := range common.All() {
			f[n] = true
		}
	}
	for n := range qRegStd {
		f[n] = true
	}
	return f, true
}

// qTemp – временная таблица пакета: имя из ПОМЕСТИТЬ и её колонки (нижний регистр).
type qTemp struct {
	name string
	cols map[string]bool
}

// qTempOf – колонки временной таблицы, которую помещает q (по всем частям объединения): псевдоним; у колонки без
// псевдонима – имя, которое даёт 1С: у параметра – его имя, у пути – последнее звено или звенья без псевдонима
// источника, склеенные («Т.Контрагент.ИНН» – КонтрагентИНН), у агрегата и функции – так же по пути внутри и с
// «Представление» (ПРЕДСТАВЛЕНИЕ(Т.Поле) – ПолеПредставление); допустимы все варианты и ПолеN. Ложь – колонки неизвестны
// («*»).
func qTempOf(q *base.QQuery) (qTemp, bool) {
	t := qTemp{q.Into, map[string]bool{}}
	for _, part := range q.Parts {
		for i, c := range part.Cols {
			if len(c) < 3 || c[0] != "col" {
				return qTemp{}, false
			}
			if a, _ := c[1].(string); a != "" {
				t.cols[py.Lower(a)] = true
				continue
			}
			e, _ := c[2].(base.Tuple)
			if len(e) == 2 && e[0] == "par" { // параметр – его имя
				if n, ok := e[1].(string); ok {
					t.cols[n] = true
					continue
				}
			}
			for _, segs := range qPaths(e) { // путь, агрегат и функция поля – имя поля
				for _, n := range []string{segs[len(segs)-1], strings.Join(segs, ""), strings.Join(segs[1:], "")} {
					t.cols[py.Lower(n)] = true
					if len(e) > 0 && e[0] != "path" { // ПРЕДСТАВЛЕНИЕ(Т.Поле) – ПолеПредставление
						t.cols[py.Lower(n)+"представление"] = true
					}
				}
			}
			t.cols["поле"+strconv.Itoa(i+1)] = true
		}
	}
	return t, true
}

// qPaths – пути («Т.Поле» – звенья) в выражении e; у вложенной выборки табличной части («Т.Товары.(Поле)») – путь к
// табличной части.
func qPaths(e base.Value) [][]string {
	var out [][]string
	var walk func(v base.Value)
	walk = func(v base.Value) {
		t, ok := v.(base.Tuple)
		if !ok {
			if l, ok := v.([]base.Value); ok {
				t = l
			} else {
				return
			}
		}
		if len(t) == 2 && t[0] == "path" || len(t) == 3 && t[0] == "tsel" {
			if ps, ok := t[1].(base.Tuple); ok && len(ps) > 0 {
				segs := make([]string, len(ps))
				for i, x := range ps {
					segs[i], _ = x.(string)
				}
				out = append(out, segs)
			}
			return
		}
		for _, x := range t {
			walk(x)
		}
	}
	walk(e)
	return out
}

// qReplaced – второй аргумент-литерал СтрЗаменить: заглушка текста, которую код заменяет перед выполнением.
var qReplaced = pyre.MustCompile(`(?:СтрЗаменить|StrReplace)\s*\([^,()]*(?:\([^()]*\))?[^,()]*,\s*"([^"]+)"`, pyre.I)

// qErr – ошибка запроса модуля: строка начала литерала и текст.
type qErr struct {
	line int
	text string
}

// moduleQueryErrs – ошибки 1С при выполнении запросов-литералов модуля text (queryFieldErrs); имя, которое код
// заменяет в тексте (СтрЗаменить с литералом-заглушкой), не судим.
func moduleQueryErrs(text string, c qConf) []qErr {
	var stubs []string
	for _, m := range qReplaced.FindIter(text) {
		stubs = append(stubs, py.Lower(m.Group(1)))
	}
	var out []qErr
	// код вне модуля: менеджер временных таблиц у кода один – помещённое запросом раньше видно запросам дальше
	shared := map[string]qTemp{}
	lits, code := moduleScan(text)
	for _, l := range lits {
		if low := py.Lower(l.text); !strings.Contains(low, "выбрать") && !strings.Contains(low, "select") {
			continue
		}
		// начало пути судим только у всего текста запроса (кусок склейки – без таблиц), который процедура не отдаёт
		// (шаблон: имена таблиц меняет потребитель), без «{...}»: скобки компоновки 1С исполняет как текст, а разбор
		// их пропускает – псевдонимы внутри теряются (проба 11.11)
		own, full, _ := qFullText(l, code)
		full = full && (own || c.code) && !strings.Contains(l.text, "{")
		temps := map[string]qTemp{} // временные таблицы, помещённые раньше в пакете литерала
		if c.code {
			temps = shared
		}
		// шаблон: закомментированную колонку («//%Поле% КАК Поле») код раскомментирует перед выполнением – слова
		// комментариев литерала считаются колонками его временных таблиц
		var commented []string
		for _, line := range strings.Split(l.text, "\n") {
			if _, cm, ok := strings.Cut(line, "//"); ok {
				commented = append(commented, strings.FieldsFunc(py.Lower(cm), func(r rune) bool { return !py.IsWord(r) })...)
			}
		}
		stmts := dcs.Statements(l.text)
		// код вне модуля: у куска склейки судим запросы пакета, которые лежат в куске целиком
		piece := c.code && !full && !strings.Contains(l.text, "{")
		first, last := qPieceWhole(l.text, len(stmts))
		for i, s := range stmts {
			if s.Drop {
				if f := strings.Fields(s.Text); len(f) > 0 {
					delete(temps, py.Lower(f[len(f)-1]))
				}
				continue
			}
			q := dcs.Select(s.Text, s.Strings)
			if q == nil { // что поместил запрос, который не разобрался, неизвестно
				if c.code { // код: помещённое раньше известно, неизвестна только таблица, которую он помещает
					if m := qIntoName.Search(s.Text); m != nil {
						delete(temps, py.Lower(m.Group(1)))
					}
					continue
				}
				clear(temps)
				continue
			}
			var scope map[string]bool
			if full || piece && i >= first && i < last {
				scope = qAliasScope(q, c, temps)
			}
			for _, w := range commented { // шаблон: строку с таблицей код раскомментирует
				if scope != nil {
					scope[w] = true
				}
			}
			for _, e := range queryFieldErrs(q, c, temps, scope) {
				if !slices.ContainsFunc(stubs, func(x string) bool { return strings.Contains(py.Lower(e), x) }) {
					out = append(out, qErr{l.line, e})
				}
			}
			if q.Into != "" && !q.Append {
				low := py.Lower(s.Text) // шаблон: колонки подставляет код (СтрЗаменить) – неизвестны
				if t, ok := qTempOf(q); ok && !slices.ContainsFunc(stubs, func(x string) bool {
					return strings.Contains(low, x)
				}) {
					for _, w := range commented {
						t.cols[w] = true
					}
					// код: таблицу с тем же именем без УНИЧТОЖИТЬ помещают ветки кода («Если ... Иначе») – колонки любой
					if was, ok := temps[py.Lower(q.Into)]; ok && c.code {
						for k := range was.cols {
							t.cols[k] = true
						}
					}
					temps[py.Lower(q.Into)] = t
				} else {
					delete(temps, py.Lower(q.Into))
				}
			}
		}
	}
	return out
}

// qIntoName – временная таблица, которую помещает запрос (текст после dcs.Clean).
var qIntoName = pyre.MustCompile(`(?<![\w.])(?:ПОМЕСТИТЬ|INTO)\s+(\w+)`, pyre.I)

// qPieceWhole – запросы пакета куска склейки text (n – их число по dcs.Statements), которые лежат в куске целиком:
// [first, last). Кусок не с ВЫБРАТЬ продолжает запрос прошлого куска – первый не целый; не кончается «;» – последний
// дописывает следующий кусок (условие, соединение).
func qPieceWhole(text string, n int) (first, last int) {
	last = n
	head := py.Lower(text)
	for {
		head = strings.TrimLeftFunc(head, py.IsSpace)
		if !strings.HasPrefix(head, "//") {
			break
		}
		_, head, _ = strings.Cut(head, "\n")
	}
	if !strings.HasPrefix(head, "выбрать") && !strings.HasPrefix(head, "select") {
		first = 1
	}
	if !strings.HasSuffix(strings.TrimRightFunc(text, py.IsSpace), ";") {
		last = n - 1
	}
	return first, last
}

// qConf – метаданные конфигурации для проверки запросов: поля объектов, каноническое имя таблицы (ложь – такой нет),
// метаданные объекта и значения перечислений и предопределённые элементы.
type qConf struct {
	names   xmlObjNames
	table   func(tag, name string) (string, bool)
	metas   qMetaOf
	predef  xmlPredef
	exports func(tag, name string) (map[string]bool, bool) // экспортные переменные модуля объекта; ложь – не знаем
	dyn     func(name string) (bool, bool)                 // имя может быть колонкой формы из ИзменитьРеквизиты (dynNames)
	common  qCommonFns                                     // функции-конструкторы общих модулей (commonStructFns)
	// tpls, tplsLang – общий макет есть; есть с суффиксом языка (commonTemplates)
	tpls, tplsLang func(name string) bool
	conf           func(dir, name string) bool // объект папки dir есть в составе конфигурации или расширений (confHas)
	// code – код вне модуля конфигурации (check_code.go): менеджер временных таблиц код создаёт сам, чужих временных
	// таблиц у его запросов нет – начало пути судим и у запроса с менеджером (неизвестная таблица – qAliasScope nil),
	// помещённое одним текстом видно следующим, у куска склейки – запросы, целиком лежащие в куске (qPieceWhole)
	code bool
}

// queryConf – qConf по конфигурации r с расширениями.
func queryConf(r *source.Repo) qConf {
	tpls, lang := commonTemplates(r)
	return qConf{xmlNamesOf(r), queryTables(r), queryMetas(r), xmlPredefOf(r), objExports(r), dynNames(r),
		commonStructFns(r), tpls, lang, confHas(r), false}
}

// commonStructFns – экспортные функции-конструкторы общего модуля конфигурации r (moduleStructFns), с кешем по
// модулю; модуль, который перехватывает расширение, модуль с повторным использованием возвращаемых значений (платформа
// отдаёт всем один запомненный объект, ключи ему дописывают другие модули) и не общий модуль – nil.
func commonStructFns(r *source.Repo) qCommonFns {
	cache := map[string]map[string]qFnRet{}
	return func(name string) map[string]qFnRet {
		k := py.Lower(name)
		if v, ok := cache[k]; ok {
			return v
		}
		var v map[string]qFnRet
		if cat, err := r.Catalog(); err == nil && cat.Common != nil {
			if n, ok := cat.Common.Get(k); ok {
				reuse, err := r.ModuleReuse(n)
				if mods, err2 := r.ModuleTexts("common", "", n); err == nil && !reuse && err2 == nil && len(mods) == 1 {
					v = moduleStructFns(mods[0].Text)
				}
			}
		}
		cache[k] = v
		return v
	}
}

// objExports – экспортные переменные модуля объекта вида tag с именем name конфигурации r с расширениями (нижний
// регистр; модуля нет – пусто); ложь – не прочитали.
func objExports(r *source.Repo) func(tag, name string) (map[string]bool, bool) {
	cache := map[[2]string]map[string]bool{}
	return func(tag, name string) (map[string]bool, bool) {
		k := [2]string{tag, py.Lower(name)}
		if v, ok := cache[k]; ok {
			return v, v != nil
		}
		var v map[string]bool
		if mods, err := r.ModuleTexts("object", tag, name); err == nil {
			texts := make([]base.ModuleText, len(mods))
			for i, m := range mods {
				texts[i] = base.ModuleText{Origin: m.From, Text: m.Text}
			}
			v = rt.ExportVars(texts)
		}
		cache[k] = v
		return v, v != nil
	}
}

// queryTables – каноническое имя объекта вида tag конфигурации r (каталог, иначе метаданные с расширениями); ложь –
// такого объекта нет. Ошибку чтения не судим.
func queryTables(r *source.Repo) func(tag, name string) (string, bool) {
	return func(tag, name string) (string, bool) {
		if cat, err := r.Catalog(); err == nil && cat.Objects != nil {
			if n, ok := cat.Objects.Get(tag + "." + py.Lower(name)); ok {
				return n, true
			}
		}
		md, err := draftMeta(r, tag, name)
		return name, err != nil || md != nil
	}
}

// queryMetas – qMetaOf по конфигурации r (draftMeta и общие реквизиты каталога), с кешем по объекту.
func queryMetas(r *source.Repo) qMetaOf {
	cache := map[[2]string]*meta.Meta{}
	return func(tag, name string) (*meta.Meta, *py.Dict[string, string]) {
		cat, err := r.Catalog()
		if err != nil {
			return nil, nil
		}
		k := [2]string{tag, py.Lower(name)}
		md, ok := cache[k]
		if !ok {
			md, _ = draftMeta(r, tag, name)
			cache[k] = md
		}
		return md, cat.Attrs
	}
}

// draftQueries – запросы-литералы, литералы ПредопределенноеЗначение (moduleErrs), обращения через менеджеры
// (refErrs), вызовы через имя модуля (callErrs), параметры запросов без значения (paramErrs) и элементы формы, которых
// нет (itemErrs), модулей черновика (и модулей форм, чей Form.xml правка меняет), которые 1С не выполнит по метаданным и
// модулям после правки: новые против того же модуля до правки; и модули вне правки, которые она сломала (draftOthers,
// draftCallers).
func draftQueries(before, after *source.Repo, drafts map[string]string) ([]string, error) {
	return draftQueriesGone(before, after, drafts, nil, nil)
}

// pathDirName – имя каталога файла p («.../Documents/Имя.xml» – «Documents»)
func pathDirName(p string) string {
	d := p[:max(strings.LastIndexByte(p, '/'), 0)]
	return d[strings.LastIndexByte(d, '/')+1:]
}

// draftQueriesGone – draftQueries, когда правка ещё и убрала из метаданных имена gone («Catalog.Имя» → имена), а её
// метаданные прогон не применяет (ветка клиента): модули судим по метаданным без них; items – элементы форм, которые
// меняет ветка (её формы прогон тоже не применяет), – известны.
func draftQueriesGone(before, after *source.Repo, drafts map[string]string, gone map[string][]string,
	items []string) ([]string, error) {
	var out []string
	cb, ca := queryConf(before), queryConf(after).without(gone)
	tb, err := newCallTargets(before)
	if err != nil {
		return nil, err
	}
	ta, err := newCallTargets(after)
	if err != nil {
		return nil, err
	}
	tb.items, ta.items = map[string]bool{}, map[string]bool{}
	for _, n := range items {
		tb.items[n], ta.items[n] = true, true
	}
	paths := map[string]bool{}
	for p := range drafts {
		switch {
		case strings.HasSuffix(p, ".bsl"):
			paths[p] = true
		case strings.HasSuffix(p, "/Ext/Form.xml"): // правка формы без модуля: обращения модуля к её элементам
			paths[strings.TrimSuffix(p, "Form.xml")+"Form/Module.bsl"] = true
		case strings.HasSuffix(p, ".xml") && qObjDirs[pathDirName(p)]:
			// правка метаданных объекта без модуля: обращения модуля объекта к реквизиту («ЭтотОбъект.Имя»), движения
			// документа по регистру и макеты модулей объекта и менеджера, которые правка убрала
			paths[strings.TrimSuffix(p, ".xml")+"/Ext/ObjectModule.bsl"] = true
			paths[strings.TrimSuffix(p, ".xml")+"/Ext/ManagerModule.bsl"] = true
		}
	}
	for _, p := range slices.Sorted(maps.Keys(paths)) {
		root, rel, ok := after.Root, "", false
		if after.ExtRoot != after.Root && strings.HasPrefix(p, after.ExtRoot+"/") {
			ext, r, cut := strings.Cut(strings.TrimPrefix(p, after.ExtRoot+"/"), "/")
			root, rel, ok = after.ExtRoot+"/"+ext, r, cut
		} else {
			rel, ok = strings.CutPrefix(p, after.Root+"/")
		}
		if !ok {
			continue
		}
		was := map[string]int{}
		old, has, err := before.Read(rel, root)
		if err != nil {
			return nil, err
		}
		text, own := drafts[p]
		if !own {
			if !has {
				continue
			}
			text = old
		}
		var olds, news []qErr
		sb, sa := qSelf{}, qSelf{}
		var owner [2]string
		if m, ok := draftModuleOf(rel); ok {
			sb, sa, owner = m.self(before), m.self(after), m.tplOwner()
		}
		if has {
			olds = append(append(moduleErrs(old, cb), moduleSelfErrs(old, cb, sb)...), moduleTemplateErrs(old, cb, owner)...)
		}
		trim := strings.TrimPrefix(text, "\ufeff")
		news = append(append(moduleErrs(trim, ca), moduleSelfErrs(trim, ca, sa)...), moduleTemplateErrs(trim, ca, owner)...)
		if m, ok := draftModuleOf(rel); ok { // обращения через менеджеры и вызовы – по разбору модуля с его именами
			eb, err := m.codeErrs(before, nil, cb, tb)
			if err != nil {
				return nil, err
			}
			ea, err := m.codeErrs(after, draftRaw(after, rel, drafts), ca, ta)
			if err != nil {
				return nil, err
			}
			olds, news = append(olds, eb...), append(news, ea...)
		}
		for _, e := range olds {
			was[e.text]++
		}
		for _, e := range news {
			if was[e.text] > 0 {
				was[e.text]--
				continue
			}
			out = append(out, p+":"+strconv.Itoa(e.line)+": "+e.text)
		}
	}
	out = append(append(out, draftOthers(before, after, drafts, gone, cb, ca)...), draftDcsOthers(before, after, drafts)...)
	out = append(out, draftConfOthers(before, after, drafts, cb, ca)...)
	out = append(out, draftSubHandlers(before, after, drafts, tb, ta)...)
	return append(out, draftCallers(before, after, drafts, tb, ta)...), nil
}

// withQueries – раздел о запросах черновика, которые 1С не выполнит (draftQueries), – перед первым разделом отчёта.
func withQueries(text string, items []string) string {
	if len(items) == 0 {
		return text
	}
	others := "" // пункты draftOthers
	if slices.ContainsFunc(items, func(x string) bool { return strings.HasSuffix(x, qOthersMark) }) {
		others = " «" + strings.TrimSpace(qOthersMark) + "» – модуль правка не трогала, но убрала имя, которое он " +
			"читает, или процедуру, которую он зовёт (поменяла её параметры), или добавила функцию общего модуля в " +
			"параметр схемы, которую он компонует: исправь модуль или верни как было."
	}
	section := "## Что 1С не выполнит в запросах и коде – " + strconv.Itoa(len(items)) + "\n" +
		"Текст запроса читает поле, таблицу или значение (ЗНАЧЕНИЕ), а код – объект через менеджер («Справочники.Имя»), " +
		"значение перечисления или предопределённый элемент, которых нет в метаданных конфигурации (с расширениями и " +
		"этой правкой): при выполнении – исключение («Поле не найдено», «Таблица не найдена» ...); поле через " +
		"псевдоним, которого в запросе нет (таблицу переименовали, псевдоним колонки), – тоже «Поле не найдено». " +
		"Компиляция модуля " +
		"этого не видит; обращения в коде отмечает только расширенная проверка конфигурации («Возможно ошибочное " +
		"свойство», «Возможно ошибочный параметр»), тексты запросов – никакая. Исправь имя или добавь объект, реквизит " +
		"(значение) в метаданные. Имя типа строкой (Тип(\"ДокументСсылка.Имя\"), ОписаниеТипов(\"...\")), объекта " +
		"которого нет, – «Тип не определен» на этой строке. Вызов через имя модуля («ОбщийМодуль.Метод(...)», " +
		"«Справочники.Имя.Метод(...)») " +
		"процедуры, которой у модуля нет или она не экспортная, – «Метод объекта не обнаружен», с числом аргументов не " +
		"по её параметрам – «Слишком много (Недостаточно) фактических параметров»: модуль тоже компилируется, падает " +
		"вызов. Имя процедуры строкой (ОписаниеОповещения(\"Имя\", ЭтотОбъект | ОбщийМодуль), " +
		"ПодключитьОбработчикОжидания(\"Имя\", ...)), которой нет в модуле (у общего модуля – экспортной), – то же, " +
		"когда оповещение сработает. Параметр текста запроса («&Имя»), которого процедура не ставит " +
		"(УстановитьПараметр), – «Не задано значение параметра» на Выполнить(). Элемент формы («Элементы.Имя»), " +
		"которого у формы нет и который код не добавляет, – «Поле объекта не обнаружено», когда строка выполнится; " +
		"поле основного реквизита формы объекта («Объект.Имя»), которого у объекта нет в метаданных, – то же. " +
		"Функция общего модуля в выражении параметра схемы компоновки, когда " +
		"ПроцессорКомпоновкиДанных.Инициализировать вызван без разрешения внешних функций (4-й параметр Истина), – " +
		"исключение на Инициализировать. Имя формы строкой (ОткрытьФорму(\"Документ.Имя.Форма.Имя\"), " +
		"ПолучитьФорму(\"ОбщаяФорма.Имя\")), которой нет у объекта, или объекта, которого нет, – форму 1С не откроет. " +
		"Текст запроса, который 1С не разберёт (кавычка или скобка без пары, запятая перед ИЗ, ПОМЕСТИТЬ, «)»), – " +
		"«Синтаксическая ошибка» на Выполнить(); части ОБЪЕДИНИТЬ с разным числом полей, псевдоним дважды, временная " +
		"таблица, помещённая второй раз или которой пакет не помещает, запрос из одного ПОМЕСТИТЬ (запрос без менеджера " +
		"временных таблиц), поле вне группировки и агрегатной функции – тоже исключение на Выполнить(). Ключ " +
		"структуры, которого у неё нет (структуру процедура создала ключами строкой или получила от " +
		"ЗначенияРеквизитовОбъекта, и Вставить его не добавляет), и " +
		"колонка выборки и таблицы значений результата запроса, которой нет в тексте запроса, – «Поле объекта не " +
		"обнаружено» (в методе таблицы, имя колонки строкой, – «Неверное имя колонки»), когда строка выполнится; то же – " +
		"реквизит, которого нет у объекта или ссылки из метода менеджера (СоздатьДокумент, НайтиПоКоду ...), и колонка " +
		"его табличной части, колонка строки табличной части своего объекта (модуль объекта, основная форма и текущие " +
		"данные её таблицы) и таблицы значений – реквизита формы, колонка таблицы значений, которую процедура строит сама " +
		"(колонки – Колонки.Добавить литералом), колонка, которую уже убрали Свернуть, Скопировать или Выгрузить со списком " +
		"колонок " +
		"(остаются только перечисленные), поле записи набора или менеджера записи регистра, поле выборки менеджера (Выбрать) и " +
		"структуры ПолучитьПоследнее (там – только ресурсы); имя реквизита в НайтиПоРеквизиту, которого нет, и ключ " +
		"отбора ПолучитьПоследнее – не измерение – ошибка вызова метода. Имя строкой в " +
		"ОбщегоНазначения.ЗначениеРеквизитаОбъекта (ЗначенияРеквизитовОбъекта), которого у объекта ссылки нет, – " +
		"исключение БСП «Неверный второй параметр Реквизиты». Обработчик подписки на событие и метод регламентного " +
		"задания, процедуры которых нет в общем модуле или она без Экспорт, 1С загружает, а процедуру ищет при событии: " +
		"запись каждого объекта-источника подписки падает («Метод обработчика события ... не найден»), задание – при " +
		"каждом запуске («Метод задания не найден»)." +
		others + "\n- " +
		strings.Join(items, "\n- ") + "\n\n"
	if i := strings.Index(text, "\n## "); i >= 0 {
		return text[:i+1] + section + text[i+1:]
	}
	return text + "\n\n" + section
}
