package github

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/indrasvat/gh-hound/internal/usecase"
)

// Rate-limit accounting is shared by every API call on the client,
// including the first hop of a job-log redirect. GitHub recommends one
// request at a time. Signed downloads use the same connection pool without
// consuming the API rate budget.
type apiTransport struct {
	base      http.RoundTripper
	host      string
	slot      chan struct{}
	download  chan struct{}
	blocked   time.Time
	secondary int
}

func withAPIRateLimit(client *http.Client, baseURL string) *http.Client {
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" {
		return client
	}
	copyClient := *client
	base := copyClient.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	copyClient.Transport = &apiTransport{
		base: base, host: u.Host, slot: make(chan struct{}, 1), download: make(chan struct{}, 4),
	}
	return &copyClient
}

func (t *apiTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	api := strings.EqualFold(req.URL.Host, t.host)
	slot := t.download
	if api {
		slot = t.slot
	}
	select {
	case slot <- struct{}{}:
	case <-req.Context().Done():
		return nil, req.Context().Err()
	}
	if !api {
		resp, err := t.base.RoundTrip(req)
		if err != nil {
			<-slot
		} else {
			// A download occupies its slot until the caller consumes and
			// closes the body, not just until the headers arrive.
			resp.Body = &releaseBody{ReadCloser: resp.Body, release: func() { <-slot }}
		}
		return resp, err
	}
	defer func() { <-slot }()
	if wait := time.Until(t.blocked); wait > 0 {
		return nil, usecase.APIError{
			Kind: usecase.APIErrorRateLimit, Method: req.Method, Resource: req.URL.Path,
			Message: "GitHub rate limit reached", RetryAfter: wait, ResetAt: t.blocked,
		}
	}
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	t.observe(resp)
	return resp, nil
}

func (t *apiTransport) observe(resp *http.Response) {
	retry, reset := parseRateLimitHeaders(resp.Header)
	if resp.Header.Get("X-RateLimit-Remaining") == "0" {
		if reset.IsZero() && retry <= 0 {
			retry = time.Minute
		}
		t.blocked = later(reset, time.Now().Add(retry))
		return
	}
	secondary := resp.StatusCode == http.StatusTooManyRequests ||
		resp.StatusCode == http.StatusForbidden && (retry > 0 || secondaryLimitInBody(resp))
	if secondary {
		t.secondary++
		if retry <= 0 {
			retry = time.Minute << min(t.secondary-1, 5)
		}
		t.blocked = time.Now().Add(retry)
	} else if resp.StatusCode < 400 {
		t.secondary = 0
	}
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func secondaryLimitInBody(resp *http.Response) bool {
	prefix, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(prefix), resp.Body), resp.Body}
	return secondaryLimitMessage(decodeErrorMessage(prefix))
}

func secondaryLimitMessage(message string) bool {
	lower := strings.ToLower(message)
	return strings.Contains(lower, "secondary rate limit") || strings.Contains(lower, "abuse detection")
}

type releaseBody struct {
	io.ReadCloser
	release func()
	once    sync.Once
}

func (b *releaseBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(b.release)
	return err
}
