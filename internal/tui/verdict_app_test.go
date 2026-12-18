package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/indrasvat/gh-hound/internal/config"
	"github.com/indrasvat/gh-hound/internal/model"
	"github.com/indrasvat/gh-hound/internal/tui/screens/detail"
	"github.com/indrasvat/gh-hound/internal/usecase"
)

func heldRun(id int64, name string) model.Run {
	return model.Run{ID: id, RunNumber: int(id), Name: name, Event: "pull_request", HeadSHA: "a1f93c0", HeadBranch: "patch-1",
		HeadRepository: "new-dev/forge", Actor: "new-dev", FromFork: true, Status: model.StatusCompleted,
		Conclusion: model.ConclusionActionRequired, RunAttempt: 1, CreatedAt: time.Now().Add(-2 * time.Hour)}
}

type verdictAppOptions struct {
	runs     []model.Run
	handler  func(ActionRequest) (usecase.ActionResult, error)
	resolver func(context.Context, model.Run) (model.RunVerdict, error)
	canPush  bool
	jobs     []model.Job
	jobsErr  error
}

func verdictApp(o verdictAppOptions) App {
	cfg := config.Default()
	cfg.Welcome = false
	return NewApp(Options{
		Config:          cfg,
		Launch:          usecase.LaunchContext{Repo: "acme/forge", Branch: "main", Scope: usecase.LaunchScopeBranch, State: usecase.LaunchStateRuns, Runs: o.runs},
		ActionHandler:   o.handler,
		VerdictResolver: o.resolver,
		PushAccessResolver: func(context.Context) (bool, error) {
			return o.canPush, nil
		},
		DetailResolver: func(_ context.Context, run model.Run) (detail.Model, error) {
			if o.jobsErr != nil {
				return detail.Model{}, o.jobsErr
			}
			return detail.NewModel(run, o.jobs).WithRepo("acme/forge"), nil
		},
	})
}

// press sends one key and lets any load it started apply.
func press(t *testing.T, app App, key string) App {
	t.Helper()
	app, _ = app.Update(KeyMsg{Key: key})
	return settleApp(t, app)
}

func screenText(app App) string { return ansi.Strip(app.ViewSize(120, 40)) }

func approveRecorder(calls *[]ActionRequest) func(ActionRequest) (usecase.ActionResult, error) {
	return func(request ActionRequest) (usecase.ActionResult, error) {
		*calls = append(*calls, request)
		return usecase.ActionResult{Action: request.Action, Message: "2 runs approved · they start shortly"}, nil
	}
}

// A on a held fork run checks access, asks (default No), and approves
// every run held on that commit from that fork, off the key path.
func TestApproveHeldForkRunsBehindAConfirm(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls []ActionRequest
		sameSHAOtherFork := heldRun(9410, "Docs")
		sameSHAOtherFork.HeadRepository, sameSHAOtherFork.Actor = "someone-else/forge", "someone-else"
		app := verdictApp(verdictAppOptions{runs: []model.Run{heldRun(9412, "Unit tests"), heldRun(9411, "Lint"), sameSHAOtherFork}, handler: approveRecorder(&calls), canPush: true})

		app = press(t, app, "A")
		if app.TopOverlay() != OverlayConfirm || !strings.Contains(screenText(app), "approve 2 runs from @new-dev's fork? their code will run") {
			t.Fatalf("A did not ask about the 2 runs of one fork: overlay=%s\n%s", app.TopOverlay(), screenText(app))
		}
		app = press(t, app, "enter")
		if app.TopOverlay() != OverlayNone || len(calls) != 0 {
			t.Fatalf("enter approved: overlay=%s calls=%d", app.TopOverlay(), len(calls))
		}

		app = press(t, app, "A")
		app, _ = app.Update(KeyMsg{Key: "y"})
		if app.approving == nil || app.TopOverlay() != OverlayNone {
			t.Fatalf("y did not start the approval off the key path")
		}
		app = settleApproval(t, app)
		if len(calls) != 1 || len(calls[0].Held) != 2 || calls[0].Held[1].ID != 9411 {
			t.Fatalf("approve call = %+v, want one approve of #9412 and #9411", calls)
		}
		if v := screenText(app); app.TopOverlay() != OverlayNone || !strings.Contains(v, "2 runs approved") {
			t.Fatalf("after y: overlay=%s, want the success toast:\n%s", app.TopOverlay(), v)
		}
	})
}

// Without write access A says a maintainer has to approve: no confirm,
// no call.
func TestApproveWithoutWriteAccessSaysWhoCan(t *testing.T) {
	var calls []ActionRequest
	app := verdictApp(verdictAppOptions{runs: []model.Run{heldRun(9412, "Unit tests")}, handler: approveRecorder(&calls), canPush: false})
	app = press(t, app, "A")
	if app.TopOverlay() != OverlayNone || len(calls) != 0 || !strings.Contains(screenText(app), "a maintainer has to approve this") {
		t.Fatalf("overlay=%s calls=%d\n%s", app.TopOverlay(), len(calls), screenText(app))
	}
}

// The same flow from the detail view: A, then y, approves and returns
// to the list. Keys that act on a job toast instead of acting.
func TestApproveHeldForkRunFromDetail(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls []ActionRequest
		app := verdictApp(verdictAppOptions{runs: []model.Run{heldRun(9412, "Unit tests"), heldRun(9411, "Lint")}, handler: approveRecorder(&calls), canPush: true})
		app = press(t, app, "enter")
		v := screenText(app)
		if app.Route() != RouteDetail || !strings.Contains(v, "A approve and run") {
			t.Fatalf("detail does not offer A: route=%s\n%s", app.Route(), v)
		}
		if !strings.Contains(v, "o browser · y copy URL · ⎋ back · ?") || strings.Contains(v, "rerun job") {
			t.Fatalf("detail footer still offers keys that cannot help:\n%s", v)
		}
		for _, key := range []string{"r", "R", "x", "X", "w", "l", "enter"} {
			app = press(t, app, key)
			if app.Route() != RouteDetail || app.TopOverlay() != OverlayNone || len(calls) != 0 {
				t.Fatalf("%s on a held run's detail acted: route=%s overlay=%s calls=%d", key, app.Route(), app.TopOverlay(), len(calls))
			}
		}
		if !strings.Contains(screenText(app), "no job to open, rerun, cancel or watch") {
			t.Fatalf("hidden keys do not say why:\n%s", screenText(app))
		}
		app = press(t, app, "A")
		app = settleApproval(t, press(t, app, "y"))
		if len(calls) != 1 || len(calls[0].Held) != 2 || app.Route() != RouteRuns {
			t.Fatalf("y from detail: calls=%+v route=%s, want one approve and the list", calls, app.Route())
		}
	})
}

// A failed detail load leaves no jobs on screen; that proves nothing
// about whether a job ran, so the footer keeps the run's keys.
func TestFailedDetailLoadIsNoNeverRanProof(t *testing.T) {
	red := model.Run{ID: 7, RunNumber: 7, Name: "Unit tests", Event: "pull_request", FromFork: true, HeadBranch: "main",
		Status: model.StatusCompleted, Conclusion: model.ConclusionFailure, RunAttempt: 1}
	app := verdictApp(verdictAppOptions{runs: []model.Run{red}, jobsErr: errors.New("502 bad gateway")})
	app = press(t, app, "enter")
	if _, never := app.detailNeverRan(); never || app.footerScreen() == "detail_never_ran" {
		t.Fatalf("a failed load reads as never ran (footer %s)", app.footerScreen())
	}
	// Loaded and empty, the same run never ran.
	app = verdictApp(verdictAppOptions{runs: []model.Run{red}})
	app = press(t, app, "enter")
	if verdict, never := app.detailNeverRan(); !never || verdict.Reason != model.ReasonApprovalMissed {
		t.Fatalf("a loaded empty listing: verdict=%+v never=%v", verdict, never)
	}
}

// A held run that is not from a fork (a bot or agent PR) is approved on
// the web: no confirm, no API call, a toast that says so.
func TestApproveHeldBotRunPointsToTheWeb(t *testing.T) {
	bot := heldRun(9412, "Unit tests")
	bot.FromFork, bot.HeadRepository = false, ""
	var calls []ActionRequest
	app := verdictApp(verdictAppOptions{runs: []model.Run{bot}, handler: approveRecorder(&calls), canPush: true})
	app = press(t, app, "A")
	if app.TopOverlay() != OverlayNone || len(calls) != 0 || !strings.Contains(screenText(app), "approve this one on GitHub") {
		t.Fatalf("overlay=%s calls=%d\n%s", app.TopOverlay(), len(calls), screenText(app))
	}
}

// Rows the run fields cannot settle are classified off the key path;
// a failed read keeps the row failing and warns once. The filter finds
// a row by the verdict words it shows.
func TestRedRowsGetTheirVerdictInTheBackground(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		missed := model.Run{ID: 7, RunNumber: 7, Name: "Unit tests", Event: "pull_request", HeadBranch: "main", Status: model.StatusCompleted, Conclusion: model.ConclusionFailure, RunAttempt: 1}
		broken := missed
		broken.ID, broken.RunNumber = 8, 8
		release, unblock := newTestGate(t)
		resolver := func(_ context.Context, run model.Run) (model.RunVerdict, error) {
			<-release
			if run.ID == broken.ID {
				return model.RunVerdict{}, errors.New("502")
			}
			return model.RunVerdict{Verdict: model.VerdictNeverRan, Reason: model.ReasonApprovalMissed}, nil
		}
		app := verdictApp(verdictAppOptions{runs: []model.Run{missed, broken}, resolver: resolver})
		app, _ = app.Refresh()
		if !strings.Contains(screenText(app), "2 failing") {
			t.Fatalf("unread red rows do not count as failing:\n%s", screenText(app))
		}
		unblock()
		synctest.Wait()
		app, _ = app.Refresh()
		for _, want := range []string{"1 failing", "1 never ran", "missed", "could not read why a run is red"} {
			if !strings.Contains(screenText(app), want) {
				t.Fatalf("view lacks %q:\n%s", want, screenText(app))
			}
		}
		for _, key := range []string{"/", "m", "i", "s", "s", "e", "d", "enter"} {
			app, _ = app.Update(KeyMsg{Key: key})
		}
		if rows := app.runs.FilteredRuns(); len(rows) != 1 || rows[0].ID != missed.ID {
			t.Fatalf("/missed matched %d rows, want #7 only", len(rows))
		}
	})
}

func settleApproval(t *testing.T, app App) App {
	t.Helper()
	synctest.Wait()
	app, _ = app.Refresh()
	if app.approving != nil {
		t.Fatal("the approval never landed")
	}
	return settleApp(t, app)
}

// Esc while the approvals run cannot lose their outcome: GitHub
// accepted them, and the toast still says so.
func TestApprovalOutcomeSurvivesEsc(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release, unblock := newTestGate(t)
		app := verdictApp(verdictAppOptions{runs: []model.Run{heldRun(9412, "Unit tests"), heldRun(9411, "Lint")}, canPush: true,
			handler: func(request ActionRequest) (usecase.ActionResult, error) {
				<-release
				return usecase.ActionResult{Action: request.Action, Message: "2 runs approved · they start shortly"}, nil
			}})
		app = press(t, app, "A")
		app, _ = app.Update(KeyMsg{Key: "y"})
		app, _ = app.Update(KeyMsg{Key: "esc"})
		unblock()
		app = settleApproval(t, app)
		if !strings.Contains(screenText(app), "2 runs approved") {
			t.Fatalf("the approval's outcome was lost:\n%s", screenText(app))
		}
	})
}

// A key that lands just as the access check opens the confirm is not
// an answer to it: y meant "copy URL" on the screen below.
func TestAKeyArrivingWithTheConfirmDoesNotAnswerIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls []ActionRequest
		app := verdictApp(verdictAppOptions{runs: []model.Run{heldRun(9412, "Unit tests")}, handler: approveRecorder(&calls), canPush: true})
		app, _ = app.Update(KeyMsg{Key: "A"})
		synctest.Wait()
		if app.load == nil {
			t.Fatal("approval access check never started")
		}
		if done, _, _, _ := app.load.snapshot(); !done {
			t.Fatal("approval access check never finished")
		}
		app, _ = app.Update(KeyMsg{Key: "y"})
		if app.TopOverlay() != OverlayConfirm || app.approving != nil || len(calls) != 0 {
			t.Fatalf("the y that surfaced the confirm answered it: overlay=%s approving=%v", app.TopOverlay(), app.approving != nil)
		}
	})
}

// Once GitHub says the credentials cannot write here, the list stops
// offering A, and A answers at once without asking GitHub again.
func TestNoWriteAccessHidesTheApproveHint(t *testing.T) {
	lookups := 0
	cfg := config.Default()
	cfg.Welcome = false
	app := NewApp(Options{
		Config: cfg,
		Launch: usecase.LaunchContext{Repo: "acme/forge", Branch: "main", Scope: usecase.LaunchScopeBranch, State: usecase.LaunchStateRuns, Runs: []model.Run{heldRun(9412, "Unit tests")}},
		PushAccessResolver: func(context.Context) (bool, error) {
			lookups++
			return false, nil
		},
	})
	if !strings.Contains(screenText(app), "A approve") {
		t.Fatalf("the hint is missing before the check:\n%s", screenText(app))
	}
	app = press(t, app, "A")
	app = press(t, app, "esc")
	if strings.Contains(screenText(app), "A approve") {
		t.Fatalf("the list still offers A after GitHub said no:\n%s", screenText(app))
	}
	app = press(t, app, "A")
	if lookups != 1 || !strings.Contains(screenText(app), "a maintainer has to approve this") {
		t.Fatalf("lookups = %d, want one; second A:\n%s", lookups, screenText(app))
	}
}

// A second A while the approvals run says so instead of asking again
// about runs that may already be approved.
func TestASecondAWhileApprovingDoesNotAskAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release, unblock := newTestGate(t)
		app := verdictApp(verdictAppOptions{runs: []model.Run{heldRun(9412, "Unit tests"), heldRun(9411, "Lint")}, canPush: true,
			handler: func(request ActionRequest) (usecase.ActionResult, error) {
				<-release
				return usecase.ActionResult{Action: request.Action, Message: "2 runs approved · they start shortly"}, nil
			}})
		app = press(t, app, "A")
		app, _ = app.Update(KeyMsg{Key: "y"})
		app = press(t, app, "A")
		if app.TopOverlay() == OverlayConfirm || !strings.Contains(screenText(app), "an approval is still running") {
			t.Fatalf("second A: overlay=%s\n%s", app.TopOverlay(), screenText(app))
		}
		unblock()
		settleApproval(t, app)
	})
}

// The access check landing while another question is open must not
// replace it: the y meant for that question would approve a fork run.
func TestAccessCheckNeverReplacesAnOpenConfirm(t *testing.T) {
	var calls []ActionRequest
	release := make(chan struct{})
	cfg := config.Default()
	cfg.Welcome = false
	red := model.Run{ID: 5, RunNumber: 5, Name: "CI", Event: "push", HeadBranch: "main", Status: model.StatusCompleted, Conclusion: model.ConclusionFailure, RunAttempt: 1}
	app := NewApp(Options{
		Config: cfg,
		Launch: usecase.LaunchContext{Repo: "acme/forge", Branch: "main", Scope: usecase.LaunchScopeBranch, State: usecase.LaunchStateRuns, Runs: []model.Run{heldRun(9412, "Unit tests"), red}},
		PushAccessResolver: func(context.Context) (bool, error) {
			<-release
			return true, nil
		},
		ActionHandler: approveRecorder(&calls),
	})
	app, _ = app.Update(KeyMsg{Key: "A"})
	app, _ = app.Update(KeyMsg{Key: "j"})
	app, _ = app.Update(KeyMsg{Key: "r"})
	if app.TopOverlay() != OverlayConfirm {
		t.Fatalf("r did not ask to rerun: overlay=%s", app.TopOverlay())
	}
	close(release)
	app = settleApp(t, app)
	if !strings.Contains(screenText(app), "rerun") || strings.Contains(screenText(app), "approve 1 run") || strings.Contains(screenText(app), "approve this run from") {
		t.Fatalf("the access check replaced the rerun question:\n%s", screenText(app))
	}
	_, _ = app.Update(KeyMsg{Key: "y"})
	for _, call := range calls {
		if call.Action == usecase.ActionApproveRun {
			t.Fatalf("y on the rerun question approved a fork run: %+v", calls)
		}
	}
}

// Only an Esc is held back when an approval's outcome lands with it:
// any other key (a j, a character typed into a form) still acts.
func TestApprovalLandingKeepsOtherKeys(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls []ActionRequest
		app := verdictApp(verdictAppOptions{runs: []model.Run{heldRun(9412, "Unit tests"), heldRun(9411, "Lint")}, handler: approveRecorder(&calls), canPush: true})
		app = press(t, app, "A")
		app, _ = app.Update(KeyMsg{Key: "y"})
		synctest.Wait()
		if app.approving == nil {
			t.Fatal("approval never started")
		}
		app.approving.mu.Lock()
		done := app.approving.done
		app.approving.mu.Unlock()
		if !done {
			t.Fatal("approval never finished")
		}
		before := app.runs.Selected
		app, _ = app.Update(KeyMsg{Key: "j"})
		if app.runs.Selected == before || app.approving != nil {
			t.Fatalf("j with the landing outcome: selected %d → %d, approving=%v", before, app.runs.Selected, app.approving != nil)
		}
	})
}
