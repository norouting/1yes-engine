// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

package flows

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/py"
)

// Эталоны – conform/py/gen_flips.py: вызовы чистых функций flips.py, report.py и строк отчёта impact.py из
// поведенческих тестов Python (как есть) и производные.

// ans – {"ok": ответ} или {"error": [тип, текст]} исключения Python (ошибкой или panic *py.Exc).
func ans(fn func() (any, error)) (res canon.Obj) {
	defer func() {
		if p := recover(); p != nil {
			e, ok := p.(*py.Exc)
			if !ok {
				panic(p)
			}
			res = canon.O("error", []any{e.Type, e.Msg})
		}
	}()
	v, err := fn()
	return errAnswer(v, err)
}

func strsOf(v any) []string {
	var out []string
	for _, x := range list(v) {
		out = append(out, pstr(x))
	}
	return out
}

// flipCanon – переворот словарём Python: label, input и что он меняет.
func flipCanon(f Flip) canon.Obj {
	o := canon.O("label", f.Label, "input", f.Input)
	for _, kv := range []struct {
		k string
		v any
	}{{"spec", f.Spec}, {"fo", f.Fo}, {"data", f.Data}, {"rights", f.Rights}, {"change", f.Change}, {"press", f.Press}} {
		switch x := kv.v.(type) {
		case canon.Obj:
			if x != nil {
				o = append(o, canon.KV{K: kv.k, V: x})
			}
		case []any:
			if x != nil {
				o = append(o, canon.KV{K: kv.k, V: x})
			}
		}
	}
	return o
}

func flipsCanon(fs []Flip, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, f := range fs {
		out = append(out, flipCanon(f))
	}
	return out, nil
}

// flipFrom – словарь переворота → Flip (_spec: flip.get(...) or {}).
func flipFrom(v any) Flip {
	o, _ := v.(canon.Obj)
	f := Flip{Label: pstr(get(o, "label")), Input: list(get(o, "input"))}
	f.Spec, _ = get(o, "spec").(canon.Obj)
	f.Fo, _ = get(o, "fo").(canon.Obj)
	f.Data, _ = get(o, "data").(canon.Obj)
	f.Rights, _ = get(o, "rights").(canon.Obj)
	f.Change, _ = get(o, "change").([]any)
	f.Press, _ = get(o, "press").([]any)
	return f
}

// enumOf – enum_values теста по записанным ответам; None у Python – nil.
func enumOf(c canon.Obj) EnumValues {
	if truthy(get(c, "enum_none")) {
		return nil
	}
	rec, _ := get(c, "enum").(canon.Obj)
	return func(name string) ([]string, error) {
		a, ok := rec.Get(name)
		if !ok {
			return nil, errors.New("enum_values: нет записи " + name)
		}
		if e := list(get(a, "error")); e != nil {
			return nil, &py.Exc{Type: pstr(e[0]), Msg: pstr(e[1])}
		}
		return strsOf(get(a, "ok")), nil
	}
}

func reachOf(v any) *Reach {
	r := py.NewDict[reachKey, reachVal]()
	for _, x := range list(v) {
		it := list(x)
		r.Set(reachKey{pstr(it[0]), pstr(it[1]), pstr(it[2])}, reachVal{it[3], truthy(it[4])})
	}
	return r
}

func reachCanon(r *Reach) []any {
	out := []any{}
	for k, v := range r.All() {
		out = append(out, []any{k.at, k.k, k.name, v.v, v.sure})
	}
	return out
}

func mapOf(v any) map[string]any {
	out := map[string]any{}
	for _, kv := range objOf(v) {
		out[kv.K] = kv.V
	}
	return out
}

func touchedOf(v any) *Touched {
	if v == nil {
		return nil
	}
	ran := map[Proc]bool{}
	for _, x := range list(get(v, "ran")) {
		ran[Proc{pstr(list(x)[0]), pstr(list(x)[1])}] = true
	}
	return &Touched{Edited: strDict(get(v, "edited")), Ran: ran}
}

func strList(xs []string) any {
	if xs == nil {
		return []any{}
	}
	return strs(xs)
}

func TestFlips(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "flows", "flips.json"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	fns := map[string]func(t *testing.T, c canon.Obj, a []any) canon.Obj{
		"flips.candidates": func(t *testing.T, c canon.Obj, a []any) canon.Obj {
			br := briefOf(t, get(c, "brief").(canon.Obj))
			return ans(func() (any, error) {
				return flipsCanon(Candidates(br, enumOf(c), pstr(a[1]), toInt(a[2]), strsOf(a[3]), strsOf(a[4])))
			})
		},
		"flips.reached": func(t *testing.T, c canon.Obj, a []any) canon.Obj {
			br := briefOf(t, get(c, "brief").(canon.Obj))
			return ans(func() (any, error) { return reachCanon(Reached(br)), nil })
		},
		"flips.next_inputs": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			done := map[inputKey]bool{}
			for _, x := range list(a[3]) {
				done[inputKey{pstr(list(x)[0]), pstr(list(x)[1])}] = true
			}
			return ans(func() (any, error) {
				out := []any{}
				for _, n := range nextInputs(reachOf(a[0]), reachOf(a[1]), list(a[2]), done) {
					out = append(out, []any{n.kind, n.name, n.v})
				}
				return out, nil
			})
		},
		"flips._flips": func(_ *testing.T, c canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) {
				return flipsCanon(flipsOf(pstr(a[0]), pstr(a[1]), a[2], mapOf(a[3]), objOf(a[4]), enumOf(c),
					pstr(a[6])))
			})
		},
		"flips._said_predef": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) {
				out := []any{}
				for _, x := range saidPredef(list(a[0]), pstr(a[1])) {
					out = append(out, []any{x[0], x[1]})
				}
				return out, nil
			})
		},
		"flips._spec": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) { return specOf(objOf(a[0]), flipFrom(a[1])), nil })
		},
		"flips._mode_flips": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			kind, _ := a[1].(string)
			return ans(func() (any, error) { return flipsCanon(modeFlips(objOf(a[0]), kind, truthy(a[2])), nil) })
		},
		"flips._row_flips": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) { return flipsCanon(rowFlips(objOf(a[0]), objOf(a[1])), nil) })
		},
		"flips._change_flips": func(_ *testing.T, c canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) {
				return flipsCanon(changeFlips(objOf(a[0]), strsOf(a[1]), objOf(a[2]), enumOf(c), pstr(a[4])))
			})
		},
		"flips._press_flips": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) { return flipsCanon(pressFlips(objOf(a[0]), strsOf(a[1])), nil) })
		},
		"flips.on_change": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) {
				got, err := OnChange(pstr(a[0]), strsOf(a[1]))
				return strList(got), err
			})
		},
		"flips.form_commands": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) {
				got, err := FormCommands(pstr(a[0]), pstr(a[1]))
				return strList(got), err
			})
		},
		"flips.as_data": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) { return AsData(objOf(a[0]), objOf(a[1])), nil })
		},
		"flips.markdown": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) { return FlipsMarkdown(objOf(a[0]), toInt(a[1])), nil })
		},
		"report.markdown": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) {
				return ReportMarkdown(pstr(a[0]), pstr(a[1]), objOf(a[2]), touchedOf(a[3]), objOf(a[4])), nil
			})
		},
		"report._label": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) { return repLabel(pstr(a[0])), nil })
		},
		"report._paths": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) { return strList(repPaths(list(a[0]))), nil })
		},
		"impact.place": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) { return ImpPlace(a[0], strsOf(a[1])), nil })
		},
		"impact._unchanged": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			roots := ImpRoots{}
			for _, x := range list(a[1]) {
				it := list(x)
				roots[[2]string{pstr(it[0]), pstr(it[1])}] = strsOf(it[2])
			}
			shown := map[string]int{}
			for _, x := range list(a[2]) {
				it := list(x)
				shown[ImpSiteKey(canon.O("file", it[0], "line", it[1]))] = toInt(it[2])
			}
			return ans(func() (any, error) { return strList(ImpUnchanged(list(a[0]), roots, shown, truthy(a[3]))), nil })
		},
		"impact.witness_lines": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			hits := map[Proc]int{}
			for _, x := range list(a[1]) {
				it := list(x)
				hits[Proc{pstr(it[0]), pstr(it[1])}] = toInt(it[2])
			}
			return ans(func() (any, error) { return strList(ImpWitnessLines(list(a[0]), hits)), nil })
		},
		"impact.unchecked": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) { return strList(ImpUnchecked(a[0])), nil })
		},
		"impact.role_counts": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) { return ImpRoleCounts(list(a[0])), nil })
		},
		"impact._reader": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) { return ImpReader(a[0]), nil })
		},
		"impact.inputs": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) {
				out := []any{}
				for _, kv := range ImpInputs(objOf(a[0])) {
					out = append(out, []any{kv.K, kv.V})
				}
				return out, nil
			})
		},
		"impact._short": func(_ *testing.T, _ canon.Obj, a []any) canon.Obj {
			return ans(func() (any, error) { return ImpShort(pstr(a[0]), a[1]), nil })
		},
	}
	for _, kv := range v.(canon.Obj) {
		fn, ok := fns[kv.K]
		if !ok {
			t.Errorf("нет проверки %s", kv.K)
			continue
		}
		for i, c := range list(kv.V) {
			t.Run(fmt.Sprintf("%s/%d", kv.K, i), func(t *testing.T) {
				c := c.(canon.Obj)
				check(t, pstr(get(c, "test")), fn(t, c, list(get(c, "args"))), get(c, "want").(canon.Obj))
			})
		}
	}
}
