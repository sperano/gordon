package route

import (
	"cmp"
	"slices"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
)

// Trial merge results (store.sibling_trial_merges).
const (
	// TrialClean is a trial merge GitHub made without a conflict.
	TrialClean = "clean"
	// TrialConflict is a trial merge GitHub refused for a conflict.
	TrialConflict = "conflict"
	// TrialFailed is a trial merge GitHub refused for another reason (a
	// permission the App lacks, a head gone): it holds as a conflict does.
	TrialFailed = "failed"
)

// Branch update results (store.sibling_branch_updates).
const (
	// UpdateUpdated is a branch update GitHub accepted: it pushes the
	// merge of the base into the head.
	UpdateUpdated = "updated"
	// UpdateCurrent is a head that already held its base: nothing to do.
	UpdateCurrent = "current"
	// UpdateConflict is a branch update GitHub refused for a conflict:
	// the conflict reconciliation's run takes it.
	UpdateConflict = "conflict"
	// UpdateRefused is a branch update GitHub refused otherwise (a
	// workflow file the App may not write): the merge goes on as before.
	UpdateRefused = "refused"
)

// BranchUpdateLanding is how long after GitHub accepted a branch update
// Gordon's merge when green waits for its push to land on the head: a
// push that never comes (GitHub gave up on it) holds the merge no longer.
const BranchUpdateLanding = 10 * time.Minute

// TrialMerge is the recorded trial merge of the readiness read's head
// with a sibling pull request's head.
type TrialMerge struct {
	Sibling     int    `json:"sibling"`
	SiblingHead string `json:"sibling_head"`
	Result      string `json:"result"`
}

// BranchUpdate is the recorded branch update of the readiness read's
// pull request after a sibling pull request merged: the head it updated
// from, the outcome and when it was recorded.
type BranchUpdate struct {
	Sibling    int       `json:"sibling"`
	From       string    `json:"from"`
	Result     string    `json:"result"`
	RecordedAt time.Time `json:"recorded_at"`
}

// BaseUpdate is a pull request head that is Gordon's branch update of
// the head From (its first parent, with the base as the second): From's
// check runs, which its review checks are carried from.
type BaseUpdate struct {
	From   string           `json:"from"`
	Checks []event.CheckRun `json:"checks"`
}

// sharesFile reports pr changing one of files.
func sharesFile(pr SiblingPR, files []string) bool {
	return slices.ContainsFunc(pr.Files, func(f string) bool { return slices.Contains(files, f) })
}

// mergedOverlaps are the other siblings' merged pull requests of the
// gate's repository sharing a file with the gate's pull request.
func (g *gate) mergedOverlaps() []SiblingPR {
	self := g.rd.PullRequest
	var out []SiblingPR
	for _, s := range g.rd.Siblings {
		if s.Task == g.rd.Task.ID {
			continue
		}
		for _, pr := range s.PRs {
			if pr.Repository == self.Repository && pr.State == PRStateMerged && sharesFile(pr, self.Files) {
				out = append(out, pr)
			}
		}
	}
	return out
}

// branchUpdate is the recorded branch update after sibling's merge.
func (g *gate) branchUpdate(sibling int) (BranchUpdate, bool) {
	i := slices.IndexFunc(g.rd.BranchUpdates, func(u BranchUpdate) bool { return u.Sibling == sibling })
	if i < 0 {
		return BranchUpdate{}, false
	}
	return g.rd.BranchUpdates[i], true
}

// branchUpdates queues the update of the gate's branch from its base
// after each overlapping sibling pull request merged, once per sibling:
// its checks then run again on the merged code. A head whose speculative
// resolution against that sibling is not settled waits for its replay
// instead (the merge waits too: no update is recorded).
func (g *gate) branchUpdates() {
	pr := g.rd.PullRequest
	for _, m := range g.mergedOverlaps() {
		if _, ok := g.branchUpdate(m.Number); !ok && !g.resolving(m.Number) {
			g.add(action.BranchUpdate(pr.Repository, pr.Number, pr.HeadSHA, m.Number))
		}
	}
}

// updating reports a branch update the merge waits for: one queued and
// not recorded yet, or one GitHub accepted whose push has not reached
// the head yet (within BranchUpdateLanding).
func (g *gate) updating() bool {
	for _, m := range g.mergedOverlaps() {
		u, ok := g.branchUpdate(m.Number)
		if !ok {
			return true
		}
		if u.Result == UpdateUpdated && u.From == g.rd.PullRequest.HeadSHA &&
			g.rd.ReadAt.Before(u.RecordedAt.Add(BranchUpdateLanding)) {
			return true
		}
	}
	return false
}

// trial is the recorded trial merge of the gate's head with pr's head.
func (g *gate) trial(pr SiblingPR) (TrialMerge, bool) {
	i := slices.IndexFunc(g.rd.Trials, func(t TrialMerge) bool {
		return t.Sibling == pr.Number && t.SiblingHead == pr.Head
	})
	if i < 0 {
		return TrialMerge{}, false
	}
	return g.rd.Trials[i], true
}

// hold is why Gordon's merge when green of the gate's head waits:
// conflicting, the earliest sibling ahead whose overlapping pull request
// does not merge cleanly with it (MERGE WHEN GREEN WAITS names it), or
// pending, a trial merge or branch update not recorded yet.
type hold struct {
	conflicting int64
	pending     bool
}

func (h hold) held() bool { return h.conflicting != 0 || h.pending }

// mergeHold decides the hold of the gate's head and queues the trial
// merges it waits for: each live sibling ahead (SiblingOrder) whose open
// pull request overlaps holds the merge unless their heads' trial merge
// was clean. A sibling head not read fresh is not tried: it holds as a
// conflict does. A head whose branch update is under way waits too. The
// earliest sibling holding it with a conflicting trial is resolved
// speculatively once it is ready to merge (speculate).
func (g *gate) mergeHold() hold {
	rank := g.ranks()
	ahead := slices.DeleteFunc(slices.Clone(g.found), func(o overlap) bool {
		return !o.sibling.live() || rank[o.sibling.Task] >= rank[g.rd.Task.ID]
	})
	slices.SortStableFunc(ahead, func(a, b overlap) int { return cmp.Compare(rank[a.sibling.Task], rank[b.sibling.Task]) })
	var h hold
	pr := g.rd.PullRequest
	for _, o := range ahead {
		t, ok := g.trial(o.pr)
		switch {
		case o.pr.Head == "":
		case !ok:
			g.add(action.Trial(pr.Repository, pr.Number, pr.HeadSHA, o.pr.Number, o.pr.Head))
			h.pending = true
			continue
		case t.Result == TrialClean:
			continue
		}
		if h.conflicting == 0 {
			h.conflicting = o.sibling.Task
			if ok && t.Result == TrialConflict {
				g.speculate(o)
			}
		}
	}
	h.pending = h.pending || g.updating()
	return h
}

// heldNotice posts MERGE WHEN GREEN WAITS on the gate's task, once per
// head, after the action after when there is one.
func (g *gate) heldNotice(earlier int64, after *action.Action) {
	h := notice.Held{SHA: g.rd.PullRequest.HeadSHA, Earlier: earlier}
	a := action.Notice(g.target, notice.MergeHeld, h.Detail())
	if after != nil {
		a = a.WaitFor(*after)
	}
	g.add(a)
}
