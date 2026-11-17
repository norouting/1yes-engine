// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Обработчики Form.xml черновика без процедуры в модуле формы (только Go: отчёт engine check для sdd-агента).
package main

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var draftHandlerRe = pyre.MustCompile(`<(?:Event\s+name="[^"]*"|Action)(?:\s[^>]*)?>\s*([^<\s]+)\s*</(?:Event|Action)>`, 0)

// draftHandlers – обработчики событий формы и элементов и действия команд в Form.xml (с расширениями), процедуры для
// которых нет в модуле формы (с модулями расширений), и обработчики HTTP-сервиса и веб-сервиса без процедуры в модуле
// сервиса (svcMissing), – новые против формы (сервиса) до правки: CheckConfig 1С 8.3.27 с -HandlersExistence
// («Отсутствует обработчик», пробы 31.10 и 114). Компиляции это не мешает – отдельный раздел отчёта.
func draftHandlers(before, after *source.Repo, drafts map[string]string) ([]string, error) {
	var out []string
	seen, seenSvc := map[draftModule]bool{}, map[string]bool{}
	for _, p := range slices.Sorted(maps.Keys(drafts)) {
		var rel string
		switch {
		case after.ExtRoot != after.Root && strings.HasPrefix(p, after.ExtRoot+"/"):
			_, r, ok := strings.Cut(strings.TrimPrefix(p, after.ExtRoot+"/"), "/")
			if !ok {
				continue
			}
			rel = r
		case strings.HasPrefix(p, after.Root+"/"):
			rel = strings.TrimPrefix(p, after.Root+"/")
		default:
			continue
		}
		if svc := svcOf(rel); svc[0] != "" {
			root := ""
			if !strings.HasPrefix(p, after.Root+"/") {
				ext, _, _ := strings.Cut(strings.TrimPrefix(p, after.ExtRoot+"/"), "/")
				root = after.ExtRoot + "/" + ext
			}
			xp := strings.TrimSuffix(p, rel) + svc[0] + "/" + svc[1] + ".xml"
			if seenSvc[xp] {
				continue
			}
			seenSvc[xp] = true
			was := svcMissing(before, root, svc[0], svc[1])
			for _, h := range svcMissing(after, root, svc[0], svc[1]) {
				if !slices.Contains(was, h) {
					out = append(out, xp+": Отсутствует обработчик ("+h+")")
				}
			}
			continue
		}
		if x, ok := strings.CutSuffix(rel, "/Ext/Form.xml"); ok {
			rel = x + "/Ext/Form/Module.bsl"
		}
		m, ok := draftModuleOf(rel)
		if !ok || m.kind != "form" || seen[m] {
			continue
		}
		seen[m] = true
		was, err := m.missingHandlers(before)
		if err != nil {
			return nil, err
		}
		now, err := m.missingHandlers(after)
		if err != nil {
			return nil, err
		}
		for _, h := range now {
			if !slices.Contains(was, h) {
				out = append(out, p+": Отсутствует обработчик ("+h+")")
			}
		}
	}
	return out, nil
}

// svcOf – папка и имя HTTP-сервиса или веб-сервиса файла правки (XML или модуль сервиса); иначе пусто.
func svcOf(rel string) [2]string {
	s := strings.Split(rel, "/")
	if len(s) == 0 || qSvcTag[s[0]] == nil {
		return [2]string{}
	}
	switch {
	case len(s) == 2 && strings.HasSuffix(s[1], ".xml"):
		return [2]string{s[0], strings.TrimSuffix(s[1], ".xml")}
	case len(s) == 4 && s[2] == "Ext" && s[3] == "Module.bsl":
		return [2]string{s[0], s[1]}
	}
	return [2]string{}
}

// missingHandlers – имена обработчиков Form.xml формы, которых нет среди процедур её модуля (регистр не важен).
func (m draftModule) missingHandlers(r *source.Repo) ([]string, error) {
	x, _, ok, err := r.FormXML(m.typ, m.name, m.form)
	if err != nil || !ok {
		return nil, err
	}
	ms, err := r.FormModules(m.typ, m.name, m.form)
	if err != nil {
		return nil, err
	}
	texts := make([]string, len(ms))
	for i, t := range ms {
		texts[i] = t.Text
	}
	procs := procNames(texts...)
	var out []string
	for _, g := range draftHandlerRe.FindIter(x) {
		if h := g.Group(1); !procs[py.Lower(h)] && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out, nil
}

// procNames – имена процедур и функций текстов модуля в нижнем регистре (и Асинх).
func procNames(texts ...string) map[string]bool {
	procs := map[string]bool{}
	for _, t := range texts {
		for _, line := range strings.Split(t, "\n") {
			low := py.Lower(strings.TrimLeftFunc(line, py.IsSpace))
			for _, a := range []string{"асинх", "async"} {
				if rest, ok := strings.CutPrefix(low, a); ok && rest != "" && py.IsSpace([]rune(rest)[0]) {
					low = strings.TrimLeftFunc(rest, py.IsSpace)
				}
			}
			for _, w := range []string{"процедура", "функция", "procedure", "function"} {
				rest, ok := strings.CutPrefix(low, w)
				if !ok || rest == "" || !py.IsSpace([]rune(rest)[0]) {
					continue
				}
				rest = strings.TrimLeftFunc(rest, py.IsSpace)
				if j := strings.IndexFunc(rest, func(r rune) bool { return !py.IsWord(r) }); j >= 0 {
					rest = rest[:j]
				}
				procs[rest] = true
			}
		}
	}
	return procs
}

// qSvcTag – тег обработчика в XML сервиса: метод шаблона URL HTTP-сервиса и операция веб-сервиса
var qSvcTag = map[string]*pyre.Regexp{"HTTPServices": pyre.MustCompile(`<Handler>\s*(\w+)\s*</Handler>`, 0),
	"WebServices": pyre.MustCompile(`<ProcedureName>\s*(\w+)\s*</ProcedureName>`, 0)}

// svcMissing – обработчики методов HTTP-сервиса и операций веб-сервиса dir/name (своего, не заимствованного), процедур
// которых нет в модуле сервиса: CheckConfig -HandlersExistence – «Отсутствует обработчик» (проба 114, 12.11; регистр
// имени не важен, процедура вместо функции и параметры – не судит). XML нет, модуль с Перейти (обфусцированный: имена
// процедур переименованы – скан, расширение у клиента) – nil.
func svcMissing(r *source.Repo, root, dir, name string) []string {
	x, has, err := r.Read(dir+"/"+name+".xml", root)
	if err != nil || !has || strings.Contains(x, "<ObjectBelonging>Adopted</ObjectBelonging>") {
		return nil
	}
	m, _, err := r.Read(dir+"/"+name+"/Ext/Module.bsl", root)
	if err != nil {
		return nil
	}
	if qGoto.Search(m) != nil { // запутанный (обфусцированный) модуль: процедуры переименованы, код на Перейти
		return nil
	}
	procs := procNames(strings.TrimPrefix(m, "\ufeff"))
	var out []string
	for _, h := range qSvcTag[dir].FindAll(x) {
		if !procs[py.Lower(h)] && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out
}

// withHandlers – раздел об обработчиках Form.xml без процедуры (draftHandlers) – перед первым разделом отчёта.
func withHandlers(text string, items []string) string {
	if len(items) == 0 {
		return text
	}
	section := "## Обработчики без процедуры – " + strconv.Itoa(len(items)) + "\n" +
		"В Form.xml черновика у события формы или элемента или у команды указан обработчик, процедуры для которого нет " +
		"в модуле формы (с расширениями), у метода HTTP-сервиса или операции веб-сервиса – процедуры нет в модуле " +
		"сервиса – так это находит CheckConfig 1С («Отсутствует обработчик»): событие, команда или запрос к сервису не " +
		"работают. Добавь процедуру с этим именем в модуль или исправь имя в XML.\n- " +
		strings.Join(items, "\n- ") + "\n\n"
	if i := strings.Index(text, "\n## "); i >= 0 {
		return text[:i+1] + section + text[i+1:]
	}
	return text + "\n\n" + section
}
