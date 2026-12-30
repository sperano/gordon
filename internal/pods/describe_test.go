package pods

import (
	"testing"

	"github.com/sperano/gordon/internal/run"
)

// TestDescribeRun: each run is described by what it does, on what, and
// with which agent, and its Detail names its Gordon task by title; a run
// the store does not have by its name.
func TestDescribeRun(t *testing.T) {
	cases := []struct {
		name  string
		id    run.Identity
		ok    bool
		title string
		want  Description
	}{
		{"implementation", run.Identity{Family: run.TaskImplement, Project: "gordon", Variant: "claude-opus", TaskID: 9, GordonTaskID: 235317}, true, "",
			Description{Kind: KindRun, Text: "implementation of gordon task 235317 with claude-opus", TaskID: 235317, Project: "gordon", Agent: "claude-opus"}},
		{"ops", run.Identity{Family: run.TaskImplement, Ops: true, Project: "infra", GordonTaskID: 4}, true, "",
			Description{Kind: KindRun, Text: "ops run of infra task 4", TaskID: 4, Project: "infra"}},
		{"aws-apply", run.Identity{Family: run.TaskImplement, AWSApply: true, Project: "infra", GordonTaskID: 4}, true, "",
			Description{Kind: KindRun, Text: "aws-apply run of infra task 4", TaskID: 4, Project: "infra"}},
		{"ansible-apply", run.Identity{Family: run.TaskImplement, AnsibleApply: true, Project: "infra", GordonTaskID: 4}, true, "",
			Description{Kind: KindRun, Text: "ansible-apply run of infra task 4", TaskID: 4, Project: "infra"}},
		{"follow-up", run.Identity{Family: run.TaskFollowUp, Project: "gordon", Variant: "claude-opus", GordonTaskID: 5}, true, "",
			Description{Kind: KindRun, Text: "follow-up of gordon task 5 with claude-opus", TaskID: 5, Project: "gordon", Agent: "claude-opus"}},
		{"legacy task without Gordon id", run.Identity{Family: run.TaskFollowUp, Project: "gordon", TaskID: 77}, true, "",
			Description{Kind: KindRun, Text: "follow-up of gordon task key 77", Project: "gordon"}},
		{"review of a task's PR", run.Identity{Family: run.PRReview, Workspace: "gordon", Reviewer: "pr-challenger", PR: 12, GordonTaskID: 6}, true, "",
			Description{Kind: KindRun, Text: "pr-challenger review of PR #12 of gordon task 6", TaskID: 6}},
		{"review without reviewer", run.Identity{Family: run.PRReview, Workspace: "gordon", PR: 12}, true, "",
			Description{Kind: KindRun, Text: "review of PR #12 of gordon"}},
		{"conflict on a PR with no task", run.Identity{Family: run.PRConflict, Workspace: "gordon", PR: 3, TaskID: 8}, true, "",
			Description{Kind: KindRun, Text: "conflict fix of PR #3 of gordon"}},
		{"PR follow-up", run.Identity{Family: run.PRFollowUp, Workspace: "gordon", PR: 3, GordonTaskID: 2, Variant: "codex-sol"}, true, "",
			Description{Kind: KindRun, Text: "follow-up of PR #3 of gordon task 2 with codex-sol", TaskID: 2, Agent: "codex-sol"}},
		{"family without words", run.Identity{Family: run.PRReadiness, Project: "gordon"}, true, "",
			Description{Kind: KindRun, Text: "pr-readiness run of gordon", Project: "gordon"}},
		{"no project", run.Identity{Family: run.TaskWake}, true, "",
			Description{Kind: KindRun, Text: "wake of an unknown project"}},
		{"unknown run", run.Identity{}, false, "",
			Description{Kind: KindRun, Text: "run grdn-1-gordon-impl-opus"}},
		{"titled implementation", run.Identity{Family: run.TaskImplement, Project: "gordon", Variant: "claude-opus", GordonTaskID: 5}, true, "Fix the problem X",
			Description{Kind: KindRun, Text: "implementation of gordon task 5 with claude-opus",
				Detail: `implementation of gordon task "Fix the problem X" with claude-opus`, TaskID: 5, Project: "gordon", Agent: "claude-opus"}},
		{"titled review of a task's PR", run.Identity{Family: run.PRReview, Workspace: "gordon", Reviewer: "pr-challenger", PR: 12, GordonTaskID: 6}, true, "Fix X",
			Description{Kind: KindRun, Text: "pr-challenger review of PR #12 of gordon task 6",
				Detail: `pr-challenger review of PR #12 of gordon task "Fix X"`, TaskID: 6}},
		{"title without Gordon id", run.Identity{Family: run.TaskFollowUp, Project: "gordon", TaskID: 77}, true, "ignored",
			Description{Kind: KindRun, Text: "follow-up of gordon task key 77", Project: "gordon"}},
		{"unknown run with a title", run.Identity{}, false, "ignored",
			Description{Kind: KindRun, Text: "run grdn-1-gordon-impl-opus"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := describeRun("grdn-1-gordon-impl-opus", c.id, c.ok, c.title); got != c.want {
				t.Fatalf("describeRun = %+v; want %+v", got, c.want)
			}
		})
	}
}

// TestDescribeSession: a Session the routing names is its project's chat
// bot; another is named.
func TestDescribeSession(t *testing.T) {
	sessions := map[string]Session{
		"session-gordon": {Project: "gordon", Variant: "claude-opus"},
		"session-bare":   {Project: "bare"},
		"global-chat":    {Global: true, Variant: "claude-opus"},
	}
	cases := map[string]Description{
		"session-gordon": {Kind: KindSession, Text: "gordon chat bot with claude-opus", Project: "gordon", Agent: "claude-opus"},
		"session-bare":   {Kind: KindSession, Text: "bare chat bot", Project: "bare"},
		"session-other":  {Kind: KindSession, Text: "ask session session-other"},
		"global-chat":    {Kind: KindSession, Text: "global chat"},
	}
	for name, want := range cases {
		if got := describeSession(name, sessions); got != want {
			t.Errorf("describeSession(%q) = %+v; want %+v", name, got, want)
		}
	}
}

// TestDescribeOther: another pod is described by its app name, or not at all.
func TestDescribeOther(t *testing.T) {
	if got, want := describeOther("watcher"), (Description{Kind: KindOther, Text: "watcher"}); got != want {
		t.Errorf("describeOther(watcher) = %+v; want %+v", got, want)
	}
	if got, want := describeOther(""), (Description{Kind: KindOther}); got != want {
		t.Errorf("describeOther(\"\") = %+v; want %+v", got, want)
	}
}
