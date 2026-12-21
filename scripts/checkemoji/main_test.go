package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckGoSource(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "probe.go")

	var output bytes.Buffer
	found, err := check(root, &output)
	if found || err != nil {
		t.Fatalf("empty tree: found=%v, err=%v", found, err)
	}

	if err := os.WriteFile(path, []byte("package probe\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	found, err = check(root, &output)
	if !found || err != nil {
		t.Fatalf("plain source: found=%v, err=%v", found, err)
	}

	if err := os.WriteFile(path, []byte("package probe\n// \ufe0f\n// \U0001f600\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	found, err = check(root, &output)
	if !found || err == nil {
		t.Fatalf("emoji source: found=%v, err=%v", found, err)
	}
	for _, want := range []string{":2: emoji variation selector U+FE0F", ":3: astral-plane codepoint U+1F600"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("missing %q in %q", want, output.String())
		}
	}
}
