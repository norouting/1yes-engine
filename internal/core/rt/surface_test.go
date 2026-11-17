// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/rt/*.py: поверхность разделов (conform/py/gen_rt_surface.py)
package rt

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// surface – testdata/rt/surface.json: межразделовые и внешние методы Engine, методы Trace/Cells/Flow, функции
// модулей и атрибуты Engine (docs/interpreter.md, раздел 11).
type surface struct {
	Commit  string
	Methods []struct{ Name, Go, Section, Class string }
	Trace   []struct{ Name, Go, Section, Class string }
	Funcs   []struct{ Name, Go, Section string }
	Fields  []struct {
		Name, Go, Where string
		Sections        []string
	}
}

// decls – объявления пакета по файлам: "Тип.Метод" у методов, имя – у функций, типов, переменных и констант.
func decls(t *testing.T) map[string]map[string]bool {
	t.Helper()
	fs := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fs, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		have := map[string]bool{}
		for _, d := range file.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					have[d.Name.Name] = true
					continue
				}
				typ := d.Recv.List[0].Type
				if s, ok := typ.(*ast.StarExpr); ok {
					typ = s.X
				}
				switch g := typ.(type) {
				case *ast.IndexExpr:
					typ = g.X
				case *ast.IndexListExpr:
					typ = g.X
				}
				have[typ.(*ast.Ident).Name+"."+d.Name.Name] = true
			case *ast.GenDecl:
				for _, s := range d.Specs {
					switch s := s.(type) {
					case *ast.TypeSpec:
						have[s.Name.Name] = true
					case *ast.ValueSpec:
						for _, n := range s.Names {
							have[n.Name] = true
						}
					}
				}
			}
		}
		out[f] = have
	}
	return out
}

// TestSurface – каркас rt полон: каждый метод поверхности – в файле своего раздела с именем Go из surface.json,
// функции модулей – там же, атрибуты Engine, которые делят разделы, – поля Engine (свои поля раздела заводит раздел).
func TestSurface(t *testing.T) {
	b, err := os.ReadFile("../../../testdata/rt/surface.json")
	if err != nil {
		t.Fatal(err)
	}
	var s surface
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	have := decls(t)
	need := func(file, name, what string) {
		if !have[file][name] {
			t.Errorf("%s: нет %s (%s)", file, name, what)
		}
	}
	for _, m := range s.Methods {
		switch {
		case m.Section == "formcode":
			need("engine.go", m.Go, m.Section+"."+m.Name)
		case m.Class == "LineageMixin":
			need("lineage.go", "Engine."+m.Go, "lineage."+m.Name)
		default:
			need(m.Section+".go", "Engine."+m.Go, m.Section+"."+m.Name)
		}
	}
	for _, m := range s.Trace {
		need(m.Section+".go", m.Class+"."+m.Go, m.Section+"."+m.Class+"."+m.Name)
	}
	for _, f := range s.Funcs {
		name := f.Go
		if f.Section == "flow" && f.Name == "Flow" {
			name = "NewFlow" // класс Flow: конструктор
		}
		need(f.Section+".go", name, f.Section+"."+f.Name)
	}
	eng := reflect.TypeOf(Engine{})
	for _, f := range s.Fields {
		shared := 0
		for _, sec := range f.Sections {
			if sec != "formcode" {
				shared++
			}
		}
		if f.Where != "init" && f.Where != "class" && shared < 2 {
			continue // атрибут одного раздела – его состояние
		}
		if _, ok := eng.FieldByName(f.Go); !ok {
			t.Errorf("Engine: нет поля %s (%s, %s)", f.Go, f.Name, f.Where)
		}
	}
}
