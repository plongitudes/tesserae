---
status: accepted
date: 2026-11-09
---

# Agent context integration: the CLI first, plus a small committed skill and two hooks

Based on [the research note](../research/2026-11-agent-context-integration.md). We adopt only what current Anthropic guidance recommends, and nothing it recommends against.

1. **Agent-grade CLI** (no standing context): example-rich `--help` on every command; `tess` with no arguments prints ~10 lines of orientation; JSON errors carry a stable `code` and a one-line `hint`; short factual notes on stderr only when true (e.g. "3 local changes not yet synced").
2. **Actor detection in the binary**: if `TESS_ACTOR` is unset or empty and `CLAUDECODE=1`, `changed_by` is `claude:<first 8 of CLAUDE_CODE_SESSION_ID>`. Supersedes the plugin-set identity in [ADR-0013](0013-field-level-event-log.md).
3. **One committed skill**, `.claude/skills/tess/SKILL.md`: ~300-character description, 40–60 line body (work loop, JSON fields, "run `tess sync` when you finish a unit of work"). *Amended 2026-12-16 (tess-yxb)*: the finish step also asks for one close-out comment (what was decided, what surprised you, what changed from the plan) before `done`; it had lived only in a user's global CLAUDE.md, aimed at the notes field, and belongs where every repository gets it., `allowed-tools: Bash(tess *)`.
4. **SessionStart hook** in `.claude/settings.json`: on startup/resume runs `tess sync` with a short timeout and prints 3–6 lines of facts, never instructions (command-style injected text can trip prompt-injection defences); after compaction, prints the facts again without syncing.
5. **SessionEnd hook**: starts a detached `tess sync` and exits (SessionEnd gets ~1.5 s). Best effort; the skill's "sync when done" is the main path. *Amended 2026-12-08 (tess-tls)*: taken out. Real cloud sessions showed that neither archiving nor deleting a session runs SessionEnd, and on a laptop the detached sync was best effort beside the skill's rule; a `Stop` hook, run when the agent finishes a turn, took its place as the cloud push point (ADR-0024), syncing there when an issue changed since the copy last sent and doing nothing elsewhere. `setup claude` removes the old hook from settings it wrote.
6. **`tess setup claude [--check|--remove]`** writes 3–5 and a `Bash(tess *)` allow rule. Re-running is a no-op: it never duplicates hooks or rules, and changes no file that is already current.

Standing context is ~150–250 tokens, against 1–2k for the old `bd prime`.

## Not used (recommended against or not useful for tess)

An MCP server (a CLI is cheaper and pipeable); a `CLAUDE.md` block; output styles; a subagent; Stop, UserPromptSubmit, and PreCompact hooks. A plugin may come later as a second install channel for local-only use; it doesn't load in cloud sessions, which were deferred when this was written and are now handled by [ADR-0024](0024-cloud-inbox-branch.md).

## Scope notes

- Installing the `tess` binary on machines is out of scope; the user handles it. Amended 2026-12-03 (tess-4v5): one exception, a Claude Code cloud session, which has Go and no tess and where nothing but the hook command itself runs before tess could. The SessionStart hook command installs tess there with `go install` when it is missing, puts it on the session's PATH through `CLAUDE_ENV_FILE`, and on failure prints one line and lets the session go on. The environment's setup script stays the recommended place to install it.
- Hooks fail quietly: if `tess` is missing, or sync is slow or offline, the session starts normally with at most one line saying so.
- No `AGENTS.md` mention for other agents.
