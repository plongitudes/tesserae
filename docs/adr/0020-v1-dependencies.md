---
status: accepted
date: 2026-11-12
---

# v1 depends on four modules, fixed before the build loop (five since 2026-11-30, eight since 2026-12-10)

`go.mod` is written and pinned before loop 1 runs, and the loop may not change it. The build loop runs offline ([loop-pattern.md](../loop-pattern.md)), so a dependency it wants mid-iteration can't be fetched; deciding the set up front turns "the loop quietly picks a library" into a recorded choice.

| Module | For | Why this one |
|---|---|---|
| `github.com/ncruces/go-sqlite3` v0.37 | the store | [ADR-0006](0006-ncruces-sqlite-driver.md) |
| `github.com/spf13/cobra` v1.10 | commands, flags, `--help` | Short and long flags (`-t`/`--type`), an `Example` field per command for the example-rich help [ADR-0019](0019-agent-context-integration.md) calls for, and unknown commands and flags surface as errors we can map to `invalid_argument`. The old `bd` used it, so its structure is familiar. |
| `github.com/oklog/ulid/v2` v2.1 | event IDs | [ADR-0013](0013-field-level-event-log.md) specifies ULIDs; sortable by time, no coordination. |
| `github.com/rogpeppe/go-internal` v1.16 | the acceptance harness (`testscript`) | Test-only. The old `bd` behavioural spec was testscript files too. |
| `github.com/aymanbagabas/go-udiff` v0.4 | diffs in `show --history` (added 2026-11-30, tess-yuh) | The Go tools team's internal Myers diff with its symbols exported, no dependencies of its own, by a Charm maintainer. `sergi/go-diff` (diff-match-patch) does far more than is needed and has a history of byte-versus-rune splitting bugs. Writing Myers is a hundred lines, but the same hundred lines are here already tested. |
| `charm.land/lipgloss/v2` v2.1.1, `github.com/charmbracelet/x/ansi` v0.12, `github.com/charmbracelet/x/term` v0.2 | the display language (added 2026-12-10, tess-xza; amended 2026-12-13 after loop 3) | [display.md](../design/display.md) needs width-aware truncation and wrapping of styled text, a style value the later TUI (tess-ydo) renders through unchanged, and the terminal's width. `x/ansi` is the strip, width and truncation code; `x/term` reads the size; Lip Gloss the style value. `colorprofile` was named here first for `NO_COLOR`/`CLICOLOR_FORCE` detection; it arrives with Lip Gloss but no tess code calls it, since it reads the variables as booleans and keeps bold and faint under `NO_COLOR`, which the contract does not. Its background query and adaptive colours are deliberately unused: the theme is the terminal's own palette. `charmbracelet/fang` was tried and rejected: it replaces cobra's help with a fixed layout that breaks the man-page synopsis rule. *Amended 2026-12-20 (tess-sy6)*: `github.com/charmbracelet/colorprofile` v0.4.3 becomes a direct dependency, for one call: `colorprofile.Env` reads the terminal's colour depth from the environment so an exact colour in a user's theme file is downsampled to what the terminal has; its `NO_COLOR` handling and its terminal query stay unused, and the depth is clamped to at least the sixteen ANSI colours so it never decides whether to style. It was already in the module graph through Lip Gloss, so this adds no code to the build, only an import. Decided by the user in the tess-sy6 design round. |

Everything else is the standard library (git is used through the user's `git` binary, see below): SHA-256 and base36 for issue IDs ([ADR-0017](0017-flat-immutable-ids.md)) and text hashes ([ADR-0014](0014-content-addressed-text.md)), `encoding/json`, and until 2026-12-10 ANSI escape codes written directly for colour with `golang.org/x/term`-free TTY detection via `os.File.Stat` mode bits (both now through the Charm modules above).

## Rules

- Sync (loop 2, added 2026-11-20) shells out to the user's `git` binary for fetch, push, refs and objects, and adds no module for it. go-git would reimplement the authentication, transports and credential helpers the user already has configured, and the plumbing needed is a dozen commands ([sync.md](../design/sync.md), "Git").

- Adding a dependency is a design decision: a new ADR, or an amendment here, made by a human outside the loop.
- `go.mod` and `go.sum` are locked for the loop. `go mod tidy` and `go get` are not run inside it; the host fills the module cache from `go.mod` before each iteration.

## Considered options

- Standard-library `flag` only: no short/long aliases, subcommand plumbing and help layout written by hand; more code for the loop to get subtly inconsistent across 20 commands.
- `alecthomas/kong`: compact and declarative, but less familiar, and its help layout is harder to shape into the examples-first form we want.
- A colour or terminal library (`fatih/color`, `lipgloss`): output is six symbols and a dim header; a dependency for that is more surface than value. Held until 2026-12-10, when the display language made output more than that (see the last row).
