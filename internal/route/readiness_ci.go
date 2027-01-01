package route

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// CI fix reasons: the head's CI fix already ran (one per head, whatever
// became of it), or the pull request's rounds reached the cap.
const (
	ReasonCIFixRan   = "ci-fix-ran"
	ReasonCIRoundCap = "ci-round-cap"
)

// NoticeCICap is the CI fix's round-cap notice on the pull request.
const NoticeCICap = notice.CICap

// ciFailedConclusions are the conclusions of a configured CI check that
// start a CI fix: a cancelled, stale or action-required run is no
// failure an agent can fix.
var ciFailedConclusions = []string{"failure", "timed_out"}

// shortHeadLength is how much of a head a CI fix's name carries
// (run.Identity's short SHA).
const shortHeadLength = 8

// ciRunName matches a CI fix's name, restarts included: its pull
// request number and short head.
var ciRunName = regexp.MustCompile(`^` + followUpRun(`.+`) + `-(\d+)-` + run.CIKind + `([0-9a-f]+)(?:-retry\d+)?$`)

// CIFailed are the repository's configured CI checks that failed on the
// pull request's head (their latest runs, by name), once every expected
// check has a run and every run completed; none before. A reviewer's
// check is never one: its verdict starts its own follow-up.
func (r Router) CIFailed(pr event.PullRequest, runs []event.CheckRun) []event.CheckRun {
	latest := latestRuns(r.headRuns(pr.Repository, runs))
	for _, name := range r.expectedChecks(pr) {
		if _, ok := latest[name]; !ok {
			return nil
		}
	}
	for _, c := range latest {
		if c.Status != event.CheckRunCompleted {
			return nil
		}
	}
	var out []event.CheckRun
	for _, name := range r.Config.Policy.Readiness.CIChecks[pr.Repository] {
		c, ok := latest[name]
		if ok && slices.Contains(ciFailedConclusions, c.Conclusion) &&
			!slices.ContainsFunc(out, func(o event.CheckRun) bool { return o.Name == name }) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b event.CheckRun) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// ciFix is the pr-followup family's decision of a head whose configured
// CI checks failed (CIFailed): one run per head, while no agent Task is
// on the pull request, within the pull request's round cap. False when
// no CI check failed: the family has nothing to decide.
func (g *gate) ciFix() (FamilyDecision, bool) {
	pr := g.rd.PullRequest
	if len(g.r.CIFailed(pr, g.rd.CheckRuns)) == 0 {
		return FamilyDecision{}, false
	}
	fd := g.r.family(run.PRFollowUp, g.proj.Name)
	ref, _ := run.ParseBranch(pr.HeadRef)
	t := g.rd.PRTask
	if t == nil || t.Ref != ref {
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
		return fd, true
	}
	variant := g.r.PRVariant(*t)
	id := run.Identity{Family: run.PRFollowUp, Project: g.proj.Name, Workspace: g.proj.Workspace, Variant: variant,
		PR: pr.Number, CommentKind: run.CIKind, HeadSHA: pr.HeadSHA, HeadRef: pr.HeadRef, GordonTaskID: ref.ID}
	switch {
	case g.ciRan(id.Name()):
		fd.Outcome, fd.Reason = Duplicate, ReasonCIFixRan
	case len(g.activeTasks()) > 0:
		fd.Outcome, fd.Reason = Ignore, ReasonTasksActive
	case g.ciCapped():
		fd.Outcome, fd.Reason = Act, ReasonCIRoundCap
		fd.Actions = append(fd.Actions, action.Notice(action.PullRequest(pr.Repository, pr.Number), NoticeCICap, ""))
	default:
		g.fixSubmit(&fd, id, variant)
	}
	return fd, true
}

// ciRan reports the head's CI fix in the ledger, finished or not: a head
// is fixed once, so a failed or ended fix is not started again (a new
// push, or the owner's request, is the next round).
func (g *gate) ciRan(name string) bool {
	_, ok := g.led.Run(name)
	return ok
}

// fixSubmit submits a CI or thread fix and drafts the pull request for
// it, as a review follow-up does (followUpWrites).
func (g *gate) fixSubmit(fd *FamilyDecision, id run.Identity, variant string) {
	pr := g.rd.PullRequest
	req := profile.Request{Project: g.proj.Name, Variant: variant, Mode: profile.ModeFollowUp}
	rn, _, ok := g.r.submit(fd, g.led, id, req)
	if !ok || pr.Draft {
		return
	}
	convert := action.New(action.ConvertDraft, action.PullRequest(pr.Repository, pr.Number), "")
	convert.Detail = rn.Name
	fd.Actions = append(fd.Actions, convert)
}

// ciCapped reports the pull request's rounds at followUp.maxRoundsPerPR:
// its review-bot rounds (taken) and the heads its CI and thread fixes
// ran on.
func (g *gate) ciCapped() bool {
	limit := g.r.Config.Policy.MaxRoundsPerPR
	if limit <= 0 {
		return false
	}
	pr := g.rd.PullRequest
	reviews := 0
	if len(g.r.Config.Policy.ReviewBots) > 0 {
		f := g.newFindings()
		reviews = len(g.r.taken(f.history, g.led, g.proj, pr.Number, f.byID))
	}
	fixes := g.r.ciRounds(g.led, g.proj, pr.Number, pr.HeadSHA) + g.r.threadRounds(g.led, g.proj, pr.Number)
	return reviews+fixes >= limit
}

// ciRounds counts the heads of the pull request its CI fixes ran on in
// the project's Workspace, but except's (a restart counts with its
// original).
func (r Router) ciRounds(led Ledger, proj profile.Project, number int, except string) int {
	heads := map[string]bool{}
	for _, rec := range led.PRRuns(proj.Workspace, number) {
		if m := ciRunName.FindStringSubmatch(rec.Name); m != nil && m[1] == strconv.Itoa(number) {
			heads[m[2]] = true
		}
	}
	delete(heads, shortHead(except))
	return len(heads)
}

func shortHead(sha string) string {
	if len(sha) < shortHeadLength {
		return sha
	}
	return sha[:shortHeadLength]
}

// CIFixText is a CI fix's request, which its prompt quotes as the
// request: the head and each failed check with its conclusion, check run
// id and page, and how to read its log.
func CIFixText(pr event.PullRequest, failed []event.CheckRun) string {
	var b strings.Builder
	fmt.Fprintf(&b, "CI checks failed on head %s of this pull request:\n\n", pr.HeadSHA)
	for _, c := range failed {
		fmt.Fprintf(&b, "- `%s`: %s, check run %d", c.Name, c.Conclusion, c.ID)
		if c.URL != "" {
			fmt.Fprintf(&b, ", %s", c.URL)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "\nRead each failed check's log (for a GitHub Actions job: "+
		"`gh run view --job <check run id> --log-failed -R %s`), fix the cause on this branch, "+
		"run the same check locally, and push. Fix a failure even when it is in a file this pull "+
		"request did not touch (a toolchain or base-branch change), and say so in your reply.", pr.Repository)
	return b.String()
}
