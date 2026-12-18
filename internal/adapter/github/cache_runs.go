package github

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/indrasvat/gh-hound/internal/model"
	"github.com/indrasvat/gh-hound/internal/usecase"
)

type diskMode uint8

const (
	diskNone diskMode = iota
	diskRevalidate
	diskImmutable
)

func revalidateResponse() diskMode { return diskRevalidate }

type requestCacheScopeKey struct{}

// RequestCacheScope returns the credential fingerprint used to select
// a request's cached validators.
func RequestCacheScope(ctx context.Context) string {
	scope, _ := ctx.Value(requestCacheScopeKey{}).(string)
	return scope
}

func (c *Client) currentCacheScope() string {
	if c.cacheScope == nil {
		return ""
	}
	return c.cacheScope()
}

func cacheKey(scope, requestURL string) string {
	return scope + "\x00" + requestURL
}

func immutableWhen(done bool) diskMode {
	if done {
		return diskImmutable
	}
	return diskNone
}

func attemptResource(repo string, runID int64, attempt int) string {
	return resourcePath(repo, fmt.Sprintf("actions/runs/%d/attempts/%d", runID, attempt))
}

func runResource(repo string, runID int64) string {
	return resourcePath(repo, "actions/runs/"+strconv.FormatInt(runID, 10))
}

func (c *Client) observeRun(repo string, run model.Run) {
	if run.Status == model.StatusCompleted {
		c.finishedAttempts.Store(attemptResource(repo, run.ID, max(1, run.RunAttempt)), true)
	}
}

func (c *Client) observeLatestRun(repo string, run model.Run) {
	c.observeRun(repo, run)
	resource := runResource(repo, run.ID)
	if run.Status == model.StatusCompleted {
		c.finishedLatest.Store(resource, max(1, run.RunAttempt))
	} else {
		c.finishedLatest.Delete(resource)
	}
}

func (c *Client) observeRuns(repo string, decoded []runDTO) ([]model.Run, error) {
	runs, err := mapRuns(decoded)
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		c.observeLatestRun(repo, run)
	}
	return runs, nil
}

func (c *Client) observeJobs(repo string, jobs []model.Job) {
	for _, job := range jobs {
		if job.Status == model.StatusCompleted {
			c.finishedJobs.Store(resourcePath(repo, "actions/jobs/"+strconv.FormatInt(job.ID, 10)), true)
		}
	}
}

// CachedRuns returns the last successful copy of exactly this listing.
// The caller can paint it while normal ListRuns revalidates in the background.
func (c *Client) CachedRuns(ctx context.Context, filter usecase.RunFilter) ([]model.Run, bool) {
	start := time.Now()
	resource := resourcePath(filter.Repo, "actions/runs")
	entry, ok := c.disk.load(cacheKey(c.currentCacheScope(), c.requestURL(resource, runQuery(filter))))
	if !ok {
		return nil, false
	}
	var decoded runsResponse
	if json.Unmarshal(entry.body, &decoded) != nil {
		return nil, false
	}
	runs, err := c.observeRuns(filter.Repo, decoded.WorkflowRuns)
	if err != nil {
		return nil, false
	}
	c.traceDiskHit(ctx, resource, start)
	return runs, true
}
