// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/reference/shotmerge.py
//
// Эталон формы из form-shot: структура из клиента тестирования (<режим>.elements.json) + прямоугольники из UI
// Automation кадров (<режим>.uia.txt, <режим>.<Страница>.uia.txt) – слияние для сверки исполнителя с 1С. Merge дописывает
// у элементов ui, shown, why, в корень – frames, extra, summary, и возвращает строки сводки – как Python.
//
// Отличие от Python: координаты и номера узлов UI Automation – int64 (за пределами – OverflowError, у Python – длинное
// целое); на таких входах кадра не бывает.
package reference

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	reHeaderButton = pyre.MustCompile(`^Получить ссылку`, 0)
	reShotWS       = pyre.MustCompile("[\\s\u00a0\u202f]+", 0)
	rePageCount    = pyre.MustCompile(` \(\d*\)$`, 0)
	reUIARect      = pyre.MustCompile(`(-?\d+),(-?\d+) (\d+)x(\d+)`, 0)
)

// norm – текст для сравнения: без регистра, пробелов (в т.ч. неразрывных) и двоеточия подписи в конце.
func norm(s any) string {
	return strings.TrimRight(py.Lower(reShotWS.Sub("", strOr(s), 0)), ":")
}

// pageKey – заголовок закладки без счётчика « (N)», который рисует платформа.
func pageKey(s any) string {
	return py.Lower(rePageCount.Sub("", py.Strip(strOr(s)), 0))
}

// strOr – str(s or "").
func strOr(s any) string {
	if !truthy(s) {
		return ""
	}
	return str(s)
}

// orEmpty – v or "" (значение как есть, если истинно).
func orEmpty(v any) any {
	if !truthy(v) {
		return ""
	}
	return v
}

// orSeq – v or [] для обхода.
func orSeq(v any) any {
	if !truthy(v) {
		return []any{}
	}
	return v
}

// orDict – v or {} для .get.
func orDict(v any) any {
	if !truthy(v) {
		return py.NewDict[string, any]()
	}
	return v
}

func isStr(v any, s string) bool {
	x, ok := v.(string)
	return ok && x == s
}

// isFalse – v is False.
func isFalse(v any) bool {
	b, ok := v.(bool)
	return ok && !b
}

func newD(kv ...any) D {
	d := py.NewDict[string, any]()
	for i := 0; i < len(kv); i += 2 {
		d.Set(kv[i].(string), kv[i+1])
	}
	return d
}

// copy – dict(m).
func (m *omap) copy() *omap {
	out := newOmap()
	for i, k := range m.keys {
		out.set(k, m.vals[i])
	}
	return out
}

// ---------- UI Automation ----------

type uiaNode struct {
	i, parent     int64
	typ           string
	rect          []int64 // nil – нет прямоугольника
	offscreen     bool
	name          string
	value, toggle any // nil – «-»
	help          string
	kids          []int64
}

type uiaTree struct {
	size  []int64 // nil – None
	nodes map[int64]*uiaNode
	err   string // "" – нет ошибки (None и пустой текст ведут себя одинаково)
}

func toI64(s string) int64 {
	switch x := py.IntFromStr(s).(type) {
	case int64:
		return x
	}
	py.Throw("OverflowError", "координата UI Automation вне int64: "+s)
	return 0
}

// readText – Path.read_text(encoding="utf-8"): ошибка декодирования – UnicodeDecodeError, переводы строк \r\n и \r –
// \n; bom – utf-8-sig (BOM в начале снимается).
func readText(path string, bom bool) string {
	b, err := os.ReadFile(path)
	if err != nil {
		py.Throw(osErrType(err), err.Error())
	}
	if bom && len(b) >= 3 && string(b[:3]) == "\xef\xbb\xbf" {
		b = b[3:]
	}
	if e := py.UTF8Error(b); e != nil {
		panic(e)
	}
	s := string(b)
	if strings.Contains(s, "\r") {
		s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	}
	return s
}

// parseUIA – parse_uia: <кадр>.uia.txt → размер кадра и узлы (i, parent, type, rect, offscreen, name, value, toggle,
// help, kids).
func parseUIA(path string) *uiaTree {
	lines := py.SplitLines(readText(path, false))
	head := []string{"error", "пустой файл"}
	if len(lines) > 0 {
		head = strings.Split(lines[0], "\t")
	}
	head = append(head, "", "", "")
	t := &uiaTree{nodes: map[int64]*uiaNode{}}
	if head[0] != "stat" {
		t.err = head[1]
		return t
	}
	if m := reUIARect.Match(head[3]); m != nil {
		t.size = []int64{toI64(m.Group(3)), toI64(m.Group(4))}
	}
	opt := func(v string) any {
		if v == "-" {
			return nil
		}
		return v
	}
	var all []*uiaNode
	for _, line := range lines[1:] {
		r := strings.Split(line, "\t")
		if len(r) < 13 {
			continue
		}
		n := &uiaNode{i: toI64(r[0])}
		n.parent = toI64(r[1])
		n.typ = r[2]
		if m := reUIARect.Match(r[3]); m != nil {
			n.rect = []int64{toI64(m.Group(1)), toI64(m.Group(2)), toI64(m.Group(3)), toI64(m.Group(4))}
		}
		n.offscreen, n.name, n.value, n.toggle, n.help = r[5] == "1", r[8], opt(r[9]), opt(r[10]), r[12]
		all = append(all, n)
	}
	for _, n := range all {
		t.nodes[n.i] = n
	}
	for _, n := range all {
		if p, ok := t.nodes[n.parent]; ok {
			p.kids = append(p.kids, n.i)
		}
	}
	return t
}

// content – _content: узлы формы с прямоугольником в пределах кадра ниже шапки окна, по возрастанию номера.
func content(t *uiaTree) []int64 {
	if t.size == nil {
		return nil
	}
	w, h := t.size[0], t.size[1]
	top, have := int64(0), false
	for _, n := range t.nodes {
		if n.rect != nil && reHeaderButton.Match(n.name) != nil {
			if v := n.rect[1] + n.rect[3]; !have || v > top {
				top, have = v, true
			}
		}
	}
	top += 8
	keys := make([]int64, 0, len(t.nodes))
	for i := range t.nodes {
		keys = append(keys, i)
	}
	slices.Sort(keys)
	var out []int64
	for _, i := range keys {
		r := t.nodes[i].rect
		if r != nil && !t.nodes[i].offscreen && r[2] > 0 && r[3] > 0 && r[0] >= -2 && r[1] >= -2 && r[0] < w && r[1] < h &&
			r[1]+r[3] > top {
			out = append(out, i)
		}
	}
	return out
}

func ancestors(nodes map[int64]*uiaNode, i int64) []int64 {
	var out []int64
	for {
		n, ok := nodes[i]
		if !ok {
			return out
		}
		if _, ok := nodes[n.parent]; !ok {
			return out
		}
		i = n.parent
		out = append(out, i)
	}
}

func ints(r []int64) []any {
	out := make([]any, len(r))
	for k, v := range r {
		out[k] = v
	}
	return out
}

// unionRects – _union: охват прямоугольников [x, y, w, h] (пустые не в счёт); нет – nil.
func unionRects(rects []any) any {
	var rs [][]any
	for _, r := range rects {
		if truthy(r) {
			rs = append(rs, list(r))
		}
	}
	if len(rs) == 0 {
		return nil
	}
	at := func(r []any, k int) int64 { return r[k].(int64) }
	x0, y0, x1, y1 := at(rs[0], 0), at(rs[0], 1), at(rs[0], 0)+at(rs[0], 2), at(rs[0], 1)+at(rs[0], 3)
	for _, r := range rs[1:] {
		x0, y0 = min(x0, at(r, 0)), min(y0, at(r, 1))
		x1, y1 = max(x1, at(r, 0)+at(r, 2)), max(y1, at(r, 1)+at(r, 3))
	}
	return []any{x0, y0, x1 - x0, y1 - y0}
}

// ---------- клиент тестирования ----------

type pagePair [2]any

// shotRec – элемент в порядке обхода: parent – индекс (-1 – корень), pages – (Страницы, Страница) предков, bar – внутри
// командной панели, menu – подменю, table – таблицы, folded – свёрнутой группы.
type shotRec struct {
	el                       D
	parent                   int
	pages                    []pagePair
	bar, menu, table, folded bool
}

func withPage(pages []pagePair, p pagePair) []pagePair {
	out := make([]pagePair, len(pages), len(pages)+1)
	copy(out, pages)
	return append(out, p)
}

func flatten(items any) []*shotRec {
	var out []*shotRec
	var walk func(lst any, parent int, pages []pagePair, bar, menu, table, folded bool)
	walk = func(lst any, parent int, pages []pagePair, bar, menu, table, folded bool) {
		for _, e := range list(lst) {
			k := len(out)
			rec := &shotRec{parent: parent, pages: pages, bar: bar, menu: menu, table: table, folded: folded}
			out = append(out, rec)
			view := get(e, "view", "")
			rec.el = e.(D)
			kids := orSeq(get(e, "children", nil))
			if isStr(view, "Страницы") {
				for _, pg := range list(kids) {
					j := len(out)
					pr := &shotRec{parent: k, pages: pages, bar: bar, menu: menu, table: table, folded: folded}
					out = append(out, pr)
					ch := orSeq(get(pg, "children", nil))
					pr.el = pg.(D)
					walk(ch, j, withPage(pages, pagePair{item(e, "name"), item(pg, "name")}), bar, menu, table, folded)
				}
			} else {
				walk(kids, k, pages, bar || isStr(view, "Командная панель"), menu || isStr(view, "Подменю"),
					table || isStr(get(e, "kind", nil), "table"), folded || isFalse(get(e, "opened", nil)))
			}
		}
	}
	walk(items, -1, nil, false, false, false, false)
	return out
}

var (
	uiaInput  = map[string]bool{"Edit": true, "ComboBox": true, "Document": true, "Spinner": true}
	uiaText   = map[string]bool{"Text": true, "Hyperlink": true}
	uiaButton = map[string]bool{"Button": true, "Hyperlink": true, "SplitButton": true, "MenuItem": true}
	uiaExtra  = map[string]bool{"Edit": true, "ComboBox": true, "Document": true, "Spinner": true, "Text": true,
		"Hyperlink": true, "Button": true, "SplitButton": true, "MenuItem": true, "CheckBox": true, "Group": true,
		"TabItem": true, "Table": true, "DataGrid": true, "Image": true, "Tab": true, "ToolBar": true}
)

// shotScore – _score: 4 – совпал текст, 3 – подсказка, 2 – значение, 1 – пустое с пустым (по порядку); 0 – не он.
func shotScore(rec *shotRec, n *uiaNode, nodes map[int64]*uiaNode) int {
	s := shotScore1(rec, n, nodes)
	p := nodes[n.parent]
	if s >= 4 && uiaText[n.typ] && p != nil && uiaText[p.typ] && norm(p.name) == norm(n.name) {
		return 3 // ссылка внутри надписи с тем же текстом: элемент – внешняя надпись, её ширина – ширина поля
	}
	return s
}

func shotScore1(rec *shotRec, n *uiaNode, nodes map[int64]*uiaNode) int {
	el := rec.el
	kind, view, t, name := get(el, "kind", nil), get(el, "view", ""), n.typ, n.name
	title, text, tip := orEmpty(get(el, "title", nil)), orEmpty(get(el, "text", nil)), orEmpty(get(el, "tooltip", nil))
	// у элемента без заголовка клиент тестирования отдаёт вместо заголовка имя: такой может быть и пустым
	maybeEmpty := !truthy(title) || eq(title, get(el, "name", nil))
	s := 0
	switch {
	case isStr(kind, "field") && !truthy(get(el, "column", nil)) && !rec.table:
		switch {
		case isStr(view, "Поле ввода"):
			if !uiaInput[t] {
				return 0
			}
			if ts := get(el, "title_shown", nil); truthy(ts) && name != "" {
				if norm(name) == norm(title) {
					s += 4
				} else {
					s -= 4
				}
			} else if isFalse(ts) && name == "" {
				s++
			}
			if truthy(tip) && eq(n.help, tip) {
				s += 3
			}
			if truthy(text) && n.value != nil && norm(n.value) == norm(text) {
				s += 2
			}
			if s >= 3 {
				return s
			}
			return 0
		case isStr(view, "Поле флажка"):
			if t != "CheckBox" {
				return 0
			}
			if norm(name) == norm(title) {
				s += 4
			}
			if truthy(tip) && eq(n.help, tip) {
				s += 3
			}
			if s >= 3 {
				return s
			}
			return 0
		case isStr(view, "Поле переключателя"):
			var opts []string
			for _, k := range n.kids {
				if nodes[k].typ == "RadioButton" {
					opts = append(opts, nodes[k].name)
				}
			}
			if t != "Group" || len(opts) == 0 {
				return 0
			}
			if truthy(text) && slices.ContainsFunc(opts, func(o string) bool { return norm(o) == norm(text) }) {
				return 4
			}
			return 1
		case isStr(view, "Поле надписи"):
			if !uiaText[t] {
				return 0
			}
			if !truthy(text) {
				if name == "" {
					return 1 // пустая надпись – безымянный Text/Hyperlink, по порядку
				}
				return 0
			}
			// гиперссылку платформа называет «Заголовок: текст»
			if nn := norm(name); nn == norm(text) || nn == norm(str(title)+": "+str(text)) {
				return 4
			}
			return 0
		case isStr(view, "Поле картинки"):
			if t == "Image" {
				return 1
			}
		}
		return 0
	case isStr(kind, "decoration"):
		if isStr(view, "Картинка") {
			if t == "Image" {
				return 1
			}
			return 0
		}
		if !uiaText[t] {
			return 0
		}
		if truthy(title) && norm(name) == norm(title) {
			return 4
		}
		if maybeEmpty && name == "" {
			return 1
		}
		return 0
	case isStr(kind, "button"), isStr(kind, "group") && isStr(view, "Подменю"):
		if uiaButton[t] && truthy(title) && norm(name) == norm(title) {
			return 4
		}
		return 0
	case isStr(kind, "group") && isStr(view, "Страница"):
		if t == "TabItem" && pageKey(name) == pageKey(title) {
			return 4
		}
		return 0
	case isStr(kind, "group") && isStr(view, "Страницы"):
		if t != "Tab" {
			return 0
		}
		titles := map[string]bool{}
		for _, p := range list(orSeq(get(el, "children", nil))) {
			titles[pageKey(get(p, "title", nil))] = true
		}
		var items []string
		for _, k := range n.kids {
			if nodes[k].typ == "TabItem" {
				items = append(items, pageKey(nodes[k].name))
			}
		}
		if len(items) > 0 && !slices.ContainsFunc(items, func(i string) bool { return !titles[i] }) {
			return 5
		}
		return 0
	case isStr(kind, "table") && !rec.table:
		if t != "Table" && t != "DataGrid" {
			return 0
		}
		var cols []string
		for _, c := range list(orSeq(get(el, "children", nil))) {
			if truthy(get(c, "column", nil)) {
				cols = append(cols, norm(get(c, "title", nil)))
			}
		}
		cells := make([]string, len(n.kids))
		for k, i := range n.kids {
			cells[k] = norm(nodes[i].name)
		}
		if len(cols) > 0 {
			for _, c := range cells {
				for _, col := range cols {
					if col != "" && strings.HasSuffix(c, col) {
						return 5
					}
				}
			}
		}
		return 2
	}
	return 0
}

// visualOrder – _visual_order: порядок обхода UI Automation – у страниц сначала все закладки, потом содержимое; у
// таблицы – сначала её командная панель, потом сама таблица и колонки.
func visualOrder(flat []*shotRec) []int {
	kids := map[int][]int{}
	for k, r := range flat {
		kids[r.parent] = append(kids[r.parent], k)
	}
	var out []int
	var emit func(k int)
	emit = func(k int) {
		el := flat[k].el
		switch {
		case isStr(get(el, "view", nil), "Страницы"):
			out = append(out, k)
			out = append(out, kids[k]...)
			for _, pg := range kids[k] {
				for _, c := range kids[pg] {
					emit(c)
				}
			}
		case isStr(get(el, "kind", nil), "table"):
			sub := kids[k]
			for _, c := range sub {
				if !truthy(get(flat[c].el, "column", nil)) {
					emit(c)
				}
			}
			out = append(out, k)
			for _, c := range sub {
				if truthy(get(flat[c].el, "column", nil)) {
					emit(c)
				}
			}
		default:
			out = append(out, k)
			for _, c := range kids[k] {
				emit(c)
			}
		}
	}
	for _, k := range kids[-1] {
		emit(k)
	}
	return out
}

type shotPair struct {
	k int
	i int64
}

// align – _align: сопоставление с сохранением порядка обеих последовательностей и наибольшей суммой оценок (как
// LCS) → пары и таблица оценок.
func align(seq []int, cand []int64, sc func(k int, i int64) int) ([]shotPair, [][]int) {
	n, m := len(seq), len(cand)
	S := make([][]int, n)
	for a, k := range seq {
		S[a] = make([]int, m)
		for b, i := range cand {
			S[a][b] = sc(k, i)
		}
	}
	dp := make([][]int, n+1)
	for a := range dp {
		dp[a] = make([]int, m+1)
	}
	for a := 1; a <= n; a++ {
		row, prev, sa := dp[a], dp[a-1], S[a-1]
		for b := 1; b <= m; b++ {
			best := row[b-1]
			if prev[b] > row[b-1] {
				best = prev[b]
			}
			if sa[b-1] > 0 && prev[b-1]+sa[b-1] > best {
				best = prev[b-1] + sa[b-1]
			}
			row[b] = best
		}
	}
	var pairs []shotPair
	a, b := n, m
	for a > 0 && b > 0 {
		s := S[a-1][b-1]
		switch {
		case s > 0 && dp[a][b] == dp[a-1][b-1]+s:
			pairs = append(pairs, shotPair{seq[a-1], cand[b-1]})
			a, b = a-1, b-1
		case dp[a][b] == dp[a-1][b]:
			a--
		default:
			b--
		}
	}
	slices.Reverse(pairs)
	return pairs, S
}

// label – _label: подпись поля – соседний Text «Заголовок:» перед полем (у флажка – после него).
func label(n *uiaNode, nodes map[int64]*uiaNode, used map[int64]bool, title any, after bool) (*uiaNode, *uiaNode) {
	box := n
	if p, ok := nodes[n.parent]; ok && p.typ == "Pane" && p.name == "" && p.rect != nil && n.rect != nil && len(p.kids) == 1 {
		box = p
	}
	parent, ok := nodes[box.parent]
	if !ok || !truthy(title) {
		return box, nil
	}
	sibs := parent.kids
	pos := slices.Index(sibs, box.i)
	if pos < 0 {
		py.Throw("ValueError", strconv.FormatInt(box.i, 10)+" is not in list")
	}
	var order []int64
	if after {
		order = sibs[pos+1:]
	} else {
		order = slices.Clone(sibs[:pos])
		slices.Reverse(order)
	}
	for _, k := range order[:min(4, len(order))] {
		m := nodes[k]
		if !used[k] && m.typ == "Text" && m.rect != nil && norm(m.name) == norm(title) {
			used[k] = true
			return box, m
		}
	}
	return box, nil
}

type shotFrame struct {
	label, path string
	page        any // nil – кадр самого режима
}

// frames – _frames: кадры режима – сам режим и вкладки <режим>.<ИмяСтраницы>.uia.txt страниц формы.
func frames(dest, mode string, pagesOf *omap) []shotFrame {
	var out []shotFrame
	main := filepath.Join(dest, mode+".uia.txt")
	if _, err := os.Stat(main); err == nil {
		out = append(out, shotFrame{mode, main, nil})
	}
	ents, _ := os.ReadDir(dest)
	var names []string
	pre, suf := mode+".", ".uia.txt"
	for _, e := range ents {
		if nm := e.Name(); len(nm) >= len(pre)+len(suf) && strings.HasPrefix(nm, pre) && strings.HasSuffix(nm, suf) {
			names = append(names, nm)
		}
	}
	sort.Strings(names)
	for _, nm := range names {
		page := nm[len(pre) : len(nm)-len(suf)]
		if _, ok := pagesOf.get(page); ok {
			out = append(out, shotFrame{mode + "." + page, filepath.Join(dest, nm), page})
		}
	}
	return out
}

// Merge – merge: слить структуру клиента тестирования и UI Automation кадров режима mode каталога прогона dest;
// результат – в <режим>.elements.json (ui, shown, why у элементов; frames, extra, summary в корне). → строки сводки;
// ошибка – *py.Exc с типом и текстом исключения Python.
func Merge(dest, mode string) (lines []string, err error) {
	if e := py.Catch(func() { lines = merge(dest, mode) }); e != nil {
		return nil, e
	}
	return lines, nil
}

func merge(dest, mode string) []string {
	path := filepath.Join(dest, mode+".elements.json")
	if _, err := os.Stat(path); err != nil {
		return []string{}
	}
	v, err := canon.ParsePy(readText(path, true))
	if err != nil {
		panic(err)
	}
	doc := FromJSON(v)
	if truthy(get(doc, "fatal", nil)) && !truthy(get(doc, "items", nil)) {
		return []string{"структура не снята: " + str(item(doc, "fatal"))}
	}
	for _, r := range flatten(orSeq(get(doc, "items", nil))) {
		if r.el.Has("opened_raw") { // повторное слияние – от того, что ответил клиент тестирования
			v, _ := r.el.Get("opened_raw")
			r.el.Delete("opened_raw")
			r.el.Set("opened", v)
		}
	}
	flat := flatten(orSeq(get(doc, "items", nil)))
	for _, r := range flat {
		for _, k := range []string{"ui", "shown", "why"} {
			r.el.Delete(k)
		}
	}
	// страница → цепочка (Страницы, Страница) до неё включительно: что переключить, чтобы её показать
	pagesOf := newOmap()
	for _, r := range flat {
		if isStr(get(r.el, "view", nil), "Страница") && r.parent >= 0 {
			key := item(r.el, "name")
			pagesOf.set(key, withPage(r.pages, pagePair{item(flat[r.parent].el, "name"), item(r.el, "name")}))
		}
	}
	current := newOmap()
	for _, r := range flat {
		if isStr(get(r.el, "view", nil), "Страницы") {
			current.set(item(r.el, "name"), get(r.el, "page", nil))
		}
	}
	order := visualOrder(flat)
	framesOut, extra := []any{}, []any{}
	placed := map[int]bool{}  // где элемент найден впервые
	shotIn := map[int]bool{}  // элементы, которые мог показать хотя бы один кадр (их страницы активны)
	seen := map[string]bool{} // лишнее прежних кадров: (тип, имя, прямоугольник)
	for _, f := range frames(dest, mode, pagesOf) {
		t := parseUIA(f.path)
		fo := newD("frame", f.label, "size", nil)
		if t.size != nil {
			fo.Set("size", ints(t.size))
		}
		if t.err != "" {
			fo.Set("error", t.err)
		}
		framesOut = append(framesOut, fo)
		if t.err != "" {
			continue
		}
		nodes := t.nodes
		active := current.copy()
		if pl, ok := pagesOf.get(f.page); ok {
			for _, gp := range pl.([]pagePair) {
				active.set(gp[0], gp[1])
			}
		}
		cand := content(t)
		// на каждом кадре сопоставляется всё, что он может показать, и то, что уже найдено на прежнем кадре (шапка,
		// командная панель) – так повторы не уходят в лишнее; место элемента – с первого кадра, где он найден
		var seq []int
		for _, k := range order {
			r := flat[k]
			if isFalse(get(r.el, "visible", nil)) || r.menu {
				continue
			}
			ok := true
			for _, gp := range r.pages {
				av, _ := active.get(gp[0])
				if !eq(av, gp[1]) {
					ok = false
					break
				}
			}
			if ok {
				seq = append(seq, k)
			}
		}
		for _, k := range seq {
			shotIn[k] = true
		}
		pairs, S := align(seq, cand, func(k int, i int64) int { return shotScore(flat[k], nodes[i], nodes) })
		here := map[int]int64{}
		used := map[int64]bool{}
		for _, p := range pairs {
			here[p.k] = p.i
			used[p.i] = true
		}
		// не легло в порядок (платформа нарисовала элемент не там, где он в дереве) – сильные совпадения вне порядка
		for a, k := range seq {
			if _, ok := here[k]; ok {
				continue
			}
			found, bs, bi := false, 0, int64(0)
			for b, i := range cand {
				if used[i] || S[a][b] < 4 {
					continue
				}
				if !found || S[a][b] > bs || S[a][b] == bs && i < bi {
					found, bs, bi = true, S[a][b], i
				}
			}
			if found {
				here[k] = bi
				used[bi] = true
			}
		}
		for _, k := range seq {
			i, ok := here[k]
			if !ok {
				continue
			}
			r, el := flat[k], flat[k].el
			n := nodes[i]
			ui := newD("frame", f.label, "type", n.typ)
			rect := n.rect
			kind := get(el, "kind", nil)
			if isStr(kind, "field") {
				check := isStr(get(el, "view", nil), "Поле флажка")
				var title any
				if !isFalse(get(el, "title_shown", nil)) {
					title = get(el, "title", nil)
				}
				box, lab := label(n, nodes, used, title, check)
				if !check {
					rect = box.rect
				}
				if lab != nil {
					ui.Set("label", ints(lab.rect))
				}
			}
			if isStr(kind, "table") {
				ui.Set("columns", columns(el, n, nodes))
				if g := grid(n, nodes); g != nil {
					ui.Set("grid", g)
				}
			}
			if uiaInput[n.typ] && n.value != nil {
				ui.Set("value", n.value) // текст редактирования: без форматирования и списка выбора
			}
			if n.typ == "CheckBox" && (isStr(n.toggle, "On") || isStr(n.toggle, "Off")) {
				ui.Set("checked", isStr(n.toggle, "On"))
			}
			if r.bar {
				onBar := false
				for _, a := range ancestors(nodes, i) {
					if nodes[a].typ == "ToolBar" {
						onBar = true
						break
					}
				}
				ui.Set("on_bar", onBar)
			}
			ui.Set("rect", ints(rect))
			if !placed[k] {
				placed[k] = true
				el.Set("ui", ui)
			}
		}
		// командная панель – панель инструментов, где стоят её кнопки
		for k, r := range flat {
			if !isStr(get(r.el, "view", nil), "Командная панель") {
				continue
			}
			set := map[int64]bool{}
			for j, i := range here {
				if !under(flat, j, k) {
					continue
				}
				anc := ancestors(nodes, i)
				for _, a := range anc[:min(2, len(anc))] {
					if nodes[a].typ == "ToolBar" {
						set[a] = true
					}
				}
			}
			if len(set) == 0 {
				continue
			}
			bars := make([]int64, 0, len(set))
			for a := range set {
				bars = append(bars, a)
			}
			slices.Sort(bars)
			here[k] = bars[0]
			if !placed[k] {
				placed[k] = true
				rect := nodes[bars[0]].rect
				if rect == nil {
					py.Throw("TypeError", "'NoneType' object is not iterable")
				}
				r.el.Set("ui", newD("frame", f.label, "type", "ToolBar", "rect", ints(rect)))
			}
		}
		// нарисовано, но не сопоставлено: поля, кнопки, надписи, закладки, таблицы
		mine := map[int64]bool{}
		for _, i := range here {
			mine[i] = true
		}
		for i := range used {
			mine[i] = true
		}
		for _, i := range cand {
			n := nodes[i]
			if mine[i] || !uiaExtra[n.typ] {
				continue
			}
			if (n.typ == "Group" || n.typ == "Tab" || n.typ == "ToolBar" || n.typ == "Text") && n.name == "" ||
				slices.ContainsFunc(ancestors(nodes, i), func(a int64) bool {
					return mine[a] && nodes[a].typ != "Tab" && nodes[a].typ != "ToolBar"
				}) {
				continue // безымянная обёртка или часть сопоставленного (ссылка в надписи, вариант, ячейка)
			}
			name := n.name
			if n.typ == "Tab" {
				name = ""
			}
			sig := strconv.Quote(n.typ) + strconv.Quote(name) + repr(ints(n.rect))
			if seen[sig] {
				continue // то же, что на прежнем кадре
			}
			seen[sig] = true
			extra = append(extra, newD("frame", f.label, "type", n.typ, "name", n.name, "rect", ints(n.rect)))
		}
	}
	shown(flat, current)
	// группы – охват их показанных элементов (у страниц – вместе с закладкой)
	for k := len(flat) - 1; k >= 0; k-- {
		el := flat[k].el
		if !isStr(get(el, "kind", nil), "group") || truthy(get(el, "ui", nil)) && !isStr(get(el, "view", nil), "Страница") {
			continue
		}
		var rects []any
		for j := k + 1; j < len(flat); j++ {
			if under(flat, j, k) && truthy(get(flat[j].el, "shown", nil)) && truthy(get(flat[j].el, "ui", nil)) {
				rects = append(rects, get(item(flat[j].el, "ui"), "rect", nil))
			}
		}
		for j := k + 1; j < len(flat); j++ {
			if under(flat, j, k) && truthy(get(flat[j].el, "shown", nil)) &&
				truthy(get(orDict(get(flat[j].el, "ui", nil)), "label", nil)) {
				rects = append(rects, item(item(flat[j].el, "ui"), "label"))
			}
		}
		u := unionRects(rects)
		switch {
		case u != nil && isStr(get(el, "view", nil), "Страница") && truthy(get(el, "ui", nil)):
			item(el, "ui").(D).Set("body", u)
		case u != nil:
			el.Set("ui", newD("frame", "", "type", "группа: охват элементов", "rect", u))
		}
	}
	d := doc.(D)
	d.Set("frames", framesOut)
	d.Set("extra", extra)
	sum := summary(flat, extra, shotIn)
	d.Set("summary", sum.d)
	if err := os.WriteFile(path, canon.PyDumpsIndent(d, 1), 0o666); err != nil {
		py.Throw(osErrType(err), err.Error())
	}
	return report(sum, extra)
}

// under – элемент j – потомок k.
func under(flat []*shotRec, j, k int) bool {
	for p := flat[j].parent; p >= 0; p = flat[p].parent {
		if p == k {
			return true
		}
	}
	return false
}

// columns – _columns: колонки таблицы по ячейкам первой строки: «значение заголовок» → [заголовок, x, w].
func columns(el D, n *uiaNode, nodes map[int64]*uiaNode) []any {
	var cols []any
	for _, c := range list(orSeq(get(el, "children", nil))) {
		if truthy(get(c, "column", nil)) && !isFalse(get(c, "visible", nil)) {
			cols = append(cols, orEmpty(get(c, "title", nil)))
		}
	}
	var cells []*uiaNode
	for _, k := range n.kids {
		if nodes[k].typ == "Custom" && nodes[k].rect != nil {
			cells = append(cells, nodes[k])
		}
	}
	out := []any{}
	if len(cells) == 0 {
		return out
	}
	y0 := cells[0].rect[1]
	for _, c := range cells[1:] {
		y0 = min(y0, c.rect[1])
	}
	var row []*uiaNode
	for _, c := range cells {
		if c.rect[1] == y0 {
			row = append(row, c)
		}
	}
	slices.SortStableFunc(row, func(a, b *uiaNode) int { return cmpI64(a.rect[0], b.rect[0]) })
	byLen := slices.Clone(cols)
	lens := make([]int, len(cols))
	for k, t := range cols {
		lens[k] = pyLen(t)
	}
	idx := make([]int, len(cols))
	for k := range idx {
		idx[k] = k
	}
	slices.SortStableFunc(idx, func(a, b int) int { return lens[b] - lens[a] })
	for k, i := range idx {
		byLen[k] = cols[i]
	}
	for _, c := range row {
		var title any = ""
		for _, t := range byLen {
			if truthy(t) && strings.HasSuffix(norm(c.name), norm(t)) {
				title = t
				break
			}
		}
		out = append(out, []any{title, c.rect[0], c.rect[2]})
	}
	return out
}

func cmpI64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// pyLen – len(v): строка – символы, список и словарь – элементы; иное – TypeError.
func pyLen(v any) int {
	switch x := v.(type) {
	case string:
		return py.Len(x)
	case []any:
		return len(x)
	case D:
		return x.Len()
	}
	py.Throw("TypeError", "object of type '"+typeName(v)+"' has no len()")
	return 0
}

// grid – _grid: высота шапки (до первой строки), высота строки и сколько строк нарисовано; строк нет – nil.
func grid(n *uiaNode, nodes map[int64]*uiaNode) D {
	var cells [][]int64
	for _, k := range n.kids {
		if nodes[k].typ == "Custom" && nodes[k].rect != nil {
			cells = append(cells, nodes[k].rect)
		}
	}
	if len(cells) == 0 || n.rect == nil {
		return nil
	}
	set := map[int64]bool{}
	var ys []int64
	for _, c := range cells {
		if !set[c[1]] {
			set[c[1]] = true
			ys = append(ys, c[1])
		}
	}
	slices.Sort(ys)
	rowH, have := int64(0), false
	for _, c := range cells {
		if c[1] == ys[0] && (!have || c[3] < rowH) {
			rowH, have = c[3], true
		}
	}
	return newD("head_h", ys[0]-n.rect[1], "row_h", rowH, "rows", int64(len(ys)))
}

// drawnColumns – _drawn_columns: заголовки колонок, которые таблица рисует (текущая строка клиента тестирования и
// ячейки первой строки кадра); nil – строк нет, судить не по чему.
func drawnColumns(flat []*shotRec, r *shotRec) map[string]bool {
	p := r.parent
	for p >= 0 && !isStr(get(flat[p].el, "kind", nil), "table") {
		p = flat[p].parent
	}
	if p < 0 {
		return nil
	}
	t := flat[p].el
	titles := map[string]bool{}
	for _, k := range list(orDict(get(t, "row", nil))) {
		titles[norm(k)] = true
	}
	for _, c := range list(orSeq(get(orDict(get(t, "ui", nil)), "columns", nil))) {
		if c0 := index(list(c), int64(0)); truthy(c0) {
			titles[norm(c0)] = true
		}
	}
	if len(titles) == 0 {
		return nil
	}
	return titles
}

// shown – _shown: нарисован ли элемент в исходном состоянии формы (shown, why); свёрнутая по клиенту тестирования
// группа, внутри которой элементы нашлись на кадре, – развёрнута (исходное значение – opened_raw).
func shown(flat []*shotRec, current *omap) {
	drawn := map[int]bool{} // найдены на кадре сами или их потомки
	for k, r := range flat {
		if truthy(get(r.el, "ui", nil)) {
			for p := k; p >= 0 && !drawn[p]; p = flat[p].parent {
				drawn[p] = true
			}
		}
	}
	for k, r := range flat {
		if isFalse(get(r.el, "opened", nil)) && drawn[k] {
			r.el.Set("opened_raw", false)
			r.el.Set("opened", true)
		}
	}
	tabbed := newOmap() // Страницы → есть ли у страниц закладки (нашлись TabItem)
	for _, r := range flat {
		el := r.el
		if isStr(get(el, "view", nil), "Страница") && r.parent >= 0 {
			g := item(flat[r.parent].el, "name")
			prev, _ := tabbed.get(g)
			tabbed.set(g, truthy(prev) || isStr(get(orDict(get(el, "ui", nil)), "type", nil), "TabItem"))
		}
	}
	kids := map[int][]int{}
	for k, r := range flat {
		kids[r.parent] = append(kids[r.parent], k)
	}
	groups := map[string]bool{"Обычная группа": true, "Группа кнопок": true, "Командная панель": true, "Подменю": true,
		"Страница": true, "Страницы": true}
	own := func(k int) string {
		el, r := flat[k].el, flat[k]
		if isFalse(get(el, "visible", nil)) {
			return "visible"
		}
		if truthy(get(el, "column", nil)) && r.parent >= 0 {
			// колонку таблицы со строками рисует платформа, если она есть в текущей строке или в ячейках кадра
			if dc := drawnColumns(flat, r); dc != nil && !dc[norm(get(el, "title", nil))] {
				return "visible"
			}
		}
		if isStr(get(el, "view", nil), "Страница") && r.parent >= 0 {
			g := item(flat[r.parent].el, "name")
			tv, _ := tabbed.get(g)
			cv, _ := current.get(g)
			if !truthy(tv) && !eq(cv, get(el, "name", nil)) {
				return "page"
			}
		}
		if r.menu {
			return "menu"
		}
		if r.folded && !drawn[k] {
			return "folded"
		}
		if r.bar && isStr(get(el, "kind", nil), "button") || r.bar && isStr(get(el, "view", nil), "Подменю") {
			if truthy(get(orDict(get(el, "ui", nil)), "on_bar", nil)) {
				return ""
			}
			return "more"
		}
		return ""
	}
	var up func(k int) bool
	up = func(k int) bool {
		el := flat[k].el
		why := own(k)
		anyShown := false
		for _, j := range kids[k] {
			if up(j) {
				anyShown = true
			}
		}
		tp := get(orDict(get(el, "ui", nil)), "type", nil)
		drawnT := isStr(tp, "ToolBar") || isStr(tp, "TabItem")
		view := get(el, "view", nil)
		vs, _ := view.(string)
		if why == "" && isStr(get(el, "kind", nil), "group") && groups[vs] && vs != "Подменю" && !anyShown && !drawnT {
			why = "empty"
		}
		el.Set("shown", why == "")
		if why != "" {
			el.Set("why", why)
		}
		return why == ""
	}
	for _, k := range kids[-1] {
		up(k)
	}
	for _, r := range flat { // сверху вниз: внутри скрытого – скрыт
		if p := r.parent; p >= 0 && !truthy(get(flat[p].el, "shown", nil)) && truthy(get(r.el, "shown", nil)) {
			r.el.Set("shown", false)
			r.el.Set("why", "parent")
		}
	}
}

type shotSummary struct {
	d                               D
	elements, shown, leaves, placed int
	notShot, extra                  int
	hiddenK                         []string
	hiddenN                         []int
	unplaced                        []any
}

func summary(flat []*shotRec, extra []any, shotIn map[int]bool) *shotSummary {
	s := &shotSummary{elements: len(flat), extra: len(extra), unplaced: []any{}}
	at := map[string]int{}
	for _, r := range flat {
		if !truthy(get(r.el, "shown", nil)) {
			w, _ := get(r.el, "why", nil).(string)
			i, ok := at[w]
			if !ok {
				i = len(s.hiddenK)
				at[w] = i
				s.hiddenK = append(s.hiddenK, w)
				s.hiddenN = append(s.hiddenN, 0)
			}
			s.hiddenN[i]++
		} else {
			s.shown++
		}
	}
	for k, r := range flat {
		el := r.el
		kind, view := get(el, "kind", nil), get(el, "view", nil)
		leaf := truthy(get(el, "shown", nil)) && (isStr(kind, "field") || isStr(kind, "button") ||
			isStr(kind, "decoration") || isStr(kind, "table") || isStr(view, "Страница") || isStr(view, "Подменю")) &&
			!truthy(get(el, "column", nil))
		if !leaf {
			continue
		}
		ui := truthy(get(el, "ui", nil))
		if shotIn[k] {
			s.leaves++
		}
		if ui {
			s.placed++
		}
		if !ui && shotIn[k] {
			s.unplaced = append(s.unplaced, item(el, "name"))
		}
		if !shotIn[k] && !ui {
			s.notShot++
		}
	}
	hidden := py.NewDict[string, any]()
	for i, k := range s.hiddenK {
		hidden.Set(k, int64(s.hiddenN[i]))
	}
	s.d = newD("elements", int64(s.elements), "shown", int64(s.shown), "hidden", hidden, "leaves", int64(s.leaves),
		"placed", int64(s.placed), "unplaced", s.unplaced, "not_shot", int64(s.notShot), "extra", int64(s.extra))
	return s
}

var whyText = map[string]string{"visible": "скрыты", "parent": "внутри скрытого", "empty": "пустые группы",
	"more": "в «Еще»", "menu": "в подменю", "page": "страницы без закладки", "folded": "в свёрнутых группах"}

// joinStr – ", ".join(xs): элемент не строка – TypeError.
func joinStr(xs []any) string {
	parts := make([]string, len(xs))
	for i, x := range xs {
		s, ok := x.(string)
		if !ok {
			py.Throw("TypeError", "sequence item "+strconv.Itoa(i)+": expected str instance, "+typeName(x)+" found")
		}
		parts[i] = s
	}
	return strings.Join(parts, ", ")
}

func report(s *shotSummary, extra []any) []string {
	idx := make([]int, len(s.hiddenK))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, b int) int { return s.hiddenN[b] - s.hiddenN[a] })
	var hp []string
	for _, i := range idx {
		t, ok := whyText[s.hiddenK[i]]
		if !ok {
			t = s.hiddenK[i]
		}
		hp = append(hp, t+" "+strconv.Itoa(s.hiddenN[i]))
	}
	hidden := strings.Join(hp, ", ")
	l1 := "элементов " + strconv.Itoa(s.elements) + ", нарисовано " + strconv.Itoa(s.shown)
	if hidden != "" {
		l1 += " (не нарисованы: " + hidden + ")"
	}
	l2 := "на кадрах найдено " + strconv.Itoa(s.placed) + " из " + strconv.Itoa(s.leaves) +
		" полей, кнопок, надписей, таблиц и закладок"
	if len(s.unplaced) > 0 {
		l2 += ": нет " + joinStr(s.unplaced[:min(10, len(s.unplaced))])
		if len(s.unplaced) > 10 {
			l2 += " и ещё " + strconv.Itoa(len(s.unplaced)-10)
		}
	}
	if s.notShot > 0 {
		l2 += "; не снимались (другие вкладки): " + strconv.Itoa(s.notShot)
	}
	out := []string{l1, l2}
	if len(extra) > 0 {
		var ps []string
		for _, e := range extra[:min(8, len(extra))] {
			ps = append(ps, str(item(e, "type"))+" «"+str(item(e, "name"))+"»")
		}
		l := "нарисовано, но не из структуры формы (" + strconv.Itoa(len(extra)) + "): " + strings.Join(ps, ", ")
		if len(extra) > 8 {
			l += " \u2026"
		}
		out = append(out, l)
	}
	return out
}
