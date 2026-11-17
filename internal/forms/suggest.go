// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/suggest.py
package forms

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Правдоподобные данные примера от модели – для отчёта, который 1С строит по набору записей (структура вида бюджета):
// мастер придумывает их сам при первой сборке. Модель даёт план (записи справочников палитры, шаги в форме владельца
// набора, суммы полей регистров), записи делает 1С. Здесь – вход модели и проверка ответа, без сети.

const (
	SuggestVersion  = 4  // правка промпта, входа или схемы – новая версия: старые ответы в кеше не берутся
	suggestPalKids  = 12 // строк палитры под группой во входе
	suggestMaxItems = 8  // записей справочника на пример: больше – формирование не укладывается в бюджет исполнителя
)

// SuggestSystem – системный промпт модели.
const SuggestSystem = "Ты придумываешь правдоподобный пример данных для отчёта 1С, чтобы аналитик увидел отчёт таким, каким он " +
	"бывает в настоящей компании. Тебе дают отчёт; его структуру – из чего 1С строит строки и колонки (дерево строк); " +
	"палитру «Новые элементы» – что 1С позволяет добавить в структуру (дерево подписей); у строк структуры в " +
	"[можно: " + ellipsis + "] – какие группы палитры 1С примет в эту строку; группы палитры, в которых лежат " +
	"записи справочников – их можно придумать свои (g" + ellipsis + "); и поля сумм регистров, которые отчёт выводит.\n" +
	"\n" +
	"Выбери одну типичную, понятную задачу для этого отчёта (например, бюджет доходов и расходов небольшой сети кофеен на " +
	"месяц) и придумай под неё:\n" +
	"- task – задача одной фразой;\n" +
	"- catalogs – записи справочников по группам палитры: group – подпись группы как во входе, items – названия, как их " +
	"пишут в настоящей базе (без номеров и кавычек); всего 6–8 записей на весь пример – самые показательные;\n" +
	"- steps – как перестроить структуру, по шагам, как сделал бы аналитик в форме: {\"do\": \"delete\", \"target\": подпись " +
	"строки структуры} – убрать строку; {\"do\": \"add\", \"under\": подпись строки структуры или метка, \"item\": путь подписей " +
	"в палитре ([\"Группа\"], [группа палитры, придуманная запись], [\"Измерение\", \"Период\", \"Месяц\"]), \"name\": подпись " +
	"новой строки или \"\", \"label\": метка новой строки для следующих шагов или \"\"}. Неиспользуемые поля шага – \"\" или []. " +
	"Добавляй только то, что есть в палитре, и только под строку, у которой эта группа палитры есть в [можно: " + ellipsis + "], или " +
	"под строку, добавленную раньше (метка) и куда такое кладут по смыслу. Если перечисляешь записи сами, убери строку, " +
	"которая выводит их все сразу. Группируй записи по смыслу (например, «Доходы» и «Расходы»). Разбивку по периоду клади " +
	"в саму колонку (под существующую строку колонки), а не рядом с ней;\n" +
	"- amounts – значения полей регистров: для каждой придуманной записи справочника – по каждому полю из входа (item – " +
	"запись, field – поле, как во входе, value – число). Суммы в разных валютах – одна и та же сумма в рублях за период " +
	"отчёта, круглая (без копеек или с круглыми копейками); количество – правдоподобное число единиц; доходы и расходы – в " +
	"разумной пропорции.\n" +
	"\n" +
	"Правила:\n" +
	"- Только подписи и поля из входа; ничего не придумывай про устройство 1С.\n" +
	"- Названия – по-русски, как в настоящей базе, без слов «пример», «тест», «демо»."

const suggestStep = `{"type": "object", "additionalProperties": false, ` +
	`"required": ["do", "under", "item", "target", "name", "label"], ` +
	`"properties": {"do": {"type": "string", "enum": ["add", "delete"]}, "under": {"type": "string"}, ` +
	`"item": {"type": "array", "items": {"type": "string"}}, "target": {"type": "string"}, ` +
	`"name": {"type": "string"}, "label": {"type": "string"}}}`

const suggestSchema = `{"type": "object", "additionalProperties": false, "required": ["task", "catalogs", "steps", "amounts"], ` +
	`"properties": {"task": {"type": "string"}, "catalogs": {"type": "array", "items": {` +
	`"type": "object", "additionalProperties": false, "required": ["group", "items"], ` +
	`"properties": {"group": {"type": "string"}, "items": {"type": "array", "items": {"type": "string"}}}}}, ` +
	`"steps": {"type": "array", "items": ` + suggestStep + `}, ` +
	`"amounts": {"type": "array", "items": {"type": "object", "additionalProperties": false, ` +
	`"required": ["item", "field", "value"], "properties": {"item": {"type": "string"}, "field": {"type": "string"}, ` +
	`"value": {"type": "number"}}}}}}`

// SuggestSchema – SCHEMA: схема ответа модели (новый словарь на вызов).
func SuggestSchema() D { return asD(mustLoads(suggestSchema)) }

var (
	reSgRefID  = pyre.MustCompile(`ref:([^:]+):`, 0)
	reSgPres   = pyre.MustCompile(`«([^«»]+)»`, 0)
	reSgLabel  = pyre.MustCompile(`^g\d+\s+`, 0)
	reSgSpaces = pyre.MustCompile(`\s+`, 0)
)

// sgStr – строковое значение под метод строки meth: иное – AttributeError, как у Python.
func sgStr(v any, meth string) string {
	s, ok := v.(string)
	if !ok {
		py.Throw("AttributeError", "'"+typeName(v)+"' object has no attribute '"+meth+"'")
	}
	return s
}

// sgRe – строка под функцию re: иное – TypeError, как у Python.
func sgRe(v any) string {
	s, ok := v.(string)
	if !ok {
		py.Throw("TypeError", "expected string or bytes-like object, got '"+typeName(v)+"'")
	}
	return s
}

// sgIter – for x in v без «or ()»: не итерируемое – TypeError, как у Python.
func sgIter(v any) []any {
	switch v.(type) {
	case L, []any, Tuple, []string, D, string:
		return items(v)
	}
	py.Throw("TypeError", "'"+typeName(v)+"' object is not iterable")
	return nil
}

// sgKey – ключ словаря-результата (подписи и ключи вопросов – строки).
func sgKey(v any) string {
	s, ok := v.(string)
	if !ok {
		py.Throw("TypeError", "ключ не строка: "+typeName(v))
	}
	return s
}

// SuggestQuestions – questions: все вопросы плана сборки мастера.
func SuggestQuestions(plan D) L {
	out := newL()
	for _, s := range items(get(plan, "steps")) {
		out.Append(items(get(s, "items"))...)
	}
	for _, g := range items(get(plan, "more")) {
		out.Append(items(get(g, "items"))...)
	}
	out.Append(items(get(plan, "other"))...)
	return out
}

// SuggestTarget – target: набор записей, по которому 1С строит лист и который правят в форме владельца, – ещё не
// заданный → вопрос records: | nil.
func SuggestTarget(plan, answers D) any {
	for _, q := range *SuggestQuestions(plan) {
		k := sgStr(idx(q, "key"), "startswith")
		if strings.HasPrefix(k, "records:") && truthy(get(q, "editor")) && !(answers != nil && answers.Has(k)) {
			return q
		}
	}
	return nil
}

// sgRefTypes – _ref_types: записи примера по ссылке, прочитанные сборкой: представление → «Вид.Объект».
func sgRefTypes(plan D) D {
	out := newD()
	for _, q := range *SuggestQuestions(plan) {
		rec := or(get(q, "record"), newD())
		m := reSgRefID.Match(sgRe(or(get(rec, "id"), "")))
		pres := reSgPres.FindAll(sgRe(or(get(rec, "label"), "")))
		if m != nil && len(pres) > 0 && !out.Has(pres[len(pres)-1]) {
			out.Set(pres[len(pres)-1], m.Group(1))
		}
	}
	return out
}

// SuggestCatalogGroups – catalog_groups: группы палитры, под которыми – записи справочника базы примера: {подпись
// группы: «Вид.Объект»}; proper(тип ссылки) → «Вид.Объект» | "" (None).
func SuggestCatalogGroups(plan, view D, proper func(string) string) D {
	types, out := sgRefTypes(plan), newD()
	for _, r := range items(get(or(get(view, "palette"), newD()), "rows")) {
		for _, k := range items(get(r, "kids")) {
			title, _ := get(k, "title").(string)
			t, _ := types.Get(title)
			obj := ""
			if ts, _ := t.(string); ts != "" {
				obj = proper(ts)
			}
			if obj != "" {
				out.Set(sgKey(idx(r, "title")), obj)
				break
			}
		}
	}
	return out
}

// SuggestRegisterFields – register_fields: поля чисел записей регистров, прочитанных при формировании: {«Регистр»:
// [подпись поля]}.
func SuggestRegisterFields(plan D) D {
	out := newD()
	for _, q := range *SuggestQuestions(plan) {
		rec := or(get(q, "record"), newD())
		if !strings.HasPrefix(sgStr(or(get(rec, "id"), ""), "startswith"), "reg:") ||
			!pyEq(get(or(get(q, "type"), newD()), "kind"), "num") {
			continue
		}
		reg := get(or(get(q, "group"), newD()), "label")
		if !truthy(reg) {
			id := sgStr(idx(rec, "id"), "split")
			reg, _, _ = strings.Cut(py.Slice(id, 4, py.Len(id)), "[")
		}
		fields := setdefaultL(out, sgKey(reg))
		if lab := get(q, "label"); !slices.ContainsFunc(*fields, func(y any) bool { return pyEq(y, lab) }) {
			fields.Append(lab)
		}
	}
	return out
}

// sgTree – _tree: дерево подписей строк; limit < 0 – без предела; can – {путь строки: [подписи групп палитры, которые
// 1С туда примет]}, nil – None (палитра: под группой не больше suggestPalKids строк).
func sgTree(rows any, d int, out *[]string, limit int, can D) {
	rs := items(rows)
	pad := strings.Repeat("  ", d)
	for i, r := range rs {
		if limit >= 0 && i >= limit {
			*out = append(*out, pad+ellipsis+" ещё "+strconv.Itoa(len(rs)-limit))
			break
		}
		var ok any
		if can != nil {
			if p, isS := or(get(r, "path"), "").(string); isS {
				ok, _ = can.Get(p)
			}
		}
		line := pad + "- " + pyStr(get(r, "title"))
		if truthy(get(r, "info")) {
			line += " (" + pyStr(idx(r, "info")) + ")"
		}
		if truthy(ok) {
			var ts []string
			for _, t := range items(ok) {
				s, isS := t.(string)
				if !isS {
					py.Throw("TypeError", "sequence item "+strconv.Itoa(len(ts))+": expected str instance, "+
						typeName(t)+" found")
				}
				ts = append(ts, s)
			}
			line += " [можно: " + strings.Join(ts, ", ") + "]"
		}
		*out = append(*out, line)
		kid := -1
		if can == nil {
			kid = suggestPalKids
		}
		sgTree(get(r, "kids"), d+1, out, kid, can)
	}
}

// SuggestCanTitles – can_titles: что форма примет в строку структуры (идентификаторы строк палитры,
// canvas.records_can) → подписи верхних групп палитры: {путь строки: [подписи]}.
func SuggestCanTitles(view, can D) D {
	top := map[string]any{}
	var walk func(rows, head any)
	walk = func(rows, head any) {
		for _, r := range items(rows) {
			h := head
			if !truthy(h) {
				h = idx(r, "title")
			}
			top[keyOf(idx(r, "id"))] = h
			walk(get(r, "kids"), h)
		}
	}
	walk(get(or(get(view, "palette"), newD()), "rows"), nil)
	out := newD()
	if can == nil {
		return out
	}
	for _, p := range can.Keys() {
		if p == "" {
			continue
		}
		ids, _ := can.Get(p)
		ts, seen := newL(), map[string]bool{}
		for _, i := range sgIter(ids) {
			t, ok := top[keyOf(i)]
			if !ok || seen[keyOf(t)] {
				continue
			}
			seen[keyOf(t)] = true
			ts.Append(t)
		}
		out.Set(p, ts)
	}
	return out
}

// SuggestModelInput – model_input: → (system, user, ctx проверки); can – что форма примет в строки структуры
// (SuggestCanTitles), nil – нет.
func SuggestModelInput(title any, view D, groups any, regs D, can D) (string, string, D) {
	st := or(get(view, "struct"), newD())
	lines := []string{"Отчёт: " + pyStr(title), "", "Структура (" + pyStr(or(get(st, "title"), "строки")) + "):"}
	if can == nil || can.Len() == 0 {
		can = newD()
	}
	sgTree(get(st, "rows"), 0, &lines, -1, can)
	pal := or(get(view, "palette"), newD())
	lines = append(lines, "", "Палитра «"+pyStr(or(get(pal, "title"), "Новые элементы"))+"»:")
	sgTree(get(pal, "rows"), 0, &lines, -1, nil)
	if truthy(groups) {
		lines = append(lines, "", "Группы палитры с записями справочников – их можно придумать:")
		for i, g := range sgIter(groups) {
			lines = append(lines, "g"+strconv.Itoa(i+1)+" «"+pyStr(g)+"»")
		}
	}
	if truthy(regs) {
		lines = append(lines, "", "Поля сумм регистров в отчёте:")
		for _, r := range regs.Keys() {
			fs, _ := regs.Get(r)
			var q []string
			for _, f := range sgIter(fs) {
				q = append(q, "«"+pyStr(f)+"»")
			}
			lines = append(lines, "«"+r+"»: "+strings.Join(q, ", "))
		}
	}
	gs := lOf(sgIter(groups))
	if regs == nil {
		py.Throw("AttributeError", "'NoneType' object has no attribute 'values'")
	}
	fields := newL()
	for _, r := range regs.Keys() {
		fs, _ := regs.Get(r)
		fields.Append(sgIter(fs)...)
	}
	return SuggestSystem, strings.Join(lines, "\n"), newD("groups", gs, "fields", fields)
}

// SuggestLabel – label: подпись группы палитры, как её пишет модель: во входе группы – «g1 «Статьи бюджетов»», модель
// отвечает то «Статьи бюджетов», то подписью целиком (15.10.2026 на тесте продукта так отброшены все записи плана) →
// «Статьи бюджетов».
func SuggestLabel(text any) string {
	s := ""
	if truthy(text) {
		s = sgStr(text, "strip")
	}
	return stripChars(reSgLabel.Sub("", py.Strip(s), 0), " «»\"")
}

// SuggestCheck – check: ответ модели → только известные группы и поля, непустые названия, шаги add / delete, суммы > 0.
func SuggestCheck(answer, ctx D) D {
	groups := newD()
	for _, g := range items(get(ctx, "groups")) {
		groups.Set(SuggestLabel(g), g)
	}
	fields := map[string]bool{}
	for _, f := range items(get(ctx, "fields")) {
		fields[keyOf(f)] = true
	}
	cats := newL()
	for _, c := range items(get(answer, "catalogs")) {
		var xs []string
		seen := map[string]bool{}
		for _, x := range items(get(c, "items")) {
			s := stripChars(reSgSpaces.Sub(" ", sgRe(x), 0), " «»\"")
			if s != "" && !seen[s] {
				seen[s] = true
				xs = append(xs, s)
			}
		}
		if len(xs) > suggestMaxItems {
			xs = xs[:suggestMaxItems]
		}
		group, _ := groups.Get(SuggestLabel(get(c, "group")))
		if truthy(group) && len(xs) > 0 {
			cats.Append(newD("group", group, "items", strs(xs)))
		}
	}
	steps := newL()
	for _, s := range items(get(answer, "steps")) {
		if do := get(s, "do"); pyEq(do, "add") || pyEq(do, "delete") {
			st := newD()
			for _, k := range []string{"do", "under", "item", "target", "name", "label"} {
				st.Set(k, get(s, k))
			}
			steps.Append(st)
		}
	}
	if len(*steps) > 60 {
		steps = newL((*steps)[:60]...)
	}
	named := map[string]bool{}
	for _, c := range *cats {
		for _, x := range items(get(c, "items")) {
			named[x.(string)] = true
		}
	}
	amounts := newL()
	for _, a := range items(get(answer, "amounts")) {
		v := get(a, "value")
		n, isN := numOf(v)
		if !isN || !(n.V > 0) || !fields[keyOf(get(a, "field"))] {
			continue
		}
		it := ""
		if x := get(a, "item"); truthy(x) {
			it = sgStr(x, "strip")
		}
		if !named[py.Strip(it)] {
			continue
		}
		amounts.Append(newD("item", py.Strip(it), "field", idx(a, "field"), "value", py.RoundN(n.V, 2)))
	}
	task := ""
	if x := get(answer, "task"); truthy(x) {
		task = sgStr(x, "strip")
	}
	return newD("task", py.Strip(task), "catalogs", cats, "steps", steps, "amounts", amounts)
}

// SuggestAmountAnswers – amount_answers: суммы плана → ответы sample:... полей записей регистров: запись регистра
// относится к записи справочника, если та – значение её измерения (в id записи «Измерение=Название»); записей у
// одной – поровну.
func SuggestAmountAnswers(plan D, amounts any) D {
	out, by := newD(), map[string]L{}
	pair := func(a any) string { return keyOf(idx(a, "item")) + "\x00" + keyOf(idx(a, "field")) }
	for _, q := range *SuggestQuestions(plan) {
		rec := or(get(q, "record"), newD())
		rid := sgStr(or(get(rec, "id"), ""), "startswith")
		if !strings.HasPrefix(rid, "reg:") || !pyEq(get(or(get(q, "type"), newD()), "kind"), "num") {
			continue
		}
		for _, a := range sgIter(amounts) {
			if !pyEq(get(q, "label"), idx(a, "field")) {
				continue
			}
			re := pyre.MustCompile("="+pyre.Escape(sgRe(idx(a, "item")))+`[,\]]`, 0)
			if re.Search(rid) != nil {
				k := pair(a)
				if by[k] == nil {
					by[k] = newL()
				}
				by[k].Append(idx(q, "key"))
			}
		}
	}
	for _, a := range sgIter(amounts) {
		keys := by[pair(a)]
		if keys == nil {
			continue
		}
		for _, k := range *keys {
			out.Set(sgKey(k), py.RoundN(num(idx(a, "value")).Div(I(len(*keys))).V, 2))
		}
	}
	return out
}
