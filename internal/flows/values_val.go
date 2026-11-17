// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/flows/values.py: значения вывода – кортежи Python – и их наборы (frozenset).
package flows

import (
	"crypto/sha1"
	"encoding/hex"
	"io"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
)

// Значение – кортеж Python values.py (описание видов – в values.go). Равенство значений – равенство ключа: ключ –
// каноническая запись кортежа (encValue), та же, что у стенда для Python (conform_py/flows_values.py vkey). Наборы
// перебираются по возрастанию ключа: порядок set Python – хеши строк и id узлов разбора, стенд ставит Python этот
// порядок (PYBUGS.md).
//
// Запись: None – 01; bool – 02 00|01; int – 03, знак (01 – меньше нуля, 02 – нет), длина двумя байтами (у
// отрицательных – дополнение до 65535), цифры (у отрицательных – дополнение до 9); str – 04, байты UTF-8 (00 – 00 FF),
// 00 01; кортеж – 05, элементы, 00; набор – 07 и SHA-1 записи «06, элементы по возрастанию, 00». Сравнение записей
// байтами – порядок элементов, затем длины. Набор – свёрткой: значения – граф с общими частями (место коллекции
// несёт контекст вызова, а в нём – наборы аргументов с коллекциями других контекстов), развёрнутая запись растёт
// экспоненциально с глубиной вызовов (модуль формы erp26-vendor: > 5 ГБ), свёртка – линейно. Источник значения (tab,
// row, heap) с записью длиннее subRaw – 08 и SHA-1 его записи: тексты запросов (сотни КБ) не копируются в запись каждой
// таблицы, строки и копии коллекции. Порядок строк – как у str Python: тот же, что у наборов имён и типов в Go.

const (
	encEnd    = 0x00
	encNone   = 0x01
	encBool   = 0x02
	encInt    = 0x03
	encStr    = 0x04
	encTuple  = 0x05
	encSet    = 0x06
	encDigest = 0x07
	encSub    = 0x08
)

// subRaw – длиннее этого запись вложенного значения (источник tab, row, heap) входит в запись свёрткой.
const subRaw = 64

type venc []byte

func (b venc) none() venc { return append(b, encNone) }

func (b venc) boolean(x bool) venc {
	if x {
		return append(b, encBool, 1)
	}
	return append(b, encBool, 0)
}

func (b venc) num(n int) venc {
	if n == math.MinInt {
		return b.digits(true, strconv.Itoa(-n))
	}
	var a [20]byte // цифры – на стеке (ключи memo – на каждом выражении)
	if n < 0 {
		return vencDigits(b, true, strconv.AppendInt(a[:0], int64(-n), 10))
	}
	return vencDigits(b, false, strconv.AppendInt(a[:0], int64(n), 10))
}

// digits – целое цифрами (без знака): Python int любой длины.
func (b venc) digits(neg bool, ds string) venc { return vencDigits(b, neg, ds) }

func vencDigits[S string | []byte](b venc, neg bool, ds S) venc {
	b = append(b, encInt)
	if !neg {
		return append(append(b, 2, byte(len(ds)>>8), byte(len(ds))), ds...)
	}
	n := 65535 - len(ds)
	b = append(b, 1, byte(n>>8), byte(n))
	for i := 0; i < len(ds); i++ {
		b = append(b, '9'-ds[i]+'0')
	}
	return b
}

func (b venc) str(s string) venc {
	b = append(b, encStr)
	for i := 0; i < len(s); i++ {
		if s[i] == 0 {
			b = append(b, 0, 0xFF)
		} else {
			b = append(b, s[i])
		}
	}
	return append(b, 0, 1)
}

// strHead – байт записи строки до её текста (метка).
const strHead = 1

func (b venc) open() venc { return append(b, encTuple) }
func (b venc) end() venc  { return append(b, encEnd) }
func (b venc) raw(k string) venc {
	return append(b, k...)
}

func (b venc) typ(t Typ) venc { return b.open().str(t.Kind).str(t.Name).end() }

// Typ – тип объекта: (вид, имя в нижнем регистре); имя "*" – любой объект вида, ("*", "*") – любая ссылка.
type Typ struct{ Kind, Name string }

// QIdx – номер запроса пакета у ("q"|"res"|"sel", текст, номер): None – последний, "any" – любой не ПОМЕСТИТЬ.
type QIdx struct {
	K   uint8  // QNone, QInt, QAny
	N   int    // QInt: номер (вне int – math.MaxInt, цифры – Big)
	Big string // QInt вне int: цифры числа
}

const (
	QNone uint8 = iota
	QInt
	QAny
)

func (b venc) qidx(q QIdx) venc {
	switch q.K {
	case QInt:
		if q.Big != "" {
			return b.digits(false, q.Big)
		}
		return b.num(q.N)
	case QAny:
		return b.str("any")
	}
	return b.none()
}

// ValPlace – место коллекции ("heap", контекст, место, вид): номер оператора-присваивания (Tag "") или ("e"|"call",
// узел) – Новый без своей переменной и копия результата функции; узел – номер по порядку (ValProc.place).
type ValPlace struct {
	Tag string
	N   int
}

func (b venc) place(p ValPlace) venc {
	if p.Tag == "" {
		return b.num(p.N)
	}
	return b.open().str(p.Tag).num(p.N).end()
}

// ValChk – проверка типа: (типы, верно ли).
type ValChk struct {
	Typs  []string
	Sense bool
}

func (b venc) chks(cs []ValChk) venc {
	b = b.open()
	for _, c := range cs {
		b = b.open().open()
		for _, t := range c.Typs {
			b = b.str(t)
		}
		b = b.end().boolean(c.Sense).end()
	}
	return b.end()
}

// ValRowChk – поле строки, проверенное до Возврат (_narrowed): (поле, (проверки пути, ...)).
type ValRowChk struct {
	Field string
	Alts  [][]ValChk
}

// Val – значение (кортеж Python).
type Val struct {
	Tag     string // первый элемент кортежа; источник формы ("form", путь, имя) – "fsrc"
	T       Typ    // obj, ref, fdata, moves, mgr; ts
	New     int8   // obj: -1 – None, 0 – False, 1 – True
	How     string // obj, ref
	S       string // s, type, cmod, form, mgrs (вид), q/res/sel/batch (текст), ts (часть), fsrc (путь)
	S2      string // fsrc: имя; heap: вид
	Idx     QIdx   // q, res, sel
	N       int    // param: номер
	Chk     []ValChk
	Rows    []ValRowChk // row: проверки полей (HasRows – кортеж из трёх)
	HasRows bool
	Src     *Val  // tab, row: источник; heap: основа (копия результата функции) | nil
	Set     *VSet // elems; kv – ключи
	Set2    *VSet // kv – значения
	Ck      string
	Place   ValPlace
	key     string
	dig     string // SHA-1 записи, если она длиннее subRaw: так она входит в запись значения, где это значение – источник
}

// Key – каноническая запись значения.
func (v *Val) Key() string { return v.key }

// enc – запись значения и начало в ней текста S (-1 – S не пишется): S без 00 – срез записи, текст в памяти один раз.
func (v *Val) enc() (string, int) {
	b := make(venc, 0, 48+len(v.S)+len(v.Ck)).open()
	at := -1
	tag := v.Tag
	if tag == "fsrc" {
		tag = "form"
	}
	b = b.str(tag)
	switch v.Tag {
	case "obj":
		b = b.typ(v.T)
		switch v.New {
		case -1:
			b = b.none()
		default:
			b = b.boolean(v.New == 1)
		}
		b = b.str(v.How)
	case "ref":
		b = b.typ(v.T).str(v.How)
	case "fdata", "mgr", "moves":
		b = b.typ(v.T)
	case "mgrs", "cmod", "form", "batch", "s", "type":
		at = len(b) + strHead
		b = b.str(v.S)
	case "tab":
		b = b.sub(v.Src)
	case "row":
		b = b.sub(v.Src)
		if v.HasRows {
			b = b.open()
			for _, r := range v.Rows {
				b = b.open().str(r.Field).open()
				for _, a := range r.Alts {
					b = b.chks(a)
				}
				b = b.end().end()
			}
			b = b.end()
		}
	case "q", "res", "sel":
		at = len(b) + strHead
		b = b.str(v.S).qidx(v.Idx)
	case "ts":
		b = b.typ(v.T)
		at = len(b) + strHead
		b = b.str(v.S)
	case "fsrc":
		at = len(b) + strHead
		b = b.str(v.S).str(v.S2)
	case "heap":
		b = b.raw(v.Ck).place(v.Place).str(v.S2)
		if v.Src != nil {
			b = b.sub(v.Src)
		}
	case "elems":
		b = b.raw(v.Set.Key())
	case "kv":
		b = b.open().raw(v.Set.Key()).raw(v.Set2.Key()).end()
	case "param":
		b = b.num(v.N).chks(v.Chk)
	}
	return string(b.end()), at
}

func mkVal(v Val) *Val {
	p := &v
	key, at := p.enc()
	p.key = key
	if at >= 0 && strings.IndexByte(p.S, 0) < 0 { // без 00 текст в записи – как есть
		p.S = key[at : at+len(p.S)]
	}
	if len(key) > subRaw {
		h := sha1.Sum([]byte(key))
		p.dig = string(h[:])
	}
	return p
}

// sub – вложенное значение-источник: запись целиком или, если она длиннее subRaw, 08 и её SHA-1 (тексты запросов в
// таблицах, строках и копиях коллекций не копируются в каждую запись).
func (b venc) sub(v *Val) venc {
	if v.dig == "" {
		return b.raw(v.key)
	}
	return append(append(b, encSub), v.dig...)
}

func valObj(t Typ, nw int8, how string) *Val {
	return mkVal(Val{Tag: "obj", T: t, New: nw, How: how})
}
func valRef(t Typ, how string) *Val        { return mkVal(Val{Tag: "ref", T: t, How: how}) }
func valT(tag string, t Typ) *Val          { return mkVal(Val{Tag: tag, T: t}) }
func valS(tag, s string) *Val              { return mkVal(Val{Tag: tag, S: s}) }
func valQ(tag, text string, idx QIdx) *Val { return mkVal(Val{Tag: tag, S: text, Idx: idx}) }
func valSrc(tag string, src *Val) *Val     { return mkVal(Val{Tag: tag, Src: src}) }
func valTS(t Typ, part string) *Val        { return mkVal(Val{Tag: "ts", T: t, S: part}) }
func valFormSrc(path, name string) *Val    { return mkVal(Val{Tag: "fsrc", S: path, S2: name}) }
func valElems(s *VSet) *Val                { return mkVal(Val{Tag: "elems", Set: s}) }
func valKV(keys, vals *VSet) *Val          { return mkVal(Val{Tag: "kv", Set: keys, Set2: vals}) }
func valParam(n int, chk []ValChk) *Val    { return mkVal(Val{Tag: "param", N: n, Chk: chk}) }
func valRow(src *Val, rows []ValRowChk) *Val {
	return mkVal(Val{Tag: "row", Src: src, Rows: rows, HasRows: true})
}
func valHeap(ck string, at ValPlace, kind string, base *Val) *Val {
	return mkVal(Val{Tag: "heap", Ck: ck, Place: at, S2: kind, Src: base})
}

var (
	// ValUnknown – ("?",): значение неизвестно; ValPV – ("pv",): выведено из параметров.
	ValUnknown = mkVal(Val{Tag: "?"})
	ValPV      = mkVal(Val{Tag: "pv"})
	valRecset  = mkVal(Val{Tag: "recset"})
	// ValUNK, ValPVS, ValNONE – frozenset((UNKNOWN,)), frozenset((PV,)), frozenset().
	ValUNK  = vsetSorted([]*Val{ValUnknown})
	ValPVS  = vsetSorted([]*Val{ValPV})
	ValNONE = &VSet{}
)

func init() {
	ValUNK.Key()
	ValPVS.Key()
	ValNONE.Key()
}

// ---------- наборы ----------

// VSet – frozenset значений: по возрастанию ключа, без повторов; не менять.
type VSet struct {
	items []*Val
	key   string
	keyed bool
}

func vsetSorted(items []*Val) *VSet { return &VSet{items: items} }

// vsetOf – набор из значений в любом порядке.
func vsetOf(xs ...*Val) *VSet {
	if len(xs) == 0 {
		return ValNONE
	}
	xs = slices.Clone(xs)
	slices.SortFunc(xs, func(a, b *Val) int { return strings.Compare(a.key, b.key) })
	xs = slices.CompactFunc(xs, func(a, b *Val) bool { return a.key == b.key })
	return &VSet{items: xs}
}

// Items – значения по возрастанию ключа.
func (s *VSet) Items() []*Val { return s.items }

// Len – len(s).
func (s *VSet) Len() int { return len(s.items) }

// Key – каноническая запись набора: 07 и SHA-1 записи его элементов.
func (s *VSet) Key() string {
	if !s.keyed {
		h := sha1.New()
		h.Write([]byte{encSet})
		for _, v := range s.items {
			io.WriteString(h, v.key)
		}
		h.Write([]byte{encEnd})
		s.key, s.keyed = string(h.Sum([]byte{encDigest})), true
	}
	return s.key
}

func (s *VSet) find(k string) (int, bool) {
	return slices.BinarySearchFunc(s.items, k, func(v *Val, k string) int { return strings.Compare(v.key, k) })
}

// Has – v in s.
func (s *VSet) Has(v *Val) bool {
	_, ok := s.find(v.key)
	return ok
}

// Eq – s == o.
func (s *VSet) Eq(o *VSet) bool {
	if s == o {
		return true
	}
	if len(s.items) != len(o.items) {
		return false
	}
	for i, v := range s.items {
		if v.key != o.items[i].key {
			return false
		}
	}
	return true
}

// Union – s | o.
func (s *VSet) Union(o *VSet) *VSet {
	switch {
	case len(o.items) == 0 || s == o:
		return s
	case len(s.items) == 0:
		return o
	}
	out := make([]*Val, 0, len(s.items)+len(o.items))
	i, j := 0, 0
	for i < len(s.items) && j < len(o.items) {
		switch c := strings.Compare(s.items[i].key, o.items[j].key); {
		case c < 0:
			out = append(out, s.items[i])
			i++
		case c > 0:
			out = append(out, o.items[j])
			j++
		default:
			out = append(out, s.items[i])
			i++
			j++
		}
	}
	out = append(append(out, s.items[i:]...), o.items[j:]...)
	if len(out) == len(s.items) {
		return s
	}
	if len(out) == len(o.items) {
		return o
	}
	return &VSet{items: out}
}

// Minus – s - o.
func (s *VSet) Minus(o *VSet) *VSet {
	if len(o.items) == 0 || len(s.items) == 0 {
		return s
	}
	out := make([]*Val, 0, len(s.items))
	for _, v := range s.items {
		if !o.Has(v) {
			out = append(out, v)
		}
	}
	if len(out) == len(s.items) {
		return s
	}
	return &VSet{items: out}
}

// With – s | {v}.
func (s *VSet) With(v *Val) *VSet {
	i, ok := s.find(v.key)
	if ok {
		return s
	}
	out := make([]*Val, 0, len(s.items)+1)
	out = append(append(append(out, s.items[:i]...), v), s.items[i:]...)
	return &VSet{items: out}
}

// Filter – frozenset(v for v in s if keep(v)).
func (s *VSet) Filter(keep func(*Val) bool) *VSet {
	var out []*Val
	for i, v := range s.items {
		if !keep(v) {
			if out == nil {
				out = append(make([]*Val, 0, len(s.items)), s.items[:i]...)
			}
			continue
		}
		if out != nil {
			out = append(out, v)
		}
	}
	if out == nil {
		return s
	}
	if len(out) == 0 {
		return ValNONE
	}
	return &VSet{items: out}
}

// Any – any(f(v) for v in s), по возрастанию ключа.
func (s *VSet) Any(f func(*Val) bool) bool {
	return slices.ContainsFunc(s.items, f)
}

// vacc – set(), который наполняют: значения по ключу.
type vacc struct {
	m     map[string]*Val
	items []*Val
}

func (a *vacc) add(v *Val) {
	if a.m == nil {
		a.m = map[string]*Val{}
	}
	if _, ok := a.m[v.key]; !ok {
		a.m[v.key] = v
		a.items = append(a.items, v)
	}
}

func (a *vacc) addSet(s *VSet) {
	for _, v := range s.items {
		a.add(v)
	}
}

func (a *vacc) has(v *Val) bool {
	_, ok := a.m[v.key]
	return ok
}

func (a *vacc) len() int { return len(a.items) }

// freeze – frozenset(a).
func (a *vacc) freeze() *VSet { return vsetOf(a.items...) }

// ---------- запись → дерево (стенд, отчёт) ----------

// valDecode – каноническая запись → дерево: кортеж – []any, набор (свёртка) – ["#", hex], строка, int, bool, nil.
func valDecode(k string) any {
	v, _ := decodeAt(k, 0)
	return v
}

func decodeAt(k string, i int) (any, int) {
	switch k[i] {
	case encNone:
		return nil, i + 1
	case encBool:
		return k[i+1] == 1, i + 2
	case encInt:
		neg := k[i+1] == 1
		n := int(k[i+2])<<8 | int(k[i+3])
		if neg {
			n = 65535 - n
		}
		ds := []byte(k[i+4 : i+4+n])
		if neg {
			for j := range ds {
				ds[j] = '9' - ds[j] + '0'
			}
		}
		txt := string(ds)
		if neg {
			txt = "-" + txt
		}
		if x, err := strconv.Atoi(txt); err == nil {
			return x, i + 4 + n
		}
		x, _ := new(big.Int).SetString(txt, 10) // int Python вне int64
		return x, i + 4 + n
	case encStr:
		var b []byte
		j := i + 1
		for {
			if k[j] == 0 {
				if k[j+1] == 1 {
					return string(b), j + 2
				}
				b = append(b, 0)
				j += 2
				continue
			}
			b = append(b, k[j])
			j++
		}
	case encDigest: // набор внутри значения – свёрткой: ["#", 16 знаков SHA-1]
		return []any{"#", hex.EncodeToString([]byte(k[i+1 : i+9]))}, i + 1 + sha1.Size
	case encSub: // источник свёрткой – дерево даёт Val.Canon по самому источнику
		return nil, i + 1 + sha1.Size
	case encTuple, encSet:
		out := []any{}
		j := i + 1
		for k[j] != encEnd {
			var x any
			x, j = decodeAt(k, j)
			out = append(out, x)
		}
		return out, j + 1
	}
	panic("valDecode: неизвестная метка")
}

// Canon – значение деревом: кортеж – список, набор внутри значения – ["#", начало SHA-1 записи], место ("e", узел) –
// номер узла, источник (tab, row, heap) – целиком.
func (v *Val) Canon() any {
	t := valDecode(v.key)
	if v.Src != nil {
		at := 1
		if v.Tag == "heap" {
			at = 4
		}
		t.([]any)[at] = v.Src.Canon()
	}
	return t
}

// Canon – набор списком значений по возрастанию ключа.
func (s *VSet) Canon() any {
	out := make([]any, len(s.items))
	for i, v := range s.items {
		out[i] = v.Canon()
	}
	return out
}
