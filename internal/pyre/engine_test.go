// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт проверок re Python на шаблонах engine: эталон – conform/py/gen_pyre_engine.py → testdata/pyre/engine.json.
package pyre

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

type engineDoc struct {
	Python   string          `json:"python"`
	Stats    json.RawMessage `json:"stats"`
	Strings  []string        `json:"strings"`
	Patterns []enginePat     `json:"patterns"`
}

type enginePat struct {
	P      string         `json:"p"`
	F      string         `json:"f"`
	Src    []string       `json:"src"`
	Err    string         `json:"err"`
	EType  string         `json:"etype"`
	Code   string         `json:"code"`
	Groups int            `json:"groups"`
	Names  map[string]int `json:"names"`
	Cases  []engineCase   `json:"cases"`
}

type engineCase struct {
	S    int             `json:"s"`
	M    json.RawMessage `json:"m"`
	FM   json.RawMessage `json:"fm"`
	SE   json.RawMessage `json:"se"`
	PE   [2]int          `json:"pe"`
	SR   json.RawMessage `json:"sr"`
	FR   json.RawMessage `json:"fr"`
	MP   json.RawMessage `json:"mp"`
	It   [][]any         `json:"it"`
	Sub  []string        `json:"sub"`
	Subf []string        `json:"subf"`
}

// itSpans – спаны групп совпадения finditer эталона (байты; -1 – None).
func itSpans(x []any, groups int) []int {
	out := make([]int, 2*(groups+1))
	for i := range out {
		out[i] = int(x[i].(float64))
	}
	return out
}

// joined – sub: куски s между совпадениями эталона и подстановки (первые k совпадений; -1 – все).
func joined(s string, it [][]any, groups int, reps []string, k int) string {
	var b strings.Builder
	last := 0
	for i, x := range it {
		if k >= 0 && i >= k {
			break
		}
		sp := itSpans(x, groups)
		b.WriteString(s[last:sp[0]])
		b.WriteString(reps[i])
		last = sp[1]
	}
	return b.String() + s[last:]
}

// derived – findall и split по совпадениям эталона (Python так и считает – сверено генератором).
func derived(s string, it [][]any, groups int) (fa, sp []any) {
	fa, sp = []any{}, []any{}
	text := func(sp []int, g int) (string, bool) {
		if sp[2*g] < 0 {
			return "", false
		}
		return s[sp[2*g]:sp[2*g+1]], true
	}
	last := 0
	for _, x := range it {
		spn := itSpans(x, groups)
		switch groups {
		case 0:
			t, _ := text(spn, 0)
			fa = append(fa, t)
		case 1:
			t, _ := text(spn, 1)
			fa = append(fa, t)
		default:
			var row []any
			for g := 1; g <= groups; g++ {
				t, _ := text(spn, g)
				row = append(row, t)
			}
			fa = append(fa, row)
		}
		sp = append(sp, s[last:spn[0]])
		for g := 1; g <= groups; g++ {
			if t, ok := text(spn, g); ok {
				sp = append(sp, t)
			} else {
				sp = append(sp, nil)
			}
		}
		last = spn[1]
	}
	return fa, append(sp, s[last:])
}

func readEngine() (*engineDoc, error) {
	b, err := os.ReadFile("../../testdata/pyre/engine.json")
	if err != nil {
		return nil, err
	}
	var d engineDoc
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, err
	}
	return &d, nil
}

func loadEngine(t testing.TB) *engineDoc {
	d, err := readEngine()
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func flagsOfPy(s string) Flag {
	var f Flag
	for _, c := range s {
		f |= map[rune]Flag{'I': I, 'M': M, 'S': S, 'X': X, 'A': A, 'U': U}[c]
	}
	return f
}

// codeHash – как в генераторе: sha1 слов кода через запятую.
func codeHash(code []uint32) string {
	parts := make([]string, len(code))
	for i, w := range code {
		parts[i] = strconv.FormatUint(uint64(w), 10)
	}
	h := sha1.Sum([]byte(strings.Join(parts, ",")))
	return hex.EncodeToString(h[:])[:16]
}

// mflat – совпадение как в эталоне: спаны групп, lastindex (-1 – None), lastgroup (nil – None).
func mflat(m *Match) any {
	if m == nil {
		return nil
	}
	var out []any
	for g := 0; g <= m.re.groups; g++ {
		a, b := m.Span(g)
		out = append(out, a, b)
	}
	li := -1
	if m.LastIndex() > 0 {
		li = m.LastIndex()
	}
	var lg any
	if m.LastGroup() != "" {
		lg = m.LastGroup()
	}
	return append(out, li, lg)
}

func templateFor(r *Regexp) string {
	t := `«\g<0>`
	for i := 1; i <= min(r.Groups(), 3); i++ {
		t += fmt.Sprintf(`|\%d`, i)
	}
	if names := r.GroupNames(); len(names) > 0 {
		t += `|\g<` + names[0] + `>`
	}
	return t + "»"
}

func subfGo(m *Match) string {
	li, lg := "None", "None"
	if m.LastIndex() > 0 {
		li = strconv.Itoa(m.LastIndex())
	}
	if m.LastGroup() != "" {
		lg = m.LastGroup()
	}
	return fmt.Sprintf("<%s%s:%d>", li, lg, utf8.RuneCountInString(m.Group(0)))
}

// norm – значение через JSON (числа – float64, как у эталона).
func norm(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		panic(err)
	}
	return out
}

func raw(b json.RawMessage) any {
	if len(b) == 0 {
		return nil
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		panic(err)
	}
	return out
}

// checkCase – все операции на строке; расхождения – в fail.
func checkCase(r *Regexp, s string, c *engineCase, fail func(op string, got, want any)) {
	cmp := func(op string, got any, want any) {
		g := norm(got)
		if !reflect.DeepEqual(g, want) {
			fail(op, g, want)
		}
	}
	cmp("match", mflat(r.Match(s)), raw(c.M))
	cmp("fullmatch", mflat(r.FullMatch(s)), raw(c.FM))
	cmp("search", mflat(r.Search(s)), raw(c.SE))
	cmp(fmt.Sprintf("search(pos=%d,endpos=%d)", c.PE[0], c.PE[1]), mflat(r.SearchRange(s, c.PE[0], c.PE[1])), raw(c.SR))
	cmp(fmt.Sprintf("fullmatch(pos=%d,endpos=%d)", c.PE[0], c.PE[1]), mflat(r.FullMatchRange(s, c.PE[0], c.PE[1])), raw(c.FR))
	cmp(fmt.Sprintf("match(pos=%d)", c.PE[0]), mflat(r.MatchAt(s, c.PE[0])), raw(c.MP))
	it := []any{}
	for _, m := range r.FindIter(s) {
		it = append(it, mflat(m))
	}
	want := []any{}
	for _, x := range c.It {
		want = append(want, x)
	}
	cmp("finditer", it, norm(want))
	g := r.Groups()
	fa, sp := derived(s, c.It, g)
	if g > 1 {
		got := []any{}
		for _, row := range r.FindAllGroups(s) {
			got = append(got, row)
		}
		cmp("findall", got, norm(fa))
	} else {
		got := []any{}
		for _, x := range r.FindAll(s) {
			got = append(got, x)
		}
		cmp("findall", got, norm(fa))
	}
	t := templateFor(r)
	cmp("sub", r.Sub(t, s, 0), joined(s, c.It, g, c.Sub, -1))
	sf, _ := r.SubFunc(s, subfGo, 0)
	cmp("subf", sf, joined(s, c.It, g, c.Subf, -1))
	s1, n1 := r.SubN(t, s, 1)
	cmp("subn", []any{s1, n1}, norm([]any{joined(s, c.It, g, c.Sub, 1), min(1, len(c.It))}))
	parts, ok := r.SplitOK(s, 0)
	var gsp []any
	for i, p := range parts {
		if ok[i] {
			gsp = append(gsp, p)
		} else {
			gsp = append(gsp, nil)
		}
	}
	cmp("split", gsp, norm(sp))
}

func runEngine(t *testing.T, d *engineDoc) {
	fails, cases, pats := 0, 0, 0
	report := func(format string, a ...any) {
		fails++
		if fails <= 60 {
			t.Errorf(format, a...)
		}
	}
	for i := range d.Patterns {
		p := &d.Patterns[i]
		r, err := compile(p.P, flagsOfPy(p.F))
		if p.Err != "" {
			if err == nil {
				report("%q (%s) %v: Python – ошибка %q, Go – скомпилировал", p.P, p.F, p.Src, p.Err)
			} else if err.Error() != p.Err {
				report("%q (%s): ошибка\n  go     %q\n  python %q", p.P, p.F, err.Error(), p.Err)
			}
			continue
		}
		if err != nil {
			report("%q (%s) %v: Go – ошибка %q, Python – скомпилировал", p.P, p.F, p.Src, err.Error())
			continue
		}
		pats++
		if h := codeHash(r.code); h != p.Code {
			report("%q (%s) %v: код sre отличается от _compiler._code", p.P, p.F, p.Src)
		}
		if r.Groups() != p.Groups {
			report("%q: groups %d, Python %d", p.P, r.Groups(), p.Groups)
		}
		for name, n := range p.Names {
			if g, ok := r.GroupIndex(name); !ok || g != n {
				report("%q: groupindex[%q] %d, Python %d", p.P, name, g, n)
			}
		}
		for j := range p.Cases {
			c := &p.Cases[j]
			s := d.Strings[c.S]
			cases++
			func() {
				defer func() {
					if e := recover(); e != nil {
						report("%q (%s) на %q: паника %v", p.P, p.F, s, e)
					}
				}()
				checkCase(r, s, c, func(op string, got, want any) {
					gb, _ := json.Marshal(got)
					wb, _ := json.Marshal(want)
					report("%s %q (%s) %v на %q:\n  go     %s\n  python %s", op, p.P, p.F, p.Src, s, gb, wb)
				})
			}()
		}
	}
	t.Logf("шаблонов %d (скомпилировано %d), случаев %d, расхождений %d", len(d.Patterns), pats, cases, fails)
}

func TestEngineAsPython(t *testing.T) {
	d := loadEngine(t)
	runEngine(t, d)
}

// TestEngineAsPythonSRE – то же только движком sre (без RE2): оба пути дают ответ Python.
func TestEngineAsPythonSRE(t *testing.T) {
	d := loadEngine(t)
	noFast = true
	defer func() { noFast = false }()
	runEngine(t, d)
}

// TestFastAsSRE – RE2-путь против движка sre (сверенного с Python): на строках эталона (не только своих) и на
// случайных строках из символов шаблона и краёв – finditer, search с pos, MatchString – по каждому шаблону на RE2.
func TestFastAsSRE(t *testing.T) {
	d := loadEngine(t)
	var strs []string
	for _, s := range d.Strings {
		if len(s) <= 200 {
			strs = append(strs, s)
		}
	}
	if n := 500; testing.Short() && len(strs) > n/5 || len(strs) > n {
		strs = strs[:min(len(strs), n)]
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	fails, used, simple := 0, 0, 0
	for i := range d.Patterns {
		p := &d.Patterns[i]
		if p.Err != "" {
			continue
		}
		r, err := compile(p.P, flagsOfPy(p.F))
		if err != nil || r.fast == nil {
			continue
		}
		used++
		if r.fast.simple {
			simple++
		}
		alpha := []rune(p.P + "ёЁеЕaAzZ09_ \n\t\u00a0.;()\"=ſKkß١")
		subj := strs
		for range 40 {
			var b strings.Builder
			for range rnd.IntN(30) {
				b.WriteRune(alpha[rnd.IntN(len(alpha))])
			}
			subj = append(subj[:len(subj):len(subj)], b.String())
		}
		for _, s := range subj {
			got := fmt.Sprint(spansOf(r.FindIter(s)), r.MatchString(s), mflat(r.SearchAt(s, len(s)/3)))
			noFast = true
			want := fmt.Sprint(spansOf(r.FindIter(s)), r.MatchString(s), mflat(r.SearchAt(s, len(s)/3)))
			noFast = false
			if got != want {
				fails++
				if fails <= 20 {
					t.Errorf("%q (%s) → %q на %q:\n  re2 %s\n  sre %s", p.P, p.F, r.fast.src, s, got, want)
				}
			}
		}
	}
	t.Logf("шаблонов на RE2 %d из %d (с концом от RE2 %d), строк %d (+40 случайных на шаблон), расхождений %d",
		used, len(d.Patterns), simple, len(strs), fails)
}

func spansOf(ms []*Match) []any {
	var out []any
	for _, m := range ms {
		out = append(out, mflat(m))
	}
	return out
}
