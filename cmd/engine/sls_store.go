// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

// Хранилище конфигурации engine sls (только Go): файлы коммита по порядку дерева, сжатые zstd блоками ~1 МБ (files.dat,
// оглавление files.idx), и индекс текстовых файлов по кускам ~64 КБ (trigrams.idx): триграммы знаков и начала слов
// (slsWords), свёрнутые в 24 бита (триграммы байтов в кириллице – полторы буквы, почти любой большой модуль их все
// содержит); заголовок индекса и длинные списки кусков тоже сжаты. Файл читается одним чтением блока с диска, поиск по
// коду отбирает по индексу файлы, где строка может быть, и читает только их: git grep по голому клону ERP на одном ядре
// – 15–30 с на запрос, а холодному объекту их нужно 30–50. Выдача поиска – та же, что у git grep (cfgSearch): порядок
// файлов – порядок дерева, маски – pathspec git, двоичные файлы (NUL в первых 8000 байтах) пропускаются.
//
// Блоки, а не файл по одному: модули 1С мелкие и похожи друг на друга, сжатые по одному flate – 1456 МБ исходников
// ERP 2.6, блоками zstd – как squashfs кешей сервера; индекс без сжатия – 477 МБ, в образе с пакетами – предел 10 ГБ
// и квота образов облака (11.11). Пакеты прежнего формата (файл по одному, индекс без сжатия) читаются.
package main

import (
	"bufio"
	"bytes"
	"compress/flate"
	"container/list"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/klauspost/compress/zstd"

	"github.com/1yes-pro/engine/internal/canon"
	"github.com/1yes-pro/engine/internal/core/source"
)

const (
	slsStoreMagic  = "engine-sls-store 2\n"    // файлы блоками, zstd
	slsStoreMagic1 = "engine-sls-store 1\n"    // прежний: каждый файл – flate
	slsTriMagic    = "engine-sls-trigrams 4\n" // заголовок и длинные списки кусков – zstd
	slsTriMagic3   = "engine-sls-trigrams 3\n" // прежний: без сжатия
	slsBinaryHead  = 8000                      // git buffer_is_binary: NUL в первых 8000 байтах – двоичный, grep -I его пропускает
	slsTriSpace    = 1 << 24                   // триграммы – ключи индекса ниже, начала слов (slsWords) – от него до 2·slsTriSpace
	slsTriChunk    = 64 << 10                  // кусок файла в индексе (по границе строки): триграммы строки ищутся в одном куске
	slsReadBatch   = 64                        // файлов поиска, читаемых разом
)

var (
	// slsBlock – блок files.dat: файлы подряд, пока блок меньше; файл от половины блока – отдельным блоком (чтение
	// мелкого файла не распаковывает большой модуль). slsZMin – список кусков индекса короче не сжимается. Тесты ставят
	// меньше.
	slsBlock = 1 << 20
	slsZMin  = 64
	// slsHuge – файл от этого размера сжимается и распаковывается потоком: в памяти – только сам файл, без сжатой копии
	// (.cf родительской конфигурации в снимке клиента – 1,5 ГБ: сборка с копиями дошла до 6,4 ГБ, 11.11)
	slsHuge = 64 << 20
	// slsZLevel – сжатие пакета (собирается раз на коммит графа; распаковка от уровня почти не зависит)
	slsZLevel = zstd.SpeedBestCompression
)

// slsZ – распаковщик zstd на процесс: DecodeAll – из любых горутин.
var slsZ = sync.OnceValue(func() *zstd.Decoder {
	d, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(0))
	if err != nil {
		panic(err)
	}
	return d
})

// slsEnt – файл хранилища: size – исходный размер; text – не двоичный (есть в индексе). Формат 2: блок blk, начало в
// распакованном блоке off; формат 1: сжатый файл – off/clen в files.dat.
type slsEnt struct {
	path            string
	off, clen, size int64
	blk             int32
	text            bool
}

// slsBlk – блок files.dat: сжатый – off/clen, size – распакованный.
type slsBlk struct{ off, clen, size int64 }

// slsStore – открытое хранилище: оглавление в памяти, индекс триграмм – при первом поиске.
type slsStore struct {
	dir, commit string
	ents        []slsEnt
	blocks      []slsBlk // nil – формат 1 (файл по одному)
	byPath      map[string]int32
	dat         io.ReaderAt
	parent      *slsStore
	deleted     map[string]bool

	triOnce sync.Once
	triErr  error
	tri     io.ReaderAt
	triSrc  io.ReaderAt // не nil – индекс читается отсюда кусками (снимок в S3), а не из dir/trigrams.idx
	tris    []uint32    // триграммы по возрастанию
	triOffs []int64     // начало списка кусков триграммы в tri; последний – конец
	triZ    []uint64    // список сжат (бит на ключ); nil – индекс без сжатия
	triBase int64
	chunks  []int32 // кусок → файл (куски – по порядку файлов)

	mu    sync.Mutex
	specs map[string][]bool // маска → файлы, которые она выбирает

	// распакованные блоки (в формате 1 – файлы) последних чтений, до cacheMax байт: поиски сценария отбирают одни и те же
	// большие модули – 126 поисков холодного объекта ERP распаковывали их снова и снова (07.11); соседние файлы блока
	// читаются подряд
	cacheMu   sync.Mutex
	cacheMax  int64
	cacheSize int64
	cache     map[int32]*list.Element // → *slsCached в cacheLRU, свежие – впереди
	cacheLRU  list.List
	loading   map[int32]chan struct{} // распаковываются сейчас: другие ждут, а не распаковывают то же
}

type slsCached struct {
	id int32
	b  []byte
}

// slsHit – строка, найденная поиском.
type slsHit struct {
	path string
	line int
	text []byte
}

// slsTri – триграмма знаков a, b, c в 24 битах (совпадение свёртки – лишний кандидат, не пропуск).
func slsTri(a, b, c rune) uint32 {
	return uint32((uint64(a)<<42 | uint64(b)<<21 | uint64(c)) * 0x9E3779B97F4A7C15 >> 40)
}

// slsTris – триграммы знаков текста b по порядку; неверный UTF-8 – знак U+FFFD на байт (как utf8.DecodeRune): вхождение
// верной строки начинается на границе знака, и её триграммы все есть у текста.
func slsTris(b []byte, each func(uint32)) {
	var r1, r2 rune
	n := 0
	for len(b) > 0 {
		r, w := utf8.DecodeRune(b)
		b = b[w:]
		if n++; n >= 3 {
			each(slsTri(r1, r2, r))
		}
		r1, r2 = r2, r
	}
}

// slsWordAt – длины начала слова, которые в индексе (slsWords); slsWordMax – самая большая.
var slsWordAt = [...]bool{4: true, 6: true, 8: true, 12: true, 16: true, 24: true, 32: true}

const slsWordMax = len(slsWordAt) - 1

// slsWordRune – знак слова для ключей начал слов (как \w; одна и та же функция у индекса и поиска).
func slsWordRune(r rune) bool {
	switch {
	case r < utf8.RuneSelf:
		return r == '_' || '0' <= r && r <= '9' || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z'
	case r >= 0x410 && r <= 0x44F || r == 0x401 || r == 0x451:
		return true
	}
	return unicode.IsLetter(r) || unicode.IsNumber(r)
}

// slsWordKey – ключ начала слова: хеш h его первых n знаков (верхняя половина пространства ключей).
func slsWordKey(h uint64, n int) uint32 {
	return slsTriSpace | uint32((h^uint64(n))*0x9E3779B97F4A7C15>>40)
}

func slsWordHash(h uint64, r rune) uint64 { return (h ^ uint64(r)) * 0x100000001B3 }

// slsWords – ключи начал слов текста b: у слова, перед которым не знак слова (или начало b), – первые 4, 6, 8, 12, 16,
// 24 и 32 знака (сколько их есть). Слово строки поиска с не-знаком слова перед ним – начало слова файла, и его самое
// длинное начало из этих (slsQueryWords) отбирает файлы точнее триграмм: «.НалоговыйНомер» – 28 модулей ERP, а все его
// триграммы есть в 818.
func slsWords(b []byte, each func(uint32)) {
	var h uint64
	n, prev := 0, false // знаков слова (0 – не считаем); прошлый знак – знак слова
	for len(b) > 0 {
		r, w := utf8.DecodeRune(b)
		b = b[w:]
		word := slsWordRune(r)
		switch {
		case !word:
			n = 0
		case !prev:
			h, n = slsWordHash(0, r), 1
		case n > 0 && n < slsWordMax:
			h, n = slsWordHash(h, r), n+1
		default:
			prev = word
			continue
		}
		if slsWordAt[n] {
			each(slsWordKey(h, n))
		}
		prev = word
	}
}

// slsQueryWords – ключи слов строки поиска p, перед которыми в ней не знак слова: самое длинное начало слова из
// slsWordAt (слово в начале p может быть концом слова файла – без ключа).
func slsQueryWords(p []byte, each func(uint32)) {
	var h uint64
	var key uint32
	n, prev := 0, true
	for len(p) > 0 {
		r, w := utf8.DecodeRune(p)
		p = p[w:]
		word := slsWordRune(r)
		switch {
		case !word:
			if key != 0 {
				each(key)
			}
			n, key = 0, 0
		case !prev:
			h, n = slsWordHash(0, r), 1
		case n > 0 && n < slsWordMax:
			h, n = slsWordHash(h, r), n+1
		default:
			prev = word
			continue
		}
		if slsWordAt[n] {
			key = slsWordKey(h, n)
		}
		prev = word
	}
	if key != 0 {
		each(key)
	}
}

// slsOpenStore – хранилище в каталоге dir.
func slsOpenStore(dir string) (*slsStore, error) {
	return slsOpenStoreData(dir, nil)
}

func slsOpenStoreData(dir string, data io.ReaderAt) (*slsStore, error) {
	b, err := os.ReadFile(filepath.Join(dir, "files.idx"))
	if err != nil {
		return nil, err
	}
	bad := fmt.Errorf("%s: оглавление хранилища повреждено", dir)
	v2 := bytes.HasPrefix(b, []byte(slsStoreMagic))
	if !v2 && !bytes.HasPrefix(b, []byte(slsStoreMagic1)) || len(b) < len(slsStoreMagic)+40 {
		return nil, bad
	}
	b = b[len(slsStoreMagic):]
	st := &slsStore{dir: dir, commit: string(b[:40]), byPath: map[string]int32{}, specs: map[string][]bool{},
		cacheMax: int64(max(envInt("ENGINE_SLS_FILE_CACHE_MB", 384), 0)) << 20, cache: map[int32]*list.Element{},
		loading: map[int32]chan struct{}{}}
	b = b[40:]
	next := func() int64 {
		v, n := binary.Uvarint(b)
		if n <= 0 {
			b = nil
			return -1
		}
		b = b[n:]
		return int64(v)
	}
	count := next()
	if count < 0 || count > int64(len(b)) {
		return nil, bad
	}
	st.ents = make([]slsEnt, count)
	for i := range st.ents {
		n := next()
		if n < 0 || n > int64(len(b)) {
			return nil, bad
		}
		e := &st.ents[i]
		e.path = string(b[:n])
		b = b[n:]
		if v2 {
			e.blk, e.off, e.size = int32(next()), next(), next()
		} else {
			e.off, e.clen, e.size = next(), next(), next()
		}
		if len(b) == 0 || e.size < 0 || e.blk < 0 {
			return nil, bad
		}
		e.text = b[0] == 1
		b = b[1:]
		st.byPath[e.path] = int32(i)
	}
	if v2 {
		count := next()
		if count < 0 || count > int64(len(b)) {
			return nil, bad
		}
		st.blocks = make([]slsBlk, count)
		for i := range st.blocks {
			k := &st.blocks[i]
			if k.off, k.clen, k.size = next(), next(), next(); k.size < 0 {
				return nil, bad
			}
		}
		for i := range st.ents {
			if e := &st.ents[i]; e.size > 0 && (int(e.blk) >= len(st.blocks) || e.off+e.size > st.blocks[e.blk].size) {
				return nil, bad
			}
		}
	}
	st.dat = data
	if data == nil {
		if st.dat, err = os.Open(filepath.Join(dir, "files.dat")); err != nil {
			return nil, err
		}
	}
	return st, nil
}

// unit – распакованная единица files.dat: блок k (формат 1 – файл k).
func (st *slsStore) unit(k int32) ([]byte, error) {
	if st.blocks == nil {
		e := &st.ents[k]
		c := make([]byte, e.clen)
		if _, err := st.dat.ReadAt(c, e.off); err != nil {
			return nil, fmt.Errorf("%s: %w", e.path, err)
		}
		out := make([]byte, e.size)
		fr := flate.NewReader(bytes.NewReader(c))
		defer fr.Close()
		if _, err := io.ReadFull(fr, out); err != nil {
			return nil, fmt.Errorf("%s: %w", e.path, err)
		}
		return out, nil
	}
	b := &st.blocks[k]
	var out []byte
	var err error
	if b.size >= int64(slsHuge) {
		out, err = slsUnzstd(io.NewSectionReader(st.dat, b.off, b.clen), b.size)
	} else {
		c := make([]byte, b.clen)
		if _, err := st.dat.ReadAt(c, b.off); err != nil {
			return nil, fmt.Errorf("%s: блок %d: %w", st.dir, k, err)
		}
		out, err = slsZ().DecodeAll(c, make([]byte, 0, b.size))
	}
	if err == nil && int64(len(out)) != b.size {
		err = fmt.Errorf("распаковано %d байт вместо %d", len(out), b.size)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: блок %d: %w", st.dir, k, err)
	}
	return out, nil
}

// slsUnzstd – size байт из потока zstd r.
func slsUnzstd(r io.Reader, size int64) ([]byte, error) {
	d, err := zstd.NewReader(r, zstd.WithDecoderConcurrency(1))
	if err != nil {
		return nil, err
	}
	defer d.Close()
	out := make([]byte, size)
	if _, err := io.ReadFull(d, out); err != nil {
		return nil, err
	}
	if n, _ := d.Read(make([]byte, 1)); n != 0 {
		return nil, fmt.Errorf("распаковано больше %d байт", size)
	}
	return out, nil
}

// slsCountW – запись в w со счётом байт.
type slsCountW struct {
	w io.Writer
	n int64
}

func (c *slsCountW) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// key – единица files.dat с файлом i; at – файл i в её распакованном содержимом u.
func (st *slsStore) key(i int32) int32 {
	if st.blocks == nil {
		return i
	}
	return st.ents[i].blk
}

func (st *slsStore) at(i int32, u []byte) []byte {
	if st.blocks == nil {
		return u
	}
	e := &st.ents[i]
	return u[e.off : e.off+e.size : e.off+e.size]
}

// read – содержимое файла i (свой срез).
func (st *slsStore) read(i int32) ([]byte, error) {
	switch {
	case st.ents[i].size == 0:
		return []byte{}, nil
	case st.blocks == nil:
		return st.unit(i)
	}
	u, err := st.cachedUnit(st.ents[i].blk)
	if err != nil {
		return nil, err
	}
	return bytes.Clone(st.at(i, u)), nil
}

// cached – read для поиска: срез общий – не менять.
func (st *slsStore) cached(i int32) ([]byte, error) {
	if st.ents[i].size == 0 {
		return []byte{}, nil
	}
	u, err := st.cachedUnit(st.key(i))
	if err != nil {
		return nil, err
	}
	return st.at(i, u), nil
}

// cachedUnit – unit из кеша распакованных; срез общий – не менять.
func (st *slsStore) cachedUnit(k int32) ([]byte, error) {
	for {
		st.cacheMu.Lock()
		if el, ok := st.cache[k]; ok {
			st.cacheLRU.MoveToFront(el)
			st.cacheMu.Unlock()
			return el.Value.(*slsCached).b, nil
		}
		wait, busy := st.loading[k]
		if !busy {
			wait = make(chan struct{})
			st.loading[k] = wait
		}
		st.cacheMu.Unlock()
		if busy {
			<-wait
			continue
		}
		b, err := st.unit(k)
		st.cacheMu.Lock()
		delete(st.loading, k)
		close(wait)
		if _, ok := st.cache[k]; !ok && err == nil && int64(len(b)) <= st.cacheMax/4 {
			st.cache[k] = st.cacheLRU.PushFront(&slsCached{k, b})
			st.cacheSize += int64(len(b))
			for st.cacheSize > st.cacheMax {
				c := st.cacheLRU.Remove(st.cacheLRU.Back()).(*slsCached)
				delete(st.cache, c.id)
				st.cacheSize -= int64(len(c.b))
			}
		}
		st.cacheMu.Unlock()
		return b, err
	}
}

func (st *slsStore) dropCache() {
	st.cacheMu.Lock()
	st.cache, st.cacheSize = map[int32]*list.Element{}, 0
	st.cacheLRU.Init()
	st.cacheMu.Unlock()
}

// file – файл по пути от корня репо; нет – ok false.
func (st *slsStore) file(path string) ([]byte, bool, error) {
	i, ok := st.byPath[path]
	if !ok && st.parent != nil && !st.deleted[path] {
		return st.parent.file(path)
	}
	if !ok {
		return nil, false, nil
	}
	b, err := st.read(i)
	return b, err == nil, err
}

func (st *slsStore) loadTri() error {
	st.triOnce.Do(func() {
		f := st.triSrc
		if f == nil {
			file, err := os.Open(filepath.Join(st.dir, "trigrams.idx"))
			if err != nil {
				st.triErr = err
				return
			}
			f = file
		}
		// заголовок – потоком: длинное чтение bufio отдаёт источнику одним ReadAt, у S3 – одним Range
		r := bufio.NewReaderSize(io.NewSectionReader(f, 0, 1<<62), 1<<20)
		head := make([]byte, len(slsTriMagic)+8)
		_, err := io.ReadFull(r, head)
		magic := string(head[:len(slsTriMagic)])
		if err != nil || magic != slsTriMagic && magic != slsTriMagic3 {
			st.triErr = fmt.Errorf("%s: индекс триграмм повреждён (или старого формата – пересобрать пакет)", st.dir)
			return
		}
		c := int(binary.LittleEndian.Uint32(head[len(slsTriMagic):]))
		n := int(binary.LittleEndian.Uint32(head[len(slsTriMagic)+4:]))
		size, words, base := 4*c+4*n+8*(n+1), 0, int64(len(head))
		var body []byte
		if magic == slsTriMagic { // заголовок сжат, за ним – бит «список сжат» на ключ
			words = (n + 63) / 64
			var l [8]byte
			if _, err = io.ReadFull(r, l[:]); err == nil {
				z := make([]byte, binary.LittleEndian.Uint64(l[:]))
				if _, err = io.ReadFull(r, z); err == nil {
					body, err = slsZ().DecodeAll(z, make([]byte, 0, size+8*words))
				}
				base += 8 + int64(len(z))
			}
			if err == nil && len(body) != size+8*words {
				err = fmt.Errorf("заголовок %d байт вместо %d", len(body), size+8*words)
			}
		} else {
			body = make([]byte, size)
			_, err = io.ReadFull(r, body)
			base += int64(size)
		}
		if err != nil {
			st.triErr = fmt.Errorf("%s: индекс триграмм повреждён: %w", st.dir, err)
			return
		}
		st.chunks, st.tris, st.triOffs = make([]int32, c), make([]uint32, n), make([]int64, n+1)
		for i := range st.chunks {
			st.chunks[i] = int32(binary.LittleEndian.Uint32(body[4*i:]))
		}
		body = body[4*c:]
		for i := range st.tris {
			st.tris[i] = binary.LittleEndian.Uint32(body[4*i:])
		}
		for i := range st.triOffs {
			st.triOffs[i] = int64(binary.LittleEndian.Uint64(body[4*n+8*i:]))
		}
		if words > 0 {
			st.triZ = make([]uint64, words)
			for i := range st.triZ {
				st.triZ[i] = binary.LittleEndian.Uint64(body[size-4*c+8*i:]) // body – уже без кусков
			}
		}
		st.tri, st.triBase = f, base
	})
	return st.triErr
}

// list – список кусков ключа номер k: разности номеров (uvarint), распакованный.
func (st *slsStore) list(k int) ([]byte, error) {
	b := make([]byte, st.triOffs[k+1]-st.triOffs[k])
	if _, err := st.tri.ReadAt(b, st.triBase+st.triOffs[k]); err != nil {
		return nil, err
	}
	if st.triZ != nil && st.triZ[k/64]>>(k%64)&1 == 1 {
		var err error
		if b, err = slsZ().DecodeAll(b, nil); err != nil {
			return nil, fmt.Errorf("%s: индекс триграмм повреждён: %w", st.dir, err)
		}
	}
	return b, nil
}

// posting – куски с ключом номер k (по возрастанию) из ids; ids nil – все.
func (st *slsStore) posting(k int, ids []int32) ([]int32, error) {
	b, err := st.list(k)
	if err != nil {
		return nil, err
	}
	var out []int32
	prev, j := int64(-1), 0
	for len(b) > 0 && (ids == nil || j < len(ids)) {
		d, n := binary.Uvarint(b)
		if n <= 0 {
			return nil, fmt.Errorf("%s: индекс триграмм повреждён", st.dir)
		}
		b = b[n:]
		prev += int64(d)
		if ids == nil {
			out = append(out, int32(prev))
			continue
		}
		for j < len(ids) && int64(ids[j]) < prev {
			j++
		}
		if j < len(ids) && int64(ids[j]) == prev {
			out = append(out, ids[j])
			j++
		}
	}
	return out, nil
}

// candidates – файлы, где может быть строка p: в куске файла есть все её триграммы (большой модуль ERP содержит почти
// все триграммы имени по отдельности – отбор по файлу целиком брал в 7–30 раз больше файлов, чем нашёл git grep); all –
// короче трёх знаков, годится любой.
func (st *slsStore) candidates(p []byte) (ids []int32, all bool, err error) {
	if utf8.RuneCount(p) < 3 {
		return nil, true, nil
	}
	seen := map[int]bool{} // номера ключей строки в индексе
	missing := false
	key := func(t uint32) {
		k := sort.Search(len(st.tris), func(i int) bool { return st.tris[i] >= t })
		if k == len(st.tris) || st.tris[k] != t {
			missing = true
		} else {
			seen[k] = true
		}
	}
	slsTris(p, key)
	if utf8.Valid(p) { // слово неверной строки может начаться не на границе знака файла
		slsQueryWords(p, key)
	}
	if missing {
		return nil, false, nil
	}
	ks := slices.Collect(maps.Keys(seen))
	// короткие списки – первыми: длинный только сверяется с уже отобранными, без среза на весь список
	sort.Slice(ks, func(i, j int) bool {
		return st.triOffs[ks[i]+1]-st.triOffs[ks[i]] < st.triOffs[ks[j]+1]-st.triOffs[ks[j]]
	})
	for _, k := range ks {
		if ids, err = st.posting(k, ids); err != nil || len(ids) == 0 {
			return nil, false, err
		}
	}
	var files []int32
	for _, c := range ids {
		if f := st.chunks[c]; len(files) == 0 || files[len(files)-1] != f {
			files = append(files, f)
		}
	}
	return files, false, nil
}

// chosen – файлы, которые выбирают маски specs (pathspec git: slsWild); выбор маски запоминается.
func (st *slsStore) chosen(specs []string) ([]bool, error) {
	out := make([]bool, len(st.ents))
	for _, spec := range specs {
		st.mu.Lock()
		m, ok := st.specs[spec]
		st.mu.Unlock()
		if !ok {
			if strings.HasPrefix(spec, ":(") || strings.HasPrefix(spec, "/") || strings.ContainsAny(spec, "[\\") {
				return nil, fmt.Errorf("маска %q не поддерживается", spec)
			}
			// буквальное начало маски – у пути то же начало: wildmatch только у таких (у маски на каталог объекта –
			// сотни путей из 125 тыс., 103 поиска нового объекта сверяли маски 0,7 с, 08.11)
			lit := spec
			if k := strings.IndexAny(spec, "*?"); k >= 0 {
				lit = spec[:k]
			}
			m = make([]bool, len(st.ents))
			for i := range st.ents {
				m[i] = strings.HasPrefix(st.ents[i].path, lit) && slsWild(spec, st.ents[i].path)
			}
			st.mu.Lock()
			st.specs[spec] = m
			st.mu.Unlock()
		}
		for i, ok := range m {
			out[i] = out[i] || ok
		}
	}
	return out, nil
}

// slsWild – wildmatch git без WM_PATHNAME (так pathspec без магии сверяет путь при обходе дерева): «*» и «**» – любые
// знаки, «/» тоже, но «/**/» ни одного каталога не значит (git 2.43: «*cf/**/*.bsl» не берёт src/cf/М.bsl); «?» – один
// байт. Возврат к последней звезде, без перебора хвостов рекурсией: 8 масок холодного объекта на 125 тыс. путей ERP
// стоили 2,9 с (07.11).
func slsWild(p, t string) bool {
	i, j, star, mark := 0, 0, -1, 0
	for j < len(t) {
		switch {
		case i < len(p) && p[i] == '*':
			for i < len(p) && p[i] == '*' {
				i++
			}
			if i == len(p) {
				return true
			}
			star, mark = i, j
		case i < len(p) && (p[i] == '?' || p[i] == t[j]):
			i, j = i+1, j+1
		case star >= 0: // последняя звезда берёт ещё байт
			mark++
			i, j = star, mark
		default:
			return false
		}
	}
	for i < len(p) && p[i] == '*' {
		i++
	}
	return i == len(p)
}

// search – строки с query (git grep -F: «\n» делит запрос на несколько строк, годится любая) в файлах масок specs,
// по порядку дерева; больше cfgGrepCap – первые cfgGrepCap и partial.
func (st *slsStore) search(specs []string, query string) ([]slsHit, bool, error) {
	if st.parent != nil {
		return st.searchLayers(specs, query)
	}
	ids, pats, err := st.plan(specs, query)
	if err != nil {
		return nil, false, err
	}
	return st.scan(ids, pats)
}

// plan – файлы, которые поиск прочтёт (по порядку дерева), и его строки.
func (st *slsStore) plan(specs []string, query string) ([]int32, [][]byte, error) {
	if err := st.loadTri(); err != nil {
		return nil, nil, err
	}
	chosen, err := st.chosen(specs)
	if err != nil {
		return nil, nil, err
	}
	var pats [][]byte
	pick := map[int32]bool{}
	all := false
	for _, q := range strings.Split(query, "\n") {
		pats = append(pats, []byte(q))
		ids, any, err := st.candidates([]byte(q))
		if err != nil {
			return nil, nil, err
		}
		all = all || any
		for _, id := range ids {
			pick[id] = true
		}
	}
	var ids []int32
	for i := range st.ents {
		if st.ents[i].text && chosen[i] && (all || pick[int32(i)]) {
			ids = append(ids, int32(i))
		}
	}
	return ids, pats, nil
}

// scan – строки pats в файлах ids по порядку; больше cfgGrepCap – первые cfgGrepCap и partial.
func (st *slsStore) scan(ids []int32, pats [][]byte) ([]slsHit, bool, error) {
	var hits []slsHit
	for from := 0; from < len(ids); from += slsReadBatch {
		batch := ids[from:min(from+slsReadBatch, len(ids))]
		got := make([][]slsHit, len(batch))
		errs := make([]error, len(batch))
		var wg sync.WaitGroup
		for k, id := range batch {
			wg.Add(1)
			go func() {
				defer wg.Done()
				b, err := st.cached(id)
				if err != nil {
					errs[k] = err
					return
				}
				got[k] = slsGrep(st.ents[id].path, b, pats)
			}()
		}
		wg.Wait()
		for k := range batch {
			if errs[k] != nil {
				return nil, false, errs[k]
			}
			hits = append(hits, got[k]...)
			if len(hits) > cfgGrepCap {
				return hits[:cfgGrepCap], true, nil
			}
		}
	}
	return hits, false, nil
}

// slsGrep – строки файла b с любой из pats, по порядку; номер строки – с 1.
func slsGrep(path string, b []byte, pats [][]byte) []slsHit {
	var out []slsHit
	if len(pats) == 1 && len(pats[0]) > 0 {
		p := pats[0]
		pos, line, counted := 0, 1, 0
		for pos <= len(b) {
			j := bytes.Index(b[pos:], p)
			if j < 0 {
				break
			}
			at := pos + j
			start := bytes.LastIndexByte(b[:at], '\n') + 1
			end := bytes.IndexByte(b[at:], '\n')
			if end < 0 {
				end = len(b)
			} else {
				end += at
			}
			line += bytes.Count(b[counted:start], []byte{'\n'})
			counted = start
			out = append(out, slsHit{path, line, b[start:end]})
			pos = end + 1
		}
		return out
	}
	lines := bytes.Split(b, []byte{'\n'})
	if len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}
	for n, l := range lines {
		for _, p := range pats {
			if bytes.Contains(l, p) {
				out = append(out, slsHit{path, n + 1, l})
				break
			}
		}
	}
	return out
}

// call – ответы сервисов исходников по хранилищу, как у репо конфигураций (cfgRepos.call): файл коммита, поиск по
// коду; опций и синонимов нет (пусто), остального – 404.
func (st *slsStore) call(method, raw string, body any, _ time.Duration, _ int) (int, []byte, error) {
	o, _ := body.(canon.Obj)
	switch {
	case method == "POST" && raw == source.Distributor+"/api/v1/git/file":
		ref, path := cfgStr(o, "ref"), cfgStr(o, "file_path")
		if len(ref) != 40 || !isHex(ref) || !checkPath(path) {
			return 400, canon.PyDumps(canon.O("detail", "ref – коммит, file_path – путь от корня репо"), false), nil
		}
		b, ok, err := st.file(path)
		if err != nil {
			return 500, canon.PyDumps(canon.O("detail", "файл не прочитан"), false), err
		}
		if !ok || ref != st.commit {
			return 400, canon.PyDumps(canon.O("detail", "path '"+path+"' does not exist in '"+ref+"'"), false), nil
		}
		return 200, b, nil
	case method == "POST" && raw == source.Templatize+"/code-search":
		if cs, ok := o.Get("case_sensitive"); ok && cs == false {
			return 400, canon.PyDumps(canon.O("error", "поиск без учёта регистра не поддерживается"), false), nil
		}
		query, specs := cfgSpecs(o)
		hits, partial, err := st.search(specs, query)
		if err != nil {
			return 500, canon.PyDumps(canon.O("error", "поиск не выполнен"), false), err
		}
		matches := make([]any, len(hits))
		for i, h := range hits {
			matches[i] = cfgMatch(strings.ToValidUTF8(h.path, "�"), h.line, h.text)
		}
		return cfgSearchReply(o, st.commit, query, specs, matches, partial)
	case method == "POST" && raw == source.Templatize+"/functional-option-values":
		return 200, canon.PyDumps(canon.O("options", canon.Obj{}), false), nil
	case method == "GET" && strings.HasPrefix(raw, source.Templatize+"/synonyms?"):
		return 200, canon.PyDumps(canon.O("data", []any{}), false), nil
	}
	return 404, canon.PyDumps(canon.O("detail", "нет у конфигурации из репо", "error", "нет у конфигурации из репо"),
		false), nil
}

// slsBuildStore – хранилище коммита main голого клона clone в каталог out: файлы дерева по порядку git блоками,
// сжатыми в procs потоков, и индекс триграмм текстовых.
func slsBuildStore(clone, out string, procs int) error {
	rev, err := exec.Command("git", "-C", clone, "rev-parse", "--verify", "refs/heads/main^{commit}").Output()
	if err != nil {
		return fmt.Errorf("main клона: %w", err)
	}
	commit := strings.TrimSpace(string(rev))
	tree, err := exec.Command("git", "-C", clone, "-c", "core.quotePath=false", "ls-tree", "-r", "-z", "--full-tree",
		commit).Output()
	if c := os.Getenv("ENGINE_SLS_COMMIT"); c != "" { // снимок коммита графа: хранилище отвечает на его коммите – как
		// граф помощнику раздачи отчёта (check_shard.go), а клон – только способ собрать файлы
		if len(c) != 40 || !isHex(c) {
			return fmt.Errorf("ENGINE_SLS_COMMIT – коммит графа, 40 знаков hex")
		}
		commit = c
	}
	if err != nil {
		return fmt.Errorf("дерево клона: %w", err)
	}
	type blob struct {
		oid, path string
		link      bool
	}
	var blobs []blob
	var oids []string
	for _, rec := range strings.Split(strings.TrimSuffix(string(tree), "\x00"), "\x00") {
		head, path, ok := strings.Cut(rec, "\t")
		f := strings.Fields(head)
		if !ok || len(f) != 3 {
			return fmt.Errorf("дерево клона: %q", rec)
		}
		if f[1] == "blob" {
			blobs = append(blobs, blob{f[2], path, f[0] == "120000"})
			oids = append(oids, f[2])
		}
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	cat, err := slsCatFile(clone, oids)
	if err != nil {
		return err
	}
	defer cat.close()
	k := 0
	err = slsWriteStore(out, commit, procs, func() (string, []byte, bool, bool, error) {
		if k == len(blobs) {
			return "", nil, false, false, nil
		}
		b, err := cat.next()
		if err != nil {
			return "", nil, false, false, fmt.Errorf("cat-file %s: %w", blobs[k].path, err)
		}
		k++
		return blobs[k-1].path, b, blobs[k-1].link, true, nil
	})
	if err != nil {
		return err
	}
	return cat.close()
}

// slsWriteStore – хранилище в каталог out из файлов по порядку путей git (байтовому): next отдаёт путь, содержимое и
// признак ссылки, ok false – файлы кончились. Собирает и пакет коммита (slsBuildStore), и слой снимка из архива
// (snapshot_pack.go).
func slsWriteStore(out, commit string, procs int,
	next func() (path string, b []byte, link, ok bool, err error)) error {
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	dat, err := os.Create(filepath.Join(out, "files.dat"))
	if err != nil {
		return err
	}
	defer dat.Close()
	dw := bufio.NewWriterSize(dat, 4<<20)
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(slsZLevel), zstd.WithEncoderConcurrency(max(procs, 1)))
	if err != nil {
		return err
	}
	defer enc.Close()
	// zs – сжатые копии частей, в procs потоков (EncodeAll – из любых горутин, разом – не больше procs)
	zs := func(parts [][]byte) [][]byte {
		out := make([][]byte, len(parts))
		var wg sync.WaitGroup
		for k := range parts {
			wg.Add(1)
			go func() {
				defer wg.Done()
				out[k] = enc.EncodeAll(parts[k], nil)
			}()
		}
		wg.Wait()
		return out
	}
	var ents []slsEnt
	var blocks []slsBlk
	var cur []byte     // блок, который собирается
	var ready [][]byte // собранные блоки, ещё не записанные: последние len(ready) из blocks
	closeBlock := func() {
		if len(cur) > 0 {
			ready = append(ready, cur)
			blocks = append(blocks, slsBlk{size: int64(len(cur))})
			cur = nil
		}
	}
	var off int64
	flush := func() error {
		first := len(blocks) - len(ready)
		for k, c := range zs(ready) {
			b := &blocks[first+k]
			b.off, b.clen = off, int64(len(c))
			if _, err := dw.Write(c); err != nil {
				return err
			}
			off += b.clen
		}
		ready = nil
		return nil
	}
	// huge – файл от slsHuge: своим блоком, сжатым потоком прямо в files.dat (поток закрывает каждый вызов)
	sw, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(slsZLevel), zstd.WithEncoderConcurrency(max(procs, 1)))
	if err != nil {
		return err
	}
	huge := func(b []byte) error {
		if err := flush(); err != nil {
			return err
		}
		cw := &slsCountW{w: dw}
		sw.Reset(cw)
		if _, err := sw.Write(b); err != nil {
			return err
		}
		if err := sw.Close(); err != nil {
			return err
		}
		blocks = append(blocks, slsBlk{off: off, clen: cw.n, size: int64(len(b))})
		off += cw.n
		return nil
	}
	last := make([]uint32, 2*slsTriSpace) // кусок+1, где ключ (триграмма, начало слова) встретился последним
	slot := make([]int32, 2*slsTriSpace)  // список кусков ключа + 1
	var posts [][]byte
	var chunks []uint32 // кусок → файл
	prev := ""
	for {
		if len(ready) >= max(procs, 1) {
			if err := flush(); err != nil {
				return err
			}
		}
		path, b, link, ok, err := next()
		if err != nil {
			return err
		}
		if !ok {
			break
		}
		// порядок поиска по коду – порядок дерева git, он же байтовый порядок полных путей
		if len(ents) > 0 && path <= prev {
			return fmt.Errorf("файлы не по порядку путей: %q после %q", path, prev)
		}
		prev = path
		{
			id := uint32(len(ents))
			// git grep по дереву читает только обычные файлы: ссылки и двоичные – не текст
			text := !link && bytes.IndexByte(b[:min(len(b), slsBinaryHead)], 0) < 0
			big := len(b) >= min(slsBlock/2, slsHuge)
			if big {
				closeBlock()
			}
			ents = append(ents, slsEnt{path: path, blk: int32(len(blocks)), off: int64(len(cur)), size: int64(len(b)),
				text: text})
			if len(b) >= slsHuge {
				if err := huge(b); err != nil {
					return err
				}
			} else if cur = append(cur, b...); big || len(cur) >= slsBlock {
				closeBlock()
			}
			if !text {
				continue
			}
			for start := 0; start < len(b); {
				end := len(b)
				if start+slsTriChunk < len(b) {
					if j := bytes.IndexByte(b[start+slsTriChunk:], '\n'); j >= 0 {
						end = start + slsTriChunk + j + 1
					}
				}
				c := uint32(len(chunks))
				chunks = append(chunks, id)
				add := func(t uint32) {
					prev := last[t]
					if prev == c+1 {
						return
					}
					last[t] = c + 1
					if slot[t] == 0 {
						posts = append(posts, nil)
						slot[t] = int32(len(posts))
					}
					// prev – кусок+1, у первого 0: разность – от «куска −1»
					posts[slot[t]-1] = binary.AppendUvarint(posts[slot[t]-1], uint64(c+1-prev))
				}
				slsTris(b[start:end], add)
				slsWords(b[start:end], add) // кусок начинается за переводом строки: первое слово – начало слова
				start = end
			}
		}
	}
	closeBlock()
	if err := flush(); err != nil {
		return err
	}
	if err := dw.Flush(); err != nil {
		return err
	}

	idx := append([]byte(slsStoreMagic), commit...)
	idx = binary.AppendUvarint(idx, uint64(len(ents)))
	for _, e := range ents {
		idx = binary.AppendUvarint(idx, uint64(len(e.path)))
		idx = append(idx, e.path...)
		idx = binary.AppendUvarint(binary.AppendUvarint(binary.AppendUvarint(idx, uint64(e.blk)), uint64(e.off)),
			uint64(e.size))
		if e.text {
			idx = append(idx, 1)
		} else {
			idx = append(idx, 0)
		}
	}
	idx = binary.AppendUvarint(idx, uint64(len(blocks)))
	for _, b := range blocks {
		idx = binary.AppendUvarint(binary.AppendUvarint(binary.AppendUvarint(idx, uint64(b.off)), uint64(b.clen)),
			uint64(b.size))
	}
	if err := os.WriteFile(filepath.Join(out, "files.idx"), idx, 0o644); err != nil {
		return err
	}

	tf, err := os.Create(filepath.Join(out, "trigrams.idx"))
	if err != nil {
		return err
	}
	defer tf.Close()
	tw := bufio.NewWriterSize(tf, 4<<20)
	var tris []uint32
	for t, s := range slot {
		if s != 0 {
			tris = append(tris, uint32(t))
		}
	}
	// списки кусков от slsZMin байт – сжатые, если так короче (частые триграммы – почти все куски подряд)
	lists := make([][]byte, len(tris))
	packed := make([]bool, len(tris))
	var wg sync.WaitGroup
	step := (len(tris) + max(procs, 1) - 1) / max(procs, 1)
	for lo := 0; lo < len(tris); lo += step {
		wg.Add(1)
		go func(lo, hi int) {
			defer wg.Done()
			for i := lo; i < hi; i++ {
				p := posts[slot[tris[i]]-1]
				lists[i] = p
				if len(p) >= slsZMin {
					if c := enc.EncodeAll(p, nil); len(c) < len(p) {
						lists[i], packed[i] = c, true
					}
				}
			}
		}(lo, min(lo+step, len(tris)))
	}
	wg.Wait()
	var head []byte
	for _, f := range chunks {
		head = binary.LittleEndian.AppendUint32(head, f)
	}
	for _, t := range tris {
		head = binary.LittleEndian.AppendUint32(head, t)
	}
	var at uint64
	for _, l := range lists {
		head = binary.LittleEndian.AppendUint64(head, at)
		at += uint64(len(l))
	}
	head = binary.LittleEndian.AppendUint64(head, at)
	bits := make([]uint64, (len(tris)+63)/64)
	for i, ok := range packed {
		if ok {
			bits[i/64] |= 1 << (i % 64)
		}
	}
	for _, w := range bits {
		head = binary.LittleEndian.AppendUint64(head, w)
	}
	hz := enc.EncodeAll(head, nil)
	top := binary.LittleEndian.AppendUint32([]byte(slsTriMagic), uint32(len(chunks)))
	top = binary.LittleEndian.AppendUint32(top, uint32(len(tris)))
	top = binary.LittleEndian.AppendUint64(top, uint64(len(hz)))
	if _, err := tw.Write(append(top, hz...)); err != nil {
		return err
	}
	for _, l := range lists {
		if _, err := tw.Write(l); err != nil {
			return err
		}
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	return errors.Join(tf.Close(), dat.Close())
}

// slsCat – git cat-file --batch по списку имён объектов: next – содержимое следующего по порядку.
type slsCat struct {
	cmd    *exec.Cmd
	r      *bufio.Reader
	closed bool
}

func slsCatFile(clone string, names []string) (*slsCat, error) {
	cmd := exec.Command("git", "-C", clone, "cat-file", "--batch")
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		w := bufio.NewWriter(in)
		for _, n := range names {
			fmt.Fprintln(w, n)
		}
		w.Flush()
		in.Close()
	}()
	return &slsCat{cmd: cmd, r: bufio.NewReaderSize(pipe, 4<<20)}, nil
}

func (c *slsCat) next() ([]byte, error) {
	h, err := c.r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	f := strings.Fields(h)
	if len(f) != 3 || f[1] != "blob" {
		return nil, fmt.Errorf("cat-file: %q", strings.TrimSpace(h))
	}
	n, err := strconv.Atoi(f[2])
	if err != nil {
		return nil, err
	}
	b := make([]byte, n+1)
	if _, err := io.ReadFull(c.r, b); err != nil {
		return nil, err
	}
	return b[:n], nil
}

func (c *slsCat) close() error {
	if c.closed {
		return nil
	}
	c.closed = true
	_, _ = io.Copy(io.Discard, c.r)
	if err := c.cmd.Wait(); err != nil {
		return fmt.Errorf("cat-file: %w", err)
	}
	return nil
}

// slsVerify – хранилище dir против клона clone: каждый файл – байт в байт, каждый поиск из queries (строки JSON
// {"query", "path_glob"}) – тот же ответ, что у git grep (cfgSearch). Расхождения – в w; итог – их число.
func slsVerify(clone, dir, queries string, w io.Writer) (int, error) {
	st, err := slsOpenStore(dir)
	if err != nil {
		return 0, err
	}
	out, err := exec.Command("git", "-C", clone, "rev-parse", "--verify", "refs/heads/main^{commit}").Output()
	if err != nil {
		return 0, fmt.Errorf("main клона: %w", err)
	}
	rev := strings.TrimSpace(string(out)) // коммит хранилища – иной, если пакет собран на коммите графа
	names := make([]string, len(st.ents))
	for i, e := range st.ents {
		names[i] = rev + ":" + e.path
	}
	cat, err := slsCatFile(clone, names)
	if err != nil {
		return 0, err
	}
	defer cat.close()
	bad := 0
	for i := range st.ents {
		want, err := cat.next()
		if err != nil {
			return bad, fmt.Errorf("%s: %w", st.ents[i].path, err)
		}
		got, err := st.read(int32(i))
		if err != nil {
			return bad, err
		}
		if !bytes.Equal(got, want) {
			bad++
			fmt.Fprintf(w, "файл %s: %d байт вместо %d\n", st.ents[i].path, len(got), len(want))
		}
	}
	if err := cat.close(); err != nil {
		return bad, err
	}
	b, err := os.ReadFile(queries)
	if err != nil {
		return bad, err
	}
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if line == "" {
			continue
		}
		var q struct {
			Query string `json:"query"`
			Glob  string `json:"path_glob"`
		}
		if err := json.Unmarshal([]byte(line), &q); err != nil {
			return bad, fmt.Errorf("запрос %q: %w", line, err)
		}
		n++
		o := canon.O("repository_id", "verify", "query", q.Query, "path_glob", q.Glob, "offset", 0, "limit", cfgGrepCap,
			"case_sensitive", true)
		_, want, err := cfgSearch(clone, rev, o)
		if err != nil {
			return bad, err
		}
		want = bytes.ReplaceAll(want, []byte(rev), []byte(st.commit))
		_, got, err := st.call("POST", source.Templatize+"/code-search", o, 0, 0)
		if err != nil {
			return bad, err
		}
		if !bytes.Equal(got, want) {
			bad++
			fmt.Fprintf(w, "поиск %q в %q: %d байт ответа вместо %d\n", q.Query, q.Glob, len(got), len(want))
		}
	}
	fmt.Fprintf(w, "файлов %d, поисков %d, расхождений %d\n", len(st.ents), n, bad)
	return bad, nil
}

// slsSearchBench – поиски из queries по хранилищу dir: время, прочитанные файлы (их исходный размер) и строки на
// каждый, самые долгие – первыми.
func slsSearchBench(dir, queries string, w io.Writer) error {
	st, err := slsOpenStore(dir)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(queries)
	if err != nil {
		return err
	}
	type row struct {
		q, g        string
		took        time.Duration
		files, hits int
		bytes       int64
		partial     bool
	}
	var rows []row
	var total time.Duration
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var q struct {
			Query string `json:"query"`
			Glob  string `json:"path_glob"`
		}
		if err := json.Unmarshal([]byte(line), &q); err != nil {
			return fmt.Errorf("запрос %q: %w", line, err)
		}
		t0 := time.Now()
		_, specs := cfgSpecs(canon.O("query", q.Query, "path_glob", q.Glob))
		ids, pats, err := st.plan(specs, q.Query)
		if err != nil {
			return err
		}
		hits, partial, err := st.scan(ids, pats)
		if err != nil {
			return err
		}
		r := row{q: q.Query, g: q.Glob, took: time.Since(t0), files: len(ids), hits: len(hits), partial: partial}
		for _, id := range ids {
			r.bytes += st.ents[id].size
		}
		total += r.took
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].took > rows[j].took })
	for _, r := range rows {
		fmt.Fprintf(w, "%6.2f с  файлов %6d (%5d МБ)  строк %5d%s  %q в %q\n", r.took.Seconds(), r.files, r.bytes>>20,
			r.hits, map[bool]string{true: "+", false: ""}[r.partial], r.q, r.g)
	}
	fmt.Fprintf(w, "поисков %d, всего %.1f с\n", len(rows), total.Seconds())
	return nil
}
