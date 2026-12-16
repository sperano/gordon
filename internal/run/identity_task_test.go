package run

import (
	"regexp"
	"slices"
	"testing"
)

// legacyKey and newKey key task 12's runs by Gordon id 7: keeping its
// kelos/vikunja-12 branch, or pushing kelos/task-7.
var (
	legacyKey = TaskKey{GordonID: 7, VikunjaBranch: true}
	newKey    = TaskKey{GordonID: 7}
)

// TestKeyedNames: a keyed identity of every family leads with
// grdn-<Gordon id>, and a task run pushes kelos/vikunja-<id> or
// kelos/task-<id> as its key says.
func TestKeyedNames(t *testing.T) {
	cases := []struct {
		id     Identity
		name   string
		branch string
	}{
		{Identity{Family: TaskImplement, Project: "vigie", Variant: "gpt-sol", TaskID: 12}, "grdn-7-vigie-impl-sol", "task"},
		{Identity{Family: TaskImplement, Project: "h", Variant: "claude-opus", TaskID: 12, Ops: true}, "grdn-7-h-ops-opus", "task"},
		{Identity{Family: TaskImplement, Project: "h", Variant: "claude-opus", TaskID: 12, AWSApply: true}, "grdn-7-h-aws-apply-opus", "task"},
		{Identity{Family: TaskImplement, Project: "h", Variant: "claude-opus", TaskID: 12, AnsibleApply: true},
			"grdn-7-h-ansible-apply-opus", "task"},
		{Identity{Family: TaskDiscuss, Project: "vigie", Variant: "gpt-sol", TaskID: 12}, "grdn-7-vigie-discuss-sol", "task"},
		{Identity{Family: TaskFollowUp, Project: "vigie", TaskID: 12, CommentID: 3}, "grdn-7-vigie-followup-cmt3", "task"},
		{Identity{Family: TaskFollowUpAnswer, Project: "vigie", TaskID: 12, MessageID: 3}, "grdn-7-vigie-followup-msg3", ""},
		{Identity{Family: TaskWake, Project: "vigie", TaskID: 12, Wake: 2, Retry: 1}, "grdn-7-vigie-wake-w2-retry1", "task"},
		{Identity{Family: PostMergeSteps, Project: "vigie", TaskID: 12, Step: 1, HeadSHA: "0123456789"}, "grdn-7-vigie-step1-01234567", ""},
		{Identity{Family: AlertTriage, Project: "hollingsworth", Variant: "claude-opus", TaskID: 12, Batch: 41},
			"grdn-7-hollingsworth-triage-b41", ""},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "r", CommentID: 9, HeadRef: "kelos/vikunja-12"},
			"grdn-7-vigie-followup-4-rev9", "kelos/vikunja-12"},
		{Identity{Family: PRReview, Workspace: "vigie", Reviewer: "pr-challenger", PR: 4, HeadSHA: "0123456789",
			HeadRef: "kelos/vikunja-12"}, "grdn-7-vigie-challenger-4-01234567", ""},
		{Identity{Family: PRConflict, Workspace: "vigie", PR: 4, Episode: "1309fa22-4-89abcdef-01234567",
			HeadRef: "kelos/vikunja-12"}, "grdn-7-vigie-conflict-4-89abcdef-01234567", "kelos/vikunja-12"},
	}
	for _, k := range []TaskKey{legacyKey, newKey} {
		for _, c := range cases {
			id := c.id.Keyed(k)
			want := c.branch
			if want == "task" {
				want = map[bool]string{true: "kelos/vikunja-12", false: "kelos/task-7"}[k.VikunjaBranch]
			}
			if id.Name() != c.name || id.Branch() != want {
				t.Errorf("%+v keyed %+v: %s on %q, want %s on %q", c.id, k, id.Name(), id.Branch(), c.name, want)
			}
		}
	}
}

// TestTaskBranchKeyed: a task run's task branch is kelos/vikunja-<id>
// with VikunjaBranch, kelos/task-<id> without; a pull-request run has
// none, whatever its key.
func TestTaskBranchKeyed(t *testing.T) {
	task := Identity{Family: TaskFollowUpAnswer, Project: "vigie", TaskID: 12, CommentID: 3}
	pr := Identity{Family: PRReview, Workspace: "vigie", PR: 4, HeadRef: "kelos/vikunja-12"}
	for _, c := range []struct {
		id   Identity
		want string
	}{
		{task.Keyed(legacyKey), "kelos/vikunja-12"},
		{task.Keyed(newKey), "kelos/task-7"},
		{task.Keyed(TaskKey{}), "kelos/vikunja-12"},
		{pr.Keyed(newKey), ""},
	} {
		if got := c.id.TaskBranch(); got != c.want {
			t.Errorf("%+v: TaskBranch = %q, want %q", c.id, got, c.want)
		}
	}
}

// TestStoredIdentitiesKeepTheirNames: an identity stored before the
// grdn- lead (no GordonLead) keeps the name it was submitted under, so a
// limit restart and its notice name the Task that exists.
func TestStoredIdentitiesKeepTheirNames(t *testing.T) {
	for _, c := range []struct {
		id   Identity
		want string
	}{
		{Identity{Family: TaskImplement, Project: "vigie", Variant: "gpt-sol", TaskID: 12, GordonTaskID: 7, Retry: 1},
			"task-7-vigie-impl-sol-retry1"},
		{Identity{Family: TaskImplement, Project: "vigie", Variant: "gpt-sol", TaskID: 12}, "vik-12-vigie-impl-sol"},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "c", CommentID: 9, HeadRef: "kelos/task-7"},
			"task-7-vigie-followup-4-cmt9"},
	} {
		if got := c.id.Name(); got != c.want {
			t.Errorf("%+v: Name = %s, want %s", c.id, got, c.want)
		}
	}
}

// TestKeyedWithoutAGordonID: a pull-request run whose head names a task
// with no row leads with notask-; a task run (a ledger with no row)
// keeps vik-<id>.
func TestKeyedWithoutAGordonID(t *testing.T) {
	pr := Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "c", CommentID: 9, HeadRef: "kelos/vikunja-12"}
	if got := pr.Keyed(TaskKey{}).Name(); got != "notask-vigie-followup-4-cmt9" {
		t.Errorf("PR follow-up Name = %s, want notask-vigie-followup-4-cmt9", got)
	}
	conflict := Identity{Family: PRConflict, Workspace: "vigie", PR: 4, Episode: "1309fa22-4-89abcdef-01234567",
		HeadRef: "kelos/vikunja-12"}
	if got := conflict.Keyed(TaskKey{}).Name(); got != "notask-1309fa22-conflict-4-89abcdef-01234567" {
		t.Errorf("conflict Name = %s, want notask-1309fa22-conflict-4-89abcdef-01234567", got)
	}
	task := Identity{Family: TaskImplement, Project: "vigie", Variant: "gpt-sol", TaskID: 12}
	if got := task.Keyed(TaskKey{}).Name(); got != "vik-12-vigie-impl-sol" {
		t.Errorf("task Name = %s, want vik-12-vigie-impl-sol", got)
	}
}

// TestFormerNames: a keyed task run's former names are its task-<Gordon
// id> and vik-<Vikunja id> names; a pull-request run's, its head branch's
// lead; an identity stored before has none, nor one whose former name is
// its name.
func TestFormerNames(t *testing.T) {
	impl := Identity{Family: TaskImplement, Project: "vigie", Variant: "gpt-sol", TaskID: 12, Retry: 1}
	review := Identity{Family: PRReview, Workspace: "vigie", Reviewer: "pr-challenger", PR: 4, HeadSHA: "0123456789"}
	onLegacy, onTask, byHand := review, review, review
	onLegacy.HeadRef, onTask.HeadRef, byHand.HeadRef = "kelos/vikunja-12", "kelos/task-7", "feature"
	for _, c := range []struct {
		name string
		id   Identity
		want []string
	}{
		{"task run", impl.Keyed(legacyKey), []string{"task-7-vigie-impl-sol-retry1", "vik-12-vigie-impl-sol-retry1"}},
		{"legacy head", onLegacy.Keyed(legacyKey), []string{"vik-12-vigie-challenger-4-01234567"}},
		{"task head", onTask.Keyed(newKey), []string{"task-7-vigie-challenger-4-01234567"}},
		{"no agent head", byHand.Keyed(TaskKey{}), nil},
		{"stored", impl, nil},
		{"no Gordon id", impl.Keyed(TaskKey{}), nil},
	} {
		if got := c.id.FormerNames(); !slices.Equal(got, c.want) {
			t.Errorf("%s: FormerNames = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestTaskLeadPattern reads the three leads, and no other.
func TestTaskLeadPattern(t *testing.T) {
	re := regexp.MustCompile(`^` + TaskLeadPattern + `$`)
	for name, want := range map[string]bool{"grdn-7": true, "task-7": true, "vik-12": true, "notask-7": false, "grdn-x": false} {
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
		HeadRef: "kelos/vikunja-12", HeadSHA: "0123456789", Sibling: 9, SiblingHead: "89abcdef01",
		SideBranch: "gordon-resolve-4-01234567-9-89abcdef"}
	keyed := id.Keyed(newKey)
	if keyed.Name() != "grdn-7-vigie-resolve-4-89abcdef-01234567" || keyed.Branch() != id.SideBranch {
		t.Errorf("%s on %q", keyed.Name(), keyed.Branch())
	}
	if got := id.Keyed(TaskKey{}).Name(); got != "notask-1309fa22-resolve-4-89abcdef-01234567" {
		t.Errorf("without a task: %s", got)
	}
	if got := (Identity{Family: PRConflict, HeadRef: "kelos/vikunja-12", Sibling: 9}).Branch(); got != "kelos/vikunja-12" {
		t.Errorf("no side branch: %q, want the head", got)
	}
}
