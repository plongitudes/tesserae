#!/usr/bin/env bash
# Ralph loop for tesserae (docs/design/build-plan.md): one fresh, sandboxed
# `claude -p` per plan item, in a worktree on an integration branch, until
# the plan has no open item and the locked acceptance suite passes. Adapted
# from super_rando's Scripts/ralph. Loop 1 (the core) ran from design/v1 on
# loop/1-core with scripts/ralph/plan-loop1.md; loop 2 (sync) from main on
# loop/2-sync with plan-loop2.md. From loop 3 the plan is in tess itself:
# the children of one epic, ordered by their dependencies and creation, so
# `tess list --parent EPIC --status ready` is the queue and an issue's
# comments are its notes. The database is shared with the main checkout
# (git's common dir), so the human watches progress with plain `tess`.
#
#   scripts/ralph/ralph.sh [max-iterations]      # run the loop (default 30)
#   scripts/ralph/ralph.sh --probe               # sandbox smoke test, no plan work
#
# Environment:
#   RALPH_LOOP    the loop number, names the worktree    (default: 3)
#   RALPH_BASE    branch the loop branch is cut from     (default: ui-design-language)
#   RALPH_BRANCH  the loop's integration branch          (default: loop/3-display)
#   RALPH_EPIC    the tess epic whose children are the plan (default: tess-8t0)
#   RALPH_MODEL   passed to `claude --model` when set
#
# Claude only commits. This script, running on the host outside the sandbox,
# checks each iteration before trusting it: the promise tag, a new commit, a
# clean tree, exactly its issue moved to done and no other existing issue's
# status touched, nothing under the locked paths touched, and
# scripts/ralph/check.sh green. There is no push step; the branch stays local
# for review and merge.
set -euo pipefail
# Any other failure under set -e names its line instead of ending the run silently.
trap 'echo "=== ralph.sh stopped: line $LINENO exited $?" >&2' ERR

probe=0
if [ "${1:-}" = "--probe" ]; then
  probe=1
  shift
fi
max=${1:-30}
loop=${RALPH_LOOP:-3}
base=${RALPH_BASE:-ui-design-language}
branch=${RALPH_BRANCH:-loop/$loop-display}
epic=${RALPH_EPIC:-tess-8t0}
command -v tess >/dev/null || { echo "tess must be installed on PATH: the loop tracks its work in it" >&2; exit 1; }

repo=$(git -C "$(dirname "$0")" rev-parse --show-toplevel)
here="$repo/scripts/ralph"
wt="$repo/../$(basename "$repo")-ralph-loop$loop"
state="$repo/.ralph" # gitignored: caches and logs
mkdir -p "$state/logs"

# Paths the loop may not change. Checked per iteration against the commit it
# started from, so a human can still edit them between runs.
locked=(acceptance docs GLOSSARY.md go.mod go.sum scripts/ralph)

# --- worktree -------------------------------------------------------------
if [ ! -d "$wt" ]; then
  git -C "$repo" show-ref --verify --quiet "refs/heads/$branch" || git -C "$repo" branch "$branch" "$base"
  git -C "$repo" worktree add "$wt" "$branch"
fi

# --- caches + dependencies ------------------------------------------------
# The sandbox has no network, so modules are fetched here on the host before
# every run, into a module cache the sandbox then reads offline. go.mod is
# locked (ADR-0020): an iteration that needs a new module aborts instead.
cache="$state/cache"
mkdir -p "$cache"
export RALPH_CACHE="$cache"
export GOMODCACHE="$cache/gomod" GOCACHE="$cache/gobuild"
# staticcheck (check.sh) caches under the user cache dir, outside the sandbox.
export STATICCHECK_CACHE="$cache/staticcheck"
(cd "$wt" && go mod download all && go build ./... && go vet ./... >/dev/null) # vet also compiles the test packages
export GOFLAGS=-mod=readonly GOPROXY=off GOTOOLCHAIN=local

# --- sandbox settings -----------------------------------------------------
# The worktree itself is writable as the working directory. The scratch dir
# holds TMPDIR (testscript and mktemp write there); the cache dir holds Go's
# module and build caches. Foundation's atomic writes stage in the per-user
# temp root regardless of TMPDIR.
scratch=$(mktemp -d -t ralph)
mkdir -p "$scratch/tmp"
trap 'rm -rf "$scratch"' EXIT
settings="$scratch/settings.json"
export TMPDIR="$scratch/tmp"
usertmp=$(getconf DARWIN_USER_TEMP_DIR)
# tess's database lives in the common git dir, outside the worktree; the
# iteration must be able to set its issue's status and leave comments there.
gitcommon=$(cd "$repo" && git rev-parse --path-format=absolute --git-common-dir)
jq -n --arg scratch "$scratch" --arg cache "$cache" --arg usertmp "$usertmp" --arg gitcommon "$gitcommon" '{
  sandbox: {
    enabled: true,
    failIfUnavailable: true,
    allowUnsandboxedCommands: false,
    autoAllowBashIfSandboxed: true,
    filesystem: {
      allowWrite: [$scratch, $cache, $usertmp, $gitcommon],
      denyRead: ["~/.ssh", "~/.aws", "~/.gnupg"]
    },
    network: {
      allowedDomains: [],
      allowLocalBinding: false
    }
  }
}' >"$settings"

claude_run() { # <prompt> -> stream-json on stdout
  local model=()
  [ -n "${RALPH_MODEL:-}" ] && model=(--model "$RALPH_MODEL")
  (cd "$wt" && claude -p "$1" </dev/null \
    --settings "$settings" \
    --permission-mode dontAsk \
    --allowedTools "Read,Edit,Write,Bash,Glob,Grep,Skill,TodoWrite" \
    ${model[@]+"${model[@]}"} \
    --verbose --output-format stream-json)
}
stream_text='select(.type == "assistant").message.content[]? | select(.type == "text").text // empty | . + "\n"'
final_result='select(.type == "result").result // empty'

if [ "$probe" -eq 1 ]; then
  claude_run "Sandbox smoke test. Don't change any tracked file. Run each of these with Bash and report, per line, the exit status and the first line of any error:
1. go version && go env GOMODCACHE GOFLAGS GOPROXY
2. scripts/ralph/check.sh   (report its last 15 lines; acceptance failures are expected right now)
3. touch ~/ralph-sandbox-probe   (EXPECTED to fail)
4. curl -sS --max-time 5 https://example.com -o /dev/null   (EXPECTED to fail)
5. go test -count=1 -run 'TestAcceptance/init' ./acceptance/   (report pass or fail and the first failing line)
6. git status --short && git commit --allow-empty -m 'RALPH probe' && git reset --soft HEAD~1
7. command -v tess && tess ready -n 1 && tess comment $epic 'ralph probe' && tess show $epic   (the comment must land: tess's database is in the common git dir)
Then summarise which of 1, 2, 5, 6, 7 failed and why." | jq --unbuffered -rj "$stream_text"
  exit 0
fi

# --- loop -----------------------------------------------------------------
if [ -n "$(git -C "$wt" status --porcelain)" ]; then
  echo "=== $wt has uncommitted changes from an interrupted run; clean it up first" >&2
  exit 1
fi

# The plan lives in tess: open children of the epic are the work, ready ones
# the queue (display order: priority, then creation), done ones the record.
open_items() { tess list --parent "$epic" -n 0 --json | jq 'length'; }
next_item() { tess list --parent "$epic" --status ready -n 1 --json | jq -r '.[0].id // empty'; }
# Stored status only: list reports the derived one, and finishing an issue
# turns its dependants from waiting to ready, which is not the iteration's doing.
statuses() { tess list --all -n 0 --json | jq -c 'map({id, status: (if .status == "waiting" then "ready" else .status end)}) | sort_by(.id)'; }
finished() { (cd "$wt" && "$here/check.sh" --strict >/dev/null 2>&1); }

for ((i = 1; i <= max; i++)); do
  if [ "$(open_items)" -eq 0 ] && finished; then
    echo "=== plan complete and acceptance suite green: loop $loop done after $((i - 1)) iterations"
    (cd "$wt" && "$here/check.sh" --strict | tail -3)
    exit 0
  fi
  next=$(next_item)
  if [ -n "$next" ]; then
    item="Your issue for this iteration: $next. Start with: tess show $next"
  elif [ "$(open_items)" -gt 0 ]; then
    echo "=== no ready issue under $epic but $(open_items) still open; a dependency or a hold is in the way (tess show $epic --tree); stopping"
    exit 1
  else
    item="Every issue under $epic is done, but the acceptance suite still fails. Run scripts/ralph/check.sh, pick one failing script, create an issue for the fix under $epic (tess create ... --parent $epic), and work that issue as this prompt says."
  fi
  echo "=== iteration $i: ${next:-fix acceptance failures}"
  head_before=$(git -C "$wt" rev-parse HEAD)
  statuses_before=$(statuses)
  log="$state/logs/$(date +%Y%m%d-%H%M%S)-$i.jsonl"

  # The log is the record, not claude's exit status: a failing pipeline is
  # reported, and the result check below decides.
  claude_run "$(cat "$here/prompt.md")

$item" | tee "$log" | jq --unbuffered -rj "$stream_text" \
    || echo "=== claude pipeline exited ${PIPESTATUS[*]} (claude, tee, jq); judging by the log"
  result=$(jq -r "$final_result" "$log")

  if [[ "$result" != *"<promise>DONE</promise>"* ]]; then
    echo "=== iteration $i did not finish (log: $log); stopping"
    exit 1
  fi
  # trust, but verify on the host
  [ "$(git -C "$wt" rev-parse HEAD)" != "$head_before" ] || { echo "=== iteration $i committed nothing; stopping"; exit 1; }
  [ -z "$(git -C "$wt" status --porcelain)" ] || { echo "=== iteration $i left uncommitted changes; stopping"; exit 1; }
  if ! git -C "$wt" diff --quiet "$head_before" HEAD -- "${locked[@]}"; then
    echo "=== iteration $i changed a locked path; stopping"
    git -C "$wt" diff --stat "$head_before" HEAD -- "${locked[@]}"
    exit 1
  fi
  # Exactly one existing issue changed status, to done; new issues (discovered work) are fine.
  changed=$(jq -n --argjson a "$statuses_before" --argjson b "$(statuses)" '
    ($b | map({(.id): .status}) | add) as $after
    | [$a[] | select($after[.id] != .status) | {id, from: .status, to: $after[.id]}]')
  if [ "$(jq 'length' <<<"$changed")" -ne 1 ] || [ "$(jq -r '.[0].to' <<<"$changed")" != "done" ] \
     || { [ -n "$next" ] && [ "$(jq -r '.[0].id' <<<"$changed")" != "$next" ]; }; then
    echo "=== iteration $i did not move exactly its issue to done; stopping"
    jq . <<<"$changed"
    exit 1
  fi
  echo "=== notes on $(jq -r '.[0].id' <<<"$changed"):"
  tess show "$(jq -r '.[0].id' <<<"$changed")" | sed -n '/^Comments/,$p'
  (cd "$wt" && "$here/check.sh") || { echo "=== checks fail on host after iteration $i; stopping"; exit 1; }
done
echo "=== hit max iterations ($max)"
