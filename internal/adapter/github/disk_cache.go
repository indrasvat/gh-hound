package github

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type diskCache struct {
	dir   string
	scope string
	limit int64
}

type diskCacheEntry struct {
	ETag         string `json:"etag,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
	Link         string `json:"link,omitempty"`
	Body         []byte `json:"body"`
	Immutable    bool   `json:"immutable,omitempty"`
}

func newDiskCache(dir, scope string, limit int64) diskCache {
	if dir == "" || limit <= 0 {
		return diskCache{}
	}
	return diskCache{dir: filepath.Join(dir, "responses-v1"), scope: scope, limit: limit}
}

func (c diskCache) path(key string) string {
	sum := sha256.Sum256([]byte(c.scope + "\x00" + key))
	return filepath.Join(c.dir, "response-"+hex.EncodeToString(sum[:])+".json")
}

func (c diskCache) load(key string) (cacheEntry, bool) {
	if c.dir == "" {
		return cacheEntry{}, false
	}
	file, err := os.Open(c.path(key))
	if err != nil {
		return cacheEntry{}, false
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > c.limit {
		return cacheEntry{}, false
	}
	data, err := io.ReadAll(io.LimitReader(file, c.limit))
	if err != nil {
		return cacheEntry{}, false
	}
	var entry diskCacheEntry
	if json.Unmarshal(data, &entry) != nil || entry.Body == nil {
		return cacheEntry{}, false
	}
	return cacheEntry{
		etag: entry.ETag, lastModified: entry.LastModified, link: entry.Link,
		body: entry.Body, immutable: entry.Immutable,
	}, true
}

func (c diskCache) remove(key string) {
	if c.dir != "" {
		_ = os.Remove(c.path(key))
	}
}

// Writes are best effort. An unavailable or full cache never fails a
// GitHub request. A sibling process sees either the old entry or the full
// replacement because the temporary file is written before the rename.
func (c diskCache) store(key string, entry cacheEntry) {
	if c.dir == "" {
		return
	}
	data, err := json.Marshal(diskCacheEntry{
		ETag: entry.etag, LastModified: entry.lastModified, Link: entry.link,
		Body: entry.body, Immutable: entry.immutable,
	})
	if err != nil || int64(len(data)) > c.limit {
		return
	}
	if os.MkdirAll(c.dir, 0o700) != nil {
		return
	}
	file, err := os.CreateTemp(c.dir, ".entry-*")
	if err != nil {
		return
	}
	defer func() { _ = os.Remove(file.Name()) }()
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil || os.Rename(file.Name(), c.path(key)) != nil {
		return
	}
	c.evict()
}

func (c diskCache) evict() {
	files, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	var total int64
	var entries []os.FileInfo
	for _, file := range files {
		temp := strings.HasPrefix(file.Name(), ".entry-")
		response := strings.HasPrefix(file.Name(), "response-") && strings.HasSuffix(file.Name(), ".json")
		if !temp && !response {
			continue
		}
		info, err := file.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		// Keep other processes' in-flight writes alone and reclaim
		// temporaries abandoned by a process that stopped mid-write.
		if temp && time.Since(info.ModTime()) > 10*time.Minute && os.Remove(filepath.Join(c.dir, info.Name())) == nil {
			continue
		}
		total += info.Size()
		if response {
			entries = append(entries, info)
		}
	}
	if total <= c.limit {
		return
	}
	slices.SortFunc(entries, func(a, b os.FileInfo) int {
		if order := a.ModTime().Compare(b.ModTime()); order != 0 {
			return order
		}
		return cmp.Compare(a.Name(), b.Name())
	})
	for _, entry := range entries {
		if total <= c.limit {
			return
		}
		err := os.Remove(filepath.Join(c.dir, entry.Name()))
		if err == nil || os.IsNotExist(err) {
			total -= entry.Size()
		}
	}
}
