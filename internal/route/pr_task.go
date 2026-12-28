package route

import (
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/run"
)

// PRTask is what a run on a pull request takes from the task the pull
// request is linked to (its agent head branch, the link
// task_pull_requests records) instead of the pull request's labels.
type PRTask struct {
	// Ref is the task the pull request's head branch names, by its
	// Gordon id, as read (run.ParseBranch), which leads its runs' names
	// whether or not a row has it; zero when the pull request has none
	// (one opened by hand on another branch, an image-build pin, an
	// onboarding pull request). Row reports a task row with that Gordon
	// id: false without a task, or when no row has it.
	Ref run.TaskRef `json:"ref,omitzero"`
	Row bool        `json:"row,omitempty"`
	// Agent is the agent of the task's row: "" when the pull request has
	// no task, the task has no row yet or its row names none.
	Agent string `json:"agent,omitempty"`
	// Effort is the effort of the task's row, which the pull request's
	// follow-up and conflict runs take instead of their variant's: "" as
	// Agent is.
	Effort string `json:"effort,omitempty"`
	// DefaultAgent is the default agent of the pull request's project
	// (its settings row); "" when the project has none.
	DefaultAgent string `json:"default_agent,omitempty"`
	// Labels are the linked task's fresh labels, which select its runs'
	// architecture (the dispatch configuration's arch_labels): none
	// without a task, or when the task no longer exists.
	Labels []string `json:"labels,omitempty"`
	// Resources are the linked task's row's cores and memory choices,
	// which its runs take before the configured defaults: none without a
	// task or a row.
	Resources Resources `json:"resources,omitzero"`
	// FixSuggestions is the linked task's fix-suggestions flag: its review
	// bots' suggestions, not only their blocking findings, start
	// follow-ups. Without a linked task suggestions never count.
	FixSuggestions bool `json:"fix_suggestions,omitempty"`
}

// LinkedTask is the task a pull request is linked to: the one its agent
// head branch names, kelos/task-<Gordon id> (run.ParseBranch); false
// for any other branch.
func LinkedTask(pr event.PullRequest) (run.TaskRef, bool) {
	return run.ParseBranch(pr.HeadRef)
}

// PRVariant is the variant a run on a pull request takes: its linked
// task's agent, else (no task, no row, or a row naming no agent) the
// project's default agent, else the configuration's default variant. A
// name that is no configured variant falls through to the next.
func (r Router) PRVariant(t PRTask) string {
	for _, agent := range []string{t.Agent, t.DefaultAgent} {
		if agent != "" && r.Config.IsAgent(agent) {
			return agent
		}
	}
	return r.Config.DefaultVariant
}

// prTask is the fresh pull request's linked task as read; false, with fd
// retrying, when it is unread or was read for another task than the one
// pr is linked to.
func prTask(fd *FamilyDecision, pr event.PullRequest, st State) (PRTask, bool) {
	ref, _ := LinkedTask(pr)
	if st.PRTask == nil || st.PRTask.Ref != ref {
		fd.Outcome, fd.Reason = Retry, ReasonStateUnavailable
		return PRTask{}, false
	}
	return *st.PRTask, true
}

// prGordonID is the Gordon id that leads the runs' names on the fresh
// pull request: its linked task's (Ref, read: prTask checked it); 0
// when unread or without a task (they lead with notask-). Their branch
// is the pull request's head.
func prGordonID(st State) int64 {
	if st.PRTask == nil {
		return 0
	}
	return st.PRTask.Ref.ID
}

// suggestionsOn reports whether review bots' suggestions count on the
// pull request linked to t: it is linked to a task whose fix-suggestions
// flag is on.
func (t PRTask) suggestionsOn() bool { return t.Row && t.FixSuggestions }
