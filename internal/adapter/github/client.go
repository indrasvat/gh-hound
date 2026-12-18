package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/indrasvat/gh-hound/internal/model"
	"github.com/indrasvat/gh-hound/internal/usecase"
)

const APIVersion = "2026-03-10"

type Client struct {
	baseURL          string
	http             *http.Client
	cache            *Cache
	queue            *Queue
	disk             diskCache
	cacheScope       func() string
	finishedAttempts sync.Map
	finishedJobs     sync.Map
	trace            traceOptions
	metaMu           sync.RWMutex
	meta             map[string]usecase.RequestMeta
	logMu            sync.RWMutex
	logMeta          map[int64]usecase.LogRefetchNotice
}

func NewClient(baseURL string, httpClient *http.Client) *Client {
	return NewClientWithOptions(baseURL, httpClient, ClientOptions{})
}

type ClientOptions struct {
	TraceHTTP     bool
	Logger        *slog.Logger
	CacheDir      string
	CacheScope    func() string
	CacheMaxBytes int64
}

type traceOptions struct {
	enabled bool
	logger  *slog.Logger
}

func NewClientWithOptions(baseURL string, httpClient *http.Client, options ClientOptions) *Client {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Client{
		baseURL:    strings.TrimRight(baseURL, "/"),
		http:       withAPIRateLimit(httpClient, baseURL),
		cache:      NewCache(),
		queue:      NewQueue(),
		disk:       newDiskCache(options.CacheDir, APIVersion, options.CacheMaxBytes),
		cacheScope: options.CacheScope,
		trace:      traceOptions{enabled: options.TraceHTTP, logger: logger},
		meta:       map[string]usecase.RequestMeta{},
		logMeta:    map[int64]usecase.LogRefetchNotice{},
	}
}

func (c *Client) ListRuns(ctx context.Context, filter usecase.RunFilter) ([]model.Run, error) {
	resource := resourcePath(filter.Repo, "actions/runs")
	var decoded runsResponse
	if err := c.getDiskJSON(ctx, resource, runQuery(filter), &decoded, revalidateResponse); err != nil {
		return nil, err
	}
	return c.observeRuns(filter.Repo, decoded.WorkflowRuns)
}

func runQuery(filter usecase.RunFilter) url.Values {
	values := url.Values{}
	if filter.Branch != "" {
		values.Set("branch", filter.Branch)
	}
	if filter.Status != "" {
		values.Set("status", filter.Status)
	}
	if filter.Event != "" {
		values.Set("event", filter.Event)
	}
	if filter.Actor != "" {
		values.Set("actor", filter.Actor)
	}
	if filter.HeadSHA != "" {
		values.Set("head_sha", filter.HeadSHA)
	}
	if filter.PerPage > 0 {
		values.Set("per_page", strconv.Itoa(filter.PerPage))
	}
	if filter.Page > 0 {
		values.Set("page", strconv.Itoa(filter.Page))
	}
	if created := createdQualifier(filter); created != "" {
		values.Set("created", created)
	}

	return values
}

// createdQualifier renders the runs-list `created` search qualifier:
// `>=t` fences discovery freshness, `<=t` anchors paginated walks,
// both bound a range. Live-verified 2026-06-11 on /actions/runs and
// the workflow-scoped runs endpoint.
func createdQualifier(filter usecase.RunFilter) string {
	after, before := filter.CreatedAfter, filter.CreatedBefore
	switch {
	case !after.IsZero() && !before.IsZero():
		return after.UTC().Format(time.RFC3339) + ".." + before.UTC().Format(time.RFC3339)
	case !after.IsZero():
		return ">=" + after.UTC().Format(time.RFC3339)
	case !before.IsZero():
		return "<=" + before.UTC().Format(time.RFC3339)
	default:
		return ""
	}
}

func (c *Client) GetRun(ctx context.Context, repo string, runID int64) (model.Run, error) {
	var dto runDTO
	if err := c.getDiskJSON(ctx, resourcePath(repo, "actions/runs/"+strconv.FormatInt(runID, 10)), nil, &dto, revalidateResponse); err != nil {
		return model.Run{}, err
	}
	run, err := mapRun(dto)
	if err != nil {
		return model.Run{}, err
	}
	c.observeRun(repo, run)
	return run, nil
}

func (c *Client) ListJobs(ctx context.Context, repo string, runID int64) ([]model.Job, error) {
	resource := runResource(repo, runID) + "/jobs"
	return c.listJobsPaginated(ctx, repo, resource, url.Values{"filter": []string{"latest"}}, nil)
}

func (c *Client) GetJob(ctx context.Context, repo string, jobID int64) (model.Job, error) {
	var dto jobDTO
	resource := resourcePath(repo, "actions/jobs/"+strconv.FormatInt(jobID, 10))
	if err := c.getDiskJSON(ctx, resource, nil, &dto, func() diskMode {
		return immutableWhen(dto.Status == model.StatusCompleted)
	}); err != nil {
		return model.Job{}, err
	}
	job, err := mapJob(dto)
	if err != nil {
		return model.Job{}, err
	}
	c.observeJobs(repo, []model.Job{job})
	return job, nil
}

func (c *Client) ListWorkflows(ctx context.Context, repo string) ([]model.Workflow, error) {
	var decoded workflowsResponse
	if err := c.getJSON(ctx, resourcePath(repo, "actions/workflows"), nil, &decoded); err != nil {
		return nil, err
	}
	workflows := make([]model.Workflow, 0, len(decoded.Workflows))
	for _, workflow := range decoded.Workflows {
		workflows = append(workflows, model.Workflow{
			ID:      workflow.ID,
			Name:    workflow.Name,
			Path:    workflow.Path,
			State:   workflow.State,
			HTMLURL: workflow.HTMLURL,
		})
	}
	return workflows, nil
}

func (c *Client) FetchWorkflowFile(ctx context.Context, repo, workflowPath string) (string, error) {
	workflowPath = strings.TrimSpace(workflowPath)
	if workflowPath == "" {
		return "", fmt.Errorf("workflow path is required")
	}
	body, err := c.getRaw(ctx, resourcePath(repo, "contents/"+workflowPath), nil)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// GitHub caps a check run at 50 annotations per update request but keeps
// adding across updates; ten pages of 100 is far past any real job.
const (
	annotationsPerPage = 100
	maxAnnotationPages = 10
)

func (c *Client) ListAnnotations(ctx context.Context, repo string, job model.Job) ([]model.Annotation, error) {
	checkID := strconv.FormatInt(job.ID, 10)
	if job.CheckRunURL != "" {
		parts := strings.Split(strings.TrimRight(job.CheckRunURL, "/"), "/")
		checkID = parts[len(parts)-1]
	}
	// Every page: a runner's own diagnostic can follow a page of lint
	// warnings, and a verdict read from page one alone would miss it.
	var decoded []annotationDTO
	for page := 1; ; page++ {
		var batch []annotationDTO
		query := url.Values{"per_page": {strconv.Itoa(annotationsPerPage)}, "page": {strconv.Itoa(page)}}
		resource := resourcePath(repo, "check-runs/"+checkID+"/annotations")
		var policy func() diskMode
		if job.Status == model.StatusCompleted {
			policy = func() diskMode { return diskImmutable }
		}
		if err := c.getDiskJSON(ctx, resource, query, &batch, policy); err != nil {
			return nil, err
		}
		if page > maxAnnotationPages && len(batch) > 0 {
			return nil, fmt.Errorf("check run %s has more than %d annotations", checkID, maxAnnotationPages*annotationsPerPage)
		}
		decoded = append(decoded, batch...)
		if len(batch) < annotationsPerPage {
			break
		}
	}
	annotations := make([]model.Annotation, 0, len(decoded))
	for _, annotation := range decoded {
		annotations = append(annotations, model.Annotation{
			Path:      annotation.Path,
			StartLine: annotation.StartLine,
			EndLine:   annotation.EndLine,
			Level:     annotation.Level,
			Message:   annotation.Message,
			Title:     annotation.Title,
		})
	}
	return annotations, nil
}

func (c *Client) getRaw(ctx context.Context, resource string, query url.Values) ([]byte, error) {
	var body []byte
	err := c.queue.Do(ctx, func(ctx context.Context) error {
		start := time.Now()
		reqURL := c.baseURL + resource
		if len(query) > 0 {
			reqURL += "?" + query.Encode()
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/vnd.github.raw")
		req.Header.Set("X-GitHub-Api-Version", APIVersion)
		resp, err := c.http.Do(req)
		if err != nil {
			c.traceHTTP(ctx, traceRecord{Method: req.Method, Resource: resource, Duration: time.Since(start), Err: err.Error()})
			return usecase.APIError{Kind: usecase.APIErrorNetwork, Method: req.Method, Resource: resource, Message: err.Error()}
		}
		defer func() {
			_ = resp.Body.Close()
		}()
		c.traceHTTP(ctx, traceRecord{Method: req.Method, Resource: resource, Status: resp.StatusCode, Duration: time.Since(start), RateRemaining: resp.Header.Get("X-RateLimit-Remaining"), RateLimit: resp.Header.Get("X-RateLimit-Limit")})
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			limited, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
			return mapReadHTTPError(req.Method, resource, resp.StatusCode, resp.Header, bytes.TrimSpace(limited))
		}
		body, err = io.ReadAll(resp.Body)
		return err
	})
	if err != nil {
		return nil, err
	}
	return body, nil
}

func (c *Client) getJSON(ctx context.Context, resource string, query url.Values, out any) error {
	return c.getJSONWithResponse(ctx, resource, query, out, nil)
}

func (c *Client) getJSONWithResponse(ctx context.Context, resource string, query url.Values, out any, inspect func(*http.Response)) error {
	return c.getJSONCached(ctx, resource, query, out, inspect, nil)
}

func (c *Client) getDiskJSON(ctx context.Context, resource string, query url.Values, out any, policy func() diskMode) error {
	return c.getJSONCached(ctx, resource, query, out, nil, policy)
}

func (c *Client) getJSONCached(ctx context.Context, resource string, query url.Values, out any, inspect func(*http.Response), policy func() diskMode) error {
	return c.queue.Do(ctx, func(ctx context.Context) error {
		start := time.Now()
		reqURL := c.requestURL(resource, query)
		scope := c.currentCacheScope()
		key := cacheKey(scope, reqURL)
		cached, ok := c.cache.load(key)
		fromDisk := false
		if !ok && policy != nil {
			cached, ok = c.disk.load(key)
			fromDisk = ok
		}
		decode := func(entry cacheEntry) error {
			if err := decodeResponse(entry.body, out); err != nil {
				return fmt.Errorf("decode github response %s: %w", resource, err)
			}
			return nil
		}
		if ok && (bytes.Equal(bytes.TrimSpace(cached.body), []byte("null")) || decode(cached) != nil) {
			c.cache.remove(key)
			if policy != nil {
				c.disk.remove(key)
			}
			cached, ok, fromDisk = cacheEntry{}, false, false
		}
		if ok && cached.immutable {
			kind := "memory"
			if fromDisk {
				kind = "disk"
			}
			c.traceCacheHit(ctx, resource, start, kind)
			return nil
		}
		reqContext := context.WithValue(ctx, requestCacheScopeKey{}, scope)
		req, err := http.NewRequestWithContext(reqContext, http.MethodGet, reqURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", APIVersion)
		if cached.etag != "" {
			req.Header.Set("If-None-Match", cached.etag)
		}
		if cached.lastModified != "" {
			req.Header.Set("If-Modified-Since", cached.lastModified)
		}
		trace := traceRecord{
			Method: req.Method, Resource: resource,
			IfNoneMatch: cached.etag, IfModifiedSince: cached.lastModified,
		}
		resp, err := c.http.Do(req)
		trace.Duration = time.Since(start)
		if err != nil {
			if limit, ok := errors.AsType[usecase.APIError](err); ok {
				return limit
			}
			trace.Err = err.Error()
			c.traceHTTP(ctx, trace)
			return usecase.APIError{Kind: usecase.APIErrorNetwork, Method: req.Method, Resource: resource, Message: err.Error()}
		}
		defer func() {
			_ = resp.Body.Close()
		}()
		trace.Status = resp.StatusCode
		trace.ETag = resp.Header.Get("ETag")
		trace.LastModified = resp.Header.Get("Last-Modified")
		trace.RateRemaining = resp.Header.Get("X-RateLimit-Remaining")
		trace.RateLimit = resp.Header.Get("X-RateLimit-Limit")
		trace.RateUsed = resp.Header.Get("X-RateLimit-Used")
		trace.RateReset = resp.Header.Get("X-RateLimit-Reset")
		trace.Cache = "miss"
		defer func() {
			trace.Duration = time.Since(start)
			c.traceHTTP(ctx, trace)
		}()
		if resp.StatusCode == http.StatusNotModified && resp.Header.Get("Link") == "" && cached.link != "" {
			resp.Header.Set("Link", cached.link)
		}
		if inspect != nil {
			inspect(resp)
		}
		sameScope := c.currentCacheScope() == scope
		if resp.StatusCode == http.StatusNotModified {
			if !ok || !sameScope {
				return fmt.Errorf("not modified without cached body for %s", resource)
			}
			trace.Cache = "hit"
			if fromDisk {
				trace.Cache = "disk"
			}
			if policy != nil && policy() == diskImmutable {
				cached.immutable = true
				c.disk.store(key, cached)
			}
			c.cache.store(key, cached)
			return nil
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			limited, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
			return mapReadHTTPError(req.Method, resource, resp.StatusCode, resp.Header, bytes.TrimSpace(limited))
		}
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return err
		}
		entry := cacheEntry{
			etag: trace.ETag, lastModified: trace.LastModified, link: resp.Header.Get("Link"), body: body,
		}
		if err := decode(entry); err != nil {
			return err
		}
		if !sameScope {
			// The transport may have retried a 401 with a newly resolved
			// credential. Its response cannot populate the earlier scope.
			return nil
		}
		if policy != nil {
			mode := policy()
			entry.immutable = mode == diskImmutable
			if mode != diskNone {
				c.disk.store(key, entry)
			}
		}
		c.cache.store(key, entry)
		return nil
	})
}

// A cached body may have been decoded before a conditional request. A
// replacement 200 must replace the whole value, including omitted fields.
func decodeResponse(body []byte, out any) error {
	value := reflect.ValueOf(out)
	if value.Kind() != reflect.Pointer || value.IsNil() {
		return json.Unmarshal(body, out)
	}
	fresh := reflect.New(value.Type().Elem())
	if err := json.Unmarshal(body, fresh.Interface()); err != nil {
		return err
	}
	value.Elem().Set(fresh.Elem())
	return nil
}

func (c *Client) requestURL(resource string, query url.Values) string {
	if len(query) == 0 {
		return c.baseURL + resource
	}
	return c.baseURL + resource + "?" + query.Encode()
}

func (c *Client) traceDiskHit(ctx context.Context, resource string, start time.Time) {
	c.traceCacheHit(ctx, resource, start, "disk")
}

func (c *Client) traceCacheHit(ctx context.Context, resource string, start time.Time, kind string) {
	if c.trace.enabled {
		c.trace.logger.DebugContext(ctx, "github_cache", "method", http.MethodGet, "resource", resource,
			"duration_ms", time.Since(start).Milliseconds(), "cache", kind)
	}
}

type traceRecord struct {
	Method          string
	Resource        string
	Status          int
	Duration        time.Duration
	ETag            string
	IfNoneMatch     string
	LastModified    string
	IfModifiedSince string
	RateRemaining   string
	RateLimit       string
	RateUsed        string
	RateReset       string
	Cache           string
	Err             string
}

func (c *Client) traceHTTP(ctx context.Context, record traceRecord) {
	if record.Status != 0 && record.Resource != "" {
		c.storeRequestMeta(record)
	}
	if !c.trace.enabled || c.trace.logger == nil {
		return
	}
	attrs := []slog.Attr{
		slog.String("method", record.Method),
		slog.String("resource", record.Resource),
		slog.Int64("duration_ms", record.Duration.Milliseconds()),
	}
	if record.Status != 0 {
		attrs = append(attrs, slog.Int("status", record.Status))
	}
	if record.ETag != "" {
		attrs = append(attrs, slog.String("etag", record.ETag))
	}
	if record.IfNoneMatch != "" {
		attrs = append(attrs, slog.String("if_none_match", record.IfNoneMatch))
	}
	if record.LastModified != "" {
		attrs = append(attrs, slog.String("last_modified", record.LastModified))
	}
	if record.IfModifiedSince != "" {
		attrs = append(attrs, slog.String("if_modified_since", record.IfModifiedSince))
	}
	if record.RateRemaining != "" {
		attrs = append(attrs, slog.String("rate_remaining", record.RateRemaining))
	}
	if record.RateLimit != "" {
		attrs = append(attrs, slog.String("rate_limit", record.RateLimit))
	}
	if record.RateUsed != "" {
		attrs = append(attrs, slog.String("rate_used", record.RateUsed))
	}
	if record.RateReset != "" {
		attrs = append(attrs, slog.String("rate_reset", record.RateReset))
	}
	if record.Cache != "" {
		attrs = append(attrs, slog.String("cache", record.Cache))
	}
	if record.Err != "" {
		attrs = append(attrs, slog.String("error", record.Err))
	}
	c.trace.logger.LogAttrs(ctx, slog.LevelDebug, "github_http", attrs...)
}

func (c *Client) storeRequestMeta(record traceRecord) {
	c.metaMu.Lock()
	defer c.metaMu.Unlock()
	if c.meta == nil {
		c.meta = map[string]usecase.RequestMeta{}
	}
	c.meta[record.Resource] = usecase.RequestMeta{
		Resource:      record.Resource,
		Status:        record.Status,
		Cache:         record.Cache,
		RateRemaining: record.RateRemaining,
		RateLimit:     record.RateLimit,
	}
}

func (c *Client) LastRequestMeta(resource string) (usecase.RequestMeta, bool) {
	c.metaMu.RLock()
	defer c.metaMu.RUnlock()
	meta, ok := c.meta[resource]
	return meta, ok
}

func mapReadHTTPError(method, resource string, status int, header http.Header, payload []byte) error {
	kind := usecase.APIErrorUnknown
	switch status {
	case http.StatusUnauthorized:
		kind = usecase.APIErrorAuth
	case http.StatusForbidden:
		if header.Get("X-RateLimit-Remaining") == "0" || header.Get("Retry-After") != "" || secondaryLimitMessage(decodeErrorMessage(payload)) {
			kind = usecase.APIErrorRateLimit
		} else {
			kind = usecase.APIErrorPermission
		}
	case http.StatusNotFound, http.StatusGone:
		kind = usecase.APIErrorNotFound
	case http.StatusTooManyRequests:
		kind = usecase.APIErrorRateLimit
	}
	message := decodeErrorMessage(payload)
	if message == "" {
		message = fmt.Sprintf("github api returned status %d", status)
	}
	retryAfter, resetAt := parseRateLimitHeaders(header)
	return usecase.APIError{
		Kind:       kind,
		Method:     method,
		Resource:   resource,
		Status:     status,
		Message:    message,
		RetryAfter: retryAfter,
		ResetAt:    resetAt,
	}
}

func parseRateLimitHeaders(header http.Header) (time.Duration, time.Time) {
	var retryAfter time.Duration
	if raw := strings.TrimSpace(header.Get("Retry-After")); raw != "" {
		if seconds, err := strconv.ParseInt(raw, 10, 64); err == nil && seconds > 0 {
			retryAfter = time.Duration(seconds) * time.Second
		}
	}
	var resetAt time.Time
	if raw := strings.TrimSpace(header.Get("X-RateLimit-Reset")); raw != "" {
		if seconds, err := strconv.ParseInt(raw, 10, 64); err == nil && seconds > 0 {
			resetAt = time.Unix(seconds, 0).UTC()
		}
	}
	return retryAfter, resetAt
}

func decodeErrorMessage(payload []byte) string {
	trimmed := strings.TrimSpace(string(payload))
	if trimmed == "" {
		return ""
	}
	var decoded struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(payload, &decoded); err == nil && strings.TrimSpace(decoded.Message) != "" {
		return strings.TrimSpace(decoded.Message)
	}
	return trimmed
}

type Cache struct {
	mu      sync.RWMutex
	entries map[string]cacheEntry
}

type cacheEntry struct {
	etag         string
	lastModified string
	link         string
	body         []byte
	immutable    bool
}

func NewCache() *Cache {
	return &Cache{entries: map[string]cacheEntry{}}
}

func (c *Cache) load(key string) (cacheEntry, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.entries[key]
	return entry, ok
}

func (c *Cache) store(key string, entry cacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !entry.immutable && entry.etag == "" && entry.lastModified == "" {
		delete(c.entries, key)
		return
	}
	c.entries[key] = entry
}

func (c *Cache) remove(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, key)
}

type Queue struct {
	slot chan struct{}
}

func NewQueue() *Queue {
	return &Queue{slot: make(chan struct{}, 1)}
}

func (q *Queue) Do(ctx context.Context, fn func(context.Context) error) error {
	select {
	case q.slot <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-q.slot }()
	if err := ctx.Err(); err != nil {
		return err
	}
	return fn(ctx)
}

type Poller struct {
	Fast time.Duration
	Slow time.Duration
}

func (p Poller) Next(runs []model.Run, previous time.Duration) time.Duration {
	for _, run := range runs {
		if run.Status == model.StatusInProgress || run.Status == model.StatusQueued || run.Status == model.StatusPending || run.Status == model.StatusRequested || run.Status == model.StatusWaiting {
			return p.Fast
		}
	}
	if previous <= 0 {
		return p.Slow
	}
	next := previous * 2
	if next > p.Slow {
		return p.Slow
	}
	return next
}

func resourcePath(repo, suffix string) string {
	return path.Join("/repos", repo, suffix)
}
