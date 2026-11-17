// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/look.py
//
// Выжимка сценария формы для агента-аналитика – данные журнала этапов, разложенные по элементам формы, реквизитам
// объекта, опциям и событиям формы. Здесь пока – помощники проведения «как пользователь» (logic.post_as_user): этапы
// проведения, без чего 1С не проведёт (поля шапки, колонки строк, табличные части без строк), что пользователь вводит в
// строку и в поле текущих данных таблицы.
package forms

import (
	"slices"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// проведение – второй сценарий выжимки (add_post)
const lookPost = "Провести: " // приставка этапов проведения в events

var lookEmpty = []any{"пустая ссылка", "пустая дата", "«»", "0", "Неопределено"}

// Posting – _posting: этапы журнала под «Проведение» (сам этап и вложенные).
func Posting(jr *Journal) map[int]bool {
	st := items(idx(jr.J, "stages"))
	out := map[int]bool{}
	for i := range st {
		for p := any(i); p != nil; {
			s := st[pyI(jint(p), len(st))]
			if pyEq(idx(s, "name"), "Проведение") && pyEq(idx(s, "kind"), "платформа") {
				out[i] = true
				break
			}
			p = get(s, "parent")
		}
	}
	return out
}

// PostingSorted – номера этапов проведения по возрастанию.
func PostingSorted(jr *Journal) []int {
	var out []int
	for i := range Posting(jr) {
		out = append(out, i)
	}
	slices.Sort(out)
	return out
}

var reNotFilled = pyre.MustCompile(`^\s*[«"]?(.+?)[»"]?\s+не\s+заполнен`, pyre.I)

// Blockers – blockers: без чего 1С не проведёт – поля объекта из сообщений проверки при проведении «... не
// заполнено» (платформы или кода, который прочитал только пустое значение или не читал поле, а сообщил наверняка)
// → имена реквизитов.
func Blockers(jr *Journal, m *meta.Meta) []string {
	post := Posting(jr)
	names := map[string]string{}
	if m != nil && m.Attrs != nil {
		for n := range m.Attrs.All() {
			names[py.Lower(n)] = n
		}
		for n, a := range m.Attrs.All() {
			if a.Synonym != "" {
				names[py.Lower(a.Synonym)] = n
			}
		}
	}
	vals := map[string][]any{}
	for _, r := range items(get(jr.J, "reads")) {
		c := jint(at(r, 0))
		if pyEq(at(r, 1), "attr") && c >= 0 && post[jr.StageOf[pyI(c, len(jr.StageOf))]] {
			k := pyStr(at(r, 2))
			xs := vals[k]
			if !containsEq(xs, at(r, 5)) {
				xs = append(xs, at(r, 5))
			}
			vals[k] = xs
		}
	}
	var out []string
	for _, e := range jr.Events {
		d := evData(e)
		if evKind(e) != "message" || !post[evStage(e)] || !truthy(get(d, "field")) {
			continue
		}
		field := pyStr(idx(d, "field"))
		if strings.Contains(field, "[") || reItemField.Match(py.Strip(field)) != nil {
			continue // поле строки табличной части («Товары[0].Склад», текущие данные таблицы) – не шапка
		}
		text := ""
		if x := or(get(d, "text"), get(d, "tpl")); truthy(x) {
			text = pyStr(x)
		}
		parts := strings.Split(field, ".")
		n := names[py.Lower(parts[len(parts)-1])]
		if n == "" {
			// поле сообщения – реквизит формы, а не объекта: реквизит – по тексту до «не заполнен...», его синониму
			// или имени
			if mm := reNotFilled.Match(text); mm != nil {
				n = names[py.Lower(py.Strip(mm.Group(1)))]
			}
		}
		if n == "" || slices.Contains(out, n) || !strings.Contains(py.Lower(text), "не заполн") {
			continue
		}
		nl := py.Lower(n)
		vs, read := vals[nl]
		subset := len(vs) > 0
		for _, x := range vs {
			subset = subset && containsEq(lookEmpty, x)
		}
		if pyEq(get(d, "how"), "проверка заполнения") && !evMaybe(e) || subset || !evMaybe(e) && !read {
			out = append(out, n)
		}
	}
	return out
}

func containsEq(xs []any, x any) bool {
	for _, y := range xs {
		if pyEq(x, y) {
			return true
		}
	}
	return false
}

// сообщение проверки о колонке строки (БСП ОбщегоНазначенияКлиентСервер.ТекстОшибкиЗаполнения): «Не заполнена
// колонка "Номенклатура" в строке 1 списка "Продукция"»
var reRowMsg = pyre.MustCompile(`не\s+заполнен\w*\s+колонка\s+["«](?P<col>[^"»]+)["»]\s+в\s+строке\s+\d+\s+`+
	`(?:списка|табличной\s+части)\s+["«](?P<ts>[^"»]+)["»]`, pyre.I)

// поле сообщения – колонка строки: путь к строке табличной части («Товары[0].Склад», «Объект.Товары[0].Склад») или
// текущая строка таблицы формы («Элементы.Товары.ТекущиеДанные.Склад»)
var (
	reRowField  = pyre.MustCompile(`^(?:(?:объект|object)\.)?(?P<ts>[^\W\d][\w]*)\[\d+\]\.(?P<col>[^\W\d][\w]*)$`, pyre.I)
	reItemField = pyre.MustCompile(`^(?:элементы|items)\.(?P<item>[^\W\d][\w]*)\.(?:текущиеданные|currentdata)\.`+
		`(?P<col>[^\W\d][\w]*)$`, pyre.I)
)

func dataPath(it *base.FormItem) string {
	if it == nil || it.XML == nil {
		return ""
	}
	v, _ := it.XML.Get("DataPath")
	return v
}

// tsEntry – табличная часть по ключу: имя и метаданные.
type tsEntry struct {
	name string
	ts   *meta.TS
}

// fieldColumn – _field_column: поле сообщения → (табличная часть, колонка) по именам метаданных; таблица формы – по
// пути данных её элемента; не колонка строки – ok=false.
func fieldColumn(field any, tss map[string]tsEntry, form *base.FormModel) (string, string, bool) {
	f := ""
	if truthy(field) {
		f = pyStr(field)
	}
	f = py.Strip(f)
	m := reRowField.Match(f)
	ts := ""
	if m != nil {
		ts = py.Lower(m.Named("ts"))
	} else {
		m = reItemField.Match(f)
		var it *base.FormItem
		if m != nil && form != nil && form.Items != nil {
			it, _ = form.Items.Get(py.Lower(m.Named("item")))
		}
		var head string
		head, ts, _ = strings.Cut(py.Lower(dataPath(it)), ".")
		if m == nil || (head != "объект" && head != "object") || ts == "" || strings.Contains(ts, ".") {
			return "", "", false
		}
	}
	col := m.Named("col")
	x, ok := tss[ts]
	if !ok {
		// таблица значений – реквизит формы (кросс-таблица): колонка – как в поле
		if form == nil || !FormTable(form, ts) {
			return "", "", false
		}
		a, ok := form.Attrs.Get(ts)
		if !ok {
			py.Throw("KeyError", py.ReprStr(ts))
		}
		for _, c := range a.Cols {
			if py.Lower(c.Name) == py.Lower(col) {
				return a.Name, c.Name, true
			}
		}
		return a.Name, col, true
	}
	if x.ts != nil && x.ts.Cols != nil {
		for c := range x.ts.Cols.All() {
			if py.Lower(c) == py.Lower(col) {
				return x.name, c, true
			}
		}
	}
	return "", "", false
}

// RowBlockers – row_blockers: без чего 1С не проведёт в строках: сообщения проверки при проведении (не «при
// некоторых данных») о колонке строки → [(ТЧ, колонка)].
func RowBlockers(jr *Journal, m *meta.Meta, form *base.FormModel) [][2]string {
	post := Posting(jr)
	tss, names := map[string]tsEntry{}, map[string]tsEntry{}
	if m != nil && m.TS != nil {
		for n, x := range m.TS.All() {
			names[py.Lower(n)] = tsEntry{n, x}
			for _, key := range []string{n, x.Synonym} {
				if key != "" {
					tss[py.Lower(key)] = tsEntry{n, x}
				}
			}
		}
	}
	var out [][2]string
	for _, e := range jr.Events {
		if evKind(e) != "message" || !post[evStage(e)] || evMaybe(e) {
			continue
		}
		d := evData(e)
		var hit [2]string
		ok := false
		if fs, isS := get(d, "field").(string); isS {
			hit[0], hit[1], ok = fieldColumn(fs, names, form)
		}
		if !ok {
			text := ""
			if t := get(d, "text"); truthy(t) {
				text = pyStr(t)
			}
			if mm := reRowMsg.Search(text); mm != nil {
				if x, has := tss[py.Lower(py.Strip(mm.Named("ts")))]; has {
					want := py.Lower(py.Strip(mm.Named("col")))
					if x.ts.Cols != nil {
						for c, a := range x.ts.Cols.All() {
							if want == py.Lower(c) || want == py.Lower(a.Synonym) {
								hit, ok = [2]string{x.name, c}, true
								break
							}
						}
					}
				}
			}
		}
		if ok && !slices.Contains(out, hit) {
			out = append(out, hit)
		}
	}
	return out
}

// NoRows – no_rows: табличные части, без строк которых 1С не проведёт (поле сообщения проверки – сама табличная
// часть или таблица значений формы) → имена.
func NoRows(jr *Journal, m *meta.Meta, form *base.FormModel) []string {
	post := Posting(jr)
	tss := py.NewDict[string, string]()
	if m != nil && m.TS != nil {
		for n := range m.TS.All() {
			tss.Set(py.Lower(n), n)
		}
	}
	if form != nil && form.Attrs != nil {
		for k, a := range form.Attrs.All() {
			if !a.Main && !tss.Has(k) && FormTable(form, k) {
				tss.Set(k, a.Name)
			}
		}
	}
	var out []string
	for _, e := range jr.Events {
		d := evData(e)
		if evKind(e) != "message" || !post[evStage(e)] || !truthy(get(d, "field")) || evMaybe(e) {
			continue
		}
		key := py.Lower(reObjPrefix.Sub("", py.Strip(pyStr(idx(d, "field"))), 0))
		if t, ok := tss.Get(key); ok && t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// FormTable – form_table: реквизит формы name – таблица значений, которую форма показывает таблицей.
func FormTable(form *base.FormModel, name string) bool {
	if form.Attrs == nil {
		return false
	}
	a, ok := form.Attrs.Get(py.Lower(name))
	if !ok || a == nil {
		return false
	}
	vt := false
	for _, t := range a.Types {
		vt = vt || strings.Contains(py.Lower(t), "valuetable")
	}
	if !vt || form.Items == nil {
		return false
	}
	for _, it := range form.Items.All() {
		if it.Tag == "Table" && py.Lower(dataPath(it)) == py.Lower(name) {
			return true
		}
	}
	return false
}

// RowInput – row_input: строка табличной части ts, которую вводит пользователь перед «Провести»: колонки, которые
// проверит 1С (checked – «ТЧ.Колонка» после исключений кода; nil – обязательные колонки с полем на форме), и
// обязательные числовые колонки с полем на форме; по порядку полей таблицы на форме; число – 1, остальное –
// «заполнено» → {колонка: значение}.
func RowInput(m *meta.Meta, form *base.FormModel, ts string, checked []string) D {
	out := newD()
	if m == nil || m.TS == nil {
		return out
	}
	x, ok := m.TS.Get(ts)
	if !ok {
		return out
	}
	order := map[string]int{}
	for _, it := range form.Items.All() {
		head, rest, _ := strings.Cut(py.Lower(dataPath(it)), ".")
		t, c, _ := strings.Cut(rest, ".")
		if (head == "объект" || head == "object") && t == py.Lower(ts) && c != "" && !strings.Contains(c, ".") &&
			it.Tag != "LabelField" {
			if _, ok := order[c]; !ok {
				order[c] = len(order)
			}
		}
	}
	tm := x.Cols
	if tm == nil {
		tm = py.NewDict[string, *meta.Attr]()
	}
	need := py.NewDict[string, string]()
	for c, a := range tm.All() {
		_, inOrder := order[py.Lower(c)]
		if a.Required && inOrder && (checked == nil || slices.Equal(a.Types, []string{"xs:decimal"})) {
			need.Set(py.Lower(c), c)
		}
	}
	for _, s := range checked {
		t, c, _ := strings.Cut(s, ".")
		if py.Lower(t) != py.Lower(ts) || c == "" {
			continue
		}
		for n := range tm.All() {
			if py.Lower(n) == py.Lower(c) {
				if !need.Has(py.Lower(n)) {
					need.Set(py.Lower(n), n)
				}
				break
			}
		}
	}
	cols := need.Values()
	ord := func(c string) int {
		if v, ok := order[py.Lower(c)]; ok {
			return v
		}
		return len(order)
	}
	slices.SortStableFunc(cols, func(a, b string) int { return ord(a) - ord(b) })
	for _, c := range cols {
		var v any = "заполнено"
		if a, ok := tm.Get(c); ok && a != nil && slices.Equal(a.Types, []string{"xs:decimal"}) {
			v = 1
		}
		out.Set(c, v)
	}
	return out
}

// CurrentField – current_field: поле ввода текущих данных таблицы формы с табличной частью ts для колонки col →
// имя элемента | "".
func CurrentField(form *base.FormModel, ts, col string) string {
	tbls := map[string]bool{}
	for k, it := range form.Items.All() {
		p := py.Lower(dataPath(it))
		if it.Tag == "Table" && (p == "объект."+py.Lower(ts) || p == "object."+py.Lower(ts)) {
			tbls[k] = true
		}
	}
	for _, it := range form.Items.All() {
		if it.Tag != "InputField" {
			continue
		}
		if m := reItemField.Match(py.Strip(dataPath(it))); m != nil && tbls[py.Lower(m.Named("item"))] &&
			py.Lower(m.Named("col")) == py.Lower(col) {
			return it.Name
		}
	}
	return ""
}
