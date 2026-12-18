package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/indrasvat/gh-hound/internal/adapter/github"
	"github.com/indrasvat/gh-hound/internal/usecase"
)

func TestTUIWithoutGitHubToken(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	replaceDefaultTransport(t, roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return nil, errors.New("unexpected GitHub request")
	}))
	var out strings.Builder
	err := runTUI(context.Background(), commandRuntime{
		Stdout: &out,
		Stdin:  strings.NewReader(""),
		Env:    emptyEnv,
		Repo:   &cliRepo{},
	}, buildInfo{}, cliOptions{})
	var outcome outcomeError
	if !errors.As(err, &outcome) || outcome.code != 2 {
		t.Fatalf("TUI exit=%v, want exit 2", err)
	}
	if !strings.Contains(out.String(), "no GitHub token: run gh auth login, or set GH_TOKEN") {
		t.Fatalf("TUI did not render login guidance:\n%s", out.String())
	}
	if strings.Contains(out.String(), "Repository needed") {
		t.Fatalf("TUI showed repository advice for missing credentials:\n%s", out.String())
	}
}

func TestGitHubTokenRefreshReplaysMutationBody(t *testing.T) {
	var mu sync.Mutex
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		auth := r.Header.Get("Authorization")
		requests = append(requests, r.Method+" "+auth+" "+strings.TrimSpace(string(body)))
		if auth == "Bearer T1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	routeGitHubToTestServer(t, server)
	reads := 0
	httpClient, err := authenticatedHTTPClient(emptyEnv, func() string {
		reads++
		return fmt.Sprintf("T%d", reads)
	})
	if err != nil {
		t.Fatal(err)
	}
	client := github.NewClient("https://api.github.com", httpClient)
	_, err = client.DispatchWorkflow(t.Context(), "owner/repo", "build.yml", usecase.DispatchRequest{Ref: "main"})
	mu.Lock()
	defer mu.Unlock()
	if err != nil || reads != 2 || len(requests) != 2 ||
		!strings.HasPrefix(requests[0], `POST Bearer T1 {"ref":"main"`) ||
		requests[1] != strings.Replace(requests[0], "Bearer T1", "Bearer T2", 1) {
		t.Fatalf("dispatch error=%v, token reads=%d, requests=%q, want two identical payloads with successive tokens", err, reads, requests)
	}
}

func TestGitHubTokenAfterUnauthorized(t *testing.T) {
	for _, tt := range []struct {
		name       string
		env        map[string]string
		accept     string
		reread     string
		wantTokens string
		wantReads  int
	}{
		{name: "refresh", accept: "Bearer T2", wantTokens: "Bearer T1,Bearer T2", wantReads: 2},
		{name: "second 401", wantTokens: "Bearer T1,Bearer T2", wantReads: 2},
		{name: "same rejected token", reread: "T1", wantTokens: "Bearer T1", wantReads: 2},
		{name: "refresh fails", reread: " ", wantTokens: "Bearer T1", wantReads: 2},
		{name: "env token", env: map[string]string{"GH_TOKEN": "env"}, wantTokens: "Bearer env"},
		{name: "GitHub env token", env: map[string]string{"GITHUB_TOKEN": "env"}, wantTokens: "Bearer env"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var mu sync.Mutex
			var headers []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				auth := r.Header.Get("Authorization")
				headers = append(headers, auth)
				if tt.accept == "" || auth != tt.accept {
					w.WriteHeader(http.StatusUnauthorized)
					_, _ = io.WriteString(w, `{"message":"Bad credentials"}`)
					return
				}
				_, _ = io.WriteString(w, `{"workflow_runs":[]}`)
			}))
			defer server.Close()
			routeGitHubToTestServer(t, server)

			reads := 0
			cmd := newRootCommandWithRuntime(commandRuntime{
				Env:  mapEnv(tt.env),
				Repo: &cliRepo{},
				GHToken: func() string {
					reads++
					if reads == 2 && tt.reread != "" {
						return tt.reread
					}
					return fmt.Sprintf("T%d", reads)
				},
			}, buildInfo{})
			cmd.SetArgs([]string{"runs", "-R", "owner/repo", "--json"})
			code, err := executeCommand(cmd)
			mu.Lock()
			gotTokens := strings.Join(headers, ",")
			mu.Unlock()
			if reads != tt.wantReads || gotTokens != tt.wantTokens {
				t.Fatalf("got %d token reads and requests [%s], want %d reads and [%s] (exit %d, err %v)", reads, gotTokens, tt.wantReads, tt.wantTokens, code, err)
			}
			if tt.accept == "" {
				var apiErr usecase.APIError
				if code != 2 || !errors.As(err, &apiErr) || apiErr.Kind != usecase.APIErrorAuth {
					t.Fatalf("exit=%d error=%v, want exit 2 and an auth error", code, err)
				}
			} else if code != 0 || err != nil {
				t.Fatalf("exit=%d error=%v, want success", code, err)
			}
		})
	}
}

func TestGitHubTokenRefreshDropsPreviousCredentialValidators(t *testing.T) {
	transport := &authTransport{
		token:   "T1",
		refresh: func() string { return "T2" },
		base: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("Authorization") == "Bearer T1" {
				return &http.Response{StatusCode: http.StatusUnauthorized, Body: http.NoBody}, nil
			}
			if req.Header.Get("If-None-Match") != "" || req.Header.Get("If-Modified-Since") != "" {
				t.Error("refreshed token reused validators from the previous credential")
			}
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
		}),
	}
	req, err := http.NewRequest(http.MethodGet, "https://api.github.com/repos/example/actions/runs", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("If-None-Match", `"old"`)
	req.Header.Set("If-Modified-Since", "Wed, 25 Oct 2023 19:17:59 GMT")
	resp, err := transport.RoundTrip(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("response = %+v, error = %v", resp, err)
	}
	_ = resp.Body.Close()
}

func TestGitHubTokenRefreshHonorsRequestCancellation(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	transport := &authTransport{
		token: "T1",
		base: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusUnauthorized, Body: http.NoBody}, nil
		}),
		refresh: func() string {
			close(started)
			<-release
			return "T2"
		},
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/user", nil)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		resp, err := transport.RoundTrip(req)
		if resp != nil {
			_ = resp.Body.Close()
		}
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("401 did not start a refresh")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("RoundTrip error = %v, want context cancellation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled request stayed blocked behind gh auth token")
	}
}

func TestRunsWithoutGitHubToken(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // Makes the real gh auth token invocation fail.
	requests := 0
	replaceDefaultTransport(t, roundTripFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		return nil, errors.New("unexpected GitHub request")
	}))
	cmd := newRootCommandWithRuntime(commandRuntime{Env: emptyEnv, Repo: &cliRepo{}}, buildInfo{})
	cmd.SetArgs([]string{"runs", "-R", "owner/repo", "--json"})
	code, err := executeCommand(cmd)
	if requests != 0 || code != 2 || err == nil || err.Error() != "no GitHub token: run gh auth login, or set GH_TOKEN" {
		t.Fatalf("requests=%d exit=%d error=%v, want zero requests, exit 2 and login guidance", requests, code, err)
	}
}

func routeGitHubToTestServer(t *testing.T, server *httptest.Server) {
	t.Helper()
	local := strings.TrimPrefix(server.URL, "http://")
	replaceDefaultTransport(t, roundTripFunc(func(req *http.Request) (*http.Response, error) {
		clone := req.Clone(req.Context())
		clone.URL.Scheme, clone.URL.Host = "http", local
		return server.Client().Transport.RoundTrip(clone)
	}))
}

func replaceDefaultTransport(t *testing.T, replacement http.RoundTripper) {
	t.Helper()
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	http.DefaultTransport = replacement
}
