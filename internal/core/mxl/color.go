// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/mxl.py
package mxl

import (
	"github.com/1yes-pro/engine/internal/core/base"
	"github.com/1yes-pro/engine/internal/py"
	"github.com/1yes-pro/engine/internal/pyre"
)

// Цвета, которые макет задаёт именем: веб-цвета платформы, цвета Windows, элементы стиля платформы (основной стиль).
// Элемент стиля конфигурации (StyleItems) – через Colors (Repo). Имена – английские (как в XML) и русские
// (WebЦвета.X, ЦветаСтиля.X в коде).

// Web – веб-цвета платформы.
var Web = map[string]string{
	"aliceblue": "#f0f8ff", "antiquewhite": "#faebd7", "aqua": "#00ffff", "aquamarine": "#7fffd4", "azure": "#f0ffff",
	"beige": "#f5f5dc", "black": "#000000", "blue": "#0000ff", "brown": "#a52a2a", "chocolate": "#d2691e",
	"coral": "#ff7f50", "cream": "#fffbf0", "crimson": "#dc143c", "darkblue": "#00008b", "darkgray": "#a9a9a9",
	"darkgreen": "#006400", "darkred": "#8b0000", "gainsboro": "#dcdcdc", "gold": "#ffd700", "gray": "#808080",
	"green": "#008000", "honeydew": "#f0fff0", "ivory": "#fffff0", "khaki": "#f0e68c", "lavender": "#e6e6fa",
	"lemonchiffon": "#fffacd", "lightblue": "#add8e6", "lightcyan": "#e0ffff", "lightgray": "#c0c0c0",
	"lightgoldenrodyellow": "#fafad2", "lightgreen": "#90ee90", "lightpink": "#ffb6c1", "lightyellow": "#ffffe0",
	"linen": "#faf0e6", "maroon": "#800000", "mediumgray": "#a0a0a4", "mintcream": "#f5fffa", "mistyrose": "#ffe4e1",
	"navy": "#000080", "oldlace": "#fdf5e6", "olive": "#808000", "orange": "#ffa500", "orangered": "#ff4500",
	"palegreen": "#98fb98", "pink": "#ffc0cb", "purple": "#800080", "red": "#ff0000", "royalblue": "#4169e1",
	"salmon": "#fa8072", "seashell": "#fff5ee", "silver": "#c0c0c0", "skyblue": "#87ceeb", "snow": "#fffafa",
	"steelblue": "#4682b4", "tan": "#d2b48c", "teal": "#008080", "tomato": "#ff6347", "white": "#ffffff",
	"whitesmoke": "#f5f5f5", "yellow": "#ffff00", "yellowgreen": "#9acd32", "darkorange": "#ff8c00",
	"lightslategray": "#778899", "slategray": "#708090", "dimgray": "#696969", "forestgreen": "#228b22",
	"seagreen": "#2e8b57", "firebrick": "#b22222", "indianred": "#cd5c5c", "moccasin": "#ffe4b5", "wheat": "#f5deb3",
	"peachpuff": "#ffdab9", "powderblue": "#b0e0e6", "paleturquoise": "#afeeee", "lightsteelblue": "#b0c4de",
	"cornflowerblue": "#6495ed", "darkslategray": "#2f4f4f", "goldenrod": "#daa520",
}

// webRu – русские имена веб-цветов.
var webRu = map[string]string{
	"белый": "white", "черный": "black", "серый": "gray", "светлосерый": "lightgray", "темносерый": "darkgray",
	"серебряный": "silver", "красный": "red", "темнокрасный": "darkred", "зеленый": "green",
	"темнозеленый": "darkgreen", "синий": "blue", "темносиний": "darkblue", "желтый": "yellow", "оранжевый": "orange",
	"голубой": "lightblue", "бежевый": "beige", "белыйдым": "whitesmoke", "дымчатобелый": "whitesmoke",
	"светлоголубой": "lightcyan", "бледнозеленый": "palegreen", "светлозеленый": "lightgreen",
	"светложелтый": "lightyellow", "кремовый": "cream", "среднесерый": "mediumgray", "золотой": "gold",
	"розовый": "pink", "светлорозовый": "lightpink", "бирюзовый": "teal", "коричневый": "brown", "фиолетовый": "purple",
	"морскаяволна": "aquamarine", "лазурный": "azure", "лаванда": "lavender", "оливковый": "olive", "хаки": "khaki",
	"гейнсборо": "gainsboro", "бледносерый": "gainsboro", "слоноваякость": "ivory", "лимонный": "lemonchiffon",
}

// Style – элементы стиля платформы (основной стиль).
var Style = map[string]string{
	"fieldbackcolor": "#ffffff", "fieldalternativebackcolor": "#f5fbf7", "fieldtextcolor": "#333333",
	"formbackcolor": "#ffffff", "formtextcolor": "#333333", "bordercolor": "#c8c8c8",
	"reportheaderbackcolor": "#f4ecc5", "reportgroup1backcolor": "#f8f2d8", "reportgroup2backcolor": "#fbf9ec",
	"reportlinecolor": "#ccc085", "specialtextcolor": "#0000ff", "negativetextcolor": "#ff0000",
	"tableheaderbackcolor": "#f2f2f2", "tablefooterbackcolor": "#f2f2f2", "tableheadertextcolor": "#333333",
	"buttonbackcolor": "#f2f2f2", "toolbarbackcolor": "#ffffff", "hyperlinkcolor": "#0000ff", "цветфонаполя": "#ffffff",
	"альтернативныйцветфонаполя": "#f5fbf7", "цветтекстаполя": "#333333", "цветфонаформы": "#ffffff",
	"цветтекстаформы": "#333333", "цветрамки": "#c8c8c8", "цветфонашапкиотчета": "#f4ecc5",
	"цветфонагруппировкиотчета1": "#f8f2d8", "цветфонагруппировкиотчета2": "#fbf9ec", "цветлинииотчета": "#ccc085",
	"цветособогоtекста": "#0000ff", "цветособоготекста": "#0000ff", "цветотрицательногочисла": "#ff0000",
	"цветгиперссылки": "#0000ff", "цветфонашапкитаблицы": "#f2f2f2", "цветфонаподвалатаблицы": "#f2f2f2",
}

// Win – цвета Windows.
var Win = map[string]string{
	"windowtext": "#000000", "window": "#ffffff", "buttonface": "#f0f0f0", "graytext": "#6d6d6d",
	"highlight": "#0078d7", "highlighttext": "#ffffff", "infobackground": "#ffffe1", "infotext": "#000000",
	"текстокна": "#000000", "окно": "#ffffff", "фонкнопки": "#f0f0f0", "недоступныйтекст": "#6d6d6d",
}

// Colors – элемент стиля конфигурации по имени → «#hex»; "" – нет (None).
type Colors func(name string) string

var hexRe = pyre.MustCompile(`#[0-9a-fA-F]{6}`, 0)

// Color – color: цвет макета или кода → «#rrggbb»; "" – нет (None): «#hex», «web:Имя», «style:Имя», «win:Имя», имя
// веб-цвета или элемента стиля (из кода: WebЦвета.X, ЦветаСтиля.X); colors – элементы стиля конфигурации.
func Color(value base.Value, colors Colors) string {
	if !truthy(value) {
		return ""
	}
	v := py.Strip(pyStr(value))
	if hexRe.FullMatch(v) != nil {
		return py.Lower(v)
	}
	kind, name := "", v
	if k, n, ok := cut(v, ":"); ok {
		kind, name = k, n
	}
	low := py.Lower(py.Strip(name))
	if kind == "" || kind == "web" {
		if hit := Web[low]; hit != "" {
			return hit
		}
		if hit := Web[webRu[low]]; hit != "" {
			return hit
		}
	}
	if kind == "" || kind == "win" {
		if hit, ok := Win[low]; ok {
			return hit
		}
	}
	if kind == "" || kind == "style" {
		if colors != nil {
			if own := colors(py.Strip(name)); own != "" {
				return own
			}
		}
		if hit, ok := Style[low]; ok {
			return hit
		}
	}
	return ""
}
