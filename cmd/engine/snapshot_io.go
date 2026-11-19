// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

type snapObject struct {
	Size   int64
	SHA256 string
}
type snapOrigin struct {
	local, bucket string
	client        *http.Client
	mutex         sync.Mutex
	urls          map[string]string // ключ объекта → подписанная ссылка вызывающего (engine_config, /pack)
	token         string
	refresh       time.Time
	reads, bytes  atomic.Int64 // куски files.dat
	triReads      atomic.Int64 // куски trigrams.idx
	triBytes      atomic.Int64
	whole         atomic.Int64 // байт объектов, скачанных целиком (оглавление, дерево, индекс у локального снимка)
	waitNs        atomic.Int64 // суммарное ожидание S3: от запроса до последнего байта
	inflight      atomic.Int64
	inflightMax   atomic.Int64
	retries       atomic.Int64
	slots         chan struct{} // предел одновременных запросов к S3 (nil – без предела)
}

// snapTransport – соединения с S3 держать открытыми: новое TLS на каждый кусок – 50–180 мс. HTTP/1.1 с отдельными
// соединениями вместо одного HTTP/2 не быстрее (19.11): упор – полоса экземпляра к S3, ~15 МБ/с на все запросы.
func snapTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConns, t.MaxIdleConnsPerHost, t.IdleConnTimeout = 256, 128, 5*time.Minute
	return t
}

// begin – учёт ожидания S3 и одновременных запросов; вызвать возвращённое по прочтении тела
func (o *snapOrigin) begin() func() {
	start := time.Now()
	if o.slots != nil {
		o.slots <- struct{}{}
	}
	n := o.inflight.Add(1)
	for m := o.inflightMax.Load(); n > m && !o.inflightMax.CompareAndSwap(m, n); m = o.inflightMax.Load() {
	}
	return func() {
		o.inflight.Add(-1)
		if o.slots != nil {
			<-o.slots
		}
		o.waitNs.Add(int64(time.Since(start)))
	}
}

// sign – ссылка на объект key; объект слоя не меняется, поэтому новая ссылка просто заменяет истёкшую.
func (o *snapOrigin) sign(key, u string) {
	o.mutex.Lock()
	defer o.mutex.Unlock()
	if o.urls == nil {
		o.urls = map[string]string{}
	}
	o.urls[key] = u
}

// remote – объект читается по сети (ссылка или бакет), а не из каталога снимков.
func (o *snapOrigin) remote(key string) bool {
	o.mutex.Lock()
	defer o.mutex.Unlock()
	_, signed := o.urls[key]
	return signed || o.local == ""
}

func (o *snapOrigin) get(key, span string) (*http.Response, error) {
	o.mutex.Lock()
	signed, isSigned := o.urls[key]
	if !isSigned && o.bucket == "" {
		o.mutex.Unlock()
		return nil, os.ErrNotExist
	}
	if !isSigned && time.Now().After(o.refresh) {
		t, err := slsToken()
		if err != nil {
			o.mutex.Unlock()
			return nil, err
		}
		o.token = t
		o.refresh = time.Now().Add(10 * time.Minute)
	}
	token := o.token
	o.mutex.Unlock()
	want := 200
	if span != "" {
		want = 206
	}
	// S3 под сотнями мелких чтений индекса отвечает 503 (SlowDown): GET безопасно повторить с растущей паузой
	var resp *http.Response
	for try := 0; ; try++ {
		target := signed
		if !isSigned {
			target = "https://storage.yandexcloud.net/" + o.bucket + "/" + key
		}
		req, err := http.NewRequest("GET", target, nil)
		if err != nil {
			return nil, err
		}
		if !isSigned {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if span != "" {
			req.Header.Set("Range", span)
		}
		resp, err = o.client.Do(req)
		again := err != nil || resp.StatusCode == 429 || resp.StatusCode >= 500
		if !again || try == 5 {
			if err != nil {
				return nil, err
			}
			break
		}
		if resp != nil {
			resp.Body.Close()
		}
		o.retries.Add(1)
		time.Sleep(time.Duration(50<<try)*time.Millisecond + time.Duration(rand.Int64N(50))*time.Millisecond)
	}
	if resp.StatusCode != want {
		resp.Body.Close()
		if resp.StatusCode == 404 {
			return nil, os.ErrNotExist
		}
		if isSigned {
			return nil, snapHTTPErr("GET", resp.StatusCode)
		}
		return nil, fmt.Errorf("хранилище: HTTP %d, ожидался %d", resp.StatusCode, want)
	}
	return resp, nil
}
func (o *snapOrigin) open(key string) (io.ReadCloser, error) {
	if !o.remote(key) {
		return os.Open(filepath.Join(o.local, key))
	}
	resp, err := o.get(key, "")
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}
func (o *snapOrigin) materialize(key, dst string, obj snapObject) error {
	if obj.Size < 0 || obj.Size > 512<<20 || len(obj.SHA256) != 64 {
		return fmt.Errorf("размер или хеш индекса вне пределов")
	}
	done := o.begin()
	defer done()
	in, err := o.open(key)
	if err != nil {
		return err
	}
	defer in.Close()
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(in, obj.Size+1))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	o.whole.Add(n)
	if n != obj.Size || hex.EncodeToString(h.Sum(nil)) != obj.SHA256 {
		return fmt.Errorf("не совпала контрольная сумма индекса")
	}
	return nil
}

type snapRange struct {
	origin *snapOrigin
	key    string
	size   int64
	tri    bool // индекс триграмм: свои счётчики
}

func (r *snapRange) ReadAt(p []byte, off int64) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if off < 0 || off >= r.size {
		return 0, io.EOF
	}
	n := int(min(int64(len(p)), r.size-off))
	end := off + int64(n) - 1
	done := r.origin.begin()
	defer done()
	resp, err := r.origin.get(r.key, fmt.Sprintf("bytes=%d-%d", off, end))
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", off, end, r.size) {
		return 0, fmt.Errorf("неверный Content-Range")
	}
	got, err := io.ReadFull(resp.Body, p[:n])
	if r.tri {
		r.origin.triReads.Add(1)
		r.origin.triBytes.Add(int64(got))
	} else {
		r.origin.reads.Add(1)
		r.origin.bytes.Add(int64(got))
	}
	if err == nil && n < len(p) {
		err = io.EOF
	}
	return got, err
}

// snapCached – объект S3 кусками по chunk байт в разреженный файл экземпляра: сотни мелких Range (списки индекса
// триграмм, блоки files.dat) становятся десятками крупных и идут параллельно, повторное чтение – с диска.
type snapCached struct {
	src   io.ReaderAt
	size  int64
	chunk int64
	f     *os.File
	mu    sync.Mutex
	got   map[int64]*snapChunk
}
type snapChunk struct {
	done chan struct{}
	err  error
}

func newSnapCached(src io.ReaderAt, size, chunk int64, path string) (*snapCached, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return nil, err
	}
	return &snapCached{src: src, size: size, chunk: chunk, f: f, got: map[int64]*snapChunk{}}, nil
}
func (c *snapCached) Close() error { return c.f.Close() }

// ensure – кусок k на диске; одновременные чтения одного куска ждут один запрос, неудача не запоминается
func (c *snapCached) ensure(k int64) error {
	c.mu.Lock()
	if g := c.got[k]; g != nil {
		c.mu.Unlock()
		<-g.done
		return g.err
	}
	g := &snapChunk{done: make(chan struct{})}
	c.got[k] = g
	c.mu.Unlock()
	off := k * c.chunk
	buf := make([]byte, min(c.chunk, c.size-off))
	_, g.err = c.src.ReadAt(buf, off)
	if g.err == nil {
		_, g.err = c.f.WriteAt(buf, off)
	}
	if g.err != nil {
		c.mu.Lock()
		delete(c.got, k)
		c.mu.Unlock()
	}
	close(g.done)
	return g.err
}
func (c *snapCached) ReadAt(p []byte, off int64) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if off < 0 || off >= c.size {
		return 0, io.EOF
	}
	end := min(off+int64(len(p)), c.size)
	first, last := off/c.chunk, (end-1)/c.chunk
	errs := make([]error, last-first+1)
	var wg sync.WaitGroup
	for k := first; k <= last; k++ {
		wg.Go(func() { errs[k-first] = c.ensure(k) })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return 0, err
		}
	}
	n, err := c.f.ReadAt(p[:end-off], off)
	if err == nil && end-off < int64(len(p)) {
		err = io.EOF
	}
	return n, err
}
