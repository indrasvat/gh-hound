package help

import (
	"strings"
	"testing"

	"github.com/indrasvat/gh-hound/internal/tui/keys"
)

func TestHelpUsesActiveKeymapAndLegend(t *testing.T) {
	view := View(keys.Keymap{}, keys.ScreenRunsList, 80)
	for _, want := range []string{"help · gh hound", "Navigate", "Actions", "View", "⏎ open", "r ↻ rerun", "Legend", "✔ success", "✗ failure"} {
		if !strings.Contains(view, want) {
			t.Fatalf("help view missing %q\n%s", want, view)
		}
	}
}

func TestHelpWrapsLongSectionsInsteadOfTruncating(t *testing.T) {
	// The detail screen's View section overflows 60 cols; every entry
	// must survive on some line, none truncated into an ellipsis.
	view := View(keys.Keymap{}, keys.ScreenDetail, 60)
	for _, want := range []string{"a artifacts", "d download artifact", "o open artifact folder / browser", "y copy artifact path / run URL"} {
		if !strings.Contains(view, want) {
			t.Fatalf("help view lost %q after wrapping\n%s", want, view)
		}
	}
	for line := range strings.SplitSeq(view, "\n") {
		if len([]rune(line)) > 60 {
			t.Fatalf("help line overflows width: %q", line)
		}
	}
}

func TestHelpOmitsEmptyActionsSection(t *testing.T) {
	// The scent check binds no rerun/cancel/dispatch keys: the help
	// overlay must not render an "Actions" heading over a blank line.
	view := View(keys.Keymap{}, keys.ScreenFlakes, 80)
	if strings.Contains(view, "Actions") {
		t.Fatalf("action-less screen rendered an empty Actions section:\n%s", view)
	}
	// The sections it DOES have still render.
	for _, want := range []string{"Navigate", "Legend"} {
		if !strings.Contains(view, want) {
			t.Fatalf("help view missing %q:\n%s", want, view)
		}
	}
	// No stray blank section lines (heading immediately followed by a
	// blank then another heading).
	for line := range strings.SplitSeq(view, "\n") {
		if strings.TrimSpace(line) == "" {
			t.Fatalf("help view has a blank line — empty section leaked:\n%s", view)
		}
	}
}

// Footers drop some labels for room (runs: "j/k", "?"); help has the
// room and must never show a bare key.
func TestHelpLabelsEveryKey(t *testing.T) {
	view := View(keys.Keymap{}, keys.ScreenRunsList, 100)
	if strings.Contains(view, "j/k  ·") || !strings.Contains(view, "j/k move") || !strings.Contains(view, "? help") {
		t.Fatalf("help shows a bare key:\n%s", view)
	}
}

func TestHelpGroupsForceCancelWithTheActions(t *testing.T) {
	view := View(keys.Keymap{}, keys.ScreenRunsList, 200)
	actions := strings.Index(view, "Actions")
	viewHeading := strings.Index(view, "\nView")
	force := strings.Index(view, "X force cancel")
	if actions < 0 || force < actions || force > viewHeading {
		t.Fatalf("X force cancel is not under Actions:\n%s", view)
	}
}
