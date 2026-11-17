// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/impact.py: readers, _role, _sources, _ours, _query_start, _assigned, _group, markdown, _what,
// _places, REACT_NOTE, NOT_FORM
package flows

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	impReactNote = "Правка добавила отказ записи: программная запись с отказом – исключение в месте записи. У мест – «если " +
		"запись откажет»: где его перехватят и что сделает обработчик, какой цикл оборвётся, какую транзакцию " +
		"откатит, до какого регламентного задания или события дойдёт (по тексту кода, без исполнения)."
	impNotForm = "форма объекта правки и её клиентский код – сценарий формы, отдельная проверка"
)

// impMe – объект правки у читателя: {класс по-русски и по-английски}, имя, регистр ли (в нижнем регистре).
type impMe struct {
	classes map[string]bool
	name    string
	reg     bool
}

func impRoleIndex(r string) int { return slices.Index(ImpRoles, r) }

// readers – кто читает то, что правка поменяла: поле объекта правки и колонка движений регистра → [{"field", "total",
// "places": [{"file", "line", "proc", "role", "roots", "group"}]}].
func (ix *impIx) readers(fields *impFields) []any {
	out := []any{}
	keys := slices.Clone(fields.keys)
	slices.SortFunc(keys, func(a, b impT) int {
		if c := strings.Compare(a[0], b[0]); c != 0 {
			return c
		}
		return strings.Compare(a[1], b[1])
	})
	for _, t := range keys {
		kind, name := t[0], t[1]
		reg := RegNames.Has(kind)
		var ru, mgr string
		if reg {
			v, _ := RegNames.Get(kind)
			ru, mgr = v[0], v[1]
		} else {
			ru = impRu(kind)
			v, ok := ObjNames.Get(kind)
			if !ok {
				panic(&py.Exc{Type: "KeyError", Msg: py.ReprStr(kind)})
			}
			mgr = v[0]
		}
		forms := []string{mgr, ru}
		if !reg {
			forms = append(forms, ru+"Ссылка", ru+"Объект")
		}
		me := impMe{map[string]bool{py.Lower(ru): true, py.Lower(kind): true}, py.Lower(name), reg}
		obj := pyre.Cached(`(?<!\w)(?:`+strings.Join(forms, "|")+`)\.`+pyre.Escape(name)+`\b`, pyre.I)
		var pre [][2]string
		for _, x := range forms {
			for _, g := range BSL {
				pre = append(pre, [2]string{x + "." + name, g})
			}
		}
		for _, g := range impXML {
			pre = append(pre, [2]string{ru + "." + name, g})
		}
		ix.prefetch(pre)
		var got [][]impHit
		for _, x := range forms {
			got = append(got, ix.find(x+"."+name, BSL))
		}
		got = append(got, ix.find(ru+"."+name, impXML))
		plans := ix.find(kind+"."+name+"<", impExchange) // обмен выгружает весь объект
		if len(plans) > 0 {
			ps := []any{}
			for _, h := range plans {
				parts := strings.Split(h.File, "/")
				if len(parts) < 3 {
					indexErr()
				}
				ps = append(ps, canon.O("file", h.File, "line", h.Line, "proc", "в составе плана обмена "+parts[len(parts)-3],
					"group", "наружу", "roots", []any{}))
			}
			out = append(out, canon.O("field", ru+"."+name+" (весь объект)", "total", len(plans), "places", ps))
		}
		fset := map[string]bool{}
		for _, g := range got {
			for _, h := range g {
				if strings.HasSuffix(h.File, ".bsl") || strings.Contains(h.File, "/Templates/") {
					fset[h.File] = true
				}
			}
		}
		files := make([]string, 0, len(fset))
		for f := range fset {
			files = append(files, f)
		}
		slices.Sort(files)
		ix.prefetchTexts(files)
		names := make([]string, 0, len(fields.m[t]))
		for n := range fields.m[t] {
			names = append(names, n)
		}
		slices.Sort(names)
		for _, field := range names {
			fe := pyre.Escape(field)
			vt := ""
			if reg {
				vt = impVirtual
			}
			dot := pyre.Cached(`\.`+fe+vt+`\b(?!\s*\()|"\s*(?:\w+\s*,\s*)*`+fe+`\s*(?:,\s*\w+\s*)*"`, pyre.I)
			var places []canon.Obj
			for _, f := range files {
				own := map[string]bool{}
				if ns, ok := ix.edited.Get(f); ok {
					for _, n := range ns {
						own[py.Lower(n)] = true
					}
				}
				type block struct {
					proc string
					line int
					body string
				}
				var blocks []block
				isBsl := strings.HasSuffix(f, ".bsl")
				if isBsl {
					for _, p := range ix.procs(f, "before") {
						if !own[py.Lower(p.Name)] {
							blocks = append(blocks, block{p.Name, p.Line, p.Text})
						}
					}
				} else {
					text := ix.text(f, "before")
					for _, m := range impQuery.FindIter(text) {
						blocks = append(blocks, block{"запрос", strings.Count(text[:m.Start(0)], "\n") + 1, m.Group(0)})
					}
				}
				for _, b := range blocks {
					if obj.Search(b.body) == nil {
						continue
					}
					src := impSourcesOf(b.body)
					var ms []*pyre.Match
					for _, m := range dot.FindIter(b.body) {
						if !impAssigned(b.body, m) && impOurs(b.body, m.Start(0), !isBsl, src, me) {
							ms = append(ms, m)
						}
					}
					if len(ms) == 0 {
						continue
					}
					k, role := 0, ""
					for i, m := range ms {
						r := impRole(b.body, m.Start(0), !isBsl, name)
						if i == 0 || impRoleIndex(r) < impRoleIndex(role) {
							k, role = i, r
						}
					}
					places = append(places, canon.O("file", f, "line", b.line+strings.Count(b.body[:ms[k].Start(0)], "\n"),
						"proc", b.proc, "role", role))
				}
			}
			slices.SortStableFunc(places, func(a, b canon.Obj) int { // опасное чтение – первым и в пределе READERS
				return impRoleIndex(pstr(mustGet(a, "role"))) - impRoleIndex(pstr(mustGet(b, "role")))
			})
			n := min(len(places), impReaders)
			ps := make([]any, n)
			for i := range n {
				p := places[i]
				f := pstr(mustGet(p, "file"))
				roots := []string{}
				if strings.HasSuffix(f, ".bsl") {
					roots = ix.chain(f, pstr(mustGet(p, "proc")), impRoots)
				}
				p = append(p, canon.KV{K: "roots", V: impAnyStrs(roots)}, canon.KV{K: "group", V: ix.group(f, roots)})
				ps[i] = p
			}
			out = append(out, canon.O("field", ru+"."+name+"."+field, "total", len(places), "places", ps))
		}
	}
	return out
}

var (
	impClauseEnd = map[string]bool{"ТОГДА": true, "THEN": true, "ИНАЧЕ": true, "ELSE": true, "КОНЕЦ": true, "END": true}
	impOrderKw   = map[string]bool{"СГРУППИРОВАТЬ": true, "GROUP": true, "УПОРЯДОЧИТЬ": true, "ORDER": true, "ИТОГИ": true,
		"TOTALS": true}
	impStmtCut  = pyre.MustCompile(`;|(?<![\w.])(?:Тогда|Цикл|Иначе|Then|Do|Else)(?!\w)`, pyre.I)
	impCondHead = pyre.MustCompile(`\s*(?:Если|ИначеЕсли|Пока|If|ElsIf|While)\b`, pyre.I)
	impTernary  = pyre.MustCompile(`\?\([^,]*$`, 0)
)

// impRole – _role: роль поля у читателя по тексту вокруг pos (ImpRoles).
func impRole(body string, pos int, query bool, name string) string {
	start, ok := 0, true
	if !query {
		start, ok = impQueryStart(body, pos)
	}
	if ok {
		var kws []string
		for _, m := range impClause.FindIterRange(body, start, pos) {
			kws = append(kws, py.Upper(m.Group(1)))
		}
		for i := len(kws) - 1; i >= 0; i-- {
			k := kws[i]
			switch {
			case impClauseEnd[k]: // значение ВЫБОР – роль его предложения
				for i >= 0 && kws[i] != "ВЫБОР" && kws[i] != "CASE" {
					i--
				}
			case k == "КОГДА" || k == "WHEN":
				return "условие"
			case k == "ИЗ" || k == "FROM" || k == "СОЕДИНЕНИЕ" || k == "JOIN":
				if pyre.Cached(`\.`+pyre.Escape(name)+`$`, pyre.I).Search(body[:pos]) != nil {
					return "вывод"
				}
				return "отбор"
			case k == "ГДЕ" || k == "WHERE" || k == "ИМЕЮЩИЕ" || k == "HAVING" || k == "ON":
				return "отбор"
			case k == "ПО" || k == "BY":
				if i > 0 && impOrderKw[kws[i-1]] {
					return "порядок"
				}
				return "отбор"
			case impOrderKw[k]:
				return "порядок"
			case k == "ВЫБРАТЬ" || k == "SELECT":
				return "вывод"
			}
		}
		return "вывод"
	}
	cut := 0
	for _, m := range impStmtCut.FindIter(body[:pos]) {
		cut = m.End(0)
	}
	stmt := body[cut:pos]
	if impCondHead.Match(stmt) != nil || impTernary.Search(stmt) != nil {
		return "условие"
	}
	if impSearchRe.Search(stmt) != nil {
		return "отбор"
	}
	return "вывод"
}

// impSourcesOf – _sources: источники запросов текста с псевдонимами → {псевдоним: (класс, имя, остаток пути)}.
func impSourcesOf(body string) map[string][3]string {
	out := map[string][3]string{}
	for _, m := range impSource.FindIter(body) {
		out[py.Lower(m.Group(4))] = [3]string{py.Lower(m.Group(1)), py.Lower(m.Group(2)), py.Lower(m.Group(3))}
	}
	return out
}

var (
	impTypeCall = pyre.MustCompile(`(?:Тип|Type|ОписаниеТипов|TypeDescription)\s*\(\s*$`, pyre.I)
	impChainEnd = pyre.MustCompile(`(\w+(?:\.\w+)*)$`, 0)
	impCastEnd  = pyre.MustCompile(`(?:КАК|AS)\s+(\w+)\.(\w+)\s*\)$`, pyre.I)
)

// impTail – хвост s из символов, которые могут войти в совпадение регулярки с якорем «$» (keep – ASCII; любой
// не-ASCII символ – с запасом, как буква): совпадение целиком в хвосте, и поиск по нему – тот же, что по всей строке
// (у impTypeCall, impChainEnd и impCastEnd нет просмотра назад и границы слова в начале). Поиск по всему телу процедуры
// на каждом вхождении поля квадратичен: отчёт по слиянию с модулем формы в тысячи строк – 229 с CPU из 888 в impOurs.
func impTail(s string, keep func(byte) bool) string {
	i := len(s)
	if strings.HasSuffix(s, "\n") { // «$» совпадает и перед последним \n
		i--
	}
	for i > 0 && (s[i-1] >= utf8.RuneSelf || keep(s[i-1])) {
		i--
	}
	return s[i:]
}

func impWordA(b byte) bool {
	return b == '_' || '0' <= b && b <= '9' || 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z'
}

// impTypeKeep, impChainKeep, impCastKeep – символы совпадений impTypeCall, impChainEnd и impCastEnd.
func impTypeKeep(b byte) bool  { return impWordA(b) || py.IsSpace(rune(b)) || b == '(' }
func impChainKeep(b byte) bool { return impWordA(b) || b == '.' }
func impCastKeep(b byte) bool  { return impWordA(b) || py.IsSpace(rune(b)) || b == '.' || b == ')' }

// impOurs – _ours: поле в pos – нашего объекта me?
func impOurs(body string, pos int, query bool, src map[string][3]string, me impMe) bool {
	if body[pos] == '"' { // имя типа – не список полей
		return impTypeCall.Search(impTail(body[:pos], impTypeKeep)) == nil
	}
	ch := impChainEnd.Search(impTail(body[:pos], impChainKeep))
	if ch == nil {
		cast := impCastEnd.Search(impTail(body[:pos], impCastKeep))
		return cast == nil || me.classes[py.Lower(cast.Group(1))] && py.Lower(cast.Group(2)) == me.name
	}
	parts := strings.Split(py.Lower(ch.Group(1)), ".")
	if impClasses[parts[0]] {
		return len(parts) == 2 && me.classes[parts[0]] && parts[1] == me.name
	}
	if !query {
		if _, ok := impQueryStart(body, pos); !ok {
			return true
		}
	}
	x, ok := src[parts[0]]
	if !ok {
		return true
	}
	mine := me.classes[x[0]] && x[1] == me.name
	if len(parts) == 1 {
		return mine && (x[2] == "" || me.reg)
	}
	if (parts[1] == "ссылка" || parts[1] == "ref") && len(parts) == 2 {
		return mine
	}
	return true
}

var impSelectHead = pyre.MustCompile(`"\s*(?:ВЫБРАТЬ|SELECT)\b`, pyre.I)

// impQueryStart – _query_start: начало текста запроса в модуле, если pos – в строке запроса; ok=false – не в запросе.
func impQueryStart(body string, pos int) (int, bool) {
	ls := strings.LastIndex(body[:pos], "\n") + 1
	var hd *pyre.Match
	for _, m := range impSelectHead.FindIter(body[ls:pos]) {
		hd = m
	}
	if hd != nil {
		return ls + hd.Start(0), true
	}
	if !strings.HasPrefix(py.LStrip(body[ls:pos]), "|") {
		return 0, false
	}
	for ls > 0 {
		up := strings.LastIndex(body[:ls-1], "\n") + 1
		line := body[up : ls-1]
		if !strings.HasPrefix(py.LStrip(line), "|") {
			if i := strings.LastIndex(line, `"`); i >= 0 {
				return up + i, true
			}
			return up, true
		}
		ls = up
	}
	return 0, true
}

var (
	impLeadName = pyre.MustCompile(`\s*[\w.]*`, 0)
	impAssignOp = pyre.MustCompile(`\s*=(?!=)`, 0)
)

// impAssigned – _assigned: «Объект.Поле = ...» в начале оператора – запись поля, не чтение.
func impAssigned(body string, m *pyre.Match) bool {
	start := strings.LastIndex(body[:m.Start(0)], "\n") + 1
	return impLeadName.FullMatch(body[start:m.Start(0)]) != nil && impAssignOp.Match(body[m.End(0):]) != nil
}

// group – _group: куда ведёт чтение – наружу, регламентные задания, отчёты и макеты, код.
func (ix *impIx) group(f string, roots []string) string {
	_, rel := Split(ix.before, f)
	top, _, _ := strings.Cut(rel, "/")
	_, svc := impServiceOf[top]
	for _, r := range roots {
		for _, v := range impServices {
			svc = svc || strings.HasPrefix(r, v)
		}
	}
	if svc {
		return "наружу"
	}
	for _, r := range roots {
		if strings.HasPrefix(r, "регламентное задание") {
			return "регламентные задания"
		}
	}
	if top == "Reports" || !strings.HasSuffix(f, ".bsl") {
		return "отчёты и макеты"
	}
	return "код"
}

// ---------- markdown ----------

// impWhatKey – _what(c, keyed=True): ключ раздела – сбой, факты и путь кода как наборы.
func impWhatKey(c any) string {
	head, facts, path := impWhatParts(c)
	fs := slices.Clone(facts)
	slices.Sort(fs)
	ps := slices.Clone(uniq(path))
	slices.Sort(ps)
	return string(canon.Encode([]any{impAnyStrs(head), impAnyStrs(uniq(fs)), impAnyStrs(ps)}))
}

func impWhatParts(c any) ([]string, []string, []string) {
	var out []string
	e := impErr(c)
	if !pyEq(e[0], e[1]) {
		a, b := "нет", "нет"
		if truthy(e[0]) {
			a = pstr(e[0])
		}
		if truthy(e[1]) {
			b = pstr(e[1])
		}
		out = append(out, "- сбой: "+a+" → "+b)
	}
	var facts []string
	for _, x := range list(mustGet(c, "changes")) {
		y := x
		if Staged[pstr(mustGet(x, "kind"))] {
			key := list(mustGet(x, "key"))
			if len(key) > 0 {
				key = key[1:]
			}
			y = with(x.(canon.Obj), "key", key)
		}
		facts = append(facts, "- "+ChangeLine(y, false))
	}
	var path []string
	for _, x := range list(get(c, "path")) {
		path = append(path, pstr(mustGet(x, "text")))
	}
	return out, uniq(facts), path
}

// impWhat – _what(c, keyed=False): изменения контекста строками.
func impWhat(c any) []string {
	out, facts, path := impWhatParts(c)
	out = append(out, head(facts, impChanges)...)
	if len(facts) > impChanges {
		out = append(out, "- ещё изменений "+strconv.Itoa(len(facts)-impChanges))
	}
	if len(path) > 0 {
		s := "- путь кода: " + strings.Join(head(path, ImpShown), "; ")
		if len(path) > ImpShown {
			s += "; ещё " + strconv.Itoa(len(path)-ImpShown)
		}
		out = append(out, s)
	}
	return out
}

// impPlacesMd – _places: места раздела изменения строками; место из раздела выше – ссылкой (shown дополняется).
func impPlacesMd(cs []any, roots ImpRoots, react map[string][]string, shown map[string]int, n int, many bool) []string {
	var out []string
	var more []any
	left := ImpPlaces
	for k, x := range impBySite(cs).All() {
		s := x.s
		file := mustGet(s, "file")
		if v, ok := shown[k]; ok {
			where := "любой код"
			if truthy(file) {
				where = ImpShort(pstr(file), mustGet(s, "line"))
			}
			out = append(out, "- "+where+" – как в изменении "+strconv.Itoa(v))
			continue
		}
		shown[k] = n // и сверх предела: место изменилось – в «не изменилось» его нет
		if left <= 0 {
			more = append(more, s)
			continue
		}
		left--
		how := impWayText(impWays(x.cs, many))
		var r []string
		if truthy(file) {
			r = react[ImpShort(pstr(file), mustGet(s, "line"))]
		}
		line := "- " + ImpPlace(s, roots.of(s))
		if how != "" {
			line += " – " + how
		}
		if len(r) > 0 {
			line += ". Если запись откажет: " + strings.Join(uniq(r), "; ")
		}
		out = append(out, line)
	}
	return append(out, impMore(more)...)
}

func impSiteCount(cs []any) int {
	seen := map[string]bool{}
	for _, c := range cs {
		for _, s := range list(mustGet(c, "sites")) {
			seen[ImpSiteKey(s)] = true
		}
	}
	return len(seen)
}

// impMarkdown – markdown(d, roots): влияние правки текстом для агента.
func impMarkdown(d canon.Obj, roots ImpRoots) string {
	ctx := list(mustGet(d, "contexts"))
	groups := py.NewDict[string, []any]()
	for _, c := range ctx {
		if ImpChanged(c) {
			k := impWhatKey(c)
			v, _ := groups.Get(k)
			groups.Set(k, append(v, c))
		}
	}
	react := map[string][]string{}
	for _, r := range list(get(d, "reactions")) {
		s := pstr(mustGet(r, "site"))
		react[s] = append(react[s], pstr(mustGet(r, "text")))
	}
	types, _ := mustGet(d, "types").(canon.Obj)
	many := len(types) > 1
	out := []string{"# Где ещё код пишет объекты правки – вне формы", ""}
	for _, kv := range types {
		var ws []string
		for _, w := range list(kv.V) {
			ws = append(ws, pstr(w))
		}
		out = append(out, "- "+kv.K+": "+strings.Join(uniq(ws), "; "))
	}
	saidSet := map[string]bool{}
	for _, c := range ctx {
		if o := get(c, "over"); truthy(o) {
			saidSet[pstr(o)] = true
		}
	}
	var saids []string
	for s := range saidSet {
		saids = append(saids, s)
	}
	slices.Sort(saids)
	said := strings.Join(saids, ", ")
	hd := "Мест записи " + strconv.Itoa(impSiteCount(ctx)) + ": каждое исполнено до и после правки с тем, что место " +
		"ставит объекту само (данные базы и остальные реквизиты неизвестны)"
	if said != "" {
		hd += ", и при значениях, которые сравнивает правка (" + said + ")"
	}
	if capped := mustGet(d, "capped"); truthy(capped) {
		hd += "; ещё контекстов " + pstr(capped) + " не исполнены – предел"
	}
	hd += "."
	switch {
	case len(ctx) == 0:
		hd = "Мест, где код пишет объекты правки вне формы, не найдено – чего поиск не видит, ниже."
	case groups.Len() > 0:
		var all []any
		for _, cs := range groups.Values() {
			all = append(all, cs...)
		}
		hd += " Поведение или путь кода изменились у мест " + strconv.Itoa(impSiteCount(all)) + " – ниже по " +
			"изменениям, место – один раз. Каждое изменение – либо то, что требует задача, либо побочное: побочное " +
			"исправь или объясни, почему так и надо."
	default:
		hd += " Ни у одного места поведение на этих данных не изменилось – это не значит, что последствий нет: " +
			"сверь места по коду и прочитай, чего проверка не видит (ниже)."
	}
	out = append(out, "", hd)
	if len(react) > 0 {
		out = append(out, impReactNote)
	}
	shown := map[string]int{}
	for i, cs := range groups.Values() {
		n := i + 1
		out = append(out, "", "## Изменение "+strconv.Itoa(n)+" – мест "+strconv.Itoa(impSiteCount(cs)))
		out = append(out, impWhat(cs[0])...)
		out = append(out, "Места:")
		out = append(out, impPlacesMd(cs, roots, react, shown, n, many)...)
	}
	hits := map[Proc]int{}
	for _, c := range ctx {
		for _, h := range list(get(c, "hit")) {
			x := list(h)
			hits[Proc{pstr(x[0]), pstr(x[1])}]++
		}
	}
	if wl := ImpWitnessLines(list(get(d, "witness")), hits); len(wl) > 0 {
		out = append(out, "", "## Перебор значений правки", ImpWitnessNote)
		out = append(out, wl...)
	}
	out = append(out, ImpUnchanged(ctx, roots, shown, many)...)
	if rs := list(get(d, "readers")); len(rs) > 0 {
		out = append(out, "", "## Кто читает изменённое – прочитать руками",
			"Поле объекта правки или колонка движений регистра изменились в прогоне; ниже – где код или запрос "+
				"отчёта читает их (объект и поле в одной процедуре или запросе, по тексту). Что код сделает с другим "+
				"значением, исполнитель не проверял: поиск и отбор по прежнему значению, повторная печать, выгрузка. "+
				"Наружу – значение уходит во внешнюю систему, она могла сохранить прежнее. Роль поля у места (по "+
				"тексту): отбор – условие запроса, соединение, поиск и параметр запроса; условие – ветвление кода; "+
				"порядок – группировка и сортировка; вывод – значение читают и передают дальше. Опасные – первыми.")
		for _, r := range rs {
			places := list(mustGet(r, "places"))
			total := toInt(mustGet(r, "total"))
			line := "- " + pstr(mustGet(r, "field")) + " – мест " + strconv.Itoa(total)
			if total > len(places) {
				line += ", разобраны первые " + strconv.Itoa(len(places))
			}
			if roles := ImpRoleCounts(places); roles != "" {
				line += " (" + roles + ")"
			}
			out = append(out, line)
			for _, g := range ImpGroups {
				var ps []any
				for _, p := range places {
					if pyEq(mustGet(p, "group"), g) {
						ps = append(ps, p)
					}
				}
				if len(ps) == 0 {
					continue
				}
				var xs []string
				for _, p := range head(ps, ImpShown) {
					xs = append(xs, ImpReader(p))
				}
				s := "  - " + g + " " + strconv.Itoa(len(ps)) + ": " + strings.Join(xs, "; ")
				if len(ps) > ImpShown {
					s += "; ещё " + strconv.Itoa(len(ps)-ImpShown)
				}
				out = append(out, s)
			}
		}
	}
	out = append(out, "", "## Чего проверка не видит – прочитать руками")
	for _, x := range append(slices.Clone(ImpBlind), impNotForm) {
		out = append(out, "- "+x)
	}
	for _, u := range list(mustGet(d, "unreached")) {
		s := "- правку " + pstr(mustGet(u, "proc")) + " не исполнил ни один контекст"
		if rs := list(mustGet(u, "roots")); len(rs) > 0 {
			var xs []string
			for _, r := range head(rs, 4) {
				xs = append(xs, pstr(r))
			}
			s += "; вызывают: " + strings.Join(xs, ", ")
		}
		out = append(out, s)
	}
	for _, x := range ImpUnchecked(d) {
		out = append(out, "- "+x)
	}
	return strings.Join(out, "\n") + "\n"
}
