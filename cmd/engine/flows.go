// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/__main__.py: engine flows – сводка сценария для sdd-агента, карта влияния, проверка правки.
//
//	engine flows <repository_id> Документ.Имя [--existing] [--data Реквизит=Значение]... [--data-json DATA.json]
//	    [--change Поле=Значение]... [--press Команда]... [--write | --post] [--session-date ДД.ММ.ГГГГ] [--out JOURNAL.md] [--json JOURNAL.json]
//	    [--budget 7600] [--fo Опция=0]... [--flips N --map MAP.md --map-json MAP.json] [--commit A[..B]] [--patch DIR]
//	    [--impact] [--full]
//
// Без --out – в stdout; в stderr – размер и время. Горутин карты – ENGINE_PROCS (нет – все ядра).
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/flows"
	"github.com/1yes-pro/engine/internal/par"
	"github.com/1yes-pro/engine/internal/py"
)

const flowsUsage = "engine flows <repository_id> Документ.Имя [--form Ф] [--existing] [--data Р=З]… [--data-json J] " +
	"[--change П=З]… [--press К]… [--write | --post] [--session-date Д] [--out F] [--json F] [--budget N] [--fo О=0]… " +
	"[--flips N --map F --map-json F] [--flow] [--commit A[..B]] [--patch DIR] [--impact] [--full]"

type flowsArgs struct {
	repo, base, form, dataJSON, sessionDate, out, json, mapPath, mapJSON, commit, patch string
	existing, write, post, flow, impact, full                                           bool
	data, change, press, fo                                                             []string
	budget, flips                                                                       int
	hasForm, hasSession                                                                 bool
}

func flowsFail(code int, msg string) int {
	fmt.Fprintln(os.Stderr, msg)
	return code
}

// flowsParse – argparse __main__.py: флаги где угодно, «--ключ значение» и «--ключ=значение».
func flowsParse(argv []string) (*flowsArgs, string) {
	a := &flowsArgs{budget: flows.Budget}
	var pos []string
	bools := map[string]*bool{"existing": &a.existing, "write": &a.write, "post": &a.post, "flow": &a.flow,
		"impact": &a.impact, "full": &a.full}
	strsArgs := map[string]*string{"form": &a.form, "data-json": &a.dataJSON, "session-date": &a.sessionDate,
		"out": &a.out, "json": &a.json, "map": &a.mapPath, "map-json": &a.mapJSON, "commit": &a.commit,
		"patch": &a.patch}
	lists := map[string]*[]string{"data": &a.data, "change": &a.change, "press": &a.press, "fo": &a.fo}
	ints := map[string]*int{"budget": &a.budget, "flips": &a.flips}
	for i := 0; i < len(argv); i++ {
		x := argv[i]
		name, ok := strings.CutPrefix(x, "--")
		if !ok {
			pos = append(pos, x)
			continue
		}
		val, hasVal := "", false
		if k, v, eq := strings.Cut(name, "="); eq {
			name, val, hasVal = k, v, true
		}
		if p, ok := bools[name]; ok {
			if hasVal {
				return nil, "--" + name + ": значение не нужно"
			}
			*p = true
			continue
		}
		if !hasVal {
			if i+1 >= len(argv) {
				return nil, "--" + name + ": нужно значение"
			}
			i++
			val = argv[i]
		}
		switch {
		case strsArgs[name] != nil:
			*strsArgs[name] = val
			if name == "form" {
				a.hasForm = true
			}
			if name == "session-date" {
				a.hasSession = true
			}
		case lists[name] != nil:
			*lists[name] = append(*lists[name], val)
		case ints[name] != nil:
			n, err := strconv.Atoi(val)
			if err != nil {
				return nil, "--" + name + ": неверное число " + strconv.Quote(val)
			}
			*ints[name] = n
		default:
			return nil, "нет флага --" + name
		}
	}
	if len(pos) != 2 {
		return nil, "нужны repository_id и Документ.Имя"
	}
	a.repo, a.base = pos[0], pos[1]
	return a, ""
}

// flowsPairs – _pairs: «Имя=Значение» → пары; без «=» – выход с сообщением.
func flowsPairs(items []string) ([][2]string, string) {
	var out [][2]string
	for _, x := range items {
		k, v, ok := strings.Cut(x, "=")
		if !ok {
			return nil, "ожидается Имя=Значение: " + x
		}
		out = append(out, [2]string{k, v})
	}
	return out, ""
}

func flowsWrite(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(text), 0o666)
}

// flowsOut – _out: текст в файл или stdout, данные – в JSON-файл.
func flowsOut(text, path string, data any, jsonPath string) error {
	if path != "" {
		if err := flowsWrite(path, text); err != nil {
			return err
		}
	} else {
		os.Stdout.WriteString(text)
	}
	if jsonPath != "" {
		return flowsWrite(jsonPath, string(canon.PyDumps(data, false)))
	}
	return nil
}

func flowsProcs() int {
	n, _ := strconv.Atoi(os.Getenv("ENGINE_PROCS"))
	return n
}

// flowsErr – исключение, которое Python не ловит: в stderr «Тип: сообщение», код 1.
func flowsErr(err error) int {
	if s, ok := flows.PyExcText(err); ok {
		return flowsFail(1, s)
	}
	return flowsFail(1, err.Error())
}

func flowsMain(argv []string) int {
	a, msg := flowsParse(argv)
	if msg != "" {
		return flowsFail(2, flowsUsage+"\n"+msg)
	}
	if a.impact && a.patch == "" && a.commit == "" {
		return flowsFail(2, "--impact – с --commit или --patch")
	}
	if a.patch != "" && strings.Contains(a.commit, "..") {
		return flowsFail(2, "--patch – поверх одного коммита: --commit A")
	}
	if a.flow && a.flips != 0 {
		return flowsFail(2, "--flow с --flips пока нельзя: с потоком данных процесс карты копит память от переворота к "+
			"перевороту")
	}
	par.GC()
	data := canon.Obj{}
	if raw := a.dataJSON; raw != "" {
		if !strings.HasPrefix(strings.TrimLeftFunc(raw, py.IsSpace), "{") {
			b, err := os.ReadFile(raw)
			if err != nil {
				return flowsFail(1, err.Error())
			}
			raw = string(b)
		}
		v, err := canon.Parse([]byte(raw))
		if err != nil {
			return flowsFail(1, err.Error())
		}
		o, ok := v.(canon.Obj)
		if !ok {
			return flowsFail(1, "--data-json: ожидается объект JSON")
		}
		data = o
	}
	ds, msg := flowsPairs(a.data)
	if msg != "" {
		return flowsFail(1, msg)
	}
	for _, kv := range ds {
		data = setKV(data, kv[0], kv[1])
	}
	chs, msg := flowsPairs(a.change)
	if msg != "" {
		return flowsFail(1, msg)
	}
	change := []any{}
	for _, kv := range chs {
		change = append(change, []any{kv[0], kv[1]})
	}
	fos, msg := flowsPairs(a.fo)
	if msg != "" {
		return flowsFail(1, msg)
	}
	fo := canon.Obj{}
	for _, kv := range fos {
		fo = setKV(fo, kv[0], kv[1] != "0" && kv[1] != "Ложь" && kv[1] != "нет")
	}
	var form, session any
	if a.hasForm {
		form = a.form
	}
	if a.hasSession {
		session = a.sessionDate
	}
	spec := canon.O("base", a.base, "form", form, "existing", a.existing, "data", data, "change", change,
		"write", a.write || a.post, "post", a.post, "session_date", session, "fo", fo, "flow", a.flow)
	if len(a.press) > 0 {
		press := []any{}
		for _, c := range a.press {
			press = append(press, c)
		}
		spec = append(spec, canon.KV{K: "press", V: press})
	}
	t0 := time.Now()
	repo, err := source.New(a.repo, false)
	if err != nil {
		return flowsErr(err)
	}
	if a.commit != "" || a.patch != "" {
		var files *py.Dict[string, []byte]
		label := ""
		if a.patch != "" {
			if files, err = flows.ReadDir(a.patch, []string{repo.Root, repo.ExtRoot}); err != nil {
				return flowsErr(err)
			}
			label = "черновик " + filepath.Base(filepath.Clean(a.patch))
		}
		before, after, moved, what, err := flows.Sides(repo, a.commit, files, label)
		if err != nil {
			return flowsErr(err)
		}
		text, d, err := flows.Check(before, after, moved, spec, a.base+": "+what,
			flows.CheckOpts{Limit: a.flips, Impact: a.impact, Full: a.full, Procs: flowsProcs(),
				CompileWas: compileWas(before)})
		if err != nil {
			return flowsErr(err)
		}
		if err := flowsOut(text, a.out, d, a.json); err != nil {
			return flowsFail(1, err.Error())
		}
		fmt.Fprintf(os.Stderr, "%s: %s, всего %.1f с\n", a.base, what, time.Since(t0).Seconds())
		if _, ok := d.Get("error"); ok {
			return 1
		}
		return 0
	}
	if a.flips != 0 {
		m, err := flows.Build(flows.NewRunner(repo), spec, flows.BuildOpts{Limit: a.flips, Procs: flowsProcs(),
			Second: true})
		if err != nil {
			return flowsErr(err)
		}
		text := flows.FlipsMarkdown(m, flows.PerFlip16)
		if a.mapPath != "" {
			if err := flowsWrite(a.mapPath, text); err != nil {
				return flowsFail(1, err.Error())
			}
		} else {
			os.Stdout.WriteString(text)
		}
		if a.mapJSON != "" {
			if err := flowsWrite(a.mapJSON, string(canon.PyDumps(m, false))); err != nil {
				return flowsFail(1, err.Error())
			}
		}
		fs, _ := m.Get("flips")
		n := 0
		for _, f := range fs.([]any) {
			if c, _ := f.(canon.Obj).Get("changes"); len(c.([]any)) > 0 {
				n++
			}
		}
		took, _ := m.Get("took")
		fmt.Fprintf(os.Stderr, "%s: переворотов %d, с изменениями %d, всего %s с\n", a.base, len(fs.([]any)), n,
			canon.PyStr(took))
		return 0
	}
	run, err := flows.NewRunner(repo).Run(spec)
	if err != nil {
		return flowsErr(err)
	}
	b, err := flows.NewBrief(run, nil)
	if err != nil {
		return flowsErr(err)
	}
	if err := b.Cross(); err != nil {
		return flowsErr(err)
	}
	text := b.Markdown(a.budget)
	if a.out != "" {
		if err := flowsWrite(a.out, text); err != nil {
			return flowsFail(1, err.Error())
		}
	} else {
		os.Stdout.WriteString(text)
	}
	if a.json != "" {
		if err := flowsWrite(a.json, string(canon.PyDumps(b.Machine(), false))); err != nil {
			return flowsFail(1, err.Error())
		}
	}
	fmt.Fprintf(os.Stderr, "%s: знаков %d, исполнение %s с, всего %.1f с\n", a.base, py.Len(text),
		canon.PyStr(run.Took), time.Since(t0).Seconds())
	return 0
}

// setKV – d[k] = v упорядоченного словаря.
func setKV(o canon.Obj, k string, v any) canon.Obj {
	for i := range o {
		if o[i].K == k {
			o[i].V = v
			return o
		}
	}
	return append(o, canon.KV{K: k, V: v})
}
