package route_test

import (
	"testing"

	"github.com/sperano/gordon/internal/event"
	"github.com/sperano/gordon/internal/replay"
	"github.com/sperano/gordon/internal/route"
	"github.com/sperano/gordon/internal/run"
)

// TestCommandNoteDoesNothing: the owner's note acts with nothing to
// write, whatever the task's state: no run, no ask, no status change, no
// requeue. Its transcript entry is all it does.
func TestCommandNoteDoesNothing(t *testing.T) {
	done := fresh(5, 136, nil, "claude-opus")
	done.Done = true
	cases := []struct {
		name string
		task *event.Task
		led  replay.Ledger
	}{
		{"backlog", fresh(5, 136, nil, ""), replay.Ledger{}},
		{"running with an agent", fresh(5, 136, nil, "claude-opus"), rowStatus(route.StatusRunning)},
		{"discuss", fresh(5, 136, []string{"discuss"}, "claude-opus"), rowStatus(route.StatusWaitingOnYou)},
		{"done", done, rowStatus(route.StatusDone)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, fd := decideCmd(t, router(), event.Command{Name: event.CommandNote, Text: "tried X, it failed"},
				route.State{Task: c.task}, c.led)
			expectFamily(t, fd, run.TaskCommand, route.Act, "")
			if len(fd.Actions) != 0 || len(fd.Runs) != 0 {
				t.Errorf("actions %+v runs %+v, want none", fd.Actions, fd.Runs)
			}
			if d.StatusChange != nil || len(d.Requeue) != 0 || len(d.Reviews) != 0 {
				t.Errorf("status change %+v requeue %+v reviews %+v, want none", d.StatusChange, d.Requeue, d.Reviews)
			}
		})
	}
}
