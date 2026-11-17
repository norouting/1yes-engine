// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/extform.py
//
// Форма, заимствованная расширением, – как её собирает платформа.
//
// Выгрузка расширения хранит заимствованную форму двумя деревьями: своё (форма, как её видит разработчик расширения) и
// снимок формы конфигурации на момент заимствования (BaseForm). В обоих только то, что расширение заимствовало:
// реквизиты, команды и параметры формы конфигурации туда не попадают, у элементов нет путей к данным и команд
// (DataPath, CommandName), события элементов – только свои, с callType («перед», «после», «вместо»). Платформа при
// подключении расширения берёт текущую форму конфигурации и применяет к ней разницу «своё дерево – снимок»: изменённые
// свойства формы и элементов, новые элементы, реквизиты, команды и параметры, перенесённые элементы, свои обработчики
// событий, условное оформление. Чего расширение не меняло, остаётся как в конфигурации сейчас – в том числе то, что в
// конфигурации поменяли или добавили после заимствования. Расширения применяются по порядку, каждое – к результату
// предыдущих.
package extform

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/py/etree"
	"github.com/1yes-pro/engine/internal/pyre"
)

const F = "{http://v8.1c.ru/8.3/xcf/logform}"

// service – служебные элементы элемента формы (не в его ChildItems): у нового элемента – вместе с ним, у
// заимствованного – свои.
var service = map[string]bool{"ContextMenu": true, "ExtendedTooltip": true, "AutoCommandBar": true,
	"SearchStringAddition": true, "ViewStatusAddition": true, "SearchControlAddition": true}

// sections – разделы корня формы – не свойства формы: их применяют отдельно.
var sections = map[string]bool{"AutoCommandBar": true, "ChildItems": true, "Events": true, "Attributes": true,
	"Commands": true, "Parameters": true, "CommandInterface": true, "BaseForm": true}

// tag – _tag: el.tag.split("}")[1]; тег без пространства имён – IndexError.
func tag(el *etree.Element) string {
	l, ok := etree.Local(el.Tag)
	if !ok {
		py.Throw("IndexError", "list index out of range")
	}
	return l
}

// name – el.get("name"): значение и есть ли атрибут (None – нет).
func name(el *etree.Element) (string, bool) { return el.Get("name") }

// canonKey – canon: содержимое элемента XML без пробелов разметки – сравнивать свойство расширения со снимком (тег,
// атрибуты по имени, текст без пробелов по краям, дети; хвост – нет). Ключ – строка, однозначная для кортежа canon.
func canonKey(el *etree.Element) string {
	var b strings.Builder
	canonTo(&b, el)
	return b.String()
}

func canonTo(b *strings.Builder, el *etree.Element) {
	field := func(s string) {
		b.WriteString(strconv.Itoa(len(s)))
		b.WriteByte(':')
		b.WriteString(s)
	}
	field(el.Tag)
	attrs := slices.Clone(el.Attrib)
	sort.Slice(attrs, func(i, j int) bool { return attrs[i].Name < attrs[j].Name })
	b.WriteString(strconv.Itoa(len(attrs)))
	b.WriteByte(';')
	for _, a := range attrs {
		field(a.Name)
		field(a.Value)
	}
	field(py.Strip(el.Text))
	b.WriteString(strconv.Itoa(len(el.Children)))
	b.WriteByte(';')
	for _, c := range el.Children {
		canonTo(b, c)
	}
}

// clone – copy.deepcopy(el).
func clone(el *etree.Element) *etree.Element {
	c := &etree.Element{Tag: el.Tag, Attrib: slices.Clone(el.Attrib), Text: el.Text, Tail: el.Tail}
	if len(el.Children) > 0 {
		c.Children = make([]*etree.Element, len(el.Children))
		for i, k := range el.Children {
			c.Children[i] = clone(k)
		}
	}
	return c
}

// index – list(el).index(c): по тождеству; нет – ValueError.
func index(el, c *etree.Element) int {
	if i := slices.Index(el.Children, c); i >= 0 {
		return i
	}
	py.Throw("ValueError", "list.index(x): x not in list")
	return -1
}

// prop – свойство элемента: тег и узел (порядок – как в dict Python).
type prop struct {
	tag string
	el  *etree.Element
}

// props – _props: свойства элемента формы (или самой формы): тег → узел; без детей, событий, служебных элементов.
func props(el *etree.Element) []prop {
	root := false
	if t := tag(el); t == "Form" || t == "BaseForm" {
		root = true
	}
	var out []prop
	for _, c := range el.Children {
		t := tag(c)
		if service[t] || t == "ChildItems" || t == "Events" || root && sections[t] {
			continue
		}
		if i := slices.IndexFunc(out, func(p prop) bool { return p.tag == t }); i >= 0 {
			out[i].el = c // у dict – последний, на месте первого
			continue
		}
		out = append(out, prop{t, c})
	}
	return out
}

func propGet(ps []prop, t string) *etree.Element {
	for _, p := range ps {
		if p.tag == t {
			return p.el
		}
	}
	return nil
}

// replaceProps – _replace_props: свойства, которые расширение изменило (своё ≠ снимок), – в узел итоговой формы:
// заменить, добавить, убрать.
func replaceProps(target, extEl, snapEl *etree.Element) {
	pe, ps, pt := props(extEl), props(snapEl), props(target)
	seen := map[string]bool{}
	var tags []string
	for _, l := range [][]prop{pe, ps} {
		for _, p := range l {
			if !seen[p.tag] {
				seen[p.tag] = true
				tags = append(tags, p.tag)
			}
		}
	}
	sort.Strings(tags)
	for _, t := range tags {
		a, b := propGet(pe, t), propGet(ps, t)
		if (a == nil) == (b == nil) && (a == nil || canonKey(a) == canonKey(b)) {
			continue
		}
		old := propGet(pt, t)
		if a == nil {
			if old != nil {
				target.Remove(old)
			}
			continue
		}
		n := clone(a)
		if old != nil {
			target.Children[index(target, old)] = n
		} else {
			target.Insert(propAt(target), n)
		}
	}
}

// propAt – _prop_at: куда вставить новое свойство – перед первым ребёнком-разделом (события, дети, служебные) – или в
// конец.
func propAt(el *etree.Element) int {
	for i, c := range el.Children {
		if t := tag(c); service[t] || t == "ChildItems" || t == "Events" || sections[t] {
			return i
		}
	}
	return len(el.Children)
}

// section – _section: раздел корня формы (Attributes, Commands, Parameters, Events) – есть или новый (перед первым
// из before).
func section(root *etree.Element, t string, before ...string) *etree.Element {
	el := root.Find(F + t)
	if el == nil {
		el = &etree.Element{Tag: F + t}
		at := len(root.Children)
		for i, c := range root.Children {
			if slices.Contains(before, tag(c)) {
				at = i
				break
			}
		}
		root.Insert(at, el)
	}
	return el
}

// addEvents – _add_events: свои обработчики событий расширения (их нет в снимке) – к событиям узла итоговой формы: с
// callType – рядом с обработчиком конфигурации, без него (новый обработчик) – вместо обработчика того же события без
// callType.
func addEvents(target, extEl, snapEl *etree.Element) {
	evs := extEl.Find(F + "Events")
	if evs == nil {
		return
	}
	had := map[string]bool{}
	if snapEl != nil {
		for _, e := range snapEl.FindAll(F + "Events/" + F + "Event") {
			had[canonKey(e)] = true
		}
	}
	var mine []*etree.Element
	for _, e := range evs.Children {
		if tag(e) == "Event" && !had[canonKey(e)] {
			mine = append(mine, e)
		}
	}
	if len(mine) == 0 {
		return
	}
	box := target.Find(F + "Events")
	if box == nil {
		box = &etree.Element{Tag: F + "Events"}
		target.Insert(propAt(target), box)
	}
	for _, e := range mine {
		if ct, _ := e.Get("callType"); ct == "" {
			en, eok := name(e)
			var drop []*etree.Element
			for _, o := range box.Children {
				on, ook := name(o)
				if oct, _ := o.Get("callType"); on == en && ook == eok && oct == "" {
					drop = append(drop, o)
				}
			}
			for _, o := range drop {
				box.Remove(o)
			}
		}
		box.Children = append(box.Children, clone(e))
	}
}

// first – _first: первый узел не nil.
func first(els ...*etree.Element) *etree.Element {
	for _, e := range els {
		if e != nil {
			return e
		}
	}
	return nil
}

// byName – _by_name: {имя: узел} детей box с тегом t и непустым именем (порядок – первого появления, узел –
// последний).
func byName(box *etree.Element, t string) *py.Dict[string, *etree.Element] {
	out := py.NewDict[string, *etree.Element]()
	if box == nil {
		return out
	}
	for _, c := range box.Children {
		if tag(c) == t {
			if n, _ := name(c); n != "" {
				out.Set(n, c)
			}
		}
	}
	return out
}

// apply – _apply: разница «форма расширения – снимок» → итоговая форма root (меняется на месте). Без снимка (snap nil,
// старый формат выгрузки) – только добавленное: свои реквизиты, команды, параметры, элементы, условное оформление и
// обработчики событий; свойства формы и элементов – как в root.
func apply(root, ext, snap *etree.Element) {
	// свойства формы
	if snap != nil {
		replaceProps(root, ext, snap)
	}
	// события формы
	addEvents(root, ext, snap)
	// реквизиты: свои расширения – после реквизитов конфигурации; условное оформление – свои строки в конец
	eattrs := ext.Find(F + "Attributes")
	var sattrs *etree.Element
	if snap != nil {
		sattrs = snap.Find(F + "Attributes")
	}
	have := byName(root.Find(F+"Attributes"), "Attribute")
	snapped := byName(sattrs, "Attribute")
	var added []*etree.Element
	for n, a := range byName(eattrs, "Attribute").All() {
		if !have.Has(n) && !snapped.Has(n) {
			added = append(added, a)
		}
	}
	if len(added) > 0 {
		box := section(root, "Attributes", "Commands", "Parameters", "CommandInterface", "BaseForm")
		at := len(box.Children)
		for i, c := range box.Children {
			if tag(c) == "ConditionalAppearance" {
				at = i
				break
			}
		}
		for _, a := range added {
			box.Insert(at, clone(a))
			at++
		}
	}
	var eca, sca *etree.Element
	if eattrs != nil {
		eca = eattrs.Find(F + "ConditionalAppearance")
	}
	if sattrs != nil {
		sca = sattrs.Find(F + "ConditionalAppearance")
	}
	if snap == nil {
		if rca := root.Find(F + "Attributes/" + F + "ConditionalAppearance"); rca != nil {
			sca = rca
		}
	}
	if eca != nil && (sca == nil || canonKey(eca) != canonKey(sca)) {
		had := map[string]bool{}
		if sca != nil {
			for _, x := range sca.Children {
				had[canonKey(x)] = true
			}
		}
		var mine []*etree.Element
		for _, x := range eca.Children {
			if !had[canonKey(x)] {
				mine = append(mine, x)
			}
		}
		if len(mine) > 0 {
			box := section(root, "Attributes", "Commands", "Parameters", "CommandInterface", "BaseForm")
			ca := box.Find(F + "ConditionalAppearance")
			if ca == nil {
				ca = etree.SubElement(box, F+"ConditionalAppearance")
			}
			for _, x := range mine {
				ca.Children = append(ca.Children, clone(x))
			}
		}
	}
	// команды: новые – целиком; у заимствованной – изменённые свойства и действия с callType
	ecmds := byName(ext.Find(F+"Commands"), "Command")
	scmds := py.NewDict[string, *etree.Element]()
	if snap != nil {
		scmds = byName(snap.Find(F+"Commands"), "Command")
	}
	rcmds := byName(root.Find(F+"Commands"), "Command")
	for n, c := range ecmds.All() {
		target, ok := rcmds.Get(n)
		if !ok {
			if !scmds.Has(n) {
				box := section(root, "Commands", "Parameters", "CommandInterface", "BaseForm")
				box.Children = append(box.Children, clone(c))
			}
			continue
		}
		s, _ := scmds.Get(n)
		var acts []*etree.Element
		for _, a := range c.FindAll(F + "Action") {
			if ct, _ := a.Get("callType"); ct != "" {
				acts = append(acts, a)
			}
		}
		plain := clone(c)
		for _, a := range plain.FindAll(F + "Action") {
			if ct, _ := a.Get("callType"); ct != "" {
				plain.Remove(a)
			}
		}
		if s != nil {
			replaceProps(target, plain, s)
		}
		for _, a := range acts {
			target.Children = append(target.Children, clone(a))
		}
	}
	// параметры – новые
	rpars := byName(root.Find(F+"Parameters"), "Parameter")
	spars := py.NewDict[string, *etree.Element]()
	if snap != nil {
		spars = byName(snap.Find(F+"Parameters"), "Parameter")
	}
	for n, p := range byName(ext.Find(F+"Parameters"), "Parameter").All() {
		if !rpars.Has(n) && !spars.Has(n) {
			box := section(root, "Parameters", "CommandInterface", "BaseForm")
			box.Children = append(box.Children, clone(p))
		}
	}
	// элементы
	applyItems(root, ext, snap)
}

// tree – _Tree: дерево элементов формы (AutoCommandBar и ChildItems корня): имя → узел, узел → родитель в XML.
type tree struct {
	root  *etree.Element
	named map[string]*etree.Element
	up    map[*etree.Element]*etree.Element
}

func newTree(root *etree.Element) *tree {
	t := &tree{root: root, named: map[string]*etree.Element{}, up: map[*etree.Element]*etree.Element{}}
	for _, top := range []*etree.Element{root.Find(F + "AutoCommandBar"), root.Find(F + "ChildItems")} {
		if top != nil {
			t.up[top] = root
			t.walk(top)
		}
	}
	return t
}

func (t *tree) walk(el *etree.Element) {
	if n, _ := name(el); n != "" && tag(el) != "Event" {
		if _, ok := t.named[n]; !ok {
			t.named[n] = el
		}
	}
	for _, c := range el.Children {
		if tag(c) == "Events" {
			continue
		}
		t.up[c] = el
		t.walk(c)
	}
}

func (t *tree) add(el, parent *etree.Element) {
	t.up[el] = parent
	t.walk(el)
}

// place – место элемента: владелец (ownerOK=false – None: форма или элемент без имени) и вид места – ChildItems
// владельца или служебный элемент владельца; ok=false – места нет (None).
type place struct {
	ok      bool
	owner   string
	ownerOK bool
	kind    string
}

// place – _Tree.place.
func (t *tree) place(el *etree.Element) place {
	p := t.up[el]
	if p == nil {
		return place{}
	}
	if tag(p) == "ChildItems" {
		owner := t.up[p]
		if owner == t.root {
			return place{ok: true, kind: "ChildItems"}
		}
		n, ok := name(owner)
		return place{ok: true, owner: n, ownerOK: ok, kind: "ChildItems"}
	}
	if p == t.root {
		return place{ok: true, kind: tag(el)}
	}
	n, ok := name(p)
	return place{ok: true, owner: n, ownerOK: ok, kind: tag(el)}
}

// applyItems – _apply_items: элементы формы расширения – новые, изменённые, перенесённые.
func applyItems(root, ext, snap *etree.Element) {
	E, R := newTree(ext), newTree(root)
	var S *tree
	if snap != nil {
		S = newTree(snap)
	} else {
		S = newTree(&etree.Element{Tag: F + "BaseForm"})
	}
	alias := map[string]*etree.Element{} // имя служебного элемента в расширении → тот же элемент итоговой формы

	// container – место (владелец, вид) в итоговой форме → узел, в который кладут элемент (ChildItems – создаётся).
	container := func(pl place) *etree.Element {
		owner := root
		if pl.ownerOK {
			owner = first(R.named[pl.owner], alias[pl.owner])
		}
		if owner == nil {
			return nil
		}
		if pl.kind != "ChildItems" {
			return owner
		}
		box := owner.Find(F + "ChildItems")
		if box == nil {
			box = &etree.Element{Tag: F + "ChildItems"}
			owner.Insert(propAt(owner), box)
			R.up[box] = owner
		}
		return box
	}

	// put – узел el – в box после ближайшего предыдущего соседа по дереву расширения, который там есть (нет – первым).
	put := func(el, box, extEl *etree.Element) {
		var sibs []*etree.Element
		if p, ok := E.up[extEl]; ok {
			sibs = p.Children
		}
		at := 0
		if i := slices.Index(sibs, extEl); i >= 0 {
			for j := i - 1; j >= 0; j-- {
				n, _ := name(sibs[j])
				if r := R.named[n]; r != nil && R.up[r] == box {
					at = index(box, r) + 1
					break
				}
			}
		}
		box.Insert(at, el)
	}

	// svc – service: служебный элемент (подсказка, контекстное меню, панель...) – один у владельца каждого вида: тот
	// же у владельца с тем же именем, как бы он ни назывался (имена служебных меняются между версиями конфигурации:
	// «...ExtendedTooltip» → «...РасширеннаяПодсказка»).
	svc := func(tr *tree, el *etree.Element) *etree.Element {
		owner := E.up[el]
		if owner == nil {
			return nil
		}
		var other *etree.Element
		if owner == ext {
			other = tr.root
		} else {
			n, _ := name(owner)
			var al *etree.Element
			if tr == R {
				al = alias[n]
			}
			other = first(tr.named[n], al)
		}
		if other == nil {
			return nil
		}
		return other.Find(F + tag(el))
	}

	var order []*etree.Element
	for el := range ext.Iter("") {
		if _, in := E.up[el]; !in {
			continue
		}
		if n, _ := name(el); n == "" || tag(el) == "Event" || E.named[n] != el {
			continue
		}
		order = append(order, el)
	}
	for _, el := range order {
		n, _ := name(el)
		pl := E.place(el)
		own := pl.ok && service[pl.kind]
		var s *etree.Element
		if own {
			s = svc(S, el)
		} else {
			s = S.named[n]
		}
		if s == nil {
			var r *etree.Element
			if own {
				r = svc(R, el)
			} else {
				r = R.named[n]
			}
			if r != nil && (own || snap == nil) {
				s = el // у конфигурации такой есть, в снимке – нет (или снимка нет): свойства расширение не меняло
			}
		}
		if s == nil {
			if _, taken := R.named[n]; taken || !pl.ok {
				continue // уже положен с родителем (служебный элемент нового) или имя занято конфигурацией
			}
			box := container(pl)
			if box == nil {
				continue // родителя в итоговой форме нет
			}
			nw := clone(el)
			if kids := nw.Find(F + "ChildItems"); kids != nil {
				kids.Children = nil // дети – своим порядком: новые положатся сами, заимствованные – перенесутся
			}
			put(nw, box, el)
			R.add(nw, box)
			continue
		}
		var target *etree.Element
		if own {
			target = svc(R, el)
		} else {
			target = R.named[n]
		}
		if target == nil {
			continue // в конфигурации элемента больше нет
		}
		if own {
			alias[n] = target
		}
		replaceProps(target, el, s)
		if s == el {
			addEvents(target, el, nil)
		} else {
			addEvents(target, el, s)
		}
		if s != el && pl != S.place(s) && pl.ok && pl.kind == "ChildItems" {
			box := container(pl)
			if box != nil && box != R.up[target] {
				if old := R.up[target]; old != nil {
					if !old.Remove(target) {
						py.Throw("ValueError", "list.remove(x): x not in list")
					}
				}
				put(target, box, el)
				R.up[target] = box
			}
		}
	}
}

var xmlnsRe = pyre.MustCompile(`xmlns(?::(\w+))?="([^"]+)"`, 0)

// namespaces – _namespaces: префиксы пространств имён из начала текстов (первые 5000 символов) – в общий на процесс
// реестр ElementTree (register_namespace): итоговый текст пишет их теми же префиксами.
func namespaces(texts ...string) error {
	for _, t := range texts {
		for _, g := range xmlnsRe.FindAllGroups(py.Slice(t, 0, 5000)) {
			if !etree.RegisterNamespace(g[0], g[1]) {
				return py.Raise("ValueError", "Prefix format reserved for internal use")
			}
		}
	}
	return nil
}

// Compose – compose: итоговая форма: base – Form.xml конфигурации (нет – ok=false), exts – Form.xml расширений по
// порядку применения ("" – нет). Без формы конфигурации (своя форма расширения) – форма последнего расширения как
// есть; расширение без снимка BaseForm (старый формат выгрузки) добавляет только своё (apply). Текст не разобрать –
// форма последнего расширения как есть. Результат ok=false – None (exts пусты и формы конфигурации нет).
func Compose(base string, baseOK bool, exts []string) (out string, ok bool, err error) {
	var xs []string
	for _, x := range exts {
		if x != "" {
			xs = append(xs, x)
		}
	}
	if len(xs) == 0 {
		return base, baseOK, nil
	}
	if base == "" {
		return xs[len(xs)-1], true, nil
	}
	if err := namespaces(append([]string{base}, xs...)...); err != nil {
		return "", false, err
	}
	if exc := py.Catch(func() {
		var root *etree.Element
		root, err = etree.FromText(base)
		if err != nil {
			return
		}
		for _, t := range xs {
			var ext *etree.Element
			if ext, err = etree.FromText(t); err != nil {
				return
			}
			apply(root, ext, ext.Find(F+"BaseForm"))
		}
		out = etree.ToString(root)
	}); exc != nil {
		return "", false, exc
	}
	if err != nil {
		if py.TypeOf(err) == "ParseError" {
			return xs[len(xs)-1], true, nil
		}
		return "", false, err
	}
	return out, true, nil
}
