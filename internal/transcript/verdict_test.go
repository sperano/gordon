package transcript

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// TestCommandVerdict: an owner's command that did nothing carries its
// verdict, kept on its inbox row, whether or not its thread gets an
// entry: a command on a task no configured project holds, an unread
// task, a create-task that is no branch; so does an agent's, which its
// agent reads back (get_request_status). One that acted and Gordon's own
// carry none.
func TestCommandVerdict(t *testing.T) {
	refused := route.Decision{Families: []route.FamilyDecision{{Family: run.TaskCommand, Outcome: route.Reject,
		Reason: route.ReasonUnknownAgent}}}
	unchanged := route.Decision{Families: []route.FamilyDecision{{Outcome: route.Duplicate, Reason: "auto-merge-set"}}}
	ignored := route.Decision{Outcome: route.Ignore, Reason: route.ReasonProjectNotConfigured}
	acted := route.Decision{Families: []route.FamilyDecision{{Outcome: route.Act}}}
	configured := route.State{Task: &event.Task{ID: taskID, ProjectID: projectID}}
	plain := branched()
	plain.BranchedFrom = 0
	cancel := commandEvent(t, event.Command{Name: event.CommandCancel})
	agent := commandEvent(t, event.Command{Name: event.CommandCancel})
	agent.Command.Key = event.AgentKeyPrefix + "1"
	synthetic := commandEvent(t, event.Command{Name: event.CommandCancel})
	synthetic.Command.Key = event.SyntheticKeyPrefix + "1"
	cases := []struct {
		name string
		ev   event.Event
		st   route.State
		dec  route.Decision
		want string
	}{
		{"configured task", cancel, configured, refused, "refused unknown-agent"},
		{"unconfigured task", cancel, route.State{Task: &event.Task{ID: taskID, ProjectID: 999}}, ignored,
			"refused project-not-configured"},
		{"unread task", cancel, route.State{}, route.Decision{Outcome: route.Ignore}, "refused ignore"},
		{"already so", cancel, configured, unchanged, "unchanged auto-merge-set"},
		{"create-task", branchEvent(t, plain), route.State{}, refused, "refused unknown-agent"},
		{"branch", branchEvent(t, branched()), route.State{}, refused, "refused unknown-agent"},
		{"acted", cancel, configured, acted, ""},
		{"created", branchEvent(t, plain), route.State{}, acted, ""},
		{"an agent's", agent, configured, refused, "refused unknown-agent"},
		{"an agent's, already so", agent, configured, unchanged, "unchanged auto-merge-set"},
		{"Gordon's own", synthetic, configured, refused, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Of(config(), c.ev, c.st, c.dec).Verdict; got != c.want {
				t.Fatalf("verdict %q, want %q", got, c.want)
			}
		})
	}
}
