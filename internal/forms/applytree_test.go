// SPDX-License-Identifier: LicenseRef-OAF-Proprietary-1.0

// Порт engine/forms/formxml.py (apply_tree): эталоны testdata/forms/tree.json (conform/py/gen_forms_tree.py).
package forms

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
)

func TestApplyTree(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "forms", "tree.json"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := canon.ParsePy(string(b))
	if err != nil {
		t.Fatal(err)
	}
	doc := v.(canon.Obj)
	field := func(o canon.Obj, k string) any { x, _ := o.Get(k); return x }
	xml := field(doc, "xml").(string)
	for _, c := range field(doc, "cases").([]any) {
		o := c.(canon.Obj)
		if got, want := ApplyTree(xml, FromJSON(field(o, "tree"))), field(o, "out").(string); got != want {
			t.Errorf("%s:\npython %s\ngo     %s", field(o, "name"), want, got)
		}
	}
}
