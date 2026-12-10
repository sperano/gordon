package route

import (
	"fmt"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// ReasonWakeNoRun is a wake whose task takes no run: done, back in the
// backlog (the owner cancelled it), held by the no-agent label, or
// without one agent. Its results are still posted, and the task, left
// queued or running, waits on the owner (unwokenStatus).
const ReasonWakeNoRun = "wake-no-run"

// wakeIdleStatuses are the statuses a wake run starts from: idle, or
// running while the task waits for its subtasks (the end of the run that
// asked for the wake left it running: StatusChange.UnlessWaking).
var wakeIdleStatuses = []string{StatusQueued, StatusRunning, StatusWaitingOnYou}

// cmdWake decides Gordon's own wake of t: every subtask its agent
// waited for is settled. The results notice is posted once per wake in
// its own family (res.notice), whatever becomes of the run; the run is
// a follow-up of the task's work (run.TaskWake, or
// run.TaskWakeDiscuss answering a discuss task read-only; named after
// the wake, so a redelivered wake starts none) that the dispatch config renders
// with the results. It goes through the router's submit like any
// follow-up: the one-responder hold, the limits and the session resume
// apply.
func (r Router) cmdWake(res *commanded, proj profile.Project, t event.Task, st State, led Ledger) {
	fd := &res.fd
	switch {
	case st.Wake == nil:
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
		return
	case st.Wake.ID == 0:
		refuse(fd, ReasonNoWake)
		return
	}
	res.notice = r.wakeNotice(proj, t, *st.Wake)
	family, mode := run.TaskWake, profile.ModeFollowUp
	if t.HasLabel(r.Config.Policy.DiscussLabel) {
		family, mode = run.TaskWakeDiscuss, profile.ModeDiscuss
	}
	*fd = r.family(family, proj.Name)
	status := led.TaskStatus(t.ID)
	if b := r.followUpBlocker(t, t); b != nil || !slices.Contains(wakeIdleStatuses, status) && status != StatusReview {
		fd.Outcome, fd.Reason = Ignore, ReasonWakeNoRun
		res.status = unwokenStatus(t, led)
		return
	}
	variant, _ := r.assignment(t)
	id := run.Identity{Family: family, Project: proj.Name, Variant: variant, TaskID: t.ID,
		GordonTaskID: led.RunTask(t.ID), Wake: st.Wake.ID}
	rn, submit, ok := r.submit(fd, led, id, profile.Request{Project: proj.Name, Variant: variant, Mode: mode})
	if !ok {
		res.status = unwokenStatus(t, led)
		return
	}
	r.announce(fd, t, rn, submit)
	if slices.Contains(wakeIdleStatuses, status) {
		res.status = change(t.ID, StatusRunning, wakeIdleStatuses...)
	}
}

// unwokenStatus is the status change of a wake that starts no run: the
// task waits on the owner (from queued, or running as the end of the run
// that asked for the wake left it), not running with nothing started.
// None while a run of the task is active (a redelivered wake whose run
// is under way): that run's end sets the status.
func unwokenStatus(t event.Task, led Ledger) *StatusChange {
	for _, rec := range led.TaskRuns(t.ID, run.TaskFamilies) {
		if rec.Active {
			return nil
		}
	}
	return change(t.ID, StatusWaitingOnYou, StatusQueued, StatusRunning)
}

// wakeNotice is the family posting the wake's results on t, once.
func (r Router) wakeNotice(proj profile.Project, t event.Task, w FiredWake) *FamilyDecision {
	fd := r.family(run.TaskCommand, proj.Name)
	items := make([]notice.Settled, len(w.Results))
	for i, res := range w.Results {
		items[i] = notice.Settled{TaskID: res.TaskID, Title: res.Title, Mode: res.Mode, Outcome: string(res.Outcome)}
	}
	a := action.New(action.PostNotice, action.VikunjaTask(t.ID), notice.SubtasksSettled)
	a.Key += ":" + itoa(w.ID)
	a.Detail = notice.SettledText(r.agentName(t), items)
	fd.Outcome, fd.Actions = Act, []action.Action{a}
	return &fd
}

// outcomeLines say what each outcome means to the agent woken.
var outcomeLines = map[SubtaskOutcome]string{
	OutcomeDone:       "done",
	OutcomeWontDo:     "closed as won't do",
	OutcomeRejected:   "rejected by the owner: never started",
	OutcomeCancelled:  "cancelled by the owner after it started",
	OutcomeWaiting:    "its run ended without finishing it (an answer, a question or a failure): it waits on the owner",
	OutcomeBlocked:    "never started: a subtask it waits for did not finish",
	OutcomeNotCreated: "could not be created",
}

// WakeText is the Markdown a wake run's prompt quotes (the dispatch
// template's `wake`): one line per subtask the agent waited for, with
// its Gordon task id (none for a proposal never created), title, mode
// and what happened to it (with why, for one that could not be created).
func WakeText(w FiredWake) string {
	var b strings.Builder
	for _, res := range w.Results {
		id := "never created"
		if res.TaskID > 0 {
			id = fmt.Sprintf("task %d", res.TaskID)
		}
		line := outcomeLines[res.Outcome]
		if res.Reason != "" {
			line += ": " + res.Reason
		}
		fmt.Fprintf(&b, "- %s (%s, %s): %s: %s\n", res.Title, res.Mode, id, res.Outcome, line)
	}
	return b.String()
}
