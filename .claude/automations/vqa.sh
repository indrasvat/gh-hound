#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$root"

if ! command -v shux >/dev/null 2>&1; then
  cat >&2 <<'MSG'
missing shux; install it before running VQA:
  curl -sSf https://shux.pages.dev/install.sh | sh
MSG
  exit 1
fi

bin="${BIN:-./bin/gh-hound}"
if [ "${SKIP_BUILD:-}" != "1" ]; then
  make build
fi
case "$bin" in
  /*) abs_bin="$bin" ;;
  *) abs_bin="$root/$bin" ;;
esac

screen_filter="${SCREEN:-all}"
case "$screen_filter" in
  all) screens=(welcome all_green all_green-pace runs runs-filter-input runs-actor runs-actor-error no-runs runs-waiting runs-flaky runs-pace runs-startup runs-cached-launch runs-never-ran approve-confirm rate_limit_toast detail detail-pending detail-startup detail-never-ran detail-blocked detail-pace detail-pace-thin failure failure-annotations failure-flaky watch watch-done watch-pace watch-board watch-board-startup watch-board-pace log log-compact log-compact-search dispatch dispatch-picker workflows diff diff-inconclusive flakes flakes-clean queue palette help approvals runs-loading detail-loading failure-loading log-progress rerun-confirm caches caches-pressure caches-empty) ;;
  overlays) screens=(dispatch palette help) ;;
  *) screens=("$screen_filter") ;;
esac

breakpoints=(80x24 120x40 200x60)
out_dir=".claude/automations/screenshots"
mkdir -p "$out_dir"

for screen in "${screens[@]}"; do
  assertion=".claude/automations/assertions/${screen}.json"
  if [ ! -f "$assertion" ]; then
    echo "missing assertion file: $assertion" >&2
    exit 1
  fi
  mkdir -p "$out_dir/$screen"
  for bp in "${breakpoints[@]}"; do
    cols="${bp%x*}"
    rows="${bp#*x}"
    session="hound-vqa-${screen}-${bp}-$$"
    runner="$(mktemp "${TMPDIR:-/tmp}/hound-vqa.XXXXXX.sh")"
    cat >"$runner" <<RUNNER
#!/usr/bin/env bash
set -euo pipefail
export TERM=xterm-256color
export COLORTERM=truecolor
export CLICOLOR_FORCE=1
unset NO_COLOR
sleep 0.25
if [ "$screen" = runs-cached-launch ]; then
  export HOUND_WELCOME=false
  exec "$abs_bin" __vqa-tui --scenario actors --cached-launch --latency 5s
fi
printf '\\033[?25l\\033[2J\\033[H'
"$abs_bin" __screen --screen "$screen" --width "$cols" --height "$rows"
sleep 30
printf '\\033[?25h'
RUNNER
    chmod +x "$runner"
    shux session kill "$session" >/dev/null 2>&1 || true
    shux session create "$session" -d --cwd "$root" --title "hound ${screen} ${bp}" -- "$runner" >/dev/null
    cleanup() {
      shux session kill "$session" >/dev/null 2>&1 || true
      rm -f "$runner"
    }
    trap cleanup EXIT
    shux pane set-size -s "$session" --cols "$cols" --rows "$rows" >/dev/null
    needle="$(python3 -c 'import json, sys; print(json.load(open(sys.argv[1]))["contains"][0])' "$assertion")"
    shux pane wait-for -s "$session" --text "$needle" --timeout-ms 20000 >/dev/null
    sleep 0.15
    txt="$out_dir/$screen/${bp}.txt"
    png="$out_dir/$screen/${bp}.png"
    shux pane capture -s "$session" --lines "$rows" --format plain >"$txt"
    shux pane snapshot -s "$session" -o "$png" >/dev/null
    python3 .claude/automations/verify_capture.py "$assertion" "$txt" "$png" "$cols" "$rows"
    cleanup
    trap - EXIT
    printf "captured %s %s -> %s\n" "$screen" "$bp" "$png"
  done
done

echo "vqa passed"
