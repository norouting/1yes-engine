// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go: engine check) Процессор компоновки данных без разрешения внешних функций, а параметр схемы зовёт функцию
// общего модуля: 1С падает на Инициализировать, компиляция этого не видит. И в модулях правки, и в модулях вне её, когда
// функцию в параметр добавила правка схемы.
package main

import (
	"html"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	dcsCall = pyre.MustCompile(`(?<![\w.])(\w+)\s*\.\s*(\w+)\s*\(`, 0)
	dcsStr  = pyre.MustCompile(`"(?:[^"]|"")*"`, 0)
)

// dcsErrs – вызовы Инициализировать модуля ctx без разрешения внешних функций (rt.DcsInits), схема которых в r зовёт
// функцию общего модуля «Модуль.Функция(...)» в выражении параметра: исключение на Инициализировать, даже если значение
// параметра задано в настройках (проба 1С 8.3.27, 09.11). Одна строка – на схему, параметр и процедуру: та же схема в
// другой процедуре – своя строка, её чинят отдельно. Вычисляемое поле и ресурс не судим: падает Вывести и только
// когда поле выбрано, а выбор – в настройках во время работы. Схемы нет или она не СКД – без проверки.
func dcsErrs(r *source.Repo, ctx *base.ModuleCtx) ([]qErr, error) {
	inits := rt.DcsInits(ctx)
	if len(inits) == 0 {
		return nil, nil
	}
	cat, err := r.Catalog()
	if err != nil {
		return nil, err
	}
	var out []qErr
	seen := map[string]bool{}
	for _, d := range inits {
		x, label, err := dcsSchema(r, d)
		if err != nil {
			return nil, err
		}
		for _, f := range dcsParamFuncs(x, cat.Common) {
			text := "Функция общего модуля в параметре схемы компоновки «" + f[0] + "» (" + f[1] + ", " + label +
				"), а Инициализировать в «" + d.Proc + "» – без разрешения внешних функций (4-й параметр Истина)"
			if !seen[text] {
				seen[text] = true
				out = append(out, qErr{d.Line, text})
			}
		}
	}
	return out, nil
}

// dcsParamFuncs – вызовы функций общих модулей common в выражениях параметров схемы x: пары (параметр,
// «Модуль.Функция»), по порядку. Строки выражения («"А.Б("») – не вызовы.
func dcsParamFuncs(x string, common *py.Dict[string, string]) [][2]string {
	var out [][2]string
	for _, block := range dcsBlocks(x, "parameter") {
		name := dcsTag(block, "name")
		for _, e := range dcsBlocks(block, "expression") {
			for _, g := range dcsCall.FindAllGroups(dcsStr.Sub(`""`, html.UnescapeString(e), 0)) {
				if mod, ok := common.Get(py.Lower(g[0])); ok {
					out = append(out, [2]string{name, mod + "." + g[1]})
				}
			}
		}
	}
	return out
}

// draftDcsOthers – модули вне правки, которые компонуют схему, в параметр которой правка добавила функцию общего
// модуля (макет объекта или общий макет в черновике), без разрешения внешних функций: находки dcsErrs, которых по
// схеме до правки не было. Текст модуля правка не меняла – 1С компилирует его, как раньше, а падает он на
// Инициализировать. Модули – поиск по коду: имя объекта-владельца макета (Отчеты.Имя.Создать(), Вид.Имя.ПолучитьМакет)
// или имя общего макета строкой и Инициализировать в модулях самого владельца; поиск не ответил или выдал больше
// qOthersCap – этот макет без проверки.
func draftDcsOthers(before, after *source.Repo, drafts map[string]string) []string {
	cat, err := after.Catalog()
	if err != nil {
		return nil
	}
	leaf := path.Base(before.Root)
	mods := map[string]bool{}
	for _, p := range slices.Sorted(maps.Keys(drafts)) {
		rel, ok := strings.CutPrefix(p, after.Root+"/")
		if !ok || !strings.HasSuffix(rel, "/Ext/Template.xml") {
			continue
		}
		parts := strings.Split(rel, "/")
		var terms [][2]string // строка поиска, папка модулей ("" – все)
		switch {
		case len(parts) == 6 && parts[2] == "Templates" && dirTag(parts[0]) != "":
			terms = [][2]string{{parts[1], ""}, {"Инициализировать", parts[0] + "/" + parts[1] + "/"}}
		case len(parts) == 4 && parts[0] == "CommonTemplates":
			terms = [][2]string{{`"` + parts[1] + `"`, ""}}
		default:
			continue
		}
		old, has, err := before.Read(rel, before.Root)
		if err != nil {
			continue
		}
		was := map[[2]string]bool{}
		if has {
			for _, f := range dcsParamFuncs(old, cat.Common) {
				was[f] = true
			}
		}
		if !slices.ContainsFunc(dcsParamFuncs(drafts[p], cat.Common), func(f [2]string) bool { return !was[f] }) {
			continue
		}
		found := map[string]bool{}
		for _, t := range terms {
			ms, err := before.SearchAll(t[0], leaf+"/"+t[1]+"**/*.bsl")
			if err != nil {
				found = nil
				break
			}
			for _, m := range ms {
				fp, _ := m.Get("file_path")
				s, _ := fp.(string)
				r, in := strings.CutPrefix(s, leaf+"/"+t[1]) // выдача поиска – и вне папки glob, если он её не сузил
				if _, own := drafts[after.Root+"/"+t[1]+r]; in && r != "" && !own {
					found[t[1]+r] = true
				}
			}
		}
		if found == nil || len(found) > qOthersCap {
			continue
		}
		maps.Copy(mods, found)
	}
	var out []string
	for _, rel := range slices.Sorted(maps.Keys(mods)) {
		m, ok := draftModuleOf(rel)
		if !ok {
			continue
		}
		ctxB, _, _, err := m.compileIn(before, nil, nil)
		if err != nil || ctxB == nil {
			continue
		}
		ctxA, _, _, err := m.compileIn(after, nil, nil)
		if err != nil || ctxA == nil {
			continue
		}
		olds, err := dcsErrs(before, ctxB)
		if err != nil {
			continue
		}
		news, err := dcsErrs(after, ctxA)
		if err != nil {
			continue
		}
		was := map[string]bool{}
		for _, e := range olds {
			was[e.text] = true
		}
		for _, e := range news {
			if !was[e.text] {
				out = append(out, after.Root+"/"+rel+":"+strconv.Itoa(e.line)+": "+e.text+qOthersMark)
			}
		}
	}
	return out
}

// dirTag – вид метаданных папки выгрузки dir («Reports» → «Report»); нет – "".
func dirTag(dir string) string {
	for tag, d := range source.TypeDirs.All() {
		if d == dir {
			return tag
		}
	}
	return ""
}

// dcsSchema – текст схемы вызова d и её имя для сообщения («Report.Имя.Макет»); схемы нет – "".
func dcsSchema(r *source.Repo, d rt.DcsInit) (string, string, error) {
	name := d.Name
	if d.Main {
		x, ok, err := r.ObjectXML(d.Type, d.Obj)
		if err != nil || !ok {
			return "", "", err
		}
		v := dcsTag(x, "MainDataCompositionSchema")
		if i := strings.LastIndex(v, ".Template."); i >= 0 {
			name = v[i+len(".Template."):]
		}
		if name == "" {
			return "", "", nil
		}
	}
	x, ok, err := r.Template(d.Type, d.Obj, name)
	if err != nil || !ok || !strings.Contains(x, "<DataCompositionSchema") {
		return "", "", err
	}
	if d.Type == "CommonTemplate" {
		return x, "CommonTemplate." + name, nil
	}
	return x, d.Type + "." + d.Obj + "." + name, nil
}

// dcsBlocks – содержимое элементов <tag>...</tag> текста x (без атрибутов, по порядку; вложенные одноимённые – нет).
func dcsBlocks(x, tag string) []string {
	open, end := "<"+tag+">", "</"+tag+">"
	var out []string
	for {
		i := strings.Index(x, open)
		if i < 0 {
			return out
		}
		x = x[i+len(open):]
		j := strings.Index(x, end)
		if j < 0 {
			return out
		}
		out = append(out, x[:j])
		x = x[j+len(end):]
	}
}

// dcsTag – текст первого элемента <tag> в x; нет – "".
func dcsTag(x, tag string) string {
	if b := dcsBlocks(x, tag); len(b) > 0 {
		return strings.TrimSpace(b[0])
	}
	return ""
}
