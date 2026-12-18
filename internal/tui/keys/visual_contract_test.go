package keys

import (
	"os"
	"strings"
	"testing"
)

func TestScreenFootersMatchVisualContract(t *testing.T) {
	contract := readVisualContract(t, "../../../docs/visual-contract.md")
	expected := map[Screen]string{
		ScreenWelcome:        "⏎ continue · ? help · q quit",
		ScreenAllGreen:       "j/k move · s scope · ⏎ open · w watch · D dispatch · / filter · ? help",
		ScreenRunsList:       "j/k · s scope · ⏎ open · r ↻ rerun · x ✗ cancel · l log · w watch · f status · / filter · ?",
		ScreenRunsFilter:     "⏎ apply · ⎋ cancel · ctrl+u clear",
		ScreenDetail:         "⏎ expand · w watch · r ↻ rerun job · R rerun failed · x ✗ cancel · ⎋ back · ?",
		ScreenDetailNeverRan: "o browser · y copy URL · ⎋ back · ?",
		ScreenFailure:        "R rerun failed · r rerun job · l full log · o browser · y copy excerpt · t timestamps",
		ScreenWatch:          "x ✗ cancel · f follow · d debug · ⎋ detach",
		ScreenWatchPending:   "⎋ back",
		ScreenWatchDone:      "t timestamps · f follow · d debug · ⎋ detach",
		ScreenWatchBoard:     "j/k move · ⏎ drill in · f follow worst · x ✗ cancel · ⎋ back",
		ScreenLog:            "j/k scroll · g/G ends · / search · t time · n/N match · z/Z fold · c compact · ]/[ repeats · w wrap · ⎋ back",
		ScreenLogSearch:      "type to search · ⏎ find · ⎋ cancel",
		ScreenDispatch:       "⏎ run · ⇥ next · ⎋ cancel",
		ScreenFlakes:         "j/k move · ⏎ open run · ⎋ back",
		ScreenDiff:           "j/k move · ⏎ first bad · o compare · ⎋ back",
		ScreenPalette:        "workflows · watch · diff · theme",
		ScreenCaches:         "j/k move · s sort · / filter · d dig up · D dig up key · ⎋ back · ?",
		ScreenQueue:          "j/k move · ⏎ open run · y copy JSON · ⎋ back · ?",
		ScreenWorkflows:      "j/k move · e wake/muzzle · o browser · ⎋ back",
		ScreenHelp:           ": palette · ? close · ⎋ close",
		ScreenToasts:         "⎋ dismiss · g dismiss all · r retry · ? help",
		ScreenStartup:        "ctrl+c quit",
		ScreenCachesFilter:   "type to filter · ⏎ apply · ⎋ clear",
	}

	for screen, want := range expected {
		if got := FooterForScreen(screen); got != want {
			t.Fatalf("%s footer = %q, want %q", screen, got, want)
		}
		row := "| " + string(screen) + " | " + want + " |"
		if !strings.Contains(contract, row) {
			t.Fatalf("visual contract missing footer row %q", row)
		}
	}
}

func readVisualContract(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read visual contract: %v", err)
	}
	return string(data)
}
