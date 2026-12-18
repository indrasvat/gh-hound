package config

import (
	"path/filepath"
	"testing"
)

func TestCacheDirPrecedence(t *testing.T) {
	for _, tt := range []struct {
		name string
		os   string
		env  map[string]string
		want string
	}{
		{"linux default", "linux", map[string]string{"HOME": "home"}, filepath.Join("home", ".cache", "gh-hound")},
		{"macos default", "darwin", map[string]string{"HOME": "home"}, filepath.Join("home", ".cache", "gh-hound")},
		{"windows default", "windows", map[string]string{"LocalAppData": "local", "USERPROFILE": "home"}, filepath.Join("local", "gh-hound")},
		{"windows home fallback", "windows", map[string]string{"USERPROFILE": "home"}, filepath.Join("home", ".cache", "gh-hound")},
		{"xdg on macos", "darwin", map[string]string{"XDG_CACHE_HOME": "xdg", "HOME": "home"}, filepath.Join("xdg", "gh-hound")},
		{"xdg on linux", "linux", map[string]string{"XDG_CACHE_HOME": "xdg", "HOME": "home"}, filepath.Join("xdg", "gh-hound")},
		{"xdg on windows", "windows", map[string]string{"XDG_CACHE_HOME": "xdg", "LocalAppData": "local"}, filepath.Join("xdg", "gh-hound")},
		{"override", "windows", map[string]string{"HOUND_CACHE_DIR": "custom", "XDG_CACHE_HOME": "xdg", "LocalAppData": "local"}, "custom"},
		{"no cache home", "linux", nil, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := cacheDir(tt.os, func(key string) (string, bool) {
				value, ok := tt.env[key]
				return value, ok
			})
			if got != tt.want {
				t.Fatalf("cache dir = %q, want %q", got, tt.want)
			}
		})
	}
}
