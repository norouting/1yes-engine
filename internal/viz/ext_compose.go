// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// «Сформировать» и «Заполнить примером» сверх оракула (только Go, base.Ext; список – conform/EXT.md): таблицы всех
// частей запроса в «чего не хватает» и регистратор у записей регистров примера.
package viz

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/dcs"
	"github.com/1yes-pro/engine/internal/core/dcsfield"
	"github.com/1yes-pro/engine/internal/core/querylin"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// reExtRecorder – регистратор нужного вида в запросе: «X.Регистратор ССЫЛКА Документ.Имя»,
// «ВЫРАЗИТЬ(X.Регистратор КАК Документ.Имя)».
var reExtRecorder = pyre.MustCompile(
	`(?i)\.(?:Регистратор|Recorder)\s+(?:ССЫЛКА|REFS|КАК|AS)\s+(?:Документ|Document)\.([^\W\d][\wЁё]*)`, 0)

// extDepth – вложенных запросов в источниках – не глубже.
const extDepth = 8

// extSourceTables – таблицы базы, из которых строки наборов-запросов схемы, сверх repSourceTables (у Python – только
// первая часть итогового запроса): все части объединения (ОБЪЕДИНИТЬ), запросы временных таблиц, вложенные запросы в
// источниках; документы-регистраторы, которых запрос ждёт у записей регистров: без них условие по виду регистратора
// отсекает все записи примера (производительность работников склада – приходный ордер, отбор и размещение).
// Порядок – итоговый запрос, временные таблицы, документы-регистраторы.
func extSourceTables(schema *dcs.Schema, titles *dcsfield.Titles) []string {
	var out, docs []string
	var walk func(q *base.QQuery, depth int)
	walk = func(q *base.QQuery, depth int) {
		if q == nil || depth > extDepth {
			return
		}
		for _, p := range q.Parts {
			for _, s := range base.QFlat(p.From) {
				switch s.Kind {
				case "meta":
					if titles.Meta(s.Meta.Kind, s.Meta.Name) != nil {
						out = append(out, s.Meta.Kind+"."+s.Meta.Name)
					}
				case "sub":
					walk(s.Query, depth+1)
				}
			}
		}
	}
	for _, qs := range repQuerySets(schema) {
		if qs.note == "object" {
			continue
		}
		lin := querylin.New(qs.ds.Query)
		walk(lin.Final, 0)
		for _, t := range lin.Temps.Values() {
			walk(t, 0)
		}
		for _, m := range reExtRecorder.FindIter(dcs.Clean(qs.ds.Query)) {
			if titles.Meta("Document", m.Group(1)) != nil {
				docs = append(docs, "Document."+m.Group(1))
			}
		}
	}
	return repUniq(append(out, docs...))
}

// fillSystemExt – правила инструкции модели сверх FillSystem.
const fillSystemExt = `
- поле «Регистратор» записи регистра – документ из таблиц входа, который записал эту запись: «Документ.Имя №Номер», где Номер – поле «Номер» его шапки; документ – того вида, которого ждёт условие отчёта (у каждой части отчёта – свой вид), с реквизитами шапки, которые читает отчёт;
- отчёт складывает строки нескольких таблиц (ОБЪЕДИНИТЬ, временные таблицы): записи нужны каждой таблице входа, иначе её часть отчёта пуста;
- поле-ссылка, у которого во входе сказано «или документ из таблиц входа», может указывать на документ – «Документ.Имя №Номер» (так в 1С партия выпуска – сам документ выпуска);
- если во входе есть запросы кода отчёта – записи должны проходить их условия и соединения: поля, которые запросы сравнивают, – с одинаковыми значениями (поля «Кор...» указывают на запись другой стороны, например расход в производство с КорПартия = партия выпуска и КорАналитикаУчетаНоменклатуры = аналитика выпущенной продукции); временная таблица (ПОМЕСТИТЬ) – записи её запроса, её поле – по переименованию «Т.Поле КАК Имя» (поле временной таблицы равно полю исходной записи); набор схемы компоновки («набор схемы «Имя»») – так же, его строки – временная таблица с этим именем в запросах ниже;
- «Связи записей» во входе обязательны: для каждой записи одной стороны правила заведи запись другой стороны с теми же значениями полей и с её условиями отбора (в 1С, например, партия выпуска – документ выпуска, а расход в производство на этот выпуск – с регистратором и КорПартия, равными этому документу);
- прежде чем ответить, пройди по каждому соединению (ПО ...) и условию (ГДЕ ...) этих запросов и проверь на своих записях: у каждой записи левой таблицы есть запись правой с теми же значениями сравниваемых полей, условия выполняются – иначе отчёт будет пуст.`

// FillSys – инструкция модели: FillSystem; сверх оракула – правила регистратора и частей запроса.
func FillSys() string {
	if base.Ext {
		return FillSystem + fillSystemExt
	}
	return FillSystem
}

// cfRecorder – значение поля «Регистратор» в ответе модели до сверки с документами ответа: ключ таблицы документа и
// его номер.
type cfRecorder struct{ doc, no string }

// cfRecorderFields – поле «Регистратор» у регистров входа, запрос которых читает регистратор (tokens), когда среди
// таблиц входа есть документы, которые пишут движения этого регистра (RegisterRecords): запись примера – движение
// одного из них, как в базе, где запись регистра без регистратора не бывает.
func cfRecorderFields(tables []*cfTable, metaOf *dcs.MetaOf, tokens map[string]bool) {
	if !tokens["регистратор"] && !tokens["recorder"] {
		return
	}
	for _, t := range tables {
		k, n, _ := strings.Cut(t.id, ".")
		if t.part != nil || k != "AccumulationRegister" && k != "InformationRegister" {
			continue
		}
		if m := metaOf.Of(k, n); k == "InformationRegister" && (m == nil || m.WriteMode != "RecorderSubordinate") {
			continue
		}
		var docs []string
		for _, d := range tables {
			dk, dn, _ := strings.Cut(d.id, ".")
			if d.part != nil || dk != "Document" {
				continue
			}
			if dm := metaOf.Of(dk, dn); dm != nil {
				for _, r := range dm.RegisterRecords {
					if py.Lower(r) == py.Lower(t.id) {
						docs = append(docs, d.key)
						break
					}
				}
			}
		}
		if len(docs) == 0 {
			continue
		}
		vs := make([]string, len(docs))
		for i, d := range docs {
			vs[i] = "«" + d + "»"
		}
		t.fields = append(t.fields, &cfField{name: "Регистратор", title: "Регистратор", kind: "recorder", used: true,
			recs: docs, words: "документ, который записал эту запись, – «Документ.Имя №Номер» (Номер – поле «Номер» " +
				"его шапки); Документ.Имя – одно из: " + strings.Join(vs, ", ")})
	}
}

// cfRecorderValue – значение поля «Регистратор» строкой модели («Документ.Имя №Номер»; документ одного вида – можно
// только номер) → cfRecorder | nil – вид не из входа.
func cfRecorderValue(f *cfField, s string) any {
	doc, no, ok := strings.Cut(s, "№")
	if !ok {
		doc, no = "", s
	}
	doc, no = py.Lower(cfUnquote(doc)), cfUnquote(no)
	if no == "" {
		return nil
	}
	if doc == "" && len(f.recs) == 1 {
		return cfRecorder{f.recs[0], no}
	}
	for _, d := range f.recs {
		_, n, _ := strings.Cut(d, ".")
		if doc == py.Lower(d) || doc == py.Lower(n) {
			return cfRecorder{d, no}
		}
	}
	return nil
}

// cfRecorders – поля записей ответа со значением «Документ.Имя №Номер» (регистратор, партия – документ выпуска) →
// «Документ.Имя №K»: K-й документ этого вида в данных примера (номер – из поля «Номер» его шапки), как «№N» ссылки на
// запись справочника; документа с таким номером нет – поле пустое, в заметку.
func cfRecorders(ctx *FillCtx, got *py.Dict[string, []any]) []any {
	var notes []any
	for _, t := range ctx.tables {
		rows, _ := got.Get(t.key)
		lost := map[string]int{}
		var order []string
		for _, r := range rows {
			fd, _ := jget(r, "fields").(D)
			if fd == nil {
				continue
			}
			for _, k := range fd.Keys() {
				v, _ := fd.Get(k)
				rv, ok := v.(cfRecorder)
				if !ok {
					continue
				}
				fd.Delete(k)
				docs, _ := got.Get(rv.doc)
				hit := 0
				for i, d := range docs {
					if py.Lower(py.Strip(pyStr(orStrAny(jget(jget(d, "fields"), "Номер"))))) == py.Lower(rv.no) {
						hit = i + 1
						break
					}
				}
				if hit == 0 {
					if lost[k] == 0 {
						order = append(order, k)
					}
					lost[k]++
					continue
				}
				fd.Set(k, rv.doc+" №"+itoa(hit))
			}
		}
		for _, k := range order {
			if k == "Регистратор" {
				notes = append(notes, "«"+t.title+"»: у "+itoa(lost[k])+" записей нет документа-регистратора с таким "+
					"номером – регистратор пуст")
			} else {
				notes = append(notes, "«"+t.title+"»: у "+itoa(lost[k])+" записей нет документа с таким номером в поле «"+
					k+"» – поле пусто")
			}
		}
	}
	return notes
}

// cfDocRefFields – поля регистров входа, составной тип которых допускает документ из таблиц входа (Партия –
// ДокументПартии: документ выпуска или партия производства): ссылка на справочник – или такой документ, «Документ.Имя
// №Номер»; поле только с документами, которое читает отчёт, – тоже во входе. Без этого модель не может задать партию
// выпуска документом, а код расчёта себестоимости ERP сравнивает её с регистратором.
func cfDocRefFields(tables []*cfTable, metaOf *dcs.MetaOf, tokens map[string]bool) {
	byName := map[string]string{} // имя документа в нижнем регистре → ключ таблицы входа
	for _, d := range tables {
		if dk, dn, _ := strings.Cut(d.id, "."); d.part == nil && dk == "Document" {
			byName[py.Lower(dn)] = d.key
		}
	}
	if len(byName) == 0 {
		return
	}
	for _, t := range tables {
		k, n, _ := strings.Cut(t.id, ".")
		if t.part != nil || k != "AccumulationRegister" && k != "InformationRegister" {
			continue
		}
		m := metaOf.Of(k, n)
		if m == nil {
			continue
		}
		for an, a := range m.Attrs.All() {
			var recs []string
			for _, ty := range a.Types {
				if r := reCfRef.FullMatch(ty); r != nil && r.Group(1) == "DocumentRef" {
					if key, ok := byName[py.Lower(r.Group(2))]; ok && !slices.Contains(recs, key) {
						recs = append(recs, key)
					}
				}
			}
			if len(recs) == 0 {
				continue
			}
			vs := make([]string, len(recs))
			for i, d := range recs {
				vs[i] = "«" + d + "»"
			}
			doc := "документ из таблиц входа – «Документ.Имя №Номер» (Номер – поле «Номер» его шапки); Документ.Имя – " +
				"одно из: " + strings.Join(vs, ", ")
			var f *cfField
			for _, x := range t.fields {
				if py.Lower(x.name) == py.Lower(an) {
					f = x
					break
				}
			}
			switch {
			case f == nil && cfUsed(an, tokens):
				t.fields = append(t.fields, &cfField{name: an, title: orStr(a.Synonym, source.Humanize(an)),
					kind: "recorder", used: true, recs: recs, words: doc})
			case f != nil && f.kind == "ref":
				f.recs = recs
				f.words += "; или " + doc
			}
		}
	}
}

// cfDocValue – значение поля-ссылки строкой модели – документ «Документ.Имя №Номер» → cfRecorder | nil – не документ
// (наименование элемента справочника).
func cfDocValue(f *cfField, s string) any {
	doc, _, ok := strings.Cut(s, "№")
	if !ok || py.Strip(doc) == "" {
		return nil
	}
	return cfRecorderValue(f, s)
}

// cfLinks – запросы кода отчёта по таблицам входа и правила связей (диаграмма "code_links", "code_rules").
func cfLinks(diagram any) []string {
	var out []string
	for _, l := range jlist(orList(jget(diagram, "code_links"))) {
		out = append(out, pyStr(l))
	}
	return out
}

func cfRules(diagram any) []string {
	var out []string
	for _, l := range jlist(orList(jget(diagram, "code_rules"))) {
		out = append(out, pyStr(l))
	}
	return out
}

// cfRulesPrompt – строки промпта с правилами связей записей (extCodeRules).
func cfRulesPrompt(rules []string) []string {
	if len(rules) == 0 {
		return nil
	}
	out := []string{"", "Связи записей, без которых код отчёта не даст строк (из соединений его запросов; «Таблица» " +
		"[условия отбора её записей].Поле = «Таблица» [условия].Поле – у связанных записей значения этих полей равны; " +
		"«через X.Поле» – поле временной таблицы X, взятое из этой записи):"}
	for _, r := range rules {
		out = append(out, "- "+r)
	}
	return out
}

// cfLinksPrompt – строки промпта с запросами кода отчёта: как он читает и связывает таблицы входа.
func cfLinksPrompt(links []string) []string {
	if len(links) == 0 {
		return nil
	}
	out := []string{"", "Как код отчёта читает и связывает эти таблицы (его запросы 1С: источники, соединения, условия; " +
		"«ПОМЕСТИТЬ Имя» – временная таблица, «Т.Поле КАК Имя» – откуда её поле):"}
	for i, l := range links {
		out = append(out, itoa(i+1)+". "+l)
	}
	return out
}

// extCodeTables – таблицы, которые прочитали запросы кода при «Сформировать» (итог ядра "code_tables", core/rt
// ext_compose.go), → id по порядку и цепочки слов запросов по id.
func extCodeTables(c any) ([]string, map[string][]any) {
	var ids []string
	reads := map[string][]any{}
	for _, t := range jlist(orList(jget(c, "code_tables"))) {
		p := jlist(orList(t))
		if len(p) != 2 {
			continue
		}
		id := pyStr(p[0])
		ids = append(ids, id)
		reads[id] = jlist(orList(p[1]))
	}
	return ids, reads
}

// cfCodeReads – цепочки слов, которые читает код отчёта (need[*].reads), – слова в tokens (поля таблиц входа) → текст
// для реквизитов справочников по ссылке (cfRefAttrs).
func cfCodeReads(diagram any, tokens map[string]bool) string {
	var all []string
	for _, t := range jlist(orList(jget(diagram, "need"))) {
		for _, r := range jlist(orList(jget(t, "reads"))) {
			s := pyStr(r)
			all = append(all, s)
			for _, w := range strings.Split(s, ".") {
				tokens[py.Lower(w)] = true
			}
		}
	}
	return strings.Join(all, "\n")
}

var (
	// reExtLiteral – строковый литерал BSL, в том числе многострочный: строки продолжения – «|...», между ними – комментарии
	reExtLiteral = pyre.MustCompile(`"(?:[^"\n]|"")*(?:\n[ \t]*(?:\|(?:[^"\n]|"")*|//[^\n]*))*"`, 0)
	reExtLitLine = pyre.MustCompile(`^[ \t]*\|`, 0)
	// reExtKor – поле «Кор...» (корреспондирующая сторона движения: КорПартия, КорАналитикаУчетаНоменклатуры), а не
	// «Корректировка»
	reExtKor = pyre.MustCompile(`\.Кор[А-ЯЁ]`, 0)
)

const (
	extLinksMax = 8000 // символов всех запросов связей во входе модели
	extKorMax   = 6    // запросов из текста модулей с полями «Кор...» – первыми
	extRulesMax = 40   // правил связей во входе модели
)

// extNeedNames – таблицы need: «вид.имя» в нижнем регистре (как в тексте запроса) → ключ данных примера.
func extNeedNames(need []any) map[string]string {
	out := map[string]string{}
	for _, n := range need {
		k, nm, _ := strings.Cut(pyStr(jget(n, "id")), ".")
		if ru, ok := cfTables[k]; ok {
			out[py.Lower(ru+"."+nm)] = ru + "." + nm
		}
	}
	return out
}

// extStaticQueries – запросы из текста модулей, которые вызывал код отчёта при «Сформировать» (итог ядра
// "code_modules": модуль отчёта и общие модули, которые он вызывает), по таблицам need: на пустой базе часть из них не
// исполняется (узлов дерева себестоимости нет), а связи записей – в них.
func extStaticQueries(repo *source.Repo, c any, need []any) []string {
	names := extNeedNames(need)
	if len(names) == 0 {
		return nil
	}
	var out []string
	for _, m := range jlist(orList(jget(c, "code_modules"))) {
		p := jlist(orList(m))
		if len(p) != 3 {
			continue
		}
		kind, typ, name := pyStr(p[0]), pyStr(p[1]), pyStr(p[2])
		if kind == "common" {
			typ = ""
		}
		var ms []source.Module
		if e := catchAll(func() {
			var err error
			ms, err = repo.ModuleTexts(kind, typ, name)
			throwErr(err)
		}); e != nil {
			continue
		}
		for _, mt := range ms {
			for _, lit := range reExtLiteral.FindIter(mt.Text) {
				q := extLiteral(lit.Group(0))
				low := py.Lower(q)
				if !strings.Contains(low, "выбрать") {
					continue
				}
				for n := range names {
					if strings.Contains(low, n) {
						out = append(out, q)
						break
					}
				}
			}
		}
	}
	return out
}

// extCodeLinks – запросы кода отчёта (без списков полей) для модели «Заполнить примером»: из текста модулей с полями
// «Кор...» (соединения движений с другой стороной) – первыми, затем исполненные при «Сформировать» ("code_links"),
// затем остальные. Не больше extLinksMax символов.
func extCodeLinks(c any, static []string) []any {
	var kor, rest []string
	for _, q := range static {
		for _, l := range dcs.ExtLinkTexts(q) {
			if reExtKor.Search(l) != nil {
				kor = append(kor, l)
			} else {
				rest = append(rest, l)
			}
		}
	}
	if len(kor) > extKorMax {
		kor = kor[:extKorMax]
	}
	var run []string
	for _, l := range jlist(orList(jget(c, "code_links"))) {
		run = append(run, pyStr(l))
	}
	out, seen, n := []any{}, map[string]bool{}, 0
	for _, l := range slices.Concat(kor, run, rest) {
		if seen[l] {
			continue
		}
		if n += py.Len(l); n > extLinksMax {
			break
		}
		seen[l] = true
		out = append(out, l)
	}
	return out
}

// extCodeRules – правила связей записей таблиц need из соединений запросов кода (dcs.ExtJoinRules): исполненных и
// наборов схем ("code_raw") и из текста модулей. Не больше extRulesMax.
func extCodeRules(c any, need []any, static []string) []any {
	var qs []dcs.ExtQuery
	for _, r := range jlist(orList(jget(c, "code_raw"))) {
		if p := jlist(orList(r)); len(p) == 2 {
			qs = append(qs, dcs.ExtQuery{Name: pyStr(p[0]), Text: pyStr(p[1])})
		}
	}
	for _, q := range static {
		qs = append(qs, dcs.ExtQuery{Text: q})
	}
	out := []any{}
	for _, r := range dcs.ExtJoinRules(qs, extNeedNames(need)) {
		if len(out) >= extRulesMax {
			break
		}
		out = append(out, r)
	}
	return out
}

// extLiteral – литерал BSL (с кавычками) → текст строки: «|» в начале строк продолжения – нет, комментарии – нет, «""» –
// кавычка.
func extLiteral(lit string) string {
	s := lit[1 : len(lit)-1]
	lines := strings.Split(s, "\n")
	out := lines[:1]
	for _, ln := range lines[1:] {
		if m := reExtLitLine.Search(ln); m != nil {
			out = append(out, ln[m.End(0):])
		}
	}
	return strings.ReplaceAll(strings.Join(out, "\n"), `""`, `"`)
}

// cfLinkWords – слова запросов кода во входе модели – в tokens (поля таблиц входа) → текст для реквизитов
// справочников по ссылке (cfRefAttrs).
func cfLinkWords(links []string, tokens map[string]bool) string {
	for _, l := range links {
		for _, m := range reCfWord.FindIter(l) {
			tokens[py.Lower(m.Group(0))] = true
		}
	}
	if len(links) == 0 {
		return ""
	}
	return "\n" + strings.Join(links, "\n")
}
