package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

func main() {
	found := false
	bad := false
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && entry.Name() == ".git" {
			return filepath.SkipDir
		}
		if entry.IsDir() || filepath.Ext(path) != ".go" {
			return nil
		}
		found = true
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !utf8.Valid(content) {
			return fmt.Errorf("%s: invalid UTF-8", path)
		}
		for i, line := range strings.Split(string(content), "\n") {
			for _, r := range line {
				switch {
				case r == '\ufe0f':
					fmt.Fprintf(os.Stderr, "%s:%d: emoji variation selector U+FE0F\n", path, i+1)
					bad = true
				case r > 0xffff:
					fmt.Fprintf(os.Stderr, "%s:%d: astral-plane codepoint U+%X %c\n", path, i+1, r, r)
					bad = true
				}
			}
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if bad {
		os.Exit(1)
	}
	if found {
		fmt.Println("emoji check passed")
	}
}
