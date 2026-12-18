# gh-hound Visual Contract

Source of truth: `docs/gh-hound-design.html`. Re-read the matching mock before editing any screen and again before marking it done.

## Screen Refs

| Ref | Screen | Implementation Requirement |
|---|---|---|
| ⓪ | welcome/version | ANSI Shadow `HOUND` banner; ok-to-info-to-fg gradient; tagline; first-run cards; emoji-free |
| ① | all_green | green summary band (`ok-tint`); large success glyph; dim recent rows with an Actor column right-aligned beside Age (header and rows share one column math); with Pace on, a slow row carries `↑ 9m31s` in warn at the label's right edge and the latest-run line reads `↑ 9m31s · success`; footer biases watch and dispatch |
| ② | runs_list | focused panel; breadcrumb; rate/cache/live header (`@login` appears only once the authenticated identity resolves — never the git author); selected row uses surface-2 fill plus green left bar; columns `# · Status · Workflow / detail · Actor · Event · Duration · Age` from one column spec shared by header and rows; Actor is `@login` (bots verbatim, long logins truncate with `…`, missing shows dim `unavailable`); when Workflow / detail would drop under 32 cells Duration yields first, then Event — Actor and Age always stay; f cycles the `status:` token (failure → in_progress → success → none) and keeps every other token; the Duration cell is the run's real duration (`38s`, `4m05s`, `1h05m`), and with Pace on a running run reads its time left from the workflow's recent green runs in run colour (`3m left`, `<1m left`, `~1h left`, `due` once past its median) and a run that took meaningfully longer than usual reads `↑ 9m31s` in warn; a running run without an estimate shows its elapsed time and a queued one `queued`, in info; where Duration is dropped, a row with time left or a slow flag carries it right-aligned inside the label column, which truncates first; `p` toggles Pace for the session; the summary line `N failing · N running · N passed` counts as running only unfinished rows a fetch returned within three polls (five minutes at least), and shows the rest as `N stale` |
| ②b | runs_list (filter) | `/` opens a surface-shaded input under the column header: ok `/` prompt, fg query text, ok block cursor, dim italic `Filter runs…` placeholder when empty; pre-filled with the applied query. A dim hint row follows: `actor:@me · actor:login · status:failure · branch:main · event:push`, cut from the right so actor examples survive narrow widths; an invalid query replaces the hint with a fail-coloured reason and nothing is applied. Applied summary (not editing): `/<query>` in info, `→ @login` when `actor:@me` resolved, then dim `· N runs` (server-only query, `N+` when more pages exist) or `· N of M loaded` (text search over loaded rows) and `· Esc clear`. Empty result: `No runs match <query> on <scope>.` plus `/ edit · Esc clear`. A failed filter load or `@me` resolution shows a fail-coloured reason with `actor:<login> still works` (for `@me`) instead of rows — never the unfiltered list |
| ③ | detail | breadcrumb row carries right-aligned attribution `Started by @alice · Attempt 2 · Re-run by @bob` (attempt only after the first, `Triggered by` when a first attempt's triggering actor differs, `actor unavailable` when missing), wrapping to its own row when both do not fit; side-by-side jobs and step timeline; failed step gets fail-tinted fill plus fail left bar; Tab moves focus across jobs, steps, and artifacts; artifacts block lists name, size, and expired badge with selected-row fill; a running job or step reads its elapsed time in whole seconds (`41s`, `12m40s`), `queued`/`waiting` by status (GitHub stamps `started_at` on queued jobs too), a job with no steps yet `waiting for a runner · steps appear once it starts`, a live run opens on its running job at the step it is on, and a finished one GitHub never timed `—`; while the run goes its jobs refresh on the poll tick; `l`/`⏎` on a running job toast `log not ready · w follows its steps · bdd is still running` instead of fetching; durations are whole seconds (`0s`, `18s`, `2m14s`); with Pace on, a slow job, matrix leg or step reads `↑ 18s` in warn (past p90, at least 1.5× p50, and at least 30s over it for jobs, 5s for steps), the steps pane header reads `p50 1m30s · 2m14s` once the job has 5 green samples, and the focused step gets one dim line under the steps — `pace ↑ 18s vs p50 6s · p90 10s · 3.0× · 20 runs · fix/parser`, `pace thin trail · 2 green runs · needs 5 for an estimate`, or `pace no trail · not in the last 20 green runs` — paid for from the steps height budget (none for failed, skipped or queued work); the hint line ends `· p pace` |
| ③c | detail (artifact downloads) | download confirm shows the absolute destination on its own line; the row's right edge carries the lifecycle (shared-spinner glyph + live byte count while transferring, `extracting…`, green ✔ + file count when done, red ✗ failed); header gains a `· N ✔` chip; the selected downloaded row grows a dim `↳ <abs path> · o open · y copy path` subline and the hint line flips to `o open folder · y copy path · d re-download` (o/y keep browser/copy-URL meanings everywhere else); a pre-existing destination raises an overwrite confirm naming the path, and cancelling restores the row's prior state |
| ③b | detail (waiting run) | Deploy gate panel above artifacts: per environment the ◫ glyph, approvability ("you can open this gate" in ok / "not yours to open" in warn), wait timer, and reviewers right-aligned |
| ④ | failure | breadcrumb header; annotations first; de-noised colored error window with the count of excerpt lines on screen of the grouped total (`4 of 1,587 lines`) and expand affordance |
| ⑤ | watch | streaming badge (a finished run shows its conclusion instead, and no cancel); follow marker; completed steps colored; active step shows running cursor and append-only tail; jobs without a log named on dim lines, status first (`log expired · build`, `log not available yet · test`); while the run goes, each unfinished job reads as its current step and that step's elapsed time (`⠹ bdd › 29 Run tests 12m40s`, `◌ report queued`), running jobs first, as many as the rows the log tail leaves (then `+N more jobs not finished`), above a dim `GitHub serves a job's log once it finishes · step progress until then` — GitHub has no API for a running job's log; with Pace on, the header follows the elapsed clock with `· 4m left`, `· due`, or `· ↑ overrun` (a finished slow run `· ↑ slow`) |
| ⑤b | watch_board (the hunt) | aggregate header `the hunt: N running · N home · N lost`; scent + follow state right-aligned; one row per run (glyph, workflow, #, state, fixed-width elapsed); header and rows share one column math; cursor bar; follow-worst pins the cursor to the first lost/running row; with Pace on, a running row's State reads its time left (`4m left`) or `↑ 6m40s` in warn, and the headline gains `· all home in ~4m` only when every unfinished run (queued and waiting too) has an estimate |
| ⑥ | log | line-number gutter padded to the widest line number (min 3 digits); fold rows with an ok `▸`/`▾`; search hits tinted (no prefix, the gutter never moves), the current hit a stronger tint with a warn line number; a committed search's header ends `· ⎋ clear` and esc clears it before leaving; ANSI plus syntax accents; decorative scrollbar; t opens a time-jump input (header echoes t→HH:MM:SS until the jumped-to line leaves the screen); scrolling moves by visible rows and a view near the end fills the screen; w wraps long lines onto dim `↪` continuation rows |
| ⑥b | log (compact) | opens compact when the log has repeats (`log_compact`); repeat folds are distinct from group folds: an info-tinted band, info `⋯` marker (`▾` when opened), bold info shape `×720 2-line block` (or `K recurring lines` for any-order repeats), fg-soft summary `· 16:12:11 → 18:12:02 · 3 changing ids`, and a dim right-aligned `1,436 lines hidden` (`1,436 lines` once opened); gutter = first hidden line, the summary truncates with `…`, the hidden count never does, `⚠ N error-like inside` in fail; runs hiding fewer than 5 lines stay as lines; header `log · compact · 1,446 lines folded in 2 places` (`· compact` appended after search/jump echoes), title bar `1,448 lines → 13 rows`; c toggles full/compact keeping the top line, `]`/`[` jump to the next/previous repeat fold, z/Z close/open groups and repeats, search/time jumps open the fold they land in; a log with nothing to fold keeps today's header and c shows a `nothing to fold` toast; footer hints drop by priority at narrow widths and `⎋ back` never drops |
| ⑦ | toasts_dispatch | toast layer over the base (undimmed: toasts do not block, unlike the mock's dimmed toast screen) and dispatch form with typed inputs |
| ⑧ | palette | centered overlay over the dimmed base; prompt row; filtered list; selected row surface-2 fill plus green left bar |
| ⑨ | approvals | deploy-gate overlay over the dimmed runs screen: env multi-pick rows ([x]/[ ]/[-] checkboxes, ◫ glyph, reviewers line), comment line with documented default, notice line for refusals; opened by A on a waiting run after the shared "checking the gate" load |
| ⑩ | help | three-column contextual keymap; legend; Canvas/Layer overlay over the dimmed base. Every modal (help, palette, confirm, time-jump, approvals) keeps the screen behind it visible, dimmed after the mock's `.dimbg`: every colour 46% of the way from the theme background, then `saturate(.65)`; plain text a neutral grey; its rows keep their columns either side of the box |
| ⑪ | diff (the trail) | hound verdict line; ✔ last-good / ✗ first-bad boundary summary with attempt note; suspect rows with aligned sha/author/subject columns, selection bar, long-subject ellipsis; inconclusive state hints at diff_max_pages |
| ⑫ | caches | kennel header `kennel: 7.2/10 GB · N caches`; pressure gauge colored ok (<50%), run (50–90%), fail (>90%); past 90% the warn line `kennel's almost full — GitHub starts evicting at 10 GB.`; sortable key/ref/size/last-used table with selected-row fill; `/` filter line; empty state `the kennel's empty — nothing cached on this repo.`; delete confirms lead with the match count |
| ⑭ | flakes (the scent check) | hound verdict line colored by status (run-amber flaky, fg suspect, ok clean, dim thin trail); per-job score line `~ build · score 1.00 · flaky · 2 flips · 2 masked retries`; evidence rows with selection bar and run-number/kind/detail columns; failure screen grows the flake panel below the excerpt — focused pane marked with the selection bar, tab toggles, j/k drives the focused pane, enter on evidence opens that run; runs rows badge known flakers with `~` inside the label column |
| ⑭b | flakes — clean (`flakes-clean` fixture) | the fresh-scent state: ok-green verdict header and a single dim `N runs sniffed on <workflow> · nothing wobbled.` line, no evidence. Unreachable in the flaky fake scenario (it always flips), so this fixture is the only lens on the clean branch |
| ⑬ | workflows (the pack) | one row per workflow: name, file, themed state badge (✔ active, ◌ asleep, ⊘ muzzled, ⊘ fork-disabled, ✗ deleted; unknown states verbatim with ◇); header columns share the row width math; e toggles only toggleable states (confirm-gated); fork-disabled/deleted carry a why-line instead of the toggle |
| ⑮ | queue (GitHub queue) | read-only concurrency diagnostics opened by `:queue`; hound verdict line names `blocked`, `not_concurrency`, `inactive`, `listed`, or `unsupported`; blocked rows use ◌ info for the target and ⠹ run for the holder; 80x24 is single-column, 120x40 keeps selected-member detail visible, 200x60 adds only useful diagnosis columns; no ambient runs-list chips in v1; 100-member overflow scrolls or summarizes without layout corruption |

## Theme Tokens

| Theme | Token | Hex |
|---|---|---|
| bramble | bg | #0E0F0C |
| bramble | bg-elev | #141512 |
| bramble | surface | #1B1D17 |
| bramble | surface-2 | #24271E |
| bramble | line | #2E3227 |
| bramble | line-2 | #3D4233 |
| bramble | dim | #6B7060 |
| bramble | subtle | #8C9179 |
| bramble | muted | #AEB39B |
| bramble | fg-soft | #CFCDBB |
| bramble | fg | #EAE8D9 |
| bramble | ok | #4FD37A |
| bramble | ok-deep | #2E8E55 |
| bramble | fail | #E2564B |
| bramble | run | #E0A33E |
| bramble | info | #6E9CB5 |
| bramble | warn | #E8895A |
| bramble | neutral | #6B7060 |
| bramble | term-bg | #0B0C0A |
| bone | bg | #EFEDE1 |
| bone | fg | #23241C |
| bone | ok | #1F9E55 |
| bone | fail | #C24033 |
| bone | run | #B57A1E |
| bone | info | #3E7491 |
| bone | warn | #C2632F |
| bone | neutral | #8A8773 |
| bone | term-bg | #1B1D17 |
| bramble | ok-tint | #142318 |
| bone | ok-tint | #D6E3D0 |
| bramble | run-tint | #2B2118 |
| bone | run-tint | #E6DCC4 |
| bramble | run-tint-strong | #4C371E |
| bone | run-tint-strong | #DECAA7 |
| bramble | fail-tint | #281312 |
| bone | fail-tint | #E9D5C9 |
| bramble | info-tint | #141C21 |
| bone | info-tint | #DADED7 |

Bone is the light theme: it assumes a light terminal background, so Bone visual QA sets one before capturing, foreground and background both (OSC 10 and 11) as a light terminal does. Without truecolor the fills come from the terminal's palette: xterm-256 indices at 256 colours, none at 16, where the cursor bar marks the selection. `ok-tint` is the all-green band fill; `run-tint` a log or excerpt search hit, `run-tint-strong` the current hit, `fail-tint` a failed step's row, `info-tint` a folded repeat.

Semantic mapping: success uses `ok`; failure uses `fail`; in-progress uses `run`; queued/pending/waiting uses `info`; action-required/timed-out uses `warn`; cancelled/skipped/stale/neutral uses `neutral`. A red run's verdict overrides its conclusion colour: never ran uses `warn` while it waits on a person and `neutral` otherwise; infra uses `info`.

## Glyphs

All glyphs are text presentation only. Do not append emoji variation selectors. The HTML mock uses `⎇` for branch and the shux snapshot font chain must render it without tofu before visual QA passes.

| Name | Glyph |
|---|---|
| success | ✔ |
| gate (waiting run) | ◫ |
| failure | ✗ |
| startup_failure | ✗ |
| never_ran (verdict) | ∅ |
| infra (verdict) | ↯ |
| in_progress | ⠹ |
| queued | ◌ |
| cancelled | ⊘ |
| skipped | ⊝ |
| action_required | ▲ |
| timed_out | ⧗ |
| neutral | ◇ |
| selection_bar | ▌ |
| branch | ⎇ |
| breadcrumb | › |
| fold_open | ▾ |
| fold_closed | ▸ |
| prompt | ❯ |
| rerun | ↻ |
| slow | ↑ |
| dispatch | ▶ |
| enter | ⏎ |
| escape | ⎋ |
| flake badge | ~ |

`↑` also counts rows scrolled out of view in the palette and time-jump overlays (`↑ 3`), always followed by a number; beside a duration it is the Pace slow flag.

## Footers

Footer text must be generated from keymap data, not copied into renderers.

| Screen | Footer |
|---|---|
| welcome | ⏎ continue · ? help · q quit |
| all_green | j/k move · s scope · ⏎ open · w watch · D dispatch · / filter · ? help |
| runs_list | j/k · s scope · ⏎ open · r rerun · x cancel · l log · w watch · f status · / filter · ? |
| runs_filter | ⏎ apply · ⎋ cancel · ctrl+u clear |
| detail | ⏎ expand · w watch · r ↻ rerun job · R rerun failed · x ✗ cancel · ⎋ back · ? |
| detail_never_ran | o browser · y copy URL · ⎋ back · ? |
| failure | R rerun failed · r rerun job · l full log · o browser · y copy excerpt · t timestamps |
| watch | x ✗ cancel · f follow · d debug · ⎋ detach |
| watch_pending | ⎋ back |
| watch_done | t timestamps · f follow · d debug · ⎋ detach |
| watch_board | j/k move · ⏎ drill in · f follow worst · x ✗ cancel · ⎋ back |
| log | j/k scroll · g/G ends · / search · t time · n/N match · z/Z fold · c compact · ]/[ repeats · w wrap · ⎋ back |
| log_search | type to search · ⏎ find · ⎋ cancel |
| dispatch | ⏎ run · ⇥ next · ⎋ cancel |
| diff | j/k move · ⏎ first bad · o compare · ⎋ back |
| flakes | j/k move · ⏎ open run · ⎋ back |
| caches | j/k move · s sort · / filter · d dig up · D dig up key · ⎋ back · ? |
| caches_filter | type to filter · ⏎ apply · ⎋ clear |
| workflows | j/k move · e wake/muzzle · o browser · ⎋ back |
| queue | j/k move · ⏎ open run · y copy JSON · ⎋ back · ? |
| palette | workflows · watch · diff · theme |
| help | : palette · ? close · ⎋ close |
| toasts | ⎋ dismiss · g dismiss all · r retry · ? help |
| startup | ctrl+c quit |
| approvals overlay | j/k move · space pick · y open gate · n keep shut · c comment · ⎋ close |

The toasts footer drops `r retry` when no visible toast can retry. At 80 columns the runs footer drops `s scope` first, then `f status`, `w watch` and `l log`; `/ filter` and `?` never drop.

The failure footer drops `o browser` first when space is tight. Failure annotations use ▲ in warn for warnings, ◇ in info for notices, and ✗ in fail for failures. Repeated annotations share a row and workflow-command annotations omit the synthetic `.github` location. The failure excerpt and finished-watch tail hide runner timestamps by default, and `t` toggles them. A following finished watch fills the body with the newest log rows that fit.

## Breakpoints

| Geometry | Rule |
|---|---|
| 80x24 | single column; detail is full-screen push; keep status workflow number actor age (event and duration yield) |
| 120x40 | master-detail side-by-side; full runs columns |
| 200x60 | side-by-side with extra padding; full runs columns with a wider Actor |

## Visual QA Gate

For each screen at `80x24`, `120x40`, and `200x60`: verify alignment, color mapping, selection fill and bar, focus treatment, footer/keymap parity, overlay layering, no tearing, no clipped glyphs, and recognizable fidelity to the HTML mock.

## Loading States (the Task 220 invariant)

> **No keystroke may block on the network** — and neither may a poll
> tick. The UI repaints within 50ms of the keystroke (previous content
> dimmed, or a skeleton). If the fetch is still in flight after a 100ms
> grace window, the shared loading indicator appears. Every fetch is
> esc-cancellable and stale results are dropped.

The invariant extends to the periodic tick path: the runs list, a
live run's detail, the single-run watch, and the hunt board poll their resolvers in a
background goroutine (`tickPoll`), never inline in `Refresh`. A slow
poll therefore cannot stall the next keystroke. One poll rides at a
time; its result folds in on the following tick or keypress drain, and
a result whose route the user has left behind is dropped, never folded
into the wrong screen. These background polls are silent — no spinner,
the current data stays on screen until the fresh data quietly replaces
it (unlike keystroke-initiated loads, which show the dimmed/skeleton
treatment above).

There is exactly **one** loading indicator in gh-hound
(`internal/tui/loading.go` + `icons.SpinnerFrames`). A bespoke
per-screen spinner in any later change is a review-blocking defect.

| Surface | Loading treatment |
|---|---|
| live launch | the welcome banner paints first while the launch resolves. Enter shows the shared loading body (`picking up the scent`) if the next screen is still pending. Launches that skip welcome paint the loading frame first. Keys replay in order into the app and `ctrl+c` quits immediately. |
| runs reload (`f` `/` `G`) | previous rows dimmed; loading line below the summary |
| hunt board open (`w`) | rows seed instantly from the runs list; dimmed with the loading line below while the first hunt tick lands |
| detail open (`⏎`) | skeleton with run header + repo breadcrumb; loading line in the jobs pane |
| failure open | shared loading body |
| log open (`l`) | shared loading body with byte progress (`▰▰▱▱▱ 2.1 MB/4.8 MB`) when Content-Length is known |
| dispatch open (`D`) | loading line on the originating runs screen; route flips when resolved |
| diff open (`:diff`) | shared loading body (`picking up the scent`) on the trail screen |
| caches open (palette `caches`) | shared loading body (`sniffing the kennel…`); deletes reuse the slot (`digging it up…`) |

Palette note: `:` opens with the generic dispatch entry only — the
per-workflow `dispatch: <name>` items appear once the workflow cache
is warm (after the first dispatch open), because enriching on the
keystroke would violate the invariant.

Spinner: braille cycle (`⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏`), ~120ms/frame, run color;
labels are hound-voiced and passed per context. Fixture screens:
`runs-loading`, `detail-loading`, `failure-loading`, `log-progress`,
`caches`, `caches-pressure`, `caches-empty`.

Approvals: `A` on a waiting run fetches the gate list through the
shared loader (kind `approvals`, label "checking the gate") before the
overlay opens; the runs list shows the standard loading line meanwhile.
Waiting runs wear the ◫ gate badge in the status column and the summary
line advertises `◫ N gated · A review` only while one is on screen.
Approve and reject are both confirm-gated ("open the gate for …?" /
"keep the gate shut for …?"); verdict toasts: "gate's open." and
"gate stays shut.". Fixture screens: `runs-waiting`, `approvals`,
`detail-pending`.

Red runs that are not the code's fault (issue #85). A red run in which
no job ran wears ∅: warn while it waits on a person (held for
approval), neutral once nobody can act (approval missed, blocked by
policy, could not start, no job ran). Its Duration cell reads `approve`
(warn) or `missed` (neutral) instead of the gap between when GitHub
created and last updated it, and `—` for the other reasons, which the
label names in neutral (`Labeler · blocked by policy`). Where Duration
is dropped, `approve` and `missed` ride right-aligned inside the label
column like a Pace note. A run whose runner failed (lost runner,
exit 137, disk full) wears ↯ in info and names the cause in the label
in info. The summary counts red runs by who has to act: `1 failing ·
1 infra · 2 need approval · A approve · 4 never ran · 0 running ·
1 passed`, each extra count only when non-zero, `· A approve` only
while a held fork run is listed; over its budget an idle `0 running`
gives way first, then `running` and `passed`, then `A approve`; the
red counts and `G load more` never do. A red row whose jobs are not
read yet keeps ✗ and counts as failing until the background read
lands. The `/` text search also matches the verdict words a row shows
(`/missed`, `/policy`).

Detail of a run in which no job ran: the jobs pane reads "No job ran"
(a check run GitHub lists without steps or a runner is not a job), the
right pane is headed "Why this run never ran": a headline (warn bold
for waiting on a person or blocked by policy, fail for could not
start, fg-soft otherwise), subtle explanation lines, a dim `waiting 2h
· 2 runs held on this commit` for a held run, and `A approve and run`
(ok bold A) for a held fork run. An infra run's jobs pane ends with an
info `↯ runner lost · not the code`. The footer is `detail_never_ran`
once the jobs loaded empty (a failed load proves nothing and keeps
`detail`); its hidden job keys (`r R x X w l ⏎`) do nothing but an info
toast "no job ran · <headline> · no job to open, rerun, cancel or
watch". `A` first checks write access behind an info toast "checking
your access…" (no access: info toast "a maintainer has to approve
this", and for the rest of the session the summary drops `A approve`
and the held detail reads a dim "a maintainer with write access can
approve it"; a second `A` answers at once), then asks "approve N runs from @login's fork? their code will
run" (default No) for every run held on that commit from that fork, and
approves them behind an info toast "approving N runs…", never on the
key path and never cancelled by Esc (GitHub cannot take an approval
back, so its outcome always lands); a key that arrives as the confirm
opens does not answer it, and a second `A` while they run toasts "an
approval is still running"; from the detail view it returns to the
list, which reloads. A held run not from a fork gets an info toast "approve this one on
GitHub". `l` on a runs-list row in which no job ran toasts "no job ran
· <headline> · no log to open". `A` on a detail with nothing to approve
toasts "no gate here". The hunt board's State column is 15 cells, the
longest label GitHub gives (`startup_failure`, `action_required`).
Fixture screens: `runs-never-ran`, `approve-confirm`,
`detail-never-ran`, `detail-blocked`, `runs-startup`, `detail-startup`,
`watch-board-startup`.

## Render Hygiene (the flicker contract)

The TTY renderer diffs each frame against the previous one and flushes
the update as ONE write wrapped in synchronized-output guards
(`ESC[?2026h` … `ESC[?2026l`). After the first paint it never erases
the whole screen — `ESC[2J` between frames is the blank-flash flicker
this contract exists to prevent. Changed lines reposition absolutely,
erase their row (`ESC[2K`) and repaint — never erasing after a
full-width line, whose pending-wrap cell holds the frame's right border;
shrinking frames erase below (`ESC[J`) from the row after the frame; resizes invalidate the diff for one full repaint. The app
lives on the alternate screen with the cursor hidden.

Enforced three ways: renderer unit pins (`cmd/gh-hound/render_test.go`),
the `render_hygiene.sh` PTY stream audit in `make vqa` (scroll burst →
raw bytes → no 2J, guards present), and the tui-qa agent's mandatory
render-hygiene check.
