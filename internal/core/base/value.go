// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/base.py
//
// Package base – ядро исполнителя: значения (известно / неизвестно), состояние путей и слияние, объекты платформы,
// табличный документ и компоновка как объекты, модель формы, контекст модулей, функции платформы. Как в Python,
// это одна большая единица: разделы – по файлам (value.go – значения, coll.go – коллекции, state.go – пути, merge.go
// – слияние, platform.go – объекты платформы ...). Устройство и соответствие имён Python – docs/interpreter.md.
package base

import (
	"math"
	"math/big"
	"reflect"
	"strconv"
	"strings"

	"github.com/1yes-pro/engine/internal/py"
)

// Value – значение исполнения (любой объект Python): nil – Неопределено (None); bool; int64 | *big.Int – int Python
// (*big.Int – только вне int64, py.NormBig); float64; TInt, TFloat – число с источником; string; атомы – указатели
// (*Date, *Ref ...: «is» Python – равенство указателей, «==» – Eq); *Coll; *KV; Tuple – кортеж Python в служебных
// полях тел; синглтоны U, NULL, Missing, Blank.
type Value = any

// Tuple – кортеж Python (служебные значения тел: колонки выборки, прямоугольник области, источник документа).
type Tuple []Value

// ---------- синглтоны ----------

type unknownT struct{ _ byte }

func (*unknownT) String() string { return "?" }

type nullT struct{ name string }

type atomT struct{ _ byte }

var (
	// U – неизвестное значение (_Unknown).
	U = &unknownT{}
	// NULL – NULL запроса (_Null).
	NULL = &nullT{"null"}
	// Missing – пропущенный аргумент / нет значения (_MISSING): экземпляр _Null, но не NULL.
	Missing = &nullT{"missing"}
	// Blank – «не заполнено» в привязке записей (отбор компоновки, _BLANK).
	Blank = &atomT{}
)

// ---------- атомы ----------

// Date – дата: ГГГГММДДччммсс.
type Date struct{ S string }

// Ref – ссылка. Kind: empty – пустая, enum – значение перечисления, predef – предопределённый, filled – заполнена,
// какая – неизвестно (и виды примера мастера: base, sample ...). Type – справочникссылка.номенклатура ...; Name – имя
// значения перечисления или предопределённого в нижнем регистре. Pres, New, Born в равенстве не участвуют.
type Ref struct {
	Kind, Type, Name string
	Pres             Value // представление, если известно (None – nil)
	New              bool  // ссылка незаписанного объекта формы: по ней записей в базе нет
	Born             bool  // объект формы впервые записан в этом прогоне: в регистрах – только записи прогона
}

// TypeV – значение Тип("...").
type TypeV struct{ Name string }

// SysVal – значение системного перечисления.
type SysVal struct{ Enum, Name string }

// Item – элемент формы (имя в нижнем регистре); "" – какой, неизвестно.
type Item struct{ Key string }

// Sp – особый объект: form, items, obj, params, table, mgrs, mgr, sysenum, chars, kids, module, meta, cmod ...
type Sp struct{ Kind, Name string }

// OneOf – значение одно из названных, какое именно – неизвестно (ТипЗнч(Объект) в модуле формы объекта, имя
// приложения клиентского сеанса). Равенство решается, когда со всеми одинаково.
type OneOf struct{ Vals []Value }

// LinePart – строка кода MaybeLines: текст и «может быть».
type LinePart struct {
	Text  string
	Maybe bool
}

// MaybeLines – код строкой, собранный СтрСоединить из строк массива через перевод строки, часть строк – «может быть».
type MaybeLines struct{ Parts []LinePart }

// Some – заполненное значение простого типа, какое – неизвестно. Kind: str | num | Date | any. Pres – как значение
// показано в поле (в равенстве не участвует).
type Some struct {
	Kind string
	Pres Value
}

// AsDoc – реквизит объекта «пустой базы», заданный в профиле «как в документе: Реквизит»: при чтении – значение
// этого реквизита записываемого объекта (rt as_doc); читать не из чего – неизвестно. Key – реквизит документа в нижнем
// регистре, Name – как его назвал аналитик.
type AsDoc struct{ Key, Name string }

// String – str() Python.
func (a *AsDoc) String() string { return "как в документе: " + a.Name }

// DcsField – ПолеКомпоновкиДанных: путь к данным формы или имя элемента.
type DcsField struct{ Path string }

// Opaque – значение, которое на вид формы в редакторе не влияет (цвет, шрифт, картинка), – для отчёта.
type Opaque struct{ Kind, Text string }

// Qual – квалификатор ОписанияТипов: ("digits", N), ("fraction", N), ("length", N), ("datetime", Булево).
type Qual struct {
	K string
	V Value
}

// TypeDesc – ОписаниеТипов: имена типов (пусто – любой тип) и известные квалификаторы.
type TypeDesc struct {
	Names []string
	Quals []Qual
}

// Uid – УникальныйИдентификатор: равен только себе.
type Uid struct{ V string }

// ZeroUid – ZERO_UID: пустое значение типа УникальныйИдентификатор.
var ZeroUid = &Uid{"00000000-0000-0000-0000-000000000000"}

// AtLeast – количество элементов неполной коллекции: не меньше N.
type AtLeast struct{ N int }

// Bin – ДвоичныеДанные: байты; строкой – шестнадцатеричные пары через пробел.
type Bin struct{ B []byte }

// Text – строка, как Строка() у платформы.
func (b *Bin) Text() string {
	var sb strings.Builder
	for i, x := range b.B {
		if i > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteString(strconv.FormatUint(uint64(x)|0x100, 16)[1:])
	}
	return sb.String()
}

// XmlText – строка XML с сериализованным значением: снимок на момент записи; текст – свой детерминированный
// (XmlCanon). Равенство – по тексту (Eq1C).
type XmlText struct {
	Value Value
	text  string
	known bool // текст без неизвестного
	done  bool
}

// NewXmlText – XmlText(value).
func NewXmlText(v Value) *XmlText { return &XmlText{Value: v} }

// Text – детерминированный текст снимка; ok = false – в нём есть неизвестное (None).
func (x *XmlText) Text(rt *Rt) (string, bool) {
	if !x.done {
		x.text, x.known = XmlCanon(rt, x.Value, nil, nil)
		x.done = true
	}
	return x.text, x.known
}

// Maybe – объект-значение или Неопределено: пути разошлись, в одном – объект, в другом – Неопределено.
type Maybe struct{ V Value }

// MaybeItem – элемент списка, про который неизвестно, есть ли он (_MB): обход исполняет его тело ветвлением.
type MaybeItem struct{ V Value }

// KV – КлючИЗначение при обходе структуры или соответствия.
type KV struct{ Key, Value Value }

// Line – линия ячейки табличного документа (Новый Линия): толщина (int), вид.
type Line struct {
	Width Value
	Style string
}

// FontV – шрифт (Новый Шрифт): имя, размер, начертание; nil – как у исходного шрифта.
type FontV struct{ Face, Pt, Bold, Italic, Underline Value }

// EmptyDate – пустая дата 01.01.0001.
var EmptyDate = &Date{"00010101000000"}

// ---------- тождество и равенство Python ----------

// Is – «a is b» Python. Атомы и объекты – по указателю. Числа, строки, bool – по значению: в CPython тождество
// чисел и строк зависит от реализации (кеш малых целых, интернирование) – см. conform/PYBUGS.md; float – по битам
// (тот же объект NaN тождественен себе).
func Is(a, b Value) bool {
	switch x := a.(type) {
	case nil:
		return b == nil
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case int64:
		y, ok := b.(int64)
		return ok && x == y
	case *big.Int:
		y, ok := b.(*big.Int)
		return ok && (x == y || x.Cmp(y) == 0)
	case float64:
		y, ok := b.(float64)
		return ok && math.Float64bits(x) == math.Float64bits(y)
	case string:
		y, ok := b.(string)
		return ok && x == y
	case TInt:
		y, ok := b.(TInt)
		return ok && x.Src == y.Src && Is(x.V, y.V)
	case TFloat:
		y, ok := b.(TFloat)
		return ok && x.Src == y.Src && math.Float64bits(x.V) == math.Float64bits(y.V)
	case Tuple:
		y, ok := b.(Tuple)
		return ok && len(x) == len(y) && (len(x) == 0 || &x[0] == &y[0])
	case *Coll: // частые указатели – без reflect (слияние путей сравнивает каждое значение)
		y, ok := b.(*Coll)
		return ok && x == y
	case *unknownT:
		y, ok := b.(*unknownT)
		return ok && x == y
	case *Ref:
		y, ok := b.(*Ref)
		return ok && x == y
	}
	if b == nil {
		return false
	}
	ra, rb := reflect.ValueOf(a), reflect.ValueOf(b)
	if ra.Type() != rb.Type() {
		return false
	}
	switch ra.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Chan, reflect.Func, reflect.UnsafePointer:
		return ra.Pointer() == rb.Pointer()
	case reflect.Slice:
		return ra.Len() == rb.Len() && (ra.Len() == 0 || ra.Pointer() == rb.Pointer())
	}
	if ra.Comparable() {
		return a == b
	}
	return false
}

// Eq – «a == b» Python: числа (bool, int, float, с источником) – по значению, атомы-датаклассы – по полям (Ref – без
// Pres, New, Born; Some – без Pres), Bin – по байтам, кортежи – поэлементно; остальное – тождество.
func Eq(a, b Value) bool {
	if IsNumber(a) && IsNumber(b) {
		return py.Eq(Plain(a), Plain(b))
	}
	switch x := a.(type) {
	case nil:
		return b == nil
	case string:
		y, ok := b.(string)
		return ok && x == y
	case *Date:
		y, ok := b.(*Date)
		return ok && (x == y || x.S == y.S)
	case *Ref:
		y, ok := b.(*Ref)
		return ok && (x == y || x.Kind == y.Kind && x.Type == y.Type && x.Name == y.Name)
	case *TypeV:
		y, ok := b.(*TypeV)
		return ok && (x == y || x.Name == y.Name)
	case *SysVal:
		y, ok := b.(*SysVal)
		return ok && (x == y || x.Enum == y.Enum && x.Name == y.Name)
	case *Item:
		y, ok := b.(*Item)
		return ok && (x == y || x.Key == y.Key)
	case *Sp:
		y, ok := b.(*Sp)
		return ok && (x == y || x.Kind == y.Kind && x.Name == y.Name)
	case *OneOf:
		y, ok := b.(*OneOf)
		return ok && (x == y || seqEq(x.Vals, y.Vals))
	case *MaybeLines:
		y, ok := b.(*MaybeLines)
		if !ok || len(x.Parts) != len(y.Parts) {
			return false
		}
		for i, p := range x.Parts {
			if p != y.Parts[i] {
				return false
			}
		}
		return true
	case *Some:
		y, ok := b.(*Some)
		return ok && (x == y || x.Kind == y.Kind)
	case *DcsField:
		y, ok := b.(*DcsField)
		return ok && (x == y || x.Path == y.Path)
	case *AsDoc:
		y, ok := b.(*AsDoc)
		return ok && (x == y || *x == *y)
	case *Opaque:
		y, ok := b.(*Opaque)
		return ok && (x == y || *x == *y)
	case *TypeDesc:
		y, ok := b.(*TypeDesc)
		return ok && (x == y || tdEq(x, y))
	case *Uid:
		y, ok := b.(*Uid)
		return ok && (x == y || x.V == y.V)
	case *AtLeast:
		y, ok := b.(*AtLeast)
		return ok && (x == y || x.N == y.N)
	case *Bin:
		y, ok := b.(*Bin)
		return ok && string(x.B) == string(y.B)
	case *Line:
		y, ok := b.(*Line)
		return ok && (x == y || x.Style == y.Style && fieldEq(x.Width, y.Width))
	case *FontV:
		y, ok := b.(*FontV)
		return ok && (x == y || fieldEq(x.Face, y.Face) && fieldEq(x.Pt, y.Pt) && fieldEq(x.Bold, y.Bold) &&
			fieldEq(x.Italic, y.Italic) && fieldEq(x.Underline, y.Underline))
	case Tuple:
		y, ok := b.(Tuple)
		return ok && seqEq(x, y)
	case PyEqual:
		return Is(a, b) || x.PyEq(b)
	}
	return Is(a, b)
}

// PyEqual – значение не из base со своим «==» Python по содержимому: служебные свойства тел, которые rt хранит своими
// типами (словари, списки и кортежи Python: временные таблицы менеджера, происхождение значений движений). Слияние
// путей (jv) сравнивает их, как Python – dict, list и tuple.
type PyEqual interface{ PyEq(o Value) bool }

// fieldEq – сравнение поля датакласса Python (3.13 – по полям: «self.f == other.f»).
func fieldEq(a, b Value) bool { return Eq(a, b) }

// seqEq – кортежи и списки Python: поэлементно, тождество элемента – равенство (как PyObject_RichCompare в tuple).
func seqEq(a, b []Value) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !Is(a[i], b[i]) && !Eq(a[i], b[i]) {
			return false
		}
	}
	return true
}

func tdEq(x, y *TypeDesc) bool {
	if len(x.Names) != len(y.Names) || len(x.Quals) != len(y.Quals) {
		return false
	}
	for i, n := range x.Names {
		if n != y.Names[i] {
			return false
		}
	}
	for i, q := range x.Quals {
		if q.K != y.Quals[i].K || !Is(q.V, y.Quals[i].V) && !Eq(q.V, y.Quals[i].V) {
			return false
		}
	}
	return true
}

// ---------- ключи словарей Python ----------

type keyBig struct{ s string }
type keyFloat struct{ f float64 }
type keyDate struct{ s string }
type keyRef struct{ kind, typ, name string }
type keyTypeV struct{ name string }
type keySysVal struct{ enum, name string }
type keyItem struct{ key string }
type keySp struct{ kind, name string }
type keyStr struct{ kind, s string } // атомы с полями-кортежами: канонический текст

// KeyOf – ключ Go для словаря Python с ключом v: равные по «==» и hash ключи Python (1 == 1.0 == True, ссылки без
// представления) дают один ключ. Объекты без своего равенства – по указателю.
func KeyOf(v Value) any {
	switch x := v.(type) {
	case nil:
		return nil
	case string:
		return x
	case bool:
		if x {
			return int64(1)
		}
		return int64(0)
	case int64:
		return x
	case *big.Int:
		return keyBig{x.String()}
	case float64:
		if x == math.Trunc(x) && !math.IsInf(x, 0) {
			if x >= -9.2e18 && x <= 9.2e18 {
				return int64(x)
			}
			b, _ := new(big.Float).SetFloat64(x).Int(nil)
			return keyBig{b.String()}
		}
		return keyFloat{x}
	case TInt:
		return KeyOf(x.V)
	case TFloat:
		return KeyOf(x.V)
	case *Date:
		return keyDate{x.S}
	case *Ref:
		return keyRef{x.Kind, x.Type, x.Name}
	case *TypeV:
		return keyTypeV{x.Name}
	case *SysVal:
		return keySysVal{x.Enum, x.Name}
	case *Item:
		return keyItem{x.Key}
	case *Sp:
		return keySp{x.Kind, x.Name}
	case *DcsField:
		return keyStr{"f", x.Path}
	case *AsDoc:
		return keyStr{"asdoc", x.Key + "\x00" + x.Name}
	case *Uid:
		return keyStr{"g", x.V}
	case *Opaque:
		return keyStr{"o", x.Kind + "\x00" + x.Text}
	case *Some:
		return keyStr{"some", x.Kind}
	case *AtLeast:
		return keyStr{"atleast", strconv.Itoa(x.N)}
	case *Bin:
		return keyStr{"bin", string(x.B)}
	case *TypeDesc, *OneOf, *Line, *FontV, Tuple:
		return keyStr{"t", keyText(v)}
	}
	return v
}

// keyText – текст ключа значения с полями-кортежами.
func keyText(v Value) string {
	var sb strings.Builder
	var walk func(v Value)
	walk = func(v Value) {
		switch x := v.(type) {
		case *TypeDesc:
			sb.WriteString("TD(")
			for _, n := range x.Names {
				sb.WriteString(strconv.Quote(n) + ",")
			}
			sb.WriteString(";")
			for _, q := range x.Quals {
				sb.WriteString(q.K + "=")
				walk(q.V)
				sb.WriteString(",")
			}
			sb.WriteString(")")
		case *OneOf:
			sb.WriteString("OO(")
			for _, y := range x.Vals {
				walk(y)
				sb.WriteString(",")
			}
			sb.WriteString(")")
		case *Line:
			sb.WriteString("L(")
			walk(x.Width)
			sb.WriteString("," + x.Style + ")")
		case *FontV:
			sb.WriteString("F(")
			for _, y := range []Value{x.Face, x.Pt, x.Bold, x.Italic, x.Underline} {
				walk(y)
				sb.WriteString(",")
			}
			sb.WriteString(")")
		case Tuple:
			sb.WriteString("(")
			for _, y := range x {
				walk(y)
				sb.WriteString(",")
			}
			sb.WriteString(")")
		default:
			k := KeyOf(v)
			switch kk := k.(type) {
			case string:
				sb.WriteString(strconv.Quote(kk))
			case int64:
				sb.WriteString(strconv.FormatInt(kk, 10))
			case nil:
				sb.WriteString("None")
			default:
				sb.WriteString(reflect.TypeOf(k).String() + ":")
				switch p := k.(type) {
				case keyBig:
					sb.WriteString(p.s)
				case keyFloat:
					sb.WriteString(strconv.FormatFloat(p.f, 'g', -1, 64))
				case keyDate:
					sb.WriteString(p.s)
				case keyRef:
					sb.WriteString(p.kind + "|" + p.typ + "|" + p.name)
				case keyTypeV:
					sb.WriteString(p.name)
				case keySysVal:
					sb.WriteString(p.enum + "|" + p.name)
				case keyItem:
					sb.WriteString(p.key)
				case keySp:
					sb.WriteString(p.kind + "|" + p.name)
				case keyStr:
					sb.WriteString(p.kind + "|" + p.s)
				default:
					sb.WriteString(strconv.FormatUint(uint64(reflect.ValueOf(k).Pointer()), 16))
				}
			}
		}
	}
	walk(v)
	return sb.String()
}

// ---------- вид значения ----------

// Kind – вид значения для равенства 1С (_kind): undef, null, bool, num, str, xml, bin, имя класса атома (Date, Ref,
// TypeV, SysVal, DcsField, TypeDesc, Uid), Sp, item, obj; «?» – неизвестно.
func Kind(v Value) string {
	switch x := v.(type) {
	case nil:
		return "undef"
	case bool:
		return "bool"
	case string:
		return "str"
	case *Some:
		if x.Kind == "any" {
			return "?"
		}
		return x.Kind
	case *XmlText:
		return "xml"
	case *Bin:
		return "bin"
	case *Date:
		return "Date"
	case *Ref:
		return "Ref"
	case *TypeV:
		return "TypeV"
	case *SysVal:
		return "SysVal"
	case *DcsField:
		return "DcsField"
	case *TypeDesc:
		return "TypeDesc"
	case *Uid:
		return "Uid"
	case *Sp:
		if x.Kind == "module" {
			return "?"
		}
		return "Sp"
	case *Item:
		if x.Key != "" {
			return "item"
		}
		return "?"
	case *Coll:
		if x.Kind == "?" {
			return "?"
		}
		return "obj"
	}
	if v == NULL {
		return "null"
	}
	if IsNumber(v) {
		return "num"
	}
	return "?"
}
