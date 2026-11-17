// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт CPython 3.13 Modules/_sre/sre_lib.h (SRE(search), SRE(charset)): отбор позиций поиска по первому символу.
//
// У sre есть только набор первого символа из INFO (_get_charset_prefix: без регистра, без \b и просмотра в начале).
// Здесь набор выводится из самого кода: утверждения нулевой ширины пропускаются, ветви и необязательные части
// объединяются, сравнение без учёта регистра раскрывается в явный набор (как в fast.go). Позиция, где символ не из
// набора, совпасть не может – SRE(match) там отказал бы, ничего не оставив в состоянии (метки и lastindex перед
// каждой попыткой и так сбрасываются), так что пропуск не меняет результат. Шаблон, который может совпасть пустым,
// набора не получает.
package pyre

import (
	"encoding/binary"
	"sync"
	"unicode/utf8"
)

// noHints – без подсказок отсюда (first и aux): тесты сверяют движок с ними и без них.
var noHints bool

// runeSet – набор символов для просмотра строки UTF-8 без декодирования на каждом шаге: ASCII и двухбайтовые
// (до U+07FF: кириллица, латиница с диакритикой) – битами, остальное – диапазонами.
type runeSet struct {
	ascii [2]uint64
	two   [32]uint64 // [первый байт & 0x1f] – бит (второй байт & 0x3f)
	hi    []rng      // от U+0800
}

// runeSets – одинаковые наборы – один экземпляр на процесс (набор после сборки не меняется): шаблонов в кеше (Cached)
// тысячи, у каждого символа без учёта регистра – свой набор в 300 байт (impact на большом корпусе – под 100 МБ).
var runeSets sync.Map // содержимое набора → *runeSet

func newRuneSet(set []rng) *runeSet {
	rs := &runeSet{}
	for _, r := range set {
		for c := r.lo; c <= r.hi && c < 0x800; c++ {
			if c < 0x80 {
				rs.ascii[c>>6] |= 1 << (c & 63)
			} else {
				rs.two[c>>6] |= 1 << (c & 63)
			}
		}
		if r.hi >= 0x800 {
			rs.hi = append(rs.hi, rng{max(r.lo, 0x800), r.hi})
		}
	}
	key := make([]byte, 0, 8*(len(rs.ascii)+len(rs.two))+8*len(rs.hi))
	for _, w := range rs.ascii {
		key = binary.LittleEndian.AppendUint64(key, w)
	}
	for _, w := range rs.two {
		key = binary.LittleEndian.AppendUint64(key, w)
	}
	for _, r := range rs.hi {
		key = binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(key, uint32(r.lo)), uint32(r.hi))
	}
	v, _ := runeSets.LoadOrStore(string(key), rs)
	return v.(*runeSet)
}

func (rs *runeSet) has(c rune) bool {
	switch {
	case c < 0:
		return false
	case c < 0x80:
		return rs.ascii[c>>6]&(1<<(c&63)) != 0
	case c < 0x800:
		return rs.two[c>>6]&(1<<(c&63)) != 0
	}
	return inRanges(rs.hi, c)
}

// index – первая позиция q в [p, end) с символом из набора (шаг – как у state.char: неверный UTF-8 – по байту, символ
// U+FFFD); -1 – нет.
func (rs *runeSet) index(s string, p, end int) int {
	for p < end {
		c := s[p]
		if c < utf8.RuneSelf {
			if rs.ascii[c>>6]&(1<<(c&63)) != 0 {
				return p
			}
			p++
			continue
		}
		if c >= 0xc2 && c <= 0xdf && p+1 < len(s) && s[p+1]&0xc0 == 0x80 {
			if rs.two[c&0x1f]&(1<<(s[p+1]&63)) != 0 {
				return p
			}
			p += 2
			continue
		}
		r, w := utf8.DecodeRuneInString(s[p:])
		if rs.has(r) {
			return p
		}
		p += w
	}
	return -1
}

// firstSet – набор первого символа совпадения кода (после INFO); nil – не вывести или шаблон может совпасть пустым.
func firstSet(code []uint32) *runeSet {
	pc := 0
	if code[0] == opINFO {
		pc = 1 + int(code[1])
	}
	return newFirstAn(code).cont(pc)
}

func newFirstAn(code []uint32) *firstAn {
	return &firstAn{code: code, memo: map[int]firstRes{}, budget: 4*len(code) + 64}
}

// cont – набор первого символа продолжения с pc, если без символа оно до конца тела не дойдёт; иначе nil.
func (fa *firstAn) cont(pc int) *runeSet {
	r := fa.walk(pc)
	if !r.ok || r.end {
		return nil
	}
	if len(r.set) == 1 && r.set[0].lo == 0 && r.set[0].hi == utf8.MaxRune {
		return nil
	}
	return newRuneSet(r.set)
}

// firstRes – что может взять код с позиции: set – первые символы, end – может дойти до конца тела (SUCCESS, *_UNTIL),
// не взяв ни одного; ok=false – не разобрать.
type firstRes struct {
	set     []rng
	end, ok bool
}

type firstAn struct {
	code   []uint32
	memo   map[int]firstRes
	budget int
}

func (fa *firstAn) walk(pc int) firstRes {
	if r, ok := fa.memo[pc]; ok {
		return r
	}
	if fa.budget--; fa.budget < 0 {
		return firstRes{}
	}
	r := fa.walk1(pc)
	fa.memo[pc] = r
	return r
}

// item – набор односимвольного элемента кода с pc.
func (fa *firstAn) item(pc int) ([]rng, bool) {
	code := fa.code
	switch code[pc] {
	case opLITERAL, opNOT_LITERAL, opLITERAL_IGNORE, opLITERAL_UNI_IGNORE, opNOT_LITERAL_IGNORE,
		opNOT_LITERAL_UNI_IGNORE, opANY, opANY_ALL, opIN, opIN_IGNORE, opIN_UNI_IGNORE:
		return setOfCode(code[pc:]), true
	case opCATEGORY:
		return categoryRanges(code[pc+1]), true
	}
	return nil, false
}

// alt – объединение двух путей: первые символы обоих, конец – если может любой.
func alt(a, b firstRes) firstRes {
	if !a.ok || !b.ok {
		return firstRes{}
	}
	return firstRes{set: union(a.set, b.set), end: a.end || b.end, ok: true}
}

func (fa *firstAn) walk1(pc int) firstRes {
	code := fa.code
	for {
		switch op := code[pc]; op {
		case opMARK, opAT:
			pc += 2
		case opASSERT, opASSERT_NOT, opINFO, opJUMP:
			pc += 1 + int(code[pc+1])
		case opSUCCESS, opMAX_UNTIL, opMIN_UNTIL:
			return firstRes{end: true, ok: true}
		case opFAILURE:
			return firstRes{ok: true}
		case opBRANCH:
			// <BRANCH> <skip> ветвь <JUMP> ... <FAILURE>
			acc := firstRes{ok: true}
			for p := pc + 1; code[p] != 0; p += int(code[p]) {
				if acc = alt(acc, fa.walk(p+1)); !acc.ok {
					return acc
				}
			}
			return acc
		case opREPEAT_ONE, opMIN_REPEAT_ONE, opPOSSESSIVE_REPEAT_ONE:
			// <op> <skip> <min> <max> элемент <SUCCESS> хвост
			set, ok := fa.item(pc + 4)
			if !ok {
				return firstRes{}
			}
			if code[pc+2] >= 1 {
				return firstRes{set: set, ok: true}
			}
			return alt(firstRes{set: set, ok: true}, fa.walk(pc+1+int(code[pc+1])))
		case opREPEAT, opPOSSESSIVE_REPEAT:
			// <op> <skip> <min> <max> тело <MAX_UNTIL|MIN_UNTIL|SUCCESS> хвост
			body := fa.walk(pc + 4)
			if !body.ok || code[pc+2] >= 1 && !body.end {
				return body
			}
			return alt(firstRes{set: body.set, ok: true}, fa.walk(pc+2+int(code[pc+1])))
		case opATOMIC_GROUP:
			// <ATOMIC_GROUP> <skip> тело <SUCCESS> хвост
			body := fa.walk(pc + 2)
			if !body.ok || !body.end {
				return body
			}
			return alt(firstRes{set: body.set, ok: true}, fa.walk(pc+1+int(code[pc+1])))
		case opGROUPREF_EXISTS:
			// <GROUPREF_EXISTS> <группа> <skip> да <JUMP> нет
			return alt(fa.walk(pc+3), fa.walk(pc+1+int(code[pc+2])))
		default:
			if set, ok := fa.item(pc); ok {
				return firstRes{set: set, ok: true}
			}
			return firstRes{} // обратные ссылки, LOCALE
		}
	}
}

// ---------- таблица по коду для SRE(match) ----------

// auxInfo – подсказка движку по слову кода (только отказы, которые SRE(match) получил бы сам на первом же шаге):
//   - у IN*: точный набор символов элемента (вместо разбора SRE(charset) на каждом символе);
//   - у слова <skip> ветви BRANCH: набор первого символа ветви с продолжением – ветвь, которая на этом символе
//     сразу откажет, не пробуется (у sre так только для ветвей с LITERAL и IN в начале);
//   - у слова <skip> REPEAT_ONE и MIN_REPEAT_ONE: набор первого символа хвоста – позиции возврата, где хвост сразу
//     откажет, пропускаются (у sre так только для хвоста с LITERAL); only – наборы элемента и хвоста не пересекаются:
//     хвост может начаться только сразу за всеми повторами.
type auxInfo struct {
	set  *runeSet
	only bool
}

// buildAux – подсказки по всему коду (nil – код не разобран: без подсказок).
func buildAux(code []uint32) []*auxInfo {
	b := &auxBuilder{fa: newFirstAn(code), aux: make([]*auxInfo, len(code))}
	pc := 0
	if code[0] == opINFO {
		pc = 1 + int(code[1])
	}
	b.seq(pc, len(code))
	if b.bad {
		return nil
	}
	return b.aux
}

type auxBuilder struct {
	fa  *firstAn
	aux []*auxInfo
	bad bool
}

// seq – операции с pc до stop или до конца тела (SUCCESS, FAILURE, *_UNTIL, JUMP ветви).
func (b *auxBuilder) seq(pc, stop int) {
	code := b.fa.code
	for pc < stop && !b.bad {
		switch op := code[pc]; op {
		case opSUCCESS, opFAILURE, opMAX_UNTIL, opMIN_UNTIL, opJUMP:
			return
		case opMARK, opAT, opCATEGORY, opLITERAL, opNOT_LITERAL, opLITERAL_IGNORE, opNOT_LITERAL_IGNORE,
			opLITERAL_UNI_IGNORE, opNOT_LITERAL_UNI_IGNORE, opLITERAL_LOC_IGNORE, opNOT_LITERAL_LOC_IGNORE,
			opGROUPREF, opGROUPREF_IGNORE, opGROUPREF_UNI_IGNORE, opGROUPREF_LOC_IGNORE:
			pc += 2
		case opANY, opANY_ALL:
			pc++
		case opIN, opIN_IGNORE, opIN_UNI_IGNORE:
			b.aux[pc] = &auxInfo{set: newRuneSet(setOfCode(code[pc:]))}
			pc += 1 + int(code[pc+1])
		case opIN_LOC_IGNORE, opINFO:
			pc += 1 + int(code[pc+1])
		case opBRANCH:
			p := pc + 1
			for code[p] != 0 {
				if set := b.fa.cont(p + 1); set != nil {
					b.aux[p] = &auxInfo{set: set}
				}
				b.seq(p+1, p+int(code[p]))
				p += int(code[p])
			}
			pc = p + 1
		case opREPEAT_ONE, opMIN_REPEAT_ONE, opPOSSESSIVE_REPEAT_ONE:
			tail := pc + 1 + int(code[pc+1])
			if op != opPOSSESSIVE_REPEAT_ONE {
				if set := b.fa.cont(tail); set != nil {
					a := &auxInfo{set: set}
					if item, ok := b.fa.item(pc + 4); ok {
						a.only = disjoint(item, b.fa.walk(tail).set)
					}
					b.aux[pc+1] = a
				}
			}
			b.seq(pc+4, tail)
			pc = tail
		case opREPEAT, opPOSSESSIVE_REPEAT:
			b.seq(pc+4, pc+1+int(code[pc+1]))
			pc += 2 + int(code[pc+1])
		case opATOMIC_GROUP:
			b.seq(pc+2, pc+1+int(code[pc+1]))
			pc += 1 + int(code[pc+1])
		case opASSERT, opASSERT_NOT:
			b.seq(pc+3, pc+1+int(code[pc+1]))
			pc += 1 + int(code[pc+1])
		case opGROUPREF_EXISTS:
			no := pc + 1 + int(code[pc+2])
			b.seq(pc+3, no)
			pc = no
		default:
			b.bad = true
		}
	}
}

// disjoint – наборы (нормализованные) не пересекаются.
func disjoint(a, b []rng) bool {
	for i, j := 0, 0; i < len(a) && j < len(b); {
		switch {
		case a[i].hi < b[j].lo:
			i++
		case b[j].hi < a[i].lo:
			j++
		default:
			return false
		}
	}
	return true
}

// ---------- RE2 или движок sre ----------

// typical – символы обычного текста модулей и запросов: по ним оценивается, насколько набор первого символа отсеивает
// позиции.
const typical = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789" +
	"абвгдеёжзийклмнопрстуфхцчшщъыьэюяАБВГДЕЁЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯ .,;()\"=\n\t"

// preferSRE – поиск движком sre быстрее RE2 (замер на шаблонах engine и строках корпуса): шаблон может совпасть пустым
// (совпадение – на первой же позиции), набор первого символа отсеивает больше половины обычного текста, или шаблон
// начинается с повтора, после которого остаток может быть пустым (совпадение – на первом же кандидате). RE2 выигрывает,
// где попытка sre с каждой позиции долго перебирает и отказывает (плотный повтор, за ним обязательный хвост).
func preferSRE(code []uint32, first *runeSet) bool {
	pc := 1 + int(code[1])
	fa := newFirstAn(code)
	if w := fa.walk(pc); w.ok && w.end {
		return true
	}
	if first != nil {
		n := 0
		for _, c := range typical {
			if first.has(c) {
				n++
			}
		}
		if 2*n <= utf8.RuneCountInString(typical) {
			return true
		}
	}
	for code[pc] == opMARK {
		pc += 2
	}
	tail := -1
	switch code[pc] {
	case opREPEAT_ONE, opMIN_REPEAT_ONE, opPOSSESSIVE_REPEAT_ONE:
		tail = pc + 1 + int(code[pc+1])
	case opREPEAT, opPOSSESSIVE_REPEAT:
		tail = pc + 2 + int(code[pc+1])
	}
	if tail >= 0 {
		if w := fa.walk(tail); w.ok && w.end {
			return true
		}
	}
	return false
}
