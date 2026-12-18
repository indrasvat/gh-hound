package config

import (
	"os"
	"path/filepath"
	"runtime"
)

// CacheDir follows gh's cache-directory precedence using a gh-hound subdirectory.
// An explicit HOUND_CACHE_DIR names the directory itself.
func CacheDir(lookup func(string) (string, bool)) string {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	return cacheDir(runtime.GOOS, lookup)
}

func cacheDir(goos string, lookup func(string) (string, bool)) string {
	if override, _ := lookup("HOUND_CACHE_DIR"); override != "" {
		return filepath.Clean(override)
	}
	if xdg, _ := lookup("XDG_CACHE_HOME"); xdg != "" {
		return filepath.Join(xdg, "gh-hound")
	}
	homeKey := "HOME"
	if goos == "windows" {
		if local, _ := lookup("LocalAppData"); local != "" {
			return filepath.Join(local, "gh-hound")
		}
		homeKey = "USERPROFILE"
	}
	if home, _ := lookup(homeKey); home != "" {
		return filepath.Join(home, ".cache", "gh-hound")
	}
	return ""
}
