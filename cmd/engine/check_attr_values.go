// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Имя реквизита строкой в ОбщегоНазначения.ЗначениеРеквизитаОбъекта (БСП), которого у
// объекта нет.
package main

import (
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// БСП (ОбщегоНазначения.ЗначенияРеквизитовОбъекта, ему же передаёт ЗначениеРеквизитаОбъекта) читает реквизиты
// запросом «ВЫБРАТЬ <имена> ИЗ <полное имя объекта>»: имя, которого у таблицы объекта нет, – исключение «Неверный
// второй параметр Реквизиты в функции ОбщегоНазначения.ЗначенияРеквизитовОбъекта: Поле объекта "Имя" не существует»
// (ПроверитьСуществованиеРеквизитовОбъекта), и при пустой ссылке: запрос строится по метаданным ссылки. Имя – строка:
// ни компиляция, ни проверка конфигурации его не видят, реквизит переименовали – вызов падает у пользователя.

var (
	// qAttrCall – «ОбщегоНазначения.ЗначениеРеквизитаОбъекта(<ссылка>, » в конце кода перед литералом: функция
	// (группа 1), первый аргумент (2)
	qAttrCall = pyre.MustCompile(`(?<![\w.])(?:ОбщегоНазначения|ОбщегоНазначенияВызовСервера)\s*\.\s*`+
		`(ЗначениеРеквизитаОбъекта|ЗначенияРеквизитовОбъекта)\s*\(\s*(\w+(?:\s*\.\s*\w+)*(?:\s*\(\s*\))?)\s*,\s*$`, pyre.I)
	qAttrPath = pyre.MustCompile(`^\w+(?:\.\w+)*$`, 0)
	qThis     = words("этотобъект thisobject")
	qRefSelf  = words("ссылка ref")
)

// qSelf – объект, которому принадлежит модуль (вид и имя; "" – не знаем): модуль объекта, основная форма объекта и
// форма записи регистра сведений; main – имя, которым модуль называет объект (нижний регистр: основной реквизит
// формы); bare – реквизиты объекта доступны без имени (модуль объекта, и ЭтотОбъект).
type qSelf struct {
	kind, name, main string
	bare             bool
	form             *qFormRows // форма модуля: дополнительные колонки, пути элементов, таблицы значений (check_self_rows.go)
}

// self – объект модуля m в r: модуль объекта – сам объект, форма, основной реквизит которой – объект того же вида и
// имени или менеджер записи того же регистра сведений (Form.xml с расширениями), – он же; иначе – не знаем (у формы –
// только её реквизиты).
func (m draftModule) self(r *source.Repo) qSelf {
	switch m.kind {
	case "object":
		return qSelf{m.typ, m.name, "", true, nil}
	case "form":
		x, _, ok, err := r.FormXML(m.typ, m.name, m.form)
		if err != nil || !ok {
			return qSelf{}
		}
		main, typ := formMainAttr(x)
		t, obj, _ := strings.Cut(strings.TrimPrefix(typ, "cfg:"), ".")
		if main != "" && (t == m.typ+"Object" || t == m.typ+"RecordManager" && m.typ == "InformationRegister") &&
			py.Lower(obj) == py.Lower(m.name) {
			return qSelf{m.typ, m.name, py.Lower(main), false, formRows(x)}
		}
		return qSelf{form: formRows(x)} // объект не знаем, реквизиты формы – да
	}
	return qSelf{}
}

// moduleAttrErrs – имена строкой во втором аргументе ОбщегоНазначения.ЗначениеРеквизитаОбъекта и
// ЗначенияРеквизитовОбъекта модуля text объекта s, которых нет у таблицы объекта ссылки первого аргумента (qSrcFields:
// реквизиты, табличные части, общие реквизиты, свойства платформы, Представление), и звенья «Договор.Имя» дальше по
// полю единственного ссылочного типа. Ссылку знаем (attrRef): свой объект модуля и его поля, предопределённый элемент
// и пустая ссылка менеджера, переменная, которой процедура один раз присвоила такую ссылку.
func moduleAttrErrs(text string, c qConf, s qSelf) []qErr {
	if c.table == nil || c.names == nil || c.metas == nil || !strings.Contains(text, "Реквизит") {
		return nil
	}
	lits, code := moduleScan(text)
	whole := strings.Join(code, "\n")
	var out []qErr
	for a := 0; a < len(code); a++ {
		if qProcHead.Search(code[a]) == nil {
			continue
		}
		b := a
		for b < len(code)-1 && qProcEnd.Search(code[b]) == nil {
			b++
		}
		q := qProc{code: code, a: a, b: b, all: strings.Join(code[a:b+1], "\n"), guard: qGuards(lits, a, b)}
		if qExecOp.Search(q.all) == nil && strings.Contains(q.all, "Реквизит") {
			out = q.attrErrs(out, c, s, lits, whole)
		}
		a = b
	}
	return out
}

// attrErrs – к out – ошибки имён реквизитов процедуры q (moduleAttrErrs); lits – литералы модуля, whole – его код.
func (q qProc) attrErrs(out []qErr, c qConf, s qSelf, lits []qLit, whole string) []qErr {
	for _, x := range lits {
		i := x.line - 1
		if i < q.a || i > q.b {
			continue
		}
		// литерал – аргумент целиком
		if next := strings.TrimLeft(q.code[x.end][x.col:], " \t"); !strings.HasPrefix(next, ")") &&
			!strings.HasPrefix(next, ",") {
			continue
		}
		head := x.pre
		if from := max(q.a, i-3); from < i {
			head = strings.Join(q.code[from:i], "\n") + "\n" + x.pre
		}
		m := qAttrCall.Search(head)
		if m == nil {
			continue
		}
		ref, ok := q.attrRef(m.Group(2), c, s, whole, i, true)
		if !ok {
			continue
		}
		for _, n := range strings.Split(x.text, ",") {
			if n = strings.TrimSpace(n); n == "" || latin(n) || qAttrPath.Search(n) == nil {
				continue
			}
			cur := ref
			for _, seg := range strings.Split(n, ".") {
				fields, name, ok := qSrcFields(base.QMeta{Kind: cur[0], Name: cur[1]}, c, func(string) {})
				ls := py.Lower(seg)
				if !ok {
					break
				}
				if !fields[ls] {
					if !q.guard[ls] {
						out = append(out, qErr{x.line, "Неверный второй параметр Реквизиты в функции ОбщегоНазначения." +
							m.Group(1) + ": у " + qObjOf[cur[0]] + " «" + name + "» нет поля «" + seg + "»"})
					}
					break
				}
				if cur, ok = qSrcTypes(base.QMeta{Kind: cur[0]}, name, c.metas)[ls]; !ok {
					break
				}
			}
		}
	}
	return out
}

// attrRef – объект (вид, имя) ссылки e – первого аргумента вызова на строке at: «Справочники.Х.ПустаяСсылка()» и
// предопределённый элемент «Справочники.Х.Имя»; поле своего объекта s («Объект.Договор» основной формы, «Договор»,
// «Ссылка», «ЭтотОбъект.Договор» модуля объекта – не параметр и не переменная процедуры) и звенья дальше по полю
// единственного ссылочного типа (qSrcTypes); переменная (deep), которой процедура до at один раз присвоила такую
// ссылку. Ложь – не знаем.
func (q qProc) attrRef(e string, c qConf, s qSelf, whole string, at int, deep bool) ([2]string, bool) {
	e = strings.Join(strings.Fields(e), "")
	e = strings.ReplaceAll(e, "(", "")
	call := strings.HasSuffix(e, ")")
	p := strings.Split(strings.TrimSuffix(e, ")"), ".")
	for _, x := range p {
		if x == "" || latin(x) {
			return [2]string{}, false
		}
	}
	l0 := py.Lower(p[0])
	if kind := qObjColl[l0]; kind != "" {
		if len(p) != 3 || qObjOf[kind] == "" || kind == "DataProcessor" || kind == "Report" {
			return [2]string{}, false
		}
		name, ok := c.table(kind, p[1])
		if !ok {
			return [2]string{}, false
		}
		v := py.Lower(p[2])
		if call && (v == "пустаяссылка" || v == "emptyref") || !call && c.predef != nil && c.predef(kind, name)[v] {
			return [2]string{kind, name}, true
		}
		return [2]string{}, false
	}
	if call {
		return [2]string{}, false
	}
	self := [2]string{s.kind, s.name}
	var cur [2]string
	rest := p
	switch {
	case s.kind != "" && (s.main != "" && l0 == s.main || s.bare && qThis[l0]):
		if cur, rest = self, p[1:]; len(rest) == 0 {
			return [2]string{}, false
		}
	case s.kind != "" && s.bare && !q.local(p[0], whole) &&
		(qRefSelf[l0] || qSrcTypes(base.QMeta{Kind: s.kind}, s.name, c.metas)[l0] != [2]string{}):
		cur = self
	case deep:
		m := pyre.MustCompile(`(?<![\w.])`+pyre.Escape(p[0])+`\s*=\s*(\w+(?:\s*\.\s*\w+)*(?:\s*\(\s*\))?)\s*;`, pyre.I).
			Search(q.all)
		if m == nil || q.lineOf(m) >= at || !q.own(p[0], whole) || q.local(p[0], "") {
			return [2]string{}, false
		}
		r, ok := q.attrRef(m.Group(1), c, s, whole, q.lineOf(m), false)
		if !ok {
			return [2]string{}, false
		}
		cur, rest = r, p[1:]
	default:
		return [2]string{}, false
	}
	for _, x := range rest {
		next, ok := qSrcTypes(base.QMeta{Kind: cur[0]}, cur[1], c.metas)[py.Lower(x)]
		if !ok {
			return [2]string{}, false
		}
		cur = next
	}
	return cur, true
}

// local – v – параметр процедуры q, её переменная перебора или переменная «Перем» процедуры или модуля whole.
func (q qProc) local(v, whole string) bool {
	head := q.code[q.a]
	for i := q.a + 1; i <= q.b && !strings.Contains(head, ")"); i++ {
		head += "\n" + q.code[i]
	}
	if _, args, ok := strings.Cut(head, "("); ok {
		args, _, _ = strings.Cut(args, ")")
		for _, a := range strings.Split(args, ",") {
			f := strings.Fields(strings.ReplaceAll(a, "=", " = "))
			if len(f) > 1 && (py.Lower(f[0]) == "знач" || py.Lower(f[0]) == "val") {
				f = f[1:]
			}
			if len(f) > 0 && py.Lower(f[0]) == py.Lower(v) {
				return true
			}
		}
	}
	ev := pyre.Escape(v)
	return pyre.MustCompile(`(?:Каждого|Each)\s+`+ev+`(?![\w])`, pyre.I).Search(q.all) != nil ||
		pyre.MustCompile(`(?:Перем|Var)\s[^;\n]*(?<![\w.])`+ev+`(?![\w])`, pyre.I).Search(q.all+"\n"+whole) != nil
}
