package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/indrasvat/gh-hound/internal/model"
	"github.com/indrasvat/gh-hound/internal/theme"
	"github.com/indrasvat/gh-hound/internal/tui"
	"github.com/indrasvat/gh-hound/internal/usecase"
)

func defaultTUIApp(ctx context.Context, runtime commandRuntime, build tui.BuildInfo, options cliOptions) (tui.App, error) {
	cfg, keymap, err := tuiConfig(runtime.Env)
	if err != nil {
		return tui.App{}, err
	}
	return buildTUIApp(ctx, runtime, options, tui.Options{
		Config: cfg, Keymap: keymap, Palette: options.palette, Build: build,
	})
}

type syncBuffer struct {
	mu      sync.Mutex
	buf     bytes.Buffer
	changed chan struct{}
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n, err := b.buf.Write(p)
	if b.changed != nil {
		close(b.changed)
		b.changed = nil
	}
	return n, err
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// blockedGitHub holds every runs listing until release closes, like a
// slow network under a live launch.
type blockedGitHub struct {
	*cliGitHub
	release chan struct{}
	started chan struct{}
}

func (g blockedGitHub) ListRuns(ctx context.Context, filter usecase.RunFilter) ([]model.Run, error) {
	select {
	case g.started <- struct{}{}:
	default:
	}
	select {
	case <-g.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return g.cliGitHub.ListRuns(ctx, filter)
}

func startBlockedTUI(t *testing.T) (*syncBuffer, io.Writer, blockedGitHub, <-chan error) {
	t.Helper()
	return startBlockedTUIWithEnv(t, map[string]string{"HOUND_WELCOME": "false"})
}

func startBlockedTUIWithEnv(t *testing.T, env map[string]string) (*syncBuffer, io.Writer, blockedGitHub, <-chan error) {
	t.Helper()
	out := &syncBuffer{}
	stdin, keys := io.Pipe()
	t.Cleanup(func() { _ = keys.Close() })
	github := blockedGitHub{
		cliGitHub: &cliGitHub{runs: []model.Run{cliRun(910, "CI", model.StatusCompleted, model.ConclusionFailure)}},
		release:   make(chan struct{}),
		started:   make(chan struct{}, 1),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() {
		done <- runTUI(ctx, commandRuntime{
			Stdout: out,
			Stderr: io.Discard,
			Stdin:  stdin,
			Env:    mapEnv(env),
			IsTTY:  true,
			GitHub: github,
			Repo: &cliRepo{context: usecase.RepositoryContext{
				Repo: "indrasvat/gh-hound", Branch: "main", Actor: "indrasvat",
			}},
		}, buildInfo{Version: "test"}, cliOptions{Repo: "indrasvat/gh-hound"})
	}()
	return out, keys, github, done
}

func waitForRunsRequest(t *testing.T, github blockedGitHub) {
	t.Helper()
	select {
	case <-github.started:
	case <-time.After(time.Second):
		t.Fatal("launch never requested runs")
	}
}

func TestWelcomePaintsBeforeLaunchRequestsRuns(t *testing.T) {
	out, _, github, _ := startBlockedTUIWithEnv(t, map[string]string{"XDG_STATE_HOME": t.TempDir()})
	waitForRunsRequest(t, github)
	frame := ansi.Strip(out.String())
	if !strings.Contains(frame, "Press Enter to continue") || strings.Contains(frame, "picking up the scent") {
		t.Fatalf("launch requested runs before painting the welcome banner:\n%s", frame)
	}
}

func TestWelcomeEnterThenQuitReplayWhileLaunchBuilds(t *testing.T) {
	out, keys, github, done := startBlockedTUIWithEnv(t, map[string]string{"XDG_STATE_HOME": t.TempDir()})
	waitForRunsRequest(t, github)
	waitForOutput(t, out, "Press Enter to continue")
	if _, err := io.WriteString(keys, "\rq"); err != nil {
		t.Fatal(err)
	}
	waitForOutput(t, out, "picking up the scent")
	select {
	case err := <-done:
		t.Fatalf("quit ran before the build was ready: %v", err)
	default:
	}
	close(github.release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runTUI err = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("queued quit did not run after Enter")
	}
	frame := ansi.Strip(out.String())
	if frames := strings.Count(frame, "Press Enter to continue"); frames != 1 {
		t.Fatalf("showed the welcome prompt %d times:\n%s", frames, frame)
	}
	if !strings.Contains(frame, "#910") {
		t.Fatalf("queued Enter did not reach the resolved runs:\n%s", frame)
	}
}

func TestWelcomeFirstRunLabelIsPersisted(t *testing.T) {
	env := map[string]string{"XDG_STATE_HOME": t.TempDir()}
	for launch := 1; launch <= 2; launch++ {
		out, keys, github, done := startBlockedTUIWithEnv(t, env)
		waitForRunsRequest(t, github)
		close(github.release)
		waitForOutput(t, out, "Press Enter to continue")
		frame := ansi.Strip(out.String())
		if first := strings.Contains(frame, "welcome · first run"); first != (launch == 1) {
			t.Errorf("launch %d showed first run = %v:\n%s", launch, first, frame)
		}
		if _, err := io.WriteString(keys, "\x03"); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatalf("runTUI err = %v", err)
		}
	}
}

func TestWelcomeHelpCanQuitBeforeLaunchFinishes(t *testing.T) {
	out, keys, github, done := startBlockedTUIWithEnv(t, map[string]string{"XDG_STATE_HOME": t.TempDir()})
	waitForRunsRequest(t, github)
	if _, err := io.WriteString(keys, "?q"); err != nil {
		t.Fatal(err)
	}
	waitForOutput(t, out, "help · gh hound")
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runTUI err = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("quit from welcome help waited for the network build")
	}
}

func TestWelcomePaletteDefersActionsUntilTheLaunchIsReady(t *testing.T) {
	out, keys, github, _ := startBlockedTUIWithEnv(t, map[string]string{"XDG_STATE_HOME": t.TempDir()})
	waitForRunsRequest(t, github)
	if _, err := io.WriteString(keys, ":diff\r"); err != nil {
		t.Fatal(err)
	}
	waitForOutput(t, out, "picking up the scent")
	if strings.Contains(ansi.Strip(out.String()), "no run selected") {
		t.Fatal("palette action ran against the preview's empty runs list")
	}
}

func TestWelcomeLoadingUsesTheThemeVisibleBeforeEnter(t *testing.T) {
	for name, typed := range map[string]string{"shortcut": "T\r", "palette": ":theme\r\r"} {
		t.Run(name, func(t *testing.T) {
			out, keys, github, _ := startBlockedTUIWithEnv(t, map[string]string{
				"XDG_STATE_HOME": t.TempDir(), "TERM": "xterm-256color", "COLORTERM": "truecolor",
			})
			waitForRunsRequest(t, github)
			if _, err := io.WriteString(keys, typed); err != nil {
				t.Fatal(err)
			}
			waitForOutput(t, out, "picking up the scent")
			boneLabel := lipgloss.NewStyle().Foreground(lipgloss.Color(theme.ForMode(theme.ModeBone).Muted)).
				Render(" picking up the scent…")
			if !strings.Contains(out.String(), boneLabel) {
				t.Fatal("the loading frame used the theme from before the toggle")
			}
		})
	}
}

func waitForOutput(t *testing.T, out *syncBuffer, want string) {
	t.Helper()
	timeout := time.After(2 * time.Second)
	for {
		out.mu.Lock()
		visible := ansi.Strip(out.buf.String())
		if out.changed == nil {
			out.changed = make(chan struct{})
		}
		changed := out.changed
		out.mu.Unlock()
		if strings.Contains(visible, want) {
			return
		}
		select {
		case <-changed:
		case <-timeout:
			t.Fatalf("output never showed %q:\n%s", want, ansi.Strip(out.String()))
		}
	}
}

func TestLiveLaunchPaintsBeforeTheRunsLoadAndKeepsTypedKeys(t *testing.T) {
	out, keys, github, done := startBlockedTUI(t)
	waitForOutput(t, out, "hound indrasvat/gh-hound")
	waitForOutput(t, out, "picking up the scent")
	if _, err := io.WriteString(keys, "?"); err != nil {
		t.Fatal(err)
	}
	close(github.release)
	waitForOutput(t, out, "help · gh hound")
	if _, err := io.WriteString(keys, "\x03"); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("runTUI err = %v", err)
	}
}

func TestCtrlCQuitsWhileTheLaunchIsStillLoading(t *testing.T) {
	for _, welcome := range []string{"true", "false"} {
		t.Run("welcome="+welcome, func(t *testing.T) {
			_, keys, github, done := startBlockedTUIWithEnv(t, map[string]string{
				"HOUND_WELCOME": welcome, "XDG_STATE_HOME": t.TempDir(),
			})
			waitForRunsRequest(t, github)
			if _, err := io.WriteString(keys, "\x03"); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("runTUI err = %v", err)
				}
			case <-time.After(time.Second):
				t.Fatal("ctrl+c did not quit while the launch was loading")
			}
		})
	}
}

// filterGitHub releases the launch listing on release and holds every
// status:success listing (a replayed filter) until its load is cancelled.
type filterGitHub struct {
	blockedGitHub
	filtered  chan struct{}
	cancelled chan struct{}
}

func (g filterGitHub) ListRuns(ctx context.Context, filter usecase.RunFilter) ([]model.Run, error) {
	if filter.Status != "success" {
		return g.blockedGitHub.ListRuns(ctx, filter)
	}
	close(g.filtered)
	<-ctx.Done()
	close(g.cancelled)
	return nil, ctx.Err()
}

func runFilteredLaunch(t *testing.T, typed string, closeInput bool) filterGitHub {
	t.Helper()
	out := &syncBuffer{}
	stdin, keys := io.Pipe()
	defer func() { _ = keys.Close() }()
	github := filterGitHub{
		blockedGitHub: blockedGitHub{
			cliGitHub: &cliGitHub{runs: []model.Run{cliRun(910, "CI", model.StatusCompleted, model.ConclusionFailure)}},
			release:   make(chan struct{}),
		},
		filtered:  make(chan struct{}),
		cancelled: make(chan struct{}),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	processed := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		done <- runTUI(ctx, commandRuntime{
			Stdout: out, Stderr: io.Discard, Stdin: stdin, IsTTY: true,
			startupInputProcessed: func(event keyEvent) {
				if (closeInput && errors.Is(event.err, io.EOF)) || (!closeInput && event.key == "enter") {
					processed <- struct{}{}
				}
			},
			Env:    mapEnv(map[string]string{"HOUND_WELCOME": "false"}),
			GitHub: github,
			Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "indrasvat/gh-hound", Branch: "main"}},
		}, buildInfo{Version: "test"}, cliOptions{})
	}()
	waitForOutput(t, out, "picking up the scent")
	if _, err := io.WriteString(keys, typed); err != nil {
		t.Fatal(err)
	}
	if closeInput {
		_ = keys.Close()
	}
	select {
	case <-processed:
	case err := <-done:
		t.Fatalf("startup exited before consuming the input: %v", err)
	case <-ctx.Done():
		t.Fatal("startup did not consume the input")
	}
	close(github.release)
	if err := <-done; err != nil {
		t.Fatalf("runTUI err = %v", err)
	}
	return github
}

func TestKeysTypedAfterAQuitAreNotReplayed(t *testing.T) {
	github := runFilteredLaunch(t, "jq/status:success\r", false)
	select {
	case <-github.filtered:
		t.Fatal("a filter typed after q ran anyway")
	default:
	}
}

func TestEOFDuringStartupStillCancelsReplayedLoads(t *testing.T) {
	github := runFilteredLaunch(t, "/status:success\r", true)
	for name, ch := range map[string]chan struct{}{"started": github.filtered, "cancelled": github.cancelled} {
		select {
		case <-ch:
		case <-time.After(time.Second):
			t.Fatalf("the replayed filter's load was never %s", name)
		}
	}
}

// q as the first key would quit on every launch route once replayed,
// so it quits at once instead of waiting for the launch.
func TestQAsTheFirstKeyQuitsWhileTheLaunchIsLoading(t *testing.T) {
	out, keys, _, done := startBlockedTUI(t)
	waitForOutput(t, out, "hound")
	if _, err := io.WriteString(keys, "q"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runTUI err = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("q did not quit while the launch was loading")
	}
}
