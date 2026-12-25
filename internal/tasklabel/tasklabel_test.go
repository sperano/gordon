package tasklabel

import "testing"

func TestNames(t *testing.T) {
	if got := Name(Task); got != "task.spe.quebec/task" {
		t.Errorf("Name(Task) = %q", got)
	}
}

// TestLookupReadsTheKeyUnderPrefix: only the key under Prefix is read, an
// empty value included; a key under another prefix is not.
func TestLookupReadsTheKeyUnderPrefix(t *testing.T) {
	cases := []struct {
		name   string
		m      map[string]string
		want   string
		wantOK bool
	}{
		{"set", map[string]string{"task.spe.quebec/role": "pr-review"}, "pr-review", true},
		{"empty", map[string]string{"task.spe.quebec/role": ""}, "", true},
		{"other prefix", map[string]string{"other.example/role": "pr-review"}, "", false},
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
