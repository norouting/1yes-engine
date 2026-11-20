// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go: engine repost, base.Ext) Перепроведение документов базы исполнителем: документ с данными из базы (шапка,
// строки табличных частей) – «Провести» в режиме движений ядра (core/rt/movements.go, как у Flow «Провести как
// пользователь», но данные – документа базы, а не ввод пользователя) → итог записи, сообщения и записи регистров.
// Замер «предсказывает ли исполнитель проведение, как 1С» – inputs/features/executor-regression.md харнеса.
//
//	engine repost <repository_id> --docs DOCS.json --out OUT.jsonl [--fo FO.json] [--base BASE.json]
//	    [--only Документ.Имя] [--limit N] [--journal DIR] [--patch DIR] [--code] [--form]
//
// DOCS.json – [{"id", "object": "Документ.Имя", "session_date": "ДД.ММ.ГГГГ", "data": {...}}]: data – данные сценария
// (ссылка – представление или {"ref": ид 1С, "pres", "type"}, перечисление – имя значения, дата – «ДД.ММ.ГГГГ
// чч:мм:сс», табличная часть – список строк); FO.json – {опция: bool} базы поверх значений продукта; BASE.json – данные
// базы, которые читает проведение, общие для всех документов (core/rt/ext_base_rows.go: {"objects": {«Справочник.Имя»:
// {ид: {реквизит: значение}}}, "tables": {«РегистрСведений.Имя»: [записи]}}; id документа – его ид 1С). OUT.jsonl –
// строка на документ по мере готовности: id, object, written, text, messages, notes, movements, assumptions,
// base_asked (с --base: что проведение читало, а в BASE.json нет), seconds, error. Горутин – ENGINE_PROCS (нет – 2);
// ENGINE_CPUPROFILE – профиль процессора всего прогона в этот файл (go tool pprof). --patch DIR – проведение «после»
// правки: файлы каталога (пути от корня репо, src/cf/...) поверх коммита графа, как черновик engine flows --patch
// (flows.Sides); «до» – тот же прогон без --patch, отдельным процессом. --form – вместо проведения форма документа при
// открытии на тех же данных (замер форм): form – элементы, которые форма рисует (имя → вид, почему не видно сразу:
// page – не текущая страница, folded – свёрнутая группа; заголовок, readonly, disabled, required), hidden – что скрыто
// и почему, unknown – чья видимость не вычислена, names – элементы в Form.xml. --code – проводит код, а не форма:
// Записать(РежимЗаписиДокумента.Проведение) без формы и проверки заполнения, как эталон 1С (dump-docs.bsl харнеса).
package main

import (
	"bufio"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime/pprof"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/meta"
	"github.com/1yes-pro/engine/internal/core/rt"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/flows"
	"github.com/1yes-pro/engine/internal/forms"
	"github.com/1yes-pro/engine/internal/par"
)

const repostUsage = "engine repost <repository_id> --docs DOCS.json --out OUT.jsonl [--fo FO.json] [--base BASE.json] " +
	"[--only Документ.Имя] [--limit N] [--patch DIR] [--code] [--form] – перепроведение документов базы исполнителем"

// repostDoc – документ базы из DOCS.json.
type repostDoc struct {
	id, object, sdate string
	data              any
}

func repostMain(argv []string) int {
	if len(argv) < 1 || argv[0] == "" || argv[0][0] == '-' {
		fmt.Fprintln(os.Stderr, repostUsage)
		return 2
	}
	repo := argv[0]
	fs := flag.NewFlagSet("repost", flag.ContinueOnError)
	docsPath := fs.String("docs", "", "документы базы (JSON)")
	outPath := fs.String("out", "", "итог (JSON Lines)")
	foPath := fs.String("fo", "", "опции базы (JSON {опция: bool})")
	basePath := fs.String("base", "", "данные базы, которые читает проведение (JSON)")
	only := fs.String("only", "", "только документы этого вида")
	limit := fs.Int("limit", 0, "не больше N документов")
	journal := fs.String("journal", "", "каталог: журнал этапов каждого документа (<id>.json)")
	patch := fs.String("patch", "", "каталог: файлы поверх коммита графа (пути от корня репо) – проведение после правки")
	form := fs.Bool("form", false, "форма документа при открытии вместо проведения")
	code := fs.Bool("code", false, "проводит код (Записать(Проведение)), а не форма: без её событий и проверки заполнения")
	if err := fs.Parse(argv[1:]); err != nil {
		return 2
	}
	if *docsPath == "" || *outPath == "" {
		fmt.Fprintln(os.Stderr, repostUsage)
		return 2
	}
	base.Ext = true // продукт: поведение сверх оракула, как у engine-service
	par.GC()
	if prof := os.Getenv("ENGINE_CPUPROFILE"); prof != "" {
		pf, err := os.Create(prof)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer pf.Close()
		if err := pprof.StartCPUProfile(pf); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer pprof.StopCPUProfile()
	}
	if *patch != "" {
		if err := repostPatch(repo, *patch); err != nil {
			fmt.Fprintln(os.Stderr, "--patch:", err)
			return 1
		}
	}
	docs, err := repostDocs(*docsPath, *only, *limit)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	var fo forms.D
	if *foPath != "" {
		b, err := os.ReadFile(*foPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		v, err := canon.Parse(b)
		if err != nil {
			fmt.Fprintln(os.Stderr, "--fo:", err)
			return 1
		}
		fo, _ = forms.FromJSON(v).(forms.D)
	}
	var bd *rt.BaseData
	if *basePath != "" {
		b, err := os.ReadFile(*basePath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		v, err := canon.Parse(b)
		if err != nil {
			fmt.Fprintln(os.Stderr, "--base:", err)
			return 1
		}
		d, _ := repostRt(v).(*rt.Dict)
		if bd = rt.NewBaseData(d); bd == nil {
			fmt.Fprintln(os.Stderr, "--base: ожидается объект JSON")
			return 1
		}
	}
	out, err := os.Create(*outPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer out.Close()
	w := bufio.NewWriter(out)
	procs := 2
	if n, err := strconv.Atoi(os.Getenv("ENGINE_PROCS")); err == nil && n > 0 {
		procs = n
	}
	var mu sync.Mutex
	jobs := make(chan repostDoc)
	var wg sync.WaitGroup
	done := 0
	for range procs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for d := range jobs {
				var rec canon.Obj
				if *form {
					rec = repostForm(repo, d, fo, bd)
				} else {
					rec = repostOne(repo, d, fo, bd, *journal, *code)
				}
				line := canon.Encode(rec)
				mu.Lock()
				w.Write(line)
				w.WriteByte('\n')
				w.Flush()
				done++
				fmt.Fprintf(os.Stderr, "%d/%d %s %s\n", done, len(docs), d.object, d.id)
				mu.Unlock()
			}
		}()
	}
	for _, d := range docs {
		jobs <- d
	}
	close(jobs)
	wg.Wait()
	return 0
}

// repostPatch – конфигурация прогона repo с файлами каталога dir поверх коммита графа (flows.Sides – как у черновика
// engine flows --patch, с каталогами расширений черновика): forms.LogicRun берёт её по имени.
func repostPatch(repo, dir string) error {
	r, err := forms.OpenRepo(repo, false)
	if err != nil {
		return err
	}
	files, err := flows.ReadDir(dir, []string{r.Root, r.ExtRoot})
	if err != nil {
		return err
	}
	_, after, _, what, err := flows.Sides(r, "", files, "черновик "+filepath.Base(filepath.Clean(dir)))
	if err != nil {
		return err
	}
	forms.SetCanvasRepo(repo, false, after)
	fmt.Fprintln(os.Stderr, what)
	return nil
}

// repostDocs – документы DOCS.json (only – только этого вида, limit > 0 – не больше).
func repostDocs(path, only string, limit int) ([]repostDoc, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	v, err := canon.Parse(b)
	if err != nil {
		return nil, fmt.Errorf("--docs: %w", err)
	}
	list, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("--docs: ожидается массив документов")
	}
	str := func(o canon.Obj, k string) string {
		x, _ := o.Get(k)
		s, _ := x.(string)
		return s
	}
	var docs []repostDoc
	for _, x := range list {
		o, ok := x.(canon.Obj)
		if !ok {
			continue
		}
		d := repostDoc{id: str(o, "id"), object: str(o, "object"), sdate: str(o, "session_date")}
		d.data, _ = o.Get("data")
		if d.object == "" || only != "" && d.object != only {
			continue
		}
		docs = append(docs, d)
		if limit > 0 && len(docs) >= limit {
			break
		}
	}
	return docs, nil
}

// repostOne – «Провести» документ d с его данными в режиме движений (допущения – пустой профиль: чего в данных нет и
// что код читает из базы, решает режим допущений ядра).
// bd – данные базы (nil – нет); journal != "" – журнал этапов прогона в journal/<id>.json (разбор расхождений);
// code – проводит код, а не форма (forms/ext_code.go).
func repostOne(repo string, d repostDoc, fo forms.D, bd *rt.BaseData, journal string, code bool) (rec canon.Obj) {
	t0 := time.Now()
	rec = canon.O("id", d.id, "object", d.object)
	defer func() {
		if r := recover(); r != nil {
			rec = append(rec, canon.KV{K: "error", V: fmt.Sprint("panic: ", r)})
		}
		rec = append(rec, canon.KV{K: "seconds", V: float64(time.Since(t0).Milliseconds()) / 1000})
	}()
	data := d.data
	if data == nil {
		data = canon.Obj{}
	}
	in := canon.O("base", d.object, "data", data, "existing", true, "write", "post",
		"movements", true, "own_doc", true, "assume", canon.Obj{}, "session_date", d.sdate)
	if code {
		in = append(in, canon.KV{K: "code", V: canon.O("op", "post", "posted", true)})
	}
	f, _ := forms.FromJSON(in).(forms.D)
	if bd != nil {
		f.Set("base_rows", bd.For(d.id))
	}
	var s, j, r forms.D
	if err := base.CatchAny(func() { s, j, r = forms.LogicRun(repo, f, fo) }); err != nil {
		return append(rec, canon.KV{K: "error", V: err.PyType() + ": " + err.Error()})
	}
	if journal != "" {
		_ = os.MkdirAll(journal, 0o755)
		_ = os.WriteFile(filepath.Join(journal, d.id+".json"), canon.Encode(repostLoose(j)), 0o644)
	}
	if wd, ok := forms.Get(s, "write").(forms.D); ok && wd != nil {
		for _, k := range []string{"written", "why", "text"} {
			rec = append(rec, canon.KV{K: k, V: forms.Canon(forms.Get(wd, k))})
		}
		rec = append(rec, canon.KV{K: "messages", V: repostMessages(j)})
	}
	for _, k := range []string{"notes", "unknown", "movements"} {
		rec = append(rec, canon.KV{K: k, V: forms.Canon(forms.Get(r, k))})
	}
	if a := forms.Get(r, "base_asked"); a != nil {
		rec = append(rec, canon.KV{K: "base_asked", V: repostLoose(a)})
	}
	// допущения о данных (реквизит, колонка, объект «пустой базы»): [ключ, вид, значение] – значение записи, выведенное
	// из допущения, сверка считает отдельно от вычисленного
	if a, ok := forms.Get(s, "assumptions").(forms.D); ok && a != nil {
		l := []any{}
		if items, ok := forms.Get(a, "data").(forms.L); ok && items != nil {
			for _, x := range *items {
				if d, ok := x.(forms.D); ok && d != nil {
					l = append(l, []any{repostLoose(forms.Get(d, "key")), repostLoose(forms.Get(d, "kind")),
						repostLoose(forms.Get(d, "value"))})
				}
			}
		}
		rec = append(rec, canon.KV{K: "assumptions", V: l})
	}
	return rec
}

// repostFormKeys – что из элемента нашей формы идёт в итог --form: подпись по виду элемента, текст надписи, флаги.
var repostFormKeys = []string{"field", "check", "radio", "memo", "label", "title", "link", "readonly", "disabled",
	"required"}

// repostForm – форма документа базы при открытии (engine repost --form): данные и база – как у проведения, без записи.
func repostForm(repo string, d repostDoc, fo forms.D, bd *rt.BaseData) (rec canon.Obj) {
	t0 := time.Now()
	rec = canon.O("id", d.id, "object", d.object)
	defer func() {
		if r := recover(); r != nil {
			rec = append(rec, canon.KV{K: "error", V: fmt.Sprint("panic: ", r)})
		}
		rec = append(rec, canon.KV{K: "seconds", V: float64(time.Since(t0).Milliseconds()) / 1000})
	}()
	data := d.data
	if data == nil {
		data = canon.Obj{}
	}
	f, _ := forms.FromJSON(canon.O("base", d.object, "data", data, "existing", true, "movements", true,
		"own_doc", true, "assume", canon.Obj{}, "session_date", d.sdate)).(forms.D)
	if bd != nil {
		f.Set("base_rows", bd.For(d.id))
	}
	inp, _ := forms.FromJSON(canon.Obj{}).(forms.D)
	var spec forms.D
	if err := base.CatchAny(func() { spec, _ = forms.ResolveBase(f, repo, false, fo, inp, nil) }); err != nil {
		return append(rec, canon.KV{K: "error", V: err.PyType() + ": " + err.Error()})
	}
	items := canon.Obj{}
	for name, o := range forms.OursItems(spec).All() {
		it, _ := forms.Get(o, "item").(forms.D)
		x := canon.O("kind", forms.Canon(forms.Get(o, "kind")), "why", forms.Canon(forms.Get(o, "why")))
		for _, k := range repostFormKeys {
			if v := forms.Get(it, k); v != nil {
				x = append(x, canon.KV{K: k, V: repostLoose(v)})
			}
		}
		items = append(items, canon.KV{K: name, V: x})
	}
	hidden := canon.Obj{}
	if l, ok := forms.Get(spec, "auto_hidden").(forms.L); ok && l != nil {
		for _, h := range *l {
			hidden = append(hidden, canon.KV{K: fmt.Sprint(forms.Get(h, "name")), V: repostLoose(forms.Get(h, "why"))})
		}
	}
	return append(rec, canon.KV{K: "title", V: repostLoose(forms.Get(spec, "title"))}, canon.KV{K: "form", V: items},
		canon.KV{K: "hidden", V: hidden}, canon.KV{K: "unknown", V: repostLoose(forms.Get(inp, "unknown"))},
		canon.KV{K: "names", V: repostFormNames(repo, d.object)})
}

// repostFormNames – имена элементов основной формы объекта в Form.xml (с заимствованной – и в форме конфигурации):
// элемента нет в Form.xml версии – в форме его нет (а не «видимость неизвестна»); не прочиталось – nil.
func repostFormNames(repo, object string) any {
	t, name, _, err := source.ParseObject(object)
	if err != nil {
		return nil
	}
	r := forms.CanvasRepo(repo, false)
	objXML, ok, err := r.ObjectXML(t, name)
	if err != nil || !ok {
		return nil
	}
	m, err := meta.LoadMeta(objXML)
	if err != nil {
		return nil
	}
	form, err := r.DefaultForm(t, m.Defaults)
	if err != nil || form == "" {
		return nil
	}
	xml, origin, ok, err := r.FormXML(t, name, form)
	if err != nil || !ok {
		return nil
	}
	baseXML := ""
	if origin != "конфигурация" {
		baseXML, _, _ = r.FormXMLBase(t, name, form)
	}
	names := []any{}
	for _, n := range slices.Sorted(maps.Keys(forms.XMLNames(xml, baseXML))) {
		names = append(names, n)
	}
	return names
}

// repostRt – значение canon (JSON) в значения ядра: объект – rt.Dict, массив – []any.
func repostRt(v any) any {
	switch x := v.(type) {
	case canon.Obj:
		d := rt.NewDict()
		for _, kv := range x {
			d.Set(kv.K, repostRt(kv.V))
		}
		return d
	case []any:
		l := make([]any, len(x))
		for i, y := range x {
			l[i] = repostRt(y)
		}
		return l
	}
	return v
}

// repostMessages – сообщения пользователю за прогон (`Сообщить`, `СообщениеПользователю`, проверка заполнения) по
// журналу: причина отказа словами 1С, а не только этапом. Запись журнала регистрации пользователь не видит – её нет.
// Текст – один раз, по порядку; «maybe» – сообщение только при некоторых данных.
func repostMessages(j forms.D) []any {
	out := []any{}
	seen := map[string]bool{}
	evs, _ := repostLoose(forms.Get(j, "events")).([]any)
	for _, e := range evs {
		ev, _ := e.([]any)
		if len(ev) < 6 || ev[2] != "message" {
			continue
		}
		d, _ := ev[5].(canon.Obj)
		if how, _ := d.Get("how"); !forms.IsShown(how) {
			continue
		}
		text, _ := d.Get("text")
		s, _ := text.(string)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		m := canon.O("text", s)
		if fmt.Sprint(ev[4]) != "0" {
			m = append(m, canon.KV{K: "maybe", V: true})
		}
		out = append(out, m)
	}
	return out
}

// repostLoose – значение forms в canon для разбора: что canon не берёт (значения исполнителя в журнале), – строкой.
func repostLoose(v any) (out any) {
	switch x := v.(type) {
	case forms.D:
		o := canon.Obj{}
		if x != nil {
			for k, y := range x.All() {
				o = append(o, canon.KV{K: k, V: repostLoose(y)})
			}
		}
		return o
	case forms.L:
		l := []any{}
		if x != nil {
			for _, y := range *x {
				l = append(l, repostLoose(y))
			}
		}
		return l
	case forms.Tuple:
		l := []any{}
		for _, y := range x {
			l = append(l, repostLoose(y))
		}
		return l
	case []any:
		l := []any{}
		for _, y := range x {
			l = append(l, repostLoose(y))
		}
		return l
	}
	defer func() {
		if recover() != nil {
			out = fmt.Sprintf("%v", v)
		}
	}()
	out = forms.Canon(v)
	canon.Encode(out)
	return out
}
