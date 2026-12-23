package route

import (
	"fmt"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/kelos"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Post-merge steps reasons.
const (
	// ReasonNoPendingSteps refuses a run-steps on a task whose latest
	// merge has no step left to run.
	ReasonNoPendingSteps = "no-pending-steps"
	// ReasonWaitingForArgoCD refuses a run-steps whose next step waits for
	// its ArgoCD Application to sync the merge commit.
	ReasonWaitingForArgoCD = "waiting-for-argocd"
	// ReasonStepsOff refuses a run-steps while no recipe is allowlisted.
	ReasonStepsOff = "post-merge-steps-off"
)

// Steps are a task's post-merge steps: those declared for its next merge
// and those of its latest merge, with each one's latest run.
type Steps struct {
	Declared []profile.Step `json:"declared,omitempty"`
	// Merge is the latest merge the task's steps were bound to; nil when
	// none was.
	Merge *StepsMerge `json:"merge,omitempty"`
}

// StepsMerge is the merge a task's steps run on, and those steps in
// order.
type StepsMerge struct {
	SHA        string      `json:"sha"`
	Repository string      `json:"repository"`
	PR         int         `json:"pr"`
	Steps      []BoundStep `json:"steps"`
}

// BoundStep is a step of a merge: its position (from 1) and its latest
// attempt's run.
type BoundStep struct {
	profile.Step
	Position int     `json:"position"`
	Run      StepRun `json:"run,omitzero"`
}

// StepRun is a step's latest attempt: Attempt 0 has never run; a
// finished one succeeded only with Phase Succeeded.
type StepRun struct {
	Name     string `json:"name,omitempty"`
	Attempt  int    `json:"attempt,omitempty"`
	Finished bool   `json:"finished,omitempty"`
	Phase    string `json:"phase,omitempty"`
}

// Succeeded reports a step whose latest attempt succeeded.
func (s BoundStep) Succeeded() bool { return s.Run.Finished && s.Run.Phase == kelos.PhaseSucceeded }

// Next is the index of the first step that has not succeeded, false when
// every step has.
func (m StepsMerge) Next() (int, bool) {
	for i, s := range m.Steps {
		if !s.Succeeded() {
			return i, true
		}
	}
	return 0, false
}

// PRRef is the merged pull request, owner/repo#number.
func (m StepsMerge) PRRef() string { return fmt.Sprintf("%s#%d", m.Repository, m.PR) }

// NeedsSync is the ArgoCD Application whose sync of the merge commit the
// next step waits for before it runs: "" when the next step has none, is
// running, or there is no next step. A failed next step keeps its
// Application: the go that runs it again waits for the sync too.
func (s *Steps) NeedsSync() string {
	if s == nil || s.Merge == nil {
		return ""
	}
	i, ok := s.Merge.Next()
	if !ok {
		return ""
	}
	next := s.Merge.Steps[i]
	if next.Run.Attempt > 0 && !next.Run.Finished {
		return ""
	}
	return next.AfterApp
}

// WaitsForSync is the Application whose sync alone can move the task on:
// NeedsSync of a next step that has not run yet. A failed step waits for
// the owner's go, not for a sync, so it has none.
func (s *Steps) WaitsForSync() string {
	app := s.NeedsSync()
	if app == "" {
		return ""
	}
	i, _ := s.Merge.Next()
	if s.Merge.Steps[i].Run.Attempt > 0 {
		return ""
	}
	return app
}

// StepBinding binds a task's declared steps to the merge of its pull
// request, in the decision's transaction.
type StepBinding struct {
	TaskID     int64  `json:"task_id"`
	SHA        string `json:"sha"`
	Repository string `json:"repository"`
	PR         int    `json:"pr"`
}

// stepLines are a merge's steps as the notices list them.
func (r Router) stepLines(m StepsMerge) []notice.StepLine {
	out := make([]notice.StepLine, len(m.Steps))
	for i, s := range m.Steps {
		out[i] = r.stepLine(s.Step)
	}
	return out
}

func (r Router) stepLine(s profile.Step) notice.StepLine {
	return notice.StepLine{Prefix: r.Config.PostMergeSteps.CommandWords(), Recipe: s.Recipe, Args: s.Args,
		AfterApp: s.AfterApp}
}

func noticeMerge(m StepsMerge) notice.StepsMerge {
	return notice.StepsMerge{PR: m.PRRef(), SHA: m.SHA}
}

// goCommand is how the owner says go: the one-word run-steps comment.
func (r Router) goCommand() string {
	return r.Config.Policy.Trigger + " " + string(event.CommandRunSteps)
}

// stepsNotice is a notice whose text the decision renders: its key names
// id (the merge, or the failed run), its detail is the text.
func stepsNotice(task int64, kind, id, text string) action.Action {
	a := action.New(action.PostNotice, action.Task(task), kind)
	a.Key += ":" + id
	a.Detail = text
	return a
}

// postMergeSteps decides the steps of the task's latest merge on each of
// its updates: nothing while a step runs or waits for its ArgoCD
// Application (or its sync is unread); the waiting-for-your-go notice
// before the first step whose recipe requires the go (waitsForGo); the
// next step's run once the one before it succeeded (or at once, for a
// first step that needs no go); the failure notice once a step
// failed, never retried; and once every step succeeded, the done notice,
// the task marked done and the merge-close labels off.
func (r Router) postMergeSteps(proj profile.Project, t event.Task, st State, led Ledger) (FamilyDecision, bool) {
	if t.Done || st.Steps == nil || st.Steps.Merge == nil || len(st.Steps.Merge.Steps) == 0 {
		return FamilyDecision{}, false
	}
	m, fd := *st.Steps.Merge, r.family(run.PostMergeSteps, proj.Name)
	i, pending := m.Next()
	if !pending {
		r.stepsDone(&fd, t, m)
		return fd, true
	}
	next := m.Steps[i]
	switch {
	case next.Run.Attempt > 0 && !next.Run.Finished:
		return fd, false // running
	case next.Run.Attempt > 0:
		r.stepFailed(&fd, t, m, i)
	case next.AfterApp != "" && (st.Synced == nil || !*st.Synced):
		// Waiting for ArgoCD, or its read failed: the steps wait pass
		// requeues the task once the Application synced, and retrying
		// here would hold the task's other families.
		return fd, false
	case r.waitsForGo(m, i):
		r.stepsWaiting(&fd, t, m, i)
	default:
		r.stepRun(&fd, proj, t, m, i, led)
	}
	return fd, true
}

// waitsForGo reports whether step i, which has not run, waits for the
// owner's go: its recipe requires it (requires_go) and no step before it
// does. The steps before i all succeeded, so one that requires the go
// ran after the owner gave it, and the go holds for the rest of the
// merge's steps. A merge's steps therefore take one go at most, at the
// first step that requires it; a failed step takes another (cmdRunSteps).
func (r Router) waitsForGo(m StepsMerge, i int) bool {
	s := r.Config.PostMergeSteps
	if !s.NeedsGo(m.Steps[i].Recipe) {
		return false
	}
	for _, before := range m.Steps[:i] {
		if s.NeedsGo(before.Recipe) {
			return false
		}
	}
	return true
}

// stepsWaiting announces the merge's steps from step i on waiting for the
// owner's go.
func (r Router) stepsWaiting(fd *FamilyDecision, t event.Task, m StepsMerge, i int) {
	text := notice.StepsWaitingText(noticeMerge(m), r.stepLines(m), i, r.goCommand())
	fd.Outcome = Act
	fd.Actions = []action.Action{stepsNotice(t.ID, notice.StepsWaiting, m.SHA, text)}
}

// stepFailed announces step i's failed attempt, once per attempt.
func (r Router) stepFailed(fd *FamilyDecision, t event.Task, m StepsMerge, i int) {
	s := m.Steps[i]
	text := notice.StepsFailedText(noticeMerge(m), s.Position, len(m.Steps), r.stepLine(s.Step), r.goCommand())
	fd.Outcome = Act
	fd.Actions = []action.Action{stepsNotice(t.ID, notice.StepsFailed, s.Run.Name, text)}
}

// stepsDone announces every step done and finishes the task as a merge
// without steps does (mergeClose).
func (r Router) stepsDone(fd *FamilyDecision, t event.Task, m StepsMerge) {
	target := action.Task(t.ID)
	note := stepsNotice(t.ID, notice.StepsDone, m.SHA, notice.StepsDoneText(noticeMerge(m), len(m.Steps)))
	fd.Outcome, fd.Actions = Act, []action.Action{note}
	for _, l := range r.Config.Policy.MergeCloseLabels {
		if t.HasLabel(l) {
			fd.Actions = append(fd.Actions, action.New(action.RemoveLabel, target, l).WaitFor(note))
		}
	}
	fd.Actions = append(fd.Actions, action.New(action.MarkDone, target, "").WaitFor(note))
}

// stepRun dispatches attempt n of step i: the next attempt after its
// latest one.
func (r Router) stepRun(fd *FamilyDecision, proj profile.Project, t event.Task, m StepsMerge, i int, led Ledger) {
	s := m.Steps[i]
	id := taskLed(t, run.Identity{Family: run.PostMergeSteps, Project: proj.Name, Workspace: proj.Workspace,
		TaskID: t.ID, Step: s.Position, Attempt: s.Run.Attempt + 1, HeadSHA: m.SHA})
	if reason, _, dup := existing(led, id); dup {
		fd.Outcome, fd.Reason = Duplicate, reason
		return
	}
	if len(id.Name()) > run.MaxNameLength {
		fd.Outcome, fd.Reason = Reject, ReasonNameTooLong
		return
	}
	prof, err := r.Config.ResolveStep(s.Step, proj.Name)
	if err != nil {
		fd.Outcome, fd.Reason = Reject, profileReason(err)
		return
	}
	fd.Outcome = Dispatch
	fd.Runs = append(fd.Runs, Run{Name: id.Name(), Identity: id, Profile: prof})
}

// cmdRunSteps is the owner's go: the next step of the task's latest
// merge runs (the first that requires the go, or a failed one again),
// unless one runs or waits for its ArgoCD Application.
func (r Router) cmdRunSteps(fd *FamilyDecision, proj profile.Project, t event.Task, st State, led Ledger) *FamilyDecision {
	if !r.Config.PostMergeSteps.Enabled() {
		refuse(fd, ReasonStepsOff)
		return nil
	}
	var m StepsMerge
	if st.Steps != nil && st.Steps.Merge != nil {
		m = *st.Steps.Merge
	}
	i, pending := m.Next()
	switch {
	case t.Done:
		refuse(fd, ReasonTaskDone)
		return nil
	case !pending:
		refuse(fd, ReasonNoPendingSteps)
		return nil
	case m.Steps[i].Run.Attempt > 0 && !m.Steps[i].Run.Finished:
		fd.Outcome, fd.Reason = Duplicate, ReasonRunActive
		return nil
	case m.Steps[i].AfterApp != "" && st.Synced == nil:
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
		return nil
	case m.Steps[i].AfterApp != "" && !*st.Synced:
		refuse(fd, ReasonWaitingForArgoCD)
		return nil
	}
	steps := r.family(run.PostMergeSteps, proj.Name)
	r.stepRun(&steps, proj, t, m, i, led)
	if steps.Outcome != Dispatch {
		fd.Outcome, fd.Reason = steps.Outcome, steps.Reason
		return nil
	}
	fd.Outcome = Act
	return &steps
}
