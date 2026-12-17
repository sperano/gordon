package run

import "testing"

func TestPostMergeStepsNames(t *testing.T) {
	cases := []struct {
		id   Identity
		name string
	}{
		{Identity{Family: PostMergeSteps, Project: "vigie", TaskID: 12, GordonTaskID: 7, Step: 1, HeadSHA: "0123456789abcdef"}, "grdn-7-vigie-step1-01234567"},
		{Identity{Family: PostMergeSteps, Project: "vigie", TaskID: 12, GordonTaskID: 7, Step: 3, HeadSHA: "0123456789abcdef", Attempt: 1}, "grdn-7-vigie-step3-01234567"},
		{Identity{Family: PostMergeSteps, Project: "vigie", TaskID: 12, GordonTaskID: 7, Step: 3, HeadSHA: "0123456789abcdef", Attempt: 2}, "grdn-7-vigie-step3-01234567-a2"},
		{Identity{Family: PostMergeSteps, Project: "vigie", TaskID: 12, GordonTaskID: 7, Step: 10, HeadSHA: "abc", Attempt: 11}, "grdn-7-vigie-step10-abc-a11"},
	}
	for _, c := range cases {
		if got := c.id.Name(); got != c.name {
			t.Errorf("Name(%+v) = %q, want %q", c.id, got, c.name)
		}
		if got := c.id.Branch(); got != "" {
			t.Errorf("Branch(%+v) = %q, want none", c.id, got)
		}
	}
}
