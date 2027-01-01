package route

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// threadRunName matches a thread fix's name, restarts included: its pull
// request number and short head.
var threadRunName = regexp.MustCompile(`^` + followUpRun(`.+`) + `-(\d+)-` + run.ThreadKind + `([0-9a-f]+)(?:-retry\d+)?$`)

// threadFix is the pr-followup family's decision of a head whose
// readiness waits on review-bot threads alone (reason
// ReasonFollowUpPending, threadsLeft), with the pull request's linked
// task's agent. The verdict already saw no agent Task on the pull
// request, the round cap not reached and no thread fix of the head
// (pending), so a head gets one. False when no such thread holds the
// head: the family has nothing to decide.
func (g *gate) threadFix(reason string) (FamilyDecision, bool) {
	if reason != ReasonFollowUpPending || !g.newFindings().threadsLeft() {
		return FamilyDecision{}, false
	}
	fd := g.r.family(run.PRFollowUp, g.proj.Name)
	pr := g.rd.PullRequest
	ref, _ := run.ParseBranch(pr.HeadRef)
	t := g.rd.PRTask
	if t == nil || t.Ref != ref {
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
		return fd, true
	}
	variant := g.r.PRVariant(*t)
	id := run.Identity{Family: run.PRFollowUp, Project: g.proj.Name, Workspace: g.proj.Workspace, Variant: variant,
		PR: pr.Number, CommentKind: run.ThreadKind, HeadSHA: pr.HeadSHA, HeadRef: pr.HeadRef, GordonTaskID: ref.ID}
	g.fixSubmit(&fd, id, variant)
	return fd, true
}

// threadFixRan reports the head's thread fix, finished or not, in the
// ledger or as a Kelos Task: a head is answered once, so a fix that left
// its threads open is not started again (a new push, a new review or the
// owner's request is the next round).
func (g *gate) threadFixRan() bool {
	pr := g.rd.PullRequest
	names := make([]string, 0, len(g.rd.Tasks))
	for _, t := range g.rd.Tasks {
		names = append(names, t.Name)
	}
	for _, w := range g.r.workspaces(pr.Repository) {
		for _, rec := range g.led.PRRuns(w, pr.Number) {
			names = append(names, rec.Name)
		}
	}
	want := [2]string{strconv.Itoa(pr.Number), shortHead(pr.HeadSHA)}
	return slices.ContainsFunc(names, func(n string) bool {
		m := threadRunName.FindStringSubmatch(n)
		return m != nil && [2]string{m[1], m[2]} == want
	})
}

// threadRounds counts the heads of the pull request its thread fixes ran
// on in the project's Workspace (a restart counts with its original).
func (r Router) threadRounds(led Ledger, proj profile.Project, number int) int {
	heads := map[string]bool{}
	for _, rec := range led.PRRuns(proj.Workspace, number) {
		if m := threadRunName.FindStringSubmatch(rec.Name); m != nil && m[1] == strconv.Itoa(number) {
			heads[m[2]] = true
		}
	}
	return len(heads)
}

// threadsLeft reports a head whose pending follow-up is review-bot
// threads alone: every bot whose latest review is pending is pending on
// its threads, and no review of a bot with findings it acts on waits for
// its own follow-up (the review's delivery starts that one).
func (f *reviewState) threadsLeft() bool {
	left := false
	for _, bot := range f.g.r.Config.Policy.ReviewBots {
		bp := f.bots[bot.Login]
		for _, rv := range f.history.Reviews {
			if rv.Author == bot.Login && rv.Body != "" && f.hasFindings(rv, bp) && f.due(rv.ID) {
				return false
			}
		}
		rv, ok := latestReview(f.history.Reviews, bot.Login)
		if ok && f.due(rv.ID) && f.threads(bot, bp, f.suggestionsOn()) > 0 {
			left = true
		}
	}
	return left
}

// due reports a review with no follow-up, no start notice and no cap.
func (f *reviewState) due(review int64) bool {
	return !f.followUpExists(review) && !f.announced(review) && !f.sharedCap(review)
}

// UnresolvedBotThreads are the pull request's unresolved threads a
// review bot started that count on rd (a suggestion only while
// suggestions count), in rd's order: what a thread fix answers.
func (r Router) UnresolvedBotThreads(rd *Readiness) []event.ReviewThread {
	g := &gate{r: r, rd: rd}
	f := g.newFindings()
	var out []event.ReviewThread
	for _, t := range rd.Threads {
		for _, bot := range r.Config.Policy.ReviewBots {
			if f.counts(t, bot, f.bots[bot.Login], f.suggestionsOn()) {
				out = append(out, t)
				break
			}
		}
	}
	return out
}

// ThreadFixText is a thread fix's request, which its prompt quotes as
// the request: the head and the link of each review-bot thread left
// unresolved, and what to do with them.
func ThreadFixText(pr event.PullRequest, threads []event.ReviewThread) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Review-bot threads are still unresolved on head %s of this pull request, "+
		"and no review follow-up is due for them:\n\n", pr.HeadSHA)
	for _, t := range threads {
		fmt.Fprintf(&b, "- %s\n", t.URL)
	}
	b.WriteString("\nAssess each thread against the branch as it is now. Fix the valid findings and push; " +
		"then reply in every thread (the commit that fixes it, or why it is declined) and resolve it, " +
		"as step 4 of the procedure says.")
	return b.String()
}
