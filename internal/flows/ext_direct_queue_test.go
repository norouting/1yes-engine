// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// (только Go, base.Ext; conform/EXT.md): очередь вызова напрямую – сначала процедуры, которых не зовёт другая
// процедура правки модуля, среди них – с большей правкой, при равной – в порядке текста; процедура, до которой дошёл
// прежний вызов до и после правки, второй раз не зовётся.
package flows

import (
	"fmt"
	"strings"
	"testing"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/core/source"
	"github.com/1yes-pro/engine/internal/py"
)

func TestExtDirectQueue(t *testing.T) {
	saved := base.Ext
	defer func() { base.Ext = saved }()
	base.Ext = true
	const (
		many = "src/cf/CommonModules/Много/Ext/Module.bsl"
		obr  = "src/cf/CommonModules/Обр/Ext/Module.bsl"
		svc  = "src/cf/HTTPServices/Апи/Ext/Module.bsl"
		srv  = "<Properties><Server>true</Server><ClientManagedApplication>false</ClientManagedApplication></Properties>"
	)
	texts := func(v int) map[string]string {
		var b strings.Builder
		for i := range extDirectMax + 5 {
			fmt.Fprintf(&b, "Процедура П%d() Экспорт\n\tВызватьИсключение \"%d-%d\";\nКонецПроцедуры\n\n", i, i, v)
		}
		return map[string]string{extFormWitPath: "", many: b.String(),
			// обработчик зовёт служебную: её правка больше, но первым – обработчик (вызов дойдёт и до неё); правка
			// обработчика больше, чем у процедур Много, у сервиса – ещё больше
			obr: fmt.Sprintf("Процедура Обработчик() Экспорт\n\tА = %d;\n\tБ = %d;\n\tВспомогательная();\n"+
				"КонецПроцедуры\n\nПроцедура Вспомогательная()\n\tВ = %d;\n\tГ = %d;\n\tД = %d;\n"+
				"\tВызватьИсключение \"служебная %d\";\nКонецПроцедуры\n", v, v, v, v, v, v),
			svc: fmt.Sprintf("Функция Количество(Запрос) Экспорт\n\tА = %d;\n\tБ = %d;\n"+
				"\tВызватьИсключение \"сервис %d\";\nКонецФункции\n", v, v, v),
			"src/cf/CommonModules/Много.xml": srv, "src/cf/CommonModules/Обр.xml": srv,
			"_catalog.json": `{"common": {"много": "Много", "обр": "Обр"}, "global": {}, ` +
				`"objects": {"Document.тест": "Тест"}}`}
	}
	repo := func(v int) *source.Repo { return extFormWitRepoFiles(t, texts(v)) }
	before, after := repo(1), repo(2)
	edited := py.NewDict[string, []string]()
	var ps []string
	for i := range extDirectMax + 5 {
		ps = append(ps, fmt.Sprintf("п%d", i))
	}
	edited.Set(many, ps)
	edited.Set(obr, []string{"вспомогательная", "обработчик"})
	edited.Set(svc, []string{"количество"})
	got, _ := extDirect(before, after, edited, map[Proc]bool{}, NewRunner(before), NewRunner(after), "Документ.Тест")
	var labels []string
	for _, x := range got {
		labels = append(labels, pstr(mustGet(x, "label")))
	}
	s := strings.Join(labels, "; ")
	if len(got) != extDirectMax {
		t.Errorf("вызовов %d, ждали %d: %s", len(got), extDirectMax, s)
	}
	for _, w := range []string{"вызов HTTP-сервис Апи.Количество", "вызов Обр.Обработчик", "вызов Много.П0"} {
		if !strings.Contains(s, w) {
			t.Errorf("нет «%s»: %s", w, s)
		}
	}
	// по размеру правки: сервис (3 строки), обработчик (2; служебная – после него), процедуры Много (по 1) – по тексту
	if len(labels) < 3 || labels[0] != "вызов HTTP-сервис Апи.Количество" || labels[1] != "вызов Обр.Обработчик" ||
		labels[2] != "вызов Много.П0" {
		t.Errorf("порядок вызовов: %s", s)
	}
	if strings.Contains(s, "Вспомогательная") {
		t.Errorf("служебную исполнил вызов обработчика – второй раз не зовётся: %s", s)
	}
	if enc := string(canon.Encode(got)); !strings.Contains(enc, "служебная 1") || !strings.Contains(enc, "служебная 2") {
		t.Errorf("правка служебной – не в разнице вызова обработчика\n%.2000s", enc)
	}
}
