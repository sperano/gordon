package route

import (
	"slices"
	"strconv"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Restart refusal reasons: the task's latest run (State.LatestRun) is
// none, still live, or did not fail; its stored Task was pruned; or its
// restart's name is too long.
const (
	// ReasonNeverRan is a restart of a task none of whose runs a restart
	// restarts ever ran: start_task starts it.
	ReasonNeverRan = "never-ran"
	// ReasonRunLive is a restart while the task's latest run, or one of
	// its implementation runs, is still pending or running.
	ReasonRunLive = "running"
	// ReasonRunNotFailed is a restart of a task whose latest run did not
	// fail (it succeeded, or was cancelled): nothing to restart.
	ReasonRunNotFailed = "not-failed"
	// ReasonRunPruned is a restart of a failed run whose built Task was
	// dropped after GORDON_BODY_RETENTION: nothing is left to resubmit.
	ReasonRunPruned = "failed-run-pruned"
	// ReasonRestartNameTooLong is a restart whose -retry<n> name exceeds
	// run.MaxNameLength.
	ReasonRestartNameTooLong = "restart-name-too-long"
)

// RestartFamilies are the runs a restart command restarts: every run of
// a model that works on a task or on its pull request. Model-free runs
// (pr-open, merge-close, readiness), post-merge steps (run-steps runs a
// failed step again) and image builds are none of them.
var RestartFamilies = []run.Family{run.TaskImplement, run.TaskFollowUp, run.TaskWake, run.AlertTriage,
	run.PRFollowUp, run.PRReview, run.PRConflict}

// Restartable reports whether a run of family is one a restart command
// restarts (RestartFamilies).
func Restartable(family string) bool {
	return slices.Contains(RestartFamilies, run.Family(family))
}

// LatestRun is the task's most recently created run of RestartFamilies,
// read for a restart command (Reads.LatestRun): by its task key, or, for
// a run on its pull request, its Gordon id. Name is "" when it has none.
type LatestRun struct {
	Name     string           `json:"name,omitempty"`
	InboxID  int64            `json:"inbox_id,omitempty"`
	Finished bool             `json:"finished,omitempty"`
	Phase    string           `json:"phase,omitempty"`
	Identity run.Identity     `json:"identity"`
	Profile  profile.Resolved `json:"profile"`
	// Task is the run's built Task as it was submitted, nil once body
	// retention pruned it. Not recorded: its prompt quotes the task.
	Task *kelos.Task `json:"-"`
}

// cmdRestart is a restart: the task's latest run, which failed,
// submitted again as the limit restart does (the same identity, its
// Retry one more, from the failed run's stored Task), once its failed
// Kelos Task is deleted, with the start notice a start posts. A start's
// refusals of the task itself apply (done, deleted, a proposal not
// approved, the no-agent label, the project's start rules, an ops run
// the owner did not send).
func (r Router) cmdRestart(fd *FamilyDecision, proj profile.Project, t event.Task, c event.Command, st State, led Ledger) {
	last := st.LatestRun
	if last == nil {
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
		return
	}
	if reason := r.restartRefusal(proj, t, c, *last, st, led); reason != "" {
		refuse(fd, reason)
		return
	}
	r.restartRun(fd, t, *last, led)
}

// restartRefusal is why a restart of last on t is refused, "" for none.
func (r Router) restartRefusal(proj profile.Project, t event.Task, c event.Command, last LatestRun, st State,
	led Ledger) string {
	status := led.TaskStatus(t.ID)
	_, _, refused := r.startMode(proj, t)
	switch {
	case t.Done || status == StatusDone || status == StatusWontDo:
		return ReasonTaskDone
	case led.TaskDeleted(t.ID):
		return ReasonTaskDeleted
	case st.AgentSubtasks.Unapproved():
		return ReasonProposalNotApproved
	case r.Config.Policy.NoAgentLabel != "" && t.HasLabel(r.Config.Policy.NoAgentLabel):
		return ReasonNoAgentLabel
	case refused != "":
		return refused
	case last.Name == "":
		return ReasonNeverRan
	case !last.Finished || len(liveRuns(t, led)) > 0:
		return ReasonRunLive
	case last.Phase != kelos.PhaseFailed:
		return ReasonRunNotFailed
	case last.Task == nil:
		return ReasonRunPruned
	case opsRun(last.Identity) && !opsStarter(c):
		return ReasonOpsNotOwner
	}
	return ""
}

// opsRun reports an implementation run of an ops mode.
func opsRun(id run.Identity) bool { return id.Ops || id.AWSApply || id.AnsibleApply }

// restartRun dispatches last again under its next -retry<n> name: its
// failed Kelos Task deleted first (action.DeleteRunTask, that generation
// only), then the copy of its stored Task submitted, its start notice
// and the agent-error label's removal after. The retry count is the
// limit restart's: an owner's restart counts toward its MaxRestarts.
func (r Router) restartRun(fd *FamilyDecision, t event.Task, last LatestRun, led Ledger) {
	id := last.Identity
	id.Retry++
	if len(id.Name()) > run.MaxNameLength {
		refuse(fd, ReasonRestartNameTooLong)
		return
	}
	if reason, _, dup := existing(led, id); dup {
		fd.Outcome, fd.Reason = Duplicate, reason
		return
	}
	rn := Run{Name: id.Name(), Branch: id.Branch(), Identity: id, Profile: last.Profile, RestartOf: last.Task}
	del := action.New(action.DeleteRunTask, action.KelosTask(KelosNamespace, last.Name),
		strconv.FormatInt(last.InboxID, 10))
	submit := action.New(action.SubmitTask, action.KelosTask(KelosNamespace, rn.Name), "").WaitFor(del)
	fd.Outcome = Dispatch
	fd.Runs = append(fd.Runs, rn)
	fd.Actions = append(fd.Actions, del, submit)
	r.announce(fd, t, rn, submit)
}

// restartStatus is the status change of a restart that dispatched a run
// of a task family: the task is running again, as the run's first start
// made it. A run on its pull request (a review, a conflict, a PR
// follow-up) leaves its status as it is, as that run's first start did.
func restartStatus(t event.Task, res commanded) *StatusChange {
	if res.fd.Outcome != Dispatch || len(res.fd.Runs) == 0 ||
		!slices.Contains(run.TaskFamilies, res.fd.Runs[0].Identity.Family) {
		return nil
	}
	return change(t.ID, StatusRunning, OpenStatuses...)
}
