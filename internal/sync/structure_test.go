package sync

import (
	"reflect"
	"testing"
)

// Structure after the merge (sync.md "Structure", ADR-0022): each copy's
// links are ones a single copy allows, and together they are not.

// block makes blocker block id on one copy at second n: the link is held on
// the blocked issue.
func block(s *Snapshot, copy, blocker, id string, n int) {
	addTo(s, copy, id, n, "blocked_by", blocker)
}

func setParent(s *Snapshot, copy, id, parent string, n int) {
	edit(s, copy, id, n, "parent", nil, parent, func(i *Issue) { i.Parent = ptr(parent) })
}

func cycleDrop(issue, field, other, won string) Resolution {
	return Resolution{Issue: issue, Field: field, Kept: nil, Dropped: other, Won: won, Reason: ReasonCycle}
}

func wantBlockedBy(t *testing.T, s *Snapshot, id string, want ...string) {
	t.Helper()
	if got := s.Issues[id].BlockedBy; !reflect.DeepEqual(got, append([]string{}, want...)) {
		t.Errorf("%s blocked_by = %v, want %v", id, got, want)
	}
}

func wantParent(t *testing.T, s *Snapshot, id string, want any) {
	t.Helper()
	if got := optional(s.Issues[id].Parent); got != want {
		t.Errorf("%s parent = %v, want %v", id, got, want)
	}
}

func TestMergeDropsTheLaterOfTwoBlocksLinksThatCloseALoop(t *testing.T) {
	lkg := snapOf(base("t-x"), base("t-y"))
	ours, theirs := fork(t, lkg), fork(t, lkg)
	block(ours, "a", "t-x", "t-y", 1)   // x blocks y
	block(theirs, "b", "t-y", "t-x", 2) // y blocks x, later

	got, res := merge(t, lkg, ours, theirs)

	wantBlockedBy(t, got, "t-y", "t-x")
	wantBlockedBy(t, got, "t-x")
	wantResolutions(t, res, cycleDrop("t-x", "blocked_by", "t-y", WonLocal))
	// The dropped link's add event stays in the history, and the merge
	// records the removal after it (ADR-0022, amended; tess-a7m).
	if len(got.Events) != 3 {
		t.Errorf("merged events = %d, want both add events and the removal", len(got.Events))
	}
	add := theirs.Events["ev0002b0"] // y blocks x, held on x, made on b
	want := &Event{ID: "ev0002b0~", IssueID: "t-x", ChangedAt: add.ChangedAt, ChangedBy: MergeActor, Attr: "blocked_by", OldValue: "t-y", NewValue: nil}
	if r := got.Events[want.ID]; !reflect.DeepEqual(r, want) {
		t.Errorf("removal event = %+v, want %+v", r, want)
	}
	if !after(want, add) {
		t.Errorf("the removal doesn't sort after the add")
	}
}

func TestTheCopyThatMadeADroppedLinkLosesItSilentlyAtItsNextMerge(t *testing.T) {
	// tess-a7m: before the removal event, the making copy still held the
	// link with its add event on both sides, so the no-event fallback brought
	// the link back for the structure pass to drop and report again.
	lkg := snapOf(base("t-x"), base("t-y"))
	ours, theirs := fork(t, lkg), fork(t, lkg)
	block(ours, "a", "t-x", "t-y", 1)
	block(theirs, "b", "t-y", "t-x", 2)
	merged, _ := merge(t, lkg, ours, theirs)

	// Copy a pushed ours and has it as its LKG; the remote now holds merged.
	got, res := merge(t, ours, ours, merged)

	wantBlockedBy(t, got, "t-x")
	wantResolutions(t, res)
	if len(got.Events) != 3 {
		t.Errorf("merged events = %d, want the three of the first merge and no more", len(got.Events))
	}
}

func TestTwoMergesThatDropOneLinkWriteOneEvent(t *testing.T) {
	// Two unrestricted copies, or a restricted copy and the copy that folds
	// its inbox (ADR-0024), can each drop the same link; the union must hold
	// one removal, so its ID and contents depend on the add event only.
	lkg := snapOf(base("t-x"), base("t-y"))
	ours, theirs := fork(t, lkg), fork(t, lkg)
	block(ours, "a", "t-x", "t-y", 1)
	block(theirs, "b", "t-y", "t-x", 2)
	first, _ := merge(t, lkg, ours, theirs)
	second, _ := merge(t, lkg, theirs, ours)

	got, _ := merge(t, lkg, first, second)
	if len(got.Events) != 3 {
		t.Errorf("merged events = %d, want one removal", len(got.Events))
	}
	if !reflect.DeepEqual(first.Events, second.Events) {
		t.Errorf("the two merges wrote different events:\n%+v\n%+v", first.Events, second.Events)
	}
}

func TestARemovalIDStepsTheAddsULIDAndSortsAfterIt(t *testing.T) {
	l := link{"t-x", "blocked_by", "t-y"}
	for _, tc := range []struct{ add, want string }{
		// ULID: 10 characters of time, 16 of randomness. The first random
		// byte is stepped, which is 2^72 IDs on, not one: the store hands a
		// stuck clock the previous ID plus one.
		{"01ARZ3NDEKTSV4RRFFQ69G5FAV", "01ARZ3NDEKTSV4RRFFQ69G5FAV"},
		// A first random byte of 0xFF carries into the time: K steps to M
		// (Crockford base 32 has no L), the byte's eight bits read 0 and the
		// other 72 stay set.
		{"01ARZ3NDEKZZZZZZZZZZZZZZZZ", "01ARZ3NDEM03ZZZZZZZZZZZZZZ"},
		// Not a ULID: "~" sorts after every base-32 character.
		{"ev0001a0", "ev0001a0~"},
	} {
		got := removal(&Event{ID: tc.add, ChangedAt: day(1)}, l)
		if tc.add == "01ARZ3NDEKTSV4RRFFQ69G5FAV" {
			// Worked out rather than written down: parse and compare.
			if got.ID <= tc.add || len(got.ID) != len(tc.add) || got.ID[:10] != tc.add[:10] {
				t.Errorf("removal of %s has ID %s", tc.add, got.ID)
			}
			continue
		}
		if got.ID != tc.want {
			t.Errorf("removal of %s has ID %s, want %s", tc.add, got.ID, tc.want)
		}
	}
}

func TestMergeDropsTheLatestLinkOfALongerLoopThroughAParentLink(t *testing.T) {
	lkg := snapOf(base("t-x"), base("t-y"), base("t-z"))
	ours, theirs := fork(t, lkg), fork(t, lkg)
	block(ours, "a", "t-x", "t-y", 1)       // x blocks y
	setParent(theirs, "b", "t-z", "t-y", 2) // y is the parent of z
	block(ours, "a", "t-z", "t-x", 3)       // z blocks x: z waits on y, y on x, x on z

	got, res := merge(t, lkg, ours, theirs)

	wantBlockedBy(t, got, "t-y", "t-x")
	wantParent(t, got, "t-z", "t-y")
	wantBlockedBy(t, got, "t-x")
	wantResolutions(t, res, cycleDrop("t-x", "blocked_by", "t-z", WonRemote))
}

func TestMergeDropsAParentLinkMadeAfterTheChildBlockedTheParent(t *testing.T) {
	lkg := snapOf(base("t-c"), base("t-p"))
	ours, theirs := fork(t, lkg), fork(t, lkg)
	block(theirs, "b", "t-c", "t-p", 1)   // c blocks p
	setParent(ours, "a", "t-c", "t-p", 2) // p is the parent of c, later

	got, res := merge(t, lkg, ours, theirs)

	wantParent(t, got, "t-c", nil)
	wantBlockedBy(t, got, "t-p", "t-c")
	wantResolutions(t, res, cycleDrop("t-c", "parent", "t-p", WonRemote))
}

func TestMergeDropsABlocksLinkMadeAfterTheParentLinkItRunsAlong(t *testing.T) {
	lkg := snapOf(base("t-c"), base("t-p"))
	ours, theirs := fork(t, lkg), fork(t, lkg)
	setParent(ours, "a", "t-c", "t-p", 1) // p is the parent of c
	block(theirs, "b", "t-p", "t-c", 2)   // p blocks its child, which is no loop of links

	got, res := merge(t, lkg, ours, theirs)

	wantParent(t, got, "t-c", "t-p")
	wantBlockedBy(t, got, "t-c")
	wantResolutions(t, res, cycleDrop("t-c", "blocked_by", "t-p", WonLocal))
}

// family is a grandparent g with a child p, and an issue c that one copy
// will put under p.
func family() *Snapshot {
	p := base("t-p")
	p.Parent = ptr("t-g")
	return snapOf(base("t-c"), base("t-g"), p)
}

func TestMergeDropsABlocksLinkIntoAGrandchild(t *testing.T) {
	lkg := family()
	ours, theirs := fork(t, lkg), fork(t, lkg)
	setParent(ours, "a", "t-c", "t-p", 1) // c becomes g's grandchild
	block(theirs, "b", "t-g", "t-c", 2)   // g blocks c, later

	got, res := merge(t, lkg, ours, theirs)

	wantParent(t, got, "t-c", "t-p")
	wantParent(t, got, "t-p", "t-g")
	wantBlockedBy(t, got, "t-c")
	wantResolutions(t, res, cycleDrop("t-c", "blocked_by", "t-g", WonLocal))
}

func TestMergeKeepsALinkOfTheLKGAndDropsTheNewOneBelowIt(t *testing.T) {
	// The grandchild blocks the grandparent first; the parent link that makes
	// it a grandchild is the later one. p's own parent link is older than both
	// and in the LKG, so it is no candidate.
	lkg := family()
	ours, theirs := fork(t, lkg), fork(t, lkg)
	block(theirs, "b", "t-c", "t-g", 1)
	setParent(ours, "a", "t-c", "t-p", 2)

	got, res := merge(t, lkg, ours, theirs)

	wantParent(t, got, "t-c", nil)
	wantParent(t, got, "t-p", "t-g")
	wantBlockedBy(t, got, "t-g", "t-c")
	wantResolutions(t, res, cycleDrop("t-c", "parent", "t-p", WonRemote))
}

func TestMergeDropsAParentLinkThatPutsAnIssueUnderTheGrandparentBlockingIt(t *testing.T) {
	// No loop of links here: g blocks c, and c then goes under g's child. The
	// parent link is the later of the two new links between them.
	lkg := family()
	ours, theirs := fork(t, lkg), fork(t, lkg)
	block(theirs, "b", "t-g", "t-c", 1)
	setParent(ours, "a", "t-c", "t-p", 2)

	got, res := merge(t, lkg, ours, theirs)

	wantParent(t, got, "t-c", nil)
	wantParent(t, got, "t-p", "t-g")
	wantBlockedBy(t, got, "t-c", "t-g")
	wantResolutions(t, res, cycleDrop("t-c", "parent", "t-p", WonRemote))
}

func TestMergeNeverDropsALinkTheLKGHasWhileANewOneCanGo(t *testing.T) {
	// x blocks y in the LKG. One copy takes the link off and puts it back, so
	// its event is the latest of all; the other copy's new link is still the
	// one that goes.
	y := base("t-y")
	y.BlockedBy = []string{"t-x"}
	lkg := snapOf(base("t-x"), y)
	ours, theirs := fork(t, lkg), fork(t, lkg)
	block(theirs, "b", "t-y", "t-x", 1)
	removeFrom(ours, "a", "t-y", 2, "blocked_by", "t-x")
	block(ours, "a", "t-x", "t-y", 3)

	got, res := merge(t, lkg, ours, theirs)

	wantBlockedBy(t, got, "t-y", "t-x")
	wantBlockedBy(t, got, "t-x")
	wantResolutions(t, res, cycleDrop("t-x", "blocked_by", "t-y", WonLocal))
}

func TestMergeDropsLinksUntilNoRuleIsBroken(t *testing.T) {
	// Two loops through x. Dropping the latest link opens one; the other
	// needs a second round.
	lkg := snapOf(base("t-x"), base("t-y"), base("t-z"))
	ours, theirs := fork(t, lkg), fork(t, lkg)
	block(ours, "a", "t-x", "t-y", 1)
	block(ours, "a", "t-x", "t-z", 2)
	block(theirs, "b", "t-y", "t-x", 3)
	block(theirs, "b", "t-z", "t-x", 4)

	got, res := merge(t, lkg, ours, theirs)

	wantBlockedBy(t, got, "t-x")
	wantBlockedBy(t, got, "t-y", "t-x")
	wantBlockedBy(t, got, "t-z", "t-x")
	wantResolutions(t, res,
		cycleDrop("t-x", "blocked_by", "t-z", WonLocal),
		cycleDrop("t-x", "blocked_by", "t-y", WonLocal))
}

func TestMergeChecksTheStructureThroughARetiredIssue(t *testing.T) {
	// The loop would close when y is restored.
	y := base("t-y")
	y.RetiredAt = ptr(day(0))
	lkg := snapOf(base("t-x"), y)
	ours, theirs := fork(t, lkg), fork(t, lkg)
	block(ours, "a", "t-x", "t-y", 1)
	block(theirs, "b", "t-y", "t-x", 2)

	got, res := merge(t, lkg, ours, theirs)

	wantBlockedBy(t, got, "t-y", "t-x")
	wantBlockedBy(t, got, "t-x")
	wantResolutions(t, res, cycleDrop("t-x", "blocked_by", "t-y", WonLocal))
}

func TestMergeDropsTheLinkOfTheLaterUpdatedIssueWhenNoLinkHasAnEvent(t *testing.T) {
	lkg := snapOf(base("t-x"), base("t-y"))
	ours, theirs := fork(t, lkg), fork(t, lkg)
	ours.Issues["t-y"].BlockedBy, ours.Issues["t-y"].UpdatedAt = []string{"t-x"}, day(1)
	theirs.Issues["t-x"].BlockedBy, theirs.Issues["t-x"].UpdatedAt = []string{"t-y"}, day(2)

	got, res := merge(t, lkg, ours, theirs)

	wantBlockedBy(t, got, "t-y", "t-x")
	wantBlockedBy(t, got, "t-x")
	wantResolutions(t, res, cycleDrop("t-x", "blocked_by", "t-y", WonLocal))
}

func TestMergeLeavesAStructureASingleCopyAllows(t *testing.T) {
	// A chain of blocks links and a tree beside it, made on two copies.
	lkg := family()
	lkg.Issues["t-x"] = base("t-x")
	ours, theirs := fork(t, lkg), fork(t, lkg)
	setParent(ours, "a", "t-c", "t-p", 1)
	block(theirs, "b", "t-x", "t-c", 2)
	block(ours, "a", "t-x", "t-g", 3)

	got, res := merge(t, lkg, ours, theirs)

	wantParent(t, got, "t-c", "t-p")
	wantBlockedBy(t, got, "t-c", "t-x")
	wantBlockedBy(t, got, "t-g", "t-x")
	wantResolutions(t, res)
}

func TestMergeDropsTheUpperParentLinkWhenItIsTheLatest(t *testing.T) {
	// g blocks c, which is p's child; p then goes under g.
	c := base("t-c")
	c.Parent = ptr("t-p")
	lkg := snapOf(c, base("t-g"), base("t-p"))
	ours, theirs := fork(t, lkg), fork(t, lkg)
	block(theirs, "b", "t-g", "t-c", 1)
	setParent(ours, "a", "t-p", "t-g", 2)

	got, res := merge(t, lkg, ours, theirs)

	wantParent(t, got, "t-c", "t-p")
	wantParent(t, got, "t-p", nil)
	wantBlockedBy(t, got, "t-c", "t-g")
	wantResolutions(t, res, cycleDrop("t-p", "parent", "t-g", WonRemote))
}

func TestMergeCountsALinkBothCopiesMadeAsTheLaterCopys(t *testing.T) {
	// Both copies made z block x; with y between them that closes a loop. The
	// link is as late as its later event, and that copy is the one overruled.
	lkg := snapOf(base("t-x"), base("t-y"), base("t-z"))
	ours, theirs := fork(t, lkg), fork(t, lkg)
	block(ours, "a", "t-x", "t-y", 1)
	block(theirs, "b", "t-y", "t-z", 2)
	block(ours, "a", "t-z", "t-x", 3)
	block(theirs, "b", "t-z", "t-x", 4)

	got, res := merge(t, lkg, ours, theirs)

	wantBlockedBy(t, got, "t-x")
	wantBlockedBy(t, got, "t-y", "t-x")
	wantBlockedBy(t, got, "t-z", "t-y")
	wantResolutions(t, res, cycleDrop("t-x", "blocked_by", "t-z", WonLocal))
}

func TestMergeRepairsAStructureTheLKGAlreadyBroke(t *testing.T) {
	// Only a snapshot written by hand looks like this: no link is new, so the
	// rule has no candidate, and the result must still be one a copy allows.
	x, y := base("t-x"), base("t-y")
	x.BlockedBy, y.BlockedBy = []string{"t-y"}, []string{"t-x"}
	lkg := snapOf(x, y)
	ours, theirs := fork(t, lkg), fork(t, lkg)
	setTitle(ours, "a", "t-x", 1, "Edited")

	got, res, err := Merge(lkg, ours, theirs)
	if err != nil {
		t.Fatal(err)
	}
	back, _, err := Merge(lkg, theirs, ours)
	if err != nil {
		t.Fatal(err)
	}

	if len(got.Issues["t-x"].BlockedBy)+len(got.Issues["t-y"].BlockedBy) != 1 {
		t.Errorf("blocked_by = %v and %v, want one link left", got.Issues["t-x"].BlockedBy, got.Issues["t-y"].BlockedBy)
	}
	if len(res) != 1 || res[0].Reason != ReasonCycle {
		t.Errorf("resolutions = %+v, want one with reason cycle", res)
	}
	if a, b := filesText(got), filesText(back); string(a) != string(b) {
		t.Errorf("not symmetric:\n%s\n%s", a, b)
	}
}

// --- orphans (ADR-0022, amended 2026-12-04) ---------------------------------

// newChild makes an issue on one copy under a parent at second n. Creation
// logs nothing (ADR-0013), so the issue has no event of its own.
func newChild(s *Snapshot, id, parent string, n int) {
	i := base(id)
	i.Parent = ptr(parent)
	i.CreatedAt, i.UpdatedAt = day(n), day(n)
	s.Issues[id] = i
}

func orphanRestore(parent, retiredAt string, won string) Resolution {
	return Resolution{Issue: parent, Field: "retired_at", Kept: nil, Dropped: retiredAt, Won: won, Reason: ReasonOrphan}
}

func TestMergeRestoresAParentRetiredWhileTheOtherCopyMadeAChildUnderIt(t *testing.T) {
	lkg := snapOf(base("t-p"))
	ours, theirs := fork(t, lkg), fork(t, lkg)
	retire(ours, "a", "t-p", 1)
	newChild(theirs, "t-c", "t-p", 2)

	got, res := merge(t, lkg, ours, theirs)

	if got.Issues["t-p"].RetiredAt != nil {
		t.Errorf("the parent is still retired")
	}
	wantParent(t, got, "t-c", "t-p")
	wantResolutions(t, res, orphanRestore("t-p", formatTime(day(1)), WonRemote))
	if !res[0].DroppedAt.Equal(day(1)) || !res[0].KeptAt.Equal(day(2)) {
		t.Errorf("times: dropped at %v, kept at %v; want the retire and the child", res[0].DroppedAt, res[0].KeptAt)
	}
	// The restore event is derived from the retire event, so it beats it.
	rt := ours.Events["ev0001a0"]
	want := &Event{ID: "ev0001a0~", IssueID: "t-p", ChangedAt: rt.ChangedAt, ChangedBy: MergeActor, Attr: "retired_at", OldValue: formatTime(day(1)), NewValue: nil}
	if r := got.Events[want.ID]; !reflect.DeepEqual(r, want) {
		t.Errorf("restore event = %+v, want %+v", r, want)
	}
	c := got.Comments["ev0001a0~~"]
	if c == nil || c.Author != MergeActor || c.IssueID != "t-p" || !c.CreatedAt.Equal(day(2)) ||
		c.Text != "Sync restored this issue, retired by a at 2026-01-01T00:00:01Z: its child t-c is live." {
		t.Errorf("comment = %+v", c)
	}
}

func TestMergeRestoresTheWholeChainAboveARestoredChild(t *testing.T) {
	// Grandparent, parent and child retired together before the LKG; one
	// copy restores the child. Each restore can leave the next orphan, so the
	// chain comes back nearest first, and the restore events derive from the
	// LKG's retire events.
	lkg := snapOf(base("t-g"), base("t-p"), base("t-c"))
	lkg.Issues["t-p"].Parent, lkg.Issues["t-c"].Parent = ptr("t-g"), ptr("t-p")
	for _, id := range []string{"t-g", "t-p", "t-c"} {
		retire(lkg, "x", id, 1)
	}
	ours, theirs := fork(t, lkg), fork(t, lkg)
	restore(ours, "a", "t-c", 2)

	got, res := merge(t, lkg, ours, theirs)

	for _, id := range []string{"t-g", "t-p", "t-c"} {
		if got.Issues[id].RetiredAt != nil {
			t.Errorf("%s is still retired", id)
		}
	}
	wantResolutions(t, res, orphanRestore("t-g", formatTime(day(1)), WonLocal), orphanRestore("t-p", formatTime(day(1)), WonLocal))
	if len(got.Events) != 6 {
		t.Errorf("%d events, want three retires, one restore and two derived restores", len(got.Events))
	}
}

func TestTheCopyThatRetiredTheParentTakesTheRestoreSilently(t *testing.T) {
	lkg := snapOf(base("t-p"))
	ours, theirs := fork(t, lkg), fork(t, lkg)
	retire(ours, "a", "t-p", 1)
	newChild(theirs, "t-c", "t-p", 2)
	merged, _ := merge(t, lkg, ours, theirs)

	// Copy a pushed ours; the remote now holds merged.
	got, res := merge(t, ours, ours, merged)
	if got.Issues["t-p"].RetiredAt != nil {
		t.Errorf("the parent is retired again")
	}
	wantResolutions(t, res)
	if len(got.Comments) != 1 {
		t.Errorf("%d comments, want the one the first merge wrote", len(got.Comments))
	}

	// And a person's later retire, with the child, beats the merge's restore.
	again := fork(t, merged)
	retire(again, "a", "t-c", 3)
	retire(again, "a", "t-p", 3)
	got, res = merge(t, merged, again, merged)
	if got.Issues["t-p"].RetiredAt == nil || got.Issues["t-c"].RetiredAt == nil {
		t.Errorf("the later retire did not stand")
	}
	wantResolutions(t, res)
}

func TestAResolutionLeavesACommentByTheMergeActor(t *testing.T) {
	lkg := snapOf(base("t-x"), base("t-r"))
	ours, theirs := fork(t, lkg), fork(t, lkg)
	setTitle(ours, "a", "t-x", 1, "From a")
	setTitle(theirs, "b", "t-x", 2, "From b")
	retire(ours, "a", "t-r", 3)
	setTitle(theirs, "b", "t-r", 4, "Edited after the retire")

	got, _ := merge(t, lkg, ours, theirs)

	// later: derived from the dropped edit's event, dated as the kept one.
	c := got.Comments["ev0001a0~~"]
	if c == nil || c.Author != MergeActor || !c.CreatedAt.Equal(day(2)) ||
		c.Text != `Sync kept title "From b" (b, 2026-01-01T00:00:02Z) and dropped title "From a" (a, 2026-01-01T00:00:01Z).` {
		t.Errorf("later comment = %+v", c)
	}
	// retired: derived from the refused edit's event, dated as it.
	c = got.Comments["ev0004b1~~"]
	if c == nil || !c.CreatedAt.Equal(day(4)) ||
		c.Text != `Sync dropped title "Edited after the retire" (b, 2026-01-01T00:00:04Z): the issue was retired by a at 2026-01-01T00:00:03Z, and a retired issue takes no edits.` {
		t.Errorf("retired comment = %+v", c)
	}
	if len(got.Comments) != 2 {
		t.Errorf("%d comments, want one per resolution", len(got.Comments))
	}
}

func TestACycleDropLeavesACommentNamingTheLink(t *testing.T) {
	lkg := snapOf(base("t-x"), base("t-y"))
	ours, theirs := fork(t, lkg), fork(t, lkg)
	block(ours, "a", "t-x", "t-y", 1)
	block(theirs, "b", "t-y", "t-x", 2)

	got, _ := merge(t, lkg, ours, theirs)

	c := got.Comments["ev0002b0~~"]
	if c == nil || c.IssueID != "t-x" || !c.CreatedAt.Equal(day(2)) ||
		c.Text != "Sync dropped the blocks link from t-y (b, 2026-01-01T00:00:02Z): it would make a dependency loop." {
		t.Errorf("cycle comment = %+v", c)
	}
}

func TestACollectionResolutionsCommentNamesTheElement(t *testing.T) {
	lkg := snapOf(base("t-x"))
	addTo(lkg, "x", "t-x", 0, "labels", "ui")
	ours, theirs := fork(t, lkg), fork(t, lkg)
	removeFrom(ours, "a", "t-x", 1, "labels", "ui")
	removeFrom(theirs, "b", "t-x", 2, "labels", "ui")
	addTo(theirs, "b", "t-x", 3, "labels", "ui")

	got, _ := merge(t, lkg, ours, theirs)

	// The LKG's add is event 0 of the snapshot ours was forked from.
	c := got.Comments["ev0001a1~~"]
	if c == nil || c.Text != `Sync kept labels with "ui" (b, 2026-01-01T00:00:03Z) and dropped labels without the element (a, 2026-01-01T00:00:01Z).` {
		t.Errorf("comment = %+v", c)
	}
}
