package route

import (
	"cmp"
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
)

// Pull request states Gordon records (store.pull_request_files).
const (
	PRStateOpen   = "open"
	PRStateMerged = "merged"
	PRStateClosed = "closed"
)

// PRStateOf is a pull request's recorded state: merged, closed unmerged,
// else open.
func PRStateOf(pr event.PullRequest) string {
	switch {
	case pr.Merged:
		return PRStateMerged
	case pr.State == PRStateClosed:
		return PRStateClosed
	}
	return PRStateOpen
}

// SiblingPR is a sibling subtask's pull request as Gordon last read it.
type SiblingPR struct {
	Repository string   `json:"repository"`
	Number     int      `json:"number"`
	State      string   `json:"state"`
	Files      []string `json:"files,omitempty"`
}

// Sibling is a subtask of a parent of a pull request's task (the task
// itself included): its index under the parent and whether Vikunja has
// it done, its row status (Gordon's ledger, "" for no row), the siblings
// blocking it, and its pull requests.
type Sibling struct {
	Task      int64       `json:"task"`
	Index     int64       `json:"index,omitempty"`
	Done      bool        `json:"done,omitempty"`
	Status    string      `json:"status,omitempty"`
	BlockedBy []int64     `json:"blocked_by,omitempty"`
	PRs       []SiblingPR `json:"prs,omitempty"`
}

// stoppedStatuses are the row statuses of a sibling whose pull request
// holds no other: closed, or put back in the backlog (cancelled).
var stoppedStatuses = []string{StatusDone, StatusWontDo, StatusBacklog}

// live reports a sibling whose open pull request may still merge.
func (s Sibling) live() bool { return !s.Done && !slices.Contains(stoppedStatuses, s.Status) }

// SiblingOrder is the order in which overlapping sibling pull requests
// merge: the blocked-by edges among the siblings first (a blocker before
// the task it blocks), then index, then id. A cycle is cut in index then
// id order, so the order is total and no two siblings wait for each
// other.
func SiblingOrder(sibs []Sibling) []int64 {
	byIndex := slices.Clone(sibs)
	slices.SortFunc(byIndex, func(a, b Sibling) int { return cmp.Or(cmp.Compare(a.Index, b.Index), cmp.Compare(a.Task, b.Task)) })
	placed := map[int64]bool{}
	in := map[int64]bool{}
	for _, s := range sibs {
		in[s.Task] = true
	}
	var out []int64
	for len(out) < len(byIndex) {
		next := -1
		for i, s := range byIndex {
			if !placed[s.Task] && blockersPlaced(s, in, placed) {
				next = i
				break
			}
		}
		if next < 0 { // a cycle: the first one left goes next
			next = slices.IndexFunc(byIndex, func(s Sibling) bool { return !placed[s.Task] })
		}
		placed[byIndex[next].Task] = true
		out = append(out, byIndex[next].Task)
	}
	return out
}

func blockersPlaced(s Sibling, in, placed map[int64]bool) bool {
	for _, b := range s.BlockedBy {
		if in[b] && !placed[b] {
			return false
		}
	}
	return true
}

// overlap is a sibling's open pull request changing some of the same
// files as the gate's.
type overlap struct {
	sibling Sibling
	pr      SiblingPR
}

// overlaps are the other siblings' open pull requests sharing a file
// with the gate's pull request (its files as read fresh).
func (g *gate) overlaps() []overlap {
	self := g.rd.PullRequest
	var out []overlap
	for _, s := range g.rd.Siblings {
		if s.Task == g.rd.Task.ID {
			continue
		}
		for _, pr := range s.PRs {
			same := pr.Repository == self.Repository && pr.Number == self.Number
			if !same && pr.State == PRStateOpen && slices.ContainsFunc(pr.Files, func(f string) bool {
				return slices.Contains(self.Files, f)
			}) {
				out = append(out, overlap{sibling: s, pr: pr})
			}
		}
	}
	return out
}

// overlapNotices posts the parent's notice of each overlapping pair, the
// earlier subtask first; the notice's key makes it once per pair.
func (g *gate) overlapNotices(found []overlap) {
	if g.rd.Parent == 0 {
		return
	}
	rank := g.ranks()
	for _, o := range found {
		p := notice.Pair{Earlier: o.sibling.Task, Later: g.rd.Task.ID}
		if rank[g.rd.Task.ID] < rank[o.sibling.Task] {
			p = notice.Pair{Earlier: g.rd.Task.ID, Later: o.sibling.Task}
		}
		g.add(action.Notice(action.VikunjaTask(g.rd.Parent), notice.PROverlap, p.Detail()))
	}
}

// ranks are the siblings' positions in SiblingOrder.
func (g *gate) ranks() map[int64]int {
	out := map[int64]int{}
	for i, id := range SiblingOrder(g.rd.Siblings) {
		out[id] = i
	}
	return out
}

// heldBy is the earliest live sibling ahead of the gate's task whose
// open pull request overlaps the gate's, false for none: Gordon's merge
// when green waits for it.
func (g *gate) heldBy(found []overlap) (int64, bool) {
	rank := g.ranks()
	best, ok := int64(0), false
	for _, o := range found {
		if !o.sibling.live() || rank[o.sibling.Task] >= rank[g.rd.Task.ID] {
			continue
		}
		if !ok || rank[o.sibling.Task] < rank[best] {
			best, ok = o.sibling.Task, true
		}
	}
	return best, ok
}
