// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package bsl

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
)

// Эталоны – от самого Python: conform/py/gen_bsl_cases.py → testdata/bsl.

func loadRows(t *testing.T, name string) []json.RawMessage {
	t.Helper()
	b, err := os.ReadFile("../../../testdata/bsl/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var rows []json.RawMessage
	if err := json.Unmarshal(b, &rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

// result – {"ok": значение} или {"error": [тип, текст]}, как run() генератора.
func result(v any, err error) canon.Obj {
	if err != nil {
		var pe *PyError
		if errors.As(err, &pe) {
			return canon.O("error", []any{pe.Type, pe.Msg})
		}
		return canon.O("error", []any{"BslError", err.Error()})
	}
	return canon.O("ok", v)
}

func TestCasesAsPython(t *testing.T) {
	for _, raw := range loadRows(t, "cases.json") {
		var c struct {
			Op   string          `json:"op"`
			Text string          `json:"text"`
			Line int             `json:"line"`
			Exec bool            `json:"exec"`
			Want json.RawMessage `json:"want"`
		}
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatal(err)
		}
		var got canon.Obj
		switch c.Op {
		case "tokenize":
			toks, err := Tokenize(c.Text, c.Line)
			out := make([]any, len(toks))
			for i, tk := range toks {
				out[i] = tk
			}
			got = result(out, err)
		case "expression":
			e, err := parseExpression(c.Text, false)
			got = result(e, err)
		case "statements":
			b, err := parseStatements(c.Text, c.Exec)
			got = result(b, err)
		case "pp":
			got = result(ppTrue(c.Text))
		case "export":
			got = result(isExport(c.Text), nil)
		default:
			t.Fatalf("неизвестный случай %q", c.Op)
		}
		want, err := canon.Parse(c.Want)
		if err != nil {
			t.Fatal(err)
		}
		if g, w := canon.Encode(got), canon.Encode(want); !bytes.Equal(g, w) {
			path, gv, wv := canon.Diff(mustParse(t, g), want)
			t.Errorf("%s %q (exec %v): %s\n  go     %s\n  python %s", c.Op, c.Text, c.Exec, path, gv, wv)
		}
	}
}

func mustParse(t *testing.T, b []byte) any {
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// unicode15_1 – символы, которых нет в таблицах Go (Unicode 15.0), а в Python 3.13 (15.1) есть.
func unicode15_1(c rune) bool {
	return c >= 0x2EBF0 && c <= 0x2EE5D || c >= 0x2FFC && c <= 0x2FFF || c == 0x31EF
}

// Регистр ключевых слов модуля (_HEAD, _END, _VARS, Экспорт) – как re.IGNORECASE Python, на всём Unicode.
func TestFoldAsPython(t *testing.T) {
	for _, raw := range loadRows(t, "fold.json") {
		var row map[string][]rune
		if err := json.Unmarshal(raw, &row); err != nil {
			t.Fatal(err)
		}
		for letter, rs := range row {
			l := []rune(letter)[0]
			want := map[rune]bool{}
			for _, r := range rs {
				want[r] = true
			}
			for c := rune(0); c < 0x110000; c++ {
				if c >= 0xD800 && c <= 0xDFFF || unicode15_1(c) {
					continue
				}
				if foldEq(c, l) != want[c] {
					t.Errorf("foldEq(U+%04X, %q) = %v, Python %v", c, l, foldEq(c, l), want[c])
				}
			}
		}
	}
}

// Флаг «Выполнить Строка» меняет разбор только перед концом блока: execBad без флага – вызов, с флагом – ошибка
// (как в Python). В execMod: «п» – с таким оператором, «ф» – без (дерево есть при обоих флагах).
const (
	execBad = "Если А Тогда Выполнить КонецЕсли"
	execMod = "Процедура П()\n  " + execBad + "\nКонецПроцедуры\nПроцедура Ф()\n  Б = 1;\nКонецПроцедуры"
)

// Кеши фрагментов и модулей: ключ – с флагом exec (в Python set_mech("exec") сбрасывает кеши).
func TestCachesKeyedByExec(t *testing.T) {
	b1, err := Statements(execBad, false)
	if err != nil {
		t.Fatal(err)
	}
	if b2, _ := Statements(execBad, false); &b2[0] != &b1[0] {
		t.Error("Statements: не из кеша")
	}
	if _, err := Statements(execBad, true); err == nil {
		t.Error("Statements(exec): ждали ошибку разбора")
	}
	if b2, err := Statements(execBad, false); err != nil || &b2[0] != &b1[0] {
		t.Error("Statements: разбор с флагом испортил кеш без флага")
	}
	if _, err := Expression("1 +"); err == nil {
		t.Error("Expression: ждали ошибку")
	}
	e1, _ := Expression("А + 1")
	if e2, _ := Expression("А + 1"); e1 != e2 {
		t.Error("Expression: не из кеша")
	}
	m := ModuleOf(execMod, "о", false)
	if ModuleOf(execMod, "о", false) != m || ModuleOf(execMod, "д", false) == m {
		t.Error("ModuleOf: кеш по (происхождение, текст)")
	}
	mx := ModuleOf(execMod, "о", true)
	if mx == m || !mx.Exec || m.Exec || !mx.Proc("п").Exec || m.Proc("п").Exec {
		t.Error("ModuleOf: флаг exec – не в ключе или не в модуле")
	}
	if _, err := mx.Proc("п").AST(); err == nil {
		t.Error("П с флагом: ждали ошибку разбора")
	}
	if _, err := m.Proc("п").AST(); err != nil {
		t.Error("П без флага:", err)
	}
	p := m.Proc("п")
	if _, err := NewProc(p.Name, p.Annots, p.Text, p.Line, p.Origin, true).AST(); err == nil {
		t.Error("NewProc(exec): ждали ошибку разбора")
	}
}

// Параллельные прогоны с разным флагом exec разбирают одни и те же тексты и не портят друг другу деревья
// (go test -race).
func TestParseConcurrentExec(t *testing.T) {
	const n = 32
	mods := make([]*Module, n)
	asts := make([]*ProcAST, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			exec := i%2 == 1
			m := ModuleOf(execMod, "конкурентно", exec)
			mods[i] = m
			_, errP := m.Proc("п").AST()
			f, errF := m.Proc("ф").AST()
			asts[i] = f
			_, errS := Statements(execBad, exec)
			if m.Exec != exec || (errP == nil) == exec || (errS == nil) == exec || errF != nil {
				t.Errorf("exec=%v: модуль %v, П %v, Ф %v, код %v", exec, m.Exec, errP, errF, errS)
			}
		}()
	}
	wg.Wait()
	for i := range n {
		if mods[i] != mods[i%2] || asts[i] != asts[i%2] {
			t.Fatalf("прогон %d: другой модуль или дерево своего флага", i)
		}
	}
	if mods[0] == mods[1] || asts[0] == asts[1] {
		t.Fatal("одно дерево на оба флага")
	}
	if string(canon.Encode(asts[0])) != string(canon.Encode(asts[1])) {
		t.Error("Ф: деревья при разных флагах разные")
	}
}

// Разбор процедуры из нескольких горутин – один раз, одно дерево (go test -race).
func TestProcConcurrent(t *testing.T) {
	m := NewModule("Процедура П(А) Экспорт\n  Б = А + 1;\nКонецПроцедуры\nФункция Ф()\n  Возврат @;\nКонецФункции", "", false)
	var wg sync.WaitGroup
	asts := make([]*ProcAST, 16)
	for i := range asts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			asts[i], _ = m.Proc("п").AST()
			if loc, err := m.Proc("п").Locals(); err != nil || len(loc) != 1 || loc[0] != "б" {
				t.Errorf("Locals = %v, %v", loc, err)
			}
			if !m.Proc("п").Export() || m.Proc("ф").Export() {
				t.Error("Export")
			}
			if _, err := m.Proc("ф").AST(); err == nil {
				t.Error("ждали ошибку разбора")
			}
		}()
	}
	wg.Wait()
	for _, a := range asts {
		if a != asts[0] || a == nil {
			t.Fatal("AST: не одно дерево")
		}
	}
}

// Быстрые пути символов – те же ответы, что py (а py сверен с Python на всём Unicode).
func TestFastCharsAsPy(t *testing.T) {
	for c := rune(0); c < 0x110000; c++ {
		if c >= 0xD800 && c <= 0xDFFF {
			continue
		}
		s := string(c)
		if isWord(c) != py.IsWord(c) || isIdentStart(c) != py.IsIdentStart(c) || lower(s) != py.Lower(s) {
			t.Fatalf("U+%04X: isWord %v/%v isIdentStart %v/%v lower %q/%q", c, isWord(c), py.IsWord(c),
				isIdentStart(c), py.IsIdentStart(c), lower(s), py.Lower(s))
		}
		if r, n := decodeAt(s, 0); r != c || n != len(s) {
			t.Fatalf("decodeAt(U+%04X) = U+%04X, %d", c, r, n)
		}
	}
	for _, s := range []string{"", "АБВгдЁЖЗ_123abcXYZ", "ЀЏАЯаяѐџ", "ПроцİÖ", "ΣΑΣ Σ", "a\xffb", "\xd0", "Ѐ\xd0"} {
		if lower(s) != py.Lower(s) {
			t.Errorf("lower(%q) = %q, py %q", s, lower(s), py.Lower(s))
		}
	}
}

// TestHeadEndFirst – отсев строк по первому символу не теряет заголовков и концов: на всём Unicode символ, который
// foldEq сводит к первой букве слова, отсев пропускает.
func TestHeadEndFirst(t *testing.T) {
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if !utf8.ValidRune(r) {
			continue
		}
		s := string(r) + "x"
		for _, c := range []struct {
			first func(string, int) bool
			words []string
		}{
			{headFirst, []string{"асинх", "async", "процедура", "функция", "procedure", "function"}},
			{endFirst, []string{"конецпроцедуры", "конецфункции", "endprocedure", "endfunction"}},
		} {
			for _, w := range c.words {
				l, _ := utf8.DecodeRuneInString(w)
				if foldEq(r, l) && !c.first(s, 0) {
					t.Fatalf("%U сводится к %q, отсев его пропустил", r, l)
				}
			}
		}
	}
}

// Аннотации над длинным блоком комментариев: Annots – окно 600 символов, как у Python (пусто), Dirs – вся директива
// (только Go, проверки компиляции); короткий блок – Far пуст, Dirs – те же Annots.
func TestProcDirsFar(t *testing.T) {
	long := "&НаСервере\n" + strings.Repeat("// строка описания процедуры модуля\n", 30) + "Процедура П()\nКонецПроцедуры\n"
	p := NewModule(long, "о", false).Proc("п")
	if len(p.Annots) != 0 || len(p.Dirs()) != 1 || p.Dirs()[0].Key != "насервере" {
		t.Errorf("длинный блок: Annots %v, Dirs %v", p.Annots, p.Dirs())
	}
	short := "Процедура А()\nКонецПроцедуры\n\n&НаКлиенте\n// описание\nПроцедура П()\nКонецПроцедуры\n"
	p = NewModule(strings.Repeat("\n", 700)+short, "о", false).Proc("п")
	if p.Far != nil || len(p.Dirs()) != 1 || p.Dirs()[0].Key != "наклиенте" {
		t.Errorf("короткий блок: Far %v, Dirs %v", p.Far, p.Dirs())
	}
}
