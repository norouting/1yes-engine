// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/links.py (обёртки set_prop, ca_item и inputs исполнителя – здесь, в журнале исполнителя, куда их
// место по docstring links.py)
package rt

import (
	"slices"
	"sync/atomic"

	"github.com/1yes-pro/engine/internal/core/base"
)

// Links – links.install (мастер форм ставит один раз на процесс, forms.InstallLinks): новые записи журнала входов
// (aff_log) помечаются свойством, которое вход решает у элемента (Aff.Props), а inputs отдаёт их записям входов в
// "props" – {элемент: [свойства]}. Выключено – журнал как без мастера.
var Links atomic.Bool

// linksMark – _mark: записи журнала с n0 без пометки получают свойства props.
func (e *Engine) linksMark(n0 int, props []string) {
	for i := n0; i < len(e.AffLog); i++ {
		if e.AffLog[i].Props == nil {
			e.AffLog[i].Props = props
		}
	}
}

// linksCa – _ca_item: свойства записи условного оформления – его параметры с пометкой «ca:» (параметры не прочитаны
// или их нет – «ca:?»).
func (e *Engine) linksCa(item *base.Coll) (props []string) {
	defer func() {
		if recover() != nil { // except Exception: параметры оформления не прочитаны
			props = []string{"ca:?"}
		}
	}()
	params, _ := e.CaParams(item, nil)
	for _, p := range params.Keys() {
		props = append(props, "ca:"+p)
	}
	if len(props) == 0 {
		props = []string{"ca:?"}
	}
	return props
}

// linksInputs – _inputs: записям входов (кроме session, stores, queries) – props по журналу.
func (e *Engine) linksInputs(out *Dict) {
	defer func() { _ = recover() }() // except Exception: без свойств мастер считает связь, как раньше
	type named struct {
		names []string
		props map[string]map[string]bool
	}
	got := map[Tok]*named{}
	for _, a := range e.AffLog {
		it, ok := e.Form.Items.Get(a.Key)
		if !ok || it == nil {
			continue
		}
		n := got[a.T]
		if n == nil {
			n = &named{props: map[string]map[string]bool{}}
			got[a.T] = n
		}
		s := n.props[it.Name]
		if s == nil {
			s = map[string]bool{}
			n.props[it.Name] = s
			n.names = append(n.names, it.Name)
		}
		ps := a.Props
		if ps == nil {
			ps = []string{"?"}
		}
		for _, p := range ps {
			s[p] = true
		}
	}
	kinds := map[string]string{"params": "param", "fo": "fo", "rights": "right", "consts": "const", "mode": "mode"}
	for group, v := range out.All() {
		recs, ok := v.([]any)
		if _, k := kinds[group]; group != "attrs" && !k || !ok {
			continue
		}
		for _, r := range recs {
			rec := r.(*Dict)
			kind := kinds[group]
			if group == "attrs" {
				kind = "attr"
				if truthy(dictGet(rec, "form_attr")) {
					kind = "fattr"
				}
			}
			key, _ := dictGet(rec, "key").(string)
			n := got[Tok{Kind: kind, Key: key}]
			if n == nil {
				continue
			}
			props := NewDict()
			for _, name := range n.names {
				ps := make([]string, 0, len(n.props[name]))
				for p := range n.props[name] {
					ps = append(ps, p)
				}
				slices.Sort(ps)
				props.Set(name, journalStrs(ps))
			}
			rec.Set("props", props)
		}
	}
}
