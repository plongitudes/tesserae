#!/usr/bin/env bash
# The gate every loop iteration must pass: gofmt, go vet, staticcheck, unit
# tests with nothing skipped, a build of the binary, and a per-test report on the locked
# acceptance suite (the scripts, and from loop 2 the simulator's scenarios
# and random runs). Shared by the sandboxed agent and the host-side check in
# ralph.sh so both judge the same thing.
#
#   scripts/ralph/check.sh            # unit gate; acceptance reported, not required;
#                                     # the simulator runs -short (5 random runs)
#   scripts/ralph/check.sh --strict   # acceptance must pass too, simulator in full
#                                     # (the loop's finish line)
#
# Inside the sandbox there is no network: ralph.sh fills the Go module cache on
# the host first and RALPH_CACHE points the toolchain at it.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

strict=0
[ "${1:-}" = "--strict" ] && strict=1

if [ -n "${RALPH_CACHE:-}" ]; then
  export GOMODCACHE="$RALPH_CACHE/gomod" GOCACHE="$RALPH_CACHE/gobuild"
  export GOFLAGS=-mod=readonly GOPROXY=off GOTOOLCHAIN=local
fi

out=$(mktemp "${TMPDIR:-/tmp}/ralph-check.XXXXXX")
fail() { # <label> <grep pattern>
  grep -E "$2" "$out" | head -60 || true
  echo "=== $1 (full log: $out)"
  exit 1
}

# --- progress ---------------------------------------------------------------
# A stage line before each stage and a running count of passed tests, on
# stderr, so a strict run (ten minutes in the sandbox, most of it the unit
# tests and the full simulator) is visibly alive; loop 3's read-through took
# it for hung twice (tess-f82). gum styles the lines when it is on PATH and
# stderr is a terminal; CI and the sandbox have neither and get them plain.
have_gum=0
command -v gum >/dev/null 2>&1 && [ -t 2 ] && have_gum=1
started=$(date +%s)
stage() { # <name>
  if [ "$have_gum" -eq 1 ]; then gum style --bold -- "--- $1" >&2; else echo "--- $1" >&2; fi
}
elapsed() { # <summary>
  local line="    $1, $(( $(date +%s) - started ))s so far"
  if [ "$have_gum" -eq 1 ]; then gum style --faint -- "$line" >&2; else echo "$line" >&2; fi
}
# counting copies a `go test -v` stream into $out and keeps a running count
# of passed tests on stderr when that is a terminal, rewriting one line.
counting() {
  local tty=0
  [ -t 2 ] && tty=1
  awk -v tty="$tty" -v out="$out" '
    { print > out }
    /^[[:space:]]*--- PASS/ { n++; if (tty && n % 20 == 0) printf("\r    %d passed", n) > "/dev/stderr" }
    END { close(out); if (tty && n) printf("\r    %d passed\n", n) > "/dev/stderr" }'
}

# --- formatting, vet, staticcheck, unit tests, build -----------------------------------
stage "gofmt, go vet, staticcheck"
unformatted=$(gofmt -l cmd internal acceptance)
if [ -n "$unformatted" ]; then
  echo "$unformatted"
  echo "=== GOFMT FAIL (run gofmt -w on the files above)"
  exit 1
fi
go vet ./... >"$out" 2>&1 || fail "GO VET FAIL" "."
# staticcheck is a tool dependency in go.mod, so it is in the module cache.
go tool staticcheck ./... >"$out" 2>&1 || fail "STATICCHECK FAIL" "."
elapsed "clean"
stage "unit tests"
if ! go test -v -count=1 ./cmd/... ./internal/... 2>&1 | counting; then
  fail "GO TESTS FAIL" "^(--- FAIL|FAIL|panic:|.*_test.go:[0-9]+:)"
fi
# A skipped test means its seam didn't run.
if grep -E "^[[:space:]]*--- SKIP" "$out"; then
  echo "=== GO TESTS SKIPPED (full log: $out)"
  exit 1
fi
unit=$(grep -cE "^[[:space:]]*--- PASS" "$out" || true)
elapsed "$unit tests passed"
stage "build"
mkdir -p bin
go build -o bin/tess ./cmd/tess >"$out" 2>&1 || fail "GO BUILD FAIL" "."

# --- acceptance (locked suite) --------------------------------------------
# A string, not an array: macOS /bin/bash is 3.2, where set -u treats an
# empty array as unbound and the acceptance stage never ran on the CI Mac.
short=-short
[ "$strict" -eq 1 ] && short=
if [ "$strict" -eq 1 ]; then
  stage "acceptance: scripts, scenarios, the simulator in full (the long stage)"
else
  stage "acceptance: scripts, scenarios, 5 random runs"
fi
set +e
go test -v -count=1 ${short:+"$short"} ./acceptance/... 2>&1 | counting
acc_status=${PIPESTATUS[0]}
set -e
if ! grep -qE "^[[:space:]]*--- (PASS|FAIL): TestAcceptance/" "$out"; then
  # It didn't even run (compile error in the package under test, usually).
  fail "ACCEPTANCE DID NOT RUN" "."
fi
# One line per script, scenario and random seed; the top-level test lines
# and the per-seed noise are left out.
grep -E "^[[:space:]]*--- (PASS|FAIL): (TestAcceptance|TestScenarios)/" "$out" | sed -E 's/^[[:space:]]*--- //; s/ \(.*//' | sort -k2
grep -E "^[[:space:]]*--- (PASS|FAIL): TestRandomRunsConverge " "$out" | sed -E 's/^[[:space:]]*--- //; s/ \(.*//' || true
count() { grep -cE "^[[:space:]]*--- $1: $2/" "$out" || true; }
echo "unit: $unit tests passed; scripts: $(count PASS TestAcceptance)/$(( $(count PASS TestAcceptance) + $(count FAIL TestAcceptance) )) pass; scenarios: $(count PASS TestScenarios)/$(( $(count PASS TestScenarios) + $(count FAIL TestScenarios) )) pass; random runs: $(count PASS TestRandomRunsConverge)/$(( $(count PASS TestRandomRunsConverge) + $(count FAIL TestRandomRunsConverge) )) pass"
if grep -qE "^\[build failed\]|^FAIL[[:space:]].*\[build failed\]" "$out"; then
  echo "=== ACCEPTANCE PACKAGE DOES NOT BUILD (full log: $out)"
  exit 1
fi
if [ "$strict" -eq 1 ] && [ "$acc_status" -ne 0 ]; then
  echo "=== ACCEPTANCE FAIL (full log: $out)"
  exit 1
fi

elapsed "acceptance done"
rm -f "$out"
echo "=== ALL CHECKS PASS"
