// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Порт engine/flows/scenario.py: code_form.
package formcode

// CodeForm задаёт основной реквизит объекта для исполнения записи из кода.
func CodeForm(t, name string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><Form xmlns="http://v8.1c.ru/8.3/xcf/logform" ` +
		`xmlns:v8="http://v8.1c.ru/8.1/data/core" xmlns:cfg="http://v8.1c.ru/8.1/data/enterprise/current-config">` +
		`<Attributes><Attribute name="Объект" id="1"><Type><v8:Type>cfg:` + t + `Object.` + name +
		`</v8:Type></Type><MainAttribute>true</MainAttribute></Attribute></Attributes></Form>`
}
