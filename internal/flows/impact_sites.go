// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/impact.py: места записи затронутых объектов (sites) – файлы-кандидаты, объект получателя по
// потоку значений (ValFlow) или по присваиваниям в тексте, контекст места, объект от вызывающих.
package flows

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// impParam – параметр варианта места: None, (номер, проверки типа) – объект ставит вызывающий, "pv" – выведен из
// параметров, номер параметра (по тексту: присваивания нет – значение пришло извне).
type impParam struct {
	kind int // 0 – None, 1 – (номер, проверки), 2 – "pv", 3 – номер
	i    int
	chk  []ValChk
}

func (p impParam) key() string {
	switch p.kind {
	case 1:
		return "t" + valParam(p.i, p.chk).Key()
	case 2:
		return "pv"
	case 3:
		return "i" + strconv.Itoa(p.i)
	}
	return ""
}

// impKind – вариант объекта места: (тип, как, присваивание, существующий, параметр); ts: nil – None, один – тип,
// больше – список (ссылка составного типа: место на каждый).
type impKind struct {
	ts       []impT
	how      string
	bind     string
	existing bool
	param    impParam
}

// impTyped – (тип, как) _type_of.
type impTyped struct {
	ts  []impT
	how string
}

func impTypeVal(t impT) []any { return []any{t[0], t[1]} }

func impTypeOfSite(s any) impT {
	x := list(get(s, "type"))
	return impT{pstr(x[0]), pstr(x[1])}
}

// impXMLModules – _xml_modules: XML с типом объекта → модули, которые могут работать с таким значением.
func impXMLModules(f string) []string {
	if strings.HasSuffix(f, "/Ext/Form.xml") {
		return []string{f[:len(f)-len("Form.xml")] + "Form/Module.bsl"}
	}
	parts := strings.Split(f, "/")
	if len(parts) >= 2 && strings.HasSuffix(f, ".xml") {
		if _, ok := impKindOfDir[parts[len(parts)-2]]; ok {
			base := f[:len(f)-len(".xml")]
			return []string{base + "/Ext/ObjectModule.bsl", base + "/Ext/ManagerModule.bsl"}
		}
	}
	return nil
}

// impFits – _fits: объект t подходит типам ссылки rt.
func impFits(t impT, rt []Typ) bool {
	return hasTyp(rt, Typ{t[0], py.Lower(t[1])}) || hasTyp(rt, Typ{t[0], "*"}) || hasTyp(rt, Typ{"*", "*"})
}

var (
	impFormAttr = pyre.MustCompile(`(?:РеквизитФормыВЗначение|FormAttributeToValue)\s*\(\s*"(\w+)"|`+
		`(?:ДанныеФормыВЗначение|FormDataToValue)\s*\(\s*(\w+)\s*,`, pyre.I)
	impFormObj   = pyre.MustCompile(`(\w+)Object\.(\w+)$`, 0)
	impGetObject = pyre.MustCompile(`([\w.]+)\.(?:ПолучитьОбъект|GetObject)\s*\(`, pyre.I)
	impRefOf     = pyre.MustCompile(`\s*(\w+)\.(\w+)\.(?:ПолучитьСсылку|НайтиПо\w+|ПустаяСсылка|GetRef|FindBy\w+|EmptyRef)\s*\(`,
		pyre.I)
	impFromTable = pyre.MustCompile(`(?<![\w.])(?:ИЗ|FROM|СОЕДИНЕНИЕ|JOIN)[\s|]+(Документ|Справочник|БизнесПроцесс|Задача|`+
		`ПланВидовХарактеристик|ПланСчетов)\.(\w+)`, pyre.I)
)

func impByRuOf(k string) string {
	v, ok := impByRu.Get(py.Lower(k))
	if !ok {
		panic(&py.Exc{Type: "KeyError", Msg: py.ReprStr(py.Lower(k))})
	}
	return v
}

func impByMgrOf(k string) string {
	v, ok := impByMgr.Get(py.Lower(k))
	if !ok {
		panic(&py.Exc{Type: "KeyError", Msg: py.ReprStr(py.Lower(k))})
	}
	return v
}

func impAttr(m *meta.Meta, low string) *meta.Attr {
	if m == nil || m.Attrs == nil {
		return nil
	}
	for n, a := range m.Attrs.All() {
		if py.Lower(n) == low {
			return a
		}
	}
	return nil
}

// receiver – _receiver: чей объект даёт «X.ПолучитьОбъект()» места → (типы, как); ok=false – None.
func (ix *impIx) receiver(path string, proc *impProc, binding string, affected []impT) ([]Typ, string, bool) {
	if fa := impFormAttr.Search(binding); fa != nil {
		n := fa.Group(1)
		if n == "" {
			n = fa.Group(2)
		}
		ts, _ := ValFormNames(ix, path).Get(py.Lower(n))
		var objs []Typ
		for _, t := range ts {
			if x := impFormObj.Search(t); x != nil && ObjNames.Has(x.Group(1)) {
				objs = append(objs, Typ{x.Group(1), py.Lower(x.Group(2))})
			}
		}
		if len(objs) > 0 {
			return valTyps(objs), "реквизит формы", true
		}
		return nil, "", false
	}
	m := impGetObject.Search(binding)
	if m == nil {
		return nil, "", false
	}
	parts := strings.Split(m.Group(1), ".")
	if len(parts) == 1 {
		recs, _ := impAssigns(proc.Lines(), impNoK, parts[0])
		var got []string
		for _, r := range recs {
			if impNoValue.FullMatch(r.rhs) == nil {
				got = append(got, r.rhs)
			}
		}
		all := len(got) > 0
		var refs []Typ
		for _, r := range got {
			x := impRefOf.Match(r)
			if x == nil || !impByMgr.Has(py.Lower(x.Group(1))) {
				all = false
				break
			}
			refs = append(refs, Typ{impByMgrOf(x.Group(1)), py.Lower(x.Group(2))})
		}
		if all {
			return valTyps(refs), "тип ссылки", true
		}
	}
	if len(parts) > 1 {
		switch py.Lower(parts[0]) {
		case "этотобъект", "thisobject", "объект", "object":
			parts = parts[1:]
		}
	}
	md := impModule(ix.before, path)
	var own *meta.Meta
	if _, ok := source.TypeDirs.Get(md.kind); ok && md.name != "" {
		own = ix.meta(md.kind, md.name)
	}
	last := py.Lower(parts[len(parts)-1])
	if own != nil && len(parts) == 1 {
		if a := impAttr(own, last); a != nil {
			return ValRefTypes(a.Types), "тип ссылки", true
		}
	}
	if own != nil && len(parts) == 2 {
		loop := pyre.Cached(`(?:Для\s+Каждого|For\s+Each)\s+`+pyre.Escape(parts[0])+`\s+(?:Из|In)\s+(?:\w+\.)?(\w+)`,
			pyre.I).Search(proc.Text)
		coll := ""
		if loop != nil {
			coll = py.Lower(loop.Group(1))
		}
		tss := map[string]*meta.TS{}
		if own.TS != nil {
			for n, t := range own.TS.All() {
				tss[py.Lower(n)] = t
			}
		}
		if _, in := tss[coll]; loop != nil && !in {
			src := pyre.Cached(`(?<![\w.])`+pyre.Escape(loop.Group(1))+`\s*=\s*`+impRowsOf, pyre.I).Search(proc.Text)
			if src != nil {
				coll = py.Lower(src.Group(2))
			}
		}
		if ts := tss[coll]; ts != nil && ts.Cols != nil {
			for n, c := range ts.Cols.All() {
				if py.Lower(n) == last {
					return ValRefTypes(c.Types), "тип ссылки", true
				}
			}
		}
	}
	if ts, ok := ValFormNames(ix, path).Get(last); ok {
		return ValRefTypes(ts), "тип ссылки", true
	}
	var got [][]Typ
	if len(parts) == 2 {
		got = ix.queryField(proc, last, affected)
	}
	if len(parts) == 2 && parts[0] != "" && len(impUnion(got)) == 0 {
		if src := ix.sourceProc(path, proc, parts[0]); src != nil {
			got = ix.queryField(src, last, affected)
		}
	}
	if u := impUnion(got); len(u) > 0 {
		distinct := map[string]bool{}
		for _, g := range got {
			distinct[impTypsKey(g)] = true
		}
		if len(distinct) == 1 {
			return u, "поле запроса", true
		}
		return u, "таблица запроса", true
	}
	if last == "ссылка" || last == "ref" {
		var tables []Typ
		for _, x := range impFromTable.FindIter(proc.Text) {
			tables = append(tables, Typ{impByRuOf(x.Group(1)), py.Lower(x.Group(2))})
		}
		if len(tables) > 0 {
			return valTyps(tables), "таблица запроса", true
		}
		return nil, "", false
	}
	for _, t := range affected {
		if a := impAttr(ix.meta(t[0], t[1]), last); a != nil && len(ValRefTypes(a.Types)) > 0 {
			if strings.Contains(m.Group(1), ".") {
				return ValRefTypes(a.Types), "реквизит с тем же именем", true
			}
			return ValRefTypes(a.Types), "имя реквизита", true
		}
	}
	return nil, "", false
}

// impUnion – set().union(*got).
func impUnion(got [][]Typ) []Typ {
	var out []Typ
	for _, g := range got {
		out = append(out, g...)
	}
	return valTyps(out)
}

func impTypsKey(ts []Typ) string {
	var b strings.Builder
	for _, t := range valTyps(slices.Clone(ts)) {
		b.WriteString(t.Kind + "\x00" + t.Name + "\x01")
	}
	return b.String()
}

var (
	impQueryLine = pyre.MustCompile(`(?m)^\s*\|`, 0)
	impParen     = pyre.MustCompile(`\s*\(`, 0)
	impAsAlias   = pyre.MustCompile(`\s+(?:КАК|AS)\s+(\w+)`, pyre.I)
)

// queryField – _query_field: типы ссылок колонки field выборки запросов процедуры → [{(вид, имя)}] по каждой таблице
// колонки.
func (ix *impIx) queryField(proc *impProc, field string, affected []impT) [][]Typ {
	q := impQueryLine.Sub(" ", proc.Text, 0)
	type tab struct{ kind, name, part string }
	tables := map[string][]tab{}
	for _, m := range impQueryTable.FindIter(q) {
		i := m.End(0)
		if impParen.MatchAt(q, i) != nil {
			depth := 0
			i += strings.IndexByte(q[i:], '(')
			for ; i < len(q); i++ {
				switch q[i] {
				case '(':
					depth++
				case ')':
					depth--
				}
				if depth == 0 {
					break
				}
			}
			if i == len(q) { // range до конца: i – последний индекс
				i = len(q) - 1
			}
			i++
		}
		if alias := impAsAlias.MatchAt(q, i); alias != nil {
			k := py.Lower(alias.Group(1))
			kind, _ := impQueryKind.Get(py.Lower(m.Group(1)))
			tables[k] = append(tables[k], tab{kind, m.Group(2), m.Group(3)})
		}
	}
	var out [][]Typ
	for _, batch := range strings.Split(q, ";") {
		if impInto.Search(batch) != nil {
			continue
		}
		var items []string
		for _, m := range impSelectList.FindIter(batch) {
			if strings.HasSuffix(py.RStrip(batch[:m.Start(0)]), "(") {
				continue
			}
			items = append(items, impTopSplit(m.Group(1))...)
		}
		where := impWhere.Search(batch)
		for _, it := range items {
			f := impColumn.FullMatch(it)
			if f == nil {
				continue
			}
			name := f.Group(3)
			if name == "" {
				name = f.Group(2)
			}
			if py.Lower(name) != py.Lower(field) {
				continue
			}
			var refs []Typ
			w := ""
			if where != nil {
				w = where.Group(1)
			}
			for _, x := range pyre.Cached(`(НЕ\s+|NOT\s+)?(?<![\w.])`+pyre.Escape(f.Group(1))+`\.`+pyre.Escape(f.Group(2))+
				`\s+(?:ССЫЛКА|REFS)\s+(?:Документ|Document)\.(\w+)`, pyre.I).FindIter(w) {
				if x.Group(1) == "" {
					refs = append(refs, Typ{"Document", py.Lower(x.Group(2))})
				}
			}
			for _, t := range tables[py.Lower(f.Group(1))] {
				if len(refs) > 0 {
					out = append(out, valTyps(refs))
				} else {
					out = append(out, ix.column(t.kind, t.name, t.part, f.Group(2), affected))
				}
			}
		}
	}
	return out
}

// impTopSplit – _top_split: части текста между запятыми вне скобок.
func impTopSplit(text string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, text[start:i])
				start = i + 1
			}
		}
	}
	return append(out, text[start:])
}

// column – _column: типы ссылок колонки col таблицы запроса → {(вид, имя)}.
func (ix *impIx) column(kind, name, part, col string, affected []impT) []Typ {
	aff := make([][2]string, len(affected))
	for i, t := range affected {
		aff[i] = t
	}
	ts, _ := impMust2(ValColTypes(ix, kind, name, part, col, aff))
	return ts
}

var impFuncCall = pyre.MustCompile(`\s*(?:(\w+)\.)?(?:(\w+)\.)?(\w+)\s*\(`, 0)

// sourceProc – _source_proc: строки var – результат функции → процедура функции | nil.
func (ix *impIx) sourceProc(path string, proc *impProc, v string) *impProc {
	loop := pyre.Cached(`(?:Для\s+Каждого|For\s+Each)\s+`+pyre.Escape(v)+`\s+(?:Из|In)\s+(\w+)\s`, pyre.I).Search(proc.Text)
	name := v
	if loop != nil {
		name = loop.Group(1)
	}
	recs, _ := impAssigns(proc.Lines(), impNoK, name)
	type call struct {
		mod, name, fn  string
		ok, has1, has2 bool
	}
	got := map[call]bool{}
	var one call
	for _, r := range recs {
		if impNoValue.FullMatch(r.rhs) != nil {
			continue
		}
		var c call
		if m := impFuncCall.Match(r.rhs); m != nil {
			g1, ok1 := m.GroupOK(1)
			g2, ok2 := m.GroupOK(2)
			c = call{g1, g2, m.Group(3), true, ok1, ok2}
		}
		got[c] = true
		one = c
	}
	if len(got) != 1 || !one.ok {
		return nil
	}
	mod, nm, fn := one.mod, one.name, one.fn
	if !one.has1 {
		mod = ""
	}
	if !one.has2 {
		nm = ""
	}
	mgrs := map[string]string{}
	for k, v := range impByMgr.All() {
		mgrs[k] = v
	}
	for k, v := range RegNames.All() {
		mgrs[py.Lower(v[1])] = k
	}
	switch {
	case mod != "" && nm != "" && mgrs[py.Lower(mod)] != "":
		kind := mgrs[py.Lower(mod)]
		d, _ := source.TypeDirs.Get(kind)
		path = ix.before.Root + "/" + d + "/" + ix.properName(kind, nm) + "/Ext/ManagerModule.bsl"
	case mod != "" && nm == "":
		path = ix.before.Root + "/CommonModules/" + mod + "/Ext/Module.bsl"
	case mod != "":
		return nil
	}
	lf := py.Lower(fn)
	for _, p := range ix.procs(path, "before") {
		if py.Lower(p.Name) == lf {
			return p
		}
	}
	return nil
}

var (
	impMgrCreate = pyre.MustCompile(`(?<![\w.])(\w+)\.(\w+)\.Создать\w*\s*\(`, 0)
	impMgrAny    = pyre.MustCompile(`(?<![\w.])(\w+)\.(\w+)\.\w+\s*\(`, 0)
	impObjSuffix = pyre.MustCompile(`(?:Объект|Object)$`, pyre.I)
)

func impHasT(ts []impT, t impT) bool { return slices.Contains(ts, t) }

// typeOf – _type_of: тип объекта переменной места → (тип | [типы] | None, как определён).
func (ix *impIx) typeOf(path string, proc *impProc, v, binding string, affected []impT) impTyped {
	if binding != "" {
		m := impMgrCreate.Search(binding)
		if m == nil && strings.Contains(py.Lower(binding), "получитьобъект") {
			m = impMgrAny.Search(binding)
		}
		if m != nil && impByMgr.Has(py.Lower(m.Group(1))) {
			want := Typ{impByMgrOf(m.Group(1)), py.Lower(m.Group(2))}
			for _, x := range affected {
				if (Typ{x[0], py.Lower(x[1])}) == want {
					return impTyped{[]impT{x}, "менеджер"}
				}
			}
			return impTyped{nil, "другой объект"}
		}
	}
	rt, how, got := ix.receiver(path, proc, binding, affected)
	if got {
		var ok []impT
		for _, t := range affected {
			if impFits(t, rt) {
				ok = append(ok, t)
			}
		}
		if len(ok) > 0 {
			return impTyped{ok, how}
		}
		if how != "имя реквизита" {
			return impTyped{nil, "другой объект"}
		}
	}
	obj := impObjBinding.Search(binding) != nil
	used := map[string]bool{}
	for _, u := range pyre.Cached(`(?<![\w.])`+pyre.Escape(v)+`\.(\w+)`, pyre.I).FindAll(proc.Text) {
		used[py.Lower(u)] = true
	}
	var fits []impT
	alien := map[impT]bool{}
	for _, t := range affected {
		meth := ix.methods(t[0], t[1])
		for u := range used {
			if x, ok := meth.Get(u); ok && x.Export {
				return impTyped{[]impT{t}, "метод модуля объекта"}
			}
		}
		own := map[string]bool{}
		if m := ix.meta(t[0], t[1]); m != nil {
			if m.Attrs != nil {
				for _, n := range m.Attrs.Keys() {
					own[py.Lower(n)] = true
				}
			}
			if m.TS != nil {
				for _, n := range m.TS.Keys() {
					own[py.Lower(n)] = true
				}
			}
		}
		meets := false
		for u := range used {
			if own[u] {
				meets = true
			}
			if !own[u] && !meth.Has(u) && !impStd[u] {
				alien[t] = true
			}
		}
		if meets {
			fits = append(fits, t)
		}
	}
	named := map[Typ]bool{}
	for _, m := range impTypeToken.FindIter(proc.Text) {
		named[Typ{impByRuOf(m.Group(1)), py.Lower(m.Group(2))}] = true
	}
	var hit []impT
	for _, t := range affected {
		if named[Typ{t[0], py.Lower(t[1])}] && (obj || impHasT(fits, t)) && !alien[t] {
			hit = append(hit, t)
		}
	}
	if len(hit) == 1 {
		return impTyped{hit, "имя объекта в процедуре"}
	}
	if len(hit) == 0 {
		name := py.Lower(impObjSuffix.Sub("", v, 0))
		for _, t := range affected {
			if py.Lower(t[1]) == name && !alien[t] {
				hit = append(hit, t)
			}
		}
		if len(hit) == 1 {
			return impTyped{hit, "имя переменной"}
		}
	}
	if ref := impGetObject.Search(binding); len(hit) == 0 && ref != nil && impModule(ix.before, path).mk != "common" {
		r := ref.Group(1)
		lr := py.Lower(r)
		params := map[string]bool{}
		for _, x := range proc.Params {
			params[py.Lower(x)] = true
		}
		first, _, _ := strings.Cut(lr, ".")
		if !strings.Contains(r, ".") || strings.HasSuffix(lr, ".ссылка") || strings.HasSuffix(lr, ".ref") || !params[first] {
			mod := map[Typ]bool{}
			for _, m := range impMetaMention.FindIter(ix.text(path, "before")) {
				mod[Typ{impByMgrOf(m.Group(1)), py.Lower(m.Group(2))}] = true
			}
			for _, t := range affected {
				if mod[Typ{t[0], py.Lower(t[1])}] && !alien[t] {
					hit = append(hit, t)
				}
			}
			if len(hit) == 1 {
				return impTyped{hit, "метаданные модуля"}
			}
		}
	}
	if len(hit) > 1 {
		return impTyped{nil, "неоднозначно"}
	}
	return impTyped{nil, "не определён"}
}

// impVarRe – регулярка с именем переменной (re.escape) и флагом I.
func impVarRe(pattern, v string) *pyre.Regexp {
	return pyre.Cached(strings.ReplaceAll(pattern, "{v}", pyre.Escape(v)), pyre.I)
}

var (
	impPostingRe = pyre.MustCompile(`\.(?:Проведение|Posting)\b`, pyre.I)
	impUnpostRe  = pyre.MustCompile(`\.(?:ОтменаПроведения|UndoPosting)\b`, pyre.I)
	impModeRe    = pyre.MustCompile(`РежимЗаписиДокумента\.|DocumentWriteMode\.`, pyre.I)
	impFalseRe   = pyre.MustCompile(`(?:Ложь|False)\b.*`, pyre.I)
)

// context – _context: что код ставит объекту переменной v до операции → (code, данные).
func (ix *impIx) context(t impT, v, beforeText, op, args string) (canon.Obj, canon.Obj) {
	var load any
	for _, m := range impVarRe(`(?<![\w.]){v}\.ОбменДанными\.Загрузка\s*=\s*([^;]+);`, v).FindIter(beforeText) {
		load = impLiteral(m.Group(1))
	}
	props := canon.Obj{}
	for _, m := range impVarRe(`(?<![\w.]){v}\.ДополнительныеСвойства\.Вставить\(\s*"(\w+)"\s*(?:,\s*([^;]*?))?\)\s*;`, v).
		FindIter(beforeText) {
		var val any = true
		if g, ok := m.GroupOK(2); ok && g != "" {
			val = impLiteral(g)
		}
		props = set(props, m.Group(1), val)
	}
	md := ix.meta(t[0], t[1])
	attrs, ts := map[string]string{}, map[string]string{}
	if md != nil {
		if md.Attrs != nil {
			for _, n := range md.Attrs.Keys() {
				attrs[py.Lower(n)] = n
			}
		}
		if md.TS != nil {
			for _, n := range md.TS.Keys() {
				ts[py.Lower(n)] = n
			}
		}
	}
	data := canon.Obj{}
	for _, m := range impVarRe(`(?<![\w.]){v}\.(\w+)\s*=\s*([^;]+);`, v).FindIter(beforeText) {
		k := py.Lower(m.Group(1))
		if n, ok := attrs[k]; ok && !impSkipAttrs[k] {
			val := impLiteral(m.Group(2))
			if val == nil {
				data = impDel(data, n)
			} else {
				data = set(data, n, val)
			}
		}
	}
	for _, m := range impVarRe(`(?<![\w.]){v}\.(\w+)\.(?:Добавить|Загрузить|Add|Load)\s*\(`, v).FindIter(beforeText) {
		if n, ok := ts[py.Lower(m.Group(1))]; ok {
			data = set(data, n, []any{canon.Obj{}})
		}
	}
	methods := ix.methods(t[0], t[1])
	calls := []any{}
	for _, m := range impVarRe(`(?<![\w.]){v}\.(\w+)\s*\(`, v).FindIter(beforeText) {
		k := py.Lower(m.Group(1))
		if x, ok := methods.Get(k); ok && x.Export && !impOps.Has(k) {
			calls = append(calls, x.Name)
		}
	}
	a := py.Strip(args)
	switch {
	case op == "write" && impPostingRe.Search(a) != nil:
		op = "post"
	case op == "write" && impUnpostRe.Search(a) != nil:
		op = "unpost"
	case op == "write" && a != "" && impModeRe.Search(a) == nil:
		op = "write|post"
	}
	if op == "mark" && impFalseRe.FullMatch(a) != nil {
		op = "write"
	}
	code := canon.O("op", op, "load", load, "props", props, "calls", calls)
	fill := impVarRe(`(?<![\w.]){v}\.(?:Заполнить|Fill)\s*\(\s*(\S)?`, v).Search(beforeText)
	if fill != nil {
		if g, ok := fill.GroupOK(1); ok && g != "" && g != ")" {
			code = append(code, canon.KV{K: "fill", V: "data"})
		} else {
			code = append(code, canon.KV{K: "fill", V: true})
		}
	}
	if fill != nil && pyEq(get(code, "fill"), "data") ||
		impVarRe(`ЗаполнитьЗначенияСвойств\s*\(\s*{v}\s*,|(?<![\w.])\w+\s*\([^;]*(?<![\w.]){v}\s*[,)]`, v).
			Search(beforeText) != nil {
		code = append(code, canon.KV{K: "rest", V: "unknown"})
	}
	return code, data
}

// impDel – del d[k].
func impDel(d canon.Obj, k string) canon.Obj {
	for i := range d {
		if d[i].K == k {
			return append(slices.Clone(d[:i]), d[i+1:]...)
		}
	}
	return d
}

var impWordRe = pyre.MustCompile(`\w+`, 0)

// fill – _fill: чем код заполняет объект переменной v до операции → {реквизит в нижнем регистре: значение}; ok=false
// – None (заполняет непрозрачно).
func (ix *impIx) fill(path string, proc *impProc, v, beforeText string) (canon.Obj, bool) {
	if impVarRe(`ЗаполнитьЗначенияСвойств\s*\(\s*{v}\s*,|(?<![\w.])\w+\s*\([^;]*(?<![\w.]){v}\s*[,)]`, v).
		Search(beforeText) != nil {
		return nil, false
	}
	ms := impVarRe(`(?<![\w.]){v}\.(?:Заполнить|Fill)\s*\(\s*([^;]*?)\s*\)\s*;`, v).FindIter(beforeText)
	if len(ms) == 0 || ms[len(ms)-1].Group(1) == "" {
		return canon.Obj{}, true
	}
	arg := ms[len(ms)-1].Group(1)
	var got canon.Obj
	gotOK := false
	if impWordRe.FullMatch(arg) != nil {
		got, gotOK = impStruct(beforeText, arg)
	}
	idx := -1
	for i, x := range proc.Params {
		if py.Lower(x) == py.Lower(arg) {
			idx = i
			break
		}
	}
	if gotOK || idx < 0 {
		return got, gotOK
	}
	out := canon.Obj{}
	ups := ix.callers(path, proc.Name)
	ups = ups[:min(len(ups), impRoots+2)]
	for _, u := range ups {
		cp := impEnclosing(ix.procs(u.File, "before"), u.Line)
		if cp == nil {
			return nil, false
		}
		lines, k := cp.Lines(), u.Line-cp.Line
		args, _ := impCallArgs(strings.Join(impLinesRange(lines, k, k+12), "\n"), proc.Name)
		a := ""
		if idx < len(args) {
			a = args[idx]
		}
		var s canon.Obj
		sOK := false
		if impWordRe.FullMatch(a) != nil {
			s, sOK = impStruct(strings.Join(impLinesTo(lines, k), "\n"), a)
		}
		if !sOK {
			return nil, false
		}
		for _, kv := range s {
			if was, ok := out.Get(kv.K); !ok || pyEq(was, kv.V) {
				out = set(out, kv.K, kv.V)
			} else {
				out = set(out, kv.K, "заполнено")
			}
		}
	}
	if len(ups) == 0 {
		return nil, false
	}
	return out, true
}

// impLinesTo – lines[:k] Python (k < 0 – от конца).
func impLinesTo(lines []string, k int) []string {
	if k < 0 {
		k += len(lines)
		if k < 0 {
			k = 0
		}
	}
	return lines[:min(k, len(lines))]
}

// impLinesRange – lines[a:b] Python.
func impLinesRange(lines []string, a, b int) []string {
	n := len(lines)
	norm := func(i int) int {
		if i < 0 {
			i += n
			if i < 0 {
				i = 0
			}
		}
		return min(i, n)
	}
	a, b = norm(a), norm(b)
	if a >= b {
		return nil
	}
	return lines[a:b]
}

// ---------- места ----------

// impSitesOut – sites: места, места без типа, операции, которых ядро не исполняет.
type impSitesOut struct {
	found, unknown, unsupported []any
}

// sites – места, где код пишет затронутые объекты; types дополняется объектами мест в изменённых процедурах.
func (ix *impIx) sites(types *py.Dict[impT, []string]) impSitesOut {
	affected := types.Keys()
	files := py.NewDict[string, bool]()
	weak := map[string]bool{}
	// поиск – сразу по всем объектам (Searcher), разбор – в порядке Python
	var qs [][2]string
	for _, t := range affected {
		on, _ := ObjNames.Get(t[0])
		ru := impRu(t[0])
		q := []string{on[0] + "." + t[1], ru + "." + t[1], ru + "Ссылка." + t[1], ru + "Объект." + t[1]}
		for _, x := range ix.methods(t[0], t[1]).Values() {
			if x.Export {
				q = append(q, "."+x.Name+"(")
			}
		}
		for _, x := range q {
			for _, g := range BSL {
				qs = append(qs, [2]string{x, g})
			}
		}
		for _, g := range impXML {
			qs = append(qs, [2]string{"cfg:" + t[0] + "Ref." + t[1] + "<", g})
		}
	}
	ix.prefetch(qs)
	for _, t := range affected {
		on, _ := ObjNames.Get(t[0])
		ru := impRu(t[0])
		q := []string{on[0] + "." + t[1], ru + "." + t[1], ru + "Ссылка." + t[1], ru + "Объект." + t[1]}
		for _, x := range ix.methods(t[0], t[1]).Values() {
			if x.Export {
				q = append(q, "."+x.Name+"(")
			}
		}
		for _, got := range ix.findAll(q, BSL) {
			for _, h := range got {
				if strings.HasSuffix(h.File, ".bsl") {
					files.Set(h.File, true)
				}
			}
		}
		files.Set(ix.objectPath(t[0], t[1]), true)
		for _, h := range ix.find("cfg:"+t[0]+"Ref."+t[1]+"<", impXML) {
			for _, m := range impXMLModules(h.File) {
				if !files.Has(m) {
					weak[m] = true
				}
				files.Set(m, true)
			}
		}
	}
	for _, path := range ix.edited.Keys() {
		files.Set(path, true)
	}
	order := files.Keys()
	slices.SortStableFunc(order, func(a, b string) int {
		ea, eb := !ix.edited.Has(a), !ix.edited.Has(b)
		if ea != eb {
			if !ea {
				return -1
			}
			return 1
		}
		if weak[a] != weak[b] {
			if !weak[a] {
				return -1
			}
			return 1
		}
		return strings.Compare(a, b)
	})
	order = order[:min(len(order), impFiles+ix.edited.Len())]
	ix.prefetchTexts(order)
	aff := make([][2]string, len(affected))
	for i, t := range affected {
		aff[i] = t
	}
	flow := NewValFlow(ix, aff)
	var out impSitesOut
	if ix.shadow != nil {
		defer ix.shadow(order, affected)()
	}
	for _, f := range order {
		ix.fileSites(flow, f, affected, types, &out)
	}
	return out
}

// fileSites – места записи файла f (тело цикла sites по файлам): в out и, если задан, в onSite. halt – больше не
// искать (у мест наперёд: sites уже закончил).
func (ix *impIx) fileSites(flow *ValFlow, f string, affected []impT, types *py.Dict[impT, []string], out *impSitesOut) {
	md := impModule(ix.before, f)
	var own *impT
	if md.mk == "object" && impHasT(affected, impT{md.kind, md.name}) {
		own = &impT{md.kind, md.name}
	}
	sides := []string{"before"}
	if ix.edited.Has(f) {
		sides = []string{"before", "after"}
	}
	for _, side := range sides {
		changed := map[string]bool{}
		if ns, ok := ix.edited.Get(f); ok {
			for _, n := range ns {
				changed[n] = true
			}
		}
		for _, p := range ix.procs(f, side) {
			if ix.halt != nil && ix.halt.Load() {
				return
			}
			inEdit := changed[py.Lower(p.Name)]
			if side == "after" && !inEdit {
				continue
			}
			cands := slices.Clone(affected)
			if inEdit {
				for _, m := range impTypeToken.FindIter(p.Text) {
					k := impByRuOf(m.Group(1))
					if ObjNames.Has(k) {
						cands = append(cands, impT{k, m.Group(2)})
					}
				}
			}
			cands = impUniqT(cands)
			exported := map[string]bool{}
			for _, t := range cands {
				for k, x := range ix.methods(t[0], t[1]).All() {
					if x.Export && !impOps.Has(k) {
						exported[k] = true
					}
				}
			}
			calls := false
			for _, w := range impCalled.FindAll(p.Text) {
				lw := py.Lower(w)
				if impOps.Has(lw) || exported[lw] {
					calls = true
					break
				}
			}
			if !calls {
				continue
			}
			lines, seq := p.Lines(), map[string]int{}
			fp := impMust(flow.Proc(f, side, p.Name))
			var hits []impHitSite
			if fp != nil {
				hits = ix.flowHits(flow, fp, f, p, lines, own, exported, cands)
			} else {
				hits = ix.textHits(f, p, lines, own, exported, cands)
			}
			for _, h := range hits {
				op, ok := impOp(py.Lower(h.opname))
				if !ok {
					op = "call"
				}
				this := py.Lower(h.v) == "этотобъект"
				beforeText := ""
				if impWordRe.FullMatch(h.v) != nil {
					beforeText = strings.Join(impLinesTo(lines, h.k), "\n")
				}
				seq[op]++
				site := canon.O("file", f, "line", p.Line+h.k, "proc", p.Name, "side", side, "in_edit", inEdit,
					"var", h.v, "op", op, "text", py.Slice(py.Strip(lines[h.k]), 0, 160), "n", seq[op],
					"tx", impInTx(impLinesTo(lines, h.k)))
				done := map[string]bool{}
				var entries []any
				for _, kd := range h.kinds {
					param := kd.param
					if inEdit || this {
						param = impParam{}
					}
					ts := kd.ts
					if ts == nil {
						ts = []impT{{}}
					}
					for _, t := range ts {
						none := t == impT{}
						if none || op == "delete" {
							var outer []any
							if param.kind != 0 && op != "delete" {
								outer, _ = ix.outer(flow, fp, h.at, f, p, h.v, site, nil, beforeText, op, h.opname,
									h.args, cands, param)
							}
							if none && len(outer) == 0 && (kd.how == "неоднозначно" || inEdit && kd.how == "не определён") {
								if !done["?\x00"+kd.how] {
									out.unknown = append(out.unknown, with(site, "how", kd.how))
									done["?\x00"+kd.how] = true
								}
							} else if op == "delete" && !none && (impSureHow[kd.how] || impObjBinding.Search(kd.bind) != nil) {
								out.unsupported = append(out.unsupported, with(site, "type", impTypeVal(t)))
							}
							entries = append(entries, outer...)
							continue
						}
						dk := t[0] + "\x00" + t[1] + "\x00" + strconv.FormatBool(kd.existing) + "\x00" + param.key()
						if done[dk] {
							continue
						}
						done[dk] = true
						code, data, ok := ix.siteCode(t, h.v, beforeText, op, h.opname, h.args, kd.existing)
						if !ok {
							continue
						}
						var fill any = canon.Obj{}
						if !this {
							if fo, ok := ix.fill(f, p, h.v, beforeText); ok {
								fill = fo
							} else {
								fill = nil
							}
						}
						here := with(site, "type", impTypeVal(t), "how", kd.how, "code", code, "data", data,
							"existing", kd.existing, "fill", fill)
						var outer []any
						denied := false
						if param.kind != 0 {
							outer, denied = ix.outer(flow, fp, h.at, f, p, h.v, site, &impTyped{[]impT{t}, kd.how},
								beforeText, op, h.opname, h.args, cands, param)
						}
						switch {
						case len(outer) > 0:
							entries = append(entries, outer...)
						case !denied:
							entries = append(entries, here)
						}
						if !types.Has(t) {
							types.Set(t, []string{"место записи в изменённой процедуре " + ImpShort(f, nil) + "." + p.Name})
						}
					}
				}
				byCaller := map[string]bool{}
				for _, x := range entries {
					if truthy(get(x, "caller")) {
						byCaller[impTEKey(x)] = true
					}
				}
				for _, x := range entries {
					if truthy(get(x, "caller")) || !byCaller[impTEKey(x)] {
						out.found = append(out.found, x)
						if ix.onSite != nil {
							ix.onSite(x)
						}
					}
				}
			}
		}
	}
}

func impTEKey(x any) string {
	t := impTypeOfSite(x)
	return t[0] + "\x00" + t[1] + "\x00" + strconv.FormatBool(truthy(get(x, "existing")))
}

func impUniqT(ts []impT) []impT {
	seen := map[impT]bool{}
	out := ts[:0:0]
	for _, t := range ts {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// prefetch – поиск запросов (запрос, глоб) горутинами: результат – в кеше Searcher, его берёт find по порядку Python.
func (ix *impIx) prefetch(qs [][2]string) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, impSearchWorkers)
	for _, q := range qs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			ix.search.Search(ix.before, q[0], q[1]) // ошибку отдаст find в своё время
		}()
	}
	wg.Wait()
}

// impSearchWorkers – одновременных запросов поиска (WORKERS xref).
const impSearchWorkers = 8

// findAll – [find(q) для q из qs] (поиск – горутинами, порядок – как у pool.map).
func (ix *impIx) findAll(qs []string, globs []string) [][]impHit {
	var pre [][2]string
	for _, q := range qs {
		for _, g := range globs {
			pre = append(pre, [2]string{q, g})
		}
	}
	ix.prefetch(pre)
	out := make([][]impHit, len(qs))
	for i, q := range qs {
		out[i] = ix.find(q, globs)
	}
	return out
}

// prefetchTexts – тексты модулей горутинами (pool.map(ix.text, order)).
func (ix *impIx) prefetchTexts(paths []string) {
	var wg sync.WaitGroup
	sem := make(chan struct{}, impSearchWorkers)
	for _, p := range paths {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() {
				<-sem
				recover() // ошибку чтения отдаст text в своё время
			}()
			ix.text(p, "before")
		}()
	}
	wg.Wait()
}

// impHitSite – место по разбору или тексту: (строка от начала процедуры, получатель, операция, аргументы, варианты
// объекта, (номер оператора, выражение получателя) | nil).
type impHitSite struct {
	k         int
	v, opname string
	args      string
	kinds     []impKind
	at        *impAt
}

type impAt struct {
	i    int
	recv bsl.Expr
}

var impThisObj = &bsl.N{Key: "этотобъект", Name: "ЭтотОбъект"}

// flowHits – _flow_hits: места по разбору процедуры.
func (ix *impIx) flowHits(flow *ValFlow, fp *ValProc, f string, p *impProc, lines []string, own *impT,
	exported map[string]bool, cands []impT) []impHitSite {
	var out []impHitSite
	params := map[string]int{}
	for i, x := range p.Params {
		params[py.Lower(x)] = i
	}
	for _, c := range flow.Calls(fp) {
		var recv bsl.Expr
		var name string
		switch x := c.Call.Fn.(type) {
		case *bsl.M:
			recv, name = x.X, x.Key
		case *bsl.N:
			if own == nil || !impOps.Has(x.Key) {
				continue
			}
			recv, name = impThisObj, x.Key
		default:
			continue
		}
		k := impCallLine(lines, c.Line-p.Line, name)
		rn, isN := recv.(*bsl.N)
		if !impOps.Has(name) {
			if !exported[name] || isN && (rn.Key == "этотобъект" || rn.Key == "thisobject") {
				continue
			}
			if isN && pyre.Cached(`(?<![\w.])`+pyre.Escape(rn.Name)+impWriteOp, pyre.I).
				Search(strings.Join(impLinesRange(lines, k+1, len(lines)), "\n")) != nil {
				continue
			}
		}
		var v string
		var parts []ValReach
		if isN {
			v = rn.Name
			parts = impMust(flow.Reaching(fp, c.I, rn.Key))
		} else {
			v = bsl.ExprKey(recv)
			parts = []ValReach{{Kind: "expr", Expr: recv, Vals: impMust(flow.Value(fp, c.I, recv, nil, false)),
				Line: c.Line, HasLine: true}}
		}
		at := &impAt{c.I, recv}
		var kinds []impKind
		if len(parts) > 0 && parts[0].Kind == "?" {
			_, isParam := params[py.Lower(v)]
			binds := impObjectBinds(lines, k, v, isParam)
			at = nil
			if len(binds) > 0 {
				kinds = ix.bindKinds(f, p, v, binds, cands, params)
			}
		} else {
			kinds = ix.flowKinds(f, p, v, parts, cands, lines, true, impNeed(flow, fp, c.I, recv))
		}
		if len(kinds) > 0 {
			var as []string
			for _, a := range c.Call.Args {
				if a != nil {
					as = append(as, bsl.ExprKey(a))
				}
			}
			out = append(out, impHitSite{k, v, name, strings.Join(as, ", "), kinds, at})
		}
	}
	return out
}

// bindKinds – варианты по присваиваниям: [(t, how, b, _made(b), None if b else params.get(var))].
func (ix *impIx) bindKinds(f string, p *impProc, v string, binds []string, cands []impT, params map[string]int) []impKind {
	var out []impKind
	for _, x := range ix.typed(f, p, v, binds, cands) {
		k := impKind{ts: x.ts, how: x.how, bind: x.bind, existing: impMade(x.bind)}
		if x.bind == "" {
			if i, ok := params[py.Lower(v)]; ok {
				k.param = impParam{kind: 3, i: i}
			}
		}
		out = append(out, k)
	}
	return out
}

// impCallLine – _call_line: строка вызова name в операторе, который начинается на строке k процедуры.
func impCallLine(lines []string, k int, name string) int {
	re := pyre.Cached(`(?<!\w)`+pyre.Escape(name)+`\s*\(`, pyre.I)
	for j := max(k, 0); j < min(len(lines), k+40); j++ {
		code, _, _ := strings.Cut(lines[j], "//")
		if re.Search(code) != nil {
			return j
		}
		if strings.Contains(code, ";") {
			break
		}
	}
	return k
}

// textHits – _text_hits: места по тексту процедуры, которую разбор ядра не берёт.
func (ix *impIx) textHits(f string, p *impProc, lines []string, own *impT, exported map[string]bool,
	cands []impT) []impHitSite {
	var out []impHitSite
	params := map[string]int{}
	for i, x := range p.Params {
		params[py.Lower(x)] = i
	}
	for k, ln := range lines {
		code, _, _ := strings.Cut(ln, "//")
		type hit struct{ v, opname, args string }
		var hits []hit
		for _, m := range impOpCall.FindIter(code) {
			hits = append(hits, hit{m.Group(1), m.Group(2), m.Group(3)})
		}
		if own != nil && len(hits) == 0 {
			for _, m := range impOwnOp.FindIter(code) {
				if impOps.Has(py.Lower(m.Group(1))) {
					hits = append(hits, hit{"ЭтотОбъект", m.Group(1), m.Group(2)})
				}
			}
		}
		for _, m := range impMethodCall.FindIter(code) {
			l1 := py.Lower(m.Group(1))
			if exported[py.Lower(m.Group(2))] && l1 != "этотобъект" && l1 != "thisobject" &&
				pyre.Cached(`(?<![\w.])`+pyre.Escape(m.Group(1))+impWriteOp, pyre.I).
					Search(strings.Join(impLinesRange(lines, k+1, len(lines)), "\n")) == nil {
				hits = append(hits, hit{m.Group(1), m.Group(2), ""})
			}
		}
		for _, h := range hits {
			var kinds []impKind
			if py.Lower(h.v) == "этотобъект" {
				if own == nil {
					continue
				}
				kinds = []impKind{{ts: []impT{*own}, how: "модуль объекта", existing: true}}
			} else {
				_, isParam := params[py.Lower(h.v)]
				binds := impObjectBinds(lines, k, h.v, isParam)
				if len(binds) == 0 {
					continue
				}
				kinds = ix.bindKinds(f, p, h.v, binds, cands, params)
			}
			out = append(out, impHitSite{k, h.v, h.opname, h.args, kinds, nil})
		}
	}
	return out
}

var impMadeRe = pyre.MustCompile(`\.(?:Создать\w*|Скопировать)\s*\(`, pyre.I)

// impMade – _made: объект присваивания существующий (не СоздатьДокумент / Скопировать).
func impMade(binding string) bool { return impMadeRe.Search(binding) == nil }

// impNeed – _need: свойства и методы получателя-переменной e (Flow.members).
func impNeed(flow *ValFlow, fp *ValProc, i int, e bsl.Expr) []ValMember {
	if n, ok := e.(*bsl.N); ok {
		return flow.Members(fp, i, n.Key)
	}
	return nil
}

// flowKinds – _flow_kinds: объект по значениям получателя → варианты.
func (ix *impIx) flowKinds(f string, p *impProc, v string, parts []ValReach, cands []impT, lines []string, guess bool,
	need []ValMember) []impKind {
	var got []impKind
	exact := map[Typ]bool{}
	for _, x := range parts {
		for _, val := range x.Vals.Items() {
			if val.Tag == "obj" && val.T.Name != "*" {
				exact[val.T] = true
			}
		}
	}
	for _, x := range parts {
		k := 0
		hasK := x.HasLine && x.Line != 0
		if hasK {
			k = x.Line - p.Line
		}
		text := impDefText(lines, k, hasK, x.Kind, v, x.Expr)
		type objKey struct {
			t   Typ
			new bool
		}
		objs := py.NewDict[objKey, string]()
		for _, val := range x.Vals.Items() {
			if val.Tag == "obj" {
				objs.SetDefault(objKey{val.T, val.New == 1}, val.How)
			}
		}
		for ok_, how := range objs.All() {
			t := ok_.t
			var ok []impT
			for _, c := range cands {
				if !impFits(c, []Typ{t}) {
					continue
				}
				if t.Name != "*" || (len(exact) == 0 || exact[Typ{c[0], py.Lower(c[1])}]) && ix.duck(c, need) {
					ok = append(ok, c)
				}
			}
			kd := impKind{bind: text, existing: !ok_.new}
			switch {
			case t.Name == "*":
				kd.how = impAny
			case len(ok) > 0:
				kd.how = how
			default:
				kd.how = "другой объект"
			}
			if len(ok) > 0 {
				kd.ts = ok
			}
			got = append(got, kd)
		}
		if !guess || x.Kind == "init" {
			continue
		}
		for _, val := range x.Vals.Items() {
			if val.Tag == "param" {
				tt := ix.typeOf(f, p, v, "", cands)
				got = append(got, impKind{ts: tt.ts, how: tt.how, bind: "", existing: true,
					param: impParam{kind: 1, i: val.N, chk: val.Chk}})
			}
		}
		if x.Vals.Has(ValPV) {
			tt := ix.typeOf(f, p, v, text, cands)
			got = append(got, impKind{ts: tt.ts, how: tt.how, bind: text, existing: impMade(text), param: impParam{kind: 2}})
		} else if x.Vals.Has(ValUnknown) && impNotObject.Search(text) == nil {
			tt := ix.typeOf(f, p, v, text, cands)
			got = append(got, impKind{ts: tt.ts, how: tt.how, bind: text, existing: impMade(text)})
		}
	}
	return impSure(got)
}

// duck – _duck: объект c может быть значением, у которого процедура берёт свойства и методы need.
func (ix *impIx) duck(c impT, need []ValMember) bool {
	own := map[string]bool{}
	if m := ix.meta(c[0], c[1]); m != nil {
		if m.Attrs != nil {
			for _, n := range m.Attrs.Keys() {
				own[py.Lower(n)] = true
			}
		}
		if m.TS != nil {
			for _, n := range m.TS.Keys() {
				own[py.Lower(n)] = true
			}
		}
	}
	meth := ix.methods(c[0], c[1])
	for _, x := range need {
		if own[x.Key] || meth.Has(x.Key) || impStd[x.Key] || ValObjPlatform[x.Key] {
			continue
		}
		if hits, ok := ix.named(c[0], x.Name); ok && !hits[py.Lower(c[1])] {
			return false
		}
	}
	return true
}

// named – _named: объекты вида kind, в XML которых есть элемент name → {имя в нижнем регистре}; ok=false – None.
func (ix *impIx) named(kind, name string) (map[string]bool, bool) {
	d, _ := source.TypeDirs.Get(kind)
	out := map[string]bool{}
	for _, g := range []string{"cf/" + d + "/*.xml", "cfe/*/" + d + "/*.xml"} {
		ms, total := impMust2(ix.search.Search(ix.before, "<Name>"+name+"</Name>", g))
		if total > len(ms) {
			return nil, false
		}
		for _, m := range ms {
			fp := gets(m, "file_path")
			if i := strings.LastIndexByte(fp, '/'); i >= 0 {
				fp = fp[i+1:]
			}
			out[py.Lower(strings.TrimSuffix(fp, ".xml"))] = true
		}
	}
	return out, len(out) > 0
}

var impEachIn = pyre.MustCompile(`(?<![\w.])(?:Из|In)\s+(.+?)\s+(?:Цикл|Do)(?!\w)`, pyre.I|pyre.S)

// impDefText – _def_text: текст определения в исходнике (правая часть присваивания, коллекция цикла) или выражение.
func impDefText(lines []string, k int, hasK bool, kind, v string, expr bsl.Expr) string {
	if hasK && k >= 0 && k < len(lines) && (kind == "set" || kind == "each") {
		src := strings.Join(impLinesRange(lines, k, k+40), "\n")
		var m *pyre.Match
		if kind == "set" {
			m = pyre.Cached(`(?<![\w.])`+pyre.Escape(v)+`\s*=\s*([^;]+);`, pyre.I).Search(src)
		} else {
			m = impEachIn.Search(src)
		}
		if m != nil {
			return py.Strip(m.Group(1))
		}
	}
	if expr == nil {
		return ""
	}
	return bsl.ExprKey(expr)
}

// outer – _outer: место, объект которого ставит вызывающий.
func (ix *impIx) outer(flow *ValFlow, fp *ValProc, at *impAt, f string, p *impProc, v string, site canon.Obj,
	known *impTyped, beforeText, op, opname, args string, cands []impT, param impParam) ([]any, bool) {
	if at != nil {
		return ix.byCallers(flow, f, p, fp, at, v, site, known, beforeText, op, opname, args, cands, param)
	}
	return ix.fromCallers(f, p, v, site, known, beforeText, op, opname, args, cands)
}

type impUpObj struct {
	t        Typ
	existing bool
	how      string
}

func impUpLess(a, b impUpObj) int {
	if a.t != b.t {
		if typLess(a.t, b.t) {
			return -1
		}
		return 1
	}
	if a.existing != b.existing {
		if !a.existing {
			return -1
		}
		return 1
	}
	return strings.Compare(a.how, b.how)
}

// impMergeCode – {**code, **inner, "load": ..., "props": {**code.props, **inner.props}, "calls": code.calls+inner.calls}.
func impMergeCode(code, inner canon.Obj) canon.Obj {
	out := slices.Clone(code)
	for _, kv := range inner {
		out = set(out, kv.K, kv.V)
	}
	load := get(code, "load")
	if il := get(inner, "load"); il != nil {
		load = il
	}
	props := slices.Clone(get(code, "props").(canon.Obj))
	for _, kv := range get(inner, "props").(canon.Obj) {
		props = set(props, kv.K, kv.V)
	}
	calls := append(slices.Clone(list(get(code, "calls"))), list(get(inner, "calls"))...)
	if calls == nil {
		calls = []any{}
	}
	out = set(out, "load", load)
	out = set(out, "props", props)
	return set(out, "calls", calls)
}

func impMergeObj(a, b canon.Obj) canon.Obj {
	out := slices.Clone(a)
	if out == nil {
		out = canon.Obj{}
	}
	for _, kv := range b {
		out = set(out, kv.K, kv.V)
	}
	return out
}

// byCallers – _by_callers: объект места – от вызывающих по потоку значений.
func (ix *impIx) byCallers(flow *ValFlow, f string, p *impProc, fp *ValProc, at *impAt, v string, site canon.Obj,
	known *impTyped, beforeText, op, opname, args string, cands []impT, param impParam) ([]any, bool) {
	var out []any
	denied := false
	need := impNeed(flow, fp, at.i, at.recv)
	for _, u := range ix.callers(f, p.Name) {
		cp := impEnclosing(ix.procs(u.File, "before"), u.Line)
		if cp == nil {
			continue
		}
		cfp := impMust(flow.Proc(u.File, "before", u.Proc))
		if cfp == nil {
			continue
		}
		ci, call, ok := flow.CallAt(cfp, u.Line, p.Name)
		if !ok {
			continue
		}
		line, clines := cfp.Stmts[ci].S.Line(), cp.Lines()
		var arg string
		var parts []ValReach
		var used []ValMember
		if param.kind == 2 {
			cargs := impMust(flow.Args(cfp, ci, call))
			parts = []ValReach{{Kind: "expr", Expr: at.recv, Vals: impMust(flow.Value(fp, at.i, at.recv, cargs, true))}}
			used = need
		} else {
			var a bsl.Expr
			if param.i < len(call.Args) {
				a = call.Args[param.i]
			}
			an, isN := a.(*bsl.N)
			if a == nil || isN && (an.Key == "этотобъект" || an.Key == "thisobject") {
				continue
			}
			if isN {
				arg = an.Name
				parts = impMust(flow.Reaching(cfp, ci, an.Key))
			} else {
				parts = []ValReach{{Kind: "expr", Expr: a, Vals: impMust(flow.Value(cfp, ci, a, nil, false)),
					Line: line, HasLine: true}}
			}
			for j := range parts {
				parts[j].Vals = flow.Checked(parts[j].Vals, param.chk)
			}
			used = impMembersUnion(need, impNeed(flow, cfp, ci, a))
		}
		var kinds []impKind
		if arg != "" && len(parts) > 0 && parts[0].Kind == "?" {
			cps := map[string]bool{}
			for _, x := range cp.Params {
				cps[py.Lower(x)] = true
			}
			binds := impObjectBinds(clines, line-cp.Line, arg, cps[py.Lower(arg)])
			for _, x := range ix.typed(u.File, cp, arg, binds, cands) {
				kinds = append(kinds, impKind{ts: x.ts, how: x.how, bind: x.bind, existing: impMade(x.bind)})
			}
		} else {
			av := arg
			if av == "" {
				av = v
			}
			kinds = ix.flowKinds(u.File, cp, av, parts, cands, clines, param.kind != 2, used)
			var ups []impKind
			for _, x := range kinds {
				if x.param.kind == 1 {
					ups = append(ups, x)
				}
			}
			all := true // все вызовы, как у Python: память ValFlow – от порядка запросов
			var got []map[impUpObj]bool
			for _, x := range ups {
				g, ok := ix.upObjs(flow, u.File, cp, x.param, impDepth, nil)
				all = all && ok
				got = append(got, g)
			}
			if len(ups) > 0 && all {
				var rest []impKind
				for _, x := range kinds {
					if x.param.kind != 1 {
						rest = append(rest, x)
					}
				}
				un := map[impUpObj]bool{}
				for _, g := range got {
					for x := range g {
						un[x] = true
					}
				}
				objs := make([]impUpObj, 0, len(un))
				for x := range un {
					objs = append(objs, x)
				}
				slices.SortFunc(objs, impUpLess)
				kinds = rest
				for _, o := range objs {
					var ok []impT
					for _, c := range cands {
						if impFits(c, []Typ{o.t}) {
							ok = append(ok, c)
						}
					}
					kd := impKind{existing: o.existing}
					if len(ok) > 0 {
						kd.ts, kd.how = ok, o.how
					} else {
						kd.how = "другой объект"
					}
					kinds = append(kinds, kd)
				}
				someT := false
				for _, x := range kinds {
					someT = someT || x.ts != nil
				}
				if len(rest) == 0 && !someT {
					denied = denied || known != nil
					continue
				}
			}
		}
		if len(kinds) == 0 {
			continue
		}
		sure := false
		for _, x := range kinds {
			sure = sure || impSureHow[x.how]
		}
		var mine bool
		if param.kind == 2 {
			mine = sure || known == nil
		} else {
			mine = known == nil || impWeak[known.how] && sure
		}
		denied = denied || known != nil && mine
		if !mine {
			for j := range kinds {
				kinds[j].ts, kinds[j].how = known.ts, known.how
			}
		}
		before := ""
		if arg != "" {
			before = strings.Join(impLinesTo(clines, line-cp.Line), "\n")
		}
		out = append(out, ix.callerSites(kinds, f, p, v, u, cp, arg, before, site, beforeText, op, opname, args, mine)...)
	}
	return out, denied
}

// callerSites – места по вызову: контекст вызывающего и места, тип – варианта.
func (ix *impIx) callerSites(kinds []impKind, f string, p *impProc, v string, u impCaller, cp *impProc, arg, before string,
	site canon.Obj, beforeText, op, opname, args string, mine bool) []any {
	var out []any
	done := map[string]bool{}
	for _, kd := range kinds {
		for _, t := range kd.ts {
			dk := t[0] + "\x00" + t[1] + "\x00" + strconv.FormatBool(kd.existing)
			if done[dk] {
				continue
			}
			icode, idata, ok := ix.siteCode(t, v, beforeText, op, opname, args, kd.existing)
			if !ok {
				continue
			}
			done[dk] = true
			code, data := ix.context(t, arg, before, op, args)
			code = impMergeCode(code, icode)
			outerF, ok1 := ix.fill(u.File, cp, arg, before)
			ownF, ok2 := ix.fill(f, p, v, beforeText)
			var fill any
			if ok1 && ok2 {
				fill = impMergeObj(outerF, ownF)
			}
			how := kd.how
			if mine {
				how += " по вызывающему"
			}
			out = append(out, with(site, "type", impTypeVal(t), "how", how, "code", code, "data", impMergeObj(data, idata),
				"existing", kd.existing, "fill", fill, "caller", ImpShort(u.File, u.Line)+" ("+u.Proc+")",
				"via", []any{u.File, u.Proc, u.Line}))
		}
	}
	return out
}

func impMembersUnion(a, b []ValMember) []ValMember {
	seen := map[ValMember]bool{}
	var out []ValMember
	for _, x := range append(slices.Clone(a), b...) {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(x, y ValMember) int {
		if c := strings.Compare(x.Key, y.Key); c != 0 {
			return c
		}
		return strings.Compare(x.Name, y.Name)
	})
	return out
}

// upObjs – _up_objs: объекты, которые параметр (номер, проверки) процедуры p модуля f получает от вызывающих;
// ok=false – None.
func (ix *impIx) upObjs(flow *ValFlow, f string, p *impProc, param impParam, depth int, seen map[string]bool) (map[impUpObj]bool, bool) {
	key := f + "\x00" + py.Lower(p.Name) + "\x00" + strconv.Itoa(param.i)
	if seen[key] {
		return map[impUpObj]bool{}, true
	}
	var calls []impCaller
	if depth > 0 {
		calls = ix.callers(f, p.Name)
	}
	if len(calls) == 0 {
		return nil, false
	}
	out := map[impUpObj]bool{}
	for _, u := range calls {
		cp := impEnclosing(ix.procs(u.File, "before"), u.Line)
		var cfp *ValProc
		if cp != nil {
			cfp = impMust(flow.Proc(u.File, "before", u.Proc))
		}
		if cfp == nil {
			return nil, false
		}
		ci, call, ok := flow.CallAt(cfp, u.Line, p.Name)
		if !ok {
			return nil, false
		}
		var a bsl.Expr
		if param.i < len(call.Args) {
			a = call.Args[param.i]
		}
		if a == nil {
			continue
		}
		var parts []ValReach
		if n, isN := a.(*bsl.N); isN {
			parts = impMust(flow.Reaching(cfp, ci, n.Key))
		} else {
			parts = []ValReach{{Kind: "expr", Expr: a, Vals: impMust(flow.Value(cfp, ci, a, nil, false))}}
		}
		if len(parts) == 0 || parts[0].Kind == "?" {
			return nil, false
		}
		for _, x := range parts {
			for _, val := range flow.Checked(x.Vals, param.chk).Items() {
				if val == ValUnknown || val == ValPV || val.Key() == ValUnknown.Key() || val.Key() == ValPV.Key() ||
					val.Tag == "obj" && val.T.Name == "*" {
					return nil, false
				}
				switch val.Tag {
				case "obj":
					out[impUpObj{val.T, val.New != 1, val.How}] = true
				case "param":
					s2 := map[string]bool{key: true}
					for k := range seen {
						s2[k] = true
					}
					up, ok := ix.upObjs(flow, u.File, cp, impParam{kind: 1, i: val.N, chk: val.Chk}, depth-1, s2)
					if !ok {
						return nil, false
					}
					for x := range up {
						out[x] = true
					}
				}
			}
		}
	}
	return out, true
}

// siteCode – _site_code: контекст места объекта t → (code, данные); ok=false – метод с этим именем не у объекта t.
func (ix *impIx) siteCode(t impT, v, beforeText, op, opname, args string, existing bool) (canon.Obj, canon.Obj, bool) {
	code, data := ix.context(t, v, beforeText, op, args)
	if op == "call" {
		meth, ok := ix.methods(t[0], t[1]).Get(py.Lower(opname))
		if !ok {
			return nil, nil, false
		}
		code = set(code, "calls", append(slices.Clone(list(get(code, "calls"))), meth.Name))
	} else if existing && t[0] == "Document" && ix.meta(t[0], t[1]) != nil && ix.meta(t[0], t[1]).Posting {
		if impPostedIn(beforeText, t) {
			code = append(code, canon.KV{K: "posted", V: true})
		} else if op == "mark" {
			code = append(code, canon.KV{K: "posted", V: "both"})
		}
	}
	return code, data, true
}

var impWhereAll = pyre.MustCompile(`(?<![\w.])(?:ГДЕ|WHERE)(?!\w)(.*)`, pyre.I|pyre.S)

// impPostedIn – _posted: запрос в тексте до места выбирает документ t с отбором проведённых.
func impPostedIn(text string, t impT) bool {
	q := impQueryLine.Sub(" ", text, 0)
	for _, m := range pyre.Cached(`(?<![\w.])(?:Документ|Document)\.`+pyre.Escape(t[1])+`(?:\s+(?:КАК|AS)\s+(\w+))?(?!\w)`,
		pyre.I).FindIter(q) {
		rest := q[m.End(0):]
		if i := strings.IndexAny(rest, `;"`); i >= 0 {
			rest = rest[:i]
		}
		w := ""
		if where := impWhereAll.Search(rest); where != nil {
			w = where.Group(1)
		}
		alias := m.Group(1)
		if alias == "" {
			alias = t[1]
		}
		for _, x := range pyre.Cached(`(?<![\w.])(НЕ\s+|NOT\s+)?(?:`+pyre.Escape(alias)+`\.)?(?:Проведен|Posted)(?!\w)`+
			`(?:\s*=\s*([&\w]+))?`, pyre.I).FindIter(w) {
			v := x.Group(2)
			if v == "" {
				v = "истина"
			}
			lv := py.Lower(v)
			if x.Group(1) == "" && (lv == "истина" || lv == "true") {
				return true
			}
		}
	}
	return false
}

var impWordFull = pyre.MustCompile(`\w+`, 0)

// fromCallers – _from_callers: место пишет объект-параметр процедуры: контекст ставит вызывающий.
func (ix *impIx) fromCallers(f string, p *impProc, v string, site canon.Obj, known *impTyped, beforeText, op, opname,
	args string, cands []impT) ([]any, bool) {
	idx := -1
	for i, x := range p.Params {
		if py.Lower(x) == py.Lower(v) {
			idx = i
			break
		}
	}
	var out []any
	denied := false
	if idx < 0 {
		return out, denied
	}
	for _, u := range ix.callers(f, p.Name) {
		cp := impEnclosing(ix.procs(u.File, "before"), u.Line)
		if cp == nil {
			continue
		}
		lines := cp.Lines()
		k := u.Line - cp.Line
		got, ok := impCallArgs(strings.Join(impLinesRange(lines, k, k+12), "\n"), p.Name)
		arg := ""
		if ok && len(got) > 0 && idx < len(got) {
			arg = got[idx]
		}
		la := py.Lower(arg)
		if impWordFull.FullMatch(arg) == nil || la == "этотобъект" || la == "thisobject" {
			continue
		}
		before := strings.Join(impLinesTo(lines, k), "\n")
		binds := impObjectBinds(lines, k, arg, true)
		if len(binds) == 0 {
			continue
		}
		kinds := ix.typed(u.File, cp, arg, binds, cands)
		sure := false
		for _, x := range kinds {
			sure = sure || impSureHow[x.how]
		}
		mine := known == nil || impWeak[known.how] && sure
		denied = denied || known != nil && mine
		if !mine {
			kinds = nil
			for _, b := range binds {
				kinds = append(kinds, impTypedBind{known.ts, known.how, b})
			}
		}
		var ks []impKind
		for _, x := range kinds {
			ks = append(ks, impKind{ts: x.ts, how: x.how, bind: x.bind, existing: impMadeRe.Search(x.bind) == nil})
		}
		out = append(out, ix.callerSites(ks, f, p, v, u, cp, arg, before, site, beforeText, op, opname, args, mine)...)
	}
	return out, denied
}

// impTypedBind – (тип, как, присваивание) _typed.
type impTypedBind struct {
	ts   []impT
	how  string
	bind string
}

// typed – _typed: тип объекта каждого присваивания переменной.
func (ix *impIx) typed(path string, proc *impProc, v string, binds []string, cands []impT) []impTypedBind {
	got := make([]impKind, 0, len(binds))
	for _, b := range binds {
		t := ix.typeOf(path, proc, v, b, cands)
		got = append(got, impKind{ts: t.ts, how: t.how, bind: b})
	}
	got = impSure(got)
	out := make([]impTypedBind, len(got))
	for i, x := range got {
		out[i] = impTypedBind{x.ts, x.how, x.bind}
	}
	return out
}

// impSure – _sure: угаданный тип (WEAK) – только из выведенных (SURE) присваиваний той же переменной.
func impSure(got []impKind) []impKind {
	var sure [][]impT
	for _, x := range got {
		if impSureHow[x.how] {
			sure = append(sure, x.ts)
		}
	}
	if len(sure) == 0 {
		return got
	}
	allowed := map[impT]bool{}
	for _, ts := range sure {
		for _, y := range ts {
			allowed[y] = true
		}
	}
	out := make([]impKind, 0, len(got))
	for _, x := range got {
		if impWeak[x.how] {
			var ts []impT
			for _, y := range x.ts {
				if allowed[y] {
					ts = append(ts, y)
				}
			}
			if len(ts) > 0 {
				x.ts = ts
			} else {
				x.ts, x.how = nil, "другой объект"
			}
		}
		out = append(out, x)
	}
	return out
}

// impObjectBinds – _object_binds: чем может быть объект переменной v на строке k процедуры → [правая часть]; ""
// – значение пришло извне.
func impObjectBinds(lines []string, k int, v string, incoming bool) []string {
	got, sure := impBinds(lines, k, v)
	seen := map[string]bool{}
	var binds []string
	for _, b := range got {
		if seen[b] {
			continue
		}
		seen[b] = true
		if impNoValue.FullMatch(b) == nil {
			binds = append(binds, b)
		}
	}
	var objs []string
	for _, b := range binds {
		if impNotObject.Search(b) == nil {
			objs = append(objs, b)
		}
	}
	if len(binds) > 0 && len(objs) == 0 {
		return nil
	}
	if !sure && incoming || len(got) > 0 && len(binds) == 0 {
		objs = append(objs, "")
	}
	return objs
}

type impBranchAt [2]int

func impPrefix(path, q []impBranchAt) bool {
	return len(path) >= len(q) && slices.Equal(path[:len(q)], q)
}

// impBinds – _binds: присваивания переменной v, которые доходят до строки k → ([правая часть] от ближнего,
// перекрыта ли прежняя величина на всех путях).
func impBinds(lines []string, k int, v string) ([]string, bool) {
	recs, here := impAssigns(lines, k, v)
	var out []string
	var kill [][]impBranchAt
	for i := len(recs) - 1; i >= 0; i-- {
		r := recs[i]
		skip := false
		for _, q := range kill {
			if impPrefix(r.path, q) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		out = append(out, r.rhs)
		if impPrefix(here, r.path) {
			return out, true
		}
		kill = append(kill, r.path)
	}
	return out, false
}

type impAssign struct {
	path []impBranchAt
	rhs  string
}

var (
	impRHS    = pyre.MustCompile(`\s*([^;]+);`, 0)
	impQuoted = pyre.MustCompile(`"[^"]*(?:"|$)`, 0)
)

// impNoK – k=None у _assigns: во всей процедуре.
const impNoK = math.MinInt

// impAssigns – _assigns: присваивания переменной v до строки k процедуры (impNoK – None: во всей) → ([(ветка,
// правая часть)], ветка строки k).
func impAssigns(lines []string, k int, v string) ([]impAssign, []impBranchAt) {
	tok := pyre.Cached(`(?<![\w.])(?:`+impBranch+`(?!\w)|(`+pyre.Escape(v)+`)\s*=)`, pyre.I)
	type blk struct {
		kind  string
		n, br int
	}
	var stack []*blk
	var recs []impAssign
	n := 0
	if k == impNoK {
		k = len(lines)
	}
	upto, kk := impLinesTo(lines, k), k
	cur := func() []impBranchAt {
		out := make([]impBranchAt, len(stack))
		for i, b := range stack {
			out[i] = impBranchAt{b.n, b.br}
		}
		return out
	}
	for i, ln := range upto {
		s := impNoComment(ln)
		if strings.HasPrefix(py.LStrip(s), "|") {
			continue
		}
		// строки в кавычках – пробелами той же длины в байтах: позиции совпадений – те же, что в ln
		s, _ = impQuoted.SubFunc(s, func(m *pyre.Match) string { return strings.Repeat(" ", len(m.Group(0))) }, 0)
		for _, m := range tok.FindIter(s) {
			if _, ok := m.GroupOK(2); ok {
				rest := append([]string{ln[m.End(0):]}, impLinesRange(lines, i+1, kk)...)
				rhs := impRHS.Match(strings.Join(rest, "\n"))
				if rhs != nil && impStatement.Search(s[:m.Start(0)]) != nil {
					recs = append(recs, impAssign{cur(), rhs.Group(1)})
				}
				continue
			}
			w := py.Lower(m.Group(1))
			if o, ok := impOpens[w]; ok {
				n++
				stack = append(stack, &blk{o, n, 0})
			} else if x, ok := impNexts[w]; ok && len(stack) > 0 && stack[len(stack)-1].kind == x {
				stack[len(stack)-1].br++
			} else if x, ok := impCloses[w]; ok && len(stack) > 0 && stack[len(stack)-1].kind == x {
				stack = stack[:len(stack)-1]
			}
		}
	}
	return recs, cur()
}

var (
	impBeginTx = pyre.MustCompile(`(?<![\w.])(?:НачатьТранзакцию|BeginTransaction)\s*\(`, pyre.I)
	impEndTx   = pyre.MustCompile(`(?<![\w.])(?:ЗафиксироватьТранзакцию|ОтменитьТранзакцию|CommitTransaction|`+
		`RollbackTransaction)\s*\(`, pyre.I)
)

// impInTx – _in_tx: место внутри транзакции процедуры.
func impInTx(lines []string) bool {
	tx := false
	for _, ln := range lines {
		code, _, _ := strings.Cut(ln, "//")
		if impBeginTx.Search(code) != nil {
			tx = true
		} else if impEndTx.Search(code) != nil {
			tx = false
		}
	}
	return tx
}

// impNoComment – _nocomment: строка кода без комментария (// вне строки в кавычках).
func impNoComment(ln string) string {
	q := false
	for i := 0; i < len(ln); i++ {
		switch {
		case ln[i] == '"':
			q = !q
		case ln[i] == '/' && !q && strings.HasPrefix(ln[i:], "//"):
			return ln[:i]
		}
	}
	return ln
}
