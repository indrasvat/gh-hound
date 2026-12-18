package github

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/indrasvat/gh-hound/internal/usecase"
)

func TestRunListingRevalidatesAcrossClients(t *testing.T) {
	const modified = "Wed, 25 Oct 2023 19:17:59 GMT"
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Last-Modified", modified)
			writeJSON(w, runsFixture)
			return
		}
		if got := r.Header.Get("If-Modified-Since"); got != modified {
			t.Errorf("If-Modified-Since = %q, want %q", got, modified)
		}
		if calls.Load() == 2 {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"changed"`)
		writeJSON(w, strings.ReplaceAll(runsFixture, "30433642", "30433643"))
	}))
	defer server.Close()
	opts := ClientOptions{CacheDir: t.TempDir(), CacheMaxBytes: 1 << 20}
	filter := usecase.RunFilter{Repo: "example/ci", PerPage: 30}
	ctx := context.Background()
	for i, want := range []int64{30433642, 30433642, 30433643} {
		client := NewClientWithOptions(server.URL, server.Client(), opts)
		if i == 1 {
			cached, ok := client.CachedRuns(ctx, filter)
			if !ok || len(cached) != 1 || cached[0].ID != want || calls.Load() != 1 {
				t.Fatalf("offline snapshot=%+v, ok=%v, calls=%d", cached, ok, calls.Load())
			}
		}
		runs, err := client.ListRuns(ctx, filter)
		if err != nil || len(runs) != 1 || runs[0].ID != want {
			t.Fatalf("call %d runs = %+v, err = %v, want %v", i+1, runs, err, want)
		}
	}
	if calls.Load() != 3 {
		t.Fatalf("network calls = %d, want 3", calls.Load())
	}
}

func TestRunListingDoesNotReusePreviousCredential(t *testing.T) {
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"cached"`)
		if calls.Add(1) == 1 {
			writeJSON(w, runsFixture)
			return
		}
		if got := r.Header.Get("If-None-Match"); got != "" {
			t.Errorf("new credential sent old credential's ETag %q", got)
		}
		writeJSON(w, strings.ReplaceAll(runsFixture, "30433642", "30433643"))
	}))
	defer server.Close()
	scope := "first"
	client := NewClientWithOptions(server.URL, server.Client(), ClientOptions{
		CacheDir: t.TempDir(), CacheMaxBytes: 1 << 20, CacheScope: func() string { return scope },
	})
	ctx := context.Background()
	filter := usecase.RunFilter{Repo: "example/ci"}
	if _, err := client.ListRuns(ctx, filter); err != nil {
		t.Fatal(err)
	}
	scope = "second"
	if _, ok := client.CachedRuns(ctx, filter); ok {
		t.Fatal("warm launch used the previous credential's listing")
	}
	runs, err := client.ListRuns(ctx, filter)
	if err != nil || len(runs) != 1 || runs[0].ID != 30433643 {
		t.Fatalf("new credential's runs = %+v, %v", runs, err)
	}
}

func TestInvalidDiskResponseRefetchesWithoutValidators(t *testing.T) {
	for _, immutable := range []bool{false, true} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get("If-None-Match"); got != "" {
				t.Errorf("refetch reused the invalid entry's ETag %q", got)
			}
			w.Header().Set("ETag", `"valid"`)
			writeJSON(w, runsFixture)
		}))
		defer server.Close()
		client := NewClientWithOptions(server.URL, server.Client(), ClientOptions{
			CacheDir: t.TempDir(), CacheMaxBytes: 1 << 20,
		})
		filter := usecase.RunFilter{Repo: "example/ci"}
		resource := resourcePath(filter.Repo, "actions/runs")
		key := cacheKey("", client.requestURL(resource, runQuery(filter)))
		client.disk.store(key, cacheEntry{etag: `"invalid"`, body: []byte("[]"), immutable: immutable})
		runs, err := client.ListRuns(context.Background(), filter)
		if err != nil || len(runs) != 1 || runs[0].ID != 30433642 {
			t.Fatalf("immutable=%v, refetched runs = %+v, %v", immutable, runs, err)
		}
		got, ok := client.disk.load(key)
		if !ok || got.etag != `"valid"` {
			t.Fatalf("invalid entry was not replaced: %+v, %v", got, ok)
		}
	}
}

func TestFinishedAttemptUsesDiskAndRerunDoesNot(t *testing.T) {
	const repo = "example/ci"
	const runID = 30433642
	const jobID = 399444496
	var attempt atomic.Int64
	attempt.Store(1)
	var calls atomic.Int64
	resource := "/repos/" + repo + "/actions/"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case resource + "runs/30433642":
			if attempt.Load() == 1 {
				writeJSON(w, runFixture)
			} else {
				writeJSON(w, strings.NewReplacer(
					`"run_attempt": 1`, `"run_attempt": 2`,
					`"completed"`, `"in_progress"`, `"failure"`, `null`,
				).Replace(runFixture))
			}
		case resource + "runs/30433642/attempts/1/jobs":
			writeJSON(w, jobsFixture)
		case resource + "runs/30433642/attempts/2/jobs":
			writeJSON(w, strings.NewReplacer(
				"399444496", "399444497", `"completed"`, `"in_progress"`,
				`"failure"`, `null`,
			).Replace(jobsFixture))
		case resource + "runs/30433642/jobs":
			writeJSON(w, strings.ReplaceAll(jobsFixture, "399444496", "399444497"))
		case resource + "jobs/399444496/logs", resource + "jobs/399444497/logs":
			_, _ = w.Write([]byte("job text"))
		case "/repos/" + repo + "/check-runs/399444496/annotations":
			writeJSON(w, annotationsFixture)
		default:
			t.Errorf("unexpected request %v", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	opts := ClientOptions{CacheDir: t.TempDir(), CacheMaxBytes: 1 << 20}
	ctx := context.Background()
	client := NewClientWithOptions(server.URL, server.Client(), opts)
	if _, err := client.GetRun(ctx, repo, runID); err != nil {
		t.Fatal(err)
	}
	previous := client
	for i := range 2 {
		jobs, err := client.ListJobsForAttempt(ctx, repo, runID, 1)
		if err != nil || len(jobs) != 1 || jobs[0].ID != jobID {
			t.Fatalf("attempt one jobs = %+v, %v", jobs, err)
		}
		if log, err := client.FetchJobLog(ctx, repo, jobID); err != nil || log != "job text" {
			t.Fatalf("job log = %q, %v", log, err)
		}
		if annotations, err := client.ListAnnotations(ctx, repo, jobs[0]); err != nil || len(annotations) != 1 {
			t.Fatalf("annotations = %+v, %v", annotations, err)
		}
		if calls.Load() != 4 {
			t.Fatalf("after pass %d network calls = %d, want 4", i+1, calls.Load())
		}
		client = NewClientWithOptions(server.URL, server.Client(), opts)
	}
	attempt.Store(2)
	latestJobs, err := previous.ListJobs(ctx, repo, runID)
	if err != nil || len(latestJobs) != 1 || latestJobs[0].ID != jobID+1 {
		t.Fatalf("latest jobs after rerun = %+v, %v", latestJobs, err)
	}
	for want := int64(8); want <= 11; want += 3 {
		run, err := client.GetRun(ctx, repo, runID)
		if err != nil || run.RunAttempt != 2 {
			t.Fatalf("latest run = %+v, %v", run, err)
		}
		jobs, err := client.ListJobsForAttempt(ctx, repo, runID, 2)
		if err != nil || len(jobs) != 1 || jobs[0].ID != jobID+1 {
			t.Fatalf("attempt two jobs = %+v, %v", jobs, err)
		}
		if _, err := client.FetchJobLog(ctx, repo, jobID+1); err != nil {
			t.Fatal(err)
		}
		if calls.Load() != want {
			t.Fatalf("network calls = %d, want %d; in-progress job data must stay off disk", calls.Load(), want)
		}
		client = NewClientWithOptions(server.URL, server.Client(), opts)
	}
}
