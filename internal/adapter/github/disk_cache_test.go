package github

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDiskCacheOldestFirstAndCredentialScope(t *testing.T) {
	dir := t.TempDir()
	cache := newDiskCache(dir, "credential-a", 1200)
	entry := cacheEntry{etag: `"cached"`, body: bytes.Repeat([]byte("x"), 650)}
	cache.store("oldest", entry)
	if got, ok := cache.load("oldest"); !ok || !bytes.Equal(got.body, entry.body) {
		t.Fatalf("first entry = %+v, %v", got, ok)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(cache.path("oldest"), past, past); err != nil {
		t.Fatal(err)
	}
	cache.store("latest", entry)

	fresh := newDiskCache(dir, "credential-a", 1200)
	if _, ok := fresh.load("oldest"); ok {
		t.Fatal("oldest response stayed in the cache past its disk budget")
	}
	if got, ok := fresh.load("latest"); !ok || got.etag != entry.etag {
		t.Fatalf("latest entry = %+v, %v", got, ok)
	}
	other := newDiskCache(dir, "credential-b", 1200)
	if _, ok := other.load("latest"); ok {
		t.Fatal("second credential scope read the first credential's response")
	}
}

func TestDiskCacheDisabledSkipsDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "disk-off")
	cache := newDiskCache(path, "credential", 0)
	cache.store("run", cacheEntry{etag: `"cached"`, body: []byte("data")})
	if _, ok := cache.load("run"); ok {
		t.Fatal("disabled cache returned a response")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("disabled cache touched its configured directory: %v", err)
	}
}
