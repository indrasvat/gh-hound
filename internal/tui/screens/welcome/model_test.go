package welcome

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/indrasvat/gh-hound/internal/tui/banner"
)

func TestViewMatchesWelcomeMockContent(t *testing.T) {
	view := ansi.Strip(View(Model{Build: banner.BuildInfo{Version: "v0.1.0"}}))
	for _, want := range []string{
		"Hunt down your GitHub Actions CI",
		"WATCH",
		"DIAGNOSE",
		"RERUN",
		"⏎ Press Enter to continue",
		"v0.1.0 · github.com/indrasvat/gh-hound",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("welcome view missing %q\n%s", want, view)
		}
	}
}

func TestLogoRowsShareColumnAtEveryWelcomeWidth(t *testing.T) {
	logo := strings.Split(strings.TrimRight(ansi.Strip(banner.RenderMark()), "\n"), "\n")
	for width := 80; width <= 140; width++ {
		view := strings.Split(ansi.Strip(View(Model{}, width)), "\n")
		start := len(view[0]) - len(strings.TrimLeft(view[0], " "))
		for row, line := range logo {
			want := strings.Repeat(" ", start) + strings.TrimRight(line, " ")
			if got := strings.TrimRight(view[row], " "); got != want {
				t.Errorf("width %d row %d starts at column %d, want %d",
					width, row+1, len(got)-len(strings.TrimLeft(got, " ")), start)
				break
			}
		}
	}
}
