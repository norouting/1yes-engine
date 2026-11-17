// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/fonts.py
//
// Package fonts – шрифты мер текста: файлы «<Шрифт>[ Bold].ttf» из ENGINE_FONT_DIR (config.FontDir) – Arial и шрифты
// макетов 1С. Python меряет текст Pillow: ImageFont.truetype(..., layout_engine=BASIC).getlength(строка). Здесь – та
// же ширина без Pillow, расчётом по таблицам TrueType так, как его делает FreeType 2.13.3 (сборка Pillow 11.3):
//
//   - глиф – по Unicode-подтаблице cmap (find_unicode_charmap: UCS-4, иначе последняя Unicode), FT_Get_Char_Index;
//   - продвижение глифа (FT_LOAD_DEFAULT, хинтинг TrueType v40 в режиме обратной совместимости – x не двигается, а
//     фантомные точки после программы глифа не сохраняются): pp1 = xMin − lsb, pp2 = pp1 + aw (единицы шрифта), обе –
//     FT_MulFix на x_scale = FT_DivFix(размер·64, unitsPerEm); horiAdvance = FT_PIX_ROUND(pp2 − pp1). У составного
//     глифа точки – последнего компонента с USE_MY_METRICS (рекурсивно), иначе свои; hdmx в этом режиме не берётся;
//   - кернинг – таблица kern (формат 0, FT_Get_Kerning FT_KERNING_DEFAULT: MulFix, при ppem < 25 – ·ppem/25,
//     FT_PIX_ROUND); GPOS у BASIC не участвует. Pillow прибавляет его к продвижению предыдущего глифа в целых пикселях
//     (PIXEL(delta) = округлённые px), а сумма – в 1/64: пара даёт ±1/64 px, как у Pillow;
//   - длина – int (32 бита) сумма продвижений в 1/64 px, getlength – она / 64.
//
// Сверено с Pillow на всех глифах cmap десяти файлов (Arial, Tahoma, Verdana, Times New Roman, Courier New – обычный
// и Bold) на размерах 1–1024 px и выборочно до 65535 px, кернинг – на всех парах таблиц (testdata/fonts, стенд fonts).
// Встроенные растровые глифы (EBLC у Courier New, ppem 4–21) не разбираются: их продвижения совпадают с контурными
// (сверено). Шрифт в родном режиме ClearType (INSTCTRL в prep) или CFF так не посчитать – у шрифтов исполнителя нет.
//
// Нет файла (или Pillow не открыл бы его) – nil: вызывающий оценивает ширину по числу символов.
package fonts

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/config"
	"github.com/1yes-pro/engine/internal/py"
)

// MaxStringLength – ImageFont.MAX_STRING_LENGTH: длиннее – ValueError «too many characters in string».
const MaxStringLength = 1_000_000

// Font – шрифт Pillow (FreeTypeFont) одного размера в px.
type Font struct {
	f     *face
	size  int64
	scale int64 // x_scale, 16.16
}

var (
	mu    sync.Mutex
	faces = map[string]*face{} // путь → разобранный файл; nil – не открылся
)

// Dir – каталог шрифтов (config.FONT_DIR); тесты подменяют.
var Dir = config.FontDir

// Get – font(size, face, bold): шрифт Pillow; nil – нет файла или размера (ValueError, OSError у Pillow).
func Get(size int64, faceName string, bold bool) *Font {
	name := faceName
	if bold {
		name += " Bold"
	}
	name += ".ttf"
	if size <= 0 {
		return nil // ValueError: font size must be greater than 0
	}
	if size > 65535 {
		return nil // OSError: invalid pixel size – и у файла, найденного поиском ниже
	}
	path := joinPath(Dir, name)
	f := open(path)
	if f == nil {
		// truetype(): OSError – файл с тем же именем в каталогах шрифтов системы (первый найденный)
		if alt := search(filepath.Base(path)); alt != "" {
			f = open(alt)
		}
	}
	if f == nil {
		return nil
	}
	return &Font{f: f, size: size, scale: divFix(size*64, f.upem)}
}

// joinPath – str(PurePosixPath(dir) / name).
func joinPath(dir, name string) string {
	if strings.HasPrefix(name, "/") {
		return filepath.Clean(name)
	}
	if dir == "" {
		dir = "."
	}
	return filepath.Clean(dir + "/" + name)
}

func open(path string) *face {
	mu.Lock()
	defer mu.Unlock()
	if f, ok := faces[path]; ok {
		return f
	}
	var f *face
	if data, err := os.ReadFile(path); err == nil {
		f, _ = parseFace(data)
	}
	faces[path] = f
	return f
}

// search – поиск файла ImageFont.truetype после OSError: каталоги шрифтов платформы, обход как os.walk (сверху
// вниз, порядок записей – как у каталога, в ссылки на каталоги не заходит); первый файл с тем же именем.
func search(base string) string {
	var dirs []string
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		dirs = []string{"/Library/Fonts", "/System/Library/Fonts", filepath.Join(home, "Library/Fonts")}
	case "linux":
		data := os.Getenv("XDG_DATA_HOME")
		if data == "" {
			data = filepath.Join(home, ".local/share")
		}
		xdg := []string{data}
		dd := os.Getenv("XDG_DATA_DIRS")
		if dd == "" {
			dd = "/usr/local/share:/usr/share"
		}
		xdg = append(xdg, strings.Split(dd, ":")...)
		for _, d := range xdg {
			dirs = append(dirs, d+"/fonts")
		}
	case "windows":
		if w := os.Getenv("WINDIR"); w != "" {
			dirs = append(dirs, filepath.Join(w, "fonts"))
		}
	}
	for _, d := range dirs {
		if p := walk(d, base); p != "" {
			return p
		}
	}
	return ""
}

func walk(dir, base string) string {
	f, err := os.Open(dir)
	if err != nil {
		return ""
	}
	es, err := f.ReadDir(-1) // порядок каталога, как os.scandir
	f.Close()
	if err != nil {
		return ""
	}
	var subs []string
	for _, e := range es {
		p := dir + "/" + e.Name()
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			if st, err := os.Stat(p); err == nil && st.IsDir() {
				continue // каталог по ссылке: os.walk не заходит (followlinks=False)
			}
		}
		if isDir {
			subs = append(subs, p)
			continue
		}
		if e.Name() == base {
			return p
		}
	}
	for _, s := range subs {
		if p := walk(s, base); p != "" {
			return p
		}
	}
	return ""
}

// Length – getlength(s): ширина строки в px (кратна 1/64).
func (ft *Font) Length(s string) float64 {
	if utf8.RuneCountInString(s) > MaxStringLength {
		py.Throw("ValueError", "too many characters in string")
	}
	f := ft.f
	var length int32
	var last uint32
	ppem := ft.size
	for _, r := range s {
		g := f.charIndex(uint32(r))
		m := f.metrics(g)
		if m.err != "" {
			py.Throw("OSError", m.err)
		}
		if last != 0 && g != 0 && f.kernAvail != 0 { // FT_HAS_KERNING
			if k := f.kerning(last, g); k != 0 {
				x := mulFix(k, ft.scale)
				if ppem < 25 {
					x = mulDiv(x, ppem, 25)
				}
				length += int32(pixRound(x) >> 6)
			}
		}
		length += int32(pixRound(mulFix(m.p1+m.aw, ft.scale) - mulFix(m.p1, ft.scale)))
		last = g
	}
	return float64(length) / 64
}
