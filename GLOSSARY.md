# tesserae

A local-first issue tracker for a developer and their coding agents, shared across worktrees and machines.

## Language

### Issues and their state

**Issue**:
A single unit of trackable work, with a title, status, priority, and links to other issues.
_Avoid_: bead, tessera (project name only), task (a task is one issue type), ticket

**Ready**:
Not started. Setting an issue to ready puts it in the queue; it shows as ready only while it isn't blocked and has no open children, and as waiting otherwise.
_Avoid_: unblocked, available, rdy

**Waiting**:
How a ready issue shows while it's blocked or has open children. Derived, never set.
_Avoid_: wtg, pending

**Blocked**:
The condition of having an active blocker, or an ancestor that is blocked or held. Any issue can be blocked; for not-started issues it shows as waiting.

**Active blocker**:
An issue that another issue depends on via a `blocks` link and that isn't done or omitted.

**In progress**:
Someone is working on the issue.
_Avoid_: ip, wip, started

**Pending review**:
The work is finished and waiting for someone to review it.
_Avoid_: in review, rev

**Held**:
Deliberately not moving, with a reason: a pause by choice, or a wait on something outside the tracker.
_Avoid_: deferred, on hold, stuck, paused

**Done**:
Finished and accepted.
_Avoid_: closed, final, complete

**Omit**:
Real work that was dropped without being done. Stays in history.
_Avoid_: cancelled, won't fix

**Retired**:
An issue that shouldn't have existed (a mistake, duplicate, or test), hidden everywhere but still restorable. Not a status: any issue can be retired.
_Avoid_: deleted, archived, tombstone

**Live**:
An issue that isn't retired, whatever its status. A done issue is live; a retired one is not.
_Avoid_: active (that's a blocker), existing

**Orphan**:
A live issue whose parent is retired. tess leaves none standing: bringing the child back brings the parent back with it.
_Avoid_: dangling child, detached

**Label**:
A freeform tag on an issue, for grouping and filtering. Labels never change status, readiness, or type; the tool gives no label a built-in meaning.
_Avoid_: tag (in docs), category

**Event**:
A recorded change to one attribute of one issue: who, when, old value, new value.
_Avoid_: audit entry, log line

### Links between issues

**Dependency**:
A typed, directed link from one issue to another.
_Avoid_: relation, edge (in prose)

**Readiness-affecting dependency**:
A `blocks` or `parent` dependency: the only types that can make an issue blocked or form a cycle.

**Parent / child**:
The two ends of a `parent` dependency. A parent can have any number of children; a child has at most one parent. IDs don't reflect the hierarchy.
_Avoid_: epic/subtask (epic is an issue type)

### Sharing

**Sync**:
Exchanging issues with other copies of the same tracker over git.

**Copy**:
One machine's database of the tracker. Worktrees on one machine share a copy.
_Avoid_: replica, node, peer

**Snapshot**:
The whole state of one copy at one moment, as exchanged by sync.

**Last known good (LKG)**:
The snapshot this copy and the remote last agreed on; what a merge compares both sides against. "Good" means agreed, not validated.
_Avoid_: base, ancestor

**Restricted copy**:
A copy whose remote lets through a push of a branch and nothing else, as a Claude Code cloud session's does. It fetches like any copy and sends an inbox instead of pushing.

**Inbox**:
The snapshot a restricted copy sends on a branch of its own, for the next sync of an unrestricted copy to fold into the shared issues and remove.
_Avoid_: outbox, queue, mailbox

**Conflict**:
Two copies changed the same field of the same issue since the LKG. Changes to different fields of one issue are not a conflict.

**Bridge**:
A connection that maps issues to and from a remote tracker (GitHub, Jira, and so on). Remote trackers are never the store.
_Avoid_: backend, plugin, integration

### Presentation

**Workable**:
An issue someone can act on now: ready or in progress. Everything else (waiting, held, pending review, done, omitted) is not workable, whatever its priority.
_Avoid_: available, actionable, open

**Form**:
How much of an issue a display shows: short (its symbol and ID), medium (one line), or long (everything). A command chooses the form for each place an issue appears; the reader does not.
_Avoid_: mode, verbosity, level

**Role**:
What a piece of displayed text means (a status, a priority, a heading, a label), named independently of how it looks. Styling is applied to roles, never to text directly.
_Avoid_: style, class, tag

**Theme**:
The mapping from roles to how they look: a colour for each role and a glyph for each status. tess ships one, the built-in theme, whose colours the terminal's own palette supplies; a person may lay a theme file of their own over it.
_Avoid_: skin, colour scheme, palette (that's the terminal's)

**Symbol set**:
The glyphs a theme uses for the statuses: Unicode, ASCII, or Nerd Font.
_Avoid_: icon set, icons
