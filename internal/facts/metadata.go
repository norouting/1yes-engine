// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

package facts

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
)

type fieldDeclaration struct {
	level   int
	name    string
	table   string
	checkAt int
}

func (c *collector) standardFields() {
	var fields []string
	switch c.objectKind {
	case "Document":
		fields = []string{"дата", "date", "номер", "number", "проведен", "posted"}
	case "Catalog":
		fields = []string{"код", "code", "наименование", "description", "владелец", "owner", "родитель", "parent", "этогруппа", "isfolder"}
	default:
		return
	}
	for _, name := range append(fields, "ссылка", "ref", "пометкаудаления", "deletionmark") {
		c.fields[name] = true
	}
}

func (c *collector) formObject(file string) string {
	data, err := c.read(file)
	if err != nil {
		c.warn("Не удалось прочитать метаданные формы " + file)
		return ""
	}
	var form struct {
		Attrs []struct {
			Name  string   `xml:"name,attr"`
			Types []string `xml:"Type>Type"`
			Main  string   `xml:"MainAttribute"`
		} `xml:"Attributes>Attribute"`
	}
	if err := xml.Unmarshal(data, &form); err != nil {
		c.warn("Не удалось разобрать метаданные формы " + file)
		return ""
	}
	want := c.objectKind + "Object." + c.objectName
	var main string
	for _, attr := range form.Attrs {
		if len(attr.Types) != 1 || strings.TrimSpace(attr.Main) != "true" || !identifier(attr.Name) {
			continue
		}
		kind := strings.TrimSpace(attr.Types[0])
		if _, local, ok := strings.Cut(kind, ":"); ok {
			kind = local
		}
		if strings.EqualFold(kind, want) {
			if main != "" {
				c.warn("Неоднозначный основной реквизит формы " + file)
				return ""
			}
			main = py.Lower(attr.Name)
		}
	}
	return main
}

func (c *collector) metadata(file string, data []byte) error {
	d := xml.NewDecoder(bytes.NewReader(data))
	var tags []string
	var fields []fieldDeclaration
	for {
		line, _ := d.InputPos()
		token, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch e := token.(type) {
		case xml.StartElement:
			var parent string
			if len(tags) != 0 {
				parent = tags[len(tags)-1]
			}
			name := e.Name.Local
			if name == "Item" && parent == "RegisterRecords" && c.objectKind == "Document" {
				var register string
				if err := d.DecodeElement(&register, &e); err != nil {
					return err
				}
				if register = strings.TrimSpace(register); register != "" {
					c.add(Fact{Kind: "register", Path: file, Line: line, Field: register})
				}
				continue
			}
			if declaredField(name, parent) {
				decl := fieldDeclaration{level: len(tags) + 1}
				for _, attribute := range e.Attr {
					if attribute.Name.Local == "name" {
						decl.name = attribute.Value
					}
				}
				if len(fields) != 0 {
					decl.table = fields[len(fields)-1].name
				}
				fields = append(fields, decl)
			} else if len(fields) != 0 && (name == "Name" || name == "FillChecking") {
				last := &fields[len(fields)-1]
				if len(tags) == last.level || len(tags) == last.level+1 && parent == "Properties" {
					var value string
					if err := d.DecodeElement(&value, &e); err != nil {
						return err
					}
					value = strings.TrimSpace(value)
					if name == "Name" {
						last.name = value
					} else if value == "ShowError" {
						last.checkAt = line
					}
					continue
				}
			}
			tags = append(tags, name)
		case xml.EndElement:
			if len(fields) != 0 {
				last := fields[len(fields)-1]
				if len(tags) == last.level {
					fields = fields[:len(fields)-1]
					if identifier(last.name) {
						field := last.name
						if last.table == "" {
							c.fields[py.Lower(last.name)] = true
						} else {
							field = last.table + "." + field
						}
						if last.checkAt != 0 {
							c.add(Fact{Kind: "required", Path: file, Line: last.checkAt, Field: field, Value: "ShowError"})
						}
					}
				}
			}
			tags = tags[:len(tags)-1]
		}
	}
}

func declaredField(name, parent string) bool {
	if parent == "StandardAttributes" {
		return name == "StandardAttribute"
	}
	if parent != "ChildObjects" {
		return false
	}
	switch name {
	case "Attribute", "Dimension", "Resource", "TabularSection":
		return true
	}
	return false
}
