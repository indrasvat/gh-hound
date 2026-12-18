package logs

import (
	"slices"
	"strings"
	"testing"
)

func TestFailureWindowShowsTheCause(t *testing.T) {
	const terminal = "##[error]Process completed with exit code 101."
	for _, tc := range []struct {
		name, raw string
		first     string
		contains  string
	}{
		{
			"shellcheck",
			`2026-12-17T21:40:11.0000000Z ##[group]Run make shellcheck
2026-12-17T21:40:11.1000000Z make shellcheck
2026-12-17T21:40:11.2000000Z shell: /usr/bin/bash -e {0}
2026-12-17T21:40:11.3000000Z ##[endgroup]
2026-12-17T21:40:36.0000000Z .shux/scripts/leak_guard_selftest.sh:320:69: note: Expressions don't expand in single quotes, use double quotes for that. [SC2016]
2026-12-17T21:40:36.1000000Z .shux/scripts/leak_guard_selftest.sh:325:30: note: Expressions don't expand in single quotes, use double quotes for that. [SC2016]
2026-12-17T21:40:36.2000000Z .shux/scripts/leak_guard_selftest.sh:325:51: note: Expressions don't expand in single quotes, use double quotes for that. [SC2016]
2026-12-17T21:40:36.3000000Z
2026-12-17T21:40:36.4000000Z ✗ shellcheck found issues in the 156 tracked script(s) above.
2026-12-17T21:40:36.5000000Z   Fix them, or suppress with an inline directive AND a reason:
2026-12-17T21:40:36.6000000Z       # shellcheck disable=SCxxxx  # why this is correct here
2026-12-17T21:40:36.7000000Z make: *** [Makefile:990: shellcheck] Error 1
2026-12-17T21:40:36.8000000Z ##[error]Process completed with exit code 2.`,
			".shux/scripts/leak_guard_selftest.sh:320:69",
			"[SC2016]",
		},
		{
			"rust",
			"Compiling test v0.1.0\nerror[E0308]: mismatched types\n --> src/x.rs:12:5\n  |\n  | expected `u32`, found `&str`\n  |\n\nFor more information about this error, try `rustc --explain E0308`.\nerror: could not compile `test` (bin \"test\") due to 1 previous error\n" + terminal,
			"error[E0308]: mismatched types",
			"--> src/x.rs:12:5",
		},
		{
			"terminal fallback within failed step",
			"prior step output\n##[group]Run build\nshell: /usr/bin/bash -e {0}\n##[endgroup]\ncompiler quit unexpectedly\n\nmake: *** Error 1\nFix them, or suppress with an inline directive AND a reason:\n# shellcheck disable=SCxxxx\n" + terminal,
			"compiler quit unexpectedly",
			"compiler quit unexpectedly",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			window := Parse(tc.raw).Failure
			if !window.Found || !strings.HasPrefix(StripTimestamp(window.Lines[0].Text), tc.first) ||
				!containsLine(window.Lines, tc.contains) || containsLine(window.Lines, "make: ***") ||
				containsLine(window.Lines, "suppress with") {
				t.Fatalf("wanted cause and no wrapper, got %+v", window.Lines)
			}
		})
	}
}

func TestFailureWindowKeepsExistingAnchorContext(t *testing.T) {
	for _, anchor := range []string{"--- FAIL: TestDecode", "    decode_test.go:8: got 2 want 3", "::error::decode failed"} {
		raw := "outside\ncontext 1\ncontext 2\ncontext 3\n" + anchor +
			"\noutput\n##[error]Process completed with exit code 1.\ncleanup"
		window := Parse(raw).Failure
		var got []string
		for _, line := range window.Lines {
			got = append(got, line.Text)
		}
		want := strings.Split(raw, "\n")[1:7]
		if window.AnchorLine != 5 || !slices.Equal(got, want) {
			t.Errorf("%s: anchor %d, lines %q, want anchor 5 with %q", anchor, window.AnchorLine, got, want)
		}
	}
}

func TestFailureWindowRanksDiagnosticsWithinTheFailedStep(t *testing.T) {
	doc := Parse("warning: previous step\n##[group]Run build\n##[endgroup]\n" +
		"src/x.c:2:3: warning: unused variable\nsrc/x.c:12:5: error: unknown type\n" +
		"##[error]Process completed with exit code 1.\nerror: cleanup")
	if first := doc.Failure.Lines[0].Text; first != "src/x.c:12:5: error: unknown type" {
		t.Fatalf("expected the compiler error first, got %q", first)
	}
	if Parse("src/x.c:2:3: warning: unused variable\nnote: see docs\n").Failure.Found {
		t.Fatal("warnings in a successful log became a failure")
	}
}

func TestFailureWindowPrefersErrorOverLocatedRemark(t *testing.T) {
	const failure = "src/main.c:15:4: error: unknown type"
	raw := "src/main.c:2:3: remark: loop vectorized\n" + strings.Repeat("building\n", 8) +
		failure + "\n##[error]Process completed with exit code 1."
	window := Parse(raw).Failure
	if !window.Found || window.Lines[0].Text != failure {
		t.Fatalf("expected %q at the start of the window, got %+v", failure, window.Lines)
	}
}

func TestFailureWindowIgnoresIncidentalOutput(t *testing.T) {
	for _, tc := range []struct {
		name, raw, want string
	}{
		{
			"script groups following the runner step header",
			"##[group]Run make ci\nmake ci\nshell: /usr/bin/bash -e {0}\n##[endgroup]\n" +
				"##[group]Run lint\nsrc/x.c:12:5: error: unknown type\n##[endgroup]\n" +
				"##[group]Run tests\ntests skipped\n##[endgroup]\n##[error]Process completed with exit code 2.",
			"src/x.c:12:5: error: unknown type",
		},
		{
			"early warning",
			"warning: LF will be replaced by CRLF\n" + strings.Repeat("building\n", 10) +
				"Segmentation fault\n##[error]Process completed with exit code 139.",
			"Segmentation fault",
		},
		{
			"clock",
			"Started at 10:20:30: running suite\n" + strings.Repeat("building\n", 10) +
				"--- FAIL: TestDecode\n##[error]Process completed with exit code 1.",
			"--- FAIL: TestDecode",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			window := Parse(tc.raw).Failure
			if !containsLine(window.Lines, tc.want) ||
				containsLine(window.Lines, "LF will be replaced") || containsLine(window.Lines, "Started at") {
				t.Fatalf("window did not isolate the failure: %+v", window.Lines)
			}
		})
	}
}

func TestFailureWindowStopsAtTerminalError(t *testing.T) {
	raw := strings.Join([]string{
		"2026-06-10T15:53:10.0000000Z building binaries",
		"2026-06-10T15:53:14.2803225Z non-200 OK status code: 401 Unauthorized body: \"{}\"",
		"2026-06-10T15:53:14.2824610Z creating release and uploading assets...",
		"2026-06-10T15:53:15.1241367Z non-200 OK status code: 401 Unauthorized body: \"{}\"",
		"2026-06-10T15:53:15.1281282Z ##[error]Process completed with exit code 1.",
		"2026-06-10T15:53:15.1485046Z Post job cleanup.",
		"2026-06-10T15:53:15.2560184Z git version 2.54.0",
		"2026-06-10T15:53:15.2637556Z Temporarily overriding HOME",
	}, "\n")
	doc := Parse(raw)
	if !doc.Failure.Found {
		t.Fatal("failure window not found")
	}
	var joined strings.Builder
	for _, line := range doc.Failure.Lines {
		joined.WriteString(line.Text + "\n")
	}
	if !strings.Contains(joined.String(), "401 Unauthorized") || !strings.Contains(joined.String(), "exit code 1") {
		t.Fatalf("window must keep the diagnostic:\n%s", joined.String())
	}
	if strings.Contains(joined.String(), "Post job cleanup") || strings.Contains(joined.String(), "git version") {
		t.Fatalf("window must stop at the terminal error line:\n%s", joined.String())
	}
}

func TestStripTimestampPrefix(t *testing.T) {
	in := "2026-06-10T15:53:15.1281282Z ##[error]Process completed with exit code 1."
	if got := StripTimestamp(in); got != "##[error]Process completed with exit code 1." {
		t.Fatalf("StripTimestamp = %q", got)
	}
	if got := StripTimestamp("no timestamp here"); got != "no timestamp here" {
		t.Fatalf("non-timestamped lines pass through: %q", got)
	}
}

func TestTimelineBucketsDaysAndSeconds(t *testing.T) {
	doc := Parse("23:59:50.000Z a\n##[group] untimestamped\n00:01:00.000Z b\n00:02:30.500Z c")
	stamps := Timeline(doc)
	if len(stamps) != 3 {
		t.Fatalf("stamps = %d, want 3 (untimestamped skipped)", len(stamps))
	}
	if stamps[0].Day != 0 || stamps[1].Day != 1 || stamps[2].Day != 1 {
		t.Fatalf("day bucketing wrong: %+v", stamps)
	}
	if stamps[1].Seconds != 86400+60 {
		t.Fatalf("effective seconds wrong: %v", stamps[1].Seconds)
	}
	if stamps[2].Seconds-stamps[1].Seconds != 90.5 {
		t.Fatalf("gap math wrong: %v", stamps[2].Seconds-stamps[1].Seconds)
	}
}
