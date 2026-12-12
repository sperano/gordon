package run

import "testing"

func TestParseBranch(t *testing.T) {
	cases := []struct {
		branch string
		want   TaskRef
		ok     bool
	}{
		{"kelos/vikunja-1621", VikunjaRef(1621), true},
		{"kelos/task-1621", GordonRef(1621), true},
		{"kelos/vikunja-", TaskRef{}, false},
		{"kelos/task-", TaskRef{}, false},
		{"kelos/vikunja-0", TaskRef{}, false},
		{"kelos/task-0", TaskRef{}, false},
		{"kelos/task-007", TaskRef{}, false},
		{"kelos/vikunja-007", VikunjaRef(7), true},
		{"kelos/vikunja-12a", TaskRef{}, false},
		{"kelos/task-12a", TaskRef{}, false},
		{"kelos/wiki-5", TaskRef{}, false},
		{"feature/kelos/vikunja-3", TaskRef{}, false},
		{"feature/kelos/task-3", TaskRef{}, false},
		{"kelos/vikunja-99999999999999999999", TaskRef{}, false},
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
	if got := VikunjaRef(7).Branch(); got != "kelos/vikunja-7" {
		t.Errorf("VikunjaRef(7).Branch() = %q", got)
	}
}

func TestTaskRefMatches(t *testing.T) {
	cases := []struct {
		ref             TaskRef
		vikunja, gordon int64
		want            bool
	}{
		{VikunjaRef(5), 5, 900, true},
		{VikunjaRef(5), 6, 5, false},
		{GordonRef(900), 5, 900, true},
		{GordonRef(900), 900, 0, false},
		{GordonRef(0), 5, 0, false},
		{VikunjaRef(0), 0, 900, false},
	}
	for _, c := range cases {
		if got := c.ref.Matches(c.vikunja, c.gordon); got != c.want {
			t.Errorf("%+v.Matches(%d, %d) = %v, want %v", c.ref, c.vikunja, c.gordon, got, c.want)
		}
	}
}
