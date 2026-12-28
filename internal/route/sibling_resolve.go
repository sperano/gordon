package route

import (
	"fmt"
	"slices"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// SideBranchPrefix leads a speculative resolution's side branch: never a
// pull request's head or base, only the branch its run pushes to.
const SideBranchPrefix = "gordon-resolve-"

// SideBranch is the side branch of the speculative resolution of the pull
// request number's head against the sibling pull request's head:
// gordon-resolve-<pr>-<head8>-<sibling>-<sibling head8>.
func SideBranch(number int, head string, sibling int, siblingHead string) string {
	return fmt.Sprintf("%s%d-%s-%d-%s", SideBranchPrefix, number, notice.ShortSHA(head), sibling,
		notice.ShortSHA(siblingHead))
}

// Speculative resolution outcomes (store.sibling_resolutions); "" is a
// resolution under way or waiting for its sibling's merge.
const (
	// ResolveReplayed is a resolution Gordon replayed onto the pull
	// request after its sibling merged.
	ResolveReplayed = "replayed"
	// ResolveFailed is a resolution that could not be replayed (its run
	// failed, its side branch does not hold both heads, the base moved
	// further with a conflicting change, a write GitHub refused): the
	// conflict run of the pull request takes over.
	ResolveFailed = "failed"
	// ResolveDiscarded is a resolution a moved head made stale: a push
	// to either pull request, a sibling closed or merged with another
	// head. The conflict run takes over as for a failure.
	ResolveDiscarded = "discarded"
)

// Resolution is a recorded speculative resolution of one of the readiness
// read's pull request heads against a sibling pull request's head: its
// outcome, "" while it is not settled.
type Resolution struct {
	Head        string `json:"head"`
	Sibling     int    `json:"sibling"`
	SiblingHead string `json:"sibling_head"`
	Outcome     string `json:"outcome,omitempty"`
}

// ReasonSiblingResolveOff is a speculative resolution's delivery while
// the dispatch configuration has no Task template for it.
const ReasonSiblingResolveOff = "sibling-resolve-not-configured"

// siblingResolve dispatches the run of a speculative resolution: the
// executor's synthetic delivery names the pull request's head and the
// sibling's; the fresh pull request must still be the same open agent
// pull request at that head. The run resolves the conflict on the side
// branch, in the pr-conflict family (its bounds count it).
func (r Router) siblingResolve(ev event.Event, st State, led Ledger) Decision {
	gh := ev.GitHub
	if !gh.Synthetic || gh.Resolve == nil {
		return Decision{Outcome: Ignore, Reason: ReasonActionNotRouted}
	}
	if !r.SiblingResolve {
		return Decision{Outcome: Ignore, Reason: ReasonSiblingResolveOff}
	}
	proj, _ := r.Config.PRProject(gh.Repository)
	if st.PullRequest == nil {
		return Decision{Outcome: Retry, Reason: ReasonStateUnavailable}
	}
	fd := r.family(run.PRConflict, proj.Name)
	pr := *st.PullRequest
	if !r.resolveGate(&fd, gh, pr) {
		return Decision{Families: []FamilyDecision{fd}}
	}
	variant, ok := r.conflictVariant(&fd, pr, st)
	if !ok {
		return Decision{Families: []FamilyDecision{fd}}
	}
	res := gh.Resolve
	id := run.Identity{Family: run.PRConflict, Project: proj.Name, Workspace: proj.Workspace, Variant: variant,
		PR: pr.Number, HeadSHA: pr.HeadSHA, HeadRef: pr.HeadRef,
		Episode: Episode(gh.Repository, proj.Workspace, variant, pr.Number, res.SiblingHead, pr.HeadSHA),
		Sibling: res.Sibling, SiblingHead: res.SiblingHead,
		SideBranch:   SideBranch(pr.Number, pr.HeadSHA, res.Sibling, res.SiblingHead),
		GordonTaskID: prGordonID(st)}
	req := profile.Request{Project: proj.Name, Variant: variant, Mode: profile.ModeFollowUp, Effort: st.PRTask.Effort}
	r.submit(&fd, led, id, req)
	return Decision{Families: []FamilyDecision{fd}}
}

// resolveGate checks the fresh pull request against the head the
// speculative resolution was started for.
func (r Router) resolveGate(fd *FamilyDecision, gh *event.GitHub, pr event.PullRequest) bool {
	switch {
	case !slices.Contains(r.Config.Policy.PullRequestAuthors, pr.Author):
		fd.Outcome, fd.Reason = Reject, ReasonAuthorNotAllowed
	case pr.HeadRepo != gh.Repository:
		fd.Outcome, fd.Reason = Ignore, ReasonForeignHead
	case pr.State != event.PullRequestOpen:
		fd.Outcome, fd.Reason = Stale, ReasonPullRequestClosed
	case pr.Draft:
		fd.Outcome, fd.Reason = Stale, ReasonDraft
	case pr.HeadSHA != gh.PullRequest.HeadSHA:
		fd.Outcome, fd.Reason = Stale, ReasonHeadMoved
	default:
		return true
	}
	return false
}

// resolution is the recorded resolution of head against the sibling's
// head, nil for none.
func (g *gate) resolution(head string, sibling int, siblingHead string) *Resolution {
	i := slices.IndexFunc(g.rd.Resolutions, func(r Resolution) bool {
		return r.Head == head && r.Sibling == sibling && r.SiblingHead == siblingHead
	})
	if i < 0 {
		return nil
	}
	return &g.rd.Resolutions[i]
}

// resolving reports a resolution of the gate's head against the sibling
// pull request that is not settled: its replay, not a branch update,
// brings the sibling's merge in.
func (g *gate) resolving(sibling int) bool {
	return slices.ContainsFunc(g.rd.Resolutions, func(r Resolution) bool {
		return r.Outcome == "" && r.Head == g.rd.PullRequest.HeadSHA && r.Sibling == sibling
	})
}

// speculate queues the speculative resolution of the gate's head against
// o's head, which their trial merge conflicted with, once o's task is
// ready to merge (green and approved): once per pair of heads, only with
// the Task template configured (SiblingResolve).
func (g *gate) speculate(o overlap) {
	pr := g.rd.PullRequest
	if !g.r.SiblingResolve || o.sibling.Status != StatusReadyToMerge || o.pr.Head == "" ||
		g.resolution(pr.HeadSHA, o.pr.Number, o.pr.Head) != nil {
		return
	}
	g.add(action.Speculation(action.SiblingResolve, pr.Repository, pr.Number, pr.HeadSHA, o.pr.Number, o.pr.Head))
}

// siblingPR is the sibling pull request number of the gate's
// repository, false when no other sibling has it.
func (g *gate) siblingPR(number int) (SiblingPR, bool) {
	self := g.rd.PullRequest
	for _, s := range g.rd.Siblings {
		if s.Task == g.rd.Task.ID {
			continue
		}
		for _, pr := range s.PRs {
			if pr.Repository == self.Repository && pr.Number == number {
				return pr, true
			}
		}
	}
	return SiblingPR{}, false
}

// settleResolutions queues what each unsettled resolution of the gate's
// pull request needs: its replay once its sibling merged (the executor
// checks the merged head), its discard once a head moved (the pull
// request's, or the open sibling's as read fresh) or the sibling closed
// or left the siblings. Anything else waits.
func (g *gate) settleResolutions() {
	pr := g.rd.PullRequest
	for _, res := range g.rd.Resolutions {
		if res.Outcome != "" {
			continue
		}
		sib, ok := g.siblingPR(res.Sibling)
		kind := action.SiblingDiscard
		switch {
		case res.Head != pr.HeadSHA, !ok, sib.State == PRStateClosed:
		case sib.State == PRStateMerged:
			kind = action.SiblingReplay
		case sib.Head != "" && sib.Head != res.SiblingHead:
		default:
			continue
		}
		g.add(action.Speculation(kind, pr.Repository, pr.Number, res.Head, res.Sibling, res.SiblingHead))
	}
}
