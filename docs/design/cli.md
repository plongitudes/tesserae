# CLI surface (draft)

Status: agreed 2026-11-05, pending review of the whole draft. Compatible with `bd` in spirit only ([ADR-0008](../adr/0008-cli-compatible-in-spirit.md)). Goals: few commands, readable dependency direction, one obvious way to do each thing, and JSON that agents can rely on.

## Commands

```
tess init [--prefix P]                 create the database for this repo (prefix defaults to repo dir name);
                                       the file is <git common dir>/tess.db (ADR-0003)

tess create TITLE [flags]              create an issue; prints its ID
    -t, --type TYPE                    task (default) | bug | feature | epic | chore
    -p, --priority 0-4                 default 2
    -d, --description TEXT             or "-" to read stdin
    --design TEXT                      or "-" to read stdin
    --acceptance TEXT                  or "-" to read stdin
    --notes TEXT                       or "-" to read stdin
    -l, --label L                      freeform tag with no specific built-in meaning; user-definable
										for arbitrary organization, repeat flag to create multiple
										labels at once.
    --parent ID                        create as a child (its ID is still flat)
    -b, --blocked-by ID                repeatable; adds dependencies to other issue(s).
    -a, --assignee NAME

tess show ID...                        full detail incl. dependencies and comments
    --history                          add every change, oldest first (ADR-0013); a text change is
                                       shown as a word diff, [-removed-] {+added+}, and in JSON as
                                       `diff`, a line listing (tess-yuh, 2026-11-30)
    -t, --tree                         add the issue's children, nested, and theirs
    --field F...                       print one field's raw value (one ID); agents pipe it to a file.
                                       Texts verbatim, scalars and list items one to a line, objects
                                       as indented JSON, null as nothing (tess-w4v, 2026-11-30).
                                       Several fields (repeated, or F,G) print one JSON object of just
                                       those keys, in the issue object's order, --json or not; the help
                                       lists the field names (tess-p7w, 2026-11-29)
tess ready [-n N]                      issues with status ready, priority order (default: what fits
                                       the screen on a TTY, 10 elsewhere);
                                       on a TTY with no results, says so on stderr (silent when piped)
tess list [filters]                    everything else
    --status S, --type T, --label L, --assignee A, --parent ID (descendants)
    --blocked                          blocked issues of any status, with their blockers
    -s, --search TEXT                  id/title/description/notes substring; the id only when
                                       TEXT reaches past the prefix (-s api would match every id)
    --all                              include done/omit (default: excluded; retired never shown)
    --retired                          only retired issues

tess update ID [flags]                 any non-status field
    --title, -t/--type, -p/--priority, -d/--description, --design, --acceptance, --notes,
    -a/--assignee, --owner, --due DATE, --add-label L, --remove-label L
                                       text flags take "-" for stdin; an empty value clears a field
    --append                           text flags add a paragraph to the field instead of replacing it
tess status ID... STATUS [-r REASON]   ready | in-progress | pending-review | held | done | omit
                                       (ADR-0018). held/omit need -r. done refuses if blocked unless
                                       --force; done/omit refuse with open children. Prints issues
                                       newly unblocked. Changes nothing but status.
tess retire ID... [-r REASON]          hide permanently (ADR-0010); prints issues newly unblocked.
    --cascade                          Refused with has_live_children while the issue has children that
                                       aren't retired; --cascade retires every live descendant with it,
                                       all the way down, in one transaction (ADR-0016, amended 2026-11-28)
tess restore ID                        un-retire (exact ID only); its retired ancestors come back
                                       with it, nearest first (ADR-0016, amended 2026-12-04)

tess link A blocks B                   B is blocked until A is done or omitted
tess link B blocked-by A               same link, inverse wording
tess link A parent-of B                (or: B child-of A)
tess link A related B
tess link B discovered-from A          B was found while working on A
tess link A B C blocks D E             several IDs on either side: the link type splits them,
                                       and every pair on the left × right becomes a link
tess unlink A TYPE B                   same forms as link
tess unlink A --all                    every link A has, of every type (tess-joc, 2026-11-29)
tess unlink A blocks --all             every link where A blocks something; each wording keeps its
                                       direction (blocked-by: everything blocking A; child-of: A's
                                       parent; related: either way round). Links to retired issues
                                       are left as they are, as show leaves them out; nothing to
                                       remove is a success with no lines

tess comment ID TEXT                   or "-" to read stdin
tess import PATH [--prefix P]          old bd issues.jsonl, or a directory holding .beads/issues.jsonl;
    [--dry-run]                        all or nothing, every problem reported at once; a child blocking
                                       its own ancestor is dropped and counted (tess-sud, 2026-12-01)
                                       (or issues.jsonl); with no database yet, creates one
                                       first, with --prefix or else the one prefix the IDs share
                                       (lowercased); IDs with no one prefix need --prefix
tess sync [--remote NAME] [--dry-run] fetch, merge, push the sync ref (ADR-0012, sync.md);
                                       remote defaults to origin, else the only remote;
                                       --dry-run fetches and reports, writes nothing;
                                       with no database yet, creates one from the remote's snapshot
tess doctor [--remote]                 check the setup: git, database, remote, sync state, hooks,
                                       other trackers; --remote also tests the remote is reachable
tess setup claude [--check|--remove]   write the Claude Code skill + hooks (ADR-0019), and
                                       origin's URL as env.TESS_REMOTE for cloud sessions
tess setup shell [--shell NAME] [--check|--remove]
                                       alias t=tess in the shell's rc file (tess-yji); the shell
                                       is $SHELL's unless --shell names one; refused when t is
                                       already defined there or is a command on PATH
tess hook session-start|stop           plumbing called by those hooks; not shown in orientation
tess config list|get KEY|set KEY VALUE|unset KEY|theme [NAME]
                                       your display preferences, $XDG_CONFIG_HOME/tesserae/config.json
                                       (display.md, User config); set creates the file; get and list
                                       show the default for a key the file does not set; theme prints
                                       the theme in use, or the named file with its problems, as a
                                       theme file; runs outside a repository (tess-s6t, tess-sy6)
tess version                           which build this is: the installed version, or for a build
                                       of a checkout its commit; Go records both in the binary
tess                                   no arguments: orientation, one line per working command
                                       (everything above except init, import, setup, hook, config, version)
```

`tess hook` is what `setup claude` installs in `.claude/settings.json`: `SessionStart` (matcher `startup|resume|compact`) runs `tess hook session-start`, which reads the hook's JSON from stdin, runs `tess sync` with a short timeout unless `source` is `compact`, then prints 3–6 lines of facts (ready count, in-progress count, last sync) and never instructions; it prints nothing when the repo has no database and always exits 0. `Stop`, which Claude Code runs when the agent finishes a turn, runs `tess hook stop`: in a cloud session it syncs when an issue changed since this copy last sent, and waits, with a 50-second deadline; elsewhere, and when nothing is new, it exits at once (tess-tls, 2026-12-08). Its command first puts `$(go env GOPATH)/bin` on its PATH in a cloud session, since `CLAUDE_ENV_FILE` reaches the agent's Bash commands and no other hook; a Stop hook written without that prefix (2026-12-08) is replaced like any other variant. Both commands are wrapped so a missing `tess` binary fails quietly (ADR-0019, scope notes), with one exception: in a Claude Code cloud session (`CLAUDE_CODE_REMOTE=true`), whose image has Go but no tess, the `SessionStart` command first runs `go install` for the latest tess, puts `$(go env GOPATH)/bin` on its own PATH and, through `CLAUDE_ENV_FILE`, on the PATH of the session's later Bash commands; a failed install prints one line, `tess is not installed: go install failed, so issues are not tracked this session.`, and exits 0 (tess-4v5, 2026-12-03). The install is in the hook command itself, not a tess command, because it runs before tess can, and not a hook of its own, because SessionStart hooks run in parallel. The environment's setup script, cached between sessions, is the faster place to install tess; the hook is the fallback. Until 2026-12-08 the second hook was `SessionEnd`, which started a detached sync on a laptop and ran one in the cloud; real cloud sessions showed that neither archiving nor deleting a session runs it there, so it was taken out, and `setup claude` removes it from settings it wrote before (`removed` in its result; ADR-0019 amendment). `setup claude` also records the local `origin` as `env.TESS_REMOTE`, normalised to `https://github.com/OWNER/REPO` for GitHub so the SSH and HTTPS forms are one, because a cloud session started with `claude --cloud` for a repository the cloud has not been shown is seeded from a bundle and has no remote (tess-jr6, 2026-12-08; [sync.md](sync.md), Hooks, which also says why such a session cannot push); `--check` reports the entry out of date when it names another repository than `origin` does, `--remove` takes it out, and a repository with no `origin` gets none. The sync in `session-start` has a ten-second deadline; `no_remote`, `offline`, `busy` and the deadline are reported in the `Last sync` fact, never as a failure ([sync.md](sync.md), Hooks).

`tess setup shell` makes `t` a shorthand for `tess` (tess-yji, 2026-12-04): a user who types tess all day asked for one, and an alias is the one form that costs no second binary and no PATH entry. It writes one line, `alias t=tess  # tess setup shell` (`alias t tess` for fish, csh and tcsh), to the rc file of one shell: the shell named by `--shell`, else the one `$SHELL` ends in. The files are bash `~/.bashrc`, zsh `$ZDOTDIR/.zshrc` (else `~/.zshrc`), fish `$XDG_CONFIG_HOME/fish/conf.d/tess.fish` (else `~/.config/fish/conf.d/tess.fish`), sh `~/.profile`, csh `~/.cshrc`, tcsh `~/.tcshrc`; a missing file is created, an existing one is appended to and otherwise kept. The trailing comment is how tess finds its own line again: `--check` says whether it is there and `--remove` takes out that line alone. The command does not ask before writing; running it is the yes, and `--check` is the look first. The issue asked that an existing `t` be left alone, and a tess process cannot see the live shell's aliases, so it checks two things it can see: the rc file for a line that defines `t` (`alias t`, `t()`, `function t`) that is not tess's, and `PATH` for a command named `t`; either is refused as `name_taken`, naming what it found, and nothing is written. A definition in a file the rc file sources is missed; the alternative, running `$SHELL -i` to ask it `type t`, was rejected because an interactive shell runs the whole rc file (exec tmux, prompts, slow inits) with no tty, and because every shell answers in a different form. For bash the output adds a warning when the login-shell file bash reads (`~/.bash_profile`, `~/.bash_login` or `~/.profile`, the first that exists) does not read `~/.bashrc`, since the macOS Terminal opens login shells. `$SHELL` unset or a shell tess has no file for is `unsupported_shell`, with the hint to pass `--shell`; so is Windows, where tess writes no aliases.

Not in v1: `stats`, `export`, `quickstart`/`prime` (agent context integration), `cycles` (`link` refuses to create one; `import` reports any it finds).

## Output

- Human output by default: a status symbol on every issue, always; colour only when it is wanted (`--color=auto|never|always`, default auto: stdout is a terminal and `NO_COLOR` is unset). No emoji: no glyph tess prints has the Unicode Emoji property. The forms an issue takes, the symbols, the roles and the one theme are in [display.md](display.md) (2026-12-10, tess-xza); the symbols there replace the first set (⊖ ❄ ✗ were emoji-capable or missing from common terminal fonts). Errors print `error:`, never a symbol, so an omitted issue can't be mistaken for a failure; the word is red when stderr is a terminal (display.md, "Colour on and off"). `status` and `update` name the issue they changed in short form with its title, so their symbols are display.md's too (loop 3, tess-ddg).
- `--json` (`-j`) on every command. Issues are objects with snake_case fields; lists are arrays; mutating commands return the affected issue(s), and `status`/`retire` return `{"updated": [...], "newly_unblocked": [...]}`. `status` is the displayed status (incl. derived `waiting`/`ready`), plus a `blocked` boolean. Exact shapes: [acceptance/README.md](../../acceptance/README.md).
- Every `--help` has examples. Short factual notes may go to stderr when true (e.g. unsynced changes), never on every command.
- Help follows man-page conventions (POSIX utility argument syntax, man-pages(7)), in plain text (added 2026-11-17). The `Usage:` line is a full synopsis: `[ ]` optional, `...` repeatable, `|` alternatives, every flag that takes a value shown with its placeholder, no `[flags]`. A command with two forms gets two synopsis lines. Placeholders are CAPS words named for the value, not the type: `TITLE`, `ID`, `TYPE`, `N` (a count or priority), `LABEL`, `NAME` (a person), `TEXT` (a long text; `-` for stdin stays in the description), `DATE`, `REASON`, `STATUS`, `FIELD`, `PATH`. The flags table uses the same placeholders (`-l, --label LABEL`) and never a Go type name (`string`, `stringArray`, `int`). The `usage:` line of a command-line error is the synopsis. Real `man` pages are not v1 (cobra's generator pulls in a new module, ADR-0020).

  ```
  tess create TITLE [-t TYPE] [-p N] [-l LABEL]... [--parent ID] [-b ID]... [-a NAME] [-d TEXT] [--design TEXT] [--acceptance TEXT] [--notes TEXT]
  tess link ID... TYPE ID...
  tess status ID... STATUS [-r REASON] [--force]
  tess show ID... [--history] [-t]
  tess show ID --field FIELD...
  ```
- Errors go to stderr. With `--json`, stderr is `{"error": {"code": "...", "message": "...", "hint": "..."}}` and `code` is stable (`not_found`, `ambiguous_id`, `cycle`, `retired`, ...). Exit status is non-zero.
- Two kinds of error, two shapes in plain mode. A command-line error (wrong number of arguments, unknown command or flag, bad flag value; code `invalid_argument`) prints `error: ...`, then `usage: tess link A TYPE B` (the command's use line), then `run 'tess link --help' for examples`; in JSON the `hint` is the use line. A command with two forms shows the form the error is about when it knows (an error tess raises after parsing is about one form), and both, `or:` between them, when it can't (cobra's own errors: unknown flag, missing argument) (tess-te4, 2026-11-30). A refusal from the tracker (`not_found`, `cycle`, `blocked`, ...) prints `error: ...` and a `hint:` naming the next command to try. Usage for syntax, hints for next steps, as git and cargo do.
- `tess ready` with no `-n` on a TTY lists what fits the screen (tess-n1f, 2026-12-21; ten until then, however tall the terminal): the output is at most the terminal's height less four lines, which are the line of the command that asked and a prompt of up to three lines after it, so the command is still on screen when the list ends. Lines are counted, ancestor headers included, not results. When some ready issues are left out the last line is `[ X of Y ] ready issues shown. tess ready -n 0 for all`, in the `meta` role, and it is one of the lines counted; when all fit there is no such line. At least one issue is shown however short the terminal, and a height that cannot be read is 24. `-n N` is exact and prints no count. Off a TTY and under `--json` there is no screen to fit and the default is still ten.
- **The claim hint** (tess-jh3, 2026-12-21). In a Claude Code session (`CLAUDECODE=1`, the test the actor already uses, [ADR-0019](../adr/0019-agent-context-integration.md) item 2), `show`, `ready` and `list` end with one line on stderr, `hint: claim an issue before you work on it: tess status ID in-progress`, when an issue they print is ready: `show` names the ready issues it was given in place of `ID`, and `show --field` prints none, being a lookup. stdout is untouched, `--json` included, and no output format changes with the caller. Why: agents were seen to work on issues without claiming them (6 of 14 sessions never did, 3 only after the first edit), the skill's step being text they had not loaded or had passed; in 13 of the 14 they had run one of these commands, so the reminder is put where they already look, at the moment before work starts. It is not in the session-start hook, which prints facts and never instructions.
- `tess ready` on a TTY with no results prints `no ready issues` and a hint on stderr; when piped it prints nothing, so pipelines stay clean.
- `tess sync` prints one `resolved ...` or `dropped ...` line per conflict it settled, then one summary line (`fetched 12 issues, pushed 3, resolved 1`, or `up to date`). `tess doctor` prints one block per check at one of four levels, `ok`, `info`, `warn`, `fail`: the check's facts as `name: value` lines, any problems one per line, and a `fix:` line when there is one (tess-hmd, 2026-12-20); `info` is a fact that is not a problem (no remote, never synced). The first check is `tess` itself, its version and revision, since every other fact is read against the build that produced it. Exit 1 only on a `fail`. Shapes and codes: [sync.md](sync.md), [acceptance/README.md](../../acceptance/README.md).
- Partial IDs are accepted everywhere an ID is.
- Lists (`ready`, `list`) are hierarchical by default on a TTY: each issue appears under its ancestors, which show as dimmed section headers (context, not results), children indented. Each row is the medium form of [display.md](display.md); off a TTY nothing is truncated. `--flat` gives one line per issue with no headers, and is the default when stdout isn't a TTY, so `grep`/`awk` pipelines just work; `--tree` forces the hierarchy. `-n` counts results, not headers. Results sort by priority within each group; groups sort by their best result.
- `--json` is always a flat array; each issue carries `parent` (and `ancestors`), and nesting is left to the consumer.

## Decisions folded in (accepted 2026-11-04)

- **Delete:** there isn't one; issues are retired ([ADR-0010](../adr/0010-retire-instead-of-delete.md)).
- **Config:** the prefix and any settings live in a `config` table in the database. They travel with sync as part of the snapshot.
- **Events:** every change is logged field by field ([ADR-0013](../adr/0013-field-level-event-log.md)); `show --history` reads it. The log holds hashes for the four text fields ([ADR-0014](../adr/0014-content-addressed-text.md)), and `show` turns them back into what changed at display time: plain output marks the words, git `--word-diff` style, and JSON carries `diff`, a line listing (acceptance/README.md, "show --history"). Plain and JSON differ in grain on purpose: a person reads words, an agent reads lines. The bodies are never in the JSON, because `--append` logs the whole text each time and a history of appends would otherwise grow with the square of its length.

## Notes

- Status changes go through `tess status` only, not `update` ([ADR-0018](../adr/0018-one-status-command.md)). `waiting` can't be set; it's how `ready` displays when blocked.
- `--tree` (`-t`) means the same thing on `list` and `show`: place the issue in its hierarchy. `list --tree` puts results under their ancestors; `show --tree` prints the issue (whose `ancestors` it already lists) and then its children, nested. Blockers were nested too until 2026-12-13 (tess-9ko): each blocker's whole chain repeated under every dependant, and the `blocked by` field already names them, so the plain Tree is children only; `--json`'s `tree` still carries `blocked_by`. There is no separate `tree` command (dogfood checkpoint, 2026-11-16).
- A `blocks` link between an issue and its own ancestor or descendant is refused with code `cycle` in both directions ([ADR-0016](../adr/0016-hierarchy-rules.md)): a child already holds its parent, and a blocked ancestor blocks its descendants, so either direction is a dependency the issue could never satisfy.
- No ordinary command mentions sync state. "Issues changed since the last sync" appears in `doctor` and the session-start facts, nowhere else (loop 2 design session, 2026-11-20).
- `show --field F` prints the raw value: text exactly as stored, scalars plainly, `null` as nothing; with `--json`, the value as JSON. Several fields print one JSON object of those keys, since texts are multi-line and have no plain layout side by side. `F` is any key of the issue object, so `tess show ID --field notes > notes.md` and `tess update ID --notes - --append < more.md` round-trip without re-sending.
