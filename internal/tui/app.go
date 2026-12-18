package tui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/indrasvat/gh-hound/internal/config"
	"github.com/indrasvat/gh-hound/internal/logs"
	"github.com/indrasvat/gh-hound/internal/model"
	"github.com/indrasvat/gh-hound/internal/numfmt"
	"github.com/indrasvat/gh-hound/internal/theme"
	"github.com/indrasvat/gh-hound/internal/tui/banner"
	"github.com/indrasvat/gh-hound/internal/tui/icons"
	"github.com/indrasvat/gh-hound/internal/tui/keys"
	"github.com/indrasvat/gh-hound/internal/tui/overlay/approvals"
	"github.com/indrasvat/gh-hound/internal/tui/overlay/confirm"
	"github.com/indrasvat/gh-hound/internal/tui/overlay/help"
	"github.com/indrasvat/gh-hound/internal/tui/overlay/palette"
	"github.com/indrasvat/gh-hound/internal/tui/overlay/timejump"
	"github.com/indrasvat/gh-hound/internal/tui/screens/caches"
	"github.com/indrasvat/gh-hound/internal/tui/screens/detail"
	diffscreen "github.com/indrasvat/gh-hound/internal/tui/screens/diff"
	"github.com/indrasvat/gh-hound/internal/tui/screens/dispatch"
	"github.com/indrasvat/gh-hound/internal/tui/screens/empty"
	"github.com/indrasvat/gh-hound/internal/tui/screens/failure"
	flakesscreen "github.com/indrasvat/gh-hound/internal/tui/screens/flakes"
	logscreen "github.com/indrasvat/gh-hound/internal/tui/screens/log"
	queuescreen "github.com/indrasvat/gh-hound/internal/tui/screens/queue"
	"github.com/indrasvat/gh-hound/internal/tui/screens/runs"
	"github.com/indrasvat/gh-hound/internal/tui/screens/watch"
	"github.com/indrasvat/gh-hound/internal/tui/screens/welcome"
	workflowsscreen "github.com/indrasvat/gh-hound/internal/tui/screens/workflows"
	"github.com/indrasvat/gh-hound/internal/tui/toast"
	"github.com/indrasvat/gh-hound/internal/usecase"
)

type BuildInfo = banner.BuildInfo

type Route string

const (
	RouteWelcome    Route = "welcome"
	RouteRuns       Route = "runs"
	RouteDetail     Route = "detail"
	RouteFailure    Route = "failure"
	RouteLog        Route = "log"
	RouteWatch      Route = "watch"
	RouteWatchBoard Route = "watch_board"
	RouteDispatch   Route = "dispatch"
	RouteDiff       Route = "diff"
	RouteFlakes     Route = "flakes"
	RouteCaches     Route = "caches"
	RouteQueue      Route = "queue"
	RouteWorkflows  Route = "workflows"
)

type Overlay string

const (
	OverlayNone      Overlay = ""
	OverlayHelp      Overlay = "help"
	OverlayPalette   Overlay = "palette"
	OverlayConfirm   Overlay = "confirm"
	OverlayTimeJump  Overlay = "time_jump"
	OverlayApprovals Overlay = "approvals"
)

type KeyMsg struct {
	Key string
}

type Options struct {
	Config config.Config
	// Keymap is Config.Keybindings, validated (keys.NewKeymap).
	Keymap keys.Keymap
	// Palette is what the terminal can show; the theme picks its fills
	// for it (theme.Theme.For).
	Palette        theme.Palette
	Build          BuildInfo
	FirstWelcome   bool
	Launch         usecase.LaunchContext
	DetailResolver func(context.Context, model.Run) (detail.Model, error)
	RunsResolver   func(context.Context, usecase.RunFilter) ([]model.Run, error)
	// ViewerResolver reports the authenticated login (GET /user) for
	// the header identity and actor:@me. Nil means @me cannot resolve.
	ViewerResolver            func(context.Context) (string, error)
	FailureResolver           func(context.Context, model.Run, model.Job) (failure.Model, logscreen.Model, error)
	LogResolver               func(context.Context, model.Run, model.Job, func(read, total int64)) (logscreen.Model, error)
	WatchResolver             func(context.Context, model.Run) (watch.Model, error)
	PackResolver              func(context.Context, usecase.PackState) (usecase.PackState, error)
	DispatchAttachResolver    func(ctx context.Context, workflowID, ref string, since time.Time) (model.Run, error)
	RerunAttachResolver       func(context.Context, model.Run) (model.Run, error)
	DispatchResolver          func(context.Context) (dispatch.Model, error)
	DispatchWorkflowsResolver func(context.Context) ([]dispatch.Workflow, error)
	DiffResolver              func(context.Context, model.Run) (usecase.RegressionVerdict, error)
	FlakesResolver            func(context.Context, model.Run) (usecase.FlakeReport, error)
	PaceResolver              func(context.Context, model.Run) (usecase.PaceBaseline, error)
	// PaceJobResolver builds a run's job and step baseline on its run
	// baseline (the detail view).
	PaceJobResolver func(context.Context, model.Run, usecase.PaceBaseline) (usecase.PaceJobBaseline, error)
	// VerdictResolver reads a red run's jobs to say why it is red, for
	// runs whose fields do not settle it.
	VerdictResolver func(context.Context, model.Run) (model.RunVerdict, error)
	// PushAccessResolver says whether the credentials can write to the
	// repo, which approving a held fork run needs.
	PushAccessResolver func(context.Context) (bool, error)
	// RunRefresher re-reads one run by ID: the runs poll uses it for
	// unfinished rows that have slid past page 1.
	RunRefresher       func(context.Context, int64) (model.Run, error)
	QueueResolver      func(context.Context, model.Run) (model.ConcurrencyReport, error)
	WorkflowsResolver  func(context.Context) ([]model.Workflow, error)
	RunsMetadata       func() (usecase.RequestMeta, bool)
	LogRefetchNotice   func(int64) (usecase.LogRefetchNotice, bool)
	ActionHandler      func(ActionRequest) (usecase.ActionResult, error)
	ApprovalsResolver  func(context.Context, model.Run) ([]model.PendingDeployment, error)
	ArtifactsResolver  func(model.Run) ([]model.Artifact, error)
	ArtifactDownloader func(artifact model.Artifact, destDir string, force bool, onProgress func(usecase.DownloadProgress)) (usecase.DownloadResult, error)
	// ArtifactDir is the absolute download root artifacts extract
	// into. The app displays it (confirm modal, completion state);
	// the downloader closure must extract into the same directory.
	ArtifactDir    string
	CachesResolver func(context.Context) (caches.Data, error)
	CacheDeleter   func(context.Context, CacheDeleteRequest) (int, error)
	OpenURL        func(string) error
	CopyText       func(string) error
}

// CacheDeleteRequest is the app's eviction intent: by ID (one cache)
// or by key (every cache sharing it). Exactly one field is set.
type CacheDeleteRequest struct {
	ID  int64
	Key string
}

type ActionRequest struct {
	Action   usecase.Action
	Run      model.Run
	Job      model.Job
	Workflow dispatch.Workflow
	Dispatch usecase.DispatchRequest
	Debug    bool
	// Environments and Comment carry deployment-review intent for the
	// approve/reject actions.
	Environments []string
	Comment      string
	// Held are the runs an approve-run action lets start: Run and the
	// other loaded runs held on its commit.
	Held []model.Run
}

type App struct {
	config            config.Config
	keymap            keys.Keymap
	colors            theme.Palette
	build             BuildInfo
	theme             theme.Theme
	routes            []Route
	viewportHeight    int
	viewportWidth     int
	overlays          []Overlay
	inputMode         bool
	quit              bool
	firstWelcome      bool
	welcomeDismissed  bool
	refreshCount      int
	pollInterval      time.Duration
	launchRoute       Route
	runs              runs.Model
	detail            detail.Model
	failure           failure.Model
	log               logscreen.Model
	failureLog        logscreen.Model
	watch             watch.Model
	board             watch.Board
	dispatch          dispatch.Model
	diff              diffscreen.Model
	flakes            flakesscreen.Model
	queue             queuescreen.Model
	workflows         workflowsscreen.Model
	palette           palette.Model
	approvals         approvals.Model
	confirm           confirm.Model
	toasts            toast.Model
	runsMeta          usecase.RequestMeta
	dispatchWorkflows []dispatch.Workflow
	pendingAction     *pendingAction
	routeErrors       map[Route]string
	detailResolver    func(context.Context, model.Run) (detail.Model, error)
	// detailGen counts detail opens: a poll for an earlier opening of
	// the same run never lands on a later one.
	detailGen int
	// detailLoaded is set once this opening has had a successful
	// answer: until then a poll retries even a finished run.
	detailLoaded bool
	runsResolver func(context.Context, usecase.RunFilter) ([]model.Run, error)
	viewer       *viewerCache
	// runsGen increments on every applied runs query; a load result
	// for an older generation is dropped, never shown.
	runsGen int
	// runsRevert is the query and scope whose rows were on screen when
	// the pending reload started; Esc cancelling it goes back there.
	runsRevert                *runsView
	failureResolver           func(context.Context, model.Run, model.Job) (failure.Model, logscreen.Model, error)
	logResolver               func(context.Context, model.Run, model.Job, func(read, total int64)) (logscreen.Model, error)
	watchResolver             func(context.Context, model.Run) (watch.Model, error)
	packResolver              func(context.Context, usecase.PackState) (usecase.PackState, error)
	dispatchAttachResolver    func(ctx context.Context, workflowID, ref string, since time.Time) (model.Run, error)
	rerunAttachResolver       func(context.Context, model.Run) (model.Run, error)
	dispatchResolver          func(context.Context) (dispatch.Model, error)
	dispatchWorkflowsResolver func(context.Context) ([]dispatch.Workflow, error)
	diffResolver              func(context.Context, model.Run) (usecase.RegressionVerdict, error)
	flakesResolver            func(context.Context, model.Run) (usecase.FlakeReport, error)
	queueResolver             func(context.Context, model.Run) (model.ConcurrencyReport, error)
	// flakeReports caches verdicts per (workflow, branch) for the
	// session; rerun mutations invalidate it so new attempts re-score.
	flakeReports map[string]usecase.FlakeReport
	flakesFetch  *flakesFetchState
	// Pace baselines per repo|workflow|branch|event for the session;
	// paceFailed holds keys whose fetch failed, retried after paceTTL.
	paceResolver  func(context.Context, model.Run) (usecase.PaceBaseline, error)
	paceBaselines map[string]paceEntry
	// paceJobs holds job baselines per workflow key and judged run.
	paceJobResolver func(context.Context, model.Run, usecase.PaceBaseline) (usecase.PaceJobBaseline, error)
	paceJobs        map[string]paceJobEntry
	paceFailed      map[string]time.Time
	paceFetch       *paceFetchState
	// Verdicts of red runs per attempt, read from their jobs.
	verdictResolver func(context.Context, model.Run) (model.RunVerdict, error)
	verdicts        map[verdictKey]model.RunVerdict
	verdictFailed   map[verdictKey]time.Time
	verdictFetch    *verdictFetchState
	verdictWarned   bool
	// pushAccessResolver checks write access before the approve confirm.
	pushAccessResolver func(context.Context) (bool, error)
	approving          *approveState
	pushAccess         pushAccessState
	// runRefresher re-reads unfinished rows the page-1 poll no longer
	// returns; runsConfirmed is when a fetch last returned each run's
	// snapshot, runsTried when one was last asked for.
	runRefresher  func(context.Context, int64) (model.Run, error)
	runsConfirmed map[int64]runConfirmation
	runsTried     map[int64]time.Time
	// paceHidden is the session's p toggle; paceWarned keeps the
	// unavailable toast to one per session (a rate-limited hour would
	// otherwise stack one per workflow).
	paceHidden         bool
	paceWarned         bool
	flakePanelRun      model.Run
	workflowsResolver  func(context.Context) ([]model.Workflow, error)
	runsMetadata       func() (usecase.RequestMeta, bool)
	logRefetchNotice   func(int64) (usecase.LogRefetchNotice, bool)
	actionHandler      func(ActionRequest) (usecase.ActionResult, error)
	approvalsResolver  func(context.Context, model.Run) ([]model.PendingDeployment, error)
	artifactsResolver  func(model.Run) ([]model.Artifact, error)
	artifactDownloader func(model.Artifact, string, bool, func(usecase.DownloadProgress)) (usecase.DownloadResult, error)
	artifactDir        string
	artifactsFetch     *artifactsFetchState
	artifactDownload   *artifactDownloadState
	pendingDownload    *model.Artifact
	// pendingDownloadForce marks the queued confirm as an overwrite
	// retry (destination already exists).
	pendingDownloadForce bool
	caches               caches.Model
	cachesResolver       func(context.Context) (caches.Data, error)
	cacheDeleter         func(context.Context, CacheDeleteRequest) (int, error)
	pendingCacheDelete   *CacheDeleteRequest
	timeJump             timejump.Model
	lastToastTick        time.Time
	openURL              func(string) error
	copyText             func(string) error
	load                 *pendingLoad
	tickPoll             *tickPollState
	lastPollStart        time.Time
}

// startLoad runs work off the paint path and records the app's single
// in-flight fetch. Starting a new load supersedes the old one by
// pointer replacement; the orphaned goroutine's result can never
// apply. work returns the apply closure that folds the result (or its
// error handling) into the App at drain time.
func (a App) startLoad(kind loadKind, label string, work func(ctx context.Context) func(App) App) App {
	return a.startLoadProgress(kind, label, func(ctx context.Context, _ func(int64, int64)) func(App) App {
		return work(ctx)
	})
}

// loadBlocked reports whether starting a load of the given kind must
// be refused: a DIFFERENT kind is already in flight. Same-kind loads
// supersede (f-cycle, opening another run's detail), but a cross-kind
// open would cancel work whose result the abandoned route still needs
// — escape back and it would be a stuck skeleton.
func (a App) loadBlocked(kind loadKind) bool {
	return a.load != nil && a.load.kind != kind
}

// startLoadProgress is startLoad for fetches that can report byte
// progress and honor cancellation; work receives a per-load context
// (cancelled on esc or supersession) and the progress callback.
func (a App) startLoadProgress(kind loadKind, label string, work func(ctx context.Context, progress func(read, total int64)) func(App) App) App {
	if a.loadBlocked(kind) {
		// Backstop: intent sites guard with loadBlocked before pushing
		// routes; refusing here keeps the single-slot invariant even if
		// a future call site forgets.
		return a
	}
	if prev := a.load; prev != nil && prev.cancel != nil {
		// Superseded work must stop burning the serial queue, not just
		// lose its seat at the table.
		prev.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	state := &pendingLoad{kind: kind, label: label, started: time.Now(), cancel: cancel}
	a.load = state
	go func() {
		state.finish(work(ctx, state.progress))
	}()
	return a
}

// drainLoad applies a completed load, or reports an animation frame is
// due while the spinner is visible. Inside the grace window it stays
// quiet so sub-100ms fetches never flash.
func (a App) drainLoad() (App, bool) {
	load := a.load
	if load == nil {
		return a, false
	}
	done, apply, _, _ := load.snapshot()
	if !done {
		return a, time.Since(load.started) >= loadGraceDelay
	}
	a.load = nil
	if apply != nil {
		a = apply(a)
	}
	return a, true
}

// SettleLoads blocks until the pending load (and any load it chains
// into) has applied, or the timeout passes. It exists for tests and
// deterministic fixtures only — the interactive loop drains on poll
// ticks and must never call it.
func (a App) SettleLoads(timeout time.Duration) (App, bool) {
	deadline := time.Now().Add(timeout)
	for a.load != nil {
		done, _, _, _ := a.load.snapshot()
		if done {
			a, _ = a.drainLoad()
			continue
		}
		if time.Now().After(deadline) {
			return a, false
		}
		time.Sleep(time.Millisecond)
	}
	for a.tickPoll != nil {
		if a.tickPoll.ready() {
			a, _ = a.drainTickPoll()
			continue
		}
		if time.Now().After(deadline) {
			return a, false
		}
		time.Sleep(time.Millisecond)
	}
	return a, true
}

// runsView is an applied runs query in a scope, with the reason it
// had no rows if it had failed.
type runsView struct {
	filter     string
	scope      usecase.LaunchScope
	queryError string
}

// tickPollState carries a background route poll — the runs list, the
// single-run watch, or the hunt board — off the event loop. Before
// Task 28 these resolvers ran synchronously inside Refresh, so a slow
// poll stalled the very next keystroke; now the fetch runs in a
// goroutine and its apply closure folds in on a later tick or keypress
// drain. Pointer-held so goroutine completion survives App value
// copies. One poll at a time: startTickPoll refuses to start a second.
type tickPollState struct {
	mu sync.Mutex
	// route + identity fingerprint the surface this poll was started
	// for. A result is applied only if BOTH still match at drain time,
	// so a poll started before a scope toggle / board switch / route
	// change can never fold into the surface that replaced it.
	route    Route
	identity string
	cancel   context.CancelFunc
	apply    func(App) App
	done     bool
}

func (s *tickPollState) ready() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.done
}

// pollIdentity fingerprints a pollable surface's current request shape.
// Two polls with the same route+identity fetch the same thing; a change
// here (scope toggle, filter edit, board switch, watched run) makes any
// in-flight poll stale.
func (a App) pollIdentity(route Route) string {
	switch route {
	case RouteRuns:
		return fmt.Sprintf("runs|%s|%s", a.runs.Context.Scope, a.runs.Filter)
	case RouteDetail:
		return fmt.Sprintf("detail|%d|%d", a.detail.Run.ID, a.detailGen)
	case RouteWatch:
		return fmt.Sprintf("watch|%d", a.watch.State.Run.ID)
	case RouteWatchBoard:
		return fmt.Sprintf("board|%s|%s|%s|%s", a.board.Repo, a.board.Branch, a.board.HeadSHA, a.board.Event)
	default:
		return string(route)
	}
}

// startTickPoll runs fetch in the background and parks the resulting
// apply closure for a later drain. fetch runs OFF the event loop on the
// cancellable context it is handed; it must not touch App, and returns
// the closure that folds its result in at drain time, against whatever
// App state is current then (so a selection moved mid-poll still wins).
//
// One poll rides at a time. A poll already in flight for the SAME
// surface (route+identity) is left alone — and on that surface a fresh
// poll only starts once the adaptive interval has elapsed since the
// last one began, so the cadence follows the backoff rather than the
// fast drain ticks. A poll for a DIFFERENT surface supersedes the
// in-flight one (its context is cancelled, freeing the slot at once) so
// a stuck or stale fetch can never wedge polling for the new surface.
func (a App) startTickPoll(route Route, identity string, fetch func(context.Context) func(App) App) App {
	if a.tickPoll != nil {
		if a.tickPoll.route == route && a.tickPoll.identity == identity {
			return a // same surface already in flight — one at a time
		}
		if a.tickPoll.cancel != nil {
			a.tickPoll.cancel() // different surface: supersede the stale poll
		}
		a.tickPoll = nil
	} else if !a.lastPollStart.IsZero() && time.Since(a.lastPollStart) < a.pollDueInterval() {
		return a // same surface, not due yet — ride the adaptive interval
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.lastPollStart = time.Now()
	state := &tickPollState{route: route, identity: identity, cancel: cancel}
	a.tickPoll = state
	go func() {
		apply := fetch(ctx)
		state.mu.Lock()
		state.apply = apply
		state.done = true
		state.mu.Unlock()
	}()
	return a
}

// Shutdown cancels any in-flight background work so its goroutines do
// not outlive the event loop. Called once the loop exits (quit, EOF,
// or context cancellation); the contexts are background-rooted, so
// without this an in-flight fetch would run to completion detached.
func (a App) Shutdown() {
	if a.load != nil && a.load.cancel != nil {
		a.load.cancel()
	}
	if a.tickPoll != nil && a.tickPoll.cancel != nil {
		a.tickPoll.cancel()
	}
}

// pollDueInterval is the spacing between successive polls of the same
// surface — the adaptive runs interval, floored at the configured min.
func (a App) pollDueInterval() time.Duration {
	if a.pollInterval > 0 {
		return a.pollInterval
	}
	return initialPollInterval(a.config)
}

// drainTickPoll applies a completed background poll. A result whose
// surface no longer matches the foreground — the user navigated away,
// toggled scope, edited the filter, or switched boards while it was in
// flight — is dropped, freeing the slot, never folded into the wrong
// screen.
func (a App) drainTickPoll() (App, bool) {
	poll := a.tickPoll
	if poll == nil {
		return a, false
	}
	surfaceMatches := a.Route() == poll.route && a.pollIdentity(poll.route) == poll.identity
	poll.mu.Lock()
	done := poll.done
	apply := poll.apply
	poll.mu.Unlock()
	if !surfaceMatches {
		// The poll's surface is gone — the user toggled scope/filter,
		// switched boards, or took a detour to another surface.
		// Free the slot (cancelling a still-running fetch so a stuck
		// one can't wedge it) and clear the due-gate so the surface
		// they land on polls promptly instead of waiting out the
		// abandoned poll's interval.
		if !done && poll.cancel != nil {
			poll.cancel()
		}
		a.tickPoll = nil
		a.lastPollStart = time.Time{}
		return a, false
	}
	if !done {
		return a, false
	}
	a.tickPoll = nil
	if apply == nil {
		return a, false
	}
	return apply(a), true
}

// artifactsFetchState carries an async artifacts listing for the
// detail screen. Pointer-held so goroutine completion survives App
// value copies; drained on Refresh ticks.
type artifactsFetchState struct {
	mu        sync.Mutex
	runID     int64
	artifacts []model.Artifact
	err       error
	done      bool
}

type artifactDownloadState struct {
	mu sync.Mutex
	// artifact is the full model so recovery flows (the overwrite
	// confirm) stay possible after the user navigates away from the
	// run whose roster the download started from.
	artifact model.Artifact
	force    bool
	// prior is the row's status before this attempt, restored when the
	// attempt resolves to "destination exists" — that outcome is a
	// question, not a verdict, and cancelling must not strand the row.
	prior  detail.DownloadStatus
	result usecase.DownloadResult
	err    error
	done   bool
	// Progress is written by the downloader goroutine on every chunk
	// and sampled by Refresh ticks: atomics, not the mutex, so the
	// hot path never contends with the UI loop.
	bytes      atomic.Int64
	extracting atomic.Bool
}

type pendingAction struct {
	route   Route
	request ActionRequest
}

func NewApp(options Options) App {
	cfg := options.Config
	if cfg.Theme == "" {
		cfg = config.Default()
	}
	launch := options.Launch
	if !hasLaunchContext(launch) {
		launch = usecase.LaunchContext{
			State:        usecase.LaunchStateError,
			ErrorMessage: "repository context is not loaded; run gh hound -R owner/repo",
		}
	}
	launchRoute := routeForLaunch(options.Launch)
	route := launchRoute
	if cfg.Welcome {
		route = RouteWelcome
	}
	runsModel := runs.NewModel(launch)
	var confirmed map[int64]runConfirmation
	if !launch.Cached {
		confirmed = confirmedAt(nil, slices.Concat(launch.Runs, launch.BranchRuns, launch.RepoRuns), time.Now())
	}
	routeErrors := map[Route]string{}
	initialDetail := detail.Model{}
	if run, ok := runsModel.SelectedRun(); ok {
		if options.DetailResolver != nil && !launch.Cached {
			resolved, err := options.DetailResolver(context.Background(), run)
			if err != nil {
				routeErrors[RouteDetail] = "detail unavailable: " + err.Error()
			} else {
				initialDetail = resolved
			}
		} else {
			initialDetail = DetailModelForRun(run)
		}
	}
	watchModel := watchModelForLaunch(launch, runsModel)
	var runsMeta usecase.RequestMeta
	if options.RunsMetadata != nil {
		if meta, ok := options.RunsMetadata(); ok {
			runsMeta = meta
		}
	}
	app := App{
		config:                    cfg,
		keymap:                    options.Keymap,
		colors:                    options.Palette,
		build:                     options.Build,
		firstWelcome:              options.FirstWelcome,
		theme:                     theme.ForMode(theme.Mode(cfg.Theme)).For(options.Palette),
		routes:                    []Route{route},
		pollInterval:              initialPollInterval(cfg),
		launchRoute:               launchRoute,
		runs:                      runsModel,
		detail:                    initialDetail,
		routeErrors:               routeErrors,
		watch:                     watchModel,
		palette:                   palette.New(paletteItems(options.Keymap, nil)),
		toasts:                    toast.New(),
		runsMeta:                  runsMeta,
		detailResolver:            options.DetailResolver,
		runsResolver:              options.RunsResolver,
		viewer:                    newViewerCache(options.ViewerResolver, launch.Viewer),
		failureResolver:           options.FailureResolver,
		logResolver:               options.LogResolver,
		watchResolver:             options.WatchResolver,
		packResolver:              options.PackResolver,
		dispatchAttachResolver:    options.DispatchAttachResolver,
		rerunAttachResolver:       options.RerunAttachResolver,
		dispatchResolver:          options.DispatchResolver,
		dispatchWorkflowsResolver: options.DispatchWorkflowsResolver,
		diffResolver:              options.DiffResolver,
		flakesResolver:            options.FlakesResolver,
		paceResolver:              options.PaceResolver,
		paceJobResolver:           options.PaceJobResolver,
		verdictResolver:           options.VerdictResolver,
		pushAccessResolver:        options.PushAccessResolver,
		runRefresher:              options.RunRefresher,
		runsConfirmed:             confirmed,
		queueResolver:             options.QueueResolver,
		flakeReports:              map[string]usecase.FlakeReport{},
		workflowsResolver:         options.WorkflowsResolver,
		runsMetadata:              options.RunsMetadata,
		logRefetchNotice:          options.LogRefetchNotice,
		actionHandler:             options.ActionHandler,
		approvalsResolver:         options.ApprovalsResolver,
		artifactsResolver:         options.ArtifactsResolver,
		artifactDownloader:        options.ArtifactDownloader,
		artifactDir:               options.ArtifactDir,
		cachesResolver:            options.CachesResolver,
		cacheDeleter:              options.CacheDeleter,
		openURL:                   options.OpenURL,
		copyText:                  options.CopyText,
	}
	if route == RouteDispatch {
		// A dispatch launch (gh hound dispatch) must start the async
		// workflows fetch like the D key does: open from a runs base
		// so the 0/1/many decision routes identically.
		app.routes = []Route{RouteRuns}
		app.launchRoute = RouteRuns
		app = app.openDispatch()
	}
	if launch.Cached && route == RouteRuns {
		app = app.startRunsPoll()
	}
	return app
}

func NewScenarioApp(scenario string, build BuildInfo) App {
	cfg := config.Default()
	cfg.Welcome = false
	app := NewApp(Options{Config: cfg, Build: build})
	app.runs = sampleRunsModel()
	app.detail = sampleDetailModel()
	app.failure = sampleFailureModel()
	app.log = sampleLogModel()
	app.watch = sampleWatchModel()
	app.dispatch = sampleDispatchModel()
	app.routeErrors = map[Route]string{}
	app.detailResolver = func(context.Context, model.Run) (detail.Model, error) {
		return sampleDetailModel(), nil
	}
	app.runsResolver = func(context.Context, usecase.RunFilter) ([]model.Run, error) {
		return sampleRunsModel().Context.Runs, nil
	}
	app.failureResolver = func(context.Context, model.Run, model.Job) (failure.Model, logscreen.Model, error) {
		return sampleFailureModel(), sampleLogModel(), nil
	}
	app.logResolver = func(context.Context, model.Run, model.Job, func(read, total int64)) (logscreen.Model, error) {
		return sampleLogModel(), nil
	}
	app.watchResolver = func(context.Context, model.Run) (watch.Model, error) {
		return sampleWatchModel(), nil
	}
	app.dispatchResolver = func(context.Context) (dispatch.Model, error) {
		return sampleDispatchModel(), nil
	}
	app.dispatchWorkflowsResolver = func(context.Context) ([]dispatch.Workflow, error) {
		return []dispatch.Workflow{sampleDispatchModel().Workflow}, nil
	}
	app.actionHandler = func(ActionRequest) (usecase.ActionResult, error) {
		return usecase.ActionResult{Message: "accepted"}, nil
	}
	app.diffResolver = func(context.Context, model.Run) (usecase.RegressionVerdict, error) {
		return sampleDiffVerdict(), nil
	}
	app.flakesResolver = func(context.Context, model.Run) (usecase.FlakeReport, error) {
		return sampleFlakeReport(), nil
	}
	app.queue = queuescreen.NewModel(sampleQueueReport())
	app.queueResolver = func(context.Context, model.Run) (model.ConcurrencyReport, error) {
		return sampleQueueReport(), nil
	}
	app.workflowsResolver = func(context.Context) ([]model.Workflow, error) {
		return sampleWorkflows(), nil
	}
	switch strings.ToLower(scenario) {
	case "green", "ok", "success":
		app.runs = sampleAllGreenModel()
	}
	app.runsConfirmed = confirmedAt(nil, app.runs.Context.Runs, time.Now())
	return app
}

// translateKey moves an overridden key to the default key the handlers
// compare. Outside typing only: inputs get the key as pressed.
func (a App) translateKey(key string) string {
	// The top layer decides: an overlay over a typing route still acts.
	switch a.TopOverlay() {
	case OverlayNone:
		if a.routeInputMode() {
			return key
		}
		return a.keymap.Key(a.footerScreen(), key)
	case OverlayHelp:
		return a.keymap.Key(keys.ScreenHelp, key)
	case OverlayApprovals:
		if !a.approvals.CommentMode {
			return a.keymap.Key(keys.ScreenApprovals, key)
		}
	}
	return key
}

// WelcomeKeyNeedsLaunch reports whether a palette choice needs the resolved app.
func (a App) WelcomeKeyNeedsLaunch(key string) bool {
	if a.TopOverlay() != OverlayPalette || key != "enter" {
		return false
	}
	intent := a.palette.Update(palette.KeyMsg{Key: key}).Intent
	return intent.Route != "" && intent.Route != "theme"
}

func (a App) Update(msg KeyMsg) (out App, handled bool) {
	// Background results apply on the keypress path too, not only on
	// poll ticks, so a ready section/poll lands as soon as the next key
	// arrives. Any such application must repaint even if the key itself
	// is unhandled: the loop only re-renders when handled is true, and
	// the next tick won't re-drain what already drained — so the fresh
	// data would otherwise sit invisible until the following poll.
	repaint := false
	defer func() { handled = handled || repaint }()
	// The rows a key acts on are the rows painted: a filter can match a
	// row's verdict words, so the list model carries the same verdicts.
	a.runs.Verdicts = a.verdictsFor(a.runs.Context.Runs)
	if next, ok := a.drainArtifactsFetch(); ok {
		a = next
		repaint = true
	}
	// A completed download must land before the key routes: otherwise
	// o/y/d act on a stale "downloading" row. If the drain just
	// surfaced the overwrite confirm, consume the key — a queued y
	// must not answer a question that appeared this same instant.
	overlayBefore := a.TopOverlay()
	if next, ok := a.drainArtifactDownload(); ok {
		a = next
		repaint = true
		if a.TopOverlay() == OverlayConfirm && overlayBefore != OverlayConfirm {
			return a, true
		}
	}
	if next, ok := a.drainFlakesFetch(); ok {
		a = next
		repaint = true
	}
	if next, ok := a.drainPaceFetch(); ok {
		a = next
		repaint = true
	}
	if next, ok := a.drainVerdictFetch(); ok {
		a = next
		repaint = true
	}
	if next, ok := a.drainApprove(); ok {
		a = next
		repaint = true
		if msg.Key == "esc" {
			// An Esc landing with the outcome was not aimed at the toast it
			// would dismiss. Every other key (a j, a character typed into a
			// form) still acts.
			return a, true
		}
	}
	// A completed route poll applies before the key routes, so a
	// keystroke acts on the freshest list the background fetch produced.
	if next, ok := a.drainTickPoll(); ok {
		a = next
		repaint = true
	}
	if next, ok := a.syncViewer(); ok {
		a = next
		repaint = true
	}
	if load := a.load; load != nil {
		if done, _, _, _ := load.snapshot(); done {
			before := a.TopOverlay()
			a, _ = a.drainLoad()
			if a.TopOverlay() == OverlayConfirm && before != OverlayConfirm {
				// The load just asked a question (the approve confirm
				// after the access check): this key was meant for the
				// screen under it and must not answer it.
				return a, true
			}
		} else if msg.Key == "esc" && !a.routeInputMode() {
			// Cancel interest AND the underlying work: the orphaned
			// result can never apply, and the fetch stops occupying
			// the serial queue. Re-enter (load is nil now) so normal
			// esc routing still restores the prior view.
			if load.cancel != nil {
				load.cancel()
			}
			a.load = nil
			if revert := a.runsRevert; revert != nil && load.kind == loadKindRuns {
				// Cancelling a filter reload goes back to the query whose
				// rows are on screen, never leaving a new filter over them.
				a = a.restoreRunsView(*revert)
				if len(a.overlays) == 0 && a.Route() == RouteRuns {
					// The footer promises ⎋ dismiss while a toast shows.
					a.toasts, _ = a.toasts.Update(toast.KeyMsg{Key: msg.Key})
					return a, true
				}
				// The same Esc still closes the overlay or screen on top.
			}
			next, _ := a.Update(msg)
			return next, true
		}
	}
	// After the drains, so the key is read in the context it lands in (a
	// drained fetch may have just opened an input). The one re-entry
	// above returns before this, so a key is translated once.
	msg.Key = a.translateKey(msg.Key)
	if a.inputMode {
		if msg.Key == "esc" {
			a.inputMode = false
			return a, true
		}
		return a, false
	}

	if len(a.overlays) > 0 {
		if a.TopOverlay() == OverlayConfirm {
			return a.updateConfirm(msg)
		}
		if a.TopOverlay() == OverlayPalette {
			return a.updatePalette(msg)
		}
		if a.TopOverlay() == OverlayTimeJump {
			return a.updateTimeJump(msg)
		}
		if a.TopOverlay() == OverlayApprovals {
			return a.updateApprovals(msg)
		}
		switch msg.Key {
		case "esc", "?":
			a.PopOverlay()
			return a, true
		case ":":
			a = a.openPalette()
			return a, true
		case "q", "ctrl+c":
			a.quit = true
			return a, true
		default:
			return a, false
		}
	}

	if a.routeInputMode() {
		return a.updateRoute(msg)
	}

	var toastHandled bool
	a.toasts, toastHandled = a.toasts.Update(toast.KeyMsg{Key: msg.Key})
	if toastHandled {
		return a, true
	}

	switch msg.Key {
	case "T":
		a.toggleTheme()
		return a, true
	case "p":
		if a.paceScreen() {
			return a.togglePace(), true
		}
	case "?":
		a.pushOverlay(OverlayHelp)
		return a, true
	case ":":
		a = a.openPalette()
		return a, true
	case "q", "ctrl+c":
		a.quit = true
		return a, true
	case "enter":
		if a.Route() == RouteWelcome {
			a.welcomeDismissed = true
			if a.launchRoute == RouteDispatch {
				// Dispatch launches go through the standard open flow
				// so the workflows fetch starts (same as the D key).
				a.routes[len(a.routes)-1] = RouteRuns
				a.launchRoute = RouteRuns
				return a.openDispatch(), true
			}
			a.routes[len(a.routes)-1] = a.launchRoute
			return a, true
		}
	}
	return a.updateRoute(msg)
}

func (a App) View() string {
	return a.ViewSized(80)
}

func (a App) ViewSized(width int) string {
	return a.ViewSize(width, 0)
}

func (a App) ViewSize(width, height int) string {
	title, context, right := a.chromeParts()
	body := a.screenBody(width, height)
	footer := a.keymap.FooterWidth(a.footerScreen(), max(width, minFrameWidth)-2)
	if a.TopOverlay() != OverlayNone {
		inner := contentWidth(width)
		room := 0 // other overlays keep their box and the frame cuts it
		if a.TopOverlay() == OverlayTimeJump {
			room = bodyHeight(height)
			if lines := splitLines(body); room > 0 && len(lines) > room {
				// under the box, so the frame's cut marker would land on it
				body = strings.Join(lines[:room], "\n")
			}
		}
		body = layerOver(a.theme, colorizeBody(a.theme, body, inner), overlayBox(a.theme, a.overlayTitle(), a.overlayView(width, height), width, room, a.TopOverlay() == OverlayPalette), inner)
		footer = a.keymap.Footer(keys.ScreenHelp)
		if a.TopOverlay() == OverlayPalette {
			footer = a.keymap.Footer(keys.ScreenPalette)
		}
		if a.TopOverlay() == OverlayConfirm {
			footer = "y confirm · enter/n/esc cancel"
			if pending := a.pendingAction; pending != nil && rerunFamily(pending.request.Action) {
				footer = "y confirm · d debug · enter/n/esc cancel"
			}
		}
		if a.TopOverlay() == OverlayTimeJump {
			footer = "j/k pick · type time · ⏎ go · ⎋ cancel"
		}
		if a.TopOverlay() == OverlayApprovals {
			footer = "j/k move · space pick · y open gate · n keep shut · c comment · ⎋ close"
			if a.approvals.CommentMode {
				footer = "type comment · ⏎ done · ⎋ cancel"
			}
		}
		// The base was coloured before dimming; framing colours the body
		// again, which would restyle selected rows over the dim.
		return frameLines(a.theme, title, context, right, body, footer, width, height, true)
	}
	body = toastLayer(a.theme, body, a.toasts, contentWidth(width))
	if len(a.toasts.Toasts) > 0 {
		retry := false
		for _, t := range a.toasts.Toasts {
			retry = retry || t.RetryAction != ""
		}
		footer = a.keymap.ToastFooter(retry)
	}
	return frameViewSize(a.theme, title, context, right, body, footer, width, height, true)
}

func RenderFixture(screen string, width int) string {
	return RenderFixtureSize(screen, width, 0)
}

func RenderFixtureSize(screen string, width, height int) string {
	cfg := config.Default()
	cfg.Welcome = false
	app := NewApp(Options{Config: cfg, Build: BuildInfo{Version: "v0.1.0"}})
	bodyWidth := contentWidth(width)
	switch screen {
	case "welcome":
		return NewApp(Options{Config: config.Default(), Build: BuildInfo{Version: "v0.1.0"}}).ViewSize(width, height)
	case "all_green":
		return frameViewSize(app.theme, "hound", "⎇ branch main · @indrasvat", "◔ 4,981/5k live", runs.View(sampleAllGreenModel(), bodyWidth, time.Now()), keys.FooterForScreen(keys.ScreenAllGreen), width, height, true)
	case "runs":
		return frameViewSize(app.theme, "hound", "⎇ branch fix/parser · @indrasvat", "◔ 4,981/5k live 304", runs.View(sampleRunsModel(), bodyWidth, time.Now()), keys.FooterForScreen(keys.ScreenRunsList), width, height, true)
	case "runs-startup":
		m := sampleRunsModel()
		startup := m.Context.Runs[0]
		startup.ID, startup.RunNumber, startup.Name, startup.DisplayTitle = 574, 574, "Docs", "docs-only fallback"
		startup.Conclusion, startup.HeadSHA = model.ConclusionStartupFailure, "5b1e0c9"
		startup.RunStartedAt, startup.UpdatedAt = startup.UpdatedAt, startup.UpdatedAt.Add(time.Second)
		m.Context.Runs = append([]model.Run{startup}, m.Context.Runs...)
		return frameViewSize(app.theme, "hound", "⎇ branch fix/parser · @indrasvat", "◔ 4,981/5k live 304", runs.View(m, bodyWidth, time.Now()), keys.FooterForScreen(keys.ScreenRunsList), width, height, true)
	case "runs-never-ran":
		return sampleNeverRanApp(app).ViewSize(width, height)
	case "approve-confirm":
		app = sampleNeverRanApp(app)
		run, _ := app.runs.SelectedRun()
		return app.openConfirm(RouteRuns, ActionRequest{Action: usecase.ActionApproveRun, Run: run, Held: app.heldOnCommit(run)}).ViewSize(width, height)
	case "detail-never-ran", "detail-blocked":
		app = sampleNeverRanApp(app)
		run := app.runs.Context.Runs[0]
		if screen == "detail-blocked" {
			run = app.runs.Context.Runs[5]
		}
		app.detail = DetailModelForRun(run).WithRepo("acme/forge")
		app.detail.Now = run.CreatedAt.Add(2 * time.Hour)
		app.routes = []Route{RouteRuns, RouteDetail}
		return app.ViewSize(width, height)
	case "no-runs":
		return frameViewSize(app.theme, "hound", "⎇ branch release/v1 · @indrasvat", "0 runs", empty.View(empty.Model{
			Kind:   empty.KindNoRuns,
			Repo:   "indrasvat/gh-hound",
			Branch: "release/v1",
		}, bodyWidth), keys.FooterForScreen(keys.ScreenRunsList), width, height, true)
	case "runs-loading":
		// Deterministic loading states: started is pinned 250ms back so
		// the spinner sits stably on frame 2 and the grace window has
		// passed.
		loadingApp := NewScenarioApp("failure", BuildInfo{Version: "v0.1.0"})
		loadingApp.load = &pendingLoad{kind: loadKindRuns, label: "sniffing out failing runs", started: time.Now().Add(-250 * time.Millisecond)}
		return loadingApp.ViewSize(width, height)
	case "detail-loading":
		loadingApp := NewScenarioApp("failure", BuildInfo{Version: "v0.1.0"})
		run := loadingApp.runs.Context.Runs[0]
		loadingApp.detail = DetailModelForRun(run).WithRepo(loadingApp.runs.Context.Repo)
		loadingApp.routes = []Route{RouteRuns, RouteDetail}
		loadingApp.load = &pendingLoad{kind: loadKindDetail, label: "fetching jobs", started: time.Now().Add(-250 * time.Millisecond)}
		return loadingApp.ViewSize(width, height)
	case "failure-loading":
		loadingApp := NewScenarioApp("failure", BuildInfo{Version: "v0.1.0"})
		loadingApp.routes = []Route{RouteRuns, RouteDetail, RouteFailure}
		loadingApp.load = &pendingLoad{kind: loadKindFailure, label: "fetching the failure", started: time.Now().Add(-250 * time.Millisecond)}
		return loadingApp.ViewSize(width, height)
	case "log-progress":
		loadingApp := NewScenarioApp("failure", BuildInfo{Version: "v0.1.0"})
		loadingApp.routes = []Route{RouteRuns, RouteLog}
		loadingApp.load = &pendingLoad{kind: loadKindLog, label: "fetching log", started: time.Now().Add(-250 * time.Millisecond), read: 2202009, total: 5033165}
		return loadingApp.ViewSize(width, height)
	case "runs-filter-input":
		m := sampleRunsModel()
		m.InputMode, m.Draft = true, "actor:@me status:failure"
		return frameViewSize(app.theme, "hound", "⎇ branch fix/parser · @indrasvat", "◔ 4,981/5k live 304", runs.ViewSize(m, bodyWidth, bodyHeight(height), time.Now()), keys.FooterForScreen(keys.ScreenRunsFilter), width, height, true)
	case "runs-actor":
		m := sampleActorFilteredModel()
		return frameViewSize(app.theme, "hound", "⎇ branch fix/parser · @indrasvat", "◔ 4,981/5k live", runs.ViewSize(m, bodyWidth, bodyHeight(height), time.Now()), keys.FooterForScreen(keys.ScreenRunsList), width, height, true)
	case "runs-actor-error":
		m := sampleActorFilteredModel()
		m.Viewer, m.DataKeys = "", nil
		m.QueryError = usecase.ViewerError{Err: usecase.APIError{Kind: usecase.APIErrorAuth, Status: 401}}.Error()
		return frameViewSize(app.theme, "hound", "⎇ branch fix/parser", "◔ 4,981/5k live", runs.ViewSize(m, bodyWidth, bodyHeight(height), time.Now()), keys.FooterForScreen(keys.ScreenRunsList), width, height, true)
	case "runs-waiting":
		app.runs = sampleWaitingRunsModel()
		return frameViewSize(app.theme, "hound", "⎇ branch main · @indrasvat", "◔ 4,981/5k live", runs.View(app.runs, bodyWidth, time.Now()), keys.FooterForScreen(keys.ScreenRunsList), width, height, true)
	case "queue":
		app.queue = queuescreen.NewModel(sampleQueueReport())
		return frameViewSize(app.theme, "hound", queueContext(app.queue.Report), queueRight(app.queue.Report), queuescreen.ViewSize(app.queue, bodyWidth, bodyHeight(height)), keys.FooterForScreen(keys.ScreenQueue), width, height, true)
	case "approvals":
		app.runs = sampleWaitingRunsModel()
		app.runsConfirmed = confirmedAt(nil, app.runs.Context.Runs, time.Now())
		app.routes = []Route{RouteRuns}
		run, _ := app.runs.SelectedRun()
		app.approvals = approvals.NewModel(run, samplePendingDeployments())
		app.pushOverlay(OverlayApprovals)
		return app.ViewSize(width, height)
	case "detail-pending":
		app.runs = sampleWaitingRunsModel()
		run, _ := app.runs.SelectedRun()
		m := DetailModelForRun(run).WithRepo("indrasvat/gh-hound").WithPendingDeployments(samplePendingDeployments())
		return frameViewSize(app.theme, "hound", "Deploy #572 › main", "waiting", detail.ViewSize(m, bodyWidth, bodyHeight(height)), keys.FooterForScreen(keys.ScreenDetail), width, height, true)
	case "detail-startup":
		run := model.Run{ID: 30433650, Name: "Docs", RunNumber: 574, Event: "pull_request", Status: model.StatusCompleted, Conclusion: model.ConclusionStartupFailure, HeadBranch: "docs/fallback", HeadSHA: "5b1e0c9", Actor: "indrasvat", TriggeringActor: "indrasvat", RunAttempt: 1}
		m := DetailModelForRun(run).WithRepo("indrasvat/gh-hound")
		return frameViewSize(app.theme, "hound", "Docs #574 › docs/fallback", "5b1e0c9", detail.ViewSize(m, bodyWidth, bodyHeight(height)), keys.FooterForScreen(keys.ScreenDetailNeverRan), width, height, true)
	case "rerun-confirm":
		loadingApp := NewScenarioApp("failure", BuildInfo{Version: "v0.1.0"})
		run, _ := loadingApp.runs.SelectedRun()
		loadingApp = loadingApp.openConfirm(RouteRuns, ActionRequest{Action: usecase.ActionRerunRun, Run: run, Debug: true})
		return loadingApp.ViewSize(width, height)
	case "rate_limit_toast":
		app.runs = sampleRunsModel()
		app.runsConfirmed = confirmedAt(nil, app.runs.Context.Runs, time.Now())
		app.routes = []Route{RouteRuns}
		app.pushToast("rate-limit", usecase.ResilienceFor(usecase.APIError{
			Kind:       usecase.APIErrorRateLimit,
			Status:     403,
			Message:    "API rate limit exceeded",
			RetryAfter: 42 * time.Second,
			ResetAt:    time.Date(2026, 6, 9, 20, 4, 0, 0, time.UTC),
		}, usecase.ErrorContext{}))
		return app.ViewSize(width, height)
	case "detail":
		return frameViewSize(app.theme, "hound", "CI #571 › fix/parser", "a1b2c3d", detail.ViewSize(sampleDetailModel(), bodyWidth, bodyHeight(height)), keys.FooterForScreen(keys.ScreenDetail), width, height, true)
	case "detail-artifacts":
		m := sampleDetailModel().Update(detail.KeyMsg{Key: "a"})
		return frameViewSize(app.theme, "hound", "CI #571 › fix/parser", "artifacts", detail.ViewSize(m, bodyWidth, bodyHeight(height)), keys.FooterForScreen(keys.ScreenDetail), width, height, true)
	case "failure":
		return frameViewSize(app.theme, "hound", "build › failed step", "exit 1", failure.ViewSize(sampleFailureModel(), bodyWidth, bodyHeight(height)), keys.FooterForScreenWidth(keys.ScreenFailure, max(width, minFrameWidth)-2), width, height, true)
	case "failure-annotations":
		app.failure = sampleFailureAnnotations()
		app.routes = []Route{RouteRuns, RouteDetail, RouteFailure}
		return app.ViewSize(width, height)
	case "watch":
		return frameViewSize(app.theme, "hound", "CI #570", "streaming · follow ●", watch.View(sampleWatchModel(), bodyWidth), keys.FooterForScreen(keys.ScreenWatch), width, height, true)
	case "watch-done":
		app.watch = sampleFinishedWatch()
		app.routes = []Route{RouteRuns, RouteWatch}
		return app.ViewSize(width, height)
	case "all_green-pace":
		return frameViewSize(app.theme, "hound", "⎇ branch main · @indrasvat", "◔ 4,981/5k live", runs.View(samplePaceAllGreenModel(), bodyWidth, time.Now()), keys.FooterForScreen(keys.ScreenAllGreen), width, height, true)
	case "detail-pace", "detail-pace-thin":
		m := sampleDetailModel()
		samples := 20
		if screen == "detail-pace-thin" {
			samples = 2
		}
		m.Pace, m.PaceHint = samplePaceJobBaseline(samples), true
		m.Focus, m.SelectedStep = detail.FocusSteps, 4 // go build ./...
		return frameViewSize(app.theme, "hound", "CI #571 › fix/parser", "a1b2c3d", detail.ViewSize(m, bodyWidth, bodyHeight(height)), keys.FooterForScreen(keys.ScreenDetail), width, height, true)
	case "runs-pace":
		return frameViewSize(app.theme, "hound", "⎇ branch fix/parser · @indrasvat", "◔ 4,981/5k live 304", runs.View(samplePaceRunsModel(), bodyWidth, time.Now()), keys.FooterForScreen(keys.ScreenRunsList), width, height, true)
	case "watch-pace":
		m := sampleWatchModel()
		m.State.Run.RunStartedAt = time.Now().Add(-48 * time.Second)
		baseline := samplePaceBaseline(240)
		m.Pace = baseline
		return frameViewSize(app.theme, "hound", "CI #570", "streaming · follow ●", watch.View(m, bodyWidth), keys.FooterForScreen(keys.ScreenWatch), width, height, true)
	case "watch-board-pace":
		board := sampleBoardModel()
		board.Pace = map[int64]usecase.PaceBaseline{30433702: samplePaceBaseline(240)}
		boardApp := NewScenarioApp("failure", BuildInfo{Version: "v0.1.0"})
		boardApp.board = board
		boardApp.routes = []Route{RouteRuns, RouteWatchBoard}
		boardApp.paceResolver = noPaceFetch
		boardApp.paceBaselines = map[string]paceEntry{paceKey(board.Repo, board.Runs[1]): {baseline: board.Pace[30433702], fetchedAt: time.Now()}}
		return boardApp.ViewSize(width, height)
	case "watch-board":
		boardApp := NewScenarioApp("failure", BuildInfo{Version: "v0.1.0"})
		boardApp.board = sampleBoardModel()
		boardApp.routes = []Route{RouteRuns, RouteWatchBoard}
		return boardApp.ViewSize(width, height)
	case "watch-board-startup":
		boardApp := NewScenarioApp("failure", BuildInfo{Version: "v0.1.0"})
		board := sampleBoardModel()
		runs := append([]model.Run(nil), board.Runs...)
		runs[2].Name, runs[2].Conclusion = "Labeler", model.ConclusionStartupFailure
		boardApp.board = board.WithRuns(runs)
		boardApp.routes = []Route{RouteRuns, RouteWatchBoard}
		return boardApp.ViewSize(width, height)
	case "log":
		m := sampleLogModel()
		if rows := bodyHeight(height) - 1; rows > 0 {
			m.Height = rows
		}
		return frameViewSize(app.theme, "hound", "full log", "match 1/1", logscreen.View(m, bodyWidth), keys.FooterForScreenWidth(keys.ScreenLog, max(width, minFrameWidth)-2), width, height, true)
	case "log-compact", "log-compact-search":
		m := sampleNoisyLogModel()
		if screen == "log-compact-search" {
			for key := range strings.SplitSeq("/18:00:01", "") {
				m = m.Update(logscreen.KeyMsg{Key: key})
			}
			m = m.Update(logscreen.KeyMsg{Key: "enter"})
		}
		if rows := bodyHeight(height) - 1; rows > 0 {
			m.Height = rows
		}
		return frameViewSize(app.theme, "hound", "full log", logRight(m), logscreen.View(m, bodyWidth), keys.FooterForScreenWidth(keys.ScreenLog, max(width, minFrameWidth)-2), width, height, true)
	case "dispatch":
		return frameViewSize(app.theme, "hound", "workflow_dispatch", "Release", dispatch.View(sampleDispatchModel(), bodyWidth), keys.FooterForScreen(keys.ScreenDispatch), width, height, true)
	case "diff":
		trailApp := NewScenarioApp("failure", BuildInfo{Version: "v0.1.0"})
		trailApp.diff = diffscreen.NewModel(sampleDiffVerdict())
		trailApp.routes = []Route{RouteRuns, RouteDiff}
		return trailApp.ViewSize(width, height)
	case "flakes":
		scentApp := NewScenarioApp("failure", BuildInfo{Version: "v0.1.0"})
		scentApp.flakes = flakesscreen.NewModel(sampleFlakeReport())
		scentApp.routes = []Route{RouteRuns, RouteFlakes}
		return scentApp.ViewSize(width, height)
	case "flakes-clean":
		scentApp := NewScenarioApp("green", BuildInfo{Version: "v0.1.0"})
		scentApp.flakes = flakesscreen.NewModel(sampleCleanFlakeReport())
		scentApp.routes = []Route{RouteRuns, RouteFlakes}
		return scentApp.ViewSize(width, height)
	case "failure-flaky":
		scentApp := NewScenarioApp("failure", BuildInfo{Version: "v0.1.0"})
		report := sampleFlakeReport()
		scentApp.failure = sampleFailureModel().WithFlake(report.Jobs[0], report.RunsScanned)
		scentApp.routes = []Route{RouteRuns, RouteDetail, RouteFailure}
		return scentApp.ViewSize(width, height)
	case "runs-flaky":
		badgeApp := NewScenarioApp("failure", BuildInfo{Version: "v0.1.0"})
		badgeApp.runs.FlakyRuns = map[int64]bool{571: true}
		badgeApp.routes = []Route{RouteRuns}
		return badgeApp.ViewSize(width, height)
	case "diff-inconclusive":
		trailApp := NewScenarioApp("failure", BuildInfo{Version: "v0.1.0"})
		trailApp.diff = diffscreen.NewModel(sampleColdTrailVerdict())
		trailApp.routes = []Route{RouteRuns, RouteDiff}
		return trailApp.ViewSize(width, height)
	case "caches":
		m := sampleCachesModel()
		return frameViewSize(app.theme, "hound", "the kennel · caches", caches.UsageLine(m.Usage, m.Cap), caches.ViewSize(m, bodyWidth, bodyHeight(height), time.Now()), keys.FooterForScreen(keys.ScreenCaches), width, height, true)
	case "caches-pressure":
		m := sampleCachesPressureModel()
		return frameViewSize(app.theme, "hound", "the kennel · caches", caches.UsageLine(m.Usage, m.Cap), caches.ViewSize(m, bodyWidth, bodyHeight(height), time.Now()), keys.FooterForScreen(keys.ScreenCaches), width, height, true)
	case "caches-empty":
		m := caches.NewModel("indrasvat/gh-hound", caches.Data{})
		return frameViewSize(app.theme, "hound", "the kennel · caches", caches.UsageLine(m.Usage, m.Cap), caches.ViewSize(m, bodyWidth, bodyHeight(height), time.Now()), keys.FooterForScreen(keys.ScreenCaches), width, height, true)
	case "workflows":
		kennelApp := NewScenarioApp("failure", BuildInfo{Version: "v0.1.0"})
		kennelApp.workflows = workflowsscreen.NewModel("indrasvat/gh-hound", sampleWorkflows())
		kennelApp.routes = []Route{RouteRuns, RouteWorkflows}
		return kennelApp.ViewSize(width, height)
	case "dispatch-picker":
		pickerApp := NewScenarioApp("failure", BuildInfo{Version: "v0.1.0"})
		pickerApp.dispatchWorkflows = sampleDispatchPickerWorkflows()
		pickerApp.palette = palette.New(dispatchPaletteItems(pickerApp.dispatchWorkflows))
		pickerApp.pushOverlay(OverlayPalette)
		return pickerApp.ViewSize(width, height)
	case "palette":
		app, _ = app.Update(KeyMsg{Key: ":"})
		return app.ViewSize(width, height)
	case "help":
		app, _ = app.Update(KeyMsg{Key: "?"})
		return app.ViewSize(width, height)
	default:
		return app.ViewSize(width, height)
	}
}

func RenderInteractionFixture(scenario string, width int) string {
	return RenderInteractionFixtureSize(scenario, width, 0)
}

func RenderInteractionFixtureSize(scenario string, width, height int) string {
	cfg := config.Default()
	cfg.Welcome = false
	app := NewScenarioApp("failure", BuildInfo{Version: "v0.1.0"})
	bodyWidth := contentWidth(width)
	switch scenario {
	case "welcome-enter":
		app = NewScenarioApp("failure", BuildInfo{Version: "v0.1.0"})
		app.config.Welcome = true
		app.routes = []Route{RouteWelcome}
		app.launchRoute = RouteRuns
		app, _ = app.Update(KeyMsg{Key: "enter"})
		return app.ViewSize(width, height)
	case "global-help":
		app, _ = app.Update(KeyMsg{Key: "?"})
		return app.ViewSize(width, height)
	case "global-palette":
		app, _ = app.Update(KeyMsg{Key: ":"})
		return app.ViewSize(width, height)
	case "overlay-esc":
		app, _ = app.Update(KeyMsg{Key: "?"})
		app, _ = app.Update(KeyMsg{Key: ":"})
		app, _ = app.Update(KeyMsg{Key: "esc"})
		return app.ViewSize(width, height)
	case "runs-select":
		m := sampleRunsModel()
		m = m.Update(runs.KeyMsg{Key: "j"})
		return frameViewSize(app.theme, "hound", "git fix/parser · @indrasvat", "◔ live · cache 304", runs.View(m, bodyWidth, time.Now()), keys.FooterForScreen(keys.ScreenRunsList), width, height, true)
	case "runs-filter":
		m := sampleRunsModel()
		for _, key := range []string{"/", "f", "a", "i", "l", "enter"} {
			m = m.Update(runs.KeyMsg{Key: key})
		}
		return frameViewSize(app.theme, "hound", "git fix/parser · @indrasvat", "filter /fail", runs.View(m, bodyWidth, time.Now()), keys.FooterForScreen(keys.ScreenRunsList), width, height, true)
	case "runs-long":
		m := sampleLongRunsModel(1000)
		m.Selected = 500
		return frameViewSize(app.theme, "hound", "git main · @indrasvat", "1,000 loaded", runs.ViewSize(m, bodyWidth, bodyHeight(height), time.Now()), keys.FooterForScreen(keys.ScreenAllGreen), width, height, true)
	case "detail-nav":
		m := sampleDetailModel()
		for _, key := range []string{"tab", "j", "n"} {
			m = m.Update(detail.KeyMsg{Key: key})
		}
		return frameViewSize(app.theme, "hound", "CI #571 › fix/parser", "a1b2c3d", detail.ViewSize(m, bodyWidth, bodyHeight(height)), keys.FooterForScreen(keys.ScreenDetail), width, height, true)
	case "detail-artifacts":
		m := sampleDetailModel()
		for _, key := range []string{"a", "j"} {
			m = m.Update(detail.KeyMsg{Key: key})
		}
		return frameViewSize(app.theme, "hound", "CI #571 › fix/parser", "artifacts", detail.ViewSize(m, bodyWidth, bodyHeight(height)), keys.FooterForScreen(keys.ScreenDetail), width, height, true)
	case "failure-actions":
		m := sampleFailureModel()
		for _, key := range []string{"l", "y", "o", "r", "R"} {
			m = m.Update(failure.KeyMsg{Key: key})
		}
		return frameViewSize(app.theme, "hound", "build › failed step", "actions queued", failure.ViewSize(m, bodyWidth, bodyHeight(height)), keys.FooterForScreenWidth(keys.ScreenFailure, max(width, minFrameWidth)-2), width, height, true)
	case "log-search-fold":
		m := sampleLogModel()
		for _, key := range []string{"/", "t", "r", "a", "i", "l", "enter", "z"} {
			m = m.Update(logscreen.KeyMsg{Key: key})
		}
		if rows := bodyHeight(height) - 1; rows > 0 {
			m.Height = rows
		}
		return frameViewSize(app.theme, "hound", "full log", "search /trail", logscreen.View(m, bodyWidth), keys.FooterForScreenWidth(keys.ScreenLog, max(width, minFrameWidth)-2), width, height, true)
	case "watch-toggle":
		m := sampleWatchModel()
		for _, key := range []string{"f", "d"} {
			m = m.Update(watch.KeyMsg{Key: key})
		}
		return frameViewSize(app.theme, "hound", "CI #570", "debug · follow", watch.View(m, bodyWidth), keys.FooterForScreen(keys.ScreenWatch), width, height, true)
	case "dispatch-fill":
		m := sampleDispatchModel()
		for _, key := range []string{"T", "v", "0", ".", "1", "2", ".", "0", "tab", "right", "tab", "right"} {
			m = m.Update(dispatch.KeyMsg{Key: key})
		}
		return frameViewSize(app.theme, "hound", "workflow_dispatch", "Release", dispatch.View(m, bodyWidth), keys.FooterForScreen(keys.ScreenDispatch), width, height, true)
	default:
		return app.ViewSize(width, height)
	}
}

func (a App) Route() Route {
	if len(a.routes) == 0 {
		return RouteRuns
	}
	return a.routes[len(a.routes)-1]
}

func (a App) Theme() theme.Theme {
	return a.theme
}

func (a App) TopOverlay() Overlay {
	if len(a.overlays) == 0 {
		return OverlayNone
	}
	return a.overlays[len(a.overlays)-1]
}

func (a App) ShouldQuit() bool {
	return a.quit
}

func (a App) PollInterval() time.Duration {
	base := a.pollInterval
	if base <= 0 {
		base = initialPollInterval(a.config)
	}
	// A pending load animates the shared spinner: tick at frame rate.
	// A live download does too — its row carries the byte counter and
	// the shared spinner glyph.
	if a.load != nil || a.artifactDownloadLive() {
		return loadFrameInterval
	}
	// A background poll in flight: tick fast so its result drains within
	// a frame of completing, not a full poll interval later. Never
	// slower than the configured base, so a sub-frame poll interval
	// (tests, aggressive configs) still drains on time. The next poll
	// waits for the adaptive interval (startTickPoll's due-gate), so
	// this tightens freshness without busy-polling.
	if a.tickPoll != nil || a.viewer.Pending() {
		return min(loadFrameInterval, base)
	}
	// Tighten the loop while async artifact work (including a parked
	// done-download awaiting its overwrite question) or timed toasts
	// are pending so completions and TTL expiry surface promptly.
	if a.artifactsFetch != nil || a.artifactDownload != nil || a.flakesFetch != nil || a.paceFetch != nil || len(a.toasts.Toasts) > 0 {
		if base > time.Second {
			return time.Second
		}
		return base
	}
	// A poll just drained before its interval elapsed (a fast fetch on
	// a long base): sleep only the time remaining until the next poll
	// is due, not a fresh full interval — otherwise the pre-due drain
	// tick would push the next poll out by nearly a whole interval and
	// roughly double the effective cadence.
	if !a.lastPollStart.IsZero() {
		if remaining := a.pollDueInterval() - time.Since(a.lastPollStart); remaining > 0 && remaining < base {
			return remaining
		}
	}
	return base
}

func (a App) Refresh() (App, bool) {
	changed := false
	// Ticks start after the first paint: the identity lookup begins
	// here, never on the launch path.
	a.viewer.Start()
	if next, ok := a.syncViewer(); ok {
		a = next
		changed = true
	}
	// Always keep the ticked app: discarding it when no toast expired
	// would reset the elapsed clock and make TTLs unreachable.
	var expired bool
	a, expired = a.tickToasts()
	if expired {
		changed = true
	}
	if next, ok := a.drainArtifactDownload(); ok {
		a = next
		changed = true
	}
	if next, ok := a.drainLoad(); ok {
		a = next
		changed = true
	}
	// An approval's outcome lands whatever else is in flight or on top.
	if next, ok := a.drainApprove(); ok {
		a = next
		changed = true
	}
	if a.load != nil {
		// A pending load owns the serial queue: route polling here
		// would block the loop (starving spinner frames) and double-
		// fetch the same surface. Drain + animate only.
		return a, changed
	}
	if a.TopOverlay() != OverlayNone || a.routeInputMode() {
		return a, changed
	}
	if next, ok := a.drainArtifactsFetch(); ok {
		a = next
		changed = true
	}
	if next, ok := a.drainFlakesFetch(); ok {
		a = next
		changed = true
	}
	if next, ok := a.drainPaceFetch(); ok {
		a = next
		changed = true
	}
	a = a.startPaceFetch()
	if next, ok := a.drainVerdictFetch(); ok {
		a = next
		changed = true
	}
	a = a.startVerdictFetch()
	// A completed route poll applies here; then a fresh one starts in
	// the background. The fetch never runs on this goroutine, so a slow
	// poll cannot stall the next keystroke (Task 28). One poll rides at
	// a time, so the cadence follows the adaptive interval — a tick
	// that lands while a poll is still in flight just waits.
	if next, ok := a.drainTickPoll(); ok {
		a = next
		changed = true
	}
	switch a.Route() {
	case RouteRuns:
		return a.startRunsPoll(), changed
	case RouteDetail:
		return a.startDetailPoll(), changed
	case RouteWatch:
		return a.startWatchPoll(), changed
	case RouteWatchBoard:
		return a.startPackPoll(), changed
	default:
		return a, changed
	}
}

// tickToasts advances toast TTLs on poll ticks so timed toasts
// actually expire; before this the TickMsg path was never driven.
func (a App) tickToasts() (App, bool) {
	now := time.Now()
	if a.lastToastTick.IsZero() || len(a.toasts.Toasts) == 0 {
		a.lastToastTick = now
		return a, false
	}
	elapsed := now.Sub(a.lastToastTick)
	a.lastToastTick = now
	before := len(a.toasts.Toasts)
	a.toasts, _ = a.toasts.Update(toast.TickMsg{Elapsed: elapsed})
	return a, len(a.toasts.Toasts) != before
}

func (a App) drainArtifactsFetch() (App, bool) {
	fetch := a.artifactsFetch
	if fetch == nil {
		return a, false
	}
	fetch.mu.Lock()
	defer fetch.mu.Unlock()
	if !fetch.done {
		return a, false
	}
	a.artifactsFetch = nil
	if fetch.err != nil {
		// Artifacts are auxiliary: the screen stays usable, but the
		// failure is surfaced so it cannot masquerade as "no artifacts".
		a.pushToast("artifacts-unavailable", usecase.Resilience{
			Severity: usecase.SeverityWarn,
			Title:    "artifacts unavailable",
			Message:  "could not list this run's artifacts; retry by reopening the run",
		})
		return a, true
	}
	if a.detail.Run.ID != fetch.runID || len(fetch.artifacts) == 0 {
		return a, false
	}
	a.detail = a.detail.WithArtifacts(fetch.artifacts)
	return a, a.Route() == RouteDetail
}

func (a App) drainArtifactDownload() (App, bool) {
	download := a.artifactDownload
	if download == nil {
		return a, false
	}
	download.mu.Lock()
	defer download.mu.Unlock()
	if !download.done {
		// Still in flight: mirror the goroutine's progress atomics
		// into the row annotation and advance the shared spinner.
		return a.syncArtifactProgress(download), true
	}
	if download.err != nil {
		var exists usecase.DestinationExistsError
		if errors.As(download.err, &exists) {
			if a.TopOverlay() == OverlayConfirm {
				// An unrelated confirm owns the y key right now;
				// clobbering it could turn the user's queued answer
				// into a forced overwrite. Park the finished download
				// and deliver the question once the overlay resolves.
				return a, false
			}
			// Not a failure verdict: the destination predates this
			// attempt. Restore the row's pre-attempt state (so a
			// cancelled overwrite strands nothing) and ask; confirm
			// retries with force.
			a.artifactDownload = nil
			a.detail = a.detail.WithDownload(download.artifact.ID, download.prior)
			return a.openOverwriteConfirm(download.artifact, exists.Path), true
		}
		a.artifactDownload = nil
		a.detail = a.detail.WithDownload(download.artifact.ID, detail.DownloadStatus{
			State:  detail.DownloadStateFailed,
			Reason: download.err.Error(),
		})
		a.pushErrorToast("artifact-download-failed", usecase.ResilienceFor(download.err, usecase.ErrorContext{}))
		return a, true
	}
	a.artifactDownload = nil
	files := "files"
	if download.result.FileCount == 1 {
		files = "file"
	}
	path := absArtifactPath(download.result.Path)
	a.detail = a.detail.WithDownload(download.artifact.ID, detail.DownloadStatus{
		State:     detail.DownloadStateDone,
		Path:      path,
		FileCount: download.result.FileCount,
	})
	message := fmt.Sprintf("%s → %s (%d %s)", download.artifact.Name, path, download.result.FileCount, files)
	// Advertise o/y only when they would act on this artifact right
	// now: the toast must not promise keys that point elsewhere.
	if a.Route() == RouteDetail && a.detail.Focus == detail.FocusArtifacts {
		if selected, ok := a.detail.SelectedArtifactModel(); ok && selected.ID == download.artifact.ID {
			message += " · o open · y copy path"
		}
	}
	a.pushToast("artifact-downloaded", usecase.Resilience{
		Severity: usecase.SeverityOK,
		Title:    "artifact downloaded",
		Message:  message,
	})
	return a, true
}

// artifactDownloadLive reports whether a download is still moving —
// the frame-rate tick is for animation, not for parked completions
// waiting out an unrelated confirm.
func (a App) artifactDownloadLive() bool {
	download := a.artifactDownload
	if download == nil {
		return false
	}
	download.mu.Lock()
	defer download.mu.Unlock()
	return !download.done
}

// syncArtifactProgress mirrors the downloader goroutine's atomics into
// the detail model so the artifact row animates: live byte count while
// transferring, an extraction marker after. Caller holds download.mu.
func (a App) syncArtifactProgress(download *artifactDownloadState) App {
	status := detail.DownloadStatus{
		State: detail.DownloadStateDownloading,
		Bytes: download.bytes.Load(),
	}
	if download.extracting.Load() {
		status.State = detail.DownloadStateExtracting
	}
	a.detail = a.detail.WithDownload(download.artifact.ID, status)
	a.detail.SpinnerFrame++
	return a
}

// absArtifactPath normalizes an extraction path for display; the
// downloader root is already absolute in production, so this only
// rescues relative paths from injected test doubles.
func absArtifactPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

func (a App) startArtifactsFetch(run model.Run) App {
	if a.artifactsResolver == nil {
		return a
	}
	if pending := a.artifactsFetch; pending != nil && pending.runID == run.ID {
		return a
	}
	state := &artifactsFetchState{runID: run.ID}
	a.artifactsFetch = state
	resolver := a.artifactsResolver
	go func() {
		artifacts, err := resolver(run)
		state.mu.Lock()
		state.artifacts = artifacts
		state.err = err
		state.done = true
		state.mu.Unlock()
	}()
	return a
}

func (a App) startArtifactDownload(artifact model.Artifact, force bool) App {
	if a.artifactDownloader == nil {
		a.pushErrorToast("artifact-download-unavailable", usecase.ResilienceFor(errors.New("artifact download is not configured"), usecase.ErrorContext{}))
		return a
	}
	// One download at a time: overwriting the pending state would
	// orphan the first goroutine's completion and let the UI lie.
	if a.artifactDownload != nil {
		a.pushToast("artifact-download-busy", usecase.Resilience{
			Severity: usecase.SeverityWarn,
			Title:    "download in progress",
			Message:  "wait for the current artifact download to finish",
		})
		return a
	}
	state := &artifactDownloadState{artifact: artifact, force: force, prior: a.detail.Download(artifact.ID)}
	a.artifactDownload = state
	// The row is the progress surface from the first frame: no toast,
	// the annotation lands where the triggering keypress just was.
	a.detail = a.detail.WithDownload(artifact.ID, detail.DownloadStatus{State: detail.DownloadStateDownloading})
	downloader := a.artifactDownloader
	destDir := a.downloadRoot()
	go func() {
		result, err := downloader(artifact, destDir, force, func(progress usecase.DownloadProgress) {
			state.bytes.Store(progress.Bytes)
			if progress.Phase == usecase.DownloadPhaseExtract {
				state.extracting.Store(true)
			}
		})
		state.mu.Lock()
		state.result = result
		state.err = err
		state.done = true
		state.mu.Unlock()
	}()
	return a
}

// downloadRoot is the directory artifacts extract into — the resolved
// absolute root in production, the CWD when unconfigured (tests).
func (a App) downloadRoot() string {
	if a.artifactDir != "" {
		return a.artifactDir
	}
	return "."
}

func humanArtifactSize(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

func (a App) WelcomeDismissed() bool {
	return a.welcomeDismissed
}

func (a App) DetailModel() detail.Model {
	return a.detail
}

func (a App) InputMode() bool {
	return a.inputMode
}

func (a *App) SetInputMode(enabled bool) {
	a.inputMode = enabled
}

func (a *App) PushRoute(route Route) {
	a.routes = append(a.routes, route)
}

func (a *App) PopRoute() {
	if len(a.routes) > 1 {
		leaving := a.routes[len(a.routes)-1]
		a.routes = a.routes[:len(a.routes)-1]
		// Leaving the failure screen abandons its in-flight scent
		// check: the scan must not keep spending API calls after esc
		// (codex blocker).
		if leaving == RouteFailure {
			a.abandonFlakesScan()
		}
	}
}

func (a *App) toggleTheme() {
	if a.theme.Mode == theme.ModeBramble {
		a.config.Theme = config.ThemeBone
		a.theme = theme.ForMode(theme.ModeBone).For(a.colors)
		return
	}
	a.config.Theme = config.ThemeBramble
	a.theme = theme.ForMode(theme.ModeBramble).For(a.colors)
}

func (a App) routeInputMode() bool {
	switch a.Route() {
	case RouteRuns:
		return a.runs.InputMode
	case RouteLog:
		return a.log.InputMode
	case RouteCaches:
		return a.caches.InputMode
	case RouteDispatch:
		return true
	default:
		return false
	}
}

func (a App) updateRoute(msg KeyMsg) (App, bool) {
	switch a.Route() {
	case RouteRuns:
		return a.updateRuns(msg)
	case RouteDetail:
		return a.updateDetail(msg)
	case RouteFailure:
		return a.updateFailure(msg)
	case RouteLog:
		return a.updateLog(msg)
	case RouteWatch:
		return a.updateWatch(msg)
	case RouteWatchBoard:
		return a.updateWatchBoard(msg)
	case RouteDispatch:
		return a.updateDispatch(msg)
	case RouteDiff:
		return a.updateDiff(msg)
	case RouteFlakes:
		return a.updateFlakes(msg)
	case RouteCaches:
		return a.updateCaches(msg)
	case RouteQueue:
		return a.updateQueue(msg)
	case RouteWorkflows:
		return a.updateWorkflows(msg)
	default:
		return a, false
	}
}

func (a App) updateDiff(msg KeyMsg) (App, bool) {
	before := a.diff
	a.diff = a.diff.Update(diffscreen.KeyMsg{Key: msg.Key})
	switch a.diff.Intent.Kind {
	case diffscreen.IntentOpenFirstBad:
		if a.loadBlocked(loadKindDetail) {
			break
		}
		a = a.loadDetail(a.diff.Verdict.FirstBad)
		a.PushRoute(RouteDetail)
	case diffscreen.IntentBrowser:
		a = a.openExternal(a.diff.Verdict.CompareURL)
	case diffscreen.IntentBack:
		a.PopRoute()
	}
	return a, diffScreenHandled(msg.Key) || before.Selected != a.diff.Selected || a.diff.Intent.Kind != diffscreen.IntentNone
}

// openDiff starts the regression scan for the selected run's workflow
// and routes to the trail screen. The scan is async (Task 220
// invariant): the route pushes immediately and the shared loading body
// holds the pane until the verdict lands.
func (a App) openDiff() App {
	if a.loadBlocked(loadKindDiff) {
		return a
	}
	run, ok := a.runs.SelectedRun()
	if !ok {
		a.pushErrorToast("diff-no-run", usecase.ResilienceFor(fmt.Errorf("no run selected — give the hound a trail to start from"), usecase.ErrorContext{}))
		return a
	}
	a.clearRouteError(RouteDiff)
	a.diff = diffscreen.Model{}
	if a.diffResolver == nil {
		a.setRouteError(RouteDiff, "diff unavailable: live regression scan is not configured")
		a.PushRoute(RouteDiff)
		return a
	}
	resolver := a.diffResolver
	a = a.startLoad(loadKindDiff, "picking up the scent", func(ctx context.Context) func(App) App {
		verdict, err := resolver(ctx, run)
		return func(app App) App {
			if err != nil {
				app.setRouteError(RouteDiff, "diff unavailable: "+err.Error())
				return app
			}
			app.diff = diffscreen.NewModel(verdict)
			return app
		}
	})
	a.PushRoute(RouteDiff)
	return a
}

func diffScreenHandled(key string) bool {
	switch key {
	case "j", "k", "down", "up", "enter", "o", "esc":
		return true
	default:
		return false
	}
}

// openFlakes starts the flake scan for the selected run's workflow and
// routes to the scent check screen. The scan is async (Task 220
// invariant): the route pushes immediately and the shared loading body
// holds the pane until the verdict lands.
func (a App) openFlakes() App {
	if a.loadBlocked(loadKindFlakes) {
		return a
	}
	run, ok := a.runs.SelectedRun()
	if !ok {
		a.pushErrorToast("flakes-no-run", usecase.ResilienceFor(fmt.Errorf("no run selected — give the hound a trail to sniff"), usecase.ErrorContext{}))
		return a
	}
	a.clearRouteError(RouteFlakes)
	if a.flakesResolver == nil {
		a.flakes = flakesscreen.Model{}
		a.setRouteError(RouteFlakes, "flakes unavailable: live flake scan is not configured")
		a.PushRoute(RouteFlakes)
		return a
	}
	key := a.flakeKeyForRun(run)
	if report, ok := a.flakeReports[key]; ok {
		// The session cache answers instantly; no second scan is spent.
		a.flakes = flakesscreen.NewModel(report)
		a.PushRoute(RouteFlakes)
		return a
	}
	a.flakes = flakesscreen.Model{}
	resolver := a.flakesResolver
	a = a.startLoad(loadKindFlakes, "checking the scent", func(ctx context.Context) func(App) App {
		report, err := resolver(ctx, run)
		return func(app App) App {
			if err != nil {
				app.setRouteError(RouteFlakes, "flakes unavailable: "+err.Error())
				return app
			}
			app.flakes = flakesscreen.NewModel(report)
			return app.withFlakeReport(key, report)
		}
	})
	a.PushRoute(RouteFlakes)
	return a
}

func (a App) updateFlakes(msg KeyMsg) (App, bool) {
	before := a.flakes
	a.flakes = a.flakes.Update(flakesscreen.KeyMsg{Key: msg.Key})
	switch a.flakes.Intent.Kind {
	case flakesscreen.IntentOpenRun:
		if a.loadBlocked(loadKindDetail) {
			break
		}
		a = a.loadDetail(a.flakes.Intent.Run)
		a.PushRoute(RouteDetail)
	case flakesscreen.IntentBack:
		a.PopRoute()
	}
	return a, flakesScreenHandled(msg.Key) || before.Selected != a.flakes.Selected || a.flakes.Intent.Kind != flakesscreen.IntentNone
}

func flakesScreenHandled(key string) bool {
	switch key {
	case "j", "k", "down", "up", "enter", "esc":
		return true
	default:
		return false
	}
}

// openQueue diagnoses whether the selected run is blocked by a
// GitHub Actions concurrency group. Like diff/flakes, it routes
// immediately and resolves off the paint path.
func (a App) openQueue() App {
	if a.loadBlocked(loadKindQueue) {
		return a
	}
	run, ok := a.runs.SelectedRun()
	if !ok {
		a.pushErrorToast("queue-no-run", usecase.ResilienceFor(fmt.Errorf("no run selected — choose the pending run first"), usecase.ErrorContext{}))
		return a
	}
	a.clearRouteError(RouteQueue)
	a.queue = queuescreen.Model{}
	if a.queueResolver == nil {
		a.setRouteError(RouteQueue, "queue unavailable: live concurrency diagnostics are not configured")
		a.PushRoute(RouteQueue)
		return a
	}
	resolver := a.queueResolver
	a = a.startLoad(loadKindQueue, "reading GitHub queue", func(ctx context.Context) func(App) App {
		report, err := resolver(ctx, run)
		return func(app App) App {
			if err != nil {
				app.setRouteError(RouteQueue, "queue unavailable: "+err.Error())
				return app
			}
			app.queue = queuescreen.NewModel(report)
			return app
		}
	})
	a.PushRoute(RouteQueue)
	return a
}

func (a App) updateQueue(msg KeyMsg) (App, bool) {
	before := a.queue
	a.queue = a.queue.Update(queuescreen.KeyMsg{Key: msg.Key})
	switch a.queue.Intent.Kind {
	case queuescreen.IntentOpenRun:
		if a.loadBlocked(loadKindDetail) {
			break
		}
		a = a.loadDetail(a.queue.Intent.Run)
		a.PushRoute(RouteDetail)
	case queuescreen.IntentCopy:
		a = a.copyExternal("queue-json", a.queue.Intent.Text)
	case queuescreen.IntentBack:
		a.PopRoute()
	}
	return a, queueScreenHandled(msg.Key) || before.Selected != a.queue.Selected || a.queue.Intent.Kind != queuescreen.IntentNone
}

func queueScreenHandled(key string) bool {
	switch key {
	case "j", "k", "down", "up", "g", "G", "enter", "y", "esc":
		return true
	default:
		return false
	}
}

// flakesFetchState carries the async failure-panel scent check.
// Pointer-held so goroutine completion survives App value copies;
// drained on poll ticks and keypresses (artifacts precedent).
type flakesFetchState struct {
	mu     sync.Mutex
	key    string
	run    model.Run
	report usecase.FlakeReport
	err    error
	done   bool
	cancel context.CancelFunc
}

// startFlakesFetch begins the failure-panel scan off the load slot so
// the failure paint is never blocked. Gated on flake_badges: off
// means the failure screen spends zero flake calls (the :flakes jump
// stays available). Cached verdicts attach without a fetch.
func (a App) startFlakesFetch(run model.Run) App {
	if !a.config.FlakeBadges || a.flakesResolver == nil || run.ID == 0 {
		return a
	}
	key := a.flakeKeyForRun(run)
	if _, ok := a.flakeReports[key]; ok {
		return a.attachFlakePanel()
	}
	if pending := a.flakesFetch; pending != nil && pending.key == key {
		return a
	}
	ctx, cancel := context.WithCancel(context.Background())
	state := &flakesFetchState{key: key, run: run, cancel: cancel}
	a.flakesFetch = state
	resolver := a.flakesResolver
	go func() {
		defer cancel()
		report, err := resolver(ctx, run)
		state.mu.Lock()
		state.report = report
		state.err = err
		state.done = true
		state.mu.Unlock()
	}()
	return a
}

func (a App) drainFlakesFetch() (App, bool) {
	fetch := a.flakesFetch
	if fetch == nil {
		return a, false
	}
	fetch.mu.Lock()
	defer fetch.mu.Unlock()
	if !fetch.done {
		return a, false
	}
	a.flakesFetch = nil
	if errors.Is(fetch.err, context.Canceled) {
		// An intentionally abandoned scan is not a failure — the user
		// navigated away; clear the slot, no toast.
		return a, true
	}
	if fetch.err != nil {
		// The panel is auxiliary: the failure screen stays usable, but
		// the miss must not masquerade as a clean trail.
		a.pushToast("flakes-unavailable", usecase.Resilience{
			Severity: usecase.SeverityWarn,
			Title:    "scent check unavailable",
			Message:  "could not score this trail; jump with :flakes to retry",
		})
		return a, true
	}
	a = a.withFlakeReport(fetch.key, fetch.report)
	return a, a.Route() == RouteFailure || a.Route() == RouteRuns
}

// withFlakeReport stores a verdict in the session cache and folds it
// into every surface that renders from it: run badges and the failure
// panel.
func (a App) withFlakeReport(key string, report usecase.FlakeReport) App {
	reports := make(map[string]usecase.FlakeReport, len(a.flakeReports)+1)
	maps.Copy(reports, a.flakeReports)
	reports[key] = report
	a.flakeReports = reports
	a = a.applyFlakeBadges()
	return a.attachFlakePanel()
}

// applyFlakeBadges marks failing rows whose workflow+branch has a
// non-clean verdict in the session cache. Badges never spend API
// calls: no verdict computed, no badge.
func (a App) applyFlakeBadges() App {
	if !a.config.FlakeBadges {
		return a
	}
	marks := map[int64]bool{}
	for _, run := range a.runs.Context.Runs {
		// A run GitHub could not start ran no job: no flake scent on it.
		if run.Status != model.StatusCompleted || !run.Conclusion.Failing() || run.Conclusion == model.ConclusionStartupFailure {
			continue
		}
		report, ok := a.flakeReports[a.flakeKeyForRun(run)]
		if !ok {
			continue
		}
		if report.Status == usecase.FlakeStatusFlaky || report.Status == usecase.FlakeStatusSuspect {
			marks[run.ID] = true
		}
	}
	if len(marks) > 0 || a.runs.FlakyRuns != nil {
		a.runs.FlakyRuns = marks
	}
	return a
}

// attachFlakePanel folds the cached verdict for the failure screen's
// run into the panel, when the failing job has a non-clean verdict.
func (a App) attachFlakePanel() App {
	run := a.flakePanelRun
	if run.ID == 0 || a.failure.RunID == 0 {
		return a
	}
	report, ok := a.flakeReports[a.flakeKeyForRun(run)]
	if !ok {
		return a
	}
	if job, ok := flakeJobFor(report, a.failure.Report.Job.Name, run.Name); ok {
		a.failure = a.failure.WithFlake(job, report.RunsScanned)
	}
	return a
}

// flakeJobFor finds the verdict entry for the failing job, falling
// back to the workflow-level entry (flaps without attempt data land
// there). Only non-clean jobs are listed, so presence is the verdict.
func flakeJobFor(report usecase.FlakeReport, jobName, workflowName string) (usecase.JobFlake, bool) {
	for _, job := range report.Jobs {
		if job.Job == strings.TrimSpace(jobName) {
			return job, true
		}
	}
	for _, job := range report.Jobs {
		if job.Job == strings.TrimSpace(workflowName) {
			return job, true
		}
	}
	return usecase.JobFlake{}, false
}

// flakeKeyForRun is the session-cache key: the run's workflow identity
// plus the branch its history would be scanned on.
func (a App) flakeKeyForRun(run model.Run) string {
	workflow := firstNonEmpty(run.Path, run.Name)
	if workflow == "" && run.WorkflowID != 0 {
		workflow = strconv.FormatInt(run.WorkflowID, 10)
	}
	return workflow + "|" + firstNonEmpty(run.HeadBranch, a.runs.Context.Branch)
}

// openWorkflows fetches the pack roster through startLoad — never
// on the keypress path (Task 220 invariant) — and routes immediately
// so the shared loading body holds the pane until the list lands.
func (a App) openWorkflows() App {
	if a.loadBlocked(loadKindWorkflows) {
		return a
	}
	a.clearRouteError(RouteWorkflows)
	a.workflows = workflowsscreen.Model{Repo: a.runs.Context.Repo}
	if a.workflowsResolver == nil {
		a.setRouteError(RouteWorkflows, "workflows unavailable: live workflow loader is not configured")
		a.PushRoute(RouteWorkflows)
		return a
	}
	resolver := a.workflowsResolver
	repo := a.runs.Context.Repo
	a = a.startLoad(loadKindWorkflows, "counting the pack", func(ctx context.Context) func(App) App {
		workflows, err := resolver(ctx)
		return func(app App) App {
			if err != nil {
				app.setRouteError(RouteWorkflows, "workflows unavailable: "+err.Error())
				return app
			}
			app.workflows = workflowsscreen.NewModel(repo, workflows)
			return app
		}
	})
	a.PushRoute(RouteWorkflows)
	return a
}

func (a App) updateWorkflows(msg KeyMsg) (App, bool) {
	before := a.workflows
	a.workflows = a.workflows.Update(workflowsscreen.KeyMsg{Key: msg.Key})
	switch a.workflows.Intent.Kind {
	case workflowsscreen.IntentToggle:
		workflow := a.workflows.Intent.Workflow
		action := usecase.ActionDisableWorkflow
		if workflow.State != model.WorkflowStateActive {
			action = usecase.ActionEnableWorkflow
		}
		a = a.handleAction(RouteWorkflows, ActionRequest{
			Action: action,
			Workflow: dispatch.Workflow{
				Name:  workflowDisplayLabel(workflow),
				ID:    workflowToggleIdentifier(workflow),
				State: workflow.State,
			},
		})
	case workflowsscreen.IntentBrowser:
		a = a.openExternal(a.workflows.Intent.Workflow.HTMLURL)
	case workflowsscreen.IntentBack:
		a.PopRoute()
	}
	return a, workflowsScreenHandled(msg.Key) || before.Selected != a.workflows.Selected || a.workflows.Intent.Kind != workflowsscreen.IntentNone
}

func workflowsScreenHandled(key string) bool {
	switch key {
	case "j", "k", "down", "up", "g", "G", "e", "o", "esc":
		return true
	default:
		return false
	}
}

// workflowToggleIdentifier picks the selector the API accepts: the
// workflow file path, else the numeric id.
func workflowToggleIdentifier(workflow model.Workflow) string {
	if strings.TrimSpace(workflow.Path) != "" {
		return strings.TrimSpace(workflow.Path)
	}
	if workflow.ID != 0 {
		return fmt.Sprintf("%d", workflow.ID)
	}
	return ""
}

func workflowDisplayLabel(workflow model.Workflow) string {
	if strings.TrimSpace(workflow.Name) != "" {
		return strings.TrimSpace(workflow.Name)
	}
	return strings.TrimSpace(workflow.Path)
}

func (a App) updateRuns(msg KeyMsg) (App, bool) {
	before := a.runs
	a.runs = a.runs.Update(runs.KeyMsg{Key: msg.Key})
	switch a.runs.Intent.Kind {
	case runs.IntentOpenDetail:
		if a.loadBlocked(loadKindDetail) {
			break
		}
		if run, ok := a.runs.SelectedRun(); ok {
			a = a.loadDetail(run)
		}
		a.PushRoute(RouteDetail)
	case runs.IntentOpenLogs:
		if run, ok := a.runs.SelectedRun(); ok {
			if verdict := a.listVerdict(run); verdict.Verdict == model.VerdictNeverRan {
				a.noJobRan(verdict, run, "no log to open")
				break
			}
		}
		if a.loadBlocked(loadKindLog) {
			break
		}
		if run, ok := a.runs.SelectedRun(); ok {
			a = a.loadLog(run, model.Job{})
		}
		a.PushRoute(RouteLog)
	case runs.IntentWatch:
		// w watches the selected run's whole event group: a single-run
		// group degrades to the classic single-run watch.
		if run, ok := a.runs.SelectedRun(); ok {
			a = a.openPackWatch(run)
		}
	case runs.IntentDispatch:
		if a.loadBlocked(loadKindDispatch) {
			break
		}
		a = a.openDispatch()
	case runs.IntentBrowser:
		if run, ok := a.runs.SelectedRun(); ok {
			a = a.openExternal(selectedRunURL(a.runs.Context.Repo, run))
		}
	case runs.IntentCopy:
		if run, ok := a.runs.SelectedRun(); ok {
			a = a.copyExternal("run-url", selectedRunURL(a.runs.Context.Repo, run))
		}
	case runs.IntentRerun:
		if run, ok := a.runs.SelectedRun(); ok {
			a = a.handleAction(RouteRuns, ActionRequest{Action: usecase.ActionRerunRun, Run: run})
		}
	case runs.IntentRerunFailed:
		if run, ok := a.runs.SelectedRun(); ok {
			a = a.handleAction(RouteRuns, ActionRequest{Action: usecase.ActionRerunFailedJobs, Run: run})
		}
	case runs.IntentCancel:
		if run, ok := a.runs.SelectedRun(); ok {
			a = a.handleAction(RouteRuns, ActionRequest{Action: usecase.ActionCancelRun, Run: run})
		}
	case runs.IntentForceCancel:
		if run, ok := a.runs.SelectedRun(); ok {
			a = a.handleAction(RouteRuns, ActionRequest{Action: usecase.ActionForceCancelRun, Run: run})
		}
	case runs.IntentApprovals:
		if a.loadBlocked(loadKindApprovals) {
			break
		}
		if run, ok := a.runs.SelectedRun(); ok {
			a = a.openApprovals(RouteRuns, run)
		}
	case runs.IntentFilter:
		a = a.applyRunsQuery(runsView{filter: before.Filter, scope: before.Context.Scope, queryError: before.QueryError})
	case runs.IntentLoadMore:
		a = a.loadMoreRuns()
	}
	return a, runsHandled(msg.Key) || before.Selected != a.runs.Selected || before.Filter != a.runs.Filter || before.Draft != a.runs.Draft || before.InputError != a.runs.InputError || before.InputMode != a.runs.InputMode || a.runs.Intent.Kind != runs.IntentNone
}

func (a App) updateDetail(msg KeyMsg) (App, bool) {
	beforeFocus := a.detail.Focus
	beforeJob := a.detail.SelectedJob
	beforeStep := a.detail.SelectedStep
	beforeArtifact := a.detail.SelectedArtifact
	a.detail = a.detail.Update(detail.KeyMsg{Key: msg.Key})
	if verdict, never := a.detailNeverRan(); never && detailNeedsAJob(a.detail.Intent.Kind) {
		// The footer leaves these keys out; pressed anyway, they say why
		// instead of acting on a check run that is no job.
		a.noJobRan(verdict, a.detail.Run, "no job to open, rerun, cancel or watch")
		return a, true
	}
	switch a.detail.Intent.Kind {
	case detail.IntentFailure:
		if a.detailLogNotReady() {
			break
		}
		if a.loadBlocked(loadKindFailure) {
			break
		}
		a = a.loadFailure(a.detail.Run, a.selectedDetailJob())
		a.PushRoute(RouteFailure)
	case detail.IntentLog:
		if a.detailLogNotReady() {
			break
		}
		if a.loadBlocked(loadKindLog) {
			break
		}
		a = a.loadLog(a.detail.Run, a.selectedDetailJob())
		a.PushRoute(RouteLog)
	case detail.IntentWatch:
		if a.loadBlocked(loadKindWatch) {
			break
		}
		a = a.loadWatch(a.detail.Run)
		a.PushRoute(RouteWatch)
	case detail.IntentRerunJob:
		a = a.handleAction(RouteDetail, ActionRequest{Action: usecase.ActionRerunJob, Run: a.detail.Run, Job: a.selectedDetailJob()})
	case detail.IntentRerunFailed:
		a = a.handleAction(RouteDetail, ActionRequest{Action: usecase.ActionRerunFailedJobs, Run: a.detail.Run})
	case detail.IntentCancel:
		a = a.handleAction(RouteDetail, ActionRequest{Action: usecase.ActionCancelRun, Run: a.detail.Run})
	case detail.IntentForceCancel:
		a = a.handleAction(RouteDetail, ActionRequest{Action: usecase.ActionForceCancelRun, Run: a.detail.Run})
	case detail.IntentApprove:
		// A approves what the screen offers: the deploy gate the gate
		// pane names ("A review"), or a held fork run.
		if !a.loadBlocked(loadKindApprovals) {
			a = a.openApprovals(RouteDetail, a.detail.Run)
		}
	case detail.IntentBrowser:
		a = a.openExternal(detailBrowserURL(a.detail))
	case detail.IntentCopyURL:
		a = a.copyExternal("detail-url", selectedRunURL(a.detail.Repo, a.detail.Run))
	case detail.IntentCopySHA:
		a = a.copyExternal("detail-sha", a.detail.Run.HeadSHA)
	case detail.IntentDownloadArtifact:
		a = a.requestArtifactDownload(a.detail.Intent.ArtifactID)
	case detail.IntentOpenArtifactDir:
		a = a.openArtifactDir(a.detail.Intent.ArtifactID)
	case detail.IntentCopyArtifactPath:
		a = a.copyExternal("artifact-path", a.detail.Download(a.detail.Intent.ArtifactID).Path)
	case detail.IntentBack:
		a.PopRoute()
	}
	return a, detailHandled(msg.Key) || beforeFocus != a.detail.Focus || beforeJob != a.detail.SelectedJob || beforeStep != a.detail.SelectedStep || beforeArtifact != a.detail.SelectedArtifact || a.detail.Intent.Kind != detail.IntentNone
}

// detailNeedsAJob reports the detail intents that act on a job: on a
// run in which no job ran each of them could only fail or mislead.
func detailNeedsAJob(kind detail.IntentKind) bool {
	switch kind {
	case detail.IntentFailure, detail.IntentLog, detail.IntentWatch,
		detail.IntentRerunJob, detail.IntentRerunFailed, detail.IntentCancel, detail.IntentForceCancel:
		return true
	}
	return false
}

// detailLogNotReady answers l/⏎ on a job not finished: GitHub serves a
// job's log only once it finishes, so a fetch would only read "no log".
// It says so in a toast and points at w, which follows the steps.
func (a *App) detailLogNotReady() bool {
	job := a.selectedDetailJob()
	if job.ID == 0 {
		if a.detail.Run.Status == model.StatusCompleted || !a.detailLoaded {
			// Finished, or the jobs are still loading: nothing to claim.
			return false
		}
		// A live run GitHub lists no job for has no log to open either.
		a.pushToast("log-not-ready", usecase.Resilience{
			Severity: usecase.SeverityInfo,
			Title:    "log not ready",
			Message:  a.keymap.KeyFor("watch") + " follows the run · no job has started yet",
		})
		return true
	}
	if job.Status == model.StatusCompleted {
		return false
	}
	// The name is GitHub's: control runes never reach the terminal.
	name := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, job.Name)), " ")
	if name == "" {
		name = "this job"
	}
	state := " has not started"
	if job.Status == model.StatusInProgress {
		state = " is still running"
	}
	a.pushToast("log-not-ready", usecase.Resilience{
		Severity: usecase.SeverityInfo,
		Title:    "log not ready",
		Message:  a.keymap.KeyFor("watch") + " follows its steps · " + name + state,
	})
	return true
}

func (a App) requestArtifactDownload(artifactID int64) App {
	for _, artifact := range a.detail.Artifacts {
		if artifact.ID != artifactID {
			continue
		}
		if artifact.Expired {
			a.pushErrorToast("artifact-expired", usecase.ResilienceFor(usecase.ArtifactExpiredError{Name: artifact.Name}, usecase.ErrorContext{}))
			return a
		}
		return a.openDownloadConfirm(artifact)
	}
	return a
}

func (a App) openDownloadConfirm(artifact model.Artifact) App {
	a.clearRouteError(RouteDetail)
	selected := artifact
	a.pendingDownload = &selected
	a.pendingDownloadForce = false
	target := absArtifactPath(filepath.Join(a.downloadRoot(), artifact.Name))
	a.confirm = confirm.New(fmt.Sprintf("Download artifact %q (%s)?\n→ %s/", artifact.Name, humanArtifactSize(artifact.SizeInBytes), target))
	a.pushOverlay(OverlayConfirm)
	return a
}

// openOverwriteConfirm follows a DestinationExistsError: same pending-
// download mechanics, force armed, and a message that names the path
// being replaced. The artifact comes from the download state, not the
// current roster, so recovery survives run navigation.
func (a App) openOverwriteConfirm(artifact model.Artifact, path string) App {
	selected := artifact
	a.pendingDownload = &selected
	a.pendingDownloadForce = true
	a.confirm = confirm.New(fmt.Sprintf("Destination exists:\n→ %s\nOverwrite and re-download %q?", absArtifactPath(path), artifact.Name))
	a.pushOverlay(OverlayConfirm)
	return a
}

func (a App) updateFailure(msg KeyMsg) (App, bool) {
	a.failure.Height = bodyHeight(a.viewportHeight)
	a.failure = a.failure.Update(failure.KeyMsg{Key: msg.Key})
	switch a.failure.Intent.Kind {
	case failure.IntentFullLog:
		a.clearRouteError(RouteLog)
		a.log = a.failureLog
		if len(a.log.Document.Lines) != len(a.failure.Report.Log.Lines) {
			a.log = logscreen.NewModel(a.failure.Report.Log, 1, 6)
		}
		a.log = a.log.JumpToLine(a.failure.Offset)
		a.PushRoute(RouteLog)
	case failure.IntentRerunJob:
		a = a.handleAction(RouteFailure, ActionRequest{Action: usecase.ActionRerunJob, Run: a.detail.Run, Job: a.failure.Report.Job})
	case failure.IntentRerunFailed:
		a = a.handleAction(RouteFailure, ActionRequest{Action: usecase.ActionRerunFailedJobs, Run: a.detail.Run})
	case failure.IntentBrowser:
		a = a.openExternal(failureBrowserURL(a.failure))
	case failure.IntentCopyExcerpt:
		a = a.copyExternal("failure-excerpt", failureExcerptText(a.failure))
	case failure.IntentOpenEvidence:
		if a.loadBlocked(loadKindDetail) {
			break
		}
		a = a.loadDetail(a.failure.Intent.EvidenceRun)
		a.PushRoute(RouteDetail)
	case failure.IntentBack:
		a.PopRoute()
	}
	return a, failureHandled(msg.Key) || a.failure.Intent.Kind != failure.IntentNone
}

// WithViewport records the terminal size so key handling (G, ctrl+d)
// scrolls against the real viewport, not the resolver's default.
func (a App) WithViewport(width, height int) App {
	a.viewportHeight = height
	a.viewportWidth = width
	return a
}

func (a App) updateLog(msg KeyMsg) (App, bool) {
	if a.viewportHeight > 0 {
		if rows := bodyHeight(a.viewportHeight) - 1; rows > 0 {
			a.log.Height = rows
		}
	}
	if a.viewportWidth > 0 {
		a.log.Width = contentWidth(a.viewportWidth)
	}
	if msg.Key == "t" && !a.log.InputMode {
		a.timeJump = timejump.New(a.log.Document)
		a.pushOverlay(OverlayTimeJump)
		return a, true
	}
	if msg.Key == "c" && !a.log.InputMode && a.log.FoldCount() == 0 {
		a.toasts = a.toasts.Dismiss("log-nothing-to-fold")
		a.pushToast("log-nothing-to-fold", usecase.Resilience{
			Severity: usecase.SeverityInfo,
			Title:    "nothing to fold",
			Message:  "no repeating lines; this is the full log",
		})
		return a, true
	}
	before := a.log
	a.log = a.log.Update(logscreen.KeyMsg{Key: msg.Key})
	if msg.Key == "esc" {
		if before.InputMode || before.RangeLabel != "" || before.Search.Query != "" {
			// Esc only cancelled the input, range or search; stay on
			// the log.
			return a, true
		}
		a.PopRoute()
		return a, true
	}
	return a, logHandled(msg.Key) || a.log.Changed(before)
}

func (a App) updateWatch(msg KeyMsg) (App, bool) {
	before := a.watch
	a.watch = a.watch.Update(watch.KeyMsg{Key: msg.Key})
	switch a.watch.Intent.Kind {
	case watch.IntentCancel:
		if !a.watchOnScreen() {
			break
		}
		a = a.handleAction(RouteWatch, ActionRequest{Action: usecase.ActionCancelRun, Run: a.watch.State.Run})
	case watch.IntentDetach:
		a.PopRoute()
	}
	return a, watchHandled(msg.Key) || before.ShowTimestamps != a.watch.ShowTimestamps || a.watch.Intent.Kind != watch.IntentNone
}

func (a App) updateDispatch(msg KeyMsg) (App, bool) {
	beforeFocused := a.dispatch.Focused
	a.dispatch = a.dispatch.Update(dispatch.KeyMsg{Key: msg.Key})
	switch a.dispatch.Intent.Kind {
	case dispatch.IntentSubmit:
		a = a.handleAction(RouteDispatch, ActionRequest{Action: usecase.ActionDispatch, Workflow: a.dispatch.Workflow, Dispatch: a.dispatch.Intent.Request})
	case dispatch.IntentCancel:
		a.PopRoute()
		return a, true
	}
	return a, dispatchHandled(msg.Key) || beforeFocused != a.dispatch.Focused || a.dispatch.Intent.Kind != dispatch.IntentNone
}

func (a App) updateCaches(msg KeyMsg) (App, bool) {
	before := a.caches
	a.caches = a.caches.Update(caches.KeyMsg{Key: msg.Key})
	switch a.caches.Intent.Kind {
	case caches.IntentDelete:
		a = a.openCacheDeleteConfirm(CacheDeleteRequest{ID: a.caches.Intent.CacheID}, a.caches.Intent.Key, 1)
	case caches.IntentDeleteKey:
		key := a.caches.Intent.Key
		a = a.openCacheDeleteConfirm(CacheDeleteRequest{Key: key}, key, a.caches.MatchCount(key))
	case caches.IntentBack:
		a.PopRoute()
	}
	changed := before.Selected != a.caches.Selected ||
		before.Filter != a.caches.Filter ||
		before.InputMode != a.caches.InputMode ||
		before.SortBy != a.caches.SortBy ||
		a.caches.Intent.Kind != caches.IntentNone
	return a, cachesHandled(msg.Key) || changed
}

// openCaches starts the kennel fetch off the keypress path (Task 220
// invariant) and routes to the screen; the shared loading body covers
// the gap.
func (a App) openCaches() App {
	a.clearRouteError(RouteCaches)
	if a.cachesResolver == nil {
		a.setRouteError(RouteCaches, "kennel unavailable: live GitHub cache loader is not configured")
		a.PushRoute(RouteCaches)
		return a
	}
	if a.loadBlocked(loadKindCaches) {
		return a
	}
	resolver := a.cachesResolver
	repo := a.runs.Context.Repo
	a = a.startLoad(loadKindCaches, "sniffing the kennel", func(ctx context.Context) func(App) App {
		data, err := resolver(ctx)
		return func(app App) App {
			if err != nil {
				app.setRouteError(RouteCaches, "kennel unavailable: "+err.Error())
				return app
			}
			app.caches = caches.NewModel(repo, data)
			return app
		}
	})
	a.PushRoute(RouteCaches)
	return a
}

// openCacheDeleteConfirm gates every eviction behind the shared
// confirm overlay, match count first — a key can cover several
// caches and the user must see how many before anything is dug up.
func (a App) openCacheDeleteConfirm(request CacheDeleteRequest, key string, matches int) App {
	if matches <= 0 {
		return a
	}
	a.clearRouteError(RouteCaches)
	pending := request
	a.pendingCacheDelete = &pending
	a.confirm = confirm.New(cacheDeleteConfirmMessage(request, key, matches, a.caches))
	a.pushOverlay(OverlayConfirm)
	return a
}

func cacheDeleteConfirmMessage(request CacheDeleteRequest, key string, matches int, m caches.Model) string {
	label := cacheKeyLabel(key)
	if request.ID != 0 {
		size := ""
		for _, cache := range m.Caches {
			if cache.ID == request.ID {
				size = caches.HumanSize(cache.SizeInBytes)
			}
		}
		return fmt.Sprintf("dig up 1 cache — %q (%s)?", label, size)
	}
	noun := "caches"
	if matches == 1 {
		noun = "cache"
	}
	return fmt.Sprintf("dig up %d %s keyed %q (%s)?", matches, noun, label, caches.HumanSize(m.KeyBytes(key)))
}

// cacheKeyLabel keeps hash-suffixed cache keys readable in the
// confirm overlay.
func cacheKeyLabel(key string) string {
	runes := []rune(key)
	if len(runes) <= 48 {
		return key
	}
	return string(runes[:47]) + "…"
}

// startCacheDelete runs the eviction off the keypress path through
// the shared load slot; the result folds into the kennel locally so
// no extra listing call is spent.
func (a App) startCacheDelete(request CacheDeleteRequest) App {
	if a.cacheDeleter == nil {
		a.pushErrorToast("cache-delete-unavailable", usecase.ResilienceFor(errors.New("cache eviction is not configured"), usecase.ErrorContext{}))
		return a
	}
	deleter := a.cacheDeleter
	return a.startLoad(loadKindCaches, "digging it up", func(ctx context.Context) func(App) App {
		count, err := deleter(ctx, request)
		return func(app App) App {
			if err != nil {
				app.pushErrorToast("cache-delete-failed", usecase.ResilienceFor(err, usecase.ErrorContext{}))
				return app
			}
			if request.ID != 0 {
				app.caches = app.caches.WithoutCache(request.ID)
			} else {
				app.caches = app.caches.WithoutKey(request.Key)
			}
			message := "dug that one up."
			if count > 1 {
				message = "dug up " + numfmt.Group(count) + " caches."
			}
			app.pushToast("cache-deleted", usecase.Resilience{
				Severity: usecase.SeverityOK,
				Title:    message,
				Message:  caches.UsageLine(app.caches.Usage, app.caches.Cap),
			})
			return app
		}
	})
}

func cachesHandled(key string) bool {
	switch key {
	case "j", "k", "down", "up", "g", "G", "s", "/", "d", "D", "enter", "backspace", "esc":
		return true
	default:
		return len([]rune(key)) == 1
	}
}

// debugNose renders the rerun confirm's debug-logging state. Hound
// voice: the debug nose sniffs out runner diagnostics.
func debugNose(on bool) string {
	if on {
		return " · debug nose: on"
	}
	return " · debug nose: off"
}

// rerunFamily reports whether an action supports debug logging.
func rerunFamily(action usecase.Action) bool {
	switch action {
	case usecase.ActionRerunRun, usecase.ActionRerunFailedJobs, usecase.ActionRerunJob:
		return true
	default:
		return false
	}
}

func (a App) updateConfirm(msg KeyMsg) (App, bool) {
	if msg.Key == "d" {
		if pending := a.pendingAction; pending != nil && rerunFamily(pending.request.Action) {
			// Clone before mutating: App copies share the pointer, and
			// in-place edits would leak into historical values.
			toggled := *pending
			toggled.request.Debug = !toggled.request.Debug
			a.pendingAction = &toggled
			a.confirm = confirm.New(confirmMessage(toggled.request))
			return a, true
		}
	}
	a.confirm = a.confirm.Update(confirm.KeyMsg{Key: msg.Key})
	switch a.confirm.Intent.Kind {
	case confirm.IntentConfirm:
		pending := a.pendingAction
		pendingDownload := a.pendingDownload
		pendingForce := a.pendingDownloadForce
		pendingCacheDelete := a.pendingCacheDelete
		a = a.closeConfirm()
		if pendingDownload != nil {
			return a.startArtifactDownload(*pendingDownload, pendingForce), true
		}
		if pendingCacheDelete != nil {
			return a.startCacheDelete(*pendingCacheDelete), true
		}
		if pending != nil && pending.request.Action == usecase.ActionApproveRun {
			return a.startApproveRuns(pending.route, pending.request), true
		}
		if pending != nil {
			var accepted bool
			a, accepted = a.executeAction(pending.route, pending.request)
			if accepted && workflowToggleFamily(pending.request.Action) {
				// The landing state is derived, never re-fetched: the
				// toggle stays exactly one API call. The cached
				// dispatch roster flips too so the picker's badge and
				// refusal stay truthful without a refetch.
				enabled := pending.request.Action == usecase.ActionEnableWorkflow
				a.workflows = a.workflows.WithToggled(pending.request.Workflow.ID, enabled)
				state := model.WorkflowStateDisabledManually
				if enabled {
					state = model.WorkflowStateActive
				}
				for i := range a.dispatchWorkflows {
					if a.dispatchWorkflows[i].ID == pending.request.Workflow.ID {
						a.dispatchWorkflows[i].State = state
					}
				}
			}
			if accepted && deploymentReviewFamily(pending.request.Action) && a.TopOverlay() == OverlayApprovals {
				// The gate was acted on: the overlay beneath has
				// nothing left to offer. A refusal keeps it open with
				// the picks and comment intact for a retry.
				a.PopOverlay()
				a.approvals = approvals.Model{}
			}
		}
		return a, true
	case confirm.IntentCancel:
		a = a.closeConfirm()
		return a, true
	default:
		return a, false
	}
}

func (a App) updateTimeJump(msg KeyMsg) (App, bool) {
	switch msg.Key {
	case "esc":
		a.PopOverlay()
		a.timeJump = timejump.Model{}
		return a, true
	case "enter":
		next, action := a.timeJump.Commit()
		a.timeJump = next
		switch action.Kind {
		case timejump.ActionJump:
			a.PopOverlay()
			a.log = a.log.JumpToLine(action.Line)
			a.log.LastJump = a.timeJumpBreadcrumb()
			a.timeJump = timejump.Model{}
		case timejump.ActionRelative:
			a.PopOverlay()
			a.log = a.log.JumpRelative(action.DeltaSeconds)
			a.log.LastJump = a.timeJumpBreadcrumb()
			a.timeJump = timejump.Model{}
		case timejump.ActionRange:
			a.PopOverlay()
			a.log = a.log.SetRange(action.Line, action.EndLine, strings.TrimSpace(a.timeJump.Input))
			a.timeJump = timejump.Model{}
		case timejump.ActionInvalid:
			// Feedback is set on the model; the modal stays open.
		}
		return a, true
	default:
		a.timeJump = a.timeJump.Update(msg.Key)
		return a, true
	}
}

// timeJumpBreadcrumb names what was jumped to for the log header.
func (a App) timeJumpBreadcrumb() string {
	if input := strings.TrimSpace(a.timeJump.Input); input != "" {
		return input
	}
	if len(a.timeJump.Entries) > a.timeJump.Selected {
		entry := a.timeJump.Entries[a.timeJump.Selected]
		if entry.Clock != "" {
			return entry.Clock
		}
		return entry.Label
	}
	return ""
}

func (a App) updatePalette(msg KeyMsg) (App, bool) {
	// The palette types every key, except ? for help while help is on
	// its default key; a moved help key leaves ? to be typed.
	if msg.Key == "?" && a.keymap.KeyFor("help") == "?" {
		a.pushOverlay(OverlayHelp)
		return a, true
	}
	switch msg.Key {
	case "esc":
		a.PopOverlay()
		return a, true
	case "ctrl+c":
		a.quit = true
		return a, true
	}
	before := a.palette
	a.palette = a.palette.Update(palette.KeyMsg{Key: msg.Key})
	if a.palette.Intent.Route != "" {
		a = a.handlePaletteIntent(a.palette.Intent)
		return a, true
	}
	return a, before.Query != a.palette.Query || before.Selected != a.palette.Selected || paletteHandled(msg.Key)
}

// abandonFlakesScan cancels the in-flight failure-panel scan. Any
// navigation that leaves the failure screen must call it — the scan
// must not keep spending API calls behind the user's back.
func (a *App) abandonFlakesScan() {
	if fetch := a.flakesFetch; fetch != nil && fetch.cancel != nil {
		fetch.cancel()
	}
}

func (a App) handlePaletteIntent(intent palette.Intent) App {
	if a.Route() == RouteFailure {
		// Palette jumps replace the route stack outright and never go
		// through PopRoute — abandon the scan here too.
		a.abandonFlakesScan()
	}
	switch intent.Route {
	case "runs":
		a.PopOverlay()
		a.routes = []Route{RouteRuns}
	case "runs --all":
		a.PopOverlay()
		a = a.leaveForRuns()
		if a.runs.Context.Scope != usecase.LaunchScopeRepo || len(a.runs.Context.RepoRuns) == 0 {
			before := runsView{filter: a.runs.Filter, scope: a.runs.Context.Scope, queryError: a.runs.QueryError}
			a.runs = a.runs.WithScope(usecase.LaunchScopeRepo)
			if a.runs.Intent.Kind == runs.IntentFilter {
				a = a.applyRunsQuery(before)
			}
		}
	case "run:failed", "runs:mine", "runs:all-actors":
		// Each changes one constraint and keeps the rest of the query.
		a.PopOverlay()
		a = a.leaveForRuns()
		before := runsView{filter: a.runs.Filter, scope: a.runs.Context.Scope, queryError: a.runs.QueryError}
		key, value := "status", "failure"
		switch intent.Route {
		case "runs:mine":
			key, value = "actor", runs.MeActor
		case "runs:all-actors":
			key, value = "actor", ""
		}
		a.runs = a.runs.Apply(runs.WithToken(a.runs.Filter, key, value))
		a = a.applyRunsQuery(before)
	case "artifacts":
		a.PopOverlay()
		if run, ok := a.runs.SelectedRun(); ok {
			a = a.loadDetail(run)
			a.routes = []Route{RouteRuns, RouteDetail}
			a.detail = a.detail.Update(detail.KeyMsg{Key: "a"})
		}
	case "approvals":
		a.PopOverlay()
		if run, ok := a.runs.SelectedRun(); ok {
			a = a.openApprovals(RouteRuns, run)
		}
	case string(RouteWatch):
		a.PopOverlay()
		if run, ok := a.runs.SelectedRun(); ok {
			a = a.openPackWatch(run)
		}
	case string(RouteCaches):
		a.PopOverlay()
		a = a.openCaches()
	case string(RouteQueue):
		a.PopOverlay()
		a = a.openQueue()
	case string(RouteDispatch):
		a = a.openDispatchFromPalette(intent.Value)
	case string(RouteDiff):
		a.PopOverlay()
		a = a.openDiff()
	case string(RouteFlakes):
		a.PopOverlay()
		a = a.openFlakes()
	case string(RouteWorkflows):
		a.PopOverlay()
		a = a.openWorkflows()
	case "theme":
		a.PopOverlay()
		a.toggleTheme()
	}
	return a
}

func (a App) openPalette() App {
	// Palette enrichment uses only already-cached workflows: the
	// invariant forbids a network fetch on the ':' keystroke. The
	// generic dispatch item stays available and openDispatch resolves
	// (async) when the user actually selects it.
	a.palette = palette.New(paletteItems(a.keymap, a.dispatchWorkflows))
	a.pushOverlay(OverlayPalette)
	return a
}

func (a App) openDispatchFromPalette(value string) App {
	if strings.TrimSpace(value) != "" {
		if workflow, ok := a.dispatchWorkflowByValue(value); ok {
			if refused, refusal := dispatchOffDutyRefusal(workflow); refused {
				a.PopOverlay()
				a.pushToast("dispatch-workflow-offduty", refusal)
				return a
			}
			a.PopOverlay()
			a.dispatch = dispatch.NewModel(workflow)
			a.PushRoute(RouteDispatch)
			return a
		}
		a.pushErrorToast("dispatch-workflow-missing", usecase.ResilienceFor(fmt.Errorf("dispatch workflow %q is no longer available", value), usecase.ErrorContext{}))
		return a
	}
	a.PopOverlay()
	return a.openDispatch()
}

// pushOverlay raises o to the top. An overlay already open is returned
// to, closing those above it, never stacked a second time.
func (a *App) pushOverlay(o Overlay) {
	if i := slices.Index(a.overlays, o); i >= 0 {
		a.overlays = a.overlays[:i+1]
		return
	}
	a.overlays = append(a.overlays, o)
}

func (a *App) PopOverlay() {
	if len(a.overlays) > 0 {
		a.overlays = a.overlays[:len(a.overlays)-1]
	}
}

// openApprovals fetches the selected waiting run's gate list through
// startLoad — never on the keypress path — and opens the overlay when
// it lands. Non-waiting runs get a truthful toast instead.
func (a App) openApprovals(route Route, run model.Run) App {
	if verdict, _ := model.ClassifyRun(run, nil); verdict.WaitingOnPerson() {
		return a.openApproveRun(route, run)
	}
	if run.Status != model.StatusWaiting {
		a.pushToast("approvals-no-gate", usecase.Resilience{
			Severity: usecase.SeverityInfo,
			Title:    "no gate here",
			Message:  "this run is not waiting on a deploy review",
		})
		return a
	}
	if a.approvalsResolver == nil {
		a.pushErrorToast("approvals-unavailable", usecase.ResilienceFor(errors.New("deploy approvals are not configured"), usecase.ErrorContext{}))
		return a
	}
	resolver := a.approvalsResolver
	return a.startLoad(loadKindApprovals, "checking the gate", func(ctx context.Context) func(App) App {
		pending, err := resolver(ctx, run)
		return func(app App) App {
			if err != nil {
				app.pushErrorToast("approvals-fetch-failed", usecase.ResilienceFor(err, usecase.ErrorContext{}))
				return app
			}
			if len(pending) == 0 {
				app.pushToast("approvals-empty", usecase.Resilience{
					Severity: usecase.SeverityInfo,
					Title:    "no gate here",
					Message:  "nothing is pending review on this run",
				})
				return app
			}
			app.approvals = approvals.NewModel(run, pending)
			app.pushOverlay(OverlayApprovals)
			return app
		}
	})
}

func (a App) updateApprovals(msg KeyMsg) (App, bool) {
	if !a.approvals.CommentMode {
		switch msg.Key {
		case "esc":
			a.PopOverlay()
			a.approvals = approvals.Model{}
			return a, true
		case "?":
			a.pushOverlay(OverlayHelp)
			return a, true
		case "q", "ctrl+c":
			a.quit = true
			return a, true
		}
	}
	before := a.approvals
	a.approvals = a.approvals.Update(approvals.KeyMsg{Key: msg.Key})
	switch a.approvals.Intent.Kind {
	case approvals.IntentApprove:
		a = a.handleAction(RouteRuns, ActionRequest{
			Action:       usecase.ActionApproveDeployment,
			Run:          a.approvals.Run,
			Environments: a.approvals.Intent.Environments,
			Comment:      a.approvals.Intent.Comment,
		})
	case approvals.IntentReject:
		a = a.handleAction(RouteRuns, ActionRequest{
			Action:       usecase.ActionRejectDeployment,
			Run:          a.approvals.Run,
			Environments: a.approvals.Intent.Environments,
			Comment:      a.approvals.Intent.Comment,
		})
	}
	changed := before.Selected != a.approvals.Selected ||
		before.CommentMode != a.approvals.CommentMode ||
		before.Comment != a.approvals.Comment ||
		before.Notice != a.approvals.Notice ||
		len(before.PickedEnvironments()) != len(a.approvals.PickedEnvironments()) ||
		a.approvals.Intent.Kind != approvals.IntentNone
	return a, changed || len([]rune(msg.Key)) == 1
}

// workflowToggleFamily reports whether an action is a workflow
// enable/disable; confirming one flips the pack badge locally.
func workflowToggleFamily(action usecase.Action) bool {
	switch action {
	case usecase.ActionEnableWorkflow, usecase.ActionDisableWorkflow:
		return true
	default:
		return false
	}
}

// deploymentReviewFamily reports whether an action is a deploy-gate
// review; confirming one also closes the approvals overlay beneath.
func deploymentReviewFamily(action usecase.Action) bool {
	switch action {
	case usecase.ActionApproveDeployment, usecase.ActionRejectDeployment:
		return true
	default:
		return false
	}
}

func (a App) loadDetail(run model.Run) App {
	a.clearRouteError(RouteDetail)
	// The skeleton paints immediately from cached run data; jobs fold
	// in when the resolver returns. The repo breadcrumb must stay
	// truthful even while loading. Download verdicts are keyed by
	// globally-unique artifact IDs, so carrying the map across run
	// navigation keeps ✓ rows truthful when the user returns.
	downloads := a.detail.Downloads
	a.detailGen++
	a.detailLoaded = false
	a.detail = DetailModelForRun(run).WithRepo(a.runs.Context.Repo)
	a.detail.Downloads = downloads
	if a.detailResolver == nil {
		return a.startArtifactsFetch(run)
	}
	resolver := a.detailResolver
	a = a.startLoad(loadKindDetail, "fetching jobs", func(ctx context.Context) func(App) App {
		resolved, err := resolver(ctx, run)
		return func(app App) App {
			if app.detail.Run.ID != run.ID {
				// The user opened a different run meanwhile; this
				// result no longer has a home.
				return app
			}
			if err != nil {
				app.setRouteError(RouteDetail, "detail unavailable: "+err.Error())
				return app
			}
			// Artifacts race jobs: the async artifacts fetch may have
			// landed on the skeleton already — carry it over.
			if len(app.detail.Artifacts) > 0 && len(resolved.Artifacts) == 0 {
				resolved = resolved.WithArtifacts(app.detail.Artifacts)
			}
			// Download statuses are session truth keyed by artifact
			// ID: a fresh detail model must not erase ✓/✗ verdicts.
			resolved.Downloads = app.detail.Downloads
			app.detail = resolved
			app.detailLoaded = true
			return app
		}
	})
	return a.startArtifactsFetch(run)
}

// applyRunsQuery loads the applied runs query. Every result checks the
// generation it was started for, so a slow response can never replace
// a newer query's rows.
func (a App) applyRunsQuery(before runsView) App {
	a.runsGen++
	a.clearRouteError(RouteRuns)
	if a.runsRevert == nil || a.load == nil || a.load.kind != loadKindRuns {
		// While reloads chain, keep the oldest view whose rows are on
		// screen.
		a.runsRevert = &before
	}
	if q, _ := runs.ParseQuery(a.runs.Filter); q.Actor == runs.MeActor {
		// Re-applying is how the user retries a failed @me lookup.
		a.viewer.Retry()
	}
	if a.runs.DataCurrent() {
		// Only text tokens changed: the loaded rows answer them. A load
		// still running for an older query must not land afterwards.
		if load := a.load; load != nil && load.kind == loadKindRuns {
			if load.cancel != nil {
				load.cancel()
			}
			a.load = nil
		}
		a.runsRevert = nil
		return a
	}
	a = a.reloadRuns()
	if a.load == nil || a.load.kind != loadKindRuns {
		// No reload started (none configured, or refused): nothing for
		// Esc to cancel back from.
		a.runsRevert = nil
	}
	return a
}

// restoreRunsView returns to a view after its replacement's reload was
// cancelled: its rows, or the reason it had none. A view whose rows are
// not its own reloads instead of passing another query's rows off.
func (a App) restoreRunsView(view runsView) App {
	a.runs = a.runs.Restore(view.filter, view.scope)
	a.runs.QueryError = view.queryError
	a.runsGen++
	a.runsRevert = nil
	if view.queryError == "" && !a.runs.DataCurrent() {
		return a.reloadRuns()
	}
	return a
}

// leaveForRuns makes the runs list the only route for a palette jump.
// A pending load of another kind belongs to the route being left: it is
// cancelled so the runs reload is not refused behind it.
func (a App) leaveForRuns() App {
	if load := a.load; load != nil && load.kind != loadKindRuns {
		if load.cancel != nil {
			load.cancel()
		}
		a.load = nil
	}
	a.routes = []Route{RouteRuns}
	a.runs.InputMode = false
	return a
}

func (a App) reloadRuns() App {
	a.clearRouteError(RouteRuns)
	if a.runsResolver == nil {
		a.setRouteError(RouteRuns, "runs filter unavailable: live GitHub runs loader is not configured")
		return a
	}
	q, _ := runs.ParseQuery(a.runs.Filter)
	filter := runsFilterFor(a.runs.Context, a.config.PerPage, q)
	resolver, viewer := a.runsResolver, a.viewer
	// The result belongs to the scope and query that REQUESTED it: a
	// local scope toggle mid-flight must not receive another scope's
	// rows, and a newer query must not receive this one's.
	gen, requestScope, key := a.runsGen, a.runs.Context.Scope, q.ServerKey()
	return a.startLoad(loadKindRuns, runsLoadLabel(a.runs.Filter, viewer.Login() != ""), func(ctx context.Context) func(App) App {
		resolved, err := fetchRuns(ctx, resolver, viewer, filter, q.Actor)
		return func(app App) App {
			if app.runsGen != gen {
				return app
			}
			app.runsRevert = nil
			if err != nil {
				// A failure for a scope the user has left stays with that
				// scope's stale cache; it must not blank this one.
				if !errors.Is(err, context.Canceled) && app.runs.Context.Scope == requestScope {
					app.runs.QueryError = runsQueryError(err)
				}
				return app
			}
			app = app.storeRuns(requestScope, key, resolved.rows)
			app.runsConfirmed = confirmedAt(app.runsConfirmed, resolved.rows, resolved.at)
			if app.runs.Context.Scope != requestScope {
				// The user moved to another scope while this was in
				// flight: the result stays parked in its cache slot,
				// with the paging it came with.
				app.runs = app.runs.RecordPaging(requestScope, runs.Paging{Page: 1, HasMore: resolved.full})
				return app
			}
			app.runs.Context.Page = 1
			app.runs.Context.PerPage = perPageFor(app.runs.Context, app.config.PerPage)
			app.runs.Context.HasMore = resolved.full
			app.runs.Selected = 0
			return app
		}
	})
}

// fetchedRuns is one list-runs page after actor narrowing. Full says
// GitHub filled the page, so more may follow even when narrowing kept
// few rows.
type fetchedRuns struct {
	rows []model.Run
	full bool
	// at is when the response arrived.
	at time.Time
	// Unfinished rows past page 1, re-read by ID at refreshedAt: the
	// ones to keep, the ones that left the status filter, and every
	// one asked about.
	refreshed   []model.Run
	dropped     []model.Run
	tried       []int64
	refreshedAt time.Time
}

// fetchRuns resolves actor:@me through the shared identity lookup, then
// lists runs. An unresolved @me is an error, never an unfiltered list.
func fetchRuns(ctx context.Context, resolver func(context.Context, usecase.RunFilter) ([]model.Run, error), viewer *viewerCache, filter usecase.RunFilter, actor string) (fetchedRuns, error) {
	if actor == runs.MeActor {
		login, err := viewer.Resolve(ctx)
		if err != nil {
			return fetchedRuns{}, err
		}
		filter.Actor = login
	}
	page, err := resolver(ctx, filter)
	if err != nil {
		return fetchedRuns{}, err
	}
	perPage := filter.PerPage
	if perPage <= 0 {
		perPage = config.Default().PerPage
	}
	return fetchedRuns{rows: usecase.KeepActorRuns(page, filter.Actor), full: len(page) >= perPage, at: time.Now()}, nil
}

// storeRuns records rows for a scope with the server filter they were
// fetched under. The key map is copied, never shared with older App
// values.
func (a App) storeRuns(scope usecase.LaunchScope, key string, rows []model.Run) App {
	switch scope {
	case usecase.LaunchScopeBranch:
		a.runs.Context.BranchRuns = rows
	case usecase.LaunchScopeRepo:
		a.runs.Context.RepoRuns = rows
	}
	keys := maps.Clone(a.runs.DataKeys)
	if keys == nil {
		keys = map[usecase.LaunchScope]string{}
	}
	keys[scope] = key
	a.runs.DataKeys = keys
	if a.runs.Context.Scope == scope {
		a.runs.Context.Runs = rows
		a.runs.QueryError = ""
	}
	return a
}

// runsQueryError says why the applied query has nothing to show; it
// replaces the rows rather than leaving another filter's rows on view.
func runsQueryError(err error) string {
	var viewerErr usecase.ViewerError
	if errors.As(err, &viewerErr) {
		return viewerErr.Error()
	}
	return "couldn't load runs: " + err.Error()
}

// syncViewer folds a landed identity lookup into the runs model so the
// header and the @me summary repaint.
func (a App) syncViewer() (App, bool) {
	login := a.viewer.Login()
	if login == "" || login == a.runs.Viewer {
		return a, false
	}
	a.runs.Viewer = login
	return a, true
}

// runsLoadLabel keeps the loading line hound-voiced per query.
func runsLoadLabel(query string, viewerKnown bool) string {
	q, _ := runs.ParseQuery(query)
	if q.Actor == runs.MeActor && !viewerKnown {
		return "picking up your scent"
	}
	if q.Actor == "" && q.Branch == "" && q.Event == "" && q.SHA == "" && len(q.Text) == 0 {
		switch q.Status {
		case "":
			return "fetching the pack"
		case string(model.ConclusionFailure):
			return "sniffing out failing runs"
		case string(model.StatusInProgress):
			return "sniffing out running runs"
		case string(model.ConclusionSuccess):
			return "sniffing out passing runs"
		}
	}
	return "sniffing out /" + strings.TrimSpace(query)
}

func (a App) loadMoreRuns() App {
	if !a.runs.DataCurrent() {
		// Stale rows are only a preview of the query: there is nothing
		// trustworthy to extend until the reload lands.
		return a
	}
	q, _ := runs.ParseQuery(a.runs.Filter)
	filter := runsFilterFor(a.runs.Context, a.config.PerPage, q)
	perPage := perPageFor(a.runs.Context, a.config.PerPage)
	nextPage := a.runs.Context.Page + 1
	if nextPage <= 1 {
		nextPage = 2
	}
	filter.PerPage = perPage
	filter.Page = nextPage
	a.clearRouteError(RouteRuns)
	if a.runsResolver == nil {
		a.setRouteError(RouteRuns, "next page unavailable: live GitHub runs loader is not configured")
		return a
	}
	resolver, viewer := a.runsResolver, a.viewer
	gen, requestScope := a.runsGen, a.runs.Context.Scope
	return a.startLoad(loadKindRuns, "fetching more runs", func(ctx context.Context) func(App) App {
		resolved, err := fetchRuns(ctx, resolver, viewer, filter, q.Actor)
		return func(app App) App {
			if app.runsGen != gen || app.runs.Context.Scope != requestScope {
				// The page belongs to a query or scope the user already
				// left; appending it would corrupt the active listing.
				return app
			}
			if err != nil {
				return app.handleRunsError(RouteRuns, "runs-page", "next page failed: "+err.Error(), err)
			}
			app.runs.Context.Page = nextPage
			app.runs.Context.PerPage = perPage
			// Only the rows the page adds count as read; listed copies stay as they were.
			added := dedupeNewRuns(app.runs.Context.Runs, resolved.rows)
			_ = app.appendActiveRuns(resolved.rows)
			app.runsConfirmed = confirmedAt(app.runsConfirmed, added, resolved.at)
			// A full page that deduped (or narrowed) to nothing still means
			// deeper pages exist (high-velocity repos shift runs between
			// pages); latching HasMore=false there froze pagination on
			// openclaw-sized repos.
			app.runs.Context.HasMore = resolved.full
			return app
		}
	})
}

// startRunsPoll snapshots the applied query and fetches the runs list
// in the background. The result folds in via applyRunsRefresh at drain
// time — never synchronously on the event loop.
func (a App) startRunsPoll() App {
	if a.runsResolver == nil {
		return a
	}
	q, _ := runs.ParseQuery(a.runs.Filter)
	filter := runsFilterFor(a.runs.Context, a.config.PerPage, q)
	filter.Page = 1
	resolver, viewer, key, gen := a.runsResolver, a.viewer, q.ServerKey(), a.runsGen
	refresher, unfinished := a.runRefresher, a.refreshCandidates(maxRunRefreshes)
	sniff := a.runs.Context.Cached && a.runs.Context.Scope == usecase.LaunchScopeBranch && len(a.runs.Context.RepoRuns) == 0
	return a.startTickPoll(RouteRuns, a.pollIdentity(RouteRuns), func(ctx context.Context) func(App) App {
		resolved, err := fetchRuns(ctx, resolver, viewer, filter, q.Actor)
		var repoRows []model.Run
		if err == nil && sniff {
			repoFilter := filter
			repoFilter.Branch = ""
			if repo, repoErr := fetchRuns(ctx, resolver, viewer, repoFilter, q.Actor); repoErr == nil {
				repoRows = repo.rows
			}
		}
		if err == nil && refresher != nil {
			resolved.refreshed, resolved.dropped, resolved.tried = refreshUnfinished(ctx, refresher, unfinished, resolved.rows, filter.Status)
			resolved.refreshedAt = time.Now()
		}
		return func(app App) App {
			if app.runsGen != gen {
				// Re-applied meanwhile (a retry): this answer is stale.
				return app
			}
			app = app.applyRunsRefresh(resolved, err, key)
			if repoRows != nil {
				app.runs.Context.RepoRuns = repoRows
				if app.runs.Context.Notice == "" {
					app.runs.Context.Notice = usecase.RepoActivityNotice(filter.Branch, resolved.rows, repoRows)
				}
			}
			return app
		}
	})
}

// applyRunsRefresh folds a completed runs poll into the app. Selection
// is re-read here, not at fetch time, so a cursor moved while the poll
// was in flight is preserved. Rows fetched under another filter are
// replaced, not merged: a poll is also how a failed query heals.
func (a App) applyRunsRefresh(fetched fetchedRuns, err error, key string) App {
	resolved := fetched.rows
	current := a.runs.DataCurrent()
	if err != nil {
		if !current {
			a.runs.QueryError = runsQueryError(err)
		} else {
			a = a.handleRunsError(RouteRuns, "runs-refresh", "refresh failed: "+err.Error(), err)
		}
		a.pollInterval = nextPollIntervalForRuns(nil, a.pollInterval, a.config)
		a.refreshCount++
		return a
	}
	selectedID := int64(0)
	if selected, ok := a.runs.SelectedRun(); ok {
		selectedID = selected.ID
	}
	a.clearRouteError(RouteRuns)
	a.runs.Context.Cached = false
	a.refreshCount++
	perPage := perPageFor(a.runs.Context, a.config.PerPage)
	a.runsConfirmed = confirmedAt(confirmedAt(a.runsConfirmed, resolved, fetched.at), slices.Concat(fetched.refreshed, fetched.dropped), fetched.refreshedAt)
	if len(fetched.tried) > 0 {
		tried := make(map[int64]time.Time, len(a.runsTried)+len(fetched.tried))
		maps.Copy(tried, a.runsTried)
		for _, id := range fetched.tried {
			tried[id] = fetched.refreshedAt
		}
		a.runsTried = tried
	}
	if current {
		merged := append(slices.Clone(resolved), dedupeNewRuns(resolved, a.runs.Context.Runs)...)
		merged = slices.DeleteFunc(merged, func(run model.Run) bool {
			return slices.ContainsFunc(fetched.dropped, func(d model.Run) bool { return d.ID == run.ID })
		})
		for i, run := range merged {
			if j := slices.IndexFunc(fetched.refreshed, func(r model.Run) bool { return r.ID == run.ID }); j >= 0 {
				merged[i] = fetched.refreshed[j]
			}
		}
		a = a.storeRuns(a.runs.Context.Scope, key, merged)
		// A page-1 poll says nothing about deeper pages once more are
		// loaded: only the last page fetched decides whether G has more.
		if a.runs.Context.Page <= 1 {
			a.runs.Context.HasMore = fetched.full
		}
	} else {
		// Replacing another query's rows: paging starts over.
		a = a.storeRuns(a.runs.Context.Scope, key, resolved)
		a.runs.Context.HasMore = fetched.full
		a.runs.Context.Page = 1
	}
	a.runs.Context.Page = max(a.runs.Context.Page, 1)
	a.runs.Context.PerPage = perPage
	// Selected indexes the filtered list the user sees.
	a.runs.Selected = indexOfRun(a.runs.FilteredRuns(), selectedID)
	if a.runsMetadata != nil {
		if meta, ok := a.runsMetadata(); ok {
			a.runsMeta = meta
		}
	}
	a.pollInterval = nextPollIntervalForRuns(resolved, a.pollInterval, a.config)
	return a
}

// startWatchPoll fetches the single-run watch in the background; the
// result folds in via applyWatchRefresh at drain time.
func (a App) startWatchPoll() App {
	if a.watchResolver == nil || a.watch.State.Run.ID == 0 {
		return a
	}
	resolver := a.watchResolver
	run := a.watch.State.Run
	return a.startTickPoll(RouteWatch, a.pollIdentity(RouteWatch), func(ctx context.Context) func(App) App {
		resolved, err := resolver(ctx, run)
		return func(app App) App {
			return app.applyWatchRefresh(run, resolved, err)
		}
	})
}

// startDetailPoll refreshes a run still in flight, so the detail
// screen follows its status and steps; once the run and every job have
// finished it stops asking.
func (a App) startDetailPoll() App {
	if a.detailResolver == nil || a.detail.Run.ID == 0 || (a.detailLoaded && !detailLive(a.detail)) {
		return a
	}
	if load := a.load; load != nil && load.kind == loadKindDetail {
		return a // the first fetch is still landing
	}
	resolver, run, gen := a.detailResolver, a.detail.Run, a.detailGen
	return a.startTickPoll(RouteDetail, a.pollIdentity(RouteDetail), func(ctx context.Context) func(App) App {
		resolved, err := resolver(ctx, run)
		return func(app App) App {
			return app.applyDetailRefresh(run, gen, resolved, err)
		}
	})
}

// detailLive reports a run whose detail can still change: not finished,
// or with a job not yet finished.
func detailLive(m detail.Model) bool {
	if m.Run.Status != model.StatusCompleted {
		return true
	}
	for _, job := range m.Jobs {
		if job.Status != model.StatusCompleted {
			return true
		}
	}
	return false
}

// applyDetailRefresh folds a detail poll in: the fresh run, its jobs
// and its gates, with the user's cursor, focus, artifacts and downloads
// left as they are. A poll started before the run was (re)opened is
// dropped; a failed one keeps the screen as it is and the next retries.
func (a App) applyDetailRefresh(run model.Run, gen int, resolved detail.Model, err error) App {
	if a.detail.Run.ID != run.ID || a.detailGen != gen {
		return a
	}
	a.refreshCount++
	if err != nil {
		return a
	}
	if !a.detailLoaded {
		// The first load failed and this poll is the first answer: its
		// error goes, and the answer is taken whole, as the load would
		// have (failure preselected), with the session's artifacts and
		// downloads carried over.
		a.clearRouteError(RouteDetail)
		if len(a.detail.Artifacts) > 0 && len(resolved.Artifacts) == 0 {
			resolved = resolved.WithArtifacts(a.detail.Artifacts)
		}
		resolved.Downloads = a.detail.Downloads
		a.detail, a.detailLoaded = resolved, true
		a.pollInterval = nextPollIntervalForRuns([]model.Run{a.detail.Run}, a.pollInterval, a.config)
		return a
	}
	if resolved.Run.ID == run.ID {
		a.detail.Run = resolved.Run
	}
	a.detail = a.detail.WithJobs(resolved.Jobs)
	switch {
	case a.detail.Run.Status != model.StatusWaiting:
		// Past the gate (approved or rejected elsewhere): no panel.
		a.detail = a.detail.WithPendingDeployments(nil)
	case len(resolved.PendingDeployments) > 0:
		// Still gated: an empty list here is a failed side fetch the
		// resolver swallowed, so the panel on screen stays.
		a.detail = a.detail.WithPendingDeployments(resolved.PendingDeployments)
	}
	a.pollInterval = nextPollIntervalForRuns([]model.Run{a.detail.Run}, a.pollInterval, a.config)
	return a
}

// applyWatchRefresh folds a completed watch poll in. A result for a run
// the user has since left behind (drilled elsewhere) is ignored so the
// board never flips to a stale single-run view.
func (a App) applyWatchRefresh(run model.Run, resolved watch.Model, err error) App {
	if a.watch.State.Run.ID != run.ID {
		return a
	}
	if err != nil {
		a.setRouteError(RouteWatch, "watch refresh failed: "+err.Error())
		a.refreshCount++
		return a
	}
	a.clearRouteError(RouteWatch)
	a.refreshCount++
	resolved.Follow, resolved.Debug = a.watch.Follow, a.watch.Debug
	resolved.ShowTimestamps = a.watch.ShowTimestamps
	a = a.setWatch(resolved)
	a.pollInterval = nextPollIntervalForRuns([]model.Run{resolved.State.Run}, a.pollInterval, a.config)
	return a
}

// setWatch publishes a terminal snapshot to the screens under the watch.
// A rerun reuses the run ID. Keep any newer attempt already known.
func (a App) setWatch(resolved watch.Model) App {
	a.watch = resolved
	run := resolved.State.Run
	if run.ID == 0 || !resolved.Finished() {
		return a
	}
	matches := func(prior model.Run) bool {
		return prior.ID == run.ID && prior.RunAttempt <= run.RunAttempt &&
			(prior.RunAttempt < run.RunAttempt || !prior.UpdatedAt.After(run.UpdatedAt))
	}
	update := func(rows []model.Run, scope usecase.LaunchScope) []model.Run {
		i := slices.IndexFunc(rows, matches)
		if i < 0 {
			return rows
		}
		// A cached scope may have been fetched under a different status
		// filter. Keep its rows consistent with its own server key.
		_, qualifiers, _ := strings.Cut(a.runs.DataKeys[scope], " status:")
		status, _, _ := strings.Cut(qualifiers, " ")
		rows = slices.Clone(rows)
		if status != "" && status != string(run.Status) && status != string(run.Conclusion) {
			return slices.Delete(rows, i, i+1)
		}
		rows[i] = run
		return rows
	}
	selected, _ := a.runs.SelectedRun()
	a.runs.Context.Runs = update(a.runs.Context.Runs, a.runs.Context.Scope)
	a.runs.Context.BranchRuns = update(a.runs.Context.BranchRuns, usecase.LaunchScopeBranch)
	a.runs.Context.RepoRuns = update(a.runs.Context.RepoRuns, usecase.LaunchScopeRepo)
	a.runs.Selected = indexOfRun(a.runs.FilteredRuns(), selected.ID)
	if matches(a.detail.Run) {
		a.detail.Run = run
		a.detail = a.detail.WithJobs(resolved.State.Jobs).WithPendingDeployments(nil)
		a.detailLoaded = true
		a.detailGen++
		a.clearRouteError(RouteDetail)
	}
	return a
}

// openPackWatch is the w entry point: watch the selected run's whole
// event group as one board. A single-run group degrades to the
// classic single-run watch — zero regression. The board paints
// immediately from the rows already on screen; a pack tick starts off
// the keypress path (Task 220 invariant) so out-of-band state changes
// fold in right away.
func (a App) openPackWatch(run model.Run) App {
	pack := usecase.PackForRun(a.runs.Context.Runs, run, a.config.WatchGroupMax)
	if len(pack) <= 1 {
		if a.loadBlocked(loadKindWatch) {
			return a
		}
		a = a.loadWatch(run)
		a.PushRoute(RouteWatch)
		return a
	}
	if a.loadBlocked(loadKindPack) {
		return a
	}
	a.clearRouteError(RouteWatchBoard)
	// The hunt is anchored to the SELECTED run: its branch scopes the
	// polling, not the launch branch — a repo-scoped list can select a
	// run from any branch (ghent Codex P2, the 260 trail lesson again).
	a.board = watch.NewBoard(a.runs.Context.Repo, firstNonEmpty(run.HeadBranch, a.runs.Context.Branch), run, pack)
	a.PushRoute(RouteWatchBoard)
	if a.packResolver == nil {
		return a
	}
	resolver := a.packResolver
	state := a.packState()
	return a.startLoad(loadKindPack, "rounding up the hunt", func(ctx context.Context) func(App) App {
		next, err := resolver(ctx, state)
		return func(app App) App {
			if err != nil {
				app.pushErrorToast("pack-fetch-failed", usecase.ResilienceFor(err, usecase.ErrorContext{}))
				return app
			}
			app.board = app.board.WithRuns(next.Runs)
			return app
		}
	})
}

func (a App) packState() usecase.PackState {
	return usecase.PackState{
		Repo:    a.board.Repo,
		HeadSHA: a.board.HeadSHA,
		Event:   a.board.Event,
		Branch:  a.board.Branch,
		Max:     a.config.WatchGroupMax,
		Runs:    a.board.Runs,
	}
}

func (a App) updateWatchBoard(msg KeyMsg) (App, bool) {
	before := a.board
	a.board = a.board.Update(watch.KeyMsg{Key: msg.Key})
	switch a.board.Intent.Kind {
	case watch.BoardIntentDrill:
		if a.loadBlocked(loadKindWatch) {
			break
		}
		if run, ok := a.board.SelectedRun(); ok {
			a = a.loadWatch(run)
			a.PushRoute(RouteWatch)
		}
	case watch.BoardIntentCancel:
		if run, ok := a.board.SelectedRun(); ok {
			a = a.handleAction(RouteWatchBoard, ActionRequest{Action: usecase.ActionCancelRun, Run: run})
		}
	case watch.BoardIntentBack:
		a.PopRoute()
	}
	return a, watchBoardHandled(msg.Key) || before.Selected != a.board.Selected || before.Follow != a.board.Follow || a.board.Intent.Kind != watch.BoardIntentNone
}

func watchBoardHandled(key string) bool {
	switch key {
	case "j", "k", "down", "up", "enter", "x", "f", "esc":
		return true
	default:
		return false
	}
}

// startPackPoll polls the board on the shared tick: one runs-list call
// covers every member (PackWatchService budget). The fetch runs in the
// background; applyPackRefresh folds it in at drain.
func (a App) startPackPoll() App {
	if a.packResolver == nil || len(a.board.Runs) == 0 {
		return a
	}
	resolver := a.packResolver
	state := a.packState()
	return a.startTickPoll(RouteWatchBoard, a.pollIdentity(RouteWatchBoard), func(ctx context.Context) func(App) App {
		next, err := resolver(ctx, state)
		return func(app App) App {
			return app.applyPackRefresh(next, err)
		}
	})
}

// applyPackRefresh folds a completed pack poll in. The settled-toast
// transition is computed against the board state at drain time, so it
// still fires exactly once even though the fetch ran earlier.
func (a App) applyPackRefresh(next usecase.PackState, err error) App {
	if len(a.board.Runs) == 0 {
		return a
	}
	if err != nil {
		a.setRouteError(RouteWatchBoard, "hunt refresh failed: "+err.Error())
		a.refreshCount++
		return a
	}
	before := a.board.Summary()
	a.clearRouteError(RouteWatchBoard)
	a.refreshCount++
	a.board = a.board.WithRuns(next.Runs)
	after := a.board.Summary()
	if before.Running > 0 && after.Settled() {
		a.pushPackSettledToast(after)
	}
	a.pollInterval = nextPollIntervalForRuns(next.Runs, a.pollInterval, a.config)
	return a
}

// pushPackSettledToast announces settlement in the hound voice. The
// body carries the counts so the title never echoes into it.
func (a *App) pushPackSettledToast(summary usecase.PackSummary) {
	if summary.Lost == 0 {
		a.pushToast("pack-settled", usecase.Resilience{
			Severity: usecase.SeverityOK,
			Title:    "the hunt's home.",
			Message:  summary.String(),
		})
		return
	}
	noun := "runs"
	if summary.Lost == 1 {
		noun = "run"
	}
	a.pushToast("pack-settled", usecase.Resilience{
		Severity: usecase.SeverityWarn,
		Title:    fmt.Sprintf("the hunt's home — %d %s lost.", summary.Lost, noun),
		Message:  summary.String(),
	})
}

func initialPollInterval(cfg config.Config) time.Duration {
	if cfg.PollMin > 0 {
		return cfg.PollMin
	}
	return config.Default().PollMin
}

func maxPollInterval(cfg config.Config) time.Duration {
	if cfg.PollMax > 0 {
		return cfg.PollMax
	}
	return config.Default().PollMax
}

func nextPollIntervalForRuns(runs []model.Run, previous time.Duration, cfg config.Config) time.Duration {
	minPoll := initialPollInterval(cfg)
	maxPoll := max(maxPollInterval(cfg), minPoll)
	for _, run := range runs {
		if run.Status == model.StatusInProgress || run.Status == model.StatusQueued || run.Status == model.StatusPending || run.Status == model.StatusRequested || run.Status == model.StatusWaiting {
			return minPoll
		}
	}
	if previous < minPoll {
		previous = minPoll
	}
	next := previous * 2
	if next > maxPoll {
		return maxPoll
	}
	return next
}

func indexOfRun(runs []model.Run, id int64) int {
	if id == 0 {
		return 0
	}
	for index, run := range runs {
		if run.ID == id {
			return index
		}
	}
	return 0
}

func (a *App) appendActiveRuns(next []model.Run) int {
	if len(next) == 0 {
		return 0
	}
	next = dedupeNewRuns(a.runs.Context.Runs, next)
	if len(next) == 0 {
		return 0
	}
	switch a.runs.Context.Scope {
	case usecase.LaunchScopeBranch:
		a.runs.Context.BranchRuns = append(a.runs.Context.BranchRuns, next...)
		a.runs.Context.Runs = a.runs.Context.BranchRuns
	case usecase.LaunchScopeRepo:
		a.runs.Context.RepoRuns = append(a.runs.Context.RepoRuns, next...)
		a.runs.Context.Runs = a.runs.Context.RepoRuns
	default:
		a.runs.Context.Runs = append(a.runs.Context.Runs, next...)
	}
	return len(next)
}

func dedupeNewRuns(existing, next []model.Run) []model.Run {
	seen := map[int64]bool{}
	for _, run := range existing {
		if run.ID != 0 {
			seen[run.ID] = true
		}
	}
	out := make([]model.Run, 0, len(next))
	for _, run := range next {
		if run.ID != 0 && seen[run.ID] {
			continue
		}
		if run.ID != 0 {
			seen[run.ID] = true
		}
		out = append(out, run)
	}
	return out
}

func baseRunsFilter(ctx usecase.LaunchContext, defaultPerPage int) usecase.RunFilter {
	filter := usecase.RunFilter{Repo: ctx.Repo, PerPage: perPageFor(ctx, defaultPerPage)}
	if ctx.Scope == usecase.LaunchScopeBranch && strings.TrimSpace(ctx.Branch) != "" {
		filter.Branch = ctx.Branch
	}
	return filter
}

func perPageFor(ctx usecase.LaunchContext, fallback int) int {
	if ctx.PerPage > 0 {
		return ctx.PerPage
	}
	if fallback > 0 {
		return fallback
	}
	return config.Default().PerPage
}

// runsFilterFor maps a query's server qualifiers onto the list-runs
// request for the current scope. @me is resolved at fetch time.
func runsFilterFor(ctx usecase.LaunchContext, perPage int, q runs.Query) usecase.RunFilter {
	filter := baseRunsFilter(ctx, perPage)
	if q.Actor != runs.MeActor {
		filter.Actor = q.Actor
	}
	filter.Status = q.Status
	filter.Event = q.Event
	filter.HeadSHA = q.SHA
	if q.Branch != "" {
		filter.Branch = q.Branch
	}
	return filter
}

func (a App) loadFailure(run model.Run, job model.Job) App {
	a.clearRouteError(RouteFailure)
	if a.failureResolver == nil {
		a.setRouteError(RouteFailure, "failure unavailable: live failure loader is not configured")
		return a
	}
	resolver := a.failureResolver
	a.flakePanelRun = run
	a = a.startLoad(loadKindFailure, "fetching the failure", func(ctx context.Context) func(App) App {
		resolved, fullLog, err := resolver(ctx, run, job)
		return func(app App) App {
			if err != nil {
				app.setRouteError(RouteFailure, "failure unavailable: "+err.Error())
				return app
			}
			app.failure = resolved
			app.failureLog = fullLog.WithCompact(app.config.LogCompact)
			app.log = app.failureLog
			app.clearRouteError(RouteLog)
			app.pushLogRefetchToast(job.ID)
			// The scent check starts only AFTER the failure resolved:
			// the GitHub queue is serial, so a scan racing the failure
			// fetch could delay the first paint (codex blocker). Gated
			// on flake_badges; cached verdicts attach without a fetch.
			app = app.startFlakesFetch(run)
			return app.attachFlakePanel()
		}
	})
	return a
}

func (a App) loadLog(run model.Run, job model.Job) App {
	a.clearRouteError(RouteLog)
	if a.logResolver == nil {
		a.setRouteError(RouteLog, "log unavailable: live log loader is not configured")
		return a
	}
	resolver := a.logResolver
	return a.startLoadProgress(loadKindLog, "fetching log", func(ctx context.Context, progress func(read, total int64)) func(App) App {
		resolved, err := resolver(ctx, run, job, progress)
		return func(app App) App {
			if err != nil {
				app.setRouteError(RouteLog, "log unavailable: "+err.Error())
				return app
			}
			app.log = resolved.WithCompact(app.config.LogCompact)
			app.pushLogRefetchToast(job.ID)
			return app
		}
	})
}

func (a *App) pushLogRefetchToast(jobID int64) {
	if a.logRefetchNotice == nil || jobID == 0 {
		return
	}
	notice, ok := a.logRefetchNotice(jobID)
	if !ok {
		return
	}
	message := strings.TrimSpace(notice.Message)
	if message == "" {
		message = "link had expired; re-requested job log"
	}
	if notice.ExpiredStatus != 0 {
		message = fmt.Sprintf("%s · HTTP %d", message, notice.ExpiredStatus)
	}
	a.pushToast("log-refetch", usecase.Resilience{
		Class:          usecase.ErrorClassLogRender,
		Severity:       usecase.SeverityWarn,
		Title:          "Log render failed",
		Message:        message,
		RetryAction:    "refetch_log",
		KeepCachedView: true,
	})
}

func (a App) loadWatch(run model.Run) App {
	a.clearRouteError(RouteWatch)
	if a.watchResolver == nil {
		a.setRouteError(RouteWatch, "watch unavailable: live watch loader is not configured")
		return a
	}
	resolver := a.watchResolver
	return a.startLoad(loadKindWatch, "chasing down the run", func(ctx context.Context) func(App) App {
		resolved, err := resolver(ctx, run)
		return func(app App) App {
			if err != nil {
				return app.failWatch(err)
			}
			return app.setWatch(resolved)
		}
	})
}

// watchOnScreen reports whether the watch shows a run the keys act on:
// not while a watch loads (the model may still be the run the user
// left), nor after a failed open.
func (a App) watchOnScreen() bool {
	return a.watch.State.Run.ID != 0 && (a.load == nil || a.load.kind != loadKindWatch)
}

// failWatch drops the previous run's watch along with the error, so it
// neither stays on screen nor keeps polling (and clearing the error).
func (a App) failWatch(err error) App {
	a.watch = watch.Model{}
	a.setRouteError(RouteWatch, "watch unavailable: "+err.Error())
	return a
}

func (a App) openDispatch() App {
	// Cached choices decide instantly; only the fetch goes async. The
	// route is pushed when the decision is known so esc-from-palette
	// navigation matches the old synchronous behavior exactly.
	if len(a.dispatchWorkflows) > 0 {
		// States can change out from under the cache (a toggle in
		// another terminal): refresh them with ONE list call so the
		// picker badges and refusals stay truthful — the expensive
		// per-file dispatchability probes stay cached.
		if a.workflowsResolver != nil {
			resolver := a.workflowsResolver
			cached := append([]dispatch.Workflow(nil), a.dispatchWorkflows...)
			return a.startLoad(loadKindDispatch, "fetching workflows", func(ctx context.Context) func(App) App {
				roster, err := resolver(ctx)
				return func(app App) App {
					if err == nil {
						// Roster entries identify by file path OR
						// numeric ID (workflowToggleIdentifier
						// convention) — index fresh states under both.
						states := make(map[string]string, len(roster)*2)
						for _, workflow := range roster {
							states[strconv.FormatInt(workflow.ID, 10)] = workflow.State
							if path := strings.TrimSpace(workflow.Path); path != "" {
								states[path] = workflow.State
							}
						}
						for i := range cached {
							if state, ok := states[cached[i].ID]; ok {
								cached[i].State = state
							}
						}
					}
					app.dispatchWorkflows = cached
					return app.applyDispatchChoices(cached)
				}
			})
		}
		return a.applyDispatchChoices(a.dispatchWorkflows)
	}
	if a.dispatchWorkflowsResolver == nil {
		a = a.loadDispatch()
		a.PushRoute(RouteDispatch)
		return a
	}
	resolver := a.dispatchWorkflowsResolver
	return a.startLoad(loadKindDispatch, "fetching workflows", func(ctx context.Context) func(App) App {
		workflows, err := resolver(ctx)
		return func(app App) App {
			if err != nil {
				app.setRouteError(RouteDispatch, "dispatch unavailable: "+err.Error())
				app.PushRoute(RouteDispatch)
				return app
			}
			app.dispatchWorkflows = append([]dispatch.Workflow(nil), workflows...)
			return app.applyDispatchChoices(workflows)
		}
	})
}

// applyDispatchChoices routes per the resolved workflow count: none →
// the single-workflow resolver path, one → straight to the form, many
// → the chooser palette over the current route.
func (a App) applyDispatchChoices(workflows []dispatch.Workflow) App {
	switch len(workflows) {
	case 0:
		// The workflows fetch already came back empty — go straight to
		// the single-form resolver instead of re-fetching the list.
		a = a.loadDispatchFallback()
		a.PushRoute(RouteDispatch)
	case 1:
		if refused, refusal := dispatchOffDutyRefusal(workflows[0]); refused {
			a.pushToast("dispatch-workflow-offduty", refusal)
			return a
		}
		a.dispatch = dispatch.NewModel(workflows[0])
		a.PushRoute(RouteDispatch)
	default:
		a.palette = palette.New(dispatchPaletteItems(workflows))
		a.pushOverlay(OverlayPalette)
	}
	return a
}

func (a App) loadDispatch() App {
	a.clearRouteError(RouteDispatch)
	// Already-fetched workflows open the form instantly; only the
	// network path goes async.
	if len(a.dispatchWorkflows) > 0 {
		a.dispatch = dispatch.NewModel(a.dispatchWorkflows[0])
		return a
	}
	workflowsResolver := a.dispatchWorkflowsResolver
	dispatchResolver := a.dispatchResolver
	if workflowsResolver == nil && dispatchResolver == nil {
		a.setRouteError(RouteDispatch, "dispatch unavailable: live workflow loader is not configured")
		return a
	}
	return a.startLoad(loadKindDispatch, "fetching workflows", func(ctx context.Context) func(App) App {
		if workflowsResolver != nil {
			if workflows, err := workflowsResolver(ctx); err == nil && len(workflows) > 0 {
				return func(app App) App {
					app.dispatchWorkflows = append([]dispatch.Workflow(nil), workflows...)
					app.dispatch = dispatch.NewModel(workflows[0])
					return app
				}
			}
		}
		return dispatchFallbackApply(ctx, dispatchResolver)
	})
}

// loadDispatchFallback fetches the single dispatch form without
// retrying the workflows list (callers know it already came back
// empty).
func (a App) loadDispatchFallback() App {
	a.clearRouteError(RouteDispatch)
	dispatchResolver := a.dispatchResolver
	if dispatchResolver == nil {
		a.setRouteError(RouteDispatch, "dispatch unavailable: live workflow loader is not configured")
		return a
	}
	return a.startLoad(loadKindDispatch, "fetching workflows", func(ctx context.Context) func(App) App {
		return dispatchFallbackApply(ctx, dispatchResolver)
	})
}

func dispatchFallbackApply(ctx context.Context, dispatchResolver func(context.Context) (dispatch.Model, error)) func(App) App {
	if dispatchResolver == nil {
		return func(app App) App {
			app.setRouteError(RouteDispatch, "dispatch unavailable: live workflow loader is not configured")
			return app
		}
	}
	resolved, err := dispatchResolver(ctx)
	return func(app App) App {
		if err != nil {
			app.setRouteError(RouteDispatch, "dispatch unavailable: "+err.Error())
			return app
		}
		app.dispatch = resolved
		return app
	}
}

func (a *App) dispatchWorkflowByValue(value string) (dispatch.Workflow, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return dispatch.Workflow{}, false
	}
	// Workflow-specific palette items only exist once the cache is
	// populated, so the cached list is authoritative here.
	for _, workflow := range a.dispatchWorkflows {
		if workflowValue(workflow) == value {
			return workflow, true
		}
	}
	return dispatch.Workflow{}, false
}

// dispatchOffDutyRefusal refuses dispatching a non-active workflow: a
// doomed 422 is not a dispatch. The toast points at the pack roster.
func dispatchOffDutyRefusal(workflow dispatch.Workflow) (bool, usecase.Resilience) {
	if workflow.State == "" || workflow.State == model.WorkflowStateActive {
		return false, usecase.Resilience{}
	}
	name := strings.TrimSpace(workflow.Name)
	if name == "" {
		name = workflow.ID
	}
	return true, usecase.Resilience{
		Severity: usecase.SeverityWarn,
		Title:    name + " is " + workflowsscreen.StateLabel(workflow.State),
		Message:  "wake it in :workflows before dispatching",
	}
}

func (a App) handleAction(route Route, request ActionRequest) App {
	if actionRequiresConfirmation(request.Action) {
		return a.openConfirm(route, request)
	}
	a, _ = a.executeAction(route, request)
	return a
}

// executeAction runs the mutation and reports whether it was accepted,
// so callers can keep state (like the approvals overlay) alive on a
// refusal and let the user retry.
func (a App) executeAction(route Route, request ActionRequest) (App, bool) {
	a.clearRouteError(route)
	if a.actionHandler == nil {
		a.setRouteError(route, "action unavailable: live GitHub mutation handler is not configured")
		return a, false
	}
	// Captured BEFORE the mutation: the dispatched run's created_at is
	// stamped by GitHub the moment the POST lands, so the discovery
	// fence must predate it.
	started := time.Now()
	result, err := a.actionHandler(request)
	if err != nil {
		a.pushErrorToast("action-failed", usecase.ResilienceFor(err, usecase.ErrorContext{}))
		return a, false
	}
	if rerunFamily(request.Action) {
		// New attempts are about to land: cached verdicts would lie.
		// Fresh map — App copies share the old one — and the DERIVED
		// state goes with it: badges and the failure panel must not
		// keep showing a verdict the rerun just invalidated (ghent
		// Codex P2).
		a.flakeReports = map[string]usecase.FlakeReport{}
		a.runs.FlakyRuns = nil
		a.failure.Flake = nil
	}
	resilience := usecase.ResilienceForSuccess(result)
	if resilience.Message == "" && request.Workflow.Name != "" {
		// Run-less actions target a workflow: say WHICH one went back
		// on duty (QA round 13).
		resilience.Message = "workflow " + request.Workflow.Name
	}
	a.pushToast("action-ok", resilience)
	a = a.attachHandoffWatch(request, result, started)
	return a, true
}

// attachHandoffWatch drops straight into watch after a dispatch or a
// run-level rerun, honoring config auto_watch (off by default — the
// toast alone is today's behavior).
func (a App) attachHandoffWatch(request ActionRequest, result usecase.ActionResult, started time.Time) App {
	if !a.config.AutoWatch || a.watchResolver == nil {
		return a
	}
	switch request.Action {
	case usecase.ActionDispatch:
		return a.attachDispatchWatch(request, result, started)
	case usecase.ActionRerunRun, usecase.ActionRerunFailedJobs:
		return a.attachRerunWatch(request.Run)
	default:
		return a
	}
}

// attachDispatchWatch attaches the watch to the dispatched run. The
// 200 body carries the run id directly (API v2026-03-10); ONLY a 204
// host (no id) earns the bounded discovery poll.
func (a App) attachDispatchWatch(request ActionRequest, result usecase.ActionResult, started time.Time) App {
	if a.loadBlocked(loadKindWatch) {
		return a
	}
	if result.WorkflowRunID != 0 {
		a = a.loadWatch(model.Run{ID: result.WorkflowRunID, Name: request.Workflow.Name, HTMLURL: result.HTMLURL})
		return a.routeToWatchFromDispatch()
	}
	if a.dispatchAttachResolver == nil {
		return a
	}
	a.clearRouteError(RouteWatch)
	resolver := a.dispatchAttachResolver
	watchResolver := a.watchResolver
	workflowID := request.Workflow.ID
	ref := request.Dispatch.Ref
	since := started
	a = a.startLoad(loadKindWatch, "picking up the scent", func(ctx context.Context) func(App) App {
		run, err := resolver(ctx, workflowID, ref, since)
		if err != nil {
			return func(app App) App { return app.dropDispatchScent(err) }
		}
		resolved, err := watchResolver(ctx, run)
		return func(app App) App {
			if err != nil {
				return app.dropDispatchScent(err)
			}
			return app.setWatch(resolved)
		}
	})
	return a.routeToWatchFromDispatch()
}

func (a App) routeToWatchFromDispatch() App {
	if a.Route() == RouteDispatch {
		a.PopRoute()
	}
	if a.Route() != RouteWatch {
		a.PushRoute(RouteWatch)
	}
	return a
}

// dropDispatchScent returns the user to the runs list gracefully when
// the dispatched run never surfaced (or the first tick failed).
func (a App) dropDispatchScent(err error) App {
	if a.Route() == RouteWatch {
		a.PopRoute()
	}
	if errors.Is(err, usecase.ErrScentLost) {
		a.pushToast("dispatch-scent-lost", usecase.Resilience{
			Severity: usecase.SeverityWarn,
			Title:    "couldn't pick up the scent.",
			Message:  "the dispatched run hasn't surfaced yet — it'll show in the runs list when it lands",
		})
		return a
	}
	a.pushErrorToast("dispatch-watch-failed", usecase.ResilienceFor(err, usecase.ErrorContext{}))
	return a
}

// attachRerunWatch reattaches the watch to the rerun's EXISTING run
// id — no discovery — waiting (bounded) for the attempt counter to
// advance so the board never shows the stale completed attempt.
func (a App) attachRerunWatch(run model.Run) App {
	if run.ID == 0 || a.loadBlocked(loadKindWatch) {
		return a
	}
	a.clearRouteError(RouteWatch)
	attach := a.rerunAttachResolver
	watchResolver := a.watchResolver
	a = a.startLoad(loadKindWatch, "back on the trail", func(ctx context.Context) func(App) App {
		fresh := run
		if attach != nil {
			updated, err := attach(ctx, run)
			if err != nil {
				return func(app App) App { return app.failWatch(err) }
			}
			fresh = updated
		}
		resolved, err := watchResolver(ctx, fresh)
		return func(app App) App {
			if err != nil {
				return app.failWatch(err)
			}
			return app.setWatch(resolved)
		}
	})
	if a.Route() != RouteWatch {
		a.PushRoute(RouteWatch)
	}
	return a
}

func (a App) openConfirm(route Route, request ActionRequest) App {
	a.clearRouteError(route)
	a.pendingAction = &pendingAction{route: route, request: request}
	a.confirm = confirm.New(confirmMessage(request))
	a.pushOverlay(OverlayConfirm)
	return a
}

func (a App) closeConfirm() App {
	if a.TopOverlay() == OverlayConfirm {
		a.overlays = a.overlays[:len(a.overlays)-1]
	}
	a.pendingAction = nil
	a.pendingDownload = nil
	a.pendingDownloadForce = false
	a.pendingCacheDelete = nil
	a.confirm = confirm.Model{}
	return a
}

func actionRequiresConfirmation(action usecase.Action) bool {
	switch action {
	case usecase.ActionRerunRun,
		usecase.ActionRerunFailedJobs,
		usecase.ActionRerunJob,
		usecase.ActionCancelRun,
		usecase.ActionForceCancelRun,
		usecase.ActionApproveDeployment,
		usecase.ActionRejectDeployment,
		usecase.ActionEnableWorkflow,
		usecase.ActionDisableWorkflow,
		usecase.ActionApproveRun:
		return true
	default:
		return false
	}
}

func confirmMessage(request ActionRequest) string {
	switch request.Action {
	case usecase.ActionRerunRun:
		return "rerun " + runTarget(request.Run) + debugNose(request.Debug)
	case usecase.ActionRerunFailedJobs:
		return "rerun failed jobs for " + runTarget(request.Run) + debugNose(request.Debug)
	case usecase.ActionRerunJob:
		return "rerun " + jobTarget(request.Job) + debugNose(request.Debug)
	case usecase.ActionCancelRun:
		return "cancel " + runTarget(request.Run)
	case usecase.ActionForceCancelRun:
		return "force-cancel " + runTarget(request.Run)
	case usecase.ActionApproveDeployment:
		return "open the gate for " + environmentTarget(request.Environments) + "?"
	case usecase.ActionRejectDeployment:
		return "keep the gate shut for " + environmentTarget(request.Environments) + "?"
	case usecase.ActionEnableWorkflow:
		return "wake " + workflowConfirmTarget(request.Workflow) + "? it goes back on duty"
	case usecase.ActionDisableWorkflow:
		return "muzzle " + workflowConfirmTarget(request.Workflow) + "? no runs until it is woken"
	case usecase.ActionApproveRun:
		return approveRunMessage(request)
	default:
		return string(request.Action)
	}
}

// workflowConfirmTarget names exactly one workflow — toggles are
// always singular, so the prompt is too.
func workflowConfirmTarget(workflow dispatch.Workflow) string {
	name := strings.TrimSpace(workflow.Name)
	if name == "" {
		name = strings.TrimSpace(workflow.ID)
	}
	if name == "" {
		return "the selected workflow"
	}
	return "workflow " + name
}

func environmentTarget(environments []string) string {
	if len(environments) == 0 {
		return "this deployment"
	}
	return strings.Join(environments, ", ")
}

func runTarget(run model.Run) string {
	if run.RunNumber > 0 {
		return fmt.Sprintf("run #%d", run.RunNumber)
	}
	if run.ID > 0 {
		return fmt.Sprintf("run %d", run.ID)
	}
	return "selected run"
}

func jobTarget(job model.Job) string {
	if strings.TrimSpace(job.Name) != "" {
		return "job " + strings.TrimSpace(job.Name)
	}
	if job.ID > 0 {
		return fmt.Sprintf("job %d", job.ID)
	}
	return "selected job"
}

func (a App) selectedDetailJob() model.Job {
	job, _ := a.detail.SelectedJobModel()
	return job
}

func (a *App) clearRouteError(route Route) {
	if a.routeErrors != nil {
		delete(a.routeErrors, route)
	}
}

func (a *App) setRouteError(route Route, message string) {
	if a.routeErrors == nil {
		a.routeErrors = map[Route]string{}
	}
	a.routeErrors[route] = message
}

func (a App) handleRunsError(route Route, id, routeMessage string, err error) App {
	if !a.hasRuns() {
		a.setRouteError(route, routeMessage)
		return a
	}
	a.clearRouteError(route)
	a.pushErrorToast(id, usecase.ResilienceFor(err, usecase.ErrorContext{}))
	return a
}

func (a App) hasRuns() bool {
	return len(a.runs.Context.Runs) > 0 || len(a.runs.Context.BranchRuns) > 0 || len(a.runs.Context.RepoRuns) > 0
}

func (a *App) pushErrorToast(id string, resilience usecase.Resilience) {
	a.pushToast(id, resilience)
}

func (a *App) pushToast(id string, resilience usecase.Resilience) {
	if a.toasts.Toasts == nil {
		a.toasts = toast.New()
	}
	a.toasts = a.toasts.Push(toast.FromResilience(id, resilience, 8*time.Second))
}

// openArtifactDir reveals a downloaded artifact's extraction folder in
// the system file manager. The browser-opener closure does the work:
// open/xdg-open handle directories the same way they handle URLs.
func (a App) openArtifactDir(artifactID int64) App {
	path := a.detail.Download(artifactID).Path
	if path == "" {
		a.pushErrorToast("artifact-dir-missing", usecase.ResilienceFor(fmt.Errorf("the extraction path is not available for this artifact"), usecase.ErrorContext{}))
		return a
	}
	if a.openURL == nil {
		a.pushErrorToast("artifact-dir-unavailable", usecase.ResilienceFor(fmt.Errorf("folder opener is not configured"), usecase.ErrorContext{}))
		return a
	}
	if err := a.openURL(path); err != nil {
		a.pushErrorToast("artifact-dir-failed", usecase.ResilienceFor(err, usecase.ErrorContext{}))
		return a
	}
	a.pushToast("artifact-dir-ok", usecase.Resilience{
		Class:          usecase.ErrorClassSuccess,
		Severity:       usecase.SeverityOK,
		Title:          "Opened folder",
		Message:        path,
		RetryAction:    "open",
		KeepCachedView: true,
	})
	return a
}

func (a App) openExternal(url string) App {
	url = strings.TrimSpace(url)
	if url == "" {
		a.pushErrorToast("open-url-missing", usecase.ResilienceFor(fmt.Errorf("browser URL is not available for this selection"), usecase.ErrorContext{}))
		return a
	}
	if a.openURL == nil {
		a.pushErrorToast("open-url-unavailable", usecase.ResilienceFor(fmt.Errorf("browser opener is not configured"), usecase.ErrorContext{}))
		return a
	}
	if err := a.openURL(url); err != nil {
		a.pushErrorToast("open-url-failed", usecase.ResilienceFor(err, usecase.ErrorContext{}))
		return a
	}
	a.pushToast("open-url-ok", usecase.Resilience{
		Class:          usecase.ErrorClassSuccess,
		Severity:       usecase.SeverityOK,
		Title:          "Opened in browser",
		Message:        url,
		RetryAction:    "open",
		KeepCachedView: true,
	})
	return a
}

func (a App) copyExternal(id, value string) App {
	value = strings.TrimSpace(value)
	if value == "" {
		a.pushErrorToast(id+"-missing", usecase.ResilienceFor(fmt.Errorf("copy value is not available for this selection"), usecase.ErrorContext{}))
		return a
	}
	if a.copyText == nil {
		a.pushErrorToast(id+"-unavailable", usecase.ResilienceFor(fmt.Errorf("clipboard copier is not configured"), usecase.ErrorContext{}))
		return a
	}
	if err := a.copyText(value); err != nil {
		a.pushErrorToast(id+"-failed", usecase.ResilienceFor(err, usecase.ErrorContext{}))
		return a
	}
	a.pushToast(id+"-ok", usecase.Resilience{
		Class:          usecase.ErrorClassSuccess,
		Severity:       usecase.SeverityOK,
		Title:          "Copied",
		Message:        copySummary(value),
		RetryAction:    "copy",
		KeepCachedView: true,
	})
	return a
}

func selectedRunURL(repo string, run model.Run) string {
	if strings.TrimSpace(run.HTMLURL) != "" {
		return strings.TrimSpace(run.HTMLURL)
	}
	if strings.TrimSpace(repo) != "" && run.ID > 0 {
		return fmt.Sprintf("https://github.com/%s/actions/runs/%d", strings.TrimSpace(repo), run.ID)
	}
	return ""
}

func detailBrowserURL(m detail.Model) string {
	if job, ok := m.SelectedJobModel(); ok && strings.TrimSpace(job.HTMLURL) != "" {
		return strings.TrimSpace(job.HTMLURL)
	}
	return selectedRunURL(m.Repo, m.Run)
}

func failureBrowserURL(m failure.Model) string {
	if strings.TrimSpace(m.Report.Job.HTMLURL) != "" {
		return strings.TrimSpace(m.Report.Job.HTMLURL)
	}
	if strings.TrimSpace(m.Repo) != "" && m.RunID > 0 && m.Report.Job.ID > 0 {
		return fmt.Sprintf("https://github.com/%s/actions/runs/%d/job/%d", strings.TrimSpace(m.Repo), m.RunID, m.Report.Job.ID)
	}
	if strings.TrimSpace(m.Repo) != "" && m.RunID > 0 {
		return fmt.Sprintf("https://github.com/%s/actions/runs/%d", strings.TrimSpace(m.Repo), m.RunID)
	}
	return ""
}

func failureExcerptText(m failure.Model) string {
	lines := m.Excerpt
	if len(lines) == 0 {
		lines = m.Report.Log.Failure.Lines
	}
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		text := line.Text
		if !m.ShowTimestamps {
			text = logs.StripTimestamp(text)
		}
		out = append(out, fmt.Sprintf("%03d %s", line.Number, strings.TrimSpace(text)))
	}
	return strings.Join(out, "\n")
}

func copySummary(value string) string {
	value = strings.ReplaceAll(value, "\n", " ")
	if len([]rune(value)) > 72 {
		value = string([]rune(value)[:71]) + "…"
	}
	return value
}

func runsHandled(key string) bool {
	switch key {
	case "j", "k", "down", "up", "g", "G", "s", "/", "enter", "l", "w", "D", "o", "y", "r", "R", "x", "X", "esc", "backspace":
		return true
	case "ctrl+d", "ctrl+u":
		return true
	default:
		return len([]rune(key)) == 1
	}
}

func detailHandled(key string) bool {
	switch key {
	case "tab", "j", "k", "down", "up", "n", "enter", "l", "w", "r", "R", "x", "X", "A", "o", "J", "K", "esc":
		return true
	default:
		return false
	}
}

func failureHandled(key string) bool {
	switch key {
	case "l", "y", "o", "r", "R", "t", "tab", "j", "k", "down", "up", "enter", "esc":
		return true
	default:
		return false
	}
}

func logHandled(key string) bool {
	switch key {
	case "j", "k", "g", "G", "/", "n", "N", "z", "Z", "w", "enter", "backspace", "esc":
		return true
	case "ctrl+d", "ctrl+u":
		return true
	default:
		return len([]rune(key)) == 1
	}
}

func watchHandled(key string) bool {
	switch key {
	case "f", "d", "x", "esc":
		return true
	default:
		return false
	}
}

func dispatchHandled(key string) bool {
	switch key {
	case "tab", "shift+tab", "right", "space", "left", "backspace", "enter", "esc":
		return true
	default:
		return len([]rune(key)) == 1
	}
}

func paletteHandled(key string) bool {
	switch key {
	case "j", "k", "down", "up", "enter", "backspace", "esc":
		return true
	default:
		return len([]rune(key)) == 1
	}
}

func (a App) footerScreen() keys.Screen {
	switch a.Route() {
	case RouteWelcome:
		return keys.ScreenWelcome
	case RouteDetail:
		if _, never := a.detailNeverRan(); never {
			return keys.ScreenDetailNeverRan
		}
		return keys.ScreenDetail
	case RouteFailure:
		return keys.ScreenFailure
	case RouteLog:
		if a.log.InputMode {
			return keys.ScreenLogSearch
		}
		return keys.ScreenLog
	case RouteWatch:
		if !a.watchOnScreen() {
			return keys.ScreenWatchPending
		}
		if a.watch.Finished() {
			return keys.ScreenWatchDone
		}
		return keys.ScreenWatch
	case RouteWatchBoard:
		return keys.ScreenWatchBoard
	case RouteDispatch:
		return keys.ScreenDispatch
	case RouteDiff:
		return keys.ScreenDiff
	case RouteFlakes:
		return keys.ScreenFlakes
	case RouteCaches:
		if a.caches.InputMode {
			return keys.ScreenCachesFilter
		}
		return keys.ScreenCaches
	case RouteQueue:
		return keys.ScreenQueue
	case RouteWorkflows:
		return keys.ScreenWorkflows
	default:
		if a.Route() == RouteRuns && a.runs.InputMode {
			return keys.ScreenRunsFilter
		}
		// Mirror runs.ViewSize: a filtered list is the standard table, so
		// it gets the standard footer even when every match is green.
		if a.Route() == RouteRuns && a.runs.AllGreen() && strings.TrimSpace(a.runs.Filter) == "" {
			return keys.ScreenAllGreen
		}
		return keys.ScreenRunsList
	}
}

func (a App) overlayTitle() string {
	switch a.TopOverlay() {
	case OverlayHelp:
		return "help · gh hound"
	case OverlayPalette:
		return ": jump to…"
	case OverlayConfirm:
		return "Confirm action"
	case OverlayTimeJump:
		return "Jump to time"
	case OverlayApprovals:
		return "deploy gate"
	default:
		return ""
	}
}

func (a App) overlayView(width, height int) string {
	switch a.TopOverlay() {
	case OverlayHelp:
		// Help wraps long sections; it must wrap to the width the
		// overlay box actually renders, not get truncated by it.
		return help.View(a.keymap, a.footerScreen(), overlayInnerWidth(width))
	case OverlayPalette:
		// Box chrome (4 rows) plus the palette's prompt and footer (3)
		// leave the rest of the body for items.
		maxItems := 0
		if height > 0 {
			maxItems = max(bodyHeight(height)-7, 3)
		}
		return palette.ViewSize(a.palette, overlayInnerWidth(width), maxItems)
	case OverlayConfirm:
		return confirm.View(a.confirm, width-20)
	case OverlayTimeJump:
		// The picker wants three rows (input, entry, marker); see overlayBox.
		rows := 0 // unbounded
		if body := bodyHeight(height); body >= 7 {
			rows = body - 4
		} else if body >= 3 {
			rows = body - 2
		} else if body > 0 {
			rows = body
		}
		return timejump.ViewSize(a.timeJump, overlayInnerWidth(width), rows)
	case OverlayApprovals:
		return approvals.View(a.approvals, overlayInnerWidth(width))
	default:
		return ""
	}
}

func (a App) chromeParts() (string, string, string) {
	switch a.Route() {
	case RouteWelcome:
		if a.firstWelcome {
			return "hound", "welcome · first run", a.build.Version
		}
		return "hound", "welcome", a.build.Version
	case RouteDetail:
		return "hound", detailContext(a.detail.Run), shortSHA(a.detail.Run.HeadSHA)
	case RouteFailure:
		if load := a.load; load != nil && load.kind == loadKindFailure {
			// Stale counts from prior content mislead during a fetch.
			return "hound", "failed step", "fetching…"
		}
		return "hound", "failed step", failureRight(a.failure)
	case RouteLog:
		if load := a.load; load != nil && load.kind == loadKindLog {
			return "hound", "full log", "fetching…"
		}
		return "hound", "full log", logRight(a.log)
	case RouteWatch:
		if load := a.load; load != nil && load.kind == loadKindWatch {
			return "hound", "watch", "chasing…"
		}
		if a.watch.State.Run.ID == 0 {
			return "hound", "watch", ""
		}
		follow := "follow ○"
		if a.watch.Follow {
			follow = "follow ●"
		}
		state := "streaming"
		if a.watch.Finished() {
			state = a.watch.Outcome()
		}
		return "hound", runChromeTitle(a.watch.State.Run), state + " · " + follow
	case RouteWatchBoard:
		return "hound", packContext(a.board), a.board.Summary().String()
	case RouteDispatch:
		return "hound", "workflow_dispatch", firstNonEmpty(a.dispatch.Workflow.Name, a.dispatch.Workflow.ID)
	case RouteDiff:
		if load := a.load; load != nil && load.kind == loadKindDiff {
			return "hound", "the trail", "sniffing…"
		}
		return "hound", diffContext(a.diff.Verdict), diffRight(a.diff.Verdict)
	case RouteFlakes:
		if load := a.load; load != nil && load.kind == loadKindFlakes {
			return "hound", "the scent check", "sniffing…"
		}
		return "hound", flakesContext(a.flakes.Report), flakesRight(a.flakes.Report)
	case RouteCaches:
		if load := a.load; load != nil && load.kind == loadKindCaches {
			return "hound", "the kennel · caches", "fetching…"
		}
		return "hound", "the kennel · caches", caches.UsageLine(a.caches.Usage, a.caches.Cap)
	case RouteQueue:
		if load := a.load; load != nil && load.kind == loadKindQueue {
			return "hound", "GitHub queue", "reading…"
		}
		return "hound", queueContext(a.queue.Report), queueRight(a.queue.Report)
	case RouteWorkflows:
		if load := a.load; load != nil && load.kind == loadKindWorkflows {
			return "hound", "the pack · workflows", "counting…"
		}
		return "hound", "the pack · workflows", workflowsRight(a.workflows)
	default:
		// The identity is the authenticated login once known — never the
		// git author name, which is not a GitHub login.
		return "hound", branchContext(a.runs.Context.Scope, a.runs.Context.Branch, a.viewer.Login()), runsRight(a.runs, a.refreshCount, a.runsMeta)
	}
}

// packContext names the board's scent in the chrome: the shared sha
// and event the pack is running on.
func packContext(b watch.Board) string {
	context := "the hunt"
	if strings.TrimSpace(b.HeadSHA) != "" {
		context += " " + icons.Breadcrumb + " " + shortSHA(b.HeadSHA)
		if strings.TrimSpace(b.Event) != "" {
			context += " " + strings.TrimSpace(b.Event)
		}
	}
	return context
}

func flakesContext(report usecase.FlakeReport) string {
	if strings.TrimSpace(report.Workflow) == "" {
		return "the scent check"
	}
	context := "the scent check " + icons.Breadcrumb + " " + strings.TrimSpace(report.Workflow)
	if strings.TrimSpace(report.Branch) != "" {
		context += " · " + strings.TrimSpace(report.Branch)
	}
	return context
}

func flakesRight(report usecase.FlakeReport) string {
	switch report.Status {
	case usecase.FlakeStatusFlaky:
		return "squirrel"
	case usecase.FlakeStatusSuspect:
		return "suspect"
	case usecase.FlakeStatusClean:
		return "fresh scent"
	case usecase.FlakeStatusInsufficient:
		return "thin trail"
	default:
		return ""
	}
}

func diffContext(verdict usecase.RegressionVerdict) string {
	if strings.TrimSpace(verdict.Workflow) == "" {
		return "the trail"
	}
	context := "the trail " + icons.Breadcrumb + " " + strings.TrimSpace(verdict.Workflow)
	if strings.TrimSpace(verdict.Branch) != "" {
		context += " · " + strings.TrimSpace(verdict.Branch)
	}
	return context
}

func diffRight(verdict usecase.RegressionVerdict) string {
	switch verdict.Status {
	case usecase.RegressionLocated:
		return fmt.Sprintf("#%d %s → #%d %s", verdict.LastGood.RunNumber, icons.Success, verdict.FirstBad.RunNumber, icons.Failure)
	case usecase.RegressionGreen:
		return "all clean"
	case usecase.RegressionInconclusive:
		return "trail cold"
	default:
		return ""
	}
}

func queueContext(report model.ConcurrencyReport) string {
	context := "GitHub queue"
	switch report.Target.Kind {
	case model.ConcurrencyTargetRun:
		if report.Target.RunID != 0 {
			context += fmt.Sprintf(" %s run %d", icons.Breadcrumb, report.Target.RunID)
		}
	case model.ConcurrencyTargetJob:
		if report.Target.JobID != 0 {
			context += fmt.Sprintf(" %s job %d", icons.Breadcrumb, report.Target.JobID)
		}
	case model.ConcurrencyTargetGroup:
		if strings.TrimSpace(report.Target.GroupName) != "" {
			context += " " + icons.Breadcrumb + " " + strings.TrimSpace(report.Target.GroupName)
		}
	}
	return context
}

func queueRight(report model.ConcurrencyReport) string {
	if report.Status == "" {
		return ""
	}
	if report.Status == model.ConcurrencyStatusBlocked {
		return fmt.Sprintf("%d ahead", len(report.Blockers))
	}
	return string(report.Status)
}

func workflowsRight(m workflowsscreen.Model) string {
	total := len(m.Workflows)
	if total == 0 {
		return ""
	}
	noun := "workflows"
	if total == 1 {
		noun = "workflow"
	}
	offDuty := 0
	for _, workflow := range m.Workflows {
		if workflow.State != model.WorkflowStateActive {
			offDuty++
		}
	}
	if offDuty == 0 {
		return fmt.Sprintf("%d %s · all on duty", total, noun)
	}
	return fmt.Sprintf("%d %s · %d off duty", total, noun, offDuty)
}

func hasLaunchContext(ctx usecase.LaunchContext) bool {
	return ctx.Repo != "" || ctx.Branch != "" || ctx.Actor != "" || ctx.State != "" || len(ctx.Runs) > 0 || len(ctx.Workflows) > 0 || ctx.Notice != "" || ctx.ErrorMessage != ""
}

func branchContext(scope usecase.LaunchScope, branch, actor string) string {
	label := "repo all branches"
	if scope == usecase.LaunchScopeBranch && strings.TrimSpace(branch) != "" {
		label = "branch " + strings.TrimSpace(branch)
	}
	if strings.TrimSpace(actor) == "" {
		return "⎇ " + label
	}
	return "⎇ " + label + " · @" + strings.TrimSpace(actor)
}

func runChromeTitle(run model.Run) string {
	name := firstNonEmpty(run.Name, run.DisplayTitle, run.Path)
	switch {
	case name != "" && run.RunNumber > 0:
		return fmt.Sprintf("%s #%d", name, run.RunNumber)
	case name != "":
		return name
	case run.RunNumber > 0:
		return fmt.Sprintf("#%d", run.RunNumber)
	case run.ID > 0:
		return fmt.Sprintf("run %d", run.ID)
	default:
		return ""
	}
}

func runsRight(m runs.Model, refreshCount int, meta usecase.RequestMeta) string {
	count := len(m.Context.Runs)
	if m.Context.Scope == usecase.LaunchScopeRepo && len(m.Context.RepoRuns) > 0 {
		count = len(m.Context.RepoRuns)
	}
	if m.Context.Scope == usecase.LaunchScopeBranch && len(m.Context.BranchRuns) > 0 {
		count = len(m.Context.BranchRuns)
	}
	if strings.TrimSpace(m.Filter) != "" {
		// Under a filter the header counts what the list shows, not
		// another query's cache.
		count = len(m.FilteredRuns())
	}
	if count == 0 {
		if strings.TrimSpace(m.Filter) != "" {
			return "no runs match"
		}
		return "no runs loaded"
	}
	value := numfmt.Group(count) + " runs loaded"
	if count == 1 {
		value = "1 run loaded"
	}
	if refreshCount > 0 {
		value += " · live"
	}
	if meta.RateRemaining != "" {
		value += " · " + meta.RateRemaining
		if limit, err := strconv.Atoi(meta.RateLimit); err == nil && limit > 0 {
			value += "/" + compactCount(limit)
		}
	}
	if meta.Status == 304 || meta.Cache == "hit" {
		value += " · 304"
	}
	return value
}

// compactCount shortens a round thousand: 5000 → 5k.
func compactCount(n int) string {
	if n >= 1000 && n%1000 == 0 {
		return strconv.Itoa(n/1000) + "k"
	}
	return strconv.Itoa(n)
}

func logRight(m logscreen.Model) string {
	if m.Search.Query != "" {
		return "match " + numfmt.Group(m.Search.Current) + "/" + numfmt.Group(m.Search.Total)
	}
	if m.Folded() {
		return fmt.Sprintf("%s lines → %s rows", numfmt.Group(len(m.Document.Lines)), numfmt.Group(m.Rows()))
	}
	return numfmt.Group(len(m.Document.Lines)) + " lines"
}

func failureRight(m failure.Model) string {
	if m.TotalLines > 0 {
		return numfmt.Group(m.TotalLines) + " log lines"
	}
	return ""
}

func detailContext(run model.Run) string {
	title := runChromeTitle(run)
	if strings.TrimSpace(run.HeadBranch) == "" {
		return title
	}
	if title == "" {
		return strings.TrimSpace(run.HeadBranch)
	}
	return title + " › " + strings.TrimSpace(run.HeadBranch)
}

func shortSHA(sha string) string {
	if sha == "" {
		return ""
	}
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func paletteItems(km keys.Keymap, workflows []dispatch.Workflow) []palette.Item {
	items := []palette.Item{
		{Name: "runs", Description: "workflow runs · this branch", Tag: "default", Route: "runs"},
		{Name: "runs --all", Description: "runs across all branches", Route: "runs --all"},
		{Name: "run:failed", Description: "filtered to failures", Route: "run:failed"},
		{Name: "My runs", Description: "actor:@me in this scope", Route: "runs:mine"},
		{Name: "All actors", Description: "clear the actor filter", Route: "runs:all-actors"},
		{Name: "watch", Description: "the hunt · watch the run's event group", Route: string(RouteWatch)},
		{Name: "artifacts", Description: "selected run's artifacts", Route: "artifacts"},
		{Name: "approvals", Description: "review the deploy gate", Route: "approvals"},
		{Name: "diff", Description: "who broke main? · the trail", Route: string(RouteDiff)},
		{Name: "flakes", Description: "flaky or real? · the scent check", Route: string(RouteFlakes)},
		{Name: "queue", Description: "GitHub queue · concurrency blockers", Route: string(RouteQueue)},
		{Name: "caches", Description: "the kennel · cache usage & eviction", Route: string(RouteCaches)},
		{Name: "workflows", Description: "the pack · states, wake & muzzle", Route: string(RouteWorkflows)},
		{Name: "theme", Description: "switch Bramble / Bone (" + km.KeyFor("theme") + ")", Route: "theme"},
	}
	if len(workflows) == 0 {
		items = append(items, palette.Item{Name: "dispatch", Description: "trigger workflow_dispatch", Route: string(RouteDispatch)})
		return items
	}
	return append(items, dispatchPaletteItems(workflows)...)
}

func dispatchPaletteItems(workflows []dispatch.Workflow) []palette.Item {
	items := make([]palette.Item, 0, len(workflows))
	for _, workflow := range workflows {
		name := strings.TrimSpace(workflow.Name)
		if name == "" {
			name = workflow.ID
		}
		if name == "" {
			continue
		}
		description := "workflow_dispatch · " + workflowValue(workflow)
		if workflow.State != "" && workflow.State != model.WorkflowStateActive {
			// Non-active workflows stay visible — the badge answers
			// "where did my workflow go" — but selection is refused.
			// The badge replaces the redundant trigger prefix so it
			// survives the 80-column overlay untruncated.
			description = workflowValue(workflow) + " · " + workflowsscreen.BadgeText(workflow.State)
		}
		items = append(items, palette.Item{
			Name:        "dispatch: " + name,
			Description: description,
			Route:       string(RouteDispatch),
			Value:       workflowValue(workflow),
		})
	}
	if len(items) == 0 {
		return []palette.Item{{Name: "dispatch", Description: "trigger workflow_dispatch", Route: string(RouteDispatch)}}
	}
	return items
}

func workflowValue(workflow dispatch.Workflow) string {
	if strings.TrimSpace(workflow.ID) != "" {
		return strings.TrimSpace(workflow.ID)
	}
	return strings.TrimSpace(workflow.Name)
}

func (a App) screenBody(width, height int) string {
	bodyWidth := contentWidth(width)
	if body, ok := a.routeErrorBody(a.Route(), bodyWidth); ok {
		return body
	}
	if body, ok := a.unloadedRouteBody(a.Route(), bodyWidth); ok {
		return body
	}
	switch a.Route() {
	case RouteWelcome:
		return welcome.View(welcome.Model{Build: a.build, Theme: a.theme}, bodyWidth, max(height-6, 0))
	case RouteRuns:
		if body, ok := a.launchStateBody(bodyWidth); ok {
			return body
		}
		runsModel := a.runs
		runsModel.Theme = a.theme
		// Read the identity at paint time so the @me summary and the
		// header can never disagree for a frame.
		runsModel.Viewer = a.viewer.Login()
		if load := a.load; load != nil && (load.kind == loadKindRuns || load.kind == loadKindDispatch) {
			runsModel.Loading = true
			runsModel.LoadingLine = loadingLine(a.theme, load, bodyWidth, time.Now())
		}
		runsModel.Pace, runsModel.PaceAsOf = a.paceForRuns(runsModel)
		runsModel.Verdicts = a.verdictsFor(runsModel.Context.Runs)
		runsModel.NoApproveAccess = a.pushAccess == accessDenied
		runsModel.Stale = a.staleRuns(runsModel.Context.Runs, time.Now())
		return runs.ViewSize(runsModel, bodyWidth, bodyHeight(height), time.Now())
	case RouteDetail:
		detailModel := a.detail
		detailModel.Theme = a.theme
		detailModel.Pace, detailModel.PaceHint = a.detailPace(), a.config.Pace && a.paceJobResolver != nil
		detailModel.HeldRuns = len(a.heldOnCommit(detailModel.Run))
		detailModel.Verdict = a.listVerdict(detailModel.Run)
		detailModel.NoApproveAccess = a.pushAccess == accessDenied
		if load := a.load; load != nil && load.kind == loadKindDetail {
			detailModel.Loading = true
			detailModel.LoadingLine = loadingLine(a.theme, load, bodyWidth/2, time.Now())
		}
		return detail.ViewSize(detailModel, bodyWidth, bodyHeight(height))
	case RouteFailure:
		if load := a.load; load != nil && load.kind == loadKindFailure {
			return loadingBody(a.theme, load, bodyWidth, time.Now())
		}
		failureModel := a.failure
		failureModel.Theme = a.theme
		return failure.ViewSize(failureModel, bodyWidth, bodyHeight(height))
	case RouteLog:
		if load := a.load; load != nil && load.kind == loadKindLog {
			return loadingBody(a.theme, load, bodyWidth, time.Now())
		}
		logModel := a.log
		logModel.Theme = a.theme
		if rows := bodyHeight(height) - 1; rows > 0 {
			logModel.Height = rows
		}
		logModel.Width = bodyWidth
		return logscreen.View(logModel, bodyWidth)
	case RouteWatch:
		if load := a.load; load != nil && load.kind == loadKindWatch {
			return loadingBody(a.theme, load, bodyWidth, time.Now())
		}
		watchModel := a.watch
		watchModel.Theme = a.theme
		watchModel.Pace = a.paceFor(watchModel.State.Repo, []model.Run{watchModel.State.Run})[watchModel.State.Run.ID]
		return watch.ViewSize(watchModel, bodyWidth, bodyHeight(height))
	case RouteWatchBoard:
		boardModel := a.board
		boardModel.Theme = a.theme
		boardModel.Pace = a.paceFor(boardModel.Repo, boardModel.Runs)
		if load := a.load; load != nil && load.kind == loadKindPack {
			boardModel.Loading = true
			boardModel.LoadingLine = loadingLine(a.theme, load, bodyWidth, time.Now())
		}
		return watch.BoardViewSize(boardModel, bodyWidth, bodyHeight(height), time.Now())
	case RouteDispatch:
		if load := a.load; load != nil && load.kind == loadKindDispatch {
			return loadingBody(a.theme, load, bodyWidth, time.Now())
		}
		return dispatch.View(a.dispatch, bodyWidth)
	case RouteDiff:
		if load := a.load; load != nil && load.kind == loadKindDiff {
			return loadingBody(a.theme, load, bodyWidth, time.Now())
		}
		diffModel := a.diff
		diffModel.Theme = a.theme
		return diffscreen.ViewSize(diffModel, bodyWidth, bodyHeight(height))
	case RouteFlakes:
		if load := a.load; load != nil && load.kind == loadKindFlakes {
			return loadingBody(a.theme, load, bodyWidth, time.Now())
		}
		flakesModel := a.flakes
		flakesModel.Theme = a.theme
		return flakesscreen.ViewSize(flakesModel, bodyWidth, bodyHeight(height))
	case RouteCaches:
		if load := a.load; load != nil && load.kind == loadKindCaches {
			return loadingBody(a.theme, load, bodyWidth, time.Now())
		}
		cachesModel := a.caches
		cachesModel.Theme = a.theme
		return caches.ViewSize(cachesModel, bodyWidth, bodyHeight(height), time.Now())
	case RouteQueue:
		if load := a.load; load != nil && load.kind == loadKindQueue {
			return loadingBody(a.theme, load, bodyWidth, time.Now())
		}
		queueModel := a.queue
		queueModel.Theme = a.theme
		return queuescreen.ViewSize(queueModel, bodyWidth, bodyHeight(height))
	case RouteWorkflows:
		if load := a.load; load != nil && load.kind == loadKindWorkflows {
			return loadingBody(a.theme, load, bodyWidth, time.Now())
		}
		workflowsModel := a.workflows
		workflowsModel.Theme = a.theme
		return workflowsscreen.ViewSize(workflowsModel, bodyWidth, bodyHeight(height))
	default:
		return string(a.Route())
	}
}

func (a App) routeErrorBody(route Route, width int) (string, bool) {
	if a.routeErrors == nil {
		return "", false
	}
	message := strings.TrimSpace(a.routeErrors[route])
	if message == "" {
		return "", false
	}
	return empty.View(empty.Model{
		Kind:    empty.KindError,
		Repo:    a.runs.Context.Repo,
		Branch:  a.runs.Context.Branch,
		Message: message,
	}, width), true
}

func (a App) unloadedRouteBody(route Route, width int) (string, bool) {
	message := ""
	switch route {
	case RouteFailure:
		// Pending-load guard like the sibling routes: during the fetch
		// the loading body owns the screen, not this error (QA round
		// 17, pre-existing gap).
		pendingFailure := a.load != nil && a.load.kind == loadKindFailure
		if a.failure.RunID == 0 && len(a.failure.Report.Log.Lines) == 0 && !pendingFailure {
			message = "failure unavailable: select a failed job with live GitHub data loaded"
		}
	case RouteLog:
		pendingLog := a.load != nil && a.load.kind == loadKindLog
		if len(a.log.Document.Lines) == 0 && !pendingLog {
			message = "log unavailable: select a job with live GitHub logs loaded"
		}
	case RouteWatch:
		pendingWatch := a.load != nil && a.load.kind == loadKindWatch
		if a.watch.State.Run.ID == 0 && !pendingWatch {
			message = "watch unavailable: select a live run first"
		}
	case RouteDispatch:
		if a.dispatch.Workflow.ID == "" && a.dispatch.Workflow.Name == "" {
			message = "dispatch unavailable: no workflow has been loaded"
		}
	case RouteDiff:
		pendingDiff := a.load != nil && a.load.kind == loadKindDiff
		if a.diff.Verdict.Status == "" && !pendingDiff {
			message = "the trail is empty: select a run and jump with :diff"
		}
	case RouteFlakes:
		pendingFlakes := a.load != nil && a.load.kind == loadKindFlakes
		if a.flakes.Report.Status == "" && !pendingFlakes {
			message = "no scent on file: select a run and jump with :flakes"
		}
	case RouteWorkflows:
		pendingWorkflows := a.load != nil && a.load.kind == loadKindWorkflows
		if len(a.workflows.Workflows) == 0 && !pendingWorkflows {
			message = "the pack is empty: no workflows loaded"
		}
	case RouteQueue:
		pendingQueue := a.load != nil && a.load.kind == loadKindQueue
		if a.queue.Report.Status == "" && !pendingQueue {
			message = "GitHub queue unavailable: select a run and jump with :queue"
		}
	}
	if message == "" {
		return "", false
	}
	return empty.View(empty.Model{
		Kind:    empty.KindError,
		Repo:    a.runs.Context.Repo,
		Branch:  a.runs.Context.Branch,
		Message: message,
	}, width), true
}

func routeForLaunch(ctx usecase.LaunchContext) Route {
	switch ctx.State {
	case usecase.LaunchStateWatch:
		return RouteWatch
	case usecase.LaunchStateDispatch:
		return RouteDispatch
	default:
		return RouteRuns
	}
}

func watchModelForLaunch(ctx usecase.LaunchContext, runsModel runs.Model) watch.Model {
	if ctx.State != usecase.LaunchStateWatch {
		return watch.Model{}
	}
	run, ok := runsModel.SelectedRun()
	if !ok {
		return watch.Model{}
	}
	return watch.NewModel(watch.State{
		Repo:   ctx.Repo,
		Branch: firstNonEmpty(ctx.Branch, run.HeadBranch),
		Run:    run,
	})
}

func (a App) launchStateBody(width int) (string, bool) {
	ctx := a.runs.Context
	switch ctx.State {
	case usecase.LaunchStateError:
		kind := empty.KindError
		if ctx.Repo == "" && ctx.ErrorKind != usecase.APIErrorAuth {
			kind = empty.KindNoRepository
		}
		return empty.View(empty.Model{
			Kind:    kind,
			Repo:    ctx.Repo,
			Branch:  ctx.Branch,
			Message: ctx.ErrorMessage,
		}, width), true
	case usecase.LaunchStateEmpty:
		kind := empty.KindNoRuns
		if len(ctx.Workflows) == 0 {
			kind = empty.KindNoWorkflows
		}
		return empty.View(empty.Model{
			Kind:    kind,
			Repo:    ctx.Repo,
			Branch:  ctx.Branch,
			Message: ctx.Notice,
		}, width), true
	default:
		return "", false
	}
}

func contentWidth(width int) int {
	if width < minFrameWidth {
		width = minFrameWidth
	}
	bodyWidth := max(width-2, 1)
	return bodyWidth
}

func toastLayer(th theme.Theme, body string, model toast.Model, width int) string {
	if len(model.Toasts) == 0 || width <= 0 {
		return body
	}
	bodyLines := splitLines(body)
	toasts := model.Toasts
	if len(toasts) > 2 {
		toasts = toasts[len(toasts)-2:]
	}
	for i, item := range toasts {
		line := toastText(th, item, width)
		if i >= len(bodyLines) {
			bodyLines = append(bodyLines, "")
		}
		bodyLines[i] = mergeRight(bodyLines[i], line, width)
	}
	return strings.Join(bodyLines, "\n")
}

func toastText(th theme.Theme, item toast.Toast, width int) string {
	message := strings.TrimSpace(item.Message)
	value := toast.Glyph(item.Severity) + " " + item.Title
	if message != "" {
		value += " · " + message
	}
	if visibleLen(value) > width && item.SourceClass == usecase.ErrorClassRateLimit {
		value = toast.Glyph(item.Severity) + " Rate limit"
		if message != "" {
			value += " · " + message
		}
	}
	value = fitPlain(value, width)
	color := th.Info
	switch item.Severity {
	case usecase.SeverityOK:
		color = th.OK
	case usecase.SeverityWarn:
		color = th.Run
	case usecase.SeverityError:
		color = th.Fail
	}
	return theme.Fg(color) + value + sgrReset
}

func mergeRight(left, right string, width int) string {
	rightWidth := visibleLen(right)
	if rightWidth >= width {
		return fitPlain(right, width)
	}
	leftWidth := max(width-rightWidth-1, 0)
	left = fitPlain(left, leftWidth)
	spacer := max(width-visibleLen(left)-rightWidth, 1)
	return left + strings.Repeat(" ", spacer) + right
}

func bodyHeight(frameHeight int) int {
	if frameHeight <= 0 {
		return 0
	}
	return max(frameHeight-6, 1)
}

func sampleDetailModel() detail.Model {
	start := time.Date(2026, 6, 7, 17, 42, 0, 0, time.UTC)
	run := model.Run{
		ID:         571,
		Name:       "CI",
		Status:     model.StatusCompleted,
		Conclusion: model.ConclusionFailure,
		HeadBranch: "fix/parser",
		HeadSHA:    "a1b2c3d",
		RunNumber:  571,
		RunAttempt: 2,
		Actor:      "alice",
		// A re-run by someone else: detail attribution names both.
		TriggeringActor: "indrasvat",
	}
	jobs := []model.Job{
		{
			ID:          100,
			Name:        "build",
			Status:      model.StatusCompleted,
			Conclusion:  model.ConclusionFailure,
			Labels:      []string{"ubuntu-latest"},
			StartedAt:   start,
			CompletedAt: start.Add(134 * time.Second),
			Steps: []model.Step{
				step(1, "Set up job", model.ConclusionSuccess, start, 400*time.Millisecond),
				step(2, "Checkout", model.ConclusionSuccess, start.Add(1*time.Second), 1200*time.Millisecond),
				step(3, "Setup Go 1.26", model.ConclusionSuccess, start.Add(3*time.Second), 3100*time.Millisecond),
				step(4, "Cache modules", model.ConclusionSuccess, start.Add(7*time.Second), 2*time.Second),
				step(5, "go build ./...", model.ConclusionSuccess, start.Add(10*time.Second), 18700*time.Millisecond),
				step(6, "go test ./...", model.ConclusionFailure, start.Add(31*time.Second), 41300*time.Millisecond),
				step(7, "Upload coverage", model.ConclusionSkipped, start.Add(74*time.Second), 0),
				step(8, "Complete job", model.ConclusionSuccess, start.Add(133*time.Second), 100*time.Millisecond),
			},
		},
		job(101, "lint", model.ConclusionSuccess, start.Add(5*time.Second), 31*time.Second),
		job(102, "test (1.25)", model.ConclusionSuccess, start.Add(7*time.Second), 108*time.Second),
		job(103, "test (1.26)", model.ConclusionSuccess, start.Add(9*time.Second), 112*time.Second),
		{ID: 104, Name: "deploy", Status: model.StatusQueued, Conclusion: model.ConclusionNone, Labels: []string{"ubuntu-latest"}},
	}
	artifacts := []model.Artifact{
		{ID: 901, Name: "coverage", SizeInBytes: 1262848, CreatedAt: start.Add(135 * time.Second), ExpiresAt: start.AddDate(0, 0, 7)},
		{ID: 902, Name: "playwright-report-shard-3-of-8-chromium-darwin-arm64", SizeInBytes: 348160, CreatedAt: start.Add(136 * time.Second), ExpiresAt: start.AddDate(0, 0, 7)},
		{ID: 903, Name: "old-report", SizeInBytes: 52480, Expired: true, CreatedAt: start.AddDate(0, -3, 0), ExpiresAt: start.AddDate(0, -3, 7)},
	}
	return detail.NewModel(run, jobs).WithRepo("indrasvat/gh-hound").WithArtifacts(artifacts)
}

// samplePaceJobBaseline backs the detail-pace fixtures: build ~1m31s
// with go build ~6s (p90 10s), and the test (1.26) leg ~1m00s, so the
// sample run's go build (18.7s) and test (1.26) (1m52s) read slow.
func samplePaceJobBaseline(samples int) *usecase.PaceJobBaseline {
	jb := &usecase.PaceJobBaseline{BaselineBranch: "fix/parser", Runs: samples, Jobs: map[string][]time.Duration{}, Steps: map[string][]time.Duration{}}
	for i := range samples {
		jb.Jobs["build"] = append(jb.Jobs["build"], time.Duration(86+i%11)*time.Second)
		jb.Jobs["test (1.26)"] = append(jb.Jobs["test (1.26)"], time.Duration(56+i%9)*time.Second)
		jb.Jobs["lint"] = append(jb.Jobs["lint"], time.Duration(29+i%5)*time.Second)
		jb.Steps["build\x00go build ./..."] = append(jb.Steps["build\x00go build ./..."], []time.Duration{5, 6, 6, 7, 10}[i%5]*time.Second)
		jb.Steps["build\x00Checkout"] = append(jb.Steps["build\x00Checkout"], time.Second)
	}
	return jb
}

func DetailModelForRun(run model.Run) detail.Model {
	return detail.NewModel(run, nil)
}

func sampleQueueReport() model.ConcurrencyReport {
	pos0, pos1 := 0, 1
	holder := model.ConcurrencyMember{
		RunID:        30433642,
		RunName:      "Deploy",
		RunHTMLURL:   "https://github.com/indrasvat/gh-hound/actions/runs/30433642",
		Status:       model.StatusInProgress,
		Position:     &pos0,
		BlocksTarget: true,
	}
	target := model.ConcurrencyMember{
		RunID:      30433644,
		RunName:    "Deploy",
		RunHTMLURL: "https://github.com/indrasvat/gh-hound/actions/runs/30433644",
		Status:     model.StatusPending,
		Position:   &pos1,
		Target:     true,
	}
	groupCount := 1
	group := model.ConcurrencyGroup{
		GroupName:            "deploy-prod",
		GroupURL:             "https://api.github.com/repos/indrasvat/gh-hound/actions/concurrency_groups/deploy-prod",
		ConfiguredGroupCount: &groupCount,
		ActiveMemberCount:    2,
		TargetPosition:       &pos1,
		Members:              []model.ConcurrencyMember{holder, target},
	}
	return model.ConcurrencyReport{
		Repo:   "indrasvat/gh-hound",
		Target: model.ConcurrencyTarget{Kind: model.ConcurrencyTargetRun, RunID: 30433644},
		Status: model.ConcurrencyStatusBlocked,
		Decision: model.ConcurrencyDecision{
			Action:     model.ConcurrencyActionWait,
			Confidence: "high",
			Reason:     "target is pending behind a GitHub Actions concurrency group",
		},
		Summary:              "1 item(s) ahead of target",
		ConfiguredGroupCount: 1,
		Groups:               []model.ConcurrencyGroup{group},
		Blockers:             []model.ConcurrencyMember{holder},
	}
}

func job(id int64, name string, conclusion model.Conclusion, started time.Time, elapsed time.Duration) model.Job {
	return model.Job{
		ID:          id,
		Name:        name,
		Status:      model.StatusCompleted,
		Conclusion:  conclusion,
		Labels:      []string{"ubuntu-latest"},
		StartedAt:   started,
		CompletedAt: started.Add(elapsed),
		Steps: []model.Step{
			step(1, "Set up job", model.ConclusionSuccess, started, 500*time.Millisecond),
			step(2, "Run "+name, conclusion, started.Add(time.Second), elapsed-time.Second),
		},
	}
}

func step(number int, name string, conclusion model.Conclusion, started time.Time, elapsed time.Duration) model.Step {
	status := model.StatusCompleted
	completed := started.Add(elapsed)
	if conclusion == model.ConclusionNone {
		status = model.StatusQueued
		completed = time.Time{}
	}
	return model.Step{
		Number:      number,
		Name:        name,
		Status:      status,
		Conclusion:  conclusion,
		StartedAt:   started,
		CompletedAt: completed,
	}
}

func sampleRunsModel() runs.Model {
	now := time.Now().UTC().Truncate(time.Second)
	return runs.NewModel(usecase.LaunchContext{
		Repo:   "indrasvat/gh-hound",
		Branch: "fix/parser",
		Actor:  "indrasvat",
		State:  usecase.LaunchStateRuns,
		Runs: []model.Run{
			{ID: 571, Name: "CI", DisplayTitle: "parser fix validation", Event: "pull_request", Status: model.StatusCompleted, Conclusion: model.ConclusionFailure, RunNumber: 571, Actor: "indrasvat", HeadBranch: "fix/parser", HeadSHA: "a1b2c3d", UpdatedAt: now.Add(-12 * time.Second), RunStartedAt: now.Add(-2 * time.Minute)},
			{ID: 570, Name: "CI", DisplayTitle: "push smoke", Event: "push", Status: model.StatusInProgress, Conclusion: model.ConclusionNone, RunNumber: 570, Actor: "indrasvat", HeadBranch: "fix/parser", HeadSHA: "b4c5d6e", UpdatedAt: now, RunStartedAt: now.Add(-48 * time.Second)},
			{ID: 569, Name: "Release", DisplayTitle: "snapshot release", Event: "push", Status: model.StatusCompleted, Conclusion: model.ConclusionSuccess, RunNumber: 569, Actor: "indrasvat", HeadBranch: "fix/parser", HeadSHA: "c7d8e9f", UpdatedAt: now.Add(-3 * time.Minute), RunStartedAt: now.Add(-4 * time.Minute)},
			{ID: 568, Name: "CodeQL", DisplayTitle: "weekly scan", Event: "schedule", Status: model.StatusCompleted, Conclusion: model.ConclusionSuccess, RunNumber: 568, Actor: "github-actions[bot]", HeadBranch: "fix/parser", HeadSHA: "d0e1f2a", UpdatedAt: now.Add(-2 * time.Hour), RunStartedAt: now.Add(-121 * time.Minute)},
			{ID: 567, Name: "CI", DisplayTitle: "manual retry", Event: "workflow_dispatch", Status: model.StatusCompleted, Conclusion: model.ConclusionCancelled, RunNumber: 567, Actor: "a-very-long-contributor-login-name", TriggeringActor: "indrasvat", RunAttempt: 2, HeadBranch: "fix/parser", HeadSHA: "1029384", UpdatedAt: now.Add(-3 * time.Hour), RunStartedAt: now.Add(-181 * time.Minute)},
			{ID: 566, Name: "Deploy", DisplayTitle: "staging deploy", Event: "push", Status: model.StatusQueued, Conclusion: model.ConclusionNone, RunNumber: 566, Actor: "alice", HeadBranch: "fix/parser", HeadSHA: "5647382", UpdatedAt: now.Add(-3 * time.Hour), RunStartedAt: now.Add(-3 * time.Hour)},
			{ID: 565, Name: "Docs", DisplayTitle: "docs refresh", Event: "push", Status: model.StatusCompleted, Conclusion: model.ConclusionSuccess, RunNumber: 565, HeadBranch: "fix/parser", HeadSHA: "e3f4a5b", UpdatedAt: now.Add(-3 * time.Hour), RunStartedAt: now.Add(-181 * time.Minute)},
			{ID: 564, Name: "Security", DisplayTitle: "dependency audit", Event: "workflow_dispatch", Status: model.StatusCompleted, Conclusion: model.ConclusionSuccess, RunNumber: 564, Actor: "dependabot[bot]", HeadBranch: "fix/parser", HeadSHA: "f6a7b8c", UpdatedAt: now.Add(-4 * time.Hour), RunStartedAt: now.Add(-241 * time.Minute)},
		},
	})
}

// sampleWaitingRunsModel mirrors the fake adapter's waiting scenario:
// the newest run holds at a deployment gate.
// sampleActorFilteredModel is the list after actor:@me resolved to
// indrasvat: only their runs, fetched under that filter.
func sampleActorFilteredModel() runs.Model {
	m := sampleRunsModel()
	mine := []model.Run{}
	for _, run := range m.Context.Runs {
		if run.Actor == "indrasvat" {
			mine = append(mine, run)
		}
	}
	m.Context.Runs = mine
	m.Filter, m.Viewer = "actor:@me", "indrasvat"
	m.DataKeys = map[usecase.LaunchScope]string{"": m.ServerKey()}
	return m
}

func sampleWaitingRunsModel() runs.Model {
	now := time.Now().UTC().Truncate(time.Second)
	return runs.NewModel(usecase.LaunchContext{
		Repo:   "indrasvat/gh-hound",
		Branch: "main",
		Actor:  "indrasvat",
		Scope:  usecase.LaunchScopeBranch,
		State:  usecase.LaunchStateRuns,
		Runs: []model.Run{
			{ID: 30433655, Name: "Deploy", DisplayTitle: "production rollout", Event: "push", Status: model.StatusWaiting, Conclusion: model.ConclusionNone, RunNumber: 572, Actor: "indrasvat", HeadBranch: "main", HeadSHA: "a1b2c3d", UpdatedAt: now.Add(-90 * time.Second), RunStartedAt: now.Add(-2 * time.Minute)},
			{ID: 30433571, Name: "CI", DisplayTitle: "fix parser", Event: "pull_request", Status: model.StatusCompleted, Conclusion: model.ConclusionSuccess, RunNumber: 571, Actor: "indrasvat", HeadBranch: "main", HeadSHA: "b4c5d6e", UpdatedAt: now.Add(-12 * time.Minute), RunStartedAt: now.Add(-14 * time.Minute)},
			{ID: 30433570, Name: "Docs", DisplayTitle: "docs refresh", Event: "push", Status: model.StatusCompleted, Conclusion: model.ConclusionSuccess, RunNumber: 570, Actor: "indrasvat", HeadBranch: "main", HeadSHA: "c7d8e9f", UpdatedAt: now.Add(-3 * time.Hour), RunStartedAt: now.Add(-181 * time.Minute)},
		},
	})
}

func samplePendingDeployments() []model.PendingDeployment {
	return []model.PendingDeployment{
		{
			EnvironmentID:         7301,
			EnvironmentName:       "production",
			WaitTimer:             0,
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

func sampleAllGreenModel() runs.Model {
	now := time.Now().UTC().Truncate(time.Second)
	return runs.NewModel(usecase.LaunchContext{
		Repo:   "indrasvat/gh-hound",
		Branch: "main",
		Actor:  "indrasvat",
		State:  usecase.LaunchStateAllGreen,
		Runs: []model.Run{
			{ID: 569, Name: "CI", DisplayTitle: "linux matrix", Event: "push", Status: model.StatusCompleted, Conclusion: model.ConclusionSuccess, RunNumber: 569, Actor: "indrasvat", HeadBranch: "main", UpdatedAt: now.Add(-3 * time.Minute), RunStartedAt: now.Add(-4*time.Minute - 2*time.Second)},
			{ID: 568, Name: "Release", DisplayTitle: "snapshot artifacts", Event: "push", Status: model.StatusCompleted, Conclusion: model.ConclusionSuccess, RunNumber: 568, Actor: "alice", HeadBranch: "main", UpdatedAt: now.Add(-1 * time.Hour), RunStartedAt: now.Add(-61*time.Minute - 2*time.Second)},
			{ID: 567, Name: "CodeQL", DisplayTitle: "weekly scan", Event: "schedule", Status: model.StatusCompleted, Conclusion: model.ConclusionSuccess, RunNumber: 567, Actor: "github-actions[bot]", HeadBranch: "main", UpdatedAt: now.Add(-2 * time.Hour), RunStartedAt: now.Add(-121*time.Minute - 2*time.Second)},
			{ID: 566, Name: "Docs", DisplayTitle: "reference refresh", Event: "push", Status: model.StatusCompleted, Conclusion: model.ConclusionSuccess, RunNumber: 566, Actor: "indrasvat", HeadBranch: "main", UpdatedAt: now.Add(-3 * time.Hour), RunStartedAt: now.Add(-181*time.Minute - 2*time.Second)},
			{ID: 565, Name: "Security", DisplayTitle: "dependency audit", Event: "workflow_dispatch", Status: model.StatusCompleted, Conclusion: model.ConclusionSuccess, RunNumber: 565, Actor: "dependabot[bot]", HeadBranch: "main", UpdatedAt: now.Add(-4 * time.Hour), RunStartedAt: now.Add(-241*time.Minute - 2*time.Second)},
			{ID: 564, Name: "Deploy", DisplayTitle: "staging deploy", Event: "push", Status: model.StatusCompleted, Conclusion: model.ConclusionSuccess, RunNumber: 564, Actor: "alice", HeadBranch: "main", UpdatedAt: now.Add(-5 * time.Hour), RunStartedAt: now.Add(-301*time.Minute - 2*time.Second)},
		},
	})
}

func sampleLongRunsModel(count int) runs.Model {
	now := time.Now().UTC().Truncate(time.Second)
	items := make([]model.Run, count)
	for i := range items {
		number := count - i
		items[i] = model.Run{
			ID:           int64(900000 + number),
			Name:         "CI",
			DisplayTitle: fmt.Sprintf("batch %03d", number),
			Event:        "push",
			Status:       model.StatusCompleted,
			Conclusion:   model.ConclusionSuccess,
			RunNumber:    number,
			Actor:        "indrasvat",
			HeadBranch:   "main",
			HeadSHA:      fmt.Sprintf("long%03d", number),
			UpdatedAt:    now.Add(-time.Duration(i) * time.Minute),
			RunStartedAt: now.Add(-time.Duration(i)*time.Minute - 90*time.Second),
		}
	}
	return runs.NewModel(usecase.LaunchContext{
		Repo:   "indrasvat/gh-hound",
		Branch: "main",
		Actor:  "indrasvat",
		State:  usecase.LaunchStateAllGreen,
		Runs:   items,
	})
}

// sampleCachesModel is a calm kennel (~3.1 GiB of 10) for fixtures;
// last-used offsets are now-relative so ages render stably.
func sampleCachesModel() caches.Model {
	now := time.Now().UTC()
	rows := []model.Cache{
		{ID: 9001, Key: "setup-go-Linux-x64-ubuntu24-go-1.26.4-d93f4ea308b07f7c7339055a38006c84c478b6cb448d9d34672d1a6fb9324780", Ref: "refs/heads/main", SizeInBytes: 1610612736, LastAccessedAt: now.Add(-2 * time.Hour), CreatedAt: now.Add(-9 * 24 * time.Hour)},
		{ID: 9002, Key: "go-build-Linux-x64-main", Ref: "refs/heads/main", SizeInBytes: 858993459, LastAccessedAt: now.Add(-26 * time.Hour), CreatedAt: now.Add(-8 * 24 * time.Hour)},
		{ID: 9003, Key: "go-mod-Linux-x64-1f2e3d", Ref: "refs/heads/main", SizeInBytes: 536870912, LastAccessedAt: now.Add(-4 * 24 * time.Hour), CreatedAt: now.Add(-7 * 24 * time.Hour)},
		{ID: 9004, Key: "go-mod-Linux-x64-stale99", Ref: "refs/pull/7/merge", SizeInBytes: 209715200, LastAccessedAt: now.Add(-12 * 24 * time.Hour), CreatedAt: now.Add(-13 * 24 * time.Hour)},
		{ID: 9005, Key: "node-modules-pages-build", Ref: "refs/heads/main", SizeInBytes: 104857600, LastAccessedAt: now.Add(-21 * 24 * time.Hour), CreatedAt: now.Add(-21 * 24 * time.Hour)},
	}
	var total int64
	for _, row := range rows {
		total += row.SizeInBytes
	}
	return caches.NewModel("indrasvat/gh-hound", caches.Data{
		Usage:  model.CacheUsage{ActiveSizeInBytes: total, ActiveCount: len(rows)},
		Caches: rows,
	})
}

// sampleCachesPressureModel sits past the 90% eviction threshold so
// the warning state is pinned in fixtures.
func sampleCachesPressureModel() caches.Model {
	m := sampleCachesModel()
	sizes := []int64{3758096384, 3221225472, 2147483648, 858993459, 429496730}
	var total int64
	for i := range m.Caches {
		m.Caches[i].SizeInBytes = sizes[i%len(sizes)]
		total += m.Caches[i].SizeInBytes
	}
	m.Usage = model.CacheUsage{ActiveSizeInBytes: total, ActiveCount: len(m.Caches)}
	return m
}

func sampleFailureModel() failure.Model {
	report := usecase.FailureReport{
		Job: model.Job{
			ID:         100,
			RunID:      571,
			Name:       "build",
			Status:     model.StatusCompleted,
			Conclusion: model.ConclusionFailure,
			Steps: []model.Step{{
				Number:     6,
				Name:       "go test ./...",
				Status:     model.StatusCompleted,
				Conclusion: model.ConclusionFailure,
			}},
		},
		Log: logs.Parse(strings.Join([]string{
			"17:42:53.114Z go test ./... -race",
			"=== RUN   TestLexIdent/trailing_underscore",
			"    internal/parser/lexer.go:142: got \"foo\" want \"foo_\"",
			"--- FAIL: TestLexIdent/trailing_underscore (0.00s)",
			"##[error]Process completed with exit code 1",
		}, "\n")),
		Annotations: []model.Annotation{{
			Path:      "internal/parser/lexer.go",
			StartLine: 142,
			Level:     "failure",
			Message:   "identifier lexer drops trailing underscore",
		}, {
			Path:      "internal/parser/lexer_test.go",
			StartLine: 88,
			Level:     "failure",
			Message:   "FAIL TestLexIdent/trailing_underscore",
		}},
	}
	return failure.NewModel("indrasvat/gh-hound", 571, report)
}

func sampleLogModel() logscreen.Model {
	doc := logs.Parse(strings.Join([]string{
		"17:42:53Z go test ./... -race",
		"##[group] Run go test ./...",
		"ok    internal/api 0.214s",
		"##[group] test output",
		"=== RUN   TestLexIdent/trailing_underscore",
		"    lexer_test.go:88: got \"foo\" want \"foo_\"",
		"--- FAIL: TestLexIdent/trailing_underscore (0.00s)",
		"FAIL  github.com/indrasvat/gh-hound/internal/parser  0.412s",
		"##[error]Process completed with exit code 1",
	}, "\n"))
	return logscreen.NewModel(doc, 1, 6)
}

func sampleFailureAnnotations() failure.Model {
	report := sampleFailureModel().Report
	report.Job.Name = "vulnerability scan"
	report.Job.Steps[0].Name = "Scan Go dependencies"
	warning := model.Annotation{
		Level: "warning", Path: ".github", StartLine: 273,
		Message: "internal/settings/settings.go:273: using a deprecated option",
	}
	report.Annotations = []model.Annotation{warning, warning}
	report.Log = logs.Parse(strings.Join([]string{
		"2026-12-18T17:42:53.1142190Z govulncheck ./...",
		"2026-12-18T17:42:53.1142200Z potential vulnerability in internal/settings/settings.go:273",
		"2026-12-18T17:42:53.1142210Z ##[error]dependency called from internal/settings/config.go:155",
		"2026-12-18T17:42:53.1142220Z ##[error]Process completed with exit code 1",
	}, "\n"))
	return failure.NewModel("example/anvaya", 5, report)
}

func sampleFinishedWatch() watch.Model {
	m := sampleWatchModel()
	m.State.Run.Status, m.State.Run.Conclusion = model.StatusCompleted, model.ConclusionSuccess
	m.State.Elapsed = "4m26s"
	var rows []string
	for i := range 64 {
		rows = append(rows, fmt.Sprintf("2026-12-18T17:43:02.%07dZ ok    example/release/check%02d 0.214s", i, i+1))
	}
	m.State.Lines = logs.Parse(strings.Join(rows, "\n")).Lines
	return m
}

func sampleWatchModel() watch.Model {
	doc := logs.Parse(strings.Join([]string{
		"17:43:02.781Z go test ./... -race -count=1",
		"ok    github.com/indrasvat/gh-hound/internal/api 0.214s",
		"ok    github.com/indrasvat/gh-hound/internal/render 0.331s",
		"=== RUN   TestLexIdent",
		"=== RUN   TestLexIdent/basic",
		"--- PASS: TestLexIdent/basic (0.00s)",
	}, "\n"))
	return watch.NewModel(watch.State{
		Repo:    "indrasvat/gh-hound",
		Branch:  "main",
		Elapsed: "0m48s",
		Run: model.Run{
			ID:        570,
			Name:      "CI",
			RunNumber: 570,
			Status:    model.StatusInProgress,
		},
		Lines: doc.Lines,
	})
}

// samplePaceBaseline is ten green runs around a p50 of p50 seconds,
// with p90 30s above it.
func samplePaceBaseline(p50 int) usecase.PaceBaseline {
	b := usecase.PaceBaseline{BaselineBranch: "fix/parser"}
	for i, offset := range []int{-40, -20, -10, -5, 0, 5, 10, 20, 30, 40} {
		b.Samples = append(b.Samples, usecase.PaceSample{RunID: int64(9000 + i), Duration: time.Duration(p50+offset) * time.Second})
	}
	return b
}

// noPaceFetch stands in for a resolver in fixtures: baselines are
// seeded, and rendering never fetches.
func noPaceFetch(context.Context, model.Run) (usecase.PaceBaseline, error) {
	return usecase.PaceBaseline{}, fmt.Errorf("fixtures never fetch")
}

// samplePaceRunsModel is the runs fixture with Pace: #570 running with
// about two minutes left, #569 finished well past its usual 4m01s.
func samplePaceRunsModel() runs.Model {
	m := sampleRunsModel()
	now := time.Now().UTC().Truncate(time.Second)
	for i, run := range m.Context.Runs {
		if run.ID == 569 {
			m.Context.Runs[i].RunStartedAt = now.Add(-3*time.Minute - 571*time.Second)
		}
	}
	// Varied finished durations, as the issue's mock reads them.
	took := map[int64]time.Duration{571: 134 * time.Second, 568: 220 * time.Second, 567: 52 * time.Second, 565: 38 * time.Second, 564: 65 * time.Second}
	for i, run := range m.Context.Runs {
		if d, ok := took[run.ID]; ok {
			m.Context.Runs[i].RunStartedAt = run.UpdatedAt.Add(-d)
		}
	}
	m.Pace = map[int64]usecase.PaceBaseline{570: samplePaceBaseline(168), 569: samplePaceBaseline(241), 565: samplePaceBaseline(40)}
	return m
}

// samplePaceAllGreenModel is the all-green home with one run that ran
// well past its usual time.
func samplePaceAllGreenModel() runs.Model {
	m := sampleAllGreenModel()
	slow := m.Context.Runs[0]
	m.Context.Runs[0].RunStartedAt = slow.UpdatedAt.Add(-571 * time.Second)
	m.Pace = map[int64]usecase.PaceBaseline{slow.ID: samplePaceBaseline(241)}
	return m
}

// sampleBoardModel is the pack board fixture: one running, one home,
// one lost, follow-worst engaged so the cursor pins the lost row.
// Elapsed offsets are now-relative so the clock column renders stably.
func sampleBoardModel() watch.Board {
	now := time.Now().UTC().Truncate(time.Second)
	sha := "9f8e7d6c5b4a39281706f5e4d3c2b1a098765432"
	runs := []model.Run{
		{ID: 30433701, Name: "CI", DisplayTitle: "feat: tighten the leash", Event: "push", HeadSHA: sha, HeadBranch: "main", Status: model.StatusCompleted, Conclusion: model.ConclusionSuccess, RunNumber: 601, RunStartedAt: now.Add(-4 * time.Minute), UpdatedAt: now.Add(-94 * time.Second)},
		{ID: 30433702, Name: "Release", DisplayTitle: "feat: tighten the leash", Event: "push", HeadSHA: sha, HeadBranch: "main", Status: model.StatusInProgress, Conclusion: model.ConclusionNone, RunNumber: 602, RunStartedAt: now.Add(-48 * time.Second), UpdatedAt: now},
		{ID: 30433703, Name: "Docs", DisplayTitle: "feat: tighten the leash", Event: "push", HeadSHA: sha, HeadBranch: "main", Status: model.StatusCompleted, Conclusion: model.ConclusionFailure, RunNumber: 603, RunStartedAt: now.Add(-3 * time.Minute), UpdatedAt: now.Add(-108 * time.Second)},
	}
	board := watch.NewBoard("indrasvat/gh-hound", "main", runs[0], runs)
	return board.Update(watch.KeyMsg{Key: "f"})
}

func sampleDiffVerdict() usecase.RegressionVerdict {
	return usecase.RegressionVerdict{
		Repo:     "indrasvat/gh-hound",
		Workflow: "CI",
		Branch:   "main",
		Status:   usecase.RegressionLocated,
		LastGood: model.Run{ID: 30433572, Name: "CI", RunNumber: 572, RunAttempt: 2, HeadSHA: "c2b3a49", Status: model.StatusCompleted, Conclusion: model.ConclusionSuccess},
		FirstBad: model.Run{ID: 30433573, Name: "CI", RunNumber: 573, RunAttempt: 1, HeadSHA: "d3c4b5a", Status: model.StatusCompleted, Conclusion: model.ConclusionFailure},
		SuspectCommits: []model.Commit{
			{SHA: "d3c4b5a9f0e1d2c3b4a5968778695a4b3c2d1e0f", Author: "indrasvat", Message: "feat: sharpen the lexer"},
			{SHA: "cc99aa1b2c3d4e5f60718293a4b5c6d7e8f90a1b", Author: "dependabot[bot]", Message: "chore(deps): bump charmbracelet/x/ansi from 0.11.6 to 0.11.7 with a subject long enough to need the ellipsis"},
			{SHA: "ab12cd34ef56ab12cd34ef56ab12cd34ef56ab12", Author: "web-flow", Message: "docs: refresh the controls table"},
		},
		TotalSuspects: 3,
		CompareURL:    "https://github.com/indrasvat/gh-hound/compare/c2b3a49...d3c4b5a",
		RunsScanned:   4,
		Verdict:       "scent picked up: #572 was clean, #573 wasn't.",
	}
}

// sampleFlakeReport mirrors the fake adapter's flaky scenario: build
// flipped on two reruns and the retry wrapper masked instability.
func sampleFlakeReport() usecase.FlakeReport {
	flipA := model.Run{ID: 30433570, Name: "CI", RunNumber: 570, RunAttempt: 2, HeadSHA: "e5d4c3b", HeadBranch: "main", Status: model.StatusCompleted, Conclusion: model.ConclusionSuccess}
	flipB := model.Run{ID: 30433568, Name: "CI", RunNumber: 568, RunAttempt: 2, HeadSHA: "c3b2a19", HeadBranch: "main", Status: model.StatusCompleted, Conclusion: model.ConclusionSuccess}
	return usecase.FlakeReport{
		Repo:             "indrasvat/gh-hound",
		Workflow:         "ci.yml",
		Branch:           "main",
		Status:           usecase.FlakeStatusFlaky,
		SampleSize:       6,
		Window:           50,
		RunsScanned:      6,
		SignalsEvaluated: []string{"attempt_flips", "cross_run_flaps", "retry_masks"},
		Jobs: []usecase.JobFlake{{
			Job:        "build",
			Score:      1,
			Verdict:    usecase.FlakeStatusFlaky,
			Flips:      2,
			Masks:      2,
			FlakedRuns: 2,
			Evidence: []usecase.FlakeEvidence{
				{Run: flipA, Attempt: 1, Kind: usecase.SignalAttemptFlip, Detail: "#570: failed on attempt 1, passed on a later attempt"},
				{Run: flipA, Attempt: 2, Kind: usecase.SignalRetryMask, Detail: "retry wrapper matched (nick-fields/retry): Run nick-fields/retry@v3"},
				{Run: flipB, Attempt: 1, Kind: usecase.SignalAttemptFlip, Detail: "#568: failed on attempt 1, passed on a later attempt"},
			},
		}},
		Verdict: "seen this one before: it's a squirrel — build flaked 2 of the last 6 runs.",
	}
}

// sampleCleanFlakeReport is the fresh-scent state — a full window with
// nothing wobbling. The flaky scenario can never reach it (it always
// flips), so this fixture is the only lens, human or screenshot, on
// the clean verdict's ok-green header and "nothing wobbled" line.
func sampleCleanFlakeReport() usecase.FlakeReport {
	return usecase.FlakeReport{
		Repo:             "indrasvat/gh-hound",
		Workflow:         "ci.yml",
		Branch:           "main",
		Status:           usecase.FlakeStatusClean,
		SampleSize:       8,
		Window:           50,
		RunsScanned:      8,
		SignalsEvaluated: []string{"attempt_flips", "cross_run_flaps", "retry_masks"},
		Verdict:          "fresh scent — worth chasing: no flake history in the last 8 runs.",
	}
}

func sampleColdTrailVerdict() usecase.RegressionVerdict {
	return usecase.RegressionVerdict{
		Repo:        "openclaw/openclaw",
		Workflow:    "CI",
		Branch:      "main",
		Status:      usecase.RegressionInconclusive,
		RunsScanned: 1000,
		Verdict:     "trail went cold after 1,000 runs.",
	}
}

// sampleWorkflows covers every documented state plus an unknown one,
// mirroring the fake adapter, for fixtures and scenario apps.
func sampleWorkflows() []model.Workflow {
	return []model.Workflow{
		{ID: 123, Name: "CI", Path: ".github/workflows/ci.yml", State: model.WorkflowStateActive, HTMLURL: "https://github.com/indrasvat/gh-hound/actions/workflows/ci.yml"},
		{ID: 124, Name: "Nightly Sweep", Path: ".github/workflows/nightly.yml", State: model.WorkflowStateDisabledInactivity, HTMLURL: "https://github.com/indrasvat/gh-hound/actions/workflows/nightly.yml"},
		{ID: 125, Name: "Stale Patrol", Path: ".github/workflows/stale.yml", State: model.WorkflowStateDisabledManually, HTMLURL: "https://github.com/indrasvat/gh-hound/actions/workflows/stale.yml"},
		{ID: 126, Name: "Fork Gate", Path: ".github/workflows/fork-gate.yml", State: model.WorkflowStateDisabledFork, HTMLURL: "https://github.com/indrasvat/gh-hound/actions/workflows/fork-gate.yml"},
		{ID: 127, Name: "Old Patrol", Path: ".github/workflows/old-patrol.yml", State: model.WorkflowStateDeleted, HTMLURL: "https://github.com/indrasvat/gh-hound/actions/workflows/old-patrol.yml"},
		{ID: 128, Name: "Mystery Cron", Path: ".github/workflows/mystery.yml", State: "disabled_quarantine", HTMLURL: "https://github.com/indrasvat/gh-hound/actions/workflows/mystery.yml"},
	}
}

// sampleDispatchPickerWorkflows seeds the badged dispatch chooser:
// two on duty, one asleep, one muzzled.
func sampleDispatchPickerWorkflows() []dispatch.Workflow {
	return []dispatch.Workflow{
		{Name: "CI", ID: "ci.yml", Ref: "main", State: model.WorkflowStateActive},
		{Name: "Release", ID: "release.yml", Ref: "main", State: model.WorkflowStateActive},
		{Name: "Nightly Sweep", ID: "nightly.yml", Ref: "main", State: model.WorkflowStateDisabledInactivity},
		{Name: "Stale Patrol", ID: "stale.yml", Ref: "main", State: model.WorkflowStateDisabledManually},
	}
}

func sampleDispatchModel() dispatch.Model {
	return dispatch.NewModel(dispatch.Workflow{
		Name: "Release",
		ID:   "release.yml",
		Ref:  "main",
		Inputs: []dispatch.Input{
			{Name: "version", Required: true, Type: dispatch.InputText},
			{Name: "prerelease", Type: dispatch.InputBool, Options: []string{"false", "true"}},
			{Name: "channel", Type: dispatch.InputSelect, Options: []string{"stable", "beta", "nightly"}},
		},
	})
}
