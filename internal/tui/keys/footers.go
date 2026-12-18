package keys

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

type Screen string

const (
	ScreenWelcome      Screen = "welcome"
	ScreenAllGreen     Screen = "all_green"
	ScreenRunsList     Screen = "runs_list"
	ScreenRunsFilter   Screen = "runs_filter"
	ScreenDetail       Screen = "detail"
	ScreenFailure      Screen = "failure"
	ScreenWatch        Screen = "watch"
	ScreenWatchPending Screen = "watch_pending"
	ScreenWatchDone    Screen = "watch_done"
	ScreenWatchBoard   Screen = "watch_board"
	ScreenLog          Screen = "log"
	ScreenLogSearch    Screen = "log_search"
	ScreenDispatch     Screen = "dispatch"
	ScreenDiff         Screen = "diff"
	ScreenFlakes       Screen = "flakes"
	ScreenCaches       Screen = "caches"
	ScreenCachesFilter Screen = "caches_filter"
	ScreenQueue        Screen = "queue"
	ScreenWorkflows    Screen = "workflows"
	ScreenPalette      Screen = "palette"
	ScreenHelp         Screen = "help"
	ScreenToasts       Screen = "toasts"
	ScreenStartup      Screen = "startup"
	// ScreenApprovals has no footer table: it is the approvals overlay's
	// key context, for keybinding checks.
	ScreenApprovals Screen = "approvals"
	// ScreenDetailNeverRan is a run in which no job ran: rerun, cancel
	// and log keys cannot help it.
	ScreenDetailNeverRan Screen = "detail_never_ran"
)

var footerByScreen = map[Screen][]Binding{
	ScreenWelcome: {
		{Key: "enter", Display: "⏎", Action: "continue", Help: "continue", ShowInFooter: true},
		{Key: "?", Action: "help", Help: "help", ShowInFooter: true},
		{Key: "q", Action: "quit", Help: "quit", ShowInFooter: true},
	},
	ScreenAllGreen: {
		{Key: "j/k", Action: "move", Help: "move", ShowInFooter: true},
		{Key: "s", Action: "scope", Help: "scope", ShowInFooter: true},
		{Key: "enter", Display: "⏎", Action: "open", Help: "open", ShowInFooter: true},
		{Key: "w", Action: "watch", Help: "watch", ShowInFooter: true},
		{Key: "D", Action: "dispatch", Help: "dispatch", ShowInFooter: true},
		{Key: "p", Action: "pace_toggle", Help: "pace (ETA, slow marks)", ShowInFooter: false},
		{Key: "/", Action: "filter", Help: "filter", ShowInFooter: true},
		{Key: "?", Action: "help", Help: "help", ShowInFooter: true},
	},
	// At 80 columns s scope drops first (the
	// notices that need it say "s scope" themselves); / filter and ?
	// never drop.
	ScreenRunsList: {
		{Key: "j/k", Action: "move", Help: "", ShowInFooter: true, Keep: 3},
		{Key: "s", Action: "scope", Help: "scope", ShowInFooter: true, Keep: 1},
		{Key: "enter", Display: "⏎", Action: "open", Help: "open", ShowInFooter: true, Keep: 4},
		{Key: "r", Display: "r ↻", Action: "rerun", Help: "rerun", ShowInFooter: true, Keep: 3},
		{Key: "x", Display: "x ✗", Action: "cancel", Help: "cancel", ShowInFooter: true, Keep: 3},
		{Key: "R", Action: "rerun_failed", Help: "rerun failed", ShowInFooter: false},
		{Key: "X", Action: "force_cancel", Help: "force cancel", ShowInFooter: false},
		{Key: "l", Action: "logs", Help: "log", ShowInFooter: true, Keep: 2},
		{Key: "w", Action: "watch", Help: "watch", ShowInFooter: true, Keep: 2},
		{Key: "f", Action: "status_cycle", Help: "status", ShowInFooter: true, Keep: 2},
		// The summary line advertises A contextually when a gated run
		// is on screen; the static footer stays truthful for lists
		// without waiting runs (artifacts precedent on detail).
		{Key: "A", Action: "approvals", Help: "approve gate or held run", ShowInFooter: false},
		{Key: "p", Action: "pace_toggle", Help: "pace (ETA, slow marks)", ShowInFooter: false},
		{Key: "/", Action: "filter", Help: "filter", ShowInFooter: true, Keep: KeepAlways},
		{Key: "?", Action: "help", Help: "", ShowInFooter: true, Keep: KeepAlways},
	},
	// While the / input is open every printable key types; only these
	// edit keys act.
	ScreenRunsFilter: {
		{Key: "enter", Display: "⏎", Action: "apply", Help: "apply", ShowInFooter: true},
		{Key: "esc", Display: "⎋", Action: "cancel", Help: "cancel", ShowInFooter: true},
		{Key: "ctrl+u", Action: "clear", Help: "clear", ShowInFooter: true},
	},
	ScreenDetail: {
		{Key: "enter", Display: "⏎", Action: "expand", Help: "expand", ShowInFooter: true},
		{Key: "w", Action: "watch", Help: "watch", ShowInFooter: true},
		{Key: "r", Display: "r ↻", Action: "rerun_job", Help: "rerun job", ShowInFooter: true},
		{Key: "R", Action: "rerun_failed", Help: "rerun failed", ShowInFooter: true},
		{Key: "x", Display: "x ✗", Action: "cancel", Help: "cancel", ShowInFooter: true},
		{Key: "X", Action: "force_cancel", Help: "force cancel", ShowInFooter: false},
		{Key: "A", Action: "approve", Help: "review the gate or approve a held run", ShowInFooter: false},
		// In-pane hint line advertises these contextually; the static
		// footer stays truthful for runs without artifacts.
		{Key: "a", Action: "artifacts", Help: "artifacts (when present)", ShowInFooter: false},
		{Key: "d", Action: "download", Help: "download artifact", ShowInFooter: false},
		{Key: "o", Action: "open_artifact_dir", Help: "open artifact folder / browser", ShowInFooter: false},
		{Key: "y", Action: "copy_artifact_path", Help: "copy artifact path / run URL", ShowInFooter: false},
		{Key: "p", Action: "pace_toggle", Help: "pace (slow jobs and steps)", ShowInFooter: false},
		{Key: "esc", Display: "⎋", Action: "back", Help: "back", ShowInFooter: true},
		{Key: "?", Action: "help", Help: "", ShowInFooter: true},
	},
	ScreenDetailNeverRan: {
		{Key: "A", Action: "approve", Help: "approve (held fork run only)", ShowInFooter: false},
		{Key: "o", Action: "open_artifact_dir", Help: "browser", ShowInFooter: true},
		{Key: "y", Action: "copy_artifact_path", Help: "copy URL", ShowInFooter: true},
		{Key: "esc", Display: "⎋", Action: "back", Help: "back", ShowInFooter: true},
		{Key: "?", Action: "help", Help: "", ShowInFooter: true},
	},
	ScreenFailure: {
		{Key: "R", Action: "rerun_failed", Help: "rerun failed", ShowInFooter: true, Keep: 3},
		{Key: "r", Action: "rerun_job", Help: "rerun job", ShowInFooter: true, Keep: 2},
		{Key: "l", Action: "full_log", Help: "full log", ShowInFooter: true, Keep: KeepAlways},
		{Key: "o", Action: "browser", Help: "browser", ShowInFooter: true, Keep: 1},
		{Key: "y", Action: "copy_excerpt", Help: "copy excerpt", ShowInFooter: true, Keep: 2},
		{Key: "t", Action: "timestamps", Help: "timestamps", ShowInFooter: true, Keep: KeepAlways},
		// The in-pane hint advertises these contextually once the
		// flake panel lands; the static footer stays truthful for
		// failures without a scent (artifacts precedent on detail).
		{Key: "tab", Display: "⇥", Action: "flake_panel", Help: "flake panel (when scented)", ShowInFooter: false},
		{Key: "j/k", Action: "scroll", Help: "scroll excerpt / evidence", ShowInFooter: false},
	},
	ScreenWatch: {
		{Key: "x", Display: "x ✗", Action: "cancel", Help: "cancel", ShowInFooter: true},
		{Key: "f", Action: "follow", Help: "follow", ShowInFooter: true},
		{Key: "d", Action: "debug", Help: "debug", ShowInFooter: true},
		{Key: "p", Action: "pace_toggle", Help: "pace (ETA, slow marks)", ShowInFooter: false},
		{Key: "esc", Display: "⎋", Action: "detach", Help: "detach", ShowInFooter: true},
	},
	// The run has finished: nothing to cancel.
	ScreenWatchDone: {
		{Key: "t", Action: "timestamps", Help: "timestamps", ShowInFooter: true},
		{Key: "f", Action: "follow", Help: "follow", ShowInFooter: true},
		{Key: "d", Action: "debug", Help: "debug", ShowInFooter: true},
		{Key: "p", Action: "pace_toggle", Help: "pace (ETA, slow marks)", ShowInFooter: false},
		{Key: "esc", Display: "⎋", Action: "detach", Help: "detach", ShowInFooter: true},
	},
	// No run on screen yet: the watch is loading or failed to open.
	ScreenWatchPending: {
		{Key: "esc", Display: "⎋", Action: "back", Help: "back", ShowInFooter: true},
	},
	ScreenWatchBoard: {
		{Key: "j/k", Action: "move", Help: "move", ShowInFooter: true},
		{Key: "enter", Display: "⏎", Action: "open", Help: "drill in", ShowInFooter: true},
		{Key: "f", Action: "follow_worst", Help: "follow worst", ShowInFooter: true},
		{Key: "x", Display: "x ✗", Action: "cancel", Help: "cancel", ShowInFooter: true},
		{Key: "p", Action: "pace_toggle", Help: "pace (ETA, slow marks)", ShowInFooter: false},
		{Key: "esc", Display: "⎋", Action: "back", Help: "back", ShowInFooter: true},
	},
	ScreenLog: {
		{Key: "j/k", Action: "scroll", Help: "scroll", ShowInFooter: true, Keep: 4},
		{Key: "g/G", Action: "top_bottom", Help: "ends", ShowInFooter: true, Keep: 1},
		{Key: "/", Action: "search", Help: "search", ShowInFooter: true, Keep: 4},
		{Key: "t", Action: "time_jump", Help: "time", ShowInFooter: true, Keep: 2},
		{Key: "n/N", Action: "match", Help: "match", ShowInFooter: true, Keep: 2},
		{Key: "z/Z", Action: "fold", Help: "fold", ShowInFooter: true, Keep: 3},
		{Key: "c", Action: "compact", Help: "compact", ShowInFooter: true, Keep: 4},
		{Key: "]/[", Action: "repeat_jump", Help: "repeats", ShowInFooter: true, Keep: 1},
		{Key: "w", Action: "wrap", Help: "wrap", ShowInFooter: true, Keep: 1},
		{Key: "esc", Display: "⎋", Action: "back", Help: "back", ShowInFooter: true, Keep: KeepAlways},
	},
	// While the / input is open every printable key types.
	ScreenLogSearch: {
		{Key: "type", Action: "type", Help: "to search", ShowInFooter: true},
		{Key: "enter", Display: "⏎", Action: "find", Help: "find", ShowInFooter: true},
		{Key: "esc", Display: "⎋", Action: "cancel", Help: "cancel", ShowInFooter: true},
	},
	ScreenCachesFilter: {
		{Key: "type", Action: "type", Help: "to filter", ShowInFooter: true},
		{Key: "enter", Display: "⏎", Action: "apply", Help: "apply", ShowInFooter: true},
		{Key: "esc", Display: "⎋", Action: "clear", Help: "clear", ShowInFooter: true},
	},
	ScreenDispatch: {
		{Key: "enter", Display: "⏎", Action: "run", Help: "run", ShowInFooter: true},
		{Key: "tab", Display: "⇥", Action: "next", Help: "next", ShowInFooter: true},
		{Key: "esc", Display: "⎋", Action: "cancel", Help: "cancel", ShowInFooter: true},
	},
	ScreenDiff: {
		{Key: "j/k", Action: "move", Help: "move", ShowInFooter: true},
		{Key: "enter", Display: "⏎", Action: "first_bad", Help: "first bad", ShowInFooter: true},
		{Key: "o", Action: "compare", Help: "compare", ShowInFooter: true},
		{Key: "esc", Display: "⎋", Action: "back", Help: "back", ShowInFooter: true},
	},
	ScreenFlakes: {
		{Key: "j/k", Action: "move", Help: "move", ShowInFooter: true},
		{Key: "enter", Display: "⏎", Action: "open_run", Help: "open run", ShowInFooter: true},
		{Key: "esc", Display: "⎋", Action: "back", Help: "back", ShowInFooter: true},
	},
	ScreenCaches: {
		{Key: "j/k", Action: "move", Help: "move", ShowInFooter: true},
		{Key: "s", Action: "sort", Help: "sort", ShowInFooter: true},
		{Key: "/", Action: "filter", Help: "filter", ShowInFooter: true},
		{Key: "d", Action: "dig_up", Help: "dig up", ShowInFooter: true},
		{Key: "D", Action: "dig_up_key", Help: "dig up key", ShowInFooter: true},
		{Key: "esc", Display: "⎋", Action: "back", Help: "back", ShowInFooter: true},
		{Key: "?", Action: "help", Help: "", ShowInFooter: true},
	},
	ScreenQueue: {
		{Key: "j/k", Action: "move", Help: "move", ShowInFooter: true},
		{Key: "enter", Display: "⏎", Action: "open_run", Help: "open run", ShowInFooter: true},
		{Key: "y", Action: "copy_json", Help: "copy JSON", ShowInFooter: true},
		{Key: "esc", Display: "⎋", Action: "back", Help: "back", ShowInFooter: true},
		{Key: "?", Action: "help", Help: "", ShowInFooter: true},
	},
	ScreenWorkflows: {
		{Key: "j/k", Action: "move", Help: "move", ShowInFooter: true},
		{Key: "e", Action: "toggle", Help: "wake/muzzle", ShowInFooter: true},
		{Key: "o", Action: "browser", Help: "browser", ShowInFooter: true},
		{Key: "esc", Display: "⎋", Action: "back", Help: "back", ShowInFooter: true},
	},
	ScreenPalette: {
		{Key: "workflows", Action: "workflows", Help: "", ShowInFooter: true},
		{Key: "watch", Action: "watch", Help: "", ShowInFooter: true},
		{Key: "diff", Action: "diff", Help: "", ShowInFooter: true},
		{Key: "theme", Action: "theme", Help: "", ShowInFooter: true},
	},
	ScreenHelp: {
		{Key: ":", Action: "palette", Help: "palette", ShowInFooter: true},
		{Key: "?", Action: "help", Help: "close", ShowInFooter: true},
		{Key: "esc", Display: "⎋", Action: "close", Help: "close", ShowInFooter: true},
	},
	ScreenToasts: {
		{Key: "esc", Display: "⎋", Action: "dismiss", Help: "dismiss", ShowInFooter: true},
		{Key: "g", Action: "dismiss_all", Help: "dismiss all", ShowInFooter: true},
		{Key: "r", Action: "retry", Help: "retry", ShowInFooter: true},
		{Key: "?", Action: "help", Help: "help", ShowInFooter: true},
	},
	ScreenStartup: {
		{Key: "ctrl+c", Action: "quit", Help: "quit", ShowInFooter: true},
	},
}

// RunsFilterSyntax is the / grammar the runs help teaches; the in-list
// hint row shows concrete examples. Kept to three lines at 80x24 so
// the help overlay still fits with its legend.
func (k Keymap) RunsFilterSyntax() []string {
	return []string{
		"actor:@me", "actor:<login>", "status:", "branch:", "event:", "sha:",
		"other text searches loaded rows",
		k.KeyFor("status_cycle") + " · s keep the rest",
		": My runs / All actors",
	}
}

func FooterForScreen(screen Screen) string {
	return Keymap{}.Footer(screen)
}

func (k Keymap) Footer(screen Screen) string {
	return footerString(k.apply(footerByScreen[screen]))
}

// ToastFooter is the toast layer's footer; retry shows only when a toast
// offers one.
func (k Keymap) ToastFooter(retry bool) string {
	var shown []Binding
	for _, b := range k.apply(footerByScreen[ScreenToasts]) {
		if b.ShowInFooter && (retry || b.Action != "retry") {
			shown = append(shown, b)
		}
	}
	return footerString(shown)
}

func FooterForScreenWidth(screen Screen, width int) string {
	return Keymap{}.FooterWidth(screen, width)
}

// FooterWidth drops the lowest-Keep hints (rightmost first) until the
// footer fits width; screens without Keep values are returned whole.
func (k Keymap) FooterWidth(screen Screen, width int) string {
	var shown []Binding
	prioritized := false
	for _, b := range k.apply(footerByScreen[screen]) {
		if b.ShowInFooter {
			shown = append(shown, b)
			prioritized = prioritized || b.Keep > 0
		}
	}
	footer := footerString(shown)
	for prioritized && ansi.StringWidth(footer) > width {
		drop := -1
		for i, b := range shown {
			if b.Keep < KeepAlways && (drop < 0 || b.Keep <= shown[drop].Keep) {
				drop = i
			}
		}
		if drop < 0 {
			break
		}
		shown = append(shown[:drop], shown[drop+1:]...)
		footer = footerString(shown)
	}
	return footer
}

func (k Keymap) Layer(screen Screen) Layer {
	return Layer{Name: string(screen), Bindings: k.apply(footerByScreen[screen])}
}

func footerString(bindings []Binding) string {
	items := ShortHelp(Layer{Bindings: bindings})
	var out strings.Builder
	for i, item := range items {
		if i > 0 {
			out.WriteString(" · ")
		}
		out.WriteString(item)
	}
	return out.String()
}
