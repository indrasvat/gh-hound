# JSON shape

Top level: `repo`, `branch`, `runs[]`, optional `diagnostic`. Each run: `id`, `workflow`, `run_number`, `event`, `head_branch`, `head_sha`, `status`, `conclusion`, `actor`, `triggering_actor`, `created_at`, `html_url`, `failed[]`.

`--actor @me` resolves the login your token authenticates as; if it cannot, the command exits `2` with the reason instead of listing everyone's runs — fix auth or pass `--actor <login>`. `--actor` with `--run` exits `2` (`--run` always shows that run).

`diagnostic` appears only for actionable empty listings. For `target_mismatch`, branch on `kind`, read the human `message`, and execute one of `next_commands[]` instead of silently stopping.

Each `failed[]` entry has `job`, `step`, `exit_code`, `annotations[]` (`path`, `line`, `level`, `message`), `log_excerpt`, and optional `repeats[]`. The excerpt uses the same opening log line as the TUI's detected failure window and omits runner timestamps. When only the runner's exit marker identifies the failure, the excerpt shows useful output from that step. Repeated rows can appear as `⋯ <summary> · N lines hidden (La–Lb)`. The `repeats[]` fields describe repeats across the job log (`start_line`, `end_line`, `cycles`, `block_lines`, `hidden_lines`, `from`, `to`, `summary`).

Artifacts: `gh hound artifacts` lists `{id, name, size_in_bytes, expired, expires_at, digest}` for a run (latest on branch when `--run` omitted); `--download <name|id>` extracts into `<dir>/<artifact-name>/` and reports `downloaded.path`. Exit `0` success, `2` any error (expired artifacts are refused before download). Add `--artifacts` to `runs` for per-run artifact metadata (opt-in: paginated artifact-list calls per run, usually one).

Caches: `gh hound caches` reports `usage` (`active_size_in_bytes`, `active_count`, `cap_bytes` — the repo's configured storage limit, 10 GB by default; usage can exceed it because eviction lags) plus `caches[]` (`id`, `key`, `ref`, `size_in_bytes`, `last_accessed_at`, `created_at`). When CI suddenly slows, check the kennel: usage near `cap_bytes` means LRU eviction is thrashing your keys. Evict with `--delete-id <id>` or `--delete-key <key> [--ref <ref>]` (reports `deleted.deleted_count`). Exit `0` deleted or listed, `2` anything else with typed `error.kind` (`not_found` when nothing matched). The default `runs` path never touches the cache API.

`runs` fully triages the five newest red runs per page that need job details by default. Runs whose run fields establish `never_ran` use no slot. Set `runs --triage N`, `HOUND_TRIAGE_LIMIT`, or config `triage_limit` (0–100). A red run past that limit has `triage: "skipped"` and an empty `failed[]`. Follow `triage_command` for full triage of that run through `runs --run <id>`.

Triage degrades per job. When a job log has expired, `log_excerpt` is empty and `exit_code` falls back to `1`. Every failed job still carries `job`, `step`, and `annotations`. On a red run with empty `failed[]` and neither `triage` nor `verdict`, fall back to `html_url` because job details could not be listed.

## Why a red run is red

A red run carries `verdict` when run fields or triage establish one and, unless it is `code`, a `reason`. `conclusion` stays GitHub's. Branch on these before touching code:

| `verdict` / `reason` | What happened | Do |
|---|---|---|
| `code` | a job ran and a step failed | fix it from `failed[]` |
| `never_ran` / `awaiting_approval` | held until a write collaborator approves it; exits `3` when nothing else needs action | wait, or ask a maintainer to approve |
| `never_ran` / `approval_missed` | a fork PR run held for approval, ended red when its PR closed | nothing to fix |
| `never_ran` / `blocked_by_policy` | most likely `pull_request_target` blocked by the repo's Actions event policy (GitHub's default for public repos from 2 Dec 2026) | report: allow it in an event policy or move the workflow to `pull_request` |
| `never_ran` / `could_not_start` | other `startup_failure`: invalid workflow file or a blocked action | check the workflow file at `head_sha` and the Actions policy |
| `never_ran` / `no_job_ran` | red, no job ran, cause unknown | open `html_url` |
| `infra` / `runner_lost`, `killed`, `disk_full` | the runner failed (lost, exit 137, disk full) | rerun; do not edit code |

`failed[]` is always empty for `never_ran`. Never rerun a `never_ran` run hoping it passes: it cannot start until a person or a setting changes. Rehearse with `--fake-scenario never_ran --all`.

## Empty listings

Runs are scoped to the current git branch by default. An empty branch-scoped `runs[]` can be a target mismatch, especially for release, tag-push, or branchless workflows. If the top-level `diagnostic.kind` is `target_mismatch`, follow `diagnostic.next_commands[]`: widen with `--all`, pass `--branch <ref>`, inspect `--run <id>`, or use `watch -R owner/repo --group --run <id> --timeout 10m` for a bounded await. Do not conclude CI is absent until you have tried one of those target-correcting commands.

## Schema

The JSON schema lives at `internal/render/testdata/schema.json` in the gh-hound repo; the mutation envelope is under `$defs.mutation_result`, the approvals envelope under `$defs.approvals_result`, the queue verdict under `$defs.queue_result`, the regression verdict under `$defs.diff_result`, the caches envelope under `$defs.caches_result`, the workflows envelope under `$defs.workflows_result`, the pack stream under `$defs.watch_group_event` / `$defs.watch_group_summary`, the flake verdict under `$defs.flakes_result`, and the pace verdict under `$defs.pace_result`.
