package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/indrasvat/gh-hound/internal/model"
	"github.com/indrasvat/gh-hound/internal/tui"
	"github.com/indrasvat/gh-hound/internal/usecase"
)

func TestHelpListsEnvVarsForFlags(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: &bytes.Buffer{},
		Env:    emptyEnv,
		IsTTY:  true,
	}, testBuildInfo())
	cmd.SetArgs([]string{"--help"})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("help exit = %d, err = %v", code, err)
	}
	for _, want := range []string{"HOUND_NO_TUI", "HOUND_FORMAT", "GH_REPO", "HOUND_REPO", "HOUND_LOG_LEVEL", "HOUND_TRACE_HTTP"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("help missing %q\n%s", want, out.String())
		}
	}
}

func TestDispatchRefRequiresLaunchBranch(t *testing.T) {
	ref, err := dispatchRef(usecase.LaunchContext{Branch: "release/v1"})
	if err != nil {
		t.Fatalf("dispatchRef returned error for launch branch: %v", err)
	}
	if ref != "release/v1" {
		t.Fatalf("dispatchRef = %q, want release/v1", ref)
	}

	_, err = dispatchRef(usecase.LaunchContext{Repo: "openclaw/openclaw"})
	if err == nil {
		t.Fatal("dispatchRef without a branch should fail instead of guessing a ref")
	}
	if !strings.Contains(err.Error(), "dispatch ref is unavailable") {
		t.Fatalf("dispatchRef error = %v", err)
	}
}

func TestWorkflowDispatchMetadataUsesGitHubPathOrID(t *testing.T) {
	pathWorkflow := model.Workflow{Name: "Release", Path: ".github/workflows/release.yml"}
	if got := workflowDisplayName(pathWorkflow); got != "Release" {
		t.Fatalf("workflowDisplayName(path) = %q", got)
	}
	if got := workflowIdentifier(pathWorkflow); got != ".github/workflows/release.yml" {
		t.Fatalf("workflowIdentifier(path) = %q", got)
	}

	idWorkflow := model.Workflow{ID: 123456}
	if got := workflowDisplayName(idWorkflow); got != "123456" {
		t.Fatalf("workflowDisplayName(id) = %q", got)
	}
	if got := workflowIdentifier(idWorkflow); got != "123456" {
		t.Fatalf("workflowIdentifier(id) = %q", got)
	}

	nameOnly := model.Workflow{Name: "Release"}
	if got := workflowIdentifier(nameOnly); got != "" {
		t.Fatalf("workflowIdentifier(name only) = %q, want empty so dispatch fails instead of guessing", got)
	}
}

func TestRunsNoTUIJSONUsesEnvOverrides(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: &bytes.Buffer{},
		Env: mapEnv(map[string]string{
			"HOUND_REPO":          "indrasvat/gh-ghent",
			"HOUND_BRANCH":        "fix/parser",
			"HOUND_STATUS":        "failure",
			"HOUND_NO_TUI":        "true",
			"HOUND_FORMAT":        "json",
			"HOUND_FAKE_SCENARIO": "failure",
		}),
		IsTTY: true,
	}, testBuildInfo())
	cmd.SetArgs([]string{})

	code, err := executeCommand(cmd)
	if err == nil {
		t.Fatalf("runs failure should return action-needed outcome")
	}
	if code != 1 {
		t.Fatalf("runs failure exit = %d, want 1", code)
	}
	var decoded map[string]any
	if jsonErr := json.Unmarshal(out.Bytes(), &decoded); jsonErr != nil {
		t.Fatalf("invalid JSON: %v\n%s", jsonErr, out.String())
	}
	if decoded["repo"] != "indrasvat/gh-ghent" || decoded["branch"] != "fix/parser" {
		t.Fatalf("env overrides not reflected: %#v", decoded)
	}
}

func TestPipeDetectionDefaultsToStructuredOutput(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: &bytes.Buffer{},
		Env:    emptyEnv,
		IsTTY:  false,
		GitHub: &cliGitHub{runs: []model.Run{cliRun(908, "CI", model.StatusCompleted, model.ConclusionSuccess)}},
		Repo: &cliRepo{context: usecase.RepositoryContext{
			Repo:   "indrasvat/gh-hound",
			Branch: "main",
		}},
	}, testBuildInfo())
	cmd.SetArgs([]string{})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("pipe root exit = %d, err = %v", code, err)
	}
	if !strings.HasPrefix(strings.TrimSpace(out.String()), "{") {
		t.Fatalf("pipe root did not render structured output:\n%s", out.String())
	}
}

func TestTTYRootLaunchesInteractiveTUI(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: io.Discard,
		Stdin:  strings.NewReader("\nq"),
		Env:    emptyEnv,
		IsTTY:  true,
		GitHub: &cliGitHub{runs: []model.Run{
			cliRun(901, "Release", model.StatusCompleted, model.ConclusionSuccess),
			cliRun(902, "CodeQL", model.StatusCompleted, model.ConclusionSuccess),
		}},
		Repo: &cliRepo{context: usecase.RepositoryContext{
			Repo:   "indrasvat/gh-hound",
			Branch: "main",
			Actor:  "indrasvat",
		}},
	}, testBuildInfo())
	cmd.SetArgs([]string{})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("tty root code=%d err=%v out=%s", code, err, out.String())
	}
	got := out.String()
	if strings.Contains(got, "TUI scaffold is ready") {
		t.Fatalf("tty root printed scaffold placeholder:\n%s", got)
	}
	for _, want := range []string{"\x1b[?25l", "\x1b[?25h", "██╗  ██╗ ██████╗", "Hunt down your GitHub Actions CI", "⏎ continue · ? help · q quit", "Release"} {
		if !strings.Contains(got, want) {
			t.Fatalf("tty root missing %q\n%s", want, got)
		}
	}
}

func TestInteractiveTUIRefreshesWithoutKeypress(t *testing.T) {
	var out bytes.Buffer
	stdin, stdinWriter := io.Pipe()
	defer func() { _ = stdinWriter.Close() }()
	defer func() { _ = stdin.Close() }()
	// Budget covers async polling under -race instrumentation: a tick
	// starts the background poll, a later tick drains it (the synchronous
	// path applied inline; the async path needs the extra drain tick).
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	github := &cliGitHub{runBatches: [][]model.Run{
		{cliRun(910, "CI", model.StatusInProgress, model.ConclusionNone)},
		{cliRun(910, "CI", model.StatusCompleted, model.ConclusionSuccess)},
	}}

	err := runTUI(ctx, commandRuntime{
		Stdout: &out,
		Stderr: io.Discard,
		Stdin:  stdin,
		Env: mapEnv(map[string]string{
			"HOUND_WELCOME":     "false",
			"HOUND_POLL_MIN_MS": "20",
			"HOUND_POLL_MAX_MS": "20",
		}),
		IsTTY:  false,
		GitHub: github,
		Repo: &cliRepo{context: usecase.RepositoryContext{
			Repo:   "indrasvat/gh-hound",
			Branch: "feature/real",
			Actor:  "indrasvat",
		}},
	}, buildInfo{Version: "test"}, cliOptions{})
	if err == nil || !strings.Contains(err.Error(), "context deadline exceeded") {
		t.Fatalf("runTUI err = %v", err)
	}
	if github.filterCount() < 2 {
		t.Fatalf("ListRuns calls = %d, want initial load plus refresh", github.filterCount())
	}
	visible := ansi.Strip(out.String())
	if !strings.Contains(visible, "⠹") || !strings.Contains(visible, "✔") || !strings.Contains(visible, "live") {
		t.Fatalf("TUI did not repaint from running to success without keypress:\n%s", visible)
	}
}

func TestDefaultTUIAppDeepRoutesUseGitHubPortData(t *testing.T) {
	run := cliRun(777, "Real CI", model.StatusCompleted, model.ConclusionFailure)
	job := model.Job{
		ID:         444,
		RunID:      run.ID,
		Name:       "real build",
		Status:     model.StatusCompleted,
		Conclusion: model.ConclusionFailure,
		Steps: []model.Step{{
			Number:     3,
			Name:       "real integration test",
			Status:     model.StatusCompleted,
			Conclusion: model.ConclusionFailure,
		}},
	}
	github := &cliGitHub{
		runs:   []model.Run{run},
		jobs:   []model.Job{job},
		jobLog: "17:42:53Z real production log\n##[error]real failure from GitHub",
	}
	app, err := defaultTUIApp(context.Background(), commandRuntime{
		Env: mapEnv(map[string]string{
			"HOUND_WELCOME": "false",
		}),
		IsTTY:  true,
		GitHub: github,
		Repo: &cliRepo{context: usecase.RepositoryContext{
			Repo:   "openclaw/openclaw",
			Branch: "main",
			Actor:  "indrasvat",
		}},
	}, tui.BuildInfo{Version: "v0.1.0"}, cliOptions{})
	if err != nil {
		t.Fatalf("defaultTUIApp returned error: %v", err)
	}
	if github.listJobs == 0 {
		t.Fatal("initial detail did not load jobs through the GitHub port")
	}

	app, handled := app.Update(tui.KeyMsg{Key: "l"})
	if !handled || app.Route() != tui.RouteLog {
		t.Fatalf("l did not open live log route: handled=%v route=%s", handled, app.Route())
	}
	app, settled := app.SettleLoads(2 * time.Second)
	if !settled {
		t.Fatal("log load did not settle")
	}
	view := app.ViewSize(120, 32)
	if github.fetchJobLog != 1 {
		t.Fatalf("FetchJobLog calls = %d, want 1", github.fetchJobLog)
	}
	for _, want := range []string{"real production log", "real failure from GitHub"} {
		if !strings.Contains(view, want) {
			t.Fatalf("live log view missing %q\n%s", want, view)
		}
	}
	for _, banned := range []string{"TestLexIdent", "parser fix validation", "internal/parser/lexer.go"} {
		if strings.Contains(view, banned) {
			t.Fatalf("live TUI route rendered sample data %q\n%s", banned, view)
		}
	}
}

func TestDefaultTUIAppLoadsDispatchInputsFromWorkflowFile(t *testing.T) {
	github := &cliGitHub{
		runs: []model.Run{cliRun(778, "CI", model.StatusCompleted, model.ConclusionSuccess)},
		workflows: []model.Workflow{
			{ID: 1, Name: "CI", Path: ".github/workflows/ci.yml", State: "active"},
			{ID: 2, Name: "Release", Path: ".github/workflows/release.yml", State: "active"},
		},
		workflowFiles: map[string]string{
			".github/workflows/release.yml": "on:\n  workflow_dispatch:\n    inputs:\n      version:\n        required: true\n        type: string\n      channel:\n        type: choice\n        options: [stable, beta, nightly]\n",
		},
		workflowErrors: map[string]error{
			".github/workflows/ci.yml": usecase.APIError{Kind: usecase.APIErrorNotFound, Status: 404, Message: "Not Found"},
		},
	}
	app, err := defaultTUIApp(context.Background(), commandRuntime{
		Env:    mapEnv(map[string]string{"HOUND_WELCOME": "false"}),
		GitHub: github,
		Repo: &cliRepo{context: usecase.RepositoryContext{
			Repo:   "openclaw/openclaw",
			Branch: "release/v1",
			Actor:  "indrasvat",
		}},
	}, tui.BuildInfo{Version: "v0.1.0"}, cliOptions{})
	if err != nil {
		t.Fatalf("defaultTUIApp returned error: %v", err)
	}

	app, handled := app.Update(tui.KeyMsg{Key: "D"})
	if !handled {
		t.Fatal("D was not handled")
	}
	app, settled := app.SettleLoads(2 * time.Second)
	if !settled {
		t.Fatal("dispatch load did not settle")
	}
	if app.Route() != tui.RouteDispatch {
		t.Fatalf("D did not open dispatch: route=%s", app.Route())
	}
	view := ansi.Strip(app.ViewSize(120, 32))
	for _, want := range []string{"dispatch · Release", "version", "channel", "● stable  ○ beta  ○ nightly", "POST …/workflows/.github/workflows/release.yml/dispatches"} {
		if !strings.Contains(view, want) {
			t.Fatalf("dispatch view missing %q\n%s", want, view)
		}
	}
}

func TestExternalCommandSelection(t *testing.T) {
	name, args, err := browserCommand("darwin", "https://github.com/openclaw/openclaw/actions/runs/1")
	if err != nil || name != "open" || len(args) != 1 {
		t.Fatalf("darwin browser command = %s %#v %v", name, args, err)
	}
	name, args, err = browserCommand("linux", "https://github.com/openclaw/openclaw/actions/runs/1")
	if err != nil || name != "xdg-open" || len(args) != 1 {
		t.Fatalf("linux browser command = %s %#v %v", name, args, err)
	}
	if _, _, err = browserCommand("linux", " "); err == nil {
		t.Fatal("empty browser URL should fail")
	}
	name, args, err = clipboardCommand("darwin")
	if err != nil || name != "pbcopy" || len(args) != 0 {
		t.Fatalf("darwin clipboard command = %s %#v %v", name, args, err)
	}
	name, args, err = clipboardCommand("windows")
	if err != nil || name != "clip" || len(args) != 0 {
		t.Fatalf("windows clipboard command = %s %#v %v", name, args, err)
	}
}

func TestKeyNameDecodesANSIArrowsAndShiftTab(t *testing.T) {
	tests := map[string]string{
		"\x1b[A": "up",
		"\x1b[B": "down",
		"\x1b[C": "right",
		"\x1b[D": "left",
		"\x1b[Z": "shift+tab",
		"\x1b":   "esc",
		"\x04":   "ctrl+d",
		"\x15":   "ctrl+u",
		"\r":     "enter",
		"\x7f":   "backspace",
		" ":      "space",
	}
	for input, want := range tests {
		if got := keyName([]byte(input)); got != want {
			t.Fatalf("keyName(%q) = %q, want %q", input, got, want)
		}
	}
}

// TestSpaceByteTogglesApprovalsPickThroughRealDecoder drives the
// literal byte a terminal sends through the production key decoder
// into the app — guarding against handlers that match a symbolic key
// name the decoder never produces (the round-8 QA finding).
func TestSpaceByteTogglesApprovalsPickThroughRealDecoder(t *testing.T) {
	decoder := keyDecoder{}
	scratch := make([]byte, 8)
	spaceKey, err := decoder.Next(strings.NewReader(" "), scratch)
	if err != nil {
		t.Fatalf("decoder: %v", err)
	}

	waiting := model.Run{
		ID: 9001, RunNumber: 572, Name: "Deploy", Status: model.StatusWaiting,
		HeadBranch: "main", Event: "push",
	}
	github := &cliGitHub{
		runs: []model.Run{waiting},
		pendingList: []model.PendingDeployment{{
			EnvironmentID: 1, EnvironmentName: "production", CurrentUserCanApprove: true,
			Reviewers: []model.DeploymentReviewer{{Type: "User", Name: "indrasvat"}},
		}},
	}
	app, err := defaultTUIApp(context.Background(), commandRuntime{
		Env:    mapEnv(map[string]string{"HOUND_WELCOME": "false"}),
		IsTTY:  true,
		GitHub: github,
		Repo: &cliRepo{context: usecase.RepositoryContext{
			Repo: "indrasvat/gh-hound", Branch: "main", Actor: "indrasvat",
		}},
	}, tui.BuildInfo{Version: "v0.1.0"}, cliOptions{})
	if err != nil {
		t.Fatalf("defaultTUIApp: %v", err)
	}
	app, _ = app.Update(tui.KeyMsg{Key: "A"})
	app, settled := app.SettleLoads(2 * time.Second)
	if !settled {
		t.Fatal("approvals load did not settle")
	}

	before := ansi.Strip(app.ViewSize(120, 32))
	if !strings.Contains(before, "[x]") {
		t.Fatalf("overlay must open with production picked:\n%s", before)
	}
	app, handled := app.Update(tui.KeyMsg{Key: spaceKey})
	if !handled {
		t.Fatalf("decoded space key %q was not handled by the overlay", spaceKey)
	}
	after := ansi.Strip(app.ViewSize(120, 32))
	if !strings.Contains(after, "[ ]") || strings.Contains(after, "[x]") {
		t.Fatalf("decoded space key %q did not unpick production:\n%s", spaceKey, after)
	}
}

func TestKeyDecoderDoesNotDropBatchedInput(t *testing.T) {
	reader := strings.NewReader("j\x1b[Bq")
	decoder := keyDecoder{}
	scratch := make([]byte, 8)
	for _, want := range []string{"j", "down", "q"} {
		got, err := decoder.Next(reader, scratch)
		if err != nil {
			t.Fatalf("Next returned error: %v", err)
		}
		if got != want {
			t.Fatalf("Next = %q, want %q", got, want)
		}
	}
}

func TestInteractiveTUIRejectsFakeScenario(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: &bytes.Buffer{},
		Env: mapEnv(map[string]string{
			"HOUND_FAKE_SCENARIO": "failure",
		}),
		IsTTY: true,
		Repo:  &cliRepo{context: usecase.RepositoryContext{Repo: "openclaw/openclaw", Branch: "main"}},
	}, testBuildInfo())
	cmd.SetArgs([]string{})

	code, err := executeCommand(cmd)
	if err == nil {
		t.Fatal("interactive TUI accepted --fake-scenario")
	}
	if code == 0 {
		t.Fatalf("interactive fake exit = %d, want non-zero", code)
	}
	if !strings.Contains(err.Error(), "--fake-scenario is not available for the interactive TUI") {
		t.Fatalf("interactive fake error = %v", err)
	}
}

func TestScreenFixtureDoesNotEmitTrailingScrollLine(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: io.Discard,
		Env:    emptyEnv,
		IsTTY:  false,
	}, testBuildInfo())
	cmd.SetArgs([]string{"__screen", "--screen", "welcome", "--width", "80", "--height", "24"})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("__screen code=%d err=%v", code, err)
	}
	if strings.HasSuffix(out.String(), "\n") {
		t.Fatalf("__screen emitted trailing newline that can scroll exact-height captures")
	}
	if lines := strings.Count(out.String(), "\n") + 1; lines != 24 {
		t.Fatalf("__screen rendered %d lines, want 24", lines)
	}
}

func TestLaunchFlagsRouteRepoAllAndWatch(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: io.Discard,
		Env: mapEnv(map[string]string{
			"GH_REPO": "indrasvat/env-repo",
		}),
		IsTTY:  false,
		GitHub: &cliGitHub{runs: []model.Run{cliRun(909, "CI", model.StatusCompleted, model.ConclusionSuccess)}},
		Repo: &cliRepo{context: usecase.RepositoryContext{
			Repo:   "indrasvat/local",
			Branch: "main",
		}},
	}, testBuildInfo())
	cmd.SetArgs([]string{"--all", "--json"})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("root --all returned code=%d err=%v", code, err)
	}
	got := out.String()
	if !strings.Contains(got, `"repo": "indrasvat/env-repo"`) || strings.Contains(got, `"branch": "main"`) {
		t.Fatalf("root --all did not route repo-wide with GH_REPO:\n%s", got)
	}

	out.Reset()
	cmd = newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: io.Discard,
		Env:    emptyEnv,
		IsTTY:  false,
		GitHub: &cliGitHub{runs: []model.Run{cliRun(910, "CI", model.StatusInProgress, model.ConclusionNone)}},
		Repo: &cliRepo{context: usecase.RepositoryContext{
			Repo:   "indrasvat/local",
			Branch: "main",
		}},
	}, testBuildInfo())
	cmd.SetArgs([]string{"watch", "-R", "indrasvat/other", "--json"})
	code, err = executeCommand(cmd)
	if err == nil || code != 3 {
		t.Fatalf("watch returned code=%d err=%v", code, err)
	}
	got = out.String()
	if !strings.Contains(got, `"repo": "indrasvat/other"`) || !strings.Contains(got, `"status": "in_progress"`) {
		t.Fatalf("watch did not route to requested repo and pending run:\n%s", got)
	}
}

func TestNormalJSONPathUsesGitHubAdapter(t *testing.T) {
	var out bytes.Buffer
	github := &cliGitHub{runs: []model.Run{cliRun(777, "Release", model.StatusCompleted, model.ConclusionSuccess)}}
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: io.Discard,
		Env:    emptyEnv,
		IsTTY:  true,
		GitHub: github,
		Repo: &cliRepo{context: usecase.RepositoryContext{
			Repo:   "indrasvat/real-repo",
			Branch: "feature/real",
		}},
	}, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--json"})

	code, err := executeCommand(cmd)
	if code != 0 || err != nil {
		t.Fatalf("runs --json code=%d err=%v out=%s", code, err, out.String())
	}
	if len(github.filters) != 1 {
		t.Fatalf("ListRuns calls = %d, want 1", len(github.filters))
	}
	if got := github.filters[0]; got.Repo != "indrasvat/real-repo" || got.Branch != "feature/real" {
		t.Fatalf("filter = %#v", got)
	}
	decoded := decodeJSON(t, out.Bytes())
	runs := decoded["runs"].([]any)
	run := runs[0].(map[string]any)
	if run["id"] != float64(777) || run["workflow"] != "Release" {
		t.Fatalf("normal path rendered fixture-looking data instead of adapter data:\n%s", out.String())
	}
}

// A run GitHub could not start is red: agents get exit 1, not exit 0
// beside a passing run, and the conclusion is passed through verbatim.
func TestRunsJSONStartupFailureIsActionNeeded(t *testing.T) {
	var out bytes.Buffer
	github := &cliGitHub{runs: []model.Run{
		cliRun(779, "Docs", model.StatusCompleted, model.ConclusionStartupFailure),
		cliRun(778, "CI", model.StatusCompleted, model.ConclusionSuccess),
	}}
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: io.Discard,
		Env:    emptyEnv,
		IsTTY:  true,
		GitHub: github,
		Repo: &cliRepo{context: usecase.RepositoryContext{
			Repo:   "indrasvat/real-repo",
			Branch: "feature/real",
		}},
	}, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--json"})

	code, err := executeCommand(cmd)
	if code != 1 || err == nil {
		t.Fatalf("runs --json code=%d err=%v, want exit 1 for a startup failure\n%s", code, err, out.String())
	}
	run := decodeJSON(t, out.Bytes())["runs"].([]any)[0].(map[string]any)
	if run["conclusion"] != "startup_failure" {
		t.Fatalf("conclusion = %v, want startup_failure\n%s", run["conclusion"], out.String())
	}
}

func TestNormalStatusFailureFiltersCompletedRunsByConclusion(t *testing.T) {
	var out bytes.Buffer
	github := &cliGitHub{runs: []model.Run{
		cliRun(777, "Release", model.StatusCompleted, model.ConclusionSuccess),
		cliRun(778, "CI", model.StatusCompleted, model.ConclusionFailure),
	}}
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: io.Discard,
		Env:    emptyEnv,
		IsTTY:  true,
		GitHub: github,
		Repo: &cliRepo{context: usecase.RepositoryContext{
			Repo:   "indrasvat/real-repo",
			Branch: "feature/real",
		}},
	}, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--json", "--status", "failure"})

	code, err := executeCommand(cmd)
	if code != 1 || err == nil {
		t.Fatalf("runs --status failure code=%d err=%v out=%s", code, err, out.String())
	}
	if got := github.filters[0].Status; got != "failure" {
		t.Fatalf("GitHub status filter = %q, want failure", got)
	}
	decoded := decodeJSON(t, out.Bytes())
	runs := decoded["runs"].([]any)
	if len(runs) != 1 {
		t.Fatalf("rendered runs = %d, want one failure\n%s", len(runs), out.String())
	}
	run := runs[0].(map[string]any)
	if run["id"] != float64(778) || run["conclusion"] != "failure" {
		t.Fatalf("wrong run rendered after failure filter:\n%s", out.String())
	}
}

func TestAgentSurfaceFakeScenariosExitCodesAndSchema(t *testing.T) {
	tests := []struct {
		name       string
		scenario   string
		wantCode   int
		wantStatus string
		wantFailed bool
	}{
		{name: "green", scenario: "green", wantCode: 0, wantStatus: "completed"},
		{name: "failure", scenario: "failure", wantCode: 1, wantStatus: "completed", wantFailed: true},
		{name: "pending", scenario: "pending", wantCode: 3, wantStatus: "in_progress"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			cmd := newRootCommandWithRuntime(commandRuntime{
				Stdout: &out,
				Stderr: io.Discard,
				Env:    emptyEnv,
				IsTTY:  true,
			}, testBuildInfo())
			cmd.SetArgs([]string{"runs", "--no-tui", "--json", "--fake-scenario", tt.scenario})

			code, err := executeCommand(cmd)
			if code != tt.wantCode {
				t.Fatalf("code = %d, want %d, err=%v, out=%s", code, tt.wantCode, err, out.String())
			}
			if tt.wantCode == 0 && err != nil {
				t.Fatalf("green scenario err = %v", err)
			}
			if tt.wantCode != 0 && err == nil {
				t.Fatalf("scenario %s should return outcome error", tt.scenario)
			}
			decoded := decodeJSON(t, out.Bytes())
			runs := decoded["runs"].([]any)
			run := runs[0].(map[string]any)
			if run["status"] != tt.wantStatus {
				t.Fatalf("status = %v, want %s\n%s", run["status"], tt.wantStatus, out.String())
			}
			failed := run["failed"].([]any)
			if tt.wantFailed {
				if len(failed) != 1 {
					t.Fatalf("failed entries = %d, want 1\n%s", len(failed), out.String())
				}
				failure := failed[0].(map[string]any)
				for _, key := range []string{"job", "step", "exit_code", "annotations", "log_excerpt"} {
					if _, ok := failure[key]; !ok {
						t.Fatalf("failure missing %q in %#v", key, failure)
					}
				}
				return
			}
			if len(failed) != 0 {
				t.Fatalf("failed entries = %d, want 0\n%s", len(failed), out.String())
			}
		})
	}
}

// Each red run says why it is red, conclusion stays GitHub's, and the
// exit code follows who has to act: a held run alone is pending, one
// code failure beside it is action needed.
func TestRunsJSONNamesWhyEachRedRunIsRed(t *testing.T) {
	run := func(args ...string) (int, []map[string]any) {
		t.Helper()
		var out bytes.Buffer
		cmd := newRootCommandWithRuntime(commandRuntime{Stdout: &out, Stderr: io.Discard, Env: emptyEnv, IsTTY: true}, testBuildInfo())
		cmd.SetArgs(append([]string{"runs", "--no-tui", "--json", "--fake-scenario", "never_ran"}, args...))
		code, _ := executeCommand(cmd)
		var runs []map[string]any
		for _, r := range decodeJSON(t, out.Bytes())["runs"].([]any) {
			runs = append(runs, r.(map[string]any))
		}
		return code, runs
	}
	code, runs := run("--all", "--triage", "30")
	if code != 1 {
		t.Fatalf("--all exit = %d, want 1: a code failure is listed beside the held runs", code)
	}
	want := map[float64][3]string{
		9412: {"action_required", "never_ran", "awaiting_approval"},
		9408: {"failure", "never_ran", "approval_missed"},
		9405: {"failure", "code", ""},
		9401: {"startup_failure", "never_ran", "blocked_by_policy"},
		9399: {"startup_failure", "never_ran", "could_not_start"},
		9396: {"success", "", ""},
		9392: {"failure", "infra", "runner_lost"},
		9390: {"failure", "infra", "killed"},
		9410: {"action_required", "never_ran", "awaiting_approval"},
		9388: {"failure", "never_ran", "no_job_ran"},
		9386: {"failure", "infra", "disk_full"},
	}
	seen := 0
	for _, r := range runs {
		w, ok := want[r["run_number"].(float64)]
		if !ok {
			continue
		}
		seen++
		verdict, _ := r["verdict"].(string)
		reason, _ := r["reason"].(string)
		if r["conclusion"] != w[0] || verdict != w[1] || reason != w[2] {
			t.Errorf("run %v = %v/%q/%q, want %v", r["run_number"], r["conclusion"], verdict, reason, w)
		}
		if w[1] == "" && (r["verdict"] != nil || r["reason"] != nil) {
			t.Errorf("green run %v carries a verdict: %v", r["run_number"], r)
		}
	}
	if seen != len(want) {
		t.Fatalf("saw %d of %d runs", seen, len(want))
	}

	_, skipped := run("--all", "--triage", "0")
	for _, r := range skipped {
		if r["run_number"] == float64(9401) &&
			(r["triage"] != "skipped" || r["verdict"] != "never_ran" || r["reason"] != "blocked_by_policy") {
			t.Fatalf("skipping triage lost the verdict from run fields: %v", r)
		}
	}

	code, runs = run("--run", "30448812")
	if code != 3 || runs[0]["reason"] != "awaiting_approval" {
		t.Fatalf("held run exit = %d reason = %v, want 3 awaiting_approval", code, runs[0]["reason"])
	}
}

func TestRunsEmptyBranchScopedJSONIncludesTargetMismatchDiagnostic(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: io.Discard,
		Env:    emptyEnv,
		IsTTY:  true,
	}, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--no-tui", "--json", "--fake-scenario", "empty", "--branch", "release/v1"})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("empty branch query code=%d err=%v out=%s", code, err, out.String())
	}
	decoded := decodeJSON(t, out.Bytes())
	diagnostic := decoded["diagnostic"].(map[string]any)
	if diagnostic["kind"] != "target_mismatch" || diagnostic["scope"] != "branch" {
		t.Fatalf("wrong diagnostic: %#v\n%s", diagnostic, out.String())
	}
	commands := diagnostic["next_commands"].([]any)
	joined := make([]string, 0, len(commands))
	for _, command := range commands {
		joined = append(joined, command.(string))
	}
	allCommands := strings.Join(joined, "\n")
	for _, want := range []string{"--all --no-tui --json", "--run <id> --no-tui --json", "watch -R indrasvat/gh-hound --group --run <run-id> --no-tui --timeout 10m"} {
		if !strings.Contains(allCommands, want) {
			t.Fatalf("diagnostic commands missing %q:\n%s", want, allCommands)
		}
	}
}

func TestRunsEmptyBranchDiagnosticIsQuietForRepoWideDiscovery(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: io.Discard,
		Env:    emptyEnv,
		IsTTY:  true,
	}, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--all", "--no-tui", "--json", "--fake-scenario", "empty"})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("empty repo-wide query code=%d err=%v out=%s", code, err, out.String())
	}
	decoded := decodeJSON(t, out.Bytes())
	if _, ok := decoded["diagnostic"]; ok {
		t.Fatalf("diagnostic should be quiet for repo-wide discovery:\n%s", out.String())
	}
}

func TestRunsStatusFilteredEmptyBranchIncludesTargetMismatchDiagnostic(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: io.Discard,
		Env:    emptyEnv,
		IsTTY:  true,
	}, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--status", "failure", "--no-tui", "--json", "--fake-scenario", "empty", "--branch", "release/v1"})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("empty filtered branch query code=%d err=%v out=%s", code, err, out.String())
	}
	decoded := decodeJSON(t, out.Bytes())
	diagnostic := decoded["diagnostic"].(map[string]any)
	if diagnostic["kind"] != "target_mismatch" {
		t.Fatalf("wrong diagnostic: %#v\n%s", diagnostic, out.String())
	}
}

func TestRunsStatusFilteredActiveBranchWithoutMatchesStaysQuiet(t *testing.T) {
	github := &cliGitHub{runs: []model.Run{{
		ID:         1001,
		RunNumber:  11,
		Name:       "CI",
		Event:      "pull_request",
		HeadBranch: "main",
		HeadSHA:    "abc123",
		Status:     model.StatusCompleted,
		Conclusion: model.ConclusionSuccess,
	}}}
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: io.Discard,
		Env:    emptyEnv,
		IsTTY:  true,
		GitHub: github,
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "indrasvat/gh-hound", Branch: "main"}},
	}, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--status", "failure", "--no-tui", "--json"})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("filtered active branch query code=%d err=%v out=%s", code, err, out.String())
	}
	decoded := decodeJSON(t, out.Bytes())
	if _, ok := decoded["diagnostic"]; ok {
		t.Fatalf("diagnostic should be quiet when branch has runs but none match the status:\n%s", out.String())
	}
	if github.filterCount() != 2 {
		t.Fatalf("expected filtered query plus unfiltered branch probe, got %d filters: %#v", github.filterCount(), github.filters)
	}
}

func TestRunsStatusFilteredProbeFailureDoesNotFailSuccessfulListing(t *testing.T) {
	github := &cliGitHub{
		runBatches: [][]model.Run{
			{},
			nil,
		},
		runErrors: []error{
			nil,
			usecase.APIError{Kind: usecase.APIErrorRateLimit, Status: 403, Message: "secondary rate limit"},
		},
	}
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: io.Discard,
		Env:    emptyEnv,
		IsTTY:  true,
		GitHub: github,
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "indrasvat/gh-hound", Branch: "main"}},
	}, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--status", "failure", "--no-tui", "--json"})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("filtered empty listing with advisory probe failure code=%d err=%v out=%s", code, err, out.String())
	}
	decoded := decodeJSON(t, out.Bytes())
	if _, ok := decoded["diagnostic"]; ok {
		t.Fatalf("diagnostic should be omitted when the advisory probe fails:\n%s", out.String())
	}
}

func TestRunsEmptyBranchMarkdownIncludesFallbackCommands(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: io.Discard,
		Env:    emptyEnv,
		IsTTY:  true,
	}, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--no-tui", "--format", "md", "--fake-scenario", "empty", "--branch", "release/v1"})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("empty markdown code=%d err=%v out=%s", code, err, out.String())
	}
	for _, want := range []string{"## Diagnostic", "target_mismatch", "--all --no-tui --json", "--run <id> --no-tui --json"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("markdown missing %q\n%s", want, out.String())
		}
	}
}

func TestAgentSurfaceAPIErrorExitsTwo(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: io.Discard,
		Env:    emptyEnv,
		IsTTY:  true,
	}, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--no-tui", "--json", "--fake-scenario", "api_error"})

	code, err := executeCommand(cmd)
	if code != 2 || err == nil {
		t.Fatalf("api error code=%d err=%v out=%s", code, err, out.String())
	}
	if strings.Contains(out.String(), "token") || strings.Contains(out.String(), "Authorization") {
		t.Fatalf("error output leaked credential-shaped data:\n%s", out.String())
	}
}

func TestAuthenticatedHTTPClientFallsBackToGhKeyring(t *testing.T) {
	client := authenticatedHTTPClient(emptyEnv, func() string {
		return "gh-keyring-token"
	})
	transport, ok := client.Transport.(authTransport)
	if !ok {
		t.Fatalf("transport = %T, want authTransport", client.Transport)
	}
	req := requestThroughAuthTransport(t, transport, "https://api.github.com/repos/openclaw/openclaw/actions/runs")
	if got := req.Header.Get("Authorization"); got != "Bearer gh-keyring-token" {
		t.Fatalf("Authorization = %q, want gh keyring bearer token", got)
	}
}

func TestAuthenticatedHTTPClientEnvTokenWinsOverGhKeyring(t *testing.T) {
	client := authenticatedHTTPClient(mapEnv(map[string]string{"GH_TOKEN": "env-token"}), func() string {
		return "gh-keyring-token"
	})
	transport, ok := client.Transport.(authTransport)
	if !ok {
		t.Fatalf("transport = %T, want authTransport", client.Transport)
	}
	req := requestThroughAuthTransport(t, transport, "https://api.github.com/repos/openclaw/openclaw/actions/runs")
	if got := req.Header.Get("Authorization"); got != "Bearer env-token" {
		t.Fatalf("Authorization = %q, want env bearer token", got)
	}
}

func TestAuthenticatedHTTPClientDoesNotAttachTokenToRedirectedLogHosts(t *testing.T) {
	transport := authTransport{token: "github-token"}
	githubReq := requestThroughAuthTransport(t, transport, "https://api.github.com/repos/openclaw/openclaw/actions/jobs/1/logs")
	if got := githubReq.Header.Get("Authorization"); got != "Bearer github-token" {
		t.Fatalf("github Authorization = %q", got)
	}

	blobReq := requestThroughAuthTransport(t, transport, "https://productionresultssa18.blob.core.windows.net/actions-results/log.txt")
	if got := blobReq.Header.Get("Authorization"); got != "" {
		t.Fatalf("redirected log Authorization leaked to blob host: %q", got)
	}
}

func requestThroughAuthTransport(t *testing.T, transport authTransport, rawURL string) *http.Request {
	t.Helper()
	var seen *http.Request
	transport.base = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		seen = req
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("ok")),
			Header:     http.Header{},
			Request:    req,
		}, nil
	})
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if seen == nil {
		t.Fatal("base transport was not called")
	}
	return seen
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestDefaultTUIAppHonorsWelcomeEnvOverride(t *testing.T) {
	gh := &cliGitHub{runs: []model.Run{cliRun(101, "CI", model.StatusCompleted, model.ConclusionSuccess)}}
	app, err := defaultTUIApp(context.Background(), commandRuntime{
		Env: mapEnv(map[string]string{
			"HOUND_WELCOME": "false",
		}),
		GitHub: gh,
		Repo: &cliRepo{context: usecase.RepositoryContext{
			Repo:   "openclaw/openclaw",
			Branch: "main",
			Actor:  "indrasvat",
		}},
	}, tui.BuildInfo{Version: "test"}, cliOptions{})
	if err != nil {
		t.Fatalf("defaultTUIApp returned error: %v", err)
	}
	if app.Route() != tui.RouteRuns {
		t.Fatalf("HOUND_WELCOME=false route = %s, want runs", app.Route())
	}
	if len(gh.filters) != 2 ||
		gh.filters[0].Repo != "openclaw/openclaw" || gh.filters[0].Branch != "main" ||
		gh.filters[1].Repo != "openclaw/openclaw" || gh.filters[1].Branch != "" {
		t.Fatalf("unexpected launch filters: %#v", gh.filters)
	}
}

func TestDefaultTUIAppRejectsInvalidConfigEnv(t *testing.T) {
	_, err := defaultTUIApp(context.Background(), commandRuntime{
		Env: mapEnv(map[string]string{
			"HOUND_PER_PAGE": "1000",
		}),
		GitHub: &cliGitHub{},
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "openclaw/openclaw", Branch: "main"}},
	}, tui.BuildInfo{Version: "test"}, cliOptions{})
	if err == nil || !strings.Contains(err.Error(), "per_page") {
		t.Fatalf("defaultTUIApp error = %v, want per_page validation", err)
	}
}

func TestWatchFailFastFailureScenario(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: io.Discard,
		Env:    emptyEnv,
		IsTTY:  true,
	}, testBuildInfo())
	cmd.SetArgs([]string{"watch", "--json", "--fake-scenario", "failure"})

	code, err := executeCommand(cmd)
	if code != 1 || err == nil {
		t.Fatalf("watch failure code=%d err=%v out=%s", code, err, out.String())
	}
	decoded := decodeJSON(t, out.Bytes())
	run := decoded["runs"].([]any)[0].(map[string]any)
	if run["conclusion"] != "failure" || len(run["failed"].([]any)) != 1 {
		t.Fatalf("watch did not fail fast with failure details:\n%s", out.String())
	}
}

func TestJSONFlagOverridesFormat(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: io.Discard,
		Env:    emptyEnv,
		IsTTY:  true,
	}, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--json", "--format", "md", "--fake-scenario", "green"})

	code, err := executeCommand(cmd)
	if code != 0 || err != nil {
		t.Fatalf("json override code=%d err=%v out=%s", code, err, out.String())
	}
	if !strings.HasPrefix(strings.TrimSpace(out.String()), "{") {
		t.Fatalf("--json did not force JSON output:\n%s", out.String())
	}
}

func decodeJSON(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, string(raw))
	}
	return decoded
}

func testBuildInfo() buildInfo {
	return buildInfo{Version: "v0.1.0", Commit: "a1b2c3d", Date: "2026-06-07T00:00:00Z"}
}

func TestRunsJSONIncludesFailureTriage(t *testing.T) {
	var out bytes.Buffer
	github := &cliGitHub{
		runs: []model.Run{cliRun(911, "CI", model.StatusCompleted, model.ConclusionFailure)},
		jobs: []model.Job{{
			ID:         77,
			Name:       "Lint, Test, Build",
			Status:     model.StatusCompleted,
			Conclusion: model.ConclusionFailure,
			Steps: []model.Step{
				{Name: "Set up job", Status: model.StatusCompleted, Conclusion: model.ConclusionSuccess, Number: 1},
				{Name: "Run CI", Status: model.StatusCompleted, Conclusion: model.ConclusionFailure, Number: 7},
			},
		}},
		jobLog: "--- FAIL: TestLexIdent (0.00s)\n##[error]Process completed with exit code 1",
		annotations: []model.Annotation{{
			Path:      "internal/parser/lexer.go",
			StartLine: 142,
			Level:     "failure",
			Message:   "identifier mismatch",
		}},
	}
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: &bytes.Buffer{},
		Env:    emptyEnv,
		IsTTY:  false,
		GitHub: github,
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "indrasvat/gh-hound", Branch: "main"}},
	}, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--no-tui", "--json"})

	code, err := executeCommand(cmd)
	if err == nil {
		t.Fatal("runs with a failed run should return an action-needed outcome")
	}
	if code != 1 {
		t.Fatalf("exit = %d, want 1", code)
	}
	var decoded struct {
		Runs []struct {
			Failed []struct {
				Job         string `json:"job"`
				Step        string `json:"step"`
				ExitCode    int    `json:"exit_code"`
				LogExcerpt  string `json:"log_excerpt"`
				Annotations []struct {
					Path    string `json:"path"`
					Line    int    `json:"line"`
					Level   string `json:"level"`
					Message string `json:"message"`
				} `json:"annotations"`
			} `json:"failed"`
		} `json:"runs"`
	}
	if jsonErr := json.Unmarshal(out.Bytes(), &decoded); jsonErr != nil {
		t.Fatalf("invalid JSON: %v\n%s", jsonErr, out.String())
	}
	if len(decoded.Runs) != 1 || len(decoded.Runs[0].Failed) != 1 {
		t.Fatalf("failed[] not populated for a real failed run:\n%s", out.String())
	}
	failure := decoded.Runs[0].Failed[0]
	if failure.Job != "Lint, Test, Build" || failure.Step != "Run CI" {
		t.Fatalf("failure identity = %q / %q", failure.Job, failure.Step)
	}
	if failure.ExitCode != 1 {
		t.Fatalf("exit_code = %d, want 1", failure.ExitCode)
	}
	if !strings.Contains(failure.LogExcerpt, "--- FAIL: TestLexIdent") {
		t.Fatalf("log_excerpt missing failure anchor: %q", failure.LogExcerpt)
	}
	if len(failure.Annotations) != 1 || failure.Annotations[0].Path != "internal/parser/lexer.go" || failure.Annotations[0].Line != 142 {
		t.Fatalf("annotations = %#v", failure.Annotations)
	}
}

func TestRunsJSONGreenRunsSkipTriageCalls(t *testing.T) {
	var out bytes.Buffer
	github := &cliGitHub{
		runs: []model.Run{
			cliRun(912, "CI", model.StatusCompleted, model.ConclusionSuccess),
			cliRun(913, "Release", model.StatusCompleted, model.ConclusionSuccess),
		},
	}
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: &bytes.Buffer{},
		Env:    emptyEnv,
		IsTTY:  false,
		GitHub: github,
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "indrasvat/gh-hound", Branch: "main"}},
	}, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--no-tui", "--json"})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("green runs exit = %d, err = %v", code, err)
	}
	if github.listJobs != 0 || github.fetchJobLog != 0 {
		t.Fatalf("green runs must not trigger triage API calls: listJobs=%d fetchJobLog=%d", github.listJobs, github.fetchJobLog)
	}
}

func emptyEnv(string) (string, bool) {
	return "", false
}

func mapEnv(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

type cliRepo struct {
	context usecase.RepositoryContext
	err     error
}

func (r *cliRepo) Current(context.Context) (usecase.RepositoryContext, error) {
	return r.context, r.err
}

type cliGitHub struct {
	mu               sync.Mutex
	dispatchCalls    int
	runs             []model.Run
	runBatches       [][]model.Run
	runErrors        []error
	jobs             []model.Job
	jobLog           string
	logStatus        map[int64]int // job → 404/410: GitHub has no log
	annotations      []model.Annotation
	artifactList     []model.Artifact
	artifactZip      string
	attemptRun       model.Run
	attemptJobs      []model.Job
	attemptJobCalls  int
	listArtifacts    int
	downloadArtifact int
	filters          []usecase.RunFilter
	listJobs         int
	fetchJobLog      int
	workflows        []model.Workflow
	workflowFiles    map[string]string
	workflowErrors   map[string]error
	pendingList      []model.PendingDeployment
	pendingErr       error
	listPending      int
	reviews          []usecase.DeploymentReview
	reviewErr        error
	listWorkflows    int
	enableTargets    []string
	disableTargets   []string
	toggleErr        error
	err              error

	runByID          map[int64]model.Run
	cacheList        []model.Cache
	cacheUsage       model.CacheUsage
	cacheCapBytes    int64
	cachesErr        error
	cacheKeyMatches  int
	listCaches       int
	cacheUsageCalls  int
	deleteCacheByID  int
	deleteCacheByKey int
	deletedCacheID   int64
	deletedCacheKey  string
	deletedCacheRef  string

	concurrencyGroups []model.ConcurrencyGroupSummary
	concurrencyGroup  model.ConcurrencyGroup
	runGroups         []model.ConcurrencyGroup
	concurrencyErr    error
}

func (g *cliGitHub) ListRuns(_ context.Context, filter usecase.RunFilter) ([]model.Run, error) {
	// Guarded: route polling is async now, so a poll goroutine can call
	// this concurrently with the test reading g.filters after runTUI
	// returns (the poll's background context is not the runTUI context).
	g.mu.Lock()
	defer g.mu.Unlock()
	g.filters = append(g.filters, filter)
	err := g.err
	if len(g.runErrors) > 0 {
		err = g.runErrors[0]
		g.runErrors = g.runErrors[1:]
	}
	if len(g.runBatches) > 0 {
		batch := g.runBatches[0]
		if len(g.runBatches) > 1 {
			g.runBatches = g.runBatches[1:]
		}
		return batch, err
	}
	return g.runs, err
}

// filterCount reads the recorded ListRuns calls under the lock — safe
// to call while an async poll goroutine may still be appending.
func (g *cliGitHub) filterCount() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.filters)
}

func (g *cliGitHub) GetRun(_ context.Context, _ string, id int64) (model.Run, error) {
	if run, ok := g.runByID[id]; ok {
		return run, nil
	}
	return model.Run{}, nil
}

func (g *cliGitHub) ListJobs(context.Context, string, int64) ([]model.Job, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.listJobs++
	return g.jobs, nil
}

func (g *cliGitHub) GetJob(context.Context, string, int64) (model.Job, error) {
	return model.Job{}, nil
}

func (g *cliGitHub) ListWorkflows(context.Context, string) ([]model.Workflow, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.listWorkflows++
	return g.workflows, g.err
}

func (g *cliGitHub) FetchWorkflowFile(_ context.Context, _ string, path string) (string, error) {
	if g.workflowErrors != nil && g.workflowErrors[path] != nil {
		return "", g.workflowErrors[path]
	}
	if g.workflowFiles != nil {
		return g.workflowFiles[path], g.err
	}
	return "on:\n  workflow_dispatch:\n", g.err
}

func (g *cliGitHub) ListAnnotations(context.Context, string, model.Job) ([]model.Annotation, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.annotations, nil
}

func (g *cliGitHub) FetchJobLog(_ context.Context, _ string, id int64) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.fetchJobLog++
	if status, ok := g.logStatus[id]; ok {
		return "", usecase.LogUnavailableError{JobID: id, Status: status}
	}
	return g.jobLog, nil
}

func (g *cliGitHub) RerunRun(context.Context, string, int64, bool) (usecase.ActionResult, error) {
	return usecase.ActionResult{}, nil
}

func (g *cliGitHub) RerunFailedJobs(context.Context, string, int64, bool) (usecase.ActionResult, error) {
	return usecase.ActionResult{}, nil
}

func (g *cliGitHub) RerunJob(context.Context, string, int64, bool) (usecase.ActionResult, error) {
	return usecase.ActionResult{}, nil
}

func (g *cliGitHub) CancelRun(context.Context, string, int64) (usecase.ActionResult, error) {
	return usecase.ActionResult{}, nil
}

func (g *cliGitHub) ForceCancelRun(context.Context, string, int64) (usecase.ActionResult, error) {
	return usecase.ActionResult{}, nil
}

func (g *cliGitHub) DispatchWorkflow(context.Context, string, string, usecase.DispatchRequest) (usecase.ActionResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.dispatchCalls++
	return usecase.ActionResult{}, nil
}

func (g *cliGitHub) dispatches() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.dispatchCalls
}

func (g *cliGitHub) EnableWorkflow(_ context.Context, repo, workflowID string) (usecase.ActionResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.toggleErr != nil {
		return usecase.ActionResult{}, g.toggleErr
	}
	g.enableTargets = append(g.enableTargets, workflowID)
	return usecase.ActionResult{Action: usecase.ActionEnableWorkflow, Repo: repo, WorkflowID: workflowID, Message: "Workflow enabled"}, nil
}

func (g *cliGitHub) DisableWorkflow(_ context.Context, repo, workflowID string) (usecase.ActionResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.toggleErr != nil {
		return usecase.ActionResult{}, g.toggleErr
	}
	g.disableTargets = append(g.disableTargets, workflowID)
	return usecase.ActionResult{Action: usecase.ActionDisableWorkflow, Repo: repo, WorkflowID: workflowID, Message: "Workflow disabled"}, nil
}

func cliRun(id int64, workflow string, status model.Status, conclusion model.Conclusion) model.Run {
	return model.Run{
		ID:         id,
		Name:       workflow,
		Status:     status,
		Conclusion: conclusion,
		Event:      "pull_request",
		HeadBranch: "feature/real",
		HeadSHA:    "abcdef0",
		RunNumber:  int(id % 1000),
		CreatedAt:  time.Date(2026, 6, 7, 17, 42, 0, 0, time.UTC),
		HTMLURL:    "https://github.com/indrasvat/gh-hound/actions/runs/777",
	}
}

func (g *cliGitHub) ListArtifacts(context.Context, string, int64) ([]model.Artifact, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.listArtifacts++
	return g.artifactList, nil
}

func (g *cliGitHub) DownloadArtifact(context.Context, string, int64) (io.ReadCloser, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.downloadArtifact++
	return io.NopCloser(strings.NewReader(g.artifactZip)), nil
}

func (g *cliGitHub) ListPendingDeployments(context.Context, string, int64) ([]model.PendingDeployment, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.listPending++
	if g.pendingErr != nil {
		return nil, g.pendingErr
	}
	return g.pendingList, nil
}

func (g *cliGitHub) ReviewPendingDeployments(_ context.Context, _ string, runID int64, review usecase.DeploymentReview) (usecase.ActionResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.reviews = append(g.reviews, review)
	if g.reviewErr != nil {
		return usecase.ActionResult{}, g.reviewErr
	}
	action := usecase.ActionApproveDeployment
	if review.State == usecase.DeploymentRejected {
		action = usecase.ActionRejectDeployment
	}
	return usecase.ActionResult{Action: action, RunID: runID}, nil
}

func artifactZipBytes(t *testing.T) string {
	t.Helper()
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	entry, err := writer.Create("report.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte("ok")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func cliArtifact(id int64, name string, expired bool) model.Artifact {
	return model.Artifact{
		ID:          id,
		Name:        name,
		SizeInBytes: 2048,
		Expired:     expired,
		CreatedAt:   time.Date(2026, 6, 7, 17, 44, 0, 0, time.UTC),
		ExpiresAt:   time.Date(2026, 6, 14, 17, 44, 0, 0, time.UTC),
		Digest:      "sha256:abc",
	}
}

func TestArtifactsJSONListsRunArtifacts(t *testing.T) {
	var out bytes.Buffer
	github := &cliGitHub{
		runs:         []model.Run{cliRun(908, "CI", model.StatusCompleted, model.ConclusionSuccess)},
		artifactList: []model.Artifact{cliArtifact(901, "coverage", false), cliArtifact(902, "old-report", true)},
	}
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: &bytes.Buffer{},
		Env:    emptyEnv,
		IsTTY:  false,
		GitHub: github,
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "indrasvat/gh-hound", Branch: "main"}},
	}, testBuildInfo())
	cmd.SetArgs([]string{"artifacts", "--run", "42", "--no-tui", "--json"})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("artifacts exit = %d, err = %v", code, err)
	}
	var decoded struct {
		Repo      string `json:"repo"`
		RunID     int64  `json:"run_id"`
		Artifacts []struct {
			ID          int64  `json:"id"`
			Name        string `json:"name"`
			SizeInBytes int64  `json:"size_in_bytes"`
			Expired     bool   `json:"expired"`
		} `json:"artifacts"`
	}
	if jsonErr := json.Unmarshal(out.Bytes(), &decoded); jsonErr != nil {
		t.Fatalf("invalid JSON: %v\n%s", jsonErr, out.String())
	}
	if decoded.Repo != "indrasvat/gh-hound" || decoded.RunID != 42 {
		t.Fatalf("envelope wrong: %#v", decoded)
	}
	if len(decoded.Artifacts) != 2 || decoded.Artifacts[0].Name != "coverage" || !decoded.Artifacts[1].Expired {
		t.Fatalf("artifacts wrong: %#v", decoded.Artifacts)
	}
	if github.listArtifacts != 1 {
		t.Fatalf("listArtifacts calls = %d, want 1", github.listArtifacts)
	}
}

func TestArtifactsDownloadExtractsAndReportsPath(t *testing.T) {
	var out bytes.Buffer
	dir := t.TempDir()
	github := &cliGitHub{
		artifactList: []model.Artifact{cliArtifact(901, "coverage", false)},
		artifactZip:  artifactZipBytes(t),
	}
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: &bytes.Buffer{},
		Env:    emptyEnv,
		IsTTY:  false,
		GitHub: github,
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "indrasvat/gh-hound", Branch: "main"}},
	}, testBuildInfo())
	cmd.SetArgs([]string{"artifacts", "--run", "42", "--download", "coverage", "--dir", dir, "--no-tui", "--json"})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("download exit = %d, err = %v\n%s", code, err, out.String())
	}
	var decoded struct {
		Downloaded struct {
			Path      string `json:"path"`
			FileCount int    `json:"file_count"`
		} `json:"downloaded"`
	}
	if jsonErr := json.Unmarshal(out.Bytes(), &decoded); jsonErr != nil {
		t.Fatalf("invalid JSON: %v\n%s", jsonErr, out.String())
	}
	if decoded.Downloaded.FileCount != 1 {
		t.Fatalf("file_count = %d, want 1", decoded.Downloaded.FileCount)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "coverage", "report.txt")); statErr != nil {
		t.Fatalf("extracted file missing: %v", statErr)
	}
}

func TestArtifactsDownloadExpiredExitsTwo(t *testing.T) {
	var out bytes.Buffer
	github := &cliGitHub{artifactList: []model.Artifact{cliArtifact(902, "old-report", true)}}
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: &bytes.Buffer{},
		Env:    emptyEnv,
		IsTTY:  false,
		GitHub: github,
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "indrasvat/gh-hound", Branch: "main"}},
	}, testBuildInfo())
	cmd.SetArgs([]string{"artifacts", "--run", "42", "--download", "old-report", "--no-tui", "--json"})

	code, _ := executeCommand(cmd)
	if code != 2 {
		t.Fatalf("expired download exit = %d, want 2\n%s", code, out.String())
	}
	if github.downloadArtifact != 0 {
		t.Fatalf("expired artifact must not be downloaded, got %d calls", github.downloadArtifact)
	}
}

func TestArtifactsDefaultsToLatestRunOnBranch(t *testing.T) {
	var out bytes.Buffer
	github := &cliGitHub{
		runs:         []model.Run{cliRun(908, "CI", model.StatusCompleted, model.ConclusionSuccess)},
		artifactList: []model.Artifact{cliArtifact(901, "coverage", false)},
	}
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: &bytes.Buffer{},
		Env:    emptyEnv,
		IsTTY:  false,
		GitHub: github,
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "indrasvat/gh-hound", Branch: "main"}},
	}, testBuildInfo())
	cmd.SetArgs([]string{"artifacts", "--no-tui", "--json"})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("artifacts default-run exit = %d, err = %v\n%s", code, err, out.String())
	}
	var decoded struct {
		RunID int64 `json:"run_id"`
	}
	if jsonErr := json.Unmarshal(out.Bytes(), &decoded); jsonErr != nil {
		t.Fatalf("invalid JSON: %v", jsonErr)
	}
	if decoded.RunID != 908 {
		t.Fatalf("run_id = %d, want latest run 908", decoded.RunID)
	}
}

func TestRunsArtifactsFlagIsOptIn(t *testing.T) {
	var out bytes.Buffer
	github := &cliGitHub{
		runs:         []model.Run{cliRun(908, "CI", model.StatusCompleted, model.ConclusionSuccess)},
		artifactList: []model.Artifact{cliArtifact(901, "coverage", false)},
	}
	runtime := commandRuntime{
		Stdout: &out,
		Stderr: &bytes.Buffer{},
		Env:    emptyEnv,
		IsTTY:  false,
		GitHub: github,
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "indrasvat/gh-hound", Branch: "main"}},
	}

	cmd := newRootCommandWithRuntime(runtime, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--no-tui", "--json"})
	if code, err := executeCommand(cmd); err != nil || code != 0 {
		t.Fatalf("runs exit = %d, err = %v", code, err)
	}
	if github.listArtifacts != 0 {
		t.Fatalf("default runs path must make zero artifact calls, got %d", github.listArtifacts)
	}

	out.Reset()
	cmd = newRootCommandWithRuntime(runtime, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--artifacts", "--no-tui", "--json"})
	if code, err := executeCommand(cmd); err != nil || code != 0 {
		t.Fatalf("runs --artifacts exit = %d, err = %v", code, err)
	}
	var decoded struct {
		Runs []struct {
			Artifacts []struct {
				Name string `json:"name"`
			} `json:"artifacts"`
		} `json:"runs"`
	}
	if jsonErr := json.Unmarshal(out.Bytes(), &decoded); jsonErr != nil {
		t.Fatalf("invalid JSON: %v\n%s", jsonErr, out.String())
	}
	if len(decoded.Runs) != 1 || len(decoded.Runs[0].Artifacts) != 1 || decoded.Runs[0].Artifacts[0].Name != "coverage" {
		t.Fatalf("runs --artifacts metadata missing:\n%s", out.String())
	}
}

func TestRunsRunFlagNarrowsAndAttemptEnriches(t *testing.T) {
	var out bytes.Buffer
	attemptRun := cliRun(950, "Release", model.StatusCompleted, model.ConclusionFailure)
	github := &cliGitHub{
		attemptRun: attemptRun,
		attemptJobs: []model.Job{{
			ID: 88, Name: "gh extension precompile", Status: model.StatusCompleted, Conclusion: model.ConclusionFailure,
			Steps: []model.Step{{Name: "Run cli/gh-extension-precompile", Status: model.StatusCompleted, Conclusion: model.ConclusionFailure, Number: 2}},
		}},
		jobLog: "non-200 OK status code: 401 Unauthorized\n##[error]Process completed with exit code 1.",
	}
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out, Stderr: &bytes.Buffer{}, Env: emptyEnv, IsTTY: false,
		GitHub: github,
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "indrasvat/gh-hound", Branch: "main"}},
	}, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--run", "950", "--attempt", "2", "--no-tui", "--json"})

	code, _ := executeCommand(cmd)
	if code != 1 {
		t.Fatalf("failed attempt should exit 1, got %d\n%s", code, out.String())
	}
	var decoded struct {
		Runs []struct {
			ID     int64 `json:"id"`
			Failed []struct {
				Job        string `json:"job"`
				LogExcerpt string `json:"log_excerpt"`
			} `json:"failed"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	if len(decoded.Runs) != 1 || decoded.Runs[0].ID != 950 {
		t.Fatalf("--run must narrow to the requested run:\n%s", out.String())
	}
	if len(decoded.Runs[0].Failed) != 1 || decoded.Runs[0].Failed[0].Job != "gh extension precompile" {
		t.Fatalf("attempt jobs must drive failed[]:\n%s", out.String())
	}
	if !strings.Contains(decoded.Runs[0].Failed[0].LogExcerpt, "401 Unauthorized") {
		t.Fatalf("attempt log must drive the excerpt:\n%s", out.String())
	}
	var raw map[string]any
	if err := json.Unmarshal(out.Bytes(), &raw); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	if _, ok := raw["diagnostic"]; ok {
		t.Fatalf("--run output must not carry target-mismatch diagnostics:\n%s", out.String())
	}
	if github.attemptJobCalls != 1 {
		t.Fatalf("attempt-scoped job listing must be used, got %d calls", github.attemptJobCalls)
	}
}

func TestAttemptWithoutRunIsUsageError(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out, Stderr: &bytes.Buffer{}, Env: emptyEnv, IsTTY: false,
		GitHub: &cliGitHub{},
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "x/y", Branch: "main"}},
	}, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--attempt", "2", "--no-tui", "--json"})
	code, _ := executeCommand(cmd)
	if code != 2 {
		t.Fatalf("--attempt without --run must exit 2, got %d", code)
	}
}

func (g *cliGitHub) GetRunAttempt(context.Context, string, int64, int) (model.Run, error) {
	return g.attemptRun, nil
}

func (g *cliGitHub) ListJobsForAttempt(context.Context, string, int64, int) ([]model.Job, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.attemptJobCalls++
	return g.attemptJobs, nil
}

func runMutationCommand(t *testing.T, args ...string) (int, map[string]any, error) {
	t.Helper()
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: &bytes.Buffer{},
		Env:    emptyEnv,
		IsTTY:  true,
	}, testBuildInfo())
	cmd.SetArgs(append(args, "--no-tui", "--json", "--fake-scenario", "failure", "-R", "indrasvat/gh-hound"))
	code, err := executeCommand(cmd)
	decoded := map[string]any{}
	if out.Len() > 0 {
		if jsonErr := json.Unmarshal(out.Bytes(), &decoded); jsonErr != nil {
			t.Fatalf("output is not JSON: %v\n%s", jsonErr, out.String())
		}
	}
	return code, decoded, err
}

func TestRerunCommandEmitsAcceptedJSON(t *testing.T) {
	code, decoded, err := runMutationCommand(t, "rerun", "--run", "571", "--debug")
	if err != nil || code != 0 {
		t.Fatalf("rerun exit = %d err = %v", code, err)
	}
	if decoded["action"] != "rerun" || decoded["accepted"] != true {
		t.Fatalf("rerun result = %#v", decoded)
	}
	if decoded["run_id"] != float64(571) {
		t.Fatalf("run_id = %v", decoded["run_id"])
	}
	if decoded["html_url"] != "https://github.com/indrasvat/gh-hound/actions/runs/571" {
		t.Fatalf("html_url = %v (must be reconstructed, never fetched)", decoded["html_url"])
	}
}

func TestRerunFailedOnlyAction(t *testing.T) {
	code, decoded, err := runMutationCommand(t, "rerun", "--run", "571", "--failed-only", "--debug")
	if err != nil || code != 0 {
		t.Fatalf("rerun --failed-only exit = %d err = %v", code, err)
	}
	if decoded["action"] != "rerun_failed" {
		t.Fatalf("action = %v, want rerun_failed", decoded["action"])
	}
}

func TestRerunJobAction(t *testing.T) {
	code, decoded, err := runMutationCommand(t, "rerun", "--run", "571", "--job", "399")
	if err != nil || code != 0 {
		t.Fatalf("rerun --job exit = %d err = %v", code, err)
	}
	if decoded["action"] != "rerun_job" || decoded["job_id"] != float64(399) {
		t.Fatalf("job rerun result = %#v", decoded)
	}
}

func TestRerunJobRejectsFailedOnly(t *testing.T) {
	code, decoded, _ := runMutationCommand(t, "rerun", "--run", "571", "--job", "399", "--failed-only")
	if code != 2 {
		t.Fatalf("conflicting flags exit = %d, want 2\n%v", code, decoded)
	}
}

func TestRerunRequiresRunID(t *testing.T) {
	code, _, _ := runMutationCommand(t, "rerun")
	if code != 2 {
		t.Fatalf("missing --run exit = %d, want 2", code)
	}
}

func TestCancelCommandActions(t *testing.T) {
	code, decoded, err := runMutationCommand(t, "cancel", "--run", "571")
	if err != nil || code != 0 {
		t.Fatalf("cancel exit = %d err = %v", code, err)
	}
	if decoded["action"] != "cancel" {
		t.Fatalf("action = %v, want cancel", decoded["action"])
	}
	code, decoded, err = runMutationCommand(t, "cancel", "--run", "571", "--force")
	if err != nil || code != 0 {
		t.Fatalf("force cancel exit = %d err = %v", code, err)
	}
	if decoded["action"] != "force_cancel" {
		t.Fatalf("action = %v, want force_cancel", decoded["action"])
	}
}

func TestMutationAPIErrorExitsTwoWithTypedError(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: &bytes.Buffer{},
		Env:    emptyEnv,
		IsTTY:  true,
	}, testBuildInfo())
	cmd.SetArgs([]string{"rerun", "--run", "571", "--no-tui", "--json", "--fake-scenario", "api_error", "-R", "indrasvat/gh-hound"})
	code, _ := executeCommand(cmd)
	if code != 2 {
		t.Fatalf("api error exit = %d, want 2\n%s", code, out.String())
	}
	var decoded map[string]any
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("api error wrote no envelope: %v\n%s", err, out.String())
	}
	if decoded["accepted"] != false || decoded["action"] != "rerun" {
		t.Fatalf("api error envelope = %#v", decoded)
	}
	errObj, ok := decoded["error"].(map[string]any)
	if !ok || errObj["kind"] != "network" {
		t.Fatalf("api error kind = %#v, want network", decoded["error"])
	}
}

func TestMutationValidationEmitsEnvelope(t *testing.T) {
	for name, args := range map[string][]string{
		"missing run":   {"rerun"},
		"negative run":  {"rerun", "--run", "-5"},
		"job+failed":    {"rerun", "--run", "571", "--job", "399", "--failed-only"},
		"negative job":  {"rerun", "--run", "571", "--job", "-1"},
		"cancel no run": {"cancel"},
	} {
		code, decoded, _ := runMutationCommand(t, args...)
		if code != 2 {
			t.Fatalf("%s: exit = %d, want 2", name, code)
		}
		errObj, ok := decoded["error"].(map[string]any)
		if !ok || errObj["kind"] != "validation" {
			t.Fatalf("%s: error = %#v, want validation kind", name, decoded["error"])
		}
		if field, _ := errObj["field"].(string); field == "" {
			t.Fatalf("%s: validation refusal missing error.field: %#v", name, errObj)
		}
		if decoded["accepted"] != false {
			t.Fatalf("%s: accepted = %v", name, decoded["accepted"])
		}
	}
}

func TestMutationConflictEmitsTypedErrorEnvelope(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: &bytes.Buffer{},
		Env:    emptyEnv,
		IsTTY:  true,
	}, testBuildInfo())
	// The fake adapter refuses to cancel a completed run with a typed
	// conflict — agents must see error.kind in the JSON envelope.
	cmd.SetArgs([]string{"cancel", "--run", "569", "--no-tui", "--json", "--fake-scenario", "conflict", "-R", "indrasvat/gh-hound"})
	code, _ := executeCommand(cmd)
	if code != 2 {
		t.Fatalf("conflict exit = %d, want 2\n%s", code, out.String())
	}
	var decoded map[string]any
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("error path emitted no JSON envelope: %v\n%s", err, out.String())
	}
	if decoded["accepted"] != false {
		t.Fatalf("accepted = %v, want false", decoded["accepted"])
	}
	errObj, ok := decoded["error"].(map[string]any)
	if !ok || errObj["kind"] == "" || errObj["kind"] == nil {
		t.Fatalf("missing typed error: %#v", decoded)
	}
}

// refAwareGitHub layers the 230 capabilities over the cli stub.
type refAwareGitHub struct {
	*cliGitHub
	defaultBranch string
	existingRefs  map[string]bool
	branchLookups int
}

func (g *refAwareGitHub) DefaultBranch(context.Context, string) (string, error) {
	g.branchLookups++
	return g.defaultBranch, nil
}

func (g *refAwareGitHub) RefExists(_ context.Context, _ string, ref string) (bool, error) {
	return g.existingRefs[ref], nil
}

func TestDispatchForeignRepoPrefillsTargetDefaultBranch(t *testing.T) {
	github := &refAwareGitHub{
		cliGitHub: &cliGitHub{
			workflows: []model.Workflow{{ID: 99, Name: "Deploy", Path: ".github/workflows/deploy.yml", State: "active"}},
			workflowFiles: map[string]string{
				".github/workflows/deploy.yml": "on:\n  workflow_dispatch:\n    inputs:\n      env:\n        type: string\n",
			},
		},
		defaultBranch: "trunk",
		existingRefs:  map[string]bool{"trunk": true},
	}
	// Local checkout is gh-hound, target is openclaw: the local branch
	// must not leak into the dispatch ref (issue #15).
	app, err := defaultTUIApp(context.Background(), commandRuntime{
		Env:    mapEnv(map[string]string{"HOUND_WELCOME": "false"}),
		IsTTY:  true,
		GitHub: github,
		Repo: &cliRepo{context: usecase.RepositoryContext{
			Repo:   "indrasvat/gh-hound",
			Branch: "fix/local-work",
			Actor:  "indrasvat",
		}},
	}, tui.BuildInfo{Version: "v0.1.0"}, cliOptions{Repo: "openclaw/openclaw"})
	if err != nil {
		t.Fatalf("defaultTUIApp: %v", err)
	}
	app, _ = app.Update(tui.KeyMsg{Key: "D"})
	app, settled := app.SettleLoads(2 * time.Second)
	if !settled {
		t.Fatal("dispatch load did not settle")
	}
	view := ansi.Strip(app.ViewSize(120, 32))
	if !strings.Contains(view, "trunk") {
		t.Fatalf("dispatch form missing target default branch:\n%s", view)
	}
	if strings.Contains(view, "fix/local-work") {
		t.Fatalf("local branch leaked into foreign dispatch:\n%s", view)
	}
	if github.branchLookups != 1 {
		t.Fatalf("default-branch lookups = %d, want exactly 1", github.branchLookups)
	}
}

func TestDispatchInvalidRefRefusedBeforeMutation(t *testing.T) {
	github := &refAwareGitHub{
		cliGitHub: &cliGitHub{
			workflows: []model.Workflow{{ID: 99, Name: "Deploy", Path: ".github/workflows/deploy.yml", State: "active"}},
			workflowFiles: map[string]string{
				".github/workflows/deploy.yml": "on:\n  workflow_dispatch:\n",
			},
		},
		defaultBranch: "trunk",
		existingRefs:  map[string]bool{}, // nothing exists: every ref is a typo
	}
	app, err := defaultTUIApp(context.Background(), commandRuntime{
		Env:    mapEnv(map[string]string{"HOUND_WELCOME": "false"}),
		IsTTY:  true,
		GitHub: github,
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "indrasvat/gh-hound", Branch: "main", Actor: "indrasvat"}},
	}, tui.BuildInfo{Version: "v0.1.0"}, cliOptions{Repo: "openclaw/openclaw"})
	if err != nil {
		t.Fatalf("defaultTUIApp: %v", err)
	}
	app, _ = app.Update(tui.KeyMsg{Key: "D"})
	app, _ = app.SettleLoads(2 * time.Second)
	// Submit the form: enter triggers the confirm, y confirms.
	app, _ = app.Update(tui.KeyMsg{Key: "enter"})
	app, _ = app.Update(tui.KeyMsg{Key: "y"})
	view := ansi.Strip(app.ViewSize(120, 36))
	if !strings.Contains(view, "isn't in this yard") {
		t.Fatalf("invalid ref not refused with the typed message:\n%s", view)
	}
	if github.dispatches() != 0 {
		t.Fatalf("dispatch mutation fired despite invalid ref")
	}
}

func TestResolveTargetForeignRepoDropsLocalBranch(t *testing.T) {
	runtime := commandRuntime{
		Env:    emptyEnv,
		GitHub: &cliGitHub{},
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "indrasvat/gh-hound", Branch: "fix/local-work"}},
	}
	target, err := resolveTarget(context.Background(), cliOptions{Repo: "openclaw/openclaw"}, runtime)
	if err != nil {
		t.Fatalf("resolveTarget: %v", err)
	}
	defer func() { _ = target.close() }()
	if target.branch != "" {
		t.Fatalf("foreign target inherited local branch %q", target.branch)
	}
	same, err := resolveTarget(context.Background(), cliOptions{Repo: "indrasvat/gh-hound"}, runtime)
	if err != nil {
		t.Fatalf("resolveTarget same: %v", err)
	}
	defer func() { _ = same.close() }()
	if same.branch != "fix/local-work" {
		t.Fatalf("same repo lost local branch: %q", same.branch)
	}
}

func TestDispatchSubcommandRefusesPipeMode(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Stderr: &bytes.Buffer{},
		Env:    emptyEnv,
		IsTTY:  false,
	}, testBuildInfo())
	cmd.SetArgs([]string{"dispatch", "--no-tui", "--json", "-R", "x/y"})
	code, err := executeCommand(cmd)
	if code != 2 || err == nil {
		t.Fatalf("pipe dispatch exit = %d err = %v, want 2", code, err)
	}
	if !strings.Contains(err.Error(), "dispatch is interactive") {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(out.String(), `"runs"`) {
		t.Fatalf("pipe dispatch still prints runs JSON:\n%s", out.String())
	}
}

func TestDispatchSubcommandLaunchOpensForm(t *testing.T) {
	github := &refAwareGitHub{
		cliGitHub: &cliGitHub{
			workflows: []model.Workflow{{ID: 99, Name: "Deploy", Path: ".github/workflows/deploy.yml", State: "active"}},
			workflowFiles: map[string]string{
				".github/workflows/deploy.yml": "on:\n  workflow_dispatch:\n",
			},
		},
		defaultBranch: "trunk",
		existingRefs:  map[string]bool{"trunk": true},
	}
	app, err := defaultTUIApp(context.Background(), commandRuntime{
		Env:    mapEnv(map[string]string{"HOUND_WELCOME": "false"}),
		IsTTY:  true,
		GitHub: github,
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "indrasvat/gh-hound", Branch: "main", Actor: "indrasvat"}},
	}, tui.BuildInfo{Version: "v0.1.0"}, cliOptions{Repo: "openclaw/openclaw", LaunchRoute: usecase.LaunchRouteDispatch})
	if err != nil {
		t.Fatalf("defaultTUIApp: %v", err)
	}
	app, settled := app.SettleLoads(2 * time.Second)
	if !settled {
		t.Fatal("dispatch launch load did not settle")
	}
	if app.Route() != tui.RouteDispatch {
		t.Fatalf("route = %s, want dispatch", app.Route())
	}
	view := ansi.Strip(app.ViewSize(120, 32))
	if !strings.Contains(view, "trunk") || !strings.Contains(view, "Deploy") {
		t.Fatalf("dispatch launch form incomplete:\n%s", view)
	}
}

func approvalsRuntime(out *bytes.Buffer, github *cliGitHub) commandRuntime {
	return commandRuntime{
		Stdout: out,
		Stderr: &bytes.Buffer{},
		Env:    emptyEnv,
		IsTTY:  false,
		GitHub: github,
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "indrasvat/gh-hound", Branch: "main"}},
	}
}

func cliPendingDeployments() []model.PendingDeployment {
	return []model.PendingDeployment{
		{
			EnvironmentID:         7301,
			EnvironmentName:       "production",
			CurrentUserCanApprove: true,
			Reviewers:             []model.DeploymentReviewer{{Type: "User", Name: "indrasvat"}},
		},
		{
			EnvironmentID:         7302,
			EnvironmentName:       "staging",
			WaitTimer:             1800,
			CurrentUserCanApprove: false,
			Reviewers:             []model.DeploymentReviewer{{Type: "Team", Name: "deploy-keys"}},
		},
	}
}

func TestApprovalsListExitsActionableWhenGatesAwaitReview(t *testing.T) {
	var out bytes.Buffer
	github := &cliGitHub{pendingList: cliPendingDeployments()}
	cmd := newRootCommandWithRuntime(approvalsRuntime(&out, github), testBuildInfo())
	cmd.SetArgs([]string{"approvals", "--run", "30433655", "--no-tui", "--json"})

	code, _ := executeCommand(cmd)
	if code != 1 {
		t.Fatalf("approvals list exit = %d, want 1 (gates awaiting review)\n%s", code, out.String())
	}
	var decoded struct {
		RunID   int64 `json:"run_id"`
		Pending []struct {
			Environment           string `json:"environment"`
			CurrentUserCanApprove bool   `json:"current_user_can_approve"`
		} `json:"pending"`
	}
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	if decoded.RunID != 30433655 || len(decoded.Pending) != 2 || decoded.Pending[0].Environment != "production" {
		t.Fatalf("approvals list envelope = %s", out.String())
	}
}

func TestApprovalsListExitsZeroWhenNothingPending(t *testing.T) {
	var out bytes.Buffer
	github := &cliGitHub{}
	cmd := newRootCommandWithRuntime(approvalsRuntime(&out, github), testBuildInfo())
	cmd.SetArgs([]string{"approvals", "--run", "30433655", "--no-tui", "--json"})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("empty approvals exit = %d, err = %v\n%s", code, err, out.String())
	}
	if !strings.Contains(out.String(), `"pending": []`) {
		t.Fatalf("empty list must render pending: []\n%s", out.String())
	}
}

func TestApprovalsApproveReviewsAllApprovableEnvironments(t *testing.T) {
	var out bytes.Buffer
	github := &cliGitHub{pendingList: cliPendingDeployments()}
	cmd := newRootCommandWithRuntime(approvalsRuntime(&out, github), testBuildInfo())
	cmd.SetArgs([]string{"approvals", "--run", "30433655", "--approve", "--no-tui", "--json"})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("approve exit = %d, err = %v\n%s", code, err, out.String())
	}
	if len(github.reviews) != 1 {
		t.Fatalf("review calls = %d, want 1", len(github.reviews))
	}
	review := github.reviews[0]
	if len(review.EnvironmentIDs) != 1 || review.EnvironmentIDs[0] != 7301 {
		t.Fatalf("no --env must review only approvable environments, got %#v", review.EnvironmentIDs)
	}
	if review.Comment != usecase.DefaultReviewComment {
		t.Fatalf("comment = %q, want documented default", review.Comment)
	}
	var decoded struct {
		Accepted *bool `json:"accepted"`
		Reviewed *struct {
			State        string   `json:"state"`
			Environments []string `json:"environments"`
			Comment      string   `json:"comment"`
		} `json:"reviewed"`
	}
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	if decoded.Accepted == nil || !*decoded.Accepted || decoded.Reviewed == nil || decoded.Reviewed.State != "approved" {
		t.Fatalf("approve envelope = %s", out.String())
	}
	if len(decoded.Reviewed.Environments) != 1 || decoded.Reviewed.Environments[0] != "production" {
		t.Fatalf("reviewed environments = %#v", decoded.Reviewed.Environments)
	}
}

func TestApprovalsRejectCarriesEnvAndComment(t *testing.T) {
	var out bytes.Buffer
	github := &cliGitHub{pendingList: cliPendingDeployments()}
	cmd := newRootCommandWithRuntime(approvalsRuntime(&out, github), testBuildInfo())
	cmd.SetArgs([]string{"approvals", "--run", "30433655", "--reject", "--env", "production", "--comment", "not on a friday", "--no-tui", "--json"})

	code, err := executeCommand(cmd)
	if err != nil || code != 0 {
		t.Fatalf("reject exit = %d, err = %v\n%s", code, err, out.String())
	}
	review := github.reviews[0]
	if review.State != usecase.DeploymentRejected || review.Comment != "not on a friday" {
		t.Fatalf("reject review = %#v", review)
	}
	if !strings.Contains(out.String(), `"state": "rejected"`) {
		t.Fatalf("reject envelope = %s", out.String())
	}
}

func TestApprovalsRefusalsWriteTypedEnvelopes(t *testing.T) {
	tests := []struct {
		name string
		args []string
		kind string
	}{
		{"missing run", []string{"approvals", "--no-tui", "--json"}, "validation"},
		{"approve and reject", []string{"approvals", "--run", "1", "--approve", "--reject", "--no-tui", "--json"}, "validation"},
		{"env without verb", []string{"approvals", "--run", "1", "--env", "production", "--no-tui", "--json"}, "validation"},
		{"unknown env", []string{"approvals", "--run", "30433655", "--approve", "--env", "mars", "--no-tui", "--json"}, "validation"},
		{"not approvable", []string{"approvals", "--run", "30433655", "--approve", "--env", "staging", "--no-tui", "--json"}, "permission"},
	}
	for _, tt := range tests {
		var out bytes.Buffer
		github := &cliGitHub{pendingList: cliPendingDeployments()}
		cmd := newRootCommandWithRuntime(approvalsRuntime(&out, github), testBuildInfo())
		cmd.SetArgs(tt.args)
		code, _ := executeCommand(cmd)
		if code != 2 {
			t.Fatalf("%s exit = %d, want 2\n%s", tt.name, code, out.String())
		}
		var decoded struct {
			Accepted *bool `json:"accepted"`
			Error    *struct {
				Kind string `json:"kind"`
			} `json:"error"`
		}
		if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
			t.Fatalf("%s: invalid JSON: %v\n%s", tt.name, err, out.String())
		}
		if decoded.Accepted == nil || *decoded.Accepted {
			t.Fatalf("%s: refusal must carry accepted:false\n%s", tt.name, out.String())
		}
		if decoded.Error == nil || decoded.Error.Kind != tt.kind {
			t.Fatalf("%s: error kind = %v, want %s\n%s", tt.name, decoded.Error, tt.kind, out.String())
		}
		if len(github.reviews) != 0 {
			t.Fatalf("%s: refusal must not reach the review API", tt.name)
		}
	}
}

func TestApprovalsFakeScenariosCoverWaitingAndRefusals(t *testing.T) {
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{Stdout: &out, Stderr: &bytes.Buffer{}, Env: emptyEnv}, testBuildInfo())
	cmd.SetArgs([]string{"approvals", "--run", "30433655", "--fake-scenario", "waiting", "--no-tui", "--json"})
	code, _ := executeCommand(cmd)
	if code != 1 {
		t.Fatalf("fake waiting list exit = %d, want 1\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), `"environment": "production"`) {
		t.Fatalf("fake waiting envelope = %s", out.String())
	}

	out.Reset()
	cmd = newRootCommandWithRuntime(commandRuntime{Stdout: &out, Stderr: &bytes.Buffer{}, Env: emptyEnv}, testBuildInfo())
	cmd.SetArgs([]string{"approvals", "--run", "30433655", "--approve", "--fake-scenario", "permission", "--no-tui", "--json"})
	code, _ = executeCommand(cmd)
	if code != 2 || !strings.Contains(out.String(), `"kind": "permission"`) {
		t.Fatalf("fake permission exit = %d\n%s", code, out.String())
	}
}

func TestRunsApprovalsFlagIsOptIn(t *testing.T) {
	waiting := cliRun(909, "Deploy", model.StatusWaiting, model.ConclusionNone)
	green := cliRun(908, "CI", model.StatusCompleted, model.ConclusionSuccess)
	var out bytes.Buffer
	github := &cliGitHub{
		runs:        []model.Run{waiting, green},
		pendingList: cliPendingDeployments(),
	}
	runtime := approvalsRuntime(&out, github)

	cmd := newRootCommandWithRuntime(runtime, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--no-tui", "--json"})
	if code, _ := executeCommand(cmd); code != 3 {
		t.Fatalf("runs with waiting exit = %d, want 3 (pending)", code)
	}
	if github.listPending != 0 {
		t.Fatalf("default runs path must make zero pending-deployment calls, got %d", github.listPending)
	}

	out.Reset()
	cmd = newRootCommandWithRuntime(runtime, testBuildInfo())
	cmd.SetArgs([]string{"runs", "--approvals", "--no-tui", "--json"})
	if code, _ := executeCommand(cmd); code != 3 {
		t.Fatalf("runs --approvals exit = %d, want 3", code)
	}
	if github.listPending != 1 {
		t.Fatalf("runs --approvals must call pending deployments once (waiting runs only), got %d", github.listPending)
	}
	var decoded struct {
		Runs []struct {
			ID                  int64    `json:"id"`
			PendingEnvironments []string `json:"pending_environments"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out.String())
	}
	if len(decoded.Runs) != 2 {
		t.Fatalf("runs = %d", len(decoded.Runs))
	}
	if len(decoded.Runs[0].PendingEnvironments) != 2 || decoded.Runs[0].PendingEnvironments[0] != "production" {
		t.Fatalf("waiting run pending_environments = %#v", decoded.Runs[0].PendingEnvironments)
	}
	if len(decoded.Runs[1].PendingEnvironments) != 0 {
		t.Fatalf("completed run must not gain pending_environments: %#v", decoded.Runs[1])
	}
}

func TestDefaultTUIAppWiresApprovalsThroughGitHubPort(t *testing.T) {
	waiting := cliRun(909, "Deploy", model.StatusWaiting, model.ConclusionNone)
	github := &cliGitHub{
		runs:        []model.Run{waiting},
		pendingList: cliPendingDeployments(),
	}
	app, err := defaultTUIApp(context.Background(), commandRuntime{
		Env:    mapEnv(map[string]string{"HOUND_WELCOME": "false"}),
		IsTTY:  true,
		GitHub: github,
		Repo: &cliRepo{context: usecase.RepositoryContext{
			Repo:   "indrasvat/gh-hound",
			Branch: "main",
			Actor:  "indrasvat",
		}},
	}, tui.BuildInfo{Version: "v0.1.0"}, cliOptions{})
	if err != nil {
		t.Fatalf("defaultTUIApp returned error: %v", err)
	}

	app, handled := app.Update(tui.KeyMsg{Key: "A"})
	if !handled {
		t.Fatal("A was not handled on a waiting run")
	}
	app, settled := app.SettleLoads(2 * time.Second)
	if !settled {
		t.Fatal("approvals load did not settle")
	}
	if app.TopOverlay() != tui.OverlayApprovals {
		t.Fatalf("overlay = %q, want approvals", app.TopOverlay())
	}
	if github.listPending == 0 {
		t.Fatal("approvals overlay did not fetch through the GitHub port")
	}
	view := app.ViewSize(120, 40)
	if !strings.Contains(view, "production") {
		t.Fatalf("overlay missing live gate data:\n%s", view)
	}

	// Approve through confirm: the review must hit the port with the
	// approvable environment only.
	app, _ = app.Update(tui.KeyMsg{Key: "y"})
	_, _ = app.Update(tui.KeyMsg{Key: "y"})
	if len(github.reviews) != 1 {
		t.Fatalf("review calls = %d, want 1", len(github.reviews))
	}
	if github.reviews[0].State != usecase.DeploymentApproved || len(github.reviews[0].EnvironmentIDs) != 1 || github.reviews[0].EnvironmentIDs[0] != 7301 {
		t.Fatalf("review = %#v", github.reviews[0])
	}
}

func TestDefaultTUIAppDetailCarriesPendingEnvironmentsForWaitingRun(t *testing.T) {
	waiting := cliRun(909, "Deploy", model.StatusWaiting, model.ConclusionNone)
	github := &cliGitHub{
		runs:        []model.Run{waiting},
		jobs:        []model.Job{},
		pendingList: cliPendingDeployments(),
	}
	app, err := defaultTUIApp(context.Background(), commandRuntime{
		Env:    mapEnv(map[string]string{"HOUND_WELCOME": "false"}),
		IsTTY:  true,
		GitHub: github,
		Repo: &cliRepo{context: usecase.RepositoryContext{
			Repo:   "indrasvat/gh-hound",
			Branch: "main",
			Actor:  "indrasvat",
		}},
	}, tui.BuildInfo{Version: "v0.1.0"}, cliOptions{})
	if err != nil {
		t.Fatalf("defaultTUIApp returned error: %v", err)
	}
	app, _ = app.Update(tui.KeyMsg{Key: "enter"})
	app, settled := app.SettleLoads(2 * time.Second)
	if !settled {
		t.Fatal("detail load did not settle")
	}
	view := app.ViewSize(120, 40)
	for _, want := range []string{"Deploy gate (2)", "production", "not yours to open"} {
		if !strings.Contains(view, want) {
			t.Fatalf("detail view missing %q:\n%s", want, view)
		}
	}
}

// A hunt that times out with only held runs lost is still pending: the
// exit does not change when an unrelated sibling finishes first.
func TestLostNeedsActionIgnoresHeldRuns(t *testing.T) {
	held := cliRun(1, "Lint", model.StatusCompleted, model.ConclusionActionRequired)
	running := cliRun(2, "CI", model.StatusInProgress, model.ConclusionNone)
	red := cliRun(3, "Docs", model.StatusCompleted, model.ConclusionFailure)
	if lostNeedsAction([]model.Run{held, running}) {
		t.Fatal("a held run with a sibling still running needs action")
	}
	if !lostNeedsAction([]model.Run{held, running, red}) {
		t.Fatal("a failed sibling does not need action")
	}
	// A cancelled member is lost as before this change: exit 1.
	if !lostNeedsAction([]model.Run{running, cliRun(4, "Deploy", model.StatusCompleted, model.ConclusionCancelled)}) {
		t.Fatal("a cancelled sibling does not need action")
	}
}
