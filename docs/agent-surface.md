# gh-hound Agent Surface

`gh hound` has two faces: a TUI for humans and a structured pipe surface for agents. Use the pipe surface whenever output will be consumed by Codex, Claude Code, scripts, CI, or another tool.

## Commands

```bash
gh hound runs --no-tui --json
gh hound runs --status failure --no-tui --json
gh hound runs --actor @me --no-tui --json
gh hound runs --actor <login> --all --no-tui --json
gh hound runs --all --no-tui --json
gh hound runs --branch <ref> --no-tui --json
gh hound watch --json
gh hound watch --group --no-tui
gh hound runs --run <run-id> --no-tui --json
gh hound runs --run <run-id> --attempt <n> --no-tui --json
gh hound queue --run <run-id> --no-tui --json
gh hound queue --groups --no-tui --json
gh hound artifacts --run <run-id> --no-tui --json
gh hound artifacts --run <run-id> --download <name> --dir <path> --no-tui --json
gh hound runs --artifacts --no-tui --json
gh hound approvals --run <run-id> --no-tui --json
gh hound approvals --run <run-id> --approve --env production --comment "lgtm" --no-tui --json
gh hound approvals --run <run-id> --reject --no-tui --json
gh hound runs --approvals --no-tui --json
gh hound caches --no-tui --json
gh hound caches --delete-id <cache-id> --no-tui --json
gh hound caches --delete-key <key> --ref <ref> --no-tui --json
gh hound rerun --run <run-id> --no-tui --json
gh hound rerun --run <run-id> --failed-only --debug --no-tui --json
gh hound rerun --run <run-id> --job <job-id> --no-tui --json
gh hound cancel --run <run-id> --no-tui --json
gh hound cancel --run <run-id> --force --no-tui --json
gh hound diff --workflow <name|file|id> [--branch <b>] --no-tui --json
gh hound flakes [--workflow <name|file|id>] [--branch <b>] --no-tui --json
gh hound pace [--workflow <name|file|id> | --run <id>] [--branch <b>] [--window <n>] --no-tui --json
gh hound workflows --no-tui --json
gh hound workflows --enable <id|path> --no-tui --json
gh hound workflows --disable <id|path> --no-tui --json
gh hound runs --no-tui --format md
gh hound runs --no-tui --format xml
```

`--json` always forces JSON and disables the TUI. Piped stdout also defaults to JSON. Every CLI flag has an environment-variable equivalent where documented in `--help`.

## Targeting Release And Tag Workflows

`runs` is branch-scoped by default because normal PR fix loops start from the current checkout branch. Release, tag-push, and branchless workflows can live outside that branch filter. When a branch-scoped query returns an empty `runs[]`, the envelope may include:

```json
{
  "diagnostic": {
    "kind": "target_mismatch",
    "scope": "branch",
    "message": "No runs matched branch \"release/v1\". Release, tag, or branchless workflows may live outside branch scope; try repo-wide discovery or target a run id.",
    "next_commands": [
      "gh hound runs -R owner/repo --all --no-tui --json",
      "gh hound runs -R owner/repo --branch <ref> --no-tui --json",
      "gh hound runs -R owner/repo --run <id> --no-tui --json",
      "gh hound watch -R owner/repo --group --run <run-id> --no-tui --timeout 10m"
    ]
  }
}
```

Branch on `diagnostic.kind == "target_mismatch"` before concluding that CI is absent. A sound release/tag loop is: try the scoped query, widen with `--all` or an explicit `--branch <ref>` if the diagnostic appears, then pin the exact run with `--run <id>` for forensics or `watch -R owner/repo --group --run <id> --timeout 10m` for a bounded await.

## Filtering By Actor

`--actor <login>` lists runs that login started; `--actor @me` uses the login the current credentials authenticate as (`GH_TOKEN`, then `GITHUB_TOKEN`, then `gh auth token`) — never `git config`. `HOUND_ACTOR` applies when the flag is absent. It composes with `--branch`, `--all`, and `--status`.

- GitHub's `actor` parameter also matches runs tied to that user's pushes; hound keeps only runs whose `actor` is the login, so `runs[].actor` always equals the filter. To fill a page it reads up to 5 list pages (150 runs); an actor with fewer recent runs returns fewer.
- `--run <id>` always shows that run: `--actor` with `--run` exits `2`, and `HOUND_ACTOR` is ignored for `--run`.
- An invalid login, or an `@me` that cannot be resolved (signed out, or a GitHub App/Actions token that cannot read its own user), exits `2` with the reason — never an unfiltered listing.
- An empty filtered branch result probes the branch unfiltered: if the branch has runs, no `target_mismatch` is emitted (the actor simply has none there); otherwise the diagnostic's widening commands keep `--actor`.

## Exit Codes

| Code | Meaning | Agent action |
| ---: | --- | --- |
| 0 | all selected runs are green or no action is needed | continue |
| 1 | at least one selected run failed or needs action | inspect `runs[].failed[]` or use `triage_command` if triage was skipped |
| 2 | API, network, config, or render error | retry or report infrastructure error |
| 3 | a selected run is still pending/running | wait, poll, or call `watch` |

`watch --json` is fail-fast: if the watched run becomes red, it exits `1` and includes the failure object immediately.

## Multi-run Watch (the hunt)

A push usually triggers several workflows. `watch --group` watches the whole event group — every run sharing the anchor's `head_sha` AND `event` — as one stream:

```bash
gh hound watch --group --no-tui              # newest still-live run anchors the hunt; blocks until settled
gh hound watch --group --run <run-id> --no-tui
gh hound watch --group --no-tui --timeout 10m   # bound the block for unattended agents
```

`--group` is the **blocking/await** mode — it blocks until the whole hunt settles. (Plain `watch --json` without `--group` only snapshots the active run and exits `3` while pending.) The stream is NDJSON: one compact JSON object per line, a line per run **state transition** until the group settles, then one terminal summary object that closes the stream.

```json
{"type":"run","ts":"2026-06-11T08:32:19Z","run_id":30433701,"workflow":"CI","status":"in_progress","conclusion":""}
{"type":"run","ts":"2026-06-11T08:32:19Z","run_id":30433701,"workflow":"CI","status":"completed","conclusion":"success"}
{"type":"summary","ts":"2026-06-11T08:32:20Z","repo":"owner/repo","head_sha":"9f8e7d6…","event":"push","runs":3,"running":0,"home":2,"lost":1,"timed_out":false}
```

Contract rules agents can rely on (`$defs.watch_group_event` / `$defs.watch_group_summary` in schema.json):

- Group events are **run-level only** (`type, ts, run_id, workflow, status, conclusion`). `job`/`step` fields appear ONLY in single-run `watch` output — the group poll budget never fetches jobs (one runs-list call per tick covers the whole hunt).
- Runs sharing the sha on a different event (e.g. a chained `workflow_run` deploy) are NOT part of the hunt and never appear on the stream.
- Hunt size is capped by `watch_group_max` (default 10, env `HOUND_WATCH_GROUP_MAX`).
- Exit code = worst outcome with the existing semantics: `1` if any run is lost (failure/timed_out/startup_failure at settle; a hunt whose only red runs are held for approval exits `3`, at settle and at `--timeout` alike, though its summary still counts them lost), `0` when the whole hunt comes home, `2` on API/validation errors, `3` if a bounded `--timeout` expires with runs still in flight and none lost (see below). `--format md/xml` refuse up front — the stream is NDJSON by contract.

### Bounded wait (`--timeout`)

For an unattended agent that launches the hunt as a background task, an unbounded block is a hazard — a workflow that hangs or never gets scheduled hangs the watcher forever. `--timeout <duration>` (Go duration syntax, e.g. `90s`, `10m`, `1h`) bounds it self-contained, with no external `timeout(1)` watchdog:

```bash
gh hound watch --group --no-tui --timeout 10m
```

On expiry the stream stops and closes with a `{…, "timed_out":true}` summary that still carries the live `running` (and any `lost`) members. The deadline is wired into the polling context, so it also cancels an **in-flight** poll — a hung GitHub call can't outlast the bound.

Exit follows the **same worst-outcome rule as a clean settle**, capped at pending while runs are live:

- **`1`** if any member is already lost — a lost hunt is a lost hunt whether or not its siblings finished.
- **`3`** if runs are still in flight and none are lost — the same pending/in-flight signal the snapshot path uses.

So branch on the exit code exactly as you would for a settled hunt; read the `timed_out` marker to know whether the verdict is final (settled) or the watch was cut short and the remaining `running` members still need a re-poll. Without `--timeout` the block is unbounded (unchanged). `--timeout` requires `--group` (on the snapshot path it is refused with exit `2`); a negative duration is rejected with exit `2`.

Rehearse deterministically with `--fake-scenario pack`: three workflows off one push, staggered completion, `Docs` lost at the end (exit `1`). For the timeout path, `--fake-scenario pending --timeout <short>` never settles, so the bound always fires (exit `3`, `timed_out:true`).

## GitHub Queue

When a run is `pending`, ask whether GitHub exposes a concurrency-group blocker before rerunning or guessing:

```bash
gh hound queue --run <run-id> --no-tui --json
gh hound queue --job <job-id> --no-tui --json
gh hound queue --group <name> --no-tui --json
gh hound queue --groups --no-tui --json
```

Envelope (`$defs.queue_result`): `{repo, target, fetched_at, status, decision, summary, configured_group_count, groups[], blockers[]}`. `decision.action` is the branch field:

| `status` | `decision.action` | Exit | Agent action |
| --- | --- | ---: | --- |
| `blocked` | `wait` | 3 | a named concurrency group has live members ahead; do not rerun blindly |
| `not_concurrency` | `inspect_gates_or_runner` | 0 | this pending state is not exposed as a concurrency blocker; check gates, runner capacity, or normal watch |
| `inactive` | `normal_watch` | 0 | named group has no active members |
| `listed` | `list_only` | 0 | informational listing |
| `unsupported` | `unsupported` | 0 | host lacks the API; fall back to normal diagnosis |
| `error` | `error` | 2 | validation, auth, permission, rate, network, or render failure |

`queue` never exits `1` in v1. A proved concurrency block is a wait state, so it uses the same pending code as `watch`. Rehearse with `--fake-scenario queue` (run `30433644` is pending behind `deploy-prod`, exit `3`).

`queue --groups` is a summary listing. It preserves `last_acquired_at` when GitHub returns it, but does not invent `active_member_count` or `members[]` for summaries unless details were fetched.

## Mutations

The leash works both ways: agents that diagnose with `runs --json` can act with `rerun` and `cancel` without shelling out to `gh run`.

```bash
gh hound rerun --run <id> [--failed-only | --job <job-id>] [--debug] --no-tui --json
gh hound cancel --run <id> [--force] --no-tui --json
```

Result envelope: `{repo, run_id, job_id?, action, accepted, html_url}` where `action` is one of `rerun | rerun_failed | rerun_job | cancel | force_cancel` (`job_id` appears only for `rerun_job`). `html_url` is reconstructed from repo + run id — the verbs make exactly one API call. `--debug` enables runner diagnostic and step debug logging on every rerun form (live-verified against API v2026-03-10).

Mutation exit codes: `0` accepted, `2` anything else (validation such as `--job` with `--failed-only`, permission, conflict like cancelling a completed run, API). Exit `1` stays reserved for actionable CI state and is never returned by mutation verbs. Mutations are paced at one per second through the same serial queue as reads.

On exit `2` the envelope still writes with `accepted: false` and a typed refusal: `error: {kind, message}` where `kind` is one of `validation | permission | conflict | rate_limit | network | unknown`. Harnesses can rehearse refusals deterministically with `--fake-scenario conflict` or `--fake-scenario permission`.

## Deployment Approvals

A run gated on an environment sits in `waiting`; `approvals` is the verb that opens (or keeps shut) the gate — the `gh` CLI has no equivalent.

```bash
gh hound approvals --run <id> --no-tui --json                                  # list pending gates
gh hound approvals --run <id> --approve [--env <name>...] [--comment <text>] --no-tui --json
gh hound approvals --run <id> --reject  [--env <name>...] [--comment <text>] --no-tui --json
```

Envelope (`$defs.approvals_result`): `{repo, run_id, pending: [{environment_id, environment, wait_timer, current_user_can_approve, reviewers: [{type, name}]}]}`. Review attempts add `accepted` plus either `reviewed: {state, environments, comment}` (accepted) or the typed `error: {kind, message}` refusal.

Exit codes for the list form: `0` nothing pending (`pending: []`), `1` gates exist awaiting review (the actionable state), `2` anything else. Review form: `0` review accepted, `2` refused — `accepted: false` with `error.kind` one of `validation | permission | conflict | rate_limit | network | unknown`; exit `1` is never returned by a review.

Review semantics:

- `--approve`/`--reject` with **no** `--env` reviews ALL environments the caller can approve; if none are approvable the refusal is `permission`.
- `--env <name>` is repeatable; an unknown name refuses as `validation`, a gate you cannot review refuses as `permission` — both before any write.
- The POST body always includes a comment (the API requires the field): blank input sends the documented default `reviewed from gh-hound`.
- Reviews are paced through the same one-per-second mutation limiter as `rerun`/`cancel`.

`runs --approvals` adds `pending_environments: [names]` to `waiting` runs only — the default runs path makes zero pending-deployment calls, and even with the flag non-waiting runs cost nothing. Rehearse deterministically with `--fake-scenario waiting` (run `30433655` holds two gates, one not approvable).
## Regression Verdict (diff)

"Who broke main?" without `git bisect`: `gh hound diff` walks a workflow's run history newest-first to the most recent clean run before the current failure streak and names the suspect commit range.

```bash
gh hound diff --workflow CI --no-tui --json
gh hound diff --workflow ci.yml --branch main -R owner/repo --no-tui --json
```

Verdict envelope (`$defs.diff_result` in schema.json): `{repo, workflow, branch, status, last_good, first_bad, suspect_commits[], total_suspects, compare_url, runs_scanned, verdict}`.

- `status` is the source of truth: `located` (boundary found), `green` (newest completed run is clean), `inconclusive` (history ran out or the page cap was hit before a clean run).
- `last_good` / `first_bad` are full run objects, present only when `status` is `located`.
- `suspect_commits[]` carries `{sha, author, message}` (subject line only), capped at 50 rendered; `total_suspects` always reports the full range. `compare_url` links the exact range.
- `verdict` is the hound's one-line reading, e.g. `scent picked up: #101 was clean, #102 wasn't.` or `trail went cold after 1,000 runs.`

Diff exit codes: `1` boundary located (a regression exists — action needed), `0` no action derivable (`green` or `inconclusive`), `2` API/validation error with a typed `error: {kind, message}` envelope (`validation | auth | permission | not_found | rate_limit | network | unknown`). Exit `3` is never used: a finished scan has nothing pending.

Scan rules agents can rely on: a run counts by its latest attempt's conclusion (a failure rerun to green is green); cancelled, skipped, neutral, stale, and still-running runs carry no signal and are stepped over; a run GitHub could not start because its workflow file is invalid (`verdict: never_ran`, `reason: could_not_start`) counts as red, but a run held for approval or blocked by policy carries no signal: nothing at that commit failed. A fork's PR run is never part of the trail: it lists under its head branch name (often the fork's own `main`), but its commit is not on the branch scanned. API spend is bounded by `diff_max_pages` (default 10 pages of 100 runs, env `HOUND_DIFF_MAX_PAGES`); hitting the cap yields `inconclusive`, never a hang. Rehearse deterministically with `--fake-scenario regression` (a seeded boundary: exit `1`, suspects included).

## Flake Verdict (flakes)

The most expensive triage question — "real failure or flake?" — gets a scored, evidenced answer instead of a gut-feeling rerun. `gh hound flakes` walks the workflow's recent history (default window 50 runs, `flake_window`/`HOUND_FLAKE_WINDOW`) and scores every job that wobbled.

```bash
gh hound flakes --workflow CI --no-tui --json
gh hound flakes -R owner/repo --no-tui --json    # --workflow omitted: follows the latest run
```

Verdict envelope (`$defs.flakes_result` in schema.json): `{repo, workflow, branch, status, sample_size, window, runs_scanned, signals_evaluated[], jobs[], verdict}`.

- `status` is the field to branch on: `flaky` | `suspect` | `clean` | `insufficient_data`. It is always the WORST job verdict — an underfilled window with clear attempt flips is still `flaky`. `jobs[]` lists only jobs with evidence: a clean job never appears, so per-job `verdict` is `flaky`|`suspect` by construction. `insufficient_data` means only that fewer than 5 signal-bearing runs exist AND no evidence was found; evidence is never discarded.
- Each `jobs[]` entry: `{job, flake_score, verdict, attempt_flips, cross_run_flaps, retry_masks, flaked_runs, evidence[]}` with `evidence[]` rows `{run_id, run_number, attempt, kind, detail}` (`kind`: `attempt_flip` | `cross_run_flap` | `retry_mask`).
- Documented thresholds: each attempt flip adds **0.45**, each cross-run flap **0.30**, each retry mask **0.20**, capped at 1.0. A job at or past **0.6** is `flaky` (two flips, two flaps, or a flip plus any second signal); any evidence at all is `suspect`.
- The three signals: **attempt flips** (a job failed on attempt N and passed on a later attempt of the same run — the strongest signal; a rerun of a green run is NOT a flip), **cross-run flapping** (the same `head_sha` mixing fail and pass across runs, plus red→green→red alternation across adjacent commits — the commit range between the reds is shown as a compare URL, never interpreted), and **retry masks** (known retry wrappers like `nick-fields/retry` or `Retrying in N…` loops hiding instability inside an eventually-green step).
- A run in which no job ran (held for approval, blocked by policy, or one GitHub could not start: `verdict: never_ran` from the run fields) is not a sample and never counts toward a flap, and neither is a red fork PR run in which no job ran (its jobs are read to tell: one call per red fork run in the window).
- `jobs[].job` is normally the job name; cross-run flaps observed without attempt-level job data land on an entry named after the workflow.

Flakes exit codes: `1` when `status` is `flaky` or `suspect` (action needed — `verdict=flaky` means rerun is reasonable, `suspect` means look closer; the JSON distinguishes them), `0` for `clean` AND `insufficient_data` (no action derivable), `2` typed `error: {kind, message}` (`validation | auth | permission | not_found | rate_limit | network | unknown`). Exit `3` is never used.

Caveats agents must know:

- **Annotations are only retrievable for the latest attempt** (GitHub community #103026), so flake evidence comes from attempt job conclusions and step logs — never annotations.
- The API budget is pinned: at most `ceil(flake_window / 100)` history-list calls, attempt-jobs calls only for runs in the window with more than one attempt, and log calls only for jobs that flipped. Retry-wrapper masking in runs that never had a failed attempt is therefore NOT detected — `signals_evaluated` says exactly what was checked.

Rehearse deterministically with `--fake-scenario flaky` (two seeded attempt flips plus a retry-masked step: exit `1`, `status: "flaky"`).

## Pace Verdict (pace)

"Is this run nearly done, or stuck?" gets a number. `gh hound pace` judges one run against its workflow's recent green runs: an expected time left while it runs, and a slow verdict once it is past its usual time.

```bash
gh hound pace --no-tui --json                         # the newest run on the branch
gh hound pace --run <run-id> --no-tui --json
gh hound pace --workflow CI --branch fix/parser --no-tui --json
```

Verdict envelope (`$defs.pace_result` in schema.json): `{repo, workflow, branch, baseline_branch, baseline_event, status, window, sample_size, runs_scanned, statistic, run, verdict}`, with `run`: `{id, number, attempt, event, status, conclusion, elapsed_seconds, queued_seconds, eta_seconds, p50_seconds, p90_seconds, ratio, slow, reason?}`, then `jobs[]`: `{name, status, conclusion, elapsed_seconds, p50_seconds, p90_seconds, ratio, sample_size, slow, steps[]}` (steps alike, plus `number`) and `slow[]`: `{kind: job|step, job, step?, number?, elapsed_seconds, p50_seconds, ratio}`, `[]` when nothing ran slow; `ratio` is null when p50 is 0s. Jobs and steps are judged against the green jobs of the same sampled runs: jobs by full name (matrix legs and reusable-workflow jobs are their own), steps by job and name with pinned action refs (`Run owner/action@<ref>`) dropped so a Dependabot bump keeps the baseline. A slow step must also be 5s over its median (30s for jobs). `slow[]` never changes `status` or the exit code. Durations are whole seconds; GitHub's timestamps have one-second resolution.

- **Baseline.** The last `window` (default 20, `pace_window` / `HOUND_PACE_WINDOW` / `--window`, 5-100) successful first attempts of the same workflow, on the same branch, with the same event as the judged run. Matching the event keeps job sets comparable: a `push`-only deploy leg never inflates a `pull_request` baseline, and a slow `schedule` run never sets the `push` one. Below 5 samples the baseline widens to the same event on any branch (`baseline_branch: null`), which is what gives a young PR branch a baseline: `pull_request` runs carry the PR's head branch, so the default branch has none of them. The judged run is never part of its own baseline; one spare sample keeps the window full when it is left out. Re-run attempts are not sampled: they re-execute only some jobs.
- **Statistics.** Nearest-rank p50 and p90. A duration is slow when it is past p90, at least 1.5x p50, and at least 30s over p50. `eta_seconds` is p50 minus elapsed (0 once past the median) and is set only for `running`. Queue time (`created_at` to `run_started_at`) is reported as `queued_seconds` and never counted as slowness.
- **`status`** is the field to branch on: `on_pace` | `running` | `overrun` (still running, already slow) | `slow` | `insufficient_data` (fewer than 5 samples: nothing is estimated) | `not_comparable` (queued or waiting, a re-run attempt, or a finished run that did not succeed; `run.reason` says which) | `error`.

Pace exit codes: `1` for `slow` or `overrun`, `3` for `running` within the baseline, `2` typed `error: {kind, message}`, `0` for `on_pace`, `insufficient_data` and `not_comparable`.

The API budget is pinned: one call to find the target (none with `--run` beyond the run itself), then `ceil((window + 1) / 100)` history-list calls (one spare sample, so the judged run can leave its own baseline and a full window remains), plus as many again when the baseline widens. Jobs and steps (`jobs[]`, `slow[]`) cost the judged run's job listing plus exactly `window` more, one per sampled run other than the judged one (a listing is one call per 100 jobs); `--no-steps` skips them. Pace never calls the workflow-run `timing` endpoint or any billing or usage endpoint. `pace = false` turns off the TUI's Pace annotations and their requests; the verb, asked for by name, still answers.

Rehearse deterministically with `--fake-scenario paced`: the default target is a running run (exit `3`), `--run 30433599` ran slow (exit `1`), `--run 30433598` is on pace, `--branch fix/parser` widens to `pull_request` runs on any branch, and `--run 30433578` is a re-run attempt (`not_comparable`).

## Workflow State (workflows)

"My cron workflow stopped running" has a one-field answer: scheduled workflows are disabled automatically after 60 days of repo inactivity (`disabled_inactivity`), and the only sign is a state field buried in the web UI. The `workflows` verb surfaces it and flips it back.

```bash
gh hound workflows --no-tui --json                       # list every workflow + state
gh hound workflows --enable <id|path> --no-tui --json    # wake it ("back on duty.")
gh hound workflows --disable <id|path> --no-tui --json   # muzzle it
```

Envelope (`$defs.workflows_result`): `{repo, workflows: [{id, name, path, state}]}`. Toggle attempts add `accepted` plus either `toggled: {target, action, state}` (the landing state — `active` after enable, `disabled_manually` after disable, derived rather than re-fetched) or the typed `error: {kind, field?, message}` refusal.

State is an **open string**. Documented values: `active`, `disabled_manually` (muzzled by hand), `disabled_inactivity` (asleep after 60 quiet days), `disabled_fork`, `deleted`. Unknown future values pass through verbatim — branch on the ones you know, never reject the rest.

Toggle rules agents can rely on:

- The selector is what the API accepts: a **numeric workflow id or the workflow file path/name** (`ci.yml`, `.github/workflows/ci.yml`). Display names refuse as `validation` (field `workflow`) before any write — resolve names from the list you already have.
- The list is one API call; a toggle is **exactly one** API call (no lookup, no state re-fetch). Toggles are paced through the same one-per-second mutation limiter as `rerun`/`cancel`.
- Toggling is only valid between `active` and `disabled_manually`/`disabled_inactivity`. `disabled_fork` and `deleted` cannot be toggled — the API refusal comes back typed.
- Exit codes: `0` ok (list or accepted toggle), `2` anything else with `error.kind` one of `validation | permission | conflict | rate_limit | network | unknown`. Exit `1` and `3` are never returned by this verb.

Rehearse deterministically with `--fake-scenario green` (the fake fleet covers all five documented states) or `--fake-scenario api_error` (typed `network` refusal).

## JSON Contract

The JSON schema lives at `internal/render/testdata/schema.json` (`diagnostic` on the top-level runs result, mutation envelope under `$defs.mutation_result`, approvals envelope under `$defs.approvals_result`, queue verdict under `$defs.queue_result`, regression verdict under `$defs.diff_result`, caches envelope under `$defs.caches_result`, workflows envelope under `$defs.workflows_result`, pack stream under `$defs.watch_group_event` / `$defs.watch_group_summary`, flake verdict under `$defs.flakes_result`, pace verdict under `$defs.pace_result`); the canonical failure fixture lives at `internal/render/testdata/failure.golden.json`.


Each run includes:

- `id`, `workflow`, `run_number`, `event`, `head_branch`, `head_sha`.
- `status`, `conclusion`, `created_at`, `html_url`.
- `actor` (who started the run) and `triggering_actor` (who started its latest attempt — different after a re-run by someone else). Both are always present; an empty string means GitHub reported none.
- `failed[]` entries with `job`, `step`, `exit_code`, `annotations[]`, `log_excerpt`, and — when the job log has repeating lines — `repeats[]`.
- On a red run, `verdict` says why it is red and `reason` names the cause. A verdict that needs job details is absent when those details are unavailable. `conclusion` stays exactly as GitHub reports it.
- A `runs` listing fully triages the newest five red runs on the page that need job details by default. Runs already classified as `never_ran` from their run fields keep their verdict and use no slot. Adjust the limit with `runs --triage N`, `HOUND_TRIAGE_LIMIT`, or `triage_limit` in config. Red runs past that limit carry `triage: "skipped"` and an empty `failed[]`. Follow their `triage_command` to inspect an exact run, which always gets full triage. `--triage 0` skips all listing triage.

| `verdict` | `reason` | Means | Agent action | Exit |
|---|---|---|---|---|
| `code` | — | a job ran and a step failed | fix the code from `failed[]` | `1` |
| `never_ran` | `awaiting_approval` | held until a write collaborator approves it (`action_required`) | wait, or tell a maintainer | `3` |
| `never_ran` | `approval_missed` | a fork PR run held for approval, ended red when its PR closed | nothing to fix | `1` |
| `never_ran` | `blocked_by_policy` | a `startup_failure` on `pull_request_target`: most likely blocked by the repo's Actions event policy (GitHub's default for public repos from 2 Dec 2026) | report: allow it in an event policy, or move the workflow to `pull_request` | `1` |
| `never_ran` | `could_not_start` | any other `startup_failure`: an invalid workflow file or a blocked action | check the workflow file at `head_sha` | `1` |
| `never_ran` | `no_job_ran` | red with no job that ran or failed, cause unknown (not a fork PR) | open `html_url` | `1` |
| `infra` | `runner_lost` / `killed` / `disk_full` | every failing job ran but its runner failed: lost communication or shutdown, exit 137 (usually out of memory), no space left | rerun; do not edit code | `1` |

`failed[]` is empty for every `never_ran` run. GitHub does not expose the text it shows on the run page for a blocked or unstartable run (not in REST, GraphQL or `gh run view`), so hound names the reason from the event and conclusion and never quotes it. Jobs are read for the attempt the run shows (a re-run that began meanwhile is not taken for it), and a job that failed without a runner (no matching label) makes the run `code`: its annotations explain it. A run held for approval exits `3` only when nothing else listed needs action: one code failure beside it still exits `1`.

Empty branch-scoped results can include top-level `diagnostic` with `kind`, `scope`, `message`, and `next_commands[]`. The currently documented kind is `target_mismatch`.

`runs --run <id>` narrows the listing to one run (any branch); add `--attempt <n>` to triage a specific attempt's jobs and logs -- the forensics path for failures that were later re-run to green. `--attempt` requires `--run` (exit `2` otherwise).

`log_excerpt` strips runner timestamps. When the parser finds a failure window, the excerpt starts on the same log line as the TUI and keeps diagnostics such as file locations and compiler errors. If only the runner's exit marker identifies the failure, the window uses the preceding output from that step and skips common make and lint boilerplate. Repeating rows inside the window can appear as a `⋯ <summary> · N lines hidden (La–Lb)` marker. Without a detected failure window, the excerpt uses the log tail and reaches back for context when folding repeats.

`repeats[]` (optional, up to 5, largest first) lists the folded runs of the whole job log: `start_line`, `end_line`, `cycles` (0 when a few lines recur in any order), `block_lines`, `hidden_lines`, `from`/`to` (wall-clock span, when the lines carry times) and `summary`. Line numbers are the job log's, after `##[endgroup]` lines.

Runs include `artifacts[]` (`id`, `name`, `size_in_bytes`, `expired`, `expires_at`, `created_at`, `digest`) only when `--artifacts` is passed; the default runs path makes zero artifact API calls (with the flag, expect paginated artifact-list calls per run). The `artifacts` command lists a run's artifacts (defaults to the latest run on the selected branch) and `--download <name|id>` extracts the zip into `<dir>/<artifact-name>/` (`--force` to overwrite). Expired artifacts are rejected before any network call. Download URLs are never emitted: the API's signed links are short-lived secrets. The `artifacts` command exits `0` on success and `2` on any error (including expired artifacts); it never exits `1` or `3`.

The failure object is the stable agent contract. Agents should not screen-scrape the TUI or parse raw GitHub logs when this object is available.

### Caches (the kennel)

"CI got slow" is often "the cache got evicted." `caches` lists the repo's Actions caches with the usage header agents need to do gauge math: `usage` carries `active_size_in_bytes`, `active_count`, and `cap_bytes` — the repo's configured storage limit from the cache storage-limit endpoint, falling back to the documented 10 GB default when the host doesn't expose it. Each `caches[]` entry: `id`, `key`, `ref`, `size_in_bytes`, `last_accessed_at`, `created_at`. Eviction lags, so `active_size_in_bytes` can legitimately exceed `cap_bytes`.

Deletion uses unambiguous flags because numeric cache keys are legal: `--delete-id <id>` evicts one cache; `--delete-key <key> [--ref <ref>]` evicts every cache with exactly that key — the API matches complete keys, so the same key cached on several refs deletes together unless `--ref` narrows it — and reports `deleted.deleted_count`. (Only the list form's key filter prefix-matches.) Exit codes follow the global contract: `0` deleted (or list rendered), `2` anything else. On exit `2` the envelope still writes with `deleted.accepted: false` and a typed `error: {kind, message}` where `kind` adds `not_found` (no cache matched) to the mutation taxonomy. Deletes are paced at one per second through the same serial queue as every other mutation. The schema lives under `$defs.caches_result` in schema.json.

The default `runs` path makes zero cache API calls; the kennel is only sniffed on the explicit verb or TUI screen.

Triage degrades per job instead of failing the listing: when a job log has expired or cannot be fetched, `log_excerpt` is empty and `exit_code` falls back to `1`, but the failure entry itself — `job`, `step`, `annotations[]` — is always present for every failed job.

## Deterministic Verification

For local tests and docs, use fake scenarios:

```bash
./bin/gh-hound runs --no-tui --json --fake-scenario green
./bin/gh-hound runs --no-tui --json --fake-scenario failure
./bin/gh-hound runs --no-tui --json --fake-scenario pending
./bin/gh-hound runs --branch release/v1 --no-tui --json --fake-scenario empty
./bin/gh-hound runs --no-tui --json --fake-scenario api_error
./bin/gh-hound watch --json --fake-scenario failure
./bin/gh-hound runs --all --no-tui --json --fake-scenario never_ran
```

Accepted aliases: `ok`, `green`, `success`; `failure`, `failed`, `failing`; `pending`, `running`, `in_progress`, `queued`; `api_error`, `network_error`, `rate_limited`; `waiting`, `gated`. The `regression` scenario seeds a deterministic last-green → first-red boundary for `diff`; `pack` seeds the staggered multi-run group for `watch --group`; `flaky` seeds attempt flips and a retry-masked step for `flakes`; `paced` (alias `pace`) seeds a Pace baseline for `pace`; `never_ran` seeds a fork-heavy repo with every `verdict` and `reason` through real triage (use `--all`: the fork runs live on their own branches).

## Guardrails

- Do not emit credentials, headers, token-bearing URLs, or raw authorization metadata.
- Prefer server-side filtering flags over local post-processing.
- Use JSON for automation; Markdown/XML are presentation/export formats.
- Treat exit code `1` as an actionable CI failure, not a CLI infrastructure failure.
