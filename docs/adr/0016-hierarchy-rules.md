---
status: accepted
date: 2026-11-09
---

# Hierarchy rules come from structure, not issue type

`epic` is a value of the `type` field with no behaviour; any issue can have children. Every hierarchy rule keys off whether an issue has open children (descendants that aren't done, omitted, or retired):

- An issue with open children can't be marked `done` or `omit`; the command fails with `has_open_children` and lists them. No cascade and no `--force` in v1 (an explicit `--with-children`, logged per child, can come later).
- An issue with open children isn't ready: it displays as `waiting`, because it's waiting on them, and becomes `ready` (to review and close) when they finish. This is one more clause in the readiness view, which stays the only definition. It is not a blocking rule: open children don't make the parent `blocked`, so it doesn't appear in `list --blocked`, and nothing propagates to its other children. `blocked` means an active `blocks` blocker or a blocked/held ancestor, and nothing else.
- `retire` follows the same shape (added 2026-11-28, dogfood): an issue with live children, children that aren't themselves retired whatever their status, is refused with `has_live_children`, since retiring it would leave them showing no parent while the link row stays. `tess retire --cascade` retires every live descendant with it, all the way down, in one transaction; `restore` brings back the issue named and, amended 2026-12-04 (tess-b8c), every retired ancestor above it, nearest first, never its children: a live issue under a retired parent, an orphan, is a state tess does not leave, and restoring the chain is what a person would do next by hand. The merge applies the same rule when two copies together make an orphan ([ADR-0022](0022-merge-repairs-structure.md)), so a restore on one copy and a sync on another agree. Refusing the restore, as `retire` does without `--cascade`, was weighed: the child is the thing the user is asking for. Unlike `done`/`omit`, finished children count: retiring says the issue should never have existed, and a child of it is in the same position.
- One parent per issue (ADR-0015), so hierarchies are trees. Cycles can't be created (`link` and `import` refuse them), so there's no user-facing depth limit; recursive queries keep an internal guard of ~100 levels.
- A `blocks` link between an issue and its own ancestor or descendant is refused in both directions, with code `cycle` (added 2026-11-16, dogfood checkpoint). A child blocking its parent is redundant and deadly: the parent already waits on its open children, and since a blocked ancestor blocks its descendants, the child could never start. A parent blocking its child deadlocks too: the child waits on the parent, which can't finish while the child is open. The error says which it is in hierarchy terms (`X is a child of Y, and a parent's open children already hold it`, or `X is an ancestor of Y, so Y could never start`) and adds that it would make a dependency loop. This matters for `import`: old `bd` data often has children blocking their epic. `import` drops those links and counts them (amended 2026-12-01, tess-sud): the link carries nothing the hierarchy doesn't already say, and the only edit that would satisfy the rule is deleting it. A parent blocking its child is still reported, since dropping it would change what the file meant.

## Considered options

- Rules keyed on `type = epic`: a "task" with children would escape them, and type and structure would have to be kept in agreement.
- Closing a parent cascades to its children, with validation after: more machinery than refusing up front.
