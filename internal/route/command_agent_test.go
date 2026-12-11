package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/action"
	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/notice"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

func TestCommandComment(t *testing.T) {
	cases := []struct {
		name      string
		assignees []string
		sender    string
		agent     string
	}{
		{"names the task's agent", []string{"eric", "claude-opus"}, "", "claude-opus"},
		{"names no agent without one", []string{"eric"}, "", notice.UnnamedAgent},
		{"names no agent with two", []string{"claude-opus", "gpt-sol"}, "", notice.UnnamedAgent},
		{"names the command's agent over the task's", []string{"claude-opus"}, "workstation", "workstation"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, router(), event.Command{Name: event.CommandComment, Text: "Done: **see** the PR.", Agent: c.sender},
				route.State{Task: inBucket("Doing", nil, c.assignees...)}, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			want := []action.Action{{Key: "post-notice:vikunja/task/5:agent-reply:k1", Kind: action.PostNotice,
				Target: "vikunja/task/5", Value: notice.AgentReply,
				Detail: `{"agent":"` + c.agent + `","text":"Done: **see** the PR."}`}}
			if !slices.Equal(fd.Actions, want) {
				t.Errorf("actions %+v, want %+v", fd.Actions, want)
			}
			if d.StatusChange != nil {
				t.Errorf("status change %+v, want none", d.StatusChange)
			}
		})
	}
}

func TestCommandCommentOnceByRequest(t *testing.T) {
	c := event.Command{Name: event.CommandComment, Text: "hi"}
	led := replay.Ledger{Requests: []string{"command/task/5/" + cmdKey}}
	d, _ := decideCmd(t, router(), c, route.State{Task: inBucket("Doing", nil)}, led)
	if d.Outcome != route.Duplicate || d.Reason != route.ReasonRequestHandled {
		t.Errorf("decision %s/%s, want a handled request's duplicate", d.Outcome, d.Reason)
	}
}

func TestCommandSetFlag(t *testing.T) {
	cases := []struct {
		name    string
		flag    event.CommandFlag
		labels  []string
		outcome route.Outcome
		reason  string
		want    []string
	}{
		{"sets local", event.CommandFlag{Name: event.FlagLocal, Set: true}, nil, route.Act, "",
			[]string{"add-label:vikunja/task/5:local"}},
		{"clears manual steps", event.CommandFlag{Name: event.FlagManualSteps}, []string{route.ManualStepsLabel}, route.Act, "",
			[]string{"remove-label:vikunja/task/5:manual steps after merge"}},
		{"sets manual steps", event.CommandFlag{Name: event.FlagManualSteps, Set: true}, nil, route.Act, "",
			[]string{"add-label:vikunja/task/5:manual steps after merge"}},
		{"local already set", event.CommandFlag{Name: event.FlagLocal, Set: true}, []string{route.LocalLabel},
			route.Duplicate, route.ReasonFlagSet, nil},
		{"local already clear", event.CommandFlag{Name: event.FlagLocal}, []string{route.ManualStepsLabel},
			route.Duplicate, route.ReasonFlagSet, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := c.flag
			_, fd := decideCmd(t, router(), event.Command{Name: event.CommandSetFlag, Flag: &f},
				route.State{Task: inBucket("Doing", c.labels)}, replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, c.outcome, c.reason)
			if got := keys(fd.Actions); !slices.Equal(got, c.want) {
				t.Errorf("actions %v, want %v", got, c.want)
			}
		})
	}
}
