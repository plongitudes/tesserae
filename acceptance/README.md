# Acceptance suite

The behavioural contract for loop 1, from the section "Loop 2" on loop 2, and from the section "Loop 3" on loop 3 ([build plan](../docs/design/build-plan.md)). Every script in `testdata/` must pass. **This directory is locked: the build loop must never edit, delete, or skip anything under `acceptance/`.** If a script looks wrong, stop and ask a human. The loop may write as many tests of its own as it likes elsewhere.

Run with `go test ./acceptance/...`: the scripts in `testdata/`, and the loop-2 simulator in `sim/`.

Where this file and the design docs disagree, the design docs win and this suite gets fixed by a human. Items marked **(suite decision)** were settled while writing the suite, not in an ADR. They're up for review.

## What the binary must provide

- **Entry point.** Package `github.com/plongitudes/tesserae/internal/cli` exports `func Main() int`, which runs the CLI using `os.Args`, `os.Stdin`, `os.Stdout`, `os.Stderr` and the environment, and returns the exit code. `cmd/tess/main.go` is just `os.Exit(cli.Main())`. The harness runs `Main` in-process through testscript.
- **Clock seam (suite decision).** If `TESS_NOW` is set (RFC 3339, UTC), it's the current time for every timestamp the process writes. The harness sets it to `2026-01-01T00:00:00Z`; scripts change it with `env TESS_NOW=...` when order matters.
- **Actor.** `changed_by` and `created_by` come from `TESS_ACTOR` if set and non-empty; else `claude:<first 8 characters of CLAUDE_CODE_SESSION_ID>` if `CLAUDECODE=1`; else git's `user.name` ([ADR-0019](../docs/adr/0019-agent-context-integration.md)). The harness sets `user.name` to `tester` and clears the other variables. Two events and one kind of comment are written by no person: the removal of a link the merge dropped for a cycle and the restore of a parent it found a live child under have `changed_by` `tess:merge` ([ADR-0022](../docs/adr/0022-merge-repairs-structure.md), amended 2026-12-03 and 2026-12-04), and every resolution leaves a comment whose `author` is `tess:merge` ([ADR-0021](../docs/adr/0021-latest-event-wins.md), amended 2026-12-04).
- **Exit status.** 0 on success, 1 on any error.
- **Non-TTY.** Scripts never run on a terminal, so lists are flat by default and there's no colour. Status symbols are still printed; only colour depends on a TTY. A flat line was `<symbol> <id> <title>` until loop 3; from loop 3 it is the medium row of the section "Loop 3" (suite decision).
- **stderr with `--json`** carries only the error object, if any. Factual notes are suppressed.

## JSON contract (suite decision)

Every command accepts `--json`. Field names are snake_case. Absent optional values are `null`, and empty collections are `[]`, never missing.

### Issue object

Used by `create`, `update`, `show`, `list`, and `ready`:

```json
{
  "id": "t-3kq",
  "title": "Add token refresh",
  "description": "",
  "design": "",
  "acceptance_criteria": "",
  "notes": "",
  "type": "task",
  "priority": 2,
  "status": "ready",
  "status_reason": null,
  "blocked": false,
  "assignee": null,
  "owner": null,
  "labels": [],
  "parent": null,
  "ancestors": [],
  "due_at": null,
  "created_at": "2026-01-01T00:00:00Z",
  "created_by": "tester",
  "updated_at": "2026-01-01T00:00:00Z",
  "retired_at": null
}
```

- `status` is the displayed status: `ready`, `waiting`, `in-progress`, `pending-review`, `held`, `done`, or `omit`. `blocked` is the computed condition, whatever the status: an active `blocks` blocker, or a blocked or held ancestor. Open children make a `ready` issue display as `waiting` but do not make it `blocked`, and `list --blocked` doesn't include it ([ADR-0016](../docs/adr/0016-hierarchy-rules.md)).
- `labels` are sorted. `ancestors` run from the nearest parent outwards.
- `show` adds `links`, `comments`, and, for a held issue, `previous_status`:

```json
"links": {
  "blocks": [], "blocked_by": [], "children": [],
  "related": [], "discovered_from": [], "discovered": []
},
"comments": [ { "id": "...", "author": "tester", "text": "...", "created_at": "..." } ],
"previous_status": "pending-review"
```

  `links.*` are arrays of issue IDs, sorted, and omit retired issues (the link rows persist and reappear on `restore`). `parent` sits on the issue itself. `related` is symmetric: `A related B` shows up under `related` on both issues. `discovered_from` on B lists A, and `discovered` on A lists B.
- `show --history` adds `history`: the issue's events, oldest first, each `{"id", "changed_at", "changed_by", "attr", "old_value", "new_value"}` ([ADR-0013](../docs/adr/0013-field-level-event-log.md)). Large text fields log content hashes, not bodies ([ADR-0014](../docs/adr/0014-content-addressed-text.md)); an event on one of them also has `diff` (added 2026-11-30, tess-yuh): the old and new bodies listed line by line, every line prefixed by a space (both), `-` (old only) or `+` (new only) and newline-terminated, with no headers. The bodies themselves are never in the JSON. `diff` is absent when a body is missing from the database (possible only after a sync). Plain output shows a text event as `ATTR (empty)|text → (empty)|text` with the words that changed marked below it, git `--word-diff` style: `[-removed-]` and `{+added+}`, with colour on a terminal.
- `show --tree` adds `tree`: `{"id", "title", "status", "children": [...], "blocked_by": [...]}` nested nodes with the same keys, running downwards from the issue. Plain output prints the issue, then the tree indented under it. (Replaces the `tree` command, 2026-11-16.)
- `show --field F` takes one ID and prints only that field. Plain, by the shape of the value (decided 2026-11-30, tess-w4v): the four text fields exactly as stored, with no newline added, so `--field notes > f` and `update --notes - < f` round-trip byte for byte; a scalar (string, number, bool) on one line, newline-terminated, as a shell expects from a command; a list of scalars one value to a line, each newline-terminated, so an empty list is nothing; a list of objects or an object (`links`, `comments`, `history`, `tree`) as indented JSON, newline-terminated; `null` as nothing at all. The trailing newline on a scalar is deliberate: `$(tess show ID --field title)` strips it, and a line-oriented pipe needs it. `--json`: the field's value as JSON (`"text"`, `2`, `null`, `["a","b"]`). `F` is any key of the issue object; an unknown key is `invalid_argument`. `--field` repeats, or takes a comma list; with two or more fields the output is one JSON object of just those keys, in the issue object's order, whether or not `--json` is given. `-j` is `--json`.

### Command results

| Command | `--json` stdout |
|---|---|
| `create`, `update`, `show` | one issue object |
| `list`, `ready` | array of issue objects, in display order |
| `status`, `retire` | `{"updated": [issues], "newly_unblocked": [issues]}`. `retire --cascade` lists the issue and every live descendant it retired in `updated`, the named issue first, then its descendants by ID |
| `restore` | `{"updated": [issues], "newly_unblocked": []}` (changed 2026-12-04, tess-b8c; was one issue object): the issue named first, then every retired ancestor it brought back, nearest first ([ADR-0016](../docs/adr/0016-hierarchy-rules.md), amended). A live issue is never left under a retired parent. Children stay as they are; `newly_unblocked` is always empty, since restoring blocks if anything. Plain output is one `restored ID Title` line per issue |
| `link`, `unlink` | an array of `{"from": id, "type": t, "to": id}`, one per pair, normalised to the canonical direction (`blocks`: blocker → blocked; `parent`: parent → child; `discovered-from`: discovered → origin). `tess link A B blocks C D` makes every left × right pair (A→C, A→D, B→C, B→D), in that order, in one transaction: any refusal means no link is made. Adding a link that already exists, in either wording, is a no-op success returning the existing link. Plain output is one `linked A blocks C` line per pair. `unlink ID --all` and `unlink ID TYPE --all` remove every link the issue has, or every link of that type in the wording's direction, and return the same array (empty, `[]`, when there was nothing); links whose other end is retired are left alone. `--all` with anything but one issue, or one issue and a type, is `invalid_argument` |
| `comment` | the comment object |
| `init` | `{"prefix": p, "database": path}`; `database` is absolute |
| `import` | `{"imported": n, "skipped": n, "dropped_links": n, "initialized": bool, "dry_run": bool}`. `dropped_links` counts `blocks` links from an issue to its own ancestor, which are dropped rather than refused since a parent already waits on its open children (ADR-0016); plain output adds `N parent/child links also had blocking links. The blocking links were dropped.` when N > 0. `--dry-run` does everything but keep it (`dry_run` true, plain `would import N, skip M`), and creates no database on a repository that has none. A file with problems is refused with every problem listed (see "Errors") and nothing imported (tess-sud, 2026-12-01). PATH may be a directory: the file is then its `.beads/issues.jsonl`, else its `issues.jsonl`; a directory with neither is `invalid_argument` naming both. On a repository with no database, import creates one first (`initialized` true) with `--prefix`, else the one prefix every imported ID shares, lowercased; IDs that share no prefix are `invalid_argument` with the hint to pass `--prefix`, and nothing is created. `--prefix` on a repository that has a database is `invalid_argument`. Plain output then starts with `initialised <path> with prefix <p>` |
| `setup claude` | `{"written": [paths], "unchanged": [paths], "replaced": [notes], "removed": [notes]}`; paths are relative to the repo root. Re-running is a successful no-op that changes no file; only `--check` exits 1 when something is missing. Any hook entry whose command runs `tess hook session-start` or `tess hook stop` is tess's, however it is wrapped (tess-gdo, 2026-12-01): one in another form (the Stop hook as written on 2026-12-08, without the PATH prefix a cloud session needs, is one such), or more than one, is replaced by the one current hook, `replaced` naming each as `a SessionStart hook that ran tess hook session-start`, plain output `replaced ...` one per line, and `--check`'s message saying it `is not as tess writes it`; `--remove` takes them all out. The result also carries `removed`: hooks tess no longer writes, taken out, each named like `a SessionEnd hook that ran tess hook session-end`, plain output `removed ...` one per line, and `--check` failing on one with `is one tess no longer writes`; the SessionEnd hook is the one such, retired 2026-12-08 (tess-tls), and another SessionEnd hook in the same group stays. When the repository has an `origin`, `env.TESS_REMOTE` is set to its URL, GitHub URLs normalised to `https://github.com/OWNER/REPO`; one that names another repository is rewritten, `replaced` naming it as `the TESS_REMOTE env, URL` and `--check` failing on it; `--remove` takes it out and drops an `env` left empty (tess-jr6, 2026-12-08) |
| `setup shell` | `{"shell": name, "file": path, "line": text, "written": bool, "warning": text-or-null}`; `file` is absolute. The shell is `--shell NAME`, else the base name of `$SHELL`; the files and line per shell are in [cli.md](../docs/design/cli.md), Commands. Plain output is `FILE: written` or `FILE: unchanged` with `~` for the home directory, then after a write `LINE takes effect in new SHELL shells; for this one, run: source FILE`, and `warning: ...` when `warning` is set (bash only: the login-shell file does not read `~/.bashrc`). Re-running is a no-op. `--check` writes nothing and exits 1 with `setup_needed` when the line is missing. `--remove` returns `{"shell", "file", "removed": bool}`, plain `FILE: tess removed` or `FILE: nothing to remove`, and takes out only tess's line (the one ending `# tess setup shell`). A line in the file that defines `t` and is not tess's, or a command `t` on `PATH`, is `name_taken` naming it, and nothing is written (tess-yji, 2026-12-04) |

Ordering for `list` and `ready`: priority ascending, then `created_at`, then `id`.

### Errors

stderr is `{"error": {"code": "...", "message": "...", "hint": "..."}}`, exit 1. `hint` is a one-line suggestion and may be `null`. An import's refusal also has `problems`: every problem in the file, in file order, each `{"line", "issue", "code", "message", "hint"}` (`issue` and `hint` when there is one). One problem is reported as itself, `code` and `message` (prefixed `line N:`) and `problems` of one; several are `invalid_argument` with message `the file has N problems`, and plain mode lists them between the error and the hint, one line each: `  line N ISSUE: message` (tess-sud, 2026-12-01). Plain mode prints `error: <message>` and then, for a refusal, `hint: <hint>`. A command-line error (wrong number of arguments, unknown command or flag, bad flag value) prints instead `usage: <the command's use line>` and `run 'tess COMMAND --help' for examples`, and its JSON `hint` is that use line (dogfood checkpoint, 2026-11-16). A command with two forms (`show`, `unlink`) shows the form the error is about when the error can say, which is every error tess finds itself after parsing (`--field` with two issues, an unknown field, a bad link type, `--all` with two issues); when it can't, as for an unknown flag or a missing argument, it shows both forms, `or:` between them in plain mode and newline-joined in the hint (tess-te4, 2026-11-30). Stable codes:

| Code | When |
|---|---|
| `not_initialized` | no database for this repo yet |
| `already_initialized` | `init` when one exists |
| `not_a_git_repo` | run outside a git repository |
| `not_found` | no issue matches the ID |
| `ambiguous_id` | a partial ID matches more than one issue; `message` lists them |
| `invalid_argument` | bad flag value, missing title, unknown command or flag, etc. |
| `invalid_status` | unknown or unsettable status (e.g. `waiting`) |
| `invalid_transition` | e.g. `held` on a `done`/`omit` issue |
| `reason_required` | `held`/`omit` without `-r` |
| `blocked` | `done` while blocked, without `--force` |
| `has_open_children` | `done`/`omit` while children are open |
| `has_live_children` | `retire` while the issue has children that aren't retired, without `--cascade`; `message` lists them |
| `cycle` | a `blocks` or `parent` link would close a loop, including a self-link; also a `blocks` link between an issue and its own ancestor or descendant, in either direction ([ADR-0016](../docs/adr/0016-hierarchy-rules.md)) |
| `has_parent` | a second `parent` link |
| `retired` | mutating a retired issue (other than `restore`) |
| `setup_needed` | `setup claude --check` or `setup shell --check` when something is missing or out of date |
| `name_taken` | `setup shell` when `t` is already defined in the rc file by something other than tess, or is a command on `PATH` |
| `unsupported_shell` | `setup shell` when `$SHELL` is unset or names a shell tess has no rc file for, or on Windows |
| `config_invalid` | `config` when the user config file is there and cannot be used: `list` and `get` because the file is not valid JSON or holds a bad value, `set` and `unset` because it is not a JSON object with `display` an object or absent; the message is doctor's error fact, nothing is written (tess-s6t, 2026-12-19). Also `config theme NAME` when that theme file is not a JSON object or a section of it is not an object (tess-sy6) |

## Other suite decisions

- **Event attribute names.** Scalars use the field name (`status`, `title`, `priority`, `assignee`, `retired_at`, …; `status` logs stored values, so not-started is `ready`). Labels use `labels`, one element per event. Links are logged once, on the dependent or child side only: `blocked_by` (value: the blocker's ID), `parent` (a scalar; unlinking logs `P → null` and linking logs `null → P`), and `related` and `discovered_from` on the `from` side of the canonical direction. Large text fields log 64-character lowercase hex SHA-256 hashes. Only fields whose value actually changed produce events; `updated_at` never does.
- **`update` flags.** `--title`, `-t/--type`, `-p/--priority`, `-d/--description`, `--design`, `--acceptance`, `--notes`, `-a/--assignee`, `--owner`, `--due`, `--add-label`, `--remove-label`. Text flags take `-` to read stdin, taken verbatim including any trailing newline. An empty value clears an optional field. There is no `--status`.
- **`update --append`.** With `--append`, each of `-d`, `--design`, `--acceptance`, `--notes` given adds to the field instead of replacing it: the old text, then exactly one blank line (the old text's trailing newlines are normalised to one before the separator), then the new text verbatim. An empty field just takes the new text. `--append` with no text flag, or with `--title`, is `invalid_argument`. The event logs the hash of the resulting text, as any text change does.
- **`list -s`.** The substring search also matches the issue `id`, so `tess list -s 7kq` and `tess list -s api-7` find `api-7kq`. A search that lies inside `PREFIX-` (`-s api`, `-s a`) is run against the texts only, since every ID would match it. Case-insensitive.
- **Orientation.** `tess` with no arguments prints one line per working command (`ready`, `create`, `show`, `update`, `status`, `comment`, `link`, `unlink`, `list`, `retire`, `restore`, `sync`, and from loop 2 `doctor`) and names none of `init`, `import`, `setup`, `hook`, `version`.
- **Dates.** `--due` accepts `YYYY-MM-DD` (UTC midnight) or RFC 3339. Output is always RFC 3339 UTC.
- **Filters.** `list --status` matches the displayed status, so `--status waiting` works even though `waiting` can't be set.
- **Import reasons.** bd `blocked` → `held` with reason `imported from bd status blocked`; bd `deferred` → `held` with reason `deferred until <YYYY-MM-DD>` when `defer_until` is set (else `imported from bd status deferred`); bd `closed` → `done` with its `close_reason`; bd `tombstone` → retired, with `retired_at` from `deleted_at` (else `updated_at`). Re-importing skips IDs that already exist and never overwrites. An imported issue's history holds one synthetic `status` event when bd recorded a change of state (added 2026-11-17): `ready → done` at bd's `closed_at` (else `updated_at`) by `closed_by` (else the importer's actor) for a `closed` issue; `ready → held` at `updated_at` by the importer's actor for `blocked`, `deferred`, and any status mapped to `held`. `open`, `in_progress`, and tombstones get no event. `ready` as the old value is a guess, since bd kept no earlier status; it is the right one for most issues and harmless where it is wrong.

- **Import keeps original IDs.** `bd-abc` stays `bd-abc`, including old dotted child IDs like `bd-abc.1`, so references in old commits still resolve. New issues use the repo's prefix. Import is all-or-nothing: on any problem (including a cycle) nothing is imported, and every problem in the file is reported at once; a `blocks` link from an issue to its own ancestor is dropped and counted instead (tess-sud, 2026-12-01). Old statuses map per [ADR-0009](../docs/adr/0009-status-model.md); old `tombstone` → retired; `parent-child` → `parent`; `blocks`, `related`, `discovered-from` carry over; `duplicates`, `supersedes`, and any other type → `related`.
- **`tess sync` in loop 1** exited 0 and printed `sync: not available yet` to stderr. Loop 2 replaces it (below).
- **Retired issues** never match a partial ID, so `show` needs the exact ID. They're excluded from `list` even with `--all`; `list --retired` lists only them.
- **ID shape.** `<prefix>-<base36>`, where base36 is lowercase `[0-9a-z]`, at least 3 characters, and never contains a dot for new issues ([ADR-0017](../docs/adr/0017-flat-immutable-ids.md)).

## Loop 2: sync and doctor

The contract for [sync.md](../docs/design/sync.md). Scripts: `sync.txtar` (two copies through a bare remote, in the work directory), `sync_inbox.txtar` (a restricted copy's inbox, ADR-0024), `doctor.txtar`, and changes to `cli.txtar` and `init.txtar`. The simulator in `sim/` is the rest of the contract and is locked like everything here.

### What the binary must provide

- `tess sync [--remote NAME] [--dry-run]` and `tess doctor [--remote]`, both in the orientation.
- A copy is a git repository with its own common dir, so two `git init` directories with the same remote are two copies. The remote is any git remote; the scripts use a bare repository on disk. Nothing in the scripts names the ref the transport fetches into.
- `TESS_NOW` fixes every timestamp sync writes, including the commit's, and is the time the conflict rule compares, so a script orders edits across copies by setting it.
- Errors are the usual envelope. Codes: `no_remote`; for a remote that gave no answer, by git's reason, `host_unresolved`, `connection_refused`, `connection_timed_out`, `network_unreachable`, `auth_failed` (any credential or key problem; the message says no more than git does; when git's output carries `access denied by the git proxy`, the hint names Check repository status in Claude's GitHub settings instead of a terminal login, tess-tls, 2026-12-08), `remote_not_found` (the URL is not a repository), and `offline` for a reason git words some other way; `push_rejected`, `conflict`, `prefix_mismatch`, `format_unsupported`, `busy`; and `not_initialized` as everywhere. After a failed sync nothing has changed: the database, and `refs/tess/sync` in the copy's repository, are as before.

### Sync output (suite decision)

Plain mode: one line per resolution on stderr, then one summary line on stdout.

```
resolved t-a3f title: kept "From b" (other copy, 2026-01-03T00:00:00Z), dropped "From a" (this copy, 2026-01-02T00:00:00Z)
dropped t-a3f title: issue was retired at 2026-01-05T00:00:00Z
dropped t-9f2 blocked_by t-a3f: would make a dependency loop
fetched 2 issues, pushed 1, resolved 1
```

The summary is `fetched N issues, pushed N, resolved N` (`issue` when N is 1; `resolved` only when non-zero), `up to date` when nothing moved either way, and `would push N` (plus `would fetch N`) with `--dry-run`. `fetched` counts issues the merge changed from this copy's point of view (new or changed from the remote); `pushed` counts issues changed from the remote's (new or changed here). With `--json`, stdout is:

```json
{"remote": "origin", "fetched": 2, "pushed": 1, "dry_run": false, "initialized": false,
 "resolved": [ {"issue": "t-a3f", "field": "title", "kept": "From b", "dropped": "From a", "won": "remote", "reason": "later",
                "kept_at": "2026-01-03T00:00:00Z", "dropped_at": "2026-01-02T00:00:00Z"} ],
 "inbox": null, "inboxes": [], "remote_added": null}
```

`remote_added` is the URL `origin` was added with when the sync ran in a cloud session (`CLAUDE_CODE_REMOTE=true`) in a repository with no remote and `TESS_REMOTE` set, else `null`; plain mode then prints `added remote origin URL from TESS_REMOTE` on stdout before the summary. Outside a cloud session, or with a remote already there, nothing is added (tess-jr6, 2026-12-08).

`field` is a unit of the merge: a scalar field name, `status` (the status and its reason together; `kept`/`dropped` are the status values), or a collection name (`labels`, `blocked_by`, `related`, `discovered_from`) with the element as `kept`/`dropped`. `won` is `local` or `remote`. `reason` is `later` (the later event won), `retired` (dropped because the issue had been retired first; `kept` is the retiring side's value), or `cycle` (a link dropped to keep the hierarchy rules; `field` is `blocked_by` or `parent`, `dropped` the other issue's ID, `kept` null; the merge also records the drop as an event on the issue, `blocked_by X → null` or `parent P → null`, by `tess:merge` at `dropped_at`, with an ID derived from the add event's so every copy writes the same one; the copy that made the link then loses it at its next sync with no resolution reported, tess-a7m), or `orphan` (a retired parent restored because the merge left a live child under it, 2026-12-04, tess-b8c; `field` is `retired_at`, `kept` null, `dropped` the retire time, `won` the side whose child it is, `dropped_at` the retire's time and `kept_at` the child's `updated_at`; recorded as `retired_at T → null` by `tess:merge` at `dropped_at`; plain output `restored P: retired T, but a live issue has it as parent`). Every resolution also leaves one comment by `tess:merge` on the issue, worded the same on every copy ([sync.md](../docs/design/sync.md), "Events and comments"): `{"author": "tess:merge", "text": "Sync kept title \"From b\" (tester, T) and dropped title \"From a\" (tester, T0)."}`, created at the later of the two deciding events' times. `kept_at` and `dropped_at` are the times of the events that decided the unit on each side, as the plain output prints them: for `later`, each side's latest new event; for `retired`, `kept_at` is the retire's time; for `cycle`, `dropped_at` is the dropped link's event. Null when that side had no event. `resolved` is always an array.

`inbox` and `inboxes` are the two keys of ADR-0024, always present: `inbox` is the branch a restricted copy (`CLAUDE_CODE_REMOTE=true`) sent on, `claude-ea365d5c-k3x9` under `refs/heads/tess/inbox/`, or null for a copy that pushed the sync ref; `inboxes` is the array of inboxes this sync folded, `{"name": ..., "removed": true}`, empty when none. A restricted copy's summary line is `fetched 0 issues, pushed 2 to inbox NAME` when it sent something; a sync that folded adds `, folded N inbox[es]` and prints `folded inbox NAME` on stderr for each, before the summary and after the resolutions. A restricted copy's `pushed` counts what the inbox carries, and counts an issue again at each sync until the fold.

`--dry-run` fetches, merges and reports; it pushes nothing, writes nothing to the database, and leaves `refs/tess/sync` where it was. For a restricted copy it says `would push N to inbox NAME`; a sync with inboxes to fold says `, would fold N inbox[es]` and lists them in `inboxes` with `removed` false.

A copy with no database file: when the remote's ref holds a snapshot, sync creates the database with the snapshot's prefix and then syncs as usual; `initialized` is true, and plain output starts with the line `initialised <path> with prefix <p>`. When the remote has no ref, or there is no remote, sync is `not_initialized` and creates no file. A database file that is present but cannot be opened is that error (`internal`), never replaced.

### Doctor output (suite decision)

Plain mode, one block per check: the level, the check's name, and its facts, one `name: value` per line, the first on the check's line and the rest aligned under it; then any problems, one per line; then a `fix:` line when there is one. The level column is six wide and the name column is the longest name in the report plus two (tess-hmd, 2026-12-20; until then each check was one detail in a twelve-wide name column, which `other_trackers` overflowed, and there was no `tess` check).

```
ok    tess            version: v0.3.0 (go1.27.3)
                      revision: 0123456789ab
ok    git             version: 2.56.0
ok    repository      path: /path/.git
ok    database        path: /path/.git/tess.db
                      schema: 1
                      issues: 12
ok    prefix          prefix: t
info  remote          configured: none
                      fix: git remote add origin URL, then tess sync
info  sync            last: never
info  hooks           settings: .claude/settings.json
                      installed: none
                      fix: tess setup claude
ok    other_trackers  found: none
info  config          path: /home/u/.config/tesserae/config.json
                      file: none
                      fix: tess config set KEY VALUE writes one; tess config list shows the keys
info  theme           theme: built-in
```

With `--json`, stdout is an array of `{"check", "level", "facts", "problems", "fix"}` in that order: `facts` an object of name to string, in the order plain mode prints them; `problems` an array of strings, present only when there are any; `fix` `null` when there is none. Checks, in order: `tess`, `git`, `repository`, `database`, `prefix`, `remote`, `sync`, `hooks`, `other_trackers`, `config`, `theme`. Exit 1 only when some level is `fail`; `warn` and `info` exit 0. `tess` is always `ok`: `version` is the build's version and Go toolchain as `tess version` says them, and `revision` the commit, with `, modified` when the checkout was, present when the binary records one. `git` has `version`, or `error` when it fails. Outside a git repository, `repository` fails with `error` and the checks after it are skipped (absent from the output); ok, its `path` is the common directory and `objects` names the object format when it is not sha1. Without a database, `database` fails with `path` and `error` and the fix `tess init`; ok, it has `path`, `schema` and `issues`. `prefix` has `prefix`. `remote` is `info` with `configured: none` when none is configured and `ok` with `name` and `url` when one is; with `--remote` it asks the remote for the sync ref (one `ls-remote`, nothing fetched) and adds `reachable: yes`, and an unreachable remote is `warn` with `error`, not `fail`; several remotes and no origin is `warn` with `remotes` and `error`. `sync` has `last`, `never` or the time in RFC 3339, and after a sync `changed since`, `none` or `N issues`; it is `warn` with `last try: failed (CODE)` when the last try failed with a code other than `no_remote`, or with `snapshot: gone from git; the next sync merges without it` when the local snapshot ref is gone; when another sync holds the lock, `running` says `a sync is running now (pid N, for D)`, and after five minutes that becomes a `warn` naming the process. `hooks` has `settings`, the file, and `installed`, the events found or `none`: `info` with the fix `tess setup claude` when `tess setup claude` has not been run; `ok` with `tess`, the binary `PATH` finds, when its hooks are there and that binary is the one running; `warn` with `missing` when one event is there and not the other, with `tess: not on PATH` when the hooks are there but `tess` is not (the fix names the running binary's directory), or with `tess` and `this tess` when `PATH` finds a different one. `other_trackers` has `found`, `none` or a count, and one problem per finding: another tracker's hooks on `SessionStart` or `SessionEnd` in the repo's Claude settings (`.claude/settings.json` or `.claude/settings.local.json`) or the user's (`$CLAUDE_CONFIG_DIR/settings.json` when that is set, else `~/.claude/settings.json`), any hook command naming `bd` or `beads`, or the repository's `.beads/` directory; `warn`, and nothing is changed. Doctor reads only those three settings files, the repository root, and `PATH` for `tess`. `config` has `path` and is `ok` when the file was read; `info` with `file: none` and the fix naming `tess config set KEY VALUE` when there is none; `warn` with `error`, the JSON error's line or the key and the bad value, and a fix when it could not be used. `theme` (tess-sy6) has `theme`: `info` with `built-in` when `display.theme` is unset or the config file cannot be used; otherwise `path` too, and `ok` when the file loaded whole; `warn` with `file: none, so the built-in theme applies` when it is missing, with `error` when it cannot be used, or with `ignored: N entries, each at its built-in look` and one problem per bad entry, every one of them, when it has any; each `warn` has a fix naming `tess config unset display.theme` or `tess config theme NAME`.

### Hooks

`tess hook session-start` runs the sync first (ten-second deadline, unless `source` is `compact`) and its `Last sync` fact becomes `Last sync: just now` after a success, `Last sync: never` when the copy has never synced and the sync could not run (no remote), and `Last sync: not synced (<code>)` when the sync failed for another reason; a copy that synced before and fails now says `Last sync: <when>, not synced now (<code>)`. When the ten-second deadline ended the sync, the code reads `timed out; run tess sync to finish any login`, and `auth_failed` reads `auth_failed; run tess sync to log in`, since a credential prompt may have been waiting on the user. The hook runs git with its terminal prompt off. "Just now" is under a minute by the clock. On a fresh clone with no database, the hook's sync creates it from the remote as `tess sync` would, and the facts follow; with no remote snapshot to create it from, the hook stays silent as before. The hook still exits 0 and prints nothing to stderr. In a cloud session whose repository has no remote and `TESS_REMOTE` is set, both hooks add `origin` from it before their sync, and session-start's facts gain a line `Remote: origin added from TESS_REMOTE, URL` after `Last sync` (tess-jr6, 2026-12-08). `tess hook stop` (tess-tls, 2026-12-08) prints nothing and exits 0 always; in a cloud session with an issue changed since the copy last sent (`sync.inbox_sent`) it runs the restricted sync and waits, with a 50-second deadline; with nothing new, outside a cloud session, or without a database, it does nothing.

### The simulator (`sim/`)

Property tests and red-team scenarios over two or three copies in temp directories, syncing through a bare repository, all in-process, no network. They use exactly this Go API, which `internal/sync` must export (package name `sync`):

```go
type Snapshot struct {
    Config   Config
    Issues   map[string]*Issue     // by issue ID
    Comments map[string]*Comment   // by comment ID
    Events   map[string]*Event     // by event ID
    Texts    map[string]string     // by hash
}
type Config struct { Format int; Prefix string }
type Issue struct {
    ID, Title, Description, Design, AcceptanceCriteria, Notes, Type string   // texts are hashes
    Priority int
    Status string                              // the stored status, never waiting
    StatusReason, Assignee, Owner *string
    Labels []string
    Parent *string
    BlockedBy, Related, DiscoveredFrom []string   // Related: on the smaller ID only
    DueAt *time.Time
    CreatedAt time.Time
    CreatedBy string
    UpdatedAt time.Time
    RetiredAt *time.Time
}
type Comment struct { ID, IssueID, Author, Text string; CreatedAt time.Time }
type Event struct { ID, IssueID string; ChangedAt time.Time; ChangedBy, Attr string; OldValue, NewValue any }
type Resolution struct { Issue, Field string; Kept, Dropped any; Won, Reason string; KeptAt, DroppedAt time.Time }   // as in the JSON above; zero time = null
type Options struct { Dir, DBPath, Remote string; DryRun bool; Now func() time.Time; Actor string; NoPrompt bool }   // NoPrompt: git asks for no password on the terminal
type Result struct { Remote string; Fetched, Pushed int; Resolved []Resolution; DryRun bool }

func (s *Snapshot) Files() map[string][]byte                       // the canonical tree, path -> bytes
func Merge(lkg, ours, theirs *Snapshot) (*Snapshot, []Resolution, error)   // pure; nil lkg or theirs is empty
func Load(ctx context.Context, dbPath string) (*Snapshot, error)   // the database as a snapshot
func Run(ctx context.Context, o Options) (*Result, error)          // the whole sync; errors are *tracker.Error
```

`Resolution.Kept`/`Dropped` hold the JSON values (`string`, `float64`, `nil`). `Files()` must give byte-identical output for equal snapshots, whatever copy produced them. The simulator drives copies through `tracker.Init`, `tracker.Open` and the `Tracker` interface, one shared clock that advances one second per call so no two events share a time, and one actor name per copy. What it checks after every run, with every copy synced twice at the end: all copies' `Files()` are identical; every event and comment any copy made is in every copy, every event by `tess:merge` matches a `cycle` or `orphan` resolution some sync reported, and the comments by `tess:merge` are on exactly the issues resolutions were about; every unit of every issue holds the value of its latest event anywhere, the merge's removal events included, except a unit a resolution with reason `retired` named; and the hierarchy rules hold on the result. A run in which two copies' new issues collide on an ID is expected to fail with `conflict` and is counted, not failed.

`TESS_SIM_RUNS` sets how many random runs (default 25; `-short` runs 5). A failure prints the seed and the operation log; `TESS_SIM_SEED` replays one seed.

## Loop 3: display

The contract for [display.md](../docs/design/display.md). Scripts: `medium.txtar` (the medium row and tree headers), `long.txtar` (the long form), `symbols.txtar`, `color.txtar` (`--color`, the environment, stderr), `config.txtar` (the config file and doctor's check), `config_command.txtar` (`tess config`) and `theme.txtar` (theme files); they were one `display.txtar` until 2026-12-13, when three defects hiding behind its first failing line made the case for a script per section. Also changes to `list.txtar` (two symbols), `cli.txtar` (no symbol in an error) and `doctor.txtar` (a ninth check). Nothing here can see a terminal, so what a terminal adds (colour by default, truncation to the width, bold headings) is tested by the loop's own unit tests at the rendering seam, not by scripts.

### What the binary must provide

- **`--color WHEN`**, a global flag on every command, `WHEN` one of `auto`, `never`, `always`; anything else is `invalid_argument`. `auto` (the default) styles only when stdout is a terminal and `NO_COLOR` is unset or empty; a non-empty `CLICOLOR_FORCE` makes it `always`. `always` writes escape sequences even to a pipe, which is how the scripts see styling at all: they look for `ESC [`. `never`, and `NO_COLOR` under `auto`, write no escape sequence of any kind, bold and faint included. `--json` output never carries an escape sequence whatever the flag says. stderr follows the same flag, environment and file; only the terminal test is its own, which the scripts cannot see, so they check that `always` styles an error on stderr and that `--json` never does (2026-12-13).
- **The user config file**, read from `$XDG_CONFIG_HOME/tesserae/config.json`, else `~/.config/tesserae/config.json` (`%AppData%\tesserae\config.json` on Windows); the directory was `tess/` until 2026-12-20 (tess-sy6). The harness clears `XDG_CONFIG_HOME` and `CLICOLOR_FORCE` as it clears `NO_COLOR`, and gives every script its own `HOME`, so no developer's file leaks in; `display.txtar` points `XDG_CONFIG_HOME` into its work directory. Shape: `{"display": {"color": "auto|never|always", "symbols": "unicode|ascii|nerd-font", "theme": "NAME"}}`. Unknown keys are ignored. `theme` names a theme file (below); a value with a path separator, or empty, is a bad value. Precedence for `color`: the flag, then the environment, then the file, then `auto`. A file that is not valid JSON, or holds a value outside the sets above, or a null or non-string value, counts as absent as a whole for every command (the defaults apply, nothing is printed) and is reported by `doctor`.
- **Theme files** (tess-sy6, 2026-12-20). A theme is `$XDG_CONFIG_HOME/tesserae/themes/NAME.json`, named by `display.theme`: `{"colors": {ROLE: COLOUR, ...}, "symbols": {SET: {STATUS: GLYPH, ...}, ...}}`, both sections optional, roles and statuses spelled as display.md spells them, a colour an ANSI name (`red`, `bright-blue`), `default`, `faint`, `#rrggbb` or `0`-`255`, a glyph one cell wide. The file lays over the built-in theme: what it leaves out keeps the built-in look. Each bad entry, an unknown role, set or status, a colour in none of the forms, a glyph that is not one glyph, is ignored on its own, the rest of the file applies, and the problems are listed, in file order, as `colors.ROLE is not a role`, `colors.ROLE is VALUE, not an ANSI colour name, default, faint, #rrggbb or 0-255`, `symbols.SET is not a symbol set; the sets are ...`, `symbols.SET.STATUS is not a status`, `symbols.SET.STATUS is VALUE, not one glyph`. A named file that is missing, or not a JSON object, or whose `colors` or `symbols` is not an object, means the built-in theme for every command; only doctor says so. `tess config set display.theme NAME` is a command-line error when there is no such file (`NAME is not a theme: no file at PATH`). `tess config theme` prints the theme in use as a theme file, every role and every set, two-space indented with a trailing newline, JSON whatever `--json` says; `tess config theme NAME` prints that file laid over the built-in theme and its problems on stderr one per line, exit 1 when there are any, `invalid_argument` when there is no such file and `config_invalid` when it cannot be used. An exact colour is written at the terminal's depth, read from `TERM`, `COLORTERM` and their kin and never by asking the terminal: 24-bit (`38;2;r;g;b`) where the environment says truecolor, the nearest of 256 (`38;5;n`) or of the sixteen otherwise; a name is a palette index at every depth; the depth is never below the sixteen, so `--color=always` into a pipe styles as before.
- **Symbols.** The `unicode` set is the default: `○` ready, `◷` waiting, `◐` in-progress, `≈` pending-review, `⊝` held, `✓` done, `×` omit. The `ascii` set: `R`, `W`, `I`, `P`, `H`, `D`, `O` in the same order, the first letter of each status (tess-hwz, 2026-12-20; `o`, `w`, `>`, `~`, `=`, `x`, `-` before, whose `~` and `-` read alike and whose `=` and `x` looked like the unicode set's `≈` and `×`). The `nerd-font` set is chosen in the build and not tested here beyond being accepted. Errors still print `error:` and never a status symbol.
- **`doctor`** gains a check, `config`, after `other_trackers`, shaped as "Doctor output" above says: `ok` when the file was read; `info` with a `fix:` naming `tess config set KEY VALUE` when there is none, an `info` with a fix as `remote` without a remote is, since a missing file is a fact and the fix is how to have one (tess-s6t, 2026-12-19); `warn` with what was wrong (the JSON error, or the key and the bad value) and a `fix:` when it could not be used. The exit status rule is unchanged.
- **`tess config`** reads and writes that file; it runs outside a git repository too, since the file is the person's and not the repository's (tess-s6t, 2026-12-19). Four verbs, git's since 2.46: `list`, `get KEY`, `set KEY VALUE`, `unset KEY`; bare `config` is a command-line error. The keys are a closed set, `display.color`, `display.symbols` and `display.theme`; an unknown key, or a value outside the key's set, is a command-line error (`invalid_argument`, the message naming the keys or the values). `get` prints the key's effective value, which is the file's when the file sets it and the default when it does not, never an error for an unset key: plain `ascii`, or `unicode (default)`; JSON `{"key", "value", "source"}`, `source` being `file` or `default`. `list` prints every known key the same way, in key order, plain as two columns (`display.color    auto (default)`), JSON as an array of the `get` objects. `get` and `list` read the file and not the environment: `display.color` is the file's `always` even under `NO_COLOR`. `set` reads the file as raw JSON, changes the one key, and writes the whole back two-space indented with a trailing newline, so keys tess does not know survive; it creates the directory (0755) and the file (0644) when there is none; plain `display.symbols = ascii`, with `created <path>` on the line after when the write made the file; JSON `{"key", "value", "path", "created"}`. `unset` takes the key out the same way; a key that is not set, or no file, is exit 0 and nothing is written: plain `unset display.color`, or `display.color was not set`; JSON `{"key", "path", "removed"}`. A file that cannot be used is `config_invalid` (see Errors): a bad value under a known key stops `get` and `list`, which would otherwise show a value tess is not using, and not `set`, which replaces it.

### The medium row (suite decision)

Every issue line in `list` and `ready`, flat or under a tree header, is the medium row: the symbol, the ID, `P<n>`, the type word, the title, and the labels when the issue has any, joined by a comma and a space. Columns are separated by two or more spaces: the ID, priority and type columns are padded to the widest value in the list, and the title is padded only when a labels column follows it on that line. No line ends in whitespace. Type words are `task`, `bug`, `feat`, `epic`, `chore`. Off a terminal nothing is truncated. A tree header (an ancestor that is context, not a result) keeps the short shape `<symbol> <id> <title>`.

```
○ t-7kq  P1  task   Add token refresh    auth, ui
○ t-m2x  P2  bug    Rotate signing keys
◷ t-abc  P1  epic   Auth overhaul
```

### The claim hint (suite decision)

Script: `claim_hint.txtar` (tess-jh3, 2026-12-21). With `CLAUDECODE=1`, `show`, `ready` and `list` write one line to stderr after their output, `hint: claim an issue before you work on it: tess status ID in-progress`, when at least one issue they print has the status `ready` (the displayed status, so not a waiting one): `show` puts the IDs of the ready issues among its arguments, in argument order and separated by a space, where `ID` is; `ready` and `list` print `ID` as it stands. The line is the same with and without `--json`, stdout is unchanged, and the exit status is 0. No hint: without `CLAUDECODE=1`, from `show --field`, when nothing printed is ready, and from every other command.

### The long form (suite decision)

`show ID` prints a headline, the title, the fields that have a value, and then the sections. The headline is `<symbol> <id>  P<n>  <type>`, with two spaces between parts, and `  held: <reason>` or `  omit: <reason>` appended when the issue is held or omitted with a reason. The title follows on its own line, then a blank line. Fields come one per line as `<key>` padded to the widest key present plus two spaces, then the value; `status` always appears and is first, its value the status word as the symbol shows it (`ready`, `waiting`, `in-progress`, `pending-review`, `held`, `done`, `omit`), so a person who does not know the symbols yet can learn them from any issue (2026-12-20, tess-85c; there was no such field until then, the headline's symbol carrying it alone); after it only fields with a value appear, in this order: `parent`, `owner`, `assignee`, `labels`, `due`, `blocked by`, `blocks`, `children`, `related`, `discovered from`, `discovered`, `created`, `updated`, `retired` (`owner`, `discovered`, `retired` and the omit reason added 2026-12-13, tess-eu0: every stored field with a value is shown; `blocked` and the previous status are not stored fields). An issue reference is the short form `<symbol> <id>`; lists of them are joined by a comma and a space, in display order. `created` is `<time> by <actor>`. There is no `type` or `priority` field: the headline carries them as words. Then, each preceded by a blank line and introduced by a heading on its own line with no colon, the texts that are set, `Description`, `Design`, `Acceptance`, `Notes`, their lines indented two spaces; `Comments`, as before but under this heading; and `Tree`, the children as medium rows indented two spaces, when there are children; with `--tree` the children's children follow each, indented two more, and blockers appear only in `blocked by` (2026-12-13, tess-9ko). `--history`, `--field` and several IDs behave as before.

```
⊝ t-7kq  P1  task  held: waiting on legal
Add token refresh

status    held
parent    ◷ t-abc
assignee  alice
labels    auth, ui
created   2026-01-01T00:00:02Z by tester
updated   2026-01-01T00:00:09Z

Description
  Body text
```
