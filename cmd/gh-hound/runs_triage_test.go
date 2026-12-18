package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/indrasvat/gh-hound/internal/model"
	"github.com/indrasvat/gh-hound/internal/usecase"
)

func TestRunsTriageBudget(t *testing.T) {
	for _, tt := range []struct {
		name string
		file string
		env  string
		args []string
		want int
	}{
		{name: "default", want: 5},
		{name: "file", file: "triage_limit = 3\n", want: 3},
		{name: "env overrides file", file: "triage_limit = 3\n", env: "2", want: 2},
		{name: "flag overrides env", env: "2", args: []string{"--triage", "1"}, want: 1},
		{name: "flag disables triage", env: "2", args: []string{"--triage", "0"}, want: 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			github := redTriagePage()
			env := map[string]string{"XDG_CONFIG_HOME": t.TempDir()}
			if tt.file != "" {
				writeConfig(t, env["XDG_CONFIG_HOME"], tt.file)
			}
			if tt.env != "" {
				env["HOUND_TRIAGE_LIMIT"] = tt.env
			}
			runs := runTriageJSON(t, github, env, append([]string{"--status", "failure"}, tt.args...)...)
			if github.listJobs != tt.want || github.fetchJobLog != tt.want {
				t.Errorf("jobs requests=%d, log fetches=%d, want %d each", github.listJobs, github.fetchJobLog, tt.want)
			}
			if len(runs) != len(github.runs) {
				t.Fatalf("got %d runs, want %d", len(runs), len(github.runs))
			}
			for i, run := range runs {
				if run.ID != github.runs[i].ID || run.Conclusion != "failure" {
					t.Fatalf("run %d changed order or conclusion: %+v", i, run)
				}
				// The source returns oldest first. Triage must pick the
				// newest runs without reordering the listing.
				if i >= len(runs)-tt.want {
					assertFullTriage(t, run)
					continue
				}
				wantCmd := fmt.Sprintf("gh hound runs -R 'acme/ci' --run %d --json", run.ID)
				if run.Triage != "skipped" || run.TriageCommand != wantCmd || run.Failed == nil || len(run.Failed) != 0 {
					t.Fatalf("run %d should have skipped triage and an empty failed[]: %+v", run.ID, run)
				}
			}
		})
	}
}

func TestRunsExactTriageWithListingDisabled(t *testing.T) {
	github := redTriagePage()
	env := map[string]string{"XDG_CONFIG_HOME": t.TempDir(), "HOUND_TRIAGE_LIMIT": "0"}
	runs := runTriageJSON(t, github, env, "--run", "1")
	if len(runs) != 1 || runs[0].ID != 1 || github.fetchJobLog != 1 {
		t.Fatalf("exact run did not fetch its log: runs=%+v, log fetches=%d", runs, github.fetchJobLog)
	}
	assertFullTriage(t, runs[0])
}

func TestRunFieldVerdictsDoNotSpendTriageBudget(t *testing.T) {
	github := redTriagePage()
	github.runs = github.runs[:7]
	for i := 1; i < len(github.runs); i++ {
		github.runs[i].Conclusion = model.ConclusionStartupFailure
		github.runs[i].Event = "pull_request_target"
	}
	env := map[string]string{"XDG_CONFIG_HOME": t.TempDir()}
	runs := runTriageJSON(t, github, env, "--all")
	if len(runs) != 7 || github.listJobs != 1 || github.fetchJobLog != 1 {
		t.Fatalf("runs=%d, jobs requests=%d, log fetches=%d, want 7/1/1", len(runs), github.listJobs, github.fetchJobLog)
	}
	assertFullTriage(t, runs[0])
	for _, run := range runs[1:] {
		if run.Verdict != "never_ran" || run.Reason != "blocked_by_policy" ||
			run.Triage != "" || run.TriageCommand != "" || len(run.Failed) != 0 {
			t.Fatalf("run fields already give the full verdict: %+v", run)
		}
	}
}

type runTriageJSONRow struct {
	ID            int64  `json:"id"`
	Conclusion    string `json:"conclusion"`
	Verdict       string `json:"verdict"`
	Reason        string `json:"reason"`
	Triage        string `json:"triage"`
	TriageCommand string `json:"triage_command"`
	Failed        []struct {
		LogExcerpt  string `json:"log_excerpt"`
		Annotations []struct {
			Path string `json:"path"`
			Line int    `json:"line"`
		} `json:"annotations"`
	} `json:"failed"`
}

func assertFullTriage(t *testing.T, run runTriageJSONRow) {
	t.Helper()
	if run.Triage != "" || run.TriageCommand != "" || run.Verdict != "code" || len(run.Failed) != 1 {
		t.Fatalf("run %d should have full triage: %+v", run.ID, run)
	}
	failure := run.Failed[0]
	if !strings.Contains(failure.LogExcerpt, "test failed") || len(failure.Annotations) != 1 ||
		failure.Annotations[0].Path != "main_test.go" || failure.Annotations[0].Line != 17 {
		t.Fatalf("run %d lost excerpt or annotations: %+v", run.ID, failure)
	}
}

func redTriagePage() *cliGitHub {
	fake := &cliGitHub{
		jobs: []model.Job{{
			ID: 101, Name: "CI", Status: model.StatusCompleted, Conclusion: model.ConclusionFailure,
			Steps: []model.Step{{Name: "test", Number: 1, Conclusion: model.ConclusionFailure}},
		}},
		jobLog:      "##[error]test failed: exit code 1",
		annotations: []model.Annotation{{Path: "main_test.go", StartLine: 17, Level: "failure"}},
	}
	for n := range 30 {
		run := cliRun(int64(n+1), "CI", model.StatusCompleted, model.ConclusionFailure)
		run.CreatedAt = run.CreatedAt.Add(time.Duration(n) * time.Minute)
		fake.runs = append(fake.runs, run)
	}
	fake.runByID = map[int64]model.Run{1: fake.runs[0]}
	return fake
}

func runTriageJSON(t *testing.T, github *cliGitHub, env map[string]string, args ...string) []runTriageJSONRow {
	t.Helper()
	var out bytes.Buffer
	cmd := newRootCommandWithRuntime(commandRuntime{
		Stdout: &out,
		Env:    mapEnv(env),
		GitHub: github,
		Repo:   &cliRepo{context: usecase.RepositoryContext{Repo: "acme/ci", Branch: "main"}},
	}, testBuildInfo())
	cmd.SetArgs(append([]string{"runs", "--json"}, args...))
	if code, err := executeCommand(cmd); code != 1 || !isOutcome(err) {
		t.Fatalf("runs exit=%d, err=%v, want action needed", code, err)
	}
	var decoded struct {
		Runs []runTriageJSONRow `json:"runs"`
	}
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("decode runs: %v", err)
	}
	return decoded.Runs
}
