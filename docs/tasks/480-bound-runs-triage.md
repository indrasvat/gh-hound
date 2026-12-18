# Task 480 — Bound runs triage (#88)

A 30-run failure listing can read jobs, full logs, and annotations for every run. The issue recorded 54.89 seconds and 205 requests on the shux repository.

## Decisions

- Select the newest five red runs that need job details by creation time by default. Use run ID to break ties and preserve the listing's display order.
- Expose the limit through `triage_limit`, `HOUND_TRIAGE_LIMIT`, and `runs --triage N` in increasing precedence. Zero disables list triage.
- Emit `triage: "skipped"` and `triage_command` for older red runs. Preserve GitHub's conclusion, any verdict available from the run fields, and an empty `failed[]`.
- Keep full triage for an exact run and its selected attempt.

## Verification

- [x] Reproduce 30 job listings and 30 log fetches with the fake backend on the base code.
- [x] Cover the five-run default, config precedence, zero limit, newest-first selection, and exact-run excerpts and annotations.
- Measure the same failure listing on shux against both builds. The branch must finish under 10 seconds within 40 requests on three trials.
- Pass the repository CI gate and publish before/after evidence.

## Found Along The Way

The existing verdict fixture needs a larger explicit limit to test every verdict on one page. The new default intentionally omits job-derived verdicts outside the triage budget.

The review found that held and unstartable runs crowded older job failures out of the budget. Run-field verdicts now need no slot or follow-up command.
