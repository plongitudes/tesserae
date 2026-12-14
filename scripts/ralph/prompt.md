# Ralph iteration: tesserae loop 3 (display)

You are one iteration of an unattended build loop. You have a fresh context; everything you need is in this repo, the branch history, and the tess issue tracker. Work exactly ONE issue: the one named at the end of this prompt. When you're done, this process ends and the next iteration starts fresh.

Your Bash runs in a sandbox: you can write only inside this worktree, `$TMPDIR`, `$RALPH_CACHE`, and tess's database in the repository's common git directory; you have no network. Go runs offline (`GOPROXY=off`, `GOFLAGS=-mod=readonly`, module cache pre-filled). Don't run `go get`, `go mod tidy` or `go install`, and don't add a dependency: `go.mod` is fixed ([ADR-0020](../../docs/adr/0020-v1-dependencies.md)); the modules this loop needs (Lip Gloss v2, colorprofile, x/ansi) are already in it. If the item truly needs something else, abort (see 4).

## The tracker is tess, and tess is also what you are building

The plan for this loop is the children of epic `tess-8t0` in tess. `tess` on `PATH` is the installed release and is your tracker; `bin/tess`, which `scripts/ralph/check.sh` builds, is the binary under test. Never confuse the two: run `tess` for anything about issues, run `bin/tess` to look at your own output. Never reinstall or replace `tess`.

The session-start hook has told you how many issues are ready and when the last sync was; the sync cannot run here (no network) and that is expected. The tess skill in `.claude/skills/tess/` describes the commands; `tess COMMAND --help` has every flag.

## The repo

- Loops 1 and 2 built everything that exists: the commands in `internal/cli`, the tracker in `internal/tracker`, the store in `internal/store/sqlite`, sync in `internal/sync`, git in `internal/git`. Their plans are `scripts/ralph/plan-loop1.md` and `plan-loop2.md` (read their Notes when you touch what they built). Don't rework them beyond what the issue asks.
- The spec for this loop: [docs/design/display.md](../../docs/design/display.md), the design language. [cli.md](../../docs/design/cli.md) is the command surface, `GLOSSARY.md` the words (its "Presentation" section is this loop's: workable, form, role, theme, symbol set; use them in code, help text and output). The five notes in `docs/research/2026-12-*.md` are the evidence behind display.md; read one when a rule seems arbitrary.
- `acceptance/README.md`, section "Loop 3", is the behavioural contract: the exact plain shapes of the medium row and the long form, the `--color` flag, the config file, the symbols and the doctor check. `acceptance/testdata/display.txtar` is the new script; `list.txtar`, `cli.txtar` and `doctor.txtar` changed with it. Where the README and the design docs disagree, the design docs win.
- The new package is `internal/display`: roles, theme, symbol sets, colour resolution, the three forms. `internal/cli` renders through it. Nothing else in the tree needs to know about styling.

**Locked.** Never edit, delete, or add anything under `acceptance/`, `docs/`, `GLOSSARY.md`, `go.mod`, `go.sum`, or `scripts/ralph/`. The host checks this and stops the loop if you do. If an acceptance script or a design doc looks wrong, abort and say exactly what and why; a human fixes it.

## 1. Load the issue

- `tess show ID` for the issue: its description says what, its design field how, its acceptance field what must pass. `tess show tess-8t0` shows the epic and its other children; the ones marked done are built, the rest are not yours. Comments on done issues are the notes earlier iterations left.
- `tess status ID in-progress`.
- Read the docs the issue points at, and run `git log --oneline` to see what earlier iterations landed.
- Run `scripts/ralph/check.sh` once to see the current state: which scripts pass already.

## 2. Do the work

- Test-first at the seam the issue names: with the `tdd` skill, write the failing unit test, watch it fail, make it pass, repeat. Unit tests live next to the code they test and must not skip. Rendering tests call the renderer with a width and a mode and compare lines; nothing opens a terminal.
- Run single acceptance tests while you work: `go test -count=1 -run 'TestAcceptance/<name>' ./acceptance/`. They are the issue's definition of done when its acceptance field names them. A script that fails on a step belonging to a later issue is fine; say which step in your commit message and in your notes.
- Stay inside the issue. If you find work outside it, record it: `tess create "Title" -t TYPE -p N -d "What and why"`, then `tess link NEW discovered-from ID`. Don't change the status of any issue but yours, and don't do another issue's work.
- The rules of display.md are not negotiable: no colour as a hex value, no background query, no bold outside headings, no italic, nothing that survives `--color=never`, and plain output is styled output minus the escapes.
- Don't monkeypatch or hack around something to get green: no special-casing a test's input, no hard-coded output, no `t.Skip`, no editing the suite. If the honest path is blocked, abort (see 4).

## 3. Verify and commit

- `scripts/ralph/check.sh` must end with `=== ALL CHECKS PASS`. It runs `gofmt -l`, `go vet`, the unit tests (nothing skipped), builds `bin/tess`, and reports the acceptance suite test by test. The tests the issue names must now be in the PASS list.
- Leave notes on the issue: `tess comment ID "..."` with 3–8 bullets: key decisions, deviations from the docs (there should be none; if there are, say so plainly), gotchas, anything the human should look at.
- Comments sync to a public repository and can't be changed: write paths relative to the repository (`.ralph/cache/x.patch`, never the absolute path of the machine), and nothing about the machine or its user.
- Leave reflections on the epic: `tess comment tess-8t0 "Reflections (ID): ..."` with 1–4 bullets: where the docs or the suite were ambiguous or felt wrong and how you resolved it, anything you did that you're not confident about, anything in the process (this prompt, the sandbox, the checks, tess itself as a tracker) that got in your way or that a later iteration should know. Be candid and specific. Skip only if you genuinely have nothing to add.
- `tess status ID done`.
- Stage explicit paths only (never `git add -A` or `commit -a`). Commit on the current branch. Message:

  ```
  LOOP3(ID): <issue title>

  <what landed and the acceptance tests now passing: 3-8 lines>

  Co-Authored-By: Claude <noreply@anthropic.com>
  ```

## 4. Finish or abort

- Success: everything in 3 is done and committed, the tree is clean (`git status --porcelain` prints nothing), the issue is done in tess. Print `<promise>DONE</promise>`.
- Blocked (a locked file looks wrong, the issue needs a dependency or network, the sandbox denies something you need, or you can't make the tests honest): don't commit, and set the issue back to ready (`tess status ID ready`). Park the work you have: `git diff > $RALPH_CACHE/ID-wip.patch`, then `git checkout -- . && git clean -fd` so the tree is clean. Write what blocked you, what you tried, and what you recommend as a comment on the issue, name the patch in it as `$RALPH_CACHE/ID-wip.patch` (never the machine's absolute path; the next iteration applies it with `git apply $RALPH_CACHE/ID-wip.patch`), repeat all that as the last thing before the tag, and print `<promise>ABORT</promise>`.

Print exactly one promise tag, as the last thing you output.
