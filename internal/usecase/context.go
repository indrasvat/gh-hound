package usecase

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/indrasvat/gh-hound/internal/config"
	"github.com/indrasvat/gh-hound/internal/model"
)

type LaunchScope string

const (
	LaunchScopeBranch LaunchScope = "branch"
	LaunchScopeRepo   LaunchScope = "repo"
)

type LaunchRoute string

const (
	LaunchRouteHome     LaunchRoute = "home"
	LaunchRouteRuns     LaunchRoute = "runs"
	LaunchRouteWatch    LaunchRoute = "watch"
	LaunchRouteDispatch LaunchRoute = "dispatch"
)

type LaunchState string

const (
	LaunchStateRuns     LaunchState = "runs"
	LaunchStateAllGreen LaunchState = "all_green"
	LaunchStateEmpty    LaunchState = "empty"
	LaunchStateError    LaunchState = "error"
	LaunchStateWatch    LaunchState = "watch"
	LaunchStateDispatch LaunchState = "dispatch"
)

type LaunchRequest struct {
	Repo         string
	Branch       string
	All          bool
	Route        LaunchRoute
	PerPage      int
	PreferCached bool
	// Actor is a validated actor filter (a login or MeActor) from
	// --actor / HOUND_ACTOR; every launch listing honours it.
	Actor string
}

type RepositoryContext struct {
	Repo     string
	Branch   string
	HeadSHA  string
	Actor    string
	Detached bool
}

type RepositoryContextProvider interface {
	Current(context.Context) (RepositoryContext, error)
}

type ErrRepositoryContext struct {
	Reason string
}

func (e ErrRepositoryContext) Error() string {
	if e.Reason == "" {
		return "repository context could not be resolved"
	}
	return e.Reason
}

type LaunchContext struct {
	Repo    string
	Branch  string
	HeadSHA string
	Actor   string
	Scope   LaunchScope
	State   LaunchState
	Notice  string
	// NoticeScope is the scope a notice describes ("showing all branches"
	// is about repo scope); empty is branch scope.
	NoticeScope  LaunchScope
	ErrorKind    APIErrorKind
	ErrorMessage string
	PerPage      int
	Page         int
	HasMore      bool
	Cached       bool
	Runs         []model.Run
	BranchRuns   []model.Run
	RepoRuns     []model.Run
	Workflows    []model.Workflow
	// Query is the runs filter the launch applied (actor:<value>), and
	// Viewer the authenticated login when it resolved @me.
	Query  string
	Viewer string
	// QueryError explains why Query has no rows (an unresolved @me);
	// the runs list shows it instead of anyone's runs.
	QueryError string
}

type LaunchService struct {
	Config     config.Config
	GitHub     GitHub
	Repository RepositoryContextProvider
}

func (s LaunchService) Resolve(ctx context.Context, request LaunchRequest) LaunchContext {
	cfg := s.Config
	if cfg.PerPage == 0 {
		cfg = config.Default()
	}

	repoCtx, repoErr := s.currentRepository(ctx)
	if repoErr != nil && request.Repo == "" {
		return LaunchContext{
			State:        LaunchStateError,
			ErrorMessage: fmt.Sprintf("%s; suggest gh hound -R owner/repo", repoErr),
		}
	}

	perPage := request.PerPage
	if perPage == 0 {
		perPage = cfg.PerPage
	}

	// Local checkout context (branch, head sha) only applies when the
	// target IS the local repo: a foreign -R target must not inherit a
	// branch that likely does not exist there (issue #15).
	sameRepo := request.Repo == "" || strings.EqualFold(strings.TrimSpace(request.Repo), strings.TrimSpace(repoCtx.Repo))
	branch := strings.TrimSpace(request.Branch)
	headSHA := ""
	if sameRepo {
		branch = first(request.Branch, repoCtx.Branch)
		headSHA = repoCtx.HeadSHA
	}
	result := LaunchContext{
		Repo:    first(request.Repo, repoCtx.Repo),
		Branch:  branch,
		HeadSHA: headSHA,
		Actor:   repoCtx.Actor,
		Scope:   LaunchScopeBranch,
		PerPage: perPage,
		Page:    1,
	}
	if result.Repo == "" {
		return LaunchContext{
			State:        LaunchStateError,
			ErrorMessage: "repository context could not be resolved; suggest gh hound -R owner/repo",
		}
	}

	if request.Route == LaunchRouteDispatch {
		result.Scope = LaunchScopeRepo
		result.State = LaunchStateDispatch
		return result
	}

	if request.All || cfg.DefaultScope == config.ScopeRepo || result.Branch == "" {
		result.Scope = LaunchScopeRepo
	}
	if sameRepo && repoCtx.Detached && result.Branch == "" {
		result.Scope = LaunchScopeRepo
		result.Notice = "detached HEAD — showing all branches"
		result.NoticeScope = LaunchScopeRepo
	}

	actor := ""
	if request.Actor != "" {
		result.Query = "actor:" + request.Actor
		login, err := ResolveActor(ctx, s.GitHub, request.Actor)
		if err != nil {
			// Open on the runs list with the reason, where actor:<login>
			// can still be typed — never on anyone's runs.
			result.State = LaunchStateRuns
			result.QueryError = err.Error()
			return result
		}
		actor = login
		if request.Actor == MeActor {
			result.Viewer = login
		}
	}

	filter := RunFilter{Repo: result.Repo, PerPage: perPage, Page: result.Page, Actor: actor}
	if result.Scope == LaunchScopeBranch {
		filter.Branch = result.Branch
	}
	var runs []model.Run
	var err error
	cache, hasCache := s.GitHub.(CachedRunLister)
	if request.PreferCached && hasCache && request.Route != LaunchRouteWatch && !cfg.AutoWatch {
		runs, result.Cached = cache.CachedRuns(ctx, filter)
		result.Cached = result.Cached && len(KeepActorRuns(runs, actor)) > 0
	}
	if !result.Cached {
		runs, err = s.GitHub.ListRuns(ctx, filter)
	}
	if err != nil {
		result.State = LaunchStateError
		result.ErrorMessage = launchErrorMessage(err)
		return result
	}
	full := len(runs) >= perPage
	runs = KeepActorRuns(runs, actor)
	if result.Scope == LaunchScopeBranch {
		result.BranchRuns = runs
	}

	// A full page narrowed to nothing is not an empty branch: the
	// actor's runs may be on the next page.
	if len(runs) == 0 && !full && result.Scope == LaunchScopeBranch {
		result.Scope = LaunchScopeRepo
		result.NoticeScope = LaunchScopeRepo
		if diagnostic, ok := EmptyBranchRunDiagnostic(result.Repo, result.Branch, request.Actor); ok {
			// Without its advice to try repo-wide discovery: this list
			// already is.
			message, _, _ := strings.Cut(diagnostic.Message, "; try ")
			result.Notice = strings.TrimSuffix(message, ".") + ". Showing all branches now."
		} else {
			result.Notice = fmt.Sprintf("no runs on %s — showing all branches", result.Branch)
		}
		runs, err = s.GitHub.ListRuns(ctx, RunFilter{Repo: result.Repo, PerPage: perPage, Page: result.Page, Actor: actor})
		if err != nil {
			result.State = LaunchStateError
			result.ErrorMessage = launchErrorMessage(err)
			return result
		}
		full = len(runs) >= perPage
		runs = KeepActorRuns(runs, actor)
		result.RepoRuns = runs
	} else if result.Scope == LaunchScopeBranch {
		if result.Cached {
			repoFilter := RunFilter{Repo: result.Repo, PerPage: perPage, Page: result.Page, Actor: actor}
			repoRows, _ := cache.CachedRuns(ctx, repoFilter)
			result.RepoRuns = KeepActorRuns(repoRows, actor)
		} else {
			result.RepoRuns = s.sniffRepoRuns(ctx, result.Repo, perPage, actor)
		}
		if notice := repoActivityNotice(result.Branch, runs, result.RepoRuns); notice != "" {
			result.Notice = notice
		}
	} else {
		result.RepoRuns = runs
	}

	result.Runs = runs
	// More pages exist when GitHub filled this one, whatever the actor
	// narrowing kept.
	result.HasMore = perPage > 0 && full
	if result.Scope == LaunchScopeBranch && len(result.BranchRuns) == 0 {
		result.BranchRuns = runs
	}
	if len(runs) == 0 && actor != "" {
		// A filtered empty result says nothing about the repo's other
		// runs: stay on the runs list, where the filter can be cleared.
		result.State = LaunchStateRuns
		return result
	}
	if len(runs) == 0 {
		workflows, err := s.GitHub.ListWorkflows(ctx, result.Repo)
		if err != nil {
			result.State = LaunchStateError
			result.ErrorMessage = launchErrorMessage(err)
			return result
		}
		result.Workflows = workflows
		result.State = LaunchStateEmpty
		if len(workflows) == 0 {
			result.Notice = fmt.Sprintf("Actions is not configured for %s", result.Repo)
		} else if result.Notice == "" {
			result.Notice = fmt.Sprintf("no workflow runs yet for %s", result.Repo)
		}
		// The "why are there no runs" answer rides the workflows fetch
		// this path already made — zero extra API calls.
		if disabled := disabledWorkflowsNotice(workflows); disabled != "" {
			result.Notice = result.Notice + " · " + disabled
		}
		return result
	}

	// A branch whose newest run holds at a deployment gate surfaces the
	// gate immediately: the hound waits at the door.
	if result.Scope == LaunchScopeBranch && len(runs) > 0 && runs[0].Status == model.StatusWaiting {
		result.Notice = "deploy gate ahead — newest run is waiting on review · A review"
	}

	if (request.Route == LaunchRouteWatch || cfg.AutoWatch) && hasInProgress(runs) {
		result.State = LaunchStateWatch
		return result
	}
	if allGreen(runs) {
		result.State = LaunchStateAllGreen
		return result
	}
	result.State = LaunchStateRuns
	return result
}

// disabledWorkflowsNotice names the workflows that stopped working on
// purpose-shaped states: asleep (disabled_inactivity — the 60-quiet-
// days cron mystery) and muzzled (disabled_manually). Fork-disabled
// and deleted workflows are not actionable from here and stay out of
// the count.
func disabledWorkflowsNotice(workflows []model.Workflow) string {
	var asleep, muzzled []string
	for _, workflow := range workflows {
		switch workflow.State {
		case model.WorkflowStateDisabledInactivity:
			asleep = append(asleep, workflow.Name)
		case model.WorkflowStateDisabledManually:
			muzzled = append(muzzled, workflow.Name)
		}
	}
	total := len(asleep) + len(muzzled)
	if total == 0 {
		return ""
	}
	// Name up to three offenders so the empty screen answers "which
	// one?", not just "how many?"; the rest fold into a count.
	named := append(append([]string{}, asleep...), muzzled...)
	if len(named) > 3 {
		named = append(named[:3], fmt.Sprintf("+%d more", total-3))
	}
	var desc string
	switch {
	case len(muzzled) == 0:
		desc = fmt.Sprintf("asleep: %s", strings.Join(named, ", "))
	case len(asleep) == 0:
		desc = fmt.Sprintf("muzzled: %s", strings.Join(named, ", "))
	default:
		desc = fmt.Sprintf("off duty (%d asleep, %d muzzled): %s", len(asleep), len(muzzled), strings.Join(named, ", "))
	}
	return desc + " — :workflows holds the leash"
}

func launchErrorMessage(err error) string {
	resilience := ResilienceFor(err, ErrorContext{})
	if resilience.Title == "" {
		return err.Error()
	}
	if resilience.Message == "" {
		return resilience.Title
	}
	return resilience.Title + ": " + resilience.Message
}

func (s LaunchService) sniffRepoRuns(ctx context.Context, repo string, perPage int, actor string) []model.Run {
	runs, err := s.GitHub.ListRuns(ctx, RunFilter{Repo: repo, PerPage: perPage, Page: 1, Actor: actor})
	if err != nil {
		return nil
	}
	return KeepActorRuns(runs, actor)
}

func (s LaunchService) currentRepository(ctx context.Context) (RepositoryContext, error) {
	if s.Repository == nil {
		return RepositoryContext{}, ErrRepositoryContext{Reason: "repository detector is not configured"}
	}
	repoCtx, err := s.Repository.Current(ctx)
	if err != nil {
		var repoErr ErrRepositoryContext
		if errors.As(err, &repoErr) {
			return RepositoryContext{}, repoErr
		}
		return RepositoryContext{}, ErrRepositoryContext{Reason: err.Error()}
	}
	return repoCtx, nil
}

func allGreen(runs []model.Run) bool {
	for _, run := range runs {
		if run.Status != model.StatusCompleted {
			return false
		}
		switch run.Conclusion {
		case model.ConclusionSuccess, model.ConclusionSkipped, model.ConclusionNeutral:
		default:
			return false
		}
	}
	return len(runs) > 0
}

func hasInProgress(runs []model.Run) bool {
	for _, run := range runs {
		if run.Status == model.StatusInProgress || run.Status == model.StatusQueued || run.Status == model.StatusWaiting || run.Status == model.StatusPending || run.Status == model.StatusRequested {
			return true
		}
	}
	return false
}

func repoActivityNotice(branch string, branchRuns []model.Run, repoRuns []model.Run) string {
	if len(repoRuns) == 0 {
		return ""
	}
	repoSummary := summarize(repoRuns)
	if repoSummary.Failing == 0 && repoSummary.Running == 0 {
		return ""
	}
	branchSummary := summarize(branchRuns)
	if branchSummary.Failing > 0 || branchSummary.Running > 0 {
		return ""
	}
	parts := []string{}
	if repoSummary.Failing > 0 {
		parts = append(parts, fmt.Sprintf("%d failing", repoSummary.Failing))
	}
	if repoSummary.Running > 0 {
		parts = append(parts, fmt.Sprintf("%d running", repoSummary.Running))
	}
	branches := activeBranches(branch, repoRuns)
	if branches == "" {
		return "repo activity: " + strings.Join(parts, ", ") + " across all branches · s scope"
	}
	return "repo activity: " + strings.Join(parts, ", ") + " across " + branches + " · s scope"
}

type runSummary struct {
	Failing int
	Running int
}

func summarize(runs []model.Run) runSummary {
	var summary runSummary
	for _, run := range runs {
		if run.Status == model.StatusInProgress || run.Status == model.StatusQueued || run.Status == model.StatusWaiting || run.Status == model.StatusPending || run.Status == model.StatusRequested {
			summary.Running++
			continue
		}
		if run.Conclusion.Failing() {
			summary.Failing++
		}
	}
	return summary
}

func activeBranches(current string, runs []model.Run) string {
	seen := map[string]bool{}
	branches := []string{}
	for _, run := range runs {
		if run.HeadBranch == "" || run.HeadBranch == current || seen[run.HeadBranch] {
			continue
		}
		if !isAttentionRun(run) {
			continue
		}
		seen[run.HeadBranch] = true
		branches = append(branches, run.HeadBranch)
		if len(branches) == 2 {
			break
		}
	}
	return strings.Join(branches, ", ")
}

func isAttentionRun(run model.Run) bool {
	if run.Status == model.StatusInProgress || run.Status == model.StatusQueued || run.Status == model.StatusWaiting || run.Status == model.StatusPending || run.Status == model.StatusRequested {
		return true
	}
	return run.Conclusion.Failing()
}

func first(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
