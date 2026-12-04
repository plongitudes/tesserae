---
status: accepted
date: 2026-11-20
---

# A merge drops the later link rather than break a hierarchy rule

Two clean merges can combine into a structure a single copy would refuse: a cycle through `blocks` and `parent` links, or a `blocks` link between an issue and its own ancestor or descendant ([ADR-0016](0016-hierarchy-rules.md)). After the field merge, the merged snapshot is checked against every rule a single copy enforces. For each violation, the links that take part in it and are new since the LKG are the candidates, the one with the latest event is dropped and reported, and the check repeats until the snapshot is clean. A merged database satisfies every invariant a single copy does, or readiness ([ADR-0007](0007-readiness-is-one-sql-view.md)) would be undefined on it.

Amended 2026-12-04 (tess-b8c): the pass also mends orphans. One copy retires a parent, with `--cascade` or when it has no live children, while another, not knowing, makes or restores a child under it; neither copy made an orphan, and a single copy's `restore` of the child would restore the ancestors ([ADR-0016](0016-hierarchy-rules.md), amended the same day), so the merge restores the parent, reported with reason `orphan` and recorded as a `retired_at → null` event by `tess:merge` derived from the retire event, same second and stepped ID, so that it beats the retire on every copy and a later retire by a person beats it in turn. A chain of retired ancestors comes back one at a time, nearest first. The alternatives were dropping the parent link, which loses the structure the child was made with, and retiring the child, which loses newer work because of older; restoring the parent loses nothing a command cannot redo, and the parent comes back as it was, status included, so a restored done issue is still done. Edits to the parent that the retire rule had already dropped stay dropped; their events are in the history. Every drop and restore also leaves a comment by `tess:merge` on the issue ([ADR-0021](0021-latest-event-wins.md), amended 2026-12-04).

## Why not something else

- **Refuse the sync**: neither copy can fix it alone, since each copy's own state is valid; the user would have to guess which link to remove and where.
- **Keep the links and let readiness cope**: the readiness view has a recursion guard, not cycle semantics; `blocked` would depend on traversal order.
- **Drop the earlier link**: the later link was made with less knowledge of the other, and dropping it is what a single copy would have done by refusing it.

## Consequences

- The dropped link's `add` event stays in the history, and since 2026-12-03 (tess-a7m) the merge writes the matching removal after it: same issue, attribute and time as the add, the other end as the old value and null as the new, `changed_by` `tess:merge`, and an ID derived from the add's so that every copy that drops the link writes one and the same event. Before that the drop was reported twice: the copy that made the link still held it with its add event on both sides, so the no-event fallback brought it back for the next merge to drop again. Now that copy loses the link by the latest-event rule, with nothing to report, and `show --history` shows the removal. A drop with no add event to derive from (only an LKG that breaks the rules itself) is reported and not recorded. The issue row, not the log, is still the source of truth (ADR-0013).
- A second parent cannot arise: `parent` is one scalar unit of the merge, so it resolves to one value.
- The check runs over all issues including retired ones, as the store's cycle check does, because a loop through a retired issue would close on restore.
