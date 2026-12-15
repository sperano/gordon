package config

import (
	"testing"

	"github.com/sperano/gordon/internal/dispatch"
	"github.com/sperano/gordon/internal/run"
)

// siblingWorker is a worker whose dispatch has a speculative resolution's
// template with prompt.
func siblingWorker(prompt string) Worker {
	return wakeWorker(map[run.Family]string{dispatch.SiblingConflictFamily: prompt})
}

func TestCheckSiblingResolveAcceptsAQuotedSideBranch(t *testing.T) {
	for _, prompt := range []string{"push to {{.side_branch}}", "{{ .side_branch }}", "{{.side_branch}}: {{.sibling_head}}"} {
		var r reader
		r.checkSiblingResolve(siblingWorker(prompt))
		if err := r.err(); err != nil {
			t.Errorf("prompt %q: %v, want accepted", prompt, err)
		}
	}
}

func TestCheckSiblingResolveRefusesAPromptWithoutTheSideBranch(t *testing.T) {
	for _, prompt := range []string{"push to {{.branch}}", "{{.side_branches}}", "no data"} {
		var r reader
		r.checkSiblingResolve(siblingWorker(prompt))
		want := "GORDON_DISPATCH_CONFIG_FILE: the pr-conflict-sibling template's prompt must quote {{.side_branch}}"
		if err := r.err(); err == nil || err.Error() != want {
			t.Errorf("prompt %q: err %v, want %q", prompt, err, want)
		}
	}
}

func TestCheckSiblingResolveAcceptsNoTemplate(t *testing.T) {
	var r reader
	r.checkSiblingResolve(wakeWorker(nil))
	r.checkSiblingResolve(Worker{})
	if err := r.err(); err != nil {
		t.Fatal(err)
	}
}

func TestSiblingResolveOn(t *testing.T) {
	cases := map[string]struct {
		w    Worker
		want bool
	}{
		"template":    {siblingWorker("{{.side_branch}}"), true},
		"no template": {wakeWorker(map[run.Family]string{run.PRConflict: "x"}), false},
		"no Kelos":    {Worker{}, false},
	}
	for name, c := range cases {
		if got := c.w.SiblingResolveOn(); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
