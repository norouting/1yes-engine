// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

package facts

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/1yes-pro/engine/internal/core/bsl"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

// Card ties statically recognized facts to the source snapshot provided by the caller.
type Card struct {
	Object   string   `json:"object"`
	Facts    []Fact   `json:"facts"`
	Warnings []string `json:"warnings,omitempty"`
}

// Fact is an observation in one file. Conditions are source expressions in the scope where they appear.
type Fact struct {
	Kind       string   `json:"kind"`
	Path       string   `json:"path"`
	Line       int      `json:"line"`
	Procedure  string   `json:"procedure,omitempty"`
	Field      string   `json:"field,omitempty"`
	Value      string   `json:"value,omitempty"`
	Conditions []string `json:"conditions,omitempty"`
}

const (
	maxFacts     = 3000
	maxRuns      = 5000
	maxCallDepth = 4
)

// CanonicalObject accepts both English and Russian metadata type names.
func CanonicalObject(object string) (string, error) {
	kind, name, ok := strings.Cut(strings.TrimSpace(object), ".")
	if !ok || !identifier(name) {
		return "", fmt.Errorf("ожидается объект 1С в виде «Тип.Имя», получено: %q", object)
	}
	for _, typ := range source.RuTypes.Keys() {
		if strings.EqualFold(typ, kind) {
			kind, _ = source.RuTypes.Get(typ)
			break
		}
	}
	for _, typ := range source.TypeDirs.Keys() {
		if strings.EqualFold(typ, kind) {
			return typ + "." + name, nil
		}
	}
	return "", fmt.Errorf("неизвестный тип метаданных: %q", kind)
}

func identifier(name string) bool {
	if name == "" {
		return false
	}
	for i, c := range name {
		if c != '_' && !unicode.IsLetter(c) && (i == 0 || !unicode.IsDigit(c)) {
			return false
		}
	}
	return true
}

type module struct {
	path           string
	objectReceiver bool
	formObject     string
	parsed         *bsl.Module
}

type collector struct {
	card       Card
	objectKind string
	objectName string
	fields     map[string]bool
	common     map[string][]*module
	read       func(string) ([]byte, error)
	seen       map[string]bool
	warnings   map[string]bool
	runs       int
}

func configRelative(file string) string {
	if rest, ok := strings.CutPrefix(file, "src/cf/"); ok {
		return rest
	}
	if extension, ok := strings.CutPrefix(file, "src/cfe/"); ok {
		_, rest, _ := strings.Cut(extension, "/")
		return rest
	}
	return ""
}

// Collect uses paths relative to the normalized export and reads the corresponding immutable snapshot.
func Collect(object string, paths []string, read func(string) ([]byte, error)) (Card, error) {
	canonical, err := CanonicalObject(object)
	if err != nil {
		return Card{}, err
	}
	kind, name, _ := strings.Cut(canonical, ".")
	directory, _ := source.TypeDirs.Get(kind)
	objectPath := py.Lower(directory + "/" + name)
	c := &collector{
		card: Card{Object: canonical, Facts: []Fact{}}, objectKind: kind, objectName: py.Lower(name),
		fields: map[string]bool{}, common: map[string][]*module{}, read: read,
		seen: map[string]bool{}, warnings: map[string]bool{},
	}
	var metadata []string
	var roots []*module
	available := map[string]string{}
	paths = slices.Clone(paths)
	slices.Sort(paths)
	for _, file := range paths {
		rel := py.Lower(configRelative(file))
		if strings.HasSuffix(rel, "/ext/form.xml") {
			available[py.Lower(file)] = file
		}
		switch {
		case rel == objectPath+".xml":
			metadata = append(metadata, file)
		case strings.HasPrefix(rel, objectPath+"/") && strings.HasSuffix(rel, ".bsl"):
			roots = append(roots, &module{path: file, objectReceiver: rel == objectPath+"/ext/objectmodule.bsl"})
		case strings.HasPrefix(rel, "commonmodules/") && strings.HasSuffix(rel, "/ext/module.bsl"):
			name := strings.TrimSuffix(strings.TrimPrefix(rel, "commonmodules/"), "/ext/module.bsl")
			if identifier(name) {
				c.common[name] = append(c.common[name], &module{path: file})
			}
		}
	}
	if len(metadata) == 0 {
		return Card{}, fmt.Errorf("объект %s отсутствует в сохранённой выгрузке", canonical)
	}
	c.standardFields()
	for _, file := range metadata {
		data, err := c.read(file)
		if err != nil {
			return Card{}, fmt.Errorf("метаданные объекта %s: %w", file, err)
		}
		if err := c.metadata(file, data); err != nil {
			return Card{}, fmt.Errorf("метаданные объекта %s: %w", file, err)
		}
	}
	for _, m := range roots {
		if form, ok := strings.CutSuffix(py.Lower(m.path), "/form/module.bsl"); ok {
			file := available[form+"/form.xml"]
			if file == "" {
				rel := strings.TrimSuffix(py.Lower(configRelative(m.path)), "/form/module.bsl")
				file = available["src/cf/"+rel+"/form.xml"]
			}
			if file != "" {
				m.formObject = c.formObject(file)
			}
		}
		if parsed := c.load(m); parsed != nil {
			for _, proc := range parsed.Procs {
				c.run(m, proc, nil, nil, 0)
			}
		}
	}
	c.warn("Карточка показывает статически распознанные места в модулях объекта и вызванных ими процедурах. Динамические вызовы, подписки, условная компиляция и порядок наложения расширений требуют сверки с исходниками.")
	slices.SortFunc(c.card.Facts, func(a, b Fact) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Line, b.Line),
			cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Field, b.Field))
	})
	return c.card, nil
}

func (c *collector) warn(text string) {
	if !c.warnings[text] && len(c.card.Warnings) < 30 {
		c.warnings[text] = true
		c.card.Warnings = append(c.card.Warnings, text)
	}
}

func (c *collector) load(m *module) *bsl.Module {
	if m.parsed == nil {
		data, err := c.read(m.path)
		if err != nil {
			c.warn("Не удалось прочитать модуль " + m.path)
			return nil
		}
		m.parsed = bsl.NewModule(strings.TrimPrefix(string(data), "\ufeff"), m.path, true)
	}
	return m.parsed
}

func (c *collector) add(f Fact) {
	if len(c.card.Facts) == maxFacts {
		c.warn("Достигнут предел количества фактов в карточке.")
		return
	}
	key := fmt.Sprint(f.Kind, "\x00", f.Path, "\x00", f.Line, "\x00", f.Field, "\x00", f.Value,
		"\x00", strings.Join(f.Conditions, "\x00"))
	if c.seen[key] {
		return
	}
	c.seen[key] = true
	f.Conditions = slices.Clone(f.Conditions)
	c.card.Facts = append(c.card.Facts, f)
}
