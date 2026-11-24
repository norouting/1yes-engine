// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.

package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/1yes-pro/engine/internal/facts"
	"github.com/1yes-pro/engine/internal/py"
)

const localFactsCacheFormat = 1

type localFactsResult struct {
	facts.Card
	Snapshot string `json:"snapshot"`
	HeadSHA  string `json:"head_sha"`
	CacheHit bool   `json:"cache_hit"`
}

type localFactsCache struct {
	Format   int        `json:"format"`
	Analyzer string     `json:"analyzer"`
	Snapshot string     `json:"snapshot"`
	Card     facts.Card `json:"card"`
}

var localFactsLocks sync.Map // корень рабочей копии → блокировка снимка и расчёта

func localObjectFacts(ctx context.Context, state, repo, src, object string, refresh bool, expectedSHA string) (localFactsResult, error) {
	object, err := facts.CanonicalObject(object)
	if err != nil {
		return localFactsResult{}, err
	}
	root, err := localGit(repo, "", nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return localFactsResult{}, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return localFactsResult{}, err
	}
	stored, _ := localFactsLocks.LoadOrStore(root, make(chan struct{}, 1))
	lock := stored.(chan struct{})
	select {
	case lock <- struct{}{}:
		defer func() { <-lock }()
	case <-ctx.Done():
		return localFactsResult{}, ctx.Err()
	}

	head, err := localFactsHead(ctx, root)
	if err != nil {
		return localFactsResult{}, err
	}
	if msg := checkExpectedSHA(expectedSHA, head); msg != "" {
		return localFactsResult{}, errors.New(msg)
	}
	src = strings.Trim(filepath.ToSlash(src), "/")
	files, _, _, err := snapCollect(root, "", true, false, src)
	if err != nil {
		return localFactsResult{}, err
	}
	current, err := localFactsHead(ctx, root)
	if err != nil {
		return localFactsResult{}, err
	}
	if head != current {
		return localFactsResult{}, errors.New("HEAD изменился во время сбора снимка – повторите запрос")
	}

	cacheRoot, err := filepath.Abs(filepath.Join(state, "object-facts"))
	if err != nil {
		return localFactsResult{}, err
	}
	if err := os.MkdirAll(cacheRoot, 0o700); err != nil {
		return localFactsResult{}, err
	}
	cacheRoot, err = filepath.EvalSymlinks(cacheRoot)
	if err != nil {
		return localFactsResult{}, err
	}
	var cachePrefix string
	if rel, err := filepath.Rel(root, cacheRoot); err == nil && filepath.IsLocal(rel) {
		cachePrefix = filepath.ToSlash(rel) + "/"
	}
	tree := make(map[string]string, len(files))
	paths := make([]string, 0, len(files))
	for path, file := range files {
		if cachePrefix != "" && strings.HasPrefix(file.repoPath, cachePrefix) {
			continue
		}
		tree[path] = file.entry
		mode, _, _ := snapSplitEntry(file.entry)
		if mode != snapModeLink {
			paths = append(paths, path)
		}
	}
	snapshot, err := snapTreeID(tree)
	if err != nil {
		return localFactsResult{}, err
	}
	result := localFactsResult{Snapshot: snapshot, HeadSHA: head}
	worktreeKey := sha256.Sum256([]byte(root + "\x00" + src))
	objectKey := sha256.Sum256([]byte(py.Lower(object)))
	analyzer := engineVersion()
	versionKey := sha256.Sum256(fmt.Appendf(nil, "%d\x00%s\x00%s", localFactsCacheFormat, analyzer, snapshot))
	cachePath := filepath.Join(cacheRoot, hex.EncodeToString(worktreeKey[:]), hex.EncodeToString(objectKey[:]), hex.EncodeToString(versionKey[:])+".json")
	if !refresh {
		data, err := os.ReadFile(cachePath)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return localFactsResult{}, err
		}
		var cached localFactsCache
		if err == nil && json.Unmarshal(data, &cached) == nil && cached.Format == localFactsCacheFormat &&
			cached.Analyzer == analyzer && cached.Snapshot == snapshot && strings.EqualFold(cached.Card.Object, object) {
			result.Card, result.CacheHit = cached.Card, true
			return result, nil
		}
	}

	slices.Sort(paths)
	result.Card, err = localFactsCollect(ctx, root, object, files, paths)
	if err != nil {
		return localFactsResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return localFactsResult{}, err
	}
	if err := writeLocalFacts(cachePath, localFactsCache{
		Format: localFactsCacheFormat, Analyzer: analyzer, Snapshot: snapshot, Card: result.Card,
	}); err != nil {
		return localFactsResult{}, err
	}
	return result, nil
}

func localFactsHead(ctx context.Context, repo string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", repo, "rev-parse", "--verify", "--quiet", "HEAD^{commit}")
	data, err := cmd.Output()
	if err == nil {
		return strings.TrimSpace(string(data)), nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", nil // рабочая копия до первого коммита
	}
	return "", fmt.Errorf("HEAD: %w", err)
}

func localFactsCollect(ctx context.Context, repo, object string, files map[string]snapFile, paths []string) (facts.Card, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", repo, "cat-file", "--batch")
	in, err := cmd.StdinPipe()
	if err != nil {
		return facts.Card{}, err
	}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return facts.Card{}, err
	}
	if err := cmd.Start(); err != nil {
		in.Close()
		pipe.Close()
		return facts.Card{}, err
	}
	cat := &slsCat{cmd: cmd, r: bufio.NewReader(pipe)}
	var mu sync.Mutex
	card, err := facts.Collect(object, paths, func(path string) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		file, ok := files[path]
		mode, _, _ := snapSplitEntry(file.entry)
		if !ok || mode == snapModeLink {
			return nil, os.ErrNotExist
		}
		if _, err := io.WriteString(in, file.oid+"\n"); err != nil {
			return nil, err
		}
		return cat.next()
	})
	if err := errors.Join(err, in.Close(), cat.close()); err != nil {
		return facts.Card{}, err
	}
	for i := range card.Facts {
		if file, ok := files[card.Facts[i].Path]; ok {
			card.Facts[i].Path = file.repoPath
		}
	}
	return card, nil
}

func writeLocalFacts(path string, cached localFactsCache) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".facts-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	if err := errors.Join(enc.Encode(cached), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
