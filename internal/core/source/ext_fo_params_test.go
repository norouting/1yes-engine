// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext; conform/EXT.md): параметры функциональных опций – строки «Использования» из XML параметров
// основной конфигурации и расширений.
package source_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
)

func TestExtFunctionalOptionParams(t *testing.T) {
	r := source.Open("fop-repo", "fop1", "src/cf", filepath.Join(t.TempDir(), "fop-repo", "fop1"))
	lines := map[string][][2]string{
		"cf/FunctionalOptionsParameters/*.xml": {
			{"src/cf/FunctionalOptionsParameters/Организация.xml", "\t\t\t\t\t<xr:Item xsi:type=\"xr:MDObjectRef\">Catalog.Организации</xr:Item>"},
			{"src/cf/FunctionalOptionsParameters/Организация.xml", "\t\t\t\t\t<xr:Item xsi:type=\"xr:MDObjectRef\">InformationRegister.Н.Dimension.Организация</xr:Item>"},
		},
		"cfe/*/FunctionalOptionsParameters/*.xml": {
			{"src/cfe/Р/FunctionalOptionsParameters/Склад.xml", "<xr:Item xsi:type=\"xr:MDObjectRef\">InformationRegister.Н.Dimension.Склад</xr:Item>"},
		},
	}
	r.Call = func(method, url string, body any, timeout time.Duration, retries int) (int, []byte, error) {
		if url != source.Templatize+"/code-search" {
			return 0, nil, &source.SourceError{Msg: "без сети: " + url}
		}
		glob := ""
		if o, ok := body.(canon.Obj); ok {
			g, _ := o.Get("path_glob")
			glob, _ = g.(string)
		}
		var ms []map[string]any
		for _, l := range lines[glob] {
			ms = append(ms, map[string]any{"file_path": l[0], "text": l[1]})
		}
		out, _ := json.Marshal(map[string]any{"commit_sha": "fop1", "total": len(ms), "matches": ms})
		return 200, out, nil
	}
	got, err := r.ExtFunctionalOptionParams()
	if err != nil {
		t.Fatal(err)
	}
	org, _ := got.Get("Организация")
	sklad, _ := got.Get("Склад")
	if got.Len() != 2 || !slices.Equal(org, []string{"Catalog.Организации", "InformationRegister.Н.Dimension.Организация"}) ||
		!slices.Equal(sklad, []string{"InformationRegister.Н.Dimension.Склад"}) {
		t.Errorf("параметры: %v", got)
	}
}
