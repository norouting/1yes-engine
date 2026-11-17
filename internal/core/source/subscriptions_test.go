// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/source.py: подписки на события (tests/unit/test_source.py::test_event_subscriptions_by_type_set_and_defined_type)
package source

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestEventSubscriptions – подписки объекта: по своему типу, по набору «все документы» и по определяемому типу; чужие –
// нет; порядок – по имени подписки (как тест Python, файлы – в кеше коммита, без сети).
func TestEventSubscriptions(t *testing.T) {
	sub := func(name, event, handler, src string) string {
		return `<MetaDataObject xmlns:v8="http://v8.1c.ru/8.1/data/core"><EventSubscription><Properties><Name>` + name +
			"</Name>\n<Source>" + src + "</Source><Event>" + event + "</Event><Handler>CommonModule." + handler +
			"</Handler></Properties>\n</EventSubscription></MetaDataObject>"
	}
	files := map[string]string{
		"Configuration.xml": "<ChildObjects><EventSubscription>Б</EventSubscription><EventSubscription>А" +
			"</EventSubscription><EventSubscription>В</EventSubscription>" +
			"<EventSubscription>Г</EventSubscription></ChildObjects>",
		"EventSubscriptions/А.xml": sub("А", "BeforeWrite", "Права.Проверить", "<v8:TypeSet>cfg:DocumentObject</v8:TypeSet>"),
		"EventSubscriptions/Б.xml": sub("Б", "Posting", "Учет.Провести", "<v8:Type>cfg:DocumentObject.Заказ</v8:Type>"),
		"EventSubscriptions/В.xml": sub("В", "OnWrite", "Версии.Записать",
			"<v8:TypeSet>cfg:DefinedType.Версионируемые</v8:TypeSet>"),
		"EventSubscriptions/Г.xml":        sub("Г", "OnWrite", "Учет.Чужой", "<v8:Type>cfg:CatalogObject.Склады</v8:Type>"),
		"DefinedTypes/Версионируемые.xml": "<Type><v8:Type>cfg:DocumentObject.Заказ</v8:Type></Type>",
	}
	dir := t.TempDir()
	for rel, text := range files {
		p := filepath.Join(dir, "files", "src", "cf", rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "_extensions_ordered.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &Repo{Name: "test-repo", Sha: "abc", Root: "src/cf", ExtRoot: "src/cfe", Cache: dir,
		Absent: func(string) bool { return true }}
	got, err := r.Subscriptions("DocumentObject.Заказ")
	if err != nil {
		t.Fatal(err)
	}
	want := []Subscription{{"А", "BeforeWrite", "Права", "Проверить"}, {"Б", "Posting", "Учет", "Провести"},
		{"В", "OnWrite", "Версии", "Записать"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("DocumentObject.Заказ: %v, ждали %v", got, want)
	}
	got, err = r.Subscriptions("CatalogObject.Склады")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "Г" {
		t.Errorf("CatalogObject.Склады: %v", got)
	}
	// кеш коммита – как json.dumps Python: подписки по имени, источники – отсортированы
	b, err := os.ReadFile(filepath.Join(dir, "_event_subscriptions.json"))
	if err != nil {
		t.Fatal(err)
	}
	want2 := `[{"name": "А", "event": "BeforeWrite", "handler": "CommonModule.Права.Проверить", "types": ` +
		`["DocumentObject"]}, {"name": "Б", "event": "Posting", "handler": "CommonModule.Учет.Провести", "types": ` +
		`["DocumentObject.Заказ"]}, {"name": "В", "event": "OnWrite", "handler": "CommonModule.Версии.Записать", ` +
		`"types": ["DocumentObject.Заказ"]}, {"name": "Г", "event": "OnWrite", "handler": "CommonModule.Учет.Чужой", ` +
		`"types": ["CatalogObject.Склады"]}]`
	if strings.TrimSpace(string(b)) != want2 {
		t.Errorf("кеш: %s", b)
	}
}
