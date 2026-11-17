// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/impact.py (строки отчёта по данным impact: _short, _cut, _changed, _site_key, _how, _ways,
// _way_text, _by_site, _unchanged, _more, place, unchecked, _reader, role_counts, witness_lines, inputs и их
// константы)
//
// Только оформление данных impact строками и входы переворотов (inputs) – без исполнения: их берут report.go и
// check.go, и markdown самого impact. Поиск мест, контексты и прогоны до и после (run, over, _same_path) – impact.go
// ветки go/flows-impact (пока – заглушки impact_api.go).
package flows

import (
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

const (
	ImpShown  = 8   // SHOWN: мест в строке – читатели, путь кода, места без типа
	ImpPlaces = 20  // PLACES: мест в разделе изменения и в списке «не изменилось» – дальше числом по модулям
	ImpQuote  = 120 // QUOTE: знаков цитаты места и текста сбоя
	ImpWhy    = 2   // WHY: причин у места – кто решил условия правки
	ImpOver   = 4   // OVER: переворотов карты, сменивших исход записи, – входами контекстов вне формы (inputs)
)

// ImpGroups – GROUPS: группы мест чтения, наружу – первой.
var ImpGroups = []string{"наружу", "регламентные задания", "отчёты и макеты", "код"}

// ImpRoles – ROLES: роль поля у места чтения – от опасной при другом значении к простой.
var ImpRoles = []string{"отбор", "условие", "порядок", "вывод"}

// impServices – SERVICES.values(): подписи сервисов у вызывающих.
var impServices = []string{"HTTP-сервис", "Web-сервис"}

// ImpWitnessNote – WITNESS_NOTE.
const ImpWitnessNote = "Изменённые условия и значения до и после правки на переборе значений (реквизиты, переменные, " +
	"вызовы – одно значение на имя в обоих вариантах): при каких значениях правка решает иначе. Прогон на " +
	"своих данных этих значений обычно не знает – «без изменений» там не значит, что правка ничего не " +
	"меняет; реквизиты и строки из примера – входами контекстов («при …»)."

// ImpBlind – BLIND: чего проверка не видит.
var ImpBlind = []string{
	"данные базы: прогон не читает базу – что вернут запросы и какие реквизиты у записанных объектов, неизвестно; " +
		"строк движений без базы обычно не знаем (их дают табличные части и запросы) – сравниваются поля, которые " +
		"ставит код, и при каких условиях набор пишется",
	"запись через вычисляемый вызов (Выполнить, Вычислить, имя метода строкой) – такие места не найдены",
	"что сделают с изменённым значением места, которые его читают (отчёты, обмены, запросы), – их код не " +
		"исполняется"}

// ImpUniversal – UNIVERSAL: место «любой код без своего контекста».
const ImpUniversal = "любой код без своего контекста (групповое изменение реквизитов, замена и объединение ссылок, " +
	"пометка на удаление из списка, удаление помеченных, обмен данными – по типу их не найти)"

// ImpRu – RU: вид объекта → по-русски (Document → Документ).
var ImpRu = func() map[string]string {
	m := map[string]string{}
	for k, v := range ObjNames.All() {
		for ru, mgr := range ManagersRu.All() {
			if mgr == v[0] {
				m[k] = ru
				break
			}
		}
	}
	return m
}()

// impDirType – DIR_TYPE: папки выгрузки видов объектов.
var impDirType = func() map[string]bool {
	m := map[string]bool{}
	for _, v := range source.TypeDirs.All() {
		m[v] = true
	}
	return m
}()

var impNoData = pyre.MustCompile(`, данные [^→]+?(?= →|$)`, 0) // _how: подпись контекста без данных

// ImpShort – _short(path, line): место коротко – модуль от папки вида без Ext и Form; line пусто (nil, 0) – без строки.
func ImpShort(path string, line any) string {
	parts := strings.Split(path, "/")
	i := 2
	for k, x := range parts {
		if impDirType[x] || x == "CommonModules" || x == "CommonForms" {
			i = k
			break
		}
	}
	var keep []string
	for _, x := range parts[min(i, len(parts)):] {
		if x != "Ext" && x != "Form" {
			keep = append(keep, x)
		}
	}
	s := strings.TrimSuffix(strings.Join(keep, "/"), ".bsl")
	if truthy(line) {
		s += ":" + pstr(line)
	}
	return s
}

// impCut – _cut(text, n): в одну строку, длиннее n знаков – обрезано с «...».
func impCut(text string, n int) string {
	text = strings.Join(strings.FieldsFunc(text, py.IsSpace), " ")
	if py.Len(text) <= n {
		return text
	}
	return py.Slice(text, 0, n) + "..."
}

// ImpPlace – place(s, roots): место записи строкой – модуль и строка, процедура, правка, транзакция, откуда объект, кто
// вызывает; цитата кода места.
func ImpPlace(s any, roots []string) string {
	if truthy(get(s, "universal")) {
		return ImpUniversal
	}
	out := ImpShort(pstr(mustGet(s, "file")), mustGet(s, "line")) + " (" + pstr(mustGet(s, "proc"))
	if truthy(mustGet(s, "in_edit")) {
		out += ", правка"
	}
	if truthy(get(s, "tx")) {
		out += ", в транзакции – отказ откатит всю операцию"
	}
	if c := get(s, "caller"); truthy(c) {
		out += ", объект от " + pstr(c)
	}
	if len(roots) > 0 {
		out += "; вызывают: " + strings.Join(head(roots, 3), ", ")
	}
	out += ")"
	if t := get(s, "text"); truthy(t) {
		out += ": «" + impCut(pstr(t), ImpQuote) + "»"
	}
	return out
}

// impErr – c["error"]: [до, после].
func impErr(c any) []any {
	return list(mustGet(c, "error"))
}

// ImpChanged – _changed(c): у контекста изменилось поведение, путь кода или сбой.
func ImpChanged(c any) bool {
	e := impErr(c)
	return truthy(mustGet(c, "changes")) || truthy(get(c, "path")) || !pyEq(e[0], e[1])
}

// ImpSiteKey – _site_key(s): (файл, строка) места ключом.
func ImpSiteKey(s any) string {
	return string(canon.Encode([]any{mustGet(s, "file"), mustGet(s, "line")}))
}

// impHow – _how(c, many): как место исполнено – подпись контекста без данных, объект – если их несколько.
func impHow(c any, many bool) string {
	text := impNoData.Sub("", pstr(mustGet(c, "label")), 0)
	if many {
		return text
	}
	_, after, _ := strings.Cut(text, ": ")
	return after
}

// impWays – _ways(cs, many): {как исполнено: [при каких значениях; nil – на своих данных]}.
func impWays(cs []any, many bool) *py.Dict[string, []any] {
	out := py.NewDict[string, []any]()
	for _, c := range cs {
		h := impHow(c, many)
		xs, _ := out.Get(h)
		out.Set(h, append(xs, get(c, "over")))
	}
	return out
}

// impWayText – _way_text(ways): «провести, записанный (при X)»; на своих данных то же – без «при».
func impWayText(ways *py.Dict[string, []any]) string {
	var parts []string
	for how, overs := range ways.All() {
		var xs []string
		own := false
		for _, x := range overs {
			own = own || x == nil
			if truthy(x) {
				xs = append(xs, pstr(x))
			}
		}
		if xs = uniq(xs); len(xs) > 0 && !own {
			how += " (при " + strings.Join(xs, "; при ") + ")"
		}
		if how != "" {
			parts = append(parts, how)
		}
	}
	return strings.Join(parts, "; ")
}

// impSite – место и его контексты (_by_site).
type impSite struct {
	s  any
	cs []any
}

// impBySite – _by_site(cs): ключ места → (место, [контексты]) в порядке контекстов.
func impBySite(cs []any) *py.Dict[string, *impSite] {
	out := py.NewDict[string, *impSite]()
	for _, c := range cs {
		for _, s := range list(mustGet(c, "sites")) {
			k := ImpSiteKey(s)
			x, ok := out.Get(k)
			if !ok {
				x = &impSite{s: s}
				out.Set(k, x)
			}
			x.cs = append(x.cs, c)
		}
	}
	return out
}

// ImpRoots – {(файл, процедура): [вызывающие]}: ключ данных impact «файл#процедура» – по первому «#».
type ImpRoots map[[2]string][]string

// ImpRootsOf – roots данных impact ({«файл#процедура»: [вызывающие]}) → ImpRoots.
func ImpRootsOf(v any) ImpRoots {
	out := ImpRoots{}
	o, _ := v.(canon.Obj)
	for _, kv := range o {
		f, p, _ := strings.Cut(kv.K, "#")
		var rs []string
		for _, x := range list(kv.V) {
			rs = append(rs, pstr(x))
		}
		out[[2]string{f, p}] = rs
	}
	return out
}

func (r ImpRoots) of(s any) []string {
	return r[[2]string{pstr(mustGet(s, "file")), pstr(mustGet(s, "proc"))}]
}

// ImpUnchanged – _unchanged(ctx, roots, shown, many): места, где на данных прогона ничего не изменилось (без показанных
// в изменениях – shown: ImpSiteKey), – к сверке по коду, по причинам; до ImpPlaces, дальше – числом по модулям.
func ImpUnchanged(ctxs []any, roots ImpRoots, shown map[string]int, many bool) []string {
	var quiet []any
	for _, c := range ctxs {
		if !ImpChanged(c) {
			quiet = append(quiet, c)
		}
	}
	var rest []*impSite
	for k, v := range impBySite(quiet).All() {
		if _, ok := shown[k]; !ok {
			rest = append(rest, v)
		}
	}
	if len(rest) == 0 {
		return nil
	}
	titles := []string{"Правку исполнили, на этих данных – то же; при других данных может решить иначе",
		"До изменённых процедур не дошли на этих данных – при других данных может дойти",
		"Прогон оборвался – что сделает место, не видно",
		"Правку исполнили, её условия решило само место (код, режим записи, свои данные) – данные базы их не " +
			"меняют",
		"До правки место не доходит – решает его код (операция, режим записи, свои данные), данные базы этого не " +
			"меняют"}
	kinds := make([][]*impSite, len(titles))
	for _, x := range rest {
		hit, broke := false, false
		for _, c := range x.cs {
			hit = hit || truthy(get(c, "hit"))
			broke = broke || truthy(impErr(c)[0])
		}
		var own []any
		for _, c := range x.cs {
			if truthy(get(c, "hit")) == hit && !truthy(get(c, "over")) {
				own = append(own, get(c, "decided"))
			}
		}
		byPlace := len(own) > 0
		for _, d := range own {
			byPlace = byPlace && truthy(d) && pyEq(mustGet(d, "by"), "место")
		}
		kind := 1
		switch {
		case hit && byPlace:
			kind = 3
		case hit:
			kind = 0
		case broke:
			kind = 2
		case byPlace:
			kind = 4
		}
		kinds[kind] = append(kinds[kind], x)
	}
	out := []string{"", "## Не изменилось на данных прогона – мест " + strconv.Itoa(len(rest)) + ": сверь по коду",
		"Место ставит объекту только то, что видно в коде до записи; при других данных базы и реквизитах правка " +
			"может решить иначе. По цитате и вызывающим реши, может ли место дойти до правки с такими данными. У мест – " +
			"почему так: кто решил условия правки или пути к ней – значения места или то, чего прогон не знает."}
	var more []any
	left := ImpPlaces
	for i, got := range kinds {
		if len(got) > 0 {
			out = append(out, titles[i]+" – "+strconv.Itoa(len(got))+":")
		}
		for _, x := range got {
			if left <= 0 {
				more = append(more, x.s)
				continue
			}
			left--
			how := impWayText(impWays(x.cs, many))
			err := ""
			for _, c := range x.cs {
				if e := impErr(c)[0]; truthy(e) {
					err = pstr(e)
					break
				}
			}
			var why []string
			for _, c := range x.cs {
				if d := get(c, "decided"); truthy(d) && !truthy(get(c, "over")) {
					for _, w := range list(mustGet(d, "why")) {
						why = append(why, pstr(w))
					}
				}
			}
			why = head(uniq(why), ImpWhy)
			line := "- " + ImpPlace(x.s, roots.of(x.s))
			if how != "" {
				line += " – " + how
			}
			if len(why) > 0 {
				line += "; почему: " + strings.Join(why, "; ")
			}
			if err != "" {
				line += "; сбой: " + impCut(err, ImpQuote)
			}
			out = append(out, line)
		}
	}
	return append(out, impMore(more)...)
}

// impMore – _more(sites): места сверх предела – числом по модулям.
func impMore(sites []any) []string {
	if len(sites) == 0 {
		return nil
	}
	mods := newCounter[string]()
	for _, s := range sites {
		if f := mustGet(s, "file"); truthy(f) {
			mods.add(ImpShort(pstr(f), nil), 1)
		} else {
			mods.add("любой код", 1)
		}
	}
	var parts []string
	for _, m := range mods.mostCommon() {
		parts = append(parts, m+" ("+strconv.Itoa(mods.get(m))+")")
	}
	return []string{"- ещё мест " + strconv.Itoa(len(sites)) + ": " + strings.Join(parts, ", ")}
}

// ImpUnchecked – unchecked(d): места без типа и удаление, которого ядро не исполняет, – строками «прочитать руками».
func ImpUnchecked(d any) []string {
	var out []string
	unknown, unsupported := list(mustGet(d, "unknown")), list(mustGet(d, "unsupported"))
	for _, s := range head(unknown, ImpShown) {
		out = append(out, ImpShort(pstr(mustGet(s, "file")), mustGet(s, "line"))+" ("+pstr(mustGet(s, "proc"))+"): "+
			pstr(mustGet(s, "text"))+" – объект не определён ("+pstr(mustGet(s, "how"))+")")
	}
	if len(unknown) > ImpShown {
		out = append(out, "ещё мест без типа "+strconv.Itoa(len(unknown)-ImpShown))
	}
	for _, s := range head(unsupported, ImpShown) {
		t := list(mustGet(s, "type"))
		ru, ok := ImpRu[pstr(t[0])]
		if !ok {
			panic(&py.Exc{Type: "KeyError", Msg: py.ReprStr(pstr(t[0]))})
		}
		out = append(out, ImpShort(pstr(mustGet(s, "file")), mustGet(s, "line"))+" ("+pstr(mustGet(s, "proc"))+
			"): удаление "+ru+"."+pstr(t[1])+" – исполнитель не исполняет")
	}
	if len(unsupported) > ImpShown {
		out = append(out, "ещё удалений "+strconv.Itoa(len(unsupported)-ImpShown))
	}
	return out
}

// ImpReader – _reader(p): место чтения строкой – модуль и строка, процедура, роль, вызов из сервиса или задания.
func ImpReader(p any) string {
	via := ""
	for _, r := range list(mustGet(p, "roots")) {
		s := pstr(r)
		ok := strings.HasPrefix(s, "регламентное задание")
		for _, v := range impServices {
			ok = ok || strings.HasPrefix(s, v)
		}
		if ok {
			via = s
			break
		}
	}
	out := ImpShort(pstr(mustGet(p, "file")), mustGet(p, "line")) + " (" + pstr(mustGet(p, "proc"))
	if r := get(p, "role"); truthy(r) {
		out += ", " + pstr(r)
	}
	if via != "" {
		out += "; вызывают: " + via
	}
	return out + ")"
}

// ImpRoleCounts – role_counts(places): места чтения по ролям строкой «отбор 3, вывод 12».
func ImpRoleCounts(places []any) string {
	var parts []string
	for _, r := range ImpRoles {
		n := 0
		for _, p := range places {
			if pyEq(get(p, "role"), r) {
				n++
			}
		}
		if n > 0 {
			parts = append(parts, r+" "+strconv.Itoa(n))
		}
	}
	return strings.Join(parts, ", ")
}

// ImpWitnessLines – witness_lines(found, hits): находки перебора строками отчёта; hits – {(модуль, процедура в нижнем
// регистре): прогонов, которые её исполнили}.
func ImpWitnessLines(found []any, hits map[Proc]int) []string {
	var out []string
	for _, w := range found {
		if !truthy(mustGet(w, "cases")) {
			continue
		}
		line := "- " + ImpShort(pstr(mustGet(w, "file")), mustGet(w, "line")) + " (" + pstr(mustGet(w, "proc")) + ") "
		if arg := get(w, "arg"); truthy(arg) {
			line += "аргумент " + pstr(mustGet(arg, "call")) + ": «" + impCut(pstr(mustGet(arg, "a")), 80) + "» → «" +
				impCut(pstr(mustGet(arg, "b")), 80) + "»: "
		} else {
			line += "«" + impCut(pstr(mustGet(w, "a")), 80) + "» → «" + impCut(pstr(mustGet(w, "b")), 80) + "»: "
		}
		if truthy(mustGet(w, "same")) {
			out = append(out, line+"равносильно на "+pstr(mustGet(w, "cases"))+" вариантах значений")
			continue
		}
		var ex []string
		example, _ := mustGet(w, "example").(canon.Obj)
		for _, kv := range example {
			ex = append(ex, kv.K+" = "+pstr(kv.V))
		}
		exs := strings.Join(ex, ", ")
		n := strconv.Itoa(hits[Proc{pstr(mustGet(w, "file")), py.Lower(pstr(mustGet(w, "proc")))}])
		switch {
		case pyEq(mustGet(w, "kind"), "оператор") && exs != "":
			line += "исполняется, например, при " + exs
		case pyEq(mustGet(w, "kind"), "оператор"):
			line += "исполняется при любых значениях"
		case truthy(mustGet(w, "always")) || exs == "":
			line += "иначе при любых значениях"
		default:
			line += "иначе, например, при " + exs
		}
		out = append(out, line+"; исполнили прогонов: "+n)
	}
	return out
}

// ImpInputs – inputs(m): перевороты разницы карт (check: compare_maps с "maps"), у которых правка поменяла исход
// записи (записан или нет, отказ), → входы контекстам вне формы [(метка, {"data", "fo", "rights", "read"})]: отличия
// переворота от базового сценария (опции, права, реквизиты и поле, которое ввёл пользователь; режим – нет), к
// реквизитам – прочитанное процедурами правки ("read" карты). Одинаковые – один раз, первый шаг раньше второго, до
// ImpOver.
func ImpInputs(m canon.Obj) []canon.KV {
	maps := list(mustGet(m, "maps"))
	base, _ := mustGet(maps[1], "base").(canon.Obj)
	entry := map[string]any{}
	for _, mp := range maps {
		for _, f := range list(mustGet(mp, "flips")) {
			entry[pstr(mustGet(f, "label"))] = f
		}
	}
	had := list(get(base, "change"))
	var first, second []any // sorted по bool(after): первый шаг, затем второй, порядок внутри – тот же
	for _, c := range list(mustGet(m, "changed")) {
		f, ok := entry[pstr(mustGet(c, "label"))]
		if !ok {
			panic(&py.Exc{Type: "KeyError", Msg: py.ReprStr(pstr(mustGet(c, "label")))})
		}
		if truthy(get(f, "after")) {
			second = append(second, c)
		} else {
			first = append(first, c)
		}
	}
	var out []canon.KV
	var seen []any
	for _, c := range append(first, second...) {
		if e := impErr(c); truthy(e[0]) || truthy(e[1]) {
			continue
		}
		outcome := false
		for _, x := range append(list(mustGet(c, "new")), list(mustGet(c, "gone"))...) {
			k := mustGet(x, "kind")
			if !truthy(get(x, "cascade")) && (pyEq(k, "отказ") || pyEq(k, "запись") && len(list(mustGet(x, "key"))) == 2) {
				outcome = true
				break
			}
		}
		if !outcome {
			continue
		}
		label := pstr(mustGet(c, "label"))
		f := entry[label]
		spec, _ := mustGet(f, "spec").(canon.Obj)
		inp := canon.Obj{}
		for _, k := range []string{"data", "fo", "rights"} {
			got := canon.Obj{}
			own, _ := get(spec, k).(canon.Obj)
			was, _ := get(base, k).(canon.Obj)
			for _, kv := range own {
				if !pyEq(get(was, kv.K), kv.V) {
					got = append(got, kv)
				}
			}
			inp = append(inp, canon.KV{K: k, V: got})
		}
		data := inp[0].V.(canon.Obj)
		for _, nv := range list(get(spec, "change")) {
			x := list(nv)
			in := false
			for _, h := range had {
				in = in || pyEq(h, x)
			}
			if !in {
				data = set(data, pstr(x[0]), x[1])
			}
		}
		inp[0].V = data
		some, dup := false, false
		for _, kv := range inp {
			some = some || truthy(kv.V)
		}
		for _, s := range seen {
			dup = dup || pyEq(s, inp)
		}
		if !some || dup {
			continue
		}
		seen = append(seen, inp)
		read := get(f, "read")
		if !truthy(read) {
			read = canon.Obj{}
		}
		out = append(out, canon.KV{K: label, V: append(inp, canon.KV{K: "read", V: read})})
	}
	return head(out, ImpOver)
}
