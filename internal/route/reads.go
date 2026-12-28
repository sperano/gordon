package route

import (
	"slices"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/profile"
	"github.com/sperano/gordon/internal/run"
)

// Reads is the fresh upstream state the router reads to decide an event.
type Reads struct {
	// Task is the task to read, by its Gordon id; 0 for none. Branch
	// is, in its place, the task a kelos/task-<Gordon id> agent branch
	// names, which the reader reads as Task (the zero ref for none).
	Task   int64
	Branch run.TaskRef
	// PullRequest reads the event's pull request, Files its changed files.
	PullRequest, Files bool
	// BaseUpdate reads whether a synchronize's fresh head is Gordon's
	// branch update of an earlier head, with that head's check runs.
	BaseUpdate bool
	// OwnerRequest marks an owner request (`/gordon` or implicit), whose
	// state the router reads only once it knows the request is not
	// handled yet.
	OwnerRequest bool
	// Chain reads, once the task is read and ChainTask holds for it, its
	// subtasks and its comments.
	Chain bool
	// Parents reads a created task's parents to avoid pre-assigning a
	// chain subtask before the chain hands it off.
	Parents bool
	// History reads a pull request's reviews and conversation comments,
	// which the review-round caps count (a review bot's request only).
	History bool
	// Readiness reads the readiness state of the event's pull request (a
	// synthetic readiness delivery) or of every open candidate on the
	// completed check run's head.
	Readiness bool
	// PushCatchUp reads, once the task is read and CatchUpTask holds for
	// it, the head of its push-trigger rule's branch and whether the
	// change since the task's commit touches the rule's paths.
	PushCatchUp bool
	// PushChanges reads a push's net change (from its before to its
	// after, and back when the branch did not move forward), for the
	// file patterns of the images it may build.
	PushChanges bool
	// ReviewInline reads whether the event's review has inline comments:
	// an owner's bodyless review, an implicit request only with them.
	// It is read after the pull request, and only when the fresh one is
	// an agent pull request (AgentPR).
	ReviewInline bool
	// TaskPullRequest reads, for a re-review, a move or a delete command, the task's agent
	// pull request (the latest Gordon linked to it) into
	// State.PullRequest.
	TaskPullRequest bool
	// ProjectDefaults reads, for a start, a do or a set-account, the default agent of
	// the fresh task's project into State.DefaultAgent.
	ProjectDefaults bool
	// AskAgents reads, for an ask or a plan-now, the chat and planning
	// agent settings of the fresh task's project into State.AskAgents:
	// which of its Sessions answers.
	AskAgents bool
	// LinkedTask reads, once the pull request is read, its linked task
	// into State.PRTask: the task's row agent and fresh labels, with the
	// default agent of this project, the pull request's ("" reads
	// nothing). The families that run an agent on a pull request take
	// their variant and cores from it instead of the pull request's
	// labels.
	LinkedTask string
	// RelationCycle reads, for a set-relation that adds a parent or a
	// blocker (RelationEdge), whether Gordon's stored relations already
	// lead back from the other task to the task, into
	// State.RelationCycle.
	RelationCycle bool
	// NewTaskDefaults reads, for a create-task, the settings of the
	// project the command names into State.Defaults.
	NewTaskDefaults bool
	// Steps reads the task's post-merge steps into State.Steps (a
	// configured task's update, a merge-close, a run-steps command), and
	// then, when the next step waits for an ArgoCD Application
	// (Steps.NeedsSync), whether it synced the merge commit.
	Steps bool
	// AgentSubtasks reads, once the task is read, its agent-created
	// subtasks and pending wake from the store (State.AgentSubtasks),
	// and, for a configured task's update that has approved subtasks to
	// schedule, its subtasks and comments as for a chain.
	AgentSubtasks bool
	// SubtaskDefaults reads, for a create-subtasks, the settings of the
	// fresh task's project into State.Defaults.
	SubtaskDefaults bool
	// Wake reads the fired wake a wake command names into State.Wake.
	Wake bool
	// LatestRun reads, for a restart command, the task's latest run of
	// RestartFamilies into State.LatestRun.
	LatestRun bool
	// Build reads, for a cancel-build, the image build of this request
	// id into State.Build ("" reads none).
	Build string
	// Thread reads, for a merge, the task's comments into
	// State.Comments: the ready-to-merge notice of the head it merges.
	Thread bool
	// Plan reads, for a plan command, the task's plan and the revision
	// it names (that revision, 0 for none) into State.Plan.
	Plan int
	// Planning reads, for a planning command and the commands that end
	// an open planning request, the task's planning into State.Planning.
	Planning bool
}

// ChainTask reports a fresh chain parent whose chain steps through its
// subtasks (the default case of Router.chain), or may be complete: it
// carries the chain label, is open, and either every subtask in its
// fresh relations is done, whatever its row, labels and blockers (the
// chain may close: Router.chain), or it is not held by the no-agent
// label, not blocked, and its row is under way. Only then are
// its subtasks and comments read, so a done, idle or paused parent's
// decision never waits on reads it does not use.
func (r Router) ChainTask(t event.Task, led Ledger) bool {
	p := r.Config.Policy
	if p.ChainLabel == "" || !t.HasLabel(p.ChainLabel) || t.Done {
		return false
	}
	if subtasksDone(t) {
		return true
	}
	if t.HasLabel(p.NoAgentLabel) || len(t.OpenBlockers()) > 0 {
		return false
	}
	return slices.Contains(chainActiveStatuses, led.TaskStatus(t.ID))
}

// Reads is what the router would read to decide ev: nothing for an event
// it refuses before looking at the state (an unconfigured project's open
// task or repository, a comment that is no request from the owner or a review
// bot), and a pull request's files only for an action that may review.
func (r Router) Reads(ev event.Event) Reads {
	switch ev.Kind {
	case event.TaskUpdated:
		if _, ok := r.Config.Project(ev.OnTask.Task.ProjectID); ok {
			return Reads{Task: ev.OnTask.Task.ID, Chain: true,
				PushCatchUp: r.Config.PushTaskProject(ev.OnTask.Task.ProjectID), Steps: true, AgentSubtasks: true}
		}
		if ev.OnTask.Task.Done { // a blocker anywhere: its relations requeue
			return Reads{Task: ev.OnTask.Task.ID}
		}
	case event.CommandTask:
		return commandReads(ev.OnTask.Task.ID, *ev.Command)
	case event.CommandProject:
		_, ok := r.Config.ProjectNamed(ev.Command.Project)
		return Reads{NewTaskDefaults: ok}
	case event.CommandGlobal:
		if ev.Command.Name == event.CommandCancelBuild && r.Builds != nil {
			return Reads{Build: ev.Command.Build}
		}
		return Reads{}
	case event.GitHubIssueComment, event.GitHubReview, event.GitHubReviewComment:
		return r.commentReads(ev)
	case event.GitHubPush:
		return Reads{PushChanges: r.needsPushChanges(ev)}
	case event.GitHubCheckRun:
		_, ok := r.Config.PRProject(ev.GitHub.Repository)
		return Reads{Readiness: ok && ev.Action == event.ActionCompleted}
	case event.GitHubPullRequest:
		return r.pullRequestReads(ev)
	}
	return Reads{}
}

// pullRequestReads are a pull request delivery's: nothing for an
// unconfigured repository.
func (r Router) pullRequestReads(ev event.Event) Reads {
	proj, ok := r.Config.PRProject(ev.GitHub.Repository)
	if !ok {
		return Reads{}
	}
	switch ev.Action {
	case event.ActionConflict:
		return r.conflictReads(ev)
	case event.ActionSiblingResolve:
		if !ev.GitHub.Synthetic || ev.GitHub.Resolve == nil {
			return Reads{}
		}
		return Reads{PullRequest: true, LinkedTask: proj.Name}
	case event.ActionReadiness:
		return Reads{Readiness: ev.GitHub.Synthetic}
	}
	reviews, links := slices.Contains(reviewActions, ev.Action), r.linksTask(ev)
	_, major := r.majorEvent(ev)
	out := Reads{PullRequest: reviews || links || major, Files: reviews}
	if reviews {
		out.LinkedTask = proj.Name
		out.BaseUpdate = ev.Action == actionSynchronize
	}
	if ref, ok := run.ParseBranch(ev.GitHub.PullRequest.HeadRef); ok && links {
		out.Steps, out.Branch = ev.Action == closedAction, ref
	}
	return out
}

// conflictReads are a synthetic conflict delivery's: the pull request and
// its linked task, for a configured Workspace only.
func (r Router) conflictReads(ev event.Event) Reads {
	gh := ev.GitHub
	proj, ok := r.Config.WorkspaceProject(gh.Repository, gh.ConflictWorkspace)
	if !ok || !gh.Synthetic {
		return Reads{}
	}
	return Reads{PullRequest: true, LinkedTask: proj.Name}
}

func (r Router) commentReads(ev event.Event) Reads {
	p, gh := r.Config.Policy, ev.GitHub
	proj, ok := r.Config.PRProject(gh.Repository)
	if !ok || requestActions[ev.Kind] != ev.Action || !gh.OnPullRequest {
		return Reads{}
	}
	if isRequest(gh.Body, p.Trigger, false) {
		if ev.Actor != p.GitHubOwner {
			return Reads{}
		}
		return Reads{PullRequest: true, OwnerRequest: true, LinkedTask: proj.Name}
	}
	if c := prCommentOf(ev); r.implicitCandidate(c) {
		return Reads{PullRequest: true, OwnerRequest: true, ReviewInline: bodyless(c), LinkedTask: proj.Name}
	}
	if ev.Kind != event.GitHubReview {
		return Reads{}
	}
	i := slices.IndexFunc(p.ReviewBots, func(b profile.Bot) bool { return b.Login == ev.Actor })
	if i < 0 {
		return Reads{}
	}
	// Only a review that can be a request is capped: an ignored one
	// reads no history, whose failure would retry it.
	found, err := botFindings(p.ReviewBots[i], gh.Body, true)
	return Reads{PullRequest: true, History: r.capsOn() && found && err == nil, LinkedTask: proj.Name}
}
