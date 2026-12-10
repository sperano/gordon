package route

import (
	"slices"
	"strconv"
	"strings"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Lifecycle reasons.
const (
	// ReasonBlocked holds a run (or a chain) while a task it waits for is
	// open: Gordon waits before submitting, where legacy started a pod
	// that waited in its wait-for-blockers init container.
	ReasonBlocked       = "blocked"
	ReasonPROpen        = "pr-open"
	ReasonNoLiveAgent   = "no-live-agent"
	ReasonChainPaused   = "chain-paused"
	ReasonChainHeld     = "chain-held"
	ReasonChainWaiting  = "subtask-in-flight"
	ReasonChainNoTasks  = "no-subtasks"
	ReasonChainComplete = "chain-complete"
	// ReasonChainIdle is a chain whose row is not under way and that
	// nothing starts: no start command, no drag into Doing.
	ReasonChainIdle = "chain-not-started"
	// ReasonChainStart is a start command of a chain (a chain parent, or
	// a chain's subtask with subtasks of its own): its row goes running
	// and its own decision steps it.
	ReasonChainStart = "chain-start"
)

// MaxRequeueDepth bounds requeues: a webhook delivery (depth 0) requeues
// its task's parents and, once done, the tasks it blocks; their decisions
// (depth 1) requeue their own parents; depth 2 requeues nothing, so a
// relation cycle cannot loop.
const MaxRequeueDepth = 2

// announce is the start of a run on its task, once its Task is
// submitted (announce_start.py): the failure label a new attempt makes
// stale comes off and the start notice is posted, each after the
// submission, so a run that is never created announces nothing. The
// task's status (running) is the decision's, which the projection label
// shows: no in-progress label, no move into Doing.
func (r Router) announce(fd *FamilyDecision, t event.Task, rn Run, submit action.Action) {
	target := action.VikunjaTask(t.ID)
	if l := r.Config.Policy.AgentErrorLabel; l != "" && t.HasLabel(l) {
		fd.Actions = append(fd.Actions, action.New(action.RemoveLabel, target, l).WaitFor(submit))
	}
	fd.Actions = append(fd.Actions, action.Notice(target, notice.Start, rn.Name).WaitFor(submit))
}

// dragged reports an undone card in the backlog bucket and in no Doing
// bucket (drag_cancel.dragged_to_backlog).
func (r Router) dragged(t event.Task) bool {
	p := r.Config.Policy
	return p.BacklogBucket != "" && !t.Done && t.InBucket(p.BacklogBucket) && !t.InBucket(p.DoingBucket)
}

// dragCancel is the cancel command a card moved from Doing back to the
// backlog sends (drag_cancel.py): the task's live implementation and
// discuss runs are cancelled (a queued submission never created, a live
// Task deleted), then the stop notice is posted. A task in review or
// ready to merge is finished, not stopped; one with no live run has
// nothing to stop (a start still waiting for its blockers is dropped by
// its status: familyStatus). A chain with no live run of its own
// leaves the drag to its chain, which pauses it (Router.chain).
func (r Router) dragCancel(proj profile.Project, t event.Task, led Ledger, mv move) (FamilyDecision, bool) {
	live := liveRuns(t, led)
	if !mv.left || len(live) == 0 && r.chainStart(t, 0) {
		return FamilyDecision{}, false
	}
	fd := r.family(run.VikunjaDragCancel, proj.Name)
	switch {
	case inReview(mv.status):
		fd.Outcome, fd.Reason = Ignore, ReasonPROpen
	case len(live) == 0:
		fd.Outcome, fd.Reason = Ignore, ReasonNoLiveAgent
	default:
		r.stopRuns(&fd, t, live, notice.Stop)
		fd.Outcome = Act
	}
	return fd, true
}

// stopRuns cancels the task's live runs, then posts the stop notice of
// kind (notice.Stop for a drag out of Doing, notice.CancelStop for a
// cancel command); it returns the cancellation.
func (r Router) stopRuns(fd *FamilyDecision, t event.Task, live []string, kind string) action.Action {
	cancel := r.cancelRuns(fd, t, live)
	fd.Actions = append(fd.Actions, action.Notice(action.VikunjaTask(t.ID), kind, cancel.Detail).WaitFor(cancel))
	return cancel
}

// cancelRuns cancels the live runs; it returns the cancellation.
func (r Router) cancelRuns(fd *FamilyDecision, t event.Task, live []string) action.Action {
	cancel := action.New(action.CancelRun, action.VikunjaTask(t.ID), "")
	cancel.Detail = strings.Join(live, ",")
	fd.Actions = append(fd.Actions, cancel)
	return cancel
}

// doneClose is the close a task marked done sends: its live
// implementation and discuss runs cancelled (marking a task done stops
// nothing by itself). A done task with no live run has nothing to close:
// its status is the decision's (updateStatus), and no label of Gordon's
// state is left on its card to take off.
func (r Router) doneClose(proj profile.Project, t event.Task, led Ledger) (FamilyDecision, bool) {
	live := liveRuns(t, led)
	if !t.Done || len(live) == 0 {
		return FamilyDecision{}, false
	}
	fd := r.family(run.VikunjaDoneCleanup, proj.Name)
	r.cancelRuns(&fd, t, live)
	fd.Outcome = Act
	return fd, true
}

// requeues are the related tasks whose decision a change of t may move
// (subtask_chain.on_update): its parents' chains and, when t is done,
// each task it blocked, which a blocker getting done notifies of nothing.
// Only tasks of configured projects; never past MaxRequeueDepth.
func (r Router) requeues(ev event.Event, t event.Task) []Requeue {
	depth := 0
	if s := ev.Vikunja.Synthetic; s != nil {
		depth = s.Depth
	}
	if depth >= MaxRequeueDepth {
		return nil
	}
	related := slices.Clone(t.Relations.Parents)
	if t.Done && depth == 0 {
		related = append(related, t.Relations.Blocking...)
	}
	var out []Requeue
	for _, rel := range related {
		if _, ok := r.Config.Project(rel.ProjectID); !ok || rel.ID == t.ID {
			continue
		}
		if !slices.ContainsFunc(out, func(q Requeue) bool { return q.TaskID == rel.ID }) {
			out = append(out, Requeue{TaskID: rel.ID, ProjectID: rel.ProjectID, Depth: depth + 1})
		}
	}
	return out
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
