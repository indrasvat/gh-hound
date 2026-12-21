package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

func main() {
	found, err := check(".", os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if found {
		fmt.Println("emoji check passed")
	}
}

func check(root string, diagnostics io.Writer) (bool, error) {
	found := false
	bad := false
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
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
				var detail string
				switch {
				case r == '\ufe0f':
					detail = "emoji variation selector U+FE0F"
				case r > 0xffff:
					detail = fmt.Sprintf("astral-plane codepoint U+%X %c", r, r)
				default:
					continue
				}
				if _, err := fmt.Fprintf(diagnostics, "%s:%d: %s\n", path, i+1, detail); err != nil {
					return err
				}
				bad = true
			}
		}
		return nil
	})
	if err != nil {
		return found, err
	}
	if bad {
		return found, errors.New("emoji check failed")
	}
	return found, nil
}
