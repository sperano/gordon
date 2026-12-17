package tasklabel

import "testing"

func TestNames(t *testing.T) {
	if got := Name(Task); got != "task.spe.quebec/task" {
		t.Errorf("Name(Task) = %q", got)
	}
	if got := LegacyName(Task); got != "vikunja.spe.quebec/task" {
		t.Errorf("LegacyName(Task) = %q", got)
	}
}

func TestLookupPrefersTheNewKey(t *testing.T) {
	cases := []struct {
		name   string
		m      map[string]string
		want   string
		wantOK bool
	}{
		{"new only", map[string]string{"task.spe.quebec/role": "pr-review"}, "pr-review", true},
		{"legacy only", map[string]string{"vikunja.spe.quebec/role": "pr-followup"}, "pr-followup", true},
		{"both", map[string]string{"task.spe.quebec/role": "pr-review", "vikunja.spe.quebec/role": "pr-followup"}, "pr-review", true},
		{"new empty wins", map[string]string{"task.spe.quebec/role": "", "vikunja.spe.quebec/role": "pr-followup"}, "", true},
		{"neither", map[string]string{"other.example/role": "pr-review"}, "", false},
		{"nil", nil, "", false},
	}
	for _, c := range cases {
		got, ok := Lookup(c.m, Role)
		if got != c.want || ok != c.wantOK {
			t.Errorf("%s: Lookup = %q, %v; want %q, %v", c.name, got, ok, c.want, c.wantOK)
		}
		if got := Get(c.m, Role); got != c.want {
			t.Errorf("%s: Get = %q, want %q", c.name, got, c.want)
		}
	}
}
