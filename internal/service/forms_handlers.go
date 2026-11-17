// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/service/server.py (ручки engine/forms: холсты лаборатории, мастер «Форма из конфигурации», записи
// наборов, слой логики схем)
package service

import (
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/config"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/forms"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

var (
	reName        = pyre.MustCompile(`^[\w.-]+$`, 0)
	reCanvasInput = pyre.MustCompile(`^/api/canvases/([^/]+)/inputs$`, 0)
	reCanvasFile  = pyre.MustCompile(`^/api/canvases/([^/]+)(/preview\.png)?$`, 0)
	reCanvasOne   = pyre.MustCompile(`^/api/canvases/([^/]+)$`, 0)
	reCanvasAct   = pyre.MustCompile(`^/api/canvases/([^/]+)/(rebuild|inputs/save)$`, 0)
	reRecordsAct  = pyre.MustCompile(`^/api/config/records/(open|act|parts|can|close)$`, 0)
)

const canvasLRU = 24 // _Lru.MAX: кеш форм лаборатории – последние сочетания «форма + параметры»

func canvasesDir() string { return filepath.Join(config.Lab, "canvases") }
func specsDir() string    { return filepath.Join(config.Lab, "specs") }

func nowISO() string { return time.Now().Format("2006-01-02T15:04:05") }

// readJSON – json.loads(p.read_text()); нет файла – nil, false.
func readJSON(p string) (any, bool) {
	b, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false
		}
		throw(err)
	}
	v, err := canon.ParsePy(string(b))
	throw(err)
	return v, true
}

func writeText(p string, data []byte) { throw(os.WriteFile(p, data, 0o644)) }

func dumpsIndent1(v any) []byte { return canon.PyDumpsIndent(v, 1) }

// copyHistory – shutil.copy2(p, hist/<stem>-<время>.json).
func copyHistory(p, hist, stem string) {
	throw(os.MkdirAll(hist, 0o755))
	b, err := os.ReadFile(p)
	throw(err)
	dst := filepath.Join(hist, stem+"-"+time.Now().Format("20060102-150405")+".json")
	throw(os.WriteFile(dst, b, 0o644))
	if st, err := os.Stat(p); err == nil {
		_ = os.Chtimes(dst, st.ModTime(), st.ModTime())
	}
}

// mtime – p.stat().st_mtime (float Python: секунды + наносекунды * 1e-9).
func mtime(p string) float64 {
	st, err := os.Stat(p)
	throw(err)
	t := st.ModTime()
	return float64(t.Unix()) + float64(t.Nanosecond())*1e-9
}

// canvasMeta – _meta: сводка холста | nil.
func canvasMeta(name string) canon.Obj {
	v, ok := readJSON(filepath.Join(canvasesDir(), name+".meta.json"))
	if !ok {
		return nil
	}
	o, isObj := v.(canon.Obj)
	if !isObj {
		py.Throw("AttributeError", "'"+pyTypeName(v)+"' object has no attribute 'get'")
	}
	return o
}

// specOf – _spec_of: спецификация холста: файл, по которому его собрали, иначе копия в сводке (холст quick).
func specOf(meta canon.Obj) any {
	if sp := get(meta, "spec"); truthy(sp) {
		if v, ok := readJSON(canon.PyStr(sp)); ok {
			return v
		}
	}
	return get(meta, "cspec")
}

func strsSet(v any) map[string]bool {
	out := map[string]bool{}
	if l, ok := v.([]any); ok {
		for _, x := range l {
			out[canon.PyStr(x)] = true
		}
	}
	return out
}

func sortedDiff(a, b map[string]bool) []any {
	var out []string
	for k := range a {
		if !b[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	res := make([]any, len(out))
	for i, s := range out {
		res[i] = s
	}
	return res
}

// canvasDiff – _diff: что изменилось в форме после пересборки: скрыто, показано, стало неизвестным, решилось.
func canvasDiff(prev, cur any) canon.Obj {
	if !truthy(prev) {
		return canon.Obj{}
	}
	a, b := orObj(get(prev, "inputs")), orObj(get(cur, "inputs"))
	ha, hb := strsSet(get(a, "hidden")), strsSet(get(b, "hidden"))
	ua, ub := strsSet(get(a, "unknown")), strsSet(get(b, "unknown"))
	return canon.O("hidden", sortedDiff(hb, ha), "shown", sortedDiff(ha, hb), "unknown", sortedDiff(ub, ua),
		"decided", sortedDiff(ua, ub))
}

func orObj(v any) any {
	if truthy(v) {
		return v
	}
	return canon.Obj{}
}

func toForms(v any) forms.D {
	if d, ok := forms.FromJSON(v).(forms.D); ok {
		return d
	}
	return nil
}

// rebuild – rebuild: холст с параметрами лаборатории → {"name": куда записан, "took", "errors", "warns", "diff"}.
func (s *Server) rebuild(name string, lab canon.Obj) canon.Obj {
	meta := canvasMeta(name)
	if meta == nil {
		py.Throw("ValueError", "нет сводки холста – соберите его engine.forms.cli build или quick")
	}
	cspec := specOf(meta)
	if !truthy(cspec) {
		py.Throw("ValueError", "нет спецификации холста – пересоберите его engine.forms.cli build или quick")
	}
	edited := truthy(get(meta, "edited_at")) &&
		canon.PyStr(get(meta, "edited_at")) > canon.PyStr(orStr(get(meta, "built_at")))
	target := name
	if edited && !strings.HasSuffix(name, "-inputs") {
		target = name + "-inputs"
	}
	var collect []forms.D
	t0 := time.Now()
	var nodes forms.L
	var report []string
	func() {
		s.work.Lock()
		defer s.work.Unlock()
		nodes, report = forms.BuildCanvas(forms.ApplyLab(toForms(cspec), toForms(lab)), false, &collect, s.cache())
	}()
	took := math.Round(time.Since(t0).Seconds()*10) / 10
	errs, warns := forms.Validate(nodes, true)
	prev := map[string]any{}
	for _, c := range listOf(get(meta, "inputs")) {
		prev[canon.PyRepr(get(c, "index"))] = c
	}
	out := filepath.Join(canvasesDir(), target+".json")
	if fileExists(out) {
		copyHistory(out, filepath.Join(canvasesDir(), ".history"), target)
	}
	writeText(out, canon.PyDumps(forms.Canon(nodes), false))
	coll := make([]any, len(collect))
	for i, c := range collect {
		coll[i] = forms.Canon(c)
	}
	nm := append(canon.Obj{}, meta...)
	nm = setObj(nm, "built_at", nowISO())
	nm = setObj(nm, "errors", strsAny(errs))
	nm = setObj(nm, "warns", strsAny(warns))
	nm = setObj(nm, "report", strsAny(report))
	nm = setObj(nm, "inputs", coll)
	nm = setObj(nm, "lab", lab)
	nm = setObj(nm, "took", took)
	if target != name {
		nm = delObj(nm, "edited_at")
	}
	writeText(filepath.Join(canvasesDir(), target+".meta.json"), dumpsIndent1(nm))
	png := filepath.Join(canvasesDir(), target+".png")
	if fileExists(png) { // превью агента – в тон холсту, но не задерживая ответ
		go func() {
			_ = catch(func() { _ = os.WriteFile(png, forms.PicturePNG(forms.Render(nodes, 20, nil)), 0o644) })
		}()
	}
	diff := canon.Obj{}
	for _, c := range coll {
		ix := get(c, "index")
		diff = setObj(diff, canon.PyStr(ix), canvasDiff(prev[canon.PyRepr(ix)], c))
	}
	return canon.O("name", target, "took", took, "errors", int64(len(errs)), "warns", int64(len(warns)), "diff", diff)
}

func orStr(v any) any {
	if truthy(v) {
		return v
	}
	return ""
}

func strsAny(xs []string) []any {
	out := make([]any, len(xs))
	for i, x := range xs {
		out[i] = x
	}
	return out
}

func listOf(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	return nil
}

func delObj(o canon.Obj, k string) canon.Obj {
	out := canon.Obj{}
	for _, kv := range o {
		if kv.K != k {
			out = append(out, kv)
		}
	}
	return out
}

// saveInputs – save_inputs: параметры лаборатории → в спецификацию холста; прежняя – в .history/.
func (s *Server) saveInputs(name string) canon.Obj {
	meta := canvasMeta(name)
	if meta == nil {
		py.Throw("ValueError", "нет сводки холста")
	}
	cspec := specOf(meta)
	if !truthy(cspec) {
		py.Throw("ValueError", "нет спецификации холста")
	}
	cs := forms.Canon(forms.ApplyLab(toForms(cspec), toForms(orObj(get(meta, "lab")))))
	p := filepath.Join(specsDir(), name+".spec.json")
	if sp := get(meta, "spec"); truthy(sp) && fileExists(canon.PyStr(sp)) {
		p = canon.PyStr(sp)
	}
	if fileExists(p) {
		stem := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		copyHistory(p, filepath.Join(filepath.Dir(p), ".history"), stem)
	}
	throw(os.MkdirAll(filepath.Dir(p), 0o755))
	writeText(p, dumpsIndent1(cs))
	meta = setObj(meta, "spec", p)
	meta = setObj(meta, "cspec", cs)
	meta = setObj(meta, "lab", canon.Obj{})
	writeText(filepath.Join(canvasesDir(), name+".meta.json"), dumpsIndent1(meta))
	return canon.O("spec", p)
}

// createCanvas – create_canvas: новый пустой холст: имя – из времени, заголовок – из запроса, конфигурация – по
// умолчанию.
func (s *Server) createCanvas(body any) canon.Obj {
	name := "new-" + time.Now().Format("0102-150405")
	throw(os.MkdirAll(canvasesDir(), 0o755))
	writeText(filepath.Join(canvasesDir(), name+".json"), []byte("[]"))
	title := py.Strip(canon.PyStr(orStr(get(body, "title"))))
	if title == "" {
		title = "Новый холст"
	}
	meta := canon.O("title", title, "repo", s.DefaultRepo(), "built_at", nowISO(), "errors", []any{},
		"warns", []any{}, "report", []any{})
	writeText(filepath.Join(canvasesDir(), name+".meta.json"), dumpsIndent1(meta))
	return canon.O("name", name)
}

// canvasRepo – canvas_repo: конфигурация холста: у холста агента – repo спецификации, у нового – из сводки, иначе
// – конфигурация формы из мастера на холсте, иначе по умолчанию.
func (s *Server) canvasRepo(name string) string {
	meta := canvasMeta(name)
	repo := get(meta, "repo")
	if !truthy(repo) {
		repo = get(orObj(specOf(meta)), "repo")
	}
	if !truthy(repo) && fileExists(filepath.Join(canvasesDir(), name+".json")) {
		var nodes []any
		if v, err := os.ReadFile(filepath.Join(canvasesDir(), name+".json")); err == nil {
			if x, err := canon.ParsePy(string(v)); err == nil {
				nodes, _ = x.([]any)
			}
		}
		for _, n := range nodes {
			if r := get(orObj(get(orObj(get(n, "data")), "config")), "repo"); truthy(r) {
				repo = r
				break
			}
		}
	}
	if truthy(repo) {
		return canon.PyStr(repo)
	}
	return s.DefaultRepo()
}

// configTitle – wizard.config_title: {name, version} конфигурации из реестра приложения; нет её там – пустые строки.
func (s *Server) configTitle(name string) canon.Obj {
	rows, err := s.Configurations()
	if err != nil {
		if t, _ := errText(err); t != "SourceError" {
			throw(err)
		}
	}
	var row any
	for _, r := range rows {
		if rs, ok := get(r, "repo").(string); ok && rs == name {
			row = r
			break
		}
	}
	n, v := get(row, "name"), get(row, "version")
	if row == nil || !hasKey(row, "name") {
		n = ""
	}
	if row == nil || !hasKey(row, "version") {
		v = ""
	}
	return canon.O("name", n, "version", v)
}

func hasKey(o any, k string) bool {
	if x, ok := o.(canon.Obj); ok {
		_, has := x.Get(k)
		return has
	}
	return false
}

// canvasMetaRow – canvas_meta: строка списка холстов.
func canvasMetaRow(p string) canon.Obj {
	metaP := strings.TrimSuffix(p, ".json") + ".meta.json"
	meta := canon.Obj{}
	if v, ok := readJSON(metaP); ok {
		if o, isObj := v.(canon.Obj); isObj {
			meta = o
		} else {
			py.Throw("AttributeError", "'"+pyTypeName(v)+"' object has no attribute 'get'")
		}
	}
	var nodes any = []any{}
	if b, err := os.ReadFile(p); err == nil {
		if v, err := canon.ParsePy(string(b)); err == nil {
			nodes = v
		}
	}
	n, nf := 0, 0
	switch x := nodes.(type) {
	case []any:
		n = len(x)
		for _, nd := range x {
			if _, ok := nd.(canon.Obj); !ok {
				py.Throw("AttributeError", "'"+pyTypeName(nd)+"' object has no attribute 'get'")
			}
			if canon.PyStr(get(nd, "type")) == "form" && get(nd, "type") != nil && !truthy(get(nd, "parentId")) {
				nf++
			}
		}
	case canon.Obj:
		n = len(x)
	case string:
		n = py.Len(x)
	default:
		py.Throw("TypeError", "object of type '"+pyTypeName(nodes)+"' has no len()")
	}
	dflt := func(k string, d any) any {
		if v, ok := meta.Get(k); ok {
			return v
		}
		return d
	}
	stem := strings.TrimSuffix(filepath.Base(p), ".json")
	return canon.O("name", stem, "title", dflt("title", ""), "requirement", dflt("requirement", ""),
		"mtime", mtime(p), "built_at", get(meta, "built_at"), "edited_at", get(meta, "edited_at"),
		"nodes", int64(n), "forms", int64(nf), "errors", dflt("errors", []any{}), "warns", dflt("warns", []any{}),
		"report", dflt("report", []any{}), "inputs", truthy(get(meta, "inputs")))
}

// canvasName – _name: имя холста из пути; не имя – 400 «bad name».
func (s *Server) canvasName(w http.ResponseWriter, part string) (string, bool) {
	name := unquotePlus(strings.ReplaceAll(part, "+", "%2B"))
	if reName.Match(name) == nil {
		s.send(w, 400, canon.O("error", "bad name"), "")
		return "", false
	}
	return name, true
}

// canvasesGet – do_GET холстов: список, параметры форм, узлы и превью.
func (s *Server) canvasesGet(w http.ResponseWriter, path string) bool {
	if path == "/api/canvases" {
		throw(os.MkdirAll(canvasesDir(), 0o755))
		ents, err := os.ReadDir(canvasesDir())
		throw(err)
		items := []any{}
		for _, e := range ents {
			n := e.Name()
			if !strings.HasSuffix(n, ".json") || strings.HasSuffix(n, ".meta.json") || strings.HasPrefix(n, ".") {
				continue
			}
			items = append(items, canvasMetaRow(filepath.Join(canvasesDir(), n)))
		}
		s.send(w, 200, items, "")
		return true
	}
	if m := reCanvasInput.Match(path); m != nil {
		name, ok := s.canvasName(w, m.Group(1))
		if !ok {
			return true
		}
		meta := canvasMeta(name)
		if meta == nil {
			s.notFound(w)
			return true
		}
		s.send(w, 200, canon.O("forms", orList(get(meta, "inputs")), "lab", orObj(get(meta, "lab")),
			"spec", orStr(get(meta, "spec")), "rebuildable", truthy(specOf(meta)), "took", get(meta, "took"),
			"built_at", get(meta, "built_at")), "")
		return true
	}
	if m := reCanvasFile.Match(path); m != nil {
		name, ok := s.canvasName(w, m.Group(1))
		if !ok {
			return true
		}
		png, _ := m.GroupOK(2)
		ext, ctype := ".json", "application/json"
		if png != "" {
			ext, ctype = ".png", "image/png"
		}
		b, err := os.ReadFile(filepath.Join(canvasesDir(), name+ext))
		if err != nil {
			s.notFound(w)
			return true
		}
		s.send(w, 200, b, ctype)
		return true
	}
	return false
}

func orList(v any) any {
	if truthy(v) {
		return v
	}
	return []any{}
}

// canvasPut – do_PUT: сохранить правки из редактора (прежняя версия – в .history/).
func (s *Server) canvasPut(w http.ResponseWriter, path string, raw []byte) {
	m := reCanvasOne.Match(path)
	if m == nil || s.Only != "" {
		s.notFound(w)
		return
	}
	name, ok := s.canvasName(w, m.Group(1))
	if !ok {
		return
	}
	nodes, err := bodyJSON(raw)
	throw(err)
	l, isList := nodes.([]any)
	if !isList {
		s.send(w, 400, canon.O("error", "ожидается массив узлов"), "")
		return
	}
	throw(os.MkdirAll(canvasesDir(), 0o755))
	p := filepath.Join(canvasesDir(), name+".json")
	if fileExists(p) {
		copyHistory(p, filepath.Join(canvasesDir(), ".history"), name)
	}
	writeText(p, canon.PyDumps(l, false))
	metaP := filepath.Join(canvasesDir(), name+".meta.json")
	meta := canon.Obj{}
	if v, ok := readJSON(metaP); ok {
		meta, _ = v.(canon.Obj)
	}
	nl, _ := forms.FromJSON(l).(forms.L)
	errs, warns := forms.Validate(nl, false)
	meta = setObj(meta, "edited_at", nowISO())
	meta = setObj(meta, "errors", strsAny(errs))
	meta = setObj(meta, "warns", strsAny(warns))
	writeText(metaP, dumpsIndent1(meta))
	s.send(w, 200, canon.O("mtime", mtime(p)), "")
}

// bodyJSON – _body: json.loads(тело or b"null").
func bodyJSON(raw []byte) (any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	return canon.ParsePy(string(raw))
}

func (s *Server) cache() *forms.CanvasCache {
	s.cacheOnce.Do(func() { s.canvasCache = forms.NewCanvasCacheLRU(canvasLRU) })
	return s.canvasCache
}

// handled – ответ ручки POST: исключение – 400 для типов bad, иначе 500 «Тип: текст».
func (s *Server) answer(w http.ResponseWriter, f func() (int, any), bad ...string) {
	var code int
	var out any
	err := catch(func() { code, out = f() })
	if err != nil {
		t, msg := errText(err)
		if t == "SourceError" || isValueError(t) || strIn(t, bad) {
			s.send(w, 400, canon.O("error", msg), "")
		} else {
			s.send(w, 500, canon.O("error", t+": "+msg), "")
		}
		return
	}
	s.send(w, code, out, "")
}

func strIn(s string, xs []string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// isValueError – исключение – ValueError или его наследник у Python (except ValueError его ловит).
func isValueError(t string) bool {
	return t == "ValueError" || t == "JSONDecodeError" || t == "UnicodeDecodeError" || t == "UnicodeEncodeError"
}

func errOf(o any) bool { return truthy(get(o, "error")) }

func codeOf(o any) int {
	if errOf(o) {
		return 409
	}
	return 200
}

// formsPost – do_POST: ручки мастера, записей, холстов и проверки узлов.
func (s *Server) formsPost(w http.ResponseWriter, path string, raw []byte) {
	if m := reRecordsAct.Match(path); m != nil {
		// форма владельца набора – свой сеанс: исполнение не держит сборку
		var code int
		var out any
		err := catch(func() {
			b, err := bodyJSON(raw)
			throw(err)
			body := orObj(b)
			str := func(k string) string { return canon.PyStr(orStr(get(body, k))) }
			var o forms.D
			switch m.Group(1) {
			case "open":
				o = forms.RecordsOpen(str("token"))
			case "act":
				o = forms.RecordsAct(str("sid"), toForms(orObj(get(body, "action"))))
			case "parts":
				o = forms.RecordsParts(str("sid"))
			case "can":
				o = forms.RecordsCan(str("sid"))
			default:
				o = forms.RecordsClose(str("sid"))
			}
			out = forms.Canon(o)
			code = codeOf(out)
		})
		if err != nil {
			t, msg := errText(err)
			s.send(w, 500, canon.O("error", t+": "+msg), "")
			return
		}
		s.send(w, code, out, "")
		return
	}
	body := func() any {
		b, err := bodyJSON(raw)
		throw(err)
		return orObj(b)
	}
	switch path {
	case "/api/config/suggest":
		s.answer(w, func() (int, any) {
			b := body()
			if s.Only != "" {
				// открытый экземпляр модель не зовёт: подбор – только готовый из кеша ({**body, "cached": True})
				o, ok := b.(canon.Obj)
				if !ok {
					throw(py.Raise("TypeError", "'%s' object is not a mapping", pyTypeName(b)))
				}
				b = append(append(canon.Obj{}, o...), canon.KV{K: "cached", V: true}) // get – последнее значение ключа
			}
			return 200, s.configSuggest(b)
		}, "LlmError")
		return
	case "/api/config/cell/brief":
		s.answer(w, func() (int, any) {
			out := s.configCellBrief(body())
			return codeOf(out), out
		}, "LlmError")
		return
	case "/api/config/sheet/reach":
		s.answer(w, func() (int, any) { return 200, s.configSheetReach(body()) })
		return
	case "/api/config/cell/scope":
		s.answer(w, func() (int, any) { return 200, s.configCellScope(body()) })
		return
	case "/api/config/cell":
		s.answer(w, func() (int, any) {
			b := toForms(body())
			s.work.Lock()
			defer s.work.Unlock()
			rn, base, form, answers, element, cell, profile := forms.CellsArgs(b)
			return 200, forms.Canon(forms.CellsRun(rn, base, form, answers, element, cell, profile, ""))
		})
		return
	case "/api/config/build":
		s.answer(w, func() (int, any) { return 200, s.configBuild(body()) }, forms.PatchError)
		return
	case "/api/canvases":
		s.answer(w, func() (int, any) { return 200, s.createCanvas(body()) }, forms.PatchError)
		return
	}
	if m := reCanvasAct.Match(path); m != nil {
		name, ok := s.canvasName(w, m.Group(1))
		if !ok {
			return
		}
		s.answer(w, func() (int, any) {
			b := body()
			if m.Group(2) == "rebuild" {
				lab, _ := orObj(get(b, "lab")).(canon.Obj)
				return 200, s.rebuild(name, lab)
			}
			return 200, s.saveInputs(name)
		}, forms.PatchError)
		return
	}
	if path != "/api/validate" {
		s.notFound(w)
		return
	}
	nodes, err := bodyJSON(raw)
	throw(err)
	l, _ := nodes.([]any)
	nl, _ := forms.FromJSON(orAnyList(l)).(forms.L)
	errs, warns := forms.Validate(nl, false)
	s.send(w, 200, canon.O("errors", strsAny(errs), "warns", strsAny(warns)), "")
}

func orAnyList(l []any) []any {
	if l == nil {
		return []any{}
	}
	return l
}

// configSuggest – config_suggest.
func (s *Server) configSuggest(b any) any {
	repo, base, form := bstr(b, "repo"), bstr(b, "base"), bstr(b, "form")
	answers := toForms(orObj(get(b, "answers")))
	o := buildOpts(b) // сверх оракула: с данными базы клиента – без кеша подбора на диске
	if truthy(get(b, "cached")) {
		// только готовый из кеша – без счёта и без замка сборки
		return forms.Canon(forms.SuggestCachedWith(repo, base, form, answers, o))
	}
	var profile forms.D
	if truthy(get(b, "profile")) {
		profile = toForms(get(b, "profile"))
	}
	s.work.Lock()
	defer s.work.Unlock()
	return forms.Canon(forms.SuggestRunWith(repo, base, form, answers, s.cache(),
		func(system, user string, schema any, model, effort, title string) (canon.Obj, error) {
			return s.llm().Call(system, user, schema, model, effort, title)
		}, profile, o))
}

func bstr(b any, k string) string { return canon.PyStr(orStr(get(b, k))) }

// scopeLocked – _scope_off_lock: у Go переворот – под замком сборки (как у Python без fork: дочерних процессов
// у Go нет, кеши процесса общие).
func (s *Server) scopeLocked(repoName, base, form string, answers forms.D, key, element string, profile forms.D,
	sessionDate string) *forms.ScopeGot {
	s.work.Lock()
	defer s.work.Unlock()
	return forms.SettingScope(repoName, base, form, answers, key, element, profile, sessionDate)
}

// configCellScope – config_cell_scope: на что влияет каждая настройка → {"scopes": {вопрос: слова}}.
func (s *Server) configCellScope(b any) any {
	cell := "0:0"
	if c := get(b, "cell"); truthy(c) {
		cell = canon.PyStr(c)
	}
	ps := strings.Split(cell, ":")
	if len(ps) > 2 {
		ps = ps[:2]
	}
	rc := make([]int, 0, 2)
	for _, x := range ps {
		n, err := pyInt(x)
		throw(err)
		rc = append(rc, n)
	}
	if len(rc) < 2 {
		py.Throw("ValueError", "not enough values to unpack (expected 2, got "+strconv.Itoa(len(rc))+")")
	}
	repoName, base, form := bstr(b, "repo"), bstr(b, "base"), bstr(b, "form")
	answers := toForms(orObj(get(b, "answers")))
	profile := toForms(get(b, "profile"))
	if !truthy(get(b, "profile")) {
		profile = nil
	}
	out := canon.Obj{}
	for _, key := range listOf(orList(get(b, "keys"))) {
		got := s.scopeLocked(repoName, base, form, answers, canon.PyStr(key), bstr(b, "element"), profile, "")
		out = setObj(out, canon.PyStr(key), forms.SettingScopeWords(got, [2]int{rc[0], rc[1]}))
	}
	return canon.O("scopes", out)
}

// configSheetReach – config_sheet_reach: меняет ли значение вопроса лист → {"reach": {вопрос: true | false | null}}.
func (s *Server) configSheetReach(b any) any {
	repoName, base, form := bstr(b, "repo"), bstr(b, "base"), bstr(b, "form")
	answers := toForms(orObj(get(b, "answers")))
	var profile forms.D
	if truthy(get(b, "profile")) {
		profile = toForms(get(b, "profile"))
	}
	var keys []string
	for _, k := range listOf(orList(get(b, "keys"))) {
		keys = append(keys, canon.PyStr(k))
	}
	var out forms.D
	func() {
		s.work.Lock()
		defer s.work.Unlock()
		out = forms.SheetReach(repoName, base, form, answers, keys, false, profile, "", nil)
	}()
	if truthy(get(b, "flip")) {
		var none []string
		for _, k := range out.Keys() {
			if v, _ := out.Get(k); v == nil {
				none = append(none, k)
			}
		}
		for _, key := range none {
			got := forms.SheetReach(repoName, base, form, answers, []string{key}, true, profile, "", s.scopeLocked)
			for k, v := range got.All() {
				out.Set(k, v)
			}
		}
	}
	return canon.O("reach", forms.Canon(out))
}

// configCellBrief – config_cell_brief: сборка – под замком сборки, модель – без него.
func (s *Server) configCellBrief(b any) any {
	body := toForms(b)
	var repo *source.Repo
	var out, chk forms.D
	var system, user string
	func() {
		s.work.Lock()
		defer s.work.Unlock()
		repo, out, system, user, chk = forms.CellsPrepare(body)
	}()
	if truthy(forms.Get(out, "dcs")) {
		// лист отчёта на СКД – шаги по схеме и запросу, без модели
		return forms.Canon(forms.DcsBrief(out))
	}
	if repo == nil {
		// текст макета – от данных не зависит; иначе – почему не объяснить
		if truthy(forms.Get(out, "static")) {
			return canon.O("static", true)
		}
		e := forms.Get(out, "error")
		if !truthy(e) {
			e = "лист не сформирован"
		}
		return canon.O("error", forms.Canon(e))
	}
	return s.cellsBrief(repo, system, user, chk, truthy(get(b, "fresh")))
}

// configBuild – config_build: сборка мастера и строка журнала сборок.
func (s *Server) configBuild(b any) any {
	repoName, base, form := bstr(b, "repo"), bstr(b, "base"), bstr(b, "form")
	answers := toForms(orObj(get(b, "answers")))
	var profile forms.D
	if truthy(get(b, "profile")) {
		profile = toForms(get(b, "profile"))
	}
	s.work.Lock()
	defer s.work.Unlock()
	// сверх оракула (base.Ext): данные базы клиента, запрос данных базы, опции и параметры сеанса тенанта в профиле
	out := forms.BuildWith(repoName, base, form, answers, s.cache(), profile, "", buildOpts(b))
	o, _ := b.(canon.Obj)
	warmJournal(o) // что пересобрать прогреву после выката кода
	return forms.Canon(out)
}
