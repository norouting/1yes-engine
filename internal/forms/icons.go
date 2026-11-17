// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/forms/icons.py
//
// Значок кнопки по картинке конфигурации: ближайший значок спрайта редактора форм (2s-frontend
// packages/ui/src/assets/sprite_x1.png: значки 16×16 с шагом 36px). Общая картинка конфигурации – её значок – ближайший
// в спрайте по картинке на белом фоне, уменьшенной до 8×8; далеко или неоднозначно – значка нет. Картинки – как у
// Pillow (pil.go): те же пиксели, те же расстояния.
package forms

import (
	"crypto/sha1"
	_ "embed"
	"encoding/binary"
	"encoding/hex"
	"math"
	"os"
	"slices"
	"sync"

	"github.com/1yes-pro/engine/internal/py"
)

//go:embed assets/sprite_x1.png
var spriteEmbedded []byte

const (
	iconStep, iconSize, iconGrid = 36, 16, 8
	iconMaxDist, iconMaxRatio    = 35.0, 0.8
)

// spriteBytes – спрайт: ENGINE_SPRITE или копия в assets (engine/forms/assets).
func spriteBytes() []byte {
	if p := os.Getenv("ENGINE_SPRITE"); p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		return b
	}
	return spriteEmbedded
}

// iconVec – _vec: картинка на белом фоне, уменьшенная до 8×8 (BOX), байтами RGB.
func iconVec(im *rgba) []uint8 {
	return resizeBoxRGB(im.alphaOverWhite(), im.W, im.H, iconGrid, iconGrid)
}

var cellsOnce = sync.OnceValue(func() [][]uint8 {
	sp, ok := decodePNG(spriteBytes())
	if !ok {
		return nil
	}
	var out [][]uint8
	for i := 0; i < (sp.W-iconSize)/iconStep+1; i++ {
		out = append(out, iconVec(sp.crop(i*iconStep, 0, i*iconStep+iconSize, iconSize)))
	}
	return out
})

// PNGSize – png_size: (ширина, высота) PNG по заголовку IHDR; ok=false – не PNG.
func PNGSize(png []byte) (int, int, bool) {
	if len(png) < 24 || string(png[:8]) != "\x89PNG\r\n\x1a\n" {
		return 0, 0, false
	}
	return int(binary.BigEndian.Uint32(png[16:20])), int(binary.BigEndian.Uint32(png[20:24])), true
}

// SpritePNG – sprite_png: значок спрайта (16×16) PNG-ом; nil – нет спрайта.
func SpritePNG(index int) []byte {
	sp, ok := decodePNG(spriteBytes())
	if !ok {
		return nil
	}
	return sp.crop(index*iconStep, 0, index*iconStep+iconSize, iconSize).encodePNG()
}

// adapted – значки спрайта, нарисованные по значкам картинок-коллекций конфигураций: хеш глифа → значок спрайта.
var adapted = map[string]any{
	"c01d706b0b808fa2": 98, "358fbbcf770fd002": 56, "d5cc254d9ea50db7": 84, "c7d20d5c25cc56b5": 78,
	"68fbc4b4b4262719": 83, "1adbe1e9ff9ed2f3": 28, "e631d078977ababb": 40,
}

// kit – векторные значки UI-кита продукта по глифам видов элементов финансового отчёта.
var kit = map[string]any{
	"c01d706b0b808fa2": "Source", "d4d42ce0aacce7cc": "Source", "106a3647071c9ee0": "Source",
	"358fbbcf770fd002": "Text", "45218041bcde26f1": "Text", "d24df2788eaebc9a": "Text",
	"5eae9b8539a87a80": "Edit", "c99aabcdb07cdee7": "Edit", "249471e6525b233b": "Edit",
	"92dfdfce105f3184": "Rouble", "8ad82817e3bdde20": "Rouble", "c15ad3d3f72d8f8e": "Rouble",
	"56cfed2b69face12": "Info", "8fa34ffc4a3bdfcd": "Info", "c4215c15812bf8d5": "Info",
	"c7d20d5c25cc56b5": "Forms", "819012305a3afc08": "Forms", "9888cf30a5a439df": "Forms",
	"d14c432101b955c4": "Height", "30d58238e108e132": "Height", "ede98ee18472eb69": "Height",
	"ec713594af8ea807": "Width", "243b580538c5c9d9": "Width", "1c0489aa3a26d4c8": "Width",
	"be07e8c98c3fad25": "Union", "f4eb17aaceea13b3": "Union", "e7da3a65a5f324f8": "Union",
	"cdd4fdc2d6928f17": "DinamicGroup", "995bf7d1b8268648": "DinamicGroup", "532468c978f0e796": "DinamicGroup",
	"c000a5b70f32ceb5": "DinamicGroup", "65c0c86d763e6963": "DinamicGroup", "7dc2bd6111a57962": "DinamicGroup",
	"0bf82208c5ff5284": "fincontrolling", "4d1d10823cfdb70d": "fincontrolling",
	"2a9b57b0fd145257": "fincontrolling",
	"70d89d8093d289b8": "Cell",
	"ae7a9c03aa9b91fd": "Height", "cd33242799873a91": "Width",
	"1adbe1e9ff9ed2f3": "Service",
	"8fa5e3d251a4fd2f": "Rouble", "1856c8ca45a241bd": "Rouble", "afe793617b0dcc74": "Rouble",
	"bc0f24a031a6a803": "Rouble", "f658857b0f71f27d": "Rouble", "76e152f1493ae232": "Rouble",
	"7e82ba942fa620b4": "Rouble", "0b4d07854da58fb5": "Rouble", "7005fc05310ff7d0": "Rouble",
	"a599046b02db58ff": "Rouble", "0d66d207b7bfb94e": "Rouble", "904fa44cd2946796": "Rouble",
	"cede2c37b0f66ec5": "Rouble", "b657eb37b2af96f3": "Rouble", "77fbeeb54c773cd4": "Rouble",
}

// CollectionKit – collection_kit: картинка-коллекция → {индекс: значок UI-кита}.
func CollectionKit(png []byte) *py.Dict[int, any] { return collection(png, kit) }

// CollectionIcons – collection_icons: картинка-коллекция → {индекс: значок спрайта}.
func CollectionIcons(png []byte) *py.Dict[int, any] { return collection(png, adapted) }

func collection(png []byte, table map[string]any) *py.Dict[int, any] {
	out := py.NewDict[int, any]()
	w, h, ok := PNGSize(png)
	if !ok || h == 0 {
		return out
	}
	im, ok := decodePNG(png)
	if !ok {
		return out
	}
	for i := 0; i < w/h; i++ {
		sum := sha1.Sum(im.crop(i*h, 0, i*h+h, h).Pix)
		key := hex.EncodeToString(sum[:])[:16]
		if v, ok := table[key]; ok {
			out.Set(i, v)
		}
	}
	return out
}

// Nearest – nearest: индекс значка спрайта для картинки (PNG); ok=false – далеко или неоднозначно.
func Nearest(png []byte) (int, bool) {
	cells := cellsOnce()
	if len(png) == 0 || len(cells) < 2 {
		return 0, false
	}
	im, ok := decodePNG(png)
	if !ok {
		return 0, false
	}
	v := iconVec(im)
	type di struct {
		d float64
		i int
	}
	ds := make([]di, len(cells))
	for i, c := range cells {
		s := 0
		for j := 0; j < len(v) && j < len(c); j++ {
			d := int(v[j]) - int(c[j])
			s += d * d
		}
		ds[i] = di{math.Pow(float64(s)/float64(len(v)), 0.5), i}
	}
	slices.SortStableFunc(ds, func(a, b di) int {
		switch {
		case a.d < b.d:
			return -1
		case a.d > b.d:
			return 1
		}
		return a.i - b.i
	})
	d0, i0, d1 := ds[0].d, ds[0].i, ds[1].d
	if d0 <= iconMaxDist && d0 <= iconMaxRatio*d1 {
		return i0, true
	}
	return 0, false
}
