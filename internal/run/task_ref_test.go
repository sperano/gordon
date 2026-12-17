package run

import "testing"

func TestParseBranch(t *testing.T) {
	cases := []struct {
		branch string
		want   TaskRef
		ok     bool
	}{
		{"kelos/task-1621", GordonRef(1621), true},
		{"kelos/vikunja-1621", TaskRef{}, false},
		{"kelos/task-", TaskRef{}, false},
		{"kelos/task-0", TaskRef{}, false},
		{"kelos/task-007", TaskRef{}, false},
		{"kelos/task-12a", TaskRef{}, false},
		{"kelos/wiki-5", TaskRef{}, false},
		{"feature/kelos/task-3", TaskRef{}, false},
		{"kelos/task-99999999999999999999", TaskRef{}, false},
	}
	for _, c := range cases {
		got, ok := ParseBranch(c.branch)
		if got != c.want || ok != c.ok {
			t.Errorf("ParseBranch(%q) = %+v, %v; want %+v, %v", c.branch, got, ok, c.want, c.ok)
		}
		if IsAgentBranch(c.branch) != c.ok {
			t.Errorf("IsAgentBranch(%q) = %v, want %v", c.branch, !c.ok, c.ok)
		}
	}
}

func TestTaskRefBranch(t *testing.T) {
	if got := GordonRef(7).Branch(); got != "kelos/task-7" {
		t.Errorf("GordonRef(7).Branch() = %q", got)
	}
}

func TestTaskRefMatches(t *testing.T) {
	cases := []struct {
		ref    TaskRef
		gordon int64
		want   bool
	}{
		{GordonRef(900), 900, true},
		{GordonRef(900), 5, false},
		{GordonRef(0), 0, false},
	}
	for _, c := range cases {
		if got := c.ref.Matches(c.gordon); got != c.want {
			t.Errorf("%+v.Matches(%d) = %v, want %v", c.ref, c.gordon, got, c.want)
		}
	}
}
