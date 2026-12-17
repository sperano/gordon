package route_test

import (
	"slices"
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// askDecideKey is the key of an ask's go or no-go for the owner.
const askDecideKey = event.AskKeyPrefix + "approve_subtasks-r1"

// askCmd is c's delivery on an ask's row, its agent claude-opus.
func askCmd(t *testing.T, c event.Command) event.Delivery {
	t.Helper()
	d := cmd(t, c)
	d.Headers = map[string]string{event.AgentCommandHeader: "mcp", event.AskCommandHeader: "claude-opus"}
	return d
}

// expectDecided checks d decides proposal 1, approve or not, by the
// delivery keyed key, and requeues task 5.
func expectDecided(t *testing.T, d route.Decision, approve bool, key string) {
	t.Helper()
	if len(d.Families) != 1 {
		t.Fatalf("families %+v, want the command's", d.Families)
	}
	expectFamily(t, d.Families[0], run.TaskCommand, route.Act, "")
	if d.Subtasks == nil || d.Subtasks.Decide == nil || d.Subtasks.Decide.Approve != approve ||
		!slices.Equal(d.Subtasks.Decide.Proposals, []int64{1}) || d.Subtasks.Decide.By != "command/task/5/"+key ||
		len(d.Requeue) != 1 || d.Requeue[0].TaskID != 5 {
		t.Errorf("writes %+v, requeue %+v", d.Subtasks, d.Requeue)
	}
}

// TestDecideSubtasksFromAnAsk: an ask's go and no-go for the owner, on
// its row under its key, are decided as the owner's; a run's key is
// still refused.
func TestDecideSubtasksFromAnAsk(t *testing.T) {
	for _, name := range event.OwnerSubtaskCommands {
		t.Run(string(name), func(t *testing.T) {
			c := event.Command{Key: askDecideKey, Name: name, Proposals: []int64{1}}
			d := router().DecideAuthenticated(askCmd(t, c), subtasksState(have), replay.Ledger{})
			expectDecided(t, d, name == event.CommandApproveSubtasks, askDecideKey)
			c.Key = event.AgentKeyPrefix + "approve_subtasks-r1"
			d, fd := decideCmd(t, router(), c, subtasksState(have), replay.Ledger{})
			expectFamily(t, fd, run.TaskCommand, route.Reject, route.ReasonOwnerOnly)
			if d.Subtasks != nil {
				t.Errorf("run's key: writes %+v, want none", d.Subtasks)
			}
		})
	}
}

// TestDecideSubtasksArchivedParent: the owner's go and no-go on an
// archived parent's proposals, from any origin, and an ask's for the
// owner are decided, changing no status; an agent's that is no ask's, and
// one under Gordon's synthetic key, are still refused as the owner's
// only, as on a live parent.
func TestDecideSubtasksArchivedParent(t *testing.T) {
	for _, name := range event.OwnerSubtaskCommands {
		t.Run(string(name), func(t *testing.T) {
			approve := name == event.CommandApproveSubtasks
			ask := event.Command{Key: askDecideKey, Name: name, Proposals: []int64{1}}
			d := router().DecideAuthenticated(askCmd(t, ask), subtasksState(have), archived(route.StatusDone))
			expectDecided(t, d, approve, askDecideKey)
			if d.StatusChange != nil {
				t.Errorf("ask's: status change %+v of an archived parent, want none", d.StatusChange)
			}
			owner := event.Command{Name: name, Proposals: []int64{1}}
			d, _ = decideCmd(t, router(), owner, subtasksState(have), archived(route.StatusDone))
			expectDecided(t, d, approve, cmdKey)
			if d.StatusChange != nil {
				t.Errorf("owner's: status change %+v of an archived parent, want none", d.StatusChange)
			}
			agent := event.Command{Key: event.AgentKeyPrefix + "approve_subtasks-r1", Name: name, Proposals: []int64{1}}
			d, fd := decideCmd(t, router(), agent, subtasksState(have), archived(route.StatusDone))
			expectFamily(t, fd, run.TaskCommand, route.Reject, route.ReasonOwnerOnly)
			if d.Subtasks != nil {
				t.Errorf("agent's: writes %+v, want none", d.Subtasks)
			}
			synthetic := event.Command{Key: event.SyntheticKeyPrefix + "x", Name: name, Proposals: []int64{1}}
			d, fd = decideCmd(t, router(), synthetic, subtasksState(have), archived(route.StatusDone))
			expectFamily(t, fd, run.TaskCommand, route.Reject, route.ReasonOwnerOnly)
			if d.Subtasks != nil {
				t.Errorf("Gordon's key: writes %+v, want none", d.Subtasks)
			}
		})
	}
}
