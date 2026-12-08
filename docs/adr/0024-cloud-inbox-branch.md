---
status: accepted
date: 2026-12-03
---

# A copy that cannot push the sync ref sends an inbox branch

Claude Code cloud sessions reach GitHub through a proxy that "rejects branch deletions and pushes of anything other than a branch" ([cloud environments, GitHub proxy](https://code.claude.com/docs/en/cloud-environments.md#github-proxy)). Such a copy can fetch `refs/tess/sync` and build its database from it ([ADR-0004](0004-sync-over-unchecked-out-git-ref.md)), but cannot push the ref, so its work would never get back. It is a *restricted copy*, and it sends an *inbox* instead (GLOSSARY).

## Rules

- A restricted copy's `tess sync` fetches and merges as any sync does, then writes the merged snapshot as a commit whose parent is the remote's sync commit it merged against, and pushes that commit to `refs/heads/tess/inbox/<actor>-<copy>`, replacing what the branch held. The tree is the one of [ADR-0011](0011-sync-ref-layout.md); nothing new is read or written. Its local ref follows the remote's snapshot, not its own, so what it has sent stays new against the LKG and every inbox carries all of it until an unrestricted copy folds it. It folds no inboxes itself: it could neither push the fold nor delete the branch.
- An unrestricted copy's `tess sync` fetches the remote's inbox branches with the sync ref and folds each into its merge: a three-way merge with the inbox's parent as the base, before the push. Once the sync is through (pushed, written, local ref moved) it deletes each folded branch, on condition that it is still at the commit folded. Folding is idempotent (the inbox's events are already in the union and its units compare equal), so two copies folding the same inbox at once is settled by the existing compare-and-swap push and needs no lock of its own.
- The branch is named for its sender: the actor, which in a cloud session is the `claude:<session>` written into the events it carries, in the characters a ref allows (`claude-ea365d5c`), then the copy's ID, four random characters made at its first restricted sync and kept in its database (`sync.copy`), so two copies with one actor never write one branch. A branch exists from a restricted sync until the next unrestricted one.
- The mode is `CLAUDE_CODE_REMOTE=true`, the variable Claude Code sets in cloud sessions, read by tess itself: `tess sync` and the hooks all take the same road without a flag. The push point is the `Stop` hook, run when the agent finishes a turn: in a cloud session it syncs when an issue changed since the copy last sent (`sync.inbox_sent`), and waits, since the machine may not outlive the session (amended 2026-12-08, tess-tls; it was the session-end hook before). The session-start hook's command installs tess first in a cloud session that lacks it (tess-4v5; ADR-0019, scope notes).

## Why not something else

- **A file on the work branch** (`.tess/inbox/<session>.json`, the idea on file in ADR-0004): a new format with a new reader; it leaves the machine only if the agent commits it; it shows up in code review; and once merged it sits in the default branch until someone removes it, which tess will not do, since it never commits to code branches.
- **A permanent `tess/sync` branch** in place of the ref: rejected in ADR-0004 for branch-list clutter and CI exclusions. Inbox branches are short-lived and exist only when cloud sessions are used; the trade-off is different.
- **Trying the ref and falling back on the proxy's rejection**: the fallback would hang on recognising the proxy's wording, which can change, and a laptop whose push is rejected for another reason must stay `push_rejected`.
- **The session ID as the branch name**: it changes on resume, and two copies with one `TESS_ACTOR` would overwrite each other's unfolded inbox. The copy ID is cheap.
- **Restricted copies folding each other's inboxes**: they could read them, but every change they folded would ride out again as their own, and the branches would never be removed. Two concurrent cloud sessions see each other once a laptop syncs.
- **Warning when the proxy allows the push after all**: the proxy "doesn't limit which branches a push can update", so a branch push is the documented road; nothing to check.

## Consequences

- A cloud session's issue changes reach the other copies at the first unrestricted sync after it, usually the laptop's next session start. Until then the branch is visible on the remote; its name says whose it is.
- A CI workflow with an unfiltered `on: push` runs on an inbox branch. Filter it to the branches that matter.
- `pushed` in a restricted sync counts what the inbox carries, and the same issue is counted again by each sync until the fold. `tess sync --json` carries `inbox` (the branch sent, or null) and `inboxes` (the ones folded, each with whether its branch was removed).
- An inbox left on the remote, because its sender pushed again during the fold or the removal could not reach the remote, is folded again next time to the same result, then removed.
- Seen from real cloud sessions (tess-tls, 2026-12-08): the proxy let the inbox branch through, and the next local sync folded and removed it. SessionEnd delivered nothing: first because SessionEnd hooks share a 1.5-second budget unless the entry names a longer `timeout`, and then, with a 60-second timeout in place, because neither archiving nor deleting a session from the web runs the hook at all; the VM is discarded with whatever was not sent. So the end of a session is not a moment tess can use there. The push point is now the `Stop` hook, which runs when the agent finishes a turn, with the usual ten-minute budget for a command hook: it syncs when something is new since the copy last sent, so a turn that touched no issue costs nothing, and the agent waits a few seconds at the end of a turn that did. The SessionEnd hook was taken out (ADR-0019 amendment).
- Also seen: a session started with `claude --cloud` from a terminal is cloned from a bundle of the local checkout (`clone: from /home/user/.seed.bundle`) and has no git remote, no sync ref and one branch, although the proxy reaches GitHub with credentials; a session started on claude.ai is a clone with `origin`. This decision assumed `origin`. So `tess setup claude` records the local `origin`, normalised, as `env.TESS_REMOTE` in the committed settings, and in a cloud session where the repository has no remote the hooks and `tess sync` add `origin` from it first (tess-jr6). The URL has to travel in the repository because nothing in the bundled VM names it.
