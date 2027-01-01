package route

import (
	"fmt"
	"slices"
	"time"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Readiness routing reasons (reconcile_pr_ready.py's skips and verdicts).
const (
	ReasonNotATaskBranch        = "not-a-task-branch"
	ReasonReadinessUnconfigured = "readiness-not-configured"
	ReasonNoPullRequest         = "no-open-pull-request"
	ReasonAnnouncementActive    = "announcement-tasks-active"
	ReasonAlreadyAnnounced      = "already-announced"
	ReasonRoundLimitAnnounced   = "round-limit-announced"
	ReasonReady                 = "ready"
	ReasonRoundLimit            = "round-limit"
)

// Readiness is the fresh state of one pull request's readiness verdict:
// the pull request (with its files, mergeability and creation time),
// its head's check runs, reviews, conversation and review threads, the
// Kelos Tasks of its repository's Workspaces and of its task,
// that task with its thread's messages and whether ntfy delivered the
// head, and when it was all read.
type Readiness struct {
	PullRequest event.PullRequest    `json:"pull_request"`
	CheckRuns   []event.CheckRun     `json:"check_runs"`
	Reviews     []event.Review       `json:"reviews"`
	Comments    []event.IssueComment `json:"comments"`
	Threads     []event.ReviewThread `json:"threads"`
	// HeadCommitted is the head commit's committer date, read only when
	// a CI check is missing on a head old enough for its notice.
	HeadCommitted time.Time           `json:"head_committed,omitzero"`
	Tasks         []KelosTask         `json:"tasks"`
	Task          event.Task          `json:"task"`
	TaskComments  []event.TaskComment `json:"task_comments"`
	// NtfyDelivered reports the head delivered to ntfy (Gordon's ntfy
	// sends), read only with ntfy on.
	NtfyDelivered bool `json:"ntfy_delivered,omitempty"`
	// FixSuggestions is the task's fix-suggestions flag (store.LinkedTask),
	// read only with review bots configured: their suggestions count.
	FixSuggestions bool `json:"fix_suggestions,omitempty"`
	// PRTask is the pull request's linked task as a run on it takes it
	// (State.PRTask), read only when a configured CI check failed on the
	// head (Router.CIFailed) or a review bot's thread is unresolved
	// (Router.UnresolvedBotThreads): a CI or thread fix runs with its
	// agent and choices.
	PRTask *PRTask   `json:"pr_task,omitempty"`
	ReadAt time.Time `json:"read_at"`
	// Parent is the lowest id of the task's parents (0 for none), which
	// the pull request overlap notices go on; Siblings are its parents'
	// subtasks, the task included, with their pull requests.
	Parent   int64     `json:"parent,omitempty"`
	Siblings []Sibling `json:"siblings,omitempty"`
	// Trials are the recorded trial merges of the head with its
	// siblings' heads; BranchUpdates the recorded updates of its branch
	// after a sibling's pull request merged (read with Siblings).
	Trials        []TrialMerge   `json:"trials,omitempty"`
	BranchUpdates []BranchUpdate `json:"branch_updates,omitempty"`
	// Resolutions are the recorded speculative resolutions of the pull
	// request: those not settled, whatever their head, and every one of
	// its head (read with Siblings).
	Resolutions []Resolution `json:"resolutions,omitempty"`
}

// KelosTask is what the readiness gate reads of a Kelos Task: its name,
// phase, labels and annotations.
type KelosTask struct {
	Name        string            `json:"name"`
	Phase       string            `json:"phase,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
}

// ReadinessCandidate is reconcile_pr_ready.candidate_problem's none
// without a head: an open, non-draft pull request of an allowed author,
// from an agent branch (run.ParseBranch) of the repository itself.
func (r Router) ReadinessCandidate(pr event.PullRequest) bool {
	return r.readinessProblem(pr, "") == ""
}

// readinessProblem is candidate_problem: why the pull request is no
// candidate for head (any head for ""), with the reason's outcome.
func (r Router) readinessProblem(pr event.PullRequest, head string) string {
	task := run.IsAgentBranch(pr.HeadRef)
	switch {
	case pr.State != event.PullRequestOpen:
		return ReasonPullRequestClosed
	case pr.Draft:
		return ReasonDraft
	case !slices.Contains(r.Config.Policy.PullRequestAuthors, pr.Author):
		return ReasonAuthorNotAllowed
	case pr.HeadRepo != pr.Repository:
		return ReasonForeignHead
	case head != "" && pr.HeadSHA != head:
		return ReasonHeadMoved
	case !task:
		return ReasonNotATaskBranch
	}
	return ""
}

// candidateOutcomes are the outcomes of readinessProblem's reasons: a
// pull request that changed since the event is stale, any other is not
// the family's.
var candidateOutcomes = map[string]Outcome{
	ReasonPullRequestClosed: Stale, ReasonDraft: Stale, ReasonHeadMoved: Stale,
}

// readiness decides a readiness delivery: the readiness reconciliation's
// synthetic pull_request (one pull request, any head), or a completed
// check run (every open candidate whose head it ran on).
func (r Router) readiness(ev event.Event, st State, led Ledger, head string) Decision {
	gh := ev.GitHub
	proj, ok := r.Config.PRProject(gh.Repository)
	switch {
	case !ok:
		return Decision{Outcome: Ignore, Reason: ReasonRepositoryNotConfigured}
	case !st.ReadinessRead:
		return Decision{Outcome: Retry, Reason: ReasonStateUnavailable}
	case len(st.Readiness) == 0:
		return Decision{Outcome: Ignore, Reason: ReasonNoPullRequest}
	}
	var out []FamilyDecision
	var changes []*StatusChange
	for i := range st.Readiness {
		fds, c := r.readyPR(proj, &st.Readiness[i], led, head)
		out = append(out, fds...)
		if c != nil {
			changes = append(changes, c)
		}
	}
	dec := Decision{Families: out}
	// A decision changes one task's status: a check run on a head several
	// pull requests share leaves each task's to its own readiness
	// backstop decision.
	if len(changes) == 1 {
		dec.StatusChange = changes[0]
	}
	return dec
}

// readyPR is reconcile_pr_ready.reconcile_pull for one pull request,
// with the status change of its task (readyStatus), and the CI fix of
// its head when one is due (ciFix), else its thread fix (threadFix).
func (r Router) readyPR(proj profile.Project, rd *Readiness, led Ledger, head string) ([]FamilyDecision, *StatusChange) {
	fd := r.family(run.PRReadiness, proj.Name)
	pr := rd.PullRequest
	ref, _ := run.ParseBranch(pr.HeadRef)
	linked := ref.Matches(rd.Task.ID)
	if why := r.readinessProblem(pr, head); why != "" {
		fd.Outcome, fd.Reason = Ignore, why
		if o, ok := candidateOutcomes[why]; ok {
			fd.Outcome = o
		}
		return []FamilyDecision{fd}, r.draftStatus(why, rd, linked)
	}
	if _, ok := r.Config.Policy.Readiness.CIChecks[pr.Repository]; !ok {
		fd.Outcome, fd.Reason = Reject, ReasonReadinessUnconfigured
		return []FamilyDecision{fd}, nil
	}
	if !linked {
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
		return []FamilyDecision{fd}, nil
	}
	if len(announcementTasks(rd)) > 0 {
		fd.Outcome, fd.Reason = Ignore, ReasonAnnouncementActive
		return []FamilyDecision{fd}, readyStatus(rd.Task.ID, verdictNotReady)
	}
	g := r.gate(proj, rd, led)
	g.decide(&fd)
	out := []FamilyDecision{fd}
	if ci, ok := g.ciFix(); ok {
		out = append(out, ci)
	} else if th, ok := g.threadFix(fd.Reason); ok {
		out = append(out, th)
	}
	return out, readyStatus(rd.Task.ID, g.shown)
}

// draftStatus is the status change of a pull request readinessProblem
// rules out for reason why: a draft that would otherwise be a candidate
// is not ready to merge, so its task (read, the one its branch names)
// goes back to review. Any other reason changes nothing: a closed pull
// request's task follows the link (linkStatus), and a moved head is
// decided by its own delivery.
func (r Router) draftStatus(why string, rd *Readiness, linked bool) *StatusChange {
	undrafted := rd.PullRequest
	undrafted.Draft = false
	if why != ReasonDraft || r.readinessProblem(undrafted, "") != "" || !linked {
		return nil
	}
	return readyStatus(rd.Task.ID, verdictNotReady)
}

// readyStatus is the status change of a task whose pull request got
// verdict v: ready to merge from review on a ready verdict, back to
// review from ready to merge on any other (a head not ready, or one an
// agent Task works on). A task in no review status (a run under way, the
// owner's answer awaited, closed) stays as it is.
func readyStatus(task int64, v readyVerdict) *StatusChange {
	if v == verdictReady {
		return change(task, StatusReadyToMerge, StatusReview)
	}
	return change(task, StatusReview, StatusReadyToMerge)
}

// gate is one pull request's readiness gate and the writes it decides.
type gate struct {
	r      Router
	proj   profile.Project
	rd     *Readiness
	led    Ledger
	head   notice.Head
	target action.Target
	// comments are the task's thread, where Gordon records its notices.
	comments []event.TaskComment
	actions  []action.Action
	// created is the pr-open notice this decision posts, which every
	// readiness notice waits for.
	created *action.Action
	// found are the sibling pull requests overlapping this one.
	found []overlap
	// shown is the verdict the labels follow (labels), which the task's
	// status follows too.
	shown readyVerdict
}

func (r Router) gate(proj profile.Project, rd *Readiness, led Ledger) *gate {
	pr := rd.PullRequest
	return &gate{r: r, proj: proj, rd: rd, led: led,
		head:   notice.Head{Repo: pr.Repository, Number: pr.Number, SHA: pr.HeadSHA},
		target: action.Task(rd.Task.ID), comments: rd.TaskComments}
}

// add queues a, after the pr-open notice when this decision posts one.
func (g *gate) add(a action.Action) action.Action {
	if g.created != nil && a.After == "" {
		a = a.WaitFor(*g.created)
	}
	g.actions = append(g.actions, a)
	return a
}

// posted reports a notice of kind about this head Gordon recorded on the
// task's thread.
func (g *gate) posted(kind string) bool { return notice.HeadPosted(g.comments, g.target, kind, g.head) }

// decide fills the family decision: the pr-open announcement it
// re-checks (pr_open.announce_created), then the announced head's labels,
// ntfy and merge, or the verdict of a head not announced yet.
func (g *gate) decide(fd *FamilyDecision) {
	pr := g.rd.PullRequest
	url := fmt.Sprintf("https://github.com/%s/pull/%d", pr.Repository, pr.Number)
	if !notice.PROpenPosted(g.comments, g.target, url) {
		created := action.Notice(g.target, NoticePROpen, prRef(pr))
		g.actions = append(g.actions, created)
		g.created = &created
	}
	g.found = g.overlaps()
	g.overlapNotices(g.found)
	g.settleResolutions()
	g.branchUpdates()
	reason := g.verdictWrites()
	fd.Actions = g.actions
	fd.Outcome, fd.Reason = Act, reason
	if len(fd.Actions) == 0 {
		fd.Outcome = Ignore
		if reason == ReasonAlreadyAnnounced || reason == ReasonRoundLimitAnnounced {
			fd.Outcome = Duplicate
		}
	}
}

// verdictWrites adds the writes of the head's verdict and returns the
// reason the decision records.
func (g *gate) verdictWrites() string {
	if g.posted(notice.Ready) {
		g.announcedWrites()
		return ReasonAlreadyAnnounced
	}
	v := g.verdict()
	switch {
	case v.problem != "":
		g.labels(verdictNotReady, nil)
		g.missingChecks(v.missing)
		return v.problem
	case len(v.limited) > 0:
		return g.roundLimit(v.limited)
	}
	ready := g.add(action.Notice(g.target, notice.Ready, g.head.Detail()))
	g.notify(&ready)
	g.labels(verdictReady, &ready)
	g.merge(&ready)
	return ReasonReady
}

// announcedWrites are reconcile_pull's announced branch: the labels follow
// whether the head still is ready (announced_head_ready); a ready one is
// notified and merged once the full gate passes again.
func (g *gate) announcedWrites() {
	if !g.announcedReady() {
		g.labels(verdictNotReady, nil)
		return
	}
	g.labels(verdictReady, nil)
	if g.r.notifies() && !g.rd.NtfyDelivered && g.verdict().ready() {
		g.notify(nil)
	}
	if g.mergeWanted() && g.verdict().ready() {
		g.merge(nil)
	}
}

// announcedReady is announced_head_ready: GitHub reports no conflict and,
// with a ready or auto-merge label configured, no agent Task is on it.
func (g *gate) announcedReady() bool {
	pr, p := g.rd.PullRequest, g.r.Config.Policy
	if pr.Mergeable != nil && !*pr.Mergeable {
		return false
	}
	if p.ReadyToMergeLabel == "" && p.AutoMergeLabel == "" {
		return true
	}
	return len(g.activeTasks()) == 0
}

// roundLimit is announce_round_limit: the notice once per head (first,
// the deduplication key), then the labels.
func (g *gate) roundLimit(limited []notice.Limited) string {
	reason := ReasonRoundLimitAnnounced
	var posted *action.Action
	if !g.posted(notice.RoundLimit) {
		h := g.head
		h.Extra = notice.LimitedExtra(limited)
		a := g.add(action.Notice(g.target, notice.RoundLimit, h.Detail()))
		posted, reason = &a, ReasonRoundLimit
	}
	g.labels(verdictRoundLimit, posted)
	return reason
}

// checkRun decides a check_run delivery: a completed one is the readiness
// family's, for every open candidate on its head (the legacy event
// spawner's filter).
func (r Router) checkRun(ev event.Event, st State, led Ledger) Decision {
	if _, ok := r.Config.PRProject(ev.GitHub.Repository); !ok {
		return Decision{Outcome: Ignore, Reason: ReasonRepositoryNotConfigured}
	}
	if ev.Action != event.ActionCompleted {
		return Decision{Outcome: Ignore, Reason: ReasonActionNotRouted}
	}
	return r.readiness(ev, st, led, ev.GitHub.CheckRunHeadSHA)
}
