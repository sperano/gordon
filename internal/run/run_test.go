package run

import "testing"

func TestNames(t *testing.T) {
	cases := []struct {
		id     Identity
		name   string
		branch string
	}{
		{Identity{Family: VikunjaImplement, Project: "vigie", Variant: "gpt-sol", TaskID: 12}, "vik-12-vigie-impl-sol", "kelos/vikunja-12"},
		{Identity{Family: VikunjaDiscuss, Project: "vigie", Variant: "gpt-sol", TaskID: 12}, "vik-12-vigie-discuss-sol", "kelos/vikunja-12"},
		{Identity{Family: VikunjaDiscuss, Project: "vigie", Variant: "gpt-sol", TaskID: 12, Retry: 1}, "vik-12-vigie-discuss-sol-retry1", "kelos/vikunja-12"},
		{Identity{Family: VikunjaFollowUp, Project: "vigie", Variant: "gpt-sol", TaskID: 12, CommentID: 3}, "vik-12-vigie-followup-cmt3", "kelos/vikunja-12"},
		{Identity{Family: VikunjaFollowUpAnswer, Project: "vigie", TaskID: 12, CommentID: 3}, "vik-12-vigie-followup-cmt3", ""},
		{Identity{Family: VikunjaFollowUpDiscuss, Project: "vigie", TaskID: 12, CommentID: 3}, "vik-12-vigie-followup-cmt3", ""},
		// A Gordon-owned message names its follow-up where a comment would,
		// in its own id space: message 3 is not comment 3.
		{Identity{Family: VikunjaFollowUp, Project: "vigie", Variant: "gpt-sol", TaskID: 12, MessageID: 3}, "vik-12-vigie-followup-msg3", "kelos/vikunja-12"},
		{Identity{Family: VikunjaFollowUpAnswer, Project: "vigie", TaskID: 12, MessageID: 3}, "vik-12-vigie-followup-msg3", ""},
		{Identity{Family: VikunjaFollowUpDiscuss, Project: "vigie", TaskID: 12, MessageID: 3, Retry: 1}, "vik-12-vigie-followup-msg3-retry1", ""},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "l", CommentID: 99, HeadRef: "kelos/vikunja-12"}, "vik-12-vigie-followup-4-inl99", "kelos/vikunja-12"},
		{Identity{Family: PRFollowUp, Workspace: "hollingsworth", PR: 938, CommentKind: "r", CommentID: 6099359374, HeadRef: "kelos/vikunja-1792"},
			"vik-1792-hollingsworth-followup-938-rev6099359374", "kelos/vikunja-1792"},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "c", CommentID: 7, HeadRef: "kelos/vikunja-12", Retry: 2},
			"vik-12-vigie-followup-4-cmt7-retry2", "kelos/vikunja-12"},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "r", CommentID: 7, HeadRef: "renovate/go"}, "notask-vigie-followup-4-rev7", "renovate/go"},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "c", CommentID: 7, HeadRef: "kelos/vikunja-12a"}, "notask-vigie-followup-4-cmt7", "kelos/vikunja-12a"},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "x", CommentID: 7, HeadRef: "b"}, "notask-vigie-followup-4-x7", "b"},
		// MaxNameLength exactly with the task id; -retry1 or one more digit
		// would not fit, so those carry WorkspaceCode("maurice-web").
		{Identity{Family: PRFollowUp, Workspace: "maurice-web", PR: 1234, CommentKind: "r", CommentID: 12345678901234567, HeadRef: "kelos/vikunja-123456789012"},
			"vik-123456789012-maurice-web-followup-1234-rev12345678901234567", "kelos/vikunja-123456789012"},
		{Identity{Family: PRFollowUp, Workspace: "maurice-web", PR: 1234, CommentKind: "r", CommentID: 12345678901234567, HeadRef: "kelos/vikunja-123456789012", Retry: 1},
			"vik-123456789012-f477fb63-followup-1234-rev12345678901234567-retry1", "kelos/vikunja-123456789012"},
		{Identity{Family: PRFollowUp, Workspace: "maurice-web", PR: 1234, CommentKind: "r", CommentID: 12345678901234567, HeadRef: "kelos/vikunja-1234567890123"},
			"vik-1234567890123-f477fb63-followup-1234-rev12345678901234567", "kelos/vikunja-1234567890123"},
		{Identity{Family: PRReview, Workspace: "vigie", Reviewer: "idiomatic-go", PR: 4, HeadSHA: "0123456789abcdef"}, "notask-vigie-idiomatic-go-4-01234567", ""},
		{Identity{Family: PRReview, Workspace: "vigie", Reviewer: "pr-challenger", PR: 4, HeadSHA: "abc"}, "notask-vigie-challenger-4-abc", ""},
		{Identity{Family: PRReview, Workspace: "hollingsworth", Reviewer: "pr-challenger", PR: 897, HeadSHA: "ae033055ffff", HeadRef: "kelos/vikunja-1234"},
			"vik-1234-hollingsworth-challenger-897-ae033055", ""},
		{Identity{Family: PRReview, Workspace: "vigie", Reviewer: "idiomatic-go", PR: 4, HeadSHA: "0123456789abcdef", HeadRef: "kelos/vikunja-12", Retry: 1},
			"vik-12-vigie-idiomatic-go-4-01234567-retry1", ""},
		{Identity{Family: PRReview, Workspace: "vigie", Reviewer: "idiomatic-go", PR: 4, HeadSHA: "0123456789abcdef", HeadRef: "kelos/vikunja-12a"},
			"notask-vigie-idiomatic-go-4-01234567", ""},
		{Identity{Family: PRReview, Workspace: "vigie", Reviewer: "idiomatic-go", PR: 4, HeadSHA: "0123456789abcdef", HeadRef: "renovate/go"},
			"notask-vigie-idiomatic-go-4-01234567", ""},
		// MaxNameLength exactly with the task id; -retry1 or one more digit
		// would not fit, so those carry WorkspaceCode("maurice-web").
		{Identity{Family: PRReview, Workspace: "maurice-web", Reviewer: "idiomatic-typescript", PR: 1234, HeadSHA: "0123456789abcdef", HeadRef: "kelos/vikunja-123456789012"},
			"vik-123456789012-maurice-web-idiomatic-typescript-1234-01234567", ""},
		{Identity{Family: PRReview, Workspace: "maurice-web", Reviewer: "idiomatic-typescript", PR: 1234, HeadSHA: "0123456789abcdef", HeadRef: "kelos/vikunja-123456789012", Retry: 1},
			"vik-123456789012-f477fb63-idiomatic-typescript-1234-01234567-retry1", ""},
		{Identity{Family: PRReview, Workspace: "maurice-web", Reviewer: "idiomatic-typescript", PR: 1234, HeadSHA: "0123456789abcdef", HeadRef: "kelos/vikunja-1234567890123"},
			"vik-1234567890123-f477fb63-idiomatic-typescript-1234-01234567", ""},
		{Identity{Family: PRConflict, Workspace: "vigie", PR: 4, Episode: "0123abcd-4-89abcdef-01234567", HeadRef: "kelos/vikunja-12"},
			"vik-12-vigie-conflict-4-89abcdef-01234567", "kelos/vikunja-12"},
		{Identity{Family: PRConflict, Workspace: "vigie", PR: 4, Episode: "0123abcd-4-89abcdef-01234567", HeadRef: "kelos/vikunja-12", Retry: 2},
			"vik-12-vigie-conflict-4-89abcdef-01234567-retry2", "kelos/vikunja-12"},
		{Identity{Family: PRConflict, Workspace: "vigie", PR: 4, Episode: "0123abcd-4-89abcdef-01234567", HeadRef: "renovate/go"},
			"notask-0123abcd-conflict-4-89abcdef-01234567", "renovate/go"},
		{Identity{Family: PRConflict, Workspace: "vigie", PR: 4, Episode: "0123abcd", HeadRef: "kelos/vikunja-12"},
			"notask-0123abcd-conflict", "kelos/vikunja-12"},
		{Identity{Family: PRConflict, Workspace: "vigie", PR: 4, Episode: "0123abcd-", HeadRef: "kelos/vikunja-12"},
			"notask-0123abcd-conflict", "kelos/vikunja-12"},
		// MaxNameLength exactly with the task id; -retry1 or one more digit
		// would not fit, so those carry WorkspaceCode("hollingsworth").
		{Identity{Family: PRConflict, Workspace: "hollingsworth", PR: 970, Episode: "354bc621-970-da373769-bc4e24a7", HeadRef: "kelos/vikunja-1809000", Retry: 2},
			"vik-1809000-hollingsworth-conflict-970-da373769-bc4e24a7-retry2", "kelos/vikunja-1809000"},
		{Identity{Family: PRConflict, Workspace: "hollingsworth", PR: 970, Episode: "354bc621-970-da373769-bc4e24a7", HeadRef: "kelos/vikunja-18090000", Retry: 2},
			"vik-18090000-9ea53e0a-conflict-970-da373769-bc4e24a7-retry2", "kelos/vikunja-18090000"},
		{Identity{Family: PRConflict, Workspace: "hollingsworth", PR: 97000, Episode: "354bc621-97000-da373769-bc4e24a7", HeadRef: "kelos/vikunja-123456789012"},
			"vik-123456789012-hollingsworth-conflict-97000-da373769-bc4e24a7", "kelos/vikunja-123456789012"},
		{Identity{Family: PRConflict, Workspace: "hollingsworth", PR: 97000, Episode: "354bc621-97000-da373769-bc4e24a7", HeadRef: "kelos/vikunja-1234567890123"},
			"vik-1234567890123-9ea53e0a-conflict-97000-da373769-bc4e24a7", "kelos/vikunja-1234567890123"},
		{Identity{Family: VikunjaImplement, Project: "vigie", Variant: "gpt-sol", TaskID: 12, Retry: 2}, "vik-12-vigie-impl-sol-retry2", "kelos/vikunja-12"},
		{Identity{Family: VikunjaImplement, Project: "hollingsworth", Variant: "claude-opus", TaskID: 12, Ops: true},
			"vik-12-hollingsworth-ops-opus", "kelos/vikunja-12"},
		{Identity{Family: VikunjaImplement, Project: "hollingsworth", Variant: "claude-opus", TaskID: 12, Ops: true, Retry: 1},
			"vik-12-hollingsworth-ops-opus-retry1", "kelos/vikunja-12"},
		{Identity{Family: VikunjaImplement, Project: "hollingsworth", Variant: "claude-opus", TaskID: 12, AWSApply: true},
			"vik-12-hollingsworth-aws-apply-opus", "kelos/vikunja-12"},
		{Identity{Family: VikunjaImplement, Project: "hollingsworth", Variant: "claude-opus", TaskID: 12, AWSApply: true, Retry: 2},
			"vik-12-hollingsworth-aws-apply-opus-retry2", "kelos/vikunja-12"},
		{Identity{Family: VikunjaImplement, Project: "hollingsworth", Variant: "claude-opus", TaskID: 12, AnsibleApply: true},
			"vik-12-hollingsworth-ansible-apply-opus", "kelos/vikunja-12"},
		{Identity{Family: VikunjaImplement, Project: "hollingsworth", Variant: "claude-opus", TaskID: 12, AnsibleApply: true, Retry: 2},
			"vik-12-hollingsworth-ansible-apply-opus-retry2", "kelos/vikunja-12"},
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 4, CommentKind: "r", CommentID: 9, HeadRef: "b", Retry: 1}, "notask-vigie-followup-4-rev9-retry1", "b"},
		// Too long even with WorkspaceCode: the name keeps vik-<task>, and
		// the router refuses it.
		{Identity{Family: PRFollowUp, Workspace: "vigie", PR: 1234, CommentKind: "r", CommentID: 12345678901234567, HeadRef: "kelos/vikunja-123456789012345678", Retry: 10},
			"vik-123456789012345678-2374c080-followup-1234-rev12345678901234567-retry10", "kelos/vikunja-123456789012345678"},
		{Identity{Family: PROpen, TaskID: 12, Retry: 1}, "", ""},
		{Identity{Family: PROpen, TaskID: 12}, "", ""},
		{Identity{Family: MergeClose, TaskID: 12}, "", ""},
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

func TestTaskIDFromBranch(t *testing.T) {
	cases := map[string]int64{"kelos/vikunja-1621": 1621, "kelos/vikunja-": 0, "kelos/vikunja-12a": 0,
		"kelos/wiki-5": 0, "feature/kelos/vikunja-3": 0, "kelos/vikunja-99999999999999999999": 0}
	for branch, want := range cases {
		got, ok := TaskIDFromBranch(branch)
		if got != want || ok != (want != 0) {
			t.Errorf("TaskIDFromBranch(%q) = %d, %v; want %d", branch, got, ok, want)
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
		"vik-12-vigie-impl-sol-retry2":       "vik-12-vigie-impl-sol",
		"vik-12-vigie-impl-sol":              "vik-12-vigie-impl-sol",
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
