package github

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/indrasvat/gh-hound/internal/usecase"
)

func TestRateLimitPreventsFurtherRequests(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		header string
		value  string
	}{
		{"secondary retry after", http.StatusTooManyRequests, "Retry-After", "30"},
		{"secondary without retry after", http.StatusForbidden, "", ""},
		{"primary exhausted by successful request", http.StatusOK, "X-RateLimit-Remaining", "0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var calls atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if tt.header != "" {
					w.Header().Set(tt.header, tt.value)
				}
				if tt.status == http.StatusOK {
					w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(time.Minute).Unix(), 10))
					writeJSON(w, runsFixture)
					return
				}
				w.WriteHeader(tt.status)
				writeJSON(w, `{"message":"You have exceeded a secondary rate limit."}`)
			}))
			defer server.Close()

			client := NewClient(server.URL, server.Client())
			filter := usecase.RunFilter{Repo: "example/ci"}
			_, err := client.ListRuns(context.Background(), filter)
			if tt.status != http.StatusOK {
				if apiErr, ok := errors.AsType[usecase.APIError](err); !ok || apiErr.Kind != usecase.APIErrorRateLimit {
					t.Fatalf("first request error = %v, want rate limit", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			_, err = client.ListRuns(context.Background(), filter)
			if apiErr, ok := errors.AsType[usecase.APIError](err); !ok || apiErr.Kind != usecase.APIErrorRateLimit || apiErr.RetryAfter < 25*time.Second {
				t.Fatalf("second request error = %+v, want rate limit with a delay", err)
			}
			if got := calls.Load(); got != 1 {
				t.Fatalf("network calls = %d, want 1", got)
			}
		})
	}
}
