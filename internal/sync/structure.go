package sync

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/oklog/ulid/v2"
)

// ReasonCycle is the Resolution.Reason of a link dropped to keep the
// hierarchy rules (ADR-0022).
const ReasonCycle = "cycle"

// ReasonOrphan is the Resolution.Reason of a retired parent restored because
// the merge left a live child under it (ADR-0022, amended 2026-12-04).
const ReasonOrphan = "orphan"

// The two kinds of link the hierarchy rules are about, named as the unit
// that holds them.
const (
	fieldParent    = "parent"
	fieldBlockedBy = "blocked_by"
)

// A link is a parent or blocks link as the snapshot holds it: on the child,
// naming the parent, or on the blocked issue, naming the blocker.
type link struct{ issue, field, other string }

func (l link) in(i *Issue) bool {
	switch {
	case i == nil:
		return false
	case l.field == fieldParent:
		return i.Parent != nil && *i.Parent == l.other
	}
	return slices.Contains(i.BlockedBy, l.other)
}

func (l link) compare(o link) int {
	return strings.Compare(l.issue+"\x00"+l.field+"\x00"+l.other, o.issue+"\x00"+o.field+"\x00"+o.other)
}

// MergeActor is the changed_by of an event the merge itself writes: the
// removal of a link the structure pass dropped (ADR-0022, amended
// 2026-12-03). Shaped like the other actor names (claude:<session>) so it
// is plainly not a person.
const MergeActor = "tess:merge"

// structure makes the merged issues satisfy the hierarchy rules a single
// copy enforces (ADR-0016, ADR-0022): while a rule is broken, the latest of
// the links that break it and are new since the LKG is dropped, reported,
// and recorded as a removal event; then every orphan is mended (orphans).
// It runs over every issue, retired ones too.
//
// The removal event is the one event the merge writes (ADR-0021, amended;
// tess-a7m). Without it the drop was reported twice: once by the copy whose
// merge dropped the link, and again by the copy that made it, when that
// copy next synced, because the making copy still held the link, its add
// event was on both sides, and the fallback for a unit with no deciding
// event brought the link back for this pass to drop again. With the removal
// recorded, the making copy loses the link by the ordinary latest-event
// rule, silently, and show --history shows the removal. The event's ID and
// time are derived from the add event (see removal), so every copy that
// drops the link writes the same event and the union holds it once. A drop
// with no add event to derive from, which only an LKG that breaks the rules
// itself can give, is reported and not recorded, as before.
func (m *merger) structure(out *Snapshot) {
	for {
		broken := violations(out)
		if len(broken) == 0 {
			break
		}
		candidates := slices.DeleteFunc(slices.Clone(broken), func(l link) bool { return l.in(m.lkg.Issues[l.issue]) })
		if len(candidates) == 0 {
			// Only an LKG that broke the rules itself gets here (one written by
			// hand). The result must still be clean, so every link is a candidate.
			candidates = broken
		}
		drop := slices.MaxFunc(candidates, func(a, b link) int { return m.linkOrder(out, a, b) })

		issue := out.Issues[drop.issue]
		if drop.field == fieldParent {
			issue.Parent = nil
		} else {
			setMember(&issue.BlockedBy, drop.other, false)
		}
		events, _ := m.linkEvents(drop)
		made := later(events[0], events[1])
		m.resolved = append(m.resolved, Resolution{
			Issue: drop.issue, Field: drop.field, Kept: nil, Dropped: drop.other,
			Won: []string{WonLocal, WonRemote}[1-m.linkSide(drop)], Reason: ReasonCycle,
			DroppedAt: eventTime(made),
		})
		if made != nil {
			e := removal(made, drop)
			out.Events[e.ID] = e
			m.comment(derived(made.ID, commentByte), drop.issue, made.ChangedAt, cycleText(drop, made))
		}
	}
	m.orphans(out)
}

// cycleText is the comment on a link drop (ADR-0021, amended 2026-12-04).
func cycleText(drop link, made *Event) string {
	what := fmt.Sprintf("the parent link to %s", drop.other)
	if drop.field == fieldBlockedBy {
		what = fmt.Sprintf("the blocks link from %s", drop.other)
	}
	return fmt.Sprintf("Sync dropped %s (%s, %s): it would make a dependency loop.", what, made.ChangedBy, formatTime(made.ChangedAt))
}

// orphans restores every retired parent the merge left a live child under
// (GLOSSARY, orphan; ADR-0022, amended 2026-12-04). One copy retired the
// parent, with --cascade or when it had no live children, while another,
// not knowing, made or restored a child under it; neither copy made an
// orphan, and tess restore on a single copy restores the ancestors too, so
// the merge does what a restore of the child would have. The retire is
// undone by an event derived from the retire event, as a removal is from
// its add: same second, stepped ID, by MergeActor, so that it beats the
// retire on every copy and a later retire by a person beats it in turn. The
// alternatives were dropping the parent link, which loses the structure the
// child was made with, and retiring the child, which loses newer work
// because of older; restoring the parent loses nothing a command cannot
// redo, and the parent comes back as it was, status included, so a restored
// done issue is still done. Edits to the parent that the retire rule
// already dropped stay dropped: their events are in the history. A chain
// of retired ancestors is restored one at a time, nearest first, since
// each restore can leave the next orphan.
func (m *merger) orphans(out *Snapshot) {
	// restoredBy is the side whose doing each restore so far was: a parent
	// the merge itself restored is held live by neither side, so the orphan
	// above it is the same side's doing as the one below.
	restoredBy := map[string]int{}
	for {
		child, parent := firstOrphan(out)
		if child == nil {
			return
		}
		side, ok := restoredBy[child.ID]
		if !ok {
			side = m.orphanSide(child.ID, parent.ID)
		}
		restoredBy[parent.ID] = side
		retire := m.retireEvent(parent.ID)
		was := parent.RetiredAt
		parent.RetiredAt = nil
		m.resolved = append(m.resolved, Resolution{
			Issue: parent.ID, Field: unitRetiredAt, Kept: nil, Dropped: optionalTime(was),
			Won: []string{WonLocal, WonRemote}[side], Reason: ReasonOrphan,
			KeptAt: child.UpdatedAt, DroppedAt: eventTime(retire),
		})
		if retire == nil {
			// Nothing to derive from: only a snapshot written by hand retires
			// an issue without an event. The restore stands, unrecorded.
			continue
		}
		e := &Event{
			ID: derived(retire.ID, eventByte), IssueID: parent.ID, ChangedAt: retire.ChangedAt, ChangedBy: MergeActor,
			Attr: unitRetiredAt, OldValue: retire.NewValue, NewValue: nil,
		}
		out.Events[e.ID] = e
		at := retire.ChangedAt
		if child.UpdatedAt.After(at) {
			at = child.UpdatedAt
		}
		m.comment(derived(retire.ID, commentByte), parent.ID, at,
			fmt.Sprintf("Sync restored this issue, retired by %s at %s: its child %s is live.", retire.ChangedBy, formatTime(retire.ChangedAt), child.ID))
	}
}

// firstOrphan is the live issue with the smallest ID whose parent is
// retired, and that parent; nil when there is none.
func firstOrphan(s *Snapshot) (child, parent *Issue) {
	for _, id := range slices.Sorted(maps.Keys(s.Issues)) {
		i := s.Issues[id]
		if i.RetiredAt != nil || i.Parent == nil {
			continue
		}
		if p := s.Issues[*i.Parent]; p != nil && p.RetiredAt != nil {
			return i, p
		}
	}
	return nil, nil
}

// retireEvent is the latest event anywhere that retired the issue: the one
// the restore is derived from.
func (m *merger) retireEvent(id string) *Event {
	var latest *Event
	for _, s := range []*Snapshot{m.lkg, m.sides[0], m.sides[1]} {
		for _, e := range s.Events {
			if e.IssueID == id && e.Attr == unitRetiredAt && e.NewValue != nil {
				latest = later(latest, e)
			}
		}
	}
	return latest
}

// orphanSide is the side whose doing the orphan is, the one that holds the
// child live under the parent: the only side that does, or the side that
// did not retire the parent, or the side with the later event on the
// child. Two sides not told apart count as theirs, as in linkSide.
func (m *merger) orphanSide(child, parent string) int {
	var has [2]bool
	for side := range has {
		i := m.held[child][side]
		has[side] = i != nil && i.RetiredAt == nil && i.Parent != nil && *i.Parent == parent
	}
	switch {
	case has[0] != has[1]:
		return pick(has[0])
	case m.retires[parent] != nil:
		return 1 - m.retires[parent].side
	case after(m.scalarEvent(0, child, unitRetiredAt, fieldParent), m.scalarEvent(1, child, unitRetiredAt, fieldParent)):
		return 0
	}
	return 1
}

// removal is the event that undoes a dropped link: the same issue, attr and
// changed_at as the add event it follows, the other end as the old value
// and null as the new, by MergeActor, with an ID derived from the add's.
func removal(made *Event, l link) *Event {
	return &Event{
		ID: derived(made.ID, eventByte), IssueID: l.issue, ChangedAt: made.ChangedAt, ChangedBy: MergeActor,
		Attr: l.field, OldValue: l.other, NewValue: nil,
	}
}

// The byte of a ULID that derived steps for an event the merge writes, and
// for a comment: the first and second random bytes, so that the event and
// the comment one resolution derives from one event have different IDs.
const (
	eventByte   = 6
	commentByte = 7
)

// derived is the ID of a record the merge writes from the event that
// occasioned it: the event's ULID with the byte at the given index stepped
// up, carrying into the time bits if need be, so that it sorts right after
// the event (snapshot times are whole seconds, so the ID is what orders two
// records of one second) and is the same on every copy that writes it.
// Stepping the ID by one instead would collide with the store, which hands
// a stuck clock the previous ID plus one (nextULID); a hash of the event's
// ID would be as deterministic but could sort before it. An ID that is not
// a ULID (a snapshot written by hand) gets "~" appended, once per byte past
// the fifth, which sorts after every base-32 character.
func derived(id string, at int) string {
	u, err := ulid.ParseStrict(id)
	if err != nil {
		return id + strings.Repeat("~", at-5)
	}
	for i := at; i >= 0; i-- {
		u[i]++
		if u[i] != 0 {
			break
		}
	}
	return u.String()
}

// linkEvents is each side's latest new event for the unit that holds a
// link, for the sides whose record has the link.
func (m *merger) linkEvents(l link) (events [2]*Event, has [2]bool) {
	for side := range events {
		if has[side] = l.in(m.held[l.issue][side]); !has[side] {
			continue
		}
		if l.field == fieldParent {
			events[side] = m.scalarEvent(side, l.issue, fieldParent)
		} else {
			events[side] = m.elementEvent(side, l.issue, fieldBlockedBy, l.other)
		}
	}
	return events, has
}

// linkOrder orders links by how late they were made: by the event that made
// them, a link with no event first; then, as the merge does for a unit with
// no event, by the issue's updated_at; then by the link itself, which is
// arbitrary but the same on every copy.
func (m *merger) linkOrder(out *Snapshot, a, b link) int {
	ea, _ := m.linkEvents(a)
	eb, _ := m.linkEvents(b)
	la, lb := later(ea[0], ea[1]), later(eb[0], eb[1])
	switch {
	case after(la, lb):
		return 1
	case after(lb, la):
		return -1
	}
	if c := out.Issues[a.issue].UpdatedAt.Compare(out.Issues[b.issue].UpdatedAt); c != 0 {
		return c
	}
	return a.compare(b)
}

// linkSide is the side a dropped link is taken from: the only side that has
// it, or, when both made it, the side that made it later. Two sides that
// hold it by the same event are not told apart, and it counts as theirs.
func (m *merger) linkSide(l link) int {
	events, has := m.linkEvents(l)
	switch {
	case has[0] != has[1]:
		return pick(has[0])
	case after(events[0], events[1]):
		return 0
	}
	return 1
}

// violations is every parent and blocks link that takes part in a breach of
// the hierarchy rules, in a fixed order: a link on a loop of parent and
// blocks links (a link to itself included), and a blocks link from an
// ancestor to its descendant together with the parent links between the
// two. A descendant that blocks its ancestor needs no rule of its own: the
// blocks link and the parent links between the two are a loop.
func violations(s *Snapshot) []link {
	ids := make([]string, 0, len(s.Issues))
	for id := range s.Issues {
		ids = append(ids, id)
	}
	slices.Sort(ids)

	// From an issue to what holds it up: its parent and its blockers.
	holders := func(id string) []string {
		issue := s.Issues[id]
		if issue == nil {
			return nil
		}
		if issue.Parent == nil {
			return issue.BlockedBy
		}
		return append([]string{*issue.Parent}, issue.BlockedBy...)
	}
	loop := loops(ids, holders)

	// ancestors is an issue's parent, its parent's parent, and so on, nearest
	// first; it stops if the parent links themselves loop.
	ancestors := func(id string) []string {
		var chain []string
		for issue := s.Issues[id]; issue != nil && issue.Parent != nil; issue = s.Issues[*issue.Parent] {
			if *issue.Parent == id || slices.Contains(chain, *issue.Parent) {
				break
			}
			chain = append(chain, *issue.Parent)
		}
		return chain
	}

	set := map[link]bool{}
	// climb marks the parent links from an issue up to the ancestor at depth.
	climb := func(id string, chain []string, depth int) {
		for _, parent := range chain[:depth+1] {
			set[link{id, fieldParent, parent}] = true
			id = parent
		}
	}
	for _, id := range ids {
		issue := s.Issues[id]
		if issue.Parent != nil && loop[id] != 0 && loop[id] == loop[*issue.Parent] {
			set[link{id, fieldParent, *issue.Parent}] = true
		}
		if len(issue.BlockedBy) == 0 {
			continue
		}
		up := ancestors(id)
		for _, blocker := range issue.BlockedBy {
			blocks := link{id, fieldBlockedBy, blocker}
			if blocker == id || (loop[id] != 0 && loop[id] == loop[blocker]) {
				set[blocks] = true
			}
			if depth := slices.Index(up, blocker); depth >= 0 {
				set[blocks] = true
				climb(id, up, depth)
			}
		}
	}

	out := make([]link, 0, len(set))
	for l := range set {
		out = append(out, l)
	}
	slices.SortFunc(out, link.compare)
	return out
}

// loops numbers the groups of issues that can each reach every other in the
// group by following next (the strongly connected components with more than
// one issue, by Tarjan's algorithm). A link between two issues of one group
// lies on a loop. An issue in no group has no number.
func loops(ids []string, next func(string) []string) map[string]int {
	var (
		group   = map[string]int{}
		index   = map[string]int{}
		low     = map[string]int{}
		onStack = map[string]bool{}
		stack   []string
		groups  int
		visit   func(id string)
	)
	visit = func(id string) {
		index[id] = len(index) + 1
		low[id] = index[id]
		stack = append(stack, id)
		onStack[id] = true
		for _, n := range next(id) {
			if index[n] == 0 {
				visit(n)
				low[id] = min(low[id], low[n])
			} else if onStack[n] {
				low[id] = min(low[id], index[n])
			}
		}
		if low[id] != index[id] {
			return
		}
		at := slices.Index(stack, id)
		members := stack[at:]
		stack = stack[:at]
		if len(members) > 1 {
			groups++
		}
		for _, member := range members {
			onStack[member] = false
			if len(members) > 1 {
				group[member] = groups
			}
		}
	}
	for _, id := range ids {
		if index[id] == 0 {
			visit(id)
		}
	}
	return group
}
