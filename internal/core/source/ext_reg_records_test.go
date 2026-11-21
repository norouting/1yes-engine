// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// (только Go, base.Ext): регистры движений документов – RegisterRecords XML документов основной конфигурации и
// расширений.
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

func TestExtRegisterRecords(t *testing.T) {
	r := source.Open("rr-repo", "rr1", "src/cf", filepath.Join(t.TempDir(), "rr-repo", "rr1"))
	item := func(reg string) string { return "\t\t\t\t<xr:Item xsi:type=\"xr:MDObjectRef\">" + reg + "</xr:Item>" }
	lines := map[string][][2]string{
		"cf/Documents/*.xml": {
			{"src/cf/Documents/Приход.xml", item("AccumulationRegister.Остатки")},
			{"src/cf/Documents/Приход.xml", item("InformationRegister.Ключи")},
			// не движения: характеристики и форма документа
			{"src/cf/Documents/Приход.xml", "\t<xr:CharacteristicValues from=\"InformationRegister.ДополнительныеСведения\">"},
			{"src/cf/Documents/Приход/Forms/Форма.xml", item("AccumulationRegister.Чужой")},
			{"src/cf/Documents/Расход.xml", item("AccountingRegister.Хозрасчетный")},
		},
		"cfe/*/Documents/*.xml": {
			{"src/cfe/Р/Documents/Приход.xml", item("AccumulationRegister.Остатки")},
			{"src/cfe/Р/Documents/Приход.xml", item("AccumulationRegister.Резервы")},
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
		out, _ := json.Marshal(map[string]any{"commit_sha": "rr1", "total": len(ms), "matches": ms})
		return 200, out, nil
	}
	got, err := r.ExtRegisterRecords()
	if err != nil {
		t.Fatal(err)
	}
	in, _ := got.Get("Приход")
	out, _ := got.Get("Расход")
	if got.Len() != 2 ||
		!slices.Equal(in, []string{"AccumulationRegister.Остатки", "InformationRegister.Ключи", "AccumulationRegister.Резервы"}) ||
		!slices.Equal(out, []string{"AccountingRegister.Хозрасчетный"}) {
		t.Errorf("движения: %v", got)
	}
}
