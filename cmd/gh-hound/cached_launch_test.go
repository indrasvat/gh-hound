package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/indrasvat/gh-hound/internal/model"
	"github.com/indrasvat/gh-hound/internal/tui"
	"github.com/indrasvat/gh-hound/internal/usecase"
)

func TestCachedTUILaunchPaintsBeforeRefresh(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	github := &cachedLaunchGitHub{
		cached:  cliRun(911, "Cached workflow", model.StatusInProgress, model.ConclusionNone),
		fresh:   cliRun(911, "Refreshed workflow", model.StatusCompleted, model.ConclusionSuccess),
		began:   make(chan struct{}, 1),
		release: make(chan struct{}),
	}
	app, err := defaultTUIApp(ctx, commandRuntime{
		Env:    mapEnv(map[string]string{"HOUND_WELCOME": "false"}),
		GitHub: github,
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "example/ci", Branch: "main"}},
	}, tui.BuildInfo{Version: "test"}, cliOptions{All: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { app.Shutdown() }()
	if view := app.ViewSize(120, 40); !strings.Contains(view, "Cached workflow") || !strings.Contains(view, "1 stale") {
		t.Fatalf("first frame did not show the unconfirmed cached run:\n%s", view)
	}
	select {
	case <-github.began:
	case <-ctx.Done():
		t.Fatal("no refresh started while cached rows were on screen")
	}
	app, handled := app.Update(tui.KeyMsg{Key: "?"})
	if !handled {
		t.Fatal("keypress was not handled while the refresh was running")
	}
	app, _ = app.Update(tui.KeyMsg{Key: "esc"})
	close(github.release)
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for !strings.Contains(app.ViewSize(120, 40), "Refreshed workflow") {
		select {
		case <-ctx.Done():
			t.Fatalf("refresh never replaced the cached row:\n%s", app.ViewSize(120, 40))
		case <-ticker.C:
			app, _ = app.Refresh()
		}
	}
}

type cachedLaunchGitHub struct {
	cliGitHub
	cached  model.Run
	fresh   model.Run
	began   chan struct{}
	release chan struct{}
}

func (g *cachedLaunchGitHub) CachedRuns(context.Context, usecase.RunFilter) ([]model.Run, bool) {
	return []model.Run{g.cached}, true
}

func (g *cachedLaunchGitHub) ListRuns(ctx context.Context, filter usecase.RunFilter) ([]model.Run, error) {
	select {
	case g.began <- struct{}{}:
	default:
	}
	select {
	case <-g.release:
		return []model.Run{g.fresh}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
