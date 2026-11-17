// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/bsl.py: модуль → процедуры (Module, Proc), кеши разбора, оператор «Выполнить Строка».
//
// Для интерпретатора: ModuleOf(текст, происхождение, exec) – модуль из кеша процесса (NewModule – без кеша);
// Module.Procs (порядок модуля), Module.Proc(ключ), Vars, VarDirs; Proc.AST() – дерево (ast.go), Proc.Locals(),
// Proc.Export(); NewProc – своя копия процедуры с пустым кешем (копия – NewProc(..., p.Exec)); Expression(текст) и
// Statements(текст, exec) – код строкой (Вычислить, Выполнить). exec – EXEC_OPERATOR["on"] прогона (Rt.Mech.Exec):
// разбирать ли «Выполнить Строка» без скобок; он входит в ключ кешей и хранится в Module.Exec и Proc.Exec, поэтому
// прогоны с разным флагом не делят деревьев, а внутри прогона результат – как в Python после set_mech("exec")
// со сбросом кешей. Ошибка разбора – *Error (BslError); *PyError – исключение Python, которое разбор не ловит
// (уходит выше). Всё потокобезопасно; деревья и срезы из кешей общие – не менять.
package bsl

import (
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
	"unsafe"

	"github.com/1yes-pro/engine/internal/py"
)

// Directives – директивы компиляции модуля формы → где исполняется и есть ли контекст формы (DIRECTIVES).
var Directives = map[string]string{
	"наклиенте": "client", "atclient": "client", "насервере": "server", "atserver": "server",
	"насерверебезконтекста": "nocontext", "atservernocontext": "nocontext",
	"наклиентенасерверебезконтекста": "nocontext", "atclientatservernocontext": "nocontext",
	"наклиентенасервере": "both", "atclientatserver": "both",
}

// Annot – аннотация над заголовком: Key – имя в нижнем регистре, Arg – аргумент &Имя("Арг") (HasArg – он есть; в
// Python нет – None).
type Annot struct {
	Key    string
	Arg    string
	HasArg bool
	// Cut – только Go (проверка компиляции, rt/ext_compile_weave.go): строка – хвост строки текста, начало которой
	// за окном 600 символов (часто – комментарий, «//   ... &Параметр ...»); в Python – та же аннотация
	Cut bool
}

// Canon – кортеж Python (имя, аргумент | None).
func (a Annot) Canon() any {
	if a.HasArg {
		return []any{a.Key, a.Arg}
	}
	return []any{a.Key, nil}
}

// Proc – процедура или функция модуля: заголовок сразу, тело – при первом AST (разбор потокобезопасен, результат и
// ошибка кешируются).
type Proc struct {
	Name   string
	Key    string // имя в нижнем регистре
	Annots []Annot
	Text   string // от начала строки заголовка до конца строки КонецПроцедуры
	Line   int    // строка заголовка в модуле
	Origin string
	Exec   bool // разбирать ли «Выполнить Строка» без скобок (EXEC_OPERATOR["on"] прогона)
	// InPP – только Go (проверка компиляции, rt/ext_compile.go): заголовок – внутри #Если между процедурами, которое
	// платформа может не компилировать (ppSkip); обёртка модуля «#Если Сервер Или ... Тогда» – не в счёт
	InPP bool
	// InIf – только Go (rt/ext_compile_ctx.go): заголовок – внутри любого #Если между процедурами, и обёртки модуля тоже
	InIf bool
	// Far – только Go (Dirs): аннотации над заголовком без предела окна, если окно Annots (600 символов, как у Python)
	// кончилось в комментариях и пустых строках над ним; nil – те же, что Annots
	Far []Annot

	exportOnce sync.Once
	export     bool
	astOnce    sync.Once
	ast        *ProcAST
	astErr     error
	localsOnce sync.Once
	locals     []string
}

// Dirs – аннотации над заголовком для проверок только Go: Far, если окно Annots их обрезало, иначе Annots.
func (p *Proc) Dirs() []Annot {
	if p.Far != nil {
		return p.Far
	}
	return p.Annots
}

// NewProc – bsl.Proc(name, annots, text, line, origin) при EXEC_OPERATOR["on"] = exec: процедура со своим (пустым)
// кешем разбора.
func NewProc(name string, annots []Annot, text string, line int, origin string, exec bool) *Proc {
	return &Proc{Name: name, Key: lower(name), Annots: annots, Text: text, Line: line, Origin: origin, Exec: exec}
}

// NewProcAST – процедура с готовым разбором (срез процедуры: part._ast, part._locals, part._export Python):
// разбор – ast, ошибки разбора нет, локальных переменных нет, экспортная. Текст не разбирается.
func NewProcAST(name string, annots []Annot, text string, line int, origin string, exec bool, ast *ProcAST) *Proc {
	p := NewProc(name, annots, text, line, origin, exec)
	p.astOnce.Do(func() { p.ast = ast })
	p.localsOnce.Do(func() { p.locals = []string{} })
	p.exportOnce.Do(func() { p.export = true })
	return p
}

// Export – Экспорт после закрывающей скобки параметров заголовка.
func (p *Proc) Export() bool {
	p.exportOnce.Do(func() { p.export = isExport(p.Text) })
	return p.export
}

// AST – (параметры, тело); ошибка разбора – *Error (BslError), *PyError – исключение Python, которое разбор не ловит.
// Режим «Выполнить Строка» – p.Exec (в Python – флаг на момент первого вызова; в прогоне он не меняется).
func (p *Proc) AST() (*ProcAST, error) {
	p.astOnce.Do(func() { p.ast, p.astErr = ParseProc(p.Text, p.Line, p.Exec) })
	return p.ast, p.astErr
}

// Locals – имена, которые процедура присваивает (присваивание имени, переменная цикла, Перем), в нижнем регистре,
// по возрастанию: у платформы это её локальные переменные (если имя не свойство модуля), до присваивания –
// Неопределено. Срез общий – не менять.
func (p *Proc) Locals() ([]string, error) {
	ast, err := p.AST()
	if err != nil {
		return nil, err
	}
	p.localsOnce.Do(func() { p.locals = Locals(ast.Body) })
	return p.locals, nil
}

// Locals – имена, которые присваивает тело (Proc.locals), по возрастанию.
func Locals(body Block) []string {
	set := map[string]struct{}{}
	walkLocals(body, set)
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func walkLocals(b Block, out map[string]struct{}) {
	for _, s := range b {
		switch x := s.(type) {
		case *Set:
			if n, ok := x.Target.(*N); ok {
				out[n.Key] = struct{}{}
			}
		case *Each:
			out[x.Var] = struct{}{}
			walkLocals(x.Body, out)
		case *For:
			out[x.Var] = struct{}{}
			walkLocals(x.Body, out)
		case *Var:
			for _, n := range x.Names {
				out[n] = struct{}{}
			}
		case *If:
			for _, br := range x.Branches {
				walkLocals(br.Body, out)
			}
			walkLocals(x.Else, out)
		case *While:
			walkLocals(x.Body, out)
		case *Try:
			walkLocals(x.Body, out)
			walkLocals(x.Except, out)
		}
	}
}

// Module – процедуры модуля (в порядке первого появления ключа) и переменные модуля (Перем вне процедур).
type Module struct {
	Origin string
	Exec   bool // флаг «Выполнить Строка» его процедур (Proc.Exec)
	Procs  []*Proc
	// Vars – переменные модуля в нижнем регистре, в порядке текста (с повторами, как в Python).
	Vars []string
	// VarDirs – переменная модуля → директива компиляции над Перем (в нижнем регистре; "" – нет), первая встреча.
	VarDirs map[string]string
	byKey   map[string]*Proc
}

// Proc – процедура по ключу (имя в нижнем регистре); nil – нет.
func (m *Module) Proc(key string) *Proc { return m.byKey[key] }

// NewModule – Module(text, origin) без кеша процесса, процедуры – с флагом exec. Заголовки и Перем модуля ищутся только между процедурами: тело
// просматривает один поиск конца процедуры (модули конфигурации – десятки миллионов символов на форму).
func NewModule(text, origin string, exec bool) *Module {
	m := &Module{Origin: origin, Exec: exec, VarDirs: map[string]string{}, byKey: map[string]*Proc{}}
	var gaps [][2]int
	pos, line := 0, 1
	var pp []bool
	hs, ns, ne, ok := searchHead(text, 0)
	for ok {
		ee, found := searchEnd(text, ne)
		if !found {
			break
		}
		line += strings.Count(text[pos:hs], "\n")
		pp = ppStack(text[pos:hs], pp)
		annots, open := annotsAbove(text, hs)
		p := NewProc(text[ns:ne], annots, text[hs:ee], line, origin, exec)
		if open {
			p.Far = annotsFar(text, hs, annots)
		}
		p.InPP = slices.Contains(pp, true)
		p.InIf = len(pp) > 0
		if _, dup := m.byKey[p.Key]; !dup {
			m.byKey[p.Key] = p
			m.Procs = append(m.Procs, p)
		}
		gaps = append(gaps, [2]int{pos, hs})
		line += strings.Count(text[hs:ee], "\n")
		pos = ee
		hs, ns, ne, ok = searchHead(text, pos)
	}
	gaps = append(gaps, [2]int{pos, len(text)})
	for _, g := range gaps {
		for p := lineStart(text, g[0]); p >= 0 && p < g[1]; p = nextLine(text, p) {
			start, gs, ge, ok := matchVars(text[:g[1]], p)
			if !ok {
				continue
			}
			var names []string
			for _, v := range strings.Split(text[gs:ge], ",") {
				if v = py.Strip(v); v != "" {
					names = append(names, lower(stripExport(v)))
				}
			}
			m.Vars = append(m.Vars, names...)
			d := ""
			annots, _ := annotsAbove(text, start)
			for _, a := range annots {
				if _, ok := Directives[a.Key]; ok {
					d = a.Key
					break
				}
			}
			for _, v := range names {
				if _, ok := m.VarDirs[v]; !ok {
					m.VarDirs[v] = d
				}
			}
		}
	}
	return m
}

// ppStack – #Если, открытые после текста между процедурами (только Go, Proc.InPP): по уровню – пропускать ли его код
// (ppSkip; ветки #ИначеЕсли и #Иначе – всегда).
func ppStack(gap string, stack []bool) []bool {
	for i := strings.IndexByte(gap, '#'); i >= 0; {
		j := i - 1
		for j >= 0 && (gap[j] == ' ' || gap[j] == '\t') {
			j--
		}
		if j < 0 || gap[j] == '\n' || gap[j] == '\r' {
			end := strings.IndexByte(gap[i:], '\n')
			if end < 0 {
				end = len(gap) - i
			}
			w := lower(strings.TrimLeft(gap[i+1:i+end], " \t")) // «# Если» с пробелом платформа принимает
			switch {
			case strings.HasPrefix(w, "конецесли") || strings.HasPrefix(w, "endif"):
				if len(stack) > 0 {
					stack = stack[:len(stack)-1]
				}
			case strings.HasPrefix(w, "иначеесли") || strings.HasPrefix(w, "elsif") || strings.HasPrefix(w, "иначе") ||
				strings.HasPrefix(w, "else"):
				if len(stack) > 0 {
					stack[len(stack)-1] = true
				}
			case strings.HasPrefix(w, "если") || strings.HasPrefix(w, "if"):
				stack = append(stack, ppSkip(w))
			}
		}
		k := strings.IndexByte(gap[i+1:], '#')
		if k < 0 {
			break
		}
		i += 1 + k
	}
	return stack
}

// ppSkip – код под «#Если условие Тогда» (w – строка в нижнем регистре после «#») платформа может не компилировать:
// условие – не «Контекст Или Контекст ...» с контекстом «Сервер» (обёртка модулей объекта и менеджера
// «#Если Сервер Или ТолстыйКлиентОбычноеПриложение Или ВнешнееСоединение Тогда» компилируется на сервере; «И», «Не» и
// условия без сервера – нет). Условие, истинное и на сервере, и в тонком клиенте (ppBoth: «Не МобильныйАвтономныйСервер»),
// – тоже компилируется.
func ppSkip(w string) bool {
	if ppBoth(w) {
		return false
	}
	words := strings.FieldsFunc(w, func(r rune) bool { return !py.IsWord(r) })
	server := false
	for _, x := range words[1:] {
		switch {
		case x == "тогда" || x == "then":
			return !server
		case x == "сервер" || x == "server":
			server = true
		case x == "или" || x == "or" || ppContexts[x]:
		default:
			return true
		}
	}
	return true
}

// ppServer, ppThin – символы препроцессора, истинные на сервере и в тонком клиенте (прочие из ppContexts – ложь).
var (
	ppServer = map[string]bool{"сервер": true, "server": true, "насервере": true, "atserver": true}
	ppThin   = map[string]bool{"клиент": true, "client": true, "тонкийклиент": true, "thinclient": true,
		"наклиенте": true, "atclient": true}
)

// ppBoth – условие «#Если ... Тогда» (w – строка в нижнем регистре после «#») истинно и на сервере, и в тонком клиенте:
// код под ним 1С компилирует в обоих (черновик SDD D0 на ERP 2.6, 03.11: модуль объекта под «#Если Не
// МобильныйАвтономныйСервер Тогда» – 13 ошибок CheckConfig, проверка его не судила; проба 112 – и «Не ВебКлиент»,
// «Не (ВебКлиент Или МобильныйКлиент)»). Истинное только на сервере (Не ТонкийКлиент) 1С тоже компилирует, но в модуле
// формы и клиентском общем это другой контекст – не судим. Слово не из символов препроцессора или условие не
// разбирается – нет.
func ppBoth(w string) bool {
	var words []string
	for _, f := range strings.Fields(strings.NewReplacer("(", " ( ", ")", " ) ").Replace(w)) {
		if f == "тогда" || f == "then" {
			break
		}
		words = append(words, f)
	}
	if len(words) < 2 {
		return false
	}
	for _, ctx := range []map[string]bool{ppServer, ppThin} {
		var t []string
		for _, x := range words[1:] {
			switch op, ok := ppOps[x]; {
			case ok:
				t = append(t, op)
			case ctx[x]:
				t = append(t, "True")
			case ppContexts[x] || ppServer[x] || ppThin[x]:
				t = append(t, "False")
			default:
				return false
			}
		}
		p := &ppParser{t: t}
		e, ok := p.expr()
		if !ok || p.i != len(p.t) {
			return false
		}
		if v, err := e.eval(); err != nil || !truthy(v) {
			return false
		}
	}
	return true
}

// ppContexts – прочие контексты препроцессора: в дизъюнкции с сервером не мешают.
var ppContexts = map[string]bool{"клиент": true, "client": true, "тонкийклиент": true, "thinclient": true,
	"толстыйклиентобычноеприложение": true, "thickclientordinaryapplication": true,
	"толстыйклиентуправляемоеприложение": true, "thickclientmanagedapplication": true, "внешнеесоединение": true,
	"externalconnection": true, "вебклиент": true, "webclient": true, "мобильныйклиент": true, "mobileclient": true,
	"мобильноеприложениеклиент": true, "mobileappclient": true, "мобильноеприложениесервер": true,
	"mobileappserver": true, "мобильныйавтономныйсервер": true, "mobilestandaloneserver": true}

// lineStart – первое начало строки (позиция 0 или после \n) не раньше pos: «^» (?m) при поиске с позиции pos;
// -1 – нет.
func lineStart(s string, pos int) int {
	if pos == 0 || pos <= len(s) && s[pos-1] == '\n' {
		return pos
	}
	return nextLine(s, pos)
}

// nextLine – начало строки после позиции p; -1 – нет.
func nextLine(s string, p int) int {
	if p >= len(s) {
		return -1
	}
	if j := strings.IndexByte(s[p:], '\n'); j >= 0 {
		return p + j + 1
	}
	return -1
}

func skipSpTab(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

// foldEq – символ r совпадает с буквой l (в нижнем регистре) под re.IGNORECASE Python: простое отображение в нижний
// регистр (İ → i) и дополнительные пары re._casefix (ı – i, ſ – s, ᲁ – д, ...).
func foldEq(r, l rune) bool {
	switch {
	case r == l:
		return true
	case r < utf8.RuneSelf:
		return 'A' <= r && r <= 'Z' && r+'a'-'A' == l
	case r >= 0x400 && r <= 0x45F:
		return r <= 0x40F && r+0x50 == l || r >= 0x410 && r <= 0x42F && r+0x20 == l
	case unicode.ToLower(r) == l:
		return true
	}
	switch r {
	case 0x131:
		return l == 'i'
	case 0x17f:
		return l == 's'
	case 0x1c80:
		return l == 'в'
	case 0x1c81:
		return l == 'д'
	case 0x1c82:
		return l == 'о'
	case 0x1c83:
		return l == 'с'
	case 0x1c84, 0x1c85:
		return l == 'т'
	case 0x1c86:
		return l == 'ъ'
	}
	return false
}

// foldAt – слово w (в нижнем регистре) с позиции i без учёта регистра (re.I) → конец.
func foldAt(s string, i int, w string) (int, bool) {
	for _, l := range w {
		if i >= len(s) {
			return 0, false
		}
		r, n := decodeAt(s, i)
		if !foldEq(r, l) {
			return 0, false
		}
		i += n
	}
	return i, true
}

func foldAny(s string, i int, ws ...string) (int, bool) {
	for _, w := range ws {
		if e, ok := foldAt(s, i, w); ok {
			return e, true
		}
	}
	return 0, false
}

// matchHead – _HEAD в начале строки p: [ \t]*(?:(?:асинх|async)[ \t]+)?(?:процедура|функция|procedure|function)
// [ \t]+Имя → начало и конец имени.
func matchHead(s string, p int) (int, int, bool) {
	i := skipSpTab(s, p)
	if j, ok := foldAny(s, i, "асинх", "async"); ok {
		if k := skipSpTab(s, j); k > j {
			if ns, ne, ok := headRest(s, k); ok {
				return ns, ne, true
			}
		}
	}
	return headRest(s, i)
}

func headRest(s string, i int) (int, int, bool) {
	j, ok := foldAny(s, i, "процедура", "функция", "procedure", "function")
	if !ok {
		return 0, 0, false
	}
	k := skipSpTab(s, j)
	if k == j {
		return 0, 0, false
	}
	e := identEnd(s, k)
	if e == k {
		return 0, 0, false
	}
	return k, e, true
}

// headFirst, endFirst – может ли символ с позиции i начать слово заголовка (а п ф, a p f) или конца (к, e) без учёта
// регистра: строку, где не может, разбор пропускает без сравнения слов. Кириллица U+0400..U+047F (ведущий байт D0, D1)
// под foldEq совпадает только со своей парой регистра; прочие не-ASCII – полным сравнением.
func headFirst(s string, i int) bool {
	if i >= len(s) {
		return false
	}
	switch c := s[i]; {
	case c < utf8.RuneSelf:
		c |= 0x20
		return c == 'a' || c == 'p' || c == 'f'
	case c == 0xD0:
		return i+1 < len(s) && (s[i+1] == 0xB0 || s[i+1] == 0x90 || s[i+1] == 0xBF || s[i+1] == 0x9F || s[i+1] == 0xA4)
	case c == 0xD1:
		return i+1 < len(s) && s[i+1] == 0x84
	}
	return true
}

func endFirst(s string, i int) bool {
	if i >= len(s) {
		return false
	}
	switch c := s[i]; {
	case c < utf8.RuneSelf:
		return c|0x20 == 'e'
	case c == 0xD0:
		return i+1 < len(s) && (s[i+1] == 0xBA || s[i+1] == 0x9A)
	case c == 0xD1:
		return false
	}
	return true
}

// searchHead – _HEAD.search(text, pos) → начало совпадения, начало и конец имени.
func searchHead(s string, pos int) (int, int, int, bool) {
	for p := lineStart(s, pos); p >= 0; p = nextLine(s, p) {
		if !headFirst(s, skipSpTab(s, p)) {
			continue
		}
		if ns, ne, ok := matchHead(s, p); ok {
			return p, ns, ne, true
		}
	}
	return 0, 0, 0, false
}

// searchEnd – _END.search(text, pos): строка [ \t]*КонецПроцедуры|КонецФункции|EndProcedure|EndFunction(?!\w) →
// конец совпадения (конец этой строки).
func searchEnd(s string, pos int) (int, bool) {
	for p := lineStart(s, pos); p >= 0; p = nextLine(s, p) {
		i := skipSpTab(s, p)
		if !endFirst(s, i) {
			continue
		}
		j, ok := foldAny(s, i, "конецпроцедуры", "конецфункции", "endprocedure", "endfunction")
		if !ok {
			continue
		}
		if j < len(s) {
			if r, _ := decodeAt(s, j); isWord(r) {
				continue
			}
		}
		return lineEnd(s, j), true
	}
	return 0, false
}

// matchVars – _VARS в начале строки p (s обрезан по концу промежутка – endpos): [ \t]*(?:перем|var)[ \t]+([^;\n]+);
// → начало совпадения и группа. Совпадение – в одной строке: следующее (finditer) – с новой строки.
func matchVars(s string, p int) (start, gs, ge int, ok bool) {
	i := skipSpTab(s, p)
	j, ok := foldAny(s, i, "перем", "var")
	if !ok {
		return 0, 0, 0, false
	}
	k := skipSpTab(s, j)
	if k == j {
		return 0, 0, 0, false
	}
	q := strings.IndexAny(s[k:], ";\n")
	if q < 0 || s[k+q] != ';' {
		return 0, 0, 0, false
	}
	q += k
	if q == k { // [^;\n]+ берёт последний пробел у [ \t]+
		if k-j < 2 {
			return 0, 0, 0, false
		}
		return p, k - 1, k, true
	}
	return p, k, q, true
}

// stripExport – re.sub(r"(?i)\s+(?:экспорт|export)$", "", s): Экспорт в конце после пробелов.
func stripExport(s string) string {
	for _, w := range []string{"экспорт", "export"} {
		i := len(s)
		for range py.Len(w) {
			if i == 0 {
				break
			}
			_, n := utf8.DecodeLastRuneInString(s[:i])
			i -= n
		}
		if e, ok := foldAt(s, i, w); !ok || e != len(s) {
			continue
		}
		j := i
		for j > 0 {
			r, n := utf8.DecodeLastRuneInString(s[:j])
			if !py.IsSpace(r) {
				break
			}
			j -= n
		}
		if j < i {
			return s[:j]
		}
	}
	return s
}

// isExport – Экспорт после закрывающей скобки параметров (окно 39 символов за скобкой, кавычки – по счёту).
func isExport(text string) bool {
	depth, quoted := 0, false
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '(':
			depth++
		case c == ')':
			depth--
			if depth == 0 {
				return exportWord(text[i+1 : i+1+runesLen(text[i+1:], 39)])
			}
		}
	}
	return false
}

// runesLen – длина в байтах первых n символов s.
func runesLen(s string, n int) int {
	for i := range s {
		if n == 0 {
			return i
		}
		n--
	}
	return len(s)
}

// exportWord – re.match(r"\s*(?:экспорт|export)(?!\w)", s, re.I).
func exportWord(s string) bool {
	i := 0
	for i < len(s) {
		r, n := decodeAt(s, i)
		if !py.IsSpace(r) {
			break
		}
		i += n
	}
	for _, w := range []string{"экспорт", "export"} {
		if e, ok := foldAt(s, i, w); ok {
			if e == len(s) {
				return true
			}
			if r, _ := decodeAt(s, e); !isWord(r) {
				return true
			}
		}
	}
	return false
}

// annotsAbove – строки-аннотации прямо над заголовком (окно 600 символов до start): [(имя, аргумент)]; open – окно
// кончилось в комментариях, пустых строках или посреди строки, выше могут быть ещё (только Go, Proc.Far).
func annotsAbove(text string, start int) (_ []Annot, open bool) {
	lo := start
	for n := 0; lo > 0 && n < 600; {
		if lo--; text[lo]&0xC0 != 0x80 { // начало символа UTF-8
			n++
		}
	}
	w := text[lo:start]
	var out []Annot
	// строки окна снизу вверх, без последней (хвост перед start): w.split("\n")[:-1]
	for end := strings.LastIndexByte(w, '\n'); end >= 0; {
		begin := strings.LastIndexByte(w[:end], '\n') + 1
		s := py.Strip(w[begin:end])
		end = begin - 1
		if s == "" || strings.HasPrefix(s, "//") {
			continue // пустые строки и комментарии между аннотацией и заголовком платформа пропускает
		}
		cut := begin == 0 && lo > 0 && text[lo-1] != '\n' // первая строка окна – хвост строки
		if s[0] != '&' {
			slices.Reverse(out)
			return out, cut // хвост комментария не начинается с «//»
		}
		if key, arg, has, ok := annot(s); ok {
			out = append(out, Annot{Key: key, Arg: arg, HasArg: has, Cut: cut})
		}
	}
	slices.Reverse(out)
	return out, lo > 0
}

// annotsFar – аннотации над заголовком без предела окна (только Go, Proc.Far): платформа привязывает директиву через
// любой блок комментариев (CheckConfig 8.3.27, 30.10: у типовой &НаКлиентеНаСервереБезКонтекста над 25 строками
// описания функции); те же, что near, – nil.
func annotsFar(text string, start int, near []Annot) []Annot {
	var out []Annot
	w := text[:start]
	for end := strings.LastIndexByte(w, '\n'); end >= 0; {
		begin := strings.LastIndexByte(w[:end], '\n') + 1
		s := py.Strip(w[begin:end])
		end = begin - 1
		if s == "" || strings.HasPrefix(s, "//") {
			continue
		}
		if s[0] != '&' {
			break
		}
		if key, arg, has, ok := annot(s); ok {
			out = append(out, Annot{Key: key, Arg: arg, HasArg: has})
		}
	}
	slices.Reverse(out)
	if slices.Equal(out, near) {
		return nil
	}
	return out
}

// ---------- кеши разбора ----------

// Флаг exec (EXEC_OPERATOR["on"]: разбирать ли оператор «Выполнить Выражение» без скобок, как пишет БСП в
// ВыполнитьМетодКонфигурации; выключен – процедура с таким оператором перед концом блока не разбирается) – часть
// ключа: в Python set_mech("exec") сбрасывает кеши, и прогон видит только деревья своего флага; здесь у каждого флага
// свои записи, и параллельные прогоны с разным флагом друг другу не мешают. Выражения от флага не зависят.

type moduleKey struct {
	origin, text string
	exec         bool
}

type stmtsKey struct {
	text string
	exec bool
}

type fragment struct {
	block Block
	expr  Expr
	err   error
}

// textKey – тот же текст по месту в памяти (строка та же – содержимое то же): ключ без хеша всего текста.
type textKey struct {
	p      *byte
	n      int
	origin string
	exec   bool
}

var (
	cacheMu sync.Mutex
	modules = map[moduleKey]*Module{} // модуль разбирается один раз на процесс (тела процедур – по вызову)
	// модуль по месту текста в памяти: исходники читаются один раз на Repo, и хеш многомегабайтного текста на каждом
	// открытии модуля (ключ modules) – лишний; карта держит строку – место не переиспользуется
	byText = map[textKey]*Module{}
	exprs  = map[string]fragment{}   // текст → выражение: Вычислить(Строка)
	stmts  = map[stmtsKey]fragment{} // текст → операторы: Выполнить(Строка)
)

// DropCaches – забыть разобранные модули и фрагменты кода. Кеш растёт с каждой конфигурацией и черновиком и сам не
// чистится: долгому процессу (engine check serve) – сброс между прогонами, тела процедур разберутся заново по вызову.
func DropCaches() {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	modules = map[moduleKey]*Module{}
	byText = map[textKey]*Module{}
	exprs = map[string]fragment{}
	stmts = map[stmtsKey]fragment{}
}

// ModuleOf – module(text, origin) при EXEC_OPERATOR["on"] = exec: модуль из кеша процесса (по происхождению, тексту и
// флагу).
func ModuleOf(text, origin string, exec bool) *Module {
	tk := textKey{unsafe.StringData(text), len(text), origin, exec}
	k := moduleKey{origin, text, exec}
	cacheMu.Lock()
	m, ok := byText[tk]
	if !ok {
		if m, ok = modules[k]; ok {
			byText[tk] = m
		}
	}
	cacheMu.Unlock()
	if ok {
		return m
	}
	m = NewModule(text, origin, exec)
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if got, ok := modules[k]; ok {
		byText[tk] = got
		return got
	}
	modules[k] = m
	byText[tk] = m
	return m
}

// Expression – текст выражения (Вычислить(Строка)) → выражение; ошибка – *Error или *PyError. Дерево общее – не менять.
func Expression(text string) (Expr, error) {
	cacheMu.Lock()
	f, ok := exprs[text]
	cacheMu.Unlock()
	if !ok {
		f.expr, f.err = parseExpression(text, false) // флаг exec касается только операторов
		cacheMu.Lock()
		if got, ok := exprs[text]; ok {
			f = got
		} else {
			exprs[text] = f
		}
		cacheMu.Unlock()
	}
	return f.expr, f.err
}

// Statements – текст кода (операторы без процедуры: Выполнить(Строка)) при EXEC_OPERATOR["on"] = exec → операторы;
// ошибка – *Error или *PyError. Блок общий – не менять.
func Statements(text string, exec bool) (Block, error) {
	k := stmtsKey{text, exec}
	cacheMu.Lock()
	f, ok := stmts[k]
	cacheMu.Unlock()
	if !ok {
		f.block, f.err = parseStatements(text, exec)
		cacheMu.Lock()
		if got, ok := stmts[k]; ok {
			f = got
		} else {
			stmts[k] = f
		}
		cacheMu.Unlock()
	}
	return f.block, f.err
}
