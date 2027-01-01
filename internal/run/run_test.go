package run

import (
	"slices"
	"testing"
)

func TestNames(t *testing.T) {
	cases := []struct {
		id     Identity
		name   string
		branch string
	}{
		{Identity{Family: TaskImplement, Project: "vigie", Variant: "gpt-sol", TaskID: 12, GordonTaskID: 12}, "grdn-12-vigie-impl-sol", "kelos/task-12"},
		{Identity{Family: TaskFollowUp, Project: "vigie", Variant: "gpt-sol", TaskID: 12, GordonTaskID: 12, CommentID: 3}, "grdn-12-vigie-followup-cmt3", "kelos/task-12"},
		// A Gordon-owned message names its follow-up where a comment would,
		// in its own id space: message 3 is not comment 3.
		{Identity{Family: TaskFollowUp, Project: "vigie", Variant: "gpt-sol", TaskID: 12, GordonTaskID: 12, MessageID: 3}, "grdn-12-vigie-followup-msg3", "kelos/task-12"},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "l", CommentID: 99, GordonTaskID: 12, HeadRef: "kelos/task-12"}, "grdn-12-vigie-followup-4-inl99", "kelos/task-12"},
		{Identity{Family: PRFollowUp, Workspace: "hollingsworth", PR: 938, CommentKind: "r", CommentID: 6099359374, GordonTaskID: 1792, HeadRef: "kelos/task-1792"},
			"grdn-1792-hollingsworth-followup-938-rev6099359374", "kelos/task-1792"},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "c", CommentID: 7, GordonTaskID: 12, HeadRef: "kelos/task-12", Retry: 2},
			"grdn-12-vigie-followup-4-cmt7-retry2", "kelos/task-12"},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "r", CommentID: 7, HeadRef: "renovate/go"}, "notask-vigie-followup-4-rev7", "renovate/go"},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "c", CommentID: 7, HeadRef: "kelos/task-12a"}, "notask-vigie-followup-4-cmt7", "kelos/task-12a"},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "x", CommentID: 7, HeadRef: "b"}, "notask-vigie-followup-4-x7", "b"},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: CIKind, HeadSHA: "0123456789abcdef", GordonTaskID: 12, HeadRef: "kelos/task-12"},
			"grdn-12-vigie-followup-4-ci01234567", "kelos/task-12"},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: CIKind, HeadSHA: "0123456789abcdef", HeadRef: "b", Retry: 1},
			"notask-vigie-followup-4-ci01234567-retry1", "b"},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: ThreadKind, HeadSHA: "0123456789abcdef", GordonTaskID: 12, HeadRef: "kelos/task-12"},
			"grdn-12-vigie-followup-4-thr01234567", "kelos/task-12"},
		// MaxNameLength exactly with the task id; -retry1 or one more digit
		// would not fit, so those carry WorkspaceCode("maurice-web").
		{Identity{Family: PRFollowUp, Workspace: "maurice-web", PR: 1234, CommentKind: "r", CommentID: 12345678901234567, GordonTaskID: 12345678901, HeadRef: "kelos/task-12345678901"},
			"grdn-12345678901-maurice-web-followup-1234-rev12345678901234567", "kelos/task-12345678901"},
		{Identity{Family: PRFollowUp, Workspace: "maurice-web", PR: 1234, CommentKind: "r", CommentID: 12345678901234567, GordonTaskID: 12345678901, HeadRef: "kelos/task-12345678901", Retry: 1},
			"grdn-12345678901-f477fb63-followup-1234-rev12345678901234567-retry1", "kelos/task-12345678901"},
		{Identity{Family: PRFollowUp, Workspace: "maurice-web", PR: 1234, CommentKind: "r", CommentID: 12345678901234567, GordonTaskID: 123456789012, HeadRef: "kelos/task-123456789012"},
			"grdn-123456789012-f477fb63-followup-1234-rev12345678901234567", "kelos/task-123456789012"},
		{Identity{Family: PRReview, Workspace: "vigie", Reviewer: "idiomatic-go", PR: 4, HeadSHA: "0123456789abcdef"}, "notask-vigie-idiomatic-go-4-01234567", ""},
		{Identity{Family: PRReview, Workspace: "vigie", Reviewer: "pr-challenger", PR: 4, HeadSHA: "abc"}, "notask-vigie-challenger-4-abc", ""},
		{Identity{Family: PRReview, Workspace: "hollingsworth", Reviewer: "pr-challenger", PR: 897, HeadSHA: "ae033055ffff", GordonTaskID: 1234, HeadRef: "kelos/task-1234"},
			"grdn-1234-hollingsworth-challenger-897-ae033055", ""},
		{Identity{Family: PRReview, Workspace: "vigie", Reviewer: "idiomatic-go", PR: 4, HeadSHA: "0123456789abcdef", GordonTaskID: 12, HeadRef: "kelos/task-12", Retry: 1},
			"grdn-12-vigie-idiomatic-go-4-01234567-retry1", ""},
		{Identity{Family: PRReview, Workspace: "vigie", Reviewer: "idiomatic-go", PR: 4, HeadSHA: "0123456789abcdef", HeadRef: "kelos/task-12a"},
			"notask-vigie-idiomatic-go-4-01234567", ""},
		{Identity{Family: PRReview, Workspace: "vigie", Reviewer: "idiomatic-go", PR: 4, HeadSHA: "0123456789abcdef", HeadRef: "renovate/go"},
			"notask-vigie-idiomatic-go-4-01234567", ""},
		// MaxNameLength exactly with the task id; -retry1 or one more digit
		// would not fit, so those carry WorkspaceCode("maurice-web").
		{Identity{Family: PRReview, Workspace: "maurice-web", Reviewer: "idiomatic-typescript", PR: 1234, HeadSHA: "0123456789abcdef", GordonTaskID: 12345678901, HeadRef: "kelos/task-12345678901"},
			"grdn-12345678901-maurice-web-idiomatic-typescript-1234-01234567", ""},
		{Identity{Family: PRReview, Workspace: "maurice-web", Reviewer: "idiomatic-typescript", PR: 1234, HeadSHA: "0123456789abcdef", GordonTaskID: 12345678901, HeadRef: "kelos/task-12345678901", Retry: 1},
			"grdn-12345678901-f477fb63-idiomatic-typescript-1234-01234567-retry1", ""},
		{Identity{Family: PRReview, Workspace: "maurice-web", Reviewer: "idiomatic-typescript", PR: 1234, HeadSHA: "0123456789abcdef", GordonTaskID: 123456789012, HeadRef: "kelos/task-123456789012"},
			"grdn-123456789012-f477fb63-idiomatic-typescript-1234-01234567", ""},
		{Identity{Family: PRConflict, Workspace: "vigie", PR: 4, Episode: "0123abcd-4-89abcdef-01234567", GordonTaskID: 12, HeadRef: "kelos/task-12"},
			"grdn-12-vigie-conflict-4-89abcdef-01234567", "kelos/task-12"},
		{Identity{Family: PRConflict, Workspace: "vigie", PR: 4, Episode: "0123abcd-4-89abcdef-01234567", GordonTaskID: 12, HeadRef: "kelos/task-12", Retry: 2},
			"grdn-12-vigie-conflict-4-89abcdef-01234567-retry2", "kelos/task-12"},
		{Identity{Family: PRConflict, Workspace: "vigie", PR: 4, Episode: "0123abcd-4-89abcdef-01234567", HeadRef: "renovate/go"},
			"notask-0123abcd-conflict-4-89abcdef-01234567", "renovate/go"},
		{Identity{Family: PRConflict, Workspace: "vigie", PR: 4, Episode: "0123abcd", GordonTaskID: 12, HeadRef: "kelos/task-12"},
			"notask-0123abcd-conflict", "kelos/task-12"},
		{Identity{Family: PRConflict, Workspace: "vigie", PR: 4, Episode: "0123abcd-", GordonTaskID: 12, HeadRef: "kelos/task-12"},
			"notask-0123abcd-conflict", "kelos/task-12"},
		// MaxNameLength exactly with the task id; -retry1 or one more digit
		// would not fit, so those carry WorkspaceCode("hollingsworth").
		{Identity{Family: PRConflict, Workspace: "hollingsworth", PR: 970, Episode: "354bc621-970-da373769-bc4e24a7", GordonTaskID: 180900, HeadRef: "kelos/task-180900", Retry: 2},
			"grdn-180900-hollingsworth-conflict-970-da373769-bc4e24a7-retry2", "kelos/task-180900"},
		{Identity{Family: PRConflict, Workspace: "hollingsworth", PR: 970, Episode: "354bc621-970-da373769-bc4e24a7", GordonTaskID: 1809000, HeadRef: "kelos/task-1809000", Retry: 2},
			"grdn-1809000-9ea53e0a-conflict-970-da373769-bc4e24a7-retry2", "kelos/task-1809000"},
		{Identity{Family: PRConflict, Workspace: "hollingsworth", PR: 97000, Episode: "354bc621-97000-da373769-bc4e24a7", GordonTaskID: 12345678901, HeadRef: "kelos/task-12345678901"},
			"grdn-12345678901-hollingsworth-conflict-97000-da373769-bc4e24a7", "kelos/task-12345678901"},
		{Identity{Family: PRConflict, Workspace: "hollingsworth", PR: 97000, Episode: "354bc621-97000-da373769-bc4e24a7", GordonTaskID: 123456789012, HeadRef: "kelos/task-123456789012"},
			"grdn-123456789012-9ea53e0a-conflict-97000-da373769-bc4e24a7", "kelos/task-123456789012"},
		{Identity{Family: TaskImplement, Project: "vigie", Variant: "gpt-sol", TaskID: 12, GordonTaskID: 12, Retry: 2}, "grdn-12-vigie-impl-sol-retry2", "kelos/task-12"},
		{Identity{Family: TaskImplement, Project: "hollingsworth", Variant: "claude-opus", TaskID: 12, GordonTaskID: 12, Ops: true},
			"grdn-12-hollingsworth-ops-opus", "kelos/task-12"},
		{Identity{Family: TaskImplement, Project: "hollingsworth", Variant: "claude-opus", TaskID: 12, GordonTaskID: 12, Ops: true, Retry: 1},
			"grdn-12-hollingsworth-ops-opus-retry1", "kelos/task-12"},
		{Identity{Family: TaskImplement, Project: "hollingsworth", Variant: "claude-opus", TaskID: 12, GordonTaskID: 12, AWSApply: true},
			"grdn-12-hollingsworth-aws-apply-opus", "kelos/task-12"},
		{Identity{Family: TaskImplement, Project: "hollingsworth", Variant: "claude-opus", TaskID: 12, GordonTaskID: 12, AWSApply: true, Retry: 2},
			"grdn-12-hollingsworth-aws-apply-opus-retry2", "kelos/task-12"},
		{Identity{Family: TaskImplement, Project: "hollingsworth", Variant: "claude-opus", TaskID: 12, GordonTaskID: 12, AnsibleApply: true},
			"grdn-12-hollingsworth-ansible-apply-opus", "kelos/task-12"},
		{Identity{Family: TaskImplement, Project: "hollingsworth", Variant: "claude-opus", TaskID: 12, GordonTaskID: 12, AnsibleApply: true, Retry: 2},
			"grdn-12-hollingsworth-ansible-apply-opus-retry2", "kelos/task-12"},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "r", CommentID: 9, HeadRef: "b", Retry: 1}, "notask-vigie-followup-4-rev9-retry1", "b"},
		// Too long even with WorkspaceCode: the name keeps grdn-<task>, and
		// the router refuses it.
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 1234, CommentKind: "r", CommentID: 12345678901234567, GordonTaskID: 123456789012345678, HeadRef: "kelos/task-123456789012345678", Retry: 10},
			"grdn-123456789012345678-2374c080-followup-1234-rev12345678901234567-retry10", "kelos/task-123456789012345678"},
		{Identity{Family: PROpen, TaskID: 12, GordonTaskID: 12, Retry: 1}, "", ""},
		// The Gordon id leads the name and names the branch, never the
		// task's ledger key.
		{Identity{Family: TaskImplement, Project: "vigie", Variant: "gpt-sol", TaskID: 12, GordonTaskID: 900}, "grdn-900-vigie-impl-sol", "kelos/task-900"},
		{Identity{Family: TaskImplement, Project: "vigie", Variant: "gpt-sol", TaskID: 12, GordonTaskID: 900, Ops: true, Retry: 1},
			"grdn-900-vigie-ops-sol-retry1", "kelos/task-900"},
		{Identity{Family: TaskFollowUp, Project: "vigie", TaskID: 12, GordonTaskID: 900, CommentID: 3}, "grdn-900-vigie-followup-cmt3", "kelos/task-900"},
		{Identity{Family: TaskWake, Project: "vigie", TaskID: 12, GordonTaskID: 900, Wake: 5}, "grdn-900-vigie-wake-w5", "kelos/task-900"},
		{Identity{Family: PostMergeSteps, Project: "vigie", TaskID: 12, GordonTaskID: 900, Step: 2, Attempt: 2, HeadSHA: "0123456789abcdef"},
			"grdn-900-vigie-step2-01234567-a2", ""},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "c", CommentID: 7, GordonTaskID: 900, HeadRef: "kelos/task-900"},
			"grdn-900-vigie-followup-4-cmt7", "kelos/task-900"},
		{Identity{Family: PRReview, Workspace: "vigie", Reviewer: "pr-challenger", PR: 4, HeadSHA: "0123456789abcdef", GordonTaskID: 900, HeadRef: "kelos/task-900"},
			"grdn-900-vigie-challenger-4-01234567", ""},
		{Identity{Family: PRConflict, Workspace: "vigie", PR: 4, Episode: "0123abcd-4-89abcdef-01234567", GordonTaskID: 900, HeadRef: "kelos/task-900"},
			"grdn-900-vigie-conflict-4-89abcdef-01234567", "kelos/task-900"},
		{Identity{Family: PRFollowUp, Workspace: "maurice-web", PR: 1234, CommentKind: "r", CommentID: 12345678901234567, GordonTaskID: 123456789012, HeadRef: "kelos/task-123456789012"},
			"grdn-123456789012-f477fb63-followup-1234-rev12345678901234567", "kelos/task-123456789012"},
		{Identity{Family: PROpen, TaskID: 12, GordonTaskID: 12}, "", ""},
		{Identity{Family: MergeClose, TaskID: 12, GordonTaskID: 12}, "", ""},
	}
	for _, c := range cases {
		if got := c.id.Name(); got != c.name {
			t.Errorf("%s Name = %q, want %q", c.id.Family, got, c.name)
		}
		if got := c.id.Branch(); got != c.branch {
			t.Errorf("%s Branch = %q, want %q", c.id.Family, got, c.branch)
		}
	}
}

// TestWorkspaceCode: the first eight hex digits of the workspace's
// SHA-256 (sha256sum of the bare word), so a name's code can be checked
// by hand.
func TestWorkspaceCode(t *testing.T) {
	cases := map[string]string{
		"maurice-web":   "f477fb63",
		"hollingsworth": "9ea53e0a",
		"vigie":         "2374c080",
		"":              "e3b0c442",
	}
	for workspace, want := range cases {
		if got := WorkspaceCode(workspace); got != want {
			t.Errorf("WorkspaceCode(%q) = %q, want %q", workspace, got, want)
		}
	}
}

func TestStripRetry(t *testing.T) {
	cases := map[string]string{
		"grdn-12-vigie-impl-sol-retry2":      "grdn-12-vigie-impl-sol",
		"grdn-12-vigie-impl-sol":             "grdn-12-vigie-impl-sol",
		"notask-vigie-followup-4-c9-retry10": "notask-vigie-followup-4-c9",
		"a-retry2-b":                         "a-retry2-b",
	}
	for in, want := range cases {
		if got := StripRetry(in); got != want {
			t.Errorf("StripRetry(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestShortVariant: a run name drops the variant's vendor prefix and keeps
// a variant without one whole.
func TestShortVariant(t *testing.T) {
	cases := map[string]string{
		"claude-opus":   "opus",
		"gpt-sol":       "sol",
		"claude-next-6": "next-6",
		"opus":          "opus",
		"claude-":       "claude-",
		"":              "",
	}
	for variant, want := range cases {
		if got := ShortVariant(variant); got != want {
			t.Errorf("ShortVariant(%q) = %q, want %q", variant, got, want)
		}
	}
}

// TestTaskBranch: the task's agent branch whether or not the run clones
// it (kelos/vikunja-<ledger key> for one stored without a Gordon id),
// "" without a task.
func TestTaskBranch(t *testing.T) {
	cases := []struct {
		id   Identity
		want string
	}{
		{Identity{Family: TaskFollowUp, TaskID: 12}, "kelos/vikunja-12"},
		{Identity{Family: TaskFollowUp}, ""},
		{Identity{Family: TaskWake, TaskID: 12, GordonTaskID: 900}, "kelos/task-900"},
		{Identity{Family: TaskFollowUp, GordonTaskID: 900}, "kelos/task-900"},
		{Identity{Family: PRReview, HeadRef: "kelos/task-900"}, ""},
	}
	for _, c := range cases {
		if got := c.id.TaskBranch(); got != c.want {
			t.Errorf("%+v TaskBranch = %q, want %q", c.id, got, c.want)
		}
	}
}

// TestFamilyLists pins the task families' lists: the agent runs a
// cancel stops, the runs that come from a task, and the wake runs.
func TestFamilyLists(t *testing.T) {
	cases := []struct {
		name string
		got  []Family
		want []Family
	}{
		{"AgentFamilies", AgentFamilies, []Family{TaskImplement}},
		{"TaskFamilies", TaskFamilies, []Family{TaskImplement, TaskFollowUp, TaskWake, AlertTriage}},
		{"WakeFamilies", WakeFamilies, []Family{TaskWake}},
	}
	if !slices.Contains(Families, TaskPlan) {
		t.Errorf("Families = %v, want it to hold %s", Families, TaskPlan)
	}
	for _, c := range cases {
		if slices.Contains(c.got, TaskPlan) {
			t.Errorf("%s = %v, want no %s: a plan run is no work on its task", c.name, c.got, TaskPlan)
		}
	}
	for _, c := range cases {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
}
