// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/source.py (Repo.picture), zipfile Python 3.13 (чтение архива из памяти)
package source

import (
	"bytes"
	"compress/bzip2"
	"compress/flate"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"math/big"
	"math/bits"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/1yes-pro/engine/internal/py"
)

// Архив картинки читается как zipfile.ZipFile(io.BytesIO(data)).read(имя): те же проверки в том же порядке и те же
// исключения. BadZipFile (и ошибка CRC) Repo.Picture превращает в «нет картинки»; остальное – zlib.error, зашифрованный
// файл, неизвестное сжатие, обрыв данных (EOFError), имя не в UTF-8 – уходит выше, как у Python.

const (
	zipMaxComment   = 1<<16 - 1 // ZIP_MAX_COMMENT
	zipEndSize      = 22        // structEndArchive
	zipEnd64LocSize = 20        // structEndArchive64Locator
	zipEnd64Size    = 56        // structEndArchive64
	zipCentralSize  = 46        // structCentralDir
	zipHeaderSize   = 30        // structFileHeader
	zipMaxExtract   = 63        // MAX_EXTRACT_VERSION
	zipMaxN         = 1<<31 - 1 // ZipExtFile.MAX_N: предел вывода за один decompress
)

// cp437High – bytes(range(128, 256)).decode("cp437"): имена без флага UTF-8.
var cp437High = [128]rune{
	0x00c7, 0x00fc, 0x00e9, 0x00e2, 0x00e4, 0x00e0, 0x00e5, 0x00e7, 0x00ea, 0x00eb, 0x00e8, 0x00ef,
	0x00ee, 0x00ec, 0x00c4, 0x00c5, 0x00c9, 0x00e6, 0x00c6, 0x00f4, 0x00f6, 0x00f2, 0x00fb, 0x00f9,
	0x00ff, 0x00d6, 0x00dc, 0x00a2, 0x00a3, 0x00a5, 0x20a7, 0x0192, 0x00e1, 0x00ed, 0x00f3, 0x00fa,
	0x00f1, 0x00d1, 0x00aa, 0x00ba, 0x00bf, 0x2310, 0x00ac, 0x00bd, 0x00bc, 0x00a1, 0x00ab, 0x00bb,
	0x2591, 0x2592, 0x2593, 0x2502, 0x2524, 0x2561, 0x2562, 0x2556, 0x2555, 0x2563, 0x2551, 0x2557,
	0x255d, 0x255c, 0x255b, 0x2510, 0x2514, 0x2534, 0x252c, 0x251c, 0x2500, 0x253c, 0x255e, 0x255f,
	0x255a, 0x2554, 0x2569, 0x2566, 0x2560, 0x2550, 0x256c, 0x2567, 0x2568, 0x2564, 0x2565, 0x2559,
	0x2558, 0x2552, 0x2553, 0x256b, 0x256a, 0x2518, 0x250c, 0x2588, 0x2584, 0x258c, 0x2590, 0x2580,
	0x03b1, 0x00df, 0x0393, 0x03c0, 0x03a3, 0x03c3, 0x00b5, 0x03c4, 0x03a6, 0x0398, 0x03a9, 0x03b4,
	0x221e, 0x03c6, 0x03b5, 0x2229, 0x2261, 0x00b1, 0x2265, 0x2264, 0x2320, 0x2321, 0x00f7, 0x2248,
	0x00b0, 0x2219, 0x00b7, 0x221a, 0x207f, 0x00b2, 0x25a0, 0x00a0,
}

func badZip(format string, args ...any) error { return py.Raise("BadZipFile", format, args...) }

func le16(b []byte) int    { return int(binary.LittleEndian.Uint16(b)) }
func le32(b []byte) uint32 { return binary.LittleEndian.Uint32(b) }
func le64(b []byte) uint64 { return binary.LittleEndian.Uint64(b) }

// readAt – BytesIO.seek(pos) + read(n): за концом – пусто, n < 0 – до конца.
func readAt(data []byte, pos, n int64) []byte {
	if pos >= int64(len(data)) {
		return nil
	}
	if n < 0 || n > int64(len(data))-pos {
		return data[pos:]
	}
	return data[pos : pos+n]
}

// zipEnd – запись «конец центрального каталога»: размер и смещение каталога, где сама запись.
type zipEnd struct{ size, offset, location int64 }

// zipEndRec – _EndRecData (+ _EndRecData64): nil – записи нет. OSError Python («Unknown I/O error») _RealGetContents
// превращает в BadZipFile «File is not a zip file» – здесь сразу так.
func zipEndRec(data []byte) (*zipEnd, error) {
	size := int64(len(data))
	rec := readAt(data, max(0, size-zipEndSize), zipEndSize) // seek(-22, 2) у BytesIO – не меньше 0
	if len(rec) == zipEndSize && bytes.HasPrefix(rec, []byte("PK\x05\x06")) && rec[20] == 0 && rec[21] == 0 {
		return zipEnd64(data, size-zipEndSize, &zipEnd{int64(le32(rec[12:])), int64(le32(rec[16:])), size - zipEndSize})
	}
	from := max(size-zipMaxComment-zipEndSize, 0)
	chunk := readAt(data, from, zipMaxComment+zipEndSize)
	start := bytes.LastIndex(chunk, []byte("PK\x05\x06"))
	if start < 0 {
		return nil, nil
	}
	rec = chunk[start:min(start+zipEndSize, len(chunk))]
	if len(rec) != zipEndSize {
		return nil, nil
	}
	loc := from + int64(start)
	return zipEnd64(data, loc, &zipEnd{int64(le32(rec[12:])), int64(le32(rec[16:])), loc})
}

func zipEnd64(data []byte, offset int64, e *zipEnd) (*zipEnd, error) {
	offset -= zipEnd64LocSize
	if offset < 0 {
		return e, nil
	}
	loc := readAt(data, offset, zipEnd64LocSize)
	if len(loc) != zipEnd64LocSize {
		return nil, badZip("File is not a zip file")
	}
	if !bytes.HasPrefix(loc, []byte("PK\x06\x07")) {
		return e, nil
	}
	diskno, reloff, disks := le32(loc[4:]), le64(loc[8:]), le32(loc[16:])
	if diskno != 0 || disks > 1 {
		return nil, badZip("zipfiles that span multiple disks are not supported")
	}
	offset -= zipEnd64Size
	if offset < 0 || reloff > uint64(offset) {
		return nil, badZip("Corrupt zip64 end of central directory locator")
	}
	extra := offset - int64(reloff)
	rec := readAt(data, int64(reloff), zipEnd64Size)
	if len(rec) != zipEnd64Size {
		return nil, badZip("File is not a zip file")
	}
	if !bytes.HasPrefix(rec, []byte("PK\x06\x06")) && int64(reloff) != offset { // данные перед архивом
		extra = 0
		if rec = readAt(data, offset, zipEnd64Size); len(rec) != zipEnd64Size {
			return nil, badZip("File is not a zip file")
		}
	}
	if !bytes.HasPrefix(rec, []byte("PK\x06\x06")) {
		return nil, badZip("Zip64 end of central directory record not found")
	}
	sz, dirsize, diroffset := le64(rec[4:]), le64(rec[40:]), le64(rec[48:])
	sum, c1 := bits.Add64(diroffset, dirsize, 0)
	sz12, c2 := bits.Add64(sz, 12, 0)
	if c1 != 0 || sum != reloff || c2 != 0 || sz12 != uint64(zipEnd64Size+extra) {
		return nil, badZip("Corrupt zip64 end of central directory record")
	}
	return &zipEnd{int64(dirsize), int64(diroffset), offset - extra}, nil // сумма – reloff: оба влезают
}

// zipEntry – ZipInfo из центрального каталога.
type zipEntry struct {
	orig, name    string // orig_filename, filename
	flags, method int
	crc           uint32
	compSize      uint64
	size          uint64
	offset, end   *big.Int // header_offset (с данными перед архивом), _end_offset
}

// zipName – имя файла: флаг 0x800 – UTF-8 (неправильное – UnicodeDecodeError), иначе cp437.
func zipName(b []byte, flags int) (string, error) {
	if flags&0x800 != 0 {
		if !utf8.Valid(b) {
			return "", py.UTF8Error(b)
		}
		return string(b), nil
	}
	var s strings.Builder
	for _, c := range b {
		if c < 0x80 {
			s.WriteByte(c)
		} else {
			s.WriteRune(cp437High[c-0x80])
		}
	}
	return s.String(), nil
}

// zipSanitize – _sanitize_filename (posix): имя до первого NUL.
func zipSanitize(s string) string {
	if i := strings.IndexByte(s, 0); i >= 0 {
		return s[:i]
	}
	return s
}

// decodeExtra – ZipInfo._decodeExtra: zip64 (размеры и смещение) и юникодное имя (0x7075).
func (x *zipEntry) decodeExtra(extra []byte, nameCRC uint32, hoff *uint64) error {
	for len(extra) >= 4 {
		tp, ln := le16(extra), le16(extra[2:])
		if ln+4 > len(extra) {
			return badZip("Corrupt extra field %04x (size=%d)", tp, ln)
		}
		data := extra[4 : ln+4]
		switch tp {
		case 0x0001:
			take := func(field string, v *uint64) error {
				if len(data) < 8 {
					return badZip("Corrupt zip64 extra field. %s not found.", field)
				}
				*v, data = le64(data), data[8:]
				return nil
			}
			if x.size == 1<<64-1 || x.size == 0xFFFF_FFFF {
				if err := take("File size", &x.size); err != nil {
					return err
				}
			}
			if x.compSize == 0xFFFF_FFFF {
				if err := take("Compress size", &x.compSize); err != nil {
					return err
				}
			}
			if *hoff == 0xFFFF_FFFF {
				if err := take("Header offset", hoff); err != nil {
					return err
				}
			}
		case 0x7075:
			if len(data) < 5 {
				return badZip("Corrupt unicode path extra field (0x7075)")
			}
			if data[0] == 1 && le32(data[1:]) == nameCRC {
				if !utf8.Valid(data[5:]) {
					return badZip("Corrupt unicode path extra field (0x7075): invalid utf-8 bytes")
				}
				if len(data) > 5 { // пустое – только предупреждение
					x.name = zipSanitize(string(data[5:]))
				}
			}
		}
		extra = extra[ln+4:]
	}
	return nil
}

// zipContents – _RealGetContents: записи в порядке каталога и имя → последняя запись с ним (NameToInfo).
func zipContents(data []byte) ([]*zipEntry, map[string]*zipEntry, error) {
	e, err := zipEndRec(data)
	if err != nil {
		return nil, nil, err
	}
	if e == nil {
		return nil, nil, badZip("File is not a zip file")
	}
	concat := e.location - e.size - e.offset // данные перед архивом
	startDir := e.offset + concat
	if startDir < 0 {
		return nil, nil, badZip("Bad offset for central directory")
	}
	cd := readAt(data, startDir, e.size)
	take := func(n int) []byte {
		b := cd[:min(n, len(cd))]
		cd = cd[len(b):]
		return b
	}
	var list []*zipEntry
	byName := map[string]*zipEntry{}
	for total := int64(0); total < e.size; {
		h := take(zipCentralSize)
		if len(h) != zipCentralSize {
			return nil, nil, badZip("Truncated central directory")
		}
		if !bytes.HasPrefix(h, []byte("PK\x01\x02")) {
			return nil, nil, badZip("Bad magic number for central directory")
		}
		fnLen, exLen, cmLen := le16(h[28:]), le16(h[30:]), le16(h[32:])
		fn := take(fnLen)
		nameCRC := crc32.ChecksumIEEE(fn)
		flags := le16(h[8:])
		name, err := zipName(fn, flags)
		if err != nil {
			return nil, nil, err
		}
		extra := take(exLen)
		take(cmLen)
		x := &zipEntry{orig: name, name: zipSanitize(name), flags: flags, method: le16(h[10:]), crc: le32(h[16:]),
			compSize: uint64(le32(h[20:])), size: uint64(le32(h[24:]))}
		if v := h[6]; v > zipMaxExtract {
			return nil, nil, py.Raise("NotImplementedError", "zip file version %.1f", float64(v)/10)
		}
		hoff := uint64(le32(h[42:]))
		if err := x.decodeExtra(extra, nameCRC, &hoff); err != nil {
			return nil, nil, err
		}
		x.offset = new(big.Int).Add(new(big.Int).SetUint64(hoff), big.NewInt(concat))
		list = append(list, x)
		byName[x.name] = x
		total += int64(zipCentralSize + fnLen + exLen + cmLen)
	}
	sorted := slices.Clone(list)
	slices.SortStableFunc(sorted, func(a, b *zipEntry) int { return a.offset.Cmp(b.offset) })
	end := big.NewInt(startDir)
	for i := len(sorted) - 1; i >= 0; i-- {
		sorted[i].end, end = end, sorted[i].offset
	}
	return list, byName, nil
}

// inflate – состояние распаковки после очередной порции: поток кончился, нужны ещё данные, упёрлись в предел вывода.
type inflate int

const (
	streamEnd inflate = iota
	streamNeed
	streamMore
)

// pull – вывод распаковщика до limit байт; ошибка данных – как у модуля Python (zlib.error, OSError у bz2).
func pull(r io.Reader, limit int, bz bool) ([]byte, inflate, error) {
	out := []byte{}
	buf := make([]byte, 32<<10)
	for len(out) < limit {
		n, err := r.Read(buf[:min(len(buf), limit-len(out))])
		out = append(out, buf[:n]...)
		switch {
		case err == nil:
		case errors.Is(err, io.EOF):
			return out, streamEnd, nil
		case errors.Is(err, io.ErrUnexpectedEOF):
			return out, streamNeed, nil
		case bz && err.Error() == "bzip2 data invalid: bad magic value in continuation file":
			return out, streamEnd, nil // за концом потока – не bzip2: Python оставляет их в unused_data
		case bz:
			return nil, 0, py.Raise("OSError", "Invalid data stream")
		default:
			return nil, 0, py.Raise("error", "Error -3 while decompressing data: %s", err.Error())
		}
	}
	return out, streamMore, nil
}

// zipRead – ZipFile.open(имя) + ZipExtFile.read(): проверки заголовка записи, затем чтение порциями MAX_N, как
// ZipExtFile._read1/_read2.
func zipRead(data []byte, x *zipEntry, name string) ([]byte, error) {
	switch {
	case x.offset.Sign() < 0:
		return nil, py.Raise("ValueError", "negative seek value %s", x.offset)
	case !x.offset.IsInt64():
		return nil, py.Raise("OverflowError", "Python int too large to convert to C ssize_t")
	}
	p := x.offset.Int64()
	h := readAt(data, p, zipHeaderSize)
	p += int64(len(h))
	if len(h) != zipHeaderSize {
		return nil, badZip("Truncated file header")
	}
	if !bytes.HasPrefix(h, []byte("PK\x03\x04")) {
		return nil, badZip("Bad magic number for file header")
	}
	fn := readAt(data, p, int64(le16(h[26:])))
	p += int64(len(fn)) + int64(le16(h[28:])) // seek(extra, 1): позиция может уйти за конец данных
	if x.flags&0x20 != 0 {
		return nil, py.Raise("NotImplementedError", "compressed patched data (flag bit 5)")
	}
	if x.flags&0x40 != 0 {
		return nil, py.Raise("NotImplementedError", "strong encryption (flag bit 6)")
	}
	fname, err := zipName(fn, le16(h[6:]))
	if err != nil {
		return nil, err
	}
	if fname != x.orig {
		return nil, badZip("File name in directory %s and header differ.", py.ReprStr(x.orig))
	}
	if x.end != nil {
		reach := new(big.Int).Add(big.NewInt(p), new(big.Int).SetUint64(x.compSize))
		if reach.Cmp(x.end) > 0 && x.end.Cmp(x.offset) != 0 { // равны – Python только предупреждает
			return nil, badZip("Overlapped entries: %s (possible zip bomb)", py.ReprStr(x.orig))
		}
	}
	if x.flags&1 != 0 {
		return nil, py.Raise("RuntimeError", "File %s is encrypted, password required for extraction",
			py.ReprStr(name))
	}
	switch x.method {
	case 0, 8, 12:
	case 14:
		return nil, py.Raise("NotImplementedError", "LZMA (метод 14) в Go не поддержан") // Python читает; см. ported.md
	default:
		return nil, py.Raise("NotImplementedError", "That compression method is not supported")
	}
	compLeft, left := x.compSize, x.size
	var dec io.Reader
	var crc uint32
	out := []byte{}
	for round, eof := 0, false; !eof; round++ {
		var chunk []byte
		switch {
		case compLeft > 0 && (round == 0 || x.method == 0): // _read2: не дальше compress_size; пусто – EOFError
			chunk = readAt(data, p, int64(min(compLeft, zipMaxN)))
			p += int64(len(chunk))
			compLeft -= uint64(len(chunk))
			if len(chunk) == 0 {
				return nil, py.Raise("EOFError", "")
			}
		case compLeft > 0: // распаковщику нужен ещё вход, а данные кончились (больше – только у архивов больше 2 ГБ)
			return nil, py.Raise("EOFError", "")
		}
		var piece []byte
		switch x.method {
		case 0:
			piece, eof = chunk, compLeft == 0
		case 8:
			if dec == nil {
				dec = flate.NewReader(bytes.NewReader(chunk))
			}
			var st inflate
			if piece, st, err = pull(dec, zipMaxN, false); err != nil {
				return nil, err
			}
			eof = st == streamEnd || compLeft == 0 && st != streamMore
		case 12:
			var st inflate
			if piece, st, err = pull(bzip2.NewReader(bytes.NewReader(chunk)), int(^uint(0)>>1), true); err != nil {
				return nil, err
			}
			eof = st == streamEnd || compLeft == 0
		}
		if uint64(len(piece)) >= left {
			piece, left, eof = piece[:left], 0, true
		} else {
			left -= uint64(len(piece))
		}
		crc = crc32.Update(crc, crc32.IEEETable, piece)
		if eof && crc != x.crc {
			return nil, badZip("Bad CRC-32 for file %s", py.ReprStr(x.name))
		}
		out = append(out, piece...)
	}
	return out, nil
}

// zipPick – Repo.picture: первое из names, что есть в namelist(), и z.read(его); ok=false – ни одного.
func zipPick(data []byte, names ...string) ([]byte, bool, error) {
	list, byName, err := zipContents(data)
	if err != nil {
		return nil, false, err
	}
	for _, n := range names {
		if slices.ContainsFunc(list, func(x *zipEntry) bool { return x.name == n }) {
			b, err := zipRead(data, byName[n], n)
			return b, err == nil, err
		}
	}
	return nil, false, nil
}

// ZipArchive – zipfile.ZipFile(io.BytesIO(data)) для слоёв над ядром (XLSX табличного документа): Names – namelist(),
// Read – read(имя) (имени нет – KeyError).
type ZipArchive struct {
	data   []byte
	list   []*zipEntry
	byName map[string]*zipEntry
}

// OpenZip – ZipFile(io.BytesIO(data)): ошибка – BadZipFile и другие исключения zipfile.
func OpenZip(data []byte) (*ZipArchive, error) {
	list, byName, err := zipContents(data)
	if err != nil {
		return nil, err
	}
	return &ZipArchive{data: data, list: list, byName: byName}, nil
}

// Names – namelist(): имена в порядке центрального каталога.
func (z *ZipArchive) Names() []string {
	out := make([]string, len(z.list))
	for i, x := range z.list {
		out[i] = x.name
	}
	return out
}

// Read – read(имя).
func (z *ZipArchive) Read(name string) ([]byte, error) {
	x, ok := z.byName[name]
	if !ok {
		return nil, py.Raise("KeyError", "\"There is no item named %s in the archive\"", py.ReprStr(name))
	}
	return zipRead(z.data, x, name)
}
