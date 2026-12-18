package main

import (
	"os"
	"path/filepath"
)

// The config and optional HTTP trace do not record interactive launches.
// Claim the welcome marker atomically so concurrent launches show the label once.
func claimFirstWelcome(runtime commandRuntime) bool {
	lookup := runtime.Env
	if lookup == nil {
		lookup = os.LookupEnv
	}
	stateHome := runtime.StateHome
	if stateHome == "" {
		stateHome, _ = lookup("XDG_STATE_HOME")
		if !filepath.IsAbs(stateHome) {
			home, _ := lookup("HOME")
			if home == "" {
				return false
			}
			stateHome = filepath.Join(home, ".local", "state")
		}
	}
	dir := filepath.Join(stateHome, "gh-hound")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}
	marker, err := os.OpenFile(filepath.Join(dir, "welcome-seen"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false
	}
	return marker.Close() == nil
}
