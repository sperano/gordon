package run

import (
	"regexp"
	"testing"
)

// TestGordonLedNames: an identity of every family with a Gordon id leads
// with grdn-<Gordon id>, and a task run pushes kelos/task-<Gordon id>,
// whatever its ledger key.
func TestGordonLedNames(t *testing.T) {
	cases := []struct {
		id     Identity
		name   string
		branch string
	}{
		{Identity{Family: TaskImplement, Project: "vigie", Variant: "gpt-sol", TaskID: 12}, "grdn-7-vigie-impl-sol", "kelos/task-7"},
		{Identity{Family: TaskImplement, Project: "h", Variant: "claude-opus", TaskID: 12, Ops: true}, "grdn-7-h-ops-opus", "kelos/task-7"},
		{Identity{Family: TaskImplement, Project: "h", Variant: "claude-opus", TaskID: 12, AWSApply: true},
			"grdn-7-h-aws-apply-opus", "kelos/task-7"},
		{Identity{Family: TaskImplement, Project: "h", Variant: "claude-opus", TaskID: 12, AnsibleApply: true},
			"grdn-7-h-ansible-apply-opus", "kelos/task-7"},
		{Identity{Family: TaskDiscuss, Project: "vigie", Variant: "gpt-sol", TaskID: 12}, "grdn-7-vigie-discuss-sol", "kelos/task-7"},
		{Identity{Family: TaskFollowUp, Project: "vigie", TaskID: 12, CommentID: 3}, "grdn-7-vigie-followup-cmt3", "kelos/task-7"},
		{Identity{Family: TaskFollowUpAnswer, Project: "vigie", TaskID: 12, MessageID: 3}, "grdn-7-vigie-followup-msg3", ""},
		{Identity{Family: TaskWake, Project: "vigie", TaskID: 12, Wake: 2, Retry: 1}, "grdn-7-vigie-wake-w2-retry1", "kelos/task-7"},
		{Identity{Family: PostMergeSteps, Project: "vigie", TaskID: 12, Step: 1, HeadSHA: "0123456789"}, "grdn-7-vigie-step1-01234567", ""},
		{Identity{Family: AlertTriage, Project: "hollingsworth", Variant: "claude-opus", TaskID: 12, Batch: 41},
			"grdn-7-hollingsworth-triage-b41", ""},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "r", CommentID: 9, HeadRef: "kelos/task-7"},
			"grdn-7-vigie-followup-4-rev9", "kelos/task-7"},
		{Identity{Family: PRReview, Workspace: "vigie", Reviewer: "pr-challenger", PR: 4, HeadSHA: "0123456789",
			HeadRef: "kelos/task-7"}, "grdn-7-vigie-challenger-4-01234567", ""},
		{Identity{Family: PRConflict, Workspace: "vigie", PR: 4, Episode: "1309fa22-4-89abcdef-01234567",
			HeadRef: "kelos/task-7"}, "grdn-7-vigie-conflict-4-89abcdef-01234567", "kelos/task-7"},
	}
	for _, c := range cases {
		id := c.id
		id.GordonTaskID = 7
		if id.Name() != c.name || id.Branch() != c.branch {
			t.Errorf("%+v: %s on %q, want %s on %q", id, id.Name(), id.Branch(), c.name, c.branch)
		}
	}
}

// TestTaskBranchByGordonID: a task run's task branch is kelos/task-<Gordon id>,
// never its ledger key's; one stored without a Gordon id keeps the
// kelos/vikunja-<ledger key> branch it pushed then; a pull-request run,
// or a run with no task, has none.
func TestTaskBranchByGordonID(t *testing.T) {
	for _, c := range []struct {
		id   Identity
		want string
	}{
		{Identity{Family: TaskFollowUpAnswer, Project: "vigie", TaskID: 12, GordonTaskID: 7, CommentID: 3}, "kelos/task-7"},
		{Identity{Family: TaskFollowUpAnswer, Project: "vigie", TaskID: 12, CommentID: 3}, "kelos/vikunja-12"},
		{Identity{Family: TaskFollowUpAnswer, Project: "vigie", CommentID: 3}, ""},
		{Identity{Family: PRReview, Workspace: "vigie", PR: 4, GordonTaskID: 7, HeadRef: "kelos/task-7"}, ""},
	} {
		if got := c.id.TaskBranch(); got != c.want {
			t.Errorf("%+v: TaskBranch = %q, want %q", c.id, got, c.want)
		}
	}
}

// TestWithoutAGordonID: a pull-request run with no Gordon id leads with
// notask-, even on an agent branch (its task was not read), and so does
// a task run stored before every run had one, with its ledger key (two
// tasks' runs never share a name) and the branch it pushed then.
func TestWithoutAGordonID(t *testing.T) {
	for _, c := range []struct {
		id     Identity
		want   string
		branch string
	}{
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "c", CommentID: 9, HeadRef: "kelos/task-7"},
			"notask-vigie-followup-4-cmt9", "kelos/task-7"},
		{Identity{Family: PRConflict, Workspace: "vigie", PR: 4, Episode: "1309fa22-4-89abcdef-01234567",
			HeadRef: "kelos/vikunja-12"}, "notask-1309fa22-conflict-4-89abcdef-01234567", "kelos/vikunja-12"},
		{Identity{Family: TaskImplement, Project: "vigie", Variant: "gpt-sol", TaskID: 12, Retry: 1},
			"notask-12-vigie-impl-sol-retry1", "kelos/vikunja-12"},
		{Identity{Family: TaskImplement, Project: "vigie", Variant: "gpt-sol", TaskID: 13, Retry: 1},
			"notask-13-vigie-impl-sol-retry1", "kelos/vikunja-13"},
	} {
		if got := c.id.Name(); got != c.want || c.id.Branch() != c.branch {
			t.Errorf("%+v: %s on %q, want %s on %q", c.id, got, c.id.Branch(), c.want, c.branch)
		}
	}
}

// TestTaskLeadPattern reads the grdn- lead, and no other.
func TestTaskLeadPattern(t *testing.T) {
	re := regexp.MustCompile(`^` + TaskLeadPattern + `$`)
	for name, want := range map[string]bool{"grdn-7": true, "task-7": false, "vik-12": false, "notask-7": false, "grdn-x": false} {
		if got := re.MatchString(name); got != want {
			t.Errorf("TaskLeadPattern matches %s = %v, want %v", name, got, want)
		}
	}
}

// TestSiblingResolutionName: a speculative resolution is a conflict run
// named resolve, with its sibling's head in its episode, cloned and
// pushed on its side branch, its task still its head branch's.
func TestSiblingResolutionName(t *testing.T) {
	id := Identity{Family: PRConflict, Workspace: "vigie", PR: 4, Episode: "1309fa22-4-89abcdef-01234567",
		HeadRef: "kelos/task-7", HeadSHA: "0123456789", Sibling: 9, SiblingHead: "89abcdef01",
		SideBranch: "gordon-resolve-4-01234567-9-89abcdef"}
	if got := id.Name(); got != "notask-1309fa22-resolve-4-89abcdef-01234567" {
		t.Errorf("without a task: %s", got)
	}
	id.GordonTaskID = 7
	if id.Name() != "grdn-7-vigie-resolve-4-89abcdef-01234567" || id.Branch() != id.SideBranch {
		t.Errorf("%s on %q", id.Name(), id.Branch())
	}
	if got := (Identity{Family: PRConflict, HeadRef: "kelos/task-7", Sibling: 9}).Branch(); got != "kelos/task-7" {
		t.Errorf("no side branch: %q, want the head", got)
	}
}
