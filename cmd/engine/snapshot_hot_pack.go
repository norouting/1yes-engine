// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

package main

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
)

type snapshotHotPart struct {
	Name, SHA256 string
	Chunk        int64
	Blocks       []int64
}

// loadHotPack – эксперимент с одним объектом вместо мелких чтений. Ошибка оставляет обычный путь Range.
func (a *snapshotAPI) loadHotPack(key string, artifacts map[string]snapObject, data, index *snapCached) (int, error) {
	if data == nil || index == nil {
		return 0, fmt.Errorf("горячий набор требует кеш блоков")
	}
	done := a.origin.begin()
	defer done()
	in, err := a.origin.open(key + "hot-v1.dat")
	if err != nil {
		return 0, err
	}
	defer in.Close()
	const maxPayload = 256 << 20
	gz, err := gzip.NewReader(io.LimitReader(in, maxPayload+1<<20))
	if err != nil {
		return 0, err
	}
	defer gz.Close()
	rd := bufio.NewReaderSize(gz, 64<<10)
	header, err := rd.ReadSlice('\n')
	if err != nil {
		return 0, err
	}
	var parts []snapshotHotPart
	if err = json.Unmarshal(header, &parts); err != nil {
		return 0, err
	}
	caches := map[string]*snapCached{"files.dat": data, "trigrams.idx": index}
	var bytes int64
	for _, p := range parts {
		c := caches[p.Name]
		if c == nil || p.Chunk != c.chunk || p.SHA256 != artifacts[p.Name].SHA256 {
			return 0, fmt.Errorf("горячий набор не соответствует снимку")
		}
		delete(caches, p.Name)
		var prev int64 = -1
		for _, k := range p.Blocks {
			if k <= prev || k > (c.size-1)/c.chunk {
				return 0, fmt.Errorf("неверный номер блока горячего набора")
			}
			prev = k
			bytes += min(c.chunk, c.size-k*c.chunk)
		}
	}
	if len(caches) != 0 || bytes > maxPayload {
		return 0, fmt.Errorf("неверный состав горячего набора")
	}
	payload := make([]byte, bytes)
	if _, err := io.ReadFull(rd, payload); err != nil {
		return 0, err
	}
	if _, err := rd.ReadByte(); err != io.EOF {
		return 0, fmt.Errorf("неверный конец горячего набора: %v", err)
	}
	// Снимок ещё не виден обработчикам. Публикуем карту блоков только после успешной записи.
	caches = map[string]*snapCached{"files.dat": data, "trigrams.idx": index}
	chunks := make(map[*snapCached]map[int64]*snapChunk, len(parts))
	doneChunk := make(chan struct{})
	close(doneChunk)
	chunk := &snapChunk{done: doneChunk}
	var position int64
	for _, p := range parts {
		c := caches[p.Name]
		got := make(map[int64]*snapChunk, len(p.Blocks))
		for _, k := range p.Blocks {
			offset := k * c.chunk
			end := position + min(c.chunk, c.size-offset)
			if _, err := c.f.WriteAt(payload[position:end], offset); err != nil {
				return 0, err
			}
			got[k] = chunk
			position = end
		}
		chunks[c] = got
	}
	for c, got := range chunks {
		c.got = got
	}
	return len(payload), nil
}
